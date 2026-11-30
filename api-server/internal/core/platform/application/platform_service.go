// Package application coordinates platform registration, membership reads, and the
// policy that stops provisioning and an in-platform GPU operator fighting over drivers.
package application

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	sitedomain "github.com/maple52046/swallow/internal/core/site/domain"
	"github.com/maple52046/swallow/internal/core/store"
	"github.com/maple52046/swallow/internal/shared/wire"
)

// PlatformService owns platform registration, lifecycle projection, and record cleanup.
//
// Every multi-document change it makes — accepting a deployment (through DeployService), Delete,
// and CompleteUninstall — runs in one store transaction (decision 069), so a Platform, its
// Platform Claims, its memberships, and its owned Integration never disagree after a failure.
type PlatformService struct {
	transactor             store.Transactor
	platforms              platformdomain.PlatformRepository
	sites                  sitedomain.SiteRepository
	servers                serverdomain.ServerRepository
	lifecycle              platformdomain.LifecycleReader
	integrations           platformdomain.ManagedIntegrationCleaner
	canceler               platformdomain.PlatformOperationCanceler
	gpuOperators           platformdomain.GPUOperatorRecorder
	omnistats              platformdomain.OmnistatRecorder
	deviceMetricsExporters platformdomain.DeviceMetricsExporterRecorder
	claims                 serverdomain.PlatformClaimStore
	exporterAssignments    platformdomain.DeviceMetricsExporterAssignments
	ownedLinks             []string
	templates              platformdomain.DeploymentTemplates
}

// PlatformServiceDeps is what a PlatformService is built from. Every field is required, in every
// process: a process that never calls the operation a field backs still passes a real
// implementation, or one that fails that operation loudly, so no cleanup is skipped because a
// process left a field out. NewPlatformService refuses a nil field.
type PlatformServiceDeps struct {
	// Transactor runs Delete and CompleteUninstall, and DeployService's acceptance, as one store
	// transaction each.
	Transactor store.Transactor
	Platforms  platformdomain.PlatformRepository
	Sites      sitedomain.SiteRepository
	Servers    serverdomain.ServerRepository
	// Lifecycle derives a Platform's lifecycle from its deploy and uninstall Workflows.
	Lifecycle platformdomain.LifecycleReader
	// Integrations deletes the credential Integration a Platform owns, on Delete and on a completed
	// uninstall.
	Integrations platformdomain.ManagedIntegrationCleaner
	// Canceler cancels the Platform's unfinished Workflows before Delete removes it, so their
	// resource ownership is released instead of left holding the member Servers.
	Canceler platformdomain.PlatformOperationCanceler
	// Claims releases the Platform's Platform Claims on Delete and on a completed uninstall, so its
	// Servers can be released or claimed again (decision 067); without it a removed Platform would
	// keep blocking its Servers.
	Claims serverdomain.PlatformClaimStore
	// GPUOperators lets a completed uninstall mark a managed GPU Operator absent, because removing
	// k0s removed the operator with it.
	GPUOperators platformdomain.GPUOperatorRecorder
	// Omnistats lets a completed uninstall mark a managed Omnistat absent, because uninstall-slurm
	// removed the exporter.
	Omnistats platformdomain.OmnistatRecorder
	// DeviceMetricsExporters does the same for a managed Device Metrics Exporter, and records the
	// GPU identity an install's completion found.
	DeviceMetricsExporters platformdomain.DeviceMetricsExporterRecorder
	// ExporterAssignments marks the device-metrics-exporter Software Assignments of a Slurm
	// Platform's claimed Servers absent once its uninstall removed the exporter (decision 068).
	ExporterAssignments platformdomain.DeviceMetricsExporterAssignments
	// OwnedMonitoringLinks names the Monitoring Links swallow registers itself for the monitoring
	// UIs it installs (RecordMonitoringLink). A completed uninstall removes them and keeps every
	// other link, which stays user-owned. The composition root owns the names, because which UIs a
	// Platform gets is the Platform type's; an empty list removes none.
	OwnedMonitoringLinks []string
	// Templates reads the Deployment Templates members were installed from, so a read can tell a
	// member that differs from its template now (status.memberTemplates).
	Templates platformdomain.DeploymentTemplates
}

// NewPlatformService constructs the platform application service. It returns an error naming
// every nil field of deps; the caller is the process assembly, which must fail to start on it.
func NewPlatformService(deps PlatformServiceDeps) (*PlatformService, error) {
	if err := requireDependencies("platform service", deps); err != nil {
		return nil, err
	}
	return &PlatformService{
		transactor: deps.Transactor, platforms: deps.Platforms, sites: deps.Sites, servers: deps.Servers,
		lifecycle: deps.Lifecycle, integrations: deps.Integrations, canceler: deps.Canceler, claims: deps.Claims,
		gpuOperators: deps.GPUOperators, omnistats: deps.Omnistats, deviceMetricsExporters: deps.DeviceMetricsExporters,
		exporterAssignments: deps.ExporterAssignments, ownedLinks: deps.OwnedMonitoringLinks,
		templates: deps.Templates,
	}, nil
}

// requireDependencies returns an error naming, in declaration order, every nil field of deps, or
// nil when there is none; service names the constructor in the message. deps must be a struct whose
// fields are all interfaces, pointers, funcs, or slices (a nil slice is missing; an empty one is
// not), so that a field added to it later is required as soon as it exists instead of being
// skipped by a list kept by hand.
func requireDependencies(service string, deps any) error {
	value := reflect.ValueOf(deps)
	var missing []string
	for i := range value.NumField() {
		if value.Field(i).IsNil() {
			missing = append(missing, value.Type().Field(i).Name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%s: missing required dependencies: %s", service, strings.Join(missing, ", "))
}

// RecordDeviceMetricsExporterGPUIdentity records the GPU identity a successful Device Metrics
// Exporter install found, fenced on recordID (the Workflow the record names) so a superseded
// Workflow's late result changes nothing. It is called from the install Task's completion, so a
// write failure fails that Task.
func (s *PlatformService) RecordDeviceMetricsExporterGPUIdentity(
	ctx context.Context,
	platformID, recordID string,
	identity platformdomain.GPUIdentity,
) error {
	_, err := s.deviceMetricsExporters.UpdateDeviceMetricsExporterGPUIdentity(ctx, platformID, recordID, identity, time.Now().UTC())
	return err
}

// RecordHardwareCounterNodes records each compute node's hardware counters outcome a successful
// install reported, fenced on recordID like the record's state, so a superseded Workflow's late
// result changes nothing. Nodes are kept sorted by Server id. It is called from the install Task's
// completion, so a write failure fails that Task and its retry records them again.
func (s *PlatformService) RecordHardwareCounterNodes(ctx context.Context, platformID, recordID string, nodes []platformdomain.HardwareCounterNode) error {
	sorted := slices.Clone(nodes)
	slices.SortFunc(sorted, func(a, b platformdomain.HardwareCounterNode) int { return strings.Compare(a.ServerID, b.ServerID) })
	_, err := s.omnistats.SetHardwareCounterNodes(ctx, platformID, recordID, sorted, time.Now().UTC())
	return err
}

// RecordRemediationOutcome records the Auto Node Remediation outcome a successful GPU Operator run
// reported, fenced on recordID like the record's state, so a superseded Workflow's late result
// changes nothing. Servers are kept sorted. It is called from the Task's completion, so a write
// failure fails that Task and its retry records the outcome again.
func (s *PlatformService) RecordRemediationOutcome(ctx context.Context, platformID, recordID string, outcome platformdomain.AutoNodeRemediationOutcome) error {
	outcome.VirtualFunctionServerIDs = slices.Sorted(slices.Values(outcome.VirtualFunctionServerIDs))
	outcome.ReportedAt = time.Now().UTC()
	_, err := s.gpuOperators.RecordRemediationOutcome(ctx, platformID, recordID, outcome)
	return err
}

// RecordMonitoringLink registers a monitoring UI swallow installed for the Platform as a
// Monitoring Link: it replaces the link of the same name, removes the links named in replaces
// (other names swallow registered for the same UI), and keeps every other link (glossary Monitoring
// Link). It is called from the install Task's completion, so a write failure fails that Task and
// its retry records the link again. A Platform that already holds the maximum number of other
// links cannot take it and returns ErrInvalidMonitoringLink.
func (s *PlatformService) RecordMonitoringLink(ctx context.Context, platformID string, link platformdomain.MonitoringLink, replaces []string) error {
	platform, err := s.platforms.FindByID(ctx, platformID)
	if err != nil {
		return err
	}
	kept := platformdomain.RemoveMonitoringLinks(platform.MonitoringLinks, replaces...)
	links, err := platformdomain.NormalizeMonitoringLinks(platformdomain.UpsertMonitoringLink(kept, link))
	if err != nil {
		return err
	}
	platform.MonitoringLinks = links
	platform.UpdatedAt = time.Now().UTC()
	return s.platforms.Update(ctx, platform)
}

// PlatformItem is the public platform projection.
type PlatformItem struct {
	ID                   string  `json:"id"`
	SiteID               string  `json:"siteId"`
	Name                 string  `json:"name"`
	Type                 string  `json:"type"`
	IntegrationID        *string `json:"integrationId"`
	Origin               string  `json:"origin"`
	LifecycleState       string  `json:"lifecycleState"`
	LifecycleOperationID *string `json:"lifecycleOperationId"`
	// Deployment is the non-secret topology intent recovered from durable Operation
	// provenance. It is null for registered platforms and incomplete legacy history.
	Deployment *PlatformDeploymentItem `json:"deployment"`
	// GPUStackOwner decides which subsystem installs GPU drivers. swallow refuses
	// operations that contradict it.
	GPUStackOwner string `json:"gpuStackOwner"`
	// MonitoringLinks are the user-registered links to the runtime's own monitoring UI.
	// Always an array (empty when none), so clients never branch on null.
	MonitoringLinks []MonitoringLinkItem `json:"monitoringLinks"`
	// GPUOperator is the swallow-managed GPU Operator, null when swallow never managed one here.
	GPUOperator *GPUOperatorItem `json:"gpuOperator"`
	// Omnistat is the swallow-managed Omnistat of a Slurm Platform, null when never installed.
	Omnistat *OmnistatItem `json:"omnistat"`
	// DeviceMetricsExporter is the swallow-managed Device Metrics Exporter of a Slurm Platform,
	// null when never installed.
	DeviceMetricsExporter *DeviceMetricsExporterItem `json:"deviceMetricsExporter"`
	// ContainerRuntime is the Slurm container runtime feature (docker-ce or podman), null when off.
	ContainerRuntime *string `json:"containerRuntime"`
	// GPUDriver is the user's amdgpu driver intent, null when none was requested.
	GPUDriver *GPUDriverItem `json:"gpuDriver"`
	// GPUGresType is the GRES type name a Slurm deploy gave every GPU node, null when it is
	// derived per node from the GPU architecture.
	GPUGresType *string `json:"gpuGresType"`
	// OCIContainers and PMIx are the Slurm native OCI container and host MPI features; false when
	// off (always for Kubernetes).
	OCIContainers bool             `json:"ociContainers"`
	PMIx          bool             `json:"pmix"`
	Sync          PlatformSyncItem `json:"sync"`
	// Generation is the spec generation, 0 before the Platform has a spec; Spec is its desired state
	// (null until the platform controller adopts a Platform deployed before specs existed) and
	// Status what swallow realized and judged for it.
	Generation int64              `json:"generation"`
	Spec       *PlatformSpecItem  `json:"spec"`
	Status     PlatformStatusItem `json:"status"`
	CreatedAt  string             `json:"createdAt"`
	UpdatedAt  string             `json:"updatedAt"`
}

// GPUDriverItem is the wire shape of a Platform's amdgpu driver intent (platforms.md, "GPU
// driver options"): the user's module options. Options a topology rule adds on a node are not
// listed here; the Workflow that loads the driver reports them.
type GPUDriverItem struct {
	ModuleOptions map[string]string `json:"moduleOptions"`
}

func toGPUDriverItem(settings platformdomain.GPUDriverSettings) *GPUDriverItem {
	if settings.Empty() {
		return nil
	}
	return &GPUDriverItem{ModuleOptions: settings.ModuleOptions}
}

// OmnistatItem is the wire shape of a Slurm Platform's swallow-managed Omnistat (platforms.md,
// "Omnistat"): the pinned version, how Prometheus and Grafana were installed and on which Server,
// the Omnistat State of the Workflow installing it, and its hardware counters.
type OmnistatItem struct {
	Enabled               bool                 `json:"enabled"`
	Version               string               `json:"version"`
	InstallMethod         string               `json:"installMethod"`
	ObservabilityServerID string               `json:"observabilityServerId"`
	State                 string               `json:"state"`
	HardwareCounters      HardwareCountersItem `json:"hardwareCounters"`
	LastWorkflowID        *string              `json:"lastWorkflowId"`
	UpdatedAt             string               `json:"updatedAt"`
}

// HardwareCountersItem is the wire shape of the record's hardware counters: the deployment's
// request and each compute node's outcome. Nodes is always an array, so a record written before the
// counters existed reads as requested false with no nodes.
type HardwareCountersItem struct {
	Requested bool                      `json:"requested"`
	Nodes     []HardwareCounterNodeItem `json:"nodes"`
}

// HardwareCounterNodeItem is one compute node's outcome; Reason is null while it collects.
type HardwareCounterNodeItem struct {
	ServerID string  `json:"serverId"`
	State    string  `json:"state"`
	Reason   *string `json:"reason"`
}

// DeviceMetricsExporterItem is the wire shape of a Slurm Platform's swallow-managed Device Metrics
// Exporter (platforms.md, "Device Metrics Exporter"): the pinned version, how Prometheus and
// Grafana were installed and on which Server, the Device Metrics Exporter State of the Workflow
// installing it, and the GPU identity a successful install found (null before one).
type DeviceMetricsExporterItem struct {
	Enabled               bool    `json:"enabled"`
	Version               string  `json:"version"`
	InstallMethod         string  `json:"installMethod"`
	ObservabilityServerID string  `json:"observabilityServerId"`
	State                 string  `json:"state"`
	GPUIdentity           *string `json:"gpuIdentity"`
	LastWorkflowID        *string `json:"lastWorkflowId"`
	UpdatedAt             string  `json:"updatedAt"`
}

// GPUOperatorItem is the wire shape of a Platform's swallow-managed GPU Operator (platforms.md,
// "Manage The GPU Operator"): the latest requested settings plus the GPU Operator State of the
// Workflow applying them, and the last run's Auto Node Remediation outcome (null before a run
// reported one). DRADriverVersion is null outside DRA mode.
type GPUOperatorItem struct {
	Enabled                    bool                            `json:"enabled"`
	Version                    string                          `json:"version"`
	AllocationMode             string                          `json:"allocationMode"`
	DRADriverVersion           *string                         `json:"draDriverVersion"`
	ResourceNaming             string                          `json:"resourceNaming"`
	NodeLabeller               bool                            `json:"nodeLabeller"`
	MetricsExporter            bool                            `json:"metricsExporter"`
	State                      string                          `json:"state"`
	LastWorkflowID             *string                         `json:"lastWorkflowId"`
	UpdatedAt                  string                          `json:"updatedAt"`
	AutoNodeRemediationOutcome *AutoNodeRemediationOutcomeItem `json:"autoNodeRemediationOutcome"`
}

// AutoNodeRemediationOutcomeItem is the wire shape of a GPU Operator run's Auto Node Remediation
// outcome. VirtualFunctionServerIDs is always an array.
type AutoNodeRemediationOutcomeItem struct {
	Active                   bool     `json:"active"`
	VirtualFunctionServerIDs []string `json:"virtualFunctionServerIds"`
	ReportedAt               string   `json:"reportedAt"`
}

// MonitoringLinkItem is the wire shape of one Monitoring Link, used both in the projection and
// as the PATCH replacement list.
type MonitoringLinkItem struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// PlatformDeploymentItem explains topology and workload co-location without exposing
// runner variables or conflating the Node Role with workload capability. LoginServerIDs names
// the Slurm login (submission) hosts, which are neither role assignments nor members; a read
// model resolves them to an address to tell the user which host to use to run the cluster.
type PlatformDeploymentItem struct {
	Topology        string                       `json:"topology"`
	RoleAssignments []PlatformRoleAssignmentItem `json:"roleAssignments"`
	LoginServerIDs  []string                     `json:"loginServerIds,omitempty"`
}

// PlatformRoleAssignmentItem is one deployment target's desired role and placement.
type PlatformRoleAssignmentItem struct {
	ServerID     string `json:"serverId"`
	Role         string `json:"role"`
	RunWorkloads bool   `json:"runWorkloads"`
}

// PlatformSyncItem is the platform membership freshness projection.
type PlatformSyncItem struct {
	LastStartedAt   *string `json:"lastStartedAt"`
	LastSucceededAt *string `json:"lastSucceededAt"`
	LastError       *string `json:"lastError"`
	MemberCount     int     `json:"memberCount"`
	// MatchedCount is how many members swallow could match to a server.
	MatchedCount int `json:"matchedCount"`
}

// CreatePlatformInput is the validated input for creating a Platform record.
//
// It is internal-only: the deploy use case calls it to create the record before launching the
// build Operation. There is no public register-existing route (decision 032), so it carries no
// integrationId — a Platform's credential Integration is attached later by its deployment.
type CreatePlatformInput struct {
	SiteID        string
	Name          string
	Type          string
	GPUStackOwner string
	// ContainerRuntime is the Slurm container runtime feature, empty when off. The deploy use case
	// validates it.
	ContainerRuntime platformdomain.ContainerRuntime
	// GPUDriver is the normalized amdgpu driver intent, empty when none was requested.
	GPUDriver platformdomain.GPUDriverSettings
	// GPUGresType is the validated Slurm GRES type override, empty when derived.
	GPUGresType string
	// OCIContainers and PMIx are the Slurm native OCI container and host MPI features.
	OCIContainers bool
	PMIx          bool
}

// ErrInvalidPlatform covers validation failures the delivery layer turns into a 400.
var ErrInvalidPlatform = errors.New("invalid platform")

// Create persists a Platform record without deployment provenance. Its origin becomes
// `deployed` once the caller launches a deploy Operation for it; a record left without an
// Operation would read as the legacy `registered` state, which no public route now produces.
func (s *PlatformService) Create(ctx context.Context, input CreatePlatformInput) (*PlatformItem, error) {
	platform, err := s.newPlatform(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := s.platforms.Create(ctx, platform); err != nil {
		return nil, err
	}
	item := toPlatformItem(platform, registeredLifecycle())
	if err := s.attachPool(ctx, platform, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// newPlatform validates input and builds the Platform record, with its id, without storing it.
// DeployService plans the deployment Workflow against this record first and stores it later,
// inside the transaction that accepts the deployment.
func (s *PlatformService) newPlatform(ctx context.Context, input CreatePlatformInput) (*platformdomain.Platform, error) {
	platformType := platformdomain.PlatformType(strings.TrimSpace(input.Type))
	if !platformType.Valid() {
		return nil, fmt.Errorf("%w: type must be one of %v", ErrInvalidPlatform, platformdomain.ValidPlatformTypes)
	}
	if strings.TrimSpace(input.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidPlatform)
	}

	owner := platformdomain.GPUStackOwner(strings.TrimSpace(input.GPUStackOwner))
	if !owner.Valid() {
		return nil, fmt.Errorf("%w: gpuStackOwner must be one of %v", ErrInvalidPlatform, platformdomain.ValidGPUStackOwners)
	}

	if _, err := s.sites.FindByID(ctx, input.SiteID); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	platform := &platformdomain.Platform{
		ID: uuid.NewString(), SiteID: input.SiteID, Name: strings.TrimSpace(input.Name),
		Type:             platformType,
		GPUStackOwner:    owner,
		ContainerRuntime: input.ContainerRuntime, GPUDriver: input.GPUDriver, GPUGresType: input.GPUGresType,
		OCIContainers: input.OCIContainers, PMIx: input.PMIx,
		CreatedAt: now, UpdatedAt: now,
	}
	return platform, nil
}

// List returns platforms with lifecycle states loaded in one operation query.
func (s *PlatformService) List(ctx context.Context, siteID string) ([]PlatformItem, error) {
	platforms, err := s.platforms.List(ctx, siteID)
	if err != nil {
		return nil, err
	}
	lifecycles, err := s.readLifecycles(ctx, platforms)
	if err != nil {
		return nil, err
	}

	items := make([]PlatformItem, 0, len(platforms))
	for _, platform := range platforms {
		item := toPlatformItem(platform, lifecycles[platform.ID])
		if err := s.attachPool(ctx, platform, &item); err != nil {
			return nil, err
		}
		if err := s.attachMemberTemplates(ctx, platform, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// Get returns one platform with its operation-derived lifecycle.
func (s *PlatformService) Get(ctx context.Context, id string) (*PlatformItem, error) {
	platform, err := s.platforms.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	lifecycle, err := s.readLifecycle(ctx, platform.ID)
	if err != nil {
		return nil, err
	}
	item := toPlatformItem(platform, lifecycle)
	if err := s.attachPool(ctx, platform, &item); err != nil {
		return nil, err
	}
	if err := s.attachMemberTemplates(ctx, platform, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// attachMemberTemplates lists the template each member was installed from, and whether the
// template still installs the same thing (its digest is unchanged). A Server that left the Platform
// is not listed, though its record stays until it is installed again.
func (s *PlatformService) attachMemberTemplates(ctx context.Context, platform *platformdomain.Platform, item *PlatformItem) error {
	digests := map[string]string{}
	for _, record := range platform.MemberTemplates {
		if !isMember(platform, record.ServerID) {
			continue
		}
		if _, read := digests[record.TemplateID]; !read {
			intent, err := s.templates.Find(ctx, record.TemplateID)
			if err != nil {
				return err
			}
			digests[record.TemplateID] = ""
			if intent != nil {
				digests[record.TemplateID] = intent.Digest
			}
		}
		item.Status.MemberTemplates = append(item.Status.MemberTemplates, MemberTemplateItem{
			ServerID: record.ServerID, TemplateID: record.TemplateID, DeployedAt: wire.Time(record.DeployedAt),
			MatchesTemplate: digests[record.TemplateID] != "" && digests[record.TemplateID] == record.Digest,
		})
	}
	return nil
}

// isMember reports whether serverID is a member of the Platform's spec or of its applied spec.
func isMember(platform *platformdomain.Platform, serverID string) bool {
	if platform.Spec != nil {
		if _, ok := platform.Spec.Member(serverID); ok {
			return true
		}
	}
	if applied := platform.Status.Applied; applied != nil {
		if _, ok := applied.Member(serverID); ok {
			return true
		}
	}
	return false
}

// PoolOf returns the Pool a Platform belongs to ("" for none) and whether the Platform exists, for
// authorization (identity-and-access.md §5).
func (s *PlatformService) PoolOf(ctx context.Context, platformID string) (string, bool, error) {
	return NewPoolResolver(s.platforms, s.claims, s.servers).PoolOf(ctx, platformID)
}

// attachPool sets the item's derived status.poolId.
func (s *PlatformService) attachPool(ctx context.Context, platform *platformdomain.Platform, item *PlatformItem) error {
	pool, err := NewPoolResolver(s.platforms, s.claims, s.servers).Pool(ctx, platform)
	if err != nil {
		return err
	}
	item.Status.PoolID = wire.String(pool)
	return nil
}

// UpdatePlatformInput contains the mutable policy fields. It intentionally excludes the
// credential Integration: that is set only by deployment, and letting it be repointed here
// would be a register-existing back door removed by decision 032.
type UpdatePlatformInput struct {
	Name          *string
	GPUStackOwner *string
	// MonitoringLinks replaces the whole list when non-nil; a pointer to an empty slice clears
	// it, and nil leaves it unchanged.
	MonitoringLinks *[]MonitoringLinkItem
}

// Update changes registration, policy, and Monitoring Links without changing lifecycle
// provenance. Every supplied field is validated before anything is written, so a request with
// one invalid field (ErrInvalidPlatform) changes nothing.
func (s *PlatformService) Update(ctx context.Context, id string, input UpdatePlatformInput) (*PlatformItem, error) {
	platform, err := s.platforms.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if input.Name != nil {
		if strings.TrimSpace(*input.Name) == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrInvalidPlatform)
		}
		platform.Name = strings.TrimSpace(*input.Name)
	}
	if input.GPUStackOwner != nil {
		owner := platformdomain.GPUStackOwner(strings.TrimSpace(*input.GPUStackOwner))
		if !owner.Valid() {
			return nil, fmt.Errorf("%w: gpuStackOwner must be one of %v",
				ErrInvalidPlatform, platformdomain.ValidGPUStackOwners)
		}
		if owner == platformdomain.GPUStackOwnerProvisioning && platform.GPUOperator.Managed() {
			return nil, fmt.Errorf("%w: Swallow manages a GPU Operator on this Platform; uninstall it before setting gpuStackOwner to provisioning",
				platformdomain.ErrGPUOperatorConflict)
		}
		platform.GPUStackOwner = owner
	}
	if input.MonitoringLinks != nil {
		requested := make([]platformdomain.MonitoringLink, len(*input.MonitoringLinks))
		for i, link := range *input.MonitoringLinks {
			requested[i] = platformdomain.MonitoringLink{Name: link.Name, URL: link.URL}
		}
		links, err := platformdomain.NormalizeMonitoringLinks(requested)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidPlatform, err)
		}
		platform.MonitoringLinks = links
	}
	platform.UpdatedAt = time.Now().UTC()

	if err := s.platforms.Update(ctx, platform); err != nil {
		return nil, err
	}
	lifecycle, err := s.readLifecycle(ctx, platform.ID)
	if err != nil {
		return nil, err
	}
	item := toPlatformItem(platform, lifecycle)
	if err := s.attachPool(ctx, platform, &item); err != nil {
		return nil, err
	}
	if err := s.attachMemberTemplates(ctx, platform, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// Delete removes the record and projections. It first cancels the platform's in-flight
// durable operations so their resource leases are released and the member servers are freed;
// leaving them would orphan work that blocks any later deploy or release on those hosts. The
// cancellation reaches Temporal, so it happens before, and outside, the transaction that then
// clears the memberships, releases the claims, deletes the owned Integration, and deletes the
// record: either all of those happen or none does.
func (s *PlatformService) Delete(ctx context.Context, id string) error {
	platform, err := s.platforms.FindByID(ctx, id)
	if err != nil {
		return err
	}
	lifecycle, err := s.readLifecycle(ctx, id)
	if err != nil {
		return err
	}
	if err := s.canceler.CancelActiveForPlatform(ctx, id); err != nil {
		return err
	}
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.clearMemberships(ctx, id); err != nil {
			return err
		}
		// The record is going away, so nothing can uninstall through it any more; its claims go
		// with it (the hosts are not changed, which is what Delete means).
		if err := s.claims.ReleasePlatformClaims(ctx, id); err != nil {
			return err
		}
		allowLegacy := lifecycle.Origin == platformdomain.PlatformOriginDeployed
		if err := s.integrations.DeleteForPlatform(ctx, platform, allowLegacy); err != nil {
			return err
		}
		return s.platforms.Delete(ctx, id)
	})
}

// markExportersRemoved marks the device-metrics-exporter Software Assignments of a Slurm
// Platform's claimed Servers absent. Kubernetes Platforms are skipped: their uninstall does not
// touch a standalone exporter.
func (s *PlatformService) markExportersRemoved(ctx context.Context, platform *platformdomain.Platform) error {
	if platform.Type != platformdomain.PlatformTypeSlurm {
		return nil
	}
	serverIDs, err := s.claims.ClaimedServerIDs(ctx, platform.ID)
	if err != nil || len(serverIDs) == 0 {
		return err
	}
	return s.exporterAssignments.MarkDeviceMetricsExporterRemoved(ctx, serverIDs)
}

// CompleteUninstall clears projections after a successful uninstall operation.
//
// A record deleted while the operation was running is already clean from this observer's
// perspective, so a missing platform is an idempotent success. That also makes a retried
// completion safe after deleteRecord already removed the record.
//
// deleteRecord is the user's uninstall-time choice (recorded on the Operation) to remove the
// Platform record once the cleanup succeeds. Unlike Delete it never cancels Operations: the
// caller is the uninstall's own success hook, and that uninstall is still the Workflow holding
// the targets, so canceling would turn a finished uninstall into a canceled one.
//
// The whole cleanup is one transaction (it makes no external call), so a failure leaves the
// Platform as it was and the caller's retry starts from a consistent record.
func (s *PlatformService) CompleteUninstall(ctx context.Context, id string, deleteRecord bool) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		return s.completeUninstall(ctx, id, deleteRecord)
	})
}

// completeUninstall is CompleteUninstall's unit of work; it must run inside a transaction.
func (s *PlatformService) completeUninstall(ctx context.Context, id string, deleteRecord bool) error {
	platform, err := s.platforms.FindByID(ctx, id)
	if errors.Is(err, platformdomain.ErrPlatformNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.clearMemberships(ctx, id); err != nil {
		return err
	}
	// uninstall-slurm removes the Device Metrics Exporter from every target whatever the feature
	// was, so the Servers' records go with it. They are named by the claims released below.
	if err := s.markExportersRemoved(ctx, platform); err != nil {
		return err
	}
	// The hosts no longer carry the platform, so its Servers are free to be released or claimed.
	if err := s.claims.ReleasePlatformClaims(ctx, id); err != nil {
		return err
	}
	if err := s.integrations.DeleteForPlatform(ctx, platform, true); err != nil {
		return err
	}
	platform.IntegrationID = ""
	platform.OwnedIntegrationID = ""
	platform.Sync = platformdomain.SyncState{}
	platform.UpdatedAt = time.Now().UTC()
	// The monitoring UIs swallow installed for the Platform left with it, so their shortcuts go too;
	// other links stay user-owned.
	platform.MonitoringLinks = platformdomain.RemoveMonitoringLinks(platform.MonitoringLinks, s.ownedLinks...)
	omnistatManaged := platform.Omnistat.Managed()
	exporterManaged := platform.DeviceMetricsExporter.Managed()
	if err := s.platforms.Update(ctx, platform); err != nil {
		return err
	}
	if omnistatManaged {
		// The record keeps its last workflow, so its own fence still matches.
		omnistat := *platform.Omnistat
		omnistat.State = platformdomain.OmnistatAbsent
		omnistat.UpdatedAt = platform.UpdatedAt
		if err := s.omnistats.SetOmnistat(ctx, id, &omnistat); err != nil {
			return err
		}
	}
	if exporterManaged {
		exporter := *platform.DeviceMetricsExporter
		exporter.State = platformdomain.DeviceMetricsExporterAbsent
		exporter.UpdatedAt = platform.UpdatedAt
		if err := s.deviceMetricsExporters.SetDeviceMetricsExporter(ctx, id, &exporter); err != nil {
			return err
		}
	}
	if platform.GPUOperator.Managed() {
		// k0s reset (or the release that wiped the hosts) removed the operator with the cluster.
		// The record keeps its last workflow, so its own fence still matches.
		operator := *platform.GPUOperator
		operator.State = platformdomain.GPUOperatorAbsent
		operator.UpdatedAt = platform.UpdatedAt
		operator.RemediationOutcome = nil
		if err := s.gpuOperators.SetGPUOperator(ctx, id, &operator, platformdomain.GPUStackOwnerProvisioning); err != nil {
			return err
		}
	}
	if err := s.platforms.UpdateSyncState(ctx, id, "", platformdomain.SyncState{}); err != nil {
		return err
	}
	if !deleteRecord {
		return nil
	}
	// Membership and the owned Integration are already gone above, which is everything Delete
	// removes besides the record itself. A user Delete racing this step leaves the same end
	// state, so a record that is already gone is not a failure.
	if err := s.platforms.Delete(ctx, id); err != nil && !errors.Is(err, platformdomain.ErrPlatformNotFound) {
		return err
	}
	return nil
}

func (s *PlatformService) clearMemberships(ctx context.Context, platformID string) error {
	members, err := s.servers.List(ctx, serverdomain.ListFilter{
		PlatformID: platformID, IncludeAbsent: true,
	})
	if err != nil {
		return err
	}
	for _, server := range members.Servers {
		if err := s.servers.SetMembership(ctx, server.ID, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *PlatformService) readLifecycles(
	ctx context.Context,
	platforms []*platformdomain.Platform,
) (map[string]platformdomain.LifecycleSnapshot, error) {
	result := make(map[string]platformdomain.LifecycleSnapshot, len(platforms))
	ids := make([]string, len(platforms))
	for i, platform := range platforms {
		ids[i] = platform.ID
		result[platform.ID] = registeredLifecycle()
	}
	if len(ids) == 0 {
		return result, nil
	}
	read, err := s.lifecycle.Read(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, lifecycle := range read {
		if _, expected := result[id]; expected {
			result[id] = lifecycle
		}
	}
	return result, nil
}

func (s *PlatformService) readLifecycle(ctx context.Context, platformID string) (platformdomain.LifecycleSnapshot, error) {
	result, err := s.lifecycle.Read(ctx, []string{platformID})
	if err != nil {
		return platformdomain.LifecycleSnapshot{}, err
	}
	lifecycle, ok := result[platformID]
	if !ok {
		return registeredLifecycle(), nil
	}
	return lifecycle, nil
}

func registeredLifecycle() platformdomain.LifecycleSnapshot {
	return platformdomain.LifecycleSnapshot{
		Origin: platformdomain.PlatformOriginRegistered,
		State:  platformdomain.PlatformLifecycleRegistered,
	}
}

func toPlatformItem(platform *platformdomain.Platform, lifecycle platformdomain.LifecycleSnapshot) PlatformItem {
	if lifecycle.Deployment == nil && lifecycle.Uninstall == nil && platform.Spec != nil &&
		platform.Spec.Desired == platformdomain.PlatformPresent && platform.Status.Applied == nil {
		// Created from a spec, its install waits on the Change Plan.
		lifecycle.Origin, lifecycle.State = platformdomain.PlatformOriginDeployed, platformdomain.PlatformLifecyclePlanned
	}
	if lifecycle.State == platformdomain.PlatformLifecycleDeployFailed && platform.Spec != nil &&
		platform.Spec.Desired == platformdomain.PlatformPresent && platform.Status.Applied != nil && platform.Status.Realizing == nil {
		// A convergent redeploy failed for a spec that is no longer wanted; the applied spec runs.
		lifecycle.State = platformdomain.PlatformLifecycleActive
	}
	return PlatformItem{
		ID: platform.ID, SiteID: platform.SiteID, Name: platform.Name,
		Type: string(platform.Type), IntegrationID: wire.String(platform.IntegrationID),
		Origin: string(lifecycle.Origin), LifecycleState: string(lifecycle.State),
		LifecycleOperationID:  wire.String(lifecycle.OperationID),
		Deployment:            toPlatformDeploymentItem(lifecycle.Deployment),
		GPUStackOwner:         string(platform.GPUStackOwner),
		MonitoringLinks:       toMonitoringLinkItems(platform.MonitoringLinks),
		GPUOperator:           toGPUOperatorItem(platform.GPUOperator),
		Omnistat:              toOmnistatItem(platform.Omnistat),
		DeviceMetricsExporter: toDeviceMetricsExporterItem(platform.DeviceMetricsExporter),
		ContainerRuntime:      wire.String(string(platform.ContainerRuntime)),
		GPUDriver:             toGPUDriverItem(platform.GPUDriver),
		GPUGresType:           wire.String(platform.GPUGresType),
		OCIContainers:         platform.OCIContainers, PMIx: platform.PMIx,
		Sync: PlatformSyncItem{
			LastStartedAt:   optionalTime(platform.Sync.LastStartedAt),
			LastSucceededAt: optionalTime(platform.Sync.LastSucceededAt),
			LastError:       wire.String(platform.Sync.LastError),
			MemberCount:     platform.Sync.MemberCount, MatchedCount: platform.Sync.MatchedCount,
		},
		Generation: platform.Generation, Spec: ToPlatformSpecItem(platform.Spec), Status: toPlatformStatusItem(platform.Status),
		CreatedAt: wire.Time(platform.CreatedAt), UpdatedAt: wire.Time(platform.UpdatedAt),
	}
}

func toPlatformDeploymentItem(operation *platformdomain.LifecycleOperation) *PlatformDeploymentItem {
	if operation == nil || operation.Intent == nil {
		return nil
	}
	assignments := make([]PlatformRoleAssignmentItem, len(operation.Intent.RoleAssignments))
	for i, assignment := range operation.Intent.RoleAssignments {
		assignments[i] = PlatformRoleAssignmentItem{
			ServerID: assignment.ServerID, Role: string(assignment.Role),
			RunWorkloads: assignment.RunWorkloads,
		}
	}
	return &PlatformDeploymentItem{
		Topology: string(operation.Intent.Topology), RoleAssignments: assignments,
		LoginServerIDs: operation.Intent.LoginServerIDs,
	}
}

// toGPUOperatorItem projects the record.
func toGPUOperatorItem(operator *platformdomain.GPUOperator) *GPUOperatorItem {
	if operator == nil {
		return nil
	}
	settings := operator.Settings
	return &GPUOperatorItem{
		Enabled: settings.Enabled, Version: settings.Version,
		AllocationMode:   string(settings.AllocationMode),
		DRADriverVersion: wire.String(settings.DRADriverVersion),
		ResourceNaming:   string(settings.ResourceNaming),
		NodeLabeller:     settings.NodeLabeller, MetricsExporter: settings.MetricsExporter,
		State:          string(operator.State),
		LastWorkflowID: wire.String(operator.LastWorkflowID), UpdatedAt: wire.Time(operator.UpdatedAt),
		AutoNodeRemediationOutcome: toAutoNodeRemediationOutcomeItem(operator.RemediationOutcome),
	}
}

func toAutoNodeRemediationOutcomeItem(outcome *platformdomain.AutoNodeRemediationOutcome) *AutoNodeRemediationOutcomeItem {
	if outcome == nil {
		return nil
	}
	servers := append([]string{}, outcome.VirtualFunctionServerIDs...)
	return &AutoNodeRemediationOutcomeItem{Active: outcome.Active, VirtualFunctionServerIDs: servers, ReportedAt: wire.Time(outcome.ReportedAt)}
}

// toOmnistatItem projects the record.
func toOmnistatItem(record *platformdomain.Omnistat) *OmnistatItem {
	if record == nil {
		return nil
	}
	return &OmnistatItem{
		Enabled: record.Enabled, Version: record.Version, InstallMethod: string(record.InstallMethod),
		ObservabilityServerID: record.ObservabilityServerID, State: string(record.State),
		HardwareCounters: toHardwareCountersItem(record.HardwareCounters),
		LastWorkflowID:   wire.String(record.LastWorkflowID), UpdatedAt: wire.Time(record.UpdatedAt),
	}
}

// toHardwareCountersItem projects the hardware counters, with nodes as a non-nil array.
func toHardwareCountersItem(counters platformdomain.HardwareCounters) HardwareCountersItem {
	nodes := make([]HardwareCounterNodeItem, len(counters.Nodes))
	for i, node := range counters.Nodes {
		nodes[i] = HardwareCounterNodeItem{ServerID: node.ServerID, State: string(node.State), Reason: wire.String(node.Reason)}
	}
	return HardwareCountersItem{Requested: counters.Requested, Nodes: nodes}
}

// toDeviceMetricsExporterItem projects the record.
func toDeviceMetricsExporterItem(exporter *platformdomain.DeviceMetricsExporter) *DeviceMetricsExporterItem {
	if exporter == nil {
		return nil
	}
	return &DeviceMetricsExporterItem{
		Enabled: exporter.Enabled, Version: exporter.Version, InstallMethod: string(exporter.InstallMethod),
		ObservabilityServerID: exporter.ObservabilityServerID, State: string(exporter.State),
		GPUIdentity:    wire.String(string(exporter.GPUIdentity)),
		LastWorkflowID: wire.String(exporter.LastWorkflowID), UpdatedAt: wire.Time(exporter.UpdatedAt),
	}
}

// toMonitoringLinkItems projects links as a non-nil array, so a Platform created before the
// field existed (or a fake repository that never set it) still serializes as [].
func toMonitoringLinkItems(links []platformdomain.MonitoringLink) []MonitoringLinkItem {
	items := make([]MonitoringLinkItem, len(links))
	for i, link := range links {
		items[i] = MonitoringLinkItem{Name: link.Name, URL: link.URL}
	}
	return items
}

func optionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	return wire.TimePtr(*t)
}

// CompleteMemberRemoval finishes the removal of members a scale-in drained, reconfigured out, and
// cleaned (decision 083): their membership is cleared, and the device-metrics-exporter records of those
// Servers are marked absent, because the node cleanup removed the exporter. Their Platform Claims
// follow the applied spec, which the platform controller releases once the scale-in succeeded. It is
// idempotent, so a retried Task repeats it safely; a Server that is gone is skipped.
func (s *PlatformService) CompleteMemberRemoval(ctx context.Context, platformID string, serverIDs []string) error {
	platform, err := s.platforms.FindByID(ctx, platformID)
	if errors.Is(err, platformdomain.ErrPlatformNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, id := range serverIDs {
		server, err := s.servers.FindByID(ctx, id)
		if errors.Is(err, serverdomain.ErrServerNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if server.Membership != nil && server.Membership.PlatformID == platformID {
			if err := s.servers.SetMembership(ctx, id, nil); err != nil {
				return err
			}
		}
	}
	if platform == nil || len(serverIDs) == 0 {
		return nil
	}
	// The scale-in's node cleanup removes the Device Metrics Exporter it composed.
	return s.exporterAssignments.MarkDeviceMetricsExporterRemoved(ctx, serverIDs)
}

package tests

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maple52046/swallow/internal/core/convergence"
	monitoringdomain "github.com/maple52046/swallow/internal/core/monitoring/domain"
	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	provisioningapp "github.com/maple52046/swallow/internal/core/provisioning/application"
	provisioningdomain "github.com/maple52046/swallow/internal/core/provisioning/domain"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	sitedomain "github.com/maple52046/swallow/internal/core/site/domain"
)

// --- server repository ---

type fakeServerRepo struct {
	mu        sync.Mutex
	servers   map[string]*serverdomain.Server
	deleteErr error
}

func newFakeServerRepo() *fakeServerRepo {
	return &fakeServerRepo{servers: make(map[string]*serverdomain.Server)}
}

func (r *fakeServerRepo) FindByID(_ context.Context, id string) (*serverdomain.Server, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok {
		return nil, serverdomain.ErrServerNotFound
	}
	return s, nil
}

func (r *fakeServerRepo) FindBySource(_ context.Context, source serverdomain.Source) (*serverdomain.Server, error) {
	for _, s := range r.servers {
		if s.Source == source {
			return s, nil
		}
	}
	return nil, serverdomain.ErrServerNotFound
}

// FindByHardware mirrors the production rule: only non-empty identifiers match, so a
// server with no serial number is not a candidate for every machine that also has none.
func (r *fakeServerRepo) FindByHardware(_ context.Context, hardware serverdomain.Hardware) ([]*serverdomain.Server, error) {
	systemUUID, serial, macs := hardware.Identifiers()
	if systemUUID == "" && serial == "" && len(macs) == 0 {
		return nil, nil
	}

	var matches []*serverdomain.Server
	for _, s := range r.servers {
		if systemUUID != "" && s.Hardware.SystemUUID == systemUUID {
			matches = append(matches, s)
			continue
		}
		if serial != "" && s.Hardware.SerialNumber == serial {
			matches = append(matches, s)
			continue
		}
		if macsIntersect(s.Hardware.MACAddresses, macs) {
			matches = append(matches, s)
		}
	}
	return matches, nil
}

func macsIntersect(a, b []string) bool {
	for _, left := range a {
		if left == "" {
			continue
		}
		for _, right := range b {
			if left == right {
				return true
			}
		}
	}
	return false
}

func (r *fakeServerRepo) List(_ context.Context, filter serverdomain.ListFilter) (serverdomain.ListResult, error) {
	var all []*serverdomain.Server
	for _, s := range r.servers {
		if filter.IDs != nil && !containsString(filter.IDs, s.ID) {
			continue
		}
		if filter.RestrictPools && !containsString(filter.PoolIDs, s.Spec.PoolID) {
			continue
		}
		if filter.SiteID != "" && s.Source.SiteID != filter.SiteID {
			continue
		}
		if filter.IntegrationID != "" && s.Source.IntegrationID != filter.IntegrationID {
			continue
		}
		if filter.ProvisioningState != "" {
			if s.Provisioning == nil || s.Provisioning.State != filter.ProvisioningState {
				continue
			}
		}
		if filter.PlatformID != "" {
			if s.Membership == nil || s.Membership.PlatformID != filter.PlatformID {
				continue
			}
		}
		if filter.Tag != "" && !containsString(s.Observed.Tags, filter.Tag) {
			continue
		}
		if !filter.IncludeAbsent && s.Absent {
			continue
		}
		if filter.Keyword != "" && !matchesKeyword(s, filter.Keyword) {
			continue
		}
		all = append(all, s)
	}

	// Sorted so that pagination assertions are stable, matching the production sort.
	sortServersByHostname(all)

	total := len(all)
	start := filter.Offset
	if start > total {
		start = total
	}
	end := total
	if filter.Limit > 0 && start+filter.Limit < total {
		end = start + filter.Limit
	}

	return serverdomain.ListResult{Servers: all[start:end], Total: total}, nil
}

// containsString reports whether value is present in list, used by the fake repo to
// mirror MongoDB's scalar-against-array tag match.
func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func sortServersByHostname(servers []*serverdomain.Server) {
	for i := 1; i < len(servers); i++ {
		for j := i; j > 0; j-- {
			left, right := servers[j-1], servers[j]
			if left.Observed.Hostname < right.Observed.Hostname ||
				(left.Observed.Hostname == right.Observed.Hostname && left.ID <= right.ID) {
				break
			}
			servers[j-1], servers[j] = right, left
		}
	}
}

func (r *fakeServerRepo) Upsert(_ context.Context, server *serverdomain.Server) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.servers[server.ID]
	if ok {
		// Membership is owned by the platform context and must survive a reconcile,
		// exactly as the Mongo implementation leaves it untouched.
		server.Membership = existing.Membership
		// GPUs are written by the inventory sweep on their own cadence, so a reconcile
		// Upsert must preserve them just as the Mongo implementation does by keeping them
		// out of its $set.
		server.Observed.GPUs = existing.Observed.GPUs
		// The Server Default User is swallow-owned and written only by SetDefaultUser; the Mongo
		// Upsert leaves it out of its $set.
		server.DefaultUser = existing.DefaultUser
		// The desired-state parts and the origin are written only through
		// ServerConvergenceStore; the Mongo Upsert leaves them out of its $set.
		server.Origin = existing.Origin
		server.Generation = existing.Generation
		server.Spec = existing.Spec
		server.Convergence = existing.Convergence
		if !existing.CreatedAt.IsZero() {
			server.CreatedAt = existing.CreatedAt
		}
	}
	r.servers[server.ID] = server
	return nil
}

var _ serverdomain.ServerConvergenceStore = (*fakeServerRepo)(nil)

func (r *fakeServerRepo) UpdateSpec(_ context.Context, id string, expected int64, spec serverdomain.ServerSpec) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok {
		return 0, serverdomain.ErrServerNotFound
	}
	if s.Generation != expected {
		return 0, serverdomain.ErrSpecConflict
	}
	s.Spec, s.Generation = spec, expected+1
	return s.Generation, nil
}

func (r *fakeServerRepo) AdoptSpec(_ context.Context, id string, spec serverdomain.ServerSpec) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok || s.Generation != 0 {
		return false, nil
	}
	s.Spec, s.Generation = spec, 1
	return true, nil
}

func (r *fakeServerRepo) SetConvergence(_ context.Context, id string, status serverdomain.ServerConvergence) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Convergence = status
	return nil
}

func (r *fakeServerRepo) SetObservedTags(_ context.Context, id string, tags, automatic []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Observed.Tags, s.Observed.AutomaticTags = tags, automatic
	return nil
}

func (r *fakeServerRepo) SetObservedPlacement(_ context.Context, id string, zone, pool string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Observed.ProviderZone, s.Observed.ProviderResourcePool = zone, pool
	return nil
}

func (r *fakeServerRepo) CountSpecPlacement(_ context.Context, zoneID, poolID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, s := range r.servers {
		if (zoneID != "" && s.Spec.ZoneID == zoneID) || (poolID != "" && s.Spec.PoolID == poolID) {
			count++
		}
	}
	return count, nil
}

func (r *fakeServerRepo) SetOrigin(_ context.Context, id string, origin serverdomain.Origin) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Origin = origin
	return nil
}

func (r *fakeServerRepo) SetGPUs(_ context.Context, id string, gpus []serverdomain.GPU) error {
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Observed.GPUs = gpus
	return nil
}

func (r *fakeServerRepo) MarkAbsent(_ context.Context, integrationID string, seenBefore time.Time) ([]string, error) {
	var marked []string
	for _, s := range r.servers {
		if s.Source.IntegrationID != integrationID || s.Absent {
			continue
		}
		if s.LastSeenAt.Before(seenBefore) {
			s.Absent = true
			marked = append(marked, s.ID)
		}
	}
	return marked, nil
}

func (r *fakeServerRepo) SetMembership(_ context.Context, id string, membership *serverdomain.MembershipStatus) error {
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Membership = membership
	return nil
}

func (r *fakeServerRepo) SetDeployment(_ context.Context, id string, deployment *serverdomain.DeploymentStatus) error {
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.Deployment = deployment
	return nil
}

func (r *fakeServerRepo) SetDefaultUser(_ context.Context, id string, user string) error {
	s, ok := r.servers[id]
	if !ok {
		return serverdomain.ErrServerNotFound
	}
	s.DefaultUser = user
	return nil
}

func (r *fakeServerRepo) CountByIntegration(_ context.Context, integrationID string) (int, error) {
	count := 0
	for _, s := range r.servers {
		if s.Source.IntegrationID == integrationID {
			count++
		}
	}
	return count, nil
}

func (r *fakeServerRepo) Delete(_ context.Context, id string) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	if _, ok := r.servers[id]; !ok {
		return serverdomain.ErrServerNotFound
	}
	delete(r.servers, id)
	return nil
}

// --- site and integration repositories ---

type fakeSiteRepo struct {
	sites map[string]*sitedomain.Site
}

func newFakeSiteRepo() *fakeSiteRepo {
	return &fakeSiteRepo{sites: make(map[string]*sitedomain.Site)}
}

func (r *fakeSiteRepo) Create(_ context.Context, site *sitedomain.Site) error {
	for _, existing := range r.sites {
		if existing.Name == site.Name {
			return sitedomain.ErrSiteNameTaken
		}
	}
	r.sites[site.ID] = site
	return nil
}

// fakeSiteLookup answers monitoringapp.SiteLookup from the fake Site store.
type fakeSiteLookup struct{ sites *fakeSiteRepo }

func (l fakeSiteLookup) SiteExists(ctx context.Context, siteID string) (bool, error) {
	_, err := l.sites.FindByID(ctx, siteID)
	return err == nil, nil
}

func (r *fakeSiteRepo) FindByID(_ context.Context, id string) (*sitedomain.Site, error) {
	site, ok := r.sites[id]
	if !ok {
		return nil, sitedomain.ErrSiteNotFound
	}
	return site, nil
}

func (r *fakeSiteRepo) List(_ context.Context) ([]*sitedomain.Site, error) {
	sites := make([]*sitedomain.Site, 0, len(r.sites))
	for _, site := range r.sites {
		sites = append(sites, site)
	}
	return sites, nil
}

func (r *fakeSiteRepo) Update(_ context.Context, site *sitedomain.Site) error {
	if _, ok := r.sites[site.ID]; !ok {
		return sitedomain.ErrSiteNotFound
	}
	for id, existing := range r.sites {
		if id != site.ID && existing.Name == site.Name {
			return sitedomain.ErrSiteNameTaken
		}
	}
	r.sites[site.ID] = site
	return nil
}

func (r *fakeSiteRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.sites[id]; !ok {
		return sitedomain.ErrSiteNotFound
	}
	delete(r.sites, id)
	return nil
}

// fakeIntegrationRepo keeps credentials in a separate map, mirroring the production
// property that a credential is never part of the integration struct.
type fakeIntegrationRepo struct {
	integrations map[string]*sitedomain.Integration
	credentials  map[string]string
}

func newFakeIntegrationRepo() *fakeIntegrationRepo {
	return &fakeIntegrationRepo{
		integrations: make(map[string]*sitedomain.Integration),
		credentials:  make(map[string]string),
	}
}

func (r *fakeIntegrationRepo) Create(_ context.Context, integration *sitedomain.Integration, credential string) error {
	// Names are unique within a Site, as the store's site_name index enforces.
	for _, existing := range r.integrations {
		if existing.SiteID == integration.SiteID && existing.Name == integration.Name {
			return sitedomain.ErrIntegrationNameTaken
		}
	}
	r.integrations[integration.ID] = integration
	if credential != "" {
		r.credentials[integration.ID] = credential
	}
	return nil
}

func (r *fakeIntegrationRepo) FindByID(_ context.Context, id string) (*sitedomain.Integration, error) {
	integration, ok := r.integrations[id]
	if !ok {
		return nil, sitedomain.ErrIntegrationNotFound
	}
	return integration, nil
}

func (r *fakeIntegrationRepo) List(_ context.Context, filter sitedomain.IntegrationFilter) ([]*sitedomain.Integration, error) {
	var matches []*sitedomain.Integration
	for _, integration := range r.integrations {
		if filter.SiteID != "" && integration.SiteID != filter.SiteID {
			continue
		}
		if filter.Kind != "" && integration.Kind != filter.Kind {
			continue
		}
		if filter.EnabledOnly && !integration.Enabled {
			continue
		}
		matches = append(matches, integration)
	}
	return matches, nil
}

func (r *fakeIntegrationRepo) Update(_ context.Context, integration *sitedomain.Integration) error {
	if _, ok := r.integrations[integration.ID]; !ok {
		return sitedomain.ErrIntegrationNotFound
	}
	r.integrations[integration.ID] = integration
	return nil
}

func (r *fakeIntegrationRepo) ReplaceCredential(_ context.Context, id, credential string) error {
	if _, ok := r.integrations[id]; !ok {
		return sitedomain.ErrIntegrationNotFound
	}
	r.credentials[id] = credential
	return nil
}

func (r *fakeIntegrationRepo) Credential(_ context.Context, id string) (string, error) {
	if _, ok := r.integrations[id]; !ok {
		return "", sitedomain.ErrIntegrationNotFound
	}
	credential, ok := r.credentials[id]
	if !ok {
		return "", sitedomain.ErrCredentialNotSet
	}
	return credential, nil
}

func (r *fakeIntegrationRepo) UpdateSyncState(_ context.Context, id string, state sitedomain.SyncState) error {
	integration, ok := r.integrations[id]
	if !ok {
		return sitedomain.ErrIntegrationNotFound
	}
	integration.Sync = state
	return nil
}

func (r *fakeIntegrationRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.integrations[id]; !ok {
		return sitedomain.ErrIntegrationNotFound
	}
	delete(r.integrations, id)
	delete(r.credentials, id)
	return nil
}

// --- provisioning provider ---

type fakeProvider struct {
	mu                    sync.Mutex
	machines              map[string]*provisioningdomain.Machine
	machineErr            error
	images                []*provisioningdomain.OSImage
	listErr               error
	imageErr              error
	deployErr             error
	deployErrByMachine    map[string]error
	readinessErrByMachine map[string]error
	deleteErr             error
	deployDelay           time.Duration
	activeDeploys         int
	maxActiveDeploys      int
	// capabilities defaults to the MAAS adapter's, so a test only sets it when the
	// point of the test is a provisioner that cannot do something.
	capabilities provisioningdomain.ProviderCapabilities

	// gpus answers ListGPUs by machine ID, so the inventory sweep can be exercised
	// without a real device inventory.
	gpus   map[string][]provisioningdomain.GPU
	gpuErr error
	// detail is what GetMachineDetail returns; detailErr forces a failure.
	detail         *provisioningdomain.MachineDetail
	detailErr      error
	events         []provisioningdomain.MachineEvent
	eventsErr      error
	eventMachineID string
	eventLimit     int
	// actionErr forces every capability action to fail, for testing error propagation.
	actionErr error

	deployRequests        []provisioningdomain.DeployRequest
	networkConfigureCalls []string
	releaseRequests       []provisioningdomain.ReleaseRequest
	releaseCalls          []string
	deleteCalls           []string
	deleteImageErr        error
	deletedImages         [][2]string
	uploadImageErr        error
	validateUploadErr     error
	uploadedImages        []provisioningdomain.UploadOSImageRequest
	// autoTags marks tag names reported by ListTags as automatic and not removable (a tag computed
	// from a rule) and refused by AddTag, so the auto-tag path can be exercised. maintainedTags marks
	// automatic tags the provider maintains without a rule, which ListTags reports removable.
	// ensuredTags records EnsureTag calls and tagErr forces every tag call to fail; tagChangeErr
	// fails only RemoveTag, DeleteTag, and RenameTag, so a catalog read still succeeds.
	autoTags       map[string]bool
	maintainedTags map[string]bool
	ensuredTags    []string
	tagErr         error
	tagChangeErr   error
	// actions records every capability action taken, as "op machineID", so a test can
	// assert the provider was driven correctly.
	actions []string
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{
		machines: make(map[string]*provisioningdomain.Machine),
		images: []*provisioningdomain.OSImage{
			{ID: "ubuntu/jammy", Name: "Ubuntu 22.04 LTS", OSSystem: "ubuntu", Release: "jammy", Architecture: "amd64", Complete: true},
		},
		gpus:                  make(map[string][]provisioningdomain.GPU),
		deployErrByMachine:    make(map[string]error),
		readinessErrByMachine: make(map[string]error),
		autoTags:              make(map[string]bool),
		maintainedTags:        make(map[string]bool),
		// The full set, matching the MAAS adapter, so capability assertions succeed by
		// default; a test that needs an incapable provisioner uses minimalProvider.
		capabilities: provisioningdomain.ProviderCapabilities{
			EphemeralDeploy:      true,
			DeploymentReadiness:  true,
			Power:                true,
			HardwareValidation:   true,
			StateActions:         true,
			MachineDetail:        true,
			HardwareInventory:    true,
			MachineRemoval:       true,
			ReleaseOptions:       true,
			NetworkConfiguration: true,
			ImageRemoval:         true,
			ImageUpload:          true,
			Tagging:              true,
		},
	}
}

func (p *fakeProvider) withMachine(machine *provisioningdomain.Machine) *fakeProvider {
	p.machines[machine.ID] = machine
	return p
}

func (p *fakeProvider) Name() string { return "maas" }

func (p *fakeProvider) Capabilities() provisioningdomain.ProviderCapabilities {
	return p.capabilities
}

// recordAction stands in for a state-changing MAAS operation: it notes the call and
// returns the machine as it would look afterwards.
func (p *fakeProvider) recordAction(op, machineID string) (*provisioningdomain.Machine, error) {
	if p.actionErr != nil {
		return nil, p.actionErr
	}
	machine, ok := p.machines[machineID]
	if !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}
	p.actions = append(p.actions, op+" "+machineID)
	updated := *machine
	return &updated, nil
}

func (p *fakeProvider) ListGPUs(_ context.Context, machineID string) ([]provisioningdomain.GPU, error) {
	if p.gpuErr != nil {
		return nil, p.gpuErr
	}
	return p.gpus[machineID], nil
}

func (p *fakeProvider) GetMachineDetail(_ context.Context, machineID string) (*provisioningdomain.MachineDetail, error) {
	if p.detailErr != nil {
		return nil, p.detailErr
	}
	if _, ok := p.machines[machineID]; !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}
	if p.detail != nil {
		return p.detail, nil
	}
	return &provisioningdomain.MachineDetail{}, nil
}

func (p *fakeProvider) ListMachineEvents(_ context.Context, machineID string, limit int) ([]provisioningdomain.MachineEvent, error) {
	p.eventMachineID = machineID
	p.eventLimit = limit
	if p.eventsErr != nil {
		return nil, p.eventsErr
	}
	if _, ok := p.machines[machineID]; !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}
	return p.events, nil
}

func (p *fakeProvider) PowerOn(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	m, err := p.recordAction("power_on", machineID)
	if err == nil {
		m.PowerState = provisioningdomain.PowerStateOn
	}
	return m, err
}

func (p *fakeProvider) PowerOff(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	m, err := p.recordAction("power_off", machineID)
	if err == nil {
		m.PowerState = provisioningdomain.PowerStateOff
	}
	return m, err
}

func (p *fakeProvider) QueryPowerState(_ context.Context, machineID string) (provisioningdomain.PowerState, error) {
	if p.actionErr != nil {
		return provisioningdomain.PowerStateUnknown, p.actionErr
	}
	if m, ok := p.machines[machineID]; ok {
		return m.PowerState, nil
	}
	return provisioningdomain.PowerStateUnknown, provisioningdomain.ErrMachineNotFound
}

func (p *fakeProvider) Inspect(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("inspect", machineID)
}

func (p *fakeProvider) Test(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("test", machineID)
}

func (p *fakeProvider) Abort(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("abort", machineID)
}

func (p *fakeProvider) OverrideFailedTesting(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("override_failed_testing", machineID)
}

func (p *fakeProvider) Lock(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	machine, err := p.recordAction("lock", machineID)
	if err != nil {
		return nil, err
	}
	machine.Locked = true
	p.machines[machineID].Locked = true
	return machine, nil
}

func (p *fakeProvider) Unlock(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	machine, err := p.recordAction("unlock", machineID)
	if err != nil {
		return nil, err
	}
	machine.Locked = false
	p.machines[machineID].Locked = false
	return machine, nil
}

func (p *fakeProvider) MarkBroken(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("mark_broken", machineID)
}

func (p *fakeProvider) MarkFixed(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("mark_fixed", machineID)
}

func (p *fakeProvider) EnterRescueMode(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("rescue_mode", machineID)
}

func (p *fakeProvider) ExitRescueMode(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	return p.recordAction("exit_rescue_mode", machineID)
}

func (p *fakeProvider) DeleteMachine(_ context.Context, machineID string) error {
	if p.deleteErr != nil {
		return p.deleteErr
	}
	if _, ok := p.machines[machineID]; !ok {
		return provisioningdomain.ErrMachineNotFound
	}
	p.deleteCalls = append(p.deleteCalls, machineID)
	delete(p.machines, machineID)
	return nil
}

// ListTags reports the union of every machine's tags plus any ensured and automatic tags, flagging
// a tag registered in autoTags or maintainedTags as automatic, and one in autoTags as not removable.
func (p *fakeProvider) ListTags(_ context.Context) ([]provisioningdomain.MachineTag, error) {
	if p.tagErr != nil {
		return nil, p.tagErr
	}
	seen := map[string]bool{}
	var tags []provisioningdomain.MachineTag
	add := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		tags = append(tags, provisioningdomain.MachineTag{
			Name:      name,
			Editable:  !p.autoTags[name] && !p.maintainedTags[name],
			Removable: !p.autoTags[name],
		})
	}
	for _, machine := range p.machines {
		for _, tag := range machine.Tags {
			add(tag)
		}
	}
	for _, tag := range p.ensuredTags {
		add(tag)
	}
	for tag := range p.autoTags {
		add(tag)
	}
	for tag := range p.maintainedTags {
		add(tag)
	}
	return tags, nil
}

// DeleteTag drops the tag from the catalog and every machine; an absent tag is satisfied.
func (p *fakeProvider) DeleteTag(_ context.Context, name string) error {
	if err := errors.Join(p.tagErr, p.tagChangeErr); err != nil {
		return err
	}
	p.actions = append(p.actions, "deleteTag "+name)
	for _, machine := range p.machines {
		machine.Tags = withoutTag(machine.Tags, name)
	}
	p.ensuredTags = withoutTag(p.ensuredTags, name)
	delete(p.autoTags, name)
	delete(p.maintainedTags, name)
	return nil
}

// RenameTag renames the tag on every machine and in the catalog, merging into an existing tag of
// the new name; an absent tag is satisfied.
func (p *fakeProvider) RenameTag(_ context.Context, from, to string) error {
	if err := errors.Join(p.tagErr, p.tagChangeErr); err != nil {
		return err
	}
	p.actions = append(p.actions, "renameTag "+from+" "+to)
	rename := func(tags []string) []string {
		if !containsTag(tags, from) {
			return tags
		}
		tags = withoutTag(tags, from)
		if !containsTag(tags, to) {
			tags = append(tags, to)
		}
		return tags
	}
	for _, machine := range p.machines {
		machine.Tags = rename(machine.Tags)
	}
	p.ensuredTags = rename(p.ensuredTags)
	return nil
}

// EnsureTag records the ensured manual tag; a repeated ensure is harmless.
func (p *fakeProvider) EnsureTag(_ context.Context, name string) error {
	if p.tagErr != nil {
		return p.tagErr
	}
	p.ensuredTags = append(p.ensuredTags, name)
	return nil
}

// AddTag assigns the tag to each machine (idempotently), refusing an automatic tag the way MAAS
// refuses update_nodes on a tag with a definition.
func (p *fakeProvider) AddTag(_ context.Context, name string, machineIDs []string) error {
	if p.tagErr != nil {
		return p.tagErr
	}
	if p.autoTags[name] {
		return &provisioningdomain.ProviderError{
			Kind:   provisioningdomain.ProviderErrorRejected,
			Detail: "Cannot add nodes to a tag that has a definition.",
		}
	}
	p.actions = append(p.actions, "addTag "+name)
	for _, id := range machineIDs {
		machine, ok := p.machines[id]
		if !ok {
			return provisioningdomain.ErrMachineNotFound
		}
		if !containsTag(machine.Tags, name) {
			machine.Tags = append(machine.Tags, name)
		}
	}
	return nil
}

// RemoveTag unassigns the tag from each machine, refusing a tag computed from a rule (autoTags) the
// way the server-tags contract says swallow must never send one.
func (p *fakeProvider) RemoveTag(_ context.Context, name string, machineIDs []string) error {
	if err := errors.Join(p.tagErr, p.tagChangeErr); err != nil {
		return err
	}
	if p.autoTags[name] {
		return &provisioningdomain.ProviderError{
			Kind:   provisioningdomain.ProviderErrorRejected,
			Detail: "Cannot remove nodes from a tag that has a definition.",
		}
	}
	p.actions = append(p.actions, "removeTag "+name)
	for _, id := range machineIDs {
		machine, ok := p.machines[id]
		if !ok {
			return provisioningdomain.ErrMachineNotFound
		}
		machine.Tags = withoutTag(machine.Tags, name)
	}
	return nil
}

func containsTag(tags []string, name string) bool {
	for _, tag := range tags {
		if tag == name {
			return true
		}
	}
	return false
}

func withoutTag(tags []string, name string) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag != name {
			out = append(out, tag)
		}
	}
	return out
}

func (p *fakeProvider) DeleteOSImage(_ context.Context, imageID, architecture string) error {
	if p.deleteImageErr != nil {
		return p.deleteImageErr
	}
	p.deletedImages = append(p.deletedImages, [2]string{imageID, architecture})
	return nil
}

// ValidateOSImageUpload accepts every intent unless a test set validateUploadErr, standing in for
// an adapter that refuses a file type before any content is sent.
func (p *fakeProvider) ValidateOSImageUpload(provisioningdomain.UploadOSImageRequest) error {
	return p.validateUploadErr
}

// UploadOSImage records the upload and returns the created image as MAAS would classify it: an
// uploaded resource surfaces with osystem "custom", so the delivery test can assert the provider
// — not the caller — decides the classification. The content is drained like a real adapter
// streams it once.
func (p *fakeProvider) UploadOSImage(_ context.Context, req provisioningdomain.UploadOSImageRequest) (*provisioningdomain.OSImage, error) {
	if req.Content != nil {
		// A real adapter wraps a broken read of the content in its own error; the service
		// reports the content error in its place.
		if _, err := io.Copy(io.Discard, req.Content); err != nil {
			return nil, &provisioningdomain.ProviderError{Kind: provisioningdomain.ProviderErrorUnavailable,
				Detail: "Reading the upload stream failed before the image was fully sent.", Err: err}
		}
	}
	if p.uploadImageErr != nil {
		return nil, p.uploadImageErr
	}
	p.uploadedImages = append(p.uploadedImages, req)
	name := req.Title
	if name == "" {
		name = req.Name
	}
	return &provisioningdomain.OSImage{
		ID:           req.Name,
		Name:         name,
		OSSystem:     "custom",
		Release:      req.Name,
		Architecture: req.Architecture,
		SizeBytes:    req.Size,
	}, nil
}

// minimalProvider implements only the base OSProvisioningProvider, standing in for a
// provisioner that offers none of the optional capabilities. It is how the "refused, not
// silently dropped" path is tested.
type minimalProvider struct {
	machines map[string]*provisioningdomain.Machine
}

func (p *minimalProvider) Name() string { return "minimal" }
func (p *minimalProvider) Capabilities() provisioningdomain.ProviderCapabilities {
	return provisioningdomain.ProviderCapabilities{}
}
func (p *minimalProvider) Probe(_ context.Context) (provisioningdomain.ProviderInfo, error) {
	return provisioningdomain.ProviderInfo{Name: "minimal"}, nil
}
func (p *minimalProvider) ListMachines(_ context.Context, _ provisioningdomain.MachineFilter) ([]*provisioningdomain.Machine, error) {
	return nil, nil
}
func (p *minimalProvider) GetMachine(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	if m, ok := p.machines[machineID]; ok {
		return m, nil
	}
	return nil, provisioningdomain.ErrMachineNotFound
}
func (p *minimalProvider) ListOSImages(_ context.Context) ([]*provisioningdomain.OSImage, error) {
	return nil, nil
}
func (p *minimalProvider) Deploy(_ context.Context, _ provisioningdomain.DeployRequest) (*provisioningdomain.Machine, error) {
	return nil, nil
}
func (p *minimalProvider) Release(_ context.Context, _ string) (*provisioningdomain.Machine, error) {
	return nil, nil
}

func (p *fakeProvider) Probe(_ context.Context) (provisioningdomain.ProviderInfo, error) {
	return provisioningdomain.ProviderInfo{Name: "maas", DisplayName: "Ubuntu MAAS", Version: "3.6.1"}, nil
}

func (p *fakeProvider) ListMachines(_ context.Context, _ provisioningdomain.MachineFilter) ([]*provisioningdomain.Machine, error) {
	if p.listErr != nil {
		return nil, p.listErr
	}
	machines := make([]*provisioningdomain.Machine, 0, len(p.machines))
	for _, machine := range p.machines {
		machines = append(machines, machine)
	}
	return machines, nil
}

func (p *fakeProvider) GetMachine(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	if p.machineErr != nil {
		return nil, p.machineErr
	}
	machine, ok := p.machines[machineID]
	if !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}
	return machine, nil
}

func (p *fakeProvider) ListNetworkSubnets(_ context.Context) ([]provisioningdomain.NetworkSubnet, error) {
	return []provisioningdomain.NetworkSubnet{{
		ID:             "subnet-1",
		Name:           "management",
		CIDR:           "192.0.2.0/24",
		GatewayAddress: "192.0.2.1",
		Managed:        true,
	}}, nil
}

func (p *fakeProvider) InspectNetwork(_ context.Context, machineID string) (*provisioningdomain.MachineNetwork, error) {
	if _, ok := p.machines[machineID]; !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}
	return &provisioningdomain.MachineNetwork{
		MachineID: machineID,
		Interfaces: []provisioningdomain.NetworkInterface{{
			ID:            "interface-1",
			Name:          "eth0",
			MACAddress:    "52:54:00:00:00:01",
			Boot:          true,
			PhysicalState: provisioningdomain.PhysicalLinkUp,
			State:         provisioningdomain.NetworkStateProviderManaged,
			ProviderMode:  "AUTO",
			Links: []provisioningdomain.NetworkLink{{
				ID:           "link-1",
				State:        provisioningdomain.NetworkStateProviderManaged,
				ProviderMode: "AUTO",
				SubnetID:     "subnet-1",
				SubnetName:   "management",
				CIDR:         "192.0.2.0/24",
			}},
			AvailableSubnets: []provisioningdomain.NetworkSubnet{{
				ID:             "subnet-1",
				Name:           "management",
				CIDR:           "192.0.2.0/24",
				GatewayAddress: "192.0.2.1",
				Managed:        true,
			}},
		}},
	}, nil
}

func (p *fakeProvider) ConfigureNetworkLink(
	_ context.Context,
	machineID string,
	req provisioningdomain.NetworkLinkRequest,
) (*provisioningdomain.MachineNetwork, error) {
	p.mu.Lock()
	p.networkConfigureCalls = append(p.networkConfigureCalls, machineID)
	p.mu.Unlock()
	network, err := p.InspectNetwork(context.Background(), machineID)
	if err != nil {
		return nil, err
	}
	state := provisioningdomain.NetworkStateDHCP
	providerMode := "DHCP"
	if req.Mode == provisioningdomain.NetworkLinkStatic {
		state = provisioningdomain.NetworkStateStatic
		providerMode = "STATIC"
	} else if req.Mode == provisioningdomain.NetworkLinkLinkOnly {
		state = provisioningdomain.NetworkStateLinkOnly
		providerMode = "LINK_UP"
	}
	network.Interfaces[0].State = state
	network.Interfaces[0].ProviderMode = providerMode
	network.Interfaces[0].Links = []provisioningdomain.NetworkLink{{
		ID:             "link-1",
		State:          state,
		ProviderMode:   providerMode,
		SubnetID:       req.SubnetID,
		SubnetName:     "management",
		CIDR:           "192.0.2.0/24",
		IPAddress:      strings.TrimSpace(req.IPAddress),
		DefaultGateway: req.DefaultGateway,
	}}
	return network, nil
}

func (p *fakeProvider) UnlinkNetwork(
	_ context.Context,
	machineID, _, _ string,
) (*provisioningdomain.MachineNetwork, error) {
	network, err := p.InspectNetwork(context.Background(), machineID)
	if err != nil {
		return nil, err
	}
	network.Interfaces[0].State = provisioningdomain.NetworkStateUnconfigured
	network.Interfaces[0].ProviderMode = ""
	network.Interfaces[0].Links = nil
	return network, nil
}

func (p *fakeProvider) ValidateDeploymentTarget(_ context.Context, machineID string) error {
	if err := p.readinessErrByMachine[machineID]; err != nil {
		return err
	}
	return nil
}

func (p *fakeProvider) ListOSImages(_ context.Context) ([]*provisioningdomain.OSImage, error) {
	if p.imageErr != nil {
		return nil, p.imageErr
	}
	return p.images, nil
}

func (p *fakeProvider) Deploy(_ context.Context, req provisioningdomain.DeployRequest) (*provisioningdomain.Machine, error) {
	p.mu.Lock()
	p.activeDeploys++
	if p.activeDeploys > p.maxActiveDeploys {
		p.maxActiveDeploys = p.activeDeploys
	}
	delay := p.deployDelay
	deployErr := p.deployErr
	machineErr := p.deployErrByMachine[req.MachineID]
	machine, ok := p.machines[req.MachineID]
	if ok && deployErr == nil && machineErr == nil {
		p.deployRequests = append(p.deployRequests, req)
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.activeDeploys--
		p.mu.Unlock()
	}()
	if delay > 0 {
		time.Sleep(delay)
	}
	if deployErr != nil {
		return nil, deployErr
	}
	if machineErr != nil {
		return nil, machineErr
	}
	if !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}

	deploying := *machine
	deploying.Status = provisioningdomain.MachineStatusDeploying
	deploying.ProviderStatus = "Deploying"
	deploying.OSSystem = req.OSSystem
	deploying.DistroSeries = req.DistroSeries
	// Mirrored the way a provisioner does: what was asked for becomes an observable
	// property of the machine, which is what the axis then projects.
	deploying.Ephemeral = req.Ephemeral
	return &deploying, nil
}

func (p *fakeProvider) Release(_ context.Context, machineID string) (*provisioningdomain.Machine, error) {
	machine, ok := p.machines[machineID]
	if !ok {
		return nil, provisioningdomain.ErrMachineNotFound
	}
	p.releaseCalls = append(p.releaseCalls, machineID)

	released := *machine
	released.Status = provisioningdomain.MachineStatusReady
	released.ProviderStatus = "Ready"
	return &released, nil
}

func (p *fakeProvider) ReleaseWithOptions(ctx context.Context, req provisioningdomain.ReleaseRequest) (*provisioningdomain.Machine, error) {
	p.releaseRequests = append(p.releaseRequests, req)
	return p.Release(ctx, req.MachineID)
}

// --- platforms ---

type fakePlatformRepo struct {
	platforms map[string]*platformdomain.Platform
}

func newFakePlatformRepo() *fakePlatformRepo {
	return &fakePlatformRepo{platforms: make(map[string]*platformdomain.Platform)}
}

func (r *fakePlatformRepo) Create(_ context.Context, platform *platformdomain.Platform) error {
	for _, existing := range r.platforms {
		if existing.SiteID == platform.SiteID && existing.Name == platform.Name {
			return platformdomain.ErrPlatformNameTaken
		}
	}
	r.platforms[platform.ID] = platform
	return nil
}

func (r *fakePlatformRepo) FindByID(_ context.Context, id string) (*platformdomain.Platform, error) {
	platform, ok := r.platforms[id]
	if !ok {
		return nil, platformdomain.ErrPlatformNotFound
	}
	return platform, nil
}

func (r *fakePlatformRepo) List(_ context.Context, siteID string) ([]*platformdomain.Platform, error) {
	var matches []*platformdomain.Platform
	for _, platform := range r.platforms {
		if siteID != "" && platform.SiteID != siteID {
			continue
		}
		matches = append(matches, platform)
	}
	return matches, nil
}

func (r *fakePlatformRepo) Update(_ context.Context, platform *platformdomain.Platform) error {
	if _, ok := r.platforms[platform.ID]; !ok {
		return platformdomain.ErrPlatformNotFound
	}
	r.platforms[platform.ID] = platform
	return nil
}

func (r *fakePlatformRepo) RecordMemberTemplates(_ context.Context, platformID string, records []platformdomain.MemberTemplateRecord) error {
	platform, ok := r.platforms[platformID]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	for _, record := range records {
		kept := platform.MemberTemplates[:0]
		for _, existing := range platform.MemberTemplates {
			if existing.ServerID != record.ServerID {
				kept = append(kept, existing)
			}
		}
		platform.MemberTemplates = append(kept, record)
	}
	return nil
}

func (r *fakePlatformRepo) UpdateSyncState(
	_ context.Context, id, integrationID string, state platformdomain.SyncState,
) error {
	platform, ok := r.platforms[id]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	if platform.IntegrationID != integrationID {
		return platformdomain.ErrPlatformNotFound
	}
	platform.Sync = state
	return nil
}

func (r *fakePlatformRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.platforms[id]; !ok {
		return platformdomain.ErrPlatformNotFound
	}
	delete(r.platforms, id)
	return nil
}

// executingLauncher stands in for the durable provisioning launcher together with the worker that
// runs its Workflows: an OS deployment runs DeployServersUseCase.Execute and a release runs
// ReleaseServerUseCase.ExecuteWithOptions, the use cases the provision-os and release-os Tasks
// run, synchronously and in the request. It keeps the last deployment result, so tests drive the
// current routes and still see each target's outcome.
type executingLauncher struct {
	provisioningapp.DurableOperationLauncher
	deployments    *provisioningapp.DeployServersUseCase
	release        *provisioningapp.ReleaseServerUseCase
	lastDeployment *provisioningapp.DeployServersResult
	launched       int
}

func (l *executingLauncher) LaunchDeployment(ctx context.Context, input provisioningapp.DeployServersInput, _, _ string) (*provisioningapp.OperationReference, error) {
	result, err := l.deployments.Execute(ctx, input)
	if err != nil {
		return nil, err
	}
	l.lastDeployment = result
	l.launched++
	return &provisioningapp.OperationReference{OperationID: fmt.Sprintf("operation-%d", l.launched)}, nil
}

func (l *executingLauncher) LaunchRelease(ctx context.Context, inputs []provisioningapp.ReleaseServerInput, _ provisioningapp.RecoveryLaunchOptions, _, _ string) (*provisioningapp.OperationReference, error) {
	for _, input := range inputs {
		if _, err := l.release.ExecuteWithOptions(ctx, input); err != nil {
			return nil, err
		}
	}
	l.launched++
	return &provisioningapp.OperationReference{OperationID: fmt.Sprintf("operation-%d", l.launched)}, nil
}

// fakeDeploymentLauncher records the last launch and returns a fixed operation id, so
// platform deployment HTTP tests can assert acceptance without an operation backend.
type fakeDeploymentLauncher struct {
	lastLaunch  *platformdomain.DeploymentLaunch
	operationID string
	err         error
}

// fakePreparedDeployment is the opaque plan fakeDeploymentLauncher hands back.
type fakePreparedDeployment struct {
	launch platformdomain.DeploymentLaunch
}

func (d fakePreparedDeployment) OperationID() string { return d.launch.OperationID }

func (l *fakeDeploymentLauncher) PrepareDeployment(_ context.Context, launch platformdomain.DeploymentLaunch) (platformdomain.PreparedWorkflow, error) {
	if l.err != nil {
		return nil, l.err
	}
	return fakePreparedDeployment{launch: launch}, nil
}

func (l *fakeDeploymentLauncher) PersistDeployment(_ context.Context, prepared platformdomain.PreparedWorkflow) (string, error) {
	launchCopy := prepared.(fakePreparedDeployment).launch
	l.lastLaunch = &launchCopy
	if l.operationID == "" {
		return "operation-deploy-1", nil
	}
	return l.operationID, nil
}

type fakePlatformReader struct {
	members []platformdomain.Member
	err     error
}

func (r *fakePlatformReader) ListMembers(_ context.Context) ([]platformdomain.Member, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.members, nil
}

type fakeReaderFactory struct {
	readers map[string]*fakePlatformReader
	err     error
}

func newFakeReaderFactory() *fakeReaderFactory {
	return &fakeReaderFactory{readers: make(map[string]*fakePlatformReader)}
}

func (f *fakeReaderFactory) For(_ context.Context, platform *platformdomain.Platform) (platformdomain.PlatformReader, error) {
	if f.err != nil {
		return nil, f.err
	}
	reader, ok := f.readers[platform.ID]
	if !ok {
		return nil, platformdomain.ErrNoPlatformIntegration
	}
	return reader, nil
}

// fakeKubernetesClient records explorer writes and answers reads with canned data so the HTTP
// explorer routes can be exercised without a live cluster.
type fakeKubernetesClient struct {
	summary      platformdomain.KubernetesClusterSummary
	nodes        []platformdomain.KubernetesNode
	namespaces   []platformdomain.KubernetesNamespace
	applications []platformdomain.KubernetesApplication
	application  *platformdomain.KubernetesApplication
	pods         []platformdomain.KubernetesPod
	logs         string
	applyResults []platformdomain.KubernetesApplyResult
	deletedNS    []string
	cordoned     map[string]bool
	scaledTo     map[string]int
	restarted    []string
	deletedApps  []string
	deletedPods  []string
	createdNS    []string
}

func newFakeKubernetesClient() *fakeKubernetesClient {
	return &fakeKubernetesClient{cordoned: map[string]bool{}, scaledTo: map[string]int{}}
}

func (c *fakeKubernetesClient) Summary(context.Context) (*platformdomain.KubernetesClusterSummary, error) {
	summary := c.summary
	return &summary, nil
}

func (c *fakeKubernetesClient) ListNodes(context.Context) ([]platformdomain.KubernetesNode, error) {
	return c.nodes, nil
}

func (c *fakeKubernetesClient) SetNodeSchedulable(_ context.Context, name string, schedulable bool) (*platformdomain.KubernetesNode, error) {
	c.cordoned[name] = !schedulable
	return &platformdomain.KubernetesNode{Name: name, Role: "worker", Ready: true, Unschedulable: !schedulable}, nil
}

func (c *fakeKubernetesClient) ListNamespaces(context.Context) ([]platformdomain.KubernetesNamespace, error) {
	return c.namespaces, nil
}

func (c *fakeKubernetesClient) CreateNamespace(_ context.Context, name string) (*platformdomain.KubernetesNamespace, error) {
	c.createdNS = append(c.createdNS, name)
	return &platformdomain.KubernetesNamespace{Name: name, Phase: "Active"}, nil
}

func (c *fakeKubernetesClient) DeleteNamespace(_ context.Context, name string) error {
	c.deletedNS = append(c.deletedNS, name)
	return nil
}

func (c *fakeKubernetesClient) ListApplications(context.Context, string, bool) ([]platformdomain.KubernetesApplication, error) {
	return c.applications, nil
}

func (c *fakeKubernetesClient) GetApplication(_ context.Context, _, _, _ string) (*platformdomain.KubernetesApplication, error) {
	if c.application == nil {
		return &platformdomain.KubernetesApplication{}, nil
	}
	return c.application, nil
}

func (c *fakeKubernetesClient) DeleteApplication(_ context.Context, _, kind, name string) error {
	c.deletedApps = append(c.deletedApps, kind+"/"+name)
	return nil
}

func (c *fakeKubernetesClient) ScaleApplication(_ context.Context, _, kind, name string, replicas int) (*platformdomain.KubernetesApplication, error) {
	c.scaledTo[kind+"/"+name] = replicas
	return &platformdomain.KubernetesApplication{Kind: kind, Name: name, Replicas: replicas}, nil
}

func (c *fakeKubernetesClient) RestartApplication(_ context.Context, _, kind, name string) error {
	c.restarted = append(c.restarted, kind+"/"+name)
	return nil
}

func (c *fakeKubernetesClient) ListPods(context.Context, string, bool) ([]platformdomain.KubernetesPod, error) {
	return c.pods, nil
}

func (c *fakeKubernetesClient) PodLogs(_ context.Context, _, _, container string, _ int) (string, string, error) {
	return container, c.logs, nil
}

func (c *fakeKubernetesClient) DeletePod(_ context.Context, _, name string) error {
	c.deletedPods = append(c.deletedPods, name)
	return nil
}

func (c *fakeKubernetesClient) ListServices(context.Context, string, bool) ([]platformdomain.KubernetesService, error) {
	return nil, nil
}

func (c *fakeKubernetesClient) ListIngresses(context.Context, string, bool) ([]platformdomain.KubernetesIngress, error) {
	return nil, nil
}

func (c *fakeKubernetesClient) ListConfigMaps(context.Context, string, bool) ([]platformdomain.KubernetesConfigResource, error) {
	return nil, nil
}

func (c *fakeKubernetesClient) ListSecrets(context.Context, string, bool) ([]platformdomain.KubernetesConfigResource, error) {
	return nil, nil
}

func (c *fakeKubernetesClient) ListPersistentVolumeClaims(context.Context, string, bool) ([]platformdomain.KubernetesPersistentVolumeClaim, error) {
	return nil, nil
}

func (c *fakeKubernetesClient) Apply(context.Context, string, bool) ([]platformdomain.KubernetesApplyResult, error) {
	return c.applyResults, nil
}

// fakeKubernetesClientFactory resolves platforms to a single shared fake client (or an error),
// so a test can assert the explorer wiring without a live cluster.
type fakeKubernetesClientFactory struct {
	client *fakeKubernetesClient
	err    error
}

func newFakeKubernetesClientFactory() *fakeKubernetesClientFactory {
	return &fakeKubernetesClientFactory{client: newFakeKubernetesClient()}
}

func (f *fakeKubernetesClientFactory) For(context.Context, *platformdomain.Platform) (platformdomain.KubernetesClusterClient, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.client, nil
}

// --- monitoring ---

// fakeQuerier stands in for one Site's Prometheus. It answers by metric name (and by exporter for
// up reads), so a test describes what the store returns without the adapter's PromQL, and it
// records every read so a test can check what the core asked for.
type fakeQuerier struct {
	// samples answers current-value reads and series history reads, keyed by metric name; up
	// answers exporter up reads, keyed by exporter.
	samples map[string][]monitoringdomain.Sample
	series  map[string][]monitoringdomain.Series
	up      map[string][]monitoringdomain.Sample
	err     error
	// currentReads, historyReads, and upReads record each read in call order.
	currentReads []fakeMetricRead
	historyReads []fakeMetricRead
	upReads      []fakeMetricRead
}

// fakeMetricRead is one read the core asked a fakeQuerier for. name is the metric (or, for an up
// read, the exporter); aggregate is set only for a combined history read.
type fakeMetricRead struct {
	name      string
	aggregate monitoringdomain.ScopeAggregate
	servers   []string
	window    monitoringdomain.TimeRange
}

func newFakeQuerier() *fakeQuerier {
	return &fakeQuerier{
		samples: make(map[string][]monitoringdomain.Sample),
		series:  make(map[string][]monitoringdomain.Series),
		up:      make(map[string][]monitoringdomain.Sample),
	}
}

func (q *fakeQuerier) Current(
	_ context.Context, metric monitoringdomain.Metric, servers monitoringdomain.ServerSet,
) ([]monitoringdomain.Sample, error) {
	q.currentReads = append(q.currentReads, fakeMetricRead{name: metric.Name, servers: servers.IDs()})
	if q.err != nil {
		return nil, q.err
	}
	return q.samples[metric.Name], nil
}

func (q *fakeQuerier) History(
	_ context.Context, metric monitoringdomain.Metric, servers monitoringdomain.ServerSet,
	window monitoringdomain.TimeRange, combined bool,
) ([]monitoringdomain.Series, error) {
	read := fakeMetricRead{name: metric.Name, servers: servers.IDs(), window: window}
	if combined {
		read.aggregate = metric.Aggregate
	}
	q.historyReads = append(q.historyReads, read)
	if q.err != nil {
		return nil, q.err
	}
	return q.series[metric.Name], nil
}

func (q *fakeQuerier) ExporterUp(
	_ context.Context, exporter string, servers monitoringdomain.ServerSet,
) ([]monitoringdomain.Sample, error) {
	q.upReads = append(q.upReads, fakeMetricRead{name: exporter, servers: servers.IDs()})
	if q.err != nil {
		return nil, q.err
	}
	return q.up[exporter], nil
}

// ExporterUpWithin answers like ExporterUp: the fake has no scrape history, so a test that needs a
// windowed answer sets it in up.
func (q *fakeQuerier) ExporterUpWithin(
	_ context.Context, exporter string, servers monitoringdomain.ServerSet, window time.Duration,
) ([]monitoringdomain.Sample, error) {
	q.upReads = append(q.upReads, fakeMetricRead{name: exporter, servers: servers.IDs(),
		window: monitoringdomain.TimeRange{Start: time.Now().Add(-window), End: time.Now()}})
	if q.err != nil {
		return nil, q.err
	}
	return q.up[exporter], nil
}

// fakeScopeResolver stands in for the composition-root adapter that resolves Pools, Zones, and
// Platforms to Servers. members is keyed by "<kind>/<id>"; an unknown key is ErrScopeNotFound.
type fakeScopeResolver struct {
	members map[string][]string
	calls   []string
}

func (r *fakeScopeResolver) ResolveScope(
	_ context.Context, kind monitoringdomain.ScopeKind, id string,
) ([]string, error) {
	key := string(kind) + "/" + id
	r.calls = append(r.calls, key)
	ids, ok := r.members[key]
	if !ok {
		return nil, monitoringdomain.ErrScopeNotFound
	}
	return ids, nil
}

func (q *fakeQuerier) Name() string { return "prometheus" }

type fakeAlertSource struct {
	alerts   []*monitoringdomain.Alert
	err      error
	silences []monitoringdomain.SilenceRequest
}

func (s *fakeAlertSource) ListAlerts(_ context.Context) ([]*monitoringdomain.Alert, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.alerts, nil
}

func (s *fakeAlertSource) Silence(_ context.Context, req monitoringdomain.SilenceRequest) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	s.silences = append(s.silences, req)
	return "silence-1", nil
}

type fakeMonitoringFactory struct {
	querier    *fakeQuerier
	alerts     *fakeAlertSource
	querierErr error
	alertsErr  error
	grafanaURL string
}

// everyServerInSite places every Server in one Site, so tests that do not care about Sites reach
// the one fake Prometheus.
type everyServerInSite struct{ siteID string }

func (r everyServerInSite) SitesOf(_ context.Context, serverIDs []string) (map[string]string, error) {
	sites := make(map[string]string, len(serverIDs))
	for _, id := range serverIDs {
		sites[id] = r.siteID
	}
	return sites, nil
}

// fixedServerSites places the listed Servers in their Sites and knows no others.
type fixedServerSites map[string]string

func (r fixedServerSites) SitesOf(_ context.Context, serverIDs []string) (map[string]string, error) {
	sites := map[string]string{}
	for _, id := range serverIDs {
		if site, ok := r[id]; ok {
			sites[id] = site
		}
	}
	return sites, nil
}

// perSiteMonitoringFactory gives each Site its own fake Prometheus; a Site without one has no
// metrics Integration.
type perSiteMonitoringFactory map[string]*fakeQuerier

func (f perSiteMonitoringFactory) Querier(_ context.Context, siteID string) (monitoringdomain.MetricsQuerier, error) {
	if querier, ok := f[siteID]; ok {
		return querier, nil
	}
	return nil, monitoringdomain.ErrNoMetricsIntegration
}

func (f perSiteMonitoringFactory) Alerts(context.Context, string) (monitoringdomain.AlertSource, error) {
	return nil, monitoringdomain.ErrNoAlertSource
}

func newFakeMonitoringFactory() *fakeMonitoringFactory {
	return &fakeMonitoringFactory{
		querier: newFakeQuerier(),
		alerts:  &fakeAlertSource{},
	}
}

func (f *fakeMonitoringFactory) Querier(_ context.Context, _ string) (monitoringdomain.MetricsQuerier, error) {
	if f.querierErr != nil {
		return nil, f.querierErr
	}
	return f.querier, nil
}

func (f *fakeMonitoringFactory) Alerts(_ context.Context, _ string) (monitoringdomain.AlertSource, error) {
	if f.alertsErr != nil {
		return nil, f.alertsErr
	}
	return f.alerts, nil
}

func (f *fakeMonitoringFactory) GrafanaURL(_ context.Context, _ string) string {
	return f.grafanaURL
}

// fakeProviderFactory resolves integration IDs to providers, standing in for the real
// factory's credential lookup and adapter selection.
type fakeProviderFactory struct {
	providers map[string]provisioningdomain.OSProvisioningProvider
	err       error
}

func newFakeProviderFactory() *fakeProviderFactory {
	return &fakeProviderFactory{providers: make(map[string]provisioningdomain.OSProvisioningProvider)}
}

func (f *fakeProviderFactory) For(_ context.Context, integrationID string) (provisioningdomain.OSProvisioningProvider, error) {
	if f.err != nil {
		return nil, f.err
	}
	provider, ok := f.providers[integrationID]
	if !ok {
		return nil, sitedomain.ErrIntegrationNotFound
	}
	return provider, nil
}

// fakeLifecycleReader supplies the operation-derived platform projection to HTTP tests.
type fakeLifecycleReader struct {
	snapshots map[string]platformdomain.LifecycleSnapshot
}

func newFakeLifecycleReader() *fakeLifecycleReader {
	return &fakeLifecycleReader{snapshots: make(map[string]platformdomain.LifecycleSnapshot)}
}

func (r *fakeLifecycleReader) Read(
	_ context.Context,
	platformIDs []string,
) (map[string]platformdomain.LifecycleSnapshot, error) {
	result := make(map[string]platformdomain.LifecycleSnapshot, len(platformIDs))
	for _, id := range platformIDs {
		if snapshot, ok := r.snapshots[id]; ok {
			result[id] = snapshot
		} else {
			result[id] = platformdomain.LifecycleSnapshot{
				Origin: platformdomain.PlatformOriginRegistered,
				State:  platformdomain.PlatformLifecycleRegistered,
			}
		}
	}
	return result, nil
}

type fakeUninstallLauncher struct {
	lastLaunch  *platformdomain.UninstallLaunch
	operationID string
	err         error
}

func (l *fakeUninstallLauncher) LaunchUninstall(
	_ context.Context,
	launch platformdomain.UninstallLaunch,
) (string, error) {
	if l.err != nil {
		return "", l.err
	}
	copy := launch
	l.lastLaunch = &copy
	if l.operationID == "" {
		return "operation-uninstall-1", nil
	}
	return l.operationID, nil
}

type fakeActiveServerWorkReader struct {
	work map[string]provisioningapp.ActiveServerWork
	err  error
}

func (r *fakeActiveServerWorkReader) ActiveWork(
	_ context.Context,
	serverID string,
) (provisioningapp.ActiveServerWork, error) {
	if r.err != nil {
		return provisioningapp.ActiveServerWork{}, r.err
	}
	return r.work[serverID], nil
}

// serverStatusOf returns the status block of a Server as the API sends it (decision 071), failing
// loudly rather than with a nil map when the item is not a Server.
func serverStatusOf(item map[string]any) map[string]any {
	status, ok := item["status"].(map[string]any)
	if !ok {
		panic(fmt.Sprintf("not a Server representation (no status block): %v", item))
	}
	return status
}

// WriteSpec implements platformdomain.PlatformSpecStore as a compare-and-set on the generation.
func (r *fakePlatformRepo) WriteSpec(_ context.Context, id string, expected int64, spec platformdomain.PlatformSpec) (int64, error) {
	platform, ok := r.platforms[id]
	if !ok {
		return 0, platformdomain.ErrPlatformNotFound
	}
	if platform.Generation != expected {
		return 0, platformdomain.ErrGenerationConflict
	}
	stored := spec.Clone()
	platform.Spec, platform.Generation = &stored, expected+1
	return platform.Generation, nil
}

// WriteStatus implements platformdomain.PlatformSpecStore.
func (r *fakePlatformRepo) WriteStatus(_ context.Context, id string, status platformdomain.PlatformStatus) error {
	platform, ok := r.platforms[id]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	platform.Status = status
	return nil
}

// fakeChangePlanRepo keeps Change Plans in memory, at most one unfinished per resource.
type fakeChangePlanRepo struct{ plans []*convergence.ChangePlan }

func (r *fakeChangePlanRepo) Create(_ context.Context, plan *convergence.ChangePlan) error {
	if _, err := r.FindUnfinished(context.Background(), plan.Resource); err == nil {
		return convergence.ErrChangePlanConflict
	}
	stored := *plan
	r.plans = append(r.plans, &stored)
	return nil
}

func (r *fakeChangePlanRepo) FindByID(_ context.Context, id string) (*convergence.ChangePlan, error) {
	for _, plan := range r.plans {
		if plan.ID == id {
			copied := *plan
			return &copied, nil
		}
	}
	return nil, convergence.ErrChangePlanNotFound
}

func (r *fakeChangePlanRepo) FindUnfinished(_ context.Context, resource convergence.ResourceRef) (*convergence.ChangePlan, error) {
	for _, plan := range r.plans {
		if plan.Resource == resource && plan.State.Unfinished() {
			copied := *plan
			return &copied, nil
		}
	}
	return nil, convergence.ErrChangePlanNotFound
}

func (r *fakeChangePlanRepo) List(_ context.Context, filter convergence.ChangePlanFilter) ([]*convergence.ChangePlan, error) {
	var out []*convergence.ChangePlan
	for _, plan := range r.plans {
		if (filter.Resource.Kind == "" || plan.Resource.Kind == filter.Resource.Kind) &&
			(filter.Resource.ID == "" || plan.Resource.ID == filter.Resource.ID) &&
			(len(filter.States) == 0 || slices.Contains(filter.States, plan.State)) {
			copied := *plan
			out = append(out, &copied)
		}
	}
	return out, nil
}

func (r *fakeChangePlanRepo) ListExpired(context.Context, time.Time) ([]*convergence.ChangePlan, error) {
	return nil, nil
}

func (r *fakeChangePlanRepo) Transition(_ context.Context, id string, from []convergence.ChangePlanState, to convergence.ChangePlanState, transition convergence.PlanTransition) error {
	for _, plan := range r.plans {
		if plan.ID == id {
			if !slices.Contains(from, plan.State) {
				return convergence.ErrChangePlanState
			}
			plan.State, plan.WorkflowID = to, transition.WorkflowID
			return nil
		}
	}
	return convergence.ErrChangePlanNotFound
}

// matchesKeyword is the servers-list keyword rule: a case-insensitive literal substring of the
// hostname, FQDN, an address, the serial number, or the system UUID.
func matchesKeyword(s *serverdomain.Server, keyword string) bool {
	keyword = strings.ToLower(keyword)
	fields := append([]string{s.Observed.Hostname, s.Observed.FQDN, s.Hardware.SerialNumber, s.Hardware.SystemUUID}, s.Observed.Addresses...)
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), keyword) {
			return true
		}
	}
	return false
}

// fakeIntegrationDependents answers CheckDeletable with blocking and records whose records were
// removed.
type fakeIntegrationDependents struct {
	blocking error
	removed  []string
}

func (f *fakeIntegrationDependents) CheckDeletable(context.Context, string) error { return f.blocking }

func (f *fakeIntegrationDependents) RemoveRecords(_ context.Context, integrationID string) error {
	f.removed = append(f.removed, integrationID)
	return nil
}

// --- Platform dependencies the HTTP tests do not exercise directly ---

// presentDeploymentKey is an installation that has a Deployment Key, which every provisioner
// registers without error.
type presentDeploymentKey struct{}

func (presentDeploymentKey) HasDeploymentKey(context.Context) (bool, error) { return true, nil }
func (presentDeploymentKey) EnsureRegistered(context.Context, string) error { return nil }

// storedLockGuard stands in for the provider-backed Server Lock guard: it refuses the first Server
// whose stored Provisioning.Locked flag is set, so a test locks a Platform target by setting it.
type storedLockGuard struct{ servers serverdomain.ServerRepository }

func (g storedLockGuard) RequireUnlocked(ctx context.Context, serverIDs []string) error {
	for _, id := range serverIDs {
		server, err := g.servers.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if server.Provisioning != nil && server.Provisioning.Locked {
			return &serverdomain.ServerLockedError{Name: server.DisplayName()}
		}
	}
	return nil
}

// fakePlatformClaims is the Platform Claim store over fakeServerRepo's Servers, so a Platform the
// HTTP tests accept claims its Servers as the Mongo store would. A refused claim does not undo the
// ones it already wrote: the storetest Transactor cannot roll back.
type fakePlatformClaims struct{ servers *fakeServerRepo }

func (c fakePlatformClaims) ClaimForPlatform(_ context.Context, platformID string, serverIDs []string, at time.Time) error {
	c.servers.mu.Lock()
	defer c.servers.mu.Unlock()
	for _, id := range serverIDs {
		server, ok := c.servers.servers[id]
		if !ok {
			return serverdomain.ErrServerNotFound
		}
		switch {
		case server.PlatformClaim == nil:
			server.PlatformClaim = &serverdomain.PlatformClaim{PlatformID: platformID, ClaimedAt: at}
		case server.PlatformClaim.PlatformID != platformID:
			return &serverdomain.ServerClaimedError{ServerID: id, PlatformID: server.PlatformClaim.PlatformID}
		}
	}
	return nil
}

func (c fakePlatformClaims) ReleasePlatformClaims(_ context.Context, platformID string) error {
	c.servers.mu.Lock()
	defer c.servers.mu.Unlock()
	for _, server := range c.servers.servers {
		if server.PlatformClaim != nil && server.PlatformClaim.PlatformID == platformID {
			server.PlatformClaim = nil
		}
	}
	return nil
}

func (c fakePlatformClaims) ReleaseServerClaims(_ context.Context, platformID string, serverIDs []string) error {
	c.servers.mu.Lock()
	defer c.servers.mu.Unlock()
	for _, id := range serverIDs {
		if server, ok := c.servers.servers[id]; ok && server.PlatformClaim != nil && server.PlatformClaim.PlatformID == platformID {
			server.PlatformClaim = nil
		}
	}
	return nil
}

func (c fakePlatformClaims) ClaimingPlatformIDs(context.Context) ([]string, error) {
	c.servers.mu.Lock()
	defer c.servers.mu.Unlock()
	var ids []string
	for _, server := range c.servers.servers {
		if server.PlatformClaim != nil && !slices.Contains(ids, server.PlatformClaim.PlatformID) {
			ids = append(ids, server.PlatformClaim.PlatformID)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (c fakePlatformClaims) ClaimedServerIDs(_ context.Context, platformID string) ([]string, error) {
	c.servers.mu.Lock()
	defer c.servers.mu.Unlock()
	var ids []string
	for id, server := range c.servers.servers {
		if server.PlatformClaim != nil && server.PlatformClaim.PlatformID == platformID {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// fakeFeatureRecorder writes a Platform's GPU Operator, Omnistat, and Device Metrics Exporter
// records onto fakePlatformRepo. The state and identity updates a Task observer makes are not
// reached by the HTTP tests, so they change nothing and report no match.
type fakeFeatureRecorder struct{ platforms *fakePlatformRepo }

func (r fakeFeatureRecorder) SetGPUOperator(_ context.Context, platformID string, operator *platformdomain.GPUOperator, owner platformdomain.GPUStackOwner) error {
	platform, ok := r.platforms.platforms[platformID]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	platform.GPUOperator, platform.GPUStackOwner = operator, owner
	return nil
}

func (fakeFeatureRecorder) UpdateGPUOperatorState(context.Context, string, string, platformdomain.GPUOperatorState, time.Time) (bool, error) {
	return false, nil
}

func (fakeFeatureRecorder) RecordRemediationOutcome(context.Context, string, string, platformdomain.AutoNodeRemediationOutcome) (bool, error) {
	return false, nil
}

func (r fakeFeatureRecorder) SetOmnistat(_ context.Context, platformID string, omnistat *platformdomain.Omnistat) error {
	platform, ok := r.platforms.platforms[platformID]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	platform.Omnistat = omnistat
	return nil
}

func (fakeFeatureRecorder) UpdateOmnistatState(context.Context, string, string, platformdomain.OmnistatState, time.Time) (bool, error) {
	return false, nil
}

// SetHardwareCounterNodes applies the write only under the record's fence, as the store does.
func (r fakeFeatureRecorder) SetHardwareCounterNodes(
	_ context.Context, platformID, workflowID string, nodes []platformdomain.HardwareCounterNode, _ time.Time,
) (bool, error) {
	platform, ok := r.platforms.platforms[platformID]
	if !ok || platform.Omnistat == nil || platform.Omnistat.LastWorkflowID != workflowID {
		return false, nil
	}
	platform.Omnistat.HardwareCounters.Nodes = append([]platformdomain.HardwareCounterNode(nil), nodes...)
	return true, nil
}

func (r fakeFeatureRecorder) SetDeviceMetricsExporter(_ context.Context, platformID string, exporter *platformdomain.DeviceMetricsExporter) error {
	platform, ok := r.platforms.platforms[platformID]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	platform.DeviceMetricsExporter = exporter
	return nil
}

func (fakeFeatureRecorder) UpdateDeviceMetricsExporterState(context.Context, string, string, platformdomain.DeviceMetricsExporterState, time.Time) (bool, error) {
	return false, nil
}

func (fakeFeatureRecorder) UpdateDeviceMetricsExporterGPUIdentity(context.Context, string, string, platformdomain.GPUIdentity, time.Time) (bool, error) {
	return false, nil
}

// recordingPlatformCleanup records what removing a Platform asked to clean up: the Platforms whose
// owned Integration was to be deleted, the Platforms whose Workflows were to be canceled, and the
// Servers whose Device Metrics Exporter records were to be retired. It changes no other fake.
type recordingPlatformCleanup struct {
	integrationsOf []string
	canceledFor    []string
	exportersOn    []string
}

func (c *recordingPlatformCleanup) DeleteForPlatform(_ context.Context, platform *platformdomain.Platform, _ bool) error {
	c.integrationsOf = append(c.integrationsOf, platform.ID)
	return nil
}

func (c *recordingPlatformCleanup) CancelActiveForPlatform(_ context.Context, platformID string) error {
	c.canceledFor = append(c.canceledFor, platformID)
	return nil
}

func (c *recordingPlatformCleanup) MarkDeviceMetricsExporterRemoved(_ context.Context, serverIDs []string) error {
	c.exportersOn = append(c.exportersOn, serverIDs...)
	return nil
}

func (c *recordingPlatformCleanup) ServersWithDeviceMetricsExporter(context.Context, []string) ([]string, error) {
	return nil, nil
}

// acceptingMachinePreparation accepts every provision_os target: the HTTP tests deploy Platforms
// onto Servers that already run an OS, and provisioning preflight has its own tests.
type acceptingMachinePreparation struct{}

func (acceptingMachinePreparation) Validate(context.Context, string, []string, platformdomain.MachinePreparation) error {
	return nil
}

// noNodeSubnets is a provisioner that cannot read any Server's subnet, so an HA deploy uses the
// requested API VIP prefix.
type noNodeSubnets struct{}

func (noNodeSubnets) NodeSubnets(context.Context, []string, platformdomain.MachinePreparation) (map[string]netip.Prefix, error) {
	return nil, nil
}

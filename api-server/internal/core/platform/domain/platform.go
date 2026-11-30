// Package domain defines Platform: a Kubernetes or Slurm platform swallow knows about.
//
// swallow owns the platform's registration and its policy. It does not own the platform's
// membership — that is read from the platform's own API, and when the two disagree the
// platform is right. See docs/decisions/002-server-identity.md.
package domain

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/maple52046/swallow/internal/shared/redact"
)

// PlatformType is the kind of platform.
type PlatformType string

const (
	PlatformTypeKubernetes PlatformType = "kubernetes"
	PlatformTypeSlurm      PlatformType = "slurm"
)

var ValidPlatformTypes = []PlatformType{PlatformTypeKubernetes, PlatformTypeSlurm}

func (t PlatformType) Valid() bool {
	for _, valid := range ValidPlatformTypes {
		if t == valid {
			return true
		}
	}
	return false
}

// GPUStackOwner decides which subsystem installs GPU drivers and the DCGM exporter.
//
// Both provisioning and an in-platform GPU operator want to own them, and they cannot
// coexist on one host. Each platform declares which one wins, once and explicitly, and
// swallow refuses operations that contradict it.
//
// See docs/decisions/003-metrics-label-contract.md.
type GPUStackOwner string

const (
	// GPUStackOwnerProvisioning means an embedded Ansible playbook installs the driver after OS
	// deployment and the DCGM exporter runs on the host. One driver version per site
	// under change control, and it works for servers not in any platform, at the cost
	// of reprovisioning to change a driver.
	GPUStackOwnerProvisioning GPUStackOwner = "provisioning"
	// GPUStackOwnerGPUOperator means the platform's GPU operator manages the driver
	// and DCGM. Per-platform driver versions and in-platform upgrades, at the cost of
	// only working for platform members.
	GPUStackOwnerGPUOperator GPUStackOwner = "gpu-operator"
)

var ValidGPUStackOwners = []GPUStackOwner{GPUStackOwnerProvisioning, GPUStackOwnerGPUOperator}

func (o GPUStackOwner) Valid() bool {
	for _, valid := range ValidGPUStackOwners {
		if o == valid {
			return true
		}
	}
	return false
}

// Platform is a registered platform.
type Platform struct {
	ID     string
	SiteID string
	Name   string
	Type   PlatformType
	// IntegrationID is the platform-kind integration swallow reads live state through.
	// Empty when the platform is registered but not yet reachable, which is the normal
	// state between deciding to build one and having built it.
	IntegrationID string
	GPUStackOwner GPUStackOwner
	// MonitoringLinks are user-registered links to the runtime's own monitoring UI.
	// Display data only; written through NormalizeMonitoringLinks and never nil once read.
	MonitoringLinks []MonitoringLink
	// GPUOperator is the swallow-managed GPU Operator, nil when swallow has never managed one on
	// this Platform. It is written only through GPUOperatorRecorder, never by Update, so a policy
	// PATCH holding an older copy cannot roll back a state the Workflow observer recorded.
	GPUOperator *GPUOperator
	// Omnistat is the swallow-managed Omnistat of a Slurm Platform, nil when swallow never installed
	// it here. Like GPUOperator it is written only through its recorder, never by Update.
	Omnistat *Omnistat
	// DeviceMetricsExporter is the swallow-managed Device Metrics Exporter of a Slurm Platform, nil
	// when swallow never installed it here. Written only through its recorder, never by Update.
	DeviceMetricsExporter *DeviceMetricsExporter
	// ContainerRuntime is the container runtime feature a Slurm deploy chose, empty when off. Set
	// at creation; each Server's runtime install state is its Software Assignment.
	ContainerRuntime ContainerRuntime
	// GPUDriver is the user's amdgpu driver intent, empty when none was requested. Set at
	// creation and applied by every Workflow that loads the driver on the Platform's GPU nodes.
	GPUDriver GPUDriverSettings
	// GPUGresType is the GRES type name a Slurm deploy gave every GPU node, empty when it is
	// derived per node from the GPU architecture. Set at creation.
	GPUGresType string
	// OCIContainers is whether a Slurm deploy set up native OCI containers (srun --container):
	// crun and oci.conf on the cluster. Set at creation; false for Kubernetes.
	OCIContainers bool
	// PMIx is whether a Slurm deploy installed the host MPI stack (OpenMPI with PMIx) that
	// srun --mpi=pmix_v5 launches. Set at creation; false for Kubernetes.
	PMIx bool

	// OwnedIntegrationID is set only for a credential integration created by swallow.
	// It is private persistence metadata and is never exposed by the platform API.
	OwnedIntegrationID string
	// MemberTemplates records the Deployment Template each member was installed from (decision 083). It
	// is written only through MemberTemplateRecorder, when a deployment that installs members is
	// accepted, never by Update.
	MemberTemplates []MemberTemplateRecord
	// Spec is what the user wants the Platform to be; nil for a Platform recorded before
	// Platforms had a spec and not yet adopted (decision 069). Generation counts its writes.
	Spec       *PlatformSpec
	Generation int64
	// Status is what swallow realized and judged for the spec.
	Status    PlatformStatus
	Sync      SyncState
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SyncState records the freshness of the membership read, so that a stale view is
// visible as stale.
type SyncState struct {
	LastStartedAt   *time.Time
	LastSucceededAt *time.Time
	LastError       string
	// MemberCount is how many members the last successful read saw.
	MemberCount int
	// MatchedCount is how many of them swallow could match to a server. A gap between
	// the two means the platform contains machines swallow does not manage, which is
	// worth seeing rather than silently ignoring.
	MatchedCount int
}

// Member is a node as the platform's own API reports it.
type Member struct {
	// Name is the platform's name for it, which is the join key for in-platform metrics.
	Name string
	// Role is "control-plane", "worker", or a Slurm partition role.
	Role string
	// State is the platform's own readiness word, normalized to lower case.
	State string
	// Addresses help match the member to a server when the name does not.
	Addresses []string
	// Conditions are the conditions the platform reports on the member besides its readiness,
	// sorted by type; a platform that reports none leaves it empty.
	Conditions []MemberCondition
}

// MemberCondition is one condition a platform reports on a member, such as a problem a node
// problem detector found (servers-list.md, membership.conditions).
type MemberCondition struct {
	Type string
	// Status is MemberConditionTrue, MemberConditionFalse, or MemberConditionUnknown.
	Status string
	// Reason and Message are the platform's own display text.
	Reason  string
	Message string
	// LastTransitionTime is when Status last changed, nil when the platform did not say.
	LastTransitionTime *time.Time
}

// The statuses of a MemberCondition.
const (
	MemberConditionTrue    = "true"
	MemberConditionFalse   = "false"
	MemberConditionUnknown = "unknown"
)

// PlatformReader reads live state from a platform's own API.
//
// Read-only on purpose: swallow does not create, drain, or modify anything through this
// port. Changing a platform is an operation executed by the embedded Ansible runner.
type PlatformReader interface {
	// ListMembers returns the platform's current nodes.
	ListMembers(ctx context.Context) ([]Member, error)
}

// ReaderFactory resolves a platform into a reader for its API.
type ReaderFactory interface {
	For(ctx context.Context, platform *Platform) (PlatformReader, error)
}

// SlurmClusterState is a Slurm platform's live cluster state, read on demand from its API.
//
// It is deliberately Slurm-shaped and separate from both the generic membership axis
// (which carries only compute/slurmd scheduler nodes) and the deployment-intent projection
// (what was requested). It reports the controller daemons (which are not scheduler nodes and
// so never appear as members), the scheduling partitions, and each compute node's live Slurm
// state, none of which the generic Member view can represent. This axis is never conflated
// with the monitoring health axis.
type SlurmClusterState struct {
	Controllers []SlurmController
	Partitions  []SlurmPartition
	Nodes       []SlurmNode
}

// SlurmController is one slurmctld host as reported by scontrol/slurmrestd ping, in failover
// order. The first controller is the primary; the rest are ordered standbys.
type SlurmController struct {
	Hostname string
	// Primary is true for the active/first controller in the SlurmctldHost order.
	Primary bool
	// Status is "up", "down", or "unknown" (ping did not report it). This is the
	// controller RPC liveness, not the host's monitoring health.
	Status string
}

// SlurmPartition is a scheduling partition and its configured node set.
type SlurmPartition struct {
	Name string
	// State is the partition's state (for example "UP"), normalized to lower case.
	State string
	// NodeSpec is Slurm's configured node expression for the partition (for example
	// "compute[1-4]"); empty when the API did not report it.
	NodeSpec string
	// TotalNodes is how many nodes the partition contains; zero when unreported.
	TotalNodes int
}

// SlurmNode is one compute node's live scheduler state, richer than the membership Member.
type SlurmNode struct {
	Name string
	// State is the collapsed Slurm node state (idle, allocated, mixed, down, drain, ...),
	// normalized to lower case. This is scheduler state, not monitoring health.
	State         string
	CPUs          int
	RealMemoryMiB int64
	// Gres is the node's configured generic resources (for example "gpu:8"); empty when none.
	Gres       string
	Partitions []string
	Address    string
}

// SlurmClusterReader reads a Slurm platform's live cluster state on demand. It is a superset
// of PlatformReader used only by the Slurm-specific view; the concrete Slurm reader
// implements both, so membership sync keeps using ListMembers unchanged.
type SlurmClusterReader interface {
	GetClusterState(ctx context.Context) (*SlurmClusterState, error)
}

var (
	ErrPlatformNotFound  = errors.New("platform not found")
	ErrPlatformNameTaken = errors.New("a platform with this name already exists at this site")
	// ErrNoPlatformIntegration means the platform has no integration to read through,
	// so its membership cannot be refreshed.
	ErrNoPlatformIntegration = errors.New("platform has no integration configured")
	// ErrUnsupportedPlatformType means no reader is implemented for the platform's type.
	ErrUnsupportedPlatformType = errors.New("unsupported platform type")
)

// ReaderErrorKind classifies a platform API failure.
type ReaderErrorKind string

const (
	ReaderErrorUnavailable ReaderErrorKind = "unavailable"
	ReaderErrorAuth        ReaderErrorKind = "auth"
	// ReaderErrorNotFound and ReaderErrorConflict are the platform API reporting that an object it
	// was asked about does not exist, or already exists; the API passes them on as 404 and 409.
	ReaderErrorNotFound ReaderErrorKind = "not_found"
	ReaderErrorConflict ReaderErrorKind = "conflict"
	// ReaderErrorRejected is any other refusal of the request by the platform API.
	ReaderErrorRejected ReaderErrorKind = "rejected"
)

// TransportFailure says how a request that got no answer from a platform API failed, so a wait
// can tell a condition that clears by itself (a refused connection while a host boots) from one
// that repeats until something changes (a certificate the API does not match).
type TransportFailure string

const (
	TransportTimeout TransportFailure = "timeout"
	TransportRefused TransportFailure = "refused"
	TransportDNS     TransportFailure = "dns"
	TransportTLS     TransportFailure = "tls"
	// TransportOther is any other request without an answer (a reset connection, no route).
	TransportOther TransportFailure = "other"
)

// ReaderError is a failure reported by, or while reaching, a platform API. It has two audiences:
// Detail is the adapter's sentence for the user, which delivery returns verbatim as the API error
// message, so it names no internal address and no credential; Endpoint, Operation, Transport, and
// Err are the evidence behind it, which Error composes for logs and membership sync's lastError
// and from which a Runner builds its Task diagnostic.
type ReaderError struct {
	Kind   ReaderErrorKind
	Detail string
	// Endpoint is the address the failing call went to, without userinfo or query values.
	Endpoint string
	// Operation is a short name of the call that failed, for example "list nodes".
	Operation string
	// Transport is how a request without an answer failed; empty when the API answered.
	Transport TransportFailure
	// Err is the original failure, kept unchanged so callers can errors.As its cause.
	Err error
}

// Error is an actionable sentence for an administrator: Detail, how a request without an answer
// failed, and in parentheses the call, its endpoint, and the cause, for example "Could not reach
// the platform API: the connection was refused (list nodes at https://10.0.0.5:6443: dial tcp
// 10.0.0.5:6443: connect: connection refused)." Each part is omitted when unknown, and a cause
// Detail already states is not repeated. The cause is the failure under a *url.Error rather than
// that error's own text, which repeats the request URL with its query. The sentence is redacted
// (redact.Text, the endpoint through redact.URL), so it is safe to log and to store.
func (e *ReaderError) Error() string {
	sentence := strings.TrimSuffix(strings.TrimSpace(e.Detail), ".")
	if sentence == "" {
		sentence = string(e.Kind)
	}
	if how := e.Transport.phrase(); how != "" {
		sentence += ": " + how
	}
	call := e.Operation
	if endpoint := redact.URL(e.Endpoint); endpoint != "" {
		call = strings.TrimSpace(call + " at " + endpoint)
	}
	cause := ""
	if e.Err != nil {
		root := e.Err
		var urlErr *url.Error
		if errors.As(root, &urlErr) && urlErr.Err != nil {
			root = urlErr.Err
		}
		if text := strings.TrimSpace(root.Error()); !strings.Contains(e.Detail, text) {
			cause = text
		}
	}
	switch {
	case call != "" && cause != "":
		sentence += " (" + call + ": " + cause + ")"
	case call != "" || cause != "":
		sentence += " (" + call + cause + ")"
	}
	return redact.Text(sentence + ".")
}

func (e *ReaderError) Unwrap() error { return e.Err }

// phrase says in words how a request without an answer failed, for ReaderError.Error; it is empty
// for an empty or unknown value.
func (f TransportFailure) phrase() string {
	switch f {
	case TransportTimeout:
		return "the request timed out"
	case TransportRefused:
		return "the connection was refused"
	case TransportDNS:
		return "the host name could not be resolved"
	case TransportTLS:
		return "the TLS handshake failed or the certificate is not trusted"
	case TransportOther:
		return "the request got no answer"
	default:
		return ""
	}
}

// PlatformRepository persists platform registrations.
type PlatformRepository interface {
	Create(ctx context.Context, platform *Platform) error
	FindByID(ctx context.Context, id string) (*Platform, error)
	List(ctx context.Context, siteID string) ([]*Platform, error)
	Update(ctx context.Context, platform *Platform) error
	// UpdateSyncState writes only while the Platform still references integrationID,
	// preventing an in-flight membership read from restoring state after uninstall.
	UpdateSyncState(ctx context.Context, id, integrationID string, state SyncState) error
	Delete(ctx context.Context, id string) error
}

// GPUOperatorRecorder persists a Platform's swallow-managed GPU Operator record. It is separate
// from PlatformRepository so the record has exactly two writers: the use case accepting a change
// and the observer of the Task applying it.
type GPUOperatorRecorder interface {
	// SetGPUOperator replaces the record and sets gpuStackOwner in one write, so the policy and
	// the operator never disagree. A nil operator removes the record, which restores a Platform
	// whose first install could not be launched. It returns ErrPlatformNotFound for a missing
	// Platform.
	SetGPUOperator(ctx context.Context, platformID string, operator *GPUOperator, owner GPUStackOwner) error
	// UpdateGPUOperatorState moves the state only while the record's LastWorkflowID equals
	// workflowID, and reports whether it did. Reaching GPUOperatorAbsent also sets gpuStackOwner
	// back to provisioning, because no operator owns the GPU stack any more. A missing Platform
	// or a different latest Workflow is not an error: an observer of a superseded or deleted
	// Platform's Task has nothing to do.
	UpdateGPUOperatorState(ctx context.Context, platformID, workflowID string, state GPUOperatorState, at time.Time) (bool, error)
	// RecordRemediationOutcome replaces the record's Auto Node Remediation outcome under the same
	// fence as UpdateGPUOperatorState, and reports whether it did.
	RecordRemediationOutcome(ctx context.Context, platformID, workflowID string, outcome AutoNodeRemediationOutcome) (bool, error)
}

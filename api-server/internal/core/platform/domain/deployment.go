package domain

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
)

// NodeRole is the part a server plays in a platform: running the control plane or running
// workloads. It is the same vocabulary the membership axis reports, used here to assign a
// role when deploying. The k0s word "controller" is a playbook-side translation and never
// appears in the domain.
type NodeRole string

const (
	NodeRoleControlPlane NodeRole = "control-plane"
	NodeRoleWorker       NodeRole = "worker"
)

func (r NodeRole) Valid() bool {
	return r == NodeRoleControlPlane || r == NodeRoleWorker
}

// RoleAssignment assigns one Server a role and an optional workload placement.
//
// RunWorkloads is meaningful only for a control-plane assignment. Worker assignments
// always run workloads; keeping co-location separate preserves the observed Node Role
// vocabulary while allowing a control-plane Server to register as a Kubernetes node.
type RoleAssignment struct {
	ServerID     string
	Role         NodeRole
	RunWorkloads bool
}

// KubernetesTopology names the supported control-plane and workload placement shape.
// It is derived from role assignments rather than persisted on the Platform record.
type KubernetesTopology string

const (
	KubernetesTopologyStandalone       KubernetesTopology = "standalone"
	KubernetesTopologyMultiNode        KubernetesTopology = "multi-node"
	KubernetesTopologyHighAvailability KubernetesTopology = "high-availability"
)

// DeploymentSpec is the desired shape of a platform to build. The CIDRs and version are
// defaulted by the deploy use case. API VIP fields are required only when role assignments
// infer a highly available control plane.
type DeploymentSpec struct {
	K0sVersion      string
	PodCIDR         string
	ServiceCIDR     string
	APIVIP          string
	APIVIPPrefix    int
	RoleAssignments []RoleAssignment
}

// ControlPlaneServerIDs returns control-plane targets in request order.
func (s DeploymentSpec) ControlPlaneServerIDs() []string {
	return s.serverIDsWithRole(NodeRoleControlPlane)
}

// WorkerServerIDs returns workload-only targets in request order.
func (s DeploymentSpec) WorkerServerIDs() []string {
	return s.serverIDsWithRole(NodeRoleWorker)
}

// WorkloadServerIDs returns every target that registers as a Kubernetes node.
//
// The result includes worker assignments and control-plane assignments that explicitly
// opt into workload co-location, preserving request order for deterministic verification.
func (s DeploymentSpec) WorkloadServerIDs() []string {
	ids := make([]string, 0, len(s.RoleAssignments))
	for _, assignment := range s.RoleAssignments {
		if assignment.Role == NodeRoleWorker ||
			assignment.Role == NodeRoleControlPlane && assignment.RunWorkloads {
			ids = append(ids, assignment.ServerID)
		}
	}
	return ids
}

// HighlyAvailable reports whether the assignments require control-plane failover.
// Validation guarantees that any count above one is an odd count of at least three.
func (s DeploymentSpec) HighlyAvailable() bool {
	return len(s.ControlPlaneServerIDs()) >= 3
}

// Topology derives the user-facing topology after deployment validation. An empty
// value means historical intent was incomplete and must not be guessed by read models.
func (s DeploymentSpec) Topology() KubernetesTopology {
	controllers := len(s.ControlPlaneServerIDs())
	if len(s.WorkloadServerIDs()) == 0 {
		return ""
	}
	if controllers >= 3 {
		return KubernetesTopologyHighAvailability
	}
	if controllers != 1 {
		return ""
	}
	if len(s.RoleAssignments) == 1 && s.RoleAssignments[0].RunWorkloads {
		return KubernetesTopologyStandalone
	}
	return KubernetesTopologyMultiNode
}

func (s DeploymentSpec) serverIDsWithRole(role NodeRole) []string {
	ids := make([]string, 0, len(s.RoleAssignments))
	for _, assignment := range s.RoleAssignments {
		if assignment.Role == role {
			ids = append(ids, assignment.ServerID)
		}
	}
	return ids
}

// SlurmNodeAssignment assigns Slurm roles to one Server. Unlike Kubernetes, the roles are
// not mutually exclusive: Controller runs the slurmctld management daemon, Compute runs the
// slurmd job daemon, and Login is a submission/client host (no cluster daemon of its own; it
// may also host the shared-storage NFS exports). A Server may combine roles — a controller
// commonly also contributes compute — and a login-only host is valid. A Server with no role
// at all has no place in the cluster and is rejected by the deploy use case.
type SlurmNodeAssignment struct {
	ServerID   string
	Controller bool
	Compute    bool
	Login      bool
}

// SlurmStorageType is the shared-storage backend. Only NFS is supported today; the type is an
// enum so a future backend (for example CephFS) is an additive change.
type SlurmStorageType string

const SlurmStorageNFS SlurmStorageType = "nfs"

// SlurmWorkloadStorageMode selects who provides the shared workload filesystem: swallow itself
// (an NFS export on the login node) or a user-managed external NFS server.
type SlurmWorkloadStorageMode string

const (
	SlurmWorkloadStorageSelfHosted SlurmWorkloadStorageMode = "self-hosted"
	SlurmWorkloadStorageExternal   SlurmWorkloadStorageMode = "external"
)

// SlurmWorkloadStorageSpec is the optional shared filesystem for user/job data, distinct from
// the controller StateSaveLocation. When Enabled it is mounted on every cluster node at
// MountPath (a non-overlapping path, never /home). Self-hosted mode exports NFS from the login
// node (so it requires a login node); external mode mounts a user-supplied NFSURL and
// runs no server. Type is nfs today. NFSMountOptions overrides the default mount options.
type SlurmWorkloadStorageSpec struct {
	Enabled         bool
	Mode            SlurmWorkloadStorageMode
	Type            SlurmStorageType
	MountPath       string
	NFSURL          string
	NFSMountOptions string
}

// SlurmDeploymentSpec is the desired shape of a Slurm platform to build.
//
// Node roles are per-role flags (see SlurmNodeAssignment) rather than the single mutually
// exclusive NodeRole used by Kubernetes. ClusterName defaults to the platform name when
// empty. StateSaveLocation is the slurmctld state directory and is optional: a single
// controller uses a controller-local default from the playbook, and a highly available
// (multi-controller) deployment gets a swallow-provisioned shared directory — the deploy use
// case selects a state server (the login node when one is assigned, otherwise an off-controller
// node) and the playbook exports it over NFS and mounts it on every controller (see
// buildSlurmVars). When set, StateSaveLocation overrides that directory path. WorkloadStorage
// is the optional shared filesystem for user data. APIVersion pins the slurmrestd endpoint
// version recorded in the credential when known; empty lets the reader fall back to its default.
type SlurmDeploymentSpec struct {
	ClusterName       string
	NodeAssignments   []SlurmNodeAssignment
	APIVersion        string
	StateSaveLocation string
	WorkloadStorage   SlurmWorkloadStorageSpec
	// GPUGresType names the GRES type every GPU node advertises (for example mi308x_vf). Empty
	// derives it per node from the GPU architecture KFD reports (for example gfx942).
	GPUGresType string
	// OCIContainers sets up native OCI containers (srun --container) on the cluster: crun on every
	// compute node and an oci.conf the controllers distribute with the configless configuration.
	OCIContainers bool
	// PMIx installs the host MPI stack (OpenMPI with PMIx) on every compute and login node, so
	// srun --mpi=pmix_v5 launches MPI jobs. The cluster's MpiDefault stays none.
	PMIx bool
}

var slurmGRESType = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// ValidateSlurmGRESType accepts an empty type (derived) or a name of letters, digits, and
// underscores that starts with a letter, so it cannot break a gres.conf or slurm.conf line.
func ValidateSlurmGRESType(name string) error {
	if name == "" || slurmGRESType.MatchString(name) {
		return nil
	}
	return fmt.Errorf("%w: slurm.gpuGresType %q must start with a letter and contain only letters, digits, or underscores", ErrInvalidDeployment, name)
}

// ControllerServerIDs returns the slurmctld hosts in request order. The first entry is the
// primary controller: it heads the SlurmctldHost priority list, mints the shared MUNGE key,
// hosts slurmrestd, and writes the deployment credential. HA failover follows this order.
func (s SlurmDeploymentSpec) ControllerServerIDs() []string {
	ids := make([]string, 0, len(s.NodeAssignments))
	for _, assignment := range s.NodeAssignments {
		if assignment.Controller {
			ids = append(ids, assignment.ServerID)
		}
	}
	return ids
}

// ComputeServerIDs returns the slurmd hosts in request order.
func (s SlurmDeploymentSpec) ComputeServerIDs() []string {
	ids := make([]string, 0, len(s.NodeAssignments))
	for _, assignment := range s.NodeAssignments {
		if assignment.Compute {
			ids = append(ids, assignment.ServerID)
		}
	}
	return ids
}

// LoginServerIDs returns the login (submission/client) hosts in request order. A login host
// runs no cluster daemon of its own but may host the shared-storage NFS exports.
func (s SlurmDeploymentSpec) LoginServerIDs() []string {
	ids := make([]string, 0, len(s.NodeAssignments))
	for _, assignment := range s.NodeAssignments {
		if assignment.Login {
			ids = append(ids, assignment.ServerID)
		}
	}
	return ids
}

// PrimaryLoginID returns the first login host, or "" when none is assigned. It is the host
// swallow uses as the self-hosted NFS server (controller state in HA, and workload storage).
func (s SlurmDeploymentSpec) PrimaryLoginID() string {
	logins := s.LoginServerIDs()
	if len(logins) == 0 {
		return ""
	}
	return logins[0]
}

// PrimaryControllerID returns the first controller, or "" when none is assigned. Validation
// guarantees at least one controller, so a non-empty result is expected after validation.
func (s SlurmDeploymentSpec) PrimaryControllerID() string {
	controllers := s.ControllerServerIDs()
	if len(controllers) == 0 {
		return ""
	}
	return controllers[0]
}

// ServerIDs returns every assigned Server (any role) deduplicated in request order. This is
// the set of deployment targets, since a Server may appear once carrying several roles (for
// example controller and compute, or a login-only host).
func (s SlurmDeploymentSpec) ServerIDs() []string {
	seen := make(map[string]bool, len(s.NodeAssignments))
	ids := make([]string, 0, len(s.NodeAssignments))
	for _, assignment := range s.NodeAssignments {
		if assignment.ServerID == "" || seen[assignment.ServerID] {
			continue
		}
		seen[assignment.ServerID] = true
		ids = append(ids, assignment.ServerID)
	}
	return ids
}

// HighlyAvailable reports whether more than one controller is assigned. HA requires a shared
// StateSaveLocation so a backup slurmctld can recover controller state on takeover.
func (s SlurmDeploymentSpec) HighlyAvailable() bool {
	return len(s.ControllerServerIDs()) > 1
}

// DeploymentLaunch is a fully validated request to start the operation that builds a
// platform. The trusted and secret vars are assembled by the deploy use case, which owns
// the translation from a DeploymentSpec to the playbook's variables; the launcher only
// forwards them to the operation context.
//
// OperationID, when set, is the id the launcher must give the Workflow; the deploy use case
// preassigns it so the GPU Operator record names its Workflow before any Task can run.
// GPUOperatorVars, when non-nil, adds the configure-gpu-operator Job with these trusted vars
// after the Platform validates; nil installs no GPU Operator. ContainerRuntime and Omnistat, when
// non-nil, add the container runtime and Omnistat Jobs to a Slurm deployment (decision 063); nil
// installs neither. DeviceMetricsExporter, when non-nil, adds the Device Metrics Exporter's Jobs
// (decision 066); it and Omnistat are never both set. MonitoringDashboards, when non-nil, gives the
// Platform its own monitoring dashboards; the launcher issues the Platform's monitoring token for
// them when it persists the Workflow, so a deployment that is refused rotates nothing.
type DeploymentLaunch struct {
	Platform *Platform
	// Spec is the Platform spec the deployment realizes, nil for a deployment not written from a
	// spec. The launcher composes a Platform module's own settings from it, read by that module,
	// and compares it with Platform.Status.Applied to remove what the Platform no longer wants.
	Spec                  *PlatformSpec
	OperationID           string
	TargetServerIDs       []string
	TrustedVars           map[string]any
	SecretVars            map[string]any
	GPUOperatorVars       map[string]any
	ContainerRuntime      *ContainerRuntimeLaunch
	Omnistat              *OmnistatLaunch
	DeviceMetricsExporter *DeviceMetricsExporterLaunch
	MonitoringDashboards  *MonitoringDashboardsLaunch
	RequestedBy           string
	RequestCorrelation    string
	MachinePreparation    MachinePreparation
	// TimeSyncCheck decides whether the clock check that opens the platform's install playbook fails
	// the deployment or only warns (decision 065). The deploy use case always sets it; an empty value
	// is treated as enforce.
	TimeSyncCheck TimeSyncCheck
	// EphemeralRoot reports that every member of a Kubernetes deployment runs from a memory-backed
	// (RAM) root, so nothing the deployment composes may reboot one.
	EphemeralRoot bool
	// Realization is what the Workflow carries out: empty or RealizeDeploy is the whole deployment;
	// RealizeHardwareCounters is only the monitoring feature's own Task on an already deployed
	// Platform, so the launcher composes nothing else; RealizeScaleIn is the removal of ScaleIn's
	// members; RealizeScaleOut installs only ChangedServerIDs and reconfigures the others in place;
	// RealizeRescan redetects the hardware of ChangedServerIDs and reconfigures the Platform with it;
	// RealizeReconfigure only reconfigures the Platform in place.
	Realization PlatformRealization
	// ChangedServerIDs are the members this deployment adds (every member on a first deploy, the
	// rescanned one on a rescan): the deployment's gate validates only them, so the work running on
	// the others is left alone (decision 083).
	ChangedServerIDs []string
	// ScaleIn is the members a RealizeScaleIn launch removes; nil otherwise.
	ScaleIn *ScaleInLaunch
}

// ScaleInLaunch is a scale-in of a Platform (decision 083): the members that leave with their removal
// choices. TargetServerIDs of its launch are the members that stay.
type ScaleInLaunch struct {
	Removals []MemberRemoval
	// NodeNames is each leaving member's name in the platform runtime (its Slurm node name), by
	// Server id, read from what swallow stores about the member rather than from the host, so a
	// member that cannot be reached any more (a failed machine) is still drained and removed.
	NodeNames map[string]string
}

// DeploymentLauncher builds the durable Operation that deploys a Platform. It is a port so the
// platform context does not depend on the operation context; the composition root supplies an
// adapter over the operation service.
//
// Launching is split in two so the deploy use case can accept the whole deployment in one store
// transaction, which must not contain provider or other external calls (decision 069):
// PrepareDeployment does every read the Workflow needs — provider observations, the lock check,
// network inspection, Task planning — and returns the complete plan without writing durable
// records (it may refresh observed Server state, which is not part of the deployment).
// PersistDeployment then writes the Workflow and the records it implies (composed Software
// Assignments, initial deployment projections); the caller runs it inside the transaction that
// also writes the Platform and its claims, so a refusal at any point leaves nothing behind.
type DeploymentLauncher interface {
	PrepareDeployment(ctx context.Context, launch DeploymentLaunch) (PreparedWorkflow, error)
	PersistDeployment(ctx context.Context, prepared PreparedWorkflow) (operationID string, err error)
}

// PreparedWorkflow is a Workflow that a launcher's prepare step (PrepareDeployment,
// PrepareGPUOperator) has fully planned but not written. It is opaque to the platform context;
// only the launcher that prepared it can persist it. OperationID is the id the Workflow will have
// once persisted.
type PreparedWorkflow interface {
	OperationID() string
}

var (
	// ErrInvalidDeployment covers topology and network validation failures.
	ErrInvalidDeployment = errors.New("invalid platform deployment")
	// ErrDeploymentKeyMissing means the installation has no Deployment Key, so swallow could not
	// log in to the targets to build the Platform. The key is created at installation, not by the
	// API process, and the deploy is refused before any Platform or Workflow exists (decision 039).
	ErrDeploymentKeyMissing = errors.New("no deployment key exists; run `swallow-api deployment-key ensure` (swallowctl install and upgrade run it)")
)

// DeploymentKeyChecker reports whether the installation has a Deployment Key. It is a port so
// the platform context does not depend on the sshkey feature; the composition root supplies it.
type DeploymentKeyChecker interface {
	HasDeploymentKey(ctx context.Context) (bool, error)
}

// MachinePreparationMode controls whether Platform deployment uses an existing OS or
// provisions all target Servers inside the same Operation first.
type MachinePreparationMode string

const (
	MachinePreparationExistingOS  MachinePreparationMode = "existing_os"
	MachinePreparationProvisionOS MachinePreparationMode = "provision_os"
)

func (m MachinePreparationMode) Valid() bool {
	return m == MachinePreparationExistingOS || m == MachinePreparationProvisionOS
}

// MachineNetworkAssignment is target-specific intent for OS provisioning: the network a member gets,
// and the Deployment Template it is installed from (the member-level template reference, decision 083).
// An empty TemplateID installs the member from the Platform's machine preparation.
type MachineNetworkAssignment struct {
	ServerID    string
	InterfaceID string
	SubnetID    string
	IPAddress   string
	TemplateID  string
}

// MachinePreparation is the provider-neutral OS intent embedded in a Platform request.
// UserData is write-only and must be sealed by the launcher before persistence.
type MachinePreparation struct {
	Mode         MachinePreparationMode
	TemplateID   string
	ImageID      string
	Ephemeral    *bool
	UserDataMode string
	UserData     string
	NetworkMode  string
	SubnetID     string
	// DefaultGateway is nil when omitted, which keeps a template's choice.
	DefaultGateway *bool
	Assignments    []MachineNetworkAssignment
	// GeneratedTemplates are the Deployment Templates the Platform creates from this machine
	// preparation for its node groups (decision 083).
	GeneratedTemplates []GeneratedTemplate
}

// Assignment returns serverID's assignment, if the preparation has one.
func (m MachinePreparation) Assignment(serverID string) (MachineNetworkAssignment, bool) {
	for _, assignment := range m.Assignments {
		if assignment.ServerID == serverID {
			return assignment, true
		}
	}
	return MachineNetworkAssignment{}, false
}

// Generated returns the generated template with id, if the preparation records one.
func (m MachinePreparation) Generated(id string) (GeneratedTemplate, bool) {
	for _, generated := range m.GeneratedTemplates {
		if generated.ID == id {
			return generated, true
		}
	}
	return GeneratedTemplate{}, false
}

// MachinePreparationValidator performs provisioner-owned image/network preflight before
// a Platform record or Operation is created.
type MachinePreparationValidator interface {
	Validate(ctx context.Context, siteID string, serverIDs []string, preparation MachinePreparation) error
}

// NodeSubnetResolver reads, from the provisioner, the IPv4 subnet each Server's boot interface is
// on, or for a Server the deploy provisions, the subnet its network assignment puts it on. A
// Server whose subnet cannot be read is left out of the result. An HA deploy uses it to check the
// API VIP against the control plane's subnet before anything is created.
type NodeSubnetResolver interface {
	NodeSubnets(ctx context.Context, serverIDs []string, preparation MachinePreparation) (map[string]netip.Prefix, error)
}

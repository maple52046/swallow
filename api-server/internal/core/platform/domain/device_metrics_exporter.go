package domain

import (
	"context"
	"errors"
	"time"
)

// The Device Metrics Exporter feature of a swallow-deployed Slurm Platform (decisions 066 and 068,
// glossary Device Metrics Exporter): AMD's per-GPU-node exporter plus the Slurm job attribution (a
// job hook of the Prolog/Epilog dispatcher). The exporter itself is the Managed Software kind
// device-metrics-exporter, which the deployment composes onto its GPU compute nodes and the Site
// metrics store scrapes like any installed exporter (decision 003); the feature's state and GPU
// identity belong to the Platform. Omnistat and this feature are mutually exclusive on a Platform.
const (
	// DeviceMetricsExporterVersion is the exporter release swallow installs. The playbook pins its
	// native package and that package's SHA-256 per version.
	DeviceMetricsExporterVersion = "1.5.3"
	// DeviceMetricsExporterPort is where every GPU node's exporter listens. AMD's default, 5000, is
	// the RDC exporter port swallow scrapes on a host (decision 003), so it must never be used here.
	DeviceMetricsExporterPort = 5001
	// DeviceMetricsExporterDashboardBundle is the Grafana dashboard bundle with the exporter's Slurm
	// dashboards (overview, GPU, node, job).
	DeviceMetricsExporterDashboardBundle = "device-metrics-exporter"
)

// DeviceMetricsExporterState is where the latest swallow change to a Platform's Device Metrics
// Exporter stands, projected from the Workflow Task that installs it. Values are the glossary's
// Device Metrics Exporter State.
type DeviceMetricsExporterState string

const (
	DeviceMetricsExporterInstalling DeviceMetricsExporterState = "installing"
	DeviceMetricsExporterReady      DeviceMetricsExporterState = "ready"
	DeviceMetricsExporterFailed     DeviceMetricsExporterState = "failed"
	// DeviceMetricsExporterAbsent means the Platform was uninstalled, which removed the exporter.
	DeviceMetricsExporterAbsent DeviceMetricsExporterState = "absent"
)

// GPUIdentity is whether the exporters tell a Platform's GPUs apart, which per-GPU job attribution
// depends on: the job hook names a GPU by its Slurm index and the exporter joins that index to its
// gpu_id label. It is known only after a successful install.
type GPUIdentity string

const (
	// GPUIdentityUnknown is the value before an install reported one.
	GPUIdentityUnknown GPUIdentity = ""
	// GPUIdentityDistinct means every GPU node's exporter reports one gpu_id per GPU.
	GPUIdentityDistinct GPUIdentity = "distinct"
	// GPUIdentityCollapsed means at least one node's exporter reports fewer distinct gpu_ids than it
	// has GPUs (MI308X SR-IOV virtual functions all report gpu_id 0), so a job is attributed to the
	// wrong GPUs there. The metrics endpoint still works; only per-GPU attribution does not.
	GPUIdentityCollapsed GPUIdentity = "collapsed"
)

// ParseGPUIdentity reads an identity a Slurm run of deploy-device-metrics-exporter reported. Anything
// but distinct is collapsed: an identity swallow cannot confirm is never reported as reliable.
func ParseGPUIdentity(value string) GPUIdentity {
	if GPUIdentity(value) == GPUIdentityDistinct {
		return GPUIdentityDistinct
	}
	return GPUIdentityCollapsed
}

// DeviceMetricsExporterSettings is the user's Device Metrics Exporter intent in a Slurm deploy
// request. InstallMethod chooses how the Platform's own dashboards are installed; empty is the
// container method.
type DeviceMetricsExporterSettings struct {
	Enabled       bool
	InstallMethod ObservabilityInstallMethod
}

// NormalizeDeviceMetricsExporterSettings defaults the install method and refuses an unknown one.
func NormalizeDeviceMetricsExporterSettings(settings DeviceMetricsExporterSettings) (DeviceMetricsExporterSettings, error) {
	method, err := normalizeObservabilityInstallMethod(settings.InstallMethod, ErrInvalidDeviceMetricsExporter)
	if err != nil {
		return DeviceMetricsExporterSettings{}, err
	}
	return DeviceMetricsExporterSettings{Enabled: settings.Enabled, InstallMethod: method}, nil
}

// DeviceMetricsExporter is the Platform's swallow-managed Device Metrics Exporter record.
// ObservabilityServerID names the primary controller, which hosts the Platform's own dashboards
// (installed by InstallMethod). GPUIdentity is what the latest successful install found.
// LastWorkflowID is the fence: only that
// Workflow's Task may move the State. Written only through DeviceMetricsExporterRecorder, never by a
// Platform Update.
type DeviceMetricsExporter struct {
	Enabled               bool
	Version               string
	InstallMethod         ObservabilityInstallMethod
	ObservabilityServerID string
	State                 DeviceMetricsExporterState
	GPUIdentity           GPUIdentity
	LastWorkflowID        string
	UpdatedAt             time.Time
}

// Managed reports whether swallow currently manages the exporter on the Platform. A nil record
// (never enabled) and an absent one (uninstalled) are both unmanaged.
func (e *DeviceMetricsExporter) Managed() bool {
	return e != nil && e.State != DeviceMetricsExporterAbsent
}

// DeviceMetricsExporterLaunch adds the Device Metrics Exporter to a Slurm deployment Workflow: the
// Managed Software device-metrics-exporter composed onto every GPUComputeServerIDs node.
// ObservabilityServerID is the primary controller and InstallMethod how the Platform's own
// dashboards are installed there. TrustedVars are the Slurm side's swallow_device_metrics_exporter_*
// variables (job attribution, topology), laid over the software install's own.
type DeviceMetricsExporterLaunch struct {
	ObservabilityServerID string
	GPUComputeServerIDs   []string
	InstallMethod         ObservabilityInstallMethod
	TrustedVars           map[string]any
}

// DeviceMetricsExporterRecorder persists a Platform's Device Metrics Exporter record. Like
// OmnistatRecorder it is separate from PlatformRepository so the record has only its writers: the
// deploy use case accepting it, the observer and the completion of the Task applying it, and the
// uninstall completion marking it absent.
type DeviceMetricsExporterRecorder interface {
	// SetDeviceMetricsExporter replaces the record; nil removes it. It returns ErrPlatformNotFound
	// for a missing Platform.
	SetDeviceMetricsExporter(ctx context.Context, platformID string, exporter *DeviceMetricsExporter) error
	// UpdateDeviceMetricsExporterState moves the state only while the record's LastWorkflowID equals
	// workflowID and reports whether it did. A missing Platform or a different latest Workflow is not
	// an error: the observer of a superseded or deleted Platform's Task has nothing to do.
	UpdateDeviceMetricsExporterState(ctx context.Context, platformID, workflowID string, state DeviceMetricsExporterState, at time.Time) (bool, error)
	// UpdateDeviceMetricsExporterGPUIdentity records what an install found, under the same fence.
	UpdateDeviceMetricsExporterGPUIdentity(ctx context.Context, platformID, workflowID string, identity GPUIdentity, at time.Time) (bool, error)
}

// DeviceMetricsExporterAssignments is the software context's record of the exporter on a Platform's
// Servers (their device-metrics-exporter Software Assignments, decision 068). The Slurm uninstall
// removes the exporter from every target, so its successful completion marks those records absent
// through this port, and a deployment whose GPU Operator runs its own exporter reads through it which
// targets still have the standalone one; the platform context never reads Software Assignments
// itself.
type DeviceMetricsExporterAssignments interface {
	// MarkDeviceMetricsExporterRemoved marks the device-metrics-exporter Software Assignment of
	// every Server in serverIDs absent. A Server without one, or whose one is already absent, is
	// skipped, so a rerun is a no-op.
	MarkDeviceMetricsExporterRemoved(ctx context.Context, serverIDs []string) error
	// ServersWithDeviceMetricsExporter returns the Servers in serverIDs whose
	// device-metrics-exporter Software Assignment is not absent, in serverIDs' order.
	ServersWithDeviceMetricsExporter(ctx context.Context, serverIDs []string) ([]string, error)
}

var (
	// ErrInvalidDeviceMetricsExporter means a Device Metrics Exporter request cannot apply, for
	// example on a Kubernetes Platform, together with Omnistat, without a GPU compute node, or when
	// the process cannot record it.
	ErrInvalidDeviceMetricsExporter = errors.New("invalid Device Metrics Exporter request")
)

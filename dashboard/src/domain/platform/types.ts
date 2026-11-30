/**
 * A platform swallow knows about, and the shape of a request to deploy one.
 *
 * swallow owns a platform's registration and policy, and — for a platform it builds — the
 * intent to deploy it. Membership is read from the platform's own API and appears on each
 * server's membership axis, so a platform's members are servers, not a field here. See
 * docs/development/glossaries/terms/platform.md and the Node Role glossary.
 */

import type { Condition } from "@/domain/convergence/types";
import type { DeployTarget, DeploymentNetworkMode } from "@/domain/provisioning/types";

export type PlatformType = "kubernetes" | "slurm";

/** Observed Server hardware floor for Slurm deployment eligibility. */
export interface MinimumResources {
  cpuCores: number;
  memoryMiB: number;
  storageGB: number;
}

/** Current global Slurm deployment requirement; null means resource filtering is disabled. */
export interface SlurmDeploymentRequirement {
  platformType: "slurm";
  minimumResources: MinimumResources | null;
  updatedAt: string | null;
}

/**
 * How deleting a platform treats its members (platforms.md "Delete A Platform"). releaseServers
 * releases each member to the provider in the uninstall instead of removing the platform software;
 * releaseOptions then mirrors the standalone Release action. cancelActiveWorkflows asks the backend
 * to cancel the Workflows still holding the members (a failed or running deployment) before the
 * uninstall starts (decision 061). The record is deleted once the uninstall succeeds. The field
 * names match the api-server Delete body.
 */
export interface UninstallPlatformOptions {
  releaseServers: boolean;
  releaseOptions: {
    erase: boolean;
    secureErase: boolean;
    quickErase: boolean;
    unbindStaticIps: boolean;
  };
  cancelActiveWorkflows?: boolean;
}

/** One member of a Platform spec: a Server and its roles in the platform type's vocabulary. */
export interface PlatformMember {
  serverId: string;
  roles: string[];
}

/**
 * How one member a spec drops leaves the Platform (platforms.md "Remove members"): how long its
 * running jobs are waited for (`drainTimeoutSeconds`, 0 for the API's default of 600, at most 86400),
 * whether they are cancelled at that timeout (`force`) instead of failing the removal, and whether the
 * Server is then released to its provisioner with the erase and static-IP options. An entry for a
 * Server that stays a member is ignored by the API.
 */
export interface PlatformMemberRemoval {
  serverId: string;
  drainTimeoutSeconds: number;
  force: boolean;
  releaseServer: boolean;
  erase: boolean;
  secureErase: boolean;
  quickErase: boolean;
  unbindStaticIps: boolean;
}

/**
 * The Deployment Template a member was installed from (platforms.md "Spec and status").
 * `matchesTemplate` is false when the template installs something else since (it changed after the
 * member was installed) or no longer exists. Written by swallow, never by a client.
 */
export interface PlatformMemberTemplate {
  serverId: string;
  templateId: string;
  deployedAt: string;
  matchesTemplate: boolean;
}

/** The removal choices an absent Platform's spec carries. */
export interface PlatformRemoval {
  releaseServers: boolean;
  erase: boolean;
  secureErase: boolean;
  quickErase: boolean;
  unbindStaticIps: boolean;
  cancelActiveWorkflows: boolean;
}

/**
 * A Platform's desired state (platforms.md "Spec and status"): its members, the type's own
 * settings, and how members that are not deployed get their OS. Inline user data is never returned.
 */
export interface PlatformSpec {
  desired: "present" | "absent";
  members: PlatformMember[];
  settings: Record<string, unknown>;
  machinePreparation: PlatformSpecMachinePreparation | null;
  /** Choices for the members this spec drops; empty when no removal is pending. */
  memberRemovals: PlatformMemberRemoval[];
  removal: PlatformRemoval | null;
}

/**
 * A spec's machine preparation as it is read back: the request shape, except that user data
 * carries only its mode. Written back unchanged it keeps the stored user data.
 */
export interface PlatformSpecMachinePreparation {
  mode?: string;
  templateId?: string;
  settings?: { imageId?: string; deployTarget?: string };
  userData?: { mode?: string; value?: string };
  network?: {
    mode?: string;
    subnetId?: string;
    defaultGateway?: boolean;
    assignments?: Array<{ serverId: string; interfaceId?: string; subnetId?: string; ipAddress?: string; templateId?: string }>;
  };
  /**
   * The Deployment Templates the Platform creates from this machine preparation for its node groups
   * (decision 083). A client writes them back unchanged: a group may name one that is created only
   * when the change is carried out.
   */
  generatedTemplates?: Array<{ id: string; name: string; integrationId: string; group: string }>;
}

/** The change a Platform's realizing Workflow carries out (platforms.md "Spec And Status"). */
export type PlatformRealizingChange =
  | 'deploy'
  | 'scale-out'
  | 'scale-in'
  | 'reconfigure'
  | 'hardware-counters'
  | 'gpu-operator'
  | 'uninstall'
  | (string & {});

/**
 * What swallow realized and judged for a Platform's spec: the generation the applied spec
 * realized, the shared Conditions (`realized`, `drifted`), and the Workflow realizing a newer one.
 */
export interface PlatformStatus {
  observedGeneration: number;
  conditions: Condition[];
  applied: PlatformSpec | null;
  realizingWorkflowId: string | null;
  /**
   * What `realizingWorkflowId` carries out, while `lifecycleState` follows only deploys and
   * uninstalls; kept while that Workflow has failed. Null without a realizing Workflow or for one
   * started before the API reported it. A newer backend may send another value.
   */
  realizingChange: PlatformRealizingChange | null;
  /** The Pool every node is placed in; null when they are in different Pools or none (admins manage it). */
  poolId: string | null;
  /** The template each member installed from a Deployment Template came from; empty when none did. */
  memberTemplates: PlatformMemberTemplate[];
}
/** Whether swallow registered the platform or deployed it through a durable operation. */
export type PlatformOrigin = "registered" | "deployed";

/** Lifecycle derived by the API from durable deploy and uninstall operations. */
export type PlatformLifecycleState =
  | "registered"
  | "planned"
  | "deploying"
  | "deploy_failed"
  | "active"
  | "uninstalling"
  | "uninstall_failed"
  | "uninstalled";

/** Deployment topology derived from the original role assignments. */
export type KubernetesTopology =
  "standalone" | "multi-node" | "high-availability";

/** Non-secret deployment intent projected from durable Operation provenance. */
export interface PlatformDeployment {
  topology: KubernetesTopology;
  roleAssignments: RoleAssignment[];
  /**
   * Slurm login (submission) host serverIds. They are neither role assignments nor members, so
   * the Slurm view resolves them to an address to show which host to use to operate the cluster.
   * Empty for Kubernetes and for a Slurm cluster with no login node.
   */
  loginServerIds?: string[];
  machinePreparation?: PlatformMachinePreparation;
}

/**
 * Which subsystem owns the GPU stack. A Kubernetes deploy derives it from the GPU Operator
 * feature (`gpu-operator` when enabled, `provisioning` otherwise), so the dashboard never asks
 * for it directly; `gpu-operator` without a swallow-managed operator means one managed elsewhere.
 */
export type GPUStackOwner = "provisioning" | "gpu-operator";

/**
 * The GPU Allocation Mode (glossary): how the GPU Operator exposes GPUs to workloads.
 * `device-plugin` registers the `amd.com/gpu` extended resource; `dra` publishes ResourceSlice
 * devices claimed through ResourceClaims. Exactly one is active at a time.
 */
export type GPUAllocationMode = "device-plugin" | "dra";

/**
 * Device plugin resource naming: `single` always names the resource `amd.com/gpu`; `mixed`
 * names partitioned GPUs per partition type.
 */
export type GPUResourceNaming = "single" | "mixed";

/**
 * The GPU Operator State (glossary): where the latest swallow change to a Platform's GPU
 * User stands, projected from the Task applying it. `failed` means the cluster may still run
 * the previous settings; `absent` means swallow manages no operator there any more.
 */
export type GPUOperatorState = "installing" | "ready" | "failed" | "uninstalling" | "absent";

/**
 * The settings a client sends to install or change the GPU Operator — the deploy request's
 * `gpuOperator` and the `PUT .../gpu-operator` body share it (platforms.md, "Settings"). Omitted
 * fields take the backend defaults: the default release, `device-plugin`, `single`, the node
 * labeller on, and the Device Metrics Exporter off. No field names nodes: the operator manages
 * every node its Node Feature Discovery marks as an AMD GPU node. `{ enabled: false }` uninstalls.
 */
export interface GPUOperatorSettings {
  enabled: boolean;
  version?: string;
  allocationMode?: GPUAllocationMode;
  draDriverVersion?: string;
  resourceNaming?: GPUResourceNaming;
  nodeLabeller?: boolean;
  metricsExporter?: boolean;
  /**
   * Auto Node Remediation (platforms.md "Auto Node Remediation"). Omitted or null, it is on while
   * the exporter and the Platform's Node Problem Detector both are, and stays off on a node with an
   * SR-IOV virtual function; `false` turns it off. `true` is 400 while either is off and fails the
   * run on such a node, so the dashboard never sends it.
   */
  autoNodeRemediation?: boolean | null;
  /**
   * How the operator remediates the nodes each condition reports (platforms.md "Remediation
   * Mappings"); omitted, null, or empty keeps only the built-in mappings. They take effect only
   * while Auto Node Remediation does and are kept in the spec while it is off.
   */
  remediationMappings?: GPUOperatorRemediationMapping[] | null;
}

/**
 * A remediation mapping of the GPU Operator's Auto Node Remediation (platforms.md "Remediation
 * Mappings"): how the operator repairs a node on which `nodeCondition` turns `True`. A mapping for
 * one of the detector's AMD GPU conditions replaces its built-in mapping; one for another condition
 * type (for example a custom monitor's) makes that condition start a repair too. Every omitted
 * field takes the built-in value: no physical action, at most 3 runs per node in 15m, and RVS
 * `gst_single` once with a 600-second timeout, stopping at the first failure. A node that runs
 * from RAM never reboots, whatever `skipRebootStep` says.
 */
export interface GPUOperatorRemediationMapping {
  nodeCondition: string;
  skipRebootStep?: boolean | null;
  /** The node stays out of service until a person adds the operator's resume label to it. */
  physicalActionNeeded?: boolean | null;
  /** At most 512 characters, none of them a single quote, a brace, or a control character. */
  notifyRemediationMessage?: string | null;
  recoveryPolicy?: GPUOperatorRecoveryPolicy | null;
  validationTestsProfile?: GPUOperatorValidationTestsProfile | null;
}

/** How often the operator may remediate one node: runs per window, a duration from 1m to 168h. */
export interface GPUOperatorRecoveryPolicy {
  maxAllowedRunsPerWindow?: number | null;
  windowSize?: string | null;
}

/** The GPU test a remediation runs before the node returns to service; RVS is the only framework. */
export interface GPUOperatorValidationTestsProfile {
  framework?: "RVS" | null;
  recipe?: string | null;
  iterations?: number | null;
  stopOnFailure?: boolean | null;
  timeoutSeconds?: number | null;
}

/**
 * A custom monitor of a Kubernetes Platform's Node Problem Detector (platforms.md "Custom
 * Monitors"): a check a person writes that the detector runs next to its built-in checks and that
 * reports condition types of its own; it cannot replace a built-in check or reuse its condition
 * types. `config` is the detector's monitor configuration, whose `plugin` matches `kind`; `scripts`
 * are the files a `custom-plugin` monitor runs, mounted executable at `/custom-config/<name>`. The
 * scripts run as root in a privileged container on the nodes, so only users who may change the
 * Platform's spec (its Pool's owners and admins) may write them; Pool members can read them.
 */
export interface NodeProblemDetectorCustomMonitor {
  name: string;
  kind: NodeProblemDetectorMonitorKind;
  /** Omitted means `all`. */
  target?: NodeProblemDetectorMonitorTarget;
  config: Record<string, unknown>;
  scripts?: NodeProblemDetectorScript[] | null;
}

/** `system-log` watches a log (kmsg, journald, or a file); `custom-plugin` runs scripts. */
export type NodeProblemDetectorMonitorKind = "system-log" | "custom-plugin";

/**
 * `all` runs on every node; `gpu` only on the nodes the GPU Operator's AMD GPU checks cover, so it
 * runs nowhere while those checks are off.
 */
export type NodeProblemDetectorMonitorTarget = "all" | "gpu";

/** A file a custom-plugin monitor runs: content starts with `#!`, and the name does not end in `.json`. */
export interface NodeProblemDetectorScript {
  name: string;
  content: string;
}

/**
 * A Platform's swallow-managed GPU Operator as the API records it: the latest requested settings
 * (normalized, so every field is present) and the state of the Workflow applying them.
 * `draDriverVersion` is null outside DRA mode; `lastWorkflowId` links to that Workflow.
 * `autoNodeRemediationOutcome` is null until a run reports on Auto Node Remediation.
 */
export interface PlatformGPUOperator {
  enabled: boolean;
  version: string;
  allocationMode: GPUAllocationMode;
  draDriverVersion: string | null;
  resourceNaming: GPUResourceNaming;
  nodeLabeller: boolean;
  metricsExporter: boolean;
  state: GPUOperatorState;
  lastWorkflowId: string | null;
  updatedAt: string;
  autoNodeRemediationOutcome: AutoNodeRemediationOutcome | null;
}

/**
 * What the last GPU Operator run reported about Auto Node Remediation: `active`, or left off while
 * `virtualFunctionServerIds` names the Servers that reach their AMD GPUs through an SR-IOV virtual
 * function (empty when the spec or a missing exporter or detector left it off).
 */
export interface AutoNodeRemediationOutcome {
  active: boolean;
  virtualFunctionServerIds: string[];
  reportedAt: string;
}

/**
 * One AMD GPU Operator release swallow ships and verified (`GET .../gpu-operator/releases`).
 * Kubernetes versions are `major.minor`; a Platform's k0s version must be at least
 * `minKubernetesVersion`, and `draMinKubernetesVersion` for DRA.
 */
export interface GPUOperatorRelease {
  version: string;
  default: boolean;
  minKubernetesVersion: string;
  draMinKubernetesVersion: string;
  draDriverVersions: string[];
  defaultDraDriverVersion: string;
}

/**
 * A Monitoring Link (glossary): a name and absolute http(s) URL pointing at a monitoring UI that
 * belongs to the Platform, such as the `Platform Grafana` swallow installs on a Slurm Platform and
 * links itself. swallow never queries it; it is a shortcut, not a metrics source. Users set theirs
 * through the API/CLI `PATCH`.
 */
export interface MonitoringLink {
  name: string;
  url: string;
}

/**
 * Where the latest swallow change to a Slurm Platform's Omnistat stands (glossary Omnistat State,
 * platforms.md "Omnistat"): projected from the Workflow Task installing it, never a live probe.
 */
export type OmnistatState = "installing" | "ready" | "failed" | "absent";

/**
 * How a Slurm deploy installs the Platform's own Grafana on the primary controller (platforms.md
 * "Platform Monitoring Dashboards"): `container` (default) on its container runtime, or `native`
 * from Grafana's package repository. The monitoring feature's `installMethod` carries it; without a
 * feature the Grafana takes `container`.
 */
export type ObservabilityInstallMethod = "container" | "native";

/**
 * Where the latest swallow change to a Slurm Platform's Device Metrics Exporter stands (glossary
 * Device Metrics Exporter, platforms.md "Device Metrics Exporter"): projected from the Workflow Task
 * installing it, never a live probe. Same values and meaning as the Omnistat State.
 */
export type DeviceMetricsExporterState = "installing" | "ready" | "failed" | "absent";

/**
 * Whether the Device Metrics Exporters tell a Platform's GPUs apart, which per-GPU job attribution
 * depends on (platforms.md "Device Metrics Exporter"). `collapsed` means at least one node reports
 * fewer distinct GPU ids than GPUs (MI308X virtual functions all report 0): metrics flow, but a job
 * is attributed to the wrong GPUs there. Known only after a successful install.
 */
export type GPUIdentity = "distinct" | "collapsed";

/**
 * The container runtime a Slurm deploy installs on its compute and login nodes for containerized
 * workloads (platforms.md "Container Runtime"). It is Managed Software on each Server, not a
 * Platform component; the Platform records only the choice.
 */
export type SlurmContainerRuntime = "docker-ce" | "podman";

/**
 * Whether a compute node collects the GPU hardware counters its deployment asked for (glossary
 * Omnistat Hardware Counters, platforms.md "Omnistat"). `unavailable` is not a failure: the node's
 * exporter runs without them and its other metrics are collected.
 */
export type HardwareCounterState = "collecting" | "unavailable";

/**
 * Why a compute node does not collect the hardware counters; the glossary's values, exactly.
 */
export type HardwareCounterReason =
  | "no_gpu"
  | "rocm_unsupported"
  | "glibc_too_old"
  | "artifact_unavailable"
  | "probe_failed"
  | "exporter_failed";

/** One compute node's hardware counters outcome; `reason` is null while it collects. */
export interface HardwareCounterNode {
  serverId: string;
  state: HardwareCounterState;
  reason: HardwareCounterReason | null;
}

/**
 * The hardware counters part of a Platform's Omnistat: `requested` is the deployment's intent, and
 * `nodes` the outcome the install of `lastWorkflowId` recorded, sorted by Server id. `nodes` is empty
 * until that install succeeded and when nothing was requested; swallow does not watch the nodes
 * afterwards.
 */
export interface PlatformOmnistatHardwareCounters {
  requested: boolean;
  nodes: HardwareCounterNode[];
}

/**
 * The swallow-managed Omnistat of a Slurm Platform: AMD's Slurm-aware monitoring, with its exporter
 * on every compute node, scraped by the Site Prometheus. `observabilityServerId` is the primary
 * controller, which hosts the Platform's Grafana installed by `installMethod`; that Grafana is
 * reached through the `Platform Grafana` Monitoring Link. swallow never queries Omnistat.
 */
export interface PlatformOmnistat {
  enabled: boolean;
  version: string;
  installMethod: ObservabilityInstallMethod;
  observabilityServerId: string;
  state: OmnistatState;
  hardwareCounters: PlatformOmnistatHardwareCounters;
  lastWorkflowId: string | null;
  updatedAt: string;
}

/**
 * The swallow-managed Device Metrics Exporter of a Slurm Platform: AMD's per-GPU exporter on every
 * GPU compute node with Slurm job attribution, scraped by the Site Prometheus.
 * `observabilityServerId` is the primary controller, which hosts the Platform's Grafana installed by
 * `installMethod`. `gpuIdentity` is null until an install succeeded.
 */
export interface PlatformDeviceMetricsExporter {
  enabled: boolean;
  version: string;
  installMethod: ObservabilityInstallMethod;
  observabilityServerId: string;
  state: DeviceMetricsExporterState;
  gpuIdentity: GPUIdentity | null;
  lastWorkflowId: string | null;
  updatedAt: string;
}

/**
 * Freshness of the last membership read. `matchedCount` below `memberCount` means the
 * platform contains machines swallow does not manage, which is worth showing rather than
 * hiding.
 */
export interface PlatformSyncState {
  lastStartedAt: string | null;
  lastSucceededAt: string | null;
  lastError: string | null;
  memberCount: number;
  matchedCount: number;
}

export interface Platform {
  id: string;
  siteId: string;
  name: string;
  type: PlatformType;
  origin: PlatformOrigin;
  lifecycleState: PlatformLifecycleState;
  lifecycleOperationId: string | null;
  /** Null for registered Platforms and historical deployments without complete intent. */
  deployment: PlatformDeployment | null;
  /** Null while a platform is registered or declared but not yet reachable. */
  integrationId: string | null;
  gpuStackOwner: GPUStackOwner;
  /** The swallow-managed GPU Operator; null when swallow never managed one on this Platform. */
  gpuOperator: PlatformGPUOperator | null;
  /** User-registered links to the runtime's own monitoring UI; always an array. */
  monitoringLinks: MonitoringLink[];
  /** The swallow-managed Omnistat of a Slurm Platform; null when swallow never installed it. */
  omnistat: PlatformOmnistat | null;
  /** The swallow-managed Device Metrics Exporter of a Slurm Platform; null when never installed. */
  deviceMetricsExporter: PlatformDeviceMetricsExporter | null;
  /** The container runtime a Slurm deploy installed on compute and login nodes; null when off. */
  containerRuntime: SlurmContainerRuntime | null;
  /** User-set amdgpu module options the deploy recorded; null when none were set. */
  gpuDriver: GPUDriverSettings | null;
  /** The user's Slurm GPU GRES type name; null when the deploy derived it from the GPUs. */
  gpuGresType: string | null;
  /** Whether the Slurm deploy set up native OCI containers (`srun --container`); false otherwise. */
  ociContainers: boolean;
  /** Whether the Slurm deploy installed the host MPI stack for `srun --mpi=pmix_v5`; false otherwise. */
  pmix: boolean;
  sync: PlatformSyncState;
  /** The spec generation; 0 until the platform controller adopts a Platform deployed before specs. */
  generation: number;
  /** The desired state; null until the Platform is adopted. */
  spec: PlatformSpec | null;
  status: PlatformStatus;
  createdAt: string;
  updatedAt: string;
}

/** The part a server plays in a platform. The k0s term "controller" never appears here. */
export type NodeRole = "control-plane" | "worker";

/** Desired role and optional workload co-location for one deployment target. */
export interface RoleAssignment {
  serverId: string;
  role: NodeRole;
  /** A control-plane Server also registers as a schedulable Kubernetes node. */
  runWorkloads?: boolean;
}

/**
 * A request to deploy a k0s platform onto already-deployed servers. Optional CIDRs fall
 * back to backend defaults. `apiVip` is required only when role
 * assignments infer a highly available control plane; one-control-plane deployments use
 * that Server's address after the deploy: the observed address of a reused deployed Server,
 * the static address of one provisioned with static addressing, and for automatic or DHCP
 * addressing the address it gets when provisioned, which its address before does not predict.
 */
export interface PlatformMachinePreparation {
  mode: "existing_os" | "provision_os";
  templateId?: string;
  /** The image and Deploy Target of the provisioned targets, in the OS Deployment vocabulary. */
  settings?: { imageId?: string; deployTarget?: DeployTarget };
  userData?: { mode: "inherit" | "replace" | "omit"; value?: string };
  network?: {
    // Deployment addressing intent, the provisioning contract's network.mode: "automatic" is
    // provider auto-assign, "dhcp" the network's own DHCP, "static" a per-target address.
    mode: DeploymentNetworkMode;
    subnetId?: string;
    defaultGateway: boolean;
    assignments: Array<{
      serverId: string;
      interfaceId: string;
      subnetId?: string;
      ipAddress?: string;
    }>;
  };
}

/**
 * One Slurm deployment target's per-daemon roles. Unlike Kubernetes these are not mutually
 * exclusive: a Server may run the controller daemon (slurmctld), the compute daemon (slurmd),
 * or both. A Server running neither is not part of the cluster.
 */
export interface SlurmNodeAssignment {
  serverId: string;
  controller: boolean;
  compute: boolean;
  login: boolean;
}

/**
 * The optional shared workload filesystem (user/job data), distinct from controller state.
 * `mode` is "self-hosted" (the login node exports NFS) or "external" (a user NFS URL);
 * `type` is "nfs"; `mountPath` is a non-overlapping path (never /home). `nfs.url` is required
 * for external mode. Omitting the whole object means no shared workload filesystem.
 */
export interface SlurmWorkloadStorageSpec {
  mode: 'self-hosted' | 'external';
  type: 'nfs';
  mountPath: string;
  nfs?: { url: string; mountOptions?: string };
}

/**
 * A request to deploy a Slurm platform. `clusterName` defaults to a sanitized platform name.
 * `apiVersion` pins the slurmrestd endpoint version recorded in the credential.
 * `stateSaveLocation` is an optional override of the slurmctld state directory (the backend
 * provisions HA shared state automatically). A node may be controller, compute, login, or a
 * combination. `workloadStorage` is optional shared user-data storage.
 */
export interface SlurmDeploymentSpec {
  /** Node groups (glossary Node Group); omitted, the API derives one per role from the assignments. */
  nodeGroups?: SlurmNodeGroupSpec[];
  /** Partitions (glossary Slurm Partition); omitted, the one default partition `main` over every compute node. */
  partitions?: SlurmPartitionSpec[];
  clusterName?: string;
  apiVersion?: string;
  stateSaveLocation?: string;
  nodeAssignments: SlurmNodeAssignment[];
  workloadStorage?: SlurmWorkloadStorageSpec;
  /** Names the GPU GRES type (for example `mi308x_vf`); omitted derives it from the GPUs. */
  gpuGresType?: string;
  /** Sets up native OCI containers: crun and a configless oci.conf (platforms.md "Native OCI Containers"). */
  ociContainers?: boolean;
  /** Installs OpenMPI with PMIx for `srun --mpi=pmix_v5` (platforms.md "MPI (PMIx)"). */
  pmix?: boolean;
}

/**
 * One node group of a Slurm Platform's `slurm.nodeGroups` (platforms.md "Node groups and
 * partitions"): members sharing one role that the Platform scales together, installing new members
 * from `templateId` (omitted: the machine preparation's template, or one the Platform generates).
 * `expectedGpusPerNode` marks a node with fewer GPUs `gpu_degraded` instead of refusing it.
 */
export interface SlurmNodeGroupSpec {
  name: string;
  role: 'controller' | 'compute' | 'login';
  templateId?: string;
  expectedGpusPerNode?: number;
  members: string[];
}

/**
 * One partition of `slurm.partitions`: a scheduling queue over compute groups. Exactly one is the
 * default; `maxTime` is a Slurm time or `INFINITE`; `defMemPerCpu` (MiB) is otherwise the smallest
 * per-CPU share of the partition's nodes; `overSubscribe` is `NO` unless set (and `EXCLUSIVE` on
 * every partition with Omnistat).
 */
export interface SlurmPartitionSpec {
  name: string;
  default: boolean;
  groups: string[];
  maxTime?: string;
  defMemPerCpu?: number;
  overSubscribe?: 'NO' | 'YES' | 'FORCE' | 'EXCLUSIVE';
  allowGroups?: string[];
}

/**
 * amdgpu kernel module options for every GPU node of a deploy, by option name. Options a node's
 * GPU topology needs are applied without being listed here; an option named here wins.
 */
export interface GPUDriverSettings {
  moduleOptions: Record<string, string>;
}

/**
 * A request to deploy a platform onto Ready or already-deployed servers. `type` selects the
 * platform: "kubernetes" (default) reads the k0s fields; "slurm" reads `slurm`. Optional CIDRs
 * fall back to backend defaults. `apiVip` is required only when role assignments infer a highly
 * available control plane; one-control-plane deployments use that Server's address after the
 * deploy (its observed address only when it is already deployed and reused).
 * `gpuOperator` installs the AMD GPU Operator with a Kubernetes deploy; `gpuStackOwner` is then
 * derived by the backend and may be omitted. `containerRuntime` installs Docker CE or Podman on
 * every compute and login node, and `omnistat` installs Omnistat (its `hardwareCounters`, false when
 * omitted, also collects GPU hardware counters where a node can); `deviceMetricsExporter` installs
 * AMD's Device Metrics Exporter instead (never both, and it needs a compute node with AMD GPUs). All
 * three are Slurm-only and rejected for Kubernetes; the enabled feature's `installMethod` chooses how
 * the Platform's Grafana is installed. `monitoringDashboards` (default on) gives the Platform its own
 * Grafana: on a Slurm Platform's primary controller, in a Kubernetes Platform's cluster.
 * `nodeProblemDetector` (Kubernetes only, off when omitted) runs the Node Problem Detector on every
 * node of the cluster, GPU or not; the API also accepts a bare boolean, which the dashboard never sends.
 * `gpuDriver` applies to the GPU nodes of either type. `timeSyncCheck` decides what the
 * deployment's time-sync check does with a node whose clock is unsynchronized or too far from the
 * installation's NTP server: `enforce` (the backend default) fails the deployment, `warn` reports it.
 */
export interface DeployPlatformInput {
  siteId: string;
  name: string;
  type?: PlatformType;
  gpuStackOwner?: GPUStackOwner;
  gpuOperator?: GPUOperatorSettings;
  gpuDriver?: GPUDriverSettings;
  containerRuntime?: { kind: SlurmContainerRuntime };
  omnistat?: { enabled: boolean; installMethod?: ObservabilityInstallMethod; hardwareCounters?: boolean };
  deviceMetricsExporter?: { enabled: boolean; installMethod?: ObservabilityInstallMethod };
  k0sVersion?: string;
  podCidr?: string;
  serviceCidr?: string;
  apiVip?: string;
  apiVipPrefix?: number;
  roleAssignments?: RoleAssignment[];
  slurm?: SlurmDeploymentSpec;
  machinePreparation?: PlatformMachinePreparation;
  timeSyncCheck?: TimeSyncCheck;
  monitoringDashboards?: boolean;
  nodeProblemDetector?: { enabled: boolean };
}

/**
 * What a Platform deployment's time-sync check does with a problem (platforms.md "Time sync check",
 * glossary Time Sync Check, decision 065). The check runs on every node before the platform is
 * installed; OS provisioning, not the platform, configures time.
 */
export type TimeSyncCheck = 'enforce' | 'warn';

/**
 * One slurmctld controller as reported by slurmrestd ping, in SlurmctldHost failover order.
 * `status` is the controller RPC liveness (`up | down | unknown`), never monitoring health.
 */
export interface SlurmController {
  hostname: string
  primary: boolean
  status: string
}

/** A Slurm scheduling partition and its configured node set. */
export interface SlurmPartition {
  name: string
  state: string
  nodeSpec: string
  totalNodes: number
}

/**
 * One compute node's live Slurm scheduler state (idle/allocated/mixed/down/drain/...),
 * richer than the membership Member. `state` is scheduler state, not monitoring health.
 */
export interface SlurmClusterNode {
  name: string
  state: string
  cpus: number
  realMemoryMiB: number
  gres: string
  partitions: string[]
  address: string
}

/**
 * A Slurm platform's live cluster state, read on demand from slurmrestd. It is Slurm-native
 * and deliberately separate from the generic membership axis (compute only) and the
 * deployment intent; it powers the Slurm-specific management view.
 */
export interface SlurmCluster {
  controllers: SlurmController[]
  partitions: SlurmPartition[]
  nodes: SlurmClusterNode[]
}

/**
 * A written Platform spec, as the screen that sent it needs it to decide what comes next
 * (contract `change-plans.md`, "Approval On Submit"). Every dashboard write is confirmed by the
 * user, so it approves its Change Plan with the request; the plan still waits when the Change Plan
 * policy requires a separate approval or the plan has blockers.
 */
export interface PlatformChangeResult {
  platformId: string;
  /**
   * The Change Plan the write proposed; null when the platform controller converges the change
   * without one, when the Platform was deleted at once (`deleted`), or when a delete found its
   * uninstall already running and changed nothing.
   */
  planId: string | null;
  /**
   * The delete removed the Platform at once (the API's `204`), because nothing was installed: its
   * install never started, or its uninstall had already succeeded. Only a delete sets it; a missing
   * plan alone does not mean the Platform is gone.
   */
  deleted: boolean;
  /**
   * Whether that plan waits for a separate approval in Change Plans; false when it was approved
   * with the write (the change starts on its own) or there is no plan.
   */
  awaitingApproval: boolean;
  /** Why it waits, in the API's words (the plan's `stateReason`); empty when it does not wait. */
  waitReason: string;
  /** The waiting plan has blockers, so it cannot be approved until they are resolved. */
  blocked: boolean;
  /**
   * Sentences about the written spec that did not refuse it, in the API's words (for Slurm: a node
   * with fewer GPUs than its group expects, a group mixing GPU models); empty when there are none and
   * for a delete. The caller shows them after the write.
   */
  warnings: string[];
}

/** The report a membership sync returns; `unmatched` names members with no server. */
export interface MembershipReport {
  platformId: string;
  platformName: string;
  members: number;
  matched: number;
  cleared: number;
  unmatched: string[];
  error: string | null;
}

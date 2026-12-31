/**
 * A server is a projection of a machine in a provisioner's inventory. The backend
 * produces them by reconciliation, which is why there is no create input here.
 *
 * See docs/development/glossaries/terms/server.md and docs/decisions/002-server-identity.md.
 */

import type { Condition } from '@/domain/convergence/types'

/** Where a server came from. The external key the backend reconciles on. */
export interface ServerSource {
  siteId: string
  integrationId: string
  /** The provisioner's own identifier. Opaque: never parse it. */
  providerMachineId: string
}

/** Hardware identity, used by the backend to recognise a re-enrolled machine. */
export interface ServerHardware {
  systemUuid: string | null
  serialNumber: string | null
  macAddresses: string[]
}

export interface ServerGPU {
  vendor: string
  model: string
  count: number
  /** Workload accelerator capacity or a non-capacity local-console/BMC graphics controller. */
  kind: 'compute' | 'display'
}

/**
 * The swallow-defined OS Provisioning State (glossary term, decision 048): provider-neutral
 * values that each provisioner adapter maps its own lifecycle onto. Branch on this value;
 * `providerState` is the provisioner's own word (for example MAAS "Commissioning" while the
 * state is `inspecting`) and is for display only. The UI label is the value in title case
 * ("Ready", "Releasing").
 */
export type ProvisioningState =
  | 'new'
  | 'inspecting'
  | 'ready'
  | 'allocated'
  | 'deploying'
  | 'deployed'
  | 'releasing'
  | 'testing'
  | 'rescue'
  | 'broken'
  | 'failed'
  | 'retired'
  | 'unknown'

/**
 * The OS Provisioning States in which provider work is running, so the state changes without
 * user action. One set shared by the Deployment cell's progress cue, the list's
 * changing/polling logic, the detail page's follow poll, and the action gates that refuse to
 * race in-flight work, so the four never disagree.
 */
export const IN_PROGRESS_PROVISIONING_STATES: ReadonlySet<ProvisioningState> = new Set<ProvisioningState>([
  'inspecting',
  'deploying',
  'releasing',
  'testing',
])

/** True when `state` is one of {@link IN_PROGRESS_PROVISIONING_STATES}; an unobserved axis is not. */
export function isProvisioningInProgress(state: ProvisioningState | undefined): boolean {
  return state !== undefined && IN_PROGRESS_PROVISIONING_STATES.has(state)
}

export type DeploymentState =
  | 'deploying'
  | 'verifying'
  | 'succeeded'
  | 'failed'
  | 'requires_attention'
  | 'canceled'

/** swallow-owned result of the latest durable operating system deployment. */
export interface DeploymentAxis {
  state: DeploymentState
  operationId: string
  stepId: string
  attempt: number
  /**
   * Stable, machine-branchable error code of the failed Step (e.g.
   * `deployment_address_unavailable`). Lets the UI render a concise root cause without
   * parsing `statusReason`. Empty for a non-failed deployment.
   */
  code: string
  stage: string
  statusReason: string
  startedAt: string
  finishedAt: string | null
  updatedAt: string
}

export interface ProvisioningAxis {
  state: ProvisioningState
  /**
   * When swallow first observed `state` (servers-list.md): kept while the state is unchanged,
   * moved when it changes, and as precise as swallow's observation cadence rather than the
   * provider's own transition time. Absent when unknown, for example a projection stored before
   * the field existed. The running time of an in-progress provider state counts from it.
   */
  stateSince?: string
  providerState: string
  /**
   * The provisioner's own machine-level failure reason (e.g. "Failed to erase disks."), present
   * only for failure states (failed/broken/rescue) and absent otherwise. Display and diagnostics
   * only: it surfaces why a lifecycle action failed without reading the provider event log.
   */
  errorDescription?: string
  powerState: 'on' | 'off' | 'error' | 'unknown'
  /**
   * What the power driver lets the provisioner do, mirrored with `powerState` (servers-list.md,
   * the Power Configuration's `control`): it tells a Server without a usable driver (`none`,
   * `manual`) from one whose power the provisioner cannot read (`automatic` with `unknown` or
   * `error`), without the live Power Configuration read. Only the classification is mirrored; the
   * driver's parameters stay with the provisioner. Absent until observed, and a value this
   * dashboard does not know must be read like an absent one (`projectedPowerControl`).
   */
  powerControl?: PowerControl
  osSystem: string
  distroSeries: string
  /**
   * Effective display name of the currently deployed OS image (provider catalog name overlaid
   * with any swallow custom name). Mirrored when a deploy completes and refreshed by reconcile
   * (and by an image rename), so a freshly deployed Server shows the friendly name promptly.
   * Empty when nothing is deployed or the image could not be resolved from the catalog, in which
   * case the UI falls back to `osSystem`/`distroSeries`.
   */
  deployedImageName: string
  /**
   * Effective default login user of the deployed OS image (decision 039), mirrored like
   * `deployedImageName`. swallow automation logs in to the Server as this user, and it is the
   * account a user's Access Key authorizes on Servers the provisioner deployed. Absent when
   * nothing is deployed or no default user is known (automation then falls back to the Site SSH
   * user).
   */
  deployedImageDefaultUser?: string
  /**
   * The OS runs from memory and the disks are untouched, so everything on the root
   * filesystem is lost on reboot.
   *
   * Must be surfaced wherever the state is: no other field distinguishes this from the
   * same OS installed on disk, and anything written to such a machine silently
   * un-happens.
   */
  ephemeral: boolean
  /** The provisioner's own kernel label, e.g. "ga-24.04". Display only. */
  hweKernel: string
  /** The provisioner is refusing state-changing actions; explains a rejected deploy. */
  locked: boolean
  /**
   * The provisioner's storage layout cannot take a disk deployment until the Server is inspected
   * again (servers-list.md), for example a UEFI Server whose layout was built while it booted
   * BIOS. swallow refuses disk deployments while it is set; a RAM deployment is unaffected. A new
   * inspection that rebuilds the layout clears it. Absent means false.
   */
  inspectionRequired?: boolean
  /** swallow-authored explanation shown with `inspectionRequired`; absent when it is false. */
  inspectionRequiredReason?: string
  /**
   * The provisioner's labels for the last inspection and test run. Display only. The field
   * keeps its published name because it is the provider's result label, not a lifecycle state.
   */
  commissioningStatus: string
  testingStatus: string
  integrationId: string
  observedAt: string
}

/** Platform membership, owned by the platform's own API. Never written by swallow. */
export interface MembershipAxis {
  platformId: string
  /** The platform's name for this machine. */
  nodeName: string
  role: string
  state: string
  /**
   * The conditions the platform reports on the member besides its readiness, sorted by type. Always
   * present; empty when the platform reports none (Slurm, a k0s controller discovered through its
   * lease) and for a membership recorded before the field existed, until its Platform's next sync.
   */
  conditions: MembershipCondition[]
  observedAt: string
}

/**
 * A condition a Platform reports on a member node (servers-list.md, `membership.conditions`).
 *
 * Observed and display-only: it changes neither the member's `state` nor the Server's health. For
 * a Kubernetes Platform these are only the Node Problem Detector's conditions: `true` means the
 * problem it checks is present and `false` that it is not. `reason` and `message` are the
 * platform's display text and may be empty.
 */
export interface MembershipCondition {
  type: string
  status: 'true' | 'false' | 'unknown'
  reason: string
  message: string
  /** RFC 3339 time the status last changed; null when the platform reported none it could parse. */
  lastTransitionTime: string | null
}

/**
 * The swallow-owned Platform Claim (glossary Platform Claim, decision 067): the Platform whose
 * accepted deployment targets this Server. It is intent, not observation: unlike `membership` it
 * stays while the Platform is deploying, failed, or uninstalling, and it is cleared only when that
 * Platform's uninstall succeeds or its record is deleted. A claimed Server cannot be released
 * directly; the API refuses it with 409. The Platform's name is not included (it can change), so
 * callers resolve it from the Platform list.
 */
export interface PlatformClaim {
  platformId: string
  claimedAt: string
}

/**
 * swallow's monitoring answer for a Server (glossary Server Status, servers-list.md "Health"):
 *
 * - `up` / `down`: the Site Prometheus's latest scrape of the Server's Node Exporter answered or
 *   failed.
 * - `unknown`: swallow monitors the Server but has no answer for it (no sample yet, an exporter
 *   that is not installed yet, or no metrics Integration). A warning, never a failure.
 * - `not_applicable`: swallow does not monitor the Server (not deployed, absent, locked, or its
 *   Site's automation is off). Neutral: it says nothing about the machine, good or bad.
 *
 * The UI labels are Up, Down, Unknown, and N/A; the domain value is what flows through filters.
 */
export type HealthState = 'up' | 'down' | 'unknown' | 'not_applicable'

/**
 * The health axis as the list and the detail read it. swallow classifies it each time the Server
 * is read and never stores it, so it is always present on a read; only a live stream event leaves
 * it unresolved (see `StreamedServer` in the Server event stream port).
 */
export interface HealthAxis {
  state: HealthState
  /** The time of the Site Prometheus sample behind `up` or `down`; null for the other states. */
  observedAt: string | null
}

/**
 * Servers counted once each by health state. The shape the Overview aggregate sends
 * (`inventory.health`, where absent Servers count as `notApplicable`) and the one the dashboard
 * computes for a loaded working set, so both surfaces present the same four numbers.
 */
export interface ServerHealthCounts {
  up: number
  down: number
  unknown: number
  notApplicable: number
}

/**
 * Counts `servers` by {@link HealthState}; the four counts add up to `servers.length`. A state a
 * newer API might add counts as `notApplicable`, so it is neither a failure nor healthy and the sum
 * still matches the scope.
 */
export function countServerHealth(servers: readonly Server[]): ServerHealthCounts {
  const counts: ServerHealthCounts = { up: 0, down: 0, unknown: 0, notApplicable: 0 }
  for (const server of servers) {
    switch (server.status.health.state) {
      case 'up': counts.up += 1; break
      case 'down': counts.down += 1; break
      case 'unknown': counts.unknown += 1; break
      default: counts.notApplicable += 1
    }
  }
  return counts
}

/**
 * Where a Server's effective Server Default User comes from (glossary Server Default User,
 * decision 039): `server` was set by a user on this Server and verified by a Deployment Key
 * login; `os_image` is the deployed OS Image's default user.
 */
export type ServerDefaultUserSource = 'server' | 'os_image'

/**
 * The effective Server Default User the API resolves — the account swallow automation logs in as
 * with the Deployment Key and that Docker CE adds to the `docker` group. Read this rather than
 * `provisioning.deployedImageDefaultUser`, which stays the image's own value.
 */
export interface ServerDefaultUser {
  user: string
  source: ServerDefaultUserSource
}

/**
 * How a Server Default User may use sudo, as the verifying Deployment Key login observed it:
 * `passwordless`, `password_required` (automation uses the Site become password), or `unavailable`
 * (automation that needs root will fail).
 */
export type ServerDefaultUserSudo = 'passwordless' | 'password_required' | 'unavailable'

/**
 * Intent to set a Server Default User. `password` is the account's password, sent once so the API
 * can install the Deployment Key; it is never stored or returned, so callers must drop it after the
 * request.
 */
export interface SetServerDefaultUserInput {
  user: string
  password?: string
}

/** Outcome of setting a Server Default User (`PUT /servers/{id}/default-user`). */
export interface SetServerDefaultUserResult {
  defaultUser: ServerDefaultUser
  /** True when a password was given and the Deployment Key was installed (or already present). */
  keyInstalled: boolean
  sudo: ServerDefaultUserSudo
}

/**
 * What swallow's Redfish probe found about a Server's BMC (glossary BMC, decision 047):
 * `supported` — Redfish answers and the host has a virtual CD and boot override, so Boot Media can
 * be enabled; `unsupported` — Redfish answers but lacks one of them, or refuses a request Boot
 * Media needs (HTTP 403, for example a feature that needs a license); `unreachable` — no Redfish
 * service at the BMC address, or it rejected the provisioner's BMC account (HTTP 401); `no_bmc` — a virtual
 * machine, or the provisioner holds no BMC address. An unknown future value must be treated as not
 * supported.
 */
export type RedfishSupport = 'supported' | 'unsupported' | 'unreachable' | 'no_bmc'

/**
 * The latest Redfish capability probe of a Server's BMC — swallow-owned data with a probe time,
 * refreshed by the API's sweep and on demand. It never carries a credential.
 */
export interface RedfishCapability {
  support: RedfishSupport
  /** Why `support` is not `supported`; absent otherwise. */
  reason?: string
  serviceRoot?: string
  vendor?: string
  product?: string
  redfishVersion?: string
  firmwareVersion?: string
  /**
   * The BMC Profile (glossary BMC Profile) the probe recognized: `default` for a BMC of no family
   * swallow has verified, which gets only DMTF-standard behavior, or a family the api-server owns
   * (`ami`, `supermicro`, …). `null` when the probe did not reach the BMC or ran before profiles
   * existed. Display only: the dashboard never branches on a family, so a new one needs no change.
   */
  profile: string | null
  /** The Redfish System identified as the host (a GPU baseboard is never chosen). */
  systemId?: string
  virtualMedia: boolean
  /** Boot override modes the BMC allows besides Disabled: `Once`, `Continuous`. */
  bootOverrideModes: string[]
  probedAt: string
}

/**
 * How a Server's Boot ISO is attached (glossary Boot Media, decisions 047 and 055), decided by its
 * Power Configuration: `redfish` — the BMC mounts it as virtual media; `libvirt` — a virtual
 * machine's swallow Hypervisor puts it on the domain's CD-ROM and boots that first. `null` in a read
 * means neither probe found a method (or none ran yet). An unknown future value is treated as no
 * method the dashboard can drive.
 */
export type BootMediaMethod = 'redfish' | 'libvirt'

/**
 * What swallow's libvirt probe found about a virtual machine (decision 055): `supported` — its
 * Hypervisor answered and has the domain; `unsupported` — no such domain there; `unreachable` — the
 * Hypervisor could not be reached, refused the Deployment Key, or the account cannot use libvirt;
 * `no_hypervisor` — the virsh address's host is not a swallow Server of the Site. An unknown future
 * value is treated as not supported.
 */
export type LibvirtSupport = 'supported' | 'unsupported' | 'unreachable' | 'no_hypervisor'

/**
 * The latest probe of a virtual machine's Hypervisor — swallow-owned data with a probe time, like
 * the Redfish capability. `hypervisorServerId` is `null` when the address names no swallow Server.
 */
export interface LibvirtCapability {
  support: LibvirtSupport
  /** Why `support` is not `supported`; absent otherwise. */
  reason?: string
  hypervisorServerId: string | null
  /** The login account on the Hypervisor. */
  account?: string
  /** The libvirt domain name (the virsh power ID). */
  domain: string
  /** The storage pool the Boot ISO is uploaded to. */
  pool: string
  /** Whether the domain already has a CD-ROM; enabling adds one when it does not. */
  cdrom: boolean
  probedAt: string
}

/** The result of re-probing a Server's Boot Media method: both capabilities as stored. */
export interface BootMediaProbe {
  redfish: RedfishCapability | null
  libvirt: LibvirtCapability | null
}

/**
 * One libvirt domain on a Hypervisor (`GET /servers/{id}/virtual-machines`). `state` is libvirt's
 * own wording (`running`, `shut off`, …), shown as is. `serverId` is the Server that already has one
 * of its MAC addresses, `null` when it is not a Server yet.
 */
export interface VirtualMachine {
  name: string
  uuid: string
  state: string
  architecture: string
  macAddresses: string[]
  serverId: string | null
}

/** A Hypervisor's domains and the account swallow logged in as to read them. */
export interface HypervisorVirtualMachines {
  hypervisorServerId: string
  account: string
  items: VirtualMachine[]
}

/**
 * What last applied Boot Media to the BMC: the user's enable (`preflight`), the `ensure` Task of an
 * inspection or OS deployment, or the Boot ISO mount that booted the machine before it was a Server
 * (`enrollment`), after which swallow enabled Boot Media by itself.
 */
export type BootMediaApplier = 'preflight' | 'ensure' | 'enrollment'

/**
 * A Server's Boot Media setting (glossary Boot Media): the user's intent that the Server boot
 * a chosen Boot ISO first, plus the outcome of the last apply. It is intent and history, not the
 * BMC's live state. `bootOverride` is how persistently the BMC took it: `Continuous` (survives
 * reboots) or `Once` (the next boot only — every OS deployment re-applies it anyway).
 */
export interface BootMediaSetting {
  enabled: boolean
  /**
   * The chosen Boot ISO, kept when Boot Media is disabled so re-enabling offers it again. `null`
   * for a setting enabled before Boot ISOs existed (decision 047): such a Server must choose one,
   * and until it does its OS deployments stop at the Boot Media step.
   */
  isoId: string | null
  updatedAt: string
  lastAppliedAt: string | null
  lastAppliedBy?: BootMediaApplier
  bootOverride?: string
  /** The most recent failed apply, cleared by a successful one; it never changes `enabled`. */
  lastError?: string
  lastErrorAt: string | null
}

/** The BMC's Boot Media state as read live for one request. `ready` means the next boot starts from the ISO. */
export interface BootMediaLiveState {
  mediaInserted: boolean
  /** Verbatim from the BMC, which may rewrite the URL. */
  mediaImage?: string
  overrideEnabled?: string
  overrideTarget?: string
  ready: boolean
}

/**
 * The Boot ISO a Boot Media setting names, as the Server's Boot Media read resolves it. It stays
 * reported when it can no longer be mounted — the ISO was deleted (`name` is then empty), its file
 * is missing, or the installation has no Boot Media base URL — with `available: false` and the
 * API's `reason`, so the user sees what the setting points at and why it will not boot.
 */
export interface BootMediaImage {
  id: string
  name: string
  url: string
  available: boolean
  reason?: string
}

/**
 * A step of the Boot Media enable preflight, in the order they run (contract `apply.phase`):
 * `probing` the BMC's Redfish service, `ejecting` the previous Boot ISO when switching, `mounting`
 * the Boot ISO, `settling` (the fixed wait a fresh mount needs before the host may power on),
 * `directing` the next boots at the virtual CD, `verifying` both. Unneeded steps are skipped. A
 * future value may arrive; it is still a running preflight.
 */
export type BootMediaApplyPhase = 'probing' | 'ejecting' | 'mounting' | 'settling' | 'directing' | 'verifying'

/**
 * The enable preflight running on a Server, as the API records it while the PUT is outstanding,
 * so any tab or a reloaded page can follow it. Times are ISO timestamps from the API's clock;
 * `phaseEndsAt` is set only for a phase with a known end (`settling`).
 */
export interface BootMediaApply {
  isoId: string
  phase: BootMediaApplyPhase | string
  startedAt: string
  phaseStartedAt: string
  phaseEndsAt: string | null
}

/**
 * One Server's Boot Media (`GET /servers/{id}/boot-media`): its method (`null` when the probes found
 * none), the Boot ISO the setting names (`null` when it names none), the Server's setting (`null`
 * when never set), its Redfish capability (`null` before the first probe), its libvirt capability
 * (`null` unless it is a virsh virtual machine that was probed), the enable preflight running now
 * (`null` when none), and — only when asked for — the BMC's or Hypervisor's live state (`null` when
 * not read or the read failed, `liveError` saying why).
 */
export interface ServerBootMedia {
  serverId: string
  method: BootMediaMethod | null
  image: BootMediaImage | null
  setting: BootMediaSetting | null
  redfish: RedfishCapability | null
  libvirt: LibvirtCapability | null
  apply: BootMediaApply | null
  live: BootMediaLiveState | null
  liveError?: string
}

/**
 * Outcome of `PUT /servers/{id}/boot-media`. For a disable, `reverted` says whether the BMC was
 * reset (ISO ejected, override cleared) and `revertError` why not; the setting is saved either way.
 */
export interface SetServerBootMediaResult extends ServerBootMedia {
  reverted?: boolean
  revertError?: string
}

/**
 * How a Server arrived (servers-list.md, "Spec and status"): `discovered` (its provisioner enlisted
 * it), `enrolled` (swallow registered it), or `imported` (registered with an OS already installed).
 * Display only: after adoption swallow owns the spec whatever the origin. An open string, because a
 * newer backend may add a value; show an unknown one as-is.
 */
export type ServerOrigin = string

/**
 * The provisioner-realized fields swallow owns for a Server. The tag editor and the placement
 * dialog write it; the Server controller makes the provisioner match it, reporting progress in
 * `ServerStatus.conditions`.
 */
export interface ServerSpec {
  /** The complete set of manual tags the Server must carry; automatic tags are never here. */
  tags: string[]
  /** The Zone and Pool the Server must be in; null for the provisioner's default group. */
  zoneId: string | null
  poolId: string | null
}

/**
 * Everything observed, derived, or judged about a Server. Written only by the backend
 * (reconcile, Workflows, and the Server controller); the dashboard never sends it.
 */
export interface ServerStatus {
  /** The spec generation `conditions` were judged for; below `Server.generation` while converging. */
  observedGeneration: number
  /** The Server controller's judgement; empty until it has judged the Server. */
  conditions: Condition[]
  source: ServerSource

  /** Observed, mutable, and not unique. Two sites may share a hostname. */
  hostname: string | null
  fqdn: string | null
  /** Empty before the provisioner first inspects the hardware and during a reinstall. */
  addresses: string[]
  architecture: string
  cpuCores: number
  /** The provisioner's CPU model string, e.g. "Intel(R) Xeon(R) Platinum 8480+". */
  cpuModel: string
  /** Mebibytes, matching what the provisioner's own UI shows. */
  memoryMiB: number
  storageGB: number
  gpus: ServerGPU[]
  /** Hardware make as the provisioner's inspection reported it, for grouping the fleet. */
  systemVendor: string
  systemProduct: string
  /**
   * The provisioner's observed grouping labels for this machine — the effect of a Zone/Pool
   * placement, not the swallow-owned catalog. swallow's managed Zones and Pools live under
   * Infrastructure and are assigned through Set zone/pool. See docs/decisions/029.
   */
  providerZone: string
  providerResourcePool: string
  /** The VM host a virtual machine belongs to, empty for bare metal. */
  providerPod: string
  /** Every tag the provisioner reports on the machine, automatic and manual, e.g. "gpu". */
  tags: string[]
  /** The subset of `tags` the provisioner computes itself (a MAAS tag with a definition). */
  automaticTags: string[]

  hardware: ServerHardware

  /**
   * Independent projections with different owners. Deployment is swallow's durable
   * workflow result; provisioning, membership, and health remain external observations.
   *
   * They remain separate because an OS can be installed while deployment verification
   * has failed, or a verified Server can later stop reporting health.
   */
  deployment: DeploymentAxis | null
  provisioning: ProvisioningAxis | null
  membership: MembershipAxis | null
  /** Always classified on a read; see {@link HealthAxis}. */
  health: HealthAxis
  /**
   * The Platform whose deployment claims this Server, or null when none does. Optional so a
   * Server value built without it reads as unclaimed; the API always sends it.
   */
  platformClaim?: PlatformClaim | null

  /** Effective Server Default User; absent when unknown (automation then probes fallback users). */
  defaultUser?: ServerDefaultUser

  /**
   * The provisioner stopped reporting it, so ordinary reconciliation retains the
   * projection. This differs from an explicit provider-backed deletion.
   */
  absent: boolean
  lastSeenAt: string | null

  createdAt: string
  updatedAt: string
}

/**
 * A Server as the API returns it: a migrated resource (docs/decisions/071) with its identity, its
 * spec, and its status. The list and the detail carry this shape; the live stream carries it with
 * `status.health` unresolved (`StreamedServer` in the Server event stream port).
 */
export interface Server {
  /** The only identifier to reference a server by. */
  id: string
  origin: ServerOrigin
  /** Counts spec changes; 1 once the first observation was adopted as the spec. */
  generation: number
  spec: ServerSpec
  status: ServerStatus
}

export interface ListServersFilters {
  siteId?: string
  integrationId?: string
  provisioningState?: string
  platformId?: string
  keyword?: string
  includeAbsent?: boolean
  page?: number
  pageSize?: number
}

/** Controls how a provisioner releases a Server and whether it erases disks first. */
export interface ReleaseServerInput {
  erase: boolean
  secureErase: boolean
  quickErase: boolean
  comment?: string
  unbindStaticIPs: boolean
  /**
   * Supersede the unfinished Workflows holding the Server: the backend cancels them and the
   * Release starts once they end (decision 061). Sent only with a durable Release Operation.
   */
  cancelActiveWorkflows?: boolean
}

/** The state a lifecycle action returned. A snapshot, not a completion report. */
export interface ProvisioningActionResult {
  serverId: string
  state: ProvisioningState
  providerState: string
  /**
   * The power state in the snapshot. `''` comes only from Inspect, whose acceptance copies the
   * stored provisioning axis as-is and leaves it empty when no power state was ever observed
   * (contract `ServerInspectionAccepted`). A reader must present `''` like `unknown`.
   */
  powerState: ProvisioningAxis['powerState'] | ''
  osSystem: string
  distroSeries: string
  ephemeral: boolean
  hweKernel: string
  locked: boolean
  commissioningStatus: string
  testingStatus: string
  /** Snapshot time; Inspect sends `''` when the stored axis has none, like `powerState`. */
  observedAt: string
  taskId?: string
}

/**
 * The provisioner actions beyond deploy and release. Each maps to a POST under the
 * server, and each is refused by a provisioner that does not offer it — so a client
 * should present only the ones its capabilities allow.
 */
export type ServerAction =
  | 'power-on'
  | 'power-off'
  | 'inspect'
  | 'test'
  | 'abort'
  | 'override-failed-testing'
  | 'lock'
  | 'unlock'
  | 'mark-broken'
  | 'mark-fixed'
  | 'rescue-mode'
  | 'exit-rescue-mode'
  | 'recover'

/**
 * What a provisioner offers. A client shows exactly the actions that exist rather than
 * buttons that always fail, and the backend refuses any action whose flag is false.
 */
export interface ProvisionerCapabilities {
  ephemeralDeploy: boolean
  power: boolean
  hardwareValidation: boolean
  stateActions: boolean
  machineDetail: boolean
  hardwareInventory: boolean
  machineRemoval: boolean
  releaseOptions: boolean
  networkConfiguration: boolean
  /** The Power Configuration routes are available (decision 054). Absent from older APIs, so read as false. */
  powerConfiguration?: boolean
}

/** A labelled value in a provisioner detail section. */
export interface DetailField {
  label: string
  value: string
}

/** A titled group of provisioner detail fields. */
export interface DetailSection {
  title: string
  fields: DetailField[]
}

/** Titled tabular provisioner detail, e.g. disks or NICs. Columns are provider-defined. */
export interface DetailTable {
  title: string
  columns: string[]
  rows: string[][]
}

/**
 * The live single-machine view proxied from the provisioner, plus the capabilities that
 * decide which actions to show. Read on demand rather than mirrored: it is only ever
 * looked at one machine at a time.
 */
export interface ProvisionerDetail {
  capabilities: ProvisionerCapabilities
  sections: DetailSection[]
  tables: DetailTable[]
}

/** The live power state returned by a query. */
export interface PowerStateResult {
  serverId: string
  powerState: string
}

/**
 * A power driver family (glossary Power Configuration, decision 054): `bmc` is a physical Server's
 * BMC (drivers `ipmi`, `redfish`), whose Boot Media is Redfish; `virsh` is a libvirt virtual
 * machine, whose Boot Media goes through its Hypervisor when the address names a swallow Server
 * (decision 055). Redfish is a function of the BMC, never a family of its own.
 */
export type PowerFamily = 'bmc' | 'virsh'

/**
 * What a Server's power driver lets the provisioner do: `none` (no driver — it cannot power the
 * Server, so it cannot inspect or deploy it), `manual` (a person switches power; the state cannot be
 * read), `automatic` (the provisioner switches and reads power itself). `unknown` is the dashboard's
 * safe reading of a value a newer API might add; it is never sent.
 */
export type PowerControl = 'none' | 'manual' | 'automatic' | 'unknown'

/** One driver a Power Configuration write may choose, with its family. */
export interface PowerDriverOption {
  driver: string
  family: PowerFamily
}

/**
 * A Server's Power Configuration as the API reads it live from the provisioner
 * (`GET /servers/{id}/power-configuration`). The provisioner owns it; swallow stores nothing.
 * The password is write-only, so only `passwordSet` is known. `family` is null when there is no
 * driver or the dashboard does not know its family, in which case the Server has no BMC functions.
 * `editable` is false for a virtual machine powered through a provisioner VM host, with the reason.
 */
export interface ServerPowerConfiguration {
  serverId: string
  /** The provisioner's driver name, '' when none is configured; an unknown driver is kept verbatim. */
  driver: string
  family: PowerFamily | null
  control: PowerControl
  /** The BMC address or libvirt URI, with any URL password, query, and fragment already removed by the API. */
  address: string
  /** A virsh driver's libvirt domain name or UUID. */
  powerId: string
  /** A BMC driver's account. */
  username: string
  passwordSet: boolean
  editable: boolean
  readOnlyReason: string
  drivers: PowerDriverOption[]
  /**
   * Present only on a write's answer: the power the provisioner read through the new
   * configuration before it was kept (a write whose check fails is refused instead).
   */
  powerState?: 'on' | 'off'
}

/**
 * A replacement Power Configuration (`PUT /servers/{id}/power-configuration`). Parameters that do
 * not apply to the driver are omitted. `password` is write-only and three-valued, as in the
 * contract: `undefined` keeps the provisioner's password when the driver is unchanged (and clears it
 * when the driver changes), `''` clears it, any other value replaces it.
 */
export interface SetServerPowerConfigurationInput {
  driver: string
  address: string
  powerId?: string
  username?: string
  password?: string
}

/** One machine event retained by the provisioner and proxied live by swallow. */
export interface ProviderEvent {
  id: string
  level: string
  type: string
  message: string
  actor: string | null
  occurredAt: string
}

/** Provider-event capability and the newest retained events for one Server. */
export interface ProviderEvents {
  supported: boolean
  events: ProviderEvent[]
}

/** Display label for a server. There is no swallow-owned name. */
export function serverDisplayName(server: Server): string {
  return server.status.hostname ?? server.status.fqdn ?? server.id
}

export function serverPrimaryAddress(server: Server): string | null {
  return server.status.addresses.length > 0 ? server.status.addresses[0] : null
}

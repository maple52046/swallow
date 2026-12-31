import type { Condition } from "@/domain/convergence/types";
import type { ProvisioningActionResult } from "@/domain/server/types";

/**
 * swallow-owned writable deployment addressing intent (glossary Network Configuration).
 * `automatic` asks the provisioner to allocate and record an address (provider auto-assign, a
 * stable recorded IP — decision 058); `dhcp` leaves the address, gateway, and DNS to the network's
 * own DHCP server, the right choice on a subnet whose DHCP the provisioner does not serve
 * (decision 058); `static` uses a caller-chosen address. `dhcp` is not an alias of `automatic`.
 */
export type DeploymentNetworkMode = "automatic" | "dhcp" | "static";

/** User-facing labels of the deployment addressing modes; the key is the domain value sent. */
export const DEPLOYMENT_NETWORK_MODE_LABELS: Record<DeploymentNetworkMode, string> = {
  automatic: "Automatic",
  dhcp: "DHCP",
  static: "Static",
};

/**
 * Where an OS deployment runs. `disk` installs to the machine's disk; `ram` runs from memory
 * (the fact the backend still calls "ephemeral"). This is the canonical user-facing
 * vocabulary; the dashboard sends `deployTarget` and labels `ram` as "RAM deploy". A `ram`
 * target maps to `ephemeral=true` at the API boundary.
 */
export type DeployTarget = "disk" | "ram";

/**
 * User-facing labels for deploy targets. The RAM choice stays concise here; its card
 * description still explains that it runs from memory and leaves Server disks unchanged.
 */
export const DEPLOY_TARGET_LABELS: Record<DeployTarget, string> = {
  disk: "Disk deploy",
  ram: "RAM deploy",
};

/** Maps the deploy target onto the legacy ephemeral boolean the read models still expose. */
export function deployTargetIsEphemeral(target: DeployTarget): boolean {
  return target === "ram";
}

/** Names the deploy target a stored ephemeral flag corresponds to, for rendering a selector. */
export function deployTargetForEphemeral(ephemeral: boolean): DeployTarget {
  return ephemeral ? "ram" : "disk";
}

/** Reusable network intent; target NICs and static addresses are deliberately excluded. */
export interface DeploymentNetworkSettings {
  mode: DeploymentNetworkMode;
  subnetId?: string;
  defaultGateway: boolean;
}

/**
 * A Deployment Template's optional hardware floor (provisioning.md "Deployment Templates", decision
 * 083): what a Server must have to join a Platform node group installed from the template. A `null`
 * dimension sets no floor; `gpuModel` matches within the GPU Inventory's compute GPU model name and
 * `gpuCount` counts compute GPUs. Only Platform node groups read it, when a spec write adds a member;
 * missing inventory counts as not met.
 */
export interface MinimumHardware {
  cpuCores: number | null;
  memoryMiB: number | null;
  storageGB: number | null;
  gpuModel: string | null;
  gpuCount: number | null;
}

/** A Platform node group that installs its new members from a template (`group` is `machine preparation` for a Platform's own default). */
export interface DeploymentTemplateUse {
  platformId: string;
  platformName: string;
  group: string;
}

/**
 * Reusable deployment intent of one Integration, owned by one Pool. Cloud-init is never readable.
 * The API returns only the templates the caller may read, so a template in the list is always one
 * the caller may deploy with; whether it may change it follows from `poolId` and the caller's role.
 */
export interface DeploymentTemplate {
  id: string;
  siteId: string;
  integrationId: string;
  /** The owning Pool: its members read and use it, its owners change it. Null on a template from before Pools owned templates, which only admins see. */
  poolId: string | null;
  /** The creator's username ("" when unknown); a record only, it never decides access. */
  createdBy: string;
  name: string;
  description: string;
  imageId: string;
  ephemeral: boolean;
  network: DeploymentNetworkSettings;
  hasUserData: boolean;
  /** The hardware floor; null sets none. */
  minimumHardware: MinimumHardware | null;
  /** The Platform node groups installing from it; a template with any cannot be deleted. */
  usedBy: DeploymentTemplateUse[];
  createdAt: string;
  updatedAt: string;
}

/**
 * The Pool a Platform over `members` belongs to: the one every member is in, or `null` when they are
 * in different Pools or any is in none (identity-and-access.md §4). An empty member list is in none.
 */
export function platformPoolOf(members: ReadonlyArray<{ spec: { poolId: string | null } }>): string | null {
  const pools = new Set(members.map((server) => server.spec.poolId));
  const [pool] = [...pools];
  return pools.size === 1 && pool ? pool : null;
}

/**
 * The templates a Platform in `poolId` may name (platforms.md, Node groups and partitions): those its
 * Pool owns, or every template the caller reads when the Platform is in no Pool. `keep` holds ids the
 * Platform already names, which stay offered because the API keeps a reference it already has.
 */
export function templatesForPlatformPool(
  templates: DeploymentTemplate[],
  poolId: string | null,
  keep: ReadonlyArray<string | undefined> = [],
): DeploymentTemplate[] {
  if (!poolId) return templates;
  return templates.filter((template) => template.poolId === poolId || keep.includes(template.id));
}

/** Create input is the only template mutation that may carry initial write-only user data. */
export interface CreateDeploymentTemplateInput {
  integrationId: string;
  /** The owning Pool; a non-admin must own it. */
  poolId: string;
  name: string;
  description?: string;
  imageId: string;
  /** The deploy mode; maps onto the stored ephemeral flag at the API. */
  deployTarget?: DeployTarget;
  network?: DeploymentNetworkSettings;
  userData?: string;
  minimumHardware?: MinimumHardware | null;
}

/** Templates never move integration and cloud-init has dedicated write-only methods. */
export interface UpdateDeploymentTemplateInput {
  /** Moves the template to another Pool; the API accepts it from an admin only. */
  poolId?: string;
  name?: string;
  description?: string;
  imageId?: string;
  deployTarget?: DeployTarget;
  network?: DeploymentNetworkSettings;
  /** Replaces the floor; a floor whose dimensions are all null clears it. Omitted keeps it. */
  minimumHardware?: MinimumHardware;
}

/** Cloud-init handling for one deployment request. */
export type DeploymentUserDataMode = "inherit" | "replace" | "omit";

/** Target-specific data that cannot be stored in a reusable template. */
export interface DeploymentNetworkAssignment {
  serverId: string;
  interfaceId: string;
  subnetId?: string;
  ipAddress?: string;
}

/** One batch deployment intent for a single provisioner Integration. */
export interface DeployServersInput {
  serverIds: string[];
  templateId?: string;
  settings?: {
    imageId?: string;
    /** The deploy mode; maps onto `ephemeral` at the API boundary. */
    deployTarget?: DeployTarget;
  };
  userData?: {
    mode: DeploymentUserDataMode;
    value?: string;
  };
  network?: DeploymentNetworkSettings & {
    assignments: DeploymentNetworkAssignment[];
  };
}

/** A post-preflight provider refusal; accepted peers are not rolled back. */
export interface DeploymentFailure {
  serverId: string;
  stage: "network_configuration" | "deployment";
  code: string;
  message: string;
}

/** One local-state or provider-owned prerequisite that currently blocks a target. */
export interface DeploymentTargetIssue {
  serverId: string;
  code: string;
  message: string;
}

/** Side-effect-free target readiness report. */
export interface DeploymentTargetPreflightResult {
  valid: boolean;
  integrationId: string;
  issues: DeploymentTargetIssue[];
}

/** A dispatch summary, not a durable job. */
export interface DeployServersResult {
  requested: number;
  accepted: ProvisioningActionResult[];
  failed: DeploymentFailure[];
}

/** Reference returned after a durable provisioning workflow is accepted. */
export interface ProvisioningOperationReference {
  operationId: string;
}

/**
 * User intent to prove one custom OS Image works for one deploy target by deploying it on a
 * chosen ready Server. On success the image is marked verified for the target and the Server is
 * auto-released back to ready. Only custom (uploaded) images need verification.
 */
export interface CreateImageVerificationInput {
  integrationId: string;
  imageId: string;
  architecture: string;
  deployTarget: DeployTarget;
  serverId: string;
  /**
   * Leave the Server deployed after verification instead of returning it to the ready pool.
   * Optional; defaults to false (the verification borrows the Server and gives it back).
   */
  keepServer?: boolean;
}

/** A bounded batch release intent executed by one durable Operation. */
export interface ReleaseServersOperationInput {
  serverIds: string[];
  erase?: boolean;
  secureErase?: boolean;
  quickErase?: boolean;
  comment?: string;
  unbindStaticIPs?: boolean;
  /**
   * Asks the backend to cancel the unfinished Workflows holding the targets and accept the
   * Operation at once (provisioning.md, decision 061). The Operation then waits for those
   * Workflows to end before it acts, so the caller never polls for them.
   */
  cancelActiveWorkflows?: boolean;
}

/**
 * A bounded batch "Return to Ready" intent executed by one durable Operation. Recover
 * converges a failed, broken, or rescue Server back to `ready`; unlike Release it chooses
 * the provider primitive by state, so it carries no disk-erase controls.
 */
export interface RecoverServersOperationInput {
  serverIds: string[];
  comment?: string;
  unbindStaticIPs?: boolean;
  /** Same meaning as on {@link ReleaseServersOperationInput}. */
  cancelActiveWorkflows?: boolean;
}

/** Session-safe result shape. It intentionally has nowhere to store cloud-init. */
export interface StoredDeploymentResult extends DeployServersResult {
  serverIds: string[];
  integrationId: string;
  savedAt: string;
}

/** Provider-neutral observed configuration of one subnet link. */
export type NetworkConfigurationState =
  | "dhcp"
  | "static"
  | "link_only"
  | "unconfigured"
  | "provider_managed"
  | "unknown";

export type PhysicalLinkState = "up" | "down" | "unknown";
/**
 * Manual per-NIC configuration modes. Independent from the deployment intent: manual NIC
 * setup still exposes raw `dhcp` alongside `static` and `link_only`, and does not offer
 * automatic/provider-managed assignment.
 */
export type ManualNetworkMode = "dhcp" | "static" | "link_only";

/**
 * A provisioner subnet a NIC can use, read live from network inspection. `provisionerDhcp` is
 * whether the provisioner itself serves DHCP there; when false any DHCP on it is the site's, so
 * Automatic addressing may conflict with the site DHCP pool and the deployment forms warn about
 * it (`siteDhcpConflictSubnets`). The backend never suggests `dhcp` because of it.
 */
export interface NetworkSubnet {
  id: string;
  name: string;
  cidr: string;
  gatewayAddress: string;
  managed: boolean;
  provisionerDhcp: boolean;
}

export interface NetworkLink {
  id: string;
  configurationState: NetworkConfigurationState;
  rawProviderMode: string;
  subnetId: string;
  subnetName: string;
  cidr: string;
  ipAddress: string;
  defaultGateway: boolean;
}

export interface NetworkInterface {
  id: string;
  name: string;
  macAddress: string;
  boot: boolean;
  physicalState: PhysicalLinkState;
  configurationState: NetworkConfigurationState;
  rawProviderMode: string;
  links: NetworkLink[];
  availableSubnets: NetworkSubnet[];
}

/** swallow-owned deploy defaults derived from the selected NIC's live state. */
export interface DeploymentNetworkSuggestion {
  mode: DeploymentNetworkMode;
  interfaceId: string;
  subnetId: string;
  ipAddress: string;
  defaultGateway: boolean;
}

export interface NetworkTarget {
  serverId: string;
  editable: boolean;
  disabledReason: string;
  suggestion: DeploymentNetworkSuggestion;
  network: {
    interfaces: NetworkInterface[];
  };
}

export interface NetworkInspectionResult {
  targets: NetworkTarget[];
  issues: DeploymentTargetIssue[];
}

/** Explicit manual NIC mutation. AUTO and keep-current are intentionally absent. */
export interface NetworkLinkInput {
  mode: ManualNetworkMode;
  subnetId: string;
  ipAddress?: string;
  defaultGateway: boolean;
}

/**
 * One tag known for a Site, as offered by the tag editor and the tag manager (server-tags.md).
 *
 * `editable` is false for an automatic tag, which the provisioner computes or maintains itself
 * (for example one that may back `amd-gpu`): it is real and meaningful but swallow never assigns
 * it, so the editor never offers to add it. `removable` says whether swallow can still take it off
 * a Server; an automatic tag computed from a rule cannot be, and only deleting the whole tag takes
 * it away. `serverCount` is how many of the Site's Servers carry the tag: in their spec for a
 * manual tag, as observed for an automatic one. See swallow's `Tag` glossary term and decision 071.
 */
export interface ServerTagOption {
  name: string;
  editable: boolean;
  removable: boolean;
  serverCount: number;
}

/**
 * A tri-state tag edit applied to one or more Servers, like email labels. `add` is the set of tags
 * to apply to every listed Server and `remove` the set to unapply from every listed Server; any tag
 * not named is left untouched on each Server. The editor computes this diff from each tag's
 * all/some/none state across the selection, so only changed tags are sent.
 */
export interface EditServerTagsInput {
  serverIds: string[];
  add: string[];
  remove: string[];
}

/**
 * One Server's spec after a tag edit, deletion, or rename (`ServerTagSet`, server-tags.md), so
 * callers can update rows without a re-read. For manual tags only the spec is written: the
 * provisioner converges afterwards, and the Server's `realized` condition reports when it has for
 * this `generation`.
 */
export interface ServerTagsResult {
  serverId: string;
  /** The Server's spec generation after the change (unchanged when its manual tags did not change). */
  generation: number;
  /** The complete manual-tag spec after the change; `[]` when none. */
  tags: string[];
}

/** Durable release follow-up shown in Server Activity. */
export interface ProvisioningTask {
  id: string;
  kind: "release_network_cleanup";
  serverId: string;
  status: "pending" | "running" | "succeeded" | "failed";
  phase:
    | "waiting_for_release"
    | "waiting_for_ready"
    | "cleaning_network"
    | "complete";
  attempt: number;
  error?: string;
  requestId?: string;
  retryable: boolean;
  createdAt: string;
  updatedAt: string;
}

/**
 * A Boot ISO (glossary Boot ISO, decision 047): a network boot ISO swallow built for one
 * provisioner Integration. It takes an address from the site's own DHCP and hands off to that
 * provisioner's MAAS rack, so a Server whose network DHCP is not the provisioner's still reaches
 * it. Only a Server of the same Integration may mount it as its Boot Media; the API enforces that.
 *
 * - BIOS firmware runs iPXE with `script`, which chains `chainUrl` (the rack's `ipxe.cfg`). UEFI
 *   firmware runs the ISO's own GRUB with `grubConfig`: it takes a DHCP lease and loads
 *   `uefiChainUrl` (the rack's `grub/grub.cfg-<mac>`, `<mac>` being the leasing interface), MAAS's
 *   own UEFI path, which is what makes MAAS give a UEFI Machine its EFI system partition. An empty
 *   `uefiChainUrl` marks an ISO built before decision 047 that sends UEFI firmware through iPXE and
 *   needs a rebuild (see `bootISONeedsRebuild`).
 * - `script` and `grubConfig` are what swallow rendered from its fixed templates; display-only.
 * - `url` is where BMCs mount the ISO without credentials (and where a user can download it);
 *   it is empty when the installation has no Boot Media base URL. A rebuild keeps it.
 * - `inUseBy` counts Servers whose enabled Boot Media uses it; while non-zero it cannot be deleted.
 */
export interface BootISO {
  id: string;
  name: string;
  siteId: string;
  integrationId: string;
  /** The MAAS rack as the user gave it: an IPv4 address or hostname, optionally `:port`. */
  rackAddress: string;
  chainUrl: string;
  uefiChainUrl: string;
  script: string;
  /** The UEFI path's GRUB configuration; empty for an ISO that predates it. */
  grubConfig: string;
  ipxeVersion: string;
  sizeBytes: number;
  sha256: string;
  url: string;
  inUseBy: number;
  createdAt: string;
  createdBy?: string;
  /** When and by whom the ISO was last rebuilt in place; absent when it never was. */
  rebuiltAt?: string;
  rebuiltBy?: string;
}

/**
 * Whether a Boot ISO predates the UEFI hand-off (decision 047): UEFI Servers booting it reach MAAS
 * through `ipxe.cfg`, MAAS treats them as BIOS, and their disk deployment fails installing GRUB.
 * Rebuilding fixes it in place. A missing field (an API older than this console) reads as needing
 * a rebuild, the safe answer.
 */
export function bootISONeedsRebuild(iso: Pick<BootISO, "uefiChainUrl">): boolean {
  return !iso.uefiChainUrl;
}

/**
 * One request to mount a Boot ISO on the BMC of a machine that is not a Server yet and boot it
 * (contract boot-isos.md, Mounts). `username` and `password` are the BMC's own account: the API keeps
 * them in memory for this mount only, and the console must not store them either.
 */
export interface MountBootISOInput {
  /** A host, `host:port`, or `https://host[:port]`; the API validates it. */
  bmcAddress: string;
  username: string;
  password: string;
  /** Agrees to restart a machine that is not off; otherwise such a mount fails with `host_running`. */
  restartRunning: boolean;
}

/**
 * Why a mount failed (contract `error.code`). `host_running` and `server_exists` are decided before
 * anything changes on the BMC; `interrupted` means the API service stopped, and mounting again is safe.
 */
export type BootISOMountErrorCode =
  | "bmc_unreachable"
  | "boot_media_unsupported"
  | "boot_media_rejected"
  | "host_running"
  | "server_exists"
  | "interrupted"
  | "internal_error";

/**
 * A step of a mount, in the order they run (contract `phase`). A finished mount keeps the last one it
 * reached.
 */
export type BootISOMountPhase =
  | "probing"
  | "mounting"
  | "settling"
  | "directing"
  | "verifying"
  | "restarting";

/**
 * One mount of a Boot ISO on a BMC, kept by the API for 24 hours. `succeeded` means the ISO is mounted
 * and the BMC accepted the power-on, not that the machine has enrolled; `serverId` says that, once
 * swallow recognizes the Server the machine became and enables its Boot Media with this ISO.
 */
export interface BootISOMount {
  id: string;
  isoId: string;
  /** The BMC as the API normalized it, `host` or `host:port`. */
  bmcAddress: string;
  status: "running" | "succeeded" | "failed";
  phase: BootISOMountPhase;
  phaseStartedAt: string;
  /** Set only while `settling`, the one step with a known end. */
  phaseEndsAt: string | null;
  error: { code: BootISOMountErrorCode; message: string } | null;
  startedAt: string;
  /** When the BMC confirmed the ISO; from then on the machine boots it, even if the mount failed later. */
  appliedAt: string | null;
  finishedAt: string | null;
  requestedBy?: string;
  serverId: string | null;
}

/**
 * Whether this installation can build Boot ISOs. `reason` (present when `available` is false) is
 * the API's user-facing explanation — a missing Boot Media base URL, an unwritable directory,
 * or iPXE assets or packaging tools missing from the image — shown verbatim.
 */
export interface BootISOBuilderStatus {
  available: boolean;
  reason?: string;
}

/** The Boot ISO list: the builder's availability, and the Boot ISOs ordered by name. */
export interface BootISOCatalog {
  builder: BootISOBuilderStatus;
  items: BootISO[];
}

/**
 * A build request. The user chooses the provisioner and names the MAAS rack; the script is
 * always swallow's template, so there is no script input.
 */
export interface CreateBootISOInput {
  name: string;
  integrationId: string;
  rackAddress: string;
}

/**
 * What a host that keeps its operating system needs to enroll itself into one provisioner
 * (Server Enrollment, contract server-enrollment.md). `command` is one line the user runs on
 * the host: it downloads the enrollment script from swallow and runs it as root, which downloads
 * the swallow CLI and enrolls the host. The host then appears as a `deployed` Server after the
 * next inventory sync.
 *
 * `token` is the provisioner's own credential (for MAAS its API key), which the provider's
 * registration requires. It is a secret: keep it only in component memory, never in storage,
 * logs, or URLs. `command` embeds it.
 */
export interface HostEnrollmentBundle {
  integrationId: string;
  providerKind: string;
  endpoint: string;
  token: string;
  command: string;
}

/**
 * A request to enroll libvirt virtual machines of a Hypervisor into a provisioner by domain name
 * (contract server-enrollment.md "Virtual machines (libvirt)", decision 055). The Hypervisor is a
 * deployed swallow Server. `bootIsoId` names a Boot ISO of the same provisioner for a network its
 * DHCP does not serve; `account` overrides the Hypervisor's Server Default User; `powerOffRunning`
 * lets swallow hard-stop a running domain instead of asking for attention.
 */
export interface VirtualMachineEnrollmentInput {
  integrationId: string;
  hypervisorServerId: string;
  domains: string[];
  bootIsoId?: string;
  account?: string;
  powerOffRunning?: boolean;
}

/** The enroll-virtual-machines Workflow an enrollment request started (`202 { workflowId }`). */
export interface VirtualMachineEnrollmentAccepted {
  workflowId: string;
}

/**
 * The closed mode set of a Provisioner HTTP Proxy (glossary Provisioner HTTP Proxy, contract
 * provisioner-http-proxy.md): which proxy a provisioner hands to the machines it deploys. The
 * lowercase value is the domain term sent to and read from the API; UI labels ("Don't use a
 * proxy", "MAAS built-in", …) belong to the presentation.
 *
 * - `none`: machines reach package repositories directly.
 * - `builtin`: machines use the provisioner's own proxy, which goes out directly.
 * - `external`: machines, and the provisioner, use `httpProxy` directly.
 * - `peer`: machines use the provisioner's own proxy, which forwards to `httpProxy`.
 */
export type ProvisionerHttpProxyMode = "none" | "builtin" | "external" | "peer";

/** Every Provisioner HTTP Proxy mode, in the order the user chooses between them. */
export const PROVISIONER_HTTP_PROXY_MODES: readonly ProvisionerHttpProxyMode[] = ["none", "builtin", "external", "peer"];

/**
 * One HTTP Proxy configuration. `httpProxy` is `""` unless the mode routes through it, so a value
 * read can be written back unchanged.
 */
export interface ProvisionerHttpProxyConfig {
  mode: ProvisionerHttpProxyMode;
  httpProxy: string;
}

/**
 * One provisioner Integration's Provisioner HTTP Proxy as swallow-owned desired state (decisions
 * 056 and 071), not part of the Integration's `settings`. `spec` is what swallow wants; the backend
 * controller writes it to the provisioner and reports in `status` whether it holds it
 * (`conditions`) and what it held when last read (`observed`, null before the first read).
 */
export interface ProvisionerHttpProxy {
  integrationId: string;
  generation: number;
  spec: ProvisionerHttpProxyConfig;
  status: {
    observedGeneration: number;
    conditions: Condition[];
    observed: ProvisionerHttpProxyConfig | null;
    observedAt: string | null;
  };
}

/**
 * A replacement Provisioner HTTP Proxy. The write replaces mode and URL together; `httpProxy` must
 * be `""` for `none` and `builtin`, and an `http(s)://host[:port]` URL otherwise.
 */
export interface SetProvisionerHttpProxyInput {
  mode: ProvisionerHttpProxyMode;
  httpProxy: string;
}

/** Whether `mode` routes deployed machines through a user-given proxy URL. */
export function httpProxyModeNeedsUrl(mode: ProvisionerHttpProxyMode): boolean {
  return mode === "external" || mode === "peer";
}

/** The most DNS servers one subnet's Subnet DNS may list (contract provisioner-subnet-dns.md). */
export const MAX_SUBNET_DNS_SERVERS = 8;

/**
 * One subnet of a provisioner Integration with its Subnet DNS (glossary Subnet DNS, decisions 058
 * and 071). The subnet's own facts are read live from the provisioner, which owns them. Its DNS
 * servers are swallow-owned desired state: `spec.dnsServers` is what swallow wants and
 * `status.dnsServers` what the provisioner holds now, both in order and empty when there are none,
 * in which case `automatic` and `static` deployments on it use the provisioner's own DNS. `dhcp`
 * deployments take DNS from the DHCP server instead. `status.conditions` say whether the
 * provisioner holds the spec.
 *
 * `attached` marks a real network by the provisioner's own markers (a controller interface, its
 * DHCP, a machine's boot interface, or a NIC with hardware identity is on it). The rest are
 * host-internal networks — container, Kubernetes, or VM bridges an enrolled host reported — that
 * deployments never use; the Dashboard lists them apart rather than hiding them.
 */
export interface ProvisionerSubnet {
  id: string;
  name: string;
  cidr: string;
  gatewayAddress: string;
  managed: boolean;
  provisionerDhcp: boolean;
  attached: boolean;
  generation: number;
  spec: { dnsServers: string[] };
  status: { observedGeneration: number; conditions: Condition[]; dnsServers: string[] };
}

/** The port the MAAS rack serves `ipxe.cfg` on when `rackAddress` names none (contract boot-isos.md). */
export const DEFAULT_MAAS_RACK_PORT = 5248;

/**
 * The URL a Boot ISO built for `rackAddress` chains to, for previewing a build before it is sent.
 * It mirrors the API's derivation (`http://<host>:<port or 5248>/ipxe.cfg`) without validating:
 * the API is the authority and rejects an invalid address. Returns an empty string for a blank
 * address.
 */
export function bootISOChainURL(rackAddress: string): string {
  const address = rackAddress.trim();
  if (!address) return "";
  const hasPort = /:\d+$/.test(address);
  return `http://${hasPort ? address : `${address}:${DEFAULT_MAAS_RACK_PORT}`}/ipxe.cfg`;
}

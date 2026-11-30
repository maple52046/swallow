# Servers List

## Status

Active

## Owner Component

`api-server`

## Consumer Components

- `dashboard`
- `cli` (the `swallow` command-line client)

## Purpose

Lists the complete, secret-free Servers with optional filtering and pagination. Each Server
carries its spec (the provisioner-realized fields swallow owns) and its status: the independently
observed provisioning, platform-membership, and health axes, and the conditions that say whether
the provisioner matches the spec.

## Related Glossary Terms

- `Server`
- `Server Status`
- `Server Origin`
- `Condition`
- `Hold`
- `OS Provisioning State`
- `GPU Inventory`

## Endpoint / RPC

```text
GET /api/v1/servers
```

The route is also served with a trailing slash (`/api/v1/servers/`).

The wire shape — every field, its type, and whether it is required or nullable — is the
`listServers` operation and the `Server` schema of the OpenAPI contract
([`../openapi/areas/servers.yaml`](../openapi/areas/servers.yaml)). This document describes
what the fields mean.

## Authentication

Bearer token required. See [`conventions.md`](conventions.md).

## Authorization

Pool read ([conventions](conventions.md#authorization)), filtered: a User that is not an admin sees
only the Servers placed in Pools it belongs to, and `total` counts only those.

## Request

### Headers

| Name | Required | Description |
| --- | -------: | --- |
| `Authorization` | Yes | Bearer token. |

### Query Parameters

| Name | Type | Required | Description |
| --- | --- | -------: | --- |
| `page` | integer | No | Page number; default `1`. See [`conventions.md`](conventions.md). |
| `pageSize` | integer | No | Items per page; default `20`, max `100`. |
| `siteId` | string | No | Return Servers observed through integrations at this Site. |
| `integrationId` | string | No | Return Servers observed through this integration. |
| `provisioningState` | string | No | Filter on the provisioning axis state; one of the values listed under [Provisioning state](#provisioning-state). |
| `platformId` | string | No | Return Servers whose membership axis names this Platform. |
| `keyword` | string | No | Case-insensitive match on hostname, FQDN, address, serial number, or system UUID. |
| `includeAbsent` | boolean | No | Include projections absent from the latest provider inventory; default `false`. Only the literal `true` enables it. |

Filters are conjunctive. `keyword` is a search convenience, not a structured
query language. `includeAbsent=true` changes visibility only.

Query values are not validated: an unknown filter value (for example an undocumented
`provisioningState`) matches nothing and returns `200` with no items, and a `page` or
`pageSize` that is not a positive integer, or a `pageSize` above `100`, falls back to its
default (`1` and `20`) instead of being refused.

## Response

### Success Response

`200 OK`, using the shared pagination envelope:

```json
{
  "items": [
    {
      "id": "server-id",
      "origin": "discovered",
      "generation": 2,
      "spec": {"tags": ["rack-a"], "zoneId": "zone-id", "poolId": null},
      "status": {
        "observedGeneration": 2,
        "conditions": [
          {"type": "realized", "status": "true", "reason": "converged", "message": "", "lastTransitionTime": "2026-05-02T15:00:00Z", "observedGeneration": 2},
          {"type": "drifted", "status": "false", "reason": "in_sync", "message": "", "lastTransitionTime": "2026-05-02T15:00:00Z", "observedGeneration": 2},
          {"type": "requires_attention", "status": "false", "reason": "none", "message": "", "lastTransitionTime": "2026-05-02T15:00:00Z", "observedGeneration": 2},
          {"type": "held", "status": "false", "reason": "not_held", "message": "", "lastTransitionTime": "2026-05-02T15:00:00Z", "observedGeneration": 2}
        ],
        "source": {
          "siteId": "site-id",
          "integrationId": "integration-id",
          "providerMachineId": "machine-42"
        },
        "hostname": "gpu-42",
        "fqdn": "gpu-42.maas",
        "addresses": ["192.0.2.42"],
        "architecture": "amd64/generic",
        "cpuCores": 192,
        "cpuModel": "AMD EPYC 9654",
        "memoryMiB": 1572864,
        "storageGB": 7680,
        "gpus": [{"vendor": "AMD", "model": "MI300X", "count": 8, "kind": "compute"}],
        "systemVendor": "Supermicro",
        "systemProduct": "AS-8125GS-TNMR2",
        "providerZone": "default",
        "providerResourcePool": "default",
        "providerPod": "",
        "tags": ["amd-gpu", "rack-a"],
        "automaticTags": ["amd-gpu"],
        "hardware": {"systemUuid": "uuid", "serialNumber": "serial", "macAddresses": []},
        "deployment": null,
        "provisioning": {
          "state": "deployed",
          "stateSince": "2026-05-02T14:12:09Z",
          "providerState": "Deployed",
          "powerState": "on",
          "powerControl": "automatic",
          "osSystem": "ubuntu",
          "distroSeries": "jammy",
          "deployedImageName": "Ubuntu 22.04 LTS",
          "deployedImageDefaultUser": "ubuntu",
          "ephemeral": false,
          "hweKernel": "",
          "locked": false,
          "commissioningStatus": "Passed",
          "testingStatus": "Passed",
          "integrationId": "integration-id",
          "observedAt": "2026-05-02T15:00:00Z"
        },
        "membership": {
          "platformId": "platform-id",
          "nodeName": "gpu-42",
          "role": "worker",
          "state": "ready",
          "conditions": [
            {"type": "KernelDeadlock", "status": "false", "reason": "KernelHasNoDeadlock", "message": "kernel has no deadlock", "lastTransitionTime": "2026-05-02T14:30:00Z"}
          ],
          "observedAt": "2026-05-02T15:00:00Z"
        },
        "health": {"state": "up", "observedAt": "2026-05-02T15:00:00Z"},
        "platformClaim": {"platformId": "platform-id", "claimedAt": "2026-05-02T13:40:00Z"},
        "defaultUser": {"user": "ubuntu", "source": "os_image"},
        "absent": false,
        "lastSeenAt": "2026-05-02T15:00:00Z",
        "createdAt": "2026-05-02T15:00:00Z",
        "updatedAt": "2026-05-02T15:00:00Z"
      }
    }
  ],
  "total": 1,
  "page": 1,
  "pageSize": 20
}
```

This is the same complete Server representation returned by the detail endpoint.
Optional observations use `null`; an unavailable axis is not assigned a default
state. `health` is the exception: it is always present, because swallow classifies it by its
own monitoring policy (see [Health](#health)). No BMC, SSH, integration, or automation
credential is returned.

### Spec and status

A Server is a migrated resource ([decision 071](../../../../../docs/decisions/071-provisioner-realized-desired-state.md) (provisioner realized desired state)):
the provisioner-realized fields swallow owns are in `spec`, and everything observed, derived, or
judged is in `status`. The table below lists the top-level, `spec`, and condition fields; every field described
in the later sections (GPU inventory onward) is relative to `status`.

| Field | Meaning |
| --- | --- |
| `origin` | How the Server arrived: `discovered` (its provisioner enlisted it, for example PXE enlistment in MAAS), `enrolled` (swallow registered it, [server-enrollment.md](server-enrollment.md)), or `imported` (registered with an OS already installed). Display only; after adoption swallow owns the spec whatever the origin. A client must accept an unknown value; showing it as it is is safe, because no value changes what a client may do. |
| `generation` | Counts spec changes. A Server's first observation is adopted as its spec (generation `1`) without changing the provisioner. |
| `spec.tags` | The complete set of manual tags the Server must carry ([server-tags.md](server-tags.md)). |
| `spec.zoneId`, `spec.poolId` | The Zone and Pool the Server is placed in ([infrastructure.md](infrastructure.md#server-placement)); `zoneId` is `null` for the provisioner's default zone, `poolId` `null` for no Pool. Only the Zone is realized in the provisioner. |
| `status.observedGeneration` | The generation the conditions were judged for. Lower than `generation` while a spec change is converging. |
| `status.conditions` | The Server controller's judgement, one entry per type. Empty until the controller has judged the Server. |

The condition types and reasons a client may branch on:

| Type | `true` means | Reasons |
| --- | --- | --- |
| `realized` | The provisioner matches the spec. | `converged`; when `false`: `converging` (a spec change or drift correction is pending), `capability_missing` (the provisioner cannot set a field; the spec is kept), `provider_unreachable` (retrying), `provider_missing` (the provisioner no longer reports the machine), `failed` (the provisioner rejected the change). |
| `drifted` | The provisioner departed from a realized spec, for example a tag or the zone changed in the MAAS UI. swallow corrects it at its next periodic resync (default every 10 minutes), not at once. | `drift_detected`; when `false`: `in_sync`. |
| `requires_attention` | Convergence stopped and only a spec change retries it. | `provider_rejected`; when `false`: `none`. |
| `held` | swallow is deliberately not changing the machine. A spec change waits. | `server_locked`, `rescue_mode`, `workflow_lease` (a running Workflow holds the Server); when `false`: `not_held`. |

`message` is display text; never branch on it. A condition's `lastTransitionTime` changes only when
its `status` changes.

`deployment` is swallow's own outcome of its latest durable OS deployment on the Server
(`deploying | verifying | succeeded | failed | requires_attention | canceled`, with the
Workflow and Task that ran it, a failed Task's `code`, and a progress `stage`), `null` when
none is recorded; see [server-detail-actions.md](server-detail-actions.md). `tags` is every tag the
provisioner reports on the machine, and `automaticTags` the subset it computes itself (a MAAS tag
with a definition), which is never part of the spec ([server-tags.md](server-tags.md)). `providerZone` and
`providerResourcePool` are the zone and resource pool names the provisioner reports for the machine
(`providerZone` is the observation of `spec.zoneId`; the resource pool is only observed and is not a
Pool), and `providerPod` the provisioner VM host of a virtual machine (empty for bare metal); all are
display only. `membership.nodeName`
is the platform's own name for the machine.

`membership.conditions` lists the conditions the platform reports on the node besides its
readiness, as it reported them at the last membership sync, sorted by `type`. Each has the
platform's `type`; a `status` of `true`, `false`, or `unknown`; the platform's `reason` and
`message`, which are display text; and `lastTransitionTime`, when `status` last changed (`null`
when the platform did not say). For a Kubernetes Platform they are the
[Node Problem Detector](platforms.md#node-problem-detector)'s conditions and no others: the node
conditions whose entry in the node's managed fields names the field manager `node-problem-detector`,
which every detector release swallow installs runs as (its default, AMD GPU, and custom monitors).
`false` means the node does not have the problem the type names. Conditions other writers set are
not listed: the kubelet's own (`Ready`, which `state` already reflects, and `MemoryPressure`,
`DiskPressure`, `PIDPressure`, and `NetworkUnavailable`), those k0s sets such as
`ContainerdHasNoDeprecations`, and a condition a person or another controller last wrote, even with
a detector type, until the detector writes it again. A node without the detector lists none. A Slurm
Platform reports none. The list is always present, empty when there are none, and it changes neither
`state` nor [`health`](#health).

### GPU inventory

`gpus` is the complete provisioner-observed GPU Inventory, including workload accelerators and
local-console or BMC graphics controllers. Identical devices are grouped; every item contains:

| Field | Meaning |
| --- | --- |
| `vendor` | Provider-reported vendor; may be empty when the provider cannot name it. |
| `model` | Provider-reported model; may be empty when the provider cannot name it. |
| `count` | Positive number of physical devices in this vendor/model/kind group. |
| `kind` | `compute` for workload accelerator capacity, or `display` for a management/local-console graphics controller. |

MAAS exposes both kinds through its generic GPU device type. swallow classifies known server
display controllers (including ASPEED, Cirrus Logic GD 5446, Matrox G200, and XGI BMC graphics)
and virtual-machine console adapters (virtio-gpu, QXL, Bochs/QEMU standard VGA, VMware SVGA II,
and Hyper-V video) as `display`. All other provider-reported GPU devices remain `compute` when
the provider supplies no stronger class. MAAS gives a processing accelerator its GPU type only
when a driver claimed it during commissioning, so swallow also counts known compute accelerators
that MAAS left untyped (AMD Instinct MI300 and MI350 series, physical and SR-IOV virtual
functions) as `compute`.
Clients must use `kind` rather than vendor-name heuristics when calculating accelerator capacity.

### Provisioning state

`provisioning.state` is the swallow-defined OS Provisioning State, never a provider's own
word. The provider adapter maps its lifecycle onto these values and puts its own label in the
display-only `providerState` (for example `inspecting` with `providerState` `Commissioning`
from MAAS). Clients branch on `state` only.

| Value | Meaning |
| --- | --- |
| `new` | Discovered, hardware not inspected yet; not deployable. |
| `inspecting` | The provider is inventorying the hardware (MAAS Commissioning). |
| `ready` | In the provider's available pool; can accept an OS Deployment. |
| `allocated` | Reserved but not deployed. |
| `deploying` | An operating system is being installed. |
| `deployed` | An operating system is installed and running. |
| `releasing` | Being returned to the available pool, including disk erasure. |
| `testing` | The provider is running hardware tests. |
| `rescue` | In the provider's diagnostic environment. |
| `broken` | The provider marked the machine unusable. |
| `failed` | The last lifecycle action failed. |
| `retired` | Withdrawn from service. |
| `unknown` | The provider reported a state swallow does not recognise. |

`inspecting`, `deploying`, `releasing`, and `testing` are in progress and change without
user action.

`stateSince` is when swallow first observed the current `state`: it stays the same while the
state is unchanged and moves to the observation time when the state changes. It is swallow's
own record, not the provider's transition time, so its precision is the observation cadence
(the inventory reconcile interval, or a targeted refresh of the Server). Clients use it to show
how long a Server has been in its state, for example the running time of `releasing`. It is
omitted when unknown, which includes a projection stored before the field existed until its
state is observed again.

### Health

`health` is swallow's monitoring answer for the Server. It is worked out each time the Server is
read, never stored, and it is always present: `{"state": ..., "observedAt": ...}`.

| `state` | Meaning |
| --- | --- |
| `up` | The Site Prometheus's latest scrape of the Server's Node Exporter succeeded. |
| `down` | The Site Prometheus's latest scrape of the Server's Node Exporter failed. |
| `unknown` | swallow monitors the Server but has no answer for it. A warning: something swallow expects is missing. |
| `not_applicable` | swallow does not monitor the Server. Neutral: it says nothing about the machine. |

`observedAt` is the time of the Site Prometheus sample behind `up` or `down`, and `null` for
`unknown` and `not_applicable`, which no sample stands behind.

swallow decides the state from its monitoring policy, in this order:

1. **The Server is a Node Exporter target.** The exporters route
   ([discovery-prometheus.md](discovery-prometheus.md#exporter-targets)) lists a `node-exporter`
   target for it: the Server is present, has a known address, and its `node-exporter` Software
   Assignment is `installed` or `uninstalling` ([software.md](software.md)). The Site Prometheus's
   latest `up` sample of that target decides: above zero is `up`, zero is `down`. No sample yet, a
   Site with no metrics Integration, or a metrics read that fails is `unknown`.
2. **The Node Exporter policy covers the Server, but it is not a target.** The policy covers a
   Server that is present, in provisioning state `deployed` (disk or RAM), not locked, and at a Site
   whose automation is enabled; swallow keeps the Node Exporter installed on such a Server. It is
   `unknown`: for example an imported Server whose Node Exporter is not installed yet, or one whose
   install is pending or failed.
3. **Otherwise** it is `not_applicable`: swallow does not monitor the Server, for example one that is
   `ready`, `inspecting`, or `releasing`, absent, locked, or at a Site whose automation is off.

The first rule wins, so a Server that is still a target keeps `up` or `down` after it is locked.
Only the Node Exporter decides health; GPU and other exporters do not. A Server whose OS swallow
takes away (a release, for example) has its Software Assignments marked `absent`, so it stops being a
target at once and reads `not_applicable`, even while the Site Prometheus still holds its last
series. Neither `unknown` nor `not_applicable` means the Server is down.

A metrics read never fails the request: it leaves the targets it could not read `unknown`. The
Software Assignments and Site automation the classification reads are swallow's own records; when
they cannot be read, the request fails like any other store failure ([conventions.md](conventions.md)).

### Platform Claim

`platformClaim` is the swallow-owned **Platform Claim**
([decision 067](../../../../../docs/decisions/067-platform-claim-on-server.md) (platform claim on server)): the Platform
whose accepted deployment targets this Server. It is `null` when no Platform claims the Server.

| Field | Meaning |
| --- | --- |
| `platformId` | The claiming Platform. Its name is not included; read the Platform to show it. |
| `claimedAt` | When that deployment was accepted (or, for a Platform deployed before claims existed, when its deployment was requested). |

It is written when a Platform deployment is accepted and cleared when that Platform's uninstall
succeeds or its record is deleted ([platforms.md](platforms.md)); a failed deployment or a failed
uninstall keeps it. It is intent, not observation: `membership` is the platform runtime's own
answer and can be missing exactly when the claim matters (a deployment that never joined, a
failing sync). A claimed Server cannot be released directly, and a deployed one cannot be
recovered, through [provisioning.md](provisioning.md#durable-os-workflows), nor can it be
deleted ([server-detail-actions.md](server-detail-actions.md)); its Servers are released
through the Platform's uninstall with `releaseServers`.

### Provisioning axis fields

On the provisioning axis, `deployedImageName` is the effective display name of the
currently deployed OS image — the provider catalog name overlaid with any swallow
custom name. It is mirrored when a deploy completes and refreshed by reconcile (and by
an image rename), so a freshly deployed Server shows the friendly name promptly rather
than only after the next reconcile pass. It is display only and is empty when nothing is
deployed or the image cannot be resolved from the catalog; clients fall back to
`osSystem`/`distroSeries` in that case.

`deployedImageDefaultUser` is the effective default login user of the currently deployed
OS image (the image's metadata `defaultUser`, else the built-in derived from the OS
family), mirrored the same way as `deployedImageName`. It is the account a user's
Access Key authorizes on Servers the provisioner deployed, and the account automation logs
in as unless the Server has its own default user (automation uses `defaultUser` below). It
is omitted when nothing is deployed or no default user applies. It stays the image's value
even when the Server has its own default user.

`defaultUser` is the Server's effective **Server Default User** — the account swallow
automation logs in as with the Deployment Key and that Docker CE adds to the `docker` group:

| Field | Meaning |
| --- | --- |
| `user` | The account name. |
| `source` | `server` when a user set it on this Server ([Default User](server-detail-actions.md#default-user)); `os_image` when it is `deployedImageDefaultUser`. |

It is omitted when neither applies, in which case automation falls back to the Site SSH user
and built-in candidates. A value with source `server` is cleared when swallow starts a new
OS deployment on the Server and when the Server is observed `ready` or `allocated`.

`powerControl` is what the Server's power driver lets the provisioner do, mirrored with
`powerState` on every observation: `none` (no driver), `manual` (a person switches power), or
`automatic` (the provisioner switches and reads it). It is the classification the
[Power Configuration](server-detail-actions.md#power-configuration) reports as `control`, so a
client can tell a Server without a usable driver from one whose `powerState` is `unknown` or
`error` because the provisioner cannot read it, without that live read. Only the classification is
mirrored; the driver's parameters and password are read live from the provisioner and never
stored. It is omitted until observed. A Server whose `powerControl` is `none` never reads
`powerState` `error`: nothing can query its power, so an error the provisioner still holds from a
removed driver reads `unknown`, while a recorded `on` or `off` is kept.

Also on the provisioning axis, `errorDescription` is the provisioner's own
machine-level failure reason (for example `"Failed to erase disks."`), mirrored
only for the failure states (`failed`, `broken`, `rescue`) and **omitted** for every
other state so a healthy Server never carries a stale error. It is display and
diagnostics only — never branch on it — and lets a client show why a lifecycle
action failed without reading the provider event log.

`inspectionRequired` is `true` when the provisioner's storage layout for the Server cannot
take a disk deployment until the Server is inspected again, and `inspectionRequiredReason`
is the swallow-authored explanation to show with it. Both are **omitted** when the flag is
false. swallow refuses a disk deployment of such a Server with the deployment-target issue
`inspection_required` ([provisioning.md](provisioning.md#multi-server-deployment)); a RAM
deployment does not partition the disk and is not affected. A new inspection that rebuilds
the layout clears it. The flag is set only on proof: for MAAS, a machine that boots UEFI
(`bios_boot_method=uefi`) while its boot disk has partitions but no EFI system partition
(FAT mounted at `/boot/efi`) — the layout of a Server inspected while it booted BIOS
([decision 047](../../../../../docs/decisions/047-redfish-boot-media.md) (redfish boot media)). A Server without a
layout, or whose layout MAAS did not report, is never flagged.

### Error Response

See [`conventions.md`](conventions.md) for the envelope.

## Error Codes

| Code | HTTP Status | Description |
| --- | ---: | --- |
| `unauthorized` | 401 | Token is missing, malformed, or expired. |
| `forbidden` | 403 | Caller's role is not `admin`. |

No query value is refused (see [Query Parameters](#query-parameters)); consumers should still
send only documented values, because an unknown filter value silently matches nothing.

## Compatibility Notes

Adding an optional projection field is backward compatible. Adding a credential
field is forbidden. The three state axes and `absent` remain independent.

On 2026-10-04 the provisioning state `commissioning` was renamed to `inspecting`
([decision 048](../../../../../docs/decisions/048-os-provisioning-generic-states.md) (os provisioning generic states)). This
is a breaking change for clients that branch on or filter by `commissioning`. A projection
stored before the rename is returned as `inspecting`, and `provisioningState=inspecting`
also matches it until the next reconcile rewrites it.

`provisioning.stateSince` was added on 2026-10-04 as an optional field; clients must accept
its absence.

`provisioning.inspectionRequired` and `provisioning.inspectionRequiredReason` were added on
2026-10-19 as optional fields; their absence means false. A projection stored before then
gains them at the next reconcile or refresh of the Server.

`provisioning.powerControl` was added on 2026-11-09 as an optional field; clients must accept its
absence (a projection stored before then gains it at the next reconcile or refresh) and treat an
unknown value like an absent one. The same day a Server without a power driver stopped reading
`powerState` `error` (it reads `unknown`); no client branched on that combination.

`membership.conditions` was added on 2026-11-30. It is always present; a membership recorded before
then reads an empty list until the next membership sync of its Platform.

`gpus[].kind` was added on 2026-10-06. It is additive for clients that ignore unknown fields;
the server always emits it, including for inventory stored before the field existed by deriving
the classification while reading that legacy projection.

On 2026-10-13 the GPU Inventory widened without a shape change: virtual-machine console adapters
became `display`, and untyped MAAS accelerators started to appear as `compute`. A projection
stored before then keeps its stored kinds until the next inventory sweep rewrites it.

On 2026-10-30 this contract was aligned with the implementation when the OpenAPI wire shape
was introduced, with no wire change: the path is written without its trailing slash, query
values are documented as never refused (previously "a client error"), and the example lists
every field the projection has always carried.

On 2026-10-31 the Server representation was restructured into spec and status
(decision 071). This is
a breaking change with no alias: every former top-level field except `id` moved unchanged under
`status`, and `origin`, `generation`, `spec`, `status.observedGeneration`, `status.conditions`,
and `status.automaticTags` were added; the same day `spec.zoneId` and `spec.poolId` joined the
spec. `status.tags` is now the provisioner's observation only; a
tag swallow kept for a provisioner without tag support is in `spec.tags`.

Following the Cluster to Platform rename
([decision 015](../../../../../docs/decisions/015-platform-term-disambiguation.md) (platform term disambiguation)), the one-release
aliases of `platformId` — the `clusterId` query parameter and the membership `clusterId` field —
were removed on 2026-10-31 ([decision 074](../../../../../docs/decisions/074-retire-schema-v2-and-deprecated-aliases.md) (retire schema v2 and deprecated aliases)),
which is breaking.

On 2026-11-04 `status.health` became always present with four states (`up`, `down`, `unknown`,
`not_applicable`; see [Health](#health)), and `health.observedAt` became `null` for `unknown` and
`not_applicable`. This is a breaking change with no alias: `health` was `null` for every Server
without an answer, so a client that read `null` as unknown must now read the state, and a client
must accept a `null` `observedAt`. Health also follows swallow's monitoring policy instead of any
sample the Site Prometheus holds, so a Server released by swallow no longer reads `down` from its
last series.

On 2026-11-13 `spec.poolId` `null` came to mean no Pool instead of the provisioner's default
resource pool, and `status.providerResourcePool` stopped being the observation of `spec.poolId`
([decision 082](../../../../../docs/decisions/082-accounts-pool-access-and-directory.md) (accounts, pool
access, and directory)); no field changed shape.

## Implementation Notes

Filtering and pagination are pushed to the repository port; the handler only
parses and shapes.

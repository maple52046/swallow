# Software Deployment

## Status

Active

## Owner Component

`api-server`

## Consumer Components

- `dashboard`
- External API integrators

## Purpose

Install and uninstall a single piece of host software (Managed Software) on one or more
already-deployed Servers, and read the swallow-owned Software Assignment records that track
what is installed where. This is deliberately distinct from platform deployment: the deploy
target is one software and its variants, not a multi-component runtime (see
[decision 038](../../../../../docs/decisions/038-software-deployment.md) (software deployment)).

Every install/uninstall creates a durable Workflow; the response returns its `operationId`,
and progress is observed through the [workflows](workflows.md) surface.

The wire shape of these endpoints (paths, parameters, schemas, status codes) is described by
[`../openapi/areas/software.yaml`](../openapi/areas/software.yaml); this document holds their
behavior semantics.

## Related Glossary Terms

- [Managed Software](../../../../../docs/development/glossaries/terms/managed-software.md)
- [Software Assignment](../../../../../docs/development/glossaries/terms/software-assignment.md)
- [Workflow](../../../../../docs/development/glossaries/terms/workflow.md)
- [Server Status](../../../../../docs/development/glossaries/terms/server-status.md)
- [Docker Host Explorer](../../../../../docs/development/glossaries/terms/docker-host-explorer.md)
- [Device Metrics Exporter](../../../../../docs/development/glossaries/terms/device-metrics-exporter.md)
- [Platform Claim](../../../../../docs/development/glossaries/terms/platform-claim.md)
- [Hypervisor](../../../../../docs/development/glossaries/terms/hypervisor.md)

## Endpoints

```text
GET  /api/v1/software/catalog
GET  /api/v1/software/assignments
POST /api/v1/software/assignments
POST /api/v1/software/uninstall
```

Authorization ([conventions](conventions.md#authorization)): `GET /software/catalog` is reference. `GET /software/assignments` is Pool
read and lists only the assignments of Servers the caller may read. Install and uninstall are Pool
operate on every target Server; uninstalling a kind the catalog marks `keptInstalled` (the Node
Exporter and the directory client) also needs the admin role. The Docker CE Registry Credentials ([registry-credentials.md](registry-credentials.md))
are admin.

## Software Catalog

`GET /api/v1/software/catalog` returns the installable software kinds of this release and their
rules, one kind per Software module the release includes
([decision 075](../../../../../docs/decisions/075-module-contract-v1.md) (module contract v1)), ordered by `kind`: an
object whose `items` array is small and bounded, so it is not paginated.

```json
{
  "items": [
    {
      "kind": "device-metrics-exporter",
      "label": "AMD Device Metrics Exporter",
      "roles": [],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": true,
      "refusedForClaimedServers": true,
      "requiresAmdComputeGpu": true,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": []
    },
    {
      "kind": "docker-ce",
      "label": "Docker CE",
      "roles": [],
      "mutuallyExclusiveWith": ["podman"],
      "refusedForKubernetesMembers": true,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": ["version", "enableApi"]
    },
    {
      "kind": "grafana",
      "label": "Grafana",
      "roles": [],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": false,
      "installMethods": ["container", "native"],
      "containerRuntimes": ["docker-ce", "podman"],
      "specFields": ["installMethod", "containerRuntime", "version", "prometheusUrl", "dashboards"]
    },
    {
      "kind": "libvirt",
      "label": "libvirt (QEMU/KVM)",
      "roles": [],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": false,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": []
    },
    {
      "kind": "nfs",
      "label": "NFS",
      "roles": ["server", "client"],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": false,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": ["exportPath", "exportOptions", "source", "mountPath", "mountOptions"]
    },
    {
      "kind": "node-exporter",
      "label": "Node Exporter",
      "roles": [],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": false,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": []
    },
    {
      "kind": "podman",
      "label": "Podman",
      "roles": [],
      "mutuallyExclusiveWith": ["docker-ce"],
      "refusedForKubernetesMembers": true,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": ["version"]
    },
    {
      "kind": "prometheus",
      "label": "Prometheus",
      "roles": [],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": false,
      "installMethods": ["container", "native"],
      "containerRuntimes": ["docker-ce", "podman"],
      "specFields": ["installMethod", "containerRuntime", "version", "listen", "retention", "scrapeJob", "scrapeTargets", "scrapeServerIds", "scrapePort"]
    },
    {
      "kind": "victoriametrics",
      "label": "VictoriaMetrics",
      "roles": [],
      "mutuallyExclusiveWith": [],
      "refusedForKubernetesMembers": false,
      "installMethods": [],
      "containerRuntimes": [],
      "specFields": ["listen", "retention"]
    }
  ]
}
```

Every entry carries `refusedForClaimedServers`, `requiresAmdComputeGpu`, and `keptInstalled`
(`false` unless shown). `keptInstalled: true` means swallow installs the kind by itself on every
Server its policy covers and installs it again after an uninstall, so only an admin may uninstall it
(`node-exporter`, `sssd`). `refusedForClaimedServers: true` means a standalone install or uninstall refuses a Server
with a [Platform Claim](../../../../../docs/development/glossaries/terms/platform-claim.md),
because that Platform manages the kind on its Servers. `requiresAmdComputeGpu: true` means every
target must list AMD `compute` GPUs in its GPU Inventory.

A `kind` is the id of the Software module that provides it, so the set of kinds is the release's
modules: a client reads it from this catalog instead of from a fixed list, and every `kind` the
other endpoints accept is one listed here. `roles` and `installMethods` values are domain language
from the [Managed Software](../../../../../docs/development/glossaries/terms/managed-software.md)
glossary term; adding a value is a model change, not just an API change. `installMethods` lists
the ways a kind can be installed, the first being the default (always an array, empty for a kind
with a single built-in way). `containerRuntimes` lists the runtime kinds the `container` method can
run on; the runtime must already be `installed` on every target of a standalone install (always an
array, empty when the kind has no container method).

## Software Assignment

A Software Assignment is the swallow-owned record of one Managed Software kind on one Server,
keyed by `(serverId, kind)`.

```json
{
  "serverId": "srv-abc",
  "kind": "nfs",
  "roles": ["client"],
  "spec": {
    "source": "10.0.0.9:/export/data",
    "mountPath": "/shared",
    "mountOptions": "rw,_netdev"
  },
  "state": "installed",
  "lastWorkflowId": "op-123",
  "lastAppliedAt": "2026-09-24T06:00:00Z",
  "createdAt": "2026-09-24T05:59:00Z",
  "updatedAt": "2026-09-24T06:00:00Z"
}
```

A Docker CE assignment records the normalized spec (see [Docker CE spec](#docker-ce-spec)):

```json
{
  "serverId": "srv-abc",
  "kind": "docker-ce",
  "roles": [],
  "spec": { "enableApi": true },
  "state": "installed",
  "lastWorkflowId": "op-125",
  "lastAppliedAt": "2026-10-02T03:00:00Z",
  "createdAt": "2026-10-02T02:58:00Z",
  "updatedAt": "2026-10-02T03:00:00Z"
}
```

`state` is one of `pending | installed | failed | uninstalling | absent`. These are domain
values from the
[Software Assignment](../../../../../docs/development/glossaries/terms/software-assignment.md)
term. `absent` means swallow no longer considers the software present: it was uninstalled, or the
Server's OS was removed — by a Workflow that released or recovered the Server, or outside swallow,
which reconciliation notices once the machine is `ready` or `allocated`. A Server in `rescue` or
`broken` keeps its assignments, because its OS is still on disk.

Every field is always present. `spec` is the normalized spec the last install recorded; it is
`null` when an install of a kind that adds no defaults (NFS, Podman) sent no `spec`.
`lastAppliedAt` is `null` until an install succeeds.

### List Assignments

`GET /api/v1/software/assignments` returns an object whose `items` array holds the Software
Assignments (small, bounded per fleet), ordered by `serverId` then `kind`. Optional query
filters:

| Param | Type | Meaning |
| --- | --- | --- |
| `serverId` | string | Only assignments on this Server. The value is not validated: a Server that does not exist matches nothing. |
| `kind` | string | Only assignments of this software kind. The value is not validated: one that is not a catalog kind matches nothing. |

By default `absent` assignments are omitted; pass `includeAbsent=true` to include them (any
other value is treated as `false`).

```json
{ "items": [ /* Software Assignment objects */ ] }
```

## Install Software

`POST /api/v1/software/assignments` installs one software kind on one or more deployed
Servers, creating a durable Workflow and a `pending` assignment per Server.

```json
{
  "kind": "nfs",
  "assignments": [
    { "serverId": "srv-a", "roles": ["server"] },
    { "serverId": "srv-b", "roles": ["client"] }
  ],
  "spec": {
    "exportPath": "/export/data",
    "exportOptions": "rw,sync,no_subtree_check,root_squash",
    "source": "srv-a:/export/data",
    "mountPath": "/shared",
    "mountOptions": "rw,_netdev"
  }
}
```

- `kind` is required and must be a catalog kind.
- `assignments[]` lists the target Servers and must not be empty. Each `serverId` is required
  and may appear only once; `roles` is required for a kind that declares roles (NFS) and must be
  a subset of that kind's roles (duplicates are dropped), and must be empty/omitted for a
  role-less kind (Docker CE, Podman).
- `spec` is kind-specific and optional per field. A kind whose module declares a spec schema
  (today NFS and VictoriaMetrics; see [`modules.md`](modules.md)) has its `spec` checked against it
  first: a key the schema does not list, a value of the wrong type, or a value outside the schema's
  choices or format is `400 validation_error` naming the field.
  For NFS, at least one `server` role in the batch requires `exportPath`, and a `client` role
  requires `source` and `mountPath`. Docker CE
  is described in [Docker CE spec](#docker-ce-spec), Prometheus and Grafana in
  [Prometheus and Grafana spec](#prometheus-and-grafana-spec), the Device Metrics Exporter
  in [Device Metrics Exporter](#device-metrics-exporter), the Node Exporter in
  [Node Exporter](#node-exporter), VictoriaMetrics in [VictoriaMetrics](#victoriametrics), and
  libvirt in [libvirt](#libvirt).
- Every target Server must be present and in provisioning state `deployed`; the request checks
  this first and refuses it as `409 conflict`. A kind installed by its
  `container` method also needs one of the entry's `containerRuntimes` in state `installed` on
  every target (see [Prometheus and Grafana spec](#prometheus-and-grafana-spec)).
- All targets must belong to one Site, whose Ansible automation must be runnable.
- Installing a kind that is already `installed` on a target is a convergent re-apply: the new
  `spec` replaces the recorded one and the playbook ensures it. A client changing one field must
  therefore send the complete spec it wants (for example the existing `version` together with a
  changed `enableApi`). The record turns `pending` but keeps its previous `lastAppliedAt` until
  the new ensure succeeds; an `absent` record starts over with `null`.

### Docker CE spec

```json
{
  "kind": "docker-ce",
  "assignments": [{ "serverId": "srv-abc" }],
  "spec": { "version": "5:27.3.1-1~ubuntu.24.04~noble", "enableApi": true }
}
```

| Field | Type | Default | Meaning |
| --- | --- | --- | --- |
| `version` | string | latest | Pins the apt package version (dnf installs the latest). |
| `enableApi` | boolean | `true` | Makes the Docker Engine API listen on TCP port `2375` of every interface, unauthenticated plain HTTP, so the [Docker Host Explorer](servers-docker.md) can manage the host. `false` keeps only the local socket. |

- A non-string `version` or a non-boolean `enableApi` is `400 validation_error`.
- The recorded assignment `spec` always carries an explicit `enableApi` (an omitted value is
  recorded as `true`). An assignment recorded before this field existed has no `enableApi`;
  consumers must read that as **disabled**.
- Changing `enableApi` on an installed Server restarts the Docker daemon; containers without a
  restart policy stop. Uninstall removes swallow's listener configuration.
- The listener is intended for internal networks only; it grants root-equivalent control of the
  host to anyone who can reach the port. Consumers should warn before enabling it.

### Prometheus and Grafana spec

Both run one pinned instance per Server, never on all interfaces: Grafana on the Server's primary
address, Prometheus (whose API has no authentication) on the loopback address unless `listen` asks
for the primary address. Every method uses the host network, so an address means the same thing
for a container and a native process. Each is installed by one of two methods:

- `container` (the default): the official image (`docker.io/prom/prometheus:v<version>`,
  `docker.io/grafana/grafana:<version>`) under a Docker Compose project on `docker-ce` or a Podman
  Quadlet unit on `podman`. The runtime must already be `installed` on every target, and every
  target must run the same one; an omitted `containerRuntime` is the runtime installed there.
- `native`: Prometheus's official release binary (verified against the release's published
  checksums) under a swallow systemd unit, and Grafana's pinned package from Grafana's official
  apt or yum repository. No container runtime is needed. The native method owns the Server's
  `grafana` package.

```json
{
  "kind": "prometheus",
  "assignments": [{ "serverId": "srv-abc" }],
  "spec": { "installMethod": "native", "version": "3.15.0", "scrapeJob": "nodes", "scrapeTargets": ["10.0.0.21:9100", "10.0.0.22:9100"] }
}
```

| Kind | Field | Type | Default | Meaning |
| --- | --- | --- | --- | --- |
| both | `installMethod` | string | `container` | `container` or `native`. |
| both | `containerRuntime` | string | the runtime installed on the targets | `docker-ce` or `podman`; only valid with the `container` method. |
| `prometheus` | `version` | string | `3.15.0` | Release version (`x.y.z`; a leading `v` is accepted and dropped). |
| `prometheus` | `listen` | string | `loopback` | `loopback` (only processes on the Server, such as its Grafana) or `management` (the Server's primary address; anyone who reaches it can read every series). |
| `prometheus` | `retention` | string | `15d` | How long samples are kept: a Prometheus duration such as `7d` or `1w2d`. |
| `prometheus` | `scrapeJob` | string | `swallow` | Job name of the static targets: a letter or `_`, then letters, digits, `_`, `-` (at most 64). |
| `prometheus` | `scrapeTargets` | string[] | `[]` | `host:port` endpoints scraped every 15 s. |
| `prometheus` | `scrapeServerIds` | string[] | `[]` | Servers of the target's Site scraped on `scrapePort`. Each is resolved to the Server's current primary address every time the playbook runs, so a redeploy that changes an address converges on the next run. |
| `prometheus` | `scrapePort` | integer | — | Port of every `scrapeServerIds` Server (1–65535); required with, and only valid with, `scrapeServerIds`. |
| `grafana` | `version` | string | `12.4.12` | Release version (`x.y.z`; a leading `v` is accepted and dropped): the image tag or the package version. |
| `grafana` | `prometheusUrl` | string | Prometheus on the same Server (where it listens) | Absolute `http`/`https` URL of the datasource (UID `prometheus`). |
| `grafana` | `dashboards` | string[] | `[]` | swallow-shipped dashboard bundles to provision: `node-exporter` (swallow's Servers dashboard over the Node Exporter: CPU, memory, root filesystem, network, and load per `server_id`), `omnistat` (Omnistat's RMS global, node, and job dashboards), and `device-metrics-exporter` (the Device Metrics Exporter's overview, GPU, node, and job dashboards). |

- Prometheus listens on port `9090` (loopback by default) and Grafana on port `3000` of the
  Server's primary address. Prometheus has no authentication; Grafana is read-only: anonymous
  Viewer access, no login form, no basic auth, and no admin account.
- An unknown `installMethod` or `listen`, a `retention` that is not a Prometheus duration, a
  `containerRuntime` that is not a container runtime or comes with the `native` method, targets on
  different runtimes, a version that is not `x.y.z`, a wrong type,
  a malformed target or URL, an unknown bundle, more than 512 `scrapeTargets` plus
  `scrapeServerIds`, a `scrapeServerIds` entry at another Site, or a missing/unexpected
  `scrapePort` is `400 validation_error`; a `scrapeServerIds` entry that names no Server is
  `404 not_found`. The `container` method on a target without an `installed` runtime, or with a
  different one than `containerRuntime` names, is `409 conflict`.
- The recorded `spec` always carries the applied `installMethod`, `containerRuntime` (container
  method only), `version`, Prometheus's `listen` and `retention`, the `scrapeJob`, and the lists as
  arrays; Grafana's `prometheusUrl` is recorded as given (empty means the local Prometheus).
- A Grafana a Platform deployment composes sends the Platform's monitoring token to its datasource
  as a bearer token (see [Composition Into Platform Deployments](#composition-into-platform-deployments)).
  The token is not a `spec` field and never appears in the assignment; a standalone install sends
  none.
- Re-installing with another method or runtime replaces the previous one on the Server and keeps
  Prometheus's data.
- Uninstall removes the instance whichever method placed it (container, Quadlet unit, or native
  release, unit, and package), its configuration, and its data; the container runtime stays. Removing
  a native Grafana also removes what its package leaves after a purge: the `grafana` user and group,
  `/etc/grafana`, `/var/lib/grafana`, and `/var/log/grafana`.

### Device Metrics Exporter

`device-metrics-exporter` installs AMD's
[Device Metrics Exporter](../../../../../docs/development/glossaries/terms/device-metrics-exporter.md)
on each target: AMD's pinned native package (`amdgpu-exporter 1.5.3~24.04`, SHA-256 verified),
with `gpuagent` started after swallow's post-boot amdgpu loader (`swallow-amdgpu-load.service`,
installed when the Server has none). The exporter serves per-GPU Prometheus metrics on the
Server's primary address at port `5001` (`5000` stays reserved for the RDC exporter),
with Slurm job attribution and the hardware profiler off. It installs only the exporter: the Site
Prometheus scrapes it once its assignment is `installed`
([discovery-prometheus.md](discovery-prometheus.md)), and `grafana` with the
`device-metrics-exporter` dashboard bundle graphs it from a datasource that reads that Prometheus.

```json
{
  "kind": "device-metrics-exporter",
  "assignments": [{ "serverId": "srv-abc" }]
}
```

- The request takes no `spec` fields; any field is `400 validation_error`. The recorded `spec` is
  `{ "version": "1.5.3" }`.
- Every target must list AMD `compute` GPUs in its GPU Inventory, or the request is
  `409 conflict`. A Kubernetes Platform member (whose GPU Operator runs its own exporter) and a
  Server with a Platform Claim (whose Platform manages the exporter) are `409 conflict` too.
- Only Ubuntu 24.04 is supported. The install Task fails with
  `device_metrics_exporter_unsupported_os` on another distribution, and with
  `device_metrics_exporter_no_metrics` when the exporter serves no GPU health metrics. When a
  node's exporter reports fewer distinct `gpu_id`s than GPUs (for example MI308X SR-IOV virtual
  functions), the install still succeeds and the Task output says so.
- Uninstall removes the package, its configuration, and swallow's amdgpu loader unless another
  unit (slurmd or k0s) still depends on the loader. A Server with a Platform Claim is refused with
  `409 conflict`.

### Node Exporter

`node-exporter` installs the Prometheus Node Exporter from the OS distribution's package on each
target: `prometheus-node-exporter` (apt) on Debian and Ubuntu, `node_exporter` (dnf, from EPEL)
on the RHEL family. The package's own systemd service runs it on port `9100`, where swallow's
Prometheus discovery scrapes every Server ([discovery-prometheus.md](discovery-prometheus.md)); no
container runtime is installed or needed. Before installing, the playbook removes swallow's
earlier containerised node-exporter (the systemd unit `swallow-node-exporter.service` and its
container), which held the same port; Docker itself and any RDC exporter container are left
alone. Every OS deployment installs this kind on the Servers it provisions
([provisioning.md](provisioning.md#durable-os-workflows)), and swallow keeps it installed by itself
afterwards, so a client rarely needs to install it:

- Every present Server in provisioning state `deployed` that is not locked, at a Site whose
  automation is enabled, should have it. On such a Server, with no unfinished Workflow holding it,
  the worker starts an install when the Server has no `node-exporter` assignment or it is
  `absent`, retries a `failed` one after 15 minutes, 1 hour, 6 hours, and then every 24 hours, and
  installs again when the assignment is `installed` but the Site's Prometheus failed every scrape
  of it for 10 minutes. These installs are ordinary `configure-node-exporter` Workflows whose
  `requestedBy` is `swallow:node-exporter-controller`, and they write the assignment as any install
  does.
- When one of those Workflows stops in `requires_attention`, swallow cancels it with the reason
  `The Node Exporter install failed; swallow retries it later.`, so the Server is released and the
  assignment becomes `failed`. Workflows with any other `requestedBy` are never canceled.
- Only an admin may uninstall `node-exporter` (`403 forbidden` for anyone else), and on such a Server
  the uninstall is followed by a new install. Locking the Server, or turning its Site's automation
  off, keeps swallow from installing it; swallow never uninstalls it by itself.
- An installation can turn this off (`SWALLOW_WORKER_NODE_EXPORTER_ENSURE=false`); then only OS
  deployments, Platform deployments, and kept-servers Platform uninstalls install the kind.
- The same coverage decides a Server's health ([servers-list.md](servers-list.md#health)), whether
  or not the installation turned the installs off: a covered Server whose assignment is not
  `installed` or `uninstalling` reads `unknown`.

```json
{
  "kind": "node-exporter",
  "assignments": [{ "serverId": "srv-abc" }]
}
```

- The request takes no `spec` fields; any field is `400 validation_error`.
- The kind has no install rule of its own: a member of any Platform is accepted like any other
  deployed Server, and a locked Server is refused by the lock check every install has.
- The install Task fails with `node_exporter_unsupported_os` on an OS family other than Debian or
  the RHEL family, and with `node_exporter_package_unavailable` when the host's repositories lack
  the package (on the RHEL family, when EPEL is not enabled).
- Uninstall stops the service and removes the package.

### VictoriaMetrics

`victoriametrics` installs one pinned single-node VictoriaMetrics (`1.155.0`) on each target: the
official release binary for amd64, fetched from the Site's chosen source and verified against its
SHA-256, under a swallow systemd unit and system user. It serves VictoriaMetrics's
Prometheus-compatible write and query API on port `8428`. No container runtime is installed or
needed, and no deployment composes it. A `grafana` reads it through `prometheusUrl`, for example
`http://127.0.0.1:8428` on the same Server.

```json
{
  "kind": "victoriametrics",
  "assignments": [{ "serverId": "srv-abc" }],
  "spec": { "listen": "management", "retention": "90d" }
}
```

| Field | Type | Default | Meaning |
| --- | --- | --- | --- |
| `listen` | string | `loopback` | `loopback` (only processes on the Server, such as its Grafana) or `management` (the Server's primary address). VictoriaMetrics has no authentication: anyone who reaches it can read and write every series. |
| `retention` | string | `1M` | How long samples are kept: a whole number followed by `d` (days), `w` (weeks), `M` (months), or `y` (years), at most 100 years (`36500d`, `5214w`, `1200M`, `100y`). |

- The module declares the spec schema ([`modules.md`](modules.md)), so `listen` other than the
  two values, a `retention` without one of those units (a bare number, `m`, or `h`), any other key
  (including `version`), and a non-string value are `400 validation_error`; so is a `retention`
  longer than 100 years.
- The recorded `spec` always carries the applied `version` (`1.155.0`), `listen`, and `retention`.
- The kind has no install rule of its own: a member of any Platform is accepted like any other
  deployed Server.
- The install Task fails with `victoriametrics_release_unavailable` on a target that is not amd64,
  and the install succeeds only once VictoriaMetrics answers `/health` on the address it listens on.
- It is verified on Ubuntu 24.04 only. The RHEL family is not verified: the install does not refuse
  it, but it has not been run there.
- Re-installing with another `listen` or `retention` restarts VictoriaMetrics with it and keeps its
  data.
- Uninstall removes the service, the release, its data, and its system user.

### libvirt

`libvirt` makes each target a KVM hypervisor: it installs QEMU, libvirt, and the UEFI firmware from
the OS distribution's packages, keeps the system libvirt daemon running, and adds the Server's
effective Server Default User to the `libvirt` and `kvm` groups, so that account can run
`virsh -c qemu:///system`. That is what a
[Hypervisor](../../../../../docs/development/glossaries/terms/hypervisor.md) needs: once installed,
the Server's [virtual machines](server-enrollment.md#virtual-machines-libvirt) can be listed and
enrolled. It never creates virtual machines.

```json
{
  "kind": "libvirt",
  "assignments": [{ "serverId": "srv-abc" }]
}
```

- The request takes no `spec` fields; any field is `400 validation_error`. The OS packages decide
  the QEMU and libvirt versions.
- The kind has no install rule of its own: a member of any Platform is accepted like any other
  deployed Server, and a locked Server is refused by the lock check every install has.
- The install leaves a host that already runs virtual machines as it was: it does not restart a
  running libvirt daemon or change libvirt's networks, the host's network configuration, the kernel
  command line, or an existing `default` storage pool. A host without a `default` storage pool gets
  one at `/var/lib/libvirt/images`.
- On a kernel without the KVM module (the image of a RAM deployment ships without it), the install
  first installs the running kernel's modules package.
- The install Task fails with `libvirt_unsupported_os` on anything but Ubuntu 24.04,
  `libvirt_unsupported_architecture` on a CPU other than x86_64, `libvirt_kvm_unavailable` when the
  CPU offers no hardware virtualization or `/dev/kvm` does not appear (virtualization disabled in the
  BIOS, or a virtual machine host without nested virtualization), `libvirt_kvm_modules_unavailable`
  when the running kernel's modules package cannot be installed, and `libvirt_access_denied` when the
  Server Default User still cannot use the daemon. The Task output reports the libvirt and QEMU
  versions and the number of IOMMU groups (zero means PCI passthrough is not possible yet).
- Uninstall fails with `libvirt_domains_present` while libvirt still defines a virtual machine, and
  with `libvirt_domains_unknown` when it cannot list them; otherwise it removes the packages without
  purging them, so disk images under `/var/lib/libvirt`, libvirt's configuration (pool and network
  definitions), and the group memberships stay.

### Directory client (SSSD)

`sssd` makes each target read its accounts, groups, SSH public keys, Host Access, and sudo rules from
the installation's Directory ([access.md](access.md#behavior)) through SSSD over LDAPS, verified with
the installation CA. A User then logs in to the Servers their Pool Memberships allow with their Access
Keys, and gets the sudo the Sudo Policy gives them ([pool-access.md](pool-access.md)); nothing is written
to the Server's `/etc/passwd`, `authorized_keys`, or `/etc/sudoers.d`, and the Server's local accounts
(the Server Default User and swallow's automation login among them) keep working.

```json
{
  "kind": "sssd",
  "assignments": [{ "serverId": "srv-abc" }]
}
```

- The request takes no `spec` fields; any field is `400 validation_error`. The OS packages decide the
  SSSD version, and the Directory's settings come from the installation.
- An installation without a Directory refuses the install with `409 conflict`.
- On an installation with a Directory, swallow keeps the kind installed by itself with the same rules
  as the Node Exporter above (every deployed, unlocked Server of a Site whose automation is enabled;
  retries with the same backoff; only an admin may uninstall it, and the uninstall is followed by a
  new install), except a Server that still runs the OS it was imported with (origin `imported`, and no
  OS deployment by swallow since): swallow does not install it there by itself, since it changes who
  logs in to a host someone else installed. An explicit install request is accepted on such a Server,
  one installed there before stays, and an uninstall is not followed by a new install. The Workflows'
  `requestedBy` is `swallow:sssd-controller`. An installation can turn this off
  (`SWALLOW_WORKER_DIRECTORY_CLIENT_ENSURE=false`); the kind runs no exporter, so swallow does not
  reinstall an installed one.
- The kind has no install rule of its own: a member of any Platform is accepted like any other
  deployed Server. A Platform may narrow what its Pool's members do on its nodes (Host Access).
- The install changes no login path until the Server read the Directory and its local accounts were
  checked against it. The install Task fails with `sssd_unsupported_os` on anything but Ubuntu,
  `sssd_directory_unreachable` when the Server cannot read the Directory (it must reach the
  installation address on port 636, with a synchronized clock), `sssd_name_conflict` when a local
  account or group has the name of a User or one of swallow's groups, `sssd_id_conflict` when one has
  an id swallow gave a User or group, and `sssd_sshd_config_invalid` when sshd refuses its
  configuration with swallow's drop-in (which is then removed).
- Membership, Host Access, key, and sudo changes reach a Server through the Directory within about a
  minute; they need no new install.
- Uninstall stops sshd, the name service, and sudo from using the Directory, stops SSSD, and removes
  its packages and swallow's configuration; local accounts and the home directories Users left stay.

On success the response is `202 Accepted`:

```json
{ "operationId": "op-123" }
```

### Install Errors

In addition to the shared codes in [conventions](conventions.md):

| `error.code` | HTTP Status | Meaning |
| --- | ---: | --- |
| `validation_error` | 400 | The body is not valid JSON; unknown kind; no target, a target without `serverId`, or a duplicate target; missing/invalid roles for the kind; a missing, malformed, or wrong-typed spec field, or one the kind does not accept; or the targets belong to more than one Site. |
| `not_found` | 404 | A target Server, or a Prometheus `scrapeServerIds` entry, does not exist. |
| `conflict` | 409 | A mutually exclusive software kind is already installed on a target, the `container` method's runtime is not `installed` on a target, a target is already a Kubernetes Platform member for a kind that refuses members, a target has a Platform Claim for a kind that refuses claimed Servers, or a target lacks the AMD compute GPUs the Device Metrics Exporter needs. |
| `conflict` | 409 | A target Server is absent or not in provisioning state `deployed`, checked first and re-checked when the Workflow is created; or, when the Workflow is created, a target already has an active durable Workflow or is locked. |
| `conflict` | 409 | The kind is the directory client (`sssd`) and the installation has no Directory. |
| `conflict` | 409 | The kind's playbook fetches artifacts while the Site's Local Repository serves deployments and is not ready; the message names what to enable, fix, or wait for. A Site whose Local Repository does not serve deployments, or that has none, fetches them from the upstreams ([local-repository.md](local-repository.md#deployments)). |
| `provider_unavailable` | 503 | The targets' Site cannot run the Workflow's Ansible automation (no automation configuration, automation disabled, automation not logging in with the Deployment Key, or a playbook outside the release manifest), or the Server Lock state of a target cannot be confirmed. |

## Uninstall Software

`POST /api/v1/software/uninstall` removes one software kind from one or more Servers on which
it is installed, creating a durable Workflow that runs the `uninstall-<kind>` playbook and
marks the assignments `absent`.

```json
{
  "kind": "nfs",
  "serverIds": ["srv-a", "srv-b"]
}
```

- `kind` is required and must be a catalog kind.
- `serverIds[]` lists the target Servers and must not be empty; duplicate ids are ignored. Each
  must have an existing, non-`absent` assignment of that kind.

On success the response is `202 Accepted`:

```json
{ "operationId": "op-124" }
```

### Uninstall Errors

| `error.code` | HTTP Status | Meaning |
| --- | ---: | --- |
| `validation_error` | 400 | The body is not valid JSON, unknown kind, empty `serverIds`, or the targets belong to more than one Site. |
| `not_found` | 404 | A target Server or its assignment does not exist (an `absent` assignment counts as missing). |
| `forbidden` | 403 | The kind is `keptInstalled` and the caller is not an admin (besides the Pool operate checks every target has). |
| `conflict` | 409 | A target has active durable Workflow, is not `deployed`, is locked, or has a Platform Claim for a kind that refuses claimed Servers. |
| `provider_unavailable` | 503 | As for install: the targets' Site cannot run the Ansible automation, or the Server Lock state of a target cannot be confirmed. |

## Compatibility Notes

- Software roles and assignment states are glossary-owned enums; adding a value is a model
  change per [conventions](conventions.md). The kind set is module-owned: each Software module
  is one kind, and a client reads the set from the catalog, so adding a kind changes no glossary
  value set.
- The install/uninstall responses intentionally return only `operationId`; clients read
  progress and the per-Task Job grouping through the [workflows](workflows.md) surface.
- 2026-10-30: added the `device-metrics-exporter` kind and the catalog fields
  `refusedForClaimedServers` and `requiresAmdComputeGpu`
  ([decision 068](../../../../../docs/decisions/068-device-metrics-exporter-managed-software.md) (device metrics exporter managed software)).
  Clients that do not know a field read it as `false`.
- 2026-10-30: corrected to the implemented behavior when the OpenAPI description was written (no
  wire change): the catalog and assignment lists are `{ "items": [...] }` objects, an
  assignment's `spec` can be `null`, a not-`deployed` target is refused at install with `400`
  (not `409`), and install and uninstall can return `503 provider_unavailable`.
- 2026-10-31, breaking: a not-`deployed` target is `409 conflict` at install, as on a
  race; targets of more than one Site are `400 validation_error` (they were `503`); and a Server
  Lock state that cannot be confirmed is `503 provider_unavailable` (it was `500`).
- 2026-11-02, stricter: an NFS install whose `spec` has a key outside the catalog's `specFields`
  or a non-string value is `400 validation_error`; such a key was accepted and ignored, and a
  non-string value was passed to the playbook as given.
- 2026-11-03: added the `node-exporter` kind, which every OS deployment composes. A Server's
  assignments are marked `absent` by the Workflow Task that removed its OS or by reconciliation,
  no longer whenever the Server leaves `deployed`, so a Server in `rescue` or `broken` keeps them.
- 2026-11-03, looser: a standalone `node-exporter` install is no longer refused with
  `409 conflict` on a member of a Kubernetes Platform whose `exporterOwner` was `k8s`; the field
  and its exporter DaemonSets were retired ([platforms](platforms.md)). A locked target is still
  `409 conflict`.
- 2026-11-03, additive: the `grafana` kind accepts the `node-exporter` dashboard bundle. A Slurm
  deployment no longer composes `prometheus`, and composes `grafana` whenever the Platform has its
  own dashboards (see [Composition Into Platform Deployments](#composition-into-platform-deployments)).
- 2026-11-04, behavior only (no wire change): swallow keeps `node-exporter` installed on every
  deployed, unlocked Server of a Site with automation enabled (see [Node Exporter](#node-exporter)).
  Clients see `configure-node-exporter` Workflows requested by `swallow:node-exporter-controller`
  that no user started, and an uninstalled `node-exporter` on such a Server comes back.
- 2026-11-08, additive: added the `victoriametrics` kind (see [VictoriaMetrics](#victoriametrics))
  and its Workflow kinds `configure-victoriametrics` and `uninstall-victoriametrics`. Clients that
  read the kind set from the catalog need no change.
- 2026-11-08, behavior only (no wire change): uninstalling a native Grafana also removes the
  package's `grafana` user and group and its `/etc/grafana`, `/var/lib/grafana`, and
  `/var/log/grafana`, which the package's purge leaves.
- 2026-11-11, additive: added the `libvirt` kind (see [libvirt](#libvirt)) and its Workflow kinds
  `configure-libvirt` and `uninstall-libvirt`. Clients that read the kind set from the catalog need
  no change.
- 2026-12-02, behavior only (no wire change): swallow no longer installs `sssd` by itself on a Server
  that still runs the OS it was imported with; an explicit install is unchanged.

## Composition Into Platform Deployments

A platform deployment may compose a software kind as a Job of its own Workflow, sharing these
playbooks and roles. The composed install records ordinary Software Assignments (pending when the
platform Workflow is accepted, `installed` by its record Task, `failed` when its install Task
fails), so this surface lists and uninstalls them like any other. Today a Slurm deployment
composes:

- with the container runtime feature, `docker-ce` (`enableApi: false`) or `podman` onto its
  compute and login nodes (see [platforms](platforms.md#container-runtime));
- with the Platform's own Grafana (`monitoringDashboards`, on by default), `grafana` onto its
  primary controller by the monitoring feature's install method (`container` without one), with
  `prometheusUrl` = the [Platform metrics gateway](platform-metrics-gateway.md) and dashboards
  `node-exporter` plus `omnistat` or `device-metrics-exporter` for the feature; the `container`
  method also composes the runtime onto the primary controller (see
  [platforms](platforms.md#platform-monitoring-dashboards)). The Platform's monitoring token reaches
  the install Task only as a sealed secret, never in the assignment's `spec`;
- with the Device Metrics Exporter, `device-metrics-exporter` itself onto the GPU compute nodes
  with Slurm job attribution on (see [platforms](platforms.md#device-metrics-exporter)).

No deployment composes `prometheus`: the Site Prometheus scrapes every exporter. A Platform
deployed when Omnistat or the Device Metrics Exporter composed a `prometheus` keeps that
assignment until it is uninstalled through this surface; nothing removes it.

OS deployments compose `node-exporter` the same way onto every Server they provision (see
[provisioning](provisioning.md#durable-os-workflows)), and so does a Platform deployment's
`ensure-os`; a kept-servers uninstall composes it onto the kept Servers (see
[platforms](platforms.md)).

A composed runtime skips a Server where it is already `installed`, so a user's own runtime
spec is never reverted. Composition adds no endpoint. A Slurm Platform's uninstall removes the
Device Metrics Exporter from its Servers, and a successful one marks their
`device-metrics-exporter` assignments `absent`; the composed Grafana and runtime (and a Prometheus
an earlier deployment composed) stay for the software uninstall.

Slurm's embedded NFS (HA state and workload storage) is still not the generic `nfs` software
above; extracting it into the shared `configure-nfs` Job is deferred. Until then, generic NFS and
Slurm-managed state NFS are distinct.

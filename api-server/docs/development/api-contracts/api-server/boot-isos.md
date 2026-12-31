# Boot ISOs

## Status

Active

## Owner Component

`api-server`

## Consumer Components

- `dashboard`
- `cli` (the `swallow` command-line client)

## Purpose

Build, rebuild, list, and delete Boot ISOs: swallow-built boot ISOs, one provisioner Integration
each, that take an address from the site's own DHCP (or a static IPv4 address typed at the
machine's console) and hand off to that provisioner's MAAS rack
(iPXE chaining `ipxe.cfg` on BIOS firmware; the ISO's own GRUB loading MAAS's per-MAC GRUB
configuration on UEFI) ([decision 047](../../../../../docs/decisions/047-redfish-boot-media.md) (redfish boot media),
decision 047). A Server's Boot
Media mounts one of them through its BMC or its hypervisor
([server-detail-actions.md](server-detail-actions.md#boot-media)). A machine that is not a Server yet
can be booted from one by giving its BMC address and account ([Mounts](#mounts)).

## Related Glossary Terms

- Boot ISO
- Boot Media
- OS Provisioning Provider
- Integration
- Site

## Endpoints

```text
GET    /api/v1/provisioning/boot-isos
POST   /api/v1/provisioning/boot-isos
GET    /api/v1/provisioning/boot-isos/{id}
POST   /api/v1/provisioning/boot-isos/{id}/rebuild
DELETE /api/v1/provisioning/boot-isos/{id}
GET    /api/v1/provisioning/boot-isos/{id}/mounts
POST   /api/v1/provisioning/boot-isos/{id}/mounts
GET    /boot-media/ipxe/{id}/swallow-ipxe.iso
```

## Authentication and Authorization

The `/api/v1` routes are admin ([conventions](conventions.md#authorization)); shared envelopes, codes, and timestamps
follow [conventions.md](conventions.md). The ISO file route is unauthenticated, because a BMC
mounts the URL with no way to send a token; it is described in
[server-detail-actions.md](server-detail-actions.md#the-iso). An ISO holds no secret.

## The Boot ISO

```json
{
  "id": "6b3f0c1e-4f7a-4f53-9d2a-2a7f1d0c9e11",
  "name": "south-rack",
  "siteId": "site-south",
  "integrationId": "maas-south",
  "rackAddress": "10.140.168.20",
  "chainUrl": "http://10.140.168.20:5248/ipxe.cfg",
  "uefiChainUrl": "http://10.140.168.20:5248/grub/grub.cfg-<mac>",
  "script": "#!ipxe\n\nset maas_rack 10.140.168.20\n…",
  "grubConfig": "set timeout=0\ninsmod efinet\n…",
  "ipxeVersion": "v2.0.0",
  "sizeBytes": 2402304,
  "sha256": "9f2c…",
  "url": "http://10.140.168.20/boot-media/ipxe/6b3f0c1e-4f7a-4f53-9d2a-2a7f1d0c9e11/swallow-ipxe.iso",
  "inUseBy": 1,
  "createdAt": "2026-10-05T01:20:00Z",
  "createdBy": "admin",
  "rebuiltAt": "2026-10-13T01:40:00Z",
  "rebuiltBy": "admin"
}
```

| Field | Meaning |
| --- | --- |
| `id` | Opaque Boot ISO id. |
| `name` | User name, unique per Integration (case-insensitive), 1–63 characters. |
| `siteId`, `integrationId` | The provisioner Integration the ISO chains to, and its Site. Only a Server of this Integration may use it. `siteId` is `""` when the Integration no longer exists, so its ISO can still be listed and deleted. |
| `rackAddress` | The MAAS rack address as given: an IPv4 address or hostname, optionally with `:port`. |
| `chainUrl` | Where iPXE chains once the network is up on BIOS firmware: `http://<rack host>:<port or 5248>/ipxe.cfg`. |
| `uefiChainUrl` | What the ISO's GRUB loads once the network is up on UEFI firmware: `http://<rack host>:<port or 5248>/grub/grub.cfg-<mac>`, `<mac>` being the interface that took the lease or the static address; when MAAS has no configuration for that MAC (a machine it does not know), the GRUB then loads `grub/grub.cfg-default-x86_64` from the same rack. `""` for an ISO without a GRUB (built before decision 047, which sends UEFI firmware through iPXE too); rebuild it. |
| `script` | The iPXE script BIOS firmware runs, rendered from swallow's fixed template (`autoexec.ipxe`). Display only. |
| `grubConfig` | The GRUB configuration UEFI firmware runs, rendered from swallow's fixed template and embedded in the ISO's GRUB. `""` for an ISO that predates it. Display only. |
| `ipxeVersion` | The iPXE release the ISO was built with. |
| `sizeBytes`, `sha256` | The built file. |
| `url` | Where BMCs mount the ISO (and where a user can download it). Empty when the installation has no Boot Media base URL. |
| `inUseBy` | How many Servers have Boot Media enabled with this ISO. |
| `createdAt`, `createdBy` | When and by whom it was first built; `createdBy` is omitted when no username was recorded. |
| `rebuiltAt`, `rebuiltBy` | When and by whom it was last rebuilt; omitted when it never was. |

Both paths serve networks whose DHCP is not the provisioner's, and the firmware chooses between
them. Each opens with a boot mode menu at the machine's console: DHCP by default after ten
seconds, or a static IPv4 address. On BIOS (ISOLINUX) the ISO boots iPXE: take a DHCP lease, set
`next-server` to the rack, and chain `ipxe.cfg`; a failed DHCP or chain returns to the menu, whose
countdown retries (the menu also opens the iPXE shell). Its static mode lists the interfaces and
presents a form for the address, subnet mask, and gateway; it needs an IPv4 rack address. On UEFI
(x86_64) it boots its own GRUB: list the network cards GRUB can use (up to 64), ask every card for
a DHCP lease at once, then try the cards that answered one at a time — take a DHCP lease on it
alone and check that the rack is reachable through it, moving on to the next card otherwise
(after that, every card is tried one at a time every ten seconds; Esc returns to the menu) — then
load the rack's per-MAC configuration over HTTP with that card's MAC, followed, as in MAAS's own
GRUB pre-loader, by its default configuration, which enlists a machine MAAS does not know yet — MAAS's own UEFI path, so MAAS
records a UEFI boot and gives the Machine the EFI system partition its deployment needs; if MAAS
does not boot it, GRUB returns to the firmware. Its static mode lists the cards, then a settings
screen for the address, subnet mask, gateway, and, for a hostname rack, a DNS server. The static
address only reaches the rack: it is not stored in the ISO or this record, and MAAS's ephemeral
environment still takes its own DHCP lease. Neither iPXE nor swallow's GRUB is signed: a Server
booting the ISO must have Secure Boot off.

## List

`GET /api/v1/provisioning/boot-isos` — optional query `siteId` and `integrationId` narrow the
list. Returns `200 OK`:

```json
{
  "builder": { "available": true },
  "items": [ { "…": "Boot ISO" } ]
}
```

`builder.available` is `false` with a `reason` when this installation cannot build Boot ISOs:
no Boot Media base URL (`api.bootMedia.baseURL`), the Boot Media directory is not writable, or
the iPXE assets, GRUB, or packaging tools are missing from the image. Items are ordered by name.

## Build

`POST /api/v1/provisioning/boot-isos`

```json
{ "name": "south-rack", "integrationId": "maas-south", "rackAddress": "10.140.168.20" }
```

Builds the ISO synchronously (seconds) and returns `201 Created` with the Boot ISO. The rack
address must be an IPv4 address or a hostname (letters, digits, `-`, `.`), optionally followed
by `:port` (1–65535); swallow neither resolves nor contacts it. A client may pre-fill it with
the host of the Integration's endpoint, which is the rack when MAAS runs region and rack on one
host.

## Rebuild

`POST /api/v1/provisioning/boot-isos/{id}/rebuild` takes no body. It renders both boot paths again
from the current templates and the ISO's own `rackAddress`, builds the file synchronously, and
replaces it in place. `id` and `url` do not change, so every Server whose Boot Media uses the ISO
boots the new script from its next boot, including deployments and inspections already accepted.
Returns `200 OK` with the Boot ISO. A rebuild that fails leaves the previous file served and the
record unchanged. Rebuilds run one at a time per API process.

## Get and delete

`GET /api/v1/provisioning/boot-isos/{id}` returns `200 OK` with the Boot ISO.

`DELETE /api/v1/provisioning/boot-isos/{id}` removes the record and its file, `204 No Content`.
It is refused with `409` while any Server has Boot Media enabled with it; disable Boot Media on
those Servers or switch them to another Boot ISO first. It is also refused while one of its
[mounts](#mounts) is running, or was applied in the last 24 hours and has no Server yet, because the
machine still boots from the file.

## Mounts

A mount puts a Boot ISO on the BMC of a machine that is **not a Server yet**, so that it boots into
the provisioner's enrollment on a network whose DHCP is not the provisioner's. A Server uses its Boot
Media instead. swallow does not know the machine's BMC, so the request carries it.

`POST /api/v1/provisioning/boot-isos/{id}/mounts`

```json
{ "bmcAddress": "10.140.168.231", "username": "admin", "password": "…", "restartRunning": false }
```

| Field | Required | Meaning |
| --- | --- | --- |
| `bmcAddress` | Yes | A host, `host:port`, or `https://host[:port]`. The Redfish service is always reached over HTTPS. |
| `username`, `password` | Yes | A BMC account that may use virtual media, boot settings, and power. It is kept in the API process's memory until the mount ends, and is never stored, logged, or returned. |
| `restartRunning` | No | Restart a machine that is not off. Default `false`: such a machine fails with `host_running` and is not changed. |

One request takes one BMC; a client mounts on several with several requests. The response is
`202 Accepted` with the mount, which continues in the background:

```json
{
  "id": "0d6c…",
  "isoId": "6b3f0c1e-4f7a-4f53-9d2a-2a7f1d0c9e11",
  "bmcAddress": "10.140.168.231",
  "status": "running",
  "phase": "settling",
  "phaseStartedAt": "2027-01-02T02:01:10Z",
  "phaseEndsAt": "2027-01-02T02:04:10Z",
  "error": null,
  "startedAt": "2027-01-02T02:00:05Z",
  "appliedAt": null,
  "finishedAt": null,
  "requestedBy": "admin",
  "serverId": null
}
```

`phase` is, in order:

1. `probing` — checks that the BMC supports Boot Media, which machine it belongs to, and whether that
   machine is off. Nothing is changed until this has passed.
2. `mounting`, `settling` — mounts the ISO and waits three minutes to see that the BMC keeps it; both
   are skipped when the BMC already holds this ISO. `phaseEndsAt` is set only while `settling`.
3. `directing`, `verifying` — directs the next boots at the virtual CD and reads both back. `appliedAt`
   is set when this has passed.
4. `restarting` — powers the machine on, or restarts it when it was not off, then checks after
   45 seconds that the BMC still holds the ISO and mounts it again if not.

`status` is `running`, `succeeded`, or `failed`. `succeeded` means that the ISO is mounted and the BMC
accepted the power-on; it does not mean that the machine has enrolled. A failed mount has an `error`:

| `error.code` | Meaning |
| --- | --- |
| `bmc_unreachable` | The BMC's Redfish service did not answer, stayed busy, or rejected the account; or the mount did not finish within nine minutes. |
| `boot_media_unsupported` | The BMC has no virtual CD or boot direction swallow can use, or refused a needed request with `403 Forbidden`. |
| `boot_media_rejected` | The BMC refused the ISO, the boot direction, or the restart. |
| `host_running` | The machine is not off, and `restartRunning` was not set. |
| `server_exists` | The machine is already a Server; use that Server's Boot Media. |
| `interrupted` | The API process stopped during the mount. |
| `internal_error` | swallow could not complete the mount. |

`host_running` and `server_exists` are decided before anything is changed on the BMC. Mounting again is
safe: a step whose result already holds is not repeated. A mount is not resumed after the API process
stops, because the account is gone; one whose process ended without recording it reads as `interrupted`
once it is ten minutes old.

`GET /api/v1/provisioning/boot-isos/{id}/mounts` returns `200 OK` with `{ "items": [ … ] }`, the
Boot ISO's mounts of the last 24 hours, newest first. Clients poll it every few seconds while a mount
runs. Records are removed after 24 hours.

### Recognizing the Server

When the machine appears as a Server, swallow matches it to the mount, sets `serverId`, and enables the
Server's Boot Media with the same Boot ISO (`lastAppliedBy` `enrollment`), so that its hardware
inspection and OS deployments apply the ISO again. The candidates are the mounts applied in the last
24 hours, whatever their `status`, that have no `serverId`, on a Boot ISO of the Server's own
provisioner Integration. The Server must be present and first observed after the mount started.

| Hardware UUID | BMC address | Matched |
| --- | --- | --- |
| The same | Any | Yes |
| Missing on either side | The same host | Yes |
| Different | Any | No |
| Missing on either side | Different, or unknown | No |

UUIDs are compared without regard to case, dashes, or the byte order of their first three fields. The
BMC address is the one in the Server's Power Configuration, compared without its port. When several
mounts match, the one applied last is used and all of them get the `serverId`.

A Server that already has a Boot Media setting, a disabled one included, keeps it; only `serverId` is
set. Enabling this way does not contact the BMC. From then on swallow uses the BMC account the
provisioner holds, not the one given for the mount.

Matching happens before `ensure-boot-media` of an `inspect-hardware` Workflow reads the Server's Boot
Media, so the first automatic inspection already applies the ISO, and periodically (every 30 seconds by
default).

## Errors

| Status | Code | When |
| --- | --- | --- |
| 400 | `validation_error` | Missing or invalid `name`, `integrationId`, or `rackAddress`, or a body that is not valid JSON; the Integration (including the list's `integrationId`) is not a provisioner; on rebuild, the stored `rackAddress` is refused by the current rules; on a mount, `bmcAddress` is not one of its forms, or `username` or `password` is missing. |
| 404 | `not_found` | The Boot ISO, or the `integrationId` (or the list's `siteId`), does not exist. |
| 409 | `conflict` | The name is taken for that Integration; the builder is unavailable on build or rebuild (the message says why); the Boot ISO is in use, by a Server or by a mount (delete); on a mount, the Boot ISO is not served (its file is missing or there is no Boot Media base URL), a mount is already running on the BMC, the BMC belongs to an existing Server, or 32 mounts are already running. |
| 500 | `internal_error` | Building failed; the message carries the packaging tool's summary. A build stores nothing; a rebuild keeps the previous file and record. |

## Compatibility Notes

Added 2026-10-05. It replaces the installation-supplied ISO (`api.bootMedia.isoPath`) and its
fixed route `/boot-media/ipxe/swallow-ipxe.iso`, which are removed. 2026-10-13
(decision 047): additive
`uefiChainUrl`, `grubConfig`, `rebuiltAt`, `rebuiltBy`, and the rebuild route; ISOs built earlier
keep working on BIOS and need a rebuild to boot UEFI firmware through MAAS's UEFI path.

Added 2027-01-01 (decision 047): the mount routes. Deleting a Boot ISO is also refused for a mount that
is running or has no Server yet.

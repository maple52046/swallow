# swallow CLI Usage Manual

This is the usage manual for the `swallow` command-line client (the
`cli` component). It is written for users and external developers who need interactive commands or stable JSON/YAML output for scripts.

The CLI is a conformist HTTP consumer of the `api-server` contract. It covers
the surfaces listed below. It has no commands yet for Managed Software
(including registry credentials and the Docker explorer), the Server Default
User, the provisioner HTTP proxy, or Subnet DNS; use the Dashboard or HTTP API
for those. Planned endpoints are intentionally absent. When a detail here is ambiguous, the source of truth is the
provider contract under
[`../../api-server/docs/development/api-contracts/api-server/`](../../api-server/docs/development/api-contracts/api-server).

## Contents

- [Install and build](#install-and-build)
- [Quick start](#quick-start)
- [Configuration](#configuration)
- [Authentication](#authentication)
- [Global flags](#global-flags)
- [Output formats](#output-formats)
- [Request bodies (`--file`)](#request-bodies---file)
- [Exit codes and errors](#exit-codes-and-errors)
- [Command reference](#command-reference)
- [Recipes](#recipes)

## Install and build

```bash
cd cli
go build -o bin/swallow ./cmd/swallow
# optionally put it on PATH
sudo install -m 0755 bin/swallow /usr/local/bin/swallow
```

`swallow` is the client; the backend service binary is `swallow-api`.
They are different programs built from different components.

## Quick start

```bash
# 1. Log in (writes the endpoint and a session to the profile).
swallow --endpoint https://swallow.example login -u admin --password-stdin < password.txt

# 2. Confirm the session.
swallow auth me

# 3. Read the operational overview.
swallow overview

# 4. List servers as JSON for scripting.
swallow -o json servers list --page-size 100
```

## Configuration

The CLI resolves its connection profile from three layers, lowest priority
first. A higher layer overrides a lower one for that field only:

1. **Profile file** (YAML).
2. **Environment variables** (`SWALLOW_*`).
3. **Command-line flags**.

### Profile file

Default path: `$SWALLOW_CONFIG`, or `<user-config-dir>/swallow/config.yaml`
(on Linux, `~/.config/swallow/config.yaml`). Override per invocation with
`--config <path>`.

```yaml
# ~/.config/swallow/config.yaml
endpoint: https://swallow.example
token: <access-token>          # written by `swallow login`, renewed automatically
tokenExpiresAt: 2026-10-02T03:15:00Z
refreshToken: <refresh-token>  # renews the access token; rotated on every renewal
# apiKey: swk_...              # instead of a session: `swallow login --api-key-stdin`
site: site-abc123              # optional default Site scope
machineToken: <machine-token>  # optional, for discovery endpoints
insecureSkipTls: false         # lab endpoints with self-signed certs only
```

The file is written with owner-only permissions (`0600`) because it holds
credentials. `login`, token renewal, and `logout` update only the credential
fields; other fields are preserved. A profile holds either a session or an API
key: storing one removes the other.

### Environment variables

| Variable | Overrides |
| --- | --- |
| `SWALLOW_CONFIG` | profile file path |
| `SWALLOW_ENDPOINT` | `endpoint` |
| `SWALLOW_TOKEN` | `token` (an access token for this invocation; it is not renewed) |
| `SWALLOW_API_KEY` | `apiKey` (takes precedence over a stored session) |
| `SWALLOW_SITE` | `site` |
| `SWALLOW_MACHINE_TOKEN` | `machineToken` |
| `SWALLOW_INSECURE` | `insecureSkipTls` (`1`/`true` enables) |

## Authentication

The CLI authenticates with one of two credentials.

**A session (username and password).** `login` stores a short-lived access token
and a refresh token. The CLI renews the access token automatically — shortly
before it expires, and once after a `401` — and saves the renewed tokens to the
profile. The session ends after 7 days without use, 30 days after login, or at
`logout` (server defaults); then run `login` again.

```bash
# Prefer --password-stdin so the secret is not in shell history.
swallow --endpoint https://swallow.example login -u admin --password-stdin < password.txt
# Or pass it directly (less safe):
swallow login -u admin -p 'REDACTED'
```

**An API key (scripts and CI).** Create one while signed in with a password, then
use it without a password. A key acts as the user who created it and works until
it expires or is deleted.

```bash
swallow api-keys create --name ci --expires-in 90d --secret-out ./ci.key
swallow login --api-key-stdin < ./ci.key          # store it in the profile
SWALLOW_API_KEY="$(cat ./ci.key)" swallow servers list   # or pass it per run
```

```bash
swallow auth me      # identity, role, and authMethod (session or api_key)
swallow logout       # end the session on the server and remove stored credentials
```

- With both an API key and a session available, the API key is used. An explicit
  `--token` or `--api-key` flag decides for that invocation.
- An API key cannot create other API keys; sign in with a password for that.
- Most endpoints require an **admin** credential.
- Discovery endpoints use **machine authentication**: they accept the
  `--machine-token` (or `machineToken` profile field) and fall back to the
  session token when no machine token is set.

## Global flags

These persistent flags apply to every command:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--config <path>` | see above | profile file path |
| `--endpoint <url>` | from profile | api-server base URL, e.g. `https://swallow.example` |
| `--token <jwt>` | from profile | access token for this invocation (not renewed) |
| `--api-key <swk_…>` | from profile | API key for this invocation (prefer `SWALLOW_API_KEY`) |
| `--site <id>` | from profile | default Site scope for commands that accept `siteId` |
| `--machine-token <tok>` | from profile | machine bearer token for discovery |
| `-o, --output <fmt>` | `table` | `table`, `json`, or `yaml` |
| `--insecure` | `false` | skip TLS certificate verification (lab only) |
| `--request-timeout <dur>` | `60s` | per-request timeout; `0` disables the client deadline |

Any command that accepts a Site scope has its own `--site-id` flag; when omitted,
it falls back to the global `--site` (or the profile `site`).

## Output formats

- `table` (default) — a column table for lists (nested fields are flattened to
  dotted columns such as `provisioning.state`), a key/value table for a single
  object, and a `total` summary for paginated responses. Wide payloads are capped
  to the most useful columns.
- `json` — indented, lossless; use this for scripting and `jq`.
- `yaml` — lossless; convenient for hand editing.

`swallow servers watch` always emits one JSON object per line regardless of
`--output`, because it is a continuous stream.

## Request bodies (`--file`)

Read commands take path and query parameters as flags. Create, update, and
action commands that carry a structured payload accept `-f/--file <path>`, where
`<path>` is a JSON or YAML document (or `-` to read stdin). This keeps the body
aligned with the API contract instead of a fixed flag set.

```bash
# From a YAML file:
swallow sites create -f site.yaml
# From stdin:
echo '{"name":"lab","description":"Lab site"}' | swallow sites create -f -
```

Many common cases also have convenience flags (for example
`swallow provisioning release --server s1 --erase`); use whichever is clearer.

Example body files referenced below live logically with your change; their field
shapes come from the contract for each endpoint.

## Exit codes and errors

- Exit `0` on success, `1` on any error.
- Results go to **stdout**; errors go to **stderr**, so you can redirect them
  independently.
- Server errors are printed from the shared error envelope, for example:
  `Error: conflict (HTTP 409, request req-9): Unlock the Server before deployment.`
  The `requestId` correlates with the server log.

## Command reference

Run `swallow <group> --help` and `swallow <group> <cmd> --help` for the
authoritative flag list. Examples below use placeholder IDs.

### auth / session

```bash
swallow login -u admin --password-stdin < password.txt
swallow login --api-key-stdin < ./ci.key
swallow auth me                                         # role, Pool Memberships, and how you signed in
printf '%s\n%s\n' "$CURRENT" "$NEW" | swallow auth password   # change your own password
swallow logout
```

`auth password` reads the current password and the new one from stdin, one per line, so
neither reaches the shell history. It needs a password session: the server refuses it when
the CLI is signed in with an API key. Other sessions stay signed in.

### api-keys

Your API keys for non-interactive use. See
[api-keys.md](../../api-server/docs/development/api-contracts/api-server/api-keys.md).

```bash
swallow api-keys list                                   # name, prefix, created, expires, last used
swallow api-keys create --name ci [--expires-in 90d] [--secret-out ./ci.key]
swallow api-keys delete <keyId>                         # alias: revoke
```

`create` returns the secret only once. With `--secret-out` it is written to a new
file with mode 0600 (an existing file is never overwritten); without it the secret is
printed. `--expires-in` accepts days (`90d`) or a duration (`12h`); omit it for a key
that never expires. Creating a key requires a password session.

### users

Users who sign in to swallow; admin only. A username is also the person's Linux login on
the Servers of their Pools and cannot be renamed. See
[users.md](../../api-server/docs/development/api-contracts/api-server/users.md).

```bash
swallow users list                                      # username, role, uidNumber
swallow users get <id>
swallow users create --username alice [--role user|admin] --password-stdin < initial.txt
swallow users update <id> --role admin                  # only the given fields change
swallow users update <id> --password-stdin < reset.txt  # reset the password
swallow users delete <id>                               # memberships, keys, and sessions go too
```

The server refuses reserved usernames (system and service accounts), demoting or deleting
the last admin, and deleting yourself.

### access

The installation's access settings, the access audit, and the Directory; admin only. See
[access.md](../../api-server/docs/development/api-contracts/api-server/access.md).

```bash
swallow access settings get                             # adminSudoPasswordless, posixIdStart (read-only)
swallow access settings set --admin-sudo-passwordless=false
swallow access audit [--limit 50]                       # newest first; never carries a password
swallow access directory get                            # hostUrl, baseDn, conditions, counts
swallow access directory sync                           # apply the Directory now
```

### plans

Change Plans of destructive changes. A destructive change is a plan, which the resource's
controller recomputes and applies as a Workflow once it is approved. A command that writes the
change approves its plan with the write when you pass `--approve`, as confirming a dashboard
dialog does; without it the plan waits here until an admin approves it as a whole. See
[change-plans.md](../../api-server/docs/development/api-contracts/api-server/change-plans.md).

```bash
swallow plans list [--resource-kind platform] [--resource-id <id>] [--state pending_approval,approved]
swallow plans get <planId>        # actions, expected effects, blockers, state, and why it waits
swallow plans approve <planId>
swallow plans reject <planId>
swallow plans policy                               # whether a change sent with --approve starts at once
swallow plans policy set --approve-on-submit=false # the safety switch: every plan waits for approval
swallow plans policy set --approve-on-submit=true  # the default again
```

After a write, the command says on stderr what happens to its plan: approved and carried out,
or waiting, with the reason (`submitted without approval`, `the Change Plan policy requires a
separate approval`, or blockers) and the `plans approve` command. A plan with blockers cannot be
approved, and a plan expires 24 hours after it was computed by default. If the spec changes
again before the plan is applied, the plan becomes `superseded` and the change needs a new one;
if the observed state changes what an approved plan would do, a new plan waits for approval.
The policy applies to the changes sent after it is set; plans already proposed keep their
state.

### overview

```bash
swallow overview                 # swallow-wide
swallow overview --site-id site1 # scoped to one Site
```

### sites

```bash
swallow sites list
swallow sites get site1
swallow sites create -f site.yaml           # body: { name, description }
swallow sites update site1 -f patch.yaml
swallow sites delete site1

# Site Ansible automation
swallow sites automation get site1
swallow sites automation set site1 -f automation.yaml
swallow sites automation credential set site1 -f credential.yaml
```

`automation.yaml` (see [site-automation.md](../../api-server/docs/development/api-contracts/api-server/site-automation.md)):

```yaml
enabled: true
sshUser: ubuntu
sshPort: 22
knownHosts: "host ssh-ed25519 AAAA..."
playbookMappings:
  deploy-kubernetes: deploy-kubernetes
```

`sshUser` is optional: automation first logs in as each Server's OS Image default user
and falls back to `sshUser` only when the image has none.

`credential.yaml` holds only the optional `becomePassword` and replaces the Site's whole
credential (`{}` clears it). Automation always logs in with the installation's Deployment
Key; a body with `sshPrivateKey` is refused with `validation_error`. To use another key, replace
the Deployment Key with `swallow ssh-keys deployment replace --private-key-file <path>`. The
`credentialSource` field of
`sites automation get` reports `deploymentKey` once that key exists.

```yaml
becomePassword: REDACTED
```

### integrations

```bash
swallow integrations list --kind provisioner
swallow integrations get int1
swallow integrations create -f integration.yaml
swallow integrations update int1 -f patch.yaml
swallow integrations credential set int1 -f credential.yaml
swallow integrations delete int1

# Server Enrollment for hosts that keep their OS (prints the provisioner's API key)
swallow integrations enroll-bundle int1
swallow integrations enroll-bundle int1 --swallow-url https://swallow.example.com
```

`enroll-bundle` returns a one-line `command` to run on the host. It downloads the
enrollment script and the swallow CLI from the address in `--swallow-url`
(default: the configured endpoint), so the host must reach swallow at it.

`settings.autoInspect: "false"` on a provisioner turns automatic hardware
inspection of newly enrolled Servers off; absent means on.

`integration.yaml` (kind is `provisioner`, `metrics`, or `repository`; `platform` is rejected):

```yaml
siteId: site1
kind: provisioner
providerKind: maas
name: lab-maas
endpoint: https://maas.lab:5240/MAAS
settings: {}
credential:
  apiKey: "REDACTED-MAAS-API-KEY"
```

A `repository` Integration is the Site's Local Repository, which deployments fetch artifacts from
once the Site chooses its cache or offline mode; a Site has at most one. `endpoint` is where swallow calls the provider's API,
`settings.contentOrigin` (required) is where the Site's Servers read content, and the credential is
the provider's admin password:

```yaml
siteId: site1
kind: repository
providerKind: pulp
name: local-repository
endpoint: http://pulp-web:8080
settings:
  contentOrigin: http://10.170.168.20:8080
credential: "REDACTED-PULP-ADMIN-PASSWORD"
```

The CLI has no command for the Local Repository itself yet (its content, sync state, the Site's
sources, and whether deployments use it); use the Dashboard or the HTTP API.

### servers

```bash
# List with filters and pagination
swallow servers list --site-id site1 --provisioning-state deployed --page-size 100
swallow servers list --keyword gpu-42 --include-absent

swallow servers get srv1
swallow servers watch --site-id site1      # SSE; JSON lines; Ctrl-C to stop

swallow servers refresh srv1
swallow servers delete srv1
swallow servers provisioner-detail srv1
swallow servers events srv1 --limit 50
swallow servers power-state srv1
swallow servers provisioning-tasks srv1

# Provider-backed lifecycle actions (no body):
swallow servers power-on srv1
swallow servers power-off srv1
swallow servers inspect srv1              # inspect-hardware Workflow, or retry the one waiting for attention (MAAS: commission)
swallow servers test srv1
swallow servers abort srv1
swallow servers override-failed-testing srv1
swallow servers lock srv1
swallow servers unlock srv1
swallow servers mark-broken srv1
swallow servers mark-fixed srv1
swallow servers rescue-mode srv1
swallow servers exit-rescue-mode srv1

# Power Configuration: the provisioner's power driver and parameters, written through to it and
# kept only if the provisioner can then read the power through it (otherwise the previous one stays).
# The password is write-only; without a password flag it is kept for an unchanged driver.
swallow servers power-configuration get srv1
swallow servers power-configuration set srv1 --driver virsh \
  --address qemu+ssh://maas@hv-01.example/system --power-id simple-pig   # libvirt VM
printf '%s' "$BMC_PASSWORD" | swallow servers power-configuration set srv2 \
  --driver ipmi --address 10.0.0.5 --username maas --password-stdin      # BMC
swallow servers power-configuration set srv2 --driver ipmi --address 10.0.0.5 --clear-password
swallow servers power-configuration set srv1 -f power.yaml               # { driver, address, powerId, username, password }

# Network configuration
swallow servers network get srv1
swallow servers network add-link srv1 <interfaceId> -f link.yaml
swallow servers network update-link srv1 <interfaceId> <linkId> -f link.yaml
swallow servers network delete-link srv1 <interfaceId> <linkId>

# Placement (Zone/Pool) — flags or --file; a Platform's Server changes Pool only with its Platform
# (swallow platforms set-pool), so --pool and --clear-pool are refused for it
swallow servers placement srv1 --zone zone1 --pool pool1
swallow servers placement srv1 --clear-zone --clear-pool   # provisioner's default zone; out of every Pool (admins only)
swallow servers placement srv1 -f placement.yaml   # { zoneId, poolId }

# Boot Media: the Server boots a Boot ISO of its own provisioner first. The method follows its
# Power Configuration: redfish (the BMC mounts it) or libvirt (the hypervisor puts it on the VM's CD-ROM)
swallow servers boot-media get srv1 [--live]       # --live also reads the BMC or hypervisor (takes seconds)
swallow servers boot-media enable srv1 --iso iso1  # preflight; waits up to 8 minutes
swallow servers boot-media enable srv1 --iso iso2  # on an enabled Server: switch Boot ISO
swallow servers boot-media disable srv1            # the chosen Boot ISO is kept
swallow servers redfish-probe srv1                 # re-probe the method (BMC Redfish, or libvirt hypervisor)

# Virtual machines (libvirt): a hypervisor is a deployed swallow Server, reached with the Deployment Key
swallow servers virtual-machines list hv1 [--account ubuntu]   # domains, state, MACs, existing Server
swallow servers virtual-machines enroll hv1 lab-vm-1 lab-vm-2 --integration int1 \
  [--boot-iso iso1] [--account ubuntu] [--power-off-running]   # 202 { workflowId }
swallow servers vms enroll hv1 -f vm-enrollment.yaml           # { integrationId, hypervisorServerId, domains, ... }
```

`servers virtual-machines enroll` names libvirt domains, never MAC addresses: swallow
reads those from the hypervisor. It starts an `enroll-virtual-machines` Workflow with
one Task per domain, run in parallel: the domain must be shut off (or
`--power-off-running` stops it), the provisioner's SSH key is authorized on the
hypervisor account, `--boot-iso` puts the Boot ISO on the domain's CD-ROM first, and
the domain is registered with the `virsh` power driver **without commissioning**.
Automatic hardware inspection then takes each new Server to `ready`. Follow it with
`swallow workflows get <workflowId>`; a Task waiting for attention says what to fix,
then `swallow workflows task retry <workflowId> <taskId>` resumes it.

`link.yaml`: `{ mode: static, subnetId: "11", ipAddress: "192.0.2.20", defaultGateway: true }`
(`mode` is `dhcp | static | link_only`; `ipAddress` required only for `static`).

`servers enroll` runs **on the host being enrolled**, as root, and never calls the
swallow API: it registers the host with the provisioner while the host keeps its
OS, and the Server appears as `deployed` after the next sync. Usually the enrollment
command from `integrations enroll-bundle` or the Dashboard's **Add servers**
downloads the CLI and runs it for you. Its `--endpoint` and `--token` are the
provisioner's, not swallow's.

```bash
sudo swallow servers enroll --provisioner=maas \
  --endpoint http://10.0.0.5:5240/MAAS --token '<MAAS API key>' [--hostname db-03] [--configure-bmc]
# SWALLOW_ENROLL_TOKEN keeps the key out of shell history

# A host enrolled before: report its hardware again under its Machine (the system ID is its
# Provider machine ID), for example to repair a missing address; add --configure-bmc for its BMC
sudo swallow servers enroll --provisioner=maas \
  --endpoint http://10.0.0.5:5240/MAAS --token '<MAAS API key>' --system-id 4y3h7p [--configure-bmc]
```

For MAAS it downloads `maas-run-scripts` from the endpoint, runs
`register-machine` and `report-results`, and deletes what it downloaded. The host
needs `python3`. The Server's address in swallow comes from the addresses MAAS
links to the Machine's interfaces, and MAAS can process a first report without
linking the host's; so after reporting, the CLI checks that MAAS recorded the
address this host reaches MAAS from, reports once more if it did not, and prints a
warning naming the Machine if it still did not. With `--system-id` it skips
registration for a host already registered as that Machine (which must share a
MAC address with the host, or, when MAAS recorded no interfaces for it, the
hostname), reports its hardware again under it with the same check, and with
`--configure-bmc` then sets up the BMC.

MAAS registers the host **without a power driver**, so swallow
cannot switch or read its power until you set its Power Configuration
(`servers power-configuration set`, or the power button on the Dashboard's Server
list) or enroll with `--configure-bmc`.

`--configure-bmc` sets up the BMC from the host itself, over the local IPMI
interface. It needs `ipmitool` and `/dev/ipmi0` already on the host and installs
nothing. It creates or reuses one IPMI user (MAAS's `maas_auto_ipmi_user`, `maas`
by default) with a random password, records the BMC as the Machine's `ipmi` power
driver in MAAS, and checks that MAAS reads the power through it; when MAAS cannot,
it restores the previous driver and leaves the IPMI user on the BMC. It never
switches power, never changes the BMC's network, and refuses a BMC without an IP
address or a MAAS that sets a K_g key. The password goes from the host to MAAS
only; swallow never sees it. Running it again on a Machine MAAS already powers
changes nothing.

### provisioning

```bash
# OS images
swallow provisioning images list --integration int1
swallow provisioning images upload --integration int1 --name "Ubuntu ROCm" \
  --architecture amd64 --content ./ubuntu-rocm.tgz [--title "..."] [--filetype tgz] [--base-image rhel/10] \
  [--default-user cloud-user]
# --base-image names the OS a non-Ubuntu image follows (e.g. rhel/10); without it MAAS installs it as Ubuntu
swallow provisioning images delete --integration int1 --image custom/ubuntu-rocm --architecture amd64
swallow provisioning images metadata set --integration int1 --image ubuntu/jammy --architecture amd64 -f metadata.yaml
swallow provisioning images metadata clear --integration int1 --image ubuntu/jammy --architecture amd64

# Deployment templates
swallow provisioning templates list --site-id site1             # only your Pools' templates; every one for an admin
swallow provisioning templates get tmpl1
swallow provisioning templates create -f template.yaml          # needs poolId: a Pool you own (any Pool for an admin)
swallow provisioning templates update tmpl1 -f patch.yaml       # an owner of the template's Pool; poolId (move) is admin-only
swallow provisioning templates delete tmpl1                    # refused while a platform node group uses it
swallow provisioning templates minimum-hardware set tmpl1 --cpu-cores 32 --gpu-model MI300X --gpu-count 8
swallow provisioning templates minimum-hardware clear tmpl1
swallow provisioning templates user-data set tmpl1 --from ./cloud-init.yaml   # raw file -> { userData }
swallow provisioning templates user-data set tmpl1 -f userdata.json           # JSON body { userData }
swallow provisioning templates user-data clear tmpl1

# Boot ISOs: iPXE ISOs that take a DHCP lease from the site network and chain to a
# provisioner's MAAS rack (iPXE to ipxe.cfg on BIOS, GRUB to grub/grub.cfg-<mac> on UEFI, port 5248 by default);
# built in seconds. Rebuilding one in place is a Dashboard/API action (no CLI command yet).
swallow provisioning boot-isos list --site-id site1            # also says whether this install can build
swallow provisioning boot-isos create --integration int1 --name south-rack --rack 10.0.0.2
swallow provisioning boot-isos get iso1                        # includes the rendered iPXE script
swallow provisioning boot-isos delete iso1                     # refused while a Server's Boot Media uses it

# Server tags
swallow provisioning tags list --site-id site1
swallow provisioning tags edit --server srv1 --server srv2 --add rack-a --remove decommission
# The edit writes the Servers' spec; the provisioner follows shortly. `servers get srv1` shows the
# conditions: realized=true once MAAS carries the tags. A tag changed in the MAAS UI is put back
# at the next periodic resync (10 minutes by default).
swallow provisioning tags edit -f tags.yaml
# `list` marks automatic tags (editable=false), which MAAS applies itself, such as `virtual` on VMs.
# They are never put back or removed as drift. `--remove` on one takes it off the machines at once;
# MAAS may add it again later. One computed from a rule (removable=false) can only be deleted.
swallow provisioning tags edit --server srv1 --remove virtual
# Delete or rename a tag across the Site: every Server that carries it changes, then the provisioner.
# Renaming to an existing tag merges the two.
swallow provisioning tags delete legacy --site-id site1
swallow provisioning tags rename rack_a rack-a --site-id site1

# Durable operations (canonical endpoints)
swallow provisioning preflight --server srv1 --server srv2
swallow provisioning deploy -f deploy.yaml
swallow provisioning release --server srv1 --erase --secure-erase --comment "retire"
swallow provisioning recover --server srv1 --unbind-static-ips
swallow provisioning release --server srv1 --cancel-active-workflows   # cancel the Workflows holding srv1 first
swallow provisioning verify-image -f verify.yaml

# Network inspection and tasks
swallow provisioning networks inspect --server srv1
swallow provisioning tasks get task1
swallow provisioning tasks retry task1
```

A Server that a Platform claims (its `platformClaim`) cannot be released directly, and a deployed
one cannot be recovered, even with `--cancel-active-workflows`; nor can `swallow servers delete`
delete it. The CLI names the Platform and the next step: release a Platform's Servers through
`swallow platforms delete <platformId> --release-servers`. A claimed Server can be deleted once
that uninstall succeeds or the Platform's record is deleted
(`swallow platforms delete <platformId> --record-only`).

`metadata.yaml`: `{ name: "Golden Ubuntu", osSystem: "Ubuntu LTS", release: "22.04", tags: ["gpu","ml"], defaultUser: "ubuntu" }`

`metadata set` replaces the whole metadata, so include every value you want to keep.
`defaultUser` is the login user automation uses on Servers deployed with the image
(`images list` shows the effective `defaultUser`, including swallow's built-in for
synced Ubuntu, CentOS, and RHEL images).

`deploy.yaml` (see [provisioning.md](../../api-server/docs/development/api-contracts/api-server/provisioning.md)):

```yaml
serverIds: [srv1, srv2]
templateId: tmpl1        # or omit and provide settings.imageId
settings:
  imageId: ubuntu/noble
  deployTarget: disk     # disk | ram
userData:
  mode: inherit          # inherit | replace | omit
network:
  mode: automatic        # automatic | dhcp | static
```

`template.yaml` (the template is owned by `poolId`: its members deploy with it, its owners change it;
`createdBy` is recorded from your account):

```yaml
integrationId: int1
poolId: pool1
name: gpu-compute
imageId: ubuntu/noble
deployTarget: disk
network:
  mode: automatic
```

`verify.yaml`:

```yaml
integrationId: int1
imageId: custom/rocky-10.2
architecture: amd64
deployTarget: ram
serverId: srv1
keepServer: false
```

### ssh-keys

The Deployment Key (system-owned; swallow logs in to Servers with it) and your own
Access Keys (public key only). swallow registers every key in each key-capable
provisioner (MAAS), so Servers deployed afterwards authorize it. See
[ssh-keys.md](../../api-server/docs/development/api-contracts/api-server/ssh-keys.md).

```bash
swallow ssh-keys list                                   # Deployment Key + your Access Keys
swallow ssh-keys get <keyId>                            # one key with its provisioner sync status
swallow ssh-keys import --name laptop --public-key-file ~/.ssh/id_ed25519.pub
swallow ssh-keys generate --name jumpbox --private-key-out ~/.ssh/id_ed25519_jumpbox
swallow ssh-keys delete <keyId>
swallow ssh-keys sync                                   # request an immediate provisioner sync

swallow ssh-keys deployment show
swallow ssh-keys deployment regenerate
swallow ssh-keys deployment replace --private-key-file ./deploy_key [--name ops-deploy]
```

`generate` returns the private key only once. With `--private-key-out` it is written to
a new file with mode 0600 (an existing file is never overwritten); without it the
private key is printed. Regenerating or replacing the Deployment Key does not change
Servers deployed earlier: they authorize only the previous key.

### infrastructure (Zones and Pools)

```bash
swallow infrastructure zones list --site-id site1
swallow infrastructure zones get zone1
swallow infrastructure zones create -f zone.yaml      # { siteId, name, description }
swallow infrastructure zones update zone1 -f patch.yaml
swallow infrastructure zones delete zone1

# pools belong to the whole installation (no Site), with the same commands otherwise:
swallow infrastructure pools list
swallow infrastructure pools create -f pool.yaml      # { name, description }

# Pool members and sudo defaults (members read; owners and admins change)
swallow infrastructure pools members list pool1
swallow infrastructure pools members add pool1 --username bob [--role member|owner] \
  [--sudo inherit|on|off] [--sudo-passwordless inherit|on|off]
swallow infrastructure pools members update pool1 <userId> --sudo on
swallow infrastructure pools members remove pool1 <userId>
swallow infrastructure pools access-policy get pool1
swallow infrastructure pools access-policy set pool1 --member-sudo=false --sudo-passwordless=false
```

A Zone is realized in its Site's provisioner; a Pool exists only in Swallow, may hold Servers of any
Site, and placing a Server in it changes nothing in the provisioner.
Members log in to the Pool's Servers with their SSH keys. `members list` shows each sudo value
with its effective result and where it came from (`role`, `pool`, or `member`); an owner always
has sudo. See [pool-access.md](../../api-server/docs/development/api-contracts/api-server/pool-access.md).

### platforms

```bash
swallow platforms list --site-id site1
swallow platforms get plat1
swallow platforms create -f platform-k8s.yaml --approve   # the install starts at once
swallow platforms create -f platform-k8s.yaml        # the install waits: swallow plans approve <planId>
swallow platforms set-spec plat1 -f spec-change.yaml  # { generation, spec }; a new member converges at once
swallow platforms update plat1 -f patch.yaml          # name, gpuStackOwner, monitoringLinks
swallow platforms delete plat1 --approve              # uninstalls the platform software now
swallow platforms delete plat1 --approve --release-servers --erase   # the uninstall also releases the members
swallow platforms delete plat1 --cancel-active-workflows   # also cancel a failed or running deployment holding the servers
swallow platforms delete plat1 --record-only          # delete only the record; the hosts are left as they are
swallow platforms set-pool plat1 --pool pool1         # move the platform with all its Servers to another Pool (admins)
swallow platforms set-pool plat1 --clear-pool         # take all its Servers out of every Pool (admins only then)
swallow platforms sync plat1
swallow platforms sync-all
swallow platforms slurm plat1                         # live Slurm cluster state
swallow platforms slurm-requirements get
swallow platforms slurm-requirements set -f slurm-req.yaml
swallow platforms gpu-operator releases                       # AMD GPU Operator versions Swallow ships
swallow platforms gpu-operator set plat1 -f gpu-operator.yaml --approve  # install or change the operator
swallow platforms gpu-operator uninstall plat1 --approve                 # remove it; the platform keeps running
swallow platforms node-problem-detector enable plat1              # report node problems as node conditions
swallow platforms node-problem-detector enable plat1 --npd-rules-file rules.yaml   # replace its custom rules
swallow platforms node-problem-detector disable plat1 --approve   # remove it and the conditions it set
swallow platforms hardware-counters enable plat1      # turn on Omnistat's GPU hardware counters (today VALUBusy)
swallow platforms hardware-counters disable plat1     # every compute node runs Omnistat without the counters
# Slurm compute scaling: node groups install from a Deployment Template, partitions schedule over groups
swallow platforms groups list plat1
swallow platforms groups add plat1 --name mi300x --template tmpl1 --expected-gpus 8 --partition main
swallow platforms groups set plat1 mi300x --clear-template          # new nodes use the platform's default
swallow platforms nodes add plat1 --group mi300x --server srv5 --server srv6
swallow platforms nodes add plat1 --group mi300x --server srv7 --interface srv7=nic-2 --ip srv7=10.0.0.57  # its own network
swallow platforms nodes remove plat1 --server srv6 --drain-timeout 30m --force --release --approve
swallow platforms nodes rescan plat1 srv5                           # re-detect a node's GPUs after a failure
swallow platforms partitions list plat1                             # the spec's partitions (live: `platforms slurm`)
swallow platforms partitions add plat1 --name long --group mi300x --max-time 7-00:00:00
swallow platforms partitions set plat1 long --default
swallow platforms partitions remove plat1 main --approve            # refused while it still has jobs
```

A Slurm platform grows and shrinks by node group (decision 083). Every member is in a group of one
role; only `compute` groups grow or shrink, and adding or removing a controller or login node is
refused. `nodes add` installs each new Server from its group's Deployment Template (a Server already
deployed keeps its OS) and validates only the new nodes, while the others keep running their jobs; a
Server below the template's minimum hardware is refused, naming what it lacks. `nodes remove` answers
with a Change Plan: the nodes are drained, their jobs waited for up to `--drain-timeout` (cancelled at
the timeout with `--force`, otherwise the removal stops with the node drained), the cluster is
reconfigured without them, and they are cleaned up and, with `--release`, released. Running
`nodes remove` again for a node whose removal stopped writes its removal with the new flags (for
example `--force`) and answers with a new Change Plan, whose Workflow removes the node with them. A node whose
machine failed is removed with `--force`: it is drained from the controller by its stored name, set
DOWN when its jobs cannot end, and its cleanup is skipped with a warning when it cannot be reached.
`nodes add --interface <serverId>=<interfaceId>` and `--ip <serverId>=<address>` (static templates)
override a new node's network on a platform whose members Swallow installs. Partitions are
scheduling queues over compute groups, with exactly one default; changing them, or the groups, reconfigures
Slurm in place without redeploying any node. `nodes rescan` detects only that node again, reconfigures
the controllers, and validates that node. A partition removal blocked by its jobs is not proposed again by itself: once they end, run
`partitions remove` again. These commands read the platform, change its spec, and write it back at the generation they
read; a warning the API answers (for example a node with fewer GPUs than its group expects, which is
scheduled last instead of refused) is printed on stderr.

A platform is written as a spec: its members with their roles, the type's settings, and how members
get an operating system. Creating a platform and destructive changes (changing or removing the GPU
Operator, deleting the platform) answer with a Change Plan. With `--approve` the plan is approved
with the write and the change starts at once, unless the Change Plan policy requires a separate
approval (`swallow plans policy`); without it nothing changes until `swallow plans approve`
approves it. Adding a member, and turning a Slurm platform's hardware counters on or off,
converge at once.

`platforms set-pool` moves every Server of the platform (its members and the Servers it still
claims) to one Pool in a single write, keeping their Zones; access follows at once, and the hosts and
the platform are not changed. It is the only way a platform's Server changes Pool. See
[platforms.md](../../api-server/docs/development/api-contracts/api-server/platforms.md#move-a-platform-to-another-pool).

`platforms delete` uninstalls any platform whose deployment started, even one still deploying
(add `--cancel-active-workflows`) or whose deployment failed; only a platform whose install never
started is deleted at once. Running it again on a platform whose uninstall waits returns the same
Change Plan when the flags are the same (`--approve` approves it) and proposes a new one when they
differ. After the plan was rejected or expired, or the uninstall failed, running it again proposes
the uninstall again; while the uninstall runs it changes nothing. `platform-k8s.yaml` (see
[platforms.md](../../api-server/docs/development/api-contracts/api-server/platforms.md)):

```yaml
siteId: site1
name: lab-k0s
type: kubernetes
spec:
  members:
    - { serverId: srva, roles: [control-plane, workloads] }
    - { serverId: srvb, roles: [worker] }
  settings:
    k0sVersion: v1.36.3+k0s.2
```

`spec-change.yaml` adds a worker to it; `generation` is the one `swallow platforms get` shows:

```yaml
generation: 1
spec:
  members:
    - { serverId: srva, roles: [control-plane, workloads] }
    - { serverId: srvb, roles: [worker] }
    - { serverId: srvc, roles: [worker] }
  settings:
    k0sVersion: v1.36.3+k0s.2
```

To install the AMD GPU Operator with the platform, add `gpuOperator` to the settings.
`gpuStackOwner` is then derived and can be left out. This `platform-k8s-gpu.yaml` is the file
of a lab run: three Servers get a fresh OS with Automatic addressing on their boot interface
(`mode: dhcp` instead lets the site DHCP server assign the addresses on a subnet whose DHCP the
provisioner does not serve), all are control
plane and workload nodes, and the operator runs in Device Plugin mode on every node its Node
Feature Discovery marks as an AMD GPU node. `apiVipPrefix` may be left out: it then takes the
prefix of the control plane's subnet (here `/23`), the only prefix the deploy accepts.

```yaml
siteId: site1
name: gpu-run3
type: kubernetes
spec:
  members:
    - { serverId: srva, roles: [control-plane, workloads] }
    - { serverId: srvb, roles: [control-plane, workloads] }
    - { serverId: srvc, roles: [control-plane, workloads] }
  settings:
    k0sVersion: v1.36.3+k0s.2
    podCidr: 172.21.0.0/20
    serviceCidr: 172.21.22.0/24
    apiVip: 10.140.168.13
    apiVipPrefix: 23
    gpuOperator:
      enabled: true
      allocationMode: device-plugin   # or dra (Kubernetes 1.34 or later)
  machinePreparation:
    mode: provision_os
    settings:
      imageId: ubuntu-24.04-rocm-10.0.0-gfx942-rdc-clock-index-fix-amdgpu31.50-maasga146-20261015
      deployTarget: disk
    network:
      mode: automatic
      assignments:   # each Server's boot interface and subnet, from `swallow servers get`
        - { serverId: srva, interfaceId: "131", subnetId: "1" }
        - { serverId: srvb, interfaceId: "132", subnetId: "1" }
        - { serverId: srvc, interfaceId: "133", subnetId: "1" }
```

Unless the settings say `monitoringDashboards: false`, a Kubernetes platform also gets its own
read-only Grafana in the cluster, at node port `30300` of every workload node, which reads the Site
Prometheus through swallow and shows only this platform's Servers; the platform gets the
Monitoring Link `Platform Grafana`. With `gpuOperator.metricsExporter: true` the operator's Device
Metrics Exporter runs on each GPU node's host network at port `5001`, where the Site Prometheus
collects it, and the Grafana adds its GPU dashboards.

With `nodeProblemDetector: true` (default off; it needs no GPU) the Node Problem Detector runs on
every node and reports kernel and filesystem problems, such as a kernel deadlock or a read-only
filesystem, as node conditions. A node that already reports a problem does not fail the deploy;
the `install-node-problem-detector` Task lists it. On a deployed platform,
`swallow platforms node-problem-detector enable <platformId>` turns it on at once, and `disable`
proposes a Change Plan that removes it and the node conditions it set (`--approve` approves it with
the write). Both keep the detector's custom rules.

After each membership sync, the detector's conditions on a node (only its own, not the kubelet's or
k0s's) appear on its Server as
`status.membership.conditions`: `swallow servers list --platform <platformId> -o yaml` (or
`swallow servers get <serverId>`) shows them. A detector condition is `false` when its problem is
absent and `true` when it is present; the conditions change neither the member's state nor the
Server's health.

Custom rules are checks of your own that the detector runs next to its built-in ones, each setting
node conditions of its own (the platforms contract's `nodeProblemDetector.customMonitors`).
`enable --npd-rules-file rules.yaml` replaces them with the file's list; `[]` removes them. While
the detector runs, the change deploys it again without a Change Plan: its pods restart and nodes
keep running. A script rule's scripts run as root in a privileged container on the nodes, so only
an owner of the platform's Pool or an admin may change the rules; rules edited in the cluster are
replaced by the next deploy:

```yaml
- name: nic-link
  kind: custom-plugin        # or system-log, which matches kmsg, journald, or file lines
  target: all                # or gpu: only the nodes the GPU Operator's AMD GPU checks cover
  config:                    # the detector's monitor configuration
    plugin: custom
    pluginConfig: {invoke_interval: 30s, timeout: 10s}
    source: nic-link-monitor
    conditions: [{type: NicLinkDown, reason: NicLinkUp, message: The NIC link is up}]
    rules: [{type: permanent, condition: NicLinkDown, reason: NicLinkDown, path: /custom-config/check-nic.sh}]
  scripts:                   # mounted executable at /custom-config/<name>
    - name: check-nic.sh
      content: |
        #!/bin/sh
        ip link show eth0 | grep -q "state UP"
```

With the detector and `gpuOperator.metricsExporter` both on, the GPU Operator's Auto Node
Remediation is on unless `gpuOperator.autoNodeRemediation: false`: when a node's AMD GPU checks
report a problem, the operator taints and drains the node, reboots it (not on a platform that runs
from RAM), and tests its GPUs, on its own and outside swallow's workflows. It stays off on a node
that uses an SR-IOV virtual function. Turning it on or off is a Change Plan, so an `enable` that
turns it on proposes one too, and `--approve` approves it with the write.
`swallow platforms get <platformId> -o yaml` shows the last run's outcome as
`gpuOperator.autoNodeRemediationOutcome`: `active: true`, or `active: false` with the Servers whose
virtual functions kept it off in `virtualFunctionServerIds`.

`gpuOperator.remediationMappings` in `gpu-operator.yaml` changes how the operator repairs a node
condition, or makes it repair one more, such as a custom rule's: each mapping names its
`nodeCondition` and may set `skipRebootStep`, `physicalActionNeeded`, `notifyRemediationMessage`,
`recoveryPolicy`, and `validationTestsProfile` (platforms.md "Remediation Mappings"). A
`gpu-operator set` file without the field, and `gpu-operator uninstall`, keep the stored mappings;
`remediationMappings: []` removes them. Changing them while remediation runs proposes a Change Plan.

The run then followed the deployment, switched the operator, removed it, and released the
Servers:

```bash
swallow platforms gpu-operator releases
swallow platforms create -f platform-k8s-gpu.yaml --approve   # prints the platform and its approved plan
swallow platforms get <platformId>                            # status.realizingWorkflowId names the build
swallow workflows get <workflowId>
swallow platforms gpu-operator set <platformId> -f gpu-operator.yaml --approve   # the change starts at once
swallow platforms gpu-operator uninstall <platformId> --approve   # the platform stays active
swallow platforms delete <platformId> --release-servers --approve # releases the Servers instead of uninstalling the software
```

Each `--approve` write carries its change out at once; the record is deleted once the uninstall
succeeds. With the safety switch on (`swallow plans policy set --approve-on-submit=false`) every
one of them waits instead, and `swallow plans approve <planId>` starts it.

`gpu-operator.yaml` changes the operator of a deployed platform; omitted fields take the
contract defaults (the default release, `single` resource naming, the node labeller on, the
Device Metrics Exporter off, Auto Node Remediation on wherever it applies). No file names nodes: the operator manages every node its Node
Feature Discovery marks as an AMD GPU node. Switching the allocation mode is refused while a Pod
still uses an AMD GPU. Follow the change with
`swallow workflows get <workflowId>`, or read `gpuOperator.state` with `swallow platforms get`:

```yaml
enabled: true
allocationMode: dra
draDriverVersion: v1.0.1
```

`slurm-req.yaml`: `{ minimumResources: { cpuCores: 4, memoryMiB: 24576, storageGB: 80 } }`
(send `{ minimumResources: null }` to disable).

A Slurm deploy schedules the AMD GPUs of its compute nodes as GRES on its own
(`--gres=gpu:N`). The GRES type is the GPU architecture (for example `gfx942`) unless
`slurm.gpuGresType` names one. Every GPU must pass a HIP allocation probe, directly and through
Slurm, or the node is drained and the deploy fails. Driver module options are derived from each
node's GPU topology (for example `pcie_p2p=0` where the ROCm thunk would corrupt the heap); add
`gpuDriver.moduleOptions` to set or override one. Add `containerRuntime` to install Docker CE or
Podman on every compute and login node for containerized workloads. Unless the settings say
`monitoringDashboards: false`, the primary controller (the first controller) gets the Platform's
own read-only Grafana, which reads the Site Prometheus through swallow and shows only this
platform's Servers, and the platform gets the Monitoring Link `Platform Grafana`. To also install
Omnistat, add `omnistat`: every compute node gets the exporter, which the Site Prometheus scrapes,
and the Grafana gets Omnistat's dashboards. `installMethod: container` (the default) runs Grafana
as a container on the primary controller's runtime (the `containerRuntime` above, else Docker CE);
`native` installs it from Grafana's apt/yum repository instead. `hardwareCounters: true` also
collects the GPU hardware counter `VALUBusy` on each compute node that can (omitted, none); a node
that cannot reports why in `omnistat.hardwareCounters.nodes` and keeps its other metrics. On a
deployed platform, `swallow platforms hardware-counters enable <platformId>` and `disable` turn them
on or off: a `configure-omnistat` workflow reconfigures Omnistat on every compute node while the
platform stays active, and each exporter restarts without stopping running jobs. Follow it with
`swallow workflows get <workflowId>` (the platform's `status.realizingWorkflowId`) and read the
outcome in `omnistat.hardwareCounters` with `swallow platforms get`. This
`platform-slurm-omnistat.yaml` is the file of a lab run:

```yaml
siteId: site1
name: omnistat-slurm-run1
type: slurm
spec:
  members:
    - { serverId: srva, roles: [controller] }
    - { serverId: srvb, roles: [compute] }
    - { serverId: srvc, roles: [compute] }
  settings:
    containerRuntime:
      kind: podman            # or docker-ce; omit for no runtime
    omnistat:
      enabled: true
      installMethod: container   # or native
      hardwareCounters: true     # opted in here: VALUBusy on each compute node that can; omitted is false
    gpuDriver:                   # optional; topology rules already apply pcie_p2p=0 where needed
      moduleOptions: {}
    slurm:
      clusterName: omnistat-run1
      gpuGresType: mi308x_vf     # optional; omit to use the GPU architecture (gfx942)
  machinePreparation:
    mode: provision_os
    settings:
      imageId: ubuntu-24.04-rocm-10.0.0-gfx942-rdc-amdgpu31.50-slurm-26.05.4-maasga146-20261021
      deployTarget: disk     # or ram
    network:
      mode: automatic
      defaultGateway: false
      assignments: []
```

```bash
swallow platforms create -f platform-slurm-omnistat.yaml --approve
swallow workflows get <workflowId>    # ensure-os, configure-slurm, validate-slurm (the acceptance gate), configure-podman, configure-grafana, configure-omnistat
swallow platforms get <platformId>    # containerRuntime, omnistat.state and .hardwareCounters, then the Platform Grafana link in monitoringLinks
```

Instead of Omnistat (never both), `deviceMetricsExporter` installs AMD's Device Metrics Exporter on
every GPU compute node, with the same Grafana and `installMethod`. Jobs
keep sharing nodes, and each job's GPUs are labelled with its job id. After a successful install
`deviceMetricsExporter.gpuIdentity` says whether the exporters tell the GPUs apart: `collapsed`
(for example on MI308X virtual functions) means the metrics flow but per-job GPU attribution is
wrong on at least one node. `slurm.ociContainers: true` sets up native OCI containers
(`srun --container=<bundle>`, bundles at the same path on every node; independent of
`containerRuntime`, which installs a container engine; the deployment provides both as
capabilities and leaves how jobs run to the cluster's users) and `slurm.pmix: true`
installs OpenMPI for `srun --mpi=pmix_v5`:

```yaml
spec:
  members:
    - { serverId: srva, roles: [controller, login] }
    - { serverId: srvb, roles: [compute] }
  settings:
    deviceMetricsExporter:
      enabled: true
      installMethod: native      # or container
    slurm:
      clusterName: dme-run1
      ociContainers: true
      pmix: true
```

```bash
swallow workflows get <workflowId>    # ..., configure-grafana, configure-device-metrics-exporter
swallow platforms get <platformId>    # deviceMetricsExporter.state and .gpuIdentity, ociContainers, pmix
```

#### Kubernetes cluster explorer

```bash
swallow platforms kubernetes summary plat1
swallow platforms kubernetes nodes list plat1
swallow platforms kubernetes nodes cordon plat1 node-1
swallow platforms kubernetes nodes uncordon plat1 node-1

swallow platforms kubernetes namespaces list plat1
swallow platforms kubernetes namespaces create plat1 --name web
swallow platforms kubernetes namespaces delete plat1 web

swallow platforms kubernetes applications list plat1 --namespace web
swallow platforms kubernetes applications get plat1 web Deployment nginx
swallow platforms kubernetes applications scale plat1 web Deployment nginx --replicas 5
swallow platforms kubernetes applications restart plat1 web Deployment nginx
swallow platforms kubernetes applications delete plat1 web Deployment nginx

swallow platforms kubernetes pods list plat1 --namespace web
swallow platforms kubernetes pods logs plat1 web nginx-6d8-abcde --container nginx --tail 200
swallow platforms kubernetes pods delete plat1 web nginx-6d8-abcde

swallow platforms kubernetes services plat1 --namespace web
swallow platforms kubernetes ingresses plat1
swallow platforms kubernetes configmaps plat1
swallow platforms kubernetes secrets plat1        # key names only; values never returned
swallow platforms kubernetes pvcs plat1

swallow platforms kubernetes apply plat1 -f manifest.yaml
swallow platforms kubernetes apply plat1 -f manifest.yaml --dry-run
```

### workflows

```bash
swallow workflows list --active --status running --page-size 50
swallow workflows get wf1
swallow workflows create -f workflow.yaml
swallow workflows cancel wf1
swallow workflows rerun wf1
swallow workflows timeline wf1

swallow workflows task retry wf1 task1
swallow workflows task logs wf1 task1      # text/plain, printed verbatim
swallow workflows task stderr wf1 task1    # text/plain
swallow workflows task events wf1 task1
swallow workflows task artifacts wf1 task1
```

`workflow.yaml`: `{ kind: custom, intent: "verify SSH", targetServerIds: [srv1], playbookName: diagnostic-ping, extraVars: {} }`

### validation

```bash
# The catalog: suites the modules declare (read-only) and script suites. A preview suite whose
# checks may still change carries experimental: true (-o yaml); it runs like any other.
swallow validation suites list
swallow validation suites get host-baseline

# A script suite: any user writes one and becomes its author. It runs on each target as the account
# of the user who starts the run; its exit code is the verdict (0 passed, other failed, past the
# timeout an error). --sudo runs it through the starter's passwordless sudo -n; --starter-level is
# owner (the default: an owner of every target's Pool) or member (any member of it). Every user
# reads the script, and whoever reads a run reads its output; do not put secrets in either.
swallow validation suites create --name "Data mounts" --script-file check-mounts.sh --timeout 120 --starter-level member
# Only the author updates it; --revision applies the update only at the revision you read (409 otherwise).
swallow validation suites update <suiteId> --name "Data mounts" --script-file check-mounts.sh --sudo --revision 3
swallow validation suites revision <suiteId> 2    # one kept revision: script, sha256, and settings
swallow validation suites retire <suiteId>        # the author or an admin

# Runs: a servers suite takes --server (repeat or comma-separate), a platform suite --platform.
# --param values are read as YAML (64 is a number, [a,b] a list); a disruptive suite needs --confirm.
swallow validation runs start --suite host-baseline --server srv1,srv2 --param minCpus=64
swallow validation runs start --suite slurm-acceptance --platform plat1 --wait
# A script suite: pin the revision you reviewed; a start after the suite changed is 409 conflict.
swallow validation runs start --suite <suiteId> --server srv1 --suite-revision 3 --wait
swallow validation runs list --server srv1 --verdict failed
swallow validation runs list --suite <suiteId> --mine --page-size 1   # your latest run of the suite
swallow validation runs get <runId> -o yaml    # every check's verdict on every target; a table shows only the counts
swallow validation runs watch <runId> --interval 10s
swallow validation runs cancel <runId>         # its starter, an owner of every target's Pool, or an admin

# Schedules (admins): the spec is a body, and its suite must be a module suite.
swallow validation schedules create -f nightly.yaml
swallow validation schedules update <scheduleId> -f nightly.yaml
swallow validation schedules list
swallow validation schedules delete <scheduleId>
```

`nightly.yaml`: `{ name: Nightly baseline, suiteId: host-baseline, serverIds: [srv1, srv2], trigger: { kind: cron, cron: "0 2 * * *", timezone: Asia/Taipei } }`
(or `trigger: { kind: after-deployment }` to run after each deployment of the target).

`runs start --wait` and `runs watch` read the run every `--interval` (default 5s) until it ends,
writing a line to stderr when its status or counts change, then print the run. They exit 0 only
when the run completed with verdict `passed`, so a script can gate on them. A deployment's gate run
(for example a Slurm deployment's `slurm-acceptance`) is listed with `--trigger deployment`; it ends
with its deployment and cannot be canceled on its own.

A script suite run is refused before it starts when a target cannot run it as your account:
`403 forbidden` when you may not start the suite there, may not log in there, or have no sudo there
for a `--sudo` suite; `409 conflict` when your sudo there needs a password, when no Directory is
configured, your account has no uid, or the target has no directory client. A target that still
disagrees when the script runs gets an `error` result whose summary starts with a code such as
`[validation_account_missing]`; see the [Validation guide](../../docs/en/guides/validation.md#script-suites).

### monitoring

```bash
swallow monitoring alerts list --severity critical --state firing
swallow monitoring alerts acknowledge <fingerprint> --site-id site1
# Without -f the silence matches the alert's labels; ack.yaml may narrow it, e.g. { matchers: { alertname: GPUHot, server_id: srv1 } }.
swallow monitoring alerts acknowledge <fingerprint> -f ack.yaml --site-id site1
swallow monitoring metrics get --server srv1 --server srv2 --metric cpuUsagePercent
swallow monitoring metrics names

# Usage history: exactly one scope (--server, --pool, --zone, or --platform).
swallow monitoring metrics range --server srv1 --window 6h
swallow monitoring metrics range --pool pool1 --metric cpuUsagePercent --metric networkReceiveBytesPerSecond --window 24h
swallow monitoring metrics range --platform plat1 --mode perServer --metric memoryUsedPercent
swallow monitoring metrics range --zone zone1 --start 2026-10-10T00:00:00Z --end 2026-10-11T00:00:00Z
```

`ack.yaml`: `{ matchers: [...], duration: "2h", comment: "ack by ops" }`

`range` returns one series per metric for the whole scope (`aggregate`, the default) or
one per Server (`--mode perServer`, at most 50 Servers). The server chooses the step
(about 180 points per series); a metric with no data has no series.

### discovery (machine auth)

```bash
# Uses --machine-token if set, otherwise the session token.
swallow discovery prometheus --port 9100
swallow discovery prometheus --port 5000 --tag amd-gpu --site-id site1
swallow --machine-token "$TOKEN" discovery prometheus --provisioning-state all
```

## Recipes

```bash
# Filter server IDs with jq
swallow -o json servers list --provisioning-state failed \
  | jq -r '.items[].id'

# Watch the fleet and pretty-print each change
swallow servers watch --site-id site1 | jq -c '{type, id}'

# Build a deploy body on the fly
jq -n '{serverIds:["srv1"],settings:{imageId:"ubuntu/noble",deployTarget:"disk"}}' \
  | swallow provisioning deploy -f -
```

Servers come from provisioner reconciliation, so there is no `servers create`;
`servers enroll` puts a host into the provisioner's inventory instead.
For scripts, prefer `-o json`, check the process exit code, preserve error
request IDs, pass an explicit `--site-id`, and derive structured body fields
from the
[provider-owned contract](../../api-server/docs/development/api-contracts/api-server/outline.md).

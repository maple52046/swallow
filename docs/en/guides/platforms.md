# Platforms

[繁體中文](../../zh-TW/guides/platforms.md) · [Documentation home](../README.md)

A Platform is a Kubernetes or Slurm runtime deployed by swallow. swallow does
not register arbitrary existing runtimes, and it never treats itself as a
Platform.

![Platform deployment wizard](../../assets/platform-deployment-wizard.png)

## Before deployment

- Target Servers belong to one Site and are `ready` or `deployed`; a `ready`
  Server gets its operating system deployed first (the OS preparation step).
- Server locks and active conflicting Workflows are cleared.
- Site automation, SSH known hosts, credentials, worker, and Ansible executor
  are ready.
- The selected topology meets its minimum resource requirements.
- Required shared state or workload storage is available for the chosen Slurm
  topology.

The wizard revalidates current eligibility when the request is submitted.

Open **Deploy platform** to choose Kubernetes or Slurm from the runtime catalog. The
selection opens a dedicated workspace: Kubernetes and Slurm share Server discovery
and OS-provisioning controls, but keep their own steps, validation, features, and
review. Optional capabilities use Switches; topology and implementation modes remain
explicit radio choices, and Slurm node roles remain independently selectable.

Submitting the wizard creates the Platform and its install as a
[Change Plan](workflows.md#change-plans) approved by you, so the install starts at once and
the wizard opens the new Platform. When the
[safety switch](workflows.md#change-plans) is on, the install waits on **Change Plans**
instead, and the wizard opens that page and says why. Until its install starts the Platform
reads **Planned**; deleting a Platform in that state withdraws the plan, and no host was
changed.

## Clock check

The platform's install step (**Install k0s Platform** or **Install Slurm Platform**)
first examines every node's clock, before it installs anything. It changes nothing;
time is set when an OS is deployed (see
[Time synchronization](os-provisioning.md#time-synchronization)). A node fails the
check when its clock is not synchronized, when the swallow host's NTP service does
not answer it, or when it is more than a second away from that service.

The **Require synchronized clocks** Switch in the Features step is on by default. A
node that fails the check then stops the install step on every node, and the step's
output names it.
Slurm needs this: MUNGE rejects credentials between nodes whose clocks disagree. Turn
the Switch off to report such nodes and continue anyway.


## Kubernetes

Choose a supported topology and assign control-plane and worker roles. The
workspace starts with **Multi-node (non-HA)**; **High availability** needs an odd
number of at least three control planes and an unused API virtual IP. A
standalone deployment is still one Kubernetes Platform. Deployment can also
request ephemeral OS targets when the selected image/provider combination
supports them.

After deployment, the Platform detail provides a live Kubernetes explorer for:

- namespaces and applications;
- pods, logs, and related resources;
- YAML apply;
- node cordon state.

Open the Kubernetes Platform, then use its **Applications**, **Namespaces**, and
**Cluster** tabs:

- **Applications** lists Deployments, DaemonSets, StatefulSets, and bare Pods.
  Filter by namespace; scale Deployments and StatefulSets, restart Deployments,
  DaemonSets, and StatefulSets, read a bounded snapshot of the first Pod's
  logs, or delete a workload. **Apply YAML** supports a server-side dry run
  before applying one or more objects.
- **Namespaces** creates and deletes namespaces. System namespaces are
  identified and cannot be deleted.
- **Cluster** shows version, readiness, schedulable GPU resources, and the
  Server matched to each node. **Cordon** stops new scheduling on a node;
  **Uncordon** makes it schedulable again. Neither action drains existing Pods.

These views query the Kubernetes API live and do not create a durable copy of
in-cluster state in swallow. The Cluster tab also shows the AMD GPUs each node
exposes.

### Cluster credentials

A Kubernetes Platform's deployment records two credentials for its cluster, and
swallow never shows either. Membership sync and every read in these views use a
read-only token, which cannot read Secrets. The changes you make here (cordon,
namespace and workload changes, Pod deletion, and **Apply YAML**, dry run
included) and the Secret list use a separate cluster-admin token, only when an
admin asks for them.

A Platform last deployed before swallow separated the two still has one
cluster-admin token for both reads and writes. Its Overview says so under
**Cluster access**: *Cluster credentials are not separated yet*. The explorer
keeps working. The next deployment Workflow on the Platform that succeeds
narrows that token to read-only and records the separate cluster-admin token.
If a deployment fails after narrowing the token, changes are refused until a
deployment succeeds; reads keep working.

### AMD GPU Operator

The Kubernetes workspace's **Features** step can install the AMD GPU Operator with the
Platform. When a selected workload node has an AMD GPU, **AMD GPU Operator** starts on,
with its **Device Metrics Exporter** on as the Platform's GPU monitoring. Turn it off to
deploy without it. Once you change the switch or any option, your choice stays when you
change the selected Servers later; until then it follows them, and turns off when no workload
node has an AMD GPU. While it is on, it shows its options:

- **Allocation mode**: **Device Plugin** (Pods request `amd.com/gpu`) or **DRA**
  (Pods claim GPUs through a ResourceClaim; Kubernetes 1.34 or later).
- **GPU Operator version** and, for DRA, the **DRA driver version**, from the
  releases swallow has verified.
- **Resource naming** for the Device Plugin, **Node Labeller** (on), and
  **Device Metrics Exporter** (on).

The **Review** step lists the operator's version and allocation mode, its resource naming
(or DRA driver), whether the Node Labeller is on, and its **GPU monitoring**.

You do not pick nodes. The operator's Node Feature Discovery finds every node
with a supported AMD GPU, physical or SR-IOV virtual function, and the operator
manages all of them; a node added to the cluster later is included the next
time you change the operator.

The operator uses the GPU driver that the OS image provides, so choose an image
with the `amdgpu` driver. If the image does not load `amdgpu` at boot (some
Instinct and SR-IOV images blacklist it on purpose), swallow loads it on each
managed node and keeps loading it after every reboot, once SSH is up; Kubernetes
starts after it. The deployment succeeds only when every
managed node exposes its GPUs. The Switch is unavailable, with a textual reason,
when no selected workload node has an AMD GPU.

After deployment, the **AMD GPU Operator** section of the Platform Overview shows
its state and settings and offers **Install**, **Configure**, and **Uninstall**.
**Install** starts from the same options as the workspace, Device Metrics Exporter on;
**Configure** starts from the operator's current settings. Installing starts at once. Configuring or uninstalling a running operator restarts GPU
workloads, so it is a Change Plan; confirming the dialog approves it and the change starts,
unless the safety switch makes it wait on **Change Plans**. Switching between Device
Plugin and DRA, or uninstalling, is refused while a Pod still uses an AMD GPU; stop that
work first. Uninstalling the operator keeps the Platform running. swallow does not take over an operator
that was installed by hand.

With **Device Metrics Exporter** on, the operator runs AMD's exporter on each GPU
node's host network at port 5001, the same port and metric names as every other
Device Metrics Exporter swallow manages. The Site Prometheus collects it, and the
Platform Grafana adds its GPU dashboards. A GPU node that already runs AMD's
standalone exporter package is refused, since both need that port.

### Platform Grafana

The Kubernetes workspace's **Features** step also has the **Platform Grafana**
switch, on by default, CPU-only Platforms included: a read-only Grafana in the
cluster, reached at port 30300 of every workload node (see
[Monitoring](monitoring.md#a-platforms-own-grafana)).

### Node Problem Detector

The **Features** step also has the **Node Problem Detector** switch, off by default.
It needs no GPU, so CPU-only Platforms can use it too. Turned on, the
Kubernetes Node Problem Detector runs on every node, problem nodes included, and
reports kernel and filesystem problems, such as a kernel deadlock or a read-only
filesystem, as node conditions (`KernelDeadlock`, `XfsShutdown`,
`CperHardwareErrorFatal`, `ReadonlyFilesystem`). Anything in the cluster that acts
on node conditions can then see them. The **Review** step lists it under
**Monitoring**.

The deployment checks that the detector runs and reports on every node. A node
that already reports a problem does not fail it: the
`install-node-problem-detector` Task of the Workflow lists each such node with
the condition, its status, reason, and message. Node conditions do not change a
Server's health in swallow, and the Site Prometheus does not collect the detector.

When the Platform's [AMD GPU Operator](#amd-gpu-operator) runs its **Device Metrics
Exporter**, the detector also checks the AMD GPUs of the nodes the operator manages.
Those nodes report four more conditions: `AMDGPUHardwareAssertionHwa` and
`AMDGPUDeviceInternalError` for fatal in-band RAS errors and
`AMDGPUUncorrectableEccError` for uncorrectable ECC errors, all three read from the
exporter every 30 seconds and `Unknown` while it cannot be reached, and
`AMDGPUKernelCrash` for an `amdgpu` page fault, hang, reset, or RAS error in the
kernel log. The GPU Operator's Workflow installs these checks and removes them again
when the exporter, the operator, or the detector is turned off.

The Platform's **Cluster** tab shows the detector's conditions on each node in its
**Conditions** column, as of the last membership sync; conditions other components
set, such as the kubelet's or k0s's own, are left out. It shows the problems present
(a detector condition is `True` when its problem is present), else how many are
`Unknown`, else **No problems**; a node without detector conditions shows **None
reported**. **Details** lists
each condition with its status, reason, message, and since when. The CLI shows them
on the member Server as `status.membership.conditions`
(`swallow servers list --platform <platformId> -o yaml`).

After deployment, the **Node Problem Detector** section of the Platform's
**Configuration** tab turns it on or off. Turning it on deploys the Platform
again at once; nodes and workloads keep running. Turning it off is a Change Plan,
because whatever acts on node conditions then no longer sees node problems: the
detector and the conditions it set are removed from every node. Confirming the
dialog approves it and the change starts, unless the safety switch makes it wait
on **Change Plans**. The CLI does the same with
`swallow platforms node-problem-detector enable` and `disable`. swallow does not
take over a Node Problem Detector that was installed by hand.

Below the switch, **Custom rules** lists checks written for this Platform, which
the detector runs next to its built-in ones; each sets node conditions of its
own, `False` while the node is healthy. **Add rule** asks for the rule's name, its
kind (**Script**, which runs scripts you write, or **Log pattern**, which matches
kernel log, journald, or file lines), where it runs (every node, or only the GPU
nodes the GPU Operator's AMD GPU checks cover), the detector's monitor
configuration as JSON, and for a script rule its scripts. A rule cannot replace a
built-in check or reuse its condition types. Saving while the detector runs
deploys it again without a Change Plan: its pods restart and the new conditions
appear; removing a rule also removes the conditions it set. While the detector is
off, the rules are kept for when it is turned on. The CLI replaces them with
`swallow platforms node-problem-detector enable --npd-rules-file`.

A script rule's scripts run as root in a privileged container on the nodes, so
only an owner of the Platform's Pool or an admin can change the rules. Every
member of the Pool can read them; keep secrets out of them. The rules are part of
the Platform's spec: a redeploy keeps them, and a rule edited directly in the
cluster is replaced.

### Auto Node Remediation

With the detector and the GPU Operator's **Device Metrics Exporter** both on, the
AMD GPU Operator repairs a node on its own when one of the node's AMD GPU conditions
turns `True`: it taints the node, drains its workloads, reboots it, runs AMD's RVS
`gst_single` test on its GPUs, and returns it to service once the test passes and
the condition has cleared. It repairs a node at most 3 times within 15 minutes;
remediation mappings (below) change these steps and limits per condition. The
operator does this outside swallow's Workflows and Change Plans: swallow neither
starts nor records a repair, and the Server's health in swallow does not change. A
repair that keeps failing leaves the node out of service for someone to act on.

It is on by default whenever the exporter and the detector are on. The **AMD GPU
Operator** section shows it, and its **Configure** dialog has the **Auto Node
Remediation** switch; turned off, it stays off until you turn it back on. Because
the operator then takes nodes out of service by itself, remediation starting or
stopping is a Change Plan, whichever change causes it: the switch, or turning the
exporter, the detector, or the operator on or off. The dialog that makes the change
says so, and confirming it approves the plan; the CLI's `--approve` does the same.

- On a Platform whose nodes run from RAM, the repair skips the reboot, which would
  lose the node's OS; the section says **without the reboot step**.
- A node that reaches its AMD GPUs through an SR-IOV virtual function cannot be
  repaired. Only the operator's Workflow can tell which nodes do, so it leaves
  remediation off when it finds one, and the section then shows **Off** with the
  Servers it found. Setting `autoNodeRemediation: true` on such a Platform, through
  the API or a `gpu-operator set` file, proposes a Change Plan whose Workflow then
  fails with `auto_node_remediation_unsupported`. The cluster does not change, but
  the operator is then reported as failed, and the Site Prometheus stops collecting
  its exporter, so the Platform Grafana's GPU dashboard gets no new data. To recover,
  set `autoNodeRemediation` to `false`: that Change Plan's Workflow succeeds and
  collection resumes. Removing the setting again starts no Workflow, so the operator
  stays failed.
- With remediation on, a GPU Operator change fails while the cluster runs another
  Argo Workflows installation, which swallow neither takes over nor removes. Turning
  remediation off, or uninstalling the operator, is refused while a repair is still
  running, since the node would stay drained; retry once the repair finishes.

Below the settings, **Remediation mappings** changes how the operator repairs the
nodes a condition reports, or makes another condition, such as a custom rule's,
start a repair. **Add mapping** asks for the **Node condition** and offers **Skip
the reboot**, **Wait for a person** (after the drain, the repair waits until someone
labels the node `operator.amd.com/gpu-force-resume-workflow=true`), a **Notification
message** for the node event recorded when the repair starts, how many runs are
allowed per window, and the **RVS test recipe**, its iterations, and its timeout. A
mapping for one of the four AMD GPU conditions replaces its built-in repair. The
mappings are kept while remediation is off. Changing them while it runs is a Change
Plan, because the operator then repairs nodes differently; a repair already running
keeps the mapping it started with. Only an owner of the Platform's Pool or an admin
can change them. With the CLI, they are `gpuOperator.remediationMappings` in the
`swallow platforms gpu-operator set` file.

## Slurm

The Slurm workspace assigns controller, compute, and login roles independently,
then derives state-server and workload-storage responsibilities from the selected
topology and features. Its Features step uses separate Switches for shared workload
storage, a container runtime, job monitoring (Omnistat by default, the AMD Device Metrics
Exporter, or none), and the Platform Grafana (on by default; see
[Monitoring](monitoring.md#a-platforms-own-grafana)); AMD GPU GRES is included automatically
on eligible compute nodes.

A GPU node needs only the amdgpu driver on the host: swallow checks the GPUs the driver
reports and their health (AMD SMI) before the node joins, and a host HIP test only records
its result, because the host's ROCm may not cover the GPU. Once Slurm and the chosen features
are installed, the deployment runs the `slurm-acceptance` [Validation Suite](validation.md)
as its gate (the **Validate Slurm** Job): a step on every node, jobs sharing a node,
containers and MPI when they are on, and GPU jobs through Slurm on every GPU node, which
also run a GPU test inside AMD's ROCm container image when the node has a container runtime.
The node pulls that image itself; if it cannot reach the registry, the container test is
skipped with a warning and the deployment goes on. A GPU
node that fails is drained, and a check that does not pass stops the deployment with
the reason; retry the Job after fixing it. The GRES type
defaults to the GPU architecture (for example `gfx942`). Under **Advanced
settings** you can name a different GRES type that existing job scripts expect
(for example `mi308x_vf`) and set amdgpu driver module options. swallow already
applies the options a node's GPU topology needs (for example `pcie_p2p=0` where
ROCm would otherwise crash at exit), so most deployments leave them empty. It
learns them once the driver has loaded and then loads the driver again in place,
without a reboot, so RAM (ephemeral) deployments work too; options you set are
there from the first load. A misspelled option name fails the deployment at once
with the closest real name.

Open **Platforms → Settings** to configure the system-wide Slurm deployment
requirement. Enable the policy and set the minimum **CPU cores**, **Memory GiB**,
and **Storage GB** that every selected Slurm node must report. All three values
are required while it is enabled; disabling it removes the floor. The deploy
wizard shows why an ineligible Server cannot be selected and rechecks the
policy on submission.

The requirement is a hardware eligibility floor. It does not reserve resources,
express Slurm scheduler capacity, or prove that an OS image fits an ephemeral
root filesystem.

Platform detail reads live Slurm state through the Platform API and correlates
nodes back to Server IDs.

### Node groups and partitions

A Slurm Platform's nodes are organized in node groups, and its compute groups in partitions.
The deploy wizard's **Groups & Partitions** step suggests a `controller` group, a `login`
group, and one compute group per GPU model (for example `mi300x`, expecting 8 GPUs per node),
each with a partition of its own; rename them, choose each group's Deployment Template, change
time limits, pick the default partition, or add a partition `all` over every compute group.
When swallow installs the OS, a group without a template gets one generated from the OS
settings, named after the Platform and the group, so nodes added later install the same way.

On a deployed Platform, the **Groups & partitions** tab shows the partitions and groups of its
spec above the live partitions Slurm reports. An owner of the Platform's Pool or an admin can:

- **Add nodes** to a compute group: each new Server is installed from the group's template (a
  deployed Server keeps its OS), joins the cluster, and is validated on its own; the other nodes
  keep running their jobs and are not reinstalled. Only the new nodes get the container runtime and
  the monitoring exporter, the Platform's Grafana keeps working, and the Platform stays Active:
  **Scaling out** appears beside Active on the Platforms list and the Platform's page while the
  nodes are added (**Scaling in** while nodes are removed), and reads **Scaling out failed** when
  the change did not succeed. A Server below the template's minimum hardware is refused with what it
  lacks. When swallow installs the OS, **Choose the new nodes' network** lets each new node pick
  its interface and subnet, and its address when the template deploys static addresses; everything
  else comes from the template.
- **Remove** a compute node: swallow drains it, waits for its jobs up to the drain timeout (and
  cancels them at the timeout if you choose to), reconfigures the cluster without it, removes
  Slurm, the shared filesystem mount, and its GPU and monitoring setup, and releases the Server if
  you ask. The last compute node cannot be removed; delete the Platform instead. A node whose
  machine failed can be removed with **Cancel jobs still running at the timeout**: swallow drains it
  from the controller, sets it DOWN if its jobs cannot end, skips the cleanup of a node it cannot
  reach (the Workflow notes it as a warning), and finishes the removal.
- **Rescan** a node's GPUs after one failed, so Slurm hands out what the node has now.
- **Add compute group** or change a group's template and expected GPUs per node. A node with
  fewer GPUs than its group expects is marked `gpu_degraded` and scheduled last instead of
  failing; the tab shows, for example, "7 of 8 GPUs".
- **Add partition**, change one's groups, default, time limit, memory per CPU, sharing, and
  allowed Unix groups, or remove one that has no jobs.

Controllers and login nodes are not added or removed: the tab says so, because moving the
cluster's control plane needs its state and shared storage moved too. Every node gets Slurm
features for its GPU model and its group, so a job can ask for them with `--constraint`. The CLI
does the same with `swallow platforms nodes`, `groups`, and `partitions`.

On a deployed Slurm Platform with Omnistat, the **Monitoring** tab lists Omnistat's GPU hardware
counters under **Omnistat**, with a switch that turns them on or off without a Change Plan;
swallow reconfigures Omnistat on every compute node while the Platform stays active (see
[GPU and job monitoring on Slurm](monitoring.md#gpu-and-job-monitoring-on-slurm)).

## Platform runtime workspace

Opening `/platforms/<id>` redirects to the Platform's **Overview** while preserving the
selected Site. Each tab under the header, an icon beside its name as on a Server's detail
page, has its own URL, so refresh, browser history, and shared URLs keep the current tab;
the arrow keys move between tabs.

- **Overview** is summary-first: lifecycle, topology, member matching, applied generation,
  sync freshness, runtime access, and the capabilities supplied by the Platform module.
  It does not repeat the complete OS, network, driver, or node configuration.
- **Configuration** shows the applied specification, desired generation and drift, Conditions,
  member roles, OS preparation, Integration, module settings, and accelerator contributions.
  It is read-only except for module actions that already have a supported Workflow, such as
  AMD GPU Operator management and the Node Problem Detector switch, and the Pool: **Platform details** shows the Pool the Platform
  belongs to (N/A when its Servers are in no Pool or in different Pools), and an admin moves
  the Platform with all its Servers to another Pool with the pencil button beside it. The move
  keeps each Server's Zone and changes who may use them at once; the hosts and the Platform
  itself are not changed. It is the only way a Platform's Server changes Pool.
- **Monitoring** links to Swallow usage charts, the Platform Grafana, other Monitoring Links,
  and the recorded state and Workflow of Omnistat or GPU monitoring components. It does not
  embed those dashboards.
- **Activity** lists this Platform's Workflows newest first. Page number is part of the URL;
  the rows selector offers 5, 10, 15, or 20 Workflows.
- Kubernetes adds **Applications**, **Namespaces**, and **Cluster**. Slurm adds **Nodes**
  (login access, controllers, and compute nodes) and **Groups & partitions** (see
  [Node groups and partitions](#node-groups-and-partitions)).

Changing or failed lifecycle states lead with **View workflow** or **Review workflow**.
A Change Plan waiting for approval links to **Change Plans**. An active Platform with its
own Grafana offers **Grafana**; **Sync**, **Uninstall**, and record deletion remain
available without turning the Overview into an action wall.

## Lifecycle

- **Sync** refreshes observed Platform membership/state.
- **Uninstall** removes the swallow-deployed runtime from its original targets through a
  Change Plan, which confirming the dialog approves: the uninstall starts at once and the
  Platform page shows it running (with the safety switch on, it waits on **Change Plans**
  instead, and the Platform page says so with a link there). swallow deletes the Platform
  record once the uninstall succeeds; a failed uninstall keeps the record for diagnosis.
  When a workflow still holds the Platform's servers (a failed deployment waiting
  for attention, or one still running), the dialog lists it and asks you to confirm
  that swallow cancels it before the uninstall starts. A Platform whose deployment is
  running or failed is uninstalled too, because the deployment may already have changed
  its servers; only a Platform whose install never started is deleted at once.
- If the uninstall's Change Plan was rejected or expired, or the uninstall failed, press
  **Uninstall** again: it proposes a new uninstall with the options you choose this time.
  Choosing different options while the uninstall still waits for approval replaces the
  waiting plan.
- **Delete only** removes only the swallow record/projections and must not be
  confused with host-side uninstall.
- Bulk actions remain subject to each Platform's lifecycle gate.

Every approved install or uninstall creates a Workflow. Inspect failed Tasks and
retry at the narrowest supported level rather than recreating the Platform.

Exact payloads and lifecycle states are in the active
[Platforms contract](../../../api-server/docs/development/api-contracts/api-server/platforms.md)
and
[Kubernetes explorer contract](../../../api-server/docs/development/api-contracts/api-server/platforms-kubernetes.md).

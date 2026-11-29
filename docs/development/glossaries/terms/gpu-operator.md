# GPU Operator

- Bounded context: Platform Management, owned by `api-server`; configured from `dashboard` and
  `cli`.
- Definition: The in-cluster Kubernetes operator that makes a Platform's GPUs schedulable — it
  runs the device plugin or the DRA driver, and optionally the node labeller and the Device
  Metrics Exporter, on the nodes it manages. A **swallow-managed GPU Operator** is the AMD GPU Operator
  swallow installs into a swallow-deployed Kubernetes Platform, either as an optional feature of
  the deployment or later from the Platform. swallow owns the desired settings (release, GPU
  Allocation Mode, resource naming, node labeller, and Device Metrics Exporter) and the GPU
  Operator State; the cluster owns the running operator.
- Allowed meaning: The operator and the settings swallow applies to it. The first release uses
  the GPU driver already installed by the OS image; the operator does not build or install a
  driver. When the image keeps that driver out of the boot path, swallow loads it on the managed
  nodes after boot. The managed nodes are the ones the operator's Node Feature Discovery marks as
  AMD GPU nodes (physical GPUs and SR-IOV virtual functions alike); nobody lists them, and swallow
  only mirrors that result into its own node label. A Platform whose `gpuStackOwner` is
  `gpu-operator` but that has no swallow-managed GPU Operator has an operator managed outside
  swallow.
  When its Device Metrics Exporter is on, it is the Platform's GPU monitoring: swallow runs it on
  each managed node's host network at the Device Metrics Exporter's port `5001`, with the same
  metric names as every other Device Metrics Exporter, and the Site Prometheus scrapes it there.
- Disallowed meaning: Not Managed Software — the deploy target is the Platform, not one Server,
  so it is a Platform deployment Job rather than a software kind. Not a GPU driver installation.
  Not a metrics Integration: the Site Prometheus scrapes its exporter like any other, and swallow
  never queries the operator.
- Synonyms: "AMD GPU Operator" when the vendor matters.
- Deprecated terms: None.
- Examples: "Deploy the Platform with the AMD GPU Operator in Device Plugin mode on its three GPU
  nodes." / "Switching the GPU Operator to DRA is refused while a Pod still uses an AMD GPU." /
  "Uninstalling the GPU Operator leaves the Platform active and its nodes Ready."
- Related terms: Platform, GPU Allocation Mode, GPU Operator State, GPU Inventory, Auto Node
  Remediation (the operator's optional node repair), Workflow.
- Change note: Added when swallow started installing the AMD GPU Operator ([decision 062](../../../decisions/062-swallow-managed-gpu-operator.md) (swallow managed gpu operator)). Before
  it, `gpuStackOwner=gpu-operator` was only a policy flag and swallow installed no operator.
  2026-11-03: the GPU charts no longer rely on a host RDC exporter that swallow installs.
  2026-11-03 ([decision 062](../../../decisions/062-swallow-managed-gpu-operator.md)): the operator's
  Device Metrics Exporter became the Platform's GPU monitoring, on the host network at port `5001`
  and scraped by the Site Prometheus, instead of an unscraped pod-network exporter.
  2026-11-30: the operator's Auto Node Remediation, on with the Node Problem Detector.

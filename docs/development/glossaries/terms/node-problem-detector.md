# Node Problem Detector

- Bounded context: Platform Management, owned by `api-server` as an optional component of a
  Kubernetes Platform; turned on or off from `dashboard` and `cli`.
- Definition: The Kubernetes Node Problem Detector that swallow runs on every node of a
  Kubernetes Platform it deployed, when the Platform's spec asks for it. It reads each node's
  kernel log, journal, and filesystem state and reports the problems it finds as node conditions
  and events in the cluster, where whatever acts on node conditions (an operator, a scheduler, a
  remediation controller) sees them. swallow owns the desired setting (on or off) and installs,
  keeps, or removes the detector with the Platform's deployment; the cluster owns the running
  detector and the conditions it reports.
- Allowed meaning: The detector and the node conditions it reports. Its upstream monitors report
  the condition types `KernelDeadlock`, `XfsShutdown`, `CperHardwareErrorFatal`, and
  `ReadonlyFilesystem`; each condition is `False` while the node shows no such problem. A node that
  reports a problem does not fail the Platform's deployment: the deployment checks only that the
  detector runs and reports on every node, and lists the problems it found. Turning the detector
  off removes it and the condition types it reported. It needs no GPU, so a CPU-only Platform may
  run it. When the Platform's GPU Operator runs its Device Metrics Exporter, the detector also
  checks the AMD GPUs of the nodes the operator manages and reports `AMDGPUHardwareAssertionHwa`,
  `AMDGPUDeviceInternalError`, `AMDGPUUncorrectableEccError`, and `AMDGPUKernelCrash` there. A
  Platform's spec may add custom monitors: checks a person writes (a log pattern or a script) that
  run next to the built-in ones, on every node or only on the GPU nodes, and report condition types
  of their own; they cannot replace a built-in check or reuse its condition types. Their scripts run
  as root on the nodes, so only those who may change the Platform's spec may write them.
- Disallowed meaning: Not Managed Software — the deploy target is the Platform's cluster, not one
  Server. Not swallow's monitoring: the Site Prometheus does not scrape it, and a node condition
  does not change a Server's health in swallow. Not a remediation: it reports problems and acts on
  none.
- Synonyms: NPD.
- Deprecated terms: None.
- Examples: "Deploy the Kubernetes Platform with the Node Problem Detector, so every node reports
  a kernel deadlock as the `KernelDeadlock` condition." / "One node already reports
  `ReadonlyFilesystem` as `True`; the deployment succeeds and its Task lists that node." /
  "Turning the Node Problem Detector off goes through a Change Plan and removes the four condition
  types from every node." / "A custom monitor's script reports `NicLinkDown`; deleting the monitor
  from the spec removes that condition type from the nodes."
- Related terms: Platform, Condition, GPU Operator, Auto Node Remediation (acts on the AMD GPU
  conditions), Workflow, Task, Change Plan.
- Change note: Added 2026-11-29 when swallow started running the Node Problem Detector as an
  optional component of a Kubernetes Platform, independent of the GPU Operator. 2026-11-30: the
  AMD GPU condition types reported on the GPU Operator's managed nodes, and Auto Node Remediation
  acting on them; later the same day, custom monitors written in the Platform's spec.

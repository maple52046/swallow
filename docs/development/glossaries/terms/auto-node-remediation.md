# Auto Node Remediation

- Bounded context: Platform Management, owned by `api-server` as an optional behavior of a
  Kubernetes Platform's GPU Operator; turned on or off from `dashboard` and `cli`.
- Definition: The AMD GPU Operator's own repair of a node whose AMD GPUs the Node Problem Detector
  reports as faulty. When one of the detector's AMD GPU conditions turns `True` on a node, the
  operator takes the node out of service (taint and drain), reboots it unless the reboot is
  skipped, tests its GPUs, and returns it to service once the condition clears. swallow owns the
  desired setting and installs or removes what the operator needs; the operator decides when to
  repair a node and carries the repair out, outside swallow's Workflows and Change Plans.
- Allowed meaning: The repair the operator starts on its own, and the Platform setting that allows
  it. It applies only while the GPU Operator, its Device Metrics Exporter, and the Node Problem
  Detector are all on, and is then on unless the spec turns it off. Turning it on or off is a
  destructive change that a user approves through a Change Plan. On a Platform whose nodes run
  from RAM the repair never reboots a node. A node that reaches its AMD GPUs through an SR-IOV
  virtual function cannot be repaired, so a Platform with such a node leaves it off. The spec's
  remediation mappings change how the operator repairs the nodes a condition type reports (whether
  it reboots them, how it tests them, how often it may try, whether a person must act first) or make
  another condition type, such as a custom monitor's, start a repair too; changing them while the
  repair is on also goes through a Change Plan.
- Disallowed meaning: Not a swallow Workflow or Provider Recovery: swallow neither starts nor
  records a repair, and a repair does not change a Server's health in swallow. Not the Node
  Problem Detector, which only reports problems. Not a replacement for a failed GPU: a repair that
  keeps failing leaves the node out of service for a person to act on.
- Synonyms: ANR.
- Deprecated terms: None.
- Examples: "The detector reports `AMDGPUUncorrectableEccError` on a worker; the operator drains
  it, reboots it, tests its GPUs, and returns it to service." / "The Platform runs from RAM, so the
  repair tests the node's GPUs without rebooting it." / "Turning the Node Problem Detector on for a
  Platform whose GPU Operator runs its exporter also turns Auto Node Remediation on, so it goes
  through a Change Plan."
- Related terms: GPU Operator, Node Problem Detector, Device Metrics Exporter, Platform, Change
  Plan, Workflow, Provider Recovery.
- Change note: Added 2026-11-30 when swallow started turning on the AMD GPU Operator's remediation
  for the conditions the Node Problem Detector reports; later the same day, remediation mappings
  written in the Platform's spec.

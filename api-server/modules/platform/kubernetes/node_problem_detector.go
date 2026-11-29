package kubernetes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	"github.com/maple52046/swallow/modules/platform/kubernetes/kubeapi"
)

// SettingNodeProblemDetector is the Kubernetes setting that runs the Node Problem Detector on every
// node of the Platform (platforms.md "Node Problem Detector").
const SettingNodeProblemDetector = "nodeProblemDetector"

const fieldCustomMonitors = "customMonitors"

// The kinds of a custom monitor and the nodes it runs on (platforms.md "Custom Monitors"): every
// node, or only those the GPU Operator's GPU checks cover.
const (
	CustomMonitorSystemLog    = "system-log"
	CustomMonitorCustomPlugin = "custom-plugin"
	CustomMonitorTargetAll    = "all"
	CustomMonitorTargetGPU    = "gpu"
)

const (
	maxCustomMonitors       = 32
	maxCustomMonitorScripts = 16
	maxCustomMonitorBytes   = 64 << 10
	maxCustomMonitorsBytes  = 256 << 10
)

var (
	customMonitorName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	monitorScriptName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	conditionType     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
	// systemLogPlugins are the log sources a system log monitor reads.
	systemLogPlugins = []string{"kmsg", "journald", "filelog"}
)

// kubeletConditionTypes are the node condition types Kubernetes sets itself. A monitor that set one
// would fight the kubelet, and a remediation mapping on one would remediate every healthy node.
var kubeletConditionTypes = kubeapi.KubeletConditionTypes()

// detectorConditionTypes are the node condition types the detector's built-in monitors set: the
// upstream ones every release runs (role node_problem_detector) and those of the GPU Operator's GPU
// checks (role amd_gpu_operator).
var detectorConditionTypes = []string{
	"KernelDeadlock", "XfsShutdown", "CperHardwareErrorFatal", "ReadonlyFilesystem",
	"AMDGPUHardwareAssertionHwa", "AMDGPUDeviceInternalError", "AMDGPUUncorrectableEccError", "AMDGPUKernelCrash",
}

// DetectorConditionTypes returns the node condition types the detector's built-in monitors set,
// which no custom monitor may set.
func DetectorConditionTypes() []string {
	return slices.Clone(detectorConditionTypes)
}

// NodeProblemDetector is a Kubernetes Platform's nodeProblemDetector setting.
type NodeProblemDetector struct {
	Enabled bool
	// CustomMonitors run next to the built-in monitors, in spec order; nil when there are none.
	CustomMonitors []CustomMonitor
}

// CustomMonitor is one of the Platform's own detector monitors. Config is the detector's monitor
// configuration as the detector reads it from a file, Conditions the node condition types it
// declares, and Scripts the programs a custom plugin monitor's rules run.
type CustomMonitor struct {
	Name       string
	Kind       string
	Target     string
	Config     map[string]any
	Conditions []string
	Scripts    []MonitorScript
}

// MonitorScript is a program a custom plugin monitor runs; the detector's container mounts it
// executable under its Name.
type MonitorScript struct {
	Name    string
	Content string
}

// ConfigJSON is Config as the file the detector reads: compact JSON with sorted keys, so the same
// configuration always renders the same file.
func (m CustomMonitor) ConfigJSON() []byte {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(m.Config)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

// NodeProblemDetectorOf reads spec's nodeProblemDetector setting. An omitted or null setting is
// off; a boolean stands for {"enabled": <boolean>}; an object needs the boolean "enabled" and may
// carry customMonitors, checked as platforms.md "Custom Monitors" says. Any other value is
// platformdomain.ErrInvalidSpec, which a spec write answers with 400 validation_error.
func NodeProblemDetectorOf(spec platformdomain.PlatformSpec) (NodeProblemDetector, error) {
	switch value := spec.Settings[SettingNodeProblemDetector].(type) {
	case nil:
		return NodeProblemDetector{}, nil
	case bool:
		return NodeProblemDetector{Enabled: value}, nil
	case map[string]any:
		enabled, ok := value["enabled"].(bool)
		if !ok {
			return NodeProblemDetector{}, fmt.Errorf("%w: nodeProblemDetector.enabled must be true or false", platformdomain.ErrInvalidSpec)
		}
		for key := range value {
			if key != "enabled" && key != fieldCustomMonitors {
				return NodeProblemDetector{}, fmt.Errorf("%w: nodeProblemDetector has no field %q", platformdomain.ErrInvalidSpec, key)
			}
		}
		monitors, err := customMonitorsOf(value[fieldCustomMonitors])
		if err != nil {
			return NodeProblemDetector{}, err
		}
		return NodeProblemDetector{Enabled: enabled, CustomMonitors: monitors}, nil
	default:
		return NodeProblemDetector{}, fmt.Errorf("%w: nodeProblemDetector must be a boolean or an object with enabled", platformdomain.ErrInvalidSpec)
	}
}

// NodeProblemDetectorDeployment is what a deployment of desired, over the spec the Platform last
// applied (nil before its first deployment), does with the Node Problem Detector: compose reports
// whether the deployment has a Node Problem Detector Job, and enabled whether that Job installs it
// or removes it. A Platform that neither had it nor wants it gets no Job; one that had it and no
// longer wants it gets the removal, so a failed removal is composed again by the next deployment.
func NodeProblemDetectorDeployment(applied *platformdomain.PlatformSpec, desired platformdomain.PlatformSpec) (compose, enabled bool, err error) {
	wanted, err := NodeProblemDetectorOf(desired)
	if err != nil {
		return false, false, err
	}
	had := NodeProblemDetector{}
	if applied != nil {
		if had, err = NodeProblemDetectorOf(*applied); err != nil {
			return false, false, err
		}
	}
	return wanted.Enabled || had.Enabled, wanted.Enabled, nil
}

func customMonitorsOf(raw any) ([]CustomMonitor, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, invalidSpec("nodeProblemDetector.customMonitors must be an array")
	}
	if len(items) > maxCustomMonitors {
		return nil, invalidSpec("nodeProblemDetector.customMonitors has %d monitors; at most %d are allowed", len(items), maxCustomMonitors)
	}
	var monitors []CustomMonitor
	names, scripts, conditions := map[string]bool{}, map[string]bool{}, map[string]bool{}
	total := 0
	for i, item := range items {
		where := fmt.Sprintf("nodeProblemDetector.customMonitors[%d]", i)
		monitor, size, err := customMonitorOf(where, item)
		if err != nil {
			return nil, err
		}
		if names[monitor.Name] {
			return nil, invalidSpec("%s.name %q is used by another custom monitor", where, monitor.Name)
		}
		names[monitor.Name] = true
		for _, script := range monitor.Scripts {
			if scripts[script.Name] {
				return nil, invalidSpec("%s has a script %q, a name another script uses", where, script.Name)
			}
			scripts[script.Name] = true
		}
		for _, condition := range monitor.Conditions {
			if conditions[condition] {
				return nil, invalidSpec("%s sets the condition type %q, which another custom monitor sets", where, condition)
			}
			conditions[condition] = true
		}
		total += size
		monitors = append(monitors, monitor)
	}
	if total > maxCustomMonitorsBytes {
		return nil, invalidSpec("nodeProblemDetector.customMonitors hold %d bytes; at most %d are allowed", total, maxCustomMonitorsBytes)
	}
	return monitors, nil
}

// customMonitorOf reads one custom monitor and returns it with its size: its configuration as
// compact JSON plus its scripts.
func customMonitorOf(where string, raw any) (CustomMonitor, int, error) {
	item, ok := raw.(map[string]any)
	if !ok {
		return CustomMonitor{}, 0, invalidSpec("%s must be an object", where)
	}
	for key := range item {
		if !slices.Contains([]string{"name", "kind", "target", "config", "scripts"}, key) {
			return CustomMonitor{}, 0, invalidSpec("%s has no field %q", where, key)
		}
	}
	monitor := CustomMonitor{Target: CustomMonitorTargetAll}
	monitor.Name, _ = item["name"].(string)
	if !customMonitorName.MatchString(monitor.Name) {
		return CustomMonitor{}, 0, invalidSpec("%s.name must be lowercase letters, digits, and '-', starting and ending with a letter or digit, at most 40 characters", where)
	}
	monitor.Kind, _ = item["kind"].(string)
	plugins := map[string][]string{CustomMonitorSystemLog: systemLogPlugins, CustomMonitorCustomPlugin: {"custom"}}[monitor.Kind]
	if plugins == nil {
		return CustomMonitor{}, 0, invalidSpec("%s.kind must be %q or %q", where, CustomMonitorSystemLog, CustomMonitorCustomPlugin)
	}
	if target, present := item["target"]; present && target != nil {
		monitor.Target, _ = target.(string)
		if monitor.Target != CustomMonitorTargetAll && monitor.Target != CustomMonitorTargetGPU {
			return CustomMonitor{}, 0, invalidSpec("%s.target must be %q or %q", where, CustomMonitorTargetAll, CustomMonitorTargetGPU)
		}
	}
	if monitor.Config, ok = item["config"].(map[string]any); !ok {
		return CustomMonitor{}, 0, invalidSpec("%s.config must be the detector's monitor configuration, an object", where)
	}
	if plugin, _ := monitor.Config["plugin"].(string); !slices.Contains(plugins, plugin) {
		return CustomMonitor{}, 0, invalidSpec("%s.config.plugin must be %s for a %s monitor", where, quotedList(plugins), monitor.Kind)
	}
	if source, _ := monitor.Config["source"].(string); strings.TrimSpace(source) == "" {
		return CustomMonitor{}, 0, invalidSpec("%s.config.source must be a non-empty string", where)
	}
	var err error
	if monitor.Conditions, err = monitorConditionsOf(where, monitor.Config["conditions"]); err != nil {
		return CustomMonitor{}, 0, err
	}
	if monitor.Scripts, err = monitorScriptsOf(where, monitor.Kind, item["scripts"]); err != nil {
		return CustomMonitor{}, 0, err
	}
	size := len(monitor.ConfigJSON())
	for _, script := range monitor.Scripts {
		size += len(script.Content)
	}
	if size > maxCustomMonitorBytes {
		return CustomMonitor{}, 0, invalidSpec("%s holds %d bytes with its scripts; at most %d are allowed", where, size, maxCustomMonitorBytes)
	}
	return monitor, size, nil
}

func monitorConditionsOf(where string, raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, invalidSpec("%s.config.conditions must be an array", where)
	}
	var types []string
	for i, item := range items {
		condition, _ := item.(map[string]any)
		name, _ := condition["type"].(string)
		switch {
		case !conditionType.MatchString(name):
			return nil, invalidSpec("%s.config.conditions[%d].type must be a letter followed by at most 62 letters and digits", where, i)
		case slices.Contains(kubeletConditionTypes, name):
			return nil, invalidSpec("%s.config.conditions[%d].type %q is a condition type Kubernetes sets", where, i, name)
		case slices.Contains(detectorConditionTypes, name):
			return nil, invalidSpec("%s.config.conditions[%d].type %q is a condition type the detector's built-in monitors set", where, i, name)
		case slices.Contains(types, name):
			return nil, invalidSpec("%s.config.conditions declares %q twice", where, name)
		}
		types = append(types, name)
	}
	return types, nil
}

func monitorScriptsOf(where, kind string, raw any) ([]MonitorScript, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, invalidSpec("%s.scripts must be an array", where)
	}
	if len(items) > 0 && kind != CustomMonitorCustomPlugin {
		return nil, invalidSpec("%s.scripts are for a %s monitor only", where, CustomMonitorCustomPlugin)
	}
	if len(items) > maxCustomMonitorScripts {
		return nil, invalidSpec("%s has %d scripts; at most %d are allowed", where, len(items), maxCustomMonitorScripts)
	}
	var scripts []MonitorScript
	for i, item := range items {
		script, _ := item.(map[string]any)
		for key := range script {
			if key != "name" && key != "content" {
				return nil, invalidSpec("%s.scripts[%d] has no field %q", where, i, key)
			}
		}
		name, _ := script["name"].(string)
		if !monitorScriptName.MatchString(name) || strings.HasSuffix(name, ".json") {
			return nil, invalidSpec("%s.scripts[%d].name must be letters, digits, '.', '_', and '-', at most 63 characters, not ending in .json", where, i)
		}
		content, _ := script["content"].(string)
		if !strings.HasPrefix(content, "#!") {
			return nil, invalidSpec("%s.scripts[%d].content must start with #!", where, i)
		}
		scripts = append(scripts, MonitorScript{Name: name, Content: content})
	}
	return scripts, nil
}

func invalidSpec(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{platformdomain.ErrInvalidSpec}, args...)...)
}

func quotedList(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return strings.Join(quoted, ", ")
}

package kubernetes

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// The setting is off when omitted, a boolean stands for {enabled}, and anything else is refused as
// an invalid spec.
func TestNodeProblemDetectorOfReadsTheSetting(t *testing.T) {
	cases := []struct {
		name    string
		value   any
		want    NodeProblemDetector
		invalid bool
	}{
		{name: "omitted", value: nil},
		{name: "boolean on", value: true, want: NodeProblemDetector{Enabled: true}},
		{name: "boolean off", value: false},
		{name: "object on", value: map[string]any{"enabled": true}, want: NodeProblemDetector{Enabled: true}},
		{name: "object off", value: map[string]any{"enabled": false}},
		{name: "object without enabled", value: map[string]any{}, invalid: true},
		{name: "enabled not a boolean", value: map[string]any{"enabled": "true"}, invalid: true},
		{name: "no custom monitors", value: map[string]any{"enabled": true, "customMonitors": []any{}}, want: NodeProblemDetector{Enabled: true}},
		{name: "unknown field", value: map[string]any{"enabled": true, "rules": []any{}}, invalid: true},
		{name: "a string", value: "on", invalid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := platformdomain.PlatformSpec{Settings: map[string]any{}}
			if tc.value != nil {
				spec.Settings[SettingNodeProblemDetector] = tc.value
			}
			got, err := NodeProblemDetectorOf(spec)
			if tc.invalid {
				if !errors.Is(err, platformdomain.ErrInvalidSpec) {
					t.Errorf("NodeProblemDetectorOf(%v) err = %v, want ErrInvalidSpec", tc.value, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("NodeProblemDetectorOf(%v) = %+v, %v; want %+v", tc.value, got, err, tc.want)
			}
		})
	}
}

// customMonitor is a valid custom plugin monitor named name that sets condition and runs one script.
func customMonitor(name, condition string) map[string]any {
	return map[string]any{
		"name": name, "kind": "custom-plugin",
		"config": map[string]any{
			"plugin": "custom", "source": name + "-monitor",
			"conditions": []any{map[string]any{"type": condition, "reason": "Fine", "message": "fine"}},
			"rules":      []any{map[string]any{"type": "permanent", "condition": condition, "reason": "Broken", "path": "/custom-config/" + name + ".sh"}},
		},
		"scripts": []any{map[string]any{"name": name + ".sh", "content": "#!/bin/sh\nexit 0\n"}},
	}
}

// A custom monitor is read with its kind, target (all by default), condition types, and scripts.
func TestNodeProblemDetectorOfReadsCustomMonitors(t *testing.T) {
	logMonitor := map[string]any{
		"name": "nic-flap", "kind": "system-log", "target": "gpu",
		"config": map[string]any{"plugin": "kmsg", "source": "nic", "conditions": []any{}, "rules": []any{}},
	}
	spec := platformdomain.PlatformSpec{Settings: map[string]any{SettingNodeProblemDetector: map[string]any{
		"enabled": true, "customMonitors": []any{customMonitor("nic-link", "NICLinkDown"), logMonitor},
	}}}
	got, err := NodeProblemDetectorOf(spec)
	if err != nil {
		t.Fatal(err)
	}
	want := []CustomMonitor{
		{Name: "nic-link", Kind: CustomMonitorCustomPlugin, Target: CustomMonitorTargetAll, Config: customMonitor("nic-link", "NICLinkDown")["config"].(map[string]any),
			Conditions: []string{"NICLinkDown"}, Scripts: []MonitorScript{{Name: "nic-link.sh", Content: "#!/bin/sh\nexit 0\n"}}},
		{Name: "nic-flap", Kind: CustomMonitorSystemLog, Target: CustomMonitorTargetGPU, Config: logMonitor["config"].(map[string]any)},
	}
	if !got.Enabled || !reflect.DeepEqual(got.CustomMonitors, want) {
		t.Errorf("NodeProblemDetectorOf = %+v, want the monitors %+v", got, want)
	}
	if config := string(got.CustomMonitors[1].ConfigJSON()); config != `{"conditions":[],"plugin":"kmsg","rules":[],"source":"nic"}` {
		t.Errorf("ConfigJSON = %s, want compact JSON with sorted keys", config)
	}
}

// Every rule of platforms.md "Custom Monitors" refuses the write as an invalid spec, naming the
// monitor and the field.
func TestNodeProblemDetectorOfRefusesInvalidCustomMonitors(t *testing.T) {
	with := func(change func(map[string]any)) map[string]any {
		monitor := customMonitor("nic-link", "NICLinkDown")
		change(monitor)
		return monitor
	}
	config := func(monitor map[string]any) map[string]any { return monitor["config"].(map[string]any) }
	large := strings.Repeat("x", 40<<10)
	many := make([]any, 33)
	for i := range many {
		many[i] = customMonitor(fmt.Sprintf("m%d", i), fmt.Sprintf("Condition%d", i))
	}
	cases := []struct {
		name     string
		monitors any
		message  string
	}{
		{"not an array", map[string]any{}, "customMonitors must be an array"},
		{"too many", many, "at most 32"},
		{"not an object", []any{"nic"}, "customMonitors[0] must be an object"},
		{"an unknown field", []any{with(func(m map[string]any) { m["interval"] = "1m" })}, `has no field "interval"`},
		{"an uppercase name", []any{with(func(m map[string]any) { m["name"] = "NIC" })}, "customMonitors[0].name"},
		{"a duplicate name", []any{customMonitor("nic", "A"), customMonitor("nic", "B")}, `customMonitors[1].name "nic" is used`},
		{"an unknown kind", []any{with(func(m map[string]any) { m["kind"] = "docker" })}, "kind must be"},
		{"an unknown target", []any{with(func(m map[string]any) { m["target"] = "cpu" })}, "target must be"},
		{"no config", []any{with(func(m map[string]any) { delete(m, "config") })}, "config must be"},
		{"a plugin of the other kind", []any{with(func(m map[string]any) { config(m)["plugin"] = "kmsg" })}, `config.plugin must be "custom"`},
		{"no source", []any{with(func(m map[string]any) { config(m)["source"] = " " })}, "config.source"},
		{"a malformed condition type", []any{with(func(m map[string]any) {
			config(m)["conditions"] = []any{map[string]any{"type": "nic-down"}}
		})}, "conditions[0].type must be"},
		{"a kubelet condition type", []any{with(func(m map[string]any) {
			config(m)["conditions"] = []any{map[string]any{"type": "Ready"}}
		})}, `"Ready" is a condition type Kubernetes sets`},
		{"a built-in condition type", []any{with(func(m map[string]any) {
			config(m)["conditions"] = []any{map[string]any{"type": "AMDGPUKernelCrash"}}
		})}, "the detector's built-in monitors set"},
		{"a condition type of another monitor", []any{customMonitor("a", "Same"), customMonitor("b", "Same")}, `"Same", which another custom monitor sets`},
		{"scripts on a system log monitor", []any{with(func(m map[string]any) {
			m["kind"], config(m)["plugin"] = "system-log", "journald"
		})}, "scripts are for a custom-plugin monitor only"},
		{"a script name ending in .json", []any{with(func(m map[string]any) {
			m["scripts"] = []any{map[string]any{"name": "check.json", "content": "#!/bin/sh\n"}}
		})}, "scripts[0].name"},
		{"a script without #!", []any{with(func(m map[string]any) {
			m["scripts"] = []any{map[string]any{"name": "check.sh", "content": "exit 0"}}
		})}, "must start with #!"},
		{"a script name of another monitor", []any{customMonitor("a", "A"), with(func(m map[string]any) {
			m["name"], m["scripts"] = "b", []any{map[string]any{"name": "a.sh", "content": "#!/bin/sh\n"}}
			config(m)["conditions"] = []any{}
		})}, `a script "a.sh"`},
		{"a monitor over 64 KiB", []any{with(func(m map[string]any) {
			m["scripts"] = []any{map[string]any{"name": "a.sh", "content": "#!" + large}, map[string]any{"name": "b.sh", "content": "#!" + large}}
		})}, "at most 65536"},
		{"monitors over 256 KiB", func() []any {
			var monitors []any
			for i := range 7 {
				monitor := customMonitor(fmt.Sprintf("m%d", i), fmt.Sprintf("Condition%d", i))
				monitor["scripts"] = []any{map[string]any{"name": fmt.Sprintf("m%d.sh", i), "content": "#!" + large}}
				monitors = append(monitors, monitor)
			}
			return monitors
		}(), "at most 262144"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := platformdomain.PlatformSpec{Settings: map[string]any{SettingNodeProblemDetector: map[string]any{"enabled": true, "customMonitors": tc.monitors}}}
			_, err := NodeProblemDetectorOf(spec)
			if !errors.Is(err, platformdomain.ErrInvalidSpec) || !strings.Contains(err.Error(), tc.message) {
				t.Errorf("err = %v, want ErrInvalidSpec containing %q", err, tc.message)
			}
		})
	}
}

// Changing the custom monitors while the detector stays on converges directly by redeploying; while
// it is off they are kept without a change, and turning it on or off carries them along.
func TestChangesClassifyCustomMonitors(t *testing.T) {
	applied, _ := Platform{}.SpecFromDeployRequest(deployBody())
	detector := func(enabled bool, monitors ...any) platformdomain.PlatformSpec {
		spec := applied.Clone()
		spec.Settings[SettingNodeProblemDetector] = map[string]any{"enabled": enabled, "customMonitors": monitors}
		return spec
	}
	on, onWithRule := detector(true), detector(true, customMonitor("nic-link", "NICLinkDown"))

	changes, err := Platform{}.Changes(&on, onWithRule)
	if err != nil || changes.Destructive() || len(changes.Blockers) != 0 || changes.Realization != platformdomain.RealizeDeploy ||
		len(changes.Actions) != 1 || changes.Actions[0].Action != "change-node-problem-detector-rules" {
		t.Errorf("add a rule = %+v, %v; want one direct change-node-problem-detector-rules realized by the deploy", changes, err)
	}
	if changes, err = (Platform{}).Changes(&onWithRule, on); err != nil || changes.Destructive() || len(changes.Actions) != 1 {
		t.Errorf("remove a rule = %+v, %v; want one direct action", changes, err)
	}
	if changes, err = (Platform{}).Changes(&onWithRule, onWithRule.Clone()); err != nil || !changes.Empty() {
		t.Errorf("the same rules = %+v, %v; want no change", changes, err)
	}
	off, offWithRule := detector(false), detector(false, customMonitor("nic-link", "NICLinkDown"))
	if changes, err = (Platform{}).Changes(&off, offWithRule); err != nil || !changes.Empty() {
		t.Errorf("a rule while the detector is off = %+v, %v; want no change", changes, err)
	}
	if changes, err = (Platform{}).Changes(&on, offWithRule); err != nil || len(changes.Actions) != 1 || changes.Actions[0].Action != "disable-node-problem-detector" {
		t.Errorf("turn off and add a rule = %+v, %v; want only the disable", changes, err)
	}

	withOperator := on.Clone()
	withOperator.Settings["gpuOperator"] = map[string]any{"enabled": true}
	if changes, err = (Platform{}).Changes(&withOperator, onWithRule); err != nil || len(changes.Blockers) != 1 {
		t.Errorf("change the rules and turn the operator off = %+v, %v; want a blocker", changes, err)
	}
}

// Turning the detector on converges by redeploying; turning it off is destructive and carried out
// by the same redeploy; the boolean and object forms of one value are no change; and a change that
// also turns the GPU Operator off is blocked, since that redeploy would leave the operator running.
func TestChangesClassifyTheNodeProblemDetector(t *testing.T) {
	applied, _ := Platform{}.SpecFromDeployRequest(deployBody())
	enabled := applied.Clone()
	enabled.Settings[SettingNodeProblemDetector] = map[string]any{"enabled": true}

	changes, err := Platform{}.Changes(&applied, enabled)
	if err != nil || changes.Destructive() || len(changes.Unsupported) != 0 || len(changes.Blockers) != 0 ||
		changes.Realization != platformdomain.RealizeDeploy || len(changes.Actions) != 1 ||
		changes.Actions[0].Action != "enable-node-problem-detector" {
		t.Errorf("turn the detector on = %+v, %v; want one direct action realized by the deploy", changes, err)
	}

	changes, err = Platform{}.Changes(&enabled, applied)
	if err != nil || !changes.Destructive() || len(changes.Unsupported) != 0 || len(changes.Blockers) != 0 ||
		changes.Realization != platformdomain.RealizeDeploy || len(changes.Actions) != 1 ||
		changes.Actions[0].Action != "disable-node-problem-detector" {
		t.Errorf("turn the detector off = %+v, %v; want one destructive, supported action realized by the deploy", changes, err)
	}

	shorthand := applied.Clone()
	shorthand.Settings[SettingNodeProblemDetector] = true
	if changes, err = (Platform{}).Changes(&enabled, shorthand); err != nil || !changes.Empty() {
		t.Errorf("true over {enabled: true} = %+v, %v; want no change", changes, err)
	}

	withOperator := applied.Clone()
	withOperator.Settings["gpuOperator"] = map[string]any{"enabled": true}
	changes, err = Platform{}.Changes(&withOperator, enabled)
	if err != nil || !changes.Destructive() ||
		!reflect.DeepEqual(changes.Blockers, []string{"turn the GPU Operator off and change the Node Problem Detector in separate changes"}) {
		t.Errorf("turn the detector on and the operator off = %+v, %v; want a blocked destructive change", changes, err)
	}

	malformed := applied.Clone()
	malformed.Settings[SettingNodeProblemDetector] = map[string]any{"enabled": 1}
	if _, err := (Platform{}).Changes(&applied, malformed); !errors.Is(err, platformdomain.ErrInvalidSpec) {
		t.Errorf("a malformed setting: err = %v, want ErrInvalidSpec", err)
	}
}

// A deployment composes the detector's Job while the Platform wants it or still has it, installing
// or removing it accordingly.
func TestNodeProblemDetectorDeploymentComposesInstallOrRemoval(t *testing.T) {
	off := platformdomain.PlatformSpec{Settings: map[string]any{}}
	on := platformdomain.PlatformSpec{Settings: map[string]any{SettingNodeProblemDetector: true}}
	cases := []struct {
		name                string
		applied             *platformdomain.PlatformSpec
		desired             platformdomain.PlatformSpec
		wantCompose, wantOn bool
	}{
		{name: "first deployment without it", applied: nil, desired: off},
		{name: "first deployment with it", applied: nil, desired: on, wantCompose: true, wantOn: true},
		{name: "kept on", applied: &on, desired: on, wantCompose: true, wantOn: true},
		{name: "turned on", applied: &off, desired: on, wantCompose: true, wantOn: true},
		{name: "turned off", applied: &on, desired: off, wantCompose: true},
		{name: "never had it", applied: &off, desired: off},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			compose, enabled, err := NodeProblemDetectorDeployment(tc.applied, tc.desired)
			if err != nil || compose != tc.wantCompose || enabled != tc.wantOn {
				t.Errorf("NodeProblemDetectorDeployment = compose %v, enabled %v, %v; want %v, %v", compose, enabled, err, tc.wantCompose, tc.wantOn)
			}
		})
	}
}

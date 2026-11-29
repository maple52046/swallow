package kubernetes

import (
	"errors"
	"reflect"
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
		{name: "unknown field", value: map[string]any{"enabled": true, "customMonitors": []any{}}, invalid: true},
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
			if err != nil || got != tc.want {
				t.Errorf("NodeProblemDetectorOf(%v) = %+v, %v; want %+v", tc.value, got, err, tc.want)
			}
		})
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

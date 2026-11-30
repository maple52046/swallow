package kubernetes

import (
	"errors"
	"slices"
	"testing"

	"github.com/maple52046/swallow/internal/core/convergence"
	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// remediationSpec is a Kubernetes spec whose gpuOperator setting is operator and whose Node Problem
// Detector is on when detector is.
func remediationSpec(operator map[string]any, detector bool) platformdomain.PlatformSpec {
	spec, _ := Platform{}.SpecFromDeployRequest(deployBody())
	if operator != nil {
		spec.Settings[settingGPUOperator] = operator
	}
	spec.Settings[SettingNodeProblemDetector] = detector
	return spec
}

// Remediation is on by default exactly when the GPU Operator, its exporter, and the detector are all
// on; false always turns it off; true needs all three and requires it; anything but a boolean is
// refused.
func TestAutoNodeRemediationOfReadsTheSetting(t *testing.T) {
	cases := []struct {
		name     string
		operator map[string]any
		detector bool
		want     bool
		required bool
		invalid  bool
	}{
		{name: "omitted and eligible", operator: map[string]any{"enabled": true, "metricsExporter": true}, detector: true, want: true},
		{name: "null and eligible", operator: map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": nil}, detector: true, want: true},
		{name: "true and eligible", operator: map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": true}, detector: true, want: true, required: true},
		{name: "false and eligible", operator: map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": false}, detector: true},
		{name: "omitted without the detector", operator: map[string]any{"enabled": true, "metricsExporter": true}},
		{name: "omitted without the exporter", operator: map[string]any{"enabled": true}, detector: true},
		{name: "omitted without the operator", detector: true},
		{name: "false without the detector", operator: map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": false}},
		{name: "true without the detector", operator: map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": true}, invalid: true},
		{name: "true without the exporter", operator: map[string]any{"enabled": true, "autoNodeRemediation": true}, detector: true, invalid: true},
		{name: "true with the operator off", operator: map[string]any{"enabled": false, "metricsExporter": true, "autoNodeRemediation": true}, detector: true, invalid: true},
		{name: "not a boolean", operator: map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": "on"}, detector: true, invalid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AutoNodeRemediationOf(remediationSpec(tc.operator, tc.detector))
			if tc.invalid {
				if !errors.Is(err, platformdomain.ErrInvalidSpec) {
					t.Errorf("AutoNodeRemediationOf() err = %v, want ErrInvalidSpec", err)
				}
				return
			}
			if err != nil || got != (AutoNodeRemediation{Enabled: tc.want, Required: tc.required}) {
				t.Errorf("AutoNodeRemediationOf() = %+v, %v; want Enabled %v, Required %v", got, err, tc.want, tc.required)
			}
		})
	}
}

// Remediation taking effect or losing it is destructive in both directions, whatever turns it: its
// own field, or the detector it follows when omitted. A change of the field alone is not a change
// of the GPU Operator, and the GPU Operator change Workflow carries it out; a value that changes
// nothing in effect plans no action.
func TestChangesClassifyAutoNodeRemediation(t *testing.T) {
	eligible := map[string]any{"enabled": true, "metricsExporter": true}
	turnedOff := map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": false}
	required := map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": true}
	actions := func(changes platformdomain.PlatformChanges) []string {
		var names []string
		for _, action := range changes.Actions {
			names = append(names, action.Action)
		}
		return names
	}
	destructive := func(changes platformdomain.PlatformChanges, name string) bool {
		i := slices.IndexFunc(changes.Actions, func(action convergence.PlannedAction) bool { return action.Action == name })
		return i >= 0 && changes.Actions[i].Destructive
	}

	on, off := remediationSpec(eligible, true), remediationSpec(turnedOff, true)
	changes, err := Platform{}.Changes(&on, off)
	if err != nil || !slices.Equal(actions(changes), []string{"disable-auto-node-remediation"}) ||
		!destructive(changes, "disable-auto-node-remediation") || changes.Realization != platformdomain.RealizeGPUOperator {
		t.Errorf("false over the default = %+v, %v; want one destructive action realized by the GPU Operator change", changes, err)
	}
	changes, err = Platform{}.Changes(&off, on)
	if err != nil || !slices.Equal(actions(changes), []string{"enable-auto-node-remediation"}) ||
		!destructive(changes, "enable-auto-node-remediation") || changes.Realization != platformdomain.RealizeGPUOperator {
		t.Errorf("the default over false = %+v, %v; want one destructive action realized by the GPU Operator change", changes, err)
	}

	withoutDetector := remediationSpec(eligible, false)
	changes, err = Platform{}.Changes(&withoutDetector, on)
	if err != nil || !slices.Equal(actions(changes), []string{"enable-auto-node-remediation", "enable-node-problem-detector"}) ||
		!changes.Destructive() || changes.Realization != platformdomain.RealizeDeploy {
		t.Errorf("turn the detector on with remediation omitted = %+v, %v; want remediation enabled too, destructive, by the deploy", changes, err)
	}

	explicit := remediationSpec(required, true)
	if changes, err = (Platform{}).Changes(&on, explicit); err != nil || len(changes.Actions) != 0 {
		t.Errorf("true over the default = %+v, %v; want no action", changes, err)
	}

	invalid := remediationSpec(required, false)
	if _, err := (Platform{}).Changes(&withoutDetector, invalid); !errors.Is(err, platformdomain.ErrInvalidSpec) {
		t.Errorf("true without the detector: err = %v, want ErrInvalidSpec", err)
	}
	if _, err := (Platform{}).Changes(nil, invalid); !errors.Is(err, platformdomain.ErrInvalidSpec) {
		t.Errorf("a new Platform with true without the detector: err = %v, want ErrInvalidSpec", err)
	}
}

// When the last GPU Operator run left remediation off for SR-IOV virtual functions, true over the
// omitted setting plans enable-auto-node-remediation, so a run happens and refuses, instead of a
// spec applied without one. An outcome that remediates, or left it off for another reason, plans
// nothing for that write, and the observation changes no other classification.
func TestChangesObservedPlansARequiredRemediationTheRunLeftOff(t *testing.T) {
	eligible := map[string]any{"enabled": true, "metricsExporter": true}
	required := map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": true}
	turnedOff := map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": false}
	on, explicit, off := remediationSpec(eligible, true), remediationSpec(required, true), remediationSpec(turnedOff, true)
	observed := func(outcome *platformdomain.AutoNodeRemediationOutcome) platformdomain.PlatformObservation {
		return platformdomain.PlatformObservation{GPUOperator: &platformdomain.GPUOperator{RemediationOutcome: outcome}}
	}
	leftOff := observed(&platformdomain.AutoNodeRemediationOutcome{VirtualFunctionServerIDs: []string{"w1"}})

	changes, err := Platform{}.ChangesObserved(&on, explicit, leftOff)
	if err != nil || len(changes.Actions) != 1 || changes.Actions[0].Action != "enable-auto-node-remediation" ||
		!changes.Destructive() || changes.Realization != platformdomain.RealizeGPUOperator {
		t.Errorf("true over the default the run left off = %+v, %v; want a destructive enable realized by the GPU Operator change", changes, err)
	}

	for name, observation := range map[string]platformdomain.PlatformObservation{
		"no GPU Operator record":         {},
		"no outcome yet":                 observed(nil),
		"remediating":                    observed(&platformdomain.AutoNodeRemediationOutcome{Active: true}),
		"off without a virtual function": observed(&platformdomain.AutoNodeRemediationOutcome{VirtualFunctionServerIDs: []string{}}),
	} {
		if changes, err := (Platform{}).ChangesObserved(&on, explicit, observation); err != nil || len(changes.Actions) != 0 {
			t.Errorf("%s: true over the default = %+v, %v; want no action", name, changes, err)
		}
	}

	for name, specs := range map[string][2]platformdomain.PlatformSpec{
		"the spec unchanged":     {on, on},
		"false over the default": {on, off},
		"true already applied":   {explicit, explicit},
	} {
		want, _ := Platform{}.Changes(&specs[0], specs[1])
		got, err := Platform{}.ChangesObserved(&specs[0], specs[1], leftOff)
		if err != nil || !slices.Equal(got.Actions, want.Actions) || got.Realization != want.Realization {
			t.Errorf("%s with the run's outcome = %+v, %v; want Changes' %+v", name, got, err, want)
		}
	}
}

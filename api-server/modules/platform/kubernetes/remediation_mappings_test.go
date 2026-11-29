package kubernetes

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// mappingsSpec is an eligible Kubernetes spec (operator, exporter, and detector on) with the given
// remediationMappings value.
func mappingsSpec(mappings any) platformdomain.PlatformSpec {
	return remediationSpec(map[string]any{"enabled": true, "metricsExporter": true, "remediationMappings": mappings}, true)
}

// A mapping is read as written, its null fields dropped and its integers made ints; omitted, null,
// and empty are none.
func TestRemediationMappingsOfReadsTheMappings(t *testing.T) {
	for _, empty := range []any{nil, []any{}} {
		if got, err := RemediationMappingsOf(mappingsSpec(empty)); got != nil || err != nil {
			t.Errorf("RemediationMappingsOf(%v) = %v, %v; want none", empty, got, err)
		}
	}
	got, err := RemediationMappingsOf(mappingsSpec([]any{
		map[string]any{
			"nodeCondition": "AMDGPUUncorrectableEccError", "physicalActionNeeded": true, "skipRebootStep": nil,
			"notifyRemediationMessage": "Replace the GPU, then label the node to resume.",
			"recoveryPolicy":           map[string]any{"maxAllowedRunsPerWindow": float64(2), "windowSize": "2h"},
			"validationTestsProfile":   map[string]any{"framework": "RVS", "recipe": "gst_stress", "iterations": float64(3), "stopOnFailure": false, "timeoutSeconds": float64(3600)},
		},
		map[string]any{"nodeCondition": "NICLinkDown", "recoveryPolicy": map[string]any{"windowSize": nil}},
	}))
	want := []map[string]any{
		{
			"nodeCondition": "AMDGPUUncorrectableEccError", "physicalActionNeeded": true,
			"notifyRemediationMessage": "Replace the GPU, then label the node to resume.",
			"recoveryPolicy":           map[string]any{"maxAllowedRunsPerWindow": 2, "windowSize": "2h"},
			"validationTestsProfile":   map[string]any{"framework": "RVS", "recipe": "gst_stress", "iterations": 3, "stopOnFailure": false, "timeoutSeconds": 3600},
		},
		{"nodeCondition": "NICLinkDown"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("RemediationMappingsOf = %v, %v; want %v", got, err, want)
	}
}

// Every rule of platforms.md "Remediation Mappings" refuses the write as an invalid spec. The
// message rules keep the operator's shell script and its Workflow controller from reading the
// message as code.
func TestRemediationMappingsOfRefusesInvalidMappings(t *testing.T) {
	mapping := func(fields map[string]any) []any {
		item := map[string]any{"nodeCondition": "NICLinkDown"}
		for key, value := range fields {
			item[key] = value
		}
		return []any{item}
	}
	cases := []struct {
		name     string
		mappings any
		message  string
	}{
		{"not an array", map[string]any{}, "remediationMappings must be an array"},
		{"too many", make([]any, 33), "at most 32"},
		{"not an object", []any{"NICLinkDown"}, "remediationMappings[0] must be an object"},
		{"no condition", []any{map[string]any{"skipRebootStep": true}}, "nodeCondition is required"},
		{"a malformed condition", mapping(map[string]any{"nodeCondition": "nic-down"}), "nodeCondition must be"},
		{"a kubelet condition", mapping(map[string]any{"nodeCondition": "Ready"}), "Kubernetes sets"},
		{"a duplicate condition", []any{map[string]any{"nodeCondition": "A"}, map[string]any{"nodeCondition": "A"}}, `"A" has another mapping`},
		{"an unknown field", mapping(map[string]any{"workflowTemplate": "mine"}), `has no field "workflowTemplate"`},
		{"a flag that is not a boolean", mapping(map[string]any{"physicalActionNeeded": "yes"}), "physicalActionNeeded must be true or false"},
		{"a single quote", mapping(map[string]any{"notifyRemediationMessage": "it's broken"}), "single quote"},
		{"braces", mapping(map[string]any{"notifyRemediationMessage": "{{workflow.name}}"}), "brace"},
		{"a line break", mapping(map[string]any{"notifyRemediationMessage": "a\nb"}), "control character"},
		{"a long message", mapping(map[string]any{"notifyRemediationMessage": strings.Repeat("x", 513)}), "at most 512"},
		{"a policy that is not an object", mapping(map[string]any{"recoveryPolicy": "3/15m"}), "recoveryPolicy must be an object"},
		{"a fractional run count", mapping(map[string]any{"recoveryPolicy": map[string]any{"maxAllowedRunsPerWindow": 1.5}}), "integer from 1 to 100"},
		{"zero runs", mapping(map[string]any{"recoveryPolicy": map[string]any{"maxAllowedRunsPerWindow": float64(0)}}), "integer from 1 to 100"},
		{"a short window", mapping(map[string]any{"recoveryPolicy": map[string]any{"windowSize": "30s"}}), "duration from 1m to 168h"},
		{"a window that is not a duration", mapping(map[string]any{"recoveryPolicy": map[string]any{"windowSize": "1 day"}}), "duration from 1m to 168h"},
		{"an unknown policy field", mapping(map[string]any{"recoveryPolicy": map[string]any{"cooldown": "5m"}}), `has no field "cooldown"`},
		{"another framework", mapping(map[string]any{"validationTestsProfile": map[string]any{"framework": "AGFHC"}}), `framework must be "RVS"`},
		{"a malformed recipe", mapping(map[string]any{"validationTestsProfile": map[string]any{"recipe": "gst single"}}), "recipe must be"},
		{"a short timeout", mapping(map[string]any{"validationTestsProfile": map[string]any{"timeoutSeconds": float64(10)}}), "integer from 60 to 86400"},
		{"too many iterations", mapping(map[string]any{"validationTestsProfile": map[string]any{"iterations": float64(101)}}), "integer from 1 to 100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RemediationMappingsOf(mappingsSpec(tc.mappings))
			if !errors.Is(err, platformdomain.ErrInvalidSpec) || !strings.Contains(err.Error(), tc.message) {
				t.Errorf("err = %v, want ErrInvalidSpec containing %q", err, tc.message)
			}
		})
	}
	invalid := mappingsSpec([]any{map[string]any{"nodeCondition": "Ready"}})
	if _, err := (Platform{}).Changes(nil, invalid); !errors.Is(err, platformdomain.ErrInvalidSpec) {
		t.Errorf("creating with an invalid mapping: err = %v, want ErrInvalidSpec", err)
	}
}

// Changing the mappings while remediation stays on is one destructive action the GPU Operator's
// Workflow carries out, never a change-gpu-operator; while it is off they change nothing; and when
// remediation turns on or off they ride along with that action.
func TestChangesClassifyRemediationMappings(t *testing.T) {
	ecc := []any{map[string]any{"nodeCondition": "AMDGPUUncorrectableEccError", "physicalActionNeeded": true}}
	none, some := mappingsSpec(nil), mappingsSpec(ecc)
	changes, err := Platform{}.Changes(&none, some)
	if err != nil || !changes.Destructive() || changes.Realization != platformdomain.RealizeGPUOperator ||
		len(changes.Actions) != 1 || changes.Actions[0].Action != "change-remediation-mappings" {
		t.Errorf("add a mapping = %+v, %v; want one destructive change-remediation-mappings by the GPU Operator's Workflow", changes, err)
	}
	if changes, err = (Platform{}).Changes(&some, mappingsSpec([]any{map[string]any{"nodeCondition": "AMDGPUUncorrectableEccError", "physicalActionNeeded": true, "skipRebootStep": nil}})); err != nil || !changes.Empty() {
		t.Errorf("the same mapping with a null field = %+v, %v; want no change", changes, err)
	}

	off := func(mappings any) platformdomain.PlatformSpec {
		return remediationSpec(map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": false, "remediationMappings": mappings}, true)
	}
	offNone, offSome := off(nil), off(ecc)
	if changes, err = (Platform{}).Changes(&offNone, offSome); err != nil || !changes.Empty() {
		t.Errorf("a mapping while remediation is off = %+v, %v; want no action", changes, err)
	}
	if changes, err = (Platform{}).Changes(&offNone, some); err != nil || len(changes.Actions) != 1 || changes.Actions[0].Action != "enable-auto-node-remediation" {
		t.Errorf("turn remediation on with a mapping = %+v, %v; want only the enable", changes, err)
	}
}

package tests

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/maple52046/swallow/modules/platform/kubernetes"
)

// A custom monitor may not declare a condition type a built-in monitor sets, so the types the
// kubernetes module reserves are exactly those the detector's roles ship: the upstream monitors' and
// the AMD release's.
func TestCustomMonitorsReserveTheConditionTypesTheRolesSet(t *testing.T) {
	var shipped []string
	for _, source := range []struct{ file, key string }{
		{"../modules/shared/roles/node_problem_detector/defaults/main.yml", "node_problem_detector_conditions"},
		{"../modules/accelerator/amd/roles/amd_gpu_operator/defaults/main.yml", "amd_gpu_operator_npd_conditions"},
	} {
		content, err := os.ReadFile(source.file)
		if err != nil {
			t.Fatal(err)
		}
		var defaults map[string]any
		if err := yaml.Unmarshal(content, &defaults); err != nil {
			t.Fatalf("%s: %v", source.file, err)
		}
		listed, ok := defaults[source.key].([]any)
		if !ok {
			t.Fatalf("%s has no list %s", source.file, source.key)
		}
		for _, condition := range listed {
			shipped = append(shipped, condition.(string))
		}
	}
	reserved := kubernetes.DetectorConditionTypes()
	slices.Sort(shipped)
	slices.Sort(reserved)
	if !slices.Equal(reserved, shipped) {
		t.Errorf("the kubernetes module reserves %v, the roles set %v", reserved, shipped)
	}
}

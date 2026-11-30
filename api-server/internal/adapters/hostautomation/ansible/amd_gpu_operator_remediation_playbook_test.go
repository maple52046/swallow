package ansible

import (
	"archive/tar"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Auto Node Remediation (platform-deployment.md §2.3.5) is the GPU Operator's own remediation of
// the nodes the Node Problem Detector's AMD GPU checks report. The amd_gpu_operator role turns it on
// and off from swallow_amd_gpu_operator_auto_node_remediation, refuses an Argo Workflows or a GPU it
// cannot use before anything changes, and removes only what swallow created.

// chartFile returns the content of name in the bundled GPU Operator chart archive.
func chartFile(t *testing.T, name string) []byte {
	t.Helper()
	file, err := os.Open(filepath.Join(roleDir(t, "amd_gpu_operator"), "files", "gpu-operator-charts-v1.5.1.tgz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	entries := tar.NewReader(unzipped)
	for {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			t.Fatalf("the chart archive has no %s", name)
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == name {
			content, err := io.ReadAll(entries)
			if err != nil {
				t.Fatal(err)
			}
			return content
		}
	}
}

// The role pins what the bundled chart ships: the controller image of its remediation values, the
// Argo CRDs under the directory it extracts (with the components it strips), and the PCI device ids
// the chart's Node Feature Discovery marks as AMD virtual functions. Every image remediation runs
// is declared in the module's artifacts, argoexec at the controller's tag included.
func TestAutoNodeRemediationPinsWhatTheBundledChartShips(t *testing.T) {
	defaults := readRoleDefaults(t, "amd_gpu_operator")
	images := defaults["amd_gpu_operator_remediation_images"].(map[string]any)["v1.5.1"].(map[string]any)

	var values struct {
		Remediation struct {
			Controller struct {
				Image string `yaml:"image"`
			} `yaml:"controller"`
		} `yaml:"remediation"`
	}
	if err := yaml.Unmarshal(chartFile(t, "gpu-operator-charts/values.yaml"), &values); err != nil {
		t.Fatal(err)
	}
	if images["controller"] != values.Remediation.Controller.Image {
		t.Errorf("controller image %v, the chart ships %s", images["controller"], values.Remediation.Controller.Image)
	}

	dir, _ := defaults["amd_gpu_operator_argo_crd_dir"].(string)
	crds := remediationTasks(t, "remediation_crds.yml")
	if want := fmt.Sprintf("--strip-components=%d", strings.Count(dir, "/")+1); !strings.Contains(crds, want) {
		t.Errorf("remediation_crds.yml does not strip the %d components of %s", strings.Count(dir, "/")+1, dir)
	}
	var names []string
	for _, file := range []string{"clusterworkflowtemplate", "cronworkflow", "workflow", "workflowartifactgctask",
		"workfloweventbinding", "workflowtaskresult", "workflowtaskset", "workflowtemplate"} {
		var crd struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		if err := yaml.Unmarshal(chartFile(t, dir+"/"+file+"-crd.yaml"), &crd); err != nil || crd.Kind != "CustomResourceDefinition" {
			t.Fatalf("%s/%s-crd.yaml: kind %q, %v", dir, file, crd.Kind, err)
		}
		names = append(names, crd.Metadata.Name)
	}
	if listed := fmt.Sprint(defaults["amd_gpu_operator_argo_crds"]); listed != fmt.Sprint(names) {
		t.Errorf("amd_gpu_operator_argo_crds = %s, the chart's CRDs are %v", listed, names)
	}

	rule := string(chartFile(t, "gpu-operator-charts/templates/gpu-nfd-default-rule.yaml"))
	start, end := strings.Index(rule, "- name: amd-vgpu"), strings.Index(rule, "- name: amd-gpu\n")
	if start < 0 || end < start {
		t.Fatal("the chart's NFD rule has no amd-vgpu rule before its amd-gpu rule")
	}
	var marked []string
	for _, match := range regexp.MustCompile(`device: \{op: In, value: \["([0-9a-f]{4})"\]\}`).FindAllStringSubmatch(rule[start:end], -1) {
		marked = append(marked, "0x"+match[1])
	}
	var pinned []string
	for _, id := range defaults["amd_gpu_operator_vf_device_ids"].([]any) {
		pinned = append(pinned, id.(string))
	}
	slices.Sort(marked)
	slices.Sort(pinned)
	if len(marked) == 0 || !slices.Equal(marked, pinned) {
		t.Errorf("amd_gpu_operator_vf_device_ids = %v, the chart marks %v as virtual functions", pinned, marked)
	}

	module, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(roleDir(t, "amd_gpu_operator"))), "module.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Artifacts struct {
			Images []string `json:"images"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(module, &manifest); err != nil {
		t.Fatal(err)
	}
	controller := images["controller"].(string)
	argoexec := "quay.io/argoproj/argoexec:" + controller[strings.LastIndex(controller, ":")+1:]
	for _, image := range []string{controller, images["tester"].(string), argoexec} {
		if !slices.Contains(manifest.Artifacts.Images, image) {
			t.Errorf("module.json does not declare %s", image)
		}
	}
}

func remediationTasks(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(roleDir(t, "amd_gpu_operator"), "tasks", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// The release runs the remediation controller exactly when the DeviceConfig turns remediation on,
// never installs the Argo CRDs itself, and the DeviceConfig names swallow's mappings and pins the
// test runner while keeping AMD's drain policy.
func TestGPUOperatorReleaseAndDeviceConfigTurnRemediationOnTogether(t *testing.T) {
	templates := filepath.Join(roleDir(t, "amd_gpu_operator"), "templates")
	for _, wanted := range []bool{false, true} {
		t.Run(fmt.Sprintf("wanted %v", wanted), func(t *testing.T) {
			run := newPlayRun(t, "amd_gpu_operator", `- hosts: localhost
  gather_facts: false
  vars_files:
    - `+absPath(t, filepath.Join(roleDir(t, "amd_gpu_operator"), "defaults", "main.yml"))+`
  tasks:
    - ansible.builtin.debug:
        msg: "VALUES={{ lookup('ansible.builtin.template', '`+absPath(t, filepath.Join(templates, "values.yaml.j2"))+`') | from_yaml | to_json }}"
    - ansible.builtin.debug:
        msg: "DEVICECONFIG={{ lookup('ansible.builtin.template', '`+absPath(t, filepath.Join(templates, "deviceconfig.yaml.j2"))+`') | from_yaml | to_json }}"
`)
			output, _, failed := run.run(map[string]any{
				"amd_gpu_operator_remediation_wanted":       wanted,
				"swallow_amd_gpu_operator_version":          "v1.5.1",
				"swallow_amd_gpu_operator_images":           map[string]any{"utils": "u", "devicePlugin": "d", "nodeLabeller": "n", "metricsExporter": "m", "draDriver": ""},
				"swallow_amd_gpu_operator_allocation_mode":  "device-plugin",
				"swallow_amd_gpu_operator_resource_naming":  "single",
				"swallow_amd_gpu_operator_node_labeller":    true,
				"swallow_amd_gpu_operator_metrics_exporter": true,
			})
			if failed != 0 {
				t.Fatalf("the play failed:\n%s", output)
			}
			release := debugJSON(t, output, "VALUES=")["remediation"]
			want := map[string]any{"enabled": wanted, "installCRDs": false}
			if wanted {
				want["controller"] = map[string]any{"image": "quay.io/argoproj/workflow-controller:v4.0.3"}
			}
			if !reflect.DeepEqual(release, want) {
				t.Errorf("release remediation = %v, want %v", release, want)
			}
			workflow, present := debugJSON(t, output, "DEVICECONFIG=")["spec"].(map[string]any)["remediationWorkflow"]
			if !wanted {
				if present {
					t.Errorf("the DeviceConfig turns remediation on without it: %v", workflow)
				}
				return
			}
			if want := map[string]any{
				"enable": true, "config": map[string]any{"name": "swallow-remediation-mappings"},
				"testerImage": "docker.io/rocm/test-runner:v1.5.1", "ttlForFailedWorkflows": "24h",
			}; !reflect.DeepEqual(workflow, want) {
				t.Errorf("remediationWorkflow = %v, want %v", workflow, want)
			}
		})
	}
}

// Every condition of the detector's AMD GPU checks starts the operator's default Workflow, which
// validates the node with RVS; the reboot step is skipped exactly when the nodes run from RAM.
func TestRemediationMappingsSendEveryAMDConditionToTheDefaultWorkflow(t *testing.T) {
	defaults := readRoleDefaults(t, "amd_gpu_operator")
	for _, ram := range []bool{false, true} {
		t.Run(fmt.Sprintf("RAM %v", ram), func(t *testing.T) {
			run := newPlayRun(t, "amd_gpu_operator", `- hosts: localhost
  gather_facts: false
  vars_files:
    - `+absPath(t, filepath.Join(roleDir(t, "amd_gpu_operator"), "defaults", "main.yml"))+`
  tasks:
    - ansible.builtin.debug:
        msg: "MAPPINGS={{ lookup('ansible.builtin.template', '`+absPath(t, filepath.Join(roleDir(t, "amd_gpu_operator"), "templates", "remediation-mappings.yaml.j2"))+`') | from_yaml | to_json }}"
`)
			output, _, failed := run.run(map[string]any{"swallow_amd_gpu_operator_ephemeral_root": ram})
			if failed != 0 {
				t.Fatalf("the play failed:\n%s", output)
			}
			configMap := debugJSON(t, output, "MAPPINGS=")
			metadata := configMap["metadata"].(map[string]any)
			if metadata["name"] != "swallow-remediation-mappings" || metadata["namespace"] != "kube-amd-gpu" ||
				metadata["labels"].(map[string]any)["app.kubernetes.io/managed-by"] != "swallow" {
				t.Errorf("metadata = %v", metadata)
			}
			var mappings []map[string]any
			if err := yaml.Unmarshal([]byte(configMap["data"].(map[string]any)["workflow"].(string)), &mappings); err != nil {
				t.Fatalf("data.workflow: %v", err)
			}
			var conditions []any
			for _, mapping := range mappings {
				conditions = append(conditions, mapping["nodeCondition"])
				want := map[string]any{
					"nodeCondition": mapping["nodeCondition"], "workflowTemplate": "default-template",
					"validationTestsProfile": map[string]any{"framework": "RVS", "recipe": "gst_single", "iterations": 1,
						"stopOnFailure": true, "timeoutSeconds": 600},
					"physicalActionNeeded": false,
					"recoveryPolicy":       map[string]any{"maxAllowedRunsPerWindow": 3, "windowSize": "15m"},
					"skipRebootStep":       ram,
				}
				if !reflect.DeepEqual(mapping, want) {
					t.Errorf("mapping = %v, want %v", mapping, want)
				}
			}
			if fmt.Sprint(conditions) != fmt.Sprint(defaults["amd_gpu_operator_npd_conditions"]) {
				t.Errorf("mapped conditions %v, the AMD checks set %v", conditions, defaults["amd_gpu_operator_npd_conditions"])
			}
		})
	}
}

// A spec's remediation mapping replaces the built-in mapping of its condition, or adds one for a
// custom monitor's condition, and takes the built-in values for the fields it omits; a node that runs
// from RAM never reboots, whatever the mapping says.
func TestRemediationMappingsMergeTheSpecsMappings(t *testing.T) {
	defaults := readRoleDefaults(t, "amd_gpu_operator")
	mappings, err := json.Marshal([]map[string]any{
		{"nodeCondition": "AMDGPUKernelCrash", "physicalActionNeeded": true, "recoveryPolicy": map[string]any{"maxAllowedRunsPerWindow": 1}},
		{"nodeCondition": "NicLinkDown", "skipRebootStep": true, "notifyRemediationMessage": "Check the NIC cabling.",
			"validationTestsProfile": map[string]any{"recipe": "gst_stress", "iterations": 2}},
		{"nodeCondition": "GpuLinkDown"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ram := range []bool{false, true} {
		t.Run(fmt.Sprintf("RAM %v", ram), func(t *testing.T) {
			rendered := filepath.Join(t.TempDir(), "remediation-mappings.yaml")
			run := newPlayRun(t, "amd_gpu_operator", `- hosts: localhost
  gather_facts: false
  vars_files:
    - `+absPath(t, filepath.Join(roleDir(t, "amd_gpu_operator"), "defaults", "main.yml"))+`
  tasks:
    - ansible.builtin.template:
        src: `+absPath(t, filepath.Join(roleDir(t, "amd_gpu_operator"), "templates", "remediation-mappings.yaml.j2"))+`
        dest: `+rendered+`
`)
			output, _, failed := run.run(map[string]any{
				"swallow_amd_gpu_operator_ephemeral_root":       ram,
				"swallow_amd_gpu_operator_remediation_mappings": base64.StdEncoding.EncodeToString(mappings),
			})
			if failed != 0 {
				t.Fatalf("the play failed:\n%s", output)
			}
			raw, err := os.ReadFile(rendered)
			if err != nil {
				t.Fatal(err)
			}
			var configMap struct {
				Data struct {
					Workflow string `yaml:"workflow"`
				} `yaml:"data"`
			}
			if err := yaml.Unmarshal(raw, &configMap); err != nil {
				t.Fatalf("%v\n%s", err, raw)
			}
			var got []map[string]any
			if err := yaml.Unmarshal([]byte(configMap.Data.Workflow), &got); err != nil {
				t.Fatalf("data.workflow: %v", err)
			}
			builtIn := func(condition string, changes map[string]any) map[string]any {
				mapping := map[string]any{
					"nodeCondition": condition, "workflowTemplate": "default-template",
					"validationTestsProfile": map[string]any{"framework": "RVS", "recipe": "gst_single", "iterations": 1,
						"stopOnFailure": true, "timeoutSeconds": 600},
					"physicalActionNeeded": false,
					"recoveryPolicy":       map[string]any{"maxAllowedRunsPerWindow": 3, "windowSize": "15m"},
					"skipRebootStep":       ram,
				}
				for key, value := range changes {
					mapping[key] = value
				}
				return mapping
			}
			var want []map[string]any
			for _, condition := range defaults["amd_gpu_operator_npd_conditions"].([]any) {
				if condition != "AMDGPUKernelCrash" {
					want = append(want, builtIn(condition.(string), nil))
				}
			}
			want = append(want,
				builtIn("AMDGPUKernelCrash", map[string]any{"physicalActionNeeded": true,
					"recoveryPolicy": map[string]any{"maxAllowedRunsPerWindow": 1, "windowSize": "15m"}}),
				builtIn("NicLinkDown", map[string]any{"skipRebootStep": true, "notifyRemediationMessage": "Check the NIC cabling.",
					"validationTestsProfile": map[string]any{"framework": "RVS", "recipe": "gst_stress", "iterations": 2,
						"stopOnFailure": true, "timeoutSeconds": 600}}),
				builtIn("GpuLinkDown", nil))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("mappings =\n%v\nwant\n%v", got, want)
			}
		})
	}
}

// remediationPreflight runs remediation_preflight against the fake cluster, after the tasks in
// before, with remediation wanted or not, the operator present or not, and the role variables in
// vars, then prints WANTED=, whether remediation is still wanted.
func remediationPreflight(t *testing.T, tools *fakeClusterTools, before string, wanted, present bool, vars map[string]any) (string, int, []string) {
	t.Helper()
	params := map[string]any{
		"amd_gpu_operator_kubectl": filepath.Join(tools.dir, "kubectl"),
		"amd_gpu_operator_present": present,
	}
	for name, value := range vars {
		params[name] = value
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	run := newPlayRun(t, "amd_gpu_operator", fmt.Sprintf(`- hosts: localhost
  gather_facts: false
  tasks:%s
    - ansible.builtin.set_fact:
        amd_gpu_operator_remediation_wanted: %t
    - ansible.builtin.include_role:
        name: amd_gpu_operator
        tasks_from: remediation_preflight
      vars: %s
    - ansible.builtin.debug:
        msg: "WANTED={{ amd_gpu_operator_remediation_wanted | bool | to_json }}"
`, before, wanted, encoded))
	output, _, failed := run.run(map[string]any{"ansible_python_interpreter": "/usr/bin/python3"})
	raw, _ := os.ReadFile(filepath.Join(tools.dir, "calls.log"))
	return output, failed, strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// An Argo CRD without swallow's label, or a fixed-name cluster role of another release, belongs to
// an Argo Workflows swallow did not install: remediation is refused, and only while it is wanted.
func TestAutoNodeRemediationRefusesAnArgoWorkflowsSwallowDidNotInstall(t *testing.T) {
	crd := func(name string, ours bool) map[string]any {
		labels := map[string]any{}
		if ours {
			labels["app.kubernetes.io/managed-by"] = "swallow"
		}
		return map[string]any{"kind": "CustomResourceDefinition", "metadata": map[string]any{"name": name, "labels": labels}}
	}
	clusterRole := func(name, release string) map[string]any {
		return map[string]any{"kind": "ClusterRole", "metadata": map[string]any{"name": name, "annotations": map[string]any{
			"meta.helm.sh/release-name": release, "meta.helm.sh/release-namespace": "kube-amd-gpu",
		}}}
	}
	ours := []map[string]any{crd("workflows.argoproj.io", true), clusterRole("argo-cluster-role", "amd-gpu-operator")}
	cases := []struct {
		name    string
		items   []map[string]any
		wanted  bool
		refused string
	}{
		{name: "nothing yet", wanted: true},
		{name: "Swallow's own", items: ours, wanted: true},
		{name: "a CRD without Swallow's label", items: append(slices.Clone(ours), crd("workflowtemplates.argoproj.io", false)),
			wanted: true, refused: "CustomResourceDefinition workflowtemplates.argoproj.io"},
		{name: "a cluster role of another release", items: append(slices.Clone(ours), clusterRole("argo-aggregate-to-view", "argo")),
			wanted: true, refused: "ClusterRole argo-aggregate-to-view"},
		{name: "another Argo while remediation stays off", items: append(slices.Clone(ours), crd("workflowtemplates.argoproj.io", false))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools := newFakeClusterTools(t, map[string]any{"argo.json": map[string]any{"kind": "List", "items": tc.items}})
			output, failed, _ := remediationPreflight(t, tools, "", tc.wanted, true, nil)
			if refused := failed != 0; refused != (tc.refused != "") {
				t.Fatalf("refused = %v, want %v:\n%s", refused, tc.refused != "", output)
			}
			if tc.refused != "" && !strings.Contains(output, "[argo_workflows_conflict] the cluster has "+tc.refused+",") {
				t.Errorf("output does not refuse %s:\n%s", tc.refused, output)
			}
		})
	}
}

// Turning remediation off or removing the operator deletes swallow's Argo CRDs and every Workflow
// with them, so either waits for no remediation to be unfinished; keeping it on does not look.
func TestAutoNodeRemediationWaitsForARunningRemediationBeforeItGoes(t *testing.T) {
	argo := map[string]any{"kind": "List", "items": []map[string]any{{"kind": "CustomResourceDefinition",
		"metadata": map[string]any{"name": "workflows.argoproj.io", "labels": map[string]any{"app.kubernetes.io/managed-by": "swallow"}}}}}
	workflow := func(name, phase string) map[string]any {
		item := map[string]any{"metadata": map[string]any{"name": name}}
		if phase != "" {
			item["status"] = map[string]any{"phase": phase}
		}
		return item
	}
	cases := []struct {
		name            string
		wanted, present bool
		runs            []map[string]any
		refused         string
	}{
		{name: "turning it off while one runs", present: true,
			runs: []map[string]any{workflow("gpu-01-a", "Running"), workflow("gpu-02-b", "Succeeded")}, refused: "(gpu-01-a in kube-amd-gpu). Turning Auto Node Remediation off"},
		{name: "removing the operator while one is pending", runs: []map[string]any{workflow("gpu-01-a", "")},
			refused: "(gpu-01-a in kube-amd-gpu). Removing the operator"},
		{name: "turning it off after every one finished", present: true,
			runs: []map[string]any{workflow("a", "Succeeded"), workflow("b", "Failed"), workflow("c", "Error")}},
		{name: "keeping it on while one runs", wanted: true, present: true, runs: []map[string]any{workflow("gpu-01-a", "Running")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools := newFakeClusterTools(t, map[string]any{"argo.json": argo, "workflows.json": map[string]any{"items": tc.runs}})
			output, failed, calls := remediationPreflight(t, tools, "", tc.wanted, tc.present, nil)
			if refused := failed != 0; refused != (tc.refused != "") {
				t.Fatalf("refused = %v, want %v:\n%s", refused, tc.refused != "", output)
			}
			if tc.refused != "" && !strings.Contains(output, "[remediation_in_progress] the GPU Operator is still remediating "+tc.refused) {
				t.Errorf("output does not refuse with %q:\n%s", tc.refused, output)
			}
			if tc.wanted {
				wantCalls(t, calls, nil, []string{"get workflows.argoproj.io"})
			} else {
				wantCalls(t, calls, []string{"kubectl -n kube-amd-gpu get workflows.argoproj.io -l workflows.argoproj.io/controller-instanceid=amd-gpu-operator-remediation-workflow -o json"}, nil)
			}
		})
	}
}

// A target that reaches an AMD GPU through an SR-IOV virtual function leaves remediation off, and
// refuses the change before the cluster changes when the spec requires remediation; a physical AMD
// GPU, or another vendor's device with the same id, does neither.
func TestAutoNodeRemediationStaysOffOnATargetWithAVirtualFunction(t *testing.T) {
	virtual := map[string][2]string{"0000:01:00.0": {"0x1002", "0x74b6"}, "0000:02:00.0": {"0x8086", "0x1533"}}
	physical := map[string][2]string{"0000:01:00.0": {"0x1002", "0x740c"}, "0000:03:00.0": {"0x8086", "0x74b6"}}
	cases := []struct {
		name       string
		devices    map[string][2]string
		required   bool
		refused    bool
		stillWants bool
	}{
		{name: "an MI308X virtual function, by default", devices: virtual},
		{name: "an MI308X virtual function, required", devices: virtual, required: true, refused: true},
		{name: "a physical MI250X, by default", devices: physical, stillWants: true},
		{name: "a physical MI250X, required", devices: physical, required: true, stillWants: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pci := t.TempDir()
			for address, ids := range tc.devices {
				if err := os.MkdirAll(filepath.Join(pci, address), 0o755); err != nil {
					t.Fatal(err)
				}
				for name, value := range map[string]string{"vendor": ids[0], "device": ids[1]} {
					if err := os.WriteFile(filepath.Join(pci, address, name), []byte(value+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			tools := newFakeClusterTools(t, nil)
			output, failed, calls := remediationPreflight(t, tools, `
    - ansible.builtin.set_fact:
        amd_gpu_operator_node_name: gpu-01
    - ansible.builtin.include_role:
        name: amd_gpu_operator
        tasks_from: host_sriov
      vars:
        amd_gpu_operator_pci_devices_dir: `+pci, true, true, map[string]any{"amd_gpu_operator_remediation_required": tc.required})
			if refused := failed != 0; refused != tc.refused {
				t.Fatalf("refused = %v, want %v:\n%s", refused, tc.refused, output)
			}
			if tc.refused {
				if !strings.Contains(output, "[auto_node_remediation_unsupported] gpu-01 reaches its AMD GPUs through an SR-IOV virtual function") {
					t.Errorf("output does not name gpu-01:\n%s", output)
				}
				wantCalls(t, calls, nil, []string{"kubectl"})
				return
			}
			if wants := debugJSON(t, output, "WANTED=")["value"]; wants != tc.stillWants {
				t.Errorf("remediation still wanted = %v, want %v", wants, tc.stillWants)
			}
		})
	}
}

// A successful run hands Swallow whether the operator now remediates the managed nodes and the
// targets, by serverId, on which a virtual function left remediation off; a run without a result
// path writes nothing. The configure playbook reports it after the detector's play, on the controller.
func TestGPUOperatorRunReportsItsAutoNodeRemediationOutcome(t *testing.T) {
	var plays []struct {
		Name  string `yaml:"name"`
		Hosts string `yaml:"hosts"`
	}
	readYAML(t, shippedFile(t, "configure-amd-gpu-operator.yml"), &plays)
	names := make([]string, len(plays))
	for i, play := range plays {
		names[i] = play.Name
	}
	report := slices.Index(names, "Report the run's outcome to Swallow")
	detector := slices.Index(names, "Run the Node Problem Detector's AMD GPU checks on the managed nodes")
	if report < 0 || detector < 0 || report < detector || plays[report].Hosts != "amd_gpu_operator_controller" {
		t.Fatalf("plays = %v, want the report on the controller after the detector's play", names)
	}

	cases := []struct {
		name    string
		wanted  bool
		devices map[string][]string
		noPath  bool
		want    map[string]any
	}{
		{
			name: "remediating", wanted: true, devices: map[string][]string{"localhost": {}, "srv-b": {}},
			want: map[string]any{"active": true, "virtualFunctionServerIds": []any{}},
		},
		{
			name: "left off for a virtual function", devices: map[string][]string{"localhost": {}, "srv-b": {"0x74b6"}},
			want: map[string]any{"active": false, "virtualFunctionServerIds": []any{"srv-b"}},
		},
		{
			name: "not wanted", devices: map[string][]string{},
			want: map[string]any{"active": false, "virtualFunctionServerIds": []any{}},
		},
		{name: "without a result path", wanted: true, devices: map[string][]string{}, noPath: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := newPlayRun(t, "amd_gpu_operator", fmt.Sprintf(`- hosts: all
  gather_facts: false
  tasks:
    - ansible.builtin.set_fact:
        amd_gpu_operator_vf_devices: "{{ devices[inventory_hostname] }}"
      when: inventory_hostname in devices
- hosts: localhost
  gather_facts: false
  tasks:
    - ansible.builtin.set_fact:
        amd_gpu_operator_remediation_wanted: %t
    - ansible.builtin.include_role:
        name: amd_gpu_operator
        tasks_from: report
`, tc.wanted))
			run.inventory = "localhost,srv-b,"
			result := filepath.Join(run.dir, "result.json")
			vars := map[string]any{"devices": tc.devices, "ansible_python_interpreter": "/usr/bin/python3"}
			if !tc.noPath {
				vars["swallow_result_path"] = result
			}
			output, _, failed := run.run(vars)
			if failed != 0 {
				t.Fatalf("the play failed:\n%s", output)
			}
			raw, err := os.ReadFile(result)
			if tc.noPath {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("a run without a result path wrote %s (err %v)", raw, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("result %s: %v", raw, err)
			}
			if !reflect.DeepEqual(got, map[string]map[string]any{"autoNodeRemediation": tc.want}) {
				t.Errorf("result = %s, want autoNodeRemediation %v", raw, tc.want)
			}
		})
	}
}

// Removing remediation deletes swallow's mappings, the operator's record while the operator runs,
// and only the Argo CRDs swallow labelled.
func TestAutoNodeRemediationRemovesOnlyWhatSwallowCreated(t *testing.T) {
	cases := []struct {
		name     string
		present  bool
		owned    []string
		want     []string
		unwanted []string
	}{
		{
			name: "turned off", present: true, owned: []string{"workflows.argoproj.io", "workflowtemplates.argoproj.io"},
			want: []string{
				"kubectl -n kube-amd-gpu delete configmap swallow-remediation-mappings --ignore-not-found",
				"kubectl -n kube-amd-gpu delete remediationworkflowstatuses.amd.com default --ignore-not-found",
				"kubectl delete --ignore-not-found --wait=true --timeout=180s crd/workflows.argoproj.io crd/workflowtemplates.argoproj.io",
			},
		},
		{
			name: "the operator removed, never remediating", owned: []string{},
			want:     []string{"kubectl -n kube-amd-gpu delete configmap swallow-remediation-mappings --ignore-not-found"},
			unwanted: []string{"remediationworkflowstatuses", "crd/"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools := newFakeClusterTools(t, nil)
			output, failed, calls := tools.runTasks("amd_gpu_operator", "remediation_remove", "", map[string]any{
				"amd_gpu_operator_kubectl":         filepath.Join(tools.dir, "kubectl"),
				"amd_gpu_operator_present":         tc.present,
				"amd_gpu_operator_argo_owned_crds": tc.owned,
			})
			if failed != 0 {
				t.Fatalf("the play failed:\n%s", output)
			}
			wantCalls(t, calls, tc.want, tc.unwanted)
		})
	}
}

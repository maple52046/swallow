package ansible

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Kubernetes Platform's Node Problem Detector (platform-deployment.md §2.3.4) is releases of one
// shared chart role: the kubernetes module installs or removes the base release from its trusted
// variables, and the amd module's GPU Operator run adds the release with AMD's GPU checks on the
// nodes it manages and takes it away again. Every task file reads only its inputs.
func TestNodeProblemDetectorContentHonoursTheContract(t *testing.T) {
	shared := filepath.Join("roles", "node_problem_detector")
	amd := filepath.Join("roles", "amd_gpu_operator")
	cases := []struct {
		path      string
		required  []string
		forbidden []string
	}{
		{
			path: "configure-node-problem-detector.yml",
			required: []string{
				"swallow_k0s_node_problem_detector_controller_id in ansible_play_hosts_all",
				"hosts: k0s_node_problem_detector_controller",
				"role: k0s_node_problem_detector",
				"artifact_sources_containerd: true",
			},
		},
		{
			path:     filepath.Join("roles", "k0s_node_problem_detector", "defaults", "main.yml"),
			required: []string{"swallow_k0s_node_problem_detector_enabled"},
		},
		{
			path: filepath.Join("roles", "k0s_node_problem_detector", "tasks", "main.yml"),
			required: []string{"name: helm", "tasks_from: preflight", "tasks_from: release", "tasks_from: verify",
				"tasks_from: remove\n", "tasks_from: remove_namespace"},
		},
		{
			path: filepath.Join(shared, "defaults", "main.yml"),
			required: []string{
				"node_problem_detector_namespace: swallow-node-problem-detector",
				"node_problem_detector_base_release: node-problem-detector",
				"node_problem_detector_coverage_label: swallow.dev/node-problem-detector",
			},
		},
		{
			path:     filepath.Join(shared, "tasks", "preflight.yml"),
			required: []string{"[node_problem_detector_unmanaged]", "list -a -n {{ node_problem_detector_namespace }}", "-l swallow-managed=true"},
		},
		{
			path: filepath.Join(shared, "tasks", "release.yml"),
			required: []string{
				"[node_problem_detector_chart_mismatch]",
				"upgrade --install",
				"--labels swallow-managed=true",
				"--wait --timeout",
				"include_tasks: values.yml",
			},
		},
		{
			path:     filepath.Join(shared, "tasks", "values.yml"),
			required: []string{"lookup('ansible.builtin.template', 'values.yaml.j2') | from_yaml"},
		},
		{
			path:     filepath.Join(shared, "tasks", "verify.yml"),
			required: []string{"[node_problem_detector_not_ready]"},
		},
		{
			path:     filepath.Join(shared, "tasks", "remove.yml"),
			required: []string{"uninstall {{ node_problem_detector_release }}", "--subresource=status", "'$patch': 'delete'"},
		},
		{
			path: filepath.Join(shared, "templates", "values.yaml.j2"),
			required: []string{
				"tag: \"{{ node_problem_detector_image.tag }}@sha256:{{ node_problem_detector_image.sha256 }}\"",
				"effect: NoSchedule", "effect: NoExecute",
			},
			// The chart's default docker monitor reads a log no k0s node writes.
			forbidden: []string{"docker-monitor"},
		},
		{
			path:     "uninstall-kubernetes.yml",
			required: []string{"/usr/local/lib/swallow/node-problem-detector"},
		},
		{
			path:     "configure-amd-gpu-operator.yml",
			required: []string{"tasks_from: npd_install", "when: amd_gpu_operator_npd_wanted | bool"},
		},
		{
			path: filepath.Join(amd, "defaults", "main.yml"),
			required: []string{
				"swallow_amd_gpu_operator_node_problem_detector",
				"amd_gpu_operator_npd_release: node-problem-detector-amd-gpu",
			},
		},
		{
			path: filepath.Join(amd, "tasks", "cluster.yml"),
			required: []string{
				"swallow_amd_gpu_operator_metrics_exporter | bool\n         and amd_gpu_operator_node_problem_detector | bool",
				"tasks_from: preflight", "include_tasks: npd_remove.yml",
			},
		},
		{
			path: filepath.Join(amd, "tasks", "npd_install.yml"),
			required: []string{
				"tasks_from: release", "tasks_from: cover", "tasks_from: verify",
				"node_problem_detector_release_log_monitors: [/custom-config/amdgpu-kmsg.json]",
				"node_problem_detector_release_custom_plugin_monitors: [/custom-config/amdgpu-health.json]",
				"node_problem_detector_cover_nodes: \"{{ amd_gpu_operator_desired_nodes }}\"",
			},
		},
		{
			path:     filepath.Join(amd, "tasks", "npd_remove.yml"),
			required: []string{"tasks_from: cover", "node_problem_detector_cover_nodes: []", "tasks_from: remove"},
		},
	}
	for _, tc := range cases {
		content, err := os.ReadFile(shippedFile(t, tc.path))
		if err != nil {
			t.Fatalf("read %s: %v", tc.path, err)
		}
		for _, required := range tc.required {
			if !strings.Contains(string(content), required) {
				t.Errorf("%s does not contain %q", tc.path, required)
			}
		}
		for _, forbidden := range tc.forbidden {
			if strings.Contains(string(content), forbidden) {
				t.Errorf("%s contains %q", tc.path, forbidden)
			}
		}
	}
}

// The bundled chart is the pinned deliveryhero release, its archive is the checksum the role
// verifies, and the image is the chart's own release, pinned by digest as the kubernetes module
// declares it for the Local Repository.
func TestNodeProblemDetectorShipsThePinnedChart(t *testing.T) {
	defaults := readRoleDefaults(t, "node_problem_detector")
	version, _ := defaults["node_problem_detector_chart_version"].(string)
	archive := filepath.Join(roleDir(t, "node_problem_detector"), "files", "node-problem-detector-"+version+".tgz")
	content, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("the pinned chart %s is not bundled: %v", version, err)
	}
	sum := sha256.Sum256(content)
	if got := hex.EncodeToString(sum[:]); got != defaults["node_problem_detector_chart_sha256"] {
		t.Errorf("%s SHA-256 = %s, want node_problem_detector_chart_sha256 %v", archive, got, defaults["node_problem_detector_chart_sha256"])
	}
	chart := readChartMetadata(t, archive)
	if chart.Name != "node-problem-detector" || chart.Version != version {
		t.Errorf("Chart.yaml = %+v, want node-problem-detector %s", chart, version)
	}
	image, _ := defaults["node_problem_detector_image"].(map[string]any)
	if image["tag"] != chart.AppVersion {
		t.Errorf("image tag %v, want the chart's appVersion %s", image["tag"], chart.AppVersion)
	}
	reference := fmt.Sprintf("%v:%v@sha256:%v", image["repository"], image["tag"], image["sha256"])
	if declared := readDeclaredImages(t, "kubernetes"); !declared[reference] {
		t.Errorf("the role runs %s, which the kubernetes module does not declare", reference)
	}
}

// The AMD release's monitor files set exactly the condition types the AMD role verifies and
// removes, and every amdgpuhealth rule runs the checker from the exporter's host directory, which
// the release mounts.
func TestAMDNodeProblemDetectorChecksSetTheConditionsTheRoleExpects(t *testing.T) {
	defaults := readRoleDefaults(t, "amd_gpu_operator")
	var want []string
	for _, condition := range defaults["amd_gpu_operator_npd_conditions"].([]any) {
		want = append(want, condition.(string))
	}
	var got []string
	for _, name := range []string{"npd-amdgpu-health.json", "npd-amdgpu-kmsg.json"} {
		var monitor struct {
			Plugin     string `json:"plugin"`
			Conditions []struct {
				Type string `json:"type"`
			} `json:"conditions"`
			Rules []struct {
				Type      string `json:"type"`
				Condition string `json:"condition"`
				Path      string `json:"path"`
			} `json:"rules"`
		}
		raw, err := os.ReadFile(filepath.Join(roleDir(t, "amd_gpu_operator"), "files", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &monitor); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, condition := range monitor.Conditions {
			got = append(got, condition.Type)
		}
		for _, rule := range monitor.Rules {
			if rule.Type == "permanent" && !slices.ContainsFunc(monitor.Conditions, func(c struct {
				Type string `json:"type"`
			}) bool {
				return c.Type == rule.Condition
			}) {
				t.Errorf("%s: a permanent rule sets %q, which the monitor does not declare", name, rule.Condition)
			}
			if monitor.Plugin == "custom" && rule.Path != defaults["amd_gpu_operator_metrics_host_dir"].(string)+"/amdgpuhealth" {
				t.Errorf("%s: rule for %s runs %s, not amdgpuhealth in the exporter's host directory", name, rule.Condition, rule.Path)
			}
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the AMD checks set %v, the role expects %v", got, want)
	}
}

// The base release runs on every node without the coverage label; any other release runs only on
// the nodes the label hands it. The AMD release adds AMD's monitors in /custom-config, its flags in
// the one extraArgs element the chart joins, read access for amdgpuhealth, and the exporter's host
// directory.
func TestNodeProblemDetectorPlacesEachReleaseByTheCoverageLabel(t *testing.T) {
	// The AMD release gets the inputs npd_install passes (TestNodeProblemDetectorContentHonoursTheContract
	// pins them), from the AMD role's defaults and files.
	files := filepath.Join(roleDir(t, "amd_gpu_operator"), "files")
	run := newPlayRun(t, "amd_gpu_operator", `- hosts: localhost
  gather_facts: false
  vars_files:
    - `+absPath(t, filepath.Join(roleDir(t, "amd_gpu_operator"), "defaults", "main.yml"))+`
  tasks:
    - ansible.builtin.include_role:
        name: node_problem_detector
        tasks_from: values
    - ansible.builtin.debug:
        msg: "BASE={{ node_problem_detector_values | to_json }}"
    - ansible.builtin.set_fact:
        amd_gpu_operator_npd_files:
          amdgpu-health.json: "{{ lookup('ansible.builtin.file', '`+absPath(t, filepath.Join(files, "npd-amdgpu-health.json"))+`') }}"
          amdgpu-kmsg.json: "{{ lookup('ansible.builtin.file', '`+absPath(t, filepath.Join(files, "npd-amdgpu-kmsg.json"))+`') }}"
        amd_gpu_operator_npd_chart_values: "{{ amd_gpu_operator_npd_values }}"
    - ansible.builtin.include_role:
        name: node_problem_detector
        tasks_from: values
      vars:
        node_problem_detector_release: "{{ amd_gpu_operator_npd_release }}"
        node_problem_detector_release_log_monitors: [/custom-config/amdgpu-kmsg.json]
        node_problem_detector_release_custom_plugin_monitors: [/custom-config/amdgpu-health.json]
        node_problem_detector_release_definitions: "{{ amd_gpu_operator_npd_files }}"
        node_problem_detector_release_extra_args: "{{ amd_gpu_operator_npd_extra_args }}"
        node_problem_detector_release_values: "{{ amd_gpu_operator_npd_chart_values }}"
    - ansible.builtin.debug:
        msg: "AMD={{ node_problem_detector_values | to_json }}"
`)
	output, _, failed := run.run(map[string]any{})
	if failed != 0 {
		t.Fatalf("the play failed:\n%s", output)
	}
	base, amd := debugJSON(t, output, "BASE="), debugJSON(t, output, "AMD=")

	if _, ok := base["nodeSelector"]; ok {
		t.Errorf("the base release has a nodeSelector %v", base["nodeSelector"])
	}
	affinity, _ := json.Marshal(base["affinity"])
	if !strings.Contains(string(affinity), `{"key":"swallow.dev/node-problem-detector","operator":"DoesNotExist"}`) {
		t.Errorf("the base release's affinity %s does not leave the labelled nodes", affinity)
	}
	if args := base["settings"].(map[string]any)["extraArgs"]; fmt.Sprint(args) != "[--hostname-override=${NODE_NAME}]" {
		t.Errorf("base extraArgs = %v", args)
	}

	if _, ok := amd["affinity"]; ok {
		t.Errorf("the AMD release has an affinity %v", amd["affinity"])
	}
	if selector := amd["nodeSelector"]; fmt.Sprint(selector) != "map[swallow.dev/node-problem-detector:node-problem-detector-amd-gpu]" {
		t.Errorf("AMD nodeSelector = %v", selector)
	}
	settings := amd["settings"].(map[string]any)
	if args := settings["extraArgs"]; fmt.Sprint(args) != "[--hostname-override=${NODE_NAME} --v=2]" {
		t.Errorf("AMD extraArgs = %v, want one element", args)
	}
	if monitors := fmt.Sprint(settings["log_monitors"]); monitors !=
		"[/config/kernel-monitor.json /config/readonly-monitor.json /config/systemd-monitor.json /custom-config/amdgpu-kmsg.json]" {
		t.Errorf("AMD log_monitors = %s", monitors)
	}
	if plugins := fmt.Sprint(settings["custom_plugin_monitors"]); plugins != "[/custom-config/amdgpu-health.json]" {
		t.Errorf("AMD custom_plugin_monitors = %s", plugins)
	}
	// The chart writes each definition into a ConfigMap, whose values are text.
	for key, file := range map[string]string{"amdgpu-health.json": "npd-amdgpu-health.json", "amdgpu-kmsg.json": "npd-amdgpu-kmsg.json"} {
		body, ok := settings["custom_monitor_definitions"].(map[string]any)[key].(string)
		if !ok {
			t.Errorf("the AMD release's %s is %T, not a file body", key, settings["custom_monitor_definitions"].(map[string]any)[key])
			continue
		}
		content, _ := os.ReadFile(filepath.Join(files, file))
		var mounted, shipped any
		if err := json.Unmarshal([]byte(body), &mounted); err != nil {
			t.Errorf("the AMD release's %s is not JSON: %v", key, err)
		}
		if err := json.Unmarshal(content, &shipped); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if !reflect.DeepEqual(mounted, shipped) {
			t.Errorf("the AMD release mounts %s as\n%s\nnot the role's %s", key, body, file)
		}
	}
	rules, _ := json.Marshal(amd["rbac"])
	for _, rule := range []string{`"resources":["pods","services"]`, `"nonResourceURLs":["/metrics","/gpumetrics","/inbandraserrors"]`} {
		if !strings.Contains(string(rules), rule) {
			t.Errorf("AMD rbac %s lacks %s", rules, rule)
		}
	}
	volumes, _ := json.Marshal([]any{amd["extraVolumes"], amd["extraVolumeMounts"]})
	if strings.Count(string(volumes), `"/var/lib/amd-metrics-exporter"`) != 2 || !strings.Contains(string(volumes), `"readOnly":true`) {
		t.Errorf("AMD volumes %s do not mount the exporter's host directory read-only", volumes)
	}
	if tolerations, _ := json.Marshal(amd["tolerations"]); !strings.Contains(string(tolerations), `"effect":"NoSchedule","operator":"Exists"`) {
		// The GPU Operator taints a node it remediates with amd-gpu-unhealthy:NoSchedule; the
		// detector must keep running there.
		t.Errorf("AMD tolerations %s do not tolerate every NoSchedule taint", tolerations)
	}
}

// A DaemonSet is Swallow's when a release Swallow installed in its namespace owns it, so the base
// release and the AMD release accept each other, and anything else that runs the detector is
// refused.
func TestNodeProblemDetectorRefusesOnlyADetectorSwallowDidNotInstall(t *testing.T) {
	daemonset := func(namespace, name, release, image string) map[string]any {
		annotations := map[string]any{}
		if release != "" {
			annotations["meta.helm.sh/release-name"] = release
		}
		return map[string]any{
			"metadata": map[string]any{"namespace": namespace, "name": name, "annotations": annotations},
			"spec": map[string]any{"template": map[string]any{"spec": map[string]any{
				"containers": []map[string]any{{"image": image}},
			}}},
		}
	}
	const npd = "registry.k8s.io/node-problem-detector/node-problem-detector:v1.35.1"
	ours := []map[string]any{
		daemonset("swallow-node-problem-detector", "node-problem-detector", "node-problem-detector", npd),
		daemonset("swallow-node-problem-detector", "node-problem-detector-amd-gpu", "node-problem-detector-amd-gpu", npd),
		daemonset("kube-system", "kube-router", "", "quay.io/k0sproject/kube-router:v2.10.0"),
	}
	owned := []map[string]any{{"name": "node-problem-detector"}, {"name": "node-problem-detector-amd-gpu"}}
	cases := []struct {
		name       string
		daemonsets []map[string]any
		releases   []map[string]any
		refused    string
	}{
		{name: "both of Swallow's releases", daemonsets: ours, releases: owned},
		{
			name:       "a detector in another namespace",
			daemonsets: append(slices.Clone(ours), daemonset("kube-system", "npd", "", npd)),
			releases:   owned, refused: "kube-system/npd",
		},
		{
			name:       "a release in Swallow's namespace Swallow did not install",
			daemonsets: append(slices.Clone(ours), daemonset("swallow-node-problem-detector", "extra", "extra", npd)),
			releases:   owned, refused: "swallow-node-problem-detector/extra",
		},
		{
			name:       "Swallow's namespace before Swallow installed anything",
			daemonsets: ours[:1], refused: "swallow-node-problem-detector/node-problem-detector",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools := newFakeClusterTools(t, map[string]any{"daemonsets.json": map[string]any{"items": tc.daemonsets}, "helm-list.json": tc.releases})
			output, failed, _ := tools.runTasks("node_problem_detector", "preflight", "", nil)
			if refused := failed != 0; refused != (tc.refused != "") {
				t.Fatalf("refused = %v, want %v:\n%s", refused, tc.refused != "", output)
			}
			if tc.refused != "" && !strings.Contains(output, "[node_problem_detector_unmanaged] the DaemonSet "+tc.refused+" ") {
				t.Errorf("output does not refuse %s:\n%s", tc.refused, output)
			}
		})
	}
}

// Every node is counted once, by the release that covers it: a Ready pod of that release, no pod
// of another, and every condition type that release sets. A True or Unknown condition is reported,
// never refused.
func TestNodeProblemDetectorVerifiesEveryNodeOnce(t *testing.T) {
	base := []map[string]any{
		{"type": "Ready", "status": "True"},
		{"type": "KernelDeadlock", "status": "False", "reason": "KernelHasNoDeadlock"},
		{"type": "XfsShutdown", "status": "False", "reason": "XfsHasNotShutDown"},
		{"type": "CperHardwareErrorFatal", "status": "False", "reason": "CperHardwareHasNoFatalError"},
		{"type": "ReadonlyFilesystem", "status": "False", "reason": "FilesystemIsNotReadOnly"},
	}
	amd := append(slices.Clone(base),
		map[string]any{"type": "AMDGPUHardwareAssertionHwa", "status": "False"},
		map[string]any{"type": "AMDGPUDeviceInternalError", "status": "False"},
		map[string]any{"type": "AMDGPUUncorrectableEccError", "status": "Unknown", "reason": "NoData", "message": "exporter not reached"},
		map[string]any{"type": "AMDGPUKernelCrash", "status": "False"},
	)
	with := func(conditions []map[string]any, changed map[string]any) []map[string]any {
		out := []map[string]any{}
		for _, condition := range conditions {
			if condition["type"] == changed["type"] {
				if changed["status"] != nil {
					out = append(out, changed)
				}
				continue
			}
			out = append(out, condition)
		}
		return out
	}
	node := func(name, release string, conditions []map[string]any) map[string]any {
		labels := map[string]any{}
		if release != "" {
			labels["swallow.dev/node-problem-detector"] = release
		}
		return map[string]any{"metadata": map[string]any{"name": name, "labels": labels}, "status": map[string]any{"conditions": conditions}}
	}
	pod := func(node, release string, ready, terminating bool) map[string]any {
		metadata := map[string]any{"name": release + "-" + node, "labels": map[string]any{"app.kubernetes.io/instance": release}}
		if terminating {
			metadata["deletionTimestamp"] = "2026-11-30T00:00:00Z"
		}
		status := "False"
		if ready {
			status = "True"
		}
		return map[string]any{"metadata": metadata, "spec": map[string]any{"nodeName": node},
			"status": map[string]any{"conditions": []map[string]any{{"type": "Ready", "status": status}}}}
	}
	const baseRelease, amdRelease = "node-problem-detector", "node-problem-detector-amd-gpu"
	amdConditions := map[string]any{amdRelease: []string{"AMDGPUHardwareAssertionHwa", "AMDGPUDeviceInternalError", "AMDGPUUncorrectableEccError", "AMDGPUKernelCrash"}}
	cases := []struct {
		name     string
		nodes    []map[string]any
		pods     []map[string]any
		vars     map[string]any
		failed   bool
		messages []string
		absent   []string
	}{
		{
			name: "a problem and an undetermined condition are reported",
			nodes: []map[string]any{
				node("cpu-01", "", with(base, map[string]any{"type": "KernelDeadlock", "status": "True", "reason": "DockerHung", "message": "task docker:7 blocked"})),
				node("cpu-02", "", with(base, map[string]any{"type": "CperHardwareErrorFatal", "status": "Unknown", "reason": "NoData", "message": "not read yet"})),
			},
			pods: []map[string]any{pod("cpu-01", baseRelease, true, false), pod("cpu-02", baseRelease, true, false)},
			messages: []string{
				"cpu-01: KernelDeadlock is True (DockerHung): task docker:7 blocked",
				"cpu-02: CperHardwareErrorFatal is Unknown (NoData): not read yet",
			},
		},
		{
			name:     "every condition is false",
			nodes:    []map[string]any{node("cpu-01", "", base)},
			pods:     []map[string]any{pod("cpu-01", baseRelease, true, false)},
			messages: []string{"No node reports a problem."},
		},
		{
			name:     "a node without a Ready pod",
			nodes:    []map[string]any{node("cpu-01", "", base), node("cpu-02", "", base)},
			pods:     []map[string]any{pod("cpu-01", baseRelease, true, false), pod("cpu-02", baseRelease, false, false)},
			failed:   true,
			messages: []string{"[node_problem_detector_not_ready]", "Nodes without a Ready detector pod: cpu-02."},
			absent:   []string{"lack condition types"},
		},
		{
			name:     "a node that lacks a condition type",
			nodes:    []map[string]any{node("cpu-01", "", base), node("cpu-02", "", with(base, map[string]any{"type": "ReadonlyFilesystem"}))},
			pods:     []map[string]any{pod("cpu-01", baseRelease, true, false), pod("cpu-02", baseRelease, true, false)},
			failed:   true,
			messages: []string{"[node_problem_detector_not_ready]", "Nodes that lack condition types: cpu-02 (ReadonlyFilesystem)."},
		},
		{
			name:  "a labelled node counts by the release it names, which the base check accepts",
			nodes: []map[string]any{node("cpu-01", "", base), node("gpu-01", amdRelease, amd)},
			pods: []map[string]any{pod("cpu-01", baseRelease, true, false), pod("gpu-01", amdRelease, true, false),
				pod("gpu-01", baseRelease, true, true)},
			messages: []string{"No node reports a problem."},
		},
		{
			name:     "the AMD check also wants the AMD conditions, and reports them",
			nodes:    []map[string]any{node("cpu-01", "", base), node("gpu-01", amdRelease, amd)},
			pods:     []map[string]any{pod("cpu-01", baseRelease, true, false), pod("gpu-01", amdRelease, true, false)},
			vars:     map[string]any{"node_problem_detector_release_conditions": amdConditions},
			messages: []string{"gpu-01: AMDGPUUncorrectableEccError is Unknown (NoData): exporter not reached"},
		},
		{
			name:     "a labelled node that only the base release runs on",
			nodes:    []map[string]any{node("gpu-01", amdRelease, base)},
			pods:     []map[string]any{pod("gpu-01", baseRelease, true, false)},
			failed:   true,
			messages: []string{"Nodes without a Ready detector pod: gpu-01.", "Nodes where another release's detector still runs: gpu-01 (node-problem-detector)."},
		},
		{
			name:     "a node handed back while the AMD release still runs there",
			nodes:    []map[string]any{node("gpu-01", "", base)},
			pods:     []map[string]any{pod("gpu-01", baseRelease, true, false), pod("gpu-01", amdRelease, true, false)},
			failed:   true,
			messages: []string{"Nodes where another release's detector still runs: gpu-01 (node-problem-detector-amd-gpu)."},
			absent:   []string{"Nodes without a Ready detector pod"},
		},
		{
			name:     "an AMD node that lacks an AMD condition",
			nodes:    []map[string]any{node("gpu-01", amdRelease, with(amd, map[string]any{"type": "AMDGPUKernelCrash"}))},
			pods:     []map[string]any{pod("gpu-01", amdRelease, true, false)},
			vars:     map[string]any{"node_problem_detector_release_conditions": amdConditions},
			failed:   true,
			messages: []string{"Nodes that lack condition types: gpu-01 (AMDGPUKernelCrash)."},
		},
		{
			name:     "only the nodes asked for are checked",
			nodes:    []map[string]any{node("cpu-01", "", base), node("gpu-01", amdRelease, amd)},
			pods:     []map[string]any{pod("gpu-01", amdRelease, true, false)},
			vars:     map[string]any{"node_problem_detector_verify_nodes": []string{"gpu-01"}},
			messages: []string{"No node reports a problem."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools := newFakeClusterTools(t, map[string]any{"nodes.json": map[string]any{"items": tc.nodes}, "pods.json": map[string]any{"items": tc.pods}})
			output, failed, _ := tools.runTasks("node_problem_detector", "verify", "", tc.vars)
			if (failed != 0) != tc.failed {
				t.Fatalf("failed = %v, want %v:\n%s", failed != 0, tc.failed, output)
			}
			for _, message := range tc.messages {
				if !strings.Contains(output, message) {
					t.Errorf("output does not contain %q:\n%s", message, output)
				}
			}
			for _, message := range tc.absent {
				if strings.Contains(output, message) {
					t.Errorf("output contains %q:\n%s", message, output)
				}
			}
		})
	}
}

// Handing nodes to a release labels the ones it does not cover yet and gives every other node it
// covered back to the base release.
func TestNodeProblemDetectorHandsNodesBetweenReleases(t *testing.T) {
	labelled := func(name, release string) map[string]any {
		labels := map[string]any{}
		if release != "" {
			labels["swallow.dev/node-problem-detector"] = release
		}
		return map[string]any{"metadata": map[string]any{"name": name, "labels": labels}}
	}
	tools := newFakeClusterTools(t, map[string]any{"nodes.json": map[string]any{"items": []map[string]any{
		labelled("gpu-01", ""), labelled("gpu-02", "node-problem-detector-amd-gpu"), labelled("gpu-03", "node-problem-detector-amd-gpu"),
	}}})
	output, failed, calls := tools.runTasks("node_problem_detector", "cover", `
    - ansible.builtin.debug:
        msg: "HANDED={{ node_problem_detector_handed_back | to_json }}"`, map[string]any{
		"node_problem_detector_release":     "node-problem-detector-amd-gpu",
		"node_problem_detector_cover_nodes": []string{"gpu-01", "gpu-02"},
	})
	if failed != 0 {
		t.Fatalf("the play failed:\n%s", output)
	}
	if handed := debugJSON(t, output, "HANDED="); fmt.Sprint(handed["value"]) != "[gpu-03]" {
		t.Errorf("handed back %v, want [gpu-03]", handed["value"])
	}
	wantCalls(t, calls, []string{
		"kubectl label node gpu-01 swallow.dev/node-problem-detector=node-problem-detector-amd-gpu --overwrite",
		"kubectl label node gpu-03 swallow.dev/node-problem-detector-",
	}, []string{"label node gpu-02"})
}

// Removing the base release deletes only the base condition types; taking the AMD checks away
// gives their nodes back to the base release, proves it runs there while the detector stays on,
// and deletes only the AMD condition types.
func TestNodeProblemDetectorRemovesItsConditions(t *testing.T) {
	nodes := map[string]any{"items": []map[string]any{
		{"metadata": map[string]any{"name": "gpu-01", "labels": map[string]any{"swallow.dev/node-problem-detector": "node-problem-detector-amd-gpu"}},
			"status": map[string]any{"conditions": []map[string]any{
				{"type": "Ready", "status": "True"}, {"type": "KernelDeadlock", "status": "False"}, {"type": "XfsShutdown", "status": "False"},
				{"type": "CperHardwareErrorFatal", "status": "False"}, {"type": "ReadonlyFilesystem", "status": "True"},
				{"type": "AMDGPUKernelCrash", "status": "False"}, {"type": "AMDGPUUncorrectableEccError", "status": "False"},
			}}},
		{"metadata": map[string]any{"name": "cpu-01"}, "status": map[string]any{"conditions": []map[string]any{{"type": "Ready", "status": "True"}}}},
	}}
	metadata := map[string]any{"node-problem-detector": map[string]any{"status": "deployed"}, "node-problem-detector-amd-gpu": map[string]any{"status": "deployed"}}

	t.Run("the base release", func(t *testing.T) {
		tools := newFakeClusterTools(t, map[string]any{"nodes.json": nodes, "helm-metadata.json": metadata})
		output, failed, calls := tools.runTasks("node_problem_detector", "remove", "", nil)
		if failed != 0 {
			t.Fatalf("the play failed:\n%s", output)
		}
		wantCalls(t, calls, []string{
			"helm uninstall node-problem-detector -n swallow-node-problem-detector --wait",
			`kubectl patch node gpu-01 --subresource=status --type=strategic -p {"status": {"conditions": [{"type": "KernelDeadlock", "$patch": "delete"}, {"type": "XfsShutdown", "$patch": "delete"}, {"type": "CperHardwareErrorFatal", "$patch": "delete"}, {"type": "ReadonlyFilesystem", "$patch": "delete"}]}}`,
		}, []string{"patch node cpu-01", "uninstall node-problem-detector-amd-gpu"})
	})

	for _, detector := range []bool{true, false} {
		t.Run(fmt.Sprintf("the AMD checks, detector on %v", detector), func(t *testing.T) {
			tools := newFakeClusterTools(t, map[string]any{"nodes.json": nodes, "helm-metadata.json": metadata,
				"pods.json": map[string]any{"items": []map[string]any{{
					"metadata": map[string]any{"name": "npd-gpu-01", "labels": map[string]any{"app.kubernetes.io/instance": "node-problem-detector"}},
					"spec":     map[string]any{"nodeName": "gpu-01"},
					"status":   map[string]any{"conditions": []map[string]any{{"type": "Ready", "status": "True"}}},
				}}}})
			output, failed, calls := tools.runTasks("amd_gpu_operator", "npd_remove", "", map[string]any{
				"amd_gpu_operator_node_problem_detector": detector,
			})
			if failed != 0 {
				t.Fatalf("the play failed:\n%s", output)
			}
			want := []string{
				"kubectl label node gpu-01 swallow.dev/node-problem-detector-",
				"helm uninstall node-problem-detector-amd-gpu -n swallow-node-problem-detector --wait",
				`kubectl patch node gpu-01 --subresource=status --type=strategic -p {"status": {"conditions": [{"type": "AMDGPUKernelCrash", "$patch": "delete"}, {"type": "AMDGPUUncorrectableEccError", "$patch": "delete"}]}}`,
			}
			if detector {
				want = append(want, "kubectl -n swallow-node-problem-detector get pods")
			}
			unwanted := []string{"uninstall node-problem-detector ", "KernelDeadlock"}
			if !detector {
				unwanted = append(unwanted, "get pods")
			}
			wantCalls(t, calls, want, unwanted)
		})
	}
}

// The last removal uninstalls whatever Swallow release is left, takes the coverage label off every
// node, and deletes only a namespace Swallow labelled.
func TestNodeProblemDetectorRemovesTheRestWithTheNamespace(t *testing.T) {
	tools := newFakeClusterTools(t, map[string]any{
		"helm-list.json": []map[string]any{{"name": "node-problem-detector-amd-gpu"}},
		"nodes.json": map[string]any{"items": []map[string]any{
			{"metadata": map[string]any{"name": "gpu-01", "labels": map[string]any{"swallow.dev/node-problem-detector": "node-problem-detector-amd-gpu"}}},
			{"metadata": map[string]any{"name": "cpu-01"}},
		}},
		"namespace.json": map[string]any{"metadata": map[string]any{"name": "swallow-node-problem-detector",
			"labels": map[string]any{"app.kubernetes.io/managed-by": "swallow"}}},
	})
	output, failed, calls := tools.runTasks("node_problem_detector", "remove_namespace", "", nil)
	if failed != 0 {
		t.Fatalf("the play failed:\n%s", output)
	}
	wantCalls(t, calls, []string{
		"helm uninstall node-problem-detector-amd-gpu -n swallow-node-problem-detector --wait",
		"kubectl label node gpu-01 swallow.dev/node-problem-detector-",
		"kubectl delete namespace swallow-node-problem-detector",
	}, []string{"label node cpu-01"})
}

// fakeClusterTools stands in for kubectl and helm on the controller: both answer from JSON files in
// the run's directory and record their calls. kubectl filters nodes by a -l selector, prints names
// for a jsonpath output, applies "label node" to its nodes, and answers a get of named CRDs and
// cluster roles with argo.json and of Argo Workflows with workflows.json; helm answers list, get
// metadata, and get values per release.
type fakeClusterTools struct {
	t   *testing.T
	dir string
}

func newFakeClusterTools(t *testing.T, answers map[string]any) *fakeClusterTools {
	t.Helper()
	dir := t.TempDir()
	for name, answer := range answers {
		raw, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range map[string]string{"kubectl": npdFakeKubectl, "helm": npdFakeHelm} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &fakeClusterTools{t: t, dir: dir}
}

// runTasks runs tasks_from of role with vars as the include's parameters, then the extra tasks
// (YAML list items indented for a play's tasks), and returns the output, the failed task count, and
// the recorded calls, each prefixed with its tool.
func (f *fakeClusterTools) runTasks(role, tasksFrom, extra string, vars map[string]any) (string, int, []string) {
	f.t.Helper()
	params := ""
	if len(vars) > 0 {
		raw, err := json.Marshal(vars)
		if err != nil {
			f.t.Fatal(err)
		}
		params = "\n      vars: " + string(raw)
	}
	run := newPlayRun(f.t, role, `- hosts: localhost
  gather_facts: false
  tasks:
    - ansible.builtin.include_role:
        name: `+role+`
        tasks_from: `+tasksFrom+params+extra+"\n")
	output, _, failed := run.run(map[string]any{
		"ansible_python_interpreter":         "/usr/bin/python3",
		"node_problem_detector_kubectl":      filepath.Join(f.dir, "kubectl"),
		"node_problem_detector_helm":         filepath.Join(f.dir, "helm"),
		"node_problem_detector_helm_env":     map[string]any{},
		"node_problem_detector_wait_retries": 1,
		"node_problem_detector_wait_delay":   0,
	})
	raw, _ := os.ReadFile(filepath.Join(f.dir, "calls.log"))
	return output, failed, strings.Split(strings.TrimSpace(string(raw)), "\n")
}

const npdFakeKubectl = `#!/usr/bin/env python3
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
args = sys.argv[1:]
with open(os.path.join(here, "calls.log"), "a") as log:
    log.write("kubectl " + " ".join(args) + "\n")
def load(name, default):
    path = os.path.join(here, name)
    return json.load(open(path)) if os.path.exists(path) else default
if args[:2] == ["label", "node"]:
    nodes = load("nodes.json", {"items": []})
    for item in nodes["items"]:
        if item["metadata"]["name"] == args[2]:
            labels = item["metadata"].setdefault("labels", {})
            key, sep, value = args[3].partition("=")
            if sep:
                labels[key] = value
            else:
                labels.pop(key.rstrip("-"), None)
    json.dump(nodes, open(os.path.join(here, "nodes.json"), "w"))
    sys.exit(0)
if "get" not in args:
    sys.exit(0)
kind = args[args.index("get") + 1]
if kind == "nodes":
    items = load("nodes.json", {"items": []})["items"]
    if "-l" in args:
        key, _, wanted = args[args.index("-l") + 1].partition("=")
        items = [i for i in items if key in i["metadata"].get("labels", {}) and (not wanted or i["metadata"]["labels"][key] == wanted)]
    if any(a.startswith("jsonpath=") for a in args):
        print(" ".join(i["metadata"]["name"] for i in items))
    else:
        print(json.dumps({"items": items}))
elif kind == "pods":
    print(json.dumps(load("pods.json", {"items": []})))
elif kind == "daemonsets":
    print(json.dumps(load("daemonsets.json", {"items": []})))
elif kind == "namespace":
    namespace = load("namespace.json", None)
    print(json.dumps(namespace) if namespace else "")
elif kind.startswith("crd/"):
    print(json.dumps(load("argo.json", {"apiVersion": "v1", "kind": "List", "items": []})))
elif kind == "workflows.argoproj.io":
    print(json.dumps(load("workflows.json", {"items": []})))
else:
    sys.exit(1)
`

const npdFakeHelm = `#!/usr/bin/env python3
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
args = sys.argv[1:]
with open(os.path.join(here, "calls.log"), "a") as log:
    log.write("helm " + " ".join(args) + "\n")
def load(name, default):
    path = os.path.join(here, name)
    return json.load(open(path)) if os.path.exists(path) else default
if args[:1] == ["list"]:
    print(json.dumps(load("helm-list.json", [])))
elif args[:2] == ["get", "metadata"]:
    found = load("helm-metadata.json", {}).get(args[2])
    if found is None:
        sys.exit(1)
    print(json.dumps(found))
elif args[:2] == ["get", "values"]:
    print(json.dumps(load("helm-values.json", {}).get(args[2], {})))
`

// debugJSON returns the JSON a debug task printed after prefix (as "msg": "<prefix><json>"); a
// value that is not an object is returned under "value".
func debugJSON(t *testing.T, output, prefix string) map[string]any {
	t.Helper()
	match := regexp.MustCompile(`"msg": "` + regexp.QuoteMeta(prefix) + `(.*)"\n`).FindStringSubmatch(output)
	if match == nil {
		t.Fatalf("the output has no %s line:\n%s", prefix, output)
	}
	var text string
	if err := json.Unmarshal([]byte(`"`+match[1]+`"`), &text); err != nil {
		t.Fatalf("%s line: %v", prefix, err)
	}
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%s %s: %v", prefix, text, err)
	}
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return map[string]any{"value": value}
}

// wantCalls reports each wanted call no recorded call contains, and each recorded call that contains
// an unwanted fragment.
func wantCalls(t *testing.T, calls, want, unwanted []string) {
	t.Helper()
	for _, call := range want {
		if !slices.ContainsFunc(calls, func(got string) bool { return strings.Contains(got, call) }) {
			t.Errorf("no call contains %q; calls:\n%s", call, strings.Join(calls, "\n"))
		}
	}
	for _, fragment := range unwanted {
		for _, got := range calls {
			if strings.Contains(got, fragment) {
				t.Errorf("call %q contains %q", got, fragment)
			}
		}
	}
}

// absPath returns path made absolute.
func absPath(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

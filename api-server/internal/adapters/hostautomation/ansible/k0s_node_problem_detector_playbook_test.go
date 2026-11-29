package ansible

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The Kubernetes Platform's Node Problem Detector (platform-deployment.md §2.3.4) reads only its
// trusted variables, runs helm on the controller the run names, refuses a detector it did not
// install, and on removal takes the release and the conditions it set off the nodes.
func TestKubernetesNodeProblemDetectorPlaybookHonoursTheContract(t *testing.T) {
	role := filepath.Join("roles", "k0s_node_problem_detector")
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
			path: filepath.Join(role, "defaults", "main.yml"),
			required: []string{
				"swallow_k0s_node_problem_detector_enabled",
				"k0s_node_problem_detector_namespace: swallow-node-problem-detector",
				"k0s_node_problem_detector_release: node-problem-detector",
			},
		},
		{
			path:     filepath.Join(role, "tasks", "main.yml"),
			required: []string{"name: helm", "include_tasks: install.yml", "include_tasks: remove.yml"},
		},
		{
			path: filepath.Join(role, "tasks", "install.yml"),
			required: []string{
				"[node_problem_detector_chart_mismatch]",
				"[node_problem_detector_unmanaged]",
				"upgrade --install",
				"--labels swallow-managed=true",
				"--wait --timeout",
				"(lookup('ansible.builtin.template', 'values.yaml.j2') | from_yaml)",
				"include_tasks: verify.yml",
			},
		},
		{
			path:     filepath.Join(role, "tasks", "verify.yml"),
			required: []string{"[node_problem_detector_not_ready]"},
		},
		{
			path:     filepath.Join(role, "tasks", "remove.yml"),
			required: []string{"uninstall {{ k0s_node_problem_detector_release }}", "--subresource=status", "'$patch': 'delete'"},
		},
		{
			path: filepath.Join(role, "templates", "values.yaml.j2"),
			required: []string{
				// The chart joins extraArgs without separators, so the flags are one element.
				`- "--hostname-override=${NODE_NAME}"`,
				"tag: \"{{ k0s_node_problem_detector_image.tag }}@sha256:{{ k0s_node_problem_detector_image.sha256 }}\"",
				"effect: NoSchedule", "effect: NoExecute",
			},
			// The chart's default docker monitor reads a log no k0s node writes.
			forbidden: []string{"docker-monitor"},
		},
		{
			path:     "uninstall-kubernetes.yml",
			required: []string{"/usr/local/lib/swallow/node-problem-detector"},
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
// verifies, and the image is the chart's own release, pinned by digest as the Kubernetes module
// declares it for the Local Repository.
func TestKubernetesNodeProblemDetectorShipsThePinnedChart(t *testing.T) {
	defaults := readRoleDefaults(t, "k0s_node_problem_detector")
	version, _ := defaults["k0s_node_problem_detector_chart_version"].(string)
	archive := filepath.Join(roleDir(t, "k0s_node_problem_detector"), "files", "node-problem-detector-"+version+".tgz")
	content, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("the pinned chart %s is not bundled: %v", version, err)
	}
	sum := sha256.Sum256(content)
	if got := hex.EncodeToString(sum[:]); got != defaults["k0s_node_problem_detector_chart_sha256"] {
		t.Errorf("%s SHA-256 = %s, want k0s_node_problem_detector_chart_sha256 %v", archive, got, defaults["k0s_node_problem_detector_chart_sha256"])
	}
	chart := readChartMetadata(t, archive)
	if chart.Name != "node-problem-detector" || chart.Version != version {
		t.Errorf("Chart.yaml = %+v, want node-problem-detector %s", chart, version)
	}
	image, _ := defaults["k0s_node_problem_detector_image"].(map[string]any)
	if image["tag"] != chart.AppVersion {
		t.Errorf("image tag %v, want the chart's appVersion %s", image["tag"], chart.AppVersion)
	}
	reference := fmt.Sprintf("%v:%v@sha256:%v", image["repository"], image["tag"], image["sha256"])
	if declared := readDeclaredImages(t, "kubernetes"); !declared[reference] {
		t.Errorf("the role runs %s, which the kubernetes module does not declare", reference)
	}
}

// The detector runs and reports on a node when the node has a Ready detector pod and carries every
// condition type the monitors set; a True or Unknown condition is reported, never refused.
func TestKubernetesNodeProblemDetectorVerifiesEveryNode(t *testing.T) {
	reported := []map[string]any{
		{"type": "Ready", "status": "True"},
		{"type": "KernelDeadlock", "status": "False", "reason": "KernelHasNoDeadlock"},
		{"type": "XfsShutdown", "status": "False", "reason": "XfsHasNotShutDown"},
		{"type": "CperHardwareErrorFatal", "status": "False", "reason": "CperHardwareHasNoFatalError"},
		{"type": "ReadonlyFilesystem", "status": "False", "reason": "FilesystemIsNotReadOnly"},
	}
	withCondition := func(changed map[string]any) []map[string]any {
		conditions := []map[string]any{}
		for _, condition := range reported {
			if condition["type"] == changed["type"] {
				if changed["status"] != nil {
					conditions = append(conditions, changed)
				}
				continue
			}
			conditions = append(conditions, condition)
		}
		return conditions
	}
	readyPod := func(node string) map[string]any {
		return map[string]any{
			"metadata": map[string]any{"name": "npd-" + node},
			"spec":     map[string]any{"nodeName": node},
			"status":   map[string]any{"conditions": []map[string]any{{"type": "Ready", "status": "True"}}},
		}
	}
	cases := []struct {
		name     string
		nodes    map[string][]map[string]any
		pods     []map[string]any
		failed   bool
		messages []string
	}{
		{
			name: "a problem and an undetermined condition are reported",
			nodes: map[string][]map[string]any{
				"gpu-01": withCondition(map[string]any{"type": "KernelDeadlock", "status": "True", "reason": "DockerHung", "message": "task docker:7 blocked"}),
				"gpu-02": withCondition(map[string]any{"type": "CperHardwareErrorFatal", "status": "Unknown", "reason": "NoData", "message": "not read yet"}),
			},
			pods: []map[string]any{readyPod("gpu-01"), readyPod("gpu-02")},
			messages: []string{
				"gpu-01: KernelDeadlock is True (DockerHung): task docker:7 blocked",
				"gpu-02: CperHardwareErrorFatal is Unknown (NoData): not read yet",
			},
		},
		{
			name:     "every condition is false",
			nodes:    map[string][]map[string]any{"gpu-01": reported},
			pods:     []map[string]any{readyPod("gpu-01")},
			messages: []string{"No node reports a problem."},
		},
		{
			name:     "a node without a Ready pod",
			nodes:    map[string][]map[string]any{"gpu-01": reported, "gpu-02": reported},
			pods:     []map[string]any{readyPod("gpu-01")},
			failed:   true,
			messages: []string{"[node_problem_detector_not_ready]", "Nodes without a Ready detector pod: gpu-02."},
		},
		{
			name:     "a node that lacks a condition type",
			nodes:    map[string][]map[string]any{"gpu-01": reported, "gpu-02": withCondition(map[string]any{"type": "ReadonlyFilesystem"})},
			pods:     []map[string]any{readyPod("gpu-01"), readyPod("gpu-02")},
			failed:   true,
			messages: []string{"[node_problem_detector_not_ready]", "Nodes that lack condition types: gpu-02 (ReadonlyFilesystem)."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items := []map[string]any{}
			for name, conditions := range tc.nodes {
				items = append(items, map[string]any{"metadata": map[string]any{"name": name}, "status": map[string]any{"conditions": conditions}})
			}
			code, output, _ := runNodeProblemDetectorTasks(t, "verify.yml", map[string]any{
				"nodes.json": map[string]any{"items": items},
				"pods.json":  map[string]any{"items": tc.pods},
			})
			if failed := code != 0; failed != tc.failed {
				t.Fatalf("exit %d, want failed=%v:\n%s", code, tc.failed, output)
			}
			for _, message := range tc.messages {
				if !strings.Contains(output, message) {
					t.Errorf("output does not contain %q:\n%s", message, output)
				}
			}
		})
	}
}

// Removing the detector deletes only the namespace Swallow labelled and only the condition types
// the detector sets, one node at a time.
func TestKubernetesNodeProblemDetectorRemovesItsConditions(t *testing.T) {
	code, output, calls := runNodeProblemDetectorTasks(t, "remove.yml", map[string]any{
		"namespace.json": map[string]any{"metadata": map[string]any{"name": "swallow-node-problem-detector",
			"labels": map[string]any{"app.kubernetes.io/managed-by": "swallow"}}},
		"nodes.json": map[string]any{"items": []map[string]any{
			{"metadata": map[string]any{"name": "gpu-01"}, "status": map[string]any{"conditions": []map[string]any{
				{"type": "Ready", "status": "True"}, {"type": "KernelDeadlock", "status": "False"}, {"type": "ReadonlyFilesystem", "status": "True"},
			}}},
			{"metadata": map[string]any{"name": "gpu-02"}, "status": map[string]any{"conditions": []map[string]any{{"type": "Ready", "status": "True"}}}},
		}},
	})
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, output)
	}
	want := []string{
		"delete namespace swallow-node-problem-detector",
		`patch node gpu-01 --subresource=status --type=strategic -p {"status": {"conditions": [{"type": "KernelDeadlock", "$patch": "delete"}, {"type": "ReadonlyFilesystem", "$patch": "delete"}]}}`,
	}
	for _, call := range want {
		found := false
		for _, got := range calls {
			if strings.Contains(got, call) {
				found = true
			}
		}
		if !found {
			t.Errorf("kubectl was not called with %q; calls:\n%s", call, strings.Join(calls, "\n"))
		}
	}
	for _, got := range calls {
		if strings.Contains(got, "patch node gpu-02") {
			t.Errorf("gpu-02 carries no detector condition, but was patched: %s", got)
		}
	}
}

// runNodeProblemDetectorTasks runs one of the role's task files on localhost with the role's
// defaults, against a kubectl that answers each "get" from the named JSON file and records its
// calls; helm is never reached because no release is deployed. It returns ansible-playbook's exit
// code, its output, and the kubectl calls.
func runNodeProblemDetectorTasks(t *testing.T, tasks string, answers map[string]any) (int, string, []string) {
	t.Helper()
	playbook, err := exec.LookPath("ansible-playbook")
	if err != nil {
		t.Skip("ansible-playbook is not available")
	}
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
	kubectl := filepath.Join(dir, "kubectl")
	script := `#!/bin/sh
dir=$(dirname "$0")
printf '%s\n' "$*" >> "$dir/calls.log"
case "$*" in
  *"get pods"*) cat "$dir/pods.json" ;;
  *"get nodes"*) cat "$dir/nodes.json" ;;
  *"get namespace"*) cat "$dir/namespace.json" ;;
  *"get "*) exit 1 ;;
esac
`
	if err := os.WriteFile(kubectl, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	role := roleDir(t, "k0s_node_problem_detector")
	abs := func(rel string) string {
		path, err := filepath.Abs(filepath.Join(role, rel))
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	play := fmt.Sprintf(`- hosts: localhost
  gather_facts: false
  vars_files:
    - %s
  tasks:
    - ansible.builtin.include_tasks: %s
`, abs(filepath.Join("defaults", "main.yml")), abs(filepath.Join("tasks", tasks)))
	if err := os.WriteFile(filepath.Join(dir, "play.yml"), []byte(play), 0o644); err != nil {
		t.Fatal(err)
	}
	vars, err := json.Marshal(map[string]any{
		"ansible_python_interpreter":                 "/usr/bin/python3",
		"k0s_node_problem_detector_kubectl":          kubectl,
		"k0s_node_problem_detector_wait_retries":     1,
		"k0s_node_problem_detector_wait_delay":       0,
		"k0s_node_problem_detector_helm":             filepath.Join(dir, "helm-not-run"),
		"k0s_node_problem_detector_helm_env":         map[string]any{},
		"k0s_node_problem_detector_release_metadata": map[string]any{"rc": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vars.json"), vars, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(playbook, "-i", "localhost,", "-c", "local", "-e", "@vars.json", "play.yml")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "ANSIBLE_HOME="+filepath.Join(dir, "home"), "ANSIBLE_LOCAL_TEMP="+filepath.Join(dir, "tmp"),
		"ANSIBLE_NOCOLOR=1", "ANSIBLE_RETRY_FILES_ENABLED=0", "ANSIBLE_LOCALHOST_WARNING=0")
	output, _ := cmd.CombinedOutput()
	raw, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	return cmd.ProcessState.ExitCode(), string(output), strings.Split(strings.TrimSpace(string(raw)), "\n")
}

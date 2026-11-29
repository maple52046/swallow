package command

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestNodeProblemDetectorCommandsFollowTheContract checks enable and disable against platforms.md
// "Node Problem Detector": each reads the Platform and writes its spec back with only
// settings.nodeProblemDetector replaced, at the generation it read, and approves the Change Plan
// with the write only when asked; enable proposes one when it turns Auto Node Remediation on.
func TestNodeProblemDetectorCommandsFollowTheContract(t *testing.T) {
	type seen struct {
		method, path, query string
		body                map[string]any
	}
	var requests []seen
	useTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		request := seen{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&request.body)
		}
		requests = append(requests, request)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/platforms/plat-1" {
			_, _ = w.Write([]byte(`{"generation":5,"spec":{"members":[{"serverId":"s1","roles":["control-plane","workloads"]}],` +
				`"settings":{"k0sVersion":"v1.36.3+k0s.2","nodeProblemDetector":true},"machinePreparation":{"mode":"existing_os"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"platform":{},"plan":null}`))
	})
	runDetectorCommand(t, "enable", "plat-1")
	runDetectorCommand(t, "disable", "plat-1", "--approve")
	runDetectorCommand(t, "enable", "plat-1", "--approve")

	specWith := func(enabled bool) map[string]any {
		return map[string]any{"generation": float64(5), "spec": map[string]any{
			"members": []any{map[string]any{"serverId": "s1", "roles": []any{"control-plane", "workloads"}}},
			"settings": map[string]any{
				"k0sVersion":          "v1.36.3+k0s.2",
				"nodeProblemDetector": map[string]any{"enabled": enabled},
			},
			"machinePreparation": map[string]any{"mode": "existing_os"},
		}}
	}
	want := []seen{
		{method: http.MethodGet, path: "/api/v1/platforms/plat-1"},
		{method: http.MethodPut, path: "/api/v1/platforms/plat-1/spec", body: specWith(true)},
		{method: http.MethodGet, path: "/api/v1/platforms/plat-1"},
		{method: http.MethodPut, path: "/api/v1/platforms/plat-1/spec", query: "approve=true", body: specWith(false)},
		{method: http.MethodGet, path: "/api/v1/platforms/plat-1"},
		{method: http.MethodPut, path: "/api/v1/platforms/plat-1/spec", query: "approve=true", body: specWith(true)},
	}
	if !reflect.DeepEqual(requests, want) {
		t.Errorf("requests = %+v, want %+v", requests, want)
	}
}

// TestNodeProblemDetectorCustomRules checks platforms.md "Custom Monitors" from the CLI: disable and a
// plain enable keep the stored custom monitors, --npd-rules-file replaces them with the file's list
// as written (YAML block scalars included), and an empty list removes the field.
func TestNodeProblemDetectorCustomRules(t *testing.T) {
	stored := map[string]any{"name": "old", "kind": "system-log", "config": map[string]any{"plugin": "kmsg", "source": "old"}}
	var written []any
	useTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			spec := map[string]any{"generation": 2, "spec": map[string]any{
				"members":  []any{map[string]any{"serverId": "s1", "roles": []any{"control-plane", "workloads"}}},
				"settings": map[string]any{"nodeProblemDetector": map[string]any{"enabled": true, "customMonitors": []any{stored}}},
			}}
			_ = json.NewEncoder(w).Encode(spec)
			return
		}
		var body struct {
			Spec struct {
				Settings map[string]any `json:"settings"`
			} `json:"spec"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		written = append(written, body.Spec.Settings["nodeProblemDetector"])
		_, _ = w.Write([]byte(`{"platform":{},"plan":null}`))
	})
	dir := t.TempDir()
	rules := filepath.Join(dir, "rules.yaml")
	writeFile(t, rules, strings.Join([]string{
		"- name: nic-link",
		"  kind: custom-plugin",
		"  target: all",
		"  config:",
		"    plugin: custom",
		"    source: nic-link-monitor",
		"    conditions: [{type: NicLinkDown, reason: NicLinkUp, message: The NIC link is up}]",
		"  scripts:",
		"    - name: check-nic.sh",
		"      content: |",
		"        #!/bin/sh",
		"        exit 0",
	}, "\n")+"\n")
	empty := filepath.Join(dir, "empty.json")
	writeFile(t, empty, "[]")

	runDetectorCommand(t, "disable", "plat-1")
	runDetectorCommand(t, "enable", "plat-1")
	runDetectorCommand(t, "enable", "plat-1", "--npd-rules-file", rules)
	runDetectorCommand(t, "enable", "plat-1", "--npd-rules-file", empty)

	nic := map[string]any{
		"name": "nic-link", "kind": "custom-plugin", "target": "all",
		"config": map[string]any{
			"plugin": "custom", "source": "nic-link-monitor",
			"conditions": []any{map[string]any{"type": "NicLinkDown", "reason": "NicLinkUp", "message": "The NIC link is up"}},
		},
		"scripts": []any{map[string]any{"name": "check-nic.sh", "content": "#!/bin/sh\nexit 0\n"}},
	}
	want := []any{
		map[string]any{"enabled": false, "customMonitors": []any{stored}},
		map[string]any{"enabled": true, "customMonitors": []any{stored}},
		map[string]any{"enabled": true, "customMonitors": []any{nic}},
		map[string]any{"enabled": true},
	}
	if !reflect.DeepEqual(written, want) {
		t.Errorf("nodeProblemDetector writes = %#v, want %#v", written, want)
	}
}

// A rules file that is not a list is refused before any request.
func TestNodeProblemDetectorRulesFileMustBeAList(t *testing.T) {
	useTestServer(t, func(http.ResponseWriter, *http.Request) {
		t.Error("a rules file that is not a list reached the API")
	})
	rules := filepath.Join(t.TempDir(), "rules.yaml")
	writeFile(t, rules, "customMonitors: []\n")
	cmd := platformsNodeProblemDetectorCmd()
	cmd.SetArgs([]string{"enable", "plat-1", "--npd-rules-file", rules})
	cmd.SetContext(context.Background())
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "list of custom monitors") {
		t.Fatalf("enable with a non-list rules file = %v, want the list error", err)
	}
}

func runDetectorCommand(t *testing.T, args ...string) {
	t.Helper()
	cmd := platformsNodeProblemDetectorCmd()
	cmd.SetArgs(args)
	cmd.SetContext(context.Background())
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

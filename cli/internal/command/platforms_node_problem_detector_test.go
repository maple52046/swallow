package command

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

// TestNodeProblemDetectorCommandsFollowTheContract checks enable and disable against platforms.md
// "Node Problem Detector": each reads the Platform and writes its spec back with only
// settings.nodeProblemDetector replaced, at the generation it read, and only disable, whose change
// answers with a Change Plan, can approve it with the write.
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
	run := func(args ...string) {
		t.Helper()
		cmd := platformsNodeProblemDetectorCmd()
		cmd.SetArgs(args)
		cmd.SetContext(context.Background())
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	run("enable", "plat-1")
	run("disable", "plat-1", "--approve")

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
	}
	if !reflect.DeepEqual(requests, want) {
		t.Errorf("requests = %+v, want %+v", requests, want)
	}

	cmd := platformsNodeProblemDetectorCmd()
	cmd.SetArgs([]string{"enable", "plat-1", "--approve"})
	cmd.SetContext(context.Background())
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil {
		t.Error("enable accepted --approve, but turning the detector on proposes no Change Plan")
	}
}

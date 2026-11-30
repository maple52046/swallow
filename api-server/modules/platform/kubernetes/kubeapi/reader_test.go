package kubeapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// nodeListBody and leaseListBody mirror the shapes observed on a live k0s HA platform:
// dedicated controllers do not appear as nodes, and are visible only as k0s-ctrl-* leases
// whose name suffix is the controller's hostname. The managed fields are those of a k0s v1.36
// node with the Node Problem Detector: k0s writes ContainerdHasNoDeprecations=True itself.
const nodeListBody = `{
  "items": [
    {"metadata": {"name": "lab-compute-1", "labels": {}, "managedFields": [
       {"manager": "kubelet", "operation": "Update", "apiVersion": "v1", "fieldsType": "FieldsV1",
        "fieldsV1": {"f:metadata": {"f:labels": {".": {}}}}},
       {"manager": "k0s", "operation": "Update", "apiVersion": "v1", "subresource": "status", "fieldsType": "FieldsV1",
        "fieldsV1": {"f:status": {"f:conditions": {"k:{\"type\":\"ContainerdHasNoDeprecations\"}": {".": {}, "f:status": {}}}}}},
       {"manager": "node-problem-detector", "operation": "Update", "apiVersion": "v1", "subresource": "status", "fieldsType": "FieldsV1",
        "fieldsV1": {"f:status": {"f:conditions": {
          "k:{\"type\":\"AMDGPUUnhealthy\"}": {".": {}, "f:status": {}},
          "k:{\"type\":\"FrequentKubeletRestart\"}": {".": {}, "f:status": {}},
          "k:{\"type\":\"KernelDeadlock\"}": {".": {}, "f:status": {}}}}}},
       {"manager": "kubelet", "operation": "Update", "apiVersion": "v1", "subresource": "status", "fieldsType": "FieldsV1",
        "fieldsV1": {"f:status": {"f:addresses": {}, "f:conditions": {".": {},
          "k:{\"type\":\"MemoryPressure\"}": {".": {}, "f:status": {}},
          "k:{\"type\":\"Ready\"}": {".": {}, "f:status": {}}}}}}]},
     "status": {"conditions": [
                  {"type": "Ready", "status": "True"},
                  {"type": "MemoryPressure", "status": "False"},
                  {"type": "KernelDeadlock", "status": "False", "reason": "KernelHasNoDeadlock",
                   "message": "kernel has no deadlock", "lastTransitionTime": "2026-11-30T01:02:03+08:00"},
                  {"type": "AMDGPUUnhealthy", "status": "True", "reason": "AMDGPUUnhealthy",
                   "message": "GPU 2 is unhealthy", "lastTransitionTime": "not-a-time"},
                  {"type": "FrequentKubeletRestart", "status": "Maybe"},
                  {"type": "ContainerdHasNoDeprecations", "status": "True", "reason": "NoDeprecations",
                   "message": "No containerd deprecation warnings detected"}],
                "addresses": [{"type": "InternalIP", "address": "192.168.100.4"}]}},
    {"metadata": {"name": "lab-compute-2", "labels": {}, "managedFields": [
       {"manager": "kubectl-edit", "operation": "Update", "apiVersion": "v1", "subresource": "status", "fieldsType": "FieldsV1",
        "fieldsV1": {"f:status": {"f:conditions": {"k:{\"type\":\"KernelDeadlock\"}": {".": {}, "f:status": {}}}}}}]},
     "status": {"conditions": [{"type": "Ready", "status": "False"},
                               {"type": "KernelDeadlock", "status": "True", "reason": "SetByHand"}],
                "addresses": [{"type": "InternalIP", "address": "192.168.100.7"}]}}
  ]
}`

func leaseListBody(renewTime string) string {
	return `{
  "items": [
    {"metadata": {"name": "k0s-ctrl-lab-control-1"},
     "spec": {"renewTime": "` + renewTime + `", "leaseDurationSeconds": 60}},
    {"metadata": {"name": "k0s-endpoint-reconciler"},
     "spec": {"renewTime": "` + renewTime + `", "leaseDurationSeconds": 60}},
    {"metadata": {"name": "lab-compute-1"},
     "spec": {"renewTime": "` + renewTime + `", "leaseDurationSeconds": 60}}
  ]
}`
}

func newTestServer(t *testing.T, leaseBody string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/nodes":
			_, _ = w.Write([]byte(nodeListBody))
		case "/apis/coordination.k8s.io/v1/namespaces/kube-node-lease/leases":
			_, _ = w.Write([]byte(leaseBody))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
}

func TestListMembersNodesOnly(t *testing.T) {
	server := newTestServer(t, leaseListBody("2000-01-01T00:00:00Z"))
	defer server.Close()

	reader, err := NewReader(platformdomain.Connection{Endpoint: server.URL, Token: "token", Timeout: time.Second})
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}

	members, err := reader.ListMembers(context.Background())
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("expected 2 members without lease discovery, got %d: %+v", len(members), members)
	}
	for _, member := range members {
		if member.Role != "worker" {
			t.Errorf("expected worker, got %q for %s", member.Role, member.Name)
		}
	}
}

func TestListMembersReadsOnlyTheDetectorsConditions(t *testing.T) {
	server := newTestServer(t, leaseListBody("2000-01-01T00:00:00Z"))
	defer server.Close()

	reader, err := NewReader(platformdomain.Connection{Endpoint: server.URL, Token: "token", Timeout: time.Second})
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	members, err := reader.ListMembers(context.Background())
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	byName := map[string]platformdomain.Member{}
	for _, member := range members {
		byName[member.Name] = member
	}

	if got := byName["lab-compute-2"].Conditions; len(got) != 0 {
		t.Errorf("a condition the detector did not write should not be reported, even with a detector type, got %+v", got)
	}
	got := byName["lab-compute-1"].Conditions
	if len(got) != 3 {
		t.Fatalf("expected the detector's three conditions without the kubelet's or k0s's ContainerdHasNoDeprecations, got %+v", got)
	}
	gpu, restart, deadlock := got[0], got[1], got[2]
	if gpu.Type != "AMDGPUUnhealthy" || restart.Type != "FrequentKubeletRestart" || deadlock.Type != "KernelDeadlock" {
		t.Fatalf("conditions not sorted by type: %+v", got)
	}
	if gpu.Status != platformdomain.MemberConditionTrue || gpu.Message != "GPU 2 is unhealthy" || gpu.LastTransitionTime != nil {
		t.Errorf("unhealthy GPU condition = %+v, want true with no transition time", gpu)
	}
	want := time.Date(2026, 11, 29, 17, 2, 3, 0, time.UTC)
	if deadlock.Status != platformdomain.MemberConditionFalse || deadlock.Reason != "KernelHasNoDeadlock" ||
		deadlock.LastTransitionTime == nil || !deadlock.LastTransitionTime.Equal(want) ||
		deadlock.LastTransitionTime.Location() != time.UTC {
		t.Errorf("kernel deadlock condition = %+v, want false since %s in UTC", deadlock, want)
	}
	if restart.Status != platformdomain.MemberConditionUnknown {
		t.Errorf("a status Kubernetes does not define should read unknown, got %q", restart.Status)
	}
}

func TestListMembersWithControllerLeases(t *testing.T) {
	fresh := time.Now().UTC().Format(time.RFC3339Nano)
	server := newTestServer(t, leaseListBody(fresh))
	defer server.Close()

	reader, err := NewReader(platformdomain.Connection{Endpoint: server.URL, Token: "token", Timeout: time.Second,
		Settings: map[string]string{SettingControllerLeaseDiscovery: "true"}})
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}

	members, err := reader.ListMembers(context.Background())
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}

	byName := map[string]struct {
		role  string
		state string
	}{}
	for _, member := range members {
		byName[member.Name] = struct {
			role  string
			state string
		}{member.Role, member.State}
	}

	// The controller lease becomes a control-plane member named by its hostname suffix.
	controller, ok := byName["lab-control-1"]
	if !ok {
		t.Fatalf("expected lab-control-1 from controller lease, got %+v", byName)
	}
	if controller.role != "control-plane" {
		t.Errorf("expected control-plane role, got %q", controller.role)
	}
	if controller.state != "ready" {
		t.Errorf("expected ready from a fresh lease, got %q", controller.state)
	}

	// Non-controller leases (endpoint-reconciler) are ignored, and a lease that
	// duplicates a node name does not add a second member.
	if _, ok := byName["k0s-endpoint-reconciler"]; ok {
		t.Error("endpoint-reconciler lease should be ignored")
	}
	if len(members) != 3 {
		t.Fatalf("expected 2 nodes + 1 controller, got %d: %+v", len(members), members)
	}
	if byName["lab-compute-1"].role != "worker" {
		t.Errorf("node lab-compute-1 should stay worker, got %q", byName["lab-compute-1"].role)
	}
}

func TestLeaseStateStaleIsNotReady(t *testing.T) {
	now := time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)
	dur := 60
	cases := []struct {
		name      string
		renewTime string
		want      string
	}{
		{"fresh", now.Add(-5 * time.Second).Format(time.RFC3339Nano), "ready"},
		{"withinWindow", now.Add(-170 * time.Second).Format(time.RFC3339Nano), "ready"},
		{"stale", now.Add(-10 * time.Minute).Format(time.RFC3339Nano), "notready"},
		{"missing", "", "notready"},
		{"unparseable", "not-a-time", "notready"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := leaseState(tc.renewTime, &dur, now); got != tc.want {
				t.Errorf("leaseState(%q) = %q, want %q", tc.renewTime, got, tc.want)
			}
		})
	}
}

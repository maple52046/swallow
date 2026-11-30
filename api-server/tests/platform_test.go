package tests

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
)

// seedPlatform inserts a platform record directly through the repository, standing in for a
// deployment-created record so membership and lifecycle reads have something to project.
func seedPlatform(t *testing.T, f *platformFixture, id, name, gpuStackOwner string) *platformdomain.Platform {
	t.Helper()
	now := time.Now().UTC()
	platform := &platformdomain.Platform{
		ID:            id,
		SiteID:        testSiteID,
		Name:          name,
		Type:          platformdomain.PlatformTypeKubernetes,
		IntegrationID: "integration-k8s",
		GPUStackOwner: platformdomain.GPUStackOwner(gpuStackOwner),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := f.platformRepo.Create(context.Background(), platform); err != nil {
		t.Fatalf("seed platform: %v", err)
	}
	return platform
}

// Registering an existing platform was removed in decision 032: swallow manages only
// self-deployed platforms. POST /api/v1/platforms/ creates a Platform from a spec that swallow then
// installs, so the former register-existing body, which has no spec, is refused.
func TestRegisterPlatform_RouteRemoved(t *testing.T) {
	f := setupPlatform(t)
	siteID := createSite(t, f, "dc-east")

	resp := doRequest(t, f.app, "POST", "/api/v1/platforms/", map[string]any{
		"siteId":        siteID,
		"name":          "prod-k8s",
		"type":          "kubernetes",
		"gpuStackOwner": "gpu-operator",
	}, f.adminAuth(t))

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a register-existing body (no spec) status = %d, want 400", resp.StatusCode)
	}
}

// The platform is authoritative for membership: swallow records what it says.
func TestSyncMembership_WritesMembershipAxis(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-1", "gpu-node-01", "10.0.1.10", nil)
	f.platformReader.readers[platform.ID] = &fakePlatformReader{
		members: []platformdomain.Member{
			{Name: "gpu-node-01", Role: "worker", State: "ready", Addresses: []string{"10.0.1.10"}},
		},
	}

	resp := doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	report := parseBody(t, resp)
	if report["matched"].(float64) != 1 {
		t.Fatalf("expected 1 matched member, got %v", report["matched"])
	}

	membership := f.servers.servers["srv-1"].Membership
	if membership == nil {
		t.Fatal("expected the membership axis to be written")
	}
	if membership.PlatformID != "platform-1" || membership.Role != "worker" || membership.State != "ready" {
		t.Errorf("unexpected membership: %+v", membership)
	}
	// The platform's own node name is the join key for in-platform metrics.
	if membership.NodeName != "gpu-node-01" {
		t.Errorf("nodeName: got %q", membership.NodeName)
	}
}

func TestSyncMembership_MatchesByAddressWhenNameDiffers(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-1", "gpu-node-01", "10.0.1.10", nil)
	f.platformReader.readers[platform.ID] = &fakePlatformReader{
		members: []platformdomain.Member{
			{Name: "k8s-worker-7", Role: "worker", State: "ready", Addresses: []string{"10.0.1.10"}},
		},
	}

	doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, f.adminAuth(t))

	membership := f.servers.servers["srv-1"].Membership
	if membership == nil {
		t.Fatal("expected an address match to work when the name does not")
	}
	if membership.NodeName != "k8s-worker-7" {
		t.Errorf("nodeName should be the platform's name for it, got %q", membership.NodeName)
	}
}

// A platform containing machines swallow does not manage is normal and worth surfacing
// rather than silently ignoring.
func TestSyncMembership_ReportsUnmatchedMembers(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.platformReader.readers[platform.ID] = &fakePlatformReader{
		members: []platformdomain.Member{
			{Name: "someone-elses-node", Role: "worker", State: "ready"},
		},
	}

	resp := doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, f.adminAuth(t))
	report := parseBody(t, resp)

	if report["matched"].(float64) != 0 {
		t.Errorf("expected no matches, got %v", report["matched"])
	}
	unmatched := report["unmatched"].([]any)
	if len(unmatched) != 1 || unmatched[0] != "someone-elses-node" {
		t.Errorf("expected the unmatched member to be named, got %v", unmatched)
	}
}

// Leaving membership behind would show a server as part of a platform it was removed from.
func TestSyncMembership_ClearsMembershipWhenRemovedFromPlatform(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-1", "gpu-node-01", "10.0.1.10", func(s *serverdomain.Server) {
		s.Membership = &serverdomain.MembershipStatus{
			PlatformID: "platform-1", NodeName: "gpu-node-01", ObservedAt: time.Now().UTC(),
		}
	})
	f.platformReader.readers[platform.ID] = &fakePlatformReader{members: nil}

	resp := doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, f.adminAuth(t))
	if parseBody(t, resp)["cleared"].(float64) != 1 {
		t.Fatalf("expected 1 cleared, got %v", parseBody(t, resp)["cleared"])
	}
	if f.servers.servers["srv-1"].Membership != nil {
		t.Error("membership should have been cleared")
	}
}

// Attributing a membership to the wrong server would misdirect every operation aimed at
// it, so an ambiguous match is treated as no match.
func TestSyncMembership_AmbiguousHostnameIsNotMatched(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-a", "gpu-node-01", "10.0.1.10", nil)
	f.seedServer("srv-b", "gpu-node-01", "10.0.1.11", nil)
	f.platformReader.readers[platform.ID] = &fakePlatformReader{
		members: []platformdomain.Member{{Name: "gpu-node-01", Role: "worker", State: "ready"}},
	}

	resp := doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, f.adminAuth(t))
	report := parseBody(t, resp)

	if report["matched"].(float64) != 0 {
		t.Errorf("an ambiguous name must not be matched, got %v", report["matched"])
	}
	if f.servers.servers["srv-a"].Membership != nil || f.servers.servers["srv-b"].Membership != nil {
		t.Error("neither server should have been given membership")
	}
}

// A failed read keeps the previous success timestamp, so a reader can see the view is
// stale rather than being told something untrue.
func TestSyncMembership_FailureKeepsPreviousSuccess(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-1", "gpu-node-01", "10.0.1.10", nil)
	reader := &fakePlatformReader{
		members: []platformdomain.Member{{Name: "gpu-node-01", Role: "worker", State: "ready"}},
	}
	f.platformReader.readers[platform.ID] = reader
	auth := f.adminAuth(t)

	doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, auth)
	firstSuccess := f.platformRepo.platforms["platform-1"].Sync.LastSucceededAt
	if firstSuccess == nil {
		t.Fatal("expected the first sync to record success")
	}

	reader.err = &platformdomain.ReaderError{
		Kind:   platformdomain.ReaderErrorUnavailable,
		Detail: "Could not reach the Kubernetes API.",
	}
	resp := doRequest(t, f.app, "POST", "/api/v1/platforms/platform-1/sync", nil, auth)
	if parseBody(t, resp)["error"] == nil {
		t.Fatal("expected the report to carry the failure")
	}

	sync := f.platformRepo.platforms["platform-1"].Sync
	if sync.LastSucceededAt == nil || !sync.LastSucceededAt.Equal(*firstSuccess) {
		t.Error("a failed read must keep the previous success timestamp")
	}
	// The membership it already found must survive an unreachable API.
	if f.servers.servers["srv-1"].Membership == nil {
		t.Error("an unreachable platform API must not erase known membership")
	}
}

// Membership is a projection of the platform, so deleting the registration must not leave
// servers claiming to belong to something that no longer exists.
func TestDeletePlatform_ClearsMembership(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-1", "gpu-node-01", "10.0.1.10", func(s *serverdomain.Server) {
		s.Membership = &serverdomain.MembershipStatus{
			PlatformID: "platform-1", NodeName: "gpu-node-01", ObservedAt: time.Now().UTC(),
		}
	})

	resp := doRequest(t, f.app, "DELETE", "/api/v1/platforms/platform-1?recordOnly=true", nil, f.adminAuth(t))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", resp.StatusCode)
	}
	if f.servers.servers["srv-1"].Membership != nil {
		t.Error("membership should have been cleared with the platform")
	}
}

func TestUpdatePlatform_ChangeGPUStackOwner(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	owner := "gpu-operator"

	resp := doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1",
		map[string]any{"gpuStackOwner": &owner}, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if parseBody(t, resp)["gpuStackOwner"] != "gpu-operator" {
		t.Errorf("gpuStackOwner: got %v", parseBody(t, resp)["gpuStackOwner"])
	}
}

func TestUpdatePlatform_RejectsUnknownGPUStackOwner(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	owner := "whoever"

	resp := doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1",
		map[string]any{"gpuStackOwner": &owner}, f.adminAuth(t))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

// exporterOwner is no longer a Platform field: a PATCH that still sends it is answered as if it were
// absent, and the response does not carry it.
func TestUpdatePlatform_IgnoresRemovedExporterOwner(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")

	resp := doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1",
		map[string]any{"name": "prod-k8s-2", "exporterOwner": "k8s"}, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, rawBody(t, resp))
	}
	body := parseBody(t, resp)
	if body["name"] != "prod-k8s-2" {
		t.Errorf("name = %v, want prod-k8s-2", body["name"])
	}
	if _, ok := body["exporterOwner"]; ok {
		t.Errorf("response carries exporterOwner = %v, want no such field", body["exporterOwner"])
	}
}

// A Platform without Monitoring Links reads as an empty array, never null.
func TestGetPlatform_MonitoringLinksDefaultToEmpty(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "research-slurm", "provisioning")

	resp := doRequest(t, f.app, "GET", "/api/v1/platforms/platform-1", nil, f.adminAuth(t))
	links, ok := parseBody(t, resp)["monitoringLinks"].([]any)
	if !ok || len(links) != 0 {
		t.Errorf("monitoringLinks = %v, want []", links)
	}
}

// PATCH replaces the whole list with trimmed links, and [] clears it.
func TestUpdatePlatform_ReplacesAndClearsMonitoringLinks(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "research-slurm", "provisioning")

	resp := doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1", map[string]any{
		"monitoringLinks": []map[string]string{
			{"name": "  Omnistat Grafana ", "url": " https://omnistat.example.internal/grafana "},
			{"name": "Slurm accounting", "url": "http://10.0.0.5:3000/d/slurm"},
		},
	}, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, rawBody(t, resp))
	}
	links := parseBody(t, resp)["monitoringLinks"].([]any)
	first := links[0].(map[string]any)
	if len(links) != 2 || first["name"] != "Omnistat Grafana" || first["url"] != "https://omnistat.example.internal/grafana" {
		t.Errorf("monitoringLinks = %v, want two trimmed links", links)
	}

	resp = doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1",
		map[string]any{"monitoringLinks": []map[string]string{}}, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear: expected 200, got %d", resp.StatusCode)
	}
	if links := parseBody(t, resp)["monitoringLinks"].([]any); len(links) != 0 {
		t.Errorf("monitoringLinks after clear = %v, want []", links)
	}
}

// A Slurm Platform's Omnistat reports its hardware counters: the request and each compute node's
// outcome, with a null reason while a node collects. A record from before the counters existed reads
// as requested false with no nodes. The contract's validator checks both shapes.
func TestGetPlatform_ReportsTheOmnistatHardwareCounters(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "research-slurm", "provisioning")
	seedPlatform(t, f, "platform-2", "older-slurm", "provisioning")
	record := func(counters platformdomain.HardwareCounters) *platformdomain.Omnistat {
		return &platformdomain.Omnistat{
			Enabled: true, Version: platformdomain.OmnistatVersion, InstallMethod: platformdomain.ObservabilityInstallContainer,
			ObservabilityServerID: "server-a", State: platformdomain.OmnistatReady, HardwareCounters: counters,
			LastWorkflowID: "workflow-1", UpdatedAt: time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC),
		}
	}
	f.platformRepo.platforms["platform-1"].Omnistat = record(platformdomain.HardwareCounters{Requested: true, Nodes: []platformdomain.HardwareCounterNode{
		{ServerID: "server-b", State: platformdomain.HardwareCountersCollecting},
		{ServerID: "server-c", State: platformdomain.HardwareCountersUnavailable, Reason: "rocm_unsupported"},
	}})
	f.platformRepo.platforms["platform-2"].Omnistat = record(platformdomain.HardwareCounters{})

	resp := doRequest(t, f.app, "GET", "/api/v1/platforms/platform-1", nil, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET platform-1 = %d, want 200", resp.StatusCode)
	}
	counters := parseBody(t, resp)["omnistat"].(map[string]any)["hardwareCounters"]
	want := map[string]any{"requested": true, "nodes": []any{
		map[string]any{"serverId": "server-b", "state": "collecting", "reason": nil},
		map[string]any{"serverId": "server-c", "state": "unavailable", "reason": "rocm_unsupported"},
	}}
	if !reflect.DeepEqual(counters, want) {
		t.Errorf("hardwareCounters = %v, want %v", counters, want)
	}

	resp = doRequest(t, f.app, "GET", "/api/v1/platforms/platform-2", nil, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET platform-2 = %d, want 200", resp.StatusCode)
	}
	if counters := parseBody(t, resp)["omnistat"].(map[string]any)["hardwareCounters"]; !reflect.DeepEqual(counters, map[string]any{"requested": false, "nodes": []any{}}) {
		t.Errorf("an older record's hardwareCounters = %v, want requested false with no nodes", counters)
	}
}

// A Kubernetes Platform's GPU Operator reports the last run's Auto Node Remediation outcome, or null
// before a run reported one. The contract's validator checks both shapes.
func TestGetPlatform_ReportsTheAutoNodeRemediationOutcome(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "lab-k0s", "gpu-operator")
	seedPlatform(t, f, "platform-2", "older-k0s", "gpu-operator")
	reported := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	record := func(outcome *platformdomain.AutoNodeRemediationOutcome) *platformdomain.GPUOperator {
		return &platformdomain.GPUOperator{
			Settings: platformdomain.GPUOperatorSettings{
				Enabled: true, Version: "v1.5.1", AllocationMode: platformdomain.GPUAllocationDevicePlugin,
				ResourceNaming: platformdomain.GPUResourceNamingSingle, NodeLabeller: true, MetricsExporter: true,
			},
			State: platformdomain.GPUOperatorReady, LastWorkflowID: "workflow-1", UpdatedAt: reported, RemediationOutcome: outcome,
		}
	}
	f.platformRepo.platforms["platform-1"].GPUOperator = record(&platformdomain.AutoNodeRemediationOutcome{
		VirtualFunctionServerIDs: []string{"server-b"}, ReportedAt: reported,
	})
	f.platformRepo.platforms["platform-2"].GPUOperator = record(nil)

	resp := doRequest(t, f.app, "GET", "/api/v1/platforms/platform-1", nil, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET platform-1 = %d, want 200", resp.StatusCode)
	}
	outcome := parseBody(t, resp)["gpuOperator"].(map[string]any)["autoNodeRemediationOutcome"]
	want := map[string]any{"active": false, "virtualFunctionServerIds": []any{"server-b"}, "reportedAt": "2026-11-30T08:00:00Z"}
	if !reflect.DeepEqual(outcome, want) {
		t.Errorf("autoNodeRemediationOutcome = %v, want %v", outcome, want)
	}

	resp = doRequest(t, f.app, "GET", "/api/v1/platforms/platform-2", nil, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET platform-2 = %d, want 200", resp.StatusCode)
	}
	operator := parseBody(t, resp)["gpuOperator"].(map[string]any)
	if outcome, ok := operator["autoNodeRemediationOutcome"]; !ok || outcome != nil {
		t.Errorf("an unreported autoNodeRemediationOutcome = %v (present %v), want null", outcome, ok)
	}
}

// Omitting monitoringLinks leaves them alone, so a rename does not wipe the shortcuts.
func TestUpdatePlatform_OmittedMonitoringLinksAreUnchanged(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "research-slurm", "provisioning")
	f.platformRepo.platforms["platform-1"].MonitoringLinks = []platformdomain.MonitoringLink{
		{Name: "Omnistat Grafana", URL: "https://omnistat.example.internal"},
	}
	name := "research-slurm-2"

	resp := doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1", map[string]any{"name": &name}, f.adminAuth(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if links := parseBody(t, resp)["monitoringLinks"].([]any); len(links) != 1 {
		t.Errorf("monitoringLinks = %v, want the existing link kept", links)
	}
}

func TestUpdatePlatform_RejectsInvalidMonitoringLinks(t *testing.T) {
	tooMany := make([]map[string]string, 11)
	for i := range tooMany {
		tooMany[i] = map[string]string{"name": fmt.Sprintf("link %d", i), "url": "https://grafana.example"}
	}
	tests := []struct {
		name  string
		links []map[string]string
	}{
		{"missing name", []map[string]string{{"name": " ", "url": "https://grafana.example"}}},
		{"non-web scheme", []map[string]string{{"name": "x", "url": "javascript:alert(1)"}}},
		{"relative url", []map[string]string{{"name": "x", "url": "/grafana"}}},
		{"duplicate name", []map[string]string{
			{"name": "Grafana", "url": "https://a.example"}, {"name": "grafana", "url": "https://b.example"},
		}},
		{"name too long", []map[string]string{{"name": strings.Repeat("n", 65), "url": "https://grafana.example"}}},
		{"too many links", tooMany},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := setupPlatform(t)
			seedPlatform(t, f, "platform-1", "research-slurm", "provisioning")

			resp := doRequest(t, f.app, "PATCH", "/api/v1/platforms/platform-1",
				map[string]any{"monitoringLinks": tc.links}, f.adminAuth(t))
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("PATCH monitoringLinks %v = %d, want 400", tc.links, resp.StatusCode)
			}
			if links := f.platformRepo.platforms["platform-1"].MonitoringLinks; len(links) != 0 {
				t.Errorf("a refused PATCH must not store links, got %v", links)
			}
		})
	}
}

// Servers can be listed by the platform they belong to, which is what makes membership
// useful for targeting.
func TestListServers_FilterByPlatform(t *testing.T) {
	f := setupPlatform(t)
	seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.seedServer("srv-member", "gpu-node-01", "10.0.1.10", func(s *serverdomain.Server) {
		s.Membership = &serverdomain.MembershipStatus{
			PlatformID: "platform-1", NodeName: "gpu-node-01", ObservedAt: time.Now().UTC(),
		}
	})
	f.seedServer("srv-spare", "gpu-node-02", "10.0.1.11", nil)

	resp := doRequest(t, f.app, "GET", "/api/v1/servers/?platformId=platform-1", nil, f.adminAuth(t))
	body := parseBody(t, resp)
	if body["total"].(float64) != 1 {
		t.Fatalf("expected 1 platform member, got %v", body["total"])
	}
	item := body["items"].([]any)[0].(map[string]any)
	if item["id"] != "srv-member" {
		t.Errorf("wrong server returned: %v", item["id"])
	}
}

func TestPlatformResponseIncludesLifecycleProjection(t *testing.T) {
	f := setupPlatform(t)
	platform := seedPlatform(t, f, "platform-1", "prod-k8s", "provisioning")
	f.platformLifecycle.snapshots[platform.ID] = platformdomain.LifecycleSnapshot{
		Origin: "deployed", State: "uninstall_failed", OperationID: "uninstall-2",
		Deployment: &platformdomain.LifecycleOperation{
			ID: "deploy-1", Status: "succeeded", TargetServerIDs: []string{"srv-1"},
		},
		Uninstall: &platformdomain.LifecycleOperation{
			ID: "uninstall-2", Status: "failed", TargetServerIDs: []string{"srv-1"},
		},
	}

	resp := doRequest(
		t, f.app, "GET", "/api/v1/platforms/platform-1", nil, f.adminAuth(t),
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body := parseBody(t, resp)
	if body["origin"] != "deployed" || body["lifecycleState"] != "uninstall_failed" ||
		body["lifecycleOperationId"] != "uninstall-2" {
		t.Errorf("lifecycle response = %v", body)
	}
}

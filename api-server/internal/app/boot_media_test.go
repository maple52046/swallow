package app

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/maple52046/swallow/internal/adapters/bootiso/genfsimg"
	"github.com/maple52046/swallow/internal/adapters/executor/temporalworkflow"
	provisioningdomain "github.com/maple52046/swallow/internal/core/provisioning/domain"
	serverapp "github.com/maple52046/swallow/internal/core/server/application"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
	"github.com/maple52046/swallow/internal/shared/apicontract"
)

// bootMediaServers is a FindByID and List ServerRepository.
type bootMediaServers struct {
	serverdomain.ServerRepository
	servers map[string]*serverdomain.Server
}

func (r bootMediaServers) FindByID(_ context.Context, id string) (*serverdomain.Server, error) {
	if server, ok := r.servers[id]; ok {
		return server, nil
	}
	return nil, serverdomain.ErrServerNotFound
}

func (r bootMediaServers) List(_ context.Context, filter serverdomain.ListFilter) (serverdomain.ListResult, error) {
	var result serverdomain.ListResult
	for _, server := range r.servers {
		if filter.SiteID == "" || server.Source.SiteID == filter.SiteID {
			result.Servers = append(result.Servers, server)
		}
	}
	result.Total = len(result.Servers)
	return result, nil
}

// plannerISOs resolves iso-a as served and iso-missing as present without a file.
type plannerISOs struct{}

func (plannerISOs) Resolve(_ context.Context, id string) (*serverdomain.BootISOImage, error) {
	image := &serverdomain.BootISOImage{ID: id, Name: id, IntegrationID: "integration-1", URL: (plannerISOs{}).URL(id)}
	switch id {
	case "iso-a":
		return image, nil
	case "iso-missing":
		return image, serverdomain.ErrBootMediaNotConfigured
	}
	return nil, serverdomain.ErrBootISOUnknown
}

func (plannerISOs) File(_ context.Context, id string) (*serverdomain.BootISOFile, error) {
	switch id {
	case "iso-a":
		return &serverdomain.BootISOFile{ID: id, Name: id, IntegrationID: "integration-1", Path: "/boot-media/" + id, Size: 3}, nil
	case "iso-missing":
		return nil, serverdomain.ErrBootMediaNotConfigured
	}
	return nil, serverdomain.ErrBootISOUnknown
}

func (plannerISOs) URL(id string) string {
	return "http://192.0.2.1/boot-media/ipxe/" + id + "/swallow-ipxe.iso"
}

func provisionTask(serverID string) workflowdomain.Task {
	return workflowdomain.Task{
		ID: "provision-" + serverID, Kind: "provision-os", Job: "ensure-os", DependsOn: []string{"prepare"},
		Executor:   workflowdomain.RunnerKindProvisioner,
		Targets:    []workflowdomain.ResourceReference{{Kind: "server", ID: serverID}},
		Parameters: map[string]any{"request": "snapshot"},
	}
}

// Only Servers with Boot Media enabled get an ensure Task, placed before and depended on by their
// provision Task, in the same Job, with that Server's Boot ISO URL frozen in its parameters.
func TestBootMediaPlannerAddsEnsureTasks(t *testing.T) {
	planner := bootMediaPlanner{
		servers: bootMediaServers{servers: map[string]*serverdomain.Server{
			"on":  {ID: "on", Observed: serverdomain.Observed{Hostname: "hv-01"}, BootMedia: &serverdomain.BootMediaSetting{Enabled: true, ISOID: "iso-a"}},
			"off": {ID: "off", BootMedia: &serverdomain.BootMediaSetting{Enabled: false, ISOID: "iso-a"}},
			"new": {ID: "new"},
		}},
		isos: plannerISOs{},
	}
	steps := []workflowdomain.Task{{ID: "prepare", Kind: "noop"}, provisionTask("on"), provisionTask("off"), provisionTask("new")}
	got, err := planner.withEnsureTasks(context.Background(), steps)
	if err != nil {
		t.Fatalf("withEnsureTasks error = %v", err)
	}
	var ids []string
	for _, step := range got {
		ids = append(ids, step.ID)
	}
	if want := []string{"prepare", "ensure-boot-media-on", "provision-on", "provision-off", "provision-new"}; !equalStringSlices(ids, want) {
		t.Fatalf("steps = %v, want %v", ids, want)
	}
	ensure, provision := got[1], got[2]
	if ensure.Kind != ensureBootMediaTaskKind || ensure.Executor != workflowdomain.RunnerKindInternal || ensure.Job != "ensure-os" {
		t.Errorf("ensure task = %+v, want an internal ensure-boot-media Task in the provision Job", ensure)
	}
	if ensure.Parameters["isoUrl"] != (plannerISOs{}).URL("iso-a") || ensure.Parameters["isoId"] != "iso-a" {
		t.Errorf("ensure parameters = %v, want the Server's Boot ISO id and URL", ensure.Parameters)
	}
	if want := []string{"prepare", "ensure-boot-media-on"}; !equalStringSlices(provision.DependsOn, want) {
		t.Errorf("provision DependsOn = %v, want %v", provision.DependsOn, want)
	}
	if provision.Parameters[bootMediaISOParameter] != (plannerISOs{}).URL("iso-a") || provision.Parameters["request"] != "snapshot" {
		t.Errorf("provision parameters = %v, want the request kept and the frozen ISO URL added", provision.Parameters)
	}
	if !equalStringSlices(steps[1].DependsOn, []string{"prepare"}) || steps[1].Parameters[bootMediaISOParameter] != nil {
		t.Error("withEnsureTasks mutated the caller's provision Task")
	}
	if !equalStringSlices(got[3].DependsOn, []string{"prepare"}) || got[3].Parameters[bootMediaISOParameter] != nil {
		t.Errorf("provision-off = %+v, want unchanged", got[3])
	}
}

// fakeBootRecoverer records RecoverDeploymentBoot calls and reports a change when changed is set.
type fakeBootRecoverer struct {
	changed bool
	calls   []bool
	isoURL  string
}

func (f *fakeBootRecoverer) RecoverDeploymentBoot(_ context.Context, _, isoURL string, notBooted bool) (bool, error) {
	f.calls = append(f.calls, notBooted)
	f.isoURL = isoURL
	return f.changed, nil
}

func watchFixture(t *testing.T, recoverer *fakeBootRecoverer) *bootMediaWatch {
	t.Helper()
	executor := providerStepExecutor{bootMedia: recoverer, bootMediaMediaWait: time.Minute, bootMediaBootWait: 5 * time.Minute}
	step := temporalworkflow.StepExecutionInput{Step: provisionTask("srv")}
	step.Step.Parameters = map[string]any{bootMediaISOParameter: "http://frozen/x.iso"}
	return executor.newBootMediaWatch(step)
}

var watchStart = time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)

// progressAt is a deployment attempt that started four minutes before the first Deploying
// reading (the ensure Task's mount and settle) and whose newest provider event is eventType.
func progressAt(eventType string) deploymentProgress {
	start := watchStart.Add(-4 * time.Minute)
	return deploymentProgress{notBefore: start, since: watchStart, shown: providerEvent{eventType: eventType, at: watchStart}}
}

// Both checks are timed from the first Deploying reading, not from the attempt's start; the media
// check runs once and, even when it remounted, the boot check still runs once while the provider
// has recorded nothing since the deployment start.
func TestBootMediaWatchChecksMediaThenBoot(t *testing.T) {
	recoverer := &fakeBootRecoverer{changed: true}
	watch := watchFixture(t, recoverer)
	deploying := progressAt("Deploying")
	for _, at := range []time.Duration{0, 59 * time.Second, time.Minute, 2 * time.Minute, 4*time.Minute + 59*time.Second} {
		if watch.observe(context.Background(), "srv", deploying, watchStart.Add(at)) {
			t.Fatalf("observe at %s reported a restart", at)
		}
	}
	if len(recoverer.calls) != 1 || recoverer.calls[0] {
		t.Fatalf("calls before the boot check = %v, want the media check only", recoverer.calls)
	}
	if !watch.observe(context.Background(), "srv", deploying, watchStart.Add(5*time.Minute)) {
		t.Error("boot check did not report its restart")
	}
	if watch.observe(context.Background(), "srv", deploying, watchStart.Add(20*time.Minute)) {
		t.Error("the watch restarted the host twice")
	}
	if len(recoverer.calls) != 2 || !recoverer.calls[1] || recoverer.isoURL != "http://frozen/x.iso" {
		t.Errorf("calls = %v with %q, want one not-booted recovery with the frozen URL", recoverer.calls, recoverer.isoURL)
	}
}

// The boot check never restarts a host that reached the provisioner, nor one whose provider
// reports no events; and a Task without a frozen ISO URL is never watched.
func TestBootMediaWatchLeavesProgressingAndUnknownBootsAlone(t *testing.T) {
	for name, progress := range map[string]deploymentProgress{
		"network-booted": progressAt("Performing PXE boot"),
		"no events":      {notBefore: watchStart, since: watchStart},
	} {
		recoverer := &fakeBootRecoverer{}
		watch := watchFixture(t, recoverer)
		for _, at := range []time.Duration{0, time.Minute, 5 * time.Minute, 20 * time.Minute} {
			watch.observe(context.Background(), "srv", progress, watchStart.Add(at))
		}
		if len(recoverer.calls) != 1 || recoverer.calls[0] {
			t.Errorf("%s: calls = %v, want the media check only", name, recoverer.calls)
		}
	}

	recoverer := &fakeBootRecoverer{}
	inert := (providerStepExecutor{bootMedia: recoverer}).newBootMediaWatch(temporalworkflow.StepExecutionInput{Step: provisionTask("srv")})
	inert.observe(context.Background(), "srv", progressAt("Deploying"), watchStart.Add(time.Hour))
	if len(recoverer.calls) != 0 {
		t.Errorf("calls = %v, want none without a frozen ISO URL", recoverer.calls)
	}
}

// An enabled Server without a served Boot ISO (none chosen, deleted, file missing) still gets its
// ensure Task, with an empty URL, so the deployment stops with boot_media_not_configured instead
// of booting a host that cannot reach the provisioner. A Boot ISO that still exists keeps its id,
// which libvirt Boot Media uploads without a URL.
func TestBootMediaPlannerFreezesNoURLWithoutServedBootISO(t *testing.T) {
	wantID := map[string]string{"": "", "iso-gone": "", "iso-missing": "iso-missing"}
	for _, isoID := range []string{"", "iso-gone", "iso-missing"} {
		planner := bootMediaPlanner{
			servers: bootMediaServers{servers: map[string]*serverdomain.Server{
				"on": {ID: "on", BootMedia: &serverdomain.BootMediaSetting{Enabled: true, ISOID: isoID}},
			}},
			isos: plannerISOs{},
		}
		got, err := planner.withEnsureTasks(context.Background(), []workflowdomain.Task{provisionTask("on")})
		if err != nil {
			t.Fatalf("withEnsureTasks(%q) error = %v", isoID, err)
		}
		if len(got) != 2 || got[0].Kind != ensureBootMediaTaskKind || got[0].Parameters["isoUrl"] != "" || got[0].Parameters["isoId"] != wantID[isoID] {
			t.Errorf("withEnsureTasks(%q) = %+v, want an ensure Task with an empty isoUrl and isoId %q", isoID, got, wantID[isoID])
		}
	}
}

func TestBootMediaPlannerZeroValueIsNoOp(t *testing.T) {
	steps := []workflowdomain.Task{provisionTask("a")}
	got, err := (bootMediaPlanner{}).withEnsureTasks(context.Background(), steps)
	if err != nil || len(got) != 1 {
		t.Fatalf("zero planner = %v, %v; want the steps unchanged", got, err)
	}
}

// fakeEnsurer records the Ensure call.
type fakeEnsurer struct {
	err              error
	serverID, isoURL string
	isoID            string
}

func (f *fakeEnsurer) Ensure(_ context.Context, serverID string, iso serverapp.BootISORef) (serverapp.EnsureOutcome, error) {
	f.serverID, f.isoURL, f.isoID = serverID, iso.URL, iso.ID
	return serverapp.EnsureOutcome{}, f.err
}

// fakeRecognizer is a bootISOMountRecognizer; onAdopt stands for what recognizing a Server changes.
type fakeRecognizer struct {
	err     error
	onAdopt func(serverID string)
	calls   int
}

func (f *fakeRecognizer) Adopt(_ context.Context, serverID string) (bool, error) {
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	if f.onAdopt != nil {
		f.onAdopt(serverID)
	}
	return f.onAdopt != nil, nil
}

func ensureInput(isoURL string) temporalworkflow.StepExecutionInput {
	return temporalworkflow.StepExecutionInput{Step: workflowdomain.Task{
		ID: "ensure-boot-media-srv", Kind: ensureBootMediaTaskKind,
		Targets:    []workflowdomain.ResourceReference{{Kind: "server", ID: "srv"}},
		Parameters: map[string]any{"isoUrl": isoURL},
	}}
}

func TestEnsureBootMediaStep(t *testing.T) {
	ensurer := &fakeEnsurer{}
	executor := platformWorkflowStepExecutor{bootMedia: ensurer}
	result := executor.Execute(context.Background(), ensureInput("http://frozen/x.iso"))
	if result.Status != workflowdomain.TaskSucceeded || ensurer.serverID != "srv" || ensurer.isoURL != "http://frozen/x.iso" {
		t.Fatalf("result = %+v, ensure(%q, %q); want success for the Task's Server and URL", result, ensurer.serverID, ensurer.isoURL)
	}

	ensurer.err = &serverdomain.BootMediaError{Err: serverdomain.ErrBMCUnreachable, Server: "hv-01"}
	result = executor.Execute(context.Background(), ensureInput("http://frozen/x.iso"))
	if result.Status != workflowdomain.TaskFailed || result.Error == nil || !result.Error.Retryable {
		t.Errorf("result = %+v, want a retryable failure while the BMC is unreachable", result)
	}

	result = executor.Execute(context.Background(), ensureInput(""))
	if result.Status != workflowdomain.TaskFailed || result.Error.Code != "boot_media_not_configured" || result.Error.Retryable {
		t.Errorf("result = %+v, want a non-retryable failure without an ISO URL", result)
	}

	// A Boot ISO frozen by id only (no base URL) reaches the use case, which decides by method; a
	// frozen Boot ISO the method cannot use stays unusable, so it is not retryable.
	ensurer.err = nil
	input := ensureInput("")
	input.Step.Parameters["isoId"] = "iso-a"
	if result := executor.Execute(context.Background(), input); result.Status != workflowdomain.TaskSucceeded || ensurer.isoID != "iso-a" {
		t.Errorf("result = %+v, ensure id %q; want success with the frozen id", result, ensurer.isoID)
	}
	ensurer.err = &serverdomain.BootMediaError{Err: serverdomain.ErrBootMediaNotConfigured, Server: "hv-01"}
	if result := executor.Execute(context.Background(), input); result.Error == nil || result.Error.Code != "boot_media_not_configured" || result.Error.Retryable {
		t.Errorf("result = %+v, want a non-retryable boot_media_not_configured", result)
	}
}

// A failed ensure carries a diagnostic that tells a rejected account from a refused request and
// from an unreachable BMC, with the BMC endpoint and request, and never the credential.
func TestEnsureBootMediaFailureDiagnostic(t *testing.T) {
	const root = "https://10.0.0.9/redfish/v1"
	cases := []struct {
		name        string
		err         error
		class       workflowdomain.FailureClass
		remediation string
	}{
		{"rejected account", &serverdomain.BootMediaError{Err: serverdomain.ErrBMCUnreachable, Server: "hv-01",
			Detail: "The BMC rejected the account (HTTP 401).", Endpoint: root, Operation: "GET /redfish/v1/Systems", Permanent: true},
			workflowdomain.FailurePermanent, "BMC account"},
		{"refused request", &serverdomain.BootMediaError{Err: serverdomain.ErrBootMediaUnsupported, Server: "hv-01",
			Detail: "The BMC refused GET /redfish/v1/Systems/1/Bios with HTTP 403: Not licensed.", Endpoint: root,
			Operation: "GET /redfish/v1/Systems/1/Bios", Permanent: true},
			workflowdomain.FailurePermanent, "license"},
		{"unreachable", &serverdomain.BootMediaError{Err: serverdomain.ErrBMCUnreachable, Server: "hv-01",
			Detail: "Get https://admin:secret@10.0.0.9/redfish/v1: dial tcp 10.0.0.9:443: i/o timeout", Endpoint: root, Operation: "GET /redfish/v1"},
			workflowdomain.FailureTransient, "answers"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			executor := platformWorkflowStepExecutor{bootMedia: &fakeEnsurer{err: tc.err}}
			result := executor.Execute(context.Background(), ensureInput("http://frozen/x.iso"))
			if result.Error == nil || result.Error.Code != "boot_media_ensure_failed" || !result.Error.Retryable {
				t.Fatalf("error = %+v, want a retryable boot_media_ensure_failed", result.Error)
			}
			d := result.Error.Diagnostic
			if d == nil {
				t.Fatal("no diagnostic")
			}
			failure := tc.err.(*serverdomain.BootMediaError)
			if d.FailureClass != tc.class || d.Target == nil || d.Target.ID != "srv" || d.Endpoint != root ||
				d.Operation != failure.Operation || !strings.Contains(d.Remediation, tc.remediation) || d.Cause == "" {
				t.Errorf("diagnostic = %+v, want class %s for Server srv at %s, operation %q, remediation about %q",
					d, tc.class, root, failure.Operation, tc.remediation)
			}
			if strings.Contains(d.Cause+d.Endpoint+d.Remediation, "secret") {
				t.Errorf("diagnostic = %+v leaks the credential", d)
			}
		})
	}
}

// fakeBMCProvider is a provisioner with the PowerConfiguration capability.
type fakeBMCProvider struct {
	provisioningdomain.OSProvisioningProvider
	config *provisioningdomain.PowerConfiguration
	err    error
}

func (p fakeBMCProvider) Capabilities() provisioningdomain.ProviderCapabilities {
	return provisioningdomain.ProviderCapabilities{PowerConfiguration: true}
}

func (p fakeBMCProvider) PowerConfiguration(context.Context, string) (*provisioningdomain.PowerConfiguration, error) {
	return p.config, p.err
}

type fakeBMCProviders struct {
	provider provisioningdomain.OSProvisioningProvider
}

func (f fakeBMCProviders) For(context.Context, string) (provisioningdomain.OSProvisioningProvider, error) {
	return f.provider, nil
}

// The endpoint source asks the power adapter of the Power Configuration for the method: a
// bmc-family driver of a machine outside a VM host gives redfish (decision 054), and a virsh driver
// gives libvirt with the swallow Server its address names (decision 055).
func TestBootMediaEndpointSourceMapsProvisionerAnswers(t *testing.T) {
	server := &serverdomain.Server{ID: "srv", Hardware: serverdomain.Hardware{SystemUUID: "uuid-1"}, Source: serverdomain.Source{SiteID: "site-1"}}
	hypervisor := &serverdomain.Server{ID: "hv-1", Source: serverdomain.Source{SiteID: "site-1"},
		Observed: serverdomain.Observed{Hostname: "hv-01", Addresses: []string{"10.140.168.22"}}}
	servers := bootMediaServers{servers: map[string]*serverdomain.Server{"srv": server, "hv-1": hypervisor}}
	source := newBootMediaEndpointSource(fakeBMCProviders{provider: fakeBMCProvider{
		config: &provisioningdomain.PowerConfiguration{Driver: "ipmi", Address: "10.0.0.5", Username: "maas", Password: "pw", NodeID: "Self"},
	}}, servers)
	endpoint, err := source.BootMediaEndpoint(context.Background(), server)
	if err != nil {
		t.Fatalf("BootMediaEndpoint error = %v", err)
	}
	if bmc := endpoint.BMC; endpoint.Method != serverdomain.BootMediaMethodRedfish || bmc == nil || bmc.Address != "10.0.0.5" || bmc.Password != "pw" ||
		bmc.SystemHint != "Self" || bmc.HostUUID != "uuid-1" || bmc.PowerType != "ipmi" {
		t.Errorf("endpoint = %+v", endpoint)
	}

	for host, want := range map[string]*serverdomain.Server{"10.140.168.22": hypervisor, "HV-01": hypervisor, "10.9.9.9": nil} {
		source := newBootMediaEndpointSource(fakeBMCProviders{provider: fakeBMCProvider{
			config: &provisioningdomain.PowerConfiguration{Driver: "virsh", Address: "qemu+ssh://ubuntu@" + host + "/system", PowerID: "lab-1"},
		}}, servers)
		endpoint, err := source.BootMediaEndpoint(context.Background(), server)
		if err != nil {
			t.Fatalf("BootMediaEndpoint(virsh %s) error = %v", host, err)
		}
		if l := endpoint.Libvirt; endpoint.Method != serverdomain.BootMediaMethodLibvirt || l == nil || l.Hypervisor != want || l.Account != "ubuntu" || l.Domain != "lab-1" {
			t.Errorf("endpoint(virsh %s) = %+v, want libvirt on %v", host, endpoint.Libvirt, want)
		}
	}

	cases := []struct {
		name   string
		config *provisioningdomain.PowerConfiguration
		err    error
		want   error
	}{
		{"virsh without a domain", &provisioningdomain.PowerConfiguration{Driver: "virsh", Address: "qemu+ssh://h/system"}, nil, serverdomain.ErrNoBMC},
		{"VM-host member", &provisioningdomain.PowerConfiguration{Driver: "ipmi", Address: "10.0.0.5", ManagedBy: "kvm-3"}, nil, serverdomain.ErrNoBMC},
		{"virsh VM-host member", &provisioningdomain.PowerConfiguration{Driver: "virsh", Address: "qemu+ssh://h/system", PowerID: "vm", ManagedBy: "kvm-3"}, nil, serverdomain.ErrNoBMC},
		{"no driver", &provisioningdomain.PowerConfiguration{}, nil, serverdomain.ErrNoBMC},
		{"unknown driver", &provisioningdomain.PowerConfiguration{Driver: "lxd", Address: "https://h"}, nil, serverdomain.ErrNoBMC},
		{"no BMC address", &provisioningdomain.PowerConfiguration{Driver: "redfish"}, nil, serverdomain.ErrNoBMC},
		{"machine gone", nil, provisioningdomain.ErrMachineNotFound, serverdomain.ErrNoBMC},
		{"not an admin", nil, &provisioningdomain.ProviderError{Kind: provisioningdomain.ProviderErrorAuth}, serverdomain.ErrBMCCredentialUnavailable},
		{"provisioner down", nil, &provisioningdomain.ProviderError{Kind: provisioningdomain.ProviderErrorUnavailable}, serverdomain.ErrBMCConnectionUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := newBootMediaEndpointSource(fakeBMCProviders{provider: fakeBMCProvider{config: tc.config, err: tc.err}}, servers)
			if _, err := source.BootMediaEndpoint(context.Background(), server); !errors.Is(err, tc.want) {
				t.Errorf("BootMediaEndpoint error = %v, want %v", err, tc.want)
			}
		})
	}
}

// The ISO route serves a Boot ISO by id with HEAD and byte ranges, which BMC HTTP virtual media
// requires, and serves nothing for an unknown or malformed id — never a path outside the Boot
// Media directory.
func TestServeBootISO(t *testing.T) {
	dir := t.TempDir()
	const id = "6b3f0c1e-4f7a-4f53-9d2a-2a7f1d0c9e11"
	if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id, genfsimg.BootISOFileName), []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("not an ISO"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := genfsimg.NewGenfsimgBuilder(dir, t.TempDir(), "http://192.0.2.1/")
	app := fiber.New()
	app.Use(apicontract.ResponseValidator(t))
	app.Get(bootISORoute, serveBootISO(files))
	path := "/boot-media/ipxe/" + id + "/swallow-ipxe.iso"
	if got := files.URL(id); got != "http://192.0.2.1"+path {
		t.Fatalf("URL = %q, want the route under the base URL", got)
	}

	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Range", "bytes=4-7")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != fiber.StatusPartialContent || string(body) != "4567" || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("range GET = %d %q (Accept-Ranges %q), want 206 \"4567\"", resp.StatusCode, body, resp.Header.Get("Accept-Ranges"))
	}

	resp, err = app.Test(httptest.NewRequest("HEAD", path, nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK || resp.Header.Get("Content-Length") != "16" {
		t.Errorf("HEAD = %d length %q, want 200 and the file size", resp.StatusCode, resp.Header.Get("Content-Length"))
	}

	for _, bad := range []string{
		"/boot-media/ipxe/7c4e2d1f-0000-4000-8000-000000000000/swallow-ipxe.iso",
		"/boot-media/ipxe/..%2Fsecret.txt/swallow-ipxe.iso",
		"/boot-media/ipxe/not-an-id/swallow-ipxe.iso",
	} {
		resp, err := app.Test(httptest.NewRequest("GET", bad, nil))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", bad, resp.StatusCode)
		}
	}
}

// The catalog resolves a Boot ISO only when it is served, reports the retired installation URL
// for a setting that names none, and maps a missing record to ErrBootISOUnknown.
func TestBootISOCatalog(t *testing.T) {
	dir := t.TempDir()
	const id = "6b3f0c1e-4f7a-4f53-9d2a-2a7f1d0c9e11"
	repo := &catalogRepo{iso: &provisioningdomain.BootISO{ID: id, Name: "south-rack", IntegrationID: "integration-1"}}
	catalog := newBootISOCatalog(repo, genfsimg.NewGenfsimgBuilder(dir, t.TempDir(), "http://192.0.2.1"), "http://192.0.2.1")

	if image, err := catalog.Resolve(context.Background(), id); !errors.Is(err, serverdomain.ErrBootMediaNotConfigured) || image == nil || image.Name != "south-rack" {
		t.Errorf("Resolve without a file = %+v, %v; want the image and ErrBootMediaNotConfigured", image, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id, genfsimg.BootISOFileName), []byte("iso"), 0o600); err != nil {
		t.Fatal(err)
	}
	image, err := catalog.Resolve(context.Background(), id)
	if err != nil || image.IntegrationID != "integration-1" || image.URL != "http://192.0.2.1/boot-media/ipxe/"+id+"/swallow-ipxe.iso" {
		t.Errorf("Resolve = %+v, %v; want the served image", image, err)
	}
	if _, err := catalog.Resolve(context.Background(), "7c4e2d1f-0000-4000-8000-000000000000"); !errors.Is(err, serverdomain.ErrBootISOUnknown) {
		t.Errorf("Resolve(unknown) error = %v, want ErrBootISOUnknown", err)
	}
	file, err := catalog.File(context.Background(), id)
	if err != nil || file.Size != 3 || file.IntegrationID != "integration-1" || file.Path != filepath.Join(dir, id, genfsimg.BootISOFileName) {
		t.Errorf("File = %+v, %v; want the ISO file", file, err)
	}
	if _, err := newBootISOCatalog(repo, genfsimg.NewGenfsimgBuilder(dir, "", ""), "").File(context.Background(), id); err != nil {
		t.Errorf("File without a base URL error = %v, want the file", err)
	}
	if got := catalog.URL(""); got != "http://192.0.2.1/boot-media/ipxe/swallow-ipxe.iso" {
		t.Errorf("URL(\"\") = %q, want the retired installation ISO URL", got)
	}
	if got := newBootISOCatalog(repo, genfsimg.NewGenfsimgBuilder(dir, "", ""), "").URL(id); got != "" {
		t.Errorf("URL without a base URL = %q, want empty", got)
	}
}

// catalogRepo is a one-record BootISORepository.
type catalogRepo struct {
	provisioningdomain.BootISORepository
	iso *provisioningdomain.BootISO
}

func (r *catalogRepo) FindByID(_ context.Context, id string) (*provisioningdomain.BootISO, error) {
	if r.iso != nil && r.iso.ID == id {
		return r.iso, nil
	}
	return nil, provisioningdomain.ErrBootISONotFound
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

package application

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/core/store/storetest"
	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
)

// fakeGPUOperatorRecorder applies GPUOperatorRecorder writes to the deploy fake's in-memory
// Platforms, so tests read the record back the way the API would.
type fakeGPUOperatorRecorder struct {
	platforms *deployFakePlatformRepo
}

func (r *fakeGPUOperatorRecorder) SetGPUOperator(
	_ context.Context, id string, operator *platformdomain.GPUOperator, owner platformdomain.GPUStackOwner,
) error {
	platform, ok := r.platforms.platforms[id]
	if !ok {
		return platformdomain.ErrPlatformNotFound
	}
	if operator == nil {
		platform.GPUOperator = nil
	} else {
		copied := *operator
		platform.GPUOperator = &copied
	}
	platform.GPUStackOwner = owner
	return nil
}

func (r *fakeGPUOperatorRecorder) UpdateGPUOperatorState(
	context.Context, string, string, platformdomain.GPUOperatorState, time.Time,
) (bool, error) {
	return false, nil
}

// RecordRemediationOutcome applies the write under the record's fence, as the store does.
func (r *fakeGPUOperatorRecorder) RecordRemediationOutcome(
	_ context.Context, id, workflowID string, outcome platformdomain.AutoNodeRemediationOutcome,
) (bool, error) {
	platform, ok := r.platforms.platforms[id]
	if !ok || platform.GPUOperator == nil || platform.GPUOperator.LastWorkflowID != workflowID {
		return false, nil
	}
	platform.GPUOperator.RemediationOutcome = &outcome
	return true, nil
}

// withAMDGPU gives a Server one AMD compute GPU group, which lets a workload node enable the GPU
// Operator.
func withAMDGPU(server *serverdomain.Server) *serverdomain.Server {
	server.Observed.GPUs = []serverdomain.GPU{{
		Vendor: "Advanced Micro Devices, Inc. [AMD/ATI]", Count: 8, Kind: serverdomain.GPUKindCompute,
	}}
	return server
}

func gpuServers() []*serverdomain.Server {
	servers := haServers()
	withAMDGPU(servers[0]) // c1: a dedicated controller, so it does not count
	withAMDGPU(servers[3]) // w1: the only workload node
	return servers
}

func TestDeployWithGPUOperatorRecordsTheWorkflowBeforeLaunch(t *testing.T) {
	service, launcher, platforms := newDeployHarness(gpuServers()...)
	input := validDeployInput()
	input.GPUStackOwner = ""
	input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true, NodeLabeller: true}

	result, err := service.Deploy(context.Background(), input)
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	launch := launcher.launched
	if launch == nil || launch.OperationID == "" {
		t.Fatalf("Deploy launch = %+v, want a preassigned OperationID", launch)
	}
	platform := platforms.platforms[result.PlatformID]
	if platform.GPUStackOwner != platformdomain.GPUStackOwnerGPUOperator {
		t.Errorf("gpuStackOwner = %q, want gpu-operator derived from the enabled operator", platform.GPUStackOwner)
	}
	record := platform.GPUOperator
	if record == nil || record.LastWorkflowID != launch.OperationID || record.State != platformdomain.GPUOperatorInstalling {
		t.Fatalf("GPU Operator record = %+v, want installing and fenced on %s", record, launch.OperationID)
	}
	vars := launch.GPUOperatorVars
	if _, listed := vars["swallow_amd_gpu_operator_node_ids"]; listed {
		t.Errorf("GPU Operator vars = %v, want no node list: the operator's NFD decides the nodes", vars)
	}
	if vars[varGPUOperatorState] != "present" || vars[varGPUOperatorControllerID] != "c1" ||
		vars[varGPUOperatorAllocationMode] != "device-plugin" || vars[varGPUOperatorVersion] != "v1.5.1" {
		t.Errorf("GPU Operator vars = %v, want present device-plugin v1.5.1 run from c1", vars)
	}
	images, _ := vars[varGPUOperatorImages].(map[string]any)
	if images["devicePlugin"] != "docker.io/rocm/k8s-device-plugin:1.31.0.11" {
		t.Errorf("GPU Operator images = %v, want the release's pinned device plugin", images)
	}
}

func TestDeployWithoutGPUOperatorKeepsProvisioningOwner(t *testing.T) {
	service, launcher, platforms := newDeployHarness(haServers()...)
	input := validDeployInput()
	input.GPUStackOwner = ""

	result, err := service.Deploy(context.Background(), input)
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	// The Workflow id is always preassigned now, because the deployment is planned before it is
	// accepted in one transaction.
	if launcher.launched.GPUOperatorVars != nil || launcher.launched.OperationID == "" {
		t.Errorf("launch = %+v, want no GPU Operator Job and a preassigned id", launcher.launched)
	}
	platform := platforms.platforms[result.PlatformID]
	if platform.GPUStackOwner != platformdomain.GPUStackOwnerProvisioning || platform.GPUOperator != nil {
		t.Errorf("platform = %+v, want provisioning and no GPU Operator record", platform)
	}
}

func TestDeployGPUOperatorRejectsContradictionsBeforeCreatingAnything(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*DeployPlatformInput)
	}{
		{name: "provisioning owner", modify: func(input *DeployPlatformInput) { input.GPUStackOwner = "provisioning" }},
		{name: "DRA on an old cluster", modify: func(input *DeployPlatformInput) {
			input.Spec.K0sVersion = "v1.33.1+k0s.0"
			input.GPUOperator.AllocationMode = platformdomain.GPUAllocationDRA
		}},
		{name: "a Slurm platform", modify: func(input *DeployPlatformInput) { input.Type = platformdomain.PlatformTypeSlurm }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service, launcher, platforms := newDeployHarness(gpuServers()...)
			input := validDeployInput()
			input.GPUStackOwner = ""
			input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true}
			tc.modify(&input)

			_, err := service.Deploy(context.Background(), input)
			if !errors.Is(err, platformdomain.ErrInvalidGPUOperator) {
				t.Fatalf("Deploy error = %v, want ErrInvalidGPUOperator", err)
			}
			if launcher.launched != nil || len(platforms.platforms) != 0 {
				t.Errorf("Deploy created %d platforms and launched %v, want nothing", len(platforms.platforms), launcher.launched)
			}
		})
	}
}

func TestDeployGPUOperatorNeedsAnAMDWorkloadNode(t *testing.T) {
	servers := haServers()
	withAMDGPU(servers[0]) // only c1, a dedicated controller, has an AMD GPU
	service, _, _ := newDeployHarness(servers...)
	input := validDeployInput()
	input.GPUStackOwner = ""
	input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true}

	if _, err := service.Deploy(context.Background(), input); !errors.Is(err, platformdomain.ErrInvalidGPUOperator) {
		t.Errorf("Deploy without AMD GPUs error = %v, want ErrInvalidGPUOperator", err)
	}
}

// The GPU Operator's exporter needs the port the standalone exporter holds, and a target claimed by
// the Platform can no longer have its standalone exporter uninstalled, so a deployment that turns
// the operator's exporter on refuses targets that still run the standalone one, before anything is
// written.
func TestDeployGPUOperatorExporterRefusesTargetsWithTheStandaloneExporter(t *testing.T) {
	tests := []struct {
		name     string
		exporter bool
		running  []string
		refused  bool
	}{
		{name: "the operator's exporter on a target with the standalone one", exporter: true, running: []string{"w1"}, refused: true},
		{name: "the standalone exporter on a controller", exporter: true, running: []string{"c2"}, refused: true},
		{name: "the operator without its exporter", exporter: false, running: []string{"w1"}},
		{name: "no standalone exporter", exporter: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			servers := gpuServers()
			service, launcher, platforms := newDeployHarness(servers...)
			service.platformService.exporterAssignments = &recordingExporterAssignments{running: tc.running}
			input := validDeployInput()
			input.GPUStackOwner = ""
			input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true, MetricsExporter: tc.exporter}

			_, err := service.Deploy(context.Background(), input)
			if !tc.refused {
				if err != nil {
					t.Fatalf("Deploy: %v", err)
				}
				return
			}
			if !errors.Is(err, platformdomain.ErrGPUOperatorConflict) {
				t.Fatalf("Deploy error = %v, want ErrGPUOperatorConflict", err)
			}
			for _, server := range servers {
				if server.ID == tc.running[0] && !strings.Contains(err.Error(), "still runs on "+server.DisplayName()+" ") {
					t.Errorf("Deploy error = %v, want it to name %s", err, server.DisplayName())
				}
			}
			if !strings.Contains(err.Error(), "uninstall it there first") {
				t.Errorf("Deploy error = %v, want it to say what to do", err)
			}
			if launcher.launched != nil || len(platforms.platforms) != 0 {
				t.Errorf("Deploy created %d platforms and launched %v, want nothing", len(platforms.platforms), launcher.launched)
			}
		})
	}
}

// recordingGPUOperatorLauncher captures the change launch and can refuse it.
type recordingGPUOperatorLauncher struct {
	launched *platformdomain.GPUOperatorLaunch
	err      error
}

// recordedGPUOperatorChange is the opaque plan recordingGPUOperatorLauncher hands back.
type recordedGPUOperatorChange struct{ workflowID string }

func (c recordedGPUOperatorChange) OperationID() string { return c.workflowID }

func (l *recordingGPUOperatorLauncher) PrepareGPUOperator(_ context.Context, launch platformdomain.GPUOperatorLaunch) (platformdomain.PreparedWorkflow, error) {
	l.launched = &launch
	if l.err != nil {
		return nil, l.err
	}
	return recordedGPUOperatorChange{workflowID: launch.WorkflowID}, nil
}

func (l *recordingGPUOperatorLauncher) PersistGPUOperator(_ context.Context, prepared platformdomain.PreparedWorkflow) (string, error) {
	return prepared.OperationID(), nil
}

// gpuOperatorHarness is an active swallow-deployed HA Platform "p1" whose c1 controller also
// runs workloads, with AMD GPUs on c1 and w1.
func gpuOperatorHarness(t *testing.T, state platformdomain.PlatformLifecycleState) (*GPUOperatorService, *recordingGPUOperatorLauncher, *deployFakePlatformRepo) {
	t.Helper()
	platforms := &deployFakePlatformRepo{platforms: map[string]*platformdomain.Platform{
		"p1": {ID: "p1", SiteID: "site-1", Name: "lab-k0s", Type: platformdomain.PlatformTypeKubernetes,
			GPUStackOwner: platformdomain.GPUStackOwnerProvisioning},
	}}
	servers := &deployFakeServerRepo{servers: map[string]*serverdomain.Server{}}
	for _, server := range gpuServers() {
		servers.servers[server.ID] = server
	}
	roles := []platformdomain.RoleAssignment{
		{ServerID: "c1", Role: platformdomain.NodeRoleControlPlane, RunWorkloads: true},
		{ServerID: "c2", Role: platformdomain.NodeRoleControlPlane},
		{ServerID: "c3", Role: platformdomain.NodeRoleControlPlane},
		{ServerID: "w1", Role: platformdomain.NodeRoleWorker},
	}
	lifecycle := &deployFakeLifecycleReader{snapshots: map[string]platformdomain.LifecycleSnapshot{
		"p1": {
			Origin: platformdomain.PlatformOriginDeployed, State: state,
			Deployment: &platformdomain.LifecycleOperation{
				ID: "deploy-1", TargetServerIDs: []string{"c1", "c2", "c3", "w1"},
				Intent: &platformdomain.LifecycleDeployment{RoleAssignments: roles, K0sVersion: "v1.36.3+k0s.2"},
			},
		},
	}}
	launcher := &recordingGPUOperatorLauncher{}
	service := NewGPUOperatorService(&storetest.Transactor{}, platforms, &fakeGPUOperatorRecorder{platforms: platforms}, servers, lifecycle,
		launcher, deploymentKeyStub(true), testAccelerator{})
	return service, launcher, platforms
}

func TestConfigureGPUOperatorRecordsAndLaunchesTheChange(t *testing.T) {
	service, launcher, platforms := gpuOperatorHarness(t, platformdomain.PlatformLifecycleActive)

	result, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{
		PlatformID: "p1",
		Settings:   platformdomain.GPUOperatorSettings{Enabled: true, AllocationMode: platformdomain.GPUAllocationDRA},
	})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	launch := launcher.launched
	if launch == nil || result.WorkflowID != launch.WorkflowID {
		t.Fatalf("Configure result = %+v, launch = %+v; want the launched Workflow id", result, launch)
	}
	if !reflect.DeepEqual(launch.TargetServerIDs, []string{"c1", "c2", "c3", "w1"}) {
		t.Errorf("targets = %v, want the deployment targets", launch.TargetServerIDs)
	}
	images, _ := launch.TrustedVars[varGPUOperatorImages].(map[string]any)
	if launch.TrustedVars[varGPUOperatorAllocationMode] != "dra" || images["draDriver"] != "docker.io/rocm/k8s-gpu-dra-driver:v1.0.1" {
		t.Errorf("vars = %v, want dra with the pinned DRA driver", launch.TrustedVars)
	}
	if _, listed := launch.TrustedVars["swallow_amd_gpu_operator_node_ids"]; listed {
		t.Errorf("vars = %v, want no node list: the operator's NFD decides the nodes", launch.TrustedVars)
	}
	platform := platforms.platforms["p1"]
	if platform.GPUOperator.LastWorkflowID != launch.WorkflowID || platform.GPUOperator.State != platformdomain.GPUOperatorInstalling ||
		platform.GPUStackOwner != platformdomain.GPUStackOwnerGPUOperator {
		t.Errorf("platform = %+v (%+v), want an installing record fenced on the launch", platform, platform.GPUOperator)
	}
}

// A GPU Operator change tells the run whether the Platform's nodes run from RAM, which the GPU
// Operator's Auto Node Remediation must not reboot; one RAM-deployed target is enough.
func TestConfigureGPUOperatorTellsTheRunWhetherItsNodesRunFromRAM(t *testing.T) {
	for _, ram := range []bool{false, true} {
		service, launcher, _ := gpuOperatorHarness(t, platformdomain.PlatformLifecycleActive)
		service.servers.(*deployFakeServerRepo).servers["w1"].Provisioning.Ephemeral = ram

		if _, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{
			PlatformID: "p1", Settings: platformdomain.GPUOperatorSettings{Enabled: true},
		}); err != nil {
			t.Fatalf("Configure: %v", err)
		}
		if launcher.launched.EphemeralRoot != ram {
			t.Errorf("EphemeralRoot = %v with w1 on RAM %v, want %v", launcher.launched.EphemeralRoot, ram, ram)
		}
	}
}

func TestConfigureGPUOperatorUninstallKeepsTheSettings(t *testing.T) {
	service, launcher, platforms := gpuOperatorHarness(t, platformdomain.PlatformLifecycleActive)
	previous := platformdomain.GPUOperatorSettings{
		Enabled: true, Version: "v1.5.1", AllocationMode: platformdomain.GPUAllocationDevicePlugin,
		ResourceNaming: platformdomain.GPUResourceNamingSingle, NodeLabeller: true,
	}
	platforms.platforms["p1"].GPUOperator = &platformdomain.GPUOperator{Settings: previous, State: platformdomain.GPUOperatorReady}
	platforms.platforms["p1"].GPUStackOwner = platformdomain.GPUStackOwnerGPUOperator

	if _, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{PlatformID: "p1"}); err != nil {
		t.Fatalf("Configure(uninstall): %v", err)
	}
	record := platforms.platforms["p1"].GPUOperator
	want := previous
	want.Enabled = false
	if record.State != platformdomain.GPUOperatorUninstalling || !reflect.DeepEqual(record.Settings, want) {
		t.Errorf("record = %+v, want uninstalling with the previous settings disabled", record)
	}
	if launcher.launched.TrustedVars[varGPUOperatorState] != "absent" || !launcher.launched.Uninstall {
		t.Errorf("launch = %+v, want an uninstall", launcher.launched)
	}
}

// A new request keeps the last run's Auto Node Remediation outcome: it describes the cluster until
// the request's own run reports.
func TestConfigureGPUOperatorKeepsTheRemediationOutcome(t *testing.T) {
	service, _, platforms := gpuOperatorHarness(t, platformdomain.PlatformLifecycleActive)
	outcome := &platformdomain.AutoNodeRemediationOutcome{VirtualFunctionServerIDs: []string{"w1"}, ReportedAt: time.Now().UTC()}
	platforms.platforms["p1"].GPUOperator = &platformdomain.GPUOperator{
		Settings: platformdomain.GPUOperatorSettings{Enabled: true}, State: platformdomain.GPUOperatorReady, RemediationOutcome: outcome,
	}
	platforms.platforms["p1"].GPUStackOwner = platformdomain.GPUStackOwnerGPUOperator

	if _, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{
		PlatformID: "p1", Settings: platformdomain.GPUOperatorSettings{Enabled: true, MetricsExporter: true},
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if record := platforms.platforms["p1"].GPUOperator; record.RemediationOutcome != outcome {
		t.Errorf("outcome = %+v, want the previous run's %+v", record.RemediationOutcome, outcome)
	}
}

// The outcome a run reports is recorded, its Servers sorted, under the record's fence, so a
// superseded Workflow's late result changes nothing.
func TestRecordRemediationOutcomeIsFencedOnTheRecord(t *testing.T) {
	service, launcher, platforms, servers := newClaimingDeployHarness(gpuServers()...)
	input := validDeployInput()
	input.GPUStackOwner = ""
	input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true}
	result, err := service.Deploy(context.Background(), input)
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	platformService := mustPlatformService(testPlatformServiceDeps(platforms, servers))
	reported := platformdomain.AutoNodeRemediationOutcome{VirtualFunctionServerIDs: []string{"w1", "c1"}}
	if err := platformService.RecordRemediationOutcome(context.Background(), result.PlatformID, "superseded", reported); err != nil {
		t.Fatalf("RecordRemediationOutcome(superseded): %v", err)
	}
	if outcome := platforms.platforms[result.PlatformID].GPUOperator.RemediationOutcome; outcome != nil {
		t.Errorf("a superseded Workflow recorded %+v, want nothing", outcome)
	}
	if err := platformService.RecordRemediationOutcome(context.Background(), result.PlatformID, launcher.launched.OperationID, reported); err != nil {
		t.Fatalf("RecordRemediationOutcome: %v", err)
	}
	outcome := platforms.platforms[result.PlatformID].GPUOperator.RemediationOutcome
	if outcome == nil || outcome.Active || !reflect.DeepEqual(outcome.VirtualFunctionServerIDs, []string{"c1", "w1"}) || outcome.ReportedAt.IsZero() {
		t.Fatalf("recorded %+v, want remediation off for c1 and w1 with the report time", outcome)
	}
	if reported.VirtualFunctionServerIDs[0] != "w1" {
		t.Errorf("recording sorted the caller's slice: %v", reported.VirtualFunctionServerIDs)
	}
}

func TestConfigureGPUOperatorRefusesWhatTheStateDoesNotAllow(t *testing.T) {
	t.Run("platform not active", func(t *testing.T) {
		service, launcher, _ := gpuOperatorHarness(t, platformdomain.PlatformLifecycleDeploying)
		_, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{
			PlatformID: "p1", Settings: platformdomain.GPUOperatorSettings{Enabled: true},
		})
		if !errors.Is(err, platformdomain.ErrGPUOperatorConflict) || launcher.launched != nil {
			t.Errorf("Configure error = %v, launched = %v; want ErrGPUOperatorConflict and no launch", err, launcher.launched)
		}
	})
	t.Run("uninstall without a managed operator", func(t *testing.T) {
		service, _, _ := gpuOperatorHarness(t, platformdomain.PlatformLifecycleActive)
		_, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{PlatformID: "p1"})
		if !errors.Is(err, platformdomain.ErrGPUOperatorConflict) {
			t.Errorf("Configure(uninstall) error = %v, want ErrGPUOperatorConflict", err)
		}
	})
}

func TestConfigureGPUOperatorRestoresTheRecordWhenTheLaunchIsRefused(t *testing.T) {
	service, launcher, platforms := gpuOperatorHarness(t, platformdomain.PlatformLifecycleActive)
	launcher.err = workflowdomain.ErrTargetsBusy

	_, err := service.Configure(context.Background(), ConfigureGPUOperatorInput{
		PlatformID: "p1", Settings: platformdomain.GPUOperatorSettings{Enabled: true},
	})
	if !errors.Is(err, workflowdomain.ErrTargetsBusy) {
		t.Fatalf("Configure error = %v, want ErrTargetsBusy", err)
	}
	platform := platforms.platforms["p1"]
	if platform.GPUOperator != nil || platform.GPUStackOwner != platformdomain.GPUStackOwnerProvisioning {
		t.Errorf("platform = %+v, want the record removed and provisioning restored", platform)
	}
}

func TestPlatformPolicyCannotLeaveAManagedGPUOperator(t *testing.T) {
	platforms := &deployFakePlatformRepo{platforms: map[string]*platformdomain.Platform{
		"p1": {ID: "p1", Type: platformdomain.PlatformTypeKubernetes, GPUStackOwner: platformdomain.GPUStackOwnerGPUOperator,
			GPUOperator: &platformdomain.GPUOperator{State: platformdomain.GPUOperatorReady}},
	}}
	service := mustPlatformService(testPlatformServiceDeps(platforms, &deployFakeServerRepo{servers: map[string]*serverdomain.Server{}}))
	owner := string(platformdomain.GPUStackOwnerProvisioning)

	_, err := service.Update(context.Background(), "p1", UpdatePlatformInput{GPUStackOwner: &owner})
	if !errors.Is(err, platformdomain.ErrGPUOperatorConflict) {
		t.Errorf("Update(gpuStackOwner=provisioning) error = %v, want ErrGPUOperatorConflict", err)
	}
}

// A Kubernetes Platform's own dashboards are on unless the deploy turns them off: helm installs
// them from the initial controller, users reach them on the workload nodes, and they add the GPU
// dashboards only when the GPU Operator runs its metrics exporter.
func TestDeployKubernetesMonitoringDashboards(t *testing.T) {
	off := false
	for _, tc := range []struct {
		name   string
		modify func(*DeployPlatformInput)
		want   *platformdomain.MonitoringDashboardsLaunch
	}{
		{name: "CPU only", modify: func(*DeployPlatformInput) {},
			want: &platformdomain.MonitoringDashboardsLaunch{ServerID: "c1", EndpointServerIDs: []string{"w1"}}},
		{name: "GPU Operator without its exporter", modify: func(input *DeployPlatformInput) {
			input.GPUStackOwner = ""
			input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true}
		}, want: &platformdomain.MonitoringDashboardsLaunch{ServerID: "c1", EndpointServerIDs: []string{"w1"}}},
		{name: "GPU Operator with its exporter", modify: func(input *DeployPlatformInput) {
			input.GPUStackOwner = ""
			input.GPUOperator = &platformdomain.GPUOperatorSettings{Enabled: true, MetricsExporter: true}
		}, want: &platformdomain.MonitoringDashboardsLaunch{ServerID: "c1", EndpointServerIDs: []string{"w1"}, GPUMetrics: true}},
		{name: "turned off", modify: func(input *DeployPlatformInput) { input.MonitoringDashboards = &off }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, launcher, _ := newDeployHarness(gpuServers()...)
			input := validDeployInput()
			tc.modify(&input)
			if _, err := service.Deploy(context.Background(), input); err != nil {
				t.Fatalf("Deploy() error = %v", err)
			}
			if got := launcher.launched.MonitoringDashboards; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("monitoring dashboards = %+v, want %+v", got, tc.want)
			}
		})
	}
}

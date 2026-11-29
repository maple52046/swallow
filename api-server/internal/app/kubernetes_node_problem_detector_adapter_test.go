package app

import (
	"context"
	"slices"
	"testing"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	workflowapp "github.com/maple52046/swallow/internal/core/workflow/application"
	"github.com/maple52046/swallow/modules/platform/kubernetes"
)

// kubernetesSpec is the spec of kubernetesLaunch's Platform: controller c1, workers w1 and w2, and
// the given settings.
func kubernetesSpec(settings map[string]any) *platformdomain.PlatformSpec {
	return &platformdomain.PlatformSpec{
		Desired: platformdomain.PlatformPresent,
		Members: []platformdomain.PlatformMember{
			{ServerID: "c1", Roles: []string{kubernetes.RoleControlPlane}},
			{ServerID: "w1", Roles: []string{kubernetes.RoleWorker}},
			{ServerID: "w2", Roles: []string{kubernetes.RoleWorker}},
		},
		Settings: settings,
	}
}

// A spec that turns the detector on gets its Job between the GPU Operator and the Platform Grafana:
// the module's playbook over every target, helm on the initial controller, installing.
func TestKubernetesDeploymentComposesTheNodeProblemDetectorBeforeTheGrafana(t *testing.T) {
	launcher := kubernetesGrafanaLauncher(t)
	launch := kubernetesLaunch(&platformdomain.MonitoringDashboardsLaunch{ServerID: "c1", EndpointServerIDs: []string{"w1", "w2"}},
		map[string]any{"swallow_amd_gpu_operator_state": "present"})
	launch.Spec = kubernetesSpec(map[string]any{kubernetes.SettingNodeProblemDetector: map[string]any{"enabled": true}})
	steps := preparedKubernetes(t, launcher, launch).workflow.Steps

	detector := findTask(t, steps, nodeProblemDetectorInstallID)
	if detector.Job != jobConfigureNodeProblemDetector || !slices.Equal(detector.DependsOn, []string{gpuOperatorStepID}) ||
		!slices.Equal(detector.Targets, serverRefs("c1", "w1", "w2")) || detector.Parameters["playbook"] != nodeProblemDetectorPlaybook {
		t.Errorf("detector Task = Job %s DependsOn %v Targets %v playbook %v", detector.Job, detector.DependsOn, detector.Targets, detector.Parameters["playbook"])
	}
	vars := extraVars(t, detector)
	if vars[varK0sNodeProblemDetectorControllerID] != "c1" || vars[varK0sNodeProblemDetectorEnabled] != true {
		t.Errorf("detector vars = controller %v, enabled %v; want c1, true",
			vars[varK0sNodeProblemDetectorControllerID], vars[varK0sNodeProblemDetectorEnabled])
	}
	if grafana := findTask(t, steps, kubernetesGrafanaStepID); !slices.Equal(grafana.DependsOn, []string{nodeProblemDetectorInstallID}) {
		t.Errorf("Grafana Task DependsOn %v, want the detector", grafana.DependsOn)
	}
	if _, ok := workflowJobLabels(testModules(t).software)[jobConfigureNodeProblemDetector]; !ok {
		t.Errorf("Job %s has no label", jobConfigureNodeProblemDetector)
	}
}

// The GPU Operator Task says whether the spec it realizes turns the detector on, in a deployment and
// in a later GPU Operator change, so the AMD playbook runs its checks only beside the detector.
func TestGPUOperatorTaskCarriesTheNodeProblemDetectorSetting(t *testing.T) {
	detectorOn := kubernetesSpec(map[string]any{kubernetes.SettingNodeProblemDetector: map[string]any{"enabled": true}})
	gpuVars := map[string]any{"swallow_amd_gpu_operator_state": "present"}

	for name, tc := range map[string]struct {
		spec *platformdomain.PlatformSpec
		want bool
	}{
		"detector on":  {spec: detectorOn, want: true},
		"detector off": {spec: kubernetesSpec(map[string]any{}), want: false},
		"no spec":      {want: false},
	} {
		launch := kubernetesLaunch(nil, gpuVars)
		launch.Spec = tc.spec
		steps := preparedKubernetes(t, kubernetesGrafanaLauncher(t), launch).workflow.Steps
		if got := extraVars(t, findTask(t, steps, gpuOperatorStepID))[gpuOperatorNodeProblemDetectorVar]; got != tc.want {
			t.Errorf("deployment, %s: %s = %v, want %v", name, gpuOperatorNodeProblemDetectorVar, got, tc.want)
		}
	}

	launcher := gpuOperatorLauncher{operations: kubernetesGrafanaLauncher(t).operations, orchestrations: &workflowapp.WorkflowService{}}
	platform := &platformdomain.Platform{ID: "plat-1", Name: "lab", Type: platformdomain.PlatformTypeKubernetes, Spec: detectorOn}
	prepared, err := launcher.PrepareGPUOperator(context.Background(), platformdomain.GPUOperatorLaunch{
		WorkflowID: "wf-1", Platform: platform, TargetServerIDs: []string{"c1", "w1", "w2"}, TrustedVars: gpuVars, RequestedBy: "admin",
	})
	if err != nil {
		t.Fatalf("PrepareGPUOperator() error = %v", err)
	}
	steps := prepared.(*preparedPlatformDeployment).workflow.Steps
	if got := extraVars(t, findTask(t, steps, gpuOperatorStepID))[gpuOperatorNodeProblemDetectorVar]; got != true {
		t.Errorf("GPU Operator change: %s = %v, want true", gpuOperatorNodeProblemDetectorVar, got)
	}
}

// The GPU Operator Task says whether Auto Node Remediation takes effect and whether the spec
// requires it, as the Kubernetes module reads them from the spec, and whether the targets run from
// RAM, in a deployment and in a later GPU Operator change, so the AMD playbook turns remediation on
// only where the spec lets it and skips the reboot of a RAM node.
func TestGPUOperatorTaskCarriesAutoNodeRemediationAndTheRAMRoot(t *testing.T) {
	eligible := map[string]any{
		"gpuOperator":                         map[string]any{"enabled": true, "metricsExporter": true},
		kubernetes.SettingNodeProblemDetector: true,
	}
	turnedOff := map[string]any{
		"gpuOperator":                         map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": false},
		kubernetes.SettingNodeProblemDetector: true,
	}
	required := map[string]any{
		"gpuOperator":                         map[string]any{"enabled": true, "metricsExporter": true, "autoNodeRemediation": true},
		kubernetes.SettingNodeProblemDetector: true,
	}
	gpuVars := map[string]any{"swallow_amd_gpu_operator_state": "present"}

	for name, tc := range map[string]struct {
		spec                       *platformdomain.PlatformSpec
		ephemeral                  bool
		wantRemediate, wantRequire bool
	}{
		"omitted and eligible, on RAM": {spec: kubernetesSpec(eligible), ephemeral: true, wantRemediate: true},
		"set to true":                  {spec: kubernetesSpec(required), wantRemediate: true, wantRequire: true},
		"turned off":                   {spec: kubernetesSpec(turnedOff)},
		"no detector":                  {spec: kubernetesSpec(map[string]any{"gpuOperator": map[string]any{"enabled": true, "metricsExporter": true}})},
		"no spec":                      {},
	} {
		launch := kubernetesLaunch(nil, gpuVars)
		launch.Spec, launch.EphemeralRoot = tc.spec, tc.ephemeral
		vars := extraVars(t, findTask(t, preparedKubernetes(t, kubernetesGrafanaLauncher(t), launch).workflow.Steps, gpuOperatorStepID))
		if vars[gpuOperatorAutoNodeRemediationVar] != tc.wantRemediate || vars[gpuOperatorAutoNodeRemediationRequiredVar] != tc.wantRequire ||
			vars[gpuOperatorEphemeralRootVar] != tc.ephemeral {
			t.Errorf("deployment, %s: %s = %v, %s = %v, %s = %v; want %v, %v, %v", name,
				gpuOperatorAutoNodeRemediationVar, vars[gpuOperatorAutoNodeRemediationVar],
				gpuOperatorAutoNodeRemediationRequiredVar, vars[gpuOperatorAutoNodeRemediationRequiredVar],
				gpuOperatorEphemeralRootVar, vars[gpuOperatorEphemeralRootVar], tc.wantRemediate, tc.wantRequire, tc.ephemeral)
		}
	}

	launcher := gpuOperatorLauncher{operations: kubernetesGrafanaLauncher(t).operations, orchestrations: &workflowapp.WorkflowService{}}
	platform := &platformdomain.Platform{ID: "plat-1", Name: "lab", Type: platformdomain.PlatformTypeKubernetes, Spec: kubernetesSpec(eligible)}
	prepared, err := launcher.PrepareGPUOperator(context.Background(), platformdomain.GPUOperatorLaunch{
		WorkflowID: "wf-1", Platform: platform, TargetServerIDs: []string{"c1", "w1", "w2"}, TrustedVars: gpuVars,
		EphemeralRoot: true, RequestedBy: "admin",
	})
	if err != nil {
		t.Fatalf("PrepareGPUOperator() error = %v", err)
	}
	vars := extraVars(t, findTask(t, prepared.(*preparedPlatformDeployment).workflow.Steps, gpuOperatorStepID))
	if vars[gpuOperatorAutoNodeRemediationVar] != true || vars[gpuOperatorEphemeralRootVar] != true {
		t.Errorf("GPU Operator change: %s = %v, %s = %v; want true, true", gpuOperatorAutoNodeRemediationVar,
			vars[gpuOperatorAutoNodeRemediationVar], gpuOperatorEphemeralRootVar, vars[gpuOperatorEphemeralRootVar])
	}
}

// A spec that turns the detector off over an applied spec that had it removes it, right after the
// health gate when there is no GPU Operator; a Platform that never had it, or a deployment not
// written from a spec, gets no detector Job.
func TestKubernetesDeploymentRemovesTheNodeProblemDetectorOnlyWhenItWasApplied(t *testing.T) {
	launcher := kubernetesGrafanaLauncher(t)
	launch := kubernetesLaunch(nil, nil)
	launch.Spec = kubernetesSpec(map[string]any{})
	launch.Platform.Status.Applied = kubernetesSpec(map[string]any{kubernetes.SettingNodeProblemDetector: true})
	steps := preparedKubernetes(t, launcher, launch).workflow.Steps

	removal := findTask(t, steps, nodeProblemDetectorRemoveID)
	if !slices.Equal(removal.DependsOn, []string{"validate-platform"}) || extraVars(t, removal)[varK0sNodeProblemDetectorEnabled] != false {
		t.Errorf("removal Task = DependsOn %v, enabled %v", removal.DependsOn, extraVars(t, removal)[varK0sNodeProblemDetectorEnabled])
	}
	if slices.Contains(taskIDs(steps), nodeProblemDetectorInstallID) {
		t.Errorf("Tasks %v install the detector the spec turned off", taskIDs(steps))
	}

	for name, launch := range map[string]platformdomain.DeploymentLaunch{
		"never had it": func() platformdomain.DeploymentLaunch {
			launch := kubernetesLaunch(nil, nil)
			launch.Spec = kubernetesSpec(map[string]any{kubernetes.SettingNodeProblemDetector: false})
			launch.Platform.Status.Applied = kubernetesSpec(map[string]any{})
			return launch
		}(),
		"no spec": kubernetesLaunch(nil, nil),
	} {
		ids := taskIDs(preparedKubernetes(t, launcher, launch).workflow.Steps)
		if slices.Contains(ids, nodeProblemDetectorInstallID) || slices.Contains(ids, nodeProblemDetectorRemoveID) {
			t.Errorf("%s: Tasks %v, want no detector Task", name, ids)
		}
	}
}

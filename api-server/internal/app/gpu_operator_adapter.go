package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	workflowapp "github.com/maple52046/swallow/internal/core/workflow/application"
	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
	"github.com/maple52046/swallow/modules/platform/kubernetes"
)

// GPU Operator composition (decision 062). The same ansible Task installs, changes, or removes the
// swallow-managed AMD GPU Operator, either as the last Job of a deploy-kubernetes Workflow or as
// the configure-gpu-operator Workflow that changes it later. The playbook name is hardcoded (like
// Slurm and software), so no site playbookMappings entry is needed.
const (
	jobConfigureGPUOperator = "configure-gpu-operator"
	gpuOperatorStepID       = "install-gpu-operator"
	gpuOperatorPlaybook     = "configure-amd-gpu-operator"
	// gpuOperatorMetricsPortVar is the host port the operator's Device Metrics Exporter listens on:
	// the platform domain's exporter port, which the Site metrics store scrapes it at.
	gpuOperatorMetricsPortVar = "swallow_amd_gpu_operator_metrics_exporter_port"
	// gpuOperatorNodeProblemDetectorVar is true when the spec turns the Kubernetes module's Node
	// Problem Detector on; with the exporter on, the playbook then runs the detector's release with
	// AMD's GPU checks on the managed nodes (platform-deployment.md §2.3.4).
	gpuOperatorNodeProblemDetectorVar = "swallow_amd_gpu_operator_node_problem_detector"
	// gpuOperatorAutoNodeRemediationVar is true when the spec lets the operator remediate the nodes
	// the detector reports (gpuOperator.autoNodeRemediation as it takes effect),
	// gpuOperatorAutoNodeRemediationRequiredVar when the spec sets it to true, so a node remediation
	// cannot act on refuses the change instead of leaving it off, and gpuOperatorEphemeralRootVar
	// when the targets run from RAM, so remediation skips its reboot step (platform-deployment.md
	// §2.3.5).
	gpuOperatorAutoNodeRemediationVar         = "swallow_amd_gpu_operator_auto_node_remediation"
	gpuOperatorAutoNodeRemediationRequiredVar = "swallow_amd_gpu_operator_auto_node_remediation_required"
	gpuOperatorEphemeralRootVar               = "swallow_amd_gpu_operator_ephemeral_root"
	// gpuOperatorCustomMonitorsVar are the detector's custom monitors that run on the managed nodes
	// (target all and gpu), as nodeProblemDetectorMonitorVars renders them, and
	// gpuOperatorRemediationMappingsVar the base64 of the spec's remediation mappings as JSON ("" for
	// none), which only the playbook's template decodes (platform-deployment.md §2.3.5).
	gpuOperatorCustomMonitorsVar      = "swallow_amd_gpu_operator_npd_custom_monitors"
	gpuOperatorRemediationMappingsVar = "swallow_amd_gpu_operator_remediation_mappings"
)

// gpuOperatorTask builds the ansible Task that applies GPU Operator settings. Its gpu-operator-state
// completion carries the mode, the trusted swallow_amd_gpu_operator_state ("present" or "absent"),
// which selects the states the Task's outcome maps to, and the record the state is fenced on: a
// parameter rather than the running Workflow's id, because a rerun (decision 061) copies the Task
// under a new Workflow id and must still report the outcome of that intent. Its gpu-operator-result
// completion records the run's Auto Node Remediation outcome under the same fence.
func gpuOperatorTask(
	prepared *workflowapp.PreparedAnsibleStep,
	platformID, recordID string,
	dependsOn []string,
	name string,
) workflowdomain.Task {
	mode, _ := prepared.ExtraVars["swallow_amd_gpu_operator_state"].(string)
	return workflowdomain.Task{
		ID: gpuOperatorStepID, Kind: "ansible-playbook", Name: name,
		Job:      jobConfigureGPUOperator,
		Executor: workflowdomain.RunnerKindHostAutomation, DependsOn: dependsOn,
		Targets:    prepared.Targets,
		Parameters: map[string]any{"playbook": prepared.Playbook, "extraVars": prepared.ExtraVars},
		Completion: []workflowdomain.Completion{
			{Type: completionGPUOperatorState, Params: map[string]any{
				completionParamPlatform: platformID, completionParamRecord: recordID, completionParamMode: mode,
			}},
			featureState(completionGPUOperatorResult, platformID, recordID),
		},
	}
}

// recordRemediationOutcome records the autoNodeRemediation a succeeded GPU Operator run returned
// ({"active": bool, "virtualFunctionServerIds": [...]}). A result without it, or in a shape swallow
// does not know, is logged rather than failing the Task: the operator is already applied, and the
// record keeps its previous outcome.
func (o platformDeploymentObserver) recordRemediationOutcome(ctx context.Context, platformID, workflowID, recordID string, data map[string]any) error {
	if platformID == "" {
		return nil
	}
	if recordID == "" {
		recordID = workflowID
	}
	outcome, ok := remediationOutcomeOf(data)
	if !ok {
		slog.Warn("GPU Operator run returned no Auto Node Remediation outcome it could record",
			"operationId", workflowID, "platformId", platformID)
		return nil
	}
	return o.platforms.RecordRemediationOutcome(ctx, platformID, recordID, outcome)
}

// remediationOutcomeOf reads autoNodeRemediation of a configure-amd-gpu-operator result.
func remediationOutcomeOf(data map[string]any) (platformdomain.AutoNodeRemediationOutcome, bool) {
	raw, _ := data["autoNodeRemediation"].(map[string]any)
	active, ok := raw["active"].(bool)
	servers, listed := raw["virtualFunctionServerIds"].([]any)
	if !ok || !listed {
		return platformdomain.AutoNodeRemediationOutcome{}, false
	}
	outcome := platformdomain.AutoNodeRemediationOutcome{Active: active, VirtualFunctionServerIDs: make([]string, 0, len(servers))}
	for _, server := range servers {
		id, _ := server.(string)
		if id == "" {
			return platformdomain.AutoNodeRemediationOutcome{}, false
		}
		outcome.VirtualFunctionServerIDs = append(outcome.VirtualFunctionServerIDs, id)
	}
	return outcome, true
}

// prepareGPUOperatorStep resolves the playbook, targets, and extra vars of the GPU Operator Task
// with the operation layer's catalog, credential, policy, and lock checks. provisionFirst lets a
// deploy's preceding provision-os Tasks satisfy the deployed-state requirement. The exporter port is
// added here, beside the use case's settings, so the playbook and the exporter inventory read one
// constant; so are whether spec, the Platform spec the Task realizes (nil for none), turns the Node
// Problem Detector and Auto Node Remediation on, its custom monitors and remediation mappings, which
// the Kubernetes module reads, and whether the targets run from RAM (ephemeralRoot).
func prepareGPUOperatorStep(
	ctx context.Context,
	operations *workflowapp.ExecutionService,
	operationID, platformID, intent string,
	targets []string,
	trustedVars map[string]any,
	spec *platformdomain.PlatformSpec,
	ephemeralRoot bool,
	requestedBy string,
	provisionFirst bool,
) (*workflowapp.PreparedAnsibleStep, error) {
	trustedVars = maps.Clone(trustedVars)
	if trustedVars == nil {
		trustedVars = map[string]any{}
	}
	trustedVars[gpuOperatorMetricsPortVar] = platformdomain.DeviceMetricsExporterPort
	detector, remediation := kubernetes.NodeProblemDetector{}, kubernetes.AutoNodeRemediation{}
	var mappings []map[string]any
	if spec != nil {
		var err error
		if detector, err = kubernetes.NodeProblemDetectorOf(*spec); err != nil {
			return nil, err
		}
		if remediation, err = kubernetes.AutoNodeRemediationOf(*spec); err != nil {
			return nil, err
		}
		if mappings, err = kubernetes.RemediationMappingsOf(*spec); err != nil {
			return nil, err
		}
	}
	trustedVars[gpuOperatorNodeProblemDetectorVar] = detector.Enabled
	trustedVars[gpuOperatorAutoNodeRemediationVar] = remediation.Enabled
	trustedVars[gpuOperatorAutoNodeRemediationRequiredVar] = remediation.Required
	trustedVars[gpuOperatorEphemeralRootVar] = ephemeralRoot
	trustedVars[gpuOperatorCustomMonitorsVar] = nodeProblemDetectorMonitorVars(detector.CustomMonitors,
		kubernetes.CustomMonitorTargetAll, kubernetes.CustomMonitorTargetGPU)
	trustedVars[gpuOperatorRemediationMappingsVar] = ""
	if len(mappings) > 0 {
		encoded, err := json.Marshal(mappings)
		if err != nil {
			return nil, err
		}
		trustedVars[gpuOperatorRemediationMappingsVar] = base64.StdEncoding.EncodeToString(encoded)
	}
	return operations.PrepareAnsibleStep(ctx, workflowapp.CreateExecutionInput{
		Kind: string(workflowdomain.WorkflowKindConfigureGPUOperator), PlaybookName: gpuOperatorPlaybook,
		Intent: intent, TargetServerIDs: targets, PlatformID: platformID,
		TrustedVars: trustedVars, RequestedBy: requestedBy,
	}, operationID, provisionFirst)
}

// gpuOperatorLauncher implements platformdomain.GPUOperatorLauncher: prepare-hosts (SSH
// readiness) followed by the configure-gpu-operator Job, over the Platform's deployment targets.
// It requires durable orchestration; there is no legacy single-step path.
type gpuOperatorLauncher struct {
	operations     *workflowapp.ExecutionService
	orchestrations *workflowapp.WorkflowService
}

// PrepareGPUOperator plans the Workflow under the preassigned id without writing it. Lock and
// automation errors from the operation layer are returned unchanged so the API maps them to
// 409 / 503.
func (l gpuOperatorLauncher) PrepareGPUOperator(ctx context.Context, launch platformdomain.GPUOperatorLaunch) (platformdomain.PreparedWorkflow, error) {
	if l.orchestrations == nil {
		return nil, fmt.Errorf("durable GPU Operator changes are unavailable")
	}
	summary := "Configure AMD GPU Operator on " + launch.Platform.Name
	stepName := "Configure AMD GPU Operator"
	if launch.Uninstall {
		summary = "Uninstall AMD GPU Operator from " + launch.Platform.Name
		stepName = "Uninstall AMD GPU Operator"
	}
	prepared, err := prepareGPUOperatorStep(ctx, l.operations, launch.WorkflowID, launch.Platform.ID, summary,
		launch.TargetServerIDs, launch.TrustedVars, launch.Platform.Spec, launch.EphemeralRoot, launch.RequestedBy, false)
	if err != nil {
		return nil, err
	}
	steps := []workflowdomain.Task{
		{
			ID: softwareWaitStepID, Kind: "wait-for-ssh", Name: "Verify SSH readiness",
			Job:      jobPrepareHosts,
			Executor: workflowdomain.RunnerKindInternal, Targets: prepared.Targets,
		},
		gpuOperatorTask(prepared, launch.Platform.ID, launch.WorkflowID, []string{softwareWaitStepID}, stepName),
	}
	return &preparedPlatformDeployment{workflow: workflowapp.CreateWorkflowInput{
		ID: launch.WorkflowID, Kind: workflowdomain.WorkflowKindConfigureGPUOperator,
		IntentSummary:  summary,
		IntentSnapshot: map[string]any{"platformName": launch.Platform.Name, "extraVars": prepared.ExtraVars},
		Definition:     "platform-gpu-operator", DefinitionVersion: 1,
		SiteID: prepared.SiteID, PlatformID: launch.Platform.ID,
		TargetServerIDs: launch.TargetServerIDs,
		TargetResources: []workflowdomain.ResourceReference{{Kind: "platform", ID: launch.Platform.ID}},
		Steps:           steps, Jobs: declareJobs(steps, workflowdomain.RetryJob),
		RequestedBy: launch.RequestedBy, RequestCorrelation: launch.RequestCorrelation,
	}}, nil
}

// PersistGPUOperator writes a plan from PrepareGPUOperator; the caller runs it inside the
// transaction that also writes the GPU Operator record. A busy target is detected here and
// returned unchanged.
func (l gpuOperatorLauncher) PersistGPUOperator(ctx context.Context, prepared platformdomain.PreparedWorkflow) (string, error) {
	plan, ok := prepared.(*preparedPlatformDeployment)
	if !ok || plan == nil {
		return "", fmt.Errorf("persist GPU Operator change: plan %T was not prepared by this launcher", prepared)
	}
	created, err := l.orchestrations.Create(ctx, plan.workflow)
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

// gpuOperatorStateForTask returns the state a Task status implies, or false for a status that
// does not move it (pending leaves the state recorded at acceptance).
func gpuOperatorStateForTask(status workflowdomain.TaskStatus, uninstall bool) (platformdomain.GPUOperatorState, bool) {
	switch status {
	case workflowdomain.TaskRunning, workflowdomain.TaskWaitingExternal:
		if uninstall {
			return platformdomain.GPUOperatorUninstalling, true
		}
		return platformdomain.GPUOperatorInstalling, true
	case workflowdomain.TaskSucceeded:
		if uninstall {
			return platformdomain.GPUOperatorAbsent, true
		}
		return platformdomain.GPUOperatorReady, true
	case workflowdomain.TaskFailed, workflowdomain.TaskRequiresAttention, workflowdomain.TaskCanceled,
		// A skipped Task applied nothing, so the requested settings are not in effect.
		workflowdomain.TaskSkipped:
		return platformdomain.GPUOperatorFailed, true
	default:
		return "", false
	}
}

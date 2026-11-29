package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	workflowapp "github.com/maple52046/swallow/internal/core/workflow/application"
	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
	"github.com/maple52046/swallow/modules/platform/kubernetes"
)

// Kubernetes Node Problem Detector (platform-deployment.md §2.3.4). A Kubernetes deployment whose
// spec turns the Kubernetes module's nodeProblemDetector setting on, or turns it off over an applied
// spec that had it, gets one more Job: the configure-node-problem-detector playbook installs, or
// removes, the pinned Node Problem Detector chart in the cluster from the initial controller, after
// the cluster is validated and after the GPU Operator when one is composed, and before the Platform
// Grafana. The release lives in the cluster, so a cluster uninstall removes it.
const (
	jobConfigureNodeProblemDetector = "configure-node-problem-detector"
	nodeProblemDetectorInstallID    = "install-node-problem-detector"
	nodeProblemDetectorRemoveID     = "remove-node-problem-detector"
	nodeProblemDetectorPlaybook     = "configure-node-problem-detector"
)

// Trusted variables of the configure-node-problem-detector playbook.
const (
	varK0sNodeProblemDetectorControllerID = "swallow_k0s_node_problem_detector_controller_id"
	// varK0sNodeProblemDetectorEnabled is true to install or keep the detector and false to remove it.
	varK0sNodeProblemDetectorEnabled = "swallow_k0s_node_problem_detector_enabled"
	// varK0sNodeProblemDetectorCustomMonitors are the spec's custom monitors that run on every node,
	// as nodeProblemDetectorMonitorVars renders them.
	varK0sNodeProblemDetectorCustomMonitors = "swallow_k0s_node_problem_detector_custom_monitors"
)

// nodeProblemDetectorMonitorVars renders the custom monitors of the given targets for the shared
// node_problem_detector role: name, kind, target, and condition types as they are, and the
// configuration ("definition") and each script's content base64-encoded. Only the role's values
// template decodes them, so the user's text never passes through Ansible's templating.
func nodeProblemDetectorMonitorVars(monitors []kubernetes.CustomMonitor, targets ...string) []map[string]any {
	rendered := []map[string]any{}
	for _, monitor := range monitors {
		if !slices.Contains(targets, monitor.Target) {
			continue
		}
		scripts := []map[string]any{}
		for _, script := range monitor.Scripts {
			scripts = append(scripts, map[string]any{"name": script.Name, "content": base64.StdEncoding.EncodeToString([]byte(script.Content))})
		}
		conditions := slices.Clone(monitor.Conditions)
		if conditions == nil {
			conditions = []string{}
		}
		rendered = append(rendered, map[string]any{
			"name": monitor.Name, "kind": monitor.Kind, "target": monitor.Target, "conditions": conditions,
			"definition": base64.StdEncoding.EncodeToString(monitor.ConfigJSON()), "scripts": scripts,
		})
	}
	return rendered
}

// planKubernetesNodeProblemDetector builds the Node Problem Detector Task of a Kubernetes
// deployment, depending on after, or nil when the deployment has none: it is not written from a
// spec, or the spec and the applied one both leave the detector off. The Task targets every
// deployment target, so each node's containerd resolves the detector's image through the run's
// artifact sources, and helm runs on the initial controller, the spec's first control-plane member.
func (l platformDeploymentLauncher) planKubernetesNodeProblemDetector(
	ctx context.Context,
	launch platformdomain.DeploymentLaunch,
	operationID string,
	provisionFirst bool,
	after []string,
) (*workflowdomain.Task, error) {
	if launch.Spec == nil {
		return nil, nil
	}
	compose, enabled, err := kubernetes.NodeProblemDetectorDeployment(launch.Platform.Status.Applied, *launch.Spec)
	if err != nil || !compose {
		return nil, err
	}
	detector, err := kubernetes.NodeProblemDetectorOf(*launch.Spec)
	if err != nil {
		return nil, err
	}
	controllers := kubernetes.Platform{}.AccessServers(*launch.Spec)
	if len(controllers) == 0 {
		return nil, fmt.Errorf("%w: the Node Problem Detector is installed from a control-plane member, and the spec names none",
			platformdomain.ErrInvalidDeployment)
	}
	id, name, intent := nodeProblemDetectorInstallID, "Install the Node Problem Detector", "Install the Node Problem Detector on "
	if !enabled {
		id, name, intent = nodeProblemDetectorRemoveID, "Remove the Node Problem Detector", "Remove the Node Problem Detector from "
	}
	prepared, err := l.operations.PrepareAnsibleStep(ctx, workflowapp.CreateExecutionInput{
		Kind: deployKubernetesKind, PlaybookName: nodeProblemDetectorPlaybook,
		Intent:          intent + launch.Platform.Name,
		TargetServerIDs: launch.TargetServerIDs, PlatformID: launch.Platform.ID,
		TrustedVars: map[string]any{
			varK0sNodeProblemDetectorControllerID:   controllers[0],
			varK0sNodeProblemDetectorEnabled:        enabled,
			varK0sNodeProblemDetectorCustomMonitors: nodeProblemDetectorMonitorVars(detector.CustomMonitors, kubernetes.CustomMonitorTargetAll),
		},
		RequestedBy: launch.RequestedBy,
	}, operationID, provisionFirst)
	if err != nil {
		return nil, err
	}
	return &workflowdomain.Task{
		ID: id, Kind: "ansible-playbook", Name: name,
		Job:      jobConfigureNodeProblemDetector,
		Executor: workflowdomain.RunnerKindHostAutomation, DependsOn: slices.Clone(after),
		Targets:    prepared.Targets,
		Parameters: map[string]any{"playbook": prepared.Playbook, "extraVars": prepared.ExtraVars},
	}, nil
}

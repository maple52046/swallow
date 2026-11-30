package kubernetes

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/maple52046/swallow/internal/core/convergence"
	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// The Kubernetes member roles. A control-plane member that also runs workloads carries
// RoleWorkloads too; a worker always runs workloads.
const (
	RoleControlPlane = "control-plane"
	RoleWorker       = "worker"
	RoleWorkloads    = "workloads"
)

// settingKeys are the Kubernetes fields of the deploy request that a spec keeps as settings.
var settingKeys = []string{
	"gpuStackOwner", "gpuOperator", "gpuDriver", "k0sVersion", "podCidr", "serviceCidr", "apiVip", "apiVipPrefix", "timeSyncCheck",
	platformdomain.SettingMonitoringDashboards, SettingNodeProblemDetector,
}

// immutableSettings change the cluster's network identity, so they are fixed at creation
// (desired-state-model §5.2); the defaults stand in for an omitted value.
var immutableSettings = map[string]any{
	"podCidr": "10.244.0.0/16", "serviceCidr": "10.96.0.0/12", "apiVip": "", "apiVipPrefix": nil,
}

// Platform is the Kubernetes module's platform hook.
type Platform struct{}

var _ platformdomain.PlatformModule = Platform{}

// PlatformType is kubernetes.
func (Platform) PlatformType() platformdomain.PlatformType {
	return platformdomain.PlatformTypeKubernetes
}

// DeployRequest renders the members as roleAssignments next to the settings.
func (Platform) DeployRequest(spec platformdomain.PlatformSpec) map[string]any {
	body := maps.Clone(spec.Settings)
	if body == nil {
		body = map[string]any{}
	}
	assignments := make([]any, 0, len(spec.Members))
	for _, member := range spec.Members {
		role, workloads := RoleWorker, false
		for _, r := range member.Roles {
			switch r {
			case RoleControlPlane:
				role = RoleControlPlane
			case RoleWorkloads:
				workloads = true
			}
		}
		assignments = append(assignments, map[string]any{"serverId": member.ServerID, "role": role, "runWorkloads": workloads})
	}
	body["roleAssignments"] = assignments
	return body
}

// SpecFromDeployRequest keeps the Kubernetes fields as settings and the roleAssignments as members.
func (Platform) SpecFromDeployRequest(body map[string]any) (platformdomain.PlatformSpec, error) {
	spec := platformdomain.PlatformSpec{Desired: platformdomain.PlatformPresent, Settings: map[string]any{}}
	for _, key := range settingKeys {
		if value, ok := body[key]; ok && value != nil {
			spec.Settings[key] = value
		}
	}
	raw, _ := body["roleAssignments"].([]any)
	for _, item := range raw {
		assignment, ok := item.(map[string]any)
		serverID, _ := assignment["serverId"].(string)
		if !ok || serverID == "" {
			return platformdomain.PlatformSpec{}, fmt.Errorf("%w: each roleAssignment needs a serverId", platformdomain.ErrInvalidSpec)
		}
		role, _ := assignment["role"].(string)
		roles := []string{RoleWorker}
		if role == RoleControlPlane {
			roles = []string{RoleControlPlane}
			if workloads, _ := assignment["runWorkloads"].(bool); workloads {
				roles = append(roles, RoleWorkloads)
			}
		} else if role != RoleWorker {
			return platformdomain.PlatformSpec{}, fmt.Errorf("%w: role %q is not control-plane or worker", platformdomain.ErrInvalidSpec, role)
		}
		spec.Members = append(spec.Members, platformdomain.PlatformMember{ServerID: serverID, Roles: roles})
	}
	return spec, nil
}

// Changes classifies a Kubernetes change: creating and uninstalling are destructive; adding a
// member, enabling the GPU Operator, the monitoring dashboards, or the Node Problem Detector, and
// changing the detector's custom monitors converge directly; removing a member, changing a Node
// Role, changing the k0s version, the GPU stack owner, or the driver options, disabling or changing
// the GPU Operator, disabling the Node Problem Detector, Auto Node Remediation taking or losing
// effect, and changing the remediation mappings while it stays on are destructive. swallow cannot
// yet remove members, change roles, upgrade, or disable the monitoring dashboards. A malformed
// nodeProblemDetector, gpuOperator.autoNodeRemediation, or gpuOperator.remediationMappings setting
// is ErrInvalidSpec.
func (Platform) Changes(applied *platformdomain.PlatformSpec, desired platformdomain.PlatformSpec) (platformdomain.PlatformChanges, error) {
	return classify(applied, desired, false)
}

// ChangesObserved implements platformdomain.ObservingPlatformModule: Changes, except that Auto Node
// Remediation the last GPU Operator run left off, because targets reach their GPUs through an SR-IOV
// virtual function, counts as off when the desired spec requires it (true over an omitted setting).
// That write then plans enable-auto-node-remediation, whose run refuses with
// auto_node_remediation_unsupported, instead of being applied without a run.
func (Platform) ChangesObserved(
	applied *platformdomain.PlatformSpec,
	desired platformdomain.PlatformSpec,
	observed platformdomain.PlatformObservation,
) (platformdomain.PlatformChanges, error) {
	leftOff := observed.GPUOperator != nil && observed.GPUOperator.RemediationOutcome.LeftOffForVirtualFunctions()
	return classify(applied, desired, leftOff)
}

// classify is Changes; remediationLeftOff reports that the last GPU Operator run left Auto Node
// Remediation off for SR-IOV virtual functions.
func classify(applied *platformdomain.PlatformSpec, desired platformdomain.PlatformSpec, remediationLeftOff bool) (platformdomain.PlatformChanges, error) {
	platform := convergence.ResourceRef{Kind: "platform"}
	if desired.Desired == platformdomain.PlatformAbsent {
		return platformdomain.PlatformChanges{Actions: []convergence.PlannedAction{{
			Target: platform, Action: "uninstall", From: "installed", To: "uninstalled", Destructive: true,
			Reason: "the Platform is marked absent",
		}}, Realization: platformdomain.RealizeUninstall}, nil
	}
	detectorWanted, err := NodeProblemDetectorOf(desired)
	if err != nil {
		return platformdomain.PlatformChanges{}, err
	}
	remediationWanted, err := AutoNodeRemediationOf(desired)
	if err != nil {
		return platformdomain.PlatformChanges{}, err
	}
	mappingsWanted, err := RemediationMappingsOf(desired)
	if err != nil {
		return platformdomain.PlatformChanges{}, err
	}
	if applied == nil {
		actions := []convergence.PlannedAction{{Target: platform, Action: "install", To: "installed", Destructive: true, Reason: "the Platform is created on its members"}}
		for _, member := range desired.Members {
			actions = append(actions, convergence.PlannedAction{
				Target: serverRef(member.ServerID), Action: "join", To: roleList(member.Roles), Destructive: true,
				Reason: "the Server becomes a member of the new Platform",
			})
		}
		return platformdomain.PlatformChanges{Actions: actions, Realization: platformdomain.RealizeDeploy}, nil
	}
	for key, fallback := range immutableSettings {
		if settingOr(*applied, key, fallback) != settingOr(desired, key, fallback) {
			return platformdomain.PlatformChanges{}, fmt.Errorf("%w: %s", platformdomain.ErrImmutableSpecField, key)
		}
	}
	var changes platformdomain.PlatformChanges
	add := func(action convergence.PlannedAction, supported bool) {
		changes.Actions = append(changes.Actions, action)
		if !supported {
			changes.Unsupported = append(changes.Unsupported, action.Action)
		}
	}
	added, removed, changed := platformdomain.MemberChanges(*applied, desired)
	for _, member := range added {
		add(convergence.PlannedAction{Target: serverRef(member.ServerID), Action: "add-member", To: roleList(member.Roles), Reason: "the Server joins the Platform"}, true)
	}
	for _, member := range removed {
		add(convergence.PlannedAction{Target: serverRef(member.ServerID), Action: "remove-member", From: roleList(member.Roles), Destructive: true, Reason: "the Server leaves the Platform"}, false)
	}
	for _, member := range changed {
		before, _ := applied.Member(member.ServerID)
		add(convergence.PlannedAction{Target: serverRef(member.ServerID), Action: "change-node-role", From: roleList(before.Roles), To: roleList(member.Roles), Destructive: true, Reason: "the Server's Node Role changes"}, false)
	}
	if platformdomain.SettingChanged(*applied, desired, "k0sVersion") {
		add(convergence.PlannedAction{Target: platform, Action: "upgrade", From: platformdomain.SettingString(*applied, "k0sVersion"), To: platformdomain.SettingString(desired, "k0sVersion"), Destructive: true, Reason: "k0s, kubelet, and containerd restart"}, false)
	}
	before, after := platformdomain.SettingEnabled(*applied, "gpuOperator"), platformdomain.SettingEnabled(desired, "gpuOperator")
	switch {
	case !before && after:
		add(convergence.PlannedAction{Target: platform, Action: "enable-gpu-operator", To: "enabled", Reason: "the GPU Operator is added"}, true)
	case before && !after:
		add(convergence.PlannedAction{Target: platform, Action: "disable-gpu-operator", From: "enabled", To: "disabled", Destructive: true, Reason: "GPU workloads lose the device plugin"}, true)
	case before && after && gpuOperatorChanged(*applied, desired):
		add(convergence.PlannedAction{Target: platform, Action: "change-gpu-operator", Destructive: true, Reason: "pods that use GPUs may restart"}, true)
	}
	remediationHad, err := AutoNodeRemediationOf(*applied)
	if err != nil {
		return platformdomain.PlatformChanges{}, err
	}
	if remediationLeftOff && !remediationHad.Required && remediationWanted.Required {
		remediationHad.Enabled = false
	}
	// Remediation drains and may reboot nodes outside swallow's Workflows, so turning it on is as
	// destructive as turning it off; it follows from the detector and the exporter when omitted.
	switch {
	case !remediationHad.Enabled && remediationWanted.Enabled:
		add(convergence.PlannedAction{Target: platform, Action: "enable-auto-node-remediation", To: "enabled", Destructive: true,
			Reason: "the GPU Operator taints, drains, may reboot, and tests a node with a reported GPU problem, outside swallow's Workflows"}, true)
	case remediationHad.Enabled && !remediationWanted.Enabled:
		add(convergence.PlannedAction{Target: platform, Action: "disable-auto-node-remediation", From: "enabled", To: "disabled", Destructive: true,
			Reason: "nodes with a reported GPU problem are no longer remediated"}, true)
	case remediationHad.Enabled && remediationWanted.Enabled:
		mappingsHad, err := RemediationMappingsOf(*applied)
		if err != nil {
			return platformdomain.PlatformChanges{}, err
		}
		if !reflect.DeepEqual(mappingsHad, mappingsWanted) {
			add(convergence.PlannedAction{Target: platform, Action: "change-remediation-mappings", Destructive: true,
				Reason: "the GPU Operator drains, reboots, or tests the nodes it remediates differently, outside swallow's Workflows"}, true)
		}
	}
	for _, key := range []string{"gpuStackOwner", "gpuDriver"} {
		if platformdomain.SettingChanged(*applied, desired, key) && !(key == "gpuStackOwner" && before != after) {
			add(convergence.PlannedAction{Target: platform, Action: "change-" + key, Destructive: true, Reason: "the GPU stack on the members changes"}, false)
		}
	}
	// The dashboards only display the Site's metrics, so adding or removing them touches no workload.
	dashboardsWere, dashboardsAre := platformdomain.MonitoringDashboardsWanted(*applied), platformdomain.MonitoringDashboardsWanted(desired)
	switch {
	case !dashboardsWere && dashboardsAre:
		add(convergence.PlannedAction{Target: platform, Action: "enable-monitoring-dashboards", To: "enabled", Reason: "the Platform's Grafana is added"}, true)
	case dashboardsWere && !dashboardsAre:
		add(convergence.PlannedAction{Target: platform, Action: "disable-monitoring-dashboards", From: "enabled", To: "disabled", Reason: "the Platform's Grafana is removed"}, false)
	}
	detectorHad, err := NodeProblemDetectorOf(*applied)
	if err != nil {
		return platformdomain.PlatformChanges{}, err
	}
	detectorChanges := detectorHad.Enabled != detectorWanted.Enabled
	switch {
	case !detectorHad.Enabled && detectorWanted.Enabled:
		add(convergence.PlannedAction{Target: platform, Action: "enable-node-problem-detector", To: "enabled", Reason: "the nodes start reporting their problems as node conditions"}, true)
	case detectorHad.Enabled && !detectorWanted.Enabled:
		add(convergence.PlannedAction{Target: platform, Action: "disable-node-problem-detector", From: "enabled", To: "disabled", Destructive: true,
			Reason: "the nodes' problem conditions are removed, so whatever acts on them no longer sees node problems"}, true)
	}
	// The custom monitors run only with the detector; turning it on or off carries them along.
	monitorsChange := detectorHad.Enabled && detectorWanted.Enabled && !reflect.DeepEqual(detectorHad.CustomMonitors, detectorWanted.CustomMonitors)
	if monitorsChange {
		add(convergence.PlannedAction{Target: platform, Action: "change-node-problem-detector-rules",
			Reason: "the detector restarts on the nodes with the changed custom monitors"}, true)
	}
	if (detectorChanges || monitorsChange) && before && !after {
		// The deploy that carries the detector change does not uninstall the GPU Operator.
		changes.Blockers = append(changes.Blockers, "turn the GPU Operator off and change the Node Problem Detector in separate changes")
	}
	switch {
	case len(added) > 0 || !dashboardsWere && dashboardsAre || detectorChanges || monitorsChange:
		// The convergent deploy reruns over every member, and composes the Grafana last.
		changes.Realization = platformdomain.RealizeDeploy
	case before || after:
		if platformdomain.SettingChanged(*applied, desired, "gpuOperator") {
			changes.Realization = platformdomain.RealizeGPUOperator
		}
	}
	return changes, nil
}

// ReportsMembership: a member that runs workloads is a Kubernetes node; a controller-only member is
// not.
func (Platform) ReportsMembership(member platformdomain.PlatformMember) bool {
	return slices.Contains(member.Roles, RoleWorker) || slices.Contains(member.Roles, RoleWorkloads)
}

// AccessServers implements platformdomain.PlatformModule: the control-plane members, where k0s's
// kubectl reaches the cluster with its admin configuration, in spec order (the first is the
// initial controller).
func (Platform) AccessServers(spec platformdomain.PlatformSpec) []string {
	var servers []string
	for _, member := range spec.Members {
		if slices.Contains(member.Roles, RoleControlPlane) {
			servers = append(servers, member.ServerID)
		}
	}
	return servers
}

func serverRef(id string) convergence.ResourceRef {
	return convergence.ResourceRef{Kind: "server", ID: id}
}

func roleList(roles []string) string {
	return strings.Join(roles, ", ")
}

func settingOr(spec platformdomain.PlatformSpec, key string, fallback any) any {
	if value, ok := spec.Settings[key]; ok && value != nil && value != "" {
		return value
	}
	return fallback
}

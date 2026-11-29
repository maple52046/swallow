import { platformConvergesWithoutInput } from '@/domain/platform/spec'
import type { Platform, PlatformSpec } from '@/domain/platform/types'

/**
 * What the Node Problem Detector does, shared by the deploy wizard's feature card and the
 * Configuration section so both describe the setting the same way (platforms.md "Node Problem
 * Detector"). The condition names are the detector's own, which a user sees on the nodes.
 */
export const NODE_PROBLEM_DETECTOR_DESCRIPTION =
  'Runs on every node and reports kernel and filesystem problems, such as a kernel deadlock or a read-only filesystem, as node conditions that anything acting on node conditions can see. It needs no GPU.'

/** How the setting changes after deployment (platforms.md "Change A Platform"). */
export const NODE_PROBLEM_DETECTOR_LIFECYCLE =
  'It can be turned on later. Turning it off after deployment goes through a Change Plan, because whatever acts on node conditions then no longer sees node problems.'

/**
 * Whether a Kubernetes spec asks for the Node Problem Detector (`settings.nodeProblemDetector`,
 * platforms.md "Node Problem Detector"). The API accepts `{ enabled }` or a bare boolean; anything
 * else, or no setting, is off, as an omitted setting is in a deploy request.
 */
export function nodeProblemDetectorWanted(spec: PlatformSpec | null): boolean {
  const setting = spec?.settings.nodeProblemDetector
  if (typeof setting === 'boolean') return setting
  if (setting === null || typeof setting !== 'object' || Array.isArray(setting)) return false
  return 'enabled' in setting && setting.enabled === true
}

/**
 * Whether the GPU Operator's Auto Node Remediation runs exactly while the detector does
 * (platforms.md "Auto Node Remediation"): the spec runs the operator with its Device Metrics
 * Exporter and does not turn remediation off. Turning the detector on then also lets the operator
 * drain and reboot nodes, and turning it off stops that, so both directions go through a Change Plan.
 */
export function autoNodeRemediationFollowsDetector(spec: PlatformSpec | null): boolean {
  const operator = spec?.settings.gpuOperator
  if (operator === null || typeof operator !== 'object' || Array.isArray(operator)) return false
  const settings = operator as Record<string, unknown>
  return settings.enabled === true && settings.metricsExporter === true && settings.autoNodeRemediation !== false
}

/**
 * What the Node Problem Detector switch on a Kubernetes Platform's Configuration route shows:
 * `wanted` is the desired spec's setting, which the switch shows; `status` and `summary` describe
 * what the cluster runs, which is the applied spec's setting.
 */
export interface NodeProblemDetectorSwitch {
  wanted: boolean
  /** The badge: `value` picks its colour only, `label` carries the meaning. */
  status: { value: string; label: string }
  summary: string
  /** A Workflow is carrying a change out, so the page keeps polling and the switch waits. */
  inProgress: boolean
  /** Why the switch cannot be turned now, as the user reads it; null when it can. */
  blockedReason: string | null
}

/**
 * Projects a Kubernetes Platform into its Node Problem Detector switch. The detector is installed
 * and removed by the Platform's deploy Workflow, so what runs is the applied spec's setting; a
 * desired spec the controller is carrying out is shown as a change in progress, and one it is not
 * (a Change Plan that waits, or a failed Workflow) says so instead of presenting the old state as
 * the new one. Whether a change is allowed mirrors the backend's preconditions only to explain a
 * disabled switch; the API decides.
 */
export function nodeProblemDetectorSwitch(platform: Platform): NodeProblemDetectorSwitch {
  const wanted = nodeProblemDetectorWanted(platform.spec)
  const running = nodeProblemDetectorWanted(platform.status.applied)
  const inProgress = platformConvergesWithoutInput(platform)
  let status: NodeProblemDetectorSwitch['status']
  let summary: string
  if (inProgress && wanted && platform.status.applied === null) {
    status = { value: 'running', label: 'Installing' }
    summary = 'The deployment installs it on every node once the cluster is up.'
  } else if (inProgress && wanted !== running) {
    status = { value: 'running', label: wanted ? 'Turning on' : 'Turning off' }
    summary = wanted
      ? 'The Platform is being deployed again to install it on every node.'
      : 'The Platform is being deployed again to remove it and the node conditions it set.'
  } else if (wanted !== running) {
    status = { value: 'warning', label: 'Not applied' }
    summary = `The spec turns it ${wanted ? 'on' : 'off'}, but the cluster still runs ${running ? 'it' : 'without it'}. The Platform's spec state says why.`
  } else if (running) {
    status = { value: 'active', label: 'On' }
    summary = 'Installed on every node of the cluster.'
  } else {
    status = { value: 'offline', label: 'Off' }
    summary = 'Not installed.'
  }
  const blockedReason = platform.origin !== 'deployed'
    ? 'Only a Platform Swallow deployed can run a Swallow-managed Node Problem Detector.'
    : platform.lifecycleState !== 'active'
      ? 'The Node Problem Detector can be changed once the Platform is active.'
      : inProgress
        ? 'Wait for the running change to finish.'
        : null
  return { wanted, status, summary, inProgress, blockedReason }
}

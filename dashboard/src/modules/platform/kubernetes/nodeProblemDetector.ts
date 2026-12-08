import { platformConvergesWithoutInput } from '@/domain/platform/spec'
import type { Platform, PlatformSpec } from '@/domain/platform/types'

/**
 * What the Node Problem Detector does, shared by the deploy wizard's feature card and the
 * Configuration section so both describe the setting the same way (platforms.md "Node Problem
 * Detector"). These problems appear as conditions on each node.
 */
export const NODE_PROBLEM_DETECTOR_DESCRIPTION =
  'Reports kernel and filesystem problems on every node, with or without GPUs.'

/** How the setting changes after deployment (platforms.md "Change A Platform"). */
export const NODE_PROBLEM_DETECTOR_LIFECYCLE =
  'You can turn it on later; turning it off requires a Change Plan.'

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
    summary = 'Installs on every node once the cluster is up.'
  } else if (inProgress && wanted !== running) {
    status = { value: 'running', label: wanted ? 'Turning on' : 'Turning off' }
    summary = wanted
      ? 'Installing on every node.'
      : 'Removing the detector and its node conditions.'
  } else if (wanted !== running) {
    status = { value: 'warning', label: 'Not applied' }
    summary = `Configured ${wanted ? 'on' : 'off'}; still ${running ? 'on' : 'off'}. See Platform details for why.`
  } else if (running) {
    status = { value: 'active', label: 'On' }
    summary = 'Installed on every node.'
  } else {
    status = { value: 'offline', label: 'Off' }
    summary = 'Not installed.'
  }
  const blockedReason = platform.origin !== 'deployed'
    ? 'Only Platforms deployed by Swallow support this setting.'
    : platform.lifecycleState !== 'active'
      ? 'The Platform must be active.'
      : inProgress
        ? 'Wait for the running change to finish.'
        : null
  return { wanted, status, summary, inProgress, blockedReason }
}

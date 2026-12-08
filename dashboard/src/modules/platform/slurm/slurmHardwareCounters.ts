import { platformConvergesWithoutInput, settingObject } from '@/domain/platform/spec'
import type { HardwareCounterReason, Platform, PlatformSpec } from '@/domain/platform/types'
import type { PlatformMonitoringServerStates } from '@/modules/types'

/**
 * The hardware counters Omnistat samples once a Platform's GPU hardware counters are on (the omnistat
 * role's `omnistat_counters`; glossary Omnistat Hardware Counters). Turning the counters on enables
 * Omnistat's counter collection; this is what that collection samples. The API does not report the
 * list, so the screens name it from here, kept in step with the role.
 */
export const COLLECTED_HARDWARE_COUNTERS = 'VALUBusy, how busy each GPU\u2019s vector ALUs are'

/**
 * What each reason a compute node reports (glossary Omnistat Hardware Counters) means for the user,
 * phrased as the node's situation rather than as a failure: the node's other metrics are collected.
 */
const REASON_TEXT: Record<HardwareCounterReason, string> = {
  no_gpu: 'No AMD compute GPU on this node.',
  rocm_unsupported: 'This ROCm version does not support counter collection.',
  glibc_too_old: 'This node’s glibc is too old for counters.',
  artifact_unavailable: 'The Site could not download the counter software.',
  probe_failed: 'The counter test failed on these GPUs.',
  exporter_failed: 'Monitoring could not start with counters, so counters were turned off.',
}

/**
 * Projects a Slurm Platform's Omnistat hardware counters (platforms.md "Omnistat") into the Monitoring
 * route's per-Server breakdown under Omnistat, or nothing when the Platform has no swallow-managed
 * Omnistat whose spec keeps it on. It is shown whether or not the counters are asked for, because the
 * module's switch for them sits in it (the caller adds the Control). The summary is the switch
 * projection's: what the last install did with the counters, a change still running, or a spec it
 * has not carried out yet. The nodes are the record of the install that last ran, empty while one
 * runs or when the counters are off. A reason the contract adds later is shown as its raw value
 * rather than hidden.
 */
export function hardwareCounterStates(platform: Platform): PlatformMonitoringServerStates | undefined {
  const counters = hardwareCountersSwitch(platform)
  if (!counters || !platform.omnistat) return undefined
  return {
    title: 'GPU hardware counters',
    summary: counters.summary,
    servers: platform.omnistat.hardwareCounters.nodes.map((node) => ({
      serverId: node.serverId,
      state: node.state,
      statusLabel: node.state === 'collecting' ? 'Collecting' : 'Unavailable',
      ...(node.reason ? { reason: REASON_TEXT[node.reason] ?? node.reason } : {}),
    })),
  }
}

/**
 * Whether a Slurm spec asks Omnistat for the hardware counters (`settings.omnistat.hardwareCounters`,
 * platforms.md "Omnistat"). An absent setting is off, as in a deploy request.
 */
export function hardwareCountersWanted(spec: PlatformSpec | null): boolean {
  return settingObject(spec?.settings, 'omnistat')?.hardwareCounters === true
}

/**
 * What the hardware counters switch under Omnistat on the Monitoring route shows for a deployed Slurm
 * Platform (platforms.md "Omnistat"): `wanted` is the spec's setting, which the switch shows; `status`
 * and `summary` describe the Omnistat record, which follows the install that last ran.
 */
export interface HardwareCountersSwitch {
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
 * Projects a Slurm Platform into its hardware counters switch, or nothing when the Platform has no
 * swallow-managed Omnistat whose spec keeps it on: then there are no counters to switch (the Device
 * Metrics Exporter has none). Turning them on or off is a non-destructive spec write that a
 * `configure-omnistat` Workflow carries out while the Platform stays active; the record restarts as
 * `installing` with no nodes, so an install that runs is shown as a change in progress, and a spec
 * the record does not follow yet (a write the controller has not started, or refused) says so instead
 * of presenting the old outcome as the new one. Whether a change is allowed mirrors the backend's
 * preconditions only to explain a disabled switch; the API decides.
 */
export function hardwareCountersSwitch(platform: Platform): HardwareCountersSwitch | undefined {
  const omnistat = platform.omnistat
  if (!omnistat || omnistat.state === 'absent' || settingObject(platform.spec?.settings, 'omnistat')?.enabled !== true) {
    return undefined
  }
  const wanted = hardwareCountersWanted(platform.spec)
  const counters = omnistat.hardwareCounters
  const inProgress = omnistat.state === 'installing' || platformConvergesWithoutInput(platform)
  let status: HardwareCountersSwitch['status']
  let summary: string
  if (inProgress && platform.lifecycleState !== 'active') {
    status = { value: 'running', label: 'Installing' }
    summary = 'Results appear per node after installation.'
  } else if (inProgress) {
    status = { value: 'running', label: wanted ? 'Turning on' : 'Turning off' }
    summary = wanted
      ? 'Each compute node reports its result when the update finishes.'
      : 'Other metrics stay on.'
  } else if (omnistat.state === 'failed') {
    status = { value: 'failed', label: 'Failed' }
    summary = 'Previous settings may still apply. Open the Workflow to see what failed.'
  } else if (counters.requested !== wanted) {
    status = { value: 'warning', label: 'Not applied' }
    summary = `Configured ${wanted ? 'on' : 'off'}; still ${counters.requested ? 'on' : 'off'}. See Platform details for why.`
  } else if (wanted) {
    const collecting = counters.nodes.filter((node) => node.state === 'collecting').length
    status = { value: 'active', label: 'On' }
    summary = counters.nodes.length > 0
      ? `Collecting on ${collecting} of ${counters.nodes.length} compute nodes. Other metrics stay on.`
      : 'No compute node reported them.'
  } else {
    status = { value: 'offline', label: 'Off' }
    summary = 'Other Omnistat metrics stay on.'
  }
  const blockedReason = platform.origin !== 'deployed'
    ? 'Only Platforms deployed by Swallow support this setting.'
    : platform.lifecycleState !== 'active'
      ? 'The Platform must be active.'
      : inProgress
        ? 'Wait for the running Omnistat change to finish.'
        : null
  return { wanted, status, summary, inProgress, blockedReason }
}

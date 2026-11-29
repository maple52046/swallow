import type { NodeProblemDetectorCustomMonitor, PlatformChangeResult } from '@/domain/platform/types'

/** Kubernetes-only changes to a Platform's spec, isolated from the generic Platform repository. */
export interface KubernetesPlatformPort {
  /**
   * Turns the Node Problem Detector on or off on a Kubernetes Platform by writing `enabled` into
   * `settings.nodeProblemDetector` of its current spec at the generation it was read at, keeping the
   * setting's custom monitors and every other part of the spec as stored (platforms.md "Node Problem
   * Detector"). The write carries `approve=true`: the caller confirmed it in a dialog that named its
   * consequences, so turning it off (destructive) starts unless the Change Plan policy or a blocker
   * keeps it waiting, which the result reports. Rejects with the request failure (for example
   * `conflict` when the spec changed in between, or `validation_error`) and with an `Error` when the
   * Platform is not adopted yet.
   */
  setNodeProblemDetector(platformId: string, enabled: boolean): Promise<PlatformChangeResult>
  /**
   * Replaces the detector's custom monitors with `customMonitors` (platforms.md "Custom Monitors"),
   * keeping whether the detector is on and the rest of the spec as stored, written the same way as
   * setNodeProblemDetector. An empty list removes the field. While the detector is on, the change
   * redeploys it without a Change Plan; while it is off, only the spec changes.
   *
   * The list replaces the stored one as a whole, so it is written only over the spec generation the
   * caller built it from: when the stored spec is newer, it rejects with an `Error` and writes
   * nothing, instead of dropping a rule someone saved in between. Otherwise it rejects as
   * setNodeProblemDetector does, with the API's `validation_error` naming a monitor it refuses.
   */
  setNodeProblemDetectorRules(platformId: string, generation: number, customMonitors: NodeProblemDetectorCustomMonitor[]): Promise<PlatformChangeResult>
}

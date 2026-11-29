import type { PlatformChangeResult } from '@/domain/platform/types'

/** Kubernetes-only changes to a Platform's spec, isolated from the generic Platform repository. */
export interface KubernetesPlatformPort {
  /**
   * Turns the Node Problem Detector on or off on a Kubernetes Platform by writing
   * `settings.nodeProblemDetector: { enabled }` into its current spec at the generation it was read
   * at, leaving every other part of the spec as stored (platforms.md "Node Problem Detector"). The
   * write carries `approve=true`: the caller confirmed it in a dialog that named its consequences, so
   * turning it off (destructive) starts unless the Change Plan policy or a blocker keeps it waiting,
   * which the result reports. Rejects with the request failure (for example `conflict` when the spec
   * changed in between, or `validation_error`) and with an `Error` when the Platform is not adopted yet.
   */
  setNodeProblemDetector(platformId: string, enabled: boolean): Promise<PlatformChangeResult>
}

import type { GPUOperatorRelease, GPUOperatorRemediationMapping, GPUOperatorSettings, PlatformChangeResult } from '@/domain/platform/types'

/** AMD-owned GPU Operator catalog and Platform mutation surface. */
export interface AMDPlatformPort {
  listGPUOperatorReleases(): Promise<GPUOperatorRelease[]>
  /**
   * Writes `settings` as the spec's `gpuOperator`, keeping the stored remediation mappings when
   * `settings` carries none, so configuring or uninstalling the operator never drops them.
   */
  configureGPUOperator(platformId: string, settings: GPUOperatorSettings): Promise<PlatformChangeResult>
  /**
   * Replaces the GPU Operator's remediation mappings with `mappings` (platforms.md "Remediation
   * Mappings"), keeping the rest of `gpuOperator` and of the spec as stored; an empty list removes
   * the field. The write carries `approve=true`: the caller confirmed it in a dialog that named its
   * consequences, so while Auto Node Remediation runs, its Change Plan starts unless the Change Plan
   * policy or a blocker keeps it waiting, which the result reports; otherwise only the spec changes.
   *
   * The list replaces the stored one as a whole, so it is written only over the spec generation the
   * caller built it from: when the stored spec is newer, it rejects with an `Error` and writes
   * nothing. It also rejects with an `Error` when the spec runs no GPU Operator, and with the request
   * failure otherwise (for example the API's `validation_error` naming a mapping it refuses).
   */
  setRemediationMappings(platformId: string, generation: number, mappings: GPUOperatorRemediationMapping[]): Promise<PlatformChangeResult>
}

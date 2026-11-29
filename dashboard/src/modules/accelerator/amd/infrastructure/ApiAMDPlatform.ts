import type { operations } from '@/infrastructure/api/generated/openapi'
import type { JsonRequestBody, JsonResponse } from '@/infrastructure/api/contractTypes'
import { apiRequest } from '@/infrastructure/api/client'
import { APPROVE_PLATFORM_WRITE, toPlatformChangeResult, type PlatformSpecWrite } from '@/application/platform/platformChangeResult'
import type { GPUOperatorRemediationMapping, GPUOperatorSettings } from '@/domain/platform/types'
import type { AMDPlatformPort } from '../AMDPlatformPort'

type OperatorSetting = Record<string, unknown>

/** Contract-typed adapter for AMD GPU Operator catalog and spec convergence. */
export class ApiAMDPlatform implements AMDPlatformPort {
  async listGPUOperatorReleases() {
    const response = await apiRequest<JsonResponse<operations['listGPUOperatorReleases'], 200>>(
      '/api/v1/platforms/gpu-operator/releases',
    )
    return response.items ?? []
  }

  configureGPUOperator(platformId: string, settings: GPUOperatorSettings) {
    return this.writeOperator(platformId, null, (current) => {
      const mappings = current?.remediationMappings
      return settings.remediationMappings === undefined && Array.isArray(mappings) && mappings.length > 0
        ? { ...settings, remediationMappings: mappings }
        : { ...settings }
    })
  }

  setRemediationMappings(platformId: string, generation: number, mappings: GPUOperatorRemediationMapping[]) {
    return this.writeOperator(platformId, generation, (current) => {
      if (current?.enabled !== true) {
        throw new Error('This Platform’s spec runs no GPU Operator, so it has no remediation mappings to change.')
      }
      const next: OperatorSetting = { ...current }
      if (mappings.length > 0) next.remediationMappings = mappings
      else delete next.remediationMappings
      return next
    })
  }

  /**
   * Writes the spec with `settings.gpuOperator` replaced by what `change` makes of the stored one
   * (null when the spec has none). With a `generation`, a stored spec of another generation is
   * refused before anything is written.
   */
  private async writeOperator(platformId: string, generation: number | null, change: (current: OperatorSetting | null) => OperatorSetting) {
    const platform = await apiRequest<JsonResponse<operations['getPlatform'], 200>>(
      `/api/v1/platforms/${encodeURIComponent(platformId)}`,
    )
    if (!platform.spec) {
      throw new Error('This platform has no spec yet; Swallow adopts it shortly after the API starts.')
    }
    if (generation !== null && platform.generation !== generation) {
      throw new Error('The Platform’s spec changed since this page read it, so nothing was saved. Reload the page to see the current mappings, then make the change again.')
    }
    const { members, settings: current, machinePreparation } = platform.spec
    const stored = (current as Record<string, unknown>).gpuOperator
    const operator = stored !== null && typeof stored === 'object' && !Array.isArray(stored) ? stored as OperatorSetting : null
    const spec = {
      members,
      settings: { ...current, gpuOperator: change(operator) },
      ...(machinePreparation ? { machinePreparation } : {}),
    }
    // The read model keeps machine preparation compatibility fields wider than the generated write contract; the backend returned this exact spec, and the mutation changes only gpuOperator.
    const body = { generation: platform.generation, spec } as JsonRequestBody<operations['replacePlatformSpec']>
    const written = await apiRequest<JsonResponse<operations['replacePlatformSpec'], 200> | JsonResponse<operations['replacePlatformSpec'], 202>>(
      `/api/v1/platforms/${encodeURIComponent(platformId)}/spec?${APPROVE_PLATFORM_WRITE}`,
      { method: 'PUT', body: JSON.stringify(body) },
    )
    return toPlatformChangeResult(written as PlatformSpecWrite)
  }
}

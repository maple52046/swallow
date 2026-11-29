import type { operations } from '@/infrastructure/api/generated/openapi'
import type { JsonRequestBody, JsonResponse } from '@/infrastructure/api/contractTypes'
import { apiRequest } from '@/infrastructure/api/client'
import { APPROVE_PLATFORM_WRITE, toPlatformChangeResult, type PlatformSpecWrite } from '@/application/platform/platformChangeResult'
import type { KubernetesPlatformPort } from '../KubernetesPlatformPort'

/**
 * Contract-typed adapter for the Kubernetes module's spec writes. It reads the Platform right before
 * the write so only the changed setting goes over the stored spec, and sends the generation it read,
 * so a spec another user changed in between is a `conflict` instead of being overwritten.
 */
export class ApiKubernetesPlatform implements KubernetesPlatformPort {
  async setNodeProblemDetector(platformId: string, enabled: boolean) {
    const platform = await apiRequest<JsonResponse<operations['getPlatform'], 200>>(
      `/api/v1/platforms/${encodeURIComponent(platformId)}`,
    )
    if (!platform.spec) {
      throw new Error('This platform has no spec yet; Swallow adopts it shortly after the API starts.')
    }
    const { members, settings: current, machinePreparation } = platform.spec
    const spec = {
      members,
      settings: { ...current, nodeProblemDetector: { enabled } },
      ...(machinePreparation ? { machinePreparation } : {}),
    }
    // The read model keeps machine preparation compatibility fields wider than the generated write contract; the backend returned this exact spec, and the mutation changes only nodeProblemDetector.
    const body = { generation: platform.generation, spec } as JsonRequestBody<operations['replacePlatformSpec']>
    const written = await apiRequest<JsonResponse<operations['replacePlatformSpec'], 200> | JsonResponse<operations['replacePlatformSpec'], 202>>(
      `/api/v1/platforms/${encodeURIComponent(platformId)}/spec?${APPROVE_PLATFORM_WRITE}`,
      { method: 'PUT', body: JSON.stringify(body) },
    )
    return toPlatformChangeResult(written as PlatformSpecWrite)
  }
}

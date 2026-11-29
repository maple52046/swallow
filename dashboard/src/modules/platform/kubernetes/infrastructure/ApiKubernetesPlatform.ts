import type { operations } from '@/infrastructure/api/generated/openapi'
import type { JsonRequestBody, JsonResponse } from '@/infrastructure/api/contractTypes'
import { apiRequest } from '@/infrastructure/api/client'
import { APPROVE_PLATFORM_WRITE, toPlatformChangeResult, type PlatformSpecWrite } from '@/application/platform/platformChangeResult'
import type { NodeProblemDetectorCustomMonitor } from '@/domain/platform/types'
import type { KubernetesPlatformPort } from '../KubernetesPlatformPort'

type DetectorSetting = Record<string, unknown>

/**
 * Contract-typed adapter for the Kubernetes module's spec writes. It reads the Platform right before
 * the write so only the changed setting goes over the stored spec, and sends the generation it read,
 * so a spec another user changed in between is a `conflict` instead of being overwritten.
 */
export class ApiKubernetesPlatform implements KubernetesPlatformPort {
  setNodeProblemDetector(platformId: string, enabled: boolean) {
    return this.writeDetector(platformId, null, (current) => ({ ...current, enabled }))
  }

  setNodeProblemDetectorRules(platformId: string, generation: number, customMonitors: NodeProblemDetectorCustomMonitor[]) {
    return this.writeDetector(platformId, generation, (current) => {
      const next: DetectorSetting = { ...current, enabled: current.enabled === true }
      if (customMonitors.length > 0) next.customMonitors = customMonitors
      else delete next.customMonitors
      return next
    })
  }

  /**
   * Writes the spec with `settings.nodeProblemDetector` replaced by what `change` makes of the stored
   * one, read as an object: the older bare boolean becomes `{ enabled }`, and no setting `{}`. With a
   * `generation`, a stored spec of another generation is refused before anything is written.
   */
  private async writeDetector(platformId: string, generation: number | null, change: (current: DetectorSetting) => DetectorSetting) {
    const platform = await apiRequest<JsonResponse<operations['getPlatform'], 200>>(
      `/api/v1/platforms/${encodeURIComponent(platformId)}`,
    )
    if (!platform.spec) {
      throw new Error('This platform has no spec yet; Swallow adopts it shortly after the API starts.')
    }
    if (generation !== null && platform.generation !== generation) {
      throw new Error('The Platform’s spec changed since this page read it, so nothing was saved. Reload the page to see the current rules, then make the change again.')
    }
    const { members, settings: current, machinePreparation } = platform.spec
    const stored = (current as Record<string, unknown>).nodeProblemDetector
    const detector: DetectorSetting = typeof stored === 'boolean'
      ? { enabled: stored }
      : stored !== null && typeof stored === 'object' && !Array.isArray(stored) ? { ...stored as DetectorSetting } : {}
    const spec = {
      members,
      settings: { ...current, nodeProblemDetector: change(detector) },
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

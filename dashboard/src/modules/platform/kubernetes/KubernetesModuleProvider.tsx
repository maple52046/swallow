/* eslint-disable react-refresh/only-export-components */
import { createContext, useContext, type ReactNode } from 'react'
import type { KubernetesExplorerPort } from './KubernetesExplorerPort'
import type { KubernetesPlatformPort } from './KubernetesPlatformPort'

interface KubernetesModuleServices {
  explorer: KubernetesExplorerPort
  platform: KubernetesPlatformPort
}

const KubernetesModuleContext = createContext<KubernetesModuleServices | null>(null)

/**
 * Binds the Kubernetes module UI to its cluster explorer and its spec writes without exposing either
 * to the core ports.
 */
export function KubernetesModuleProvider({ explorer, platform, children }: KubernetesModuleServices & { children: ReactNode }) {
  return <KubernetesModuleContext.Provider value={{ explorer, platform }}>{children}</KubernetesModuleContext.Provider>
}

function useKubernetesModule(): KubernetesModuleServices {
  const services = useContext(KubernetesModuleContext)
  if (!services) throw new Error('The Kubernetes module must be used within KubernetesModuleProvider')
  return services
}

/** Returns the Kubernetes module's live explorer dependency installed by the composition root. */
export function useKubernetesExplorer(): KubernetesExplorerPort {
  return useKubernetesModule().explorer
}

/** Returns the Kubernetes module's spec-write dependency installed by the composition root. */
export function useKubernetesPlatform(): KubernetesPlatformPort {
  return useKubernetesModule().platform
}

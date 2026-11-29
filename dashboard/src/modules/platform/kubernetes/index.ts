import { AppWindow, Boxes, Folders, Server } from 'lucide-react'
import type { PlatformModuleUI } from '@/modules/types'
import { KubernetesApplicationsTab, KubernetesClusterTab, KubernetesNamespacesTab } from './KubernetesExplorer'
import { kubernetesPlatformFacts, kubernetesSpecTopology } from './kubernetesFacts'
import { KubernetesAccess } from './KubernetesAccess'
import { KubernetesNodeProblemDetectorSection } from './KubernetesNodeProblemDetectorSection'
import { useKubernetesDeployForm } from './useKubernetesDeployForm'

/**
 * The live cluster explorer applies only to a swallow-deployed Kubernetes Platform with a recorded
 * credential (decision 032); a legacy registered record or one still deploying shows only Overview
 * and Activity, so its tabs never make a call that can only fail.
 */
const explorerAvailable = (platform: { origin: string; integrationId: string | null }) =>
  platform.origin === 'deployed' && Boolean(platform.integrationId)

/**
 * The Kubernetes module's UI: deploy form, compact access summary, live cluster routes,
 * configuration facts and the Node Problem Detector section, and monitoring contributions.
 */
export const kubernetesModule: PlatformModuleUI = {
  kind: 'platform',
  id: 'kubernetes',
  label: 'Kubernetes',
  icon: Boxes,
  capabilities: ['Application workloads', 'Namespaces', 'Live cluster management'],
  badgePalette: 'blue',
  Access: KubernetesAccess,
  monitoringEntries: (platform) => platform.gpuOperator?.metricsExporter
    ? [{
        name: 'Kubernetes GPU metrics',
        state: platform.gpuOperator.state,
        detail: 'Device Metrics Exporter managed by AMD GPU Operator',
        workflowId: platform.gpuOperator.lastWorkflowId,
      }]
    : [],
  // Every explorer route, the reads included, is Pool operate (platforms-kubernetes.md). Cluster
  // also loads the member Servers, whose observed membership carries each node's conditions.
  tabs: [
    { value: 'applications', label: 'Applications', icon: AppWindow, available: explorerAvailable, requiresOperate: true, Content: KubernetesApplicationsTab },
    { value: 'namespaces', label: 'Namespaces', icon: Folders, available: explorerAvailable, requiresOperate: true, Content: KubernetesNamespacesTab },
    { value: 'cluster', label: 'Cluster', icon: Server, available: explorerAvailable, requiresOperate: true, requiresMembers: true, Content: KubernetesClusterTab },
  ],
  configurationSections: [KubernetesNodeProblemDetectorSection],
  deploy: { icon: Boxes, namePlaceholder: 'lab-k0s', useForm: useKubernetesDeployForm },
  facts: kubernetesPlatformFacts,
  specTopology: kubernetesSpecTopology,
}

import { Badge, CheckboxCard, Field, Input, RadioCard, Radiomark, Text, Textarea } from '@chakra-ui/react'
import { useState } from 'react'
import type { ObservabilityInstallMethod, SlurmContainerRuntime } from '@/domain/platform/types'
import { Alert } from '@/presentation/components/ui/alert'
import { AdvancedSettings } from '@/presentation/pages/platforms/AdvancedSettings'
import { FeatureToggleCard } from '@/presentation/pages/platforms/FeatureToggleCard'
import { PlatformGrafanaFeatureCard } from '@/presentation/pages/platforms/PlatformGrafanaFeatureCard'
import { platformGrafanaContainerCopy } from './slurmGrafanaCopy'
import { COLLECTED_HARDWARE_COUNTERS } from './slurmHardwareCounters'

type WorkloadStorageMode = 'none' | 'self-hosted' | 'external'

/** The container engines a Slurm deploy can install on compute and login nodes; at most one. */
const CONTAINER_ENGINES: ReadonlyArray<{ value: SlurmContainerRuntime; label: string; description: string }> = [
  { value: 'docker-ce', label: 'Docker CE', description: 'Use docker on compute and login nodes.' },
  { value: 'podman', label: 'Podman', description: 'Use podman on compute and login nodes.' },
]

/** Whether the GPU GRES type is derived from the GPU architecture or named by the user. */
export type GPUGresTypeMode = 'automatic' | 'custom'

/**
 * The wizard's job monitoring choice. The API has one request object per feature (`omnistat`,
 * `deviceMetricsExporter`) and refuses both together, so the form keeps a single choice and the
 * page maps it to at most one object; `none` sends neither.
 */
export type SlurmMonitoringChoice = 'none' | 'device-metrics-exporter' | 'omnistat'

interface SlurmDeploymentFeaturesProps {
  workloadMode: WorkloadStorageMode
  onWorkloadModeChange: (mode: WorkloadStorageMode) => void
  workloadMountPath: string
  onWorkloadMountPathChange: (value: string) => void
  workloadNfsUrl: string
  onWorkloadNfsUrlChange: (value: string) => void
  workloadMountOptions: string
  onWorkloadMountOptionsChange: (value: string) => void
  loginNodeCount: number
  /** Whether the Container runtime card is on; its choices below apply only while it is. */
  containersEnabled: boolean
  onContainersEnabledChange: (enabled: boolean) => void
  containerRuntime: SlurmContainerRuntime | ''
  onContainerRuntimeChange: (runtime: SlurmContainerRuntime | '') => void
  monitoring: SlurmMonitoringChoice
  onMonitoringChange: (choice: SlurmMonitoringChoice) => void
  /** Whether Omnistat also collects the GPU hardware counters; sent only with Omnistat chosen. */
  hardwareCounters: boolean
  onHardwareCountersChange: (enabled: boolean) => void
  /** Whether the Platform gets its own Grafana (the spec's `monitoringDashboards`). */
  platformGrafana: boolean
  onPlatformGrafanaChange: (enabled: boolean) => void
  /** How that Grafana is installed; the API reads it only with a monitoring feature chosen. */
  grafanaInstallMethod: ObservabilityInstallMethod
  onGrafanaInstallMethodChange: (method: ObservabilityInstallMethod) => void
  /** Whether a selected compute Server lists AMD compute GPUs; the exporter needs one. */
  hasGPUComputeNode: boolean
  ociContainers: boolean
  onOCIContainersChange: (enabled: boolean) => void
  /** True when the card is on with neither native OCI nor an engine chosen; the page blocks the step. */
  containersEmpty: boolean
  pmix: boolean
  onPMIxChange: (enabled: boolean) => void
  primaryControllerName: string
  gresTypeMode: GPUGresTypeMode
  onGresTypeModeChange: (mode: GPUGresTypeMode) => void
  gresType: string
  onGresTypeChange: (value: string) => void
  gresTypeInvalid: boolean
  driverOptionsText: string
  onDriverOptionsTextChange: (value: string) => void
  driverOptionErrors: string[]
}
interface ChoiceCardProps<T extends string> {
  label: string
  value: T
  onChange: (value: T) => void
  options: ReadonlyArray<{ value: T; label: string; description: string }>
  columns?: 2 | 3
}

interface OptionCardProps {
  label: string
  description: string
  checked: boolean
  onCheckedChange: (checked: boolean) => void
}

/**
 * One option card that can be unselected again (a radio card cannot), such as the container engines
 * and native OCI. It keeps checkbox semantics for assistive technology but draws the same round mark
 * as the radio cards around it, so every option card on the page looks alike.
 */
function OptionCard({ label, description, checked, onCheckedChange }: OptionCardProps) {
  return (
    <CheckboxCard.Root
      colorPalette="brand"
      checked={checked}
      onCheckedChange={(details) => onCheckedChange(details.checked === true)}
    >
      <CheckboxCard.HiddenInput />
      <CheckboxCard.Control className="sw-platform-option-card">
        <CheckboxCard.Content>
          <CheckboxCard.Label>{label}</CheckboxCard.Label>
          <CheckboxCard.Description>{description}</CheckboxCard.Description>
        </CheckboxCard.Content>
        <Radiomark checked={checked} aria-hidden="true" />
      </CheckboxCard.Control>
    </CheckboxCard.Root>
  )
}

/** Mutually exclusive settings use radio cards; Switches are reserved for enablement. */
function ChoiceCards<T extends string>({ label, value, onChange, options, columns = 2 }: ChoiceCardProps<T>) {
  return (
    <Field.Root>
      <Field.Label>{label}</Field.Label>
      <RadioCard.Root
        aria-label={label}
        colorPalette="brand"
        value={value}
        className={`sw-platform-feature-option-grid${columns === 2 ? ' sw-platform-feature-option-grid--two' : ''}`}
        onValueChange={(details) => onChange(details.value as T)}
      >
        {options.map((option) => (
          <RadioCard.Item key={option.value} value={option.value}>
            <RadioCard.ItemHiddenInput />
            <RadioCard.ItemControl className="sw-platform-option-card">
              <RadioCard.ItemContent>
                <RadioCard.ItemText>{option.label}</RadioCard.ItemText>
                <RadioCard.ItemDescription>{option.description}</RadioCard.ItemDescription>
              </RadioCard.ItemContent>
              <RadioCard.ItemIndicator />
            </RadioCard.ItemControl>
          </RadioCard.Item>
        ))}
      </RadioCard.Root>
    </Field.Root>
  )
}

/**
 * Slurm-only deployment features. Each optional capability is independently enabled, while
 * mode-specific settings expand inside the same card so the user sees consequences before
 * choosing implementation details. Job monitoring is one switch with an exporter choice because the
 * API refuses the Device Metrics Exporter and Omnistat together; the exporter's card warns, without
 * blocking here (the page blocks the step), when no selected compute node has AMD GPUs. With Omnistat
 * chosen, an option card (off by default, like the API) asks for the GPU hardware
 * counters and states their host cost, since each node decides for itself and never fails. The Platform
 * Grafana is its own switch, on by default, with its install method; without a monitoring exporter
 * the API installs it natively, so the card says so instead of offering a choice it ignores. The
 * Container method names the container engine it installs on the primary controller, because that
 * is a host change the user did not otherwise ask for. The
 * Container runtime card holds two independent choices, both sent only while the card is on and
 * separated by a vertical rule: at most one container engine (the Docker CE and Podman cards,
 * Managed Software; `containerRuntime`) and native OCI (Slurm runs it inside the job's allocation;
 * `slurm.ociContainers`). The deployment only provides these capabilities; how jobs use containers is
 * the cluster users' choice, so the card describes what is installed and never advises on running jobs. MPI with PMIx is a
 * plain on/off feature. GPU node overrides (GRES type name, driver module options) sit in a collapsed
 * disclosure because the defaults are derived from each node's GPUs.
 */
export function SlurmDeploymentFeatures({
  workloadMode,
  onWorkloadModeChange,
  workloadMountPath,
  onWorkloadMountPathChange,
  workloadNfsUrl,
  onWorkloadNfsUrlChange,
  workloadMountOptions,
  onWorkloadMountOptionsChange,
  loginNodeCount,
  containersEnabled,
  onContainersEnabledChange,
  containerRuntime,
  onContainerRuntimeChange,
  monitoring,
  onMonitoringChange,
  hardwareCounters,
  onHardwareCountersChange,
  platformGrafana,
  onPlatformGrafanaChange,
  grafanaInstallMethod,
  onGrafanaInstallMethodChange,
  hasGPUComputeNode,
  ociContainers,
  onOCIContainersChange,
  containersEmpty,
  pmix,
  onPMIxChange,
  primaryControllerName,
  gresTypeMode,
  onGresTypeModeChange,
  gresType,
  onGresTypeChange,
  gresTypeInvalid,
  driverOptionsText,
  onDriverOptionsTextChange,
  driverOptionErrors,
}: SlurmDeploymentFeaturesProps) {
  const storageEnabled = workloadMode !== 'none'
  const monitoringEnabled = monitoring !== 'none'
  // The engine the request sends, which the Grafana container reuses on the primary controller.
  const grafanaContainer = platformGrafanaContainerCopy(containersEnabled ? containerRuntime : '', primaryControllerName)
  // Opens on return to this step when a setting is in effect, but never collapses while editing.
  const [advancedInitiallyOpen] = useState(() => gresTypeMode === 'custom' || driverOptionsText.trim() !== '')

  return (
    <div className="sw-platform-feature-list">
      <FeatureToggleCard
        title="Shared workload storage"
        description="Share user and job files across all selected nodes."
        checked={storageEnabled}
        onCheckedChange={(enabled) => onWorkloadModeChange(enabled ? 'self-hosted' : 'none')}
        status={<Badge variant="subtle" colorPalette={storageEnabled ? 'blue' : 'gray'}>{storageEnabled ? 'Included' : 'Not included'}</Badge>}
      >
        <div className="sw-platform-feature-stack">
          <ChoiceCards
            label="Storage source"
            value={workloadMode === 'none' ? 'self-hosted' : workloadMode}
            onChange={onWorkloadModeChange}
            options={[
              { value: 'self-hosted', label: 'Self-hosted', description: 'Export NFS from a selected login node.' },
              { value: 'external', label: 'External NFS', description: 'Mount a user-provided host:/path export.' },
            ]}
          />
          {workloadMode === 'self-hosted' && loginNodeCount === 0 && (
            <Alert status="warning" title="Login node required">Assign the Login role to at least one Server.</Alert>
          )}
          <div className="sw-form-grid">
            <Field.Root required>
              <Field.Label>Mount path</Field.Label>
              <Input value={workloadMountPath} onChange={(event) => onWorkloadMountPathChange(event.target.value)} placeholder="/shared" />
              <Field.HelperText>Don&apos;t use /home; it would hide the SSH user&apos;s home directory.</Field.HelperText>
            </Field.Root>
            {workloadMode === 'external' && (
              <Field.Root required invalid={Boolean(workloadNfsUrl.trim()) && !/^[^\s:]+:\/\S*$/.test(workloadNfsUrl.trim())}>
                <Field.Label>NFS URL</Field.Label>
                <Input value={workloadNfsUrl} onChange={(event) => onWorkloadNfsUrlChange(event.target.value)} placeholder="nfs-server:/export/data" />
                <Field.HelperText>Use host:/path, for example 10.0.0.9:/export/data.</Field.HelperText>
                <Field.ErrorText>Use host:/path, for example 10.0.0.9:/export/data.</Field.ErrorText>
              </Field.Root>
            )}
            {workloadMode === 'external' && (
              <Field.Root>
                <Field.Label>Mount options</Field.Label>
                <Input value={workloadMountOptions} onChange={(event) => onWorkloadMountOptionsChange(event.target.value)} placeholder="rw,_netdev,hard,timeo=600,retrans=2" />
              </Field.Root>
            )}
          </div>
        </div>
      </FeatureToggleCard>

      <FeatureToggleCard
        title="Container runtime"
        description="Choose a container engine, native OCI support, or both."
        checked={containersEnabled}
        onCheckedChange={onContainersEnabledChange}
        status={<Badge variant="subtle" colorPalette={containersEnabled ? 'blue' : 'gray'}>{containersEnabled ? 'Included' : 'Not included'}</Badge>}
      >
        <div className="sw-platform-feature-stack">
          <div className="sw-platform-container-choices">
            <fieldset className="sw-platform-container-choices__group">
              <legend>Container engine (one at most)</legend>
              <div className="sw-platform-feature-option-grid sw-platform-feature-option-grid--two">
                {CONTAINER_ENGINES.map((engine) => (
                  <OptionCard
                    key={engine.value}
                    label={engine.label}
                    description={engine.description}
                    checked={containerRuntime === engine.value}
                    // Choosing one engine replaces the other; unchoosing it leaves none.
                    onCheckedChange={(checked) => onContainerRuntimeChange(checked ? engine.value : '')}
                  />
                ))}
              </div>
            </fieldset>
            <div className="sw-platform-container-choices__divider" aria-hidden="true" />
            <fieldset className="sw-platform-container-choices__group">
              <legend>Slurm</legend>
              <OptionCard
                label="Native OCI"
                description="Run OCI bundles with srun --container."
                checked={ociContainers}
                onCheckedChange={onOCIContainersChange}
              />
            </fieldset>
          </div>
          {containersEmpty && (
            <Alert status="warning" title="Nothing selected">
              Select native OCI containers or a container engine, or turn Container runtime off.
            </Alert>
          )}
        </div>
      </FeatureToggleCard>

      <FeatureToggleCard
        title="Job monitoring"
        description="Track resource usage by Slurm job."
        checked={monitoringEnabled}
        onCheckedChange={(enabled) => onMonitoringChange(enabled ? 'omnistat' : 'none')}
        status={<Badge variant="subtle" colorPalette={monitoringEnabled ? 'blue' : 'gray'}>{monitoringEnabled ? 'Included' : 'Not included'}</Badge>}
      >
        <div className="sw-platform-feature-stack">
          <ChoiceCards
            label="Monitoring software"
            value={monitoring === 'none' ? 'omnistat' : monitoring}
            onChange={onMonitoringChange}
            options={[
              {
                value: 'omnistat',
                label: 'Omnistat',
                description: 'Host, job, and supported GPU metrics; one job per compute node.',
              },
              {
                value: 'device-metrics-exporter',
                label: 'AMD Device Metrics Exporter',
                description: 'Per-GPU job metrics while jobs share nodes.',
              },
            ]}
          />
          {monitoring === 'device-metrics-exporter' && !hasGPUComputeNode && (
            <Alert status="warning" title="No compute node has AMD GPUs">
              Select a compute Server with AMD GPUs, or choose Omnistat.
            </Alert>
          )}
          {monitoring === 'omnistat' && (
            // A titled group of its own, so the option is not read as a third exporter choice.
            <fieldset className="sw-platform-option-group">
              <legend>Omnistat options</legend>
              <OptionCard
                label="GPU hardware counters"
                description={`On supported GPUs, collects ${COLLECTED_HARDWARE_COUNTERS} and uses about 160 MB per GPU. Other profilers may lose access to counters.`}
                checked={hardwareCounters}
                onCheckedChange={onHardwareCountersChange}
              />
            </fieldset>
          )}
          <Text color="fg.muted" fontSize="sm">
            {monitoring === 'device-metrics-exporter'
              ? 'No hardware counters. Duplicate GPU IDs make per-job GPU metrics unreliable.'
              : 'Use Platform Grafana with the Omnistat job report tool.'}
          </Text>
        </div>
      </FeatureToggleCard>

      <PlatformGrafanaFeatureCard
        placement={`on ${primaryControllerName}`}
        dashboards="a Servers dashboard and the job monitoring dashboards"
        checked={platformGrafana}
        onCheckedChange={onPlatformGrafanaChange}
      >
        {monitoringEnabled ? (
          <ChoiceCards
            label="Grafana install method"
            value={grafanaInstallMethod}
            onChange={onGrafanaInstallMethodChange}
            options={[
              { value: 'container', label: 'Container', description: grafanaContainer.option },
              { value: 'native', label: 'Native', description: 'Install Grafana from its official package repository.' },
            ]}
          />
        ) : (
          <Text color="fg.muted" fontSize="sm">
            Grafana installs natively on {primaryControllerName}. Enable job monitoring to choose an install method.
          </Text>
        )}
      </PlatformGrafanaFeatureCard>

      <FeatureToggleCard
        title="MPI with PMIx"
        description="Launch MPI jobs with srun --mpi=pmix_v5; the cluster default stays unchanged."
        checked={pmix}
        onCheckedChange={onPMIxChange}
        status={<Badge variant="subtle" colorPalette={pmix ? 'blue' : 'gray'}>{pmix ? 'Included' : 'Not included'}</Badge>}
      />

      <div className="sw-platform-included-card">
        <div>
          <Text fontWeight="semibold">AMD GPU scheduling</Text>
          <Text color="fg.muted" fontSize="sm">Jobs request AMD GPUs as Slurm GRES and see only their allocation.</Text>
        </div>
        <Badge variant="subtle" colorPalette="green">Included automatically</Badge>
      </div>

      <AdvancedSettings label="Advanced GPU settings" open={advancedInitiallyOpen}>
        <div className="sw-platform-feature-stack">
          <ChoiceCards
            label="GPU GRES type"
            value={gresTypeMode}
            onChange={onGresTypeModeChange}
            options={[
              { value: 'automatic', label: 'GPU architecture', description: 'Name GPUs by their architecture, for example gfx942.' },
              { value: 'custom', label: 'Custom name', description: 'Use the name existing job scripts request, for example mi308x_vf.' },
            ]}
          />
          {gresTypeMode === 'custom' && (
            <Field.Root required invalid={gresTypeInvalid}>
              <Field.Label>GRES type name</Field.Label>
              <Input value={gresType} onChange={(event) => onGresTypeChange(event.target.value)} placeholder="mi308x_vf" />
              <Field.HelperText>Jobs request it as --gres=gpu:{gresType.trim() || 'name'}:N. Letters, digits, and underscores; start with a letter.</Field.HelperText>
              <Field.ErrorText>Use letters, digits, and underscores, starting with a letter (at most 64 characters).</Field.ErrorText>
            </Field.Root>
          )}
          <Field.Root invalid={driverOptionErrors.length > 0}>
            <Field.Label>GPU driver module options</Field.Label>
            <Textarea
              value={driverOptionsText}
              onChange={(event) => onDriverOptionsTextChange(event.target.value)}
              placeholder="pcie_p2p=0"
              rows={3}
              fontFamily="mono"
              fontSize="sm"
            />
            <Field.HelperText>
              Enter one amdgpu name=value override per line. A node reboots once if its settings change.
            </Field.HelperText>
            {driverOptionErrors.map((error) => <Field.ErrorText key={error}>{error}</Field.ErrorText>)}
          </Field.Root>
        </div>
      </AdvancedSettings>
    </div>
  )
}

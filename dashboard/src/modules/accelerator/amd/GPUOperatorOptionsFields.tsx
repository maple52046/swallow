import { Button, Field, Stack, Switch, Text } from '@chakra-ui/react'
import { GPU_ALLOCATION_MODE_LABELS, GPU_RESOURCE_NAMING_LABELS } from '@/domain/platform/gpuOperator'
import type { GPUAllocationMode, GPUResourceNaming } from '@/domain/platform/types'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { Alert } from '@/presentation/components/ui/alert'
import { Checkbox } from '@/presentation/components/ui/checkbox'
import { Select } from '@/presentation/components/ui/select'
import {
  gpuOperatorFormProblem,
  resolveGPUOperatorRelease,
  type GPUOperatorFormValue,
} from './gpuOperatorForm'
import type { GPUOperatorReleasesState } from './useGPUOperatorReleases'

interface GPUOperatorOptionsFieldsProps {
  value: GPUOperatorFormValue
  onChange: (next: GPUOperatorFormValue) => void
  /**
   * Whether any workload Server has an AMD compute GPU in its inventory. It only decides whether
   * the operator can be enabled; the operator itself finds the nodes it manages.
   */
  hasAMDGPUWorkload: boolean
  releases: GPUOperatorReleasesState
  onRetryReleases: () => void
  /** The Platform's k0s version, used only to warn about Kubernetes floors; null when unknown. */
  k0sVersion: string | null
  /**
   * Whether the Platform's nodes run from RAM, where Auto Node Remediation skips its reboot step;
   * null when the form cannot know it (the deploy wizard, whose Deploy Target another module owns).
   */
  runsFromRAM: boolean | null
  /**
   * The deploy wizard shows the "Install AMD GPU Operator" checkbox and expands the options only
   * when it is checked. The Platform dialog edits an operator being installed or changed, so it
   * hides the checkbox and always shows the options.
   */
  showInstallToggle: boolean
  /** Prefixes control ids so two forms never share a DOM id. */
  idPrefix: string
}

/**
 * What Auto Node Remediation does, stated where it is chosen because the operator then acts on
 * nodes without a swallow Workflow or Change Plan (platforms.md "Auto Node Remediation"). Which
 * nodes use an SR-IOV virtual function is found only by the run, so the switch cannot be disabled
 * for them in advance; the text says the run leaves remediation off there.
 */
function autoNodeRemediationHelp(runsFromRAM: boolean | null): string {
  const action = 'While the Node Problem Detector also runs, the operator acts on its own when a node\'s AMD GPU checks report a problem: '
    + 'it taints and drains the node, reboots it, and tests its GPUs, outside Swallow\'s workflows. '
    + 'It stays off when a node uses an SR-IOV virtual function.'
  if (runsFromRAM === true) return `${action} This Platform runs from RAM, so the reboot is skipped.`
  if (runsFromRAM === null) return `${action} On a Platform that runs from RAM the reboot is skipped.`
  return action
}

/**
 * The AMD GPU Operator options (decision 062), shared by the deploy wizard's Features step and the
 * Platform's GPU Operator dialog so both offer the same choices with the same defaults.
 *
 * Choices come from the release catalog; until it loads the options stay visible but the form
 * reports a problem, so a version is never guessed. DRA-only and Device-Plugin-only choices appear
 * only in their mode, and Auto Node Remediation only with the exporter it needs. There is
 * deliberately no node list (decision 062): the form states that the operator's Node Feature
 * Discovery decides. When no workload Server has an AMD GPU the install checkbox is disabled and
 * the reason is shown as text. Every problem is announced in an alert rather than by colour alone.
 */
export function GPUOperatorOptionsFields({
  value,
  onChange,
  hasAMDGPUWorkload,
  releases,
  onRetryReleases,
  k0sVersion,
  runsFromRAM,
  showInstallToggle,
  idPrefix,
}: GPUOperatorOptionsFieldsProps) {
  const catalog = releases.status === 'ready' ? releases.releases : null
  const release = catalog ? resolveGPUOperatorRelease(value, catalog) : undefined
  const problem = gpuOperatorFormProblem(value, hasAMDGPUWorkload, catalog, k0sVersion)
  const expanded = !showInstallToggle || value.enabled
  const update = (patch: Partial<GPUOperatorFormValue>) => onChange({ ...value, ...patch })

  return (
    <Stack gap="4" className="sw-gpu-operator-options">
      {showInstallToggle && (
        <Field.Root>
          <Checkbox
            id={`${idPrefix}-install`}
            checked={value.enabled}
            disabled={!hasAMDGPUWorkload && !value.enabled}
            onCheckedChange={(checked) => update({ enabled: checked })}
          >
            Install AMD GPU Operator
          </Checkbox>
          <Field.HelperText>
            {hasAMDGPUWorkload
              ? "Makes this Platform's AMD GPUs schedulable in Kubernetes, using the GPU driver in the OS image."
              : 'None of the selected workload Servers has an AMD compute GPU.'}
          </Field.HelperText>
        </Field.Root>
      )}

      {expanded && (
        <>
          {releases.status === 'error' && (
            <Alert status="error" title="GPU Operator releases are unavailable">
              <FailureMessage failure={releases} />
              <Button size="sm" variant="outline" onClick={onRetryReleases}>Retry</Button>
            </Alert>
          )}
          <div className="sw-form-grid">
            <Field.Root required>
              <Field.Label>Allocation mode</Field.Label>
              <Select
                id={`${idPrefix}-mode`}
                aria-label="GPU allocation mode"
                value={value.allocationMode}
                onChange={(next) => update({ allocationMode: next as GPUAllocationMode })}
                options={(['device-plugin', 'dra'] as const).map((mode) => ({ value: mode, label: GPU_ALLOCATION_MODE_LABELS[mode] }))}
              />
              <Field.HelperText>
                {value.allocationMode === 'dra'
                  ? 'Pods claim GPUs through a ResourceClaim of the gpu.amd.com device class. Needs Kubernetes 1.34 or later.'
                  : 'Pods request GPUs as the amd.com/gpu resource in resources.limits.'}
              </Field.HelperText>
            </Field.Root>
            <Field.Root required>
              <Field.Label>GPU Operator version</Field.Label>
              <Select
                id={`${idPrefix}-version`}
                aria-label="GPU Operator version"
                value={release?.version ?? ''}
                placeholder={releases.status === 'loading' ? 'Loading releases' : 'Choose a version'}
                disabled={!catalog}
                onChange={(next) => update({ version: next, draDriverVersion: '' })}
                options={(catalog ?? []).map((item) => ({
                  value: item.version,
                  label: item.default ? `${item.version} (verified default)` : item.version,
                }))}
              />
            </Field.Root>
            {value.allocationMode === 'dra' && (
              <Field.Root required>
                <Field.Label>DRA driver version</Field.Label>
                <Select
                  id={`${idPrefix}-dra-driver`}
                  aria-label="DRA driver version"
                  value={value.draDriverVersion || release?.defaultDraDriverVersion || ''}
                  disabled={!release}
                  onChange={(next) => update({ draDriverVersion: next })}
                  options={(release?.draDriverVersions ?? []).map((version) => ({ value: version, label: version }))}
                />
              </Field.Root>
            )}
            {value.allocationMode === 'device-plugin' && (
              <Field.Root>
                <Field.Label>Resource naming</Field.Label>
                <Select
                  id={`${idPrefix}-naming`}
                  aria-label="GPU resource naming"
                  value={value.resourceNaming}
                  onChange={(next) => update({ resourceNaming: next as GPUResourceNaming })}
                  options={(['single', 'mixed'] as const).map((naming) => ({ value: naming, label: GPU_RESOURCE_NAMING_LABELS[naming] }))}
                />
                <Field.HelperText>Mixed names partitioned GPUs by partition type instead of one amd.com/gpu resource.</Field.HelperText>
              </Field.Root>
            )}
            {/* Switch.Root is the <label> for the input id the switch generates, so the hidden inputs
                keep that id: overriding it detaches the label and a click no longer toggles. */}
            <Field.Root>
              <Switch.Root
                checked={value.nodeLabeller}
                colorPalette="brand"
                onCheckedChange={(details) => update({ nodeLabeller: details.checked === true })}
              >
                <Switch.HiddenInput role="switch" />
                <Switch.Control><Switch.Thumb /></Switch.Control>
                <Switch.Label>Node Labeller</Switch.Label>
              </Switch.Root>
              <Field.HelperText>Labels nodes with amd.com/gpu.* properties such as product name and VRAM.</Field.HelperText>
            </Field.Root>
            <Field.Root>
              <Switch.Root
                checked={value.metricsExporter}
                colorPalette="brand"
                onCheckedChange={(details) => update({ metricsExporter: details.checked === true })}
              >
                <Switch.HiddenInput role="switch" />
                <Switch.Control><Switch.Thumb /></Switch.Control>
                <Switch.Label>Device Metrics Exporter</Switch.Label>
              </Switch.Root>
              <Field.HelperText>The Platform's GPU monitoring: runs AMD's Device Metrics Exporter on each GPU node's host network at port 5001, where the Site Prometheus collects it. The Platform Grafana adds its GPU dashboards.</Field.HelperText>
            </Field.Root>
            {value.metricsExporter && (
              <Field.Root>
                <Switch.Root
                  checked={value.autoNodeRemediation}
                  colorPalette="brand"
                  onCheckedChange={(details) => update({ autoNodeRemediation: details.checked === true })}
                >
                  <Switch.HiddenInput role="switch" />
                  <Switch.Control><Switch.Thumb /></Switch.Control>
                  <Switch.Label>Auto Node Remediation</Switch.Label>
                </Switch.Root>
                <Field.HelperText>{autoNodeRemediationHelp(runsFromRAM)}</Field.HelperText>
              </Field.Root>
            )}
          </div>

          <Text className="sw-muted">
            The operator manages every node its Node Feature Discovery finds with a supported AMD GPU, physical or SR-IOV
            virtual function. Nodes added later are included the next time the operator is changed.
          </Text>

          {problem && releases.status !== 'error' && (
            <Alert status="warning" title="GPU Operator options are incomplete">
              {problem}
            </Alert>
          )}
        </>
      )}
    </Stack>
  )
}

import { useState } from 'react'
import { Button, Field, HStack, Input, Stack, Switch, Text } from '@chakra-ui/react'
import type { GPUOperatorRemediationMapping } from '@/domain/platform/types'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Modal } from '@/presentation/components/ui/modal'
import {
  BUILT_IN_REMEDIATION_CONDITIONS,
  REMEDIATION_DEFAULTS,
  remediationMappingFormFrom,
  remediationMappingFormProblem,
  remediationMappingFromForm,
  type RemediationMappingForm,
} from './remediationMappings'

interface RemediationMappingDialogProps {
  open: boolean
  onClose: () => void
  /** The mapping to change; null to add one. */
  mapping: GPUOperatorRemediationMapping | null
  /** The Platform's other mappings, without the one being changed, whose conditions must not repeat. */
  others: readonly GPUOperatorRemediationMapping[]
  /** Some member runs from RAM, so the operator never reboots a node whatever the mapping says. */
  runsFromRAM: boolean
  /** The spec leaves Auto Node Remediation on, so saving changes what the operator does once the detector runs. */
  remediationAllowed: boolean
  /**
   * Writes the Platform's mappings with this one saved; rejects with the request failure, which the
   * dialog shows. The caller closes the dialog once the write was accepted.
   */
  onSave: (mapping: GPUOperatorRemediationMapping) => Promise<void>
}

/**
 * Adds or changes one remediation mapping of the GPU Operator's Auto Node Remediation (platforms.md
 * "Remediation Mappings"): the node condition it answers, whether the operator reboots the node and
 * waits for a person, the message its notification carries, how often it may run on one node, and
 * the RVS test that decides whether the node returns to service. An empty field takes the built-in
 * value, which its placeholder shows. The node condition of an existing mapping is fixed, because
 * it is the mapping's identity; remove the mapping and add another to answer a different condition.
 *
 * Saving is the approval: while Auto Node Remediation runs, the write is a destructive Change Plan
 * that the dialog's text names and the write carries `approve=true`. Client checks only spare a
 * round trip; the API's refusal is shown with its request id and the form is kept. The caller
 * remounts the dialog (a new `key`) for each opening.
 */
export function RemediationMappingDialog({ open, onClose, mapping, others, runsFromRAM, remediationAllowed, onSave }: RemediationMappingDialogProps) {
  const [form, setForm] = useState<RemediationMappingForm>(() => remediationMappingFormFrom(mapping))
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState<DisplayedFailure | null>(null)

  const problem = remediationMappingFormProblem(form, others)
  const update = (patch: Partial<RemediationMappingForm>) => setForm((current) => ({ ...current, ...patch }))
  const builtIn = (BUILT_IN_REMEDIATION_CONDITIONS as readonly string[]).includes(form.nodeCondition)

  const submit = async () => {
    if (problem !== null) return
    setBusy(true)
    setFailure(null)
    try {
      await onSave(remediationMappingFromForm(form))
    } catch (caught) {
      setFailure(failureOf(caught, 'The mapping was not saved.'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={mapping ? `Change the mapping of ${mapping.nodeCondition}` : 'Add a remediation mapping'}
      description="How the GPU Operator repairs a node on which this condition turns True: it taints and drains the node, reboots it unless told not to, and tests its GPUs before returning it to service."
      size="lg"
      dismissDisabled={busy}
      onSubmit={(event) => {
        event.preventDefault()
        void submit()
      }}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>Cancel</Button>
          <Button type="submit" colorPalette="brand" loading={busy} disabled={problem !== null}>{mapping ? 'Save mapping' : 'Add mapping'}</Button>
        </>
      }
    >
      <Stack gap="4">
        <Field.Root required>
          <Field.Label htmlFor="remediation-condition">Node condition <Field.RequiredIndicator /></Field.Label>
          <Input
            id="remediation-condition"
            className="sw-mono"
            value={form.nodeCondition}
            onChange={(event) => update({ nodeCondition: event.target.value })}
            disabled={busy || mapping !== null}
          />
          <Field.HelperText>
            {builtIn
              ? 'This replaces the condition’s built-in mapping.'
              : `A condition type a node reports, such as a custom rule’s. The detector’s AMD GPU conditions (${BUILT_IN_REMEDIATION_CONDITIONS.join(', ')}) have built-in mappings; one written here replaces it.`}
          </Field.HelperText>
        </Field.Root>
        <Field.Root>
          <Switch.Root checked={form.skipRebootStep} onCheckedChange={(details) => update({ skipRebootStep: details.checked === true })} disabled={busy}>
            <Switch.HiddenInput role="switch" />
            <Switch.Control><Switch.Thumb /></Switch.Control>
            <Switch.Label>Skip the reboot</Switch.Label>
          </Switch.Root>
          <Field.HelperText>
            {runsFromRAM ? 'This Platform’s nodes run from RAM, so the operator never reboots them, whatever this says.' : 'The node is drained and tested without a reboot.'}
          </Field.HelperText>
        </Field.Root>
        <Field.Root>
          <Switch.Root checked={form.physicalActionNeeded} onCheckedChange={(details) => update({ physicalActionNeeded: details.checked === true })} disabled={busy}>
            <Switch.HiddenInput role="switch" />
            <Switch.Control><Switch.Thumb /></Switch.Control>
            <Switch.Label>Wait for a person</Switch.Label>
          </Switch.Root>
          <Field.HelperText>After the drain, the operator waits until someone repairs the node and labels it operator.amd.com/gpu-force-resume-workflow=true.</Field.HelperText>
        </Field.Root>
        <Field.Root>
          <Field.Label htmlFor="remediation-message">Notification message</Field.Label>
          <Input id="remediation-message" value={form.notifyRemediationMessage} onChange={(event) => update({ notifyRemediationMessage: event.target.value })} disabled={busy} />
          <Field.HelperText>The message of the node event the operator records when the repair starts. At most 512 characters, without single quotes or braces.</Field.HelperText>
        </Field.Root>
        <HStack gap="4" align="flex-start" flexWrap="wrap">
          <Field.Root flex="1" minW="10rem">
            <Field.Label htmlFor="remediation-runs">Runs per window</Field.Label>
            <Input id="remediation-runs" type="number" min={1} max={100} placeholder={String(REMEDIATION_DEFAULTS.maxAllowedRunsPerWindow)} value={form.maxAllowedRunsPerWindow} onChange={(event) => update({ maxAllowedRunsPerWindow: event.target.value })} disabled={busy} />
          </Field.Root>
          <Field.Root flex="1" minW="10rem">
            <Field.Label htmlFor="remediation-window">Window</Field.Label>
            <Input id="remediation-window" className="sw-mono" placeholder={REMEDIATION_DEFAULTS.windowSize} value={form.windowSize} onChange={(event) => update({ windowSize: event.target.value })} disabled={busy} />
          </Field.Root>
        </HStack>
        <Text color="fg.muted" fontSize="sm" mt="-2">At most this many repairs of one node within the window, a duration from 1m to 168h.</Text>
        <HStack gap="4" align="flex-start" flexWrap="wrap">
          <Field.Root flex="2" minW="12rem">
            <Field.Label htmlFor="remediation-recipe">RVS test recipe</Field.Label>
            <Input id="remediation-recipe" className="sw-mono" placeholder={REMEDIATION_DEFAULTS.recipe} value={form.recipe} onChange={(event) => update({ recipe: event.target.value })} disabled={busy} />
          </Field.Root>
          <Field.Root flex="1" minW="8rem">
            <Field.Label htmlFor="remediation-iterations">Iterations</Field.Label>
            <Input id="remediation-iterations" type="number" min={1} max={100} placeholder={String(REMEDIATION_DEFAULTS.iterations)} value={form.iterations} onChange={(event) => update({ iterations: event.target.value })} disabled={busy} />
          </Field.Root>
          <Field.Root flex="1" minW="8rem">
            <Field.Label htmlFor="remediation-timeout">Timeout (seconds)</Field.Label>
            <Input id="remediation-timeout" type="number" min={60} max={86400} placeholder={String(REMEDIATION_DEFAULTS.timeoutSeconds)} value={form.timeoutSeconds} onChange={(event) => update({ timeoutSeconds: event.target.value })} disabled={busy} />
          </Field.Root>
        </HStack>
        <Field.Root>
          <Switch.Root checked={form.stopOnFailure} onCheckedChange={(details) => update({ stopOnFailure: details.checked === true })} disabled={busy}>
            <Switch.HiddenInput role="switch" />
            <Switch.Control><Switch.Thumb /></Switch.Control>
            <Switch.Label>Stop at the first failing iteration</Switch.Label>
          </Switch.Root>
        </Field.Root>

        <Text fontSize="sm">
          {remediationAllowed
            ? 'While Auto Node Remediation runs, saving is a Change Plan, and saving approves it: the GPU Operator is configured again, and the operator then drains, reboots, and tests nodes by these mappings, outside Swallow’s workflows. A repair already running keeps its mapping. While the Node Problem Detector is off, the mappings are only kept.'
            : 'Auto Node Remediation is off, so the mapping is only kept in the spec and takes effect once it is turned on.'}
        </Text>
        {problem !== null && form.nodeCondition !== '' && <Text color="fg.error" fontSize="sm" role="status">{problem}</Text>}
        {failure && <Alert status="error" title="The mapping was not saved"><FailureMessage failure={failure} /></Alert>}
      </Stack>
    </Modal>
  )
}

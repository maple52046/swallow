import { useState } from 'react'
import { Button, Field, HStack, Input, Stack, Text, Textarea } from '@chakra-ui/react'
import { Plus } from 'lucide-react'
import type { NodeProblemDetectorCustomMonitor, NodeProblemDetectorMonitorKind, NodeProblemDetectorMonitorTarget } from '@/domain/platform/types'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Modal } from '@/presentation/components/ui/modal'
import { Select } from '@/presentation/components/ui/select'
import {
  CUSTOM_MONITOR_KIND_LABELS,
  CUSTOM_MONITOR_TARGET_LABELS,
  customMonitorConditionTypes,
  customMonitorFormFrom,
  customMonitorFormProblem,
  customMonitorFromForm,
  newScriptForm,
  starterConfigText,
  type CustomMonitorForm,
} from './nodeProblemDetectorRules'

interface CustomMonitorDialogProps {
  open: boolean
  onClose: () => void
  /** The rule to change; null to add one. */
  monitor: NodeProblemDetectorCustomMonitor | null
  /** The Platform's other rules, without the one being changed, which names and types must not repeat. */
  others: readonly NodeProblemDetectorCustomMonitor[]
  /** Whether the spec runs the detector, which decides whether saving deploys the rule now. */
  detectorWanted: boolean
  /**
   * Writes the Platform's rules with this one saved; rejects with the request failure, which the
   * dialog shows. The caller closes the dialog once the write was accepted.
   */
  onSave: (monitor: NodeProblemDetectorCustomMonitor) => Promise<void>
}

const TARGET_HELP: Record<NodeProblemDetectorMonitorTarget, string> = {
  all: 'Runs on every node of the cluster.',
  gpu: 'Runs only on the nodes the GPU Operator’s AMD GPU checks cover, and nowhere while those checks are off.',
}

/**
 * Adds or changes one custom rule of a Kubernetes Platform's Node Problem Detector (platforms.md
 * "Custom Monitors"): its name, its kind, where it runs, the detector's monitor configuration as
 * JSON, and for a script rule the scripts its configuration runs, which are mounted executable at
 * `/custom-config/<name>`. Changing the kind of a new rule whose configuration is still the starter
 * swaps in the other kind's starter. A log pattern rule runs no scripts, so scripts written before
 * the kind changed are kept in the form but not saved, which the dialog says.
 *
 * The scripts run as root in a privileged container on the nodes, which the dialog states next to
 * them; only an owner of the Platform's Pool or an admin reaches it. Client checks only spare a
 * round trip; the API's refusal is shown with its request id and the form is kept. The caller
 * remounts the dialog (a new `key`) for each opening.
 */
export function CustomMonitorDialog({ open, onClose, monitor, others, detectorWanted, onSave }: CustomMonitorDialogProps) {
  const [form, setForm] = useState<CustomMonitorForm>(() => customMonitorFormFrom(monitor))
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState<DisplayedFailure | null>(null)

  const problem = customMonitorFormProblem(form, others)
  const conditionTypes = problem === null ? customMonitorConditionTypes(customMonitorFromForm(form)) : []
  const update = (patch: Partial<CustomMonitorForm>) => setForm((current) => ({ ...current, ...patch }))
  const updateScript = (key: number, patch: { name?: string; content?: string }) =>
    setForm((current) => ({ ...current, scripts: current.scripts.map((script) => (script.key === key ? { ...script, ...patch } : script)) }))
  const changeKind = (kind: NodeProblemDetectorMonitorKind) =>
    setForm((current) => ({
      ...current,
      kind,
      configText: monitor === null && current.configText === starterConfigText(current.kind) ? starterConfigText(kind) : current.configText,
    }))

  const submit = async () => {
    if (problem !== null) return
    setBusy(true)
    setFailure(null)
    try {
      await onSave(customMonitorFromForm(form))
    } catch (caught) {
      setFailure(failureOf(caught, 'The rule was not saved.'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={monitor ? `Change custom rule ${monitor.name}` : 'Add a custom rule'}
      description="A check the detector runs next to its built-in ones. Each condition type its configuration declares becomes a node condition that is False while the node is healthy."
      size="xl"
      dismissDisabled={busy}
      onSubmit={(event) => {
        event.preventDefault()
        void submit()
      }}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>Cancel</Button>
          <Button type="submit" colorPalette="brand" loading={busy} disabled={problem !== null}>{monitor ? 'Save rule' : 'Add rule'}</Button>
        </>
      }
    >
      <Stack gap="4">
        <Field.Root required>
          <Field.Label htmlFor="npd-rule-name">Name <Field.RequiredIndicator /></Field.Label>
          <Input id="npd-rule-name" className="sw-mono" value={form.name} onChange={(event) => update({ name: event.target.value })} disabled={busy} />
          <Field.HelperText>Lowercase letters, digits, and hyphens. The rule is stored in the detector’s configuration as custom-{form.name || '<name>'}.json.</Field.HelperText>
        </Field.Root>
        <HStack gap="4" align="flex-start" flexWrap="wrap">
          <Field.Root flex="1" minW="14rem">
            <Field.Label htmlFor="npd-rule-kind">Kind</Field.Label>
            <Select
              id="npd-rule-kind"
              aria-label="Kind"
              value={form.kind}
              onChange={(value) => changeKind(value === 'system-log' ? 'system-log' : 'custom-plugin')}
              options={(['custom-plugin', 'system-log'] as const).map((value) => ({ value, label: CUSTOM_MONITOR_KIND_LABELS[value] }))}
              disabled={busy}
            />
            <Field.HelperText>
              {form.kind === 'custom-plugin'
                ? 'Runs the scripts below; exit 0 is healthy, 1 reports the problem.'
                : 'Matches kernel log, journald, or file lines against the configuration’s patterns.'}
            </Field.HelperText>
          </Field.Root>
          <Field.Root flex="1" minW="14rem">
            <Field.Label htmlFor="npd-rule-target">Runs on</Field.Label>
            <Select
              id="npd-rule-target"
              aria-label="Runs on"
              value={form.target}
              onChange={(value) => update({ target: value === 'gpu' ? 'gpu' : 'all' })}
              options={(['all', 'gpu'] as const).map((value) => ({ value, label: CUSTOM_MONITOR_TARGET_LABELS[value] }))}
              disabled={busy}
            />
            <Field.HelperText>{TARGET_HELP[form.target]}</Field.HelperText>
          </Field.Root>
        </HStack>
        <Field.Root required>
          <Field.Label htmlFor="npd-rule-config">Configuration (JSON) <Field.RequiredIndicator /></Field.Label>
          <Textarea
            id="npd-rule-config"
            className="sw-mono"
            fontSize="sm"
            rows={14}
            spellCheck={false}
            value={form.configText}
            onChange={(event) => update({ configText: event.target.value })}
            disabled={busy}
          />
          <Field.HelperText>
            The detector’s monitor configuration, as in its own monitor files.
            {conditionTypes.length > 0 ? ` It sets the node conditions ${conditionTypes.join(', ')}.` : ''}
          </Field.HelperText>
        </Field.Root>

        {form.kind === 'custom-plugin' ? (
          <Stack gap="3">
            <HStack justify="space-between" gap="3" flexWrap="wrap">
              <Text fontWeight="medium" fontSize="sm">Scripts</Text>
              <Button size="xs" variant="outline" onClick={() => setForm((current) => ({ ...current, scripts: [...current.scripts, newScriptForm(current)] }))} disabled={busy}>
                <Plus size={14} />Add script
              </Button>
            </HStack>
            <Alert status="warning" title="Scripts run as root on the nodes">
              The detector runs them in a privileged container with the node’s root rights, so only an owner of this Platform’s Pool or an admin can change these rules.
              Every member of the Pool can read them: do not put secrets in them.
            </Alert>
            {form.scripts.length === 0 && <Text color="fg.muted" fontSize="sm">No scripts. A rule’s path refers to a script by /custom-config/ and its name.</Text>}
            {form.scripts.map((script, index) => (
              <Stack key={script.key} gap="2" borderWidth="1px" borderColor="border.muted" borderRadius="md" p="3" role="group" aria-label={`Script ${index + 1}`}>
                <HStack gap="2" align="flex-end">
                  <Field.Root flex="1">
                    <Field.Label htmlFor={`npd-rule-script-${script.key}-name`}>Script name</Field.Label>
                    <Input
                      id={`npd-rule-script-${script.key}-name`}
                      className="sw-mono"
                      value={script.name}
                      onChange={(event) => updateScript(script.key, { name: event.target.value })}
                      disabled={busy}
                    />
                  </Field.Root>
                  <Button
                    size="sm"
                    variant="plain"
                    colorPalette="red"
                    onClick={() => setForm((current) => ({ ...current, scripts: current.scripts.filter((other) => other.key !== script.key) }))}
                    disabled={busy}
                    aria-label={`Remove script ${script.name || index + 1}`}
                  >
                    Remove
                  </Button>
                </HStack>
                <Field.Root>
                  <Field.Label htmlFor={`npd-rule-script-${script.key}-content`}>Content</Field.Label>
                  <Textarea
                    id={`npd-rule-script-${script.key}-content`}
                    className="sw-mono"
                    fontSize="sm"
                    rows={6}
                    spellCheck={false}
                    value={script.content}
                    onChange={(event) => updateScript(script.key, { content: event.target.value })}
                    disabled={busy}
                  />
                  <Field.HelperText>Mounted executable at /custom-config/{script.name || '<name>'}.</Field.HelperText>
                </Field.Root>
              </Stack>
            ))}
          </Stack>
        ) : form.scripts.length > 0 ? (
          <Text color="fg.muted" fontSize="sm">A log pattern rule runs no scripts, so the scripts written for this rule are not saved with it.</Text>
        ) : null}

        <Text fontSize="sm">
          {detectorWanted
            ? 'Saving deploys the detector again with this rule: its pods on the nodes restart, and nodes and workloads keep running. No Change Plan is needed.'
            : 'The detector is off, so the rule is only kept in the spec and runs once the detector is turned on.'}
        </Text>
        {problem !== null && form.name !== '' && <Text color="fg.error" fontSize="sm" role="status">{problem}</Text>}
        {failure && <Alert status="error" title="The rule was not saved"><FailureMessage failure={failure} /></Alert>}
      </Stack>
    </Modal>
  )
}

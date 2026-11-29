import { useState } from 'react'
import { Button, Heading, HStack, Stack, Table, Text } from '@chakra-ui/react'
import { Plus } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import type { NodeProblemDetectorCustomMonitor, Platform } from '@/domain/platform/types'
import { changePlanWaitDescription } from '@/presentation/components/changePlanWait'
import { ConfirmDialog } from '@/presentation/components/ConfirmDialog'
import { StickyTableFrame } from '@/presentation/components/ConsolePrimitives'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { ResourceCard, ResourceCardField, ResponsiveDataView } from '@/presentation/components/ResponsiveDataView'
import { Alert } from '@/presentation/components/ui/alert'
import { useToast } from '@/presentation/components/toast/toastContext'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { CustomMonitorDialog } from './CustomMonitorDialog'
import { useKubernetesPlatform } from './KubernetesModuleProvider'
import { nodeProblemDetectorWanted } from './nodeProblemDetector'
import { CUSTOM_MONITOR_KIND_LABELS, CUSTOM_MONITOR_TARGET_LABELS, customMonitorConditionTypes, customMonitorsOf } from './nodeProblemDetectorRules'

interface NodeProblemDetectorCustomRulesProps {
  platform: Platform
  /** Why the rules cannot be changed now, shared with the detector's switch; null when they can. */
  blockedReason: string | null
  onChanged: () => void
}

type Editing = { kind: 'add' } | { kind: 'change'; name: string }

/**
 * The custom rules of a Kubernetes Platform's Node Problem Detector (platforms.md "Custom
 * Monitors"), in its section on the Configuration route: the desired spec's custom monitors, which
 * every reader of the Platform sees, and for a user who may change the Platform the actions to add,
 * change, and remove them. Each action writes the whole list over the spec generation the page
 * shows, so a rule someone saved in between is never dropped; the write is refused and the dialog
 * says to reload. Saving while the detector runs redeploys it without a Change Plan (pods roll, the
 * nodes keep running); while it is off, the rules are only kept. The confirmation is the approval,
 * so a policy that still holds the change sends the user to Change Plans with a toast. Rules
 * written outside Swallow (an edited ConfigMap) are not shown and are replaced by the next deploy.
 */
export function NodeProblemDetectorCustomRules({ platform, blockedReason, onChanged }: NodeProblemDetectorCustomRulesProps) {
  const kubernetes = useKubernetesPlatform()
  const { showToast } = useToast()
  const navigate = useNavigate()
  const { scopedHref } = useSiteScope()
  const [editing, setEditing] = useState<Editing | null>(null)
  // Remounts the rule dialog for each opening, so it starts from the rule it opened on.
  const [dialogKey, setDialogKey] = useState(0)
  // The rule the remove confirmation names; kept after it closes so its title does not change while
  // the dialog animates out.
  const [removal, setRemoval] = useState('')
  const [confirmingRemoval, setConfirmingRemoval] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [removeError, setRemoveError] = useState<DisplayedFailure | null>(null)

  const monitors = customMonitorsOf(platform.spec)
  const detectorWanted = nodeProblemDetectorWanted(platform.spec)
  const editable = blockedReason === null
  const edited = editing?.kind === 'change' ? monitors.find((monitor) => monitor.name === editing.name) ?? null : null
  const removed = monitors.find((monitor) => monitor.name === removal) ?? null
  const removedTypes = removed ? customMonitorConditionTypes(removed) : []

  const open = (next: Editing) => {
    setDialogKey((key) => key + 1)
    setEditing(next)
  }
  const confirmRemoval = (name: string) => {
    setRemoveError(null)
    setRemoval(name)
    setConfirmingRemoval(true)
  }
  const write = async (next: NodeProblemDetectorCustomMonitor[], done: string) => {
    const written = await kubernetes.setNodeProblemDetectorRules(platform.id, platform.generation, next)
    setEditing(null)
    setConfirmingRemoval(false)
    if (written.awaitingApproval) {
      showToast({ tone: 'warning', title: 'The custom rule change waits for approval', description: changePlanWaitDescription(written, 'apply it') })
      navigate(scopedHref('/change-plans'))
      return
    }
    showToast({
      tone: 'success',
      title: done,
      description: detectorWanted
        ? 'The Node Problem Detector is deployed again with the rules; this section shows the result when the workflow finishes.'
        : 'The rules are kept in the spec and run once the Node Problem Detector is turned on.',
    })
    onChanged()
  }
  const save = (monitor: NodeProblemDetectorCustomMonitor) => {
    const replaced = edited?.name
    const next = replaced === undefined
      ? [...monitors, monitor]
      : monitors.map((other) => (other.name === replaced ? monitor : other))
    return write(next, replaced === undefined ? `Custom rule ${monitor.name} added` : `Custom rule ${monitor.name} saved`)
  }
  const remove = async () => {
    if (!removed) return
    setRemoving(true)
    setRemoveError(null)
    try {
      await write(monitors.filter((monitor) => monitor.name !== removed.name), `Custom rule ${removed.name} removed`)
    } catch (caught) {
      setRemoveError(failureOf(caught, 'The rule was not removed.'))
    } finally {
      setRemoving(false)
    }
  }

  const actions = (monitor: NodeProblemDetectorCustomMonitor) => (
    <HStack gap="1" justify="flex-end">
      <Button size="xs" variant="plain" colorPalette="brand" onClick={() => open({ kind: 'change', name: monitor.name })} aria-label={`Change custom rule ${monitor.name}`}>Change</Button>
      <Button size="xs" variant="plain" colorPalette="red" onClick={() => confirmRemoval(monitor.name)} aria-label={`Remove custom rule ${monitor.name}`}>Remove</Button>
    </HStack>
  )
  const conditions = (monitor: NodeProblemDetectorCustomMonitor) => {
    const types = customMonitorConditionTypes(monitor)
    return types.length > 0 ? <Text as="span" className="sw-mono">{types.join(', ')}</Text> : <Text as="span" color="fg.muted">Events only</Text>
  }
  const scripts = (monitor: NodeProblemDetectorCustomMonitor) =>
    monitor.scripts && monitor.scripts.length > 0 ? <Text as="span" className="sw-mono">{monitor.scripts.map((script) => script.name).join(', ')}</Text> : '—'

  return (
    <Stack gap="3">
      <HStack justify="space-between" align="flex-start" gap="3" flexWrap="wrap">
        <Stack gap="1" flex="1" minW="16rem">
          <Heading as="h3" size="sm">Custom rules</Heading>
          <Text color="fg.muted" fontSize="sm">
            Checks written for this Platform that the detector runs next to its built-in ones, each setting node conditions of its own. Rules changed outside Swallow are
            replaced by the next deploy.
          </Text>
        </Stack>
        {editable && <Button size="sm" variant="outline" onClick={() => open({ kind: 'add' })}><Plus size={14} />Add rule</Button>}
      </HStack>
      {monitors.length === 0 ? (
        <Text color="fg.muted" fontSize="sm">No custom rules. The detector runs only its built-in checks.</Text>
      ) : (
        <ResponsiveDataView
          desktop={
            <StickyTableFrame>
              <Table.Root size="sm" aria-label="Custom rules">
                <Table.Header>
                  <Table.Row>
                    <Table.ColumnHeader>Rule</Table.ColumnHeader>
                    <Table.ColumnHeader>Kind</Table.ColumnHeader>
                    <Table.ColumnHeader>Runs on</Table.ColumnHeader>
                    <Table.ColumnHeader>Node conditions</Table.ColumnHeader>
                    <Table.ColumnHeader>Scripts</Table.ColumnHeader>
                    {editable && <Table.ColumnHeader aria-label="Actions" />}
                  </Table.Row>
                </Table.Header>
                <Table.Body>
                  {monitors.map((monitor) => (
                    <Table.Row key={monitor.name}>
                      <Table.Cell className="sw-mono">{monitor.name}</Table.Cell>
                      <Table.Cell>{CUSTOM_MONITOR_KIND_LABELS[monitor.kind]}</Table.Cell>
                      <Table.Cell>{CUSTOM_MONITOR_TARGET_LABELS[monitor.target ?? 'all']}</Table.Cell>
                      <Table.Cell>{conditions(monitor)}</Table.Cell>
                      <Table.Cell>{scripts(monitor)}</Table.Cell>
                      {editable && <Table.Cell textAlign="end">{actions(monitor)}</Table.Cell>}
                    </Table.Row>
                  ))}
                </Table.Body>
              </Table.Root>
            </StickyTableFrame>
          }
          mobile={
            <div className="sw-resource-card-list" aria-label="Custom rules">
              {monitors.map((monitor) => (
                <ResourceCard key={monitor.name} title={<Text as="span" className="sw-mono">{monitor.name}</Text>} actions={editable ? actions(monitor) : undefined}>
                  <ResourceCardField label="Kind">{CUSTOM_MONITOR_KIND_LABELS[monitor.kind]}</ResourceCardField>
                  <ResourceCardField label="Runs on">{CUSTOM_MONITOR_TARGET_LABELS[monitor.target ?? 'all']}</ResourceCardField>
                  <ResourceCardField label="Node conditions">{conditions(monitor)}</ResourceCardField>
                  <ResourceCardField label="Scripts">{scripts(monitor)}</ResourceCardField>
                </ResourceCard>
              ))}
            </div>
          }
        />
      )}

      {editing && (
        <CustomMonitorDialog
          key={dialogKey}
          open
          onClose={() => setEditing(null)}
          monitor={edited}
          others={monitors.filter((monitor) => monitor.name !== edited?.name)}
          detectorWanted={detectorWanted}
          onSave={save}
        />
      )}
      <ConfirmDialog
        open={confirmingRemoval && removed !== null}
        title={`Remove custom rule ${removal}`}
        confirmLabel="Remove"
        destructive
        busy={removing}
        onCancel={() => {
          if (removing) return
          setConfirmingRemoval(false)
          setRemoveError(null)
        }}
        onConfirm={() => void remove()}
      >
        <Stack gap="3">
          <Text>
            {detectorWanted
              ? `Swallow deploys the Node Problem Detector of ${platform.name} again without this rule and removes the node conditions it set${removedTypes.length > 0 ? ` (${removedTypes.join(', ')})` : ''}. Whatever acted on them no longer sees them. Nodes and workloads keep running.`
              : 'The rule is removed from the spec; the detector is off, so nothing changes on the nodes.'}
          </Text>
          {removeError && <Alert status="error" title="The rule was not removed"><FailureMessage failure={removeError} /></Alert>}
        </Stack>
      </ConfirmDialog>
    </Stack>
  )
}

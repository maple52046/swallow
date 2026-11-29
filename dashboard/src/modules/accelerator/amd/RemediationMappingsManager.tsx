import { useState } from 'react'
import { Button, Heading, HStack, Stack, Table, Text } from '@chakra-ui/react'
import { Plus } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import type { GPUOperatorRemediationMapping, Platform } from '@/domain/platform/types'
import { changePlanWaitDescription } from '@/presentation/components/changePlanWait'
import { ConfirmDialog } from '@/presentation/components/ConfirmDialog'
import { StickyTableFrame } from '@/presentation/components/ConsolePrimitives'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { ResourceCard, ResourceCardField, ResponsiveDataView } from '@/presentation/components/ResponsiveDataView'
import { Alert } from '@/presentation/components/ui/alert'
import { useToast } from '@/presentation/components/toast/toastContext'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { useAMDPlatform } from './AMDModuleProvider'
import { RemediationMappingDialog } from './RemediationMappingDialog'
import {
  BUILT_IN_REMEDIATION_CONDITIONS,
  remediationMappingsOf,
  remediationPolicyLabel,
  remediationRebootLabel,
  remediationTestLabel,
} from './remediationMappings'

interface RemediationMappingsManagerProps {
  platform: Platform
  /** Some member runs from RAM, so the operator never reboots a node. */
  runsFromRAM: boolean
  /** The spec leaves Auto Node Remediation on; it then runs while the Node Problem Detector does. */
  remediationAllowed: boolean
  /** The user may change the Platform and no change is running. */
  editable: boolean
  onChanged: () => void
}

type Editing = { kind: 'add' } | { kind: 'change'; condition: string }

/**
 * The remediation mappings of a Kubernetes Platform's GPU Operator (platforms.md "Remediation
 * Mappings"), in its section on the Configuration route: the desired spec's mappings, which every
 * reader of the Platform sees, the built-in mappings they leave in place, and for a user who may
 * change the Platform the actions to add, change, and remove them. Each action writes the whole
 * list over the spec generation the page shows, so a mapping someone saved in between is never
 * dropped. While Auto Node Remediation runs, a change is a destructive Change Plan: the dialog or
 * confirmation names that and approves it (`approve=true`), and a policy that still holds it sends
 * the user to Change Plans with a toast; otherwise only the spec changes.
 */
export function RemediationMappingsManager({ platform, runsFromRAM, remediationAllowed, editable, onChanged }: RemediationMappingsManagerProps) {
  const amd = useAMDPlatform()
  const { showToast } = useToast()
  const navigate = useNavigate()
  const { scopedHref } = useSiteScope()
  const [editing, setEditing] = useState<Editing | null>(null)
  // Remounts the mapping dialog for each opening, so it starts from the mapping it opened on.
  const [dialogKey, setDialogKey] = useState(0)
  // The condition the remove confirmation names; kept after it closes so its title does not change
  // while the dialog animates out.
  const [removal, setRemoval] = useState('')
  const [confirmingRemoval, setConfirmingRemoval] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [removeError, setRemoveError] = useState<DisplayedFailure | null>(null)

  const mappings = remediationMappingsOf(platform.spec)
  const edited = editing?.kind === 'change' ? mappings.find((mapping) => mapping.nodeCondition === editing.condition) ?? null : null
  const removed = mappings.find((mapping) => mapping.nodeCondition === removal) ?? null
  const builtIns = BUILT_IN_REMEDIATION_CONDITIONS.filter((condition) => !mappings.some((mapping) => mapping.nodeCondition === condition))

  const open = (next: Editing) => {
    setDialogKey((key) => key + 1)
    setEditing(next)
  }
  const confirmRemoval = (condition: string) => {
    setRemoveError(null)
    setRemoval(condition)
    setConfirmingRemoval(true)
  }
  const write = async (next: GPUOperatorRemediationMapping[], done: string) => {
    const written = await amd.setRemediationMappings(platform.id, platform.generation, next)
    setEditing(null)
    setConfirmingRemoval(false)
    if (written.awaitingApproval) {
      showToast({ tone: 'warning', title: 'The remediation mapping change waits for approval', description: changePlanWaitDescription(written, 'apply it') })
      navigate(scopedHref('/change-plans'))
      return
    }
    showToast({
      tone: 'success',
      title: done,
      description: written.planId
        ? 'The GPU Operator is configured again with the mappings; this section shows the result when the workflow finishes.'
        : 'The mappings are kept in the spec and take effect once Auto Node Remediation runs.',
    })
    onChanged()
  }
  const save = (mapping: GPUOperatorRemediationMapping) => {
    const replaced = edited?.nodeCondition
    const next = replaced === undefined
      ? [...mappings, mapping]
      : mappings.map((other) => (other.nodeCondition === replaced ? mapping : other))
    return write(next, `Remediation mapping of ${mapping.nodeCondition} ${replaced === undefined ? 'added' : 'saved'}`)
  }
  const remove = async () => {
    if (!removed) return
    setRemoving(true)
    setRemoveError(null)
    try {
      await write(mappings.filter((mapping) => mapping.nodeCondition !== removed.nodeCondition), `Remediation mapping of ${removed.nodeCondition} removed`)
    } catch (caught) {
      setRemoveError(failureOf(caught, 'The mapping was not removed.'))
    } finally {
      setRemoving(false)
    }
  }

  const actions = (mapping: GPUOperatorRemediationMapping) => (
    <HStack gap="1" justify="flex-end">
      <Button size="xs" variant="plain" colorPalette="brand" onClick={() => open({ kind: 'change', condition: mapping.nodeCondition })} aria-label={`Change the mapping of ${mapping.nodeCondition}`}>Change</Button>
      <Button size="xs" variant="plain" colorPalette="red" onClick={() => confirmRemoval(mapping.nodeCondition)} aria-label={`Remove the mapping of ${mapping.nodeCondition}`}>Remove</Button>
    </HStack>
  )
  const physical = (mapping: GPUOperatorRemediationMapping) => (mapping.physicalActionNeeded ? 'Waits for a person' : 'No')
  const message = (mapping: GPUOperatorRemediationMapping) => mapping.notifyRemediationMessage || '—'
  const builtInRemoval = removed !== null && (BUILT_IN_REMEDIATION_CONDITIONS as readonly string[]).includes(removed.nodeCondition)

  return (
    <Stack gap="3">
      <HStack justify="space-between" align="flex-start" gap="3" flexWrap="wrap">
        <Stack gap="1" flex="1" minW="16rem">
          <Heading as="h3" size="sm">Remediation mappings</Heading>
          <Text color="fg.muted" fontSize="sm">
            How Auto Node Remediation repairs a node for each condition.
            {builtIns.length > 0 ? ` Built-in mappings cover ${builtIns.join(', ')}: reboot, at most 3 runs per 15m, and an RVS gst_single test.` : ''}
            {remediationAllowed ? '' : ' Auto Node Remediation is off, so these take effect once it is turned on.'}
          </Text>
        </Stack>
        {editable && <Button size="sm" variant="outline" onClick={() => open({ kind: 'add' })}><Plus size={14} />Add mapping</Button>}
      </HStack>
      {mappings.length === 0 ? (
        <Text color="fg.muted" fontSize="sm">No mappings of this Platform’s own. Only the built-in mappings apply.</Text>
      ) : (
        <ResponsiveDataView
          desktop={
            <StickyTableFrame>
              <Table.Root size="sm" aria-label="Remediation mappings">
                <Table.Header>
                  <Table.Row>
                    <Table.ColumnHeader>Node condition</Table.ColumnHeader>
                    <Table.ColumnHeader>Reboot</Table.ColumnHeader>
                    <Table.ColumnHeader>Physical action</Table.ColumnHeader>
                    <Table.ColumnHeader>Recovery policy</Table.ColumnHeader>
                    <Table.ColumnHeader>Test</Table.ColumnHeader>
                    <Table.ColumnHeader>Message</Table.ColumnHeader>
                    {editable && <Table.ColumnHeader aria-label="Actions" />}
                  </Table.Row>
                </Table.Header>
                <Table.Body>
                  {mappings.map((mapping) => (
                    <Table.Row key={mapping.nodeCondition}>
                      <Table.Cell className="sw-mono">{mapping.nodeCondition}</Table.Cell>
                      <Table.Cell>{remediationRebootLabel(mapping, runsFromRAM)}</Table.Cell>
                      <Table.Cell>{physical(mapping)}</Table.Cell>
                      <Table.Cell>{remediationPolicyLabel(mapping)}</Table.Cell>
                      <Table.Cell>{remediationTestLabel(mapping)}</Table.Cell>
                      <Table.Cell maxW="18rem"><Text as="span" lineClamp={2}>{message(mapping)}</Text></Table.Cell>
                      {editable && <Table.Cell textAlign="end">{actions(mapping)}</Table.Cell>}
                    </Table.Row>
                  ))}
                </Table.Body>
              </Table.Root>
            </StickyTableFrame>
          }
          mobile={
            <div className="sw-resource-card-list" aria-label="Remediation mappings">
              {mappings.map((mapping) => (
                <ResourceCard key={mapping.nodeCondition} title={<Text as="span" className="sw-mono">{mapping.nodeCondition}</Text>} actions={editable ? actions(mapping) : undefined}>
                  <ResourceCardField label="Reboot">{remediationRebootLabel(mapping, runsFromRAM)}</ResourceCardField>
                  <ResourceCardField label="Physical action">{physical(mapping)}</ResourceCardField>
                  <ResourceCardField label="Recovery policy">{remediationPolicyLabel(mapping)}</ResourceCardField>
                  <ResourceCardField label="Test">{remediationTestLabel(mapping)}</ResourceCardField>
                  <ResourceCardField label="Message">{message(mapping)}</ResourceCardField>
                </ResourceCard>
              ))}
            </div>
          }
        />
      )}

      {editing && (
        <RemediationMappingDialog
          key={dialogKey}
          open
          onClose={() => setEditing(null)}
          mapping={edited}
          others={mappings.filter((mapping) => mapping.nodeCondition !== edited?.nodeCondition)}
          runsFromRAM={runsFromRAM}
          remediationAllowed={remediationAllowed}
          onSave={save}
        />
      )}
      <ConfirmDialog
        open={confirmingRemoval && removed !== null}
        title={`Remove the mapping of ${removal}`}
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
            {builtInRemoval
              ? `${removal} goes back to its built-in mapping.`
              : `The operator no longer repairs nodes on which ${removal} turns True.`}
            {remediationAllowed
              ? ' While Auto Node Remediation runs, this is a Change Plan that removing approves, and the GPU Operator is configured again.'
              : ' Auto Node Remediation is off, so only the spec changes.'}
          </Text>
          {removeError && <Alert status="error" title="The mapping was not removed"><FailureMessage failure={removeError} /></Alert>}
        </Stack>
      </ConfirmDialog>
    </Stack>
  )
}

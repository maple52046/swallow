import { useState } from 'react'
import { Box, Button, Link, List, Stack, Text } from '@chakra-ui/react'
import { Link as RouterLink } from 'react-router-dom'
import type { ProvisioningAxis } from '@/domain/server/types'
import { failureOf, failureText } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { useApp } from '@/di/AppProvider'
import { useToast } from '@/presentation/components/toast/toastContext'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { useServerActiveOperations } from '@/presentation/hooks/useServerActiveOperations'
import { useViewWorkflowToastAction } from '@/presentation/hooks/useViewWorkflowToastAction'

/**
 * Presents a provider-lifecycle failure (`failed` / `broken` / `rescue`) on the Server detail page
 * with everything a user needs to act, rather than a coarse state label:
 *
 * - the provisioner's own machine-level reason (e.g. "Failed to erase disks."), which is otherwise
 *   only buried in the provider event log;
 * - state- and reason-specific guidance (a failed disk erase is recovered without wiping);
 * - the durable Operations still active on this Server, which block a new recovery with a 409 —
 *   the trap where a parked failed Release keeps the user from recovering. Each links to its
 *   Workflow, because when the blocking work is the deployment that failed here, retrying its
 *   failed Step returns this Server to Ready and redeploys it without stopping the rest of that
 *   work (for example the other Servers of a platform deployment). A Server whose layout needs a
 *   new inspection (`inspectionRequired`) is the exception: the retry ends the Step instead, so
 *   the guidance says that rather than promising a redeploy; and
 * - a single Recover action that has the backend cancel those blocking Operations when present
 *   (decision 061): the Recover is accepted at once and starts after they end, so the user is
 *   neither left to cancel by hand nor kept waiting here. It stops the whole Operation, so it is
 *   the choice for abandoning that work, not for redeploying this Server. Its success toast links
 *   to the accepted Recover Workflow.
 */
export function ProviderFailureAlert({
  serverId,
  siteId,
  provisioning,
  onRecoverStarted,
}: {
  serverId: string
  /** The Server's Site, which scopes the success toast's link to the accepted Recover Workflow. */
  siteId: string
  provisioning: ProvisioningAxis
  /** Called after a recovery is accepted so the detail page can follow the Server in place. */
  onRecoverStarted: () => void
}) {
  const { provisioning: repo } = useApp()
  const { showToast } = useToast()
  const { scopedHref } = useSiteScope()
  const viewWorkflow = useViewWorkflowToastAction()
  const { activeOperations, refresh } = useServerActiveOperations([serverId])
  const [busy, setBusy] = useState(false)

  const blocking = activeOperations.length > 0
  const { status, title, guidance } = describeFailure(provisioning)
  const reason = provisioning.errorDescription?.trim()
  const locked = provisioning.locked

  const recover = async () => {
    setBusy(true)
    try {
      // A parked Operation (for example a failed Release) keeps this Server "busy", so the backend
      // rejects a new recovery with 409. Asking the backend to cancel it (decision 061) accepts the
      // Recover at once; it starts after the canceled work ends, so nothing here waits for that.
      const accepted = await repo.createRecoverOperation({ serverIds: [serverId], cancelActiveWorkflows: blocking || undefined })
      showToast({
        tone: 'success',
        title: 'Recover started',
        description: blocking
          ? 'The Server returns to Ready after the blocking Workflows end.'
          : 'The Server will return to Ready.',
        ...viewWorkflow(accepted.operationId, siteId),
      })
      onRecoverStarted()
    } catch (error) {
      showToast({ tone: 'error', title: 'Recovery could not start', description: failureText(failureOf(error, 'Try again in a moment.')) })
      void refresh()
    } finally {
      setBusy(false)
    }
  }

  return (
    <Alert status={status} title={title}>
      <Stack gap="2">
        {reason && (
          <Text>
            <strong>Provider reason:</strong> {reason}
          </Text>
        )}
        <Text>{guidance}</Text>
        {blocking && (
          <Box>
            <Text>
              {activeOperations.length === 1
                ? 'One Workflow blocks recovery:'
                : `${activeOperations.length} Workflows block recovery:`}
            </Text>
            <List.Root aria-label="Workflows blocking recovery">
              {activeOperations.map((operation) => (
                <List.Item key={operation.id}>
                  <Link asChild colorPalette="brand" fontWeight="medium">
                    <RouterLink to={scopedHref(`/workflows/${operation.id}`)}>{operation.intent}</RouterLink>
                  </Link>{' '}
                  — {operation.status}
                </List.Item>
              ))}
            </List.Root>
            <Text mt="2">
              {/* A retry of a disk deployment onto a layout that needs a new inspection is refused
                  before Recover, so promising a redeploy there would send the user in a loop. */}
              {provisioning.inspectionRequired
                ? 'Retry won’t redeploy a Server that needs inspection. Recover cancels each blocking Workflow in full.'
                : 'Retry the failed deployment to redeploy this Server and keep other work. Recover cancels each blocking Workflow in full.'}
            </Text>
          </Box>
        )}
        {locked && <Text>Unlock the Server to recover it.</Text>}
        <Box>
          <Button colorPalette="brand" size="sm" loading={busy} disabled={locked} onClick={recover}>
            {blocking ? 'Cancel and recover' : 'Recover'}
          </Button>
        </Box>
      </Stack>
    </Alert>
  )
}

/**
 * Chooses the alert tone, title, and guidance for a provider-lifecycle failure. A failed disk
 * erase gets specific guidance because Recover returns the Server to Ready without wiping,
 * which the user cannot infer from "Failed to erase disks." alone.
 */
function describeFailure(provisioning: ProvisioningAxis): {
  status: 'error' | 'warning' | 'info'
  title: string
  guidance: string
} {
  if (provisioning.state === 'rescue') {
    return {
      status: 'info',
      title: 'Server is in rescue mode',
      guidance:
        'Exit rescue to restore the previous state, or Recover to return to Ready.',
    }
  }
  if (provisioning.state === 'broken') {
    return {
      status: 'warning',
      title: 'Server is Broken',
      guidance:
        'Recover or Release to return the Server to Ready.',
    }
  }
  const eraseFailure = /eras/i.test(provisioning.errorDescription ?? '') || /eras/i.test(provisioning.providerState)
  return {
    status: 'error',
    title: 'Server action failed',
    guidance: eraseFailure
      ? 'Disk erasure failed. Recover returns the Server to Ready without wiping its disks.'
      : 'Recover returns the Server to Ready. Mark fixed only applies to a Broken Server.',
  }
}

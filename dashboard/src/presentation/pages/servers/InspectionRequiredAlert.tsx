import { useState } from 'react'
import { Box, Button, Stack, Text } from '@chakra-ui/react'
import type { ProvisionerCapabilities, Server } from '@/domain/server/types'
import { failureOf, failureText } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { useApp } from '@/di/AppProvider'
import { useToast } from '@/presentation/components/toast/toastContext'
import { serverActionAvailability } from './serverActions'

/**
 * Tells the user on the Server detail page that a disk deployment is refused until the Server is
 * inspected again (`provisioning.inspectionRequired`, servers-list.md), and offers that inspection in
 * place. The typical cause is a UEFI Server whose provisioner storage layout was built while it booted
 * BIOS: every disk deployment would fail while partitioning, so swallow refuses it up front instead.
 *
 * The explanation is the swallow-authored `inspectionRequiredReason`, never provider text. Inspect runs
 * the same action and lock gate as the Take-action menu; the backend still applies its own inspection
 * policy (for example a deployed Server must be released first) and that refusal is shown as a toast.
 * While an inspection already runs, the action is replaced by a note, because the flag clears only when
 * the inspection finishes. The action hides when the provisioner cannot inspect hardware. The warning
 * tone is backed by the title text, never colour alone.
 */
export function InspectionRequiredAlert({
  server,
  capabilities,
  onInspectStarted,
}: {
  server: Server
  /** Live provisioner capabilities; the Inspect action needs `hardwareValidation`. */
  capabilities: ProvisionerCapabilities | null
  /** Called after the inspection is accepted so the detail page can follow the Server in place. */
  onInspectStarted: () => void
}) {
  const { servers } = useApp()
  const { showToast } = useToast()
  const [busy, setBusy] = useState(false)
  const provisioning = server.status.provisioning
  if (!provisioning?.inspectionRequired) return null

  const inspecting = provisioning.state === 'inspecting'
  const canInspect = Boolean(capabilities?.hardwareValidation) && !inspecting
  const { disabledReason } = serverActionAvailability('inspect', [server])
  const reason =
    provisioning.inspectionRequiredReason?.trim() ||
    'The current storage layout cannot support disk deployment.'

  const inspect = async () => {
    setBusy(true)
    try {
      await servers.runServerAction(server.id, 'inspect')
      showToast({
        tone: 'success',
        title: 'Inspection started',
        description: 'Disk deployment is available when inspection finishes.',
      })
      onInspectStarted()
    } catch (error) {
      showToast({
        tone: 'error',
        title: 'Inspection could not start',
        description: failureText(failureOf(error, 'Try again in a moment.')),
      })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Alert status="warning" title="Disk deployment requires inspection">
      <Stack gap="2">
        <Text>{reason}</Text>
        <Text>
          RAM deployment is still available.
        </Text>
        {inspecting && <Text>Inspection in progress.</Text>}
        {canInspect && (
          <Box>
            <Button colorPalette="brand" size="sm" loading={busy} disabled={Boolean(disabledReason)} onClick={inspect}>
              Inspect hardware
            </Button>
            {disabledReason && (
              <Text mt="1" fontSize="sm" color="fg.muted">
                {disabledReason}
              </Text>
            )}
          </Box>
        )}
      </Stack>
    </Alert>
  )
}

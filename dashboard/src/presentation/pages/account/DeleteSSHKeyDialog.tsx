import { useState } from 'react'
import { Button, Stack, Text } from '@chakra-ui/react'
import { useApp } from '@/di/AppProvider'
import type { SSHKey } from '@/domain/access/types'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Modal } from '@/presentation/components/ui/modal'

interface DeleteSSHKeyDialogProps {
  /** The Access Key being deleted; the Deployment Key is never offered here. */
  sshKey: SSHKey
  onClose: () => void
  /** Called after the key is deleted, with the toast title to show. */
  onDeleted: (title: string) => void
}

/**
 * Confirms deleting one of the signed-in user's Access Keys.
 *
 * Deletion revokes Directory-based sign-in and removes the key from any provisioner that registered
 * it for future deployments. Copies in existing Servers' authorized_keys are not removed.
 * A backend refusal keeps the dialog open with the reason.
 */
export function DeleteSSHKeyDialog({ sshKey, onClose, onDeleted }: DeleteSSHKeyDialogProps) {
  const { sshKeys } = useApp()
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<DisplayedFailure | null>(null)

  const close = () => {
    if (!submitting) onClose()
  }

  const submit = async () => {
    if (submitting) return
    setSubmitting(true)
    setError(null)
    try {
      await sshKeys.deleteAccessKey(sshKey.id)
      onDeleted('SSH key deleted')
    } catch (caught) {
      setError(failureOf(caught, 'The key could not be deleted.'))
      setSubmitting(false)
    }
  }

  return (
    <Modal
      open
      onClose={close}
      role="alertdialog"
      closeOnInteractOutside={!submitting}
      title={`Delete ${sshKey.spec.name}`}
      footer={
        <>
          <Button variant="ghost" onClick={close} disabled={submitting}>
            Cancel
          </Button>
          <Button colorPalette="red" onClick={() => void submit()} loading={submitting}>
            Delete key
          </Button>
        </>
      }
    >
      <Stack gap="4">
        {error && (
          <Alert status="error" title="Key could not be deleted">
            <FailureMessage failure={error} />
          </Alert>
        )}
        <Text>
          Deleting <strong>{sshKey.spec.name}</strong> ({sshKey.spec.fingerprint}) removes it from future deployments and Directory sign-in.
        </Text>
        <Alert status="warning" title="Installed copies still work">
          Remove the key from affected Servers&apos; authorized_keys files or redeploy those Servers.
        </Alert>
      </Stack>
    </Modal>
  )
}

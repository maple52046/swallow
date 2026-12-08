import { useEffect, useState } from 'react'
import { Field, Spinner, Stack, Text } from '@chakra-ui/react'
import type { ProvisioningRepository } from '@/application/ports/ProvisioningRepository'
import type { ServerRepository } from '@/application/ports/ServerRepository'
import type { DeployTarget } from '@/domain/provisioning/types'
import { serverDisplayName, type Server } from '@/domain/server/types'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Checkbox } from '@/presentation/components/ui/checkbox'
import { Modal } from '@/presentation/components/ui/modal'
import { Select } from '@/presentation/components/ui/select'
import { Button } from '@chakra-ui/react'
import { DeployTargetField } from './DeployTargetField'
import type { OSImageCatalogRow } from '@/application/usecases/provisioning/loadOSImageCatalog'

/** Normalizes a provider subarchitecture suffix (e.g. "amd64/generic") for identity comparison. */
function primaryArchitecture(architecture: string): string {
  return architecture.split('/', 1)[0]
}

/**
 * Starts a target-specific image deployment test on a user-selected ready Server. The durable
 * backend still records canonical verification evidence; this presentation describes the concrete
 * user-visible behavior: deploy in Disk or RAM mode, confirm SSH access, then return the Server.
 */
export function TestImageDeploymentDialog({
  image,
  initialTarget = 'disk',
  provisioning,
  servers,
  onClose,
  onLaunched,
}: {
  image: OSImageCatalogRow
  initialTarget?: DeployTarget
  provisioning: ProvisioningRepository
  servers: ServerRepository
  onClose: () => void
  /** Called after the deployment-test Workflow is accepted, with a toast title to show. */
  onLaunched: (title: string) => void
}) {
  const [target, setTarget] = useState<DeployTarget>(initialTarget)
  const [candidates, setCandidates] = useState<Server[]>([])
  const [serverId, setServerId] = useState('')
  // Starts true because the dialog opens straight into the fetch below; the effect only flips it
  // off (in the async callbacks), so no synchronous setState runs inside the effect body.
  const [loadingServers, setLoadingServers] = useState(true)
  const [loadError, setLoadError] = useState<DisplayedFailure | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<DisplayedFailure | null>(null)
  // Default false: a verification borrows the Server and returns it to the ready pool when done.
  // When kept, the Server is left deployed (on success) for the user to use or inspect.
  const [keepServer, setKeepServer] = useState(false)

  useEffect(() => {
    let cancelled = false
    servers
      .listServers({ integrationId: image.integrationId, provisioningState: 'ready', pageSize: 200 })
      .then((page) => {
        if (cancelled) return
        // Only a Server of the image's architecture can prove it; the backend enforces this too.
        const matches = page.items.filter(
          (server) => primaryArchitecture(server.status.architecture) === primaryArchitecture(image.architecture),
        )
        setCandidates(matches)
        setServerId(matches[0]?.id ?? '')
        setLoadingServers(false)
      })
      .catch((caught: unknown) => {
        if (cancelled) return
        setLoadError(failureOf(caught, 'Could not load ready Servers.'))
        setLoadingServers(false)
      })
    return () => {
      cancelled = true
    }
  }, [image.integrationId, image.architecture, servers])

  const close = () => {
    if (!submitting) onClose()
  }

  const submit = async () => {
    if (!serverId || submitting) return
    setSubmitting(true)
    setError(null)
    try {
      await provisioning.createImageVerification({
        integrationId: image.integrationId,
        imageId: image.id,
        architecture: image.architecture,
        deployTarget: target,
        serverId,
        keepServer,
      })
      onLaunched(
        keepServer
          ? `Testing ${image.status.name || image.id} — the Server will stay deployed when done`
          : `Testing ${image.status.name || image.id} — the Server will auto-return to Ready when done`,
      )
    } catch (caught) {
      setError(failureOf(caught, 'The deployment test could not be started.'))
      setSubmitting(false)
    }
  }

  const noReadyServers = !loadingServers && !loadError && candidates.length === 0

  return (
    <Modal
      open
      onClose={close}
      closeOnInteractOutside={!submitting}
      title="Test image deployment"
      description={`Deploy ${image.status.name || image.id} (${image.architecture}) on a ready Server and check SSH login.`}
      footer={
        <>
          <Button variant="ghost" onClick={close} disabled={submitting}>
            Cancel
          </Button>
          <Button
            colorPalette="brand"
            onClick={() => void submit()}
            loading={submitting}
            disabled={submitting || loadingServers || !serverId}
          >
            Start test
          </Button>
        </>
      }
    >
      <Stack gap="4">
        {error && (
          <Alert status="error" title="Could not start test">
            <FailureMessage failure={error} />
          </Alert>
        )}
        {loadError && (
          <Alert status="error" title="Could not load ready Servers">
            <FailureMessage failure={loadError} />
          </Alert>
        )}
        <DeployTargetField
          value={target}
          onChange={setTarget}
          label="Deploy mode"
          helperText="Disk and RAM require separate tests."
        />
        <Field.Root required>
          <Field.Label>Ready Server</Field.Label>
          {loadingServers ? (
            <Spinner size="sm" aria-label="Loading ready Servers" />
          ) : (
            <Select
              value={serverId}
              onChange={setServerId}
              aria-label="Ready Server"
              placeholder={noReadyServers ? 'No matching Servers' : 'Select a Server'}
              disabled={noReadyServers}
              options={candidates.map((server) => ({
                value: server.id,
                label: `${serverDisplayName(server)} (${server.status.architecture})`,
              }))}
            />
          )}
          <Field.HelperText>
            Only ready {primaryArchitecture(image.architecture)} Servers are eligible.
          </Field.HelperText>
        </Field.Root>
        {noReadyServers && (
          <Alert status="warning" title="No ready Server available">
            Release or add a Server of this architecture in the same Integration.
          </Alert>
        )}
        <Stack gap="1">
          <Checkbox id="verify-keep-server" checked={keepServer} disabled={submitting} onCheckedChange={setKeepServer}>
            Keep Server deployed
          </Checkbox>
          <Text fontSize="sm" color="fg.muted">
            After success, the Server {keepServer ? 'stays deployed until you release it' : 'returns to Ready'}; after failure, recover it manually.
          </Text>
        </Stack>
        <Text fontSize="sm" color="fg.muted">
          Passing does not certify Platform compatibility or security. The Server is unavailable during the test, which can take several minutes.
        </Text>
      </Stack>
    </Modal>
  )
}

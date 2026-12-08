import { useRef, useState } from 'react'
import { Button, Field, HStack, Link, List, Stack, Text } from '@chakra-ui/react'
import { Link as RouterLink } from 'react-router-dom'
import { useApp } from '@/di/AppProvider'
import type { BootISO } from '@/domain/provisioning/types'
import { serverDisplayName, type Server, type ServerBootMedia } from '@/domain/server/types'
import { BootMediaApplyProgress } from '@/presentation/components/serverSummary/BootMediaApplyProgress'
import { bootMediaTargetLabel, bootOverrideLabel, shownBootMediaMethod } from '@/presentation/components/serverSummary/bootMediaLabels'
import { useToast } from '@/presentation/components/toast/toastContext'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, failureText, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Modal } from '@/presentation/components/ui/modal'
import { Select } from '@/presentation/components/ui/select'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { useAsyncData, type AsyncData } from '@/presentation/hooks/useAsyncData'

/**
 * What the dialog does:
 * - `enable` turns Boot Media on with a chosen Boot ISO;
 * - `change` switches an enabled Server to another Boot ISO;
 * - `reapply` mounts the current Boot ISO again (after a BMC lost it);
 * - `disable` stops Boot Media and asks the BMC to reset.
 *
 * The first three are the same API preflight with an `isoId`.
 */
export type ServerBootMediaDialogMode = 'enable' | 'change' | 'reapply' | 'disable'

interface ServerBootMediaDialogProps {
  server: Server
  bootMedia: ServerBootMedia
  mode: ServerBootMediaDialogMode
  onClose: () => void
  /** Called after the setting changed, so the caller re-reads Boot Media. */
  onChanged: () => void
  /**
   * Called when an enable preflight is sent and when its request ends (either way), so the caller
   * polls Boot Media for the preflight's progress in between and passes it back as `bootMedia`.
   */
  onApplyStarted?: () => void
  onApplySettled?: () => void
}

const TITLES: Record<ServerBootMediaDialogMode, string> = {
  enable: 'Enable Boot Media',
  change: 'Change Boot ISO',
  reapply: 'Re-apply Boot Media',
  disable: 'Disable Boot Media',
}

const SUBMIT_LABELS: Record<ServerBootMediaDialogMode, string> = {
  enable: 'Enable',
  change: 'Switch ISO',
  reapply: 'Re-apply',
  disable: 'Disable',
}

/**
 * Enables, switches, re-applies, or disables Boot Media on one Server from the Server Summary
 * (decision 047).
 *
 * Applying is a preflight run by the API against the real target of the Server's method. For
 * `redfish` it probes the BMC, mounts the chosen Boot ISO, waits three minutes for the mount to
 * settle, directs the next boots at it, reads both back, and saves only when that worked — about
 * five minutes. For `libvirt` (decision 055) it probes the virtual machine's Hypervisor, uploads
 * the Boot ISO to its storage pool, puts it on the domain's CD-ROM first in the boot order, and
 * reads it back — no settle, and no Boot Media base URL needed. While it runs the dialog shows its
 * real progress (`bootMedia.apply`, which the caller polls) and may be closed: the request
 * continues, the Boot media block keeps showing the progress, and the outcome still arrives as a
 * toast, a failure included. A refusal while the dialog is open is shown inline with the BMC's or
 * Hypervisor's own explanation. Nothing reboots the Server: the next inspection or OS deployment
 * powers it on through the provisioner, after re-applying Boot Media.
 *
 * The Boot ISO choice offers only ISOs built for this Server's own provisioner (the API refuses
 * others), read when the dialog opens; with none, the dialog links to the Boot ISOs tab instead of
 * offering an empty list. Re-apply needs no choice unless the current ISO is gone or unavailable,
 * in which case it asks for one like Change does. Disabling always saves; whether the BMC or
 * Hypervisor could also eject the ISO and clear the boot direction is reported in a toast. A locked
 * Server explains why and disables every write, matching the API.
 */
export function ServerBootMediaDialog({ server, bootMedia, mode, onClose, onChanged, onApplyStarted, onApplySettled }: ServerBootMediaDialogProps) {
  const { servers, provisioning } = useApp()
  const { showToast } = useToast()
  const { scopedHref } = useSiteScope()
  const current = bootMedia.image
  const choosing = mode === 'enable' || mode === 'change' || (mode === 'reapply' && !current?.available)
  const isos = useAsyncData(
    async () => (choosing ? (await provisioning.listBootISOs({ integrationId: server.status.source.integrationId })).items : []),
    [provisioning, server.status.source.integrationId, choosing],
  )
  const [chosenId, setChosenId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<DisplayedFailure | null>(null)
  const [requestedAt, setRequestedAt] = useState<number | undefined>(undefined)
  // Set when the user closes the dialog while a preflight runs, so its outcome becomes a toast.
  const closedWhileBusy = useRef(false)
  const name = serverDisplayName(server)
  const locked = server.status.provisioning?.locked ?? false
  const disabling = mode === 'disable'
  const libvirt = shownBootMediaMethod(bootMedia) === 'libvirt'
  const target = bootMediaTargetLabel(shownBootMediaMethod(bootMedia))
  const options = isos.status === 'ready' ? isos.data : []
  // The selection defaults to the current Boot ISO, else the only one offered; an explicit choice wins.
  const defaultId = options.some((iso) => iso.id === current?.id) ? current?.id ?? '' : options.length === 1 ? options[0].id : ''
  const selectedId = choosing ? chosenId || defaultId : current?.id ?? ''
  const selected: Pick<BootISO, 'id' | 'name' | 'url'> | undefined = choosing
    ? options.find((iso) => iso.id === selectedId)
    : current ?? undefined
  const unchanged = mode === 'change' && selectedId === current?.id
  const canSubmit = !busy && !locked && (disabling || (Boolean(selected) && !unchanged))

  // A preflight takes minutes and reports its progress, so the dialog may be closed while it runs;
  // a disable is short and shows no progress, so it keeps the dialog until it answers.
  const closable = !busy || !disabling
  const close = () => {
    if (!closable) return
    if (busy) closedWhileBusy.current = true
    onClose()
  }

  const submit = async () => {
    if (!canSubmit) return
    setBusy(true)
    setError(null)
    if (!disabling) {
      setRequestedAt(Date.now())
      onApplyStarted?.()
    }
    try {
      const result = await servers.setBootMedia(server.id, !disabling, disabling ? undefined : selected?.id)
      if (!disabling) {
        const persistence = bootOverrideLabel(result.setting?.bootOverride)
        const iso = result.image?.name || selected?.name || 'the Boot ISO'
        const booting = libvirt ? 'The virtual machine' : 'The BMC'
        showToast({
          tone: 'success',
          title: mode === 'change' ? `${name} now boots ${iso}` : `Boot Media ${mode === 'reapply' ? 're-applied' : 'enabled'} on ${name}`,
          description: persistence ? `${booting} boots ${iso} first on ${persistence}.` : `${booting} boots ${iso} first.`,
        })
      } else if (result.reverted) {
        showToast({
          tone: 'success',
          title: `Boot Media disabled on ${name}`,
          description: libvirt ? 'The hypervisor ejected the CD-ROM and removed it from the boot order.' : 'The BMC ejected the ISO and stopped booting it first.',
        })
      } else {
        showToast({
          tone: 'warning',
          title: `Boot Media disabled on ${name}`,
          description: `Inspections and OS deployments no longer apply it, but the ${target} was not reset: ${result.revertError ?? 'it did not answer.'}`,
        })
      }
      onChanged()
      if (!closedWhileBusy.current) onClose()
    } catch (caught) {
      const failure = failureOf(caught, `The ${target} could not be reached.`)
      if (closedWhileBusy.current) {
        showToast({ tone: 'error', title: `Boot Media was not applied on ${name}`, description: failureText(failure) })
        onChanged()
      } else {
        setError(failure)
      }
    } finally {
      setBusy(false)
      if (!disabling) onApplySettled?.()
    }
  }

  return (
    <Modal
      open
      onClose={close}
      closeOnInteractOutside={closable}
      title={TITLES[mode]}
      description={
        disabling
          ? `Stop booting ${name} from its Boot ISO.`
          : libvirt
            ? `Boot ${name} from an iPXE Boot ISO using its virtual CD-ROM.`
            : `Boot ${name} from an iPXE Boot ISO using its BMC.`
      }
      onSubmit={(event) => {
        event.preventDefault()
        void submit()
      }}
      footer={
        <HStack gap="2">
          <Button variant="ghost" onClick={close} disabled={!closable}>
            {busy ? 'Continue in background' : 'Cancel'}
          </Button>
          <Button
            type="submit"
            colorPalette={disabling ? 'red' : 'brand'}
            loading={busy}
            loadingText={disabling ? 'Disabling…' : `Applying through the ${target}…`}
            disabled={!canSubmit}
          >
            {SUBMIT_LABELS[mode]}
          </Button>
        </HStack>
      }
    >
      <Stack gap="4">
        {locked && (
          <Alert status="warning" title="Read-only while locked">
            {name} is locked. Unlock it to change its Boot Media.
          </Alert>
        )}
        {error && (
          <Alert status="error" title={disabling ? 'Boot Media was not disabled' : 'Boot Media was not applied'}>
            <FailureMessage failure={error} />
          </Alert>
        )}
        {choosing && !busy && (
          <BootISOChoice
            state={isos}
            value={selectedId}
            currentId={current?.id}
            disabled={busy || locked}
            requiresURL={!libvirt}
            bootISOsHref={scopedHref('/infrastructure/boot-isos')}
            onChange={setChosenId}
          />
        )}
        {busy && !disabling ? (
          <Stack gap="2">
            {selected?.name && (
              <Text fontSize="sm">
                Boot ISO <strong>{selected.name}</strong>
              </Text>
            )}
            <BootMediaApplyProgress apply={bootMedia.apply} requestedAt={requestedAt} />
            <Text color="fg.muted" fontSize="xs">
              You can close this dialog and follow progress under Boot Media.
            </Text>
          </Stack>
        ) : disabling ? (
          <Text fontSize="sm">
            {libvirt
              ? 'The Boot ISO choice is kept. If the hypervisor is unreachable, the ISO may stay attached and first in the boot order.'
              : 'The Boot ISO choice is kept. If the BMC is unreachable, the ISO may stay mounted and first in the boot order.'}
          </Text>
        ) : libvirt ? (
          <>
            <Text fontSize="sm">Changes before saving:</Text>
            <List.Root as="ol" fontSize="sm" ps="5" gap="1">
              <List.Item>Find the virtual machine.</List.Item>
              <List.Item>
                Upload {selected?.name ? <strong>{selected.name}</strong> : 'the chosen Boot ISO'} to the hypervisor&apos;s storage pool.
              </List.Item>
              <List.Item>Attach the ISO and put it first in the boot order.</List.Item>
            </List.Root>
            <Text color="fg.muted" fontSize="sm">
              The change applies at the next start, with no restart now. Turn off Secure Boot to boot iPXE.
            </Text>
          </>
        ) : (
          <>
            <Text fontSize="sm">Changes before saving:</Text>
            <List.Root as="ol" fontSize="sm" ps="5" gap="1">
              <List.Item>Check whether the BMC supports Boot Media.</List.Item>
              {mode === 'change' && current && <List.Item>Eject the current Boot ISO.</List.Item>}
              <List.Item>
                Mount{' '}
                {selected ? (
                  <Text as="span" className="sw-mono" wordBreak="break-all">
                    {selected.url}
                  </Text>
                ) : (
                  'the chosen Boot ISO'
                )}{' '}
                as a virtual CD.
              </List.Item>
              <List.Item>Put the virtual CD first in the boot order.</List.Item>
            </List.Root>
            <Text color="fg.muted" fontSize="sm">
              Applying can take a few minutes without rebooting the Server. Turn off Secure Boot to boot iPXE.
            </Text>
          </>
        )}
      </Stack>
    </Modal>
  )
}

interface BootISOChoiceProps {
  state: AsyncData<BootISO[]>
  value: string
  currentId?: string
  disabled: boolean
  /** Whether the method mounts the ISO by URL (Redfish); libvirt uploads the file instead. */
  requiresURL: boolean
  bootISOsHref: string
  onChange: (id: string) => void
}

/**
 * The Boot ISO field: the Server provisioner's ISOs, or why there is nothing to choose. For a
 * method that mounts by URL, an ISO the installation does not serve (no Boot Media base URL) is
 * listed but not selectable, since a BMC could not mount it; libvirt uploads the file, so every ISO
 * is selectable there.
 */
function BootISOChoice({ state, value, currentId, disabled, requiresURL, bootISOsHref, onChange }: BootISOChoiceProps) {
  if (state.status === 'loading') {
    return <Text color="fg.muted" fontSize="sm">Loading Boot ISOs…</Text>
  }
  if (state.status !== 'ready') {
    return (
      <Alert status="error" title="Boot ISOs could not be read">
        <FailureMessage failure={state} />
      </Alert>
    )
  }
  if (state.data.length === 0) {
    return (
      <Alert status="info" title="No compatible Boot ISO">
        Build one on the{' '}
        <Link asChild colorPalette="brand">
          <RouterLink to={bootISOsHref}>Boot ISOs tab</RouterLink>
        </Link>{' '}
        in Infrastructure.
      </Alert>
    )
  }
  return (
    <Field.Root required>
      <Field.Label htmlFor="boot-media-iso">
        Boot ISO <Field.RequiredIndicator />
      </Field.Label>
      <Select
        id="boot-media-iso"
        aria-label="Boot ISO"
        placeholder="Select a Boot ISO"
        value={value}
        disabled={disabled}
        onChange={onChange}
        options={state.data.map((iso) => ({
          value: iso.id,
          label: `${iso.name} — chains to ${iso.chainUrl}${iso.id === currentId ? ' (current)' : ''}${iso.url || !requiresURL ? '' : ' (not served)'}`,
          disabled: requiresURL && !iso.url,
        }))}
      />
      <Field.HelperText>
        Only compatible Boot ISOs are listed.{' '}
        <Link asChild colorPalette="brand">
          <RouterLink to={bootISOsHref}>Manage Boot ISOs</RouterLink>
        </Link>
      </Field.HelperText>
    </Field.Root>
  )
}

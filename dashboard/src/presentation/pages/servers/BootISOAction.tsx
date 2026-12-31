import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Button, Collapsible, Field, HStack, Input, InputGroup, SimpleGrid, Stack, Tabs, Text, Textarea } from '@chakra-ui/react'
import { ChevronRight } from 'lucide-react'
import { Link as RouterLink } from 'react-router-dom'
import { useApp } from '@/di/AppProvider'
import type { BootISO } from '@/domain/provisioning/types'
import type { Server } from '@/domain/server/types'
import type { Integration } from '@/domain/site/types'
import { CodeBlock } from '@/presentation/components/CodeBlock'
import { CopyButton } from '@/presentation/components/CopyButton'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Checkbox } from '@/presentation/components/ui/checkbox'
import { PasswordInput } from '@/presentation/components/ui/password-input'
import { Select } from '@/presentation/components/ui/select'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { MAX_BMCS_PER_MOUNT, parseBMCAddresses } from './bmcAddresses'
import { BootISOMountList } from './BootISOMountList'
import { redfishBootISOCommands } from './bootISORedfish'
import { useBootISOMounts } from './useBootISOMounts'

type BootISOsState =
  | { status: 'loading' }
  | ({ status: 'error' } & DisplayedFailure)
  | { status: 'ready'; items: BootISO[] }

interface BootISOActionProps {
  /** The provisioner Integrations of the current Site scope; only their Boot ISOs are offered. */
  provisioners: readonly Integration[]
  /** The live Site working set, to name the Servers the machines became. */
  servers: readonly Server[]
  /**
   * Told the Servers swallow recognized from the mounts shown, whose Boot Media it enabled. It must be
   * stable between renders and may be told the same Server again.
   */
  onServersRecognized: (serverIds: readonly string[]) => void
}

/**
 * The external-DHCP step of Add servers: pick (or build) the provisioner's Boot ISO, then boot the
 * machines from it — swallow mounts it through their BMCs (the Redfish tab), or the user does from the
 * BMC's own console. Boot ISOs are read for the current Site when the step opens; a failed read is
 * shown inline.
 */
export function BootISOAction({ provisioners, servers, onServersRecognized }: BootISOActionProps) {
  const { provisioning } = useApp()
  const { siteId, scopedHref } = useSiteScope()
  const [isos, setIsos] = useState<BootISOsState>({ status: 'loading' })
  const [isoId, setIsoId] = useState('')

  // Reads the Site's Boot ISOs once per Site; a late answer for a closed dialog is discarded.
  useEffect(() => {
    let cancelled = false
    const ids = new Set(provisioners.map((integration) => integration.id))
    provisioning
      .listBootISOs({ siteId })
      .then((catalog) => {
        if (cancelled) return
        const items = catalog.items.filter((iso) => ids.has(iso.integrationId) && iso.url)
        setIsos({ status: 'ready', items })
        setIsoId((current) => current || items[0]?.id || '')
      })
      .catch((error: unknown) => {
        if (!cancelled) setIsos({ status: 'error', ...failureOf(error, 'Boot ISOs could not be read.') })
      })
    return () => {
      cancelled = true
    }
  }, [provisioning, provisioners, siteId])

  if (isos.status === 'loading') return <Text color="fg.muted">Loading Boot ISOs…</Text>
  if (isos.status === 'error') {
    return (
      <Alert status="error" title="Boot ISOs could not be read">
        <FailureMessage failure={isos} />
      </Alert>
    )
  }
  if (isos.items.length === 0) {
    return (
      <Stack gap="2" alignItems="flex-start">
        <Text fontWeight="medium">Build a Boot ISO for the provisioner first.</Text>
        <Button asChild colorPalette="brand" size="sm">
          <RouterLink to={scopedHref('/infrastructure/boot-isos')}>Build Boot ISO</RouterLink>
        </Button>
      </Stack>
    )
  }
  const iso = isos.items.find((item) => item.id === isoId) ?? isos.items[0]
  const owner = (id: string) => provisioners.find((integration) => integration.id === id)?.name ?? id
  return (
    <Stack gap="3">
      <Text fontWeight="medium">Boot the servers from the Boot ISO.</Text>
      {isos.items.length > 1 && (
        <Select
          id="add-servers-boot-iso"
          aria-label="Boot ISO"
          value={iso.id}
          onChange={setIsoId}
          options={isos.items.map((item) => ({ value: item.id, label: `${item.name} (${owner(item.integrationId)})` }))}
        />
      )}
      <Tabs.Root defaultValue="redfish" size="sm" variant="line" aria-label="How to mount the Boot ISO">
        <Tabs.List>
          <Tabs.Trigger value="redfish">Redfish</Tabs.Trigger>
          <Tabs.Trigger value="console">BMC console</Tabs.Trigger>
        </Tabs.List>
        <Tabs.Content value="redfish">
          {/* Keyed by the ISO: its mounts belong to it, and nothing typed is carried to another. */}
          <RedfishMount key={iso.id} iso={iso} servers={servers} onServersRecognized={onServersRecognized} />
        </Tabs.Content>
        <Tabs.Content value="console">
          <Stack gap="2">
            <Text fontSize="sm" color="fg.muted">
              Virtual Media → mount the URL as a CD → boot once from the virtual CD.
            </Text>
            <InputGroup endElement={<CopyButton value={iso.url} label="Copy Boot ISO URL" />} endElementProps={{ pe: '1' }}>
              <Input aria-label="Boot ISO URL" value={iso.url} readOnly className="sw-mono" fontSize="sm" spellCheck={false} />
            </InputGroup>
          </Stack>
        </Tabs.Content>
      </Tabs.Root>
    </Stack>
  )
}

interface RedfishMountProps extends Pick<BootISOActionProps, 'servers' | 'onServersRecognized'> {
  iso: BootISO
}

/**
 * Mounts the Boot ISO on one or more BMCs that share an account, and shows each one's progress.
 *
 * The account is kept only in this component's state, so it is gone when the dialog closes; it stays
 * after a submission for a retry or another batch. The API stores none of it. Restarting machines that
 * are on is a separate, unchecked choice, because a mistyped address could be a machine in use. The
 * `curl` commands for a BMC that swallow cannot reach are folded away under the form.
 */
function RedfishMount({ iso, servers, onServersRecognized }: RedfishMountProps) {
  const { provisioning } = useApp()
  const { scopedHref } = useSiteScope()
  const { mounts, refused, start } = useBootISOMounts(provisioning, iso.id)
  const [addressText, setAddressText] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [restartRunning, setRestartRunning] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  // The guide lists the new Servers outside this component and outlives it.
  useEffect(() => {
    const recognized = mounts.flatMap((mount) => mount.serverId ?? [])
    if (recognized.length > 0) onServersRecognized(recognized)
  }, [mounts, onServersRecognized])

  const addresses = useMemo(() => parseBMCAddresses(addressText), [addressText])
  const tooMany = addresses.length > MAX_BMCS_PER_MOUNT
  const hasAccount = username.trim() !== '' && password !== ''

  const mount = async (bmcAddresses: readonly string[]) => {
    setSubmitting(true)
    await start(bmcAddresses.map((bmcAddress) => ({ bmcAddress, username: username.trim(), password, restartRunning })))
    setSubmitting(false)
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (submitting || tooMany || addresses.length === 0 || !hasAccount) return
    await mount(addresses)
    // Every address now has a row of its own; an empty field is ready for the next batch.
    setAddressText('')
  }

  return (
    <Stack gap="3">
      <form onSubmit={(event) => void submit(event)}>
        <Stack gap="3">
          <Field.Root required invalid={tooMany}>
            <Field.Label>
              BMC addresses <Field.RequiredIndicator />
            </Field.Label>
            <Textarea
              rows={3}
              className="sw-mono"
              fontSize="sm"
              placeholder={'10.0.0.50\n10.0.0.51'}
              value={addressText}
              readOnly={submitting}
              autoComplete="off"
              spellCheck={false}
              onChange={(event) => setAddressText(event.target.value)}
            />
            {tooMany ? (
              <Field.ErrorText>
                Enter at most {MAX_BMCS_PER_MOUNT} addresses at a time; there are {addresses.length}.
              </Field.ErrorText>
            ) : (
              <Field.HelperText>One per line. They share the account below.</Field.HelperText>
            )}
          </Field.Root>
          <SimpleGrid columns={{ base: 1, sm: 2 }} gap="3">
            <Field.Root required>
              <Field.Label>
                BMC user <Field.RequiredIndicator />
              </Field.Label>
              <Input value={username} autoComplete="off" spellCheck={false} onChange={(event) => setUsername(event.target.value)} />
            </Field.Root>
            <Field.Root required>
              <Field.Label>
                BMC password <Field.RequiredIndicator />
              </Field.Label>
              <PasswordInput value={password} autoComplete="new-password" onChange={(event) => setPassword(event.target.value)} />
            </Field.Root>
          </SimpleGrid>
          <Text fontSize="sm" color="fg.muted">
            swallow uses this account for the mount only and does not store it.
          </Text>
          <Stack gap="1">
            <Checkbox checked={restartRunning} onCheckedChange={setRestartRunning}>
              Restart servers that are already on
            </Checkbox>
            <Text fontSize="sm" color={restartRunning ? 'fg.warning' : 'fg.muted'}>
              {restartRunning ? 'Anything running on them stops without a clean shutdown.' : 'A server that is on is left unchanged.'}
            </Text>
          </Stack>
          <HStack>
            <Button type="submit" size="sm" colorPalette="brand" loading={submitting} disabled={addresses.length === 0 || tooMany || !hasAccount}>
              {addresses.length > 1 ? `Mount and boot ${addresses.length} servers` : 'Mount and boot'}
            </Button>
          </HStack>
        </Stack>
      </form>
      <BootISOMountList
        mounts={mounts}
        refused={refused}
        servers={servers}
        serverHref={(id) => scopedHref(`/servers/${id}/summary`)}
        onRetry={hasAccount && !submitting ? (address) => void mount([address]) : undefined}
      />
      <RedfishCommands iso={iso} bmcAddress={addresses[0] ?? ''} bmcUser={username} />
    </Stack>
  )
}

/**
 * The same mount as `curl` commands, for a BMC on a network swallow cannot reach. Folded by default.
 * They take the first address and the user from the form, never the password: `curl` asks for it.
 */
function RedfishCommands({ iso, bmcAddress, bmcUser }: { iso: BootISO; bmcAddress: string; bmcUser: string }) {
  const [open, setOpen] = useState(false)
  const commands = redfishBootISOCommands({ bmcAddress, bmcUser, isoUrl: iso.url })
  return (
    <Collapsible.Root open={open} onOpenChange={(details) => setOpen(details.open)} lazyMount unmountOnExit>
      <Collapsible.Trigger asChild>
        <Button type="button" variant="ghost" size="sm" px="1">
          <ChevronRight size={16} aria-hidden style={{ transform: open ? 'rotate(90deg)' : undefined }} />
          swallow cannot reach the BMC?
        </Button>
      </Collapsible.Trigger>
      <Collapsible.Content>
        <Stack gap="2" pt="2">
          <HStack justify="space-between">
            <Text fontSize="sm" color="fg.muted">
              Run these from a machine that reaches the BMC.
            </Text>
            <CopyButton value={commands} label="Copy Redfish commands" />
          </HStack>
          <CodeBlock code={commands} language="bash" aria-label="Redfish commands" />
        </Stack>
      </Collapsible.Content>
    </Collapsible.Root>
  )
}

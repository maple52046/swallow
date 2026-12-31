import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { Box, Button, Field, HStack, Link, Stack, Text } from '@chakra-ui/react'
import { ChevronRight, Disc3, HardDrive, MonitorCog, Network, Router, TriangleAlert } from 'lucide-react'
import { Link as RouterLink } from 'react-router-dom'
import { useApp } from '@/di/AppProvider'
import type { HostEnrollmentBundle } from '@/domain/provisioning/types'
import { serverDisplayName, type Server } from '@/domain/server/types'
import { autoInspectEnabled, type Integration } from '@/domain/site/types'
import { DeploymentBadge } from '@/presentation/components/AxisBadge'
import { CodeBlock } from '@/presentation/components/CodeBlock'
import { CopyButton } from '@/presentation/components/CopyButton'
import { InProgressSpinner } from '@/presentation/components/InProgressSpinner'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { Alert } from '@/presentation/components/ui/alert'
import { Checkbox } from '@/presentation/components/ui/checkbox'
import { Modal } from '@/presentation/components/ui/modal'
import { Select } from '@/presentation/components/ui/select'
import { useExperimentalFeature } from '@/presentation/contexts/ExperimentalFeaturesContext'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { BootISOAction } from './BootISOAction'
import { VirtualMachineEnrollmentAction } from './VirtualMachineEnrollmentAction'

/**
 * Where the guide is. The first two steps are questions; the others each show one action and then
 * wait for the Server to appear.
 */
type GuideStep = 'keep-os' | 'dhcp' | 'pxe' | 'boot-iso' | 'existing-os' | 'virtual-machines'

/** The step a Back press returns to. */
const PREVIOUS_STEP: Record<GuideStep, GuideStep | null> = {
  'keep-os': null,
  dhcp: 'keep-os',
  pxe: 'dhcp',
  'boot-iso': 'dhcp',
  'existing-os': 'keep-os',
  'virtual-machines': 'keep-os',
}

interface AddServersDialogProps {
  /** The provisioner Integrations of the current Site scope; the guide offers only these. */
  provisioners: readonly Integration[]
  /** The live Site working set; Servers that appear while the guide is open are followed. */
  servers: readonly Server[]
  onClose: () => void
}

/**
 * Guides a user through adding Servers (Server Enrollment, decision 053), from the Server
 * list's header and empty state.
 *
 * It asks one question per step and shows only the next action: keep the OS, or PXE boot; for
 * PXE, whether the provisioner's DHCP or an external DHCP serves the network (external DHCP PXE
 * boots through the iPXE Boot ISO, which swallow mounts through the BMCs the user names, or the user
 * from the BMC console). While the
 * experimental `virtualMachines` switch is on, a third answer enrolls libvirt virtual machines by
 * name from a hypervisor (decision 055). Each path ends on a waiting panel that lists Servers
 * appearing in the live working set since the guide opened, with their state, so the user sees
 * New → Inspecting → Ready (or Deployed) without leaving. Whether the server is restarted is the
 * user's call; the guide only says how it must boot. Servers are never created here; they come
 * from reconciliation.
 *
 * The existing-OS command embeds the provisioner's credential, and the Boot ISO step takes a BMC
 * account. Each lives only in the state of its own step and is dropped when the step or the dialog
 * closes. Mounts go on in the API after that, and the step shows the running ones when it opens again.
 */
export function AddServersDialog({ provisioners, servers, onClose }: AddServersDialogProps) {
  const [step, setStep] = useState<GuideStep>('keep-os')
  const virtualMachines = useExperimentalFeature('virtualMachines')
  // Servers present when the guide opened; anything else in the live working set is new.
  const [knownIds] = useState(() => new Set(servers.map((server) => server.id)))
  const appeared = useMemo(
    () => servers.filter((server) => !knownIds.has(server.id) && !server.status.absent),
    [knownIds, servers],
  )
  // The Servers swallow recognized from a Boot ISO mount, whose Boot Media is therefore already on.
  // Kept here because the Boot ISO step forgets its mounts when the user goes back or picks another ISO.
  const [recognized, setRecognized] = useState<ReadonlySet<string>>(() => new Set<string>())
  const addRecognized = useCallback((serverIds: readonly string[]) => {
    setRecognized((current) => (serverIds.every((id) => current.has(id)) ? current : new Set([...current, ...serverIds])))
  }, [])
  const previous = PREVIOUS_STEP[step]
  return (
    <Modal
      open
      onClose={onClose}
      title="Add servers"
      footer={
        <HStack gap="2" justify="space-between" width="full">
          <Button variant="ghost" onClick={() => previous && setStep(previous)} visibility={previous ? 'visible' : 'hidden'}>
            Back
          </Button>
          <Button variant="outline" onClick={onClose}>
            {appeared.length > 0 ? 'Done' : 'Close'}
          </Button>
        </HStack>
      }
    >
      {step === 'keep-os' && (
        <Question title="Does the server already run an OS you want to keep?">
          <Choice icon={<Network size={20} />} title="No, boot it from PXE" hint="Swallow then inspects its hardware" onSelect={() => setStep('dhcp')} />
          <Choice icon={<HardDrive size={20} />} title="Yes, keep its OS" hint="Run one command on the server" onSelect={() => setStep('existing-os')} />
          {virtualMachines && (
            <Choice
              icon={<MonitorCog size={20} />}
              title="It is a libvirt virtual machine"
              hint="Choose it by name on its hypervisor"
              onSelect={() => setStep('virtual-machines')}
            />
          )}
        </Question>
      )}
      {step === 'dhcp' && (
        <Question title="Which DHCP serves its PXE network?">
          <Choice icon={<Router size={20} />} title="Provisioner DHCP" hint="PXE boots directly" onSelect={() => setStep('pxe')} />
          <Choice icon={<Disc3 size={20} />} title="External DHCP" hint="PXE boots through the iPXE Boot ISO" onSelect={() => setStep('boot-iso')} />
        </Question>
      )}
      {step === 'pxe' && (
        <Stack gap="4">
          <Action>Boot the server from PXE.</Action>
          <Waiting servers={appeared} provisioners={provisioners} inspects />
        </Stack>
      )}
      {step === 'boot-iso' && (
        <Stack gap="4">
          <BootISOAction provisioners={provisioners} servers={servers} onServersRecognized={addRecognized} />
          <Waiting servers={appeared} provisioners={provisioners} inspects bootMedia={{ enabledIds: recognized }} />
        </Stack>
      )}
      {step === 'existing-os' && (
        <Stack gap="4">
          <ExistingOSAction provisioners={provisioners} />
          <Waiting servers={appeared} provisioners={provisioners} />
        </Stack>
      )}
      {step === 'virtual-machines' && virtualMachines && (
        <Stack gap="4">
          <VirtualMachineEnrollmentAction provisioners={provisioners} servers={servers} />
          <Waiting servers={appeared} provisioners={provisioners} inspects />
        </Stack>
      )}
    </Modal>
  )
}

/** A question step: the question as a heading over its answers. */
function Question({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="3" role="group" aria-label={title}>
      <Text fontWeight="semibold">{title}</Text>
      {children}
    </Stack>
  )
}

/** One answer: a full-width button whose accessible name is its title and hint. */
function Choice({ icon, title, hint, onSelect }: { icon: ReactNode; title: string; hint: string; onSelect: () => void }) {
  return (
    <Button variant="outline" h="auto" py="3" px="4" justifyContent="flex-start" textAlign="start" onClick={onSelect}>
      <Box color="brand.fg" aria-hidden>
        {icon}
      </Box>
      <Stack gap="0" flex="1" alignItems="flex-start">
        <Text fontWeight="semibold">{title}</Text>
        <Text fontSize="sm" color="fg.muted" fontWeight="normal">
          {hint}
        </Text>
      </Stack>
      <ChevronRight size={16} aria-hidden />
    </Button>
  )
}

/** The one thing the user does on an action step. */
function Action({ children }: { children: ReactNode }) {
  return <Text fontWeight="medium">{children}</Text>
}

/** The enrollment bundle read for one provisioner. */
type BundleState =
  | { status: 'loading' }
  | ({ status: 'error' } & DisplayedFailure)
  | { status: 'ready'; bundle: HostEnrollmentBundle }

/**
 * The command the existing-OS step shows and copies. The enrollment script passes every argument
 * to `swallow servers enroll` (contract server-enrollment.md), so the opt-in BMC setup is one more
 * flag on the bundle's command rather than another request.
 */
function enrollmentCommand(bundle: HostEnrollmentBundle, configureBMC: boolean): string {
  return configureBMC ? `${bundle.command} --configure-bmc` : bundle.command
}

/**
 * The existing-OS step: one line to run as root on the host. It downloads the enrollment script
 * from this console's own origin, and the script downloads the swallow CLI from there too, so the
 * host needs nothing installed beforehand. The bundle is read as soon as a provisioner is known
 * (immediately with one provisioner), because choosing this path is the user's request for it.
 *
 * Registration leaves the Server without a power driver. The BMC option, off by default because it
 * changes the BMC's user table, adds `--configure-bmc` so the host sets up its BMC over its own
 * IPMI interface; its hint says what happens without it.
 */
function ExistingOSAction({ provisioners }: { provisioners: readonly Integration[] }) {
  const { provisioning } = useApp()
  const [integrationId, setIntegrationId] = useState(provisioners.length === 1 ? provisioners[0].id : '')
  const [bundle, setBundle] = useState<{ integrationId: string; state: BundleState } | null>(null)
  const [configureBMC, setConfigureBMC] = useState(false)

  // Reads the bundle for the chosen provisioner; switching provisioners discards the previous one so
  // its credential is never shown under another name. The host reaches swallow where this console does.
  useEffect(() => {
    if (!integrationId) return
    let cancelled = false
    provisioning
      .getHostEnrollmentBundle(integrationId, window.location.origin)
      .then((value) => {
        if (!cancelled) setBundle({ integrationId, state: { status: 'ready', bundle: value } })
      })
      .catch((error: unknown) => {
        if (!cancelled) {
          setBundle({ integrationId, state: { status: 'error', ...failureOf(error, 'The command could not be generated.') } })
        }
      })
    return () => {
      cancelled = true
    }
  }, [integrationId, provisioning])

  if (provisioners.length === 0) {
    return <Alert status="info" title="No provisioner in this Site" />
  }
  const state: BundleState | null = !integrationId
    ? null
    : bundle?.integrationId === integrationId
      ? bundle.state
      : { status: 'loading' }
  const command = state?.status === 'ready' ? enrollmentCommand(state.bundle, configureBMC) : ''

  return (
    <Stack gap="3">
      {provisioners.length > 1 && (
        <Field.Root>
          <Field.Label htmlFor="add-servers-provisioner">Provisioner</Field.Label>
          <Select
            id="add-servers-provisioner"
            aria-label="Provisioner"
            placeholder="Select a provisioner"
            value={integrationId}
            onChange={setIntegrationId}
            options={provisioners.map((integration) => ({ value: integration.id, label: integration.name }))}
          />
        </Field.Root>
      )}
      {state?.status === 'loading' && <Text color="fg.muted">Generating the command…</Text>}
      {state?.status === 'error' && (
        <Alert status="error" title="The command could not be generated">
          <FailureMessage failure={state} />
        </Alert>
      )}
      {state?.status === 'ready' && (
        <>
          <Stack gap="1">
            <Checkbox checked={configureBMC} onCheckedChange={setConfigureBMC}>
              Configure BMC
            </Checkbox>
            <Text color="fg.muted" fontSize="sm">
              {configureBMC
                ? 'Requires ipmitool and sets up an IPMI user without switching power.'
                : 'Set Power Configuration after enrollment if you leave this off.'}
            </Text>
          </Stack>
          <HStack justify="space-between">
            <Action>Run this on the server.</Action>
            <CopyButton value={command} label="Copy command" />
          </HStack>
          <CodeBlock code={command} language="bash" aria-label="Enrollment command" />
          <HStack gap="1.5" color="fg.warning" fontSize="sm">
            <TriangleAlert size={14} aria-hidden />
            <Text>Keep this command private: it contains an API key.</Text>
          </HStack>
        </>
      )}
    </Stack>
  )
}

interface WaitingProps {
  /** Servers that appeared since the guide opened. */
  servers: readonly Server[]
  provisioners: readonly Integration[]
  /** The path ends in automatic inspection, so Servers are expected to go New → Ready. */
  inspects?: boolean
  /**
   * For the Boot ISO path: say that Boot Media is on for the Servers swallow recognized, and offer to
   * enable it for the others, which it cannot tell were booted from the ISO.
   */
  bootMedia?: { enabledIds: ReadonlySet<string> }
}

/**
 * The live end of every path: a spinner until a Server appears, then each new Server with its
 * state, so the guide shows that the step worked. The list is announced politely as it changes.
 * When the path relies on automatic inspection and a provisioner has it off, one line says to run
 * Inspect hardware instead.
 */
function Waiting({ servers, provisioners, inspects = false, bootMedia }: WaitingProps) {
  const { scopedHref } = useSiteScope()
  const manual = inspects ? provisioners.filter((integration) => !autoInspectEnabled(integration)) : []
  return (
    <Box borderTopWidth="1px" borderColor="border.muted" pt="3" aria-live="polite">
      {servers.length === 0 ? (
        <HStack gap="2" color="fg.muted">
          <InProgressSpinner />
          <Text>Waiting for the server to appear…</Text>
        </HStack>
      ) : (
        <Stack gap="2">
          {servers.map((server) => (
            <HStack key={server.id} justify="space-between" gap="3">
              <Link asChild colorPalette="brand" fontWeight="medium">
                <RouterLink to={scopedHref(`/servers/${server.id}/summary`)}>{serverDisplayName(server)}</RouterLink>
              </Link>
              <HStack gap="3">
                <DeploymentBadge axis={server.status.deployment} provider={server.status.provisioning} />
                {bootMedia && (bootMedia.enabledIds.has(server.id) ? (
                  <Text fontSize="sm" color="fg.muted">Boot Media enabled</Text>
                ) : (
                  <Link asChild colorPalette="brand" fontSize="sm">
                    <RouterLink to={scopedHref(`/servers/${server.id}/summary`)}>Enable Boot Media</RouterLink>
                  </Link>
                ))}
              </HStack>
            </HStack>
          ))}
        </Stack>
      )}
      {bootMedia && servers.some((server) => !bootMedia.enabledIds.has(server.id)) && (
        <Text fontSize="sm" color="fg.muted" mt="2">
          Inspection restarts the server. Enable Boot Media first, so that it boots from the ISO again.
        </Text>
      )}
      {manual.length > 0 && (
        <Text fontSize="sm" color="fg.muted" mt="2">
          Automatic inspection is off for {manual.map((integration) => integration.name).join(', ')}: run Inspect hardware when it appears.
        </Text>
      )}
    </Box>
  )
}

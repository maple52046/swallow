import { useCallback, useEffect, useRef, useState } from 'react'
import { Box, Button, Heading, HStack, Menu, Portal, Stack, Text } from '@chakra-ui/react'
import { ArrowRight, Disc, Download, EllipsisVertical, FileCode2, Hammer, Network, Plus, RefreshCw, Server, Trash2 } from 'lucide-react'
import { Link as RouterLink } from 'react-router-dom'
import { useApp } from '@/di/AppProvider'
import { bootISONeedsRebuild, type BootISO, type BootISOCatalog } from '@/domain/provisioning/types'
import type { Integration } from '@/domain/site/types'
import { CodeBlock } from '@/presentation/components/CodeBlock'
import { ConfirmDialog } from '@/presentation/components/ConfirmDialog'
import { CopyButton } from '@/presentation/components/CopyButton'
import { EmptyState } from '@/presentation/components/EmptyState'
import { ErrorState } from '@/presentation/components/ErrorState'
import { failureOf, failureText, type DisplayedFailure } from '@/presentation/components/failure'
import { LoadingState } from '@/presentation/components/LoadingState'
import { StatusBadge } from '@/presentation/components/StatusBadge'
import { useToast } from '@/presentation/components/toast/toastContext'
import { Alert } from '@/presentation/components/ui/alert'
import { DescriptionList } from '@/presentation/components/ui/description-list'
import { Modal } from '@/presentation/components/ui/modal'
import { Tooltip } from '@/presentation/components/ui/tooltip'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { InfrastructureHeader } from '@/presentation/pages/infrastructure/InfrastructureHeader'
import { formatBytes } from '@/shared/utils/bytes'
import { formatDateTime, formatRelative } from '@/shared/utils/time'
import { BuildBootISODialog } from './BuildBootISODialog'
import './boot-isos.css'

interface ReadyBootISOsState {
  status: 'ready'
  catalog: BootISOCatalog
  integrations: Integration[]
  refreshedAt: string
  refreshError?: string
  refreshing: boolean
}

type BootISOsState =
  | { status: 'loading' }
  | ({ status: 'error' } & DisplayedFailure)
  | ReadyBootISOsState

type LoadMode = 'replace' | 'refresh'

/** Why a Boot ISO cannot be deleted now, or an empty string when it can. */
function deleteBlockedReason(iso: BootISO): string {
  if (iso.inUseBy === 0) return ''
  const servers = iso.inUseBy === 1 ? '1 Server' : `${iso.inUseBy} Servers`
  return `In use by ${servers}. Switch ISOs or disable Boot Media first.`
}

/** What a rebuild changes for the Servers using an ISO, in words for the confirmation. */
function rebuildConsequence(iso: BootISO): string {
  if (iso.inUseBy === 0) return 'No Server uses it now.'
  const servers = iso.inUseBy === 1 ? '1 Server uses' : `${iso.inUseBy} Servers use`
  return `${servers} it. The next boot uses the replacement, even for deployments and inspections already underway.`
}

/** "In use by" in words; never a bare number, so 0 reads as unused rather than missing. */
function inUseLabel(iso: BootISO): string {
  if (iso.inUseBy === 0) return 'Not in use'
  return iso.inUseBy === 1 ? 'Used by 1 Server' : `Used by ${iso.inUseBy} Servers`
}

function integrationHref(integrationId: string, siteId: string): string {
  const params = new URLSearchParams({ site: siteId })
  return `/infrastructure/integrations?${params.toString()}#integration-${encodeURIComponent(integrationId)}`
}

function siteHref(siteId: string): string {
  const params = new URLSearchParams({ site: siteId })
  return `/infrastructure/sites?${params.toString()}#site-${encodeURIComponent(siteId)}`
}

/**
 * Optional external-network boot setup for the current Site scope: the Boot ISOs tab of
 * Infrastructure (`/infrastructure/boot-isos`; bookmarks of `/provisioning/boot-isos` redirect here).
 *
 * A Boot ISO is only needed when a Server cannot use its provisioner's managed network path. Cards
 * keep serving, usage, chain, and technical facts distinct; a missing ISO is therefore an ordinary
 * empty setup rather than a fleet warning. Refreshes preserve the last-good setup, while Site
 * changes replace it and invalidate late responses from the previous Site.
 *
 * Rebuild (decision 047) re-renders an ISO in place behind a confirmation that names the Servers
 * it affects; an ISO built before the UEFI hand-off is flagged on its card so a user finds it
 * before a UEFI deployment fails on it.
 */
export function BootISOsPage() {
  const { provisioning, sites: siteRepository } = useApp()
  const { siteId, sites, scopedHref } = useSiteScope()
  const { showToast } = useToast()
  const [state, setState] = useState<BootISOsState>({ status: 'loading' })
  const generationRef = useRef(0)
  const [building, setBuilding] = useState(false)
  const [scriptOf, setScriptOf] = useState<BootISO | null>(null)
  const [deleting, setDeleting] = useState<BootISO | null>(null)
  const [deleteBusy, setDeleteBusy] = useState(false)
  const [rebuilding, setRebuilding] = useState<BootISO | null>(null)
  const [rebuildBusy, setRebuildBusy] = useState(false)

  const load = useCallback(async (mode: LoadMode = 'refresh') => {
    const generation = ++generationRef.current
    if (mode === 'replace') {
      setState({ status: 'loading' })
    } else {
      setState((current) =>
        current.status === 'ready'
          ? { ...current, refreshing: true, refreshError: undefined }
          : { status: 'loading' },
      )
    }

    try {
      const [catalog, integrations] = await Promise.all([
        provisioning.listBootISOs({ siteId }),
        siteRepository.listIntegrations({ siteId, kind: 'provisioner' }),
      ])
      if (generation !== generationRef.current) return
      setState({
        status: 'ready',
        catalog,
        integrations,
        refreshedAt: new Date().toISOString(),
        refreshing: false,
      })
    } catch (error) {
      if (generation !== generationRef.current) return
      const failure = failureOf(error, 'Could not load Boot ISOs.')
      setState((current) =>
        mode === 'refresh' && current.status === 'ready'
          ? { ...current, refreshing: false, refreshError: failureText(failure) }
          : { status: 'error', ...failure },
      )
    }
  }, [provisioning, siteId, siteRepository])

  useEffect(() => {
    void load('replace')
    return () => {
      generationRef.current += 1
    }
  }, [load])

  const remove = async () => {
    if (!deleting || deleteBusy) return
    setDeleteBusy(true)
    try {
      await provisioning.deleteBootISO(deleting.id)
      showToast({ tone: 'success', title: `Boot ISO ${deleting.name} deleted` })
      setDeleting(null)
      await load('refresh')
    } catch (error) {
      showToast({ tone: 'error', title: 'Could not delete the Boot ISO', description: failureText(failureOf(error, 'Unknown error')) })
    } finally {
      setDeleteBusy(false)
    }
  }

  // The dialog stays open on failure so the user keeps the context; the API leaves the
  // previous file served, which the error toast says.
  const rebuild = async () => {
    if (!rebuilding || rebuildBusy) return
    setRebuildBusy(true)
    try {
      const iso = await provisioning.rebuildBootISO(rebuilding.id)
      showToast({ tone: 'success', title: `Boot ISO ${iso.name} rebuilt`, description: 'Servers use the replacement on their next boot.' })
      setRebuilding(null)
      await load('refresh')
    } catch (error) {
      const failure = failureOf(error, 'Unknown error')
      showToast({
        tone: 'error',
        title: 'Could not rebuild Boot ISO',
        description: failureText({ ...failure, message: `${failure.message} The previous ISO is unchanged.` }),
      })
    } finally {
      setRebuildBusy(false)
    }
  }

  const ready = state.status === 'ready' ? state : null
  const integrationName = (id: string) => ready?.integrations.find((item) => item.id === id)?.name ?? id
  const siteName = (id: string) => sites.find((item) => item.id === id)?.name ?? id
  const builderReason = ready && !ready.catalog.builder.available ? ready.catalog.builder.reason ?? 'This installation cannot build Boot ISOs.' : ''
  const noProvisioner = ready !== null && ready.integrations.length === 0
  const buildDisabledReason = builderReason
    ? 'Boot ISO builder unavailable'
    : noProvisioner
      ? 'Add a Provisioner Integration first'
      : ''

  return (
    <div className="console-page sw-boot-isos-page">
      <InfrastructureHeader
        stackActionsOnMobile
        actions={
          <HStack gap="2" width={{ base: '100%', md: 'auto' }}>
            <Button
              variant="outline"
              loading={ready?.refreshing}
              loadingText="Refreshing…"
              disabled={!ready}
              onClick={() => void load('refresh')}
            >
              <RefreshCw size={16} aria-hidden />
              Refresh
            </Button>
            <Tooltip content={buildDisabledReason} disabled={!buildDisabledReason}>
              <span>
                <Button colorPalette="brand" disabled={!ready || Boolean(buildDisabledReason)} onClick={() => setBuilding(true)}>
                  <Plus size={16} aria-hidden />
                  Build Boot ISO
                </Button>
              </span>
            </Tooltip>
          </HStack>
        }
      />

      <section className="sw-boot-iso-setup" aria-labelledby="boot-iso-setup-title">
        <BootPathGuide />

        <div className="sw-boot-iso-resources">
          <div className="sw-boot-iso-resources__header">
            <Stack gap="1">
              <Heading as="h2" id="boot-iso-resources-title" size="md">
                Boot media
              </Heading>
              <Text color="fg.muted" fontSize="sm">
                {ready ? `${ready.catalog.items.length} configured` : 'Loading Boot ISOs…'}
              </Text>
            </Stack>
            {ready && (
              <Text color="fg.muted" fontSize="xs">
                Updated {formatRelative(ready.refreshedAt)}
              </Text>
            )}
          </div>

          {ready?.refreshError && (
            <Alert status="warning" title="Could not refresh Boot ISOs">
              Showing the previous list. {ready.refreshError}
            </Alert>
          )}
          {builderReason && (
            <Alert status="warning" title="Boot ISO builder unavailable">
              {builderReason} Existing downloads are unaffected.
            </Alert>
          )}

          {state.status === 'loading' && <LoadingState rows={3} />}
          {state.status === 'error' && <ErrorState message={state.message} requestId={state.requestId} onRetry={() => void load('replace')} />}
          {ready && ready.catalog.items.length === 0 && (
            <div className="sw-boot-iso-empty">
              <EmptyState
                icon={<Disc aria-hidden />}
                title="No Boot ISO configured"
                message={
                  noProvisioner
                    ? 'Add a Provisioner Integration if you need a Boot ISO.'
                    : 'Build an ISO only if Servers cannot network boot directly.'
                }
              />
              <HStack className="sw-boot-iso-empty__actions" gap="2" justify="center" wrap="wrap">
                {noProvisioner ? (
                  <Button asChild variant="outline">
                    <RouterLink to={scopedHref('/infrastructure/integrations')}>Manage integrations</RouterLink>
                  </Button>
                ) : (
                  !buildDisabledReason && (
                    <Button colorPalette="brand" onClick={() => setBuilding(true)}>
                      <Plus size={16} aria-hidden />
                      Build Boot ISO
                    </Button>
                  )
                )}
              </HStack>
            </div>
          )}
          {ready && ready.catalog.items.length > 0 && (
            <div className="sw-boot-iso-list" role="list" aria-label="Boot ISOs">
              {ready.catalog.items.map((iso) => (
                <BootISOCard
                  key={iso.id}
                  iso={iso}
                  integrationName={integrationName(iso.integrationId)}
                  siteName={siteName(iso.siteId)}
                  showSite={!siteId}
                  onViewScript={() => setScriptOf(iso)}
                  rebuildBlocked={builderReason ? 'Boot ISO builder unavailable' : ''}
                  onRebuild={() => setRebuilding(iso)}
                  onDelete={() => setDeleting(iso)}
                />
              ))}
            </div>
          )}
        </div>
      </section>

      {building && ready && (
        <BuildBootISODialog
          integrations={ready.integrations}
          onClose={() => setBuilding(false)}
          onBuilt={(iso) => {
            setBuilding(false)
            showToast({ tone: 'success', title: `Boot ISO ${iso.name} built` })
            void load('refresh')
          }}
        />
      )}
      {scriptOf && <BootISOScriptDialog iso={scriptOf} onClose={() => setScriptOf(null)} />}
      <ConfirmDialog
        open={rebuilding !== null}
        title="Rebuild Boot ISO"
        confirmLabel={rebuilding ? `Rebuild ${rebuilding.name}` : 'Rebuild'}
        busy={rebuildBusy}
        onConfirm={() => void rebuild()}
        onCancel={() => setRebuilding(null)}
      >
        <Stack gap="2">
          <Text>
            Replace <strong>{rebuilding?.name}</strong> for rack{' '}
            <Text as="span" className="sw-mono">{rebuilding?.rackAddress}</Text>? Its URL and Boot Media settings stay unchanged.
          </Text>
          <Text>{rebuilding ? rebuildConsequence(rebuilding) : ''}</Text>
        </Stack>
      </ConfirmDialog>
      <ConfirmDialog
        open={deleting !== null}
        title="Delete Boot ISO"
        confirmLabel={deleting ? `Delete ${deleting.name}` : 'Delete'}
        busy={deleteBusy}
        onConfirm={() => void remove()}
        onCancel={() => setDeleting(null)}
      >
        <Text>
          Permanently delete <strong>{deleting?.name}</strong> and its file? Its URL will stop working.
        </Text>
      </ConfirmDialog>
    </div>
  )
}

/**
 * Static explainer above the Boot ISO cards: the external-network boot path a Boot ISO gives a
 * Server (decision 047). The steps show the default path through the Site's DHCP; the note adds
 * the static IPv4 mode chosen at the Server's console, which only reaches the rack and is never
 * stored. It reads no data and carries no state.
 */
function BootPathGuide() {
  const steps = [
    { label: 'Server BMC', icon: Server },
    { label: 'Boot ISO', icon: Disc },
    { label: 'Site DHCP', icon: Network },
    { label: 'MAAS rack', icon: Server },
  ]

  return (
    <div className="sw-boot-iso-guide">
      <Stack className="sw-boot-iso-guide__copy" gap="2">
        <Text className="sw-boot-iso-eyebrow">Optional network path</Text>
        <Heading as="h2" id="boot-iso-setup-title" size="lg">
          External-network boot
        </Heading>
        <Text color="fg.muted">
          Use a Boot ISO when Site DHCP prevents a Server from network booting directly.
        </Text>
      </Stack>
      <ol className="sw-boot-iso-flow" aria-label="External-network boot path">
        {steps.map((step, index) => {
          const Icon = step.icon
          return (
            <li key={step.label}>
              <div className="sw-boot-iso-flow__step">
                <Icon size={17} aria-hidden />
                <span>{step.label}</span>
              </div>
              {index < steps.length - 1 && <ArrowRight className="sw-boot-iso-flow__arrow" size={16} aria-hidden />}
            </li>
          )
        })}
      </ol>
      <Text className="sw-boot-iso-guide__note" color="fg.muted" fontSize="sm">
        Choose static IPv4 at the Server&apos;s console within 10 seconds to reach the rack without DHCP. Inspection and deployment still need DHCP.
      </Text>
    </div>
  )
}

interface BootISOCardProps {
  iso: BootISO
  integrationName: string
  siteName: string
  showSite: boolean
  /** Why no rebuild can run on this installation (the builder is unavailable), or "" when it can. */
  rebuildBlocked: string
  onViewScript: () => void
  onRebuild: () => void
  onDelete: () => void
}

/**
 * One Boot ISO: identity, serving and usage badges, its BIOS and UEFI hand-offs, and actions. An
 * ISO built before the UEFI hand-off (decision 047) carries a text badge and a notice that explains
 * what fails and holds a Rebuild button, so the warning never depends on colour alone; Rebuild is
 * also always in the More menu beside the script view and Delete.
 */
function BootISOCard({
  iso,
  integrationName,
  siteName,
  showSite,
  rebuildBlocked,
  onViewScript,
  onRebuild,
  onDelete,
}: BootISOCardProps) {
  const blocked = deleteBlockedReason(iso)
  const served = Boolean(iso.url)
  const needsRebuild = bootISONeedsRebuild(iso)
  const headingId = `boot-iso-${iso.id}-title`

  return (
    <article className="sw-boot-iso-card" role="listitem" aria-labelledby={headingId}>
      <div className="sw-boot-iso-card__main">
        <div className="sw-boot-iso-card__identity">
          <Heading as="h3" id={headingId} size="md">
            {iso.name}
          </Heading>
          <HStack gap="2" wrap="wrap">
            <StatusBadge status={served ? 'active' : 'warning'} label={served ? 'Served' : 'Not served'} />
            <StatusBadge status={iso.inUseBy > 0 ? 'info' : 'unknown'} label={inUseLabel(iso)} />
            {needsRebuild && <StatusBadge status="warning" label="UEFI needs rebuild" />}
          </HStack>
        </div>

        <dl className="sw-boot-iso-card__facts">
          <div>
            <dt>Provisioner Integration</dt>
            <dd>
              <RouterLink to={integrationHref(iso.integrationId, iso.siteId)}>{integrationName}</RouterLink>
              {showSite && (
                <Text as="span" color="fg.muted">
                  {' · '}
                  <RouterLink to={siteHref(iso.siteId)}>{siteName}</RouterLink>
                </Text>
              )}
            </dd>
          </div>
          <div>
            <dt>Boot destinations</dt>
            <dd className="sw-boot-iso-card__paths">
              <span className="sw-boot-iso-card__path">
                <span>BIOS</span>
                <ArrowRight size={14} aria-hidden />
                <span className="sw-boot-iso-card__path-value sw-mono">{iso.chainUrl}</span>
              </span>
              <span className="sw-boot-iso-card__path">
                <span>UEFI</span>
                <ArrowRight size={14} aria-hidden />
                {needsRebuild ? (
                  <Text as="span" className="sw-boot-iso-card__path-value" color="fg.muted">Uses BIOS path until rebuilt</Text>
                ) : (
                  <span className="sw-boot-iso-card__path-value sw-mono">{iso.uefiChainUrl}</span>
                )}
              </span>
            </dd>
          </div>
        </dl>
      </div>

      <div className="sw-boot-iso-card__actions">
        <Tooltip
          content="Check the Boot Media base URL"
          disabled={served}
        >
          <span>
            {served ? (
              <Button asChild variant="outline" size="sm">
                <a href={iso.url ?? undefined} download aria-label={`Download ${iso.name}`}>
                  <Download size={15} aria-hidden />
                  Download
                </a>
              </Button>
            ) : (
              <Button variant="outline" size="sm" disabled aria-label={`Download ${iso.name} unavailable`}>
                <Download size={15} aria-hidden />
                Download
              </Button>
            )}
          </span>
        </Tooltip>
        <Menu.Root>
          <Menu.Trigger asChild>
            <Button variant="outline" size="sm" aria-label={`More actions for ${iso.name}`}>
              <EllipsisVertical size={15} aria-hidden />
              More
            </Button>
          </Menu.Trigger>
          <Portal>
            <Menu.Positioner>
              <Menu.Content>
                <Menu.Item value="view-script" onClick={onViewScript}>
                  <FileCode2 size={15} aria-hidden />
                  View scripts
                </Menu.Item>
                <Menu.Item value="rebuild" disabled={Boolean(rebuildBlocked)} onClick={onRebuild}>
                  <Hammer size={15} aria-hidden />
                  <Box>
                    <Text>Rebuild Boot ISO</Text>
                    <Text color="fg.muted" fontSize="xs" maxW="18rem">
                      {rebuildBlocked || 'Keeps the same URL.'}
                    </Text>
                  </Box>
                </Menu.Item>
                <Menu.Item value="delete" color="fg.error" disabled={Boolean(blocked)} onClick={onDelete}>
                  <Trash2 size={15} aria-hidden />
                  <Box>
                    <Text>Delete Boot ISO</Text>
                    {blocked && (
                      <Text color="fg.muted" fontSize="xs" maxW="18rem">
                        {blocked}
                      </Text>
                    )}
                  </Box>
                </Menu.Item>
              </Menu.Content>
            </Menu.Positioner>
          </Portal>
        </Menu.Root>
      </div>

      {needsRebuild && (
        <div className="sw-boot-iso-card__notice">
          <Alert status="warning" title="UEFI disk deployment fails">
            <Stack gap="2" alignItems="flex-start">
              <Text as="span">
                Rebuild this ISO, then inspect its UEFI Servers again before deployment.
              </Text>
              <Tooltip content={rebuildBlocked} disabled={!rebuildBlocked}>
                <span>
                  <Button colorPalette="brand" size="sm" disabled={Boolean(rebuildBlocked)} onClick={onRebuild} aria-label={`Rebuild ${iso.name}`}>
                    <Hammer size={15} aria-hidden />
                    Rebuild
                  </Button>
                </span>
              </Tooltip>
            </Stack>
          </Alert>
        </div>
      )}

      <details className="sw-boot-iso-card__details">
        <summary>Technical details</summary>
        <DescriptionList
          items={[
            { label: 'Boot ISO ID', value: <CopyableValue value={iso.id} label="Copy Boot ISO ID" /> },
            { label: 'Rack address', value: <Text as="span" className="sw-mono">{iso.rackAddress}</Text> },
            { label: 'BIOS chain URL', value: <CopyableValue value={iso.chainUrl} label="Copy BIOS chain URL" /> },
            {
              label: 'UEFI configuration URL',
              value: needsRebuild ? (
                <Text as="span" color="fg.muted">Unavailable until rebuilt</Text>
              ) : (
                <CopyableValue value={iso.uefiChainUrl} label="Copy UEFI configuration URL" />
              ),
            },
            {
              label: 'ISO URL',
              value: served ? (
                <CopyableValue value={iso.url ?? ''} label="Copy ISO URL" />
              ) : (
                <Text as="span" color="fg.muted">Not served</Text>
              ),
            },
            { label: 'SHA-256', value: <CopyableValue value={iso.sha256} label="Copy SHA-256" compact /> },
            { label: 'iPXE version', value: iso.ipxeVersion },
            { label: 'Size', value: formatBytes(iso.sizeBytes) },
            {
              label: 'Built',
              value: `${formatDateTime(iso.createdAt)}${iso.createdBy ? ` by ${iso.createdBy}` : ''}`,
            },
            {
              label: 'Rebuilt',
              value: iso.rebuiltAt ? `${formatDateTime(iso.rebuiltAt)}${iso.rebuiltBy ? ` by ${iso.rebuiltBy}` : ''}` : 'Never',
            },
          ]}
        />
      </details>
    </article>
  )
}

function CopyableValue({ value, label, compact = false }: { value: string; label: string; compact?: boolean }) {
  return (
    <span className="sw-boot-iso-copyable">
      <Text as="span" className="sw-mono" fontSize={compact ? 'xs' : 'sm'}>
        {value}
      </Text>
      <CopyButton value={value} label={label} />
    </span>
  )
}

/**
 * The rendered boot scripts and build facts of one Boot ISO, read-only: the iPXE script BIOS
 * firmware runs and the GRUB configuration UEFI firmware runs (decision 047). Both are swallow's
 * templates filled with the rack address; showing them lets a user check what a Server will
 * run before choosing the ISO, and the SHA-256 lets them verify a downloaded copy. An ISO built
 * before the UEFI hand-off has no GRUB configuration, which the dialog says in words.
 */
function BootISOScriptDialog({ iso, onClose }: { iso: BootISO; onClose: () => void }) {
  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={`Boot scripts for ${iso.name}`}
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <Stack gap="4">
        <Stack gap="2">
          <Heading as="h3" size="sm">iPXE script (BIOS)</Heading>
          <CodeBlock code={iso.script} language="bash" aria-label={`iPXE script for ${iso.name}`} />
        </Stack>
        <Stack gap="2">
          <Heading as="h3" size="sm">GRUB configuration (UEFI)</Heading>
          {iso.grubConfig ? (
            <CodeBlock code={iso.grubConfig} language="bash" aria-label={`GRUB configuration for ${iso.name}`} />
          ) : (
            <Text color="fg.muted">Rebuild this ISO to add UEFI support.</Text>
          )}
        </Stack>
        <DescriptionList
          items={[
            { label: 'Rack address', value: <Text as="span" className="sw-mono">{iso.rackAddress}</Text> },
            { label: 'BIOS chains to', value: <Text as="span" className="sw-mono">{iso.chainUrl}</Text> },
            {
              label: 'UEFI loads',
              value: bootISONeedsRebuild(iso) ? (
                <Text as="span" color="fg.muted">Uses BIOS path until rebuilt</Text>
              ) : (
                <Text as="span" className="sw-mono">{iso.uefiChainUrl}</Text>
              ),
            },
            { label: 'iPXE', value: iso.ipxeVersion },
            {
              label: 'ISO URL',
              value: iso.url ? (
                <HStack gap="1">
                  <Text as="span" className="sw-mono" fontSize="sm" wordBreak="break-all">{iso.url}</Text>
                  <CopyButton value={iso.url} label="Copy ISO URL" />
                </HStack>
              ) : (
                <Text as="span" color="fg.muted">Not served · Set the Boot Media base URL.</Text>
              ),
            },
            {
              label: 'SHA-256',
              value: (
                <HStack gap="1">
                  <Text as="span" className="sw-mono" fontSize="xs" wordBreak="break-all">{iso.sha256}</Text>
                  <CopyButton value={iso.sha256} label="Copy SHA-256" />
                </HStack>
              ),
            },
          ]}
        />
      </Stack>
    </Modal>
  )
}

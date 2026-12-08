import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { Badge, Box, Button, Flex, Heading, HStack, IconButton, Popover, Portal, Table, Text, VisuallyHidden } from '@chakra-ui/react'
import {
  ArrowUpRight,
  ChevronDown,
  ChevronRight,
  CircleCheckBig,
  Eye,
  Filter,
  Lock,
  MemoryStick,
  Plus,
  RefreshCw,
  Rocket,
  SlidersHorizontal,
  Tags,
  TriangleAlert,
  UploadCloud,
  Unplug,
  UsersRound,
  type LucideIcon,
} from 'lucide-react'
import { Link as RouterLink, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { useApp } from '@/di/AppProvider'
import { refreshServerProjections } from '@/application/usecases/servers/refreshServerProjections'
import { INSPECT_HARDWARE_WORKFLOW_KIND } from '@/domain/operation/types'
import type { Integration, Site } from '@/domain/site/types'
import { serverGPUsByKind } from '@/domain/server/gpu'
import type { HealthState, ReleaseServerInput, Server } from '@/domain/server/types'
import { serverDisplayName, serverPrimaryAddress } from '@/domain/server/types'
import { canOperatePool, isAdmin } from '@/domain/user/access'
import { PageHeader } from '@/presentation/components/PageHeader'
import { InventorySurface, SelectionToolbar, StickyTableFrame } from '@/presentation/components/ConsolePrimitives'
import { ResourceCard, ResourceCardField, ResponsiveDataView } from '@/presentation/components/ResponsiveDataView'
import { ResourceTag } from '@/presentation/components/ResourceTag'
import { LoadingState } from '@/presentation/components/LoadingState'
import { EmptyState } from '@/presentation/components/EmptyState'
import { ErrorState } from '@/presentation/components/ErrorState'
import { Pagination } from '@/presentation/components/Pagination'
import {
  DeploymentSummary,
  ServerHealthStatus,
  PowerBadge,
} from '@/presentation/components/AxisBadge'
import { powerStateLabel } from '@/presentation/components/axisBadgeUtils'
import { healthPresentation } from '@/presentation/components/serverHealthPresentation'
import { CopyButton } from '@/presentation/components/CopyButton'
import { Alert } from '@/presentation/components/ui/alert'
import { Checkbox } from '@/presentation/components/ui/checkbox'
import { Select } from '@/presentation/components/ui/select'
import { DebouncedSearchInput } from '@/presentation/components/ui/debounced-search-input'
import { StatusBadge } from '@/presentation/components/StatusBadge'
import { ServerHardwareSummary } from '@/presentation/components/ServerHardwareSummary'
import { Tooltip } from '@/presentation/components/ui/tooltip'
import { useAuth } from '@/presentation/contexts/AuthContext'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { useAsyncData } from '@/presentation/hooks/useAsyncData'
import { usePlatformNames } from '@/presentation/hooks/usePlatformNames'
import { formatQuantity } from '@/shared/utils/quantity'
import { formatDateTime, formatRelative } from '@/shared/utils/time'
import { actionLabel, isRamDeploy, serverActionAvailability, type ServerMenuAction } from './serverActions'
import { ServerLockDialog } from './ServerLockDialog'
import { ServerDeleteDialog } from './ServerDeleteDialog'
import { ServerPoolDialog } from './ServerPoolDialog'
import { ServerReleaseDialog } from './ServerReleaseDialog'
import { ServerPowerDialog } from './ServerPowerDialog'
import { ServerPowerOffWarningDialog } from './ServerPowerOffWarningDialog'
import { useServerWorkingSet } from './useServerWorkingSet'
import { useServerBulkActions } from './useServerBulkActions'
import { ServerTagEditor } from './ServerTagEditor'
import { ServerTagManager, type TagManagerSite } from './ServerTagManager'
import { ServerActionResultDialog } from './ServerActionResultDialog'
import { ServerTakeActionMenu } from './ServerTakeActionMenu'
import { failedServerActionOutcomes, type ServerActionRunResult, type ServerActionTarget } from './serverActionResults'
import { AddServersDialog } from './AddServersDialog'
import { InspectionAttentionAlert } from './InspectionAttentionAlert'
import { useInspectionAttention } from './useInspectionAttention'
import { DeployOSDialog } from '@/presentation/pages/provisioning/DeployOSDialog'
import { SERVER_ACTIVITY_SECTION_TITLES } from './serverActivitySections'
import {
  claimedPoolReason,
  compareServerInventory,
  hasServerInventoryFilters,
  isServerChanging,
  isServerOutOfSync,
  matchesServerInventoryQuery,
  normalizeServerInventoryParams,
  parseServerInventoryQuery,
  projectedPowerControl,
  serverContextAction,
  serverContextActionPath,
  serverDeploymentCellInputs,
  serverFleetFacts,
  serverGpuProfile,
  serverInventoryGroupValue,
  serverPoolLabel,
  serverPoolValue,
  serverRowTone,
  sortedServerTags,
  type ServerContextAction,
  type ServerFleetFacts,
  type ServerHealthFilter,
  type ServerInventoryDirection,
  type ServerInventoryGroup,
  type ServerInventoryQuery,
  type ServerInventorySort,
  type ServerView,
  serverSync,
} from './serverListPresentation'

/** Table density is a local readability preference, not shareable fleet state. */
type ServerDensity = 'compact' | 'comfortable'

interface FilterOption {
  value: string
  label: string
  count: number
}

interface ServerFacetOptions {
  provisioning: FilterOption[]
  gpuVendor: FilterOption[]
  gpuModel: FilterOption[]
  architecture: FilterOption[]
  systemVendor: FilterOption[]
  systemProduct: FilterOption[]
  zone: FilterOption[]
  pool: FilterOption[]
  tag: FilterOption[]
}

interface RenderGroup {
  key: string
  label: string
  items: Server[]
}

interface DetailFactGroup {
  title: string
  facts: Array<{ label: string; value: string }>
}

interface ServerSelectionState {
  filterKey: string
  ids: ReadonlySet<string>
}

/**
 * The health filter's choices, worded with the shared health labels so the filter, the badges, and
 * the fleet summary name each state identically. Values are the URL spelling (`ServerHealthFilter`).
 */
const HEALTH_FILTER_OPTIONS: ReadonlyArray<{ value: ServerHealthFilter; label: string }> = [
  { value: 'any', label: 'Any health' },
  { value: 'up', label: healthPresentation('up').label },
  { value: 'down', label: healthPresentation('down').label },
  { value: 'unknown', label: healthPresentation('unknown').label },
  { value: 'not-applicable', label: healthPresentation('not_applicable').label },
]

const DEFAULT_PAGE_SIZE = 50
const EMPTY_SERVERS: Server[] = []
const EMPTY_SERVER_IDS: readonly string[] = []
const EMPTY_INTEGRATIONS: Integration[] = []
const LEGACY_GROUP_KEY = 'swallow.servers.group-by'
const DENSITY_KEY = 'swallow.servers.density'
const PAGE_SIZE_KEY = 'swallow.servers.page-size'
const DEPLOYMENT_POLL_INTERVAL_MS = 2_000
const MAX_DEPLOYMENT_POLL_ATTEMPTS = 150
const MUTATION_FOLLOW_WINDOW_MS = 180_000

const SERVER_VIEWS: ReadonlyArray<{ value: ServerView; label: string }> = [
  { value: 'all', label: 'All' },
  { value: 'ready', label: 'Deployable' },
  { value: 'changing', label: 'Active deployments' },
  { value: 'issues', label: 'Needs attention' },
]

const GROUP_OPTIONS: ReadonlyArray<{ value: ServerInventoryGroup; label: string }> = [
  { value: 'none', label: 'No grouping' },
  { value: 'provisioning', label: 'OS deployment' },
  { value: 'zone', label: 'Zone' },
  { value: 'pool', label: 'Pool' },
  { value: 'architecture', label: 'Architecture' },
  { value: 'power', label: 'Power' },
  { value: 'gpu-profile', label: 'GPU profile' },
  { value: 'system-model', label: 'System model' },
]

const SORT_OPTIONS: ReadonlyArray<{ value: ServerInventorySort; label: string }> = [
  { value: 'priority', label: 'Operational priority' },
  { value: 'name', label: 'Server name' },
  { value: 'provisioning', label: 'OS deployment' },
  { value: 'power', label: 'Power' },
  { value: 'cores', label: 'CPU cores' },
  { value: 'memory', label: 'Memory' },
  { value: 'storage', label: 'Storage' },
  { value: 'gpus', label: 'GPU count' },
  { value: 'zone', label: 'Zone' },
  { value: 'pool', label: 'Pool' },
]

function readPreference<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key)
    return raw === null ? fallback : JSON.parse(raw) as T
  } catch {
    return fallback
  }
}

function writePreference<T>(key: string, value: T): void {
  try {
    localStorage.setItem(key, JSON.stringify(value))
  } catch {
    // Browser policy may block preferences; the current view remains fully usable.
  }
}
function readDensityPreference(): ServerDensity {
  const value = readPreference<string>(DENSITY_KEY, 'compact')
  return value === 'comfortable' ? value : 'compact'
}

function readPageSizePreference(): number {
  const value = readPreference<number>(PAGE_SIZE_KEY, DEFAULT_PAGE_SIZE)
  return [25, 50, 100].includes(value) ? value : DEFAULT_PAGE_SIZE
}


function textOrDash(value: string | null | undefined): string {
  return value?.trim() || '—'
}

/** Encodes arbitrary provider facts into stable, whitespace-free control ids. */
function controlId(value: string): string {
  return encodeURIComponent(value).replaceAll('%', '-')
}


function renderGroups(items: Server[], group: ServerInventoryGroup, poolNames: ReadonlyMap<string, string>): RenderGroup[] {
  if (group === 'none') return [{ key: '', label: '', items }]
  const groups = new Map<string, Server[]>()
  items.forEach((server) => {
    const value = serverInventoryGroupValue(server, group, poolNames)
    groups.set(value, [...(groups.get(value) ?? []), server])
  })
  return [...groups.entries()].map(([key, grouped]) => ({ key, label: key, items: grouped }))
}

/**
 * One filter's options over the working set: each value it holds (and each selected one, even at
 * zero) with its Server count, sorted by label. `labelOf` names a value whose URL form is an id, as
 * the Pool filter's is; by default a value is its own label.
 */
function facetOptions(
  servers: readonly Server[],
  valuesOf: (server: Server) => readonly string[],
  selected: readonly string[],
  labelOf: (value: string) => string = (value) => value,
): FilterOption[] {
  const counts = new Map<string, number>()
  servers.forEach((server) => {
    new Set(valuesOf(server).filter(Boolean)).forEach((value) => {
      counts.set(value, (counts.get(value) ?? 0) + 1)
    })
  })
  selected.forEach((value) => {
    if (!counts.has(value)) counts.set(value, 0)
  })
  return [...counts.entries()]
    .map(([value, count]) => ({ value, label: labelOf(value), count }))
    .sort((left, right) => left.label.localeCompare(right.label))
}

function activeAdvancedFilterCount(query: ServerInventoryQuery): number {
  return [
    query.provisioning.length > 0,
    query.health !== 'any',
    query.membership !== 'any',
    query.gpu !== 'any',
    query.gpuVendors.length > 0,
    query.gpuModels.length > 0,
    query.architectures.length > 0,
    query.systemVendors.length > 0,
    query.systemProducts.length > 0,
    query.zones.length > 0,
    query.pools.length > 0,
    query.tags.length > 0,
    query.lock !== 'any',
    query.sync !== 'any',
    query.includeAbsent,
  ].filter(Boolean).length
}

function siteNameOf(server: Server, sites: readonly Site[]): string {
  return sites.find((site) => site.id === server.status.source.siteId)?.name ?? server.status.source.siteId
}

function integrationNameOf(server: Server, integrations: readonly Integration[]): string {
  return integrations.find((integration) => integration.id === server.status.source.integrationId)?.name ?? server.status.source.integrationId
}

/**
 * Complete Server facts shared by desktop disclosure and mobile card details. The Pool is the swallow
 * Pool its spec places it in, named through `poolNames`; the resource pool is the provisioner's,
 * only observed.
 */
function serverDetailFacts(
  server: Server,
  sites: readonly Site[],
  integrations: readonly Integration[],
  poolNames: ReadonlyMap<string, string>,
): DetailFactGroup[] {
  const provisioning = server.status.provisioning
  return [
    {
      title: 'Identity',
      facts: [
        { label: 'FQDN', value: textOrDash(server.status.fqdn) },
        { label: 'Server ID', value: server.id },
        { label: 'Site', value: siteNameOf(server, sites) },
        { label: 'Provisioner', value: integrationNameOf(server, integrations) },
        { label: 'Provider machine ID', value: server.status.source.providerMachineId },
        { label: 'Addresses', value: server.status.addresses.length ? server.status.addresses.join(', ') : '—' },
        { label: 'Serial number', value: textOrDash(server.status.hardware.serialNumber) },
        { label: 'System UUID', value: textOrDash(server.status.hardware.systemUuid) },
        { label: 'MAC addresses', value: server.status.hardware.macAddresses.length ? server.status.hardware.macAddresses.join(', ') : '—' },
      ],
    },
    {
      title: 'Hardware',
      facts: [
        { label: 'GPU inventory', value: serverGpuProfile(server) },
        { label: 'Architecture', value: textOrDash(server.status.architecture) },
        { label: 'CPU cores', value: formatQuantity(server.status.cpuCores) },
        { label: 'CPU model', value: textOrDash(server.status.cpuModel) },
        { label: 'Memory', value: formatQuantity(server.status.memoryMiB, 'GiB', 1024) },
        { label: 'Storage', value: formatQuantity(server.status.storageGB, 'GB') },
        { label: 'System vendor', value: textOrDash(server.status.systemVendor) },
        { label: 'System product', value: textOrDash(server.status.systemProduct) },
      ],
    },
    {
      title: 'Resource organization',
      facts: [
        { label: 'Pool', value: serverPoolLabel(server.spec.poolId, poolNames) },
        { label: 'Zone', value: textOrDash(server.status.providerZone) },
        { label: 'Provisioner resource pool', value: textOrDash(server.status.providerResourcePool) },
        { label: 'Pod', value: textOrDash(server.status.providerPod) },
        { label: 'Tags', value: sortedServerTags(server).join(', ') || '—' },
      ],
    },
    {
      title: 'Operating system',
      facts: [
        { label: 'Installed image', value: textOrDash(provisioning?.deployedImageName) },
        { label: 'Reported OS', value: textOrDash([provisioning?.osSystem, provisioning?.distroSeries].filter(Boolean).join(' ')) },
        { label: 'Kernel', value: textOrDash(provisioning?.hweKernel) },
        { label: 'Root filesystem', value: provisioning ? (provisioning.ephemeral ? 'RAM (ephemeral)' : 'Disk') : '—' },
      ],
    },
    {
      title: 'Operational context',
      facts: [
        { label: 'Power', value: powerStateLabel(provisioning?.powerState ?? null) },
        { label: 'Health', value: healthPresentation(server.status.health.state).label },
        { label: 'Platform ID', value: textOrDash(server.status.membership?.platformId) },
        { label: 'Platform node', value: textOrDash(server.status.membership?.nodeName) },
        { label: 'Platform role', value: textOrDash(server.status.membership?.role) },
        { label: 'Membership', value: server.status.membership?.state ?? 'Unassigned' },
      ],
    },
    {
      title: 'Freshness',
      facts: [
        { label: 'Last seen', value: server.status.lastSeenAt ? formatDateTime(server.status.lastSeenAt) : 'Never' },
        { label: 'Provisioning observed', value: provisioning?.observedAt ? formatDateTime(provisioning.observedAt) : 'Unobserved' },
        { label: 'Membership observed', value: server.status.membership?.observedAt ? formatDateTime(server.status.membership.observedAt) : 'Unobserved' },
        // Only Up and Down have a sample behind them; Unknown and N/A have no time to show.
        { label: 'Health observed', value: server.status.health.observedAt ? formatDateTime(server.status.health.observedAt) : '—' },
      ],
    },
  ]
}

/** One axis of the fleet summary: its label and its counts in display order. */
interface FleetAxisGroup {
  label: string
  values: ReadonlyArray<readonly [string, number]>
}

/**
 * The fleet summary's `data-tone` (styled in `src/index.css`), most severe first: a Down Server is
 * `critical`; a deployment needing review, or a Server swallow expects to monitor but has no answer
 * for (Unknown), is `attention`, the orange warning tone; N/A raises nothing, because a Server swallow
 * does not monitor is not a problem.
 */
function fleetOverviewTone(facts: ServerFleetFacts): 'critical' | 'attention' | 'normal' {
  if (facts.health.down > 0) return 'critical'
  if (facts.deploymentAttention > 0 || facts.health.unknown > 0) return 'attention'
  return 'normal'
}

/**
 * Scope-wide fleet summary that stays independent from inventory discovery filters. The Health axis
 * counts all four states with the shared labels (Up, Down, Unknown, N/A), so they add up to the
 * total; the tone ({@link fleetOverviewTone}) only adds a cue to those visible counts.
 */
function ServerFleetOverview({ servers }: { servers: readonly Server[] }) {
  const facts = serverFleetFacts(servers)
  const tone = fleetOverviewTone(facts)
  const healthCount = (state: HealthState, count: number) => [healthPresentation(state).label, count] as const
  const groups: FleetAxisGroup[] = [
    { label: 'Inventory', values: [['Total', facts.total], ['Absent', facts.absent]] },
    { label: 'OS deployment', values: [['Verified', facts.deploymentVerified], ['Active', facts.deploymentActive], ['Attention', facts.deploymentAttention]] },
    { label: 'Membership', values: [['Assigned', facts.assigned], ['Unassigned', facts.unassigned]] },
    {
      label: 'Health',
      values: [
        healthCount('up', facts.health.up),
        healthCount('down', facts.health.down),
        healthCount('unknown', facts.health.unknown),
        healthCount('not_applicable', facts.health.notApplicable),
      ],
    },
  ]
  const OverviewIcon = tone === 'normal' ? CircleCheckBig : TriangleAlert
  return (
    <Box as="section" className="sw-server-fleet-overview" data-tone={tone} aria-labelledby="server-fleet-title">
      <div className="sw-server-fleet-overview__lead">
        <span className="sw-server-fleet-overview__icon" aria-hidden><OverviewIcon size={20} /></span>
        <div>
          <Text className="sw-inventory-surface__eyebrow">Infrastructure fleet</Text>
          <Heading as="h2" id="server-fleet-title" size="lg">{facts.total} managed server{facts.total === 1 ? '' : 's'} in scope</Heading>
          <Text color="fg.muted">Independent inventory, Swallow deployment, membership, and health facts.</Text>
        </div>
      </div>
      <div className="sw-server-fleet-overview__axes">
        {groups.map((group) => (
          <section key={group.label} className="sw-server-fleet-axis" aria-label={group.label}>
            <Text className="sw-server-fleet-axis__label">{group.label}</Text>
            <dl>
              {group.values.map(([label, value]) => (
                <div key={label}>
                  <dt>{label}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    </Box>
  )
}

/**
 * GPU-datacenter fleet console. The complete Site snapshot owns overview counts while URL-owned
 * discovery state derives the visible inventory without additional API reads.
 */
export function ServersPage() {
  const { sites: siteRepository, servers: serverRepository, infrastructure } = useApp()
  const { sites, siteId, scopedHref } = useSiteScope()
  const { currentUser } = useAuth()
  // Provisioner Integrations are admin reads (sites-integrations.md); a user who is not an admin sees
  // only the Servers of its Pools and has nothing to connect or add, so they are not read for it.
  const admin = isAdmin(currentUser)
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const paramsKey = searchParams.toString()
  const query = useMemo(() => parseServerInventoryQuery(searchParams), [searchParams])
  const normalizedParams = useMemo(() => normalizeServerInventoryParams(searchParams), [searchParams])
  const [density, setDensity] = useState<ServerDensity>(readDensityPreference)
  const [pageSize, setPageSize] = useState(readPageSizePreference)
  const [selectionState, setSelectionState] = useState<ServerSelectionState>({ filterKey: '', ids: new Set() })
  const [collapsedGroups, setCollapsedGroups] = useState<ReadonlySet<string>>(new Set())
  // Keyed by the Site scope it was read for, so a scope change never shows the previous Site's
  // provisioners (or decides the empty state) before its own read returns.
  const [provisionerState, setProvisionerState] = useState<{ siteKey: string | null; items: Integration[] }>({ siteKey: null, items: [] })
  const [addingServers, setAddingServers] = useState(false)
  const [deleteTargets, setDeleteTargets] = useState<Server[] | null>(null)
  const [releaseTargets, setReleaseTargets] = useState<ServerActionTarget[] | null>(null)
  const [tagEditorTargets, setTagEditorTargets] = useState<Server[] | null>(null)
  const [poolTargets, setPoolTargets] = useState<Server[] | null>(null)
  const [managingTags, setManagingTags] = useState(false)
  const [lastActionResult, setLastActionResult] = useState<ServerActionRunResult | null>(null)
  const [resultDialogOpen, setResultDialogOpen] = useState(false)
  const [pendingLockAction, setPendingLockAction] = useState<{
    action: 'lock' | 'unlock'
    targets: readonly Server[]
    skipped: readonly Server[]
  } | null>(null)
  const [pendingPowerOff, setPendingPowerOff] = useState<{
    targets: readonly Server[]
    ramTargets: readonly Server[]
  } | null>(null)
  const [deploymentTargets, setDeploymentTargets] = useState<Server[] | null>(null)
  const siteKey = siteId ?? ''
  const provisionersLoaded = !admin || provisionerState.siteKey === siteKey
  const provisioners = provisionersLoaded ? provisionerState.items : EMPTY_INTEGRATIONS
  // The tag manager acts on one Site's provisioner at a time, so it offers the Sites in scope that
  // have an enabled one (the same provisioner the tag list reads).
  const tagManagerSites = useMemo<TagManagerSite[]>(() => {
    const withProvisioner = new Set(provisioners.filter((item) => item.enabled).map((item) => item.siteId))
    return sites
      .filter((site) => withProvisioner.has(site.id))
      .map((site) => ({ id: site.id, name: site.name }))
  }, [provisioners, sites])
  const inspectionAttention = useInspectionAttention({ siteId })
  const [followedServers, setFollowedServers] = useState<{ siteKey: string; ids: readonly string[] }>({ siteKey, ids: [] })
  const followedServerIds = followedServers.siteKey === siteKey ? followedServers.ids : EMPTY_SERVER_IDS
  const legacyGroupChecked = useRef(false)
  useEffect(() => {
    const state = location.state as { followServerIds?: unknown } | null
    const ids = Array.isArray(state?.followServerIds)
      ? state.followServerIds.filter((value): value is string => typeof value === 'string')
      : []
    if (ids.length === 0) return
    const handle = window.setTimeout(() => {
      setFollowedServers({ siteKey, ids })
      navigate(
        { pathname: location.pathname, search: location.search },
        { replace: true, state: null },
      )
    }, 0)
    return () => window.clearTimeout(handle)
  }, [location.pathname, location.search, location.state, navigate, siteKey])


  const updateParams = useCallback((
    update: (next: URLSearchParams) => void,
    options: { replace?: boolean; clearSelection?: boolean } = {},
  ) => {
    const next = new URLSearchParams(paramsKey)
    update(next)
    setSearchParams(next, { replace: options.replace })
    if (options.clearSelection) setSelectionState({ filterKey: '', ids: new Set() })
  }, [paramsKey, setSearchParams])

  useEffect(() => {
    if (normalizedParams.toString() === paramsKey) return
    setSearchParams(normalizedParams, { replace: true })
  }, [normalizedParams, paramsKey, setSearchParams])

  useEffect(() => {
    if (legacyGroupChecked.current) return
    if (searchParams.has('group')) {
      legacyGroupChecked.current = true
      return
    }
    const legacy = readPreference<string>(LEGACY_GROUP_KEY, 'none')
    if (!GROUP_OPTIONS.some((option) => option.value === legacy) || legacy === 'none') {
      legacyGroupChecked.current = true
      return
    }
    const handle = setTimeout(() => {
      legacyGroupChecked.current = true
      updateParams((next) => next.set('group', legacy), { replace: true })
    }, 0)
    return () => clearTimeout(handle)
  }, [searchParams, updateParams])

  const commitSearch = useCallback((value: string) => {
    const q = value.trim()
    updateParams((next) => {
      if (q) next.set('q', q)
      else next.delete('q')
      next.delete('page')
    }, { replace: true, clearSelection: true })
  }, [updateParams])

  const workingSetQuery = useMemo(() => ({ siteId, includeAbsent: true }), [siteId])
  const { state, reload, isRefreshing, streamStatus } = useServerWorkingSet(workingSetQuery)
  const workingSet = state.status === 'ready' ? state.data.servers : EMPTY_SERVERS
  // The Pool catalog names each Server's swallow Pool; any signed-in user may read it
  // (infrastructure.md). Until it answers, or if it fails, a Pool shows its id.
  const poolCatalog = useAsyncData(() => infrastructure.listPools(), [infrastructure], { unavailableStatuses: [] })
  const poolNames = useMemo<ReadonlyMap<string, string>>(
    () => new Map(poolCatalog.status === 'ready' ? poolCatalog.data.map((pool) => [pool.id, pool.name]) : []),
    [poolCatalog],
  )
  const platformNames = usePlatformNames(siteId, workingSet)
  const bulk = useServerBulkActions()

  useEffect(() => {
    if (!admin) return
    let cancelled = false
    const key = siteId ?? ''
    siteRepository.listIntegrations({ siteId, kind: 'provisioner' })
      .then((items) => {
        if (!cancelled) setProvisionerState({ siteKey: key, items })
      })
      .catch(() => {
        // A failed read reads as "none known": sync warnings disappear and the empty state
        // offers to connect a provisioner, which the Integrations page then shows accurately.
        if (!cancelled) setProvisionerState({ siteKey: key, items: [] })
      })
    return () => {
      cancelled = true
    }
  }, [admin, siteId, siteRepository])


  const activeProjectionTargetKey = useMemo(() => workingSet
    .filter((server) => isServerChanging(server))
    .map((server) => server.id)
    .sort()
    .join(','), [workingSet])
  const pollTargetKey = useMemo(() => {
    const active = activeProjectionTargetKey ? activeProjectionTargetKey.split(',') : []
    return Array.from(new Set([...active, ...followedServerIds])).sort().join(',')
  }, [activeProjectionTargetKey, followedServerIds])

  useEffect(() => {
    if (!pollTargetKey) return
    const targetIds = pollTargetKey.split(',')
    let cancelled = false
    let attempts = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    const tick = async () => {
      await refreshServerProjections(serverRepository, targetIds)
      if (cancelled) return
      if (followedServerIds.length > 0) reload()
      attempts += 1
      if (attempts < MAX_DEPLOYMENT_POLL_ATTEMPTS) {
        timer = setTimeout(() => void tick(), DEPLOYMENT_POLL_INTERVAL_MS)
      }
    }
    void tick()
    return () => {
      cancelled = true
      if (timer !== undefined) clearTimeout(timer)
    }
  }, [followedServerIds.length, pollTargetKey, reload, serverRepository])

  useEffect(() => {
    if (followedServerIds.length === 0) return
    const handle = setTimeout(() => {
      setFollowedServers({ siteKey, ids: [] })
    }, MUTATION_FOLLOW_WINDOW_MS)
    return () => clearTimeout(handle)
  }, [followedServerIds, siteKey])

  const visibleServers = useMemo(() => workingSet.filter((server) => matchesServerInventoryQuery(server, query)), [query, workingSet])
  const sortedServers = useMemo(() => [...visibleServers].sort((left, right) => (
    compareServerInventory(left, right, query.sort, query.direction, poolNames)
  )), [poolNames, query.direction, query.sort, visibleServers])
  const totalPages = Math.max(1, Math.ceil(sortedServers.length / pageSize))
  const safePage = Math.min(query.page, totalPages)
  const pageItems = useMemo(() => sortedServers.slice((safePage - 1) * pageSize, safePage * pageSize), [pageSize, safePage, sortedServers])

  useEffect(() => {
    if (state.status !== 'ready' || query.page === safePage) return
    const handle = setTimeout(() => {
      updateParams((next) => {
        if (safePage > 1) next.set('page', String(safePage))
        else next.delete('page')
      }, { replace: true })
    }, 0)
    return () => clearTimeout(handle)
  }, [query.page, safePage, state.status, updateParams])

  const facets = useMemo<ServerFacetOptions>(() => ({
    provisioning: facetOptions(workingSet, (server) => server.status.provisioning ? [server.status.provisioning.state] : [], query.provisioning),
    // GPU facets represent workload accelerator capacity. Display controllers remain inventory
    // detail, but cannot make a Server GPU-equipped or add misleading accelerator facet values.
    gpuVendor: facetOptions(workingSet, (server) => serverGPUsByKind(server, 'compute').map((gpu) => gpu.vendor), query.gpuVendors),
    gpuModel: facetOptions(workingSet, (server) => serverGPUsByKind(server, 'compute').map((gpu) => gpu.model), query.gpuModels),
    architecture: facetOptions(workingSet, (server) => [server.status.architecture || 'unknown'], query.architectures),
    systemVendor: facetOptions(workingSet, (server) => [server.status.systemVendor || 'unknown'], query.systemVendors),
    systemProduct: facetOptions(workingSet, (server) => [server.status.systemProduct || 'unknown'], query.systemProducts),
    zone: facetOptions(workingSet, (server) => [server.status.providerZone || 'unknown'], query.zones),
    pool: facetOptions(workingSet, (server) => [serverPoolValue(server)], query.pools, (value) => serverPoolLabel(value, poolNames)),
    tag: facetOptions(workingSet, (server) => server.status.tags, query.tags),
  }), [poolNames, query, workingSet])

  const filterParams = new URLSearchParams(paramsKey)
  for (const key of ['group', 'sort', 'dir', 'page']) filterParams.delete(key)
  const filterKey = `${siteId ?? ''}|${filterParams.toString()}`
  const selected = selectionState.filterKey === filterKey ? selectionState.ids : new Set<string>()
  const updateSelection = useCallback((update: (current: ReadonlySet<string>) => ReadonlySet<string>) => {
    setSelectionState((previous) => ({
      filterKey,
      ids: update(previous.filterKey === filterKey ? previous.ids : new Set()),
    }))
  }, [filterKey])
  const toggleOne = useCallback((id: string) => {
    updateSelection((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }, [updateSelection])
  const setMany = useCallback((ids: string[], checked: boolean) => {
    updateSelection((current) => {
      const next = new Set(current)
      ids.forEach((id) => checked ? next.add(id) : next.delete(id))
      return next
    })
  }, [updateSelection])
  const clearSelection = useCallback(() => setSelectionState({ filterKey, ids: new Set() }), [filterKey])

  const pageIds = pageItems.map((server) => server.id)
  const allPageSelected = pageIds.length > 0 && pageIds.every((id) => selected.has(id))
  const somePageSelected = pageIds.some((id) => selected.has(id))
  const actionTargets = workingSet.filter((server) => selected.has(server.id))
  const targetIntegrations = new Set(actionTargets.map((server) => server.status.source.integrationId))
  const targetSites = new Set(actionTargets.map((server) => server.status.source.siteId))
  const targetsOperable = actionTargets.every((server) => canOperatePool(currentUser, server.spec.poolId))
  const deployDisabledReason = !targetsOperable
    ? 'Only an owner of every selected Server’s Pool can deploy them.'
    : selected.size > 100
    ? 'Deploy OS supports at most 100 Servers.'
    : actionTargets.some((server) => server.status.absent)
      ? 'Absent Servers cannot be deployed.'
      : actionTargets.some((server) => server.status.provisioning?.locked)
        ? 'Unlock every selected Server before deployment.'
        : actionTargets.some((server) => server.status.provisioning?.state !== 'ready')
          ? 'Every selected Server must be ready.'
          : targetSites.size > 1
            ? 'Selected Servers must belong to the same Site.'
            : targetIntegrations.size > 1
            ? 'Selected Servers must use the same provisioner integration.'
            : undefined

  const deploySelected = () => setDeploymentTargets(actionTargets)

  const runAction = useCallback(async (action: ServerMenuAction, ids: string[], confirmed = false) => {
    if (!ids.length) return
    const targets = ids
      .map((id) => workingSet.find((server) => server.id === id))
      .filter((server): server is Server => Boolean(server))
    const availability = serverActionAvailability(action, targets, { platformNames })
    if (availability.disabledReason) return
    if ((action === 'lock' || action === 'unlock') && !confirmed) {
      setPendingLockAction({ action, targets: availability.eligible, skipped: availability.skipped })
      return
    }
    const eligibleIds = availability.eligible.map((server) => server.id)
    if (action === 'delete') {
      if (availability.eligible.length > 0) setDeleteTargets([...availability.eligible])
      return
    }
    const actionTargets = eligibleIds.map((id) => {
      const server = workingSet.find((item) => item.id === id)
      return { serverId: id, serverName: server ? serverDisplayName(server) : id }
    })
    if (action === 'release') {
      setReleaseTargets(actionTargets)
      return
    }
    if (action === 'recover') {
      await bulk.recover(actionTargets, availability.eligible[0]?.status.source.siteId)
      clearSelection()
      setFollowedServers({ siteKey, ids: eligibleIds })
      reload()
      return
    }
    if (action === 'power-off' && !confirmed) {
      const ramTargets = availability.eligible.filter(isRamDeploy)
      if (ramTargets.length > 0) {
        setPendingPowerOff({ targets: availability.eligible, ramTargets })
        return
      }
    }
    const result = await bulk.run(action, actionTargets)
    setLastActionResult(result)
    setResultDialogOpen(failedServerActionOutcomes(result).length > 0)
    clearSelection()
    reload()
  }, [bulk, clearSelection, platformNames, reload, siteKey, workingSet])

  const confirmRelease = useCallback(async (input: ReleaseServerInput) => {
    if (!releaseTargets?.length) return
    const releasedIds = releaseTargets.map((target) => target.serverId)
    // A release batch is single-Site (the API refuses a cross-Site one), so the first target's
    // Site scopes the toast's Workflow link.
    const releaseSiteId = workingSet.find((server) => server.id === releasedIds[0])?.status.source.siteId
    await bulk.release(releaseTargets, input, releaseSiteId)
    clearSelection()
    setFollowedServers({ siteKey, ids: releasedIds })
    reload()
  }, [bulk, clearSelection, releaseTargets, reload, siteKey, workingSet])

  const setLens = (view: ServerView) => {
    updateParams((next) => {
      if (view === 'all') next.delete('view')
      else next.set('view', view)
      next.delete('provisioning')
      next.delete('page')
    }, { clearSelection: true })
  }
  const setSingleFilter = (key: string, value: string, fallback = 'any') => {
    updateParams((next) => {
      if (value === fallback) next.delete(key)
      else next.set(key, value)
      next.delete('page')
    }, { clearSelection: true })
  }
  const setMultiFilter = (key: string, values: readonly string[]) => {
    updateParams((next) => {
      next.delete(key)
      values.forEach((value) => next.append(key, value))
      if (key === 'provisioning') next.delete('view')
      next.delete('page')
    }, { clearSelection: true })
  }
  const clearFilters = () => {
    updateParams((next) => {
      for (const key of [
        'q', 'view', 'provisioning', 'health', 'membership', 'gpu', 'gpuVendor', 'gpuModel',
        'architecture', 'systemVendor', 'systemProduct', 'zone', 'pool', 'tag', 'lock',
        'includeAbsent', 'page',
      ]) next.delete(key)
    }, { clearSelection: true })
  }

  const staleProvisioners = provisioners.filter((integration) => integration.sync.lastError !== null)
  const lastActionFailures = lastActionResult ? failedServerActionOutcomes(lastActionResult) : []
  const rangeStart = pageItems.length > 0 ? (safePage - 1) * pageSize + 1 : 0
  const rangeEnd = pageItems.length > 0 ? rangeStart + pageItems.length - 1 : 0
  const summary = state.status === 'ready' ? (
    <div className="sw-server-inventory-summary">
      <span>{sortedServers.length === 0 ? 'Showing 0 servers' : `Showing ${rangeStart}–${rangeEnd} of ${sortedServers.length} servers`}</span>
      <span className="sw-server-live-state" data-state={streamStatus}>
        <span className="sw-server-live-dot" aria-hidden />
        {streamStatus === 'connected'
          ? 'Live'
          : streamStatus === 'closed'
            ? `Live updates unavailable · refreshed ${formatRelative(state.refreshedAt)}`
            : `${streamStatus === 'connecting' ? 'Connecting' : 'Reconnecting'} · refreshed ${formatRelative(state.refreshedAt)}`}
      </span>
    </div>
  ) : state.status === 'error' ? 'Server inventory unavailable' : 'Loading Server inventory'

  if (state.status === 'error') {
    return (
      <div className="console-page sw-servers-page">
        <PageHeader title="Servers" subtitle="Discover hardware inventory and operate Server lifecycle across the datacenter." />
        <ErrorState message={state.message} requestId={state.requestId} onRetry={reload} />
      </div>
    )
  }

  return (
    <div className="console-page sw-servers-page">
      <PageHeader
        title="Servers"
        subtitle="Discover GPU and hardware inventory, then operate provisioning and runtime signals from one fleet control plane."
        metadata={activeProjectionTargetKey ? <Badge colorPalette="blue" variant="subtle">Updating servers…</Badge> : undefined}
        // Two header commands no longer fit beside the title on a phone.
        stackActionsOnMobile
        actions={
          <>
            <Button variant="outline" loading={isRefreshing} onClick={reload}>
              <RefreshCw size={16} />
              Refresh
            </Button>
            {tagManagerSites.length > 0 && (
              <Button variant="outline" onClick={() => setManagingTags(true)}>
                <Tags size={16} />
                Manage tags
              </Button>
            )}
            {provisioners.length > 0 && (
              <Button colorPalette="brand" onClick={() => setAddingServers(true)}>
                <Plus size={16} />
                Add servers
              </Button>
            )}
          </>
        }
      />
      {addingServers && <AddServersDialog provisioners={provisioners} servers={workingSet} onClose={() => setAddingServers(false)} />}
      {managingTags && (
        <ServerTagManager sites={tagManagerSites} onClose={() => setManagingTags(false)} onChanged={reload} />
      )}
      <InspectionAttentionAlert
        operations={inspectionAttention}
        onView={(operationId) => navigate(scopedHref(operationId
          ? `/workflows/${operationId}`
          : `/workflows?kind=${INSPECT_HARDWARE_WORKFLOW_KIND}&status=requires_attention`))}
        onConfigurePower={(serverId) => navigate(scopedHref(`/servers/${serverId}/summary`))}
      />

      {state.status === 'ready' && state.refreshError && (
        <Alert status="warning" title="Couldn't refresh the Server inventory" actions={<Button variant="plain" size="sm" onClick={reload}>Retry</Button>}>
          Showing the last complete snapshot while live patches remain available.
        </Alert>
      )}
      {staleProvisioners.map((integration) => (
        <div key={integration.id} className="sw-inline-warning">
          <strong>{integration.name} sync failed</strong>
          <span>{integration.sync.lastError}</span>
        </div>
      ))}
      {lastActionResult && lastActionFailures.length > 0 && (
        <Alert
          status={lastActionResult.succeeded > 0 ? 'warning' : 'error'}
          title={actionLabel(lastActionResult.action) + (lastActionResult.succeeded > 0 ? ' partially accepted' : ' failed')}
          actions={
            <HStack gap="1">
              <Button variant="plain" size="sm" onClick={() => setResultDialogOpen(true)}>View details</Button>
              <Button variant="plain" size="sm" onClick={() => setLastActionResult(null)}>Dismiss</Button>
            </HStack>
          }
        >
          {lastActionFailures.length === 1
            ? `${lastActionFailures[0].serverName}: ${lastActionFailures[0].message}`
            : `${lastActionResult.succeeded} accepted; ${lastActionFailures.length} failed.`}
        </Alert>
      )}

      {(state.status === 'loading' || (state.status === 'ready' && workingSet.length === 0 && !provisionersLoaded)) && <LoadingState rows={8} />}
      {/* The empty inventory explains how to add Servers. Only a scope without any provisioner
          sends the user to connect one, because Servers can only come from a provisioner. A user
          who is not an admin can do neither: it sees the Servers of its Pools, so it is told only
          that none is available to it. */}
      {state.status === 'ready' && workingSet.length === 0 && provisionersLoaded && (
        !admin ? (
          <EmptyState
            title="No servers available"
            message="Servers appear here when an admin places them in a Pool you belong to."
          />
        ) : provisioners.length > 0 ? (
          <EmptyState
            title="No servers yet"
            action={{ label: 'Add servers', onClick: () => setAddingServers(true) }}
          />
        ) : (
          <EmptyState
            title="No provisioner connected"
            message="Servers come from a provisioner such as MAAS."
            action={{ label: 'Connect a provisioner', onClick: () => navigate(scopedHref('/infrastructure/integrations')) }}
          />
        )
      )}
      {state.status === 'ready' && workingSet.length > 0 && (
        <>
          <ServerFleetOverview servers={workingSet} />
          <InventorySurface
            headingId="server-inventory-title"
            eyebrow="Infrastructure inventory"
            title="Server fleet"
            summary={summary}
            className="sw-server-inventory"
            toolbar={
              <div className="sw-server-toolbar-layout">
                <DebouncedSearchInput
                  value={query.q}
                  onCommit={commitSearch}
                  placeholder="Search name, address, tag, or GPU"
                  aria-label="Search Servers"
                  maxW="28rem"
                  size="md"
                />
                <Flex className="sw-server-view-filters" align="center" gap="2" wrap="wrap">
                  <Flex as="div" className="sw-platform-filter-group" role="group" aria-label="Filter Server operational view">
                    {SERVER_VIEWS.map((view) => (
                      <Button
                        key={view.value}
                        className="sw-platform-filter-chip"
                        variant="plain"
                        size="sm"
                        aria-pressed={query.view === view.value}
                        data-active={query.view === view.value || undefined}
                        onClick={() => setLens(view.value)}
                      >
                        {view.label}
                      </Button>
                    ))}
                  </Flex>
                  <PopoverButton
                    title="Server filters"
                    trigger={
                      <Button variant="outline" size="sm">
                        <Filter size={16} />
                        Filters
                        {activeAdvancedFilterCount(query) > 0 && <Badge variant="subtle">{activeAdvancedFilterCount(query)}</Badge>}
                      </Button>
                    }
                  >
                    <ServerFilterPanel
                      query={query}
                      options={facets}
                      onSingle={setSingleFilter}
                      onMulti={setMultiFilter}
                      onIncludeAbsent={(checked) => setSingleFilter('includeAbsent', checked ? 'true' : '', '')}
                      onClear={clearFilters}
                    />
                  </PopoverButton>
                  <PopoverButton
                    title="Display options"
                    trigger={<Button variant="outline" size="sm"><SlidersHorizontal size={16} />Display</Button>}
                  >
                    <DisplayPanel
                      group={query.group}
                      sort={query.sort}
                      direction={query.direction}
                      density={density}
                      pageSize={pageSize}
                      onGroup={(value) => {
                        updateParams((next) => {
                          if (value === 'none') next.delete('group')
                          else next.set('group', value)
                          next.delete('page')
                        })
                        setCollapsedGroups(new Set())
                      }}
                      onSort={(value) => updateParams((next) => {
                        if (value === 'priority') {
                          next.delete('sort')
                          next.delete('dir')
                        } else {
                          next.set('sort', value)
                        }
                        next.delete('page')
                      })}
                      onDirection={(value) => updateParams((next) => {
                        if (value === 'desc') next.set('dir', 'desc')
                        else next.delete('dir')
                        next.delete('page')
                      })}
                      onDensity={(value) => {
                        setDensity(value)
                        writePreference(DENSITY_KEY, value)
                      }}
                      onPageSize={(value) => {
                        setPageSize(value)
                        writePreference(PAGE_SIZE_KEY, value)
                        updateParams((next) => next.delete('page'))
                      }}
                    />
                  </PopoverButton>
                </Flex>
              </div>
            }
          >
            <SelectionToolbar count={selected.size} onClear={clearSelection}>
              <Tooltip content={deployDisabledReason ?? 'Deploy one OS configuration to the selected Servers'}>
                <span>
                  <Button colorPalette="brand" size="sm" disabled={Boolean(deployDisabledReason)} onClick={deploySelected}>
                    <UploadCloud size={16} />Deploy OS
                  </Button>
                </span>
              </Tooltip>
              {targetsOperable && <Button variant="outline" size="sm" onClick={() => setTagEditorTargets(actionTargets)}><Tags size={16} />Edit tags</Button>}
              {admin && <Button variant="outline" size="sm" onClick={() => setPoolTargets(actionTargets)}><UsersRound size={16} />Set pool</Button>}
              <ServerTakeActionMenu
                targets={actionTargets}
                includeSingleOnly={false}
                busy={bulk.running}
                trigger="take-action"
                size="sm"
                platformNames={platformNames}
                onAction={(action) => void runAction(action, [...selected])}
              />
              {selected.size < visibleServers.length && (
                <Button variant="plain" size="sm" onClick={() => setMany(visibleServers.map((server) => server.id), true)}>
                  Select all {visibleServers.length} matches
                </Button>
              )}
              {deployDisabledReason && <span className="sw-action-reason">{deployDisabledReason}</span>}
            </SelectionToolbar>

            {sortedServers.length === 0 ? (
              <div className="sw-server-filter-empty">
                <EmptyState
                  title={!hasServerInventoryFilters(query) && workingSet.every((server) => server.status.absent) ? 'No current Servers' : 'No matching Servers'}
                  message={!hasServerInventoryFilters(query) && workingSet.every((server) => server.status.absent)
                    ? 'Every retained projection is currently absent from provider inventory.'
                    : 'Adjust the discovery search or operational facets to see other Servers.'}
                  action={!hasServerInventoryFilters(query) && workingSet.every((server) => server.status.absent)
                    ? { label: 'Include absent', onClick: () => setSingleFilter('includeAbsent', 'true', '') }
                    : { label: 'Clear filters', onClick: clearFilters }}
                />
              </div>
            ) : (
              <>
                <ResponsiveDataView
                  desktop={
                    <StickyTableFrame>
                      <Table.Root size={density === 'compact' ? 'sm' : 'md'} aria-label="Servers" className="sw-server-inventory-table">
                        <Table.Header>
                          <Table.Row>
                            <Table.ColumnHeader className="sw-cell-center sw-col-select" aria-label="Row selection">
                              <Checkbox
                                id="select-page"
                                aria-label="Select all on this page"
                                checked={allPageSelected ? true : somePageSelected ? 'indeterminate' : false}
                                onCheckedChange={() => setMany(pageIds, !allPageSelected)}
                              />
                            </Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-cell-center sw-col-details" aria-label="Row details" />
                            <Table.ColumnHeader className="sw-server-col--power">Power</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--health">Health</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--identity">Server</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--network">Network</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--deployment">Deployment</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--hardware">Hardware</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--zone">Zone</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-col--pool">Pool</Table.ColumnHeader>
                            <Table.ColumnHeader className="sw-server-row-actions" aria-label="Server actions" />
                          </Table.Row>
                        </Table.Header>
                        <Table.Body>
                          {renderGroups(pageItems, query.group, poolNames).map((group) => (
                            <ServerGroupRows
                              key={group.key || 'all'}
                              group={group}
                              grouped={query.group !== 'none'}
                              collapsed={collapsedGroups.has(group.key)}
                              selected={selected}
                              sites={sites}
                              integrations={provisioners}
                              scopedHref={scopedHref}
                              platformNames={platformNames}
                              poolNames={poolNames}
                              onCollapse={() => setCollapsedGroups((current) => {
                                const next = new Set(current)
                                if (next.has(group.key)) next.delete(group.key)
                                else next.add(group.key)
                                return next
                              })}
                              onToggleOne={toggleOne}
                              onToggleGroup={setMany}
                              onAction={(action, id) => void runAction(action, [id])}
                              onDeploy={(server) => setDeploymentTargets([server])}
                              onEditTags={(server) => setTagEditorTargets([server])}
                              onSetPool={admin ? (server) => setPoolTargets([server]) : undefined}
                            />
                          ))}
                        </Table.Body>
                      </Table.Root>
                    </StickyTableFrame>
                  }
                  mobile={
                    <div className="sw-server-card-list" aria-label="Servers">
                      {renderGroups(pageItems, query.group, poolNames).map((group) => (
                        <section key={group.key || 'all'}>
                          {query.group !== 'none' && (
                            <HStack className="sw-server-mobile-group" gap="2">
                              <Text fontWeight="semibold">{group.label}</Text><Badge variant="subtle">{group.items.length}</Badge>
                            </HStack>
                          )}
                          <div className="sw-resource-card-list">
                            {group.items.map((server) => (
                              <ServerMobileCard
                                key={server.id}
                                server={server}
                                checked={selected.has(server.id)}
                                sites={sites}
                                integrations={provisioners}
                                scopedHref={scopedHref}
                                platformNames={platformNames}
                                poolNames={poolNames}
                                onToggle={() => toggleOne(server.id)}
                                onAction={(action) => void runAction(action, [server.id])}
                                onDeploy={() => setDeploymentTargets([server])}
                                onEditTags={() => setTagEditorTargets([server])}
                                onSetPool={admin ? () => setPoolTargets([server]) : undefined}
                              />
                            ))}
                          </div>
                        </section>
                      ))}
                    </div>
                  }
                />
                <div className="sw-server-pagination">
                  <Pagination
                    total={totalPages}
                    value={safePage}
                    onChange={(page) => updateParams((next) => {
                      if (page > 1) next.set('page', String(page))
                      else next.delete('page')
                    })}
                  />
                </div>
              </>
            )}
          </InventorySurface>
        </>
      )}

      {releaseTargets && <ServerReleaseDialog targets={releaseTargets} onClose={() => setReleaseTargets(null)} onRelease={confirmRelease} />}
      {tagEditorTargets && (
        <ServerTagEditor
          servers={tagEditorTargets}
          onClose={() => setTagEditorTargets(null)}
          onSaved={() => {
            clearSelection()
            reload()
          }}
        />
      )}
      {poolTargets && (
        <ServerPoolDialog
          servers={poolTargets}
          platformNames={platformNames}
          onClose={() => setPoolTargets(null)}
          onChanged={(movedIds) => {
            updateSelection((current) => new Set([...current].filter((id) => !movedIds.includes(id))))
            reload()
          }}
        />
      )}
      {lastActionResult && resultDialogOpen && <ServerActionResultDialog result={lastActionResult} onClose={() => setResultDialogOpen(false)} />}
      {deleteTargets && (
        <ServerDeleteDialog
          targets={deleteTargets}
          onClose={() => setDeleteTargets(null)}
          onDeleted={(result) => {
            setDeleteTargets(null)
            clearSelection()
            reload()
            if (failedServerActionOutcomes(result).length > 0) {
              setLastActionResult(result)
              setResultDialogOpen(true)
            }
          }}
        />
      )}
      {deploymentTargets && deploymentTargets.length > 0 && (
        <DeployOSDialog
          context={{
            kind: 'fixed-targets',
            siteId: deploymentTargets[0].status.source.siteId,
            targets: deploymentTargets,
          }}
          onClose={() => setDeploymentTargets(null)}
          onLaunched={(_operationId, targetIds) => {
            setDeploymentTargets(null)
            clearSelection()
            setFollowedServers({ siteKey, ids: targetIds })
            reload()
          }}
        />
      )}
      {pendingLockAction && (
        <ServerLockDialog
          action={pendingLockAction.action}
          targets={pendingLockAction.targets}
          skipped={pendingLockAction.skipped}
          busy={bulk.running}
          onClose={() => setPendingLockAction(null)}
          onConfirm={() => {
            const pending = pendingLockAction
            setPendingLockAction(null)
            void runAction(pending.action, pending.targets.map((server) => server.id), true)
          }}
        />
      )}
      {pendingPowerOff && (
        <ServerPowerOffWarningDialog
          ramTargets={pendingPowerOff.ramTargets}
          totalTargets={pendingPowerOff.targets.length}
          busy={bulk.running}
          onClose={() => setPendingPowerOff(null)}
          onConfirm={() => {
            const pending = pendingPowerOff
            setPendingPowerOff(null)
            void runAction('power-off', pending.targets.map((server) => server.id), true)
          }}
        />
      )}
    </div>
  )
}

/** Popover-backed toolbar control shared by the filter and display panels. */
function PopoverButton({ title, trigger, children }: { title: string; trigger: ReactNode; children: ReactNode }) {
  return (
    <Popover.Root positioning={{ placement: 'bottom-end' }}>
      <Popover.Trigger asChild>{trigger}</Popover.Trigger>
      <Portal>
        <Popover.Positioner>
          <Popover.Content className="sw-server-popover">
            <Popover.Arrow />
            <Popover.Header fontWeight="semibold">{title}</Popover.Header>
            <Popover.Body>{children}</Popover.Body>
          </Popover.Content>
        </Popover.Positioner>
      </Portal>
    </Popover.Root>
  )
}

function updateValues(values: readonly string[], value: string, checked: boolean): string[] {
  return checked ? [...values, value] : values.filter((item) => item !== value)
}

/** One exact multi-select facet with stable occurrence counts. */
function FilterOptions({
  title,
  param,
  values,
  selected,
  onChange,
}: {
  title: string
  param: string
  values: FilterOption[]
  selected: readonly string[]
  onChange: (key: string, next: readonly string[]) => void
}) {
  if (values.length === 0) return null
  return (
    <fieldset className="sw-filter-group">
      <legend>{title}</legend>
      {values.map((option) => (
        <Checkbox
          key={option.value}
          id={`server-filter-${param}-${controlId(option.value)}`}
          checked={selected.includes(option.value)}
          onCheckedChange={(checked) => onChange(param, updateValues(selected, option.value, checked))}
        >
          {`${option.label} (${option.count})`}
        </Checkbox>
      ))}
    </fieldset>
  )
}

/** Advanced operational and hardware facets; quick lenses remain in the main toolbar. */
function ServerFilterPanel({
  query,
  options,
  onSingle,
  onMulti,
  onIncludeAbsent,
  onClear,
}: {
  query: ServerInventoryQuery
  options: ServerFacetOptions
  onSingle: (key: string, value: string, fallback?: string) => void
  onMulti: (key: string, values: readonly string[]) => void
  onIncludeAbsent: (checked: boolean) => void
  onClear: () => void
}) {
  return (
    <div className="sw-server-filter-panel">
      <div className="sw-server-filter-panel__selects">
        <fieldset className="sw-filter-group">
          <legend>Health</legend>
          <Select value={query.health} aria-label="Filter Server health" size="sm" onChange={(value) => onSingle('health', value)} options={HEALTH_FILTER_OPTIONS} />
        </fieldset>
        <fieldset className="sw-filter-group">
          <legend>Membership</legend>
          <Select value={query.membership} aria-label="Filter Platform membership" size="sm" onChange={(value) => onSingle('membership', value)} options={[
            { value: 'any', label: 'Any membership' },
            { value: 'assigned', label: 'Assigned' },
            { value: 'unassigned', label: 'Unassigned' },
          ]} />
        </fieldset>
        <fieldset className="sw-filter-group">
          <legend>GPU presence</legend>
          <Select value={query.gpu} aria-label="Filter GPU presence" size="sm" onChange={(value) => onSingle('gpu', value)} options={[
            { value: 'any', label: 'Any hardware' },
            { value: 'present', label: 'GPU equipped' },
            { value: 'none', label: 'CPU only' },
          ]} />
        </fieldset>
        <fieldset className="sw-filter-group">
          <legend>Protection</legend>
          <Select value={query.lock} aria-label="Filter Server lock" size="sm" onChange={(value) => onSingle('lock', value)} options={[
            { value: 'any', label: 'Any protection' },
            { value: 'locked', label: 'Locked' },
            { value: 'unlocked', label: 'Unlocked' },
          ]} />
        </fieldset>
        <fieldset className="sw-filter-group">
          <legend>Provisioner sync</legend>
          <Select value={query.sync} aria-label="Filter provisioner sync" size="sm" onChange={(value) => onSingle('sync', value)} options={[
            { value: 'any', label: 'Any sync state' },
            { value: 'out-of-sync', label: 'Out of sync' },
            { value: 'attention', label: 'Needs attention' },
            { value: 'drifted', label: 'Drift detected' },
            { value: 'applying', label: 'Applying' },
            { value: 'held', label: 'Held' },
          ]} />
        </fieldset>
      </div>
      <Checkbox id="include-absent" checked={query.includeAbsent} onCheckedChange={onIncludeAbsent}>Include absent projections</Checkbox>
      <FilterOptions title="GPU vendor" param="gpuVendor" values={options.gpuVendor} selected={query.gpuVendors} onChange={onMulti} />
      <FilterOptions title="GPU model" param="gpuModel" values={options.gpuModel} selected={query.gpuModels} onChange={onMulti} />
      <FilterOptions title="Architecture" param="architecture" values={options.architecture} selected={query.architectures} onChange={onMulti} />
      <FilterOptions title="System vendor" param="systemVendor" values={options.systemVendor} selected={query.systemVendors} onChange={onMulti} />
      <FilterOptions title="System product" param="systemProduct" values={options.systemProduct} selected={query.systemProducts} onChange={onMulti} />
      <FilterOptions title="Zone" param="zone" values={options.zone} selected={query.zones} onChange={onMulti} />
      <FilterOptions title="Pool" param="pool" values={options.pool} selected={query.pools} onChange={onMulti} />
      <FilterOptions title="Tags" param="tag" values={options.tag} selected={query.tags} onChange={onMulti} />
      <Button variant="plain" size="sm" onClick={onClear}>Clear filters</Button>
    </div>
  )
}

/** Local readability and URL-owned grouping/sorting controls. */
function DisplayPanel({
  group,
  sort,
  direction,
  density,
  pageSize,
  onGroup,
  onSort,
  onDirection,
  onDensity,
  onPageSize,
}: {
  group: ServerInventoryGroup
  sort: ServerInventorySort
  direction: ServerInventoryDirection
  density: ServerDensity
  pageSize: number
  onGroup: (value: ServerInventoryGroup) => void
  onSort: (value: ServerInventorySort) => void
  onDirection: (value: ServerInventoryDirection) => void
  onDensity: (value: ServerDensity) => void
  onPageSize: (value: number) => void
}) {
  return (
    <div className="sw-server-display-panel">
      <Select value={group} aria-label="Group Servers" size="sm" onChange={(value) => onGroup(value as ServerInventoryGroup)} options={GROUP_OPTIONS} />
      <Select value={sort} aria-label="Sort Servers" size="sm" onChange={(value) => onSort(value as ServerInventorySort)} options={SORT_OPTIONS} />
      {sort !== 'priority' && (
        <Select value={direction} aria-label="Sort direction" size="sm" onChange={(value) => onDirection(value as ServerInventoryDirection)} options={[
          { value: 'asc', label: 'Ascending' },
          { value: 'desc', label: 'Descending' },
        ]} />
      )}
      <Select value={density} aria-label="Table density" size="sm" onChange={(value) => onDensity(value as ServerDensity)} options={[
        { value: 'compact', label: 'Compact rows' },
        { value: 'comfortable', label: 'Comfortable rows' },
      ]} />
      <Select value={String(pageSize)} aria-label="Rows per page" size="sm" onChange={(value) => onPageSize(Number(value))} options={
        [25, 50, 100].map((size) => ({ value: String(size), label: `${size} rows` }))
      } />
    </div>
  )
}

function ServerGroupRows({
  group,
  grouped,
  collapsed,
  selected,
  sites,
  integrations,
  scopedHref,
  platformNames,
  poolNames,
  onCollapse,
  onToggleOne,
  onToggleGroup,
  onAction,
  onDeploy,
  onEditTags,
  onSetPool,
}: {
  group: RenderGroup
  grouped: boolean
  collapsed: boolean
  selected: ReadonlySet<string>
  sites: readonly Site[]
  integrations: readonly Integration[]
  scopedHref: (path: string) => string
  platformNames: ReadonlyMap<string, string>
  poolNames: ReadonlyMap<string, string>
  onCollapse: () => void
  onToggleOne: (id: string) => void
  onToggleGroup: (ids: string[], checked: boolean) => void
  onAction: (action: ServerMenuAction, id: string) => void
  onDeploy: (server: Server) => void
  onEditTags: (server: Server) => void
  /** Admins only; without it the rows show the Pool without the shortcut that sets it. */
  onSetPool?: (server: Server) => void
}) {
  const ids = group.items.map((server) => server.id)
  const all = ids.length > 0 && ids.every((id) => selected.has(id))
  const some = ids.some((id) => selected.has(id))
  return (
    <>
      {grouped && (
        <Table.Row className="sw-server-group-row">
          <Table.Cell colSpan={11}>
            <HStack gap="2">
              <IconButton variant="ghost" size="xs" aria-label={`${collapsed ? 'Expand' : 'Collapse'} ${group.label}`} onClick={onCollapse}>
                {collapsed ? <ChevronRight size={16} /> : <ChevronDown size={16} />}
              </IconButton>
              <Checkbox id={`server-group-${controlId(group.key)}`} aria-label={`Select all in ${group.label}`} checked={all ? true : some ? 'indeterminate' : false} onCheckedChange={() => onToggleGroup(ids, !all)} />
              <strong>{group.label}</strong><Badge variant="subtle">{group.items.length}</Badge>
            </HStack>
          </Table.Cell>
        </Table.Row>
      )}
      {!collapsed && group.items.map((server) => (
        <ServerRow
          key={server.id}
          server={server}
          checked={selected.has(server.id)}
          sites={sites}
          integrations={integrations}
          scopedHref={scopedHref}
          platformNames={platformNames}
          poolNames={poolNames}
          onToggle={() => onToggleOne(server.id)}
          onAction={(action) => onAction(action, server.id)}
          onDeploy={() => onDeploy(server)}
          onEditTags={() => onEditTags(server)}
          onSetPool={onSetPool && (() => onSetPool(server))}
        />
      ))}
    </>
  )
}

/**
 * The Server's name line (a Lock mark before the name, provisioner warnings after it) over its
 * attribute line: the RAM deployment mark, then the tags. `onOpenPower` puts the power button at the start of the
 * attribute line, for the mobile card whose title this is; the table leaves it out because power
 * has its own column there.
 */
function ServerIdentity({
  server,
  scopedHref,
  onEditTags,
  onOpenPower,
}: {
  server: Server
  scopedHref: (path: string) => string
  onEditTags: () => void
  onOpenPower?: () => void
}) {
  const { currentUser } = useAuth()
  const operable = canOperatePool(currentUser, server.spec.poolId)
  const name = serverDisplayName(server)
  return (
    <div className="sw-server-identity">
      <div className="sw-server-identity__copy">
        <div className="sw-server-identity__name-line">
          {server.status.provisioning?.locked && (
            <Tooltip content="Locked">
              <span className="sw-server-lock-icon" role="img" aria-label="Locked"><Lock size={14} aria-hidden /></span>
            </Tooltip>
          )}
          <RouterLink className="sw-server-name" to={scopedHref(`/servers/${server.id}/summary`)}>{name}</RouterLink>
          <CopyButton value={name} label="Copy Server name" />
          {server.status.absent && <Badge colorPalette="gray" variant="subtle">Absent</Badge>}
          <ServerSyncBadge server={server} />
        </div>
        <div className="sw-server-identity__metadata">
          {onOpenPower && <ServerPowerButton server={server} onOpen={operable ? onOpenPower : undefined} />}
          {server.status.provisioning?.ephemeral && (
            <Tooltip content="RAM deployment · Data written to this Server is lost on power off or reboot">
              <span className="sw-server-ram-flag" role="img" aria-label="RAM deployment">
                <MemoryStick size={12} aria-hidden />
                <span aria-hidden>RAM</span>
              </span>
            </Tooltip>
          )}
          <TagSummary server={server} onEdit={operable ? onEditTags : undefined} />
        </div>
      </div>
    </div>
  )
}

/** The table's Power column: the power button, which opens the power dialog for a user who may operate the Server's Pool. */
function ServerPowerCell({ server, onOpenPower }: { server: Server; onOpenPower: () => void }) {
  const { currentUser } = useAuth()
  return <ServerPowerButton server={server} onOpen={canOperatePool(currentUser, server.spec.poolId) ? onOpenPower : undefined} />
}

/**
 * The Server's provisioner sync state, shown only when the provisioner does not match yet, so an
 * in-sync fleet stays quiet. The label carries the state; the tooltip adds swallow's explanation,
 * which the detail page's Provisioner sync row also shows as text.
 */
function ServerSyncBadge({ server }: { server: Server }) {
  const sync = serverSync(server)
  if (!isServerOutOfSync(sync)) return null
  if (!sync.detail) {
    return (
      <span className="sw-server-sync" data-testid="server-sync-badge">
        <StatusBadge status={sync.badgeStatus} label={sync.label} />
      </span>
    )
  }
  return (
    <Tooltip content={sync.detail}>
      <span className="sw-server-sync" data-testid="server-sync-badge" tabIndex={0}>
        <StatusBadge status={sync.badgeStatus} label={sync.label} />
      </span>
    </Tooltip>
  )
}

/**
 * The Server's primary IP address above its primary MAC address, the one a user reads most often
 * first. A Server without an address yet (just enrolled, or not deployed) moves its MAC address to
 * the first line and says so on the second. The two formats tell themselves apart, so the visible
 * IP and MAC labels are kept for assistive technology only. In the inventory table a value's copy
 * button appears on row hover or keyboard focus (`src/index.css`); it stays in the tab order, and
 * cards always show it.
 */
function ServerNetworkIdentity({ server }: { server: Server }) {
  const primaryAddress = serverPrimaryAddress(server)
  const primaryMac = server.status.hardware.macAddresses[0]
  if (!primaryAddress && !primaryMac) {
    return <span className="sw-server-network-identity sw-server-network-empty">Not reported</span>
  }
  const mac = primaryMac && (
    <span className="sw-server-network-value">
      <VisuallyHidden>MAC address </VisuallyHidden>
      <span className="mono">{primaryMac}</span>
      <CopyButton value={primaryMac} label="Copy MAC address" />
    </span>
  )
  return (
    <div className="sw-server-network-identity">
      {primaryAddress ? (
        <>
          <span className="sw-server-network-value sw-server-network-primary">
            <VisuallyHidden>IP address </VisuallyHidden>
            <span className="mono">{primaryAddress}</span>
            <CopyButton value={primaryAddress} label="Copy IP address" />
          </span>
          {mac && <span className="sw-server-network-secondary">{mac}</span>}
        </>
      ) : (
        <>
          <span className="sw-server-network-primary">{mac}</span>
          <span className="sw-server-network-secondary sw-server-network-note">No IP address</span>
        </>
      )}
    </div>
  )
}

/** Power state only; RAM deployment risk is presented with Server identity. */
function ServerPowerIndicator({ server }: { server: Server }) {
  return <PowerBadge powerState={server.status.provisioning?.powerState ?? null} decorative={Boolean(server.status.provisioning)} />
}

const POWER_BUTTON_PRESENTATION: Record<
  NonNullable<Server['status']['provisioning']>['powerState'],
  { label: string; colorPalette: 'green' | 'gray' | 'red' | 'orange' }
> = {
  on: { label: 'On', colorPalette: 'green' },
  off: { label: 'Off', colorPalette: 'gray' },
  error: { label: 'Error', colorPalette: 'red' },
  // The state icon and the tooltip tell an unread state from a Server without a power driver.
  unknown: { label: 'N/A', colorPalette: 'gray' },
}

/**
 * What the button says instead of the power state when the projected power control explains it:
 * without a driver the provisioner can use, the state can only be unknown, and the useful fact is
 * that the Server needs a Power Configuration (which the dialog then opens to).
 */
const POWER_CONTROL_BUTTON_PRESENTATION = {
  none: { label: 'N/A', colorPalette: 'orange', detail: 'no power driver' },
  manual: { label: 'Manual', colorPalette: 'gray', detail: 'powered by hand' },
} as const

/**
 * Keeps the provider-owned power fact actionable without turning it into a Deployment state. It
 * fills the table's Power column and leads a mobile card's attribute line, tinted so it reads as a
 * control. The short state label makes the current fact scannable; the accessible name and tooltip
 * retain the complete action and state wording. A Server whose projected power control is `none`
 * (N/A with an unplugged-cord icon) or `manual` says so instead of an unread state, and its tooltip and accessible
 * name say the button sets up the Power Configuration. Without `onOpen` (a reader who may not act
 * on the Server) only the state is shown.
 */
function ServerPowerButton({ server, onOpen }: { server: Server; onOpen?: () => void }) {
  const fullLabel = powerStateLabel(server.status.provisioning?.powerState ?? null)
  if (!server.status.provisioning) {
    return (
      <span className="sw-server-power-unavailable" aria-label={fullLabel}>
        <ServerPowerIndicator server={server} />
        <span>N/A</span>
      </span>
    )
  }
  const control = projectedPowerControl(server)
  const withoutDriver = control === 'none' || control === 'manual' ? POWER_CONTROL_BUTTON_PRESENTATION[control] : null
  const presentation = withoutDriver ?? POWER_BUTTON_PRESENTATION[server.status.provisioning.powerState]
  // Without a driver the state icon could only say "unknown"; the unplugged cord names the missing
  // connection and takes the label's colour (it inherits `currentColor`).
  const icon = control === 'none' ? <Unplug size={16} aria-hidden /> : <ServerPowerIndicator server={server} />
  if (!onOpen) {
    return (
      <span className="sw-server-power-unavailable" aria-label={fullLabel}>
        {icon}
        <span>{presentation.label}</span>
      </span>
    )
  }
  const ramDeployment = server.status.provisioning.ephemeral
  const tooltip = withoutDriver ? `Set power configuration (${withoutDriver.detail})` : `Power actions (${fullLabel})`
  return (
    <Tooltip content={`${tooltip}${ramDeployment ? ' · RAM deployment' : ''}`}>
      <Button
        variant="subtle"
        colorPalette={presentation.colorPalette}
        size="xs"
        className="sw-power-button"
        data-palette={presentation.colorPalette}
        aria-label={`Power actions for ${serverDisplayName(server)}${withoutDriver ? `; ${withoutDriver.detail}` : ''}${ramDeployment ? '; RAM deployment' : ''}`}
        onClick={(event) => {
          event.stopPropagation()
          onOpen()
        }}
      >
        {icon}
        <span>{presentation.label}</span>
      </Button>
    </Tooltip>
  )
}

/**
 * The Deployment field of a list row and mobile card stays dedicated to the OS lifecycle and its
 * contextual next step; provider-owned power remains with Server identity. Deploy OS is offered only
 * to a user who may deploy the Server (an admin or an owner of its Pool).
 */
function ServerDeployment({
  server,
  scopedHref,
  onDeploy,
}: {
  server: Server
  scopedHref: (path: string) => string
  onDeploy: () => void
}) {
  const { currentUser } = useAuth()
  const suggested = serverContextAction(server)
  const action = suggested?.label === 'Deploy OS' && !canOperatePool(currentUser, server.spec.poolId) ? null : suggested
  const { axis, provider } = serverDeploymentCellInputs(server)
  return <DeploymentSummary
    axis={axis}
    provider={provider}
    action={action && <ServerContextActionLink server={server} action={action} scopedHref={scopedHref} onDeploy={onDeploy} />}
  />
}

/**
 * Frameless icon-and-text link for a contextual next step. It sits in Deployment's secondary line
 * instead of competing with the state. The tooltip adds the destination section for Activity
 * links, and the accessible name includes the Server so screen-reader link lists still distinguish
 * otherwise repeated labels.
 */
const SERVER_CONTEXT_ACTION_ICONS: Record<ServerContextAction['label'], LucideIcon> = {
  'Deploy OS': Rocket,
  'View workflow': ArrowUpRight,
  'View activity': Eye,
  'Review activity': TriangleAlert,
}

function ServerContextActionLink({
  server,
  action,
  scopedHref,
  onDeploy,
}: {
  server: Server
  action: ServerContextAction
  scopedHref: (path: string) => string
  onDeploy: () => void
}) {
  const tooltip = action.kind === 'activity'
    ? `${action.label} · ${SERVER_ACTIVITY_SECTION_TITLES[action.section]}`
    : action.label
  const Icon = SERVER_CONTEXT_ACTION_ICONS[action.label]
  // Deploy OS says everything in its label, so it carries no tooltip.
  if (action.label === 'Deploy OS') {
    return (
      <Button
        variant="plain"
        size="xs"
        className="sw-server-context-action"
        aria-label={`${action.label} for ${serverDisplayName(server)}`}
        onClick={onDeploy}
      >
        <Icon size={13} aria-hidden />
        <span className="sw-server-context-action__label">{action.label}</span>
      </Button>
    )
  }
  return (
    <Tooltip content={tooltip}>
      <RouterLink
        className="sw-server-context-action"
        to={scopedHref(serverContextActionPath(server, action))}
        aria-label={`${action.label} for ${serverDisplayName(server)}`}
      >
        <Icon size={13} aria-hidden />
        <span className="sw-server-context-action__label">{action.label}</span>
      </RouterLink>
    </Tooltip>
  )
}

/**
 * Compact discovery tags. For a user who may tag the Server the shown tags are themselves the
 * editing control, a native button whose accessible name starts with "Edit tags for <Server>", so
 * no separate edit icon takes room on the attribute line; its tooltip lists every tag. A Server
 * without tags always shows "Add tags" instead. Without `onEdit` (a reader who may not tag the Server) only the tags are shown.
 */
function TagSummary({ server, onEdit }: { server: Server; onEdit?: () => void }) {
  const tags = sortedServerTags(server)
  if (!onEdit) {
    if (tags.length === 0) return null
    return (
      <HStack className="sw-server-tag-summary" gap="1" wrap="wrap">
        {tags.slice(0, 2).map((tag) => <ResourceTag key={tag} compact>{tag}</ResourceTag>)}
        {tags.length > 2 && (
          <Tooltip content={tags.join(', ')}><ResourceTag compact ariaLabel={`${tags.length - 2} more tags`}>+{tags.length - 2}</ResourceTag></Tooltip>
        )}
      </HStack>
    )
  }
  return (
    <HStack className={`sw-server-tag-summary${tags.length === 0 ? ' sw-server-tag-summary--empty' : ''}`} gap="1" wrap="wrap">
      {tags.length === 0 ? (
        <Button
          variant="outline"
          size="xs"
          className="sw-server-add-tags"
          aria-label={`Add tags to ${serverDisplayName(server)}`}
          onClick={(event) => {
            event.stopPropagation()
            onEdit()
          }}
        >
          <Plus size={12} aria-hidden />
          Add tags
        </Button>
      ) : (
        <Tooltip content={`Edit tags: ${tags.join(', ')}`}>
          <button
            type="button"
            className="sw-server-tag-edit"
            onClick={(event) => {
              event.stopPropagation()
              onEdit()
            }}
          >
            <VisuallyHidden>Edit tags for {serverDisplayName(server)}:</VisuallyHidden>
            {tags.slice(0, 2).map((tag) => <ResourceTag key={tag} compact>{tag}</ResourceTag>)}
            {tags.length > 2 && <ResourceTag compact ariaLabel={`${tags.length - 2} more tags`}>+{tags.length - 2}</ResourceTag>}
          </button>
        </Tooltip>
      )}
    </HStack>
  )
}

function ServerDetailsPanel({ groups }: { groups: readonly DetailFactGroup[] }) {
  return (
    <div className="sw-server-details-panel">
      {groups.map((group) => (
        <section key={group.title}>
          <Heading as="h3" size="sm">{group.title}</Heading>
          <dl>
            {group.facts.map((fact) => <div key={fact.label}><dt>{fact.label}</dt><dd>{fact.value}</dd></div>)}
          </dl>
        </section>
      ))}
    </div>
  )
}

function ServerRow({
  server,
  checked,
  sites,
  integrations,
  scopedHref,
  platformNames,
  poolNames,
  onToggle,
  onAction,
  onDeploy,
  onEditTags,
  onSetPool,
}: {
  server: Server
  checked: boolean
  sites: readonly Site[]
  integrations: readonly Integration[]
  scopedHref: (path: string) => string
  platformNames: ReadonlyMap<string, string>
  poolNames: ReadonlyMap<string, string>
  onToggle: () => void
  onAction: (action: ServerMenuAction) => void
  onDeploy: () => void
  onEditTags: () => void
  onSetPool?: () => void
}) {
  const [expanded, setExpanded] = useState(false)
  const [powerDialogOpen, setPowerDialogOpen] = useState(false)
  const detailId = `server-details-${server.id}`
  const tone = serverRowTone(server)
  return (
    <>
      <Table.Row data-selected={checked || undefined} data-tone={tone}>
        <Table.Cell className="sw-cell-center sw-col-select">
          <Checkbox id={`select-${server.id}`} aria-label={`Select ${serverDisplayName(server)}`} checked={checked} onCheckedChange={onToggle} />
        </Table.Cell>
        <Table.Cell className="sw-cell-center sw-col-details">
          <IconButton variant="ghost" size="xs" aria-label={`${expanded ? 'Hide' : 'Show'} details for ${serverDisplayName(server)}`} aria-expanded={expanded} aria-controls={detailId} onClick={() => setExpanded((value) => !value)}>
            {expanded ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
          </IconButton>
        </Table.Cell>
        <Table.Cell className="sw-server-col--power"><ServerPowerCell server={server} onOpenPower={() => setPowerDialogOpen(true)} /></Table.Cell>
        <Table.Cell className="sw-server-col--health"><ServerHealthStatus server={server} /></Table.Cell>
        <Table.Cell className="sw-server-col--identity"><ServerIdentity server={server} scopedHref={scopedHref} onEditTags={onEditTags} /></Table.Cell>
        <Table.Cell className="sw-server-col--network"><ServerNetworkIdentity server={server} /></Table.Cell>
        <Table.Cell className="sw-server-col--deployment"><ServerDeployment server={server} scopedHref={scopedHref} onDeploy={onDeploy} /></Table.Cell>
        <Table.Cell className="sw-server-col--hardware"><ServerHardwareSummary server={server} /></Table.Cell>
        <Table.Cell className="sw-server-col--zone">{textOrDash(server.status.providerZone)}</Table.Cell>
        <Table.Cell className="sw-server-col--pool"><ServerPoolValue server={server} poolNames={poolNames} platformNames={platformNames} onEdit={onSetPool} /></Table.Cell>
        <Table.Cell className="sw-server-row-actions">
          <ServerTakeActionMenu targets={[server]} trigger="actions" targetName={serverDisplayName(server)} platformNames={platformNames} onAction={onAction} />
        </Table.Cell>
      </Table.Row>
      {expanded && (
        <Table.Row id={detailId} className="sw-server-detail-row">
          <Table.Cell colSpan={11}><ServerDetailsPanel groups={serverDetailFacts(server, sites, integrations, poolNames)} /></Table.Cell>
        </Table.Row>
      )}
      {powerDialogOpen && (
        <ServerPowerDialog
          server={server}
          onClose={() => setPowerDialogOpen(false)}
          onSelect={(action) => {
            setPowerDialogOpen(false)
            onAction(action)
          }}
        />
      )}
    </>
  )
}

/**
 * A Server's swallow Pool for the list: its name, or, for a Server in no Pool (only admins may use
 * it), a muted dash for a reader and a "Set" control for an admin. It is the Pool its spec places it in, never the provisioner's resource pool. `onEdit`,
 * given to admins only because placement is an admin route, makes the cell set this Server's Pool:
 * the Pool's name is itself the control (like the tags), and a Server in no Pool shows a dashed
 * "Set" button with the Pools icon instead, so no separate edit icon takes room. Every control's
 * accessible name starts with "Set pool for <Server>" and names the current Pool in parentheses.
 *
 * A Server a Platform claims changes Pool only with its Platform (a Server Lock does not matter), so
 * its control, the name or the Set button alike, is disabled:
 * the reason is its Tooltip and, for assistive technology, the control's description. The
 * description's source is `hidden`, so a screen reader reading the cell does not read the reason a
 * second time.
 */
function ServerPoolValue({
  server,
  poolNames,
  platformNames,
  onEdit,
}: {
  server: Server
  poolNames: ReadonlyMap<string, string>
  platformNames: ReadonlyMap<string, string>
  onEdit?: () => void
}) {
  const reasonId = useId()
  const label = serverPoolLabel(server.spec.poolId, poolNames)
  const inNoPool = server.spec.poolId === null
  if (!onEdit) return inNoPool ? <Text as="span" color="fg.muted" aria-label="No pool">—</Text> : <span>{label}</span>
  const actionLabel = `Set pool for ${serverDisplayName(server)}`
  const lockedReason = claimedPoolReason(server, platformNames)
  if (lockedReason) {
    return (
      <>
        <Tooltip content={lockedReason}>
          <span>
            {inNoPool ? (
              <Button variant="outline" size="xs" className="sw-server-add-tags" aria-label={actionLabel} aria-describedby={reasonId} disabled>
                <UsersRound size={12} aria-hidden />
                Set
              </Button>
            ) : (
              <button type="button" className="sw-inline-edit" aria-label={`${actionLabel} (${label})`} aria-describedby={reasonId} disabled>
                {label}
              </button>
            )}
          </span>
        </Tooltip>
        <span id={reasonId} hidden>{lockedReason}</span>
      </>
    )
  }
  if (inNoPool) {
    return (
      <Button variant="outline" size="xs" className="sw-server-add-tags" aria-label={actionLabel} onClick={onEdit}>
        <UsersRound size={12} aria-hidden />
        Set
      </Button>
    )
  }
  return (
    <Tooltip content="Set pool">
      <button type="button" className="sw-inline-edit" aria-label={`${actionLabel} (${label})`} onClick={onEdit}>
        {label}
      </button>
    </Tooltip>
  )
}

/** Mobile card with the same axes, discovery facts, details, and navigation as a desktop row. */
function ServerMobileCard({
  server,
  checked,
  sites,
  integrations,
  scopedHref,
  platformNames,
  poolNames,
  onToggle,
  onAction,
  onDeploy,
  onEditTags,
  onSetPool,
}: {
  server: Server
  checked: boolean
  sites: readonly Site[]
  integrations: readonly Integration[]
  scopedHref: (path: string) => string
  platformNames: ReadonlyMap<string, string>
  poolNames: ReadonlyMap<string, string>
  onToggle: () => void
  onAction: (action: ServerMenuAction) => void
  onDeploy: () => void
  onEditTags: () => void
  onSetPool?: () => void
}) {
  const [powerDialogOpen, setPowerDialogOpen] = useState(false)
  const details = serverDetailFacts(server, sites, integrations, poolNames).flatMap((group) => (
    group.facts.map((fact) => ({ ...fact, label: `${group.title} · ${fact.label}` }))
  ))
  return (
    <div className="sw-server-runtime-card" data-tone={serverRowTone(server)}>
      <ResourceCard
        title={<ServerIdentity server={server} scopedHref={scopedHref} onEditTags={onEditTags} onOpenPower={() => setPowerDialogOpen(true)} />}
        selected={checked}
        status={server.status.absent ? <Badge variant="subtle">Absent</Badge> : undefined}
        details={details.map((fact) => <ResourceCardField key={fact.label} label={fact.label}>{fact.value}</ResourceCardField>)}
        actions={
          <>
            <Checkbox id={`server-mobile-${server.id}`} aria-label={`Mobile selection: ${serverDisplayName(server)}`} checked={checked} onCheckedChange={onToggle}>Select</Checkbox>
            <ServerTakeActionMenu targets={[server]} trigger="actions" targetName={serverDisplayName(server)} platformNames={platformNames} onAction={onAction} />
          </>
        }
      >
        <ResourceCardField label="Network"><ServerNetworkIdentity server={server} /></ResourceCardField>
        <ResourceCardField label="Deployment"><ServerDeployment server={server} scopedHref={scopedHref} onDeploy={onDeploy} /></ResourceCardField>
        <ResourceCardField label="Hardware"><ServerHardwareSummary server={server} /></ResourceCardField>
        <ResourceCardField label="Zone">{textOrDash(server.status.providerZone)}</ResourceCardField>
        <ResourceCardField label="Pool"><ServerPoolValue server={server} poolNames={poolNames} platformNames={platformNames} onEdit={onSetPool} /></ResourceCardField>
      </ResourceCard>
      {powerDialogOpen && (
        <ServerPowerDialog
          server={server}
          onClose={() => setPowerDialogOpen(false)}
          onSelect={(action) => {
            setPowerDialogOpen(false)
            onAction(action)
          }}
        />
      )}
    </div>
  )
}

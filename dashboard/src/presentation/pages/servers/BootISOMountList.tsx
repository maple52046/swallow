import type { ReactNode } from 'react'
import { Box, Button, HStack, Link, Progress, Stack, Text } from '@chakra-ui/react'
import { Link as RouterLink } from 'react-router-dom'
import type { BootISOMount } from '@/domain/provisioning/types'
import { serverDisplayName, type Server } from '@/domain/server/types'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { StatusBadge } from '@/presentation/components/StatusBadge'
import { bootMediaApplyProgress } from '@/presentation/components/serverSummary/bootMediaApplyProgress'
import { useNow } from '@/presentation/hooks/useNow'
import { formatDuration } from '@/shared/utils/time'
import type { RefusedBootISOMount } from './useBootISOMounts'

interface BootISOMountListProps {
  mounts: readonly BootISOMount[]
  refused: readonly RefusedBootISOMount[]
  /** The live Site working set, to name the Server a machine became. */
  servers: readonly Server[]
  serverHref: (id: string) => string
  /**
   * Mounts again on one BMC with the account in the form; absent while the form has none, because
   * the API does not keep it.
   */
  onRetry?: (bmcAddress: string) => void
}

/**
 * The mounts of the Boot ISO step, one row per BMC, so one machine's failure never hides another's
 * progress. Refused addresses come first: they need the user, and nothing happened on their BMC.
 *
 * Every state is in words; badges and bars only add to them. The list is not a live region, because
 * its clocks change every second; each row announces its own step and outcome instead.
 */
export function BootISOMountList({ mounts, refused, servers, serverHref, onRetry }: BootISOMountListProps) {
  if (mounts.length === 0 && refused.length === 0) return null
  return (
    <Stack gap="2" role="group" aria-label="Machines">
      {refused.map(({ bmcAddress, failure }) => (
        <MachineRow key={`refused-${bmcAddress}`} address={bmcAddress} badge={<StatusBadge status="failed" label="Not started" />} onRetry={onRetry}>
          <FailureMessage failure={failure} />
        </MachineRow>
      ))}
      {mounts.map((mount) => (
        <MachineRow
          key={mount.id}
          address={mount.bmcAddress}
          badge={<MountBadge mount={mount} />}
          onRetry={canRetry(mount) ? onRetry : undefined}
        >
          <MountDetail mount={mount} server={servers.find((server) => server.id === mount.serverId)} serverHref={serverHref} />
        </MachineRow>
      ))}
    </Stack>
  )
}

/** A failed mount is worth repeating unless its machine is a Server, which has its own Boot Media. */
function canRetry(mount: BootISOMount): boolean {
  return mount.status === 'failed' && mount.serverId === null && mount.error?.code !== 'server_exists'
}

interface MachineRowProps {
  address: string
  badge: ReactNode
  children: ReactNode
  onRetry?: (bmcAddress: string) => void
}

/** One BMC: its address and state, the detail under them, and Retry when it can help. */
function MachineRow({ address, badge, children, onRetry }: MachineRowProps) {
  return (
    <Box borderWidth="1px" borderColor="border.muted" rounded="md" px="3" py="2" role="group" aria-label={address}>
      <HStack justify="space-between" gap="3">
        <Text className="sw-mono" fontSize="sm" fontWeight="medium" wordBreak="break-all">
          {address}
        </Text>
        <HStack gap="2" flexShrink="0">
          {onRetry && (
            <Button type="button" size="xs" variant="outline" aria-label={`Retry ${address}`} onClick={() => onRetry(address)}>
              Retry
            </Button>
          )}
          {badge}
        </HStack>
      </HStack>
      <Box mt="1" fontSize="sm" aria-live="polite">
        {children}
      </Box>
    </Box>
  )
}

/** The row's state in one word; a recognized Server wins, as in `MountDetail`. */
function MountBadge({ mount }: { mount: BootISOMount }) {
  if (mount.serverId) return <StatusBadge status="active" label="Enrolled" />
  if (mount.status === 'running') return <StatusBadge status="running" label="Mounting" />
  if (mount.status === 'succeeded') return <StatusBadge status="running" label="Booting" />
  return <StatusBadge status="failed" label="Failed" />
}

/**
 * What a mount's row says: the running step, the failure, or what is awaited. A recognized Server wins
 * over the mount's own outcome, because a mount can fail after the machine already boots the ISO.
 */
function MountDetail({ mount, server, serverHref }: { mount: BootISOMount; server?: Server; serverHref: (id: string) => string }) {
  if (mount.serverId) {
    return (
      <Text>
        This machine is now{' '}
        <Link asChild colorPalette="brand" fontWeight="medium">
          <RouterLink to={serverHref(mount.serverId)}>{server ? serverDisplayName(server) : 'a Server'}</RouterLink>
        </Link>
        .
      </Text>
    )
  }
  if (mount.status === 'running') return <MountProgress mount={mount} />
  if (mount.status === 'failed') {
    return (
      <>
        <Text>{mount.error?.message ?? 'The mount failed.'}</Text>
        {mount.appliedAt && <Text color="fg.muted">The ISO was mounted before this, so the machine may still boot it.</Text>}
      </>
    )
  }
  return <Text color="fg.muted">The ISO is mounted and the machine was powered on. It appears below once it enrolls.</Text>
}

/** The running step with its bar; the clock is hidden from assistive technology, which hears the step. */
function MountProgress({ mount }: { mount: BootISOMount }) {
  const now = useNow(1_000)
  const progress = bootMediaApplyProgress(mount, now, now, 'mount')
  return (
    <Stack gap="1">
      <HStack justify="space-between" gap="3" color="fg.muted">
        <Text>{progress.summary}</Text>
        <Text as="span" aria-hidden fontVariantNumeric="tabular-nums" flexShrink="0">
          {progress.settleLeftMs === null
            ? formatDuration(Math.max(progress.elapsedMs, 1_000))
            : `${formatDuration(Math.max(progress.settleLeftMs, 1_000))} left`}
        </Text>
      </HStack>
      <Progress.Root value={progress.percent} size="xs" colorPalette="brand">
        <Progress.Track aria-label={`Mount progress of ${mount.bmcAddress}`} aria-valuetext={progress.summary}>
          <Progress.Range />
        </Progress.Track>
      </Progress.Root>
    </Stack>
  )
}

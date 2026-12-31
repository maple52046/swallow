import { useCallback, useEffect, useState } from 'react'
import type { ProvisioningRepository } from '@/application/ports/ProvisioningRepository'
import type { BootISOMount, MountBootISOInput } from '@/domain/provisioning/types'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'

/** While a mount runs its phase changes every few seconds to minutes. */
const RUNNING_POLL_MS = 2_000
/** After that only the Server is awaited: a machine takes minutes to boot and enroll. */
const WAITING_POLL_MS = 10_000

/** A mount the API refused, so it has no record: why, under the address the user typed. */
export interface RefusedBootISOMount {
  bmcAddress: string
  failure: DisplayedFailure
}

/** The API's answer to one submitted address. */
type MountAnswer = { status: 'accepted'; mount: BootISOMount } | { status: 'refused'; refusal: RefusedBootISOMount }

/** What the hook gives the Boot ISO step. */
export interface BootISOMounts {
  /**
   * The mounts to show, one per BMC: the latest submission first, in the order its addresses were
   * given, then the earlier ones. A retry keeps its row.
   */
  mounts: readonly BootISOMount[]
  /** The addresses the API refused, until each is submitted again. */
  refused: readonly RefusedBootISOMount[]
  /** Starts one mount per input at once. It settles when each was accepted or refused and never rejects. */
  start: (inputs: readonly MountBootISOInput[]) => Promise<void>
}

/**
 * Whether a mount still has something to report: it runs, or the machine boots the ISO and its Server
 * has not been recognized yet.
 */
function awaitsNews(mount: BootISOMount): boolean {
  return mount.status === 'running' || (mount.appliedAt !== null && mount.serverId === null)
}

/**
 * Follows the mounts of one Boot ISO (contract boot-isos.md) for the Add servers guide.
 *
 * The API runs a mount to its end whether or not the dialog is open, so the first read picks up the
 * ones already running; finished ones of an earlier visit are left out, because their outcome is old
 * news. From then on it re-reads the list while a shown mount awaits news — every two seconds while
 * one runs, every ten while only a Server is awaited — and stops when none does. A failed poll keeps
 * the last answer until the next one. The timer stops on unmount and when the ISO changes. The caller
 * keys the component by the ISO, so no state crosses from one to another.
 *
 * The BMC account passes through `start` to the port and is never kept here.
 */
export function useBootISOMounts(provisioning: ProvisioningRepository, isoId: string): BootISOMounts {
  const [mounts, setMounts] = useState<readonly BootISOMount[]>([])
  const [refused, setRefused] = useState<readonly RefusedBootISOMount[]>([])

  // The first read; a late answer for a closed step is discarded.
  useEffect(() => {
    let cancelled = false
    provisioning
      .listBootISOMounts(isoId)
      .then((items) => {
        const running = items.filter((item) => item.status === 'running')
        if (!cancelled && running.length > 0) setMounts((current) => merge(current, running))
      })
      .catch(() => {
        // Only mounts of an earlier visit are missed; the form works without them.
      })
    return () => {
      cancelled = true
    }
  }, [provisioning, isoId])

  const pollMs = mounts.some((mount) => mount.status === 'running')
    ? RUNNING_POLL_MS
    : mounts.some(awaitsNews)
      ? WAITING_POLL_MS
      : null

  // Polls only while a shown mount awaits news; the interval ends with the step or the last news.
  useEffect(() => {
    if (pollMs === null) return
    let cancelled = false
    const timer = window.setInterval(() => {
      provisioning
        .listBootISOMounts(isoId)
        .then((items) => {
          if (cancelled) return
          const latest = new Map(items.map((item) => [item.id, item]))
          setMounts((current) => current.map((mount) => latest.get(mount.id) ?? mount))
        })
        .catch(() => {
          // A missed poll only delays the progress; the next tick reads it again.
        })
    }, pollMs)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [pollMs, provisioning, isoId])

  const start = useCallback(
    async (inputs: readonly MountBootISOInput[]) => {
      const addresses = new Set(inputs.map((input) => input.bmcAddress))
      setRefused((current) => current.filter((item) => !addresses.has(item.bmcAddress)))
      // Accepting takes the API a moment, so the answers are shown together, in the order given.
      const answers = await Promise.all(
        inputs.map(async (input): Promise<MountAnswer> => {
          try {
            return { status: 'accepted', mount: await provisioning.mountBootISO(isoId, input) }
          } catch (caught) {
            const failure = failureOf(caught, 'The mount could not be started.')
            return { status: 'refused', refusal: { bmcAddress: input.bmcAddress, failure } }
          }
        }),
      )
      const accepted = answers.flatMap((answer) => (answer.status === 'accepted' ? [answer.mount] : []))
      const rejected = answers.flatMap((answer) => (answer.status === 'refused' ? [answer.refusal] : []))
      if (accepted.length > 0) setMounts((current) => merge(current, accepted))
      if (rejected.length > 0) setRefused((current) => [...rejected, ...current])
    },
    [provisioning, isoId],
  )

  return { mounts, refused, start }
}

/**
 * Puts the mounts of BMCs not shown yet first and a newer mount of a shown BMC in its place, so a retry
 * does not move its row. A mount already shown stays as it is: a poll may have read it since.
 */
function merge(current: readonly BootISOMount[], added: readonly BootISOMount[]): readonly BootISOMount[] {
  const shownBMCs = new Set(current.map((mount) => mount.bmcAddress))
  const shownIds = new Set(current.map((mount) => mount.id))
  const next = new Map(added.filter((mount) => !shownIds.has(mount.id)).map((mount) => [mount.bmcAddress, mount]))
  return [
    ...added.filter((mount) => !shownBMCs.has(mount.bmcAddress)),
    ...current.map((mount) => next.get(mount.bmcAddress) ?? mount),
  ]
}

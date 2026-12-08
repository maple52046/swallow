/**
 * User-facing copy for the Platform removal actions (decision 010, 2026-10-29 amendment),
 * shared by the detail dialogs (`PlatformLifecycleActions`), the bulk dialogs, and the bulk toast
 * summary (`usePlatformBulkActions`) so they never describe the same choice differently. Uninstall
 * copy that describes effects follows the release choice, from the dialog title to the toast.
 *
 * The wording keeps the glossary distinction visible: Uninstall changes the affected Servers
 * through a Change Plan, which the confirmed dialog approves with its request unless the
 * Change Plan policy requires a separate approval, after which the record is deleted; "Delete only"
 * removes only the swallow record. "Forget" is a deprecated term and is never used.
 */

import { changePlanWaitDescription } from '@/presentation/components/changePlanWait'
import type { PlatformChangeResult } from '@/domain/platform/types'
import { plural } from '@/shared/utils/plural'

/** The choice that changes what an uninstall does. */
export interface PlatformUninstallChoice {
  /** Release every target to the provider instead of uninstalling the platform software. */
  releaseServers: boolean
}

/** Tone, headline, and body of a consequence alert. */
export interface PlatformRemovalConsequence {
  status: 'warning' | 'error'
  title: string
  body: string
}

/**
 * The consequence of the Uninstall dialog's action. `scope` picks singular wording for one Platform
 * or plural wording for a bulk selection. When the uninstall runs, and that the record follows, is
 * explained by `platformUninstallDeleteHint`.
 */
export function platformUninstallConsequence(releaseServers: boolean, scope: 'single' | 'bulk'): PlatformRemovalConsequence {
  const bulk = scope === 'bulk'
  const targets = bulk ? 'each eligible Platform’s Servers' : 'the Platform’s Servers'
  const releasedTargets = bulk ? 'all Servers of each eligible Platform' : 'all Platform Servers'
  return releaseServers
    ? {
        status: 'error',
        title: 'Servers will be released',
        body: `Release permanently removes the OS from ${releasedTargets} and skips software uninstall. The options below control disk erasure and static IPs.`,
      }
    : {
        status: 'warning',
        title: 'Platform software will be removed',
        body: `Uninstall permanently removes Platform services, settings, credentials, and state from ${targets}. The OS, user data, and other packages stay; Servers do not reboot.`,
      }
}

/**
 * Explains, next to the typed confirmation, that confirming approves the Change Plan and starts the
 * uninstall (unless the Change Plan policy requires a separate approval), and that the record is
 * deleted once the uninstall succeeds.
 */
export function platformUninstallDeleteHint(releaseServers: boolean, scope: 'single' | 'bulk'): string {
  const step = releaseServers ? 'release' : 'uninstall'
  return scope === 'bulk'
    ? `Each ${step} starts on confirmation unless separate approval is required in Change Plans. Only successful ${step}s delete their Platform records.`
    : `The ${step} starts on confirmation unless separate approval is required in Change Plans. The Platform record is deleted only on success.`
}

/** Heading and introduction of an Uninstall dialog. */
export interface PlatformUninstallDialogCopy {
  title: string
  description: string
}

/** The bulk dialog's copy: its heading and intro, and the label of the list of targeted Platforms. */
export interface PlatformBulkUninstallDialogCopy extends PlatformUninstallDialogCopy {
  listLabel: string
}

/**
 * Title and intro of the single-Platform Uninstall dialog for `platformName`. Checking "Release all
 * Servers" releases the Platform's Servers and skips software removal (platforms.md "Delete A
 * Platform"), so the heading and intro then describe a release rather than a software uninstall.
 */
export function platformUninstallDialogCopy(choice: PlatformUninstallChoice, platformName: string): PlatformUninstallDialogCopy {
  return choice.releaseServers
    ? {
        title: 'Release platform servers',
        description: `Release the Servers of “${platformName}”.`,
      }
    : {
        title: 'Uninstall platform',
        description: `Uninstall Platform software from the Servers of “${platformName}”.`,
      }
}

/**
 * Title, intro, and target-list label of the bulk Uninstall dialog; the release choice changes them
 * as in the single dialog. The list label is also the list's accessible name.
 */
export function platformBulkUninstallDialogCopy(choice: PlatformUninstallChoice): PlatformBulkUninstallDialogCopy {
  return choice.releaseServers
    ? {
        title: 'Release selected Platforms’ Servers',
        description: 'Each eligible Platform gets its own Change Plan; the rest are skipped.',
        listLabel: 'Platforms whose Servers will be released',
      }
    : {
        title: 'Uninstall selected platforms',
        description: 'Each eligible Platform gets its own Change Plan; the rest are skipped.',
        listLabel: 'Platforms to uninstall',
      }
}

/** Submit label of the single-Platform Uninstall dialog. */
export function platformUninstallConfirmLabel(choice: PlatformUninstallChoice): string {
  return choice.releaseServers ? 'Release servers' : 'Uninstall'
}

/** Submit label of the bulk Uninstall dialog for `count` targeted Platforms. */
export function platformBulkUninstallConfirmLabel(choice: PlatformUninstallChoice, count: number): string {
  const platforms = plural(count, 'platform')
  return choice.releaseServers ? `Release servers of ${count} ${platforms}` : `Uninstall ${count} ${platforms}`
}

/** Accessible name of the checkbox that consents to the backend canceling blocking Workflows. */
export function platformBlockingWorkflowsLabel(releaseServers: boolean, scope: 'single' | 'bulk'): string {
  const bulk = scope === 'bulk'
  const action = releaseServers
    ? bulk ? 'bulk release' : 'release'
    : bulk ? 'bulk uninstall' : 'uninstall'
  return `Cancel Workflows before ${action}`
}

/**
 * Toast after the single-Platform uninstall was accepted: started, because the confirmed dialog
 * approved its Change Plan, or waiting for a separate approval (the Change Plan policy or a
 * blocker), in which case it says why. The record is deleted only when the uninstall succeeds.
 */
export function platformUninstallAcceptedToast(
  choice: PlatformUninstallChoice,
  targets: string,
  result: Pick<PlatformChangeResult, 'awaitingApproval' | 'waitReason' | 'blocked'>,
): { tone: 'success' | 'warning'; title: string; description: string } {
  if (result.awaitingApproval) {
    return choice.releaseServers
      ? { tone: 'warning', title: 'Server release waits for approval', description: changePlanWaitDescription(result, `release ${targets}`) }
      : { tone: 'warning', title: 'Uninstall waits for approval', description: changePlanWaitDescription(result, `remove platform software from ${targets}`) }
  }
  return choice.releaseServers
    ? { tone: 'success', title: 'Server release started', description: `The Platform record is deleted only after release succeeds on ${targets}.` }
    : { tone: 'success', title: 'Uninstall started', description: `The Platform record is deleted only after uninstall succeeds on ${targets}.` }
}

/**
 * Why a record-only Delete is being confirmed, which decides its warning:
 *
 * - `installed`: a swallow-deployed Platform whose software may still run on the hosts, reached
 *   through "Delete only…"; the warning points to Uninstall for host cleanup.
 * - `uninstalled`: the hosts were already cleaned; only the record is left.
 * - `external`: swallow did not deploy it and cannot uninstall it.
 * - `planned`: its install has not started, so nothing was installed.
 */
export type PlatformRecordDeleteContext = 'installed' | 'uninstalled' | 'external' | 'planned'

/** Consequence of the single-Platform record-only Delete for `context`. */
export function platformRecordDeleteConsequence(context: PlatformRecordDeleteContext): PlatformRemovalConsequence {
  if (context === 'planned') {
    return {
      status: 'warning',
      title: 'Nothing was installed',
      body: 'Permanently delete the record and withdraw its Change Plan. Its Servers become available without any changes to their OS or software.',
    }
  }
  if (context === 'uninstalled') {
    return {
      status: 'error',
      title: 'Delete the remaining record',
      body: 'Permanently delete the record. No Servers are changed.',
    }
  }
  if (context === 'external') {
    return {
      status: 'error',
      title: 'Servers will not be changed',
      body: 'Swallow did not deploy this Platform and cannot uninstall it. Deletion cancels unfinished Workflows and permanently removes the record; installed software stays.',
    }
  }
  return {
    status: 'error',
    title: 'Servers will not be cleaned up',
    body: 'Deletion cancels unfinished Workflows and permanently removes the record; installed software stays and Servers are not released. To clean up Servers, use Uninstall or let the current uninstall finish.',
  }
}

/** Consequence of the bulk record-only Delete, which targets every selected Platform. */
export const PLATFORM_BULK_RECORD_DELETE_CONSEQUENCE: PlatformRemovalConsequence = {
  status: 'error',
  title: 'Servers will not be changed',
  body: 'Deletion cancels unfinished Workflows and permanently removes the selected Platform records. Installed software stays.',
}

/** How a bulk uninstall's accepted Platforms went, counted from their outcomes. */
export interface PlatformBulkUninstallCounts {
  /** Uninstalls whose Change Plan the confirmed dialog approved, so they started. */
  started: number
  /** Uninstalls whose Change Plan waits for a separate approval (the policy or a blocker). */
  waiting: number
  /** Platforms with nothing installed (their install never started), which the API deleted at once. */
  deletedAtOnce: number
  /** Platforms whose uninstall was already running, so the request changed nothing. */
  alreadyRunning: number
}

/**
 * Toast title and description after a bulk uninstall, or the partial-failure title when some
 * requests were refused. The copy names only what happened: uninstalls that started, plans that
 * wait in Change Plans (and that the user is sent there for them), Platforms deleted at once, and
 * Platforms whose uninstall was already running, so a run where nothing waits does not send the
 * user to approve anything.
 */
export function platformBulkUninstallToast(
  choice: PlatformUninstallChoice,
  counts: PlatformBulkUninstallCounts,
): { title: string; partialTitle: string; description: string } {
  const { started, waiting, deletedAtOnce, alreadyRunning } = counts
  const step = choice.releaseServers ? 'release' : 'uninstall'
  const notes = [
    started > 0 ? `${started} ${plural(started, step)} started; each record is deleted after its ${step} succeeds.` : '',
    waiting > 0 ? `${waiting} ${plural(waiting, step)} ${waiting === 1 ? 'waits' : 'wait'} for approval in Change Plans.` : '',
    deletedAtOnce > 0
      ? `${deletedAtOnce} ${plural(deletedAtOnce, 'Platform')} deleted before installation; no Servers changed.`
      : '',
    alreadyRunning > 0
      ? `${alreadyRunning} ${plural(alreadyRunning, 'Platform')} already uninstalling; no new action.`
      : '',
  ].filter(Boolean)
  const description = notes.join(' ')
  if (started === 0 && waiting === 0 && deletedAtOnce === 0) {
    return { title: 'Uninstall already running', partialTitle: 'Uninstall partially requested', description }
  }
  if (started === 0 && waiting === 0) {
    return { title: 'Platforms deleted', partialTitle: 'Platforms partially deleted', description }
  }
  if (started === 0) {
    return choice.releaseServers
      ? { title: 'Server release waits for approval', partialTitle: 'Server release partially requested', description }
      : { title: 'Uninstall waits for approval', partialTitle: 'Uninstall partially requested', description }
  }
  return choice.releaseServers
    ? { title: 'Bulk server release started', partialTitle: 'Bulk server release partially started', description }
    : { title: 'Bulk uninstall started', partialTitle: 'Bulk uninstall partially started', description }
}

/** Toast copy after a bulk record-only Delete with `accepted` removed records. */
export function platformBulkDeleteToast(accepted: number): { title: string; partialTitle: string; description: string } {
  return {
    title: 'Platform records deleted',
    partialTitle: 'Platform records partially deleted',
    description: `${accepted} ${plural(accepted, 'record')} removed. Servers were not changed.`,
  }
}
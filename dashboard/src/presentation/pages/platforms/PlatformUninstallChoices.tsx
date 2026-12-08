import { BlockingWorkflowsNotice } from '@/presentation/components/BlockingWorkflowsNotice'
import { ReleaseOptionsFields } from '@/presentation/components/ReleaseOptionsFields'
import type { ReleaseOptionsValue } from '@/presentation/components/releaseOptions'
import { Checkbox } from '@/presentation/components/ui/checkbox'
import type { ActiveOperationSummary } from '@/presentation/hooks/useServerActiveOperations'
import { platformBlockingWorkflowsLabel } from './platformRemovalCopy'

interface PlatformUninstallChoicesProps {
  /** `single` for one Platform's dialog, `bulk` for a selection; only the wording differs. */
  scope: 'single' | 'bulk'
  /** Prefix for control ids, unique per dialog (`uninstall` or `bulk-uninstall`). */
  idPrefix: string
  releaseServers: boolean
  onReleaseServersChange: (checked: boolean) => void
  releaseOptions: ReleaseOptionsValue
  onReleaseOptionsChange: (value: ReleaseOptionsValue) => void
  /** Unfinished Workflows holding the targets; the consent notice renders only when non-empty. */
  blockingWorkflows: readonly ActiveOperationSummary[]
  cancelBlocking: boolean
  onCancelBlockingChange: (checked: boolean) => void
  /** Disables every control, the shared release options included, while the request is in flight. */
  disabled?: boolean
}

/**
 * The host-side options an Uninstall can carry, shared by the single-Platform and bulk Uninstall
 * dialogs so both offer them identically: release the servers instead of uninstalling the software
 * (with the shared release options), and the consent for the backend to cancel the Workflows still
 * holding the servers (`cancelActiveWorkflows`, decision 061). The dialogs explain when the record
 * is deleted separately from these options.
 *
 * The caller owns the state and resets the typed confirmation and cancel consent when the release
 * choice changes, because it changes what the user is agreeing to.
 */
export function PlatformUninstallChoices({
  scope,
  idPrefix,
  releaseServers,
  onReleaseServersChange,
  releaseOptions,
  onReleaseOptionsChange,
  blockingWorkflows,
  cancelBlocking,
  onCancelBlockingChange,
  disabled,
}: PlatformUninstallChoicesProps) {
  const bulk = scope === 'bulk'
  return (
    <>
      <Checkbox id={`${idPrefix}-release-servers`} checked={releaseServers} disabled={disabled} onCheckedChange={onReleaseServersChange}>
        Release all Servers
      </Checkbox>
      {releaseServers && (
        <ReleaseOptionsFields idPrefix={`${idPrefix}-release`} value={releaseOptions} onChange={onReleaseOptionsChange} disabled={disabled} />
      )}
      <BlockingWorkflowsNotice
        operations={blockingWorkflows}
        title={bulk
          ? blockingWorkflows.length === 1
            ? 'One Workflow blocks the selected Platforms'
            : `${blockingWorkflows.length} Workflows block the selected Platforms`
          : blockingWorkflows.length === 1
            ? 'One Workflow blocks these Servers'
            : `${blockingWorkflows.length} Workflows block these Servers`}
        checkboxId={`${idPrefix}-cancel-blocking`}
        checkboxLabel={platformBlockingWorkflowsLabel(releaseServers, scope)}
        listLabel={bulk ? 'Blocking Workflows for selected Platforms' : 'Blocking Workflows for this Platform'}
        checked={cancelBlocking}
        disabled={disabled}
        onCheckedChange={onCancelBlockingChange}
      >
        {bulk
          ? 'Each approved plan waits for cancellation. Servers still getting an OS return to Ready; completed OS installs stay.'
          : 'The approved plan waits for cancellation. Servers still getting an OS return to Ready; completed OS installs stay.'}
      </BlockingWorkflowsNotice>
    </>
  )
}

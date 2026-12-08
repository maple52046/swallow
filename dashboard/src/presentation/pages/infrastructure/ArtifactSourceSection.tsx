import { useState } from 'react'
import { Stack, Text } from '@chakra-ui/react'
import { useApp } from '@/di/AppProvider'
import { LocalRepositorySpecConflictError, type LocalRepository, type LocalRepositoryMode } from '@/domain/localRepository/types'
import { ChoiceCardGroup, type ChoiceCardOption } from '@/presentation/components/ChoiceCardGroup'
import { ConfirmDialog } from '@/presentation/components/ConfirmDialog'
import { SectionSurface } from '@/presentation/components/ConsolePrimitives'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { useToast } from '@/presentation/components/toast/toastContext'
import { Alert } from '@/presentation/components/ui/alert'

// The product describes what each choice does and nothing else: no comparison between them. The
// labels are UI labels of the glossary's mode values (local-repository-mode.md).
const MODE_OPTIONS: ReadonlyArray<ChoiceCardOption<LocalRepositoryMode>> = [
  {
    value: 'upstream',
    label: 'Upstream sources',
    description: 'Deployments use upstream sources; Servers keep their OS package sources and the Local Repository stops syncing.',
  },
  {
    value: 'cache',
    label: 'Cache',
    description: 'Deployments use the Local Repository when possible; Servers must still reach upstream sources.',
  },
  {
    value: 'offline',
    label: 'Offline',
    description: 'Servers use only the Local Repository; deployments wait until it is ready.',
  },
]

/** The confirmation of a switch to one mode — what it does — and the toast once it is saved. */
interface SwitchText {
  title: string
  confirmLabel: string
  consequence: string
  savedTitle: string
  savedText: string
}

const SWITCH_TEXT: Record<LocalRepositoryMode, SwitchText> = {
  upstream: {
    title: 'Use upstream sources?',
    confirmLabel: 'Use upstream sources',
    consequence: 'New deployments fetch from upstream sources. The Local Repository stops syncing but keeps its content.',
    savedTitle: 'Upstream sources selected',
    savedText: 'New deployments no longer use the Local Repository.',
  },
  cache: {
    title: 'Use Cache mode?',
    confirmLabel: 'Use cache',
    consequence: 'New deployments can start before content sync finishes if the repository is available. Servers fetch missing content from upstream sources.',
    savedTitle: 'Cache mode selected',
    savedText: 'Servers still need access to upstream sources.',
  },
  offline: {
    title: 'Use Offline mode?',
    confirmLabel: 'Use Offline mode',
    consequence: 'New deployments use only the Local Repository and are blocked until it is ready. The repository itself still needs upstream access to fetch uncached packages.',
    savedTitle: 'Offline mode selected',
    savedText: 'Check repository readiness before deploying.',
  },
}

/**
 * A write refused because the spec changed since it was read: `waiting` until the page's re-read
 * brings a generation other than `generation`, then `rebased`, when the choice shown is current.
 */
interface SpecConflict {
  state: 'waiting' | 'rebased'
  generation: number
}

interface ArtifactSourceSectionProps {
  siteId: string
  /** The repository as the page last read it; a re-read after a conflict arrives through this prop. */
  repository: LocalRepository
  /** Receives the stored Local Repository after the setting was saved, so the page shows it at once. */
  onSaved: (repository: LocalRepository) => void
  /** Asks the page to read the repository again after the API refused a stale generation. */
  onConflict: () => void
}

/**
 * The Local repository page's setting for how the Site's deployments use this Local Repository, its
 * mode (`spec.mode`; glossary local-repository-mode.md; contract local-repository.md, Replace The
 * Spec and Deployments): the upstream sources the modules declare, this repository as a cache, or
 * this repository only (offline). The wording only says what each mode does.
 *
 * - The cards show the stored value. Picking another one selects it and opens a confirmation that
 *   states what the switch does; only confirming writes, and cancelling (or a refused write) selects
 *   the stored value again. The picked card stays selected while the dialog is open so the native
 *   radio state, which a click has already changed, and the cards never disagree. The confirm
 *   button uses the primary colour: the change is consequential, not destructive, and it can be
 *   switched back. A stored mode this build does not know selects no card.
 * - The write replaces the whole spec: the new `mode` with the user's sources and the generation of
 *   the read the choice was made on, unchanged. A saved switch hands the stored repository to the
 *   page (`onSaved`) and says in a toast what deployments do from now on.
 * - A `409` (someone changed the spec since it was read) writes nothing: the dialog closes, the page
 *   reads the repository again, and a warning says the choice shown is the current one. The cards
 *   stay disabled until that newer generation arrives, so the next pick is made on it. Any other
 *   refusal stays in the dialog with its request ID.
 */
export function ArtifactSourceSection({ siteId, repository, onSaved, onConflict }: ArtifactSourceSectionProps) {
  const { localRepository } = useApp()
  const { showToast } = useToast()
  const [pending, setPending] = useState<LocalRepositoryMode | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<DisplayedFailure | null>(null)
  const [conflict, setConflict] = useState<SpecConflict | null>(null)

  // Adjusting state during render is React's pattern for reacting to a changed prop: the re-read
  // after a conflict brought a newer generation, so the cards now show the current choice.
  if (conflict?.state === 'waiting' && repository.spec.generation !== conflict.generation) {
    setConflict({ ...conflict, state: 'rebased' })
  }

  const current = repository.spec.mode
  const text = pending ? SWITCH_TEXT[pending] : null

  const pick = (choice: LocalRepositoryMode) => {
    if (choice === current) return
    setError(null)
    setConflict(null)
    setPending(choice)
  }

  const cancel = () => {
    if (!saving) setPending(null)
  }

  const save = async () => {
    if (!pending || saving) return
    const { generation, sources } = repository.spec
    setSaving(true)
    setError(null)
    try {
      const saved = await localRepository.replaceSpec(siteId, { generation, mode: pending, sources })
      setPending(null)
      onSaved(saved)
      showToast({ tone: 'success', title: SWITCH_TEXT[pending].savedTitle, description: SWITCH_TEXT[pending].savedText })
    } catch (caught) {
      if (caught instanceof LocalRepositorySpecConflictError) {
        setPending(null)
        setConflict({ state: 'waiting', generation })
        onConflict()
      } else {
        setError(failureOf(caught, 'The setting could not be saved.'))
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <SectionSurface
      title="Artifact source for deployments"
      description="Choose where this Site’s deployments get packages, images, and files."
      className="sw-local-repository-section"
    >
      <Stack gap="3">
        {conflict && (
          <Alert status="warning" title="Repository settings changed">
            {conflict.state === 'waiting'
              ? 'No changes saved. Loading the current setting…'
              : 'No changes saved. Review the current setting and try again.'}
          </Alert>
        )}
        <ChoiceCardGroup
          // The radio group re-syncs the native inputs' checked state only for enabled inputs, so a
          // choice reverted while the cards wait for the re-read after a conflict would stay
          // unchecked; a new generation remounts them from the stored value instead.
          key={repository.spec.generation}
          label="Artifact source for deployments"
          options={MODE_OPTIONS}
          value={pending ?? current}
          onChange={pick}
          disabled={saving || conflict?.state === 'waiting'}
          columns={3}
        />
      </Stack>
      <ConfirmDialog
        open={text !== null}
        title={text?.title ?? ''}
        confirmLabel={text?.confirmLabel ?? ''}
        destructive={false}
        busy={saving}
        onCancel={cancel}
        onConfirm={() => void save()}
      >
        <Stack gap="3">
          <Text>{text?.consequence}</Text>
          <Text color="fg.muted" fontSize="sm">
            Accepted deployments keep their source. You can switch back anytime.
          </Text>
          {error && (
            <Alert status="error" title="Setting not saved">
              <FailureMessage failure={error} />
            </Alert>
          )}
        </Stack>
      </ConfirmDialog>
    </SectionSurface>
  )
}

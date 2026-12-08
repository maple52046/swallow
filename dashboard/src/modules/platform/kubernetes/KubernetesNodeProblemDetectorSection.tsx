import { useState } from 'react'
import { Box, HStack, Stack, Switch, Text } from '@chakra-ui/react'
import { useNavigate } from 'react-router-dom'
import type { PlatformSectionProps } from '@/modules/types'
import { changePlanWaitDescription } from '@/presentation/components/changePlanWait'
import { ConfirmDialog } from '@/presentation/components/ConfirmDialog'
import { SectionHeader } from '@/presentation/components/ConsolePrimitives'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { InProgressSpinner } from '@/presentation/components/InProgressSpinner'
import { StatusBadge } from '@/presentation/components/StatusBadge'
import { Alert } from '@/presentation/components/ui/alert'
import { useToast } from '@/presentation/components/toast/toastContext'
import { useSiteScope } from '@/presentation/contexts/SiteScopeContext'
import { useKubernetesPlatform } from './KubernetesModuleProvider'
import { NodeProblemDetectorCustomRules } from './NodeProblemDetectorCustomRules'
import { autoNodeRemediationFollowsDetector, NODE_PROBLEM_DETECTOR_DESCRIPTION, nodeProblemDetectorSwitch } from './nodeProblemDetector'

/**
 * The Node Problem Detector of a Kubernetes Platform (platforms.md "Node Problem Detector"), on the
 * Platform Configuration route: what the cluster runs, and for a user who may change the Platform a
 * switch that writes the spec's `nodeProblemDetector`, keeping its custom rules, which the section
 * lists below the switch (NodeProblemDetectorCustomRules) on a Platform Swallow deployed.
 *
 * The switch shows the desired spec and the badge what the cluster runs (the applied spec), so a
 * change that is running, waits in a Change Plan, or failed reads as such. Turning it either way
 * asks for confirmation that names what happens on the nodes. Turning it on is non-destructive and
 * starts a redeploy of the Platform, unless the GPU Operator's Auto Node Remediation comes with it;
 * turning it off is destructive. The confirmation is the approval, so the write always carries
 * `approve=true`: when the Change Plan policy or a blocker keeps it
 * waiting anyway, a toast says why and the user is taken to Change Plans. The request's error (a
 * `conflict` when the spec changed since it was read) stays in the dialog. The switch is disabled,
 * with the reason as text, while the Platform is not active, a change runs, or the user may not
 * change the Platform; the workspace shell polls while the change converges.
 */
export function KubernetesNodeProblemDetectorSection({ platform, canOperate, onChanged }: PlatformSectionProps) {
  const kubernetes = useKubernetesPlatform()
  const { showToast } = useToast()
  const navigate = useNavigate()
  const { scopedHref } = useSiteScope()
  // The setting the open confirmation turns the detector to; kept after it closes so its title does
  // not change while the dialog animates out.
  const [target, setTarget] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<DisplayedFailure | null>(null)

  const detector = nodeProblemDetectorSwitch(platform)
  const remediation = autoNodeRemediationFollowsDetector(platform.spec)
  const blockedReason = canOperate ? detector.blockedReason : 'Only Pool owners and admins can change this.'

  const close = () => {
    if (submitting) return
    setConfirming(false)
    setError(null)
  }
  const submit = async (wanted: boolean) => {
    setSubmitting(true)
    setError(null)
    try {
      const written = await kubernetes.setNodeProblemDetector(platform.id, wanted)
      setConfirming(false)
      if (written.awaitingApproval) {
        showToast({ tone: 'warning', title: 'The Node Problem Detector change waits for approval', description: changePlanWaitDescription(written, 'apply it') })
        navigate(scopedHref('/change-plans'))
        return
      }
      showToast({
        tone: 'success',
        title: wanted ? 'Turning on the Node Problem Detector' : 'Turning off the Node Problem Detector',
        description: 'Check this section for progress.',
      })
      onChanged()
    } catch (caught) {
      setError(failureOf(caught, 'Could not change the Node Problem Detector.'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <section className="sw-section" aria-label="Node Problem Detector">
      <SectionHeader title="Node Problem Detector" description={NODE_PROBLEM_DETECTOR_DESCRIPTION} />
      <Stack gap="2" className="sw-section-content">
        <HStack gap="3" flexWrap="wrap">
          <Switch.Root
            checked={detector.wanted}
            colorPalette="brand"
            disabled={Boolean(blockedReason) || submitting}
            onCheckedChange={(details) => {
              setError(null)
              setTarget(details.checked === true)
              setConfirming(true)
            }}
          >
            <Switch.HiddenInput role="switch" />
            <Switch.Control><Switch.Thumb /></Switch.Control>
            <Switch.Label fontSize="sm">Run the Node Problem Detector</Switch.Label>
          </Switch.Root>
          <HStack gap="2">
            <StatusBadge status={detector.status.value} label={detector.status.label} />
            {detector.inProgress && <InProgressSpinner color="blue.fg" />}
          </HStack>
        </HStack>
        <Text color="fg.muted" fontSize="sm">{detector.summary}</Text>
        {blockedReason && <Text color="fg.muted" fontSize="sm">{blockedReason}</Text>}
        {platform.origin === 'deployed' && (
          <Box borderTopWidth="1px" borderColor="border.muted" pt="4" mt="2">
            <NodeProblemDetectorCustomRules platform={platform} blockedReason={blockedReason} onChanged={onChanged} />
          </Box>
        )}
      </Stack>

      <ConfirmDialog
        open={confirming}
        title={target ? 'Turn on Node Problem Detector' : 'Turn off Node Problem Detector'}
        confirmLabel={target ? 'Turn on' : 'Turn off'}
        destructive={!target || remediation}
        busy={submitting}
        onCancel={close}
        onConfirm={() => void submit(target)}
      >
        <Stack gap="3">
          <Text>
            {target
              ? `Install the detector on every node in ${platform.name}; workloads keep running.`
              : `Remove the detector and its reported conditions from ${platform.name}; workloads keep running.`}
          </Text>
          {remediation && (
            <Text>
              {target
                ? 'This enables Auto Node Remediation: affected nodes are drained, rebooted unless running from RAM, and tested automatically. To prevent that, turn it off in AMD GPU Operator first.'
                : 'This also stops Auto Node Remediation for AMD GPU faults.'}
            </Text>
          )}
          {!target && <Text>Removal can&apos;t be undone once it starts; turning it on again reinstalls it.</Text>}
          {error && <Alert status="error" title="The change could not be started"><FailureMessage failure={error} /></Alert>}
        </Stack>
      </ConfirmDialog>
    </section>
  )
}

import { HStack, Stack, Text } from '@chakra-ui/react'
import type { MembershipCondition } from '@/domain/server/types'
import { StatusBadge } from '@/presentation/components/StatusBadge'
import { DescriptionList } from '@/presentation/components/ui/description-list'
import { Modal } from '@/presentation/components/ui/modal'
import { formatDateTime } from '@/shared/utils/time'

/** The member whose conditions the dialog lists; null keeps the dialog closed. */
export interface MemberConditionsSubject {
  nodeName: string
  conditions: readonly MembershipCondition[]
}

/** The badge colour family of each condition status; `true` is a present problem. */
const STATUS_BADGE: Record<MembershipCondition['status'], string> = { true: 'warning', false: 'ok', unknown: 'unknown' }

/**
 * Lists every condition the platform reports on one Kubernetes Platform member, as of its last
 * membership sync: type, status, the platform's reason and message, and when the status last
 * changed. Read-only: swallow neither sets nor clears these conditions, and an empty reason,
 * message, or transition time reads "Not reported" rather than a blank. The Cluster tab mounts one
 * instance beside its node table and opens it for the node whose Details was pressed.
 */
export function MemberConditionsDialog({ subject, onClose }: { subject: MemberConditionsSubject | null; onClose: () => void }) {
  return (
    <Modal
      open={subject !== null}
      onClose={onClose}
      size="lg"
      title={`Conditions of ${subject?.nodeName ?? ''}`}
      description="Reported by the cluster for this node at the last membership sync. True means the check found its problem. They do not change the member's state or the Server's health."
    >
      <Stack gap="3">
        {subject?.conditions.map((condition) => (
          <Stack key={condition.type} gap="2" borderWidth="1px" borderRadius="md" p="3">
            <HStack gap="2" wrap="wrap">
              <Text fontWeight="semibold" className="mono">
                {condition.type}
              </Text>
              <StatusBadge status={STATUS_BADGE[condition.status]} label={condition.status} />
            </HStack>
            <DescriptionList
              emptyText="Not reported"
              items={[
                { label: 'Reason', value: condition.reason },
                { label: 'Message', value: condition.message },
                { label: 'Since', value: condition.lastTransitionTime ? formatDateTime(condition.lastTransitionTime) : '' },
              ]}
            />
          </Stack>
        ))}
      </Stack>
    </Modal>
  )
}

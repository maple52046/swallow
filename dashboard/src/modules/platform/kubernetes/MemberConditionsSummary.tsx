import { Button, HStack, Text } from '@chakra-ui/react'
import { summarizeMembershipConditions } from '@/domain/server/membershipConditions'
import type { MembershipCondition } from '@/domain/server/types'
import { StatusBadge } from '@/presentation/components/StatusBadge'

/**
 * The Conditions cell of a node on a Kubernetes Platform's Cluster tab: the node conditions
 * membership sync last read from the cluster onto the matched Server (`status.membership.conditions`),
 * which on a swallow-deployed Platform are the Node Problem Detector's. It is observation only and
 * changes neither the Ready column nor the Server's health.
 *
 * It names the problems the platform reports as present, else how many conditions are unknown,
 * else that every reported check is clear. A node that reports none (no detector, no matched
 * Server, or a membership not synced since the field existed) reads "None reported" without a
 * Details button. Every state carries text, so colour is never the only cue; `onShowDetails` opens
 * the full list.
 */
export function MemberConditionsSummary({
  conditions,
  nodeName,
  onShowDetails,
}: {
  conditions: readonly MembershipCondition[]
  nodeName: string
  onShowDetails: () => void
}) {
  if (conditions.length === 0) {
    return (
      <Text color="fg.muted" fontSize="sm">
        None reported
      </Text>
    )
  }
  const { present, unknown } = summarizeMembershipConditions(conditions)
  let badge = <StatusBadge status="ok" label="No problems" />
  if (present.length > 0) {
    badge = <StatusBadge status="warning" label={present.length === 1 ? '1 problem' : `${present.length} problems`} />
  } else if (unknown.length > 0) {
    badge = <StatusBadge status="unknown" label={`${unknown.length} unknown`} />
  }

  return (
    <HStack gap="2" wrap="wrap">
      {badge}
      {present.length > 0 && (
        <Text fontSize="xs" color="fg.muted" className="mono">
          {present.map((condition) => condition.type).join(', ')}
        </Text>
      )}
      <Button variant="ghost" size="xs" onClick={onShowDetails} aria-label={`Show the conditions of ${nodeName}`}>
        Details
      </Button>
    </HStack>
  )
}

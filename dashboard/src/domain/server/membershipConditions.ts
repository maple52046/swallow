import type { MembershipCondition } from './types'

/**
 * A member's reported conditions grouped the way the Platform members table summarizes them.
 * `present` and `unknown` keep the platform's order (by type); `clear` counts the rest.
 */
export interface MembershipConditionSummary {
  /** Conditions whose status is `true`: problems the platform reports as present. */
  present: MembershipCondition[]
  /** Conditions the platform could not determine. */
  unknown: MembershipCondition[]
  /** How many conditions report their problem absent (`false`). */
  clear: number
}

/**
 * Groups a member's conditions by status for display. It reads `true` as a present problem, which
 * holds because servers-list.md lists only the Node Problem Detector's conditions.
 */
export function summarizeMembershipConditions(conditions: readonly MembershipCondition[]): MembershipConditionSummary {
  return {
    present: conditions.filter((condition) => condition.status === 'true'),
    unknown: conditions.filter((condition) => condition.status === 'unknown'),
    clear: conditions.filter((condition) => condition.status === 'false').length,
  }
}

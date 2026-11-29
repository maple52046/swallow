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
 * holds for the Node Problem Detector conditions servers-list.md describes; a condition another
 * component sets with the opposite sense is shown the same way, because the contract offers no
 * per-type polarity.
 */
export function summarizeMembershipConditions(conditions: readonly MembershipCondition[]): MembershipConditionSummary {
  return {
    present: conditions.filter((condition) => condition.status === 'true'),
    unknown: conditions.filter((condition) => condition.status === 'unknown'),
    clear: conditions.filter((condition) => condition.status === 'false').length,
  }
}

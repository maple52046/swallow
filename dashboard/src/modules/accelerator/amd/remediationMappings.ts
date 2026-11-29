import type { GPUOperatorRemediationMapping, PlatformSpec } from '@/domain/platform/types'

/**
 * The conditions the Node Problem Detector's AMD GPU checks set, each of which has a built-in
 * remediation mapping until the spec maps it (platforms.md "Remediation Mappings").
 */
export const BUILT_IN_REMEDIATION_CONDITIONS = [
  'AMDGPUHardwareAssertionHwa',
  'AMDGPUDeviceInternalError',
  'AMDGPUUncorrectableEccError',
  'AMDGPUKernelCrash',
] as const

/** The values a mapping takes for every field it omits, as the GPU Operator's run fills them in. */
export const REMEDIATION_DEFAULTS = {
  maxAllowedRunsPerWindow: 3,
  windowSize: '15m',
  recipe: 'gst_single',
  iterations: 1,
  timeoutSeconds: 600,
} as const

// The API's bounds (platforms.md "Remediation Mappings"); checking them here only spares a round trip.
const CONDITION_TYPE = /^[A-Za-z][A-Za-z0-9]{0,62}$/
const KUBELET_CONDITIONS = ['Ready', 'MemoryPressure', 'DiskPressure', 'PIDPressure', 'NetworkUnavailable']
const RECIPE = /^[A-Za-z0-9._-]{1,64}$/
const MAX_MAPPINGS = 32
const MAX_MESSAGE = 512
const MESSAGE_FORBIDDEN = /['{}\p{Cc}]/u
const DURATION = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/

/**
 * The remediation mappings a spec's `settings.gpuOperator` carries, in spec order; empty without an
 * operator or mappings. The API validated what it stored, so this only skips entries that are not
 * mapping objects instead of failing the whole section.
 */
export function remediationMappingsOf(spec: PlatformSpec | null): GPUOperatorRemediationMapping[] {
  const operator = spec?.settings.gpuOperator
  if (operator === null || typeof operator !== 'object' || Array.isArray(operator)) return []
  const mappings = (operator as Record<string, unknown>).remediationMappings
  if (!Array.isArray(mappings)) return []
  return mappings.filter((mapping): mapping is GPUOperatorRemediationMapping =>
    mapping !== null && typeof mapping === 'object' && typeof mapping.nodeCondition === 'string')
}

/** How a mapping's reboot step reads in the list: a node that runs from RAM never reboots. */
export function remediationRebootLabel(mapping: GPUOperatorRemediationMapping, runsFromRAM: boolean): string {
  if (mapping.skipRebootStep === true) return 'Skipped'
  return runsFromRAM ? 'Skipped (nodes run from RAM)' : 'Reboots'
}

/** How often a mapping lets the operator remediate one node, with the defaults filled in. */
export function remediationPolicyLabel(mapping: GPUOperatorRemediationMapping): string {
  const runs = mapping.recoveryPolicy?.maxAllowedRunsPerWindow ?? REMEDIATION_DEFAULTS.maxAllowedRunsPerWindow
  return `${runs} ${runs === 1 ? 'run' : 'runs'} per ${mapping.recoveryPolicy?.windowSize ?? REMEDIATION_DEFAULTS.windowSize}`
}

/** The GPU test a mapping runs before the node returns to service, with the defaults filled in. */
export function remediationTestLabel(mapping: GPUOperatorRemediationMapping): string {
  const profile = mapping.validationTestsProfile
  const iterations = profile?.iterations ?? REMEDIATION_DEFAULTS.iterations
  return `RVS ${profile?.recipe ?? REMEDIATION_DEFAULTS.recipe} ×${iterations}, ${profile?.timeoutSeconds ?? REMEDIATION_DEFAULTS.timeoutSeconds}\u00a0s${profile?.stopOnFailure === false ? ', runs every iteration' : ''}`
}

/**
 * The mapping dialog's editable value. Number and duration fields are kept as typed, and an empty
 * one means the built-in value, so it is left out of the mapping rather than written as a default.
 */
export interface RemediationMappingForm {
  nodeCondition: string
  skipRebootStep: boolean
  physicalActionNeeded: boolean
  notifyRemediationMessage: string
  maxAllowedRunsPerWindow: string
  windowSize: string
  recipe: string
  iterations: string
  timeoutSeconds: string
  stopOnFailure: boolean
}

/** The dialog's value for an existing mapping, or for a new one with every built-in value. */
export function remediationMappingFormFrom(mapping: GPUOperatorRemediationMapping | null): RemediationMappingForm {
  const text = (value: number | string | null | undefined) => (value === null || value === undefined ? '' : String(value))
  return {
    nodeCondition: mapping?.nodeCondition ?? '',
    skipRebootStep: mapping?.skipRebootStep === true,
    physicalActionNeeded: mapping?.physicalActionNeeded === true,
    notifyRemediationMessage: mapping?.notifyRemediationMessage ?? '',
    maxAllowedRunsPerWindow: text(mapping?.recoveryPolicy?.maxAllowedRunsPerWindow),
    windowSize: text(mapping?.recoveryPolicy?.windowSize),
    recipe: text(mapping?.validationTestsProfile?.recipe),
    iterations: text(mapping?.validationTestsProfile?.iterations),
    timeoutSeconds: text(mapping?.validationTestsProfile?.timeoutSeconds),
    stopOnFailure: mapping?.validationTestsProfile?.stopOnFailure !== false,
  }
}

/** A typed whole number within bounds, null for an empty field, or undefined when it is neither. */
function boundedInteger(text: string, min: number, max: number): number | null | undefined {
  if (text.trim() === '') return null
  const value = Number(text)
  return Number.isInteger(value) && value >= min && value <= max ? value : undefined
}

/** Whether a typed window is a Go duration of hours, minutes, and seconds from 1m to 168h. */
function windowValid(text: string): boolean {
  const match = DURATION.exec(text.trim())
  if (!match || text.trim() === '') return false
  const seconds = Number(match[1] ?? 0) * 3600 + Number(match[2] ?? 0) * 60 + Number(match[3] ?? 0)
  return seconds >= 60 && seconds <= 168 * 3600
}

/**
 * Why the dialog's value cannot be saved next to the Platform's other mappings (`others`, without
 * the one being edited), or null when it can. It checks the bounds platforms.md "Remediation
 * Mappings" states, so most refusals show before a round trip; the API checks them again.
 */
export function remediationMappingFormProblem(form: RemediationMappingForm, others: readonly GPUOperatorRemediationMapping[]): string | null {
  if (!CONDITION_TYPE.test(form.nodeCondition)) return 'Enter the node condition type: a letter followed by at most 62 letters and digits.'
  if (KUBELET_CONDITIONS.includes(form.nodeCondition)) return `${form.nodeCondition} is a condition type Kubernetes sets; map a problem condition instead.`
  if (others.some((mapping) => mapping.nodeCondition === form.nodeCondition)) return `${form.nodeCondition} already has a mapping.`
  if (others.length + 1 > MAX_MAPPINGS) return `A Platform can have at most ${MAX_MAPPINGS} remediation mappings.`
  if (form.notifyRemediationMessage.length > MAX_MESSAGE || MESSAGE_FORBIDDEN.test(form.notifyRemediationMessage)) {
    return `The message must be at most ${MAX_MESSAGE} characters, none of them a single quote, a brace, or a control character.`
  }
  if (boundedInteger(form.maxAllowedRunsPerWindow, 1, 100) === undefined) return 'Runs per window must be a whole number from 1 to 100.'
  if (form.windowSize.trim() !== '' && !windowValid(form.windowSize)) return 'The window must be a duration from 1m to 168h, such as 90m or 2h.'
  if (form.recipe.trim() !== '' && !RECIPE.test(form.recipe.trim())) return 'The test recipe must be letters, digits, ".", "_", and "-", at most 64 characters.'
  if (boundedInteger(form.iterations, 1, 100) === undefined) return 'Iterations must be a whole number from 1 to 100.'
  if (boundedInteger(form.timeoutSeconds, 60, 86400) === undefined) return 'The test timeout must be whole seconds from 60 to 86400.'
  return null
}

/**
 * The mapping the dialog's value describes, as the API stores it: only the fields that differ from
 * the built-in values, so a later change of a default reaches the mapping. Call it only once
 * remediationMappingFormProblem has no problem with the value.
 */
export function remediationMappingFromForm(form: RemediationMappingForm): GPUOperatorRemediationMapping {
  const runs = boundedInteger(form.maxAllowedRunsPerWindow, 1, 100)
  const iterations = boundedInteger(form.iterations, 1, 100)
  const timeoutSeconds = boundedInteger(form.timeoutSeconds, 60, 86400)
  const recoveryPolicy = {
    ...(runs ? { maxAllowedRunsPerWindow: runs } : {}),
    ...(form.windowSize.trim() !== '' ? { windowSize: form.windowSize.trim() } : {}),
  }
  const validationTestsProfile = {
    ...(form.recipe.trim() !== '' ? { recipe: form.recipe.trim() } : {}),
    ...(iterations ? { iterations } : {}),
    ...(timeoutSeconds ? { timeoutSeconds } : {}),
    ...(form.stopOnFailure ? {} : { stopOnFailure: false }),
  }
  return {
    nodeCondition: form.nodeCondition,
    ...(form.skipRebootStep ? { skipRebootStep: true } : {}),
    ...(form.physicalActionNeeded ? { physicalActionNeeded: true } : {}),
    ...(form.notifyRemediationMessage !== '' ? { notifyRemediationMessage: form.notifyRemediationMessage } : {}),
    ...(Object.keys(recoveryPolicy).length > 0 ? { recoveryPolicy } : {}),
    ...(Object.keys(validationTestsProfile).length > 0 ? { validationTestsProfile } : {}),
  }
}

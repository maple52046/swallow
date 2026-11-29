import type {
  NodeProblemDetectorCustomMonitor,
  NodeProblemDetectorMonitorKind,
  NodeProblemDetectorMonitorTarget,
  PlatformSpec,
} from '@/domain/platform/types'

/** What each kind of custom monitor is, as the rules list and the dialog name it. */
export const CUSTOM_MONITOR_KIND_LABELS: Record<NodeProblemDetectorMonitorKind, string> = {
  'system-log': 'Log pattern',
  'custom-plugin': 'Script',
}

/** Where a custom monitor runs, as the rules list and the dialog name it. */
export const CUSTOM_MONITOR_TARGET_LABELS: Record<NodeProblemDetectorMonitorTarget, string> = {
  all: 'Every node',
  gpu: 'GPU nodes',
}

/** The detector plugins each kind accepts in its configuration (platforms.md "Custom Monitors"). */
const KIND_PLUGINS: Record<NodeProblemDetectorMonitorKind, readonly string[]> = {
  'system-log': ['kmsg', 'journald', 'filelog'],
  'custom-plugin': ['custom'],
}

// The API's bounds (platforms.md "Custom Monitors"); checking them here only spares a round trip.
const MONITOR_NAME = /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/
const SCRIPT_NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$/
const MAX_MONITORS = 32
const MAX_SCRIPTS = 16
const MAX_MONITOR_BYTES = 64 * 1024
const MAX_MONITORS_BYTES = 256 * 1024

/**
 * The custom monitors a Kubernetes spec's `settings.nodeProblemDetector` carries, in spec order;
 * empty for a bare boolean, no setting, or no monitors. The API validated what it stored, so this
 * only skips entries that are not monitor objects instead of failing the whole section.
 */
export function customMonitorsOf(spec: PlatformSpec | null): NodeProblemDetectorCustomMonitor[] {
  const setting = spec?.settings.nodeProblemDetector
  if (setting === null || typeof setting !== 'object' || Array.isArray(setting)) return []
  const monitors = (setting as Record<string, unknown>).customMonitors
  if (!Array.isArray(monitors)) return []
  return monitors.filter((monitor): monitor is NodeProblemDetectorCustomMonitor =>
    monitor !== null && typeof monitor === 'object' && typeof monitor.name === 'string' &&
    (monitor.kind === 'system-log' || monitor.kind === 'custom-plugin') &&
    monitor.config !== null && typeof monitor.config === 'object')
}

/** The condition types a custom monitor's configuration declares, which it sets on the nodes. */
export function customMonitorConditionTypes(monitor: NodeProblemDetectorCustomMonitor): string[] {
  const conditions = monitor.config.conditions
  if (!Array.isArray(conditions)) return []
  return conditions.flatMap((condition) =>
    condition !== null && typeof condition === 'object' && typeof condition.type === 'string' ? [condition.type] : [])
}

/** One script row of the dialog; `key` keeps React's identity while its name is edited. */
export interface CustomMonitorScriptForm {
  key: number
  name: string
  content: string
}

/**
 * The custom monitor dialog's editable value. The configuration is kept as the text the user types,
 * so a half-typed JSON document is not lost; it is parsed only to check and to submit.
 */
export interface CustomMonitorForm {
  name: string
  kind: NodeProblemDetectorMonitorKind
  target: NodeProblemDetectorMonitorTarget
  configText: string
  scripts: CustomMonitorScriptForm[]
}

/**
 * The configuration a new monitor of each kind starts from: a working example the user adapts,
 * with the condition type it declares written out, because a monitor without one only records
 * events. The script example checks a network link and is referenced by its mounted path.
 */
const STARTER_CONFIGS: Record<NodeProblemDetectorMonitorKind, Record<string, unknown>> = {
  'system-log': {
    plugin: 'kmsg',
    logPath: '/dev/kmsg',
    lookback: '5m',
    bufferSize: 10,
    source: 'disk-io-monitor',
    conditions: [{ type: 'DiskIOError', reason: 'NoDiskIOError', message: 'The kernel has reported no disk I/O errors' }],
    rules: [{ type: 'permanent', condition: 'DiskIOError', reason: 'DiskIOError', pattern: 'blk_update_request: I/O error, dev \\w+, sector \\d+.*' }],
  },
  'custom-plugin': {
    plugin: 'custom',
    pluginConfig: { invoke_interval: '30s', timeout: '10s', max_output_length: 80, concurrency: 1 },
    source: 'nic-link-monitor',
    conditions: [{ type: 'NicLinkDown', reason: 'NicLinkUp', message: 'The NIC link is up' }],
    rules: [{ type: 'permanent', condition: 'NicLinkDown', reason: 'NicLinkDown', path: '/custom-config/check-nic-link.sh' }],
  },
}

/** The script a new custom-plugin monitor starts with, matching its starter configuration's rule. */
const STARTER_SCRIPT = {
  name: 'check-nic-link.sh',
  content: '#!/bin/sh\n# Exit 0 when the node is healthy, 1 when the problem is present, 2 when it cannot tell.\nip link show eth0 | grep -q "state UP" && exit 0\nexit 1\n',
}

/** The starter configuration of a kind, as the dialog's text. */
export function starterConfigText(kind: NodeProblemDetectorMonitorKind): string {
  return JSON.stringify(STARTER_CONFIGS[kind], null, 2)
}

/**
 * The dialog's value for an existing monitor, or for a new one: a script monitor for every node with
 * the starter configuration and script, which the user replaces.
 */
export function customMonitorFormFrom(monitor: NodeProblemDetectorCustomMonitor | null): CustomMonitorForm {
  if (!monitor) {
    return {
      name: '', kind: 'custom-plugin', target: 'all', configText: starterConfigText('custom-plugin'),
      scripts: [{ key: 0, ...STARTER_SCRIPT }],
    }
  }
  return {
    name: monitor.name,
    kind: monitor.kind,
    target: monitor.target ?? 'all',
    configText: JSON.stringify(monitor.config, null, 2),
    scripts: (monitor.scripts ?? []).map((script, key) => ({ key, ...script })),
  }
}

/** A new, empty script row whose key no other row of the form uses. */
export function newScriptForm(form: CustomMonitorForm): CustomMonitorScriptForm {
  return { key: Math.max(-1, ...form.scripts.map((script) => script.key)) + 1, name: '', content: '#!/bin/sh\n' }
}

/** The configuration text parsed, or the reason it is not a monitor configuration object. */
function parseConfig(text: string): { config: Record<string, unknown> } | { problem: string } {
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch (caught) {
    return { problem: `The configuration is not valid JSON: ${caught instanceof Error ? caught.message : String(caught)}` }
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { problem: 'The configuration must be a JSON object, the detector’s monitor configuration.' }
  }
  return { config: parsed as Record<string, unknown> }
}

/** The bytes a monitor counts against the API's size limits: its configuration and scripts. */
function monitorBytes(monitor: NodeProblemDetectorCustomMonitor): number {
  const encoder = new TextEncoder()
  return encoder.encode(JSON.stringify(monitor.config)).length +
    (monitor.scripts ?? []).reduce((sum, script) => sum + encoder.encode(script.content).length, 0)
}

/**
 * Why the dialog's value cannot be saved next to the Platform's other monitors (`others`, without
 * the one being edited), or null when it can. It checks what platforms.md "Custom Monitors" states
 * and the dialog can see — names, the JSON, the plugin for the kind, unique condition types and
 * script names, `#!`, and the size limits — so most refusals show before a round trip. The API
 * checks everything again (reserved condition types among them) and its message is shown as is.
 */
export function customMonitorFormProblem(form: CustomMonitorForm, others: readonly NodeProblemDetectorCustomMonitor[]): string | null {
  if (!MONITOR_NAME.test(form.name)) {
    return 'Name the rule with lowercase letters, digits, and hyphens, starting and ending with a letter or digit, at most 40 characters.'
  }
  if (others.some((monitor) => monitor.name === form.name)) return `Another custom rule is named ${form.name}.`
  if (others.length + 1 > MAX_MONITORS) return `A Platform can have at most ${MAX_MONITORS} custom rules.`
  const parsed = parseConfig(form.configText)
  if ('problem' in parsed) return parsed.problem
  const plugins = KIND_PLUGINS[form.kind]
  if (typeof parsed.config.plugin !== 'string' || !plugins.includes(parsed.config.plugin)) {
    return `A ${CUSTOM_MONITOR_KIND_LABELS[form.kind].toLowerCase()} rule’s configuration sets "plugin" to ${plugins.map((plugin) => `"${plugin}"`).join(' or ')}.`
  }
  if (typeof parsed.config.source !== 'string' || parsed.config.source.trim() === '') {
    return 'The configuration needs a "source", the name its events and conditions report.'
  }
  const monitor = customMonitorFromForm(form)
  const taken = new Set(others.flatMap(customMonitorConditionTypes))
  const repeated = customMonitorConditionTypes(monitor).find((type) => taken.has(type))
  if (repeated) return `Another custom rule already sets the condition type ${repeated}.`
  if (form.kind === 'system-log' && form.scripts.length > 0) return 'Only a script rule has scripts. Remove them, or change the kind.'
  if (form.scripts.length > MAX_SCRIPTS) return `A rule can have at most ${MAX_SCRIPTS} scripts.`
  const scriptNames = new Set(others.flatMap((other) => (other.scripts ?? []).map((script) => script.name)))
  for (const script of form.scripts) {
    if (!SCRIPT_NAME.test(script.name) || script.name.endsWith('.json')) {
      return 'Name each script with letters, digits, ".", "_", and "-", at most 63 characters, not ending in .json.'
    }
    if (scriptNames.has(script.name)) return `Another script is named ${script.name}; scripts of every rule share one directory.`
    scriptNames.add(script.name)
    if (!script.content.startsWith('#!')) return `The script ${script.name} must start with an interpreter line such as #!/bin/sh.`
  }
  const bytes = monitorBytes(monitor)
  if (bytes > MAX_MONITOR_BYTES) return 'The configuration and scripts of one rule hold more than 64 KiB.'
  if (others.reduce((sum, other) => sum + monitorBytes(other), bytes) > MAX_MONITORS_BYTES) {
    return 'All custom rules together hold more than 256 KiB.'
  }
  return null
}

/**
 * The monitor the dialog's value describes, as the API stores it. Call it only once
 * customMonitorFormProblem has no problem with the configuration text. A system-log monitor carries
 * no scripts field, and `target` is always written, so the stored spec reads the same as the list.
 */
export function customMonitorFromForm(form: CustomMonitorForm): NodeProblemDetectorCustomMonitor {
  const parsed = parseConfig(form.configText)
  return {
    name: form.name,
    kind: form.kind,
    target: form.target,
    config: 'config' in parsed ? parsed.config : {},
    ...(form.kind === 'custom-plugin' ? { scripts: form.scripts.map(({ name, content }) => ({ name, content })) } : {}),
  }
}

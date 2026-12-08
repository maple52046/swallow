import { Cpu, MemoryStick, Microchip, type LucideIcon } from 'lucide-react'
import { gpuInventoryCount, serverGPUsByKind } from '@/domain/server/gpu'
import type { Server } from '@/domain/server/types'
import { formatQuantity } from '@/shared/utils/quantity'
import { gpuInventoryProfile } from '@/presentation/components/serverGpuPresentation'
import { hardwareBrand } from '@/presentation/components/serverHardwarePresentation'
import { Tooltip } from '@/presentation/components/ui/tooltip'

/**
 * One independently reported resource in the hardware summary. Keeping the short fact,
 * accessible name, and optional exact-value tooltip together makes another resource an additive
 * entry instead of a new component layout.
 *
 * Every entry renders the same two lines so the resources scan as one rhythm: `amount` is the
 * comparable capacity (cores, memory size, GPU count) and `label` names what it measures (the
 * CPU or GPU brand, or the resource kind when no brand is reported). An entry missing its
 * capacity shows the brand as `amount` and the resource kind as `label`.
 */
interface HardwareSummaryEntry {
  key: 'cpu' | 'memory' | 'gpu'
  amount: string
  label: string
  accessibleName: string
  tooltip?: string
}

/**
 * The summary's fixed slots in display order. `kind` is the resource name shown, and announced,
 * in a slot whose resource the inventory has not reported.
 */
const HARDWARE_SLOTS: ReadonlyArray<{ key: HardwareSummaryEntry['key']; Icon: LucideIcon; kind: string }> = [
  { key: 'cpu', Icon: Cpu, kind: 'CPU' },
  { key: 'memory', Icon: MemoryStick, kind: 'RAM' },
  { key: 'gpu', Icon: Microchip, kind: 'GPU' },
]

/**
 * Presents the Server inventory's CPU, memory, and compute-GPU capacity in dense tables and cards.
 *
 * The three resources always occupy the same slots in the same order, CPU, RAM, GPU, so a column
 * of Servers lines up and can be compared top to bottom. The slots are equal-width grid tracks
 * that wrap together on a narrow container (a mobile card stacks them), never one entry at a
 * time. Every reported resource keeps a visible short fact beside a decorative icon and an
 * accessible name that identifies the resource. CPU and GPU entries expose exact provider strings
 * through a keyboard-focusable tooltip. Display controllers are deliberately excluded: the API
 * classifies them separately from workload accelerator capacity, matching the Server list's GPU
 * filters, so a Server with only display controllers shows its GPU slot as not reported.
 *
 * A partially observed Server keeps the unknown slots as a muted dash, named “not reported” for
 * assistive technology; a Server with no known resource renders a single “Not reported”.
 */
export function ServerHardwareSummary({ server }: { server: Server }) {
  const cpuModel = server.status.cpuModel.trim()
  const cpuCores = server.status.cpuCores > 0 ? server.status.cpuCores.toLocaleString() : ''
  const memory = server.status.memoryMiB > 0 ? formatQuantity(server.status.memoryMiB, 'GiB', 1024) : ''
  const computeGPUs = serverGPUsByKind(server, 'compute')
  const gpuCount = gpuInventoryCount(computeGPUs)
  const entries: HardwareSummaryEntry[] = []

  if (cpuModel || cpuCores) {
    const cpuBrand = cpuModel ? hardwareBrand(cpuModel) ?? 'CPU' : ''
    const coreCount = cpuCores ? `${cpuCores} cores` : ''
    entries.push({
      key: 'cpu',
      amount: coreCount || cpuBrand,
      label: coreCount && cpuBrand ? cpuBrand : 'CPU',
      accessibleName: `CPU: ${[cpuBrand, coreCount].filter(Boolean).join(', ')}`,
      ...(cpuModel ? { tooltip: cpuModel } : {}),
    })
  }

  if (memory) {
    entries.push({
      key: 'memory',
      amount: memory,
      label: 'RAM',
      accessibleName: `RAM: ${memory}`,
    })
  }

  if (computeGPUs.length > 0) {
    const vendors = [...new Set(computeGPUs
      .map((gpu) => gpu.vendor.trim())
      .filter(Boolean)
      .map((vendor) => hardwareBrand(vendor) ?? vendor))].sort()
    const vendorLabel = vendors.length > 0 ? vendors.join(' + ') : 'Unknown vendor'
    const countLabel = `${gpuCount.toLocaleString()} ${gpuCount === 1 ? 'GPU' : 'GPUs'}`
    entries.push({
      key: 'gpu',
      amount: countLabel,
      label: vendorLabel,
      accessibleName: `GPU: ${vendorLabel}, ${countLabel}`,
      tooltip: gpuInventoryProfile(computeGPUs),
    })
  }

  if (entries.length === 0) {
    return (
      <div className="sw-server-hardware-summary">
        <strong className="sw-server-hardware-empty">Not reported</strong>
      </div>
    )
  }

  return (
    <div className="sw-server-hardware-summary">
      {HARDWARE_SLOTS.map(({ key, Icon, kind }) => {
        const reported = entries.find((entry) => entry.key === key)
        if (!reported) {
          return (
            <span
              key={key}
              className="sw-server-hardware-slot sw-server-hardware-missing"
              role="group"
              aria-label={`${kind} not reported`}
            >
              <Icon className="sw-server-hardware-icon" aria-hidden />
              <span className="sw-server-hardware-value" aria-hidden>
                <span className="sw-server-hardware-amount">—</span>
                <span className="sw-server-hardware-label">{kind}</span>
              </span>
            </span>
          )
        }
        const { amount, label, accessibleName, tooltip } = reported
        const entry = (
          <span
            key={key}
            className={`sw-server-hardware-slot sw-server-hardware-entry sw-server-hardware-${key}`}
            role="group"
            aria-label={accessibleName}
            tabIndex={tooltip ? 0 : undefined}
            data-tooltip={tooltip ? 'true' : undefined}
          >
            <Icon className="sw-server-hardware-icon" aria-hidden />
            <span className="sw-server-hardware-value">
              <span className="sw-server-hardware-amount">{amount}</span>
              <span className="sw-server-hardware-label">{label}</span>
            </span>
          </span>
        )
        return tooltip ? (
          <Tooltip key={key} content={tooltip}>{entry}</Tooltip>
        ) : (
          entry
        )
      })}
    </div>
  )
}

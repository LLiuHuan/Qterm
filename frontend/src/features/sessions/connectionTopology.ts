import type { TraceStep } from './sessionTrace'

export type ConnectionTopologyNodeStatus = 'future' | 'pending' | 'active' | 'waiting' | 'failed' | 'ok'

export interface ConnectionTopologyNode {
  key: string
  hopIndex: number
  label: string
  status: ConnectionTopologyNodeStatus
  durationMs?: number
}

export interface ConnectionTopologyOptions {
  targetReady?: boolean

  targetActive?: boolean
}

const LABEL_STAGE_ORDER = ['auth', 'hostkey', 'tcp', 'proxy', 'route', 'session'] as const

function labelFor(steps: readonly TraceStep[]): string {
  for (const stage of LABEL_STAGE_ORDER) {
    const label = steps.find((step) => step.stage === stage && step.label.trim())?.label.trim()
    if (label) return label
  }
  return ''
}

function hopDisplayOrder(hopIndex: number): number {
  return hopIndex === 0 ? Number.MAX_SAFE_INTEGER : hopIndex
}

function tcpDuration(steps: readonly TraceStep[]): number | undefined {
  const duration = steps.find((step) => step.stage === 'tcp')?.durationMs
  return typeof duration === 'number' && Number.isFinite(duration) && duration > 0 ? duration : undefined
}

function statusFor(
  hopIndex: number,
  steps: readonly TraceStep[],
  targetReady: boolean,
  targetActive: boolean,
): ConnectionTopologyNodeStatus {
  if (steps.some((step) => step.status === 'failed')) return 'failed'

  const waiting = steps.some((step) => step.status === 'waiting')
  if (waiting) return 'waiting'

  if (hopIndex === 0 && targetReady) return 'ok'

  if (steps.some((step) => step.status === 'started')) return 'active'

  if (hopIndex > 0 && steps.some((step) => step.stage === 'auth' && step.status === 'ok')) return 'ok'

  if (
    hopIndex === 0 &&
    steps.some((step) => (step.stage === 'pty' || step.stage === 'shell') && step.status === 'ok')
  ) {
    return 'ok'
  }

  if (hopIndex === 0 && targetActive) return 'active'

  return steps.length === 0 ? 'future' : 'pending'
}

export function connectionTopologyNodes(
  steps: readonly TraceStep[],
  options: ConnectionTopologyOptions = {},
): ConnectionTopologyNode[] {
  const byHop = new Map<number, TraceStep[]>()
  for (const step of steps) {
    if (!Number.isInteger(step.hopIndex) || step.hopIndex < 0) continue
    const hopSteps = byHop.get(step.hopIndex) ?? []
    hopSteps.push(step)
    byHop.set(step.hopIndex, hopSteps)
  }

  const hopIndexes = [...byHop.keys()]
  if (!byHop.has(0)) hopIndexes.push(0)

  hopIndexes.sort((left, right) => hopDisplayOrder(left) - hopDisplayOrder(right))

  return hopIndexes.map((hopIndex) => {
    const hopSteps = byHop.get(hopIndex) ?? []
    const durationMs = tcpDuration(hopSteps)
    return {
      key: `hop-${hopIndex}`,
      hopIndex,
      label: labelFor(hopSteps),
      status: statusFor(hopIndex, hopSteps, options.targetReady === true, options.targetActive === true),
      ...(durationMs === undefined ? {} : { durationMs }),
    }
  })
}

export function withConfiguredHops(
  nodes: readonly ConnectionTopologyNode[],
  jumpLabels: readonly string[],
): ConnectionTopologyNode[] {
  if (jumpLabels.length === 0) return [...nodes]
  const byHop = new Map(nodes.map((node) => [node.hopIndex, node]))
  const maxHop = Math.max(jumpLabels.length, ...nodes.map((node) => node.hopIndex))

  const labelForHop = (hopIndex: number): string => jumpLabels[hopIndex - 1] ?? ''
  const merged: ConnectionTopologyNode[] = []
  for (let hopIndex = 1; hopIndex <= maxHop; hopIndex += 1) {
    const existing = byHop.get(hopIndex)
    if (existing) {
      merged.push({ ...existing, label: existing.label || labelForHop(hopIndex) })
      continue
    }
    merged.push({
      key: `hop-${hopIndex}`,
      hopIndex,
      label: labelForHop(hopIndex),
      status: 'future',
    })
  }
  const target = byHop.get(0)
  merged.push(
    target ?? {
      key: 'hop-0',
      hopIndex: 0,
      label: '',
      status: 'future',
    },
  )
  return merged
}

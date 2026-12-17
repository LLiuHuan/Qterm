import { reactive } from 'vue'

export type ToolRailSection = 'top' | 'bottom'

export interface ToolRailOrder {
  top?: string[]
  bottom?: string[]
}

export const TOOL_RAIL_BOTTOM_IDS = ['reconnect', 'disconnect', 'themes', 'rdpReconnect', 'rdpDisconnect'] as const

export const toolRailOrder = reactive<ToolRailOrder>({})

export function normalizeToolRailOrder(value: unknown, known: readonly string[]): string[] {
  if (!Array.isArray(value)) return []
  const knownSet = new Set(known)
  const seen = new Set<string>()
  const result: string[] = []
  for (const item of value) {
    if (typeof item !== 'string') continue
    if (!knownSet.has(item) || seen.has(item)) continue
    seen.add(item)
    result.push(item)
  }
  return result
}

export function normalizeToolRailOrderSetting(value: unknown): ToolRailOrder | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined
  const source = value as Record<string, unknown>
  const result: ToolRailOrder = {}
  for (const section of ['top', 'bottom'] as const) {
    const raw = source[section]
    if (!Array.isArray(raw) || raw.length === 0) continue
    const seen = new Set<string>()
    const ids: string[] = []
    for (const item of raw) {
      if (typeof item !== 'string') continue
      const id = item.trim()
      if (!id || id.length > 64 || seen.has(id)) continue
      seen.add(id)
      ids.push(id)
      if (ids.length >= 64) break
    }
    if (ids.length > 0) result[section] = ids
  }
  return Object.keys(result).length > 0 ? result : undefined
}

export function applyToolRailOrder(value: ToolRailOrder | undefined): void {
  for (const section of Object.keys(toolRailOrder) as ToolRailSection[]) {
    if (!value || !(section in value)) delete toolRailOrder[section]
  }
  if (!value) return
  for (const section of Object.keys(value) as ToolRailSection[]) {
    const ids = value[section]
    if (!Array.isArray(ids) || ids.length === 0) {
      delete toolRailOrder[section]
      continue
    }
    toolRailOrder[section] = [...ids]
  }
}

export function orderToolRailItems<T extends { id: string }>(items: readonly T[], section: ToolRailSection): T[] {
  const saved = toolRailOrder[section]
  if (!saved || saved.length === 0) return [...items]
  const rank = new Map<string, number>()
  saved.forEach((id, index) => rank.set(id, index))
  const fallback = new Map<string, number>()
  items.forEach((item, index) => fallback.set(item.id, index))
  return [...items].sort((left, right) => {
    const leftRank = rank.get(left.id)
    const rightRank = rank.get(right.id)
    if (leftRank !== undefined && rightRank !== undefined) return leftRank - rightRank
    if (leftRank !== undefined) return -1
    if (rightRank !== undefined) return 1
    return (fallback.get(left.id) ?? 0) - (fallback.get(right.id) ?? 0)
  })
}

let commitHandler: ((order: ToolRailOrder) => void) | null = null

export function setToolRailOrderCommit(handler: ((order: ToolRailOrder) => void) | null): void {
  commitHandler = handler
}

export function commitToolRailOrder(section: ToolRailSection, ids: readonly string[]): void {
  const next = ids.filter((id) => typeof id === 'string')
  if (next.length === 0) delete toolRailOrder[section]
  else toolRailOrder[section] = [...next]
  commitHandler?.({
    top: toolRailOrder.top ? [...toolRailOrder.top] : undefined,
    bottom: toolRailOrder.bottom ? [...toolRailOrder.bottom] : undefined,
  })
}

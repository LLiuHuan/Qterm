import { ref } from 'vue'

const STORAGE_KEY = 'qterm.recent-hosts.v1'

const MAX_RECENT_HOSTS = 24

function isRecordableHostId(hostId: string): boolean {
  return !!hostId && !hostId.startsWith('adhoc-')
}

function load(): string[] {
  try {
    const raw = globalThis.localStorage?.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw) as { hostIds?: unknown }
    if (!Array.isArray(parsed.hostIds)) return []

    const seen = new Set<string>()
    const ids: string[] = []
    for (const value of parsed.hostIds) {
      if (typeof value !== 'string' || !isRecordableHostId(value) || seen.has(value)) continue
      seen.add(value)
      ids.push(value)
      if (ids.length >= MAX_RECENT_HOSTS) break
    }
    return ids
  } catch {
    return []
  }
}

function persist(hostIds: readonly string[]): void {
  try {
    if (!hostIds.length) {
      globalThis.localStorage?.removeItem(STORAGE_KEY)
      return
    }
    globalThis.localStorage?.setItem(STORAGE_KEY, JSON.stringify({ hostIds }))
  } catch {}
}

const recentHostIds = ref<string[]>(load())

export function getRecentHostIds(): readonly string[] {
  return recentHostIds.value
}

export function recordHostUsed(hostId: string): void {
  if (!isRecordableHostId(hostId)) return
  const next = [hostId, ...recentHostIds.value.filter((id) => id !== hostId)].slice(0, MAX_RECENT_HOSTS)
  recentHostIds.value = next
  persist(next)
}

function recentRank(hostId: string): number {
  const index = recentHostIds.value.indexOf(hostId)
  return index === -1 ? Number.MAX_SAFE_INTEGER : index
}

export function sortHostsByRecency<T extends { id: string }>(hosts: readonly T[]): T[] {
  return hosts
    .map((host, index) => ({ host, index, rank: recentRank(host.id) }))
    .sort((a, b) => a.rank - b.rank || a.index - b.index)
    .map((item) => item.host)
}

export function clearRecentHosts(): void {
  recentHostIds.value = []
  persist([])
}

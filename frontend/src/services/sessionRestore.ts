const STORAGE_KEY = 'qterm.open-sessions.v1'

export function isRestorableHostId(hostId: string): boolean {
  return !!hostId && !hostId.startsWith('adhoc-')
}

export function readOpenSessions(): string[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw) as { hostIds?: unknown }
    if (!Array.isArray(parsed.hostIds)) return []
    return parsed.hostIds.filter((value): value is string => typeof value === 'string' && isRestorableHostId(value))
  } catch {
    return []
  }
}

export function mergeRestoreHostIds(
  current: string[],
  remaining: string[],
  isKnownHost: (hostId: string) => boolean,
): string[] {
  const merged: string[] = []
  const seen = new Set<string>()
  for (const hostId of [...current, ...remaining]) {
    if (!isRestorableHostId(hostId) || seen.has(hostId) || !isKnownHost(hostId)) continue
    seen.add(hostId)
    merged.push(hostId)
  }
  return merged
}

export function writeOpenSessions(hostIds: string[]): void {
  try {
    const restorable = hostIds.filter(isRestorableHostId)
    if (!restorable.length) {
      window.localStorage.removeItem(STORAGE_KEY)
      return
    }
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ hostIds: restorable }))
  } catch {}
}

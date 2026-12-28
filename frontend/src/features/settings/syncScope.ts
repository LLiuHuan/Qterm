export const SYNC_SCOPE_KEYS = [
  'hosts',
  'groups',
  'snippets',
  'proxies',
  'promptRules',
  'preferences',
  'ai',
  'knownHosts',
] as const

export type SyncScopeKey = (typeof SYNC_SCOPE_KEYS)[number]

const SYNC_SCOPE_KEY_SET: ReadonlySet<string> = new Set(SYNC_SCOPE_KEYS)

export function isSyncScopeKey(value: unknown): value is SyncScopeKey {
  return typeof value === 'string' && SYNC_SCOPE_KEY_SET.has(value)
}

export function normalizeSyncScope(scope: readonly string[] | null | undefined): SyncScopeKey[] {
  if (scope == null || !Array.isArray(scope)) return [...SYNC_SCOPE_KEYS]
  const selected = new Set<SyncScopeKey>()
  for (const value of scope) {
    if (isSyncScopeKey(value)) selected.add(value)
  }
  return SYNC_SCOPE_KEYS.filter((key) => selected.has(key))
}

export function canonicalSyncScope(scope: readonly string[]): SyncScopeKey[] {
  return normalizeSyncScope(scope)
}

export function setSyncScopeOption(
  scope: readonly string[] | null | undefined,
  key: SyncScopeKey,
  checked: boolean,
): SyncScopeKey[] {
  const selected = new Set<SyncScopeKey>(normalizeSyncScope(scope))
  if (checked) selected.add(key)
  else selected.delete(key)
  return SYNC_SCOPE_KEYS.filter((candidate) => selected.has(candidate))
}

export function sameSyncScope(
  left: readonly string[] | null | undefined,
  right: readonly string[] | null | undefined,
): boolean {
  const a = normalizeSyncScope(left)
  const b = normalizeSyncScope(right)
  return a.length === b.length && a.every((key, index) => key === b[index])
}

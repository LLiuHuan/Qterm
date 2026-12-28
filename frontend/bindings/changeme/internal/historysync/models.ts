export interface ConfigureInput {
  syncSessionHistory: boolean
}

export interface ConflictInfo {
  id: string
  label: string
  fields: string[] | null
  deviceName: string
  at: string
}

export enum ResolveChoice {
  $zero = '',

  ResolveLocal = 'local',
  ResolveRemote = 'remote',
}

export interface Status {
  version: number
  configured: boolean
  enabled: boolean
  e2eConfigured: boolean
  e2eEnabled: boolean
  e2eDeviceRevoked: boolean
  targetKind: string
  targetUnsupported: boolean
  pendingOutbox: number
  pendingChanges: number
  lastSyncAt?: string | null
  lastAttemptAt?: string | null
  lastErrorCode?: string
  lastErrorKey?: string
  conflictCount: number
  deviceId?: string
  deviceName?: string
}

export interface SyncResult {
  syncedAt: string
  pushed: number
  pulled: number
  applied: number
  deleted: number
  pending: number
  conflicts: number
}

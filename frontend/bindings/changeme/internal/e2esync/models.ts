export interface ConfigureInput {
  enabled: boolean
  includeCredentials: boolean
  autoSync: boolean
  scope?: string[] | null
  deviceName: string
}

export interface ConflictInfo {
  id: string
  collection: string
  label: string
  deviceId: string
  deviceName: string
  at: string
}

export interface DeviceInfo {
  deviceId: string
  name: string
  self: boolean
  revoked: boolean
  approvedBy: string
  createdAt: string
  revokedAt?: string
  revokedBy?: string
}

export interface Invite {
  code: string
  expiresAt: string
}

export interface Status {
  version: number
  configured: boolean
  enabled: boolean
  targetConfigured: boolean
  targetKind?: string
  targetMismatch: boolean
  targetUnsupported: boolean
  deviceId?: string
  deviceName?: string
  includeCredentials: boolean
  autoSync: boolean
  scope: string[] | null
  deviceRevoked: boolean
  devices: DeviceInfo[] | null
  lastSyncAt?: string | null
  lastAttemptAt?: string | null
  lastErrorCode?: string
  lastErrorKey?: string
  pendingOutbox: number
  conflictCount: number
}

export interface SyncConflictDiff {
  id: string
  collection: string
  label: string
  at: string
  currentPresent: boolean
  currentDeleted: boolean
  candidatePresent: boolean
  redacted: boolean
  truncated: boolean
  fields: SyncConflictFieldDiff[] | null
}

export interface SyncConflictFieldDiff {
  field: string
  currentValue: string
  candidateValue: string
  currentPresent: boolean
  candidatePresent: boolean
  redacted: boolean
  truncated: boolean
}

export interface SyncResult {
  syncedAt: string
  pushed: number
  pulled: number
  applied: boolean
  pending: number
  conflicts: number
}

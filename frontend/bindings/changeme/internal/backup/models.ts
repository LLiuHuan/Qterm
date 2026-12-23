export enum BackupMode {
  $zero = '',

  BackupModeVersioned = 'versioned',

  BackupModeLatest = 'latest',
}

export interface ConfigureInput {
  target: TargetInput
  mode?: BackupMode
  includeCredentials: boolean
  autoBackup: boolean
  intervalMinutes: number
  retention?: Retention | null
  notifyOnFailure?: boolean | null
  recoveryKey: string
}

export interface ConfigureResult {
  status: Status
  recoveryKey?: string
  recovered: boolean
}

export interface RestoreDrillResult {
  verifiedAt: string
  snapshotId: string
  snapshotCreatedAt: string
  sizeBytes: number
  counts: SnapshotCounts
  includeCredentials: boolean
  appVersion: string
  objectsVerified: number
}

export interface RestoreResult {
  snapshotId: string
  restoredAt: string
  rollbackSnapshotId: string
  includeCredentials: boolean
}

export interface Retention {
  keep: number
}

export interface RunResult {
  snapshotId: string
  createdAt: string
  sizeBytes: number
  pruned: number
  counts: SnapshotCounts
  includeCredentials: boolean
  trigger: SnapshotKind
}

export interface SnapshotCounts {
  hosts: number
  groups: number
  credentials: number
  snippets: number
  snippetGroups: number
  proxies: number
  promptRules: number
}

export interface SnapshotInfo {
  snapshotId: string
  createdAt: string
  generation?: number
  kind: SnapshotKind
  appVersion: string
  includeCredentials: boolean
  counts: SnapshotCounts
  sizeBytes: number
  source: string
}

export enum SnapshotKind {
  $zero = '',

  SnapshotManual = 'manual',
  SnapshotScheduled = 'scheduled',
  SnapshotPreRestore = 'pre-restore',
}

export interface SnapshotList {
  remote: SnapshotInfo[] | null
  rollback: SnapshotInfo[] | null
}

export interface Status {
  version: number
  configured: boolean
  hasUrk: boolean
  hasRecoveryKey: boolean
  targetKind: TargetKind
  mode?: BackupMode
  localPath: string
  webdavUrl: string
  webdavUsername: string
  webdavPasswordConfigured: boolean
  s3Endpoint: string
  s3Region: string
  s3Bucket: string
  s3Prefix: string
  s3AccessKeyId: string
  s3SecretConfigured: boolean
  secureTransport: boolean
  includeCredentials: boolean
  autoBackup: boolean
  intervalMinutes: number
  retention: Retention
  lastSuccessAt?: string | null
  lastAttemptAt?: string | null
  lastErrorCode?: string
  lastErrorKey?: string
  consecutiveFailures: number
  notifyOnFailure: boolean
  nextRetryAt?: string | null
  lastDrillAt?: string | null
  lastDrillErrorCode?: string
  lastDrillErrorKey?: string
}

export interface TargetInput {
  kind: TargetKind
  localPath: string
  webdavUrl: string
  webdavUsername: string
  webdavPassword: string
  s3Endpoint: string
  s3Region: string
  s3Bucket: string
  s3Prefix: string
  s3AccessKeyId: string
  s3SecretAccessKey: string
}

export enum TargetKind {
  $zero = '',

  TargetLocal = 'local',

  TargetWebDAV = 'webdav',

  TargetS3 = 's3',
}

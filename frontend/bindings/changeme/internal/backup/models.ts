export enum BackupMode {
  $zero = '',

  BackupModeVersioned = 'versioned',

  BackupModeLatest = 'latest',
}

export interface ConfigureInput {
  deviceName?: string
  target: TargetInput
  mode?: BackupMode
  includeCredentials: boolean
  autoBackup: boolean

  backupDisabled?: boolean | null
  intervalMinutes: number
  retention?: Retention | null
  notifyOnFailure?: boolean | null
  autoDrill?: boolean | null
  drillIntervalDays?: number | null
  recoveryKey: string

  password?: string
}

export interface ConfigureResult {
  status: Status
  recoveryKey?: string
  recovered: boolean
}

export interface OneDriveAuthChallenge {
  authId: string
  userCode: string
  verificationUri: string
  expiresAt: string
  intervalSeconds: number
  message?: string
}

export interface OneDriveAuthPoll {
  authId: string
  status: string
  intervalSeconds: number
}

export interface RecoveryKeyResult {
  status: Status
  recoveryKey: string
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

export interface RotateURKInput {
  password?: string
  removePassword?: boolean
}

export interface RotateURKResult {
  status: Status
  recoveryKey: string
  rotatedSnapshots: number
  rotatedRollbackSnapshots: number
  cleanupPending: boolean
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
  deviceName?: string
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

  SnapshotChange = 'change',

  SnapshotPreUpgrade = 'pre-upgrade',
  SnapshotPreRestore = 'pre-restore',

  SnapshotRestoreDrill = 'restore-drill',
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
  deviceName?: string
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
  s3VirtualHost: boolean
  oneDriveClientId?: string
  oneDriveNamespace?: string
  oneDriveTokenConfigured: boolean
  gitHubGistId?: string
  gitHubTokenConfigured: boolean
  giteeSnippetId?: string
  giteeTokenConfigured: boolean
  googleDriveClientId?: string
  googleDriveRoot?: string
  googleDriveTokenConfigured: boolean
  aliyunDriveClientId?: string
  aliyunDriveRoot?: string
  aliyunDriveDriveType?: string
  aliyunDriveTokenConfigured: boolean
  dropboxClientId?: string
  dropboxRoot?: string
  dropboxTokenConfigured: boolean
  pan123ClientId?: string
  pan123Root?: string
  pan123TokenConfigured: boolean
  yandexDiskClientId?: string
  yandexDiskRoot?: string
  yandexDiskAppFolder?: boolean
  yandexDiskTokenConfigured: boolean
  gitRepoUrl?: string
  gitRepoBranch?: string
  gitRepoUsername?: string
  gitRepoRoot?: string
  gitRepoTokenConfigured?: boolean
  secureTransport: boolean
  includeCredentials: boolean
  autoBackup: boolean
  backupDisabled?: boolean
  intervalMinutes: number
  retention: Retention
  lastSuccessAt?: string | null
  lastAttemptAt?: string | null
  lastErrorCode?: string
  lastErrorKey?: string
  consecutiveFailures: number
  notifyOnFailure: boolean
  nextRetryAt?: string | null
  autoDrill: boolean
  drillIntervalDays: number
  drillFailures: number
  nextDrillAt?: string | null
  lastDrillAt?: string | null
  lastDrillErrorCode?: string
  lastDrillErrorKey?: string
  hasPassword: boolean
  keyRotationPending: boolean
  keyRotationCleanupPending: boolean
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
  s3VirtualHost: boolean
  oneDriveClientId: string
  oneDriveNamespace: string
  oneDriveRefreshToken: string

  oneDriveAuthId?: string
  gitHubGistId: string
  gitHubToken: string
  giteeSnippetId: string
  giteeToken: string
  googleDriveClientId: string
  googleDriveClientSecret: string
  googleDriveRefreshToken: string

  googleDriveAccessToken: string
  googleDriveRoot: string
  aliyunDriveClientId: string
  aliyunDriveClientSecret: string
  aliyunDriveRefreshToken: string
  aliyunDriveAccessToken: string
  aliyunDriveRoot: string
  aliyunDriveDriveType: string
  dropboxClientId: string
  dropboxClientSecret: string
  dropboxRefreshToken: string
  dropboxAccessToken: string
  dropboxRoot: string
  pan123ClientId: string
  pan123ClientSecret: string
  pan123Root: string
  yandexDiskClientId: string
  yandexDiskClientSecret: string
  yandexDiskRefreshToken: string
  yandexDiskAccessToken: string
  yandexDiskRoot: string
  gitRepoUrl?: string
  gitRepoBranch?: string
  gitRepoUsername?: string
  gitRepoToken?: string
  gitRepoRoot?: string
  yandexDiskAppFolder?: boolean
}

export enum TargetKind {
  $zero = '',

  TargetLocal = 'local',

  TargetWebDAV = 'webdav',

  TargetS3 = 's3',

  TargetOneDrive = 'onedrive',

  TargetGitHubGist = 'github_gist',

  TargetGiteeSnippet = 'gitee_snippet',

  TargetGoogleDrive = 'google_drive',

  TargetAliyunDrive = 'aliyun_drive',

  TargetDropbox = 'dropbox',

  TargetPan123 = '123pan',

  TargetYandexDisk = 'yandex_disk',

  TargetGitRepo = 'git_repo',
}

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  ArchiveRestore,
  Box,
  Check,
  ChevronDown,
  CircleAlert,
  Cloud,
  CloudCog,
  CloudUpload,
  Code2,
  Copy,
  DatabaseBackup,
  ExternalLink,
  FolderOpen,
  GitBranch,
  HardDrive,
  HardDriveDownload,
  History,
  KeyRound,
  Loader2,
  LockKeyhole,
  RotateCw,
  Server,
  ShieldAlert,
  ShieldCheck,
} from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermCheckbox,
  QtermFormMessage,
  QtermInput,
  QtermNumberField,
  QtermSecretInput,
  QtermSettingsRow,
  QtermSettingsSectionHeader,
  QtermSwitch,
} from '@/components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '@/components/common/dialog'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Label,
  TabsContent,
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/common/control-primitives'
import {
  Select as QtermSelect,
  SelectContent,
  SelectItem as QtermSelectItem,
  SelectTrigger as QtermSelectTrigger,
  SelectValue,
} from '@/components/common/form-controls'
import { useI18n } from '@/locales'
import {
  CancelOneDriveAuth,
  ConfigureBackup,
  GetBackupStatus,
  ListBackupSnapshots,
  PollOneDriveAuth,
  RemoveBackupPassword,
  ReplaceBackupRecoveryKey,
  ResetLocalSync,
  ResumeBackupKeyOperation,
  RestoreBackup,
  RevealBackupRecoveryKey,
  RotateBackupURK,
  RunBackupNow,
  SelectBackupDirectory,
  SetBackupEnabled,
  SetBackupPassword,
  StartOneDriveAuth,
} from '../../../bindings/changeme/internal/app/service'
import { BackupMode, SnapshotKind, TargetKind } from '../../../bindings/changeme/internal/backup/models'
import type {
  ConfigureInput,
  RotateURKInput,
  SnapshotInfo,
  SnapshotList,
  Status,
} from '../../../bindings/changeme/internal/backup/models'
import { emitAssetChange, type AssetKind } from '../../services/assetEvents'
import { appendSafeDetail, decodeAppError } from '../../services/errors'
import { toast } from '../../services/toast'
import {
  CLOUD_REFRESH_TOKEN_MAX_BYTES,
  CLOUD_TOKEN_MAX_BYTES,
  DEFAULT_ALIYUN_DRIVE_TYPE,
  DEFAULT_ONEDRIVE_NAMESPACE,
  DEFAULT_ONEDRIVE_POLL_SECONDS,
  canReuseAliyunDriveCredential as canReuseAliyunDriveCredentialForStatus,
  canReuseDropboxCredential as canReuseDropboxCredentialForStatus,
  canReusePan123Credential as canReusePan123CredentialForStatus,
  canReuseYandexDiskCredential as canReuseYandexDiskCredentialForStatus,
  canReuseGiteeToken as canReuseGiteeTokenForStatus,
  canReuseGitRepoCredential as canReuseGitRepoCredentialForStatus,
  canReuseGitHubToken as canReuseGitHubTokenForStatus,
  canReuseGoogleDriveCredential as canReuseGoogleDriveCredentialForStatus,
  canReuseOneDriveToken as canReuseOneDriveTokenForStatus,
  formatCountdown,
  isValidAliyunDriveType,
  isValidCloudClientId,
  isValidCloudIdentifier,
  isValidCloudRoot,
  isValidCloudSecret,
  isValidGitRepoBranch,
  isValidGitRepoUrl,
  isValidGitRepoUsername,
  isValidS3VirtualHostEndpoint,
  isValidOneDriveClientId,
  isValidOneDriveNamespace,
  maxRetentionKeepForTarget,
  normalizeAliyunDriveType,
  normalizeGitRepoBranch,
  normalizeGitRepoUsername,
  normalizeCloudRoot,
  normalizeOneDriveNamespace,
  normalizePollIntervalSeconds,
  safeHttpUrl,
  validateDeviceNameInput,
} from './cloudBackup'
import { passwordConfirmError, validateBackupPassword } from './backupKeys'

const props = defineProps<{ section?: 'storage' | 'backup' | 'sync' }>()
const emit = defineEmits<{
  storageLoaded: [deviceName: string, configured: boolean]
  storageSaved: [deviceName: string]
  showSection: [section: 'storage' | 'backup']
  syncReset: []
}>()

const panelComponent = computed(() => (props.section ? TabsContent : 'section'))

const DEFAULT_INTERVAL_MINUTES = 1440
const MIN_INTERVAL_MINUTES = 1
const MAX_INTERVAL_MINUTES = 10080
const DEFAULT_RETENTION_KEEP = 10
const MIN_RETENTION_KEEP = 0
const MAX_RETENTION_KEEP = 365
const DEFAULT_NOTIFY_ON_FAILURE = true
const BACKUP_TARGET_KINDS: readonly TargetKind[] = [
  TargetKind.TargetLocal,
  TargetKind.TargetWebDAV,
  TargetKind.TargetS3,
  TargetKind.TargetOneDrive,
  TargetKind.TargetGitHubGist,
  TargetKind.TargetGiteeSnippet,
  TargetKind.TargetGoogleDrive,
  TargetKind.TargetAliyunDrive,
  TargetKind.TargetDropbox,
  TargetKind.TargetGitRepo,
]

const ASSET_KINDS: readonly AssetKind[] = [
  'host',
  'group',
  'snippet',
  'snippetGroup',
  'credential',
  'proxy',
  'credentialPromptRule',
]

const ERROR_KEY_MAP: Record<string, string> = {
  'backup.error.invalidRecoveryKey': 'settings.backup.error.invalidRecoveryKey',
  'backup.error.keyringMismatch': 'settings.backup.error.keyringMismatch',
  'backup.error.recoveryRequired': 'settings.backup.error.recoveryRequired',
  'backup.error.integrity': 'settings.backup.error.integrity',
  'backup.error.unsupportedVersion': 'settings.backup.error.unsupportedVersion',
  'backup.error.tooLarge': 'settings.backup.error.tooLarge',
  'backup.error.invalidInput': 'settings.backup.error.invalidInput',
  'backup.error.notConfigured': 'settings.backup.error.notConfigured',
  'backup.error.disabled': 'settings.backup.error.disabled',
  'backup.error.recoveryUnavailable': 'settings.backup.error.recoveryUnavailable',
  'backup.error.snapshotNotFound': 'settings.backup.error.snapshotNotFound',
  'backup.error.busy': 'settings.backup.error.busy',
  'backup.error.targetAuth': 'settings.backup.error.targetAuth',
  'backup.error.targetTransport': 'settings.backup.error.targetTransport',
  'backup.error.targetRejected': 'settings.backup.error.targetRejected',
  'backup.error.failed': 'settings.backup.error.failed',
  'backup.error.dialogUnavailable': 'settings.backup.error.dialogUnavailable',
  'backup.error.rollbackDetected': 'settings.backup.error.rollbackDetected',
  'backup.error.notificationUnavailable': 'settings.backup.error.notificationUnavailable',
  'backup.error.notificationFailed': 'settings.backup.error.notificationFailed',
  'backup.error.targetCapacity': 'settings.backup.error.targetCapacity',
  'backup.error.invalidPassword': 'settings.backup.error.invalidPassword',
  'backup.error.weakPassword': 'settings.backup.error.weakPassword',
  'backup.error.passwordRequired': 'settings.backup.error.passwordRequired',
  'backup.error.passwordNotConfigured': 'settings.backup.error.passwordNotConfigured',
  'backup.error.keyRotationPending': 'settings.backup.error.keyRotationPending',
  'backup.error.rotationUnsupported': 'settings.backup.error.rotationUnsupported',
  'backup.error.syncResetRequired': 'settings.backup.error.syncResetRequired',
  'sync.error.resetFailed': 'settings.sync.error.resetFailed',
  'sync.error.busy': 'settings.sync.error.busy',
  'error.cancelled': 'settings.backup.error.cancelled',
  'error.timeout': 'settings.backup.error.timeout',
  'error.unknown': 'settings.backup.error.unknown',
}

type BackupField =
  | 'localPath'
  | 'webdavUrl'
  | 'webdavUsername'
  | 'webdavPassword'
  | 's3Endpoint'
  | 's3Region'
  | 's3Bucket'
  | 's3Prefix'
  | 's3AccessKeyId'
  | 's3SecretAccessKey'
  | 'deviceName'
  | 'oneDriveClientId'
  | 'oneDriveNamespace'
  | 'gitHubGistId'
  | 'gitHubToken'
  | 'giteeSnippetId'
  | 'giteeToken'
  | 'googleDriveClientId'
  | 'googleDriveClientSecret'
  | 'googleDriveRefreshToken'
  | 'googleDriveAccessToken'
  | 'googleDriveRoot'
  | 'aliyunDriveClientId'
  | 'aliyunDriveClientSecret'
  | 'aliyunDriveRefreshToken'
  | 'aliyunDriveAccessToken'
  | 'aliyunDriveRoot'
  | 'aliyunDriveType'
  | 'dropboxClientId'
  | 'dropboxClientSecret'
  | 'dropboxRefreshToken'
  | 'dropboxAccessToken'
  | 'dropboxRoot'
  | 'pan123ClientId'
  | 'pan123ClientSecret'
  | 'pan123Root'
  | 'yandexDiskClientId'
  | 'yandexDiskClientSecret'
  | 'yandexDiskRefreshToken'
  | 'yandexDiskAccessToken'
  | 'yandexDiskRoot'
  | 'gitRepoUrl'
  | 'gitRepoBranch'
  | 'gitRepoUsername'
  | 'gitRepoToken'
  | 'gitRepoRoot'
  | 'intervalMinutes'
  | 'retentionKeep'
type RestoreSource = 'remote' | 'rollback'
type OneDriveAuthPhase = 'idle' | 'starting' | 'pending' | 'slow_down' | 'completed' | 'declined' | 'expired' | 'error'
type OneDriveCopyState = 'idle' | 'code-copied' | 'link-copied' | 'code-failed' | 'link-failed'
type RecoverMode = 'recoveryKey' | 'password'
type PasswordDialogMode = 'set' | 'change' | 'remove'

const { t, locale } = useI18n()

const status = ref<Status | null>(null)
const snapshots = ref<Required<Pick<SnapshotList, 'remote' | 'rollback'>>>({ remote: [], rollback: [] })
const loading = ref(true)
const loadError = ref('')
const statusActionError = ref('')
const snapshotsLoading = ref(false)
const snapshotsError = ref('')

const targetKind = ref<TargetKind>(TargetKind.TargetLocal)
const targetDescriptions: Partial<Record<TargetKind, string>> = {
  [TargetKind.TargetLocal]: 'settings.backup.config.targetLocalDescription',
  [TargetKind.TargetWebDAV]: 'settings.backup.config.targetWebdavDescription',
  [TargetKind.TargetS3]: 'settings.backup.config.targetS3Description',
  [TargetKind.TargetOneDrive]: 'settings.backup.config.targetOneDriveDescription',
  [TargetKind.TargetGitHubGist]: 'settings.backup.config.targetGitHubGistDescription',
  [TargetKind.TargetGiteeSnippet]: 'settings.backup.config.targetGiteeSnippetDescription',
  [TargetKind.TargetGoogleDrive]: 'settings.backup.config.targetGoogleDriveDescription',
  [TargetKind.TargetAliyunDrive]: 'settings.backup.config.targetAliyunDriveDescription',
  [TargetKind.TargetDropbox]: 'settings.backup.config.targetDropboxDescription',
  [TargetKind.TargetPan123]: 'settings.backup.config.targetPan123Description',
  [TargetKind.TargetYandexDisk]: 'settings.backup.config.targetYandexDiskDescription',
  [TargetKind.TargetGitRepo]: 'settings.backup.config.targetGitRepoDescription',
}
const localPath = ref('')
const webdavUrl = ref('')
const webdavUsername = ref('')
const webdavPassword = ref('')
const s3Endpoint = ref('')
const s3Region = ref('')
const s3Bucket = ref('')
const s3Prefix = ref('')
const s3AccessKeyId = ref('')
const s3SecretAccessKey = ref('')
const s3VirtualHost = ref(false)
const deviceName = ref('')
const oneDriveClientId = ref('')
const oneDriveNamespace = ref(DEFAULT_ONEDRIVE_NAMESPACE)
const gitHubGistId = ref('')
const gitHubToken = ref('')
const giteeSnippetId = ref('')
const giteeToken = ref('')
const googleDriveClientId = ref('')
const googleDriveClientSecret = ref('')
const googleDriveRefreshToken = ref('')
const googleDriveAccessToken = ref('')
const googleDriveRoot = ref('')
const aliyunDriveClientId = ref('')
const aliyunDriveClientSecret = ref('')
const aliyunDriveRefreshToken = ref('')
const aliyunDriveAccessToken = ref('')
const aliyunDriveRoot = ref('')
const aliyunDriveType = ref(DEFAULT_ALIYUN_DRIVE_TYPE)
const dropboxClientId = ref('')
const dropboxClientSecret = ref('')
const dropboxRefreshToken = ref('')
const dropboxAccessToken = ref('')
const dropboxRoot = ref('')
const pan123ClientId = ref('')
const pan123ClientSecret = ref('')
const pan123Root = ref('')
const yandexDiskClientId = ref('')
const yandexDiskClientSecret = ref('')
const yandexDiskRefreshToken = ref('')
const yandexDiskAccessToken = ref('')
const yandexDiskRoot = ref('')
const yandexDiskAppFolder = ref(false)
const gitRepoUrl = ref('')
const gitRepoBranch = ref('')
const gitRepoUsername = ref('')
const gitRepoToken = ref('')
const gitRepoRoot = ref('')
const backupEnabled = ref(false)
const togglingBackup = ref(false)
const snapshotsSectionRef = ref<HTMLElement | null>(null)
const includeCredentials = ref(false)
const autoBackup = ref(false)
const notifyOnFailure = ref(DEFAULT_NOTIFY_ON_FAILURE)
const backupMode = ref<BackupMode>(BackupMode.BackupModeVersioned)
const intervalMinutes = ref<number | undefined>(DEFAULT_INTERVAL_MINUTES)
const retentionKeep = ref<number | undefined>(DEFAULT_RETENTION_KEEP)
const fieldErrors = reactive<Record<BackupField, string>>({
  localPath: '',
  webdavUrl: '',
  webdavUsername: '',
  webdavPassword: '',
  s3Endpoint: '',
  s3Region: '',
  s3Bucket: '',
  s3Prefix: '',
  s3AccessKeyId: '',
  s3SecretAccessKey: '',
  deviceName: '',
  oneDriveClientId: '',
  oneDriveNamespace: '',
  gitHubGistId: '',
  gitHubToken: '',
  giteeSnippetId: '',
  giteeToken: '',
  googleDriveClientId: '',
  googleDriveClientSecret: '',
  googleDriveRefreshToken: '',
  googleDriveAccessToken: '',
  googleDriveRoot: '',
  aliyunDriveClientId: '',
  aliyunDriveClientSecret: '',
  aliyunDriveRefreshToken: '',
  aliyunDriveAccessToken: '',
  aliyunDriveRoot: '',
  aliyunDriveType: '',
  dropboxClientId: '',
  dropboxClientSecret: '',
  dropboxRefreshToken: '',
  dropboxAccessToken: '',
  dropboxRoot: '',
  pan123ClientId: '',
  pan123ClientSecret: '',
  pan123Root: '',
  yandexDiskClientId: '',
  yandexDiskClientSecret: '',
  yandexDiskRefreshToken: '',
  yandexDiskAccessToken: '',
  yandexDiskRoot: '',
  gitRepoUrl: '',
  gitRepoBranch: '',
  gitRepoUsername: '',
  gitRepoToken: '',
  gitRepoRoot: '',
  intervalMinutes: '',
  retentionKeep: '',
})

const storageError = ref('')
const storageSuccess = ref('')
const backupError = ref('')
const backupSuccess = ref('')

const saving = ref(false)
const running = ref(false)
const revealing = ref(false)
const revealError = ref('')
const choosingDirectory = ref(false)
const restoring = ref(false)
const keyOpBusy = ref(false)
const resumingKeyOp = ref(false)

const recoveryDialogOpen = ref(false)
const recoveryKey = ref('')
const recoveryAcknowledged = ref(false)
const copyState = ref<'idle' | 'copied' | 'failed'>('idle')

const recoveryHelpTooltipOpen = ref(false)
const recoveryHelpTooltipArmed = ref(false)

const recoverDialogOpen = ref(false)
const recoverMode = ref<RecoverMode>('recoveryKey')
const recoverKeyInput = ref('')
const recoverPasswordInput = ref('')
const recoverError = ref('')
const recoverPayload = ref<ConfigureInput | null>(null)

const recoverFeedbackArea = ref<'storage' | 'backup'>('backup')

const restoreDialogOpen = ref(false)
const restoreTarget = ref<SnapshotInfo | null>(null)
const restoreError = ref('')
const restoreSource = ref<RestoreSource>('remote')
const restoreSyncResetRequired = ref(false)

const oneDriveDialogOpen = ref(false)
const oneDriveAuthStarting = ref(false)
const oneDriveAuthStatus = ref<OneDriveAuthPhase>('idle')
const oneDriveUserCode = ref('')
const oneDriveVerificationUri = ref('')
const oneDriveAuthMessage = ref('')
const oneDriveAuthExpiresAt = ref('')
const oneDriveAuthIntervalSeconds = ref(DEFAULT_ONEDRIVE_POLL_SECONDS)
const oneDriveAuthError = ref('')
const oneDriveNow = ref(Date.now())
const oneDriveCopyState = ref<OneDriveCopyState>('idle')
const oneDriveAuthId = ref('')
const oneDriveAuthorizedClientId = ref('')
const oneDriveAuthExpiryMs = ref(0)
const oneDriveExpired = ref(false)

const passwordDialogOpen = ref(false)
const passwordDialogMode = ref<PasswordDialogMode>('set')
const passwordInput = ref('')
const passwordConfirmInput = ref('')
const passwordDialogError = ref('')
const replaceKeyDialogOpen = ref(false)
const replaceKeyError = ref('')
const rotateDialogOpen = ref(false)
const rotatePasswordInput = ref('')
const rotatePasswordConfirmInput = ref('')
const rotateRemovePassword = ref(false)
const rotateConfirmed = ref(false)
const rotateError = ref('')
const rotationResult = ref<{
  rotatedSnapshots: number
  rotatedRollbackSnapshots: number
  cleanupPending: boolean
} | null>(null)
const rotationResumeError = ref('')

let alive = true
let snapshotsRequestId = 0
let oneDriveAuthGeneration = 0
let oneDrivePendingAuthId = ''
let oneDrivePendingClientId = ''
let oneDrivePollTimer: ReturnType<typeof setTimeout> | null = null
let oneDriveClockTimer: ReturnType<typeof setInterval> | null = null
let oneDriveAuthExpiryTimer: ReturnType<typeof setTimeout> | null = null

const busy = computed(
  () =>
    saving.value ||
    running.value ||
    revealing.value ||
    choosingDirectory.value ||
    restoring.value ||
    oneDriveAuthStarting.value ||
    keyOpBusy.value ||
    resumingKeyOp.value ||
    togglingBackup.value,
)
const formDisabled = computed(() => busy.value)

const isConfigured = computed(() => status.value?.configured === true)
const backupsPaused = computed(() => status.value?.backupDisabled === true)
const canRunBackup = computed(
  () => isConfigured.value && backupEnabled.value && !backupsPaused.value && status.value?.hasUrk === true,
)
const pendingBackupEnable = computed(
  () =>
    backupEnabled.value &&
    (!isConfigured.value || status.value?.backupDisabled === true || status.value?.hasUrk !== true),
)
const runBackupHint = computed(() => {
  if (!backupEnabled.value) return t('settings.backup.status.runDisabledHint')
  if (backupsPaused.value) return t('settings.backup.status.runDisabledHint')
  if (!isConfigured.value) return t('settings.backup.status.notConfiguredRunHint')
  return undefined
})
const canReveal = computed(() => Boolean(status.value?.hasUrk && status.value?.hasRecoveryKey))
const rotationPending = computed(() =>
  Boolean(status.value && (status.value.keyRotationPending || status.value.keyRotationCleanupPending)),
)
const showRotationBanner = computed(() => rotationPending.value || rotationResult.value?.cleanupPending === true)
const keyOperationLocked = computed(() => rotationPending.value || rotationResult.value?.cleanupPending === true)
const canManageKeys = computed(() => isConfigured.value && status.value?.hasUrk === true)
const securityActionsDisabled = computed(() => busy.value || !canManageKeys.value || keyOperationLocked.value)
const rotationUnsupportedTarget = computed(
  () =>
    status.value?.configured === true &&
    (status.value.targetKind === TargetKind.TargetGitHubGist ||
      status.value.targetKind === TargetKind.TargetGiteeSnippet),
)
const rotationPendingMessage = computed(() => {
  const current = status.value
  if (current?.keyRotationCleanupPending) return t('settings.backup.status.keyRotationCleanupPending')
  if (current?.keyRotationPending) return t('settings.backup.status.keyRotationPending')
  if (rotationResult.value?.cleanupPending) return t('settings.backup.status.keyRotationCleanupPending')
  return ''
})
const recoverDialogTitle = computed(() =>
  recoverMode.value === 'password' ? t('settings.backup.recover.titlePassword') : t('settings.backup.recover.title'),
)
const recoverDialogDescription = computed(() =>
  recoverMode.value === 'password'
    ? t('settings.backup.recover.descriptionPassword')
    : t('settings.backup.recover.description'),
)
const passwordDialogTitle = computed(() => {
  if (passwordDialogMode.value === 'change') return t('settings.backup.password.titleChange')
  if (passwordDialogMode.value === 'remove') return t('settings.backup.password.titleRemove')
  return t('settings.backup.password.titleSet')
})
const passwordDialogDescription = computed(() => {
  if (passwordDialogMode.value === 'change') return t('settings.backup.password.descriptionChange')
  if (passwordDialogMode.value === 'remove') return t('settings.backup.password.descriptionRemove')
  return t('settings.backup.password.descriptionSet')
})
const passwordDialogSubmitLabel = computed(() => {
  if (passwordDialogMode.value === 'change') return t('settings.backup.password.submitChange')
  if (passwordDialogMode.value === 'remove') return t('settings.backup.password.removeConfirm')
  return t('settings.backup.password.submitSet')
})
const hasFailureInfo = computed(() => {
  const current = status.value
  return Boolean(current && (current.consecutiveFailures > 0 || current.lastErrorKey || current.lastErrorCode))
})
const insecureWebdav = computed(() => {
  const current = status.value
  return Boolean(
    current &&
    current.configured &&
    current.targetKind === TargetKind.TargetWebDAV &&
    current.secureTransport === false,
  )
})
const insecureS3 = computed(() => {
  const current = status.value
  return Boolean(
    current && current.configured && current.targetKind === TargetKind.TargetS3 && current.secureTransport === false,
  )
})
const targetKindLabel = computed(() => {
  const current = status.value
  if (!current || !current.configured) return ''
  if (current.targetKind === TargetKind.TargetLocal) return t('settings.backup.status.targetLocal')
  if (current.targetKind === TargetKind.TargetWebDAV) return t('settings.backup.status.targetWebdav')
  if (current.targetKind === TargetKind.TargetS3) return t('settings.backup.status.targetS3')
  if (current.targetKind === TargetKind.TargetOneDrive) return t('settings.backup.status.targetOneDrive')
  if (current.targetKind === TargetKind.TargetGitHubGist) return t('settings.backup.status.targetGitHubGist')
  if (current.targetKind === TargetKind.TargetGiteeSnippet) return t('settings.backup.status.targetGiteeSnippet')
  if (current.targetKind === TargetKind.TargetGoogleDrive) return t('settings.backup.status.targetGoogleDrive')
  if (current.targetKind === TargetKind.TargetAliyunDrive) return t('settings.backup.status.targetAliyunDrive')
  if (current.targetKind === TargetKind.TargetDropbox) return t('settings.backup.status.targetDropbox')
  if (current.targetKind === TargetKind.TargetPan123) return t('settings.backup.status.targetPan123')
  if (current.targetKind === TargetKind.TargetYandexDisk) return t('settings.backup.status.targetYandexDisk')
  if (current.targetKind === TargetKind.TargetGitRepo) return t('settings.backup.status.targetGitRepo')
  return ''
})
const targetSummary = computed(() => {
  const current = status.value
  if (!current || !current.configured) return ''
  if (current.targetKind === TargetKind.TargetLocal) return current.localPath
  if (current.targetKind === TargetKind.TargetWebDAV) return current.webdavUrl
  if (current.targetKind === TargetKind.TargetS3) {
    const prefix = normalizeS3Prefix(current.s3Prefix)
    return `${normalizeS3Endpoint(current.s3Endpoint)} · ${current.s3Bucket}${prefix ? `/${prefix}` : ''}`
  }
  if (current.targetKind === TargetKind.TargetOneDrive) {
    return `${current.oneDriveClientId ?? ''} · ${normalizeOneDriveNamespace(current.oneDriveNamespace ?? '')}`
  }
  if (current.targetKind === TargetKind.TargetGitHubGist) return current.gitHubGistId ?? ''
  if (current.targetKind === TargetKind.TargetGiteeSnippet) return current.giteeSnippetId ?? ''
  if (current.targetKind === TargetKind.TargetGoogleDrive) {
    const root = normalizeCloudRoot(current.googleDriveRoot ?? '') || 'qterm-backup/v1'
    return `${current.googleDriveClientId ?? ''} · ${root}`
  }
  if (current.targetKind === TargetKind.TargetAliyunDrive) {
    const root = normalizeCloudRoot(current.aliyunDriveRoot ?? '') || 'qterm-backup/v1'
    const driveType = normalizeAliyunDriveType(current.aliyunDriveDriveType ?? '')
    return `${current.aliyunDriveClientId ?? ''} · ${driveType} · ${root}`
  }
  if (current.targetKind === TargetKind.TargetDropbox) {
    const root = normalizeCloudRoot(current.dropboxRoot ?? '') || 'qterm-backup/v1'
    return `${current.dropboxClientId ?? ''} · ${root}`
  }
  if (current.targetKind === TargetKind.TargetPan123) {
    const root = normalizeCloudRoot(current.pan123Root ?? '') || 'qterm-backup/v1'
    return `${current.pan123ClientId ?? ''} · ${root}`
  }
  if (current.targetKind === TargetKind.TargetYandexDisk) {
    const root = normalizeCloudRoot(current.yandexDiskRoot ?? '') || 'qterm-backup/v1'
    return `${current.yandexDiskClientId ?? ''} · ${root}`
  }
  if (current.targetKind === TargetKind.TargetGitRepo) {
    const branch = normalizeGitRepoBranch(current.gitRepoBranch ?? '')
    const root = normalizeCloudRoot(current.gitRepoRoot ?? '') || 'qterm-backup/v1'
    return `${current.gitRepoUrl ?? ''} · ${branch} · ${root}`
  }
  return ''
})
const lastErrorMessage = computed(() => errorTextForKey(status.value?.lastErrorKey))

const canReusePassword = computed(() => {
  const current = status.value
  if (
    !current ||
    !current.configured ||
    current.targetKind !== TargetKind.TargetWebDAV ||
    !current.webdavPasswordConfigured
  ) {
    return false
  }
  return (
    normalizeWebdavUrl(webdavUrl.value) === normalizeWebdavUrl(current.webdavUrl) &&
    webdavUsername.value.trim() === current.webdavUsername
  )
})
const webdavPasswordPlaceholder = computed(() =>
  canReusePassword.value
    ? t('settings.backup.config.webdavPasswordKeptPlaceholder')
    : t('settings.backup.config.webdavPasswordPlaceholder'),
)
const webdavUrlIsHttp = computed(() => /^http:\/\//i.test(webdavUrl.value.trim()))

const canReuseS3Secret = computed(() => {
  const current = status.value
  if (!current || !current.configured || current.targetKind !== TargetKind.TargetS3 || !current.s3SecretConfigured) {
    return false
  }
  return (
    normalizeS3Endpoint(s3Endpoint.value) === normalizeS3Endpoint(current.s3Endpoint) &&
    s3Region.value.trim() === current.s3Region.trim() &&
    s3Bucket.value.trim() === current.s3Bucket.trim() &&
    normalizeS3Prefix(s3Prefix.value) === normalizeS3Prefix(current.s3Prefix) &&
    s3AccessKeyId.value.trim() === current.s3AccessKeyId.trim()
  )
})
const s3SecretAccessKeyPlaceholder = computed(() =>
  canReuseS3Secret.value
    ? t('settings.backup.config.s3SecretAccessKeyKeptPlaceholder')
    : t('settings.backup.config.s3SecretAccessKeyPlaceholder'),
)
const s3EndpointIsHttp = computed(() => /^http:\/\//i.test(s3Endpoint.value.trim()))

const maxRetentionForTarget = computed(() => maxRetentionKeepForTarget(targetKind.value))
const isGiteeSnippetTarget = computed(() => targetKind.value === TargetKind.TargetGiteeSnippet)

const canReuseOneDriveToken = computed(() => {
  const current = status.value
  return Boolean(current && canReuseOneDriveTokenForStatus(current, oneDriveClientId.value))
})
const canReuseGitHubToken = computed(() => Boolean(status.value && canReuseGitHubTokenForStatus(status.value)))
const canReuseGiteeToken = computed(() => Boolean(status.value && canReuseGiteeTokenForStatus(status.value)))

const canReuseGoogleDriveCredential = computed(() => {
  const current = status.value
  return Boolean(current && canReuseGoogleDriveCredentialForStatus(current, googleDriveClientId.value))
})
const canReuseAliyunDriveCredential = computed(() => {
  const current = status.value
  return Boolean(current && canReuseAliyunDriveCredentialForStatus(current, aliyunDriveClientId.value))
})
const canReuseDropboxCredential = computed(() => {
  const current = status.value
  return Boolean(current && canReuseDropboxCredentialForStatus(current, dropboxClientId.value))
})
const canReusePan123Credential = computed(() => {
  const current = status.value
  return Boolean(current && canReusePan123CredentialForStatus(current, pan123ClientId.value))
})
const canReuseYandexDiskCredential = computed(() => {
  const current = status.value
  return Boolean(current && canReuseYandexDiskCredentialForStatus(current, yandexDiskClientId.value))
})
const canReuseGitRepoCredential = computed(() => {
  const current = status.value
  return Boolean(
    current &&
    canReuseGitRepoCredentialForStatus(current, gitRepoUrl.value, gitRepoBranch.value, gitRepoUsername.value),
  )
})
const googleDriveSecretPlaceholder = computed(() =>
  canReuseGoogleDriveCredential.value
    ? t('settings.backup.config.googleDriveClientSecretKeptPlaceholder')
    : t('settings.backup.config.googleDriveClientSecretPlaceholder'),
)
const googleDriveRefreshPlaceholder = computed(() =>
  canReuseGoogleDriveCredential.value
    ? t('settings.backup.config.googleDriveRefreshTokenKeptPlaceholder')
    : t('settings.backup.config.googleDriveRefreshTokenPlaceholder'),
)
const googleDriveAccessPlaceholder = computed(() =>
  canReuseGoogleDriveCredential.value
    ? t('settings.backup.config.googleDriveAccessTokenKeptPlaceholder')
    : t('settings.backup.config.googleDriveAccessTokenPlaceholder'),
)
const aliyunDriveSecretPlaceholder = computed(() =>
  canReuseAliyunDriveCredential.value
    ? t('settings.backup.config.aliyunDriveClientSecretKeptPlaceholder')
    : t('settings.backup.config.aliyunDriveClientSecretPlaceholder'),
)
const aliyunDriveRefreshPlaceholder = computed(() =>
  canReuseAliyunDriveCredential.value
    ? t('settings.backup.config.aliyunDriveRefreshTokenKeptPlaceholder')
    : t('settings.backup.config.aliyunDriveRefreshTokenPlaceholder'),
)
const dropboxSecretPlaceholder = computed(() =>
  canReuseDropboxCredential.value
    ? t('settings.backup.config.dropboxClientSecretKeptPlaceholder')
    : t('settings.backup.config.dropboxClientSecretPlaceholder'),
)
const dropboxRefreshPlaceholder = computed(() =>
  canReuseDropboxCredential.value
    ? t('settings.backup.config.dropboxRefreshTokenKeptPlaceholder')
    : t('settings.backup.config.dropboxRefreshTokenPlaceholder'),
)
const aliyunDriveAccessPlaceholder = computed(() =>
  canReuseAliyunDriveCredential.value
    ? t('settings.backup.config.aliyunDriveAccessTokenKeptPlaceholder')
    : t('settings.backup.config.aliyunDriveAccessTokenPlaceholder'),
)
const pan123SecretPlaceholder = computed(() =>
  canReusePan123Credential.value
    ? t('settings.backup.config.pan123ClientSecretKeptPlaceholder')
    : t('settings.backup.config.pan123ClientSecretPlaceholder'),
)
const yandexDiskSecretPlaceholder = computed(() =>
  canReuseYandexDiskCredential.value
    ? t('settings.backup.config.yandexDiskClientSecretKeptPlaceholder')
    : t('settings.backup.config.yandexDiskClientSecretPlaceholder'),
)
const yandexDiskRefreshPlaceholder = computed(() =>
  canReuseYandexDiskCredential.value
    ? t('settings.backup.config.yandexDiskRefreshTokenKeptPlaceholder')
    : t('settings.backup.config.yandexDiskRefreshTokenPlaceholder'),
)
const yandexDiskAccessPlaceholder = computed(() =>
  canReuseYandexDiskCredential.value
    ? t('settings.backup.config.yandexDiskAccessTokenKeptPlaceholder')
    : t('settings.backup.config.yandexDiskAccessTokenPlaceholder'),
)
const gitRepoTokenPlaceholder = computed(() =>
  canReuseGitRepoCredential.value
    ? t('settings.backup.config.gitRepoTokenKeptPlaceholder')
    : t('settings.backup.config.gitRepoTokenPlaceholder'),
)

const oneDriveAuthReady = computed(
  () =>
    !oneDriveExpired.value &&
    oneDriveAuthId.value !== '' &&
    oneDriveAuthorizedClientId.value === oneDriveClientId.value.trim() &&
    oneDriveAuthExpiryMs.value > Date.now(),
)
const oneDriveAuthorized = computed(() => oneDriveAuthReady.value || canReuseOneDriveToken.value)
const oneDriveConnectLabel = computed(() =>
  oneDriveAuthorized.value
    ? t('settings.backup.config.oneDriveReconnect')
    : t('settings.backup.config.oneDriveConnect'),
)
const oneDriveAuthCountdown = computed(() =>
  formatCountdown(Math.max(0, oneDriveAuthExpiryMs.value - oneDriveNow.value)),
)
const oneDriveVerificationLink = computed(() => safeHttpUrl(oneDriveVerificationUri.value))
const oneDriveCopyFailed = computed(
  () => oneDriveCopyState.value === 'code-failed' || oneDriveCopyState.value === 'link-failed',
)
const oneDriveDialogCloseLabel = computed(() =>
  oneDriveAuthStatus.value === 'error' ||
  oneDriveAuthStatus.value === 'declined' ||
  oneDriveAuthStatus.value === 'expired' ||
  oneDriveAuthStatus.value === 'completed'
    ? t('settings.backup.oneDriveAuth.close')
    : t('settings.backup.oneDriveAuth.cancel'),
)

const remoteSnapshots = computed<SnapshotInfo[]>(() => snapshots.value.remote ?? [])
const rollbackSnapshots = computed<SnapshotInfo[]>(() => snapshots.value.rollback ?? [])
const hasAnySnapshots = computed(() => remoteSnapshots.value.length > 0 || rollbackSnapshots.value.length > 0)

const isLatestMode = computed(() => status.value?.mode === BackupMode.BackupModeLatest)
const statusModeLabel = computed(() =>
  isLatestMode.value ? t('settings.backup.status.modeLatest') : t('settings.backup.status.modeVersioned'),
)
const statusRetentionText = computed(() => {
  if (isLatestMode.value) return t('settings.backup.status.retentionLatest')
  const keep = status.value?.retention?.keep
  if (typeof keep !== 'number' || !Number.isInteger(keep) || keep < MIN_RETENTION_KEEP || keep > MAX_RETENTION_KEEP) {
    return t('settings.backup.status.retention', { keep: DEFAULT_RETENTION_KEEP })
  }
  return keep === 0 ? t('settings.backup.status.retentionNone') : t('settings.backup.status.retention', { keep })
})
const copyButtonLabel = computed(() =>
  copyState.value === 'copied' ? t('settings.backup.recovery.copied') : t('settings.backup.recovery.copy'),
)

const restoreIsRollback = computed(() => restoreSource.value === 'rollback')
const restoreDialogTitle = computed(() =>
  restoreIsRollback.value
    ? t('settings.backup.snapshots.restoreRollbackTitle')
    : t('settings.backup.snapshots.restoreTitle'),
)
const restoreDialogDescription = computed(() =>
  restoreIsRollback.value
    ? t('settings.backup.snapshots.restoreRollbackDescription')
    : t('settings.backup.snapshots.restoreDescription'),
)
const restoreDialogWarning = computed(() =>
  restoreIsRollback.value
    ? t('settings.backup.snapshots.restoreRollbackWarning')
    : t('settings.backup.snapshots.restoreWarning'),
)
const restoreIncludesCredentials = computed(
  () => restoreIsRollback.value || restoreTarget.value?.includeCredentials === true,
)
const restoreCredentialsText = computed(() => {
  if (restoreIsRollback.value) return t('settings.backup.snapshots.restoreRollbackCredentials')
  return restoreTarget.value?.includeCredentials
    ? t('settings.backup.snapshots.restoreWithCredentials')
    : t('settings.backup.snapshots.restoreNoCredentials')
})
const restoreDialogConfirm = computed(() =>
  restoreIsRollback.value
    ? t('settings.backup.snapshots.restoreRollbackConfirm')
    : t('settings.backup.snapshots.restoreConfirm'),
)

const recoverTargetLabel = computed(() => {
  const payload = recoverPayload.value
  if (!payload) return ''
  if (payload.target.kind === TargetKind.TargetLocal) {
    return `${t('settings.backup.config.targetLocal')} · ${payload.target.localPath}`
  }
  if (payload.target.kind === TargetKind.TargetS3) {
    return `${t('settings.backup.config.targetS3')} · ${payload.target.s3Endpoint}`
  }
  if (payload.target.kind === TargetKind.TargetOneDrive) {
    return `${t('settings.backup.config.targetOneDrive')} · ${normalizeOneDriveNamespace(payload.target.oneDriveNamespace)}`
  }
  if (payload.target.kind === TargetKind.TargetGitHubGist) {
    return `${t('settings.backup.config.targetGitHubGist')} · ${payload.target.gitHubGistId}`
  }
  if (payload.target.kind === TargetKind.TargetGiteeSnippet) {
    return `${t('settings.backup.config.targetGiteeSnippet')} · ${payload.target.giteeSnippetId}`
  }
  if (payload.target.kind === TargetKind.TargetGoogleDrive) {
    return `${t('settings.backup.config.targetGoogleDrive')} · ${payload.target.googleDriveClientId}`
  }
  if (payload.target.kind === TargetKind.TargetAliyunDrive) {
    return `${t('settings.backup.config.targetAliyunDrive')} · ${payload.target.aliyunDriveClientId}`
  }
  if (payload.target.kind === TargetKind.TargetDropbox) {
    return `${t('settings.backup.config.targetDropbox')} · ${payload.target.dropboxClientId}`
  }
  if (payload.target.kind === TargetKind.TargetPan123) {
    return `${t('settings.backup.config.targetPan123')} · ${payload.target.pan123ClientId}`
  }
  if (payload.target.kind === TargetKind.TargetYandexDisk) {
    return `${t('settings.backup.config.targetYandexDisk')} · ${payload.target.yandexDiskClientId}`
  }
  if (payload.target.kind === TargetKind.TargetGitRepo) {
    return `${t('settings.backup.config.targetGitRepo')} · ${payload.target.gitRepoUrl}`
  }
  return `${t('settings.backup.config.targetWebdav')} · ${payload.target.webdavUrl}`
})

const runButtonLabel = computed(() => {
  if (running.value) return t('settings.backup.status.running')
  return (status.value?.consecutiveFailures ?? 0) > 0
    ? t('settings.backup.status.retryNow')
    : t('settings.backup.status.run')
})

function normalizeLocalPath(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ''

  if (trimmed === '/' || /^[A-Za-z]:[\\/]$/.test(trimmed)) return trimmed
  return trimmed.replace(/[\\/]+$/, '')
}

function isAbsoluteLocalPath(path: string): boolean {
  return path.startsWith('/') || /^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\')
}

function normalizeWebdavUrl(raw: string): string {
  return raw.trim().replace(/\/+$/, '')
}

function isValidWebdavUrl(raw: string): boolean {
  if (!raw || raw.length > 2048 || /[\r\n]/.test(raw)) return false
  if (raw.includes('?') || raw.includes('#')) return false
  let parsed: URL
  try {
    parsed = new URL(raw)
  } catch {
    return false
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return false
  if (!parsed.hostname) return false
  if (parsed.username || parsed.password) return false
  if (parsed.search || parsed.hash) return false
  return true
}

function normalizeS3Endpoint(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ''
  return trimmed.replace(/\/+$/, '')
}

function normalizeS3Prefix(raw: string): string {
  return raw.trim().replace(/^\/+|\/+$/g, '')
}

function isValidS3Endpoint(raw: string): boolean {
  if (!raw || raw.length > 2048 || /[\r\n\0]/.test(raw)) return false
  if (raw.includes('?') || raw.includes('#')) return false
  let parsed: URL
  try {
    parsed = new URL(raw)
  } catch {
    return false
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return false
  if (!parsed.hostname) return false
  if (parsed.username || parsed.password) return false
  if (parsed.search || parsed.hash) return false
  return true
}

function isValidS3Region(region: string): boolean {
  return /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,62}[A-Za-z0-9])?$/.test(region)
}

function isValidS3Bucket(bucket: string): boolean {
  if (!/^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$/.test(bucket)) return false
  if (bucket.includes('..')) return false

  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(bucket)) return false
  return true
}

function isValidS3Prefix(prefix: string): boolean {
  if (!prefix) return true
  if (prefix.length > 512) return false
  if (prefix.startsWith('/') || prefix.endsWith('/')) return false
  const segments = prefix.split('/')
  return segments.every(
    (segment) =>
      segment.length > 0 &&
      segment.length <= 128 &&
      segment !== '.' &&
      segment !== '..' &&
      /^[A-Za-z0-9._-]+$/.test(segment),
  )
}

function isValidS3AccessKeyId(value: string): boolean {
  return value.length >= 1 && value.length <= 256 && !/[\r\n\0]/.test(value)
}

function isValidS3SecretAccessKey(value: string): boolean {
  return value.length >= 1 && value.length <= 1024 && !/[\r\n\0]/.test(value)
}

function clearFieldError(field: BackupField): void {
  fieldErrors[field] = ''
}

function clearStorageFieldErrors(): void {
  fieldErrors.localPath = ''
  fieldErrors.webdavUrl = ''
  fieldErrors.webdavUsername = ''
  fieldErrors.webdavPassword = ''
  fieldErrors.s3Endpoint = ''
  fieldErrors.s3Region = ''
  fieldErrors.s3Bucket = ''
  fieldErrors.s3Prefix = ''
  fieldErrors.s3AccessKeyId = ''
  fieldErrors.s3SecretAccessKey = ''
  fieldErrors.deviceName = ''
  fieldErrors.oneDriveClientId = ''
  fieldErrors.oneDriveNamespace = ''
  fieldErrors.gitHubGistId = ''
  fieldErrors.gitHubToken = ''
  fieldErrors.giteeSnippetId = ''
  fieldErrors.giteeToken = ''
  fieldErrors.googleDriveClientId = ''
  fieldErrors.googleDriveClientSecret = ''
  fieldErrors.googleDriveRefreshToken = ''
  fieldErrors.googleDriveAccessToken = ''
  fieldErrors.googleDriveRoot = ''
  fieldErrors.aliyunDriveClientId = ''
  fieldErrors.aliyunDriveClientSecret = ''
  fieldErrors.aliyunDriveRefreshToken = ''
  fieldErrors.aliyunDriveAccessToken = ''
  fieldErrors.aliyunDriveRoot = ''
  fieldErrors.aliyunDriveType = ''
  fieldErrors.dropboxClientId = ''
  fieldErrors.dropboxClientSecret = ''
  fieldErrors.dropboxRefreshToken = ''
  fieldErrors.dropboxAccessToken = ''
  fieldErrors.dropboxRoot = ''
  fieldErrors.pan123ClientId = ''
  fieldErrors.pan123ClientSecret = ''
  fieldErrors.pan123Root = ''
  fieldErrors.yandexDiskClientId = ''
  fieldErrors.yandexDiskClientSecret = ''
  fieldErrors.yandexDiskRefreshToken = ''
  fieldErrors.yandexDiskAccessToken = ''
  fieldErrors.yandexDiskRoot = ''
  fieldErrors.gitRepoUrl = ''
  fieldErrors.gitRepoBranch = ''
  fieldErrors.gitRepoUsername = ''
  fieldErrors.gitRepoToken = ''
  fieldErrors.gitRepoRoot = ''
}

function clearPolicyFieldErrors(): void {
  fieldErrors.intervalMinutes = ''
  fieldErrors.retentionKeep = ''
}

function clearFieldErrors(): void {
  clearStorageFieldErrors()
  clearPolicyFieldErrors()
}

function errorKeyOf(cause: unknown): string {
  const appError = decodeAppError(cause)
  if (appError?.messageKey) return appError.messageKey
  if (cause instanceof Error) return cause.message.trim()
  return typeof cause === 'string' ? cause.trim() : ''
}

function isCancelled(cause: unknown): boolean {
  const key = errorKeyOf(cause).toLowerCase()
  return key === 'error.cancelled' || key === 'context canceled' || key === 'context.canceled' || key === 'cancelled'
}

function backupErrorSummary(cause: unknown, fallbackKey: string): string {
  const appError = decodeAppError(cause)
  if (appError?.messageKey) {
    const mapped = ERROR_KEY_MAP[appError.messageKey]
    return mapped ? t(mapped) : t(fallbackKey)
  }
  const message = cause instanceof Error ? cause.message.trim() : typeof cause === 'string' ? cause.trim() : ''
  if (message) {
    const mapped = ERROR_KEY_MAP[message]
    if (mapped) return t(mapped)
    if (!/^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$/.test(message) && message.length <= 240) {
      return message
    }
  }
  return t(fallbackKey)
}

function backupErrorText(cause: unknown, fallbackKey: string): string {
  return appendSafeDetail(backupErrorSummary(cause, fallbackKey), cause)
}

function errorTextForKey(key: string | null | undefined): string {
  const normalized = (key ?? '').trim()
  const mapped = normalized ? ERROR_KEY_MAP[normalized] : undefined
  return t(mapped ?? 'settings.backup.error.failed')
}

function formatTimestamp(value: string | null | undefined): string {
  if (!value) return t('settings.backup.status.never')
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  try {
    return new Intl.DateTimeFormat(locale.value, {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    }).format(date)
  } catch {
    return date.toLocaleString()
  }
}

function formatBytes(bytes: number | null | undefined): string {
  let size = typeof bytes === 'number' && Number.isFinite(bytes) && bytes > 0 ? bytes : 0
  if (size < 1024) return `${size} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let unit = 'KB'
  for (const next of units) {
    unit = next
    size /= 1024
    if (size < 1024) break
  }
  return `${size.toFixed(size >= 10 ? 0 : 1)} ${unit}`
}

function snapshotKindLabel(kind: SnapshotKind | string): string {
  if (kind === SnapshotKind.SnapshotManual) return t('settings.backup.snapshots.kind.manual')
  if (kind === SnapshotKind.SnapshotScheduled) return t('settings.backup.snapshots.kind.scheduled')
  if (kind === SnapshotKind.SnapshotPreRestore) return t('settings.backup.snapshots.kind.preRestore')
  return t('settings.backup.snapshots.kind.unknown')
}

function snapshotCountsText(snapshot: SnapshotInfo): string {
  const counts = snapshot.counts
  return t('settings.backup.snapshots.counts', {
    hosts: counts?.hosts ?? 0,
    groups: counts?.groups ?? 0,
    credentials: counts?.credentials ?? 0,
    snippets: counts?.snippets ?? 0,
    snippetGroups: counts?.snippetGroups ?? 0,
    proxies: counts?.proxies ?? 0,
    promptRules: counts?.promptRules ?? 0,
  })
}

function snapshotDeviceText(snapshot: SnapshotInfo): string {
  const device = typeof snapshot.deviceName === 'string' ? snapshot.deviceName.trim() : ''
  return t('settings.backup.snapshots.sourceDevice', {
    device: device || t('settings.backup.snapshots.unknownDevice'),
  })
}

function setSnapshots(list: SnapshotList | null | undefined): void {
  snapshots.value = {
    remote: Array.isArray(list?.remote) ? list.remote : [],
    rollback: Array.isArray(list?.rollback) ? list.rollback : [],
  }
}

type BackupStatusSync = boolean | 'storage' | 'backup'

function resolvedTargetKind(next: Status): TargetKind {
  return next.configured === true && BACKUP_TARGET_KINDS.includes(next.targetKind)
    ? next.targetKind
    : TargetKind.TargetLocal
}

function fillStorageForm(next: Status): void {
  resetOneDriveAuthForSync()
  const configured = next.configured === true
  const kind = resolvedTargetKind(next)
  targetKind.value = kind
  localPath.value = configured && kind === TargetKind.TargetLocal ? next.localPath : ''
  webdavUrl.value = configured && kind === TargetKind.TargetWebDAV ? next.webdavUrl : ''
  webdavUsername.value = configured && kind === TargetKind.TargetWebDAV ? next.webdavUsername : ''
  webdavPassword.value = ''
  s3Endpoint.value = configured && kind === TargetKind.TargetS3 ? next.s3Endpoint : ''
  s3Region.value = configured && kind === TargetKind.TargetS3 ? next.s3Region : ''
  s3Bucket.value = configured && kind === TargetKind.TargetS3 ? next.s3Bucket : ''
  s3Prefix.value = configured && kind === TargetKind.TargetS3 ? next.s3Prefix : ''
  s3AccessKeyId.value = configured && kind === TargetKind.TargetS3 ? next.s3AccessKeyId : ''
  s3SecretAccessKey.value = ''
  s3VirtualHost.value = configured && kind === TargetKind.TargetS3 ? next.s3VirtualHost === true : false
  deviceName.value = configured ? (next.deviceName ?? '') : ''
  oneDriveClientId.value = configured && kind === TargetKind.TargetOneDrive ? (next.oneDriveClientId ?? '') : ''
  oneDriveNamespace.value =
    configured && kind === TargetKind.TargetOneDrive
      ? next.oneDriveNamespace || DEFAULT_ONEDRIVE_NAMESPACE
      : DEFAULT_ONEDRIVE_NAMESPACE
  gitHubGistId.value = configured && kind === TargetKind.TargetGitHubGist ? (next.gitHubGistId ?? '') : ''
  giteeSnippetId.value = configured && kind === TargetKind.TargetGiteeSnippet ? (next.giteeSnippetId ?? '') : ''
  googleDriveClientId.value =
    configured && kind === TargetKind.TargetGoogleDrive ? (next.googleDriveClientId ?? '') : ''
  googleDriveRoot.value =
    configured && kind === TargetKind.TargetGoogleDrive ? normalizeCloudRoot(next.googleDriveRoot ?? '') : ''
  aliyunDriveClientId.value =
    configured && kind === TargetKind.TargetAliyunDrive ? (next.aliyunDriveClientId ?? '') : ''
  aliyunDriveRoot.value =
    configured && kind === TargetKind.TargetAliyunDrive ? normalizeCloudRoot(next.aliyunDriveRoot ?? '') : ''
  aliyunDriveType.value =
    configured && kind === TargetKind.TargetAliyunDrive
      ? isValidAliyunDriveType(next.aliyunDriveDriveType ?? '')
        ? normalizeAliyunDriveType(next.aliyunDriveDriveType ?? '')
        : DEFAULT_ALIYUN_DRIVE_TYPE
      : DEFAULT_ALIYUN_DRIVE_TYPE
  dropboxClientId.value = configured && kind === TargetKind.TargetDropbox ? (next.dropboxClientId ?? '') : ''
  dropboxRoot.value = configured && kind === TargetKind.TargetDropbox ? normalizeCloudRoot(next.dropboxRoot ?? '') : ''
  pan123ClientId.value = configured && kind === TargetKind.TargetPan123 ? (next.pan123ClientId ?? '') : ''
  pan123Root.value = configured && kind === TargetKind.TargetPan123 ? normalizeCloudRoot(next.pan123Root ?? '') : ''
  yandexDiskClientId.value = configured && kind === TargetKind.TargetYandexDisk ? (next.yandexDiskClientId ?? '') : ''
  yandexDiskRoot.value =
    configured && kind === TargetKind.TargetYandexDisk ? normalizeCloudRoot(next.yandexDiskRoot ?? '') : ''
  yandexDiskAppFolder.value = configured && kind === TargetKind.TargetYandexDisk && next.yandexDiskAppFolder === true
  gitRepoUrl.value = configured && kind === TargetKind.TargetGitRepo ? (next.gitRepoUrl ?? '') : ''
  gitRepoBranch.value =
    configured && kind === TargetKind.TargetGitRepo ? normalizeGitRepoBranch(next.gitRepoBranch ?? '') : ''
  gitRepoUsername.value =
    configured && kind === TargetKind.TargetGitRepo ? normalizeGitRepoUsername(next.gitRepoUsername ?? '') : ''
  gitRepoRoot.value = configured && kind === TargetKind.TargetGitRepo ? normalizeCloudRoot(next.gitRepoRoot ?? '') : ''

  gitHubToken.value = ''
  giteeToken.value = ''
  googleDriveClientSecret.value = ''
  googleDriveRefreshToken.value = ''
  googleDriveAccessToken.value = ''
  aliyunDriveClientSecret.value = ''
  aliyunDriveRefreshToken.value = ''
  aliyunDriveAccessToken.value = ''
  dropboxClientSecret.value = ''
  dropboxRefreshToken.value = ''
  dropboxAccessToken.value = ''
  pan123ClientSecret.value = ''
  yandexDiskClientSecret.value = ''
  yandexDiskRefreshToken.value = ''
  yandexDiskAccessToken.value = ''
  yandexDiskAppFolder.value = false
  gitRepoToken.value = ''
  clearStorageFieldErrors()
}

function fillPolicyForm(next: Status): void {
  const configured = next.configured === true
  const kind = resolvedTargetKind(next)
  includeCredentials.value = next.includeCredentials === true
  autoBackup.value = next.autoBackup === true

  notifyOnFailure.value = configured ? next.notifyOnFailure !== false : DEFAULT_NOTIFY_ON_FAILURE
  const policy = policyFromStatus(next)
  intervalMinutes.value = policy.intervalMinutes
  retentionKeep.value = policy.retention.keep
  backupMode.value = policy.mode
  clearPolicyFieldErrors()

  if (kind === TargetKind.TargetGiteeSnippet) backupMode.value = BackupMode.BackupModeLatest
}

function applyStatus(next: Status, syncForm: BackupStatusSync): void {
  status.value = next
  backupEnabled.value = next.configured === true && next.backupDisabled !== true
  if (!next.keyRotationPending && !next.keyRotationCleanupPending) {
    rotationResumeError.value = ''
    if (rotationResult.value?.cleanupPending) {
      rotationResult.value = { ...rotationResult.value, cleanupPending: false }
    }
  }
  if (!syncForm) return
  if (syncForm === true || syncForm === 'storage') fillStorageForm(next)
  if (syncForm === true || syncForm === 'backup') fillPolicyForm(next)
}

function parseOneDriveExpiryMs(value: string): number {
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : Date.now() + 15 * 60 * 1000
}

function clearOneDrivePollTimer(): void {
  if (oneDrivePollTimer !== null) {
    clearTimeout(oneDrivePollTimer)
    oneDrivePollTimer = null
  }
}

function clearOneDriveClockTimer(): void {
  if (oneDriveClockTimer !== null) {
    clearInterval(oneDriveClockTimer)
    oneDriveClockTimer = null
  }
}

function clearOneDriveAuthExpiryTimer(): void {
  if (oneDriveAuthExpiryTimer !== null) {
    clearTimeout(oneDriveAuthExpiryTimer)
    oneDriveAuthExpiryTimer = null
  }
}

function stopOneDriveDialogTimers(): void {
  clearOneDrivePollTimer()
  clearOneDriveClockTimer()
}

function clearOneDriveAuthGrant(): void {
  clearOneDriveAuthExpiryTimer()
  oneDriveAuthId.value = ''
  oneDriveAuthorizedClientId.value = ''
  oneDriveAuthExpiryMs.value = 0
  oneDriveExpired.value = false
}

function clearOneDriveDialogState(): void {
  stopOneDriveDialogTimers()
  oneDrivePendingAuthId = ''
  oneDrivePendingClientId = ''
  oneDriveAuthStarting.value = false
  oneDriveAuthStatus.value = 'idle'
  oneDriveUserCode.value = ''
  oneDriveVerificationUri.value = ''
  oneDriveAuthMessage.value = ''
  oneDriveAuthExpiresAt.value = ''
  oneDriveAuthIntervalSeconds.value = DEFAULT_ONEDRIVE_POLL_SECONDS
  oneDriveAuthError.value = ''
  oneDriveCopyState.value = 'idle'
  oneDriveNow.value = Date.now()
}

function resetOneDriveAuthForSync(): void {
  const pending = oneDrivePendingAuthId
  oneDriveAuthGeneration += 1
  clearOneDriveDialogState()
  oneDriveDialogOpen.value = false
  clearOneDriveAuthGrant()
  if (pending) {
    void CancelOneDriveAuth(pending).catch(() => {})
  }
}

function closeOneDriveDialog(): void {
  const pending = oneDrivePendingAuthId
  oneDriveAuthGeneration += 1
  clearOneDriveDialogState()
  oneDriveDialogOpen.value = false
  if (pending) {
    void CancelOneDriveAuth(pending).catch(() => {})
  }
}

function startOneDriveClock(generation: number): void {
  clearOneDriveClockTimer()
  oneDriveNow.value = Date.now()
  oneDriveClockTimer = setInterval(() => {
    if (!alive || generation !== oneDriveAuthGeneration) return
    oneDriveNow.value = Date.now()
  }, 1000)
}

function scheduleOneDriveAuthExpiry(generation: number): void {
  clearOneDriveAuthExpiryTimer()
  const delay = Math.max(0, oneDriveAuthExpiryMs.value - Date.now())
  oneDriveAuthExpiryTimer = setTimeout(() => {
    oneDriveAuthExpiryTimer = null
    if (!alive || generation !== oneDriveAuthGeneration || !oneDriveAuthId.value) return
    oneDriveExpired.value = true
    oneDriveAuthError.value = t('settings.backup.validation.oneDriveAuthExpired')
  }, delay)
}

function scheduleOneDrivePoll(generation: number, intervalSeconds: number): void {
  clearOneDrivePollTimer()
  oneDrivePollTimer = setTimeout(
    () => {
      oneDrivePollTimer = null
      void pollOneDriveAuth(generation)
    },
    normalizePollIntervalSeconds(intervalSeconds) * 1000,
  )
}

async function pollOneDriveAuth(generation: number): Promise<void> {
  if (!alive || generation !== oneDriveAuthGeneration || !oneDriveDialogOpen.value) return
  const authId = oneDrivePendingAuthId
  if (!authId) return
  try {
    const result = await PollOneDriveAuth(authId)
    if (!alive || generation !== oneDriveAuthGeneration || !oneDriveDialogOpen.value) return
    const nextInterval = normalizePollIntervalSeconds(result.intervalSeconds, oneDriveAuthIntervalSeconds.value)
    oneDriveAuthIntervalSeconds.value = nextInterval
    if (result.status === 'completed') {
      const completedClientId = oneDrivePendingClientId
      const completedAuthId = result.authId || authId
      const completedExpiryMs = parseOneDriveExpiryMs(oneDriveAuthExpiresAt.value)
      stopOneDriveDialogTimers()
      oneDrivePendingAuthId = ''
      oneDrivePendingClientId = ''
      oneDriveAuthId.value = completedAuthId
      oneDriveAuthorizedClientId.value = completedClientId
      oneDriveAuthExpiryMs.value = completedExpiryMs
      oneDriveAuthStatus.value = 'completed'
      oneDriveDialogOpen.value = false
      clearOneDriveDialogState()
      toast.success(t('settings.backup.oneDriveAuth.completedToast'))
      scheduleOneDriveAuthExpiry(generation)
      return
    }
    if (result.status === 'declined' || result.status === 'expired') {
      stopOneDriveDialogTimers()
      oneDrivePendingAuthId = ''
      oneDrivePendingClientId = ''
      oneDriveAuthStatus.value = result.status
      oneDriveAuthError.value = t(
        result.status === 'declined' ? 'settings.backup.oneDriveAuth.declined' : 'settings.backup.oneDriveAuth.expired',
      )
      return
    }
    if (result.status === 'pending' || result.status === 'slow_down') {
      oneDriveAuthStatus.value = result.status
      scheduleOneDrivePoll(generation, nextInterval)
      return
    }
    clearOneDrivePollTimer()
    oneDriveAuthStatus.value = 'error'
    oneDriveAuthError.value = t('settings.backup.oneDriveAuth.pollFailed')
  } catch (cause) {
    if (!alive || generation !== oneDriveAuthGeneration || !oneDriveDialogOpen.value) return
    clearOneDrivePollTimer()
    oneDriveAuthStatus.value = 'error'
    oneDriveAuthError.value = backupErrorText(cause, 'settings.backup.oneDriveAuth.pollFailed')
    toast.error(backupErrorSummary(cause, 'settings.backup.oneDriveAuth.pollFailed'))
  }
}

async function startOneDriveAuth(): Promise<void> {
  if (busy.value) return
  oneDriveAuthError.value = ''
  clearFieldError('oneDriveClientId')
  const clientId = oneDriveClientId.value.trim()
  if (!clientId) {
    fieldErrors.oneDriveClientId = t('settings.backup.validation.oneDriveClientIdRequired')
    return
  }
  if (!isValidOneDriveClientId(clientId)) {
    fieldErrors.oneDriveClientId = t('settings.backup.validation.oneDriveClientIdInvalid')
    return
  }
  clearOneDriveAuthGrant()
  clearOneDriveDialogState()
  oneDriveDialogOpen.value = true
  oneDriveAuthStarting.value = true
  oneDriveAuthStatus.value = 'starting'
  oneDriveNow.value = Date.now()
  const generation = ++oneDriveAuthGeneration
  try {
    const challenge = await StartOneDriveAuth(clientId)
    if (!alive || generation !== oneDriveAuthGeneration || !oneDriveDialogOpen.value) {
      void CancelOneDriveAuth(challenge.authId).catch(() => {})
      return
    }
    oneDriveAuthStarting.value = false
    oneDriveUserCode.value = challenge.userCode
    oneDriveVerificationUri.value = challenge.verificationUri
    oneDriveAuthMessage.value = challenge.message ?? ''
    oneDriveAuthExpiresAt.value = challenge.expiresAt
    oneDriveAuthExpiryMs.value = parseOneDriveExpiryMs(challenge.expiresAt)
    oneDriveAuthIntervalSeconds.value = normalizePollIntervalSeconds(challenge.intervalSeconds)
    oneDrivePendingAuthId = challenge.authId
    oneDrivePendingClientId = clientId
    oneDriveAuthStatus.value = 'pending'
    oneDriveNow.value = Date.now()
    startOneDriveClock(generation)
    scheduleOneDrivePoll(generation, oneDriveAuthIntervalSeconds.value)
  } catch (cause) {
    if (!alive || generation !== oneDriveAuthGeneration) return
    oneDriveAuthStarting.value = false
    oneDriveAuthStatus.value = 'error'
    oneDriveAuthError.value = backupErrorText(cause, 'settings.backup.oneDriveAuth.startFailed')
    toast.error(backupErrorSummary(cause, 'settings.backup.oneDriveAuth.startFailed'))
  }
}

async function copyOneDriveValue(value: string, kind: 'code' | 'link'): Promise<void> {
  if (!value) return
  let copied = false
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(value)
      copied = true
    }
  } catch {
    copied = false
  }
  if (copied) {
    oneDriveCopyState.value = kind === 'code' ? 'code-copied' : 'link-copied'
    toast.success(t('settings.backup.oneDriveAuth.copied'))
  } else {
    oneDriveCopyState.value = kind === 'code' ? 'code-failed' : 'link-failed'
  }
}

function copyOneDriveCode(): Promise<void> {
  return copyOneDriveValue(oneDriveUserCode.value, 'code')
}

function copyOneDriveLink(): Promise<void> {
  return copyOneDriveValue(oneDriveVerificationUri.value, 'link')
}

function oneDriveCopyButtonLabel(kind: 'code' | 'link'): string {
  const state = oneDriveCopyState.value
  const copied =
    (kind === 'code' && (state === 'code-copied' || state === 'code-failed')) ||
    (kind === 'link' && (state === 'link-copied' || state === 'link-failed'))
  return copied
    ? t('settings.backup.oneDriveAuth.copied')
    : t(kind === 'code' ? 'settings.backup.oneDriveAuth.copyCode' : 'settings.backup.oneDriveAuth.copyLink')
}

function emptyTarget(kind: TargetKind): ConfigureInput['target'] {
  return {
    kind,
    localPath: '',
    webdavUrl: '',
    webdavUsername: '',
    webdavPassword: '',
    s3Endpoint: '',
    s3Region: '',
    s3Bucket: '',
    s3Prefix: '',
    s3AccessKeyId: '',
    s3SecretAccessKey: '',
    s3VirtualHost: false,
    oneDriveClientId: '',

    oneDriveNamespace: kind === TargetKind.TargetOneDrive ? DEFAULT_ONEDRIVE_NAMESPACE : '',
    oneDriveRefreshToken: '',
    gitHubGistId: '',
    gitHubToken: '',
    giteeSnippetId: '',
    giteeToken: '',
    googleDriveClientId: '',
    googleDriveClientSecret: '',
    googleDriveRefreshToken: '',
    googleDriveAccessToken: '',
    googleDriveRoot: '',
    aliyunDriveClientId: '',
    aliyunDriveClientSecret: '',
    aliyunDriveRefreshToken: '',
    aliyunDriveAccessToken: '',
    aliyunDriveRoot: '',

    aliyunDriveDriveType: kind === TargetKind.TargetAliyunDrive ? DEFAULT_ALIYUN_DRIVE_TYPE : '',
    dropboxClientId: '',
    dropboxClientSecret: '',
    dropboxRefreshToken: '',
    dropboxAccessToken: '',
    dropboxRoot: '',
    pan123ClientId: '',
    pan123ClientSecret: '',
    pan123Root: '',
    yandexDiskClientId: '',
    yandexDiskClientSecret: '',
    yandexDiskRefreshToken: '',
    yandexDiskAccessToken: '',
    yandexDiskRoot: '',
    yandexDiskAppFolder: false,
  }
}

interface StorageFieldsResult {
  target: ConfigureInput['target']
  deviceName: string
}

interface PolicyFieldsResult {
  includeCredentials: boolean
  autoBackup: boolean
  mode: BackupMode
  intervalMinutes: number
  retention: { keep: number }
  notifyOnFailure: boolean
}

function targetFromStatus(next: Status): StorageFieldsResult {
  const configured = next.configured === true
  const kind = resolvedTargetKind(next)
  let target: ConfigureInput['target']
  if (kind === TargetKind.TargetWebDAV) {
    target = {
      ...emptyTarget(kind),
      webdavUrl: next.webdavUrl,
      webdavUsername: next.webdavUsername,
    }
  } else if (kind === TargetKind.TargetS3) {
    target = {
      ...emptyTarget(kind),
      s3Endpoint: next.s3Endpoint,
      s3Region: next.s3Region,
      s3Bucket: next.s3Bucket,
      s3Prefix: next.s3Prefix,
      s3AccessKeyId: next.s3AccessKeyId,
      s3VirtualHost: next.s3VirtualHost === true,
    }
  } else if (kind === TargetKind.TargetOneDrive) {
    target = {
      ...emptyTarget(kind),
      oneDriveClientId: next.oneDriveClientId ?? '',
      oneDriveNamespace: next.oneDriveNamespace || DEFAULT_ONEDRIVE_NAMESPACE,
    }
  } else if (kind === TargetKind.TargetGitHubGist) {
    target = { ...emptyTarget(kind), gitHubGistId: next.gitHubGistId ?? '' }
  } else if (kind === TargetKind.TargetGiteeSnippet) {
    target = { ...emptyTarget(kind), giteeSnippetId: next.giteeSnippetId ?? '' }
  } else if (kind === TargetKind.TargetGoogleDrive) {
    target = {
      ...emptyTarget(kind),
      googleDriveClientId: next.googleDriveClientId ?? '',
      googleDriveRoot: normalizeCloudRoot(next.googleDriveRoot ?? ''),
    }
  } else if (kind === TargetKind.TargetAliyunDrive) {
    target = {
      ...emptyTarget(kind),
      aliyunDriveClientId: next.aliyunDriveClientId ?? '',
      aliyunDriveRoot: normalizeCloudRoot(next.aliyunDriveRoot ?? ''),
      aliyunDriveDriveType: isValidAliyunDriveType(next.aliyunDriveDriveType ?? '')
        ? normalizeAliyunDriveType(next.aliyunDriveDriveType ?? '')
        : DEFAULT_ALIYUN_DRIVE_TYPE,
    }
  } else if (kind === TargetKind.TargetDropbox) {
    target = {
      ...emptyTarget(kind),
      dropboxClientId: next.dropboxClientId ?? '',
      dropboxRoot: normalizeCloudRoot(next.dropboxRoot ?? ''),
    }
  } else if (kind === TargetKind.TargetPan123) {
    target = {
      ...emptyTarget(kind),
      pan123ClientId: next.pan123ClientId ?? '',
      pan123Root: normalizeCloudRoot(next.pan123Root ?? ''),
    }
  } else if (kind === TargetKind.TargetYandexDisk) {
    target = {
      ...emptyTarget(kind),
      yandexDiskClientId: next.yandexDiskClientId ?? '',
      yandexDiskRoot: normalizeCloudRoot(next.yandexDiskRoot ?? ''),
      yandexDiskAppFolder: next.yandexDiskAppFolder === true,
    }
  } else if (kind === TargetKind.TargetGitRepo) {
    target = {
      ...emptyTarget(kind),
      gitRepoUrl: next.gitRepoUrl ?? '',
      gitRepoBranch: normalizeGitRepoBranch(next.gitRepoBranch ?? ''),
      gitRepoUsername: normalizeGitRepoUsername(next.gitRepoUsername ?? ''),
      gitRepoRoot: normalizeCloudRoot(next.gitRepoRoot ?? ''),
    }
  } else {
    target = { ...emptyTarget(TargetKind.TargetLocal), localPath: next.localPath }
  }
  return { target, deviceName: configured ? (next.deviceName ?? '') : '' }
}

function policyFromStatus(next: Status): PolicyFieldsResult {
  const configured = next.configured === true
  const kind = resolvedTargetKind(next)
  const minutes = next.intervalMinutes
  const minutesValid =
    typeof minutes === 'number' &&
    Number.isInteger(minutes) &&
    minutes >= MIN_INTERVAL_MINUTES &&
    minutes <= MAX_INTERVAL_MINUTES
  const rawKeep = next.retention?.keep
  const keepValid =
    typeof rawKeep === 'number' &&
    Number.isInteger(rawKeep) &&
    rawKeep >= MIN_RETENTION_KEEP &&
    rawKeep <= MAX_RETENTION_KEEP
  return {
    includeCredentials: next.includeCredentials === true,
    autoBackup: next.autoBackup === true,
    mode:
      kind === TargetKind.TargetGiteeSnippet || next.mode === BackupMode.BackupModeLatest
        ? BackupMode.BackupModeLatest
        : BackupMode.BackupModeVersioned,
    intervalMinutes: minutesValid ? (minutes as number) : DEFAULT_INTERVAL_MINUTES,
    retention: {
      keep: Math.min(keepValid ? (rawKeep as number) : DEFAULT_RETENTION_KEEP, maxRetentionKeepForTarget(kind)),
    },
    notifyOnFailure: configured ? next.notifyOnFailure !== false : DEFAULT_NOTIFY_ON_FAILURE,
  }
}

function validateForm(scope: 'all' | 'storage' | 'backup' = 'all'): ConfigureInput | null {
  const checkStorage = scope !== 'backup'
  const checkPolicy = scope !== 'storage'
  if (checkStorage) {
    clearStorageFieldErrors()
    oneDriveAuthError.value = ''
    storageError.value = ''
    storageSuccess.value = ''
  }
  if (checkPolicy) {
    clearPolicyFieldErrors()
    backupError.value = ''
    backupSuccess.value = ''
  }
  let valid = true

  if (checkStorage) {
    const deviceNameCheck = validateDeviceNameInput(deviceName.value)
    if (!deviceNameCheck.valid) {
      fieldErrors.deviceName = t(deviceNameCheck.key)
      valid = false
    }
  }

  const persistedPolicy = checkPolicy ? null : policyFromStatus(status.value!)
  const minutes = intervalMinutes.value
  const minutesValid =
    typeof minutes === 'number' &&
    Number.isInteger(minutes) &&
    minutes >= MIN_INTERVAL_MINUTES &&
    minutes <= MAX_INTERVAL_MINUTES

  let minutesToSave: number = minutesValid ? (minutes as number) : DEFAULT_INTERVAL_MINUTES
  if (checkPolicy && backupEnabled.value && autoBackup.value && !minutesValid) {
    fieldErrors.intervalMinutes = t('settings.backup.validation.interval')
    valid = false
  }

  let keep: number = DEFAULT_RETENTION_KEEP
  const rawKeep = retentionKeep.value
  const keepValid =
    typeof rawKeep === 'number' &&
    Number.isInteger(rawKeep) &&
    rawKeep >= MIN_RETENTION_KEEP &&
    rawKeep <= MAX_RETENTION_KEEP
  let effectiveMode: BackupMode =
    targetKind.value === TargetKind.TargetGiteeSnippet ? BackupMode.BackupModeLatest : backupMode.value
  const maxKeepForTarget = maxRetentionKeepForTarget(targetKind.value)
  if (checkPolicy && backupEnabled.value && effectiveMode === BackupMode.BackupModeVersioned) {
    if (!keepValid) {
      fieldErrors.retentionKeep = t('settings.backup.validation.retention')
      valid = false
    } else if ((rawKeep as number) > maxKeepForTarget) {
      fieldErrors.retentionKeep = t('settings.backup.validation.retentionMax', { max: maxKeepForTarget })
      valid = false
    } else {
      keep = rawKeep as number
    }
  } else if (checkPolicy && keepValid) {
    keep = Math.min(rawKeep as number, maxKeepForTarget)
  }
  if (persistedPolicy) {
    minutesToSave = persistedPolicy.intervalMinutes
    keep = persistedPolicy.retention.keep
    effectiveMode = persistedPolicy.mode
  }

  let target: ConfigureInput['target']
  if (!checkStorage) {
    target = targetFromStatus(status.value!).target
  } else if (targetKind.value === TargetKind.TargetWebDAV) {
    const url = normalizeWebdavUrl(webdavUrl.value)
    const username = webdavUsername.value.trim()
    if (!url) {
      fieldErrors.webdavUrl = t('settings.backup.validation.urlRequired')
      valid = false
    } else if (!isValidWebdavUrl(url)) {
      fieldErrors.webdavUrl = t('settings.backup.validation.urlInvalid')
      valid = false
    }
    if (!username) {
      fieldErrors.webdavUsername = t('settings.backup.validation.usernameRequired')
      valid = false
    }
    if (!webdavPassword.value && !canReusePassword.value) {
      const changingExisting = status.value?.configured === true && status.value.targetKind === TargetKind.TargetWebDAV
      fieldErrors.webdavPassword = t(
        changingExisting
          ? 'settings.backup.validation.passwordRequiredAfterChange'
          : 'settings.backup.validation.passwordRequired',
      )
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetWebDAV),
      webdavUrl: url,
      webdavUsername: username,
      webdavPassword: webdavPassword.value,
    }
  } else if (targetKind.value === TargetKind.TargetS3) {
    const endpoint = normalizeS3Endpoint(s3Endpoint.value)
    const region = s3Region.value.trim()
    const bucket = s3Bucket.value.trim()
    const prefix = normalizeS3Prefix(s3Prefix.value)
    const accessKeyId = s3AccessKeyId.value.trim()
    const secret = s3SecretAccessKey.value
    if (!endpoint) {
      fieldErrors.s3Endpoint = t('settings.backup.validation.s3EndpointRequired')
      valid = false
    } else if (!isValidS3Endpoint(endpoint)) {
      fieldErrors.s3Endpoint = t('settings.backup.validation.s3EndpointInvalid')
      valid = false
    } else if (s3VirtualHost.value && !isValidS3VirtualHostEndpoint(endpoint)) {
      fieldErrors.s3Endpoint = t('settings.backup.validation.s3VirtualHostEndpointInvalid')
      valid = false
    }
    if (!region) {
      fieldErrors.s3Region = t('settings.backup.validation.s3RegionRequired')
      valid = false
    } else if (!isValidS3Region(region)) {
      fieldErrors.s3Region = t('settings.backup.validation.s3RegionInvalid')
      valid = false
    }
    if (!bucket) {
      fieldErrors.s3Bucket = t('settings.backup.validation.s3BucketRequired')
      valid = false
    } else if (!isValidS3Bucket(bucket)) {
      fieldErrors.s3Bucket = t('settings.backup.validation.s3BucketInvalid')
      valid = false
    }
    if (!isValidS3Prefix(prefix)) {
      fieldErrors.s3Prefix = t('settings.backup.validation.s3PrefixInvalid')
      valid = false
    }
    if (!accessKeyId) {
      fieldErrors.s3AccessKeyId = t('settings.backup.validation.s3AccessKeyRequired')
      valid = false
    } else if (!isValidS3AccessKeyId(accessKeyId)) {
      fieldErrors.s3AccessKeyId = t('settings.backup.validation.s3AccessKeyInvalid')
      valid = false
    }
    if (!secret && !canReuseS3Secret.value) {
      const changingExisting = status.value?.configured === true && status.value.targetKind === TargetKind.TargetS3
      fieldErrors.s3SecretAccessKey = t(
        changingExisting
          ? 'settings.backup.validation.s3SecretRequiredAfterChange'
          : 'settings.backup.validation.s3SecretRequired',
      )
      valid = false
    } else if (secret && !isValidS3SecretAccessKey(secret)) {
      fieldErrors.s3SecretAccessKey = t('settings.backup.validation.s3SecretInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetS3),
      s3Endpoint: endpoint,
      s3Region: region,
      s3Bucket: bucket,
      s3Prefix: prefix,
      s3AccessKeyId: accessKeyId,
      s3SecretAccessKey: secret,
      s3VirtualHost: s3VirtualHost.value,
    }
  } else if (targetKind.value === TargetKind.TargetOneDrive) {
    const clientId = oneDriveClientId.value.trim()
    const namespace = normalizeOneDriveNamespace(oneDriveNamespace.value)
    const reusable = canReuseOneDriveTokenForStatus(
      status.value ?? {
        configured: false,
        targetKind: TargetKind.TargetLocal,
        oneDriveTokenConfigured: false,
      },
      clientId,
    )
    const fresh =
      !oneDriveExpired.value &&
      oneDriveAuthId.value !== '' &&
      oneDriveAuthorizedClientId.value === clientId &&
      oneDriveAuthExpiryMs.value > Date.now()
    if (!clientId) {
      fieldErrors.oneDriveClientId = t('settings.backup.validation.oneDriveClientIdRequired')
      valid = false
    } else if (!isValidOneDriveClientId(clientId)) {
      fieldErrors.oneDriveClientId = t('settings.backup.validation.oneDriveClientIdInvalid')
      valid = false
    } else if (!reusable && !fresh) {
      const stale =
        oneDriveAuthorizedClientId.value === clientId && (oneDriveAuthId.value !== '' || oneDriveExpired.value)
      oneDriveAuthError.value = t(
        stale ? 'settings.backup.validation.oneDriveAuthExpired' : 'settings.backup.validation.oneDriveAuthRequired',
      )
      valid = false
    }
    if (!isValidOneDriveNamespace(oneDriveNamespace.value)) {
      fieldErrors.oneDriveNamespace = t('settings.backup.validation.oneDriveNamespaceInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetOneDrive),
      oneDriveClientId: clientId,
      oneDriveNamespace: namespace,
      ...(fresh ? { oneDriveAuthId: oneDriveAuthId.value } : {}),
    }
  } else if (targetKind.value === TargetKind.TargetGitHubGist) {
    const gistId = gitHubGistId.value.trim()
    const token = gitHubToken.value.trim()
    if (!gistId) {
      fieldErrors.gitHubGistId = t('settings.backup.validation.gitHubGistIdRequired')
      valid = false
    } else if (!isValidCloudIdentifier(gistId)) {
      fieldErrors.gitHubGistId = t('settings.backup.validation.gitHubGistIdInvalid')
      valid = false
    }
    const reusable = Boolean(status.value && canReuseGitHubTokenForStatus(status.value))
    if (!token && !reusable) {
      fieldErrors.gitHubToken = t('settings.backup.validation.gitHubTokenRequired')
      valid = false
    } else if (token && !isValidCloudSecret(token)) {
      fieldErrors.gitHubToken = t('settings.backup.validation.gitHubTokenInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetGitHubGist),
      gitHubGistId: gistId,
      gitHubToken: token,
    }
  } else if (targetKind.value === TargetKind.TargetGiteeSnippet) {
    const snippetId = giteeSnippetId.value.trim()
    const token = giteeToken.value.trim()
    if (!snippetId) {
      fieldErrors.giteeSnippetId = t('settings.backup.validation.giteeSnippetIdRequired')
      valid = false
    } else if (!isValidCloudIdentifier(snippetId)) {
      fieldErrors.giteeSnippetId = t('settings.backup.validation.giteeSnippetIdInvalid')
      valid = false
    }
    const reusable = Boolean(status.value && canReuseGiteeTokenForStatus(status.value))
    if (!token && !reusable) {
      fieldErrors.giteeToken = t('settings.backup.validation.giteeTokenRequired')
      valid = false
    } else if (token && !isValidCloudSecret(token)) {
      fieldErrors.giteeToken = t('settings.backup.validation.giteeTokenInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetGiteeSnippet),
      giteeSnippetId: snippetId,
      giteeToken: token,
    }
  } else if (targetKind.value === TargetKind.TargetGoogleDrive) {
    const clientId = googleDriveClientId.value.trim()
    const secret = googleDriveClientSecret.value.trim()
    const refreshToken = googleDriveRefreshToken.value.trim()
    const accessToken = googleDriveAccessToken.value.trim()
    const root = normalizeCloudRoot(googleDriveRoot.value)
    const reusable = Boolean(status.value && canReuseGoogleDriveCredential.value)
    const changingExisting =
      status.value?.configured === true &&
      status.value.targetKind === TargetKind.TargetGoogleDrive &&
      clientId !== (status.value.googleDriveClientId ?? '').trim()
    if (!clientId) {
      fieldErrors.googleDriveClientId = t('settings.backup.validation.cloudClientIdRequired')
      valid = false
    } else if (!isValidCloudClientId(clientId)) {
      fieldErrors.googleDriveClientId = t('settings.backup.validation.cloudClientIdInvalid')
      valid = false
    }
    if (!secret && !reusable) {
      fieldErrors.googleDriveClientSecret = t(
        changingExisting
          ? 'settings.backup.validation.cloudClientSecretRequiredAfterChange'
          : 'settings.backup.validation.cloudClientSecretRequired',
      )
      valid = false
    } else if (secret && !isValidCloudSecret(secret, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.googleDriveClientSecret = t('settings.backup.validation.cloudClientSecretInvalid')
      valid = false
    }
    if (!refreshToken && !reusable) {
      fieldErrors.googleDriveRefreshToken = t(
        changingExisting
          ? 'settings.backup.validation.cloudRefreshTokenRequiredAfterChange'
          : 'settings.backup.validation.cloudRefreshTokenRequired',
      )
      valid = false
    } else if (refreshToken && !isValidCloudSecret(refreshToken, CLOUD_REFRESH_TOKEN_MAX_BYTES)) {
      fieldErrors.googleDriveRefreshToken = t('settings.backup.validation.cloudRefreshTokenInvalid')
      valid = false
    }

    if (accessToken && !isValidCloudSecret(accessToken, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.googleDriveAccessToken = t('settings.backup.validation.cloudAccessTokenInvalid')
      valid = false
    }
    if (!isValidCloudRoot(googleDriveRoot.value)) {
      fieldErrors.googleDriveRoot = t('settings.backup.validation.cloudRootInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetGoogleDrive),
      googleDriveClientId: clientId,
      googleDriveClientSecret: secret,
      googleDriveRefreshToken: refreshToken,
      googleDriveAccessToken: accessToken,
      googleDriveRoot: root,
    }
  } else if (targetKind.value === TargetKind.TargetAliyunDrive) {
    const clientId = aliyunDriveClientId.value.trim()
    const secret = aliyunDriveClientSecret.value.trim()
    const refreshToken = aliyunDriveRefreshToken.value.trim()
    const accessToken = aliyunDriveAccessToken.value.trim()
    const root = normalizeCloudRoot(aliyunDriveRoot.value)
    const driveType = normalizeAliyunDriveType(aliyunDriveType.value)
    const reusable = Boolean(status.value && canReuseAliyunDriveCredential.value)
    const changingExisting =
      status.value?.configured === true &&
      status.value.targetKind === TargetKind.TargetAliyunDrive &&
      clientId !== (status.value.aliyunDriveClientId ?? '').trim()
    if (!clientId) {
      fieldErrors.aliyunDriveClientId = t('settings.backup.validation.cloudClientIdRequired')
      valid = false
    } else if (!isValidCloudClientId(clientId)) {
      fieldErrors.aliyunDriveClientId = t('settings.backup.validation.cloudClientIdInvalid')
      valid = false
    }
    if (!secret && !reusable) {
      fieldErrors.aliyunDriveClientSecret = t(
        changingExisting
          ? 'settings.backup.validation.cloudClientSecretRequiredAfterChange'
          : 'settings.backup.validation.cloudClientSecretRequired',
      )
      valid = false
    } else if (secret && !isValidCloudSecret(secret, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.aliyunDriveClientSecret = t('settings.backup.validation.cloudClientSecretInvalid')
      valid = false
    }
    if (!refreshToken && !reusable) {
      fieldErrors.aliyunDriveRefreshToken = t(
        changingExisting
          ? 'settings.backup.validation.cloudRefreshTokenRequiredAfterChange'
          : 'settings.backup.validation.cloudRefreshTokenRequired',
      )
      valid = false
    } else if (refreshToken && !isValidCloudSecret(refreshToken, CLOUD_REFRESH_TOKEN_MAX_BYTES)) {
      fieldErrors.aliyunDriveRefreshToken = t('settings.backup.validation.cloudRefreshTokenInvalid')
      valid = false
    }
    if (accessToken && !isValidCloudSecret(accessToken, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.aliyunDriveAccessToken = t('settings.backup.validation.cloudAccessTokenInvalid')
      valid = false
    }
    if (!isValidCloudRoot(aliyunDriveRoot.value)) {
      fieldErrors.aliyunDriveRoot = t('settings.backup.validation.cloudRootInvalid')
      valid = false
    }
    if (!isValidAliyunDriveType(aliyunDriveType.value)) {
      fieldErrors.aliyunDriveType = t('settings.backup.validation.aliyunDriveTypeInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetAliyunDrive),
      aliyunDriveClientId: clientId,
      aliyunDriveClientSecret: secret,
      aliyunDriveRefreshToken: refreshToken,
      aliyunDriveAccessToken: accessToken,
      aliyunDriveRoot: root,
      aliyunDriveDriveType: driveType,
    }
  } else if (targetKind.value === TargetKind.TargetDropbox) {
    const clientId = dropboxClientId.value.trim()
    const secret = dropboxClientSecret.value.trim()
    const refreshToken = dropboxRefreshToken.value.trim()
    const accessToken = dropboxAccessToken.value.trim()
    const root = normalizeCloudRoot(dropboxRoot.value)
    const reusable = Boolean(status.value && canReuseDropboxCredential.value)
    const changingExisting =
      status.value?.configured === true &&
      status.value.targetKind === TargetKind.TargetDropbox &&
      clientId !== (status.value.dropboxClientId ?? '').trim()
    if (!clientId) {
      fieldErrors.dropboxClientId = t('settings.backup.validation.cloudClientIdRequired')
      valid = false
    } else if (!isValidCloudClientId(clientId)) {
      fieldErrors.dropboxClientId = t('settings.backup.validation.cloudClientIdInvalid')
      valid = false
    }
    if (!secret && !reusable) {
      fieldErrors.dropboxClientSecret = t(
        changingExisting
          ? 'settings.backup.validation.cloudClientSecretRequiredAfterChange'
          : 'settings.backup.validation.cloudClientSecretRequired',
      )
      valid = false
    } else if (secret && !isValidCloudSecret(secret, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.dropboxClientSecret = t('settings.backup.validation.cloudClientSecretInvalid')
      valid = false
    }
    if (!refreshToken && !reusable) {
      fieldErrors.dropboxRefreshToken = t(
        changingExisting
          ? 'settings.backup.validation.cloudRefreshTokenRequiredAfterChange'
          : 'settings.backup.validation.cloudRefreshTokenRequired',
      )
      valid = false
    } else if (refreshToken && !isValidCloudSecret(refreshToken, CLOUD_REFRESH_TOKEN_MAX_BYTES)) {
      fieldErrors.dropboxRefreshToken = t('settings.backup.validation.cloudRefreshTokenInvalid')
      valid = false
    }
    if (accessToken && !isValidCloudSecret(accessToken, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.dropboxAccessToken = t('settings.backup.validation.cloudAccessTokenInvalid')
      valid = false
    }
    if (!isValidCloudRoot(dropboxRoot.value)) {
      fieldErrors.dropboxRoot = t('settings.backup.validation.cloudRootInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetDropbox),
      dropboxClientId: clientId,
      dropboxClientSecret: secret,
      dropboxRefreshToken: refreshToken,
      dropboxAccessToken: accessToken,
      dropboxRoot: root,
    }
  } else if (targetKind.value === TargetKind.TargetPan123) {
    const clientId = pan123ClientId.value.trim()
    const secret = pan123ClientSecret.value.trim()
    const root = normalizeCloudRoot(pan123Root.value)
    const reusable = Boolean(status.value && canReusePan123Credential.value)
    const changingExisting =
      status.value?.configured === true &&
      status.value.targetKind === TargetKind.TargetPan123 &&
      clientId !== (status.value.pan123ClientId ?? '').trim()
    if (!clientId) {
      fieldErrors.pan123ClientId = t('settings.backup.validation.cloudClientIdRequired')
      valid = false
    } else if (!isValidCloudIdentifier(clientId)) {
      fieldErrors.pan123ClientId = t('settings.backup.validation.cloudClientIdInvalid')
      valid = false
    }
    if (!secret && !reusable) {
      fieldErrors.pan123ClientSecret = t(
        changingExisting
          ? 'settings.backup.validation.cloudClientSecretRequiredAfterChange'
          : 'settings.backup.validation.cloudClientSecretRequired',
      )
      valid = false
    } else if (secret && !isValidCloudSecret(secret, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.pan123ClientSecret = t('settings.backup.validation.cloudClientSecretInvalid')
      valid = false
    }
    if (!isValidCloudRoot(pan123Root.value)) {
      fieldErrors.pan123Root = t('settings.backup.validation.cloudRootInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetPan123),
      pan123ClientId: clientId,
      pan123ClientSecret: secret,
      pan123Root: root,
    }
  } else if (targetKind.value === TargetKind.TargetYandexDisk) {
    const clientId = yandexDiskClientId.value.trim()
    const secret = yandexDiskClientSecret.value.trim()
    const refreshToken = yandexDiskRefreshToken.value.trim()
    const accessToken = yandexDiskAccessToken.value.trim()
    const root = normalizeCloudRoot(yandexDiskRoot.value)
    const reusable = Boolean(status.value && canReuseYandexDiskCredential.value)
    const changingExisting =
      status.value?.configured === true &&
      status.value.targetKind === TargetKind.TargetYandexDisk &&
      clientId !== (status.value.yandexDiskClientId ?? '').trim()
    if (!clientId) {
      fieldErrors.yandexDiskClientId = t('settings.backup.validation.cloudClientIdRequired')
      valid = false
    } else if (!isValidCloudIdentifier(clientId)) {
      fieldErrors.yandexDiskClientId = t('settings.backup.validation.cloudClientIdInvalid')
      valid = false
    }
    if (!secret && !reusable) {
      fieldErrors.yandexDiskClientSecret = t(
        changingExisting
          ? 'settings.backup.validation.cloudClientSecretRequiredAfterChange'
          : 'settings.backup.validation.cloudClientSecretRequired',
      )
      valid = false
    } else if (secret && !isValidCloudSecret(secret, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.yandexDiskClientSecret = t('settings.backup.validation.cloudClientSecretInvalid')
      valid = false
    }
    if (!refreshToken && !reusable) {
      fieldErrors.yandexDiskRefreshToken = t(
        changingExisting
          ? 'settings.backup.validation.cloudRefreshTokenRequiredAfterChange'
          : 'settings.backup.validation.cloudRefreshTokenRequired',
      )
      valid = false
    } else if (refreshToken && !isValidCloudSecret(refreshToken, CLOUD_REFRESH_TOKEN_MAX_BYTES)) {
      fieldErrors.yandexDiskRefreshToken = t('settings.backup.validation.cloudRefreshTokenInvalid')
      valid = false
    }
    if (accessToken && !isValidCloudSecret(accessToken, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.yandexDiskAccessToken = t('settings.backup.validation.cloudAccessTokenInvalid')
      valid = false
    }
    if (!isValidCloudRoot(yandexDiskRoot.value)) {
      fieldErrors.yandexDiskRoot = t('settings.backup.validation.cloudRootInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetYandexDisk),
      yandexDiskClientId: clientId,
      yandexDiskClientSecret: secret,
      yandexDiskRefreshToken: refreshToken,
      yandexDiskAccessToken: accessToken,
      yandexDiskRoot: root,
      yandexDiskAppFolder: yandexDiskAppFolder.value,
    }
  } else if (targetKind.value === TargetKind.TargetGitRepo) {
    const repoUrl = gitRepoUrl.value.trim()
    const branch = normalizeGitRepoBranch(gitRepoBranch.value)
    const username = normalizeGitRepoUsername(gitRepoUsername.value)
    const token = gitRepoToken.value.trim()
    const root = normalizeCloudRoot(gitRepoRoot.value)
    const reusable = Boolean(status.value && canReuseGitRepoCredential.value)
    const changingExisting =
      status.value?.configured === true &&
      status.value.targetKind === TargetKind.TargetGitRepo &&
      !canReuseGitRepoCredential.value
    if (!repoUrl) {
      fieldErrors.gitRepoUrl = t('settings.backup.validation.gitRepoUrlRequired')
      valid = false
    } else if (!isValidGitRepoUrl(repoUrl)) {
      fieldErrors.gitRepoUrl = t('settings.backup.validation.gitRepoUrlInvalid')
      valid = false
    }
    if (!isValidGitRepoBranch(branch)) {
      fieldErrors.gitRepoBranch = t('settings.backup.validation.gitRepoBranchInvalid')
      valid = false
    }
    if (!isValidGitRepoUsername(username)) {
      fieldErrors.gitRepoUsername = t('settings.backup.validation.gitRepoUsernameInvalid')
      valid = false
    }
    if (!token && !reusable) {
      fieldErrors.gitRepoToken = t(
        changingExisting
          ? 'settings.backup.validation.gitRepoTokenRequiredAfterChange'
          : 'settings.backup.validation.gitRepoTokenRequired',
      )
      valid = false
    } else if (token && !isValidCloudSecret(token, CLOUD_TOKEN_MAX_BYTES)) {
      fieldErrors.gitRepoToken = t('settings.backup.validation.cloudAccessTokenInvalid')
      valid = false
    }
    if (!isValidCloudRoot(gitRepoRoot.value)) {
      fieldErrors.gitRepoRoot = t('settings.backup.validation.cloudRootInvalid')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetGitRepo),
      gitRepoUrl: repoUrl,
      gitRepoBranch: branch,
      gitRepoUsername: username,
      gitRepoToken: token,
      gitRepoRoot: root,
    }
  } else {
    const path = normalizeLocalPath(localPath.value)
    if (!path) {
      fieldErrors.localPath = t('settings.backup.validation.pathRequired')
      valid = false
    } else if (!isAbsoluteLocalPath(path)) {
      fieldErrors.localPath = t('settings.backup.validation.pathAbsolute')
      valid = false
    }
    target = {
      ...emptyTarget(TargetKind.TargetLocal),
      localPath: path,
    }
  }

  if (!valid) return null
  const savedName = status.value?.configured === true ? (status.value.deviceName ?? '').trim() : ''
  const deviceNameToSave = checkStorage ? deviceName.value.trim() : savedName

  const backupDisabled =
    scope === 'storage'
      ? status.value?.configured === true
        ? status.value.backupDisabled === true
        : true
      : !backupEnabled.value
  const policy = checkPolicy
    ? {
        includeCredentials: includeCredentials.value,
        autoBackup: autoBackup.value,
        notifyOnFailure: notifyOnFailure.value,
      }
    : {
        includeCredentials: persistedPolicy!.includeCredentials,
        autoBackup: persistedPolicy!.autoBackup,
        notifyOnFailure: persistedPolicy!.notifyOnFailure,
      }
  return {
    target,
    deviceName: deviceNameToSave,
    backupDisabled,
    includeCredentials: policy.includeCredentials,
    autoBackup: policy.autoBackup,

    autoDrill: false,
    mode: effectiveMode,
    intervalMinutes: minutesToSave,
    retention: { keep },
    notifyOnFailure: policy.notifyOnFailure,
    recoveryKey: '',
  }
}

function selectTarget(kind: TargetKind): void {
  if (formDisabled.value) return
  targetKind.value = kind
}

function selectMode(mode: BackupMode): void {
  if (formDisabled.value) return
  if (mode === BackupMode.BackupModeVersioned && isGiteeSnippetTarget.value) return
  backupMode.value = mode
}

async function initialLoad(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const next = await GetBackupStatus()
    if (!alive) return
    applyStatus(next, true)
    emit('storageLoaded', deviceName.value, next.configured)
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    loadError.value = backupErrorText(cause, 'settings.backup.loadFailed')
  } finally {
    if (alive) loading.value = false
  }
}

async function loadSnapshots(): Promise<void> {
  if (!alive) return
  const requestId = ++snapshotsRequestId
  snapshotsLoading.value = true
  snapshotsError.value = ''
  try {
    const result = await ListBackupSnapshots()
    if (!alive || requestId !== snapshotsRequestId) return
    setSnapshots(result)
  } catch (cause) {
    if (!alive || requestId !== snapshotsRequestId) return
    snapshotsError.value = backupErrorText(cause, 'settings.backup.snapshots.loadFailed')
  } finally {
    if (alive && requestId === snapshotsRequestId) snapshotsLoading.value = false
  }
}

async function refreshStatusAfterAction(): Promise<void> {
  if (!alive) return
  try {
    const next = await GetBackupStatus()
    if (alive) applyStatus(next, false)
  } catch {}
}

async function onBackupEnabledChange(value: boolean): Promise<void> {
  if (busy.value) return
  const turningOn = value === true
  const current = status.value
  statusActionError.value = ''
  if (turningOn) {
    backupEnabled.value = true
    if (!current?.configured || current.hasUrk !== true) {
      return
    }
    togglingBackup.value = true
    try {
      const next = await SetBackupEnabled(true)
      if (!alive) return
      applyStatus(next, false)
    } catch (cause) {
      if (!alive) return
      backupEnabled.value = false
      statusActionError.value = backupErrorText(cause, 'settings.backup.status.toggleFailed')
      toast.error(backupErrorSummary(cause, 'settings.backup.status.toggleFailed'))
    } finally {
      if (alive) togglingBackup.value = false
    }
    return
  }
  backupEnabled.value = false

  if (!current || !current.configured || current.backupDisabled === true) return
  togglingBackup.value = true
  try {
    const next = await SetBackupEnabled(false)
    if (!alive) return
    applyStatus(next, false)
  } catch (cause) {
    if (!alive) return
    backupEnabled.value = true
    statusActionError.value = backupErrorText(cause, 'settings.backup.status.toggleFailed')
    toast.error(backupErrorSummary(cause, 'settings.backup.status.toggleFailed'))
  } finally {
    if (alive) togglingBackup.value = false
  }
}

function scrollToSnapshots(): void {
  const target = snapshotsSectionRef.value
  if (target && typeof target.scrollIntoView === 'function') {
    target.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }
}

async function chooseDirectory(): Promise<void> {
  if (busy.value) return
  storageError.value = ''
  choosingDirectory.value = true
  try {
    const selected = await SelectBackupDirectory()
    if (!alive) return
    const path = typeof selected === 'string' ? selected.trim() : ''
    if (path) {
      localPath.value = path
      clearFieldError('localPath')
    }
  } catch (cause) {
    if (!alive || isCancelled(cause)) return
    storageError.value = backupErrorText(cause, 'settings.backup.config.chooseFailed')
    toast.error(backupErrorSummary(cause, 'settings.backup.config.chooseFailed'))
  } finally {
    if (alive) choosingDirectory.value = false
  }
}

function showValidationErrors(): void {
  if (!props.section) return
  const { intervalMinutes, retentionKeep, ...storageErrors } = fieldErrors
  if (oneDriveAuthError.value || Object.values(storageErrors).some(Boolean)) {
    emit('showSection', 'storage')
  } else if (intervalMinutes || retentionKeep) {
    emit('showSection', 'backup')
  }
}

async function runSave(scope: 'all' | 'storage' | 'backup'): Promise<void> {
  if (busy.value) return
  if (scope === 'backup' && status.value?.configured !== true) {
    backupError.value = t('settings.backup.config.saveStorageFirst')
    return
  }
  const payload = validateForm(scope)
  if (!payload) {
    showValidationErrors()
    return
  }
  saving.value = true
  try {
    const result = await ConfigureBackup(payload)
    if (!alive) return
    applyStatus(result.status, scope === 'storage' ? 'storage' : scope === 'backup' ? 'backup' : true)
    if (scope === 'storage') emit('storageSaved', deviceName.value)
    await showAfterConfigure(result.recoveryKey, result.recovered, scope === 'storage' ? 'storage' : 'backup')
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    const appError = decodeAppError(cause)
    const area: 'storage' | 'backup' =
      scope === 'storage' || (scope === 'all' && props.section === 'storage') ? 'storage' : 'backup'
    if (appError?.messageKey === 'backup.error.recoveryRequired') {
      openRecoverDialog(payload, 'recoveryKey', area)
    } else if (appError?.messageKey === 'backup.error.passwordRequired') {
      openRecoverDialog(payload, 'password', area)
      recoverError.value = backupErrorText(cause, 'settings.backup.recover.failed')
    } else {
      const fallbackKey = 'settings.backup.config.saveFailed'
      const message = backupErrorText(cause, fallbackKey)
      if (area === 'storage') storageError.value = message
      else backupError.value = message
      if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, fallbackKey))
    }
  } finally {
    if (alive) saving.value = false
  }
}

function saveStorageConfig(): void {
  void runSave('storage')
}

function saveBackupConfig(): void {
  void runSave('backup')
}

function handleFormSubmit(): void {
  void runSave(props.section === 'storage' ? 'storage' : props.section === 'backup' ? 'backup' : 'all')
}

function goToStorage(): void {
  emit('showSection', 'storage')
}

async function showAfterConfigure(
  recoveryKeyValue: string | undefined,
  recovered: boolean,
  area: 'storage' | 'backup' = 'backup',
): Promise<void> {
  const message = recoveryKeyValue
    ? t('settings.backup.config.saved')
    : t(recovered ? 'settings.backup.config.savedAndRecovered' : 'settings.backup.config.saved')
  if (area === 'storage') storageSuccess.value = message
  else backupSuccess.value = message
  if (recoveryKeyValue) {
    showRecoveryKey(recoveryKeyValue)
    return
  }
  toast.success(message)
}

function showRecoveryKey(key: string): void {
  recoveryKey.value = key
  recoveryAcknowledged.value = false
  copyState.value = 'idle'
  recoveryHelpTooltipOpen.value = false
  recoveryHelpTooltipArmed.value = false
  recoveryDialogOpen.value = true
}

function closeRecoveryDialog(): void {
  recoveryDialogOpen.value = false
  recoveryHelpTooltipOpen.value = false
  recoveryHelpTooltipArmed.value = false
}

function armRecoveryHelpTooltip(): void {
  recoveryHelpTooltipArmed.value = true
}

function handleRecoveryHelpPointerMove(): void {
  recoveryHelpTooltipArmed.value = true
}

function handleRecoveryHelpPointerLeave(): void {
  recoveryHelpTooltipArmed.value = false
  recoveryHelpTooltipOpen.value = false
}

function handleRecoveryHelpTooltipOpen(open: boolean): void {
  if (!open) {
    recoveryHelpTooltipOpen.value = false
    return
  }
  if (!recoveryHelpTooltipArmed.value) return
  recoveryHelpTooltipArmed.value = false
  recoveryHelpTooltipOpen.value = true
}

async function copyRecoveryKey(): Promise<void> {
  const value = recoveryKey.value
  if (!value) return
  let copied = false
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(value)
      copied = true
    }
  } catch {
    copied = false
  }
  if (copied) {
    copyState.value = 'copied'
    toast.success(t('settings.backup.recovery.copied'))
  } else {
    copyState.value = 'failed'
  }
}

function clearRecoverSecrets(): void {
  recoverKeyInput.value = ''
  recoverPasswordInput.value = ''
  recoverMode.value = 'recoveryKey'
  recoverError.value = ''
}

function openRecoverDialog(
  payload: ConfigureInput,
  mode: RecoverMode = 'recoveryKey',
  area: 'storage' | 'backup' = 'backup',
): void {
  recoverPayload.value = payload
  recoverFeedbackArea.value = area
  recoverKeyInput.value = ''
  recoverPasswordInput.value = ''
  recoverMode.value = mode
  recoverError.value = ''
  recoverDialogOpen.value = true
}

function selectRecoverMode(mode: RecoverMode): void {
  if (saving.value || recoverMode.value === mode) return
  recoverMode.value = mode
  recoverError.value = ''
}

function openRecoverTakeover(): void {
  if (busy.value) return
  const payload = validateForm('all')
  if (!payload) {
    showValidationErrors()
    return
  }

  backupEnabled.value = true
  openRecoverDialog({ ...payload, backupDisabled: false }, 'recoveryKey', 'storage')
}

function closeRecoverDialog(): void {
  if (saving.value) return
  recoverDialogOpen.value = false
}

async function submitRecovery(): Promise<void> {
  if (saving.value) return
  const payload = recoverPayload.value
  if (!payload) {
    recoverError.value = t('settings.backup.recover.failed')
    return
  }
  const mode = recoverMode.value
  const key = recoverKeyInput.value.trim()
  const password = recoverPasswordInput.value
  if (mode === 'recoveryKey' && !key) {
    recoverError.value = t('settings.backup.recover.empty')
    return
  }
  if (mode === 'password' && password.length === 0) {
    recoverError.value = t('settings.backup.recover.passwordEmpty')
    return
  }
  saving.value = true
  recoverError.value = ''
  try {
    const request: ConfigureInput =
      mode === 'password' ? { ...payload, recoveryKey: '', password } : { ...payload, recoveryKey: key }
    const result = await ConfigureBackup(request)
    if (!alive) return
    clearRecoverSecrets()
    recoverPayload.value = null
    recoverDialogOpen.value = false
    applyStatus(result.status, true)
    const area = recoverFeedbackArea.value
    if (area === 'storage') emit('storageSaved', deviceName.value)
    await showAfterConfigure(result.recoveryKey, true, area)
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    recoverError.value = backupErrorText(cause, 'settings.backup.recover.failed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.recover.failed'))
  } finally {
    if (alive) saving.value = false
  }
}

function newPasswordError(password: string, confirmation: string): string {
  const validation = validateBackupPassword(password)
  if (!validation.valid) return t(validation.key)
  const confirmKey = passwordConfirmError(password, confirmation)
  return confirmKey ? t(confirmKey) : ''
}

function clearPasswordDialogSecrets(): void {
  passwordInput.value = ''
  passwordConfirmInput.value = ''
  passwordDialogError.value = ''
}

function openPasswordDialog(mode: PasswordDialogMode): void {
  const current = status.value
  if (!current || securityActionsDisabled.value) return
  if (mode === 'set' && current.hasPassword) return
  if ((mode === 'change' || mode === 'remove') && !current.hasPassword) return
  passwordDialogMode.value = mode
  clearPasswordDialogSecrets()
  passwordDialogOpen.value = true
}

function closePasswordDialog(): void {
  if (keyOpBusy.value) return
  passwordDialogOpen.value = false
}

async function submitPasswordDialog(): Promise<void> {
  if (keyOpBusy.value || !status.value) return
  const mode = passwordDialogMode.value
  if (mode === 'set' || mode === 'change') {
    const error = newPasswordError(passwordInput.value, passwordConfirmInput.value)
    if (error) {
      passwordDialogError.value = error
      return
    }
  }
  keyOpBusy.value = true
  passwordDialogError.value = ''
  try {
    let next: Status
    if (mode === 'remove') {
      next = await RemoveBackupPassword()
    } else {
      next = await SetBackupPassword(passwordInput.value)
    }
    if (!alive) return
    clearPasswordDialogSecrets()
    passwordDialogOpen.value = false
    applyStatus(next, false)
    const successKey =
      mode === 'set'
        ? 'settings.backup.password.setSuccess'
        : mode === 'change'
          ? 'settings.backup.password.changeSuccess'
          : 'settings.backup.password.removeSuccess'
    toast.success(t(successKey))
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    const fallbackKey =
      mode === 'set'
        ? 'settings.backup.password.setFailed'
        : mode === 'change'
          ? 'settings.backup.password.changeFailed'
          : 'settings.backup.password.removeFailed'
    passwordDialogError.value = backupErrorText(cause, fallbackKey)
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, fallbackKey))
  } finally {
    if (alive) keyOpBusy.value = false
  }
}

function openReplaceKeyDialog(): void {
  if (securityActionsDisabled.value) return
  replaceKeyError.value = ''
  replaceKeyDialogOpen.value = true
}

function closeReplaceKeyDialog(): void {
  if (keyOpBusy.value) return
  replaceKeyDialogOpen.value = false
}

async function confirmReplaceRecoveryKey(): Promise<void> {
  if (keyOpBusy.value || securityActionsDisabled.value) return
  keyOpBusy.value = true
  replaceKeyError.value = ''
  try {
    const result = await ReplaceBackupRecoveryKey()
    if (!alive) return
    replaceKeyDialogOpen.value = false
    applyStatus(result.status, false)
    toast.success(t('settings.backup.replaceKey.success'))
    showRecoveryKey(result.recoveryKey)
  } catch (cause) {
    if (!alive) return
    replaceKeyError.value = backupErrorText(cause, 'settings.backup.replaceKey.failed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.replaceKey.failed'))
  } finally {
    if (alive) keyOpBusy.value = false
  }
}

function clearRotateSecrets(): void {
  rotatePasswordInput.value = ''
  rotatePasswordConfirmInput.value = ''
  rotateRemovePassword.value = false
  rotateConfirmed.value = false
  rotateError.value = ''
}

function openRotateDialog(): void {
  if (securityActionsDisabled.value || rotationUnsupportedTarget.value) return
  clearRotateSecrets()
  rotateDialogOpen.value = true
}

function closeRotateDialog(): void {
  if (keyOpBusy.value) return
  rotateDialogOpen.value = false
}

function toggleRotateRemovePassword(checked: boolean): void {
  if (keyOpBusy.value) return
  rotateRemovePassword.value = checked
  rotateError.value = ''
  if (checked) {
    rotatePasswordInput.value = ''
    rotatePasswordConfirmInput.value = ''
  }
}

async function confirmRotateURK(): Promise<void> {
  if (keyOpBusy.value || securityActionsDisabled.value || rotationUnsupportedTarget.value) return
  if (!rotateConfirmed.value) return
  const current = status.value
  if (!current) return
  const input: RotateURKInput = {}
  if (current.hasPassword) {
    if (rotateRemovePassword.value) {
      input.removePassword = true
    } else {
      if (rotatePasswordInput.value.length === 0) {
        rotateError.value = t('settings.backup.rotate.passwordRequired')
        return
      }
      const error = newPasswordError(rotatePasswordInput.value, rotatePasswordConfirmInput.value)
      if (error) {
        rotateError.value = error
        return
      }
      input.password = rotatePasswordInput.value
    }
  }
  keyOpBusy.value = true
  rotateError.value = ''
  try {
    const result = await RotateBackupURK(input)
    if (!alive) return
    clearRotateSecrets()
    rotateDialogOpen.value = false
    rotationResult.value = {
      rotatedSnapshots: result.rotatedSnapshots,
      rotatedRollbackSnapshots: result.rotatedRollbackSnapshots,
      cleanupPending: result.cleanupPending,
    }
    applyStatus(result.status, false)
    if (result.cleanupPending) {
      rotationResult.value = rotationResult.value ? { ...rotationResult.value, cleanupPending: true } : null
    }
    toast.success(t('settings.backup.rotate.success'))
    showRecoveryKey(result.recoveryKey)
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    rotateError.value = backupErrorText(cause, 'settings.backup.rotate.failed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.rotate.failed'))
    await refreshStatusAfterAction()
    void loadSnapshots()
  } finally {
    if (alive) keyOpBusy.value = false
  }
}

async function resumeKeyOperation(): Promise<void> {
  if (busy.value || resumingKeyOp.value) return
  resumingKeyOp.value = true
  rotationResumeError.value = ''
  try {
    const next = await ResumeBackupKeyOperation()
    if (!alive) return
    applyStatus(next, false)
    const stillPending = next.keyRotationPending === true || next.keyRotationCleanupPending === true
    if (stillPending) {
      rotationResumeError.value = t('settings.backup.status.resumeStillPending')
    } else {
      toast.success(t('settings.backup.status.resumeSucceeded'))
    }
    rotationResult.value = rotationResult.value
      ? { ...rotationResult.value, cleanupPending: next.keyRotationCleanupPending === true }
      : null
    await loadSnapshots()
  } catch (cause) {
    if (!alive) return
    rotationResumeError.value = backupErrorText(cause, 'settings.backup.error.keyRotationPending')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.error.keyRotationPending'))
  } finally {
    if (alive) resumingKeyOp.value = false
  }
}

async function revealRecoveryKey(): Promise<void> {
  if (busy.value || !canReveal.value) return
  revealError.value = ''
  revealing.value = true
  try {
    const key = await RevealBackupRecoveryKey()
    if (!alive) return
    if (!key) {
      revealError.value = t('settings.backup.status.revealFailed')
      toast.error(revealError.value)
      return
    }
    showRecoveryKey(key)
  } catch (cause) {
    if (!alive) return
    revealError.value = backupErrorText(cause, 'settings.backup.status.revealFailed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.status.revealFailed'))
  } finally {
    if (alive) revealing.value = false
  }
}

async function runBackupNow(): Promise<void> {
  if (busy.value || !canRunBackup.value) return
  running.value = true
  statusActionError.value = ''
  try {
    await RunBackupNow()
    if (!alive) return
    toast.success(t('settings.backup.status.runSuccess'))
    await refreshStatusAfterAction()
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    statusActionError.value = backupErrorText(cause, 'settings.backup.status.runFailed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.status.runFailed'))

    void refreshStatusAfterAction()
    void loadSnapshots()
  } finally {
    if (alive) running.value = false
  }
}

function openRestoreDialog(snapshot: SnapshotInfo, source: RestoreSource): void {
  if (busy.value) return
  restoreSource.value = source
  restoreTarget.value = snapshot
  restoreError.value = ''
  restoreSyncResetRequired.value = false
  restoreDialogOpen.value = true
}

function closeRestoreDialog(): void {
  if (restoring.value) return
  restoreDialogOpen.value = false
}

async function confirmRestore(): Promise<void> {
  const target = restoreTarget.value
  const source = restoreSource.value
  if (!target || busy.value) return
  restoring.value = true
  restoreError.value = ''
  try {
    await RestoreBackup(target.snapshotId)
    await finishRestoreSuccess(target, source, false)
  } catch (cause) {
    if (!alive) return

    restoreSyncResetRequired.value = errorKeyOf(cause) === 'backup.error.syncResetRequired'
    restoreError.value = backupErrorText(cause, 'settings.backup.snapshots.restoreFailed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.snapshots.restoreFailed'))
  } finally {
    if (alive) restoring.value = false
  }
}

async function finishRestoreSuccess(target: SnapshotInfo, source: RestoreSource, syncReset: boolean): Promise<void> {
  for (const kind of ASSET_KINDS) {
    await emitAssetChange({ kind, action: 'invalidate' })
  }
  if (!alive) return
  const time = formatTimestamp(target.createdAt)
  restoreDialogOpen.value = false
  statusActionError.value = ''
  if (syncReset) {
    toast.success(t('settings.backup.snapshots.restoredAfterSyncReset', { time }))
  } else {
    toast.success(
      source === 'rollback'
        ? t('settings.backup.snapshots.restoredRollback', { time })
        : t('settings.backup.snapshots.restored', { time }),
    )
  }
  await refreshStatusAfterAction()
  void loadSnapshots()
}

async function confirmRestoreAfterSyncReset(): Promise<void> {
  const target = restoreTarget.value
  const source = restoreSource.value
  if (!target || busy.value) return
  restoring.value = true
  restoreError.value = ''
  let resetDone = false
  try {
    await ResetLocalSync()
    if (!alive) return
    resetDone = true
    restoreSyncResetRequired.value = false
    emit('syncReset')
    await RestoreBackup(target.snapshotId)
    await finishRestoreSuccess(target, source, true)
  } catch (cause) {
    if (!alive) return

    restoreSyncResetRequired.value = !resetDone
    restoreError.value = backupErrorText(cause, 'settings.backup.snapshots.restoreFailed')
    if (!isCancelled(cause)) toast.error(backupErrorSummary(cause, 'settings.backup.snapshots.restoreFailed'))
  } finally {
    if (alive) restoring.value = false
  }
}

watch(recoveryDialogOpen, (open) => {
  if (open) return
  recoveryKey.value = ''
  recoveryAcknowledged.value = false
  copyState.value = 'idle'
  recoveryHelpTooltipOpen.value = false
  recoveryHelpTooltipArmed.value = false
})

watch(recoverDialogOpen, (open) => {
  if (open) return
  clearRecoverSecrets()
  recoverPayload.value = null
})

watch(passwordDialogOpen, (open) => {
  if (open) return
  clearPasswordDialogSecrets()
})

watch(replaceKeyDialogOpen, (open) => {
  if (open) return
  replaceKeyError.value = ''
})

watch(rotateDialogOpen, (open) => {
  if (open) return
  clearRotateSecrets()
})

watch(restoreDialogOpen, (open) => {
  if (open) return
  restoreTarget.value = null
  restoreError.value = ''
  restoreSource.value = 'remote'
  restoreSyncResetRequired.value = false
})

watch(localPath, () => clearFieldError('localPath'))
watch(webdavUrl, () => clearFieldError('webdavUrl'))
watch(webdavUsername, () => clearFieldError('webdavUsername'))
watch(webdavPassword, () => clearFieldError('webdavPassword'))
watch(s3Endpoint, () => clearFieldError('s3Endpoint'))
watch(s3Region, () => clearFieldError('s3Region'))
watch(s3Bucket, () => clearFieldError('s3Bucket'))
watch(s3Prefix, () => clearFieldError('s3Prefix'))
watch(s3AccessKeyId, () => clearFieldError('s3AccessKeyId'))
watch(s3SecretAccessKey, () => clearFieldError('s3SecretAccessKey'))
watch(deviceName, () => clearFieldError('deviceName'))
watch(oneDriveClientId, () => {
  clearFieldError('oneDriveClientId')
  oneDriveAuthError.value = ''
  if (oneDriveAuthId.value && oneDriveClientId.value.trim() !== oneDriveAuthorizedClientId.value) {
    clearOneDriveAuthGrant()
  }
})
watch(oneDriveNamespace, () => clearFieldError('oneDriveNamespace'))
watch(gitHubGistId, () => clearFieldError('gitHubGistId'))
watch(gitHubToken, () => clearFieldError('gitHubToken'))
watch(giteeSnippetId, () => clearFieldError('giteeSnippetId'))
watch(giteeToken, () => clearFieldError('giteeToken'))
watch(googleDriveClientId, () => clearFieldError('googleDriveClientId'))
watch(googleDriveClientSecret, () => clearFieldError('googleDriveClientSecret'))
watch(googleDriveRefreshToken, () => clearFieldError('googleDriveRefreshToken'))
watch(googleDriveAccessToken, () => clearFieldError('googleDriveAccessToken'))
watch(googleDriveRoot, () => clearFieldError('googleDriveRoot'))
watch(aliyunDriveClientId, () => clearFieldError('aliyunDriveClientId'))
watch(aliyunDriveClientSecret, () => clearFieldError('aliyunDriveClientSecret'))
watch(aliyunDriveRefreshToken, () => clearFieldError('aliyunDriveRefreshToken'))
watch(aliyunDriveAccessToken, () => clearFieldError('aliyunDriveAccessToken'))
watch(aliyunDriveRoot, () => clearFieldError('aliyunDriveRoot'))
watch(aliyunDriveType, () => clearFieldError('aliyunDriveType'))
watch(dropboxClientId, () => clearFieldError('dropboxClientId'))
watch(dropboxClientSecret, () => clearFieldError('dropboxClientSecret'))
watch(dropboxRefreshToken, () => clearFieldError('dropboxRefreshToken'))
watch(dropboxAccessToken, () => clearFieldError('dropboxAccessToken'))
watch(dropboxRoot, () => clearFieldError('dropboxRoot'))
watch(pan123ClientId, () => clearFieldError('pan123ClientId'))
watch(pan123ClientSecret, () => clearFieldError('pan123ClientSecret'))
watch(pan123Root, () => clearFieldError('pan123Root'))
watch(yandexDiskClientId, () => clearFieldError('yandexDiskClientId'))
watch(yandexDiskClientSecret, () => clearFieldError('yandexDiskClientSecret'))
watch(yandexDiskRefreshToken, () => clearFieldError('yandexDiskRefreshToken'))
watch(yandexDiskAccessToken, () => clearFieldError('yandexDiskAccessToken'))
watch(yandexDiskRoot, () => clearFieldError('yandexDiskRoot'))
watch(gitRepoUrl, () => clearFieldError('gitRepoUrl'))
watch(gitRepoBranch, () => clearFieldError('gitRepoBranch'))
watch(gitRepoUsername, () => clearFieldError('gitRepoUsername'))
watch(gitRepoToken, () => clearFieldError('gitRepoToken'))
watch(gitRepoRoot, () => clearFieldError('gitRepoRoot'))
watch(s3VirtualHost, () => clearFieldError('s3Endpoint'))
watch(intervalMinutes, () => clearFieldError('intervalMinutes'))
watch(autoBackup, () => clearFieldError('intervalMinutes'))
watch(retentionKeep, () => clearFieldError('retentionKeep'))
watch(backupMode, () => clearFieldError('retentionKeep'))
watch(targetKind, (kind, previous) => {
  clearFieldErrors()
  storageError.value = ''
  storageSuccess.value = ''
  oneDriveAuthError.value = ''
  if (kind === previous) return

  closeOneDriveDialog()
  clearOneDriveAuthGrant()
  if (kind === TargetKind.TargetGiteeSnippet) {
    backupMode.value = BackupMode.BackupModeLatest
  }
  if (
    kind === TargetKind.TargetGitHubGist &&
    typeof retentionKeep.value === 'number' &&
    retentionKeep.value > maxRetentionKeepForTarget(kind)
  ) {
    retentionKeep.value = maxRetentionKeepForTarget(kind)
  }
})

onMounted(() => {
  void initialLoad()
})

onBeforeUnmount(() => {
  alive = false
  oneDriveAuthGeneration += 1
  const pendingOneDriveAuth = oneDrivePendingAuthId
  oneDrivePendingAuthId = ''
  clearOneDrivePollTimer()
  clearOneDriveClockTimer()
  clearOneDriveAuthExpiryTimer()
  clearOneDriveDialogState()
  oneDriveDialogOpen.value = false
  clearOneDriveAuthGrant()
  if (pendingOneDriveAuth) {
    void CancelOneDriveAuth(pendingOneDriveAuth).catch(() => {})
  }
  oneDriveClientId.value = ''
  oneDriveNamespace.value = DEFAULT_ONEDRIVE_NAMESPACE
  gitHubToken.value = ''
  giteeToken.value = ''
  googleDriveClientId.value = ''
  googleDriveClientSecret.value = ''
  googleDriveRefreshToken.value = ''
  googleDriveAccessToken.value = ''
  googleDriveRoot.value = ''
  aliyunDriveClientId.value = ''
  aliyunDriveClientSecret.value = ''
  aliyunDriveRefreshToken.value = ''
  aliyunDriveAccessToken.value = ''
  aliyunDriveRoot.value = ''
  aliyunDriveType.value = DEFAULT_ALIYUN_DRIVE_TYPE
  dropboxClientId.value = ''
  dropboxClientSecret.value = ''
  dropboxRefreshToken.value = ''
  dropboxAccessToken.value = ''
  dropboxRoot.value = ''
  pan123ClientId.value = ''
  pan123ClientSecret.value = ''
  pan123Root.value = ''
  yandexDiskClientId.value = ''
  yandexDiskClientSecret.value = ''
  yandexDiskRefreshToken.value = ''
  yandexDiskAccessToken.value = ''
  yandexDiskRoot.value = ''
  yandexDiskAppFolder.value = false
  gitRepoUrl.value = ''
  gitRepoBranch.value = ''
  gitRepoUsername.value = ''
  gitRepoToken.value = ''
  gitRepoRoot.value = ''
  s3VirtualHost.value = false
  recoveryKey.value = ''
  recoveryAcknowledged.value = false
  recoveryHelpTooltipOpen.value = false
  recoveryHelpTooltipArmed.value = false
  recoverKeyInput.value = ''
  recoverPasswordInput.value = ''
  recoverMode.value = 'recoveryKey'
  recoverError.value = ''
  recoverPayload.value = null
  passwordDialogOpen.value = false
  passwordInput.value = ''
  passwordConfirmInput.value = ''
  passwordDialogError.value = ''
  replaceKeyDialogOpen.value = false
  replaceKeyError.value = ''
  rotateDialogOpen.value = false
  rotatePasswordInput.value = ''
  rotatePasswordConfirmInput.value = ''
  rotateRemovePassword.value = false
  rotateConfirmed.value = false
  rotateError.value = ''
  rotationResult.value = null
  rotationResumeError.value = ''
  webdavPassword.value = ''
  s3SecretAccessKey.value = ''
  statusActionError.value = ''
  restoreError.value = ''
  restoreSource.value = 'remote'
  restoreSyncResetRequired.value = false
  storageError.value = ''
  storageSuccess.value = ''
  backupError.value = ''
  backupSuccess.value = ''
})
</script>

<template>
  <div class="settings-backup-panel flex flex-col gap-4" data-backup-settings>
    <div
      v-if="loading"
      class="settings-card flex items-center gap-2 rounded-xl border border-solid border-qt-border px-4 py-6 text-xs text-qt-muted [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
      role="status"
      data-backup-loading
    >
      <Loader2 class="size-4 shrink-0 animate-spin" aria-hidden="true" />
      <span>{{ t('settings.backup.loading') }}</span>
    </div>

    <div
      v-else-if="loadError"
      class="settings-card flex flex-wrap items-center justify-between gap-3 rounded-xl border border-solid border-qt-border px-4 py-4 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
      data-backup-load-error
    >
      <QtermFormMessage variant="error">{{ loadError }}</QtermFormMessage>
      <QtermButton variant="outline" size="sm" type="button" :disabled="loading" @click="initialLoad">
        {{ t('settings.backup.retry') }}
      </QtermButton>
    </div>

    <template v-else-if="status">
      <form class="flex min-w-0 flex-col gap-4" novalidate data-backup-config-form @submit.prevent="handleFormSubmit">
        <component
          :is="panelComponent"
          v-bind="props.section ? { value: 'storage', forceMount: true } : {}"
          class="mt-0 flex min-w-0 flex-col gap-3 data-[state=inactive]:hidden"
          data-backup-config
        >
          <QtermSettingsSectionHeader
            :label="props.section ? undefined : t('settings.backup.config.title')"
            :description="t('settings.backup.config.description')"
          />
          <fieldset
            class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)] m-0 min-w-0 p-0"
            :disabled="formDisabled"
          >
            <QtermSettingsRow layout="stacked" :label="t('settings.backup.config.target')" data-backup-target-row>
              <div
                class="grid grid-cols-2 gap-2 @lg:grid-cols-3"
                role="radiogroup"
                :aria-label="t('settings.backup.config.target')"
              >
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetLocal
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetLocal)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetLocal"
                    :disabled="formDisabled"
                    data-backup-target-local
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <HardDriveDownload class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetLocal') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetWebDAV
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetWebDAV)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetWebDAV"
                    :disabled="formDisabled"
                    data-backup-target-webdav
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <CloudUpload class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetWebdav') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetS3
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetS3)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetS3"
                    :disabled="formDisabled"
                    data-backup-target-s3
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <Server class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetS3') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetOneDrive
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetOneDrive)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetOneDrive"
                    :disabled="formDisabled"
                    data-backup-target-onedrive
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <Cloud class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetOneDrive') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetGitHubGist
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetGitHubGist)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetGitHubGist"
                    :disabled="formDisabled"
                    data-backup-target-github-gist
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <GitBranch class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetGitHubGist') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetGiteeSnippet
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetGiteeSnippet)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetGiteeSnippet"
                    :disabled="formDisabled"
                    data-backup-target-gitee-snippet
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <Code2 class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetGiteeSnippet') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetGoogleDrive
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetGoogleDrive)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetGoogleDrive"
                    :disabled="formDisabled"
                    data-backup-target-google-drive
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <CloudCog class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetGoogleDrive') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetAliyunDrive
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetAliyunDrive)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetAliyunDrive"
                    :disabled="formDisabled"
                    data-backup-target-aliyun-drive
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <HardDrive class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetAliyunDrive') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetDropbox
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetDropbox)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetDropbox"
                    :disabled="formDisabled"
                    data-backup-target-dropbox
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <Box class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetDropbox') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetPan123
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetPan123)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetPan123"
                    :disabled="formDisabled"
                    data-backup-target-123pan
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <Cloud class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetPan123') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetYandexDisk
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetYandexDisk)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetYandexDisk"
                    :disabled="formDisabled"
                    data-backup-target-yandex-disk
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <Cloud class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetYandexDisk') }}
                  </span>
                </label>
                <label
                  class="flex min-h-10 min-w-0 cursor-pointer items-center rounded-lg border border-solid px-2.5 py-2 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                  :class="
                    targetKind === TargetKind.TargetGitRepo
                      ? 'border-qt-accent bg-qt-accent/10'
                      : 'border-qt-border hover:border-qt-accent/50'
                  "
                  @click="selectTarget(TargetKind.TargetGitRepo)"
                >
                  <input
                    v-model="targetKind"
                    type="radio"
                    name="backup-target-kind"
                    class="peer sr-only"
                    :value="TargetKind.TargetGitRepo"
                    :disabled="formDisabled"
                    data-backup-target-git-repo
                  />
                  <span class="flex min-w-0 items-center gap-1.5 break-words text-xs font-medium text-qt-text">
                    <GitBranch class="size-4 shrink-0" aria-hidden="true" />
                    {{ t('settings.backup.config.targetGitRepo') }}
                  </span>
                </label>
              </div>
              <p class="mt-2 mb-0 text-xs leading-5 text-qt-muted" data-backup-target-description>
                {{ t(targetDescriptions[targetKind] ?? 'settings.backup.config.targetLocalDescription') }}
              </p>
            </QtermSettingsRow>

            <QtermSettingsRow
              v-if="targetKind === TargetKind.TargetLocal"
              layout="stacked"
              for-id="backup-local-path"
              :label="t('settings.backup.config.localPath')"
              :description="t('settings.backup.config.localPathHint')"
              data-backup-local-row
            >
              <div class="flex min-w-0 flex-col gap-1.5">
                <div class="flex min-w-0 flex-wrap items-center gap-2">
                  <QtermInput
                    id="backup-local-path"
                    v-model="localPath"
                    class="min-w-0 flex-1"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.localPathPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.localPath)"
                    data-backup-local-path
                  />
                  <QtermButton
                    variant="outline"
                    type="button"
                    class="shrink-0"
                    :disabled="busy"
                    data-backup-choose-directory
                    @click="chooseDirectory"
                  >
                    <Loader2 v-if="choosingDirectory" class="size-4 animate-spin" aria-hidden="true" />
                    <FolderOpen v-else class="size-4" aria-hidden="true" />
                    {{
                      choosingDirectory
                        ? t('settings.backup.config.choosingDirectory')
                        : t('settings.backup.config.chooseDirectory')
                    }}
                  </QtermButton>
                </div>
                <QtermFormMessage v-if="fieldErrors.localPath" variant="error">{{
                  fieldErrors.localPath
                }}</QtermFormMessage>
              </div>
            </QtermSettingsRow>

            <template v-else-if="targetKind === TargetKind.TargetWebDAV">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-webdav-url"
                :label="t('settings.backup.config.webdavUrl')"
                data-backup-webdav-url-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-webdav-url"
                    v-model="webdavUrl"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.webdavUrlPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.webdavUrl)"
                    data-backup-webdav-url
                  />
                  <div
                    v-if="webdavUrlIsHttp"
                    class="mx-3.5 mt-3.5 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                    role="alert"
                    data-backup-config-http-warning
                  >
                    <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                    <p class="m-0">{{ t('settings.backup.config.httpWarning') }}</p>
                  </div>
                  <QtermFormMessage v-if="fieldErrors.webdavUrl" variant="error">{{
                    fieldErrors.webdavUrl
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-webdav-username"
                :label="t('settings.backup.config.webdavUsername')"
                data-backup-webdav-username-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-webdav-username"
                    v-model="webdavUsername"
                    class="w-full"
                    autocomplete="username"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.webdavUsernamePlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.webdavUsername)"
                    data-backup-webdav-username
                  />
                  <QtermFormMessage v-if="fieldErrors.webdavUsername" variant="error">{{
                    fieldErrors.webdavUsername
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-webdav-password"
                :label="t('settings.backup.config.webdavPassword')"
                data-backup-webdav-password-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-webdav-password"
                    v-model="webdavPassword"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="webdavPasswordPlaceholder"
                    :invalid="Boolean(fieldErrors.webdavPassword)"
                    data-backup-webdav-password
                  />
                  <p class="m-0 text-xs leading-5 text-qt-muted" data-backup-password-hint>
                    {{
                      canReusePassword
                        ? t('settings.backup.config.webdavPasswordHint')
                        : t('settings.backup.config.webdavPasswordHintNew')
                    }}
                  </p>
                  <QtermFormMessage v-if="fieldErrors.webdavPassword" variant="error">{{
                    fieldErrors.webdavPassword
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetS3">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-s3-endpoint"
                :label="t('settings.backup.config.s3Endpoint')"
                :description="t('settings.backup.config.s3EndpointHint')"
                data-backup-s3-endpoint-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-s3-endpoint"
                    v-model="s3Endpoint"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.s3EndpointPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.s3Endpoint)"
                    data-backup-s3-endpoint
                  />
                  <div
                    v-if="s3EndpointIsHttp"
                    class="mx-3.5 mt-3.5 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                    role="alert"
                    data-backup-config-s3-http-warning
                  >
                    <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                    <p class="m-0">{{ t('settings.backup.config.s3HttpWarning') }}</p>
                  </div>
                  <QtermFormMessage v-if="fieldErrors.s3Endpoint" variant="error">{{
                    fieldErrors.s3Endpoint
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-s3-region"
                :label="t('settings.backup.config.s3Region')"
                data-backup-s3-region-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-s3-region"
                    v-model="s3Region"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.s3RegionPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.s3Region)"
                    data-backup-s3-region
                  />
                  <QtermFormMessage v-if="fieldErrors.s3Region" variant="error">{{
                    fieldErrors.s3Region
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-s3-bucket"
                :label="t('settings.backup.config.s3Bucket')"
                :description="t('settings.backup.config.s3BucketHint')"
                data-backup-s3-bucket-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-s3-bucket"
                    v-model="s3Bucket"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.s3BucketPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.s3Bucket)"
                    data-backup-s3-bucket
                  />
                  <QtermFormMessage v-if="fieldErrors.s3Bucket" variant="error">{{
                    fieldErrors.s3Bucket
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-s3-prefix"
                :label="t('settings.backup.config.s3Prefix')"
                :description="t('settings.backup.config.s3PrefixHint')"
                data-backup-s3-prefix-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-s3-prefix"
                    v-model="s3Prefix"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.s3PrefixPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.s3Prefix)"
                    data-backup-s3-prefix
                  />
                  <QtermFormMessage v-if="fieldErrors.s3Prefix" variant="error">{{
                    fieldErrors.s3Prefix
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-s3-access-key-id"
                :label="t('settings.backup.config.s3AccessKeyId')"
                data-backup-s3-access-key-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-s3-access-key-id"
                    v-model="s3AccessKeyId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.s3AccessKeyIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.s3AccessKeyId)"
                    data-backup-s3-access-key-id
                  />
                  <QtermFormMessage v-if="fieldErrors.s3AccessKeyId" variant="error">{{
                    fieldErrors.s3AccessKeyId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-s3-secret-key"
                :label="t('settings.backup.config.s3SecretAccessKey')"
                data-backup-s3-secret-key-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-s3-secret-key"
                    v-model="s3SecretAccessKey"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="s3SecretAccessKeyPlaceholder"
                    :invalid="Boolean(fieldErrors.s3SecretAccessKey)"
                    data-backup-s3-secret-key
                  />
                  <p class="m-0 text-xs leading-5 text-qt-muted" data-backup-s3-secret-hint>
                    {{
                      canReuseS3Secret
                        ? t('settings.backup.config.s3SecretAccessKeyHint')
                        : t('settings.backup.config.s3SecretAccessKeyHintNew')
                    }}
                  </p>
                  <QtermFormMessage v-if="fieldErrors.s3SecretAccessKey" variant="error">{{
                    fieldErrors.s3SecretAccessKey
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                :label="t('settings.backup.config.s3VirtualHost')"
                :description="t('settings.backup.config.s3VirtualHostHint')"
                data-backup-s3-virtual-host-row
              >
                <QtermSwitch
                  id="backup-s3-virtual-host"
                  :model-value="s3VirtualHost"
                  :disabled="formDisabled"
                  :aria-label="t('settings.backup.config.s3VirtualHost')"
                  data-backup-s3-virtual-host
                  @update:model-value="(value) => (s3VirtualHost = value === true)"
                />
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetOneDrive">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-onedrive-client-id"
                :label="t('settings.backup.config.oneDriveClientId')"
                :description="t('settings.backup.config.oneDriveClientIdHint')"
                data-backup-onedrive-client-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-onedrive-client-id"
                    v-model="oneDriveClientId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.oneDriveClientIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.oneDriveClientId)"
                    data-backup-onedrive-client-id
                  />
                  <QtermFormMessage v-if="fieldErrors.oneDriveClientId" variant="error">{{
                    fieldErrors.oneDriveClientId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-onedrive-namespace"
                :label="t('settings.backup.config.oneDriveNamespace')"
                :description="t('settings.backup.config.oneDriveNamespaceHint')"
                data-backup-onedrive-namespace-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-onedrive-namespace"
                    v-model="oneDriveNamespace"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.oneDriveNamespacePlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.oneDriveNamespace)"
                    data-backup-onedrive-namespace
                  />
                  <QtermFormMessage v-if="fieldErrors.oneDriveNamespace" variant="error">{{
                    fieldErrors.oneDriveNamespace
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                :label="t('settings.backup.config.oneDriveAuth')"
                :description="t('settings.backup.config.oneDriveAuthHint')"
                data-backup-onedrive-auth-row
              >
                <div class="flex min-w-0 flex-col gap-2">
                  <div class="flex flex-wrap items-center gap-2">
                    <span
                      v-if="oneDriveAuthorized"
                      class="inline-flex items-center gap-1 rounded-full border border-solid border-qt-success/40 bg-qt-success/10 px-2 py-0.5 text-xs font-medium text-qt-success"
                      data-backup-onedrive-authorized
                    >
                      <ShieldCheck class="size-3 shrink-0" aria-hidden="true" />
                      {{ t('settings.backup.config.oneDriveAuthConnected') }}
                    </span>
                    <QtermButton
                      type="button"
                      variant="outline"
                      size="sm"
                      :disabled="formDisabled || oneDriveAuthStarting"
                      data-backup-onedrive-connect
                      @click="startOneDriveAuth"
                    >
                      <Loader2 v-if="oneDriveAuthStarting" class="size-3.5 animate-spin" aria-hidden="true" />
                      <Cloud v-else class="size-3.5" aria-hidden="true" />
                      {{ oneDriveAuthStarting ? t('settings.backup.oneDriveAuth.starting') : oneDriveConnectLabel }}
                    </QtermButton>
                  </div>
                  <QtermFormMessage v-if="oneDriveAuthError" variant="error" data-backup-onedrive-auth-error>{{
                    oneDriveAuthError
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetGitHubGist">
              <div
                class="mx-3.5 mt-3.5 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                role="note"
                data-backup-limited-target-recommendation
              >
                <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                <p class="m-0">{{ t('settings.backup.config.gistGiteeRecommendation') }}</p>
              </div>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-github-gist-id"
                :label="t('settings.backup.config.gitHubGistId')"
                :description="t('settings.backup.config.gitHubGistIdHint')"
                data-backup-github-gist-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-github-gist-id"
                    v-model="gitHubGistId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.gitHubGistIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.gitHubGistId)"
                    data-backup-github-gist-id
                  />
                  <QtermFormMessage v-if="fieldErrors.gitHubGistId" variant="error">{{
                    fieldErrors.gitHubGistId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-github-token"
                :label="t('settings.backup.config.gitHubToken')"
                :description="t('settings.backup.config.gitHubTokenHint')"
                data-backup-github-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-github-token"
                    v-model="gitHubToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="
                      canReuseGitHubToken
                        ? t('settings.backup.config.gitHubTokenKeptPlaceholder')
                        : t('settings.backup.config.gitHubTokenPlaceholder')
                    "
                    :invalid="Boolean(fieldErrors.gitHubToken)"
                    data-backup-github-token
                  />
                  <p class="m-0 text-xs leading-5 text-qt-muted" data-backup-github-gist-limit-hint>
                    {{ t('settings.backup.config.gitHubGistLimitHint') }}
                  </p>
                  <QtermFormMessage v-if="fieldErrors.gitHubToken" variant="error">{{
                    fieldErrors.gitHubToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetGiteeSnippet">
              <div
                class="mx-3.5 mt-3.5 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                role="note"
                data-backup-limited-target-recommendation
              >
                <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                <p class="m-0">{{ t('settings.backup.config.gistGiteeRecommendation') }}</p>
              </div>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-gitee-snippet-id"
                :label="t('settings.backup.config.giteeSnippetId')"
                :description="t('settings.backup.config.giteeSnippetIdHint')"
                data-backup-gitee-snippet-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-gitee-snippet-id"
                    v-model="giteeSnippetId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.giteeSnippetIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.giteeSnippetId)"
                    data-backup-gitee-snippet-id
                  />
                  <QtermFormMessage v-if="fieldErrors.giteeSnippetId" variant="error">{{
                    fieldErrors.giteeSnippetId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-gitee-token"
                :label="t('settings.backup.config.giteeToken')"
                :description="t('settings.backup.config.giteeTokenHint')"
                data-backup-gitee-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-gitee-token"
                    v-model="giteeToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="
                      canReuseGiteeToken
                        ? t('settings.backup.config.giteeTokenKeptPlaceholder')
                        : t('settings.backup.config.giteeTokenPlaceholder')
                    "
                    :invalid="Boolean(fieldErrors.giteeToken)"
                    data-backup-gitee-token
                  />
                  <p class="m-0 text-xs leading-5 text-qt-muted" data-backup-gitee-snippet-limit-hint>
                    {{ t('settings.backup.config.giteeSnippetLimitHint') }}
                  </p>
                  <QtermFormMessage v-if="fieldErrors.giteeToken" variant="error">{{
                    fieldErrors.giteeToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetGoogleDrive">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-google-drive-client-id"
                :label="t('settings.backup.config.googleDriveClientId')"
                :description="t('settings.backup.config.googleDriveClientIdHint')"
                data-backup-google-drive-client-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-google-drive-client-id"
                    v-model="googleDriveClientId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.googleDriveClientIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.googleDriveClientId)"
                    data-backup-google-drive-client-id
                  />
                  <QtermFormMessage v-if="fieldErrors.googleDriveClientId" variant="error">{{
                    fieldErrors.googleDriveClientId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-google-drive-client-secret"
                :label="t('settings.backup.config.googleDriveClientSecret')"
                :description="t('settings.backup.config.googleDriveClientSecretHint')"
                data-backup-google-drive-client-secret-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-google-drive-client-secret"
                    v-model="googleDriveClientSecret"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="googleDriveSecretPlaceholder"
                    :invalid="Boolean(fieldErrors.googleDriveClientSecret)"
                    data-backup-google-drive-client-secret
                  />
                  <p
                    v-if="canReuseGoogleDriveCredential"
                    class="m-0 flex items-start gap-1.5 text-xs leading-5 text-qt-success"
                    data-backup-google-drive-credential-kept-hint
                  >
                    <ShieldCheck class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ t('settings.backup.config.googleDriveCredentialKeptHint') }}</span>
                  </p>
                  <QtermFormMessage v-if="fieldErrors.googleDriveClientSecret" variant="error">{{
                    fieldErrors.googleDriveClientSecret
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-google-drive-refresh-token"
                :label="t('settings.backup.config.googleDriveRefreshToken')"
                :description="t('settings.backup.config.googleDriveRefreshTokenHint')"
                data-backup-google-drive-refresh-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-google-drive-refresh-token"
                    v-model="googleDriveRefreshToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="googleDriveRefreshPlaceholder"
                    :invalid="Boolean(fieldErrors.googleDriveRefreshToken)"
                    data-backup-google-drive-refresh-token
                  />
                  <QtermFormMessage v-if="fieldErrors.googleDriveRefreshToken" variant="error">{{
                    fieldErrors.googleDriveRefreshToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-google-drive-access-token"
                :label="t('settings.backup.config.googleDriveAccessToken')"
                :description="t('settings.backup.config.googleDriveAccessTokenHint')"
                data-backup-google-drive-access-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-google-drive-access-token"
                    v-model="googleDriveAccessToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="googleDriveAccessPlaceholder"
                    :invalid="Boolean(fieldErrors.googleDriveAccessToken)"
                    data-backup-google-drive-access-token
                  />
                  <QtermFormMessage v-if="fieldErrors.googleDriveAccessToken" variant="error">{{
                    fieldErrors.googleDriveAccessToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-google-drive-root"
                :label="t('settings.backup.config.googleDriveRoot')"
                :description="t('settings.backup.config.googleDriveRootHint')"
                data-backup-google-drive-root-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-google-drive-root"
                    v-model="googleDriveRoot"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.googleDriveRootPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.googleDriveRoot)"
                    data-backup-google-drive-root
                  />
                  <QtermFormMessage v-if="fieldErrors.googleDriveRoot" variant="error">{{
                    fieldErrors.googleDriveRoot
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetAliyunDrive">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-aliyun-drive-client-id"
                :label="t('settings.backup.config.aliyunDriveClientId')"
                :description="t('settings.backup.config.aliyunDriveClientIdHint')"
                data-backup-aliyun-drive-client-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-aliyun-drive-client-id"
                    v-model="aliyunDriveClientId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.aliyunDriveClientIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.aliyunDriveClientId)"
                    data-backup-aliyun-drive-client-id
                  />
                  <QtermFormMessage v-if="fieldErrors.aliyunDriveClientId" variant="error">{{
                    fieldErrors.aliyunDriveClientId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-aliyun-drive-client-secret"
                :label="t('settings.backup.config.aliyunDriveClientSecret')"
                :description="t('settings.backup.config.aliyunDriveClientSecretHint')"
                data-backup-aliyun-drive-client-secret-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-aliyun-drive-client-secret"
                    v-model="aliyunDriveClientSecret"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="aliyunDriveSecretPlaceholder"
                    :invalid="Boolean(fieldErrors.aliyunDriveClientSecret)"
                    data-backup-aliyun-drive-client-secret
                  />
                  <p
                    v-if="canReuseAliyunDriveCredential"
                    class="m-0 flex items-start gap-1.5 text-xs leading-5 text-qt-success"
                    data-backup-aliyun-drive-credential-kept-hint
                  >
                    <ShieldCheck class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ t('settings.backup.config.aliyunDriveCredentialKeptHint') }}</span>
                  </p>
                  <QtermFormMessage v-if="fieldErrors.aliyunDriveClientSecret" variant="error">{{
                    fieldErrors.aliyunDriveClientSecret
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-aliyun-drive-refresh-token"
                :label="t('settings.backup.config.aliyunDriveRefreshToken')"
                :description="t('settings.backup.config.aliyunDriveRefreshTokenHint')"
                data-backup-aliyun-drive-refresh-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-aliyun-drive-refresh-token"
                    v-model="aliyunDriveRefreshToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="aliyunDriveRefreshPlaceholder"
                    :invalid="Boolean(fieldErrors.aliyunDriveRefreshToken)"
                    data-backup-aliyun-drive-refresh-token
                  />
                  <QtermFormMessage v-if="fieldErrors.aliyunDriveRefreshToken" variant="error">{{
                    fieldErrors.aliyunDriveRefreshToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-aliyun-drive-access-token"
                :label="t('settings.backup.config.aliyunDriveAccessToken')"
                :description="t('settings.backup.config.aliyunDriveAccessTokenHint')"
                data-backup-aliyun-drive-access-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-aliyun-drive-access-token"
                    v-model="aliyunDriveAccessToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="aliyunDriveAccessPlaceholder"
                    :invalid="Boolean(fieldErrors.aliyunDriveAccessToken)"
                    data-backup-aliyun-drive-access-token
                  />
                  <QtermFormMessage v-if="fieldErrors.aliyunDriveAccessToken" variant="error">{{
                    fieldErrors.aliyunDriveAccessToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-aliyun-drive-root"
                :label="t('settings.backup.config.aliyunDriveRoot')"
                :description="t('settings.backup.config.aliyunDriveRootHint')"
                data-backup-aliyun-drive-root-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-aliyun-drive-root"
                    v-model="aliyunDriveRoot"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.aliyunDriveRootPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.aliyunDriveRoot)"
                    data-backup-aliyun-drive-root
                  />
                  <QtermFormMessage v-if="fieldErrors.aliyunDriveRoot" variant="error">{{
                    fieldErrors.aliyunDriveRoot
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-aliyun-drive-type"
                :label="t('settings.backup.config.aliyunDriveType')"
                :description="t('settings.backup.config.aliyunDriveTypeHint')"
                data-backup-aliyun-drive-type-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSelect
                    :model-value="aliyunDriveType"
                    :disabled="formDisabled"
                    @update:model-value="(value) => (aliyunDriveType = normalizeAliyunDriveType(String(value ?? '')))"
                  >
                    <QtermSelectTrigger
                      id="backup-aliyun-drive-type"
                      class="w-full"
                      :aria-label="t('settings.backup.config.aliyunDriveType')"
                      :aria-invalid="Boolean(fieldErrors.aliyunDriveType)"
                      data-backup-aliyun-drive-type
                    >
                      <SelectValue />
                    </QtermSelectTrigger>
                    <SelectContent position="popper">
                      <QtermSelectItem value="default">{{
                        t('settings.backup.config.aliyunDriveTypeDefault')
                      }}</QtermSelectItem>
                      <QtermSelectItem value="resource">{{
                        t('settings.backup.config.aliyunDriveTypeResource')
                      }}</QtermSelectItem>
                      <QtermSelectItem value="backup">{{
                        t('settings.backup.config.aliyunDriveTypeBackup')
                      }}</QtermSelectItem>
                    </SelectContent>
                  </QtermSelect>
                  <QtermFormMessage v-if="fieldErrors.aliyunDriveType" variant="error">{{
                    fieldErrors.aliyunDriveType
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetDropbox">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-dropbox-client-id"
                :label="t('settings.backup.config.dropboxClientId')"
                :description="t('settings.backup.config.dropboxCredentialHint')"
                data-backup-dropbox-client-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-dropbox-client-id"
                    v-model="dropboxClientId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.dropboxClientIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.dropboxClientId)"
                    data-backup-dropbox-client-id
                  />
                  <QtermFormMessage v-if="fieldErrors.dropboxClientId" variant="error">{{
                    fieldErrors.dropboxClientId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-dropbox-client-secret"
                :label="t('settings.backup.config.dropboxClientSecret')"
                data-backup-dropbox-client-secret-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-dropbox-client-secret"
                    v-model="dropboxClientSecret"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="dropboxSecretPlaceholder"
                    :invalid="Boolean(fieldErrors.dropboxClientSecret)"
                    data-backup-dropbox-client-secret
                  />
                  <QtermFormMessage v-if="fieldErrors.dropboxClientSecret" variant="error">{{
                    fieldErrors.dropboxClientSecret
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-dropbox-refresh-token"
                :label="t('settings.backup.config.dropboxRefreshToken')"
                data-backup-dropbox-refresh-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-dropbox-refresh-token"
                    v-model="dropboxRefreshToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="dropboxRefreshPlaceholder"
                    :invalid="Boolean(fieldErrors.dropboxRefreshToken)"
                    data-backup-dropbox-refresh-token
                  />
                  <QtermFormMessage v-if="fieldErrors.dropboxRefreshToken" variant="error">{{
                    fieldErrors.dropboxRefreshToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-dropbox-access-token"
                :label="t('settings.backup.config.dropboxAccessToken')"
                data-backup-dropbox-access-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-dropbox-access-token"
                    v-model="dropboxAccessToken"
                    autocomplete="new-password"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.dropboxAccessTokenPlaceholder')"
                    :invalid="Boolean(fieldErrors.dropboxAccessToken)"
                    data-backup-dropbox-access-token
                  />
                  <QtermFormMessage v-if="fieldErrors.dropboxAccessToken" variant="error">{{
                    fieldErrors.dropboxAccessToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                layout="stacked"
                for-id="backup-dropbox-root"
                :label="t('settings.backup.config.dropboxRoot')"
                data-backup-dropbox-root-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-dropbox-root"
                    v-model="dropboxRoot"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.dropboxRootPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.dropboxRoot)"
                    data-backup-dropbox-root
                  />
                  <QtermFormMessage v-if="fieldErrors.dropboxRoot" variant="error">{{
                    fieldErrors.dropboxRoot
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetPan123">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-pan123-client-id"
                :label="t('settings.backup.config.pan123ClientId')"
                :description="t('settings.backup.config.pan123CredentialHint')"
                data-backup-pan123-client-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-pan123-client-id"
                    v-model="pan123ClientId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.pan123ClientIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.pan123ClientId)"
                    data-backup-pan123-client-id
                  />
                  <QtermFormMessage v-if="fieldErrors.pan123ClientId" variant="error">{{
                    fieldErrors.pan123ClientId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-pan123-client-secret"
                :label="t('settings.backup.config.pan123ClientSecret')"
                data-backup-pan123-client-secret-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-pan123-client-secret"
                    v-model="pan123ClientSecret"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="pan123SecretPlaceholder"
                    :aria-invalid="Boolean(fieldErrors.pan123ClientSecret)"
                    data-backup-pan123-client-secret
                  />
                  <QtermFormMessage v-if="fieldErrors.pan123ClientSecret" variant="error">{{
                    fieldErrors.pan123ClientSecret
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-pan123-root"
                :label="t('settings.backup.config.pan123Root')"
                data-backup-pan123-root-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-pan123-root"
                    v-model="pan123Root"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.pan123RootPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.pan123Root)"
                    data-backup-pan123-root
                  />
                  <QtermFormMessage v-if="fieldErrors.pan123Root" variant="error">{{
                    fieldErrors.pan123Root
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetYandexDisk">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-yandex-disk-client-id"
                :label="t('settings.backup.config.yandexDiskClientId')"
                :description="t('settings.backup.config.yandexDiskCredentialHint')"
                data-backup-yandex-disk-client-id-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-yandex-disk-client-id"
                    v-model="yandexDiskClientId"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.yandexDiskClientIdPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.yandexDiskClientId)"
                    data-backup-yandex-disk-client-id
                  />
                  <QtermFormMessage v-if="fieldErrors.yandexDiskClientId" variant="error">{{
                    fieldErrors.yandexDiskClientId
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-yandex-disk-client-secret"
                :label="t('settings.backup.config.yandexDiskClientSecret')"
                data-backup-yandex-disk-client-secret-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-yandex-disk-client-secret"
                    v-model="yandexDiskClientSecret"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="yandexDiskSecretPlaceholder"
                    :aria-invalid="Boolean(fieldErrors.yandexDiskClientSecret)"
                    data-backup-yandex-disk-client-secret
                  />
                  <QtermFormMessage v-if="fieldErrors.yandexDiskClientSecret" variant="error">{{
                    fieldErrors.yandexDiskClientSecret
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-yandex-disk-refresh-token"
                :label="t('settings.backup.config.yandexDiskRefreshToken')"
                data-backup-yandex-disk-refresh-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-yandex-disk-refresh-token"
                    v-model="yandexDiskRefreshToken"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="yandexDiskRefreshPlaceholder"
                    :aria-invalid="Boolean(fieldErrors.yandexDiskRefreshToken)"
                    data-backup-yandex-disk-refresh-token
                  />
                  <QtermFormMessage v-if="fieldErrors.yandexDiskRefreshToken" variant="error">{{
                    fieldErrors.yandexDiskRefreshToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                for-id="backup-yandex-disk-app-folder"
                :label="t('settings.backup.config.yandexDiskAppFolder')"
                :description="t('settings.backup.config.yandexDiskAppFolderHint')"
                data-backup-yandex-disk-app-folder-row
              >
                <QtermSwitch
                  id="backup-yandex-disk-app-folder"
                  v-model="yandexDiskAppFolder"
                  :disabled="formDisabled"
                  data-backup-yandex-disk-app-folder
                />
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-yandex-disk-access-token"
                :label="t('settings.backup.config.yandexDiskAccessToken')"
                data-backup-yandex-disk-access-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-yandex-disk-access-token"
                    v-model="yandexDiskAccessToken"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="yandexDiskAccessPlaceholder"
                    :aria-invalid="Boolean(fieldErrors.yandexDiskAccessToken)"
                    data-backup-yandex-disk-access-token
                  />
                  <QtermFormMessage v-if="fieldErrors.yandexDiskAccessToken" variant="error">{{
                    fieldErrors.yandexDiskAccessToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-yandex-disk-root"
                :label="t('settings.backup.config.yandexDiskRoot')"
                data-backup-yandex-disk-root-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-yandex-disk-root"
                    v-model="yandexDiskRoot"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.yandexDiskRootPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.yandexDiskRoot)"
                    data-backup-yandex-disk-root
                  />
                  <QtermFormMessage v-if="fieldErrors.yandexDiskRoot" variant="error">{{
                    fieldErrors.yandexDiskRoot
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <template v-else-if="targetKind === TargetKind.TargetGitRepo">
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-git-repo-url"
                :label="t('settings.backup.config.gitRepoUrl')"
                :description="t('settings.backup.config.targetGitRepoDescription')"
                data-backup-git-repo-url-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-git-repo-url"
                    v-model="gitRepoUrl"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.gitRepoUrlPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.gitRepoUrl)"
                    data-backup-git-repo-url
                  />
                  <QtermFormMessage v-if="fieldErrors.gitRepoUrl" variant="error">{{
                    fieldErrors.gitRepoUrl
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-git-repo-branch"
                :label="t('settings.backup.config.gitRepoBranch')"
                data-backup-git-repo-branch-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-git-repo-branch"
                    v-model="gitRepoBranch"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.gitRepoBranchPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.gitRepoBranch)"
                    data-backup-git-repo-branch
                  />
                  <QtermFormMessage v-if="fieldErrors.gitRepoBranch" variant="error">{{
                    fieldErrors.gitRepoBranch
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-git-repo-username"
                :label="t('settings.backup.config.gitRepoUsername')"
                data-backup-git-repo-username-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-git-repo-username"
                    v-model="gitRepoUsername"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.gitRepoUsernamePlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.gitRepoUsername)"
                    data-backup-git-repo-username
                  />
                  <QtermFormMessage v-if="fieldErrors.gitRepoUsername" variant="error">{{
                    fieldErrors.gitRepoUsername
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-git-repo-token"
                :label="t('settings.backup.config.gitRepoToken')"
                data-backup-git-repo-token-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermSecretInput
                    id="backup-git-repo-token"
                    v-model="gitRepoToken"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="gitRepoTokenPlaceholder"
                    :aria-invalid="Boolean(fieldErrors.gitRepoToken)"
                    data-backup-git-repo-token
                  />
                  <QtermFormMessage v-if="fieldErrors.gitRepoToken" variant="error">{{
                    fieldErrors.gitRepoToken
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
              <QtermSettingsRow
                layout="stacked"
                for-id="backup-git-repo-root"
                :label="t('settings.backup.config.gitRepoRoot')"
                data-backup-git-repo-root-row
              >
                <div class="flex min-w-0 flex-col gap-1.5">
                  <QtermInput
                    id="backup-git-repo-root"
                    v-model="gitRepoRoot"
                    class="w-full"
                    autocomplete="off"
                    :disabled="formDisabled"
                    :placeholder="t('settings.backup.config.gitRepoRootPlaceholder')"
                    :aria-invalid="Boolean(fieldErrors.gitRepoRoot)"
                    data-backup-git-repo-root
                  />
                  <QtermFormMessage v-if="fieldErrors.gitRepoRoot" variant="error">{{
                    fieldErrors.gitRepoRoot
                  }}</QtermFormMessage>
                </div>
              </QtermSettingsRow>
            </template>

            <QtermSettingsRow
              layout="stacked"
              for-id="backup-device-name"
              :label="t('settings.backup.config.deviceName')"
              :description="t('settings.backup.config.deviceNameHint')"
              data-backup-device-name-row
            >
              <div class="flex min-w-0 flex-col gap-1.5">
                <QtermInput
                  id="backup-device-name"
                  v-model="deviceName"
                  class="w-full"
                  autocomplete="off"
                  :disabled="formDisabled"
                  :placeholder="t('settings.backup.config.deviceNamePlaceholder')"
                  :aria-invalid="Boolean(fieldErrors.deviceName)"
                  data-backup-device-name
                />
                <QtermFormMessage v-if="fieldErrors.deviceName" variant="error" data-backup-device-name-error>{{
                  fieldErrors.deviceName
                }}</QtermFormMessage>
              </div>
            </QtermSettingsRow>

            <div class="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3" data-backup-storage-footer>
              <QtermFormMessage v-if="storageSuccess && !storageError" variant="success" class="min-w-0 grow">
                {{ storageSuccess }}
              </QtermFormMessage>

              <div class="ml-auto flex min-w-0 flex-wrap items-center gap-2">
                <template v-if="!status.hasUrk">
                  <QtermButton
                    variant="outline"
                    type="button"
                    :disabled="busy"
                    data-backup-recover-existing
                    @click="openRecoverTakeover"
                  >
                    <KeyRound class="size-4" aria-hidden="true" />
                    {{ t('settings.backup.config.recoverExisting') }}
                  </QtermButton>
                  <span class="min-w-0 max-w-full text-xs leading-5 text-qt-muted sm:max-w-xs">
                    {{ t('settings.backup.config.recoverExistingHint') }}
                  </span>
                </template>
                <QtermButton
                  type="button"
                  class="ml-auto"
                  :disabled="busy"
                  data-backup-save
                  data-backup-save-storage
                  @click="saveStorageConfig"
                >
                  <Loader2 v-if="saving" class="size-4 animate-spin" aria-hidden="true" />
                  {{ saving ? t('settings.backup.config.saving') : t('settings.backup.config.saveStorage') }}
                </QtermButton>
              </div>

              <QtermFormMessage v-if="storageError" variant="error" class="basis-full" data-backup-storage-error>{{
                storageError
              }}</QtermFormMessage>
            </div>
          </fieldset>
        </component>

        <component
          :is="panelComponent"
          v-bind="props.section ? { value: 'backup', forceMount: true } : {}"
          class="mt-0 flex min-w-0 flex-col gap-4 data-[state=inactive]:hidden"
        >
          <section class="flex flex-col gap-3" data-backup-status>
            <QtermSettingsSectionHeader
              :label="t('settings.backup.status.title')"
              :description="t('settings.backup.status.description')"
            />
            <div
              class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-4 py-4 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
            >
              <div class="flex flex-wrap items-start justify-between gap-3">
                <div class="min-w-0 grow">
                  <div class="flex flex-wrap items-center gap-2">
                    <span
                      class="inline-flex items-center gap-1 rounded-full border border-solid px-2 py-0.5 text-xs font-medium"
                      :class="
                        isConfigured
                          ? 'border-qt-success/40 bg-qt-success/10 text-qt-success'
                          : 'border-qt-border bg-qt-subtle text-qt-muted'
                      "
                      data-backup-configured-badge
                    >
                      <ShieldCheck v-if="isConfigured" class="size-3" aria-hidden="true" />
                      <CircleAlert v-else class="size-3" aria-hidden="true" />
                      {{
                        isConfigured
                          ? t('settings.backup.status.configured')
                          : t('settings.backup.status.notConfigured')
                      }}
                    </span>
                    <span
                      v-if="isConfigured"
                      class="inline-flex items-center rounded-full border border-solid px-2 py-0.5 text-xs font-medium"
                      :class="
                        backupEnabled
                          ? 'border-qt-success/40 bg-qt-success/10 text-qt-success'
                          : 'border-qt-border bg-qt-subtle text-qt-muted'
                      "
                      data-backup-enabled-badge
                    >
                      {{ backupEnabled ? t('settings.backup.status.enabled') : t('settings.backup.status.disabled') }}
                    </span>
                    <span
                      v-if="isConfigured && targetKindLabel"
                      class="inline-flex items-center gap-1 rounded-full border border-solid border-qt-border px-2 py-0.5 text-xs text-qt-muted"
                    >
                      <CloudUpload
                        v-if="status.targetKind === TargetKind.TargetWebDAV"
                        class="size-3"
                        aria-hidden="true"
                      />
                      <Server v-else-if="status.targetKind === TargetKind.TargetS3" class="size-3" aria-hidden="true" />
                      <Cloud
                        v-else-if="status.targetKind === TargetKind.TargetOneDrive"
                        class="size-3"
                        aria-hidden="true"
                      />
                      <GitBranch
                        v-else-if="status.targetKind === TargetKind.TargetGitHubGist"
                        class="size-3"
                        aria-hidden="true"
                      />
                      <Code2
                        v-else-if="status.targetKind === TargetKind.TargetGiteeSnippet"
                        class="size-3"
                        aria-hidden="true"
                      />
                      <CloudCog
                        v-else-if="status.targetKind === TargetKind.TargetGoogleDrive"
                        class="size-3"
                        aria-hidden="true"
                      />
                      <HardDrive
                        v-else-if="status.targetKind === TargetKind.TargetAliyunDrive"
                        class="size-3"
                        aria-hidden="true"
                      />
                      <HardDriveDownload v-else class="size-3" aria-hidden="true" />
                      {{ targetKindLabel }}
                    </span>
                  </div>
                  <p
                    v-if="isConfigured"
                    class="mt-1.5 break-all font-mono text-xs leading-5 text-qt-text"
                    data-backup-target-summary
                  >
                    {{ targetSummary }}
                  </p>
                  <p v-else class="mt-1.5 text-xs leading-5 text-qt-muted" data-backup-not-configured-hint>
                    {{ t('settings.backup.status.notConfiguredHint') }}
                  </p>
                </div>

                <div class="flex shrink-0 flex-wrap items-center justify-end gap-2">
                  <div class="flex items-center gap-2" data-backup-enabled-row>
                    <span class="text-xs leading-5 text-qt-muted">{{ t('settings.backup.config.enabled') }}</span>
                    <QtermSwitch
                      id="backup-enabled"
                      :model-value="backupEnabled"
                      :disabled="formDisabled"
                      :aria-label="t('settings.backup.config.enabled')"
                      data-backup-enabled
                      @update:model-value="(value) => onBackupEnabledChange(value === true)"
                    />
                  </div>
                  <QtermButton
                    v-if="hasAnySnapshots"
                    variant="outline"
                    type="button"
                    size="sm"
                    data-backup-restore-entry
                    @click="scrollToSnapshots"
                  >
                    <ArchiveRestore class="size-4" aria-hidden="true" />
                    {{ t('settings.backup.status.restoreEntry') }}
                  </QtermButton>
                  <QtermButton
                    v-if="backupEnabled"
                    type="button"
                    size="sm"
                    :disabled="busy || !canRunBackup"
                    :title="runBackupHint"
                    data-backup-run
                    @click="runBackupNow"
                  >
                    <Loader2 v-if="running" class="size-4 animate-spin" aria-hidden="true" />
                    <DatabaseBackup v-else class="size-4" aria-hidden="true" />
                    {{ runButtonLabel }}
                  </QtermButton>
                </div>
              </div>

              <p v-if="!backupEnabled" class="m-0 text-xs leading-5 text-qt-muted" data-backup-disabled-hint>
                {{ t('settings.backup.config.disabledHint') }}
              </p>
              <p
                v-else-if="pendingBackupEnable"
                class="m-0 text-xs leading-5 text-qt-warning"
                data-backup-pending-enable-hint
              >
                {{ t('settings.backup.config.pendingEnableHint') }}
              </p>

              <dl
                v-if="backupEnabled && isConfigured"
                class="m-0 grid gap-x-6 gap-y-2 text-xs sm:grid-cols-2"
                data-backup-status-details
              >
                <div class="min-w-0">
                  <dt class="text-qt-muted">{{ t('settings.backup.status.lastSuccess') }}</dt>
                  <dd class="m-0 mt-0.5 text-qt-text" data-backup-last-success>
                    {{ formatTimestamp(status.lastSuccessAt) }}
                  </dd>
                </div>
                <div class="min-w-0">
                  <dt class="text-qt-muted">{{ t('settings.backup.status.lastAttempt') }}</dt>
                  <dd class="m-0 mt-0.5 text-qt-text" data-backup-last-attempt>
                    {{ formatTimestamp(status.lastAttemptAt) }}
                  </dd>
                </div>
                <div class="min-w-0">
                  <dt class="text-qt-muted">{{ t('settings.backup.status.modeLabel') }}</dt>
                  <dd class="m-0 mt-0.5 text-qt-text" data-backup-mode-label>{{ statusModeLabel }}</dd>
                </div>
                <div class="min-w-0">
                  <dt class="text-qt-muted">{{ t('settings.backup.status.retentionLabel') }}</dt>
                  <dd class="m-0 mt-0.5 text-qt-text" data-backup-retention>{{ statusRetentionText }}</dd>
                </div>
              </dl>

              <div
                v-if="showRotationBanner"
                class="flex flex-col gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                role="alert"
                data-backup-key-rotation-banner
              >
                <div class="flex items-start gap-2">
                  <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                  <p class="m-0" data-backup-key-rotation-message>{{ rotationPendingMessage }}</p>
                </div>
                <p
                  v-if="rotationResumeError"
                  class="m-0 text-qt-danger"
                  role="alert"
                  data-backup-key-rotation-resume-error
                >
                  {{ rotationResumeError }}
                </p>
                <div class="flex items-center gap-2">
                  <QtermButton
                    type="button"
                    size="sm"
                    variant="outline"
                    :disabled="busy"
                    :aria-busy="resumingKeyOp"
                    data-backup-resume-key-operation
                    @click="resumeKeyOperation"
                  >
                    <Loader2 v-if="resumingKeyOp" class="size-4 animate-spin" aria-hidden="true" />
                    <RotateCw v-else class="size-4" aria-hidden="true" />
                    {{
                      resumingKeyOp
                        ? t('settings.backup.status.resumingKeyOperation')
                        : t('settings.backup.status.resumeKeyOperation')
                    }}
                  </QtermButton>
                </div>
              </div>

              <div
                v-if="backupEnabled && hasFailureInfo"
                class="flex items-start gap-2 rounded-lg border border-solid border-qt-danger/40 bg-qt-danger/10 px-3 py-2.5 text-xs leading-5 text-qt-danger"
                role="alert"
                data-backup-failure-info
              >
                <CircleAlert class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                <div class="min-w-0">
                  <p class="m-0 font-medium">
                    {{ t('settings.backup.status.lastError', { message: lastErrorMessage }) }}
                  </p>
                  <p
                    v-if="status.consecutiveFailures > 0"
                    class="m-0 mt-0.5"
                    data-backup-consecutive-failures
                    data-backup-failure-count
                  >
                    {{ t('settings.backup.status.consecutiveFailures', { count: status.consecutiveFailures }) }}
                  </p>
                  <p v-if="status.nextRetryAt" class="m-0 mt-0.5" data-backup-next-retry>
                    {{ t('settings.backup.status.nextRetry', { time: formatTimestamp(status.nextRetryAt) }) }}
                  </p>
                  <p
                    v-else-if="status.consecutiveFailures > 0 && !status.autoBackup"
                    class="m-0 mt-0.5"
                    data-backup-retry-disabled-hint
                  >
                    {{ t('settings.backup.status.retryDisabledHint') }}
                  </p>
                  <p v-if="status.lastErrorCode" class="m-0 mt-0.5 font-mono text-xs opacity-80">
                    {{ t('settings.backup.status.errorCode', { code: status.lastErrorCode }) }}
                  </p>
                </div>
              </div>

              <div
                v-if="backupEnabled && insecureWebdav"
                class="mx-3.5 mt-3.5 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                role="alert"
                data-backup-http-warning
              >
                <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                <p class="m-0">{{ t('settings.backup.status.httpWarning') }}</p>
              </div>

              <div
                v-if="backupEnabled && insecureS3"
                class="mx-3.5 mt-3.5 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
                role="alert"
                data-backup-s3-http-warning
              >
                <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
                <p class="m-0">{{ t('settings.backup.status.s3HttpWarning') }}</p>
              </div>

              <QtermFormMessage v-if="statusActionError" variant="error">{{ statusActionError }}</QtermFormMessage>
            </div>
          </section>

          <div
            v-if="!isConfigured"
            class="settings-card flex flex-wrap items-center justify-between gap-3 rounded-xl border border-solid border-qt-border px-4 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
            data-backup-need-storage
          >
            <p class="m-0 min-w-0 grow text-xs leading-5 text-qt-muted">
              {{ t('settings.backup.config.needStorageHint') }}
            </p>
            <QtermButton
              v-if="props.section"
              variant="outline"
              size="sm"
              type="button"
              data-backup-go-storage
              @click="goToStorage"
            >
              {{ t('settings.backup.config.goStorage') }}
            </QtermButton>
          </div>

          <section v-if="backupEnabled" class="flex flex-col gap-3" data-backup-recovery>
            <QtermSettingsSectionHeader
              class="mt-2"
              :label="t('settings.backup.config.settingsTitle')"
              :description="t('settings.backup.config.settingsDescription')"
            />

            <div
              class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
              data-backup-policy
            >
              <fieldset class="m-0 flex min-w-0 flex-col border-0 p-0" :disabled="formDisabled">
                <QtermSettingsRow layout="stacked" :label="t('settings.backup.config.mode')" data-backup-mode-row>
                  <div class="flex flex-col gap-2">
                    <div
                      class="grid gap-2 sm:grid-cols-2"
                      role="radiogroup"
                      :aria-label="t('settings.backup.config.mode')"
                    >
                      <label
                        class="flex cursor-pointer items-start gap-2 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                        :class="
                          isGiteeSnippetTarget
                            ? 'cursor-not-allowed border-qt-border opacity-60'
                            : backupMode === BackupMode.BackupModeVersioned
                              ? 'border-qt-accent bg-qt-accent/10'
                              : 'border-qt-border hover:border-qt-accent/50'
                        "
                        @click="selectMode(BackupMode.BackupModeVersioned)"
                      >
                        <input
                          v-model="backupMode"
                          type="radio"
                          name="backup-mode"
                          class="peer sr-only"
                          :value="BackupMode.BackupModeVersioned"
                          :disabled="formDisabled || isGiteeSnippetTarget"
                          data-backup-mode-versioned
                        />
                        <span class="min-w-0">
                          <span class="flex flex-wrap items-center gap-1.5 text-sm font-medium text-qt-text">
                            <History class="size-4 shrink-0" aria-hidden="true" />
                            {{ t('settings.backup.config.modeVersioned') }}
                            <span
                              class="inline-flex items-center rounded-full border border-solid border-qt-accent/40 bg-qt-accent/10 px-1.5 py-0.5 text-xs font-medium text-qt-accent"
                            >
                              {{ t('settings.backup.config.modeVersionedRecommended') }}
                            </span>
                          </span>
                          <span class="mt-0.5 block text-xs leading-5 text-qt-muted">
                            {{ t('settings.backup.config.modeVersionedDescription') }}
                          </span>
                        </span>
                      </label>
                      <label
                        class="flex cursor-pointer items-start gap-2 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                        :class="
                          backupMode === BackupMode.BackupModeLatest
                            ? 'border-qt-accent bg-qt-accent/10'
                            : 'border-qt-border hover:border-qt-accent/50'
                        "
                        @click="selectMode(BackupMode.BackupModeLatest)"
                      >
                        <input
                          v-model="backupMode"
                          type="radio"
                          name="backup-mode"
                          class="peer sr-only"
                          :value="BackupMode.BackupModeLatest"
                          :disabled="formDisabled"
                          data-backup-mode-latest
                        />
                        <span class="min-w-0">
                          <span class="flex items-center gap-1.5 text-sm font-medium text-qt-text">
                            <DatabaseBackup class="size-4 shrink-0" aria-hidden="true" />
                            {{ t('settings.backup.config.modeLatest') }}
                          </span>
                          <span class="mt-0.5 block text-xs leading-5 text-qt-muted">
                            {{ t('settings.backup.config.modeLatestDescription') }}
                          </span>
                        </span>
                      </label>
                    </div>
                    <p
                      v-if="backupMode === BackupMode.BackupModeLatest"
                      class="m-0 text-xs leading-5 text-qt-muted"
                      data-backup-mode-latest-note
                    >
                      {{ t('settings.backup.config.modeLatestNote') }}
                    </p>
                    <p
                      v-if="isGiteeSnippetTarget"
                      class="m-0 text-xs leading-5 text-qt-warning"
                      data-backup-gitee-mode-note
                    >
                      {{ t('settings.backup.config.giteeModeNote') }}
                    </p>
                  </div>
                </QtermSettingsRow>

                <QtermSettingsRow :label="t('settings.backup.config.includeCredentials')" data-backup-credentials-row>
                  <template #description>
                    <span class="block">{{ t('settings.backup.config.includeCredentialsDescription') }}</span>
                    <span
                      class="mt-2 flex w-full items-start gap-2 rounded-lg border border-solid px-3 py-2 text-xs leading-5"
                      :class="
                        includeCredentials
                          ? 'border-qt-warning/40 bg-qt-warning/5 text-qt-text'
                          : 'border-qt-border bg-qt-subtle text-qt-muted'
                      "
                      data-backup-credentials-hint
                    >
                      <ShieldAlert
                        v-if="includeCredentials"
                        class="mt-0.5 size-4 shrink-0 text-qt-warning"
                        aria-hidden="true"
                      />
                      <ShieldCheck v-else class="mt-0.5 size-4 shrink-0 text-qt-muted" aria-hidden="true" />
                      <span class="min-w-0">{{
                        includeCredentials
                          ? t('settings.backup.config.includeCredentialsOnWarning')
                          : t('settings.backup.config.includeCredentialsOffHint')
                      }}</span>
                    </span>
                  </template>
                  <QtermSwitch
                    id="backup-include-credentials"
                    v-model="includeCredentials"
                    :disabled="formDisabled"
                    :aria-label="t('settings.backup.config.includeCredentials')"
                    data-backup-include-credentials
                  />
                </QtermSettingsRow>

                <QtermSettingsRow
                  :label="t('settings.backup.config.autoBackup')"
                  :description="t('settings.backup.config.autoBackupDescription')"
                  data-backup-auto-backup-row
                >
                  <QtermSwitch
                    id="backup-auto-backup"
                    v-model="autoBackup"
                    :disabled="formDisabled"
                    :aria-label="t('settings.backup.config.autoBackup')"
                    data-backup-auto-backup
                  />
                </QtermSettingsRow>

                <QtermSettingsRow
                  v-if="autoBackup"
                  :label="t('settings.backup.config.notifyOnFailure')"
                  :description="t('settings.backup.config.notifyOnFailureDescription')"
                  data-backup-notify-row
                >
                  <QtermSwitch
                    id="backup-notify-on-failure"
                    v-model="notifyOnFailure"
                    :disabled="formDisabled"
                    :aria-label="t('settings.backup.config.notifyOnFailure')"
                    data-backup-notify-on-failure
                  />
                </QtermSettingsRow>

                <QtermSettingsRow
                  v-if="autoBackup"
                  for-id="backup-interval-minutes"
                  :label="t('settings.backup.config.interval')"
                  data-backup-interval-row
                >
                  <div class="flex flex-col items-end gap-1">
                    <div class="flex items-center gap-2">
                      <QtermNumberField
                        id="backup-interval-minutes"
                        v-model="intervalMinutes"
                        class="w-24 shrink-0"
                        :min="MIN_INTERVAL_MINUTES"
                        :max="MAX_INTERVAL_MINUTES"
                        :step="1"
                        :disabled="formDisabled"
                        :aria-label="t('settings.backup.config.interval')"
                        :aria-invalid="Boolean(fieldErrors.intervalMinutes)"
                        data-backup-interval
                      />
                      <span class="text-xs text-qt-muted">{{ t('settings.backup.config.intervalUnit') }}</span>
                    </div>
                    <QtermFormMessage v-if="fieldErrors.intervalMinutes" variant="error">{{
                      fieldErrors.intervalMinutes
                    }}</QtermFormMessage>
                  </div>
                </QtermSettingsRow>

                <QtermSettingsRow
                  v-if="backupMode !== BackupMode.BackupModeLatest"
                  for-id="backup-retention-keep"
                  :label="t('settings.backup.config.retention')"
                  :description="t('settings.backup.config.retentionDescription')"
                  data-backup-retention-row
                >
                  <div class="flex flex-col items-end gap-1">
                    <div class="flex items-center gap-2">
                      <QtermNumberField
                        id="backup-retention-keep"
                        v-model="retentionKeep"
                        class="w-24 shrink-0"
                        :min="MIN_RETENTION_KEEP"
                        :max="maxRetentionForTarget"
                        :step="1"
                        :disabled="formDisabled"
                        :aria-label="t('settings.backup.config.retention')"
                        :aria-invalid="Boolean(fieldErrors.retentionKeep)"
                        data-backup-retention-input
                      />
                      <span class="text-xs text-qt-muted">{{ t('settings.backup.config.retentionUnit') }}</span>
                    </div>
                    <QtermFormMessage v-if="fieldErrors.retentionKeep" variant="error">{{
                      fieldErrors.retentionKeep
                    }}</QtermFormMessage>
                  </div>
                </QtermSettingsRow>
              </fieldset>

              <div
                class="flex flex-wrap items-center gap-2 border-t border-solid border-qt-divider px-4 py-3"
                data-backup-policy-footer
              >
                <QtermFormMessage v-if="backupError" variant="error" class="basis-full">{{
                  backupError
                }}</QtermFormMessage>
                <QtermFormMessage v-else-if="backupSuccess" variant="success" class="min-w-0 grow">
                  {{ backupSuccess }}
                </QtermFormMessage>
                <QtermButton
                  type="button"
                  class="ml-auto"
                  :disabled="busy"
                  data-backup-save
                  data-backup-save-backup
                  @click="saveBackupConfig"
                >
                  <Loader2 v-if="saving" class="size-4 animate-spin" aria-hidden="true" />
                  {{ saving ? t('settings.backup.config.saving') : t('settings.backup.config.save') }}
                </QtermButton>
              </div>
            </div>
          </section>

          <section
            v-if="backupEnabled || status.hasUrk"
            ref="snapshotsSectionRef"
            class="flex scroll-mt-16 flex-col gap-3"
            data-backup-snapshots
          >
            <QtermSettingsSectionHeader
              class="mt-2"
              :label="t('settings.backup.snapshots.title')"
              :description="t('settings.backup.snapshots.description')"
            />

            <div
              v-if="snapshotsError"
              class="settings-card flex flex-wrap items-center justify-between gap-3 rounded-xl border border-solid border-qt-border px-4 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
              data-backup-snapshots-error
            >
              <QtermFormMessage variant="error">{{ snapshotsError }}</QtermFormMessage>
              <QtermButton
                variant="outline"
                size="sm"
                type="button"
                :disabled="snapshotsLoading"
                @click="loadSnapshots"
              >
                {{ t('settings.backup.retry') }}
              </QtermButton>
            </div>

            <div
              v-if="snapshotsLoading && !hasAnySnapshots"
              class="settings-card flex items-center gap-2 rounded-xl border border-solid border-qt-border px-4 py-6 text-xs text-qt-muted [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
              role="status"
              data-backup-snapshots-loading
            >
              <Loader2 class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              <span>{{ t('settings.backup.snapshots.loading') }}</span>
            </div>

            <template v-else>
              <div
                class="settings-card overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
                data-backup-remote-snapshots
              >
                <div class="flex flex-wrap items-center gap-2 px-4 py-3">
                  <CloudUpload class="size-4 shrink-0 text-qt-muted" aria-hidden="true" />
                  <h4 class="m-0 text-sm font-medium text-qt-text">{{ t('settings.backup.snapshots.remote') }}</h4>
                  <span
                    class="inline-flex items-center rounded-full border border-solid border-qt-border px-1.5 py-px text-[11px] leading-4 tabular-nums text-qt-muted"
                    data-backup-remote-count
                    >{{ remoteSnapshots.length }}</span
                  >
                </div>

                <p
                  v-if="!remoteSnapshots.length"
                  class="m-0 border-t border-t-qt-divider px-4 py-6 text-center text-xs leading-5 text-qt-muted"
                  data-backup-remote-empty
                >
                  {{ t('settings.backup.snapshots.remoteEmpty') }}
                </p>
                <ul v-else class="m-0 flex list-none flex-col p-0">
                  <li
                    v-for="snapshot in remoteSnapshots"
                    :key="snapshot.snapshotId"
                    class="flex flex-wrap items-start justify-between gap-2 border-t border-t-qt-divider px-4 py-3"
                    :data-snapshot-id="snapshot.snapshotId"
                    data-backup-remote-snapshot
                  >
                    <div class="min-w-0 grow">
                      <div class="flex flex-wrap items-center gap-2">
                        <span
                          class="inline-flex items-center rounded-full border border-solid border-qt-border px-2 py-0.5 text-xs text-qt-muted"
                          >{{ snapshotKindLabel(snapshot.kind) }}</span
                        >
                        <span class="text-sm font-medium text-qt-text">{{ formatTimestamp(snapshot.createdAt) }}</span>
                      </div>
                      <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">{{ snapshotCountsText(snapshot) }}</p>
                      <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
                        <span class="text-qt-muted" data-backup-snapshot-device>{{
                          snapshotDeviceText(snapshot)
                        }}</span>
                        <span :class="snapshot.includeCredentials ? 'text-qt-warning' : 'text-qt-muted'">
                          {{
                            snapshot.includeCredentials
                              ? t('settings.backup.snapshots.includesCredentials')
                              : t('settings.backup.snapshots.excludesCredentials')
                          }}
                        </span>
                        <span class="text-qt-muted">{{ formatBytes(snapshot.sizeBytes) }}</span>
                        <span v-if="snapshot.appVersion" class="text-qt-muted">
                          {{ t('settings.backup.snapshots.appVersion', { version: snapshot.appVersion }) }}
                        </span>
                      </div>
                    </div>
                    <IconButton
                      :label="t('settings.backup.snapshots.restore')"
                      variant="outline"
                      size="icon-sm"
                      :disabled="busy"
                      data-backup-restore
                      @click="openRestoreDialog(snapshot, 'remote')"
                    >
                      <ArchiveRestore class="size-4" aria-hidden="true" />
                    </IconButton>
                  </li>
                </ul>
              </div>

              <div
                class="settings-card overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
                data-backup-rollback-snapshots
              >
                <div class="px-4 py-3">
                  <div class="flex flex-wrap items-center gap-2">
                    <History class="size-4 shrink-0 text-qt-muted" aria-hidden="true" />
                    <h4 class="m-0 text-sm font-medium text-qt-text">{{ t('settings.backup.snapshots.rollback') }}</h4>
                    <span
                      class="inline-flex items-center rounded-full border border-solid border-qt-border px-1.5 py-px text-[11px] leading-4 tabular-nums text-qt-muted"
                      data-backup-rollback-count
                      >{{ rollbackSnapshots.length }}</span
                    >
                  </div>
                  <p class="m-0 mt-1.5 text-xs leading-5 text-qt-muted">
                    {{ t('settings.backup.snapshots.rollbackHint') }}
                  </p>
                </div>

                <p
                  v-if="!rollbackSnapshots.length"
                  class="m-0 border-t border-t-qt-divider px-4 py-6 text-center text-xs leading-5 text-qt-muted"
                  data-backup-rollback-empty
                >
                  {{ t('settings.backup.snapshots.rollbackEmpty') }}
                </p>
                <ul v-else class="m-0 flex list-none flex-col p-0">
                  <li
                    v-for="snapshot in rollbackSnapshots"
                    :key="snapshot.snapshotId"
                    class="flex flex-wrap items-start justify-between gap-2 border-t border-t-qt-divider px-4 py-3"
                    :data-snapshot-id="snapshot.snapshotId"
                    data-backup-rollback-snapshot
                  >
                    <div class="min-w-0 grow">
                      <div class="flex flex-wrap items-center gap-2">
                        <span
                          class="inline-flex items-center rounded-full border border-solid border-qt-border px-2 py-0.5 text-xs text-qt-muted"
                          >{{ snapshotKindLabel(snapshot.kind) }}</span
                        >
                        <span class="text-sm font-medium text-qt-text">{{ formatTimestamp(snapshot.createdAt) }}</span>
                      </div>
                      <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">{{ snapshotCountsText(snapshot) }}</p>
                      <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
                        <span class="text-qt-muted" data-backup-snapshot-device>{{
                          snapshotDeviceText(snapshot)
                        }}</span>
                        <span class="text-qt-warning">{{ t('settings.backup.snapshots.localOnly') }}</span>
                        <span class="text-qt-warning">{{ t('settings.backup.snapshots.includesCredentials') }}</span>
                        <span class="text-qt-muted">{{ formatBytes(snapshot.sizeBytes) }}</span>
                        <span v-if="snapshot.appVersion" class="text-qt-muted">
                          {{ t('settings.backup.snapshots.appVersion', { version: snapshot.appVersion }) }}
                        </span>
                      </div>
                    </div>
                    <IconButton
                      :label="t('settings.backup.snapshots.restore')"
                      variant="outline"
                      size="icon-sm"
                      :disabled="busy"
                      data-backup-rollback-restore
                      @click="openRestoreDialog(snapshot, 'rollback')"
                    >
                      <ArchiveRestore class="size-4" aria-hidden="true" />
                    </IconButton>
                  </li>
                </ul>
              </div>
            </template>
          </section>

          <section v-if="canManageKeys || showRotationBanner" class="flex flex-col gap-3" data-backup-security>
            <QtermSettingsSectionHeader
              class="mt-2"
              :label="t('settings.backup.security.title')"
              :description="t('settings.backup.security.description')"
            />
            <div
              class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
            >
              <fieldset class="m-0 flex min-w-0 flex-col border-0 p-0">
                <QtermSettingsRow
                  layout="stacked"
                  :label="t('settings.backup.security.passwordLabel')"
                  :description="t('settings.backup.security.passwordHint')"
                  data-backup-password-row
                >
                  <template #control>
                    <div class="flex flex-wrap items-center gap-2">
                      <span
                        class="inline-flex items-center gap-1 rounded-full border border-solid px-2 py-0.5 text-xs font-medium"
                        :class="
                          status.hasPassword
                            ? 'border-qt-success/40 bg-qt-success/10 text-qt-success'
                            : 'border-qt-border bg-qt-subtle text-qt-muted'
                        "
                        data-backup-password-badge
                      >
                        <LockKeyhole v-if="status.hasPassword" class="size-3" aria-hidden="true" />
                        <CircleAlert v-else class="size-3" aria-hidden="true" />
                        {{
                          status.hasPassword
                            ? t('settings.backup.status.passwordSet')
                            : t('settings.backup.status.passwordNotSet')
                        }}
                      </span>
                      <QtermButton
                        v-if="!status.hasPassword"
                        variant="outline"
                        size="sm"
                        type="button"
                        :disabled="securityActionsDisabled"
                        data-backup-set-password
                        @click="openPasswordDialog('set')"
                      >
                        <LockKeyhole class="size-4" aria-hidden="true" />
                        {{ t('settings.backup.security.setPassword') }}
                      </QtermButton>
                      <template v-else>
                        <QtermButton
                          variant="outline"
                          size="sm"
                          type="button"
                          :disabled="securityActionsDisabled"
                          data-backup-change-password
                          @click="openPasswordDialog('change')"
                        >
                          <LockKeyhole class="size-4" aria-hidden="true" />
                          {{ t('settings.backup.security.changePassword') }}
                        </QtermButton>
                        <QtermButton
                          variant="outline"
                          size="sm"
                          type="button"
                          :disabled="securityActionsDisabled"
                          data-backup-remove-password
                          @click="openPasswordDialog('remove')"
                        >
                          <CircleAlert class="size-4" aria-hidden="true" />
                          {{ t('settings.backup.security.removePassword') }}
                        </QtermButton>
                      </template>
                    </div>
                  </template>
                </QtermSettingsRow>

                <QtermSettingsRow
                  layout="stacked"
                  :label="t('settings.backup.security.recoveryKeyLabel')"
                  :description="t('settings.backup.security.recoveryKeyHint')"
                  data-backup-recovery-key-row
                >
                  <template #control>
                    <div class="flex flex-wrap items-center gap-2">
                      <QtermButton
                        variant="outline"
                        size="sm"
                        type="button"
                        :disabled="busy || !canReveal"
                        :title="!canReveal ? t('settings.backup.status.revealUnavailable') : undefined"
                        data-backup-reveal
                        @click="revealRecoveryKey"
                      >
                        <Loader2 v-if="revealing" class="size-4 animate-spin" aria-hidden="true" />
                        <KeyRound v-else class="size-4" aria-hidden="true" />
                        {{ revealing ? t('settings.backup.status.revealing') : t('settings.backup.status.reveal') }}
                      </QtermButton>
                      <QtermButton
                        variant="outline"
                        size="sm"
                        type="button"
                        :disabled="securityActionsDisabled"
                        data-backup-regenerate-recovery-key
                        @click="openReplaceKeyDialog"
                      >
                        <KeyRound class="size-4" aria-hidden="true" />
                        {{ t('settings.backup.security.regenerateRecoveryKey') }}
                      </QtermButton>
                    </div>
                    <QtermFormMessage v-if="revealError" variant="error" data-backup-reveal-error>
                      {{ revealError }}
                    </QtermFormMessage>
                    <p
                      v-else-if="!canReveal"
                      class="m-0 text-xs leading-5 text-qt-muted"
                      data-backup-reveal-unavailable
                    >
                      {{ t('settings.backup.status.revealUnavailable') }}
                    </p>
                  </template>
                </QtermSettingsRow>

                <Collapsible>
                  <CollapsibleTrigger as-child>
                    <QtermButton
                      variant="ghost"
                      type="button"
                      class="group w-full justify-between rounded-none px-3.5!"
                      data-backup-key-options
                    >
                      {{ t('settings.backup.security.advanced') }}
                      <ChevronDown class="size-4 group-data-[state=open]:rotate-180" aria-hidden="true" />
                    </QtermButton>
                  </CollapsibleTrigger>
                  <CollapsibleContent>
                    <QtermSettingsRow
                      layout="stacked"
                      :label="t('settings.backup.security.rootKeyLabel')"
                      :description="t('settings.backup.security.rootKeyHint')"
                      data-backup-root-key-row
                    >
                      <template #control>
                        <div class="flex flex-col gap-1.5">
                          <div class="flex flex-wrap items-center gap-2">
                            <QtermButton
                              variant="outline"
                              size="sm"
                              type="button"
                              :disabled="securityActionsDisabled || rotationUnsupportedTarget"
                              data-backup-rotate-urk
                              @click="openRotateDialog"
                            >
                              <RotateCw class="size-4" aria-hidden="true" />
                              {{ t('settings.backup.security.rotateRootKey') }}
                            </QtermButton>
                          </div>
                          <p
                            v-if="rotationUnsupportedTarget"
                            class="m-0 text-xs leading-5 text-qt-warning"
                            data-backup-rotate-unsupported-hint
                          >
                            {{ t('settings.backup.security.rotateUnsupportedHint') }}
                          </p>
                        </div>
                      </template>
                    </QtermSettingsRow>
                  </CollapsibleContent>
                </Collapsible>
              </fieldset>

              <div class="flex flex-col gap-2 border-t border-t-qt-divider px-3.5 py-3">
                <p v-if="!canManageKeys" class="m-0 text-xs leading-5 text-qt-muted" data-backup-security-locked-hint>
                  {{ t('settings.backup.security.lockedHint') }}
                </p>
                <p
                  v-else-if="keyOperationLocked"
                  class="m-0 text-xs leading-5 text-qt-warning"
                  data-backup-security-pending-hint
                >
                  {{ t('settings.backup.security.pendingLockedHint') }}
                </p>
                <div
                  v-if="rotationResult"
                  class="flex flex-col gap-1 rounded-lg border border-solid border-qt-border bg-qt-subtle px-3 py-2.5 text-xs leading-5 text-qt-text"
                  data-backup-rotation-result
                >
                  <p class="m-0 font-medium">{{ t('settings.backup.status.rotationResult') }}</p>
                  <p class="m-0" data-backup-rotation-result-counts>
                    {{
                      t('settings.backup.status.rotationResultCounts', {
                        snapshots: rotationResult.rotatedSnapshots,
                        rollback: rotationResult.rotatedRollbackSnapshots,
                      })
                    }}
                  </p>
                  <p
                    class="m-0"
                    :class="rotationResult.cleanupPending ? 'text-qt-warning' : 'text-qt-success'"
                    data-backup-rotation-cleanup-status
                  >
                    {{
                      rotationResult.cleanupPending
                        ? t('settings.backup.status.rotationCleanupPending')
                        : t('settings.backup.status.rotationCleanupDone')
                    }}
                  </p>
                </div>
              </div>
            </div>
          </section>
        </component>
      </form>
    </template>

    <QtermDialog :open="oneDriveDialogOpen" @update:open="(open) => !open && closeOneDriveDialog()">
      <QtermDialogContent
        v-if="oneDriveDialogOpen"
        class="backup-onedrive-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-backup-onedrive-dialog
      >
        <QtermDialogHeader
          :title="t('settings.backup.oneDriveAuth.title')"
          :description="t('settings.backup.oneDriveAuth.description')"
          @close="closeOneDriveDialog"
        />

        <div class="dialog-body">
          <p
            v-if="oneDriveAuthStarting"
            class="m-0 flex items-center gap-2 text-xs leading-5 text-qt-muted"
            role="status"
            data-backup-onedrive-starting
          >
            <Loader2 class="size-4 shrink-0 animate-spin" aria-hidden="true" />
            {{ t('settings.backup.oneDriveAuth.starting') }}
          </p>
          <template v-else-if="oneDriveUserCode || oneDriveVerificationUri">
            <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
              <Label for="backup-onedrive-user-code">{{ t('settings.backup.oneDriveAuth.userCode') }}</Label>
              <div
                class="flex items-center gap-2 rounded-md border border-solid border-qt-border bg-qt-subtle px-3 py-2.5"
              >
                <code
                  id="backup-onedrive-user-code"
                  class="block min-w-0 flex-1 select-all break-all font-mono text-base font-medium tracking-wide text-qt-text"
                  data-backup-onedrive-user-code
                  >{{ oneDriveUserCode }}</code
                >
                <IconButton
                  :label="oneDriveCopyButtonLabel('code')"
                  variant="outline"
                  size="icon-sm"
                  class="shrink-0"
                  data-backup-onedrive-copy-code
                  @click="copyOneDriveCode"
                >
                  <Check v-if="oneDriveCopyState === 'code-copied'" class="size-4" aria-hidden="true" />
                  <Copy v-else class="size-4" aria-hidden="true" />
                </IconButton>
              </div>
            </div>

            <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
              <Label for="backup-onedrive-verification-uri">{{
                t('settings.backup.oneDriveAuth.verificationUri')
              }}</Label>
              <div
                class="flex flex-wrap items-center gap-2 rounded-md border border-solid border-qt-border bg-qt-subtle px-3 py-2.5"
              >
                <a
                  v-if="oneDriveVerificationLink"
                  id="backup-onedrive-verification-uri"
                  :href="oneDriveVerificationLink"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex min-w-0 flex-1 items-center gap-1 break-all font-mono text-xs leading-5 text-qt-accent underline"
                  data-backup-onedrive-link
                  >{{ oneDriveVerificationUri }} <ExternalLink class="size-3.5 shrink-0" aria-hidden="true"
                /></a>
                <span
                  v-else
                  id="backup-onedrive-verification-uri"
                  class="min-w-0 flex-1 break-all font-mono text-xs leading-5 text-qt-text"
                  data-backup-onedrive-link
                  >{{ oneDriveVerificationUri }}</span
                >
                <IconButton
                  :label="oneDriveCopyButtonLabel('link')"
                  variant="outline"
                  size="icon-sm"
                  class="shrink-0"
                  data-backup-onedrive-copy-link
                  @click="copyOneDriveLink"
                >
                  <Check v-if="oneDriveCopyState === 'link-copied'" class="size-4" aria-hidden="true" />
                  <Copy v-else class="size-4" aria-hidden="true" />
                </IconButton>
              </div>
              <a
                v-if="oneDriveVerificationLink"
                :href="oneDriveVerificationLink"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex w-fit items-center gap-1 text-xs font-medium text-qt-accent underline"
                data-backup-onedrive-open-link
              >
                <ExternalLink class="size-3.5" aria-hidden="true" />
                {{ t('settings.backup.oneDriveAuth.openLink') }}
              </a>
            </div>

            <p
              v-if="oneDriveAuthMessage"
              class="m-0 break-words text-xs leading-5 text-qt-muted"
              data-backup-onedrive-message
            >
              {{ oneDriveAuthMessage }}
            </p>

            <p
              v-if="oneDriveAuthStatus === 'pending' || oneDriveAuthStatus === 'slow_down'"
              class="m-0 flex items-center gap-2 text-xs leading-5 text-qt-muted"
              role="status"
              data-backup-onedrive-status
            >
              <Loader2 class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
              {{
                oneDriveAuthStatus === 'slow_down'
                  ? t('settings.backup.oneDriveAuth.slowDown')
                  : t('settings.backup.oneDriveAuth.waiting')
              }}
            </p>
            <p v-if="oneDriveAuthExpiresAt" class="m-0 text-xs leading-5 text-qt-muted" data-backup-onedrive-expires>
              {{
                t('settings.backup.oneDriveAuth.expires', {
                  time: formatTimestamp(oneDriveAuthExpiresAt),
                  remaining: oneDriveAuthCountdown,
                })
              }}
            </p>
          </template>

          <QtermFormMessage v-if="oneDriveAuthError" variant="error" role="alert" data-backup-onedrive-error>{{
            oneDriveAuthError
          }}</QtermFormMessage>
          <QtermFormMessage v-if="oneDriveCopyFailed" variant="error" role="alert" data-backup-onedrive-copy-error>{{
            t('settings.backup.oneDriveAuth.copyFailed')
          }}</QtermFormMessage>
        </div>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton variant="outline" type="button" data-backup-onedrive-cancel @click="closeOneDriveDialog">
              {{ oneDriveDialogCloseLabel }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="passwordDialogOpen" @update:open="(open) => !open && closePasswordDialog()">
      <QtermDialogContent
        v-if="passwordDialogOpen"
        class="backup-password-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-backup-password-dialog
      >
        <QtermDialogHeader
          :title="passwordDialogTitle"
          :description="passwordDialogDescription"
          :close-disabled="keyOpBusy"
          @close="closePasswordDialog"
        />

        <form id="backup-password-form" class="dialog-body" novalidate @submit.prevent="submitPasswordDialog">
          <template v-if="passwordDialogMode !== 'remove'">
            <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
              <Label for="backup-password-new"
                >{{ t('settings.backup.password.newLabel') }}
                <span class="required-mark text-qt-danger" aria-hidden="true">*</span></Label
              >
              <QtermSecretInput
                id="backup-password-new"
                v-model="passwordInput"
                autocomplete="new-password"
                :required="true"
                :disabled="keyOpBusy"
                :placeholder="t('settings.backup.password.newPlaceholder')"
                :invalid="Boolean(passwordDialogError)"
                autofocus
                data-backup-password-input
              />
            </div>
            <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
              <Label for="backup-password-confirm"
                >{{ t('settings.backup.password.confirmLabel') }}
                <span class="required-mark text-qt-danger" aria-hidden="true">*</span></Label
              >
              <QtermSecretInput
                id="backup-password-confirm"
                v-model="passwordConfirmInput"
                autocomplete="new-password"
                :required="true"
                :disabled="keyOpBusy"
                :placeholder="t('settings.backup.password.confirmPlaceholder')"
                :invalid="Boolean(passwordDialogError)"
                data-backup-password-confirm
              />
            </div>
            <p class="m-0 text-xs leading-5 text-qt-muted">
              {{ t('settings.backup.password.policyHint') }}
            </p>
          </template>
          <QtermFormMessage v-if="passwordDialogError" variant="error" data-backup-password-error>{{
            passwordDialogError
          }}</QtermFormMessage>
        </form>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              variant="outline"
              type="button"
              :disabled="keyOpBusy"
              data-backup-password-cancel
              @click="closePasswordDialog"
            >
              {{ t('settings.backup.cancel') }}
            </QtermButton>
            <QtermButton type="submit" form="backup-password-form" :disabled="keyOpBusy" data-backup-password-submit>
              <Loader2 v-if="keyOpBusy" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ keyOpBusy ? t('settings.backup.password.processing') : passwordDialogSubmitLabel }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="replaceKeyDialogOpen" @update:open="(open) => !open && closeReplaceKeyDialog()">
      <QtermDialogContent
        v-if="replaceKeyDialogOpen"
        class="backup-replace-key-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-backup-replace-key-dialog
      >
        <QtermDialogHeader
          :title="t('settings.backup.replaceKey.title')"
          :description="t('settings.backup.replaceKey.description')"
          :close-disabled="keyOpBusy"
          @close="closeReplaceKeyDialog"
        />

        <div class="dialog-body">
          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            role="alert"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0">{{ t('settings.backup.replaceKey.warning') }}</p>
          </div>
          <QtermFormMessage v-if="replaceKeyError" variant="error" data-backup-replace-key-error>{{
            replaceKeyError
          }}</QtermFormMessage>
        </div>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              variant="outline"
              type="button"
              :disabled="keyOpBusy"
              data-backup-replace-key-cancel
              @click="closeReplaceKeyDialog"
            >
              {{ t('settings.backup.cancel') }}
            </QtermButton>
            <QtermButton
              type="button"
              :disabled="keyOpBusy"
              data-backup-replace-key-confirm
              @click="confirmReplaceRecoveryKey"
            >
              <Loader2 v-if="keyOpBusy" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ keyOpBusy ? t('settings.backup.replaceKey.processing') : t('settings.backup.replaceKey.confirm') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="rotateDialogOpen" @update:open="(open) => !open && closeRotateDialog()">
      <QtermDialogContent
        v-if="rotateDialogOpen"
        class="backup-rotate-dialog z-60 text-sm"
        overlay-class="z-60"
        size="lg"
        data-backup-rotate-dialog
      >
        <QtermDialogHeader
          :title="t('settings.backup.rotate.title')"
          :description="t('settings.backup.rotate.description')"
          :close-disabled="keyOpBusy"
          @close="closeRotateDialog"
        />

        <form id="backup-rotate-form" class="dialog-body" novalidate @submit.prevent="confirmRotateURK">
          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            role="alert"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0">{{ t('settings.backup.rotate.warning') }}</p>
          </div>

          <template v-if="status?.hasPassword">
            <p class="m-0 text-xs leading-5 text-qt-muted" data-backup-rotate-password-hint>
              {{ t('settings.backup.rotate.passwordHint') }}
            </p>
            <template v-if="!rotateRemovePassword">
              <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
                <Label for="backup-rotate-password"
                  >{{ t('settings.backup.rotate.passwordLabel') }}
                  <span class="required-mark text-qt-danger" aria-hidden="true">*</span></Label
                >
                <QtermSecretInput
                  id="backup-rotate-password"
                  v-model="rotatePasswordInput"
                  autocomplete="new-password"
                  :disabled="keyOpBusy"
                  :placeholder="t('settings.backup.rotate.passwordPlaceholder')"
                  :invalid="Boolean(rotateError)"
                  data-backup-rotate-password
                />
              </div>
              <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
                <Label for="backup-rotate-password-confirm"
                  >{{ t('settings.backup.password.confirmLabel') }}
                  <span class="required-mark text-qt-danger" aria-hidden="true">*</span></Label
                >
                <QtermSecretInput
                  id="backup-rotate-password-confirm"
                  v-model="rotatePasswordConfirmInput"
                  autocomplete="new-password"
                  :disabled="keyOpBusy"
                  :placeholder="t('settings.backup.rotate.passwordPlaceholder')"
                  :invalid="Boolean(rotateError)"
                  data-backup-rotate-password-confirm
                />
              </div>
            </template>
            <label class="flex items-start gap-2 text-xs leading-5 text-qt-text">
              <QtermCheckbox
                :model-value="rotateRemovePassword"
                class="mt-0.5"
                :aria-label="t('settings.backup.rotate.removePassword')"
                :disabled="keyOpBusy"
                data-backup-rotate-remove-password
                @update:model-value="(value) => toggleRotateRemovePassword(value === true)"
              />
              <span>{{ t('settings.backup.rotate.removePassword') }}</span>
            </label>
          </template>

          <label class="flex items-start gap-2 text-xs leading-5 text-qt-text">
            <QtermCheckbox
              :model-value="rotateConfirmed"
              class="mt-0.5"
              :aria-label="t('settings.backup.rotate.confirmLabel')"
              :disabled="keyOpBusy"
              data-backup-rotate-confirm
              @update:model-value="(value) => (rotateConfirmed = value === true)"
            />
            <span>{{ t('settings.backup.rotate.confirmLabel') }}</span>
          </label>
          <QtermFormMessage v-if="rotateError" variant="error" data-backup-rotate-error>{{
            rotateError
          }}</QtermFormMessage>
        </form>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              variant="outline"
              type="button"
              :disabled="keyOpBusy"
              data-backup-rotate-cancel
              @click="closeRotateDialog"
            >
              {{ t('settings.backup.cancel') }}
            </QtermButton>
            <QtermButton
              type="submit"
              form="backup-rotate-form"
              :disabled="keyOpBusy || !rotateConfirmed"
              data-backup-rotate-submit
            >
              <Loader2 v-if="keyOpBusy" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ keyOpBusy ? t('settings.backup.rotate.processing') : t('settings.backup.rotate.confirm') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="recoveryDialogOpen" @update:open="(open) => !open && closeRecoveryDialog()">
      <QtermDialogContent
        v-if="recoveryDialogOpen"
        class="backup-recovery-dialog z-60 text-sm"
        overlay-class="z-60"
        size="lg"
        data-backup-recovery-dialog
        @keydown.capture="armRecoveryHelpTooltip"
      >
        <QtermDialogHeader :title="t('settings.backup.recovery.title')" @close="closeRecoveryDialog">
          <template #title-suffix>
            <TooltipProvider :delay-duration="350" :ignore-non-keyboard-focus="true">
              <Tooltip :open="recoveryHelpTooltipOpen" @update:open="handleRecoveryHelpTooltipOpen">
                <TooltipTrigger as-child>
                  <QtermButton
                    variant="ghost"
                    size="icon-sm"
                    type="button"
                    class="text-qt-muted"
                    :aria-label="t('settings.backup.recovery.help')"
                    data-backup-recovery-help
                    @pointermove="handleRecoveryHelpPointerMove"
                    @pointerleave="handleRecoveryHelpPointerLeave"
                  >
                    <CircleAlert class="size-3.5" aria-hidden="true" />
                  </QtermButton>
                </TooltipTrigger>
                <TooltipContent side="top">{{ t('settings.backup.recovery.help') }}</TooltipContent>
              </Tooltip>
            </TooltipProvider>
          </template>
        </QtermDialogHeader>

        <div class="dialog-body">
          <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
            <Label for="backup-recovery-key-value">{{ t('settings.backup.recovery.label') }}</Label>
            <div
              class="flex items-center gap-2 rounded-md border border-solid border-qt-border bg-qt-subtle px-3 py-2.5"
            >
              <code
                id="backup-recovery-key-value"
                class="block min-w-0 flex-1 select-all break-all font-mono text-sm leading-6 text-qt-text"
                data-backup-recovery-key
                >{{ recoveryKey }}</code
              >
              <IconButton
                :label="copyButtonLabel"
                variant="outline"
                size="icon-sm"
                class="shrink-0"
                data-backup-recovery-copy
                @click="copyRecoveryKey"
              >
                <Check v-if="copyState === 'copied'" class="size-4" aria-hidden="true" />
                <Copy v-else class="size-4" aria-hidden="true" />
              </IconButton>
            </div>
          </div>

          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            role="alert"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <div class="min-w-0">
              <p class="m-0 font-medium">{{ t('settings.backup.recovery.warningTitle') }}</p>
              <p class="m-0 mt-1">{{ t('settings.backup.recovery.lostWarning') }}</p>
            </div>
          </div>

          <QtermFormMessage v-if="copyState === 'failed'" variant="error">{{
            t('settings.backup.recovery.copyFailed')
          }}</QtermFormMessage>

          <label class="flex items-start gap-2 text-xs leading-5 text-qt-text">
            <QtermCheckbox
              :model-value="recoveryAcknowledged"
              class="mt-0.5"
              :aria-label="t('settings.backup.recovery.savedCheckbox')"
              data-backup-recovery-ack
              @update:model-value="(value) => (recoveryAcknowledged = value === true)"
            />
            <span>{{ t('settings.backup.recovery.savedCheckbox') }}</span>
          </label>
        </div>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              type="button"
              :disabled="!recoveryAcknowledged"
              data-backup-recovery-confirm
              @click="closeRecoveryDialog"
            >
              <Check class="size-4 shrink-0" aria-hidden="true" />
              {{ t('settings.backup.recovery.saved') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="recoverDialogOpen" @update:open="(open) => !open && closeRecoverDialog()">
      <QtermDialogContent
        v-if="recoverDialogOpen"
        class="backup-recover-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-backup-recover-dialog
      >
        <QtermDialogHeader
          :title="recoverDialogTitle"
          :description="recoverDialogDescription"
          :close-disabled="saving"
          @close="closeRecoverDialog"
        />

        <form id="backup-recover-form" class="dialog-body" novalidate @submit.prevent="submitRecovery">
          <div class="rounded-lg border border-solid border-qt-border px-3 py-2.5 text-xs leading-5">
            <p class="m-0 text-qt-muted">{{ t('settings.backup.recover.target') }}</p>
            <p class="m-0 mt-1 break-all font-mono font-medium text-qt-text" data-backup-recover-target>
              {{ recoverTargetLabel }}
            </p>
          </div>

          <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
            <Label id="backup-recover-mode-label">{{ t('settings.backup.recover.modeLabel') }}</Label>
            <div
              class="grid gap-2 sm:grid-cols-2"
              role="radiogroup"
              aria-labelledby="backup-recover-mode-label"
              data-backup-recover-modes
            >
              <QtermButton
                type="button"
                size="sm"
                :variant="recoverMode === 'recoveryKey' ? 'default' : 'outline'"
                :aria-pressed="recoverMode === 'recoveryKey'"
                :disabled="saving"
                data-backup-recover-mode-recovery-key
                @click="selectRecoverMode('recoveryKey')"
              >
                <KeyRound class="size-4 shrink-0" aria-hidden="true" />
                {{ t('settings.backup.recover.modeRecoveryKey') }}
              </QtermButton>
              <QtermButton
                type="button"
                size="sm"
                :variant="recoverMode === 'password' ? 'default' : 'outline'"
                :aria-pressed="recoverMode === 'password'"
                :disabled="saving"
                data-backup-recover-mode-password
                @click="selectRecoverMode('password')"
              >
                <LockKeyhole class="size-4 shrink-0" aria-hidden="true" />
                {{ t('settings.backup.recover.modePassword') }}
              </QtermButton>
            </div>
          </div>

          <div v-if="recoverMode === 'recoveryKey'" class="form-field min-w-0 grid gap-[6px] text-qt-muted">
            <Label for="backup-recover-key"
              >{{ t('settings.backup.recover.label') }}
              <span class="required-mark text-qt-danger" aria-hidden="true">*</span></Label
            >
            <QtermSecretInput
              id="backup-recover-key"
              v-model="recoverKeyInput"
              autocomplete="off"
              :required="true"
              :disabled="saving"
              :placeholder="t('settings.backup.recover.placeholder')"
              :invalid="Boolean(recoverError)"
              autofocus
              data-backup-recover-input
            />
            <p class="m-0 text-xs leading-5 text-qt-muted">{{ t('settings.backup.recover.hint') }}</p>
          </div>
          <div v-else class="form-field min-w-0 grid gap-[6px] text-qt-muted">
            <Label for="backup-recover-password"
              >{{ t('settings.backup.recover.passwordLabel') }}
              <span class="required-mark text-qt-danger" aria-hidden="true">*</span></Label
            >
            <QtermSecretInput
              id="backup-recover-password"
              v-model="recoverPasswordInput"
              autocomplete="off"
              :required="true"
              :disabled="saving"
              :placeholder="t('settings.backup.recover.passwordPlaceholder')"
              :invalid="Boolean(recoverError)"
              autofocus
              data-backup-recover-password
            />
            <p class="m-0 text-xs leading-5 text-qt-muted">{{ t('settings.backup.recover.passwordHint') }}</p>
          </div>
          <QtermFormMessage v-if="recoverError" variant="error" data-backup-recover-error>{{
            recoverError
          }}</QtermFormMessage>
        </form>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton variant="outline" type="button" :disabled="saving" @click="closeRecoverDialog">
              {{ t('settings.backup.cancel') }}
            </QtermButton>
            <QtermButton type="submit" form="backup-recover-form" :disabled="saving" data-backup-recover-submit>
              <Loader2 v-if="saving" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ saving ? t('settings.backup.recover.submitting') : t('settings.backup.recover.submit') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="restoreDialogOpen" @update:open="(open) => !open && closeRestoreDialog()">
      <QtermDialogContent
        v-if="restoreDialogOpen && restoreTarget"
        class="backup-restore-dialog z-60 text-sm"
        overlay-class="z-60"
        size="lg"
        data-backup-restore-dialog
      >
        <QtermDialogHeader
          :title="restoreDialogTitle"
          :description="restoreDialogDescription"
          :close-disabled="restoring"
          @close="closeRestoreDialog"
        />

        <form id="backup-restore-form" class="dialog-body" novalidate @submit.prevent="confirmRestore">
          <div class="rounded-lg border border-solid border-qt-border px-3 py-2.5 text-xs leading-5">
            <p class="m-0 text-sm font-medium text-qt-text">
              {{ snapshotKindLabel(restoreTarget.kind) }} · {{ formatTimestamp(restoreTarget.createdAt) }}
            </p>
            <p class="m-0 mt-1 text-qt-muted" data-backup-restore-device>
              {{ snapshotDeviceText(restoreTarget) }}
            </p>
            <p class="m-0 mt-1 text-qt-muted">{{ snapshotCountsText(restoreTarget) }}</p>
            <p class="m-0 mt-1 text-qt-muted">{{ formatBytes(restoreTarget.sizeBytes) }}</p>
          </div>

          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            role="alert"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0">{{ restoreDialogWarning }}</p>
          </div>

          <div
            class="flex items-start gap-2 rounded-lg border border-solid px-3 py-2.5 text-xs leading-5"
            :class="
              restoreIncludesCredentials
                ? 'border-qt-warning/40 bg-qt-warning/5 text-qt-text'
                : 'border-qt-border bg-qt-subtle text-qt-muted'
            "
            data-backup-restore-credentials-hint
          >
            <ShieldAlert
              v-if="restoreIncludesCredentials"
              class="mt-0.5 size-4 shrink-0 text-qt-warning"
              aria-hidden="true"
            />
            <ShieldCheck v-else class="mt-0.5 size-4 shrink-0 text-qt-success" aria-hidden="true" />
            <p class="m-0">{{ restoreCredentialsText }}</p>
          </div>

          <QtermFormMessage v-if="restoreError" variant="error">{{ restoreError }}</QtermFormMessage>

          <div
            v-if="restoreSyncResetRequired"
            class="flex flex-col gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            data-backup-restore-sync-reset
          >
            <p class="m-0">{{ t('settings.backup.snapshots.restoreSyncResetHint') }}</p>
            <div>
              <QtermButton
                type="button"
                variant="outline"
                :disabled="restoring"
                data-backup-restore-sync-reset-confirm
                @click="confirmRestoreAfterSyncReset"
              >
                <Loader2 v-if="restoring" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
                {{
                  restoring
                    ? t('settings.backup.snapshots.restoring')
                    : t('settings.backup.snapshots.restoreSyncResetAction')
                }}
              </QtermButton>
            </div>
          </div>
        </form>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton variant="outline" type="button" :disabled="restoring" @click="closeRestoreDialog">
              {{ t('settings.backup.cancel') }}
            </QtermButton>
            <QtermButton
              type="submit"
              form="backup-restore-form"
              variant="destructive"
              :disabled="restoring || restoreSyncResetRequired"
              data-backup-restore-confirm
            >
              <Loader2 v-if="restoring" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ restoring ? t('settings.backup.snapshots.restoring') : restoreDialogConfirm }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </div>
</template>

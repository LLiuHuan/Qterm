<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  Activity,
  ArchiveRestore,
  Check,
  CircleAlert,
  CloudUpload,
  Copy,
  DatabaseBackup,
  FolderOpen,
  HardDriveDownload,
  History,
  KeyRound,
  Loader2,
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
import { Label, Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/common/control-primitives'
import { useI18n } from '@/locales'
import {
  ConfigureBackup,
  GetBackupStatus,
  ListBackupSnapshots,
  RestoreBackup,
  RevealBackupRecoveryKey,
  RunBackupNow,
  RunRestoreDrill,
  SelectBackupDirectory,
} from '../../../bindings/changeme/internal/app/service'
import { BackupMode, SnapshotKind, TargetKind } from '../../../bindings/changeme/internal/backup/models'
import type {
  ConfigureInput,
  SnapshotInfo,
  SnapshotList,
  Status,
} from '../../../bindings/changeme/internal/backup/models'
import { emitAssetChange, type AssetKind } from '../../services/assetEvents'
import { decodeAppError } from '../../services/errors'
import { toast } from '../../services/toast'

const DEFAULT_INTERVAL_MINUTES = 1440
const MIN_INTERVAL_MINUTES = 1
const MAX_INTERVAL_MINUTES = 10080
const DEFAULT_RETENTION_KEEP = 10
const MIN_RETENTION_KEEP = 0
const MAX_RETENTION_KEEP = 365
const DEFAULT_NOTIFY_ON_FAILURE = true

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
  | 'intervalMinutes'
  | 'retentionKeep'
type RestoreSource = 'remote' | 'rollback'

const { t, locale } = useI18n()

const status = ref<Status | null>(null)
const snapshots = ref<Required<Pick<SnapshotList, 'remote' | 'rollback'>>>({ remote: [], rollback: [] })
const loading = ref(true)
const loadError = ref('')
const statusActionError = ref('')
const snapshotsLoading = ref(false)
const snapshotsError = ref('')

const targetKind = ref<TargetKind>(TargetKind.TargetLocal)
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
  intervalMinutes: '',
  retentionKeep: '',
})
const formError = ref('')
const formSuccess = ref('')

const saving = ref(false)
const running = ref(false)
const revealing = ref(false)
const choosingDirectory = ref(false)
const restoring = ref(false)
const drilling = ref(false)

const recoveryDialogOpen = ref(false)
const recoveryKey = ref('')
const recoveryAcknowledged = ref(false)
const copyState = ref<'idle' | 'copied' | 'failed'>('idle')

const recoveryHelpTooltipOpen = ref(false)
const recoveryHelpTooltipArmed = ref(false)

const recoverDialogOpen = ref(false)
const recoverKeyInput = ref('')
const recoverError = ref('')
const recoverPayload = ref<ConfigureInput | null>(null)

const restoreDialogOpen = ref(false)
const restoreTarget = ref<SnapshotInfo | null>(null)
const restoreError = ref('')
const restoreSource = ref<RestoreSource>('remote')
const drillError = ref('')

let alive = true
let snapshotsRequestId = 0

const busy = computed(
  () =>
    saving.value || running.value || revealing.value || choosingDirectory.value || restoring.value || drilling.value,
)
const formDisabled = computed(() => busy.value)

const isConfigured = computed(() => status.value?.configured === true)
const canReveal = computed(() => Boolean(status.value?.hasUrk && status.value?.hasRecoveryKey))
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

const remoteSnapshots = computed<SnapshotInfo[]>(() => snapshots.value.remote ?? [])
const rollbackSnapshots = computed<SnapshotInfo[]>(() => snapshots.value.rollback ?? [])
const hasAnySnapshots = computed(() => remoteSnapshots.value.length > 0 || rollbackSnapshots.value.length > 0)
const canRunDrill = computed(() => isConfigured.value && remoteSnapshots.value.length > 0)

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
  return `${t('settings.backup.config.targetWebdav')} · ${payload.target.webdavUrl}`
})

const runButtonLabel = computed(() => {
  if (running.value) return t('settings.backup.status.running')
  return (status.value?.consecutiveFailures ?? 0) > 0
    ? t('settings.backup.status.retryNow')
    : t('settings.backup.status.run')
})

const lastDrillStatus = computed<{ failed: boolean; text: string } | null>(() => {
  const current = status.value
  if (!current?.lastDrillAt) return null
  const time = formatTimestamp(current.lastDrillAt)
  if (current.lastDrillErrorKey) {
    return {
      failed: true,
      text: t('settings.backup.snapshots.lastDrillFailed', {
        time,
        message: errorTextForKey(current.lastDrillErrorKey),
      }),
    }
  }
  return { failed: false, text: t('settings.backup.snapshots.lastDrillSuccess', { time }) }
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

function clearFieldErrors(): void {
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
  fieldErrors.intervalMinutes = ''
  fieldErrors.retentionKeep = ''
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

function backupErrorText(cause: unknown, fallbackKey: string): string {
  const appError = decodeAppError(cause)
  if (appError?.messageKey) {
    const mapped = ERROR_KEY_MAP[appError.messageKey]
    return mapped ? t(mapped) : t(fallbackKey)
  }
  const message = cause instanceof Error ? cause.message.trim() : typeof cause === 'string' ? cause.trim() : ''
  if (message) {
    const mapped = ERROR_KEY_MAP[message]
    if (mapped) return t(mapped)
    if (!/^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$/.test(message) && message.length <= 240) return message
  }
  return t(fallbackKey)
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

function setSnapshots(list: SnapshotList | null | undefined): void {
  snapshots.value = {
    remote: Array.isArray(list?.remote) ? list.remote : [],
    rollback: Array.isArray(list?.rollback) ? list.rollback : [],
  }
}

function applyStatus(next: Status, syncForm: boolean): void {
  status.value = next
  if (!syncForm) return
  const configured = next.configured === true
  const kind =
    configured &&
    (next.targetKind === TargetKind.TargetLocal ||
      next.targetKind === TargetKind.TargetWebDAV ||
      next.targetKind === TargetKind.TargetS3)
      ? next.targetKind
      : TargetKind.TargetLocal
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
  includeCredentials.value = next.includeCredentials === true
  autoBackup.value = next.autoBackup === true

  notifyOnFailure.value = configured ? next.notifyOnFailure !== false : DEFAULT_NOTIFY_ON_FAILURE
  const minutes = next.intervalMinutes
  intervalMinutes.value =
    typeof minutes === 'number' &&
    Number.isInteger(minutes) &&
    minutes >= MIN_INTERVAL_MINUTES &&
    minutes <= MAX_INTERVAL_MINUTES
      ? minutes
      : DEFAULT_INTERVAL_MINUTES

  const keep = next.retention?.keep
  retentionKeep.value =
    typeof keep === 'number' && Number.isInteger(keep) && keep >= MIN_RETENTION_KEEP && keep <= MAX_RETENTION_KEEP
      ? keep
      : DEFAULT_RETENTION_KEEP

  backupMode.value =
    next.mode === BackupMode.BackupModeLatest ? BackupMode.BackupModeLatest : BackupMode.BackupModeVersioned
  clearFieldErrors()
}

function validateForm(): ConfigureInput | null {
  clearFieldErrors()
  formError.value = ''
  formSuccess.value = ''
  let valid = true

  const minutes = intervalMinutes.value
  const minutesValid =
    typeof minutes === 'number' &&
    Number.isInteger(minutes) &&
    minutes >= MIN_INTERVAL_MINUTES &&
    minutes <= MAX_INTERVAL_MINUTES

  const minutesToSave: number = minutesValid ? (minutes as number) : DEFAULT_INTERVAL_MINUTES
  if (autoBackup.value && !minutesValid) {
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
  if (backupMode.value === BackupMode.BackupModeVersioned) {
    if (!keepValid) {
      fieldErrors.retentionKeep = t('settings.backup.validation.retention')
      valid = false
    } else {
      keep = rawKeep as number
    }
  } else if (keepValid) {
    keep = rawKeep as number
  }

  let target: ConfigureInput['target']
  if (targetKind.value === TargetKind.TargetWebDAV) {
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
      kind: TargetKind.TargetWebDAV,
      localPath: '',
      webdavUrl: url,
      webdavUsername: username,
      webdavPassword: webdavPassword.value,
      s3Endpoint: '',
      s3Region: '',
      s3Bucket: '',
      s3Prefix: '',
      s3AccessKeyId: '',
      s3SecretAccessKey: '',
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
      kind: TargetKind.TargetS3,
      localPath: '',
      webdavUrl: '',
      webdavUsername: '',
      webdavPassword: '',
      s3Endpoint: endpoint,
      s3Region: region,
      s3Bucket: bucket,
      s3Prefix: prefix,
      s3AccessKeyId: accessKeyId,
      s3SecretAccessKey: secret,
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
      kind: TargetKind.TargetLocal,
      localPath: path,
      webdavUrl: '',
      webdavUsername: '',
      webdavPassword: '',
      s3Endpoint: '',
      s3Region: '',
      s3Bucket: '',
      s3Prefix: '',
      s3AccessKeyId: '',
      s3SecretAccessKey: '',
    }
  }

  if (!valid) return null
  return {
    target,
    includeCredentials: includeCredentials.value,
    autoBackup: autoBackup.value,
    mode: backupMode.value,
    intervalMinutes: minutesToSave,
    retention: { keep },
    notifyOnFailure: notifyOnFailure.value,
    recoveryKey: '',
  }
}

function selectTarget(kind: TargetKind): void {
  if (formDisabled.value) return
  targetKind.value = kind
}

function selectMode(mode: BackupMode): void {
  if (formDisabled.value) return
  backupMode.value = mode
}

async function initialLoad(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const next = await GetBackupStatus()
    if (!alive) return
    applyStatus(next, true)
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

async function chooseDirectory(): Promise<void> {
  if (busy.value) return
  formError.value = ''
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
    formError.value = backupErrorText(cause, 'settings.backup.config.chooseFailed')
  } finally {
    if (alive) choosingDirectory.value = false
  }
}

async function saveConfig(): Promise<void> {
  if (busy.value) return
  const payload = validateForm()
  if (!payload) return
  saving.value = true
  try {
    const result = await ConfigureBackup(payload)
    if (!alive) return
    applyStatus(result.status, true)
    await showAfterConfigure(result.recoveryKey, result.recovered)
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    const appError = decodeAppError(cause)
    if (appError?.messageKey === 'backup.error.recoveryRequired') {
      openRecoverDialog(payload)
    } else {
      formError.value = backupErrorText(cause, 'settings.backup.config.saveFailed')
    }
  } finally {
    if (alive) saving.value = false
  }
}

async function showAfterConfigure(recoveryKeyValue: string | undefined, recovered: boolean): Promise<void> {
  if (recoveryKeyValue) {
    formSuccess.value = t('settings.backup.config.saved')
    showRecoveryKey(recoveryKeyValue)
    return
  }
  formSuccess.value = t(recovered ? 'settings.backup.config.savedAndRecovered' : 'settings.backup.config.saved')
  toast.success(formSuccess.value)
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

function openRecoverDialog(payload: ConfigureInput): void {
  recoverPayload.value = payload
  recoverKeyInput.value = ''
  recoverError.value = ''
  recoverDialogOpen.value = true
}

function openRecoverTakeover(): void {
  if (busy.value) return
  const payload = validateForm()
  if (!payload) return
  openRecoverDialog(payload)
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
  const key = recoverKeyInput.value.trim()
  if (!key) {
    recoverError.value = t('settings.backup.recover.empty')
    return
  }
  saving.value = true
  recoverError.value = ''
  try {
    const result = await ConfigureBackup({ ...payload, recoveryKey: key })
    if (!alive) return
    recoverKeyInput.value = ''
    recoverPayload.value = null
    recoverDialogOpen.value = false
    applyStatus(result.status, true)
    await showAfterConfigure(result.recoveryKey, true)
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    recoverError.value = backupErrorText(cause, 'settings.backup.recover.failed')
  } finally {
    if (alive) saving.value = false
  }
}

async function revealRecoveryKey(): Promise<void> {
  if (busy.value || !canReveal.value) return
  statusActionError.value = ''
  revealing.value = true
  try {
    const key = await RevealBackupRecoveryKey()
    if (!alive) return
    if (!key) {
      statusActionError.value = t('settings.backup.status.revealFailed')
      return
    }
    showRecoveryKey(key)
  } catch (cause) {
    if (!alive) return
    statusActionError.value = backupErrorText(cause, 'settings.backup.status.revealFailed')
  } finally {
    if (alive) revealing.value = false
  }
}

async function runBackupNow(): Promise<void> {
  if (busy.value || !isConfigured.value) return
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

    void refreshStatusAfterAction()
    void loadSnapshots()
  } finally {
    if (alive) running.value = false
  }
}

async function runRestoreDrill(): Promise<void> {
  if (busy.value || !canRunDrill.value) return
  drilling.value = true
  drillError.value = ''
  try {
    const result = await RunRestoreDrill()
    if (!alive) return
    const time = formatTimestamp(result.snapshotCreatedAt)
    toast.success(t('settings.backup.snapshots.drillSuccess', { time, objects: result.objectsVerified }))
    await refreshStatusAfterAction()
    void loadSnapshots()
  } catch (cause) {
    if (!alive) return
    drillError.value = backupErrorText(cause, 'settings.backup.snapshots.drillFailed')
    void refreshStatusAfterAction()
  } finally {
    if (alive) drilling.value = false
  }
}

function openRestoreDialog(snapshot: SnapshotInfo, source: RestoreSource): void {
  if (busy.value) return
  restoreSource.value = source
  restoreTarget.value = snapshot
  restoreError.value = ''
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

    for (const kind of ASSET_KINDS) {
      await emitAssetChange({ kind, action: 'invalidate' })
    }
    if (!alive) return
    const time = formatTimestamp(target.createdAt)
    restoreDialogOpen.value = false
    statusActionError.value = ''
    toast.success(
      source === 'rollback'
        ? t('settings.backup.snapshots.restoredRollback', { time })
        : t('settings.backup.snapshots.restored', { time }),
    )
    await refreshStatusAfterAction()
    void loadSnapshots()
  } catch (cause) {
    if (alive) restoreError.value = backupErrorText(cause, 'settings.backup.snapshots.restoreFailed')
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
  recoverKeyInput.value = ''
  recoverError.value = ''
  recoverPayload.value = null
})

watch(restoreDialogOpen, (open) => {
  if (open) return
  restoreTarget.value = null
  restoreError.value = ''
  restoreSource.value = 'remote'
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
watch(intervalMinutes, () => clearFieldError('intervalMinutes'))
watch(autoBackup, () => clearFieldError('intervalMinutes'))
watch(retentionKeep, () => clearFieldError('retentionKeep'))
watch(backupMode, () => clearFieldError('retentionKeep'))
watch(targetKind, () => {
  clearFieldErrors()
  formError.value = ''
})

onMounted(() => {
  void initialLoad()
})

onBeforeUnmount(() => {
  alive = false
  recoveryKey.value = ''
  recoveryAcknowledged.value = false
  recoveryHelpTooltipOpen.value = false
  recoveryHelpTooltipArmed.value = false
  recoverKeyInput.value = ''
  recoverPayload.value = null
  webdavPassword.value = ''
  s3SecretAccessKey.value = ''
  drillError.value = ''
  statusActionError.value = ''
  restoreError.value = ''
  restoreSource.value = 'remote'
  formError.value = ''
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
                    isConfigured ? t('settings.backup.status.configured') : t('settings.backup.status.notConfigured')
                  }}
                </span>
                <span
                  v-if="isConfigured && targetKindLabel"
                  class="inline-flex items-center gap-1 rounded-full border border-solid border-qt-border px-2 py-0.5 text-xs text-qt-muted"
                >
                  <CloudUpload v-if="status.targetKind === TargetKind.TargetWebDAV" class="size-3" aria-hidden="true" />
                  <Server v-else-if="status.targetKind === TargetKind.TargetS3" class="size-3" aria-hidden="true" />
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
              <QtermButton
                type="button"
                size="sm"
                :disabled="busy || !isConfigured"
                :title="!isConfigured ? t('settings.backup.status.notConfiguredRunHint') : undefined"
                data-backup-run
                @click="runBackupNow"
              >
                <Loader2 v-if="running" class="size-4 animate-spin" aria-hidden="true" />
                <DatabaseBackup v-else class="size-4" aria-hidden="true" />
                {{ runButtonLabel }}
              </QtermButton>
              <QtermButton
                v-if="isConfigured"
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
            </div>
          </div>

          <dl v-if="isConfigured" class="m-0 grid gap-x-6 gap-y-2 text-xs sm:grid-cols-2" data-backup-status-details>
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

          <p v-if="isConfigured" class="m-0 text-xs leading-5 text-qt-muted" data-backup-recovery-hint>
            {{ t('settings.backup.status.recoveryKeyHint') }}
          </p>

          <p
            v-if="isConfigured && !canReveal"
            class="m-0 rounded-lg border border-dashed border-qt-border bg-qt-subtle px-3 py-2 text-xs leading-5 text-qt-muted"
            data-backup-reveal-unavailable
          >
            {{ t('settings.backup.status.revealUnavailable') }}
          </p>

          <div
            v-if="hasFailureInfo"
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
            v-if="insecureWebdav"
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            role="alert"
            data-backup-http-warning
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0">{{ t('settings.backup.status.httpWarning') }}</p>
          </div>

          <div
            v-if="insecureS3"
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            role="alert"
            data-backup-s3-http-warning
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0">{{ t('settings.backup.status.s3HttpWarning') }}</p>
          </div>

          <QtermFormMessage v-if="statusActionError" variant="error">{{ statusActionError }}</QtermFormMessage>
        </div>
      </section>

      <section class="flex flex-col gap-3" data-backup-config>
        <QtermSettingsSectionHeader
          class="mt-2"
          :label="t('settings.backup.config.title')"
          :description="t('settings.backup.config.description')"
        />

        <form
          class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
          novalidate
          data-backup-config-form
          @submit.prevent="saveConfig"
        >
          <fieldset class="m-0 flex min-w-0 flex-col border-0 p-0" :disabled="formDisabled">
            <QtermSettingsRow layout="stacked" :label="t('settings.backup.config.target')" data-backup-target-row>
              <div class="grid gap-2 sm:grid-cols-3" role="radiogroup" :aria-label="t('settings.backup.config.target')">
                <label
                  class="flex cursor-pointer items-start gap-2 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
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
                  <span class="min-w-0">
                    <span class="flex items-center gap-1.5 text-sm font-medium text-qt-text">
                      <HardDriveDownload class="size-4 shrink-0" aria-hidden="true" />
                      {{ t('settings.backup.config.targetLocal') }}
                    </span>
                    <span class="mt-0.5 block text-xs leading-5 text-qt-muted">
                      {{ t('settings.backup.config.targetLocalDescription') }}
                    </span>
                  </span>
                </label>
                <label
                  class="flex cursor-pointer items-start gap-2 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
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
                  <span class="min-w-0">
                    <span class="flex items-center gap-1.5 text-sm font-medium text-qt-text">
                      <CloudUpload class="size-4 shrink-0" aria-hidden="true" />
                      {{ t('settings.backup.config.targetWebdav') }}
                    </span>
                    <span class="mt-0.5 block text-xs leading-5 text-qt-muted">
                      {{ t('settings.backup.config.targetWebdavDescription') }}
                    </span>
                  </span>
                </label>
                <label
                  class="flex cursor-pointer items-start gap-2 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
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
                  <span class="min-w-0">
                    <span class="flex items-center gap-1.5 text-sm font-medium text-qt-text">
                      <Server class="size-4 shrink-0" aria-hidden="true" />
                      {{ t('settings.backup.config.targetS3') }}
                    </span>
                    <span class="mt-0.5 block text-xs leading-5 text-qt-muted">
                      {{ t('settings.backup.config.targetS3Description') }}
                    </span>
                  </span>
                </label>
              </div>
            </QtermSettingsRow>

            <QtermSettingsRow layout="stacked" :label="t('settings.backup.config.mode')" data-backup-mode-row>
              <div class="flex flex-col gap-2">
                <div class="grid gap-2 sm:grid-cols-2" role="radiogroup" :aria-label="t('settings.backup.config.mode')">
                  <label
                    class="flex cursor-pointer items-start gap-2 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                    :class="
                      backupMode === BackupMode.BackupModeVersioned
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
                      :disabled="formDisabled"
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
              </div>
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
                    class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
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

            <template v-else>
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
                    class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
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
            </template>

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
                    :max="MAX_RETENTION_KEEP"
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

          <div class="flex flex-col gap-3 border-t border-t-qt-divider px-3.5 py-3">
            <QtermFormMessage v-if="formError" variant="error">{{ formError }}</QtermFormMessage>
            <QtermFormMessage v-if="formSuccess" variant="success">{{ formSuccess }}</QtermFormMessage>

            <div class="flex flex-wrap items-center gap-2">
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
              <QtermButton type="submit" class="ml-auto" :disabled="busy" data-backup-save>
                <Loader2 v-if="saving" class="size-4 animate-spin" aria-hidden="true" />
                {{ saving ? t('settings.backup.config.saving') : t('settings.backup.config.save') }}
              </QtermButton>
            </div>
          </div>
        </form>
      </section>

      <section class="flex flex-col gap-3" data-backup-snapshots>
        <QtermSettingsSectionHeader
          class="mt-2"
          :label="t('settings.backup.snapshots.title')"
          :description="t('settings.backup.snapshots.description')"
        >
          <template #actions>
            <QtermButton
              variant="outline"
              size="sm"
              type="button"
              :disabled="busy || !canRunDrill"
              :title="
                canRunDrill
                  ? t('settings.backup.snapshots.drillHint')
                  : t('settings.backup.snapshots.drillDisabledHint')
              "
              data-backup-drill
              @click="runRestoreDrill"
            >
              <Loader2 v-if="drilling" class="size-4 animate-spin" aria-hidden="true" />
              <Activity v-else class="size-4" aria-hidden="true" />
              {{ drilling ? t('settings.backup.snapshots.drilling') : t('settings.backup.snapshots.drill') }}
            </QtermButton>
          </template>
        </QtermSettingsSectionHeader>

        <p
          v-if="lastDrillStatus"
          class="m-0 text-xs leading-5"
          :class="lastDrillStatus.failed ? 'text-qt-danger' : 'text-qt-muted'"
          data-backup-drill-status
        >
          {{ lastDrillStatus.text }}
        </p>
        <p v-else class="m-0 text-xs leading-5 text-qt-muted" data-backup-drill-never>
          {{ t('settings.backup.snapshots.drillNever') }}
        </p>

        <div v-if="drillError" data-backup-drill-error>
          <QtermFormMessage variant="error">{{ drillError }}</QtermFormMessage>
        </div>

        <div
          v-if="snapshotsError"
          class="settings-card flex flex-wrap items-center justify-between gap-3 rounded-xl border border-solid border-qt-border px-4 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
          data-backup-snapshots-error
        >
          <QtermFormMessage variant="error">{{ snapshotsError }}</QtermFormMessage>
          <QtermButton variant="outline" size="sm" type="button" :disabled="snapshotsLoading" @click="loadSnapshots">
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
    </template>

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
          :title="t('settings.backup.recover.title')"
          :description="t('settings.backup.recover.description')"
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
          <QtermFormMessage v-if="recoverError" variant="error">{{ recoverError }}</QtermFormMessage>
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
              :disabled="restoring"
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

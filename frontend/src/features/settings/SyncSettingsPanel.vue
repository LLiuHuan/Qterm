<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Check,
  CircleAlert,
  CloudCog,
  Copy,
  Link2,
  Loader2,
  MonitorSmartphone,
  RefreshCw,
  RotateCcw,
  ScanLine,
  ShieldAlert,
  UserPlus,
} from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermCheckbox,
  QtermEmptyState,
  QtermFormMessage,
  QtermInput,
  QtermSettingsRow,
  QtermSettingsSectionHeader,
  QtermSwitch,
} from '@/components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '@/components/common/dialog'
import { Label } from '@/components/common/control-primitives'
import { useI18n } from '@/locales'
import {
  ConfigureSync,
  CreateSyncInvite,
  GetSyncConflictDiff,
  GetSyncStatus,
  JoinSync,
  ListSyncConflicts,
  ResolveSyncConflict,
  ResetLocalSync,
  RevokeSyncDevice,
  SyncNow,
} from '../../../bindings/changeme/internal/app/service'
import type {
  ConfigureInput,
  ConflictInfo,
  DeviceInfo,
  SyncConflictDiff,
  Status,
} from '../../../bindings/changeme/internal/e2esync/models'
import { appendSafeDetail, decodeAppError } from '../../services/errors'
import { decodeSyncInviteQrImage } from '../../services/syncQr'
import { toast } from '../../services/toast'
import qrcode from '@/vendor/qrcode-generator'
import HistorySyncSection from './HistorySyncSection.vue'
import RecordingSyncSection from './RecordingSyncSection.vue'
import {
  conflictDiffFieldViews,
  hasAnyRedactedDiffField,
  hasAnyTruncatedDiffField,
  isCurrentRecordDeleted,
  type ConflictDiffValueView,
} from './syncConflictDiff'
import {
  SYNC_SCOPE_KEYS,
  canonicalSyncScope,
  normalizeSyncScope,
  sameSyncScope,
  setSyncScopeOption,
  type SyncScopeKey,
} from './syncScope'

const props = defineProps<{
  defaultDeviceName: string | null
  storageRevision: number
}>()

const { t, locale } = useI18n()

const ERROR_KEY_MAP: Record<string, string> = {
  'sync.error.alreadyConfigured': 'settings.sync.error.alreadyConfigured',
  'sync.error.applyFailed': 'settings.sync.error.applyFailed',
  'sync.error.busy': 'settings.sync.error.busy',
  'sync.error.conflictNotFound': 'settings.sync.error.conflictNotFound',
  'sync.error.deviceNotFound': 'settings.sync.error.deviceNotFound',
  'sync.error.deviceRevoked': 'settings.sync.error.deviceRevoked',
  'sync.error.failed': 'settings.sync.error.failed',
  'sync.error.integrity': 'settings.sync.error.integrity',
  'sync.error.invalidInput': 'settings.sync.error.invalidInput',
  'sync.error.invalidInvite': 'settings.sync.error.invalidInvite',
  'sync.error.inviteExpired': 'settings.sync.error.inviteExpired',
  'sync.error.inviteUnavailable': 'settings.sync.error.inviteUnavailable',
  'sync.error.notConfigured': 'settings.sync.error.notConfigured',
  'sync.error.notEnabled': 'settings.sync.error.notEnabled',
  'sync.error.policyLocked': 'settings.sync.error.policyLocked',
  'sync.error.resetFailed': 'settings.sync.error.resetFailed',
  'sync.error.rollbackDetected': 'settings.sync.error.rollbackDetected',
  'sync.error.targetAuth': 'settings.sync.error.targetAuth',
  'sync.error.targetChanged': 'settings.sync.error.targetChanged',
  'sync.error.targetMismatch': 'settings.sync.error.targetMismatch',
  'sync.error.targetNotConfigured': 'settings.sync.error.targetNotConfigured',
  'sync.error.targetRejected': 'settings.sync.error.targetRejected',
  'sync.error.targetTransport': 'settings.sync.error.targetTransport',
  'sync.error.targetUnsupported': 'settings.sync.error.targetUnsupported',
  'error.cancelled': 'settings.sync.error.cancelled',
  'error.timeout': 'settings.sync.error.timeout',
  'error.unknown': 'settings.sync.error.unknown',
}

const ERROR_KEY_RE = /^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$/

function syncErrorSummary(cause: unknown, fallbackKey: string): string {
  const appError = decodeAppError(cause)
  if (appError?.messageKey) {
    const mapped = ERROR_KEY_MAP[appError.messageKey]
    return mapped ? t(mapped) : t(fallbackKey)
  }
  const message = cause instanceof Error ? cause.message.trim() : typeof cause === 'string' ? cause.trim() : ''
  if (message) {
    const mapped = ERROR_KEY_MAP[message]
    if (mapped) return t(mapped)
    if (!ERROR_KEY_RE.test(message) && message.length <= 240) return message
  }
  return t(fallbackKey)
}

function syncErrorText(cause: unknown, fallbackKey: string): string {
  return appendSafeDetail(syncErrorSummary(cause, fallbackKey), cause)
}

function errorTextForKey(key: string | null | undefined): string {
  const normalized = (key ?? '').trim()
  const mapped = normalized ? ERROR_KEY_MAP[normalized] : undefined
  return mapped ? t(mapped) : ''
}

function formatTimestamp(value: string | null | undefined): string {
  if (!value) return t('settings.sync.never')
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
    return value
  }
}

function utf8ByteLength(value: string): number {
  let bytes = 0
  for (const char of value) {
    const codePoint = char.codePointAt(0) ?? 0
    bytes += codePoint <= 0x7f ? 1 : codePoint <= 0x7ff ? 2 : codePoint <= 0xffff ? 3 : 4
  }
  return bytes
}

function hasControlChar(value: string): boolean {
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index)
    if (code <= 0x1f || (code >= 0x7f && code <= 0x9f)) return true
  }
  return false
}

function validateDeviceName(raw: string): string {
  const name = raw.trim()
  if (!name) return 'settings.sync.config.deviceNameRequired'
  if (utf8ByteLength(name) > 64) return 'settings.sync.config.deviceNameTooLong'
  if (hasControlChar(name)) return 'settings.sync.config.deviceNameInvalid'
  return ''
}

const status = ref<Status | null>(null)
const conflicts = ref<ConflictInfo[]>([])

const conflictDiffs = ref<Record<string, SyncConflictDiff>>({})
const conflictDiffLoadingId = ref<string | null>(null)
const conflictDiffErrors = ref<Record<string, string>>({})
const loading = ref(true)
const loadError = ref('')

const enabled = ref(false)
const includeCredentials = ref(false)
const autoSync = ref(true)

const scopeSelected = ref<SyncScopeKey[]>([...SYNC_SCOPE_KEYS])
const scopeError = ref('')
const formError = ref('')
const formSuccess = ref('')

const saving = ref(false)
const running = ref(false)
const joining = ref(false)
const revoking = ref(false)
const conflictBusyId = ref<string | null>(null)
const togglingSync = ref(false)

const joinCode = ref('')
const joinError = ref('')
const joinQrError = ref('')
const joinQrBusy = ref(false)
const joinQrInput = ref<HTMLInputElement | null>(null)

const actionError = ref('')
const conflictError = ref('')

const inviteDialogOpen = ref(false)
const inviteBusy = ref(false)
const inviteName = ref('')
const inviteError = ref('')
const inviteCode = ref('')
const inviteExpiresAt = ref('')
const inviteCopied = ref(false)
const inviteCopyError = ref('')
let inviteExpiryTimer: number | undefined
let joinQrEpoch = 0

const inviteQrSvg = computed(() => {
  const code = inviteCode.value
  if (!code) return ''
  try {
    const qr = qrcode(0, 'M')
    qr.addData(code)
    qr.make()
    return qr.createSvgTag({ cellSize: 4, margin: 2, scalable: true })
  } catch {
    return ''
  }
})

const revokeDialogOpen = ref(false)
const revokeTarget = ref<DeviceInfo | null>(null)
const revokeError = ref('')

const saveConfirmOpen = ref(false)
const pendingSave = ref<ConfigureInput | null>(null)

const resetDialogOpen = ref(false)
const resetting = ref(false)
const resetError = ref('')
const joinCardEl = ref<HTMLElement | null>(null)

const checkingStorage = ref(false)
let checkedStorageRevision = props.storageRevision
const busy = computed(
  () =>
    checkingStorage.value ||
    saving.value ||
    running.value ||
    joining.value ||
    revoking.value ||
    conflictBusyId.value !== null ||
    togglingSync.value ||
    resetting.value,
)

const devices = computed<DeviceInfo[]>(() => status.value?.devices ?? [])
const syncSectionKey = computed(
  () => `${props.storageRevision}:${status.value?.enabled}:${status.value?.deviceRevoked}`,
)

const includeLocked = computed(() => status.value?.configured === true)
const enabledLockedTarget = computed(() => status.value?.configured !== true && status.value?.targetConfigured !== true)
const targetUnsupported = computed(() => status.value?.targetUnsupported === true)

const formDisabled = computed(() => busy.value || (status.value?.configured === true && status.value.deviceRevoked))
const saveDisabled = computed(
  () =>
    formDisabled.value || targetUnsupported.value || (!status.value?.configured && props.defaultDeviceName === null),
)
const enabledDisabled = computed(() => {
  const current = status.value
  if (!current) return true
  return (
    targetUnsupported.value ||
    current.targetMismatch === true ||
    current.deviceRevoked === true ||
    current.targetConfigured !== true
  )
})
const enabledBlockedHint = computed(() => {
  const current = status.value
  if (!current) return ''
  if (current.targetUnsupported === true) return t('settings.sync.config.enabledUnsupported')
  if (current.targetMismatch === true) return t('settings.sync.status.targetMismatch')
  if (enabledLockedTarget.value) return t('settings.sync.config.enabledLockedTarget')
  if (current.configured && current.deviceRevoked) return t('settings.sync.status.revoked')
  if (!current.targetConfigured) return t('settings.sync.status.targetNotConfigured')
  return t('settings.sync.status.disabledHint')
})
const includeDisabled = computed(() => formDisabled.value || includeLocked.value)
const scopeDisabled = computed(() => formDisabled.value || targetUnsupported.value)

const effectiveIncludeCredentials = computed(() =>
  status.value?.configured === true ? status.value.includeCredentials === true : includeCredentials.value,
)
const isScopeEmpty = computed(() => scopeSelected.value.length === 0)
const isAllScopeSelected = computed(() => scopeSelected.value.length === SYNC_SCOPE_KEYS.length)
const scopeDirty = computed(() => status.value != null && !sameSyncScope(scopeSelected.value, status.value.scope))
const statusScopeSummary = computed(() => {
  const current = status.value
  if (!current) return ''
  const active = normalizeSyncScope(current.scope)
  if (active.length === SYNC_SCOPE_KEYS.length) return t('settings.sync.scope.summaryAll')
  if (active.length === 0) {
    return t(
      current.includeCredentials ? 'settings.sync.scope.summaryCredentialsOnly' : 'settings.sync.scope.summaryEmpty',
    )
  }
  return t('settings.sync.scope.summarySelected', {
    count: active.length,
    items: formatScopeList(active),
  })
})

const canRunSync = computed(() => {
  const current = status.value
  return (
    current?.configured === true &&
    current.enabled &&
    !current.deviceRevoked &&
    current.targetConfigured &&
    !current.targetMismatch &&
    !current.targetUnsupported
  )
})

const runDisabledReason = computed(() => {
  const current = status.value
  if (!current) return ''
  if (!current.configured) return t('settings.sync.runDisabledNotConfigured')
  if (!current.enabled) return t('settings.sync.runDisabledDisabled')
  if (current.deviceRevoked) return t('settings.sync.runDisabledRevoked')
  if (current.targetUnsupported) return t('settings.sync.runDisabledTargetUnsupported')
  if (!current.targetConfigured) return t('settings.sync.runDisabledTarget')
  if (current.targetMismatch) return t('settings.sync.runDisabledMismatch')
  return ''
})

const showRunHint = computed(
  () => status.value?.configured === true && (!status.value.enabled || status.value.targetUnsupported === true),
)

const runButtonLabel = computed(() => {
  if (running.value) return t('settings.sync.running')
  const current = status.value
  if (current?.lastErrorKey || current?.lastErrorCode) return t('settings.sync.runRetry')
  return t('settings.sync.run')
})

const statusBadgeLabel = computed(() =>
  status.value?.configured ? t('settings.sync.status.configured') : t('settings.sync.status.notConfigured'),
)

const lastErrorText = computed(() => {
  const current = status.value
  if (!current || (!current.lastErrorKey && !current.lastErrorCode)) return ''
  return errorTextForKey(current.lastErrorKey) || t('settings.sync.error.failed')
})

const credentialsDescription = computed(() =>
  includeLocked.value
    ? t('settings.sync.config.includeCredentialsLocked')
    : t('settings.sync.config.includeCredentialsDescription'),
)

const canInvite = computed(() => {
  const current = status.value
  return (
    current?.configured === true &&
    current.enabled &&
    !current.deviceRevoked &&
    current.targetConfigured &&
    !current.targetMismatch &&
    !current.targetUnsupported
  )
})

const inviteDisabledHint = computed(() => {
  const current = status.value
  if (!current || !current.configured || !current.enabled) {
    return t('settings.sync.pairing.inviteDisabledHint')
  }
  if (current.deviceRevoked) return t('settings.sync.status.revoked')
  if (current.targetUnsupported) return t('settings.sync.pairing.inviteDisabledUnsupported')
  if (!current.targetConfigured || current.targetMismatch) {
    return t('settings.sync.pairing.inviteDisabledTarget')
  }
  return ''
})

const joinInputDisabled = computed(() => joining.value || busy.value || joinQrBusy.value)

const joinSubmitDisabled = computed(() => {
  const current = status.value
  if (!current) return true
  return (
    joining.value ||
    busy.value ||
    joinQrBusy.value ||
    current.deviceRevoked ||
    current.targetUnsupported ||
    !current.targetConfigured ||
    current.targetMismatch
  )
})

const joinDisabledHint = computed(() => {
  const current = status.value
  if (!current || current.configured) return ''
  if (current.targetUnsupported) return t('settings.sync.config.enabledUnsupported')
  if (!current.targetConfigured) return t('settings.sync.join.targetRequired')
  return ''
})

const showConflicts = computed(() => {
  const current = status.value
  if (conflicts.value.length > 0) return true
  return current?.configured === true && (current.conflictCount ?? 0) > 0
})

const CONFLICT_COLLECTION_KEYS: Record<string, string> = {
  host: 'settings.sync.conflicts.collections.host',
  group: 'settings.sync.conflicts.collections.group',
  snippet: 'settings.sync.conflicts.collections.snippet',
  snippetGroup: 'settings.sync.conflicts.collections.snippetGroup',
  credential: 'settings.sync.conflicts.collections.credential',
  proxy: 'settings.sync.conflicts.collections.proxy',
  promptRule: 'settings.sync.conflicts.collections.promptRule',
  preference: 'settings.sync.conflicts.collections.preference',
  aiContext: 'settings.sync.conflicts.collections.aiContext',
  aiRules: 'settings.sync.conflicts.collections.aiRules',
  knownHost: 'settings.sync.conflicts.collections.knownHost',
}

const UNNAMED_LABEL_COLLECTION_KEYS = new Set<string>(['aiContext', 'aiRules'])

function conflictCollectionName(collection: string): string {
  const key = CONFLICT_COLLECTION_KEYS[collection]
  return t(key ?? 'settings.sync.conflicts.collections.unknown')
}

function conflictLabel(conflict: ConflictInfo): string {
  const raw = typeof conflict.label === 'string' ? conflict.label.trim() : ''
  if (!raw || raw === conflict.collection) return ''
  return Array.from(raw).slice(0, 120).join('')
}

function conflictDisplayTitle(conflict: ConflictInfo): string {
  const collection = conflictCollectionName(conflict.collection)
  const label = conflictLabel(conflict)
  if (!label) {
    return UNNAMED_LABEL_COLLECTION_KEYS.has(conflict.collection)
      ? collection
      : `${collection} · ${t('settings.sync.conflicts.untitled')}`
  }
  return `${collection} · ${label}`
}

function clearConflictDiffState(): void {
  conflictDiffs.value = {}
  conflictDiffLoadingId.value = null
  conflictDiffErrors.value = {}
}

function conflictDiffValueText(view: ConflictDiffValueView): string {
  if (view.kind === 'raw') return view.value
  const keys: Record<Exclude<ConflictDiffValueView['kind'], 'raw'>, string> = {
    empty: 'empty',
    missing: 'missing',
    deleted: 'deleted',
    redacted: 'redactedValue',
  }
  return t(`settings.sync.conflicts.diff.${keys[view.kind]}`)
}

async function toggleConflictDiff(conflict: ConflictInfo): Promise<void> {
  if (busy.value || !alive) return
  const id = conflict.id
  if (conflictDiffLoadingId.value === id) return
  if (conflictDiffs.value[id]) {
    const nextDiffs = { ...conflictDiffs.value }
    delete nextDiffs[id]
    conflictDiffs.value = nextDiffs
    if (conflictDiffErrors.value[id]) {
      const nextErrors = { ...conflictDiffErrors.value }
      delete nextErrors[id]
      conflictDiffErrors.value = nextErrors
    }
    return
  }
  conflictDiffLoadingId.value = id
  if (conflictDiffErrors.value[id]) {
    const nextErrors = { ...conflictDiffErrors.value }
    delete nextErrors[id]
    conflictDiffErrors.value = nextErrors
  }
  try {
    const diff = await GetSyncConflictDiff(id)
    if (!alive || conflictDiffLoadingId.value !== id) return
    conflictDiffs.value = { ...conflictDiffs.value, [id]: diff }
  } catch (cause) {
    if (!alive) return
    if (decodeAppError(cause)?.messageKey === 'sync.error.conflictNotFound') {
      clearConflictDiffState()
      await refreshAfterAction()
      if (alive) conflictError.value = t('settings.sync.conflicts.diff.stale')
    } else {
      conflictDiffErrors.value = {
        ...conflictDiffErrors.value,
        [id]: syncErrorText(cause, 'settings.sync.conflicts.diff.loadFailed'),
      }
      toast.error(syncErrorSummary(cause, 'settings.sync.conflicts.diff.loadFailed'))
    }
  } finally {
    if (conflictDiffLoadingId.value === id) conflictDiffLoadingId.value = null
  }
}

function scopeOptionLabel(key: SyncScopeKey): string {
  return t(`settings.sync.scope.options.${key}.label`)
}

function scopeOptionDescription(key: SyncScopeKey): string {
  return t(`settings.sync.scope.options.${key}.description`)
}

function formatScopeList(keys: readonly SyncScopeKey[]): string {
  const labels = keys.map((key) => scopeOptionLabel(key))
  const separator = locale.value === 'zh-CN' || locale.value === 'zh-Hant' || locale.value === 'ja-JP' ? '、' : ', '
  return labels.join(separator)
}

function isScopeSelected(key: SyncScopeKey): boolean {
  return scopeSelected.value.includes(key)
}

function toggleScopeOption(key: SyncScopeKey, checked: boolean): void {
  if (scopeDisabled.value) return
  scopeSelected.value = setSyncScopeOption(scopeSelected.value, key, checked)
  scopeError.value = ''
}

function selectAllScope(): void {
  if (scopeDisabled.value) return
  scopeSelected.value = canonicalSyncScope(SYNC_SCOPE_KEYS)
  scopeError.value = ''
}

function resetScopeSelection(): void {
  const current = status.value
  if (scopeDisabled.value || !current) return
  scopeSelected.value = normalizeSyncScope(current.scope)
  scopeError.value = ''
}

function applyStatus(next: Status, syncForm: boolean): void {
  const previous = status.value

  const wasScopeDirty = previous != null && !sameSyncScope(scopeSelected.value, previous.scope)
  status.value = next
  if (!syncForm) {
    if (!wasScopeDirty) {
      scopeSelected.value = normalizeSyncScope(next.scope)
      scopeError.value = ''
    }
    if (next.configured) enabled.value = next.enabled
    return
  }
  scopeSelected.value = normalizeSyncScope(next.scope)
  scopeError.value = ''
  if (next.configured) {
    enabled.value = next.enabled
    includeCredentials.value = next.includeCredentials
    autoSync.value = next.autoSync
  } else {
    enabled.value = false
    includeCredentials.value = false
    autoSync.value = true
  }
}

async function onSyncEnabledChange(value: boolean): Promise<void> {
  const current = status.value
  if (!current || busy.value) return
  actionError.value = ''
  formError.value = ''
  formSuccess.value = ''
  if (value) {
    enabled.value = true
    if (!current.configured || enabledDisabled.value) return
    togglingSync.value = true
    try {
      const next = await ConfigureSync({
        enabled: true,
        includeCredentials: current.includeCredentials,
        autoSync: current.autoSync,
        scope: normalizeSyncScope(current.scope),
        deviceName: current.deviceName ?? '',
      })
      if (!alive) return
      applyStatus(next, false)
    } catch (cause) {
      if (!alive) return
      enabled.value = false
      actionError.value = syncErrorText(cause, 'settings.sync.status.toggleFailed')
      toast.error(syncErrorSummary(cause, 'settings.sync.status.toggleFailed'))
    } finally {
      if (alive) togglingSync.value = false
    }
    return
  }
  enabled.value = false
  if (!current.configured || current.enabled !== true) return
  togglingSync.value = true
  try {
    const next = await ConfigureSync({
      enabled: false,
      includeCredentials: current.includeCredentials,
      autoSync: current.autoSync,
      scope: normalizeSyncScope(current.scope),
      deviceName: current.deviceName ?? '',
    })
    if (!alive) return
    applyStatus(next, false)
  } catch (cause) {
    if (!alive) return
    enabled.value = true
    actionError.value = syncErrorText(cause, 'settings.sync.status.toggleFailed')
    toast.error(syncErrorSummary(cause, 'settings.sync.status.toggleFailed'))
  } finally {
    if (alive) togglingSync.value = false
  }
}

async function refreshConflictsQuietly(): Promise<void> {
  try {
    const list = await ListSyncConflicts()
    if (alive) {
      conflicts.value = list ?? []
      clearConflictDiffState()
    }
  } catch {}
}

async function refreshAfterAction(): Promise<void> {
  try {
    const next = await GetSyncStatus()
    if (alive) applyStatus(next, false)
  } catch {}
  await refreshConflictsQuietly()
}

async function initialLoad(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [next, list] = await Promise.all([GetSyncStatus(), ListSyncConflicts()])
    if (!alive) return
    applyStatus(next, true)
    conflicts.value = list ?? []
    joinCode.value = ''
    joinError.value = ''
    actionError.value = ''
    conflictError.value = ''
    formError.value = ''
    formSuccess.value = ''
  } catch (cause) {
    if (alive) loadError.value = syncErrorText(cause, 'settings.sync.loadFailed')
  } finally {
    loading.value = false
  }
}

async function saveConfig(): Promise<void> {
  const current = status.value
  if (!current || formDisabled.value || (!current.configured && props.defaultDeviceName === null)) return
  if (targetUnsupported.value) {
    formError.value = t('settings.sync.error.targetUnsupported')
    return
  }
  formError.value = ''
  formSuccess.value = ''
  scopeError.value = ''

  if (scopeSelected.value.length === 0 && !effectiveIncludeCredentials.value) {
    scopeError.value = t('settings.sync.scope.errorRequired')
    return
  }

  if (!current.configured) {
    if (!current.targetConfigured) {
      formError.value = t('settings.sync.error.targetNotConfigured')
      return
    }
    if (!enabled.value) {
      formError.value = t('settings.sync.config.enableRequired')
      return
    }
  }

  const payload: ConfigureInput = current.configured
    ? {
        enabled: enabled.value,
        includeCredentials: current.includeCredentials,
        autoSync: autoSync.value,
        scope: canonicalSyncScope(scopeSelected.value),
        deviceName: current.deviceName ?? '',
      }
    : {
        enabled: enabled.value,
        includeCredentials: includeCredentials.value,
        autoSync: autoSync.value,
        scope: canonicalSyncScope(scopeSelected.value),
        deviceName: props.defaultDeviceName?.trim() ?? '',
      }

  if (!current.configured) {
    pendingSave.value = payload
    saveConfirmOpen.value = true
    return
  }
  await performConfigureSave(payload)
}

async function performConfigureSave(payload: ConfigureInput): Promise<void> {
  if (saving.value) return
  saving.value = true
  formError.value = ''
  formSuccess.value = ''
  try {
    const next = await ConfigureSync(payload)
    if (!alive) return
    saveConfirmOpen.value = false
    pendingSave.value = null
    applyStatus(next, true)
    formSuccess.value = t(next.enabled ? 'settings.sync.config.enabledSaved' : 'settings.sync.config.saved')
    toast.success(formSuccess.value)
    await refreshConflictsQuietly()
  } catch (cause) {
    if (!alive) return
    saveConfirmOpen.value = false
    pendingSave.value = null
    formError.value = syncErrorText(cause, 'settings.sync.config.saveFailed')
    toast.error(syncErrorSummary(cause, 'settings.sync.config.saveFailed'))
  } finally {
    saving.value = false
  }
}

function closeSaveConfirm(): void {
  if (saving.value) return
  saveConfirmOpen.value = false
  pendingSave.value = null
  formError.value = ''
}

function confirmDirectSave(): void {
  const payload = pendingSave.value
  if (!payload || saving.value) return
  void performConfigureSave(payload)
}

function goJoinFromConfirm(): void {
  if (saving.value) return
  saveConfirmOpen.value = false
  pendingSave.value = null
  formError.value = ''
  void nextTick(() => {
    const card = joinCardEl.value
    if (!card) return
    card.scrollIntoView?.({ block: 'center', behavior: 'smooth' })
    const input = card.querySelector('input')
    if (input instanceof HTMLInputElement) {
      input.focus({ preventScroll: true })
    }
  })
}

async function runSyncNow(): Promise<void> {
  if (!canRunSync.value || busy.value) return
  running.value = true
  actionError.value = ''
  try {
    const result = await SyncNow()
    if (!alive) return
    toast.success(
      t('settings.sync.runSuccess', {
        pushed: result.pushed,
        pulled: result.pulled,
        pending: result.pending,
        conflicts: result.conflicts,
      }),
    )
    await refreshAfterAction()
  } catch (cause) {
    if (!alive) return
    actionError.value = syncErrorText(cause, 'settings.sync.runFailed')
    toast.error(syncErrorSummary(cause, 'settings.sync.runFailed'))
    await refreshAfterAction()
  } finally {
    running.value = false
  }
}

async function submitJoin(): Promise<void> {
  const current = status.value
  if (!current || joining.value || busy.value || joinQrBusy.value) return
  const code = joinCode.value.trim()
  if (!code) {
    joinError.value = t('settings.sync.join.codeRequired')
    return
  }
  joining.value = true
  joinError.value = ''
  joinQrError.value = ''
  actionError.value = ''
  try {
    const next = await JoinSync(code)
    if (!alive) return
    joinCode.value = ''
    joinQrError.value = ''
    applyStatus(next, true)
    toast.success(t('settings.sync.join.success'))
    await refreshConflictsQuietly()

    try {
      const result = await SyncNow()
      if (!alive) return
      toast.success(
        t('settings.sync.runSuccess', {
          pushed: result.pushed,
          pulled: result.pulled,
          pending: result.pending,
          conflicts: result.conflicts,
        }),
      )
      await refreshAfterAction()
    } catch (cause) {
      if (!alive) return
      actionError.value = syncErrorText(cause, 'settings.sync.join.syncFailed')
      toast.error(syncErrorSummary(cause, 'settings.sync.join.syncFailed'))
      await refreshAfterAction()
    }
  } catch (cause) {
    if (!alive) return
    joinError.value = syncErrorText(cause, 'settings.sync.join.failed')
    toast.error(syncErrorSummary(cause, 'settings.sync.join.failed'))
  } finally {
    joining.value = false
  }
}

function syncQrErrorText(error: unknown): string {
  const code = error instanceof Error ? error.message : ''
  if (code === 'sync_qr_image_too_large') return t('shell.otp.scanImageTooLarge')
  if (code === 'sync_qr_not_found') return t('shell.otp.scanNotFound')
  if (code === 'sync_qr_invalid_code') return t('settings.sync.join.failed')
  return t('shell.otp.scanFailed')
}

function openJoinQrImport(): void {
  if (joinInputDisabled.value) return
  joinQrInput.value?.click()
}

function onJoinQrFileChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0] ?? null

  input.value = ''
  if (file) void importJoinQrImage(file)
}

async function importJoinQrImage(file: Blob): Promise<void> {
  if (joinInputDisabled.value) return
  const epoch = ++joinQrEpoch
  joinQrBusy.value = true
  joinQrError.value = ''
  joinError.value = ''
  try {
    const code = await decodeSyncInviteQrImage(file)
    if (!alive || epoch !== joinQrEpoch) return

    joinCode.value = code
  } catch (cause) {
    if (!alive || epoch !== joinQrEpoch) return
    joinQrError.value = syncQrErrorText(cause)
  } finally {
    if (epoch === joinQrEpoch) joinQrBusy.value = false
  }
}

function clearInviteExpiryTimer(): void {
  if (inviteExpiryTimer === undefined) return
  window.clearTimeout(inviteExpiryTimer)
  inviteExpiryTimer = undefined
}

function clearInviteCode(): void {
  clearInviteExpiryTimer()
  inviteCode.value = ''
  inviteExpiresAt.value = ''
  inviteCopied.value = false
  inviteCopyError.value = ''
}

function scheduleInviteExpiry(expiresAt: string): void {
  clearInviteExpiryTimer()
  const deadline = Date.parse(expiresAt)
  if (!Number.isFinite(deadline)) return
  const delay = deadline - Date.now()

  if (delay <= 0) return
  inviteExpiryTimer = window.setTimeout(
    () => {
      inviteExpiryTimer = undefined
      if (!alive || !inviteDialogOpen.value || inviteBusy.value) return
      clearInviteCode()
    },
    Math.min(delay, 2_147_483_647),
  )
}

function openInviteDialog(): void {
  if (!canInvite.value || busy.value) return
  inviteName.value = ''
  inviteError.value = ''
  clearInviteCode()
  inviteDialogOpen.value = true
}

function closeInviteDialog(): void {
  if (inviteBusy.value) return
  inviteDialogOpen.value = false
}

async function generateInvite(): Promise<void> {
  if (inviteBusy.value) return
  const nameErrorKey = validateDeviceName(inviteName.value)
  if (nameErrorKey) {
    inviteError.value = t(nameErrorKey)
    return
  }
  const name = inviteName.value.trim()

  clearInviteCode()
  inviteBusy.value = true
  inviteError.value = ''
  inviteCopyError.value = ''
  inviteCopied.value = false
  try {
    const invite = await CreateSyncInvite(name)
    if (!alive) return
    inviteCode.value = invite.code
    inviteExpiresAt.value = invite.expiresAt
    scheduleInviteExpiry(invite.expiresAt)
  } catch (cause) {
    if (!alive) return
    inviteError.value = syncErrorText(cause, 'settings.sync.invite.failed')
    toast.error(syncErrorSummary(cause, 'settings.sync.invite.failed'))
  } finally {
    inviteBusy.value = false
  }
}

async function copyInviteCode(): Promise<void> {
  const code = inviteCode.value
  if (!code) return
  inviteCopyError.value = ''
  try {
    if (typeof navigator === 'undefined' || !navigator.clipboard?.writeText) {
      throw new Error('clipboard unavailable')
    }
    await navigator.clipboard.writeText(code)
    if (!alive) return
    inviteCopied.value = true
    toast.success(t('settings.sync.invite.copied'))
  } catch {
    if (!alive) return
    inviteCopied.value = false
    inviteCopyError.value = t('settings.sync.invite.copyFailed')
  }
}

function openRevokeDialog(device: DeviceInfo): void {
  if (device.self || device.revoked || busy.value) return
  revokeError.value = ''
  revokeTarget.value = device
  revokeDialogOpen.value = true
}

function closeRevokeDialog(): void {
  if (revoking.value) return
  revokeDialogOpen.value = false
}

async function confirmRevoke(): Promise<void> {
  const target = revokeTarget.value
  if (!target || revoking.value || busy.value) return
  revoking.value = true
  revokeError.value = ''
  try {
    await RevokeSyncDevice(target.deviceId)
    if (!alive) return
    revokeDialogOpen.value = false
    toast.success(t('settings.sync.revoke.success'))
    await refreshAfterAction()
  } catch (cause) {
    if (!alive) return
    revokeError.value = syncErrorText(cause, 'settings.sync.revoke.failed')
    toast.error(syncErrorSummary(cause, 'settings.sync.revoke.failed'))
  } finally {
    revoking.value = false
  }
}

function openResetDialog(): void {
  if (!status.value?.configured || busy.value) return
  resetError.value = ''
  resetDialogOpen.value = true
}

function closeResetDialog(): void {
  if (resetting.value) return
  resetDialogOpen.value = false
  resetError.value = ''
}

async function confirmReset(): Promise<void> {
  if (!status.value?.configured || resetting.value || busy.value) return
  resetting.value = true
  resetError.value = ''
  try {
    const next = await ResetLocalSync()
    if (!alive) return
    resetDialogOpen.value = false
    saveConfirmOpen.value = false
    pendingSave.value = null
    joinCode.value = ''
    joinError.value = ''
    joinQrError.value = ''
    actionError.value = ''
    conflictError.value = ''
    formError.value = ''
    formSuccess.value = ''
    applyStatus(next, true)
    toast.success(t('settings.sync.reset.success'))
    await refreshConflictsQuietly()
  } catch (cause) {
    if (!alive) return
    resetError.value = syncErrorText(cause, 'settings.sync.reset.failed')
    toast.error(syncErrorSummary(cause, 'settings.sync.reset.failed'))
  } finally {
    if (alive) resetting.value = false
  }
}

async function resolveConflict(conflict: ConflictInfo, keep: boolean): Promise<void> {
  if (busy.value) return
  conflictError.value = ''
  clearConflictDiffState()
  conflictBusyId.value = conflict.id
  try {
    try {
      await ResolveSyncConflict(conflict.id, keep)
    } catch (cause) {
      if (alive) {
        conflictError.value = syncErrorText(cause, 'settings.sync.conflicts.failed')
        toast.error(syncErrorSummary(cause, 'settings.sync.conflicts.failed'))
      }
      await refreshAfterAction()
      return
    }
    if (keep) {
      try {
        await SyncNow()
        if (alive) toast.success(t('settings.sync.conflicts.kept'))
      } catch (cause) {
        if (alive) {
          const fallback = t('settings.sync.conflicts.keepSyncFailed')
          const reason = syncErrorText(cause, 'settings.sync.conflicts.keepSyncFailed')
          conflictError.value = reason === fallback ? fallback : `${fallback} ${reason}`
          toast.error(syncErrorSummary(cause, 'settings.sync.conflicts.keepSyncFailed'))
        }
      }
    } else if (alive) {
      toast.success(t('settings.sync.conflicts.discarded'))
    }
    await refreshAfterAction()
  } finally {
    conflictBusyId.value = null
  }
}

let alive = true

watch([() => props.storageRevision, busy, loading], async ([revision, acting, loadingStatus]) => {
  if (acting || loadingStatus || revision === checkedStorageRevision) return
  checkedStorageRevision = revision
  checkingStorage.value = true
  try {
    const next = await GetSyncStatus()
    if (!alive || revision !== props.storageRevision) return
    applyStatus(next, status.value === null)
    loadError.value = ''
  } catch (cause) {
    if (alive && revision === props.storageRevision) {
      loadError.value = syncErrorText(cause, 'settings.sync.loadFailed')
    }
  } finally {
    checkingStorage.value = false
  }
})

watch(joinCode, () => {
  if (joinQrError.value) joinQrError.value = ''
})

watch(effectiveIncludeCredentials, () => {
  if (scopeError.value) scopeError.value = ''
})

watch(inviteDialogOpen, (open) => {
  if (open) return
  inviteName.value = ''
  inviteError.value = ''
  clearInviteCode()
})

watch(revokeDialogOpen, (open) => {
  if (open) return
  revokeTarget.value = null
  revokeError.value = ''
})

watch(resetDialogOpen, (open) => {
  if (open) return
  resetError.value = ''
})

onMounted(() => {
  alive = true
  void initialLoad()
})

onBeforeUnmount(() => {
  alive = false
  joinQrEpoch++
  joinQrBusy.value = false

  clearInviteExpiryTimer()
  inviteDialogOpen.value = false
  revokeDialogOpen.value = false
  resetDialogOpen.value = false
  resetting.value = false
  resetError.value = ''
  saveConfirmOpen.value = false
  pendingSave.value = null
  inviteCode.value = ''
  inviteExpiresAt.value = ''
  inviteName.value = ''
  inviteError.value = ''
  inviteCopyError.value = ''
  inviteCopied.value = false
  joinCode.value = ''
  joinError.value = ''
  joinQrError.value = ''
  revokeTarget.value = null
  revokeError.value = ''
  scopeError.value = ''
  clearConflictDiffState()
})
</script>

<template>
  <div class="flex min-w-0 flex-col gap-5" data-sync-settings>
    <div
      v-if="loading"
      class="settings-card flex items-center justify-center gap-2 rounded-xl border border-solid border-qt-border px-4 py-10 text-xs text-qt-muted [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
      role="status"
      aria-live="polite"
      data-sync-loading
    >
      <Loader2 class="size-4 shrink-0 animate-spin" aria-hidden="true" />
      <span>{{ t('settings.sync.loading') }}</span>
    </div>

    <div
      v-else-if="loadError"
      class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-4 py-5 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
      data-sync-load-error
    >
      <QtermFormMessage variant="error" role="alert">{{ loadError }}</QtermFormMessage>
      <div>
        <QtermButton type="button" variant="outline" size="sm" data-sync-retry @click="initialLoad">
          <RefreshCw class="size-3.5 shrink-0" aria-hidden="true" />
          {{ t('settings.sync.retry') }}
        </QtermButton>
      </div>
    </div>

    <template v-else-if="status">
      <section class="flex min-w-0 flex-col gap-3" data-sync-status>
        <QtermSettingsSectionHeader
          :label="t('settings.sync.status.title')"
          :description="t('settings.sync.status.description')"
        />
        <p v-if="!status.configured" class="m-0 max-w-[760px] text-xs leading-5 text-qt-muted" data-sync-intro>
          {{ t('settings.sync.status.notConfiguredHint') }}
        </p>
        <p
          v-else-if="!enabled"
          class="m-0 text-xs leading-5"
          :class="enabledDisabled ? 'text-qt-warning' : 'text-qt-muted'"
          data-sync-disabled-hint
        >
          {{ enabledDisabled ? enabledBlockedHint : t('settings.sync.status.disabledHint') }}
        </p>

        <section
          v-if="!status.configured"
          ref="joinCardEl"
          class="settings-card flex min-w-0 flex-col gap-2 rounded-xl border border-solid border-qt-border px-3.5 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
          data-sync-join
        >
          <div>
            <h4 class="m-0 text-sm font-medium text-qt-text">
              {{ t('settings.sync.pairing.joinLabel') }}
            </h4>
            <p class="m-0 mt-1 max-w-[560px] text-xs leading-5 text-qt-muted">
              {{ t('settings.sync.pairing.joinDescription') }}
            </p>
          </div>
          <p
            v-if="joinDisabledHint"
            class="m-0 max-w-[560px] text-xs leading-5 text-qt-warning"
            data-sync-join-disabled-hint
          >
            {{ joinDisabledHint }}
          </p>
          <form class="flex flex-wrap items-start gap-2" novalidate @submit.prevent="submitJoin">
            <div class="flex min-w-[220px] flex-1 flex-col gap-1">
              <Label for="sync-join-code" class="sr-only">{{ t('settings.sync.join.codeLabel') }}</Label>
              <QtermInput
                id="sync-join-code"
                v-model="joinCode"
                :disabled="joinInputDisabled"
                :placeholder="t('settings.sync.join.codePlaceholder')"
                autocomplete="off"
                autocorrect="off"
                autocapitalize="off"
                spellcheck="false"
                :aria-invalid="Boolean(joinError)"
                class="w-full"
                data-sync-join-code
              />
            </div>
            <QtermButton
              type="submit"
              variant="secondary"
              size="sm"
              :disabled="joinSubmitDisabled"
              data-sync-join-submit
            >
              <Loader2 v-if="joining" class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
              <Link2 v-else class="size-3.5 shrink-0" aria-hidden="true" />
              {{ joining ? t('settings.sync.join.submitting') : t('settings.sync.join.submit') }}
            </QtermButton>
            <QtermButton
              type="button"
              variant="outline"
              size="sm"
              :disabled="joinInputDisabled"
              data-sync-join-qr-import
              @click="openJoinQrImport"
            >
              <Loader2 v-if="joinQrBusy" class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
              <ScanLine v-else class="size-3.5 shrink-0" aria-hidden="true" />
              {{ t('shell.otp.scan') }}
            </QtermButton>
            <input
              ref="joinQrInput"
              class="hidden"
              type="file"
              accept="image/*"
              tabindex="-1"
              aria-hidden="true"
              data-sync-join-qr-input
              @change="onJoinQrFileChange"
            />
          </form>
          <QtermFormMessage v-if="joinError" variant="error" role="alert" data-sync-join-error>
            {{ joinError }}
          </QtermFormMessage>
          <QtermFormMessage v-if="joinQrError" variant="error" role="alert" data-sync-join-qr-error>
            {{ joinQrError }}
          </QtermFormMessage>
        </section>
        <div
          class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
        >
          <div class="flex flex-wrap items-start justify-between gap-3 px-3.5 py-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-1.5">
                <span
                  class="inline-flex items-center gap-1 rounded-full border border-solid border-qt-border px-2 py-0.5 text-xs font-medium text-qt-text"
                  data-sync-status-badge
                >
                  <CloudCog class="size-3.5 shrink-0" aria-hidden="true" />
                  {{ statusBadgeLabel }}
                </span>
                <span
                  v-if="status.configured"
                  class="rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="
                    targetUnsupported
                      ? 'bg-qt-danger/10 text-qt-danger'
                      : status.enabled
                        ? 'bg-qt-success/10 text-qt-success'
                        : 'bg-qt-warning/10 text-qt-warning'
                  "
                  data-sync-enabled-badge
                >
                  {{
                    targetUnsupported
                      ? t('settings.sync.status.targetUnsupportedBadge')
                      : status.enabled
                        ? t('settings.sync.status.enabled')
                        : t('settings.sync.status.disabled')
                  }}
                </span>
              </div>
            </div>
            <div class="flex shrink-0 flex-wrap items-center justify-end gap-2">
              <div class="flex items-center gap-2" data-sync-enabled-row>
                <span class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.config.enabled') }}</span>
                <QtermSwitch
                  id="sync-enabled"
                  :model-value="enabled"
                  :disabled="busy || (!enabled && enabledDisabled)"
                  :aria-label="t('settings.sync.config.enabled')"
                  data-sync-enabled
                  @update:model-value="(value) => onSyncEnabledChange(value === true)"
                />
              </div>
              <QtermButton
                type="button"
                size="sm"
                :disabled="!canRunSync || busy"
                :title="runDisabledReason || undefined"
                data-sync-run
                @click="runSyncNow"
              >
                <Loader2 v-if="running" class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
                <RefreshCw v-else class="size-3.5 shrink-0" aria-hidden="true" />
                {{ runButtonLabel }}
              </QtermButton>
              <QtermButton
                v-if="status.configured"
                type="button"
                size="sm"
                variant="outline"
                :disabled="!canInvite || busy"
                :title="inviteDisabledHint || undefined"
                data-sync-invite-create-top
                @click="openInviteDialog"
              >
                <UserPlus class="size-3.5 shrink-0" aria-hidden="true" />
                {{ t('settings.sync.pairing.inviteCreate') }}
              </QtermButton>
            </div>
          </div>

          <div
            v-if="!status.targetConfigured && !targetUnsupported"
            class="mx-3.5 mb-3 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            data-sync-target-not-configured
          >
            <CircleAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0 min-w-0">{{ t('settings.sync.status.targetNotConfigured') }}</p>
          </div>

          <div
            v-if="targetUnsupported"
            class="mx-3.5 mb-3 flex items-start gap-2 rounded-lg border border-solid border-qt-danger/40 bg-qt-danger/10 px-3 py-2.5 text-xs leading-5 text-qt-text"
            data-sync-target-unsupported
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-danger" aria-hidden="true" />
            <p class="m-0 min-w-0">{{ t('settings.sync.status.targetUnsupported') }}</p>
          </div>

          <div
            v-if="status.configured && status.targetMismatch"
            class="mx-3.5 mb-3 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            data-sync-target-mismatch
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0 min-w-0">{{ t('settings.sync.status.targetMismatch') }}</p>
          </div>

          <div
            v-if="status.deviceRevoked"
            class="mx-3.5 mb-3 flex items-start gap-2 rounded-lg border border-solid border-qt-danger/40 bg-qt-danger/10 px-3 py-2.5 text-xs leading-5 text-qt-text"
            data-sync-revoked
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-danger" aria-hidden="true" />
            <p class="m-0 min-w-0">{{ t('settings.sync.status.revoked') }}</p>
          </div>

          <dl
            v-if="status.configured"
            class="m-0 grid grid-cols-2 gap-x-4 gap-y-3 border-t border-solid border-t-qt-divider px-3.5 py-3 sm:grid-cols-3"
            data-sync-status-details
          >
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.deviceNameLabel') }}</dt>
              <dd class="m-0 mt-0.5 break-words text-sm text-qt-text" data-sync-device-summary>
                {{ status.deviceName || '—' }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.lastSyncLabel') }}</dt>
              <dd class="m-0 mt-0.5 text-sm text-qt-text" data-sync-last-sync>
                {{ formatTimestamp(status.lastSyncAt) }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">
                {{ t('settings.sync.status.lastAttemptLabel') }}
              </dt>
              <dd class="m-0 mt-0.5 text-sm text-qt-text" data-sync-last-attempt>
                {{ formatTimestamp(status.lastAttemptAt) }}
              </dd>
            </div>
            <div class="min-w-0" data-sync-scope-summary>
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.scope.title') }}</dt>
              <dd class="m-0 mt-0.5 break-words text-sm text-qt-text">{{ statusScopeSummary }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.pendingLabel') }}</dt>
              <dd class="m-0 mt-0.5 text-sm text-qt-text" data-sync-pending>{{ status.pendingOutbox }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.conflictsLabel') }}</dt>
              <dd class="m-0 mt-0.5 text-sm text-qt-text" data-sync-conflict-count>
                {{ status.conflictCount }}
              </dd>
            </div>
            <div class="col-span-2 min-w-0 sm:col-span-3" data-sync-last-error>
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.lastErrorLabel') }}</dt>
              <dd
                class="m-0 mt-0.5 whitespace-pre-wrap break-words text-sm"
                :class="lastErrorText ? 'text-qt-danger' : 'text-qt-muted'"
              >
                {{ lastErrorText || '—' }}
              </dd>
            </div>
          </dl>

          <p v-if="showRunHint" class="m-0 px-3.5 pb-3 text-xs leading-5 text-qt-muted" data-sync-run-hint>
            {{ runDisabledReason }}
          </p>

          <QtermFormMessage v-if="actionError" variant="error" role="alert" class="mx-3.5 mb-3" data-sync-action-error>
            {{ actionError }}
          </QtermFormMessage>

          <div
            v-if="status.configured"
            class="flex flex-wrap items-center justify-between gap-3 border-t border-solid border-t-qt-divider px-3.5 py-3"
            data-sync-reset-row
          >
            <div class="min-w-0 flex-1">
              <p class="m-0 text-sm font-medium text-qt-text">
                {{ t('settings.sync.reset.entryTitle') }}
              </p>
              <p class="m-0 mt-0.5 max-w-[640px] text-xs leading-5 text-qt-muted">
                {{ t('settings.sync.reset.entryDescription') }}
              </p>
            </div>
            <QtermButton
              type="button"
              size="sm"
              variant="outline"
              :disabled="busy"
              data-sync-reset
              @click="openResetDialog"
            >
              <RotateCcw class="size-3.5 shrink-0" aria-hidden="true" />
              {{ t('settings.sync.reset.entryButton') }}
            </QtermButton>
          </div>
        </div>
      </section>

      <section v-if="enabled" class="flex min-w-0 flex-col gap-3" data-sync-details>
        <QtermSettingsSectionHeader
          :label="t('settings.sync.config.settingsTitle')"
          :description="t('settings.sync.config.settingsDescription')"
        />
        <section class="flex min-w-0 flex-col gap-3" data-sync-config>
          <form
            class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
            novalidate
            data-sync-config-form
            @submit.prevent="saveConfig"
          >
            <fieldset class="m-0 flex min-w-0 flex-col border-0 p-0" :disabled="formDisabled">
              <QtermSettingsRow layout="stacked" :label="t('settings.sync.scope.title')" data-sync-scope>
                <template #description>
                  <span class="block text-xs leading-5 text-qt-muted">{{ t('settings.sync.scope.description') }}</span>
                  <span class="mt-1.5 block text-xs leading-5 text-qt-muted">{{
                    t('settings.sync.scope.credentials')
                  }}</span>
                  <span class="mt-1.5 block text-xs leading-5 text-qt-warning">{{
                    t('settings.sync.scope.excluded')
                  }}</span>
                </template>
                <div class="flex min-w-0 flex-col gap-2.5">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <span class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.scope.optionsAria') }}</span>
                    <div class="flex flex-wrap items-center gap-2">
                      <QtermButton
                        type="button"
                        size="sm"
                        variant="outline"
                        :disabled="scopeDisabled || isAllScopeSelected"
                        data-sync-scope-select-all
                        @click="selectAllScope"
                      >
                        {{ t('settings.sync.scope.selectAll') }}
                      </QtermButton>
                      <QtermButton
                        type="button"
                        size="sm"
                        variant="outline"
                        :disabled="scopeDisabled || !scopeDirty"
                        data-sync-scope-reset
                        @click="resetScopeSelection"
                      >
                        {{ t('settings.sync.scope.reset') }}
                      </QtermButton>
                    </div>
                  </div>
                  <div
                    class="grid gap-2 sm:grid-cols-2"
                    role="group"
                    :aria-label="t('settings.sync.scope.optionsAria')"
                    :aria-describedby="scopeError ? 'sync-scope-error' : undefined"
                    data-sync-scope-options
                  >
                    <label
                      v-for="key in SYNC_SCOPE_KEYS"
                      :key="key"
                      class="flex items-start gap-2.5 rounded-lg border border-solid px-3 py-2.5 transition-colors focus-within:ring-2 focus-within:ring-qt-accent/40"
                      :class="[
                        isScopeSelected(key) ? 'border-qt-accent bg-qt-accent/10' : 'border-qt-border',
                        scopeDisabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer hover:border-qt-accent/50',
                      ]"
                    >
                      <QtermCheckbox
                        :model-value="isScopeSelected(key)"
                        :disabled="scopeDisabled"
                        :aria-label="scopeOptionLabel(key)"
                        :data-sync-scope-option="key"
                        data-sync-scope-checkbox
                        class="mt-0.5"
                        @update:model-value="(checked) => toggleScopeOption(key, checked === true)"
                      />
                      <span class="min-w-0">
                        <span class="block text-sm font-medium text-qt-text">{{ scopeOptionLabel(key) }}</span>
                        <span class="mt-0.5 block break-words text-xs leading-5 text-qt-muted">{{
                          scopeOptionDescription(key)
                        }}</span>
                      </span>
                    </label>
                  </div>
                  <p
                    v-if="scopeDirty && !scopeDisabled && !scopeError"
                    class="m-0 text-xs leading-5 text-qt-warning"
                    role="status"
                    data-sync-scope-unsaved
                  >
                    {{ t('settings.sync.scope.unsaved') }}
                  </p>
                  <p
                    v-if="isScopeEmpty && effectiveIncludeCredentials"
                    class="m-0 flex items-start gap-1.5 text-xs leading-5 text-qt-muted"
                    data-sync-scope-only-credentials
                  >
                    <CircleAlert class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ t('settings.sync.scope.onlyCredentialsHint') }}</span>
                  </p>
                  <p
                    v-else-if="isScopeEmpty && !scopeError"
                    class="m-0 text-xs leading-5 text-qt-warning"
                    data-sync-scope-empty-hint
                  >
                    {{ t('settings.sync.scope.summaryEmpty') }}
                  </p>
                  <p
                    v-if="scopeError"
                    id="sync-scope-error"
                    class="m-0 text-xs leading-5 text-qt-danger"
                    role="alert"
                    data-sync-scope-error
                  >
                    {{ scopeError }}
                  </p>
                </div>
              </QtermSettingsRow>

              <QtermSettingsRow
                :label="t('settings.sync.config.includeCredentials')"
                :description="credentialsDescription"
                for-id="sync-include-credentials"
                data-sync-include-credentials-row
              >
                <template #control>
                  <QtermSwitch
                    id="sync-include-credentials"
                    v-model="includeCredentials"
                    :disabled="includeDisabled"
                    :aria-label="t('settings.sync.config.includeCredentials')"
                    data-sync-include-credentials
                  />
                </template>
              </QtermSettingsRow>

              <QtermSettingsRow
                :label="t('settings.sync.config.autoSync')"
                :description="t('settings.sync.config.autoSyncDescription')"
                for-id="sync-auto-sync"
                data-sync-auto-sync-row
              >
                <template #control>
                  <QtermSwitch
                    id="sync-auto-sync"
                    v-model="autoSync"
                    :disabled="formDisabled"
                    :aria-label="t('settings.sync.config.autoSync')"
                    data-sync-auto-sync
                  />
                </template>
              </QtermSettingsRow>
            </fieldset>

            <div class="flex flex-col gap-2 border-t border-solid border-t-qt-divider px-3.5 py-3">
              <QtermFormMessage v-if="formError" variant="error" role="alert" data-sync-form-error>
                {{ formError }}
              </QtermFormMessage>
              <QtermFormMessage v-if="formSuccess && !formError" variant="success" role="status" data-sync-form-success>
                {{ formSuccess }}
              </QtermFormMessage>
              <div class="flex justify-end">
                <QtermButton type="submit" :disabled="saveDisabled" data-sync-save>
                  <Loader2 v-if="saving" class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
                  {{ saving ? t('settings.sync.config.saving') : t('settings.sync.config.save') }}
                </QtermButton>
              </div>
            </div>
          </form>
        </section>

        <section v-if="status.configured" class="flex min-w-0 flex-col gap-3" data-sync-devices-manage>
          <QtermSettingsSectionHeader
            :label="t('settings.sync.devices.manageTitle')"
            :description="t('settings.sync.devices.manageDescription')"
          />
          <div class="flex min-w-0 flex-col gap-3" data-sync-pairing>
            <div
              class="settings-card flex flex-wrap items-center justify-between gap-3 rounded-xl border border-solid border-qt-border px-3.5 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
            >
              <div class="min-w-0 flex-1">
                <h4 class="m-0 text-sm font-medium text-qt-text">
                  {{ t('settings.sync.pairing.inviteLabel') }}
                </h4>
                <p class="m-0 mt-1 max-w-[560px] text-xs leading-5 text-qt-muted">
                  {{ t('settings.sync.pairing.inviteDescription') }}
                </p>
                <p
                  v-if="!canInvite"
                  class="m-0 mt-1 max-w-[560px] text-xs leading-5 text-qt-muted"
                  data-sync-invite-disabled-hint
                >
                  {{ inviteDisabledHint }}
                </p>
              </div>
              <QtermButton
                type="button"
                variant="outline"
                size="sm"
                :disabled="!canInvite || busy"
                data-sync-invite-create
                @click="openInviteDialog"
              >
                <UserPlus class="size-3.5 shrink-0" aria-hidden="true" />
                {{ t('settings.sync.pairing.inviteCreate') }}
              </QtermButton>
            </div>
          </div>

          <div class="flex min-w-0 flex-col gap-3" data-sync-devices>
            <QtermEmptyState
              v-if="!devices.length"
              variant="outlined"
              class="min-h-[120px] py-6"
              :icon="MonitorSmartphone"
              :title="t('settings.sync.devices.emptyTitle')"
              :description="t('settings.sync.devices.empty')"
              data-sync-devices-empty
            />
            <div
              v-else
              class="settings-card overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
            >
              <ul class="m-0 flex list-none flex-col p-0">
                <li
                  v-for="device in devices"
                  :key="device.deviceId"
                  class="flex flex-wrap items-center justify-between gap-2 border-b border-solid border-b-qt-divider px-3.5 py-3 last:border-b-0"
                  data-sync-device
                >
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="break-words text-sm font-medium text-qt-text">{{ device.name }}</span>
                      <span
                        v-if="device.self"
                        class="rounded-full border border-solid border-qt-border px-2 py-0.5 text-xs leading-none text-qt-muted"
                        data-sync-device-self
                      >
                        {{ t('settings.sync.devices.thisDevice') }}
                      </span>
                      <span
                        v-if="device.revoked"
                        class="rounded-full border border-solid border-qt-danger/40 bg-qt-danger/10 px-2 py-0.5 text-xs leading-none text-qt-danger"
                        data-sync-device-revoked
                      >
                        {{ t('settings.sync.devices.revoked') }}
                      </span>
                    </div>
                    <p
                      v-if="device.revoked && device.revokedAt"
                      class="m-0 mt-1 text-xs leading-5 text-qt-muted"
                      data-sync-device-revoked-at
                    >
                      {{ t('settings.sync.devices.revokedAt', { time: formatTimestamp(device.revokedAt) }) }}
                    </p>
                    <p
                      v-else-if="device.createdAt"
                      class="m-0 mt-1 text-xs leading-5 text-qt-muted"
                      data-sync-device-joined-at
                    >
                      {{ t('settings.sync.devices.joinedAt', { time: formatTimestamp(device.createdAt) }) }}
                    </p>
                  </div>
                  <div v-if="!device.self && !device.revoked" class="flex shrink-0">
                    <QtermButton
                      type="button"
                      variant="outline"
                      size="sm"
                      :disabled="busy"
                      :aria-label="t('settings.sync.devices.revokeAria', { name: device.name })"
                      data-sync-revoke-device
                      @click="openRevokeDialog(device)"
                    >
                      {{ t('settings.sync.devices.revoke') }}
                    </QtermButton>
                  </div>
                </li>
              </ul>
            </div>
          </div>
        </section>

        <section v-if="showConflicts" class="flex min-w-0 flex-col gap-3" data-sync-conflicts>
          <QtermSettingsSectionHeader
            :label="t('settings.sync.conflicts.title')"
            :description="t('settings.sync.conflicts.description')"
          />
          <div
            class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
          >
            <QtermFormMessage
              v-if="conflictError"
              variant="error"
              role="alert"
              class="mx-3.5 mt-3"
              data-sync-conflict-error
            >
              {{ conflictError }}
            </QtermFormMessage>
            <p
              v-if="!conflicts.length"
              class="m-0 px-3.5 py-4 text-xs leading-5 text-qt-muted"
              data-sync-conflicts-empty
            >
              {{ t('settings.sync.conflicts.empty') }}
            </p>
            <ul v-else class="m-0 flex list-none flex-col p-0">
              <li
                v-for="conflict in conflicts"
                :key="conflict.id"
                class="flex flex-col gap-2 border-b border-solid border-b-qt-divider px-3.5 py-3 last:border-b-0"
                data-sync-conflict
              >
                <div class="flex flex-wrap items-center justify-between gap-3">
                  <div class="min-w-0 flex-1">
                    <div class="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
                      <span class="break-words text-sm font-medium text-qt-text" data-sync-conflict-title>
                        {{ conflictDisplayTitle(conflict) }}
                      </span>
                      <span class="text-xs text-qt-muted" aria-hidden="true">·</span>
                      <span class="break-words text-xs leading-5 text-qt-muted">
                        {{ t('settings.sync.conflicts.fromDevice', { device: conflict.deviceName || '—' }) }}
                      </span>
                    </div>
                    <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">{{ formatTimestamp(conflict.at) }}</p>
                  </div>
                  <div class="flex flex-wrap items-center gap-2">
                    <QtermButton
                      type="button"
                      variant="outline"
                      size="sm"
                      :disabled="busy || conflictDiffLoadingId === conflict.id"
                      :aria-expanded="Boolean(conflictDiffs[conflict.id])"
                      :aria-label="
                        t('settings.sync.conflicts.diff.toggleAria', { label: conflictDisplayTitle(conflict) })
                      "
                      data-sync-conflict-diff-toggle
                      @click="toggleConflictDiff(conflict)"
                    >
                      {{
                        conflictDiffs[conflict.id]
                          ? t('settings.sync.conflicts.diff.hide')
                          : t('settings.sync.conflicts.diff.show')
                      }}
                    </QtermButton>
                    <QtermButton
                      type="button"
                      variant="outline"
                      size="sm"
                      :disabled="busy"
                      :aria-label="t('settings.sync.conflicts.keepAria', { label: conflictDisplayTitle(conflict) })"
                      data-sync-conflict-keep
                      @click="resolveConflict(conflict, true)"
                    >
                      {{ t('settings.sync.conflicts.keep') }}
                    </QtermButton>
                    <QtermButton
                      type="button"
                      variant="outline"
                      size="sm"
                      :disabled="busy"
                      :aria-label="t('settings.sync.conflicts.discardAria', { label: conflictDisplayTitle(conflict) })"
                      data-sync-conflict-discard
                      @click="resolveConflict(conflict, false)"
                    >
                      {{ t('settings.sync.conflicts.discard') }}
                    </QtermButton>
                  </div>
                </div>

                <div
                  v-if="conflictDiffLoadingId === conflict.id"
                  role="status"
                  class="flex items-center gap-2 rounded-lg border border-solid border-qt-border/70 px-3 py-2.5 text-xs leading-5 text-qt-muted"
                  data-sync-conflict-diff-loading
                >
                  <Loader2 class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
                  <span>{{ t('settings.sync.conflicts.diff.loading') }}</span>
                </div>
                <div
                  v-else-if="conflictDiffs[conflict.id]"
                  class="flex flex-col gap-2 rounded-lg border border-solid border-qt-border/70 px-3 py-2.5 text-xs leading-5"
                  data-sync-conflict-diff
                >
                  <p
                    v-if="hasAnyRedactedDiffField(conflictDiffs[conflict.id])"
                    role="status"
                    class="m-0 flex items-start gap-1.5 text-qt-warning"
                    data-sync-conflict-diff-redacted-notice
                  >
                    <ShieldAlert class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ t('settings.sync.conflicts.diff.redactedNotice') }}</span>
                  </p>
                  <p
                    v-if="hasAnyTruncatedDiffField(conflictDiffs[conflict.id])"
                    role="status"
                    class="m-0 flex items-start gap-1.5 text-qt-warning"
                    data-sync-conflict-diff-truncated-notice
                  >
                    <CircleAlert class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ t('settings.sync.conflicts.diff.truncatedNotice') }}</span>
                  </p>
                  <p
                    v-if="isCurrentRecordDeleted(conflictDiffs[conflict.id])"
                    role="status"
                    class="m-0 flex items-start gap-1.5 text-qt-muted"
                    data-sync-conflict-diff-deleted-notice
                  >
                    <CircleAlert class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ t('settings.sync.conflicts.diff.deletedNotice') }}</span>
                  </p>
                  <p
                    v-if="!conflictDiffFieldViews(conflictDiffs[conflict.id]).length"
                    class="m-0 text-qt-muted"
                    data-sync-conflict-diff-empty
                  >
                    {{ t('settings.sync.conflicts.diff.noFields') }}
                  </p>
                  <ul v-else class="m-0 grid list-none gap-2 p-0 sm:grid-cols-2">
                    <li
                      v-for="(view, index) in conflictDiffFieldViews(conflictDiffs[conflict.id])"
                      :key="`${index}-${view.field}`"
                      class="flex min-w-0 flex-col gap-1.5 rounded-lg border border-solid border-qt-border/70 px-3 py-2.5"
                      data-sync-conflict-diff-field
                    >
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span
                          class="break-all font-mono text-xs font-medium text-qt-text"
                          data-sync-conflict-diff-field-name
                        >
                          {{ view.field || '—' }}
                        </span>
                        <span
                          v-if="view.redacted"
                          class="rounded-full border border-solid border-qt-warning/40 px-1.5 text-xs leading-5 text-qt-warning"
                          data-sync-conflict-diff-field-redacted
                        >
                          {{ t('settings.sync.conflicts.diff.redactedValue') }}
                        </span>
                        <span
                          v-if="view.truncated"
                          class="rounded-full border border-solid border-qt-warning/40 px-1.5 text-xs leading-5 text-qt-warning"
                          data-sync-conflict-diff-field-truncated
                        >
                          {{ t('settings.sync.conflicts.diff.truncated') }}
                        </span>
                      </div>
                      <div class="grid gap-2 sm:grid-cols-2">
                        <div class="min-w-0">
                          <span class="block text-xs leading-5 text-qt-muted">
                            {{ t('settings.sync.conflicts.diff.currentLabel') }}
                          </span>
                          <p
                            class="m-0 mt-0.5 break-all whitespace-pre-wrap font-mono text-xs leading-5"
                            :class="view.current.kind === 'raw' ? 'text-qt-text' : 'italic text-qt-muted'"
                            :data-value-kind="view.current.kind"
                            data-sync-conflict-diff-current
                          >
                            {{ conflictDiffValueText(view.current) }}
                          </p>
                        </div>
                        <div class="min-w-0">
                          <span class="block text-xs leading-5 text-qt-muted">
                            {{ t('settings.sync.conflicts.diff.candidateLabel') }}
                          </span>
                          <p
                            class="m-0 mt-0.5 break-all whitespace-pre-wrap font-mono text-xs leading-5"
                            :class="view.candidate.kind === 'raw' ? 'text-qt-text' : 'italic text-qt-muted'"
                            :data-value-kind="view.candidate.kind"
                            data-sync-conflict-diff-candidate
                          >
                            {{ conflictDiffValueText(view.candidate) }}
                          </p>
                        </div>
                      </div>
                    </li>
                  </ul>
                </div>
                <div
                  v-else-if="conflictDiffErrors[conflict.id]"
                  role="alert"
                  class="rounded-lg border border-solid border-qt-danger/40 bg-qt-danger/5 px-3 py-2.5 text-xs leading-5 text-qt-danger"
                  data-sync-conflict-diff-error
                >
                  {{ conflictDiffErrors[conflict.id] }}
                </div>
              </li>
            </ul>
          </div>
        </section>

        <HistorySyncSection :key="`history-${syncSectionKey}`" />

        <RecordingSyncSection :key="`recording-${syncSectionKey}`" />
      </section>
    </template>

    <QtermDialog :open="saveConfirmOpen" @update:open="(open) => !open && closeSaveConfirm()">
      <QtermDialogContent
        v-if="saveConfirmOpen"
        class="sync-save-confirm-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-sync-save-confirm-dialog
      >
        <QtermDialogHeader
          :title="t('settings.sync.saveConfirm.title')"
          :description="t('settings.sync.saveConfirm.description')"
          :close-disabled="saving"
          @close="closeSaveConfirm"
        />
        <div class="dialog-body flex min-w-0 flex-col gap-3">
          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0 min-w-0">{{ t('settings.sync.saveConfirm.warning') }}</p>
          </div>
          <QtermFormMessage v-if="formError" variant="error" role="alert" data-sync-save-confirm-error>
            {{ formError }}
          </QtermFormMessage>
        </div>
        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex flex-wrap items-center justify-end gap-[8px]">
            <QtermButton
              type="button"
              variant="outline"
              :disabled="saving"
              data-sync-save-confirm-cancel
              @click="closeSaveConfirm"
            >
              {{ t('settings.sync.cancel') }}
            </QtermButton>
            <QtermButton
              type="button"
              variant="outline"
              :disabled="saving"
              data-sync-save-confirm-join
              @click="goJoinFromConfirm"
            >
              {{ t('settings.sync.saveConfirm.joinExisting') }}
            </QtermButton>
            <QtermButton type="button" :disabled="saving" data-sync-save-confirm-direct @click="confirmDirectSave">
              <Loader2 v-if="saving" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ saving ? t('settings.sync.config.saving') : t('settings.sync.saveConfirm.directSave') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="resetDialogOpen" @update:open="(open) => !open && closeResetDialog()">
      <QtermDialogContent
        v-if="resetDialogOpen"
        class="sync-reset-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-sync-reset-dialog
      >
        <QtermDialogHeader
          :title="t('settings.sync.reset.title')"
          :description="t('settings.sync.reset.description')"
          :close-disabled="resetting"
          @close="closeResetDialog"
        />
        <div class="dialog-body flex min-w-0 flex-col gap-3">
          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0 min-w-0">{{ t('settings.sync.reset.warning') }}</p>
          </div>
          <QtermFormMessage v-if="resetError" variant="error" role="alert" data-sync-reset-error>
            {{ resetError }}
          </QtermFormMessage>
        </div>
        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              type="button"
              variant="outline"
              :disabled="resetting"
              data-sync-reset-cancel
              @click="closeResetDialog"
            >
              {{ t('settings.sync.cancel') }}
            </QtermButton>
            <QtermButton
              type="button"
              variant="destructive"
              :disabled="resetting"
              data-sync-reset-confirm
              @click="confirmReset"
            >
              <Loader2 v-if="resetting" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ resetting ? t('settings.sync.reset.resetting') : t('settings.sync.reset.confirm') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="inviteDialogOpen" @update:open="(open) => !open && closeInviteDialog()">
      <QtermDialogContent
        v-if="inviteDialogOpen"
        class="sync-invite-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-sync-invite-dialog
      >
        <QtermDialogHeader
          :title="t('settings.sync.invite.title')"
          :description="t('settings.sync.invite.description')"
          :close-disabled="inviteBusy"
          @close="closeInviteDialog"
        />

        <form id="sync-invite-form" class="dialog-body" novalidate @submit.prevent="generateInvite">
          <div class="form-field min-w-0 grid gap-[6px] text-qt-muted">
            <Label for="sync-invite-name">{{ t('settings.sync.invite.nameLabel') }}</Label>
            <QtermInput
              id="sync-invite-name"
              v-model="inviteName"
              :disabled="inviteBusy || Boolean(inviteCode)"
              :placeholder="t('settings.sync.invite.namePlaceholder')"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="off"
              spellcheck="false"
              :aria-invalid="Boolean(inviteError)"
              :class="inviteError ? 'border-qt-danger' : undefined"
              data-sync-invite-name
            />
            <p class="m-0 text-xs leading-5 text-qt-muted">
              {{ t('settings.sync.invite.nameHint') }}
            </p>
          </div>

          <QtermFormMessage v-if="inviteError" variant="error" role="alert" data-sync-invite-error>
            {{ inviteError }}
          </QtermFormMessage>

          <div v-if="inviteCode" class="flex min-w-0 flex-col gap-2" data-sync-invite-result>
            <p class="m-0 text-xs font-medium text-qt-muted">
              {{ t('settings.sync.invite.codeLabel') }}
            </p>
            <div class="flex min-w-0 items-center gap-2 rounded-lg border border-solid border-qt-border px-3 py-2">
              <code
                id="sync-invite-code"
                class="min-w-0 flex-1 select-all break-all font-mono text-sm font-medium text-qt-text"
                data-sync-invite-code
                >{{ inviteCode }}</code
              >
              <IconButton
                :label="inviteCopied ? t('settings.sync.invite.copied') : t('settings.sync.invite.copy')"
                variant="outline"
                size="icon-sm"
                data-sync-invite-copy
                @click="copyInviteCode"
              >
                <Check v-if="inviteCopied" class="size-3.5" aria-hidden="true" />
                <Copy v-else class="size-3.5" aria-hidden="true" />
              </IconButton>
            </div>

            <!-- eslint-disable vue/no-v-html -->
            <div
              v-if="inviteQrSvg"
              class="mx-auto flex aspect-square w-full max-w-[232px] items-center justify-center rounded-lg border border-solid border-qt-border bg-white p-2 [&>svg]:block [&>svg]:size-full"
              data-sync-invite-qr
              aria-hidden="true"
              v-html="inviteQrSvg"
            />
            <!-- eslint-enable vue/no-v-html -->
            <p class="m-0 text-xs leading-5 text-qt-muted" data-sync-invite-expires>
              {{ t('settings.sync.invite.expires', { time: formatTimestamp(inviteExpiresAt) }) }}
            </p>
            <div
              class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            >
              <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
              <p class="m-0 min-w-0">{{ t('settings.sync.invite.onceWarning') }}</p>
            </div>
            <QtermFormMessage v-if="inviteCopyError" variant="error" role="alert" data-sync-invite-copy-error>
              {{ inviteCopyError }}
            </QtermFormMessage>
          </div>
        </form>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              v-if="!inviteCode"
              type="button"
              variant="outline"
              :disabled="inviteBusy"
              @click="closeInviteDialog"
            >
              {{ t('settings.sync.cancel') }}
            </QtermButton>
            <QtermButton
              v-if="!inviteCode"
              type="button"
              :disabled="inviteBusy"
              data-sync-invite-generate
              @click="generateInvite"
            >
              <Loader2 v-if="inviteBusy" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ inviteBusy ? t('settings.sync.invite.generating') : t('settings.sync.invite.generate') }}
            </QtermButton>
            <QtermButton v-else type="button" :disabled="inviteBusy" data-sync-invite-done @click="closeInviteDialog">
              {{ t('settings.sync.invite.done') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog :open="revokeDialogOpen" @update:open="(open) => !open && closeRevokeDialog()">
      <QtermDialogContent
        v-if="revokeDialogOpen && revokeTarget"
        class="sync-revoke-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-sync-revoke-dialog
      >
        <QtermDialogHeader
          :title="t('settings.sync.revoke.title')"
          :description="t('settings.sync.revoke.description')"
          :close-disabled="revoking"
          @close="closeRevokeDialog"
        />

        <div class="dialog-body flex flex-col gap-3">
          <div
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <p class="m-0 min-w-0">
              {{ t('settings.sync.revoke.warning', { name: revokeTarget.name }) }}
            </p>
          </div>
          <QtermFormMessage v-if="revokeError" variant="error" role="alert" data-sync-revoke-error>
            {{ revokeError }}
          </QtermFormMessage>
        </div>

        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton type="button" variant="outline" :disabled="revoking" @click="closeRevokeDialog">
              {{ t('settings.sync.cancel') }}
            </QtermButton>
            <QtermButton
              type="button"
              variant="destructive"
              :disabled="revoking"
              data-sync-revoke-confirm
              @click="confirmRevoke"
            >
              <Loader2 v-if="revoking" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
              {{ revoking ? t('settings.sync.revoke.revoking') : t('settings.sync.revoke.confirm') }}
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </div>
</template>

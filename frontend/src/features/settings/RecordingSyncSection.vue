<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { CircleAlert, Loader2, RefreshCw, ShieldAlert, Trash2 } from '@lucide/vue'
import { QtermButton, QtermFormMessage, QtermSettingsSectionHeader, QtermSwitch } from '@/components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '@/components/common/dialog'
import { Label } from '@/components/common/control-primitives'
import { useI18n } from '@/locales'
import {
  ConfigureRecordingSync,
  DeleteRemoteRecording,
  DownloadRecording,
  GetRecordingSyncStatus,
  ListRemoteRecordings,
  ListTerminalRecordings,
  SyncRecordingsNow,
  UploadRecording,
} from '../../../bindings/changeme/internal/app/service'
import type { RecordingSyncStatus, RemoteRecordingInfo } from '../../../bindings/changeme/internal/app/models'
import type { TerminalRecording } from '../../../bindings/changeme/internal/model/models'
import { decodeAppError, translateErrorKey } from '../../services/errors'
import { toast } from '../../services/toast'
import {
  formatRecordingBytes,
  normalizeSyncResult,
  recordingSyncBlockReason,
  selectRecentRecordings,
  type RecordingSyncSummary,
} from './recordingSync'

const { t, locale } = useI18n()

const RECORDING_ERROR_KEY_RE =
  /^(?:recording\.sync\.[a-z0-9_]+|host\.recording_[a-z0-9_]+|error\.(?:cancelled|timeout|unknown))$/

function recordingErrorText(cause: unknown, fallbackKey: string): string {
  const key = decodeAppError(cause)?.messageKey?.trim() ?? ''
  if (key && RECORDING_ERROR_KEY_RE.test(key)) {
    const translated = translateErrorKey(key, '', locale.value).trim()
    if (translated) return translated
  }
  return t(fallbackKey)
}

function recordingErrorTextForKey(key: string | null | undefined): string {
  const normalized = (key ?? '').trim()
  if (!normalized || !RECORDING_ERROR_KEY_RE.test(normalized)) return ''
  return translateErrorKey(normalized, '', locale.value).trim()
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

function formatTimeRange(startedAt: string | null | undefined, endedAt: string | null | undefined): string {
  return `${formatTimestamp(startedAt)} – ${formatTimestamp(endedAt)}`
}

function syncSuccessText(summary: RecordingSyncSummary): string {
  return t('settings.recordingSync.syncSuccess', { ...summary })
}

const status = ref<RecordingSyncStatus | null>(null)
const loading = ref(true)
const loadError = ref('')
const toggling = ref(false)
const toggleError = ref('')
const syncing = ref(false)
const syncError = ref('')
const syncResult = ref<RecordingSyncSummary | null>(null)
const remoteRecordings = ref<RemoteRecordingInfo[]>([])
const remoteLoading = ref(false)
const remoteError = ref('')
const remoteNotice = ref('')
const remoteActionError = ref('')
const remoteActionBusy = ref(false)
const localRecordings = ref<TerminalRecording[]>([])
const localTotal = ref(0)
const localLoading = ref(false)
const localError = ref('')
const localActionError = ref('')
const uploadingId = ref<string | null>(null)
const deleteDialogOpen = ref(false)
const deleteTarget = ref<RemoteRecordingInfo | null>(null)
const deleteError = ref('')
const deleting = ref(false)

let alive = true
let remoteRequestId = 0
let localRequestId = 0

const blockedReason = computed(() => recordingSyncBlockReason(status.value))
const blockedReasonText = computed(() =>
  blockedReason.value ? t(`settings.recordingSync.reason.${blockedReason.value}`) : '',
)
const busy = computed(
  () =>
    toggling.value ||
    syncing.value ||
    uploadingId.value !== null ||
    remoteActionBusy.value ||
    deleting.value ||
    remoteLoading.value ||
    localLoading.value,
)
const switchDisabled = computed(
  () => !status.value || loading.value || busy.value || (!status.value.enabled && Boolean(blockedReason.value)),
)
const syncDisabled = computed(
  () => !status.value || !status.value.enabled || loading.value || busy.value || Boolean(blockedReason.value),
)
const syncButtonLabel = computed(() => {
  if (syncing.value) return t('settings.recordingSync.syncRunning')
  if (syncError.value || status.value?.lastErrorKey) return t('settings.recordingSync.syncRetry')
  return t('settings.recordingSync.syncRun')
})
const lastErrorText = computed(() => {
  const mapped = recordingErrorTextForKey(status.value?.lastErrorKey)
  if (mapped) return mapped
  return status.value?.lastErrorKey ? t('settings.recordingSync.syncFailed') : ''
})
const localLimitHint = computed(() => {
  if (localTotal.value <= localRecordings.value.length) return ''
  return t('settings.recordingSync.localLimitHint', {
    shown: localRecordings.value.length,
    total: localTotal.value,
  })
})

function resetListState(): void {
  remoteRequestId += 1
  localRequestId += 1
  remoteRecordings.value = []
  localRecordings.value = []
  localTotal.value = 0
  remoteLoading.value = false
  localLoading.value = false
  remoteError.value = ''
  localError.value = ''
  remoteNotice.value = ''
  remoteActionError.value = ''
  localActionError.value = ''
  remoteActionBusy.value = false
  uploadingId.value = null
}

function closeDeleteDialog(force = false): void {
  if (deleting.value && !force) return
  deleteDialogOpen.value = false
  deleteTarget.value = null
  deleteError.value = ''
}

function applyStatus(next: RecordingSyncStatus): void {
  status.value = next
  if (!next.enabled) {
    resetListState()
    syncError.value = ''
    syncResult.value = null
    toggleError.value = ''
    closeDeleteDialog(true)
  }
}

async function loadRemote(clearNotice = false): Promise<void> {
  if (clearNotice) remoteNotice.value = ''
  const requestId = ++remoteRequestId
  remoteLoading.value = true
  remoteError.value = ''
  try {
    const list = await ListRemoteRecordings()
    if (!alive || requestId !== remoteRequestId) return
    if (!status.value?.enabled) return
    remoteRecordings.value = list ?? []
  } catch (cause) {
    if (!alive || requestId !== remoteRequestId) return
    remoteError.value = recordingErrorText(cause, 'settings.recordingSync.remoteLoadFailed')
  } finally {
    if (requestId === remoteRequestId) remoteLoading.value = false
  }
}

async function loadLocal(): Promise<void> {
  const requestId = ++localRequestId
  localLoading.value = true
  localError.value = ''
  try {
    const list = await ListTerminalRecordings()
    if (!alive || requestId !== localRequestId) return
    const { shown, total } = selectRecentRecordings(list)
    localRecordings.value = shown
    localTotal.value = total
  } catch (cause) {
    if (!alive || requestId !== localRequestId) return
    localError.value = recordingErrorText(cause, 'settings.recordingSync.localLoadFailed')
  } finally {
    if (requestId === localRequestId) localLoading.value = false
  }
}

async function refreshStatusQuietly(): Promise<void> {
  try {
    const next = await GetRecordingSyncStatus()
    if (!alive) return
    applyStatus(next)
  } catch {}
}

async function refreshAllAfterMutation(): Promise<void> {
  await refreshStatusQuietly()
  if (!alive || !status.value?.enabled) return
  await Promise.all([loadRemote(), loadLocal()])
}

async function initialLoad(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const next = await GetRecordingSyncStatus()
    if (!alive) return
    applyStatus(next)
    if (next.enabled) await Promise.all([loadRemote(), loadLocal()])
  } catch (cause) {
    if (alive) loadError.value = recordingErrorText(cause, 'settings.recordingSync.loadFailed')
  } finally {
    if (alive) loading.value = false
  }
}

async function toggleRecordingSync(nextEnabled: boolean): Promise<void> {
  if (!alive || !status.value || loading.value || toggling.value || syncing.value) return
  if (uploadingId.value !== null || remoteActionBusy.value || deleting.value) return
  if (nextEnabled && blockedReason.value) return
  toggling.value = true
  toggleError.value = ''
  try {
    const next = await ConfigureRecordingSync({ enabled: nextEnabled })
    if (!alive) return
    syncError.value = ''
    syncResult.value = null
    applyStatus(next)
    if (next.enabled) await Promise.all([loadRemote(), loadLocal()])
  } catch (cause) {
    if (alive) {
      toggleError.value = recordingErrorText(cause, 'settings.recordingSync.toggleFailed')
      toast.error(toggleError.value)
    }
  } finally {
    toggling.value = false
  }
}

async function runRecordingSync(): Promise<void> {
  if (syncDisabled.value || !alive) return
  syncing.value = true
  syncError.value = ''
  syncResult.value = null
  try {
    const result = await SyncRecordingsNow()
    if (!alive) return
    const summary = normalizeSyncResult(result)
    syncResult.value = summary
    toast.success(syncSuccessText(summary))
    await refreshAllAfterMutation()
  } catch (cause) {
    if (!alive) return
    syncError.value = recordingErrorText(cause, 'settings.recordingSync.syncFailed')
    toast.error(syncError.value)
    await refreshStatusQuietly()
  } finally {
    syncing.value = false
  }
}

async function downloadRemote(item: RemoteRecordingInfo): Promise<void> {
  if (!alive || !status.value?.enabled || busy.value) return
  remoteActionBusy.value = true
  remoteActionError.value = ''
  remoteNotice.value = ''
  try {
    const result = await DownloadRecording(item.opaqueId)
    if (!alive) return
    const host = result.recording.hostName || item.hostName || '—'
    if (result.created) {
      toast.success(t('settings.recordingSync.remoteDownloadCreated', { host }))
      window.dispatchEvent(new CustomEvent('qterm:recordings-changed'))
    } else {
      toast.success(t('settings.recordingSync.remoteDownloadExisting', { host }))
    }
    await refreshAllAfterMutation()
  } catch (cause) {
    if (alive) {
      remoteActionError.value = recordingErrorText(cause, 'settings.recordingSync.remoteDownloadFailed')
      toast.error(remoteActionError.value)
    }
  } finally {
    remoteActionBusy.value = false
  }
}

function openDeleteDialog(item: RemoteRecordingInfo): void {
  if (!alive || !status.value?.enabled || busy.value) return
  deleteTarget.value = item
  deleteError.value = ''
  remoteActionError.value = ''
  remoteNotice.value = ''
  deleteDialogOpen.value = true
}

async function confirmDeleteRemote(): Promise<void> {
  const target = deleteTarget.value
  if (!alive || !target || deleting.value || !status.value?.enabled) return
  if (remoteLoading.value || localLoading.value || uploadingId.value !== null || remoteActionBusy.value) return
  deleting.value = true
  deleteError.value = ''
  try {
    const result = await DeleteRemoteRecording(target.opaqueId)
    if (!alive) return
    deleteDialogOpen.value = false
    deleteTarget.value = null
    toast.success(t('settings.recordingSync.remoteDeleted'))
    if (result.pendingCleanup) remoteNotice.value = t('settings.recordingSync.remoteCleanupPending')
    await refreshAllAfterMutation()
  } catch (cause) {
    if (!alive) return
    const appError = decodeAppError(cause)
    if (appError?.messageKey === 'recording.sync.cleanup_pending') {
      deleteDialogOpen.value = false
      deleteTarget.value = null
      remoteNotice.value = recordingErrorText(cause, 'settings.recordingSync.remoteCleanupPending')
      await refreshAllAfterMutation()
    } else {
      deleteError.value = recordingErrorText(cause, 'settings.recordingSync.deleteFailed')
      toast.error(deleteError.value)
      await refreshStatusQuietly()
    }
  } finally {
    deleting.value = false
  }
}

async function uploadLocal(recording: TerminalRecording): Promise<void> {
  if (!alive || !status.value?.enabled || busy.value) return
  uploadingId.value = recording.id
  localActionError.value = ''
  try {
    const result = await UploadRecording(recording.id)
    if (!alive) return
    const host = result.recording.hostName || recording.hostName || '—'
    toast.success(
      t(result.created ? 'settings.recordingSync.localUploadCreated' : 'settings.recordingSync.localUploadExisting', {
        host,
      }),
    )
    await refreshAllAfterMutation()
  } catch (cause) {
    if (alive) {
      localActionError.value = recordingErrorText(cause, 'settings.recordingSync.localUploadFailed')
      toast.error(localActionError.value)
    }
  } finally {
    uploadingId.value = null
  }
}

function refreshRemote(): void {
  if (!alive || !status.value?.enabled || busy.value) return
  void loadRemote(true)
}

onMounted(() => {
  alive = true
  void initialLoad()
})

onBeforeUnmount(() => {
  alive = false
  remoteRequestId += 1
  localRequestId += 1
  deleteDialogOpen.value = false
  deleteTarget.value = null
  deleteError.value = ''
  remoteNotice.value = ''
  remoteActionError.value = ''
  remoteActionBusy.value = false
  localActionError.value = ''
  toggleError.value = ''
  syncError.value = ''
  syncResult.value = null
  uploadingId.value = null
})
</script>

<template>
  <section class="flex min-w-0 flex-col gap-3" data-recording-sync>
    <QtermSettingsSectionHeader
      :label="t('settings.recordingSync.title')"
      :description="t('settings.recordingSync.description')"
    />

    <div
      v-if="loading"
      class="settings-card flex items-center gap-2 rounded-xl border border-solid border-qt-border px-3.5 py-4 text-xs leading-5 text-qt-muted [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      role="status"
      data-recording-sync-loading
    >
      <Loader2 class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
      <span>{{ t('settings.recordingSync.loading') }}</span>
    </div>

    <div
      v-else-if="!status"
      class="settings-card flex flex-wrap items-center gap-2 rounded-xl border border-solid border-qt-border px-3.5 py-4 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-recording-sync-load-error
    >
      <QtermFormMessage variant="error" role="alert" class="min-w-0 flex-1">
        {{ loadError || t('settings.recordingSync.loadFailed') }}
      </QtermFormMessage>
      <QtermButton
        type="button"
        variant="outline"
        size="sm"
        :disabled="loading"
        data-recording-sync-retry
        @click="initialLoad"
      >
        {{ t('settings.recordingSync.retry') }}
      </QtermButton>
    </div>

    <template v-else>
      <div
        class="settings-card flex min-w-0 flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
        data-recording-sync-status
      >
        <div class="flex flex-wrap items-start justify-between gap-3 px-3.5 pt-3.5">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <span
              class="inline-flex items-center rounded-full border border-solid px-2 py-0.5 text-xs leading-5 font-medium"
              :class="
                status.enabled
                  ? 'border-qt-accent/40 bg-qt-accent/10 text-qt-accent'
                  : 'border-qt-border bg-qt-panel/40 text-qt-muted'
              "
              data-recording-sync-enabled-badge
            >
              {{ t(status.enabled ? 'settings.sync.status.enabled' : 'settings.sync.status.disabled') }}
            </span>
            <span class="text-xs leading-5 text-qt-muted" data-recording-sync-uploaded>
              {{ t('settings.recordingSync.statusUploaded') }} {{ status.uploaded }}
            </span>
            <span class="text-xs leading-5 text-qt-muted" data-recording-sync-remote-count>
              {{ t('settings.recordingSync.statusRemoteCount') }} {{ status.remoteCount }}
            </span>
          </div>
          <div class="flex shrink-0 items-center gap-2">
            <Label for="recording-sync-toggle" class="text-xs font-medium text-qt-muted">
              {{ t('settings.recordingSync.toggleLabel') }}
            </Label>
            <QtermSwitch
              id="recording-sync-toggle"
              :model-value="status.enabled"
              :disabled="switchDisabled"
              :aria-label="t('settings.recordingSync.toggleLabel')"
              data-recording-sync-toggle
              @update:model-value="(checked) => toggleRecordingSync(checked === true)"
            />
          </div>
        </div>

        <div
          v-if="blockedReasonText"
          role="alert"
          class="mx-3.5 mt-3 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
          data-recording-sync-reason
        >
          <CircleAlert class="mt-0.5 size-3.5 shrink-0 text-qt-warning" aria-hidden="true" />
          <span>{{ blockedReasonText }}</span>
        </div>

        <QtermFormMessage
          v-if="toggleError"
          variant="error"
          role="alert"
          class="mx-3.5 mt-3"
          data-recording-sync-toggle-error
        >
          {{ toggleError }}
        </QtermFormMessage>

        <div
          class="mt-3 flex flex-col gap-1 border-t border-solid border-t-qt-divider px-3.5 py-3 text-xs leading-5 text-qt-muted"
        >
          <p class="m-0" data-recording-sync-content-included>{{ t('settings.recordingSync.contentIncluded') }}</p>
          <p class="m-0" data-recording-sync-content-encryption>{{ t('settings.recordingSync.contentEncryption') }}</p>
          <p class="m-0" data-recording-sync-content-retention>{{ t('settings.recordingSync.contentRetention') }}</p>
        </div>

        <dl
          class="m-0 grid grid-cols-1 gap-x-4 gap-y-1.5 border-t border-solid border-t-qt-divider px-3.5 py-3 text-xs leading-5 sm:grid-cols-2"
        >
          <div v-if="status.lastSyncAt" data-recording-sync-last-sync>
            <dt class="text-qt-muted">{{ t('settings.recordingSync.statusLastSync') }}</dt>
            <dd class="m-0 text-qt-text">{{ formatTimestamp(status.lastSyncAt) }}</dd>
          </div>
          <div v-if="status.lastAttemptAt" data-recording-sync-last-attempt>
            <dt class="text-qt-muted">{{ t('settings.recordingSync.statusLastAttempt') }}</dt>
            <dd class="m-0 text-qt-text">{{ formatTimestamp(status.lastAttemptAt) }}</dd>
          </div>
          <div v-if="lastErrorText" class="sm:col-span-2" data-recording-sync-last-error>
            <dt class="text-qt-muted">{{ t('settings.recordingSync.statusLastError') }}</dt>
            <dd class="m-0 break-words text-qt-danger">{{ lastErrorText }}</dd>
          </div>
        </dl>

        <div class="flex flex-wrap items-center gap-2 border-t border-solid border-t-qt-divider px-3.5 py-3">
          <QtermButton
            type="button"
            size="sm"
            :disabled="syncDisabled"
            :aria-busy="syncing"
            data-recording-sync-run
            @click="runRecordingSync"
          >
            <Loader2 v-if="syncing" class="size-3.5 animate-spin" aria-hidden="true" />
            <RefreshCw v-else class="size-3.5" aria-hidden="true" />
            <span>{{ syncButtonLabel }}</span>
          </QtermButton>
          <p
            v-if="syncError"
            role="alert"
            class="m-0 min-w-0 flex-1 break-words text-xs leading-5 text-qt-danger"
            data-recording-sync-sync-error
          >
            {{ syncError }}
          </p>
        </div>

        <div
          v-if="syncResult"
          class="flex flex-col gap-1 border-t border-solid border-t-qt-divider px-3.5 py-3 text-xs leading-5"
          data-recording-sync-result
        >
          <p class="m-0 break-words text-qt-text" role="status">{{ syncSuccessText(syncResult) }}</p>
          <p v-if="syncResult.remaining > 0" class="m-0 break-words text-qt-warning" data-recording-sync-remaining-hint>
            {{ t('settings.recordingSync.remainingHint', { remaining: syncResult.remaining }) }}
          </p>
        </div>
      </div>

      <template v-if="status.enabled">
        <div
          class="settings-card flex min-w-0 flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
          data-recording-sync-remote
        >
          <div class="flex flex-wrap items-start justify-between gap-3 px-3.5 pt-3.5">
            <div class="min-w-0 flex-1">
              <h4 class="m-0 text-sm font-medium text-qt-text">{{ t('settings.recordingSync.remoteTitle') }}</h4>
              <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">
                {{ t('settings.recordingSync.remoteDescription') }}
              </p>
            </div>
            <QtermButton
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy || remoteLoading"
              data-recording-sync-remote-refresh
              @click="refreshRemote"
            >
              <RefreshCw class="size-3.5" :class="{ 'animate-spin': remoteLoading }" aria-hidden="true" />
              <span>{{ t('settings.recordingSync.remoteRefresh') }}</span>
            </QtermButton>
          </div>

          <div
            v-if="remoteNotice"
            role="status"
            class="mx-3.5 mt-3 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
            data-recording-sync-remote-notice
          >
            <ShieldAlert class="mt-0.5 size-3.5 shrink-0 text-qt-warning" aria-hidden="true" />
            <span>{{ remoteNotice }}</span>
          </div>

          <div
            v-if="remoteError"
            class="mx-3.5 mt-3 flex flex-wrap items-center gap-2"
            role="alert"
            data-recording-sync-remote-load-error
          >
            <QtermFormMessage variant="error" class="min-w-0 flex-1">{{ remoteError }}</QtermFormMessage>
            <QtermButton
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy || remoteLoading"
              data-recording-sync-remote-retry
              @click="loadRemote(false)"
            >
              {{ t('settings.recordingSync.retry') }}
            </QtermButton>
          </div>
          <QtermFormMessage
            v-if="remoteActionError"
            variant="error"
            role="alert"
            class="mx-3.5 mt-3"
            data-recording-sync-remote-action-error
          >
            {{ remoteActionError }}
          </QtermFormMessage>

          <div
            v-if="remoteLoading && !remoteRecordings.length"
            class="flex items-center gap-2 px-3.5 py-4 text-xs leading-5 text-qt-muted"
            role="status"
            data-recording-sync-remote-loading
          >
            <Loader2 class="size-3.5 animate-spin" aria-hidden="true" />
            <span>{{ t('settings.recordingSync.remoteLoading') }}</span>
          </div>
          <p
            v-else-if="!remoteRecordings.length && !remoteError"
            class="m-0 px-3.5 py-4 text-xs leading-5 text-qt-muted"
            data-recording-sync-remote-empty
          >
            {{ t('settings.recordingSync.remoteEmpty') }}
          </p>
          <ul v-else class="m-0 mt-2 flex list-none flex-col p-0">
            <li
              v-for="item in remoteRecordings"
              :key="item.opaqueId"
              class="flex flex-wrap items-start justify-between gap-3 border-t border-solid border-t-qt-divider px-3.5 py-3"
              data-recording-sync-remote-row
            >
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                  <span class="break-words text-sm font-medium text-qt-text">{{ item.hostName || '—' }}</span>
                  <span class="break-all text-xs leading-5 text-qt-muted">{{ item.address || '—' }}</span>
                </div>
                <p v-if="item.note" class="m-0 mt-1 break-words text-xs leading-5 text-qt-text">{{ item.note }}</p>
                <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">
                  {{ formatTimeRange(item.startedAt, item.endedAt) }} · {{ formatRecordingBytes(item.originalBytes) }}
                </p>
                <p class="m-0 mt-0.5 text-xs leading-5 text-qt-muted">
                  {{ t('settings.recordingSync.remoteSyncedAt', { time: formatTimestamp(item.createdAt) }) }}
                </p>
              </div>
              <div class="flex shrink-0 flex-wrap items-center gap-2">
                <QtermButton
                  type="button"
                  variant="outline"
                  size="sm"
                  :disabled="busy"
                  :aria-label="t('settings.recordingSync.ariaDownload', { host: item.hostName || '—' })"
                  data-recording-sync-download
                  @click="downloadRemote(item)"
                >
                  {{ t('settings.recordingSync.remoteDownload') }}
                </QtermButton>
                <QtermButton
                  type="button"
                  variant="outline"
                  size="sm"
                  :disabled="busy"
                  :aria-label="t('settings.recordingSync.ariaDelete', { host: item.hostName || '—' })"
                  data-recording-sync-delete
                  @click="openDeleteDialog(item)"
                >
                  <Trash2 class="size-3.5" aria-hidden="true" />
                  <span>{{ t('settings.recordingSync.remoteDelete') }}</span>
                </QtermButton>
              </div>
            </li>
          </ul>
        </div>

        <div
          class="settings-card flex min-w-0 flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
          data-recording-sync-local
        >
          <div class="px-3.5 pt-3.5">
            <h4 class="m-0 text-sm font-medium text-qt-text">{{ t('settings.recordingSync.localTitle') }}</h4>
            <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">{{ t('settings.recordingSync.localDescription') }}</p>
          </div>
          <QtermFormMessage
            v-if="localActionError"
            variant="error"
            role="alert"
            class="mx-3.5 mt-3"
            data-recording-sync-local-action-error
          >
            {{ localActionError }}
          </QtermFormMessage>
          <div
            v-if="localError"
            class="mx-3.5 mt-3 flex flex-wrap items-center gap-2"
            role="alert"
            data-recording-sync-local-load-error
          >
            <QtermFormMessage variant="error" class="min-w-0 flex-1">{{ localError }}</QtermFormMessage>
            <QtermButton
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy || localLoading"
              data-recording-sync-local-retry
              @click="loadLocal"
            >
              {{ t('settings.recordingSync.retry') }}
            </QtermButton>
          </div>
          <div
            v-if="localLoading && !localRecordings.length"
            class="flex items-center gap-2 px-3.5 py-4 text-xs leading-5 text-qt-muted"
            role="status"
            data-recording-sync-local-loading
          >
            <Loader2 class="size-3.5 animate-spin" aria-hidden="true" />
            <span>{{ t('settings.recordingSync.localLoading') }}</span>
          </div>
          <p
            v-else-if="!localRecordings.length && !localError"
            class="m-0 px-3.5 py-4 text-xs leading-5 text-qt-muted"
            data-recording-sync-local-empty
          >
            {{ t('settings.recordingSync.localEmpty') }}
          </p>
          <ul v-else class="m-0 mt-2 flex list-none flex-col p-0">
            <li
              v-for="recording in localRecordings"
              :key="recording.id"
              class="flex flex-wrap items-start justify-between gap-3 border-t border-solid border-t-qt-divider px-3.5 py-3"
              data-recording-sync-local-row
            >
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                  <span class="break-words text-sm font-medium text-qt-text">{{ recording.hostName || '—' }}</span>
                  <span class="break-all text-xs leading-5 text-qt-muted">{{ recording.address || '—' }}</span>
                </div>
                <p v-if="recording.note" class="m-0 mt-1 break-words text-xs leading-5 text-qt-text">
                  {{ recording.note }}
                </p>
                <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">
                  {{ formatTimeRange(recording.startedAt, recording.endedAt) }} ·
                  {{ formatRecordingBytes(recording.bytes) }}
                </p>
              </div>
              <div class="flex shrink-0 items-center gap-2">
                <QtermButton
                  type="button"
                  variant="outline"
                  size="sm"
                  :disabled="busy"
                  :aria-label="t('settings.recordingSync.ariaUpload', { host: recording.hostName || '—' })"
                  data-recording-sync-local-upload
                  @click="uploadLocal(recording)"
                >
                  <Loader2 v-if="uploadingId === recording.id" class="size-3.5 animate-spin" aria-hidden="true" />
                  <span>
                    {{
                      uploadingId === recording.id
                        ? t('settings.recordingSync.localUploading')
                        : t('settings.recordingSync.localUpload')
                    }}
                  </span>
                </QtermButton>
              </div>
            </li>
          </ul>
          <p
            v-if="localLimitHint"
            class="m-0 border-t border-solid border-t-qt-divider px-3.5 py-2.5 text-xs leading-5 text-qt-muted"
            data-recording-sync-local-limit-hint
          >
            {{ localLimitHint }}
          </p>
        </div>
      </template>
    </template>

    <QtermDialog :open="deleteDialogOpen" @update:open="(open) => !open && closeDeleteDialog()">
      <QtermDialogContent
        v-if="deleteDialogOpen"
        class="recording-sync-delete-dialog z-60 text-sm"
        overlay-class="z-60"
        size="md"
        data-recording-sync-delete-dialog
      >
        <QtermDialogHeader
          :title="t('settings.recordingSync.deleteTitle')"
          :description="t('settings.recordingSync.deleteDescription', { host: deleteTarget?.hostName || '—' })"
          :close-disabled="deleting"
          @close="closeDeleteDialog()"
        />
        <div class="dialog-body">
          <div
            role="alert"
            class="flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
          >
            <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
            <span data-recording-sync-delete-warning>{{ t('settings.recordingSync.deleteWarning') }}</span>
          </div>
          <QtermFormMessage
            v-if="deleteError"
            variant="error"
            role="alert"
            class="mt-3"
            data-recording-sync-delete-error
          >
            {{ deleteError }}
          </QtermFormMessage>
        </div>
        <QtermDialogFooter>
          <div class="dialog-footer-actions ml-auto flex items-center gap-[8px]">
            <QtermButton
              type="button"
              variant="outline"
              :disabled="deleting"
              data-recording-sync-delete-cancel
              @click="closeDeleteDialog()"
            >
              {{ t('settings.recordingSync.deleteCancel') }}
            </QtermButton>
            <QtermButton
              type="button"
              variant="destructive"
              :disabled="deleting"
              :aria-busy="deleting"
              data-recording-sync-delete-confirm
              @click="confirmDeleteRemote"
            >
              <Loader2 v-if="deleting" class="size-3.5 animate-spin" aria-hidden="true" />
              <Trash2 v-else class="size-3.5" aria-hidden="true" />
              <span>{{ t('settings.recordingSync.deleteConfirm') }}</span>
            </QtermButton>
          </div>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </section>
</template>

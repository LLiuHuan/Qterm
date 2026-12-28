<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { CircleAlert, History, Loader2, RefreshCw, ShieldAlert } from '@lucide/vue'
import { QtermButton, QtermFormMessage, QtermSettingsSectionHeader, QtermSwitch } from '@/components/common'
import { useI18n } from '@/locales'
import {
  ConfigureHistorySync,
  GetHistorySyncStatus,
  ListHistorySyncConflicts,
  ResolveHistorySyncConflict,
  SyncHistoryNow,
} from '../../../bindings/changeme/internal/app/service'
import { ResolveChoice } from '../../../bindings/changeme/internal/historysync/models'
import type { ConflictInfo, Status, SyncResult } from '../../../bindings/changeme/internal/historysync/models'
import { decodeAppError } from '../../services/errors'
import { toast } from '../../services/toast'

const { t, locale } = useI18n()

const ERROR_KEY_MAP: Record<string, string> = {
  'history.sync.disabled': 'settings.historySync.error.disabled',
  'history.sync.e2e_not_configured': 'settings.historySync.error.e2eNotConfigured',
  'history.sync.e2e_disabled': 'settings.historySync.error.e2eDisabled',
  'history.sync.target_unsupported': 'settings.historySync.error.targetUnsupported',
  'history.sync.target_changed': 'settings.historySync.error.targetChanged',
  'history.sync.device_revoked': 'settings.historySync.error.deviceRevoked',
  'history.sync.key_unavailable': 'settings.historySync.error.keyUnavailable',
  'history.sync.invalid_record': 'settings.historySync.error.invalidRecord',
  'history.sync.field_too_large': 'settings.historySync.error.fieldTooLarge',
  'history.sync.integrity': 'settings.sync.error.integrity',
  'history.sync.conflict_not_found': 'settings.historySync.error.conflictNotFound',
  'history.sync.busy': 'settings.sync.error.busy',
  'history.sync.failed': 'settings.sync.error.failed',
  'error.cancelled': 'settings.sync.error.cancelled',
  'error.timeout': 'settings.sync.error.timeout',
  'error.unknown': 'settings.sync.error.unknown',
}

const ERROR_KEY_RE = /^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$/

function historyErrorText(cause: unknown, fallbackKey: string): string {
  const fallback = fallbackKey ? t(fallbackKey) : ''
  const appError = decodeAppError(cause)
  if (appError?.messageKey) {
    const mapped = ERROR_KEY_MAP[appError.messageKey]
    return mapped ? t(mapped) : fallback
  }
  const message = cause instanceof Error ? cause.message.trim() : typeof cause === 'string' ? cause.trim() : ''
  if (message) {
    const mapped = ERROR_KEY_MAP[message]
    if (mapped) return t(mapped)

    if (ERROR_KEY_RE.test(message)) return fallback
  }
  return fallback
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

const loading = ref(true)
const loadError = ref('')
const status = ref<Status | null>(null)
const conflicts = ref<ConflictInfo[]>([])
const conflictsLoading = ref(false)
const conflictsError = ref('')
const toggling = ref(false)
const toggleError = ref('')
const running = ref(false)
const actionError = ref('')
const conflictBusyId = ref<string | null>(null)
const conflictError = ref('')

let alive = true
let conflictsRequestId = 0

const conflictBusy = computed(() => conflictBusyId.value !== null)
const busy = computed(() => toggling.value || running.value || conflictBusy.value)

const blockedReason = computed(() => {
  const current = status.value
  if (!current) return ''
  if (!current.e2eConfigured) return t('settings.historySync.reason.e2eNotConfigured')
  if (!current.e2eEnabled) return t('settings.historySync.reason.e2eDisabled')
  if (current.e2eDeviceRevoked) return t('settings.historySync.reason.deviceRevoked')
  if (current.targetUnsupported) return t('settings.historySync.reason.targetUnsupported')
  return ''
})

const switchDisabled = computed(() => {
  const current = status.value
  if (!current) return true
  if (toggling.value || running.value || conflictBusy.value) return true
  return !current.enabled && Boolean(blockedReason.value)
})

const syncDisabled = computed(() => {
  const current = status.value
  if (!current) return true
  if (!current.enabled || busy.value) return true
  return Boolean(blockedReason.value)
})

const syncButtonLabel = computed(() => {
  if (running.value) return t('settings.historySync.sync.running')
  const current = status.value
  if (current?.lastErrorKey || current?.lastErrorCode) return t('settings.historySync.sync.retry')
  return t('settings.historySync.sync.run')
})

const statusBadgeLabel = computed(() => {
  const current = status.value
  if (!current) return ''
  return current.enabled ? t('settings.sync.status.enabled') : t('settings.sync.status.disabled')
})

const lastErrorText = computed(() => {
  const current = status.value
  if (!current || (!current.lastErrorKey && !current.lastErrorCode)) return ''
  return errorTextForKey(current.lastErrorKey) || t('settings.historySync.sync.failed')
})

const pendingSummaryText = computed(() => {
  const current = status.value
  if (!current) return ''
  const outbox = Math.max(0, current.pendingOutbox ?? 0)
  const changes = Math.max(0, current.pendingChanges ?? 0)
  const conflictCount = Math.max(0, current.conflictCount ?? 0)
  if (outbox === 0 && changes === 0 && conflictCount === 0) return ''
  return t('settings.historySync.status.pendingSummary', { outbox, changes, conflicts: conflictCount })
})

function conflictLabelText(conflict: ConflictInfo): string {
  const raw = typeof conflict.label === 'string' ? conflict.label.trim() : ''
  return raw || '—'
}

function conflictFieldsText(conflict: ConflictInfo): string {
  const fields = Array.isArray(conflict.fields) ? conflict.fields : []
  const names = fields.map((field) => (typeof field === 'string' ? field.trim() : '')).filter(Boolean)
  return names.join('、')
}

function applyStatus(next: Status): void {
  status.value = next
  if (!next.enabled) {
    conflicts.value = []
    conflictsError.value = ''
    conflictError.value = ''
  }
}

function syncStats(result: SyncResult): Record<string, number> {
  return {
    pushed: result.pushed,
    pulled: result.pulled,
    applied: result.applied,
    deleted: result.deleted,
    pending: result.pending,
    conflicts: result.conflicts,
  }
}

async function loadConflicts(): Promise<void> {
  if (!alive) return
  if (status.value?.enabled !== true) {
    conflicts.value = []
    conflictsError.value = ''
    conflictsLoading.value = false
    return
  }
  const requestId = ++conflictsRequestId
  conflictsLoading.value = true
  conflictsError.value = ''
  try {
    const list = await ListHistorySyncConflicts()
    if (!alive || requestId !== conflictsRequestId) return
    conflicts.value = list ?? []
  } catch (cause) {
    if (!alive || requestId !== conflictsRequestId) return
    conflictsError.value = historyErrorText(cause, 'settings.historySync.conflicts.loadFailed')
  } finally {
    if (alive && requestId === conflictsRequestId) conflictsLoading.value = false
  }
}

async function refreshStatusAndConflictsQuietly(): Promise<void> {
  try {
    const next = await GetHistorySyncStatus()
    if (!alive) return
    applyStatus(next)
    if (next.enabled) await loadConflicts()
  } catch {}
}

async function initialLoad(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const next = await GetHistorySyncStatus()
    if (!alive) return
    loadError.value = ''
    applyStatus(next)
    if (next.enabled) await loadConflicts()
  } catch (cause) {
    if (!alive) return
    loadError.value = historyErrorText(cause, 'settings.historySync.loadFailed')
  } finally {
    if (alive) loading.value = false
  }
}

async function toggleHistorySync(nextEnabled: boolean): Promise<void> {
  if (!status.value || busy.value || loading.value) return
  if (nextEnabled && blockedReason.value) return
  toggling.value = true
  toggleError.value = ''
  try {
    const next = await ConfigureHistorySync({ syncSessionHistory: nextEnabled })
    if (!alive) return
    applyStatus(next)
    if (!next.enabled) {
      actionError.value = ''
      conflicts.value = []
      conflictsError.value = ''
      conflictError.value = ''
    } else {
      await loadConflicts()
    }
  } catch (cause) {
    if (!alive) return
    toggleError.value = historyErrorText(cause, 'settings.historySync.toggle.failed')
    toast.error(toggleError.value)
  } finally {
    if (alive) toggling.value = false
  }
}

async function runHistorySync(): Promise<void> {
  if (syncDisabled.value || busy.value) return
  running.value = true
  actionError.value = ''
  try {
    const result = await SyncHistoryNow()
    if (!alive) return
    toast.success(t('settings.historySync.sync.success', syncStats(result)))
    await refreshStatusAndConflictsQuietly()
  } catch (cause) {
    if (!alive) return
    actionError.value = historyErrorText(cause, 'settings.historySync.sync.failed')
    toast.error(actionError.value)
    await refreshStatusAndConflictsQuietly()
  } finally {
    if (alive) running.value = false
  }
}

async function resolveConflict(conflict: ConflictInfo, choice: ResolveChoice): Promise<void> {
  if (conflictBusy.value || running.value || toggling.value) return
  conflictBusyId.value = conflict.id
  conflictError.value = ''
  try {
    try {
      await ResolveHistorySyncConflict(conflict.id, choice)
    } catch (cause) {
      if (alive) {
        conflictError.value = historyErrorText(cause, 'settings.historySync.conflicts.resolveFailed')
        toast.error(conflictError.value)
      }
      await refreshStatusAndConflictsQuietly()
      return
    }
    if (!alive) return
    try {
      const result = await SyncHistoryNow()
      if (!alive) return
      toast.success(t('settings.historySync.sync.success', syncStats(result)))
    } catch (cause) {
      if (!alive) return
      const detail = historyErrorText(cause, '')
      conflictError.value = [t('settings.historySync.conflicts.resolveSyncFailed'), detail].filter(Boolean).join(' ')
      toast.error(detail || t('settings.historySync.conflicts.resolveSyncFailed'))
    }
    await refreshStatusAndConflictsQuietly()
  } finally {
    if (alive) conflictBusyId.value = null
  }
}

onMounted(() => {
  alive = true
  void initialLoad()
})

onBeforeUnmount(() => {
  alive = false
  conflictsRequestId += 1
})
</script>

<template>
  <section class="flex min-w-0 flex-col gap-3" data-history-sync>
    <QtermSettingsSectionHeader
      :label="t('settings.historySync.title')"
      :description="t('settings.historySync.description')"
    />

    <div
      v-if="loading"
      class="settings-card flex items-center justify-center gap-2 rounded-xl border border-solid border-qt-border px-4 py-8 text-xs text-qt-muted [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
      role="status"
      data-history-loading
    >
      <Loader2 class="size-4 animate-spin" aria-hidden="true" />
      <span>{{ t('settings.historySync.loading') }}</span>
    </div>

    <div
      v-else-if="loadError"
      class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-4 py-4 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)]"
      data-history-load-error
    >
      <QtermFormMessage variant="error" role="alert">{{ loadError }}</QtermFormMessage>
      <div class="flex">
        <QtermButton type="button" variant="outline" size="sm" data-history-retry @click="initialLoad">
          <RefreshCw class="size-3.5" aria-hidden="true" />
          {{ t('settings.historySync.retry') }}
        </QtermButton>
      </div>
    </div>

    <template v-else-if="status">
      <div
        class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
        data-history-status
      >
        <div class="flex flex-wrap items-start justify-between gap-3 px-3.5 pt-3.5 pb-3">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-1.5">
              <History class="size-4 shrink-0 text-qt-accent" aria-hidden="true" />
              <span class="text-sm font-medium text-qt-text">{{ t('settings.historySync.title') }}</span>
              <span
                class="rounded-full border border-solid px-2 py-0.5 text-xs leading-none"
                :class="
                  status.enabled
                    ? 'border-qt-accent/40 bg-qt-accent/10 text-qt-accent'
                    : 'border-qt-border text-qt-muted'
                "
                data-history-status-badge
              >
                {{ statusBadgeLabel }}
              </span>
            </div>
            <p class="m-0 mt-2 text-xs leading-5 text-qt-muted" data-history-content-included>
              {{ t('settings.historySync.content.included') }}
            </p>
            <p class="m-0 mt-1.5 text-xs leading-5 text-qt-muted" data-history-content-encryption>
              {{ t('settings.historySync.content.encryption') }}
            </p>
            <p class="m-0 mt-1.5 text-xs leading-5 text-qt-muted" data-history-content-retention>
              {{ t('settings.historySync.content.retention') }}
            </p>
            <p
              v-if="blockedReason"
              class="mt-2 mb-0 flex items-start gap-2 rounded-lg border border-solid border-qt-warning/40 bg-qt-warning/5 px-3 py-2.5 text-xs leading-5 text-qt-text"
              role="alert"
              data-history-reason
            >
              <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
              <span class="min-w-0 break-words">{{ blockedReason }}</span>
            </p>
            <p
              v-if="toggleError"
              class="mt-2 mb-0 text-xs leading-5 text-qt-danger"
              role="alert"
              data-history-toggle-error
            >
              {{ toggleError }}
            </p>
          </div>
          <div class="flex shrink-0 items-center pt-0.5">
            <QtermSwitch
              :model-value="status.enabled"
              :disabled="switchDisabled"
              :aria-label="t('settings.historySync.toggle.label')"
              data-history-toggle
              @update:model-value="(checked) => toggleHistorySync(checked === true)"
            />
          </div>
        </div>

        <div class="flex flex-col gap-3 border-t border-solid border-t-qt-divider px-3.5 py-3">
          <dl class="m-0 grid grid-cols-1 gap-x-4 gap-y-2.5 sm:grid-cols-2 lg:grid-cols-3">
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.lastSyncLabel') }}</dt>
              <dd class="m-0 mt-0.5 text-sm text-qt-text" data-history-last-sync>
                {{ formatTimestamp(status.lastSyncAt) }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.lastAttemptLabel') }}</dt>
              <dd class="m-0 mt-0.5 text-sm text-qt-text" data-history-last-attempt>
                {{ formatTimestamp(status.lastAttemptAt) }}
              </dd>
            </div>
            <div v-if="lastErrorText" class="min-w-0">
              <dt class="text-xs leading-5 text-qt-muted">{{ t('settings.sync.status.lastErrorLabel') }}</dt>
              <dd class="m-0 mt-0.5 break-words text-sm text-qt-danger" data-history-last-error>
                {{ lastErrorText }}
              </dd>
            </div>
          </dl>

          <p v-if="pendingSummaryText" class="m-0 text-xs leading-5 text-qt-muted" data-history-pending>
            {{ pendingSummaryText }}
          </p>

          <div class="flex flex-wrap items-center gap-2">
            <QtermButton
              type="button"
              variant="outline"
              size="sm"
              :disabled="syncDisabled"
              :aria-busy="running"
              data-history-run
              @click="runHistorySync"
            >
              <Loader2 v-if="running" class="size-3.5 animate-spin" aria-hidden="true" />
              <RefreshCw v-else class="size-3.5" aria-hidden="true" />
              {{ syncButtonLabel }}
            </QtermButton>
          </div>

          <QtermFormMessage v-if="actionError" variant="error" role="alert" data-history-run-error>
            {{ actionError }}
          </QtermFormMessage>
        </div>
      </div>

      <div
        v-if="status.enabled"
        class="settings-card flex flex-col overflow-hidden rounded-xl border border-solid border-qt-border [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
        data-history-conflicts
      >
        <div class="px-3.5 pt-3.5 pb-2">
          <h4 class="m-0 text-sm font-medium text-qt-text">{{ t('settings.historySync.conflicts.title') }}</h4>
          <p class="m-0 mt-1 text-xs leading-5 text-qt-muted">
            {{ t('settings.historySync.conflicts.description') }}
          </p>
        </div>

        <div
          v-if="conflictsLoading"
          class="flex items-center gap-2 px-3.5 py-3 text-xs leading-5 text-qt-muted"
          role="status"
          data-history-conflicts-loading
        >
          <Loader2 class="size-3.5 animate-spin" aria-hidden="true" />
          <span>{{ t('settings.historySync.loading') }}</span>
        </div>

        <div v-else-if="conflictsError" class="flex flex-col gap-2 px-3.5 py-3" data-history-conflicts-load-error>
          <QtermFormMessage variant="error" role="alert">{{ conflictsError }}</QtermFormMessage>
          <div class="flex">
            <QtermButton
              type="button"
              variant="outline"
              size="sm"
              :disabled="conflictsLoading"
              data-history-conflicts-retry
              @click="loadConflicts"
            >
              <RefreshCw class="size-3.5" aria-hidden="true" />
              {{ t('settings.historySync.retry') }}
            </QtermButton>
          </div>
        </div>

        <template v-else>
          <QtermFormMessage
            v-if="conflictError"
            variant="error"
            role="alert"
            class="mx-3.5 mt-1"
            data-history-conflict-error
          >
            {{ conflictError }}
          </QtermFormMessage>

          <p
            v-if="!conflicts.length"
            class="m-0 px-3.5 py-4 text-xs leading-5 text-qt-muted"
            data-history-conflicts-empty
          >
            {{ t('settings.historySync.conflicts.empty') }}
          </p>

          <ul v-else class="m-0 flex list-none flex-col p-0">
            <li
              v-for="conflict in conflicts"
              :key="conflict.id"
              class="flex flex-wrap items-center justify-between gap-3 border-b border-solid border-b-qt-divider px-3.5 py-3 last:border-b-0"
              data-history-conflict
            >
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
                  <span class="break-words text-sm font-medium text-qt-text" data-history-conflict-label>
                    {{ conflictLabelText(conflict) }}
                  </span>
                  <span class="text-xs text-qt-muted" aria-hidden="true">·</span>
                  <span class="break-words text-xs leading-5 text-qt-muted" data-history-conflict-device>
                    {{ conflict.deviceName || '—' }}
                  </span>
                </div>
                <p
                  v-if="conflictFieldsText(conflict)"
                  class="m-0 mt-1 flex items-start gap-1.5 text-xs leading-5 text-qt-muted"
                  data-history-conflict-fields
                >
                  <CircleAlert class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                  <span class="min-w-0 break-words">{{ conflictFieldsText(conflict) }}</span>
                </p>
                <p class="m-0 mt-1 text-xs leading-5 text-qt-muted" data-history-conflict-at>
                  {{ formatTimestamp(conflict.at) }}
                </p>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <QtermButton
                  type="button"
                  variant="outline"
                  size="sm"
                  :disabled="conflictBusy"
                  data-history-conflict-local
                  @click="resolveConflict(conflict, ResolveChoice.ResolveLocal)"
                >
                  {{ t('settings.historySync.conflicts.local') }}
                </QtermButton>
                <QtermButton
                  type="button"
                  variant="outline"
                  size="sm"
                  :disabled="conflictBusy"
                  data-history-conflict-remote
                  @click="resolveConflict(conflict, ResolveChoice.ResolveRemote)"
                >
                  {{ t('settings.historySync.conflicts.remote') }}
                </QtermButton>
              </div>
            </li>
          </ul>
        </template>
      </div>
    </template>
  </section>
</template>

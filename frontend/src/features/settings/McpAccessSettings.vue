<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Ref } from 'vue'
import { Check, Copy, Server, Wrench } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermFormMessage,
  QtermInput,
  QtermSettingsRow,
  QtermSettingsSectionHeader,
  QtermSwitch,
} from '../../components/common'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../../components/common/form-controls'
import { ScrollArea } from '../../components/common/control-primitives'
import HostSelectionDialog from '../../components/dialogs/HostSelectionDialog.vue'
import { useI18n } from '../../locales'
import { writeClipboardText } from '../../services/clipboard'
import { toast } from '../../services/toast'
import {
  applyMcpAccessSettings,
  applyMcpHttpSettings,
  clearMcpAccessAudit,
  getMcpAccessState,
  getMcpHttpState,
  resetMcpHttpToken,
  type McpAccessAuditEntry,
  type McpAccessSettings,
  type McpAccessState,
  type McpHttpState,
} from '../../services/mcpAccess'
import McpToolPickerDialog from './McpToolPickerDialog.vue'

const { t } = useI18n()

const state = ref<McpAccessState | null>(null)
const draft = ref<McpAccessSettings | null>(null)
const busy = ref(false)
const error = ref('')

const ready = computed(() => state.value !== null && draft.value !== null && !busy.value)

const hostDialogOpen = ref(false)
const toolDialogOpen = ref(false)

const httpState = ref<McpHttpState | null>(null)
const httpBusy = ref(false)
const httpError = ref('')
const httpPortText = ref('')
const copiedToken = ref(false)
let copyTimer: number | undefined
const copiedEndpoint = ref(false)
let endpointCopyTimer: number | undefined

const AUDIT_PAGE_SIZE = 20
const visibleAuditCount = ref(AUDIT_PAGE_SIZE)
const auditScrollRef = ref<{ viewport?: unknown } | null>(null)

const httpReady = computed(() => httpState.value !== null && !httpBusy.value)

const modeOptions = computed(() => [
  { value: 'observe' as const, label: t('application.mcp.observe') },
  { value: 'ask' as const, label: t('application.mcp.ask') },
  { value: 'allow-all' as const, label: t('application.mcp.allowAll') },
])

const modeHelp = computed(() => {
  if (draft.value?.mode === 'allow-all') return t('application.mcp.allowAllHelp')
  if (draft.value?.mode === 'ask') return t('application.mcp.askHelp')
  return t('application.mcp.observeHelp')
})

const hostSelectionSummary = computed(() => {
  const count = draft.value?.allowedHosts.length ?? 0
  return count === 0 ? t('application.mcp.allHosts') : t('application.mcp.hostsSelected', { count })
})

const toolSelectionSummary = computed(() => {
  const count = draft.value?.allowedTools.length ?? 0
  return count === 0 ? t('application.mcp.allTools') : t('application.mcp.toolsSelected', { count })
})

const selectedHostIdsForDialog = computed(() => {
  const selected = draft.value?.allowedHosts ?? []
  if (selected.length > 0) return [...selected]
  return (state.value?.hosts ?? []).map((host) => host.id)
})

const selectedToolNamesForDialog = computed(() => {
  const selected = draft.value?.allowedTools ?? []
  if (selected.length > 0) return [...selected]
  return (state.value?.tools ?? []).map((tool) => tool.name)
})

const auditEntries = computed(() => [...(state.value?.audit ?? [])].reverse())
const visibleAudit = computed(() => auditEntries.value.slice(0, visibleAuditCount.value))
const hasMoreAudit = computed(() => visibleAuditCount.value < auditEntries.value.length)

function acceptState(next: McpAccessState): void {
  state.value = next
  draft.value = {
    mode: next.settings.mode,
    allowedTools: [...next.settings.allowedTools],
    allowedHosts: [...next.settings.allowedHosts],
    transferRoot: next.settings.transferRoot,
  }
  if (next.audit.length === 0) visibleAuditCount.value = AUDIT_PAGE_SIZE
}

async function load(): Promise<void> {
  error.value = ''
  visibleAuditCount.value = AUDIT_PAGE_SIZE
  try {
    acceptState(await getMcpAccessState())
  } catch {
    error.value = t('application.mcp.loadFailed')
  }
}

function accessSnapshot(): McpAccessSettings | null {
  if (!draft.value) return null
  return {
    mode: draft.value.mode,
    allowedTools: [...draft.value.allowedTools],
    allowedHosts: [...draft.value.allowedHosts],
    transferRoot: draft.value.transferRoot,
  }
}

async function persistAccess(next: McpAccessSettings): Promise<void> {
  if (!state.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    acceptState(await applyMcpAccessSettings(next))
    toast.success(t('application.mcp.saved'))
  } catch {
    acceptState(state.value)
    error.value = t('application.mcp.saveFailed')
  } finally {
    busy.value = false
  }
}

function setMode(value: unknown): void {
  if (!draft.value) return
  const mode = value === 'allow-all' || value === 'ask' ? value : 'observe'
  if (draft.value.mode === mode) return
  draft.value.mode = mode
  const next = accessSnapshot()
  if (next) void persistAccess(next)
}

function setTransferRoot(value: string | number): void {
  if (!draft.value) return
  draft.value.transferRoot = String(value)
}

function applyTransferRoot(): void {
  if (!draft.value || !state.value) return
  if (draft.value.transferRoot === state.value.settings.transferRoot) return
  const next = accessSnapshot()
  if (next) void persistAccess(next)
}

function applyHostSelection(value: { hostIds: string[] }): void {
  if (!draft.value || !state.value) return
  const available = new Set(state.value.hosts.map((host) => host.id))
  const selected = [...new Set(value.hostIds.filter((id) => available.has(id)))]
  draft.value.allowedHosts = selected.length === 0 || selected.length === state.value.hosts.length ? [] : selected
  hostDialogOpen.value = false
  const next = accessSnapshot()
  if (next) void persistAccess(next)
}

function applyToolSelection(value: string[]): void {
  if (!draft.value || !state.value) return
  const available = new Set(state.value.tools.map((tool) => tool.name))
  const selected = [...new Set(value.filter((name) => available.has(name)))]
  draft.value.allowedTools = selected.length === 0 || selected.length === state.value.tools.length ? [] : selected
  toolDialogOpen.value = false
  const next = accessSnapshot()
  if (next) void persistAccess(next)
}

function resetAuditPaging(): void {
  visibleAuditCount.value = AUDIT_PAGE_SIZE
}

function loadMoreAudit(): void {
  if (!hasMoreAudit.value) return
  visibleAuditCount.value += AUDIT_PAGE_SIZE
}

async function clearAudit(): Promise<void> {
  if (!state.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    acceptState(await clearMcpAccessAudit())
    resetAuditPaging()
    toast.success(t('application.mcp.auditCleared'))
  } catch {
    error.value = t('application.mcp.auditClearFailed')
  } finally {
    busy.value = false
  }
}

function clearCopyTimer(): void {
  if (copyTimer !== undefined) {
    window.clearTimeout(copyTimer)
    copyTimer = undefined
  }
}
function clearEndpointCopyTimer(): void {
  if (endpointCopyTimer !== undefined) {
    window.clearTimeout(endpointCopyTimer)
    endpointCopyTimer = undefined
  }
}

function acceptHttpState(next: McpHttpState): void {
  if (httpState.value && httpState.value.token !== next.token) {
    clearCopyTimer()
    copiedToken.value = false
  }
  if (httpState.value && httpState.value.endpoint !== next.endpoint) {
    clearEndpointCopyTimer()
    copiedEndpoint.value = false
  }
  httpState.value = next
  httpPortText.value = String(next.port)
}

async function loadHttp(): Promise<void> {
  httpError.value = ''
  try {
    acceptHttpState(await getMcpHttpState())
  } catch {
    httpError.value = t('application.mcp.httpLoadFailed')
  }
}

async function setHttpEnabled(value: boolean): Promise<void> {
  if (!httpState.value || httpBusy.value) return
  const previous = httpState.value
  httpState.value = { ...previous, enabled: value }
  httpBusy.value = true
  httpError.value = ''
  try {
    acceptHttpState(await applyMcpHttpSettings({ enabled: value, port: previous.port }))
    toast.success(t('application.mcp.httpApplied'))
  } catch {
    acceptHttpState(previous)
    httpError.value = t('application.mcp.httpSaveFailed')
  } finally {
    httpBusy.value = false
  }
}

function setHttpPort(value: string | number): void {
  httpPortText.value = String(value)
  if (httpError.value === t('application.mcp.httpInvalidPort')) httpError.value = ''
}

async function applyHttpPort(): Promise<void> {
  if (!httpState.value || httpBusy.value) return
  const text = httpPortText.value.trim()
  const port = Number(text)
  if (!/^\d+$/.test(text) || port < 1024 || port > 65535) {
    httpError.value = t('application.mcp.httpInvalidPort')
    return
  }
  if (port === httpState.value.port) {
    if (httpError.value === t('application.mcp.httpInvalidPort')) httpError.value = ''
    httpPortText.value = String(port)
    return
  }
  const previous = httpState.value
  httpBusy.value = true
  httpError.value = ''
  try {
    acceptHttpState(await applyMcpHttpSettings({ enabled: previous.enabled, port }))
    toast.success(t('application.mcp.httpApplied'))
  } catch {
    httpPortText.value = String(previous.port)
    httpError.value = t('application.mcp.httpSaveFailed')
  } finally {
    httpBusy.value = false
  }
}

async function resetHttpToken(): Promise<void> {
  if (!httpState.value || httpBusy.value) return
  httpBusy.value = true
  httpError.value = ''
  try {
    acceptHttpState(await resetMcpHttpToken())
    toast.success(t('application.mcp.httpTokenResetDone'))
  } catch {
    httpError.value = t('application.mcp.httpTokenResetFailed')
  } finally {
    httpBusy.value = false
  }
}

async function copyHttpToken(): Promise<void> {
  const token = httpState.value?.token
  if (!token) return
  try {
    await writeClipboardText(token)
    copiedToken.value = true
    clearCopyTimer()
    copyTimer = window.setTimeout(() => {
      copiedToken.value = false
      copyTimer = undefined
    }, 1500)
    toast.success(t('application.mcp.httpTokenCopied'))
  } catch {
    toast.error(t('application.mcp.httpTokenCopyFailed'))
  }
}

async function copyHttpEndpoint(): Promise<void> {
  const endpoint = httpState.value?.endpoint
  if (!endpoint) return
  try {
    await writeClipboardText(endpoint)
    copiedEndpoint.value = true
    clearEndpointCopyTimer()
    endpointCopyTimer = window.setTimeout(() => {
      copiedEndpoint.value = false
      endpointCopyTimer = undefined
    }, 1500)
    toast.success(t('application.mcp.httpEndpointCopied'))
  } catch {
    toast.error(t('application.mcp.httpEndpointCopyFailed'))
  }
}

function decisionLabel(entry: McpAccessAuditEntry): string {
  if (entry.decision === 'allowed') return t('application.mcp.auditAllowed')
  if (entry.decision === 'pending') return t('application.mcp.auditPending')
  return t('application.mcp.auditDenied')
}

function outcomeLabel(entry: McpAccessAuditEntry): string {
  switch (entry.outcome) {
    case 'success':
      return t('application.mcp.auditSuccess')
    case 'error':
      return t('application.mcp.auditError')
    case 'denied':
      return t('application.mcp.auditOutcomeDenied')
    case 'pending':
      return t('application.mcp.auditOutcomePending')
    default:
      return t('application.mcp.auditOutcomePending')
  }
}

function transportLabel(transport: string): string {
  if (transport === 'http') return t('application.mcp.transportHttp')
  if (transport === 'stdio') return t('application.mcp.transportStdio')
  return t('application.mcp.transportUnknown')
}

function transportTagClass(transport: string): string {
  if (transport === 'http') return 'border-qt-accent/40 bg-qt-accent/10 text-qt-accent'
  if (transport === 'stdio') return 'border-qt-border bg-qt-subtle text-qt-text'
  return 'border-qt-border bg-qt-subtle text-qt-muted'
}

function decisionTagClass(entry: McpAccessAuditEntry): string {
  if (entry.decision === 'allowed') return 'border-qt-success/40 bg-qt-success/10 text-qt-success'
  if (entry.decision === 'pending') return 'border-qt-warning/40 bg-qt-warning/10 text-qt-warning'
  return 'border-qt-danger/40 bg-qt-danger/10 text-qt-danger'
}

function outcomeBorderClass(entry: McpAccessAuditEntry): string {
  if (entry.outcome === 'success') return 'border-qt-success/40'
  if (entry.outcome === 'error' || entry.outcome === 'denied') return 'border-qt-danger/40'
  return 'border-qt-warning/40'
}

function formatAuditTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const pad = (part: number): string => String(part).padStart(2, '0')
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

function resolveScrollViewport(area: { viewport?: unknown } | null): HTMLElement | null {
  const exposed = area?.viewport as { viewportElement?: HTMLElement | null } | HTMLElement | null | undefined
  if (!exposed) return null
  if (exposed instanceof HTMLElement) return exposed
  return exposed.viewportElement instanceof HTMLElement ? exposed.viewportElement : null
}

const SCROLL_LOAD_THRESHOLD = 64

function bindScrollLoad(area: { viewport?: unknown } | null, loadMore: () => void): (() => void) | undefined {
  const viewport = resolveScrollViewport(area)
  if (!viewport) return undefined
  const handler = (): void => {
    if (viewport.scrollTop + viewport.clientHeight >= viewport.scrollHeight - SCROLL_LOAD_THRESHOLD) loadMore()
  }
  viewport.addEventListener('scroll', handler, { passive: true })
  return () => viewport.removeEventListener('scroll', handler)
}

function bindScrollLoadOnRef(area: Ref<{ viewport?: unknown } | null>, loadMore: () => void): void {
  let unbind: (() => void) | undefined
  watch(
    area,
    (value) => {
      unbind?.()
      unbind = bindScrollLoad(value, loadMore)
    },
    { flush: 'post' },
  )
  onBeforeUnmount(() => {
    unbind?.()
    unbind = undefined
  })
}

bindScrollLoadOnRef(auditScrollRef, loadMoreAudit)

onMounted(() => {
  void load()
  void loadHttp()
})

onBeforeUnmount(() => {
  clearCopyTimer()
  clearEndpointCopyTimer()
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <QtermSettingsSectionHeader :label="t('application.mcp.title')" :description="t('application.mcp.description')" />
    <div
      class="settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
    >
      <QtermSettingsRow :label="t('application.mcp.mode')" :description="modeHelp">
        <Select
          :model-value="draft?.mode ?? 'observe'"
          :disabled="!ready"
          :aria-label="t('application.mcp.mode')"
          @update:model-value="setMode"
        >
          <SelectTrigger class="w-44 shrink-0" data-mcp-mode>
            <SelectValue />
          </SelectTrigger>
          <SelectContent position="popper" align="end">
            <SelectItem v-for="option in modeOptions" :key="option.value" :value="option.value">
              {{ option.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </QtermSettingsRow>

      <QtermSettingsRow
        layout="stacked"
        :label="t('application.mcp.transferRoot')"
        :description="t('application.mcp.transferRootHelp')"
      >
        <QtermInput
          :model-value="draft?.transferRoot ?? ''"
          :disabled="!ready"
          class="w-full border-qt-border!"
          :placeholder="t('application.mcp.transferRootPlaceholder')"
          :aria-label="t('application.mcp.transferRoot')"
          data-mcp-transfer-root
          spellcheck="false"
          autocomplete="off"
          @update:model-value="setTransferRoot"
          @blur="applyTransferRoot"
          @keydown.enter.prevent="applyTransferRoot"
        />
      </QtermSettingsRow>

      <QtermSettingsRow :label="t('application.mcp.hosts')" :description="t('application.mcp.hostsHelp')">
        <QtermButton
          variant="outline"
          size="sm"
          type="button"
          class="shrink-0 gap-1.5 text-xs"
          :disabled="!ready || !state?.hosts.length"
          data-mcp-hosts-button
          @click="hostDialogOpen = true"
        >
          <Server :size="14" aria-hidden="true" />
          <span data-mcp-hosts-summary>{{ hostSelectionSummary }}</span>
        </QtermButton>
      </QtermSettingsRow>

      <QtermSettingsRow :label="t('application.mcp.tools')" :description="t('application.mcp.toolsHelp')">
        <QtermButton
          variant="outline"
          size="sm"
          type="button"
          class="shrink-0 gap-1.5 text-xs"
          :disabled="!ready || !state?.tools.length"
          data-mcp-tools-button
          @click="toolDialogOpen = true"
        >
          <Wrench :size="14" aria-hidden="true" />
          <span data-mcp-tools-summary>{{ toolSelectionSummary }}</span>
        </QtermButton>
      </QtermSettingsRow>

      <div v-if="error" class="px-3.5 pb-3.5">
        <QtermFormMessage as="small" variant="error">{{ error }}</QtermFormMessage>
      </div>
    </div>

    <QtermSettingsSectionHeader
      :label="t('application.mcp.httpTitle')"
      :description="t('application.mcp.httpDescription')"
    />
    <div
      class="settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
    >
      <QtermSettingsRow :label="t('application.mcp.httpTitle')">
        <QtermSwitch
          :model-value="httpState?.enabled ?? false"
          :disabled="!httpReady"
          :aria-label="t('application.mcp.httpTitle')"
          data-mcp-http-enabled
          @update:model-value="(value: boolean) => void setHttpEnabled(value)"
        />
      </QtermSettingsRow>
      <QtermSettingsRow :label="t('application.mcp.httpPort')" :description="t('application.mcp.httpPortHelp')">
        <QtermInput
          :model-value="httpPortText"
          :disabled="!httpReady"
          class="w-28 shrink-0"
          :aria-label="t('application.mcp.httpPort')"
          data-mcp-http-port
          inputmode="numeric"
          spellcheck="false"
          autocomplete="off"
          @update:model-value="setHttpPort"
          @blur="applyHttpPort"
          @keydown.enter.prevent="applyHttpPort"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        layout="stacked"
        :label="t('application.mcp.httpEndpoint')"
        :description="httpState?.error || undefined"
      >
        <div class="relative min-w-0">
          <QtermInput
            :model-value="httpState?.endpoint ?? ''"
            class="w-full pr-10 font-mono"
            :aria-label="t('application.mcp.httpEndpoint')"
            :placeholder="t('application.mcp.httpNotRunning')"
            data-mcp-http-endpoint
            readonly
            spellcheck="false"
            autocomplete="off"
          />
          <IconButton
            variant="ghost"
            size="icon-sm"
            class="absolute top-1/2 right-1 -translate-y-1/2"
            :label="copiedEndpoint ? t('application.mcp.httpEndpointCopied') : t('application.mcp.httpEndpointCopy')"
            :disabled="!httpReady || !httpState?.endpoint"
            data-mcp-http-endpoint-copy
            @click="copyHttpEndpoint"
          >
            <Check v-if="copiedEndpoint" :size="14" aria-hidden="true" />
            <Copy v-else :size="14" aria-hidden="true" />
          </IconButton>
        </div>
      </QtermSettingsRow>
      <QtermSettingsRow
        layout="stacked"
        :label="t('application.mcp.httpToken')"
        :description="t('application.mcp.httpTokenHelp')"
      >
        <div class="flex min-w-0 items-center gap-2">
          <div class="relative min-w-0 flex-1">
            <QtermInput
              :model-value="httpState?.token ?? ''"
              class="w-full pr-10 font-mono"
              :aria-label="t('application.mcp.httpToken')"
              data-mcp-http-token
              readonly
              spellcheck="false"
              autocomplete="off"
            />
            <IconButton
              variant="ghost"
              size="icon-sm"
              class="absolute top-1/2 right-1 -translate-y-1/2"
              :label="copiedToken ? t('application.mcp.httpTokenCopied') : t('application.mcp.httpTokenCopy')"
              :disabled="!httpReady || !httpState?.token"
              data-mcp-http-token-copy
              @click="copyHttpToken"
            >
              <Check v-if="copiedToken" :size="14" aria-hidden="true" />
              <Copy v-else :size="14" aria-hidden="true" />
            </IconButton>
          </div>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            :disabled="!httpReady"
            data-mcp-http-token-reset
            @click="resetHttpToken"
          >
            {{ t('application.mcp.httpTokenReset') }}
          </QtermButton>
        </div>
      </QtermSettingsRow>
      <div v-if="httpError" class="px-3.5 pb-3.5">
        <QtermFormMessage as="small" variant="error">{{ httpError }}</QtermFormMessage>
      </div>
    </div>

    <QtermSettingsSectionHeader
      class="flex-cb gap-3"
      :label="t('application.mcp.auditTitle')"
      :description="t('application.mcp.auditDescription')"
    >
      <template #actions>
        <QtermButton
          variant="outline"
          size="sm"
          type="button"
          :disabled="!ready || !state?.audit.length"
          data-mcp-audit-clear
          @click="clearAudit"
        >
          {{ t('application.mcp.auditClear') }}
        </QtermButton>
      </template>
    </QtermSettingsSectionHeader>
    <div
      class="settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
    >
      <p v-if="!state?.audit.length" class="px-3.5 pt-3.5 pb-3.5 text-xs text-qt-muted" data-mcp-audit-empty>
        {{ t('application.mcp.auditEmpty') }}
      </p>
      <template v-else>
        <ScrollArea ref="auditScrollRef" type="hover" class="h-[320px] overflow-hidden" data-mcp-audit>
          <ul class="flex flex-col gap-2 px-3.5 pt-3.5 pb-3.5">
            <li
              v-for="entry in visibleAudit"
              :key="entry.id"
              class="flex flex-col gap-1 rounded-lg border border-solid px-2.5 py-2 text-xs"
              :class="outcomeBorderClass(entry)"
              :data-mcp-audit-entry="entry.id"
              :data-mcp-audit-outcome="entry.outcome"
              :title="outcomeLabel(entry)"
            >
              <div class="flex min-w-0 flex-wrap items-center gap-1.5">
                <span
                  class="inline-flex shrink-0 items-center rounded border border-solid px-1.5 py-0.5 text-[11px] leading-none font-medium"
                  :class="transportTagClass(entry.transport)"
                  :data-mcp-audit-transport="entry.transport"
                >
                  {{ transportLabel(entry.transport) }}
                </span>
                <span class="min-w-0 truncate font-mono text-qt-text" data-mcp-audit-tool>{{ entry.tool }}</span>
                <span
                  class="inline-flex shrink-0 items-center rounded border border-solid px-1.5 py-0.5 text-[11px] leading-none font-medium"
                  :class="decisionTagClass(entry)"
                  data-mcp-audit-decision
                >
                  {{ decisionLabel(entry) }}
                </span>
                <span class="sr-only" data-mcp-audit-outcome-label>{{ outcomeLabel(entry) }}</span>
                <time
                  class="ml-auto shrink-0 text-qt-muted tabular-nums"
                  :datetime="entry.time"
                  :title="entry.time"
                  data-mcp-audit-time
                >
                  {{ formatAuditTime(entry.time) }}
                </time>
              </div>
              <div
                v-if="entry.target || entry.errorCode"
                class="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5"
              >
                <span
                  v-if="entry.target"
                  class="min-w-0 truncate text-qt-muted"
                  :title="entry.target"
                  data-mcp-audit-target
                >
                  {{ entry.target }}
                </span>
                <span v-if="entry.errorCode" class="shrink-0 text-qt-danger">{{ entry.errorCode }}</span>
              </div>
            </li>
          </ul>
        </ScrollArea>
        <div class="flex items-center justify-end gap-2 px-3.5 pb-3.5 pt-1">
          <span class="text-xs text-qt-muted tabular-nums" data-mcp-audit-count>
            {{ visibleAudit.length }}/{{ state.audit.length }}
          </span>
          <QtermButton
            v-if="hasMoreAudit"
            variant="ghost"
            size="sm"
            type="button"
            class="text-xs"
            data-mcp-audit-more
            @click="loadMoreAudit"
          >
            {{ t('application.mcp.auditLoadMore') }}
          </QtermButton>
        </div>
      </template>
    </div>

    <HostSelectionDialog
      :open="hostDialogOpen"
      :title="t('application.mcp.hostDialogTitle')"
      :description="t('application.mcp.hostDialogDescription')"
      :hosts="state?.hosts ?? []"
      :selected-host-ids="selectedHostIdsForDialog"
      :confirm-label="t('application.mcp.confirm')"
      :cancel-label="t('application.mcp.cancel')"
      :clear-label="t('application.mcp.clear')"
      @update:open="hostDialogOpen = $event"
      @confirm="applyHostSelection"
    />
    <McpToolPickerDialog
      :open="toolDialogOpen"
      :tools="state?.tools ?? []"
      :selected-tools="selectedToolNamesForDialog"
      :mode="draft?.mode ?? 'observe'"
      @update:open="toolDialogOpen = $event"
      @confirm="applyToolSelection"
    />
  </div>
</template>

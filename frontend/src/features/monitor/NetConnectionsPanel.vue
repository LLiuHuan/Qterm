<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowRight, ChevronDown, Network } from '@lucide/vue'
import { QtermEmptyState, QtermSearchField } from '@/components/common'
import {
  ScrollArea,
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/common/control-primitives'
import QtermLoadMore from '@/components/common/layout/QtermLoadMore.vue'
import RefreshIconButton from '@/components/common/button/RefreshIconButton.vue'
import { useI18n } from '@/locales'
import { createMonitorGateway, type NetConnection } from '@/services/monitor'
import { errorMessage, translateErrorKey } from '@/services/errors'

const props = withDefaults(
  defineProps<{
    sessionId?: string

    available?: boolean
  }>(),
  { sessionId: '', available: false },
)

const { t } = useI18n()
const gateway = createMonitorGateway()

const REFRESH_INTERVAL = 15_000

const PAGE_SIZE = 50

const connections = ref<NetConnection[]>([])
const supported = ref(true)
const processVisible = ref(true)
const warning = ref('')
const loading = ref(false)
const error = ref('')
const query = ref('')
const sortKey = ref<'port' | 'state'>('port')
const sortDesc = ref(false)

const protocolFilter = ref('all')

const visibleLimit = ref(PAGE_SIZE)

const processHint = computed(() => (processVisible.value ? '' : t('shell.monitor.net.processHidden')))

const warningText = computed(() => (warning.value ? translateErrorKey(warning.value) : ''))

function localPort(local: string): number {
  const match = /(\d+)$/.exec(local)
  return match ? Number(match[1]) : 0
}

const protocols = computed(() => {
  const seen = new Set<string>()
  for (const item of connections.value) {
    const protocol = item.protocol.trim().toUpperCase()
    if (protocol) seen.add(protocol)
  }
  return [...seen].sort((a, b) => a.localeCompare(b))
})

const filterOptions = computed(() => [
  { value: 'all', label: t('shell.monitor.net.filterAll') },
  ...protocols.value.map((protocol) => ({ value: protocol, label: protocol })),
])

const visibleConnections = computed(() => {
  const keyword = query.value.trim().toLowerCase()
  const matched = keyword
    ? connections.value.filter(
        (item) =>
          item.protocol.toLowerCase().includes(keyword) ||
          item.state.toLowerCase().includes(keyword) ||
          item.local.toLowerCase().includes(keyword) ||
          item.remote.toLowerCase().includes(keyword) ||
          item.process.toLowerCase().includes(keyword) ||
          String(item.pid).includes(keyword),
      )
    : connections.value
  const filtered =
    protocolFilter.value === 'all'
      ? matched
      : matched.filter((item) => item.protocol.trim().toUpperCase() === protocolFilter.value)
  const sorted = [...filtered].sort((a, b) => {
    if (sortKey.value === 'port') {
      const diff = localPort(a.local) - localPort(b.local)
      return sortDesc.value ? -diff : diff
    }
    const diff = a.state.localeCompare(b.state)
    return sortDesc.value ? -diff : diff
  })
  return sorted
})

const pagedConnections = computed(() =>
  visibleConnections.value.slice(0, Math.min(visibleLimit.value, visibleConnections.value.length)),
)

function loadMoreConnections(): void {
  visibleLimit.value = Math.min(visibleConnections.value.length, visibleLimit.value + PAGE_SIZE)
}

watch([query, sortKey, sortDesc, protocolFilter], () => {
  visibleLimit.value = PAGE_SIZE
})

watch(protocols, (list) => {
  if (protocolFilter.value !== 'all' && !list.includes(protocolFilter.value)) {
    protocolFilter.value = 'all'
  }
})

function toggleSort(key: 'port' | 'state'): void {
  if (sortKey.value === key) {
    sortDesc.value = !sortDesc.value
    return
  }
  sortKey.value = key
  sortDesc.value = key === 'state'
}

function stateClass(state: string): string {
  switch (state) {
    case 'LISTEN':
      return 'bg-qt-info/10 text-qt-info'
    case 'ESTAB':
      return 'bg-qt-success/10 text-qt-success'
    case 'TIME-WAIT':
    case 'CLOSE-WAIT':
    case 'LAST-ACK':
    case 'SYN-SENT':
    case 'SYN-RECV':
    case 'FIN-WAIT-1':
    case 'FIN-WAIT-2':
      return 'bg-qt-warning/10 text-qt-warning'
    default:
      return 'bg-qt-muted/10 text-qt-muted'
  }
}

function protocolClass(protocol: string): string {
  switch (protocol.trim().toUpperCase()) {
    case 'TCP':
      return 'bg-qt-info/10 text-qt-info'
    case 'UDP':
      return 'bg-violet-500/10 text-violet-600 dark:text-violet-400'
    default:
      return 'bg-qt-muted/10 text-qt-muted'
  }
}

function stateLabel(state: string): string {
  return state || '—'
}

function showProcess(item: NetConnection): boolean {
  return processVisible.value && item.process !== ''
}

async function refresh(): Promise<void> {
  if (!props.available || !props.sessionId || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const snapshot = await gateway.netConnections(props.sessionId)
    connections.value = snapshot.connections
    supported.value = snapshot.supported
    processVisible.value = snapshot.processVisible
    warning.value = snapshot.warning
  } catch (cause) {
    error.value = errorMessage(cause, t('shell.monitor.net.failed'))
  } finally {
    loading.value = false
  }
}

let timer: number | undefined
function startTimer(): void {
  stopTimer()
  timer = window.setInterval(() => {
    if (document.visibilityState === 'visible') void refresh()
  }, REFRESH_INTERVAL)
}
function stopTimer(): void {
  if (timer !== undefined) window.clearInterval(timer)
  timer = undefined
}

onMounted(() => {
  void refresh()
  startTimer()
})
onBeforeUnmount(stopTimer)

watch(
  () => [props.sessionId, props.available],
  () => void refresh(),
)
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div v-if="!props.available" class="flex-1">
      <QtermEmptyState
        :icon="Network"
        :title="t('shell.monitor.noSession')"
        :description="t('shell.monitor.noSessionHint')"
      />
    </div>

    <div v-else-if="!supported" class="flex-1">
      <QtermEmptyState
        :icon="Network"
        :title="t('shell.monitor.net.unsupported')"
        :description="t('shell.monitor.net.unsupportedHint')"
      />
    </div>

    <div v-else class="flex min-h-0 flex-1 flex-col">
      <div class="shrink-0 space-y-2 px-2 pb-2 pt-2">
        <QtermSearchField
          v-model="query"
          v-bind="{ ariaLabel: t('shell.monitor.net.search') }"
          :placeholder="t('shell.monitor.net.search')"
          :clear-label="t('shell.toolPanel.clearSearch')"
        />

        <div
          class="flex min-w-0 flex-wrap items-center gap-1"
          role="group"
          :aria-label="t('shell.monitor.net.filterProtocol')"
        >
          <button
            v-for="option in filterOptions"
            :key="option.value"
            type="button"
            class="shrink-0 rounded-md px-2 py-0.5 text-[11px] transition-colors"
            :class="
              protocolFilter === option.value
                ? 'bg-qt-text/10 font-medium text-qt-text ring-1 ring-qt-border'
                : 'text-qt-muted hover:bg-qt-hover hover:text-qt-text'
            "
            :aria-pressed="protocolFilter === option.value"
            :data-protocol-filter="option.value"
            @click="protocolFilter = option.value"
          >
            {{ option.label }}
          </button>
        </div>
        <div class="flex min-w-0 items-center gap-1">
          <button
            type="button"
            class="inline-flex min-w-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm transition-colors"
            :class="sortKey === 'state' ? 'bg-qt-info/10 text-qt-info' : 'text-qt-info hover:bg-qt-info/10'"
            :aria-pressed="sortKey === 'state'"
            :aria-label="t('shell.monitor.net.state')"
            @click="toggleSort('state')"
          >
            <span class="truncate">{{ t('shell.monitor.net.state') }}</span>
            <ChevronDown
              v-if="sortKey === 'state'"
              :size="16"
              aria-hidden="true"
              :class="{ 'rotate-180': !sortDesc }"
            />
          </button>
          <button
            type="button"
            class="inline-flex min-w-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm transition-colors"
            :class="sortKey === 'port' ? 'bg-qt-warning/10 text-qt-warning' : 'text-qt-warning hover:bg-qt-warning/10'"
            :aria-pressed="sortKey === 'port'"
            :aria-label="t('shell.monitor.net.port')"
            @click="toggleSort('port')"
          >
            <span class="truncate">{{ t('shell.monitor.net.port') }}</span>
            <ChevronDown v-if="sortKey === 'port'" :size="16" aria-hidden="true" :class="{ 'rotate-180': !sortDesc }" />
          </button>
          <span class="ml-auto shrink-0 px-1 text-sm text-qt-muted">{{
            t('shell.monitor.net.count', { count: visibleConnections.length })
          }}</span>
          <RefreshIconButton
            :label="t('shell.monitor.net.refresh')"
            :spinning="loading"
            icon-class="size-3.5"
            @click="refresh"
          />
          <span v-if="loading" class="sr-only">{{ t('shell.monitor.net.loading') }}</span>
        </div>
        <div v-if="processHint" class="text-[11px] text-qt-muted">{{ processHint }}</div>
      </div>
      <div v-if="error" class="px-2 pb-2 text-xs text-qt-danger">{{ error }}</div>
      <div
        v-else-if="warningText"
        class="mx-2 mb-2 rounded-lg bg-qt-warning/10 px-2 py-1.5 text-xs text-qt-warning"
        role="status"
      >
        {{ warningText }}
      </div>
      <ScrollArea
        class="monitor-scroll min-h-0 min-w-0 w-full max-w-full flex-1 overflow-hidden"
        type="hover"
        :scroll-hide-delay="600"
        :aria-label="t('shell.monitor.net.description')"
      >
        <TooltipProvider :delay-duration="350">
          <div class="monitor-scroll-content min-h-full w-full min-w-0 max-w-full space-y-2 px-2 pb-2">
            <article
              v-for="item in pagedConnections"
              :key="`${item.protocol}-${item.local}-${item.remote}-${item.pid}-${item.process}`"
              class="min-w-0 rounded-[10px] border border-qt-border px-3 py-2.5"
            >
              <div class="flex min-w-0 items-center gap-2">
                <span
                  class="shrink-0 rounded px-1.5 py-0.5 font-mono text-[11px] uppercase"
                  :class="protocolClass(item.protocol)"
                  :aria-label="`${t('shell.monitor.net.protocol')} ${item.protocol}`"
                  >{{ item.protocol }}</span
                >
                <span
                  class="shrink-0 rounded px-1.5 py-0.5 text-[11px]"
                  :class="stateClass(item.state)"
                  :aria-label="`${t('shell.monitor.net.state')} ${stateLabel(item.state)}`"
                  >{{ stateLabel(item.state) }}</span
                >
                <span v-if="item.pid > 0" class="ml-auto shrink-0 font-mono text-[11px] tabular-nums text-qt-muted"
                  >PID {{ item.pid }}</span
                >
              </div>
              <div class="mt-1.5 flex min-w-0 items-center gap-1 font-mono text-xs text-qt-text">
                <Tooltip>
                  <TooltipTrigger as-child>
                    <span class="min-w-0 flex-1 cursor-default truncate" tabindex="0" data-net-address="local">{{
                      item.local || '—'
                    }}</span>
                  </TooltipTrigger>
                  <TooltipContent class="max-w-[min(24rem,80vw)] font-mono break-all">{{
                    item.local || '—'
                  }}</TooltipContent>
                </Tooltip>
                <ArrowRight :size="12" class="shrink-0 text-qt-muted" aria-hidden="true" />
                <Tooltip>
                  <TooltipTrigger as-child>
                    <span
                      class="min-w-0 flex-1 cursor-default truncate text-qt-muted"
                      tabindex="0"
                      data-net-address="remote"
                      >{{ item.remote || '—' }}</span
                    >
                  </TooltipTrigger>
                  <TooltipContent class="max-w-[min(24rem,80vw)] font-mono break-all">{{
                    item.remote || '—'
                  }}</TooltipContent>
                </Tooltip>
              </div>
              <div v-if="showProcess(item)" class="mt-1 truncate text-xs text-qt-muted">{{ item.process }}</div>
            </article>
            <div v-if="pagedConnections.length === 0" class="px-2 py-6 text-center text-xs text-qt-muted">
              {{ loading ? t('shell.monitor.net.loading') : t('shell.monitor.net.empty') }}
            </div>

            <QtermLoadMore
              :visible="pagedConnections.length"
              :total="visibleConnections.length"
              :load-more-label="t('shell.common.loadMore')"
              @load-more="loadMoreConnections"
            />
          </div>
        </TooltipProvider>
      </ScrollArea>
    </div>
  </div>
</template>

<style scoped>
.monitor-scroll :deep([data-slot='scroll-area-viewport'] > div) {
  width: 100%;
  min-width: 0;
  max-width: 100%;
}
</style>

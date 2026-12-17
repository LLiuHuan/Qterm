<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Link2 } from '@lucide/vue'
import { QtermButton, QtermEmptyState } from '@/components/common'
import { ScrollArea } from '@/components/common/control-primitives'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '@/components/common/dialog'
import { useI18n } from '@/locales'
import {
  createPortForwardGateway,
  type PortForwardConfig,
  type PortForwardConnection,
  type PortForwardGateway,
} from '../../services/forwards'
import { forwardDisplayName, forwardSummary } from './forwardView'

const props = withDefaults(
  defineProps<{
    open: boolean

    forward?: PortForwardConfig | null

    forwards?: PortForwardConfig[] | null

    gateway?: PortForwardGateway | null
  }>(),
  { forward: null, forwards: null, gateway: null },
)

const emit = defineEmits<{ 'update:open': [value: boolean] }>()

const { t } = useI18n()
const gateway = props.gateway ?? createPortForwardGateway()

interface ConnectionRow {
  connection: PortForwardConnection
  forwardName: string
}

const rows = ref<ConnectionRow[]>([])
const error = ref('')
const loading = ref(false)

let loadedOnce = false

const now = ref(Date.now())

const summaryMode = computed(() => props.forwards !== null)

const summaryKey = computed(() => (props.forwards ?? []).map((item) => item.id).join('|'))

const forwardLabel = computed(() => (props.forward ? forwardDisplayName(props.forward) : ''))
const title = computed(() => t('shell.forwards.connections.title'))
const description = computed(() => {
  const hint = t('shell.forwards.connections.hint')
  if (summaryMode.value) return hint
  return props.forward ? `${forwardSummary(props.forward)} · ${hint}` : hint
})
const badge = computed(() =>
  rows.value.length > 0 ? t('shell.forwards.connections.badge', { count: rows.value.length }) : '',
)

let timer: number | undefined

let requestSeq = 0

function targets(): PortForwardConfig[] {
  if (props.forwards !== null) return props.forwards
  return props.forward ? [props.forward] : []
}

async function refresh(): Promise<void> {
  const list = targets()
  if (list.length === 0) {
    rows.value = []
    loading.value = false
    return
  }
  const seq = ++requestSeq

  const showLoading = !loadedOnce
  loading.value = showLoading

  const results = await Promise.allSettled(
    list.map(async (forward) => ({ forward, list: await gateway.connections(forward.id) })),
  )
  if (seq !== requestSeq) return
  const next: ConnectionRow[] = []
  let failed = false
  results.forEach((result) => {
    if (result.status === 'rejected') {
      failed = true
      return
    }
    result.value.list.forEach((connection) => {
      next.push({ connection, forwardName: forwardDisplayName(result.value.forward) })
    })
  })
  next.sort((left, right) => right.connection.startedAt - left.connection.startedAt)

  if ((!failed || rows.value.length === 0) && !sameRows(rows.value, next)) rows.value = next
  error.value = failed ? t('shell.forwards.connections.failed') : ''
  loadedOnce = true
  loading.value = false
}

function sameRows(current: ConnectionRow[], next: ConnectionRow[]): boolean {
  if (current.length !== next.length) return false
  return current.every((row, index) => {
    const other = next[index]
    return (
      row.connection.id === other.connection.id &&
      row.connection.source === other.connection.source &&
      row.connection.target === other.connection.target &&
      row.connection.startedAt === other.connection.startedAt &&
      row.forwardName === other.forwardName
    )
  })
}

function stopTimer(): void {
  if (timer !== undefined) {
    window.clearInterval(timer)
    timer = undefined
  }
}

watch(
  () => [props.open, props.forward?.id ?? '', summaryMode.value ? summaryKey.value : ''] as const,
  ([open]) => {
    stopTimer()
    requestSeq++
    loadedOnce = false
    if (!open) {
      rows.value = []
      error.value = ''
      loading.value = false
      return
    }
    now.value = Date.now()
    void refresh()
    timer = window.setInterval(() => {
      now.value = Date.now()
      void refresh()
    }, 1000)
  },
  { immediate: true },
)

onBeforeUnmount(stopTimer)

function clock(timestamp: number): string {
  const date = new Date(timestamp)
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

function duration(startedAt: number): string {
  const seconds = Math.max(0, Math.floor((now.value - startedAt) / 1000))
  if (seconds < 60) return t('shell.forwards.connections.durationSeconds', { count: seconds })
  if (seconds < 3600) return t('shell.forwards.connections.durationMinutes', { count: Math.floor(seconds / 60) })
  return t('shell.forwards.connections.durationHours', {
    hours: Math.floor(seconds / 3600),
    minutes: Math.floor((seconds % 3600) / 60),
  })
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="(open) => emit('update:open', open)">
    <QtermDialogContent
      v-if="props.open"
      size="md"
      :data-forward-connections-mode="summaryMode ? 'summary' : 'single'"
      data-forward-connections-dialog
    >
      <QtermDialogHeader :title="title" :description="description" :badge="badge" @close="emit('update:open', false)" />
      <div class="dialog-body flex min-h-0 flex-col gap-2">
        <div v-if="!summaryMode || loading" class="flex min-w-0 flex-wrap items-center gap-2 text-xs text-qt-muted">
          <span v-if="!summaryMode" class="min-w-0 [overflow-wrap:anywhere] text-sm font-medium text-qt-text">{{
            forwardLabel
          }}</span>
          <span v-if="loading" class="text-qt-muted">{{ t('shell.forwards.connections.loading') }}</span>
        </div>

        <p v-if="error" class="m-0 text-xs text-qt-danger" role="alert">{{ error }}</p>

        <QtermEmptyState
          v-if="rows.length === 0 && !loading"
          variant="outlined"
          :icon="Link2"
          :title="t('shell.forwards.connections.empty')"
          :description="t('shell.forwards.connections.emptyHint')"
        />

        <ScrollArea
          v-else
          type="hover"
          :scroll-hide-delay="600"
          class="max-h-[320px] min-h-0 [&>[data-slot='scroll-area-viewport']]:max-h-[320px]"
        >
          <ul class="m-0 flex list-none flex-col gap-1.5 p-0">
            <li
              v-for="row in rows"
              :key="row.connection.id"
              class="rounded-md border border-qt-border px-2.5 py-2"
              :data-forward-connection="row.connection.id"
            >
              <div
                v-if="row.forwardName"
                class="mb-1 min-w-0 truncate text-[11px] text-qt-muted"
                data-forward-connection-rule
              >
                {{ row.forwardName }}
              </div>
              <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-xs">
                <code class="min-w-0 [overflow-wrap:anywhere] font-mono text-qt-text">{{ row.connection.source }}</code>
                <span class="shrink-0 text-qt-muted" aria-hidden="true">→</span>
                <code
                  class="min-w-0 [overflow-wrap:anywhere] font-mono"
                  :class="row.connection.target ? 'text-qt-text' : 'text-qt-muted'"
                  >{{ row.connection.target || t('shell.forwards.connections.unknownTarget') }}</code
                >
              </div>
              <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-qt-muted">
                <span>{{ t('shell.forwards.connections.startedAt') }} {{ clock(row.connection.startedAt) }}</span>
                <span class="whitespace-nowrap tabular-nums"
                  >{{ t('shell.forwards.connections.duration') }} {{ duration(row.connection.startedAt) }}</span
                >
              </div>
            </li>
          </ul>
        </ScrollArea>
      </div>
      <QtermDialogFooter>
        <div></div>
        <div class="dialog-footer-actions flex items-center gap-[8px]">
          <QtermButton variant="outline" data-forward-connections-refresh @click="refresh">{{
            t('shell.forwards.connections.refresh')
          }}</QtermButton>
          <QtermButton data-forward-connections-close @click="emit('update:open', false)">{{
            t('shell.forwards.connections.close')
          }}</QtermButton>
        </div>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

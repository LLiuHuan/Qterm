<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { IconButton, QtermButton, QtermFormMessage, QtermSwitch } from '../../components/common'
import { QtermCombobox, type QtermComboboxOption } from '../../components/common/form-controls'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { writeClipboardText } from '../../services/clipboard'
import type { DockerContainer, DockerContainerLogsOptions, DockerGateway } from '../../services/docker'
import { errorMessage } from '../../services/errors'
import { toast } from '../../services/toast'
import { useI18n } from '@/locales'

const props = defineProps<{
  open: boolean
  container: DockerContainer | null
  gateway: DockerGateway
  sessionId: string
}>()

const emit = defineEmits<{ close: []; terminal: [] }>()
const { t } = useI18n()

const SINCE_OPTIONS = [
  { value: '', labelKey: 'shell.docker.logsFilterAll' },
  { value: '24h', labelKey: 'shell.docker.logsFilterDay' },
  { value: '4h', labelKey: 'shell.docker.logsFilter4Hours' },
  { value: '1h', labelKey: 'shell.docker.logsFilterHour' },
  { value: '10m', labelKey: 'shell.docker.logsFilter10Minutes' },
] as const

const TAIL_OPTIONS = [
  { value: 0, labelKey: 'shell.docker.logsLinesAll' },
  { value: 100, labelKey: 'shell.docker.logsLinesCount' },
  { value: 200, labelKey: 'shell.docker.logsLinesCount' },
  { value: 500, labelKey: 'shell.docker.logsLinesCount' },
  { value: 1000, labelKey: 'shell.docker.logsLinesCount' },
] as const

const FOLLOW_INTERVAL_MS = 1000

const since = ref<string>('')
const tail = ref<number>(200)
const follow = ref(false)
const showTimestamps = ref(false)

const logs = ref('')
const loading = ref(false)
const error = ref('')
const viewport = ref<HTMLDivElement | null>(null)
let requestSequence = 0
let followTimer: number | undefined

let pinnedToBottom = true

const title = computed(() =>
  props.container ? t('shell.docker.logsDialogTitle', { name: props.container.name }) : t('shell.docker.logs'),
)

const sinceOptions = computed<QtermComboboxOption[]>(() =>
  SINCE_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) })),
)

const tailOptions = computed<QtermComboboxOption[]>(() =>
  TAIL_OPTIONS.map((option) => ({
    value: option.value,
    label:
      option.value === 0 ? t('shell.docker.logsLinesAll') : t('shell.docker.logsLinesCount', { count: option.value }),
  })),
)

const options = computed<DockerContainerLogsOptions>(() => ({
  tail: tail.value,
  since: since.value,
  timestamps: showTimestamps.value,
}))

function isAtBottom(): boolean {
  const element = viewport.value
  if (!element) return true

  return element.scrollHeight - element.scrollTop - element.clientHeight <= 4
}

function onScroll(): void {
  pinnedToBottom = isAtBottom()
}

async function scrollToBottom(): Promise<void> {
  await nextTick()
  const element = viewport.value
  if (element) element.scrollTop = element.scrollHeight
}

async function load(): Promise<void> {
  const container = props.container
  const containerLogs = props.gateway.containerLogs
  if (!container || !containerLogs) {
    error.value = t('shell.docker.logsUnavailable')
    return
  }
  const sequence = ++requestSequence
  loading.value = true
  try {
    const text = await containerLogs.call(props.gateway, props.sessionId, container.id, options.value)
    if (sequence !== requestSequence) return
    logs.value = text
    error.value = ''
    if (pinnedToBottom) await scrollToBottom()
  } catch (cause) {
    if (sequence !== requestSequence) return

    if (!logs.value) error.value = errorMessage(cause, t('shell.docker.logsSnapshotFailed'))
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

function stopFollow(): void {
  if (followTimer !== undefined) {
    window.clearInterval(followTimer)
    followTimer = undefined
  }
}

function startFollow(): void {
  stopFollow()
  followTimer = window.setInterval(() => void load(), FOLLOW_INTERVAL_MS)
}

watch(
  () => [props.open, props.container?.id, since.value, tail.value, showTimestamps.value] as const,
  ([open]) => {
    if (!open) {
      requestSequence += 1
      logs.value = ''
      error.value = ''
      loading.value = false
      pinnedToBottom = true
      stopFollow()
      return
    }
    pinnedToBottom = true
    void load()
  },
  { immediate: true },
)

watch(follow, (enabled) => {
  if (enabled) startFollow()
  else stopFollow()
})

watch(
  () => props.open,
  (open) => {
    if (!open) follow.value = false
  },
)

onBeforeUnmount(stopFollow)

async function copyLogs(): Promise<void> {
  if (!logs.value) return
  try {
    await writeClipboardText(logs.value)
    toast.success(t('shell.docker.copied'))
  } catch (cause) {
    toast.error(errorMessage(cause, t('shell.docker.copyFailed')))
  }
}

function clearLogs(): void {
  follow.value = false
  stopFollow()
  logs.value = ''
  error.value = ''
}

function downloadName(): string {
  const name = props.container?.name || 'container'
  const now = new Date()
  const pad = (value: number): string => String(value).padStart(2, '0')
  const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
  return `${name}-${stamp}.log`
}

async function downloadLogs(): Promise<void> {
  const save = props.gateway.saveContainerLogs
  if (!save) {
    toast.error(t('shell.docker.logsSaveUnavailable'))
    return
  }
  if (!logs.value) {
    toast.error(t('shell.docker.logsNothingToSave'))
    return
  }
  try {
    const saved = await save.call(props.gateway, logs.value, downloadName())
    if (saved) toast.success(t('shell.docker.logsSaved'))
  } catch (cause) {
    toast.error(errorMessage(cause, t('shell.docker.logsSaveFailed')))
  }
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="(open) => !open && emit('close')">
    <QtermDialogContent
      v-if="props.open"
      size="3xl"
      class="docker-logs-dialog"
      data-testid="docker-logs-dialog"
      @pointer-down-outside="(event) => event.preventDefault()"
    >
      <QtermDialogHeader :title="title" @close="emit('close')" />
      <div class="dialog-body flex flex-col gap-2">
        <div class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2">
          <div class="flex items-center gap-1.5 text-xs text-qt-muted">
            <span class="shrink-0">{{ t('shell.docker.logsFilter') }}</span>
            <QtermCombobox
              :model-value="since"
              :options="sinceOptions"
              class="w-32"
              data-testid="docker-logs-filter"
              @update:model-value="(value) => (since = String(value ?? ''))"
            />
          </div>
          <div class="flex items-center gap-1.5 text-xs text-qt-muted">
            <span class="shrink-0">{{ t('shell.docker.logsLines') }}</span>
            <QtermCombobox
              :model-value="tail"
              :options="tailOptions"
              class="w-24"
              data-testid="docker-logs-lines"
              @update:model-value="(value) => (tail = Number(value ?? 0))"
            />
          </div>
          <div class="flex items-center gap-1.5 text-xs text-qt-muted">
            <QtermSwitch
              :model-value="follow"
              size="sm"
              data-testid="docker-logs-follow"
              @update:model-value="(value) => (follow = value === true)"
            />
            <span>{{ t('shell.docker.logsFollow') }}</span>
          </div>
          <div class="flex items-center gap-1.5 text-xs text-qt-muted">
            <QtermSwitch
              :model-value="showTimestamps"
              size="sm"
              data-testid="docker-logs-timestamps"
              @update:model-value="(value) => (showTimestamps = value === true)"
            />
            <span>{{ t('shell.docker.logsTimestamps') }}</span>
          </div>
          <span class="flex-1" />
          <div class="flex items-center gap-1">
            <IconButton
              size="icon-sm"
              :label="t('shell.docker.logsRefresh')"
              data-testid="docker-logs-refresh"
              @click="load"
            >
              <svg
                :class="[
                  'size-3.5',
                  loading ? 'animate-[qterm-spin_900ms_linear_infinite] motion-reduce:animate-none' : '',
                ]"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path d="M21 12a9 9 0 1 1-3-6.7" />
                <path d="M21 3v6h-6" />
              </svg>
            </IconButton>
            <IconButton
              size="icon-sm"
              :label="t('shell.docker.logsDownload')"
              :disabled="!logs"
              data-testid="docker-logs-download"
              @click="downloadLogs"
            >
              <svg
                class="size-3.5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path d="M12 3v12" />
                <path d="m7 10 5 5 5-5" />
                <path d="M4 21h16" />
              </svg>
            </IconButton>
            <IconButton
              size="icon-sm"
              :label="t('shell.docker.logsClear')"
              data-testid="docker-logs-clear"
              @click="clearLogs"
            >
              <svg
                class="size-3.5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path d="M3 6h18" />
                <path d="M8 6V4h8v2" />
                <path d="M19 6l-1 14H6L5 6" />
              </svg>
            </IconButton>
            <QtermButton size="sm" variant="outline" data-testid="docker-logs-terminal" @click="emit('terminal')">
              {{ t('shell.docker.logsInTerminal') }}
            </QtermButton>
          </div>
        </div>
        <QtermFormMessage v-if="error" variant="error">{{ error }}</QtermFormMessage>

        <div ref="viewport" class="docker-logs-view" data-testid="docker-logs-viewport" @scroll.passive="onScroll">
          <pre v-if="logs" class="docker-logs-text m-0 p-2 text-xs text-qt-text" data-testid="docker-logs-text">{{
            logs
          }}</pre>
          <p v-else-if="loading" class="m-0 p-2 text-xs text-qt-muted">{{ t('shell.docker.logsLoading') }}</p>
          <p v-else class="m-0 p-2 text-xs text-qt-muted">{{ t('shell.docker.logsSnapshotEmpty') }}</p>
        </div>
      </div>
      <QtermDialogFooter>
        <QtermButton variant="outline" data-testid="docker-logs-copy" :disabled="!logs" @click="copyLogs">
          {{ t('shell.docker.logsCopy') }}
        </QtermButton>
        <QtermButton variant="outline" @click="emit('close')">{{ t('shell.common.close') }}</QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

<style scoped>
.docker-logs-view {
  height: min(56vh, 520px);
  overflow: auto;
  border: 1px solid var(--qt-border);
  border-radius: 6px;
  background: color-mix(in srgb, var(--qt-panel) 60%, transparent);
}

.docker-logs-text {
  font-family: var(--qt-font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);

  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  tab-size: 2;
}
</style>

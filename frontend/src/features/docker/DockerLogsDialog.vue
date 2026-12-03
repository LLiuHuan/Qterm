<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { QtermButton, QtermCheckbox, QtermFormMessage } from '../../components/common'
import { Select, SelectContent, SelectItem, SelectTrigger } from '../../components/common/form-controls'
import { ScrollArea } from '../../components/common/control-primitives'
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
  { value: 'all', labelKey: 'shell.docker.logsFilterAll' },
  { value: '24h', labelKey: 'shell.docker.logsFilterDay' },
  { value: '4h', labelKey: 'shell.docker.logsFilter4Hours' },
  { value: '1h', labelKey: 'shell.docker.logsFilterHour' },
  { value: '10m', labelKey: 'shell.docker.logsFilter10Minutes' },
] as const

const TAIL_OPTIONS = [0, 100, 200, 500, 1000] as const

const FOLLOW_INTERVAL_MS = 1000

const sinceOption = ref<string>('all')
const tail = ref<number>(200)
const follow = ref(false)
const showTimestamps = ref(false)

const logs = ref('')
const loading = ref(false)
const error = ref('')
const scrollRef = ref<InstanceType<typeof ScrollArea> | null>(null)
let requestSequence = 0
let followTimer: number | undefined

let pinnedToBottom = true

let clearAnchor = ''

const filterLabel = computed(() => {
  const option = SINCE_OPTIONS.find((item) => item.value === sinceOption.value) ?? SINCE_OPTIONS[0]
  return t(option.labelKey)
})

const linesLabel = computed(() =>
  tail.value === 0 ? t('shell.docker.logsLinesAll') : t('shell.docker.logsLinesCount', { count: tail.value }),
)

const title = computed(() =>
  props.container ? t('shell.docker.logsDialogTitle', { name: props.container.name }) : t('shell.docker.logs'),
)

const options = computed<DockerContainerLogsOptions>(() => ({
  tail: tail.value,
  since: sinceOption.value === 'all' ? '' : sinceOption.value,
  timestamps: showTimestamps.value,
}))

function viewportElement(): HTMLElement | null {
  const root = scrollRef.value?.$el as HTMLElement | undefined
  return root?.querySelector<HTMLElement>('[data-slot="scroll-area-viewport"]') ?? null
}

function isAtBottom(): boolean {
  const element = viewportElement()
  if (!element) return true

  return element.scrollHeight - element.scrollTop - element.clientHeight <= 4
}

function onScroll(): void {
  pinnedToBottom = isAtBottom()
}

async function scrollToBottom(): Promise<void> {
  await nextTick()
  const element = viewportElement()
  if (element) element.scrollTop = element.scrollHeight
}

function afterClearAnchor(text: string): string {
  if (!clearAnchor) return text
  const index = text.lastIndexOf(clearAnchor)
  if (index < 0) {
    clearAnchor = ''
    return text
  }
  const remaining = text.slice(index + clearAnchor.length).replace(/^\r?\n/, '')
  return remaining.trim() ? remaining : ''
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
    logs.value = afterClearAnchor(text)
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
  () => [props.open, props.container?.id, sinceOption.value, tail.value, showTimestamps.value] as const,
  ([open]) => {
    if (!open) {
      requestSequence += 1
      clearAnchor = ''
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

onMounted(() => {
  pinnedToBottom = isAtBottom()
})

onBeforeUnmount(() => {
  stopFollow()
})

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
  const lines = logs.value.replace(/(?:\r?\n)+$/, '').split('\n')
  clearAnchor = logs.value.trim() === '' ? '' : (lines.at(-1) ?? '')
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
    <QtermDialogContent v-if="props.open" size="3xl" class="docker-logs-dialog" data-testid="docker-logs-dialog">
      <QtermDialogHeader :title="title" @close="emit('close')" />
      <div class="dialog-body flex flex-col gap-2">
        <div class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2">
          <div class="flex h-7 items-center gap-1.5 text-xs text-qt-muted">
            <span class="shrink-0">{{ t('shell.docker.logsFilter') }}</span>
            <Select :model-value="sinceOption" @update:model-value="(value) => (sinceOption = String(value ?? 'all'))">
              <SelectTrigger size="sm" class="w-32 text-xs" data-testid="docker-logs-filter">
                <span class="truncate">{{ filterLabel }}</span>
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="option in SINCE_OPTIONS" :key="option.value" :value="option.value">
                  {{ t(option.labelKey) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex h-7 items-center gap-1.5 text-xs text-qt-muted">
            <span class="shrink-0">{{ t('shell.docker.logsLines') }}</span>
            <Select :model-value="String(tail)" @update:model-value="(value) => (tail = Number(value ?? 0))">
              <SelectTrigger size="sm" class="w-24 text-xs" data-testid="docker-logs-lines">
                <span class="truncate">{{ linesLabel }}</span>
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="option in TAIL_OPTIONS" :key="option" :value="String(option)">
                  {{
                    option === 0 ? t('shell.docker.logsLinesAll') : t('shell.docker.logsLinesCount', { count: option })
                  }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div
            class="flex h-7 cursor-pointer items-center gap-1.5 rounded-[6px] border px-2 text-xs transition-colors hover:border-qt-accent hover:text-qt-text"
            :class="follow ? 'border-qt-accent text-qt-text' : 'border-qt-border text-qt-muted'"
            @click="follow = !follow"
          >
            <QtermCheckbox
              :model-value="follow"
              class="pointer-events-none size-3.5"
              data-testid="docker-logs-follow"
              @click.stop
              @update:model-value="(value) => (follow = value === true)"
            />
            <span class="select-none">{{ t('shell.docker.logsFollow') }}</span>
          </div>
          <div
            class="flex h-7 cursor-pointer items-center gap-1.5 rounded-[6px] border px-2 text-xs transition-colors hover:border-qt-accent hover:text-qt-text"
            :class="showTimestamps ? 'border-qt-accent text-qt-text' : 'border-qt-border text-qt-muted'"
            @click="showTimestamps = !showTimestamps"
          >
            <QtermCheckbox
              :model-value="showTimestamps"
              class="pointer-events-none size-3.5"
              data-testid="docker-logs-timestamps"
              @click.stop
              @update:model-value="(value) => (showTimestamps = value === true)"
            />
            <span class="select-none">{{ t('shell.docker.logsTimestamps') }}</span>
          </div>
          <span class="flex-1" />
          <div class="flex h-7 items-center gap-1">
            <QtermButton
              v-if="!follow"
              size="sm"
              variant="outline"
              data-testid="docker-logs-refresh"
              :disabled="loading"
              @click="load"
            >
              {{ t('shell.docker.logsRefresh') }}
            </QtermButton>
            <QtermButton
              size="sm"
              variant="outline"
              data-testid="docker-logs-download"
              :disabled="!logs"
              @click="downloadLogs"
            >
              {{ t('shell.docker.logsDownload') }}
            </QtermButton>
            <QtermButton size="sm" variant="outline" data-testid="docker-logs-clear" @click="clearLogs">
              {{ t('shell.docker.logsClear') }}
            </QtermButton>
            <QtermButton size="sm" variant="outline" data-testid="docker-logs-terminal" @click="emit('terminal')">
              {{ t('shell.docker.logsInTerminal') }}
            </QtermButton>
          </div>
        </div>
        <QtermFormMessage v-if="error" variant="error">{{ error }}</QtermFormMessage>

        <ScrollArea
          ref="scrollRef"
          class="docker-logs-view"
          type="hover"
          data-testid="docker-logs-scroll"
          @scroll.capture="onScroll"
        >
          <pre v-if="logs" class="docker-logs-text m-0 p-2 text-xs text-qt-text" data-testid="docker-logs-text">{{
            logs
          }}</pre>
          <p v-else-if="loading" class="m-0 p-2 text-xs text-qt-muted">{{ t('shell.docker.logsLoading') }}</p>
          <p v-else class="m-0 p-2 text-xs text-qt-muted">{{ t('shell.docker.logsSnapshotEmpty') }}</p>
        </ScrollArea>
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

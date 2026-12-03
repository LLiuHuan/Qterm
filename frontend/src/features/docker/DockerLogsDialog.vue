<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RefreshIconButton, QtermButton, QtermFormMessage } from '../../components/common'
import { ScrollArea } from '../../components/common/control-primitives'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { writeClipboardText } from '../../services/clipboard'
import type { DockerContainer, DockerGateway } from '../../services/docker'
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

const TAIL_OPTIONS = [200, 500, 2000] as const
const tail = ref<number>(200)

const logs = ref('')
const loading = ref(false)
const error = ref('')
let requestSequence = 0

const title = computed(() =>
  props.container ? t('shell.docker.logsDialogTitle', { name: props.container.name }) : t('shell.docker.logs'),
)

async function load(): Promise<void> {
  const container = props.container
  const containerLogs = props.gateway.containerLogs
  if (!container || !containerLogs) {
    error.value = t('shell.docker.logsUnavailable')
    return
  }
  const sequence = ++requestSequence
  loading.value = true
  error.value = ''
  try {
    const text = await containerLogs.call(props.gateway, props.sessionId, container.id, tail.value)

    if (sequence !== requestSequence) return
    logs.value = text
  } catch (cause) {
    if (sequence !== requestSequence) return
    logs.value = ''
    error.value = errorMessage(cause, t('shell.docker.logsSnapshotFailed'))
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

watch(
  () => [props.open, props.container?.id, tail.value] as const,
  ([open]) => {
    if (!open) {
      requestSequence += 1
      logs.value = ''
      error.value = ''
      loading.value = false
      return
    }
    void load()
  },
  { immediate: true },
)

async function copyLogs(): Promise<void> {
  if (!logs.value) return
  try {
    await writeClipboardText(logs.value)
    toast.success(t('shell.docker.copied'))
  } catch (cause) {
    toast.error(errorMessage(cause, t('shell.docker.copyFailed')))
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
        <div class="flex shrink-0 items-center gap-1">
          <QtermButton
            v-for="option in TAIL_OPTIONS"
            :key="option"
            size="sm"
            :variant="option === tail ? 'default' : 'outline'"
            :data-testid="`docker-logs-tail-${option}`"
            @click="tail = option"
          >
            {{ t('shell.docker.logsTailOption', { count: option }) }}
          </QtermButton>
          <span class="flex-1" />
          <RefreshIconButton
            size="icon-sm"
            :label="t('shell.docker.logsRefresh')"
            :spinning="loading"
            data-testid="docker-logs-refresh"
            @click="load"
          />
          <QtermButton size="sm" variant="outline" :disabled="!logs" data-testid="docker-logs-copy" @click="copyLogs">
            {{ t('shell.docker.logsCopy') }}
          </QtermButton>
          <QtermButton size="sm" variant="outline" data-testid="docker-logs-terminal" @click="emit('terminal')">
            {{ t('shell.docker.logsInTerminal') }}
          </QtermButton>
        </div>
        <QtermFormMessage v-if="error" variant="error">{{ error }}</QtermFormMessage>

        <ScrollArea class="docker-logs-view" type="hover">
          <pre v-if="logs" class="docker-logs-text m-0 p-2 text-xs text-qt-text" data-testid="docker-logs-text">{{
            logs
          }}</pre>
          <p v-else-if="loading" class="m-0 p-2 text-xs text-qt-muted">{{ t('shell.docker.logsLoading') }}</p>
          <p v-else class="m-0 p-2 text-xs text-qt-muted">{{ t('shell.docker.logsSnapshotEmpty') }}</p>
        </ScrollArea>
      </div>
      <QtermDialogFooter>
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
  white-space: pre;
  tab-size: 2;
}
</style>

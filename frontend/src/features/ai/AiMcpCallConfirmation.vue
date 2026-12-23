<script setup lang="ts">
import { computed } from 'vue'
import { Ban, CircleAlert, Plug, Wrench } from '@lucide/vue'
import { QtermButton } from '../../components/common'
import { useI18n } from '../../locales'
import type { AgentStep } from '../../services/aiAgent'

const props = defineProps<{
  step: AgentStep
  disabled?: boolean
}>()

const emit = defineEmits<{ confirm: []; cancel: [] }>()
const { t } = useI18n()

interface McpCallPreview {
  serverId?: string
  serverName?: string
  transport?: string
  tool?: string
  arguments?: unknown
}

const preview = computed<McpCallPreview | null>(() => {
  const data = props.step.preview?.data
  if (props.step.preview?.kind === 'mcp_call' && data && typeof data === 'object') {
    return data as McpCallPreview
  }
  const raw = props.step.args
  if (raw && typeof raw === 'object') {
    const args = raw as { server_id?: unknown; tool?: unknown; arguments?: unknown }
    return {
      serverId: typeof args.server_id === 'string' ? args.server_id : '',
      tool: typeof args.tool === 'string' ? args.tool : '',
      arguments: args.arguments,
    }
  }
  return null
})

const serverLabel = computed(() => {
  const value = preview.value
  if (!value) return ''
  return value.serverName || value.serverId || ''
})

const toolLabel = computed(() => (preview.value?.tool ?? '').trim())

const formattedArguments = computed(() => {
  const args = preview.value?.arguments
  if (args === undefined || args === null) return ''
  if (typeof args === 'string') return args
  try {
    const text = JSON.stringify(args, null, 2)
    return text === '{}' ? '' : text
  } catch {
    return String(args)
  }
})

const hasArguments = computed(() => formattedArguments.value.trim() !== '')
</script>

<template>
  <div
    class="flex min-w-0 flex-col gap-2 rounded-lg border border-qt-warning/40 bg-qt-warning/5 p-3"
    data-ai-mcp-call-confirmation
  >
    <p class="m-0 flex items-center gap-1.5 text-xs font-medium text-qt-warning">
      <CircleAlert class="size-3.5 shrink-0" aria-hidden="true" />
      {{ t('shell.aiChat.confirmation.mcpCallTitle') }}
    </p>
    <p class="m-0 flex min-w-0 items-center gap-1.5 text-xs text-qt-muted">
      <Plug class="size-3.5 shrink-0" aria-hidden="true" />
      <span class="shrink-0">{{ t('shell.aiChat.confirmation.mcpServer') }}</span>
      <span class="truncate font-mono text-qt-text" data-ai-mcp-confirmation-server>
        {{ serverLabel || t('shell.aiChat.confirmation.mcpNoPreview') }}
      </span>
      <span v-if="preview?.transport" class="shrink-0 rounded border border-qt-border px-1 text-[10px] uppercase">
        {{ preview.transport }}
      </span>
    </p>
    <p class="m-0 flex min-w-0 items-center gap-1.5 text-xs text-qt-muted">
      <Wrench class="size-3.5 shrink-0" aria-hidden="true" />
      <span class="shrink-0">{{ t('shell.aiChat.confirmation.mcpTool') }}</span>
      <span class="truncate font-mono text-qt-text" data-ai-mcp-confirmation-tool>
        {{ toolLabel || t('shell.aiChat.confirmation.mcpNoPreview') }}
      </span>
    </p>
    <div class="flex min-w-0 flex-col gap-1">
      <span class="text-xs text-qt-muted">{{ t('shell.aiChat.confirmation.mcpArguments') }}</span>
      <pre
        v-if="hasArguments"
        data-ai-mcp-confirmation-args
        data-qt-thin-scrollbar
        class="m-0 max-h-40 overflow-auto rounded-md border-l-2 border-l-qt-warning/60 bg-qt-subtle/30 px-2 py-1.5 font-mono text-xs leading-5 whitespace-pre-wrap break-words text-qt-text"
        >{{ formattedArguments }}</pre>
      <p v-else class="m-0 text-xs text-qt-muted/70" data-ai-mcp-confirmation-no-args>
        {{ t('shell.aiChat.confirmation.mcpNoArguments') }}
      </p>
    </div>
    <p class="m-0 text-xs text-qt-muted" data-ai-mcp-confirmation-note>
      {{ t('shell.aiChat.confirmation.mcpNotRememberable') }}
    </p>
    <div class="flex items-center justify-end gap-2">
      <QtermButton
        size="sm"
        variant="outline"
        class="h-7! min-h-7! text-xs"
        :disabled="props.disabled"
        data-ai-mcp-reject
        @click="emit('cancel')"
      >
        <Ban class="size-3.5" aria-hidden="true" />
        {{ t('shell.aiChat.commandCard.skip') }}
      </QtermButton>
      <QtermButton
        size="sm"
        class="h-7! min-h-7! text-xs"
        :disabled="props.disabled"
        data-ai-mcp-approve
        @click="emit('confirm')"
      >
        <Plug class="size-3.5" aria-hidden="true" />
        {{ t('shell.aiChat.confirmation.mcpApprove') }}
      </QtermButton>
    </div>
  </div>
</template>

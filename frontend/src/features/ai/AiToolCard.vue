<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  Check,
  ChevronRightIcon,
  Clock,
  Copy,
  Eye,
  FileText,
  FolderOpen,
  MessageSquareText,
  Plug,
  Server,
  Wrench,
} from '@lucide/vue'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '../../components/common/control-primitives'
import { Tool } from '../../components/ai-elements/tool'
import { IconButton } from '../../components/common'
import { useI18n } from '../../locales'
import { writeClipboardText } from '../../services/clipboard'
import { StepKind, type AgentStep } from '../../services/aiAgent'
import { toast } from '../../services/toast'

const props = defineProps<{
  step: AgentStep
}>()

const { t } = useI18n()
const copied = ref(false)

const isCommand = computed(() => props.step.kind === StepKind.StepKindCommand)

const title = computed(() => {
  switch (props.step.kind) {
    case StepKind.StepKindListHosts:
      return t('shell.aiChat.tool.listHosts')
    case StepKind.StepKindGetHost:
      return t('shell.aiChat.tool.getHost')
    case StepKind.StepKindSftpList:
      return t('shell.aiChat.tool.sftpList')
    case StepKind.StepKindSftpReadFile:
      return t('shell.aiChat.tool.sftpReadFile')
    case StepKind.StepKindSftpWriteFile:
      return t('shell.aiChat.tool.sftpWriteFile')
    case StepKind.StepKindLocalListDir:
      return t('shell.aiChat.tool.localListDir')
    case StepKind.StepKindLocalReadFile:
      return t('shell.aiChat.tool.localReadFile')
    case StepKind.StepKindWebFetch:
      return t('shell.aiChat.tool.webFetch')
    case StepKind.StepKindMcpListServers:
      return t('shell.aiChat.tool.mcpListServers')
    case StepKind.StepKindMcpListTools:
      return t('shell.aiChat.tool.mcpListTools')
    case StepKind.StepKindMcpListResources:
      return t('shell.aiChat.tool.mcpListResources')
    case StepKind.StepKindMcpReadResource:
      return t('shell.aiChat.tool.mcpReadResource')
    case StepKind.StepKindMcpListPrompts:
      return t('shell.aiChat.tool.mcpListPrompts')
    case StepKind.StepKindMcpGetPrompt:
      return t('shell.aiChat.tool.mcpGetPrompt')
    case StepKind.StepKindMcpCall:
      return t('shell.aiChat.tool.mcpCall')
    case StepKind.StepKindScheduleTimer:
      return t('shell.aiChat.tool.scheduleTimer')
    case StepKind.StepKindListTimers:
      return t('shell.aiChat.tool.listTimers')
    case StepKind.StepKindCancelTimer:
      return t('shell.aiChat.tool.cancelTimer')
    case StepKind.StepKindWatchTerminalOutput:
      return t('shell.aiChat.tool.watchTerminalOutput')
    case StepKind.StepKindListTerminalWatches:
      return t('shell.aiChat.tool.listTerminalWatches')
    case StepKind.StepKindCancelTerminalWatch:
      return t('shell.aiChat.tool.cancelTerminalWatch')
    default:
      return props.step.title || props.step.kind
  }
})

const detail = computed(() => {
  const args = props.step.args as
    | {
        query?: string
        limit?: number
        host_id?: string
        path?: string
        size?: number
        url?: string
        server_id?: string
        tool?: string
        uri?: string
        name?: string
        after_seconds?: number
        message?: string
        pattern?: string
        label?: string
        id?: string
      }
    | undefined
  switch (props.step.kind) {
    case StepKind.StepKindListHosts: {
      const parts: string[] = []
      if (args?.query) parts.push(`query=${args.query}`)
      if (args?.limit) parts.push(`limit=${args.limit}`)
      return parts.join(' ')
    }
    case StepKind.StepKindGetHost:
      return args?.host_id ?? ''
    case StepKind.StepKindSftpList:
    case StepKind.StepKindSftpReadFile:
    case StepKind.StepKindSftpWriteFile:
    case StepKind.StepKindLocalListDir:
    case StepKind.StepKindLocalReadFile: {
      const path = args?.path ?? ''
      const size = (args as { size?: number } | undefined)?.size
      return size === undefined ? path : `${path} · ${size} B`
    }
    case StepKind.StepKindWebFetch: {
      const url = (args as { url?: string } | undefined)?.url ?? ''
      return url
    }
    case StepKind.StepKindMcpListServers:
      return args?.query ? `query=${args.query}` : ''
    case StepKind.StepKindMcpListTools: {
      const parts: string[] = []
      if (args?.server_id) parts.push(args.server_id)
      if (args?.query) parts.push(`query=${args.query}`)
      return parts.join(' ')
    }
    case StepKind.StepKindMcpListResources: {
      const parts: string[] = []
      if (args?.server_id) parts.push(args.server_id)
      if (args?.query) parts.push(`query=${args.query}`)
      return parts.join(' · ')
    }
    case StepKind.StepKindMcpReadResource: {
      const parts: string[] = []
      if (args?.server_id) parts.push(args.server_id)
      if (args?.uri) parts.push(args.uri)
      return parts.join(' · ')
    }
    case StepKind.StepKindMcpListPrompts: {
      const parts: string[] = []
      if (args?.server_id) parts.push(args.server_id)
      if (args?.query) parts.push(`query=${args.query}`)
      return parts.join(' · ')
    }
    case StepKind.StepKindMcpGetPrompt: {
      const parts: string[] = []
      if (args?.server_id) parts.push(args.server_id)
      if (args?.name) parts.push(args.name)
      return parts.join(' · ')
    }
    case StepKind.StepKindMcpCall: {
      const parts: string[] = []
      if (args?.server_id) parts.push(args.server_id)
      if (args?.tool) parts.push(args.tool)
      return parts.join(' · ')
    }
    case StepKind.StepKindScheduleTimer: {
      const parts: string[] = []
      if (args?.message) parts.push(args.message)
      if (args?.after_seconds) parts.push(`${args.after_seconds}s`)
      return parts.join(' · ')
    }
    case StepKind.StepKindWatchTerminalOutput: {
      const parts: string[] = []
      if (args?.label) parts.push(args.label)
      if (args?.pattern) parts.push(`/${args.pattern}/`)
      return parts.join(' · ')
    }
    case StepKind.StepKindCancelTimer:
    case StepKind.StepKindCancelTerminalWatch:
      return args?.id ?? ''
    default:
      return ''
  }
})

const icon = computed(() => {
  switch (props.step.kind) {
    case StepKind.StepKindSftpList:
      return FolderOpen
    case StepKind.StepKindSftpReadFile:
      return FileText
    case StepKind.StepKindMcpListTools:
      return Wrench
    case StepKind.StepKindMcpListResources:
      return FolderOpen
    case StepKind.StepKindMcpReadResource:
      return FileText
    case StepKind.StepKindMcpListPrompts:
      return MessageSquareText
    case StepKind.StepKindMcpCall:
      return Plug
    case StepKind.StepKindScheduleTimer:
    case StepKind.StepKindListTimers:
    case StepKind.StepKindCancelTimer:
      return Clock
    case StepKind.StepKindWatchTerminalOutput:
    case StepKind.StepKindListTerminalWatches:
    case StepKind.StepKindCancelTerminalWatch:
      return Eye
    default:
      return Server
  }
})

const tone = computed(() => {
  if (props.step.state === 'completed') return 'bg-qt-success'
  if (props.step.state === 'failed' || props.step.state === 'rejected' || props.step.state === 'timed_out')
    return 'bg-qt-danger'
  if (props.step.state === 'running') return 'bg-qt-accent'
  return 'bg-qt-muted'
})

const stateLabel = computed(() => {
  switch (props.step.state) {
    case 'completed':
      return t('shell.aiChat.agent.completed')
    case 'running':
      return t('shell.aiChat.agent.running')
    case 'failed':
      return t('shell.aiChat.agent.failed')
    case 'rejected':
      return t('shell.aiChat.agent.rejected')
    case 'cancelled':
      return t('shell.aiChat.agent.cancelled')
    case 'timed_out':
      return t('shell.aiChat.agent.timedOut')
    default:
      return t('shell.aiChat.agent.waiting')
  }
})

async function copyOutput(): Promise<void> {
  if (!props.step.observation) return
  await writeClipboardText(props.step.observation)
  copied.value = true
  window.setTimeout(() => {
    copied.value = false
  }, 1500)
  toast.success(t('shell.aiChat.tool.copied'))
}
</script>

<template>
  <Tool
    v-if="isCommand"
    :title="props.step.title || props.step.command || props.step.kind"
    :command="props.step.command || props.step.title || ''"
    :state="props.step.state"
    :output="props.step.observation ?? undefined"
    :exit-code="props.step.exitCode ?? undefined"
  />
  <Collapsible v-else class="flex w-full min-w-0 flex-col" data-ai-tool-card>
    <CollapsibleTrigger
      class="group/tool flex w-fit max-w-full min-w-0 cursor-pointer items-center gap-1 rounded-md text-left text-xs text-qt-muted outline-none transition-colors hover:text-qt-text focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <span class="size-1.5 shrink-0 rounded-full" :class="tone" aria-hidden="true" />
      <component :is="icon" class="size-3.5 shrink-0" aria-hidden="true" />
      <span class="shrink-0">{{ title }}</span>
      <span v-if="detail" class="truncate font-mono text-qt-muted/80">{{ detail }}</span>
      <span
        v-if="props.step.parallel"
        data-ai-tool-parallel
        class="shrink-0 rounded-full border border-qt-accent/30 bg-qt-accent/10 px-1.5 text-[10px] leading-4 font-medium text-qt-accent"
        :title="t('shell.aiChat.agent.parallelHint')"
        >{{ t('shell.aiChat.agent.parallelBadge') }}</span
      >
      <span class="shrink-0 text-qt-muted/70">{{ stateLabel }}</span>
      <ChevronRightIcon
        class="size-3.5 shrink-0 transition-transform group-data-[state=open]/tool:rotate-90"
        aria-hidden="true"
      />
    </CollapsibleTrigger>
    <CollapsibleContent class="mt-1 min-w-0">
      <template v-if="props.step.observation">
        <pre
          data-ai-tool-output
          data-qt-thin-scrollbar
          class="m-0 max-h-48 overflow-auto rounded-md border-l-2 bg-qt-subtle/30 px-2 py-1.5 font-mono text-xs leading-5 whitespace-pre-wrap break-words text-qt-muted"
          :class="props.step.state === 'completed' ? 'border-l-qt-success/60' : 'border-l-qt-danger/60'"
          >{{ props.step.observation }}</pre>
        <div class="mt-1 flex items-center gap-2">
          <IconButton :label="t('shell.aiChat.tool.copyOutput')" data-ai-tool-copy @click="copyOutput">
            <Check v-if="copied" class="size-3.5" />
            <Copy v-else class="size-3.5" />
          </IconButton>
          <span v-if="props.step.observationTruncated" class="text-xs text-qt-muted/70">
            {{ t('shell.aiChat.tool.truncated') }}
          </span>
        </div>
      </template>
      <p v-else class="m-0 text-xs text-qt-muted/70">{{ t('shell.aiChat.tool.noOutput') }}</p>
    </CollapsibleContent>
  </Collapsible>
</template>

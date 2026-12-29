<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowDown,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Database,
  Clock,
  History,
  Pencil,
  RefreshCw,
  Server,
  X,
  Sparkles,
  SquarePen,
  Terminal,
  Archive,
  CheckCircle2,
  Circle,
  GitFork,
  ListChecks,
  LoaderCircle,
  Paperclip,
  Search,
  Undo2,
} from '@lucide/vue'
import { IconButton, QtermButton, QtermInput } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import {
  CodeBlock,
  CodeBlockContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Message,
  MessageContent,
  MessageGroup,
  MessageFooter,
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceTitle,
} from '../../components/common/ai'
import { useI18n } from '../../locales'
import { toast } from '../../services/toast'
import { Events } from '@wailsio/runtime'
import {
  aiErrorMessage,
  compactAIConversation,
  normalizeContextBreakdown,
  runAIBackgroundCommand,
  startChatStream,
  type AIContextBreakdown,
  type AIMessage,
  type AIUsage,
} from '../../services/ai'
import { resolvedUsageTotal } from '../../services/aiUsage'
import { notifyAgentApproval } from '../../services/aiNotifications'
import {
  destructiveCommandReason,
  isClearlyReadOnlyCommand,
  reviewCommandWithAI,
  readApprovalMode,
  writeApprovalMode,
  type AIApprovalMode,
  type AIExecutionChannel,
} from '../../services/aiApproval'
import { applyCustomPrompt, loadAIContextSettings } from '../../services/aiContext'
import { loadAIMemoryPrompt } from '../../services/aiMemory'
import { hasWailsRuntime, whenWailsRuntime } from '../../services/runtime'
import {
  combineAIContextPrompt,
  loadAIPromptLibrary,
  toSlashSkillItems,
  type AIPromptSkill,
} from '../../services/aiPromptLibrary'
import {
  expandMentions,
  formatSnippetMention,
  formatSkillMention,
  formatTemplateMention,
  splitSkillMentions,
  type SkillMentionSegment,
} from '../../services/aiSkillMentions'
import { translateErrorKey } from '../../services/errors'
import { recordAudit } from '../../services/aiAudit'
import { clearAILaunch, useAILaunch } from '../../services/aiAgentLaunch'
import { runCommandInSession } from '../sessions/terminalInput'
import { readTerminalTail, TERMINAL_TAIL_LINES } from '../sessions/terminalTail'
import { captureCommandOutput } from '../../services/aiCommandCapture'
import { createSessionGateway, type SessionState } from '../../services/sessions'
import AiCommandCard from './AiCommandCard.vue'
import AiConfirmation from './AiConfirmation.vue'
import AiContextDialog from './AiContextDialog.vue'
import AiContextSourcesDialog from './AiContextSourcesDialog.vue'
import {
  addContextSource,
  buildContext,
  inferContextWindowTokens,
  readContextFile,
  resolveContextBudget,
  type AiContextSource,
  type ContextSourceInput,
  type ContextSourceErrorCode,
} from '../../services/aiContextSources'
import AiMessageText from './AiMessageText.vue'
import AiComposer from './AiComposer.vue'
import { Reasoning, ReasoningContent, ReasoningTrigger } from '../../components/ai-elements/reasoning'
import { Response } from '../../components/ai-elements/response'
import { Task } from '../../components/ai-elements/task'
import AiToolCard from './AiToolCard.vue'
import AiToolConfirmation from './AiToolConfirmation.vue'
import AiUserQuestion from './AiUserQuestion.vue'
import AiMcpCallConfirmation from './AiMcpCallConfirmation.vue'
import AiHostMentionMenu, { type MentionHost } from './AiHostMentionMenu.vue'
import AiSlashMenu, { type SlashMenuItem } from './AiSlashMenu.vue'
import AiHistoryDialog from '../../components/dialogs/AiHistoryDialog.vue'
import {
  findProvider,
  readActiveProviderID,
  readArchivedChats,
  readHistory,
  readProviders,
  writeActiveProviderID,
  writeProviders,
  writeHistory,
  type AIProvider,
  type ArchivedChat,
  type StoredMessage,
} from '../../services/aiProviders'
import {
  activateConversation,
  createConversation,
  listConversations,
  listLegacyConversations,
  migrateSessionConversations,
  makeMessage,
  readActiveConversation,
  readConversation,
  readLegacyAgentChats,
  removeConversation,
  saveConversation,
  type AiConversationRecord,
  type ConversationMessage,
} from '../../services/aiConversationStore'
import { useAiAgentTurn, type AiAgentTurnIdentity } from '../../composables/useAiAgentTurn'
import { requestSnippetCreator } from '../../services/snippetCreator'
import { createSnippetGateway, type Snippet } from '../../services/snippets'
import {
  extractThinkContent,
  looksLikeStructuredReply,
  parseStructuredReply,
  type StructuredReply,
} from '../../services/aiStructuredOutput'
import {
  AGENT_SETTINGS_CHANGED_EVENT,
  AgentPlanStatus,
  readAgentSettings,
  writeAgentSettings,
  RunState,
  StepKind,
  type AgentRun,
  type AgentStep,
} from '../../services/aiAgent'

const props = defineProps<{
  active: boolean

  terminalContext?: string

  hostId?: string

  availableHosts?: MentionHost[]
  sessionId?: string
  sessionTitle?: string
  sessionState?: SessionState

  chatMode?: 'ask' | 'agent'
}>()

const emit = defineEmits<{ 'update:mode': [value: 'ask' | 'agent'] }>()

const { t } = useI18n()

const globalMode = computed(() => !props.sessionId && !props.hostId)
const connectionAvailable = computed(() => props.sessionState === 'connected' || globalMode.value)

interface ChatMessage extends AIMessage {
  id?: string
  at?: number
  mode?: 'ask' | 'agent'
  providerId?: string
  model?: string
  agentRun?: AgentRun
  manualStepIds?: string[]
  targetTitle?: string

  legacy?: boolean
  reasoning?: string
  output?: string

  mentionText?: string
  executions?: StoredMessage['executions']
  usage?: AIUsage

  feedback?: 'up' | 'down'

  context?: AIContextBreakdown

  compacted?: boolean

  compactionGeneration?: number
}

const messages = ref<ChatMessage[]>([])
const conversation = ref<AiConversationRecord | null>(null)
const conversationId = ref('')
const activeAgentMessageId = ref('')
const draft = ref('')

const editingIndex = ref(-1)

const contextCompacting = ref(false)

const selectedHosts = ref<MentionHost[]>([])

const MAX_IMAGE_BYTES = 4 * 1024 * 1024
const MAX_IMAGE_COUNT = 10
const ALLOWED_IMAGE_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif']
const pendingImages = ref<string[]>([])

function imageBytes(dataUrl: string): number {
  const base64 = dataUrl.slice(dataUrl.indexOf(',') + 1)
  const padding = base64.endsWith('==') ? 2 : base64.endsWith('=') ? 1 : 0
  return Math.floor((base64.length * 3) / 4) - padding
}

function addPendingImages(dataUrls: string[]): void {
  for (const dataUrl of dataUrls) {
    const mediaType = dataUrl.slice(5, dataUrl.indexOf(';'))
    if (!ALLOWED_IMAGE_TYPES.includes(mediaType)) {
      toast.error(t('shell.aiChat.composer.imageUnsupported'))
      continue
    }
    if (imageBytes(dataUrl) > MAX_IMAGE_BYTES) {
      toast.error(t('shell.aiChat.composer.imageTooLarge'))
      continue
    }
    if (pendingImages.value.length >= MAX_IMAGE_COUNT) {
      toast.error(t('shell.aiChat.composer.imageLimit', { count: MAX_IMAGE_COUNT }))
      break
    }
    pendingImages.value = [...pendingImages.value, dataUrl]
  }
}

function removePendingImage(index: number): void {
  pendingImages.value = pendingImages.value.filter((_, current) => current !== index)
}

interface QueuedMessage {
  id: string
  text: string

  mentionText?: string

  images?: string[]
}
const queuedMessages = ref<QueuedMessage[]>([])

const displayLevel = ref(readAgentSettings().displayLevel)

const terminalContextLines = ref(readAgentSettings().terminalContextLines)
const autoTerminalActive = ref(false)
const mentionOpen = ref(false)
const selectedHostIds = computed(() => selectedHosts.value.map((host) => host.id))

watch(draft, (value: string, previous: string) => {
  if (!globalMode.value) return
  if (!value.endsWith('@') || value === previous) return
  const before = value.slice(0, -1)
  if (before !== '' && !/\s$/.test(before)) return
  mentionOpen.value = true
})

function chooseMentionHost(host: MentionHost): void {
  draft.value = draft.value.endsWith('@') ? draft.value.slice(0, -1) : draft.value
  if (!selectedHosts.value.some((item) => item.id === host.id)) selectedHosts.value.push(host)
  mentionOpen.value = false
}

function removeMentionHost(id: string): void {
  selectedHosts.value = selectedHosts.value.filter((host) => host.id !== id)
}
const busy = ref(false)
const error = ref('')
const contextSources = ref<AiContextSource[]>([])
const contextSourcesOpen = ref(false)
const contextSourcesError = ref('')
const contextReading = ref(false)
const requestContextText = ref('')
let contextGeneration = 0
const approvalMode = ref<AIApprovalMode>(readApprovalMode())
const executionChannel = ref<AIExecutionChannel>(readAgentSettings().executionChannel)
const backgroundAvailable = ref(true)
const sessionGateway = createSessionGateway()
const automaticWarningOpen = ref(false)
const executing = ref(false)
const reviewBusy = ref(false)

const requestUsage = ref<AIUsage | null>(null)
const requestStartedAt = ref<number | null>(null)
const requestDurationMs = ref<number | null>(null)
const firstTextDurationMs = ref<number | null>(null)

const contextDetailsOpen = ref(false)
const backgroundCancel = ref<(() => void) | null>(null)
const captureCancel = ref<(() => void) | null>(null)
const scroll = ref<InstanceType<typeof ScrollArea> | null>(null)
const scrollViewport = ref<HTMLElement | null>(null)
const scrollTail = ref<HTMLElement | null>(null)
const conversationRoot = ref<HTMLElement | null>(null)
const showScrollToLatest = ref(false)
const isNearBottom = ref(true)

const provider = ref<AIProvider | null>(null)
const archivedChats = ref<ArchivedChat[]>([])
const historyOpen = ref(false)
const viewingLegacyHistory = ref(false)

const activeArchiveId = ref('')

const searchOpen = ref(false)
const searchQuery = ref('')
const searchIndex = ref(0)
let searchOpenToken = 0

const forkConfirmIndex = ref<number | null>(null)

const streamSession = ref<{ stop: () => void } | null>(null)
let streamGeneration = 0
let lastScrollTop = 0
let lastViewportHeight = 0
let lastMessageHeight = 0
let hadPendingSteps = false
let scrollResizeObserver: ResizeObserver | null = null
let disposed = false
const launch = useAILaunch()

function conversationScope() {
  return { hostId: props.hostId, sessionId: props.sessionId, sessionTitle: props.sessionTitle }
}

function applyConversationProvider(record: AiConversationRecord): void {
  const preferred = readProviders().find((item) => item.enabled && item.id === record.providerId)
  if (preferred)
    provider.value = {
      ...preferred,
      model:
        record.model && (preferred.models.includes(record.model) || preferred.model === record.model)
          ? record.model
          : preferred.model,
    }
}

function currentConversationIdentity(): AiAgentTurnIdentity {
  return {
    conversationId: conversationId.value || `legacy:${props.sessionId ?? 'unattached'}`,
    sessionId: props.sessionId ?? '',
    providerId: provider.value?.id ?? '',
  }
}

function agentRunMessage(run: AgentRun): ChatMessage | undefined {
  return messages.value.find((message) => message.agentRun?.id === run.id || message.id === activeAgentMessageId.value)
}

function agentReplyContent(run: AgentRun): string {
  const answer = [...(run.steps ?? [])].reverse().find((step) => step.kind === StepKind.StepKindAnswer)
  if (answer?.observation) return answer.observation
  if (run.state === RunState.RunFailed || run.state === RunState.RunBlocked || run.state === RunState.RunTimedOut) {
    return (
      run.errorDetail ||
      (run.errorKey ? translateErrorKey(run.errorKey, t('shell.aiChat.agent.failed')) : (run.notes ?? []).join('\n'))
    )
  }
  return run.draft || (run.notes ?? []).join('\n')
}

function branchTitle(base: string): string {
  const suffix = t('shell.aiChat.forkTitleSuffix')
  const title = base.trim() || t('shell.aiChat.historyUntitled')
  return title.endsWith(suffix) ? title : `${title}${suffix}`
}

function persistUnifiedConversation(): boolean {
  const record = conversation.value
  if (!record) return false
  if (viewingLegacyHistory.value) return true

  if (messages.value.length && messages.value.every((message) => message.legacy)) return true
  const derivedTitle = messages.value[0]?.compacted
    ? record.title
    : messages.value
        .find((message) => message.role === 'user' && !message.legacy)
        ?.content.trim()
        .slice(0, 60) || record.title
  const next: AiConversationRecord = {
    ...record,
    providerId: provider.value?.id,
    model: provider.value?.model,
    updatedAt: Date.now(),

    title: record.branch ? branchTitle(derivedTitle) : derivedTitle,
    messages: messages.value
      .filter((message): message is ChatMessage & { id: string } => Boolean(message.id))
      .map((message) => ({
        ...message,
        id: message.id,
        role: message.role as 'user' | 'assistant',
        mode: message.mode ?? 'ask',
      })) as ConversationMessage[],
  }
  if (!saveConversation(next)) {
    error.value = t('shell.aiChat.historySaveFailed')
    return false
  }
  conversation.value = next
  return true
}

function legacyHistoryChats(): ArchivedChat[] {
  const target = provider.value
  if (!target) return []
  const active = readHistory(target.id)
  return [
    ...readArchivedChats(target.id),
    ...readLegacyAgentChats(target.id),
    ...(active.length
      ? [
          {
            id: `legacy-active:${target.id}`,
            title:
              active.find((message) => message.role === 'user')?.content.slice(0, 60) ||
              t('shell.aiChat.historyUntitled'),
            updatedAt: 0,
            messages: active,
          },
        ]
      : []),
  ]
}

function refreshArchivedChats(): void {
  const legacy = legacyHistoryChats()
  const unified = [
    ...listConversations(conversationScope()),
    ...(props.hostId ? listLegacyConversations() : []),
  ].map<ArchivedChat>((record) => ({
    id: record.id,
    title: record.title,
    updatedAt: record.updatedAt,
    messages: record.messages,
    branch: record.branch,
    parentId: record.parentId,
    legacy: Boolean(props.hostId && !record.hostId),
    modelLabel: [
      record.providerId ? readProviders().find((item) => item.id === record.providerId)?.name : '',
      record.model,
    ]
      .filter(Boolean)
      .join(' · '),
  }))
  const signature = (chat: ArchivedChat) =>
    JSON.stringify(chat.messages.map(({ role, content }) => ({ role, content })))
  const unifiedSignatures = new Set(unified.map(signature))
  const seen = new Set<string>()
  archivedChats.value = [
    ...unified,
    ...legacy.map((chat) => ({ ...chat, legacy: true })).filter((chat) => !unifiedSignatures.has(signature(chat))),
  ].filter((chat) => {
    if (seen.has(chat.id)) return false
    seen.add(chat.id)
    return true
  })
}

const agentTurn = useAiAgentTurn({
  getIdentity: currentConversationIdentity,
  getProvider: () => provider.value,
  getApprovalMode: () => approvalMode.value,
  getContextText: () => requestContextText.value,
  getHostIds: () => selectedHostIds.value,
  onRunUpdated: (run, identity) => {
    if (identityKeyForAgent(identity) !== identityKeyForAgent(currentConversationIdentity())) return
    const target = agentRunMessage(run)
    if (!target) return
    const wasWaitingApproval = target.agentRun?.state === RunState.RunWaitingApproval
    messages.value = messages.value.map((message) =>
      message.id === target.id
        ? {
            ...message,
            mode: 'agent' as const,
            agentRun: run,
            manualStepIds: Array.from(
              new Set([
                ...(message.manualStepIds ?? []),
                ...(run.steps ?? []).filter((step) => Boolean(step.pendingId)).map((step) => step.id),
              ]),
            ),
            reasoning: run.notes?.join('\n') || undefined,
            content: agentReplyContent(run),
            usage: agentUsage(run) ?? message.usage,
          }
        : message,
    )
    notifyTimerPermissionWarnings(run)
    persistUnifiedConversation()
    if (!wasWaitingApproval && run.state === RunState.RunWaitingApproval) notifyApprovalIfAway()
  },
})

function notifyApprovalIfAway(): void {
  if (typeof document === 'undefined') return
  if (document.visibilityState === 'visible' && document.hasFocus()) return
  void notifyAgentApproval(
    t('shell.aiChat.agent.approvalNotificationTitle'),
    t('shell.aiChat.agent.approvalNotificationBody'),
  ).catch(() => undefined)
}

const warnedTimerPermissionSteps = new Set<string>()

function notifyTimerPermissionWarnings(run: AgentRun): void {
  for (const step of run.steps ?? []) {
    if (step.kind !== StepKind.StepKindScheduleTimer) continue
    if (!step.observation?.includes('"notification_warning"')) continue
    if (warnedTimerPermissionSteps.has(step.id)) continue
    warnedTimerPermissionSteps.add(step.id)
    toast.warning(t('shell.aiChat.tool.timerNotificationWarning'), {
      id: `timer-notification-warning-${step.id}`,
      duration: 10_000,
    })
  }
}

function isRunLive(run: AgentRun): boolean {
  return run.state === RunState.RunRunning || run.state === RunState.RunWaitingApproval
}

function identityKeyForAgent(identity: AiAgentTurnIdentity): string {
  return `${identity.conversationId}\u0000${identity.sessionId}\u0000${identity.providerId}`
}

function agentRisk(step: AgentStep): 'readonly' | 'confirm' | 'danger' {
  if (step.risk === 'danger') return 'danger'
  if (step.risk === 'readonly') return 'readonly'
  return 'confirm'
}

function shouldRenderAgentApproval(step: AgentStep): boolean {
  return Boolean(step.pendingId)
}

function isCommandStep(step: AgentStep): boolean {
  return step.kind === StepKind.StepKindCommand
}

function isAskUserStep(step: AgentStep): boolean {
  return step.kind === StepKind.StepKindAskUser
}

function isMcpCallStep(step: AgentStep): boolean {
  return step.kind === StepKind.StepKindMcpCall
}

function isRememberableTool(step: AgentStep): boolean {
  return (
    step.kind === StepKind.StepKindSftpWriteFile ||
    step.kind === StepKind.StepKindSftpUploadFile ||
    step.kind === StepKind.StepKindSftpDownloadFile
  )
}

function structuredReply(message: ChatMessage): StructuredReply | null {
  return message.role === 'assistant' && !message.agentRun ? parseStructuredReply(message.content) : null
}

function thinkText(message: ChatMessage): string {
  if (message.role !== 'assistant' || message.agentRun) return ''
  return extractThinkContent(message.content).reasoning
}

function displayText(message: ChatMessage): string {
  if (message.role !== 'assistant' || message.agentRun) return message.content
  const base = structuredReply(message)?.text ?? message.content
  return extractThinkContent(base).visible
}

function messageMentionSegments(message: ChatMessage): SkillMentionSegment[] {
  return splitSkillMentions(message.mentionText ?? message.content)
}

function mentionSegmentLabel(segment: SkillMentionSegment): string {
  if (segment.type === 'text') return segment.text
  if (segment.type === 'skill') return segment.name
  return segment.label || segment.id
}

function insertStructuredCommand(command: string): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (!props.sessionId) return
  if (runCommandInSession(props.sessionId, command)) {
    toast.success(t('shell.aiChat.commandSent'))
  } else {
    toast.error(t('shell.aiChat.runUnavailable'))
  }
}

function messageInFlight(message: ChatMessage, index: number): boolean {
  if (composerBusy.value && index === messages.value.length - 1) return true
  const run = message.agentRun
  if (!run) return false
  return activeAgentRunId.value === run.id && agentTurn.live.value
}

function agentUsage(run: AgentRun): AIUsage | undefined {
  const usage = run.usage
  if (!usage) return undefined
  const next: AIUsage = {}
  if (usage.inputTokens !== null && usage.inputTokens !== undefined) next.inputTokens = usage.inputTokens
  if (usage.outputTokens !== null && usage.outputTokens !== undefined) next.outputTokens = usage.outputTokens
  if (usage.totalTokens !== null && usage.totalTokens !== undefined) next.totalTokens = usage.totalTokens
  if (usage.cacheReadTokens !== null && usage.cacheReadTokens !== undefined)
    next.cacheReadTokens = usage.cacheReadTokens
  if (usage.cacheWriteTokens !== null && usage.cacheWriteTokens !== undefined)
    next.cacheWriteTokens = usage.cacheWriteTokens
  return Object.keys(next).length ? next : undefined
}

function agentRunLive(message: ChatMessage): boolean {
  const state = message.agentRun?.state
  return (
    (state === RunState.RunRunning || state === RunState.RunWaitingApproval) &&
    activeAgentRunId.value === message.agentRun?.id &&
    agentTurn.live.value
  )
}

function interruptedAgentRun(message: ChatMessage): boolean {
  const run = message.agentRun
  return Boolean(
    run &&
    !agentRunLive(message) &&
    (run.state === RunState.RunRunning ||
      run.state === RunState.RunWaitingApproval ||
      run.errorKey === 'ai.agent.run_not_found'),
  )
}

function continueInterrupted(message: ChatMessage): void {
  if (!connectionAvailable.value || composerBusy.value || viewingLegacyHistory.value || !message.agentRun) return
  draft.value = t('shell.aiChat.resumePrompt', { prompt: message.agentRun.prompt })
  emit('update:mode', 'agent')
}

function agentRunStatus(message: ChatMessage): string {
  if (interruptedAgentRun(message)) return t('shell.aiChat.interruptedRun')
  const state = message.agentRun?.state
  if (state === RunState.RunCompleted) return t('shell.aiChat.agent.completed')
  if (state === RunState.RunFailed) return t('shell.aiChat.agent.failed')
  if (state === RunState.RunCancelled) return t('shell.aiChat.agent.cancelled')
  if (state === RunState.RunTimedOut) return t('shell.aiChat.agent.timedOut')
  if (state === RunState.RunBlocked) return t('shell.aiChat.agent.blocked')
  if (state === RunState.RunRejected) return t('shell.aiChat.agent.rejected')
  if (state === RunState.RunWaitingApproval) return t('shell.aiChat.agent.waiting')
  return t('shell.aiChat.agent.running')
}

function agentRunSeconds(message: ChatMessage): number | null {
  const run = message.agentRun
  if (!run || agentRunLive(message)) return null
  const start = Date.parse(run.createdAt)
  const end = Date.parse(run.updatedAt)
  if (Number.isNaN(start) || Number.isNaN(end) || end < start) return null
  return Math.max(1, Math.round((end - start) / 1000))
}

function agentAutomaticSteps(message: ChatMessage): AgentStep[] {
  if (displayLevel.value === 'concise') return []
  return (message.agentRun?.steps ?? []).filter(
    (step) =>
      step.kind !== StepKind.StepKindAnswer &&
      step.kind !== StepKind.StepKindUpdatePlan &&
      !shouldRenderAgentApproval(step),
  )
}

function agentStepCount(message: ChatMessage): number {
  return (message.agentRun?.steps ?? []).filter((step) => step.kind !== StepKind.StepKindUpdatePlan).length
}

function agentPlanDone(message: ChatMessage): number {
  return (message.agentRun?.plan ?? []).filter((item) => item.status === AgentPlanStatus.AgentPlanCompleted).length
}

function agentPlanStatusLabel(status: AgentPlanStatus): string {
  if (status === AgentPlanStatus.AgentPlanCompleted) return t('shell.aiChat.agent.planStatusCompleted')
  if (status === AgentPlanStatus.AgentPlanInProgress) return t('shell.aiChat.agent.planStatusInProgress')
  return t('shell.aiChat.agent.planStatusPending')
}

function agentReasoningRounds(message: ChatMessage): Array<{ round: number; text: string }> {
  return (message.agentRun?.reasonings ?? []).map((reasoning) => ({
    round: reasoning.round,
    text: reasoning.text,
  }))
}

function agentLiveRound(run: AgentRun): number {
  return run.modelCalls ?? 0
}

function agentStepsOfRound(steps: AgentStep[], round: number): AgentStep[] {
  return steps.filter((step) => (step.round ?? 0) === round)
}

function agentLiveSteps(message: ChatMessage): AgentStep[] {
  const run = message.agentRun
  if (!run || !run.reasoningDraft || !isRunLive(run)) return []
  return agentStepsOfRound(agentAutomaticSteps(message), agentLiveRound(run))
}

function agentLooseSteps(message: ChatMessage, steps: AgentStep[]): AgentStep[] {
  const run = message.agentRun
  if (!run) return steps
  const claimed = new Set(agentReasoningRounds(message).map((reasoning) => reasoning.round))
  if (run.reasoningDraft && isRunLive(run)) claimed.add(agentLiveRound(run))
  return steps.filter((step) => !claimed.has(step.round ?? 0))
}

const showAgentNotes = computed(() => displayLevel.value === 'detailed')

function answerAgentStep(step: AgentStep, choice: string): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (!step.pendingId) return
  void agentTurn.decide(step.id, step.pendingId, true, false, choice).catch((cause) => {
    error.value = streamFailureMessage(cause)
  })
}

function decideAgentStep(step: AgentStep, approve: boolean, remember = false): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (!step.pendingId) return
  void agentTurn.decide(step.id, step.pendingId, approve, remember).catch((cause) => {
    error.value = streamFailureMessage(cause)
  })
}

const SCROLL_BOTTOM_THRESHOLD = 48

function selectChannel(value: string): void {
  if (composerBusy.value || executing.value || reviewBusy.value) return
  if (value === 'background' && props.sessionId && !backgroundAvailable.value) return
  executionChannel.value = value === 'terminal' ? 'terminal' : 'background'
  writeAgentSettings({ ...readAgentSettings(), executionChannel: executionChannel.value })
}

const channelOptions = computed(() => {
  const backgroundDisabled = Boolean(props.sessionId) && !backgroundAvailable.value
  return [
    {
      value: 'background',
      label: t('shell.aiChat.background'),
      disabled: backgroundDisabled,
      title: backgroundDisabled ? t('shell.aiChat.backgroundSSHOnly') : undefined,
    },
    {
      value: 'terminal',
      label: t('shell.aiChat.terminalExecution'),
      disabled: false,
      title: undefined,
    },
  ]
})

const roundCount = computed(() => messages.value.filter((message) => message.role === 'user').length)
const agentBusy = computed(() => agentTurn.live.value || agentTurn.starting.value)
const composerBusy = computed(() => busy.value || agentBusy.value)
const agentDeciding = computed(() => agentTurn.deciding.value)

watch(
  () => composerBusy.value || executing.value || reviewBusy.value,
  (busy) => {
    if (!busy) void flushQueue()
  },
)
const activeAgentRunId = computed(() => agentTurn.run.value?.id)
const pendingAgentSteps = computed(() => {
  const run = agentTurn.run.value
  if (!run || viewingLegacyHistory.value || !isRunLive(run)) return []
  if (!messages.value.some((message) => message.agentRun?.id === run.id)) return []
  return (run.steps ?? []).filter(shouldRenderAgentApproval)
})

const agentApprovalDisabled = computed(() => !connectionAvailable.value || agentDeciding.value)
const agentError = computed(() => (agentTurn.error.value ? streamFailureMessage(new Error(agentTurn.error.value)) : ''))

const latestRequestContext = computed<{ breakdown: AIContextBreakdown; mode: 'ask' | 'agent' } | null>(() => {
  for (let index = messages.value.length - 1; index >= 0; index -= 1) {
    const message = messages.value[index]
    const agentContext = normalizeContextBreakdown(message.agentRun?.context)
    if (agentContext) return { breakdown: agentContext, mode: 'agent' }
    const askContext = normalizeContextBreakdown(message.context)
    if (askContext) return { breakdown: askContext, mode: message.mode === 'agent' ? 'agent' : 'ask' }
  }
  return null
})

const sessionUsage = computed<AIUsage | null>(() => {
  const providerTypes = new Map(readProviders().map((item) => [item.id, item.type]))
  const values: AIUsage[] = []
  for (const message of messages.value) {
    if (!message.usage) continue
    const totalTokens = resolvedUsageTotal(message.usage, providerTypes.get(message.providerId ?? ''))
    values.push(totalTokens === undefined ? message.usage : { ...message.usage, totalTokens })
  }
  if (!values.length) return null
  return values.reduce<AIUsage>(
    (total, value) => ({
      ...(total.inputTokens !== undefined || value.inputTokens !== undefined
        ? { inputTokens: (total.inputTokens ?? 0) + (value.inputTokens ?? 0) }
        : {}),
      ...(total.outputTokens !== undefined || value.outputTokens !== undefined
        ? { outputTokens: (total.outputTokens ?? 0) + (value.outputTokens ?? 0) }
        : {}),
      ...(total.totalTokens !== undefined || value.totalTokens !== undefined
        ? { totalTokens: (total.totalTokens ?? 0) + (value.totalTokens ?? 0) }
        : {}),
      ...(total.cacheReadTokens !== undefined || value.cacheReadTokens !== undefined
        ? { cacheReadTokens: (total.cacheReadTokens ?? 0) + (value.cacheReadTokens ?? 0) }
        : {}),
      ...(total.cacheWriteTokens !== undefined || value.cacheWriteTokens !== undefined
        ? { cacheWriteTokens: (total.cacheWriteTokens ?? 0) + (value.cacheWriteTokens ?? 0) }
        : {}),
    }),
    {},
  )
})
const usageRoundCount = computed(
  () => messages.value.filter((message) => message.role === 'assistant' && Boolean(message.usage)).length,
)

const tokenSummary = computed(() => {
  const summary = sessionUsage.value
  if (!summary) return t('shell.aiChat.providerUsageUnavailable')
  const rounds = t('shell.aiChat.usageRounds', { count: usageRoundCount.value, total: roundCount.value })
  const total =
    summary.totalTokens === undefined
      ? t('shell.aiChat.totalTokensUnavailable')
      : `${formatCount(summary.totalTokens)} tok`
  return `${total} · ${rounds}`
})

function formatCount(value: number): string {
  return new Intl.NumberFormat().format(Math.max(0, Math.round(value)))
}

function formatOptionalCount(value: number | undefined): string {
  return value === undefined ? t('shell.aiChat.providerUsageUnavailable') : `${formatCount(value)} tok`
}

function updateUsage(value: unknown): void {
  if (!value || typeof value !== 'object') return
  const candidate = value as Partial<AIUsage>
  const usage: AIUsage = {}
  for (const field of ['inputTokens', 'outputTokens', 'totalTokens', 'cacheReadTokens', 'cacheWriteTokens'] as const) {
    const count = candidate[field]
    if (typeof count === 'number' && Number.isSafeInteger(count) && count >= 0) usage[field] = count
  }
  if (Object.keys(usage).length) requestUsage.value = usage
}

function markRequestFinished(): void {
  if (requestStartedAt.value === null || requestDurationMs.value !== null) return
  requestDurationMs.value = performance.now() - requestStartedAt.value
}

function resetRequestMetrics(): void {
  requestUsage.value = null
  requestStartedAt.value = null
  requestDurationMs.value = null
  firstTextDurationMs.value = null
}

function clearContextSources(): void {
  contextGeneration += 1
  contextSources.value = []
  contextSourcesError.value = ''
  contextSourcesOpen.value = false
  contextReading.value = false
  requestContextText.value = ''
}

function sourceError(code: ContextSourceErrorCode): void {
  contextSourcesError.value = t(`shell.aiChat.contextSources.error.${code}`)
  contextSourcesOpen.value = true
}

function addSource(input: ContextSourceInput): void {
  if (composerBusy.value || contextReading.value || viewingLegacyHistory.value) return
  const result = addContextSource(contextSources.value, input)
  if (result.error) {
    sourceError(result.error.code)
    return
  }
  contextSources.value = result.sources
  contextSourcesError.value = ''
}

function readCurrentTerminalTail(lines: number): string {
  const limit = lines > 0 ? lines : TERMINAL_TAIL_LINES
  const live = props.sessionId ? readTerminalTail(props.sessionId, limit) : ''
  if (live.trim()) return live
  return props.terminalContext ?? ''
}

interface TerminalSourceResult {
  sources?: AiContextSource[]
  error?: ContextSourceErrorCode
}

function terminalSourceFor(raw: string, existing: AiContextSource[]): TerminalSourceResult {
  if (!raw.trim()) return { error: 'source_empty' }
  const label = t('shell.aiChat.contextSources.kind.terminal')

  const result = addContextSource(existing, { kind: 'terminal', label, text: raw })
  if (result.error) return { error: result.error.code }
  return { sources: result.sources }
}

function addTerminalSource(): void {
  if (composerBusy.value || contextReading.value || !connectionAvailable.value || viewingLegacyHistory.value) return
  const existing = contextSources.value.filter((item) => item.kind !== 'terminal')
  const result = terminalSourceFor(readCurrentTerminalTail(terminalContextLines.value), existing)
  if (result.error) {
    sourceError(result.error)
    return
  }
  contextSources.value = result.sources!
  contextSourcesError.value = ''
}

function autoTerminalEligible(): boolean {
  return (
    terminalContextLines.value > 0 &&
    !globalMode.value &&
    connectionAvailable.value &&
    !viewingLegacyHistory.value &&
    !composerBusy.value &&
    !contextReading.value
  )
}

function refreshAutoTerminalSource(force = false): void {
  if (!autoTerminalActive.value) return
  const existing = contextSources.value.filter((item) => item.kind !== 'terminal')
  if (!autoTerminalEligible()) {
    contextSources.value = existing
    return
  }

  if (!force && !draft.value.trim()) return
  const result = terminalSourceFor(readCurrentTerminalTail(terminalContextLines.value), existing)
  if (result.error) {
    contextSources.value = existing
    return
  }
  contextSources.value = result.sources!
  contextSourcesError.value = ''
}

function resetAutoTerminalContext(): void {
  autoTerminalActive.value = autoTerminalEligible()
  refreshAutoTerminalSource()
}

async function addFiles(files: File[]): Promise<void> {
  if (composerBusy.value || contextReading.value || viewingLegacyHistory.value) return
  const generation = contextGeneration
  contextReading.value = true
  contextSourcesError.value = ''
  try {
    for (const file of files) {
      const result = await readContextFile(file)
      if (generation !== contextGeneration || disposed) return
      if (result.error) {
        sourceError(result.error.code)
        break
      }
      if (!result.source) continue
      const added = addContextSource(contextSources.value, result.source)
      if (added.error) {
        sourceError(added.error.code)
        break
      }
      contextSources.value = added.sources
    }
  } catch {
    if (generation === contextGeneration) sourceError('file_unreadable')
  } finally {
    if (generation === contextGeneration) contextReading.value = false
  }
}

function removeSource(id: string): void {
  if (composerBusy.value || contextReading.value) return
  const removed = contextSources.value.find((item) => item.id === id)
  contextSources.value = contextSources.value.filter((item) => item.id !== id)

  if (removed?.kind === 'terminal') autoTerminalActive.value = false
  contextSourcesError.value = ''
}
function clearSourceItems(): void {
  if (composerBusy.value || contextReading.value) return
  if (contextSources.value.some((item) => item.kind === 'terminal')) autoTerminalActive.value = false
  contextSources.value = []
  contextSourcesError.value = ''
}

function continueSource(id: string): void {
  if (composerBusy.value || contextReading.value || viewingLegacyHistory.value) return
  const source = contextSources.value.find((item) => item.id === id)
  if (!source?.fullText) return
  const truncation = contextBuilt.value.truncations.find((entry) => entry.sourceId === id)
  if (!truncation?.nextOffset || truncation.nextOffset <= (source.offset ?? 0)) return
  const updated: AiContextSource = {
    ...source,
    text: source.fullText.slice(truncation.nextOffset),
    offset: truncation.nextOffset,
    part: (source.part ?? 1) + 1,
  }
  delete updated.truncated
  contextSources.value = contextSources.value.map((item) => (item.id === id ? updated : item))
  contextSourcesError.value = ''
}

interface SlashSegment {
  query: string
  start: number
  end: number
}

function isSlashBoundary(beforeSlash: string): boolean {
  if (!beforeSlash) return true
  const last = beforeSlash.slice(-1)
  if (/\s/u.test(last)) return true
  if ('。！？；，、：…）】」』”’》!?;,)'.includes(last)) return true
  if (last === '.') return /[\p{L}\p{N}]/u.test(beforeSlash.slice(-2, -1))
  if (last === '`') return beforeSlash.endsWith('```')
  if (last === '}') {
    const segments = splitSkillMentions(beforeSlash)

    return segments[segments.length - 1]?.type !== 'text'
  }
  return false
}

function slashDismissKey(segment: SlashSegment): string {
  return `${segment.start}:${segment.end}:${segment.query}`
}

const slashDismissedKey = ref<string | null>(null)
const slashCaretOffset = ref<number | null>(null)
const slashActiveIndex = ref(0)
const slashSnippets = ref<Snippet[]>([])
const slashSkills = ref<AIPromptSkill[]>([])
const composerAreaRef = ref<HTMLElement | null>(null)
const composerRef = ref<InstanceType<typeof AiComposer> | null>(null)

const slashSegment = computed<SlashSegment | null>(() => {
  if (viewingLegacyHistory.value || !connectionAvailable.value) return null
  const end = slashCaretOffset.value
  if (end === null || !Number.isInteger(end) || end < 0 || end > draft.value.length) return null

  const before = draft.value.slice(0, end)
  const lineStart = before.lastIndexOf('\n') + 1
  const start = before.lastIndexOf('/')
  if (start < lineStart) return null
  if (!isSlashBoundary(before.slice(0, start))) return null
  const query = before.slice(start + 1)
  if (query.includes('/') || query.includes('\n')) return null
  return { query, start, end }
})

const slashQuery = computed<string | null>(() => slashSegment.value?.query ?? null)

const slashTemplateItems = computed<SlashMenuItem[]>(() => {
  const ids = ['explainError', 'resource', 'logs', 'ports'] as const
  return ids.map((id) => ({
    id: `template-${id}`,
    kind: 'template' as const,
    label: t(`shell.aiChat.slash.templates.${id}.label`),
    description: t(`shell.aiChat.slash.templates.${id}.prompt`),
    content: t(`shell.aiChat.slash.templates.${id}.prompt`),
  }))
})

function snippetPrompt(snippet: Snippet): string {
  const command = snippet.content.trim()
  return props.chatMode === 'agent'
    ? t('shell.aiChat.slash.snippetAgent', { command })
    : t('shell.aiChat.slash.snippetAsk', { command })
}

const slashSnippetItems = computed<SlashMenuItem[]>(() =>
  slashSnippets.value
    .filter((snippet) => snippet.content.trim())
    .map((snippet) => {
      const command = snippet.content.trim()
      return {
        id: `snippet-${snippet.id}`,
        kind: 'snippet' as const,
        label: snippet.name || command,
        description: command,
        content: snippetPrompt(snippet),
      }
    }),
)

const slashSkillItems = computed<SlashMenuItem[]>(() => toSlashSkillItems(slashSkills.value))

const slashMatches = computed<SlashMenuItem[]>(() => {
  if (slashQuery.value === null) return []
  const keyword = slashQuery.value.trim().toLowerCase()
  const parts = keyword ? keyword.split(/\s+/) : []
  return [...slashTemplateItems.value, ...slashSkillItems.value, ...slashSnippetItems.value].filter((item) => {
    if (!parts.length) return true
    const haystack = `${item.label} ${item.description}`.toLowerCase()
    return parts.every((part) => haystack.includes(part))
  })
})

const slashMenuOpen = computed(() => {
  const segment = slashSegment.value
  return segment !== null && slashDismissedKey.value !== slashDismissKey(segment) && slashMatches.value.length > 0
})

let slashSnippetLibraryReady = false
let slashLibraryPromise: Promise<void> | null = null

async function loadSlashSnippets(): Promise<void> {
  if (slashLibraryPromise) return slashLibraryPromise
  slashLibraryPromise = (async () => {
    const [snippets, library] = await Promise.all([
      createSnippetGateway()
        .list()
        .catch(() => null),
      loadAIPromptLibrary(),
    ])
    if (snippets) {
      slashSnippets.value = snippets
      slashSnippetLibraryReady = true
    }
    slashSkills.value = library.skills
  })()
  try {
    await slashLibraryPromise
  } finally {
    slashLibraryPromise = null
  }
}

function draftNeedsSnippetLibrary(value: string): boolean {
  return !slashSnippetLibraryReady && value.includes('{{snippet:')
}

function expandDraftMentions(value: string): string {
  if (!value) return value
  const templates = new Map(slashTemplateItems.value.map((item) => [item.id.replace(/^template-/, ''), item.content]))
  const snippets = new Map(
    slashSnippets.value
      .filter((snippet) => snippet.content.trim())
      .map((snippet) => [snippet.id, snippetPrompt(snippet)]),
  )
  return expandMentions(value, { skills: slashSkills.value, templates, snippets })
}

watch(draft, () => {
  if (draft.value.trim()) refreshAutoTerminalSource()
})

watch(slashSegment, (segment) => {
  if (!segment) slashDismissedKey.value = null
})

let slashSnippetsLoaded = false
watch(slashQuery, (query) => {
  slashActiveIndex.value = 0
  if (query === null) {
    slashSnippetsLoaded = false
    return
  }
  if (slashSnippetsLoaded) return
  slashSnippetsLoaded = true
  void loadSlashSnippets()
})

watch(slashMenuOpen, (open) => {
  if (!open) return
  slashActiveIndex.value = 0
})

watch(slashMatches, (items) => {
  if (slashActiveIndex.value >= items.length) slashActiveIndex.value = 0
})

function onSlashHover(index: number): void {
  slashActiveIndex.value = index
}

function closeSlashMenu(): void {
  const segment = slashSegment.value
  slashDismissedKey.value = segment ? slashDismissKey(segment) : null
}

function onComposerCaret(offset: number | null): void {
  slashCaretOffset.value = offset
}

function dismissSlashAfterChange(): void {
  const segment = slashSegment.value
  slashDismissedKey.value = segment ? slashDismissKey(segment) : null
}

function chooseSlashItem(item: SlashMenuItem): void {
  const segment = slashSegment.value

  if (!segment) return
  let content = item.content
  if (item.kind === 'skill') {
    const index = Number(item.id.replace(/^skill-/, ''))
    const skill = slashSkills.value[index]
    if (skill) content = formatSkillMention(skill.name)
  } else if (item.kind === 'template') {
    content = formatTemplateMention(item.id.replace(/^template-/, ''), item.label)
  } else if (item.kind === 'snippet') {
    content = formatSnippetMention(item.id.replace(/^snippet-/, ''), item.label)
  }
  const insertionEnd = segment.start + content.length
  draft.value = `${draft.value.slice(0, segment.start)}${content}${draft.value.slice(segment.end)}`
  slashCaretOffset.value = insertionEnd

  dismissSlashAfterChange()
  void nextTick(() => {
    composerRef.value?.focusRichOffset(insertionEnd)
  })
}

function applyAttachSkill(skill: AIPromptSkill): void {
  composerRef.value?.insertSkillMention(skill)
  dismissSlashAfterChange()
  void nextTick(() => {
    composerRef.value?.focusInput()
    dismissSlashAfterChange()
  })
}

async function loadAttachSkills(): Promise<void> {
  const library = await loadAIPromptLibrary()
  slashSkills.value = library.skills

  if (!library.skills.length && !hasWailsRuntime()) {
    stopSkillsRuntimeWait?.()
    stopSkillsRuntimeWait = whenWailsRuntime(() => {
      stopSkillsRuntimeWait = undefined
      void loadAttachSkills()
      if (slashSnippetsLoaded) void loadSlashSnippets()
    })
  }
}

let stopSkillsRuntimeWait: (() => void) | undefined

function onSlashKeydown(event: KeyboardEvent): void {
  if (!slashMenuOpen.value) return
  if (event.isComposing || event.keyCode === 229) return
  const items = slashMatches.value
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    event.stopPropagation()
    slashActiveIndex.value = (slashActiveIndex.value + 1) % items.length
    return
  }
  if (event.key === 'ArrowUp') {
    event.preventDefault()
    event.stopPropagation()
    slashActiveIndex.value = (slashActiveIndex.value - 1 + items.length) % items.length
    return
  }
  if (event.key === 'Enter' || event.key === 'Tab') {
    event.preventDefault()
    event.stopPropagation()
    const item = items[slashActiveIndex.value] ?? items[0]
    if (item) chooseSlashItem(item)
    return
  }
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeSlashMenu()
  }
}
function openContextDetails(): void {
  contextSourcesOpen.value = false
  contextDetailsOpen.value = true
}

function captureContext(): string | null {
  const built = buildContext(contextSources.value, { windowTokens: contextBudget.value.windowTokens })
  if (built.error) {
    sourceError(built.error.code)
    contextSourcesOpen.value = true
    return null
  }
  requestContextText.value = built.text
  return built.text
}

function setApprovalMode(mode: AIApprovalMode): void {
  if (busy.value || executing.value) return
  if (mode === 'automatic' && approvalMode.value !== 'automatic') {
    automaticWarningOpen.value = true
    return
  }
  approvalMode.value = mode
  writeApprovalMode(mode)
}

function enableAutomaticMode(): void {
  approvalMode.value = 'automatic'
  writeApprovalMode('automatic')
  automaticWarningOpen.value = false
}

watch(
  () => props.sessionId,
  async (sessionId, _previous, onCleanup) => {
    let current = true
    onCleanup(() => {
      current = false
    })

    backgroundAvailable.value = true
    executionChannel.value = readAgentSettings().executionChannel
    if (!sessionId) return
    try {
      const session = await sessionGateway.get(sessionId)
      if (!current) return
      backgroundAvailable.value = session.kind === 'ssh'
      if (!backgroundAvailable.value && executionChannel.value === 'background') executionChannel.value = 'terminal'
    } catch {}
  },
  { immediate: true },
)

function readScrollViewport(): HTMLElement | null {
  const root = scroll.value?.$el as HTMLElement | undefined
  return root?.querySelector<HTMLElement>('[data-slot="scroll-area-viewport"]') ?? null
}

function messageScrollHeight(viewport: HTMLElement): number {
  return viewport.scrollHeight - (scrollTail.value?.offsetHeight ?? 0)
}

function updateScrollState(): void {
  const viewport = scrollViewport.value
  if (!viewport) return
  const distanceFromBottom = messageScrollHeight(viewport) - viewport.clientHeight - viewport.scrollTop
  isNearBottom.value = distanceFromBottom <= SCROLL_BOTTOM_THRESHOLD
  showScrollToLatest.value = !isNearBottom.value
}

function retainScrollTop(viewport: HTMLElement, top: number): void {
  const tail = scrollTail.value
  if (!tail) return
  const extra = top > 0 ? Math.max(0, Math.ceil(top + viewport.clientHeight - messageScrollHeight(viewport))) : 0
  if (tail.offsetHeight !== extra) tail.style.height = extra ? `${extra}px` : ''
}

function preserveApprovalScroll(viewport: HTMLElement): boolean {
  const height = viewport.clientHeight
  const hasPendingSteps = pendingAgentSteps.value.length > 0
  const approvalResizedViewport = height !== lastViewportHeight && (hasPendingSteps || hadPendingSteps)
  lastViewportHeight = height
  hadPendingSteps = hasPendingSteps
  if (!approvalResizedViewport) return false

  retainScrollTop(viewport, lastScrollTop)
  if (viewport.scrollTop !== lastScrollTop) viewport.scrollTop = lastScrollTop
  lastScrollTop = viewport.scrollTop
  lastMessageHeight = messageScrollHeight(viewport)
  updateScrollState()
  return true
}

function syncMessageScroll(): void {
  const viewport = scrollViewport.value
  if (!viewport) return
  const resized = viewport.clientHeight !== lastViewportHeight
  if (preserveApprovalScroll(viewport)) return

  const messageHeight = messageScrollHeight(viewport)
  const messagesResized = messageHeight !== lastMessageHeight
  lastMessageHeight = messageHeight
  if (scrollTail.value?.offsetHeight) retainScrollTop(viewport, viewport.scrollTop)

  if ((resized || messagesResized) && isNearBottom.value) scrollToLatest('auto', true)
  else updateScrollState()
}

function onScroll(): void {
  const viewport = scrollViewport.value
  if (!viewport) return
  if ((hadPendingSteps || pendingAgentSteps.value.length > 0) && preserveApprovalScroll(viewport)) return
  if (Math.abs(viewport.scrollTop - lastScrollTop) < 0.5) return
  lastScrollTop = viewport.scrollTop
  if (scrollTail.value?.offsetHeight) retainScrollTop(viewport, lastScrollTop)
  updateScrollState()
}

function unbindScrollViewport(): void {
  scrollResizeObserver?.disconnect()
  scrollResizeObserver = null
  scrollViewport.value?.removeEventListener('scroll', onScroll)
  scrollViewport.value = null
}

function bindScrollViewport(): void {
  const viewport = readScrollViewport()
  if (!viewport || viewport === scrollViewport.value) return
  unbindScrollViewport()
  scrollViewport.value = viewport
  lastScrollTop = viewport.scrollTop
  lastViewportHeight = viewport.clientHeight
  lastMessageHeight = messageScrollHeight(viewport)
  hadPendingSteps = pendingAgentSteps.value.length > 0
  viewport.addEventListener('scroll', onScroll, { passive: true })

  if (typeof ResizeObserver !== 'undefined') {
    scrollResizeObserver = new ResizeObserver(syncMessageScroll)
    scrollResizeObserver.observe(viewport)
    const content = viewport.querySelector('[data-ai-messages]')
    if (content) scrollResizeObserver.observe(content)
  }
  updateScrollState()
}

function scrollToLatest(behavior: ScrollBehavior = 'auto', keepScrollTail = false): void {
  const viewport = scrollViewport.value ?? readScrollViewport()
  if (!viewport) return
  if (!keepScrollTail && scrollTail.value) scrollTail.value.style.height = ''
  viewport.scrollTo({ top: viewport.scrollHeight, behavior })

  lastScrollTop = viewport.scrollTop
  isNearBottom.value = true
  showScrollToLatest.value = false
}

function searchableMessageText(message: ChatMessage): string {
  const parts: string[] = []
  const append = (value: unknown) => {
    if (typeof value === 'string' && value.trim()) parts.push(value)
  }
  append(message.content)
  append(message.reasoning)
  append(message.output)
  for (const execution of message.executions ?? []) {
    append(execution.command)
    append(execution.output)
    append(execution.target)
  }
  if (message.agentRun) {
    for (const note of message.agentRun.notes ?? []) append(note)
    for (const item of message.agentRun.plan ?? []) append(item.title)
    for (const step of message.agentRun.steps ?? []) {
      append(step.title)
      append(step.command)
      append(step.observation)
    }
  }
  return parts.join('\n')
}

interface ConversationSearchMatch {
  messageIndex: number
  snippet: string
}

const searchQueryTrimmed = computed(() => searchQuery.value.trim())
const searchMatches = computed<ConversationSearchMatch[]>(() => {
  const query = searchQueryTrimmed.value
  if (!query) return []
  const needle = query.toLocaleLowerCase()
  const matches: ConversationSearchMatch[] = []
  messages.value.forEach((message, messageIndex) => {
    const text = searchableMessageText(message)
    if (!text) return
    const position = text.toLocaleLowerCase().indexOf(needle)
    if (position < 0) return
    const start = Math.max(0, position - 24)
    const end = Math.min(text.length, position + query.length + 48)
    const snippet = text.slice(start, end).replace(/\s+/g, ' ').trim()
    matches.push({
      messageIndex,
      snippet: `${start > 0 ? '…' : ''}${snippet}${end < text.length ? '…' : ''}`,
    })
  })
  return matches
})
const activeSearchMatch = computed(() => searchMatches.value[searchIndex.value] ?? null)
const activeSearchMessageIndex = computed(() => activeSearchMatch.value?.messageIndex ?? -1)

function highlightSegments(text: string, query: string): Array<{ text: string; hit: boolean }> {
  const needle = query.toLocaleLowerCase()
  if (!needle) return [{ text, hit: false }]
  const lower = text.toLocaleLowerCase()
  const parts: Array<{ text: string; hit: boolean }> = []
  let cursor = 0
  for (;;) {
    const position = lower.indexOf(needle, cursor)
    if (position < 0) break
    if (position > cursor) parts.push({ text: text.slice(cursor, position), hit: false })
    parts.push({ text: text.slice(position, position + needle.length), hit: true })
    cursor = position + needle.length
  }
  if (cursor < text.length) parts.push({ text: text.slice(cursor), hit: false })
  return parts.length ? parts : [{ text, hit: false }]
}

function searchHighlightQuery(index: number): string {
  return searchOpen.value && activeSearchMessageIndex.value === index ? searchQueryTrimmed.value : ''
}

function searchSegments(text: string | undefined, index: number): Array<{ text: string; hit: boolean }> {
  const value = text ?? ''
  const query = searchHighlightQuery(index)
  return query ? highlightSegments(value, query) : [{ text: value, hit: false }]
}

const branchParentId = computed(() => {
  const current = conversation.value
  if (!current?.branch) return ''
  if (current.parentId && readConversation(current.parentId, conversationScope())) return current.parentId
  const suffix = t('shell.aiChat.forkTitleSuffix')
  const base = current.title.endsWith(suffix) ? current.title.slice(0, -suffix.length) : current.title
  const parent = archivedChats.value.find(
    (chat) =>
      chat.id !== current.id && !chat.branch && base && (chat.title === base || chat.title === `${base}${suffix}`),
  )
  return parent?.id ?? ''
})

function scrollToActiveSearchMatch(): void {
  const index = activeSearchMessageIndex.value
  if (!searchOpen.value || index < 0) return
  void nextTick(() => {
    if (!searchOpen.value || activeSearchMessageIndex.value !== index) return
    const message = conversationRoot.value?.querySelector<HTMLElement>(`[data-ai-message-index="${index}"]`)

    const mark = message?.querySelector<HTMLElement>('[data-ai-search-mark]') ?? null
    const markVisible = mark && typeof mark.getClientRects === 'function' && mark.getClientRects().length > 0
    const target = (markVisible ? mark : null) ?? message
    if (target && typeof target.scrollIntoView === 'function') {
      target.scrollIntoView({ block: 'center', behavior: 'smooth' })
    }
  })
}

function openSearch(): void {
  if (!messages.value.length) return
  const token = ++searchOpenToken
  searchOpen.value = true
  void nextTick(() => {
    if (!searchOpen.value || token !== searchOpenToken) return
    conversationRoot.value?.querySelector<HTMLInputElement>('[data-ai-search-input]')?.focus()
  })
}

function closeSearch(): void {
  searchOpenToken += 1
  searchOpen.value = false
  searchQuery.value = ''
  searchIndex.value = 0
}

function toggleSearch(): void {
  if (searchOpen.value) closeSearch()
  else openSearch()
}

function stepSearch(delta: number): void {
  const total = searchMatches.value.length
  if (!total) return
  searchIndex.value = (searchIndex.value + delta + total) % total
}

function onSearchKeydown(event: KeyboardEvent): void {
  if (event.isComposing || event.keyCode === 229) return
  if (event.key === 'Enter') {
    event.preventDefault()
    stepSearch(event.shiftKey ? -1 : 1)
  } else if (event.key === 'Escape') {
    event.preventDefault()
    closeSearch()
  }
}

watch(searchQueryTrimmed, () => {
  searchIndex.value = 0
})
watch(searchMatches, (matches) => {
  if (!matches.length || searchIndex.value >= matches.length) searchIndex.value = 0
})
watch([searchOpen, activeSearchMessageIndex, searchQueryTrimmed], () => {
  if (searchOpen.value) scrollToActiveSearchMatch()
})

function requestFork(index: number): void {
  if (!provider.value || viewingLegacyHistory.value || !connectionAvailable.value) return
  if (composerBusy.value || executing.value || reviewBusy.value) return
  const source = messages.value[index]
  if (!source) return
  if (source.role === 'assistant' && source.compacted) return
  forkConfirmIndex.value = index
}

function confirmFork(): void {
  const index = forkConfirmIndex.value
  forkConfirmIndex.value = null
  if (index !== null) performFork(index)
}

function performFork(index: number): void {
  if (!provider.value || viewingLegacyHistory.value || !connectionAvailable.value) return
  if (composerBusy.value || executing.value || reviewBusy.value) return
  const source = messages.value[index]
  if (!source) return
  if (source.role === 'assistant' && source.compacted) return
  const activeProvider = provider.value
  const parentId = conversation.value?.id
  if (!persistUnifiedConversation()) {
    toast.error(t('shell.aiChat.historySaveFailed'))
    return
  }
  const branchAtAssistant = source.role === 'assistant'
  const forkMessages = (branchAtAssistant ? messages.value.slice(0, index + 1) : messages.value.slice(0, index)).map(
    (message) => JSON.parse(JSON.stringify(message)) as ChatMessage,
  )
  const firstUser = forkMessages.find((message) => message.role === 'user' && !message.legacy)

  const baseTitle =
    (forkMessages[0]?.compacted ? conversation.value?.title : firstUser?.content.trim().slice(0, 60)) ||
    conversation.value?.title ||
    t('shell.aiChat.historyUntitled')
  const next = createConversation(conversationScope(), branchTitle(baseTitle), {
    providerId: activeProvider.id,
    model: activeProvider.model,
  })
  next.branch = true

  if (parentId) next.parentId = parentId
  next.title = branchTitle(baseTitle)
  next.messages = forkMessages as unknown as ConversationMessage[]
  if (!saveConversation(next)) {
    toast.error(t('shell.aiChat.historySaveFailed'))
    return
  }
  void agentTurn.cancelAndClear()
  clearContextSources()
  viewingLegacyHistory.value = false
  conversation.value = next
  applyConversationProvider(next)
  conversationId.value = next.id
  messages.value = forkMessages
  activeAgentMessageId.value = ''
  activeArchiveId.value = next.id
  editingIndex.value = -1
  queuedMessages.value = []
  resetRequestMetrics()
  refreshArchivedChats()
  resetAutoTerminalContext()
  error.value = ''
  draft.value = branchAtAssistant ? '' : source.content
  pendingImages.value = branchAtAssistant ? [] : [...(source.images ?? [])]

  closeSearch()
  toast.success(t('shell.aiChat.forked'))
  void nextTick(() => {
    bindScrollViewport()
    scrollToLatest('auto')
    if (!branchAtAssistant) {
      conversationRoot.value?.querySelector<HTMLElement>('[data-ai-composer-input]')?.focus()
    }
  })
}

function restoreBranchParent(): void {
  if (!branchParentId.value) {
    historyOpen.value = true
    return
  }
  restoreConversation(branchParentId.value)
}

function loadConversation(): void {
  closeSearch()
  forkConfirmIndex.value = null
  queuedMessages.value = []
  error.value = ''
  busy.value = false
  resetRequestMetrics()

  contextDetailsOpen.value = false
  clearContextSources()
  executionChannel.value = readAgentSettings().executionChannel
  approvalMode.value = readApprovalMode()
  const providers = readProviders().filter((item) => item.enabled)
  const current = findProvider(providers, readActiveProviderID())
  provider.value = current ?? providers[0] ?? null
  const scope = conversationScope()
  viewingLegacyHistory.value = false
  if (props.hostId && props.sessionId && !migrateSessionConversations(scope))
    error.value = t('shell.aiChat.historySaveFailed')
  const stored = readActiveConversation(scope)
  conversation.value = stored
    ? { ...stored, sessionId: props.sessionId ?? '', sessionTitle: props.sessionTitle ?? '' }
    : createConversation(scope)
  conversationId.value = conversation.value.id
  applyConversationProvider(conversation.value)

  messages.value = stored
    ? (stored.messages as ChatMessage[])
    : provider.value && !props.hostId
      ? readHistory(provider.value.id).map((message) => ({
          ...message,
          id: undefined,
          mode: 'ask' as const,
          legacy: true,
        }))
      : []
  activeAgentMessageId.value = ''
  const activeRun = connectionAvailable.value ? agentTurn.restore(currentConversationIdentity()) : null
  if (activeRun) {
    const existing = messages.value.find((message) => message.agentRun?.id === activeRun.id)
    if (!existing && (activeRun.state === RunState.RunRunning || activeRun.state === RunState.RunWaitingApproval)) {
      messages.value = [
        ...messages.value,
        {
          id: makeMessage({ role: 'assistant', content: '' }).id,
          role: 'assistant',
          content: agentReplyContent(activeRun),
          mode: 'agent',
          agentRun: activeRun,
        },
      ]
    }
  }
  refreshArchivedChats()
  resetAutoTerminalContext()
  void nextTick(() => {
    bindScrollViewport()
    scrollToLatest('auto')
  })
}

watch(
  () => props.active,
  (active) => {
    if (!active) {
      stopStream()
      agentTurn.stopPolling()
      unbindScrollViewport()
      showScrollToLatest.value = false
      automaticWarningOpen.value = false
      resetRequestMetrics()
      return
    }
    loadConversation()
  },
  { immediate: true },
)

watch(
  () => [props.hostId, props.sessionId],
  () => {
    if (!props.active) return
    stopStream()
    backgroundCancel.value?.()
    captureCancel.value?.()
    executing.value = false
    reviewBusy.value = false
    void agentTurn.cancelAndClear()
    loadConversation()
  },
)

function reloadDisplayLevel(): void {
  const settings = readAgentSettings()
  displayLevel.value = settings.displayLevel
  const nextLines = settings.terminalContextLines
  const previousLines = terminalContextLines.value
  terminalContextLines.value = nextLines
  if (nextLines <= 0) {
    autoTerminalActive.value = false
    contextSources.value = contextSources.value.filter((item) => item.kind !== 'terminal')
    return
  }
  if (nextLines === previousLines && autoTerminalActive.value) return

  autoTerminalActive.value = !globalMode.value && connectionAvailable.value && !viewingLegacyHistory.value
  refreshAutoTerminalSource()
}

window.addEventListener(AGENT_SETTINGS_CHANGED_EVENT, reloadDisplayLevel)

const AGENT_DRAFT_EVENT = 'qterm:agent-draft'
let stopAgentDraftEvents: (() => void) | undefined

function applyAgentDraft(payload: { runId?: string; draft?: string; reasoning?: string }): void {
  const runId = payload?.runId
  if (!runId || !activeAgentRunId.value || runId !== activeAgentRunId.value) return
  const target = messages.value.find((message) => message.agentRun?.id === runId)
  if (!target?.agentRun) return
  const patched = {
    ...target.agentRun,
    draft: payload.draft ?? '',
    reasoningDraft: payload.reasoning ?? '',
  }
  messages.value = messages.value.map((message) =>
    message.id === target.id ? { ...message, agentRun: patched, content: agentReplyContent(patched) } : message,
  )
}

onMounted(() => {
  void nextTick(bindScrollViewport)
  void loadAttachSkills()
  try {
    stopAgentDraftEvents = Events.On(AGENT_DRAFT_EVENT, (event: { data?: unknown }) => {
      if (event?.data) applyAgentDraft(event.data as { runId?: string; draft?: string; reasoning?: string })
    })
  } catch {}
})

watch(
  launch,
  (value) => {
    if (!value || value.mode !== 'agent' || agentBusy.value) return
    if (value.kind === 'selection') {
      addSource({ kind: 'selection', label: t('shell.aiChat.contextSources.kind.selection'), text: value.text })
      draft.value = t('shell.aiChat.contextSources.selectionPrompt')
    } else if (value.kind === 'file') {
      draft.value = t('shell.aiChat.agent.promptFile', { path: value.text })
    } else {
      addTerminalSource()
      draft.value = t('shell.aiChat.agent.promptRecent')
    }
    clearAILaunch(value.id)
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  stopAgentDraftEvents?.()
  stopAgentDraftEvents = undefined
  stopSkillsRuntimeWait?.()
  stopSkillsRuntimeWait = undefined
  window.removeEventListener(AGENT_SETTINGS_CHANGED_EVENT, reloadDisplayLevel)
  disposed = true
  clearContextSources()
  stopStream()
  unbindScrollViewport()
  backgroundCancel.value?.()
  captureCancel.value?.()
})

watch(
  messages,
  () => {
    void nextTick(syncMessageScroll)
  },
  { deep: true },
)

function streamFailureMessage(cause: unknown): string {
  const raw = cause instanceof Error ? cause.message : ''
  if (raw.startsWith('ai.')) {
    const [, , ...rest] = raw.split(' ')
    const base = translateErrorKey(raw.split(' ')[0] ?? raw, t('shell.aiChat.failed'))
    return rest.length ? `${base}（${rest.join(' ')}）` : base
  }
  return aiErrorMessage(cause, t('shell.aiChat.failed'))
}

function messageFor(outcome: { errorKey: string; errorDetail: string }): string {
  const base = translateErrorKey(outcome.errorKey, t('shell.aiChat.failed'))
  return outcome.errorDetail ? `${base}（${outcome.errorDetail}）` : base
}

function storedMessages(): StoredMessage[] {
  return messages.value
    .filter((message): message is StoredMessage => message.role !== 'system')
    .map((message) => ({
      role: message.role,
      content: message.content,
      ...(message.mentionText ? { mentionText: message.mentionText } : {}),
      ...(message.reasoning ? { reasoning: message.reasoning } : {}),
      ...(message.output ? { output: message.output } : {}),
      ...(message.executions?.length ? { executions: message.executions } : {}),
      ...(message.usage ? { usage: message.usage } : {}),
    }))
}

function persistHistory(_target: AIProvider): boolean {
  if (messages.value.length && messages.value.every((message) => message.legacy)) {
    if (!writeHistory(_target.id, storedMessages())) {
      error.value = t('shell.aiChat.historySaveFailed')
      return false
    }
  }
  return persistUnifiedConversation()
}

interface ReplySegment {
  kind: 'text' | 'command'
  content: string
}

function splitReply(content: string): ReplySegment[] {
  const segments: ReplySegment[] = []
  const pattern = /```(?:sh|bash)\n([\s\S]*?)```/g
  let cursor = 0
  for (const match of content.matchAll(pattern)) {
    const index = match.index ?? 0
    if (index > cursor) segments.push({ kind: 'text', content: content.slice(cursor, index) })
    segments.push({ kind: 'command', content: (match[1] ?? '').trim() })
    cursor = index + match[0].length
  }
  if (cursor < content.length) segments.push({ kind: 'text', content: content.slice(cursor) })
  return segments.filter((segment) => segment.content.trim().length > 0)
}

const pendingCommand = ref('')

const destructiveReason = ref('')
const confirmOpen = ref(false)

function askRunCommand(command: string, messageIndex: number, segmentIndex: number): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  pendingCommand.value = command
  pendingOutputIndex.value = messageIndex
  void routeSuggestedCommand(command, messageIndex, segmentIndex)
}

const pendingOutputIndex = ref(-1)
const pendingSegmentIndex = ref(-1)
const pendingSessionId = ref('')
let approvalVersion = 0

watch(
  () => [props.sessionId, provider.value?.id, approvalMode.value],
  () => {
    approvalVersion += 1
    confirmOpen.value = false
    pendingOutputIndex.value = -1
    pendingSegmentIndex.value = -1
  },
)

watch(
  connectionAvailable,
  (available) => {
    if (available) {
      if (props.active) loadConversation()
      return
    }
    stopStream()
    approvalVersion += 1
    confirmOpen.value = false
    automaticWarningOpen.value = false
    pendingOutputIndex.value = -1
    pendingSegmentIndex.value = -1
    backgroundCancel.value?.()
    captureCancel.value?.()
    executing.value = false
    reviewBusy.value = false
    void agentTurn.cancelAndClear()
  },
  { flush: 'sync' },
)

function saveCommandOutput(
  messageIndex: number,
  segmentIndex: number,
  command: string,
  target: string,
  output: string,
  exitCode?: number,
  outcome?: 'unknown' | 'not_sent',
): boolean {
  messages.value = messages.value.map((message, index) =>
    index === messageIndex
      ? {
          ...message,
          executions: [
            ...(message.executions ?? []).filter((entry) => entry.segmentIndex !== segmentIndex),
            {
              segmentIndex,
              command,
              target,
              output,
              ...(exitCode === undefined ? {} : { exitCode }),
              ...(outcome ? { outcome } : {}),
            },
          ],
        }
      : message,
  )
  return provider.value ? persistHistory(provider.value) : persistUnifiedConversation()
}

function isRecordedCommand(message: ChatMessage, execution: NonNullable<StoredMessage['executions']>[number]): boolean {
  const segment = splitReply(message.content)[execution.segmentIndex]
  return segment?.kind === 'command' && segment.content === execution.command
}

function commandRisk(command: string): 'readonly' | 'confirm' | 'danger' {
  if (destructiveCommandReason(command)) return 'danger'
  return isClearlyReadOnlyCommand(command) ? 'readonly' : 'confirm'
}

interface CommandAction {
  segmentIndex: number
  command: string
  target: string
  output?: string
  exitCode?: number
  awaiting: boolean
  running: boolean
  reviewing: boolean
  canRun: boolean
  outcome?: 'unknown' | 'not_sent'
}

function commandActions(message: ChatMessage, messageIndex: number): CommandAction[] {
  const actions: CommandAction[] = (message.executions ?? []).map((execution) => ({
    segmentIndex: execution.segmentIndex,
    command: execution.command,
    target: execution.target,
    output: execution.output,
    ...(execution.exitCode === undefined ? {} : { exitCode: execution.exitCode }),
    awaiting: false,
    running: false,
    reviewing: false,
    canRun: isRecordedCommand(message, execution),
    outcome: execution.outcome,
  }))
  if (pendingOutputIndex.value !== messageIndex || pendingSegmentIndex.value < 0) return actions
  const segmentIndex = pendingSegmentIndex.value
  const pending: CommandAction = {
    segmentIndex,
    command: pendingCommand.value,
    target: props.sessionTitle || t('shell.aiChat.notAvailable'),
    awaiting: confirmOpen.value && !executing.value,
    running: executing.value,
    reviewing: reviewBusy.value,
    canRun: false,
  }
  const position = actions.findIndex((action) => action.segmentIndex === segmentIndex)
  if (position >= 0) actions.splice(position, 1, pending)
  else actions.push(pending)
  return actions.sort((left, right) => left.segmentIndex - right.segmentIndex)
}

function actionOutputTarget(action: CommandAction): string | undefined {
  return action.output === undefined ? undefined : action.target
}

async function executeApprovedCommand(command: string, messageIndex: number, segmentIndex: number): Promise<void> {
  const sessionId = props.sessionId ?? ''
  if (!connectionAvailable.value || !sessionId || executing.value) return
  executing.value = true
  const target = props.sessionTitle || sessionId
  const originConversationId = conversationId.value
  const originMessage = messages.value[messageIndex]
  const version = approvalVersion
  const valid = () =>
    !disposed &&
    connectionAvailable.value &&
    props.active &&
    props.sessionId === sessionId &&
    conversationId.value === originConversationId &&
    approvalVersion === version &&
    (originMessage?.id ? messages.value[messageIndex]?.id === originMessage.id : true)
  confirmOpen.value = false
  error.value = ''

  if (!saveCommandOutput(messageIndex, segmentIndex, command, target, '', undefined, 'unknown')) {
    executing.value = false
    confirmOpen.value = true
    toast.error(t('shell.aiChat.historySaveFailed'))
    return
  }
  try {
    if (executionChannel.value === 'background') {
      await executeInBackgroundChannel(sessionId, target, command, messageIndex, segmentIndex, valid)
      return
    }
    await executeInTerminalChannel(sessionId, target, command, messageIndex, segmentIndex, valid)
  } finally {
    if (valid()) {
      backgroundCancel.value = null
      captureCancel.value = null
      executing.value = false

      pendingOutputIndex.value = -1
      pendingSegmentIndex.value = -1
    }
  }
}

async function executeInBackgroundChannel(
  sessionId: string,
  target: string,
  command: string,
  messageIndex: number,
  segmentIndex: number,
  valid: () => boolean,
): Promise<void> {
  const request = runAIBackgroundCommand(sessionId, command)
  let cancelled = false
  backgroundCancel.value = () => {
    cancelled = true
    request.cancel()
  }
  try {
    const result = await request.promise
    if (!valid() || cancelled) return
    saveCommandOutput(messageIndex, segmentIndex, command, target, result.output.trimEnd(), result.exitCode)
    if (props.sessionTitle) {
      recordAudit({ at: Date.now(), sessionId, sessionTitle: target, command })
    }
    toast.success(t('shell.aiChat.commandFinished'))
  } catch {
    if (cancelled || !valid()) return

    toast.error(t('shell.aiChat.commandOutcomeUnknown'))
  }
}

async function executeInTerminalChannel(
  sessionId: string,
  target: string,
  command: string,
  messageIndex: number,
  segmentIndex: number,
  valid: () => boolean,
): Promise<void> {
  const capture = captureCommandOutput(sessionId)
  let cancelled = false
  captureCancel.value = () => {
    cancelled = true
    capture.cancel()
  }
  if (!runCommandInSession(sessionId, command)) {
    capture.cancel()
    captureCancel.value = null
    saveCommandOutput(messageIndex, segmentIndex, command, target, '', undefined, 'not_sent')
    const failure = t('shell.aiChat.commandNotSent')
    error.value = failure
    toast.error(failure)
    return
  }
  if (props.sessionTitle) {
    recordAudit({ at: Date.now(), sessionId, sessionTitle: target, command })
  }
  toast.success(t('shell.aiChat.commandSent'))
  await captureTerminalOutput(capture, command, target, messageIndex, segmentIndex, () => cancelled || !valid())
}

async function captureTerminalOutput(
  capture: ReturnType<typeof captureCommandOutput>,
  command: string,
  target: string,
  messageIndex: number,
  segmentIndex: number,
  isCancelled: () => boolean,
): Promise<void> {
  try {
    const output = (await capture.promise).trimEnd()
    if (!isCancelled()) {
      saveCommandOutput(messageIndex, segmentIndex, command, target, output, undefined, 'unknown')
    }
  } finally {
    if (!isCancelled()) captureCancel.value = null
  }
}

async function routeSuggestedCommand(command: string, messageIndex: number, segmentIndex: number): Promise<void> {
  if (!connectionAvailable.value || !props.sessionId || executing.value || reviewBusy.value) return
  const targetSessionId = props.sessionId
  const version = ++approvalVersion
  pendingCommand.value = command
  pendingOutputIndex.value = messageIndex
  pendingSegmentIndex.value = segmentIndex
  pendingSessionId.value = props.sessionId

  const destructive = destructiveCommandReason(command)
  if (destructive) {
    destructiveReason.value = destructive
    confirmOpen.value = true
    return
  }
  destructiveReason.value = ''
  if (messages.value[messageIndex]?.executions?.some((entry) => entry.segmentIndex === segmentIndex && entry.outcome)) {
    confirmOpen.value = true
    return
  }
  if (approvalMode.value === 'strict') {
    confirmOpen.value = true
    return
  }
  if (approvalMode.value === 'balanced' && !isClearlyReadOnlyCommand(command)) {
    confirmOpen.value = true
    return
  }
  if (approvalMode.value === 'review') {
    if (!provider.value) return
    const target = provider.value
    reviewBusy.value = true
    const approved = await reviewCommandWithAI(target, command)
    reviewBusy.value = false
    if (
      !props.active ||
      provider.value?.id !== target.id ||
      props.sessionId !== targetSessionId ||
      version !== approvalVersion
    )
      return
    if (!connectionAvailable.value || viewingLegacyHistory.value) return
    if (!approved) {
      confirmOpen.value = true
      return
    }
  }
  await executeApprovedCommand(command, messageIndex, segmentIndex)
}

function cancelPendingCommand(): void {
  confirmOpen.value = false
  destructiveReason.value = ''
  pendingCommand.value = ''
  pendingOutputIndex.value = -1
  pendingSegmentIndex.value = -1
  pendingSessionId.value = ''
}

function confirmRunCommand(): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (!confirmOpen.value || pendingOutputIndex.value < 0 || pendingSessionId.value !== props.sessionId) return

  void executeApprovedCommand(pendingCommand.value, pendingOutputIndex.value, pendingSegmentIndex.value)
}

const availableProviders = computed(() => readProviders().filter((item) => item.enabled))

const contextWindowTokens = computed(() => {
  const current = provider.value
  if (current?.contextWindowTokens) return current.contextWindowTokens
  return inferContextWindowTokens(current?.model ?? '')
})
const contextBudget = computed(() => resolveContextBudget({ windowTokens: contextWindowTokens.value }))
const contextBuilt = computed(() =>
  buildContext(contextSources.value, { windowTokens: contextBudget.value.windowTokens }),
)
function sourceTruncated(id: string): boolean {
  if (contextBuilt.value.truncatedSourceIds.includes(id)) return true
  return contextSources.value.some((entry) => entry.id === id && entry.truncated)
}

function switchProvider(providerId: string, model?: string): void {
  const next = availableProviders.value.find((item) => item.id === providerId)
  if (!next) return
  const providerChanged = provider.value?.id !== next.id
  writeActiveProviderID(next.id)
  if (model && model !== next.model) {
    writeProviders(readProviders().map((item) => (item.id === next.id ? { ...item, model } : item)))
  }
  provider.value = model ? { ...next, model } : next
  if (conversation.value && !viewingLegacyHistory.value) persistUnifiedConversation()
  if (providerChanged) {
    resetRequestMetrics()

    error.value = ''
  }
}

async function copyMessage(content: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(content)
    toast.success(t('shell.aiChat.copied'))
  } catch {
    toast.error(t('shell.aiChat.copyFailed'))
  }
}

async function compactContext(): Promise<void> {
  if (contextCompacting.value) return
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (composerBusy.value || executing.value || reviewBusy.value) return

  if (props.chatMode !== 'ask') {
    toast.info(t('shell.aiChat.compactAskOnly'))
    return
  }
  const target = provider.value
  if (!target) {
    error.value = t('shell.aiChat.noProvider')
    return
  }
  await runCompaction(target, { auto: false })
}

async function runCompaction(target: AIProvider, options: { auto: boolean }): Promise<boolean> {
  const eligible = messages.value
    .map((message, index) => ({ message, index }))
    .filter(({ message }) => {
      if (message.legacy) return false
      if (message.role !== 'user' && message.role !== 'assistant') return false

      return message.content.trim() !== '' || (message.images?.length ?? 0) > 0
    })
  const keepCount = 4
  if (eligible.length <= keepCount) {
    if (!options.auto) toast.info(t('shell.aiChat.compactTooShort'))
    return false
  }
  const boundary = eligible[eligible.length - keepCount].index

  const prior = messages.value.find((message) => message.compacted && message.content.trim())
  const generation = (prior?.compactionGeneration ?? 0) + 1
  const prefix = eligible.filter((entry) => entry.index < boundary && !entry.message.compacted)
  if (prefix.length === 0) {
    if (!options.auto) toast.info(t('shell.aiChat.compactTooShort'))
    return false
  }
  const payload = prefix.map(({ message }) => ({
    role: message.role as 'user' | 'assistant',
    content: message.content,
    images: message.images,
  }))

  contextCompacting.value = true
  try {
    const result = await compactAIConversation(
      {
        providerId: target.id,
        type: target.type,
        baseUrl: target.baseUrl,
        model: target.model,
        messages: payload,
      },
      -1,
      prior?.content ?? '',
    )
    if (!result.compacted) {
      if (!options.auto) {
        toast.info(
          result.reason === 'below_threshold'
            ? t('shell.aiChat.compactBelowThreshold')
            : t('shell.aiChat.compactSkipped'),
        )
      }
      return false
    }
    const summary: ChatMessage = makeMessage({
      role: 'assistant',
      content: result.summary ?? '',
      mode: 'ask',
      providerId: target.id,
      model: target.model,
      compacted: true,

      compactionGeneration: generation,
    })

    if (conversation.value) {
      conversation.value = {
        ...conversation.value,
        checkpoint: {
          messages: messages.value.slice(0, boundary).map((message, offset) => ({
            ...message,
            id: message.id ?? `aimsg_checkpoint_${Date.now()}_${offset}`,
            role: message.role as 'user' | 'assistant',
            mode: message.mode ?? ('ask' as const),
          })),
          createdAt: Date.now(),
        },
      }
    }

    messages.value = [summary, ...messages.value.slice(boundary)]
    persistUnifiedConversation()
    toast.success(
      t(options.auto ? 'shell.aiChat.compactedAuto' : 'shell.aiChat.compacted', {
        before: Math.max(1, Math.round(result.beforeBytes / 1024)),
        after: Math.max(1, Math.round(result.afterBytes / 1024)),
      }),
    )

    if (generation >= 3) toast.info(t('shell.aiChat.compactGenerations', { count: generation }))
    return true
  } catch (cause) {
    toast.error(cause instanceof Error ? cause.message : String(cause))
    return false
  } finally {
    contextCompacting.value = false
  }
}

const AUTO_COMPACT_BYTES = 48 << 10

let skipAutoCompactOnce = false

function textBytes(text: string): number {
  return new TextEncoder().encode(text).length
}

async function autoCompactIfNeeded(): Promise<void> {
  if (props.chatMode !== 'ask') return
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (skipAutoCompactOnce) {
    skipAutoCompactOnce = false
    return
  }

  if (contextCompacting.value) return
  const target = provider.value
  if (!target) return
  const bytes = messages.value
    .filter((message) => !message.legacy && message.role !== 'system')
    .reduce((total, message) => total + textBytes(message.content), 0)
  if (bytes < AUTO_COMPACT_BYTES) return
  contextCompacting.value = true
  try {
    await runCompaction(target, { auto: true })
  } finally {
    contextCompacting.value = false
  }
}

function restoreCompaction(): void {
  const checkpoint = conversation.value?.checkpoint
  if (!checkpoint || !checkpoint.messages.length) return
  if (!messages.value[0]?.compacted) {
    toast.error(t('shell.aiChat.compactRestoreFailed'))
    return
  }
  messages.value = [...checkpoint.messages, ...messages.value.slice(1)]
  conversation.value = { ...conversation.value!, checkpoint: undefined }
  persistUnifiedConversation()

  skipAutoCompactOnce = true
  toast.success(t('shell.aiChat.compactRestored'))
}

function beginEditMessage(index: number): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (composerBusy.value || executing.value || reviewBusy.value) return
  const message = messages.value[index]
  if (!message || message.role !== 'user') return
  editingIndex.value = index
  draft.value = message.mentionText ?? message.content
  pendingImages.value = [...(message.images ?? [])]
}

function cancelEditMessage(): void {
  editingIndex.value = -1
}

function applyPendingEdit(): void {
  const index = editingIndex.value
  if (index < 0) return
  editingIndex.value = -1
  if (index <= messages.value.length) {
    messages.value = messages.value.slice(0, index)
    persistUnifiedConversation()
  }
}

function regenerate(index: number): void {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (composerBusy.value || executing.value || reviewBusy.value) return
  const userIndex = messages.value.slice(0, index).findLastIndex((item) => item.role === 'user')
  const previousUser = messages.value[userIndex]
  if (!previousUser) return

  messages.value = messages.value.slice(0, index)
  void send(previousUser.content, true)
}

function analyzeOutput(output: string): void {
  draft.value = t('shell.aiChat.analyzePrompt', { output: output.slice(0, 4000) })
}

function stopStream(): void {
  if (busy.value) persistUnifiedConversation()
  streamGeneration += 1
  streamSession.value?.stop()
  streamSession.value = null
  markRequestFinished()
  busy.value = false
}

function stopCurrentOperation(): void {
  if (agentBusy.value) {
    void agentTurn.cancel().catch((cause) => {
      error.value = streamFailureMessage(cause)
    })
    return
  }
  if (busy.value) {
    stopStream()
    return
  }
  backgroundCancel.value?.()
  captureCancel.value?.()
}

function newConversation(): void {
  if (composerBusy.value || executing.value || reviewBusy.value || !provider.value || !messages.value.length) return
  if (!persistUnifiedConversation()) {
    toast.error(t('shell.aiChat.historySaveFailed'))
    return
  }
  const nextConversation = createConversation(conversationScope())
  if (!saveConversation(nextConversation)) {
    toast.error(t('shell.aiChat.historySaveFailed'))
    return
  }
  void agentTurn.cancelAndClear()
  closeSearch()
  forkConfirmIndex.value = null
  clearContextSources()
  viewingLegacyHistory.value = false
  conversation.value = nextConversation
  conversationId.value = nextConversation.id
  messages.value = []
  activeAgentMessageId.value = ''
  activeArchiveId.value = ''
  resetRequestMetrics()
  refreshArchivedChats()
  resetAutoTerminalContext()
  draft.value = ''
  error.value = ''
  void nextTick(() => scrollToLatest('auto'))
}

function restoreConversation(id: string): void {
  if (composerBusy.value || executing.value || reviewBusy.value || !provider.value) return
  closeSearch()
  forkConfirmIndex.value = null
  const unified = readConversation(id, conversationScope())
  if (unified) {
    if (!persistUnifiedConversation()) return
    const selected = activateConversation(conversationScope(), id)
    if (!selected) {
      toast.error(t('shell.aiChat.historySaveFailed'))
      return
    }
    void agentTurn.cancelAndClear()
    clearContextSources()
    viewingLegacyHistory.value = false
    conversation.value = selected
    applyConversationProvider(selected)
    conversationId.value = selected.id
    messages.value = selected.messages as ChatMessage[]
    activeAgentMessageId.value = ''
    if (connectionAvailable.value) agentTurn.restore(currentConversationIdentity())
    activeArchiveId.value = id
    refreshArchivedChats()
    resetAutoTerminalContext()
    resetRequestMetrics()
    draft.value = ''
    error.value = ''
    void nextTick(() => scrollToLatest('auto'))
    return
  }
  const restored = [...listLegacyConversations(), ...legacyHistoryChats()].find((chat) => chat.id === id)
  if (!restored || !persistUnifiedConversation()) return
  void agentTurn.cancelAndClear()
  clearContextSources()
  viewingLegacyHistory.value = true
  resetAutoTerminalContext()
  messages.value = restored.messages.map((message) => ({ ...message, id: undefined, legacy: true }))
  activeArchiveId.value = id
  draft.value = ''
  resetRequestMetrics()
  error.value = ''
  void nextTick(() => scrollToLatest('auto'))
}

function clearHistory(): void {
  if (!provider.value) return
  for (const record of listConversations(conversationScope())) {
    if (record.id !== conversationId.value && !removeConversation(record.id)) {
      toast.error(t('shell.aiChat.historySaveFailed'))
      refreshArchivedChats()
      return
    }
  }
  refreshArchivedChats()
  activeArchiveId.value = ''
  historyOpen.value = false
  toast.success(t('shell.aiChat.historyCleared'))
}

function agentHistory(withImages = false): Array<{ role: 'user' | 'assistant'; content: string; images?: string[] }> {
  const history: Array<{ role: 'user' | 'assistant'; content: string; images?: string[] }> = []

  for (let index = 0; index < messages.value.length - 1; index += 1) {
    const user = messages.value[index]!
    const answer = messages.value[index + 1]!

    if (user.role === 'assistant' && user.compacted && user.content.trim()) {
      history.push({ role: 'user', content: t('shell.aiChat.compactPreamble') })
      history.push({ role: 'assistant', content: user.content })
      continue
    }
    if (user.role !== 'user' || user.legacy || answer.role !== 'assistant' || answer.legacy || !answer.content.trim())
      continue
    if (answer.agentRun && answer.agentRun.state !== RunState.RunCompleted) continue

    const images = withImages && user.images?.length ? { images: user.images } : {}
    history.push({ role: 'user', content: user.content, ...images }, { role: 'assistant', content: answer.content })
    index += 1
  }
  return history
}

async function sendAgent(preset?: unknown, reuseUser = false): Promise<void> {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  const presetText = typeof preset === 'string' ? preset : ''
  const rawDraft = presetText ? '' : draft.value
  if (!presetText && draftNeedsSnippetLibrary(rawDraft)) await loadSlashSnippets()
  const text = (presetText || expandDraftMentions(rawDraft)).trim()
  const mentionText = !presetText && rawDraft.trim() !== text ? rawDraft.trim() : undefined
  if (!text) return
  if (composerBusy.value || executing.value || reviewBusy.value) {
    if (presetText) {
      toast.info(t('shell.aiChat.busyHint'))
      return
    }
    enqueueMessage(text, mentionText)
    draft.value = ''
    return
  }
  if (!provider.value) {
    error.value = t('shell.aiChat.noProvider')
    return
  }
  if (!props.sessionId && !globalMode.value) {
    error.value = t('shell.aiChat.agent.sessionRequired')
    toast.error(error.value)
    return
  }
  if (contextReading.value) return

  applyPendingEdit()

  refreshAutoTerminalSource(true)
  const attachedContext = captureContext()
  if (attachedContext === null) return
  requestContextText.value = attachedContext

  const lastMessage = messages.value[messages.value.length - 1]
  const attachedImages = reuseUser
    ? [...(lastMessage?.role === 'user' ? (lastMessage.images ?? []) : [])]
    : [...pendingImages.value]
  if (!presetText) draft.value = ''
  pendingImages.value = []
  const origin = identityKeyForAgent(currentConversationIdentity())

  const history = agentHistory(true)
  const user = reuseUser
    ? undefined
    : makeMessage({
        role: 'user',
        content: text,
        ...(mentionText ? { mentionText } : {}),
        mode: 'agent',
        targetTitle: props.sessionTitle || props.sessionId,
        providerId: provider.value.id,
        model: provider.value.model,
        ...(attachedImages.length ? { images: attachedImages } : {}),
      })
  const assistant = makeMessage({
    role: 'assistant',
    content: '',
    mode: 'agent',
    targetTitle: props.sessionTitle || props.sessionId,
    providerId: provider.value.id,
    model: provider.value.model,
  })
  activeAgentMessageId.value = assistant.id
  messages.value = reuseUser ? [...messages.value, assistant] : [...messages.value, user!, assistant]
  persistUnifiedConversation()
  error.value = ''
  await nextTick()
  scrollToLatest('auto')
  try {
    if (
      disposed ||
      !connectionAvailable.value ||
      !props.active ||
      identityKeyForAgent(currentConversationIdentity()) !== origin ||
      activeAgentMessageId.value !== assistant.id
    )
      return
    await agentTurn.start(text, history, attachedImages)
  } catch (cause) {
    if (
      disposed ||
      !connectionAvailable.value ||
      !props.active ||
      identityKeyForAgent(currentConversationIdentity()) !== origin ||
      activeAgentMessageId.value !== assistant.id
    )
      return
    const failure = streamFailureMessage(cause)
    error.value = failure
    toast.error(failure)
    messages.value = messages.value.filter((message) => message.id !== assistant.id)
    persistUnifiedConversation()
  }
}

function enqueueMessage(text: string, mentionText?: string): void {
  const images = [...pendingImages.value]
  pendingImages.value = []
  queuedMessages.value = [
    ...queuedMessages.value,
    {
      id: `queued-${Date.now()}-${queuedMessages.value.length}`,
      text,
      ...(mentionText ? { mentionText } : {}),
      ...(images.length ? { images } : {}),
    },
  ]
}

function removeQueued(id: string): void {
  queuedMessages.value = queuedMessages.value.filter((item) => item.id !== id)
}

function editQueued(id: string): void {
  const target = queuedMessages.value.find((item) => item.id === id)
  if (!target) return
  draft.value = target.mentionText ?? target.text

  if (target.images?.length) pendingImages.value = [...target.images]
  removeQueued(id)
}

async function flushQueue(): Promise<void> {
  if (composerBusy.value || executing.value || reviewBusy.value || contextReading.value) return
  const next = queuedMessages.value[0]
  if (!next) return
  queuedMessages.value = queuedMessages.value.slice(1)

  draft.value = next.mentionText ?? next.text
  pendingImages.value = next.images ? [...next.images] : []
  await send()
}

async function send(preset?: unknown, reuseUser = false): Promise<void> {
  if (!connectionAvailable.value || viewingLegacyHistory.value) return
  if (props.chatMode === 'agent') {
    await sendAgent(preset, reuseUser)
    return
  }

  const presetText = typeof preset === 'string' ? preset : ''
  const rawDraft = presetText ? '' : draft.value
  if (!presetText && draftNeedsSnippetLibrary(rawDraft)) await loadSlashSnippets()
  const text = (presetText || expandDraftMentions(rawDraft)).trim()
  const mentionText = !presetText && rawDraft.trim() !== text ? rawDraft.trim() : undefined
  if (!text) return

  if (composerBusy.value || executing.value || reviewBusy.value) {
    if (presetText) {
      toast.info(t('shell.aiChat.busyHint'))
      return
    }
    enqueueMessage(text, mentionText)
    draft.value = ''
    return
  }
  const target = provider.value
  if (!target) {
    error.value = t('shell.aiChat.noProvider')
    return
  }
  if (contextReading.value) return

  applyPendingEdit()

  if (!presetText) await autoCompactIfNeeded()
  refreshAutoTerminalSource(true)
  const attachedContext = captureContext()
  if (attachedContext === null) return
  requestContextText.value = attachedContext

  const lastMessage = messages.value[messages.value.length - 1]
  const attachedImages = reuseUser
    ? [...(lastMessage?.role === 'user' ? (lastMessage.images ?? []) : [])]
    : [...pendingImages.value]
  if (!presetText) draft.value = ''
  pendingImages.value = []
  const history = agentHistory(true)
  const userMessage = reuseUser
    ? undefined
    : makeMessage({
        role: 'user',
        content: text,
        ...(mentionText ? { mentionText } : {}),
        mode: 'ask',
        providerId: target.id,
        model: target.model,
        ...(attachedImages.length ? { images: attachedImages } : {}),
      })
  if (!reuseUser) messages.value = [...messages.value, userMessage!]
  const requestHistory = [
    ...history,
    { role: 'user' as const, content: text, ...(attachedImages.length ? { images: attachedImages } : {}) },
  ]
  persistHistory(target)
  persistUnifiedConversation()
  requestUsage.value = null
  requestStartedAt.value = performance.now()
  requestDurationMs.value = null
  firstTextDurationMs.value = null
  busy.value = true
  error.value = ''

  const replyIndex = messages.value.length
  const assistantMessage = makeMessage({
    role: 'assistant',
    content: '',
    mode: 'ask',
    providerId: target.id,
    model: target.model,
  })
  messages.value = [...messages.value, assistantMessage]
  const assistantMessageId = assistantMessage.id
  const generation = ++streamGeneration
  const requestConversationId = conversationId.value
  const requestSessionId = props.sessionId
  const currentRequest = () =>
    !disposed &&
    connectionAvailable.value &&
    props.active &&
    streamGeneration === generation &&
    conversationId.value === requestConversationId &&
    props.sessionId === requestSessionId
  await nextTick()
  scrollToLatest('auto')
  try {
    if (!currentRequest()) return

    const [contextSettings, promptLibrary, memoryPrompt] = await Promise.all([
      loadAIContextSettings(),
      loadAIPromptLibrary(),
      loadAIMemoryPrompt(props.hostId ?? ''),
    ])
    const session = await startChatStream(
      {
        providerId: target.id,
        type: target.type,
        baseUrl: target.baseUrl,
        model: target.model,

        messages: [
          {
            role: 'system',
            content: applyCustomPrompt(
              `${t('shell.aiChat.systemPrompt')}\n\n${t('shell.aiChat.structuredFormat')}`,
              combineAIContextPrompt(
                combineAIContextPrompt(contextSettings.customPrompt, memoryPrompt),
                promptLibrary.rulesPrompt,
              ),
            ),
          },
          ...requestHistory,
        ],

        contextText: attachedContext,
      },
      (poll) => {
        if (!currentRequest()) return
        updateUsage(poll.usage)
        if (firstTextDurationMs.value === null && poll.content.trim() && requestStartedAt.value !== null) {
          firstTextDurationMs.value = performance.now() - requestStartedAt.value
        }
        if (poll.done) markRequestFinished()
        messages.value = messages.value.map((message, index) =>
          index === replyIndex && message.id === assistantMessageId
            ? {
                ...message,
                role: 'assistant',
                content: poll.content,
                reasoning: poll.reasoning,
                ...(poll.done && requestUsage.value ? { usage: requestUsage.value } : {}),
              }
            : message,
        )
        if (poll.done) {
          if (poll.errorKey) {
            const failure = messageFor(poll)
            error.value = failure
            toast.error(failure)
          }
          void finalizeStream(target, replyIndex, assistantMessageId)
        }
      },
    )
    if (!currentRequest()) {
      session.stop()
      return
    }

    if (session.context) {
      const breakdown = session.context
      messages.value = messages.value.map((message) =>
        message.id === assistantMessageId ? { ...message, context: breakdown } : message,
      )
    }
    streamSession.value = busy.value ? session : null
  } catch (cause) {
    if (!currentRequest()) return

    messages.value = messages.value.filter(
      (message, index) => index !== replyIndex || message.id !== assistantMessageId,
    )
    markRequestFinished()
    const failure = streamFailureMessage(cause)
    error.value = failure
    toast.error(failure)
    busy.value = false
  }
}

async function finalizeStream(target: AIProvider, replyIndex: number, assistantMessageId: string): Promise<void> {
  markRequestFinished()
  const reply = messages.value[replyIndex]?.content ?? ''
  if (!reply.trim()) {
    messages.value = messages.value.filter(
      (message, index) => index !== replyIndex || message.id !== assistantMessageId,
    )
  } else {
    persistHistory(target)
    persistUnifiedConversation()
  }
  streamSession.value = null
  busy.value = false
  await nextTick()
  if (isNearBottom.value) scrollToLatest('auto')
}
</script>

<template>
  <div
    ref="conversationRoot"
    class="@container flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
    data-ai-conversation
  >
    <div class="ai-tabs flex min-w-0 shrink-0 items-center gap-1 px-2 py-1.5" data-ai-toolbar>
      <Terminal class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
      <span class="min-w-0 flex-1 truncate text-xs text-qt-muted" :title="props.sessionTitle || props.sessionId">
        {{ props.sessionTitle || props.sessionId || t('shell.aiChat.agent.sessionRequired') }}
      </span>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <QtermButton
            variant="ghost"
            size="xs"
            class="h-7! min-h-7! max-w-[45%] shrink-0 gap-1 px-1.5 text-xs text-qt-muted"
            :disabled="composerBusy || executing || reviewBusy"
            :aria-label="`${t('shell.aiChat.executionChannel')}: ${channelOptions.find((option) => option.value === executionChannel)?.label}`"
            data-ai-channel-switch
          >
            <span class="truncate">{{
              channelOptions.find((option) => option.value === executionChannel)?.label
            }}</span>
            <ChevronDown class="size-3 shrink-0" aria-hidden="true" />
          </QtermButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" :collision-padding="8" class="max-w-[calc(100vw-1rem)]">
          <DropdownMenuItem
            v-for="option in channelOptions"
            :key="option.value"
            :disabled="option.disabled"
            :title="option.title"
            @select="selectChannel(option.value)"
          >
            {{ option.label }}
            <Check v-if="option.value === executionChannel" class="ms-auto size-3.5" aria-hidden="true" />
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <div class="ms-auto flex shrink-0 items-center">
        <IconButton
          class="size-7! min-h-7!"
          :label="t('shell.aiChat.searchMessages')"
          size="icon-sm"
          :active="searchOpen"
          :disabled="!messages.length"
          :aria-expanded="searchOpen"
          data-ai-chat-search
          @click="toggleSearch"
        >
          <Search class="size-3.5" aria-hidden="true" />
        </IconButton>
        <IconButton
          class="size-7! min-h-7!"
          :label="t('shell.aiChat.history')"
          size="icon-sm"
          :disabled="composerBusy || executing || reviewBusy || !provider"
          data-ai-chat-history
          @click="historyOpen = true"
        >
          <History class="size-3.5" aria-hidden="true" />
        </IconButton>
        <IconButton
          class="size-7! min-h-7!"
          :label="t('shell.aiChat.newConversation')"
          size="icon-sm"
          :disabled="composerBusy || executing || reviewBusy || !provider || !messages.length"
          data-ai-chat-new
          @click="newConversation"
        >
          <SquarePen class="size-3.5" aria-hidden="true" />
        </IconButton>
      </div>
    </div>

    <div
      v-if="conversation?.branch"
      class="flex min-w-0 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-qt-border bg-qt-accent/5 px-2 py-1.5 text-xs text-qt-muted"
      data-ai-branch-banner
    >
      <GitFork class="size-3.5 shrink-0 text-qt-accent" aria-hidden="true" />
      <span class="min-w-0 flex-1">{{ t('shell.aiChat.branchBanner') }}</span>
      <QtermButton
        variant="ghost"
        size="xs"
        class="h-7! min-h-7! shrink-0 gap-1 px-1.5 text-xs text-qt-accent"
        data-ai-branch-back
        @click="restoreBranchParent"
      >
        <Undo2 class="size-3.5" aria-hidden="true" />
        {{ branchParentId ? t('shell.aiChat.branchBack') : t('shell.aiChat.branchOpenHistory') }}
      </QtermButton>
    </div>

    <div class="relative min-h-0 flex-1 overflow-hidden">
      <div
        v-if="searchOpen"
        class="absolute inset-x-0 top-0 z-30 border-b border-qt-border bg-qt-panel/95 px-2 py-1.5 shadow-sm backdrop-blur-sm"
        data-ai-conversation-search
      >
        <div class="mx-auto flex w-full max-w-[52rem] min-w-0 items-center gap-2">
          <div class="relative min-w-0 flex-1">
            <Search
              class="pointer-events-none absolute inset-y-0 start-2.5 my-auto size-3.5 text-qt-muted"
              aria-hidden="true"
            />
            <QtermInput
              v-model="searchQuery"
              class="h-7! min-h-7! w-full min-w-0 ps-8"
              data-ai-search-input
              :placeholder="t('shell.aiChat.searchPlaceholder')"
              :aria-label="t('shell.aiChat.searchMessages')"
              @keydown="onSearchKeydown"
            />
          </div>
          <div class="flex shrink-0 items-center">
            <span class="me-1 shrink-0 text-[11px] tabular-nums text-qt-muted" data-ai-search-count aria-live="polite">
              {{
                searchQueryTrimmed
                  ? searchMatches.length
                    ? t('shell.aiChat.searchCount', { current: searchIndex + 1, total: searchMatches.length })
                    : t('shell.aiChat.searchNoMatch')
                  : ''
              }}
            </span>
            <IconButton
              class="size-7! min-h-7!"
              :label="t('shell.aiChat.searchPrevious')"
              size="icon-sm"
              :disabled="!searchMatches.length"
              data-ai-search-prev
              @click="stepSearch(-1)"
            >
              <ChevronUp class="size-3.5" aria-hidden="true" />
            </IconButton>
            <IconButton
              class="size-7! min-h-7!"
              :label="t('shell.aiChat.searchNext')"
              size="icon-sm"
              :disabled="!searchMatches.length"
              data-ai-search-next
              @click="stepSearch(1)"
            >
              <ChevronDown class="size-3.5" aria-hidden="true" />
            </IconButton>
            <IconButton
              class="size-7! min-h-7!"
              :label="t('shell.aiChat.searchClose')"
              size="icon-sm"
              data-ai-search-close
              @click="closeSearch()"
            >
              <X class="size-3.5" aria-hidden="true" />
            </IconButton>
          </div>
        </div>
      </div>
      <ScrollArea ref="scroll" type="hover" :scroll-hide-delay="600" class="ai-message-scroll h-full min-h-0 min-w-0">
        <div class="mx-auto flex w-full min-w-0 max-w-[52rem] flex-col gap-4 px-2 pt-3 pb-4" data-ai-messages>
          <div v-if="!messages.length" class="flex flex-col items-center gap-2 px-3 py-16 text-center sm:py-20">
            <span
              class="flex size-10 items-center justify-center rounded-2xl border border-qt-border bg-qt-subtle text-qt-muted"
            >
              <Sparkles :size="18" aria-hidden="true" />
            </span>
            <p class="m-0 text-sm font-medium text-qt-text">{{ t('shell.aiChat.empty') }}</p>
            <p class="m-0 max-w-[28rem] text-xs leading-5 text-qt-muted">{{ t('shell.aiChat.emptyHint') }}</p>
          </div>
          <MessageGroup v-else class="gap-5">
            <Message
              v-for="(message, index) in messages"
              :key="message.id || index"
              :align="message.role === 'user' ? 'end' : 'start'"
              :class="[
                'flex-col gap-1 text-sm data-[align=end]:flex-col',
                searchOpen && activeSearchMessageIndex === index ? 'rounded-lg ring-1 ring-qt-accent/50' : '',
              ]"
              :data-ai-message-index="index"
              :data-ai-message-search-active="searchOpen && activeSearchMessageIndex === index ? 'true' : undefined"
            >
              <MessageContent
                :class="
                  message.role === 'user'
                    ? 'w-fit max-w-[88%] self-end rounded-xl border border-qt-border/70 bg-qt-subtle/55 px-3 py-2'
                    : 'max-w-full px-1 py-1'
                "
              >
                <div
                  v-if="message.role === 'user' && message.images?.length"
                  class="mb-1 flex w-full flex-wrap justify-start gap-1.5"
                  data-ai-message-images
                >
                  <a
                    v-for="(image, imageIndex) in message.images"
                    :key="imageIndex"
                    :href="image"
                    target="_blank"
                    rel="noreferrer noopener"
                    class="block size-20 overflow-hidden rounded-md border border-qt-border/70"
                  >
                    <img :src="image" alt="" class="size-full object-cover" />
                  </a>
                </div>

                <Trace v-if="!message.agentRun && (message.reasoning || thinkText(message))" class="mb-1">
                  <TraceCollapsible>
                    <TraceCollapsibleTrigger>
                      <TraceTitle>{{ t('shell.aiChat.reasoning') }}</TraceTitle>
                    </TraceCollapsibleTrigger>
                    <TraceCollapsibleContent>
                      <p class="m-0 whitespace-pre-wrap break-words text-xs text-qt-muted">
                        <template
                          v-for="(part, partIndex) in searchSegments(message.reasoning || thinkText(message), index)"
                          :key="partIndex"
                          ><mark
                            v-if="part.hit"
                            class="rounded-sm bg-qt-accent/30 px-0.5 text-inherit"
                            data-ai-search-mark
                            >{{ part.text }}</mark
                          ><template v-else>{{ part.text }}</template></template
                        >
                      </p>
                    </TraceCollapsibleContent>
                  </TraceCollapsible>
                </Trace>

                <template v-if="message.role === 'assistant'">
                  <template v-if="!message.agentRun">
                    <div v-if="message.compacted" class="mb-1 flex flex-wrap items-center gap-1.5">
                      <span
                        class="inline-flex items-center gap-1 rounded-full border border-qt-border px-2 py-0.5 text-[10px] text-qt-muted"
                        data-ai-compacted-marker
                      >
                        <Archive class="size-3" aria-hidden="true" />
                        {{ t('shell.aiChat.compactedMarker') }}
                      </span>
                      <button
                        v-if="conversation?.checkpoint"
                        type="button"
                        class="inline-flex items-center gap-1 rounded-full border border-qt-border px-2 py-0.5 text-[10px] text-qt-muted hover:bg-qt-hover hover:text-qt-text"
                        data-ai-compact-restore
                        @click="restoreCompaction()"
                      >
                        <Undo2 class="size-3" aria-hidden="true" />
                        {{ t('shell.aiChat.compactRestore') }}
                      </button>
                    </div>
                    <AiMessageText
                      v-if="structuredReply(message)"
                      :text="displayText(message)"
                      :streaming="composerBusy && index === messages.length - 1"
                      :highlight-query="searchHighlightQuery(index)"
                    />
                    <div
                      v-for="(card, cardIndex) in structuredReply(message)?.commandCards ?? []"
                      :key="cardIndex"
                      class="mt-2 flex min-w-0 flex-col gap-1"
                    >
                      <AiCommandCard
                        :command="card.command"
                        :target="card.target || props.sessionTitle || t('shell.aiChat.notAvailable')"
                        :policy="t(`shell.aiChat.modeHint.${approvalMode}`)"
                        :risk="commandRisk(card.command)"
                        :awaiting-confirmation="false"
                        :running="false"
                        :reviewing="false"
                        :disabled="viewingLegacyHistory || !connectionAvailable || !props.sessionId || composerBusy"
                        :can-run="false"
                      />
                      <p v-if="card.title || card.description" class="m-0 px-1 text-xs text-qt-muted">
                        {{ card.title }}
                        <span v-if="card.description"> · {{ card.description }}</span>
                      </p>
                      <div class="flex gap-2 px-1">
                        <QtermButton
                          size="sm"
                          class="h-7! min-h-7! text-xs"
                          :disabled="viewingLegacyHistory || !connectionAvailable || !props.sessionId || composerBusy"
                          data-ai-insert-command
                          @click="insertStructuredCommand(card.command)"
                        >
                          {{ t('shell.aiChat.insertCommand') }}
                        </QtermButton>
                        <QtermButton
                          size="sm"
                          variant="outline"
                          class="h-7! min-h-7! text-xs"
                          data-ai-copy-command
                          @click="copyMessage(card.command)"
                        >
                          {{ t('shell.aiChat.copyCommand') }}
                        </QtermButton>
                        <QtermButton
                          size="sm"
                          variant="outline"
                          class="h-7! min-h-7! text-xs"
                          data-ai-save-snippet
                          @click="requestSnippetCreator(card.command)"
                        >
                          {{ t('shell.aiChat.saveCommand') }}
                        </QtermButton>
                      </div>
                    </div>
                    <Trace v-if="!structuredReply(message) && looksLikeStructuredReply(message.content)" class="mt-1">
                      <TraceCollapsible>
                        <TraceCollapsibleTrigger>
                          <TraceTitle>{{
                            composerBusy && index === messages.length - 1
                              ? t('shell.aiChat.formattingReply')
                              : t('shell.aiChat.rawReply')
                          }}</TraceTitle>
                        </TraceCollapsibleTrigger>
                        <TraceCollapsibleContent>
                          <pre
                            data-qt-thin-scrollbar
                            class="m-0 mt-1 max-h-48 overflow-auto whitespace-pre-wrap break-words text-xs text-qt-muted"
                            >{{ message.content }}</pre>
                        </TraceCollapsibleContent>
                      </TraceCollapsible>
                    </Trace>
                    <AiMessageText
                      v-else-if="!structuredReply(message)"
                      :text="displayText(message)"
                      :streaming="composerBusy && index === messages.length - 1"
                      :highlight-query="searchHighlightQuery(index)"
                    />
                  </template>
                  <div
                    v-if="interruptedAgentRun(message)"
                    class="mt-2 rounded-lg border border-qt-border p-2 text-xs text-qt-muted"
                    data-ai-interrupted-run
                  >
                    <p class="m-0 leading-5">{{ t('shell.aiChat.interruptedRunHint') }}</p>
                    <QtermButton
                      class="mt-2"
                      size="sm"
                      variant="outline"
                      :disabled="!connectionAvailable || composerBusy || viewingLegacyHistory"
                      data-ai-continue-run
                      @click="continueInterrupted(message)"
                      >{{ t('shell.aiChat.continueRun') }}</QtermButton
                    >
                  </div>
                  <Task v-if="message.agentRun" :default-open="agentRunLive(message)" class="mt-2">
                    <template #title>
                      {{ agentRunStatus(message) }}
                      <span v-if="agentRunSeconds(message) !== null"
                        >，{{ t('shell.aiChat.agent.elapsed', { seconds: agentRunSeconds(message) ?? 0 }) }}</span
                      >
                      <span v-if="agentStepCount(message)">
                        {{ t('shell.aiChat.agent.stepsSuffix', { count: agentStepCount(message) }) }}
                      </span>
                    </template>
                    <div class="flex flex-col gap-1 px-1 pb-1">
                      <div
                        v-if="message.agentRun.plan?.length"
                        class="mt-1 rounded-lg border border-qt-border/70 bg-qt-subtle/40 px-2 py-1.5"
                        data-ai-plan
                      >
                        <div class="flex items-center gap-1.5 text-xs font-medium text-qt-text">
                          <ListChecks class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
                          <span>{{ t('shell.aiChat.agent.planTitle') }}</span>
                          <span class="ms-auto font-normal text-qt-muted" data-ai-plan-progress>
                            {{
                              t('shell.aiChat.agent.planProgress', {
                                done: agentPlanDone(message),
                                total: message.agentRun.plan.length,
                              })
                            }}
                          </span>
                        </div>
                        <ol class="m-0 mt-1 flex list-none flex-col gap-0.5 p-0">
                          <li
                            v-for="(item, planIndex) in message.agentRun.plan"
                            :key="`plan-${planIndex}-${item.title}`"
                            class="flex min-w-0 items-start gap-1.5 text-xs leading-5"
                            :class="item.status === 'completed' ? 'text-qt-muted' : 'text-qt-text'"
                            :data-ai-plan-step="item.status"
                          >
                            <LoaderCircle
                              v-if="item.status === 'in_progress'"
                              class="mt-0.5 size-3.5 shrink-0 animate-spin text-qt-accent"
                              aria-hidden="true"
                            />
                            <CheckCircle2
                              v-else-if="item.status === 'completed'"
                              class="mt-0.5 size-3.5 shrink-0 text-qt-success"
                              aria-hidden="true"
                            />
                            <Circle v-else class="mt-0.5 size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
                            <span class="min-w-0 flex-1 break-words">{{ item.title }}</span>
                            <span class="sr-only">{{ agentPlanStatusLabel(item.status) }}</span>
                          </li>
                        </ol>
                      </div>

                      <template v-for="round in agentReasoningRounds(message)" :key="`agent-reasoning-${round.round}`">
                        <Reasoning :default-open="false">
                          <ReasoningTrigger
                            class="max-w-full"
                            :label="`${t('shell.aiChat.agent.thinkingLabel')} · ${round.round}`"
                            :preview="round.text"
                          />
                          <ReasoningContent>
                            <p class="m-0 whitespace-pre-wrap break-words">{{ round.text }}</p>
                          </ReasoningContent>
                        </Reasoning>
                        <AiToolCard
                          v-for="step in agentStepsOfRound(agentAutomaticSteps(message), round.round)"
                          :key="`agent-auto-${step.id}`"
                          :step="step"
                        />
                      </template>

                      <Reasoning
                        v-if="message.agentRun.reasoningDraft && isRunLive(message.agentRun)"
                        :default-open="false"
                      >
                        <ReasoningTrigger
                          :label="t('shell.aiChat.agent.thinkingLabel')"
                          :preview="message.agentRun.reasoningDraft"
                        />
                        <ReasoningContent>
                          <p class="m-0 whitespace-pre-wrap break-words">{{ message.agentRun.reasoningDraft }}</p>
                        </ReasoningContent>
                      </Reasoning>
                      <AiToolCard
                        v-for="step in agentLiveSteps(message)"
                        :key="`agent-live-auto-${step.id}`"
                        :step="step"
                      />
                      <Reasoning
                        v-for="(note, noteIndex) in showAgentNotes ? (message.agentRun.notes ?? []) : []"
                        :key="`agent-note-${noteIndex}`"
                        :default-open="false"
                      >
                        <ReasoningTrigger
                          class="max-w-full"
                          :label="`${t('shell.aiChat.agent.thinkingLabel')} · ${note.slice(0, 80)}`"
                        />
                        <ReasoningContent>
                          <p class="m-0 whitespace-pre-wrap break-words">{{ note }}</p>
                        </ReasoningContent>
                      </Reasoning>

                      <AiToolCard
                        v-for="step in agentLooseSteps(message, agentAutomaticSteps(message))"
                        :key="`agent-auto-${step.id}`"
                        :step="step"
                      />
                    </div>
                  </Task>

                  <template v-for="action in commandActions(message, index)" :key="action.segmentIndex">
                    <AiCommandCard
                      class="mt-2"
                      :command="action.command"
                      :target="action.target"
                      :policy="t(`shell.aiChat.modeHint.${approvalMode}`)"
                      :risk="commandRisk(action.command)"
                      :warning="
                        action.awaiting && destructiveReason
                          ? t('shell.aiChat.destructiveWarning', { reason: destructiveReason })
                          : undefined
                      "
                      :awaiting-confirmation="action.awaiting"
                      :running="action.running"
                      :reviewing="action.reviewing"
                      :disabled="
                        viewingLegacyHistory ||
                        !connectionAvailable ||
                        !props.sessionId ||
                        composerBusy ||
                        executing ||
                        reviewBusy
                      "
                      :can-run="action.canRun"
                      :result-state="action.outcome"
                      :output="action.output"
                      :output-target="actionOutputTarget(action)"
                      :exit-code="action.exitCode"
                      @confirm="confirmRunCommand"
                      @cancel="cancelPendingCommand"
                      @stop="stopCurrentOperation"
                      @run="askRunCommand(action.command, index, action.segmentIndex)"
                      @analyze="analyzeOutput(action.output ?? '')"
                    />
                  </template>
                  <Response
                    v-if="message.agentRun && message.content"
                    class="mt-2"
                    :text="message.content"
                    :streaming="composerBusy && index === messages.length - 1"
                    :highlight-query="searchHighlightQuery(index)"
                  />
                </template>
                <p v-else class="m-0 whitespace-pre-wrap break-words leading-6">
                  <template v-for="(part, partIndex) in messageMentionSegments(message)" :key="partIndex">
                    <span
                      v-if="part.type !== 'text'"
                      class="mx-0.5 inline-flex max-w-full items-center rounded bg-qt-accent/15 px-1 font-medium whitespace-nowrap text-qt-accent align-baseline"
                      :data-ai-message-mention="part.type"
                      >{{ mentionSegmentLabel(part) }}</span
                    >
                    <template v-else>
                      <template v-for="(segment, segmentIndex) in searchSegments(part.text, index)" :key="segmentIndex">
                        <mark
                          v-if="segment.hit"
                          class="rounded-sm bg-qt-accent/30 px-0.5 text-inherit"
                          data-ai-search-mark
                          >{{ segment.text }}</mark
                        ><template v-else>{{ segment.text }}</template>
                      </template>
                    </template>
                  </template>
                </p>

                <Trace v-if="message.output" class="mt-1">
                  <TraceCollapsible>
                    <TraceCollapsibleTrigger>
                      <TraceTitle>{{ t('shell.aiChat.commandOutput') }}</TraceTitle>
                    </TraceCollapsibleTrigger>
                    <TraceCollapsibleContent>
                      <CodeBlock size="sm" class="mt-1">
                        <CodeBlockContent language="text" wrap>{{ message.output }}</CodeBlockContent>
                      </CodeBlock>
                      <QtermButton
                        variant="outline"
                        class="mt-1 h-7! min-h-7! text-xs"
                        data-ai-analyze-output
                        @click="analyzeOutput(message.output)"
                      >
                        {{ t('shell.aiChat.analyzeOutput') }}
                      </QtermButton>
                    </TraceCollapsibleContent>
                  </TraceCollapsible>
                </Trace>
              </MessageContent>

              <MessageFooter
                v-if="!messageInFlight(message, index)"
                class="w-full px-1"
                :class="message.role === 'user' ? 'justify-end' : 'justify-start'"
              >
                <div class="flex flex-nowrap items-center" data-ai-message-actions>
                  <IconButton
                    class="size-7! min-h-7!"
                    :label="t('shell.aiChat.copyMessage')"
                    size="icon-sm"
                    data-ai-message-copy
                    @click="copyMessage(message.content)"
                  >
                    <Copy class="size-3.5" aria-hidden="true" />
                  </IconButton>
                  <IconButton
                    v-if="!(message.role === 'assistant' && message.compacted)"
                    class="size-7! min-h-7!"
                    :label="t('shell.aiChat.forkMessage')"
                    size="icon-sm"
                    data-ai-message-fork
                    :disabled="viewingLegacyHistory || !connectionAvailable || composerBusy || executing || reviewBusy"
                    @click="requestFork(index)"
                  >
                    <GitFork class="size-3.5" aria-hidden="true" />
                  </IconButton>
                  <IconButton
                    v-if="message.role === 'user'"
                    class="size-7! min-h-7!"
                    :label="t('shell.aiChat.editMessage')"
                    size="icon-sm"
                    data-ai-message-edit
                    :disabled="viewingLegacyHistory || !connectionAvailable || composerBusy || executing || reviewBusy"
                    @click="beginEditMessage(index)"
                  >
                    <Pencil class="size-3.5" aria-hidden="true" />
                  </IconButton>
                  <template v-if="message.role === 'assistant' && !message.compacted">
                    <IconButton
                      class="size-7! min-h-7!"
                      :label="t('shell.aiChat.regenerate')"
                      size="icon-sm"
                      data-ai-message-regenerate
                      :disabled="
                        viewingLegacyHistory || !connectionAvailable || composerBusy || executing || reviewBusy
                      "
                      @click="regenerate(index)"
                    >
                      <RefreshCw class="size-3.5" aria-hidden="true" />
                    </IconButton>
                  </template>
                  <span
                    class="ms-1 w-10 shrink-0 text-right text-xs whitespace-nowrap text-qt-muted"
                    data-ai-message-time
                  >
                    {{
                      new Date(message.at ?? conversation?.updatedAt ?? Date.now()).toLocaleTimeString(undefined, {
                        hour: '2-digit',
                        minute: '2-digit',
                      })
                    }}
                  </span>
                </div>
              </MessageFooter>
            </Message>
          </MessageGroup>

          <article
            v-if="error || agentError"
            class="rounded-xl border border-qt-danger/35 bg-qt-danger/5 px-3.5 py-3 text-sm"
            data-ai-chat-error
          >
            <div class="flex items-center gap-2 text-xs font-medium text-qt-danger">
              <span>{{ t('shell.aiChat.errorLabel') }}</span>
              <span v-if="provider" class="truncate font-normal text-qt-muted">
                {{
                  t('shell.aiChat.currentProvider', { name: provider.name || provider.baseUrl, model: provider.model })
                }}
              </span>
            </div>
            <p class="m-0 mt-1 whitespace-pre-wrap break-words">{{ error || agentError }}</p>
            <p v-if="provider" class="m-0 mt-2 text-xs leading-5 text-qt-muted" data-ai-chat-context>
              {{ t('shell.aiChat.diagnoseHint') }}
            </p>
          </article>
          <div v-if="reviewBusy || executing" class="flex items-center gap-2 px-1 text-xs text-qt-muted" role="status">
            <span class="size-1.5 animate-pulse rounded-full bg-qt-accent" aria-hidden="true" />
            <span>{{ t(reviewBusy ? 'shell.aiChat.reviewing' : 'shell.aiChat.executing') }}</span>
          </div>
        </div>
        <div ref="scrollTail" aria-hidden="true" />
      </ScrollArea>
      <button
        v-if="showScrollToLatest"
        type="button"
        class="absolute bottom-3 left-1/2 z-10 flex size-8 -translate-x-1/2 items-center justify-center rounded-full border border-qt-border bg-qt-terminal text-qt-terminal-text shadow-md transition-colors hover:brightness-95 focus-visible:ring-2 focus-visible:ring-qt-accent/50 focus-visible:outline-none"
        :aria-label="t('shell.aiChat.scrollLatest')"
        data-ai-scroll-latest
        @click="scrollToLatest()"
      >
        <ArrowDown :size="15" aria-hidden="true" />
      </button>
    </div>
    <p v-if="viewingLegacyHistory" class="mx-2 my-1 text-xs leading-5 text-qt-muted" data-ai-legacy-history>
      {{ t('shell.aiChat.legacyHistoryHint') }}
    </p>
    <div class="mx-auto w-full min-w-0 max-w-[52rem] shrink-0 px-2 pt-1 pb-2" data-ai-composer>
      <p
        v-if="!connectionAvailable"
        class="m-0 px-1 pb-2 text-xs leading-5 text-qt-muted"
        role="status"
        data-ai-disconnected
      >
        {{ t('shell.aiChat.sessionUnavailable') }}
      </p>

      <div v-if="queuedMessages.length" class="mb-1 flex flex-col gap-1 px-1" data-ai-queue>
        <div class="flex items-center gap-1 text-xs text-qt-muted">
          <Clock class="size-3 shrink-0" aria-hidden="true" />
          <span>{{ t('shell.aiChat.queue.label', { count: queuedMessages.length }) }}</span>
          <span class="text-qt-muted/70">{{ t('shell.aiChat.queue.hint') }}</span>
        </div>
        <div
          v-for="item in queuedMessages"
          :key="item.id"
          class="flex min-w-0 items-center gap-1.5 rounded-lg border border-qt-border bg-qt-subtle/40 px-2 py-1"
          :data-ai-queue-item="item.id"
        >
          <span class="min-w-0 flex-1 truncate text-xs text-qt-text">{{ item.text }}</span>
          <button
            type="button"
            class="shrink-0 rounded p-0.5 text-qt-muted hover:bg-qt-hover hover:text-qt-text"
            :aria-label="t('shell.aiChat.queue.edit')"
            @click="editQueued(item.id)"
          >
            <Pencil class="size-3.5" aria-hidden="true" />
          </button>
          <button
            type="button"
            class="shrink-0 rounded p-0.5 text-qt-muted hover:bg-qt-hover hover:text-qt-danger"
            :aria-label="t('shell.aiChat.queue.remove')"
            @click="removeQueued(item.id)"
          >
            <X class="size-3.5" aria-hidden="true" />
          </button>
        </div>
      </div>

      <div
        v-if="editingIndex >= 0"
        class="flex min-w-0 items-center gap-1.5 rounded-lg border border-qt-border bg-qt-subtle/40 px-2 py-1"
        data-ai-edit-banner
      >
        <Pencil class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
        <span class="min-w-0 flex-1 truncate text-xs text-qt-text">{{ t('shell.aiChat.editBanner') }}</span>
        <button
          type="button"
          class="shrink-0 rounded p-0.5 text-qt-muted hover:bg-qt-hover hover:text-qt-text"
          :aria-label="t('shell.aiChat.editCancel')"
          data-ai-edit-cancel
          @click="cancelEditMessage"
        >
          <X class="size-3.5" aria-hidden="true" />
        </button>
      </div>

      <div v-if="messages.length >= 10 && !viewingLegacyHistory" class="flex items-center justify-end">
        <button
          type="button"
          class="flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs text-qt-muted hover:bg-qt-hover hover:text-qt-text disabled:opacity-50"
          :disabled="contextCompacting || composerBusy || executing || !provider"
          data-ai-compact-context
          @click="compactContext()"
        >
          <Archive class="size-3.5" :class="contextCompacting ? 'animate-spin' : ''" aria-hidden="true" />
          {{ t('shell.aiChat.compact') }}
        </button>
      </div>

      <div
        v-if="contextSources.length"
        class="mb-1 flex min-w-0 flex-wrap items-center gap-1 px-1"
        data-ai-context-chips
      >
        <span class="inline-flex items-center gap-1 text-xs text-qt-muted">
          <Paperclip class="size-3 shrink-0" aria-hidden="true" />
          {{ t('shell.aiChat.context') }}
        </span>
        <span
          v-for="item in contextSources"
          :key="item.id"
          class="inline-flex h-6 max-w-64 min-w-0 items-center gap-1 rounded-md border border-qt-border bg-qt-subtle/50 ps-1.5 pe-1 text-xs leading-none text-qt-text"
          :data-ai-context-chip="item.kind"
          :title="
            item.kind === 'terminal' && autoTerminalActive
              ? t('shell.aiChat.contextSources.autoHint', { lines: terminalContextLines })
              : item.text
          "
        >
          <span class="min-w-0 truncate leading-none">{{ item.label }}</span>
          <span
            v-if="item.part && item.part > 1"
            class="shrink-0 text-[11px] leading-none text-qt-muted"
            data-ai-context-part
            >{{ t('shell.aiChat.contextSources.part', { part: item.part }) }}</span
          >
          <span v-if="sourceTruncated(item.id)" class="shrink-0 text-[11px] leading-none text-qt-muted">
            {{ t('shell.aiChat.contextSources.truncated') }}
          </span>
          <span
            v-if="item.kind === 'terminal' && autoTerminalActive"
            class="inline-flex h-4 shrink-0 items-center rounded bg-qt-accent/10 px-1 text-[10px] leading-none text-qt-accent"
            data-ai-context-auto
          >
            {{ t('shell.aiChat.contextSources.autoBadge') }}
          </span>
          <button
            type="button"
            class="inline-flex size-4 shrink-0 items-center justify-center rounded p-0 leading-none text-qt-muted hover:bg-qt-hover hover:text-qt-danger"
            :aria-label="`${t('shell.aiChat.contextSources.remove')}: ${item.label}`"
            data-ai-context-chip-remove
            @click="removeSource(item.id)"
          >
            <X class="size-3" aria-hidden="true" />
          </button>
        </span>
      </div>
      <div
        v-if="composerBusy"
        class="mb-1 flex items-center gap-2 px-1 text-xs text-qt-muted"
        role="status"
        data-ai-thinking
      >
        <span class="size-1.5 animate-pulse rounded-full bg-qt-accent" aria-hidden="true" />
        <span>{{ t('shell.aiChat.thinking') }}</span>
      </div>
      <ScrollArea
        v-if="pendingAgentSteps.length"
        type="hover"
        :scroll-hide-delay="600"
        class="mb-2 [&_[data-slot=scroll-area-viewport]]:max-h-[45vh]"
        data-ai-agent-pending
      >
        <div class="flex min-w-0 flex-col gap-1">
          <template v-for="step in pendingAgentSteps" :key="step.pendingId">
            <AiUserQuestion
              v-if="isAskUserStep(step)"
              :step="step"
              :disabled="agentApprovalDisabled"
              @select="(choice) => answerAgentStep(step, choice)"
              @cancel="decideAgentStep(step, false)"
            />
            <AiConfirmation
              v-else-if="isCommandStep(step)"
              :command="step.command || step.title || ''"
              :risk="agentRisk(step)"
              :disabled="agentApprovalDisabled"
              @confirm="decideAgentStep(step, true)"
              @cancel="decideAgentStep(step, false)"
            />
            <AiMcpCallConfirmation
              v-else-if="isMcpCallStep(step)"
              :step="step"
              :disabled="agentApprovalDisabled"
              @confirm="decideAgentStep(step, true)"
              @cancel="decideAgentStep(step, false)"
            />
            <AiToolConfirmation
              v-else
              :step="step"
              :rememberable="isRememberableTool(step)"
              :disabled="agentApprovalDisabled"
              @confirm="decideAgentStep(step, true, $event)"
              @cancel="decideAgentStep(step, false)"
            />
          </template>
        </div>
      </ScrollArea>
      <div ref="composerAreaRef" class="relative" @keydown.capture="onSlashKeydown">
        <AiSlashMenu
          v-if="slashMenuOpen"
          :items="slashMatches"
          :active-index="slashActiveIndex"
          @hover="onSlashHover"
          @select="chooseSlashItem"
          @close="closeSlashMenu"
        />
        <AiHostMentionMenu
          v-if="globalMode"
          :open="mentionOpen"
          :hosts="props.availableHosts ?? []"
          :selected="selectedHostIds"
          @select="chooseMentionHost"
          @close="mentionOpen = false"
        />
        <AiComposer
          ref="composerRef"
          v-model="draft"
          :mode="props.chatMode === 'agent' ? 'agent' : 'ask'"
          :approval-mode="approvalMode"
          :provider="provider"
          :providers="availableProviders"
          :busy="composerBusy || executing"
          :locked="reviewBusy || contextReading || !connectionAvailable"
          :context-count="contextSources.length"
          :images="pendingImages"
          :images-enabled="true"
          :skills="slashSkills"
          :disabled="!provider || !connectionAvailable || viewingLegacyHistory"
          :placeholder="t(props.chatMode === 'agent' ? 'shell.aiChat.agent.placeholder' : 'shell.aiChat.placeholder')"
          @update:mode="emit('update:mode', $event)"
          @context="contextSourcesOpen = true"
          @approval="setApprovalMode"
          @model="switchProvider"
          @submit="send()"
          @stop="stopCurrentOperation"
          @add-images="addPendingImages"
          @remove-image="removePendingImage"
          @files="addFiles"
          @skill="applyAttachSkill"
          @caret="onComposerCaret"
        >
          <template v-if="globalMode && selectedHosts.length" #scope>
            <div class="ai-scope-row flex w-full min-w-0 items-center gap-1 overflow-x-auto px-2 pt-2" data-ai-scope>
              <span
                v-for="host in selectedHosts"
                :key="host.id"
                class="inline-flex max-w-56 shrink-0 items-center gap-1 rounded-md border border-qt-border py-0.5 ps-1.5 pe-1 text-xs text-qt-text"
                :data-ai-scope-host="host.id"
                :title="host.address || host.name"
              >
                <Server class="size-3 shrink-0 text-qt-muted" aria-hidden="true" />
                <span class="max-w-40 truncate">{{ host.name }}</span>
                <button
                  type="button"
                  class="shrink-0 rounded p-0.5 text-qt-muted hover:bg-qt-hover hover:text-qt-danger"
                  :aria-label="t('shell.aiChat.mention.removeHost', { name: host.name })"
                  @click="removeMentionHost(host.id)"
                >
                  <X class="size-3" aria-hidden="true" />
                </button>
              </span>
            </div>
          </template>
        </AiComposer>
      </div>

      <div
        v-if="sessionUsage"
        class="flex min-w-0 items-center justify-end pt-1 text-xs text-qt-muted"
        data-ai-usage-row
      >
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <QtermButton
              variant="ghost"
              size="xs"
              class="h-7! min-h-7! min-w-0 gap-1 rounded-md px-1 text-xs text-qt-muted"
              data-ai-token-usage
              :aria-label="`${t('shell.aiChat.tokenUsage')}: ${tokenSummary}`"
              :title="tokenSummary"
            >
              <Database class="size-3.5" aria-hidden="true" />
              <span class="truncate">{{
                sessionUsage.totalTokens === undefined
                  ? t('shell.aiChat.tokenUsage')
                  : `${formatCount(sessionUsage.totalTokens)} tok`
              }}</span>
              <ChevronDown class="size-3.5" aria-hidden="true" />
            </QtermButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" class="w-72" data-ai-token-usage-panel>
            <DropdownMenuLabel class="flex items-center gap-2">
              <Database :size="15" aria-hidden="true" />
              <span>{{ t('shell.aiChat.tokenUsage') }}</span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <div class="grid gap-2 px-2 py-1 text-xs">
              <div class="flex items-center justify-between gap-3">
                <span class="text-qt-muted">{{ t('shell.aiChat.totalTokens') }}</span>
                <span class="text-qt-text">{{ formatOptionalCount(sessionUsage.totalTokens) }}</span>
              </div>
              <div class="flex items-center justify-between gap-3">
                <span class="text-qt-muted">{{ t('shell.aiChat.inputTokens') }}</span>
                <span class="text-qt-text">{{ formatOptionalCount(sessionUsage.inputTokens) }}</span>
              </div>
              <div class="flex items-center justify-between gap-3">
                <span class="text-qt-muted">{{ t('shell.aiChat.outputTokens') }}</span>
                <span class="text-qt-text">{{ formatOptionalCount(sessionUsage.outputTokens) }}</span>
              </div>
              <div class="flex items-center justify-between gap-3">
                <span class="text-qt-muted">{{ t('shell.aiChat.cacheReadTokens') }}</span>
                <span class="text-qt-text">{{ formatOptionalCount(sessionUsage.cacheReadTokens) }}</span>
              </div>
              <div class="flex items-center justify-between gap-3">
                <span class="text-qt-muted">{{ t('shell.aiChat.cacheWriteTokens') }}</span>
                <span class="text-qt-text">{{ formatOptionalCount(sessionUsage.cacheWriteTokens) }}</span>
              </div>
              <p class="m-0 pt-1 text-xs leading-4 text-qt-muted">
                {{ t('shell.aiChat.usageRounds', { count: usageRoundCount, total: roundCount }) }}
              </p>
              <p v-if="usageRoundCount < roundCount" class="m-0 text-xs leading-4 text-qt-muted">
                {{ t('shell.aiChat.usageMissingHint') }}
              </p>
            </div>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
  </div>
  <AiContextSourcesDialog
    :open="contextSourcesOpen"
    :items="contextSources"
    :window-tokens="contextBudget.windowTokens"
    :busy="composerBusy || contextReading"
    :error="contextSourcesError"
    @close="contextSourcesOpen = false"
    @add-terminal="addTerminalSource"
    @selection="addSource({ kind: 'selection', label: t('shell.aiChat.contextSources.kind.selection'), text: $event })"
    @files="addFiles"
    @remove="removeSource"
    @clear="clearSourceItems"
    @continue="continueSource"
    @details="openContextDetails"
  />
  <AiHistoryDialog
    :open="historyOpen"
    :chats="archivedChats"
    :active-id="viewingLegacyHistory ? activeArchiveId : conversationId"
    :provider-label="provider ? `${provider.name || provider.baseUrl} · ${provider.model}` : ''"
    @close="historyOpen = false"
    @restore="
      (id) => {
        restoreConversation(id)
        historyOpen = false
      }
    "
    @clear="clearHistory"
  />
  <AiContextDialog
    :open="contextDetailsOpen"
    :breakdown="latestRequestContext?.breakdown ?? null"
    :mode="latestRequestContext?.mode ?? 'ask'"
    @close="contextDetailsOpen = false"
  />
  <QtermDialog :open="automaticWarningOpen" @update:open="(open) => !open && (automaticWarningOpen = false)">
    <QtermDialogContent v-if="automaticWarningOpen" class="max-w-[460px]" data-ai-automatic-warning>
      <QtermDialogHeader
        :title="t('shell.aiChat.automaticWarningTitle')"
        :description="t('shell.aiChat.automaticWarningDescription')"
      />
      <div
        class="dialog-body rounded-lg border border-qt-warning/40 bg-qt-warning/5 px-3 py-3 text-sm leading-6 text-qt-text"
      >
        {{ t('shell.aiChat.automaticWarningBody') }}
      </div>
      <QtermDialogFooter>
        <QtermButton variant="outline" @click="automaticWarningOpen = false">{{
          t('shell.aiChat.cancel')
        }}</QtermButton>
        <QtermButton variant="destructive" data-ai-automatic-confirm @click="enableAutomaticMode">
          {{ t('shell.aiChat.enableAutomatic') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>

  <QtermDialog :open="forkConfirmIndex !== null" @update:open="(open) => !open && (forkConfirmIndex = null)">
    <QtermDialogContent v-if="forkConfirmIndex !== null" class="max-w-[460px]" data-ai-fork-confirm>
      <QtermDialogHeader :title="t('shell.aiChat.forkConfirmTitle')" />

      <p class="m-0 px-4 pt-3 pb-1 text-sm leading-6 text-qt-muted" data-ai-fork-description>
        {{ t('shell.aiChat.forkConfirmDescription') }}
      </p>
      <QtermDialogFooter>
        <QtermButton variant="outline" data-ai-fork-cancel @click="forkConfirmIndex = null">{{
          t('shell.aiChat.cancel')
        }}</QtermButton>
        <QtermButton data-ai-fork-ok @click="confirmFork">{{ t('shell.aiChat.forkConfirmOk') }}</QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

<style scoped>
.ai-scope-row {
  scrollbar-width: thin;
  scrollbar-color: color-mix(in srgb, var(--qt-text) 22%, transparent) transparent;

  padding-right: 0.75rem;
}

.ai-scope-row::-webkit-scrollbar {
  height: 8px;
}

.ai-scope-row::-webkit-scrollbar-track {
  background: transparent;
}

.ai-scope-row::-webkit-scrollbar-thumb {
  border: 2px solid transparent;
  border-radius: 999px;
  background-clip: content-box;
  background-color: color-mix(in srgb, var(--qt-text) 22%, transparent);
}

.ai-scope-row::-webkit-scrollbar-thumb:hover {
  background-color: color-mix(in srgb, var(--qt-text) 38%, transparent);
}

.ai-message-scroll :deep([data-slot='scroll-area-viewport']) {
  overflow-x: hidden !important;
  overflow-anchor: none;
  overscroll-behavior-y: contain;
}
.ai-message-scroll :deep([data-slot='scroll-area-viewport'] > div) {
  display: block !important;
  width: 100%;
  min-width: 0;
}
</style>

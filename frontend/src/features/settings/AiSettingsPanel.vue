<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Pencil, Plus, ShieldAlert, Sparkles, Trash2 } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermEmptyState,
  QtermNumberField,
  QtermSettingsRow,
  QtermSettingsSectionHeader,
  QtermSwitch,
  SegmentedTabs,
} from '../../components/common'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../../components/common/form-controls'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { useI18n } from '../../locales'
import { toast } from '../../services/toast'
import { aiErrorMessage, clearProviderKey, providerKeyConfigured } from '../../services/ai'
import { readApprovalMode, writeApprovalMode, type AIApprovalMode } from '../../services/aiApproval'
import {
  clearRememberedAgentTools,
  getRememberedAgentTools,
  readAgentSettings,
  writeAgentSettings,
  type AgentDisplayLevel,
  type AgentSettings,
} from '../../services/aiAgent'
import {
  loadWebFetchSettings,
  saveWebFetchSettings,
  type WebFetchMode,
  type WebFetchSettings,
} from '../../services/webFetchSettings'
import {
  readActiveProviderID,
  readProviders,
  writeActiveProviderID,
  writeProviders,
  type AIProvider,
} from '../../services/aiProviders'
import AiProviderDialog from '../../components/dialogs/AiProviderDialog.vue'
import AiCommandRules from './AiCommandRules.vue'
import AiMcpSettings from './AiMcpSettings.vue'
import McpAccessSettings from './McpAccessSettings.vue'
import AiPromptLibrarySettings from './AiPromptLibrarySettings.vue'
import AiMemorySettings from './AiMemorySettings.vue'
import AiAutomationSettings from './AiAutomationSettings.vue'
import AiAgentAuditSettings from './AiAgentAuditSettings.vue'
import AiContextSettings from './AiContextSettings.vue'
import { providerLogo } from '../ai/providerLogos'

const { t } = useI18n()

const providers = ref<AIProvider[]>([])
const activeID = ref('')

const keyStatus = ref<Record<string, boolean | undefined>>({})
const editorOpen = ref(false)
const editing = ref<AIProvider | null>(null)
const error = ref('')
const agentSettings = ref<AgentSettings>(readAgentSettings())

const rememberedTools = ref<string[]>([])
const rememberedToolsBusy = ref(false)
const REMEMBERED_TOOL_LABEL_KEYS: Record<string, string> = {
  sftp_write_file: 'settings.ai.agent.rememberedTool.sftpWriteFile',
  sftp_upload_file: 'settings.ai.agent.rememberedTool.sftpUploadFile',
  sftp_download_file: 'settings.ai.agent.rememberedTool.sftpDownloadFile',
}
const displayLevels: AgentDisplayLevel[] = ['concise', 'standard', 'detailed']
const displayLevelOptions = computed(() =>
  displayLevels.map((level) => ({ value: level, label: t(`settings.ai.agent.displayLevel.${level}`) })),
)
const approvalMode = ref<AIApprovalMode>(readApprovalMode())
const automaticWarningOpen = ref(false)
const approvalModes: AIApprovalMode[] = ['strict', 'balanced', 'review', 'automatic']
const approvalModeOptions = computed(() =>
  approvalModes.map((mode) => ({ value: mode, label: t(`shell.aiChat.mode.${mode}`) })),
)
const executionChannelOptions = computed(() => [
  { value: 'background', label: t('settings.ai.agent.execution.background') },
  { value: 'terminal', label: t('settings.ai.agent.execution.terminal') },
])

function persist(next: AIProvider[]): void {
  providers.value = next
  writeProviders(next)
  void refreshKeys()
}

function setExecutionChannel(value: string): void {
  saveAgentSettings({ executionChannel: value === 'terminal' ? 'terminal' : 'background' })
}

function saveAgentSettings(patch: Partial<AgentSettings>): void {
  agentSettings.value = { ...agentSettings.value, ...patch }
  writeAgentSettings(agentSettings.value)
}

function rememberedToolLabel(tool: string): string {
  const key = REMEMBERED_TOOL_LABEL_KEYS[tool]
  return key ? t(key) : tool
}

async function refreshRememberedTools(): Promise<void> {
  try {
    rememberedTools.value = await getRememberedAgentTools()
  } catch {
    rememberedTools.value = []
  }
}

async function forgetRememberedTools(): Promise<void> {
  if (rememberedToolsBusy.value) return
  rememberedToolsBusy.value = true
  try {
    await clearRememberedAgentTools()
    rememberedTools.value = []
    toast.success(t('settings.ai.agent.rememberedToolsCleared'))
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('settings.ai.agent.rememberedToolsClearFailed')))
    void refreshRememberedTools()
  } finally {
    rememberedToolsBusy.value = false
  }
}

function setApprovalMode(value: string | number): void {
  const mode = String(value) as AIApprovalMode
  if (!approvalModes.includes(mode)) return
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

async function refreshKeys(): Promise<void> {
  const entries = await Promise.all(
    providers.value.map(async (provider) => {
      try {
        return [provider.id, await providerKeyConfigured(provider.id)] as const
      } catch {
        return [provider.id, undefined] as const
      }
    }),
  )
  keyStatus.value = Object.fromEntries(entries)
}

const webFetch = ref<WebFetchSettings>({ mode: 'system', proxyUrl: '', allowPrivate: false })
const webFetchModes: WebFetchMode[] = ['system', 'direct', 'custom']
const webFetchModeOptions = computed(() =>
  webFetchModes.map((mode) => ({ value: mode, label: t(`settings.ai.web.mode.${mode}`) })),
)

onMounted(() => {
  providers.value = readProviders()
  activeID.value = readActiveProviderID()
  void refreshKeys()
  void refreshWebFetch()
  void refreshRememberedTools()
})

async function refreshWebFetch(): Promise<void> {
  try {
    webFetch.value = await loadWebFetchSettings()
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('settings.ai.web.loadFailed')))
  }
}

async function saveWebFetch(patch: Partial<WebFetchSettings>): Promise<void> {
  const previous = webFetch.value
  const next = { ...previous, ...patch }
  webFetch.value = next
  try {
    await saveWebFetchSettings(next)
  } catch (cause) {
    webFetch.value = previous
    toast.error(aiErrorMessage(cause, t('settings.ai.web.saveFailed')))
  }
}

function toggleEnabled(provider: AIProvider, enabled: boolean): void {
  persist(providers.value.map((item) => (item.id === provider.id ? { ...item, enabled } : item)))

  if (!enabled && activeID.value === provider.id) {
    const next = providers.value.find((item) => item.enabled && item.id !== provider.id)
    activeID.value = next?.id ?? ''
    writeActiveProviderID(activeID.value)
  }
}

function activate(provider: AIProvider): void {
  if (!provider.enabled) return

  if (activeID.value === provider.id) return
  activeID.value = provider.id
  writeActiveProviderID(provider.id)
}

function openCreate(): void {
  editing.value = null
  editorOpen.value = true
}

function openEdit(provider: AIProvider): void {
  editing.value = provider
  editorOpen.value = true
}

function handleSaved(saved: AIProvider): void {
  const exists = providers.value.some((provider) => provider.id === saved.id)
  persist(
    exists
      ? providers.value.map((provider) => (provider.id === saved.id ? saved : provider))
      : [...providers.value, saved],
  )
  if (!activeID.value) activate(saved)
  editorOpen.value = false
}

async function remove(provider: AIProvider): Promise<void> {
  error.value = ''
  try {
    await clearProviderKey(provider.id)
  } catch (cause) {
    error.value = aiErrorMessage(cause, t('settings.ai.keyClearFailed'))
    return
  }
  persist(providers.value.filter((item) => item.id !== provider.id))
  if (activeID.value === provider.id) {
    activeID.value = providers.value.find((item) => item.enabled)?.id ?? ''
    writeActiveProviderID(activeID.value)
  }
  toast.success(t('settings.ai.providerRemoved'))
}

function typeLabel(type: AIProvider['type']): string {
  return t(`settings.ai.providerType.${type}`)
}

function providerLabel(provider: AIProvider): string {
  return provider.name || provider.baseUrl
}
</script>

<template>
  <section class="settings-panel flex flex-col gap-4" :aria-label="t('settings.ai.title')">
    <QtermSettingsSectionHeader
      class="flex-cb gap-3"
      :label="t('settings.ai.section.providers.title')"
      :description="t('settings.ai.section.providers.hint')"
    >
      <template #actions>
        <QtermButton size="sm" class="text-xs" type="button" data-ai-provider-create @click="openCreate">
          <Plus :size="14" />{{ t('settings.ai.addProvider') }}
        </QtermButton>
      </template>
    </QtermSettingsSectionHeader>

    <p v-if="error" class="m-0 text-xs text-qt-danger">{{ error }}</p>

    <div class="flex flex-col gap-2" data-ai-provider-list>
      <div
        v-for="provider in providers"
        :key="provider.id"
        class="flex-cb gap-4 rounded-md border border-solid px-3 py-2.5 transition-colors"
        :class="
          provider.id === activeID
            ? 'border-qt-accent bg-[color-mix(in_srgb,var(--qt-accent)_6%,transparent)]'
            : 'border-qt-border hover:bg-[color-mix(in_srgb,var(--qt-accent)_4%,transparent)]'
        "
        data-ai-provider-row
        @click="activate(provider)"
      >
        <button
          type="button"
          class="flex min-w-0 flex-1 items-center gap-3 border-0 bg-transparent p-0 text-left text-qt-text c-p disabled:c-not-allowed"
          :aria-pressed="provider.id === activeID"
          :disabled="!provider.enabled"
          :aria-label="t('settings.ai.activateProvider', { name: providerLabel(provider) })"
          data-ai-provider-select
          @click.stop="activate(provider)"
        >
          <span class="flex size-5 shrink-0 items-center justify-center">
            <component :is="providerLogo(provider)" v-if="providerLogo(provider)" :size="18" aria-hidden="true" />
            <Sparkles v-else :size="16" class="text-qt-muted" aria-hidden="true" />
          </span>
          <span class="flex min-w-0 flex-1 flex-col gap-0.5">
            <span class="flex min-w-0 items-center gap-2">
              <strong class="truncate text-sm">{{ providerLabel(provider) }}</strong>
              <span class="shrink-0 rounded-full border-d bg-qt-subtle px-2 text-xs leading-4 text-qt-muted">{{
                typeLabel(provider.type)
              }}</span>

              <span
                v-if="keyStatus[provider.id] === false"
                class="shrink-0 rounded-full border-d px-2 text-xs leading-4 text-qt-danger"
                data-ai-key-missing
                >{{ t('settings.ai.keyMissing') }}</span
              >
            </span>
            <span
              class="truncate font-mono text-xs text-qt-muted"
              :title="
                [provider.baseUrl, provider.model, t('settings.ai.modelCount', { count: provider.models.length })]
                  .filter(Boolean)
                  .join(' · ')
              "
            >
              {{ provider.baseUrl }}
              <template v-if="provider.model"> · {{ provider.model }}</template>
              · {{ t('settings.ai.modelCount', { count: provider.models.length }) }}
            </span>
          </span>
        </button>
        <div class="flex shrink-0 items-center gap-1">
          <QtermSwitch
            :model-value="provider.enabled"
            :aria-label="t('settings.ai.enabled')"
            data-ai-provider-enabled
            @update:model-value="toggleEnabled(provider, $event)"
            @click.stop
          />
          <IconButton :label="t('settings.ai.editProvider')" size="icon-sm" @click.stop="openEdit(provider)">
            <Pencil :size="14" aria-hidden="true" />
          </IconButton>
          <IconButton danger :label="t('settings.ai.removeProvider')" size="icon-sm" @click.stop="remove(provider)">
            <Trash2 :size="14" aria-hidden="true" />
          </IconButton>
        </div>
      </div>

      <QtermEmptyState
        v-if="!providers.length"
        variant="outlined"
        class="min-h-[160px] py-6"
        :icon="Sparkles"
        :title="t('settings.ai.noProviders')"
        :description="t('settings.ai.noProvidersHint')"
      />
    </div>

    <QtermSettingsSectionHeader
      class="settings-subsection-header mt-2"
      :label="t('settings.ai.approvalTitle')"
      :description="t('shell.aiChat.modeHint.' + approvalMode)"
    />
    <div
      class="settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-approval-settings
    >
      <QtermSettingsRow :label="t('shell.aiChat.approvalMode')">
        <Select :model-value="approvalMode" @update:model-value="(value) => setApprovalMode(String(value))">
          <SelectTrigger class="w-40 shrink-0" :aria-label="t('shell.aiChat.approvalMode')" data-ai-approval-mode>
            <SelectValue />
          </SelectTrigger>
          <SelectContent position="popper" align="end">
            <SelectItem v-for="option in approvalModeOptions" :key="option.value" :value="option.value">
              {{ option.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </QtermSettingsRow>
    </div>

    <QtermSettingsSectionHeader
      class="settings-subsection-header mt-2"
      :label="t('settings.ai.agent.title')"
      :description="t('settings.ai.agent.hint')"
    />
    <div
      class="settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-agent-settings
    >
      <QtermSettingsRow
        :label="t('settings.ai.agent.displayLevelLabel')"
        :description="t(`settings.ai.agent.displayLevelHelp.${agentSettings.displayLevel}`)"
      >
        <Select
          :model-value="agentSettings.displayLevel"
          @update:model-value="(value) => saveAgentSettings({ displayLevel: String(value) as AgentDisplayLevel })"
        >
          <SelectTrigger
            class="w-40 shrink-0"
            :aria-label="t('settings.ai.agent.displayLevelLabel')"
            data-ai-agent-display-level
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent position="popper" align="end">
            <SelectItem v-for="option in displayLevelOptions" :key="option.value" :value="option.value">
              {{ option.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </QtermSettingsRow>
      <QtermSettingsRow
        as="label"
        for-id="settings-ai-agent-max-steps"
        class="settings-switch-row c-p"
        :label="t('settings.ai.agent.maxSteps')"
        :description="t('settings.ai.agent.maxStepsHelp')"
      >
        <QtermNumberField
          id="settings-ai-agent-max-steps"
          class="w-24 shrink-0"
          :model-value="agentSettings.maxSteps"
          :min="1"
          :max="100"
          :aria-label="t('settings.ai.agent.maxSteps')"
          data-ai-agent-max-steps
          @update:model-value="(value) => value !== undefined && saveAgentSettings({ maxSteps: value })"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        as="label"
        for-id="settings-ai-agent-model-timeout"
        class="settings-switch-row c-p"
        :label="t('settings.ai.agent.modelTimeout')"
      >
        <QtermNumberField
          id="settings-ai-agent-model-timeout"
          class="w-24 shrink-0"
          :model-value="agentSettings.modelTimeoutSeconds"
          :min="5"
          :max="600"
          :step="5"
          :aria-label="t('settings.ai.agent.modelTimeout')"
          data-ai-agent-model-timeout
          @update:model-value="(value) => value !== undefined && saveAgentSettings({ modelTimeoutSeconds: value })"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        as="label"
        for-id="settings-ai-agent-step-timeout"
        class="settings-switch-row c-p"
        :label="t('settings.ai.agent.stepTimeout')"
      >
        <QtermNumberField
          id="settings-ai-agent-step-timeout"
          class="w-24 shrink-0"
          :model-value="agentSettings.stepTimeoutSeconds"
          :min="5"
          :max="600"
          :step="5"
          :aria-label="t('settings.ai.agent.stepTimeout')"
          data-ai-agent-step-timeout
          @update:model-value="(value) => value !== undefined && saveAgentSettings({ stepTimeoutSeconds: value })"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        as="label"
        for-id="settings-ai-agent-inline-lines"
        class="settings-switch-row c-p"
        :label="t('settings.ai.agent.inlineLines')"
      >
        <QtermNumberField
          id="settings-ai-agent-inline-lines"
          class="w-24 shrink-0"
          :model-value="agentSettings.inlineLines"
          :min="1"
          :max="200"
          :step="1"
          :aria-label="t('settings.ai.agent.inlineLines')"
          data-ai-agent-inline-lines
          @update:model-value="(value) => value !== undefined && saveAgentSettings({ inlineLines: value })"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        as="label"
        for-id="settings-ai-agent-terminal-context-lines"
        class="settings-switch-row c-p"
        :label="t('settings.ai.agent.terminalContextLines')"
        :description="t('settings.ai.agent.terminalContextLinesHelp')"
      >
        <QtermNumberField
          id="settings-ai-agent-terminal-context-lines"
          class="w-24 shrink-0"
          :model-value="agentSettings.terminalContextLines"
          :min="0"
          :max="500"
          :step="10"
          :aria-label="t('settings.ai.agent.terminalContextLines')"
          data-ai-agent-terminal-context-lines
          @update:model-value="(value) => value !== undefined && saveAgentSettings({ terminalContextLines: value })"
        />
      </QtermSettingsRow>
      <QtermSettingsRow :label="t('settings.ai.agent.executionChannel')">
        <SegmentedTabs
          :model-value="agentSettings.executionChannel"
          :options="executionChannelOptions"
          :label="t('settings.ai.agent.executionChannel')"
          data-ai-agent-channel
          @update:model-value="setExecutionChannel"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        :label="t('settings.ai.agent.rememberedTools')"
        :description="t('settings.ai.agent.rememberedToolsHelp')"
      >
        <div class="flex min-w-0 items-center justify-end gap-2" data-ai-agent-remembered-tools>
          <span
            v-if="rememberedTools.length"
            class="min-w-0 truncate text-xs text-qt-muted"
            :title="rememberedTools.map(rememberedToolLabel).join(', ')"
            data-ai-agent-remembered-list
          >
            {{ rememberedTools.map(rememberedToolLabel).join('、') }}
          </span>
          <span v-else class="text-xs text-qt-muted" data-ai-agent-remembered-none>
            {{ t('settings.ai.agent.rememberedToolsNone') }}
          </span>
          <QtermButton
            v-if="rememberedTools.length"
            variant="outline"
            size="sm"
            class="shrink-0 text-xs"
            data-ai-agent-remembered-clear
            :disabled="rememberedToolsBusy"
            @click="forgetRememberedTools"
          >
            {{ t('settings.ai.agent.rememberedToolsClear') }}
          </QtermButton>
        </div>
      </QtermSettingsRow>
    </div>

    <AiContextSettings />

    <AiCommandRules class="mt-2" />

    <AiMcpSettings />
    <McpAccessSettings class="mt-2" />

    <AiPromptLibrarySettings />

    <AiMemorySettings />

    <AiAutomationSettings />

    <AiAgentAuditSettings />

    <QtermSettingsSectionHeader
      class="settings-subsection-header mt-2"
      :label="t('settings.ai.web.title')"
      :description="t('settings.ai.web.hint')"
    />
    <div
      class="settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-web-settings
    >
      <QtermSettingsRow :label="t('settings.ai.web.modeLabel')">
        <Select
          :model-value="webFetch.mode"
          @update:model-value="(value) => saveWebFetch({ mode: String(value) as WebFetchMode })"
        >
          <SelectTrigger class="w-48 shrink-0" :aria-label="t('settings.ai.web.modeLabel')" data-ai-web-mode>
            <SelectValue />
          </SelectTrigger>
          <SelectContent position="popper" align="end">
            <SelectItem v-for="option in webFetchModeOptions" :key="option.value" :value="option.value">
              {{ option.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </QtermSettingsRow>
      <QtermSettingsRow
        v-if="webFetch.mode === 'custom'"
        as="label"
        for-id="settings-ai-web-proxy"
        :label="t('settings.ai.web.proxy')"
        :description="t('settings.ai.web.proxyHelp')"
      >
        <input
          id="settings-ai-web-proxy"
          :value="webFetch.proxyUrl"
          type="text"
          spellcheck="false"
          placeholder="http://127.0.0.1:7890"
          class="w-56 shrink-0 rounded-md border border-solid border-qt-border bg-transparent px-2 py-1 text-sm text-qt-text"
          data-ai-web-proxy
          @change="saveWebFetch({ proxyUrl: ($event.target as HTMLInputElement).value })"
        />
      </QtermSettingsRow>
      <QtermSettingsRow
        as="label"
        for-id="settings-ai-web-allow-private"
        class="settings-switch-row c-p"
        :label="t('settings.ai.web.allowPrivate')"
        :description="t('settings.ai.web.allowPrivateHelp')"
      >
        <QtermSwitch
          id="settings-ai-web-allow-private"
          :model-value="webFetch.allowPrivate"
          :aria-label="t('settings.ai.web.allowPrivate')"
          data-ai-web-allow-private
          @update:model-value="(value) => saveWebFetch({ allowPrivate: Boolean(value) })"
        />
      </QtermSettingsRow>
    </div>

    <AiProviderDialog :open="editorOpen" :provider="editing" @close="editorOpen = false" @saved="handleSaved" />
    <QtermDialog :open="automaticWarningOpen" @update:open="(open) => !open && (automaticWarningOpen = false)">
      <QtermDialogContent v-if="automaticWarningOpen" class="max-w-[460px]" data-ai-settings-automatic-warning>
        <QtermDialogHeader
          :title="t('shell.aiChat.automaticWarningTitle')"
          :description="t('shell.aiChat.automaticWarningDescription')"
        />
        <div
          class="flex items-start gap-2 rounded-lg border border-qt-warning/40 bg-qt-warning/5 px-3 py-3 text-sm leading-6 text-qt-text"
        >
          <ShieldAlert class="mt-0.5 size-4 shrink-0 text-qt-warning" aria-hidden="true" />
          <span>{{ t('shell.aiChat.automaticWarningBody') }}</span>
        </div>
        <QtermDialogFooter>
          <QtermButton variant="outline" @click="automaticWarningOpen = false">{{
            t('shell.aiChat.cancel')
          }}</QtermButton>
          <QtermButton variant="destructive" data-ai-settings-automatic-confirm @click="enableAutomaticMode">
            {{ t('shell.aiChat.enableAutomatic') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </section>
</template>

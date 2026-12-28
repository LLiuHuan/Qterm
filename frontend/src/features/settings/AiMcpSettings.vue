<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { Check, Copy, Pencil, Play, Plus, Server, Trash2, Wrench, X } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermEmptyState,
  QtermFormMessage,
  QtermInput,
  QtermSettingsSectionHeader,
  QtermSwitch,
  QtermTextarea,
  RefreshIconButton,
  SegmentedTabs,
} from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import {
  MAX_AI_MCP_SERVERS,
  completeAIMcpOAuth,
  disconnectAIMcpOAuth,
  deleteAIMcpServer,
  loadAIExternalAgentAccess,
  loadAIMcpOAuthStatus,
  loadAIMcpServerTools,
  loadAIMcpServers,
  loadAIMcpToolPolicies,
  saveAIMcpServer,
  setAIMcpToolPolicy,
  startAIMcpOAuth,
  testAIMcpServer,
  type AIExternalAgentAccess,
  type AIMcpServer,
  type AIMcpToolInfo,
  type AIMcpToolPolicy,
} from '../../services/aiMcp'
import { writeClipboardText } from '../../services/clipboard'
import { openExternalUrl } from '../../services/externalLink'
import { toast } from '../../services/toast'

type McpTransport = 'stdio' | 'http'

interface KeyValueRow {
  key: string
  value: string
}

function emptyRow(): KeyValueRow {
  return { key: '', value: '' }
}

function rowsFromMap(map?: { [key: string]: string | undefined } | null): KeyValueRow[] {
  return Object.entries(map ?? {}).map(([key, value]) => ({ key, value: value ?? '' }))
}

function mapFromRows(rows: KeyValueRow[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    if (!key) continue
    out[key] = row.value
  }
  return out
}

const { t } = useI18n()

const servers = ref<AIMcpServer[]>([])
const loading = ref(true)
const loadError = ref('')
const rowBusy = ref('')
const deletingId = ref('')

const editorOpen = ref(false)
const editingId = ref('')
const saving = ref(false)
const formError = ref('')
const form = reactive({
  name: '',
  transport: 'stdio' as McpTransport,
  command: '',
  argsText: '',
  url: '',
  enabled: true,
  env: [] as KeyValueRow[],
  headers: [] as KeyValueRow[],
  oauth: false,
  oauthClientId: '',
})

const testingForm = ref(false)
const toolsOpen = ref(false)
const toolsServerId = ref('')
const toolsServerName = ref('')
const toolsProtocol = ref('')
const tools = ref<AIMcpToolInfo[]>([])
const policies = ref<AIMcpToolPolicy[]>([])
const policyBusy = ref('')

const oauthStatus = ref<Record<string, boolean>>({})
const oauthOpen = ref(false)
const oauthServerId = ref('')
const oauthServerName = ref('')
const oauthAuthUrl = ref('')
const oauthCallback = ref('')
const oauthError = ref('')
const oauthStarting = ref(false)
const oauthCompleting = ref(false)

const external = ref<AIExternalAgentAccess | null>(null)
const copiedKey = ref('')

const transportOptions = computed(() => [
  { value: 'stdio', label: t('settings.ai.mcp.transportStdio') },
  { value: 'http', label: t('settings.ai.mcp.transportHttp') },
])

const toolsDescription = computed(() => {
  if (toolsProtocol.value) {
    return t('settings.ai.mcp.toolsDescription', {
      server: toolsServerName.value,
      protocol: toolsProtocol.value,
    })
  }
  return toolsServerName.value
})

function toolPolicyKey(serverId: string, tool: string): string {
  return `${serverId}:${tool}`
}

function toolPolicy(serverId: string, tool: string): string {
  return policies.value.find((entry) => entry.serverId === serverId && entry.tool === tool)?.policy ?? ''
}

function policyOptions(disabled: boolean) {
  return [
    { value: '', label: t('settings.ai.mcp.toolPolicyAsk'), disabled },
    { value: 'allow', label: t('settings.ai.mcp.toolPolicyAllow'), disabled },
    { value: 'deny', label: t('settings.ai.mcp.toolPolicyDeny'), disabled },
  ]
}

const externalPrompt = computed(() => {
  const value = external.value
  if (!value) return ''
  return t('settings.ai.mcp.externalPrompt', { command: value.command })
})

function describeError(cause: unknown, fallbackKey: string): string {
  return aiErrorMessage(cause, t(fallbackKey))
}

function serverSummary(server: AIMcpServer): string {
  if (server.transport === 'http') return server.url ?? ''
  const command = server.command ?? ''
  const args = (server.args ?? []).join(' ')
  return args ? `${command} ${args}` : command
}

function resetForm(): void {
  form.name = ''
  form.transport = 'stdio'
  form.command = ''
  form.argsText = ''
  form.url = ''
  form.enabled = true
  form.env = []
  form.headers = []
  form.oauth = false
  form.oauthClientId = ''
  formError.value = ''
}

function openCreate(): void {
  if (servers.value.length >= MAX_AI_MCP_SERVERS) {
    toast.error(t('settings.ai.mcp.limitReached'))
    return
  }
  editingId.value = ''
  resetForm()
  editorOpen.value = true
}

function openEdit(server: AIMcpServer): void {
  editingId.value = server.id
  form.name = server.name
  form.transport = server.transport === 'http' ? 'http' : 'stdio'
  form.command = server.command ?? ''
  form.argsText = (server.args ?? []).join('\n')
  form.url = server.url ?? ''
  form.enabled = server.enabled
  form.env = rowsFromMap(server.env)
  form.headers = rowsFromMap(server.headers)
  form.oauth = server.oauth === true
  form.oauthClientId = server.oauthClientId ?? ''
  formError.value = ''
  editorOpen.value = true
}

function buildFormInput(): AIMcpServer {
  const base: AIMcpServer = {
    id: editingId.value,
    name: form.name.trim(),
    transport: form.transport,
    enabled: form.enabled,
  }
  if (form.transport === 'stdio') {
    return {
      ...base,
      command: form.command.trim(),
      args: form.argsText
        .split(/\r?\n/)
        .map((arg) => arg.trim())
        .filter(Boolean),
      env: mapFromRows(form.env),
    }
  }
  return {
    ...base,
    url: form.url.trim(),
    headers: mapFromRows(form.headers),
    oauth: form.oauth,
    ...(form.oauth ? { oauthClientId: form.oauthClientId.trim() } : {}),
  }
}

function replaceServer(saved: AIMcpServer): void {
  const index = servers.value.findIndex((entry) => entry.id === saved.id)
  if (index >= 0) {
    servers.value.splice(index, 1, saved)
  } else {
    servers.value.push(saved)
  }
}

async function refreshOAuthStatus(server: AIMcpServer): Promise<void> {
  if (!server.oauth || server.transport !== 'http') {
    delete oauthStatus.value[server.id]
    return
  }
  try {
    oauthStatus.value[server.id] = (await loadAIMcpOAuthStatus(server.id)).authorized
  } catch {
    oauthStatus.value[server.id] = false
  }
}

async function refreshOAuthStatuses(): Promise<void> {
  await Promise.all(servers.value.map((server) => refreshOAuthStatus(server)))
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    servers.value = await loadAIMcpServers()
    await refreshOAuthStatuses()
  } catch (loadCause) {
    loadError.value = describeError(loadCause, 'settings.ai.mcp.errorLoad')
  } finally {
    loading.value = false
  }
  try {
    external.value = await loadAIExternalAgentAccess()
  } catch {
    external.value = null
  }
  try {
    policies.value = await loadAIMcpToolPolicies()
  } catch {
    policies.value = []
  }
}

async function submit(): Promise<void> {
  if (saving.value) return
  saving.value = true
  formError.value = ''
  try {
    const saved = await saveAIMcpServer(buildFormInput())
    replaceServer(saved)
    if (saved.oauth) void refreshOAuthStatus(saved)
    editorOpen.value = false
    toast.success(t(editingId.value ? 'settings.ai.mcp.updated' : 'settings.ai.mcp.saved'))
  } catch (saveCause) {
    formError.value = describeError(saveCause, 'settings.ai.mcp.errorSave')
  } finally {
    saving.value = false
  }
}

async function testForm(): Promise<void> {
  if (testingForm.value || saving.value) return
  testingForm.value = true
  formError.value = ''
  try {
    const result = await testAIMcpServer(buildFormInput())
    toast.success(t('settings.ai.mcp.testOk', { count: result.tools?.length ?? 0 }))
  } catch (testCause) {
    formError.value = describeError(testCause, 'settings.ai.mcp.testFailed')
  } finally {
    testingForm.value = false
  }
}

async function testServer(server: AIMcpServer): Promise<void> {
  if (rowBusy.value) return
  rowBusy.value = `${server.id}:test`
  try {
    const result = await testAIMcpServer(server)
    toast.success(t('settings.ai.mcp.testOk', { count: result.tools?.length ?? 0 }))
  } catch (testCause) {
    toast.error(describeError(testCause, 'settings.ai.mcp.testFailed'))
  } finally {
    rowBusy.value = ''
  }
}

async function updateToolPolicy(serverId: string, tool: AIMcpToolInfo, policy: string): Promise<void> {
  if (!serverId || !tool.name || policyBusy.value) return
  policyBusy.value = toolPolicyKey(serverId, tool.name)
  try {
    policies.value = await setAIMcpToolPolicy(serverId, tool.name, policy)
    toast.success(t('settings.ai.mcp.toolPolicySaved', { tool: tool.name }))
  } catch (policyCause) {
    toast.error(describeError(policyCause, 'settings.ai.mcp.toolPolicyError'))
  } finally {
    policyBusy.value = ''
  }
}

async function discover(server: AIMcpServer): Promise<void> {
  if (rowBusy.value) return
  rowBusy.value = `${server.id}:discover`
  try {
    const result = await loadAIMcpServerTools(server.id)
    toolsServerId.value = server.id
    toolsServerName.value = result.serverName || server.name
    toolsProtocol.value = result.protocolVersion ?? ''
    tools.value = result.tools ?? []
    toolsOpen.value = true
  } catch (discoverCause) {
    toast.error(describeError(discoverCause, 'settings.ai.mcp.errorDiscover'))
  } finally {
    rowBusy.value = ''
  }
}

async function toggleEnabled(server: AIMcpServer, enabled: boolean): Promise<void> {
  if (rowBusy.value) return
  rowBusy.value = `${server.id}:toggle`
  try {
    const saved = await saveAIMcpServer({ ...server, enabled })
    replaceServer(saved)
  } catch (toggleCause) {
    toast.error(describeError(toggleCause, 'settings.ai.mcp.errorSave'))
  } finally {
    rowBusy.value = ''
  }
}

async function confirmDelete(server: AIMcpServer): Promise<void> {
  if (rowBusy.value) return
  rowBusy.value = `${server.id}:delete`
  try {
    await deleteAIMcpServer(server.id)
    servers.value = servers.value.filter((entry) => entry.id !== server.id)
    delete oauthStatus.value[server.id]
    deletingId.value = ''
    toast.success(t('settings.ai.mcp.deleted'))
  } catch (deleteCause) {
    toast.error(describeError(deleteCause, 'settings.ai.mcp.errorDelete'))
  } finally {
    rowBusy.value = ''
  }
}

async function beginOAuth(server: AIMcpServer): Promise<void> {
  if (oauthStarting.value || rowBusy.value) return
  oauthServerId.value = server.id
  oauthServerName.value = server.name
  oauthAuthUrl.value = ''
  oauthCallback.value = ''
  oauthError.value = ''
  oauthOpen.value = true
  oauthStarting.value = true
  try {
    const started = await startAIMcpOAuth(server.id)
    oauthAuthUrl.value = started.authUrl
    await openExternalUrl(started.authUrl)
  } catch (startCause) {
    oauthError.value = describeError(startCause, 'settings.ai.mcp.oauth.startFailed')
  } finally {
    oauthStarting.value = false
  }
}

async function reopenOAuthPage(): Promise<void> {
  if (oauthAuthUrl.value) await openExternalUrl(oauthAuthUrl.value)
}

async function completeOAuth(): Promise<void> {
  if (oauthStarting.value || oauthCompleting.value || !oauthServerId.value) return
  const callback = oauthCallback.value.trim()
  if (!callback) {
    oauthError.value = t('settings.ai.mcp.oauth.callbackRequired')
    return
  }
  oauthCompleting.value = true
  oauthError.value = ''
  try {
    const status = await completeAIMcpOAuth(oauthServerId.value, callback)
    oauthStatus.value[oauthServerId.value] = status.authorized
    oauthOpen.value = false
    toast.success(t('settings.ai.mcp.oauth.authorizedToast'))
  } catch (completeCause) {
    oauthError.value = describeError(completeCause, 'settings.ai.mcp.oauth.completeFailed')
  } finally {
    oauthCompleting.value = false
  }
}

async function disconnectOAuth(server: AIMcpServer): Promise<void> {
  if (rowBusy.value) return
  rowBusy.value = `${server.id}:oauth`
  try {
    await disconnectAIMcpOAuth(server.id)
    oauthStatus.value[server.id] = false
    toast.success(t('settings.ai.mcp.oauth.disconnectedToast'))
  } catch (disconnectCause) {
    toast.error(describeError(disconnectCause, 'settings.ai.mcp.oauth.disconnectFailed'))
  } finally {
    rowBusy.value = ''
  }
}

async function copyExternal(key: string, value: string): Promise<void> {
  try {
    await writeClipboardText(value)
    copiedKey.value = key
    toast.success(t('settings.ai.mcp.copied'))
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 1500)
  } catch {
    toast.error(t('settings.ai.mcp.copyFailed'))
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="flex flex-col gap-4" data-ai-mcp-settings>
    <QtermSettingsSectionHeader
      class="settings-subsection-header flex-cb mt-2 gap-3"
      :label="t('settings.ai.mcp.title')"
      :description="t('settings.ai.mcp.description')"
    >
      <template #actions>
        <div class="flex items-center gap-2">
          <QtermButton size="sm" class="text-xs" type="button" :disabled="loading" data-ai-mcp-add @click="openCreate">
            <Plus :size="14" />{{ t('settings.ai.mcp.add') }}
          </QtermButton>
          <RefreshIconButton
            :label="t('settings.ai.mcp.refresh')"
            :spinning="loading"
            :disabled="loading"
            data-ai-mcp-refresh
            @click="load"
          />
        </div>
      </template>
    </QtermSettingsSectionHeader>

    <div
      class="settings-card flex flex-col gap-2 rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-mcp-list
    >
      <p class="m-0 text-xs text-qt-muted" data-ai-mcp-hint>{{ t('settings.ai.mcp.hint') }}</p>

      <QtermFormMessage v-if="loadError" variant="error">{{ loadError }}</QtermFormMessage>

      <p v-if="loading" class="m-0 text-xs text-qt-muted">{{ t('settings.ai.mcp.loading') }}</p>
      <QtermEmptyState
        v-else-if="servers.length === 0"
        variant="outlined"
        :icon="Server"
        :title="t('settings.ai.mcp.emptyTitle')"
        :description="t('settings.ai.mcp.empty')"
        data-ai-mcp-empty
      >
        <QtermButton size="sm" type="button" class="mt-1 text-xs" data-ai-mcp-empty-add @click="openCreate">
          <Plus :size="14" />{{ t('settings.ai.mcp.add') }}
        </QtermButton>
      </QtermEmptyState>

      <div v-else class="flex flex-col gap-2" data-ai-mcp-servers>
        <div
          v-for="server in servers"
          :key="server.id"
          class="flex-cb gap-3 rounded-md border border-qt-border px-3 py-2.5"
          data-ai-mcp-server-row
          :data-ai-mcp-server-id="server.id"
        >
          <div class="flex min-w-0 flex-1 flex-col gap-1">
            <div class="flex min-w-0 items-center gap-2">
              <span class="min-w-0 truncate text-xs font-medium text-qt-text" data-ai-mcp-server-name>
                {{ server.name }}
              </span>
              <span
                class="shrink-0 rounded-full border border-solid border-qt-border px-1.5 py-0.5 text-[10px] uppercase text-qt-muted"
                data-ai-mcp-server-transport
              >
                {{ server.transport === 'http' ? 'HTTP' : 'stdio' }}
              </span>
              <span
                v-if="!server.enabled"
                class="shrink-0 rounded-full border border-solid border-qt-border px-1.5 py-0.5 text-[10px] text-qt-muted"
                data-ai-mcp-server-disabled
              >
                {{ t('settings.ai.mcp.disabledBadge') }}
              </span>
            </div>
            <code class="min-w-0 truncate font-mono text-[11px] text-qt-muted" data-ai-mcp-server-summary>
              {{ serverSummary(server) }}
            </code>
            <div
              v-if="server.oauth && server.transport === 'http'"
              class="mt-0.5 flex flex-wrap items-center gap-1.5"
              data-ai-mcp-oauth-row
            >
              <span
                class="shrink-0 rounded-full border border-solid px-1.5 py-0.5 text-[10px]"
                :class="
                  oauthStatus[server.id] ? 'border-qt-accent/40 text-qt-accent' : 'border-qt-border text-qt-muted'
                "
                data-ai-mcp-oauth-state
                :data-authorized="oauthStatus[server.id] ? 'true' : 'false'"
              >
                {{
                  oauthStatus[server.id]
                    ? t('settings.ai.mcp.oauth.authorized')
                    : t('settings.ai.mcp.oauth.unauthorized')
                }}
              </span>
              <QtermButton
                size="xs"
                variant="outline"
                type="button"
                class="h-6! min-h-6! text-[11px]"
                :disabled="rowBusy !== ''"
                data-ai-mcp-oauth-connect
                @click="beginOAuth(server)"
              >
                {{
                  oauthStatus[server.id] ? t('settings.ai.mcp.oauth.reauthorize') : t('settings.ai.mcp.oauth.authorize')
                }}
              </QtermButton>
              <QtermButton
                v-if="oauthStatus[server.id]"
                size="xs"
                variant="ghost"
                type="button"
                class="h-6! min-h-6! text-[11px]"
                :disabled="rowBusy !== ''"
                data-ai-mcp-oauth-disconnect
                @click="disconnectOAuth(server)"
              >
                {{ t('settings.ai.mcp.oauth.disconnect') }}
              </QtermButton>
            </div>
          </div>

          <div v-if="deletingId === server.id" class="flex shrink-0 items-center gap-2" data-ai-mcp-delete-confirm-row>
            <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.deleteConfirm') }}</span>
            <QtermButton
              size="sm"
              variant="outline"
              type="button"
              class="h-7! min-h-7! text-xs"
              :disabled="rowBusy === `${server.id}:delete`"
              data-ai-mcp-delete-cancel
              @click="deletingId = ''"
            >
              {{ t('settings.ai.mcp.cancel') }}
            </QtermButton>
            <QtermButton
              size="sm"
              type="button"
              class="h-7! min-h-7! text-xs"
              :disabled="rowBusy === `${server.id}:delete`"
              data-ai-mcp-delete-confirm
              @click="confirmDelete(server)"
            >
              {{ t('settings.ai.mcp.delete') }}
            </QtermButton>
          </div>
          <div v-else class="flex shrink-0 items-center gap-2">
            <QtermSwitch
              :model-value="server.enabled"
              :aria-label="t('settings.ai.mcp.enabled')"
              :disabled="rowBusy === `${server.id}:toggle`"
              data-ai-mcp-enabled
              @update:model-value="(value) => toggleEnabled(server, value === true)"
            />
            <span class="inline-flex items-center">
              <IconButton
                :label="t('settings.ai.mcp.test')"
                size="icon-sm"
                :disabled="rowBusy !== ''"
                data-ai-mcp-test
                @click="testServer(server)"
              >
                <Play :size="14" />
              </IconButton>
              <IconButton
                :label="t('settings.ai.mcp.discover')"
                size="icon-sm"
                :disabled="rowBusy !== ''"
                data-ai-mcp-discover
                @click="discover(server)"
              >
                <Wrench :size="14" />
              </IconButton>
              <IconButton
                :label="t('settings.ai.mcp.edit')"
                size="icon-sm"
                :disabled="rowBusy !== ''"
                data-ai-mcp-edit
                @click="openEdit(server)"
              >
                <Pencil :size="14" />
              </IconButton>
              <IconButton
                :label="t('settings.ai.mcp.delete')"
                size="icon-sm"
                danger
                :disabled="rowBusy !== ''"
                data-ai-mcp-remove
                @click="deletingId = server.id"
              >
                <Trash2 :size="14" />
              </IconButton>
            </span>
          </div>
        </div>
      </div>
    </div>

    <template v-if="externalPrompt">
      <QtermSettingsSectionHeader
        class="settings-subsection-header mt-2"
        :label="t('settings.ai.mcp.externalTitle')"
        :description="t('settings.ai.mcp.externalDescription')"
      />
      <div
        class="settings-card rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
        data-ai-mcp-external
      >
        <div class="flex min-w-0 items-start gap-2" data-ai-mcp-external-item="prompt">
          <pre
            class="m-0 min-w-0 flex-1 font-mono text-[11px] leading-5 whitespace-pre-wrap break-words text-qt-text"
            data-ai-mcp-external-value
            >{{ externalPrompt }}</pre>
          <IconButton
            size="icon-sm"
            class="shrink-0"
            :label="copiedKey === 'prompt' ? t('settings.ai.mcp.copied') : t('settings.ai.mcp.copy')"
            data-ai-mcp-copy="prompt"
            @click="copyExternal('prompt', externalPrompt)"
          >
            <Check v-if="copiedKey === 'prompt'" :size="14" />
            <Copy v-else :size="14" />
          </IconButton>
        </div>
      </div>
    </template>

    <QtermDialog v-model:open="editorOpen">
      <QtermDialogContent data-ai-mcp-dialog>
        <QtermDialogHeader
          :title="editingId ? t('settings.ai.mcp.editTitle') : t('settings.ai.mcp.createTitle')"
          :description="t('settings.ai.mcp.dialogHint')"
          @close="editorOpen = false"
        />
        <form class="dialog-body flex flex-col gap-3" @submit.prevent="submit">
          <QtermFormMessage v-if="formError" variant="error" data-ai-mcp-form-error>
            {{ formError }}
          </QtermFormMessage>

          <label class="flex flex-col gap-1 text-xs">
            <span class="text-qt-muted">{{ t('settings.ai.mcp.name') }}</span>
            <QtermInput
              v-model="form.name"
              name="mcp-name"
              :placeholder="t('settings.ai.mcp.namePlaceholder')"
              data-ai-mcp-form-name
            />
          </label>

          <div class="flex flex-col gap-1 text-xs">
            <span class="text-qt-muted">{{ t('settings.ai.mcp.transport') }}</span>
            <SegmentedTabs
              :model-value="form.transport"
              :options="transportOptions"
              :label="t('settings.ai.mcp.transport')"
              data-ai-mcp-form-transport
              @update:model-value="(value) => (form.transport = value as McpTransport)"
            />
          </div>

          <template v-if="form.transport === 'stdio'">
            <label class="flex flex-col gap-1 text-xs">
              <span class="text-qt-muted">{{ t('settings.ai.mcp.command') }}</span>
              <QtermInput
                v-model="form.command"
                name="mcp-command"
                :placeholder="t('settings.ai.mcp.commandPlaceholder')"
                data-ai-mcp-form-command
              />
            </label>
            <label class="flex flex-col gap-1 text-xs">
              <span class="text-qt-muted">{{ t('settings.ai.mcp.args') }}</span>
              <QtermTextarea
                v-model="form.argsText"
                name="mcp-args"
                :rows="3"
                :placeholder="t('settings.ai.mcp.argsPlaceholder')"
                data-ai-mcp-form-args
              />
              <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.argsHelp') }}</span>
            </label>
            <div class="flex flex-col gap-1 text-xs">
              <div class="flex-cb">
                <span class="text-qt-muted">{{ t('settings.ai.mcp.env') }}</span>
                <QtermButton
                  size="xs"
                  variant="outline"
                  type="button"
                  class="h-6! min-h-6! text-xs"
                  data-ai-mcp-env-add
                  @click="form.env.push(emptyRow())"
                >
                  <Plus :size="12" />{{ t('settings.ai.mcp.addRow') }}
                </QtermButton>
              </div>
              <div
                v-for="(row, index) in form.env"
                :key="`env-${index}`"
                class="flex items-center gap-1.5"
                data-ai-mcp-env-row
              >
                <QtermInput
                  v-model="row.key"
                  :placeholder="t('settings.ai.mcp.envKey')"
                  :aria-label="t('settings.ai.mcp.envKey')"
                  data-ai-mcp-env-key
                />
                <QtermInput
                  v-model="row.value"
                  :placeholder="t('settings.ai.mcp.envValue')"
                  :aria-label="t('settings.ai.mcp.envValue')"
                  data-ai-mcp-env-value
                />
                <IconButton
                  :label="t('settings.ai.mcp.removeRow')"
                  size="icon-sm"
                  data-ai-mcp-env-remove
                  @click="form.env.splice(index, 1)"
                >
                  <X :size="14" />
                </IconButton>
              </div>
              <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.envHelp') }}</span>
            </div>
          </template>

          <template v-else>
            <label class="flex flex-col gap-1 text-xs">
              <span class="text-qt-muted">{{ t('settings.ai.mcp.url') }}</span>
              <QtermInput
                v-model="form.url"
                name="mcp-url"
                :placeholder="t('settings.ai.mcp.urlPlaceholder')"
                data-ai-mcp-form-url
              />
            </label>
            <div class="flex-cb gap-3 rounded-md border border-qt-border px-2.5 py-2">
              <div class="flex min-w-0 flex-col gap-0.5">
                <span class="text-xs text-qt-text">{{ t('settings.ai.mcp.oauth.formLabel') }}</span>
                <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.oauth.formHelp') }}</span>
              </div>
              <QtermSwitch
                :model-value="form.oauth"
                :aria-label="t('settings.ai.mcp.oauth.formLabel')"
                data-ai-mcp-form-oauth
                @update:model-value="(value) => (form.oauth = value === true)"
              />
            </div>
            <template v-if="form.oauth">
              <label class="flex flex-col gap-1 text-xs">
                <span class="text-qt-muted">{{ t('settings.ai.mcp.oauth.clientIdLabel') }}</span>
                <QtermInput
                  v-model="form.oauthClientId"
                  name="mcp-oauth-client-id"
                  :placeholder="t('settings.ai.mcp.oauth.clientIdPlaceholder')"
                  data-ai-mcp-form-oauth-client-id
                />
                <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.oauth.clientIdHelp') }}</span>
              </label>
              <p class="m-0 text-xs text-qt-muted" data-ai-mcp-form-oauth-hint>
                {{ t('settings.ai.mcp.oauth.saveFirstHint') }}
              </p>
            </template>
            <div class="flex flex-col gap-1 text-xs">
              <div class="flex-cb">
                <span class="text-qt-muted">{{ t('settings.ai.mcp.headers') }}</span>
                <QtermButton
                  size="xs"
                  variant="outline"
                  type="button"
                  class="h-6! min-h-6! text-xs"
                  data-ai-mcp-header-add
                  @click="form.headers.push(emptyRow())"
                >
                  <Plus :size="12" />{{ t('settings.ai.mcp.addRow') }}
                </QtermButton>
              </div>
              <div
                v-for="(row, index) in form.headers"
                :key="`header-${index}`"
                class="flex items-center gap-1.5"
                data-ai-mcp-header-row
              >
                <QtermInput
                  v-model="row.key"
                  :placeholder="t('settings.ai.mcp.headerKey')"
                  :aria-label="t('settings.ai.mcp.headerKey')"
                  data-ai-mcp-header-key
                />
                <QtermInput
                  v-model="row.value"
                  :placeholder="t('settings.ai.mcp.headerValue')"
                  :aria-label="t('settings.ai.mcp.headerValue')"
                  data-ai-mcp-header-value
                />
                <IconButton
                  :label="t('settings.ai.mcp.removeRow')"
                  size="icon-sm"
                  data-ai-mcp-header-remove
                  @click="form.headers.splice(index, 1)"
                >
                  <X :size="14" />
                </IconButton>
              </div>
              <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.headersHelp') }}</span>
            </div>
          </template>

          <div class="flex-cb gap-3 rounded-md border border-qt-border px-2.5 py-2">
            <div class="flex min-w-0 flex-col gap-0.5">
              <span class="text-xs text-qt-text">{{ t('settings.ai.mcp.enabled') }}</span>
              <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.enabledHelp') }}</span>
            </div>
            <QtermSwitch
              :model-value="form.enabled"
              :aria-label="t('settings.ai.mcp.enabled')"
              data-ai-mcp-form-enabled
              @update:model-value="(value) => (form.enabled = value === true)"
            />
          </div>
        </form>
        <QtermDialogFooter>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="saving || testingForm"
            data-ai-mcp-form-test
            @click="testForm"
          >
            {{ testingForm ? t('settings.ai.mcp.testing') : t('settings.ai.mcp.test') }}
          </QtermButton>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="saving"
            data-ai-mcp-form-cancel
            @click="editorOpen = false"
          >
            {{ t('settings.ai.mcp.cancel') }}
          </QtermButton>
          <QtermButton
            type="button"
            size="sm"
            class="text-xs"
            :disabled="saving || testingForm"
            data-ai-mcp-form-save
            @click="submit"
          >
            {{ saving ? t('settings.ai.mcp.saving') : t('settings.ai.mcp.save') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog v-model:open="oauthOpen">
      <QtermDialogContent data-ai-mcp-oauth-dialog>
        <QtermDialogHeader
          :title="t('settings.ai.mcp.oauth.title')"
          :description="t('settings.ai.mcp.oauth.description', { server: oauthServerName })"
          @close="oauthOpen = false"
        />
        <div class="dialog-body flex flex-col gap-3">
          <QtermFormMessage v-if="oauthError" variant="error" data-ai-mcp-oauth-error>
            {{ oauthError }}
          </QtermFormMessage>
          <p class="m-0 text-xs text-qt-muted" data-ai-mcp-oauth-hint>
            {{ t('settings.ai.mcp.oauth.stepHint') }}
          </p>
          <p v-if="oauthStarting" class="m-0 text-xs text-qt-muted" data-ai-mcp-oauth-starting>
            {{ t('settings.ai.mcp.oauth.starting') }}
          </p>
          <template v-if="oauthAuthUrl">
            <div class="flex flex-col gap-1 text-xs">
              <span class="text-qt-muted">{{ t('settings.ai.mcp.oauth.urlLabel') }}</span>
              <code
                class="max-h-24 overflow-auto rounded-md border border-solid border-qt-border bg-qt-surface/40 px-2 py-1.5 font-mono text-[11px] break-all whitespace-pre-wrap text-qt-text select-all"
                data-qt-thin-scrollbar
                data-ai-mcp-oauth-url
                >{{ oauthAuthUrl }}</code
              >
              <div>
                <QtermButton
                  size="xs"
                  variant="outline"
                  type="button"
                  class="h-6! min-h-6! text-xs"
                  data-ai-mcp-oauth-open
                  @click="reopenOAuthPage"
                >
                  {{ t('settings.ai.mcp.oauth.openAgain') }}
                </QtermButton>
              </div>
            </div>
            <label class="flex flex-col gap-1 text-xs">
              <span class="text-qt-muted">{{ t('settings.ai.mcp.oauth.callbackLabel') }}</span>
              <QtermTextarea
                v-model="oauthCallback"
                name="mcp-oauth-callback"
                :rows="3"
                :placeholder="t('settings.ai.mcp.oauth.callbackPlaceholder')"
                data-ai-mcp-oauth-callback
              />
              <span class="text-xs text-qt-muted">{{ t('settings.ai.mcp.oauth.callbackHelp') }}</span>
            </label>
          </template>
        </div>
        <QtermDialogFooter>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            class="text-xs"
            data-ai-mcp-oauth-cancel
            @click="oauthOpen = false"
          >
            {{ t('settings.ai.mcp.cancel') }}
          </QtermButton>
          <QtermButton
            type="button"
            size="sm"
            class="text-xs"
            :disabled="oauthStarting || oauthCompleting || !oauthAuthUrl"
            data-ai-mcp-oauth-complete
            @click="completeOAuth"
          >
            {{ oauthCompleting ? t('settings.ai.mcp.oauth.completing') : t('settings.ai.mcp.oauth.complete') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog v-model:open="toolsOpen">
      <QtermDialogContent data-ai-mcp-tools-dialog>
        <QtermDialogHeader
          :title="t('settings.ai.mcp.toolsTitle')"
          :description="toolsDescription"
          @close="toolsOpen = false"
        />
        <div class="dialog-body">
          <ScrollArea type="hover" :scroll-hide-delay="600" class="h-64" data-ai-mcp-tools-scroll>
            <div class="flex flex-col gap-2" data-ai-mcp-tools-list>
              <QtermEmptyState
                v-if="tools.length === 0"
                :icon="Wrench"
                :title="t('settings.ai.mcp.toolsEmpty')"
                data-ai-mcp-tools-empty
              />
              <div
                v-for="tool in tools"
                :key="tool.name"
                class="rounded-md border border-qt-border px-3 py-2"
                data-ai-mcp-tool-row
                :data-ai-mcp-tool-name="tool.name"
              >
                <div class="flex min-w-0 items-center gap-2">
                  <code class="min-w-0 truncate font-mono text-xs text-qt-text">{{ tool.name }}</code>
                  <span
                    v-if="tool.readOnly"
                    class="shrink-0 rounded-full border border-solid border-qt-border px-1.5 py-0.5 text-[10px] text-qt-muted"
                  >
                    {{ t('settings.ai.mcp.toolReadOnly') }}
                  </span>
                  <span
                    v-if="tool.destructive"
                    class="shrink-0 rounded-full border border-solid border-qt-border px-1.5 py-0.5 text-[10px] text-qt-muted"
                  >
                    {{ t('settings.ai.mcp.toolDestructive') }}
                  </span>
                </div>
                <p class="m-0 mt-1 text-xs text-qt-muted" data-ai-mcp-tool-description>
                  {{ tool.description || t('settings.ai.mcp.toolNoDescription') }}
                </p>
                <div class="mt-2 flex flex-wrap items-center justify-between gap-2" data-ai-mcp-tool-policy-row>
                  <span class="text-[11px] text-qt-muted" data-ai-mcp-tool-policy-hint>
                    {{ t('settings.ai.mcp.toolPolicyHint') }}
                  </span>
                  <SegmentedTabs
                    :model-value="toolPolicy(toolsServerId, tool.name)"
                    :options="policyOptions(policyBusy === toolPolicyKey(toolsServerId, tool.name))"
                    :label="t('settings.ai.mcp.toolPolicyLabel', { tool: tool.name })"
                    :data-ai-mcp-tool-policy="tool.name"
                    @update:model-value="(value) => updateToolPolicy(toolsServerId, tool, value)"
                  />
                </div>
              </div>
            </div>
          </ScrollArea>
        </div>
        <QtermDialogFooter>
          <QtermButton type="button" size="sm" variant="outline" class="text-xs" @click="toolsOpen = false">
            {{ t('settings.ai.mcp.close') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </div>
</template>

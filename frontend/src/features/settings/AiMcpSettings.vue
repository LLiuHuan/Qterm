<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { Check, Copy, Pencil, Play, Plus, RefreshCw, Server, Trash2, Wrench, X } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermEmptyState,
  QtermFormMessage,
  QtermInput,
  QtermSettingsSectionHeader,
  QtermSwitch,
  QtermTextarea,
  SegmentedTabs,
} from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import {
  MAX_AI_MCP_SERVERS,
  deleteAIMcpServer,
  loadAIExternalAgentAccess,
  loadAIMcpServerTools,
  loadAIMcpServers,
  saveAIMcpServer,
  testAIMcpServer,
  type AIExternalAgentAccess,
  type AIMcpServer,
  type AIMcpToolInfo,
} from '../../services/aiMcp'
import { writeClipboardText } from '../../services/clipboard'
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
})

const testingForm = ref(false)
const toolsOpen = ref(false)
const toolsServerName = ref('')
const toolsProtocol = ref('')
const tools = ref<AIMcpToolInfo[]>([])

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

const externalItems = computed(() => {
  const value = external.value
  if (!value) return []
  return [
    { key: 'command', label: t('settings.ai.mcp.externalCommand'), value: value.command },
    { key: 'claudeReadWrite', label: t('settings.ai.mcp.externalClaudeReadWrite'), value: value.claudeReadWrite },
    { key: 'claudeReadOnly', label: t('settings.ai.mcp.externalClaudeReadOnly'), value: value.claudeReadOnly },
    { key: 'jsonReadWrite', label: t('settings.ai.mcp.externalJSONReadWrite'), value: value.jsonReadWrite },
    { key: 'jsonReadOnly', label: t('settings.ai.mcp.externalJSONReadOnly'), value: value.jsonReadOnly },
  ]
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

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    servers.value = await loadAIMcpServers()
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
}

async function submit(): Promise<void> {
  if (saving.value) return
  saving.value = true
  formError.value = ''
  try {
    const saved = await saveAIMcpServer(buildFormInput())
    replaceServer(saved)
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

async function discover(server: AIMcpServer): Promise<void> {
  if (rowBusy.value) return
  rowBusy.value = `${server.id}:discover`
  try {
    const result = await loadAIMcpServerTools(server.id)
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
    deletingId.value = ''
    toast.success(t('settings.ai.mcp.deleted'))
  } catch (deleteCause) {
    toast.error(describeError(deleteCause, 'settings.ai.mcp.errorDelete'))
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
          <IconButton :label="t('settings.ai.mcp.refresh')" size="icon-sm" :disabled="loading" @click="load">
            <RefreshCw :size="14" />
          </IconButton>
          <QtermButton size="sm" class="text-xs" type="button" :disabled="loading" data-ai-mcp-add @click="openCreate">
            <Plus :size="14" />{{ t('settings.ai.mcp.add') }}
          </QtermButton>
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

    <template v-if="externalItems.length > 0">
      <QtermSettingsSectionHeader
        class="settings-subsection-header mt-2"
        :label="t('settings.ai.mcp.externalTitle')"
        :description="t('settings.ai.mcp.externalDescription')"
      />
      <div
        class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
        data-ai-mcp-external
      >
        <div
          v-for="item in externalItems"
          :key="item.key"
          class="flex min-w-0 flex-col gap-1"
          :data-ai-mcp-external-item="item.key"
        >
          <div class="flex-cb gap-2">
            <span class="text-xs text-qt-muted">{{ item.label }}</span>
            <QtermButton
              size="xs"
              variant="ghost"
              type="button"
              class="h-6! min-h-6! shrink-0 gap-1 px-1.5 text-xs"
              :data-ai-mcp-copy="item.key"
              @click="copyExternal(item.key, item.value)"
            >
              <Check v-if="copiedKey === item.key" :size="12" />
              <Copy v-else :size="12" />
              {{ copiedKey === item.key ? t('settings.ai.mcp.copied') : t('settings.ai.mcp.copy') }}
            </QtermButton>
          </div>
          <pre
            class="m-0 max-h-28 overflow-auto rounded-md border border-solid border-qt-border bg-qt-surface/40 px-2 py-1.5 font-mono text-[11px] whitespace-pre-wrap break-all text-qt-text"
            data-qt-thin-scrollbar
            data-ai-mcp-external-value
            >{{ item.value }}</pre>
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

    <QtermDialog v-model:open="toolsOpen">
      <QtermDialogContent data-ai-mcp-tools-dialog>
        <QtermDialogHeader
          :title="t('settings.ai.mcp.toolsTitle')"
          :description="toolsDescription"
          @close="toolsOpen = false"
        />
        <div class="dialog-body">
          <ScrollArea type="hover" :scroll-hide-delay="600" class="h-64">
            <div class="flex flex-col gap-2 pr-2" data-ai-mcp-tools-list>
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

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Check, Copy, Download, FileText } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermEmptyState,
  QtermFormMessage,
  QtermSettingsSectionHeader,
  RefreshIconButton,
} from '../../components/common'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import { exportAgentAudit, readAgentAudit, type AgentAuditEntry } from '../../services/aiAgent'
import { loadAIMcpServers, type AIMcpServer } from '../../services/aiMcp'
import { writeClipboardText } from '../../services/clipboard'
import { toast } from '../../services/toast'

const { t } = useI18n()

const entries = ref<AgentAuditEntry[]>([])
const servers = ref<AIMcpServer[]>([])
const loading = ref(true)
const exporting = ref(false)
const loadError = ref('')
const copiedKey = ref('')

const serverNames = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {}
  for (const server of servers.value) map[server.id] = server.name
  return map
})

function kindCategory(entry: AgentAuditEntry): 'mcp' | 'command' | 'write' {
  if (entry.kind === 'mcp_call') return 'mcp'

  if (!entry.kind || entry.kind === 'command' || entry.kind === 'execute_command') return 'command'
  return 'write'
}

function kindLabel(entry: AgentAuditEntry): string {
  const category = kindCategory(entry)
  if (category === 'mcp') return t('settings.ai.agentAudit.kindMcpCall')
  if (category === 'command') return t('settings.ai.agentAudit.kindCommand')
  if (entry.kind === 'sftp_write_file' || entry.kind === 'sftp_upload_file' || entry.kind === 'sftp_download_file') {
    return t('settings.ai.agentAudit.kindWrite')
  }
  return entry.kind || t('settings.ai.agentAudit.kindOther')
}

function targetText(entry: AgentAuditEntry): string {
  const category = kindCategory(entry)
  if (category === 'mcp') {
    const name = serverNames.value[entry.serverId ?? ''] ?? entry.serverId ?? ''
    if (entry.tool && name) return `${name} · ${entry.tool}`
    return entry.tool || name || kindLabel(entry)
  }
  if (category === 'command') return entry.command || '—'
  return kindLabel(entry)
}

function decisionLabel(entry: AgentAuditEntry): string {
  switch (entry.decision) {
    case 'auto':
      return t('settings.ai.agentAudit.decisionAuto')
    case 'needs_approval':
      return t('settings.ai.agentAudit.decisionNeedsApproval')
    case 'approved':
      return t('settings.ai.agentAudit.decisionApproved')
    case 'rejected':
      return t('settings.ai.agentAudit.decisionRejected')
    default:
      return ''
  }
}

function stateLabel(entry: AgentAuditEntry): string {
  switch (entry.state) {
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
    case 'waiting_approval':
      return t('shell.aiChat.agent.waiting')
    default:
      return entry.state || ''
  }
}

function policyLabel(entry: AgentAuditEntry): string {
  if (entry.policy === 'deny') return t('settings.ai.mcp.toolPolicyDeny')
  if (entry.policy === 'allow') return t('settings.ai.mcp.toolPolicyAllow')
  return ''
}

function formatTime(value?: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

function entryKey(entry: AgentAuditEntry): string {
  return `${entry.runId}:${entry.stepId}:${entry.startedAt ?? ''}`
}

function auditSummary(entry: AgentAuditEntry): string {
  return [kindLabel(entry), targetText(entry), decisionLabel(entry), stateLabel(entry), formatTime(entry.startedAt)]
    .filter(Boolean)
    .join(' | ')
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [audit, mcpServers] = await Promise.all([
      readAgentAudit(100),
      loadAIMcpServers().catch(() => [] as AIMcpServer[]),
    ])
    entries.value = audit
    servers.value = mcpServers
  } catch (cause) {
    loadError.value = aiErrorMessage(cause, t('settings.ai.agentAudit.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function exportAudit(): Promise<void> {
  if (exporting.value || loading.value) return
  exporting.value = true
  try {
    const exported = await exportAgentAudit()
    if (exported) toast.success(t('settings.ai.agentAudit.exported'))
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('settings.ai.agentAudit.exportFailed')))
  } finally {
    exporting.value = false
  }
}

async function copyEntry(entry: AgentAuditEntry): Promise<void> {
  const key = entryKey(entry)
  try {
    await writeClipboardText(auditSummary(entry))
    copiedKey.value = key
    toast.success(t('settings.ai.agentAudit.copied'))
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
  <div class="flex flex-col gap-4" data-ai-agent-audit-settings>
    <QtermSettingsSectionHeader
      class="settings-subsection-header flex-cb mt-2 gap-3"
      :label="t('settings.ai.agentAudit.title')"
      :description="t('settings.ai.agentAudit.description')"
    >
      <template #actions>
        <div class="flex items-center gap-2">
          <QtermButton
            type="button"
            size="sm"
            variant="outline"
            class="text-xs"
            :disabled="exporting || loading"
            data-ai-agent-audit-export
            @click="exportAudit"
          >
            <Download :size="14" />
            {{ exporting ? t('settings.ai.agentAudit.exporting') : t('settings.ai.agentAudit.export') }}
          </QtermButton>
          <RefreshIconButton
            :label="t('settings.ai.mcp.refresh')"
            :spinning="loading"
            :disabled="loading || exporting"
            data-ai-agent-audit-refresh
            @click="load"
          />
        </div>
      </template>
    </QtermSettingsSectionHeader>

    <div
      class="settings-card flex flex-col gap-2 rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-agent-audit-list
    >
      <div class="flex-cb gap-2">
        <p class="m-0 text-xs text-qt-muted" data-ai-agent-audit-hint>{{ t('settings.ai.agentAudit.hint') }}</p>
        <span v-if="entries.length" class="shrink-0 text-[11px] text-qt-muted" data-ai-agent-audit-count>
          {{ t('settings.ai.agentAudit.count', { count: entries.length }) }}
        </span>
      </div>

      <QtermFormMessage v-if="loadError" variant="error">{{ loadError }}</QtermFormMessage>

      <p v-if="loading" class="m-0 py-6 text-center text-xs text-qt-muted" data-ai-agent-audit-loading>
        {{ t('settings.ai.agentAudit.loading') }}
      </p>
      <QtermEmptyState
        v-else-if="entries.length === 0"
        :icon="FileText"
        :title="t('settings.ai.agentAudit.emptyTitle')"
        :description="t('settings.ai.agentAudit.emptyHint')"
        data-ai-agent-audit-empty
      />
      <ScrollArea v-else type="hover" :scroll-hide-delay="600" class="h-72">
        <div class="flex flex-col gap-2 pe-px pb-2" data-ai-agent-audit-rows>
          <div
            v-for="entry in entries"
            :key="entryKey(entry)"
            class="rounded-md border border-qt-border px-3 py-2"
            data-ai-agent-audit-row
            :data-ai-agent-audit-kind="entry.kind || 'command'"
            :data-ai-agent-audit-decision="entry.decision || ''"
          >
            <div class="flex flex-wrap items-center gap-1.5">
              <span
                class="rounded-full border border-solid border-qt-border px-1.5 py-0.5 text-[11px] text-qt-text"
                data-ai-agent-audit-kind-label
              >
                {{ kindLabel(entry) }}
              </span>
              <span
                v-if="entry.decision"
                class="rounded-full border border-solid border-qt-border px-1.5 py-0.5 text-[11px] text-qt-muted"
                data-ai-agent-audit-decision-label
              >
                {{ decisionLabel(entry) }}
              </span>
              <span
                v-if="entry.policy"
                class="rounded-full bg-qt-accent/10 px-1.5 py-0.5 text-[11px] text-qt-accent"
                data-ai-agent-audit-policy
              >
                {{ policyLabel(entry) }}
              </span>
              <span class="text-xs text-qt-muted" data-ai-agent-audit-state>{{ stateLabel(entry) }}</span>
              <span class="ms-auto text-[11px] text-qt-muted" data-ai-agent-audit-time>{{
                formatTime(entry.startedAt)
              }}</span>
              <IconButton
                :label="t('settings.ai.agentAudit.copyLabel')"
                size="icon-sm"
                data-ai-agent-audit-copy
                @click="copyEntry(entry)"
              >
                <Check v-if="copiedKey === entryKey(entry)" :size="13" />
                <Copy v-else :size="13" />
              </IconButton>
            </div>
            <p class="m-0 mt-1 break-words font-mono text-xs leading-5 text-qt-text" data-ai-agent-audit-target>
              {{ targetText(entry) }}
            </p>
          </div>
        </div>
      </ScrollArea>
    </div>
  </div>
</template>

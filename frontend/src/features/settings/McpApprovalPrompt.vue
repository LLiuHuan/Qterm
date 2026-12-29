<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ShieldAlert } from '@lucide/vue'
import { QtermButton } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { useI18n } from '../../locales'
import { decideMcpApproval, getMcpAccessState, type McpPendingApproval } from '../../services/mcpAccess'

const POLL_INTERVAL_MS = 1000

const { t } = useI18n()
const pending = ref<McpPendingApproval[]>([])
const busy = ref(false)
const error = ref('')
const now = ref(Date.now())
let polling = false
let pollTimer: ReturnType<typeof setInterval> | undefined
let clockTimer: ReturnType<typeof setInterval> | undefined

const current = computed<McpPendingApproval | null>(() => pending.value[0] ?? null)
const open = computed(() => current.value !== null)
const secondsLeft = computed<number | null>(() => {
  const expiresAt = current.value ? Date.parse(current.value.expiresAt) : Number.NaN
  if (!Number.isFinite(expiresAt)) return null
  return Math.max(0, Math.ceil((expiresAt - now.value) / 1000))
})

async function refresh(): Promise<void> {
  if (polling || busy.value) return
  polling = true
  try {
    const state = await getMcpAccessState()
    pending.value = state.pending ?? []
    if (pending.value.length === 0) error.value = ''
  } catch {
  } finally {
    polling = false
  }
}

async function decide(approve: boolean): Promise<void> {
  const item = current.value
  if (!item || busy.value) return
  busy.value = true
  error.value = ''
  let failed = false
  try {
    const state = await decideMcpApproval(item.id, approve)
    pending.value = state.pending ?? []
  } catch {
    error.value = t('application.mcp.approvalFailed')
    failed = true
  } finally {
    busy.value = false
  }
  if (failed) await refresh()
}

function tick(): void {
  now.value = Date.now()
}

onMounted(() => {
  void refresh()
  pollTimer = setInterval(() => {
    now.value = Date.now()
    void refresh()
  }, POLL_INTERVAL_MS)
  clockTimer = setInterval(tick, 1000)
})

onBeforeUnmount(() => {
  if (pollTimer !== undefined) clearInterval(pollTimer)
  if (clockTimer !== undefined) clearInterval(clockTimer)
})
</script>

<template>
  <QtermDialog :open="open">
    <QtermDialogContent v-if="current" data-mcp-approval class="max-w-[560px]" :show-close-button="false">
      <QtermDialogHeader
        :title="t('application.mcp.approvalTitle')"
        :description="t('application.mcp.approvalDescription')"
        :show-close="false"
      />
      <div class="dialog-body flex flex-col gap-2.5 text-sm">
        <div class="flex items-center gap-2">
          <ShieldAlert :size="16" class="text-qt-warning" aria-hidden="true" />
          <span class="font-medium">{{ t('application.mcp.approvalSource') }}</span>
        </div>
        <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-xs">
          <dt class="text-qt-muted">{{ t('application.mcp.approvalTool') }}</dt>
          <dd class="m-0 font-mono" data-mcp-approval-tool>{{ current.tool }}</dd>
          <template v-if="current.hostId">
            <dt class="text-qt-muted">{{ t('application.mcp.approvalHost') }}</dt>
            <dd class="m-0 break-all" data-mcp-approval-host>{{ current.hostId }}</dd>
          </template>
          <template v-if="current.sessionId">
            <dt class="text-qt-muted">{{ t('application.mcp.approvalSession') }}</dt>
            <dd class="m-0 break-all" data-mcp-approval-session>{{ current.sessionId }}</dd>
          </template>
        </dl>
        <div v-if="current.target" class="flex flex-col gap-1">
          <span class="text-xs text-qt-muted">{{ t('application.mcp.approvalTarget') }}</span>
          <pre
            data-qt-thin-scrollbar
            class="m-0 max-h-[220px] overflow-auto rounded-md border-d bg-qt-subtle px-3 py-2 font-mono text-xs whitespace-pre-wrap break-words"
            data-mcp-approval-target
            >{{ current.target }}</pre>
        </div>
        <p v-if="secondsLeft !== null" class="m-0 text-xs text-qt-muted" data-mcp-approval-expiry>
          {{ t('application.mcp.approvalExpires', { seconds: secondsLeft }) }}
        </p>
        <p v-if="error" class="m-0 text-xs text-qt-danger" role="alert">{{ error }}</p>
      </div>
      <QtermDialogFooter>
        <QtermButton variant="outline" data-mcp-approval-deny :disabled="busy" @click="decide(false)">
          {{ t('application.mcp.approvalDeny') }}
        </QtermButton>
        <QtermButton data-mcp-approval-approve :disabled="busy" @click="decide(true)">
          {{ t('application.mcp.approvalApprove') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

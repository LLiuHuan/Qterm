<script setup lang="ts">
import { Check, Copy, Hand, RotateCcw, Router, Terminal as TerminalIcon, X } from '@lucide/vue'
import { computed } from 'vue'
import { QtermButton } from '../../components/common'
import { QtermDialogClose } from '../../components/common/dialog'
import HostIcon from '../../components/common/icon/HostIcon.vue'
import { ScrollArea } from '../../components/common/control-primitives'
import { connectionTopologyNodes, withConfiguredHops, type ConnectionTopologyNodeStatus } from './connectionTopology'
import type { TraceStep } from './sessionTrace'

export interface SessionConnectionProgressLabels {
  title: string
  connection: string

  connected: string
  hideLogs: string
  showLogs: string
  needsYou: string
  logHint: string
  copyLogPath: string
  logCopied: string
  close: string
  retry: string
  badgeJump: string
  badgeDirect: string
  elapsed: string
  localNode: string
  targetNode: string
  hop: string
  hopProgress: string
  dismiss: string
  stageActive: Record<string, string>
  stageNames: Record<string, string>
}

const props = defineProps<{
  hostName: string
  connection: string
  elapsed: string
  currentTitle: string
  currentDetail: string
  steps: Array<TraceStep & { title: string }>
  progress: number
  running: boolean
  needsYou: boolean
  failed: boolean
  ready: boolean
  panelOpen: boolean
  logPath: string
  copied: boolean

  jumpHosts: string[]

  hostIcon?: string
  hostProtocol?: string
  labels: SessionConnectionProgressLabels
}>()

const emit = defineEmits<{
  close: []
  retry: []
  copyLog: []
  dismiss: []
  'update:panelOpen': [open: boolean]
}>()

const projectedTopology = computed(() =>
  withConfiguredHops(connectionTopologyNodes(props.steps, { targetReady: props.ready }), props.jumpHosts),
)

const targetConnecting = computed(() => {
  if (props.ready || props.failed) return false
  const target = projectedTopology.value.find((node) => node.hopIndex === 0)

  if (!target || target.status === 'future') return false
  return projectedTopology.value.filter((node) => node.hopIndex > 0).every((node) => node.status === 'ok')
})
const topology = computed(() =>
  withConfiguredHops(
    connectionTopologyNodes(props.steps, { targetReady: props.ready, targetActive: targetConnecting.value }),
    props.jumpHosts,
  ),
)
const jumpHops = computed(() => topology.value.filter((node) => node.hopIndex > 0))

interface ChainNode {
  key: string
  kind: 'local' | 'hop' | 'target'
  label: string
  hopIndex: number
  status: ConnectionTopologyNodeStatus
  durationMs?: number
}

const nodes = computed<ChainNode[]>(() => [
  { key: 'local', kind: 'local', label: props.labels.localNode, hopIndex: -1, status: 'ok' },
  ...topology.value.map((node) => ({
    key: node.key,
    kind: node.hopIndex === 0 ? ('target' as const) : ('hop' as const),
    label:
      node.hopIndex === 0 ? props.hostName : node.label || props.labels.hop.replace('{hop}', String(node.hopIndex)),
    hopIndex: node.hopIndex,
    status: node.status,
    ...(node.durationMs === undefined ? {} : { durationMs: node.durationMs }),
  })),
])

function activeStageOf(hopIndex: number): string | null {
  const step = props.steps.find(
    (candidate) =>
      candidate.hopIndex === hopIndex &&
      (candidate.status === 'failed' || candidate.status === 'waiting' || candidate.status === 'started'),
  )
  return step?.stage ?? null
}

function stageText(stage: string | null): string {
  if (!stage) return ''

  return props.labels.stageNames[stage] ?? props.labels.stageActive[stage] ?? ''
}

interface LinkView {
  key: string
  text: string
  textClass: string
  barClass: string
  width: string
}

const links = computed<Record<string, LinkView>>(() => {
  const map: Record<string, LinkView> = {}
  for (const node of nodes.value) {
    if (node.kind === 'local') continue
    const stage = stageText(activeStageOf(node.hopIndex))
    if (node.status === 'ok') {
      const latency = node.durationMs ?? 0
      map[node.key] = {
        key: node.key,

        text: latency > 0 ? `${latency}ms` : props.labels.connected,
        textClass: 'text-qt-success/80',
        barClass: 'bg-qt-success',
        width: '100%',
      }
      continue
    }
    if (node.status === 'failed') {
      map[node.key] = {
        key: node.key,
        text: stage,
        textClass: 'text-qt-danger',
        barClass: 'bg-qt-danger',
        width: '100%',
      }
      continue
    }
    if (node.status === 'waiting') {
      map[node.key] = {
        key: node.key,
        text: props.labels.needsYou,
        textClass: 'text-qt-warning',
        barClass: 'bg-qt-warning',
        width: '62%',
      }
      continue
    }
    if (node.status === 'active') {
      map[node.key] = {
        key: node.key,
        text: stage,
        textClass: 'text-qt-accent',
        barClass: 'bg-transparent',
        width: '0%',
      }
      continue
    }
    map[node.key] = {
      key: node.key,
      text: '',
      textClass: 'text-qt-muted',
      barClass: 'bg-transparent',
      width: '0%',
    }
  }
  return map
})

function nodeTone(status: ConnectionTopologyNodeStatus, kind: ChainNode['kind']): string {
  if (kind === 'local') return 'border-qt-border text-qt-muted'
  switch (status) {
    case 'ok':
      return 'border-qt-success/60 text-qt-success'
    case 'failed':
      return 'border-qt-danger/60 text-qt-danger'
    case 'waiting':
      return 'border-qt-warning/60 text-qt-warning'
    case 'active':
      return 'border-qt-accent/60 text-qt-accent'
    default:
      return 'border-qt-border text-qt-muted'
  }
}

const badge = computed(() =>
  jumpHops.value.length > 0
    ? props.labels.badgeJump.replace('{count}', String(jumpHops.value.length))
    : props.labels.badgeDirect,
)

const elapsedLabel = computed(() => (props.elapsed ? props.labels.elapsed.replace('{time}', props.elapsed) : ''))

const hopProgressLabel = computed(() => {
  const jumps = jumpHops.value.length
  if (jumps === 0) return ''

  const total = jumps + 1
  const index = jumpHops.value.findIndex(
    (hop) => hop.status === 'failed' || hop.status === 'waiting' || hop.status === 'active',
  )
  const nodes = topology.value
  const target = nodes[nodes.length - 1]
  const atTarget =
    index < 0 &&
    target !== undefined &&
    target.hopIndex === 0 &&
    target.status !== 'future' &&
    target.status !== 'pending'

  const started = jumpHops.value.some((hop) => hop.status !== 'future')
  const current = index >= 0 ? index + 1 : atTarget ? total : started ? jumps : 1
  return props.labels.hopProgress.replace('{current}', String(current)).replace('{total}', String(total))
})

function clockLabel(at: number): string {
  if (!at) return '--:--:--.---'
  const date = new Date(at)
  const pad = (value: number, size = 2) => String(value).padStart(size, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}.${pad(date.getMilliseconds(), 3)}`
}

function logLineClass(status: TraceStep['status']): string {
  switch (status) {
    case 'ok':
      return 'text-qt-success'
    case 'failed':
      return 'text-qt-danger'
    case 'waiting':
      return 'text-qt-warning'
    default:
      return 'text-qt-text/80'
  }
}

interface LogEntry {
  key: string
  kind: 'group' | 'step'
  label: string
  at: number
  status: TraceStep['status']
  title: string
  detail: string
}

const logEntries = computed<LogEntry[]>(() => {
  const entries: LogEntry[] = []
  const seenHops = new Set<number>()
  for (const step of props.steps) {
    if (step.hopIndex === 0 && jumpHops.value.length > 0 && !seenHops.has(0)) {
      seenHops.add(0)
      entries.push({
        key: 'group-0',
        kind: 'group',
        label: props.labels.targetNode,
        at: step.at,
        status: step.status,
        title: '',
        detail: '',
      })
    }
    if (step.hopIndex > 0 && !seenHops.has(step.hopIndex)) {
      seenHops.add(step.hopIndex)
      const hop = props.labels.hop.replace('{hop}', String(step.hopIndex))
      const name = step.label.trim()
      entries.push({
        key: `group-${step.hopIndex}`,
        kind: 'group',
        label: name ? `${hop} · ${name}` : hop,
        at: step.at,
        status: step.status,
        title: '',
        detail: '',
      })
    }
    entries.push({
      key: step.key,
      kind: 'step',
      label: '',
      at: step.at,
      status: step.status,
      title: step.title,
      detail: step.detail,
    })
  }
  return entries
})

function toggleLogs(): void {
  emit('update:panelOpen', !props.panelOpen)
}
</script>

<template>
  <section
    class="qterm-dialog pointer-events-auto flex max-h-full min-h-0 w-full max-w-[34rem] flex-col overflow-hidden"
    aria-live="polite"
    :aria-label="`${hostName} ${labels.title}`"
    data-session-trace
  >
    <div class="flex min-h-0 flex-auto flex-col">
      <header class="flex shrink-0 items-center gap-3 px-5 pb-1 pt-5">
        <span class="grid size-11 shrink-0 place-items-center rounded-xl bg-qt-subtle text-qt-muted">
          <HostIcon :icon="props.hostIcon ?? ''" :protocol="props.hostProtocol ?? ''" :size="24" />
        </span>
        <div class="min-w-0 flex-1">
          <div class="flex min-w-0 items-center gap-2">
            <p class="truncate text-sm font-semibold text-qt-text">{{ hostName }}</p>
            <span class="shrink-0 rounded-full bg-qt-subtle px-2 py-0.5 font-mono text-xs text-qt-muted">
              {{ badge }}
            </span>
          </div>
          <p class="mt-0.5 truncate font-mono text-xs text-qt-muted">{{ connection }}</p>
        </div>
        <span v-if="elapsedLabel" class="shrink-0 font-mono text-xs tabular-nums text-qt-muted">{{
          elapsedLabel
        }}</span>

        <QtermDialogClose class="-mr-1 shrink-0" :label="labels.dismiss" data-trace-dismiss @click="emit('dismiss')" />
      </header>

      <div class="mx-4 mt-3 rounded-xl bg-qt-subtle/50 px-4 py-4">
        <div class="flex items-center">
          <template v-for="node in nodes" :key="node.key">
            <div v-if="node.kind !== 'local'" class="mx-1.5 flex min-w-0 flex-1 flex-col items-center gap-1.5">
              <span class="max-w-full truncate font-mono text-xs tabular-nums" :class="links[node.key]?.textClass">
                {{ links[node.key]?.text }}
              </span>

              <div class="relative h-0.5 w-full overflow-hidden rounded-full bg-qt-border/60" data-link-bar>
                <div
                  class="h-full rounded-full transition-[width] duration-500 ease-out"
                  :class="links[node.key]?.barClass"
                  :style="{ width: links[node.key]?.width }"
                />

                <span v-if="node.status === 'active'" class="trace-link-pulse" data-link-pulse aria-hidden="true" />
              </div>
            </div>

            <div class="flex w-14 shrink-0 flex-col items-center gap-1.5">
              <span
                v-if="node.kind === 'target' && node.status !== 'ok' && node.status !== 'failed'"
                class="relative grid size-11 place-items-center text-qt-accent"
              >
                <svg class="trace-orbital absolute inset-0 size-full" viewBox="0 0 44 44" aria-hidden="true">
                  <circle
                    v-for="dot in 12"
                    :key="dot"
                    cx="22"
                    cy="4.5"
                    r="1.5"
                    fill="currentColor"
                    :opacity="0.12 + dot * 0.07"
                    :transform="`rotate(${dot * 30} 22 22)`"
                  />
                </svg>
                <span class="grid size-7 place-items-center rounded-full bg-qt-accent/15 font-mono text-xs">
                  &gt;_
                </span>
              </span>
              <span
                v-else
                class="grid size-10 place-items-center rounded-full border bg-qt-panel"
                :class="nodeTone(node.status, node.kind)"
              >
                <img
                  v-if="node.kind === 'local'"
                  src="/qterm-icon.png"
                  alt=""
                  aria-hidden="true"
                  class="size-[22px] object-contain"
                  data-local-logo
                />
                <Check v-else-if="node.status === 'ok'" :size="16" aria-hidden="true" />
                <X v-else-if="node.status === 'failed'" :size="16" aria-hidden="true" />
                <Router v-else-if="node.kind === 'hop'" :size="16" aria-hidden="true" />
                <TerminalIcon v-else :size="16" aria-hidden="true" />
              </span>
              <span
                class="max-w-full truncate text-xs text-qt-muted"
                :class="node.kind === 'local' ? '' : 'font-mono'"
                :title="node.label"
              >
                {{ node.label }}
              </span>
            </div>
          </template>
        </div>
      </div>

      <div class="mx-4 mt-3 flex items-start justify-between gap-3 border-t border-qt-border/60 pt-3">
        <div class="min-w-0 flex-1">
          <p class="flex min-w-0 items-center gap-2 text-sm font-semibold text-qt-text">
            <span class="truncate">{{ currentTitle }}</span>
            <span v-if="running" class="trace-dots shrink-0" aria-hidden="true"><i /><i /><i /></span>
            <span
              v-if="needsYou"
              class="shrink-0 rounded-full bg-qt-warning/15 px-2 py-0.5 text-xs font-semibold text-qt-warning"
            >
              <Hand class="mr-1 inline size-3" aria-hidden="true" />{{ labels.needsYou }}
            </span>
          </p>
          <p v-if="currentDetail" class="mt-1 break-words text-xs leading-5 text-qt-muted">{{ currentDetail }}</p>
        </div>
        <span v-if="hopProgressLabel" class="shrink-0 font-mono text-xs text-qt-accent">{{ hopProgressLabel }}</span>
      </div>

      <div
        v-if="panelOpen"
        class="mx-4 mt-3 flex min-h-0 flex-col overflow-hidden rounded-lg border border-qt-border bg-qt-panel/40"
      >
        <ScrollArea type="hover" :scroll-hide-delay="600" class="h-28 shrink-0">
          <ol class="space-y-1 px-3 py-2">
            <template v-for="entry in logEntries" :key="entry.key">
              <li v-if="entry.kind === 'group'" class="pt-1 font-mono text-xs text-qt-muted/80">
                {{ entry.label }}
              </li>
              <li v-else class="flex items-baseline gap-2 pl-2">
                <span class="shrink-0 font-mono text-xs tabular-nums text-qt-muted/70"
                  >[{{ clockLabel(entry.at) }}]</span
                >
                <span class="min-w-0 break-words font-mono text-xs leading-5" :class="logLineClass(entry.status)">
                  {{ entry.title }}<template v-if="entry.detail"> · {{ entry.detail }}</template>
                </span>
              </li>
            </template>
          </ol>
        </ScrollArea>
        <div class="flex shrink-0 items-center justify-between gap-3 border-t border-qt-border/60 px-3 py-2">
          <span class="min-w-0 truncate text-xs text-qt-muted" :title="logPath">{{ labels.logHint }}</span>
          <QtermButton variant="outline" size="xs" class="shrink-0" data-trace-copy-log @click="emit('copyLog')">
            <Copy :size="12" aria-hidden="true" />
            {{ copied ? labels.logCopied : labels.copyLogPath }}
          </QtermButton>
        </div>
      </div>
    </div>

    <footer class="mt-3 flex shrink-0 items-center justify-between gap-3 px-5 pb-4 pt-1">
      <QtermButton
        variant="ghost"
        size="sm"
        class="text-qt-accent"
        :aria-expanded="panelOpen"
        data-trace-logs-toggle
        @click="toggleLogs"
      >
        <TerminalIcon :size="14" aria-hidden="true" />
        {{ panelOpen ? labels.hideLogs : labels.showLogs }}
      </QtermButton>
      <div class="flex shrink-0 items-center gap-2">
        <QtermButton variant="outline" size="sm" data-trace-close @click="emit('close')">
          {{ labels.close }}
        </QtermButton>
        <QtermButton v-if="failed || ready" size="sm" data-trace-retry @click="emit('retry')">
          <RotateCcw :size="14" aria-hidden="true" />
          {{ labels.retry }}
        </QtermButton>
      </div>
    </footer>
  </section>
</template>

<style scoped>
.trace-dots {
  display: inline-flex;
  align-items: center;
  gap: 0.125rem;
}

.trace-dots i {
  width: 0.1875rem;
  height: 0.1875rem;
  border-radius: 50%;
  background: currentColor;
  animation: trace-dot 1.1s infinite ease-in-out;
}

.trace-dots i:nth-child(2) {
  animation-delay: 0.15s;
}

.trace-dots i:nth-child(3) {
  animation-delay: 0.3s;
}

.trace-orbital {
  animation: trace-orbital 2.4s linear infinite;
  transform-origin: center;
}

@keyframes trace-dot {
  0%,
  80%,
  100% {
    opacity: 0.25;
    transform: translateY(0);
  }
  40% {
    opacity: 1;
    transform: translateY(-0.125rem);
  }
}

.trace-link-pulse {
  position: absolute;
  top: 0;
  bottom: 0;
  left: -55%;
  width: 55%;
  border-radius: 9999px;
  background: linear-gradient(
    90deg,
    transparent 0%,
    color-mix(in srgb, var(--qt-accent) 10%, transparent) 45%,
    color-mix(in srgb, var(--qt-accent) 55%, transparent) 82%,
    var(--qt-accent) 100%
  );
  animation: trace-link-pulse 1.6s linear infinite;
}

@keyframes trace-link-pulse {
  from {
    left: -55%;
  }
  to {
    left: 100%;
  }
}

@keyframes trace-orbital {
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  .trace-dots i,
  .trace-orbital {
    animation: none;
  }

  .trace-link-pulse {
    animation: none;
    opacity: 0;
  }
}
</style>

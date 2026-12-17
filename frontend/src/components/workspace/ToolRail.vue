<script setup lang="ts">
import {
  Activity,
  Braces,
  ClipboardCopy,
  ClipboardPaste,
  FolderOpen,
  History,
  MonitorUp,
  Network,
  ScrollText,
  Palette,
  Gauge,
  Server,
  KeyRound,
  Route,
  Scaling,
  Sparkles,
  Unplug,
  Layers,
} from '@lucide/vue'
import { DockerIcon } from '../../components/common/icon'
import type { Component } from 'vue'
import { computed, ref, watch } from 'vue'
import { VueDraggable } from 'vue-draggable-plus'
import IconButton from '../common/button/IconButton.vue'
import RefreshIconButton from '../common/button/RefreshIconButton.vue'
import type { ToolPanel } from '@/types/qterm.ts'
import { useI18n } from '@/locales'
import { isToolbarItemVisible } from '../../features/settings/toolbarCustomization'
import {
  TOOL_RAIL_BOTTOM_IDS,
  commitToolRailOrder,
  orderToolRailItems,
  type ToolRailSection,
} from '../../features/settings/toolRailOrder'

const props = withDefaults(
  defineProps<{
    activeTool: ToolPanel | null
    canReconnect: boolean
    canDisconnect: boolean

    localSession: boolean

    sshCapable?: boolean

    disabledTools?: readonly ToolPanel[]

    rdpActive?: boolean

    rdpWindowAvailable?: boolean

    rdpWindowLabel?: string

    vncActive?: boolean

    vncFit?: boolean

    rdpCanPaste?: boolean
    rdpCanCopy?: boolean
  }>(),
  {
    rdpActive: false,
    rdpWindowAvailable: true,
    rdpWindowLabel: '',
    rdpCanPaste: true,
    rdpCanCopy: true,
    vncActive: false,
    vncFit: true,
    disabledTools: () => [],
  },
)

const emit = defineEmits<{
  toggleTool: [tool: ToolPanel]
  reconnect: []
  disconnect: []
  rdpPaste: []
  rdpCopy: []
  rdpWindow: []
  rdpReconnect: []
  rdpDisconnect: []
  rdpLog: []
  vncFit: []
  vncPaste: []
}>()
const { t } = useI18n()

const tools = computed<Array<{ id: ToolPanel; label: string; icon: Component; disabled: boolean }>>(() => {
  const disabled = (id: ToolPanel) => props.disabledTools.includes(id)
  const entry = (id: ToolPanel, label: string, icon: Component) => ({ id, label, icon, disabled: disabled(id) })
  const snippetTool = entry('snippets', t('shell.toolRail.snippets'), Braces)

  const aiTool = entry('ai', t('shell.aiChat.title'), Sparkles)
  if (props.localSession) return [snippetTool, aiTool].filter((tool) => isToolbarItemVisible('terminal', tool.id))
  if (props.sshCapable === false)
    return [snippetTool, aiTool].filter((tool) => isToolbarItemVisible('terminal', tool.id))
  return [
    entry('resources', t('shell.toolRail.resources'), Activity),
    snippetTool,
    entry('sftp', t('shell.toolRail.sftp'), FolderOpen),
    entry('docker', t('shell.docker.title'), DockerIcon),
    entry('tmux', t('shell.tmux.title'), Layers),
    entry('tunnels', t('shell.toolRail.tunnels'), Route),
    entry('otp', t('shell.toolRail.otp'), KeyRound),
    entry('processes', t('shell.monitor.tabProcesses'), Gauge),
    entry('netconns', t('shell.monitor.net.title'), Network),

    entry('services', t('shell.services.title'), Server),
    aiTool,

    entry('history', t('shell.toolRail.history'), History),
  ].filter((tool) => isToolbarItemVisible('terminal', tool.id))
})

type RailEntry = { id: ToolPanel; label: string; icon: Component; disabled: boolean }
type BottomEntry = { id: (typeof TOOL_RAIL_BOTTOM_IDS)[number] }

const orderedTools = computed<RailEntry[]>(() => orderToolRailItems(tools.value, 'top'))
const topTools = ref<RailEntry[]>([])
watch(orderedTools, (next) => (topTools.value = [...next]), { immediate: true })

const orderedBottom = computed<BottomEntry[]>(() => {
  const items: BottomEntry[] = props.rdpActive
    ? [{ id: 'rdpReconnect' }, { id: 'rdpDisconnect' }]
    : [
        { id: 'reconnect' },
        { id: 'disconnect' },
        ...(isToolbarItemVisible('terminal', 'themes') ? [{ id: 'themes' as const }] : []),
      ]
  return orderToolRailItems(items, 'bottom')
})
const bottomTools = ref<BottomEntry[]>([])
watch(orderedBottom, (next) => (bottomTools.value = [...next]), { immediate: true })

function bottomLabel(id: BottomEntry['id']): string {
  switch (id) {
    case 'reconnect':
      return t('shell.toolRail.reconnect')
    case 'disconnect':
      return t('shell.toolRail.disconnect')
    case 'themes':
      return t('shell.toolRail.theme')
    case 'rdpReconnect':
      return t('shell.rdp.reconnect')
    case 'rdpDisconnect':
      return t('shell.rdp.disconnect')
  }
}

function bottomDisabled(id: BottomEntry['id']): boolean {
  if (id === 'reconnect') return !props.canReconnect
  if (id === 'disconnect') return !props.canDisconnect
  return false
}

function activateBottom(id: BottomEntry['id']): void {
  switch (id) {
    case 'reconnect':
      emit('reconnect')
      return
    case 'disconnect':
      emit('disconnect')
      return
    case 'themes':
      emit('toggleTool', 'themes')
      return
    case 'rdpReconnect':
      emit('rdpReconnect')
      return
    case 'rdpDisconnect':
      emit('rdpDisconnect')
  }
}

function persistOrder(section: ToolRailSection): void {
  const ids = section === 'top' ? topTools.value.map((item) => item.id) : bottomTools.value.map((item) => item.id)
  commitToolRailOrder(section, ids)
}
</script>

<template>
  <aside
    class="tool-rail flex min-h-0 flex-col items-start gap-1.25 px-1 py-1.75 border-l-d"
    :aria-label="t('shell.toolRail.aria')"
  >
    <template v-if="props.rdpActive && props.vncActive">
      <IconButton
        tooltip-side="left"
        :label="props.vncFit ? t('shell.vnc.actualSize') : t('shell.vnc.fitToWindow')"
        :active="props.vncFit"
        :pressed="props.vncFit"
        @click="emit('vncFit')"
      >
        <Scaling :size="17" aria-hidden="true" />
      </IconButton>

      <IconButton tooltip-side="left" :label="t('shell.rdp.pasteToRemote')" @click="emit('vncPaste')">
        <ClipboardPaste :size="17" aria-hidden="true" />
      </IconButton>
    </template>
    <template v-if="props.rdpActive && !props.vncActive">
      <IconButton
        tooltip-side="left"
        :label="t('shell.rdp.pasteToRemote')"
        :disabled="!props.rdpCanPaste"
        @click="emit('rdpPaste')"
      >
        <ClipboardPaste :size="17" aria-hidden="true" />
      </IconButton>
      <IconButton
        tooltip-side="left"
        :label="t('shell.rdp.copyFromRemote')"
        :disabled="!props.rdpCanCopy"
        @click="emit('rdpCopy')"
      >
        <ClipboardCopy :size="17" aria-hidden="true" />
      </IconButton>
      <IconButton
        tooltip-side="left"
        v-if="props.rdpWindowAvailable"
        :label="props.rdpWindowLabel || t('shell.rdp.openWindow')"
        @click="emit('rdpWindow')"
      >
        <MonitorUp :size="17" aria-hidden="true" />
      </IconButton>

      <IconButton tooltip-side="left" :label="t('shell.rdp.logOpen')" @click="emit('rdpLog')">
        <ScrollText :size="17" aria-hidden="true" />
      </IconButton>
    </template>

    <VueDraggable
      v-else-if="!props.rdpActive"
      v-model="topTools"
      class="tool-rail-group flex w-full flex-col items-start gap-1.25"
      :animation="150"
      draggable=".tool-rail-item"
      :force-fallback="true"
      @end="persistOrder('top')"
    >
      <IconButton
        class="tool-rail-item"
        tooltip-side="left"
        v-for="tool in topTools"
        :key="tool.id"
        :label="tool.disabled ? `${tool.label} · ${t('shell.adhoc.toolUnavailable')}` : tool.label"
        :disabled="tool.disabled"
        :active="props.activeTool === tool.id"
        :pressed="props.activeTool === tool.id"
        @click="emit('toggleTool', tool.id)"
      >
        <component :is="tool.icon" :size="17" aria-hidden="true" />
      </IconButton>
    </VueDraggable>
    <div class="flex-1"></div>

    <VueDraggable
      v-model="bottomTools"
      class="tool-rail-group flex w-full flex-col items-start gap-1.25"
      :animation="150"
      draggable=".tool-rail-item"
      :force-fallback="true"
      @end="persistOrder('bottom')"
    >
      <template v-for="entry in bottomTools" :key="entry.id">
        <RefreshIconButton
          v-if="entry.id === 'reconnect' || entry.id === 'rdpReconnect'"
          class="tool-rail-item"
          mode="action"
          tooltip-side="left"
          :label="bottomLabel(entry.id)"
          size="icon"
          icon-class="size-[17px]"
          :disabled="bottomDisabled(entry.id)"
          @click="activateBottom(entry.id)"
        />
        <IconButton
          v-else
          class="tool-rail-item"
          tooltip-side="left"
          :label="bottomLabel(entry.id)"
          :disabled="bottomDisabled(entry.id)"
          :active="entry.id === 'themes' && props.activeTool === 'themes'"
          :pressed="entry.id === 'themes' && props.activeTool === 'themes'"
          @click="activateBottom(entry.id)"
        >
          <component :is="entry.id === 'themes' ? Palette : Unplug" :size="17" aria-hidden="true" />
        </IconButton>
      </template>
    </VueDraggable>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, type Component } from 'vue'
import { Copy, ExternalLink, FileArchive, FolderOpen, Globe, Terminal } from '@lucide/vue'
import type { TerminalActionLinkAction, TerminalActionLinkActionId } from './terminalActionLinkActions'
import { useI18n } from '../../locales'

const { t } = useI18n()

const props = defineProps<{
  x: number
  y: number
  actions: TerminalActionLinkAction[]
}>()

const emit = defineEmits<{
  select: [id: TerminalActionLinkActionId]
  close: []
}>()

const panelRef = ref<HTMLElement | null>(null)
const offset = ref({ x: props.x, y: props.y })
const activeIndex = ref(0)

const ICONS: Record<TerminalActionLinkActionId, Component> = {
  openUrl: ExternalLink,
  copyUrl: Copy,
  copyHostPort: Copy,
  copySshCommand: Terminal,
  openInBrowser: Globe,
  copyIpv4: Copy,
  copyArchive: FileArchive,
  openFile: FolderOpen,
  copyFilePath: Copy,
}

const items = computed(() =>
  props.actions.map((action) => ({ ...action, label: t(action.labelKey), icon: ICONS[action.id] ?? Copy })),
)

async function placeWithinViewport(): Promise<void> {
  await nextTick()
  const panel = panelRef.value
  if (!panel) return
  const rect = panel.getBoundingClientRect()
  const margin = 8
  const maxX = window.innerWidth - rect.width - margin
  const maxY = window.innerHeight - rect.height - margin
  offset.value = {
    x: Math.max(margin, Math.min(props.x, maxX)),
    y: Math.max(margin, Math.min(props.y, maxY)),
  }
  panel.focus({ preventScroll: true })
}

function move(delta: number): void {
  const count = props.actions.length
  if (count === 0) return
  activeIndex.value = (activeIndex.value + delta + count) % count
}

function select(index: number): void {
  const action = props.actions[index]
  if (!action) return
  emit('select', action.id)
}

function onKeydown(event: KeyboardEvent): void {
  switch (event.key) {
    case 'ArrowDown':
      event.preventDefault()
      move(1)
      return
    case 'ArrowUp':
      event.preventDefault()
      move(-1)
      return
    case 'Home':
      event.preventDefault()
      activeIndex.value = 0
      return
    case 'End':
      event.preventDefault()
      activeIndex.value = Math.max(0, props.actions.length - 1)
      return
    case 'Enter':
    case ' ':
      event.preventDefault()
      select(activeIndex.value)
      return
    case 'Escape':
      event.preventDefault()
      event.stopPropagation()
      emit('close')
      return
    case 'Tab':
      event.preventDefault()
      emit('close')
      return
    default:
  }
}

function onDocumentPointerDown(event: PointerEvent): void {
  const panel = panelRef.value
  if (panel && event.target instanceof Node && panel.contains(event.target)) return
  emit('close')
}

function onWindowChange(): void {
  emit('close')
}

onMounted(() => {
  void placeWithinViewport()
  document.addEventListener('pointerdown', onDocumentPointerDown, true)
  window.addEventListener('resize', onWindowChange)
  window.addEventListener('blur', onWindowChange)
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointerDown, true)
  window.removeEventListener('resize', onWindowChange)
  window.removeEventListener('blur', onWindowChange)
})
</script>

<template>
  <Teleport to="body">
    <div
      ref="panelRef"
      class="qterm-action-link-menu fixed z-[80] min-w-40 rounded-lg bg-popover p-1 text-xs text-popover-foreground shadow-md ring-1 ring-foreground/10 outline-none"
      :style="{ left: `${offset.x}px`, top: `${offset.y}px` }"
      role="menu"
      tabindex="-1"
      data-terminal-action-link-menu
      @keydown="onKeydown"
      @contextmenu.prevent
    >
      <button
        v-for="(item, index) in items"
        :key="item.id"
        type="button"
        role="menuitem"
        class="flex w-full cursor-default items-center gap-1.5 rounded-md px-1.5 py-1 text-left select-none hover:bg-accent hover:text-accent-foreground focus:bg-accent focus:text-accent-foreground focus:outline-hidden"
        :data-active="index === activeIndex ? '' : undefined"
        :data-action-link-menu-item="item.id"
        :class="index === activeIndex ? 'bg-accent text-accent-foreground' : ''"
        @mouseenter="activeIndex = index"
        @click="select(index)"
      >
        <component :is="item.icon" :size="14" aria-hidden="true" />
        <span class="truncate">{{ item.label }}</span>
      </button>
    </div>
  </Teleport>
</template>

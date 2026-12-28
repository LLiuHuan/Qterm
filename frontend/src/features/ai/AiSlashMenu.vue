<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Command, FileText, Lightbulb, Terminal } from '@lucide/vue'
import { useI18n } from '../../locales'
import { ScrollArea } from '../../components/common/control-primitives'

export interface SlashMenuItem {
  id: string
  kind: 'template' | 'skill' | 'snippet'
  label: string
  description: string

  content: string
}

const props = defineProps<{
  items: SlashMenuItem[]
  activeIndex: number
}>()

const emit = defineEmits<{
  select: [item: SlashMenuItem]
  hover: [index: number]
  close: []
}>()

const { t } = useI18n()
const rootRef = ref<HTMLElement | null>(null)

let pointerSelectPending = false

const ROW_HEIGHT = { template: 32, skill: 32, snippet: 44 } as const
const GROUP_HEIGHT = 24
const MAX_LIST_HEIGHT = 264

const sections = computed(() => {
  const out: Array<{ kind: SlashMenuItem['kind']; label: string; start: number; items: SlashMenuItem[] }> = []
  let start = 0
  for (const item of props.items) {
    const last = out[out.length - 1]
    if (last && last.kind === item.kind) {
      last.items.push(item)
      start += 1
      continue
    }
    out.push({
      kind: item.kind,
      label: t(
        item.kind === 'template'
          ? 'shell.aiChat.slash.groupTemplates'
          : item.kind === 'skill'
            ? 'shell.aiChat.slash.groupSkills'
            : 'shell.aiChat.slash.groupSnippets',
      ),
      start,
      items: [item],
    })
    start += 1
  }
  return out
})

const listHeight = computed(() => {
  const content = sections.value.reduce(
    (sum, section) => sum + GROUP_HEIGHT + section.items.reduce((rows, item) => rows + ROW_HEIGHT[item.kind], 0),
    8,
  )
  return `${Math.min(content, MAX_LIST_HEIGHT)}px`
})

function handlePointerDown(event: PointerEvent): void {
  const target = event.target as Node | null
  if (target && rootRef.value?.contains(target)) return
  emit('close')
}

function selectByPointer(event: PointerEvent, item: SlashMenuItem): void {
  if (event.button !== 0) return
  pointerSelectPending = true
  emit('select', item)
}

function selectByClick(event: MouseEvent, item: SlashMenuItem): void {
  if (event.detail > 0) {
    if (pointerSelectPending) pointerSelectPending = false
    return
  }
  pointerSelectPending = false
  emit('select', item)
}

onMounted(() => document.addEventListener('pointerdown', handlePointerDown, true))
onBeforeUnmount(() => document.removeEventListener('pointerdown', handlePointerDown, true))

watch(
  () => props.activeIndex,
  () => {
    void nextTick(() => {
      const active = rootRef.value?.querySelector<HTMLElement>('[aria-selected="true"]')
      active?.scrollIntoView?.({ block: 'nearest' })
    })
  },
)
</script>

<template>
  <div
    v-if="props.items.length"
    ref="rootRef"
    class="absolute inset-x-2 bottom-full z-20 mb-1 flex flex-col overflow-hidden rounded-lg border border-qt-border bg-qt-panel shadow-lg"
    data-ai-slash-menu
    role="listbox"
    :aria-label="t('shell.aiChat.slash.title')"
  >
    <div class="flex items-center gap-1.5 border-b border-qt-border px-2 py-1.5 text-xs">
      <Command class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
      <span class="font-medium text-qt-text">{{ t('shell.aiChat.slash.title') }}</span>
      <span class="ms-auto truncate text-[11px] text-qt-muted">{{ t('shell.aiChat.slash.hint') }}</span>
    </div>
    <ScrollArea class="ai-slash-list" :style="{ height: listHeight }" data-ai-slash-list>
      <div v-for="section in sections" :key="section.kind" :data-ai-slash-group="section.kind">
        <p class="m-0 flex h-6 items-center px-2 text-[11px] font-medium text-qt-muted">
          {{ section.label }}
        </p>
        <template v-for="(item, index) in section.items" :key="item.id">
          <button
            type="button"
            class="flex w-full min-w-0 items-center gap-1.5 px-2 text-left text-xs"
            :class="[
              item.kind === 'snippet' ? 'h-11' : 'h-8',
              section.start + index === props.activeIndex ? 'bg-qt-hover' : '',
            ]"
            :data-ai-slash-item="item.id"
            :data-ai-slash-kind="item.kind"
            :title="item.description"
            role="option"
            :aria-selected="section.start + index === props.activeIndex"
            @mouseenter="emit('hover', section.start + index)"
            @pointerdown.prevent="selectByPointer($event, item)"
            @mousedown.prevent
            @click="selectByClick($event, item)"
          >
            <FileText v-if="item.kind === 'template'" class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
            <Lightbulb v-else-if="item.kind === 'skill'" class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
            <Terminal v-else class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
            <span class="flex min-w-0 flex-1 flex-col justify-center">
              <span class="truncate text-qt-text">{{ item.label }}</span>
              <span v-if="item.kind === 'snippet'" class="truncate font-mono text-[11px] leading-4 text-qt-muted">
                {{ item.description }}
              </span>
              <span v-else-if="item.kind === 'skill'" class="truncate text-[11px] leading-4 text-qt-muted">
                {{ item.description }}
              </span>
            </span>
          </button>
        </template>
      </div>
    </ScrollArea>
  </div>
</template>

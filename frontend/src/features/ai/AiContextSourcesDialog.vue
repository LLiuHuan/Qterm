<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { FileText, FolderOpen, Layers, Plus, Terminal, Trash2, X } from '@lucide/vue'
import { QtermButton, QtermEmptyState, QtermTextarea } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '../../locales'
import {
  buildContext,
  estimateTokens,
  formatContextTokens,
  resolveContextBudget,
  type AiContextSource,
  type ContextTruncation,
} from '../../services/aiContextSources'

const props = withDefaults(
  defineProps<{
    open: boolean
    items: AiContextSource[]

    windowTokens?: number | null
    busy?: boolean
    error?: string
  }>(),
  { windowTokens: null, busy: false, error: '' },
)

const emit = defineEmits<{
  'add-terminal': []
  'add-selection': []
  selection: [text: string]
  files: [files: File[]]
  remove: [id: string]
  continue: [id: string]
  clear: []
  close: []
  details: []
}>()

const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)

const textOpen = ref(false)
const selectionText = ref('')
watch(
  () => props.open,
  (open) => {
    if (!open) {
      textOpen.value = false
      selectionText.value = ''
    }
  },
)

const budget = computed(() => resolveContextBudget({ windowTokens: props.windowTokens }))
const built = computed(() => buildContext(props.items, { windowTokens: budget.value.windowTokens }))
const usedTokens = computed(() => built.value.tokens)
const usagePercent = computed(() =>
  Math.min(100, Math.round((usedTokens.value / Math.max(1, budget.value.budgetTokens)) * 100)),
)

const MAX_PREVIEW_CHARS = 8000

function previewText(item: AiContextSource): string {
  if (item.text.length <= MAX_PREVIEW_CHARS) return item.text
  return `${item.text.slice(0, MAX_PREVIEW_CHARS)}\n…`
}

function truncationFor(item: AiContextSource): ContextTruncation | undefined {
  return built.value.truncations.find((entry) => entry.sourceId === item.id)
}

function isTruncated(item: AiContextSource): boolean {
  return Boolean(item.truncated) || built.value.truncatedSourceIds.includes(item.id)
}

function canContinue(item: AiContextSource): boolean {
  return Boolean(item.fullText && truncationFor(item)?.nextOffset)
}

function kindLabel(kind: AiContextSource['kind']): string {
  return t(`shell.aiChat.contextSources.kind.${kind}`)
}

function kindIcon(kind: AiContextSource['kind']): typeof Terminal {
  if (kind === 'terminal') return Terminal
  if (kind === 'file') return FileText
  return Layers
}

function toggleText(): void {
  textOpen.value = !textOpen.value
  emit('add-selection')
}

function attachSelection(): void {
  const text = selectionText.value
  if (!text.trim()) return
  emit('selection', text)
  selectionText.value = ''
  textOpen.value = false
}

function openFilePicker(): void {
  if (!props.busy) fileInput.value?.click()
}

function onFileChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const files = input.files ? Array.from(input.files) : []
  input.value = ''
  if (files.length) emit('files', files)
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="(open) => !open && emit('close')">
    <QtermDialogContent
      v-if="props.open"
      data-ai-context-sources-dialog
      size="lg"
      class="flex! h-[min(680px,calc(100dvh-2rem))] min-w-0 flex-col overflow-hidden"
    >
      <QtermDialogHeader
        :title="t('shell.aiChat.contextSources.title')"
        :description="t('shell.aiChat.contextSources.description')"
        :show-close="false"
        @close="emit('close')"
      />

      <div class="dialog-body flex! min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden!">
        <div class="flex min-w-0 flex-wrap items-center gap-2" data-ai-context-source-actions>
          <QtermButton
            size="sm"
            variant="outline"
            class="h-8! min-h-8!"
            :disabled="props.busy"
            data-ai-context-add-terminal
            @click="emit('add-terminal')"
          >
            <Terminal class="size-3.5" aria-hidden="true" />
            {{ t('shell.aiChat.contextSources.addTerminal') }}
          </QtermButton>
          <QtermButton
            size="sm"
            variant="outline"
            class="h-8! min-h-8!"
            :disabled="props.busy"
            data-ai-context-add-selection
            @click="toggleText"
          >
            <Plus class="size-3.5" aria-hidden="true" />
            {{ t('shell.aiChat.contextSources.addSelection') }}
          </QtermButton>
          <QtermButton
            size="sm"
            variant="outline"
            class="h-8! min-h-8!"
            :disabled="props.busy"
            data-ai-context-add-file
            @click="openFilePicker"
          >
            <FolderOpen class="size-3.5" aria-hidden="true" />
            {{ t('shell.aiChat.contextSources.addFile') }}
          </QtermButton>
          <input
            ref="fileInput"
            class="hidden"
            type="file"
            multiple
            accept="text/*,.md,.txt,.json,.log,.yaml,.yml,.xml,.csv,.go,.ts,.tsx,.vue,.sh,.py,.sql,.html,.css"
            data-ai-context-file-input
            @change="onFileChange"
          />
        </div>

        <div v-if="textOpen" class="flex min-w-0 flex-col gap-2">
          <QtermTextarea
            v-model="selectionText"
            class="max-h-32 min-h-20"
            :placeholder="t('shell.aiChat.contextSources.textPlaceholder')"
            :aria-label="t('shell.aiChat.contextSources.addSelection')"
            :disabled="props.busy"
            data-ai-context-text
          />
          <QtermButton
            size="sm"
            variant="outline"
            class="self-end"
            :disabled="props.busy || !selectionText.trim()"
            data-ai-context-add-text
            @click="attachSelection"
            >{{ t('shell.aiChat.contextSources.addText') }}</QtermButton
          >
        </div>
        <p v-if="props.error" class="m-0 text-xs leading-5 text-qt-danger" role="alert" data-ai-context-error>
          {{ props.error }}
        </p>

        <div
          class="flex min-w-0 items-center justify-between gap-3 rounded-lg border border-qt-border/70 bg-qt-subtle/30 px-3 py-2 text-xs"
          data-ai-context-budget-summary
        >
          <span class="min-w-0 truncate text-qt-muted">
            {{ t('shell.aiChat.contextSources.budget') }} ·
            {{ t('shell.aiChat.contextSources.windowLabel', { window: formatContextTokens(budget.windowTokens) }) }}
          </span>
          <span class="shrink-0 tabular-nums text-qt-text" data-ai-context-budget-usage>
            {{
              t('shell.aiChat.contextSources.budgetUsage', {
                used: formatContextTokens(usedTokens),
                budget: formatContextTokens(budget.budgetTokens),
              })
            }}
            ({{ usagePercent }}%)
          </span>
        </div>
        <p class="m-0 text-[11px] leading-4 text-qt-muted" data-ai-context-budget-hint>
          {{ t('shell.aiChat.contextSources.budgetHint') }}
        </p>

        <ScrollArea v-if="props.items.length" type="hover" :scroll-hide-delay="600" class="min-h-0 flex-1">
          <div class="flex min-w-0 flex-col gap-2 pe-1">
            <details
              v-for="item in props.items"
              :key="item.id"
              class="min-w-0 rounded-lg border border-qt-border/70"
              :data-ai-context-source="item.id"
            >
              <summary
                class="flex min-h-10 min-w-0 cursor-pointer list-none items-center gap-2 px-3 py-2 text-start [&::-webkit-details-marker]:hidden"
              >
                <component :is="kindIcon(item.kind)" class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
                <span class="min-w-0 flex-1 truncate text-xs text-qt-text" :title="item.label">{{ item.label }}</span>
                <span
                  v-if="item.part && item.part > 1"
                  class="shrink-0 text-[11px] text-qt-muted"
                  data-ai-context-part
                  >{{ t('shell.aiChat.contextSources.part', { part: item.part }) }}</span
                >
                <span class="shrink-0 text-[11px] text-qt-muted">{{ kindLabel(item.kind) }}</span>
                <span class="shrink-0 font-mono text-[11px] text-qt-muted" data-ai-context-source-tokens>
                  {{ formatContextTokens(estimateTokens(item.text)) }} tokens
                </span>
                <span v-if="isTruncated(item)" class="shrink-0 text-[11px] text-qt-warning" data-ai-context-truncated>
                  {{ t('shell.aiChat.contextSources.truncated') }}
                </span>
                <QtermButton
                  v-if="canContinue(item)"
                  size="sm"
                  variant="outline"
                  class="h-6! min-h-6! shrink-0 px-2 text-[11px]"
                  :disabled="props.busy"
                  data-ai-context-continue
                  @click.stop.prevent="emit('continue', item.id)"
                >
                  {{ t('shell.aiChat.contextSources.continue') }}
                </QtermButton>
                <QtermButton
                  size="icon-sm"
                  variant="ghost"
                  class="size-7! shrink-0"
                  :aria-label="t('shell.aiChat.contextSources.remove')"
                  :title="t('shell.aiChat.contextSources.remove')"
                  :disabled="props.busy"
                  data-ai-context-remove
                  @click.stop.prevent="emit('remove', item.id)"
                >
                  <Trash2 class="size-3.5" aria-hidden="true" />
                </QtermButton>
              </summary>
              <div class="border-t border-qt-border/50 px-3 py-2">
                <pre
                  data-qt-thin-scrollbar
                  class="m-0 max-h-32 overflow-auto whitespace-pre-wrap break-words font-mono text-xs leading-5 text-qt-muted"
                  data-ai-context-preview
                  >{{ previewText(item) }}</pre>
              </div>
            </details>
          </div>
        </ScrollArea>

        <QtermEmptyState
          v-else
          :icon="Layers"
          data-ai-context-sources-empty
          :title="t('shell.aiChat.contextSources.empty')"
          :description="t('shell.aiChat.contextSources.emptyHint')"
        />
      </div>

      <QtermDialogFooter class="flex flex-wrap items-center justify-between gap-2">
        <QtermButton
          v-if="props.items.length"
          size="sm"
          variant="ghost"
          class="h-8! min-h-8! text-qt-danger"
          :disabled="props.busy"
          data-ai-context-clear
          @click="emit('clear')"
        >
          <X class="size-3.5" aria-hidden="true" />
          {{ t('shell.aiChat.contextSources.clear') }}
        </QtermButton>
        <span v-else />
        <div class="flex items-center gap-2">
          <QtermButton
            size="sm"
            variant="outline"
            class="h-8! min-h-8!"
            data-ai-context-details
            @click="emit('details')"
          >
            <Layers class="size-3.5" aria-hidden="true" />
            {{ t('shell.aiChat.contextSources.details') }}
          </QtermButton>
          <QtermButton size="sm" class="h-8! min-h-8!" data-ai-context-close @click="emit('close')">
            {{ t('shell.app.close') }}
          </QtermButton>
        </div>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

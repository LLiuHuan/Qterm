<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { Check, Wrench } from '@lucide/vue'
import { QtermButton, QtermSearchToolbar } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '../../locales'
import type { McpAccessMode, McpAccessToolOption } from '../../services/mcpAccess'

const props = withDefaults(
  defineProps<{
    open: boolean
    tools: McpAccessToolOption[]

    selectedTools: string[]

    mode?: McpAccessMode
  }>(),
  { mode: 'observe' },
)

const emit = defineEmits<{
  'update:open': [value: boolean]
  confirm: [selectedTools: string[]]
}>()

const { t } = useI18n()
const query = ref('')
const searchRef = ref<InstanceType<typeof QtermSearchToolbar> | null>(null)
const draft = ref<string[]>([])

function allToolNames(): string[] {
  return props.tools.map((tool) => tool.name)
}

watch(
  () => props.open,
  (open) => {
    if (!open) return
    const available = new Set(allToolNames())
    const selected = props.selectedTools.length === 0 ? allToolNames() : props.selectedTools
    draft.value = [...new Set(selected.filter((name) => available.has(name)))]
    query.value = ''
    void nextTick(() => searchRef.value?.focus())
  },
  { immediate: true },
)

const searchTerm = computed(() => query.value.trim().toLocaleLowerCase())
const filteredTools = computed(() => {
  if (!searchTerm.value) return props.tools
  return props.tools.filter((tool) => tool.name.toLocaleLowerCase().includes(searchTerm.value))
})

const allSelected = computed(() => draft.value.length === props.tools.length)
const noneSelected = computed(() => draft.value.length === 0)

function isSelected(name: string): boolean {
  return draft.value.includes(name)
}

function isToolDisabled(tool: McpAccessToolOption): boolean {
  return props.mode === 'observe' && !tool.readOnly
}

function toggleTool(tool: McpAccessToolOption): void {
  if (isToolDisabled(tool)) return
  draft.value = isSelected(tool.name) ? draft.value.filter((item) => item !== tool.name) : [...draft.value, tool.name]
}

function selectAll(): void {
  draft.value = allToolNames()
}

function clearSelection(): void {
  draft.value = []
}

function close(): void {
  emit('update:open', false)
}

function handleOpenChange(value: boolean): void {
  if (value) emit('update:open', true)
  else close()
}

function confirm(): void {
  const selected = draft.value.length === 0 || allSelected.value ? [] : [...draft.value]
  emit('confirm', selected)
  emit('update:open', false)
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="handleOpenChange">
    <QtermDialogContent
      v-if="props.open"
      size="md"
      class="mcp-tool-picker-dialog"
      data-mcp-tool-dialog
      :close-on-escape="true"
      :show-close-button="false"
    >
      <QtermDialogHeader
        :title="t('application.mcp.toolDialogTitle')"
        :description="t('application.mcp.toolDialogDescription')"
        @close="close"
      />

      <div class="flex flex-col px-4 pb-2">
        <QtermSearchToolbar
          ref="searchRef"
          v-model="query"
          class="mt-3"
          :placeholder="t('application.mcp.toolSearchPlaceholder')"
          :search-aria-label="t('application.mcp.toolSearchAria')"
          :clear-aria-label="t('application.mcp.toolSearchClear')"
        >
          <QtermButton
            variant="ghost"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="allSelected"
            data-mcp-tool-select-all
            @click="selectAll"
          >
            {{ t('application.mcp.selectAll') }}
          </QtermButton>
          <QtermButton
            variant="ghost"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="noneSelected"
            data-mcp-tool-clear
            @click="clearSelection"
          >
            {{ t('application.mcp.clear') }}
          </QtermButton>
        </QtermSearchToolbar>

        <ScrollArea class="-mx-[7px] mt-2 h-72" type="hover" data-mcp-tool-list>
          <div class="flex flex-col gap-px px-[7px] pb-1">
            <p v-if="filteredTools.length === 0" class="m-0 px-2 py-6 text-center text-xs text-qt-muted">
              {{ t('application.mcp.noMatchingTools') }}
            </p>
            <template v-else>
              <button
                v-for="tool in filteredTools"
                :key="tool.name"
                type="button"
                class="host-row disabled:cursor-not-allowed disabled:opacity-50"
                :class="{ 'is-selected': isSelected(tool.name) }"
                :disabled="isToolDisabled(tool)"
                :aria-pressed="isSelected(tool.name)"
                :data-mcp-tool-option="tool.name"
                :title="tool.name"
                @click="toggleTool(tool)"
              >
                <Wrench :size="14" class="shrink-0 text-qt-muted" aria-hidden="true" />
                <span class="host-row-main flex min-w-0 flex-1 items-center gap-2">
                  <span class="host-name min-w-0 overflow-hidden font-mono text-xs text-ellipsis whitespace-nowrap">
                    {{ tool.name }}
                  </span>
                  <span
                    class="shrink-0 rounded-full border border-solid px-1.5 py-0.5 text-[10px] leading-none"
                    :class="
                      tool.readOnly
                        ? 'border-qt-border bg-qt-subtle text-qt-muted'
                        : 'border-qt-warning/40 bg-qt-warning/10 text-qt-warning'
                    "
                  >
                    {{ tool.readOnly ? t('application.mcp.readOnly') : t('application.mcp.requiresElevation') }}
                  </span>
                </span>
                <span class="flex w-4 shrink-0 items-center justify-center text-qt-accent">
                  <Check v-if="isSelected(tool.name)" :size="14" aria-hidden="true" />
                </span>
              </button>
            </template>
          </div>
        </ScrollArea>
      </div>

      <QtermDialogFooter>
        <span class="mr-auto text-xs text-qt-muted" data-mcp-tool-selection-summary>
          {{
            noneSelected ? t('application.mcp.allTools') : t('application.mcp.toolsSelected', { count: draft.length })
          }}
        </span>
        <QtermButton variant="outline" size="sm" type="button" class="text-xs" data-mcp-tool-cancel @click="close">
          {{ t('application.mcp.cancel') }}
        </QtermButton>
        <QtermButton size="sm" type="button" class="text-xs" data-mcp-tool-confirm @click="confirm">
          {{ t('application.mcp.confirm') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

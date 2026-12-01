<script setup lang="ts">
import { computed, watch, ref } from 'vue'
import { FileText, Folder } from '@lucide/vue'
import { QtermSearchToolbar } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import { createSnippetGateway, type Snippet } from '../../services/snippets'
import type { GroupRecord } from '@/services/hosts.ts'
import { useI18n } from '@/locales'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ 'update:open': [value: boolean]; select: [content: string] }>()
const snippets = ref<Snippet[]>([])
const groups = ref<GroupRecord[]>([])
const query = ref('')
const loading = ref(false)
const error = ref('')
const gateway = createSnippetGateway()
const { t } = useI18n()
const filtered = computed(() => {
  const value = query.value.trim().toLocaleLowerCase()
  return snippets.value.filter(
    (snippet) => !value || `${snippet.name}\n${snippet.content}`.toLocaleLowerCase().includes(value),
  )
})
const sections = computed(() => {
  const map = new Map<string, Snippet[]>()
  for (const snippet of filtered.value)
    map.set(snippet.groupId || '', [...(map.get(snippet.groupId || '') ?? []), snippet])
  return [...map.entries()].map(([id, items]) => ({
    id,
    name: groups.value.find((group) => group.id === id)?.name ?? t('shell.snippetPicker.ungrouped'),
    items,
  }))
})
async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    ;[snippets.value, groups.value] = await Promise.all([gateway.list(), gateway.listGroups()])
  } catch {
    error.value = t('shell.snippetPicker.error')
  } finally {
    loading.value = false
  }
}
function select(content: string): void {
  emit('select', content)
  emit('update:open', false)
}
watch(
  () => props.open,
  (open) => {
    if (open) {
      query.value = ''
      void load()
    }
  },
  { immediate: true },
)
</script>

<template>
  <QtermDialog :open="props.open" @update:open="emit('update:open', $event)">
    <QtermDialogContent v-if="props.open" size="3xl" class="snippet-picker-dialog" :close-on-escape="true">
      <QtermDialogHeader
        :title="t('shell.snippetPicker.title')"
        :description="t('shell.snippetPicker.description')"
        @close="emit('update:open', false)"
      />
      <div class="dialog-body snippet-picker-body">
        <QtermSearchToolbar
          v-model="query"
          :placeholder="t('shell.snippetPicker.search')"
          :search-aria-label="t('shell.snippetPicker.search')"
          :clear-aria-label="t('shell.snippetPicker.clear')"
        />

        <ScrollArea class="snippet-picker-list -mx-[7px]" type="hover">
          <div class="snippet-picker-list-content">
            <p v-if="loading" class="snippet-picker-empty text-xs">{{ t('shell.snippetPicker.loading') }}</p>
            <p v-else-if="error" class="snippet-picker-empty text-xs">{{ error }}</p>
            <p v-else-if="!sections.length" class="snippet-picker-empty text-xs">
              {{ t('shell.snippetPicker.empty') }}
            </p>
            <section
              v-for="section in sections"
              v-else
              :key="section.id || '__ungrouped__'"
              class="snippet-picker-section"
            >
              <h3 class="text-xs"><Folder :size="14" aria-hidden="true" />{{ section.name }}</h3>
              <button
                v-for="snippet in section.items"
                :key="snippet.id"
                type="button"
                class="snippet-picker-item"
                @click="select(snippet.content)"
              >
                <strong class="text-xs"><FileText :size="14" aria-hidden="true" />{{ snippet.name }}</strong>
                <code class="text-xs">{{ snippet.content }}</code>
              </button>
            </section>
          </div>
        </ScrollArea>
      </div>
    </QtermDialogContent>
  </QtermDialog>
</template>

<style scoped>
.snippet-picker-list {
  height: var(--qt-snippet-picker-list-height-even, 420px);
}
.snippet-picker-body {
  overflow: hidden;
}
.snippet-picker-list-content {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 1px 7px 2px;
}
.snippet-picker-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.snippet-picker-section h3 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 2px 0 0;
  color: var(--qt-muted);
  font-weight: 500;
}
.snippet-picker-item {
  display: grid;
  box-sizing: border-box;
  width: 100%;
  gap: 5px;
  padding: 9px 10px;
  border: 1px solid color-mix(in srgb, var(--qt-border) 72%, transparent);
  border-radius: 5px;
  color: var(--qt-text);
  text-align: left;
  background: color-mix(in srgb, var(--qt-panel) 48%, transparent);
}
.snippet-picker-item:hover,
.snippet-picker-item:focus-visible {
  border-color: color-mix(in srgb, var(--qt-accent) 42%, var(--qt-border));
  background: color-mix(in srgb, var(--qt-accent) 10%, var(--qt-panel));
  outline: none;
}
.snippet-picker-item strong {
  display: flex;
  align-items: center;
  gap: 7px;
  font-weight: 500;
}
.snippet-picker-item code {
  overflow: hidden;
  color: var(--qt-muted);
  line-height: 1.4;
  font-family: var(--qt-font-mono);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.snippet-picker-empty {
  padding: 24px 8px;
  color: var(--qt-muted);
  text-align: center;
}
</style>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Globe, GripVertical, Plus, RotateCcw, Trash2 } from '@lucide/vue'
import { VueDraggable } from 'vue-draggable-plus'
import { IconButton, QtermButton, QtermInput, QtermSwitch } from '../../components/common'
import {
  WEB_SEARCH_ENGINE_LIMIT,
  createDefaultWebSearchEngines,
  createWebSearchEngineId,
  isBuiltinWebSearchEngine,
  normalizeWebSearchEngines,
  normalizeWebSearchTemplate,
  type WebSearchEngineConfig,
} from '../../services/externalLink'
import { toast } from '../../services/toast'
import { webSearchEngineIcon } from './webSearchIcons'
import { resetWebSearchEngines, setWebSearchEngines, webSearchEngines } from './webSearchSettings'
import WebSearchIconPicker from './WebSearchIconPicker.vue'
import { useI18n } from '@/locales'

const { t } = useI18n()

const draft = ref<WebSearchEngineConfig[]>(webSearchEngines.value.map((engine) => ({ ...engine })))

const BUILTIN_ENGINES = createDefaultWebSearchEngines()
const BUILTIN_ENGINE_IDS = new Set(BUILTIN_ENGINES.map((engine) => engine.id))
const DEFAULT_CUSTOM_TEMPLATE = BUILTIN_ENGINES[0]?.template ?? ''

watch(webSearchEngines, (list) => {
  const committed = normalizeWebSearchEngines(draft.value)
  if (JSON.stringify(committed) === JSON.stringify(list)) return
  draft.value = list.map((engine) => ({ ...engine }))
})

const atLimit = computed(() => draft.value.length >= WEB_SEARCH_ENGINE_LIMIT)

function commit(next: WebSearchEngineConfig[]): void {
  draft.value = next
  setWebSearchEngines(next)
}

function patchEngine(index: number, patch: Partial<WebSearchEngineConfig>): void {
  commit(draft.value.map((engine, current) => (current === index ? { ...engine, ...patch } : engine)))
}

function removeEngine(index: number): void {
  commit(draft.value.filter((_, current) => current !== index))
}

function addEngine(): void {
  if (atLimit.value) return
  const taken = new Set(draft.value.map((engine) => engine.id))
  let id = createWebSearchEngineId()
  while (taken.has(id)) id = createWebSearchEngineId()
  commit([
    ...draft.value,
    {
      id,
      name: t('settings.webSearch.defaultName'),
      template: DEFAULT_CUSTOM_TEMPLATE,
      enabled: true,
    },
  ])
}

function resetToDefaults(): void {
  resetWebSearchEngines()
  draft.value = webSearchEngines.value.map((engine) => ({ ...engine }))
  toast.success(t('settings.webSearch.toast.reset'))
}

function namePlaceholder(engine: WebSearchEngineConfig): string {
  const builtinKey = `shell.terminal.webSearchEngine.${engine.id}`
  if (BUILTIN_ENGINE_IDS.has(engine.id)) {
    const label = t(builtinKey)
    if (label !== builtinKey) return label
  }
  return t('settings.webSearch.field.namePlaceholder')
}

function templateInvalid(engine: WebSearchEngineConfig): boolean {
  return normalizeWebSearchTemplate(engine.template) === ''
}
</script>

<template>
  <div class="flex flex-col" :aria-label="t('settings.webSearch.panel.aria')" role="group">
    <div class="flex flex-wrap items-center justify-between gap-2 px-3 pt-3 pb-2">
      <span class="text-xs text-qt-muted">
        {{ t('settings.webSearch.summary', { count: draft.length, limit: WEB_SEARCH_ENGINE_LIMIT }) }}
      </span>
      <div class="flex items-center gap-2">
        <QtermButton variant="outline" size="sm" :disabled="atLimit" @click="addEngine">
          <Plus class="size-3.5" />{{ t('settings.webSearch.action.add') }}
        </QtermButton>
        <QtermButton variant="outline" size="sm" @click="resetToDefaults">
          <RotateCcw class="size-3.5" />{{ t('settings.webSearch.action.reset') }}
        </QtermButton>
      </div>
    </div>

    <div v-if="draft.length === 0" class="px-3 pb-3 text-xs text-qt-muted">
      {{ t('settings.webSearch.empty') }}
    </div>

    <VueDraggable
      :model-value="draft"
      tag="div"
      handle=".web-search-drag-handle"
      draggable=".web-search-row"
      direction="vertical"
      :animation="200"
      easing="cubic-bezier(0.2, 0.8, 0.2, 1)"
      ghost-class="web-search-row-ghost"
      :force-fallback="true"
      :fallback-on-body="true"
      :fallback-tolerance="4"
      :swap-threshold="0.65"
      :invert-swap="true"
      :inverted-swap-threshold="0.3"
      @update:model-value="commit"
    >
      <div
        v-for="(engine, index) in draft"
        :key="engine.id"
        class="web-search-row settings-card-row flex items-center gap-2 border-b-d px-3 py-2"
      >
        <GripVertical
          :size="15"
          class="web-search-drag-handle shrink-0 cursor-grab text-qt-muted"
          :aria-label="t('settings.webSearch.action.drag')"
          role="img"
        />

        <WebSearchIconPicker
          v-if="!isBuiltinWebSearchEngine(engine.id)"
          :model-value="engine.icon ?? ''"
          @update:model-value="patchEngine(index, { icon: String($event) || undefined })"
        />
        <span
          v-else
          class="flex size-7 shrink-0 items-center justify-center overflow-hidden rounded-[4px] border-d text-qt-muted"
          data-builtin-search-icon
          aria-hidden="true"
        >
          <img
            v-if="webSearchEngineIcon(engine.id)"
            :src="webSearchEngineIcon(engine.id)"
            alt=""
            class="size-full object-contain"
            draggable="false"
          />
          <Globe v-else :size="14" />
        </span>
        <QtermInput
          :model-value="engine.name"
          :placeholder="namePlaceholder(engine)"
          :aria-label="t('settings.webSearch.field.name')"
          class="w-40 shrink-0"
          @update:model-value="patchEngine(index, { name: String($event) })"
        />
        <div class="flex min-w-0 flex-1 flex-col gap-1">
          <QtermInput
            :model-value="engine.template"
            :placeholder="t('settings.webSearch.field.templatePlaceholder')"
            :aria-label="t('settings.webSearch.field.template')"
            class="font-mono"
            :class="templateInvalid(engine) ? 'border-qt-danger' : ''"
            @update:model-value="patchEngine(index, { template: String($event) })"
          />
          <span v-if="templateInvalid(engine)" class="text-xs text-qt-danger">
            {{ t('settings.webSearch.field.invalidTemplate') }}
          </span>
        </div>
        <QtermSwitch
          :model-value="engine.enabled"
          size="sm"
          :aria-label="t('settings.webSearch.field.enabled')"
          @update:model-value="patchEngine(index, { enabled: $event })"
        />

        <IconButton :label="t('settings.webSearch.action.delete')" size="icon-sm" danger @click="removeEngine(index)">
          <Trash2 class="size-3.5" />
        </IconButton>
      </div>
    </VueDraggable>
  </div>
</template>

<style scoped>
.web-search-row-ghost {
  opacity: 0.4;
}
</style>

<script setup lang="ts">
import { computed } from 'vue'
import { RotateCcw } from '@lucide/vue'
import { QtermButton, QtermSwitch } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '@/locales'
import { TOOLBAR_ITEMS } from './toolbarCustomization'
import type { ToolbarId, ToolbarVisibility } from './settingsStore'

const props = defineProps<{
  open: boolean
  toolbar: ToolbarId
  visibility: ToolbarVisibility
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
  'update:visibility': [visibility: ToolbarVisibility]
}>()

const { t } = useI18n()

const items = computed(() => TOOLBAR_ITEMS[props.toolbar])
const hiddenIds = computed(() => props.visibility[props.toolbar] ?? [])
const enabledCount = computed(() => items.value.filter((item) => !hiddenIds.value.includes(item.id)).length)

const title = computed(() => t(`appearance.toolbar.${props.toolbar}`))

function isVisible(itemId: string): boolean {
  return !hiddenIds.value.includes(itemId)
}

function setVisible(itemId: string, visible: boolean): void {
  const next = hiddenIds.value.filter((id) => id !== itemId)
  if (!visible) next.push(itemId)
  emit('update:visibility', { ...props.visibility, [props.toolbar]: next })
}

function reset(): void {
  emit('update:visibility', { ...props.visibility, [props.toolbar]: [] })
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="emit('update:open', $event)">
    <QtermDialogContent
      v-if="props.open"
      size="md"
      class="toolbar-customize-dialog"
      :close-on-escape="true"
      @close="emit('update:open', false)"
    >
      <QtermDialogHeader
        :title="t('appearance.toolbar.customizeTitle', { name: title })"
        :description="t('appearance.toolbar.customizeDescription')"
        @close="emit('update:open', false)"
      />
      <div class="flex min-h-0 flex-col px-4 pb-4">
        <ScrollArea type="hover" class="mt-3 max-h-[min(56vh,26rem)]">
          <ul class="flex flex-col gap-px px-[7px] pb-1" role="list">
            <li
              v-for="item in items"
              :key="item.id"
              class="flex items-center justify-between gap-3 rounded-lg py-2 pr-1 pl-2 hover:bg-qt-hover"
            >
              <span class="flex min-w-0 items-center gap-2.5">
                <component :is="item.icon" :size="16" class="shrink-0 text-qt-muted" aria-hidden="true" />
                <span class="truncate text-sm">{{ t(item.labelKey) }}</span>
              </span>
              <QtermSwitch
                :model-value="isVisible(item.id)"
                :aria-label="t(item.labelKey)"
                @update:model-value="(value) => setVisible(item.id, value === true)"
              />
            </li>
          </ul>
        </ScrollArea>
      </div>
      <QtermDialogFooter>
        <span class="mr-auto text-xs text-qt-muted">{{ enabledCount }}/{{ items.length }}</span>
        <QtermButton variant="ghost" size="sm" type="button" @click="reset">
          <RotateCcw :size="14" aria-hidden="true" />
          {{ t('appearance.toolbar.reset') }}
        </QtermButton>
        <QtermButton variant="outline" size="sm" type="button" @click="emit('update:open', false)">
          {{ t('appearance.toolbar.done') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

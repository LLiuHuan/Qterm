<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { FolderInput, FolderSync, Info } from '@lucide/vue'
import { QtermButton, QtermFormMessage } from '../common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../common/dialog'
import { useI18n } from '@/locales'
import { legacyData, type LegacyDataStatus } from '../../services/legacyData'

const props = defineProps<{
  open: boolean
  status: LegacyDataStatus
}>()

const emit = defineEmits<{
  close: []

  updated: [status: LegacyDataStatus]
}>()

type Action = 'import' | 'adopt' | 'skip'

const { t } = useI18n()
const busy = ref<Action | null>(null)
const error = ref<string | null>(null)

watch(
  () => props.open,
  (open) => {
    if (open) {
      busy.value = null
      error.value = null
    }
  },
)

const readableSize = computed(() => {
  const bytes = props.status.totalSize
  if (bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  const rounded = unit === 0 ? String(Math.round(value)) : value.toFixed(1)
  return `${rounded} ${units[unit]}`
})

const staged = computed(() => props.status.staged)

async function run(action: Action) {
  if (busy.value) return
  busy.value = action
  error.value = null
  try {
    let next: LegacyDataStatus
    if (action === 'import') next = await legacyData.import()
    else if (action === 'adopt') next = await legacyData.adopt()
    else next = await legacyData.skip()
    emit('updated', next)

    if (action !== 'import') emit('close')
  } catch (cause) {
    const message = cause instanceof Error ? cause.message : String(cause)
    error.value = message || t('legacydata.error.unknown')
  } finally {
    busy.value = null
  }
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="(open) => !open && !busy && emit('close')">
    <QtermDialogContent
      v-if="props.open"
      class="max-w-xl"
      data-legacy-migration
      :show-close-button="!busy"
      :close-on-escape="!busy"
    >
      <QtermDialogHeader
        :title="t('legacydata.title')"
        :description="staged ? t('legacydata.stagedDescription') : t('legacydata.description')"
      />

      <div class="space-y-4">
        <div class="rounded-md border border-qt-border bg-qt-surface-raised/60 p-3 text-xs leading-6 text-qt-text">
          <div class="flex items-start gap-2">
            <Info class="mt-0.5 size-4 shrink-0 text-qt-muted" />
            <div class="space-y-1">
              <p data-legacy-legacy-root>
                <span class="text-qt-muted">{{ t('legacydata.legacyRoot') }}</span>
                <span class="ml-1 break-all font-mono">{{ props.status.legacyRoot }}</span>
              </p>
              <p data-legacy-data-root>
                <span class="text-qt-muted">{{ t('legacydata.dataRoot') }}</span>
                <span class="ml-1 break-all font-mono">{{ props.status.dataRoot }}</span>
              </p>
              <p v-if="props.status.totalSize > 0" data-legacy-size>
                <span class="text-qt-muted">{{ t('legacydata.size') }}</span>
                <span class="ml-1">{{ readableSize }}</span>
              </p>
            </div>
          </div>
        </div>

        <p class="text-xs leading-5 text-qt-muted">{{ t('legacydata.recordingsNotice') }}</p>

        <QtermFormMessage v-if="error" variant="error" data-legacy-error>{{ error }}</QtermFormMessage>
      </div>

      <QtermDialogFooter class="flex-wrap justify-end gap-2">
        <QtermButton variant="ghost" :disabled="busy !== null" data-legacy-skip @click="run('skip')">
          {{ t('legacydata.skip') }}
        </QtermButton>
        <QtermButton variant="secondary" :disabled="busy !== null || staged" data-legacy-adopt @click="run('adopt')">
          <FolderSync class="mr-1 size-4" />
          {{ t('legacydata.adopt') }}
        </QtermButton>
        <QtermButton
          variant="default"
          :loading="busy === 'import'"
          :disabled="busy !== null || staged"
          data-legacy-import
          @click="run('import')"
        >
          <FolderInput class="mr-1 size-4" />
          {{ t('legacydata.import') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

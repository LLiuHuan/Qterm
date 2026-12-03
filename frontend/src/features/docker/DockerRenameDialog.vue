<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { QtermButton, QtermFormMessage, QtermInput } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { useI18n } from '@/locales'

const props = withDefaults(
  defineProps<{
    open: boolean

    currentName: string
    loading?: boolean
    error?: string
  }>(),
  { loading: false, error: '' },
)

const emit = defineEmits<{ close: []; confirm: [name: string] }>()
const { t } = useI18n()

const value = ref('')
const inputWrap = ref<HTMLElement | null>(null)

watch(
  () => props.open,
  async (open) => {
    if (!open) return
    value.value = props.currentName
    await nextTick()
    inputWrap.value?.querySelector('input')?.focus()
  },

  { immediate: true },
)

const trimmed = computed(() => value.value.trim())
const invalid = computed(() => trimmed.value !== '' && !/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$/.test(trimmed.value))
const unchanged = computed(() => trimmed.value === props.currentName)
const canConfirm = computed(() => !props.loading && trimmed.value !== '' && !invalid.value && !unchanged.value)

function submit(): void {
  if (!canConfirm.value) return
  emit('confirm', trimmed.value)
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="(open) => !open && !props.loading && emit('close')">
    <QtermDialogContent v-if="props.open" :close-on-escape="!props.loading" data-testid="docker-rename-dialog">
      <QtermDialogHeader :title="t('shell.docker.renameTitle')" :description="t('shell.docker.renameHint')" />
      <div class="dialog-body">
        <label ref="inputWrap" class="flex flex-col gap-1.5">
          <span class="text-xs text-qt-muted">{{ t('shell.docker.renameLabel') }}</span>

          <QtermInput
            v-model="value"
            data-testid="docker-rename-input"
            :placeholder="props.currentName"
            :disabled="props.loading"
            @keydown.enter.prevent="submit"
          />
        </label>
        <QtermFormMessage v-if="invalid" variant="error">{{ t('shell.docker.renameInvalid') }}</QtermFormMessage>
        <QtermFormMessage v-else-if="props.error" variant="error">{{ props.error }}</QtermFormMessage>
      </div>
      <QtermDialogFooter>
        <QtermButton variant="outline" :disabled="props.loading" @click="emit('close')">{{
          t('shell.common.cancel')
        }}</QtermButton>
        <QtermButton :disabled="!canConfirm" data-testid="docker-rename-confirm" @click="submit">
          {{ t('shell.docker.renameConfirm') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

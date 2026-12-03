<script setup lang="ts">
import { ref, watch } from 'vue'
import { Check, LoaderCircle, RefreshCw, X } from '@lucide/vue'
import { QtermButton, QtermFormMessage } from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import type { DockerComposeUpdate, DockerComposeUpdateStatus } from '../../services/docker'
import { useI18n } from '@/locales'

const props = withDefaults(
  defineProps<{
    open: boolean
    projectName: string
    updates: DockerComposeUpdate[]
    loading?: boolean
    applyingService?: string
    error?: string
  }>(),
  { loading: false, applyingService: '', error: '' },
)

const emit = defineEmits<{
  close: []
  retry: []
  apply: [update: DockerComposeUpdate]
}>()

const { t } = useI18n()
const confirmingService = ref('')

function statusLabel(status: DockerComposeUpdateStatus): string {
  return t(`shell.docker.composeUpdates.status.${status}`)
}

function statusClass(status: DockerComposeUpdateStatus): string {
  switch (status) {
    case 'available':
      return 'border-qt-warning/50 bg-qt-warning/10 text-qt-warning'
    case 'pending':
      return 'border-qt-accent/50 bg-qt-accent/10 text-qt-accent'
    case 'unknown':
      return 'border-qt-warning/50 bg-qt-warning/10 text-qt-warning'
    case 'pinned':
    case 'build':
      return 'border-qt-border bg-qt-hover text-qt-muted'
    default:
      return 'border-qt-border bg-qt-hover text-qt-muted'
  }
}

function canApply(update: DockerComposeUpdate): boolean {
  return update.status === 'available' || update.status === 'pending'
}

function actionLabel(update: DockerComposeUpdate): string {
  return update.status === 'available'
    ? t('shell.docker.composeUpdates.update')
    : t('shell.docker.composeUpdates.apply')
}

function requestApply(update: DockerComposeUpdate): void {
  if (!canApply(update) || props.applyingService) return
  if (confirmingService.value === update.service) {
    confirmingService.value = ''
    emit('apply', update)
    return
  }
  confirmingService.value = update.service
}

function cancelConfirmation(): void {
  confirmingService.value = ''
}

function close(): void {
  if (props.loading || props.applyingService) return
  emit('close')
}

watch(
  () => [props.open, props.applyingService, props.updates] as const,
  () => {
    if (
      !props.open ||
      props.applyingService ||
      !props.updates.some((update) => update.service === confirmingService.value)
    ) {
      confirmingService.value = ''
    }
  },
)
</script>

<template>
  <QtermDialog :open="props.open" @update:open="(open) => !open && close()">
    <QtermDialogContent
      v-if="props.open"
      size="lg"
      class="docker-compose-updates-dialog px-0"
      :close-on-escape="!props.loading && !props.applyingService"
      @pointer-down-outside="(event) => event.preventDefault()"
    >
      <QtermDialogHeader
        :title="t('shell.docker.composeUpdates.title')"
        :description="props.projectName"
        :close-disabled="props.loading || !!props.applyingService"
        @close="close"
      />

      <div class="dialog-body flex flex-col gap-3">
        <p class="m-0 text-xs text-qt-muted">{{ t('shell.docker.composeUpdates.description') }}</p>

        <div v-if="props.loading && !props.updates.length" class="flex items-center gap-2 text-xs text-qt-muted">
          <LoaderCircle :size="14" class="animate-spin" aria-hidden="true" />
          <span>{{ t('shell.docker.composeUpdates.loading') }}</span>
        </div>
        <div v-else-if="props.error" class="flex flex-col items-start gap-2">
          <QtermFormMessage variant="error">{{ props.error }}</QtermFormMessage>
          <QtermButton variant="outline" size="sm" :disabled="props.loading" @click="emit('retry')">
            <RefreshCw :size="14" aria-hidden="true" />
            {{ t('shell.docker.retry') }}
          </QtermButton>
        </div>
        <p v-else-if="!props.updates.length" class="m-0 text-xs text-qt-muted">
          {{ t('shell.docker.composeUpdates.empty') }}
        </p>

        <div v-else class="grid gap-2" data-compose-updates-list>
          <div class="grid grid-cols-[minmax(0,0.8fr)_minmax(0,1.6fr)_auto] items-center gap-2 text-xs text-qt-muted">
            <span>{{ t('shell.docker.composeUpdates.service') }}</span>
            <span>{{ t('shell.docker.composeUpdates.image') }}</span>
            <span class="text-right">{{ t('shell.docker.composeUpdates.statusLabel') }}</span>
          </div>
          <div
            v-for="update in props.updates"
            :key="`${update.service}:${update.image}`"
            class="grid gap-2 rounded-md border border-qt-border bg-qt-subtle px-2.5 py-2"
            data-compose-update-row
          >
            <div class="grid grid-cols-[minmax(0,0.8fr)_minmax(0,1.6fr)_auto] items-start gap-2">
              <span class="min-w-0 break-words text-xs text-qt-text">{{ update.service }}</span>
              <code class="min-w-0 break-all text-xs text-qt-muted">{{ update.image || '—' }}</code>
              <span
                class="justify-self-end rounded-full border px-1.5 py-0.5 text-xs leading-4"
                :class="statusClass(update.status)"
              >
                {{ statusLabel(update.status) }}
              </span>
            </div>

            <div v-if="canApply(update)" class="flex flex-wrap items-center justify-end gap-1.5">
              <template v-if="confirmingService === update.service">
                <span class="mr-auto text-xs text-qt-warning">{{ t('shell.docker.composeUpdates.confirmHint') }}</span>
                <QtermButton variant="ghost" size="sm" :disabled="!!props.applyingService" @click="cancelConfirmation">
                  <X :size="14" aria-hidden="true" />
                  {{ t('shell.common.cancel') }}
                </QtermButton>
                <QtermButton size="sm" :disabled="!!props.applyingService" @click="requestApply(update)">
                  <Check :size="14" aria-hidden="true" />
                  {{
                    update.status === 'available'
                      ? t('shell.docker.composeUpdates.confirmUpdate')
                      : t('shell.docker.composeUpdates.confirmApply')
                  }}
                </QtermButton>
              </template>
              <QtermButton
                v-else
                variant="outline"
                size="sm"
                :disabled="!!props.applyingService"
                @click="requestApply(update)"
              >
                <LoaderCircle
                  v-if="props.applyingService === update.service"
                  :size="14"
                  class="animate-spin"
                  aria-hidden="true"
                />
                {{ actionLabel(update) }}
              </QtermButton>
            </div>
          </div>
        </div>

        <QtermFormMessage v-if="props.loading && props.updates.length" as="div" class="flex items-center gap-2">
          <LoaderCircle :size="14" class="animate-spin" aria-hidden="true" />
          {{ t('shell.docker.composeUpdates.loading') }}
        </QtermFormMessage>
      </div>

      <QtermDialogFooter>
        <QtermButton variant="outline" :disabled="props.loading || !!props.applyingService" @click="close">
          {{ t('shell.app.close') }}
        </QtermButton>
        <QtermButton variant="outline" :disabled="props.loading || !!props.applyingService" @click="emit('retry')">
          <RefreshCw :size="14" aria-hidden="true" />
          {{ t('shell.docker.refresh') }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>

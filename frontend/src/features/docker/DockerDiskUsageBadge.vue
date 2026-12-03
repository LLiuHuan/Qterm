<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { HardDrive, Loader2 } from '@lucide/vue'
import { Popover, PopoverContent, PopoverTrigger } from '../../components/common/overlay-controls'
import { QtermButton } from '../../components/common'
import type { DockerDiskUsageState } from './diskUsage'
import { useI18n } from '@/locales'

const props = withDefaults(defineProps<{ state?: DockerDiskUsageState }>(), {
  state: () => ({ entries: [], loading: false, failed: false, available: false }),
})

const emit = defineEmits<{ retry: []; prune: [type: string] }>()
const { t } = useI18n()

const open = ref(false)
let closeTimer: number | undefined

function clearCloseTimer(): void {
  if (closeTimer !== undefined) {
    window.clearTimeout(closeTimer)
    closeTimer = undefined
  }
}

function show(): void {
  clearCloseTimer()
  open.value = true
}

function scheduleHide(): void {
  clearCloseTimer()
  closeTimer = window.setTimeout(() => {
    open.value = false
    closeTimer = undefined
  }, 140)
}

onBeforeUnmount(clearCloseTimer)

function canRelease(reclaimable: string): boolean {
  const numeric = reclaimable.trim().split('(')[0]?.trim() ?? ''
  const match = /^([0-9]+(?:\.[0-9]+)?)\s*[a-z]*$/i.exec(numeric)
  if (!match) return numeric !== ''
  return Number(match[1]) > 0
}

function countLabel(entry: { type: string; totalCount: number; activeCount: number }): string {
  if (entry.type === 'Build Cache') {
    return t('shell.docker.diskCountOnly', { count: entry.totalCount })
  }
  return t('shell.docker.diskCounts', { total: entry.totalCount, active: entry.activeCount })
}

function releaseTestId(type: string): string {
  return `docker-disk-release-${type.toLowerCase().replace(/\s+/g, '-')}`
}

const isEmpty = computed(() => props.state.entries.length === 0)
const busy = computed(() => props.state.loading && isEmpty.value)

const iconLabel = computed(() => t('shell.docker.diskUsage'))

function typeLabel(type: string): string {
  switch (type) {
    case 'Images':
      return t('shell.docker.diskImages')
    case 'Containers':
      return t('shell.docker.diskContainers')
    case 'Local Volumes':
      return t('shell.docker.diskVolumes')
    case 'Build Cache':
      return t('shell.docker.diskBuildCache')
    default:
      return type
  }
}
</script>

<template>
  <Popover :open="open" @update:open="(value) => (open = value)">
    <PopoverTrigger as-child>
      <button
        type="button"
        class="docker-disk-trigger inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-qt-border bg-transparent p-0 text-qt-muted transition-colors hover:border-qt-accent/45 hover:text-qt-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-qt-focus/45"
        :aria-label="iconLabel"
        :title="iconLabel"
        data-testid="docker-disk-trigger"
        @pointerenter="show"
        @pointerleave="scheduleHide"
        @focus="show"
        @blur="scheduleHide"
      >
        <Loader2 v-if="busy" :size="13" class="size-[13px] animate-spin" aria-hidden="true" />
        <HardDrive v-else :size="13" class="size-[13px]" aria-hidden="true" />
      </button>
    </PopoverTrigger>
    <PopoverContent
      align="start"
      side="bottom"
      class="w-64 p-0"
      data-testid="docker-disk-popover"
      @pointerenter="show"
      @pointerleave="scheduleHide"
    >
      <div class="flex flex-col gap-2 p-2.5">
        <div class="flex items-baseline justify-between gap-2">
          <span class="text-xs font-medium text-qt-text">{{ t('shell.docker.diskUsage') }}</span>
          <button
            v-if="props.state.failed && !props.state.loading"
            type="button"
            class="shrink-0 border-0 bg-transparent p-0 text-xs text-qt-accent hover:underline"
            data-testid="docker-disk-retry"
            @click="emit('retry')"
          >
            {{ t('shell.docker.diskUsageRetry') }}
          </button>
        </div>

        <p v-if="props.state.failed && !props.state.loading" class="m-0 text-xs text-qt-muted">
          {{ t('shell.docker.diskUsageFailed') }}
        </p>
        <div v-else-if="busy" class="flex items-center gap-1.5 text-xs text-qt-muted">
          <Loader2 :size="12" class="size-3 animate-spin" aria-hidden="true" />
          {{ t('shell.docker.loading') }}
        </div>
        <p v-else-if="isEmpty" class="m-0 text-xs text-qt-muted">
          {{ t('shell.docker.diskUsageEmpty') }}
        </p>
        <ul v-else class="m-0 flex list-none flex-col gap-2 p-0">
          <li
            v-for="entry in props.state.entries"
            :key="entry.type"
            class="flex min-w-0 flex-col gap-0.5"
            :data-disk-type="entry.type"
          >
            <div class="flex min-w-0 items-baseline gap-1.5">
              <span class="min-w-0 truncate text-xs text-qt-text">{{ typeLabel(entry.type) }}</span>

              <button
                v-if="canRelease(entry.reclaimable)"
                type="button"
                class="shrink-0 border-0 bg-transparent p-0 text-[11px] text-qt-danger transition-opacity hover:opacity-80"
                :data-testid="releaseTestId(entry.type)"
                @click.stop="emit('prune', entry.type)"
              >
                {{ t('shell.docker.diskRelease') }}
              </button>
              <span class="ml-auto shrink-0 font-mono text-xs text-qt-text">{{ entry.size }}</span>
            </div>
            <div class="flex min-w-0 items-baseline justify-between gap-2 text-[11px] text-qt-muted">
              <span class="min-w-0 truncate">{{ t('shell.docker.diskReclaimable', { size: entry.reclaimable }) }}</span>
              <span class="shrink-0">{{ countLabel(entry) }}</span>
            </div>
          </li>
        </ul>
      </div>
    </PopoverContent>
  </Popover>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Clock, Eye, Plus, Trash2 } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermEmptyState,
  QtermFormMessage,
  QtermInput,
  QtermSettingsSectionHeader,
  RefreshIconButton,
} from '../../components/common'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import {
  cancelAITerminalWatch,
  cancelAITimer,
  createAITimer,
  loadAIAutomationSnapshot,
  type AICreateTimerInput,
  type AITerminalWatch,
  type AITimer,
} from '../../services/aiAutomation'
import { toast } from '../../services/toast'

const { t } = useI18n()

const timers = ref<AITimer[]>([])
const watches = ref<AITerminalWatch[]>([])
const loading = ref(false)
const loadError = ref('')
const cancelling = ref('')
const now = ref(Date.now())
const createMessage = ref('')
const createError = ref('')
const creatingPreset = ref('')

const PRESET_OPTIONS = [
  { id: 'one', labelKey: 'settings.ai.automation.preset1', minutes: 1 },
  { id: 'ten', labelKey: 'settings.ai.automation.preset10', minutes: 10 },
  { id: 'tomorrow', labelKey: 'settings.ai.automation.presetTomorrow9', minutes: 0 },
  { id: 'daily', labelKey: 'settings.ai.automation.presetDaily9', minutes: 0 },
  { id: 'weekdays', labelKey: 'settings.ai.automation.presetWeekdays9', minutes: 0 },
] as const

type PresetId = (typeof PRESET_OPTIONS)[number]['id']

let disposed = false
let clock: number | undefined

function remainingLabel(fireAt: string): string {
  const fireTime = new Date(fireAt).getTime()
  if (!Number.isFinite(fireTime)) return ''
  const remaining = fireTime - now.value
  if (remaining <= 0) return t('settings.ai.automation.dueNow')
  const seconds = Math.ceil(remaining / 1000)
  if (seconds < 60) return t('settings.ai.automation.secondsLeft', { count: seconds })
  const minutes = Math.ceil(seconds / 60)
  if (minutes < 60) return t('settings.ai.automation.minutesLeft', { count: minutes })
  return t('settings.ai.automation.hoursLeft', { count: Math.ceil(minutes / 60) })
}

function watchLabel(watch: AITerminalWatch): string {
  return watch.label?.trim() || watch.pattern
}

function watchHostLabel(watch: AITerminalWatch): string {
  const host = watch.hostName?.trim() || watch.hostAddress?.trim() || ''
  return host ? t('settings.ai.automation.watchHost', { host }) : t('settings.ai.automation.localHost')
}

function watchModeLabel(watch: AITerminalWatch): string {
  return watch.continuous ? t('settings.ai.automation.watchModeContinuous') : t('settings.ai.automation.watchModeOnce')
}

function repeatLabel(timer: AITimer): string {
  if (timer.repeat === 'daily') return t('settings.ai.automation.repeatDaily')
  if (timer.repeat === 'weekdays') return t('settings.ai.automation.repeatWeekdays')
  return ''
}

function formatFireAt(fireAt: string): string {
  const date = new Date(fireAt)
  if (Number.isNaN(date.getTime())) return fireAt
  return date.toLocaleString(undefined, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

function nextMorningNine(forceTomorrow: boolean, weekdaysOnly: boolean): Date {
  const target = new Date()
  target.setHours(9, 0, 0, 0)
  if (forceTomorrow || target.getTime() <= Date.now()) target.setDate(target.getDate() + 1)
  if (weekdaysOnly) {
    while (target.getDay() === 0 || target.getDay() === 6) target.setDate(target.getDate() + 1)
  }
  return target
}

function presetInput(preset: PresetId, message: string): AICreateTimerInput {
  if (preset === 'one') return { afterSeconds: 60, message, repeat: '' }
  if (preset === 'ten') return { afterSeconds: 600, message, repeat: '' }
  const target = preset === 'tomorrow' ? nextMorningNine(true, false) : nextMorningNine(false, preset === 'weekdays')
  const afterSeconds = Math.max(1, Math.ceil((target.getTime() - Date.now()) / 1000))
  return {
    afterSeconds,
    message,
    repeat: preset === 'daily' ? 'daily' : preset === 'weekdays' ? 'weekdays' : '',
  }
}

async function createFromPreset(preset: PresetId): Promise<void> {
  if (creatingPreset.value) return
  createError.value = ''
  const message = createMessage.value.trim()
  if (!message) {
    createError.value = t('settings.ai.automation.messageRequired')
    return
  }
  creatingPreset.value = preset
  try {
    const timer = await createAITimer(presetInput(preset, message))
    timers.value = [...timers.value.filter((item) => item.id !== timer.id), timer].sort(
      (left, right) => Date.parse(left.fireAt) - Date.parse(right.fireAt),
    )
    createMessage.value = ''
    toast.success(t('settings.ai.automation.created', { time: formatFireAt(timer.fireAt) }))
  } catch (cause) {
    createError.value = aiErrorMessage(cause, t('settings.ai.automation.createFailed'))
  } finally {
    creatingPreset.value = ''
  }
}

async function refresh(): Promise<void> {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const snapshot = await loadAIAutomationSnapshot()
    if (disposed) return
    timers.value = snapshot.timers ?? []
    watches.value = snapshot.watches ?? []
  } catch (cause) {
    if (disposed) return
    loadError.value = aiErrorMessage(cause, t('settings.ai.automation.loadFailed'))
  } finally {
    if (!disposed) loading.value = false
  }
}

async function cancelTimer(timer: AITimer): Promise<void> {
  if (cancelling.value) return
  cancelling.value = `timer:${timer.id}`
  try {
    await cancelAITimer(timer.id)
    timers.value = timers.value.filter((item) => item.id !== timer.id)
    toast.success(t('settings.ai.automation.timerCancelled'))
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('settings.ai.automation.cancelFailed')))
    void refresh()
  } finally {
    cancelling.value = ''
  }
}

async function cancelWatch(watch: AITerminalWatch): Promise<void> {
  if (cancelling.value) return
  cancelling.value = `watch:${watch.id}`
  try {
    await cancelAITerminalWatch(watch.id)
    watches.value = watches.value.filter((item) => item.id !== watch.id)
    toast.success(t('settings.ai.automation.watchCancelled'))
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('settings.ai.automation.cancelFailed')))
    void refresh()
  } finally {
    cancelling.value = ''
  }
}

onMounted(() => {
  void refresh()

  clock = window.setInterval(() => {
    now.value = Date.now()
  }, 1000)
})

onBeforeUnmount(() => {
  disposed = true
  if (clock !== undefined) window.clearInterval(clock)
})
</script>

<template>
  <div class="flex flex-col gap-4" data-ai-automation-settings>
    <QtermSettingsSectionHeader
      class="settings-subsection-header flex-cb mt-2 gap-3"
      :label="t('settings.ai.automation.title')"
      :description="t('settings.ai.automation.description')"
    >
      <template #actions>
        <RefreshIconButton
          :label="t('settings.ai.automation.refresh')"
          :spinning="loading"
          :disabled="loading"
          data-ai-automation-refresh
          @click="refresh"
        />
      </template>
    </QtermSettingsSectionHeader>

    <div
      class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-automation-card
    >
      <p class="m-0 text-xs text-qt-muted" data-ai-automation-hint>{{ t('settings.ai.automation.hint') }}</p>
      <p v-if="loading" class="m-0 text-xs text-qt-muted" data-ai-automation-loading>
        {{ t('settings.ai.automation.loading') }}
      </p>
      <p v-if="loadError" class="m-0 text-xs text-qt-danger" data-ai-automation-load-error>{{ loadError }}</p>

      <section
        class="flex flex-col gap-2 rounded-lg border border-solid border-qt-border px-2.5 py-2"
        data-ai-automation-create
      >
        <div class="flex items-center gap-1.5">
          <Plus class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
          <span class="text-xs font-medium text-qt-text">{{ t('settings.ai.automation.createTitle') }}</span>
        </div>
        <QtermInput
          v-model="createMessage"
          :maxlength="500"
          :placeholder="t('settings.ai.automation.messagePlaceholder')"
          :aria-label="t('settings.ai.automation.messagePlaceholder')"
          data-ai-automation-message
          @keydown.enter.prevent="createFromPreset('ten')"
        />
        <div class="flex flex-wrap items-center gap-1.5">
          <QtermButton
            v-for="preset in PRESET_OPTIONS"
            :key="preset.id"
            size="xs"
            variant="outline"
            type="button"
            :disabled="!!creatingPreset"
            :data-ai-automation-preset="preset.id"
            @click="createFromPreset(preset.id)"
          >
            {{ t(preset.labelKey) }}
          </QtermButton>
        </div>
        <p class="m-0 text-[11px] leading-relaxed text-qt-muted" data-ai-automation-create-hint>
          {{ t('settings.ai.automation.createHint') }}
        </p>
        <QtermFormMessage v-if="createError" variant="error" data-ai-automation-create-error>
          {{ createError }}
        </QtermFormMessage>
      </section>

      <QtermEmptyState
        v-if="!loading && !loadError && !timers.length && !watches.length"
        variant="outlined"
        class="min-h-[120px] py-6"
        :icon="Clock"
        :title="t('settings.ai.automation.emptyTitle')"
        :description="t('settings.ai.automation.emptyHint')"
        data-ai-automation-empty
      />

      <template v-if="timers.length || watches.length">
        <section class="flex flex-col gap-1.5" data-ai-automation-timers>
          <div class="flex min-w-0 items-center gap-2">
            <Clock class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
            <span class="text-xs font-medium text-qt-text">{{ t('settings.ai.automation.timers') }}</span>
            <span class="text-[11px] text-qt-muted" data-ai-automation-timers-count>{{ timers.length }}</span>
          </div>
          <p v-if="!timers.length" class="m-0 text-xs text-qt-muted" data-ai-automation-timers-empty>
            {{ t('settings.ai.automation.timersEmpty') }}
          </p>
          <div
            v-for="timer in timers"
            :key="timer.id"
            class="flex min-w-0 items-center gap-2 rounded-md border border-solid border-qt-border px-2.5 py-1.5"
            data-ai-automation-timer-row
          >
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
              <span class="truncate text-xs text-qt-text" :title="timer.message" data-ai-automation-timer-message>
                {{ timer.message }}
              </span>
              <span class="text-[11px] text-qt-muted" data-ai-automation-timer-time>
                {{ remainingLabel(timer.fireAt) }}
              </span>
              <span v-if="repeatLabel(timer)" class="text-[11px] text-qt-muted" data-ai-automation-timer-repeat>
                {{ repeatLabel(timer) }}
              </span>
            </span>
            <IconButton
              size="icon-sm"
              danger
              class="shrink-0"
              :disabled="!!cancelling"
              :label="t('settings.ai.automation.cancelTimerAria', { message: timer.message })"
              data-ai-automation-timer-cancel
              @click="cancelTimer(timer)"
            >
              <Trash2 class="size-3.5" aria-hidden="true" />
            </IconButton>
          </div>
        </section>

        <section class="flex flex-col gap-1.5" data-ai-automation-watches>
          <div class="flex min-w-0 items-center gap-2">
            <Eye class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
            <span class="text-xs font-medium text-qt-text">{{ t('settings.ai.automation.watches') }}</span>
            <span class="text-[11px] text-qt-muted" data-ai-automation-watches-count>{{ watches.length }}</span>
          </div>
          <p v-if="!watches.length" class="m-0 text-xs text-qt-muted" data-ai-automation-watches-empty>
            {{ t('settings.ai.automation.watchesEmpty') }}
          </p>
          <div
            v-for="watch in watches"
            :key="watch.id"
            class="flex min-w-0 items-center gap-2 rounded-md border border-solid border-qt-border px-2.5 py-1.5"
            data-ai-automation-watch-row
          >
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
              <span class="flex min-w-0 items-center gap-1.5" data-ai-automation-watch-heading>
                <span
                  class="inline-flex h-4 shrink-0 items-center rounded-full border border-solid px-1.5 text-[10px] leading-none font-medium"
                  :class="
                    watch.continuous
                      ? 'border-qt-accent/30 bg-qt-accent/10 text-qt-accent'
                      : 'border-qt-border bg-qt-subtle text-qt-muted'
                  "
                  data-ai-automation-watch-mode
                >
                  {{ watchModeLabel(watch) }}
                </span>
                <span class="truncate text-xs text-qt-text" :title="watchLabel(watch)" data-ai-automation-watch-label>
                  {{ watchLabel(watch) }}
                </span>
              </span>
              <span
                class="truncate font-mono text-[11px] text-qt-muted"
                :title="watch.pattern"
                data-ai-automation-watch-pattern
              >
                /{{ watch.pattern }}/
              </span>
              <span
                class="truncate text-[11px] text-qt-muted"
                :title="watchHostLabel(watch)"
                data-ai-automation-watch-session
              >
                {{ watchHostLabel(watch) }}
              </span>
            </span>
            <IconButton
              size="icon-sm"
              danger
              class="shrink-0"
              :disabled="!!cancelling"
              :label="t('settings.ai.automation.cancelWatchAria', { label: watchLabel(watch) })"
              data-ai-automation-watch-cancel
              @click="cancelWatch(watch)"
            >
              <Trash2 class="size-3.5" aria-hidden="true" />
            </IconButton>
          </div>
        </section>
      </template>
    </div>
  </div>
</template>

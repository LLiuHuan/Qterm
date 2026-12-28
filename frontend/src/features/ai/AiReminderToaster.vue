<script setup lang="ts">
import { computed, ref } from 'vue'
import { BellRing, Eye } from '@lucide/vue'
import { ToastDescription, ToastProvider, ToastRoot, ToastTitle, ToastViewport } from 'reka-ui'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import {
  acknowledgeReminderTimers,
  acknowledgeReminderWatch,
  aiReminderState,
  snoozeReminderTimers,
  type AiReminderWatch,
} from '../../services/aiReminderCenter'
import { toast } from '../../services/toast'

const { t } = useI18n()

const SNOOZE_OPTIONS = [
  { minutes: 10, key: 'shell.aiChat.reminders.snooze10' },
  { minutes: 30, key: 'shell.aiChat.reminders.snooze30' },
  { minutes: 60, key: 'shell.aiChat.reminders.snooze60' },
] as const

const timers = computed(() => aiReminderState.timers)
const watches = computed(() => aiReminderState.watches)
const busy = ref('')
const watchBusy = ref('')

const multiple = computed(() => timers.value.length > 1)
const timersTitle = computed(() =>
  multiple.value
    ? t('shell.aiChat.reminders.missedTitle', { count: timers.value.length })
    : t('shell.aiChat.agent.timerNotificationTitle'),
)

function repeatLabel(timer: { repeat?: string }): string {
  if (timer.repeat === 'daily') return t('settings.ai.automation.repeatDaily')
  if (timer.repeat === 'weekdays') return t('settings.ai.automation.repeatWeekdays')
  return ''
}

function timerRepeatLabel(timer: (typeof timers.value)[number]): string {
  return repeatLabel(timer)
}

async function acknowledgeTimers(): Promise<void> {
  if (busy.value) return
  busy.value = 'ack'
  try {
    await acknowledgeReminderTimers(timers.value.map((timer) => timer.id))
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('shell.aiChat.reminders.acknowledgeFailed')))
  } finally {
    busy.value = ''
  }
}

async function snoozeTimers(minutes: number): Promise<void> {
  if (busy.value) return
  busy.value = 'snooze'
  try {
    await snoozeReminderTimers(
      timers.value.map((timer) => timer.id),
      minutes,
    )
  } catch (cause) {
    toast.error(aiErrorMessage(cause, t('shell.aiChat.reminders.snoozeFailed')))
  } finally {
    busy.value = ''
  }
}

function dismissWatch(watch: AiReminderWatch): void {
  if (watchBusy.value) return
  watchBusy.value = watch.key
  acknowledgeReminderWatch(watch.key)
  watchBusy.value = ''
}
</script>

<template>
  <ToastProvider :duration="0" :label="t('shell.aiChat.reminders.viewportLabel')">
    <ToastRoot
      v-if="timers.length"
      :duration="0"
      type="foreground"
      class="pointer-events-auto rounded-xl border border-solid border-qt-border bg-qt-panel p-3 text-qt-text shadow-lg"
      data-ai-reminder-toast="timers"
      :data-ai-reminder-count="timers.length"
    >
      <div class="flex items-start gap-2.5">
        <span
          class="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-full bg-qt-accent/12 text-qt-accent"
          aria-hidden="true"
        >
          <BellRing class="size-4" />
        </span>
        <div class="min-w-0 flex-1">
          <ToastTitle class="m-0 block text-xs font-semibold text-qt-text" data-ai-reminder-title>
            {{ timersTitle }}
          </ToastTitle>
          <template v-if="!multiple">
            <ToastDescription
              class="mt-0.5 block text-xs leading-relaxed break-words text-qt-muted"
              data-ai-reminder-message
            >
              {{ timers[0].message }}
            </ToastDescription>
            <p v-if="timerRepeatLabel(timers[0])" class="mt-0.5 mb-0 text-[11px] text-qt-muted" data-ai-reminder-repeat>
              {{ timerRepeatLabel(timers[0]) }}
            </p>
          </template>
          <template v-else>
            <ul class="mt-1 mb-0 flex max-h-48 list-none flex-col gap-1 overflow-y-auto p-0" data-ai-reminder-list>
              <li
                v-for="timer in timers"
                :key="timer.id"
                class="flex items-start gap-1.5 text-xs leading-snug text-qt-text"
                data-ai-reminder-item
              >
                <span class="mt-1.5 size-1 shrink-0 rounded-full bg-qt-accent" aria-hidden="true" />
                <span class="min-w-0 break-words">{{ timer.message }}</span>
                <span v-if="timerRepeatLabel(timer)" class="shrink-0 text-[10px] text-qt-muted" data-ai-reminder-repeat>
                  {{ timerRepeatLabel(timer) }}
                </span>
              </li>
            </ul>
          </template>
          <div class="mt-2.5 flex flex-wrap items-center gap-1">
            <button
              type="button"
              class="inline-flex h-7 items-center rounded-md border-0 bg-qt-accent px-2.5 text-xs font-medium text-qt-accent-text transition-colors hover:brightness-105 disabled:opacity-50"
              :disabled="!!busy"
              data-ai-reminder-ack
              @click="acknowledgeTimers"
            >
              {{ t('shell.aiChat.reminders.acknowledge') }}
            </button>
            <span class="mx-0.5 text-[11px] text-qt-muted">{{ t('shell.aiChat.reminders.later') }}</span>
            <button
              v-for="option in SNOOZE_OPTIONS"
              :key="option.minutes"
              type="button"
              class="inline-flex h-7 items-center rounded-md border-0 bg-transparent px-1.5 text-[11px] text-qt-muted transition-colors hover:bg-qt-hover hover:text-qt-text disabled:opacity-50"
              :disabled="!!busy"
              :data-ai-reminder-snooze="option.minutes"
              @click="snoozeTimers(option.minutes)"
            >
              {{ t(option.key) }}
            </button>
          </div>
        </div>
      </div>
    </ToastRoot>

    <ToastRoot
      v-for="watch in watches"
      :key="watch.key"
      :duration="0"
      type="foreground"
      class="pointer-events-auto rounded-xl border border-solid border-qt-border bg-qt-panel p-3 text-qt-text shadow-lg"
      data-ai-reminder-toast="watch"
      :data-ai-reminder-watch="watch.key"
    >
      <div class="flex items-start gap-2.5">
        <span
          class="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-full bg-qt-accent/12 text-qt-accent"
          aria-hidden="true"
        >
          <Eye class="size-4" />
        </span>
        <div class="min-w-0 flex-1">
          <ToastTitle class="m-0 block text-xs font-semibold text-qt-text" data-ai-reminder-title>
            {{ watch.title }}
          </ToastTitle>
          <ToastDescription
            class="mt-0.5 block text-xs leading-relaxed break-words text-qt-muted"
            data-ai-reminder-message
          >
            {{ watch.body }}
          </ToastDescription>
          <div class="mt-2.5">
            <button
              type="button"
              class="inline-flex h-7 items-center rounded-md border-0 bg-qt-accent px-2.5 text-xs font-medium text-qt-accent-text transition-colors hover:brightness-105 disabled:opacity-50"
              :disabled="watchBusy === watch.key"
              data-ai-reminder-ack
              @click="dismissWatch(watch)"
            >
              {{ t('shell.aiChat.reminders.acknowledge') }}
            </button>
          </div>
        </div>
      </div>
    </ToastRoot>

    <ToastViewport
      class="fixed right-4 bottom-4 z-[120] m-0 flex w-[min(22rem,calc(100vw-2rem))] list-none flex-col gap-2 p-0 outline-none"
    />
  </ToastProvider>
</template>

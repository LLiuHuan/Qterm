import { reactive } from 'vue'
import type { AIAutomationDue, AITerminalWatchHit, AITimer } from './aiAutomation'
import { dismissAIAutomationTimer, snoozeAIAutomationTimer } from './aiAutomation'
import { tryNotifyAgentApproval } from './aiNotifications'

type Translate = (key: string, params?: Record<string, string | number>) => string

export interface AiReminderWatch {
  key: string
  title: string
  body: string
  at: string
}

export interface AiReminderState {
  timers: AITimer[]
  watches: AiReminderWatch[]
}

export const aiReminderState = reactive<AiReminderState>({
  timers: [],
  watches: [],
})

export function isAiAppForeground(): boolean {
  if (typeof document === 'undefined') return false
  return document.visibilityState === 'visible' && document.hasFocus()
}

function timerSignature(timer: AITimer): string {
  return `${timer.id}:${timer.fireAt}:${timer.message}`
}

function fireAtValue(timer: AITimer): number {
  const value = Date.parse(timer.fireAt)
  return Number.isFinite(value) ? value : Number.MAX_SAFE_INTEGER
}

function sortTimers(timers: AITimer[]): AITimer[] {
  return [...timers].sort((left, right) => fireAtValue(left) - fireAtValue(right))
}

function normalizeTimers(timers: AITimer[] | null | undefined): AITimer[] {
  const byId = new Map<string, AITimer>()
  for (const timer of Array.isArray(timers) ? timers : []) {
    if (!timer || typeof timer.id !== 'string' || !timer.id) continue
    if (typeof timer.message !== 'string' || typeof timer.fireAt !== 'string') continue
    byId.set(timer.id, timer)
  }
  return sortTimers([...byId.values()])
}

function mergeTimers(current: AITimer[], incoming: AITimer[]): AITimer[] {
  const byId = new Map<string, AITimer>()
  for (const timer of current) byId.set(timer.id, timer)
  for (const timer of incoming) byId.set(timer.id, timer)
  return sortTimers([...byId.values()])
}

function watchKey(hit: AITerminalWatchHit): string {
  return `${hit.watch.id}:${hit.at ?? ''}`
}

const attemptedTimerNotifications = new Set<string>()
const attemptedWatchNotifications = new Set<string>()

function appendWatch(state: AiReminderState, hit: AITerminalWatchHit, t: Translate): void {
  const key = watchKey(hit)
  if (state.watches.some((item) => item.key === key)) return
  const body = hit.watch.label?.trim() || hit.watch.pattern
  state.watches.push({
    key,
    title: t('shell.aiChat.agent.watchNotificationTitle'),
    body,
    at: typeof hit.at === 'string' ? hit.at : '',
  })
}

function truncateCodePoints(text: string, max: number): string {
  if (text.length <= max) return text
  const chars = Array.from(text)
  return chars.length <= max ? text : `${chars.slice(0, max - 1).join('')}…`
}

async function notifyTimersInBackground(timers: AITimer[], t: Translate): Promise<boolean> {
  if (timers.length === 1) {
    return tryNotifyAgentApproval(
      t('shell.aiChat.agent.timerNotificationTitle'),
      truncateCodePoints(timers[0].message, 900),
    )
  }
  const lines = timers.slice(0, 5).map((timer) => `• ${timer.message}`)
  if (timers.length > 5) lines.push(`… +${timers.length - 5}`)
  const body = truncateCodePoints(lines.join('\n'), 900)
  return tryNotifyAgentApproval(t('shell.aiChat.reminders.missedTitle', { count: timers.length }), body)
}

export async function receiveAIAutomationDue(
  due: AIAutomationDue,
  t: Translate,
  foreground: boolean = isAiAppForeground(),
): Promise<void> {
  const timers = normalizeTimers(due.timers)
  const hits = Array.isArray(due.watches) ? due.watches : []

  if (foreground) {
    aiReminderState.timers = timers
    for (const hit of hits) appendWatch(aiReminderState, hit, t)
    return
  }

  const freshTimers = timers.filter((timer) => !attemptedTimerNotifications.has(timerSignature(timer)))
  if (freshTimers.length) {
    for (const timer of freshTimers) attemptedTimerNotifications.add(timerSignature(timer))
    const delivered = await notifyTimersInBackground(freshTimers, t)
    if (delivered) {
      const dismissed = new Set<string>()
      for (const timer of freshTimers) {
        const signature = timerSignature(timer)
        attemptedTimerNotifications.add(signature)
        try {
          await dismissAIAutomationTimer(timer.id)
          dismissed.add(timer.id)
          attemptedTimerNotifications.delete(signature)
        } catch {}
      }
      const remaining = mergeTimers(
        aiReminderState.timers,
        freshTimers.filter((timer) => !dismissed.has(timer.id)),
      )
      aiReminderState.timers = remaining.filter((timer) => !dismissed.has(timer.id))
    } else {
      aiReminderState.timers = mergeTimers(aiReminderState.timers, freshTimers)
    }
  }

  for (const hit of hits) {
    const key = watchKey(hit)
    if (attemptedWatchNotifications.has(key)) continue
    attemptedWatchNotifications.add(key)
    const body = hit.watch.label?.trim() || hit.watch.pattern
    const delivered = await tryNotifyAgentApproval(
      t('shell.aiChat.agent.watchNotificationTitle'),
      truncateCodePoints(body, 900),
    )
    if (!delivered) appendWatch(aiReminderState, hit, t)
  }
}

function reminderIds(ids: string[]): string[] {
  return [...new Set(ids.filter((id) => typeof id === 'string' && id.length > 0))]
}

async function settleTimers(ids: string[], action: (id: string) => Promise<AITimer>): Promise<void> {
  let firstError: unknown = null
  for (const id of reminderIds(ids)) {
    const timer = aiReminderState.timers.find((item) => item.id === id)
    try {
      await action(id)
      aiReminderState.timers = aiReminderState.timers.filter((item) => item.id !== id)
      if (timer) attemptedTimerNotifications.delete(timerSignature(timer))
    } catch (cause) {
      if (firstError == null) firstError = cause
    }
  }
  if (firstError != null) throw firstError
}

export async function acknowledgeReminderTimers(ids: string[]): Promise<void> {
  await settleTimers(ids, (id) => dismissAIAutomationTimer(id))
}

export async function snoozeReminderTimers(ids: string[], minutes: number): Promise<void> {
  await settleTimers(ids, (id) => snoozeAIAutomationTimer(id, minutes))
}

export function acknowledgeReminderWatch(key: string): void {
  aiReminderState.watches = aiReminderState.watches.filter((item) => item.key !== key)
}

export function resetAiReminderCenter(): void {
  aiReminderState.timers = []
  aiReminderState.watches = []
  attemptedTimerNotifications.clear()
  attemptedWatchNotifications.clear()
}

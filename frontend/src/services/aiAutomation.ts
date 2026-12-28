import type {
  AIAutomationDue,
  AIAutomationSnapshot,
  AITerminalWatch,
  AITerminalWatchHit,
  AITimer,
} from '../../bindings/changeme/internal/model/models'
import { hasWailsRuntime } from './runtime'

export type { AIAutomationDue, AIAutomationSnapshot, AITerminalWatch, AITerminalWatchHit, AITimer }

export interface AIAutomationNotice {
  id: string
  title: string
  body: string
}

function normalizedDue(due: AIAutomationDue | null | undefined): AIAutomationDue {
  return {
    timers: Array.isArray(due?.timers) ? due.timers : [],
    watches: Array.isArray(due?.watches) ? due.watches : [],
  }
}

function normalizedSnapshot(snapshot: AIAutomationSnapshot | null | undefined): AIAutomationSnapshot {
  return {
    timers: Array.isArray(snapshot?.timers) ? snapshot.timers : [],
    watches: Array.isArray(snapshot?.watches) ? snapshot.watches : [],
  }
}

export async function pollAIAutomation(): Promise<AIAutomationDue> {
  if (!hasWailsRuntime()) return { timers: [], watches: [] }
  const api = await import('../../bindings/changeme/internal/app/service')
  return normalizedDue(await api.AIAutomationPoll())
}

export async function loadAIAutomationSnapshot(): Promise<AIAutomationSnapshot> {
  if (!hasWailsRuntime()) return { timers: [], watches: [] }
  const api = await import('../../bindings/changeme/internal/app/service')
  return normalizedSnapshot(await api.AIAutomationSnapshot())
}

export async function cancelAITimer(id: string): Promise<void> {
  if (!hasWailsRuntime()) throw new Error('AI automation is only available in the desktop app.')
  const api = await import('../../bindings/changeme/internal/app/service')
  await api.AICancelTimer(id)
}

export async function cancelAITerminalWatch(id: string): Promise<void> {
  if (!hasWailsRuntime()) throw new Error('AI automation is only available in the desktop app.')
  const api = await import('../../bindings/changeme/internal/app/service')
  await api.AICancelTerminalWatch(id)
}

export interface AICreateTimerInput {
  afterSeconds: number
  message: string
  repeat?: string
}

export async function createAITimer(input: AICreateTimerInput): Promise<AITimer> {
  if (!hasWailsRuntime()) throw new Error('AI automation is only available in the desktop app.')
  const api = await import('../../bindings/changeme/internal/app/service')
  return api.AICreateTimer({
    afterSeconds: input.afterSeconds,
    message: input.message,
    ...(input.repeat ? { repeat: input.repeat } : {}),
  })
}

export async function dismissAIAutomationTimer(id: string): Promise<AITimer> {
  if (!hasWailsRuntime()) throw new Error('AI automation is only available in the desktop app.')
  const api = await import('../../bindings/changeme/internal/app/service')
  return api.AIAutomationDismissTimer(id)
}

export async function snoozeAIAutomationTimer(id: string, minutes: number): Promise<AITimer> {
  if (!hasWailsRuntime()) throw new Error('AI automation is only available in the desktop app.')
  const api = await import('../../bindings/changeme/internal/app/service')
  return api.AIAutomationSnoozeTimer(id, minutes)
}

export function automationNotices(due: AIAutomationDue, t: (key: string) => string): AIAutomationNotice[] {
  const notices: AIAutomationNotice[] = []
  for (const timer of due.timers ?? []) {
    notices.push({
      id: `timer-${timer.id}`,
      title: t('shell.aiChat.agent.timerNotificationTitle'),
      body: timer.message,
    })
  }
  for (const hit of due.watches ?? []) {
    notices.push({
      id: `watch-${hit.watch.id}`,
      title: t('shell.aiChat.agent.watchNotificationTitle'),
      body: hit.watch.label?.trim() || hit.watch.pattern,
    })
  }
  return notices
}

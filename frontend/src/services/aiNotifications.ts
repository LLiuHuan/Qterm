import { hasWailsRuntime } from './runtime'
import type { NotificationPermission } from '../../bindings/changeme/internal/model/models'

export type { NotificationPermission }

const UNAVAILABLE_NOTIFICATION_PERMISSION: NotificationPermission = {
  available: false,
  authorized: false,
}

function normalizedPermission(value: NotificationPermission | null | undefined): NotificationPermission {
  return {
    available: Boolean(value?.available),
    authorized: Boolean(value?.authorized),
  }
}

export async function loadNotificationPermission(): Promise<NotificationPermission> {
  if (!hasWailsRuntime()) return { ...UNAVAILABLE_NOTIFICATION_PERMISSION }
  const { NotificationPermission } = await import('../../bindings/changeme/internal/app/service')
  return normalizedPermission(await NotificationPermission())
}

export async function requestNotificationPermission(): Promise<NotificationPermission> {
  if (!hasWailsRuntime()) return { ...UNAVAILABLE_NOTIFICATION_PERMISSION }
  const { RequestNotificationPermission } = await import('../../bindings/changeme/internal/app/service')
  return normalizedPermission(await RequestNotificationPermission())
}

export async function ensureNotificationPermission(): Promise<NotificationPermission> {
  const current = await loadNotificationPermission()
  if (!current.available || current.authorized) return current
  return requestNotificationPermission()
}

export async function notifyAgentApproval(title: string, body: string): Promise<void> {
  if (!hasWailsRuntime()) return
  const { NotifyAgentApproval } = await import('../../bindings/changeme/internal/app/service')
  await NotifyAgentApproval(title, body)
}

export async function tryNotifyAgentApproval(title: string, body: string): Promise<boolean> {
  if (!hasWailsRuntime()) return false
  try {
    await notifyAgentApproval(title, body)
    return true
  } catch {
    return false
  }
}

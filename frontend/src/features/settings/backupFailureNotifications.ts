import { Events } from '@wailsio/runtime'
import { NotifyBackupFailure } from '../../../bindings/changeme/internal/app/service'
import { currentLocale, translate, type AppLocale } from '@/locales'

export const BACKUP_FAILED_EVENT = 'backup:failed'

export interface BackupFailureEventPayload {
  at: string
  trigger: string
  errorCode: string
  errorKey: string
  consecutiveFailures: number
  nextRetryAt: string | null
}

export interface BackupFailureNotificationCopy {
  title: string
  body: string
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : null
}

export function parseBackupFailurePayload(input: unknown): BackupFailureEventPayload | null {
  let raw = input
  const wrapper = asRecord(raw)
  if (wrapper && 'data' in wrapper) raw = wrapper.data
  if (typeof raw === 'string') {
    try {
      raw = JSON.parse(raw)
    } catch {
      return null
    }
  }
  const payload = asRecord(raw)
  if (!payload) return null
  const failures = payload.consecutiveFailures
  if (typeof failures !== 'number' || !Number.isFinite(failures) || failures < 1) return null
  const trigger = typeof payload.trigger === 'string' ? payload.trigger : ''
  if (trigger && trigger !== 'scheduled') return null
  const nextRetryAt = typeof payload.nextRetryAt === 'string' && payload.nextRetryAt.trim() ? payload.nextRetryAt : null
  return {
    at: typeof payload.at === 'string' ? payload.at : '',
    trigger: trigger || 'scheduled',
    errorCode: typeof payload.errorCode === 'string' ? payload.errorCode : '',
    errorKey: typeof payload.errorKey === 'string' ? payload.errorKey : '',
    consecutiveFailures: Math.floor(failures),
    nextRetryAt,
  }
}

function formatLocalTimestamp(value: string, locale: AppLocale): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  try {
    return new Intl.DateTimeFormat(locale, {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    }).format(date)
  } catch {
    return date.toLocaleString()
  }
}

export function buildBackupFailureNotificationCopy(payload: BackupFailureEventPayload): BackupFailureNotificationCopy {
  const failures = Math.max(1, Math.floor(payload.consecutiveFailures))
  const locale = currentLocale()
  const nextRetryTime = payload.nextRetryAt ? formatLocalTimestamp(payload.nextRetryAt, locale) : ''
  const title = translate('settings.backup.notifications.failureTitle')
  const body = nextRetryTime
    ? translate('settings.backup.notifications.failureBodyWithRetry', { failures, time: nextRetryTime })
    : translate('settings.backup.notifications.failureBodyNoRetry', { failures })
  return { title, body }
}

export async function dispatchBackupFailureNotification(input: unknown): Promise<boolean> {
  const payload = parseBackupFailurePayload(input)
  if (!payload) return false
  const { title, body } = buildBackupFailureNotificationCopy(payload)
  try {
    await NotifyBackupFailure(title, body)
    return true
  } catch {
    return false
  }
}

export function subscribeBackupFailureNotifications(): () => void {
  return Events.On(BACKUP_FAILED_EVENT, (event: unknown) => {
    void dispatchBackupFailureNotification(event)
  })
}

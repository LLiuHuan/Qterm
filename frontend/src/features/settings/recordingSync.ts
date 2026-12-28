import type { RecordingSyncStatus } from '../../../bindings/changeme/internal/app/models'
import type { TerminalRecording } from '../../../bindings/changeme/internal/model/models'

const ACTIVE_RECORDING_STATUSES = new Set(['recording', 'paused'])

export const RECORDING_LIST_LIMIT = 20

export function isFinishedRecording(recording: TerminalRecording): boolean {
  const status = (recording.status ?? '').trim().toLowerCase()
  return !ACTIVE_RECORDING_STATUSES.has(status)
}

export function selectRecentRecordings(
  recordings: readonly TerminalRecording[] | null | undefined,
  limit = RECORDING_LIST_LIMIT,
): { shown: TerminalRecording[]; total: number } {
  const finished = (recordings ?? []).filter(isFinishedRecording)
  const sorted = [...finished].sort((left, right) => {
    const byTime = Date.parse(right.startedAt) - Date.parse(left.startedAt)
    if (Number.isFinite(byTime) && byTime !== 0) return byTime
    return left.id.localeCompare(right.id)
  })
  const safeLimit = Math.max(0, Math.floor(limit))
  return { shown: sorted.slice(0, safeLimit), total: sorted.length }
}

export type RecordingBlockReason =
  'e2eNotConfigured' | 'e2eDisabled' | 'deviceRevoked' | 'targetUnsupported' | 'targetMismatch' | 'notReady'

export function recordingSyncBlockReason(status: RecordingSyncStatus | null | undefined): RecordingBlockReason | null {
  if (!status) return 'notReady'
  if (!status.e2eConfigured) return 'e2eNotConfigured'
  if (!status.e2eEnabled) return 'e2eDisabled'
  if (status.e2eDeviceRevoked) return 'deviceRevoked'
  if (status.targetUnsupported) return 'targetUnsupported'
  if (status.targetMismatch) return 'targetMismatch'
  if (!status.e2eReady) return 'notReady'
  return null
}

export function formatRecordingBytes(bytes: number, empty = '—'): string {
  if (!Number.isFinite(bytes) || bytes < 0) return empty
  if (bytes === 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  if (unit === 0) return `${Math.round(value)} B`
  const rounded = value >= 100 ? Math.round(value) : Math.round(value * 10) / 10
  return `${rounded} ${units[unit]}`
}

export interface RecordingSyncSummary {
  uploaded: number
  skipped: number
  failed: number
  remaining: number
  remoteCount: number
  tombstones: number
}

export function normalizeSyncResult(result: Partial<RecordingSyncSummary> | null | undefined): RecordingSyncSummary {
  const pick = (value: number | undefined): number =>
    Number.isFinite(value) ? Math.max(0, Math.trunc(value!) ?? 0) : 0
  return {
    uploaded: pick(result?.uploaded),
    skipped: pick(result?.skipped),
    failed: pick(result?.failed),
    remaining: pick(result?.remaining),
    remoteCount: pick(result?.remoteCount),
    tombstones: pick(result?.tombstones),
  }
}

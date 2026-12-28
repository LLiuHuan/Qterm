import type { SyncConflictDiff, SyncConflictFieldDiff } from '../../../bindings/changeme/internal/e2esync/models'

export type ConflictDiffValueKind = 'raw' | 'empty' | 'missing' | 'deleted' | 'redacted'

export interface ConflictDiffValueView {
  kind: ConflictDiffValueKind
  value: string
}

export interface ConflictDiffFieldView {
  field: string
  current: ConflictDiffValueView
  candidate: ConflictDiffValueView
  redacted: boolean
  truncated: boolean
}

const EMPTY_VIEW: ConflictDiffValueView = { kind: 'missing', value: '' }

function rawOrEmpty(value: string | null | undefined, present: boolean, deleted = false): ConflictDiffValueView {
  if (deleted) return { kind: 'deleted', value: '' }
  if (!present) return EMPTY_VIEW
  const text = typeof value === 'string' ? value : ''
  return text === '' ? { kind: 'empty', value: '' } : { kind: 'raw', value: text }
}

export function conflictDiffFieldViews(diff: SyncConflictDiff | null | undefined): ConflictDiffFieldView[] {
  if (!diff || !Array.isArray(diff.fields)) return []
  const globalRedacted = diff.redacted === true
  const globalTruncated = diff.truncated === true
  return diff.fields.map((field: SyncConflictFieldDiff) => {
    const redacted = globalRedacted || field.redacted === true
    const truncated = !redacted && (globalTruncated || field.truncated === true)
    const current: ConflictDiffValueView = redacted
      ? { kind: 'redacted', value: '' }
      : rawOrEmpty(field.currentValue, field.currentPresent === true, diff.currentDeleted === true)
    const candidate: ConflictDiffValueView = redacted
      ? { kind: 'redacted', value: '' }
      : rawOrEmpty(field.candidateValue, field.candidatePresent === true)
    return {
      field: typeof field.field === 'string' ? field.field : '',
      current,
      candidate,
      redacted,
      truncated,
    }
  })
}

export function isCurrentRecordDeleted(diff: SyncConflictDiff | null | undefined): boolean {
  return diff?.currentDeleted === true
}

export function hasAnyRedactedDiffField(diff: SyncConflictDiff | null | undefined): boolean {
  if (!diff) return false
  if (diff.redacted === true) return true
  return Array.isArray(diff.fields) && diff.fields.some((field) => field.redacted === true)
}

export function hasAnyTruncatedDiffField(diff: SyncConflictDiff | null | undefined): boolean {
  if (!diff) return false
  if (diff.redacted === true) return false
  if (diff.truncated === true) return true
  return Array.isArray(diff.fields) && diff.fields.some((field) => field.redacted !== true && field.truncated === true)
}

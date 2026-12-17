import { reactive } from 'vue'
import {
  SetTerminalReadOnly as setTerminalReadOnlyBinding,
  TerminalReadOnly as terminalReadOnlyBinding,
} from '../../../bindings/changeme/internal/app/service'

const readOnlySessionIds = reactive(new Set<string>())

export function isTerminalReadOnly(sessionId: string): boolean {
  return readOnlySessionIds.has(sessionId)
}

export async function setTerminalReadOnly(sessionId: string, readOnly: boolean): Promise<boolean> {
  if (!sessionId) return false
  const next = Boolean(readOnly)
  applyLocal(sessionId, next)
  try {
    const confirmed = await setTerminalReadOnlyBinding(sessionId, next)

    applyLocal(sessionId, Boolean(confirmed))
    return Boolean(confirmed)
  } catch {
    if (next) {
      return true
    }

    applyLocal(sessionId, true)
    return true
  }
}

export async function syncTerminalReadOnly(sessionId: string): Promise<boolean> {
  if (!sessionId) return false
  try {
    const readOnly = Boolean(await terminalReadOnlyBinding(sessionId))
    applyLocal(sessionId, readOnly)
    return readOnly
  } catch {
    return isTerminalReadOnly(sessionId)
  }
}

export function forgetTerminalReadOnly(sessionId: string): void {
  readOnlySessionIds.delete(sessionId)
}

function applyLocal(sessionId: string, readOnly: boolean): void {
  if (readOnly) readOnlySessionIds.add(sessionId)
  else readOnlySessionIds.delete(sessionId)
}

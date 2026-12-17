import { reactive, readonly, ref } from 'vue'
import { sendTerminalInput } from '../../services/terminal'
import { subscribeTerminalOutput, subscribeTerminalShellSignal } from './terminalSessionSignals'

export const MACRO_STEP_TIMEOUT_MS = 20_000

export const MACRO_QUIET_MIN_MS = 400

export const MACRO_QUIET_MS = 700

const MACRO_POLL_MS = 120

export type MacroRunReason = 'empty' | 'busy' | 'cancelled' | 'timeout' | 'send-failed'

export interface MacroRunProgress {
  index: number
  total: number
  command: string
}

export interface MacroRunResult {
  ok: boolean

  stopAt: number
  total: number
  reason?: MacroRunReason
}

interface ActiveRun {
  cancelled: boolean
}

const runs = new Map<string, ActiveRun>()

const activeRunIds = reactive(new Set<string>())

const revision = ref(0)
export const macroRunRevision = readonly(revision)

function bumpRunRevision(): void {
  revision.value += 1
}

export function isMacroRunning(sessionId: string): boolean {
  return activeRunIds.has(sessionId)
}

export function cancelMacroRun(sessionId: string): void {
  const run = runs.get(sessionId)
  if (run) run.cancelled = true
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms))
}

type StepOutcome = 'finished' | 'timeout' | 'cancelled' | 'send-failed'

function runStep(sessionId: string, command: string, run: ActiveRun): Promise<StepOutcome> {
  if (!sendTerminalInput(sessionId, `${command}\r`)) {
    return Promise.resolve('send-failed')
  }
  return new Promise<StepOutcome>((resolve) => {
    const startedAt = Date.now()
    let lastOutputAt = startedAt
    let settled = false

    const interval: { id: number | undefined } = { id: undefined }

    const cleanup = (): void => {
      if (interval.id !== undefined) window.clearInterval(interval.id)
      offOutput()
      offShell()
    }
    const finish = (outcome: StepOutcome): void => {
      if (settled) return
      settled = true
      cleanup()
      resolve(outcome)
    }

    const offOutput = subscribeTerminalOutput(sessionId, () => {
      lastOutputAt = Date.now()
    })
    const offShell = subscribeTerminalShellSignal(sessionId, (signal) => {
      if (signal.phase === 'D') finish('finished')
    })

    interval.id = window.setInterval(() => {
      if (run.cancelled) {
        finish('cancelled')
        return
      }
      const now = Date.now()
      const elapsed = now - startedAt
      if (elapsed > MACRO_STEP_TIMEOUT_MS) {
        finish('timeout')
        return
      }

      if (elapsed > MACRO_QUIET_MIN_MS && now - lastOutputAt > MACRO_QUIET_MS) finish('finished')
    }, MACRO_POLL_MS)
  })
}

export async function runMacro(
  sessionId: string,
  lines: readonly string[],
  options: { onProgress?: (progress: MacroRunProgress) => void } = {},
): Promise<MacroRunResult> {
  const commands = lines.map((line) => line.trim()).filter(Boolean)
  const total = commands.length
  if (!sessionId || total === 0) return { ok: false, stopAt: 0, total: 0, reason: 'empty' }
  if (runs.has(sessionId)) return { ok: false, stopAt: 0, total, reason: 'busy' }

  const run: ActiveRun = { cancelled: false }
  runs.set(sessionId, run)
  activeRunIds.add(sessionId)
  bumpRunRevision()
  try {
    for (let index = 0; index < total; index += 1) {
      const command = commands[index]
      options.onProgress?.({ index: index + 1, total, command })

      if (run.cancelled) return { ok: false, stopAt: index, total, reason: 'cancelled' }
      const outcome = await runStep(sessionId, command, run)
      if (outcome === 'cancelled') return { ok: false, stopAt: index + 1, total, reason: 'cancelled' }
      if (outcome === 'timeout' || outcome === 'send-failed') {
        return { ok: false, stopAt: index + 1, total, reason: outcome }
      }

      await sleep(0)
    }
    return { ok: true, stopAt: total, total }
  } finally {
    if (runs.get(sessionId) === run) {
      runs.delete(sessionId)
      activeRunIds.delete(sessionId)
      bumpRunRevision()
    }
  }
}

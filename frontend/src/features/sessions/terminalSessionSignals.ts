export type TerminalShellPhase = 'A' | 'B' | 'C' | 'D'

export interface TerminalShellSignal {
  phase: TerminalShellPhase

  exitCode?: number
}

type Listener<T> = (value: T) => void

const outputListeners = new Map<string, Set<Listener<void>>>()
const shellListeners = new Map<string, Set<Listener<TerminalShellSignal>>>()
const lastOutputAt = new Map<string, number>()

function addListener<T>(map: Map<string, Set<Listener<T>>>, sessionId: string, listener: Listener<T>): () => void {
  if (!sessionId) return () => undefined
  let bucket = map.get(sessionId)
  if (!bucket) {
    bucket = new Set()
    map.set(sessionId, bucket)
  }
  bucket.add(listener)
  return () => {
    bucket.delete(listener)
    if (bucket.size === 0) map.delete(sessionId)
  }
}

export function noteTerminalOutput(sessionId: string): void {
  if (!sessionId) return
  lastOutputAt.set(sessionId, Date.now())
  const bucket = outputListeners.get(sessionId)
  if (!bucket) return
  for (const listener of bucket) listener()
}

export function terminalLastOutputAt(sessionId: string): number {
  return lastOutputAt.get(sessionId) ?? 0
}

export function subscribeTerminalOutput(sessionId: string, listener: Listener<void>): () => void {
  return addListener(outputListeners, sessionId, listener)
}

export function publishTerminalShellSignal(sessionId: string, signal: TerminalShellSignal): void {
  if (!sessionId) return
  const bucket = shellListeners.get(sessionId)
  if (!bucket) return
  for (const listener of bucket) listener(signal)
}

export function subscribeTerminalShellSignal(sessionId: string, listener: Listener<TerminalShellSignal>): () => void {
  return addListener(shellListeners, sessionId, listener)
}

export function forgetTerminalSessionSignals(sessionId: string): void {
  if (!sessionId) return
  outputListeners.delete(sessionId)
  shellListeners.delete(sessionId)
  lastOutputAt.delete(sessionId)
}

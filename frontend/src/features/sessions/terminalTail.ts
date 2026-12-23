export const TERMINAL_TAIL_LINES = 80

export const TERMINAL_TAIL_MAX_LINES = 500

type TailReader = (maxLines: number) => string

const readers = new Map<string, TailReader>()

export function registerTerminalTailReader(sessionId: string, reader: TailReader): void {
  if (!sessionId) return
  readers.set(sessionId, reader)
}

export function forgetTerminalTailReader(sessionId: string): void {
  if (!sessionId) return
  readers.delete(sessionId)
}

export function readTerminalTail(sessionId: string, maxLines = TERMINAL_TAIL_LINES): string {
  if (!sessionId) return ''
  const reader = readers.get(sessionId)
  if (!reader) return ''
  const requested = Number.isFinite(maxLines) ? Math.trunc(maxLines) : TERMINAL_TAIL_LINES
  const limit = Math.min(TERMINAL_TAIL_MAX_LINES, Math.max(1, requested))
  try {
    return reader(limit)
  } catch {
    return ''
  }
}

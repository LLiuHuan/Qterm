import { computed, readonly, ref } from 'vue'

export const MACRO_MAX_LINES = 100

export const MACRO_MAX_LINE_CHARS = 4096

type EscapeState = 'normal' | 'esc' | 'csi' | 'ss3' | 'string' | 'stringEsc'

interface MacroRecording {
  sessionId: string
  lines: string[]
  buffer: string
  startedAt: number
  escape: EscapeState
  overflowed: boolean
}

let recording: MacroRecording | null = null

const revision = ref(0)

function bump(): void {
  revision.value += 1
}

export const macroRecordingRevision = readonly(revision)

export const macroRecordingSnapshot = computed(() => {
  const revisionTick = revision.value
  const active = recording
  const pending = active?.buffer.trim() ? 1 : 0
  return {
    revisionTick,
    sessionId: active?.sessionId ?? null,
    lineCount: active ? active.lines.length + pending : 0,
    overflowed: active?.overflowed ?? false,
  }
})

export function macroRecordingSessionId(): string | null {
  return recording?.sessionId ?? null
}

export function isMacroRecording(sessionId?: string | null): boolean {
  if (!recording) return false
  if (!sessionId) return true
  return recording.sessionId === sessionId
}

export function macroRecordedLineCount(): number {
  if (!recording) return 0
  return recording.lines.length + (recording.buffer.trim() ? 1 : 0)
}

export function macroRecordingOverflowed(): boolean {
  return recording?.overflowed ?? false
}

export function startMacroRecording(sessionId: string): void {
  if (!sessionId) return
  recording = {
    sessionId,
    lines: [],
    buffer: '',
    startedAt: Date.now(),
    escape: 'normal',
    overflowed: false,
  }
  bump()
}

export function stopMacroRecording(): string[] {
  const lines = recording ? commitBuffer(recording) : []
  recording = null
  bump()
  return lines
}

export function cancelMacroRecording(): void {
  if (!recording) return
  recording = null
  bump()
}

function commitBuffer(state: MacroRecording): string[] {
  const all = [...state.lines]
  const pending = state.buffer.trim()
  if (pending) all.push(pending)
  state.buffer = ''
  return all
}

export function feedMacroRecording(sessionId: string, data: string): void {
  const state = recording
  if (!state || state.sessionId !== sessionId || !data) return
  for (const char of data) {
    appendChar(state, char)
  }
  bump()
}

function appendChar(state: MacroRecording, char: string): void {
  const code = char.codePointAt(0) ?? 0
  if (state.escape !== 'normal') {
    advanceEscape(state, char, code)
    return
  }

  if (code === 0x0d || code === 0x0a) {
    const line = state.buffer.trim()
    state.buffer = ''
    if (!line) return
    if (state.lines.length >= MACRO_MAX_LINES) {
      state.overflowed = true
      return
    }
    state.lines.push(line)
    return
  }
  if (code === 0x7f || code === 0x08) {
    state.buffer = Array.from(state.buffer).slice(0, -1).join('')
    return
  }
  if (code === 0x1b) {
    state.escape = 'esc'
    return
  }

  if (code < 0x20 && code !== 0x09) return
  if (code === 0x7f) return
  if (Array.from(state.buffer).length >= MACRO_MAX_LINE_CHARS) return
  state.buffer += char
}

function advanceEscape(state: MacroRecording, char: string, code: number): void {
  switch (state.escape) {
    case 'esc':
      if (char === '[') state.escape = 'csi'
      else if (char === 'O') state.escape = 'ss3'
      else if (char === ']' || char === 'P' || char === '^' || char === '_') state.escape = 'string'
      else if (code === 0x1b) state.escape = 'esc'
      else state.escape = 'normal'
      return
    case 'csi':
      if (code === 0x1b) state.escape = 'esc'
      else if (code >= 0x40 && code <= 0x7e) state.escape = 'normal'
      return
    case 'ss3':
      state.escape = code === 0x1b ? 'esc' : 'normal'
      return
    case 'string':
      if (code === 0x07) state.escape = 'normal'
      else if (code === 0x1b) state.escape = 'stringEsc'
      return
    case 'stringEsc':
      state.escape = char === '\\' ? 'normal' : 'string'
      return
    default:
      state.escape = 'normal'
  }
}

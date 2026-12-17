import type { Terminal, IDisposable } from '@xterm/xterm'

export const OSC52_MAX_BYTES = 100 * 1024

const MAX_BASE64_LENGTH = Math.ceil((OSC52_MAX_BYTES * 4) / 3) + 4

const CLIPBOARD_SELECTION_PATTERN = /^(?:[cpsw]|[0-7])$/i

export interface Osc52Result {
  text: string | null

  oversized: number | null
}

export function decodeOsc52Payload(payload: string): Osc52Result {
  const separator = payload.indexOf(';')
  if (separator < 0) return { text: null, oversized: null }

  const selection = payload.slice(0, separator).trim()
  const encoded = payload.slice(separator + 1).trim()
  if (!CLIPBOARD_SELECTION_PATTERN.test(selection)) return { text: null, oversized: null }

  if (!encoded || encoded === '?') return { text: null, oversized: null }
  if (encoded.length > MAX_BASE64_LENGTH) return { text: null, oversized: decodedSizeLowerBound(encoded) }

  let bytes: Uint8Array
  try {
    bytes = base64ToBytes(encoded)
  } catch {
    return { text: null, oversized: null }
  }
  if (bytes.byteLength > OSC52_MAX_BYTES) return { text: null, oversized: bytes.byteLength }
  return { text: new TextDecoder('utf-8', { fatal: false }).decode(bytes), oversized: null }
}

function decodedSizeLowerBound(encoded: string): number {
  return Math.floor((encoded.replace(/=+$/, '').length * 3) / 4)
}

function base64ToBytes(encoded: string): Uint8Array {
  const binary = atob(encoded.replace(/[\r\n\s]/g, ''))
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index)
  return bytes
}

export interface Osc52Options {
  enabled: () => boolean

  onOversized?: (bytes: number) => void

  writeClipboard?: (text: string) => void | Promise<void>
}

export function registerOsc52Clipboard(terminal: Terminal, options: Osc52Options): IDisposable {
  return terminal.parser.registerOscHandler(52, (payload: string) => {
    const result = decodeOsc52Payload(payload)
    if (result.oversized !== null) {
      if (options.enabled()) options.onOversized?.(result.oversized)
      return true
    }
    if (result.text === null || !options.enabled()) return true
    const text = result.text
    const write = options.writeClipboard ?? ((value: string) => navigator.clipboard.writeText(value))

    void Promise.resolve()
      .then(() => write(text))
      .catch(() => undefined)
    return true
  })
}

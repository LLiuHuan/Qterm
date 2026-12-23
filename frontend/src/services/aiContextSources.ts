export type AiContextSourceKind = 'terminal' | 'selection' | 'file'

export interface AiContextSource {
  id: string
  kind: AiContextSourceKind
  label: string

  text: string

  truncated?: boolean

  fullText?: string

  offset?: number

  part?: number
}

export interface ContextSourceInput {
  id?: string
  kind: AiContextSourceKind
  label: string
  text: string
  truncated?: boolean
  fullText?: string
  offset?: number
  part?: number
}

export type ContextSourceErrorCode =
  | 'file_unreadable'
  | 'source_limit'
  | 'source_empty'
  | 'file_too_large'
  | 'file_binary'
  | 'memory_limit'
  | 'context_budget'
  | 'invalid_source'

export interface ContextSourceError {
  code: ContextSourceErrorCode
  message?: string
}

export interface AddContextSourceResult {
  source?: AiContextSource
  error?: ContextSourceError
}

export interface ContextBudget {
  windowTokens: number

  budgetTokens: number

  ratio: number
}

export interface ContextBudgetOptions {
  windowTokens?: number | null

  budgetTokens?: number | null
}

export interface ContextTruncation {
  sourceId: string
  totalTokens: number
  includedTokens: number

  nextOffset?: number
}

export interface BuildAiContextResult {
  text: string
  bytes: number
  tokens: number
  windowTokens: number
  budgetTokens: number
  truncatedSourceIds: string[]
  truncations: ContextTruncation[]
  error?: ContextSourceError
}

export const AI_CONTEXT_SOURCE_LIMIT = 6
export const AI_CONTEXT_DEFAULT_WINDOW_TOKENS = 128_000
export const AI_CONTEXT_MIN_WINDOW_TOKENS = 8_000
export const AI_CONTEXT_MAX_WINDOW_TOKENS = 2_000_000
export const AI_CONTEXT_BUDGET_RATIO = 0.25
export const AI_CONTEXT_MIN_BUDGET_TOKENS = 4_000
export const AI_CONTEXT_MAX_BUDGET_TOKENS = 48_000

export const AI_CONTEXT_FILE_LIMIT_BYTES = 2 * 1024 * 1024

export const AI_CONTEXT_MEMORY_HARD_LIMIT_BYTES = 8 * 1024 * 1024

const TERMINAL_TRUNCATION_MARKER = '[terminal context truncated]\n'
const CONTENT_TRUNCATION_MARKER = '\n[context truncated]\n'

let sourceSequence = 0

function nextSourceId(kind: AiContextSourceKind): string {
  sourceSequence += 1
  return `ai-context-${kind}-${Date.now().toString(36)}-${sourceSequence.toString(36)}`
}

export function byteLength(value: string): number {
  return new TextEncoder().encode(value).byteLength
}

export function truncateUtf8Tail(value: string, maxBytes: number): { text: string; truncated: boolean } {
  if (maxBytes <= 0) return { text: '', truncated: value.length > 0 }
  const bytes = new TextEncoder().encode(value)
  if (bytes.byteLength <= maxBytes) return { text: value, truncated: false }

  let start = bytes.byteLength - maxBytes

  while (start < bytes.byteLength && (bytes[start]! & 0xc0) === 0x80) start += 1
  return { text: new TextDecoder().decode(bytes.slice(start)), truncated: true }
}

function isWideCodePoint(codePoint: number): boolean {
  return (
    (codePoint >= 0x2e80 && codePoint <= 0xa4cf) ||
    (codePoint >= 0xac00 && codePoint <= 0xd7a3) ||
    (codePoint >= 0xf900 && codePoint <= 0xfaff) ||
    (codePoint >= 0xfe30 && codePoint <= 0xfe4f) ||
    (codePoint >= 0xff00 && codePoint <= 0xff60) ||
    (codePoint >= 0xffe0 && codePoint <= 0xffe6) ||
    (codePoint >= 0x1f300 && codePoint <= 0x1faff) ||
    (codePoint >= 0x20000 && codePoint <= 0x3fffd)
  )
}

function charUnits(char: string): number {
  return isWideCodePoint(char.codePointAt(0) ?? 0) ? 4 : 1
}

export function estimateTokens(value: string): number {
  let units = 0
  for (const char of value) units += charUnits(char)
  return Math.ceil(units / 4)
}

export function formatContextTokens(tokens: number): string {
  const safe = Math.max(0, Math.round(tokens))
  if (safe >= 1_000_000) {
    const value = safe / 1_000_000
    return `${Number.isInteger(value) ? value : value.toFixed(1)}M`
  }
  if (safe >= 1_000) {
    const value = safe / 1_000
    return `${Number.isInteger(value) ? value : value.toFixed(value >= 100 ? 0 : 1)}K`
  }
  return String(safe)
}

export function inferContextWindowTokens(model: string): number {
  const normalized = (model ?? '').toLowerCase()
  if (!normalized) return AI_CONTEXT_DEFAULT_WINDOW_TOKENS
  if (/claude/.test(normalized)) return 200_000
  if (/gemini/.test(normalized)) return 1_000_000
  if (/gpt-4\.1/.test(normalized)) return 1_000_000
  if (/gpt-4o|gpt-4-turbo|gpt-4\.5|gpt-5|(?:^|[^a-z0-9])o[134](?:-|$)/.test(normalized)) return 128_000
  if (/deepseek/.test(normalized)) return 64_000
  if (/qwen|kimi|moonshot|glm|zhipu|minimax|cohere|command-r/.test(normalized)) return 128_000
  if (/grok/.test(normalized)) return 131_072
  if (/llama|mistral|mixtral/.test(normalized)) return 32_000
  return AI_CONTEXT_DEFAULT_WINDOW_TOKENS
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

export function resolveContextBudget(options: ContextBudgetOptions = {}): ContextBudget {
  const requestedWindow =
    typeof options.windowTokens === 'number' && Number.isFinite(options.windowTokens) && options.windowTokens > 0
      ? Math.round(options.windowTokens)
      : AI_CONTEXT_DEFAULT_WINDOW_TOKENS
  const windowTokens = clamp(requestedWindow, AI_CONTEXT_MIN_WINDOW_TOKENS, AI_CONTEXT_MAX_WINDOW_TOKENS)

  const explicitBudget = options.budgetTokens
  let budgetTokens: number
  if (typeof explicitBudget === 'number' && Number.isFinite(explicitBudget) && explicitBudget > 0) {
    budgetTokens = clamp(Math.floor(explicitBudget), 64, AI_CONTEXT_MAX_BUDGET_TOKENS)
  } else {
    budgetTokens = clamp(
      Math.round(windowTokens * AI_CONTEXT_BUDGET_RATIO),
      AI_CONTEXT_MIN_BUDGET_TOKENS,
      AI_CONTEXT_MAX_BUDGET_TOKENS,
    )
  }
  return { windowTokens, budgetTokens, ratio: budgetTokens / windowTokens }
}

function takePrefixWithinTokens(value: string, maxTokens: number): string {
  if (maxTokens <= 0) return ''
  const limit = maxTokens * 4
  let units = 0
  let end = 0
  for (const char of value) {
    const cost = charUnits(char)
    if (units + cost > limit) break
    units += cost
    end += char.length
  }
  return value.slice(0, end)
}

function takeTailWithinTokens(value: string, maxTokens: number): string {
  if (maxTokens <= 0) return ''
  const limit = maxTokens * 4
  const chars = Array.from(value)
  let units = 0
  let start = chars.length
  while (start > 0) {
    const cost = charUnits(chars[start - 1]!)
    if (units + cost > limit) break
    units += cost
    start -= 1
  }
  return chars.slice(start).join('')
}

function validKind(value: unknown): value is AiContextSourceKind {
  return value === 'terminal' || value === 'selection' || value === 'file'
}

function cleanInput(input: ContextSourceInput): ContextSourceInput | null {
  if (!validKind(input.kind)) return null
  const label = input.label.trim()
  if (!label || typeof input.text !== 'string' || !input.text.trim()) return null
  return { ...input, label, text: input.text }
}

export function createContextSource(input: ContextSourceInput): AddContextSourceResult {
  const cleaned = cleanInput(input)
  if (!cleaned) return { error: { code: 'invalid_source' } }
  const source: AiContextSource = {
    id: cleaned.id?.trim() || nextSourceId(cleaned.kind),
    kind: cleaned.kind,
    label: cleaned.label,
    text: cleaned.text,
    ...(cleaned.truncated ? { truncated: true } : {}),
    ...(cleaned.kind !== 'terminal' ? { fullText: cleaned.fullText ?? cleaned.text } : {}),
    ...(cleaned.offset && cleaned.offset > 0 ? { offset: cleaned.offset } : {}),
    ...(cleaned.part && cleaned.part > 1 ? { part: cleaned.part } : {}),
  }
  return { source }
}

export function addContextSource(
  sources: readonly AiContextSource[],
  input: ContextSourceInput,
): AddContextSourceResult & {
  sources: AiContextSource[]
} {
  if (sources.length >= AI_CONTEXT_SOURCE_LIMIT) {
    return { sources: [...sources], error: { code: 'source_limit' } }
  }
  const result = createContextSource(input)
  if (!result.source) return { sources: [...sources], error: result.error }
  const next = [...sources, result.source]
  const storedBytes = next.reduce((sum, source) => sum + byteLength(source.fullText ?? source.text), 0)
  if (storedBytes > AI_CONTEXT_MEMORY_HARD_LIMIT_BYTES) {
    return { sources: [...sources], error: { code: 'memory_limit' } }
  }
  return { source: result.source, sources: next }
}

export function removeContextSource(sources: readonly AiContextSource[], id: string): AiContextSource[] {
  return sources.filter((source) => source.id !== id)
}

export function clearContextSources(): AiContextSource[] {
  return []
}

function isBinaryUtf8(bytes: Uint8Array): boolean {
  if (bytes.includes(0)) return true
  try {
    const decoded = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    return decoded.includes('\u0000')
  } catch {
    return true
  }
}

export async function readContextFile(file: File): Promise<AddContextSourceResult> {
  if (file.size > AI_CONTEXT_FILE_LIMIT_BYTES) return { error: { code: 'file_too_large' } }
  const bytes = new Uint8Array(await file.arrayBuffer())
  if (isBinaryUtf8(bytes)) return { error: { code: 'file_binary' } }
  const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  return createContextSource({ kind: 'file', label: file.name, text })
}

function buildEntry(source: AiContextSource, text: string): string {
  return `[${source.label}]\n${text}\n`
}

export function buildContext(
  sources: readonly AiContextSource[],
  options: ContextBudgetOptions = {},
): BuildAiContextResult {
  const budget = resolveContextBudget(options)
  let text = ''
  const truncatedSourceIds: string[] = []
  const truncations: ContextTruncation[] = []

  const skipped = (source: AiContextSource, totalTokens: number): void => {
    truncatedSourceIds.push(source.id)
    truncations.push({ sourceId: source.id, totalTokens, includedTokens: 0 })
  }

  for (const source of sources) {
    const header = `[${source.label}]\n`
    const fullEntry = buildEntry(source, source.text)
    const fullTokens = estimateTokens(fullEntry)
    const remaining = budget.budgetTokens - estimateTokens(text)
    const offset = source.offset ?? 0

    if (remaining <= 0) {
      skipped(source, fullTokens)
      continue
    }

    if (fullTokens <= remaining) {
      text += fullEntry
      if (source.truncated) truncatedSourceIds.push(source.id)
      continue
    }

    if (source.kind === 'terminal') {
      let tailBudget = remaining - estimateTokens(`${header}${TERMINAL_TRUNCATION_MARKER}\n`)
      if (tailBudget <= 0) {
        skipped(source, fullTokens)
        continue
      }
      let tailText = takeTailWithinTokens(source.text, tailBudget)
      let entry = `${header}${TERMINAL_TRUNCATION_MARKER}${tailText}\n`
      while (tailText.length > 0 && estimateTokens(entry) > remaining) {
        tailBudget -= 1
        tailText = takeTailWithinTokens(source.text, tailBudget)
        entry = `${header}${TERMINAL_TRUNCATION_MARKER}${tailText}\n`
      }
      if (estimateTokens(entry) > remaining) {
        skipped(source, fullTokens)
        continue
      }
      text += entry
      truncatedSourceIds.push(source.id)
      truncations.push({ sourceId: source.id, totalTokens: fullTokens, includedTokens: estimateTokens(entry) })
      continue
    }

    let textBudget = remaining - estimateTokens(header + CONTENT_TRUNCATION_MARKER)
    let included = textBudget > 0 ? takePrefixWithinTokens(source.text, textBudget) : ''
    while (included.length > 0 && estimateTokens(header + included + CONTENT_TRUNCATION_MARKER) > remaining) {
      textBudget -= 1
      included = textBudget > 0 ? takePrefixWithinTokens(source.text, textBudget) : ''
    }
    if (included.length === 0) {
      skipped(source, fullTokens)
      continue
    }
    const entry = header + included + CONTENT_TRUNCATION_MARKER
    text += entry
    truncatedSourceIds.push(source.id)
    const nextOffset = offset + included.length
    const canContinue = Boolean(source.fullText && nextOffset > offset && nextOffset < source.fullText.length)
    truncations.push({
      sourceId: source.id,
      totalTokens: fullTokens,
      includedTokens: estimateTokens(entry),
      ...(canContinue ? { nextOffset } : {}),
    })
  }

  const bytes = byteLength(text)
  return {
    text,
    bytes,
    tokens: estimateTokens(text),
    windowTokens: budget.windowTokens,
    budgetTokens: budget.budgetTokens,
    truncatedSourceIds,
    truncations,
  }
}

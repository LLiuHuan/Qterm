export const TERMINAL_OUTPUT_TRIGGER_PATTERN_MAX_LENGTH = 512

export const MAX_TERMINAL_OUTPUT_TRIGGER_RULES = 32

export const TERMINAL_OUTPUT_TRIGGER_NAME_MAX_LENGTH = 120

export const TERMINAL_OUTPUT_TRIGGER_SCOPE_MAX_IDS = 64

export interface TerminalOutputTriggerScope {
  hostIds: string[]

  groupIds: string[]
}

export interface TerminalOutputTriggerRule {
  id: string
  name: string

  pattern: string
  caseSensitive: boolean

  enabled: boolean

  notify: boolean

  highlight: boolean
  scope: TerminalOutputTriggerScope
}

export type TerminalOutputTriggerPatternError = 'empty' | 'invalid'
export type TerminalOutputTriggerNameError = 'required' | 'duplicate'

function newRuleId(): string {
  const random =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
  return `output-trigger-${random}`
}

export function createTerminalOutputTriggerRule(): TerminalOutputTriggerRule {
  return {
    id: newRuleId(),
    name: '',
    pattern: '',
    caseSensitive: false,
    enabled: false,
    notify: true,
    highlight: true,
    scope: { hostIds: [], groupIds: [] },
  }
}

function normalizeScopeIdList(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  const seen = new Set<string>()
  const result: string[] = []
  for (const item of value) {
    if (typeof item !== 'string') continue
    const id = item.trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    result.push(id)
    if (result.length >= TERMINAL_OUTPUT_TRIGGER_SCOPE_MAX_IDS) break
  }
  return result
}

export function normalizeTerminalOutputTriggerScope(value: unknown): TerminalOutputTriggerScope {
  const scope = value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
  return {
    hostIds: normalizeScopeIdList(scope.hostIds),
    groupIds: normalizeScopeIdList(scope.groupIds),
  }
}

export function cloneTerminalOutputTriggerRule(rule: TerminalOutputTriggerRule): TerminalOutputTriggerRule {
  return {
    id: rule.id,
    name: rule.name,
    pattern: rule.pattern,
    caseSensitive: rule.caseSensitive,
    enabled: rule.enabled,
    notify: rule.notify,
    highlight: rule.highlight,
    scope: { hostIds: [...rule.scope.hostIds], groupIds: [...rule.scope.groupIds] },
  }
}

export function cloneTerminalOutputTriggerRules(rules: TerminalOutputTriggerRule[]): TerminalOutputTriggerRule[] {
  return rules.map(cloneTerminalOutputTriggerRule)
}

export function normalizeTerminalOutputTriggerRules(value: unknown): TerminalOutputTriggerRule[] {
  if (!Array.isArray(value)) return []
  const usedIds = new Set<string>()
  const result: TerminalOutputTriggerRule[] = []
  for (const item of value) {
    if (result.length >= MAX_TERMINAL_OUTPUT_TRIGGER_RULES) break
    if (!item || typeof item !== 'object') continue
    const raw = item as Record<string, unknown>
    let id = typeof raw.id === 'string' ? raw.id.trim().slice(0, 128) : ''
    if (!id || usedIds.has(id)) id = newRuleId()
    usedIds.add(id)
    result.push({
      id,
      name: typeof raw.name === 'string' ? raw.name.trim().slice(0, TERMINAL_OUTPUT_TRIGGER_NAME_MAX_LENGTH) : '',
      pattern: typeof raw.pattern === 'string' ? raw.pattern.slice(0, TERMINAL_OUTPUT_TRIGGER_PATTERN_MAX_LENGTH) : '',
      caseSensitive: raw.caseSensitive === true,
      enabled: raw.enabled === true,
      notify: raw.notify !== false,
      highlight: raw.highlight !== false,
      scope: normalizeTerminalOutputTriggerScope(raw.scope),
    })
  }
  return result
}

export function compileTerminalOutputTriggerPattern(pattern: string, caseSensitive: boolean): RegExp | null {
  if (!pattern) return null
  try {
    return new RegExp(pattern, caseSensitive ? 'gu' : 'giu')
  } catch {
    return null
  }
}

export function terminalOutputTriggerPatternError(pattern: string): TerminalOutputTriggerPatternError | null {
  if (!pattern) return 'empty'
  try {
    new RegExp(pattern, 'u')
    return null
  } catch {
    return 'invalid'
  }
}

function terminalOutputTriggerNameKey(name: string): string {
  return name.trim().normalize('NFKC').toLowerCase()
}

export function terminalOutputTriggerNameError(
  rules: TerminalOutputTriggerRule[],
  index: number,
): TerminalOutputTriggerNameError | null {
  const name = rules[index]?.name.trim() ?? ''
  if (!name) return 'required'
  const key = terminalOutputTriggerNameKey(name)
  return rules.some((rule, ruleIndex) => ruleIndex !== index && terminalOutputTriggerNameKey(rule.name) === key)
    ? 'duplicate'
    : null
}

export function terminalOutputTriggerMatchesHost(
  rule: TerminalOutputTriggerRule,
  hostId: string,
  groupId: string,
): boolean {
  const hostIds = rule.scope.hostIds
  const groupIds = rule.scope.groupIds
  if (hostIds.length === 0 && groupIds.length === 0) return true
  if (hostId && hostIds.includes(hostId)) return true
  return Boolean(groupId && groupIds.includes(groupId))
}

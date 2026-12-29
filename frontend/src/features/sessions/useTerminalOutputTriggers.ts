import type { IDecoration, IMarker, Terminal } from '@xterm/xterm'
import { useI18n } from '@/locales'
import { tryNotifyAgentApproval } from '../../services/aiNotifications'
import { isAiAppForeground } from '../../services/aiReminderCenter'
import { toast } from '../../services/toast'
import type { TerminalOutputTriggerRule } from '../settings/terminalOutputTriggers'
import { terminalOutputTriggerMatchesHost, terminalOutputTriggerNameError } from '../settings/terminalOutputTriggers'
import { buildLogicalLine, keywordCellRange, type LogicalLineSegment } from './useTerminalKeywordHighlights'

type Disposable = { dispose(): void }

interface UseTerminalOutputTriggersOptions {
  terminal: () => Terminal | null

  rules: () => TerminalOutputTriggerRule[] | undefined
  hostId: () => string | undefined
  hostGroupId: () => string | undefined
}

interface TriggerDecoration {
  marker: IMarker
  decoration: IDecoration
}

interface CompiledTriggerRule {
  rule: TerminalOutputTriggerRule
  expression: RegExp
}

const MAX_TRIGGER_DECORATIONS = 200

const TRIGGER_HIGHLIGHT_FOREGROUND = '#111827'
const TRIGGER_HIGHLIGHT_BACKGROUND = '#fbbf24'
const MAX_TOAST_DETAIL_CHARS = 300
const MAX_NOTIFICATION_DETAIL_CHARS = 900

function clippedText(value: string, maxChars: number): string {
  const trimmed = value.trim()
  if (trimmed.length <= maxChars) return trimmed
  return `${trimmed.slice(0, maxChars)}…`
}

export function useTerminalOutputTriggers(options: UseTerminalOutputTriggersOptions) {
  const { t } = useI18n()
  let writeSubscription: Disposable | null = null
  let resizeSubscription: Disposable | null = null
  let clearScreenSubscription: Disposable | null = null
  let resetTerminalSubscription: Disposable | null = null

  let viewportWasCleared = false
  let triggerDecorations: TriggerDecoration[] = []

  let nextLine: number | null = null

  let scanMarker: IMarker | null = null

  let trackedBufferType: 'normal' | 'alternate' | null = null
  let cachedRulesSource: TerminalOutputTriggerRule[] | null = null
  let compiledRules: CompiledTriggerRule[] = []

  function disposeScanMarker(): void {
    if (scanMarker && !scanMarker.isDisposed) scanMarker.dispose()
    scanMarker = null
  }

  function replaceScanMarker(terminal: Terminal, targetLine: number, cursorLine: number): void {
    disposeScanMarker()
    if (typeof terminal.registerMarker !== 'function') return
    const marker = terminal.registerMarker(targetLine - cursorLine)
    scanMarker = marker ?? null
  }

  function clearTriggerDecorations(): void {
    for (const { decoration, marker } of triggerDecorations) {
      if (!decoration.isDisposed) decoration.dispose()
      if (!marker.isDisposed) marker.dispose()
    }
    triggerDecorations = []
  }

  function pruneTriggerDecorations(): void {
    triggerDecorations = triggerDecorations.filter(
      ({ decoration, marker }) => !decoration.isDisposed && !marker.isDisposed,
    )
  }

  function removeOldestTriggerDecoration(): void {
    const oldest = triggerDecorations.shift()
    if (!oldest) return
    if (!oldest.decoration.isDisposed) oldest.decoration.dispose()
    if (!oldest.marker.isDisposed) oldest.marker.dispose()
  }

  function getCompiledRules(): CompiledTriggerRule[] {
    const source = options.rules() ?? []
    if (source !== cachedRulesSource) {
      cachedRulesSource = source
      compiledRules = source.slice(0, 32).flatMap((rule, index): CompiledTriggerRule[] => {
        if (!rule.enabled || !rule.pattern || terminalOutputTriggerNameError(source, index)) return []
        try {
          return [
            {
              rule,
              expression: new RegExp(rule.pattern, rule.caseSensitive ? 'gu' : 'giu'),
            },
          ]
        } catch {
          return []
        }
      })
    }
    return compiledRules
  }

  function showRuleNotification(rule: TerminalOutputTriggerRule, lineText: string, matchedText: string): void {
    const name = rule.name.trim() || t('settings.outputTriggers.unnamed')
    const title = t('settings.outputTriggers.notificationTitle', { name })
    const detailSource = lineText.trim() || matchedText
    const toastDetail = clippedText(detailSource, MAX_TOAST_DETAIL_CHARS)
    if (isAiAppForeground()) {
      toast.info(title, { description: toastDetail, duration: 6000 })
      return
    }
    void tryNotifyAgentApproval(title, clippedText(detailSource, MAX_NOTIFICATION_DETAIL_CHARS))
      .then((delivered) => {
        if (!delivered) toast.info(title, { description: toastDetail, duration: 6000 })
      })
      .catch(() => {
        toast.info(title, { description: toastDetail, duration: 6000 })
      })
  }

  function addMatchHighlights(
    terminal: Terminal,
    segments: LogicalLineSegment[],
    matchStart: number,
    matchEnd: number,
    cursorLine: number,
  ): void {
    if (typeof terminal.registerMarker !== 'function' || typeof terminal.registerDecoration !== 'function') {
      return
    }
    for (const segment of segments) {
      const segmentStart = segment.offset
      const segmentEnd = segment.offset + segment.text.length
      const from = Math.max(matchStart, segmentStart)
      const to = Math.min(matchEnd, segmentEnd)
      if (from >= to) continue
      pruneTriggerDecorations()
      while (triggerDecorations.length >= MAX_TRIGGER_DECORATIONS) removeOldestTriggerDecoration()
      const range = keywordCellRange(segment.line, segment.columns, from - segmentStart, to - from)
      const marker = terminal.registerMarker(segment.lineIndex - cursorLine)
      if (!marker) continue
      const decoration = terminal.registerDecoration({
        marker,
        x: range.x,
        width: range.width,
        foregroundColor: TRIGGER_HIGHLIGHT_FOREGROUND,
        backgroundColor: TRIGGER_HIGHLIGHT_BACKGROUND,
        layer: 'bottom',
      })
      if (decoration) triggerDecorations.push({ marker, decoration })
      else marker.dispose()
    }
  }

  function evaluateLogicalLine(
    terminal: Terminal,
    segments: LogicalLineSegment[],
    lineText: string,
    cursorLine: number,
  ): void {
    const rules = getCompiledRules()
    if (rules.length === 0) return
    const hostId = options.hostId() ?? ''
    const groupId = options.hostGroupId() ?? ''

    const matchText = lineText.replace(/ +$/u, '')
    if (!matchText) return
    for (const { rule, expression } of rules) {
      if (!terminalOutputTriggerMatchesHost(rule, hostId, groupId)) continue
      expression.lastIndex = 0
      let notified = false
      for (const match of matchText.matchAll(expression)) {
        const matchedText = match[0] ?? ''
        if (!matchedText) continue
        const matchStart = match.index ?? 0
        if (!notified && rule.notify) {
          notified = true
          showRuleNotification(rule, matchText, matchedText)
        }
        if (rule.highlight) {
          addMatchHighlights(terminal, segments, matchStart, matchStart + matchedText.length, cursorLine)
        }
      }
    }
  }

  function syncTrackingToCursor(): void {
    const terminal = options.terminal()
    const active = terminal?.buffer?.active
    trackedBufferType = active?.type ?? null
    nextLine = active ? active.baseY + active.cursorY : null
    viewportWasCleared = false
    disposeScanMarker()

    if (
      terminal &&
      active?.type === 'normal' &&
      nextLine !== null &&
      typeof terminal.rows === 'number' &&
      typeof terminal.options?.scrollback === 'number'
    ) {
      replaceScanMarker(terminal, nextLine, nextLine)
    }
  }

  function reset(): void {
    clearTriggerDecorations()
    syncTrackingToCursor()
  }

  function watchClearSequences(terminal: Terminal): void {
    const parser = terminal.parser
    if (!parser) return

    if (typeof parser.registerCsiHandler === 'function') {
      clearScreenSubscription = parser.registerCsiHandler({ final: 'J' }, (params) => {
        const first = params[0]
        const code = Array.isArray(first) ? first[0] : first

        if (code === 2) viewportWasCleared = true
        return false
      })
    }
    if (typeof parser.registerEscHandler === 'function') {
      resetTerminalSubscription = parser.registerEscHandler({ final: 'c' }, () => {
        viewportWasCleared = true
        return false
      })
    }
  }

  function scanTerminalOutput(): void {
    const terminal = options.terminal()
    const active = terminal?.buffer?.active
    if (!terminal || !active) return
    const cursorLine = active.baseY + active.cursorY
    if (active.type === 'alternate') {
      trackedBufferType = 'alternate'
      nextLine = cursorLine
      viewportWasCleared = false
      disposeScanMarker()
      return
    }
    if (trackedBufferType !== 'normal') {
      trackedBufferType = 'normal'
      nextLine = cursorLine
      viewportWasCleared = false
      disposeScanMarker()
    }
    if (nextLine === null) nextLine = cursorLine
    if (viewportWasCleared) {
      nextLine = active.baseY
      viewportWasCleared = false
      disposeScanMarker()
    }
    if (scanMarker) {
      if (scanMarker.isDisposed || scanMarker.line < 0) {
        scanMarker = null
        nextLine = cursorLine
      } else {
        nextLine = scanMarker.line
      }
    }
    if (cursorLine < nextLine) {
      nextLine = cursorLine
    }
    if (getCompiledRules().length === 0) {
      nextLine = cursorLine
      replaceScanMarker(terminal, cursorLine, cursorLine)
      return
    }
    let scanLine: number = nextLine
    while (scanLine < cursorLine) {
      const first = active.getLine(scanLine)
      if (!first) {
        scanLine += 1
        continue
      }
      if (first.isWrapped) {
        let skippedEnd: number = scanLine
        while (skippedEnd + 1 < active.length) {
          const following = active.getLine(skippedEnd + 1)
          if (!following?.isWrapped) break
          skippedEnd += 1
        }
        if (skippedEnd >= cursorLine) break
        scanLine = skippedEnd + 1
        continue
      }

      let logicalEnd: number = scanLine
      while (logicalEnd + 1 < active.length) {
        const following = active.getLine(logicalEnd + 1)
        if (!following?.isWrapped) break
        logicalEnd += 1
      }
      if (logicalEnd >= cursorLine) break
      const built = buildLogicalLine(active, scanLine)
      scanLine = logicalEnd + 1
      if (!built.text) continue
      evaluateLogicalLine(terminal, built.segments, built.text, cursorLine)
    }
    nextLine = scanLine
    replaceScanMarker(terminal, scanLine, cursorLine)
  }

  function releaseSubscriptions(): void {
    writeSubscription?.dispose()
    writeSubscription = null
    resizeSubscription?.dispose()
    resizeSubscription = null
    clearScreenSubscription?.dispose()
    clearScreenSubscription = null
    resetTerminalSubscription?.dispose()
    resetTerminalSubscription = null
  }

  function subscribe(terminal: Terminal): void {
    releaseSubscriptions()
    writeSubscription = terminal.onWriteParsed(scanTerminalOutput)
    if (typeof terminal.onResize === 'function') {
      resizeSubscription = terminal.onResize(syncTrackingToCursor)
    }
    watchClearSequences(terminal)
    reset()
  }

  function dispose(): void {
    releaseSubscriptions()
    clearTriggerDecorations()
    disposeScanMarker()
    cachedRulesSource = null
    compiledRules = []
  }

  return { dispose, reset, subscribe }
}

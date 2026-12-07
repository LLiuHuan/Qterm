import { reactive } from 'vue'
import { Events } from '@wailsio/runtime'
import type { Event as ConnectTraceEvent, Stage, Status } from '../../../bindings/changeme/internal/connecttrace/models'

const traceEvents = reactive<Record<string, ConnectTraceEvent[]>>({})
const loadedSessions = new Set<string>()
let listening = false

const MAX_EVENTS_PER_SESSION = 200

function appendEvent(event: ConnectTraceEvent): void {
  if (!event?.sessionId) return
  const list = traceEvents[event.sessionId] ?? []
  if (list.length > 0 && list[list.length - 1].seq >= event.seq) {
    const existing = list.findIndex((item) => item.seq === event.seq)
    if (existing >= 0) return
  }
  list.push(event)
  if (list.length > MAX_EVENTS_PER_SESSION) list.splice(0, list.length - MAX_EVENTS_PER_SESSION)
  traceEvents[event.sessionId] = list
}

function traceEventFrom(raw: unknown): ConnectTraceEvent | null {
  if (!raw || typeof raw !== 'object') return null
  const envelope = raw as { data?: unknown }
  const candidate = (envelope.data ?? raw) as ConnectTraceEvent
  if (!candidate || typeof candidate !== 'object') return null
  return typeof candidate.sessionId === 'string' && candidate.sessionId !== '' ? candidate : null
}

function ensureListener(): void {
  if (listening) return
  listening = true
  Events.On('qterm:session-trace', (raw: unknown) => {
    const event = traceEventFrom(raw)
    if (event) appendEvent(event)
  })
}

export async function loadSessionTrace(sessionId: string): Promise<void> {
  if (!sessionId || loadedSessions.has(sessionId)) return
  loadedSessions.add(sessionId)
  try {
    ensureListener()
    const service = await import('../../../bindings/changeme/internal/app/service')
    const history = await service.SessionTrace(sessionId)
    for (const event of history ?? []) appendEvent(event)
  } catch {}
}

export function sessionTraceEvents(sessionId: string): ConnectTraceEvent[] {
  return traceEvents[sessionId] ?? []
}

export function clearSessionTrace(sessionId: string): void {
  delete traceEvents[sessionId]
  loadedSessions.delete(sessionId)
}

export interface TraceStep {
  key: string
  stage: Stage
  status: Status
  hopIndex: number
  label: string
  detail: string
  durationMs: number
  at: number
}

const STAGE_ORDER: Record<string, number> = {
  session: 0,
  route: 1,
  proxy: 2,
  tcp: 3,
  hostkey: 4,
  auth: 5,
  pty: 6,
  shell: 7,
  sftp: 8,
}

function hopDisplayOrder(hopIndex: number): number {
  return hopIndex === 0 ? Number.MAX_SAFE_INTEGER : hopIndex
}

function compareSteps(left: TraceStep, right: TraceStep): number {
  const leftStage = STAGE_ORDER[left.stage] ?? 99
  const rightStage = STAGE_ORDER[right.stage] ?? 99
  const leftTransport = leftStage >= STAGE_ORDER.tcp && leftStage <= STAGE_ORDER.auth
  const rightTransport = rightStage >= STAGE_ORDER.tcp && rightStage <= STAGE_ORDER.auth
  if (leftTransport !== rightTransport) return leftStage - rightStage
  if (leftTransport) {
    if (left.hopIndex !== right.hopIndex) return hopDisplayOrder(left.hopIndex) - hopDisplayOrder(right.hopIndex)
    return leftStage - rightStage
  }
  if (leftStage !== rightStage) return leftStage - rightStage
  if (left.hopIndex !== right.hopIndex) return hopDisplayOrder(left.hopIndex) - hopDisplayOrder(right.hopIndex)
  return left.at - right.at
}

const ERROR_KEY_PATTERN = /^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$/

function leadingErrorKey(detail: string): string {
  return detail.split(' · ')[0]?.trim() ?? ''
}

function preferredDetail(existing: string, incoming: string): string {
  if (!incoming) return existing
  if (!existing) return incoming
  const existingIsKey = ERROR_KEY_PATTERN.test(leadingErrorKey(existing))
  const incomingIsKey = ERROR_KEY_PATTERN.test(leadingErrorKey(incoming))
  if (existingIsKey !== incomingIsKey) return existingIsKey ? incoming : existing
  return incoming.length >= existing.length ? incoming : existing
}

export interface TraceFailure {
  errorKey: string

  cause: string
  at: number
}

export function traceFailure(events: ConnectTraceEvent[]): TraceFailure | null {
  for (let index = events.length - 1; index >= 0; index -= 1) {
    const event = events[index]
    if (event.stage !== 'session' || event.status !== 'failed') continue
    const detail = (event.detail ?? '').trim()
    const head = leadingErrorKey(detail)
    const isKey = ERROR_KEY_PATTERN.test(head)
    return {
      errorKey: isKey ? head : '',
      cause: isKey ? detail.slice(head.length).replace(/^ · /, '').trim() : detail,
      at: event.at,
    }
  }
  return null
}

const PREFLIGHT_DETAIL_PREFIX = '预检查 · '

export function traceSteps(events: ConnectTraceEvent[]): TraceStep[] {
  const steps = new Map<string, TraceStep>()
  for (const event of events) {
    if (event.stage === 'session') continue
    const key = `${event.stage}:${event.hopIndex}`
    const existing = steps.get(key)
    if (!existing) {
      steps.set(key, {
        key,
        stage: event.stage,
        status: event.status,
        hopIndex: event.hopIndex,
        label: event.label ?? '',
        detail: event.detail ?? '',
        durationMs: event.durationMs ?? 0,
        at: event.at,
      })
      continue
    }

    if (event.status === 'started') {
      existing.status = event.status
      existing.label = existing.label || event.label || ''

      if (PREFLIGHT_DETAIL_PREFIX && existing.detail.startsWith(PREFLIGHT_DETAIL_PREFIX)) {
        existing.detail = ''
      }
      continue
    }
    existing.status = event.status
    existing.label = existing.label || event.label || ''
    existing.detail = preferredDetail(existing.detail, event.detail ?? '')
    existing.durationMs = event.durationMs || existing.durationMs
  }
  return Array.from(steps.values()).sort(compareSteps)
}

let connectionLogPath: string | null = null

export async function loadConnectionLogPath(): Promise<string> {
  if (connectionLogPath !== null) return connectionLogPath
  try {
    const service = await import('../../../bindings/changeme/internal/app/service')
    connectionLogPath = await service.ConnectionLogPath()
  } catch {
    connectionLogPath = ''
  }
  return connectionLogPath
}

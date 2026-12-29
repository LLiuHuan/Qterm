export interface AuditEntry {
  id: string
  time: string
  tool: string
  transport?: string
  hostId?: string
  sessionId?: string
  target?: string

  targetRedacted?: boolean
  decision: string
  outcome: string
  errorCode?: string
}

export enum Mode {
  $zero = '',

  ModeObserve = 'observe',

  ModeAsk = 'ask',

  ModeAllowAll = 'allow-all',
}

export interface PendingApproval {
  id: string
  tool: string
  hostId?: string
  sessionId?: string
  target?: string
  createdAt: string
  expiresAt: string
}

export interface Settings {
  mode: Mode
  allowedTools: string[] | null
  allowedHosts: string[] | null

  transferRoot: string
}

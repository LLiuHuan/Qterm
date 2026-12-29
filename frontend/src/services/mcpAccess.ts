import { hasWailsRuntime } from './runtime'

export type McpAccessMode = 'observe' | 'ask' | 'allow-all'

export type McpTransport = 'http' | 'stdio' | 'unknown'

export interface McpAccessSettings {
  mode: McpAccessMode

  allowedTools: string[]
  allowedHosts: string[]

  transferRoot: string
}

export interface McpAccessAuditEntry {
  id: string
  time: string
  tool: string
  transport: McpTransport
  hostId?: string
  sessionId?: string
  target?: string
  decision: string
  outcome: string
  errorCode?: string
}

export interface McpAccessHostOption {
  id: string
  name: string
  address: string
  protocol: string
  icon: string
}

export interface McpAccessToolOption {
  name: string
  readOnly: boolean
}

export interface McpPendingApproval {
  id: string
  tool: string
  hostId?: string
  sessionId?: string
  target?: string
  createdAt: string
  expiresAt: string
}

export interface McpAccessState {
  settings: McpAccessSettings
  audit: McpAccessAuditEntry[]
  hosts: McpAccessHostOption[]
  tools: McpAccessToolOption[]
  pending: McpPendingApproval[]
}

export interface McpHttpSettings {
  enabled: boolean
  port: number
}

export interface McpHttpState extends McpHttpSettings {
  running: boolean
  endpoint: string
  token: string
  error?: string
}

function normalizeHttpState(raw: Partial<McpHttpState> | null | undefined): McpHttpState {
  return {
    enabled: raw?.enabled === true,
    running: raw?.running === true,
    port: typeof raw?.port === 'number' && raw.port > 0 ? raw.port : 45871,
    endpoint: raw?.endpoint ?? '',
    token: raw?.token ?? '',
    ...(raw?.error ? { error: raw.error } : {}),
  }
}

function requireRuntime(): void {
  if (!hasWailsRuntime()) {
    throw new Error('mcpAccess.unavailable')
  }
}

function normalizeMode(value: unknown): McpAccessMode {
  if (value === 'allow-all' || value === 'ask') {
    return value
  }
  return 'observe'
}

function normalizeTransport(value: unknown): McpTransport {
  return value === 'http' || value === 'stdio' ? value : 'unknown'
}

function normalizeState(
  raw:
    | {
        settings?: {
          mode?: unknown
          allowedTools?: string[] | null
          allowedHosts?: string[] | null
          transferRoot?: string | null
        } | null
        audit?:
          | {
              id?: string
              time?: string
              tool?: string
              transport?: string
              hostId?: string
              sessionId?: string
              target?: string
              decision?: string
              outcome?: string
              errorCode?: string
            }[]
          | null
        hosts?: { id?: string; name?: string; address?: string; protocol?: string; icon?: string }[] | null
        tools?: { name?: string; readOnly?: boolean }[] | null
        pending?:
          | {
              id?: string
              tool?: string
              hostId?: string
              sessionId?: string
              target?: string
              createdAt?: string
              expiresAt?: string
            }[]
          | null
      }
    | null
    | undefined,
): McpAccessState {
  const settings = raw?.settings
  return {
    settings: {
      mode: normalizeMode(settings?.mode),
      allowedTools: [...(settings?.allowedTools ?? [])],
      allowedHosts: [...(settings?.allowedHosts ?? [])],
      transferRoot: settings?.transferRoot ?? '',
    },
    audit: (raw?.audit ?? []).map((entry) => ({
      id: entry.id ?? '',
      time: entry.time ?? '',
      tool: entry.tool ?? '',
      transport: normalizeTransport(entry.transport),
      hostId: entry.hostId,
      sessionId: entry.sessionId,
      target: entry.target,
      decision: entry.decision ?? '',
      outcome: entry.outcome ?? '',
      errorCode: entry.errorCode,
    })),
    hosts: (raw?.hosts ?? []).map((host) => ({
      id: host.id ?? '',
      name: host.name ?? '',
      address: host.address ?? '',
      protocol: host.protocol ?? '',
      icon: host.icon ?? '',
    })),
    tools: (raw?.tools ?? []).map((tool) => ({
      name: tool.name ?? '',
      readOnly: tool.readOnly === true,
    })),
    pending: (raw?.pending ?? []).map((entry) => ({
      id: entry.id ?? '',
      tool: entry.tool ?? '',
      hostId: entry.hostId,
      sessionId: entry.sessionId,
      target: entry.target,
      createdAt: entry.createdAt ?? '',
      expiresAt: entry.expiresAt ?? '',
    })),
  }
}

export async function getMcpAccessState(): Promise<McpAccessState> {
  requireRuntime()
  const { MCPAccessState } = await import('../../bindings/changeme/internal/app/service')
  return normalizeState(await MCPAccessState())
}

export async function applyMcpAccessSettings(settings: McpAccessSettings): Promise<McpAccessState> {
  requireRuntime()
  const { ApplyMCPAccessSettings } = await import('../../bindings/changeme/internal/app/service')
  return normalizeState(
    await ApplyMCPAccessSettings({
      mode: settings.mode,
      allowedTools: [...settings.allowedTools],
      allowedHosts: [...settings.allowedHosts],
      transferRoot: settings.transferRoot,
    } as never),
  )
}

export async function clearMcpAccessAudit(): Promise<McpAccessState> {
  requireRuntime()
  const { ClearMCPAccessAudit } = await import('../../bindings/changeme/internal/app/service')
  return normalizeState(await ClearMCPAccessAudit())
}

export async function decideMcpApproval(approvalId: string, approve: boolean): Promise<McpAccessState> {
  requireRuntime()
  const { DecideMCPApproval } = await import('../../bindings/changeme/internal/app/service')
  return normalizeState(await DecideMCPApproval(approvalId, approve))
}

export async function getMcpHttpState(): Promise<McpHttpState> {
  requireRuntime()
  const { MCPHTTPState } = await import('../../bindings/changeme/internal/app/service')
  return normalizeHttpState(await MCPHTTPState())
}

export async function applyMcpHttpSettings(settings: McpHttpSettings): Promise<McpHttpState> {
  requireRuntime()
  const { ApplyMCPHTTPSettings } = await import('../../bindings/changeme/internal/app/service')
  return normalizeHttpState(await ApplyMCPHTTPSettings(settings as never))
}

export async function resetMcpHttpToken(): Promise<McpHttpState> {
  requireRuntime()
  const { ResetMCPHTTPToken } = await import('../../bindings/changeme/internal/app/service')
  return normalizeHttpState(await ResetMCPHTTPToken())
}

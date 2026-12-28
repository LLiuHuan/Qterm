import type {
  AIExternalAgentAccess,
  AIMcpOAuthStart,
  AIMcpOAuthStatus,
  AIMcpServer,
  AIMcpTestResult,
  AIMcpToolInfo,
  AIMcpToolPolicy,
} from '../../bindings/changeme/internal/model/models'
import { hasWailsRuntime } from './runtime'

export type {
  AIExternalAgentAccess,
  AIMcpOAuthStart,
  AIMcpOAuthStatus,
  AIMcpServer,
  AIMcpTestResult,
  AIMcpToolInfo,
  AIMcpToolPolicy,
}

export const MAX_AI_MCP_SERVERS = 20

function fallbackExternalAccess(): AIExternalAgentAccess {
  const command = 'qterm-cli'
  const json = (args: string[]): string => JSON.stringify({ mcpServers: { qterm: { command, args } } }, null, 2)
  return {
    command,
    claudeReadWrite: `claude mcp add qterm -- ${command} mcp`,
    claudeReadOnly: `claude mcp add qterm -- ${command} mcp --read-only`,
    jsonReadWrite: json(['mcp']),
    jsonReadOnly: json(['mcp', '--read-only']),
  }
}

async function withRuntime<T>(
  run: (api: typeof import('../../bindings/changeme/internal/app/service')) => Promise<T>,
  fallback: () => T | Promise<T>,
): Promise<T> {
  if (!hasWailsRuntime()) {
    return fallback()
  }
  const api = await import('../../bindings/changeme/internal/app/service')
  return run(api)
}

export async function loadAIMcpServers(): Promise<AIMcpServer[]> {
  return withRuntime(
    async (api) => (await api.AIMcpServers()) ?? [],
    () => [],
  )
}

export async function saveAIMcpServer(input: AIMcpServer): Promise<AIMcpServer> {
  return withRuntime(
    async (api) => await api.AIMcpSaveServer(input),
    () => ({ ...input, id: input.id || 'mcp-preview' }),
  )
}

export async function deleteAIMcpServer(serverId: string): Promise<void> {
  await withRuntime(
    async (api) => {
      await api.AIMcpDeleteServer(serverId)
    },
    () => undefined,
  )
}

export async function startAIMcpOAuth(serverId: string): Promise<AIMcpOAuthStart> {
  return withRuntime(
    async (api) => await api.AIMcpOAuthStart(serverId),
    () => {
      throw new Error('MCP OAuth is only available in the desktop app.')
    },
  )
}

export async function completeAIMcpOAuth(serverId: string, callback: string): Promise<AIMcpOAuthStatus> {
  return withRuntime(
    async (api) => await api.AIMcpOAuthComplete(serverId, callback),
    () => {
      throw new Error('MCP OAuth is only available in the desktop app.')
    },
  )
}

export async function loadAIMcpOAuthStatus(serverId: string): Promise<AIMcpOAuthStatus> {
  return withRuntime(
    async (api) => await api.AIMcpOAuthStatus(serverId),
    () => ({ authorized: false }),
  )
}

export async function disconnectAIMcpOAuth(serverId: string): Promise<void> {
  await withRuntime(
    async (api) => {
      await api.AIMcpOAuthDisconnect(serverId)
    },
    () => undefined,
  )
}

export async function testAIMcpServer(input: AIMcpServer): Promise<AIMcpTestResult> {
  return withRuntime(
    async (api) => await api.AIMcpTestServer(input),
    () => {
      throw new Error('MCP servers are only available in the desktop app.')
    },
  )
}

export async function loadAIMcpServerTools(serverId: string): Promise<AIMcpTestResult> {
  return withRuntime(
    async (api) => await api.AIMcpServerTools(serverId),
    () => {
      throw new Error('MCP servers are only available in the desktop app.')
    },
  )
}

export async function loadAIExternalAgentAccess(): Promise<AIExternalAgentAccess> {
  return withRuntime(async (api) => await api.AIExternalAgentAccess(), fallbackExternalAccess)
}

export async function loadAIMcpToolPolicies(): Promise<AIMcpToolPolicy[]> {
  return withRuntime(
    async (api) => (await api.AIMcpToolPolicies()) ?? [],
    () => [],
  )
}

export async function setAIMcpToolPolicy(serverId: string, tool: string, policy: string): Promise<AIMcpToolPolicy[]> {
  return withRuntime(
    async (api) => (await api.AIMcpSetToolPolicy(serverId, tool, policy)) ?? [],
    () => {
      throw new Error('MCP servers are only available in the desktop app.')
    },
  )
}

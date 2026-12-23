import type {
  AIExternalAgentAccess,
  AIMcpServer,
  AIMcpTestResult,
  AIMcpToolInfo,
} from '../../bindings/changeme/internal/model/models'
import { hasWailsRuntime } from './runtime'

export type { AIExternalAgentAccess, AIMcpServer, AIMcpTestResult, AIMcpToolInfo }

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

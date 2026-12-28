import type { AIMemory } from '../../bindings/changeme/internal/model/models'
import { hasWailsRuntime } from './runtime'

export type { AIMemory }

export interface AIMemoryInput {
  id?: string
  text: string
  hostId?: string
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

export async function loadAIMemories(): Promise<AIMemory[]> {
  return withRuntime(
    async (api) => (await api.AIMemories()) ?? [],
    () => [],
  )
}

export async function saveAIMemory(input: AIMemoryInput): Promise<AIMemory[]> {
  return withRuntime(
    async (api) => (await api.AIMemorySave({ id: input.id ?? '', text: input.text, hostId: input.hostId ?? '' })) ?? [],
    () => {
      throw new Error('AI memories are only available in the desktop app.')
    },
  )
}

export async function deleteAIMemory(id: string): Promise<AIMemory[]> {
  return withRuntime(
    async (api) => (await api.AIMemoryDelete(id)) ?? [],
    () => {
      throw new Error('AI memories are only available in the desktop app.')
    },
  )
}

export async function loadAIMemoryPrompt(hostId = ''): Promise<string> {
  return withRuntime(
    async (api) => (await api.AIMemoryPrompt(hostId)) ?? '',
    () => '',
  )
}

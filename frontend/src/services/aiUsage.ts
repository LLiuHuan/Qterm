import type { AIUsage } from './ai'

export function resolvedUsageTotal(usage: AIUsage, providerType?: string): number | undefined {
  if (usage.totalTokens !== undefined) return usage.totalTokens
  if (usage.inputTokens === undefined && usage.outputTokens === undefined) return undefined
  let total = (usage.inputTokens ?? 0) + (usage.outputTokens ?? 0)
  if (providerType === 'anthropic') {
    total += (usage.cacheReadTokens ?? 0) + (usage.cacheWriteTokens ?? 0)
  }
  return total
}

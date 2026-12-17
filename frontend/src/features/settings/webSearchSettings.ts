import { computed, reactive } from 'vue'
import {
  createDefaultWebSearchEngines,
  normalizeWebSearchEngines,
  type WebSearchEngineConfig,
} from '../../services/externalLink'
import { loadSettings, type QtermSettings } from './settingsStore'

let bound: QtermSettings | null = null

const detached = reactive<WebSearchEngineConfig[]>(loadSettings().webSearchEngines ?? createDefaultWebSearchEngines())

export const webSearchEngines = computed<readonly WebSearchEngineConfig[]>(() => bound?.webSearchEngines ?? detached)

export function bindWebSearchSettings(settings: QtermSettings | null): void {
  bound = settings
}

export function setWebSearchEngines(list: readonly WebSearchEngineConfig[]): void {
  const next = normalizeWebSearchEngines(list)
  if (bound) bound.webSearchEngines = next
  else detached.splice(0, detached.length, ...next)
}

export function resetWebSearchEngines(): void {
  setWebSearchEngines(createDefaultWebSearchEngines())
}

export function webSearchEngineLabel(engine: WebSearchEngineConfig, translate: (key: string) => string): string {
  if (engine.name) return engine.name
  const key = `shell.terminal.webSearchEngine.${engine.id}`
  const label = translate(key)
  return label === key ? engine.id : label
}

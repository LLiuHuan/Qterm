import { withTimeout } from '../lib/async'
import { hasWailsRuntime } from './runtime'

export type WebSearchEngine = 'google' | 'bing' | 'baidu' | 'duckduckgo'

export const WEB_SEARCH_ENGINES: readonly WebSearchEngine[] = ['google', 'bing', 'baidu', 'duckduckgo']

export const WEB_SEARCH_QUERY_TOKEN = '{query}'

export interface WebSearchEngineConfig {
  id: string
  name: string
  template: string
  enabled: boolean

  icon?: string
}

export const WEB_SEARCH_ICON_MIME_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/svg+xml'] as const

export const WEB_SEARCH_ICON_MAX_LENGTH = 32 * 1024

const WEB_SEARCH_ICON_PATTERN = new RegExp(
  `^data:(?:${WEB_SEARCH_ICON_MIME_TYPES.map((mime) => mime.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')});base64,([A-Za-z0-9+/]+={0,2})$`,
)

export const WEB_SEARCH_ENGINE_LIMIT = 12

const WEB_SEARCH_ENGINE_NAME_MAX = 40

const WEB_SEARCH_ENGINE_TEMPLATE_MAX = 2048

const WEB_SEARCH_TEMPLATES: Record<WebSearchEngine, string> = {
  google: 'https://www.google.com/search?q={query}',
  bing: 'https://www.bing.com/search?q={query}',
  baidu: 'https://www.baidu.com/s?wd={query}',
  duckduckgo: 'https://duckduckgo.com/?q={query}',
}

export function createDefaultWebSearchEngines(): WebSearchEngineConfig[] {
  return WEB_SEARCH_ENGINES.map((id) => ({
    id,
    name: '',
    template: WEB_SEARCH_TEMPLATES[id],
    enabled: true,
  }))
}

export function isBuiltinWebSearchEngine(id: string): boolean {
  return (WEB_SEARCH_ENGINES as readonly string[]).includes(id)
}

export function createWebSearchEngineId(): string {
  return `custom-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`
}

export function normalizeWebSearchTemplate(value: unknown): string {
  const template = typeof value === 'string' ? value.trim() : ''
  if (template.length > WEB_SEARCH_ENGINE_TEMPLATE_MAX) return ''
  if (!template.includes(WEB_SEARCH_QUERY_TOKEN)) return ''
  if (!isHttpUrl(template.split(WEB_SEARCH_QUERY_TOKEN).join('qterm'))) return ''
  return template
}

export function normalizeWebSearchIcon(value: unknown): string {
  if (typeof value !== 'string') return ''
  if (value.length > WEB_SEARCH_ICON_MAX_LENGTH) return ''
  const match = WEB_SEARCH_ICON_PATTERN.exec(value)
  if (!match) return ''
  try {
    return atob(match[1]!) ? value : ''
  } catch {
    return ''
  }
}

export function normalizeWebSearchEngines(value: unknown): WebSearchEngineConfig[] {
  if (!Array.isArray(value)) return createDefaultWebSearchEngines()
  const seen = new Set<string>()
  const list: WebSearchEngineConfig[] = []
  for (const item of value) {
    if (!item || typeof item !== 'object') continue
    const raw = item as Record<string, unknown>
    const id = typeof raw.id === 'string' ? raw.id.trim() : ''
    if (!/^[A-Za-z0-9_-]{1,64}$/.test(id) || seen.has(id)) continue
    const name = typeof raw.name === 'string' ? raw.name.trim().slice(0, WEB_SEARCH_ENGINE_NAME_MAX) : ''
    if (!name && !isBuiltinWebSearchEngine(id)) continue
    const template = normalizeWebSearchTemplate(raw.template)
    if (!template) continue
    seen.add(id)
    const icon = normalizeWebSearchIcon(raw.icon)

    list.push(
      icon
        ? { id, name, template, enabled: raw.enabled !== false, icon }
        : { id, name, template, enabled: raw.enabled !== false },
    )
    if (list.length >= WEB_SEARCH_ENGINE_LIMIT) break
  }
  if (list.length === 0 && value.length > 0) return createDefaultWebSearchEngines()
  return list
}

export function webSearchUrl(templateOrEngine: string, query: string): string {
  const template = isBuiltinWebSearchEngine(templateOrEngine)
    ? WEB_SEARCH_TEMPLATES[templateOrEngine as WebSearchEngine]
    : templateOrEngine
  const encoded = encodeURIComponent(query)

  return template.split(WEB_SEARCH_QUERY_TOKEN).join(encoded)
}

function isHttpUrl(value: string): boolean {
  try {
    const parsed = new URL(value)
    return parsed.protocol === 'https:' || parsed.protocol === 'http:'
  } catch {
    return false
  }
}

const OPEN_EXTERNAL_TIMEOUT_MS = 2000

export async function openExternalUrl(url: string): Promise<void> {
  const target = url.trim()
  if (!isHttpUrl(target)) {
    console.warn('[externalLink] 只允许打开 http(s) 链接，已忽略本次请求')
    return
  }
  try {
    if (hasWailsRuntime()) {
      const { Browser } = await import('@wailsio/runtime')

      const outcome = await withTimeout(Promise.resolve(Browser.OpenURL(target)), OPEN_EXTERNAL_TIMEOUT_MS)
      if (outcome.timedOut) {
        console.warn('[externalLink] 宿主打开外链超时（已放弃等待，不再阻塞界面）')
      }
      return
    }

    window.open(target, '_blank', 'noopener')
  } catch {
    console.warn('[externalLink] 打开外部链接失败')
  }
}

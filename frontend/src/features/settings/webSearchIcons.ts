import baiduIcon from '../../assets/app-icons/baidu.svg'
import duckduckgoIcon from '../../assets/app-icons/duckduckgo.svg'
import googleIcon from '../../assets/app-icons/google.svg'
import microsoftBingIcon from '../../assets/app-icons/microsoft-bing.svg'
import type { WebSearchEngine } from '../../services/externalLink'

const BRAND_ICONS: Record<WebSearchEngine, string> = {
  google: googleIcon,
  bing: microsoftBingIcon,
  baidu: baiduIcon,
  duckduckgo: duckduckgoIcon,
}

export function webSearchEngineIcon(id: string): string {
  return BRAND_ICONS[id as WebSearchEngine] ?? ''
}

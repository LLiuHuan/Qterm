export const PROJECT_HOME_URL = 'https://github.com/LLiuHuan/Qterm'

export const PROJECT_DOCS_URL = 'https://lliuhuan.github.io/Qterm/'

export const PROJECT_ISSUES_URL = 'https://github.com/LLiuHuan/Qterm/issues/new/choose'

export function docsUrlForLocale(locale: string): string {
  return locale.startsWith('zh') ? `${PROJECT_DOCS_URL}zh/` : `${PROJECT_DOCS_URL}en/`
}

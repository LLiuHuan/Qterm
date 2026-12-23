import { hasWailsRuntime } from './runtime'

export interface AIRuleFile {
  name: string
  content: string
}
export interface AIPromptSkill {
  name: string
  description: string
  content: string
}
export interface AIPromptLibrary {
  rulesDir: string
  skillsDir: string
  rules: AIRuleFile[]
  skills: AIPromptSkill[]
  rulesPrompt: string
}

export function emptyAIPromptLibrary(): AIPromptLibrary {
  return { rulesDir: '', skillsDir: '', rules: [], skills: [], rulesPrompt: '' }
}

function normalizeAIPromptLibrary(value: unknown): AIPromptLibrary {
  const source = (value ?? {}) as Record<string, unknown>
  const rules: AIRuleFile[] = Array.isArray(source.rules)
    ? (source.rules as unknown[]).flatMap((rule) => {
        if (!rule || typeof rule !== 'object') return []
        const entry = rule as Record<string, unknown>
        if (typeof entry.name !== 'string' || typeof entry.content !== 'string') return []
        return [{ name: entry.name, content: entry.content }]
      })
    : []
  const skills: AIPromptSkill[] = Array.isArray(source.skills)
    ? (source.skills as unknown[]).flatMap((skill) => {
        if (!skill || typeof skill !== 'object') return []
        const entry = skill as Record<string, unknown>
        if (
          typeof entry.name !== 'string' ||
          typeof entry.description !== 'string' ||
          typeof entry.content !== 'string'
        )
          return []
        return [{ name: entry.name, description: entry.description, content: entry.content }]
      })
    : []
  return {
    rulesDir: typeof source.rulesDir === 'string' ? source.rulesDir : '',
    skillsDir: typeof source.skillsDir === 'string' ? source.skillsDir : '',
    rules,
    skills,
    rulesPrompt: typeof source.rulesPrompt === 'string' ? source.rulesPrompt : '',
  }
}

export async function loadAIPromptLibrary(): Promise<AIPromptLibrary> {
  if (!hasWailsRuntime()) return emptyAIPromptLibrary()
  try {
    const bindings = await import('../../bindings/changeme/internal/app/service')
    return normalizeAIPromptLibrary(await bindings.AIPromptLibrary())
  } catch {
    return emptyAIPromptLibrary()
  }
}

export function combineAIContextPrompt(customPrompt: string, rulesPrompt: string): string {
  const base = (customPrompt ?? '').trim()
  const rules = (rulesPrompt ?? '').trim()
  if (!base) return rules
  if (!rules) return base
  return `${base}\n\n${rules}`
}

export function toSlashSkillItems(
  skills: AIPromptSkill[],
  startAt = 0,
): Array<{
  id: string
  kind: 'skill'
  label: string
  description: string
  content: string
}> {
  return skills.map((skill, index) => ({
    id: `skill-${startAt + index}`,
    kind: 'skill' as const,
    label: skill.name,
    description: skill.description,
    content: skill.content,
  }))
}

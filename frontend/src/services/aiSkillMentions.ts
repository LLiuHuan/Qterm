export interface SkillMentionTextSegment {
  type: 'text'
  text: string
}

export interface SkillMentionSkillSegment {
  type: 'skill'
  name: string
}

export interface SkillMentionTemplateSegment {
  type: 'template'
  id: string
  label: string
}

export interface SkillMentionSnippetSegment {
  type: 'snippet'
  id: string
  label: string
}

export type SkillMentionTokenSegment =
  SkillMentionSkillSegment | SkillMentionTemplateSegment | SkillMentionSnippetSegment

export type SkillMentionSegment = SkillMentionTextSegment | SkillMentionTokenSegment

export interface SkillMentionExpansionContext {
  skills?: ReadonlyArray<{ name: string; content: string }>

  templates?: ReadonlyMap<string, string>

  snippets?: ReadonlyMap<string, string>
}

const MENTION_PATTERN = /\{\{(skill|template|snippet):([^{}]*)\}\}/g

export function formatSkillMention(name: string): string {
  return `{{skill:${encodeURIComponent(name)}}}`
}

export function formatTemplateMention(id: string, label: string): string {
  return `{{template:${encodeURIComponent(id)}:${encodeURIComponent(label)}}}`
}

export function formatSnippetMention(id: string, label: string): string {
  return `{{snippet:${encodeURIComponent(id)}:${encodeURIComponent(label)}}}`
}

export function formatMentionToken(segment: SkillMentionTokenSegment): string {
  if (segment.type === 'skill') return formatSkillMention(segment.name)
  if (segment.type === 'template') return formatTemplateMention(segment.id, segment.label)
  return formatSnippetMention(segment.id, segment.label)
}

function parseMention(kind: string, payload: string): SkillMentionTokenSegment | null {
  try {
    if (kind === 'skill') return { type: 'skill', name: decodeURIComponent(payload) }
    const [encodedId, encodedLabel, ...rest] = payload.split(':')
    if (!encodedId || encodedLabel === undefined || rest.length) return null
    const id = decodeURIComponent(encodedId)
    const label = decodeURIComponent(encodedLabel)
    if (!id) return null
    return kind === 'template' ? { type: 'template', id, label } : { type: 'snippet', id, label }
  } catch {
    return null
  }
}

export function splitSkillMentions(text: string): SkillMentionSegment[] {
  if (!text) return []
  const segments: SkillMentionSegment[] = []
  let lastIndex = 0
  for (const match of text.matchAll(MENTION_PATTERN)) {
    const index = match.index ?? 0
    if (index > lastIndex) segments.push({ type: 'text', text: text.slice(lastIndex, index) })
    const parsed = parseMention(match[1] ?? '', match[2] ?? '')

    segments.push(parsed ?? { type: 'text', text: match[0] })
    lastIndex = index + match[0].length
  }
  if (lastIndex < text.length) segments.push({ type: 'text', text: text.slice(lastIndex) })
  return segments
}

export function expandMentions(text: string, context: SkillMentionExpansionContext): string {
  if (!text) return text
  const skills = new Map((context.skills ?? []).map((skill) => [skill.name, skill.content.trim()]))
  return splitSkillMentions(text)
    .map((segment) => {
      if (segment.type === 'text') return segment.text
      if (segment.type === 'skill') {
        const content = skills.get(segment.name)
        return content === undefined ? `@${segment.name}` : content
      }
      const library = segment.type === 'template' ? context.templates : context.snippets
      const content = library?.get(segment.id)
      return content === undefined ? `@${segment.label || segment.id}` : content.trim()
    })
    .join('')
}

export function expandSkillMentions(text: string, skills: Array<{ name: string; content: string }>): string {
  if (!text || !skills.length) return text
  return expandMentions(text, { skills })
}

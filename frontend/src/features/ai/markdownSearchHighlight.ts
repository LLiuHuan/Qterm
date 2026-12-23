import type { ComarkPlugin, ElementNode, Node } from '@comark/vue'

function markText(text: string, needle: string): Node[] {
  const lower = text.toLocaleLowerCase()
  if (lower.length !== text.length || !lower.includes(needle)) return [text]
  const nodes: Node[] = []
  let cursor = 0
  for (;;) {
    const at = lower.indexOf(needle, cursor)
    if (at < 0) break
    if (at > cursor) nodes.push(text.slice(cursor, at))
    nodes.push(['mark', { 'data-ai-search-mark': '' }, text.slice(at, at + needle.length)] as ElementNode)
    cursor = at + needle.length
  }
  if (cursor < text.length) nodes.push(text.slice(cursor))
  return nodes
}

function markNode(node: Node, needle: string): Node[] {
  if (typeof node === 'string') return markText(node, needle)
  if (node[0] === null) return [node]
  const [tag, attrs, ...children] = node
  const next: Node[] = []
  for (const child of children) next.push(...markNode(child, needle))
  return [[tag, attrs, ...next]]
}

export function createSearchHighlight(query: string): ComarkPlugin {
  const needle = query.trim().toLocaleLowerCase()
  return {
    name: 'qterm-search-highlight',
    post({ tree }) {
      if (!needle) return
      const next: Node[] = []
      for (const node of tree.nodes) next.push(...markNode(node, needle))
      tree.nodes = next
    },
  }
}

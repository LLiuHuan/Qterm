<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowUp,
  Bot,
  Check,
  ChevronDown,
  Layers,
  Lightbulb,
  MessageCircle,
  Paperclip,
  Plus,
  ShieldCheck,
  Square,
  X,
} from '@lucide/vue'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
} from '../../components/common/ai'
import { useI18n } from '../../locales'
import { providerLogo } from './providerLogos'
import type { AIApprovalMode } from '../../services/aiApproval'
import type { AIProvider } from '../../services/aiProviders'
import type { AIPromptSkill } from '../../services/aiPromptLibrary'
import { formatMentionToken, splitSkillMentions, type SkillMentionTokenSegment } from '../../services/aiSkillMentions'

const props = defineProps<{
  modelValue: string
  mode: 'ask' | 'agent'
  approvalMode: AIApprovalMode
  provider: AIProvider | null
  providers: AIProvider[]
  busy: boolean
  contextCount?: number
  locked?: boolean
  disabled?: boolean
  placeholder?: string

  images?: string[]

  imagesEnabled?: boolean

  skills?: AIPromptSkill[]
}>()
const emit = defineEmits<{
  'update:modelValue': [value: string]
  'update:mode': [value: 'ask' | 'agent']
  approval: [value: AIApprovalMode]
  model: [providerId: string, model: string]
  submit: []
  stop: []
  context: []
  'add-images': [dataUrls: string[]]
  'remove-image': [index: number]

  files: [files: File[]]

  skill: [skill: AIPromptSkill]

  caret: [offset: number | null]
}>()
const { t } = useI18n()
const approvalModes: AIApprovalMode[] = ['strict', 'balanced', 'review', 'automatic']
const modeLabel = computed(() => t(`shell.aiChat.agent.${props.mode === 'agent' ? 'modeAgent' : 'modeAsk'}`))
const modelLabel = computed(() => props.provider?.model || t('shell.aiChat.noProvider'))
const providerLabel = computed(() =>
  props.provider ? `${props.provider.name || props.provider.baseUrl} · ${modelLabel.value}` : modelLabel.value,
)

const currentLogo = computed(() => providerLogo(props.provider))

const composerRoot = ref<HTMLElement | null>(null)
const attachMenuOpen = ref(false)
const attachSkillsOpen = ref(false)
const attachLocked = computed(() => Boolean(props.busy || props.locked || props.disabled))
const richInputEl = ref<HTMLDivElement | null>(null)

const composing = ref(false)
const placeholderText = computed(() => props.placeholder || t('shell.aiChat.placeholder'))
const showPlaceholder = computed(() => !composing.value && !props.modelValue.trim())
let savedRange: Range | null = null
let lastEmittedCaret: number | null | undefined

const ATTACH_ACCEPT =
  'image/png,image/jpeg,image/webp,image/gif,text/*,.md,.txt,.json,.log,.yaml,.yml,.xml,.csv,.go,.ts,.tsx,.vue,.sh,.py,.sql,.html,.css'

function readImageFile(file: File): Promise<string | null> {
  return new Promise((resolve) => {
    const reader = new FileReader()
    reader.onload = () => resolve(typeof reader.result === 'string' ? reader.result : null)
    reader.onerror = () => resolve(null)
    reader.readAsDataURL(file)
  })
}

async function addImageFiles(files: File[]): Promise<void> {
  if (!props.imagesEnabled) return
  const images = files.filter((file) => file.type.startsWith('image/'))
  if (!images.length) return
  const dataUrls = (await Promise.all(images.map(readImageFile))).filter((url): url is string => Boolean(url))
  if (dataUrls.length) emit('add-images', dataUrls)
}

function handlePickedFiles(files: File[]): void {
  if (!files.length) return
  const images: File[] = []
  const documents: File[] = []
  for (const file of files) {
    if (file.type.startsWith('image/')) images.push(file)
    else documents.push(file)
  }
  if (images.length) void addImageFiles(images)
  if (documents.length) emit('files', documents)
}

function pickFiles(): void {
  attachMenuOpen.value = false
  if (attachLocked.value) return
  const input = document.createElement('input')
  input.type = 'file'
  input.accept = ATTACH_ACCEPT
  input.multiple = true
  input.addEventListener('change', () => {
    if (input.files) handlePickedFiles(Array.from(input.files))
  })
  input.click()
}

function toggleAttachMenu(): void {
  if (attachLocked.value) return
  attachMenuOpen.value = !attachMenuOpen.value
}

function openContextFromMenu(): void {
  attachMenuOpen.value = false
  emit('context')
}

function toggleAttachSkills(): void {
  attachSkillsOpen.value = !attachSkillsOpen.value
}

function chooseAttachSkill(skill: AIPromptSkill): void {
  attachMenuOpen.value = false
  emit('skill', skill)
}

function onDocumentPointerDown(event: PointerEvent): void {
  const target = event.target
  if (target instanceof Node && composerRoot.value?.contains(target)) return
  attachMenuOpen.value = false
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') attachMenuOpen.value = false
}

function createMentionChip(segment: SkillMentionTokenSegment): HTMLSpanElement {
  const chip = document.createElement('span')
  chip.className = 'ai-composer-mention-chip'
  chip.contentEditable = 'false'
  chip.dataset.aiComposerMentionKind = segment.type
  if (segment.type === 'skill') {
    chip.dataset.aiComposerSkill = segment.name
    chip.dataset.aiComposerMentionLabel = segment.name
    chip.textContent = segment.name
    return chip
  }
  chip.dataset.aiComposerMentionId = segment.id
  chip.dataset.aiComposerMentionLabel = segment.label
  chip.textContent = segment.label || segment.id
  return chip
}

function mentionSegmentForChip(chip: HTMLElement): SkillMentionTokenSegment | null {
  const skill = chip.dataset.aiComposerSkill
  if (skill !== undefined) return skill ? { type: 'skill', name: skill } : null
  const kind = chip.dataset.aiComposerMentionKind
  const id = chip.dataset.aiComposerMentionId
  if (!id) return null
  const label = chip.dataset.aiComposerMentionLabel ?? ''
  if (kind === 'template') return { type: 'template', id, label }
  if (kind === 'snippet') return { type: 'snippet', id, label }
  return null
}

function mentionTokenForChip(chip: HTMLElement): string | null {
  const segment = mentionSegmentForChip(chip)
  return segment ? formatMentionToken(segment) : null
}

function serializeRichChildren(parent: Node): string {
  let value = ''
  parent.childNodes.forEach((child) => {
    if (child.nodeType === Node.TEXT_NODE) {
      value += child.textContent ?? ''
      return
    }
    if (!(child instanceof HTMLElement)) return
    const mentionToken = mentionTokenForChip(child)
    if (mentionToken !== null) {
      value += mentionToken
      return
    }
    if (child.tagName === 'BR') {
      value += '\n'
      return
    }
    if ((child.tagName === 'DIV' || child.tagName === 'P') && value && !value.endsWith('\n')) value += '\n'
    value += serializeRichChildren(child)
  })
  return value
}

function serializeRich(): string {
  const element = richInputEl.value
  if (!element) return ''

  if (element.childNodes.length === 1 && element.firstChild?.nodeName === 'BR') return ''
  return serializeRichChildren(element)
}

interface RichCaretPoint {
  node: Node
  offset: number
}

function serializedOffsetAtPoint(element: HTMLElement, container: Node, boundaryOffset: number): number | null {
  let consumed = 0
  let found: number | null = null

  const walk = (parent: Node): boolean => {
    let local = ''
    const children = Array.from(parent.childNodes)
    for (let index = 0; index < children.length; index += 1) {
      const child = children[index]
      if (parent === container && boundaryOffset === index) {
        if (child instanceof HTMLElement && (child.tagName === 'DIV' || child.tagName === 'P')) {
          if (local && !local.endsWith('\n')) {
            consumed += 1
          }
        }
        found = consumed
        return true
      }
      if (child.nodeType === Node.TEXT_NODE) {
        const text = child.textContent ?? ''
        if (child === container) {
          found = consumed + boundaryOffset
          return true
        }
        consumed += text.length
        local += text
        continue
      }
      if (!(child instanceof HTMLElement)) continue
      const mentionToken = mentionTokenForChip(child)
      if (mentionToken !== null) {
        if (child === container) {
          found = consumed + mentionToken.length
          return true
        }
        consumed += mentionToken.length
        local += mentionToken
        continue
      }
      if (child.tagName === 'BR') {
        if (child === container) {
          found = consumed + 1
          return true
        }
        consumed += 1
        local += '\n'
        continue
      }
      if ((child.tagName === 'DIV' || child.tagName === 'P') && local && !local.endsWith('\n')) {
        consumed += 1
        local += '\n'
      }
      if (child === container || child.contains(container)) {
        return walk(child)
      }
      const serialized = serializeRichChildren(child)
      consumed += serialized.length
      local += serialized
    }
    if (parent === container && boundaryOffset === children.length) {
      found = consumed
      return true
    }
    return false
  }

  return walk(element) ? found : null
}

function currentCaretOffset(): number | null {
  const element = richInputEl.value
  if (!element) return null
  const selection = window.getSelection()
  if (!selection || !selection.isCollapsed || selection.rangeCount === 0) return null
  const range = selection.getRangeAt(0)
  if (!element.contains(range.startContainer)) return null
  const offset = serializedOffsetAtPoint(element, range.startContainer, range.startOffset)
  return offset === null ? null : Math.min(offset, serializeRich().length)
}

function richRangeAtOffset(element: HTMLElement, requested: number): Range | null {
  const total = serializeRich().length
  const target = Math.max(0, Math.min(requested, total))
  let consumed = 0

  const walk = (parent: Node): RichCaretPoint | null => {
    const children = Array.from(parent.childNodes)

    const boundaryPoint = (index: number): RichCaretPoint => {
      const next = children[index]
      if (next && next.nodeType === Node.TEXT_NODE && (next.textContent ?? '').length > 0) {
        return { node: next, offset: 0 }
      }
      const previous = children[index - 1]
      if (previous && previous.nodeType === Node.TEXT_NODE && (previous.textContent ?? '').length > 0) {
        return { node: previous, offset: (previous.textContent ?? '').length }
      }
      return { node: parent, offset: index }
    }

    if (consumed === target) return boundaryPoint(0)
    let local = ''
    for (let index = 0; index < children.length; index += 1) {
      if (consumed === target) return boundaryPoint(index)
      const child = children[index]
      if (child.nodeType === Node.TEXT_NODE) {
        const text = child.textContent ?? ''
        if (target <= consumed + text.length) return { node: child, offset: target - consumed }
        consumed += text.length
        local += text
        continue
      }
      if (!(child instanceof HTMLElement)) continue
      const mentionToken = mentionTokenForChip(child)
      if (mentionToken !== null) {
        if (target <= consumed + mentionToken.length) {
          return boundaryPoint(target === consumed ? index : index + 1)
        }
        consumed += mentionToken.length
        local += mentionToken
        continue
      }
      if (child.tagName === 'BR') {
        if (target <= consumed + 1) return { node: parent, offset: target === consumed ? index : index + 1 }
        consumed += 1
        local += '\n'
        continue
      }
      if ((child.tagName === 'DIV' || child.tagName === 'P') && local && !local.endsWith('\n')) {
        if (target === consumed) return { node: parent, offset: index }
        consumed += 1
        local += '\n'
      }
      const inside = walk(child)
      if (inside) return inside
      local += serializeRichChildren(child)
    }
    return consumed === target ? boundaryPoint(children.length) : null
  }

  let point = walk(element)
  if (!point) return null

  if (
    target === total &&
    point.node === element &&
    point.offset === element.childNodes.length &&
    element.childNodes.length > 0 &&
    element.lastChild?.nodeType !== Node.TEXT_NODE
  ) {
    const anchor = document.createTextNode(' ')
    element.appendChild(anchor)
    point = { node: anchor, offset: anchor.textContent?.length ?? 0 }
  }
  const range = document.createRange()
  range.setStart(point.node, point.offset)
  range.collapse(true)
  return range
}

function emitCaret(offset: number | null): void {
  if (offset === lastEmittedCaret) return
  lastEmittedCaret = offset
  emit('caret', offset)
}

function emitCaretOffset(): void {
  emitCaret(currentCaretOffset())
}

function renderRich(value: string): void {
  const element = richInputEl.value
  if (!element) return
  element.replaceChildren()
  savedRange = null
  for (const segment of splitSkillMentions(value)) {
    if (segment.type === 'text') {
      if (segment.text) element.appendChild(document.createTextNode(segment.text))
    } else {
      element.appendChild(createMentionChip(segment))
    }
  }
}

function syncRichFromProps(value: string): void {
  if (composing.value) return
  if (serializeRich() === value) return
  renderRich(value)
}

function saveRange(): void {
  const element = richInputEl.value
  const selection = window.getSelection()
  if (!element || !selection || selection.rangeCount === 0) return
  const range = selection.getRangeAt(0)
  if (element.contains(range.commonAncestorContainer)) savedRange = range.cloneRange()
}

function focusRichRange(range: Range | null): Range | null {
  const element = richInputEl.value
  if (!element) return null
  element.focus()
  const selection = window.getSelection()
  let target = range && element.contains(range.commonAncestorContainer) ? range : null
  if (!target && savedRange && element.contains(savedRange.commonAncestorContainer)) target = savedRange.cloneRange()
  if (!target) {
    target = document.createRange()
    target.selectNodeContents(element)
    target.collapse(false)
  }
  if (selection) {
    selection.removeAllRanges()
    selection.addRange(target)
  }
  return target
}

function emitRichValue(): void {
  emit('update:modelValue', serializeRich())
}

function insertPlainText(text: string): void {
  const element = richInputEl.value
  if (!element) return
  const range = focusRichRange(null)
  if (!range) return
  range.deleteContents()
  const node = document.createTextNode(text)
  range.insertNode(node)
  const after = document.createRange()
  after.setStart(node, node.textContent?.length ?? 0)
  after.collapse(true)
  const selection = window.getSelection()
  if (selection) {
    selection.removeAllRanges()
    selection.addRange(after)
  }
  savedRange = after.cloneRange()
  emitCaretOffset()
  nextTick(saveRange)
  emitRichValue()
}

function insertSkillMention(skill: AIPromptSkill): void {
  const element = richInputEl.value
  if (!element) return
  const range = focusRichRange(null)
  if (!range) return
  range.deleteContents()
  const chip = createMentionChip({ type: 'skill', name: skill.name })
  const space = document.createTextNode(' ')
  const fragment = document.createDocumentFragment()
  fragment.appendChild(chip)
  fragment.appendChild(space)
  range.insertNode(fragment)
  const after = document.createRange()
  after.setStart(space, space.textContent?.length ?? 0)
  after.collapse(true)
  const selection = window.getSelection()
  if (selection) {
    selection.removeAllRanges()
    selection.addRange(after)
  }
  savedRange = after.cloneRange()
  emitCaretOffset()
  nextTick(saveRange)
  emitRichValue()
}

function focusInput(): void {
  const element = richInputEl.value
  if (!element) return
  const range = richRangeAtOffset(element, serializeRich().length)
  const applied = focusRichRange(range)
  if (!applied) return
  savedRange = applied.cloneRange()
  emitCaretOffset()
}

function focusRichOffset(offset: number): void {
  const element = richInputEl.value
  if (!element) return
  syncRichFromProps(props.modelValue)
  const range = richRangeAtOffset(element, offset)
  const applied = focusRichRange(range)
  if (!applied) return
  savedRange = applied.cloneRange()
  nextTick(saveRange)
  emitCaretOffset()
}

function onRichInput(): void {
  if (composing.value) return
  emitRichValue()
  saveRange()
  emitCaretOffset()
}

function onRichKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return
  if (event.shiftKey) {
    event.preventDefault()
    insertPlainText('\n')
    return
  }
  event.preventDefault()
  submit()
}

function onRichPaste(event: ClipboardEvent): void {
  if (props.imagesEnabled) {
    const files = Array.from(event.clipboardData?.files ?? []).filter((file) => file.type.startsWith('image/'))
    if (files.length) {
      event.preventDefault()
      void addImageFiles(files)
      return
    }
  }
  event.preventDefault()
  const text = event.clipboardData?.getData('text/plain') ?? ''
  if (text) insertPlainText(text)
}

function onCompositionStart(): void {
  composing.value = true
}

function onCompositionEnd(): void {
  composing.value = false
  emitRichValue()
  saveRange()
  emitCaretOffset()
}

function onFallbackInput(event: Event): void {
  const value = (event.target as HTMLTextAreaElement).value
  emit('update:modelValue', value)
  emitCaret(value.length)
}

watch(
  () => props.modelValue,
  (value) => syncRichFromProps(value),
)

onMounted(() => {
  renderRich(props.modelValue)
  document.addEventListener('selectionchange', onSelectionChange)
})

defineExpose({ focusInput, focusRichOffset, insertSkillMention })

function onSelectionChange(): void {
  saveRange()
  emitCaretOffset()
}

watch(attachMenuOpen, (open) => {
  attachSkillsOpen.value = false
  if (open) {
    document.addEventListener('pointerdown', onDocumentPointerDown, true)
    document.addEventListener('keydown', onDocumentKeydown)
  } else {
    document.removeEventListener('pointerdown', onDocumentPointerDown, true)
    document.removeEventListener('keydown', onDocumentKeydown)
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointerDown, true)
  document.removeEventListener('keydown', onDocumentKeydown)
  document.removeEventListener('selectionchange', onSelectionChange)
})

function onPaste(event: ClipboardEvent): void {
  if (!props.imagesEnabled) return
  const files = Array.from(event.clipboardData?.files ?? []).filter((file) => file.type.startsWith('image/'))
  if (!files.length) return
  event.preventDefault()
  void addImageFiles(files)
}

function submit(): void {
  if (!props.busy && !props.locked && !props.disabled && props.modelValue.trim()) emit('submit')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  submit()
}
</script>

<template>
  <div ref="composerRoot" class="relative @container/ai-composer w-full min-w-0" data-ai-composer-control>
    <InputGroup
      class="ai-composer-group overflow-hidden rounded-xl border-qt-border bg-qt-panel shadow-none has-disabled:opacity-100!"
    >
      <slot name="scope" />
      <div
        v-if="props.images?.length"
        class="flex w-full flex-wrap justify-start gap-1.5 px-2 pt-2"
        data-ai-composer-images
      >
        <div
          v-for="(image, index) in props.images"
          :key="index"
          class="group relative size-14 overflow-hidden rounded-md border border-qt-border"
        >
          <img :src="image" alt="" class="size-full object-cover" />
          <button
            type="button"
            class="absolute end-0.5 top-0.5 rounded-full bg-qt-panel/90 p-0.5 text-qt-muted opacity-0 transition-opacity hover:text-qt-danger group-hover:opacity-100"
            :aria-label="t('shell.aiChat.composer.removeImage')"
            @click="emit('remove-image', index)"
          >
            <X class="size-3" aria-hidden="true" />
          </button>
        </div>
      </div>
      <div class="relative w-full">
        <div
          ref="richInputEl"
          class="ai-rich-input max-h-48 min-h-20 w-full overflow-y-auto whitespace-pre-wrap break-words px-3 pt-3 pb-2 text-xs leading-5 outline-none"
          :contenteditable="props.disabled || props.busy ? 'false' : 'true'"
          role="textbox"
          aria-multiline="true"
          :aria-label="placeholderText"
          :aria-disabled="props.disabled || props.busy"
          data-ai-composer-input
          data-ai-composer-rich
          data-slot="input-group-control"
          @input="onRichInput"
          @keydown="onRichKeydown"
          @paste="onRichPaste"
          @compositionstart="onCompositionStart"
          @compositionend="onCompositionEnd"
        ></div>

        <span
          v-if="showPlaceholder"
          class="ai-rich-placeholder pointer-events-none absolute start-3 end-3 top-3 select-none whitespace-pre-wrap break-words text-xs leading-5"
          aria-hidden="true"
          data-ai-composer-placeholder
        >
          {{ placeholderText }}
        </span>
      </div>
      <textarea
        class="sr-only"
        aria-hidden="true"
        tabindex="-1"
        data-ai-composer-fallback
        :value="props.modelValue"
        :aria-label="props.placeholder || t('shell.aiChat.placeholder')"
        :disabled="props.disabled || props.busy"
        @input="onFallbackInput"
        @keydown="onKeydown"
        @paste="onPaste"
      ></textarea>
      <InputGroupAddon align="block-end" class="gap-1 px-2 py-2">
        <InputGroupButton
          size="icon-sm"
          class="size-7 shrink-0 rounded-full text-qt-muted transition-colors"
          :class="
            attachMenuOpen || props.contextCount || props.images?.length
              ? 'bg-qt-hover text-qt-text'
              : 'hover:bg-qt-hover'
          "
          :disabled="attachLocked"
          :aria-label="t('shell.aiChat.composer.addMenuTitle')"
          :title="t('shell.aiChat.composer.addMenuTitle')"
          aria-haspopup="menu"
          :aria-expanded="attachMenuOpen"
          data-ai-attach-menu
          data-ai-attach-image
          @click="toggleAttachMenu"
        >
          <Plus class="size-4" aria-hidden="true" />
        </InputGroupButton>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <InputGroupButton
              size="xs"
              class="h-7 shrink-0 gap-1 rounded-md px-1.5 text-xs text-qt-muted"
              :aria-label="`${t('shell.aiChat.agent.modeLabel')}: ${modeLabel}`"
              :title="`${t('shell.aiChat.agent.modeLabel')}: ${modeLabel}`"
              data-ai-mode-switch
            >
              <Bot v-if="props.mode === 'agent'" class="size-3.5 shrink-0" aria-hidden="true" />
              <MessageCircle v-else class="size-3.5 shrink-0" aria-hidden="true" />

              <span class="hidden @[17rem]/ai-composer:inline">{{ modeLabel }}</span>
              <ChevronDown class="hidden size-3 shrink-0 @[17rem]/ai-composer:block" aria-hidden="true" />
            </InputGroupButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent side="top" align="start" class="max-w-[calc(100vw-1rem)]" :collision-padding="8">
            <DropdownMenuItem data-ai-mode-option="ask" @select="emit('update:mode', 'ask')">
              <MessageCircle class="size-3.5" aria-hidden="true" />
              {{ t('shell.aiChat.agent.modeAsk') }}
              <Check v-if="props.mode === 'ask'" class="ms-auto size-3.5" aria-hidden="true" />
            </DropdownMenuItem>
            <DropdownMenuItem data-ai-mode-option="agent" @select="emit('update:mode', 'agent')">
              <Bot class="size-3.5" aria-hidden="true" />
              {{ t('shell.aiChat.agent.modeAgent') }}
              <Check v-if="props.mode === 'agent'" class="ms-auto size-3.5" aria-hidden="true" />
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <InputGroupButton
              size="xs"
              class="h-7 shrink-0 gap-1 rounded-md px-1.5 text-xs text-qt-muted"
              :aria-label="`${t('shell.aiChat.approvalMode')}: ${t(`shell.aiChat.mode.${props.approvalMode}`)}`"
              :title="t(`shell.aiChat.mode.${props.approvalMode}`)"
              :disabled="props.busy || props.locked"
              data-ai-approval-mode
            >
              <ShieldCheck class="size-3.5 shrink-0" aria-hidden="true" />

              <span class="hidden max-w-24 truncate @[19rem]/ai-composer:inline">{{
                t(`shell.aiChat.mode.${props.approvalMode}`)
              }}</span>
            </InputGroupButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            side="top"
            align="start"
            class="max-h-80 w-72 max-w-[calc(100vw-1rem)] overflow-auto"
            :collision-padding="8"
          >
            <DropdownMenuLabel>{{ t('shell.aiChat.approvalMode') }}</DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              v-for="approval in approvalModes"
              :key="approval"
              class="flex-col items-start gap-1 py-2"
              :data-ai-mode-option="approval"
              @select="emit('approval', approval)"
            >
              <span class="flex w-full items-center gap-2" :class="approval === 'automatic' ? 'text-qt-warning' : ''">
                {{ t(`shell.aiChat.mode.${approval}`) }}
                <Check v-if="props.approvalMode === approval" class="ms-auto size-3.5" aria-hidden="true" />
              </span>
              <span class="text-xs leading-4 text-qt-muted">{{ t(`shell.aiChat.modeHint.${approval}`) }}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <InputGroupButton
              size="xs"
              class="ms-auto h-7 max-w-[65%] min-w-0 shrink gap-1 rounded-md px-1.5 text-xs"
              :aria-label="providerLabel"
              :title="providerLabel"
              :disabled="props.busy || props.locked || !props.providers.length"
              data-ai-provider-switch
            >
              <component :is="currentLogo" v-if="currentLogo" :size="14" class="shrink-0" aria-hidden="true" />
              <span class="min-w-0 truncate" data-ai-model-label>{{ modelLabel }}</span>
              <ChevronDown class="size-3 shrink-0 text-qt-muted" aria-hidden="true" />
            </InputGroupButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            side="top"
            align="end"
            class="max-h-80 w-72 max-w-[calc(100vw-1rem)] overflow-auto"
            :collision-padding="8"
          >
            <template v-for="(entry, entryIndex) in props.providers" :key="entry.id">
              <DropdownMenuSeparator v-if="entryIndex > 0" />
              <DropdownMenuLabel class="flex items-center gap-2 truncate">
                <component
                  :is="providerLogo(entry)"
                  v-if="providerLogo(entry)"
                  :size="14"
                  class="shrink-0"
                  aria-hidden="true"
                />
                <span class="truncate">{{ entry.name || entry.baseUrl }}</span>
              </DropdownMenuLabel>
              <DropdownMenuItem
                v-for="model in Array.from(new Set([entry.model, ...entry.models].filter(Boolean)))"
                :key="`${entry.id}:${model}`"
                :data-ai-model-option="model"
                @select="emit('model', entry.id, model)"
              >
                <span class="min-w-0 truncate" :title="model">{{ model }}</span>
                <Check
                  v-if="entry.id === props.provider?.id && model === props.provider?.model"
                  class="ms-auto size-3.5 shrink-0"
                  aria-hidden="true"
                />
              </DropdownMenuItem>
            </template>
          </DropdownMenuContent>
        </DropdownMenu>
        <InputGroupButton
          v-if="props.busy"
          size="icon-sm"
          variant="outline"
          class="size-7 shrink-0 rounded-full text-xs"
          :aria-label="t('shell.aiChat.stop')"
          :title="t('shell.aiChat.stop')"
          data-ai-chat-stop
          @click="emit('stop')"
        >
          <Square class="size-3.5" aria-hidden="true" />
        </InputGroupButton>
        <InputGroupButton
          v-else
          size="icon-sm"
          variant="default"
          class="size-7 shrink-0 rounded-full text-xs"
          :aria-label="t('shell.aiChat.send')"
          :title="t('shell.aiChat.send')"
          :disabled="props.disabled || props.locked || !props.modelValue.trim()"
          data-ai-chat-send
          @click="submit"
        >
          <ArrowUp class="size-3.5" aria-hidden="true" />
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>

    <div
      v-if="attachMenuOpen"
      class="absolute end-0 bottom-[calc(100%+0.375rem)] start-0 z-40 overflow-hidden rounded-xl border border-qt-border bg-qt-panel p-1.5 shadow-lg"
      data-ai-attach-menu-panel
      role="menu"
      :aria-label="t('shell.aiChat.composer.addMenuTitle')"
    >
      <p class="m-0 px-2 pt-0.5 pb-1 text-[11px] font-medium text-qt-muted">
        {{ t('shell.aiChat.composer.addMenuTitle') }}
      </p>
      <button
        type="button"
        role="menuitem"
        class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-start text-xs text-qt-text hover:bg-qt-hover"
        data-ai-attach-file
        @click="pickFiles"
      >
        <Paperclip class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
        <span class="min-w-0 flex-1 truncate">{{ t('shell.aiChat.composer.addFile') }}</span>
        <span v-if="props.images?.length" class="shrink-0 text-[10px] tabular-nums text-qt-accent">
          {{ props.images.length }}
        </span>
      </button>
      <button
        type="button"
        role="menuitem"
        class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-start text-xs text-qt-text hover:bg-qt-hover"
        data-ai-context-open
        @click="openContextFromMenu"
      >
        <Layers class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
        <span class="min-w-0 flex-1 truncate">{{ t('shell.aiChat.composer.addContext') }}</span>
        <span v-if="props.contextCount" class="shrink-0 text-[10px] tabular-nums text-qt-accent">
          {{ props.contextCount }}
        </span>
      </button>
      <template v-if="props.skills?.length">
        <button
          type="button"
          role="menuitem"
          class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-start text-xs text-qt-text hover:bg-qt-hover"
          data-ai-attach-skills
          :aria-expanded="attachSkillsOpen"
          @click="toggleAttachSkills"
        >
          <Lightbulb class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
          <span class="min-w-0 flex-1 truncate">{{ t('shell.aiChat.composer.addSkill') }}</span>
          <span class="shrink-0 text-[10px] tabular-nums text-qt-accent">{{ props.skills.length }}</span>
        </button>
        <div
          v-if="attachSkillsOpen"
          class="mt-0.5 flex max-h-48 flex-col gap-0.5 overflow-y-auto border-t border-qt-border/70 pt-1"
          data-ai-attach-skill-list
        >
          <button
            v-for="(skill, skillIndex) in props.skills"
            :key="`${skill.name}-${skillIndex}`"
            type="button"
            role="menuitem"
            class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-start text-xs text-qt-text hover:bg-qt-hover"
            :data-ai-attach-skill="skill.name"
            :title="skill.description || skill.name"
            @click="chooseAttachSkill(skill)"
          >
            <span class="min-w-0 flex-1 truncate">{{ skill.name }}</span>
            <span v-if="skill.description" class="min-w-0 max-w-[55%] truncate text-[10px] text-qt-muted">
              {{ skill.description }}
            </span>
          </button>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
[data-ai-composer-control] .ai-composer-group {
  background-color: var(--qt-app) !important;

  transition: none !important;
}

[data-ai-composer-control] .ai-composer-group > * {
  background-color: transparent !important;
}

[data-ai-composer-control] .ai-composer-group:focus-within {
  border-color: var(--qt-focus) !important;
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--qt-focus) 25%, transparent) !important;
}
.ai-composer-group :deep(textarea),
.ai-composer-group :deep(textarea:is(:focus, :focus-visible)) {
  border: 0 !important;
  background: transparent !important;
  outline: none;
  box-shadow: none !important;
}

.ai-rich-placeholder {
  color: color-mix(in srgb, var(--qt-muted) 80%, transparent);
}

.ai-rich-input :deep(.ai-composer-mention-chip) {
  display: inline-flex;
  max-width: 100%;
  align-items: center;
  border-radius: 4px;

  padding: 0 2px;
  margin: 0;
  background: color-mix(in srgb, var(--qt-accent) 16%, transparent);
  color: var(--qt-accent);
  font-weight: 500;
  line-height: inherit;
  vertical-align: baseline;
  white-space: nowrap;
}
</style>

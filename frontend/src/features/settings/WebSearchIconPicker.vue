<script setup lang="ts">
import { computed, ref } from 'vue'
import { Globe, X } from '@lucide/vue'
import {
  WEB_SEARCH_ICON_MAX_LENGTH,
  WEB_SEARCH_ICON_MIME_TYPES,
  normalizeWebSearchIcon,
} from '../../services/externalLink'
import { toast } from '../../services/toast'
import { useI18n } from '@/locales'

const props = defineProps<{ modelValue?: string }>()

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)

const MAX_SOURCE_BYTES = 2 * 1024 * 1024

const ICON_EDGE = 64

const ACCEPTED_TYPES = new Set<string>(WEB_SEARCH_ICON_MIME_TYPES)
const acceptAttr = WEB_SEARCH_ICON_MIME_TYPES.join(',')
const hasIcon = computed(() => Boolean(normalizeWebSearchIcon(props.modelValue)))

function pick(): void {
  fileInput.value?.click()
}

function clear(): void {
  emit('update:modelValue', '')
}

function readAsDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(new Error('read-failed'))
    reader.onload = () => {
      if (typeof reader.result === 'string') resolve(reader.result)
      else reject(new Error('read-failed'))
    }
    reader.readAsDataURL(file)
  })
}

function decodeImage(dataUrl: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image()
    image.onload = () => resolve(image)
    image.onerror = () => reject(new Error('decode-failed'))
    image.src = dataUrl
  })
}

async function shrinkRaster(file: File): Promise<string> {
  const source = await readAsDataUrl(file)
  const image = await decodeImage(source)
  const width = image.naturalWidth || image.width
  const height = image.naturalHeight || image.height
  if (!width || !height) throw new Error('decode-failed')
  const scale = Math.min(1, ICON_EDGE / Math.max(width, height))
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.round(width * scale))
  canvas.height = Math.max(1, Math.round(height * scale))
  const context = canvas.getContext('2d')
  if (!context) throw new Error('decode-failed')
  context.clearRect(0, 0, canvas.width, canvas.height)
  context.drawImage(image, 0, 0, canvas.width, canvas.height)
  return canvas.toDataURL('image/png')
}

async function onFileChange(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]

  input.value = ''
  if (!file) return
  if (!ACCEPTED_TYPES.has(file.type)) {
    toast.error(t('settings.webSearch.toast.iconUnsupported'))
    return
  }
  if (file.size > MAX_SOURCE_BYTES) {
    toast.error(t('settings.webSearch.toast.iconTooLarge'))
    return
  }
  try {
    const raw = file.type === 'image/svg+xml' ? await readAsDataUrl(file) : await shrinkRaster(file)
    if (raw.length > WEB_SEARCH_ICON_MAX_LENGTH) {
      toast.error(t('settings.webSearch.toast.iconTooLarge'))
      return
    }
    const icon = normalizeWebSearchIcon(raw)
    if (!icon) {
      toast.error(t('settings.webSearch.toast.iconFailed'))
      return
    }
    emit('update:modelValue', icon)
  } catch {
    toast.error(t('settings.webSearch.toast.iconFailed'))
  }
}
</script>

<template>
  <div class="relative shrink-0">
    <button
      type="button"
      class="web-search-icon flex size-7 items-center justify-center overflow-hidden rounded-md border-d bg-qt-panel text-qt-muted transition-colors hover:border-qt-accent hover:text-qt-text"
      :aria-label="t('settings.webSearch.action.uploadIcon')"
      :title="t('settings.webSearch.iconHint')"
      @click="pick"
    >
      <img v-if="hasIcon" :src="props.modelValue" alt="" class="size-full object-contain" draggable="false" />
      <Globe v-else :size="14" />
    </button>
    <button
      v-if="hasIcon"
      type="button"
      class="absolute -top-1 -right-1 flex size-3.5 items-center justify-center rounded-full border-d bg-qt-panel text-qt-muted transition-colors hover:text-qt-danger"
      :aria-label="t('settings.webSearch.action.removeIcon')"
      @click="clear"
    >
      <X :size="9" />
    </button>
    <input ref="fileInput" class="hidden" type="file" :accept="acceptAttr" @change="onFileChange" />
  </div>
</template>

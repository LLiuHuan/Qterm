<script setup lang="ts">
import type { ContextMenuContentEmits, ContextMenuContentProps } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { reactiveOmit } from '@vueuse/core'
import { ContextMenuContent, ContextMenuPortal, useForwardPropsEmits } from 'reka-ui'
import { computed, inject } from 'vue'
import { cn } from '@/lib/utils'
import { dialogThemeContextKey } from '../dialog/themeContext'
import { ScrollArea } from '../scroll-area'

defineOptions({
  inheritAttrs: false,
})

const props = defineProps<ContextMenuContentProps & { class?: HTMLAttributes['class'] }>()
const emits = defineEmits<ContextMenuContentEmits>()

const delegatedProps = reactiveOmit(props, 'class')

const forwarded = useForwardPropsEmits(delegatedProps, emits)
const dialogTheme = inject(dialogThemeContextKey, null)
const themeClass = computed(() => dialogTheme?.value.className ?? '')
const themeStyle = computed(() => dialogTheme?.value.style ?? {})
</script>

<template>
  <ContextMenuPortal>
    <ContextMenuContent
      data-slot="context-menu-content"
      v-bind="{ ...$attrs, ...forwarded }"
      :class="
        cn(
          'data-open:animate-in data-closed:animate-out data-closed:fade-out-0 data-open:fade-in-0 data-closed:zoom-out-95 data-open:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 ring-foreground/10 bg-popover text-popover-foreground min-w-36 rounded-lg p-1 shadow-md ring-1 duration-100 cn-menu-translucent z-50 max-h-(--reka-context-menu-content-available-height) origin-(--reka-context-menu-content-transform-origin) overflow-hidden',
          'qterm-context-menu text-xs',
          themeClass,
          props.class,
        )
      "
      :style="themeStyle"
    >
      <ScrollArea type="scroll" class="qterm-context-menu-scroll">
        <slot />
      </ScrollArea>
    </ContextMenuContent>
  </ContextMenuPortal>
</template>

<style scoped>
.qterm-context-menu-scroll {
  max-height: calc(var(--reka-context-menu-content-available-height) - 0.5rem);
}

.qterm-context-menu-scroll :deep([data-slot='scroll-area-viewport']) {
  height: auto;
  max-height: inherit;
}
</style>

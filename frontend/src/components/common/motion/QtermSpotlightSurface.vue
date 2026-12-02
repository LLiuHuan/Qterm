<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'

const props = withDefaults(
  defineProps<{
    radius?: number

    colorVar?: string
  }>(),
  { radius: 260, colorVar: '--qt-accent' },
)

const root = ref<HTMLElement | null>(null)

let rect: DOMRect | null = null
let frame = 0
let pending: { x: number; y: number } | null = null

function reduceMotion(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-reduced-motion: reduce)').matches
    : false
}

function apply(): void {
  frame = 0
  const el = root.value
  if (!el || !pending) return
  el.style.setProperty('--qt-spotlight-x', `${pending.x}px`)
  el.style.setProperty('--qt-spotlight-y', `${pending.y}px`)
  el.style.setProperty('--qt-spotlight-opacity', '1')
  pending = null
}

function onPointerEnter(): void {
  rect = root.value?.getBoundingClientRect() ?? null
}

function onPointerMove(event: PointerEvent): void {
  if (reduceMotion()) return

  if (!rect) rect = root.value?.getBoundingClientRect() ?? null
  if (!rect) return
  pending = { x: event.clientX - rect.left, y: event.clientY - rect.top }
  if (!frame) frame = window.requestAnimationFrame(apply)
}

function onPointerLeave(): void {
  root.value?.style.setProperty('--qt-spotlight-opacity', '0')
  rect = null
}

onBeforeUnmount(() => {
  if (frame) window.cancelAnimationFrame(frame)
  frame = 0
})
</script>

<template>
  <div
    ref="root"
    class="qterm-spotlight"
    :style="{ '--qt-spotlight-radius': `${props.radius}px`, '--qt-spotlight-color': `var(${props.colorVar})` }"
    @pointerenter="onPointerEnter"
    @pointermove="onPointerMove"
    @pointerleave="onPointerLeave"
  >
    <slot />
  </div>
</template>

<style scoped>
.qterm-spotlight {
  position: relative;
  isolation: isolate;
}

.qterm-spotlight::after {
  position: absolute;
  z-index: -1;
  inset: 0;
  border-radius: inherit;
  background: radial-gradient(
    circle var(--qt-spotlight-radius, 260px) at var(--qt-spotlight-x, 50%) var(--qt-spotlight-y, 0%),
    color-mix(in srgb, var(--qt-spotlight-color, var(--qt-accent)) 8%, transparent),
    transparent 70%
  );
  opacity: var(--qt-spotlight-opacity, 0);
  pointer-events: none;
  content: '';
  transition: opacity 220ms ease;
}

@media (prefers-reduced-motion: reduce) {
  .qterm-spotlight::after {
    display: none;
  }
}
</style>

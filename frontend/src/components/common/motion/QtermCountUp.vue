<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    value: number

    decimals?: number

    duration?: number

    suffix?: string

    separator?: boolean
  }>(),
  { decimals: 1, duration: 400, suffix: '', separator: false },
)

const display = ref(normalize(props.value))
let frame = 0

let fromValue = display.value
let toValue = display.value
let startedAt = 0

function reduceMotion(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-reduced-motion: reduce)').matches
    : false
}

function normalize(value: number): number {
  return Number.isFinite(value) ? value : 0
}

function cancel(): void {
  if (frame) window.cancelAnimationFrame(frame)
  frame = 0
}

function settle(): void {
  cancel()
  display.value = toValue
}

function tick(now: number): void {
  if (!startedAt) startedAt = now
  const progress = props.duration > 0 ? Math.min(1, (now - startedAt) / props.duration) : 1

  const eased = 1 - (1 - progress) ** 3
  display.value = fromValue + (toValue - fromValue) * eased
  if (progress >= 1) {
    frame = 0
    settle()
    return
  }
  frame = window.requestAnimationFrame(tick)
}

function play(): void {
  cancel()
  startedAt = 0
  if (reduceMotion() || props.duration <= 0 || fromValue === toValue) {
    settle()
    return
  }
  frame = window.requestAnimationFrame(tick)
}

function groupInteger(text: string): string {
  const [integer, fraction] = text.split('.')
  if (!integer || integer.length <= 3) return text
  const grouped = integer.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return fraction === undefined ? grouped : `${grouped}.${fraction}`
}

const text = computed(() => {
  const decimals = Math.max(0, Math.min(3, Math.trunc(props.decimals)))

  const value = Math.abs(display.value) < 0.5 * 10 ** -decimals ? 0 : display.value
  const rendered = value.toFixed(decimals)
  return props.separator ? groupInteger(rendered) : rendered
})

watch(
  () => props.value,
  (next) => {
    const target = normalize(next)
    if (target === toValue) return

    fromValue = display.value
    toValue = target
    play()
  },
)

onBeforeUnmount(cancel)
</script>

<template>
  <span class="tabular-nums">{{ text }}{{ props.suffix }}</span>
</template>

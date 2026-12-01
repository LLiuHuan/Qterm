<script setup lang="ts">
import { X } from '@lucide/vue'

const props = withDefaults(defineProps<{ disabled?: boolean; label?: string }>(), {
  disabled: false,
  label: '关闭',
})
const emit = defineEmits<{ click: [] }>()
</script>

<template>
  <button
    type="button"
    data-slot="dialog-close-button"
    class="dialog-close-button"
    :disabled="props.disabled"
    :aria-label="props.label"
    @click="emit('click')"
  >
    <X :size="15" aria-hidden="true" />
  </button>
</template>

<style scoped>
.dialog-close-button {
  display: grid;
  width: 26px;
  height: 26px;
  place-items: center;
  padding: 0;
  border: 1px solid var(--qt-border);
  border-radius: 5px;
  color: var(--qt-muted);
  background: transparent;
  cursor: pointer;
  transition:
    color 150ms ease,
    border-color 150ms ease,
    background-color 150ms ease,
    transform 150ms ease;
}

.dialog-close-button:hover:not(:disabled) {
  border-color: color-mix(in srgb, var(--qt-accent) 38%, var(--qt-border));
  color: var(--qt-text);
  background: var(--qt-hover);
  transform: rotate(90deg);
}

.dialog-close-button:active:not(:disabled) {
  transform: rotate(90deg) scale(0.9);
}

.dialog-close-button:focus-visible {
  outline: 2px solid var(--qt-focus);
  outline-offset: 1px;
}

.dialog-close-button:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

@media (prefers-reduced-motion: reduce) {
  .dialog-close-button,
  .dialog-close-button:hover:not(:disabled),
  .dialog-close-button:active:not(:disabled) {
    transition: none;
    transform: none;
  }
}
</style>

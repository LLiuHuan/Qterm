<script setup>
import { nextTick, ref } from "vue";
const props = defineProps({
  steps: { type: Array, required: true },
  modelValue: { type: Number, default: 0 },
  label: { type: String, required: true },
  id: { type: String, required: true },
});
const emit = defineEmits(["update:modelValue"]);
const root = ref(null);
async function select(index, focus = false) {
  emit("update:modelValue", index);
  if (focus) {
    await nextTick();
    root.value?.querySelectorAll("[role=tab]")[index]?.focus();
  }
}
function navigate(event) {
  const keys = {
    ArrowRight: Math.min(props.steps.length - 1, props.modelValue + 1),
    ArrowLeft: Math.max(0, props.modelValue - 1),
    Home: 0,
    End: props.steps.length - 1,
  };
  if (!(event.key in keys)) return;
  event.preventDefault();
  select(keys[event.key], true);
}
</script>
<template>
  <div
    ref="root"
    class="qt-step-rail"
    role="tablist"
    :aria-label="label"
    @keydown="navigate"
  >
    <button
      v-for="(step, index) in steps"
      :id="`${id}-tab-${index}`"
      :key="index"
      type="button"
      role="tab"
      :aria-selected="modelValue === index"
      :aria-controls="`${id}-panel`"
      :tabindex="modelValue === index ? 0 : -1"
      :class="{
        'is-current': modelValue === index,
        'is-past': index < modelValue,
      }"
      @click="select(index)"
    >
      <span class="qt-step-indicator" aria-hidden="true">{{
        index < modelValue ? "✓" : `0${index + 1}`
      }}</span
      ><span>{{ step.label }}</span
      ><i v-if="index < steps.length - 1" aria-hidden="true"></i>
    </button>
  </div>
</template>

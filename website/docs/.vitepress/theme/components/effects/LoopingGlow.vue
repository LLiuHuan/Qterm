<script setup>
import { computed, onMounted, onBeforeUnmount, ref } from "vue";
import BorderGlow from "../BorderGlow.js";
defineOptions({ inheritAttrs: false });
const glow = ref(null),
  visible = ref(false),
  reduced = ref(true),
  hidden = ref(false);
const active = computed(() => visible.value && !reduced.value && !hidden.value);
let observer, media;
function motion() {
  reduced.value = media.matches;
}
function visibility() {
  hidden.value = document.hidden;
}
onMounted(() => {
  media = matchMedia("(prefers-reduced-motion: reduce)");
  motion();
  visibility();
  observer = new IntersectionObserver((entries) => {
    visible.value = entries.some((e) => e.isIntersecting);
  });
  observer.observe(glow.value.$el);
  media.addEventListener("change", motion);
  document.addEventListener("visibilitychange", visibility);
});
onBeforeUnmount(() => {
  observer?.disconnect();
  media?.removeEventListener("change", motion);
  document.removeEventListener("visibilitychange", visibility);
});
</script>
<template>
  <BorderGlow
    ref="glow"
    v-bind="$attrs"
    :animated="false"
    :loop="false"
    :interactive="false"
    ><span
      class="qt-ring-track"
      :class="{ 'is-active': active }"
      aria-hidden="true"
      ><span class="qt-ring-spin"></span></span
    ><slot
  /></BorderGlow>
</template>

<style>
.qt-ring-track {
  position: absolute;
  inset: -1px;
  z-index: 3;
  overflow: hidden;
  padding: 1px;
  border-radius: inherit;
  pointer-events: none;
  opacity: 0;
  mask:
    linear-gradient(#000 0 0) content-box,
    linear-gradient(#000 0 0);
  mask-composite: exclude;
  -webkit-mask:
    linear-gradient(#000 0 0) content-box,
    linear-gradient(#000 0 0);
  -webkit-mask-composite: xor;
}
.qt-ring-track.is-active {
  opacity: 1;
}
.qt-ring-spin {
  position: absolute;
  left: 50%;
  top: 50%;
  width: calc(100% + 100px);
  aspect-ratio: 1;
  background: conic-gradient(
    from 0deg,
    transparent 0deg 230deg,
    #8f7de9 278deg,
    #c5b9ff 308deg,
    #78cbed 333deg,
    transparent 360deg
  );
  transform: translate(-50%, -50%) rotate(0deg);
  animation: qt-button-orbit 3.2s linear infinite;
  animation-play-state: paused;
}
.qt-ring-track.is-active .qt-ring-spin {
  animation-play-state: running;
  will-change: transform;
}
@keyframes qt-button-orbit {
  to {
    transform: translate(-50%, -50%) rotate(360deg);
  }
}
@media (prefers-reduced-motion: reduce) {
  .qt-ring-track {
    display: none;
  }
  .qt-ring-spin {
    animation: none;
  }
}
</style>

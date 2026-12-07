<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { useData, withBase } from "vitepress";
import SpotlightCard from "./effects/SpotlightCard.vue";
const { lang, isDark } = useData();
const root = ref<HTMLElement>();
const playing = ref(false);
let cleanup: (() => void) | undefined;
onMounted(() => {
  const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
  let visible = false;
  const update = () => {
    playing.value = visible && !document.hidden && !motion.matches;
  };
  const observer = new IntersectionObserver((entries) => {
    visible = entries.some((e) => e.isIntersecting);
    update();
  });
  if (root.value) observer.observe(root.value);
  document.addEventListener("visibilitychange", update);
  motion.addEventListener("change", update);
  cleanup = () => {
    observer.disconnect();
    document.removeEventListener("visibilitychange", update);
    motion.removeEventListener("change", update);
  };
});
onBeforeUnmount(() => cleanup?.());
</script>
<template>
  <div
    ref="root"
    class="qt-download-masthead"
    :class="{ 'is-playing': playing }"
  >
    <SpotlightCard
      class="qt-masthead-surface"
      :theme="isDark ? 'dark' : 'light'"
      spotlight-color="#9586ef"
      :spotlight-size="400"
      :intensity="0.18"
      :border-glow="0"
      :proximity="0"
      :ambient="false"
      :flare="false"
      :grain="0"
    >
      <div class="qt-masthead-copy">
        <span>QTERM / GET CONNECTED</span>
        <p class="qt-masthead-title">
          {{
            lang.startsWith("zh")
              ? "准备好，连接下一程。"
              : "Your next connection starts here."
          }}
        </p>
        <p class="qt-masthead-description">
          {{
            lang.startsWith("zh")
              ? "从一台设备，走向每一个工作现场。"
              : "From your device to every place you work."
          }}
        </p>
      </div>
      <svg
        class="qt-download-diagram"
        viewBox="0 0 500 230"
        fill="none"
        aria-hidden="true"
      >
        <g class="qt-diagram-grid">
          <path
            d="M0 45h500M0 90h500M0 135h500M0 180h500M45 0v230M90 0v230M135 0v230M180 0v230M225 0v230M270 0v230M315 0v230M360 0v230M405 0v230M450 0v230"
          />
        </g>
        <g class="qt-diagram-route">
          <path
            d="M166 115h62q22 0 22-22V64q0-20 20-20h70M166 115h174M166 115h62q22 0 22 22v29q0 20 20 20h70"
          />
        </g>
        <g class="qt-diagram-signal">
          <path
            d="M166 115h62q22 0 22-22V64q0-20 20-20h70M166 115h174M166 115h62q22 0 22 22v29q0 20 20 20h70"
          />
        </g>
        <g class="qt-diagram-window">
          <rect x="48" y="66" width="118" height="98" rx="9" />
          <path d="M48 86h118" />
          <circle cx="60" cy="76" r="2" />
          <circle cx="68" cy="76" r="2" />
          <circle cx="76" cy="76" r="2" />
          <image
            :href="withBase('/product/qterm-icon.png')"
            x="84"
            y="99"
            width="44"
            height="44"
          />
        </g>
        <g class="qt-diagram-node">
          <rect x="340" y="23" width="110" height="42" rx="6" />
          <rect x="340" y="94" width="110" height="42" rx="6" />
          <rect x="340" y="165" width="110" height="42" rx="6" />
          <circle cx="356" cy="44" r="3" />
          <circle cx="356" cy="115" r="3" />
          <circle cx="356" cy="186" r="3" />
          <text x="370" y="49">SSH</text>
          <text x="370" y="120">SFTP</text>
          <text x="370" y="191">RDP</text>
        </g>
      </svg>
    </SpotlightCard>
  </div>
</template>
<style>
.qt-download-masthead {
  margin: 0 0 36px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 10px;
  overflow: hidden;
  background:
    radial-gradient(
      ellipse at 75% 50%,
      color-mix(in srgb, var(--vp-c-brand-1) 8%, transparent),
      transparent 65%
    ),
    var(--vp-c-bg-soft);
}
.qt-download-masthead .qt-masthead-surface {
  display: grid;
  grid-template-columns: 1.15fr 1fr;
  align-items: center;
  gap: 20px;
  min-height: 244px;
  padding: 24px 38px;
  border-radius: 0;
  background: transparent;
  box-shadow: none;
}
.qt-masthead-surface > .spotlight-card__border,
.qt-masthead-surface > .spotlight-card__edge {
  display: none;
}
.qt-masthead-copy {
  min-width: 0;
}
.qt-masthead-copy > span {
  font:
    10px/1.6 ui-monospace,
    monospace;
  letter-spacing: 0.17em;
  color: var(--vp-c-brand-1);
}
.qt-masthead-copy .qt-masthead-title {
  font-size: clamp(26px, 2.7vw, 38px);
  font-weight: 600;
  line-height: 1.3;
  letter-spacing: -0.04em;
  margin: 14px 0 12px;
  color: var(--vp-c-text-1);
}
.qt-masthead-copy .qt-masthead-description {
  font-size: 14px;
  line-height: 1.8;
  margin: 0;
  color: var(--vp-c-text-2);
}
.qt-download-diagram {
  display: block;
  width: 100%;
  max-height: 230px;
  overflow: visible;
}
.qt-diagram-grid {
  stroke: var(--vp-c-divider);
  opacity: 0.25;
}
.qt-diagram-route {
  stroke: var(--vp-c-brand-1);
  stroke-width: 1.1;
  opacity: 0.25;
}
.qt-diagram-signal {
  stroke: var(--vp-c-brand-1);
  stroke-width: 1.6;
  stroke-dasharray: 18 180;
  animation: qt-download-signal 14s linear infinite;
  animation-play-state: paused;
  opacity: 0.6;
}
.is-playing .qt-diagram-signal {
  animation-play-state: running;
}
.qt-diagram-window rect,
.qt-diagram-node rect {
  fill: var(--vp-c-bg);
  stroke: var(--vp-c-divider);
}
.qt-diagram-window path {
  stroke: var(--vp-c-divider);
}
.qt-diagram-window circle {
  fill: var(--vp-c-text-3);
}
.qt-diagram-node circle {
  fill: var(--vp-c-brand-1);
}
.qt-diagram-node text {
  fill: var(--vp-c-text-2);
  font:
    12px ui-monospace,
    monospace;
  letter-spacing: 0.08em;
}
@keyframes qt-download-signal {
  to {
    stroke-dashoffset: -396;
  }
}
@media (max-width: 700px) {
  .qt-download-masthead {
    margin-bottom: 22px;
  }
  .qt-download-masthead .qt-masthead-surface {
    grid-template-columns: 1fr;
    gap: 12px;
    padding: 24px;
    min-height: 0;
  }
  .qt-masthead-title {
    max-width: 400px;
  }
  .qt-download-diagram {
    height: 130px;
    max-width: 350px;
    justify-self: center;
  }
  .qt-masthead-copy .qt-masthead-description {
    font-size: 12px;
  }
}
@media (prefers-reduced-motion: reduce) {
  .qt-download-masthead .qt-diagram-signal {
    animation: none;
    opacity: 0.25;
  }
  .qt-masthead-surface > .spotlight-card__light {
    display: none;
  }
}
</style>

<script setup>
import { computed } from "vue";
import { useData, withBase } from "vitepress";
import SpotlightCard from "../effects/SpotlightCard.vue";
import ProductIcon from "./ProductIcon.vue";
import AppPreview from "./AppPreview.vue";
import { productContent } from "../../product-content.js";
const props = defineProps({ locale: { type: String, default: "zh" } });
const { isDark } = useData();
const copy = computed(() => productContent[props.locale] || productContent.zh);
</script>
<template>
  <section
    id="capabilities"
    class="qt-middle qt-capabilities"
    aria-labelledby="qt-capability-title"
  >
    <header class="qt-middle-heading animate-on-scroll">
      <div>
        <span class="qt-middle-kicker">01 / THE WORKSPACE</span>
        <h2 id="qt-capability-title">{{ copy.title }}</h2>
      </div>
      <p>{{ copy.intro }}</p>
    </header>
    <div class="qt-capability-grid">
      <SpotlightCard
        v-for="feature in copy.features"
        :key="feature.id"
        class="qt-feature-card animate-on-scroll"
        :class="`qt-feature-${feature.id}`"
        :theme="isDark ? 'dark' : 'light'"
        spotlight-color="#9586ef"
        :intensity="0.16"
        :border-glow="0.35"
        :spotlight-size="300"
        :proximity="0"
        :ambient="false"
        :flare="false"
        :grain="0"
      >
        <div class="qt-feature-top">
          <ProductIcon :name="feature.icon" /><span>{{ feature.tag }}</span>
        </div>
        <h3>{{ feature.title }}</h3>
        <p>{{ feature.description }}</p>
        <div
          class="qt-feature-screen"
          :class="`qt-feature-screen-${feature.id}`"
          aria-hidden="true"
          inert
        >
          <AppPreview
            :scene="
              {
                hosts: 'hosts',
                sessions: 'workspace',
                files: 'files',
                desktop: 'desktop',
              }[feature.id]
            "
            :locale="locale"
            :layout="
              feature.id === 'sessions'
                ? 'split'
                : feature.id === 'hosts'
                  ? 'library'
                  : 'sidebar'
            "
          />
        </div>
        <a
          class="qt-feature-link"
          :href="withBase(`/${locale}/guide/${feature.guide}.html`)"
          >{{ copy.read
          }}<span class="qt-feature-link-line" aria-hidden="true"></span
        ></a>
      </SpotlightCard>
    </div>
    <div class="qt-middle-caption">
      <span>{{ copy.preview }}</span
      ><span>GO / WAILS / VUE</span>
    </div>
    <div class="qt-source-strip">
      <ProductIcon name="command" />
      <p>{{ copy.source }}</p>
      <a
        href="https://github.com/LLiuHuan/Qterm"
        target="_blank"
        rel="noopener noreferrer"
        >{{ copy.sourceLink }}</a
      >
    </div>
  </section>
</template>

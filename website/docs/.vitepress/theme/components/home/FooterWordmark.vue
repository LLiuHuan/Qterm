<script setup>
import { computed } from "vue";
import { useData } from "vitepress";
import TechText from "../effects/TechText.vue";
const { isDark } = useData();
const accent = computed(() => (isDark.value ? "#b2a4fa" : "#6250b7"));
</script>
<template>
  <div class="qt-footer-tech">
    <span class="qt-tech-fallback" aria-hidden="true">QTERM</span>
    <TechText
      text="QTERM"
      font-family="Arial, Helvetica, sans-serif"
      :font-weight="700"
      :font-size="360"
      :letter-spacing="-0.055"
      :accent-color="accent"
      :reach="175"
      :stroke-width="1.1"
      :specks="6"
      :labels="true"
      :selection="true"
      :guides="true"
      :draggable="false"
      :click-kick="false"
      :sweep="true"
      :speed="0.7"
      intro="metrics"
      :intro-duration="1.6"
    />
  </div>
</template>

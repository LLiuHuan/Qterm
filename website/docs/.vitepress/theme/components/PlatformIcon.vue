<script setup lang="ts">
import icons from "./platform-icons.json";
defineProps<{ name: "windows" | "macos" | "linux" }>();
</script>
<template>
  <svg
    class="qt-platform-icon"
    :viewBox="icons[name].viewBox"
    fill="currentColor"
    aria-hidden="true"
    focusable="false"
  >
    <path v-for="(path, index) in icons[name].paths" :key="index" :d="path" />
  </svg>
</template>
<style scoped>
.qt-platform-icon {
  display: block;
  width: 20px;
  height: 20px;
  flex-shrink: 0;
}
</style>

<script setup lang="ts">
import DefaultTheme from "vitepress/theme";
import { useData } from "vitepress";
import { computed, nextTick, onBeforeUnmount, watch } from "vue";
import NotFound from "./components/NotFound.vue";
import HomeZh from "./components/HomeZh.vue";
import HomeEn from "./components/HomeEn.vue";
const { page, isDark } = useData();
const isHome = computed(() =>
  /^(zh|en)\/index\.md$/.test(page.value.relativePath),
);
const isGuide = computed(() =>
  /^(zh|en)\/guide\//.test(page.value.relativePath),
);
const home = computed(() =>
  page.value.relativePath.startsWith("en/") ? HomeEn : HomeZh,
);

if (typeof document !== "undefined") {
  watch(
    isHome,
    (active) =>
      document.documentElement.classList.toggle("lumen-home-page", active),
    { immediate: true, flush: "sync" },
  );
  watch(
    [isHome, isDark, () => page.value.relativePath],
    async () => {
      await nextTick();
      if (!isHome.value) return;
      document
        .querySelector('meta[name="theme-color"]')
        ?.setAttribute("content", isDark.value ? "#07070a" : "#f7f8fb");
      document
        .querySelector('meta[name="apple-mobile-web-app-status-bar-style"]')
        ?.setAttribute(
          "content",
          isDark.value ? "black-translucent" : "default",
        );
    },
    { immediate: true, flush: "post" },
  );
  onBeforeUnmount(() =>
    document.documentElement.classList.remove("lumen-home-page"),
  );
}
</script>
<template>
  <NotFound v-if="page.isNotFound" />
  <div v-else-if="isHome" class="Layout lumen-home-page">
    <main id="VPContent" class="VPContent">
      <div class="VPPage">
        <component :is="home" :key="page.relativePath" />
      </div>
    </main>
  </div>
  <DefaultTheme.Layout v-else :class="{ 'qt-guide-page': isGuide }" />
</template>

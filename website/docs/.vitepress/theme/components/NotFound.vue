<script setup>
import { computed } from "vue";
import { useRoute, withBase } from "vitepress";
const route = useRoute();
const locale = computed(() => (route.path.includes("/en/") ? "en" : "zh"));
const zh = computed(() => locale.value === "zh");
</script>
<template>
  <main class="qt-not-found">
    <a :href="withBase(`/${locale}/`)"
      ><img
        :src="withBase('/product/qterm-icon.png')"
        alt="Qterm"
        width="48"
        height="48"
    /></a>
    <p>404 / QTERM</p>
    <h1>{{ zh ? "连接暂时中断。" : "Connection interrupted." }}</h1>
    <p>
      {{
        zh
          ? "这个页面不存在或已移动。回到首页，继续探索。"
          : "This page has moved or does not exist. Head home to continue exploring."
      }}
    </p>
    <nav :aria-label="zh ? '返回导航' : 'Recovery navigation'">
      <a :href="withBase(`/${locale}/`)">{{ zh ? "返回首页" : "Back home" }}</a
      ><a :href="withBase(`/${locale}/guide/quick-start.html`)">{{
        zh ? "打开文档" : "Read the docs"
      }}</a>
    </nav>
  </main>
</template>
<style scoped>
.qt-not-found {
  min-height: 100svh;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 24px;
  padding: 32px;
  text-align: center;
  background: var(--vp-c-bg);
  color: var(--vp-c-text-1);
}
h1 {
  font-size: clamp(30px, 5vw, 56px);
  line-height: 1.2;
  letter-spacing: -0.04em;
}
p {
  max-width: 480px;
  color: var(--vp-c-text-2);
  line-height: 1.7;
}
nav {
  display: flex;
  gap: 16px;
  flex-wrap: wrap;
  justify-content: center;
}
nav a {
  padding: 10px 18px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 4px;
}
a:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 4px;
}
</style>

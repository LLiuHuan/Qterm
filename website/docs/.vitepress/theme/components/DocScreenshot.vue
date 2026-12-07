<script setup lang="ts">
import { computed } from "vue";
import { useData, withBase } from "vitepress";
import manifest from "./doc-screenshots.json";
const props = defineProps<{ id: string; title: string; description: string }>();
const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));
const shots = computed(() => {
  const locale = isZh.value ? "zh" : "en";
  return (
    (
      manifest[locale] as Record<
        string,
        {
          src: string;
          caption: string;
          uiLanguage: string;
          width: number;
          height: number;
        }[]
      >
    )[props.id] ?? []
  );
});
</script>
<template>
  <figure class="doc-screenshot" :aria-labelledby="`shot-${id}`">
    <figcaption :id="`shot-${id}`">
      <strong>{{ title }}</strong>
      <small>{{
        isZh
          ? "Qterm 0.1.1 · macOS 原生应用实拍 · 独立演示数据"
          : "Qterm 0.1.1 · Native macOS capture · Isolated demo data"
      }}</small>
    </figcaption>
    <template v-if="shots.length">
      <figure
        v-for="shot in shots"
        :key="shot.src"
        class="doc-screenshot-image"
      >
        <a
          :href="withBase(shot.src)"
          target="_blank"
          rel="noopener"
          :aria-label="
            isZh
              ? `打开原图：${shot.caption}`
              : `Open original image: ${shot.caption}`
          "
        >
          <img
            :src="withBase(shot.src)"
            :alt="shot.caption"
            :width="shot.width"
            :height="shot.height"
            loading="lazy"
            decoding="async"
          />
        </a>
        <figcaption>
          {{ shot.caption
          }}<span v-if="shot.uiLanguage !== (isZh ? 'zh' : 'en')">
            {{ isZh ? "（英文界面实拍）" : "(Chinese UI capture)" }}</span
          >
        </figcaption>
      </figure>
      <small>{{
        isZh
          ? "点击图片查看原图。地址、文件及命令均为本地测试示例；配置画面不代表对应集成已完成验证。"
          : "Open an image for full resolution. Addresses, files and commands are local test examples; configuration captures do not imply integration verification."
      }}</small>
    </template>
    <template v-else
      ><p>{{ description }}</p>
      <small>{{
        isZh ? "截图待补充。" : "Screenshot pending."
      }}</small></template
    >
  </figure>
</template>
<style scoped>
.doc-screenshot {
  margin: 28px 0;
  padding: 16px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  background: var(--vp-c-bg-soft);
  overflow-wrap: anywhere;
}
.doc-screenshot > figcaption {
  margin-bottom: 14px;
}
.doc-screenshot strong {
  color: var(--vp-c-text-1);
}
.doc-screenshot small {
  display: block;
  margin-top: 6px;
  line-height: 1.7;
  font-size: 12px;
  color: var(--vp-c-text-2);
}
.doc-screenshot-image {
  margin: 16px 0;
}
.doc-screenshot-image a {
  display: block;
  border-radius: 6px;
  overflow: hidden;
  outline-offset: 4px;
}
.doc-screenshot-image img {
  display: block;
  width: 100%;
  height: auto;
  max-width: 100%;
}
.doc-screenshot-image figcaption {
  margin-top: 8px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--vp-c-text-2);
}
@media (max-width: 480px) {
  .doc-screenshot {
    padding: 10px;
    margin: 20px 0;
  }
}
</style>

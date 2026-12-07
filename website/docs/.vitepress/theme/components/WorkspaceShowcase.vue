<script setup>
import { computed, ref } from "vue";
import { useData, withBase } from "vitepress";
const props = defineProps({ locale: { type: String, default: "zh" } });
const zh = computed(() => props.locale === "zh");
const { isDark } = useData();
const selected = ref("workspace");
const views = computed(() => [
  {
    id: "workspace",
    label: zh.value ? "工作空间" : "Workspace",
    caption: zh.value
      ? "桌面应用截图 · 分屏与自定义背景"
      : "Desktop application · split panes and custom background",
  },
  {
    id: "terminal",
    label: zh.value ? "终端与文件" : "Terminal & files",
    caption: zh.value
      ? "桌面应用截图 · 终端与 SFTP 工具面板"
      : "Desktop application · terminal and SFTP tools",
  },
]);
const current = computed(() =>
  views.value.find((v) => v.id === selected.value),
);

const screenshots = {
  light: { src: "/product/workspace-light.png", width: 1386, height: 878 },
  dark: { src: "/product/workspace-dark.png", width: 1383, height: 878 },
  terminal: { src: "/product/terminal-demo.png", width: 1295, height: 827 },
};
const screenshot = computed(
  () =>
    screenshots[
      selected.value === "terminal"
        ? "terminal"
        : isDark.value
          ? "dark"
          : "light"
    ],
);
</script>
<template>
  <section
    id="workspace"
    class="qt-showcase qt-product"
    aria-labelledby="qt-workspace-title"
  >
    <div class="qt-showcase-head animate-on-scroll">
      <div>
        <div class="qt-eyebrow">QTERM / WORKSPACE</div>
        <h2 id="qt-workspace-title">
          {{ zh ? "远程工作，有条不紊。" : "Remote work. In order." }}
        </h2>
      </div>
      <p>
        {{
          zh
            ? "终端、文件与远程桌面，回到同一个工作空间。以下为真实应用界面。"
            : "Terminals, files and remote desktops in one workspace. Explore the actual application interface."
        }}
      </p>
    </div>
    <div class="qt-product-frame animate-on-scroll">
      <div class="qt-product-toolbar">
        <span class="qt-product-label">Qterm <span>DESKTOP</span></span>
        <div
          class="qt-segmented"
          role="group"
          :aria-label="zh ? '产品画面' : 'Product views'"
        >
          <button
            v-for="view in views"
            :key="view.id"
            :aria-pressed="selected === view.id"
            @click="selected = view.id"
          >
            {{ view.label }}
          </button>
        </div>
        <span class="qt-product-meta"
          >macOS / {{ zh ? "真实 UI" : "ACTUAL UI" }}</span
        >
      </div>
      <figure>
        <img
          :src="withBase(screenshot.src)"
          :width="screenshot.width"
          :height="screenshot.height"
          :alt="
            zh
              ? 'Qterm 的' + current.label + '界面'
              : 'Qterm ' + current.label + ' interface'
          "
          loading="lazy"
          decoding="async"
        />
        <figcaption>{{ current.caption }}</figcaption>
      </figure>
    </div>
    <div class="qt-product-details">
      <p>
        {{
          zh
            ? "主机资产、多会话与侧边工具面板。让连接保持连续，让工作更有秩序。"
            : "Host assets, multiple sessions and contextual tools. Keep your connections together and your work in focus."
        }}
      </p>
      <a :href="withBase(`/${locale}/guide/quick-start.html`)">{{
        zh ? "打开使用指南" : "Read the quick start"
      }}</a>
    </div>
  </section>
</template>

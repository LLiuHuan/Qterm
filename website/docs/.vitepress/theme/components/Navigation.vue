<script setup>
import { computed, ref } from "vue";
import { useData, withBase } from "vitepress";
import BorderGlow from "./effects/LoopingGlow.vue";
import { releaseLinks } from "../release-links.ts";
const props = defineProps({ locale: { type: String, default: "zh" } });
const { isDark } = useData();
const open = ref(false);
const menu = ref(false);
const zh = computed(() => props.locale === "zh");
const route = (path = "") => withBase(`/${props.locale}/${path}`);
const links = computed(() => [
  [zh.value ? "文档" : "Docs", "guide/introduce.html"],
  [zh.value ? "下载" : "Downloads", "download.html"],
  [zh.value ? "更新日志" : "Changelog", "changelog.html"],
  [zh.value ? "反馈" : "Feedback", "feedback.html"],
]);
const features = computed(() => [
  ["SSH", "guide/ssh.html"],
  ["SFTP", "guide/sftp.html"],
  ["RDP", "guide/rdp.html"],
  [zh.value ? "跳板机" : "Jump hosts", "guide/jump-host.html"],
  [zh.value ? "批量操作" : "Batch workflows", "guide/batch.html"],
]);
</script>
<template>
  <nav
    class="lumen-nav"
    :class="{ 'mobile-menu-open': open }"
    data-v-5affaef6
    aria-label="Primary navigation"
    @keydown.esc="
      open = false;
      menu = false;
    "
  >
    <a class="brand" data-v-5affaef6 :href="route()"
      ><img
        class="brand-logo"
        width="36"
        height="36"
        data-v-5affaef6
        :src="withBase('/product/qterm-icon.png')"
        alt=""
      /><span>QTERM</span></a
    >
    <div class="nav-links" data-v-5affaef6>
      <div v-if="releaseLinks.repository" class="nav-item" data-v-5affaef6>
        <a
          class="nav-link"
          data-v-5affaef6
          :href="releaseLinks.repository"
          target="_blank"
          rel="noopener noreferrer"
          >GitHub</a
        >
      </div>
      <div
        v-for="[name, path] in links"
        :key="path"
        class="nav-item"
        data-v-5affaef6
      >
        <a class="nav-link" data-v-5affaef6 :href="route(path)">{{ name }}</a>
      </div>
      <div
        class="nav-item has-menu"
        :class="{ 'is-open': menu }"
        data-v-5affaef6
        @mouseleave="menu = false"
      >
        <button
          class="nav-link nav-trigger"
          data-v-5affaef6
          type="button"
          :aria-expanded="menu"
          @click="menu = !menu"
        >
          {{ zh ? "功能" : "Features" }}
          <span class="chevron" data-v-5affaef6></span>
        </button>
        <div class="nav-menu" data-v-5affaef6 :inert="!menu">
          <a
            v-for="[name, path] in features"
            :key="path"
            data-v-5affaef6
            :href="route(path)"
            >{{ name }}</a
          >
        </div>
      </div>
    </div>
    <button
      class="mobile-menu-button"
      data-v-5affaef6
      type="button"
      aria-label="Menu"
      :aria-expanded="open"
      @click="open = !open"
    >
      <span data-v-5affaef6></span><span data-v-5affaef6></span
      ><span data-v-5affaef6></span>
    </button>
    <div class="nav-actions" data-v-5affaef6>
      <a
        class="action-link"
        data-v-5affaef6
        :href="withBase(zh ? '/en/' : '/zh/')"
        >{{ zh ? "EN" : "中文" }}</a
      ><button
        class="icon-button theme-toggle"
        data-v-5affaef6
        type="button"
        aria-label="Toggle theme"
        @click="isDark = !isDark"
      >
        <span
          class="theme-icon"
          :class="{ dark: isDark }"
          data-v-5affaef6
        ></span></button
      ><BorderGlow
        class-name="nav-commercial-glow"
        :edge-sensitivity="0"
        glow-color="258 83 75"
        background-color="oklch(0.09 0.008 268 / 0.7)"
        :border-radius="0"
        :glow-radius="34"
        :animated="true"
        ><a
          class="solid-link nav-commercial-button"
          data-v-5affaef6
          :href="route('download.html')"
          >{{ zh ? "立即下载" : "Download" }}</a
        ></BorderGlow
      >
    </div>
    <div
      class="mobile-menu"
      data-v-5affaef6
      :inert="!open"
      :aria-hidden="!open"
    >
      <div class="mobile-menu-links" data-v-5affaef6>
        <a
          v-if="releaseLinks.repository"
          class="mobile-nav-link"
          :href="releaseLinks.repository"
          target="_blank"
          rel="noopener noreferrer"
          >GitHub</a
        ><a
          v-for="[name, path] in [...links, ...features]"
          :key="path"
          class="mobile-nav-link"
          data-v-5affaef6
          :href="route(path)"
          >{{ name }}</a
        >
      </div>
      <div class="mobile-menu-actions" data-v-5affaef6>
        <a :href="withBase(zh ? '/en/' : '/zh/')">{{
          zh ? "English" : "简体中文"
        }}</a
        ><button
          class="icon-button theme-toggle"
          data-v-5affaef6
          aria-label="Toggle theme"
          @click="isDark = !isDark"
        >
          <span
            class="theme-icon"
            :class="{ dark: isDark }"
            data-v-5affaef6
          ></span>
        </button>
      </div>
    </div>
  </nav>
</template>

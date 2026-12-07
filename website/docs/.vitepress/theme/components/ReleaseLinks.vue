<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { useData } from "vitepress";
import { githubRepository, releaseLinks } from "../release-links.ts";
import { fetchReleases, formatSize } from "../releases.js";
const { lang } = useData(),
  zh = computed(() => lang.value === "zh-CN");
const detected = ref(""),
  releases = ref([]),
  selected = ref(""),
  status = ref("idle"),
  errorCode = ref(0),
  includePreview = ref(false),
  page = ref(1),
  hasMore = ref(false);
const visible = computed(() =>
  releases.value.filter((r) => includePreview.value || !r.prerelease),
);
const release = computed(
  () =>
    visible.value.find((r) => r.version === selected.value) || visible.value[0],
);
watch(visible, (items) => {
  if (selected.value && !items.some((r) => r.version === selected.value))
    selected.value = "";
});
const platforms = [
  {
    id: "windows",
    name: "Windows",
    detail: "WebView2 · x64 / ARM64",
    symbol: "⊞",
  },
  {
    id: "macos",
    name: "macOS",
    detail: "macOS 12+ · Intel / Apple Silicon",
    symbol: "⌘",
  },
  {
    id: "linux",
    name: "Linux",
    detail: "GTK 4 / WebKitGTK 6.0 · x64 / ARM64",
    symbol: ">_",
  },
];
let controller;
async function load(more = false) {
  if (!githubRepository) return;
  controller?.abort();
  const c = new AbortController();
  controller = c;
  status.value = "loading";
  errorCode.value = 0;
  const nextPage = more ? page.value + 1 : 1;
  try {
    const result = await fetchReleases(githubRepository, c.signal, nextPage);
    if (c.signal.aborted) return;
    releases.value = more
      ? [
          ...releases.value,
          ...result.releases.filter(
            (r) => !releases.value.some((old) => old.version === r.version),
          ),
        ]
      : result.releases;
    page.value = nextPage;
    hasMore.value = result.hasMore;
    status.value = "ready";
  } catch (error) {
    if (!c.signal.aborted) {
      errorCode.value = error.status || 0;
      status.value = "error";
    }
  }
}
onMounted(() => {
  const p = (
    navigator.userAgentData?.platform ||
    navigator.platform ||
    ""
  ).toLowerCase();
  detected.value = p.includes("win")
    ? "windows"
    : p.includes("mac")
      ? "macos"
      : p.includes("linux") && !/android/i.test(navigator.userAgent)
        ? "linux"
        : "";
  load();
});
onUnmounted(() => controller?.abort());
const assets = (id) =>
  release.value?.assets.filter((a) => a.platform === id) || [];
const kindName = (kind) =>
  kind === "portable"
    ? zh.value
      ? "ZIP 便携包"
      : "Portable ZIP"
    : kind === "installer"
      ? zh.value
        ? "安装包"
        : "Installer"
      : zh.value
        ? "归档包"
        : "Archive";
const errorText = computed(() =>
  [403, 429].includes(errorCode.value)
    ? zh.value
      ? "GitHub 请求额度已用尽，请稍后重试或打开官方发布页。"
      : "GitHub rate limit reached. Retry later or open the official releases page."
    : errorCode.value === 404
      ? zh.value
        ? "尚未找到可访问的发行记录。"
        : "No accessible releases were found."
      : zh.value
        ? "暂时无法获取发布信息，请使用官方发布页。"
        : "Release information is unavailable. Use the official releases page.",
);
</script>
<template>
  <div class="qt-release-controls">
    <label
      >{{ zh ? "版本" : "Version" }}
      <select
        v-model="selected"
        :disabled="!visible.length"
        :aria-label="zh ? '选择版本' : 'Choose version'"
      >
        <option value="">
          {{ zh ? "最新（当前筛选）" : "Latest matching release" }}
        </option>
        <option v-for="r in visible" :key="r.version" :value="r.version">
          {{ r.version
          }}{{ r.prerelease ? (zh ? " · 预发布" : " · Prerelease") : "" }}
        </option>
      </select></label
    ><label
      ><input v-model="includePreview" type="checkbox" />
      {{ zh ? "显示预发布版本" : "Include prereleases" }}</label
    >
  </div>
  <div v-if="release" class="qt-release-meta">
    <strong>{{ release.version }}</strong
    ><span v-if="release.prerelease" class="qt-release-preview">{{
      zh ? "预发布 · 可能不稳定" : "Prerelease · may be unstable"
    }}</span
    ><time :datetime="release.date">{{ release.date.slice(0, 10) }}</time
    ><a
      v-if="release.url"
      :href="release.url"
      target="_blank"
      rel="noopener noreferrer"
      >{{ zh ? "官方发布说明" : "Official release notes" }}</a
    >
  </div>
  <p v-if="status === 'loading'" role="status">
    {{ zh ? "正在读取版本…" : "Loading releases…" }}
  </p>
  <p v-if="status === 'error'" role="status">
    {{ errorText }}
    <button class="qt-retry" @click="load()">
      {{ zh ? "重试" : "Retry" }}
    </button>
  </p>
  <p v-if="status === 'ready' && !release" role="status">
    {{ zh ? "此筛选下暂无发行版本。" : "No releases match this filter." }}
  </p>
  <div class="qt-downloads">
    <article v-for="p in platforms" :key="p.id" class="qt-download-card">
      <div class="qt-download-top">
        <span class="qt-platform-symbol" aria-hidden="true">{{ p.symbol }}</span
        ><span v-if="detected === p.id" class="qt-platform-current">{{
          zh ? "当前平台" : "Your platform"
        }}</span>
      </div>
      <h2>{{ p.name }}</h2>
      <p>{{ p.detail }}</p>
      <ul v-if="assets(p.id).length" class="qt-asset-list">
        <li v-for="a in assets(p.id)" :key="a.url">
          <a class="qt-download-action qt-asset" :href="a.url"
            ><strong>{{ a.arch }} · {{ kindName(a.kind) }}</strong
            ><small>{{ a.name }} · {{ formatSize(a.size) }}</small></a
          >
          <details v-if="a.digest" class="qt-digest">
            <summary>SHA-256</summary>
            <code>{{ a.digest.slice(7) }}</code>
          </details>
        </li>
      </ul>
      <span v-else class="qt-download-pending">{{
        zh ? "暂无匹配安装包" : "No matching package"
      }}</span
      ><a
        v-if="releaseLinks[p.id]"
        class="qt-download-fallback"
        :href="release?.url || releaseLinks[p.id]"
        target="_blank"
        rel="noopener noreferrer"
        >{{ zh ? "打开官方发布页" : "Open official releases" }}</a
      >
    </article>
  </div>
  <p class="qt-download-hint">
    {{
      zh
        ? "系统识别仅用于提示，不会自动下载。请按处理器选择 x64（amd64）或 ARM64。"
        : "Platform detection is advisory and never starts a download. Choose x64 (amd64) or ARM64 for your processor."
    }}
  </p>
  <div v-if="release?.checksums.length" class="qt-checksums">
    <strong>{{ zh ? "完整性校验" : "Integrity checks" }}</strong
    ><a v-for="file in release.checksums" :key="file.url" :href="file.url">{{
      file.name
    }}</a>
  </div>
  <details v-if="release?.notes" class="qt-notes">
    <summary>
      {{
        zh
          ? "查看所选版本说明（原文）"
          : "Selected release notes (original language)"
      }}
    </summary>
    <pre class="qt-release-notes">{{ release.notes }}</pre>
  </details>
  <button
    v-if="hasMore"
    class="qt-retry"
    :disabled="status === 'loading'"
    @click="load(true)"
  >
    {{ zh ? "加载更早版本" : "Load older releases" }}
  </button>
</template>

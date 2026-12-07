<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from "vue";
import DownloadMasthead from "./DownloadMasthead.vue";
import PlatformIcon from "./PlatformIcon.vue";
import { useData, withBase } from "vitepress";
import {
  cloudDownloads,
  downloadPackages,
  type DownloadPlatform,
  type DownloadArchitecture,
} from "../download-channels.ts";
const { lang } = useData();
const zh = computed(() => lang.value.startsWith("zh"));
const platform = ref<DownloadPlatform>("macos");
const arch = ref<DownloadArchitecture | "">("");
const format = ref("DMG");
const activeChannel = ref<"cloud" | "github" | "direct">("cloud");
const dialog = ref<HTMLDialogElement>();
const platforms = [
  { id: "windows", label: "Windows" },
  { id: "macos", label: "macOS" },
  { id: "linux", label: "Linux" },
] as const;
const platformName = computed(
  () => platforms.find((p) => p.id === platform.value)?.label ?? "",
);
const preferredFormat = computed(() =>
  platform.value === "macos"
    ? "DMG"
    : platform.value === "windows"
      ? "SETUP.EXE"
      : "APPIMAGE",
);
const available = computed(() =>
  downloadPackages.filter(
    (p) => p.platform === platform.value && p.arch === (arch.value || "x64"),
  ),
);
const selected = computed(() =>
  arch.value
    ? available.value.find((p) => p.format === format.value)
    : undefined,
);
function safeUrl(value = "") {
  try {
    const u = new URL(value);
    return u.protocol === "https:" ? u.href : "";
  } catch {
    return "";
  }
}
const directPackages = computed(() =>
  (["x64", "arm64"] as DownloadArchitecture[])
    .map((architecture) =>
      downloadPackages.find(
        (p) =>
          p.platform === platform.value &&
          p.arch === architecture &&
          p.format === preferredFormat.value,
      ),
    )
    .filter((p): p is (typeof downloadPackages)[number] => !!p),
);
const channelLabel = computed(() =>
  activeChannel.value === "cloud"
    ? zh.value
      ? "网盘下载"
      : "Cloud drive"
    : activeChannel.value === "github"
      ? zh.value
        ? "GitHub 下载"
        : "GitHub download"
      : zh.value
        ? "直链下载"
        : "Direct download",
);
const targetUrl = computed(() => {
  const channel = activeChannel.value;
  return channel === "cloud" ? "" : safeUrl(selected.value?.[channel]);
});
const copiedCloud = ref("");
const copyError = ref(false);
async function copyCloudCode(id: string, code: string) {
  copiedCloud.value = "";
  copyError.value = false;
  try {
    await navigator.clipboard.writeText(code);
    copiedCloud.value = id;
  } catch {
    copyError.value = true;
  }
}
watch(platform, () => {
  arch.value = "";
  format.value = preferredFormat.value;
  dialog.value?.close();
});
watch(available, (packages) => {
  if (!packages.some((p) => p.format === format.value))
    format.value = preferredFormat.value;
});
async function openChannel(
  channel: "cloud" | "github" | "direct",
  architecture?: DownloadArchitecture,
) {
  activeChannel.value = channel;
  copiedCloud.value = "";
  copyError.value = false;
  if (architecture) arch.value = architecture;
  if (!available.value.some((p) => p.format === format.value))
    format.value = preferredFormat.value;
  await nextTick();
  dialog.value?.showModal();
}
function closeBackdrop(event: MouseEvent) {
  if (event.target !== dialog.value) return;
  const r = dialog.value.getBoundingClientRect();
  if (
    event.clientX < r.left ||
    event.clientX > r.right ||
    event.clientY < r.top ||
    event.clientY > r.bottom
  )
    dialog.value.close();
}
function archLabel(value: DownloadArchitecture) {
  if (platform.value === "macos")
    return value === "arm64"
      ? zh.value
        ? "Apple 芯片版"
        : "Apple Silicon"
      : zh.value
        ? "Intel 芯片版"
        : "Intel Mac";
  return value === "arm64"
    ? zh.value
      ? "ARM64 版"
      : "ARM64"
    : zh.value
      ? "x64 版"
      : "x64";
}
onMounted(() => {
  const detected = (
    (navigator as Navigator & { userAgentData?: { platform?: string } })
      .userAgentData?.platform ||
    navigator.platform ||
    ""
  ).toLowerCase();
  if (detected.includes("win")) platform.value = "windows";
  else if (detected.includes("linux") && !/android/i.test(navigator.userAgent))
    platform.value = "linux";
});
</script>
<template>
  <section class="qt-download-channels" aria-labelledby="qterm-download-title">
    <DownloadMasthead />
    <div
      class="qt-platform-picker"
      role="group"
      :aria-label="zh ? '操作系统' : 'Operating system'"
    >
      <button
        v-for="item in platforms"
        :key="item.id"
        type="button"
        :aria-label="item.label"
        :aria-pressed="platform === item.id"
        @click="platform = item.id"
      >
        <PlatformIcon :name="item.id" />{{ item.label }}
      </button>
    </div>
    <div class="qt-download-hero">
      <div class="qt-download-copy">
        <p class="qt-download-eyebrow">QTERM / DESKTOP</p>
        <h1 id="qterm-download-title">
          Qterm <span>for {{ platformName }}</span>
        </h1>
        <p class="qt-download-intro">
          {{
            zh
              ? "终端、文件与远程连接，在同一个工作空间。选择适合你设备的版本，开始连接。"
              : "Terminals, files and remote connections in one workspace. Get the version that fits your device."
          }}
        </p>
        <div class="qt-direct-downloads">
          <div
            v-for="pkg in directPackages"
            :key="pkg.id"
            class="qt-direct-package"
            :data-package="pkg.id"
          >
            <a
              v-if="safeUrl(pkg.direct)"
              class="qt-direct-button"
              :href="safeUrl(pkg.direct)"
              target="_blank"
              rel="noopener noreferrer"
              :aria-label="`${platformName} ${pkg.arch} ${pkg.format} · ${zh ? '直链下载' : 'Direct download'}`"
              @click="arch = pkg.arch"
              ><span>{{ archLabel(pkg.arch) }}</span
              ><span aria-hidden="true">↓</span></a
            >
            <span v-else class="qt-direct-button unavailable">{{
              archLabel(pkg.arch)
            }}</span>
            <small
              >{{ pkg.arch === "arm64" ? "ARM64" : "x64 (amd64)" }} ·
              {{ pkg.format }}</small
            >
            <button
              type="button"
              class="qt-other-format"
              :aria-label="`${archLabel(pkg.arch)} · ${zh ? '其他格式' : 'Other formats'}`"
              @click="openChannel('direct', pkg.arch)"
            >
              {{ zh ? "其他安装包格式" : "Other package formats" }}
            </button>
          </div>
        </div>
        <details class="qt-chip-help">
          <summary>
            {{
              zh
                ? "如何确认芯片 / 处理器类型？"
                : "Which chip or processor do I have?"
            }}
          </summary>
          <p>
            {{
              platform === "macos"
                ? zh
                  ? "打开苹果菜单 → 关于本机：显示 Apple M 系列芯片选择 Apple 芯片版；显示 Intel 处理器选择 Intel 芯片版。"
                  : "Open Apple menu → About This Mac. Choose Apple Silicon for an Apple M-series chip, or Intel Mac for an Intel processor."
                : platform === "windows"
                  ? zh
                    ? "打开设置 → 系统 → 系统信息，查看系统类型：x64 处理器选择 x64；ARM 处理器选择 ARM64。"
                    : "Open Settings → System → About and check System type. Choose x64 for an x64 processor or ARM64 for an ARM processor."
                  : zh
                    ? "运行 uname -m：x86_64 对应 x64；aarch64 / arm64 对应 ARM64。"
                    : "Run uname -m: x86_64 means x64; aarch64 / arm64 means ARM64."
            }}
          </p>
        </details>
        <div class="qt-alternate-downloads">
          <span>{{ zh ? "也可以通过" : "Also available via" }}</span
          ><button type="button" @click="openChannel('cloud')">
            {{ zh ? "网盘下载" : "Cloud drive" }}
            <span aria-hidden="true">↗</span></button
          ><button type="button" @click="openChannel('github')">
            GitHub <span aria-hidden="true">↗</span>
          </button>
        </div>
      </div>
      <figure class="qt-download-preview">
        <div class="qt-preview-stage">
          <img
            class="qt-preview-back"
            :src="withBase('/guide-images/en/sftp-workspace.jpg')"
            width="1279"
            height="798"
            alt=""
            aria-hidden="true"
            decoding="async"
          /><img
            class="qt-preview-front"
            :src="withBase('/guide-images/en/workspace-splits.jpg')"
            width="1279"
            height="798"
            :alt="
              zh
                ? 'Qterm 原生应用的分屏终端与自定义背景'
                : 'Qterm native split terminals with a custom background'
            "
            decoding="async"
          />
        </div>
        <figcaption>
          {{
            zh
              ? "Qterm 原生界面 · 分屏终端与 SFTP"
              : "Native Qterm interface · split terminals and SFTP"
          }}
        </figcaption>
      </figure>
    </div>
    <dialog
      ref="dialog"
      class="qt-package-dialog"
      aria-labelledby="qt-package-dialog-title"
      @click="closeBackdrop"
    >
      <header>
        <div>
          <p>{{ activeChannel === "cloud" ? "Qterm" : platformName }}</p>
          <h2 id="qt-package-dialog-title">{{ channelLabel }}</h2>
        </div>
        <button
          type="button"
          class="qt-dialog-close"
          :aria-label="zh ? '关闭' : 'Close'"
          @click="dialog?.close()"
        >
          ×
        </button>
      </header>
      <template v-if="activeChannel === 'cloud'">
        <p class="qt-dialog-intro">
          {{
            zh
              ? "选择网盘与版本类型，提取码可直接复制。进入分享页后请核对文件的系统、架构和版本。"
              : "Choose a drive and edition, then copy its access code. Check the system, architecture and version on the share page."
          }}
        </p>
        <ul class="qt-cloud-downloads">
          <li
            v-for="drive in cloudDownloads"
            :key="drive.id"
            :data-cloud="drive.id"
          >
            <div class="qt-cloud-card-title">
              <strong>{{
                drive.provider === "lanzou"
                  ? zh
                    ? "蓝奏云"
                    : "Lanzou Cloud"
                  : zh
                    ? "百度网盘"
                    : "Baidu Netdisk"
              }}</strong
              ><span>{{
                drive.edition === "portable"
                  ? zh
                    ? "绿色版"
                    : "Portable edition"
                  : zh
                    ? "完整版"
                    : "Full edition"
              }}</span>
            </div>
            <div class="qt-cloud-code">
              <span
                >{{ zh ? "提取码" : "Access code" }}
                <code>{{ drive.accessCode }}</code></span
              ><button
                type="button"
                :aria-label="`${zh ? '复制提取码' : 'Copy access code'} ${drive.accessCode}`"
                @click="copyCloudCode(drive.id, drive.accessCode)"
              >
                {{
                  copiedCloud === drive.id
                    ? zh
                      ? "已复制"
                      : "Copied"
                    : zh
                      ? "复制"
                      : "Copy"
                }}
              </button>
            </div>
            <a
              :href="safeUrl(drive.url)"
              target="_blank"
              rel="noopener noreferrer"
              :aria-label="`${drive.provider === 'lanzou' ? (zh ? '蓝奏云' : 'Lanzou Cloud') : zh ? '百度网盘' : 'Baidu Netdisk'} · ${drive.edition === 'portable' ? (zh ? '绿色版' : 'Portable edition') : zh ? '完整版' : 'Full edition'}`"
              @click="dialog?.close()"
              >{{ zh ? "打开网盘" : "Open cloud drive" }}
              <span aria-hidden="true">↗</span></a
            >
          </li>
        </ul>
        <p v-if="copyError" class="qt-dialog-note" role="status">
          {{
            zh
              ? "未能自动复制，请手动复制上方提取码。"
              : "Automatic copying failed. Copy the access code shown above manually."
          }}
        </p>
        <footer>
          <button
            type="button"
            class="qt-dialog-cancel"
            @click="dialog?.close()"
          >
            {{ zh ? "关闭" : "Close" }}
          </button>
        </footer>
      </template>
      <template v-else>
        <p class="qt-dialog-intro">
          {{
            zh
              ? "选择设备架构和安装包，打开对应下载地址。"
              : "Choose your architecture and package to open its download URL."
          }}
        </p>
        <fieldset class="qt-architecture-options">
          <legend>
            {{ zh ? "芯片 / 处理器架构" : "Chip / processor architecture" }}
          </legend>
          <label
            v-for="value in ['x64', 'arm64'] as DownloadArchitecture[]"
            :key="value"
            ><input
              v-model="arch"
              type="radio"
              :value="value"
              name="download-architecture"
            /><span
              >{{ archLabel(value)
              }}<small>{{
                value === "arm64" ? "ARM64" : "x64 (amd64)"
              }}</small></span
            ></label
          >
        </fieldset>
        <label class="qt-format-label"
          >{{ zh ? "安装包类型" : "Package type"
          }}<select
            v-model="format"
            :aria-label="zh ? '安装包类型' : 'Package type'"
          >
            <option v-for="pkg in available" :key="pkg.id" :value="pkg.format">
              {{ pkg.format }}
            </option>
          </select></label
        >
        <footer>
          <button
            type="button"
            class="qt-dialog-cancel"
            @click="dialog?.close()"
          >
            {{ zh ? "取消" : "Cancel" }}</button
          ><a
            v-if="selected && targetUrl"
            class="qt-dialog-download"
            :href="targetUrl"
            target="_blank"
            rel="noopener noreferrer"
            @click="dialog?.close()"
            >{{ zh ? "前往下载" : "Open download" }} ↗</a
          ><button v-else type="button" class="qt-dialog-download" disabled>
            {{ zh ? "请先选择架构" : "Choose architecture first" }}
          </button>
        </footer>
      </template>
    </dialog>
  </section>
</template>
<style scoped>
.qt-cloud-downloads {
  display: grid;
  gap: 12px;
  list-style: none;
  padding: 0;
  margin: 18px 0;
}
.qt-cloud-downloads > li {
  padding: 14px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 7px;
  margin: 0;
}
.qt-cloud-card-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 14px;
}
.qt-cloud-card-title > span {
  font-size: 11px;
  color: var(--vp-c-text-2);
  background: var(--vp-c-bg-soft);
  padding: 2px 7px;
  border-radius: 4px;
}
.qt-cloud-code {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 10px 0;
  font-size: 12px;
  color: var(--vp-c-text-2);
}
.qt-cloud-code code {
  margin-left: 6px;
}
.qt-cloud-code button {
  font: inherit;
  font-size: 12px;
  color: var(--vp-c-brand-1);
  cursor: pointer;
  padding: 5px 8px;
}
.qt-cloud-downloads a {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 9px 12px;
  border-radius: 5px;
  background: var(--vp-c-bg-soft);
  border: 1px solid var(--vp-c-divider);
  font-size: 13px;
  color: var(--vp-c-brand-1);
  text-decoration: none;
}
.qt-cloud-downloads a:hover {
  border-color: var(--vp-c-brand-1);
}

.qt-download-channels {
  margin: 0 0 56px;
}
.qt-platform-picker {
  display: flex;
  border-bottom: 1px solid var(--vp-c-divider);
  margin-bottom: 60px;
}
.qt-platform-picker button {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 10px;
  flex: 1;
  padding: 20px 12px 17px;
  border-bottom: 3px solid transparent;
  font: inherit;
  font-size: 17px;
  color: var(--vp-c-text-1);
  cursor: pointer;
}
.qt-platform-picker button[aria-pressed="true"] {
  color: var(--vp-c-brand-1);
  border-bottom-color: var(--vp-c-brand-1);
}
.qt-download-channels button:focus-visible,
.qt-download-channels a:focus-visible,
.qt-download-channels summary:focus-visible,
.qt-download-channels select:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 4px;
}
.qt-download-hero {
  display: grid;
  grid-template-columns: 1fr 1.05fr;
  align-items: center;
  gap: 44px;
  min-height: 440px;
}
.qt-download-copy {
  min-width: 0;
}
.qt-download-eyebrow {
  font-size: 11px;
  letter-spacing: 0.16em;
  color: var(--vp-c-text-2);
  margin: 0 0 12px;
}
.qt-download-copy h1 {
  font-size: 38px;
  line-height: 1.25;
  letter-spacing: -0.04em;
  margin: 0 0 18px;
}
.qt-download-copy h1 span {
  white-space: nowrap;
}
.qt-download-intro {
  color: var(--vp-c-text-2);
  font-size: 15px;
  line-height: 1.9;
  max-width: 490px;
  margin: 0 0 32px;
}
.qt-direct-downloads {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  max-width: 390px;
}
.qt-direct-package {
  min-width: 0;
}
.qt-direct-button {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  min-height: 52px;
  padding: 13px 18px;
  border: 1px solid var(--vp-c-brand-1);
  border-radius: 7px;
  background: var(--vp-c-brand-1);
  color: var(--vp-c-white);
  font-size: 14px;
  font-weight: 600;
  text-decoration: none;
  line-height: 1.5;
}
.qt-direct-button:hover {
  background: var(--vp-c-brand-2);
  border-color: var(--vp-c-brand-2);
  color: var(--vp-c-white);
}
.qt-direct-button.unavailable {
  opacity: 0.5;
}
.qt-direct-package > small {
  display: block;
  font-size: 12px;
  color: var(--vp-c-text-2);
  margin: 9px 0 3px;
}
.qt-other-format {
  font: inherit;
  font-size: 12px;
  color: var(--vp-c-brand-1);
  cursor: pointer;
}
.qt-chip-help {
  margin-top: 18px;
  font-size: 12px;
  line-height: 1.8;
  color: var(--vp-c-text-2);
}
.qt-chip-help summary {
  cursor: pointer;
  color: var(--vp-c-brand-1);
}
.qt-chip-help p {
  max-width: 440px;
  font-size: 12px;
  margin: 8px 0;
}
.qt-alternate-downloads {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 18px;
  margin-top: 34px;
  font-size: 14px;
}
.qt-alternate-downloads > span {
  color: var(--vp-c-text-2);
  font-size: 12px;
}
.qt-alternate-downloads button {
  font: inherit;
  color: var(--vp-c-brand-1);
  cursor: pointer;
}
.qt-download-preview {
  min-width: 0;
  margin: 0;
}
.qt-preview-stage {
  position: relative;
  aspect-ratio: 1.15;
}
.qt-preview-stage img {
  position: absolute;
  display: block;
  width: 94%;
  height: auto;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  box-shadow: 0 15px 40px #0000001a;
}
.qt-preview-back {
  right: 0;
  top: 4%;
  opacity: 0.8;
}
.qt-preview-front {
  left: 0;
  top: 24%;
}
.qt-download-preview figcaption {
  font-size: 11px;
  color: var(--vp-c-text-2);
  text-align: center;
  margin-top: 8px;
}
.qt-package-dialog {
  width: min(480px, calc(100vw - 32px));
  max-height: calc(100dvh - 40px);
  margin: auto;
  padding: 26px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  background: var(--vp-c-bg);
  color: var(--vp-c-text-1);
  box-shadow: 0 24px 80px #0004;
  overflow: auto;
}
.qt-package-dialog::backdrop {
  background: #080b1466;
}
.qt-package-dialog header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 20px;
}
.qt-package-dialog header p {
  margin: 0 0 4px;
  font-size: 12px;
  color: var(--vp-c-text-2);
}
.qt-package-dialog header h2 {
  margin: 0;
  padding: 0;
  border: 0;
  font-size: 24px;
  line-height: 1.4;
}
.qt-dialog-close {
  font-size: 26px;
  line-height: 24px;
  padding: 4px 8px;
  border-radius: 4px;
  color: var(--vp-c-text-2);
  cursor: pointer;
}
.qt-dialog-intro {
  font-size: 13px;
  color: var(--vp-c-text-2);
  line-height: 1.8;
  margin: 16px 0;
}
.qt-architecture-options {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  margin: 20px 0;
  padding: 0;
  border: 0;
}
.qt-architecture-options legend {
  font-size: 12px;
  color: var(--vp-c-text-2);
  margin-bottom: 8px;
}
.qt-architecture-options label {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  padding: 12px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  font-size: 13px;
}
.qt-architecture-options label:has(input:checked) {
  border-color: var(--vp-c-brand-1);
  background: var(--vp-c-bg-soft);
}
.qt-architecture-options input {
  accent-color: var(--vp-c-brand-1);
}
.qt-architecture-options small {
  display: block;
  margin-top: 3px;
  font-size: 11px;
  color: var(--vp-c-text-2);
}
.qt-format-label {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 12px;
  color: var(--vp-c-text-2);
}
.qt-format-label select {
  appearance: auto;
  font: inherit;
  font-size: 14px;
  padding: 10px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  color: var(--vp-c-text-1);
  background: var(--vp-c-bg-soft);
}
.qt-dialog-note,
.qt-access-code {
  font-size: 12px;
  line-height: 1.8;
  color: var(--vp-c-text-2);
  margin: 16px 0;
}
.qt-package-dialog footer {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 24px;
}
.qt-dialog-cancel,
.qt-dialog-download {
  font: inherit;
  font-size: 13px;
  padding: 10px 16px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  text-decoration: none;
  cursor: pointer;
}
.qt-dialog-download {
  background: var(--vp-c-brand-1);
  color: var(--vp-c-white);
  border-color: var(--vp-c-brand-1);
}
.qt-dialog-download:hover {
  color: var(--vp-c-white);
  background: var(--vp-c-brand-2);
}
.qt-dialog-download:disabled {
  opacity: 0.5;
  cursor: default;
}
@media (max-width: 900px) {
  .qt-download-hero {
    gap: 28px;
  }
  .qt-download-copy h1 {
    font-size: 32px;
  }
  .qt-direct-button {
    padding: 12px;
    font-size: 13px;
  }
  .qt-platform-picker {
    margin-bottom: 40px;
  }
}
@media (max-width: 700px) {
  .qt-download-hero {
    grid-template-columns: 1fr;
    gap: 36px;
  }
  .qt-download-copy h1 {
    font-size: 32px;
  }
  .qt-download-preview {
    max-width: 550px;
    width: 100%;
    margin: 0 auto;
  }
  .qt-preview-stage {
    aspect-ratio: 1.35;
  }
  .qt-platform-picker button {
    font-size: 14px;
    padding: 16px 6px;
    gap: 7px;
  }
  .qt-download-intro {
    margin-bottom: 26px;
  }
  .qt-download-copy {
    max-width: 550px;
    margin: auto;
    width: 100%;
  }
  .qt-alternate-downloads {
    margin-top: 26px;
  }
  .qt-platform-picker {
    margin-bottom: 32px;
  }
}
@media (max-width: 420px) {
  .qt-package-dialog {
    padding: 20px;
  }
  .qt-architecture-options {
    gap: 8px;
  }
  .qt-architecture-options label {
    padding: 10px 8px;
  }
  .qt-direct-downloads {
    gap: 12px;
  }
  .qt-direct-button {
    font-size: 12px;
  }
}
</style>

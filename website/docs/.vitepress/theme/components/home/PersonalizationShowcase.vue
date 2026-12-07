<script setup>
import { computed, ref, watch } from "vue";
import { withBase, useData } from "vitepress";
import AppPreview from "./AppPreview.vue";
import { terminalThemes } from "../../terminal-themes.js";
const props = defineProps({ locale: { type: String, default: "zh" } });
const { isDark } = useData();
const zh = computed(() => props.locale === "zh"),
  host = ref("dev-01"),
  layout = ref("sidebar"),
  background = ref("contours"),
  opacity = ref(45),
  fit = ref("cover"),
  themeId = ref(isDark.value ? "default-dark" : "default-light");
watch(isDark, (dark) => {
  if (themeId.value.startsWith("default-"))
    themeId.value = dark ? "default-dark" : "default-light";
});
const layouts = computed(() => [
  { id: "sidebar", label: zh.value ? "侧栏菜单" : "Sidebar" },
  { id: "library", label: zh.value ? "全屏资产库" : "Asset library" },
  { id: "split", label: zh.value ? "左右分屏" : "Side by side" },
  { id: "stack", label: zh.value ? "上下分屏" : "Stacked panes" },
]);
const backgrounds = computed(() => [
  { id: "none", label: zh.value ? "纯色" : "Solid" },
  { id: "contours", label: zh.value ? "等高线" : "Contours" },
  { id: "dunes", label: zh.value ? "沙丘" : "Dunes" },
]);
const theme = computed(() =>
  terminalThemes.find((t) => t.id === themeId.value),
);
const wallpaper = computed(() =>
  background.value === "none"
    ? ""
    : withBase(`/product/background-${background.value}.svg`),
);
const themeName = (t) =>
  t.id === "default-dark"
    ? zh.value
      ? "默认深色"
      : "Default dark"
    : t.id === "default-light"
      ? zh.value
        ? "默认浅色"
        : "Default light"
      : t.name;
function chooseLayout(id) {
  layout.value = id;
}
</script>
<template>
  <section
    id="personalization"
    class="qt-middle qt-personalization"
    aria-labelledby="qt-personalization-title"
  >
    <header class="qt-middle-heading animate-on-scroll">
      <div>
        <span class="qt-middle-kicker">04 / MAKE IT YOURS</span>
        <h2 id="qt-personalization-title">
          {{
            zh ? "空间，按你的习惯展开。" : "A workspace that feels like yours."
          }}
        </h2>
      </div>
      <p>
        {{
          zh
            ? "侧栏或全屏资产库，左右或上下分屏。再配上你自己的背景，找到舒服的工作状态。"
            : "A sidebar or full asset library. Side-by-side or stacked panes. Add your own background and make room for your way of working."
        }}
      </p>
    </header>
    <div class="qt-personalize-frame">
      <div
        class="qt-layout-options"
        role="group"
        :aria-label="zh ? '工作区布局' : 'Workspace layout'"
      >
        <button
          v-for="item in layouts"
          :key="item.id"
          :aria-pressed="layout === item.id"
          @click="chooseLayout(item.id)"
        >
          <span class="qt-layout-glyph" :class="item.id" aria-hidden="true"
            ><i></i><i></i></span
          >{{ item.label }}
        </button>
      </div>
      <div class="qt-personalize-content">
        <AppPreview
          scene="workspace"
          :locale="locale"
          :host="host"
          @host="host = $event"
          :layout="layout"
          :wallpaper="wallpaper"
          :opacity="opacity"
          :fit="fit"
          :style="{
            '--preview-terminal-bg': theme.background,
            '--preview-terminal-fg': theme.foreground,
            '--preview-terminal-green': theme.green,
          }"
        />
        <aside class="qt-personalize-controls">
          <div>
            <span class="qt-settings-label">{{
              zh ? "背景图片" : "Background image"
            }}</span>
            <div
              class="qt-wallpaper-options"
              role="group"
              :aria-label="zh ? '背景示例' : 'Background examples'"
            >
              <button
                v-for="item in backgrounds"
                :key="item.id"
                :aria-pressed="background === item.id"
                @click="background = item.id"
              >
                <span
                  :class="item.id"
                  :style="
                    item.id === 'none'
                      ? {}
                      : {
                          backgroundImage: `url(${withBase(`/product/background-${item.id}.svg`)})`,
                        }
                  "
                ></span
                >{{ item.label }}
              </button>
            </div>
          </div>
          <label class="qt-opacity-control"
            >{{ zh ? "背景不透明度" : "Background opacity"
            }}<output>{{ opacity }}%</output
            ><input
              v-model.number="opacity"
              type="range"
              min="10"
              max="80"
              step="5"
              :aria-label="zh ? '背景不透明度' : 'Background opacity'"
          /></label>
          <label class="qt-fit-control"
            >{{ zh ? "填充方式" : "Image fit"
            }}<select v-model="fit">
              <option value="cover">{{ zh ? "裁剪铺满" : "Cover" }}</option>
              <option value="contain">{{ zh ? "完整适应" : "Contain" }}</option>
              <option value="stretch">{{ zh ? "拉伸铺满" : "Stretch" }}</option>
              <option value="tile">{{ zh ? "平铺" : "Tile" }}</option>
            </select></label
          >
          <div
            class="qt-theme-options"
            role="group"
            :aria-label="zh ? '终端配色' : 'Terminal color schemes'"
          >
            <span class="qt-settings-label">{{
              zh ? "终端配色" : "Terminal colors"
            }}</span
            ><button
              v-for="t in terminalThemes"
              :key="t.id"
              :aria-pressed="themeId === t.id"
              @click="themeId = t.id"
            >
              <i
                :style="{ background: t.background, borderColor: t.foreground }"
              ></i
              >{{ themeName(t) }}
            </button>
          </div>
          <p>
            {{
              zh
                ? "真实设置项的交互示意。背景为官网原创示例图，可在 Qterm 中分别配置深浅主题背景。"
                : "Illustration of real settings. Backgrounds are original website examples; Qterm supports separate light and dark background configurations."
            }}
          </p>
        </aside>
      </div>
      <footer>
        <span>{{
          zh ? "布局与外观预览" : "Layout and appearance preview"
        }}</span
        ><a :href="withBase(`/${locale}/guide/introduce.html`)"
          >{{ zh ? "了解外观设置" : "Explore appearance settings" }} ↗</a
        >
      </footer>
    </div>
  </section>
</template>

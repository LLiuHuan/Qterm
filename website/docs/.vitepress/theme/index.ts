import DownloadChannels from "./components/DownloadChannels.vue";
import DocScreenshot from "./components/DocScreenshot.vue";
import ReleaseLinks from "./components/ReleaseLinks.vue";
import type { Theme } from "vitepress";
import DefaultTheme from "vitepress/theme";
import Layout from "./Layout.vue";
import "./styles/original.css";
import "./styles/overrides.css";
import "./styles/product-middle.css";
import "./styles/documentation.css";
export default {
  extends: DefaultTheme,
  Layout,
  enhanceApp({ app }) {
    app.component("DownloadChannels", DownloadChannels);
    app.component("ReleaseLinks", ReleaseLinks);
    app.component("DocScreenshot", DocScreenshot);
  },
} satisfies Theme;

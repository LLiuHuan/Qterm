import { defineConfig } from "vitepress";
import { baselineCssPlugin } from "../../scripts/baseline-css.mjs";
const locale = (lang: "zh" | "en") => {
  const zh = lang === "zh";
  const link = (p: string) => `/${lang}/${p}`;
  const group = (
    textZh: string,
    textEn: string,
    entries: [string, string, string][],
  ) => ({
    text: zh ? textZh : textEn,
    collapsed: false,
    items: entries.map(([a, b, slug]) => ({
      text: zh ? a : b,
      link: link(`guide/${slug}`),
    })),
  });
  const sidebar = [
    group("开始使用", "Getting started", [
      ["产品介绍", "Introduction", "introduce"],
      ["快速开始", "Quick start", "quick-start"],
      ["主机与资产", "Hosts and assets", "hosts"],
      ["本地数据与迁移", "Data and migration", "data"],
      ["应用锁", "Application lock", "app-lock"],
    ]),
    group("连接与工作区", "Connections and workspace", [
      ["SSH 与高级参数", "SSH and advanced options", "ssh"],
      ["跳板、代理与通道", "Jump hosts and routing", "jump-host"],
      ["Telnet、串口与本地终端", "Telnet, serial and local Shell", "protocols"],
      ["RDP 与 VNC", "RDP and VNC", "rdp"],
      ["标签、分屏与窗口", "Tabs, splits and windows", "workspace"],
      ["同步输入与批量发送", "Sync and batch sending", "batch"],
    ]),
    group("文件与运维", "Files and operations", [
      ["SFTP 与远程编辑", "SFTP and remote editing", "sftp"],
      ["端口转发", "Port forwarding", "port-forwarding"],
      ["监控、进程与服务", "Monitoring and services", "operations"],
      ["Docker 与 Compose", "Docker and Compose", "docker"],
      ["tmux 持久会话", "Persistent tmux sessions", "tmux"],
      ["快捷命令与历史", "Snippets and command history", "commands"],
      ["历史、录制与回放", "History, recording and replay", "recording"],
      ["凭据、指纹与 OTP", "Credentials, keys and OTP", "credentials"],
    ]),
    group("设置参考", "Settings reference", [
      ["设置总览", "Settings index", "settings"],
      ["应用设置", "Application", "settings-application"],
      ["外观、布局与背景", "Appearance and backgrounds", "settings-appearance"],
      ["终端设置", "Terminal", "settings-terminal"],
      ["远程桌面设置", "Remote desktop", "settings-rdp"],
      ["关键字高亮", "Keyword highlighting", "settings-highlight"],
      ["快捷键与全局唤醒", "Shortcuts and summon", "settings-shortcuts"],
      ["AI 助手与设置", "AI assistant and settings", "ai"],
      ["CLI 与外部工具", "CLI and external tools", "cli"],
      ["关于、更新与诊断", "About and diagnostics", "settings-about"],
    ]),
    group("帮助", "Help", [
      ["常见问题与排查", "Troubleshooting", "troubleshooting"],
    ]),
    {
      text: zh ? "项目" : "Project",
      items: [
        ["下载", "Download", "download"],
        ["更新日志", "Changelog", "changelog"],
        ["反馈", "Feedback", "feedback"],
        ["开发路线", "Roadmap", "roadmap"],
      ].map(([a, b, path]) => ({ text: zh ? a : b, link: link(path) })),
    },
  ];
  return {
    description: zh
      ? "Qterm：统一管理终端、文件传输与远程桌面的跨平台工作空间。"
      : "Qterm: a cross-platform workspace for terminals, file transfers and remote desktops.",
    label: zh ? "简体中文" : "English",
    lang: zh ? "zh-CN" : "en-US",
    themeConfig: {
      nav: [
        { text: zh ? "文档" : "Docs", link: link("guide/introduce") },
        { text: zh ? "下载" : "Download", link: link("download") },
        { text: zh ? "更新日志" : "Changelog", link: link("changelog") },
        { text: zh ? "反馈" : "Feedback", link: link("feedback") },
      ],
      sidebar,
      outline: { label: zh ? "本页目录" : "On this page" },
    },
  };
};

const siteBase = (process.env.QTERM_SITE_BASE ?? "/Qterm/").replace(
  /\/?$/,
  "/",
);
const siteUrl = process.env.QTERM_SITE_URL?.replace(/\/$/, "");
if (siteUrl && !/^https:\/\/[^/]+$/.test(siteUrl))
  throw new Error("QTERM_SITE_URL must be an HTTPS origin");
export default defineConfig({
  vite: { plugins: [baselineCssPlugin()] },
  ...(siteUrl ? { sitemap: { hostname: siteUrl + siteBase } } : {}),
  transformHead({ pageData }) {
    const path = pageData.relativePath
      .replace(/index\.md$/, "")
      .replace(/\.md$/, ".html");
    const title = pageData.title ? `${pageData.title} | Qterm` : "Qterm";
    const meta: any[] = [
      ["meta", { property: "og:title", content: title }],
      ["meta", { property: "og:type", content: "website" }],
      [
        "meta",
        {
          property: "og:description",
          content:
            pageData.description ||
            "Qterm — terminals, files and remote desktops.",
        },
      ],
      ["meta", { name: "twitter:card", content: "summary_large_image" }],
    ];
    if (siteUrl)
      meta.push(
        ["link", { rel: "canonical", href: siteUrl + siteBase + path }],
        ["meta", { property: "og:url", content: siteUrl + siteBase + path }],
        [
          "meta",
          {
            property: "og:image",
            content: siteUrl + siteBase + "social-card.png",
          },
        ],
      );
    return meta;
  },
  title: "Qterm",
  description: "Cross-platform remote connection manager",
  base: siteBase,
  appearance: "dark",
  head: [["link", { rel: "icon", href: siteBase + "product/qterm-icon.png" }]],
  locales: { zh: locale("zh"), en: locale("en") },
  themeConfig: {
    socialLinks: [
      { icon: "github", link: "https://github.com/LLiuHuan/Qterm" },
    ],
    logo: "/product/qterm-icon.png",
    search: { provider: "local" },
    footer: { copyright: "Qterm" },
  },
});

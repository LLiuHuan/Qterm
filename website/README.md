# Qterm website

在现有 VitePress 工程中迭代的 Qterm 双语产品官网。保留已认可的 Dither、流光、线框、章节结构与大字页脚；V7 保留真实 Qterm 界面结构；02 流程与 04 外观手动切换，03 工作流自动循环，按钮光圈在可见区域持续旋转。完善亮色波浪与页脚按钮；V9 页脚按用户指定接入 Vue Bits Tech Text，使用虚线字形、选区和工程辅助线效果。

本站部署在 <https://lliuhuan.github.io/Qterm/>，由公开仓 `Qterm` 的 `.github/workflows/docs.yml` 自动构建发布。

## 本地运行

使用 Node 22 与 npm；唯一依赖锁文件是 `package-lock.json`。

```sh
npm ci
npm run verify
npm run dev
```

访问终端显示的地址下的 `/Qterm/zh/`、`/Qterm/en/`（base 默认 `/Qterm/`，与 GitHub Pages 项目站一致；本地想要根路径可设 `QTERM_SITE_BASE=/`）。默认端口 5173，已占用时自动递增。

```sh
npm run preview
npx playwright install chromium
npm run test:browser
```

浏览器测试默认启动生产预览。使用现有预览时可设置 `SITE_TEST_URL=http://127.0.0.1:4176`；本机使用已安装 Chrome 时增加 `PLAYWRIGHT_CHANNEL=chrome`。CI 安装 Chromium、执行检查与浏览器测试并保存报告。首次在不同平台更新截图基线需审阅差异，不能为通过测试盲目更新。

## 主要入口

- `docs/.vitepress/theme/components/HomeZh.vue` / `HomeEn.vue`：保留原布局的双语首页。
- `home-content.js`：共享双语 FAQ；新增展示组件共享逻辑与文案模型。
- `WorkspaceShowcase.vue`：用户提供的桌面工作空间与终端/SFTP 截图，按各图实际比例铺满容器宽度，不复用旧缩略图。
- `components/home/ProductCapabilities.vue` / `ConnectionJourney.vue`：Qterm 专属能力卡片与四阶段 SSH 插画，使用共享 `product-content.js` 中英文文案。
- `components/effects/SpotlightCard.vue`：固定 Vue Bits 源码版本，增加低动态/触摸/离屏清理；`StepRail.vue` 是独立实现的键盘步骤导航。
- `styles/product-middle.css`：新中段的语义配色与响应式布局。
- `WorkflowShowcase.vue`：跳板机、同步输入、双栏传输、真实主题配色，全部为本地模拟。
- `components/home/AppPreview.vue`：按真实产品侧栏、编辑表单、指纹确认、会话和右侧工具区独立绘制的共用示意界面。
- `components/home/PersonalizationShowcase.vue`：手动切换侧栏/全屏资产库/左右和上下分屏，支持示例背景、不透明度、填充方式和真实终端配色。
- `composables/useShowcasePlayback.js`：驱动 03 的可视区域演示，离屏/后台/低动态与控制聚焦时暂停；02/04 不再使用计时器。
- `components/effects/LoopingGlow.vue`：持续按钮光圈，复用原 BorderGlow 并处理可见性与低动态偏好。
- `components/home/FooterWordmark.vue` / `components/effects/TechText.vue`：固定版本 Vue Bits Tech Text；视口内 Canvas 2D 动画、低动态静态显示、可读文本回退，无额外字体或动画依赖。
- `terminal-themes.js`：从 Qterm v0.0.16 核实的配色值。
- `DownloadMasthead.vue`：下载页顶部的原创 SVG 连接节点头图，离屏/后台/低动态暂停；复用现有 SpotlightCard，无新增 WebGL。
- 首页工作空间与 02–04 外层也复用 SpotlightCard 背景跟随光；不覆盖原虚线，触屏不追踪，低动态隐藏。
- `ReleaseLinks.vue` / `releases.js` / `release-links.ts`：真实仓库发行包、历史版本、预发布、校验资源和失败回退；无前端 token。
- `styles/overrides.css`：语义 token、浅色映射与 Qterm 新增样式。
- `scripts/baseline-css.mjs`：仅在构建时移除没有对应组件的恢复样式；`original.css` 文件不修改。
- `tests/browser/`：浏览器交互、路由、截图与 WebGL 生命周期回归。

## 详细产品手册与截图

`docs/zh/guide/`、`docs/en/guide/` 各有 30 篇操作指南，以 v0.0.16 公开源码为基础，并按本机 0.1.1 原生界面与用户提供的当前源码复核。覆盖功能用途、操作步骤、设置值影响、限制与排查；侧栏按任务分组。

`DOC_SCREENSHOTS.md` 列出 29 组双语原生实拍及实际状态。`DocScreenshot` 使用静态清单加载已审阅图片，按原始比例延迟显示并可打开原图；复用其他语言实拍时有明确图注。私有路径已实心遮挡，公开 JPEG 不保留 EXIF/IPTC。`DOC_COVERAGE.md` 提供功能与设置的核对记录。

## 产品与素材真实性

最初提供的前端目录为初始化工程，其 origin 明确指向 [LLiuHuan/Qterm](https://github.com/LLiuHuan/Qterm)。V15 从本机进程定位到实际源码 rear-end/Qterm，并使用已安装 0.1.1 的独立副本拍摄原生界面，仅连接回环测试容器。详见 `PRODUCT_EVIDENCE.md`；没有修改用户的应用源码或正式数据。

官方图标取自该发布标签。当前首页深浅工作空间及终端/SFTP 截图由用户提供，使用桌面应用截图说明；此前内存网关浏览器演示截图的取证作为历史保留。截图不作为原生 SSH/RDP 集成验收的替代。官网演示输入仅显示文本，不执行命令或传输文件。

## 发布配置与限制

`base` 保持 `/docs/`。部署到已确认域名时设置 HTTPS origin：

```sh
QTERM_SITE_URL=https://你的真实域名 npm run build
```

配置后生成 canonical、社交图片绝对地址和 sitemap；未配置时不编造生产域名。社交分享图为 `docs/public/social-card.png`。

真实发布前仍需解决恢复的 Art Design Pro 官网资源授权，以及 VitePress 1.3.4 依赖链中的遗留审计问题。Qterm 的 Apache-2.0 只作为其产品代码/素材的许可依据，不覆盖恢复的第三方官网资源。详见 `THIRD_PARTY_NOTICES.md`。本次没有部署、推送或创建 Git 提交；官网目录不含 Git 元数据。

最新阶段进度与实际验证见 `PROGRESS.md`，参考研究见 `DESIGN_AUDIT.md`，交接入口见 `CODEX_HANDOFF.md`。V15 原片与报告位于被忽略的 `output/v15/`；历史报告仍保留。

## 更换下载页的三种渠道地址

中英文共享 `docs/.vitepress/theme/download-channels.ts`：

- `directDownloadBaseUrl`：正式镜像目录，目前为 `https://qterm.3w.ink/downloads/`。
- `packageFiles`：16 个系统/架构/格式对应的真实 `fileName`，直链由目录与文件名生成。x64 对应文件名 amd64，macOS 对应 darwin；AppImage 保留文件名大小写。
- `githubDownloadBaseUrl`：由已确认仓库生成 `releases/latest/download/`，按同一真实文件名下载最新正式版本。
- `cloudDownloads`：三个独立分享入口（蓝奏云绿色版、百度网盘绿色版、百度网盘完整版），每项维护 url/accessCode/provider/edition。分享密码为公开提取码，支持复制。

主按钮直接下载当前系统的常用格式，其他格式/GitHub 在弹窗选择架构和包类型。网盘弹窗直接列出三个分享入口与提取码，文件由用户在分享页核对，不自动把绿色版/完整版等同于某种包格式。

全部地址使用 HTTPS，已移除演示入口与占位提示。当前 16 个镜像地址均返回附件响应且文件大小与官方 v0.1.1 资产元数据相同；没有把大小匹配当作 SHA-256 验证。网盘使用用户明确提供的链接，未登录验证分享内容。发布新版本时同步镜像文件及校验信息，再核对 GitHub 最新版本。

更换后运行 `npm run verify` 并检查两个下载页。`release-links.ts` 继续控制官方 Releases 元数据来源。

## Nginx 子路径部署

当前构建使用 `/docs/` base，输出目录内直接是 `zh/`、`en/`、`assets/`。使用用户给定的服务器目录时，应将 `/docs/` 通过 alias 映射到 dist 根目录，不能将缺失 JS/CSS 回退为首页 HTML。已验证配置见 `deploy/nginx.conf`，上传结构、HTTPS 面板注意事项和重载说明见 `deploy/README.md`。

首次访问默认暗色（appearance='dark'），用户手动选择的亮/暗偏好继续保留。安装包直链、安全文件名白名单与符号链接限制已收录于 deploy/nginx.conf / deploy/README.md；正式安装包直链已经按文件名接入；后续更换镜像目录或新增格式时修改下载配置。

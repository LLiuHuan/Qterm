# Qterm Nginx 部署

项目保留 `base: '/docs/'`。运行 `npm run build` 后，将 **`docs/.vitepress/dist/` 内的全部内容** 上传到服务器：

```text
/www/sites/qterm.3w.ink/index/dist/
├── index.html
├── 404.html
├── assets/
├── zh/
├── en/
├── product/
└── guide-images/
```

`base` 控制浏览器 URL，不会额外生成一个 dist/docs 目录。因此 `/docs/zh/` 应映射到 `dist/zh/index.html`，而不是 `dist/docs/zh/index.html`。

`nginx.conf` 是对应这种文件布局的配置示例。关键规则：

```nginx
location /docs/ {
    alias /www/sites/qterm.3w.ink/index/dist/;
    try_files $uri $uri.html $uri/ =404;
}
```

`alias` 末尾的 `/` 保留。`$uri.html` 支持无 `.html` 后缀的页面直达；目录由 Nginx index 模块处理。不存在的路径不回退首页，避免把 JS/CSS 请求响应为 HTML。404 页面为 `/docs/404.html`。

域名根路径跳转中文首页，`/docs` 和目录地址规范为末尾带 `/`。`absolute_redirect off` 让跳转返回相对地址，避免在 TLS 反向代理之后把 HTTPS 目录跳转写成 HTTP。

线上目前 HTTP 跳转 HTTPS。若面板分别维护 HTTP/HTTPS server，应在实际提供静态内容的 server 中同步这些 location，保留原有证书、HTTPS 跳转、日志和 ACME 配置。不要用一个仅 listen 80 的示例覆盖现有 TLS 配置。保存后在面板中检测配置并重载；命令行须在实际 Nginx/OpenResty 运行环境执行 `nginx -t`，成功后再重载。

已确认域名并启用 HTTPS 时，可以这样构建正式 canonical/sitemap：

```sh
QTERM_SITE_URL=https://qterm.3w.ink npm run build
```

未在本任务中修改或重载远程服务器。本机通过独立的 nginx:alpine 容器、只读构建挂载和回环端口验证；结果见 PROGRESS.md V20 / output/v20。

参考：[Nginx alias](https://nginx.org/en/docs/http/ngx_http_core_module.html#alias)、[try_files](https://nginx.org/en/docs/http/ngx_http_core_module.html#try_files)、[VitePress 子路径部署](https://vitepress.dev/guide/deploy#setting-a-public-base-path)。

## 安装包直链与目录边界

公开下载文件单独存放在 `/www/sites/qterm.3w.ink/downloads/`，不要放进官网 dist，也不要把服务器任意目录映射成下载根目录。例如上传真正的 `qterm-darwin-arm64.dmg` 后（文件名按实际发行包为准），地址为：

```text
https://qterm.3w.ink/downloads/qterm-darwin-arm64.dmg
```

`nginx.conf` 已包含受限下载规则，请使用完整的下载规则组：

- `/downloads/` 只接受单个 ASCII 文件名，不接受子目录、路径编码、连续两个点或斜杠。命名使用英文字母/数字/点/连字符/下划线；不使用空格或中文文件名。
- 仅允许 dmg/exe/zip/deb/rpm/AppImage/tar.gz/sha256/sig/txt 以及 SHA256SUMS / SHA256SUMS.sig。缺失或不在白名单的文件返回 404。
- `alias` 拼接的是经严格白名单捕获的单个文件名，不是 `$uri` 或任意路径。
- `disable_symlinks on` 禁止符号链接，包括指向目录外文件的链接。下载目录及其父路径应为真实目录；不要为了绕过 403 放开该限制。
- 原始 `$request_uri` 校验用于拒绝编码路径、规范化前的父目录片段；路径穿越请求被拒绝，不仅依赖关闭目录列表。
- 目录入口直接 404，`autoindex off`；仅允许 GET/HEAD，作为附件发送，实际静态文件支持 Range 请求。

文件由管理员上传，只存放允许公开的安装包和校验文件。Nginx 仅需读取权限；不要赋予下载目录 777 或允许网页用户写入。仅扩展文件类型白名单并不等于允许公开目录内所有敏感文件。

**不要将兜底 `location /downloads/` 改成 `^~`**，否则会跳过上面的正则白名单 location。部署到面板时，也不要让其他宽泛正则 location 抢先处理这些下载文件。

正式下载配置已在 `docs/.vitepress/theme/download-channels.ts` 接入：`directDownloadBaseUrl` 配合 `packageFiles.fileName` 生成直链。目前 16 个镜像文件的 HEAD 均成功；新增安装包时先上传验证，再维护文件名记录。

本地安全验证只使用合成文件：正常 GET/HEAD、Range 206、缺失文件、目录、子目录、明文/混合编码/双重编码路径、内外符号链接、POST 均已检查，没有读取真实私有文件。结果在 output/v21/download-security.json。

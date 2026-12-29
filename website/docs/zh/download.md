---
title: 下载 Qterm
description: 下载适合你的系统和架构的 Qterm 安装包，支持直链、网盘和 GitHub。
sidebar: false
aside: false
pageClass: qt-download-page
---

<DownloadChannels />

## 选择架构

Apple Silicon Mac 选择 ARM64，Intel Mac 选择 x64（amd64）。Windows / Linux 的 Intel、AMD 64 位设备选择 x64，ARM 设备选择 ARM64。目前没有 32 位安装包。

## macOS

要求 macOS 12 Monterey 或更新版本。下载对应架构的 DMG，将 `qterm.app` 拖入「应用程序」；ZIP 版解压后移动应用。上游 v0.0.16 README 说明当前使用 ad-hoc 签名、未经过 Apple 公证；首次打开如被拦截，请按系统「隐私与安全性」提示处理。

## Windows

选择 `setup.exe` 安装器，或完整解压 ZIP 后运行 `qterm.exe`。ZIP 便携包仍需要 Microsoft Edge WebView2 Runtime；安装器会检测并尝试安装缺失运行时。

## Linux

需要图形桌面与匹配的 GTK 4 / WebKitGTK 6.0 运行库。按发行版选择 DEB、RPM、AppImage 或 tar.gz。较旧发行版不保证兼容；AppImage 也可能需要 FUSE。具体要求与操作见[官方安装说明](https://github.com/LLiuHuan/Qterm/blob/master/README.md#linux)。

DEB 新版使用独立包名 `lliuhuan-qterm`，文件名仍为 `qterm-linux-<架构>.deb`。不要从 Debian 仓库直接安装同名 `qterm`（这是另一款 BBS 客户端）。如果此前安装过官方旧 DEB，请先按安装说明核实旧包身份并迁移；不要盲目删除旧包。

## 校验与升级

从所选版本获取 `SHA256SUMS` 和提供的签名文件。对比下载文件的 SHA-256；文件摘要只能验证完整性，不等同于验证签名者身份。退出应用并备份配置后再升级。预发布版本可能不稳定，不会默认展示。

安装后阅读[快速开始](./guide/quick-start)。

## 安装包选择表

| 文件类型          | 适合情况                               | 安装后检查                                     |
| ----------------- | -------------------------------------- | ---------------------------------------------- |
| macOS DMG / ZIP   | Apple Silicon 选 arm64，Intel 选 amd64 | 应用放入 Applications 后运行，系统版本满足要求 |
| Windows setup.exe | 需要开始菜单和安装向导                 | 检查 WebView2、安装完成后再启动                |
| Windows ZIP       | 手工管理程序目录                       | 完整解压，不在压缩包中运行；同样需要 WebView2  |
| Linux DEB / RPM   | 发行版能解析对应依赖                   | 使用发行版包管理器安装本地包，不能忽略依赖强装 |
| Linux AppImage    | 希望单文件运行                         | 赋执行权限，按发行版处理 FUSE/运行库           |
| Linux tar.gz      | 自行管理二进制                         | 解压、运行并自行准备图形运行库和入口           |

## 校验文件如何使用

将安装包和同版本 `SHA256SUMS` 放在同一下载目录，查找该包文件名对应摘要，再计算本地摘要比较。示例文件名需要替换成实际下载文件：

```sh
# macOS
shasum -a 256 qterm-darwin-arm64.dmg
# Linux
sha256sum qterm-linux-amd64.deb
```

```powershell
# Windows PowerShell
Get-FileHash .\qterm-windows-amd64-setup.exe -Algorithm SHA256
```

摘要不一致时不要运行该文件，重新从同一官方版本获取并核对。摘要一致只说明与该校验值匹配；签名校验另需可信公钥，不能以“下载了 .sig 文件”代替验签。

## 升级检查表

1. 记录当前版本并[导出资产备份](./guide/data)，按需要导出录制。
2. 阅读新版本说明，选对应系统/架构的包。
3. 停止传输、检查转发与未保存编辑，完全退出应用（不是收进托盘）。
4. 按系统安装或替换程序，不删除本地数据。
5. 重新启动，检查资产、解锁、一个测试连接和必要设置。

安装失败的具体排查见[常见问题](./guide/troubleshooting)。

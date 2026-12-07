# 产品介绍与阅读导航

Qterm 把主机资产、终端、文件传输、远程桌面和常用运维工具放在一个桌面工作空间中，面向 macOS、Windows 和 Linux。界面提供简体中文、繁體中文、English、Français、日本語、한국어、Русский。

> 本手册以 v0.0.16 公开源码为基础，并按本机 Qterm 0.1.1 原生界面与用户提供的当前源码复核操作。截图版本不表示最新公开发行版；不同版本、协议与系统的控件以实际界面为准。

## 先认识四个区域

| 区域         | 用途                 | 如何使用                                                                             |
| ------------ | -------------------- | ------------------------------------------------------------------------------------ |
| 资产库       | 保存和组织主机、分组 | 搜索主机，创建分组，打开连接；可选侧栏树或全屏卡片视图                               |
| 标签与分屏   | 同时操作多个会话     | 切换、排序、锁定标签，左右/上下分屏，拖动分隔线                                      |
| 当前会话     | 终端或远程桌面       | 输入命令、搜索输出，或操作远程桌面；先检查当前焦点                                   |
| 右侧工具面板 | 围绕当前连接展开工具 | 选择 SFTP、监控、进程、服务、Docker、tmux、转发、认证、主题、快捷命令、历史命令或 AI |

<DocScreenshot id="workspace-overview" title="工作空间总览" description="截取包含资产库、两个会话标签、分屏终端和右侧工具栏的完整窗口；用编号指出四个区域。" />
## 按任务阅读

- 第一次使用：[安装下载](../download) → [快速开始](./quick-start) → [资产管理](./hosts) → [SSH](./ssh)。
- 管理连接：[跳板与代理](./jump-host)、[其他协议](./protocols)、[RDP 与 VNC](./rdp)。
- 日常操作：[工作区与分屏](./workspace)、[同步与批量发送](./batch)、[SFTP 与编辑](./sftp)、[快捷命令与历史](./commands)。
- 运维：[端口转发](./port-forwarding)、[监控与服务](./operations)、[Docker](./docker)、[tmux](./tmux)。
- 管理数据：[凭据与 OTP](./credentials)、[保险库与迁移](./data)、[录制与回放](./recording)。
- 个性化：[设置总览](./settings)、[应用](./settings-application)、[外观与背景](./settings-appearance)、[终端](./settings-terminal)、[远程桌面设置](./settings-rdp)、[快捷键](./settings-shortcuts)。
- 扩展：[AI 助手与设置](./ai)、[CLI](./cli)、[故障排查](./troubleshooting)。

## 功能可用性

SSH 的 SFTP、监控、Docker 等工具需要已连接的会话、远端权限和相应命令。网络设备模式主动关闭服务器 Shell 集成和 SFTP。Telnet、串口、本地 Shell、远程桌面不等同于完整 SSH 服务器环境。

官网首页展示的是示意与本地模拟，不会连接服务器或执行命令。下面的手册描述桌面应用操作；示例地址和命令需替换为自己的测试环境。

## 核对依据

[README.md](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/README.md)

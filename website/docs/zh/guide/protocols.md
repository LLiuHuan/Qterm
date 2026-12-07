# Telnet、串口与本地终端

## Telnet

用于仍提供 Telnet 的交换机、路由器或旧设备。创建主机时选择 Telnet，填写地址和端口；常见端口为 23，以设备实际配置为准。连接后按设备提示登录。Telnet 是明文协议，账号和输入不具备 SSH 的传输保护；仅在合适的可信网络中使用。

设备显示乱码时检查字符编码（UTF-8/GBK）；退格不生效时切换 DEL 与 BS；终端控制序列不匹配时检查终端类型。网络设备通常选 vt100。Telnet 不提供 SSH SFTP、端口转发或完整服务器工具。

## 串口

用于本机连接串口控制台、开发板或设备。先接线并安装必要驱动，再创建串口主机。

| 字段      | 用途               | 操作                                                          |
| --------- | ------------------ | ------------------------------------------------------------- |
| 设备      | 指定本机端口       | 刷新并选择，或手动填 `/dev/tty…` / `COM3`；以系统实际枚举为准 |
| 波特率    | 数据传输速率       | 按设备手册选择预设或自定义数值                                |
| 数据位    | 每帧数据长度       | 可选 5/6/7/8，与设备一致                                      |
| 校验位    | 帧校验方式         | 选择 None/Odd/Even/Mark/Space                                 |
| 停止位    | 帧结束间隔         | 可选 1/1.5/2，与设备一致                                      |
| 退格/编码 | 输入兼容与文字转码 | 按设备要求选择；其他 SSH 高级项不适用于串口                   |

<DocScreenshot id="protocol-serial" title="串口与协议选择" description="截取协议列表和串口设置，显示设备、波特率、数据位、校验位、停止位；不要展示真实设备序列号。" />

串口连接失败先检查设备是否被其他程序占用、线缆和驱动、端口访问权限。乱码优先核对整套串口参数，不能只改字体。

## 本地 Shell

使用工具栏「本地终端」或快捷键打开；命令在当前电脑执行。终端的复制、搜索、分屏等交互仍可用，但本地终端不是 SSH 连接，不提供远端 SFTP。

「设置 → 终端 → 本地终端」可指定 Shell 路径或命令名及工作目录。Shell 不支持附加参数，留空使用系统默认；目录不存在时回退主目录并提示。仅影响新开的本地会话。

[终端设置](./settings-terminal) · [快捷键](./settings-shortcuts)

## 核对依据

[HostEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/HostEditorDialog.vue) · [TerminalSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/TerminalSettingsPanel.vue)

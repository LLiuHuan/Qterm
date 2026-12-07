# qterm-cli 与外部工具

## 有什么用

CLI 通过正在运行的桌面应用复用资产和会话，不直接读取数据库或解密保险库。应用在 127.0.0.1 监听本地服务，握手文件 `cli.json` 含端口和一次性 token；按受限权限保存并在退出时清理，不要复制给其他人。

## 安装与每个设置

到「设置 → 应用 → 命令行工具」：

| 设置/动作              | 作用与操作                                                                                           |
| ---------------------- | ---------------------------------------------------------------------------------------------------- |
| 安装到 PATH / 重新安装 | 使用随包客户端；macOS/Linux 建链接并按需调整 shell 配置，Windows 复制并登记用户 PATH；完成后新开终端 |
| 移除                   | 移除所安装 CLI 入口，不是删除主机资产                                                                |
| 智能体说明写入/删除    | 管理 `~/.agents/skills/qterm/SKILL.md`，让支持 skills 的外部工具知道调用方式                         |
| 不检查                 | exec 不做此层命令检查，仅用于完全信任调用方的场景                                                    |
| 按命令规则             | 使用 AI 命令规则；deny 拦截，confirm 也拦截，因为 CLI 无确认弹窗                                     |
| 只允许只读             | 在命令规则之上增加保守只读判定                                                                       |

<DocScreenshot id="cli-settings" title="CLI 安装、命令检查与状态" description="截取应用中命令行安装状态、skills 写入和命令检查强度，再配终端 status/hosts 的示例输出；绝不展示 cli.json/token。" />
## 最小调用流程

保持桌面程序已运行并解锁。在自己的终端执行只读查询：

```sh
qterm-cli status
qterm-cli hosts --query demo
qterm-cli sessions
```

从返回结果获取真实 host ID/session ID，不用名称冒充 ID。按需用 `open HOST_ID` 建立会话，再用 `exec SESSION_ID -- pwd` 检查；这里的占位 ID 需替换，不要直接照抄执行。完成后 `close SESSION_ID`。

## 所有命令与选项

| 命令                                                           | 用途 / 操作                                                                                  |
| -------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| status                                                         | 应用状态和计数                                                                               |
| hosts [--query 关键词]                                         | 资产列表，不返回凭据字段                                                                     |
| sessions                                                       | 当前会话列表                                                                                 |
| open HOST_ID / close SESSION_ID                                | 建立/关闭指定会话                                                                            |
| exec SESSION_ID -- 命令                                        | SSH 后台执行；遵从 CLI 检查策略，命令会真实执行                                              |
| sftp ls SESSION_ID 路径                                        | 列目录，最多 300 条                                                                          |
| sftp read SESSION_ID 路径                                      | 读文本，最多 64 KiB；检查返回的内容/哈希                                                     |
| sftp write SESSION_ID 路径 --expected-hash 哈希 --content 文本 | 乐观并发覆盖写，最多 256 KiB；也可用 --content-file 本地文件；冲突不覆盖，重新读取比较后决定 |
| shell SESSION_ID [--cols N] [--rows N]                         | 独立 PTY 交互，不替换 GUI 中终端；Ctrl-D/远端 exit 结束                                      |
| completion bash/zsh/fish                                       | 输出补全脚本，先阅读再按 Shell 方式加载                                                      |
| --json                                                         | 全局选项，stdout JSON 供程序处理                                                             |
| --timeout 60s                                                  | 全局超时，默认 130s，单位需写明                                                              |
| --handshake 路径                                               | 指定握手文件，通常无需覆盖；不能把其内容写到日志                                             |
| --help / -h                                                    | 查看本版完整用法，无需提供秘密                                                               |

全局参数放在命令前，如 `qterm-cli --json status`。请求体限 1 MiB，命令限 8 KiB。shell 的远端退出码打印到 stderr；通道建立/关闭成功时 CLI 本身仍可能退出 0，自动化不能把它等同于远端程序成功。Windows 不同步窗口缩放事件。

## 退出码与排查

0 成功、1 用法错误、2 无法连接应用、3 握手缺失/无效、4 未授权、5 业务错误。应用未运行、已锁定或握手失效会直接失败，不会排队等解锁。先确认应用状态与新终端 PATH，再检查错误码；不要手工公开 token 解决鉴权问题。
CLI 的 `open` 返回可供后续命令使用的会话 ID，不保证自动打开一个可见桌面标签。连接时询问密码的主机可能返回等待认证状态；先检查状态，不要把获得 ID 当作已连通。

## 核对依据

[main.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/cmd/qterm/main.go) · [server.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/internal/cliapi/server.go) · [CliToolSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CliToolSettings.vue) · [cli_command_gate.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/internal/app/cli_command_gate.go)

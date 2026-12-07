# tmux 持久会话

## 有什么用

tmux 在远端保存终端会话，使交互程序可以在 SSH 断开后继续运行。它需要远端安装 tmux，与 Qterm 本地分屏是两套布局：Qterm 管理本机窗格，tmux 管理远端窗口与窗格。

## 如何操作

1. 连接 SSH，打开右侧 tmux 面板并刷新列表。
2. 新建命名会话，按需勾选「创建后进入该会话」；不勾选则只在远端创建。已有会话可使用「进入」或「重命名」。
3. 「连接」会把 tmux attach 命令写入当前终端，不会创建脱离当前连接的隐形控制台。
4. 结束查看时使用 tmux 的 detach；再次连接可回到会话。
5. 「结束会话」会结束远端 tmux 会话及其中任务，不是简单脱离。

<DocScreenshot id="tmux-sessions" title="tmux 会话与操作提示" description="显示两个演示会话、连接/新建/结束入口及帮助面板；终端演示进入和脱离会话。" />
## 常用操作

默认前缀为 `Ctrl+B`；界面检测到自定义前缀时以实际值为准。先按前缀，再按后续键，不是所有键一起按。

| 操作            | 默认输入               |
| --------------- | ---------------------- |
| 脱离            | 前缀后 `d`             |
| 新建/前后窗口   | 前缀后 `c` / `n` / `p` |
| 按序号切窗口    | 前缀后 `0–9`           |
| 窗口改名        | 前缀后 `,`             |
| 左右/上下切分   | 前缀后 `%` / `"`       |
| 切换窗格        | 前缀后方向键           |
| 窗格最大化/还原 | 前缀后 `z`             |
| 结束窗格        | 前缀后 `x`，核对提示   |

远端安装缺失时先由管理员配置；Qterm 面板不会让不存在的 tmux 自动可用。

## 核对依据

[TmuxHelp.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/tmux/TmuxHelp.vue) · [TmuxPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/tmux/TmuxPanel.vue)

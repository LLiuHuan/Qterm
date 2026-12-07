# 快捷键与全局唤醒

入口：设置 → 快捷键；全局热键在应用设置的相应区域。`Mod` 在 macOS 是 ⌘，其他平台为 Ctrl。下表为源码默认值；已自定义时以你的界面为准。

| 动作            | 默认键                  | 用途                           |
| --------------- | ----------------------- | ------------------------------ |
| 下一个标签      | Mod+→                   | 切换右侧标签                   |
| 上一个标签      | Mod+←                   | 切换左侧标签                   |
| 关闭标签        | Mod+W                   | 遵从关闭确认                   |
| 按序号切换      | Mod+1…9                 | 定位第 1–9 个标签              |
| 新建窗口        | Mod+N                   | 打开新 Qterm 窗口              |
| 新建本地终端    | Mod+Shift+T             | 在本机执行 Shell               |
| 清空终端        | Mod+Shift+K             | 清空可视缓冲，不执行远端 clear |
| 终端搜索        | Mod+F                   | 搜索当前终端输出               |
| 复制选区        | Mod+Shift+C             | 复制当前窗格选区               |
| 粘贴            | Mod+Shift+V             | 遵从多行粘贴确认               |
| 重新连接        | Mod+Shift+R             | 重建当前连接                   |
| 断开            | Mod+Shift+X             | 断开连接，保留标签             |
| 放大字号        | Mod+=                   | 固定，不可自定义               |
| 缩小字号        | Mod+-                   | 固定，不可自定义               |
| 命令面板        | Mod+K                   | 查主机/会话/设置/动作          |
| 最大化/还原窗格 | Mod+Shift+M             | 再次或 Esc 还原                |
| 移动窗格焦点    | Mod+Alt+方向键 / arrows | 移到方向最近窗格               |
| 关闭窗格        | Mod+Shift+W             | 退出布局，会话保留             |
| 左右分屏        | Mod+Shift+D             | 与邻近会话切分                 |
| 上下分屏        | Mod+Shift+E             | 与邻近会话切分                 |
| 展开/收起侧栏   | Mod+Shift+B             | 不改变连接                     |
| 保存远端文件    | Mod+S                   | 内置编辑器写回服务器           |

<DocScreenshot id="settings-shortcuts" title="快捷键录制、冲突与全局热键" description="显示一个动作正在录制、一个冲突提示和全局唤醒入口；不修改已有常用绑定后忘记恢复。" />

## 录制与冲突

点击动作的快捷键录制按钮，按新组合并完成录制；可恢复单项默认、停用或重新启用。字号增减是与修饰键滚轮共用的固定绑定，不能编辑。序号和方向类动作用修饰键加数字/方向的整组规则。

同组合冲突、浏览器/系统保留组合、终端 Meta 冲突会导致动作停用并提示。优先选择不会被系统截获的组合；当前默认方向绑定如受终端/平台影响，以界面冲突检查为准。修改后在有焦点的终端实际试一次。

## 全局热键

任意应用中唤起 Qterm，默认 `Ctrl+Shift+Space`。录制或清除绑定；注册冲突时恢复原绑定并提示。它由系统注册，和仅窗口内响应的快捷键不同。托盘恢复、全局唤醒和单实例是三个独立行为。

## 核对依据

[shortcutStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/shortcutStore.ts) · [ShortcutsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/ShortcutsSettingsPanel.vue) · [GlobalShortcutSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/GlobalShortcutSettings.vue)

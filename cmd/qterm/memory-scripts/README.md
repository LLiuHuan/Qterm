# Qterm 内存维护脚本

这些文件由 `qterm-cli memory scripts --output <目录>` 从二进制内置资源导出，脚本
只执行一次 `qterm-cli memory collect`，不会安装计划任务、常驻循环、下载程序或枚举
任意进程。导出目录中应放置同平台的 `qterm-cli`；也可以通过脚本参数显式指定 CLI
路径和握手文件路径。

## 使用

Windows：

```powershell
.\windows.ps1 -CliPath "C:\Program Files\Qterm\qterm-cli.exe"
.\windows.cmd -CliPath "C:\Program Files\Qterm\qterm-cli.exe" -HandshakePath "C:\path with spaces\cli.json"
```

macOS：

```sh
./macos.sh --cli "/Applications/Qterm.app/Contents/MacOS/qterm-cli" --handshake "$HOME/Library/Application Support/Qterm/cli.json"
```

Linux：

```sh
./linux.sh --cli "$HOME/.local/bin/qterm-cli" --handshake "$HOME/.config/Qterm/cli.json"
```

不传 `--cli` 时，脚本只查找自身目录下的 `qterm-cli`（Windows 为
`qterm-cli.exe`）；不传 `--handshake` 时由 CLI 按正常数据目录规则读取握手文件。
脚本不会打印或读取 `cli.json` 的内容，也不需要管理员权限、`sudo`、`purge` 或
`drop_caches`。

## 能力边界

应用默认每 30 分钟执行一次整理，脚本无需常驻。启动 Qterm 前设置
`QTERM_MEMORY_MAINTENANCE_INTERVAL=0` 可关闭自动整理；也可设置为 `5m` 到 `24h`
之间的 Go 时长，例如 `1h`。这只影响自动任务，手动 `memory collect` 仍可用。
Windows 的每个 WebView2 目标只有工作集达到 512 MiB 时才整理。
Network 跟踪实验启用时自动整理始终关闭，避免影响对照数据。

请求由正在运行的 Qterm 在进程内执行：所有平台都会尝试归还 Go 空闲堆；只有 Windows
版本对归属核验通过的 WebView2 子进程请求 `EmptyWorkingSet` 工作集整理。Windows
实际权限、回收效果和句柄稳定性仍需真机验证。它不
是内存泄漏修复，也不保证私有提交量下降；整理可能造成短暂停顿，WebView2 的后代
进程仍可能需要重启应用才能彻底回收。应用内置的定时整理与脚本是同一个 API，脚本
本身不会再启动第二个永久定时器。

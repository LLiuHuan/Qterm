# Changelog

## v0.3.0

Published on GitHub: 2026-12-23 (UTC).

- New **default AI context and task planning**: automatically attaches recent terminal output by default (line count configurable or disabled); Agent mode supports an `update_plan` checklist with live progress; type `/` for quick templates (explain an error, resource usage, log errors, port usage) plus snippets and skills.
- **Cross-run approval memory and token usage**: write tools can be remembered ("don't ask again for this tool"); the conversation footer expands to show token usage details (total, input, output, cache read/write and rounds).
- **MCP client and external tools**: stdio and Streamable HTTP (SSE responses) transports, up to 20 MCP servers with add/edit/enable/test/tool discovery; built-in `mcp_list_servers`, `mcp_list_tools` and `mcp_call` tools where every MCP call needs approval and is never remembered; resources and prompts are supported (list/read resources, list/get prompts, graceful degradation when unsupported); the settings page generates Claude Code / JSON `qterm-cli mcp` connection commands (read-only mode optional).
- **Agent image attachments**: up to 10 images per request (kept in memory only, not persisted in history or snapshots); attachment actions are unified into a "+" menu supporting batched file selection, images and context sources.
- **In-conversation search and forking**: search matches rendered conversation text, highlights real keywords and scrolls to the match; messages can be forked after confirmation, with a "back to original" banner and branch badges in history.
- **Local rules and skills**: reads `ai/rules/*.md` and `ai/skills/*.md`; rules are appended to the system prompt while skills appear in the `/` menu; Settings shows directories and content with a copy-path action.
- **Bounded parallel tool calls**: with native tool calling, up to 4 independent read-only tools can run in parallel per turn; writes, commands, `ask_user`, `update_plan` and `final_answer` remain single-step serial.
- **Model-window / token-estimated context budget**: 25% of the model context window by default (128K window → 32K tokens, clamped to 4K–48K tokens), with a per-provider window override; over-budget sources are truncated and can be continued from their offset; files up to 2 MiB and an 8 MiB total in-memory cap.
- **End-to-end encrypted automatic backup and restore**: local folder and WebDAV targets, a recovery key independent of the device key that can take over an existing backup on another device; automatic backups by minute interval, versioned history or latest-only, retention count, backup now, remote / local rollback snapshot lists and verified restore; optional credential backup with the WebDAV password stored locally only; new backup settings page. Also adds an S3-compatible object storage target (AWS SigV4, custom endpoint / region / prefix), backup failure notifications with automatic retry, a read-only restore drill that verifies the latest remote snapshot, and a local anti-rollback guard; the backup settings page exposes the related actions and switches.
- **Settings**: new MCP server management, context-source token budget and continue hints, provider context window field and backup settings entry.

- Improved **context sources dialog**: the budget now shows tokens and the model window, per-item token counts, parts and truncation status, preview length is bounded for long content, and "Continue" loads the next segment.
- Improved **global AI dialog and sidebar styling**: in background-image mode the attachment menu, search bar and composer share the same translucent frosted surface; the search toggle's selected state is visible in both plain and background modes, in the dialog and in the sidebar; the "scroll to bottom" button uses the theme surface (light: white with dark text; dark: black with light text); the toolbar divider is a single physical-pixel hairline in the same color as the dialog border.
- Improved **attachments and sources**: the "+" menu matches the composer width and groups files and context; context source rows have consistent height, and attaching text now clears the input and collapses the field; image messages are left-aligned.
- Improved **search and message actions**: closing the search bar no longer shifts the conversation up or leaves a large blank area at the bottom; search navigation no longer races with auto-scroll-to-bottom; copy and fork actions stay visible after a response finishes rather than appearing on hover.
- The **provider dialog** is wider (760 px) and has a context window field (inferred from the model name when left empty); save validation errors are now shown correctly; the execution channel menu drops redundant hints and disables "run in background" for non-SSH sessions.
- **Markdown typography** for AI replies: headings, table headers and bold text use the UI system font stack at a fixed weight with synthetic bold disabled, preventing smeared CJK strokes and improving readability of long answers and tables.
- **Backup settings page**: recovery key content is centered, the restore confirmation dialog is wider, the backup interval uses minutes and retention uses a snapshot count, backup hints and snapshot actions are streamlined, and fine dividers are preserved in background-image mode.
- Quick-connect no longer shows an empty asset hint when there are no hosts.

- Fixed the stray `-->` in the AI composer, background execution being triggered for non-SSH sessions, and provider validation errors not being displayed.
- Fixed scroll position jumps after closing search, search navigation losing to auto-scroll-to-bottom, and frosted backgrounds, selected states and dividers rendering incorrectly in background-image mode.
- Fixed context sources failing as soon as they exceeded 8 KiB with no way to continue reading.
- Fixed details in backup restore confirmations and recovery-key dialogs, WebDAV auth/transport error messages and rollback messages after a failed restore.

Release notes

- This release collects 30 commits since v0.2.0, focused on AI assistant capabilities and UX (MCP, resources / prompts, rules and skills, image attachments, search / forking, parallel read-only tools, token-based context budgets) and end-to-end encrypted automatic backup and restore.
- Local checks passed: Go build / vet and relevant package tests, frontend type-check and build, release metadata / packaging script tests and dry run.
- Known limits: full on-device regression on installers for all six platforms has not been performed; real Wails / WebKit visuals, real-model runs and remote MCP end-to-end verification remain limited — see the repository development log for details.

Based on the [official v0.3.0 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.3.0).

## v0.2.0

Published on GitHub: 2026-12-17 (UTC).

- New **network connections panel** for SSH sessions: view the host's TCP/UDP connections (protocol, state, local/remote address, process and PID) with protocol filtering (All / TCP / UDP), search and sorting; long addresses such as port mappings show the full value on hover; state and protocol badges distinguish LISTEN, ESTAB and UDP.
- New **active connections for port forwards**: the forwards panel and each rule show the current connection count; a dialog lists source, target, start time and elapsed time per rule (plan A).
- **Configurable web search**: in Settings → Terminal, add, remove, reorder (drag), enable or disable search engines, edit their names and search templates, and upload an icon (PNG / JPEG / WebP / SVG, up to 32 KB) for custom engines.
- **Action link context menu**: right-click URLs, host:port, IPv4 addresses and archive names in the terminal to open links, copy links, copy host and port, copy SSH commands, open in browser and more.
- **Pause input / pause output**: use the context menu or the badges at the bottom-right of the terminal to pause input (keys are not sent) or pause output (only freezes the display; remote output keeps buffering and is written on resume). Both can be active at once.
- **OSC 52 clipboard writes (off by default)**: when enabled in Settings → Terminal, remote programs can write to the system clipboard via OSC 52, up to 100 KB per write; write-only, and read requests are dropped.
- **Shortcut command recording and line-by-line playback**: Record Shortcut Command in the terminal context menu captures only lines submitted with Enter. Saved multi-line shortcuts run line by line, waiting for each command to finish before sending the next (Shell Integration OSC 133/633 completion first, otherwise an output-quiet heuristic; a 20-second per-step timeout aborts the remaining commands).
- **Low-latency mode (off by default)**: lowers only the refresh cadence of line numbers/timestamps, keyword highlights and the command gutter (about 8 times per second); terminal content, SSH output and file transfers are unaffected.
- **Command blocks**: Settings → Terminal → Terminal gutter adds a “Command blocks” mode that shows command input lines with command numbers, status color bars and `#N ✓/✕` labels on the left (requires remote Shell Integration).
- **`qterm-cli mcp`**: a new stdio MCP server for Claude Code, Codex and other MCP clients, exposing nine tools: `status`, `hosts`, `sessions`, `open_session`, `close_session`, `exec`, `sftp_list`, `sftp_read` and `sftp_write`. `--read-only` exposes only read-only tools; `exec` still obeys the command guard.
- **Split title renaming**: double-click split-group tabs and split pane title bars to rename in place; a group name only changes the tab and never writes into a session title, and it shares the “double-click tab” setting with the top tab bar.
- **Reorderable tool rail**: both the top and bottom groups can be reordered by dragging, and the order is persisted; History moves into the top group without a separator.
- README: added Lanzou Cloud and Baidu Cloud download links.
- Scroll containers now use the shared ScrollArea, and code blocks use the thin scrollbar style.
- The toolbar customization dialog has tighter horizontal padding, aligned with its header and footer.
- Shortcut row reset/toggle buttons now use the same 28 px icon buttons as other settings panels, grouped with 8 px spacing.
- Auto-reconnect waits now show the actual backoff seconds (3/6/12/24/48 s) in the terminal on every wait; after five consecutive failures the terminal states that auto-reconnect stopped while keeping the Enter manual reconnect prompt.
- Connection details auto-open only while connecting and auto-dismiss about one second after success; hiding logs only toggles the log area; logs are collapsed by default and “Connection details” in the terminal context menu reopens them at any time; `connections.log` writes a per-connection separator header with the host name (`===== 新连接 <time> <host name> =====`, falling back to “未知主机” when unresolved), and the log hint no longer names the file.
- Remote listen denials now mention common causes (port already in use, such as a Docker port mapping, or forwarding disabled on the server).
- Cleared all frontend eslint warnings and errors.
- Fixed: the top-right close button in connection details did nothing; hiding logs hid the entire dialog.
- Fixed: stale successful steps from the previous attempt appeared on disconnect or auto-reconnect; auto-reconnect waits had no terminal prompt.
- Fixed: the active connections dialog jumped every second and flickered on empty lists.
- Fixed: the web search delete button was squeezed into a narrow strip, and newly uploaded icons did not show.
- Fixed: the protocol filter and terminal status badges rendered opaque blocks on transparent backgrounds, and the TCP protocol badge appeared gray.
- Fixed: the low-latency and “allow remote clipboard writes” switches did not take effect.
- Fixed: shortcut row buttons had inconsistent sizing.

Summarized from the [official v0.2.0 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.2.0).

## v0.1.9

Published on GitHub: 2026-12-11 (UTC).

- Built-in **periodic memory maintenance** (every 30 minutes by default, tied to the app lifecycle): reclaims idle Go heap on every platform, and on Windows also trims the working set of this instance's WebView2 renderer processes once their private working set reaches 512 MiB (no priority changes, no killing processes). Adjust the interval with `QTERM_MEMORY_MAINTENANCE_INTERVAL` (`0` disables, `5m`–`24h`).
- Manual maintenance and sampling: `qterm memory collect` runs one maintenance pass on demand, and `qterm memory scripts --output <dir>` exports the sampling/maintenance scripts for all three platforms without overwriting existing files or installing scheduled tasks.
- WebView2 memory diagnostics (off by default): with `QTERM_WEBVIEW2_DEBUG_PORT` set, sample JS heap, DOM, process PrivateBytes/WorkingSet and MemoryInfra events over a loopback port to track memory growth after long runs.
- Terminal keyword highlights now reuse the registered markers/decorations and only rebuild when matches or colors really change — far fewer idle repaints and allocations (measured: 901 decoration passes in 15 seconds before, 1 after).
- The connection-steps overlay only auto-opens when the current connection attempt never succeeded: disconnects no longer pop it, and silent auto-reconnects do not pop it either (it used to show a card that looked like a successful connection).
- No more unexplained “Operation timed out, please retry.” under the SFTP file list: failures of background requests (directory-follow probe, transfer-list polling) are no longer reported as user-operation failures, and stale errors from a previous session are hidden while disconnected.
- Fixed: Windows memory keeps growing over long runs — added periodic maintenance, fixed the idle self-triggered repaint loop of terminal keyword highlights (continuous allocation), and added the WebView2 diagnostics entry to reproduce and locate it.
- Fixed: the connection-steps overlay popped up after a disconnect showing the previous successful steps.
- Fixed: the overlay covered the terminal during auto-reconnect, making it look like a manual connection.
- Fixed: a ten-second operation failing on the old session landed after reconnect and pasted its timeout onto the new connection.

Summarized from the [official v0.1.9 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.9).

## v0.1.8

Published on GitHub: 2026-12-07 (UTC).

- New “Auto” mode for connection type and backspace mode: on the first connection Qterm tells whether the host is a standard server or a network device (switch / router / firewall), writes the result back to the host and connects with it directly afterwards instead of probing again; set it back to “Auto” to re-detect.
- When the remote terminfo lacks `xterm-256color`, the terminal type falls back to `xterm` / `vt100` and the reason is reported.
- SSH handshake failures now parse all four algorithm categories from the server's KEXINIT, name the missing one and point at the setting; algorithms the library does not implement say so explicitly.
- Missing remote capabilities are no longer silently degraded: missing trzsz and SSH Agent over a jump host both explain themselves.
- Docker container actions show a 14px spinning arc colored by action (start green / stop amber / remove red) in a fixed slot, so rows no longer shift.
- Image removal runs in the background, so large images no longer fail at the 20-second timeout.
- Fixed: a timed-out device probe abandoned the whole detection, so network devices were never classified and every connection wasted 3 seconds without writing anything back.
- Fixed: the session layer never forwarded the device-profile probe, so auto-detection never actually ran.
- Fixed: write-back only overwrites columns still set to “Auto”, so explicit choices survive.
- Fixed: imported legacy asset bundles fall back to “Auto” instead of silently disabling auto-detection.
- Fixed: migration 052 keeps the `sftp_sudo_password_source` default when rebuilding `hosts`.

Summarized from the [official v0.1.8 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.8).

## v0.1.7

Published on GitHub: 2026-12-07 (UTC).

- Per-host whitelists for ciphers and MACs, alongside host key algorithms and key exchanges — all four categories can be tightened or relaxed per device.
- New “Compatible with legacy devices” switch (Settings → Application → Compatibility, on by default) that offers every algorithm implemented by the library, including ones marked deprecated.
- The algorithm editor keeps its menu open after a selection and preserves the search term, so the list keeps filtering while you tick several entries.
- SSH handshake failures now report the algorithms the server actually accepts and point at the per-host setting, instead of only “no common algorithm”.
- `diffie-hellman-group-exchange-sha256` and `diffie-hellman-group16-sha512` are enabled by default, so devices that only support them (Cisco ASA/IOS, Juniper, …) connect out of the box.
- Algorithm whitelists are no longer dropped when saving a host or testing a connection.
- The deprecated-algorithm warning now consistently says “known vulnerabilities”.

Summarized from the [official v0.1.7 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.7).

## v0.1.6

Published on GitHub: 2026-12-07 (UTC).

- Customizable window / terminal / SFTP toolbars (Settings → Appearance → Toolbars), with a one-click reset.
- Connection progress is traced step by step into `logs/connections.log` and shown in the terminal as a hop-by-hop topology with the current stage, elapsed time, an expandable log drawer and a copy-path action.
- Quick connect and the command palette sort hosts by recent use.
- Jump-host status now appears during the pre-flight probe; failures are attributed to the hop that actually failed.
- Connection failures keep the underlying cause and target address; elapsed time freezes on failure.
- Auto-reconnect uses exponential backoff (3s doubling, capped at 60s) and pauses while the progress card is open.
- The progress card is a single full-window modal and stays for one second after connecting.
- Session restore no longer overwrites the archive with intermediate state.
- Telnet compatibility for devices that expect the client to echo; negotiation summary goes to the connection log.
- “Test connection” failures now include the specific reason (also benefits VNC / RDP).
- Windows updater relaunches via the new version's own path; a failed relaunch keeps the window and asks the user to open it manually.

Summarized from the [official v0.1.6 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.6).

## v0.1.5

Published on GitHub: 2026-12-04 (UTC).

- Fixes a session-close deadlock that could freeze tabs, new connections and app exit.
- Windows self-update now relaunches through the app's own helper instead of a shell.
- Update downloads retry three times and expose a retry button on failure.
- SFTP sudo elevation detects authentication with `sudo -n -v` and reports failures by category.
- A goroutine snapshot is written when a session close exceeds its budget.

Summarized from the [official v0.1.5 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.5).

## v0.1.4

Published on GitHub: 2026-12-03 (UTC).

- Windows-only fix: after installing an update, wait for the old process and the single-instance lock before relaunching, so the version no longer rolls back.

Summarized from the [official v0.1.4 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.4).

## v0.1.3

Published on GitHub: 2026-12-03 (UTC).

- Portable data-root detection: a missing `portable` marker is recovered by probing a `Qterm` data folder next to the app instead of silently starting with an empty library.
- `portable` markers inside `/Applications`, `Program Files` and `/opt` are ignored and removed.

Summarized from the [official v0.1.3 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.3).

## v0.1.2

Published on GitHub: 2026-12-03 (UTC).

- Docker log snapshot dialog (time filter, line count, timestamps, follow, download), disk usage cleanup, pause/resume/rename, Compose image updates.
- Optional per-host SFTP sudo elevation; failed connections include a redacted underlying cause.
- Selection gesture hints when a full-screen program captures the mouse.
- Many Docker, SFTP, migration and portable-update fixes.

Summarized from the [official v0.1.2 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.1.2).

## v0.0.16

Published on GitHub: 2026-11-27 (UTC).

- Refines throttling for Ctrl/Cmd + wheel font scaling.
- Fits the terminal once after sidebar transitions, reducing repeated layout work.
- Uses container queries to improve keyword-highlighting settings in narrow windows.

Summarized from the [official v0.0.16 release notes](https://github.com/LLiuHuan/Qterm/releases/tag/v0.0.16). This is an app release, not the website build version.

[Full release history](https://github.com/LLiuHuan/Qterm/releases), or select a version in [Downloads](./download) to read its original notes.

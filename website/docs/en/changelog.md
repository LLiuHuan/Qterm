# Changelog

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

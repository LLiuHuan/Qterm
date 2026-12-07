# Terminal settings

Open Settings → Terminal. Check typography in preview before adjusting interaction, history and translation.

> This manual builds on the public v0.0.16 source, with operations reviewed against the local native Qterm 0.1.1 app and the supplied current source. The capture version is not a claim about the latest public release. Controls vary by version, protocol and OS.

## Typography and rendering

| Setting          | Purpose / effect                                                               | Operation                                                              |
| ---------------- | ------------------------------------------------------------------------------ | ---------------------------------------------------------------------- |
| Font size        | Terminal font size 10–20px recalculates rows/columns; independent of UI scale. | Enter a number or use step controls within its limits.                 |
| Font weight      | Choose weight 100–900 and check monospace alignment in preview.                | Open the selector and choose the intended value.                       |
| Line height      | Line-height factor 1–2; larger spacing reduces visible lines.                  | Enter a number or use step controls within its limits.                 |
| Rendering engine | Prefer WebGL and fall back to DOM automatically when it is unavailable.        | Open the selector and choose the intended value.                       |
| Preview          | Inspect text with the actual terminal font stack.                              | Check sample alignment; the preview itself is not an editable setting. |

## Connection, input and readouts

| Setting                                    | Purpose / effect                                                                                                                                                                               | Operation                                                            |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| After an unexpected disconnect             | Choose whether to reconnect the session or close the tab when the connection or process ends unexpectedly.                                                                                     | Open the selector and choose the intended value.                     |
| Auto reconnect                             | Reconnect automatically 3 seconds after the connection drops or the process exits abnormally.                                                                                                  | Toggle on/off; check prerequisites if disabled.                      |
| Right-click behavior                       | Choose what happens when you right-click in a terminal.                                                                                                                                        | Open the selector and choose the intended value.                     |
| ⌘ / Ctrl + right-click behavior            | Choose none, paste or menu while holding the modifier displayed by your platform.                                                                                                              | Open the selector and choose the intended value.                     |
| Copy on select                             | Automatically copy selected text to the system clipboard.                                                                                                                                      | Toggle on/off; check prerequisites if disabled.                      |
| Copy feedback                              | Show a notification when copying succeeds or fails.                                                                                                                                            | Toggle on/off; check prerequisites if disabled.                      |
| Show network latency                       | Show the current latency in the upper-right corner of connected SSH terminals.                                                                                                                 | Toggle on/off; check prerequisites if disabled.                      |
| Show metrics at the bottom of the terminal | Show CPU, memory, system load, root usage, and network rate at the bottom of supported SSH terminals.                                                                                          | Toggle on/off; check prerequisites if disabled.                      |
| Use mini curves for metrics                | Show usage as mini curves while keeping capacity and network rates as text. Hover for usage values.                                                                                            | Toggle on/off; check prerequisites if disabled.                      |
| Terminal gutter                            | Show output line numbers in a gutter on the left of the terminal. Wrapped continuation rows and empty rows below the cursor are not numbered. Enabling this uses one column of terminal width. | Toggle on/off; check prerequisites if disabled.                      |
| Show timestamps                            | Show when each logical line first produced content. When off, the full time is only shown on hover.                                                                                            | Toggle on/off; check prerequisites if disabled.                      |
| Timestamp format                           | Use date/time tokens such as YYYY/MM/DD/HH/mm/ss/SSS or presets; display only.                                                                                                                 | Edit the field/control and use its Save/Apply action where provided. |
| Batch commands in split panes              | Show an input bar at the bottom of split panes and send the same command to every terminal.                                                                                                    | Toggle on/off; check prerequisites if disabled.                      |
| Scrollback lines                           | Number of history lines kept for each terminal (500–100000)                                                                                                                                    | Enter a number or use step controls within its limits.               |
| Confirm before pasting multiple lines      | Show a confirmation dialog when the pasted text contains line breaks, so several commands are not sent at once.                                                                                | Toggle on/off; check prerequisites if disabled.                      |
| Confirm before closing tabs                | Ask for confirmation before closing one or more sessions.                                                                                                                                      | Toggle on/off; check prerequisites if disabled.                      |

## History, cursor and tabs

| Setting                          | Purpose / effect                                                                                                                                                                                                | Operation                                                            |
| -------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Record command history           | Save commands run in Qterm locally, grouped by host, for review and reuse from the command history panel. Password input such as sudo is not recorded.                                                          | Toggle on/off; check prerequisites if disabled.                      |
| Command completion               | Suggest commands from this host’s history while you type.                                                                                                                                                       | Toggle on/off; check prerequisites if disabled.                      |
| Minimum history length           | Commands shorter than this are not saved.                                                                                                                                                                       | Enter a number or use step controls within its limits.               |
| Maximum history length           | Commands longer than this are not saved.                                                                                                                                                                        | Enter a number or use step controls within its limits.               |
| Word separators                  | Characters treated as word boundaries on double-click; leave empty if needed.                                                                                                                                   | Edit the field/control and use its Save/Apply action where provided. |
| Use the macOS Option key as Meta | Use the macOS Option key as Meta. When enabled, Option key combinations on macOS are treated as Meta, for example Option + F. Option + ← / → always moves the cursor by word; no effect on non-macOS platforms. | Toggle on/off; check prerequisites if disabled.                      |
| Cursor blink                     | Keep the cursor blinking to show the current input position.                                                                                                                                                    | Toggle on/off; check prerequisites if disabled.                      |
| Cursor style                     | Choose block, underline, or bar.                                                                                                                                                                                | Open the selector and choose the intended value.                     |
| Show tab numbers                 | Prefix session tab titles with a number, for example “1 · dev-box”.                                                                                                                                             | Toggle on/off; check prerequisites if disabled.                      |
| Double-click a tab               | Action performed when a session tab is double-clicked; duplicating only applies to SSH and local terminal tabs.                                                                                                 | Open the selector and choose the intended value.                     |

## Translation

| Setting                 | Purpose / effect                                                                            | Operation                                                            |
| ----------------------- | ------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Right-click translation | Translate the selected text from the terminal context menu; the result appears in a dialog. | Toggle on/off; check prerequisites if disabled.                      |
| Target language         | Choose the target language; selected text is sent to the chosen translation service.        | Open the selector and choose the intended value.                     |
| Endpoint                | Base URL of your LibreTranslate instance, e.g. http://127.0.0.1:5000                        | Edit the field/control and use its Save/Apply action where provided. |

<DocScreenshot id="settings-terminal" title="Terminal typography, input and translation" description="Capture font preview, input protection, history and translation sections; keep provider secrets hidden." />

## Fonts and local Shell

Search/re-detect local fonts. Use monospace fonts for aligned columns; missing fonts fall back. The preview shows the effective stack. Changes affect open terminals and recalculate dimensions; UI scaling is separate.

Local Shell takes a path or PATH command without extra arguments. Choose/type a directory; blank defaults to home. Invalid Shell/directory falls back with a notice. These settings affect newly opened local sessions only.

## Translation services and credentials

Enable right-click translation, choose language/provider, select terminal text and invoke the action. Text is sent to that service.

| Provider         | Configuration                                                                                    |
| ---------------- | ------------------------------------------------------------------------------------------------ |
| Google/Microsoft | Current implementation needs no user key; network/service availability still applies             |
| DeepL            | Save the provider API Key                                                                        |
| Baidu/Youdao     | Enter App ID and App Key                                                                         |
| Alibaba Cloud    | Enter AccessKey ID and AccessKey Secret                                                          |
| LibreTranslate   | Enter base URL; keyless self-hosted services need no key, authenticated ones require credentials |

Save, inspect configured state or clear credentials. Leaving an existing key blank preserves it. Credentials use local encrypted storage rather than ordinary UI preferences. A model-service key is not a translation-service key.

## Readouts and input boundaries

Timestamps mark a logical line's first appearance, not the server log timestamp. Unreliable command boundaries hide markers; approximate Enter markers do not prove completion. WebGL can fall back to DOM. Reconnect creates a connection without restoring every interactive program; use tmux where appropriate.

Split batch commands target all current panes; cross-tab selectable workflows are documented in [Batch](./batch). History lengths range 0–4096; keep minimum ≤ maximum. Scrollback 500–100000 is per-terminal memory, not recording retention.

## Source reference

[TerminalSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/TerminalSettingsPanel.vue) · [TranslationCredentials.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/TranslationCredentials.vue) · [settingsStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/settingsStore.ts)

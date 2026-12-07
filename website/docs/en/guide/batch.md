# Synchronized input and batch sending

## Difference

Synchronized input broadcasts live input from a source terminal to selected terminals. Batch sending writes prepared text with a chosen mode, repeat count and interval. Neither aggregates remote command exit results: successful delivery only means writing to the terminal channel.

## Start synchronization

1. Connect at least two ready terminals.
2. Open the sync target picker from terminal controls. The current terminal joins automatically as input source.
3. Search by session, account or address and select only intended targets. Review every member before using Select all; extra filters may vary by version.
4. Select targets, start, and verify source and member count.
5. Test harmless input and inspect every terminal before continuing.

Pause suspends broadcasting; Resume restarts it; End dissolves the group. Editing members pauses input temporarily: cancel restores the old state, apply resumes according to that state. Fewer than two members ends synchronization. Check targets again when one enters an interactive program or password prompt.

<DocScreenshot id="sync-batch" title="Sync targets and batch sending" description="Show the sync picker with source/targets, then the batch panel with text, send mode, repeat count, interval and log." />
## Batch fields

| Setting           | Purpose and operation                                                        |
| ----------------- | ---------------------------------------------------------------------------- |
| Content           | Prepared text, including multiple lines; do not include passwords            |
| Raw               | Send unchanged, without adding Enter                                         |
| Send with Enter   | Append CR each round; check the warning for text already ending in a newline |
| Line by line      | Append returns per line; this does not wait for remote command completion    |
| Repeat / interval | Number of rounds and milliseconds between rounds; test once first            |
| Targets           | Explicitly select destinations and separate test/production                  |
| Clear after send  | Clear the editor after sending if useful                                     |
| Log               | Inspect written rounds, failed destinations and partial failures             |

Stop cancels future sends and cannot undo delivered text. If a target belongs to synchronization, pause sync and send, or cancel to avoid duplicate input. Check actual results on each host afterward.

[Paste protection](./settings-terminal) · [Snippets](./commands)

## Source reference

[en-US.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/locales/terminal-control/en-US.ts) · [SyncTargetPicker.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/terminal-control/components/SyncTargetPicker.vue)

# Snippets, command history and completion

## Create a snippet

In Settings → Snippets, enter a searchable name, command/script/code content and organizational group. Icon/color identify it; pinning places common items first.

Check execution mode: Execute now sends text plus Enter; Append to input only fills the command line. Use append first when checking destinations and paths.

## Association scope

Asset groups and host associations are stored independently. Selecting an asset group does not automatically tick hosts; selecting a group inside the host tree selects its current descendants. With neither association, the snippet is global. A snippet's organizational group does not define its host scope.

## Use and organize

Search the right panel, verify the host and execution mode, then select. Settings supports copy/edit/delete and creating/renaming groups. Removing an organizational group moves snippets to Ungrouped; deleting a snippet is irreversible.

The split-workspace snippet picker may send immediately to all split terminals, as its UI warns. Do not confuse it with a current-input-only entry point.

<DocScreenshot id="snippets-history" title="Snippet editor and command history" description="Show name/content/mode/group/host associations/pinning with harmless sample commands such as pwd and no real command arguments, including Local/Remote history tabs." />
## Command history

Enable recording in Terminal settings. Commands are saved locally per host and available in the history tool. Minimum/maximum lengths control admission; completion uses that host's history.

Disabling recording stops new entries, not automatic deletion of old ones. Non-echoed passwords are excluded from normal command capture, but tokens typed in command arguments can still enter history, recordings or server logs.

[History settings](./settings-terminal) · [Sync and batch](./batch) · [Recordings](./recording)

## Source reference

[SnippetsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/SnippetsSettingsPanel.vue) · [TerminalSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/TerminalSettingsPanel.vue)

## Local records versus remote history

The command-history tool has Local and Remote sources:

| Source | Origin                                            | Operation                                                                             |
| ------ | ------------------------------------------------- | ------------------------------------------------------------------------------------- |
| Local  | Commands Qterm stores per host                    | Search/copy/reuse; delete an entry or clear the current scope after checking the host |
| Remote | Current SSH user's bash, zsh or fish history file | Select Remote, refresh/search, copy or save as a snippet                              |

Remote reads server files; it does not merge everything into local records or clear server history. Commands from other clients may appear. Commands the Shell has not flushed to disk may be absent. Follow missing-file, unknown-home, permission and truncation messages.

Executing a remote-history single line writes it to the **active terminal**. Check stale paths, environments and tokens first. Multiline commands cannot execute with one click: copy, inspect and paste manually. Clearing local history does not delete remote Shell history files.

Reference: [RemoteHistoryPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/history/RemoteHistoryPanel.vue), [ToolPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/workspace/ToolPanel.vue).

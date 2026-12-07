# Tabs, splits and workspace

## Tabs

Opening an asset creates a session tab. Reorder tabs by dragging; rename or lock using the tab menu. Locking reduces accidental closure, but does not turn a process into a daemon. Double-click can rename or duplicate; duplication applies to SSH and local terminals only.

Disconnect retains the tab. Reconnect establishes a new connection. Closing follows your confirmation preference. Whether a remote process survives depends on the process/session; use tmux for persistence.

## Create and resize splits

1. Open a usable terminal and use a menu/shortcut to split right or down.
2. Choose an asset in the split asset picker and complete authentication. The new session joins a grouped split tab; the same test host can be opened as another independent session.
3. Click the intended pane before typing.
4. Drag the divider to adjust its ratio. Maximize a pane temporarily; restore it or press Esc.
5. Return to single pane changes layout. The pane close button closes its session through the session-close flow. Closing a split group closes its member sessions; use the layout action when you only want a different arrangement.

<DocScreenshot id="workspace-splits" title="Tabs, splits and pane focus" description="Open two test sessions, show horizontal/vertical splits, mark focused pane and resize handle, and include the tab context menu." />
## Detach and reattach

Session/window actions allow moving a session into another window and bringing it back, useful across displays. Creating a new window, detaching a session and splitting panes are distinct actions. Check the host/session in each window before typing.

## Search and command palette

Terminal search searches the current output, not remote files. Inspect context around matches. The command palette searches sessions, assets, settings and actions; default `Mod+K`. Hiding the sidebar does not change connectivity.

## Panel sizing and interaction

Drag asset/tool boundaries to change width. Theme, terminal font and UI scale have separate preferences. Copy, paste, multiline confirmation and right-click follow terminal settings. [Synchronized input](./batch) may write into multiple targets; check its status first.

[All shortcuts](./settings-shortcuts) · [Terminal settings](./settings-terminal)

## Terminal context menu

Right-click behavior follows terminal settings. If configured to paste directly, use terminal controls or change the right-click preference to access the menu.

| Action                         | Purpose and consequence                                                                                                                       |
| ------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Copy / Copy IP                 | Copy selection or connection address; review private information before sharing                                                               |
| Paste / Paste selection        | Write to the active terminal, respecting multiline confirmation; text may execute remotely                                                    |
| Pause / resume output          | Freeze display only: keystrokes still reach and execute remotely. Output is buffered and flushed on resume; this does not pause a remote task |
| Clear / search                 | Clear the display or find existing output, without deleting remote files or stopping processes                                                |
| Send recent output to AI       | Review selected context and provider before transmitting business data                                                                        |
| Sync / batch / split           | Open the respective picker and check every target and input focus                                                                             |
| Start / pause / stop recording | Control manual segments; see [Recordings](./recording)                                                                                        |
| Reconnect / disconnect         | Change connectivity, independently of remote process management                                                                               |

## Source reference

[useSplitWorkspace.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/sessions/useSplitWorkspace.ts) · [shortcutStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/shortcutStore.ts) · [README.md](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/README.md)

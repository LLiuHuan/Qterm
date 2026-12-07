# Persistent tmux sessions

## Purpose

tmux preserves terminal sessions on the remote host so programs can survive SSH disconnection. It must be installed remotely. Qterm splits organize local panes; tmux windows/panes are remote and independent.

## Operation

1. Connect SSH, open tmux and refresh.
2. Create a named session. Enable Enter after creation to attach immediately; otherwise it is only created remotely. Existing rows provide Enter and Rename actions.
3. Attach writes a tmux attach command into the active terminal.
4. Detach when finished viewing; attach later to return.
5. Terminate ends the remote tmux session and its tasks, not just the viewer.

<DocScreenshot id="tmux-sessions" title="tmux sessions and help" description="Show two demo sessions, attach/create/terminate actions and help; demonstrate attaching and detaching in the terminal." />
## Common keys

Default prefix is `Ctrl+B`; use a detected custom prefix when shown. Press prefix first, then the next key.

| Action                      | Default sequence                      |
| --------------------------- | ------------------------------------- |
| Detach                      | Prefix, `d`                           |
| New/next/previous window    | Prefix, `c` / `n` / `p`               |
| Window by index             | Prefix, `0–9`                         |
| Rename window               | Prefix, `,`                           |
| Split left-right/top-bottom | Prefix, `%` / `"`                     |
| Move pane focus             | Prefix, arrow                         |
| Maximize/restore pane       | Prefix, `z`                           |
| End pane                    | Prefix, `x`, then review confirmation |

If tmux is missing, arrange installation with the administrator; the panel does not make it automatically available.

## Source reference

[TmuxHelp.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/tmux/TmuxHelp.vue) · [TmuxPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/tmux/TmuxPanel.vue)

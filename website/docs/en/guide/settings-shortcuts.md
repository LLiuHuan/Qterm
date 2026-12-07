# Shortcuts and global summon

Open Settings → Shortcuts; global summon is in Application settings. `Mod` means ⌘ on macOS and Ctrl elsewhere. These are source defaults; your saved bindings take precedence.

| Action                | Default                 | Purpose                                   |
| --------------------- | ----------------------- | ----------------------------------------- |
| Next tab              | Mod+→                   | Activate the next tab                     |
| Previous tab          | Mod+←                   | Activate the previous tab                 |
| Close tab             | Mod+W                   | Respect close confirmation                |
| Switch by number      | Mod+1…9                 | Select tabs 1–9                           |
| New window            | Mod+N                   | Open a Qterm window                       |
| New local terminal    | Mod+Shift+T             | Open a local Shell                        |
| Clear terminal        | Mod+Shift+K             | Clear display buffer without remote clear |
| Terminal search       | Mod+F                   | Search active output                      |
| Copy selection        | Mod+Shift+C             | Copy focused-pane selection               |
| Paste                 | Mod+Shift+V             | Respect multiline confirmation            |
| Reconnect             | Mod+Shift+R             | Re-establish connection                   |
| Disconnect            | Mod+Shift+X             | Disconnect while retaining tab            |
| Increase font         | Mod+=                   | Fixed binding                             |
| Decrease font         | Mod+-                   | Fixed binding                             |
| Command palette       | Mod+K                   | Search assets/sessions/settings/actions   |
| Maximize/restore pane | Mod+Shift+M             | Repeat or Esc to restore                  |
| Move pane focus       | Mod+Alt+方向键 / arrows | Focus nearest pane in direction           |
| Close pane            | Mod+Shift+W             | Remove pane, retain session               |
| Split right           | Mod+Shift+D             | Split with another session                |
| Split down            | Mod+Shift+E             | Split with another session                |
| Toggle sidebar        | Mod+Shift+B             | Does not disconnect                       |
| Save remote file      | Mod+S                   | Write built-in editor changes remotely    |

<DocScreenshot id="settings-shortcuts" title="Shortcut capture, conflicts and global hotkey" description="Show shortcut capture, a conflict notice and global summon. Restore any existing bindings changed for the capture." />

## Capture and conflicts

Click capture, press the new combination and finish. Reset an individual default, disable or re-enable it. Font-size controls are fixed and share behavior with modifier-wheel. Number/direction actions represent a modifier plus the whole digit/arrow family.

Duplicate, system/browser-reserved and terminal Meta conflicts disable the affected action with a message. Choose combinations the platform can deliver. Test the saved binding in a focused terminal.

## Global hotkey

Default `Ctrl+Shift+Space` brings Qterm forward from another app. Capture or clear it; failed OS registration restores the previous binding. Unlike app shortcuts this is system-registered. Tray restore, global summon and single-instance behavior are independent.

## Source reference

[shortcutStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/shortcutStore.ts) · [ShortcutsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/ShortcutsSettingsPanel.vue) · [GlobalShortcutSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/GlobalShortcutSettings.vue)

# Application settings

Open Settings → Application for local window, history, file, X11 and data behavior.

> This manual builds on the public v0.0.16 source, with operations reviewed against the local native Qterm 0.1.1 app and the supplied current source. The capture version is not a claim about the latest public release. Controls vary by version, protocol and OS.

## Language and windows

| Setting                              | Purpose / effect                                                                                                                          | Operation                                        |
| ------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ |
| Interface language                   | Select one of seven UI languages; independent of the website locale.                                                                      | Open the selector and choose the intended value. |
| Confirm before quitting              | Ask before quitting with sessions, transfers or forwards; hiding to tray is not quitting.                                                 | Toggle on/off; check prerequisites if disabled.  |
| Open the dialog in a separate window | When on, settings opens in its own window; when off, it opens as a dialog inside the main window.                                         | Toggle on/off; check prerequisites if disabled.  |
| Restore sessions on startup          | Reopen the sessions that were open last time by reconnecting to the same hosts (temporary connections and local shells are not restored). | Toggle on/off; check prerequisites if disabled.  |
| Minimize to tray on close            | Closing the main window keeps Qterm running in the menu bar tray; click the tray icon to restore it.                                      | Toggle on/off; check prerequisites if disabled.  |
| Single instance                      | Bring the existing window forward on launch; disabled permits processes sharing data. Restart after changing.                             | Toggle on/off; check prerequisites if disabled.  |
| Remember window size                 | Restore the last window size and maximized state at next launch.                                                                          | Toggle on/off; check prerequisites if disabled.  |
| Remember window position             | Restore the window position on screen at next launch.                                                                                     | Toggle on/off; check prerequisites if disabled.  |

## History and recording

| Setting                           | Purpose / effect                                                                                    | Operation                                                            |
| --------------------------------- | --------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Unarchived record limit           | Keep 20–10000 unarchived records; excess is removed, archives exempt. Enter a value and Apply.      | Enter a number or use step controls within its limits.               |
| Automatically record all sessions | Full-session recordings and manual segments are stored separately.                                  | Toggle on/off; check prerequisites if disabled.                      |
| Session recording directory       | New session recordings are saved to this directory; leave empty to use the app's default directory. | Edit the field/control and use its Save/Apply action where provided. |

## SFTP

| Setting                                   | Purpose / effect                                                                                                                  | Operation                                                            |
| ----------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Directory following mode                  | Session integration avoids remote-file changes; remote configuration reads/updates Shell files; disabled does neither.            | Open the selector and choose the intended value.                     |
| Detect remote configuration automatically | Automatically detect the shell configuration in “Remote configuration” mode; “Session-integrated” mode skips remote probing.      | Toggle on/off; check prerequisites if disabled.                      |
| Show hidden files                         | Show dotfiles in SFTP file lists by default.                                                                                      | Toggle on/off; check prerequisites if disabled.                      |
| Simultaneous transfer limit               | Number of uploads and downloads that may run at once; extra tasks wait in the queue.                                              | Enter a number or use step controls within its limits.               |
| Dragged-folder upload mode                | Normal preserves a per-file tree; archive helps many small files and falls back without remote tar.                               | Open the selector and choose the intended value.                     |
| Default local directory                   | Optional. The local file panel starts in this directory when you open the SFTP workspace; leave empty to use your home directory. | Edit the field/control and use its Save/Apply action where provided. |
| Local editor                              | Used to edit remote SFTP files. Saving in the local editor syncs the change back to the server automatically.                     | Edit the field/control and use its Save/Apply action where provided. |

## X11 forwarding

| Setting               | Purpose / effect                                                                                                                                     | Operation                                                            |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Local display address | Leave empty to use the system default; change it only when the X server uses another display.                                                        | Edit the field/control and use its Save/Apply action where provided. |
| xauth program path    | Leave empty to use /opt/X11/bin/xauth on macOS and xauth from PATH elsewhere.                                                                        | Edit the field/control and use its Save/Apply action where provided. |
| Xauthority file       | Leave empty to let xauth read XAUTHORITY or the default authority file. The file must contain the MIT-MAGIC-COOKIE-1 authorization for that display. | Edit the field/control and use its Save/Apply action where provided. |

<DocScreenshot id="settings-application" title="Application: windows, SFTP and X11" description="Capture language/windows, history/recording, SFTP and X11 sections with headers and states; redact private paths." />

## Additional actions and limits

- Choose/open/reset recording directory; only new recordings change location. Apply the history limit explicitly; lowering it removes excess unarchived entries.
- SFTP concurrency is 1–16. Remote-configuration following may modify remote files; choose session integration for temporary hooks. External-editor saves synchronize remotely.
- X11 needs a local X Server/xauth, remote SSH support and host-level enablement. Detect checks local display/authorization; blank uses automatic values. X11 failure need not prevent terminal login. Host settings choose trusted/untrusted forwarding.
- See [Shortcuts](./settings-shortcuts) for global summon and [CLI](./cli) for installation/command gates.
- See [Data and recovery](./data) for vault keys and recovery packages.

## Initial review

Check close-to-tray, session restoration and automatic recording, then choose SFTP directories. Local window preferences do not require editing host assets.

## Source reference

[ApplicationSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/ApplicationSettingsPanel.vue) · [settingsStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/settingsStore.ts)

## Application lock

[Every app-lock, idle, recovery, passphrase and Touch ID control](./app-lock). Application lock is independent of vault encryption.

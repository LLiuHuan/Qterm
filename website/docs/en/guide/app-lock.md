# Application lock and idle locking

Open Settings → Application → App lock to protect access to the Qterm interface while away. **App lock, vault protection and remote login passwords are separate.** Locking does not re-encrypt every local file or stop every remote task.

## Every setting and action

| Control                  | Purpose                                      | Operation                                                             |
| ------------------------ | -------------------------------------------- | --------------------------------------------------------------------- |
| Enable                   | Require a passphrase when reopening          | Enter/confirm at least four characters and submit                     |
| Recovery question/answer | Reset a forgotten app-lock passphrase        | Optional, but supply both; avoid publicly discoverable answers        |
| Auto-lock                | Lock after inactivity                        | Set 0–1440 minutes; 0 means startup-only, without idle locking        |
| Lock now                 | Immediately show lock screen                 | Save edits first; executed remote effects remain                      |
| Change passphrase        | Update interface protection                  | Verify current passphrase and confirm the new one                     |
| Disable                  | Remove this interface gate                   | Confirm current passphrase; vault encryption is unaffected            |
| Touch ID                 | Use system fingerprint on supported hardware | Enable when available; click the fingerprint button after locking     |
| Forgot passphrase        | Recover with the configured question         | Enter answer/new passphrase; unavailable without prior recovery setup |

<DocScreenshot id="app-lock" title="App lock settings and screen" description="Show enablement, idle lock, conditional Touch ID and lock screen; hide passwords, recovery answers and real accounts." />

## Unlock problems

Distinguish the app-lock passphrase from vault master password/data key. Cancelled, timed-out or unavailable Touch ID falls back to passphrase entry. Do not reinitialize the vault to fix app lock. CLI also fails while the app is locked; unlock through the desktop first.

## Source reference

[AppLockSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/applock/AppLockSettings.vue) · [AppLockScreen.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/applock/AppLockScreen.vue)

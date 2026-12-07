# Local data, vault and migration

## Keep three things distinct

| Item             | Purpose                                                          | Does not replace                                               |
| ---------------- | ---------------------------------------------------------------- | -------------------------------------------------------------- |
| Resource backup  | Hosts, groups, snippets, credentials and other bundled resources | All UI preferences, recording files or every integration token |
| Recovery package | Encrypted copy of the data key, restoring decryption capability  | A full host database backup                                    |
| Recording export | Terminal recording for review                                    | Connection configuration or vault backup                       |

Hosts/groups/history use local SQLite; secrets use the vault. System-random-key and custom-encryption-key modes differ. Master password, encryption key and recovery-package password are distinct. Follow the current mode shown in the app.

## Local encryption: visible actions and states

Open Settings → Application → Local data encryption. System-generated-key mode does not require a separate vault master password. App lock is configured separately; compatibility APIs are not necessarily visible settings.

| Action / state                     | Purpose and operation                                                                                                                                 |
| ---------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| System-generated key               | Installed mode uses the system keychain; portable mode uses a key file in its data directory, as stated by its notice                                 |
| Set / change custom encryption key | Available while unlocked; provide the current key when requested, then the new key and confirmation; do not quit during saving                        |
| Unlock data                        | Shown for a locked custom key; provide that data key, not the remote password or app-lock passcode                                                    |
| Export recovery package            | Available while unlocked when supported; choose a file and a separate package password, stored separately                                             |
| Import recovery package            | Supply the matching package/password to restore the data key; this does not import host assets                                                        |
| Reinitialize                       | Offered only in locked, recovery-required or error states; old encrypted credentials may become unrecoverable, so review the version-specific warning |

Do not assume AI or integration tokens migrate or re-encrypt with these resource keys. Recheck authorization on the destination device.

<DocScreenshot id="backup-recovery" title="Resource backup, import preview and recovery" description="Show asset-bundle password/confirmation form, third-party import preview and recovery form separately; redact passwords, keys, real assets and personal paths." />
## Export resources

Open Settings → About → Import/export and export an asset bundle. Enter/confirm an independent password (8–4096 characters), then save. Import re-encrypts it with the target device key; this version does not offer arbitrary per-field export selection. Record the version and test recovery in an isolated environment. Never post backups publicly.

## Import another client

Available entry points include OpenSSH config, PuTTY, Xshell, Termius, SecureCRT, MobaXterm, WindTerm, FinalShell, Electerm and JSON sessions. Select source → scan/pick file → provide source password if required → inspect preview/warnings → select items → import.

Protocol, credentials, proxy and advanced-option coverage varies. Verify each imported asset and jump reference before connecting. Do not assume complete migration or automatically connect all imported hosts.

## Import Qterm backup and upgrade

Select a Qterm `.qtrb` bundle (up to 64 MiB), verify its password and confirm. **Import replaces current hosts, groups, snippets and credentials rather than merging same-name items.** Session history, recordings, command history and UI settings remain. Export current assets separately before replacing them. Back up before upgrading, quit and replace the program. Application binaries and user data are separate; removing data directories is not a routine upgrade fix.

[Recordings and history](./recording) · [Troubleshooting](./troubleshooting)

## Portable mode and data directory (current 0.1.1 UI)

Portable mode keeps application data beside the program. Confirm that your installed version and package provide this feature; this is not a promise that every older archive supports it.

1. Preserve the package filenames and `portable` marker. On macOS put the marker beside `Qterm.app`, outside the signed bundle.
2. Check the actual data directory after launch. By default it is `Qterm/` beside the program, containing hosts, settings, logs and the CLI handshake.
3. Override it with `qterm --data-dir <path>` or `QTERM_DATA_DIR`. Priority is command argument, environment variable, portable marker, then system default.
4. Quit before moving the entire data directory, retaining `security/local-data.key`. Anyone obtaining the complete portable directory may decrypt its credentials, so protect the disk and backups.
5. Quit before manually replacing program files, preserving the data folder. Portable mode does not automatically install updates; deleting or overwriting data is not an upgrade step.

Separate data directories isolate instances. Some macOS/Linux WebView local state remains managed by the OS and may not migrate. On a case-insensitive macOS disk, an executable called `qterm` can conflict with the data folder `Qterm/`; preserve package names or choose another explicit data directory.

## Source reference

[LocalDataEncryptionSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/LocalDataEncryptionSettings.vue) · [AssetTransferPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/AssetTransferPanel.vue) · [ImportConfigDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/ImportConfigDialog.vue) · [README.md](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/README.md)

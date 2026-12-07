# Hosts and assets

> This manual builds on the public v0.0.16 source, with operations reviewed against the local native Qterm 0.1.1 app and the supplied current source. The capture version is not a claim about the latest public release. Controls vary by version, protocol and OS.

## Create and manage

1. Create nested groups by project, role or environment.
2. Add a host to the appropriate group and save the fields below.
3. Search/filter by tags and open the asset to connect.
4. Check the selected asset before editing; review jump-host dependencies before deleting.

The sidebar tree provides persistent navigation. The full asset library uses breadcrumbs and group/host cards; select it in [Appearance](./settings-appearance). Collapsing navigation does not disconnect sessions.

## Basic fields

| Field                     | Purpose                                                                | Operation                                                                           |
| ------------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Name / group              | Identify and organize the asset; renaming does not change its address. | Enter a clear name and choose a group; nest groups by project or environment.       |
| Protocol / address / port | Choose the connection implementation.                                  | Select protocol first, then address and service port; serial uses a device path.    |
| Username / authentication | Select the remote identity.                                            | Choose manual entry, prompt on connect or a saved compatible credential.            |
| Icon / color tag          | Distinguish assets without changing connectivity.                      | Choose an icon/color or allow system detection after connecting.                    |
| Tags                      | Classify and search across groups.                                     | Up to 12 tags, 24 characters each; duplicates are merged.                           |
| Notes                     | Record environment and operating instructions.                         | Add purpose and contacts; notes are sent to AI when that context option is enabled. |

<DocScreenshot id="host-editor" title="Host editor and advanced settings" description="Capture basic fields and expanded advanced settings. Mark host overrides versus application defaults; never reveal passwords or private keys." />

## Host password versus reusable credential

A manually entered host password is encrypted with that host; it does not create a reusable password credential. For shared authentication, create a credential in Settings → Credentials and reference it from hosts. A blank password may mean “keep current”; use the explicit clear action when removing a saved secret.

## Host overrides

Advanced fields vary by protocol. SFTP hidden files and directory following can inherit application settings. Override only for exceptions. Reconnect after changing connection parameters; an existing channel is not automatically re-negotiated.

[SSH fields](./ssh) · [RDP/VNC fields](./rdp) · [Telnet/serial](./protocols) · [Import and backup](./data)

## Source reference

[HostEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/HostEditorDialog.vue) · [AssetLibraryView.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/layout/AssetLibraryView.vue)

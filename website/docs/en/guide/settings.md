# Settings reference

Open Settings from the application. Management maintains resources; Preferences controls local behavior. Use the category links below for every item.

> This manual builds on the public v0.0.16 source, with operations reviewed against the local native Qterm 0.1.1 app and the supplied current source. The capture version is not a claim about the latest public release. Controls vary by version, protocol and OS.
> | Category | Purpose |
> | --- | --- |
> | [Credentials](./credentials) | Passwords, keys, Agent and certificates |
> | [Fingerprints](./credentials) | Trusted SSH server identities |
> | [Proxies](./jump-host) | Reusable SOCKS5/HTTP routes |
> | [Port forwarding](./port-forwarding) | Local/remote/dynamic tunnels |
> | [Snippets](./commands) | Groups, scope and execution modes |
> | [Credential prompts](./credentials) | Terminal prompt-matching rules |
> | [Session history](./recording) | Connections, notes and archiving |
> | [Recordings](./recording) | Replay, notes, export and directory |
> | [Application](./settings-application) | Language, windows, SFTP, X11, encryption, app lock and CLI |
> | [Appearance](./settings-appearance) | Layouts, backgrounds, fonts and themes |
> | [Terminal](./settings-terminal) | Typography, input, history, translation, local Shell |
> | [Remote desktop](./settings-rdp) | Readouts and connection timing |
> | [Keyword highlighting](./settings-highlight) | Regex, ordering and colors |
> | [Shortcuts](./settings-shortcuts) | App actions and global summon |
> | [AI assistant](./ai) | Providers, context, approval, Agent and web |
> | [About](./settings-about) | Updates, support, backup and debugging |

<DocScreenshot id="settings-index" title="Settings navigation" description="Capture the full Settings sidebar with Management and Preferences and every category visible; no real assets are needed." />

## Save, activation and precedence

Most switches/selectors persist immediately. Forms with Save/Apply still require submission. Single-instance mode requires restart, local Shell affects new sessions, and host handshake changes require reconnecting. Host “inherit” uses application preferences; explicit overrides affect that host.

Preferences are local and are not assumed to migrate completely with resource backups. App settings, host fields and temporary session state are distinct. For disabled controls check protocol, connection, vault and platform requirements.

On phones, swipe reference tables horizontally to see every column; body text and navigation still fit the screen.

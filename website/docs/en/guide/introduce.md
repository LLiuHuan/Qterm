# Introduction and reading guide

Qterm combines host assets, terminals, file transfers, remote desktops and routine operations in one desktop workspace for macOS, Windows and Linux. The UI offers Simplified Chinese, Traditional Chinese, English, French, Japanese, Korean and Russian.

> This manual builds on the public v0.0.16 source, with operations reviewed against the local native Qterm 0.1.1 app and the supplied current source. The capture version is not a claim about the latest public release. Controls vary by version, protocol and OS.

## Four workspace regions

| Region           | Purpose                            | How to use it                                                                                                                 |
| ---------------- | ---------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| Asset library    | Save and organize hosts and groups | Search, create groups and open connections; choose a sidebar tree or full asset view                                          |
| Tabs and splits  | Work with several sessions         | Switch, reorder, lock, split horizontally/vertically and resize panes                                                         |
| Active session   | Terminal or remote desktop         | Type commands, search output or control a desktop; check focus first                                                          |
| Right tool panel | Tools for the current connection   | Open SFTP, monitoring, processes, services, Docker, tmux, forwarding, authentication, themes, snippets, command history or AI |

<DocScreenshot id="workspace-overview" title="Workspace overview" description="Capture the asset library, two session tabs, split terminals and right tool rail in one window; number the four regions." />
## Read by task

- First run: [Download](../download) → [Quick start](./quick-start) → [Hosts](./hosts) → [SSH](./ssh).
- Connections: [Jump hosts and proxies](./jump-host), [Other protocols](./protocols), [RDP and VNC](./rdp).
- Daily work: [Workspace](./workspace), [Synchronized input and batch sending](./batch), [SFTP and editing](./sftp), [Snippets and history](./commands).
- Operations: [Port forwarding](./port-forwarding), [Monitoring and services](./operations), [Docker](./docker), [tmux](./tmux).
- Data: [Credentials and OTP](./credentials), [Vault and migration](./data), [Recording and replay](./recording).
- Preferences: [Settings index](./settings), [Application](./settings-application), [Appearance](./settings-appearance), [Terminal](./settings-terminal), [Remote desktop](./settings-rdp), [Shortcuts](./settings-shortcuts).
- Extensions: [AI and settings](./ai), [CLI](./cli), [Troubleshooting](./troubleshooting).

## Availability

SFTP, monitoring and Docker need a connected SSH session, sufficient permissions and the relevant remote commands. Network-device mode disables server Shell integration and SFTP. Telnet, serial, local Shell and remote desktop sessions do not provide the same tools as a full SSH server.

The website demos are local illustrations and never execute commands or connect to hosts. These guides describe the desktop app. Replace example addresses and commands with your own test environment.

## Source reference

[README.md](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/README.md)

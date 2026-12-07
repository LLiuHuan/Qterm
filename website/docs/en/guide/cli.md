# qterm-cli and external tools

## Purpose

CLI reuses assets/sessions through the running desktop app instead of reading the database or decrypting the vault. The app listens on loopback and stores port plus a one-use token in restricted `cli.json`, removed at exit. Never share it.

## Every CLI setting

Open Settings → Application → Command-line tool.

| Setting/action           | Purpose and operation                                                                                                |
| ------------------------ | -------------------------------------------------------------------------------------------------------------------- |
| Install/reinstall PATH   | Use bundled client; link/update Shell config on macOS/Linux, copy/register user PATH on Windows; open a new terminal |
| Remove                   | Remove the installed command, not assets                                                                             |
| Write/remove agent skill | Manage `~/.agents/skills/qterm/SKILL.md` for skill-aware tools                                                       |
| No check                 | Skip this command-gate layer; only for fully trusted callers                                                         |
| Command rules            | Apply AI rules; deny and confirm matches both block because CLI cannot show approval                                 |
| Read-only only           | Add conservative read-only classification on top of rules                                                            |

<DocScreenshot id="cli-settings" title="CLI installation, checks and status" description="Show CLI installation, skill export and command gate plus sample status/hosts output; never show cli.json or its token." />
## Minimal workflow

Keep the app running/unlocked, then query:

```sh
qterm-cli status
qterm-cli hosts --query demo
qterm-cli sessions
```

Use returned IDs, not names. Open with `open HOST_ID`, inspect using `exec SESSION_ID -- pwd` and close with `close SESSION_ID`. Replace these ID placeholders before running.

## Commands and flags

| Command                                                        | Purpose / operation                                                                                       |
| -------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| status                                                         | Application status/counts                                                                                 |
| hosts [--query keyword]                                        | Assets without credential fields                                                                          |
| sessions                                                       | Current sessions                                                                                          |
| open HOST_ID / close SESSION_ID                                | Open/close a session                                                                                      |
| exec SESSION_ID -- command                                     | Real SSH background execution, subject to command gates                                                   |
| sftp ls SESSION_ID path                                        | Directory list, up to 300 entries                                                                         |
| sftp read SESSION_ID path                                      | Text read up to 64 KiB; inspect content/hash                                                              |
| sftp write SESSION_ID path --expected-hash hash --content text | Optimistic-concurrency overwrite up to 256 KiB; alternatively --content-file; reread/compare on conflicts |
| shell SESSION_ID [--cols N] [--rows N]                         | Independent PTY, leaving GUI terminal intact; Ctrl-D/remote exit ends it                                  |
| completion bash/zsh/fish                                       | Print completion script; inspect before loading                                                           |
| --json                                                         | Global JSON stdout for automation                                                                         |
| --timeout 60s                                                  | Global duration, default 130s                                                                             |
| --handshake path                                               | Override handshake file, normally unnecessary; never log contents                                         |
| --help / -h                                                    | Version-specific usage                                                                                    |

Place global flags before the command, e.g. `qterm-cli --json status`. Request limit is 1 MiB; command limit 8 KiB. Shell reports the remote exit code on stderr, while successful channel setup/close can still yield CLI exit 0. Windows does not synchronize window-resize events.

## Exit codes

0 success, 1 usage, 2 unreachable app, 3 invalid/missing handshake, 4 unauthorized, 5 business failure. A stopped/locked app or stale handshake fails immediately. Check app status and a fresh terminal's PATH; do not expose tokens to troubleshoot.
CLI `open` returns a session ID for subsequent commands and does not guarantee a new visible desktop tab. Hosts that prompt for a password can remain awaiting authentication; inspect state instead of treating an ID as proof of a connection.

## Source reference

[main.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/cmd/qterm/main.go) · [server.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/internal/cliapi/server.go) · [CliToolSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CliToolSettings.vue) · [cli_command_gate.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/internal/app/cli_command_gate.go)

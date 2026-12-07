# SSH and advanced parameters

## Create a connection

Create a host → select SSH → enter address, port and username → select authentication → save and open. Verify the [host fingerprint](./credentials) on first connection. Port 22 is conventional; use the server's configured value.

| Authentication      | When to use                               | Operation                                                                                            |
| ------------------- | ----------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Password            | Server permits password login             | Prompt on connect or save with the host; do not store passwords in notes                             |
| Private key         | Matching public key is installed remotely | Import/generate a credential, supply its passphrase if needed, then associate it                     |
| SSH Agent           | System Agent holds the key                | Load the key in your Agent and select its public-key credential; touch a hardware key when requested |
| User certificate    | Organization uses an SSH CA               | Supply the user certificate and corresponding private key, not a plain public key                    |
| Interactive and OTP | Server asks several questions             | Answer each prompt or associate a TOTP; autofill still requires confirmation                         |

## Advanced fields

Save and reconnect after changes. Keep defaults unless the remote device requires an override.

| Field                                             | Purpose and operation                                                                                                                                                 |
| ------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Connection type                                   | Controls whether this host connects as a full server or a network device.                                                                                             |
| Terminal type                                     | TERM reported to the remote host; use xterm-256color for servers and vt100 for network devices such as switches and routers.                                          |
| SSH keepalive                                     | Probe the connection periodically to detect a dead SSH channel sooner.                                                                                                |
| Latency detection                                 | Measure SSH round-trip latency after connecting and show it on the terminal tab.                                                                                      |
| Detect the OS icon automatically after connecting | Uses the remote operating system to select an icon after connecting; a manually set icon still takes precedence.                                                      |
| SFTP directory following                          | The host setting overrides the application setting; select “Use application setting” to use the application’s directory following mode.                               |
| Show hidden files in SFTP                         | The host setting overrides the application setting; hidden files are files and directories that start with a dot.                                                     |
| Default SFTP directory                            | Absolute remote path used when opening the SFTP pane for this host; leave empty to reuse the last visited directory.                                                  |
| X11 forwarding                                    | Allow remote graphical programs to display on the local X server over SSH.                                                                                            |
| Forwarding mode                                   | Trusted lets the remote access the entire display (equivalent to ssh -Y); untrusted makes the server restrict it with a one-off authorization (equivalent to ssh -X). |
| Backspace mode                                    | Controls the byte sent by the backspace key; switch to Ctrl+H when a network device rejects DEL.                                                                      |
| Encoding                                          | GBK is transcoded by the backend at the PTY boundary; the UI and recordings always use UTF-8.                                                                         |
| Connect timeout (seconds)                         | Connection timeout, 1–300 seconds; the default is 15 seconds.                                                                                                         |
| Command after login                               | Runs automatically after login; multiple lines are supported, one command per line, and commands echo as if typed manually.                                           |
| Delay (seconds)                                   | Seconds to wait after login before running the commands above; 0 runs them immediately.                                                                               |
| Host key algorithms                               | Leave empty to use the default list; once set, it **replaces** the defaults entirely and only the listed algorithms are offered.                                      |
| Key exchange algorithms                           | Leave empty to use the default list; only fill this in when a legacy device requires something like group1-sha1.                                                      |
| ProxyCommand                                      | The command's stdin/stdout is used as the connection to the target. %h and %p are replaced with the address and port; cannot be combined with a proxy (SOCKS5/HTTP).  |

## Environment and post-login commands

Add environment variables as name/value rows and remove unused rows. The SSH server decides whether to accept them. Post-login commands support multiple lines and a delay; they execute remotely and should not contain secrets. Network-device mode disables server Shell integration and SFTP.

## Diagnosis

For timeouts inspect routing; for authentication errors check account, credential type and permitted methods; for negotiation errors inspect algorithms. Custom lists replace defaults. Restore defaults when isolating failures; use deprecated algorithms only for a device that requires them. Check encoding for garbled text and DEL/BS for backspace problems.

[Routing and ProxyCommand](./jump-host) · [Terminal settings](./settings-terminal) · [SFTP](./sftp)

## Source reference

[HostEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/HostEditorDialog.vue) · [CredentialsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CredentialsSettingsPanel.vue)

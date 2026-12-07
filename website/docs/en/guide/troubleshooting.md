# Troubleshooting

Record version, OS/architecture, protocol and full error, then reproduce minimally. Check configuration and dependencies first.

| Symptom                   | Checks                                                                                                                      |
| ------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| App will not start        | Check OS/architecture, full extraction and runtimes: macOS security prompt, Windows WebView2, Linux desktop/dependencies.   |
| SSH timeout               | Check address, port, VPN/firewall and each route segment; timeout changes cannot fix wrong addresses.                       |
| Authentication fails      | Check username, password source, key/passphrase, deployed public key, Agent and OTP clock.                                  |
| Fingerprint changed       | Verify reinstallation/key rotation with the administrator before changing trust.                                            |
| SFTP unavailable          | Check standard-server mode, SFTP subsystem and permissions; terminal sudo does not elevate the channel.                     |
| Garbled text/backspace    | Check encoding, TERM or all serial parameters, then DEL/BS.                                                                 |
| Black remote desktop      | Check helper/server/port/first-frame timing; for VNC also TCP/WSS/path.                                                     |
| Wrong synchronized target | Pause/end immediately and inspect received input; stopping does not undo it.                                                |
| Empty Docker/services     | Check SSH host, installed utilities, daemon and permissions; not every protocol/OS supports the tool.                       |
| Wrong background/font     | Check active light/dark environment, terminal font installation and background scope; disable custom background to isolate. |
| AI request fails          | Check protocol/base/key/model and provider response; a test does not prove all tool compatibility.                          |
| CLI fails                 | Use exit code to check app/unlock/PATH/handshake and command gates.                                                         |

<DocScreenshot id="troubleshooting" title="Error message and redacted diagnostics" description="Capture the complete error and About version/OS/architecture, without real terminal output. Preserve text identifying timeout, authentication or protocol failures." />

## Reproducible reports

Use [Feedback](../feedback) with steps, expected/actual behavior, reproducibility and a minimal environment. Temporarily enable debug logging in About, reproduce, export and return to normal. Redact addresses, names, accounts, paths, secrets, OTP, API keys and business data. Never upload vaults, backups, cli.json or QR codes publicly.

[Settings](./settings) · [Installation](../download) · [Recovery](./data)

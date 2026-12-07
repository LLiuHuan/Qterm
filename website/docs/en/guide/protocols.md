# Telnet, serial and local terminals

## Telnet

Use Telnet for devices that still require it. Create a Telnet asset, enter address and port (conventionally 23, subject to device configuration), connect and follow its login prompts. Telnet sends traffic in plaintext; it does not provide SSH transport protection.

For garbled text check UTF-8/GBK. For backspace issues choose DEL/BS. Check TERM when control sequences are wrong; network devices commonly need vt100. Telnet does not provide SSH SFTP, forwarding or full server tools.

## Serial

Connect the cable and install drivers before creating the asset.

| Field              | Purpose                          | Operation                                                                      |
| ------------------ | -------------------------------- | ------------------------------------------------------------------------------ |
| Device             | Local port                       | Refresh/select or manually enter `/dev/tty…` / `COM3` as enumerated by your OS |
| Baud               | Transfer rate                    | Choose a preset/custom value matching the device                               |
| Data bits          | Frame data length                | Select 5/6/7/8 to match the device                                             |
| Parity             | Frame checking                   | None/Odd/Even/Mark/Space                                                       |
| Stop bits          | End-of-frame interval            | 1/1.5/2, matching the device                                                   |
| Backspace/encoding | Input compatibility and decoding | Match the device; other SSH advanced controls do not apply                     |

<DocScreenshot id="protocol-serial" title="Serial and protocol selection" description="Show the protocol selector and serial device, baud rate, data bits, parity and stop bits; redact real device serial numbers." />

Check whether another program owns the port, then cables, drivers and permissions. Garbled output usually requires checking the complete serial configuration, not the font.

## Local Shell

Open Local terminal from the toolbar or shortcut. Commands run on your own computer. Copy, search and splits remain useful; remote SFTP is not available.

In Settings → Terminal → Local terminal, enter a Shell path/command and working directory. Additional Shell arguments are not supported. Blank uses the system default; a missing directory falls back to the home directory with a notice. Changes affect newly opened local sessions.

[Terminal settings](./settings-terminal) · [Shortcuts](./settings-shortcuts)

## Source reference

[HostEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/HostEditorDialog.vue) · [TerminalSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/TerminalSettingsPanel.vue)

# Port forwarding

Forwarding carries services over SSH and supports SSH assets only. Settings → Port forwarding manages all rules; the session tool shows the current host's rules.

| Type         | Path                                           | Purpose                                             |
| ------------ | ---------------------------------------------- | --------------------------------------------------- |
| Local (-L)   | Local listener → SSH → remote-side destination | Access a service reachable from the SSH network     |
| Remote (-R)  | Remote listener → SSH → local-side destination | Let the SSH side access a local service             |
| Dynamic (-D) | Local proxy → SSH → requested destination      | SOCKS5 or HTTP CONNECT for proxy-aware applications |

## Create and configure

1. Add a name/group and choose the SSH asset.
2. Select a type and inspect the route preview.
3. Choose listener scope (loopback, all interfaces or custom), address and port.
4. Set destination address/port for local/remote, or SOCKS5/HTTP CONNECT for dynamic.
5. Optionally auto-start when the host connects, save, start and check status.

Destinations are resolved/reached from their respective side. Local forwarding to `127.0.0.1` targets the SSH host's side; remote forwarding reaches a service from the computer running Qterm. All-interface listeners broaden exposure.

<DocScreenshot id="port-forwards" title="Forwarding modes and status" description="Capture local/remote/dynamic editors and status list, distinguishing listener from destination. Use loopback addresses and sample ports." />
## Lifecycle and diagnosis

Inspect starting, running, reconnecting, disconnected and stopped states. Stop the rule explicitly; closing its panel does not stop it. Stop active use and inspect dependencies before editing/removing a rule.

For conflicts choose an unused port. For refusals check destination services and firewalls. Remote external listeners also depend on SSH server policy. Dynamic clients must use the matching proxy protocol/port; creating a rule does not change every application's proxy.

## Source reference

[PortForwardEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/forwards/PortForwardEditorDialog.vue) · [PortForwardSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/forwards/PortForwardSettingsPanel.vue)

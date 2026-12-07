# Jump hosts, proxies and local transports

| Mode                         | Purpose                                          | Setup                                                                       |
| ---------------------------- | ------------------------------------------------ | --------------------------------------------------------------------------- |
| Direct                       | Connect from this machine to the target          | Select Direct and verify address/port                                       |
| SSH jump                     | Reach a private target through a saved SSH asset | Create and verify the jump host, then reference it from the target          |
| SOCKS5 / HTTP                | Reach the target through a proxy service         | Save a reusable proxy in Settings → Proxies or enter a host-specific proxy  |
| Local command / ProxyCommand | Use an external program as the transport         | Enter a template with `%h` and `%p`; install/authenticate the program first |

## Configure a jump

1. Create and independently verify `bastion-demo`, including its fingerprint.
2. Create `app-demo` with the address reachable from the jump and the target's own account.
3. Select jump mode, reference `bastion-demo`, save and connect.
4. For multiple hops, reference the preceding jump from each jump asset. Diagnose from the outermost hop inward.

The chain supports at most five SSH jumps. Self-references, cycles, missing assets and non-SSH jumps are rejected. Check dependencies before deleting a jump. Its account must permit forwarding; successful login alone does not prove target reachability.

<DocScreenshot id="route-chain" title="Jump chain and route test" description="Show the selected jump host and route test result using sample names; keep the fingerprint-not-verified notice visible." />
## Proxy fields and reuse

In Settings → Proxies enter a name, type, address, port and optional authentication. Reference the saved proxy from hosts or choose a custom host-specific configuration. A blank password may preserve its current value; use the explicit clear action to remove it.

The proxy applies to the first route segment; it is not automatically applied again behind each jump. Host routing, AI web access and model-service networking are different scopes.

## ProxyCommand

The command runs locally and supplies a transport over standard input/output. It suits channels that cannot be represented as SSH jumps. Understand templates before using them. It is mutually exclusive with SOCKS5/HTTP proxy mode. Missing programs, expired authentication or extra stdout logs can break the protocol.

## Route testing

A successful test establishes transport reachability, not trusted host identity or successful authentication/SFTP. Verify the fingerprint when opening the actual SSH session. See [RDP/VNC](./rdp) for remote-desktop routing.

## Source reference

[jumpchain.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/internal/host/jumpchain.go) · [HostEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/HostEditorDialog.vue) · [ProxySettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/ProxySettingsPanel.vue)

## Every proxy-library field and action

| Field/action         | Purpose and operation                                                                               |
| -------------------- | --------------------------------------------------------------------------------------------------- |
| Name                 | Label in the library/host editor, independent of address                                            |
| Type                 | SOCKS5/HTTP, matching the proxy service                                                             |
| Address/port         | Proxy listener, not the target SSH endpoint                                                         |
| Username/password    | Proxy authentication; leave unused only for an unauthenticated service                              |
| Show/hide password   | Editor visibility only; hide before screenshots                                                     |
| Clear saved password | Explicitly remove stored proxy authentication; blank editing preserves the old secret               |
| Save                 | Commit create/edit for reuse by hosts                                                               |
| Delete               | Review host reference count; referenced hosts stop using this proxy, so check required routes first |

Reference: [ProxyEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/ProxyEditorDialog.vue).

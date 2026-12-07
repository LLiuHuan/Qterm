# RDP and VNC remote desktops

## RDP connection

1. Enable RDP on the remote system, grant account access and allow the service port.
2. Create an RDP asset with address, port and account; domain accounts can use `DOMAIN\user`.
3. Configure routing, password source and display preferences, save and connect.
4. Wait for the first frame, then check keyboard, pointer and clipboard direction.

Qterm uses a native FreeRDP helper. Browser preview alone cannot establish the connection. Availability depends on package, helper, server policy and networking.

| Host field          | Purpose and operation                                                                |
| ------------------- | ------------------------------------------------------------------------------------ |
| Display mode        | Fit negotiates using window size; fixed uses a chosen size and scales proportionally |
| Width/height        | Fixed dimensions range from 640×480 to 7680×4320                                     |
| Clipboard direction | Both, local→remote, remote→local or off; enable only required directions             |
| Clipboard content   | Text currently; file clipboard is marked for later native support                    |

See [Remote desktop settings](./settings-rdp) for status readings and connection timeouts.

<DocScreenshot id="remote-desktop" title="RDP and VNC options" description="Capture RDP display/clipboard and VNC transport/display settings; include a desktop containing only a demo wallpaper, never a customer desktop." />
## VNC connection

Match the VNC server's address, port and authentication. Classic VNC commonly uses a password only; Apple RA2 variants use a username. Its security depends on server and transport, not SSH equivalence.

### Every VNC advanced control

| Field                          | Purpose and operation                                                                                                                                                                      |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| View-only mode                 | Sends no keyboard or mouse events to the remote host.                                                                                                                                      |
| Shared connection              | When off, connecting disconnects other connected clients (exclusive).                                                                                                                      |
| Color depth                    | 32-bit is true color; 16-bit saves bandwidth on slow connections at the cost of color fidelity.                                                                                            |
| Scaling                        | Fit to window scales the remote desktop to the window; actual size shows pixels at 1:1, so scroll to view overflow.                                                                        |
| Reconnect automatically        | It retries automatically after an unexpected disconnect and stops when it reaches the attempt limit. Closing the window or disconnecting manually does not trigger it.                     |
| Maximum attempts               | 0 means no retry after a disconnect; the maximum is 100.                                                                                                                                   |
| Transport                      | TCP is the classic raw RFB port; WebSocket (WSS) is for servers such as KasmVNC that expose the desktop only over HTTPS, with RFB bytes carried inside WebSocket frames.                   |
| WS path                        | WebSocket endpoint path; leave it empty for the root path (/). KasmVNC usually serves it at the root.                                                                                      |
| Allow self-signed certificates | The server certificate is not verified, so a man-in-the-middle attack is possible; turn this on only if you trust this server.                                                             |
| RFB password                   | Determines which password the RFB layer uses: “Follow the server” keeps it empty (KasmVNC); “Same as the login password” uses the actual HTTP Basic password instead (generic websockify). |

## WebSocket and KasmVNC

WSS targets HTTPS WebSocket endpoints. Blank path means `/`; it is not a full web-page URL. The login password authenticates HTTP Basic. “Follow server” uses an empty RFB password for KasmVNC; “Same as login” fits appropriate websockify servers and exposes that password to the noVNC renderer. Select the mode required by the server.

Allowing self-signed certificates skips server certificate verification; use it only after verifying identity. Actual size displays 1:1 pixels; fit scales the image. Disabling shared mode can disconnect other clients.

## Diagnosis

An open port with no frame requires checking server state and first-frame timeout. Increase fit grace for servers that stop drawing after resize. For VNC check transport, authentication, WS path and RFB password mode. View-only suppresses keyboard/pointer events; disabled clipboard directions are not negotiated.

## Source reference

[HostEditorDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/HostEditorDialog.vue) · [useRdpSession.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/remotedesktop/useRdpSession.ts) · [useVncSession.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/vnc/useVncSession.ts)

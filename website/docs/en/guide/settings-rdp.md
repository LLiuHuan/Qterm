# Remote desktop settings

Open Settings → Remote desktop for global readings and timing. Per-host size/clipboard belongs to the [host editor](./rdp).

| Setting                                    | Purpose / effect                                                                                                                                                                                                                                                                             | Operation                                              |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| Show live resolution                       | Show the remote desktop's live resolution on the status bar, taken from the frame header.                                                                                                                                                                                                    | Toggle on/off; check prerequisites if disabled.        |
| Show frame rates                           | Show the server frame rate and UI render rate as two numbers on the status bar; hover for their definitions.                                                                                                                                                                                 | Toggle on/off; check prerequisites if disabled.        |
| First frame timeout (seconds)              | If no picture arrives within this time after connecting, an error is reported. A machine behind an overlay VPN still answers on the port when it is powered off, so the port probe cannot detect it; only this timeout ends the wait. Raise it for slow targets or a slow first negotiation. | Enter a number or use step controls within its limits. |
| Port probe timeout (seconds)               | Probes the target address and port before connecting; an unreachable port is reported in the center of the canvas right away instead of waiting for the first frame timeout. Raise it for slow links.                                                                                        | Enter a number or use step controls within its limits. |
| Adaptive resolution grace period (seconds) | Leave the remote resolution alone for this long after connecting, then match it to the window size. A few servers stop producing a picture once they are resized; raise this for such targets, but the default is usually fine.                                                              | Enter a number or use step controls within its limits. |

<DocScreenshot id="settings-rdp" title="Remote desktop readouts and timing" description="Show resolution/FPS toggles, the three timing fields and a status tooltip without real remote content." />

## Adjustment order

Start with defaults. Fix unreachable ports rather than continually increasing first-frame timeout. When the port opens but the host produces no image, first-frame timeout is relevant. Increase one timing field at a time for known slow negotiation or resize-sensitive servers, then reconnect.

Resolution comes from actual frames and can differ from the requested size. Server frame rate and UI rendering rate are separate measures; inspect the tooltip rather than treating either as latency.

## Source reference

[RdpSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/RdpSettingsPanel.vue)

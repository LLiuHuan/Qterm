# Keyword highlighting

Open Settings → Keyword highlighting to distinguish errors, warnings and addresses in output. It changes display only, not remote output, copied text or recording files.

## Configure

1. Enable and add a rule or warning/success/IPv4 preset.
2. Enter regex and note; choose foreground and optional background.
3. Inspect preview, then drag to reorder.
4. Disable or remove individual rules. The master switch preserves rules when off.

| Control/action        | Purpose and operation                                                    |
| --------------------- | ------------------------------------------------------------------------ |
| Master enable         | Apply/suspend the entire set                                             |
| Per-rule enable       | Suspend one without losing configuration                                 |
| Regex                 | Match output; start with a simple valid expression                       |
| Note                  | Describe purpose without affecting matching                              |
| Foreground/background | Pick colors or enter values; background may be empty                     |
| Order                 | Applied top to bottom; later overlapping rules win                       |
| Preview               | Inspect enabled matches without running commands                         |
| Copy JSON             | Export rules for backup/reuse                                            |
| Import JSON           | Replace current rule array without changing master enable; back up first |

<DocScreenshot id="settings-highlight" title="Highlight rules and live preview" description="Show ERROR/WARN sample rules with enabled state, regex, note, foreground/background, drag order and preview; use synthetic logs." />
## Example

Use `ERROR` and `WARN` as simple patterns. Move a more specific rule after a broad one if it must win. This is visual regex highlighting, not log-level parsing or an alerting service.

[Terminal themes](./settings-appearance) · [Terminal settings](./settings-terminal)

## Source reference

[KeywordHighlightSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/KeywordHighlightSettingsPanel.vue)

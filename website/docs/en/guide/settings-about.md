# About, updates and diagnostics

Open Settings → About for updates, support details, resource migration and logs.

| Area/action             | Purpose                             | Operation                                                                     |
| ----------------------- | ----------------------------------- | ----------------------------------------------------------------------------- |
| Current/latest version  | Detect updates                      | Check and wait; a network failure does not mean up to date                    |
| Package size/state      | Download/install status             | Inspect progress/errors without replacing live files                          |
| Release notes           | Understand changes                  | Expand notes/open official release and check compatibility                    |
| Download/install        | Update in supported platform builds | Save work/back up first; use manual downloads when unavailable                |
| Support information     | Version/runtime/OS/architecture     | Copy, review and include in reports                                           |
| Import/export           | Migrate resources                   | Follow [Data](./data), including bundle password and replacement confirmation |
| Logs off                | Do not write logs                   | Past problems cannot then be reconstructed                                    |
| Normal logs             | Warnings/errors, default            | Routine use                                                                   |
| Debug logs              | All levels, faster growth           | Temporarily enable to reproduce, then switch back                             |
| Path/size/dropped queue | File and completeness information   | Nonzero dropped count means incomplete records                                |
| Copy/export/clear       | Collect or reset logs               | Export/redact before clearing; desktop only                                   |

<DocScreenshot id="settings-about" title="About, updates and diagnostic logs" description="Show version/environment, update state, import/export and log mode; redact private paths, logs and identifiers." />

Update/download/install availability depends on platform and release metadata; automatic installation is not uniform across all package types. Review host/account/command/business data and tokens before sharing. Resource backups are not diagnostic attachments.

[Download](../download) · [Troubleshooting](./troubleshooting) · [Feedback](../feedback)

## Source reference

[AboutSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/AboutSettingsPanel.vue)

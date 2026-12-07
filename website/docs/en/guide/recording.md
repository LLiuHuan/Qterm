# Session history, recording and replay

## Three different records

Session history records connections and notes. Command history stores reusable input. Terminal recordings preserve output/events for replay. Their retention controls are independent.

## Session history

In Settings → Session history, search, inspect details/notes and archive important entries. Application's unarchived-record limit deletes excess unarchived entries; archived records are exempt. Preserve needed records before lowering it.

## Recording

Start a manual segment from the terminal context menu, pause/resume where offered and stop when finished. Automatic full-session recording is enabled in Application and starts at connection creation. Full sessions and manual segments are separate. Stop before exporting/cleaning; active recordings may be skipped.

<DocScreenshot id="recordings" title="Session history, recordings and replay" description="Show history filters/archive, recording state/notes, replay controls and export. Use a recording without sensitive output." />
## Manage and replay

Settings → Terminal recordings provides search, recording/paused/completed/interrupted states, notes, replay and export. Replay displays saved content without rerunning commands. Use playback controls for speed/navigation. An interrupted recording is not necessarily complete.

Select multiple entries to export. Deletion removes the record and file irreversibly; active entries are retained. This guide describes the UI and does not clean your files.

## Storage and privacy

Choose/open/reset the recording directory in Application. The choice affects new recordings and does not move existing files. The history record limit is not a recording disk quota.

Recordings can contain paths, tokens and business data. Inspect before sharing; hidden password fields do not imply automatic redaction of terminal output.

[Application recording settings](./settings-application) · [Backup](./data)

## Source reference

[HistorySettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/HistorySettingsPanel.vue) · [recordingStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/sessions/recordingStore.ts) · [en-US.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/locales/settings/en-US.ts)

## Consequences of history actions

| Action                     | Effect and operation                                                                                                      |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| Unarchived/archived filter | Change scope; archiving exempts important records from the unarchived count limit                                         |
| Archive/unarchive          | Apply individually or to selected entries; unarchived items become subject to the limit again                             |
| Delete session history     | Remove connection records, **retaining their recording files**                                                            |
| Clear unarchived           | Remove all unarchived records and associated recording files; archives remain, active/failed items follow status messages |
| Delete terminal recording  | Remove recording metadata and file, unlike deleting only session history                                                  |

These actions differ. Export needed content and read the exact confirmation; clearing is not a refresh method.

## Replay and export fields

- **Dynamic/static:** timed replay or static inspection; neither reconnects nor reruns commands.
- **Pause/resume/stop:** control playback, not the original remote task.
- **Speed:** 0.5×, 1×, 2×, 4×. Seek on the timeline and expand/restore the player.
- **Format:** TXT for text retention; ASCIINEMA (cast) for timed playback data.
- **Include terminal output:** TXT can omit output and retain recorded input commands only; cast always includes output. Commands themselves can still contain secrets.
- **Batch export:** selected history entries can lack recordings. Inspect skipped/empty results rather than equating selection count with exported file count.

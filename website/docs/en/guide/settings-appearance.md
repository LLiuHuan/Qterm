# Appearance, layout, backgrounds and themes

Open Settings → Appearance. UI and terminal fonts are independent; asset layout is separate from session splits.

> This manual builds on the public v0.0.16 source, with operations reviewed against the local native Qterm 0.1.1 app and the supplied current source. The capture version is not a claim about the latest public release. Controls vary by version, protocol and OS.

| Setting                 | Purpose / effect                                                                                                                  | Operation                                                            |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Theme mode              | Choose fixed light/dark or follow live system appearance; saved locally.                                                          | Open the selector and choose the intended value.                     |
| Minimal appearance      | Hide persistent structural dividers while keeping sidebar and split resize handles visible.                                       | Toggle on/off; check prerequisites if disabled.                      |
| Interface scale         | Scale interface text and spacing up or down together. The terminal canvas font size is set separately under Terminal → Font size. | Open the selector and choose the intended value.                     |
| Interface font          | Search/select a local UI font; changes UI text, not terminal canvas. Missing fonts fall back.                                     | Edit the field/control and use its Save/Apply action where provided. |
| Asset library layout    | Sidebar is a collapsible tree; full library uses breadcrumbs, groups and cards without the left tree.                             | Open the selector and choose the intended value.                     |
| Host color tag          | Block colors the marker/icon tile; background tints the full asset row.                                                           | Open the selector and choose the intended value.                     |
| Notification style      | Classic stacks notices at the top; morph keeps one evolving notice with its runtime loaded on demand.                             | Open the selector and choose the intended value.                     |
| Image fit               | How the background image fills the window; “Tile” repeats it at its natural size.                                                 | Open the selector and choose the intended value.                     |
| Light environment       | Show a custom background in the light theme.                                                                                      | Toggle on/off; check prerequisites if disabled.                      |
| Dark environment        | Show a custom background in the dark theme.                                                                                       | Toggle on/off; check prerequisites if disabled.                      |
| Show connection address | Show the connection address or device information below the host name in the asset tree.                                          | Toggle on/off; check prerequisites if disabled.                      |
| Theme background scope  | Terminal only, full shell or derived palette determines background reach; foreground stays terminal-only.                         | Open the selector and choose the intended value.                     |

<DocScreenshot id="settings-appearance" title="Appearance, background and theme editor" description="Compare sidebar/full-library layouts, separate light/dark backgrounds and theme editor; use a licensed image and show opacity/fill controls." />

These native captures use an [original demo background](/guide-images/qterm-contours.jpg). Download it, enable the dark background under Settings → Appearance → Page background, select the image, and use Cover. It is a website capture asset, not a wallpaper bundled with Qterm.

## Background images

1. Enable light/dark environments independently and choose PNG/JPEG/WebP/GIF images. Use smaller files when size/storage validation fails.
2. Select each environment's background image and opacity (0–100%). Configure both for different light/dark images. The image background and terminal theme background color are separate settings.
3. Cover preserves ratio and crops; contain preserves the whole image with possible gaps; stretch can distort; tile repeats at original dimensions.
4. Switch themes and check text/table/terminal contrast. Disable the environment switch to isolate background issues.

Website demo wallpapers are not bundled app wallpapers. Use images you have permission to use and keep content readable.

## Every terminal-theme color

Select light/dark terminal themes independently. Create/copy a custom theme, choose name/type, edit visually or as JSON, preview and save. Check active use before deleting.

| Field                    | Purpose and operation                                                        |
| ------------------------ | ---------------------------------------------------------------------------- |
| Background/foreground    | Canvas background and default text contrast                                  |
| Cursor/cursor accent     | Input marker and character under it                                          |
| Selection background     | Selected-text highlight                                                      |
| Eight ANSI colors        | Black/red/green/yellow/blue/magenta/cyan/white used by terminal applications |
| Eight bright ANSI colors | Bright variants; check yellow/white readability in light mode                |
| Type/name                | Light/dark classification and list label                                     |
| JSON                     | Object with value color configuration; colors must be #RRGGBB / #RRGGBBAA    |

Foreground stays terminal-only; background scope selects terminal/shell/derived. UI scale offers 80/90/100/110/120%, separate from terminal 10–20px font size.

## Source reference

[AppearanceSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/AppearanceSettingsPanel.vue) · [settingsStore.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/settingsStore.ts)

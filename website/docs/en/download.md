---
title: Download Qterm
description: Download Qterm for your system and architecture through direct links, cloud drive or GitHub.
sidebar: false
aside: false
pageClass: qt-download-page
---

<DownloadChannels />

## Choose an architecture

Use ARM64 for Apple Silicon and x64 (amd64) for Intel Macs. On Windows/Linux, Intel and AMD 64-bit devices use x64; ARM devices use ARM64. There are no 32-bit packages.

## macOS

Requires macOS 12 Monterey or later. Open the matching DMG and move `qterm.app` into Applications, or extract the ZIP. The v0.0.16 README states that packages use ad-hoc signing and are not Apple-notarized. If blocked on first launch, follow the system Privacy & Security instructions.

## Windows

Use the setup EXE or extract the complete ZIP and run `qterm.exe`. Portable ZIPs still require Microsoft Edge WebView2 Runtime. The installer detects missing runtimes and attempts installation.

## Linux

Requires a graphical desktop and compatible GTK 4 / WebKitGTK 6.0 libraries. Choose DEB, RPM, AppImage or tar.gz for your distribution. Older distributions are not guaranteed compatible; AppImage may also require FUSE. See the [official installation guide](https://github.com/LLiuHuan/Qterm/blob/master/README.en.md#linux).

New DEBs use the distinct internal name `lliuhuan-qterm`; the download filename remains `qterm-linux-<arch>.deb`. Do not install the unrelated Debian BBS client named `qterm`. If you installed an older official DEB, follow the identity check and migration steps in the installation guide before upgrading; do not blindly remove the old package.

## Verification and upgrades

Download `SHA256SUMS` and the provided signature file for the selected release. Compare the package SHA-256 digest; a digest verifies integrity, not the signer's identity. Quit the app and back up settings before upgrading. Potentially unstable prereleases are hidden by default.

Continue with the [quick start](./guide/quick-start).

## Package selection

| Package           | Use                                      | Check                                                    |
| ----------------- | ---------------------------------------- | -------------------------------------------------------- |
| macOS DMG / ZIP   | arm64 for Apple Silicon, amd64 for Intel | Move app to Applications and meet minimum OS requirement |
| Windows setup.exe | Installer/start menu                     | Complete install and verify WebView2                     |
| Windows ZIP       | Manually managed directory               | Fully extract; WebView2 is still required                |
| Linux DEB / RPM   | Distribution can resolve dependencies    | Use its package manager without ignoring dependencies    |
| Linux AppImage    | Single-file distribution                 | Executable permission and required FUSE/runtime          |
| Linux tar.gz      | Manually managed binary                  | Extract and provide desktop runtimes/launch integration  |

## Check integrity

Get the package and same-version `SHA256SUMS`, locate the exact filename and compare with your computed hash. Replace sample filenames with the downloaded files:

```sh
# macOS
shasum -a 256 qterm-darwin-arm64.dmg
# Linux
sha256sum qterm-linux-amd64.deb
```

```powershell
# Windows PowerShell
Get-FileHash .\qterm-windows-amd64-setup.exe -Algorithm SHA256
```

Do not run a mismatched file; obtain it again from the official release. Matching a digest is not signature verification. Signature verification separately requires a trusted public key.

## Upgrade checklist

1. Record the current version and [export assets](./guide/data), plus recordings as needed.
2. Read release notes and select your OS/architecture.
3. Finish transfers, inspect forwards/unsaved edits and fully quit, rather than hiding to tray.
4. Install/replace the application without removing data.
5. Restart and check assets, unlock, a test connection and necessary preferences.

See [Troubleshooting](./guide/troubleshooting) for installation failures.

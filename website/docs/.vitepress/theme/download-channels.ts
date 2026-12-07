import { githubRepository } from "./release-links.ts";
export type DownloadPlatform = "macos" | "windows" | "linux";
export type DownloadArchitecture = "arm64" | "x64";
export interface DownloadPackage {
  id: string;
  platform: DownloadPlatform;
  arch: DownloadArchitecture;
  format: string;
  fileName: string;
  github: string;
  direct: string;
}

export const directDownloadBaseUrl = "https://qterm.3w.ink/downloads/";
export const githubDownloadBaseUrl = `https://github.com/${githubRepository}/releases/latest/download/`;
export const cloudDownloads = [
  {
    id: "lanzou-portable",
    provider: "lanzou",
    edition: "portable",
    url: "https://wwama.lanzoum.com/b011modu7a",
    accessCode: "bwit",
  },
  {
    id: "baidu-portable",
    provider: "baidu",
    edition: "portable",
    url: "https://pan.baidu.com/s/1qOHP_macEy3h7VE-HE_pwg?pwd=y9hs",
    accessCode: "y9hs",
  },
  {
    id: "baidu-full",
    provider: "baidu",
    edition: "full",
    url: "https://pan.baidu.com/s/1WJiutlBo0NDJczC2Clr-0Q?pwd=dgh5",
    accessCode: "dgh5",
  },
] as const;

const packageFiles: Omit<DownloadPackage, "direct" | "github">[] = [
  {
    id: "macos-arm64-dmg",
    platform: "macos",
    arch: "arm64",
    format: "DMG",
    fileName: "qterm-darwin-arm64.dmg",
  },
  {
    id: "macos-arm64-zip",
    platform: "macos",
    arch: "arm64",
    format: "ZIP",
    fileName: "qterm-darwin-arm64.zip",
  },
  {
    id: "macos-x64-dmg",
    platform: "macos",
    arch: "x64",
    format: "DMG",
    fileName: "qterm-darwin-amd64.dmg",
  },
  {
    id: "macos-x64-zip",
    platform: "macos",
    arch: "x64",
    format: "ZIP",
    fileName: "qterm-darwin-amd64.zip",
  },
  {
    id: "windows-arm64-setup.exe",
    platform: "windows",
    arch: "arm64",
    format: "SETUP.EXE",
    fileName: "qterm-windows-arm64-setup.exe",
  },
  {
    id: "windows-arm64-zip",
    platform: "windows",
    arch: "arm64",
    format: "ZIP",
    fileName: "qterm-windows-arm64.zip",
  },
  {
    id: "windows-x64-setup.exe",
    platform: "windows",
    arch: "x64",
    format: "SETUP.EXE",
    fileName: "qterm-windows-amd64-setup.exe",
  },
  {
    id: "windows-x64-zip",
    platform: "windows",
    arch: "x64",
    format: "ZIP",
    fileName: "qterm-windows-amd64.zip",
  },
  {
    id: "linux-arm64-deb",
    platform: "linux",
    arch: "arm64",
    format: "DEB",
    fileName: "qterm-linux-arm64.deb",
  },
  {
    id: "linux-arm64-rpm",
    platform: "linux",
    arch: "arm64",
    format: "RPM",
    fileName: "qterm-linux-arm64.rpm",
  },
  {
    id: "linux-arm64-appimage",
    platform: "linux",
    arch: "arm64",
    format: "APPIMAGE",
    fileName: "qterm-linux-arm64.AppImage",
  },
  {
    id: "linux-arm64-tar.gz",
    platform: "linux",
    arch: "arm64",
    format: "TAR.GZ",
    fileName: "qterm-linux-arm64.tar.gz",
  },
  {
    id: "linux-x64-deb",
    platform: "linux",
    arch: "x64",
    format: "DEB",
    fileName: "qterm-linux-amd64.deb",
  },
  {
    id: "linux-x64-rpm",
    platform: "linux",
    arch: "x64",
    format: "RPM",
    fileName: "qterm-linux-amd64.rpm",
  },
  {
    id: "linux-x64-appimage",
    platform: "linux",
    arch: "x64",
    format: "APPIMAGE",
    fileName: "qterm-linux-amd64.AppImage",
  },
  {
    id: "linux-x64-tar.gz",
    platform: "linux",
    arch: "x64",
    format: "TAR.GZ",
    fileName: "qterm-linux-amd64.tar.gz",
  },
];

export const downloadPackages: DownloadPackage[] = packageFiles.map((pkg) => ({
  ...pkg,
  direct: directDownloadBaseUrl + pkg.fileName,
  github: githubDownloadBaseUrl + pkg.fileName,
}));

import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const HELPER_SRC =
  "./tools/rdp-helper-poc/freerdp/build/qterm-freerdp-helper";
export const HELPER_DST = "/usr/local/bin/qterm-freerdp-helper";
export const CLI_SRC = "./bin/qterm-cli";
export const CLI_DST = "/usr/local/bin/qterm-cli";
export const DEB_PACKAGE_NAME = "lliuhuan-qterm";

export function withDebIdentity(text) {
  const replacements = [
    ['name: "qterm"', `name: "${DEB_PACKAGE_NAME}"`],
    [
      'dst: "/usr/local/bin/qterm"',
      `dst: "/usr/local/bin/${DEB_PACKAGE_NAME}"`,
    ],
    [
      'dst: "/usr/share/pixmaps/qterm.png"',
      `dst: "/usr/share/pixmaps/${DEB_PACKAGE_NAME}.png"`,
    ],
    [
      'src: "./build/linux/qterm.desktop"',
      `src: "./build/linux/${DEB_PACKAGE_NAME}.desktop"`,
    ],
    [
      'dst: "/usr/share/applications/qterm.desktop"',
      `dst: "/usr/share/applications/${DEB_PACKAGE_NAME}.desktop"`,
    ],
  ];
  for (const [from, to] of replacements) {
    if (!text.includes(from))
      throw new Error(`nfpm 配置缺少 DEB 身份锚点：${from}`);
    text = text.replace(from, to);
  }
  return text;
}

export function withRdpHelper(text, present) {
  if (!present) return text;
  const anchor = /^contents:[ \t]*$/m;
  if (!anchor.test(text)) {
    throw new Error("nfpm 配置缺少 contents 段，无法追加 RDP helper");
  }
  return text.replace(
    anchor,
    (line) => `${line}\n  - src: "${HELPER_SRC}"\n    dst: "${HELPER_DST}"`,
  );
}

export function withCLI(text, present) {
  if (!present) return text;
  const anchor = /^contents:[ \t]*$/m;
  if (!anchor.test(text)) {
    throw new Error("nfpm 配置缺少 contents 段，无法追加命令行客户端");
  }
  return text.replace(
    anchor,
    (line) =>
      `${line}\n  - src: "${CLI_SRC}"\n    dst: "${CLI_DST}"\n    file_info:\n      mode: 0755`,
  );
}

function main() {
  const here = dirname(fileURLToPath(import.meta.url));
  const root = resolve(here, "../../..");
  const source = join(here, "nfpm.yaml");
  const present = existsSync(join(root, HELPER_SRC));
  const cliPresent = existsSync(join(root, CLI_SRC));

  const args = process.argv.slice(2);
  if (args.length > 1 || (args.length === 1 && args[0] !== "--deb")) {
    throw new Error("用法：node build/linux/nfpm/render-config.mjs [--deb]");
  }
  const isDeb = args[0] === "--deb";

  const target = join(
    here,
    isDeb ? "nfpm.deb.generated.yaml" : "nfpm.generated.yaml",
  );
  const base = readFileSync(source, "utf8");
  const config = isDeb ? withDebIdentity(base) : base;
  const rendered = withCLI(withRdpHelper(config, present), cliPresent);
  writeFileSync(target, rendered);
  const note = present
    ? "已包含 RDP helper"
    : "未找到 RDP helper（包内不带 RDP）";
  const cliNote = cliPresent
    ? "已包含命令行客户端"
    : "未找到命令行客户端（包内不带 qterm-cli 命令）";
  console.log(`[nfpm] 生成 ${target}：${note}；${cliNote}`);
}

if (
  process.argv[1] &&
  resolve(process.argv[1]) === fileURLToPath(import.meta.url)
) {
  main();
}

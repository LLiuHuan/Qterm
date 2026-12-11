import { createHash } from "node:crypto";

export const EXPECTED_WORKER_SOURCE_SHA256 =
  "8f2b4ab4cc32e9897c81fbb22f33408689865e739543aa69857958b2276636eb";

function replaceOnce(source, anchor, replacement) {
  if (source.split(anchor).length !== 2)
    throw new Error("Wails worker forwarding anchor mismatch");
  return source.replace(anchor, replacement);
}

export function patchWorkerForwardingSource(source) {
  if (
    createHash("sha256").update(source).digest("hex") !==
    EXPECTED_WORKER_SOURCE_SHA256
  ) {
    throw new Error("Wails worker forwarding source hash mismatch");
  }
  let patched = replaceOnce(
    source,
    "    const NativeImportScripts = globalThis.importScripts;",
    `    const NativeImportScripts = globalThis.importScripts;
    const moduleBaseFragment = '#__qterm_worker_base=';`,
  );
  const baseComment = patched.indexOf(
    "    // The script URL this worker was created from.",
  );
  const baseFunction = patched.indexOf(
    "    const workerBase = () => {",
    baseComment,
  );
  if (baseComment < 0 || baseFunction < baseComment)
    throw new Error("Wails worker base comment range mismatch");
  patched =
    patched.slice(0, baseComment) +
    `    // 经典 Worker 由同步入口设置 __wailsWorkerBase；module Worker 在依赖执行前
    // 从自己的 blob fragment 恢复来源，不依赖会被静态 import 提升越过的赋值语句。
` +
    patched.slice(baseFunction);
  patched = replaceOnce(
    patched,
    "        return location && typeof location.href === 'string' ? location.href : undefined;",
    `        if (location && typeof location.href === 'string') {
            // 静态依赖先于入口模块执行，base 必须能在依赖首次调用 URL API 时恢复。
            // Blob 解引用忽略 fragment；只接受本应用同源的绝对 HTTP 目标。
            try {
                const bootstrap = new URL(location.href);
                if (bootstrap.protocol === 'blob:' && bootstrap.origin === 'http://wails.localhost' && bootstrap.hash.startsWith(moduleBaseFragment)) {
                    const base = new URL(decodeURIComponent(bootstrap.hash.slice(moduleBaseFragment.length)));
                    if (base.origin === bootstrap.origin && base.protocol === 'http:' && !base.username && !base.password) return base.href;
                }
            } catch (_) {}
            return location.href;
        }
        return undefined;`,
  );
  const begin = patched.indexOf("    const forward = (target, module) =>");
  const end = patched.indexOf("    globalThis.Worker = class", begin);
  if (begin < 0 || end < begin)
    throw new Error("Wails worker forwarding function range mismatch");
  patched =
    patched.slice(0, begin) +
    `    // 不额外引入顶层 await：目标的同步初始化完成前，原生 Worker 会保留启动消息。
    // 原始模块仍从原 URL 导入，import.meta.url 和相对静态依赖保持原生语义。
    const forward = (target, module) => module
        ? 'import ' + JSON.stringify(target) + ';\\n'
        : 'globalThis.__wailsWorkerBase = ' + JSON.stringify(target) + ';\\nimportScripts(' + JSON.stringify(target) + ');\\n';

` +
    patched.slice(end);
  return replaceOnce(
    patched,
    "                super(objectURL, settings);",
    `                super(settings.type === 'module' ? objectURL + moduleBaseFragment + encodeURIComponent(target) : objectURL, settings);`,
  );
}

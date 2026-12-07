import { readdir, readFile, access } from "node:fs/promises";
import { resolve, dirname } from "node:path";
import { spawnSync } from "node:child_process";
const root = resolve("docs/.vitepress/theme");
async function walk(dir) {
  const out = [];
  for (const e of await readdir(dir, { withFileTypes: true })) {
    const path = resolve(dir, e.name);
    if (e.isDirectory()) out.push(...(await walk(path)));
    else out.push(path);
  }
  return out;
}
const files = await walk(root);
let jsCount = 0,
  vueCount = 0,
  imports = 0;
for (const file of files.filter((f) => /\.(js|vue|ts)$/.test(f))) {
  const text = await readFile(file, "utf8");
  for (const match of text.matchAll(
    /(?:from\s*|import\s*\()(['"])(\.[^'"]+)\1/g,
  )) {
    await access(resolve(dirname(file), match[2]));
    imports++;
  }
  if (file.endsWith(".js")) {
    const result = spawnSync(process.execPath, ["--check", file], {
      encoding: "utf8",
    });
    if (result.status !== 0) throw new Error(result.stderr);
    jsCount++;
  }
  if (file.endsWith(".vue")) {
    const script = text.match(/<script\b[^>]*>([\s\S]*?)<\/script>/)?.[1];
    if (
      !script ||
      !text.includes("<template>") ||
      !text.includes("</template>")
    )
      throw new Error(`Missing SFC blocks: ${file}`);
    if (!text.includes('lang="ts"')) {
      const result = spawnSync(
        process.execPath,
        ["--input-type=module", "--check"],
        { input: script, encoding: "utf8" },
      );
      if (result.status !== 0) throw new Error(result.stderr);
    }
    vueCount++;
  }
}
console.log(
  `Static checks passed: ${jsCount} JS files, ${vueCount} SFC blocks, ${imports} relative import paths.`,
);

let compiler;
try {
  compiler = await import("vue/compiler-sfc");
} catch (e) {
  if (e.code !== "ERR_MODULE_NOT_FOUND") throw e;
}
if (compiler) {
  for (const file of files.filter((f) => f.endsWith(".vue"))) {
    const { descriptor, errors } = compiler.parse(
      await readFile(file, "utf8"),
      { filename: file },
    );
    if (errors.length)
      throw new Error(
        `${file}: ${errors.map((e) => e.message || e).join("\n")}`,
      );
    const script = compiler.compileScript(descriptor, { id: "check" });
    const template = compiler.compileTemplate({
      id: "check",
      filename: file,
      source: descriptor.template.content,
      compilerOptions: { bindingMetadata: script.bindings },
    });
    if (template.errors.length)
      throw new Error(
        `${file}: ${template.errors.map((e) => e.message || e).join("\n")}`,
      );
  }
  console.log("Vue SFC compile checks passed.");
} else
  console.log(
    "Vue compiler unavailable: SFC compilation and VitePress build not tested.",
  );

#!/usr/bin/env node

import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import {
  chmodSync,
  cpSync,
  copyFileSync,
  existsSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const MODULE_PATH = "github.com/wailsapp/wails/v3";
export const REQUIRED_VERSION = "v3.1.0";
export const SOURCE_RELATIVE_PATH = join(
  "pkg",
  "application",
  "request_cancellation_windows.go",
);
export const GO_MOD_FILENAME = "go.mod";
export const GO_SUM_FILENAME = "go.sum";
export const EXPECTED_SOURCE_SHA256 =
  "1e326776b757cec322c951b4606dd30901e2625def3db99f79f50dbd12e941e2";
export const EXPERIMENT_ENV = "QTERM_EXPERIMENT_DISABLE_NETWORK_TRACKING";
export const MAINTENANCE_ENV = "QTERM_MEMORY_MAINTENANCE_INTERVAL";
export const DEFAULT_ARCH = "amd64";
export const ALLOWED_ARCHES = new Set(["amd64", "arm64"]);
export const EXPERIMENT_LDFLAGS =
  "-w -s -H windowsgui -X changeme/internal/app.wailsNetworkExperimentBuild=1";

const EXPERIMENT_WARNING =
  "仅用于 A/B 诊断，未验证为正式修复；禁用 Network tracking 后会失去部分浏览器 abort 通知。";

export function repositoryRoot() {
  return resolve(dirname(fileURLToPath(import.meta.url)), "../..");
}

export function sha256Text(value) {
  return createHash("sha256").update(value).digest("hex");
}

function countOccurrences(value, needle) {
  return value.split(needle).length - 1;
}

function fail(message) {
  throw new Error(message);
}

export function validateModuleInfo(moduleInfo, sourcePath, sourceText) {
  if (!moduleInfo || moduleInfo.Path !== MODULE_PATH) {
    fail(`Wails module path mismatch: expected ${MODULE_PATH}`);
  }
  if (moduleInfo.Version !== REQUIRED_VERSION) {
    fail(
      `Wails module version mismatch: expected ${REQUIRED_VERSION}, got ${moduleInfo.Version || "<missing>"}`,
    );
  }
  if (moduleInfo.Replace) {
    fail("Wails module replacement is not allowed for this experiment");
  }
  if (typeof moduleInfo.Dir !== "string" || !moduleInfo.Dir) {
    fail("Wails module directory is missing");
  }
  const expectedSourcePath = resolve(moduleInfo.Dir, SOURCE_RELATIVE_PATH);
  if (resolve(sourcePath) !== expectedSourcePath) {
    fail(`Wails source path mismatch: expected ${expectedSourcePath}`);
  }
  const sourceSha256 = sha256Text(sourceText);
  if (sourceSha256 !== EXPECTED_SOURCE_SHA256) {
    fail(
      `Wails source hash mismatch: expected ${EXPECTED_SOURCE_SHA256}, got ${sourceSha256}`,
    );
  }
  return {
    sourceSha256,
    sourcePath: expectedSourcePath,
    version: moduleInfo.Version,
  };
}

export function patchWailsSource(sourceText) {
  const importAnchor = '\t"fmt"\n\t"strings"';
  const commandAnchor = [
    "\tcommands := []cancellationCommand{",
    '\t\t{method: "Network.enable", params: struct{}{}},',
    '\t\t{method: "Runtime.enable", params: struct{}{}},',
    '\t\t{method: "Runtime.addBinding", params: map[string]string{"name": keepaliveBinding}},',
    "\t}",
  ].join("\n");
  const tokenAnchor = "\t\treturn c.tracker.Start(paused.NetworkID)";

  if (countOccurrences(sourceText, importAnchor) !== 1) {
    fail("Wails source import anchor mismatch");
  }
  if (countOccurrences(sourceText, commandAnchor) !== 1) {
    fail("Wails source enableSession anchor mismatch");
  }
  if (countOccurrences(sourceText, tokenAnchor) !== 1) {
    fail("Wails source requestToken anchor mismatch");
  }

  let patched = sourceText.replace(
    importAnchor,
    '\t"fmt"\n\t"os"\n\t"strings"',
  );
  patched = patched.replace(
    commandAnchor,
    [
      "\tcommands := []cancellationCommand{",
      '\t\t{method: "Runtime.enable", params: struct{}{}},',
      '\t\t{method: "Runtime.addBinding", params: map[string]string{"name": keepaliveBinding}},',
      "\t}",
      `\tif os.Getenv("${EXPERIMENT_ENV}") != "1" {`,
      '\t\tcommands = append([]cancellationCommand{{method: "Network.enable", params: struct{}{}}}, commands...)',
      "\t}",
    ].join("\n"),
  );
  patched = patched.replace(
    tokenAnchor,
    [
      "\t\trequestID := paused.NetworkID",
      `\t\tif requestID == "" && os.Getenv("${EXPERIMENT_ENV}") == "1" {`,
      '\t\t\trequestID = "fetch:" + paused.RequestID',
      "\t\t}",
      "\t\treturn c.tracker.Start(requestID)",
    ].join("\n"),
  );

  if (!patched.includes(`if os.Getenv("${EXPERIMENT_ENV}") != "1"`)) {
    fail("Wails source default Network.enable gate was not generated");
  }
  if (!patched.includes(`requestID = "fetch:" + paused.RequestID`)) {
    fail("Wails source Fetch fallback was not generated");
  }
  return patched;
}

function runGo(args, options = {}) {
  const result = spawnSync("go", args, {
    cwd: options.cwd,
    env: options.env,
    encoding: "utf8",
    maxBuffer: 16 * 1024 * 1024,
    shell: false,
  });
  if (result.error) {
    fail(`go ${args[0] || ""} failed to start: ${result.error.message}`);
  }
  if (result.status !== 0) {
    const detail = String(result.stderr || result.stdout || "").trim();
    fail(`go ${args[0] || ""} failed${detail ? `: ${detail}` : ""}`);
  }
  return result.stdout;
}

export function locateWailsModule(root = repositoryRoot()) {
  const output = runGo(["list", "-m", "-json", MODULE_PATH], {
    cwd: root,
    env: process.env,
  });
  let moduleInfo;
  try {
    moduleInfo = JSON.parse(output);
  } catch (error) {
    fail(`go list returned invalid module metadata: ${error.message}`);
  }
  if (!moduleInfo.Dir) fail("go list did not return a Wails module directory");
  const sourcePath = resolve(moduleInfo.Dir, SOURCE_RELATIVE_PATH);
  if (!existsSync(sourcePath) || !lstatSync(sourcePath).isFile()) {
    fail(`Wails source file is missing: ${sourcePath}`);
  }
  const sourceText = readFileSync(sourcePath, "utf8");
  const validated = validateModuleInfo(moduleInfo, sourcePath, sourceText);
  return { moduleInfo, sourcePath, sourceText, ...validated };
}

function parseOptionValue(argument, name, argv, index) {
  const prefix = `${name}=`;
  if (argument.startsWith(prefix)) {
    const value = argument.slice(prefix.length);
    if (!value) fail(`${name} requires a value`);
    return { value, nextIndex: index };
  }
  if (argument === name) {
    const value = argv[index + 1];
    if (!value || value.startsWith("-")) fail(`${name} requires a value`);
    return { value, nextIndex: index + 1 };
  }
  return null;
}

export function parseArgs(argv, root = repositoryRoot()) {
  let arch = DEFAULT_ARCH;
  let output;
  let force = false;
  let prepareOnly = false;
  let help = false;

  for (let index = 0; index < argv.length; index += 1) {
    const argument = argv[index];
    if (argument === "--help" || argument === "-h") {
      help = true;
      continue;
    }
    if (argument === "--force") {
      force = true;
      continue;
    }
    if (argument === "--prepare-only") {
      prepareOnly = true;
      continue;
    }
    const archOption = parseOptionValue(argument, "--arch", argv, index);
    if (archOption) {
      arch = archOption.value;
      index = archOption.nextIndex;
      continue;
    }
    const outputOption = parseOptionValue(argument, "--output", argv, index);
    if (outputOption) {
      output = outputOption.value;
      index = outputOption.nextIndex;
      continue;
    }
    fail(`unknown argument: ${argument}`);
  }

  if (!ALLOWED_ARCHES.has(arch)) {
    fail(`unsupported Windows architecture: ${arch}; choose amd64 or arm64`);
  }
  const resolvedOutput = resolve(
    root,
    output ||
      join(
        "bin",
        "memory-diagnostics",
        `qterm-network-experiment-windows-${arch}.exe`,
      ),
  );
  return { arch, output: resolvedOutput, force, prepareOnly, help };
}

function assertOutputAvailable(path, force) {
  if (!existsSync(path)) return;
  const stat = lstatSync(path);
  if (!stat.isFile()) fail(`output exists and is not a regular file: ${path}`);
  if (!force) fail(`output already exists; pass --force to overwrite: ${path}`);
}

function writeJson(path, value) {
  writeFileSync(path, `${JSON.stringify(value, null, 2)}\n`, "utf8");
}

function goPath(path) {
  return path.replaceAll("\\", "/");
}

function goQuotedPath(path) {
  return JSON.stringify(goPath(path));
}

export function makeTemporaryModfile(goModText, modulePath, replacementDir) {
  const replacePrefix = `replace ${modulePath} =>`;
  if (goModText.includes(replacePrefix)) {
    fail(`temporary modfile already contains a replacement for ${modulePath}`);
  }
  return `${goModText.trimEnd()}\n\nreplace ${modulePath} => ${goQuotedPath(replacementDir)}\n`;
}

export function prepareTemporaryModule({
  root,
  moduleInfo,
  patchedSource,
  workdir,
}) {
  const moduleCopyPath = join(workdir, "wails-v3");
  const copiedSourcePath = join(moduleCopyPath, SOURCE_RELATIVE_PATH);
  const sourceText = readFileSync(moduleInfo.sourcePath, "utf8");

  cpSync(moduleInfo.moduleInfo.Dir, moduleCopyPath, { recursive: true });
  if (!existsSync(copiedSourcePath) || !lstatSync(copiedSourcePath).isFile()) {
    fail(`copied Wails source file is missing: ${copiedSourcePath}`);
  }
  const copiedSourceText = readFileSync(copiedSourcePath, "utf8");
  if (
    sha256Text(copiedSourceText) !== moduleInfo.sourceSha256 ||
    sha256Text(sourceText) !== moduleInfo.sourceSha256
  ) {
    fail("Wails source changed while creating the temporary module copy");
  }

  chmodSync(copiedSourcePath, 0o644);
  writeFileSync(copiedSourcePath, patchedSource, "utf8");

  const temporaryModfilePath = join(workdir, GO_MOD_FILENAME);
  const temporarySumfilePath = join(workdir, GO_SUM_FILENAME);
  const rootModfilePath = join(root, GO_MOD_FILENAME);
  const rootSumfilePath = join(root, GO_SUM_FILENAME);
  if (!existsSync(rootModfilePath) || !existsSync(rootSumfilePath)) {
    fail("project go.mod/go.sum are required for the temporary modfile build");
  }
  const temporaryModfile = makeTemporaryModfile(
    readFileSync(rootModfilePath, "utf8"),
    MODULE_PATH,
    moduleCopyPath,
  );
  copyFileSync(rootSumfilePath, temporarySumfilePath);
  writeFileSync(temporaryModfilePath, temporaryModfile, "utf8");

  return {
    moduleCopyPath,
    copiedSourcePath,
    temporaryModfilePath,
    temporarySumfilePath,
    replacementDir: goPath(moduleCopyPath),
    temporaryModfileSha256: sha256Text(temporaryModfile),
    temporarySumfileSha256: sha256Text(
      readFileSync(temporarySumfilePath, "utf8"),
    ),
    patchedSourceSha256: sha256Text(patchedSource),
  };
}

function usage() {
  return [
    "Node.js >= 22. Usage:",
    "  node tools/memory-diagnostics/build-network-experiment.mjs [options]",
    "",
    "Options:",
    "  --arch <amd64|arm64>  Windows target architecture (default: amd64)",
    "  --output <path>       output executable (default: bin/memory-diagnostics/qterm-network-experiment-windows-amd64.exe)",
    "  --prepare-only        generate and retain the temporary Wails copy/modfile without compiling",
    "  --force               allow overwriting an existing executable/provenance file",
    "  --help                show this help",
    "",
    `The generated binary changes behavior only when ${EXPERIMENT_ENV}=1 is set.`,
    `For a comparable run also set ${MAINTENANCE_ENV}=0.`,
    EXPERIMENT_WARNING,
  ].join("\n");
}

export function buildExperiment(options) {
  const root = repositoryRoot();
  const moduleInfo = locateWailsModule(root);
  const patchedSource = patchWailsSource(moduleInfo.sourceText);
  const workdir = mkdtempSync(join(tmpdir(), "qterm-network-experiment-"));
  const temporaryModule = prepareTemporaryModule({
    root,
    moduleInfo,
    patchedSource,
    workdir,
  });
  const buildArgs = [
    "build",
    "-modfile",
    temporaryModule.temporaryModfilePath,
    "-tags",
    "production",
    "-trimpath",
    "-buildvcs=false",
    `-ldflags=${EXPERIMENT_LDFLAGS}`,
    "-o",
    options.output,
    ".",
  ];
  const provenance = {
    schemaVersion: 1,
    tool: "tools/memory-diagnostics/build-network-experiment.mjs",
    generatedAt: new Date().toISOString(),
    target: { goos: "windows", goarch: options.arch },
    module: {
      path: MODULE_PATH,
      version: moduleInfo.version,
      originalModuleDir: moduleInfo.moduleInfo.Dir,
      originalSourcePath: moduleInfo.sourcePath,
      sourceSha256: moduleInfo.sourceSha256,
    },
    patch: {
      patchedSourcePath: temporaryModule.copiedSourcePath,
      patchedSourceSha256: temporaryModule.patchedSourceSha256,
      method: "temporary module copy plus go.mod replace",
    },
    temporaryModule: {
      moduleCopyPath: temporaryModule.moduleCopyPath,
      replacementDir: temporaryModule.replacementDir,
      modfilePath: temporaryModule.temporaryModfilePath,
      modfileSha256: temporaryModule.temporaryModfileSha256,
      sumfilePath: temporaryModule.temporarySumfilePath,
      sumfileSha256: temporaryModule.temporarySumfileSha256,
    },
    build: {
      args: buildArgs,
      ldflags: EXPERIMENT_LDFLAGS,
      tags: ["production"],
      cgoEnabled: "0",
    },
    behavior: {
      experimentEnv: EXPERIMENT_ENV,
      maintenanceEnv: MAINTENANCE_ENV,
      enabledWhen: `${EXPERIMENT_ENV}=1`,
      recommendedRunEnvironment: `${EXPERIMENT_ENV}=1 ${MAINTENANCE_ENV}=0`,
      defaultBehavior:
        "Network.enable remains enabled; Wails behavior is unchanged",
      warning: EXPERIMENT_WARNING,
    },
  };
  const workProvenancePath = join(workdir, "provenance.json");
  writeJson(workProvenancePath, provenance);

  if (options.prepareOnly) {
    return {
      workdir,
      temporaryModule,
      buildArgs,
      provenancePath: workProvenancePath,
      output: null,
      provenance,
    };
  }

  assertOutputAvailable(options.output, options.force);
  const provenancePath = `${options.output}.provenance.json`;
  assertOutputAvailable(provenancePath, options.force);
  mkdirSync(dirname(options.output), { recursive: true });
  const env = {
    ...process.env,
    GOOS: "windows",
    GOARCH: options.arch,
    CGO_ENABLED: "0",
    GOWORK: "off",
  };
  runGo(buildArgs, { cwd: root, env });
  writeJson(provenancePath, provenance);
  return {
    workdir,
    temporaryModule,
    buildArgs,
    provenancePath,
    output: options.output,
    provenance,
  };
}

function main() {
  try {
    const options = parseArgs(process.argv.slice(2));
    if (options.help) {
      console.log(usage());
      return;
    }
    const result = buildExperiment(options);
    console.log(
      `Temporary Wails module retained at: ${result.temporaryModule.moduleCopyPath}`,
    );
    console.log(
      `Temporary modfile: ${result.temporaryModule.temporaryModfilePath}`,
    );
    console.log(`Provenance: ${result.provenancePath}`);
    console.log(`Build argv: ${JSON.stringify(["go", ...result.buildArgs])}`);
    if (result.output) {
      console.log(
        `Windows ${options.arch} experiment binary: ${result.output}`,
      );
    } else {
      console.log("Prepare-only mode: no executable was built.");
    }
    console.log(
      `Recommended environment: ${EXPERIMENT_ENV}=1 ${MAINTENANCE_ENV}=0`,
    );
    console.log(`Warning: ${EXPERIMENT_WARNING}`);
  } catch (error) {
    console.error(`[network-experiment] ERROR: ${error.message}`);
    process.exitCode = 1;
  }
}

if (
  process.argv[1] &&
  resolve(process.argv[1]) === fileURLToPath(import.meta.url)
) {
  main();
}

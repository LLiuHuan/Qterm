#!/usr/bin/env node

import { spawnSync } from "node:child_process";
import {
  chmodSync,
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

import {
  ALLOWED_ARCHES,
  DEFAULT_ARCH,
  MODULE_PATH,
  REQUIRED_VERSION,
  locateWailsModule,
  prepareTemporaryModule,
  repositoryRoot,
  sha256Text,
} from "./build-network-experiment.mjs";
import {
  EXPECTED_WORKER_SOURCE_SHA256,
  patchWorkerForwardingSource,
} from "./patch-worker-forwarding.mjs";

export { MODULE_PATH, REQUIRED_VERSION, EXPECTED_WORKER_SOURCE_SHA256 };

export const WORKER_SOURCE_RELATIVE_PATH = join(
  "pkg",
  "application",
  "worker_forwarding_windows.js",
);
export const LOOPBACK_BUILD_LDFLAGS =
  "-w -s -H windowsgui -X changeme/internal/app.windowsLoopbackBuild=1";
export const LOOPBACK_TOKEN_HEADER = "X-Qterm-Loopback-Token";

const LOOPBACK_WARNING =
  "仅用于 Windows 请求生命周期验证；候选构建要求 app 装配认证 loopback transport，未完成 Windows 长时间实机验收。";

function fail(message) {
  throw new Error(message);
}

function replaceOnce(source, anchor, replacement, label) {
  const count = source.split(anchor).length - 1;
  if (count !== 1)
    fail(`${label} anchor mismatch: expected one occurrence, got ${count}`);
  return source.replace(anchor, replacement);
}

export function validateWorkerForwardingSource(sourcePath, sourceText) {
  if (!existsSync(sourcePath) || !lstatSync(sourcePath).isFile()) {
    fail(`Wails worker forwarding source is missing: ${sourcePath}`);
  }
  const sourceSha256 = sha256Text(sourceText);
  if (sourceSha256 !== EXPECTED_WORKER_SOURCE_SHA256) {
    fail(
      `Wails worker forwarding source hash mismatch: expected ${EXPECTED_WORKER_SOURCE_SHA256}, got ${sourceSha256}`,
    );
  }
  return sourceSha256;
}

export function locateLoopbackModule(root = repositoryRoot()) {
  const moduleInfo = locateWailsModule(root);
  const workerSourcePath = resolve(
    moduleInfo.moduleInfo.Dir,
    WORKER_SOURCE_RELATIVE_PATH,
  );
  const workerSourceText = readFileSync(workerSourcePath, "utf8");
  const workerSourceSha256 = validateWorkerForwardingSource(
    workerSourcePath,
    workerSourceText,
  );
  return {
    ...moduleInfo,
    workerSourcePath,
    workerSourceText,
    workerSourceSha256,
  };
}

function loopbackPrelude() {
  return `
type loopbackAuthProvider interface {
\tWailsLoopbackAuth() (string, string)
}

type loopbackTransportConfig struct {
\torigin   string
\ttoken    string
\twindowID string
}

// 目标和秘密只来自进程内认证服务；不接受其他网卡、端口范围外或带路径的来源。
func newLoopbackTransportConfig(origin, token string, windowID uint) (*loopbackTransportConfig, error) {
\tparsed, err := url.Parse(origin)
\tif err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.Port() == "" ||
\t\tparsed.User != nil || parsed.Path != "" || parsed.RawPath != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.ForceQuery || origin != "http://"+parsed.Host {
\t\treturn nil, errors.New("invalid loopback transport origin")
\t}
\tport, err := strconv.Atoi(parsed.Port())
\tif err != nil || port < 1 || port > 65535 || parsed.Host != "127.0.0.1:"+parsed.Port() {
\t\treturn nil, errors.New("invalid loopback transport port")
\t}
\tif len(token) != 64 {
\t\treturn nil, errors.New("invalid loopback transport token")
\t}
\tif _, err := hex.DecodeString(token); err != nil {
\t\treturn nil, errors.New("invalid loopback transport token")
\t}
\treturn &loopbackTransportConfig{
\t\torigin:   origin,
\t\ttoken:    token,
\t\twindowID: strconv.FormatUint(uint64(windowID), 10),
\t}, nil
}
`;
}

function loopbackEnableBlock() {
  return `
\tif c.loopback != nil {
\t\tcommands := []cancellationCommand{}
\t\tif session == "" {
\t\t\tcommands = append(commands, cancellationCommand{method: "Fetch.enable", params: map[string]any{"patterns": []map[string]string{
\t\t\t\t{"urlPattern": "http://wails.localhost/*", "requestStage": "Request"},
\t\t\t}}})
\t\t} else {
\t\t\tcommands = append(commands,
\t\t\t\tcancellationCommand{method: "Runtime.enable", params: struct{}{}},
\t\t\t\tcancellationCommand{method: "Runtime.evaluate", params: map[string]string{"expression": workerForwardingScript}, validateEval: true},
\t\t\t)
\t\t}
\t\tcommands = append(commands, cancellationCommand{method: "Target.setAutoAttach", params: map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}})
\t\tc.configure(session, commands, done)
\t\treturn
\t}
`;
}

function loopbackHelpers() {
  return `
// 原始来源继续固定为 Wails，只替换网络目标，保留转义路径和查询字节。
func (c *windowsRequestCancellation) validateLoopbackURL(raw string) (string, error) {
\tparsed, err := url.ParseRequestURI(raw)
\tif err != nil || parsed.Scheme != "http" || parsed.Host != "wails.localhost" || parsed.User != nil || parsed.Fragment != "" {
\t\treturn "", errors.New("invalid Wails asset request URL")
\t}
\tpath := parsed.EscapedPath()
\tif path == "" {
\t\tpath = "/"
\t}
\tif parsed.ForceQuery || parsed.RawQuery != "" {
\t\tpath += "?" + parsed.RawQuery
\t}
\treturn c.loopback.origin + path, nil
}

func isLoopbackForwardHeader(name string) bool {
\tlower := strings.ToLower(strings.TrimSpace(name))
\treturn lower == "host" || strings.HasPrefix(lower, ":") || lower == strings.ToLower(loopbackTokenHeader) ||
\t\tlower == strings.ToLower(webview.RequestIDHeader) || lower == "x-wails-window-id"
}

func (c *windowsRequestCancellation) failPausedLoopbackRequest(session, requestID string) {
\tif requestID == "" {
\t\treturn
\t}
\tc.call(session, "Fetch.failRequest", map[string]string{"requestId": requestID, "errorReason": "Aborted"}, func(error) {})
}

// 原生窗口身份覆盖页面输入；认证头不进入页面脚本，也不保留每请求 tracker 状态。
func (c *windowsRequestCancellation) resumeLoopbackRequest(session string, paused pausedWebRequest) error {
\ttargetURL, err := c.validateLoopbackURL(paused.Request.URL)
\tif err != nil {
\t\tc.failPausedLoopbackRequest(session, paused.RequestID)
\t\treturn nil
\t}
\theaders := make([]requestHeader, 0, len(paused.Request.Headers)+2)
\tfor name, value := range paused.Request.Headers {
\t\tif !isLoopbackForwardHeader(name) {
\t\t\theaders = append(headers, requestHeader{Name: name, Value: value})
\t\t}
\t}
\theaders = append(headers,
\t\trequestHeader{Name: loopbackTokenHeader, Value: c.loopback.token},
\t\trequestHeader{Name: "X-Wails-Window-Id", Value: c.loopback.windowID},
\t)
\tc.call(session, "Fetch.continueRequest", map[string]any{"requestId": paused.RequestID, "url": targetURL, "headers": headers}, func(err error) {
\t\tif err != nil {
\t\t\tc.failPausedLoopbackRequest(session, paused.RequestID)
\t\t\tglobalApplication.error("resuming Windows loopback request failed: %v", err)
\t\t}
\t})
\treturn nil
}
`;
}

export function patchWailsSource(sourceText) {
  const importAnchor = '\t"encoding/json"\n\t"fmt"\n\t"strings"';
  const typeAnchor = 'const keepaliveFragment = "&__wails_keepalive="\n';
  const structAnchor =
    "\tscriptID        string\n\tkeepaliveOwners map[string]keepaliveOwner\n";
  const commandAnchor = "\toptional bool\n}";
  const enableAnchor =
    "func (c *windowsRequestCancellation) enableSession(session string, done func(error)) {\n";
  const configureAnchor =
    "func (c *windowsRequestCancellation) configure(session string, commands []cancellationCommand, done func(error)) {";
  const pausedURLAnchor =
    '\tRequest   struct {\n\t\tHeaders     map[string]string `json:"headers"`';
  const resumeAnchor =
    "func (c *windowsRequestCancellation) resumeRequest(session, data string) error {\n";
  const startAnchor =
    "\tc := &windowsRequestCancellation{chromium: w.chromium, tracker: webview.NewRequestTracker(globalApplication.Context())}";
  const closeAnchor = '\tif c.scriptID != "" {';

  if (!sourceText.includes("workerForwardingScript"))
    fail("Wails worker forwarding reference is missing");
  let patched = replaceOnce(
    sourceText,
    importAnchor,
    '\t"encoding/hex"\n\t"encoding/json"\n\t"errors"\n\t"fmt"\n\t"net/url"\n\t"strconv"\n\t"strings"',
    "Wails import",
  );
  patched = replaceOnce(
    patched,
    typeAnchor,
    `${typeAnchor}${loopbackPrelude()}`,
    "loopback type",
  );
  patched = replaceOnce(
    patched,
    structAnchor,
    "\tscriptID        string\n\tloopback         *loopbackTransportConfig\n\tkeepaliveOwners map[string]keepaliveOwner\n",
    "request cancellation fields",
  );
  patched = replaceOnce(
    patched,
    startAnchor,
    `\tvar loopback *loopbackTransportConfig
\tif provider, ok := globalApplication.options.Transport.(loopbackAuthProvider); ok {
\t\ttargetOrigin, token := provider.WailsLoopbackAuth()
\t\tvar err error
\t\tloopback, err = newLoopbackTransportConfig(targetOrigin, token, w.parent.id)
\t\tif err != nil {
\t\t\tglobalApplication.fatal("Windows loopback transport configuration failed")
\t\t\treturn
\t\t}
\t}
\tc := &windowsRequestCancellation{chromium: w.chromium, tracker: webview.NewRequestTracker(globalApplication.Context()), loopback: loopback}`,
    "loopback startup",
  );
  const setupFailureAnchor =
    '\t\tif err != nil {\n\t\t\tglobalApplication.error("Windows request cancellation unavailable: %v", err)\n\t\t\tc.close()\n\t\t}';
  patched = replaceOnce(
    patched,
    setupFailureAnchor,
    '\t\tif err != nil {\n\t\t\tc.close()\n\t\t\tif c.loopback != nil {\n\t\t\t\tglobalApplication.fatal("Windows loopback transport initialization failed")\n\t\t\t\treturn\n\t\t\t}\n\t\t\tglobalApplication.error("Windows request cancellation unavailable: %v", err)\n\t\t}',
    "loopback setup failure",
  );
  patched = replaceOnce(
    patched,
    commandAnchor,
    "\toptional         bool\n\tvalidateEval     bool\n}",
    "cancellation command",
  );
  patched = replaceOnce(
    patched,
    enableAnchor,
    `${enableAnchor}${loopbackEnableBlock()}`,
    "loopback session",
  );
  const configureEndAnchor =
    "func (c *windowsRequestCancellation) subscribe() error {";
  const configureStart = patched.indexOf(configureAnchor);
  const configureEnd = patched.indexOf(configureEndAnchor, configureStart);
  if (configureStart < 0 || configureEnd < 0)
    fail("configure function range mismatch");
  const configureReplacement = `func (c *windowsRequestCancellation) configure(session string, commands []cancellationCommand, done func(error)) {
\tif len(commands) == 0 {
\t\tdone(nil)
\t\treturn
\t}
\tcall := c.call
\tif commands[0].validateEval {
\t\tcall = c.callValidated
\t}
\tcall(session, commands[0].method, commands[0].params, func(err error) {
\t\tif err != nil {
\t\t\tif !commands[0].optional {
\t\t\t\tdone(err)
\t\t\t\treturn
\t\t\t}
\t\t\tglobalApplication.error("Windows request cancellation (%s): %v", commands[0].method, err)
\t\t}
\t\tc.configure(session, commands[1:], done)
\t})
}

func (c *windowsRequestCancellation) callValidated(session, method string, params any, done func(error)) {
\tif c.closed {
\t\treturn
\t}
\tdata, err := json.Marshal(params)
\tif err != nil {
\t\tdone(err)
\t\treturn
\t}
\terr = c.chromium.CallDevToolsForSession(session, method, string(data), func(result string, err error) {
\t\tif err == nil {
\t\t\tvar response struct{ ExceptionDetails json.RawMessage \`json:"exceptionDetails"\` }
\t\t\tif unmarshalErr := json.Unmarshal([]byte(result), &response); unmarshalErr != nil {
\t\t\t\terr = unmarshalErr
\t\t\t} else if len(response.ExceptionDetails) > 0 && string(response.ExceptionDetails) != "null" {
\t\t\t\terr = errors.New("worker forwarding script evaluation failed")
\t\t\t}
\t\t}
\t\tif !c.closed {
\t\t\tdone(err)
\t\t}
\t})
\tif err != nil {
\t\tdone(err)
\t}
}

`;
  patched = `${patched.slice(0, configureStart)}${configureReplacement}${patched.slice(configureEnd)}`;
  patched = replaceOnce(
    patched,
    pausedURLAnchor,
    '\tRequest   struct {\n\t\tURL         string `json:"url"`\n\t\tHeaders     map[string]string `json:"headers"`',
    "paused request URL",
  );
  patched = replaceOnce(
    patched,
    resumeAnchor,
    `${loopbackHelpers()}\n${resumeAnchor}`,
    "loopback helpers",
  );
  patched = replaceOnce(
    patched,
    resumeAnchor,
    `${resumeAnchor}\tif c.loopback != nil {
\t\tvar paused pausedWebRequest
\t\tif err := json.Unmarshal([]byte(data), &paused); err != nil {
\t\t\treturn err
\t\t}
\t\tif paused.RequestID == "" {
\t\t\treturn fmt.Errorf("missing Fetch request ID")
\t\t}
\t\treturn c.resumeLoopbackRequest(session, paused)
\t}
`,
    "loopback request branch",
  );
  patched = replaceOnce(
    patched,
    closeAnchor,
    '\tif c.loopback == nil {\n\t\tif c.scriptID != "" {',
    "legacy close guard",
  );
  const closeCommonAnchor =
    "\t// Detaching also releases workers paused during setup.";
  patched = replaceOnce(
    patched,
    closeCommonAnchor,
    `\t}\n${closeCommonAnchor}`,
    "close common commands",
  );
  patched = patched.replace(
    typeAnchor,
    `${typeAnchor}const loopbackTokenHeader = "${LOOPBACK_TOKEN_HEADER}"\n`,
  );
  const eventAnchor =
    "func (c *windowsRequestCancellation) subscribe() error {\n\tfor _, event := range []string{";
  const eventStart = patched.indexOf(eventAnchor);
  const eventEnd = patched.indexOf("} {\n", eventStart);
  if (eventStart < 0 || eventEnd < 0) fail("subscription event range mismatch");
  const originalEvents = patched.slice(
    eventStart + eventAnchor.length,
    eventEnd,
  );
  patched =
    patched.slice(0, eventStart) +
    `func (c *windowsRequestCancellation) subscribe() error {
\tevents := []string{${originalEvents}}
\tif c.loopback != nil {
\t\t// HTTP 连接负责取消，不订阅或启用 Network 历史，也无需 keepalive JS 绑定。
\t\tevents = []string{"Fetch.requestPaused", "Target.attachedToTarget", "Target.detachedFromTarget"}
\t}
\tfor _, event := range events {` +
    patched.slice(eventEnd + 3);
  const workerErrorAnchor =
    "\tc.enableSession(target.SessionID, func(err error) {\n\t\tif err != nil {";
  patched = replaceOnce(
    patched,
    workerErrorAnchor,
    `${workerErrorAnchor}
\t\t\tif c.loopback != nil {
\t\t\t\t// 必需的 Worker 路由未配置成功时终止候选，不能恢复未配置的脚本。
\t\t\t\tc.close()
\t\t\t\tglobalApplication.fatal("Windows loopback worker routing initialization failed")
\t\t\t\treturn
\t\t\t}`,
    "loopback worker failure",
  );
  if (!patched.includes("if c.loopback != nil"))
    fail("loopback branch was not generated");
  if (!patched.includes("Fetch.continueRequest"))
    fail("loopback Fetch forwarding was not generated");
  if (!patched.includes("workerForwardingScript"))
    fail("worker forwarding was not retained");
  const formatted = spawnSync("gofmt", [], {
    input: patched,
    encoding: "utf8",
    shell: false,
  });
  if (formatted.error || formatted.status !== 0)
    fail("generated Wails source could not be formatted");
  return formatted.stdout;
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
  if (!ALLOWED_ARCHES.has(arch))
    fail(`unsupported Windows architecture: ${arch}; choose amd64 or arm64`);
  return {
    arch,
    output: resolve(
      root,
      output ||
        join(
          "bin",
          "memory-diagnostics",
          `qterm-loopback-candidate-windows-${arch}.exe`,
        ),
    ),
    force,
    prepareOnly,
    help,
  };
}

function assertOutputAvailable(path, force) {
  if (!existsSync(path)) return;
  if (!lstatSync(path).isFile())
    fail(`output exists and is not a regular file: ${path}`);
  if (!force) fail(`output already exists; pass --force to overwrite: ${path}`);
}

function writeJson(path, value) {
  writeFileSync(path, `${JSON.stringify(value, null, 2)}\n`, "utf8");
}

function runGo(args, options = {}) {
  const result = spawnSync("go", args, {
    cwd: options.cwd,
    env: options.env,
    encoding: "utf8",
    maxBuffer: 16 * 1024 * 1024,
    shell: false,
  });
  if (result.error)
    fail(`go ${args[0] || ""} failed to start: ${result.error.message}`);
  if (result.status !== 0) {
    const detail = String(result.stderr || result.stdout || "").trim();
    fail(`go ${args[0] || ""} failed${detail ? `: ${detail}` : ""}`);
  }
  return result.stdout;
}

export function buildCandidate(options) {
  const root = repositoryRoot();
  const moduleInfo = locateLoopbackModule(root);
  const patchedSource = patchWailsSource(moduleInfo.sourceText);
  const workdir = mkdtempSync(join(tmpdir(), "qterm-loopback-candidate-"));
  const temporaryModule = prepareTemporaryModule({
    root,
    moduleInfo,
    patchedSource,
    workdir,
  });
  const copiedWorkerSourcePath = resolve(
    temporaryModule.moduleCopyPath,
    WORKER_SOURCE_RELATIVE_PATH,
  );
  const copiedWorkerSourceText = readFileSync(copiedWorkerSourcePath, "utf8");
  validateWorkerForwardingSource(
    copiedWorkerSourcePath,
    copiedWorkerSourceText,
  );
  const patchedWorkerSource = patchWorkerForwardingSource(
    copiedWorkerSourceText,
  );
  chmodSync(copiedWorkerSourcePath, 0o644);
  writeFileSync(copiedWorkerSourcePath, patchedWorkerSource, "utf8");
  const buildArgs = [
    "build",
    "-modfile",
    temporaryModule.temporaryModfilePath,
    "-tags",
    "production",
    "-trimpath",
    "-buildvcs=false",
    `-ldflags=${LOOPBACK_BUILD_LDFLAGS}`,
    "-o",
    options.output,
    ".",
  ];
  const provenance = {
    schemaVersion: 1,
    tool: "tools/memory-diagnostics/build-loopback-candidate.mjs",
    generatedAt: new Date().toISOString(),
    target: { goos: "windows", goarch: options.arch },
    module: {
      path: MODULE_PATH,
      version: moduleInfo.version,
      originalSourceSha256: moduleInfo.sourceSha256,
      workerForwardingSourceSha256: moduleInfo.workerSourceSha256,
      expectedWorkerForwardingSourceSha256: EXPECTED_WORKER_SOURCE_SHA256,
    },
    patch: {
      patchedSourceSha256: temporaryModule.patchedSourceSha256,
      method: "temporary Wails module copy plus go.mod replace",
      behavior:
        "Fetch-only transparent forwarding; legacy Network tracking remains unchanged when no loopback provider is configured",
      workerSourcePath: copiedWorkerSourcePath,
      workerSourceSha256: sha256Text(patchedWorkerSource),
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
      ldflags: LOOPBACK_BUILD_LDFLAGS,
      tags: ["production"],
      cgoEnabled: "0",
    },
    behavior: {
      enabledByBuildMarker: "windowsLoopbackBuild=1",
      warning: LOOPBACK_WARNING,
    },
  };
  const workProvenancePath = join(workdir, "provenance.json");
  writeJson(workProvenancePath, provenance);
  if (options.prepareOnly)
    return {
      workdir,
      temporaryModule,
      buildArgs,
      provenancePath: workProvenancePath,
      output: null,
      provenance,
    };
  assertOutputAvailable(options.output, options.force);
  const provenancePath = `${options.output}.provenance.json`;
  assertOutputAvailable(provenancePath, options.force);
  mkdirSync(dirname(options.output), { recursive: true });
  runGo(buildArgs, {
    cwd: root,
    env: {
      ...process.env,
      GOOS: "windows",
      GOARCH: options.arch,
      CGO_ENABLED: "0",
      GOWORK: "off",
    },
  });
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

function usage() {
  return [
    "Node.js >= 22. Usage:",
    "  node tools/memory-diagnostics/build-loopback-candidate.mjs [options]",
    "",
    "Options:",
    "  --arch <amd64|arm64>  Windows target architecture (default: amd64)",
    "  --output <path>       candidate executable path",
    "  --prepare-only        retain the temporary Wails copy/modfile without compiling",
    "  --force               allow overwriting an existing output/provenance file",
    "  --help                show this help",
    "",
    LOOPBACK_WARNING,
  ].join("\n");
}

function main() {
  try {
    const options = parseArgs(process.argv.slice(2));
    if (options.help) {
      console.log(usage());
      return;
    }
    const result = buildCandidate(options);
    console.log(
      `Temporary Wails module retained at: ${result.temporaryModule.moduleCopyPath}`,
    );
    console.log(
      `Temporary modfile: ${result.temporaryModule.temporaryModfilePath}`,
    );
    console.log(`Provenance: ${result.provenancePath}`);
    console.log(`Build argv: ${JSON.stringify(["go", ...result.buildArgs])}`);
    console.log(
      result.output
        ? `Windows ${options.arch} loopback candidate: ${result.output}`
        : "Prepare-only mode: no executable was built.",
    );
    console.log(`Warning: ${LOOPBACK_WARNING}`);
  } catch (error) {
    console.error(`[loopback-candidate] ERROR: ${error.message}`);
    process.exitCode = 1;
  }
}

if (
  process.argv[1] &&
  resolve(process.argv[1]) === fileURLToPath(import.meta.url)
)
  main();

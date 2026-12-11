#!/usr/bin/env node

import { open, mkdir } from "node:fs/promises";
import { resolve, dirname } from "node:path";
import { parseArgs } from "node:util";
import { execFile } from "node:child_process";
import { promisify } from "node:util";

const runFile = promisify(execFile);
const { values } = parseArgs({
  options: {
    port: { type: "string", default: "9222" },
    output: { type: "string" },
    interval: { type: "string", default: "30" },
    samples: { type: "string", default: "1" },
    gc: { type: "boolean", default: false },
    "trace-memory": { type: "boolean", default: false },
    help: { type: "boolean", default: false },
  },
});

if (values.help) {
  console.log(
    "Node.js >= 22. Usage: node collect-memory.mjs [--port 9222] [--samples 1] [--interval 30] [--output memory.jsonl] [--gc] [--trace-memory]",
  );
  process.exit(0);
}

function integer(value, min, max) {
  if (!/^\d+$/.test(value)) throw new Error("INVALID_NUMBER");
  const number = Number(value);
  if (!Number.isSafeInteger(number) || number < min || number > max)
    throw new Error("NUMBER_OUT_OF_RANGE");
  return number;
}

function safeEndpoint(value, port) {
  const url = new URL(value);
  if (
    url.protocol !== "ws:" ||
    !["127.0.0.1", "localhost", "[::1]"].includes(url.hostname) ||
    Number(url.port) !== port ||
    url.username ||
    url.password
  )
    throw new Error("NON_LOCAL_CDP_ENDPOINT");
  return url.href;
}

async function discovery(port, path) {
  const response = await fetch(`http://127.0.0.1:${port}${path}`, {
    signal: AbortSignal.timeout(5000),
    redirect: "error",
  });
  if (!response.ok) throw new Error("CDP_DISCOVERY_FAILED");
  return response.json();
}

async function connect(endpoint, port) {
  const socket = new WebSocket(safeEndpoint(endpoint, port));
  const pending = new Map();
  const listeners = new Map();
  let nextID = 0;
  socket.addEventListener("message", ({ data }) => {
    let message;
    try {
      message = JSON.parse(String(data));
    } catch {
      return;
    }
    if (message.id !== undefined) {
      const call = pending.get(message.id);
      if (!call) return;
      pending.delete(message.id);
      clearTimeout(call.timer);
      if (message.error) call.reject(new Error("CDP_COMMAND_FAILED"));
      else call.resolve(message.result ?? {});
    } else {
      listeners.get(message.method)?.(message.params ?? {});
    }
  });
  socket.addEventListener("close", () => {
    for (const call of pending.values()) {
      clearTimeout(call.timer);
      call.reject(new Error("CDP_CONNECTION_CLOSED"));
    }
    pending.clear();
  });
  await new Promise((resolveOpen, reject) => {
    const timer = setTimeout(() => {
      socket.close();
      reject(new Error("CDP_CONNECT_TIMEOUT"));
    }, 5000);
    socket.addEventListener(
      "open",
      () => {
        clearTimeout(timer);
        resolveOpen();
      },
      { once: true },
    );
    socket.addEventListener(
      "error",
      () => {
        clearTimeout(timer);
        reject(new Error("CDP_CONNECT_FAILED"));
      },
      { once: true },
    );
  });
  return {
    send(method, params = {}) {
      return new Promise((resolveCall, reject) => {
        const id = ++nextID;
        const timer = setTimeout(() => {
          pending.delete(id);
          reject(new Error("CDP_COMMAND_TIMEOUT"));
        }, 10000);
        pending.set(id, { resolve: resolveCall, reject, timer });
        try {
          socket.send(JSON.stringify({ id, method, params }));
        } catch {
          clearTimeout(timer);
          pending.delete(id);
          reject(new Error("CDP_SEND_FAILED"));
        }
      });
    },
    listen(method, callback) {
      listeners.set(method, callback);
    },
    close() {
      socket.close();
      listeners.clear();
    },
  };
}

async function windowsMemory(processInfo) {
  if (process.platform !== "win32") return null;
  const ids = processInfo
    .map(({ id }) => Number(id))
    .filter((id) => Number.isInteger(id) && id > 0 && id <= 2147483647);
  if (!ids.length) return [];

  const script = `Get-Process -Id ${ids.join(",")} -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{pid=$_.Id;privateBytes=$_.PrivateMemorySize64;workingSetBytes=$_.WorkingSet64;handles=$_.HandleCount;threads=$_.Threads.Count} } | ConvertTo-Json -Compress`;
  const { stdout } = await runFile(
    "powershell.exe",
    ["-NoProfile", "-NonInteractive", "-Command", script],
    {
      timeout: 10000,
      maxBuffer: 1024 * 1024,
      windowsHide: true,
    },
  );
  const parsed = JSON.parse(stdout.trim() || "[]");
  return Array.isArray(parsed) ? parsed : [parsed];
}

async function capturePage(target, port, forceGC) {
  const client = await connect(target.webSocketDebuggerUrl, port);
  try {
    if (forceGC) await client.send("HeapProfiler.collectGarbage");
    return {
      targetId: target.id,
      heap: await client.send("Runtime.getHeapUsage"),
      dom: await client.send("Memory.getDOMCounters"),
    };
  } finally {
    client.close();
  }
}

async function memoryTrace(client, path) {
  let resolveComplete;
  const completed = new Promise((resolveEvent) => {
    resolveComplete = resolveEvent;
  });
  client.listen("Tracing.tracingComplete", resolveComplete);
  const file = await open(path, "wx");
  let stream;
  let tracing = false;
  let timer;
  try {
    await client.send("Tracing.start", {
      categories: "disabled-by-default-memory-infra",
      transferMode: "ReturnAsStream",
    });
    tracing = true;
    await client.send("Tracing.requestMemoryDump", {
      levelOfDetail: "detailed",
    });
    await client.send("Tracing.end");
    tracing = false;
    const event = await Promise.race([
      completed,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error("TRACE_TIMEOUT")), 15000);
      }),
    ]);
    clearTimeout(timer);
    stream = event.stream;
    if (!stream) throw new Error("TRACE_STREAM_MISSING");
    let written = 0;
    for (;;) {
      const chunk = await client.send("IO.read", {
        handle: stream,
        size: 65536,
      });
      const buffer = Buffer.from(
        chunk.data,
        chunk.base64Encoded ? "base64" : "utf8",
      );
      written += buffer.length;
      if (written > 64 * 1024 * 1024) throw new Error("TRACE_SIZE_LIMIT");
      await file.writeFile(buffer);
      if (chunk.eof) break;
    }
    return written;
  } finally {
    clearTimeout(timer);
    if (tracing) await client.send("Tracing.end").catch(() => {});
    if (stream)
      await client.send("IO.close", { handle: stream }).catch(() => {});
    await file.close();
  }
}

async function main() {
  const port = integer(values.port, 1024, 65535);
  const samples = integer(values.samples, 1, 100000);
  const interval = integer(values.interval, 1, 3600) * 1000;
  const path = resolve(
    values.output ??
      `qterm-memory-${new Date().toISOString().replaceAll(":", "-")}.jsonl`,
  );
  await mkdir(dirname(path), { recursive: true });
  const file = await open(path, "wx");
  try {
    for (let index = 0; index < samples; index++) {
      const version = await discovery(port, "/json/version");
      const browser = await connect(version.webSocketDebuggerUrl, port);
      try {
        const targets = (await discovery(port, "/json/list")).filter(
          (target) => target.type === "page" && target.webSocketDebuggerUrl,
        );
        const { processInfo } = await browser.send("SystemInfo.getProcessInfo");
        if (!targets.length) throw new Error("NO_PAGE_TARGETS");
        for (const gc of values.gc ? [false, true] : [false]) {
          const pages = [];
          for (const target of targets) {
            try {
              pages.push(await capturePage(target, port, gc));
            } catch {
              pages.push({ targetId: target.id, error: "PAGE_SAMPLE_FAILED" });
            }
          }
          const os = await windowsMemory(processInfo);
          await file.writeFile(
            `${JSON.stringify({ at: new Date().toISOString(), sample: index, phase: gc ? "after-gc" : "natural", browser: version.Browser, processes: processInfo, os, pages })}\n`,
          );
        }
        if (values["trace-memory"] && index === samples - 1) {
          const tracePath = `${path}.trace.json`;
          await memoryTrace(browser, tracePath);
          console.log(`MemoryInfra: ${tracePath}`);
        }
      } finally {
        browser.close();
      }
      console.log(`Sample ${index + 1}/${samples}: ${path}`);
      if (index + 1 < samples)
        await new Promise((resolveWait) => setTimeout(resolveWait, interval));
    }
  } finally {
    await file.close();
  }
}

main().catch(() => {
  console.error(
    "Collection failed. Check Node.js >= 22, the diagnostic port, Qterm process, and a new output filename. Partial output is retained.",
  );
  process.exitCode = 1;
});

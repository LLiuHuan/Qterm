import { chromium } from "@playwright/test";
import { writeFile, mkdir } from "node:fs/promises";
const browser = await chromium.launch({
  channel: process.env.PLAYWRIGHT_CHANNEL || "chrome",
});
try {
  const page = await browser.newPage({
    viewport: { width: 1440, height: 1000 },
  });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript(() => {
    window.__metrics = { draws: 0, lcp: 0, cls: 0, longTasks: [] };
    for (const prototype of [
      WebGLRenderingContext.prototype,
      WebGL2RenderingContext.prototype,
    ]) {
      const draw = prototype.drawArrays;
      prototype.drawArrays = function (...args) {
        window.__metrics.draws++;
        return draw.apply(this, args);
      };
    }
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) window.__metrics.lcp = e.startTime;
    }).observe({ type: "largest-contentful-paint", buffered: true });
    new PerformanceObserver((list) => {
      for (const e of list.getEntries())
        if (!e.hadRecentInput) window.__metrics.cls += e.value;
    }).observe({ type: "layout-shift", buffered: true });
    new PerformanceObserver((list) => {
      for (const e of list.getEntries())
        window.__metrics.longTasks.push({
          start: e.startTime,
          duration: e.duration,
        });
    }).observe({ type: "longtask", buffered: true });
  });
  await page.goto(
    (process.env.SITE_TEST_URL || "http://127.0.0.1:4176") + "/docs/en/",
  );
  await page.waitForTimeout(1000);
  async function sample() {
    const before = await page.evaluate(() => window.__metrics.draws);
    await page.waitForTimeout(1000);
    return (await page.evaluate(() => window.__metrics.draws)) - before;
  }
  const visibleDrawsPerSecond = await sample();
  const initialViewport = await page.evaluate(() => ({
    lcp: window.__metrics.lcp,
    cls: window.__metrics.cls,
  }));
  await page.locator(".lumen-footer").scrollIntoViewIfNeeded();
  await page.waitForTimeout(150);
  const offscreenDrawsPerSecond = await sample();
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.evaluate(() => scrollTo(0, 0));
  await page.waitForTimeout(150);
  const reducedDrawsPerSecond = await sample();
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.evaluate(() => {
    Object.defineProperty(document, "hidden", {
      configurable: true,
      get: () => true,
    });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await page.waitForTimeout(150);
  const hiddenDrawsPerSecond = await sample();
  const metrics = await page.evaluate(() => ({
    ...window.__metrics,
    resources: performance
      .getEntriesByType("resource")
      .map((r) => ({
        name: r.name,
        encodedBytes: r.encodedBodySize,
        duration: r.duration,
      })),
  }));
  const result = {
    environment:
      "Local macOS headless Chrome; desktop 1440x1000; unthrottled; 1-second draw-call samples. Hidden state is a controlled visibility-event probe.",
    visibleDrawsPerSecond,
    offscreenDrawsPerSecond,
    reducedDrawsPerSecond,
    hiddenDrawsPerSecond,
    initialViewport,
    metrics,
    errors,
  };
  const outputDir = process.env.METRICS_DIR || "output/v9/performance";
  await mkdir(outputDir, { recursive: true });
  await writeFile(
    `${outputDir}/browser-metrics.json`,
    JSON.stringify(result, null, 2) + "\n",
  );
  console.log(
    JSON.stringify({
      visibleDrawsPerSecond,
      offscreenDrawsPerSecond,
      reducedDrawsPerSecond,
      hiddenDrawsPerSecond,
      initialLcp: initialViewport.lcp,
      initialCls: initialViewport.cls,
      longTasks: metrics.longTasks.length,
      errors,
    }),
  );
} finally {
  await browser.close();
}

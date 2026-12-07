import { chromium } from "@playwright/test";
import { readFile, mkdir } from "node:fs/promises";
const outputDir = process.env.CAPTURE_DIR || "output/v9/review";
const base = process.env.SITE_TEST_URL || "http://127.0.0.1:4176";
const browser = await chromium.launch({
  channel: process.env.PLAYWRIGHT_CHANNEL || "chrome",
});
try {
  const page = await browser.newPage({
    viewport: { width: 1200, height: 630 },
  });
  const icon = (await readFile("docs/public/product/qterm-icon.png")).toString(
    "base64",
  );
  await page.setContent(
    `<html><body style="margin:0;background:#08090e;color:#eceef6;font-family:system-ui"><main style="box-sizing:border-box;height:630px;padding:72px 80px;border:1px solid #313441;background-image:radial-gradient(#303245 1px,transparent 1px);background-size:22px 22px"><div style="display:flex;gap:18px;align-items:center;font-size:30px;letter-spacing:4px"><img src="data:image/png;base64,${icon}" width="60" height="60">QTERM</div><h1 style="font-size:66px;line-height:1.15;letter-spacing:-3px;font-weight:500;margin:80px 0 28px">Your remote workspace.<br>One continuous flow.</h1><p style="color:#a0a9c1;font-size:22px">SSH · SFTP · RDP &nbsp; / &nbsp; macOS · Windows · Linux</p><div style="width:180px;height:3px;background:linear-gradient(90deg,#8b83dc,#44b7ed);margin-top:42px"></div></main></body></html>`,
  );
  await page.screenshot({ path: "docs/public/social-card.png" });
  await mkdir(outputDir, { recursive: true });
  for (const scheme of ["dark", "light"]) {
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.emulateMedia({ reducedMotion: "reduce", colorScheme: scheme });
    await page.addInitScript(
      (value) => localStorage.setItem("vitepress-theme-appearance", value),
      scheme,
    );
    await page.goto(`${base}/docs/en/`);
    await page.screenshot({ path: `${outputDir}/hero-${scheme}.png` });
    for (const selector of [
      ".qt-product",
      ".qt-capabilities",
      ".qt-journey",
      ".qt-workflows",
      ".qt-personalization",
      ".section-faq-lumen",
      ".lumen-footer",
    ]) {
      await page.locator(selector).scrollIntoViewIfNeeded();
      if (selector === ".qt-product")
        await page.locator(".qt-product img").evaluate((img) => img.decode());
      await page.screenshot({
        path: `${outputDir}/${selector.slice(1)}-${scheme}.png`,
      });
    }
    await page
      .getByRole("button", { name: "Terminal & files", exact: true })
      .click();
    await page.locator(".qt-product").scrollIntoViewIfNeeded();
    await page.locator(".qt-product img").evaluate((img) => img.decode());
    await page.screenshot({ path: `${outputDir}/actual-app-${scheme}.png` });
  }
  console.log("Saved social card and dark/light section review captures.");
} finally {
  await browser.close();
}

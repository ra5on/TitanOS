// 1.51 (owner's photo 29.11.2026 on 1.50: on the iPhone the composer of the
// Agent stood a good bit above the keyboard). Newer iOS makes the window as
// low as the visual viewport when the keyboard opens; the Agent then kept
// the gap for the home bar. Here a stand-in visual viewport plays that iOS:
// with the keyboard both heights shrink, and the composer must sit on it.
//   UI_URL=http://127.0.0.1:5291 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-agent-keyboard-151.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5291";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);
let failed = 0;
async function test(name, run) {
  try {
    await run();
    console.log(`ok - ${name}`);
  } catch (err) {
    failed++;
    console.log(`not ok - ${name}`);
    console.log(err?.stack ?? err);
  }
}

for (const shrinks of [true, false]) {
  await test(`keyboard open (${shrinks ? "window shrinks too, newer iOS" : "only the visual viewport"}): the composer sits on it`, async () => {
    const { ctx, page } = await fixture("owner", "graphit", 390, "de", {
      serviceWorkers: "block",
      reducedMotion: "reduce",
      isMobile: true,
      hasTouch: true,
      viewport: { width: 390, height: 844 },
    });
    await ctx.addInitScript(() => {
      const vv = new EventTarget();
      let h = 844;
      Object.defineProperties(vv, {
        height: { get: () => h },
        width: { get: () => 390 },
        offsetTop: { get: () => 0 },
        offsetLeft: { get: () => 0 },
        scale: { get: () => 1 },
      });
      let inner = 844;
      Object.defineProperty(window, "visualViewport", { get: () => vv });
      Object.defineProperty(window, "innerHeight", {
        get: () => inner,
        configurable: true,
      });
      window.__kb = (open, shrinks) => {
        h = open ? 470 : 844;
        inner = open && shrinks ? 470 : 844;
        vv.dispatchEvent(new Event("resize"));
      };
    });
    await page.goto(base + "/agent");
    const input = page.locator(".pa-compose textarea").first();
    await input.waitFor({ timeout: 20000 });
    const root = page.locator("html");
    assert.ok(
      !(await root.getAttribute("class"))?.includes("pa-keyboard"),
      "keyboard class before typing",
    );
    await input.focus();
    await page.evaluate((s) => window.__kb(true, s), shrinks);
    await page.waitForTimeout(100);
    assert.ok(
      (await root.getAttribute("class"))?.includes("pa-keyboard"),
      "no keyboard class with the keyboard open",
    );
    const pad = await page
      .locator(".pa-compose")
      .first()
      .evaluate((el) => getComputedStyle(el).paddingBottom);
    assert.equal(pad, "8px", "the composer keeps the home-bar gap");
    const bottom = await page
      .locator("main:has(> .pa-shell)")
      .evaluate((el) => el.getBoundingClientRect().bottom);
    assert.ok(
      Math.abs(bottom - 470) <= 1,
      `the Agent ends at the keyboard (${bottom})`,
    );
    await input.blur();
    await page.evaluate((s) => window.__kb(false, s), shrinks);
    await page.waitForTimeout(100);
    assert.ok(
      !(await root.getAttribute("class"))?.includes("pa-keyboard"),
      "keyboard class after closing",
    );
    await ctx.close();
  });
}

await browser.close();
if (errors.length) console.log("page errors:", errors.slice(0, 5));
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);

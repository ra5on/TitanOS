// 1.48 (§131, owner 29.11.2026): the phone's pages lie on the wallpaper like
// the home screen (glass), not on solid panels; the file grid shows whole
// names that break only after their separators ("Alicia&|Patrick", never
// "Alicia&Patri|ck", no "Wärmebi…"). Graphit and hell, 390 px.
//   UI_URL=http://127.0.0.1:5278 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-phone-glass-148.mjs
import assert from "node:assert/strict";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5278";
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
const NAMES = [
  "3D Druck",
  "Alicia&Patrick",
  "Automator",
  "Backup",
  "Desktop",
  "Documents",
  "Downloads",
  "KK-KM",
  "KK-KM Wärmebilanz Heizung 2025",
  "Numbers",
  "Pages",
  "RPI",
  "TextEdit",
  "Trust",
  "VW Golf Variant",
  "Youtube",
];
async function phone(theme, style = "glass") {
  const made = await fixture("owner", theme, 390, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    isMobile: true,
    hasTouch: true,
    viewport: { width: 390, height: 844 },
  });
  made.data.prefs.appearance = {
    ...(made.data.prefs.appearance ?? {}),
    theme,
    style,
  };
  made.data.prefs.fileviews = { default: "grid", folders: [] };
  await made.ctx.route("**/api/v1/files/list?**", (route) =>
    route.fulfill({
      json: NAMES.map((name) => ({
        name,
        dir: true,
        size: 0,
        modified: "2026-11-28T20:00:00Z",
      })),
    }),
  );
  return made;
}
/** Large panels inside the page whose background is (nearly) solid. */
const solidPanels = (page) =>
  page.evaluate(() => {
    const out = [];
    for (const el of document.querySelectorAll("main *")) {
      if (
        el.closest(
          ".notice-warn, .notice-error, .notice-ok, .win-toolbar, dialog, [role=menu]",
        )
      )
        continue;
      const r = el.getBoundingClientRect();
      if (r.width < 150 || r.height < 60) continue;
      const bg = getComputedStyle(el).backgroundColor;
      const n = bg.match(/[\d.]+/g);
      if (!n) continue;
      const alpha = n.length >= 4 ? Number(n[3]) : 1;
      if (alpha >= 0.9)
        out.push(
          `${el.tagName.toLowerCase()}.${String(el.className).split(" ")[0]} ${bg}`,
        );
    }
    return out;
  });

for (const theme of ["graphit", "hell"]) {
  await test(`${theme}: Dateien on the phone is glass, names whole`, async () => {
    const { ctx, page } = await phone(theme);
    // The columns of every frame: the names must not start in too narrow ones.
    await page.addInitScript(() => {
      window.columnsSeen = new Set();
      const look = () => {
        const items = document
          .querySelector("[data-file-name]")
          ?.closest(".items");
        if (items) window.columnsSeen.add(items.style.gridTemplateColumns);
        requestAnimationFrame(look);
      };
      requestAnimationFrame(look);
    });
    await page.goto(base + "/files");
    await page
      .locator("[data-file-name='Alicia&Patrick']")
      .waitFor({ timeout: 15000 });
    assert.deepEqual(await solidPanels(page), [], "no solid panels");
    const cut = await page.evaluate(cutTextIn);
    assert.deepEqual(cut, [], "no cut text, no broken words");
    // "Alicia&Patrick" breaks only after "&", the long name is shown whole.
    const lines = await page
      .locator("[data-file-name='Alicia&Patrick'] strong .part")
      .allInnerTexts();
    assert.deepEqual(lines, ["Alicia&", "Patrick"]);
    const long = await page
      .locator("[data-file-name='KK-KM Wärmebilanz Heizung 2025'] strong")
      .innerText();
    assert.equal(
      long.replace(/\s+/g, " ").trim(),
      "KK-KM Wärmebilanz Heizung 2025",
    );
    const columns = await page.evaluate(() => [...window.columnsSeen]);
    assert.equal(columns.length, 1, `the grid jumped: ${columns}`);
    await ctx.close();
  });
  for (const path of ["/settings", "/docker", "/vms", "/apps", "/account"])
    await test(`${theme}: ${path} on the phone has no solid panels`, async () => {
      const { ctx, page } = await phone(theme);
      await page.goto(base + path);
      await page.locator("main").first().waitFor();
      await page.waitForTimeout(2500);
      assert.deepEqual(await solidPanels(page), [], `${path}: no solid panels`);
      await ctx.close();
    });
}
await test("Flach keeps the phone's panels solid", async () => {
  const { ctx, page } = await phone("graphit", "flat");
  await page.goto(base + "/files");
  await page.locator("[data-file-name='Backup']").waitFor({ timeout: 15000 });
  assert.ok((await solidPanels(page)).length > 0, "solid with Flach");
  await ctx.close();
});

await browser.close();
const relevant = errors.filter(
  (e) => !/favicon|ResizeObserver loop/.test(String(e)),
);
if (relevant.length) {
  failed++;
  console.log("page errors:", relevant.slice(0, 10));
}
if (failed) {
  console.log(`${failed} failed`);
  process.exit(1);
}
console.log("all passed");

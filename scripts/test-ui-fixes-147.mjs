// 1.47: four faults the owner found on 29.11.2026, in windows of the desktop:
//  1. "Schließen ohne Speichern"/"Verwerfen" was grey – the iOS fill took the
//     colour of every red and orange button (ios.css);
//  2. "Neue Maschine": the bar with "VM erstellen" lay under the status bar
//     of "Maschinen", which stayed after leaving that page (StatusBar);
//  3. Dateien: "Seitenleiste einklappen" lay on "8 Einträge";
//  4. Freigaben: after creating a share, "Neue Freigabe" did nothing until
//     the window was opened again (and the dialog must not come back by itself).
// Local web UI only, isolated API fixtures.
//   UI_URL=http://127.0.0.1:5277 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-fixes-147.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5277";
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

async function openWindow(app, href, theme = "graphit") {
  const made = await fixture("owner", theme, 1600, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    viewport: { width: 1600, height: 900 },
  });
  await made.ctx.addInitScript(
    ({ app, href }) =>
      localStorage.setItem(
        "titanos.desktop.windows.alex",
        JSON.stringify([
          { id: "w1", app, href, title: "", x: 60, y: 30, w: 1300, h: 780, z: 10, minimized: false, snap: null },
        ]),
      ),
    { app, href },
  );
  await made.page.goto(base + "/");
  let frame = null;
  for (let i = 0; i < 80 && !frame; i++) {
    const el = await made.page.$("iframe[data-window]");
    const f = el && (await el.contentFrame());
    if (f && f.url().includes(href.split("?")[0])) frame = f;
    else await made.page.waitForTimeout(250);
  }
  assert.ok(frame, `window ${href}`);
  return { ...made, frame };
}

/** Whether a colour is the theme's error/warning colour and not the grey fill. */
const fillOf = (frame, selector) =>
  frame.locator(selector).first().evaluate((el) => {
    const probe = document.createElement("span");
    document.body.append(probe);
    probe.style.color = "var(--status-error)";
    const error = getComputedStyle(probe).color;
    probe.style.color = "var(--status-warn)";
    const warn = getComputedStyle(probe).color;
    probe.remove();
    return { bg: getComputedStyle(el).backgroundColor, error, warn };
  });

for (const theme of ["graphit", "hell"])
  await test(`${theme}: red buttons are red, "Verwerfen" of a new share too`, async () => {
    const { ctx, page, frame } = await openWindow("app:shares", "/shares", theme);
    await page.locator("section.win nav.side").getByText("Neue Freigabe", { exact: true }).click();
    const dialog = frame.getByRole("dialog");
    await dialog.waitFor();
    await dialog.locator('input[type="text"]').first().fill("fotos");
    await dialog.getByRole("button", { name: "Abbrechen" }).click();
    await frame.getByRole("button", { name: "Verwerfen" }).waitFor();
    const discard = await fillOf(frame, 'button.btn-danger:has-text("Verwerfen")');
    assert.equal(discard.bg, discard.error, `Verwerfen: ${discard.bg}`);
    await frame.getByRole("button", { name: "Verwerfen" }).click();
    // Every red and orange button of the UI keeps its colour under the iOS look.
    await frame.evaluate(() => {
      const box = document.createElement("div");
      box.innerHTML =
        '<button class="btn btn-danger" id="probe-danger">x</button><button class="btn btn-warn" id="probe-warn">x</button>';
      document.querySelector("main")?.append(box);
    });
    const danger = await fillOf(frame, "#probe-danger");
    const warn = await fillOf(frame, "#probe-warn");
    assert.equal(danger.bg, danger.error, `btn-danger: ${danger.bg}`);
    assert.equal(warn.bg, warn.warn, `btn-warn: ${warn.bg}`);
    await ctx.close();
  });

await test("Neue Freigabe works again after a share was created, and only when asked", async () => {
  const { ctx, page, frame, data } = await openWindow("app:shares", "/shares");
  const side = page.locator("section.win nav.side");
  const create = async (name) => {
    await side.getByText("Neue Freigabe", { exact: true }).click();
    const dialog = frame.getByRole("dialog");
    await dialog.waitFor({ timeout: 8000 });
    await dialog.locator('input[type="text"]').first().fill(name);
    await dialog.getByRole("button", { name: /Freigabe anlegen|Anlegen|Erstellen/ }).click();
    await dialog.waitFor({ state: "hidden", timeout: 8000 });
  };
  await create("fotos");
  // The reload after saving does not bring the dialog back.
  await page.waitForTimeout(1500);
  assert.equal(await frame.getByRole("dialog").count(), 0, "no dialog after saving");
  // A second "Neue Freigabe" in the same window opens the dialog again.
  await create("musik");
  assert.ok(
    data.shares.some((s) => s.name === "fotos") && data.shares.some((s) => s.name === "musik"),
    `both created: ${data.shares.map((s) => s.name)}`,
  );
  await ctx.close();
});

await test("Neue Maschine: the bar with VM erstellen stays above the status bar", async () => {
  // The owner came from "Maschinen": its status bar stayed over the new page
  // (moved to <body>, it was not taken away), without its room below.
  const { ctx, page, frame } = await openWindow("app:vms", "/vms");
  await frame.locator("footer.statusbar").waitFor({ timeout: 15000 });
  await page.locator("section.win nav.side").getByText("Neue Maschine", { exact: true }).click();
  await frame.waitForURL(/\/vms\/new/);
  const footer = frame.locator(".footer").last();
  await footer.waitFor({ timeout: 15000 });
  await frame.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await frame.waitForTimeout(300);
  const { bar, foot, button } = await frame.evaluate(() => ({
    bar: document.querySelector("footer.statusbar")?.getBoundingClientRect().top ?? innerHeight,
    foot: [...document.querySelectorAll(".footer")].at(-1).getBoundingClientRect().bottom,
    button: [...document.querySelectorAll(".footer button")]
      .find((b) => b.textContent.trim() === "VM erstellen")
      ?.getBoundingClientRect().bottom,
  }));
  assert.equal(
    await frame.evaluate(() => document.querySelectorAll("footer.statusbar").length),
    0,
    "no status bar of Maschinen left over",
  );
  assert.ok(foot <= bar + 0.5, `footer ends at ${foot}, status bar starts at ${bar}`);
  assert.ok(button !== undefined && button <= bar, `VM erstellen ends at ${button}, status bar at ${bar}`);
  await ctx.close();
});

await test("Dateien: the side bar ends above the status bar", async () => {
  const { ctx, frame } = await openWindow("app:files", "/files");
  await frame.locator(".side-fold").waitFor({ timeout: 15000 });
  await frame.locator("footer.statusbar").waitFor();
  const { fold, bar } = await frame.evaluate(() => ({
    fold: document.querySelector(".side-fold").getBoundingClientRect().bottom,
    bar: document.querySelector("footer.statusbar").getBoundingClientRect().top,
  }));
  assert.ok(fold <= bar + 0.5, `Seitenleiste einklappen ends at ${fold}, status bar at ${bar}`);
  await ctx.close();
});

await browser.close();
const relevant = errors.filter((e) => !/favicon|ResizeObserver loop/.test(String(e)));
if (relevant.length) {
  failed++;
  console.log("page errors:", relevant.slice(0, 10));
}
if (failed) {
  console.log(`${failed} failed`);
  process.exit(1);
}
console.log("all passed");

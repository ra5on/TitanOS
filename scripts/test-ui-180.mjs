// 1.80 (Durchsicht 180): an app with its own desktop stream
// - is on the dock and the desktop while it starts, with a clock and the
//   words "startet" (never only a colour); its window says "… startet …"
//   instead of an old view and loads the app once it runs;
// - a direct window whose enter page says "not answering yet" (ok: false)
//   shows "… startet noch …" and asks again, never the proxy's 502;
// - is in the phone's list of apps while it starts, with "startet";
// - 2.06: what Nod left behind (a stored window, its place in the dock and
//   among the favorites) shows nothing;
// - a large iPhone held sideways gets the phone's frame, not the desktop.
// Isolated API data only; nothing reaches a NAS.
//
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5189 node scripts/test-ui-180.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
const pw = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await pw.chromium.launch({
  headless: true,
  ...(process.env.BROWSER_EXECUTABLE ? { executablePath: process.env.BROWSER_EXECUTABLE } : {}),
});
const base = process.env.UI_URL || "http://127.0.0.1:5189";
const out = process.env.UI_OUTPUT || "out/validation/ui-180";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);
const shot = (page, name) => page.screenshot({ path: `${out}/${name}.png` });

const APP = "bambu-lab";
const HOST = `${APP}.titan.local`;
const app = (extra = {}) => ({
  app: APP,
  title: "Bambu Lab",
  icon: "",
  url: `https://${HOST}`,
  stream: "novnc",
  ...extra,
});

/**
 * A desktop (or phone) with the app. state.mine is what /apps/mine lists,
 * state.direct how the NAS answers ?direct=1 ("far": 409, "near": the
 * enter page on the app's name), state.answers how often the enter page says
 * "not answering yet" before "reached".
 */
async function open(width, phone, state, path = "/") {
  const { ctx, page, data } = await create(
    "owner",
    "graphit",
    width,
    "de",
    phone
      ? {
          isMobile: true,
          hasTouch: true,
          deviceScaleFactor: 2,
          viewport: { width, height: 844 },
          serviceWorkers: "block",
        }
      : { serviceWorkers: "block" },
  );
  await ctx.addInitScript(() => localStorage.removeItem("titanos.layout"));
  if (!phone) await page.setViewportSize({ width, height: 900 });
  const seen = { direct: 0, enter: 0, viewer: [], mine: 0 };
  await page.route("**/api/v1/apps/mine", (r) => {
    seen.mine++;
    return r.fulfill({ json: { apps: state.mine } });
  });
  await page.route("**/api/v1/preferences/desktop", (r) =>
    r.request().method() === "PUT" ? r.fulfill({ status: 204 }) : r.fallback(),
  );
  await page.route(/\/api\/v1\/apps\/[^/]+\/window/, (r) => {
    const url = new URL(r.request().url());
    if (url.searchParams.get("direct") === "1") {
      seen.direct++;
      if (state.direct !== "near")
        return r.fulfill({
          status: 409,
          json: { error: { code: "direct_unreachable", message: "x" } },
        });
    }
    return r.fulfill({
      json: {
        url: `https://${HOST}/.titanos/enter?t=t${seen.direct}&frame=1`,
        expires: "2026-12-03T14:00:00Z",
      },
    });
  });
  // The app's name: the enter page of titand (direct.go) says whether it answers.
  await page.route(`https://${HOST}/**`, (r) => {
    const u = new URL(r.request().url());
    if (u.pathname === "/.titanos/enter") {
      seen.enter++;
      const ok = seen.enter > (state.answers ?? 0);
      const msg = ok
        ? "{ type: 'titanos-direct', ok: true }"
        : "{ type: 'titanos-direct', ok: false, reason: 'no_answer' }";
      return r.fulfill({
        contentType: "text/html; charset=utf-8",
        body: `<!doctype html><script>parent.postMessage(${msg}, ${JSON.stringify(base)});${ok ? "location.replace('/');" : ""}</script>`,
      });
    }
    return r.fulfill({
      contentType: "text/html; charset=utf-8",
      body: '<!doctype html><body style="margin:0;background:#fafafa;font:24px sans-serif"><p id="app">Die App läuft</p></body>',
    });
  });
  await page.routeWebSocket(/\/api\/v1\/viewer\/[^/]+\/stream/, (ws) => {
    seen.viewer.push(decodeURIComponent(ws.url().split("/viewer/")[1].split("/")[0]));
    ws.send(JSON.stringify({ t: "starting" }));
  });
  await page.goto(base + path);
  return { ctx, page, data, seen };
}

// 1. Desktop: an app starting is on the dock and the desktop with a clock and
// "startet"; its window waits and loads the app once it runs.
{
  const state = { mine: [app({ running: false, state: "starting" })] };
  const { ctx, page, seen } = await open(1440, false, state);
  await page.waitForSelector(".desktop", { timeout: 15000 });
  const icon = page.locator(".ico", { hasText: "Bambu Lab" }).first();
  await icon.locator(".badge.busy").waitFor();
  assert.equal(
    await icon.locator(".badge.busy").getAttribute("aria-label"),
    "startet",
  );
  await icon.click();
  const win = page.locator("section.win", { hasText: "Bambu Lab" });
  await win.getByText("Bambu Lab startet …").waitFor();
  await win.getByText("Das Fenster lädt Bambu Lab neu, sobald es bereit ist.").waitFor();
  assert.equal(await win.locator(".remote, .direct").count(), 0, "no old view");
  assert.equal(seen.direct, 0, "nothing asked while the app starts");
  // The dock keeps the app as "startet" (an open window's program is on the dock).
  const dockItem = page.locator(`.dock button[aria-label="Bambu Lab, startet"]`);
  await dockItem.waitFor();
  await dockItem.locator(".badge.busy").waitFor();
  assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
  await shot(page, "01-desktop-app-startet");
  // It runs: the window asks for the list every few seconds and loads the app.
  const before = seen.mine;
  state.mine = [app({ running: true })];
  await win.locator(".remote").waitFor({ timeout: 9000 });
  assert.ok(seen.mine - before <= 3, `asked ${seen.mine - before} times`);
  assert.equal(seen.direct, 1, "tried the direct way once");
  assert.deepEqual(seen.viewer, [APP], "then the remote view");
  // Updating: the hint again. (The list comes every 20 s while the app runs;
  // the test asks at once, as the desktop does when the tab comes to the front.)
  state.mine = [app({ running: false, state: "updating" })];
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await win.getByText("Bambu Lab wird aktualisiert …").waitFor({ timeout: 9000 });
  await shot(page, "01b-desktop-app-aktualisiert");
  await ctx.close();
}

// 2. A direct window whose enter page says "not answering yet": the hint
// with a way to try again, then the app in the frame.
{
  const state = { mine: [app({ running: true })], direct: "near", answers: 1 };
  const { ctx, page, seen } = await open(1440, false, state);
  await page.waitForSelector(".desktop", { timeout: 15000 });
  await page.locator(".ico", { hasText: "Bambu Lab" }).first().click();
  const win = page.locator("section.win", { hasText: "Bambu Lab" });
  await win.getByText("Bambu Lab startet noch …").waitFor();
  await win.getByRole("button", { name: "Erneut versuchen" }).waitFor();
  assert.equal(await win.locator(".remote").count(), 0, "no fallback to the remote view");
  await shot(page, "02-direct-antwortet-noch-nicht");
  await win.getByRole("button", { name: "Erneut versuchen" }).click();
  await page.waitForFunction(() => !document.querySelector(".direct iframe.hidden"), null, {
    timeout: 8000,
  });
  assert.equal(
    await page.frameLocator(".direct iframe").locator("#app").textContent(),
    "Die App läuft",
  );
  assert.equal(seen.direct, 2, "a fresh entry for the second try");
  await ctx.close();
}

// 3. Phone: an app while it starts is in the list of apps, with "startet".
{
  const state = { mine: [app({ running: false, state: "starting" })] };
  const { ctx, page } = await open(390, true, state, "/?phone=apps");
  const row = page.locator("[data-phone-apps] li", { hasText: "Bambu Lab" });
  await row.waitFor({ timeout: 15000 });
  await row.getByText("startet").waitFor();
  await shot(page, "03-handy-apps-app-startet");
  await ctx.close();
}

// 4. A large iPhone held sideways (932 × 430) gets the phone's frame, not
// the desktop with 250 px windows; a laptop of the same width keeps it.
{
  const state = { mine: [app()] };
  const { ctx, page } = await open(932, true, state, "/?phone=apps");
  await page.setViewportSize({ width: 932, height: 430 });
  await page.locator("[data-phone-apps]").waitFor({ timeout: 15000 });
  assert.equal(await page.locator(".dock").count(), 0, "no desktop sideways");
  await shot(page, "04-iphone-quer");
  await page.setViewportSize({ width: 932, height: 800 });
  await page.locator(".dock").first().waitFor({ timeout: 15000 });
  await ctx.close();
}

// 5. What Nod (up to 2.05) left behind: its stored window stays closed, the
// dock and the phone's favorites leave its place out; the rest is there.
{
  const OLD = "docker:nod-ab12cd34ef";
  const left = async (made) => {
    made.data.prefs.desktop = {
      dock: { pinned: ["app:files", OLD], customPinned: true },
      phone: { favorites: ["app:files", OLD] },
    };
    await made.ctx.addInitScript(
      ([user, old]) =>
        localStorage.setItem(
          "titanos.desktop.windows." + user,
          JSON.stringify([
            { id: "w1", app: old, href: "https://nod.titan.local", title: "Nod", z: 11 },
            { id: "w2", app: "app:files", href: "/files", title: "Dateien", z: 10 },
          ]),
        ),
      ["alex", OLD],
    );
    await made.page.goto(base + "/");
  };
  const state = { mine: [app()] };
  const desk = await open(1440, false, state);
  await left(desk);
  await desk.page.locator("section.win", { hasText: "Dateien" }).waitFor({ timeout: 15000 });
  assert.equal(await desk.page.locator("section.win").count(), 1, "only the other window");
  assert.equal(await desk.page.locator(".dock [data-pinned]").count(), 1, "one place in the dock");
  assert.deepEqual(desk.seen.viewer, [], "no remote view of the app that is gone");
  await shot(desk.page, "05-desktop-ohne-nod");
  await desk.ctx.close();
  const phone = await open(390, true, state);
  await left(phone);
  await phone.page.locator(".apps").getByText("Dateien", { exact: true }).waitFor({ timeout: 15000 });
  assert.equal(await phone.page.getByText("Nod", { exact: true }).count(), 0);
  await shot(phone.page, "05-handy-ohne-nod");
  await phone.ctx.close();
}

await browser.close();
assert.deepEqual(errors, [], errors.join("\n"));
console.log("ok");

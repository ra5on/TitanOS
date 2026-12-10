// 1.80 (Durchsicht 180, Nod in der Fensteransicht): an account's Nod
// - is on the dock and the desktop while it starts, with a clock and the
//   words "startet" (never only a colour); its window says "Nod startet …"
//   instead of an old view and loads Nod once it runs;
// - its window closes when Nod is no longer listed (switched off, locked);
// - a direct window whose enter page says "not answering yet" (ok: false)
//   shows "Nod startet noch …" and asks again, never the proxy's 502;
// - "open in a tab" leads to the page /nod (never the bare name);
// - the page /nod shows Nod filling the screen, without desktop, dock or
//   window frame, with its own manifest, symbol and title; its states in
//   words (starting, no Nod, locked);
// - on the phone (390 px) the remote view has no floating chips over the
//   app; keyboard and volume are in its bar.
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

const NOD = "nod-ab12cd34ef";
const HOST = `${NOD}.titan.local`;
const nod = (extra = {}) => ({
  app: NOD,
  title: "Nod",
  icon: "/icons/nod.svg",
  url: `https://${HOST}`,
  stream: "nod",
  ...extra,
});

/**
 * A desktop (or phone) with a Nod. state.mine is what /apps/mine lists,
 * state.direct how the NAS answers ?direct=1 ("far": 409, "near": the
 * enter page on Nod's name), state.answers how often the enter page says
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
  await page.route("**/api/v1/nod/mine", (r) =>
    r.fulfill({ json: state.nodMine ?? {} }),
  );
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
  // Nod's name: the enter page of titand (direct.go) says whether Nod answers.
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
      body: '<!doctype html><body style="margin:0;background:#fafafa;font:24px sans-serif"><p id="nod">Nod läuft</p></body>',
    });
  });
  await page.routeWebSocket(/\/api\/v1\/viewer\/[^/]+\/stream/, (ws) => {
    seen.viewer.push(decodeURIComponent(ws.url().split("/viewer/")[1].split("/")[0]));
    seen.ws = ws;
    ws.send(JSON.stringify({ t: "starting" }));
  });
  page.on("popup", (p) => (seen.popup = p));
  await page.goto(base + path);
  return { ctx, page, data, seen };
}

// 1. Desktop: Nod starting is on the dock and the desktop with a clock and
// "startet"; its window waits, loads Nod once it runs, and closes when Nod
// is gone.
{
  const state = { mine: [nod({ running: false, state: "starting" })] };
  const { ctx, page, seen } = await open(1440, false, state);
  await page.waitForSelector(".desktop", { timeout: 15000 });
  const icon = page.locator(".ico", { hasText: "Nod" }).first();
  await icon.locator(".badge.busy").waitFor();
  assert.equal(
    await icon.locator(".badge.busy").getAttribute("aria-label"),
    "startet",
  );
  await icon.click();
  const win = page.locator("section.win", { hasText: "Nod" });
  await win.getByText("Nod startet …").waitFor();
  await win.getByText("Das Fenster lädt Nod neu, sobald es bereit ist.").waitFor();
  assert.equal(await win.locator(".remote, .direct").count(), 0, "no old view");
  assert.equal(seen.direct, 0, "nothing asked while Nod starts");
  // The dock keeps Nod as "startet" (an open window's program is on the dock).
  const dockItem = page.locator(`.dock button[aria-label="Nod, startet"]`);
  await dockItem.waitFor();
  await dockItem.locator(".badge.busy").waitFor();
  assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
  await shot(page, "01-desktop-nod-startet");
  // Nod runs: the window asks for the list every few seconds and loads Nod.
  const before = seen.mine;
  state.mine = [nod({ running: true })];
  await win.locator(".remote").waitFor({ timeout: 9000 });
  assert.ok(seen.mine - before <= 3, `asked ${seen.mine - before} times`);
  assert.equal(seen.direct, 1, "tried the direct way once");
  assert.deepEqual(seen.viewer, [NOD], "then the remote view");
  // Nod asks to open a sign-in page (Composio): the window asks first.
  seen.ws.send(JSON.stringify({ t: "open", url: "https://connect.composio.example/link?x=1" }));
  const ask = win.locator("[data-open-ask]");
  await ask.getByText("Nod möchte eine Anmeldeseite öffnen: connect.composio.example").waitFor();
  await shot(page, "01b-desktop-anmeldeseite");
  await ask.getByRole("button", { name: "Abbrechen" }).click();
  await ask.waitFor({ state: "detached" });
  // Open in a tab: the page /nod with the remote view, never the bare name.
  await win.locator(`.titlebar button[aria-label="In eigenem Tab öffnen"]`).click();
  await page.waitForTimeout(800);
  assert.ok(seen.popup, "a tab opened");
  assert.equal(new URL(seen.popup.url()).pathname + new URL(seen.popup.url()).search, "/nod?view=remote");
  await seen.popup.close();
  // Updating: the hint again, then gone (switched off): the window closes.
  // (The list comes every 20 s while Nod runs; the test asks at once, as
  // the desktop does when the tab comes to the front.)
  const askNow = () =>
    page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  state.mine = [nod({ running: false, state: "updating" })];
  await askNow();
  await win.getByText("Nod wird aktualisiert …").waitFor({ timeout: 9000 });
  await shot(page, "01c-desktop-nod-aktualisiert");
  state.mine = [];
  await win.waitFor({ state: "detached", timeout: 9000 });
  await ctx.close();
}

// 2. A direct window whose enter page says "not answering yet": the hint
// with a way to try again, then Nod in the frame.
{
  const state = { mine: [nod({ running: true })], direct: "near", answers: 1 };
  const { ctx, page, seen } = await open(1440, false, state);
  await page.waitForSelector(".desktop", { timeout: 15000 });
  await page.locator(".ico", { hasText: "Nod" }).first().click();
  const win = page.locator("section.win", { hasText: "Nod" });
  await win.getByText("Nod startet noch …").waitFor();
  await win.getByRole("button", { name: "Erneut versuchen" }).waitFor();
  assert.equal(await win.locator(".remote").count(), 0, "no fallback to the remote view");
  await shot(page, "02-direct-antwortet-noch-nicht");
  await win.getByRole("button", { name: "Erneut versuchen" }).click();
  await page.waitForFunction(() => !document.querySelector(".direct iframe.hidden"), null, {
    timeout: 8000,
  });
  assert.equal(
    await page.frameLocator(".direct iframe").locator("#nod").textContent(),
    "Nod läuft",
  );
  assert.equal(seen.direct, 2, "a fresh entry for the second try");
  await ctx.close();
}

// 3. The page /nod at 390 px: Nod alone, no desktop, dock or window frame;
// its own manifest, symbol and title; the remote view without chips.
{
  const state = { mine: [nod({ running: true })] };
  const { ctx, page, seen } = await open(390, true, state, "/nod");
  await page.locator("[data-nod-page] .remote.phone").waitFor({ timeout: 15000 });
  assert.equal(await page.locator("section.win, .desktop, .dock, .home").count(), 0);
  assert.ok(
    (await page.locator('link[rel="manifest"]').getAttribute("href")).endsWith("/nod.webmanifest"),
    "manifest",
  );
  assert.ok(
    (await page.locator('link[rel="apple-touch-icon"]').getAttribute("href")).endsWith(
      "/icons/nod-180.png",
    ),
    "symbol",
  );
  assert.equal(
    await page.locator('meta[name="apple-mobile-web-app-title"]').getAttribute("content"),
    "Nod",
  );
  const manifest = await (await page.request.get(base + "/nod.webmanifest")).json();
  assert.equal(manifest.start_url, "/nod");
  assert.equal(manifest.scope, "/nod");
  assert.equal(manifest.name, "Nod");
  const box = await page.locator("[data-nod-page]").boundingBox();
  assert.deepEqual([box.x, box.y, box.width], [0, 0, 390], "the whole screen");
  assert.equal(await page.locator(".chips, .chip-btn").count(), 0, "no chips");
  await page.locator(".phone-head").getByRole("button", { name: "Tastatur" }).waitFor();
  assert.deepEqual(seen.viewer, [NOD]);
  assert.equal(await page.title(), "Nod – titan-test – TitanOS");
  await shot(page, "03-nod-seite-handy");
  // Point 8: Nod's sign-in page opens on this device only by the click.
  await ctx.route("https://connect.composio.example/**", (r) =>
    r.fulfill({ contentType: "text/html", body: "<!doctype html><p>Composio</p>" }),
  );
  seen.ws.send(JSON.stringify({ t: "open", url: "https://connect.composio.example/link?x=1" }));
  seen.ws.send(JSON.stringify({ t: "open", url: "http://evil.example/" }));
  const ask = page.locator("[data-open-ask]");
  await ask.getByText("connect.composio.example").waitFor();
  assert.deepEqual(await page.evaluate(cutTextIn), [], "sign-in question: no cut text");
  await shot(page, "03b-nod-seite-anmeldeseite");
  const [popup] = await Promise.all([
    page.waitForEvent("popup"),
    ask.getByRole("button", { name: "Öffnen" }).click(),
  ]);
  await popup.waitForLoadState();
  assert.equal(popup.url(), "https://connect.composio.example/link?x=1");
  await popup.close();
  await ask.waitFor({ state: "detached" });
  await ctx.close();
}

// 4. /nod in its states, in words.
for (const [name, state, text] of [
  ["startet", { mine: [nod({ running: false, state: "starting" })] }, "Nod startet …"],
  ["kein-nod", { mine: [], nodMine: {} }, "Kein Nod"],
  ["gesperrt", { mine: [], nodMine: { nod: { state: "locked", app: NOD } } }, "Nod ist angehalten"],
  ["fehlgeschlagen", { mine: [], nodMine: { nod: { state: "failed", app: NOD } } }, "Nod konnte nicht starten"],
]) {
  const { ctx, page, seen } = await open(390, true, state, "/nod");
  await page.locator("[data-nod-page] [data-app-waiting] h3").getByText(text, { exact: true }).waitFor({ timeout: 15000 });
  assert.equal(seen.viewer.length + seen.direct, 0, `${name}: nothing opened`);
  assert.deepEqual(await page.evaluate(cutTextIn), [], `${name}: no cut text`);
  await shot(page, `04-nod-seite-${name}`);
  await ctx.close();
}

// 5. Phone: Nod while it starts is in the list of apps, with "startet".
{
  const state = { mine: [nod({ running: false, state: "starting" })] };
  const { ctx, page } = await open(390, true, state, "/?phone=apps");
  const row = page.locator("[data-phone-apps] li", { hasText: "Nod" });
  await row.waitFor({ timeout: 15000 });
  await row.getByText("startet").waitFor();
  await shot(page, "05-handy-apps-nod-startet");
  await ctx.close();
}

// 6. A large iPhone held sideways (932 × 430) gets the phone's frame, not
// the desktop with 250 px windows; a laptop of the same width keeps it.
{
  const state = { mine: [nod()] };
  const { ctx, page } = await open(932, true, state, "/?phone=apps");
  await page.setViewportSize({ width: 932, height: 430 });
  await page.locator("[data-phone-apps]").waitFor({ timeout: 15000 });
  assert.equal(await page.locator(".dock").count(), 0, "no desktop sideways");
  await shot(page, "06-iphone-quer");
  await page.setViewportSize({ width: 932, height: 800 });
  await page.locator(".dock").first().waitFor({ timeout: 15000 });
  await ctx.close();
}

// 7. The phone's start page shows the account's Nod among the favorites.
{
  const state = { mine: [nod()] };
  const { ctx, page } = await open(390, true, state, "/");
  await page.locator(".apps").getByText("Nod", { exact: true }).waitFor({ timeout: 15000 });
  await shot(page, "07-handy-start-nod");
  await ctx.close();
}

// 8. A failed Nod stays on the phone with its state; a tap opens /nod,
// which says why instead of an empty view.
{
  const state = { mine: [nod({ running: false, state: "failed" })] };
  const { ctx, page } = await open(390, true, state, "/?phone=apps");
  const row = page.locator("[data-phone-apps] li", { hasText: "Nod" });
  await row.waitFor({ timeout: 15000 });
  await row.getByText("Nod konnte nicht starten").waitFor();
  await row.getByRole("button").first().click();
  await page.waitForURL("**/nod");
  await page.getByText("TitanOS versucht es nach einer Pause selbst wieder", { exact: false }).waitFor();
  await shot(page, "08-handy-nod-fehler");
  await ctx.close();
}

await browser.close();
assert.deepEqual(errors, [], errors.join("\n"));
console.log("ok");

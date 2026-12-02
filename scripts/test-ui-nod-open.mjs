// 1.71: an account's Nod opens directly under its own name, never in the
// remote view (it has no web container; the owner saw "Fernansicht beendet ·
// Die App hat keine Weboberfläche" on an iPhone). On the phone full screen
// with its own bar, on the desktop in its window; not reached directly (409
// direct_unreachable, e.g. the web UI opened by IP over Tailscale): a note
// with "In eigenem Tab öffnen" and "Erneut versuchen", no remote view, and
// no "Über Fernansicht anzeigen" in the window's ⋯ menu. A Docker app
// without its own stream keeps the remote view on the phone.
// Isolated API data only; nothing reaches a NAS.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5173 node scripts/test-ui-nod-open.mjs
// UI_BROWSER=webkit runs the same in WebKit (Safari's engine).
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const pw = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const engine = process.env.UI_BROWSER || "chromium";
const browser = await pw[engine].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5173";
const out = process.env.UI_OUTPUT || "out/validation/nod-open";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

const NOD = "nod-ab12cd34";
const mine = [
  {
    app: NOD,
    title: "Nod",
    icon: "/icons/nod.svg",
    url: `https://${NOD}.titan.local`,
    running: true,
    stream: "nod",
  },
  {
    app: "immich",
    title: "immich",
    url: "https://immich.titan.local",
    running: true,
  },
];

async function open(width, phone) {
  const { ctx, page } = await create(
    "owner",
    "graphit",
    width,
    "de",
    phone
      ? {
          isMobile: engine !== "firefox",
          hasTouch: true,
          deviceScaleFactor: 2,
          viewport: { width, height: 844 },
          // Requests a service worker answers bypass the routes (WebKit).
          serviceWorkers: "block",
        }
      : { serviceWorkers: "block" },
  );
  // The fixtures open pages in the classic frame; the desktop needs this gone.
  await ctx.addInitScript(() => localStorage.removeItem("titanos.layout"));
  const seen = { viewer: [], direct: 0, tabs: [] };
  await page.routeWebSocket(/\/api\/v1\/viewer\/[^/]+\/stream/, (ws) => {
    seen.viewer.push(ws.url());
    ws.close();
  });
  await page.route("**/api/v1/apps/mine", (r) =>
    r.fulfill({ json: { apps: mine } }),
  );
  await page.route(/\/api\/v1\/apps\/[^/]+\/window/, (r) => {
    const url = new URL(r.request().url());
    if (url.searchParams.get("direct") === "1") {
      seen.direct++;
      return r.fulfill({
        status: 409,
        json: {
          error: { code: "direct_unreachable", message: "not reached by name" },
        },
      });
    }
    return r.fulfill({
      json: {
        url: `https://${NOD}.titan.local/.titanos/enter?t=x`,
        expires: "2026-12-02T14:00:00Z",
      },
    });
  });
  page.on("popup", (p) => seen.tabs.push(p));
  await page.goto(base + "/");
  await page
    .waitForSelector(".desktop, .home, .nord-home", { timeout: 15000 })
    .catch(async (e) => {
      await page.screenshot({ path: `${out}/start-failed.png` });
      throw e;
    });
  await page.waitForTimeout(600);
  return { ctx, page, seen };
}

// 1. Phone: Nod from the app list.
{
  const { ctx, page, seen } = await open(390, true);
  await page.goto(base + "/?phone=apps");
  await page.getByText("Nod", { exact: true }).first().click();
  const view = page.locator(".remote-full .phone-direct");
  await view.waitFor();
  await view.getByText("Nicht direkt erreichbar").waitFor();
  // The plate of the opening motion (phone-motion.ts) fades after ~0.5 s.
  await page.waitForFunction(
    () => !document.querySelector("[data-phone-zoom]"),
  );
  await page.screenshot({ path: `${out}/phone-nod-not-reached.png` });
  assert.equal(seen.direct, 1, "asked for the direct address once");
  assert.equal(seen.viewer.length, 0, "no remote view for Nod on the phone");
  assert.equal(
    await page.locator(".remote-full .remote").count(),
    0,
    "no remote view element",
  );
  assert.match(await view.locator(".phone-head").innerText(), /Nod/);
  for (const b of await view.locator(".phone-head button").all()) {
    const box = await b.boundingBox();
    assert.ok(
      box.width >= 44 && box.height >= 44,
      "bar buttons at least 44 px",
    );
  }
  await view.getByRole("button", { name: "Erneut versuchen" }).click();
  await view.getByText("Nicht direkt erreichbar").waitFor();
  assert.equal(seen.direct, 2, "another try asks again");
  await view
    .locator(".only")
    .getByRole("button", { name: "In eigenem Tab öffnen" })
    .click();
  await page.waitForTimeout(800);
  assert.equal(seen.tabs.length, 1, "a tab of its own");
  await view
    .getByRole("button", { name: "Zum Startbildschirm" })
    .click()
    .catch(async () => {
      await view.locator(".phone-head button").first().click();
    });
  await page.locator(".remote-full").waitFor({ state: "detached" });
  // A Docker app without its own stream keeps the remote view.
  await page.goto(base + "/?phone=apps");
  await page.getByText("immich", { exact: true }).first().click();
  await page.locator(".remote-full .remote.phone").waitFor();
  await page.waitForTimeout(500);
  assert.equal(seen.viewer.length, 1, "immich takes the remote view");
  await ctx.close();
}

// 2. Desktop: Nod's window, not reached directly.
{
  const { ctx, page, seen } = await open(1440, false);
  await page.locator(".ico", { hasText: "Nod" }).first().click();
  const win = page.locator("section.win", { hasText: "Nod" });
  await win.getByText("Nicht direkt erreichbar").waitFor();
  await page.screenshot({ path: `${out}/desktop-nod-not-reached.png` });
  assert.equal(seen.viewer.length, 0, "no remote view for Nod in a window");
  assert.equal(
    await win.locator(".remote").count(),
    0,
    "no remote view element",
  );
  await win.locator('.titlebar button[aria-label="Mehr"]').click();
  await page.waitForTimeout(300);
  assert.equal(
    await page.getByText("Über Fernansicht anzeigen").count(),
    0,
    "no switch to the remote view for Nod",
  );
  await ctx.close();
}

await browser.close();
assert.deepEqual(errors, [], errors.join("\n"));
console.log("ok");

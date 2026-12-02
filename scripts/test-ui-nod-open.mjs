// 1.72: an account's Nod opens like Bambu Lab (the owner: "wie Bambu Lab
// eine eigene Fensteransicht in TitanOS"): on the phone in the remote view,
// on the desktop directly under its own name and, not reached that way
// (an IP address, Tailscale, Cloudflare), in the remote view. The NAS shows
// Nod in its browser there (viewer.Personal). Isolated API data only;
// nothing reaches a NAS.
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

// 1. Phone: Nod in the remote view, full screen with its own bar.
{
  const { ctx, page, seen } = await open(390, true);
  await page.goto(base + "/?phone=apps");
  await page.getByText("Nod", { exact: true }).first().click();
  const view = page.locator(".remote-full .remote.phone");
  await view.waitFor();
  await view.locator(".phone-head .pill", { hasText: "Fernansicht" }).waitFor();
  await page.waitForFunction(
    () => !document.querySelector("[data-phone-zoom]"),
  );
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${out}/phone-nod-remote-view.png` });
  assert.deepEqual(
    seen.viewer.map((u) =>
      decodeURIComponent(u.split("/viewer/")[1].split("/")[0]),
    ),
    [NOD],
    "Nod's remote view on the phone",
  );
  assert.equal(seen.direct, 0, "the phone does not try the direct way");
  await ctx.close();
}

// 2. Desktop: Nod's window tries the direct way; not reached (an IP
// address, Tailscale, Cloudflare), the window shows the remote view.
{
  const { ctx, page, seen } = await open(1440, false);
  await page.locator(".ico", { hasText: "Nod" }).first().click();
  const win = page.locator("section.win", { hasText: "Nod" });
  await win.locator(".remote").waitFor();
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${out}/desktop-nod-remote-view.png` });
  assert.equal(seen.direct, 1, "asked for the direct address once");
  assert.equal(seen.viewer.length, 1, "then the remote view");
  await win.locator('.titlebar button[aria-label="Mehr"]').click();
  await page
    .getByText("Direkt nicht erreichbar", { exact: false })
    .first()
    .waitFor();
  await ctx.close();
}

await browser.close();
assert.deepEqual(errors, [], errors.join("\n"));
console.log("ok");

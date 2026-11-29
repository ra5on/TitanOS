// 1.51 "Unterseiten der Einstellungen wie am Handy" (PLAN §138-4, owner
// 29.11.2026: "Ich wollte eine Komplettumstellung"; draft
// Entwuerfe/127-ios/bilder/settings-phone-sub.png). In a window of the
// settings on the desktop, at 1100 and 520 px, every page below the start
// page (read from settings-search.ts, plus the pages below a page):
//   - no side bar of the window (the old tree of areas is gone);
//   - a round back button, the search button and the page's name large,
//     with one sentence below it;
//   - the rows of a group stand in one block (no row of a group alone in a
//     wrapper of its own);
//   - nothing scrolls sideways, no text is cut, no word breaks in the middle.
// Back leads to the page's area on the start page (a page below a page to
// that page), also for an account with the role "user"; the search button
// leads to the start page's search with the cursor in it. On the phone
// (390 px) the pages keep the phone's bar: no second back button, the large
// title, nothing sideways.
// Local web UI only, isolated API fixtures; no NAS operations.
//   UI_URL=http://127.0.0.1:5277 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-settings-151.mjs
// UI_SHOTS=<folder> also saves screenshots (deviceScaleFactor 1).
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5277";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const shots = process.env.UI_SHOTS || "";
if (shots) await mkdir(shots, { recursive: true });
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);

// The pages and their areas, read from the source like test-ui-settings-147.
const source = await readFile(
  new URL("../web/src/lib/settings-search.ts", import.meta.url),
  "utf8",
);
const list = source.slice(
  source.indexOf("export const settingsAreas"),
  source.indexOf("\n];", source.indexOf("export const settingsAreas")),
);
const areas = list
  .split(/\n\t\{/)
  .slice(1)
  .map((block) => ({
    id: /id: '([^']+)'/.exec(block)?.[1] ?? "",
    group: /group: '([^']+)'/.exec(block)?.[1] ?? "",
    admin: /admin: true/.test(block),
  }))
  .filter((area) => area.id);
assert.ok(areas.length >= 25, `settings areas read from the source: ${areas.length}`);
// Pages that only forward to another page (old links).
const forwards = new Set(["ipv64", "programs", "stick"]);
// Pages below a page, with the page their back button leads to.
const below = [
  ["backups/data", "/settings/backups"],
  ["backups/applications", "/settings/backups"],
  ["backups/configuration", "/settings/backups"],
  ["backups/coverage", "/settings/backups"],
  ["backups/restore", "/settings/backups"],
];
const pagesFor = (admin) => [
  ...areas
    .filter((a) => (admin || !a.admin) && !forwards.has(a.id))
    .map((a) => ({ path: a.id, back: `/settings?area=${a.group}` })),
  ...(admin ? below.map(([path, back]) => ({ path, back })) : []),
];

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

/** A window of the settings of this width on a desktop. */
async function openWindow(width, { role = "owner", theme = "graphit", href = "/settings/about" } = {}) {
  // The desktop needs a wide screen (narrow is the phone); the window has `width`.
  const screen = Math.max(1200, width + 120);
  const made = await fixture(role, theme, screen, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    deviceScaleFactor: 1,
    viewport: { width: screen, height: 940 },
  });
  await agentState(made.ctx);
  await made.ctx.addInitScript(
    ({ w, href }) => {
      localStorage.setItem(
        "titanos.desktop.windows.alex",
        JSON.stringify([
          {
            id: "w1",
            app: "app:settings",
            href,
            title: "Einstellungen",
            x: 40,
            y: 30,
            w,
            h: 880,
            z: 10,
            minimized: false,
            snap: null,
          },
        ]),
      );
    },
    { w: width, href },
  );
  await made.page.goto(base + "/");
  await made.page.locator("iframe[data-window]").first().waitFor({ timeout: 20000 });
  let frame;
  for (let i = 0; i < 80 && !frame; i++) {
    const el = await made.page.$("iframe[data-window]");
    const f = el && (await el.contentFrame());
    if (f && f.url().includes("/settings")) frame = f;
    else await made.page.waitForTimeout(250);
  }
  assert.ok(frame, "a window of the settings");
  // The first page is there (and listens for the desktop) before the next.
  await frame.locator(".sub-head h1, .sh").first().waitFor({ timeout: 20000 });
  await made.page.waitForTimeout(500);
  return { ...made, frame };
}

/** The KI-Agent's settings need its capabilities (the shared fixtures have none). */
async function agentState(ctx) {
  const cap = (id, app, sensitive = false) => ({
    id,
    title: id,
    app,
    sensitive,
    effective: "ask",
    ceiling: "auto",
  });
  const capabilities = [
    cap("agent.example", "agent"),
    cap("calendar.create", "calendar"),
    cap("calendar.invite", "calendar", true),
  ];
  const json = (route, body) =>
    route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
  await ctx.route("**/api/v1/personal-agent/state", (route) =>
    json(route, { capabilities, chats: [], jobs: [], settings: {} }),
  );
  await ctx.route("**/api/v1/personal-agent/limits/*", (route) =>
    json(route, { rights: {}, defaults: { "agent.example": "auto" } }),
  );
}

/** The window's page goes to `path` the way a link would (client side). */
async function go(page, frame, path) {
  await page.evaluate((href) => {
    document
      .querySelector("section.win iframe")
      .contentWindow.postMessage({ type: "titanos-goto", href }, location.origin);
  }, path);
  await frame.waitForURL((u) => u.pathname + u.search === path, { timeout: 10000 });
}

/** Words of four or more letters on two lines (no hyphen), as test-ui-word-breaks. */
function brokenWords() {
  const found = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  let node;
  while ((node = walker.nextNode())) {
    const el = node.parentElement;
    if (!el || el.closest("script,style,code,pre,.mono,input,textarea,select,option")) continue;
    const style = getComputedStyle(el);
    if (style.visibility === "hidden" || style.display === "none") continue;
    for (const m of node.textContent.matchAll(/[\p{L}\p{N}]{4,}/gu)) {
      const range = document.createRange();
      range.setStart(node, m.index);
      range.setEnd(node, m.index + m[0].length);
      const tops = new Set(
        [...range.getClientRects()].filter((r) => r.width > 0).map((r) => Math.round(r.top)),
      );
      if (tops.size > 1) found.push(`${m[0]} <${el.tagName.toLowerCase()} class="${el.className}">`);
    }
  }
  return found;
}

/** Sideways scrolling of the page or of a part of it (tables and code may scroll). */
function sideways() {
  const out = [];
  const d = document.documentElement;
  if (d.scrollWidth > d.clientWidth + 1) out.push(`page ${d.scrollWidth - d.clientWidth} px`);
  for (const el of document.querySelectorAll("main *")) {
    if (el.closest("pre, textarea, table, .table-wrap, .tabs, [role=tablist], code")) continue;
    const s = getComputedStyle(el);
    if (el.scrollWidth > el.clientWidth + 1 && /(auto|scroll)/.test(s.overflowX))
      out.push(`${el.tagName.toLowerCase()}.${el.className} scrolls sideways`);
  }
  return out;
}

/** The head of a page: back button, search, large title, its sentence. */
function head() {
  const h = document.querySelector(".sub-head");
  if (!h) return null;
  const back = h.querySelector("a.round-btn");
  const title = h.querySelector("h1.large-title");
  const r = title?.getBoundingClientRect();
  return {
    back: back ? new URL(back.href).pathname + new URL(back.href).search : "",
    backName: back?.getAttribute("aria-label") ?? "",
    search: !!h.querySelector("button[data-settings-search]"),
    title: title?.textContent.trim() ?? "",
    titleShown: !!r && r.width > 0 && r.height > 0,
    titleSize: title ? parseFloat(getComputedStyle(title).fontSize) : 0,
    intro: h.querySelector(".sub-intro")?.textContent.trim() ?? "",
  };
}

/** A row of a group alone in a wrapper without the class that passes the block through. */
function lonelyRows() {
  return [...document.querySelectorAll("main .sgroup .srow")]
    .filter((row) => {
      const parent = row.parentElement;
      if (parent.classList.contains("sgroup") || parent.closest(".srow")) return false;
      if (parent.classList.contains("srow-pass")) return false;
      // Rows of their own list inside a row's parts are not the group's rows.
      return parent.closest(".sgroup") && !parent.closest(".srow-block, dialog");
    })
    .map((row) => row.querySelector(".srow-title")?.textContent.trim() ?? row.className);
}

async function checkPage(page, frame, path, label) {
  await frame.locator(".sub-head h1").waitFor({ timeout: 15000 });
  // Let the page load its data (rows appear after the first answer).
  await page.waitForTimeout(700);
  assert.equal(await page.locator("section.win nav.side").count(), 0, `${label}: no side bar`);
  const h = await frame.evaluate(head);
  assert.ok(h, `${label}: head`);
  assert.ok(h.back.startsWith("/settings"), `${label}: back button (${h.back})`);
  assert.match(h.backName, /^Zurück zu „.+“$/, `${label}: back button has a name`);
  assert.ok(h.search, `${label}: search button`);
  assert.ok(h.title && h.titleShown, `${label}: large title visible`);
  assert.ok(h.titleSize >= 24, `${label}: title is large (${h.titleSize}px)`);
  if (!path.includes("/") || path === "backups/restore")
    assert.ok(h.intro.length > 0, `${label}: one sentence below the title`);
  assert.deepEqual(await frame.evaluate(sideways), [], `${label}: sideways`);
  assert.deepEqual(await frame.evaluate(cutTextIn), [], `${label}: cut text`);
  assert.deepEqual(await frame.evaluate(brokenWords), [], `${label}: broken words`);
  assert.deepEqual(await frame.evaluate(lonelyRows), [], `${label}: rows outside their block`);
  return h;
}

// --- every page in a window, wide and narrow ----------------------------------
for (const width of [1100, 520]) {
  await test(`window ${width} px: every page without side bar, with back and large title`, async () => {
    const { ctx, page, frame } = await openWindow(width);
    const problems = [];
    for (const { path, back } of pagesFor(true)) {
      const href = `/settings/${path}`;
      try {
        await go(page, frame, href);
        const h = await checkPage(page, frame, path, `${href} @${width}`);
        assert.equal(h.back, back, `${href}: back leads to ${back}`);
        // The owner's report of 29.11.2026: the KI-Agent's page in rows too –
        // the account, the web search, the speed test and every right.
        if (path === "agent") {
          await frame.locator("#rights-calendar .srow").first().waitFor({ timeout: 8000 });
          const loose = await frame.evaluate(
            () =>
              document.querySelectorAll(
                "main :is(.pa-settings-card, .pa-field, .pa-rights)",
              ).length,
          );
          assert.equal(loose, 0, "agent: no own cards or loose fields");
          for (const id of ["users", "web", "speedtest", "rights-agent", "rights-calendar"])
            assert.ok(
              (await frame.locator(`#${id} > .srow`).count()) > 0,
              `agent: #${id} has rows`,
            );
        }
        if (shots && ["network", "speech", "backups", "access", "updates", "backups/restore", "agent"].includes(path))
          await page
            .locator("section.win")
            .screenshot({ path: `${shots}/${width}-${path.replace("/", "-")}.png` });
      } catch (err) {
        problems.push(`${href}: ${err.message.split("\n")[0]}`);
      }
    }
    assert.deepEqual(problems, []);
    await ctx.close();
  });
}

await test("window: back leads to the area, a page below a page to that page", async () => {
  const { ctx, page, frame } = await openWindow(1100, { href: "/settings/speech" });
  await frame.locator(".sub-head h1").waitFor({ timeout: 15000 });
  await frame.getByRole("link", { name: "Zurück zu „Apps, KI und Smart Home“" }).click();
  await frame.waitForURL((u) => u.pathname === "/settings" && u.search === "?area=smarthome");
  await frame.locator('[data-pill="smarthome"][aria-selected="true"]').waitFor();
  await go(page, frame, "/settings/backups/coverage");
  await frame.locator(".sub-head h1").waitFor();
  await page.waitForTimeout(500);
  await frame.getByRole("link", { name: "Zurück zu „Sicherungen“" }).click();
  await frame.waitForURL((u) => u.pathname === "/settings/backups");
  await frame.getByRole("heading", { level: 1, name: "Sicherungen" }).waitFor();
  await ctx.close();
});

await test("window: the search button leads to the start page's search", async () => {
  const { ctx, page, frame } = await openWindow(1100, { href: "/settings/network" });
  await frame.locator(".sub-head h1").waitFor({ timeout: 15000 });
  await page.waitForTimeout(500);
  await frame.getByRole("button", { name: "In allen Einstellungen suchen" }).click();
  await frame.waitForURL((u) => u.pathname === "/settings");
  await frame.locator('.home-search input[type="search"]:focus').waitFor({ timeout: 8000 });
  await frame.locator('.home-search input[type="search"]').fill("ssh");
  // The hits settle a moment after the first one shows (test-ui-windows).
  await frame
    .waitForFunction(
      () =>
        document.querySelector(".groups .hit .srow-title")?.textContent?.trim() ===
        "SSH-Zugang einschalten",
      null,
      { timeout: 8000 },
    )
    .catch(() => {});
  const first = (await frame.locator(".groups .hit .srow-title").first().innerText()).trim();
  assert.equal(first, "SSH-Zugang einschalten");
  // The menu bar's "Einstellungen suchen" on a page does the same.
  await go(page, frame, "/settings/about");
  await frame.locator(".sub-head h1").waitFor();
  await page.waitForTimeout(500);
  await page.locator('[data-menu="file"]').first().click();
  await page.getByRole("menuitem", { name: /Einstellungen suchen/ }).click();
  await frame.waitForURL((u) => u.pathname === "/settings");
  await frame.locator('.home-search input[type="search"]:focus').waitFor({ timeout: 8000 });
  await ctx.close();
});

await test("window, light theme: the head is readable", async () => {
  const { ctx, page, frame } = await openWindow(800, { theme: "hell", href: "/settings/wireguard" });
  await checkPage(page, frame, "wireguard", "wireguard hell");
  if (shots) await page.locator("section.win").screenshot({ path: `${shots}/800-wireguard-hell.png` });
  await ctx.close();
});

await test("window, role user: its pages, back to an area it sees", async () => {
  const { ctx, page, frame } = await openWindow(1100, { role: "user", href: "/settings/appearance" });
  const problems = [];
  for (const { path, back } of pagesFor(false)) {
    const href = `/settings/${path}`;
    try {
      await go(page, frame, href);
      const h = await checkPage(page, frame, path, `user ${href}`);
      assert.equal(h.back, back, `user ${href}: back leads to ${back}`);
    } catch (err) {
      problems.push(`${href}: ${err.message.split("\n")[0]}`);
    }
  }
  assert.deepEqual(problems, []);
  await frame.getByRole("link", { name: /^Zurück zu/ }).click();
  await frame.waitForURL((u) => u.pathname === "/settings");
  await frame.locator('[role="tablist"] [aria-selected="true"]').waitFor();
  await ctx.close();
});

// --- the phone keeps its own bar -------------------------------------------------
await test("phone 390 px: the phone's bar, no second back button, large title", async () => {
  const made = await fixture("owner", "graphit", 390, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    isMobile: true,
    hasTouch: true,
    viewport: { width: 390, height: 844 },
  });
  await agentState(made.ctx);
  for (const path of ["network", "speech", "backups", "backups/coverage", "about"]) {
    await made.page.goto(`${base}/settings/${path}`);
    await made.page.locator("h1.large-title").waitFor({ timeout: 15000 });
    await made.page.waitForTimeout(500);
    assert.equal(await made.page.locator(".sub-head").count(), 0, `${path}: no desktop head`);
    assert.deepEqual(await made.page.evaluate(sideways), [], `phone ${path}: sideways`);
    assert.deepEqual(await made.page.evaluate(cutTextIn), [], `phone ${path}: cut text`);
    if (shots && path === "network")
      await made.page.screenshot({ path: `${shots}/390-network.png` });
  }
  await made.ctx.close();
});

assert.deepEqual(
  errors.filter((e) => !/Failed to load resource/.test(e)),
  [],
  "browser errors",
);
await browser.close();
if (failed) {
  console.log(`${failed} failed`);
  process.exit(1);
}
console.log("all passed");

// PLAN 64: TitanOS on the phone – the home grid is not cut off (search below
// the status bar, sticky, nothing sideways), Docker apps are in the grid
// (also an app whose address is a template the browser cannot use), they
// open full screen in the remote view and Back returns; a program opens with
// its bar; the cluster switcher sits beside the search and the bar names the
// node being managed. Phone emulation (isMobile, touch, 3x) at 390×844 and
// 430×932. Isolated API data only; nothing reaches a NAS. Not a real iPhone.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5261 node scripts/test-ui-phone.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5261";
const out = process.env.UI_OUTPUT || "out/validation/phone";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

const nodes = {
  manages: true,
  version: "0.61.0",
  nodes: [
    {
      id: "n1",
      name: "titan",
      self: true,
      online: true,
      version: "0.61.0",
      compatible: true,
    },
    {
      id: "n2",
      name: "thor",
      self: false,
      online: true,
      version: "0.61.0",
      compatible: true,
    },
    {
      id: "n3",
      name: "loki-mit-langem-namen",
      self: false,
      online: false,
      version: "0.61.0",
      compatible: true,
    },
  ],
};
// What GET /apps/mine sends: with an HTTPS name, with a port only, and with a
// catalog template the browser cannot turn into an address.
const mine = [
  {
    app: "immich",
    title: "Immich",
    url: "https://immich.nas.local",
    running: true,
  },
  { app: "jellyfin", url: "", webui: "8096", running: true },
  {
    app: "paperless",
    url: "",
    webui: "http://[IP]:[PORT:8000]/",
    running: false,
  },
];

async function phone(width, height, { cluster = true, node = "" } = {}) {
  const made = await create("owner", "graphit", width, "de", {
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 3,
    viewport: { width, height },
  });
  const { ctx, page, data } = made;
  await ctx.addInitScript((node) => {
    localStorage.removeItem("titanos.layout");
    if (node) sessionStorage.setItem("titanos.cluster.node", node);
  }, node);
  data.prefs.desktop = {
    version: 1,
    wallpaper: { source: "builtin", id: "wave", live: false },
  };
  await ctx.route("**/api/v1/**", async (route) => {
    const p = new URL(route.request().url()).pathname.slice(7);
    // A managed node answers through the cluster: the same test data.
    const path = p.replace(/^\/cluster\/nodes\/n\d\/api/, "");
    if (path === "/apps/mine") return route.fulfill({ json: { apps: mine } });
    if (path === "/cluster/nodes")
      return route.fulfill(
        cluster
          ? { json: nodes }
          : {
              status: 404,
              json: { error: { code: "not_found", message: "x" } },
            },
      );
    if (path !== p)
      return route.continue({ url: route.request().url().replace(p, path) });
    return route.fallback();
  });
  await page.goto(base + "/");
  await page.locator("[data-nord-home]").waitFor({ timeout: 15000 });
  // §121: the start page – the NAS's name with its switcher, search and bell as round buttons.
  const search = await page.getByRole("button", { name: "Programme und Seiten suchen …", exact: true }).first().boundingBox();
  assert.ok(search && search.width >= 44 && search.height >= 44, "search is a full touch target");
  assert.equal(await page.locator(".nord-header").count(), 0, "no bar of the old start page");
  if (cluster) {
    await page.locator(".start .trigger").tap();
    const menu = page.locator(".start [role=menu]");
    await menu.getByRole("menuitemradio", {name:/thor/}).waitFor();
    assert.equal(await menu.getByRole("menuitemradio", {name:/loki/}).isDisabled(), true);
    const box = await menu.boundingBox();
    assert.ok(box.x >= 0 && box.x + box.width <= width, "the cluster menu fits the home screen");
    await page.keyboard.press("Escape");
  }
  // The pages with widgets of PLAN 87 stay reachable (Anpassen › Seiten mit Widgets).
  await page.goto(base + "/?phone=pages");
  await page.locator(".home").waitFor();
  await page.waitForTimeout(900);
  return made;
}

const noSideways = async (page, width, what) =>
  assert.ok(
    (await page.evaluate(() => document.documentElement.scrollWidth)) <= width,
    `${what}: nothing wider than the screen`,
  );

for (const [width, height] of [
  [390, 844],
  [430, 932],
]) {
  const label = `${width}`;
  const { ctx, page } = await phone(width, height);
  // Not cut off: the search lies fully on the screen, not zoomed.
  const search = await page.locator(".home .search").boundingBox();
  assert.ok(search.y >= 0, `search starts on the screen (${search.y})`);
  assert.ok(search.height >= 40, "search is a full touch target");
  assert.equal(
    await page.evaluate(() => window.visualViewport?.scale ?? 1),
    1,
    "not zoomed",
  );
  assert.equal(
    await page.evaluate(() => window.scrollY),
    0,
    "home starts at its top",
  );
  await noSideways(page, width, "home");
  // Docker apps in the grid, the template one too.
  for (const name of ["Immich", "jellyfin", "paperless"])
    await page.locator(".grid .app", { hasText: name }).first().waitFor();
  const font = await page
    .locator(".home .search input")
    .evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
  assert.ok(font >= 16, "search field ≥ 16 px (no zoom on focus)");
  await page.screenshot({ path: `${out}/01-home-${label}.png` });
  // The bar sticks while the grid scrolls.
  await page.evaluate(() => window.scrollTo(0, 400));
  await page.waitForTimeout(200);
  const stuck = await page.locator(".home .top").boundingBox();
  assert.ok(
    Math.abs(stuck.y) <= 1,
    `search bar sticks at the top (${stuck.y})`,
  );
  await page.evaluate(() => window.scrollTo(0, 0));
  // PLAN 79-10: the button "Menü" top left, the search next to it, no avatar;
  // the menu opens across the width with its two groups of buttons, nothing
  // overlaps or leaves the screen.
  assert.equal(await page.locator(".home .account").count(), 0, "no avatar");
  const menuButton = page.locator(".home [data-menu-button]");
  const mb = await menuButton.boundingBox();
  const sb = await page.locator(".home .search").boundingBox();
  assert.equal((await menuButton.innerText()).trim(), "Menü");
  assert.ok(
    mb.x < sb.x && mb.height >= 44,
    "menu button precedes the page search and is a full touch target",
  );
  assert.ok(sb.x >= mb.x + mb.width, "search right of the menu button");
  assert.ok(sb.width >= 90, `search wide enough to type (${sb.width})`);
  await menuButton.tap();
  const launcher = page.locator(".launcher.phone");
  await launcher.waitFor();
  await page.waitForTimeout(300);
  const lb = await launcher.boundingBox();
  assert.ok(lb.x >= 0 && lb.x + lb.width <= width, "menu on the screen");
  assert.ok(lb.width >= width - 24, `menu across the width (${lb.width})`);
  assert.ok(lb.y >= mb.y + mb.height, "menu below the bar");
  assert.ok(lb.y + lb.height <= height, "menu ends on the screen");
  assert.deepEqual(
    await launcher
      .locator("[data-menu-do]")
      .evaluateAll((els) => els.map((el) => el.dataset.menuDo)),
    [
      "account",
      "settings",
      "updates",
      "appcenter",
      "logout",
      "restart",
      "shutdown",
    ],
  );
  const buttons = await launcher
    .locator(".fb, .chip, .link")
    .evaluateAll((els) =>
      els.map((el) => {
        const r = el.getBoundingClientRect();
        return {
          text: el.textContent.trim(),
          l: r.left,
          r: r.right,
          t: r.top,
          b: r.bottom,
          cut: el.scrollWidth > el.clientWidth + 1,
        };
      }),
    );
  for (const b of buttons) {
    assert.ok(!b.cut, `not cut off: ${b.text}`);
    assert.ok(b.l >= lb.x && b.r <= lb.x + lb.width + 1, `inside: ${b.text}`);
  }
  for (const a of buttons)
    for (const b of buttons)
      if (a !== b)
        assert.ok(
          a.r <= b.l + 1 || b.r <= a.l + 1 || a.b <= b.t + 1 || b.b <= a.t + 1,
          `overlap: ${a.text} / ${b.text}`,
        );
  await noSideways(page, width, "menu");
  await page.screenshot({ path: `${out}/01b-menue-${label}.png` });
  // The search of the bar filters the menu too; arranging works by touch.
  await page.locator(".home .search input").fill("speich");
  assert.deepEqual(
    await launcher
      .locator(".prog")
      .evaluateAll((els) =>
        els.map((el) =>
          el.querySelector(":scope > span:last-child").textContent.trim(),
        ),
      ),
    ["Speicher"],
  );
  await page.locator(".home .search input").fill("");
  await launcher.locator("[data-menu-arrange]").tap();
  const firstTwo = async () =>
    (
      await launcher
        .locator(".prog")
        .evaluateAll((els) =>
          els.map((el) =>
            el.querySelector(":scope > span:last-child").textContent.trim(),
          ),
        )
    ).slice(0, 2);
  const start = await firstTwo();
  await launcher.locator(".cell").nth(1).locator('[data-move="back"]').tap();
  assert.deepEqual(
    await firstTwo(),
    [start[1], start[0]],
    "reordered by touch",
  );
  await launcher.locator("[data-menu-reset]").tap();
  assert.deepEqual(await firstTwo(), start);
  // A touch beside the menu closes it.
  await menuButton.tap();
  await launcher.waitFor({ state: "detached" });
  // Cluster switcher beside the search; its menu stays on the screen.
  const trigger = page.locator(".home .node button.trigger");
  await trigger.waitFor();
  const t = await trigger.boundingBox();
  assert.ok(t.width >= 44 && t.height >= 44, "switcher is a 44 px target");
  await trigger.tap();
  const menu = page.locator(".home .node .menu");
  await menu.waitFor();
  const m = await menu.boundingBox();
  assert.ok(
    m.x >= 0 && m.x + m.width <= width + 0.5,
    "node menu inside the screen",
  );
  for (const box of await menu
    .locator("button")
    .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height)))
    assert.ok(box >= 43.5, `node entries are 44 px high (${box})`);
  await noSideways(page, width, "node menu");
  await page.screenshot({ path: `${out}/02-cluster-${label}.png` });
  await page.keyboard.press("Escape");
  // A Docker app opens full screen in its remote view; Back returns.
  await page.locator(".grid .app", { hasText: "paperless" }).first().tap();
  const full = page.locator(".remote-full");
  await full.waitFor();
  const f = await full.boundingBox();
  assert.ok(
    f.x === 0 && f.y === 0 && f.width === width && f.height >= height - 1,
    "full screen",
  );
  await noSideways(page, width, "remote view");
  await page.screenshot({ path: `${out}/03-docker-app-${label}.png` });
  await page.getByRole("button", { name: "Zum Startbildschirm" }).first().tap();
  await full.waitFor({ state: "detached" });
  await page.locator(".grid .app", { hasText: "Immich" }).first().waitFor();
  // A program of TitanOS: its bar at the top, the page below, Back to the grid.
  await page.locator(".grid .app", { hasText: "Speicher" }).first().tap();
  const bar = page.locator("header.phone-bar");
  await bar.waitFor();
  const b = await bar.boundingBox();
  assert.ok(b.y >= 0 && b.y <= 1, "program bar at the top");
  await page.waitForTimeout(800);
  await noSideways(page, width, "program page");
  await page.screenshot({ path: `${out}/04-programm-${label}.png` });
  await bar.locator("button").first().tap();
  await page.locator("[data-nord-home]").waitFor();
  await ctx.close();
}

// Managing another node: its name stays in the program bar.
{
  const { ctx, page } = await phone(390, 844, { node: "n2" });
  // PLAN 87: Docker sits in the phone's dock (no label there, its name is the button's).
  await page.locator('.home [data-home-key="app:docker"]').first().tap();
  // §121: the bar names the node below the program, marked while another node is managed.
  const chip = page.locator("header.phone-bar .heading small.managing");
  await chip.waitFor();
  assert.equal((await chip.textContent()).trim(), "thor");
  await page.waitForTimeout(800);
  await page.screenshot({ path: `${out}/05-anderer-node.png` });
  await ctx.close();
}

// Not in a cluster: the switcher names this NAS by its own host name
// (WEB-UI.md, Nordlicht auf dem Handy) and offers no other NAS.
{
  const { ctx, page } = await phone(390, 844, { cluster: false });
  const name = (await page.locator(".home .node .current-name").textContent()).trim();
  assert.equal(name, "titan-test", "the switcher names this NAS");
  await ctx.close();
}

// 1.03: a setting of the home screen the NAS could not save is a short
// notice at the bottom, also on the phone: on the screen, whole, its close
// button a 44 px target.
{
  const { ctx, page } = await phone(390, 844, { cluster: false });
  await ctx.route("**/api/v1/preferences/desktop", (route) =>
    route.request().method() === "PUT"
      ? route.fulfill({
          status: 500,
          json: { error: { code: "config_write_failed", message: "x" } },
        })
      : route.fallback(),
  );
  await page.locator(".home [data-menu-button]").tap();
  const launcher = page.locator(".launcher.phone");
  await launcher.waitFor();
  await launcher.locator("[data-menu-arrange]").tap();
  await launcher.locator(".cell").nth(1).locator('[data-move="back"]').tap();
  const toast = page.locator('[role="alert"][data-toast="error"]');
  await toast.waitFor({ timeout: 5000 });
  await page.waitForTimeout(400);
  assert.match(
    await toast.innerText(),
    /Einstellungen des Arbeitsplatzes ließen sich nicht speichern/,
  );
  const box = await toast.boundingBox();
  assert.ok(box.x >= 0 && box.x + box.width <= 390, "notice on the screen");
  assert.ok(box.y + box.height <= 844, "notice above the lower edge");
  const close = await toast.getByRole("button").boundingBox();
  assert.ok(close.width >= 44 && close.height >= 44, "close is 44 px");
  await noSideways(page, 390, "notice");
  await page.screenshot({ path: `${out}/hinweis-unten-handy.png` });
  await ctx.close();
}

// PLAN 69/78, 1.47 (§127): the control panel on a phone is one list – the
// card of the NAS, its buttons, every area with its pages in one column (no
// overview cards, no NAS column, no "?area=" level), the shortcuts. "?area="
// scrolls to the area's heading; the arrow of the bar goes from a page back
// to that heading, from the list home. Long names like "Benachrichtigungen"
// stay whole, nothing leaves the screen.
{
  const { ctx, page } = await phone(390, 844, { cluster: false });
  await page.goto(base + "/settings");
  const tile = page
    .locator("a.srow", { hasText: "Benachrichtigungen" })
    .first();
  await tile.waitFor({ timeout: 15000 });
  const column = async (what, container) => {
    const boxes = await page.locator(container).locator("a.srow").evaluateAll((items) =>
      items.map((li) => {
        const r = li.getBoundingClientRect();
        return { l: Math.round(r.left), r: r.right };
      }),
    );
    assert.equal(
      new Set(boxes.map((b) => b.l)).size,
      1,
      `${what}: one column (${boxes.map((b) => b.l)})`,
    );
    for (const b of boxes)
      assert.ok(b.r <= 391, `${what}: rows inside the screen (${b.r})`);
    return boxes.length;
  };
  const groups = '#settings-home-results .sgroup[id^="settings-home-group-"]';
  // The phone has no side bar: it keeps the search, then the NAS, the areas.
  await page.getByRole("searchbox", { name: "Einstellungen suchen" }).waitFor();
  await page.locator('#settings-home-nas a.card[href="/settings/about"]').waitFor();
  const shortcuts = await page.locator("#settings-tasks a.srow").evaluateAll((links) =>
    links.map((link) => link.getBoundingClientRect().toJSON()),
  );
  assert.equal(new Set(shortcuts.map((box) => Math.round(box.left))).size, 2, "quick tasks in two columns");
  assert.ok(shortcuts.every((box) => box.left >= 0 && box.right <= 391), "all quick tasks fit");
  assert.ok((await page.locator(groups).count()) >= 5, "the areas as groups");
  assert.ok((await column("pages of the areas", groups)) >= 5, "the pages as rows");
  // The overview cards and the NAS's bars only where there is room: not on the phone.
  await page.waitForTimeout(400);
  assert.equal(await page.locator(".overview").count(), 0, "no overview cards");
  assert.equal(await page.locator("#settings-home-nas .nas-bars").count(), 0, "no bars");
  assert.equal(await page.locator('a.srow[href*="?area="]').count(), 0, "no area level");
  const name = tile.locator(".srow-title");
  const lines = await name.evaluate((el) =>
    Math.round(
      el.getBoundingClientRect().height /
        parseFloat(getComputedStyle(el).lineHeight || "20"),
    ),
  );
  assert.ok(lines <= 1, `name on one line (${lines})`);
  await noSideways(page, 390, "settings areas");
  await page.screenshot({ path: `${out}/settings-one-column.png` });
  // An area of the list: its pages under its name, in one column.
  const network = "#settings-home-group-network";
  assert.ok((await column("pages of an area", network)) >= 3, "the area's pages");
  // A page of it, and the arrow of the bar back to the area's heading.
  await page.locator(`${network} a.srow[href="/settings/network"]`).tap();
  await page.waitForURL(/\/settings\/network$/);
  await page
    .locator("header.phone-bar")
    .getByRole("button", { name: "Eine Ebene zurück" })
    .tap();
  await page.waitForURL(/\/settings\?area=network$/);
  await page.waitForFunction(
    (sel) => {
      const bar = document.querySelector("header.phone-bar");
      const h = document.querySelector(`${sel} h2`);
      if (!bar || !h) return false;
      const top = h.getBoundingClientRect().top;
      const under = bar.getBoundingClientRect().bottom;
      return top >= under - 1 && top < under + 80;
    },
    network,
    { timeout: 8000 },
  );
  // Still the whole list (it is the top level), scrolled there.
  await tile.waitFor({ state: "attached" });
  await noSideways(page, 390, "settings area");
  await page.screenshot({ path: `${out}/settings-area.png` });
  // From the list the arrow leads home.
  await page
    .locator("header.phone-bar")
    .getByRole("button", { name: "Zum Startbildschirm", exact: true })
    .tap();
  await page.waitForURL((url) => url.pathname === "/");
  await ctx.close();
}

await browser.close();
const relevant = errors.filter(
  (e) => !/Failed to load resource|net::ERR/.test(e),
);
assert.deepEqual(relevant, [], "no script errors");
console.log(
  "PASS phone home not cut, Docker apps, remote full screen, program bar, cluster switcher",
);

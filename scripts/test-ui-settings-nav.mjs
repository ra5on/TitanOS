// PLAN 86 (owner 13.11.2026, variant A, draft 1) and 1.47 (§127, owner
// 28.11.2026): the start page of Systemsteuerung – the NAS beside the list,
// the areas as pills (keyboard too), the page's search and every area as a
// group; the window shows no side bar there. 1.51 (§138-4): the pages below
// it have none either – a round back button to their area (a page below a
// page to that page), the search of all settings, the large title – and the
// search finds every single setting and leads to its row (tab chosen, rows
// opened, the row marked). Also: a normal
// account's start page and column, old "?area=" links, the phone's one list
// (NAS card, buttons, every area, "?area=" scrolls to its heading, the arrow
// back) and its search. No sideways scroll, no cut text. Isolated API data
// only.
//
// SETTINGS_NAV_SHOTS=dir also writes the pictures for the owner (light,
// deviceScaleFactor 2) with German names.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5264 node scripts/test-ui-settings-nav.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5264";
const out = process.env.UI_OUTPUT || "out/validation/settings-nav";
const owner = process.env.SETTINGS_NAV_SHOTS || "";
await mkdir(out, { recursive: true });
if (owner) await mkdir(owner, { recursive: true });
const errors = [],
  create = fixtureFactory(browser, errors);
/** Checks that failed but let the run go on; the run fails at its end. */
const failed = [];

async function shot(page, name) {
  await page.waitForTimeout(250);
  await page.screenshot({ path: `${out}/${name}.png`, animations: "disabled" });
  if (owner)
    await page.screenshot({
      path: `${owner}/${name}.png`,
      animations: "disabled",
    });
}

/** The desktop with one window of Systemsteuerung at `path`. */
async function desk(role = "owner", path = "/settings", width = 1280) {
  const height = 860;
  const made = await create(role, "hell", width, "de", {
    nativeShell: true,
    deviceScaleFactor: 2,
    viewport: { width, height },
  });
  // Tailscale installed: its row on Netzwerk › Fernzugriff opens to its parts.
  made.data.plugins = {
    driverUpdate: null,
    volume: "Data",
    kernel: "test",
    plugins: [
      {
        name: "tailscale",
        title: "Tailscale",
        description: { de: "Fernzugriff", en: "Remote access" },
        version: "1.0.0",
        installed: true,
        enabled: true,
        active: true,
        official: true,
        category: "remote",
        services: [],
        modules: [],
        problem: "",
        update: null,
      },
    ],
    catalog: { state: "ready" },
    recommendations: [],
    dismissed: 0,
    sources: [],
  };
  await made.ctx.addInitScript(
    ({ path, width, height }) => {
      localStorage.setItem(
        "titanos.desktop.windows.alex",
        JSON.stringify([
          {
            id: "w1",
            app: "app:settings",
            href: path,
            title: "Einstellungen",
            x: 8,
            y: 4,
            w: width - 16,
            h: height - 110,
            z: 10,
            minimized: false,
            snap: null,
          },
        ]),
      );
    },
    { path, width, height },
  );
  await made.page.goto(base + "/");
  const side = made.page.locator("section.win nav.side");
  const frame = made.page.frameLocator("section.win iframe").first();
  await frame.locator("main").first().waitFor({ timeout: 20000 });
  // 1.47: the start page draws its own column; 1.51: the pages below it
  // begin with the back button and the large title (no side bar).
  if (path.split("?")[0] === "/settings")
    await frame.locator("#settings-home-nas").waitFor({ timeout: 20000 });
  else await frame.locator(".sub-head").waitFor({ timeout: 20000 });
  await fonts(made.page);
  return { ...made, side, frame };
}

/** The document of the window's page (for checks inside it). */
async function winFrame(page) {
  const handle = await page.locator("section.win iframe").first().elementHandle();
  return handle.contentFrame();
}

async function fonts(page) {
  await page.evaluate(async () => {
    for (const f of ['400 14px "IBM Plex Sans"', '600 14px "IBM Plex Sans"'])
      await document.fonts.load(f);
    await document.fonts.ready;
  });
}

/** The address of the window's page, once it is `href`. */
function at(page, href) {
  return page.waitForFunction(
    (href) => {
      const loc =
        document.querySelector("section.win iframe")?.contentWindow?.location;
      return loc && loc.pathname + loc.search + loc.hash === href;
    },
    href,
    { timeout: 10000 },
  );
}

/** The pills of the start page, as text. */
async function pillTexts(scope) {
  return (await scope.locator('[role="tablist"] [role="tab"]').allInnerTexts()).map(
    (s) => s.trim(),
  );
}

/** The chosen pill (none while searching). */
async function selectedPill(scope) {
  const on = scope.locator('[role="tablist"] [role="tab"][aria-selected="true"]');
  return (await on.count()) ? (await on.innerText()).trim() : null;
}

/** The headings of the groups of the start page's list. */
function groupTitles(scope) {
  return scope
    .locator(
      '#settings-home-results > .sgroup[id^="settings-home-group-"] > .sgroup-head .sgroup-title',
    )
    .evaluateAll((h) => h.map((x) => x.textContent.trim()));
}

async function sound(target, name) {
  const overflow = await target.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );
  assert.ok(overflow <= 1, `${name}: page scrolls sideways by ${overflow}px`);
  const cut = await target.evaluate(cutTextIn);
  assert.deepEqual(cut, [], `${name}: cut text`);
}

// 1.42 (§127): the areas and their names (settingshome.group.*).
const ownerGroups = [
  "System",
  "Persönlich",
  "Daten und Speicher",
  "Netzwerk",
  "Sicherheit und Zugriff",
  "Hardware und Energie",
  "Integrationen",
];
const userGroups = [
  "System",
  "Persönlich",
  "Sicherheit und Zugriff",
  "Hardware und Energie",
  "Integrationen",
];
// 1.47: the short names of the pills (settings147.pill.*).
const ownerPills = [
  "System",
  "Persönlich",
  "Daten",
  "Netzwerk",
  "Sicherheit",
  "Hardware",
  "Integrationen",
];
const userPills = ["System", "Persönlich", "Sicherheit", "Hardware", "Integrationen"];

// --- 1. The start page in a window: no side bar, the NAS, pills, search ---
// 1.47 (§127): /settings draws its own column (the NAS) beside the pills,
// the search and every area as a group; the window shows no side bar there.
// The pages below keep the window's column: areas, accordion, keyboard.
{
  const { ctx, page, side, frame } = await desk("owner", "/settings");
  const inner = await winFrame(page);
  assert.equal(await side.count(), 0, "no window side bar on the start page");
  const nas = frame.locator("#settings-home-nas");
  await nas.locator(".facts").waitFor();
  assert.deepEqual(
    (await nas.locator(".facts dt").allInnerTexts()).map((s) => s.trim()),
    ["Version", "Gerät", "Adresse", "Läuft seit"],
  );
  assert.deepEqual(
    (await nas.locator(".actions button").allInnerTexts()).map((s) => s.trim()),
    ["Sperren", "Abmelden", "Neu starten …", "Herunterfahren …"],
  );
  await nas.locator('.nas-bars [role="meter"]').first().waitFor();
  await frame.locator("#settings-home-nas-todo .sgroup-title").waitFor();
  assert.deepEqual(await pillTexts(frame), ["Alle", ...ownerPills]);
  assert.equal(await selectedPill(frame), "Alle");
  assert.deepEqual(await groupTitles(frame), ownerGroups);
  await sound(page, "start page");
  await sound(inner, "start page (window)");
  await shot(page, "01-startseite-fenster");

  // A pill shows its area only; arrows, Home and End move between them.
  const hardware = frame.getByRole("tab", { name: "Hardware", exact: true });
  await hardware.click();
  await at(page, "/settings?area=hardware");
  await frame.locator('[data-pill="hardware"][aria-selected="true"]').waitFor();
  assert.deepEqual(await groupTitles(frame), ["Hardware und Energie"]);
  assert.deepEqual(
    await frame
      .locator("#settings-home-group-hardware .srow-title")
      .evaluateAll((t) => t.map((x) => x.textContent.trim())),
    ["Hardware", "Energie", "Temperaturen", "Ein-/Ausschalter", "USV", "Schreibcache"],
  );
  await sound(inner, "pill hardware");
  await shot(page, "02-startseite-hardware");
  await frame.getByRole("tab", { name: "Alle", exact: true }).click();
  await at(page, "/settings");
  await frame.locator('[data-pill="all"][aria-selected="true"]').waitFor();
  await frame.locator('[data-pill="all"]').focus();
  await page.keyboard.press("ArrowRight");
  await at(page, "/settings?area=system");
  await frame.locator('[data-pill="system"]:focus').waitFor();
  assert.deepEqual(await groupTitles(frame), ["System"]);
  await page.keyboard.press("End");
  await at(page, "/settings?area=smarthome");
  await frame.locator('[data-pill="smarthome"]:focus').waitFor();
  assert.equal(await selectedPill(frame), "Integrationen");
  await page.keyboard.press("ArrowRight");
  await at(page, "/settings");
  await frame.locator('[data-pill="all"]:focus').waitFor();
  await page.keyboard.press("ArrowLeft");
  await at(page, "/settings?area=smarthome");
  await page.keyboard.press("Home");
  await at(page, "/settings");
  assert.deepEqual(await groupTitles(frame), ownerGroups);
  // One Tab stop for the pills: Tab goes on to the search.
  await page.keyboard.press("Tab");
  assert.ok(
    await frame
      .locator(".home-search input[type=search]")
      .evaluate((el) => el === document.activeElement),
    "Tab leaves the pills for the search",
  );

  // Ablage › Einstellungen suchen puts the cursor in the page's search.
  await page.locator('[data-menu="file"]').first().click();
  await page.getByRole("menuitem", { name: /Einstellungen suchen/ }).click();
  await page.waitForTimeout(300);
  // Collected, asserted at the end: the rest of the run still checks.
  if (
    !(await frame
      .locator(".home-search input[type=search]")
      .evaluate((el) => el === document.activeElement))
  )
    failed.push("Ablage › Einstellungen suchen focuses the page search");
  // The page's search finds single settings; nothing found says so.
  const search = frame.locator(".home-search input[type=search]");
  await search.fill("Cluster");
  await frame.locator('.groups .hit a.srow[href="/settings/cluster"]').first().waitFor();
  assert.equal(await selectedPill(frame), null, "no pill while searching");
  await sound(inner, "page search");
  await search.fill("xyzzy");
  await frame.getByText("Keine passenden Einstellungen gefunden.").waitFor();
  await frame.getByRole("button", { name: "Suche leeren" }).click();
  assert.equal(await search.inputValue(), "");
  assert.deepEqual(await groupTitles(frame), ownerGroups);

  // A row opens its page. 1.51 (§138-4, owner "wie am Handy"): the pages
  // below have no side bar either – a round back button to the area, the
  // search of all settings at the right, the page's name large.
  await frame
    .locator('#settings-home-group-system a.srow[href="/settings/timezone"]')
    .click();
  await at(page, "/settings/timezone");
  await frame.locator(".sub-head").waitFor();
  assert.equal(await side.count(), 0, "no window side bar on a page");
  await frame
    .getByRole("heading", { name: "Datum und Uhrzeit", exact: true, level: 1 })
    .waitFor();
  assert.ok(
    await frame.locator(".sub-head h1.large-title").isVisible(),
    "the large title is visible",
  );
  await sound(page, "page");
  await shot(page, "03-unterseite-datum");
  // The window's title bar keeps the path with the area; no second path line.
  await page
    .locator("section.win .titlebar .titles", { hasText: "Datum und Uhrzeit" })
    .waitFor();
  assert.equal(
    (await page.locator("section.win .titlebar .titles").innerText())
      .replace(/\s*›\s*/g, " › ")
      .trim(),
    "Einstellungen › System › Datum und Uhrzeit",
  );
  assert.equal(await frame.locator(".set-path").count(), 0);
  // Back leads to the area on the start page.
  await frame.getByRole("link", { name: "Zurück zu „System“" }).click();
  await at(page, "/settings?area=system");
  await frame.locator('[data-pill="system"][aria-selected="true"]').waitFor();
  await settle();
  // A page of another area, and back to that area.
  await frame.getByRole("tab", { name: "Netzwerk", exact: true }).click();
  await at(page, "/settings?area=network");
  await frame.locator('#settings-home-group-network a.srow[href="/settings/cluster"]').click();
  await at(page, "/settings/cluster");
  await frame
    .locator("main h1")
    .filter({ hasText: "Cluster" })
    .waitFor({ state: "attached" });
  await page.waitForTimeout(600);
  assert.equal(await side.count(), 0, "no side bar on Cluster");
  await frame.getByRole("link", { name: "Zurück zu „Netzwerk“" }).click();
  await at(page, "/settings?area=network");
  await settle();
  // A page below a page leads back to that page.
  await goto("/settings/backups/coverage");
  await at(page, "/settings/backups/coverage");
  await settle();
  await frame.getByRole("link", { name: "Zurück zu „Sicherungen“" }).click();
  await at(page, "/settings/backups");
  await settle();

  // Darstellung: the picture of a page with tabs.
  await goto("/settings/appearance");
  await at(page, "/settings/appearance");
  await frame.getByRole("heading", { name: "Sprache und Schrift" }).waitFor();
  await sound(page, "appearance");
  await shot(page, "04-unterseite-darstellung");

  // Old links: an area of before PLAN 86 chooses its pill on the start page;
  // an area that became a page opens that page.
  await goto("/settings?area=accounts");
  await at(page, "/settings?area=accounts");
  await frame.locator('[data-pill="security"][aria-selected="true"]').waitFor();
  assert.deepEqual(await groupTitles(frame), ["Sicherheit und Zugriff"]);
  await settle();
  await goto("/settings?area=cluster");
  await at(page, "/settings/cluster");
  await frame.locator(".sub-head").waitFor();
  assert.equal(await side.count(), 0);
  await settle();
  await ctx.close();

  // Let the window's page finish loading: a second navigation at once would
  // abort the first (SvelteKit then reports its promise as an error).
  async function settle() {
    await frame.locator("main h1").first().waitFor({ state: "attached" });
    await page.waitForTimeout(600);
  }
  function goto(href) {
    return page.evaluate((href) => {
      const frame = document.querySelector("section.win iframe");
      frame.contentWindow.postMessage(
        { type: "titanos-goto", href },
        location.origin,
      );
    }, href);
  }
}

// --- 2. The search: every setting, and a hit leads to its row ------------
// 1.51: the search button of a page leads to the start page's search; the
// menu bar's "Einstellungen suchen" does the same there.
{
  const { ctx, page, side, frame } = await desk("owner", "/settings/about");
  assert.equal(await side.count(), 0);
  const search = frame.locator(".home-search input[type=search]");
  const toSearch = async () => {
    await page.waitForTimeout(600);
    await frame.getByRole("button", { name: "In allen Einstellungen suchen" }).click();
    await at(page, "/settings");
    await frame.locator(".home-search input[type=search]:focus").waitFor();
  };
  const hits = () =>
    frame
      .locator(".groups .hit")
      .evaluateAll((items) =>
        items.map((item) =>
          [item.querySelector(".srow-title"), item.querySelector(".srow-desc")]
            .map((el) => el?.textContent.replace(/\s+/g, " ").trim() ?? "")
            .join(" | "),
        ),
      );
  await toSearch();
  for (const [query, top, picture] of [
    ["Cluster", /^Cluster \|/, "06-suche-cluster"],
    [
      "Sprache",
      /^Sprache \| Darstellung › Farben und Schrift › Sprache und Schrift$/,
      "07-suche-sprache",
    ],
    ["Tailscale", /^Tailscale \| Netzwerk › Fernzugriff$/, "08-suche-tailscale"],
  ]) {
    await search.fill(query);
    await frame.locator(".groups .hit").first().waitFor();
    const found = await hits();
    assert.match(found[0], top, `${query}: ${found.slice(0, 4).join(" || ")}`);
    await shot(page, picture);
  }
  // What the owner did not find before.
  for (const [query, expected] of [
    ["Knoten", /Cluster/],
    ["mehrere NAS", /^Cluster/],
    ["eingeloggt", /Angemeldet bleiben/],
    ["Schriftgröße", /^Schriftgröße/],
    ["Kernel", /Kernel/],
    ["Akzent", /^Akzentfarbe/],
    ["Glocke", /Glocke/],
  ]) {
    await search.fill(query);
    await frame.locator(".groups .hit").first().waitFor();
    assert.ok((await hits()).some((h) => expected.test(h)), query);
  }
  // From another tab of a page: tab chosen, row marked.
  await search.fill("");
  await frame.locator('#settings-home-group-appearance a.srow[href="/settings/appearance"]').click();
  await at(page, "/settings/appearance");
  await frame.locator(".sub-head").waitFor();
  await page.waitForTimeout(600);
  await frame.getByRole("tab", { name: "Feinheiten und Effekte" }).click();
  // Ablage › Einstellungen suchen on a page leads to the search, too.
  await page.locator('[data-menu="file"]').first().click();
  await page.getByRole("menuitem", { name: /Einstellungen suchen/ }).click();
  await at(page, "/settings");
  await frame.locator(".home-search input[type=search]:focus").waitFor();
  await search.fill("Sprache");
  await frame.locator(".groups .hit a.srow").first().click();
  await frame.locator(".srow.found").waitFor();
  assert.equal(
    await frame
      .getByRole("tab", { name: "Farben und Schrift" })
      .getAttribute("aria-selected"),
    "true",
  );
  assert.equal(
    (await frame.locator(".srow.found .srow-title").first().innerText()).trim(),
    "Sprache",
  );
  await shot(page, "09-treffer-geoeffnet-sprache");
  // A part inside a closed row on another page: the row opens, the part is marked.
  await toSearch();
  await search.fill("Internet-Ausgang");
  await frame.locator(".groups .hit a.srow").first().click();
  await frame.locator(".srow-sub.found").waitFor({ timeout: 10000 });
  assert.match(
    await frame.locator(".srow-sub.found .srow-title").first().innerText(),
    /Internet-Ausgang/,
  );
  assert.equal(
    await frame
      .getByRole("tab", { name: "Fernzugriff" })
      .getAttribute("aria-selected"),
    "true",
  );
  await shot(page, "10-treffer-geoeffnet-tailscale");
  // A row on a page whose row is closed: "Angemeldet bleiben" opens.
  await toSearch();
  await search.fill("eingeloggt");
  await frame
    .locator(".groups .hit a.srow")
    .filter({ hasText: "Angemeldet bleiben" })
    .first()
    .click();
  const accessFrame = 'iframe[data-app="app:users"]';
  await page.waitForFunction((selector) => {
    const loc = document.querySelector(selector)?.contentWindow?.location;
    return loc?.pathname === "/settings/access" && loc.hash === "#access-stay";
  }, accessFrame);
  await page.frameLocator(accessFrame).locator("#access-stay.found").waitFor();
  await page.locator("section.win").filter({ has: page.locator(accessFrame) })
    .locator('.titlebar button[aria-label="Schließen"]').click();
  await page.locator(accessFrame).waitFor({ state: "detached" });
  await sound(page, "search hit");
  // The settings search stays open while a result in another app is viewed.
  await at(page, "/settings");
  await search.waitFor();
  // Nothing found says so.
  await search.fill("xyzzy");
  await frame.getByText("Keine passenden Einstellungen gefunden.").waitFor();
  await search.fill("");
  // The command palette (Strg+K) knows the same settings and leads there too.
  // The keyboard back on the desktop (a click on the window's title bar).
  await page.locator("section.win .titlebar").first().click({ position: { x: 300, y: 10 } });
  await page.keyboard.press("Control+k");
  const palette = page.locator("#palette-results");
  await page.getByRole("combobox").waitFor();
  await page.keyboard.type("Schriftgröße");
  await palette
    .locator('[role="option"]')
    .filter({ hasText: "Sprache und Schrift" })
    .first()
    .waitFor();
  await page.keyboard.press("Enter");
  await at(
    page,
    "/settings/appearance?tab=colors#find=Sprache%20und%20Schrift|Schriftgr%C3%B6%C3%9Fe",
  );
  await frame
    .locator(".srow.found")
    .filter({ hasText: "Schriftgröße" })
    .waitFor({ timeout: 10000 });
  await ctx.close();
}

// --- 3. A normal account: only its pages; areas without one disappear ---
{
  const { ctx, page, side, frame } = await desk("user", "/settings/appearance");
  await page.waitForTimeout(400);
  assert.equal(await side.count(), 0, "no side bar for users either");
  // The search finds only what the account may open.
  await frame.getByRole("button", { name: "In allen Einstellungen suchen" }).click();
  await at(page, "/settings");
  const search = frame.locator(".home-search input[type=search]");
  await search.fill("ssh");
  await frame.locator(".groups .hit, .search-result").first().waitFor();
  const found = await frame.locator(".groups .hit").allInnerTexts();
  assert.ok(!found.some((h) => /Zugang/.test(h)), found.join(" | "));
  await search.fill("");
  // Back from a page leads to its area, which the account sees.
  await frame.locator('a.srow[href="/settings/appearance"]').first().click();
  await at(page, "/settings/appearance");
  await frame.getByRole("link", { name: "Zurück zu „Persönlich“" }).click();
  await at(page, "/settings?area=appearance");
  await shot(page, "11-startseite-benutzer-persoenlich");
  // The start page shows the account only what it may open and do.
  await frame.getByRole("tab", { name: "Alle", exact: true }).click();
  await at(page, "/settings");
  const nas = frame.locator("#settings-home-nas");
  await nas.locator(".facts").waitFor();
  assert.deepEqual(await pillTexts(frame), ["Alle", ...userPills]);
  assert.deepEqual(await groupTitles(frame), userGroups);
  assert.deepEqual(
    (await nas.locator(".actions button").allInnerTexts()).map((s) => s.trim()),
    ["Sperren", "Abmelden"],
    "no restart or shutdown for users",
  );
  await nas.locator('[role="meter"]').first().waitFor();
  assert.equal(
    await nas.locator('[role="meter"][aria-label="Speicher"]').count(),
    0,
    "no volumes for users",
  );
  const hrefs = await frame
    .locator("#settings-home-results a.srow, #settings-home-results a.srow-link")
    .evaluateAll((a) => a.map((x) => x.getAttribute("href")).sort());
  assert.deepEqual(hrefs, [
    "/account",
    "/settings/about",
    "/settings/api",
    "/settings/appearance",
    "/settings/mcp",
    "/settings/phone",
    "/settings/temperatures",
  ]);
  await sound(page, "start page user");
  await sound(await winFrame(page), "start page user (window)");
  await shot(page, "12-startseite-benutzer");
  await ctx.close();
}

// --- 4. The phone: one list – NAS card, buttons, every area, shortcuts ----
for (const role of ["owner", "user"]) {
  const made = await create(role, "hell", 390, "de", {
    nativeShell: true,
    deviceScaleFactor: 2,
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
  });
  const { ctx, page } = made;
  const groups = role === "owner" ? ownerGroups : userGroups;
  await page.goto(base + "/settings");
  await page.locator("#settings-home-results .sgroup").first().waitFor({ timeout: 20000 });
  await fonts(page);
  // The page names itself large; the bar leaves its name out meanwhile.
  await page.locator("h1.large-title", { hasText: "Einstellungen" }).waitFor();
  await page.locator("header.phone-bar .heading.quiet").waitFor({ state: "attached" });
  // No pills and no NAS column on the phone: the card of the NAS leads to
  // Über TitanOS, then its buttons, then every area one after the other.
  assert.equal(await page.locator("[data-pill]").count(), 0, "no pills");
  assert.equal(await page.locator(".sh-nas").count(), 0, "no NAS column");
  const card = page.locator('#settings-home-nas a.card[href="/settings/about"]');
  await card.waitFor();
  assert.match(await card.innerText(), /TitanOS \d/);
  assert.deepEqual(
    (await page.locator("#settings-home-nas .actions button").allInnerTexts()).map(
      (s) => s.trim(),
    ),
    role === "owner"
      ? ["Sperren", "Abmelden", "Neu starten …", "Herunterfahren …"]
      : ["Sperren", "Abmelden"],
  );
  assert.equal(
    await page.locator("#settings-home-nas .nas-bars").count(),
    0,
    "the live bars are Live-Nutzung's on the phone",
  );
  assert.deepEqual(await groupTitles(page), groups);
  // After the areas the shortcuts, nothing else in the list.
  assert.deepEqual(
    await page
      .locator("#settings-home-results > .sgroup > .sgroup-head .sgroup-title")
      .evaluateAll((h) => h.map((x) => x.textContent.trim())),
    [...groups, "Was möchtest du tun?"],
  );
  await page.locator("#settings-tasks .sgroup-title").waitFor();
  // In this order: card, buttons, list, shortcuts.
  const order = await page.evaluate(() => {
    const top = (s) => document.querySelector(s)?.getBoundingClientRect().top ?? NaN;
    return [
      top("#settings-home-nas a.card"),
      top("#settings-home-nas .actions"),
      top("#settings-home-results > .sgroup"),
      top("#settings-tasks"),
    ];
  });
  assert.deepEqual([...order].sort((a, b) => a - b), order, `order ${order}`);
  await sound(page, `phone ${role}`);
  if (role === "owner") await shot(page, "13-handy-alle-einstellungen");
  // The ⋯ menu lists only the areas the account may open (it listed all).
  await page.locator('.phone-bar button[aria-haspopup="menu"]').click();
  const menu = page.locator('.phone-bar [role="menu"]');
  await menu.waitFor();
  const pages = await menu
    .locator('[role="menuitemradio"]')
    .evaluateAll((items) => items.map((i) => i.textContent.trim()));
  assert.deepEqual(pages.slice(0, groups.length + 1), ["Übersicht", ...groups]);
  if (role === "user") await shot(page, "16-handy-menue-benutzer");
  await page.keyboard.press("Escape");
  await menu.waitFor({ state: "detached" });
  await page.waitForFunction(() => document.activeElement?.matches('.phone-bar button[aria-haspopup="menu"]'));
  const search = page.locator(".home-search input[type=search]");
  await search.fill("Sprache");
  await page.locator(".groups .hit a.srow").first().waitFor();
  assert.match(
    await page.locator(".groups .hit a.srow").first().innerText(),
    /^Sprache/,
  );
  await sound(page, `phone search ${role}`);
  if (role === "owner") await shot(page, "14-handy-suche-sprache");
  await page.locator(".groups .hit a.srow").first().click();
  await page.waitForURL("**/settings/appearance?tab=colors#find=*");
  await page.locator(".srow.found").waitFor();
  if (role === "owner") await shot(page, "15-handy-treffer-sprache");
  // 1.47: no "?area=" pages on the phone any more. A page of the list opens
  // directly; the arrow of the bar leads back to the list at the heading of
  // its area, and from the list to the home screen.
  await page.goto(base + "/settings");
  const group = role === "owner" ? "hardware" : "appearance";
  const href = `/settings/${group}`;
  const first = page.locator(`#settings-home-group-${group} a.srow[href="${href}"]`);
  await first.click();
  await page.waitForURL("**" + href);
  const back = page.getByRole("button", { name: "Eine Ebene zurück", exact: true });
  await back.click();
  await page.waitForURL(`**/settings?area=${group}`);
  // Still the whole list, scrolled to the area's heading below the bar.
  await page.waitForFunction(
    (group) => {
      const bar = document.querySelector("header.phone-bar");
      const h = document.querySelector(`#settings-home-group-${group} h2`);
      if (!bar || !h) return false;
      const top = h.getBoundingClientRect().top;
      const under = bar.getBoundingClientRect().bottom;
      return top >= under - 1 && top < under + 80;
    },
    group,
    { timeout: 8000 },
  );
  assert.deepEqual(await groupTitles(page), groups);
  await sound(page, `phone area ${role}`);
  if (role === "owner") await shot(page, "17-handy-bereich-hardware");
  assert.equal(await back.count(), 0, "the list is the top level");
  await page
    .locator("header.phone-bar")
    .getByRole("button", { name: "Zum Startbildschirm", exact: true })
    .click();
  await page.waitForURL((url) => url.pathname === "/");
  // §121: the bar at the bottom leads to the start page.
  await page.goto(base + "/settings");
  await page.locator("#settings-home-nas").waitFor();
  await page.locator('[data-phone-tabs] a[href="/"]').click();
  await page.waitForURL((url) => url.pathname === "/");
  await ctx.close();
}

await browser.close();
const real = errors.filter(
  (e) => !/Failed to load resource|favicon|ResizeObserver/.test(String(e)),
);
assert.deepEqual(real, [], "browser errors");
assert.deepEqual(failed, [], "failed checks");
console.log("settings navigation and search: ok");

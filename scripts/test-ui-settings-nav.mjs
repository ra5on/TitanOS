// PLAN 86 (owner 13.11.2026, variant A, draft 1) and 1.47 (§127, owner
// 28.11.2026): the start page of Systemsteuerung – the NAS beside the list,
// the areas as pills (keyboard too), the page's search and every area as a
// group; the window shows no side bar there. The pages below it keep the
// window's column: seven task areas that open their pages in the column, one
// at a time, the area of the page shown open by itself, an area with one page
// opening it at once – and the search that finds every single setting and
// leads to its row (tab chosen, rows opened, the row marked). Also: a normal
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
            title: "Systemsteuerung",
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
  // 1.47: the start page draws its own column, the pages below it have the
  // window's side bar.
  if (path.split("?")[0] === "/settings")
    await frame.locator("#settings-home-nas").waitFor({ timeout: 20000 });
  else await side.waitFor({ timeout: 20000 });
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

/** An area of the column by its group (an area's name can also be a page's). */
function sideArea(side, group) {
  return side.locator(`.item.area[data-group="${group}"]`);
}

/** Opens an area in the column unless it is open; waits for its pages. */
async function openArea(page, side, group) {
  const area = sideArea(side, group);
  if ((await area.getAttribute("aria-expanded")) !== "true") await area.click();
  await side.locator(`.pages#${await area.getAttribute("aria-controls")}`).waitFor();
  await page.waitForTimeout(250);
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

/** The entries of the column, as text; areas with their state. The badge
 * "neu" comes and goes with the date (stillNew), so it is left out here. */
function column(side) {
  return side
    .locator(".items > .item, .items > .pages > .item")
    .evaluateAll((items) =>
      items.map((item) => {
        const copy = item.cloneNode(true);
        for (const chip of copy.querySelectorAll(".chip.new")) chip.remove();
        const text = copy.textContent.replace(/\s+/g, " ").trim();
        const open = item.getAttribute("aria-expanded");
        const page = item.closest(".pages") ? "  " : "";
        return (
          page + text + (open === null ? "" : open === "true" ? " ▾" : " ▸")
        );
      }),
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
  "Apps, KI und Smart Home",
];
const userGroups = [
  "System",
  "Persönlich",
  "Sicherheit und Zugriff",
  "Hardware und Energie",
  "Apps, KI und Smart Home",
];
// 1.47: the short names of the pills (settings147.pill.*).
const ownerPills = [
  "System",
  "Persönlich",
  "Daten",
  "Netzwerk",
  "Sicherheit",
  "Hardware",
  "Apps und KI",
];
const userPills = ["System", "Persönlich", "Sicherheit", "Hardware", "Apps und KI"];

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
  assert.equal(await selectedPill(frame), "Apps und KI");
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

  // A row opens its page; there the window's column is back, the area of
  // the page open by itself.
  await frame
    .locator('#settings-home-group-system a.srow[href="/settings/timezone"]')
    .click();
  await at(page, "/settings/timezone");
  await side.waitFor();
  assert.deepEqual(await column(side), [
    "Übersicht",
    "System ▾",
    "  Updates",
    "  Datum und Uhrzeit",
    "  Über TitanOS",
    "  Dienste",
    "  Benachrichtigungen",
    ...ownerGroups.slice(1).map((label) => label + " ▸"),
  ]);
  await sound(page, "column");
  await shot(page, "03-spalte-system");
  // The window's title bar shows the path with the area, the page has no
  // second path of its own (owner 16 Nov 2026).
  await frame
    .getByRole("heading", { name: "Datum und Uhrzeit", exact: true })
    .waitFor();
  await page
    .locator("section.win .titlebar .titles", { hasText: "Datum und Uhrzeit" })
    .waitFor();
  assert.equal(
    (await page.locator("section.win .titlebar .titles").innerText())
      .replace(/\s*›\s*/g, " › ")
      .trim(),
    "Systemsteuerung › System › Datum und Uhrzeit",
  );
  assert.equal(await frame.locator(".set-path").count(), 0);
  assert.equal(
    await side.locator('.item[aria-current="page"]').innerText(),
    "Datum und Uhrzeit",
  );

  // A click opens an area in the column; one area at a time.
  const hardwareArea = sideArea(side, "hardware");
  await hardwareArea.click();
  assert.equal(await hardwareArea.getAttribute("aria-expanded"), "true");
  assert.equal(
    await sideArea(side, "system").getAttribute("aria-expanded"),
    "false",
  );
  assert.deepEqual((await column(side)).slice(6, 13), [
    "Hardware und Energie ▾",
    "  Hardware",
    "  Energie",
    "  Temperaturen",
    "  Ein-/Ausschalter",
    "  USV",
    "  Schreibcache",
  ]);
  // A second click closes it again.
  await hardwareArea.click();
  assert.equal(await hardwareArea.getAttribute("aria-expanded"), "false");
  await openArea(page, side, "network");
  await side.getByRole("button", { name: "Cluster", exact: true }).click();
  await at(page, "/settings/cluster");
  // Let the page finish loading: a second navigation at once would abort
  // the first (SvelteKit then reports its promise as an error).
  await frame
    .locator("main h1")
    .filter({ hasText: "Cluster" })
    .waitFor({ state: "attached" });
  await page.waitForTimeout(600);
  assert.equal(
    await side
      .getByRole("button", { name: "Cluster", exact: true })
      .getAttribute("aria-expanded"),
    null,
  );
  // Keyboard: arrows move, right opens, left closes, Enter on a page opens it.
  const net = sideArea(side, "network");
  await net.focus();
  await page.keyboard.press("ArrowLeft");
  assert.equal(await net.getAttribute("aria-expanded"), "false");
  await page.keyboard.press("ArrowRight");
  assert.equal(await net.getAttribute("aria-expanded"), "true");
  await page.keyboard.press("ArrowRight");
  assert.equal(
    await page.evaluate(() => document.activeElement?.textContent?.trim()),
    "Netzwerk",
  );
  await page.keyboard.press("ArrowDown");
  assert.equal(
    await page.evaluate(() => document.activeElement?.textContent?.trim()),
    "Dynamisches DNS",
  );
  await page.keyboard.press("Enter");
  await at(page, "/settings/ddns");
  await page.keyboard.press("ArrowLeft");
  assert.equal(await net.getAttribute("aria-expanded"), "false");
  assert.equal(
    await page.evaluate(() =>
      document.activeElement?.textContent?.replace(/\s+/g, " ").trim(),
    ),
    "Netzwerk",
  );
  await page.keyboard.press("Enter");
  assert.equal(await net.getAttribute("aria-expanded"), "true");

  // Darstellung with its area open: the picture of the open column.
  await openArea(page, side, "appearance");
  await side.getByRole("button", { name: "Darstellung", exact: true }).click();
  await at(page, "/settings/appearance");
  await frame.getByRole("heading", { name: "Sprache und Schrift" }).waitFor();
  await sound(page, "appearance");
  await shot(page, "04-bereich-aufgeklappt-darstellung");

  // Old links: an area of before PLAN 86 chooses its pill on the start page
  // (no side bar there); an area that became a page opens that page.
  const goto = (href) =>
    page.evaluate((href) => {
      const frame = document.querySelector("section.win iframe");
      frame.contentWindow.postMessage(
        { type: "titanos-goto", href },
        location.origin,
      );
    }, href);
  await goto("/settings?area=accounts");
  await at(page, "/settings?area=accounts");
  await frame.locator('[data-pill="security"][aria-selected="true"]').waitFor();
  assert.deepEqual(await groupTitles(frame), ["Sicherheit und Zugriff"]);
  await side.waitFor({ state: "detached" });
  await goto("/settings?area=cluster");
  await at(page, "/settings/cluster");
  await side.waitFor();
  assert.equal(await sideArea(side, "network").getAttribute("aria-expanded"), "true");

  // The folded column: symbols only; an area opens its first page.
  await side.getByRole("button", { name: "Seitenleiste einklappen" }).click();
  await side
    .locator(".side.folded, nav.side.folded")
    .first()
    .waitFor()
    .catch(() => {});
  await page.waitForTimeout(300);
  await shot(page, "05-spalte-eingeklappt");
  await side.locator('.item[title="Hardware und Energie"]').click();
  await at(page, "/settings/hardware");
  await side.locator(".item.fold").click();
  // "Übersicht" leads back to the start page, where the column goes away.
  await side.getByRole("button", { name: "Übersicht", exact: true }).click();
  await at(page, "/settings");
  await frame.locator("#settings-home-nas").waitFor();
  await side.waitFor({ state: "detached" });
  await ctx.close();
}

// --- 2. The search: every setting, and a hit leads to its row ------------
{
  const { ctx, page, side, frame } = await desk("owner", "/settings/about");
  const search = side.getByRole("searchbox", { name: "Einstellung suchen" });
  const hits = () =>
    side
      .locator(".items .item.result")
      .evaluateAll((items) =>
        items.map((item) => item.innerText.replace(/\s+/g, " ").trim()),
      );
  for (const [query, top, picture] of [
    ["Cluster", "Cluster Netzwerk", "06-suche-cluster"],
    [
      "Sprache",
      "Sprache Darstellung › Farben und Schrift › Sprache und Schrift",
      "07-suche-sprache",
    ],
    ["Tailscale", "Tailscale Netzwerk › Fernzugriff", "08-suche-tailscale"],
  ]) {
    await search.fill(query);
    await side.locator(".items .item.result").first().waitFor();
    const found = await hits();
    assert.equal(found[0], top, `${query}: ${found.slice(0, 4).join(" | ")}`);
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
    await side.locator(".items .item.result").first().waitFor();
    assert.ok(
      (await hits()).some((h) => expected.test(h)),
      query,
    );
  }
  // A hit on another tab of the page shown: tab chosen, row marked, keyboard there.
  await search.fill("");
  await openArea(page, side, "appearance");
  await side.getByRole("button", { name: "Darstellung", exact: true }).click();
  await at(page, "/settings/appearance");
  await frame.getByRole("tab", { name: "Feinheiten und Effekte" }).click();
  await search.fill("Sprache");
  await side.locator(".items .item.result").first().click();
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
  assert.equal(await search.inputValue(), "");
  await shot(page, "09-treffer-geoeffnet-sprache");
  // A part inside a closed row on another page: the row opens, the part is marked.
  await search.fill("Internet-Ausgang");
  await side.locator(".items .item.result").first().click();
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
  await search.fill("eingeloggt");
  await side
    .locator(".items .item.result")
    .filter({ hasText: "Angemeldet bleiben" })
    .first()
    .click();
  await at(page, "/settings/access#access-stay");
  await frame.locator("#access-stay.found").waitFor();
  await sound(page, "search hit");
  // Nothing found says so.
  await search.fill("xyzzy");
  await side.getByText("Nichts gefunden").waitFor();
  await search.fill("");
  // The command palette (Strg+K) knows the same settings and leads there too.
  // The keyboard back on the desktop (a click on the account in the column).
  await side.locator(".side-account").click();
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
  // Areas with one page for this account open it at once; Persönlich has two.
  assert.deepEqual(await column(side), [
    "Übersicht",
    "System",
    "Persönlich ▾",
    "  Darstellung",
    "  Handy und Tablet",
    "Sicherheit und Zugriff",
    "Hardware und Energie",
    "Apps, KI und Smart Home",
  ]);
  const search = side.getByRole("searchbox", { name: "Einstellung suchen" });
  await search.fill("ssh");
  await side.locator(".items .item.result").first().waitFor();
  const found = await side.locator(".items .item.result").allInnerTexts();
  assert.ok(!found.some((h) => /Zugang/.test(h)), found.join(" | "));
  await search.fill("");
  await shot(page, "11-spalte-benutzer");
  // The start page shows the account only what it may open and do.
  await side.getByRole("button", { name: "Übersicht", exact: true }).click();
  await at(page, "/settings");
  const nas = frame.locator("#settings-home-nas");
  await nas.locator(".facts").waitFor();
  await side.waitFor({ state: "detached" });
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
  if (await menu.isVisible())
    await page.locator('.phone-bar button[aria-haspopup="menu"]').click();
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

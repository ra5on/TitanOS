// 1.47 "Einstellungen nach Entwurf" (§127, drafts Entwuerfe/127-ios/bilder/
// settings-desktop.png, settings-phone*.png): the start page of the
// settings with the NAS beside the list, pills for the areas, the search and
// every page as a row; on the phone one list under a large title.
// Checks, in windows of 1440, 1100 and 800 px (graphit and hell) and on a
// 390 px phone, for the owner and an account with the role "user":
//   - the start page has no window side bar (since 1.51 its pages neither);
//   - nothing the old start page, overview and phone list reached is lost:
//     every settings page the account may open, Mein Konto, Speicher,
//     Freigaben, Live-Nutzung, locking, logging out, restarting and shutting
//     down (owner only), "Zu erledigen" and the phone's shortcuts;
//   - a pill shows only its area, "?area=" chooses it, the search finds rows;
//   - "Nach Updates suchen" asks the NAS once and only the owner sees it;
//   - the phone shows the large title and the bar leaves its name out while
//     it is in sight; the arrow on a page leads back to its area in the list;
//   - no text is cut, no word breaks in the middle, nothing scrolls sideways.
// Local web UI only, isolated API fixtures; no NAS operations.
//   UI_URL=http://127.0.0.1:5277 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-settings-147.mjs
// UI_SHOTS=<folder> also saves screenshots.
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { cutTextIn, fixtureFactory, kyceVisible } from "./test-ui-fixtures.mjs";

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

// The pages of the settings and who may open them, read from their source
// (settings-search.ts) so a new page is checked without touching this test.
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
    admin: /admin: true/.test(block),
  }))
  // Hidden since 1.98 (web/src/lib/kyce/visible.ts).
  .filter((area) => area.id && (area.id !== "kyce" || kyceVisible));
assert.ok(areas.length >= 25, `settings areas read from the source: ${areas.length}`);
const groups = ["system", "appearance", "data", "network", "security", "hardware", "smarthome"];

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

async function shot(page, name) {
  if (shots) await page.screenshot({ path: `${shots}/${name}.png` });
}

/** A window of the settings of this width on a wide desktop. */
async function openWindow(width, { role = "owner", theme = "graphit", href = "/settings" } = {}) {
  const made = await fixture(role, theme, 1600, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    viewport: { width: 1600, height: 1000 },
  });
  const user = "alex";
  await made.ctx.addInitScript(
    ({ w, href, user }) => {
      localStorage.setItem(
        `titanos.desktop.windows.${user}`,
        JSON.stringify([
          {
            id: "w1",
            app: "app:settings",
            href,
            title: "Einstellungen",
            x: 40,
            y: 30,
            w,
            h: 900,
            z: 10,
            minimized: false,
            snap: null,
          },
        ]),
      );
    },
    { w: width, href, user },
  );
  await made.page.goto(base + "/");
  await made.page.locator("iframe[data-window]").first().waitFor({ timeout: 20000 });
  const frame = await windowFrame(made.page);
  await frame.locator(".sh, .settings-page").first().waitFor({ timeout: 20000 });
  return { ...made, frame };
}
async function windowFrame(page) {
  for (let i = 0; i < 80; i++) {
    const el = await page.$("iframe[data-window]");
    const frame = el && (await el.contentFrame());
    if (frame && frame.url().includes("/settings")) return frame;
    await page.waitForTimeout(250);
  }
  throw new Error("no settings window");
}
async function openPhone(href, role = "owner", theme = "graphit") {
  const made = await fixture(role, theme, 390, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    isMobile: true,
    hasTouch: true,
    viewport: { width: 390, height: 844 },
  });
  await made.page.goto(base + href);
  await made.page.locator("main").first().waitFor({ timeout: 20000 });
  return made;
}

/** Cut text, broken words, sideways scrolling. */
async function checkLayout(target, label) {
  const cut = await target.evaluate(cutTextIn);
  assert.deepEqual(cut, [], `${label}: cut text`);
  const sideways = await target.evaluate(() => {
    const d = document.documentElement;
    const out = [];
    if (d.scrollWidth > d.clientWidth + 1) out.push(`page ${d.scrollWidth - d.clientWidth} px`);
    for (const el of document.querySelectorAll("main *")) {
      const s = getComputedStyle(el);
      if (el.closest("pre, textarea")) continue;
      if (el.scrollWidth > el.clientWidth + 1 && /(auto|scroll)/.test(s.overflowX))
        out.push(`${el.tagName.toLowerCase()}.${el.className} scrolls sideways`);
    }
    return out;
  });
  assert.deepEqual(sideways, [], `${label}: sideways`);
}

/** The links of the page (path with query), once each. */
const hrefs = (target) =>
  target.evaluate(() => [
    ...new Set(
      [...document.querySelectorAll("main a[href]")].map((a) => {
        const u = new URL(a.href);
        return u.pathname + u.search + u.hash;
      }),
    ),
  ]);
const buttonTexts = (target) =>
  target.evaluate(() =>
    [...document.querySelectorAll("main button")].map((b) => b.textContent.trim()),
  );

/**
 * 1.47 / hard rule: text contrast at least 4.5:1, also on glass. The colour
 * behind the text is the first painted one around it; in a window of the
 * desktop the page lies on the window's glass (as test-ui-kalender-115.mjs).
 */
const contrastOf = (target, selector) =>
  target
    .locator(selector)
    .first()
    .evaluate((el) => {
      // "rgb(r g b / a)" or, from color-mix(), "color(srgb r g b / a)" with 0…1.
      const rgb = (c) => {
        const n = (c.match(/[\d.]+/g) ?? []).slice(0, 4).map(Number);
        if (!c.startsWith("color(srgb")) return n;
        return n.map((v, i) => (i < 3 ? v * 255 : v));
      };
      const lum = ([r, g, b]) => {
        const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
        return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
      };
      const painted = (c) => c.length >= 3 && (c.length < 4 || c[3] > 0.5);
      const fg = rgb(getComputedStyle(el).color);
      let bg = null;
      for (let n = el; n && !bg; n = n.parentElement) {
        const c = rgb(getComputedStyle(n).backgroundColor);
        if (painted(c)) bg = c;
      }
      for (let frame = window.frameElement; !bg && frame; frame = frame.ownerDocument.defaultView.frameElement)
        for (let n = frame; n && !bg; n = n.parentElement) {
          const c = rgb(n.ownerDocument.defaultView.getComputedStyle(n).backgroundColor);
          if (painted(c)) bg = c;
        }
      if (!bg) {
        const own = rgb(getComputedStyle(document.body).backgroundColor);
        bg = painted(own)
          ? own
          : getComputedStyle(document.documentElement).colorScheme.includes("dark")
            ? [0, 0, 0]
            : [255, 255, 255];
      }
      const [a, b] = [lum(fg), lum(bg)].sort((x, y) => y - x);
      return (a + 0.05) / (b + 0.05);
    });
async function checkContrast(target, selectors, label) {
  for (const selector of selectors) {
    if (!(await target.locator(selector).count())) continue;
    const ratio = await contrastOf(target, selector);
    assert.ok(ratio >= 4.5, `${label}: contrast of ${selector} ${ratio.toFixed(2)} < 4.5`);
  }
}
const NEW_TEXT = [
  '.pill[aria-selected="false"]',
  '.pill[aria-selected="true"]',
  ".row-value",
  ".facts dt",
  ".facts dd",
  ".nas-bar-head span",
  ".nas-bar-head b",
  ".more",
  ".danger-text",
  ".nas .sub",
  ".srow-desc",
];

/**
 * Every link of the start page that leads out of the settings does something
 * in a window: it opens its program in a window of its own, or – a page no
 * program of the account shows – the settings window goes there. Never nothing.
 */
async function clickOutLinks(page, frame, label) {
  const out = (await hrefs(frame)).filter((h) => !h.startsWith("/settings"));
  assert.ok(out.length > 0, `${label}: links out of the settings`);
  for (const href of out) {
    const before = await page.locator("section.win").count();
    await frame.evaluate((href) => {
      const link = [...document.querySelectorAll("main a[href]")].find((a) => {
        const u = new URL(a.href);
        return u.pathname + u.search + u.hash === href;
      });
      link?.click();
    }, href);
    let opened = false;
    let moved = false;
    for (let i = 0; i < 40 && !opened && !moved; i++) {
      await page.waitForTimeout(150);
      opened = (await page.locator("section.win").count()) > before;
      moved = !new URL(frame.url()).pathname.startsWith("/settings");
    }
    assert.ok(opened || moved, `${label}: the link to ${href} does something`);
    if (moved) {
      await frame.evaluate(() => history.back());
      await frame.waitForURL((u) => u.pathname === "/settings", { timeout: 10000 });
      await frame.locator(".sh-nas .nas").waitFor();
    }
  }
}

function expectedPages(admin) {
  return areas.filter((a) => admin || !a.admin).map((a) => `/settings/${a.id}`);
}

// --- the window ---------------------------------------------------------------
for (const width of [1440, 1100, 800]) {
  for (const theme of ["graphit", "hell"]) {
    await test(`window ${width} px, ${theme}: NAS, pills, every page`, async () => {
      const { ctx, page, frame, data } = await openWindow(width, { theme });
      // The start page draws its own column: no side bar of the window.
      assert.equal(await page.locator("section.win nav.side").count(), 0, "no side bar");
      await frame.locator(".sh-nas .nas").waitFor();
      const nas = await frame.locator(".sh-nas").innerText();
      for (const word of ["titan-test", "Version", "Adresse", "Läuft seit"])
        assert.ok(nas.includes(word), `NAS column names ${word}`);
      const buttons = await buttonTexts(frame);
      for (const b of ["Sperren", "Abmelden", "Neu starten …", "Herunterfahren …"])
        assert.ok(buttons.includes(b), `button ${b}`);
      assert.ok(nas.includes("Zu erledigen"), "Zu erledigen in the NAS column");
      // Pills: Alle and every area.
      const pills = await frame.locator('[role="tablist"][aria-label="Bereiche"] [role="tab"]').allInnerTexts();
      assert.equal(pills.length, groups.length + 1, `pills ${pills.join(", ")}`);
      assert.equal(pills[0], "Alle");
      // Every page the owner may open, and what lives outside the settings.
      const links = await hrefs(frame);
      for (const href of [
        ...expectedPages(true),
        "/account",
        "/storage",
        "/shares",
        "/tools/taskmanager",
        "/settings/about",
      ])
        assert.ok(links.includes(href), `link to ${href}`);
      // The live bars say their value in words.
      const meters = await frame.locator('[role="meter"]').count();
      assert.ok(meters >= 3, `meters: ${meters}`);
      await checkLayout(frame, `window ${width} ${theme}`);
      await checkContrast(frame, NEW_TEXT, `window ${width} ${theme}`);
      await shot(page, `settings147-window-${width}-${theme}`);
      // "Nach Updates suchen": one check of the NAS, nothing installed.
      const before = data.updateChecks ?? 0;
      await frame.getByRole("button", { name: "Nach Updates suchen" }).click();
      await frame.getByRole("button", { name: "Nach Updates suchen" }).waitFor();
      assert.equal((data.updateChecks ?? 0) - before, 1, "one update check");
      await ctx.close();
    });
  }
}

await test("window: a pill shows its area only, ?area= chooses it", async () => {
  const { ctx, frame } = await openWindow(1440);
  await frame.getByRole("tab", { name: "Netzwerk" }).click();
  await frame.waitForURL(/area=network/);
  const titles = await frame.locator(".groups .sgroup-title").allInnerTexts();
  assert.deepEqual(titles, ["Netzwerk"]);
  assert.equal(
    await frame.getByRole("tab", { name: "Netzwerk" }).getAttribute("aria-selected"),
    "true",
  );
  // Arrow keys move between the pills.
  await frame.getByRole("tab", { name: "Netzwerk" }).press("ArrowRight");
  await frame.waitForURL(/area=security/);
  await frame.getByRole("tab", { name: "Alle" }).click();
  await frame.waitForURL((url) => !url.search.includes("area="));
  assert.equal(await frame.locator(".groups .sgroup").count(), groups.length);
  // The search finds a row and leaves the pills.
  await frame.locator('.home-search input[type="search"]').fill("firewall");
  await frame.locator(".groups .hit").first().waitFor();
  const found = await frame.locator(".groups .hit").allInnerTexts();
  assert.ok(found.some((text) => /Firewall/.test(text)), `search: ${found.join(" | ")}`);
  await ctx.close();
});

for (const role of ["owner", "user"])
  await test(`window, ${role}: every link out of the settings does something`, async () => {
    const { ctx, page, frame } = await openWindow(1440, { role });
    await frame.locator(".sh-nas .nas").waitFor();
    // "Zu erledigen" comes a moment later.
    await frame.waitForFunction(() => !document.querySelector('.nas [role="status"] .note, .nas p.note'), null, { timeout: 8000 }).catch(() => {});
    await clickOutLinks(page, frame, `window ${role}`);
    await ctx.close();
  });

// 1.51 (§138-4): the pages below have no side bar either (test-ui-settings-151.mjs).
await test("window: the pages have no side bar either", async () => {
  const { ctx, page, frame } = await openWindow(1100, { href: "/settings/network" });
  await frame.locator(".sub-head h1").waitFor({ timeout: 20000 });
  assert.equal(await page.locator("section.win nav.side").count(), 0, "no side bar");
  await ctx.close();
});

await test("window, role user: no power, no storage, only its pages", async () => {
  const { ctx, frame } = await openWindow(1100, { role: "user" });
  await frame.locator(".sh-nas .nas").waitFor();
  const buttons = await buttonTexts(frame);
  assert.ok(buttons.includes("Sperren") && buttons.includes("Abmelden"));
  assert.ok(!buttons.includes("Neu starten …"), "no restart");
  assert.ok(!buttons.includes("Herunterfahren …"), "no shutdown");
  assert.ok(!buttons.includes("Nach Updates suchen"), "no update check");
  const links = await hrefs(frame);
  for (const href of expectedPages(false)) assert.ok(links.includes(href), `link to ${href}`);
  for (const area of areas.filter((a) => a.admin))
    assert.ok(!links.includes(`/settings/${area.id}`), `no link to ${area.id}`);
  assert.ok(!links.includes("/storage"), "no Speicher");
  assert.ok(!(await frame.locator(".sh-nas").innerText()).includes("Speicher"), "no volumes");
  await checkLayout(frame, "window user");
  await ctx.close();
});

// --- the phone ------------------------------------------------------------------
for (const theme of ["graphit", "hell"]) {
  await test(`phone, ${theme}: one list under a large title`, async () => {
    const { ctx, page } = await openPhone("/settings", "owner", theme);
    await page.locator("h1.large-title").waitFor();
    assert.equal((await page.locator("h1.large-title").innerText()).trim(), "Einstellungen");
    // While the large title is in sight the bar leaves its name out.
    await page.locator(".phone-bar .heading.quiet").waitFor();
    // NAS card, buttons, every area, the shortcuts.
    assert.equal(await page.locator('a.card.link[href="/settings/about"]').count(), 1);
    const buttons = await buttonTexts(page);
    for (const b of ["Sperren", "Abmelden", "Neu starten …", "Herunterfahren …"])
      assert.ok(buttons.includes(b), `button ${b}`);
    const titles = await page.locator(".groups .sgroup-title").allInnerTexts();
    assert.ok(titles.length >= groups.length, `groups: ${titles.join(", ")}`);
    assert.ok(titles.includes("Was möchtest du tun?"), "shortcuts");
    const links = await hrefs(page);
    for (const href of [...expectedPages(true), "/account", "/storage", "/shares"])
      assert.ok(links.includes(href), `link to ${href}`);
    // No pills on the phone, and nothing needs the side bar.
    assert.equal(await page.locator('main [role="tablist"][aria-label="Bereiche"]').count(), 0);
    // §121: the tab "Konto" leads here – the own account right below the NAS.
    assert.equal(await page.locator('a.card.account[href="/account"]').count(), 1, "own account");
    assert.ok((await page.locator("a.card.account").innerText()).includes("alex"));
    await checkLayout(page, `phone ${theme}`);
    await checkContrast(page, NEW_TEXT, `phone ${theme}`);
    await shot(page, `settings147-phone-${theme}`);
    // Scrolled down, the bar names the page again.
    await page.mouse.wheel(0, 900);
    await page.locator(".phone-bar .heading:not(.quiet)").waitFor();
    await ctx.close();
  });
}

await test("phone: a page shows its name large, the arrow leads to its area", async () => {
  const { ctx, page } = await openPhone("/settings/network");
  await page.locator("h1.large-title").waitFor();
  assert.equal((await page.locator("h1.large-title").innerText()).trim(), "Netzwerk");
  await page.locator(".phone-bar button.back").first().click();
  await page.waitForURL(/\/settings\?area=network/);
  // The list scrolls to the area's heading.
  await page.locator("#settings-home-group-network").waitFor();
  await page.waitForFunction(() => {
    const head = document.getElementById("settings-home-group-network");
    return head && head.getBoundingClientRect().top < 260;
  });
  await page.locator(".phone-bar button.back").first().click();
  await page.waitForURL((url) => url.pathname === "/");
  await ctx.close();
});

await test("phone, role user: only its pages, no power", async () => {
  const { ctx, page } = await openPhone("/settings", "user");
  await page.locator("h1.large-title").waitFor();
  const buttons = await buttonTexts(page);
  assert.ok(!buttons.includes("Neu starten …") && !buttons.includes("Herunterfahren …"));
  const links = await hrefs(page);
  for (const href of expectedPages(false)) assert.ok(links.includes(href), `link to ${href}`);
  await checkLayout(page, "phone user");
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

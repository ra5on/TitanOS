// The start page of the settings (PLAN 61, drafts 34/35; 1.47 §127): the
// NAS column, search, one canonical row for each settings page in its task
// group, role filter, embedded mode (inside a same-origin frame: no
// sidebar, no way back, full width, the NAS above the list),
// and every settings page at 1440, 800 and 390 px without horizontal scroll,
// overlapping text/controls or cut text. Isolated API data only.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5233 node scripts/test-ui-settings-home.mjs
// SETTINGS_HOME_PAGES=0 skips the page sweep. The shared fixtures leave many
// pages empty; for a fuller sweep, run Vite against a `titand -dev` with a
// throwaway config (TITANOS_DEV_API) and set SETTINGS_HOME_LOGIN=name and
// SETTINGS_HOME_PASSWORD_FILE=/path/to/file (an owner of that test config):
// then the page sweep signs in there instead of using fixtures.
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { fixtureFactory, kyceVisible } from "./test-ui-fixtures.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5233";
const out = process.env.UI_OUTPUT || "out/validation/settings-home";
await mkdir(out, { recursive: true });
const errors = [],
  create = fixtureFactory(browser, errors);

const source = await readFile(
  new URL("../web/src/lib/settings-search.ts", import.meta.url),
  "utf8",
);
const list =
  source.match(/export const settingsAreas:[^=]*=\s*\[([\s\S]*?)\n\];/)?.[1] ??
  "";
const entries = (list.match(/\{\s*id:[^}]*\}/g) ?? []).filter(
  (e) => kyceVisible || !/id: 'kyce'/.test(e),
);
const ids = entries.map((e) => e.match(/id: '([^']+)'/)[1]);
const userIds = entries
  .filter((e) => !/admin:\s*true/.test(e))
  .map((e) => e.match(/id: '([^']+)'/)[1]);

async function fonts(page) {
  await page.evaluate(async () => {
    for (const f of [
      '400 14px "IBM Plex Sans"',
      '500 14px "IBM Plex Sans"',
      '600 14px "IBM Plex Sans"',
    ])
      await document.fonts.load(f);
    await document.fonts.ready;
  });
}

// Layout problems inside the settings column: page wider than the window,
// text cut by a clipping box, and text or controls lying on each other.
function problems(page, frame) {
  return (frame ?? page).evaluate(() => {
    const root = document.querySelector(".settings-shell") ?? document.body;
    const found = [];
    if (document.documentElement.scrollWidth > innerWidth + 1)
      found.push(
        `horizontal scroll ${document.documentElement.scrollWidth} > ${innerWidth}`,
      );
    const visible = (el) => {
      // checkVisibility also leaves out the content of closed <details>.
      if (
        el.checkVisibility &&
        !el.checkVisibility({ visibilityProperty: true, opacityProperty: true })
      )
        return false;
      if (el.closest("details:not([open])") && !el.closest("summary"))
        return false;
      const s = getComputedStyle(el);
      return (
        s.visibility !== "hidden" &&
        s.display !== "none" &&
        el.getClientRects().length > 0
      );
    };
    const name = (el) =>
      `${el.tagName.toLowerCase()}${el.className && typeof el.className === "string" ? "." + el.className.trim().split(/\s+/).join(".") : ""} "${(el.textContent ?? "").trim().slice(0, 40)}"`;
    const floating = (el) => {
      for (let n = el; n && n !== root; n = n.parentElement)
        if (/sticky|fixed/.test(getComputedStyle(n).position)) return true;
      return false;
    };
    // Boxes: text lines (per text node) and controls.
    const boxes = [];
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (
        !node.textContent.trim() ||
        !node.parentElement ||
        !visible(node.parentElement)
      )
        continue;
      // Hidden from assistive tech = decoration (e.g. the dimmed page behind
      // the sample dialog of Appearance), meant to lie under something.
      if (
        node.parentElement.closest(
          '.sr-only, option, svg, select, textarea, dialog:not([open]), [aria-hidden="true"]',
        )
      )
        continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      for (const r of range.getClientRects())
        if (r.width > 1 && r.height > 1)
          boxes.push({ r, el: node.parentElement, text: true });
    }
    for (const el of root.querySelectorAll(
      ".btn, input:not([type=hidden]), select, textarea, .chip, [role=switch], [role=tab]",
    ))
      if (visible(el) && !el.closest("dialog:not([open]), .sr-only"))
        boxes.push({ r: el.getBoundingClientRect(), el, text: false });
    for (let i = 0; i < boxes.length; i++)
      for (let j = i + 1; j < boxes.length; j++) {
        const a = boxes[i],
          b = boxes[j];
        if (a.el === b.el || a.el.contains(b.el) || b.el.contains(a.el))
          continue;
        // Sticky save bars float over the content on purpose.
        if (floating(a.el) || floating(b.el)) continue;
        // Placeholder-like overlays inside fields (icons, units) are meant.
        if (
          a.el.closest(".field-wrap, .input-wrap, .unit") &&
          b.el.closest(".field-wrap, .input-wrap, .unit")
        )
          continue;
        const x = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
        const y = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
        if (x > 3 && y > 3)
          found.push(`overlap: ${name(a.el)} / ${name(b.el)}`);
      }
    // Text cut by a box that clips it (no ellipsis meant).
    for (const el of root.querySelectorAll("*")) {
      if (!visible(el) || el.closest(".sr-only")) continue;
      const s = getComputedStyle(el);
      if (!/hidden|clip/.test(s.overflowX) || s.textOverflow === "ellipsis")
        continue;
      if (
        el.scrollWidth > el.clientWidth + 2 &&
        el.clientWidth > 0 &&
        el.textContent.trim()
      )
        found.push(`cut: ${name(el)} ${el.scrollWidth} > ${el.clientWidth}`);
    }
    return [...new Set(found)].slice(0, 25);
  });
}

const pages = [
  ...ids.map((id) => `/settings/${id}`),
  "/settings/backups/data",
  "/settings/backups/applications",
  "/settings/backups/configuration",
  "/settings/backups/coverage",
  "/settings/backups/restore",
  "/settings/firewall?tab=networks",
  "/settings/firewall?tab=policies",
  "/settings/firewall?tab=autoblock",
];
const report = [];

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
// 1.42: the list also leads to what lives outside the settings (Mein Konto
// under Persönlich; Speicher and Freigaben under Daten, admins only).
const ownerLinks = ["/account", "/storage", "/shares"];
const userLinks = ["/account"];
// The rows of the areas' groups: a link row, or a row with a link and a
// button beside it (Updates: "Nach Updates suchen", 1.47).
const ROWS = '.groups .sgroup[id^="settings-home-group-"] > .srow';
const groupTitles = (scope) =>
  scope
    .locator('.groups .sgroup[id^="settings-home-group-"] > .sgroup-head .sgroup-title')
    .evaluateAll((h) => h.map((x) => x.textContent.trim()));
const rowHrefs = (scope) =>
  scope
    .locator(`${ROWS}:is(a), ${ROWS} > .srow-head > a.srow-link`)
    .evaluateAll((a) => a.map((x) => x.getAttribute("href")));

try {
  // The start page, desktop (1.47, §127): the NAS at the left (facts,
  // buttons, live values, "Zu erledigen"), at the right the pills, the search
  // and every page as one row under the heading of its area.
  {
    const { ctx, page, data } = await create("owner");
    await page.goto(base + "/settings");
    const main = page.locator(".settings-shell");
    await main.locator(`${ROWS}`).first().waitFor();
    assert.deepEqual(await groupTitles(main), ownerGroups);
    const hrefs = await rowHrefs(main);
    assert.equal(hrefs.length, ids.length + ownerLinks.length, "one row per page");
    for (const id of ids)
      assert.equal(
        hrefs.filter((h) => h === `/settings/${id}`).length,
        1,
        `one row for ${id}`,
      );
    for (const link of ownerLinks) assert.ok(hrefs.includes(link), link);
    // The page has no side bar of its own (and the window none on this page).
    assert.equal(
      await page.locator(".settings-aside, .settings-sidebar").count(),
      0,
      "no sidebar",
    );
    // PLAN 78: every page is a flat row under the plain heading of its area –
    // one column, all rows as wide as the list.
    const sizes = await main.locator(ROWS).evaluateAll((a) =>
      a.map((x) => {
        const r = x.getBoundingClientRect();
        return [Math.round(r.width), Math.round(r.left)];
      }),
    );
    assert.equal(new Set(sizes.map((s) => s[0])).size, 1, `equal widths`);
    assert.equal(new Set(sizes.map((s) => s[1])).size, 1, "one column");
    // The NAS beside the list: its facts, buttons, values and what is to do.
    const nas = main.locator("#settings-home-nas");
    await nas.locator(".facts").waitFor();
    assert.deepEqual(
      (await nas.locator(".facts dt").allInnerTexts()).map((s) => s.trim()),
      ["Version", "Gerät", "Adresse", "Läuft seit"],
    );
    assert.deepEqual(
      (await nas.locator(".actions button").allInnerTexts()).map((s) => s.trim()),
      ["Sperren", "Abmelden", "Neu starten …", "Herunterfahren …"],
    );
    await nas.locator('[role="meter"][aria-label="Speicher"]').waitFor();
    await main.locator("#settings-home-nas-todo .sgroup-title", { hasText: "Zu erledigen" }).waitFor();
    const nasBox = await nas.boundingBox();
    const listBox = await main.locator(".sh-list").boundingBox();
    assert.ok(nasBox.x + nasBox.width <= listBox.x + 1, "the NAS left of the list");
    // The list reads only what the NAS already gave: no activity log
    // ("Zuletzt geändert" left the page with the plain overview, 23d898de).
    assert.equal(await main.locator(".recent").count(), 0, "no recent list");
    assert.ok(
      !data.requests.some(([, path]) => path === "/activity"),
      "the start page does not read the activity log",
    );
    // Search in the page finds single settings and jumps to them (PLAN 86).
    const search = main.getByRole("searchbox", {
      name: "Einstellungen suchen",
    });
    await search.fill("SSH");
    await page.waitForFunction(
      () =>
        document
          .querySelector(".settings-shell .groups .hit a.srow")
          ?.getAttribute("href") === "/settings/access#access-ssh",
      null,
      { timeout: 8000 },
    );
    assert.equal(
      await main.locator('.sgroup[id^="settings-home-group-"]').count(),
      0,
      "only hits while searching",
    );
    assert.equal(
      await main.locator('[role="tab"][aria-selected="true"]').count(),
      0,
      "no pill chosen while searching",
    );
    await search.press("Enter");
    await page.waitForURL("**/settings/access#access-ssh");
    await fonts(page);
    await page.goto(base + "/settings");
    await main.locator(ROWS).first().waitFor();
    await fonts(page);
    await page.screenshot({ path: `${out}/overview-1440.png`, fullPage: true });
    await ctx.close();
  }

  // The start page at 800 and 390 px, light theme too.
  for (const [width, theme] of [
    [800, "graphit"],
    [390, "graphit"],
    [1440, "hell"],
  ]) {
    const { ctx, page } = await create("owner", theme, width);
    await page.goto(base + "/settings");
    await page.locator(ROWS).first().waitFor();
    await page.locator("#settings-home-nas .actions").waitFor();
    const lefts = await page
      .locator(`.settings-shell ${ROWS}`)
      .evaluateAll(
        (a) =>
          new Set(a.map((x) => Math.round(x.getBoundingClientRect().left)))
            .size,
      );
    assert.equal(lefts, 1, `rows in one column at ${width} px`);
    await page.waitForTimeout(400);
    await fonts(page);
    assert.deepEqual(await problems(page), [], `overview at ${width}`);
    await page.screenshot({
      path: `${out}/overview-${width}-${theme}.png`,
      fullPage: true,
    });
    await ctx.close();
  }

  // Accounts with the role "user": only their rows, no activity log read.
  {
    const { ctx, page, data } = await create("user");
    await page.goto(base + "/settings");
    await page.locator(ROWS).first().waitFor();
    const main = page.locator(".settings-shell");
    assert.deepEqual(await groupTitles(main), userGroups);
    const hrefs = await rowHrefs(main);
    assert.deepEqual(
      [...hrefs].sort(),
      [...userIds.map((id) => `/settings/${id}`), ...userLinks].sort(),
    );
    assert.equal(await page.locator(".recent").count(), 0);
    assert.equal(data.activity, undefined, "the log is not read for users");
    // PLAN 71 / 1.47: the NAS column shows users only what they may read and do.
    const nas = main.locator("#settings-home-nas");
    await nas.locator(".facts").waitFor();
    await nas.locator('[role="meter"]').first().waitFor();
    assert.equal(
      await nas.locator('[role="meter"][aria-label="Speicher"]').count(),
      0,
      "no volumes for users",
    );
    assert.deepEqual(
      (await nas.locator(".actions button").allInnerTexts()).map((s) => s.trim()),
      ["Sperren", "Abmelden"],
      "no restart or shutdown for users",
    );
    await ctx.close();
  }

  // Embedded: the page inside a same-origin frame (a window of the desktop)
  // has no sidebar, no way back and uses the full width.
  {
    const { ctx, page } = await create("owner", "graphit", 1440);
    await page.goto(base + "/settings/about");
    await page.locator(".settings-shell").waitFor();
    for (const [path, name] of [
      ["/settings", "overview"],
      ["/settings/updates", "updates"],
    ]) {
      await page.evaluate((src) => {
        document.querySelector("#embed-test")?.remove();
        const f = document.createElement("iframe");
        f.id = "embed-test";
        f.src = src;
        f.style.cssText =
          "position:fixed;left:0;top:0;width:800px;height:700px;z-index:99999;background:#111;border:0";
        document.body.append(f);
      }, path);
      const frame = page.frameLocator("#embed-test");
      await frame.locator("main.in-window .settings-page").first().waitFor();
      assert.equal(
        await frame.locator(".settings-aside").count(),
        0,
        "no sidebar",
      );
      assert.equal(
        await frame.locator(".settings-back").count(),
        0,
        "no way back",
      );
      const width = await frame
        .locator(".settings-shell")
        .evaluate((el) => el.getBoundingClientRect().width / innerWidth);
      assert.ok(width > 0.85, `content uses the window width (${width})`);
      if (name === "overview") {
        // 1.47 (§127): in a window the start page has no side bar of the
        // window; it brings its own column (the NAS), the pills, the one
        // search and every page as a row.
        await frame.locator("#settings-home-nas .facts").waitFor();
        await frame
          .locator("#settings-home-nas-todo h2.sgroup-title", { hasText: "Zu erledigen" })
          .waitFor();
        assert.equal(
          (await rowHrefs(frame)).length,
          ids.length + ownerLinks.length,
          "every page as a row in a window",
        );
        assert.equal(
          await frame.getByRole("searchbox").count(),
          1,
          "one search, the page's",
        );
        assert.equal(
          await frame.locator('[role="tablist"] [role="tab"]').count(),
          ownerGroups.length + 1,
          "the pills: Alle and one per area",
        );
        // Narrow window (800 px): the NAS stands above the list.
        const nasBox = await frame.locator("#settings-home-nas").boundingBox();
        const listBox = await frame.locator(".sh-list").boundingBox();
        assert.ok(nasBox.y + nasBox.height <= listBox.y + 1, "the NAS above the list");
      }
      await page.waitForTimeout(300);
      await page
        .locator("#embed-test")
        .screenshot({ path: `${out}/embedded-${name}.png` });
    }
    await ctx.close();
  }

  // Every settings page at three widths.
  if (process.env.SETTINGS_HOME_PAGES !== "0") {
    for (const width of [1440, 800, 390]) {
      let ctx, page;
      if (process.env.SETTINGS_HOME_LOGIN) {
        ctx = await browser.newContext({
          locale: "de-DE",
          viewport: { width, height: 1000 },
        });
        await ctx.addInitScript(() =>
          localStorage.setItem("titanos.locale", "de"),
        );
        page = await ctx.newPage();
        const password = (
          await readFile(process.env.SETTINGS_HOME_PASSWORD_FILE, "utf8")
        ).trim();
        const res = await page.request.post(base + "/api/v1/login", {
          data: { name: process.env.SETTINGS_HOME_LOGIN, password },
          headers: { Origin: base },
        });
        assert.ok(res.ok(), `login ${res.status()}`);
      } else {
        ({ ctx, page } = await create("owner", "graphit", width));
        await ctx.route("**/api/v1/system/power-button", (route) =>
          route.fulfill({
            json: { settings: { action: "poweroff" }, readOnly: false },
          }),
        );
      }
      for (const path of pages) {
        await page.goto(base + path);
        await page
          .locator(
            ".settings-shell .settings-page, .settings-shell .notice-error",
          )
          .first()
          .waitFor()
          .catch(() => {});
        await page.waitForTimeout(600);
        await fonts(page);
        const found = await problems(page);
        const file = `${path.replace(/^\/settings\/?/, "").replace(/[/?=&]/g, "-") || "overview"}-${width}.png`;
        await page
          .screenshot({ path: `${out}/pages/${file}`, fullPage: true })
          .catch(async () => {
            await mkdir(`${out}/pages`, { recursive: true });
            await page.screenshot({
              path: `${out}/pages/${file}`,
              fullPage: true,
            });
          });
        if (found.length) report.push({ path, width, found });
      }
      await ctx.close();
    }
    for (const r of report)
      console.log(`${r.width} ${r.path}\n  ${r.found.join("\n  ")}`);
  }

  if (errors.length) console.log("page errors:", errors);
  assert.deepEqual(report, [], "settings pages without layout problems");
  console.log("settings home UI checks passed");
} finally {
  await browser.close();
}

// 1.43 "Dateien": the jobs pill with its popover/sheet, the grouped context
// menu and the side bar of the file manager. Local web UI only, isolated API
// fixtures; no NAS operations.
//   UI_URL=http://127.0.0.1:5273 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-files-143.mjs
// UI_SHOTS=<folder> also saves screenshots (desktop 1440 px in a window, phone 390 px, graphit and hell).
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5273";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const shots = process.env.UI_SHOTS || "";
if (shots) await mkdir(shots, { recursive: true });
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);
const GB = 1e9;
const roots = [
  {
    id: "share/Backup",
    name: "Backup",
    kind: "share",
    writable: true,
    recycle: true,
    totalBytes: 500 * GB,
    freeBytes: 185 * GB,
  },
  {
    id: "share/Medien",
    name: "Medien",
    kind: "share",
    writable: true,
    recycle: true,
    totalBytes: 2000 * GB,
    freeBytes: 900 * GB,
  },
  {
    id: "volume/Backup_512",
    name: "Backup_512",
    kind: "volume",
    writable: true,
    totalBytes: 500 * GB,
    freeBytes: 185 * GB,
  },
  {
    id: "usb/Stick-ab12",
    name: "USB-Stick",
    kind: "usb",
    writable: true,
    totalBytes: 64 * GB,
    freeBytes: 21 * GB,
  },
];
const entry = (name, dir = true, size = 0) => ({
  name,
  dir,
  size,
  modified: "2026-07-18T07:30:00Z",
});
const entries = [
  entry("Fritzbox"),
  entry("Homey"),
  entry("Pixel 10 Pro"),
  entry("Router.backup", false, 46800),
];
const running = (over = {}) => ({
  id: "j1",
  move: false,
  state: "running",
  from: "share/Backup",
  to: "share/Medien",
  dir: "Backup",
  names: ["Fritzbox", "Homey", "Pixel 10 Pro"],
  files: 15056,
  done: 203,
  bytes: 52.8 * GB,
  copied: 1.07 * GB,
  current: "Homey/a.tar",
  error: "",
  priority: 0,
  rate: 0,
  paused: false,
  waiting: false,
  ...over,
});

async function open(width, theme, phone) {
  const options = phone
    ? {
        nativeShell: true,
        serviceWorkers: "block",
        reducedMotion: "reduce",
        isMobile: true,
        hasTouch: true,
        viewport: { width, height: 844 },
      }
    : {
        nativeShell: true,
        serviceWorkers: "block",
        reducedMotion: "reduce",
        viewport: { width, height: 900 },
      };
  const made = await fixture("owner", theme, width, "de", options);
  const state = {
    jobs: [
      running(),
      running({
        id: "j2",
        move: true,
        names: ["Fotos 2025"],
        dir: "Fotos",
        waiting: true,
        bytes: 0,
        copied: 0,
        files: 0,
        done: 0,
        current: "",
      }),
    ],
    controls: [],
    cancels: [],
    forgets: [],
    copies: [],
    prefs: [],
  };
  await made.ctx.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.slice(7);
    if (path === "/files/roots") return route.fulfill({ json: roots });
    if (path === "/files/list")
      return route.fulfill({
        json: url.searchParams.get("path") ? [entry("Unterordner")] : entries,
      });
    if (path === "/files/jobs") return route.fulfill({ json: state.jobs });
    const control = /^\/files\/jobs\/(\w+)\/control$/.exec(path);
    if (control) {
      const body = request.postDataJSON();
      state.controls.push(body);
      state.jobs = state.jobs.map((job) =>
        job.id === control[1] ? { ...job, ...body } : job,
      );
      return route.fulfill({ json: {} });
    }
    const cancel = /^\/files\/jobs\/(\w+)\/cancel$/.exec(path);
    if (cancel) {
      state.cancels.push(cancel[1]);
      state.jobs = state.jobs.map((job) =>
        job.id === cancel[1] ? { ...job, state: "cancelled" } : job,
      );
      return route.fulfill({ json: {} });
    }
    const forget = /^\/files\/transfers\/(\w+)$/.exec(path);
    if (forget && request.method() === "DELETE") {
      state.forgets.push(forget[1]);
      state.jobs = state.jobs.filter((job) => job.id !== forget[1]);
      return route.fulfill({ json: {} });
    }
    if (path === "/files/copy") {
      state.copies.push(request.postDataJSON());
      return route.fulfill({ status: 202, json: running({ id: "dup" }) });
    }
    if (path === "/preferences/files" && request.method() === "PUT") {
      state.prefs.push(request.postDataJSON());
      return route.fulfill({ json: request.postDataJSON() });
    }
    if (path === "/files/properties")
      return route.fulfill({
        json: {
          name: "Homey",
          dir: true,
          size: 0,
          modified: "2026-07-18T07:30:00Z",
        },
      });
    return route.fallback();
  });
  return { ...made, state };
}

/** No text is cut off: no ellipsis, no line clamp in the given parts. */
async function noCutText(scope) {
  const cut = await scope.evaluate((root) =>
    [...root.querySelectorAll("*")]
      .filter((el) => {
        const style = getComputedStyle(el);
        return (
          style.textOverflow === "ellipsis" ||
          (style.webkitLineClamp && style.webkitLineClamp !== "none")
        );
      })
      .map((el) => el.className),
  );
  assert.deepEqual(cut, []);
}

try {
  for (const theme of ["graphit", "hell"]) {
    // Desktop: the file manager in a window of the desktop.
    const { ctx, page, state } = await open(1440, theme, false);
    try {
      await page.goto(base + "/files?root=share/Backup");
      const frame = page.frameLocator("iframe[data-window]").first();
      await frame
        .getByText("Homey", { exact: true })
        .waitFor({ timeout: 30000 });
      await page
        .getByRole("button", { name: "Maximieren", exact: true })
        .first()
        .click();
      // The side bar: title, rows with tiles, the recycle bin at the bottom.
      await frame
        .locator(".side-title")
        .getByText("Dateien", { exact: true })
        .waitFor();
      await frame
        .getByRole("button", { name: "Zuletzt", exact: true })
        .waitFor();
      await frame
        .getByRole("button", { name: "Papierkorb", exact: true })
        .first()
        .waitFor();
      const usb = frame.getByRole("button", { name: "USB-Stick", exact: true });
      assert.match(await usb.getAttribute("aria-describedby"), /.+/);
      // The pill names kind and share; the waiting job is not counted.
      const pill = frame.locator(".btn.jobs-pill:visible").first();
      await pill.getByText("Kopieren · 2 %", { exact: true }).waitFor();
      assert.match(
        await pill.getAttribute("aria-label"),
        /^Dateiaufträge: Kopieren · 2 %$/,
      );
      await pill.click();
      const pop = frame.locator(".jobs-pop");
      await pop.getByText("3 Einträge kopieren", { exact: true }).waitFor();
      await pop
        .getByText("Wartet, bis der Auftrag davor fertig ist", { exact: true })
        .waitFor();
      await pop.getByText(/von 15\.056 Dateien/).waitFor();
      await pop
        .getByText(
          "Läuft auf dem NAS weiter, auch wenn du das Fenster schließt.",
          { exact: true },
        )
        .waitFor();
      if (shots)
        await page.screenshot({ path: `${shots}/desktop-jobs-${theme}.png` });
      // Every action of the former panel is still there.
      await pop
        .getByRole("button", { name: "Pausieren", exact: true })
        .first()
        .click();
      await pop.getByText("Pausiert", { exact: true }).waitFor();
      assert.equal(state.controls.at(-1).paused, true);
      await pop
        .getByLabel("Priorität", { exact: true })
        .first()
        .selectOption("2");
      await page.waitForTimeout(300);
      assert.equal(state.controls.at(-1).priority, 2);
      await pop
        .getByRole("button", { name: "Tempo: unbegrenzt" })
        .first()
        .click();
      await pop.getByLabel("Limit in MB/s", { exact: true }).fill("12");
      await pop.getByLabel("Limit in MB/s", { exact: true }).press("Tab");
      await pop.getByRole("button", { name: "Tempo: 12 MB/s" }).waitFor();
      assert.equal(state.controls.at(-1).rate, 12e6);
      await pop
        .getByRole("button", { name: "Fortsetzen", exact: true })
        .first()
        .click();
      await pop
        .getByRole("button", { name: "Pausieren", exact: true })
        .first()
        .waitFor();
      await pop.locator("summary", { hasText: "Mehr erfahren" }).click();
      await pop.getByText(/höhere Priorität zuerst/).waitFor();
      await noCutText(pop);
      await pop
        .getByRole("button", { name: "Abbrechen", exact: true })
        .nth(1)
        .click();
      await pop
        .getByRole("button", { name: "Auftragseintrag entfernen", exact: true })
        .waitFor();
      assert.deepEqual(state.cancels, ["j2"]);
      await pop
        .getByRole("button", { name: "Auftragseintrag entfernen", exact: true })
        .click();
      await frame
        .locator(".jobs-pop .job")
        .nth(1)
        .waitFor({ state: "detached" });
      assert.deepEqual(state.forgets, ["j2"]);
      assert.equal(await frame.locator(".jobs-pop .job").count(), 1);
      // The focus stayed in the list after its button went away: Escape closes it.
      await page.keyboard.press("Escape");
      await frame.locator(".jobs-pop").waitFor({ state: "hidden" });
      // The context menu in groups, delete red and last.
      await frame
        .locator('[data-file-name="Homey"]')
        .first()
        .click({ button: "right" });
      const menu = frame.getByRole("menu");
      await menu.waitFor();
      const names = (await menu.getByRole("menuitem").allInnerTexts()).map(
        (text) => text.split("\n")[0].trim(),
      );
      for (const name of [
        "Öffnen",
        "In neuem Fenster öffnen",
        "Kopieren",
        "Ausschneiden",
        "Kopieren nach …",
        "Verschieben nach …",
        "Duplizieren",
        "Umbenennen",
        "Zu Favoriten",
        "Link teilen",
        "Herunterladen",
        "Informationen",
        "In den Papierkorb",
      ])
        assert.ok(names.includes(name), `menu entry ${name}: ${names}`);
      assert.equal(names.at(-1), "In den Papierkorb");
      assert.equal((await menu.getByRole("group").count()) >= 5, true);
      await noCutText(menu);
      if (shots)
        await page.screenshot({ path: `${shots}/desktop-menu-${theme}.png` });
      await menu
        .getByRole("menuitem", { name: "Duplizieren", exact: true })
        .click();
      await page.waitForTimeout(300);
      assert.deepEqual(state.copies.at(-1), {
        root: "share/Backup",
        paths: ["Homey"],
        toRoot: "share/Backup",
        toDir: "",
        move: false,
        conflict: "rename",
      });
      await frame
        .locator('[data-file-name="Homey"]')
        .first()
        .click({ button: "right" });
      await frame
        .getByRole("menuitem", { name: "Zu Favoriten", exact: true })
        .click();
      await frame
        .locator(".favorite-row")
        .getByRole("button", { name: "Homey", exact: true })
        .waitFor();
      assert.ok(
        state.prefs.some((p) =>
          p.favorites?.some(
            (f) => f.root === "share/Backup" && f.path === "Homey",
          ),
        ),
      );
      // "Link teilen" copies the address of the place in TitanOS (no public link).
      await ctx.grantPermissions(["clipboard-read", "clipboard-write"], {
        origin: base,
      });
      await frame
        .locator('[data-file-name="Homey"]')
        .first()
        .click({ button: "right" });
      await frame
        .getByRole("menuitem", { name: "Link teilen", exact: true })
        .click();
      await frame.getByText(/^Link kopiert\./).waitFor();
      const link = await frame
        .locator("body")
        .evaluate(() => navigator.clipboard.readText());
      assert.equal(link, base + "/files?root=share%2FBackup&path=Homey");
      // "In neuem Fenster öffnen" opens a second window of the file manager there.
      await frame
        .locator('[data-file-name="Homey"]')
        .first()
        .click({ button: "right" });
      await frame
        .getByRole("menuitem", { name: "In neuem Fenster öffnen", exact: true })
        .click();
      await page.waitForFunction(() =>
        [...document.querySelectorAll("iframe[data-window]")].some((f) =>
          f.getAttribute("src")?.includes("path=Homey"),
        ),
      );
      assert.equal(await page.locator("iframe[data-window]").count(), 2);
      await page
        .locator("section.win")
        .last()
        .getByRole("button", { name: "Schließen", exact: true })
        .click();
      await page
        .locator("iframe[data-window]")
        .nth(1)
        .waitFor({ state: "detached" });
      // Alt+Enter shows the information of the chosen entry.
      await frame.locator('[data-file-name="Router.backup"]').first().click();
      await page.keyboard.press("Alt+Enter");
      await frame.getByRole("dialog").waitFor();
      assert.equal(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        true,
      );
    } finally {
      await ctx.close();
    }

    // Narrower windows: the head wraps, nothing is cut off or scrolls sideways.
    if (theme === "graphit")
      for (const width of [800, 1100]) {
        // A window of this width on a wide desktop (as scripts/test-ui-windows.mjs does).
        const made = await open(1600, theme, false);
        await made.ctx.addInitScript((w) => {
          localStorage.setItem(
            "titanos.desktop.windows.alex",
            JSON.stringify([
              {
                id: "w1",
                app: "app:files",
                href: "/files?root=share/Backup",
                title: "Dateien",
                x: 120,
                y: 40,
                w,
                h: 820,
                z: 10,
                minimized: false,
                snap: null,
              },
            ]),
          );
        }, width);
        try {
          await made.page.goto(base + "/");
          const f = made.page.frameLocator("iframe[data-window]").first();
          await f
            .getByText("Homey", { exact: true })
            .waitFor({ timeout: 30000 });
          await made.page.waitForTimeout(800);
          const pill = f.locator(".btn.jobs-pill:visible").first();
          await pill.waitFor();
          const body = f.locator("body");
          assert.deepEqual(
            await body.evaluate(cutTextIn),
            [],
            `cut text @${width}`,
          );
          assert.ok(
            await body.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth + 1,
            ),
            `overflow @${width}`,
          );
          await pill.click();
          await f.locator(".jobs-pop").waitFor();
          assert.deepEqual(
            await body.evaluate(cutTextIn),
            [],
            `cut text in the popover @${width}`,
          );
          const box = await f.locator(".jobs-pop").boundingBox();
          // Both boxes in page coordinates.
          const view = await made.page
            .locator("iframe[data-window]")
            .first()
            .boundingBox();
          assert.ok(
            box.x >= view.x - 1 &&
              box.y >= view.y - 1 &&
              box.x + box.width <= view.x + view.width + 1 &&
              box.y + box.height <= view.y + view.height + 1,
            `popover inside the window @${width}: ${JSON.stringify({ box, view })}`,
          );
          if (shots)
            await made.page.screenshot({
              path: `${shots}/desktop-${width}-jobs-${theme}.png`,
            });
        } finally {
          await made.ctx.close();
        }
      }

    // Phone: the pill shows the share, the jobs and the menu are sheets.
    const phone = await open(390, theme, true);
    try {
      const p = phone.page;
      await p.goto(base + "/files?root=share/Backup");
      await p
        .getByText("Homey", { exact: true })
        .first()
        .waitFor({ timeout: 30000 });
      const pill = p.locator(".btn.jobs-pill:visible").first();
      await pill.getByText("2 %", { exact: true }).waitFor();
      await pill.click();
      const sheet = p.locator(".jobs-pop");
      await sheet.getByText("3 Einträge kopieren", { exact: true }).waitFor();
      const box = await sheet.boundingBox();
      assert.ok(
        box && Math.abs(box.x) < 1 && Math.abs(box.width - 390) < 2,
        "jobs sheet spans the width",
      );
      await noCutText(sheet);
      assert.deepEqual(
        await p.evaluate(cutTextIn),
        [],
        "cut text on the phone",
      );
      if (shots)
        await p.screenshot({ path: `${shots}/phone-jobs-${theme}.png` });
      await sheet
        .getByRole("button", { name: "Pausieren", exact: true })
        .first()
        .focus();
      await p.keyboard.press("Escape");
      await sheet.waitFor({ state: "hidden" });
      await p
        .getByRole("button", { name: "Aktionen für Homey", exact: true })
        .click();
      const menu = p.getByRole("menu");
      await menu
        .locator(".sheet-head")
        .getByText("Homey", { exact: true })
        .waitFor();
      assert.equal(
        await menu
          .getByRole("menuitem", { name: "In neuem Fenster öffnen" })
          .count(),
        0,
      );
      const last = menu.getByRole("menuitem").last();
      assert.equal((await last.innerText()).trim(), "In den Papierkorb");
      assert.ok(await last.evaluate((el) => el.classList.contains("danger")));
      await noCutText(menu);
      if (shots)
        await p.screenshot({ path: `${shots}/phone-menu-${theme}.png` });
      assert.equal(
        await p.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        true,
      );
    } finally {
      await phone.ctx.close();
    }
  }
  assert.deepEqual(errors, []);
  console.log(
    "1.43 file manager: jobs pill and popover/sheet, grouped menu, side bar – graphit and hell, desktop and phone passed",
  );
} finally {
  await browser.close();
}

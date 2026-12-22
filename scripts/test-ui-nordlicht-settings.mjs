// The real settings window and the phone's settings page, using disposable API fixtures.
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const base = process.env.UI_URL || "http://127.0.0.1:5297";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const engine = process.env.UI_ENGINE || "chromium";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await playwright[engine].launch({
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
/** Checks that failed but let the run go on; the run fails at its end. */
const broken = [];
const out = process.env.UI_OUTPUT;
if (out) await mkdir(out, { recursive: true });

async function check(width) {
  const desktop = width >= 900;
  const { ctx, page, data } = await fixtureFactory(browser, errors)(
    "owner",
    desktop ? "hell" : "graphit",
    width,
    "de",
    {
      nativeShell: true,
      serviceWorkers: "block",
      hasTouch: !desktop,
      isMobile: !desktop,
      reducedMotion: "reduce",
      viewport: { width, height: desktop ? 900 : 844 },
    },
  );
  page.setDefaultTimeout(18000);
  try {
    data.prefs.appearance.font = 115;
    const job = {
      job: {
        id: "nacht",
        enabled: true,
        sources: ["Documents"],
        applications: [],
        every: "daily",
        time: "01:00",
        destination: { type: "usb", folder: "Sicherung" },
        keep: { last: 2 },
      },
      stateKnown: true,
      secretSet: {},
      next: null,
      state: {
        running: false,
        phase: "",
        lastError: "drive missing",
        lastErrorCode: "usb_not_found",
        bytesDone: 0,
        bytesTotal: 0,
        lastOK: "2026-11-20T12:00:00Z",
        lastRun: "2026-11-26T01:00:00Z",
      },
    };
    const healthy = structuredClone(job);
    healthy.job.id = "archiv";
    healthy.state.lastError = "";
    healthy.state.lastErrorCode = "";
    await ctx.route("**/api/v1/notifications", (r) =>
      r.fulfill({
        json: {
          messages: [
            {
              id: 71,
              time: "2026-11-26T01:08:00Z",
              severity: "error",
              kind: "backup_failed",
              subject: "nacht",
              title: "Backup nacht fehlgeschlagen",
              text: "Das Ziel ist nicht erreichbar.",
            },
          ],
        },
      }),
    );
    await ctx.route("**/api/v1/backups", (r) =>
      r.fulfill({
        json: {
          jobs: [healthy, job],
          shares: ["Documents"],
          volumes: ["Safe"],
          smbTargets: [],
        },
      }),
    );
    data.dockerContainers = [
      {
        id: "server-a1",
        name: "immich_server",
        managed: true,
        app: "immich",
        service: "server",
        state: "running",
        since: "2026-11-26T01:00:00Z",
        image: "immich:test",
        ports: [],
        cpuHistory: [],
        webui: "",
        publicUrl: "",
        icon: "",
        cpuPercent: 2,
        memoryBytes: 1e6,
        updateAvailable: false,
      },
    ];
    await ctx.route("**/api/v1/docker/containers/server-a1/logs?*", (r) =>
      r.fulfill({ json: { logs: "Nordlicht: Immich server ready" } }),
    );
    const recovered = "/mnt/Data/Documents/Brief.txt";
    await ctx.route("**/api/v1/backups/nacht/snapshots/*/files?*", (r) =>
      r.fulfill({
        json: {
          entries: [
            { name: "Brief.txt", path: recovered, type: "file", size: 26 },
          ],
          total: 1,
          cut: false,
        },
      }),
    );
    let restore;
    await ctx.route("**/api/v1/backups/nacht/restore", (r) => {
      restore = r.request().postDataJSON();
      return r.fulfill({ json: { target: "/mnt/Safe/restore-nacht" } });
    });
    await ctx.route("**/api/v1/preferences/appearance", (r) => {
      if (r.request().method() === "PUT")
        data.prefs.appearance = r.request().postDataJSON();
      return r.fulfill({ json: data.prefs.appearance });
    });
    await ctx.addInitScript(
      ({ desktop }) => {
        if (desktop)
          localStorage.setItem(
            "titanos.desktop.windows.alex",
            JSON.stringify([
              {
                id: "w1",
                app: "app:settings",
                href: "/settings",
                title: "Einstellungen",
                x: 10,
                y: 12,
                w: 1180,
                h: 755,
                z: 1,
                minimized: false,
                snap: null,
              },
            ]),
          );
      },
      { desktop },
    );
    const settings = () =>
      desktop ? page.frameLocator('iframe[data-app="app:settings"]') : page;
    // 1.82: in a window the backups are a program of their own.
    const backups = () =>
      desktop ? page.frameLocator('iframe[data-app="app:backup"]') : page;
    const closeBackups = async () => {
      if (!desktop) return;
      const win = page.locator("section.win", {
        has: page.locator('iframe[data-app="app:backup"]'),
      });
      await win.locator(".ctl.close").click();
      await win.waitFor({ state: "detached" });
    };
    const openSetting = async (href) => {
      if (!desktop) return page.goto(base + href);
      await page
        .locator('iframe[data-app="app:settings"]')
        .evaluate((frame, href) => {
          frame.contentWindow.postMessage(
            { type: "titanos-goto", href },
            location.origin,
          );
        }, href);
    };
    // 1.47: the start page searches in the page itself, also in a window
    // (it has no side bar there); 1.51 (§138-4): the pages below it have no
    // side bar either – their search button leads to that search.
    const search = () => settings().locator(".home-search").getByRole("searchbox");
    // The start page: the NAS beside the list (in a window) or above it.
    const home = () => settings().locator("#settings-home-nas");
    await page.goto(base + (desktop ? "/" : "/settings"));
    await search().waitFor();
    await home().waitFor();
    if (desktop) {
      assert.equal(
        await page.locator("section.win nav.side").count(),
        0,
        "no side bar on the start page",
      );
      // "Zu erledigen" in the NAS column leads to the failed backup.
      await settings()
        .locator('#settings-home-nas-todo a[href$="#backup-nacht"]')
        .click();
    } else {
      await page.locator("[data-phone-bell]").click();
      await page
        .getByRole("button", { name: /Backup nacht fehlgeschlagen/ })
        .click();
      await page
        .locator(".notice-detail")
        .getByRole("button", { name: "Details öffnen" })
        .click();
      await page.waitForURL("**/settings/backups/data#backup-nacht");
    }
    const failed = backups().locator("#backup-nacht");
    await failed
      .locator(".notice-error")
      .getByText("Dieses Laufwerk ist nicht (mehr) angeschlossen.")
      .waitFor();
    if (desktop) {
      await closeBackups();
      await openSetting("/settings/timezone");
      await settings().locator(".sub-head").waitFor();
      assert.equal(await page.locator("section.win nav.side").count(), 0);
      await openSetting("/settings");
      await home().waitFor();
    } else {
      const back = page.getByRole("button", { name: "Eine Ebene zurück", exact: true });
      await back.click();
      await page.waitForURL("**/settings?area=data");
      // 1.47: the phone's settings are one list; "?area=data" is that list,
      // scrolled to the heading of the area, and the arrow leads home next.
      await search().waitFor();
      const heading = page.locator("#settings-home-group-data h2");
      await heading.waitFor();
      await page.waitForFunction(() => {
        const bar = document.querySelector("header.phone-bar");
        const h = document.querySelector("#settings-home-group-data h2");
        if (!bar || !h) return false;
        const top = h.getBoundingClientRect().top;
        const under = bar.getBoundingClientRect().bottom;
        return top >= under - 1 && top < under + 80;
      });
      await page
        .getByRole("button", { name: "Zum Startbildschirm", exact: true })
        .first()
        .waitFor();
      assert.equal(await back.count(), 0, "the list is the top level");
    }
    await page.evaluate(async () => {
      await document.fonts.ready;
      await new Promise(requestAnimationFrame);
      await new Promise(requestAnimationFrame);
    });
    if (out)
      await page.screenshot({
        path: out + "/" + engine + "-" + width + "-systemsteuerung.png",
      });
    await search().fill("Backup wiederherstellen");
    const result = settings().locator(".groups .hit a").first();
    await result.waitFor();
    await search().press("Enter");
    await backups().locator("#restore-files").waitFor();
    await backups()
      .locator("#backup-nacht")
      .getByRole("button", { name: "Wiederherstellen …", exact: true })
      .click();
    const dialog = backups().getByRole("dialog");
    await dialog
      .getByRole("radio", { name: "Einzelne Dateien und Ordner" })
      .check();
    await dialog.getByRole("checkbox", { name: "Brief.txt" }).check();
    await dialog.getByRole("button", { name: "Wiederherstellen" }).click();
    await dialog.getByText("/mnt/Safe/restore-nacht").waitFor();
    assert.deepEqual(restore.paths, [recovered]);
    assert.equal(restore.volume, "Safe");
    await closeBackups();
    await openSetting("/settings?area=notifications");
    await settings()
      .locator("main h1")
      .filter({ hasText: "Benachrichtigungen" })
      .waitFor({ state: "attached" });
    await openSetting("/settings");
    await home().waitFor();
    await search().fill("Benachrichtigungen");
    const moved = settings()
      .locator('.groups .hit a[href="/settings/notifications"]')
      .first();
    await moved.click();
    await settings().locator("#push").waitFor();
    const docker = desktop
      ? page.frameLocator('iframe[data-app="app:docker"]')
      : page;
    const logShown = () =>
      docker
        .getByRole("dialog")
        .getByText("Nordlicht: Immich server ready")
        .waitFor();
    // In a window a page's search button leads to the start page's search,
    // which finds the container's logs too.
    if (desktop) {
      await settings().locator(".sub-head").waitFor();
      await page.waitForTimeout(500);
      await settings()
        .getByRole("button", { name: "In allen Einstellungen suchen" })
        .click();
      await home().waitFor();
      await search().fill("Immich Logs");
      await settings()
        .locator(".groups .hit a")
        .filter({ hasText: "immich" })
        .first()
        .click();
      await logShown();
      // The window of Docker closed again, so that the next search has to
      // open it anew (and the window of the settings is in front).
      const dockerWin = page.locator("section.win", {
        has: page.locator('iframe[data-app="app:docker"]'),
      });
      await dockerWin.locator(".ctl.close").click();
      await dockerWin.waitFor({ state: "detached" });
    }
    // The start page's own search finds them as well and opens them (in a
    // window: in the program Docker, like the side bar's search).
    await openSetting("/settings");
    await home().waitFor();
    await search().fill("Immich Logs");
    await settings()
      .locator(".groups .hit a")
      .filter({ hasText: "immich" })
      .first()
      .click();
    // Collected, asserted at the end: the rest of the run still checks.
    if (!(await logShown().then(() => true, () => false)))
      broken.push(`${width}: the start page's search opens the container's logs`);
    if (desktop) {
      // §132 (29.11.2026): no desktop profiles any more; the transparency
      // stands on the first tab without "Erweitert" around it.
      await openSetting("/settings/appearance");
      await settings().locator("#look-liquid").waitFor();
      assert.equal(await settings().locator("#look-profile").count(), 0);
      assert.equal(await settings().locator("details.advanced-look").count(), 0);
      assert.equal(
        await settings()
          .locator("html")
          .evaluate((el) => el.style.getPropertyValue("--font-scale")),
        "1.15",
      );
      await openSetting("/settings/appearance?tab=colors#h-sliders");
      await settings().locator("#h-sliders #look-liquid").waitFor();
    }
    console.log(
      engine,
      width,
      "settings, backup restore fixture, old URL, named container logs OK",
    );
  } catch (error) {
    console.error(
      engine,
      width,
      page.frames().map((frame) => frame.url()),
      errors,
    );
    for (const frame of page.frames().slice(0, 3))
      console.error(
        (
          await frame
            .locator("body")
            .innerText({ timeout: 1000 })
            .catch(() => "")
        ).slice(0, 550),
      );
    throw error;
  } finally {
    await ctx.close();
  }
}
try {
  if (!process.env.UI_PHONE_ONLY) await check(1280);
  await check(390);
  const { ctx, page, data } = await fixtureFactory(browser, errors)(
    "user",
    "hell",
    390,
    "de",
    {
      nativeShell: true,
      serviceWorkers: "block",
      isMobile: true,
      hasTouch: true,
    },
  );
  try {
    await page.goto(base + "/settings");
    const search = page.locator(".home-search").getByRole("searchbox");
    for (const term of ["Immich Logs", "Backup wiederherstellen"]) {
      await search.fill(term);
      await page
        .locator(".search-result")
        .getByRole("status")
        .filter({ hasText: "Keine" })
        .waitFor();
      assert.equal(await page.locator(".groups .hit").count(), 0);
    }
    assert.ok(
      !data.requests.some(
        ([method, path]) => path === "/docker" || path === "/backups",
      ),
    );
  } finally {
    await ctx.close();
  }
  assert.deepEqual(errors, []);
  assert.deepEqual(broken, [], "failed checks");
} finally {
  await browser.close();
}

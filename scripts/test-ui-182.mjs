// Desktop and phone regressions with isolated test data, never against a NAS.
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const engines = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const engine = process.env.UI_ENGINE || "chromium";
const browser = await engines[engine].launch({ headless: true });
const base = process.env.UI_URL || "http://127.0.0.1:5182";
const errors = [];
const make = fixtureFactory(browser, errors);
const overlaps = (a, b) =>
  a.x < b.x + b.width - 1 &&
  a.x + a.width > b.x + 1 &&
  a.y < b.y + b.height - 1 &&
  a.y + a.height > b.y + 1;
try {
  for (const [width, height] of [
    [900, 520],
    [960, 600],
    [1024, 768],
    [1080, 810],
    [1152, 720],
    [1280, 720],
    [1366, 768],
    [1440, 900],
    [1920, 1080],
    [2560, 1440],
    [3840, 2160],
  ]) {
    const { ctx, page, data } = await make("owner", "graphit", width, "de", {
      nativeShell: true,
      viewport: { width, height },
      serviceWorkers: "block",
    });
    data.prefs.appearance = {
      ...data.prefs.appearance,
      glass: 5,
      blur: 30,
      style: "glass",
    };
    let mine = [];
    await ctx.route("**/api/v1/apps/mine", (route) =>
      route.fulfill({ json: { apps: mine } }),
    );

    await page.goto(base + "/");
    await page.locator(".desk-area .ico").first().waitFor();
    await page.waitForFunction(() => document.documentElement.dataset.surface === "flat");
    const measured = await page.evaluate(() => {
      const area = document.querySelector(".desk-area");
      const dock = area.querySelector(".dock");
      const rail = area.querySelector(".rail");
      const box = (el) => {
        const { x, y, width, height } = el.getBoundingClientRect();
        return { x, y, width, height };
      };
      return {
        icons: [...area.querySelectorAll(".icons .ico")].map(box),
        widgets: [...area.querySelectorAll("[data-widget]")].map(box),
        rail: rail && box(rail),
        dock: dock && box(dock),
        blur: dock && getComputedStyle(dock).backdropFilter,
        chrome: getComputedStyle(document.querySelector(".topbar")).backgroundColor,
      };
    });
    assert.ok(
      measured.icons.length > 4 && measured.widgets.length > 0,
      "fixtures are populated",
    );
    const visualWidgets = measured.rail ? [measured.rail] : measured.widgets;
    assert.ok(
      visualWidgets.every((w) => measured.icons.every((i) => !overlaps(i, w))),
      `${width}×${height}: widgets clear of icons`,
    );
    assert.ok(
      !measured.dock || visualWidgets.every((w) => !overlaps(w, measured.dock)),
      `${width}×${height}: widgets clear of dock`,
    );
    assert.equal(measured.blur, "none");
    assert.ok(!measured.chrome.includes("/"), "the top bar is opaque");
    if (width === 960) {
      const target = page.locator('.ico[data-key="app:settings"]');
      await target.focus();
      await target.press("Enter");
      const win = page.locator(".desk-area .win:not(.min)").first();
      await win.waitFor();
      await page.waitForFunction(() => document.documentElement.dataset.surface === "flat");
      // The settings frame is still loading here; on a slow runner the window can show the
      // glass of the moment before. Wait for the settled state; a lasting glass still fails.
      await win
        .evaluate(
          (el) =>
            new Promise((done) => {
              const until = Date.now() + 10000;
              const tick = () =>
                getComputedStyle(el).backdropFilter === "none" || Date.now() > until
                  ? done()
                  : requestAnimationFrame(tick);
              tick();
            }),
        )
        .catch(() => {});
      assert.equal(await win.evaluate((el) => getComputedStyle(el).backdropFilter), "none");
      const frame = page
        .frames()
        .find((f) => f.parentFrame() && new URL(f.url()).pathname === "/settings");
      assert.ok(frame, "desktop app has its own frame");
      mine = [{ app: "fixture-new", title: "Test-App", webui: "8080", running: true }];
      await frame.evaluate(() =>
        window.parent.postMessage({ type: "titanos-apps-changed" }, location.origin),
      );
      await page.locator('.ico[data-key="docker:fixture-new"]').waitFor({ timeout: 2000 });

      const menu = page.locator('.topbar button[data-opens="launcher"]');
      await menu.click();
      const search = page.getByRole("searchbox").first();
      await search.press("Tab");
      await page.locator(".launcher button:focus").waitFor();
      await page.keyboard.press("Escape");
      await page.locator(".launcher").waitFor({ state: "detached" });
      await page.waitForFunction(() =>
        document.activeElement?.matches('.topbar button[data-opens="launcher"]'),
      );
      assert.ok((await page.request.get(base + "/manual/docs/DESKTOP.md")).ok());
      await menu.click();
      await page
        .locator(".launcher")
        .getByRole("button", { name: "TitanOS", exact: true })
        .click();
      await page
        .locator(".launcher")
        .getByRole("button", { name: "Container und VMs", exact: true })
        .click();
      assert.equal(
        await page.locator('.launcher .grid .cell[data-key="app:files"]').count(),
        0,
      );
      assert.equal(
        await page.locator('.launcher .grid .cell[data-key="app:docker"]').count(),
        1,
      );
      await page.keyboard.press("Escape");
      const help = page.locator('[data-menu="help"]').first();
      await help.click();
      await page.getByRole("menuitem", { name: "Tastenkürzel", exact: true }).click();
      await page.getByRole("dialog", { name: "Tastenkürzel" }).waitFor();
      await page.keyboard.press("Escape");
      await page.waitForFunction(() =>
        document.activeElement?.matches('[data-menu="help"]'),
      );
    }
    await ctx.close();
    console.log(`${engine} ${width}×${height}: no overlap; deckend is solid`);
  }
  const { ctx, page, data } = await make("owner", "hell", 390, "de", {
    nativeShell: true,
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    serviceWorkers: "block",
  });
  data.prefs.appearance = { ...data.prefs.appearance, glass: 5, blur: 30, style: "glass" };
  await page.goto(base + "/");
  await page.locator(".tabbar a[aria-current=page]").waitFor();
  await page.waitForFunction(() => document.documentElement.dataset.mode === "light");
  assert.notEqual(
    await page
      .locator(".tabbar a[aria-current=page]")
      .evaluate((el) => getComputedStyle(el).color),
    "rgb(236, 244, 248)",
  );
  console.log(`${engine} light phone: the tab bar uses theme colours`);
  await ctx.close();
  const large = await make("owner", "graphit", 1440, "de", {
    serviceWorkers: "block",
  });
  const fixtures = Array.from({ length: 1500 }, (_, i) => {
    const name = `fixture-${String(i).padStart(4, "0")}`;
    return {
      id: name,
      name,
      app: name,
      service: name,
      image: "example:v1",
      state: "running",
      ports: [],
      cpuPercent: 0,
      memoryBytes: 0,
      cpuHistory: [],
      webui: "",
      publicUrl: "",
      proxyUrl: "",
    };
  });
  large.data.dockerContainers = fixtures;
  large.data.dockerApps = fixtures.map(({ app }) => app);
  await large.page.goto(base + "/docker");
  const rows = large.page.locator(".app-table .app-row[data-app]");
  await rows.first().waitFor();
  assert.equal(await rows.count(), 100, "1500 apps do not all render");
  assert.match(
    await large.page.locator(".app-table .pager [role=status]").innerText(),
    /1 von 15/,
  );
  await large.page
    .locator(".app-table .pager")
    .getByRole("button", { name: "Weiter" })
    .click();
  assert.match(
    await large.page.locator(".app-table .pager [role=status]").innerText(),
    /2 von 15/,
  );
  assert.equal(await rows.count(), 100);
  await large.page.getByRole("searchbox", { name: "App suchen" }).fill("fixture-1499");
  await large.page.locator('.app-row[data-app="fixture-1499"]').waitFor();
  assert.equal(await rows.count(), 1, "search spans pages");
  await large.ctx.close();
  console.log(`${engine} Docker: 1500 apps, 100 live rows; search spans pages`);
} finally {
  await browser.close();
}

// PLAN 64: Settings › Appearance – the global sliders apply live in every
// window and are saved; Settings › Appearance › Dock changes the dock of the
// desktop (order, size, position) and the dock's right click keeps working;
// the login page in the style of the desktop with its 2FA step, and logout
// lands on it. Isolated API data only; nothing reaches a NAS.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5261 node scripts/test-ui-appearance.mjs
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
const out = process.env.UI_OUTPUT || "out/validation/appearance";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);
const shot = (page, name) => page.screenshot({ path: `${out}/${name}.png` });
const rootVar = (target, name) =>
  target.evaluate(
    (n) =>
      getComputedStyle(document.documentElement).getPropertyValue(n).trim(),
    name,
  );

/** The desktop (no classic frame) with a few programs; PUTs are kept like titand does. */
/** Clicks a tab of Darstellung and waits for its panel. */
async function frame2Tab(page, name) {
  const frame = page.frameLocator("section.win iframe").first();
  await frame.getByRole("tab", { name, exact: true }).click();
  await frame
    .locator(".tab-panel:not([hidden])")
    .first()
    .waitFor({ timeout: 5000 });
}

async function desktop(path = "/", width = 1600, height = 1000, stored = null) {
  const made = await create("owner", "graphit", width);
  await made.page.setViewportSize({ width, height });
  await made.ctx.addInitScript(() => localStorage.removeItem("titanos.layout"));
  if (stored) {
    // An appearance saved by an older version, on the NAS and in the browser.
    made.data.prefs.appearance = { ...made.data.prefs.appearance, ...stored };
    await made.ctx.addInitScript(
      (value) => localStorage.setItem("titanos.appearance", value),
      JSON.stringify(made.data.prefs.appearance),
    );
  }
  made.desktopPuts = [];
  made.data.prefs.desktop = {
    version: 1,
    wallpaper: { source: "builtin", id: "aurora", live: false },
  };
  await made.ctx.route("**/api/v1/**", async (route) => {
    const p = new URL(route.request().url()).pathname.slice(7);
    const method = route.request().method();
    if (p === "/preferences/desktop" && method === "PUT") {
      const body = route.request().postDataJSON();
      made.desktopPuts.push(body);
      made.data.prefs.desktop = body;
      return route.fulfill({ status: 204 });
    }
    if (p === "/apps/mine") return route.fulfill({ json: { apps: [] } });
    return route.fallback();
  });
  await made.page.goto(base + path);
  await made.page.waitForSelector(".desktop", { timeout: 15000 });
  await made.page.waitForTimeout(600);
  return made;
}

// 1. The settings apply at once on the desktop and in every window, and are saved.
// §132 (29.11.2026): only transparency and font size are sliders any more.
{
  const made = await desktop("/settings/appearance");
  const { page, data } = made;
  const frame = page.frameLocator("section.win iframe").first();
  await frame.locator("#look-liquid").waitFor({ timeout: 15000 });
  await shot(page, "01-darstellung");
  const before = await rootVar(page, "--desk-surface");
  // PLAN 73: one slider "Durchsichtig ↔ Deckend" (PLAN 80-1) sets transparency and blur together.
  await frame.locator("#look-liquid").fill("0");
  await frame.locator("#look-font").fill("110");
  // The desktop around the window follows without a reload.
  await page.waitForFunction(
    () =>
      getComputedStyle(document.documentElement)
        .getPropertyValue("--font-scale")
        .trim() === "1.10",
  );
  assert.notEqual(
    await rootVar(page, "--desk-surface"),
    before,
    "desktop glass follows",
  );
  const deskBlur = await rootVar(page, "--desk-blur");
  assert.match(deskBlur, /^\d+px$/);
  assert.equal(await rootVar(page, "--wallpaper-filter"), "saturate(1.00)");
  assert.equal(await rootVar(page, "--radius-scale"), "1.00");
  const panel = await page
    .locator(".glass-panel")
    .first()
    .evaluate((el) => getComputedStyle(el).backdropFilter);
  assert.match(
    panel,
    new RegExp(`blur\\(${deskBlur.replace("px", "")}px\\)`),
    "the desktop's glass panels use the new blur",
  );
  // Saved to the account a moment later.
  await page.waitForTimeout(1200);
  assert.equal(data.prefs.appearance.glass, 80, "clear: most transparent");
  assert.equal(data.prefs.appearance.blur, 10);
  assert.equal(data.prefs.appearance.font, 110);
  assert.equal(data.prefs.appearance.style, "glass");
  await shot(page, "02-schieberegler-live");
  // Theme: light, then dark (§132: no dark variants, dark is Graphit).
  await frame.getByRole("radio", { name: "Hell" }).click();
  await page.waitForFunction(
    () => document.documentElement.getAttribute("data-mode") === "light",
  );
  await shot(page, "03-hell");
  await frame.getByRole("radio", { name: "Dunkel" }).click();
  await page.waitForFunction(
    () => document.documentElement.getAttribute("data-theme") === "graphit",
  );
  assert.equal(
    await frame.getByRole("radio", { name: "Mitternacht" }).count(),
    0,
    "no dark variants any more",
  );
  await page.waitForTimeout(1000);
  assert.equal(data.prefs.appearance.theme, "graphit");
  // Persisted: a new load shows the same.
  await page.reload();
  await page.waitForSelector(".desktop");
  await page.waitForTimeout(800);
  assert.equal(await rootVar(page, "--font-scale"), "1.10");
  assert.equal(
    await page.evaluate(() => document.documentElement.dataset.theme),
    "graphit",
  );
  // PLAN 67: the tabs of the page, the mode as three small previews.
  // PLAN 86: language and font size on the first tab, named for it.
  for (const name of [
    "Feinheiten und Effekte",
    "Hintergrund",
    "Dock",
    "Anmeldeseite",
    "Farben und Schrift",
  ]) {
    await frame2Tab(page, name);
  }
  // Removed options of the classic frame are gone.
  const frame2 = page.frameLocator("section.win iframe").first();
  await frame2.locator("#look-liquid").waitFor({ timeout: 15000 });
  for (const gone of ["Oben", "Seitlich", "Hintergrund des Dashboards"])
    assert.equal(
      await frame2.getByText(gone, { exact: true }).count(),
      0,
      `no "${gone}" any more`,
    );
  await made.ctx.close();
}

// 1b. §132: what older versions offered is gone from the page; an account that
// changed it gets the standard look, and the stored values stay for the way back.
{
  const old = {
    theme: "mitternacht",
    desktopProfile: "kompakt",
    rTile: 28,
    rCtl: 20,
    saturation: 140,
    shine: 55,
    glow: 60,
    glowColor: "#FF0000",
    dialogs: { own: true, glass: 10, blur: 4, shine: 30, dim: 20 },
  };
  const made = await desktop("/settings/appearance", 1600, 1000, old);
  const { page, data } = made;
  const frame = page.frameLocator("section.win iframe").first();
  await frame.locator("#look-liquid").waitFor({ timeout: 15000 });
  assert.equal(
    await page.evaluate(() => document.documentElement.dataset.theme),
    "graphit",
    "a dark variant shows as Graphit",
  );
  assert.equal(await rootVar(page, "--radius-scale"), "1.00");
  assert.equal(await rootVar(page, "--radius-tile"), "14px");
  assert.equal(await rootVar(page, "--wallpaper-filter"), "saturate(1.00)");
  assert.equal(await rootVar(page, "--panel-glow"), "0 0 0 transparent");
  assert.equal(await rootVar(page, "--glass-shine"), "0.20");
  assert.match(await rootVar(page, "--overlay"), /, 0\.70\)$/, "dimming 70 %");
  assert.equal(
    await frame
      .getByRole("radio", { name: "Dunkel" })
      .getAttribute("aria-checked"),
    "true",
  );
  for (const id of [
    "#look-profile",
    "#look-corners",
    "#look-saturation",
    "#look-shine",
    "#look-glow",
    "#look-dim",
    "details.advanced-look",
    "input[type=color]:not([aria-label])",
  ])
    assert.equal(await frame.locator(id).count(), 0, `no ${id} any more`);
  for (const name of ["Exportieren", "Importieren"])
    assert.equal(
      await frame.getByRole("button", { name }).count(),
      0,
      `no "${name}" any more`,
    );
  for (const text of [
    "Desktop-Profil",
    "Dunkle Variante",
    "Eigene Farben",
    "Ecken",
    "Farbstärke",
  ])
    assert.equal(
      await frame.getByText(text, { exact: true }).count(),
      0,
      `no "${text}"`,
    );
  await frame2Tab(page, "Feinheiten und Effekte");
  for (const text of [
    "Glanzkante",
    "Leuchten der Kacheln",
    "Abdunkeln hinter Dialogfenstern",
  ])
    assert.equal(
      await frame.getByText(text, { exact: true }).count(),
      0,
      `no "${text}"`,
    );
  await shot(page, "01b-alte-werte");
  // A change keeps the stored old values for older versions.
  await frame2Tab(page, "Farben und Schrift");
  await frame.locator("#look-font").fill("115");
  await page.waitForTimeout(1200);
  const saved = data.prefs.appearance;
  assert.equal(saved.font, 115);
  assert.equal(saved.theme, "mitternacht");
  assert.equal(saved.rTile, 28);
  assert.equal(saved.saturation, 140);
  assert.equal(saved.glow, 60);
  assert.equal(saved.dialogs.dim, 20);
  await made.ctx.close();
}

// 2. Dock settings: preview, order, size, position, remove, add; the dock follows.
{
  const made = await desktop("/settings/appearance/dock");
  const { page } = made;
  const frame = page.frameLocator("section.win iframe").first();
  await frame
    .locator('[data-testid="dock-pins"] li')
    .first()
    .waitFor({ timeout: 15000 });
  const order = async () =>
    page
      .locator("nav.dock:not(.preview) .slot[data-pinned]")
      .evaluateAll((els) => els.map((e) => e.dataset.key));
  const listed = async () =>
    frame
      .locator('[data-testid="dock-pins"] li')
      .evaluateAll((els) => els.map((e) => e.dataset.key));
  const start = await order();
  assert.deepEqual(await listed(), start, "the list shows the dock's programs");
  assert.ok(start.length >= 4, "standard set in the dock");
  await shot(page, "04-dock-einstellungen");
  // Down with the arrow button.
  await frame
    .locator('[data-testid="dock-pins"] li')
    .first()
    .getByRole("button")
    .nth(1)
    .click();
  await page.waitForFunction(
    (first) =>
      document.querySelector("nav.dock:not(.preview) .slot[data-pinned]")
        ?.dataset.key !== first,
    start[0],
  );
  const moved = await order();
  assert.equal(moved[1], start[0], "first program moved one place back");
  // Dragging in the list: the last one to the front.
  const items = frame.locator('[data-testid="dock-pins"] li');
  await items.last().dragTo(items.first());
  await page.waitForTimeout(300);
  const dragged = await order();
  assert.equal(dragged[0], moved.at(-1), "dragged to the front");
  // Remove one, add one from the list.
  const removed = dragged[1];
  await items.nth(1).getByRole("button").nth(2).click();
  await page.waitForTimeout(200);
  assert.ok(!(await order()).includes(removed), "removed from the dock");
  const option = await frame
    .locator("#dock-add option")
    .evaluateAll((o) => o.map((e) => e.value).filter(Boolean));
  assert.ok(option.includes(removed), "removed program can be added again");
  await frame.locator("#dock-add").selectOption(removed);
  await frame.getByRole("button", { name: "Hinzufügen" }).click();
  await page.waitForTimeout(200);
  assert.equal((await order()).at(-1), removed, "added at the end");
  // Size and position.
  await frame.locator("#dock-size").fill("70");
  await page.waitForFunction(
    () =>
      document
        .querySelector("nav.dock:not(.preview)")
        ?.style.getPropertyValue("--size") === "70px",
  );
  await frame.getByRole("radio", { name: "Links" }).click();
  await page.locator("nav.dock.left:not(.preview)").waitFor();
  assert.ok(
    await frame.locator('[data-testid="dock-preview"] nav.dock.left').count(),
    "preview shows the dock on the left",
  );
  await shot(page, "05-dock-links");
  // Saved once on the NAS, by the desktop.
  await page.waitForTimeout(1800);
  const saved = made.desktopPuts.at(-1)?.dock;
  assert.ok(saved, "desktop saved the dock");
  assert.equal(saved.size, 70);
  assert.equal(saved.position, "left");
  assert.equal(saved.customPinned, true);
  assert.deepEqual(saved.pinned, await order());
  // The dock's own right click still works and the settings window follows it.
  await frame.getByRole("radio", { name: "Unten" }).click();
  await page.locator("nav.dock.bottom:not(.preview)").waitFor();
  // A right click on the dock's free plate (not on an icon).
  await page.locator("nav.dock:not(.preview)").evaluate((el) => {
    const r = el.getBoundingClientRect();
    el.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        cancelable: true,
        clientX: r.left + 3,
        clientY: r.top + r.height / 2,
      }),
    );
  });
  await page.getByRole("menuitem", { name: /Dock bearbeiten/ }).click();
  await page.locator(".dock-edit").waitFor();
  await page.locator('.dock-edit input[type="range"]').first().fill("50");
  for (
    let i = 0;
    i < 30 && (await frame.locator("#dock-size").inputValue()) !== "50";
    i++
  )
    await page.waitForTimeout(100);
  assert.equal(
    await frame.locator("#dock-size").inputValue(),
    "50",
    "settings follow the dock",
  );
  await shot(page, "06-dock-rechtsklick");
  await made.ctx.close();
}

// 3. Login page: desktop style, 2FA step; logout lands on it again.
for (const [width, height, label] of [
  [1440, 900, "desktop"],
  [390, 844, "handy"],
]) {
  const made = await create(
    "owner",
    "graphit",
    width,
    "de",
    width < 600
      ? {
          isMobile: true,
          hasTouch: true,
          deviceScaleFactor: 3,
          viewport: { width, height },
        }
      : {},
  );
  const { ctx, page, data } = made;
  await page.setViewportSize({ width, height });
  await ctx.addInitScript(() => {
    localStorage.removeItem("titanos.layout");
    localStorage.setItem("titanos.login.wallpaper", "dunes");
  });
  let loggedIn = false;
  const logins = [];
  data.prefs.desktop = {
    version: 1,
    wallpaper: { source: "builtin", id: "peaks", live: false },
  };
  await ctx.route("**/api/v1/**", async (route) => {
    const p = new URL(route.request().url()).pathname.slice(7);
    const method = route.request().method();
    if (p === "/session")
      return route.fulfill({
        json: {
          configAvailable: true,
          setupRequired: false,
          user: loggedIn
            ? { name: "alex", role: "owner", twoFactor: true }
            : null,
          hostname: "titan-test",
        },
      });
    if (p === "/login" && method === "POST") {
      const body = route.request().postDataJSON();
      logins.push(body);
      if (!body.code)
        return route.fulfill({
          status: 401,
          json: { error: { code: "second_factor_required", message: "code" } },
        });
      loggedIn = true;
      return route.fulfill({ json: { name: "alex", role: "owner" } });
    }
    if (p === "/logout" && method === "POST") {
      loggedIn = false;
      return route.fulfill({ status: 204 });
    }
    if (p === "/apps/mine") return route.fulfill({ json: { apps: [] } });
    return route.fallback();
  });
  await page.goto(base + "/");
  const login = page.locator('[data-testid="login-page"]');
  await login.waitFor({ timeout: 15000 });
  assert.ok(
    await login.locator(".clock").isVisible(),
    "clock on the login page",
  );
  assert.ok(await login.locator(".card").isVisible(), "glass card");
  const bg = await login
    .locator(".wallpaper")
    .evaluate((el) => getComputedStyle(el).backgroundImage);
  assert.match(bg, /svg/, "the desktop's wallpaper behind the card");
  const card = await login.locator(".card").boundingBox();
  assert.ok(
    card.x >= 0 && card.x + card.width <= width + 0.5,
    "card inside the screen",
  );
  assert.ok(
    (await page.evaluate(() => document.documentElement.scrollWidth)) <= width,
    "no sideways scrolling",
  );
  await shot(page, `07-anmeldung-${label}`);
  await page.getByLabel("Name").fill("alex");
  await page.getByLabel("Passwort").fill("secret-test");
  await page.getByRole("button", { name: "Anmelden", exact: true }).click();
  await page.locator('input[autocomplete="one-time-code"]').waitFor();
  await shot(page, `08-anmeldung-2fa-${label}`);
  await page.locator('input[autocomplete="one-time-code"]').fill("123456");
  await page.getByRole("button", { name: "Anmelden", exact: true }).click();
  // Since 1.37 (§121) the phone start page is NordlichtHome (.nord-home).
  await page.waitForSelector(width < 900 ? ".nord-home" : ".desktop", {
    timeout: 15000,
  });
  assert.equal(logins.length, 2);
  assert.equal(logins[1].code, "123456");
  // The account's wallpaper is remembered for the next login page.
  assert.equal(
    await page.evaluate(() => localStorage.getItem("titanos.login.wallpaper")),
    "peaks",
  );
  // Logout from the menu (PLAN 79-10: its second row of buttons).
  // Since 1.37 the phone has the menu button on its app pages.
  if (width < 900) await page.goto(base + "/?phone=pages");
  await page.locator("[data-menu-button]").first().click();
  await page.locator('.launcher [data-menu-do="logout"]').click();
  await login.waitFor({ timeout: 15000 });
  assert.ok(
    await login.locator(".card").isVisible(),
    "logout lands on the new login page",
  );
  await shot(page, `09-abgemeldet-${label}`);
  // PLAN 67: the account that logged in here is offered on the next login.
  const alex = login.locator(".accounts .account", { hasText: "alex" });
  await alex.waitFor();
  assert.ok(
    await login.getByRole("button", { name: "Anderes Konto" }).isVisible(),
    "another account can be chosen",
  );
  await alex.click();
  assert.equal(
    await page.evaluate(() => document.activeElement?.getAttribute("type")),
    "password",
    "picking the account asks for the password",
  );
  await shot(page, `10-konto-gewaehlt-${label}`);
  await ctx.close();
}

await browser.close();
const relevant = errors.filter(
  (e) => !/Failed to load resource|net::ERR/.test(e),
);
assert.deepEqual(relevant, [], "no script errors");
console.log(
  "PASS appearance sliders live and saved, dock settings, login page, 2FA, logout",
);

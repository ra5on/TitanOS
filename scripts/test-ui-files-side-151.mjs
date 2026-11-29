// 1.51 (PLAN 141, owner 29.11.2026): in Dateien the menu "Ansicht" never
// scrolls sideways ("auf einmal so ein Scrollbild … anstatt die Größe");
// under Einstellungen › Dateien every section of the side bar and every
// share can be switched off and moved ("alles einzeln. Ich möchte das sehen
// oder das nicht sehen"), and Dateien follows. Graphit, de.
//   UI_URL=http://127.0.0.1:5291 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-files-side-151.mjs
import assert from "node:assert/strict";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5291";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);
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

async function filesWindow(width) {
  const made = await fixture("owner", "graphit", 1600, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    viewport: { width: 1600, height: 1000 },
  });
  await made.ctx.addInitScript(
    ({ w }) =>
      localStorage.setItem(
        "titanos.desktop.windows.alex",
        JSON.stringify([
          {
            id: "w1",
            app: "app:files",
            href: "/files",
            title: "Dateien",
            x: 20,
            y: 30,
            w,
            h: 850,
            z: 10,
            minimized: false,
            snap: null,
          },
        ]),
      ),
    { w: width },
  );
  await made.page.goto(base + "/");
  let frame;
  for (let i = 0; i < 80 && !frame; i++) {
    const el = await made.page.$("iframe[data-window]");
    const f = el && (await el.contentFrame());
    if (f && f.url().includes("/files")) frame = f;
    else await made.page.waitForTimeout(250);
  }
  assert.ok(frame, "no Dateien window");
  return { ...made, frame };
}
for (const width of [1500, 1200, 900]) {
  await test(`${width}px window: Ansicht shows its three views without a scroll bar`, async () => {
    const { ctx, frame } = await filesWindow(width);
    const view = frame.getByRole("button", { name: "Ansicht" }).first();
    await view.waitFor({ timeout: 20000 });
    await view.click();
    const panel = frame.locator(".dropdown-panel.view-panel");
    await panel.waitFor();
    const m = await panel.evaluate((el) => ({
      sw: el.scrollWidth,
      cw: el.clientWidth,
    }));
    assert.ok(m.sw <= m.cw + 1, `panel scrolls sideways: ${m.sw} > ${m.cw}`);
    for (const name of ["Details", "Kleine Symbole", "Große Symbole"])
      await panel.getByRole("button", { name }).waitFor();
    assert.deepEqual(await frame.evaluate(cutTextIn), [], "no cut text");
    await ctx.close();
  });
}

await test("Einstellungen › Dateien: switch off Zuletzt and a share, move a share; Dateien follows", async () => {
  const { ctx, page, data } = await fixture("owner", "graphit", 1300, "de", {
    serviceWorkers: "block",
    reducedMotion: "reduce",
  });
  const puts = [];
  await ctx.route("**/api/v1/preferences/order", async (route) => {
    if (route.request().method() === "PUT") {
      const body = route.request().postDataJSON();
      puts.push(body);
      data.prefs.order = { ...(data.prefs.order ?? {}), ...body };
      return route.fulfill({ status: 204 });
    }
    return route.fallback();
  });
  const shares = data.shares.map((s) => s.name);
  assert.ok(shares.length >= 2, "the fixture has two shares");
  await page.goto(base + "/settings/files");
  const group = page.locator("#files-side");
  await group.waitFor({ timeout: 15000 });
  // Zuletzt off.
  await group.getByRole("switch", { name: "Zuletzt" }).uncheck();
  // The second share up (before the first one).
  await group.getByRole("button", { name: `„${shares[1]}“ nach oben` }).click();
  // The first share off.
  await group.getByRole("switch", { name: shares[0], exact: true }).uncheck();
  await page.waitForTimeout(1200);
  const order = data.prefs.order ?? {};
  assert.ok(
    order.filesHidden?.includes("recent"),
    "Zuletzt hidden: " + JSON.stringify(order),
  );
  assert.ok(order.filesHidden?.includes("share/" + shares[0]), "share hidden");
  assert.ok(
    order.files.indexOf("share/" + shares[1]) <
      order.files.indexOf("share/" + shares[0]),
    "share moved",
  );
  assert.deepEqual(
    await page.evaluate(cutTextIn),
    [],
    "no cut text in the settings",
  );

  await page.goto(base + "/files");
  const places = page.locator("#file-places");
  await places.waitFor({ timeout: 15000 });
  await page.waitForTimeout(500);
  const text = await places.innerText();
  assert.ok(!text.includes("Zuletzt"), "Zuletzt still shown");
  assert.ok(text.includes(shares[1]), "the moved share is shown");
  assert.ok(
    !new RegExp(`(^|\\n)${shares[0]}(\\n|$)`).test(text),
    "the hidden share is still shown",
  );
  assert.ok(text.includes("Favoriten"), "the rest stays");
  await ctx.close();
});

await browser.close();
if (errors.length) console.log("page errors:", errors.slice(0, 5));
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);

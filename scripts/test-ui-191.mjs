// 1.91: what Kyce may do in each share. Isolated fixtures only, nothing
// reaches a NAS or a phone.
//   UI_URL=http://127.0.0.1:5173 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-191.mjs
// Checks: /agent?settings=storage opens the storage card of the Agent
// settings; each share has its level, a share the account may not write
// offers only "Kein Zugriff" and "Lesen"; a change is sent to the server;
// "Was darf Kyce auf TitanOS?" in the Kyce settings opens the same card;
// nothing runs out of the window at any width.
import assert from "node:assert/strict";
import { launch, open, agentState } from "./test-ui-agent-183-common.mjs";

const origin = process.env.UI_URL || "http://127.0.0.1:5861";
const { browser, errors, fixture } = await launch();
try {
  for (const [width, height] of [
    [420, 800],
    [1000, 700],
    [1600, 950],
  ]) {
    const puts = [];
    let view = {
      shares: [
        { root: "share/Docs", name: "Docs", kind: "share", writable: true, level: "read" },
        { root: "share/Fotos", name: "Fotos", kind: "share", writable: false, level: "read" },
        { root: "share/Privat", name: "Privat", kind: "share", writable: true, level: "none" },
      ],
      docRoot: "share/Docs",
      docPath: "Kyce",
      docChosen: false,
    };
    const { ctx, page } = await open(fixture, { width, height, phone: false }, {
      state: agentState({}),
      handle: (path, req) => {
        if (path !== "shares") return undefined;
        if (req.method === "PUT") {
          puts.push(req.body);
          if (req.body.shares)
            view = { ...view, shares: view.shares.map((r) => ({ ...r, level: req.body.shares[r.root] ?? r.level })) };
          return view;
        }
        return view;
      },
    });
    await ctx.route("**/api/v1/kyce/**", (r) => r.fulfill({ json: [] }));
    const what = `${width}px`;

    await page.goto(origin + "/agent?settings=storage");
    const card = page.locator("details[data-section='storage'][open] section.shares");
    await card.waitFor();
    const rows = card.locator(".share-row");
    assert.equal(await rows.count(), 3, `${what}: share rows`);
    const fotos = rows.filter({ hasText: "Fotos" }).locator("select");
    assert.deepEqual(
      (await fotos.locator("option").allInnerTexts()).map((s) => s.trim()).length,
      2,
      `${what}: a share without write access offers more than reading`,
    );
    await rows.filter({ hasText: "Docs" }).locator("select").selectOption("edit");
    await card.locator("[role='status']").waitFor();
    assert.equal(puts.at(-1)?.shares?.["share/Docs"], "edit", `${what}: level not sent`);
    assert.equal(puts.at(-1)?.shares?.["share/Privat"], "none", `${what}: other levels not kept`);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    assert.ok(overflow <= 1, `${what}: runs out of the window (${overflow}px)`);
    if (process.env.SHOT) await page.screenshot({ path: `${process.env.SHOT}/storage-${width}.png` });

    // The link in the Kyce settings opens the same card.
    await page.goto(origin + "/agent");
    const frame = page.frameLocator("iframe.kyframe");
    await frame.locator("#composer").waitFor();
    await page.waitForTimeout(600);
    const wide = width >= 900;
    if (!wide) await frame.locator("#bar button[aria-label='Menü öffnen']").click();
    await frame.locator((wide ? "#rail" : "#drawer") + " .dock button[aria-label='Einstellungen']").click();
    await frame.locator(".item", { hasText: "Was darf Kyce auf TitanOS?" }).first().click();
    await page.locator("details[data-section='storage'][open] section.shares").waitFor();
    await ctx.close();
  }
  assert.deepEqual(errors.filter((e) => !/Failed to load resource/.test(e)), []);
  console.log("test-ui-191: ok");
} finally {
  await browser.close();
}

// 1.70: the row "Eigener Nod" in Benutzer › Konto › Apps looks like T-Mail's
// row above it: switch, icon and name on one line, the same indent, on a
// desktop and on a phone. Isolated API data only; nothing reaches a NAS.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5173 node scripts/test-ui-nod-switch.mjs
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
const base = process.env.UI_URL || "http://127.0.0.1:5173";
const out = process.env.UI_OUTPUT || "out/validation/nod-switch";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

const nodInfo = (state, error) => ({
  available: true,
  ready: true,
  version: "0.10.6",
  mcp: true,
  docker: true,
  proxy: true,
  nod: {
    state,
    error,
    version: "0.10.6",
    update: false,
    model: { kind: "ollama", model: "gpt-oss:20b" },
  },
});

for (const [label, width, phone, state, err] of [
  ["desktop-installing", 1280, false, "installing", undefined],
  ["desktop-failed", 1280, false, "failed", "files"],
  ["phone-installing", 390, true, "installing", undefined],
  ["phone-failed", 390, true, "failed", "files"],
]) {
  const { page } = await create(
    "owner",
    "graphit",
    width,
    "de",
    phone
      ? {
          isMobile: true,
          hasTouch: true,
          deviceScaleFactor: 2,
          viewport: { width, height: 844 },
        }
      : {},
  );
  await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) =>
    r.fulfill({ json: { enabled: true } }),
  );
  await page.route(/\/api\/v1\/users\/[^/]+\/nod$/, (r) =>
    r.fulfill({ json: nodInfo(state, err) }),
  );
  await page.goto(base + "/users");
  await page.locator('[data-account="sam"]').first().click();
  const apps = page
    .locator("button[aria-expanded]", { hasText: "Mail an" })
    .first();
  for (
    let i = 0;
    i < 10 && (await apps.getAttribute("aria-expanded")) !== "true";
    i++
  ) {
    await apps.click();
    await page.waitForTimeout(300);
  }
  const nod = page.getByRole("switch", { name: "Eigener Nod" });
  const mail = page.getByRole("switch", { name: /Mail/ });
  await nod.waitFor().catch(async (e) => {
    await page.screenshot({ path: `${out}/${label}-fail.png` });
    throw e;
  });
  await nod.scrollIntoViewIfNeeded();
  const [n, m] = [await nod.boundingBox(), await mail.boundingBox()];
  const [nt, mt] = [
    await page.getByText("Eigener Nod", { exact: true }).boundingBox(),
    await page.getByText(/^Mail \(/).boundingBox(),
  ];
  console.log(
    label,
    "switch x",
    n.x,
    m.x,
    "w",
    n.width,
    m.width,
    "| name x",
    nt.x,
    mt.x,
    "| checked",
    await nod.isChecked(),
  );
  assert.equal(Math.round(n.x), Math.round(m.x), "switch indent");
  assert.equal(Math.round(n.width), Math.round(m.width), "switch width");
  assert.equal(Math.round(nt.x), Math.round(mt.x), "name indent");
  assert.ok(nt.x > n.x + n.width, "name right of the switch");
  assert.equal(await nod.isChecked(), true);
  await page.screenshot({ path: `${out}/${label}.png`, fullPage: false });
  await page.context().close();
}
await browser.close();
assert.deepEqual(errors, []);
console.log("ok");

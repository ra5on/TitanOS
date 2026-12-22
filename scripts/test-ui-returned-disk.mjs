// 2.07 (docs/BTRFS.md): "Platte leeren und neu aufbauen" for a Btrfs disk
// that came back with old data. The button only opens a dialog that names the
// disk and what is lost; nothing is sent before the click on the danger
// button, the danger button never has the focus, a refusal is told in the
// dialog, and the order can be taken back afterwards. Desktop 1280 px (de,
// en) and a 390 px phone without cut text. Isolated API data only; no NAS,
// no disks.
//   UI_URL=http://127.0.0.1:5291 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-returned-disk.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5291";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const out = process.env.UI_OUTPUT || "out/validation/ui-returned-disk";
await mkdir(out, { recursive: true });
const browser = await playwright.chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);

const returned = {
  id: "2",
  model: "Fixture disk",
  serial: "SER-B",
  found: "2026-12-20T10:00:00Z",
};
const words = {
  de: {
    action: "Platte leeren und neu aufbauen",
    cancel: "Abbrechen",
    back: "Auftrag abbrechen",
    check: /Starte zuerst eine Prüfung/,
  },
  en: { action: null, cancel: "Cancel", back: null, check: null },
};

for (const [locale, width, phone] of [
  ["de", 1280, false],
  ["en", 1280, false],
  ["de", 390, true],
]) {
  const { ctx, page } = await fixture(
    "owner",
    "graphit",
    width,
    locale,
    phone
      ? { isMobile: true, hasTouch: true, viewport: { width, height: 844 } }
      : {},
  );
  const sent = [];
  let refuse = true;
  let rebuild;
  await ctx.route("**/api/v1/storage", (route) =>
    route.fulfill({
      json: {
        volumes: [
          {
            name: "Data",
            level: "raid1",
            filesystem: "btrfs",
            mountPoint: "/mnt/Data",
            mounted: true,
            state: "ok",
            sizeBytes: 4e12,
            usedBytes: 1e12,
            raidDisks: 2,
            members: [
              { disk: "sda", state: "active" },
              { disk: "sdb", state: "active" },
            ],
            sync: null,
            mismatches: 0,
            returned: [returned],
            rebuild,
          },
        ],
        disks: ["sda", "sdb"].map((name, i) => ({
          identity: "id-" + name,
          name,
          serial: i ? "SER-B" : "SER-A",
          model: "Fixture disk",
          sizeBytes: 4e12,
          role: "member",
          mounted: false,
          testing: false,
          smart: null,
          volume: "Data",
        })),
        diskSleep: { idleMinutes: 0, available: true, errors: [] },
      },
    }),
  );
  await ctx.route(
    "**/api/v1/storage/volumes/Data/returned/rebuild",
    (route) => {
      const method = route.request().method();
      sent.push([method, route.request().postDataJSON()]);
      if (method === "DELETE") rebuild = undefined;
      else if (refuse) {
        refuse = false;
        return route.fulfill({
          status: 409,
          json: { error: { code: "rebuild_check_first", message: "x" } },
        });
      } else
        rebuild = {
          id: "2",
          state: "asked",
          asked: "2026-12-22T10:00:00Z",
          model: returned.model,
          serial: returned.serial,
        };
      return route.fulfill({ status: 204 });
    },
  );
  const name = `${locale}-${width}`;
  const w = words[locale];
  await page.goto(base + "/storage/volumes");
  const button = w.action
    ? page.getByRole("button", { name: w.action, exact: true })
    : page.getByRole("button", { name: /rebuild/i });
  await page.locator("button.row-name", { hasText: "Data" }).click();
  await button.first().waitFor();
  await page.screenshot({ path: `${out}/${name}-volume.png` });
  await button.first().click();
  const dialog = page.getByRole("dialog");
  await dialog.waitFor();
  await page.waitForTimeout(400);
  await page.screenshot({ path: `${out}/${name}-dialog.png` });
  assert.match(await dialog.innerText(), /SER-B/);
  const danger = dialog.locator(".btn-danger");
  assert.equal(
    await danger.evaluate((b) => b === document.activeElement),
    false,
    "danger button has the focus",
  );
  assert.deepEqual(sent, [], "sent before the click");
  assert.deepEqual(await page.evaluate(cutTextIn), [], `${name}: cut text`);
  const box = await danger.boundingBox();
  assert.ok(
    box && box.x >= 0 && box.x + box.width <= width,
    `${name}: danger button outside`,
  );

  await danger.click();
  const alert = dialog.getByRole("alert");
  await alert.waitFor();
  if (w.check) assert.match(await alert.innerText(), w.check);
  await danger.click();
  await dialog.waitFor({ state: "detached" });
  assert.deepEqual(
    sent,
    Array(2).fill(["POST", { disk: { id: "2", found: returned.found } }]),
  );

  const waiting = page
    .locator('.notice-warn[role="status"]')
    .filter({ hasText: "SER-B" });
  await waiting.waitFor();
  await waiting.scrollIntoViewIfNeeded();
  await page.screenshot({ path: `${out}/${name}-asked.png` });
  await waiting.getByRole("button").click();
  await waiting.waitFor({ state: "detached" });
  assert.equal(sent.at(-1)[0], "DELETE");
  await button.first().waitFor();
  await ctx.close();
  console.log(`ok - ${name}`);
}
await browser.close();
assert.deepEqual(errors, []);

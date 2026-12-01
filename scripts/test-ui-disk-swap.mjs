// 1.68 (PLAN 148 F9): "Platte tauschen" asks before a failed disk leaves its
// volume. The button "Aus dem Volume nehmen" only opens a plain dialog that
// names the disk and the volume and says that the volume has no redundancy
// until the rebuild is over; nothing is sent before the click on the danger
// button. The danger button stands left of "Abbrechen", "Abbrechen" has the
// focus, and Enter never takes the disk out. Desktop 1280 px (de, en) and a
// 390 px phone (dialog as sheet, no cut text). Isolated API data only; no
// NAS, no disks.
//   UI_URL=http://127.0.0.1:5291 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-disk-swap.mjs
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

const disk = (name, serial, extra = {}) => ({
  identity: "id-" + name,
  name,
  serial,
  model: "Fixture disk",
  sizeBytes: 4e12,
  role: "member",
  mounted: false,
  testing: false,
  smart: null,
  volume: "Data",
  ...extra,
});

// RAID 1 "Data": sda works, sdb failed but is still in the case.
async function open(locale = "de", width = 1280, phone = false) {
  const made = await fixture(
    "owner",
    "graphit",
    width,
    locale,
    phone
      ? {
          isMobile: true,
          hasTouch: true,
          viewport: { width: 390, height: 844 },
        }
      : {},
  );
  const { ctx, page } = made;
  const deletes = [];
  let taken = false;
  await ctx.route("**/api/v1/storage", (route) =>
    route.fulfill({
      json: {
        volumes: [
          {
            name: "Data",
            level: "raid1",
            filesystem: "ext4",
            mountPoint: "/mnt/Data",
            mounted: true,
            state: "degraded",
            sizeBytes: 4e12,
            usedBytes: 1e12,
            raidDisks: 2,
            members: taken
              ? [{ disk: "sda", state: "active" }]
              : [
                  { disk: "sda", state: "active" },
                  { disk: "sdb", state: "faulty" },
                ],
            sync: null,
            mismatches: 0,
          },
        ],
        disks: [
          disk("sda", "SER-A"),
          disk("sdb", "SER-B", taken ? { role: "used", volume: "" } : {}),
        ],
        diskSleep: { idleMinutes: 0, available: true, errors: [] },
      },
    }),
  );
  await ctx.route("**/api/v1/storage/volumes/*/disks/*", (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    deletes.push(new URL(route.request().url()).pathname);
    taken = true;
    return route.fulfill({ status: 204 });
  });
  await page.goto(base + "/storage/replace?volume=Data&disk=sdb");
  await page.locator("#swap-pick").waitFor();
  await page
    .locator("#swap-pick")
    .getByRole("button", { name: locale === "de" ? "Weiter" : "Next" })
    .click();
  await page.locator("#swap-prepare").waitFor();
  return { ...made, deletes };
}

const takeOutLabel = {
  de: "Aus dem Volume nehmen",
  en: "Take out of the volume",
};
const confirmLabel = { de: "Herausnehmen", en: "Take out" };
const cancelLabel = { de: "Abbrechen", en: "Cancel" };

await test("Aus dem Volume nehmen asks first; Enter and Abbrechen take nothing out", async () => {
  const { ctx, page, deletes } = await open("de");
  await page.getByRole("button", { name: takeOutLabel.de }).click();
  const dialog = page.locator("dialog[open]");
  await dialog.waitFor();
  const text = await dialog.innerText();
  assert.match(text, /sdb/, "the dialog names the disk");
  assert.match(text, /Data/, "the dialog names the volume");
  assert.match(text, /keine Redundanz/, "the dialog says redundancy is gone");
  assert.match(text, /wiederaufgebaut/, "… until the rebuild is over");
  assert.equal(deletes.length, 0, "opening the dialog sends nothing");

  // "Abbrechen" has the focus; the danger button stands left of it.
  const cancel = dialog.getByRole("button", {
    name: cancelLabel.de,
    exact: true,
  });
  const danger = dialog.getByRole("button", {
    name: confirmLabel.de,
    exact: true,
  });
  assert.ok(
    await cancel.evaluate((el) => el === document.activeElement),
    "Abbrechen has the focus",
  );
  assert.ok(
    !(await danger.evaluate((el) => el === document.activeElement)),
    "the danger button never has the focus first",
  );
  const [c, d] = [await cancel.boundingBox(), await danger.boundingBox()];
  assert.ok(d.x < c.x, `danger button left of Abbrechen (${d.x} < ${c.x})`);
  assert.equal(await danger.getAttribute("type"), "button");

  // Enter on the focused dialog closes it like "Abbrechen".
  await page.keyboard.press("Enter");
  await dialog.waitFor({ state: "detached" });
  assert.equal(deletes.length, 0, "Enter takes nothing out");
  await page.locator("#swap-prepare").waitFor();

  // Escape closes it as well.
  await page.getByRole("button", { name: takeOutLabel.de }).click();
  await dialog.waitFor();
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "detached" });
  assert.equal(deletes.length, 0, "Escape takes nothing out");

  // Only the click on the danger button does it, once.
  await page.getByRole("button", { name: takeOutLabel.de }).click();
  await dialog.waitFor();
  await dialog
    .getByRole("button", { name: confirmLabel.de, exact: true })
    .click();
  await page.locator("#swap-insert").waitFor();
  assert.deepEqual(deletes, ["/api/v1/storage/volumes/Data/disks/sdb"]);
  assert.equal(await page.locator("dialog[open]").count(), 0);
  await ctx.close();
});

await test("the dialog in English", async () => {
  const { ctx, page, deletes } = await open("en");
  await page.getByRole("button", { name: takeOutLabel.en }).click();
  const dialog = page.locator("dialog[open]");
  await dialog.waitFor();
  const text = await dialog.innerText();
  assert.match(text, /sdb/);
  assert.match(text, /Data/);
  assert.match(text, /no redundancy/);
  await dialog
    .getByRole("button", { name: cancelLabel.en, exact: true })
    .click();
  await dialog.waitFor({ state: "detached" });
  assert.equal(deletes.length, 0);
  await ctx.close();
});

await test("phone 390 px: the dialog as a sheet, nothing cut, nothing sent", async () => {
  const { ctx, page, deletes } = await open("de", 390, true);
  await page.getByRole("button", { name: takeOutLabel.de }).click();
  const dialog = page.locator("dialog[open]");
  await dialog.waitFor();
  await page.waitForTimeout(300);
  assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
  const box = await dialog.boundingBox();
  assert.ok(
    box.x >= 0 && box.x + box.width <= 390.5,
    "the sheet fits the phone",
  );
  for (const name of [confirmLabel.de, cancelLabel.de]) {
    const b = await dialog
      .getByRole("button", { name, exact: true })
      .boundingBox();
    assert.ok(b.height >= 43.5, `${name} is a 44 px target`);
  }
  await dialog
    .getByRole("button", { name: cancelLabel.de, exact: true })
    .click();
  await dialog.waitFor({ state: "detached" });
  assert.equal(deletes.length, 0);
  await ctx.close();
});

await browser.close();
const relevant = errors.filter(
  (e) => !/Failed to load resource|net::ERR/.test(e),
);
if (relevant.length) {
  failed++;
  console.log("not ok - script errors", relevant);
}
if (failed) {
  console.log(`FAIL ${failed}`);
  process.exit(1);
}
console.log("PASS disk swap: taking a disk out asks first (F9)");

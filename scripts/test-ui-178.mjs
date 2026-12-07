// 1.78 (owner 03.12.2026): the step "Prüfungen planen" after creating a
// volume. (The checks of the old KI-Agent are gone with that Agent in 1.92.)
//   UI_URL=http://127.0.0.1:5186 PLAYWRIGHT_MODULE=… node scripts/test-ui-178.mjs
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5186";
const shots = process.env.SHOTS || "/tmp/ui-178";
mkdirSync(shots, { recursive: true });
const browser = await playwright.chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE || undefined,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);

// Creating a volume: the step that plans the checks.
{
  const { ctx, page } = await fixture("owner", "graphit", 1280, "de", {
    serviceWorkers: "block",
    reducedMotion: "reduce",
  });
  const planned = [
    {
      id: "j1",
      name: "Neu: RAID-Prüfung",
      kind: "raid-check",
      target: "Neu",
      enabled: true,
      every: "monthly",
      weekdays: [],
      monthDay: 1,
      time: "03:30",
    },
    {
      id: "j2",
      name: "SMART kurz: TEST4",
      kind: "smart-short",
      target: "TEST4",
      enabled: true,
      every: "weekly",
      weekdays: [3],
      monthDay: 0,
      time: "03:30",
    },
    {
      id: "j3",
      name: "SMART lang: TEST4",
      kind: "smart-long",
      target: "TEST4",
      enabled: true,
      every: "monthly",
      weekdays: [],
      monthDay: 15,
      time: "03:30",
    },
  ];
  let saved = null;
  await ctx.route("**/api/v1/storage/volumes", (route) =>
    route.request().method() === "POST"
      ? route.fulfill({ status: 201, json: { checks: { jobs: planned } } })
      : route.fallback(),
  );
  await ctx.route("**/api/v1/maintenance", (route) => {
    const req = route.request();
    if (req.method() === "PUT") {
      saved = req.postDataJSON();
      return route.fulfill({ json: { settings: saved } });
    }
    return route.fulfill({
      json: {
        settings: {
          enabled: true,
          volume: "Data",
          jobs: [
            {
              id: "old",
              name: "Alt",
              kind: "raid-check",
              target: "Data",
              every: "monthly",
              weekdays: [],
              monthDay: 2,
              time: "04:00",
            },
            ...planned,
          ],
        },
      },
    });
  });
  await page.goto(base + "/storage");
  await page.getByRole("button", { name: "Volume anlegen" }).first().click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name", { exact: false }).first().fill("Neu");
  await dialog.getByText("RAID 0", { exact: true }).first().click();
  await dialog.locator("label", { hasText: "vdd" }).first().click();
  await dialog
    .locator("label", { hasText: "unwiderruflich gelöscht" })
    .locator('input[type="checkbox"]')
    .check();
  await dialog.getByRole("button", { name: "Volume anlegen" }).last().click();
  await dialog.getByRole("heading", { name: "Prüfungen planen" }).waitFor();
  await page.screenshot({ path: shots + "/checks-step.png", fullPage: true });
  // Short test on Friday at 02:15, the long one left out.
  await dialog.getByLabel("Wochentag").selectOption("5");
  await dialog.getByLabel("Uhrzeit").nth(1).fill("02:15");
  await dialog.getByRole("checkbox", { name: /SMART-Langtest/ }).uncheck();
  await dialog.getByRole("button", { name: "Übernehmen" }).click();
  await page.waitForFunction(
    () => !document.querySelector('[role="dialog"] h3#checks-step-title'),
  );
  assert.ok(saved, "maintenance saved");
  const ids = saved.jobs.map((j) => j.id);
  assert.deepEqual(
    ids,
    ["old", "j1", "j2"],
    "the long test left out, the old job kept",
  );
  const short = saved.jobs.find((j) => j.id === "j2");
  assert.deepEqual([short.weekdays, short.time], [[5], "02:15"]);
  await ctx.close();
}

await browser.close();
assert.deepEqual(
  errors.filter((e) => !/favicon|ResizeObserver/.test(e)),
  [],
  "browser errors",
);
console.log("ui 178 ok");

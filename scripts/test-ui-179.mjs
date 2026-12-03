// 1.79 (owner 03.12.2026: "in TitanOS hätte ich gerne Benachrichtigungen
// separat wählbar … für jede E-Mail will ich keine Benachrichtigung"): a
// device lists the groups of TitanOS messages and switches them singly.
//   UI_URL=http://127.0.0.1:5187 PLAYWRIGHT_MODULE=… node scripts/test-ui-179.mjs
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5187";
const shots = process.env.SHOTS || "/tmp/ui-179";
mkdirSync(shots, { recursive: true });
const browser = await playwright.chromium.launch({ headless: true });
const errors = [];
const fixture = fixtureFactory(browser, errors);
const { ctx, page } = await fixture("owner", "graphit", 1280, "de", {
  serviceWorkers: "block",
  reducedMotion: "reduce",
});
const device = {
  id: "d1",
  name: "iPhone",
  service: "web.push.apple.com",
  created: "2026-12-01T10:00:00Z",
  app: "titanos",
  off: [],
  offGroups: [],
};
const puts = [];
await page.route("**/api/v1/notifications/push", (route) =>
  route.fulfill({ json: { publicKey: "k".repeat(87), devices: [device] } }),
);
await page.route("**/api/v1/notifications/push/d1", (route) => {
  const body = route.request().postDataJSON();
  puts.push(body);
  for (const [g, on] of Object.entries(body.groups ?? {})) {
    device.offGroups = on
      ? device.offGroups.filter((x) => x !== g)
      : [...device.offGroups, g];
  }
  if (body.nas === false && !device.off.includes("nas")) device.off.push("nas");
  if (body.nas === true) device.off = device.off.filter((k) => k !== "nas");
  return route.fulfill({ json: device });
});
await page.goto(base + "/settings/notifications");
await page.getByText("Mitteilungen auf diesem Gerät").first().click();
const groups = page.getByRole("group", {
  name: "Welche Meldungen von TitanOS",
});
await groups.waitFor();
assert.equal(await groups.getByRole("checkbox").count(), 8, "eight groups");
await groups.getByRole("checkbox", { name: "Updates" }).uncheck();
await page.waitForTimeout(200);
assert.deepEqual(puts.at(-1).groups, { updates: false });
assert.equal(
  await groups.getByRole("checkbox", { name: "Updates" }).isChecked(),
  false,
);
await groups.scrollIntoViewIfNeeded();
await page.screenshot({ path: shots + "/push-groups.png", fullPage: true });
// Without TitanOS messages the groups go away.
await page.getByRole("checkbox", { name: "Meldungen von TitanOS" }).uncheck();
await groups.waitFor({ state: "detached" });
await ctx.close();
await browser.close();
assert.deepEqual(
  errors.filter((e) => !/favicon|ResizeObserver/.test(e)),
  [],
  "browser errors",
);
console.log("ui 179 ok");

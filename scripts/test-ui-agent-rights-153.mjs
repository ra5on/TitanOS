// 1.53 (owner 29.11.2026, phone: changing a right in the Agent's settings
// jumped back to the top with the group closed): the group stays open and
// the page where it was.
//   UI_URL=http://127.0.0.1:5292 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-rights-153.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5292";
const browser = await playwright.chromium.launch({ headless: true });
const fixture = fixtureFactory(browser, []);
const { ctx, page } = await fixture("owner", "graphit", 390, "de", {
  serviceWorkers: "block",
  reducedMotion: "reduce",
  isMobile: true,
  nativeShell: true,
  hasTouch: true,
  viewport: { width: 390, height: 844 },
});
const caps = [
  "calendar.search",
  "contacts.search",
  "docs.read",
  "files.read",
  "files.search",
  "web.search",
  "web.read",
  "calendar.create",
  "calendar.update",
].map((id) => ({
  id,
  title: id,
  app: id.split(".")[0],
  effective: "auto",
  ceiling: "auto",
  preferred: "auto",
  change: id.includes("create") || id.includes("update"),
}));
const state = {
  chats: [],
  jobs: [],
  settings: {
    theme: "system",
    motion: "off",
    dotSize: 10,
    paused: false,
    colors: {},
    rights: {},
    notifications: { result: true, blocker: true, approval: true },
  },
  capabilities: caps,
};
await ctx.route("**/api/v1/services/state", (r) =>
  r.fulfill({ json: { agent: true } }),
);
await ctx.route("**/api/v1/personal-agent/**", (route) => {
  const req = route.request();
  const part = new URL(req.url()).pathname.split("/personal-agent/")[1];
  if (part === "settings") {
    Object.assign(state.settings, req.postDataJSON());
    return route.fulfill({ json: JSON.parse(JSON.stringify(state)) });
  }
  if (part === "state") return route.fulfill({ json: state });
  if (part === "model/readiness")
    return route.fulfill({ json: { state: "ready", model: "m" } });
  return route.fulfill({
    json:
      part === "memory"
        ? { items: [] }
        : part === "skills"
          ? { skills: [] }
          : {},
  });
});
await page.goto(base + "/agent");
await page.waitForTimeout(2500);
await page.locator(".pa-phone-head .pa-round").first().click();
await page.waitForTimeout(500);
await page
  .locator(".pa-drawer")
  .getByRole("button", { name: /Einstellungen/ })
  .first()
  .click();
await page.waitForTimeout(800);
const info = async () =>
  await page.evaluate(() => {
    const s = [...document.querySelectorAll("*")]
      .filter((e) => e.scrollTop > 0)
      .map((e) => e.className.split(" ")[0] + ":" + e.scrollTop);
    return {
      url: location.pathname + location.search,
      open: [...document.querySelectorAll("details.pa-settings-card")].map(
        (d) => d.open,
      ),
      scrolled: s,
      top: document.querySelector(".pa-pane")?.scrollTop ?? 0,
    };
  });
let sel = page.locator('details[data-section="permissions"] select').nth(3);
await page.locator('details[data-section="permissions"] summary').click();
await page.waitForTimeout(400);
await sel.scrollIntoViewIfNeeded();
const before = await info();
await sel.selectOption({ index: 1 });
await page.waitForTimeout(1500);
const after = await info();
assert.equal(after.open[0], true, "the rights group closed");
assert.ok(
  Math.abs(after.top - before.top) < 120 && after.top > 200,
  `jumped: ${before.top} → ${after.top}`,
);
console.log("ok - changing a right keeps the group open and the place");
await browser.close();

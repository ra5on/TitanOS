// Run against the local development web UI with isolated API fixtures.
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5277";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const browser = await chromium.launch({ headless: true, executablePath: process.env.BROWSER_EXECUTABLE });
const errors = [];
const fixture = fixtureFactory(browser, errors);

try {
  for (const width of [390, 320]) {
    const { page, ctx } = await fixture("owner", "graphit", width, "de", {
      viewport: { width, height: 844 },
      isMobile: true,
      hasTouch: true,
    });
    try {
      await ctx.addInitScript(() => localStorage.removeItem("titanos.layout"));
      const bar = page.locator("header.phone-bar");
      // 1.47: a settings page names itself large under the bar; the bar
      // keeps its name (for later, when the page is scrolled) but leaves it
      // out of sight and out of the screen reader while the title shows.
      const named = async (name) => {
        const large = page.locator("h1.large-title", { hasText: name });
        await large.waitFor();
        assert.equal((await large.innerText()).trim(), name);
        await bar.locator(".heading.quiet", { hasText: name }).waitFor({ state: "attached" });
        assert.equal(await bar.locator(".heading").getAttribute("aria-hidden"), "true");
        const top = await bar.boundingBox();
        const title = await large.boundingBox();
        // Right under the bar, not pushed down by a path or a second head.
        assert.ok(title.y >= top.y + top.height - 1 && title.y < top.y + top.height + 40, `title at ${title.y}`);
        return title;
      };
      await page.goto(base + "/settings/backups");
      const title = await named("Sicherungen");
      assert.equal(await page.locator(".set-path").count(), 0);
      const status = page.getByRole("heading", { name: "Sicherungsstand" });
      const refresh = page.getByRole("button", { name: "Status aktualisieren" });
      // The first section follows the large title at once (before 1.47 it
      // followed the bar: y < 115 with a 64 px bar, i.e. within 51 px).
      assert.ok((await status.boundingBox()).y < title.y + title.height + 51);
      assert.ok(Math.abs((await status.boundingBox()).y - (await refresh.boundingBox()).y) < 30);
      const restore = page.getByRole("link", { name: "Datei zurückholen" });
      assert.ok((await restore.boundingBox()).y < 430);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));

      await page.goto(base + "/settings/network?tab=remote");
      await named("Netzwerk");
      await page.getByRole("tab", { name: "Fernzugriff" }).waitFor();
      assert.equal(await page.getByRole("button", { name: "Netz hinzufügen" }).count(), 0);
      await page.getByRole("tab", { name: "Übersicht" }).click();
      await page.getByRole("button", { name: "Netz hinzufügen" }).waitFor();

      await page.goto(base + "/settings");
      await page.getByRole("link", { name: "Von unterwegs zugreifen" }).waitFor();
      const search = page.getByRole("searchbox");
      for (const [query, href] of [
        ["von unterwegs", "/settings/network?tab=remote"],
        ["Passwort ändern", "/account#acc-password"],
        ["Daten zurückholen", "/settings/backups/restore"],
      ]) {
        await search.fill(query);
        await page.locator('#settings-home-0 a[href="' + href + '"]').waitFor();
      }
    } finally {
      await ctx.close();
    }
  }
  assert.deepEqual(errors, []);
  console.log("Mobile Seitenköpfe und Suchwege bei 390 und 320 Pixeln geprüft.");
} finally {
  await browser.close();
}

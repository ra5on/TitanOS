// The delete dialog of an account names what goes with it (GET
// /api/v1/users/{name}/account-data): the T-Mail mailboxes (1.05), the
// events, contacts and reminders of T-Kalender, Kontakte and Erinnerungen
// (1.11, 1.13), named without a number when the data volume is missing, and
// the dialog as before on a NAS without the route. (1.03 to 1.91 this was
// /agent-data with the counts of the old KI-Agent, gone in 1.92.) Desktop
// width and a phone, German and English. Isolated API data only; nothing
// reaches a NAS.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5201 node scripts/test-ui-account-delete.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5201";
const out = process.env.UI_OUTPUT || "out/validation/account-delete";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

async function openDelete({
  width = 1280,
  locale = "de",
  accountData,
  phone = false,
} = {}) {
  const made = await create(
    "owner",
    "graphit",
    width,
    locale,
    phone
      ? {
          isMobile: true,
          hasTouch: true,
          deviceScaleFactor: 3,
          viewport: { width, height: 844 },
        }
      : {},
  );
  if (accountData) made.data.accountData = accountData;
  const { page } = made;
  await page.goto(base + "/users");
  await page.locator('[data-account="sam"]').first().click();
  await page
    .getByRole("button", {
      name: locale === "de" ? "Löschen" : "Delete",
      exact: true,
    })
    .first()
    .click();
  const dialog = page.getByRole("dialog");
  await dialog.waitFor();
  return { ...made, dialog };
}

// The counts of the fixture's "sam": mailboxes, events, contacts, reminders.
for (const [width, phone] of [
  [1280, false],
  [390, true],
]) {
  const { ctx, page, dialog } = await openDelete({ width, phone });
  const list = dialog.locator("[data-account-data]");
  await list.waitFor();
  assert.deepEqual(
    (await list.locator("li").allTextContents()).map((s) => s.trim()),
    [
      "Mail-Postfächer (1) mit Servern, Passwörtern, Signaturen, Regeln und Adressbuch",
      "Termine im Kalender: 12",
      "Kontakte: 4",
      "Erinnerungen: 2",
    ],
  );
  await dialog.getByText("Mit dem Konto wird mitgelöscht:").waitFor();
  // Nothing cut off, nothing beside the screen; the danger button is left of Cancel.
  assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
  const box = await dialog.boundingBox();
  assert.ok(
    box.x >= 0 && box.x + box.width <= width + 0.5,
    "dialog on the screen",
  );
  const danger = await dialog.locator(".btn-danger").boundingBox();
  const cancel = await dialog
    .getByRole("button", { name: "Abbrechen" })
    .boundingBox();
  assert.ok(
    danger.x < cancel.x || danger.y > cancel.y,
    "danger left of Cancel",
  );
  await page.screenshot({ path: `${out}/konto-loeschen-${width}.png` });
  await ctx.close();
}

// Nothing stored: no list, the note instead.
{
  const { ctx, page, dialog } = await openDelete({
    locale: "en",
    accountData: {
      sam: { mailAccounts: 0, calendarEvents: 0, contacts: 0, reminders: 0 },
    },
  });
  const list = dialog.locator("[data-account-data]");
  await list.waitFor();
  assert.equal(await list.locator("li").count(), 0);
  await list
    .getByText(
      "No mailboxes, events, contacts or reminders are stored for this account.",
    )
    .waitFor();
  await page.screenshot({ path: `${out}/account-delete-nothing.png` });
  await ctx.close();
}

// 1.11: T-Kalender and Kontakte go along – counted, and named without a
// number while the data volume is missing (never "0").
{
  const { ctx, page, dialog } = await openDelete({
    accountData: {
      sam: { mailAccounts: 0, calendarEvents: 42, contacts: 7 },
    },
  });
  const list = dialog.locator("[data-account-data]");
  await list.waitFor();
  assert.deepEqual(
    (await list.locator("li").allTextContents()).map((s) => s.trim()),
    ["Termine im Kalender: 42", "Kontakte: 7"],
  );
  await dialog.getByText("Mit dem Konto wird mitgelöscht:").waitFor();
  assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
  await page.screenshot({ path: `${out}/konto-loeschen-kalender.png` });
  await ctx.close();
}
for (const [width, phone] of [
  [1280, false],
  [390, true],
]) {
  const { ctx, page, dialog } = await openDelete({
    width,
    phone,
    accountData: { sam: { mailAccounts: 0, calendarUnknown: true } },
  });
  const list = dialog.locator("[data-account-data]");
  await list.waitFor();
  const lines = (await list.locator("li").allTextContents()).map((s) =>
    s.trim(),
  );
  assert.equal(lines.length, 1, lines.join(" | "));
  assert.match(
    lines[0],
    /^Termine, Kontakte und Erinnerungen aus den Programmen Kalender und Kontakte/,
  );
  assert.match(lines[0], /Daten-Volume ist nicht eingebunden/);
  assert.ok(!/\d/.test(lines[0]), "no number without the data volume");
  assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
  assert.ok(
    (await page.evaluate(() => document.documentElement.scrollWidth)) <=
      width,
    "no sideways scroll",
  );
  await page.screenshot({
    path: `${out}/konto-loeschen-kalender-ohne-volume-${width}.png`,
  });
  await ctx.close();
}

// A NAS without the route (404): the dialog as before, still able to delete.
{
  const { ctx, page, data, dialog } = await openDelete({ accountData: {} });
  await dialog.getByText("Das Konto, seine Einstellungen").waitFor();
  await page.waitForTimeout(400);
  assert.equal(await dialog.locator("[data-account-data]").count(), 0);
  assert.equal(await dialog.getByRole("status").count(), 0, "no endless check");
  assert.ok(
    data.requests.some(
      ([m, p]) => m === "GET" && p === "/users/sam/account-data",
    ),
    "asked the NAS",
  );
  assert.ok(await dialog.locator(".btn-danger").isEnabled());
  await ctx.close();
}

await browser.close();
const relevant = errors.filter(
  (e) => !/Failed to load resource|net::ERR/.test(e),
);
assert.deepEqual(relevant, [], "no script errors");
console.log(
  "PASS account delete names T-Mail, T-Kalender, Kontakte and Erinnerungen (counts, nothing, no volume, older NAS)",
);

// 1.49 (PLAN 133, docs/KALENDER.md "Teilen zwischen Konten"): sharing a
// calendar, a reminder list and the address book with other accounts, on
// isolated data (test-ui-kalender-fixtures.mjs and
// test-ui-kontakte-fixtures.mjs, with the sharing routes of this file on
// top); nothing reaches a NAS. The clock is fixed at Tuesday, 17 November
// 2026, 12:29 in Berlin.
//
// Checked, light and dark, at 1440×900, 600×800 and on the phone 390×844:
// - Kalender: the own "Privat" says "geteilt"; "Familie" of bea shared
//   with the account says "geteilt von bea · nur ansehen" in words (with
//   the people symbol, never only a colour) and stands in its own group
//   "Mit mir geteilt" on the phone; its event opens without "Bearbeiten";
//   "Teilen …" of an own calendar lists the accounts with "Nicht geteilt",
//   "Ansehen", "Ansehen und bearbeiten" and saves one PUT with exactly the
//   chosen rights; "Teilen beenden …" asks in a plain dialog (no field to
//   type a name) and sends DELETE; the shared one's ⋯ says whose it is and
//   "Aus meiner Ansicht entfernen …" (plain confirm, DELETE of its shares).
// - Erinnerungen: a list shared to view only says so and has no field to
//   add a reminder.
// - Kontakte: "Mit mir geteilt" with the shared book, its list read with
//   ?book=<id>, no "+", the contact without "Bearbeiten"; "Teilen …" of the
//   own book with the iPhone note.
// - No sideways scroll and no cut text (cutTextIn) anywhere, the share
//   notes and the sheet's texts at least 4.5:1, every text in English too.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5279 node scripts/test-ui-teilen-149.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
import {
  calendarState,
  installCalendar,
} from "./test-ui-kalender-fixtures.mjs";
import {
  contactsState,
  installContacts,
} from "./test-ui-kontakte-fixtures.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);

const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5279";
const out = process.env.UI_OUTPUT || "out/validation/teilen-149";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);
const NOW = new Date("2026-11-17T12:29:00+01:00");

const SHARED_CAL = "5e46102b-be52-4a18-a5dc-2d436596eb7e";
const SHARED_LIST = "7b1c4f0e-2d3a-4e5f-9a8b-1c2d3e4f5a6b";
const SHARED_BOOK = "0f9e8d7c-6b5a-4c3d-8e2f-1a0b9c8d7e6f";
const ACCOUNTS = ["bea", "carl", "dora-mit-einem-langen-kontonamen"];

/** Sharing on top of the fixtures: the accounts and the grants per collection. */
async function installSharing(target, s) {
  s.grants = s.grants ?? {
    "calendar/privat": [{ account: "carl", write: false }],
    "tasks/erinnerungen--titanos": [],
    "contacts/kontakte": [],
  };
  await target.route(/\/api\/v1\/calendar\/share-accounts$/, (route) => {
    s.requests.push(["GET", "/calendar/share-accounts", null]);
    return route.fulfill({ json: ACCOUNTS.map((name) => ({ name })) });
  });
  await target.route(
    /\/api\/v1\/(calendar\/calendars|calendar\/tasklists|contacts\/books)\/([^/]+)\/shares$/,
    (route) => {
      const req = route.request();
      const url = new URL(req.url());
      const m = url.pathname.match(
        /\/api\/v1\/(calendar\/calendars|calendar\/tasklists|contacts\/books)\/([^/]+)\/shares$/,
      );
      const kind =
        m[1] === "calendar/tasklists"
          ? "tasks"
          : m[1] === "contacts/books"
            ? "contacts"
            : "calendar";
      const id = decodeURIComponent(m[2]);
      const key = `${kind}/${id}`;
      const method = req.method();
      const body = method === "PUT" ? req.postDataJSON() : null;
      s.requests.push([method, url.pathname.slice("/api/v1".length), body]);
      if (method === "DELETE") {
        s.grants[key] = [];
        return route.fulfill({ status: 204, body: "" });
      }
      if (method === "PUT") s.grants[key] = body.shares;
      return route.fulfill({
        json: { id, kind, shares: s.grants[key] ?? [] },
      });
    },
  );
}

function calendarFixture() {
  const state = calendarState();
  const privat = state.calendars.find((c) => c.id === "privat");
  privat.sharedWith = 1;
  state.calendars.push({
    id: SHARED_CAL,
    name: "Familie",
    color: "#be185d",
    order: 0,
    readOnly: true,
    kind: "shared",
    sharedBy: "bea",
  });
  // An event of the shared calendar today (read only, as titand marks it).
  const any =
    state.events.find((e) => e.calendar === "privat") ?? state.events[0];
  state.events.push({
    ...any,
    id: "geteilt.ics",
    uid: "geteilt",
    calendar: SHARED_CAL,
    title: "Geburtstagsfeier Oma",
    start: "2026-11-17T15:00:00+01:00",
    end: "2026-11-17T17:00:00+01:00",
    allDay: false,
    recurring: false,
    rule: null,
    readOnly: true,
    occurrence: "",
  });
  state.taskLists.push({
    id: SHARED_LIST,
    name: "Einkauf Familie",
    color: "#0f766e",
    order: 2,
    sharedBy: "bea",
    readOnly: true,
  });
  return state;
}

async function open({ width, height, theme, phone, lang = "de" }) {
  const made = await create(
    "user",
    theme,
    width,
    lang,
    phone
      ? {
          nativeShell: true,
          isMobile: true,
          hasTouch: true,
          deviceScaleFactor: 2,
          viewport: { width, height },
          timezoneId: "Europe/Berlin",
        }
      : { viewport: { width, height }, timezoneId: "Europe/Berlin" },
  );
  await made.ctx.clock.setFixedTime(NOW);
  const cal = calendarFixture();
  await installCalendar(made.ctx, cal);
  const con = contactsState();
  con.books = [
    {
      id: "kontakte",
      name: "Kontakte",
      count: con.contacts.length,
      sharedWith: 0,
    },
    {
      id: SHARED_BOOK,
      name: "Kontakte",
      count: 3,
      sharedBy: "bea",
      readOnly: true,
    },
  ];
  await installContacts(made.ctx, con);
  // The shared book: its contacts are the fixture's, read as bea's book.
  await made.ctx.route(
    new RegExp(`/api/v1/contacts/${SHARED_BOOK}/`),
    (route) => {
      const u = route
        .request()
        .url()
        .replace(`/contacts/${SHARED_BOOK}/`, "/contacts/kontakte/");
      con.requests.push([
        "GET",
        new URL(route.request().url()).pathname.slice(7),
        null,
      ]);
      return route.fallback({ url: u });
    },
  );
  const s = { requests: [] };
  await installSharing(made.ctx, s);
  return { ...made, cal, con, s };
}

async function sound(target, name) {
  const overflow = await target.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );
  assert.ok(overflow <= 0, `${name}: scrolls sideways by ${overflow}px`);
  assert.deepEqual(await target.evaluate(cutTextIn), [], `${name}: cut text`);
}
const shot = (page, name) =>
  page.screenshot({ path: `${out}/${name}.png`, animations: "disabled" });
async function until(fn, what, ms = 8000) {
  const end = Date.now() + ms;
  while (!(await fn())) {
    if (Date.now() > end) throw new Error(`timed out: ${what}`);
    await new Promise((r) => setTimeout(r, 100));
  }
}
const sent = (s, method, re) =>
  s.requests.filter(([m, p]) => m === method && re.test(p));
/** The contrast of an element's text on the first painted background behind it. */
const contrast = (page, selector) =>
  page
    .locator(selector)
    .first()
    .evaluate((el) => {
      const rgb = (c) => (c.match(/[\d.]+/g) ?? []).slice(0, 4).map(Number);
      const lum = ([r, g, b]) => {
        const f = (v) =>
          (v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
        return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
      };
      const fg = rgb(getComputedStyle(el).color);
      let bg = null;
      for (let n = el; n && !bg; n = n.parentElement) {
        const c = rgb(getComputedStyle(n).backgroundColor);
        if (c.length >= 3 && (c.length < 4 || c[3] > 0.5)) bg = c;
      }
      if (!bg)
        bg =
          matchMedia("(prefers-color-scheme: dark)").matches ||
          getComputedStyle(document.documentElement).colorScheme.includes(
            "dark",
          )
            ? [0, 0, 0]
            : [255, 255, 255];
      const [a, b] = [lum(fg), lum(bg)].sort((x, y) => y - x);
      return (a + 0.05) / (b + 0.05);
    });
const dialog = (page) => page.locator("dialog[open]").last();

try {
  const sizes = [
    [1440, 900, false],
    [600, 800, false],
    [390, 844, true],
  ];
  for (const theme of ["hell", "graphit"]) {
    for (const [width, height, phone] of sizes) {
      const name = `${phone ? "handy" : width + "x" + height}-${theme}`;
      const compact = phone || width < 620;
      const { page, ctx, cal, con, s } = await open({
        width,
        height,
        theme,
        phone,
      });

      // ---- Kalender: the side list ----
      await page.goto(base + "/calendar");
      await page.locator("[data-pim-ready]").waitFor();
      if (compact)
        await page
          .locator('.pills.bottom button[aria-label="Kalender"]')
          .click();
      const sharedRow = page
        .locator(`.calrow[data-calendar="${SHARED_CAL}"]`)
        .first();
      await sharedRow.waitFor();
      const note = sharedRow.locator(".share-note");
      assert.match(
        await note.innerText(),
        /geteilt von bea · nur ansehen/,
        `${name}: shared note`,
      );
      assert.equal(
        await note.locator("svg").count(),
        1,
        `${name}: people symbol`,
      );
      assert.match(
        await page
          .locator('.calrow[data-calendar="privat"] .share-note')
          .first()
          .innerText(),
        /geteilt/,
        `${name}: own calendar marked`,
      );
      assert.ok(
        (await contrast(
          page,
          `.calrow[data-calendar="${SHARED_CAL}"] .share-note`,
        )) >= 4.5,
        `${name}: contrast of the note`,
      );
      if (phone)
        assert.match(
          await page.locator(".cals.phone").innerText(),
          /MIT MIR GETEILT[\s\S]*Familie/i,
          `${name}: group of shared calendars`,
        );
      await sound(page, `${name} calendars`);
      await shot(page, `kalender-liste-${name}`);

      // The shared one: whose it is, what the account may do, remove from view.
      await sharedRow.locator("button.ib").click();
      const info = dialog(page);
      await info.locator("[data-shared-dialog]").waitFor();
      const text = await info.innerText();
      assert.match(text, /Geteilt von bea/);
      assert.match(text, /ansehen, aber nicht ändern/);
      assert.match(text, /Name, Farbe, Löschen und Teilen ändert nur bea/);
      assert.equal(
        await info.locator('input[type="text"], input:not([type])').count(),
        0,
        `${name}: no name field for a shared one`,
      );
      await sound(page, `${name} shared dialog`);
      await shot(page, `kalender-geteilt-${name}`);
      await info.locator("[data-leave]").click();
      const leave = dialog(page);
      await leave.locator("[data-leave-confirm]").waitFor();
      assert.match(await leave.innerText(), /Bei bea wird nichts gelöscht/);
      assert.equal(
        await leave.locator("input").count(),
        0,
        `${name}: plain confirm`,
      );
      await sound(page, `${name} leave confirm`);
      await leave.locator("[data-leave-confirm]").click();
      await until(
        () =>
          sent(
            s,
            "DELETE",
            new RegExp(`/calendar/calendars/${SHARED_CAL}/shares$`),
          ).length === 1,
        "leave sent",
      );

      // "Teilen …" of an own calendar.
      await page.goto(base + "/calendar");
      await page.locator("[data-pim-ready]").waitFor();
      if (compact)
        await page
          .locator('.pills.bottom button[aria-label="Kalender"]')
          .click();
      await page
        .locator('.calrow[data-calendar="privat"] button.ib')
        .first()
        .click();
      const edit = dialog(page);
      await edit.locator("[data-calendar-share]").waitFor();
      assert.match(
        await edit
          .locator("[data-calendar-share] [data-share-status]")
          .innerText(),
        /Geteilt mit 1 Konto/,
      );
      await edit.locator("[data-share-open]").click();
      const sheet = dialog(page);
      await sheet
        .locator("[data-share-sheet] [data-share-account]")
        .first()
        .waitFor();
      const rows = sheet.locator("[data-share-account]");
      assert.equal(
        await rows.count(),
        ACCOUNTS.length,
        `${name}: every other account`,
      );
      const choices = await rows.first().locator("option").allInnerTexts();
      assert.deepEqual(choices, [
        "Nicht geteilt",
        "Ansehen",
        "Ansehen und bearbeiten",
      ]);
      assert.equal(
        await sheet.locator('[data-share-account="carl"] select').inputValue(),
        "read",
        `${name}: carl views`,
      );
      assert.match(
        await sheet.locator("[data-share-status]").innerText(),
        /Geteilt mit 1 Konto/,
      );
      for (const sel of [
        "[data-share-sheet] .note",
        "[data-share-sheet] .gh",
        "[data-share-sheet] .lead",
      ])
        assert.ok(
          (await contrast(page, sel)) >= 4.5,
          `${name}: contrast of ${sel}`,
        );
      await sound(page, `${name} share sheet`);
      await shot(page, `kalender-teilen-${name}`);
      await sheet
        .locator('[data-share-account="bea"] select')
        .selectOption("write");
      await sheet.locator("[data-share-save]").click();
      await until(
        () =>
          sent(s, "PUT", /\/calendar\/calendars\/privat\/shares$/).length === 1,
        "share saved",
      );
      assert.deepEqual(
        sent(s, "PUT", /\/calendar\/calendars\/privat\/shares$/)[0][2],
        {
          shares: [
            { account: "bea", write: true },
            { account: "carl", write: false },
          ],
        },
      );
      await sheet.locator(".saved").waitFor();
      assert.match(
        await sheet.locator("[data-share-status]").innerText(),
        /Geteilt mit 2 Konten/,
      );
      // End it: a plain question, then DELETE.
      await sheet.locator("[data-share-end]").click();
      const end = dialog(page);
      await end.locator("[data-share-end-confirm]").waitFor();
      assert.match(await end.innerText(), /Teilen von „Privat“ beenden\?/);
      assert.equal(
        await end.locator("input").count(),
        0,
        `${name}: no typing to end`,
      );
      await sound(page, `${name} end confirm`);
      await end.locator("[data-share-end-confirm]").click();
      await until(
        () =>
          sent(s, "DELETE", /\/calendar\/calendars\/privat\/shares$/).length ===
          1,
        "end sent",
      );
      await page.keyboard.press("Escape");

      // The shared calendar's event: no "Bearbeiten".
      if (!compact) {
        await page.goto(base + "/calendar?view=day&date=2026-11-17");
        await page.locator("[data-pim-ready]").waitFor();
        const ev = page
          .locator(".ev, .blk", { hasText: "Geburtstagsfeier Oma" })
          .first();
        await ev.waitFor();
        await ev.click();
        const detail = page.locator("[data-event-detail]").first();
        await detail.waitFor();
        assert.equal(
          await detail.getByRole("button", { name: /^Bearbeiten$/ }).count(),
          0,
          `${name}: a read-only event has no Bearbeiten`,
        );
        await page.keyboard.press("Escape");
      }

      // ---- Erinnerungen: a list shared to view only ----
      if (!compact) {
        await page.goto(base + "/calendar");
        await page.locator("[data-pim-ready]").waitFor();
        const side = page.locator("[data-tasks]");
        if (await side.count()) {
          const list = side.locator(`[data-tasklist="${SHARED_LIST}"]`);
          await list.waitFor();
          assert.match(await list.innerText(), /geteilt von bea · nur ansehen/);
          await list.locator("button.pick").click();
          await side.locator("[data-list-view-only]").waitFor();
          assert.equal(
            await side.locator(".add input").count(),
            0,
            `${name}: no adding in a list to view`,
          );
          await sound(page, `${name} reminders`);
          await shot(page, `erinnerungen-geteilt-${name}`);
          // The list's own "Teilen …".
          await side
            .locator('[data-tasklist="erinnerungen--titanos"] button.ib')
            .click();
          await dialog(page).locator("[data-share-open]").click();
          await dialog(page)
            .locator('[data-share-sheet="tasks"] [data-share-account]')
            .first()
            .waitFor();
          assert.match(await dialog(page).innerText(), /App Erinnerungen/);
          await sound(page, `${name} reminders share sheet`);
          await page.keyboard.press("Escape");
        }
      }

      // ---- Kontakte ----
      await page.goto(base + (compact ? "/contacts?side=1" : "/contacts"));
      await page.locator("[data-contact-side]").waitFor();
      const shared = page.locator(`[data-shared-book="${SHARED_BOOK}"]`);
      await shared.waitFor();
      assert.match(
        await page.locator("[data-contact-side]").innerText(),
        /MIT MIR GETEILT[\s\S]*geteilt von bea · nur ansehen/i,
        `${name}: shared book in the side bar`,
      );
      await sound(page, `${name} contacts side`);
      await shot(page, `kontakte-seitenleiste-${name}`);
      await shared.click();
      await until(
        () =>
          con.requests.some(
            ([m, p]) => m === "GET" && p.includes(`book=${SHARED_BOOK}`),
          ),
        "list of the shared book",
      );
      const row = page.locator(".letter-block [data-contact]").first();
      await row.waitFor();
      assert.equal(
        await page.locator("[data-new-contact]").count(),
        0,
        `${name}: no + in a book to view`,
      );
      assert.match(
        await page.locator("#con-list-head").innerText(),
        /Kontakte \(bea\)/,
        `${name}: the list names the shared book`,
      );
      await sound(page, `${name} shared book`);
      await shot(page, `kontakte-geteilt-${name}`);
      await row.click();
      await page.locator("[data-contact-detail]").first().waitFor();
      await page.waitForTimeout(300);
      assert.equal(
        await page.locator("[data-contact-edit]").count(),
        0,
        `${name}: no Bearbeiten`,
      );
      assert.ok(
        con.requests.some(
          ([m, p]) => m === "GET" && p.includes(`/contacts/${SHARED_BOOK}/`),
        ),
        `${name}: the contact read through the shared book`,
      );
      await sound(page, `${name} shared contact`);
      await shot(page, `kontakte-geteilt-kontakt-${name}`);
      // "Teilen …" of the own book, with the iPhone note.
      await page.goto(base + (compact ? "/contacts?side=1" : "/contacts"));
      await page.locator('[data-share-book="kontakte"]').click();
      const csheet = dialog(page);
      await csheet
        .locator('[data-share-sheet="contacts"] [data-share-account]')
        .first()
        .waitFor();
      assert.match(await csheet.innerText(), /nur das erste Adressbuch/);
      await sound(page, `${name} contacts share sheet`);
      await shot(page, `kontakte-teilen-${name}`);
      await ctx.close();
    }
  }

  // ---- English ----
  {
    const { page, ctx } = await open({
      width: 1440,
      height: 900,
      theme: "hell",
      phone: false,
      lang: "en",
    });
    await page.goto(base + "/calendar");
    await page.locator("[data-pim-ready]").waitFor();
    const note = page
      .locator(`.calrow[data-calendar="${SHARED_CAL}"] .share-note`)
      .first();
    await note.waitFor();
    assert.match(await note.innerText(), /shared by bea · view only/);
    await page
      .locator('.calrow[data-calendar="privat"] button.ib')
      .first()
      .click();
    await dialog(page).locator("[data-share-open]").click();
    const sheet = dialog(page);
    await sheet.locator("[data-share-account]").first().waitFor();
    assert.deepEqual(
      await sheet
        .locator("[data-share-account] option")
        .first()
        .evaluate((o) => [...o.parentElement.options].map((x) => x.text)),
      ["Not shared", "View", "View and edit"],
    );
    assert.match(await sheet.innerText(), /Choose accounts of this TitanOS/);
    await sound(page, "english share sheet");
    await ctx.close();
  }
  assert.deepEqual(errors, [], "page errors");
  console.log("test-ui-teilen-149: ok");
} finally {
  await browser.close();
}

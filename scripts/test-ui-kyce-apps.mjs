// 1.95: the Kyce field in Mail, Kalender, Kontakte and Notizen and the new
// pages of Kyce's settings (Überwachung und Berichte, Handbuch) –
// docs/KYCE.md "Kyce in den Programmen". Isolated API data only: the
// programs' own fixtures plus Kyce's routes answered here; no request
// reaches a NAS or a model. At 1440 and 390 px: no horizontal scrolling, no
// cut text, no "undefined", no "Sie"; a task runs and its answer shows in
// the field, a suggested reply opens in the mail editor, an event from a
// text opens in the event editor, a stopped Kyce says why.
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
import { installMail, mailState } from "./test-ui-mail-fixtures.mjs";
import {
  installCalendar,
  calendarState,
} from "./test-ui-kalender-fixtures.mjs";
import { notesFake } from "./test-ui-notes-fixture.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5193";
const out = process.env.UI_OUTPUT || "out/validation/kyce-apps-ui";
await mkdir(out, { recursive: true });
const errors = [],
  create = fixtureFactory(browser, errors);
// The mail's own frame has no same origin; the test's init scripts fail
// there (test-ui-mail.mjs) – no error of the page.
const SANDBOXED =
  /document is sandboxed and lacks the 'allow-same-origin' flag/;

const longWord = "Donaudampfschifffahrtsgesellschaftskapitänsmütze".repeat(2);
// The tasks titand offers (backend/internal/kyce/helpers.go), as
// GET /kyce/helpers returns them for an account that may only read.
const H = (id, kinds, extra = {}) => ({ id, kinds, mode: "read", ...extra });
const HELPERS = {
  mail: [
    H("mail.summary", ["mail", "mail.pdf"], { needs: "item" }),
    H("mail.reply", ["mail"], {
      needs: "item",
      text: "hint",
      block: "antwort",
    }),
    H("mail.translate", ["mail", "mail.pdf"], { needs: "item" }),
    H("mail.event", ["mail"], { needs: "item", block: "termin" }),
    H("mail.task", ["mail"], {
      needs: "item",
      write: "reminders",
      mode: "answer",
    }),
    H("mail.contact", ["mail"], {
      needs: "item",
      write: "contacts",
      mode: "answer",
    }),
    H("mail.digest", ["mail.folder"], { needs: "item" }),
    H("mail.ask", ["", "mail", "mail.pdf", "mail.folder"], {
      needs: "text",
      text: "question",
    }),
  ],
  calendar: [
    H("calendar.day", [""]),
    H("calendar.week", [""]),
    H("calendar.free", [""], { text: "hint" }),
    H("calendar.prepare", ["calendar"], { needs: "item" }),
    H("calendar.fromText", [""], {
      needs: "text",
      text: "data",
      block: "termin",
    }),
    H("reminders.fromText", [""], {
      needs: "text",
      text: "data",
      write: "reminders",
      mode: "answer",
    }),
    H("calendar.ask", ["", "calendar", "reminders"], {
      needs: "text",
      text: "question",
    }),
  ],
  contacts: [
    H("contacts.about", ["contacts"], { needs: "item" }),
    H("contacts.duplicates", [""]),
    H("contacts.fromText", [""], {
      needs: "text",
      text: "data",
      write: "contacts",
      mode: "answer",
    }),
    H("contacts.ask", ["", "contacts"], { needs: "text", text: "question" }),
  ],
  notes: [
    H("notes.summary", ["note"], { needs: "item" }),
    H("notes.checklist", ["note"], {
      needs: "item",
      write: "notes",
      mode: "answer",
    }),
    H("notes.continue", ["note"], {
      needs: "item",
      text: "hint",
      write: "notes",
      mode: "answer",
    }),
    H("notes.correct", ["note"], {
      needs: "item",
      write: "notes",
      mode: "answer",
    }),
    H("notes.translate", ["note"], { needs: "item" }),
    H("notes.ask", ["", "note"], { needs: "text", text: "question" }),
  ],
};
const ANSWERS = {
  "mail.reply":
    "Ein kurzer Vorschlag:\n\n```antwort\nHallo Anna,\n\ndanke für deine Mail – das passt mir gut. " +
    longWord +
    "\n\nViele Grüße\nAlex\n```",
  "calendar.fromText":
    'Daraus wird dieser Termin:\n\n```termin\n{"title":"Lieferung Sofa","date":"2026-11-20","time":"10:00","end":"12:00","location":"Zuhause"}\n```',
  "notes.summary":
    "- Koffer packen\n- Unterkunft buchen: https://example.org/" +
    "ein-langer-pfad/".repeat(10),
  "contacts.duplicates": "Ich habe keine doppelten Kontakte gefunden.",
};
const PRESETS = [
  {
    id: "outlook-day",
    kind: "outlook",
    areas: ["calendar", "reminders", "mail"],
    when: "daily 07:00",
    whens: ["daily 07:00", "weekdays 07:00", "daily 06:30"],
    params: [{ id: "place", max: 80 }],
    quiet: false,
    available: true,
  },
  {
    id: "review-week",
    kind: "review",
    areas: ["calendar", "mail"],
    when: "weekly so 18:00",
    whens: ["weekly so 18:00", "weekly fr 17:00"],
    params: [],
    quiet: false,
    available: true,
  },
  {
    id: "mail-digest",
    kind: "outlook",
    areas: ["mail"],
    when: "daily 08:00",
    whens: ["daily 08:00", "weekdays 08:00"],
    params: [],
    quiet: false,
    available: true,
  },
  {
    id: "watch-sender",
    kind: "watch",
    areas: ["mail"],
    when: "every 1h",
    whens: ["every 1h", "every 3h", "every 30m"],
    params: [{ id: "sender", required: true, max: 200 }],
    quiet: true,
    available: true,
  },
  {
    id: "watch-reply",
    kind: "watch",
    areas: ["mail"],
    when: "in 3d",
    whens: ["in 1d", "in 3d", "in 7d"],
    params: [
      { id: "subject", required: true, max: 200 },
      { id: "sender", max: 200 },
      { id: "messageId", max: 300 },
    ],
    quiet: false,
    available: true,
  },
  {
    id: "watch-folder",
    kind: "watch",
    areas: ["files"],
    when: "every 3h",
    whens: ["every 1h", "every 3h", "daily 08:00"],
    params: [
      { id: "root", required: true, max: 200 },
      { id: "path", max: 400 },
    ],
    quiet: true,
    available: false,
    missing: "files",
  },
];

/** Kyce's routes: after the programs' fixtures, so these answer first. */
async function installKyce(ctx, { blocked = "" } = {}) {
  const seen = { posts: [], reads: {} };
  await ctx.route("**/api/v1/services/state", (r) =>
    r.fulfill({
      json: {
        kyce: !blocked,
        kyceApp: true,
        mail: true,
        notes: true,
        docker: true,
      },
    }),
  );
  await ctx.route("**/api/v1/kyce/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname.slice(7),
      method = req.method();
    const json = (value, status = 200) =>
      route.fulfill({ status, json: value });
    if (path === "/kyce/helpers") {
      const from = url.searchParams.get("from");
      return json({ from, blocked, read: true, helpers: HELPERS[from] ?? [] });
    }
    if (path.startsWith("/kyce/helpers/") && method === "POST") {
      const id = decodeURIComponent(path.split("/")[3]);
      seen.posts.push([id, req.postDataJSON()]);
      return json({ chat: "c-" + id, run: "r-" + id, message: "a-" + id }, 202);
    }
    if (path.startsWith("/kyce/chats/c-") && method === "GET") {
      const chat = decodeURIComponent(path.split("/")[3]);
      const id = chat.slice(2);
      const n = (seen.reads[chat] = (seen.reads[chat] ?? 0) + 1);
      const user = { id: "u-" + id, role: "user", content: "(Auftrag)" };
      if (n < 2)
        return json({
          id: chat,
          messages: [
            user,
            { id: "a-" + id, role: "assistant", status: "running" },
          ],
          live: {
            run: "r-" + id,
            chat,
            content: "",
            steps: [{ name: "mail_read", state: "running" }],
          },
        });
      return json({
        id: chat,
        messages: [
          user,
          {
            id: "a-" + id,
            role: "assistant",
            status: "done",
            content: ANSWERS[id] ?? "Erledigt.",
          },
        ],
      });
    }
    if (path === "/kyce/presets" && method === "GET")
      return json({
        presets: PRESETS,
        zone: "Europe/Berlin",
        quiet: "Nichts zu melden.",
      });
    if (path.startsWith("/kyce/presets/") && method === "POST") {
      const id = path.split("/")[3];
      seen.posts.push(["preset:" + id, req.postDataJSON()]);
      return json(
        {
          id: "s9",
          title: "Mail von anna@example.org",
          when: "every 1h",
          next: "2026-11-17T11:00:00Z",
        },
        201,
      );
    }
    if (path === "/kyce/state")
      return json({
        stopped: false,
        adminStopped: false,
        ready: true,
        models: {
          text: { name: "qwen3:14b", context: 32768 },
          image: { name: "" },
        },
        limits: {
          memory: 4000,
          user: 2000,
          skillChars: 20000,
          schedules: 30,
          question: 32768,
          title: 120,
        },
      });
    if (path === "/kyce/events")
      return route.fulfill({
        status: 200,
        headers: { "Content-Type": "text/event-stream" },
        body: 'event: ready\ndata: {"running":[]}\n\n',
      });
    if (path === "/kyce/chats") return json({ chats: [] });
    return json({});
  });
  return seen;
}

async function sane(page, where) {
  const report = await page.evaluate(() => ({
    page: document.documentElement.scrollWidth - innerWidth,
    // Kyce's own words only: the programs' fixtures carry real-looking
    // mails ("Ihr Kontoauszug").
    text: [
      ...document.querySelectorAll(
        "[data-kyce-field], [data-kyce-manual], main .sgroup, [data-kyce-reply]",
      ),
    ]
      .map((el) => el.innerText)
      .join("\n"),
    wide: [
      ...document.querySelectorAll(
        "[data-kyce-field] *, [data-kyce-manual] *, .sgroup *",
      ),
    ]
      .filter((el) => {
        const cs = getComputedStyle(el);
        if (cs.display === "none" || ["auto", "scroll"].includes(cs.overflowX))
          return false;
        if (el.closest("pre, table, .sr-only, textarea, select")) return false;
        return el.clientWidth > 1 && el.scrollWidth > el.clientWidth + 2;
      })
      .slice(0, 5)
      .map(
        (el) =>
          el.tagName.toLowerCase() +
          "." +
          String(el.className).split(" ")[0] +
          " " +
          el.scrollWidth +
          ">" +
          el.clientWidth,
      ),
  }));
  assert.ok(report.page <= 1, `${where}: horizontal scroll ${report.page}`);
  assert.deepEqual(report.wide, [], `${where}: overflowing elements`);
  assert.ok(
    !/\bundefined\b|NaN|Invalid Date/.test(report.text),
    `${where}: undefined in text`,
  );
  assert.ok(!/\b(Sie|Ihnen|Ihre?)\b/.test(report.text), `${where}: "Sie"`);
  assert.ok(
    !/kyceapp\.|kyce\.settings\./.test(report.text),
    `${where}: raw i18n key`,
  );
  const cut = await page.evaluate(cutTextIn);
  assert.deepEqual(cut, [], `${where}: cut text`);
}
const shots = [];
async function shot(page, name) {
  await page.waitForTimeout(250);
  const file = `${out}/${name}.png`;
  await page.screenshot({ path: file, animations: "disabled" });
  shots.push(file);
}
const field = (page) => page.locator("[data-kyce-field]").last();
/** Opens the Kyce field: the side's foot, or on the phone the program's menu. */
async function openField(page) {
  const toggle = page.locator(
    ".agent-toggle:visible, button[aria-label='Kyce']:visible, [data-agent-open]:visible",
  );
  const deadline = Date.now() + 15000;
  while (Date.now() < deadline) {
    if (await toggle.count()) return toggle.first().click();
    const more = page.locator("button[aria-haspopup]:visible");
    for (let i = 0; i < (await more.count()); i++) {
      await more.nth(i).click();
      const item = page
        .getByRole("menuitemcheckbox", { name: "Kyce" })
        .or(page.getByRole("menuitem", { name: "Kyce" }));
      if (await item.count()) return item.first().click();
      await page.keyboard.press("Escape");
    }
    await page.waitForTimeout(300);
  }
  await shot(page, "debug-open-field");
  throw new Error("no way to open the Kyce field");
}

async function context(width, phone) {
  return create(
    "user",
    "hell",
    width,
    "de",
    phone
      ? {
          isMobile: true,
          hasTouch: true,
          deviceScaleFactor: 2,
          viewport: { width, height: 844 },
        }
      : { viewport: { width, height: 900 } },
  );
}

for (const [size, width, phone] of [
  ["desktop", 1440, false],
  ["phone", 390, true],
]) {
  // ---- Mail: the tasks of a message, a reply into the editor ----
  {
    if (process.env.UI_DEBUG) console.log(size, "Mail: the tasks");
  }
  {
    const f = await context(width, phone);
    const state = mailState();
    await installMail(f.ctx, state);
    const seen = await installKyce(f.ctx);
    const { page } = f;
    await page.goto(base + "/mail?a=acc-privat&f=INBOX&m=999");
    await openField(page);
    const k = field(page);
    await k.getByRole("button", { name: "Zusammenfassen" }).waitFor();
    assert.ok(
      await k
        .getByRole("button", { name: /Absender als Kontakt.*zeigt nur/ })
        .isVisible(),
    );
    await sane(page, `${size} mail tasks`);
    await shot(page, `${size}-mail-tasks`);
    await k.getByLabel("Frage an Kyce").fill("kurz und freundlich");
    await k.getByRole("button", { name: "Antwort vorschlagen" }).click();
    await k
      .getByRole("button", { name: "Als Antwort öffnen" })
      .waitFor({ timeout: 8000 });
    const [id, body] = seen.posts.at(-1);
    assert.equal(id, "mail.reply");
    assert.equal(body.text, "kurz und freundlich");
    assert.equal(body.items[0].kind, "mail");
    await sane(page, `${size} mail answer`);
    await shot(page, `${size}-mail-answer`);
    await k.getByRole("button", { name: "Als Antwort öffnen" }).click();
    await page.waitForURL((u) => u.pathname === "/mail/compose", {
      timeout: 8000,
    });
    await page.locator("[data-kyce-reply]").waitFor({ timeout: 8000 });
    const text = await page.locator("textarea").first().inputValue();
    assert.ok(
      text.startsWith("Hallo Anna,"),
      `${size}: reply not in the editor: ${text.slice(0, 40)}`,
    );
    await sane(page, `${size} compose`);
    await shot(page, `${size}-mail-compose`);
    // Watching the sender makes the preset schedule.
    await page.goto(base + "/mail?a=acc-privat&f=INBOX&m=999");
    await openField(page);
    await field(page).locator("summary", { hasText: "Beobachten" }).click();
    await field(page)
      .getByRole("button", { name: "Mails dieses Absenders melden" })
      .click();
    await field(page)
      .getByText("Angelegt: „Mail von anna@example.org“.")
      .waitFor();
    assert.equal(seen.posts.at(-1)[0], "preset:watch-sender");
    assert.ok(seen.posts.at(-1)[1].params.sender.includes("@"));
    await sane(page, `${size} mail watch`);
    await shot(page, `${size}-mail-watch`);
    await f.ctx.close();
  }
  // ---- Calendar: an event from a pasted text ----
  {
    if (process.env.UI_DEBUG) console.log(size, "Calendar: an event");
  }
  {
    const f = await context(width, phone);
    await f.ctx.clock.setFixedTime("2026-11-17T09:00:00Z");
    await installCalendar(f.ctx, calendarState());
    const seen = await installKyce(f.ctx);
    const { page } = f;
    await page.goto(base + "/calendar");
    await openField(page);
    const k = field(page);
    await k.getByRole("button", { name: "Meine Woche" }).waitFor();
    await k
      .getByLabel("Frage an Kyce")
      .fill("Das Sofa kommt am Freitag zwischen 10 und 12 Uhr.");
    await k.getByRole("button", { name: "Termin aus dem Text" }).click();
    await k
      .getByRole("button", { name: "Im Kalender öffnen" })
      .waitFor({ timeout: 8000 });
    assert.equal(seen.posts.at(-1)[0], "calendar.fromText");
    // The event in words, not the JSON block.
    assert.ok(
      (await k.locator("[data-kyce-event]").innerText()).includes(
        "Lieferung Sofa",
      ),
    );
    assert.ok(
      !(await k.innerText()).includes('"title"'),
      "raw event block shown",
    );
    await sane(page, `${size} calendar answer`);
    await shot(page, `${size}-calendar-answer`);
    await k.getByRole("button", { name: "Im Kalender öffnen" }).click();
    await page.waitForURL((u) => u.pathname === "/calendar/event", {
      timeout: 8000,
    });
    const u = new URL(page.url());
    assert.equal(u.searchParams.get("title"), "Lieferung Sofa");
    assert.equal(u.searchParams.get("date"), "2026-11-20");
    await f.ctx.close();
  }
  // ---- Notes: summarize a note ----
  {
    if (process.env.UI_DEBUG) console.log(size, "Notes: summarize");
  }
  {
    const f = await context(width, phone);
    const fake = notesFake();
    await f.ctx.route("**/api/v1/notes**", fake.handle);
    await installKyce(f.ctx);
    const { page } = f;
    fake.st.notes.push({
      id: "aaaabbbb00000009",
      title: "Reise " + longWord,
      created: "2026-11-28T10:00:00Z",
      updated: "2026-11-28T10:00:00Z",
      rev: 1,
      size: 60,
      attachments: [],
      text: "# Reise " + longWord + "\n- Koffer\n- Unterkunft\n",
    });
    await page.goto(base + "/notizen");
    await page
      .locator('[data-note="Reise ' + longWord + '"]:visible')
      .first()
      .click({ timeout: 15000 });
    await openField(page);
    const k = field(page);
    await k.getByRole("button", { name: "Zusammenfassen" }).click();
    await k.getByText("Koffer packen").waitFor({ timeout: 8000 });
    await sane(page, `${size} notes answer`);
    await shot(page, `${size}-notes-answer`);
    await f.ctx.close();
  }
  // ---- Kyce stopped: the field says why, no task ----
  {
    if (process.env.UI_DEBUG) console.log(size, "Kyce stopped:");
  }
  {
    const f = await context(width, phone);
    await installMail(f.ctx, mailState());
    await installKyce(f.ctx, { blocked: "stopped" });
    const { page } = f;
    await page.goto(base + "/mail?a=acc-privat&f=INBOX&m=999");
    await openField(page);
    await field(page).locator("[data-kyce-blocked]").waitFor();
    assert.equal(await field(page).locator("[data-helper]").count(), 0);
    await sane(page, `${size} stopped`);
    await shot(page, `${size}-mail-stopped`);
    await f.ctx.close();
  }
  // ---- Kyce's settings: Überwachung und Berichte, Handbuch ----
  {
    if (process.env.UI_DEBUG) console.log(size, "Kyce's settings:");
  }
  {
    const f = await context(width, phone);
    const seen = await installKyce(f.ctx);
    const { page } = f;
    await page.goto(base + "/kyce?settings=home");
    await page.getByText("Überwachung und Berichte").first().waitFor();
    await page.goto(base + "/kyce?settings=presets");
    await page.locator('[data-preset="watch-sender"]').waitFor();
    assert.equal(
      await page
        .locator('[data-preset="watch-sender"] select')
        .evaluate((el) => el.selectedOptions[0]?.textContent),
      "Stündlich",
    );
    await sane(page, `${size} presets`);
    await shot(page, `${size}-settings-presets`);
    const row = page.locator('[data-preset="watch-sender"]');
    await row.locator("input").fill("anna@example.org");
    await row.getByRole("button", { name: "Anlegen" }).click();
    await row
      .getByText(/Angelegt: „Mail von anna@example.org“, Stündlich\./)
      .waitFor();
    assert.deepEqual(seen.posts.at(-1), [
      "preset:watch-sender",
      { when: "every 1h", params: { sender: "anna@example.org" } },
    ]);
    // Not allowed: said, no form.
    assert.equal(
      await page.locator('[data-preset="watch-folder"] form').count(),
      0,
    );
    await page.goto(base + "/kyce?settings=manual");
    await page.locator("[data-kyce-manual]").waitFor();
    for (const heading of [
      "Rechte",
      "Projekte und Zeitpläne",
      "Kyce in Mail, Kalender, Kontakten und Notizen",
    ])
      assert.ok(
        await page.getByRole("heading", { name: heading }).isVisible(),
        `manual: ${heading}`,
      );
    await sane(page, `${size} manual`);
    await shot(page, `${size}-settings-manual`);
    await f.ctx.close();
  }
}
await browser.close();
const pageErrors = errors.filter((e) => !SANDBOXED.test(e));
assert.deepEqual(pageErrors, [], "page errors");
console.log(`ok: ${shots.length} screenshots in ${out}`);

// 1.94: the window of the built-in Kyce (/kyce, docs/KYCE.md "Oberfläche").
// Isolated API data only: every request is answered here, the live stream
// included; no request reaches a NAS or a model. Checks at 1440, 900 and
// 390 px in a light and a dark theme: no horizontal scrolling, no cut text,
// no "undefined"/"NaN"/"Invalid Date", no "Sie", each level with its way
// back, Enter sends with the focus kept, the streamed answer and the
// approval card appear, no chat twice in the list.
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
const base = process.env.UI_URL || "http://127.0.0.1:5193";
const out = process.env.UI_OUTPUT || "out/validation/kyce-ui";
await mkdir(out, { recursive: true });
const errors = [],
  create = fixtureFactory(browser, errors);

const day = (d, h = 10) =>
  `2026-12-${String(d).padStart(2, "0")}T${String(h).padStart(2, "0")}:15:00Z`;
const longUrl =
  "https://example.org/" + "ein-sehr-langer-pfad/".repeat(12) + "ende";
const longWord = "Donaudampfschifffahrtsgesellschaftskapitänsmütze".repeat(3);
const chats = [
  { id: "c1", title: "Wetter", updated: day(9, 9), pinned: true, messages: 4 },
  { id: "c2", title: "Wetter", updated: day(7, 18), messages: 2 },
  { id: "c2", title: "Wetter", updated: day(7, 18), messages: 2 }, // twice from titand
  { id: "clive", title: "Mail an Anna", updated: day(9, 10), running: true },
  { id: "c3", title: "Lange Frage " + longWord, updated: day(5) },
  {
    id: "c4",
    title: "Morgenbericht",
    kind: "scheduled",
    updated: day(9, 7),
    schedule: "s1",
  },
  { id: "c5" }, // no title, no dates
  // Enough chats that the list is longer than the window.
  ...Array.from({ length: 25 }, (_, i) => ({
    id: "old" + i,
    title: "Älterer Chat " + (i + 1),
    updated: day(1 + (i % 4), 8 + (i % 9)),
  })),
];
const answer = [
  "Hier ist die Übersicht. Mehr unter " + longUrl,
  "",
  "| Datei | Ordner | Größe | Geändert | Anmerkung |",
  "|---|---|---|---|---|",
  "| Stromrechnung-2026-11.pdf | /Dokumente/Rechnungen/Strom/2026 | 182 KB | 01.12.2026 | " +
    longWord +
    " |",
  "",
  "```sh",
  "find /mnt/Data/Dokumente -iname '*strom*' -newer /mnt/Data/Dokumente/" +
    "x".repeat(120),
  "```",
  "",
  "**Wichtig:** `" + "a".repeat(90) + "`",
].join("\n");
const chatDetail = {
  c1: {
    id: "c1",
    title: "Wetter",
    pinned: true,
    updated: day(9, 9),
    messages: [
      {
        id: "m1",
        role: "user",
        time: day(9, 9),
        content: "Wo ist meine Stromrechnung? " + longUrl,
      },
      {
        id: "m2",
        role: "tool",
        run: "r0",
        tool: {
          name: "files_search",
          state: "done",
          args: { query: "Strom", root: "Data" },
          summary: "3 Dateien gefunden",
          result: '{"path":"' + longUrl + '"}',
        },
      },
      { id: "m3", role: "tool", run: "r0", tool: { name: "mail_send" } },
      {
        id: "m4",
        role: "assistant",
        run: "r0",
        time: day(9, 9),
        content: answer,
      },
      { id: "m5", role: "user", content: "Und das Wasser?" },
      {
        id: "m6",
        role: "assistant",
        status: "failed",
        error: "Das Modell antwortet nicht.",
      },
    ],
  },
  clive: {
    id: "clive",
    title: "Mail an Anna",
    running: true,
    messages: [
      {
        id: "q1",
        role: "user",
        time: day(9, 10),
        content: "Schreib Anna, dass ich später komme.",
      },
      { id: "a1", role: "assistant", run: "r1", status: "running" },
    ],
    live: { run: "r1", chat: "clive", content: "", steps: [] },
  },
  c4: {
    id: "c4",
    title: "Morgenbericht",
    kind: "scheduled",
    messages: [
      { id: "s1", role: "user", content: "Was steht heute an?" },
      { id: "s2", role: "assistant", content: "Zwei Termine, keine Mails." },
    ],
  },
};

// The live stream: the run of "clive" streams, asks for approval, and stays.
const sse = (event, data) =>
  `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
const firstStream = [
  sse("ready", { running: [{ run: "r1", chat: "clive" }] }),
  sse("run", { chat: "clive", run: "r1", message: "a1" }),
  sse("round", { chat: "clive", run: "r1" }),
  sse("delta", { chat: "clive", run: "r1", content: "Ich schreibe Anna " }),
  sse("delta", { chat: "clive", run: "r1", content: "eine kurze Mail." }),
  sse("step", {
    chat: "clive",
    run: "r1",
    step: { name: "contacts_search", state: "running", args: { q: "Anna" } },
  }),
  sse("result", {
    chat: "clive",
    run: "r1",
    step: { name: "contacts_search", state: "done", summary: "Anna Beispiel" },
  }),
  sse("step", {
    chat: "clive",
    run: "r1",
    index: 1,
    step: {
      name: "mail_send",
      state: "running",
      args: { to: "anna@example.org" },
    },
  }),
  sse("approval", {
    chat: "clive",
    run: "r1",
    step: {
      name: "mail_send",
      state: "asking",
      approval: "ap1",
      summary: "Mail an anna@example.org: „Ich komme später“",
    },
  }),
].join("");
const laterStream = sse("ready", {
  running: [
    {
      run: "r1",
      chat: "clive",
      content: "Ich schreibe Anna eine kurze Mail.",
      steps: [
        { name: "contacts_search", state: "done", summary: "Anna Beispiel" },
        {
          name: "mail_send",
          state: "asking",
          approval: "ap1",
          summary: "Mail an anna@example.org: „Ich komme später“",
        },
      ],
    },
  ],
});

async function fixture(
  theme,
  width,
  { phone = false, adminStopped = false, role = "owner", shell = false } = {},
) {
  const options = phone
    ? { isMobile: true, hasTouch: true, deviceScaleFactor: 2 }
    : {};
  if (shell)
    Object.assign(options, { nativeShell: true, serviceWorkers: "block" });
  const f = await create(role, theme, width, "de", options);
  await f.page.setViewportSize({
    width,
    height: phone ? 844 : width > 1000 ? 900 : 700,
  });
  const seen = { posts: [], streams: 0, approvals: [] };
  await f.ctx.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname.slice(7),
      method = route.request().method();
    const json = (value, status = 200) =>
      route.fulfill({ status, json: value });
    if (path === "/services/state")
      return json({ kyce: true, docker: true, vms: true, mail: true });
    if (path === "/kyce/events") {
      seen.streams++;
      return route.fulfill({
        status: 200,
        headers: { "Content-Type": "text/event-stream" },
        body: seen.streams === 1 ? firstStream : laterStream,
      });
    }
    if (path === "/kyce/state")
      return json({
        stopped: false,
        adminStopped,
        ready: true,
        models: {
          text: { name: "qwen3:14b", context: 32768, think: "low" },
          image: { name: "" },
        },
        limits: {
          memory: 4000,
          user: 2000,
          skillChars: 20000,
          schedules: 20,
          question: 32768,
          title: 120,
        },
      });
    if (path === "/kyce/chats" && method === "GET") {
      if (url.searchParams.get("q"))
        return json({
          hits: [
            {
              chat: "c1",
              title: "Wetter",
              date: day(9, 9),
              question: "Wo ist meine Stromrechnung? " + longUrl,
              answer: "Hier ist die Übersicht.",
            },
            {
              chat: "c1",
              title: "Wetter",
              date: day(9, 9),
              question: "Und das Wasser?",
            },
            { chat: "c3", question: longWord },
          ],
        });
      return json({ chats });
    }
    if (path === "/kyce/chats" && method === "POST") {
      seen.posts.push(route.request().postDataJSON());
      return json({ chat: "c1", run: "r9", message: "m9" });
    }
    if (path.startsWith("/kyce/chats/") && path.endsWith("/messages")) {
      seen.posts.push(route.request().postDataJSON());
      return json({ chat: path.split("/")[3], run: "r9", message: "m9" });
    }
    if (path.startsWith("/kyce/chats/")) {
      const id = decodeURIComponent(path.split("/")[3]);
      return json(chatDetail[id] ?? { id, messages: [] });
    }
    if (path === "/kyce/memory")
      return json({
        memory: {
          text: "Der NAS heißt titan.\n§\nBackups laufen nachts.",
          limit: 4000,
          used: 45,
        },
        user: {
          text: "Alex mag kurze Antworten. " + longUrl,
          limit: 2000,
          used: 1800,
        },
      });
    if (path === "/kyce/skills")
      return json({
        skills: [
          {
            name: "stromrechnung-finden",
            description: "Sucht die neueste Stromrechnung in den Dokumenten.",
            version: "2",
            chars: 840,
            updated: day(8),
          },
          { name: "x" }, // missing fields
        ],
      });
    if (path.startsWith("/kyce/skills/"))
      return json({
        name: "stromrechnung-finden",
        description: "Sucht die neueste Stromrechnung.",
        version: "2",
        updated: day(8),
        content:
          "---\nname: stromrechnung-finden\ndescription: Sucht die neueste Stromrechnung.\n---\n\n## Vorgehen\n\n1. " +
          longUrl,
      });
    if (path === "/kyce/schedules")
      return json({
        zone: "Europe/Berlin",
        schedules: [
          {
            id: "s1",
            title: "Morgenbericht",
            when: "weekdays 07:30",
            line: "s1 · „Morgenbericht“ · weekdays 07:30 · nächster Lauf 2026-12-10 07:30",
            skills: ["wetter"],
            prompt: "Was steht heute an?",
            next: day(10, 6),
            last: day(9, 6),
            lastChat: "c4",
            runs: 12,
          },
          {
            id: "s2",
            when: "in 30m",
            paused: true,
            error: "Das Modell antwortet nicht.",
          },
        ],
      });
    if (path === "/kyce-app/mine")
      return json({
        areas: [
          {
            id: "mail",
            ceiling: "write",
            actions: [
              { id: "read", choice: "auto" },
              { id: "send", choice: "ask" },
            ],
          },
          {
            id: "files",
            ceiling: "read",
            actions: [{ id: "read", choice: "auto" }],
          },
        ],
      });
    if (path === "/kyce-app/approvals" && method === "GET")
      return json({
        approvals: [
          {
            id: "ap1",
            tool: "mail_send",
            summary: "Mail an anna@example.org: „Ich komme später“",
            state: "pending",
            created: day(9, 10),
            expires: day(9, 11),
          },
        ],
      });
    if (path.startsWith("/kyce-app/approvals/")) {
      seen.approvals.push([path, route.request().postDataJSON()]);
      return route.fulfill({ status: 204 });
    }
    if (path === "/kyce-app/settings")
      return json({
        models: {
          text: { name: "qwen3:14b" },
          image: { name: "" },
          video: { name: "" },
        },
        assist: "",
        assistKey: "",
        assistPath: "/agent-ollama",
        stopped: false,
      });
    if (path === "/ollama/models" || path.startsWith("/kyce-app/models"))
      return json({ models: [{ name: "qwen3:14b", capabilities: ["tools"] }] });
    if (path === "/kyce-app/trash")
      return json({
        keepDays: 30,
        trash: [
          {
            id: "t1",
            kind: "calendar",
            summary: "Zahnarzt " + longWord,
            deleted: day(8),
          },
          { id: "t2" },
        ],
      });
    return route.fallback();
  });
  return { ...f, seen };
}

// Everything that must never be on a page of Kyce.
async function sane(page, where) {
  const report = await page.evaluate(() => {
    const wide = [];
    for (const el of document.querySelectorAll("main *")) {
      const cs = getComputedStyle(el);
      if (cs.display === "none" || cs.visibility === "hidden") continue;
      if (["auto", "scroll"].includes(cs.overflowX)) continue;
      if (el.closest("pre, .k-code, table, [data-scroll-x], .sr-only"))
        continue;
      if (el.clientWidth <= 1) continue;
      // The shared settings row lets its chevron stand out 2 px in the
      // phone's shell (every settings page, not Kyce's own); the page
      // itself does not scroll – checked above.
      if (el.closest(".sgroup") && el.scrollWidth - el.clientWidth <= 2)
        continue;
      if (el.scrollWidth > el.clientWidth + 1 && el.clientWidth > 0)
        wide.push(
          el.tagName.toLowerCase() +
            "." +
            String(el.className).split(" ")[0] +
            " " +
            el.scrollWidth +
            ">" +
            el.clientWidth,
        );
    }
    return {
      page: document.documentElement.scrollWidth - innerWidth,
      wide: wide.slice(0, 5),
      text: document.body.innerText,
      html: document.body.outerHTML,
    };
  });
  assert.ok(report.page <= 1, `${where}: horizontal scroll ${report.page}`);
  assert.deepEqual(report.wide, [], `${where}: overflowing elements`);
  assert.ok(
    !/undefined|NaN|Invalid Date/.test(report.text),
    `${where}: undefined in text`,
  );
  assert.ok(
    !/>[^<]*\b(undefined|NaN)\b[^<]*</.test(report.html),
    `${where}: undefined in markup`,
  );
  assert.ok(!/\b(Sie|Ihnen|Ihre?)\b/.test(report.text), `${where}: "Sie"`);
  assert.ok(
    !/App-Center|Instanz|Handy|gekoppelt/.test(report.text),
    `${where}: old wording`,
  );
  // The foot of the side column (settings) is never covered by the list.
  const covered = await page.evaluate(() => {
    const foot = document.querySelector("a.side-link");
    if (!foot) return "";
    const r = foot.getBoundingClientRect();
    if (r.width === 0 || r.bottom <= 0 || r.top >= innerHeight) return "";
    const y = Math.min(r.top + r.height / 2, innerHeight - 1);
    const hit = document.elementFromPoint(r.left + r.width / 2, y);
    return hit && foot.contains(hit)
      ? ""
      : hit
        ? hit.outerHTML.slice(0, 120)
        : "nothing";
  });
  assert.equal(covered, "", `${where}: side foot covered`);
  const cut = await page.evaluate(cutTextIn);
  assert.deepEqual(cut, [], `${where}: cut text`);
}

const shots = [];
async function shot(page, name) {
  await page.waitForTimeout(250);
  const file = `${out}/${name}.png`;
  await page.screenshot({ path: file, fullPage: false });
  shots.push(file);
}

const sizes = [
  ["desktop", 1440, false],
  ["narrow", 900, false],
  ["phone", 390, true],
  ["tiny", 320, true],
  ["tinywindow", 320, false],
];
for (const [label, theme] of [
  ["hell", "hell"],
  ["dunkel", "graphit"],
]) {
  for (const [size, width, phone] of sizes) {
    const f = await fixture(theme, width, { phone });
    const { page } = f;
    const name = (what) => `${size}-${label}-${what}`;
    // The list (on the phone and narrow the first level), then the start.
    await page.goto(base + "/kyce");
    await page.getByText("Angeheftet").first().waitFor();
    // No chat twice: c2 came twice from titand.
    const rows = await page.locator('[data-chat="c2"]').count();
    assert.equal(rows, 1, `${name("list")}: chat c2 shown ${rows} times`);
    // Long titles stay whole (nothing is cut off) and a long word never
    // pushes the row sideways (checked by sane()).
    const long = await page
      .locator('[data-chat="c3"] .title')
      .evaluate((el) => getComputedStyle(el).webkitLineClamp);
    assert.ok(!long || long === "none", `${name("list")}: title is clamped`);
    await sane(page, name("list"));
    await shot(page, name("list"));

    // The chat with the long URL, the wide table, the failed answer.
    await page.goto(base + "/kyce?chat=c1");
    await page.getByText("Das Modell antwortet nicht.").first().waitFor();
    await sane(page, name("chat"));
    await shot(page, name("chat"));

    if (!phone && width < 620) {
      const back = page.locator("a.back").first();
      assert.equal(
        await back.getAttribute("href"),
        "/kyce",
        `${name("chat")}: back`,
      );
    }
    // The running chat: streamed text, steps, the approval card.
    await page.goto(base + "/kyce?chat=clive");
    await page.getByText("eine kurze Mail.").first().waitFor();
    await page.getByRole("button", { name: "Freigeben" }).first().waitFor();
    await sane(page, name("live"));
    await shot(page, name("live"));

    // Enter sends and the focus stays in the field (in the open chat c1).
    await page.goto(base + "/kyce?chat=c1");
    const field = page.getByLabel("Frage an Kyce");
    await field.click();
    await field.fill("Zeile eins");
    await page.keyboard.press("Shift+Enter");
    await page.keyboard.type("Zeile zwei");
    assert.equal(await field.inputValue(), "Zeile eins\nZeile zwei");
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => {
      const f = document.querySelector("#kyce-question");
      return f && f.value === "" && document.activeElement === f;
    });
    assert.deepEqual(f.seen.posts.at(-1), { text: "Zeile eins\nZeile zwei" });

    // The settings: the list and each page, each with its way back.
    await page.goto(base + "/kyce?settings=home");
    await page.getByText("Gedächtnis").first().waitFor();
    await sane(page, name("settings"));
    await shot(page, name("settings"));
    if (!phone) {
      const back = page.locator(".cf-bar a.back, a.back").first();
      assert.ok(await back.isVisible(), `${name("settings")}: no way back`);
    }
    for (const section of [
      "general",
      "memory",
      "skills",
      "schedules",
      "rights",
      "approvals",
    ]) {
      await page.goto(base + "/kyce?settings=" + section);
      await page.waitForLoadState("networkidle");
      await page.waitForTimeout(200);
      await sane(page, name("settings-" + section));
      if (section === "schedules") {
        // `line` is titand's summary for the model (id, ISO time): not shown.
        const text = await page.locator("main").innerText();
        assert.ok(
          !text.includes("s1 · "),
          `${name(section)}: model line shown`,
        );
        assert.ok(
          text.includes("weekdays 07:30") && text.includes("Skills: wetter"),
          `${name(section)}: when/skills`,
        );
      }
      if (!phone) {
        const back = page.locator("a.back").first();
        assert.equal(
          await back.getAttribute("href"),
          "/kyce?settings=home",
          `${name(section)}: back`,
        );
      }
      if (width === 1440 || size === "phone")
        await shot(page, name("settings-" + section));
    }
    // Not-Aus is a labelled button, never a checkbox.
    await page.goto(base + "/kyce?settings=general");
    await page.getByRole("button", { name: "Kyce anhalten" }).waitFor();
    assert.equal(
      await page.locator('#kyce-stop input[type="checkbox"]').count(),
      0,
    );

    // Search groups the hits by chat.
    await page.goto(base + "/kyce");
    await page.getByRole("searchbox").first().fill("Strom");
    await page.waitForTimeout(600);
    await sane(page, name("search"));
    if (width === 1440 || size === "phone") await shot(page, name("search"));
    await f.ctx.close();
  }
}

// An administrator stopped Kyce on the NAS: the window says so.
{
  const f = await fixture("hell", 1440, { adminStopped: true });
  await f.page.goto(base + "/kyce?new=1");
  await f.page
    .getByText("Ein Administrator hat Kyce auf diesem NAS angehalten")
    .first()
    .waitFor();
  await sane(f.page, "admin-stopped");
  await shot(f.page, "desktop-hell-admin-stopped");
  await f.ctx.close();
}

// The phone's own shell: no back button in the page, the bar's arrow goes up.
{
  const f = await fixture("graphit", 390, { phone: true, shell: true });
  const { page } = f;
  for (const [where, up] of [
    ["/kyce?settings=memory", "/kyce?settings=home"],
    ["/kyce?settings=home", "/kyce"],
    ["/kyce?chat=c1", "/kyce"],
  ]) {
    await page.goto(base + where);
    await page.waitForLoadState("networkidle");
    await page.waitForTimeout(300);
    const arrow = page.getByRole("button", { name: "Eine Ebene zurück" });
    assert.ok(await arrow.isVisible(), `phone shell ${where}: no way up`);
    await sane(page, "phone-shell " + where);
    await shot(page, "phone-shell-" + where.replace(/[^a-z]+/g, "-"));
    await arrow.click();
    await page.waitForURL((u) => u.pathname + u.search === up);
  }
  // The list is the first level: the arrow leads home.
  await page.goto(base + "/kyce");
  await page
    .getByRole("button", { name: "Zum Startbildschirm" })
    .first()
    .waitFor();
  await f.ctx.close();
}

// The first question of a new chat: Enter sends, the chat opens, the
// field keeps the focus; a handoff with send=1 sends exactly once.
{
  const f = await fixture("hell", 1440);
  const { page } = f;
  await page.goto(base + "/kyce?new=1");
  const field = page.getByLabel("Frage an Kyce");
  await field.click();
  await field.fill("Hallo Kyce");
  await page.keyboard.press("Enter");
  await page.waitForURL((u) => u.search.includes("chat=c1"));
  await page.waitForFunction(() => {
    const f = document.querySelector("#kyce-question");
    return f && f.value === "" && document.activeElement === f;
  });
  assert.equal(f.seen.posts.length, 1);
  const ctx = Buffer.from(
    JSON.stringify({
      v: 1,
      from: "mail",
      items: [{ kind: "mail", id: "m7", label: "Rechnung Dezember" }],
      text: "Fasse das zusammen",
    }),
  ).toString("base64url");
  f.seen.posts.length = 0;
  await page.goto(base + "/kyce?ctx=" + ctx + "&send=1");
  await page.waitForURL((u) => u.search.includes("chat=c1"));
  await page.waitForTimeout(1200);
  assert.equal(
    f.seen.posts.length,
    1,
    "handoff sent " + f.seen.posts.length + " times",
  );
  assert.match(
    f.seen.posts[0].text,
    /Fasse das zusammen[\s\S]*Rechnung Dezember/,
  );
  // Without send=1 the text only waits in the field, the chips above it.
  f.seen.posts.length = 0;
  await page.goto(base + "/kyce?ctx=" + ctx);
  await page.getByText("Rechnung Dezember").first().waitFor();
  assert.equal(
    await page.getByLabel("Frage an Kyce").inputValue(),
    "Fasse das zusammen",
  );
  await sane(page, "context");
  await shot(page, "desktop-hell-context");
  assert.equal(f.seen.posts.length, 0);
  await f.ctx.close();
}

// Einstellungen › Kyce: the administrators' page; everyone else and the
// link of an approval push land in Kyce.
{
  const f = await fixture("hell", 1440);
  await f.page.goto(base + "/settings/kyce");
  await f.page
    .getByRole("button", { name: "Kyce für alle anhalten" })
    .waitFor();
  await sane(f.page, "settings-kyce");
  await shot(f.page, "desktop-hell-settings-kyce");
  await f.page.goto(base + "/settings/kyce?approval=ap1");
  await f.page.waitForURL(
    (u) => u.pathname === "/kyce" && u.search.includes("approval=ap1"),
  );
  await f.page.getByRole("button", { name: "Freigeben" }).first().waitFor();
  await f.ctx.close();
  const g = await fixture("graphit", 390, { phone: true, role: "user" });
  await g.page.goto(base + "/settings/kyce");
  await g.page.waitForURL(
    (u) => u.pathname === "/kyce" && u.search === "?settings=home",
  );
  await sane(g.page, "settings-kyce-user");
  await g.ctx.close();
}

await browser.close();
const relevant = errors.filter(
  (e) => !/favicon|ERR_ABORTED|net::ERR/.test(String(e)),
);
assert.deepEqual(relevant, [], "browser errors");
console.log(`ok: ${shots.length} screenshots in ${out}`);

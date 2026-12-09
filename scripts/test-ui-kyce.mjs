// 1.94: the window of the built-in Kyce (/kyce, docs/KYCE.md "Oberfläche").
// Isolated API data only: every request is answered here, the live stream
// included; no request reaches a NAS or a model. Checks at 1440, 900 and
// 390 px in a light and a dark theme: no horizontal scrolling, no cut text,
// no "undefined"/"NaN"/"Invalid Date", no "Sie", each level with its way
// back, Enter sends with the focus kept, the streamed answer and the
// approval card appear, no chat twice in the list.
// 1.95: the projects and the schedules as own places of the side column –
// list, project with its list, files, chats and schedules, its form and the
// delete dialog naming the schedules; the schedules chosen instead of typed
// (repetition chips, weekdays, day of the month) and their rows in German.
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
  { id: "cp1", title: "Fliesen fürs Bad", updated: day(8, 12), project: "p1" },
  // Enough chats that the list is longer than the window.
  ...Array.from({ length: 25 }, (_, i) => ({
    id: "old" + i,
    title: "Älterer Chat " + (i + 1),
    updated: day(1 + (i % 4), 8 + (i % 9)),
  })),
];
const project = {
  id: "p1",
  name: "Badsanierung",
  color: "#30b0c7",
  notes:
    "Altes Bad im ersten Stock, Budget 12.000 €. Fliesen hell, keine Fugen über 3 mm. " +
    longUrl,
  items: [
    { id: "i1", text: "Angebote von drei Fliesenlegern holen" },
    { id: "i2", text: "Termin mit dem Installateur " + longWord },
    {
      id: "i3",
      text: "Maße nehmen",
      done: true,
      at: day(7),
      by: "Kyce",
    },
  ],
  files: [
    {
      id: "f1",
      root: "share/Dokumente",
      path: "Haus/Bad/Grundriss-erster-Stock-" + "lang-".repeat(8) + ".pdf",
      name: "Grundriss-erster-Stock-" + "lang-".repeat(8) + ".pdf",
      size: 482113,
      added: day(6),
    },
  ],
  created: day(1),
  updated: day(8),
  open: 2,
  schedules: 1,
};
const schedules = [
  {
    id: "s1",
    title: "Morgenbericht",
    when: "weekdays 07:30",
    form: { repeat: "weekdays", time: "07:30" },
    line: "s1 · „Morgenbericht“ · Werktags um 07:30 · nächster Lauf Do\u00a010.12.2026, 07:30",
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
    form: { repeat: "once", date: "2026-12-09", time: "11:00" },
    paused: true,
    error: "Das Modell antwortet nicht.",
  },
  {
    id: "s3",
    title: "Fliesenleger nachfassen",
    when: "weekly mo,mi,fr 18:00",
    form: { repeat: "weekly", days: ["mo", "mi", "fr"], time: "18:00" },
    prompt: "Haben die Fliesenleger geantwortet?",
    project: "p1",
    projectName: "Badsanierung",
    next: day(11, 17),
  },
  {
    id: "s4",
    title: "Monatsabschluss " + longWord,
    when: "monthly last 08:00",
    form: { repeat: "monthly", monthDay: 0, time: "08:00" },
    prompt: "Fass den Monat zusammen.",
    next: day(31, 7),
  },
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
  const seen = {
    posts: [],
    streams: 0,
    approvals: [],
    schedules: [],
    projects: [],
  };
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
          projects: 100,
          projectItems: 200,
          projectFiles: 50,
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
    if (path === "/kyce/schedules" && method === "GET") {
      const only = url.searchParams.get("project");
      return json({
        zone: "Europe/Berlin",
        schedules: only
          ? schedules.filter((x) => x.project === only)
          : schedules,
      });
    }
    if (
      (path === "/kyce/schedules" && method === "POST") ||
      (path.startsWith("/kyce/schedules/") && method === "PUT")
    ) {
      const body = route.request().postDataJSON();
      seen.schedules.push([method, path, body]);
      return json({ ...schedules[0], ...body, id: "s9" });
    }
    if (path === "/kyce/projects" && method === "GET")
      return json({
        projects: [
          project,
          { id: "p2", name: "Urlaub " + longWord, color: "#ff9f0a" },
          { id: "p3" }, // missing fields
        ],
        colors: [
          "#544cf2",
          "#0a84ff",
          "#30b0c7",
          "#34c759",
          "#ff9f0a",
          "#ff453a",
          "#bf5af2",
          "#8e8e93",
        ],
      });
    if (path === "/kyce/projects" && method === "POST") {
      seen.projects.push([method, path, route.request().postDataJSON()]);
      return json({ ...project, id: "p9" });
    }
    if (path.startsWith("/kyce/projects/")) {
      if (method !== "GET")
        seen.projects.push([
          method,
          path,
          route.request().postData() ? route.request().postDataJSON() : null,
        ]);
      if (method === "DELETE" && path === "/kyce/projects/p1")
        return json({ schedules: 1 });
      return json(project);
    }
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
async function sane(page, where, { dialog = false } = {}) {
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
      // The same 2 px also show in a box that holds such a group (a project).
      if (
        (el.closest(".sgroup") || el.querySelector(".sgroup")) &&
        el.scrollWidth - el.clientWidth <= 2
      )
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
  // (An open dialog covers it on purpose.)
  const covered = await page.evaluate((dialog) => {
    if (dialog) return "";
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
  }, dialog);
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
    // The schedules are no page of the settings any more.
    assert.equal(
      await page.locator('a[href="/kyce?settings=schedules"]').count(),
      0,
      `${name("settings")}: schedules still in the settings`,
    );
    for (const section of [
      "general",
      "memory",
      "skills",
      "rights",
      "approvals",
    ]) {
      await page.goto(base + "/kyce?settings=" + section);
      await page.waitForLoadState("networkidle");
      await page.waitForTimeout(200);
      await sane(page, name("settings-" + section));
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
    // 1.95: projects and schedules, each level with its way back.
    const pages = [
      ["projects", "/kyce?projects=1", "Badsanierung", "/kyce"],
      ["project", "/kyce?project=p1", "Maße nehmen", "/kyce?projects=1"],
      ["project-edit", "/kyce?project=p1&edit=1", "Farbe", "/kyce?project=p1"],
      ["project-new", "/kyce?projects=new", "Erste Punkte", "/kyce?projects=1"],
      ["schedules", "/kyce?schedules=1", "Werktags um 07:30", "/kyce"],
      [
        "schedule",
        "/kyce?schedule=s3&project=p1",
        "Mo, Mi, Fr um 18:00",
        "/kyce?project=p1",
      ],
      [
        "schedule-new",
        "/kyce?schedule=new&project=p1",
        "Neuer Zeitplan",
        "/kyce?project=p1",
      ],
      [
        "project-chat",
        "/kyce?new=1&project=p1",
        "Projekt „Badsanierung“",
        "/kyce?project=p1",
      ],
    ];
    for (const [what, where, wait, up] of pages) {
      await page.goto(base + where);
      await page.getByText(wait).first().waitFor();
      await page.waitForLoadState("networkidle");
      await sane(page, name(what));
      // The lists of the side column go back to the chats only where one
      // level shows at a time; every page below them always has its way back.
      const back = page
        .locator(
          what === "schedule-new" ? 'a[aria-label="Schließen"]' : "a.back",
        )
        .first();
      if (!phone && (up !== "/kyce" || width < 900))
        assert.equal(
          await back.getAttribute("href"),
          up,
          `${name(what)}: back`,
        );
      if (width === 1440 || size === "phone") await shot(page, name(what));
    }
    {
      // The rows of the schedules in German, never titand's line for the model.
      await page.goto(base + "/kyce?schedules=1");
      await page.getByText("Werktags um 07:30").first().waitFor();
      const text = await page.locator("main").innerText();
      assert.ok(!text.includes("s1 · "), `${name("schedules")}: model line`);
      for (const want of [
        "Werktags um 07:30 · nächster Lauf Do 10.12.2026, 07:15",
        "Mo, Mi, Fr um 18:00 · nächster Lauf Fr 11.12.2026, 18:15 · Projekt „Badsanierung“",
        "Monatlich am letzten Tag um 08:00",
        "Am 09.12.2026 um 11:00 · pausiert",
      ])
        assert.ok(
          text.replace(/\u00a0/g, " ").includes(want),
          `${name("schedules")}: ${want}`,
        );
      // The side column's foot: Projekte and Zeitpläne above the settings.
      await page.goto(base + "/kyce");
      await page.getByText("Angeheftet").first().waitFor();
      const foot = await page
        .locator("a.side-link")
        .evaluateAll((els) => els.map((e) => e.getAttribute("href")));
      assert.deepEqual(foot, [
        "/kyce?projects=1",
        "/kyce?schedules=1",
        "/kyce?settings=home",
      ]);
    }
    // The form, like an alarm clock (owner 09.12.2026): the summary on top
    // follows every tap; weekday circles with quick chips; the other ways
    // to repeat in a sheet; Fertig in the head.
    await page.goto(base + "/kyce?schedule=new&project=p1");
    const card = page.locator(".card .said");
    const says = async (text) =>
      page.waitForFunction(
        (t) => document.querySelector(".card .said")?.textContent.trim() === t,
        text,
      );
    await says("Mo bis Fr um 07:30");
    await page
      .getByText(/^Nächster Lauf: /)
      .first()
      .waitFor();
    await page.getByRole("button", { name: "Wochenende", exact: true }).click();
    await says("Sa und So um 07:30");
    await page.getByRole("button", { name: "Jeden Tag", exact: true }).click();
    await says("Jeden Tag um 07:30");
    await page.getByRole("button", { name: "Mo–Fr", exact: true }).click();
    await says("Mo bis Fr um 07:30");
    for (const day of ["Dienstag", "Donnerstag"])
      await page.getByRole("button", { name: day, exact: true }).click();
    await says("Mo, Mi und Fr um 07:30");
    await sane(page, name("schedule-form"));
    if (width === 1440 || size === "phone")
      await shot(page, name("schedule-form-weekly"));
    for (const day of ["Montag", "Mittwoch", "Freitag"])
      await page.getByRole("button", { name: day, exact: true }).click();
    await page.getByText("Wähle mindestens einen Tag").first().waitFor();
    for (const day of ["Montag", "Mittwoch", "Freitag"])
      await page.getByRole("button", { name: day, exact: true }).click();
    // The other ways to repeat, chosen in a sheet.
    const repeat = async (choice) => {
      await page.locator("button.row", { hasText: "Wiederholung" }).click();
      const sheet = page.getByRole("dialog");
      await sheet
        .getByRole("radio", { name: new RegExp("^" + choice) })
        .click();
      await sheet.waitFor({ state: "detached" });
    };
    await page.locator("button.row", { hasText: "Wiederholung" }).click();
    await page.getByRole("dialog").getByRole("radio").first().waitFor();
    await sane(page, name("schedule-repeat"), { dialog: true });
    if (width === 1440 || size === "phone")
      await shot(page, name("schedule-form-repeat"));
    await page.keyboard.press("Escape");
    await repeat("Einmal");
    await page.waitForFunction(() =>
      /^Am \d\d\.\d\d\.\d{4} um \d\d:\d\d$/.test(
        document.querySelector(".card .said")?.textContent.trim() ?? "",
      ),
    );
    assert.equal(await page.locator("button.day").count(), 0, "once: circles");
    await sane(page, name("schedule-once"));
    if (width === 1440 || size === "phone")
      await shot(page, name("schedule-form-once"));
    await repeat("Monatlich");
    await says("Monatlich am 1. um 07:30");
    await sane(page, name("schedule-monthly"));
    if (width === 1440 || size === "phone")
      await shot(page, name("schedule-form-monthly"));
    await repeat("Alle");
    await says("Alle 2 Stunden");
    assert.equal(await page.locator("button.time").count(), 0, "every: time");
    await sane(page, name("schedule-every"));
    await repeat("Wöchentlich");
    await says("Mo, Mi und Fr um 07:30");
    // A suggestion fills the task (and the empty name).
    await page.getByRole("button", { name: "Mein Tag", exact: true }).click();
    assert.match(
      await page.getByLabel("Was soll Kyce tun?").inputValue(),
      /Was steht heute an/,
    );
    await page
      .getByLabel("Was soll Kyce tun?")
      .fill("Haben die Fliesenleger geantwortet?");
    assert.ok(
      (
        await page.locator("button.row", { hasText: "Projekt" }).innerText()
      ).includes("Badsanierung"),
      "project row",
    );
    f.seen.schedules.length = 0;
    await page.getByRole("button", { name: "Fertig", exact: true }).click();
    await page.waitForURL((u) => u.search.includes("schedule=s9"));
    assert.deepEqual(f.seen.schedules.at(-1)[2], {
      when: "weekly mo,mi,fr 07:30",
      prompt: "Haben die Fliesenleger geantwortet?",
      title: "Mein Tag",
      skills: [],
      project: "p1",
    });
    void card;
    // Deleting a project says that its schedule goes with it.
    await page.goto(base + "/kyce?project=p1&edit=1");
    await page.getByRole("button", { name: "Projekt löschen" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText("dazu sein Zeitplan").waitFor();
    // The dangerous button stands left of "Abbrechen".
    const order = await dialog
      .locator(".dialog-actions button")
      .evaluateAll((els) =>
        els
          .map((e) => [e.getBoundingClientRect().left, e.textContent.trim()])
          .sort((x, y) => x[0] - y[0])
          .map((x) => x[1]),
      );
    assert.deepEqual(
      order,
      ["Löschen", "Abbrechen"],
      `${name("delete")}: order`,
    );
    await sane(page, name("project-delete"), { dialog: true });
    if (width === 1440 || size === "phone")
      await shot(page, name("project-delete"));
    await dialog.getByRole("button", { name: "Abbrechen" }).click();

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
    ["/kyce?schedule=s3&project=p1&edit=1", "/kyce?schedule=s3&project=p1"],
    ["/kyce?schedule=s3&project=p1", "/kyce?project=p1"],
    ["/kyce?project=p1", "/kyce?projects=1"],
    ["/kyce?projects=1", "/kyce"],
    ["/kyce?schedules=1", "/kyce"],
  ]) {
    await page.goto(base + where);
    // The live stream can keep the network busy under load; the page is
    // there once its way up is.
    await page
      .waitForLoadState("networkidle", { timeout: 5000 })
      .catch(() => {});
    const arrow = page.getByRole("button", { name: "Eine Ebene zurück" });
    await arrow.waitFor();
    await page.waitForTimeout(300);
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
  // A new chat of a project sends the project with its first question.
  await page.goto(base + "/kyce?new=1&project=p1");
  await page.getByText("Projekt „Badsanierung“").first().waitFor();
  await page.getByLabel("Frage an Kyce").fill("Was fehlt noch?");
  await page.keyboard.press("Enter");
  await page.waitForURL((u) => u.search.includes("chat=c1"));
  assert.deepEqual(f.seen.posts.at(-1), {
    text: "Was fehlt noch?",
    project: "p1",
  });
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

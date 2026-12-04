// Exercise the normal personal Agent entry in phone and desktop sizes using isolated API fixtures.
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { join } from "node:path";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

// 1.40 (§125): on the phone, chat, jobs and settings live in the sheet
// behind ☰; on the desktop in the side bar.
async function openTab(page, id) {
  // A sheet that is still sliding out keeps its buttons for a moment.
  await page
    .locator(".pa-sheet, .pa-drawer")
    .first()
    .waitFor({ state: "detached", timeout: 3000 })
    .catch(() => {});
  const tab = page.locator(`[data-guide="${id}-tab"]:visible`);
  if (!(await tab.count())) {
    await page.getByRole("button", { name: /^Chatverlauf öffnen/ }).click();
    // The sheet slides in; its buttons are pressed once it stands still.
    await page.waitForTimeout(450);
  }
  await page.locator(`[data-guide="${id}-tab"]:visible`).click();
}
const chatTitle = (page, name) =>
  page
    .locator(".pa-chat-head h1:visible, .pa-phone-title b:visible")
    .filter({ hasText: name });

const origin = process.env.UI_URL || "http://127.0.0.1:5393";
assert.ok(
  ["localhost", "127.0.0.1", "[::1]"].includes(new URL(origin).hostname),
);
const engine = process.env.UI_ENGINE || "webkit";
const browser = await (
  await import(process.env.PLAYWRIGHT_MODULE || "playwright")
)[engine].launch({ executablePath: process.env.BROWSER_EXECUTABLE });
const errors = [],
  time = "2026-10-23T09:02:00Z";
const mail = {
  kind: "mail",
  id: "mail1",
  label: "Liefertermin",
  ref: { account: "business", folder: "INBOX", uid: "17" },
};
const pdf = {
  kind: "mail.pdf",
  id: "page",
  label: "Angebot.pdf · S. 2",
  ref: { ...mail.ref, part: "2", page: "2" },
};
const draft = {
  app: "mail",
  kind: "reply",
  fields: {
    a: "Workshop",
    from: "team@example.test",
    to: "einkauf@example.test",
    subject: "Re: Liefertermin",
    text: "Guten Morgen,\n\nder Liefertermin am Donnerstag passt. Bitte bestätigen Sie das Zeitfenster von 10 bis 12 Uhr.\n\nViele Grüße",
  },
};
const tools = [
  ["agent.example", "Beispiel ansehen"],
  ["chat.ask", "Frage stellen"],
  ["mail.watch", "Posteingang beobachten"],
  ["mail.summarize", "Mail zusammenfassen"],
  ["office.table", "Tabellenentwurf erstellen"],
  ["mail.reply", "Antwort vorbereiten"],
  ["mail.send", "Antwort versenden"],
  ["attachment.read", "PDF lesen"],
  ["files.read", "Datei lesen"],
  ["office.inspect", "Auswahl prüfen"],
  ["office.compare", "Angebote vergleichen"],
  ["office.pdf-merge", "PDF-Seiten sammeln"],
  ["files.search", "Im gewählten Ordner suchen"],
  // 1.50: a change with its tick, and the two measurements.
  ["calendar.create", "Termin anlegen"],
  ["nas.network.ping", "Ping senden"],
  ["nas.network.speedtest", "Internetgeschwindigkeit messen (Speedtest)"],
].map(([id, title]) => ({
  id,
  title,
  app: id.split(".")[0],
  effective: id === "mail.send" ? "ask" : "auto",
  ceiling: "auto",
  sensitive: id === "mail.send",
  change: ["mail.send", "calendar.create", "office.table"].includes(id),
}));
function makeJob(id, tool, prompt, status) {
  return {
    id,
    request: {
      chatId: "discussion",
      requestId: id,
      tool,
      prompt,
      sources: [mail, pdf],
    },
    status,
    phase: "preparing",
    created: time,
    updated: time,
    seen: false,
  };
}
async function workflowMotion(page, job, shot) {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  const step = page.locator('[data-guide="step-draft"]');
  const dots = step.locator(".pa-dots");
  // 1.50 (§136): writing a reply is the figure "Schreiben", reading the
  // calendar "Kreisen"; the same three dots go over softly.
  await step.locator('[data-figure="write"]').waitFor();
  const firstDot = await dots.locator("i").first().elementHandle();
  job.currentTool = "calendar.free";
  job.completedSteps = 1;
  await page.locator('.guide.active [data-motif="calendar"]').waitFor();
  await step.locator('[data-figure="orbit"]').waitFor();
  assert.match(await step.innerText(), /Sucht …/);
  assert.ok(
    await firstDot.evaluate((el) => el.isConnected),
    "workflow step replaced the signature",
  );
  assert.equal(
    await page.locator('.pa-proof [data-guide^="draft-source-"]').count(),
    2,
  );
  await shot("termin-schritt");

  job.status = "paused";
  await step.getByText("Hier pausiert").waitFor();
  const atRest = () =>
    dots
      .locator("i")
      .first()
      .evaluate((el) => {
        const m = new DOMMatrixReadOnly(getComputedStyle(el).transform);
        return {
          x: m.m41,
          y: m.m42,
          moving: el.getAnimations().some((a) => a.playState === "running"),
        };
      });
  await page.waitForFunction(
    () =>
      !document
        .querySelector('[data-guide="step-draft"] i')
        ?.getAnimations()
        .some((a) => a.playState === "running"),
  );
  const paused = await atRest();
  await openTab(page, "jobs");
  await openTab(page, "chat");
  await step.getByText("Hier pausiert").waitFor();
  const restored = await atRest();
  assert.ok(
    !restored.moving &&
      Math.hypot(restored.x - paused.x, restored.y - paused.y) < 0.2,
    "paused signature restarted on tab change",
  );
  await shot("pausiert");
  job.status = "running";
  await step.locator('[data-figure="orbit"]').waitFor();
  await page.emulateMedia({ reducedMotion: "reduce" });
  job.currentTool = "mail.reply";
  job.completedSteps = 2;
  await step.locator('[data-figure="write"]').waitFor();
  assert.match(await step.innerText(), /Schreibt …/);
  assert.equal(await step.locator("svg").count(), 0);
  assert.equal(await page.locator(".guide.active:visible").count(), 0);
  assert.equal((await atRest()).moving, false);
}
// 1.50 (§136, §137): a figure for every kind of activity with its word,
// still with reduced motion; named steps; result cards of a ping and a
// speed test; the tick only after a job that really did something.
const speedCard = {
  kind: "speedtest",
  server: "cloudflare",
  name: "Cloudflare",
  location: "FRA",
  downloadMbps: 245.3,
  uploadMbps: 41.2,
  latencyMs: 13.9,
  jitterMs: 0.8,
  downloadBytes: 86000000,
  uploadBytes: 41000000,
  seconds: 12.4,
};
const pingCard = {
  kind: "ping",
  host: "example.org",
  address: "93.184.215.14",
  sent: 4,
  received: 4,
  lossPercent: 0,
  minMs: 11.8,
  avgMs: 12.3,
  maxMs: 13.1,
  reachable: true,
};
// The texts of the new elements: contrast against the nearest opaque
// background (≥ 4.5:1) and no word broken across lines.
function newTextProblems(selector) {
  const parse = (c) => {
    const m = c.match(/[\d.]+/g)?.map(Number) ?? [0, 0, 0, 0];
    const srgb = c.startsWith("color(");
    return {
      rgb: srgb ? m.slice(0, 3).map((v) => v * 255) : m.slice(0, 3),
      a: m[3] ?? 1,
    };
  };
  const lin = (v) =>
    (v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  const lum = ([r, g, b]) =>
    0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
  const ratio = (x, y) => {
    const [hi, lo] = [lum(x), lum(y)].sort((p, q) => q - p);
    return (hi + 0.05) / (lo + 0.05);
  };
  const out = [];
  for (const root of document.querySelectorAll(selector)) {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const el = n.parentElement;
      // The shimmer of the title paints the text with a gradient (1.40).
      if (!n.textContent.trim() || !el || el.closest(".sr-only, .pa-shimmer"))
        continue;
      let bg = null;
      for (let up = el; up && !bg; up = up.parentElement) {
        const c = parse(getComputedStyle(up).backgroundColor);
        if (c.a >= 0.99) bg = c.rgb;
      }
      // 1.51: in a window the Agent lies on the window's glass (no opaque
      // sheet of its own): measure against the surface of TitanOS there.
      if (!bg) {
        const hex = getComputedStyle(document.documentElement)
          .getPropertyValue("--surface")
          .trim();
        const m = hex.match(/^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})/i);
        bg = m ? m.slice(1, 4).map((h) => parseInt(h, 16)) : [255, 255, 255];
      }
      const fg = parse(getComputedStyle(el).color);
      const shown = fg.rgb.map((v, i) => v * fg.a + bg[i] * (1 - fg.a));
      const r = ratio(shown, bg);
      if (r < 4.5)
        out.push("contrast " + r.toFixed(2) + " " + n.textContent.trim());
      for (const m of n.textContent.matchAll(/[\p{L}\p{N}]{4,}/gu)) {
        const range = document.createRange();
        range.setStart(n, m.index);
        range.setEnd(n, m.index + m[0].length);
        const tops = new Set(
          [...range.getClientRects()]
            .filter((x) => x.width > 0)
            .map((x) => Math.round(x.top)),
        );
        if (tops.size > 1) out.push("broken word " + m[0]);
      }
    }
  }
  return out;
}
async function checkNewTexts(page, snapshot, go, chat) {
  for (const theme of ["light", "dark"]) {
    snapshot.settings.theme = theme;
    await go("?chat=" + chat);
    await page.locator(".pa-measure, .pa-steps").first().waitFor();
    await page.waitForFunction(
      (t) => document.querySelector(".pa-shell")?.dataset.themeChoice === t,
      theme,
    );
    assert.deepEqual(
      await page.evaluate(newTextProblems, ".pa-measure, .pa-steps, .pa-doing"),
      [],
      theme,
    );
  }
  snapshot.settings.theme = "system";
}
async function expectWeb(ok) {
  for (let i = 0; i < 40 && !ok(); i++)
    await new Promise((r) => setTimeout(r, 100));
  assert.ok(ok(), "speed test settings not saved");
}
async function motion150(page, snapshot, go, shot) {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  snapshot.settings.motion = "full";
  snapshot.chats.push({ id: "net", title: "Netz prüfen", created: time });
  const net = {
    ...makeJob("net", "chat.ask", "Mach mal einen Speedtest", "running"),
    request: {
      chatId: "net",
      requestId: "net",
      tool: "chat.ask",
      prompt: "Mach mal einen Speedtest",
    },
    currentTool: "chat.ask",
    activity: { tool: "speedtest", stage: "download", detail: "cloudflare" },
  };
  snapshot.jobs.push(net);
  await go("?chat=net");
  const step = page.locator('[data-guide="step-net"]');
  await step.locator('.pa-dots[data-figure="signal"]').waitFor();
  assert.match(await step.innerText(), /Misst …/);
  const steps = page.locator(".pa-steps li");
  assert.deepEqual(
    await steps.evaluateAll((items) => items.map((li) => li.className)),
    ["done", "now", "next", "next"],
  );
  assert.match(await steps.nth(1).innerText(), /Download messen · läuft/);
  assert.match(await steps.nth(1).innerText(), /Cloudflare/);
  assert.equal(
    await steps.nth(0).locator("svg").count(),
    1,
    "done step without its tick",
  );
  assert.doesNotMatch(
    await page.locator(".pa-conversation").innerText(),
    /Schritt \d von \d/,
  );
  const moving = () =>
    step
      .locator(".pa-dots i")
      .first()
      .evaluate((el) =>
        el.getAnimations().some((a) => a.playState === "running"),
      );
  assert.equal(await moving(), true);
  await checkNewTexts(page, snapshot, go, "net");
  await step.locator('.pa-dots[data-figure="signal"]').waitFor();
  const dot = await step.locator(".pa-dots i").first().elementHandle();
  await shot("figur-signal");
  for (const [change, figure, word] of [
    [{ activity: { tool: "web_search" } }, "orbit", "Sucht …"],
    [{ activity: { tool: "storage_overview" } }, "spin", "Prüft …"],
    [
      { activity: { tool: "speedtest", stage: "done" } },
      "gather",
      "Trägt zusammen …",
    ],
    [{ activity: { tool: "calendar_create" } }, "write", "Schreibt …"],
    [{ activity: undefined, currentTool: "office.table" }, "swap", "Rechnet …"],
    [{ activity: undefined, currentTool: "chat.ask" }, "wave", "Denkt nach …"],
  ]) {
    Object.assign(net, change);
    await step.locator('.pa-dots[data-figure="' + figure + '"]').waitFor();
    assert.match(await step.innerText(), new RegExp(word));
    assert.equal(await moving(), true, figure + " does not move");
    assert.ok(
      await dot.evaluate((el) => el.isConnected),
      "the dots were made anew",
    );
  }
  await shot("figur-welle");
  // Waiting breathes, next to the lock.
  net.status = "waiting";
  net.phase = "permission";
  await page.locator('.pa-waitline .pa-dots[data-figure="breathe"]').waitFor();
  net.status = "running";
  net.phase = "preparing";
  // Reduced motion: nothing moves, the word says it.
  await page.emulateMedia({ reducedMotion: "reduce" });
  await step.locator('.pa-dots[data-figure="wave"]').waitFor();
  await page.waitForFunction(
    () =>
      ![
        ...document.querySelectorAll('[data-guide="step-net"] .pa-dots i'),
      ].some((el) => el.getAnimations().some((a) => a.playState === "running")),
  );
  assert.match(await step.innerText(), /Denkt nach …/);
  await page.emulateMedia({ reducedMotion: "no-preference" });
  // The tick rule: an answer with measurements ends without a tick.
  await page.evaluate(() => {
    window.__ticks = 0;
    new MutationObserver(() => {
      if (document.querySelector(".pa-finish")) window.__ticks++;
    }).observe(document.body, { subtree: true, childList: true });
  });
  Object.assign(net, {
    status: "done",
    phase: "complete",
    activity: undefined,
    receipts: [{ step: 1, tool: "chat.ask", title: "Antwort", at: time }],
    result: {
      title: "Antwort",
      text: "Dein Internet ist schnell.",
      data: { measurements: [speedCard, pingCard] },
    },
  });
  const cards = page.locator(".pa-measure");
  await cards.nth(1).waitFor();
  const speed = await cards.nth(0).innerText();
  assert.match(speed, /Download 245,3 Mbit\/s, Upload 41,2 Mbit\/s\./);
  assert.match(speed, /86 MB herunter, 41 MB hoch/);
  assert.match(speed, /Cloudflare \(FRA\)/);
  assert.match(await cards.nth(1).innerText(), /example\.org ist erreichbar/);
  assert.equal(await cards.nth(1).locator(".pa-measure-say svg").count(), 1);
  await page
    .locator(".pa-conversation")
    .getByText("Dein Internet ist schnell.")
    .waitFor();
  assert.equal(
    await page.evaluate(() => window.__ticks),
    0,
    "tick after a plain answer",
  );
  assert.notEqual(
    await page.locator(".pa-input").getAttribute("data-trail"),
    "done",
  );
  const clipped = await page.evaluate(cutTextIn);
  assert.deepEqual(
    clipped.filter((line) => line.includes("pa-measure")),
    [],
  );
  await shot("messkarten");
  await checkNewTexts(page, snapshot, go, "net");
  await page.evaluate(() => {
    window.__ticks = 0;
    new MutationObserver(() => {
      if (document.querySelector(".pa-finish")) window.__ticks++;
    }).observe(document.body, { subtree: true, childList: true });
  });
  // A change that was really done ends with the tick.
  const done = {
    ...makeJob("termin", "calendar.create", "", "running"),
    parent: "net",
    phase: "executing",
    request: {
      chatId: "net",
      requestId: "termin",
      tool: "calendar.create",
      args: {
        title: "Zahnarzt",
        start: "2026-12-02T15:00",
        end: "2026-12-02T16:00",
        collection: "privat",
      },
    },
  };
  snapshot.jobs.push(done);
  await page.locator('[data-guide="step-termin"]').waitFor();
  assert.deepEqual(
    await page
      .locator('[data-guide="reply-termin"] .pa-steps li')
      .evaluateAll((items) => items.map((li) => li.className)),
    ["done", "done", "now"],
  );
  Object.assign(done, {
    status: "done",
    phase: "complete",
    receipts: [
      { step: 1, tool: "calendar.create", title: "Zahnarzt", at: time },
    ],
    result: { title: "Zahnarzt", text: "Erledigt: Termin anlegen" },
  });
  await page.waitForFunction(() => window.__ticks > 0, undefined, {
    timeout: 8000,
  });
  await shot("haken");
  await page.emulateMedia({ reducedMotion: "reduce" });
}
async function run(width, height) {
  const mobile = width < 710;
  const { page, ctx } = await fixtureFactory(browser, errors)(
    "owner",
    "graphit",
    width,
    "de",
    {
      viewport: { width, height },
      isMobile: mobile,
      nativeShell: mobile,
      hasTouch: mobile,
      serviceWorkers: "block",
      reducedMotion: "reduce",
    },
  );
  const snapshot = {
    chats: [],
    jobs: [],
    settings: {
      theme: "system",
      motion: "full",
      dotSize: 10,
      paused: false,
      colors: {},
      rights: {},
      notifications: { result: true, blocker: true, approval: true },
    },
    capabilities: tools,
  };
  let approvals = 0,
    handoff = null,
    consumed = 0,
    limits = {},
    web = { searx: "" },
    examples = 0;
  const output = process.env.UI_OUTPUT;
  async function shot(name) {
    if (output) {
      await mkdir(output, { recursive: true });
      await page.screenshot({
        path: join(output, engine + "-" + width + "-" + name + ".png"),
      });
    }
  }
  const go = async (query = "") => {
    await page.goto(origin + "/agent" + query);
    await page.locator(".pa-start, .pa-conversation").first().waitFor();
  };
  await ctx.route("**/api/v1/mail/accounts", (r) =>
    r.fulfill({
      json: [
        { id: "test-invoice", name: "Testpostfach", email: "test@example.org" },
      ],
    }),
  );
  await ctx.route("**/api/v1/services/state", (r) =>
    r.fulfill({ json: { agent: true } }),
  );
  await ctx.route("**/api/v1/personal-agent/**", async (route) => {
    const req = route.request(),
      part = new URL(req.url()).pathname.split("/personal-agent/")[1],
      body = req.postDataJSON();
    if (part === "contexts") {
      handoff = body;
      return route.fulfill({ json: { id: "opaque" + consumed } });
    }
    if (part.startsWith("contexts/")) {
      consumed++;
      return route.fulfill({ json: handoff });
    }
    if (part === "search")
      return route.fulfill({
        json: {
          jobs: [
            {
              id: "draft",
              chatId: "discussion",
              title: "Antwortentwurf gefunden",
            },
          ],
          chats: [],
        },
      });
    if (part.startsWith("limits/")) {
      if (req.method() === "PUT") limits = body.rights;
      return route.fulfill({
        json: { defaults: { "agent.example": "auto" }, rights: limits },
      });
    }
    if (part === "jobs" && body.tool === "agent.example") {
      examples++;
      assert.deepEqual(body.sources, []);
      const c = { id: "example", title: "Beispiel", created: time };
      const j = {
        ...makeJob("exampleJob", "agent.example", "", "done"),
        request: { ...body, chatId: "example" },
        result: { title: "Beispiel", text: "Das Beispiel ist fertig." },
      };
      snapshot.chats.push(c);
      snapshot.jobs.push(j);
      return route.fulfill({ json: j });
    }
    if (part === "model/readiness")
      return route.fulfill({ json: { state: "ready", model: "Testmodell" } });
    if (part === "state") return route.fulfill({ json: snapshot });
    if (part === "settings") {
      Object.assign(snapshot.settings, body);
      return route.fulfill({ json: snapshot });
    }
    if (part === "memory") return route.fulfill({ json: { items: [] } });
    if (part === "web") {
      if (req.method() === "PUT") Object.assign(web, body);
      return route.fulfill({ json: web });
    }
    if (part === "skills") return route.fulfill({ json: { skills: [] } });
    if (part === "attachments") return route.fulfill({ json: { sources: [] } });
    if (part === "jobs" && body.tool === "mail.send") {
      assert.equal(body.args.text, draft.fields.text);
      assert.equal(body.sources.length, 1);
      const job = {
        ...makeJob("send", "mail.send", "", "waiting"),
        request: body,
        token: "fixture-token",
        phase: "approval",
        preview: {
          title: "Antwort versenden",
          sources: [mail],
          data: { ...draft.fields, account: "Workshop" },
        },
      };
      snapshot.jobs.push(job);
      return route.fulfill({ json: job });
    }
    const action = part.match(/^jobs\/([^/]+)\/(seen|approve)$/);
    if (action) {
      const job = snapshot.jobs.find((j) => j.id === action[1]);
      if (action[2] === "seen") job.seen = true;
      else {
        assert.equal(body.token, "fixture-token");
        approvals++;
        Object.assign(job, {
          status: "done",
          phase: "complete",
          token: undefined,
          result: {
            title: "Vom Mailserver angenommen",
            text: "Der Mailserver hat die Antwort angenommen.",
            sources: [mail],
            data: { accepted: true, sentCopy: true },
          },
        });
      }
      return route.fulfill({ json: job });
    }
    return route.fulfill({ json: {} });
  });
  try {
    if (process.env.UI_BASELINE_URL) {
      const old = new URL(process.env.UI_BASELINE_URL);
      assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(old.hostname));
      await ctx.route(old.origin + "/api/v1/agent/status", (r) =>
        r.fulfill({
          json: {
            enabled: true,
            allowed: true,
            admin: true,
            model: "Testmodell",
            volume: true,
            reachable: true,
            models: [],
            running: [],
            context: 2048,
          },
        }),
      );
      for (const [name, data] of Object.entries({
        chats: { chats: [] },
        projects: { projects: [] },
        runs: { runs: [] },
        notes: { notes: [] },
        skills: { skills: [] },
      }))
        await ctx.route(old.origin + "/api/v1/agent/" + name, (r) =>
          r.fulfill({ json: data }),
        );
      await page.goto(old.origin + "/agent");
      await page.locator(".agent").waitFor();
      await page
        .locator(".agent :is(button,textarea):visible")
        .first()
        .waitFor();
      await shot("vorher");
    }
    await go();
    await shot("leer");
    await page
      .locator(".pa-suggest button", { hasText: "Beispielauftrag" })
      .click();
    await chatTitle(page, "Beispiel").first().waitFor();
    assert.equal(examples, 1);
    snapshot.jobs = [];
    snapshot.chats = [];
    snapshot.chats.push({
      id: "discussion",
      title: "Liefertermin abstimmen",
      created: time,
    });
    const job = makeJob(
      "draft",
      "mail.reply",
      "Prüfe den Liefertermin und bereite eine Antwort vor.",
      "running",
    );
    snapshot.jobs.push(job);
    await go("?chat=discussion");
    await page.locator(".pa-author").first().waitFor();
    await shot("laufend");
    await workflowMotion(page, job, shot);
    if (process.env.UI_AGENT_STEPS_ONLY === "1") return;
    job.status = "done";
    job.result = {
      title: "Antwortentwurf",
      text: "Die Antwort liegt zur Prüfung bereit.",
      sources: [mail, pdf],
      data: { draft },
    };
    await go("?chat=discussion");
    await page.locator(".pa-card-excerpt").waitFor();
    if (!mobile) await page.locator(".pa-card-open").click();
    await shot("entwurf");
    const review = mobile
      ? page.locator(".pa-mobile-card-actions .pa-primary")
      : page.locator(".pa-detail .pa-approval .pa-primary");
    await review.click();
    const send = page.locator(".pa-detail[data-job='send']");
    await send.waitFor();
    assert.match(await send.innerText(), /einkauf@example.test/);
    assert.equal(approvals, 0);
    await shot("freigabe");
    await send.locator('[data-guide="lock"] button').click();
    await send.locator(".pa-verified").waitFor();
    assert.equal(approvals, 1);
    await shot("ergebnis");
    if (!mobile) {
      await page.emulateMedia({ reducedMotion: "no-preference" });
      await page
        .getByRole("button", { name: "Spracheingabe", exact: true })
        .click();
      const orb = page.locator(".pa-sheet [data-guide=orb]");
      await orb.waitFor();
      await page.waitForFunction(
        () => {
          const guide = document.querySelector(".guide");
          const orb = document.querySelector(".pa-sheet [data-guide=orb]");
          if (!guide || !orb) return false;
          const g = guide.getBoundingClientRect(),
            o = orb.getBoundingClientRect();
          return (
            Math.abs(g.top + g.height / 2 - o.top - o.height / 2) < 4 &&
            Math.abs(g.left + g.width / 2 - o.left - o.width / 2) < 4
          );
        },
        undefined,
        { timeout: 4000 },
      );
      const clipped = await page.evaluate(cutTextIn);
      assert.deepEqual(
        clipped.filter(
          (line) => line.includes("pa-shell") || line.includes("pa-button"),
        ),
        [],
      );
      await page.keyboard.press("Escape");
      await page.emulateMedia({ reducedMotion: "reduce" });
    }
    if (mobile) await page.keyboard.press("Escape");
    await openTab(page, "jobs");
    // 1.83 (AP M): the list of all jobs is a section of Aufträge of its own.
    await page.locator('.pa-sections [data-section="jobs"]').click();
    await page.locator("#pa-panel-jobs .pa-row").first().waitFor();
    await shot("auftraege");
    await openTab(page, "settings");
    await page.locator(".pa-sample").waitFor();
    const skills = page
      .locator("details")
      .filter({ has: page.locator("summary", { hasText: "Skills" }) });
    await skills.locator("summary").click();
    await skills.getByRole("button", { name: "Skill erstellen" }).click();
    const form = skills.locator("form");
    const trigger = form.getByLabel("Auslöser");
    await trigger.selectOption("mail");
    await form.getByLabel("Postfach").selectOption("test-invoice");
    const tool = form
      .locator("select")
      .filter({ has: page.locator('option[value="office.table"]') });
    await tool.first().selectOption("mail.summarize");
    await form.getByRole("button", { name: "Schritt hinzufügen" }).click();
    await tool.nth(1).selectOption("office.table");
    const baseName = form.getByRole("textbox", {
      name: /Dateiname für die E-Mail-Regel/,
    });
    await baseName.fill("Rechnung.xlsx");
    const hint = form.getByText(
      "Für jede eingehende E-Mail wird vor der Dateiendung eine eigene Kennung ergänzt.",
    );
    await hint.waitFor();
    await hint.scrollIntoViewIfNeeded();
    await shot("rechnungsregel");
    await trigger.selectOption("manual");
    assert.equal(await hint.count(), 0);
    assert.equal(
      await form.getByLabel("Name der neuen Datei").inputValue(),
      "Rechnung.xlsx",
    );
    await form.getByRole("button", { name: "Abbrechen" }).click();
    await skills.locator("summary").click();
    const appearance = page
      .locator(".pa-settings-card")
      .filter({ has: page.locator(".pa-sample") });
    await appearance.locator("select").first().selectOption("light");
    await appearance.locator("select").nth(1).selectOption("off");
    await appearance
      .getByRole("button", { name: "Speichern", exact: true })
      .click();
    await page.waitForFunction(
      () =>
        document.querySelector(".pa-shell")?.dataset.themeChoice === "light",
    );
    await go();
    assert.equal(
      await page.locator(".pa-shell").getAttribute("data-motion"),
      "off",
    );
    if (mobile)
      await page.getByRole("button", { name: /^Chatverlauf öffnen/ }).click();
    await page.locator(".pa-ui input[type=search]:visible").fill("Angebot");
    await page.getByRole("button", { name: "Antwortentwurf gefunden" }).click();
    await page.locator(".pa-detail[data-job=draft]").waitFor();
    if (mobile) await page.keyboard.press("Escape");
    else {
      await page.setViewportSize({ width: 760, height });
      await page.getByRole("dialog").waitFor();
      await shot("schmales-fenster");
      await page.keyboard.press("Escape");
      await page.setViewportSize({ width, height });
    }
    if (mobile) {
      const word = {
        id: "t-word",
        name: "T-Word",
        version: "1.0",
        installed: true,
        state: "ready",
        progress: 1,
        bridge: "host",
        types: ["docx"],
        default: true,
        url: "/webapps/t-word/1.0/",
        trusted: true,
      };
      const doc = "Angebot.docx";
      const entry = {
        name: doc,
        dir: false,
        modified: time,
        size: 4,
        version: "a".repeat(64),
      };
      await ctx.route("**/api/v1/webapps", (r) =>
        r.fulfill({ json: { volume: "Data", apps: [word] } }),
      );
      await ctx.route("**/api/v1/files/list?*", (r) =>
        r.fulfill({ json: [entry] }),
      );
      await ctx.route("**/api/v1/files/properties?*", (r) =>
        r.fulfill({ json: entry }),
      );
      await ctx.route("**/api/v1/files/download?*", (r) =>
        r.fulfill({
          body: Buffer.from("test"),
          headers: { "X-TitanOS-File-Version": entry.version },
        }),
      );
      // The native host and its document, dirty state, selection and transitions
      // are under test. Only the embedded editor's readiness handshake is simulated.
      await ctx.route("**/webapps/t-word/1.0/**", (r) =>
        r.fulfill({
          contentType: "text/html",
          body: '<title>T-Word-Testadapter</title><p>Angebot.docx</p><script>parent.postMessage({type:"webapp-ready"},"*")</script>',
        }),
      );
      const files = origin + "/files?root=share%2FDocuments";
      await page.goto(files);
      const row = page.locator('[data-file-name="Angebot.docx"]:visible');
      await row.locator("button[aria-label]").last().click();
      await page
        .getByRole("menuitem", { name: "Mit Agent bearbeiten" })
        .click();
      let selection = page.locator(".pa-sheet");
      await selection.waitFor();
      assert.equal(handoff.sources[0].id, doc);
      assert.equal(handoff.tool, "files.read");
      assert.equal(consumed, 1);
      await shot("dateien-uebergabe");
      await page.goto(files);
      await row.locator("button[aria-label]").last().click();
      await page.getByRole("menuitem", { name: "Öffnen mit" }).click();
      await page.getByRole("menuitem", { name: /^T-Word/i }).click();
      await page.locator(".agent-strip button").click();
      let dialog = page.getByRole("dialog", { name: "Mit Agent bearbeiten" });
      await dialog.getByLabel("Absatz").fill("3");
      await shot("office-auswahl");
      await dialog
        .getByRole("button", { name: "Auswahl im Agent öffnen" })
        .click();
      await selection.waitFor();
      assert.equal(handoff.tool, "office.inspect");
      assert.equal(handoff.sources[0].ref.paragraph, "3");
      assert.equal(handoff.sources[0].kind, "office.region");
      assert.equal(
        await selection
          .getByRole("spinbutton", { name: "Absatz", exact: true })
          .count(),
        0,
      );
      assert.equal(
        await selection
          .getByRole("button", {
            name: "Entfernen Angebot.docx · Absatz 3",
            exact: true,
          })
          .count(),
        1,
      );
      await selection
        .getByText("Angebot.docx · Absatz 3", { exact: true })
        .first()
        .waitFor();
      assert.equal(consumed, 2);
    }
    // The same scoped source handoff is used by Files and the native editors.
    const src = (kind, id) => ({
      kind,
      id,
      label: id,
      ref: { root: "share/Documents" },
    });
    handoff = {
      tool: "office.compare",
      sources: [
        src("file", "A.pdf"),
        src("file", "B.pdf"),
        src("folder", "Entwuerfe"),
      ],
    };
    await go("?context=collection");
    const sheet = page.getByRole("dialog");
    await sheet.waitFor();
    const picker = sheet.locator(".pa-field select").first();
    await picker.selectOption("office.pdf-merge");
    assert.deepEqual(
      await picker
        .locator("option")
        .evaluateAll((items) => items.map((item) => item.value).sort()),
      ["office.compare", "office.pdf-merge"],
    );
    await shot("pdf-auswahl");
    handoff = { tool: "files.search", sources: [src("folder", "Entwuerfe")] };
    await go("?context=folder");
    await sheet.waitFor();
    assert.equal(await picker.inputValue(), "files.search");
    await page.keyboard.press("Escape");
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
      true,
    );
    assert.equal(await page.locator(".guide:visible").count(), 0);
    await motion150(page, snapshot, go, shot);
    if (!mobile) {
      await page.goto(origin + "/settings/agent");
      const section = page.locator(".pa-admin");
      // The label is the translated title of mail.send (not the
      // fixture's own title); the limits have their own save button after
      // the groups of rights (1.50: the speed test has one as well).
      const limit = section.getByRole("combobox", {
        name: "Antwort senden",
      });
      await limit.selectOption("never");
      await section
        .getByRole("button", { name: "Speichern", exact: true })
        .last()
        .click();
      assert.equal(limits["mail.send"], "never");
      // 1.50: the own speed test server and which one applies.
      const address = page.getByLabel(
        "Adresse des eigenen Servers (LibreSpeed)",
      );
      await address.fill("http://192.168.1.20:8080");
      await page
        .getByRole("button", { name: "Eigener Server", exact: true })
        .click();
      await address
        .locator(
          "xpath=ancestor::*[.//button[normalize-space()='Speichern']][1]",
        )
        .getByRole("button", { name: "Speichern", exact: true })
        .click();
      await page.getByText("Speedtest des Agenten").first().waitFor();
      await expectWeb(
        () =>
          web.speedtest === "http://192.168.1.20:8080" &&
          web.speedtestDefault === "own",
      );
      assert.equal(web.searx, "", "the speed test changed the search");

      await page.setViewportSize({ width: 390, height });
      const clipped = await page.evaluate(cutTextIn);
      assert.deepEqual(
        clipped.filter((line) => line.startsWith("select ")),
        [],
      );
    }
  } catch (e) {
    console.error(
      "Last page",
      page.url(),
      (await page.locator("body").innerText()).slice(-1700),
    );
    console.error(
      "Frames",
      page.frames().map((f) => f.url()),
      "errors",
      errors.slice(-4),
    );
    throw e;
  } finally {
    await ctx.close();
  }
}
async function desktopLauncher() {
  const { ctx, page } = await fixtureFactory(browser, errors)(
    "owner",
    "graphit",
    1440,
    "de",
    {
      nativeShell: true,
      serviceWorkers: "block",
      reducedMotion: "reduce",
      viewport: { width: 1440, height: 950 },
    },
  );
  try {
    await ctx.route("**/api/v1/services/state", (r) =>
      r.fulfill({ json: { agent: true } }),
    );
    await ctx.route("**/api/v1/personal-agent/state", (r) =>
      r.fulfill({
        json: {
          chats: [
            { id: "a", title: "Projekt A", created: time },
            { id: "b", title: "Projekt B", created: time },
          ],
          jobs: [],
          settings: {
            rights: {},
            colors: {},
            theme: "system",
            motion: "off",
            dotSize: 10,
          },
          capabilities: tools,
        },
      }),
    );
    await page.goto(origin + "/");
    await page.locator(".topbar [data-menu-button]").click();
    await page.locator('.launcher [data-key="app:agent"] .prog').click();
    const window = page.frameLocator('iframe[data-app="app:agent"]').last();
    await window.locator(".pa-start").waitFor();
    await window.locator(".pa-input textarea").focus();
    await page.keyboard.press("Alt+Shift+2");
    await window
      .getByRole("heading", { name: "Aufträge", exact: true })
      .waitFor();
    await page
      .locator(".topbar .menubar")
      .getByRole("menuitem", { name: "Ansicht", exact: true })
      .click();
    await page
      .locator('.mb-menu [role^="menuitem"]')
      .filter({ hasText: "Einstellungen" })
      .click();
    await window
      .getByRole("heading", { name: "Einstellungen", exact: true })
      .waitFor();
    await window.locator(".pa-pane h1").click();
    await page.keyboard.press("Alt+Shift+N");
    await window.locator(".pa-start").waitFor();
    await page.keyboard.press("Alt+Shift+ArrowUp");
    await window
      .locator(".pa-chat-head")
      .getByRole("heading", { name: "Projekt B" })
      .waitFor();
    await page.keyboard.press("Alt+Shift+ArrowUp");
    await window
      .locator(".pa-chat-head")
      .getByRole("heading", { name: "Projekt A" })
      .waitFor();
    await page.keyboard.press("Alt+Shift+ArrowDown");
    await window
      .locator(".pa-chat-head")
      .getByRole("heading", { name: "Projekt B" })
      .waitFor();
    await page.keyboard.press("Alt+Shift+N");
    await window.locator(".pa-start").waitFor();
    if (process.env.UI_OUTPUT)
      await page.screenshot({
        path: join(process.env.UI_OUTPUT, engine + "-arbeitsplatz-agent.png"),
      });
  } catch (e) {
    console.error(
      "Launcher keys",
      await page
        .locator(".launcher [data-key]")
        .evaluateAll((nodes) => nodes.map((n) => n.dataset.key)),
    );
    throw e;
  } finally {
    await ctx.close();
  }
}
try {
  for (const [w, h] of [
    [390, 844],
    [1440, 950],
  ])
    if (
      !process.env.UI_LAUNCHER_ONLY &&
      (!process.env.UI_WIDTH || Number(process.env.UI_WIDTH) === w)
    )
      await run(w, h);
  if (
    process.env.UI_AGENT_STEPS_ONLY !== "1" &&
    (!process.env.UI_WIDTH || process.env.UI_WIDTH === "1440")
  )
    await desktopLauncher();
  assert.deepEqual(errors, []);
  console.log(
    process.env.UI_AGENT_STEPS_ONLY === "1"
      ? engine +
          " workflow step change, pause across tabs, resume and Reduced Motion passed"
      : engine +
          " personal Agent navigation, draft, approval and result passed",
  );
} finally {
  await browser.close();
}

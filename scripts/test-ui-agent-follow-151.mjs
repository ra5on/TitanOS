// 1.51 (owner 29.11.2026): while the Agent works the chat follows its end;
// scrolling up stops that, back at the end it follows again. And tables in
// answers keep short cells whole on one line ("hom|eas|sis…" in the
// owner's photo) and scroll sideways instead. Phone, 390 px.
//   UI_URL=http://127.0.0.1:5291 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-agent-follow-151.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5291";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);
let failed = 0;
async function test(name, run) {
  try {
    await run();
    console.log(`ok - ${name}`);
  } catch (err) {
    failed++;
    console.log(`not ok - ${name}`);
    console.log(err?.stack ?? err);
  }
}
const time = "2026-11-29T15:36:00Z";
const table = [
  "**Ping-Ergebnisse**",
  "",
  "| Durchlauf | Host | Erreichbar | Paketverlust | RTT (ms) | Bemerkung |",
  "|---|---|---|---|---|---|",
  ...[1, 2, 3].map(
    (n) =>
      `| ${n} | \`homeassistant.local\` | ❌ | 0 % | – | DNS-Auflösung fehlgeschlagen |`,
  ),
  "",
  "Der Name `homeassistant.local` ließ sich nicht auflösen. ".repeat(6),
].join("\n");
const jobs = Array.from({ length: 6 }, (_, i) => ({
  id: "j" + i,
  request: {
    tool: "chat.ask",
    prompt: "Kannst du mal Home Assistant 3 mal anpingen " + i,
    chatId: "c1",
  },
  status: "done",
  phase: "complete",
  created: time,
  updated: time,
  seen: true,
  totalSteps: 1,
  completedSteps: 1,
  result: { title: "Antwort", text: table },
}));
const state = {
  chats: [{ id: "c1", title: "Ping", created: time }],
  jobs,
  settings: {
    theme: "system",
    motion: "off",
    dotSize: 10,
    paused: false,
    colors: {},
    rights: {},
    notifications: { result: true, blocker: true, approval: true },
  },
  capabilities: [
    {
      id: "chat.ask",
      title: "Frage stellen",
      app: "chat",
      effective: "auto",
      ceiling: "auto",
    },
  ],
};

const { ctx, page } = await fixture("owner", "graphit", 390, "de", {
  serviceWorkers: "block",
  reducedMotion: "reduce",
  isMobile: true,
  hasTouch: true,
  viewport: { width: 390, height: 844 },
});
await ctx.route("**/api/v1/services/state", (r) =>
  r.fulfill({ json: { agent: true } }),
);
await ctx.route("**/api/v1/personal-agent/**", (route) => {
  const part = new URL(route.request().url()).pathname.split(
    "/personal-agent/",
  )[1];
  if (part === "state") return route.fulfill({ json: state });
  if (part === "model/readiness")
    return route.fulfill({ json: { state: "ready", model: "Testmodell" } });
  return route.fulfill({
    json:
      part === "memory"
        ? { items: [] }
        : part === "skills"
          ? { skills: [] }
          : {},
  });
});
await page.goto(base + "/agent?chat=c1");
const scroller = page.locator(".pa-chat-scroll");
await page.locator(".pa-md table").first().waitFor({ timeout: 20000 });
await page.waitForTimeout(500);

await test("short table cells stay whole on one line; the table scrolls sideways", async () => {
  const cells = await page
    .locator(".pa-md table")
    .first()
    .evaluate((t) =>
      [...t.querySelectorAll("td, th")].map((c) => {
        const lh = parseFloat(getComputedStyle(c).lineHeight) || 20;
        const pad =
          parseFloat(getComputedStyle(c).paddingTop) +
          parseFloat(getComputedStyle(c).paddingBottom);
        return {
          text: c.textContent,
          lines: Math.round((c.getBoundingClientRect().height - pad) / lh),
        };
      }),
    );
  const rows = await page
    .locator(".pa-md table")
    .first()
    .evaluate((t) => t.rows.length);
  const tall = cells.filter((c) => c.lines > 1);
  // A row is as high as its tallest cell; with all short cells on one line no row is taller than one line.
  assert.deepEqual(
    tall.map((c) => c.text),
    [],
    "cells over more than one line",
  );
  assert.equal(rows, 4);
  const frame = await page
    .locator(".pa-md .pa-table")
    .first()
    .evaluate((f) => ({
      sw: f.scrollWidth,
      cw: f.clientWidth,
      ox: getComputedStyle(f).overflowX,
    }));
  assert.ok(
    frame.sw > frame.cw && frame.ox === "auto",
    "the wide table scrolls in its frame: " + JSON.stringify(frame),
  );
  const pageWide = await page.evaluate(
    () => document.documentElement.scrollWidth > innerWidth + 1,
  );
  assert.ok(!pageWide, "the page itself does not scroll sideways");
});

const grow = () =>
  page.evaluate(() => {
    const conv =
      document.querySelector(".pa-chat-scroll .pa-conversation") ??
      document.querySelector(".pa-chat-scroll");
    const p = document.createElement("p");
    p.textContent = "Neuer Schritt. ".repeat(40);
    p.style.margin = "0";
    conv.appendChild(p);
  });
const gap = () =>
  scroller.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight);

await test("the chat follows its end while it grows", async () => {
  await scroller.evaluate((el) => (el.scrollTop = el.scrollHeight));
  await page.waitForTimeout(100);
  for (let i = 0; i < 3; i++) {
    await grow();
    await page.waitForTimeout(150);
    assert.ok((await gap()) <= 2, "left behind the end: " + (await gap()));
  }
});

await test("scrolling up stops following; back at the end it follows again", async () => {
  await scroller.hover();
  await page.mouse.wheel(0, -600);
  await page.waitForTimeout(250);
  const before = await scroller.evaluate((el) => el.scrollTop);
  await grow();
  await page.waitForTimeout(150);
  const after = await scroller.evaluate((el) => el.scrollTop);
  assert.ok(
    Math.abs(after - before) <= 2,
    `moved while reading: ${before} → ${after}`,
  );
  assert.ok((await gap()) > 100, "still at the end");
  await scroller.evaluate((el) => el.scrollTo({ top: el.scrollHeight }));
  await page.waitForTimeout(250);
  await grow();
  await page.waitForTimeout(150);
  assert.ok(
    (await gap()) <= 2,
    "does not follow again at the end: " + (await gap()),
  );
});

await ctx.close();
await browser.close();
if (errors.length) console.log("page errors:", errors.slice(0, 5));
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);

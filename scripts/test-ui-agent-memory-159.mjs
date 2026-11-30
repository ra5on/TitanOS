// 1.59 (PLAN §145): "Gemerkt: …" with "Rückgängig" under an answer and the
// memory as single entries in the settings (von dir / vom Agenten, date,
// add, change, delete, search), at 1280 px and in a phone. Isolated
// fixtures only (the routes are a small fake here).
//   UI_URL=http://127.0.0.1:5293 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-memory-159.mjs
import assert from "node:assert/strict";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5293";
const browser = await playwright.chromium.launch({ headless: true });
const fixture = fixtureFactory(browser, []);
const { ctx, page } = await fixture("owner", "graphit", 1280, "de", {
  serviceWorkers: "block",
  reducedMotion: "reduce",
  viewport: { width: 1280, height: 860 },
});
const now = new Date().toISOString();
const caps = ["web.search", "web.read", "web.weather", "web.football"].map(
  (id) => ({
    id,
    title: id,
    app: "web",
    effective: "auto",
    ceiling: "auto",
    preferred: "auto",
  }),
);
const job = {
  id: "j1",
  request: {
    requestId: "r1",
    tool: "chat.ask",
    chatId: "c1",
    prompt: "Welches Spiel läuft heute?",
  },
  status: "done",
  phase: "done",
  created: now,
  updated: now,
  seen: true,
  result: {
    title: "Antwort",
    text: "Leverkusen spielt um 18 Uhr.\n\n_Nicht belegt: 18 Uhr – steht in keiner gelesenen Quelle. Bitte prüfen._",
    data: {
      plan: ["Spieltag abfragen", "Anstoßzeit nennen"],
      steps: [
        { tool: "web_search", detail: "Bundesliga heute", hits: 3 },
        {
          tool: "web_read",
          detail:
            "https://www.example-sport.test/bundesliga/spieltag/sehr-lange-adresse-die-umbrechen-muss",
          hits: -1,
          error: "the page answered 403",
        },
        { tool: "football", detail: "Leverkusen", hits: -1 },
      ],
      unproven: ["18 Uhr"],
      // 1.57 (§144): the time of each round and the thinking level.
      rounds: [12400, 48000, 9300],
      think: "high",
      remembered: [{ id: "m1", text: "VM homeassistant hat die IP 192.168.10.10" }],
    },
  },
};
let mem = [
  { id: "m1", text: "VM homeassistant hat die IP 192.168.10.10", from: "agent", created: now, updated: now },
  { id: "m2", text: "Ich wohne in 56170 Bendorf und mag kurze Antworten mit Tabellen, wenn es um Zahlen geht", from: "you", created: now, updated: now },
  { id: "m3", text: "Mama wohnt in Montabaur", from: "agent", created: now, updated: now },
  { id: "m4", text: "Router 192.168.10.1", from: "you", created: "", updated: "" },
  { id: "m5", text: "Verein: Mainz 05", from: "agent", created: now, updated: now },
];
const calls = [];
const state = {
  chats: [{ id: "c1", title: "Fußball", created: now }],
  jobs: [job],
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
const routines = [
  {
    id: "weather",
    title: "Wetter",
    titleEn: "Weather",
    steps: "1. Ort bestimmen\n2. weather aufrufen",
    stepsEn: "1.",
    on: true,
  },
  {
    id: "football",
    title: "Fußball",
    titleEn: "Football",
    steps: "1. Liga und Verein",
    stepsEn: "1.",
    on: true,
  },
];
let tuningSaved = null;
const tuning = {
  gpu: { name: "RTX 3060", total: 12 * 2 ** 30, free: 11 * 2 ** 30 },
  models: [
    {
      name: "gpt-oss:20b",
      levels: ["low", "medium", "high"],
      default: "medium",
      think: "",
      maxContext: 131072,
      context: 0,
      defaultContext: 16384,
      choices: [4096, 8192, 16384, 32768, 65536, 131072],
      suggest: 16384,
      size: 9 * 2 ** 30,
      kvPerToken: 49152,
    },
    {
      name: "llama3.1:8b",
      levels: [],
      default: "",
      think: "",
      maxContext: 8192,
      context: 0,
      defaultContext: 8192,
      choices: [4096, 8192],
      suggest: 8192,
    },
  ],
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
  if (part === "routines") return route.fulfill({ json: routines });
  if (part === "tuning") {
    if (req.method() === "PUT") tuningSaved = req.postDataJSON();
    return route.fulfill({ json: tuning });
  }
  if (part === "jobs/j1") return route.fulfill({ json: job });
  if (part === "memory") return route.fulfill({ json: { items: mem.map((e) => e.text), entries: mem } });
  if (part === "memory/entries" && req.method() === "POST") {
    mem.push({ id: "m" + (mem.length + 9), text: req.postDataJSON().text, from: "you", created: now, updated: now });
    return route.fulfill({ json: { entries: mem } });
  }
  if (part.startsWith("memory/entries/")) {
    const id = part.split("/").pop();
    calls.push(req.method() + " " + id);
    if (req.method() === "DELETE") mem = mem.filter((e) => e.id !== id);
    else mem = mem.map((e) => (e.id === id ? { ...e, text: req.postDataJSON().text } : e));
    return route.fulfill({ json: { entries: mem } });
  }
  if (part === "model/readiness")
    return route.fulfill({ json: { state: "ready", model: "m" } });
  if (part.startsWith("limits/"))
    return route.fulfill({ json: { rights: {}, defaults: {} } });
  if (part === "web") return route.fulfill({ json: { searx: "" } });
  return route.fulfill({
    json:
      part === "memory"
        ? { items: [] }
        : part === "skills"
          ? { skills: [] }
          : {},
  });
});
await ctx.route("**/api/v1/users", (r) =>
  r.fulfill({ json: [{ name: "alex", role: "owner" }] }),
);

// 1. Under the answer: "Gemerkt: …" and "Rückgängig".
await page.goto(base + "/agent?chat=c1");
await page.waitForTimeout(2500);
const chat = page.locator(".pa-nav").getByText("Fußball").first();
if (await chat.count()) await chat.click();
await page.waitForTimeout(800);
const kept = page.locator(".pa-kept").first();
await kept.waitFor({ timeout: 5000 });
assert.ok((await kept.innerText()).includes("Gemerkt: VM homeassistant hat die IP 192.168.10.10"), "no Gemerkt");
if (process.env.SHOT_DIR) await page.screenshot({ path: process.env.SHOT_DIR + "/159-gemerkt.png" });
await kept.locator("[data-kept-undo]").click();
await page.waitForTimeout(400);
assert.deepEqual(calls, ["DELETE m1"], "undo did not delete the entry");
assert.ok((await kept.innerText()).includes("Rückgängig gemacht"), "undo not said");
console.log("ok - Gemerkt with Rückgängig under the answer");

// 2. Settings › Gedächtnis: single entries.
await page.locator(".pa-nav").getByRole("button", { name: "Einstellungen", exact: true }).click();
await page.waitForTimeout(800);
await page.locator('details[data-section="memory"] summary').click();
const list = page.locator("[data-mem-list]");
await list.waitFor();
const text = await page.locator('details[data-section="memory"]').innerText();
for (const want of ["vom Agenten", "von dir", "Mama wohnt in Montabaur", "Hinzufügen"])
  assert.ok(text.includes(want), "missing: " + want);
await page.locator("[data-mem-new]").fill("Der Drucker heißt HP-Flur");
await page.locator("[data-mem-add]").click();
await page.waitForTimeout(300);
assert.ok(mem.some((e) => e.text === "Der Drucker heißt HP-Flur"), "not added");
await page.locator('[data-mem-entry="agent"] [data-mem-delete]').first().click();
await page.locator("[data-mem-delete-confirm]").waitFor();
assert.equal(await page.locator("[role=dialog] input[type=text], dialog input[type=text]").count(), 0, "a name to type");
await page.locator("[data-mem-delete-confirm]").click();
await page.waitForTimeout(300);
const cut = await page.evaluate(cutTextIn);
assert.deepEqual(cut, [], "cut text");
await page.locator('details[data-section="memory"]').scrollIntoViewIfNeeded();
if (process.env.SHOT_DIR) await page.screenshot({ path: process.env.SHOT_DIR + "/159-gedaechtnis.png" });
console.log("ok - the memory as single entries");

// 3. The phone.
await page.setViewportSize({ width: 390, height: 844 });
await page.waitForTimeout(600);
const cutPhone = await page.evaluate(cutTextIn);
assert.deepEqual(cutPhone, [], "phone: cut text");
await page.locator('details[data-section="memory"]').scrollIntoViewIfNeeded();
if (process.env.SHOT_DIR) await page.screenshot({ path: process.env.SHOT_DIR + "/159-gedaechtnis-handy.png" });
console.log("ok - the memory on the phone");
await browser.close();

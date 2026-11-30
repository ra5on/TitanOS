// 1.54 (PLAN §142/§143): the steps of an answer under "Details", the
// group "Antworten" (sources, profile, Abläufe), the model settings for
// the whole NAS and the draggable list of chats. Isolated fixtures only.
//   UI_URL=http://127.0.0.1:5293 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-answers-154.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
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
    },
  },
};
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

// 1. Details shows plan, steps with hits and the failed page in words.
await page.goto(base + "/agent?chat=c1");
await page.waitForTimeout(2500);
const chat = page.locator(".pa-nav").getByText("Fußball").first();
if (await chat.count()) await chat.click();
await page.waitForTimeout(800);
await page.locator(".pa-details").first().click();
await page.waitForTimeout(800);
const steps = page.locator(".pa-answer-steps");
await steps.waitFor({ timeout: 5000 });
const text = await steps.innerText();
for (const want of [
  "Plan",
  "Spieltag abfragen",
  "Im Netz suchen",
  "3 Treffer",
  "nicht gelungen: die Seite antwortete mit 403",
  "Fußball (OpenLigaDB)",
  "Nicht belegt: 18 Uhr",
  "Dauer",
  "Runde 1: 12 s",
  "Runde 3: 9,3 s",
  "zusammen 70 s, Denkstufe Hoch",
  "Für einfache Fragen reicht „Mittel“",
])
  assert.ok(text.includes(want), "missing in Details: " + want + "\n" + text);
const overflow = await steps.evaluate((el) =>
  [...el.querySelectorAll("*")].some(
    (e) =>
      e.scrollWidth > e.clientWidth + 1 &&
      getComputedStyle(e).overflowX !== "auto",
  ),
);
assert.equal(overflow, false, "a step overflows");
if (process.env.SHOT_DIR)
  await page.screenshot({ path: process.env.SHOT_DIR + "/154-details.png" });
console.log("ok - Details shows plan, steps and the unproven value");

// 2. The list of chats can be dragged wider and reset.
const nav = page.locator(".pa-nav");
const w0 = (await nav.boundingBox()).width;
const h = await page.locator(".pa-nav-resize").boundingBox();
await page.mouse.move(h.x + h.width / 2, h.y + 200);
await page.mouse.down();
await page.mouse.move(h.x + 130, h.y + 200, { steps: 6 });
await page.mouse.up();
await page.waitForTimeout(300);
const w1 = (await nav.boundingBox()).width;
assert.ok(w1 > w0 + 80, `not wider: ${w0} → ${w1}`);
await page.locator(".pa-nav-resize").dblclick();
await page.waitForTimeout(300);
assert.ok(
  Math.abs((await nav.boundingBox()).width - w0) < 3,
  "double click did not reset",
);
await page.locator(".pa-nav-resize").focus();
await page.keyboard.press("ArrowRight");
await page.keyboard.press("ArrowRight");
await page.waitForTimeout(200);
assert.ok((await nav.boundingBox()).width > w0 + 20, "keys do not widen");
console.log("ok - the list of chats is dragged, keyed and reset");

// 3. Settings › Antworten: sources, profile, Abläufe.
await page
  .locator(".pa-nav")
  .getByRole("button", { name: "Einstellungen", exact: true })
  .click();
await page.waitForTimeout(800);
if (process.env.SHOT_DIR)
  await page.screenshot({
    path: process.env.SHOT_DIR + "/154-settings-nav.png",
  });
await page.locator('details[data-section="answers"] summary').click();
await page.waitForTimeout(500);
const answers = page.locator('details[data-section="answers"]');
const at = await answers.innerText();
for (const want of [
  "Übereinstimmende Quellen",
  "Was der Agent über dich weiß",
  "Abläufe",
  "Wetter",
  "2. weather aufrufen",
])
  assert.ok(at.includes(want), "missing in Antworten: " + want);
await answers.locator("select").first().selectOption("3");
await page.waitForTimeout(400);
assert.equal(state.settings.sources, 3, "sources not saved");
await answers.locator('input[type="text"]').first().fill("56170");
await answers.getByRole("button", { name: "Speichern" }).click();
await page.waitForTimeout(400);
assert.equal(state.settings.profile?.place, "56170", "profile not saved");
await answers.locator('input[type="checkbox"]').first().uncheck();
await page.waitForTimeout(400);
assert.equal(
  state.settings.routinesOff?.weather,
  true,
  "Ablauf not switched off",
);
await answers.scrollIntoViewIfNeeded();
if (process.env.SHOT_DIR)
  await answers.screenshot({
    path: process.env.SHOT_DIR + "/154-antworten.png",
  });
console.log("ok - Antworten saves sources, profile and Abläufe");

// 4. Einstellungen › Agent: model per NAS, with suggestion and warning.
await page.goto(base + "/settings/agent");
await page.waitForTimeout(2500);
const group = page.locator("#model-tuning, [id='model-tuning']").first();
const gt = await page.locator("body").innerText();
for (const want of [
  "Modell",
  "gpt-oss:20b",
  "Denkstufe",
  "vom Modell nicht unterstützt",
  "RTX 3060",
])
  assert.ok(gt.includes(want), "missing on the admin page: " + want);
const thinkText = await page
  .locator('select[id="pa-think-gpt-oss:20b"]')
  .innerText();
assert.ok(
  /Standard · Mittel/.test(thinkText) && /Hoch/.test(thinkText),
  "levels: " + thinkText,
);
const ctxSel = page.locator('select[id="pa-context-gpt-oss:20b"]');
assert.ok(
  (await ctxSel.innerText()).includes("16.384 · Vorschlag"),
  "no suggestion",
);
await ctxSel.selectOption("65536");
await page.waitForTimeout(200);
assert.ok(
  (await page.locator("body").innerText()).includes("Größer als der Vorschlag"),
  "no warning",
);
await page.locator('select[id="pa-think-gpt-oss:20b"]').selectOption("high");
await page
  .locator(".pa-tuning-model")
  .first()
  .locator("xpath=following::button[normalize-space()='Speichern'][1]")
  .click();
await page.waitForTimeout(500);
assert.deepEqual(tuningSaved, {
  model: "gpt-oss:20b",
  think: "high",
  context: 65536,
});
void group;
if (process.env.SHOT_DIR)
  await page.screenshot({
    path: process.env.SHOT_DIR + "/154-modell.png",
    fullPage: true,
  });
console.log(
  "ok - the model settings save level and window with a warning above the suggestion",
);
await browser.close();

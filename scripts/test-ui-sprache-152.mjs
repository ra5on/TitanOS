// 1.52 Einstellungen › Sprache (PLAN §138-2, decisions of the owner of
// 29.11.2026): one app per direction for the whole NAS, chosen from the
// speech apps found (Whisper (Wyoming); Piper (Wyoming) or Phonon), as an
// iOS list with a tick; each app says its state in a word with a symbol;
// "App installieren" for an app that is missing; Phonon says that it loads
// its model from the internet and whether its Hugging Face token is there
// (never the token); the move from the managed services; models, voices,
// the graphics card and Home Assistant as before. Replaces
// test-ui-speech.mjs (0.84).
// At 1100, 520 and 390 px, light and graphite: nothing sideways, no text
// cut, no word broken, contrast at least 4.5:1, every row of a group in its
// block. Isolated API data only: no request reaches a NAS, Docker or
// Hugging Face.
//   TMPDIR=/run/user/1000/t UI_URL=http://127.0.0.1:5291 UI_ENGINE=chromium \
//   PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-sprache-152.mjs
// UI_SHOTS=<folder> also saves screenshots.
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5291";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const shots = process.env.UI_SHOTS || "";
if (shots) await mkdir(shots, { recursive: true });
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const create = fixtureFactory(browser, errors);
const GB = 1e9;
const MB = 1e6;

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

/** A NAS after the move: Whisper (Wyoming) chosen and running, Piper and Phonon installed. */
function moved() {
  return {
    settings: {
      enabled: false,
      volume: "Data",
      device: "0000:01:00.0",
      whisperModel: "large-v3-turbo",
      language: "de",
      voice: "de_DE-thorsten-high",
      speed: 1,
      reach: "ha",
      agent: true,
      sttApp: "whisper-wyoming",
      ttsApp: "piper-wyoming",
    },
    status: {
      available: true,
      whisper: {
        phase: "running",
        port: 10300,
        listening: true,
        version: "",
        source: "app",
        app: "whisper-wyoming",
        engine: "whisper",
        seen: { at: "2026-11-29T13:32:00Z", from: "192.168.10.40", ok: true },
      },
      piper: { phase: "running", port: 10200, listening: true, version: "", source: "app", app: "piper-wyoming", engine: "piper" },
      apps: [
        { name: "whisper-wyoming", role: "stt", engine: "whisper", running: true },
        { name: "piper-wyoming", role: "tts", engine: "piper", running: true },
        { name: "phonon", role: "tts", engine: "phonon", running: false, token: false, internet: true },
      ],
    },
    jobs: { "model/small": { done: 300 * MB, total: 486 * MB } },
    devices: [
      { id: "0000:01:00.0", title: "NVIDIA GeForce RTX 3060", available: true, memoryUsedBytes: 9.4 * GB, memoryTotalBytes: 12 * GB },
      { id: "0000:02:00.0", title: "NVIDIA GeForce GTX 1650", available: false, reason: "vm" },
    ],
    models: [
      { id: "large-v3-turbo", bytes: 1622 * MB, vramBytes: 2700 * MB, recommended: true, installed: true },
      { id: "large-v3", bytes: 3091 * MB, vramBytes: 4400 * MB, installed: true },
      { id: "medium", bytes: 1531 * MB, installed: false },
      { id: "small", bytes: 486 * MB, installed: false },
      { id: "base", bytes: 148 * MB, installed: false },
      { id: "tiny", bytes: 78 * MB, installed: false },
    ],
    voices: [
      { id: "de_DE-thorsten-high", name: "thorsten", language: "de_DE", languageName: "Deutsch", country: "Germany", quality: "high", speakers: 1, bytes: 114 * MB, installed: true },
      { id: "de_DE-thorsten-medium", name: "thorsten", language: "de_DE", languageName: "Deutsch", country: "Germany", quality: "medium", speakers: 1, bytes: 63 * MB, installed: true },
      { id: "de_DE-kerstin-low", name: "kerstin", language: "de_DE", languageName: "Deutsch", country: "Germany", quality: "low", speakers: 1, bytes: 63 * MB, installed: false },
      { id: "en_US-amy-medium", name: "amy", language: "en_US", languageName: "English", country: "United States", quality: "medium", speakers: 1, bytes: 63 * MB, installed: false },
    ],
    volumes: ["Data", "Fast"],
    hosts: [
      { kind: "lan", host: "192.168.10.20" },
      { kind: "tailscale", host: "titan.tail1a2b3.ts.net" },
    ],
  };
}

/** A NAS of 1.51: the managed services run, no speech app is installed. */
function managed() {
  const d = moved();
  d.settings = { ...d.settings, enabled: true, sttApp: "", ttsApp: "" };
  d.status.whisper = { phase: "running", port: 10300, listening: true, version: "v3.8.1-ls13", source: "managed" };
  d.status.piper = { phase: "running", port: 10200, listening: true, version: "2.5.3-ls138", source: "managed" };
  d.status.apps = [];
  return d;
}

async function open(width, theme, data, locale = "de") {
  const phone = width < 500;
  const made = await create("owner", theme, width, locale, phone ? { isMobile: true, hasTouch: true, viewport: { width, height: 844 } } : { viewport: { width, height: 1000 } });
  const seen = [];
  await made.ctx.route("**/api/v1/speech**", async (route) => {
    const url = new URL(route.request().url());
    const p = url.pathname.slice(7);
    const method = route.request().method();
    let body = null;
    try {
      body = route.request().postDataJSON();
    } catch {
      // a request without a body
    }
    if (method !== "GET") seen.push({ method, p, body });
    if (p === "/speech" && method === "GET") return route.fulfill({ json: data });
    if (p === "/speech/settings") {
      data.settings = body;
      return route.fulfill({ json: body });
    }
    if (p === "/speech/migrate") {
      data.status.migration = { state: "running", step: "install" };
      return route.fulfill({ status: 202, body: "" });
    }
    if (p === "/speech/download" && method === "POST") {
      data.jobs[`${body.kind}/${body.id}`] = { done: 0, total: 63 * MB };
      return route.fulfill({ status: 202, body: "" });
    }
    if (p === "/speech/download" && method === "DELETE") {
      delete data.jobs[`${body.kind}/${body.id}`];
      return route.fulfill({ status: 204, body: "" });
    }
    return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "fixture" } } });
  });
  await made.page.goto(base + "/settings/speech");
  await made.page.locator(".srow-title", { hasText: "large-v3-turbo" }).first().waitFor({ timeout: 20000 });
  return { ...made, seen, data };
}

/** Words of four or more letters on two lines (no hyphen), as test-ui-word-breaks. */
function brokenWords() {
  const found = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  let node;
  while ((node = walker.nextNode())) {
    const el = node.parentElement;
    if (!el || el.closest("script,style,code,pre,.mono,input,textarea,select,option")) continue;
    const style = getComputedStyle(el);
    if (style.visibility === "hidden" || style.display === "none") continue;
    for (const m of node.textContent.matchAll(/[\p{L}\p{N}]{4,}/gu)) {
      const range = document.createRange();
      range.setStart(node, m.index);
      range.setEnd(node, m.index + m[0].length);
      const tops = new Set([...range.getClientRects()].filter((r) => r.width > 0).map((r) => Math.round(r.top)));
      if (tops.size > 1) found.push(`${m[0]} <${el.tagName.toLowerCase()} class="${el.className}">`);
    }
  }
  return found;
}
function sideways() {
  const out = [];
  const d = document.documentElement;
  if (d.scrollWidth > d.clientWidth + 1) out.push(`page ${d.scrollWidth - d.clientWidth} px`);
  for (const el of document.querySelectorAll("main *")) {
    if (el.closest("pre, textarea, table, code")) continue;
    const r = el.getBoundingClientRect();
    if (r.width > 0 && r.right > d.clientWidth + 1) out.push(`${el.tagName.toLowerCase()}.${el.className} sticks out`);
  }
  return out.slice(0, 8);
}
function lonelyRows() {
  return [...document.querySelectorAll("main .sgroup .srow")]
    .filter((row) => {
      const parent = row.parentElement;
      if (parent.classList.contains("sgroup") || parent.closest(".srow")) return false;
      if (parent.classList.contains("srow-pass")) return false;
      return parent.closest(".sgroup") && !parent.closest(".srow-block, dialog");
    })
    .map((row) => row.querySelector(".srow-title")?.textContent.trim() ?? row.className);
}
/** The lowest contrast of the text of every element matching selector. */
const contrasts = (page, selector) =>
  page.locator(selector).evaluateAll((els) => {
    const rgb = (c) => {
      const n = (c.match(/[\d.]+/g) ?? []).slice(0, 4).map(Number);
      if (!c.startsWith("color(srgb")) return n;
      return n.map((v, i) => (i < 3 ? v * 255 : v));
    };
    const lum = ([r, g, b]) => {
      const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    const painted = (c) => c.length >= 3 && (c.length < 4 || c[3] > 0.5);
    return els
      .filter((el) => el.getBoundingClientRect().width > 0 && el.textContent.trim())
      .map((el) => {
        const fg = rgb(getComputedStyle(el).color);
        let bg = null;
        for (let n = el; n && !bg; n = n.parentElement) {
          const c = rgb(getComputedStyle(n).backgroundColor);
          if (painted(c)) bg = c;
        }
        if (!bg) bg = getComputedStyle(document.documentElement).colorScheme.includes("dark") ? [0, 0, 0] : [255, 255, 255];
        const [a, b] = [lum(fg), lum(bg)].sort((x, y) => y - x);
        return { text: el.textContent.trim().slice(0, 40), ratio: (a + 0.05) / (b + 0.05) };
      });
  });
async function checkLook(page, label) {
  assert.deepEqual(await page.evaluate(sideways), [], `${label}: sideways`);
  assert.deepEqual(await page.evaluate(cutTextIn), [], `${label}: cut text`);
  assert.deepEqual(await page.evaluate(brokenWords), [], `${label}: broken words`);
  assert.deepEqual(await page.evaluate(lonelyRows), [], `${label}: rows outside their block`);
  for (const selector of ["main .state", "main .srow-title", "main .srow-desc", "main .sgroup-title", "main a.btn", "main .notice-warn"]) {
    for (const { text, ratio } of await contrasts(page, selector))
      assert.ok(ratio >= 4.5, `${label}: contrast of ${selector} „${text}“ ${ratio.toFixed(2)} < 4.5`);
  }
}
const pick = (page, name) => page.locator("label.pick", { has: page.locator(".srow-title", { hasText: new RegExp(`^${name}$`) }) });
const row = (page, title) => page.locator(".srow", { has: page.locator(".srow-title", { hasText: new RegExp(`^${title}`) }) });
const sent = (seen, method, p) => seen.filter((s) => s.method === method && s.p === p);

// ---------- after the move: the choice, states, Phonon ----------
await test("Wahl je Richtung mit Haken, Zustand als Wort, Phonon mit Schlüssel-Hinweis", async () => {
  const { ctx, page, seen, data } = await open(1100, "hell", moved());
  await page.getByRole("heading", { level: 1, name: /^Spracheingabe und Sprachausgabe$/ }).first().waitFor();
  const stt = page.getByRole("radiogroup", { name: "App für Sprache zu Text" });
  const tts = page.getByRole("radiogroup", { name: "App für Text zu Sprache" });
  // Speech to text: none or Whisper (Wyoming), which is chosen and running.
  assert.equal(await stt.getByRole("radio").count(), 2);
  assert.ok(await stt.getByRole("radio").nth(1).isChecked(), "Whisper (Wyoming) chosen");
  const whisper = pick(page, "Whisper \\(Wyoming\\)");
  assert.match(await whisper.textContent(), /Ohne Internet.*Läuft/s);
  assert.equal(await whisper.locator(".tick svg").count(), 1, "the tick of the chosen app");
  // Text to speech: none, Piper (Wyoming), Phonon – Speaches is never on offer.
  assert.equal(await tts.getByRole("radio").count(), 3);
  assert.equal(await page.getByText(/Speaches/).count(), 0);
  const phonon = pick(page, "Phonon");
  assert.match(await phonon.textContent(), /Lädt sein Modell selbst von Hugging Face.*Gestoppt/s);
  assert.equal(await phonon.locator(".tick svg").count(), 0);
  // The token: the hint and a link to the app, never a field for it.
  const token = row(page, "Deutsche Stimme braucht einen Hugging-Face-Schlüssel");
  assert.match(await token.textContent(), /Englisch geht ohne/);
  assert.equal(await token.getByRole("link", { name: "App öffnen" }).getAttribute("href"), "/docker/apps/phonon");
  assert.equal(await page.locator("main input[type=password], main input[name*=token i]").count(), 0);
  await checkLook(page, "1100 hell");
  if (shots) await page.screenshot({ path: `${shots}/01-sprache-1100-hell.png`, fullPage: true });

  // Choosing Phonon sends only the app; Phonon's language appears, the Piper voices go.
  await phonon.click();
  await page.waitForTimeout(300);
  assert.equal(sent(seen, "PUT", "/speech/settings").at(-1).body.ttsApp, "phonon");
  assert.equal(sent(seen, "PUT", "/speech/settings").at(-1).body.sttApp, "whisper-wyoming");
  data.status.piper = { ...data.status.piper, app: "phonon", engine: "phonon", phase: "starting" };
  await page.reload();
  await page.getByRole("combobox", { name: "Sprache von Phonon" }).waitFor();
  assert.equal(await page.locator(".srow-title", { hasText: /^thorsten/ }).count(), 0);
  await page.getByRole("combobox", { name: "Sprache von Phonon" }).selectOption("en");
  await page.waitForTimeout(300);
  assert.equal(sent(seen, "PUT", "/speech/settings").at(-1).body.phononLanguage, "en");
  assert.match(await row(page, "In Home Assistant einrichten").textContent(), /Port 10200 geht an die gewählte App: Phonon/);
  // Keyboard: the radios of a direction take the arrows.
  await stt.getByRole("radio").nth(1).focus();
  await page.keyboard.press("ArrowUp");
  await page.waitForTimeout(300);
  assert.equal(sent(seen, "PUT", "/speech/settings").at(-1).body.sttApp, "");
  // The volume stays while an app uses it.
  assert.ok(await page.getByRole("combobox", { name: "Modelle liegen auf" }).isDisabled());
  await ctx.close();
});

await test("Modelle, Stimmen, Rechnen auf und Home Assistant wie bisher", async () => {
  const { ctx, page, seen } = await open(1100, "graphit", moved());
  const device = row(page, "Rechnen auf");
  assert.match(await device.textContent(), /RTX 3060.*9,4 GB von 12 GB belegt · 2,6 GB frei.*GTX 1650.*an eine VM durchgereicht.*Prozessor/s);
  assert.ok(await device.getByRole("radio").nth(1).isDisabled(), "a GPU of a VM");
  await device.getByRole("radio").nth(2).check();
  await page.waitForTimeout(300);
  assert.equal(sent(seen, "PUT", "/speech/settings").at(-1).body.device, "cpu");
  assert.match(await row(page, "large-v3-turbo").textContent(), /Aktiv/);
  assert.match(await row(page, "small").textContent(), /61 %/);
  await row(page, "\\s*large-v3\\s*$").getByRole("button", { name: "Aktivieren" }).click();
  await page.waitForTimeout(300);
  assert.equal(sent(seen, "PUT", "/speech/settings").at(-1).body.whisperModel, "large-v3");
  await row(page, "medium").getByRole("button", { name: "Herunterladen" }).click();
  await row(page, "medium").getByRole("button", { name: "Abbrechen" }).waitFor();
  assert.deepEqual(sent(seen, "POST", "/speech/download").at(-1).body, { kind: "model", id: "medium" });
  await row(page, "thorsten \\(hoch\\)").getByRole("button", { name: "Hörprobe von thorsten" }).waitFor();
  const ha = row(page, "In Home Assistant einrichten");
  assert.match(await ha.textContent(), /Port\s*10300.*Port 10300 geht an die gewählte App: Whisper \(Wyoming\).*Zuletzt verbunden.*192\.168\.10\.40/s);
  await checkLook(page, "1100 graphit");
  if (shots) await page.screenshot({ path: `${shots}/02-sprache-1100-graphit.png`, fullPage: true });
  await ctx.close();
});

// ---------- before the move: managed services, no app, the button ----------
await test("Bisherige Dienste laufen, Umzug mit einem Klick, Apps installieren", async () => {
  const { ctx, page, seen, data } = await open(1100, "hell", managed());
  const migrate = row(page, "Bisherige Sprachdienste laufen noch");
  assert.match(await migrate.textContent(), /Die Dateien bleiben, wo sie sind.*10300 und 10200 bleiben/s);
  const stt = page.getByRole("radiogroup", { name: "App für Sprache zu Text" });
  assert.match(await pick(page, "Bisheriger Dienst").first().textContent(), /bis zum Umzug.*Läuft/s);
  assert.ok(await stt.getByRole("radio").first().isChecked());
  // Every missing app has its way to the app store.
  for (const [title, id] of [["Whisper \\(Wyoming\\) ist nicht installiert", "whisper-wyoming"], ["Piper \\(Wyoming\\) ist nicht installiert", "piper-wyoming"], ["Phonon ist nicht installiert", "phonon"]])
    assert.equal(await row(page, title).getByRole("link", { name: "App installieren" }).getAttribute("href"), `/apps/install/titanos/${id}`);
  assert.match(await row(page, "Phonon ist nicht installiert").textContent(), /Internet/);
  await checkLook(page, "managed 1100");
  // One click, no dialog; the page follows the move.
  await migrate.getByRole("button", { name: "Zu Apps umziehen" }).click();
  await page.getByRole("status").filter({ hasText: "Die Apps werden installiert" }).waitFor();
  assert.equal(sent(seen, "POST", "/speech/migrate").length, 1);
  assert.equal(await page.getByRole("dialog").count(), 0);
  assert.ok(await migrate.getByRole("button", { name: "Zu Apps umziehen" }).isDisabled());
  // A failed move says why, the services run on.
  data.status.migration = { state: "failed", error: "piper-wyoming could not be set up: pull access denied" };
  await page.reload();
  await page.getByText(/Der Umzug hat nicht geklappt; die bisherigen Dienste laufen weiter\. Grund: piper-wyoming/).waitFor();
  await checkLook(page, "failed move 1100");
  if (shots) await page.screenshot({ path: `${shots}/03-sprache-umzug.png`, fullPage: true });
  await ctx.close();
});

await test("Von Hand verändert und noch nicht eingerichtet: Wort, Symbol, Erklärung", async () => {
  const d = moved();
  d.status.apps[0].problem = "network";
  d.status.apps[1].problem = "setup";
  d.status.whisper = { ...d.status.whisper, phase: "refused", message: "network" };
  d.settings.ttsApp = "";
  const { ctx, page } = await open(520, "graphit", d);
  const whisper = pick(page, "Whisper \\(Wyoming\\)");
  assert.match(await whisper.textContent(), /Weg ins Internet oder einen offenen Port.*Nicht freigegeben/s);
  assert.equal(await whisper.locator(".state svg").count(), 1, "a symbol beside the word");
  assert.match(await pick(page, "Piper \\(Wyoming\\)").textContent(), /Beim Auswählen trägt TitanOS.*Noch nicht eingerichtet/s);
  await checkLook(page, "520 graphit");
  if (shots) await page.screenshot({ path: `${shots}/04-sprache-520.png`, fullPage: true });
  await ctx.close();
});

for (const [theme, data] of [["hell", moved], ["graphit", managed]]) {
  await test(`Handy 390 px ${theme}`, async () => {
    const { ctx, page } = await open(390, theme, data());
    await page.getByRole("radiogroup", { name: "App für Text zu Sprache" }).waitFor();
    await checkLook(page, `390 ${theme}`);
    if (shots) await page.screenshot({ path: `${shots}/05-sprache-390-${theme}.png`, fullPage: true });
    await ctx.close();
  });
}

await test("English 520 px", async () => {
  const { ctx, page } = await open(520, "hell", moved(), "en");
  await page.getByRole("radiogroup", { name: "App for text to speech" }).waitFor();
  await page.getByText("A German voice needs a Hugging Face token").waitFor();
  await checkLook(page, "520 en");
  await ctx.close();
});

assert.deepEqual(errors, [], "console errors");
await browser.close();
if (failed) {
  console.log(`${failed} failed`);
  process.exit(1);
}
console.log("Sprache 1.52 UI ok");

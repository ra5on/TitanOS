// 2.02 (owner 10.12.2026): the rights of Nod as rows "Nie | Nachfragen |
// Automatisch" per area and kind of action, in Einstellungen › Nod (the
// person's choice) and in Benutzer › Konto › Eigener Nod (the
// administrator's ceiling), on a desktop and on a phone (390 px), German and
// English, with isolated API data only (nothing reaches a NAS):
//   1. Einstellungen › Nod: one row per action with three levels; locked
//      levels show a lock and a line of text; "Alles auf" sets every action
//      as far as allowed; a choice sends the stored choices of the other
//      rows unchanged (also those hidden behind "Lesen: Nie");
//   2. Benutzer › Konto › Eigener Nod › Rechte von Nod: the same rows as the
//      ceiling, saved as {max: {"area:action": level}};
//   3. no text is cut off, nothing is wider than the screen.
// PHASE=before only takes the screenshots (for the old pages).
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5173 node scripts/test-ui-nod-rechte.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5173";
const phase = process.env.PHASE || "after";
const out = process.env.UI_OUTPUT || "out/validation/nod-rechte";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);
const check = phase !== "before";

const phoneOpts = (width) => ({
  isMobile: true,
  hasTouch: true,
  deviceScaleFactor: 2,
  viewport: { width, height: 844 },
});
const views = [
  ["desktop", 1280, false],
  ["phone", 390, true],
];
const langs = ["de", "en"];

// One action: choice is what applies now, max the administrator's
// ceiling, pick the person's own (stored) choice.
const act = (id, choice, max, pick = choice) => ({ id, choice, max, pick });
const areas = () => [
  { id: "files", write: true, ceiling: "write", actions: [act("read", "auto", "auto"), act("write", "ask", "auto"), act("delete", "ask", "auto")] },
  // Sending at most ask: the person's "auto" is kept, but ask applies.
  { id: "mail", write: true, ceiling: "write", actions: [act("read", "auto", "auto"), act("write", "ask", "auto"), act("send", "ask", "ask", "auto"), act("delete", "ask", "auto")] },
  // The administrator allows reading only.
  { id: "calendar", write: true, ceiling: "read", off: [], actions: [act("read", "auto", "auto"), act("write", "never", "never", "ask"), act("send", "never", "never", "ask"), act("delete", "never", "never", "ask")] },
  // The person switched reading off: the rest is never, its picks stay.
  { id: "contacts", write: true, ceiling: "write", actions: [act("read", "never", "auto"), act("write", "never", "auto", "ask"), act("delete", "never", "auto", "ask")] },
  { id: "notify", write: true, ceiling: "write", actions: [act("send", "ask", "auto")] },
  { id: "web", write: false, ceiling: "read", actions: [act("read", "auto", "auto")] },
  { id: "docker", admin: true, write: true, ceiling: "write", actions: [act("read", "auto", "auto"), act("write", "ask", "ask")] },
];
const channel = { current: "0.10.11", pinned: "0.10.11", auto: false, checked: "2026-12-10T11:00:00Z" };
const nodInfo = {
  available: true,
  ready: true,
  version: "0.10.11",
  mcp: true,
  docker: true,
  proxy: true,
  channel,
  accounts: [{ user: "sam" }],
  ollama: { network: "ollama_default", host: "ollama-ollama-1" },
  nod: { state: "running", version: "0.10.11", update: false, model: { kind: "url", url: "http://192.168.10.5:11434", model: "gpt-oss:20b" } },
};
const text = {
  de: {
    mine: "Rechte deines Nod",
    mail: "Mail",
    send: "Senden",
    read: "Lesen",
    write: "Ändern",
    never: "Nie",
    ask: "Nachfragen",
    auto: "Automatisch",
    all: "Alles auf",
    rights: "Rechte von Nod",
    docker: "Docker (Apps und Container)",
    calendar: "Kalender",
    locked: "Vom Administrator gesperrt",
    atMost: "Höchstens Nachfragen",
    needsRead: "Erst Lesen erlauben",
    own: "Eigener Nod",
    mailOn: "Mail an",
  },
  en: {
    mine: "Rights of your Nod",
    mail: "Mail",
    send: "Send",
    read: "Read",
    write: "Change",
    never: "Never",
    ask: "Ask",
    auto: "Automatic",
    all: "Set all to",
    rights: "Rights of Nod",
    docker: "Docker (apps and containers)",
    calendar: "Calendar",
    locked: "Locked by the administrator",
    atMost: "Ask at most",
    needsRead: "Allow reading first",
    own: "Own Nod",
    mailOn: "Mail on",
  },
};

// Nothing cut off: no element of the region is wider than the screen, no
// text overflows its box.
async function noClipping(page, selector, label) {
  const bad = await page.evaluate((selector) => {
    const root = document.querySelector(selector);
    if (!root) return ["missing " + selector];
    const out = [];
    if (document.documentElement.scrollWidth > innerWidth + 1) out.push("page wider than the screen");
    for (const el of root.querySelectorAll("*")) {
      const r = el.getBoundingClientRect();
      if (!r.width) continue;
      if (r.right > innerWidth + 1 || r.left < -1) out.push("outside: " + el.tagName + " " + (el.textContent || "").trim().slice(0, 40));
      const s = getComputedStyle(el);
      if (el.children.length === 0 && (el.textContent || "").trim() && s.overflowX !== "visible" && el.scrollWidth > el.clientWidth + 1)
        out.push("cut: " + (el.textContent || "").trim().slice(0, 40));
      if (s.textOverflow === "ellipsis" && el.scrollWidth > el.clientWidth + 1) out.push("ellipsis: " + (el.textContent || "").trim().slice(0, 40));
    }
    return out;
  }, selector);
  assert.deepEqual(bad, [], label + ": nothing cut off");
}

// 1. Einstellungen › Nod.
for (const lang of langs) {
  const L = text[lang];
  for (const [label, width, phone] of views) {
    const name = `${phase}-${label}-${lang}`;
    const { page } = await create("owner", "graphit", width, lang, phone ? phoneOpts(width) : {});
    const put = [];
    await page.route(/\/api\/v1\/nod\/rights$/, (r) => {
      if (r.request().method() === "PUT") put.push(r.request().postDataJSON());
      r.fulfill({ json: { areas: areas(), nod: true } });
    });
    await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
    await page.goto(base + "/settings/nod");
    await page.getByRole("heading", { name: L.mine }).waitFor();
    await page.waitForTimeout(400);
    await page.locator("#nod-mine").first().screenshot({ path: `${out}/${name}-settings-nod.png` }).catch(() => page.screenshot({ path: `${out}/${name}-settings-nod.png`, fullPage: true }));
    if (check) {
      const mine = page.locator("[data-nod-mine]");
      // Three levels per row, the locked ones disabled with a lock and text.
      const send = mine.getByRole("radiogroup", { name: `${L.mail}: ${L.send}` });
      assert.deepEqual(await send.getByRole("radio").allTextContents(), [L.never, L.ask, L.auto].map((s) => s), name + ": three levels");
      assert.equal(await send.getByRole("radio", { name: L.ask }).getAttribute("aria-checked"), "true", name + ": ask applies");
      assert.equal(await send.getByRole("radio", { name: L.auto }).isDisabled(), true, name + ": auto locked");
      await mine.locator('#nod-mine-mail-send').getByText(L.atMost).waitFor();
      await mine.locator('#nod-mine-calendar-write').getByText(L.locked).waitFor();
      await mine.locator('#nod-mine-contacts-write').getByText(L.needsRead).waitFor();
      assert.equal(await mine.locator('#nod-mine-calendar-write [data-lock]').count() > 0, true, name + ": lock icon");
      assert.equal(await mine.locator('input[type="checkbox"]').count(), 0, name + ": no check boxes");
      await noClipping(page, "[data-nod-mine]", name);
      // A choice: the other rows keep their stored choices.
      await mine.getByRole("radiogroup", { name: `${L.mail}: ${L.read}` }).getByRole("radio", { name: L.ask }).click();
      await page.waitForTimeout(300);
      assert.equal(put.length, 1, name + ": choice saved");
      assert.equal(put[0].choices["mail:read"], "ask");
      assert.equal(put[0].choices["mail:send"], "auto", name + ": stored auto under the ceiling kept");
      assert.equal(put[0].choices["contacts:write"], "ask", name + ": pick behind Lesen: Nie kept");
      assert.equal(put[0].choices["calendar:write"], "ask", name + ": pick under never kept");
      // Alles auf Automatisch: as far as allowed.
      await page.getByRole("radiogroup", { name: L.all }).getByRole("radio", { name: L.auto }).click();
      await page.waitForTimeout(300);
      assert.equal(put.length, 2, name + ": all saved");
      const all = put[1].choices;
      assert.equal(all["files:delete"], "auto");
      assert.equal(all["mail:send"], "ask", name + ": at most ask");
      assert.equal(all["docker:write"], "ask");
      assert.equal(all["calendar:write"], "ask", name + ": locked rows keep their pick");
      assert.equal(all["contacts:read"], "auto");
      // Alles auf Nie.
      await page.getByRole("radiogroup", { name: L.all }).getByRole("radio", { name: L.never }).click();
      await page.waitForTimeout(300);
      assert.ok(Object.values(put[2].choices).every((c) => c === "never"), name + ": all never");
    }
    await page.close();
  }
}

async function openAccount(page, L, name) {
  await page.goto(base + "/users");
  await page.locator('[data-account="sam"]').first().click();
  const apps = page.locator("button[aria-expanded]", { hasText: L.mailOn }).first();
  for (let i = 0; i < 10 && (await apps.getAttribute("aria-expanded")) !== "true"; i++) {
    await apps.click();
    await page.waitForTimeout(300);
  }
  await page.getByRole("switch", { name: L.own }).waitFor().catch(async (e) => {
    await page.screenshot({ path: `${out}/${name}-account-fail.png` });
    throw e;
  });
}

// 2. Benutzer › Konto › Eigener Nod › Rechte von Nod.
for (const lang of langs) {
  const L = text[lang];
  for (const [label, width, phone] of views) {
    const name = `${phase}-${label}-${lang}`;
    const { page } = await create("owner", "graphit", width, lang, phone ? phoneOpts(width) : {});
    const sent = [];
    await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) => r.fulfill({ json: { enabled: true } }));
    await page.route(/\/api\/v1\/users\/sam\/nod$/, (r) => r.fulfill({ json: nodInfo }));
    await page.route(/\/api\/v1\/users\/sam\/nod\/rights$/, (r) => {
      if (r.request().method() === "PUT") sent.push(r.request().postDataJSON());
      r.fulfill({ json: { areas: areas() } });
    });
    await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
    await openAccount(page, L, name);
    await page.locator("button[aria-expanded]", { hasText: L.rights }).first().click();
    const rights = page.locator("[data-nod-rights]");
    await rights.waitFor();
    await page.waitForTimeout(400);
    await rights.screenshot({ path: `${out}/${name}-account-rights.png` });
    if (check) {
      const row = rights.getByRole("radiogroup", { name: `${L.docker}: ${L.write}` });
      assert.equal(await row.getByRole("radio", { name: L.ask }).getAttribute("aria-checked"), "true", name + ": ceiling ask");
      assert.equal(await rights.locator('input[type="checkbox"]').count(), 0, name + ": no check boxes");
      await noClipping(page, "[data-nod-rights]", name);
      await row.getByRole("radio", { name: L.never }).click();
      await page.waitForTimeout(300);
      assert.equal(sent.length, 1, name + ": ceiling saved");
      assert.equal(sent[0].max["docker:write"], "never");
      assert.equal(sent[0].max["mail:send"], "ask", name + ": others kept");
      assert.equal(sent[0].max["calendar:write"], "never");
      assert.equal(sent[0].max["files:read"], "auto");
      await page.getByRole("radiogroup", { name: L.all }).getByRole("radio", { name: L.ask }).click();
      await page.waitForTimeout(300);
      assert.ok(Object.values(sent[1].max).every((c) => c === "ask"), name + ": all ask");
    }
    await page.close();
  }
}

// 3. Screenshots as the owner sees the pages (standard look, glass): the
// whole page in a window of the desktop (maximized, tall screen), the page
// alone, and the phone (390 px), German. SHOTS=0 skips them.
// The own Nod with the desktop access on (Einstellungen › Nod shows its rows).
const desktop = {
  nod: true,
  enabled: true,
  address: "https://nod-ab12cd34ef.titan-test.local",
  host: "nod-ab12cd34ef.titan-test.local",
  local: true,
  key: "tdk_9f8e7d6c5b4a39281706f5e4d3c2b1a0",
  since: "2026-12-10T10:00:00Z",
  ip: "192.168.1.20",
  ca: true,
};
async function routes(page) {
  await page.route(/\/api\/v1\/nod\/desktop$/, (r) => r.fulfill({ json: desktop }));
  await page.route(/\/api\/v1\/nod\/rights$/, (r) => r.fulfill({ json: { areas: areas(), nod: true } }));
  await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: { ...nodInfo, channel: { ...channel, available: "0.10.12" } } }));
  await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) => r.fulfill({ json: { enabled: true } }));
  await page.route(/\/api\/v1\/users\/sam\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.route(/\/api\/v1\/users\/sam\/nod\/rights$/, (r) => r.fulfill({ json: { areas: areas() } }));
}
async function openRights(scope) {
  await scope.locator('[data-account="sam"]').first().click();
  const apps = scope.locator("button[aria-expanded]", { hasText: "Mail an" }).first();
  for (let i = 0; i < 10 && (await apps.getAttribute("aria-expanded")) !== "true"; i++) {
    await apps.click();
    await new Promise((r) => setTimeout(r, 300));
  }
  const exp = scope.locator("button[aria-expanded]", { hasText: "Rechte von Nod" }).first();
  await exp.waitFor();
  if ((await exp.getAttribute("aria-expanded")) !== "true") await exp.click();
  await scope.locator("[data-nod-rights]").waitFor();
}
if (process.env.SHOTS !== "0") {
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  for (const [what, path] of [["settings-nod", "/settings/nod"], ["account-rights", "/users"]]) {
    // In a window of the desktop.
    {
      const { page } = await create("owner", "graphit", 1440, "de", { nativeShell: true });
      await routes(page);
      await page.goto(base + path);
      const win = page.locator("section.win").first();
      await win.waitFor().catch(async (e) => {
        await page.screenshot({ path: `${out}/${phase}-window-fail.png` });
        throw e;
      });
      await win.getByRole("button", { name: "Maximieren" }).first().click();
      const frame = page.frameLocator("section.win iframe").first();
      if (what === "settings-nod") await frame.locator("#nod-mine, [data-nod-mine]").first().waitFor({ timeout: 20000 });
      else await openRights(frame);
      await page.setViewportSize({ width: 1440, height: 3400 });
      await wait(1500);
      await page.screenshot({ path: `${out}/${phase}-window-de-${what}.png` });
      await page.close();
    }
    // The page alone and on the phone.
    for (const [label, width, phone] of [["page", 1280, false], ["phone", 390, true]]) {
      const { page } = await create("owner", "graphit", width, "de", phone ? { ...phoneOpts(width), nativeShell: true } : {});
      await routes(page);
      await page.goto(base + path);
      if (what === "settings-nod") await page.locator("#nod-mine, [data-nod-mine]").first().waitFor({ timeout: 20000 });
      else await openRights(page);
      await wait(1000);
      await page.screenshot({ path: `${out}/${phase}-${label}-de-${what}.png`, fullPage: true });
      await page.close();
    }
  }
}

await browser.close();
assert.deepEqual(errors, [], "no errors in the pages");
console.log(`nod rights (${phase}): ok`);

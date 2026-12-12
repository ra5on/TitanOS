// 2.02 (owner 10.12.2026): the rights of Nod as rows "Nie | Nachfragen |
// Automatisch" per area and kind of action.
// 2.03 (owner 11.12.2026: "einmal reicht"): one set per account, edited
// only in Benutzer › Konto › Nod; Einstellungen › Nod links there for
// owners and administrators and only shows the rows to ordinary users.
// On a desktop and on a phone (390 px), German and English, with isolated
// API data only (nothing reaches a NAS):
//   1. Einstellungen › Nod as owner: a row "Rechte bearbeiten" to
//      /users?account=alex&nod=rights, no switches;
//   2. Einstellungen › Nod as user: the same rows without switches, the
//      level as text, "Lesen: Nie" locks the rest with text;
//   3. Benutzer › Konto › Eigener Nod › Rechte von Nod: rows saved as
//      {rights: {"area:action": level}}, "Alles auf"; the chevrons of the
//      rows turn (aria-expanded and the computed rotation agree);
//   4. the link of 1. opens the account with the rights open;
//   5. no text is cut off, nothing is wider than the screen.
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

// One action with what applies now.
const act = (id, choice) => ({ id, choice });
const areas = () => [
  { id: "files", write: true, actions: [act("read", "auto"), act("write", "ask"), act("delete", "ask")] },
  { id: "mail", write: true, actions: [act("read", "auto"), act("write", "ask"), act("send", "ask"), act("delete", "never")] },
  { id: "calendar", write: true, actions: [act("read", "auto"), act("write", "never"), act("send", "never"), act("delete", "never")] },
  // Reading off: the rest is never (stored "ask" stays).
  { id: "contacts", write: true, actions: [act("read", "never"), act("write", "ask"), act("delete", "ask")] },
  { id: "notify", write: true, actions: [act("send", "ask")] },
  { id: "web", write: false, actions: [act("read", "auto")] },
  { id: "docker", admin: true, write: true, actions: [act("read", "auto"), act("write", "ask")] },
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
    needsRead: "Erst Lesen erlauben",
    edit: "Rechte bearbeiten",
    viewHint: "Das legt der Administrator fest",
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
    needsRead: "Allow reading first",
    edit: "Edit rights",
    viewHint: "The administrator sets this",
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

// The chevron of an Expander row: aria-expanded and the turn agree.
async function chevron(button, open, label) {
  assert.equal(await button.getAttribute("aria-expanded"), String(open), label + ": aria-expanded");
  const angle = await button.locator(".chev").evaluate((el) => {
    const m = getComputedStyle(el).transform;
    if (!m || m === "none") return 0;
    const [a, b] = m.slice(m.indexOf("(") + 1, -1).split(",").map(Number);
    return Math.round((Math.atan2(b, a) * 180) / Math.PI);
  });
  assert.equal(Math.abs(angle), open ? 180 : 0, label + ": chevron turned " + (open ? "down" : "up"));
}

// 1./2. Einstellungen › Nod.
for (const lang of langs) {
  const L = text[lang];
  for (const [label, width, phone] of views) {
    for (const role of ["owner", "user"]) {
      const name = `${phase}-${label}-${lang}-${role}`;
      const { page } = await create(role, "graphit", width, lang, phone ? phoneOpts(width) : {});
      const put = [];
      await page.route(/\/api\/v1\/nod\/rights$/, (r) => {
        if (r.request().method() === "PUT") put.push(r.request().postDataJSON());
        r.fulfill({ json: { areas: areas(), nod: true, admin: role === "owner" } });
      });
      await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
      await page.goto(base + "/settings/nod");
      await page.getByRole("heading", { name: L.mine }).waitFor();
      await page.waitForTimeout(400);
      await page.locator("[data-nod-mine]").first().screenshot({ path: `${out}/${name}-settings-nod.png` });
      if (check) {
        const mine = page.locator("[data-nod-mine]");
        assert.equal(await mine.getByRole("radiogroup").count(), 0, name + ": nothing to switch here");
        assert.equal(await mine.getByRole("radio").count(), 0, name + ": no radios");
        if (role === "owner") {
          assert.equal(await mine.getAttribute("data-nod-mine"), "admin");
          const link = mine.getByRole("link", { name: L.edit });
          assert.equal(await link.getAttribute("href"), "/users?account=alex&nod=rights", name + ": link to the account");
        } else {
          assert.equal(await mine.getAttribute("data-nod-mine"), "view");
          await mine.getByText(L.viewHint).first().waitFor();
          assert.equal(await mine.locator("#nod-view-mail-send [data-level]").getAttribute("data-level"), "ask");
          await mine.locator("#nod-view-mail-send").getByText(L.ask).waitFor();
          assert.equal(await mine.locator("#nod-view-contacts-write [data-level]").getAttribute("data-level"), "never", name + ": reading off");
          await mine.locator("#nod-view-contacts-write").getByText(L.needsRead).waitFor();
          assert.equal(await mine.locator("#nod-view-files-read [data-level]").getAttribute("data-level"), "auto");
          assert.equal(await mine.getByRole("link", { name: L.edit }).count(), 0, name + ": no link for users");
        }
        await noClipping(page, "[data-nod-mine]", name);
        assert.equal(put.length, 0, name + ": nothing saved");
      }
      await page.close();
    }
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

// 3. Benutzer › Konto › Eigener Nod › Rechte von Nod.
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
    const exp = page.locator("button[aria-expanded]", { hasText: L.rights }).first();
    if (check) await chevron(exp, false, name + " closed");
    await exp.click();
    const rights = page.locator("[data-nod-rights]");
    await rights.waitFor();
    await page.waitForTimeout(400);
    await rights.screenshot({ path: `${out}/${name}-account-rights.png` });
    if (check) {
      await chevron(exp, true, name + " open");
      const row = rights.getByRole("radiogroup", { name: `${L.docker}: ${L.write}` });
      assert.equal(await row.getByRole("radio", { name: L.ask }).getAttribute("aria-checked"), "true", name + ": ask");
      assert.deepEqual(await row.getByRole("radio").allTextContents(), [L.never, L.ask, L.auto], name + ": three levels");
      assert.equal(await rights.locator('input[type="checkbox"]').count(), 0, name + ": no check boxes");
      // Reading off locks the rest of the area with a lock and text.
      await rights.locator("#nod-edit-contacts-write").getByText(L.needsRead).waitFor();
      assert.equal(await rights.locator("#nod-edit-contacts-write [data-lock]").count() > 0, true, name + ": lock icon");
      await noClipping(page, "[data-nod-rights]", name);
      await row.getByRole("radio", { name: L.never }).click();
      await page.waitForTimeout(300);
      assert.equal(sent.length, 1, name + ": saved");
      assert.equal(sent[0].max, undefined, name + ": no ceiling any more");
      assert.equal(sent[0].rights["docker:write"], "never");
      assert.equal(sent[0].rights["mail:send"], "ask", name + ": others kept");
      assert.equal(sent[0].rights["contacts:write"], "ask", name + ": stored level behind Lesen: Nie kept");
      assert.equal(sent[0].rights["files:read"], "auto");
      await page.getByRole("radiogroup", { name: L.all }).getByRole("radio", { name: L.auto }).click();
      await page.waitForTimeout(300);
      assert.ok(Object.values(sent[1].rights).every((c) => c === "auto"), name + ": all auto");
      // Closing turns the chevron back.
      await exp.click();
      await page.waitForTimeout(300);
      await chevron(exp, false, name + " closed again");
    }
    await page.close();
  }
}

// 4. The link of Einstellungen › Nod opens the own account, rights open.
if (check) {
  const { page } = await create("owner", "graphit", 1280, "de", {});
  await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) => r.fulfill({ json: { enabled: true } }));
  await page.route(/\/api\/v1\/users\/alex\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.route(/\/api\/v1\/users\/alex\/nod\/rights$/, (r) => r.fulfill({ json: { areas: areas() } }));
  await page.route(/\/api\/v1\/nod\/rights$/, (r) => r.fulfill({ json: { areas: areas(), nod: true, admin: true } }));
  await page.route(/\/api\/v1\/nod\/desktop$/, (r) => r.fulfill({ json: { nod: true, enabled: false, ca: false } }));
  await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.goto(base + "/settings/nod");
  await page.getByRole("link", { name: text.de.edit }).click();
  await page.waitForURL(/\/users\?account=alex&nod=rights/);
  const apps = page.locator("button[aria-expanded]", { hasText: text.de.mailOn }).first();
  for (let i = 0; i < 10 && (await apps.getAttribute("aria-expanded")) !== "true"; i++) {
    await apps.click();
    await page.waitForTimeout(300);
  }
  await page.locator("[data-nod-rights]").waitFor({ timeout: 20000 });
  await page.close();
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
  addresses: [{ url: "https://titan-test.example-tailnet.ts.net:8753", kind: "tailnet", trusted: true }],
  tailscale: { state: "ok", name: "titan-test.example-tailnet.ts.net" },
};
async function routes(page) {
  await page.route(/\/api\/v1\/nod\/desktop$/, (r) => r.fulfill({ json: desktop }));
  await page.route(/\/api\/v1\/nod\/rights$/, (r) => r.fulfill({ json: { areas: areas(), nod: true, admin: true } }));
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

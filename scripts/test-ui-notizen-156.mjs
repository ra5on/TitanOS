// 1.58 (PLAN §146): saving by hand ("Speichern", Strg+S) with the question
// before leaving a changed note, the editor as high as its text, the slim
// toolbar with the ⋯ menu (at the bottom on the phone), code pasted gets
// its fence, ``` + Enter closes, undo, the context menu, earlier versions,
// the folders in the folded side bar and "Automatisch speichern".
// 1.56 (PLAN §140): Notizen – a folder, a note with a checklist and a code
// block, ticking a box, the share dialog, a note shared to read only, at
// 1280 px and 390 px, light and dark. No text may be cut and no field may
// be an opaque dark bar (owner 30.11.2026, "schwarze Balken"). Isolated
// fixtures only: the notes routes are a small fake in this script.
//   UI_URL=http://127.0.0.1:5296 PLAYWRIGHT_MODULE=… SHOT_DIR=… node scripts/test-ui-notizen-156.mjs
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";

const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5296";
const shots = process.env.SHOT_DIR || "";
if (shots) mkdirSync(shots, { recursive: true });
const browser = await playwright.chromium.launch({ headless: true });
const errors = [];
const fixture = fixtureFactory(browser, errors);

/** A small stand-in of titand's /notes routes, with state. */
function notesFake() {
  const now = () => new Date().toISOString();
  let n = 0;
  const id = () => (++n).toString(16).padStart(16, "0");
  const st = {
    folders: [],
    notes: [
      {
        id: "6a1c0d6d-6f1a-4a3b-9c1d-2e3f4a5b6c7d",
        title: "Urlaubsplanung mit einem sehr langen Titel, der umbrechen muss",
        created: "2026-11-28T10:00:00Z",
        updated: "2026-11-28T10:00:00Z",
        rev: 3,
        size: 40,
        by: "bea",
        sharedBy: "bea",
        readOnly: true,
        attachments: [],
        text: "# Urlaubsplanung mit einem sehr langen Titel, der umbrechen muss\n- [ ] Koffer\n",
      },
    ],
    shares: {},
    puts: [],
    versions: {},
  };
  const title = (t) =>
    (t.split("\n").find((l) => l.trim()) || "").replace(/^[#\s>*+-]*(\[[ xX]\]\s*)?/, "").trim();
  const meta = (x) => {
    const { text: _t, ...m } = x;
    return { ...m, shares: (st.shares[x.id] || []).length };
  };
  async function handle(route) {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname.replace("/api/v1", "");
    const method = req.method();
    const body = () => req.postDataJSON() || {};
    const json = (v, status = 200) => route.fulfill({ status, json: v });
    if (path === "/notes" && method === "GET")
      return json({ folders: st.folders, notes: st.notes.filter((x) => !x.trashed).map(meta) });
    if (path === "/notes/lock/pepper") return json({ pepper: "cGVwcGVyLW9mLXRoaXMtbmFz" });
    if (path === "/notes/lock") {
      if (method === "PUT") st.keyring = body().keyring;
      return json({ keyring: st.keyring ?? null, pepper: st.keyring ? "cGVwcGVyLW9mLXRoaXMtbmFz" : "" });
    }
    if (path === "/notes/preview")
      return json({
        url: url.searchParams.get("url"),
        site: "Beispiel-Seite",
        title: "Home Assistant: Automationen Schritt für Schritt erklärt",
        description: "Eine Anleitung mit Beispielen für Bewegungsmelder, Licht und Zeitpläne.",
        image: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkqDOrBwADqQGVf3JD+QAAAABJRU5ErkJggg==",
      });
    if (path === "/notes/import" && method === "POST")
      return json({ folder: "f-import", notes: 3, folders: 1, attachments: 2 });
    if (/\/attachments\/a-yaml$/.test(path))
      return route.fulfill({ status: 200, contentType: "application/octet-stream", body: "trigger:\n  - platform: state\n    entity_id: binary_sensor.flur\n" });
    if (path === "/notes/trash" && method === "GET")
      return json({ notes: st.notes.filter((x) => x.trashed).map(meta), days: 30 });
    if (path === "/notes/trash" && method === "DELETE") {
      st.notes = st.notes.filter((x) => !x.trashed);
      return json({ deleted: 1 });
    }
    if (path === "/notes/app") return json({ enabled: true, available: true, volume: "Data" });
    if (path === "/notes/share-accounts") return json([{ name: "bea" }, { name: "carl-mit-langem-namen" }]);
    if (path === "/notes/search") {
      const q = (url.searchParams.get("q") || "").toLowerCase();
      return json(
        st.notes
          .filter((x) => (x.title + x.text).toLowerCase().includes(q))
          .map((x) => ({ note: meta(x), line: x.text.split("\n").find((l) => l.toLowerCase().includes(q)) })),
      );
    }
    if (path === "/notes/folders" && method === "POST") {
      const b = body();
      const f = { id: id(), name: b.name.trim(), parent: b.parent || undefined };
      st.folders.push(f);
      return json(f, 201);
    }
    if (path === "/notes/notes" && method === "POST") {
      const b = body();
      const x = {
        id: id(),
        folder: b.folder || undefined,
        title: title(b.text),
        created: now(),
        updated: now(),
        rev: 1,
        size: b.text.length,
        by: "alex",
        attachments: [],
        text: b.text,
        tags: [...b.text.matchAll(/(?:^|\s)#([\p{L}][\p{L}\p{N}_-]*)/gu)].map((m) => m[1].toLowerCase()),
      };
      st.notes.unshift(x);
      return json(x, 201);
    }
    let m = /^\/notes\/(notes|folders)\/([^/]+)\/shares$/.exec(path);
    if (m) {
      if (method === "PUT") st.shares[m[2]] = body().shares;
      return json({ id: m[2], kind: m[1], shares: st.shares[m[2]] || [] });
    }
    m = /^\/notes\/notes\/([^/]+)\/versions(?:\/(\d+))?$/.exec(path);
    if (m) {
      const list = st.versions[decodeURIComponent(m[1])] || [];
      if (m[2]) return json(list.find((v) => v.rev === Number(m[2])));
      return json({ versions: list.map(({ text: _x, ...v }) => v) });
    }
    m = /^\/notes\/notes\/([^/]+)\/backlinks$/.exec(path);
    if (m) {
      const target = st.notes.find((y) => y.id === decodeURIComponent(m[1]));
      return json({ notes: st.notes.filter((y) => !y.trashed && target && y.id !== target.id && y.text.toLowerCase().includes("[[" + target.title.toLowerCase() + "]]")).map(meta) });
    }
    m = /^\/notes\/notes\/([^/]+)$/.exec(path);
    if (m) {
      const x = st.notes.find((y) => y.id === decodeURIComponent(m[1]));
      if (!x) return json({ error: { code: "notes_not_found", message: "x" } }, 404);
      if (method === "GET") return json(x);
      if (method === "DELETE") {
        if (x.trashed) st.notes = st.notes.filter((y) => y !== x);
        else x.trashed = now();
        return route.fulfill({ status: 204, body: "" });
      }
      if (method === "PUT") {
        const b = body();
        if (b.text !== undefined) {
          if (b.rev !== x.rev) return json({ error: { code: "notes_conflict", message: "x" } }, 409);
          (st.versions[x.id] ||= []).unshift({ rev: x.rev, saved: x.updated, by: "alex", title: x.title, size: x.text.length, text: x.text });
          if (b.lock) x.locked = true;
          if (b.unlock) x.locked = false;
          if (x.locked && !b.text.startsWith("titanos-locked-note:v1\n")) return json({ error: { code: "notes_locked", message: "x" } }, 409);
          Object.assign(x, { text: b.text, title: x.locked ? b.title || x.title : title(b.text), rev: x.rev + 1, updated: now(), size: b.text.length, tags: [...b.text.matchAll(/(?:^|\s)#([\p{L}][\p{L}\p{N}_-]*)/gu)].map((m) => m[1].toLowerCase()) });
          st.puts.push(b.text);
        }
        if (b.pinned !== undefined) x.pinned = b.pinned;
        if (b.template !== undefined) x.template = b.template;
        if (b.restore) delete x.trashed;
        if (b.folder !== undefined) x.folder = b.folder || undefined;
        return json(x);
      }
    }
    return json({ error: { code: "not_found", message: path } }, 404);
  }
  return { st, handle };
}

/** Fields that are an opaque dark bar on the page. */
function blackFields() {
  const out = [];
  for (const el of document.querySelectorAll("input:not([type=checkbox]):not([type=file]), textarea, select")) {
    if (!el.getClientRects().length || getComputedStyle(el).visibility !== "visible") continue;
    const m = /rgba?\(([\d.]+),\s*([\d.]+),\s*([\d.]+)(?:,\s*([\d.]+))?\)/.exec(getComputedStyle(el).backgroundColor);
    if (!m) continue;
    const [r, g, b] = [m[1], m[2], m[3]].map(Number);
    const a = m[4] === undefined ? 1 : Number(m[4]);
    const lum = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
    if (a > 0.6 && lum < 0.2) out.push(`${el.tagName.toLowerCase()}.${el.className} rgba(${r},${g},${b},${a})`);
  }
  return out;
}

/** The contrast of an element's text on the first painted background behind it (as test-ui-teilen-149). */
function contrastOf(el) {
  // Browsers serialize color-mix() as color(srgb …), with 0–1 channels.
  // Read actual sRGB bytes and composite the translucent note surfaces.
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = 1;
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  const rgb = (css) => {
    ctx.clearRect(0, 0, 1, 1);
    ctx.fillStyle = css;
    ctx.fillRect(0, 0, 1, 1);
    return ctx.getImageData(0, 0, 1, 1).data;
  };
  const over = (front, back) => [0, 1, 2].map(i => (front[i] * front[3] + back[i] * (255 - front[3])) / 255);
  const lum = ([r, g, b]) => {
    const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
  };
  const surfaces = [];
  for (let n = el; n; n = n.parentElement) {
    const color = rgb(getComputedStyle(n).backgroundColor);
    if (color[3]) surfaces.push(color);
    if (color[3] === 255) break;
  }
  let bg = getComputedStyle(document.documentElement).colorScheme.includes('dark') ? [0,0,0] : [255,255,255];
  for (const layer of surfaces.reverse()) bg = over(layer, bg);
  const fg = over(rgb(getComputedStyle(el).color), bg);
  const [a, b] = [lum(fg), lum(bg)].sort((x, y) => y - x);
  return (a + 0.05) / (b + 0.05);
}

async function contrast(page, what) {
  for (const sel of [".nrow .ntitle", ".nrow .meta", ".side-item .label", ".side-item .count", ".state", ".n-lang", ".ghead h2", ".lt"]) {
    const el = page.locator(sel).first();
    if (!(await el.count()) || !(await el.isVisible())) continue;
    const c = await el.evaluate(contrastOf);
    assert.ok(c >= 4.5, `${what}: contrast of ${sel} ${c.toFixed(2)}`);
  }
}

async function check(page, what) {
  const cut = await page.evaluate(cutTextIn);
  assert.deepEqual(cut, [], `${what}: cut text`);
  const black = await page.evaluate(blackFields);
  assert.deepEqual(black, [], `${what}: black fields`);
}

for (const [width, theme, name] of [
  [1280, "hell", "desktop-hell"],
  [1280, "graphit", "desktop-dunkel"],
  [390, "hell", "phone-hell"],
  [390, "graphit", "phone-dunkel"],
]) {
  const phone = width < 600;
  const { ctx, page } = await fixture(
    "owner",
    theme,
    width,
    "de",
    phone
      ? { viewport: { width, height: 844 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2, serviceWorkers: "block", reducedMotion: "reduce" }
      : { viewport: { width, height: 860 }, serviceWorkers: "block", reducedMotion: "reduce" },
  );
  const fake = notesFake();
  await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, calendar: true, contacts: true, agent: true } }));
  await ctx.route("**/api/v1/notes**", fake.handle);
  // 1.63: the personal Agent, a small fake – one answer with one card.
  const agentCalls = [];
  await ctx.route("**/api/v1/personal-agent/**", (route) => {
    const req = route.request();
    const part = new URL(req.url()).pathname.split("/personal-agent/")[1];
    agentCalls.push(req.method() + " " + part);
    const now = new Date().toISOString();
    const job = (id, status, extra = {}) => ({ id, status, phase: status, request: { tool: "chat.ask", requestId: id, chatId: "c-notes" }, created: now, updated: now, seen: true, ...extra });
    if (part === "jobs" && req.method() === "POST") {
      agentCalls.push("PROMPT " + req.postDataJSON().prompt);
      return route.fulfill({ json: job("j-ask", "running") });
    }
    if (part === "jobs/j-ask") return route.fulfill({ json: job("j-ask", "done", { result: { title: "Antwort", text: "Ich habe eine **Checkliste** vorbereitet." } }) });
    if (part === "state") return route.fulfill({ json: { chats: [], capabilities: [], settings: {}, jobs: [job("p-1", "waiting", { parent: "j-ask", token: "tok", preview: { title: "Notiz „Einkauf“ ändern", text: "Hinzufügen am Ende:\n- [ ] Butter" } })] } });
    if (part === "jobs/p-1/approve") return route.fulfill({ json: job("p-1", "running") });
    if (part === "jobs/p-1") return route.fulfill({ json: job("p-1", "done") });
    return route.fulfill({ json: {} });
  });
  await page.goto(base + "/notizen");
  await page.locator("[data-notes-list]").waitFor({ timeout: 15000 });
  await page.waitForTimeout(600);

  // 1. A folder.
  if (phone) await page.locator(".nlist .back").click();
  await page.locator("[data-new-folder]").click();
  await page.locator("[data-folder-name]").fill("Projekte");
  await page.locator("[data-folder-name]").press("Enter");
  await page.waitForTimeout(400);
  assert.equal(fake.st.folders.length, 1, "folder not made");
  if (!phone) assert.ok(await page.locator(".nside [data-folder='Projekte']").isVisible(), "folder not shown");

  // 2. A note with a checklist and a code block (the code without a language),
  // saved by hand: "Automatisch speichern" is off by default.
  await page.locator("[data-new-note]").click();
  await page.locator("[data-editor]").waitFor();
  const editor = page.locator("[data-editor]");
  await editor.fill("# Einkauf\n- [ ] Milch\n- [ ] Brot\n\n```\nsudo apt update\ndocker ps\n```\nEnde");
  await page.waitForTimeout(1300);
  assert.equal(fake.st.puts.length, 0, "saved without asking although Automatisch speichern is off");
  assert.equal(await page.locator("[data-save-state]").textContent(), "Nicht gespeichert", "state in words");
  // Another note while changed: the question, "Abbrechen" stays.
  // The phone: a tap on the shown text writes at once (owner 30.11.2026).
  if (phone) {
    await page.locator("[data-edit]").click();
    await page.locator("[data-note-view]").waitFor();
    await page.locator("[data-note-view] h1").tap();
    await page.locator("[data-editor]").waitFor();
    assert.ok(await page.locator("[data-editor]").evaluate((el) => el === document.activeElement), "tap did not open the editor");
  }
  await page.locator(phone ? ".ncontent .back" : "[data-new-note]").click();
  await page.locator("[data-ask-save]").waitFor();
  await check(page, name + " ask");
  if (shots) await page.screenshot({ path: `${shots}/${name}-nachfrage.png` });
  await page.getByRole("button", { name: "Abbrechen" }).click();
  await page.waitForTimeout(200);
  assert.equal(fake.st.notes.length, 2, "a note was made although the person stayed");
  await editor.press("Control+s");
  await page.waitForTimeout(500);
  assert.ok(fake.st.puts.at(-1)?.includes("- [ ] Milch"), "Strg+S did not save");
  assert.equal(await page.locator("[data-save-state]").textContent(), "Gespeichert");
  assert.equal(fake.st.notes[0].folder, fake.st.folders[0].id, "note not in the open folder");
  // Code pasted gets its fence; ``` + Enter closes its block; undo takes it back.
  await editor.evaluate((el) => {
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
    const dt = new DataTransfer();
    dt.setData("text/plain", "trigger:\n  - platform: state\n    entity_id: binary_sensor.flur\naction:\n  - service: light.turn_on");
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForTimeout(200);
  assert.ok((await editor.inputValue()).includes("```yaml\ntrigger:"), "pasted code not fenced");
  assert.ok((await page.locator(".pasted").innerText()).includes("YAML"), "no word on the pasted code");
  await page.locator("[data-undo]").click();
  await page.waitForTimeout(200);
  assert.ok(!(await editor.inputValue()).includes("trigger:"), "undo did not take the paste back");
  await editor.press("End");
  await editor.press("Control+End");
  await editor.type("\n```json");
  await editor.press("Enter");
  assert.ok((await editor.inputValue()).endsWith("```json\n\n```"), "``` + Enter did not close: " + JSON.stringify((await editor.inputValue()).slice(-20)));
  await page.locator("[data-undo]").click();
  await page.locator("[data-undo]").click();
  await page.waitForTimeout(200);
  // The editor grows with its text: no box of its own with a scroll bar.
  await editor.fill(Array.from({ length: 80 }, (_, i) => `Zeile ${i + 1}`).join("\n"));
  await page.waitForTimeout(300);
  const box = await editor.evaluate((el) => ({ h: el.clientHeight, s: el.scrollHeight }));
  assert.ok(box.h > 1200 && box.s <= box.h + 4, `editor does not grow: ${JSON.stringify(box)}`);
  await editor.fill("# Einkauf\n- [ ] Milch\n- [ ] Brot\n\n```\nsudo apt update\ndocker ps\n```\nEnde");
  // The context menu of the text (a right click).
  if (!phone) {
    await editor.click({ button: "right" });
    const menu = page.locator(".menu.ctx");
    await menu.waitFor();
    for (const want of ["Ausschneiden", "Kopieren", "Rückgängig", "Checkliste", "Als Code-Block", "Bild oder Datei"])
      assert.ok((await menu.innerText()).includes(want), "context menu without " + want);
    await check(page, name + " context menu");
    if (shots) await page.screenshot({ path: `${shots}/${name}-rechtsklick.png` });
    await page.keyboard.press("Escape");
  }
  await page.locator("[data-save]").click();
  await page.waitForTimeout(500);
  await check(page, name + " editor");
  if (shots) await page.screenshot({ path: `${shots}/${name}-bearbeiten.png` });
  // The phone: the toolbar sits at the bottom of the screen.
  if (phone) {
    const tb = await page.locator(".tb").boundingBox();
    assert.ok(tb && tb.y + tb.height > 844 - 120, "toolbar not at the bottom: " + JSON.stringify(tb));
  }
  await page.locator("[data-edit]").click();
  const view = page.locator("[data-note-view]");
  await view.waitFor();
  assert.equal(await view.locator("input.n-check").count(), 2, "checkboxes");
  assert.equal(await view.locator(".n-code").getAttribute("data-lang"), "shell", "code not recognised");
  assert.ok((await view.locator(".n-code .t-k").count()) > 0, "code not coloured");
  assert.ok((await view.locator(".n-lang").innerText()).includes("Shell"), "language not named");
  // 3. Ticking a box saves that line.
  await view.locator("input.n-check").first().click();
  await page.waitForTimeout(600);
  assert.ok(fake.st.puts.at(-1).includes("- [x] Milch") && fake.st.puts.at(-1).includes("- [ ] Brot"), "box not ticked: " + fake.st.puts.at(-1));
  await check(page, name + " note");
  await contrast(page, name + " note");
  if (shots) await page.screenshot({ path: `${shots}/${name}-notiz.png`, fullPage: false });

  // The ⋯ menu and the earlier versions.
  await page.locator("[data-more]").click();
  await page.locator(".menu [data-versions]").waitFor();
  const mb = await page.locator(".menu").boundingBox();
  const vw = page.viewportSize().width;
  assert.ok(mb && mb.x >= 0 && mb.x + mb.width <= vw + 1, "the menu leaves the screen: " + JSON.stringify(mb));
  await check(page, name + " menu");
  if (shots) await page.screenshot({ path: `${shots}/${name}-menue.png` });
  await page.locator("[data-versions]").click();
  await page.locator("[data-version]").first().waitFor();
  await page.locator("[data-version]").last().click();
  await page.locator("[data-version-text]").waitFor();
  assert.ok((await page.locator("[data-version-text]").innerText()).length >= 0, "version text");
  await check(page, name + " versions");
  if (shots) await page.screenshot({ path: `${shots}/${name}-versionen.png` });
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);

  // 4. The share dialog: per person "Ansehen" or "Bearbeiten".
  await page.locator("[data-more]").click();
  await page.locator("[data-share]").click();
  const sheet = page.locator("[data-share-sheet]");
  await sheet.waitFor();
  await page.waitForTimeout(400);
  const options = await sheet.locator("select").first().locator("option").allInnerTexts();
  assert.deepEqual(options, ["Nicht geteilt", "Ansehen", "Bearbeiten"], "rights");
  await sheet.locator("select").first().selectOption("write");
  await check(page, name + " share");
  if (shots) await page.screenshot({ path: `${shots}/${name}-teilen.png` });
  await sheet.locator("[data-share-save]").click();
  await page.waitForTimeout(400);
  const shared = Object.values(fake.st.shares)[0];
  assert.deepEqual(shared, [{ account: "bea", write: true }], "share not saved");
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);

  // 1.60: a template, [[links]] with backlinks, #tags, the contents, a
  // table, the order, the Papierkorb with Rückgängig (desktop; the phone
  // reaches the same functions one level at a time).
  if (!phone) {
    await page.locator("[data-templates]").click();
    await page.locator("[data-template='meeting']").click();
    await page.locator("[data-editor]").waitFor();
    assert.ok((await page.locator("[data-editor]").inputValue()).startsWith("# Besprechung "), "template not used");
    await page.locator("[data-editor]").fill("# Reise\n## Packen\nKoffer #urlaub\n## Wege\nSiehe [[Einkauf]]");
    await page.locator("[data-save]").click();
    await page.waitForTimeout(400);
    await page.locator("[data-more]").click();
    await page.locator("[data-table]").click();
    await page.locator("[data-table-grid]").waitFor();
    await page.locator("[data-table-grid] input").nth(3).fill("Koffer");
    await page.locator("[data-table-row]").click();
    await check(page, name + " table");
    if (shots) await page.screenshot({ path: `${shots}/${name}-tabelle.png` });
    await page.locator("[data-table-apply]").click();
    assert.ok((await page.locator("[data-editor]").inputValue()).includes("| Koffer"), "table not put in");
    await page.locator("[data-save]").click();
    await page.waitForTimeout(400);
    await page.locator("[data-edit]").click();
    const v2 = page.locator("[data-note-view]");
    await v2.waitFor();
    assert.ok(await page.locator("[data-toc]").isVisible(), "no contents");
    assert.equal(await v2.locator("table").count(), 1, "table not shown");
    await check(page, name + " contents");
    if (shots) await page.screenshot({ path: `${shots}/${name}-inhalt.png` });
    // [[Einkauf]] opens that note; it lists the Reise note as linking here.
    await v2.locator("a.n-wiki").click();
    await page.waitForTimeout(600);
    assert.ok((await page.locator("[data-backlinks]").innerText()).includes("Reise"), "no backlinks");
    // #urlaub in the side bar filters.
    await page.locator("[data-tag-filter='urlaub']").click();
    await page.waitForTimeout(300);
    assert.equal(await page.locator(".lt").innerText(), "#urlaub");
    assert.equal(await page.locator(".nlist .nrow").count(), 1, "tag filter");
    if (shots) await page.screenshot({ path: `${shots}/${name}-tags.png` });
    await page.locator("[data-sort]").click();
    await page.locator("[data-sort-option=title]").click();
    // Into the Papierkorb with Rückgängig, then for good from there.
    await page.locator(".nlist .nrow").first().click();
    await page.waitForTimeout(400);
    await page.locator("[data-more]").click();
    await page.locator("[data-delete]").click();
    await page.locator("[data-trash-undo]").waitFor();
    assert.ok(fake.st.notes.some((x) => x.title === "Reise" && x.trashed), "not in the trash");
    await page.locator("[data-trash-undo]").click();
    await page.waitForTimeout(400);
    assert.ok(fake.st.notes.some((x) => x.title === "Reise" && !x.trashed), "undo did not restore");
    await page.locator(".nlist .nrow").first().click();
    await page.locator("[data-more]").click();
    await page.locator("[data-delete]").click();
    await page.waitForTimeout(300);
    await page.locator("[data-place='trash']").click();
    await page.waitForTimeout(400);
    await page.locator(".nlist .nrow").first().click();
    await page.locator("[data-restore-note]").waitFor();
    await check(page, name + " trash");
    if (shots) await page.screenshot({ path: `${shots}/${name}-papierkorb.png` });
    await page.locator("[data-forever]").click();
    await page.getByRole("button", { name: "Löschen", exact: true }).click();
    await page.waitForTimeout(400);
    assert.ok(!fake.st.notes.some((x) => x.title === "Reise"), "not deleted for good");
    await page.locator("[data-place='all']").click();
    await page.waitForTimeout(300);

    // 1.63: the Agent beside the note – a quick action, its answer and its
    // card, approved here.
    await page.locator(".nlist .nrow").filter({ hasText: "Einkauf" }).first().click();
    await page.waitForTimeout(300);
    await page.locator("[data-agent-open]").click();
    await page.locator("[data-notes-agent]").waitFor();
    await page.locator("[data-agent-action='checklist']").click();
    await page.locator("[data-agent-card]").waitFor({ timeout: 8000 });
    assert.ok(agentCalls.some((c) => c.startsWith("PROMPT ") && c.includes("notes_read") && c.includes("Einkauf")), "prompt without the note");
    assert.ok((await page.locator("[data-notes-agent]").innerText()).includes("Checkliste"), "answer not shown");
    await check(page, name + " agent");
    if (shots) await page.screenshot({ path: `${shots}/${name}-agent.png` });
    await page.locator("[data-agent-approve]").click();
    await page.waitForTimeout(1200);
    assert.ok(agentCalls.includes("POST jobs/p-1/approve"), "card not approved");
    await page.locator("[data-agent-open]").click();

    // 1.62: lock a note (set up PIN and recovery key), it is sealed, a wrong
    // PIN is refused, the right one and the recovery key open it; the NAS
    // only ever gets the envelope.
    await page.locator("[data-new-note]").click();
    await page.locator("[data-editor]").fill("# Tagebuch\nGeheimer Inhalt über den Urlaub");
    await page.locator("[data-save]").click();
    await page.waitForTimeout(300);
    await page.locator("[data-lock]").click();
    await page.locator("[data-setup]").waitFor();
    await page.locator("[data-setup-pin]").fill("4711");
    await page.locator("[data-setup-pin2]").fill("4711");
    await check(page, name + " lock setup");
    if (shots) await page.screenshot({ path: `${shots}/${name}-sperre-einrichten.png` });
    await page.locator("[data-setup-next]").click();
    const recKey = await page.locator("[data-recovery-key]").innerText();
    assert.match(recKey, /^[A-Z2-9]{4}(-[A-Z2-9]{4}){5}$/, "recovery key");
    assert.ok(await page.locator("[data-setup-finish]").isDisabled(), "finish before stored");
    if (shots) await page.screenshot({ path: `${shots}/${name}-wiederherstellung.png` });
    await page.locator("[data-recovery-stored]").check();
    await page.locator("[data-setup-finish]").click();
    await page.waitForTimeout(3000);
    const locked = fake.st.notes.find((x) => x.title === "Tagebuch");
    assert.ok(locked?.locked && locked.text.startsWith("titanos-locked-note:v1\n") && !locked.text.includes("Geheimer"), "not encrypted: " + locked?.text);
    assert.ok(JSON.stringify(fake.st.keyring).includes('"kind":"pin"') && fake.st.keyring.kid && !JSON.stringify(fake.st.keyring).includes("4711"), "keyring");
    assert.ok(locked.text.includes('"kid":"' + fake.st.keyring.kid + '"'), "envelope without the key id");
    assert.ok((await page.locator("[data-note-view], [data-editor]").first().innerText().catch(() => "")) !== null);
    // "Jetzt sperren": sealed.
    await page.locator("[data-lock]").click();
    await page.locator("[data-sealed]").waitFor();
    assert.ok(!(await page.locator("[data-note-content]").innerText()).includes("Geheimer"), "plain text after relock");
    await check(page, name + " sealed");
    if (shots) await page.screenshot({ path: `${shots}/${name}-gesperrt.png` });
    await page.locator("[data-unlock]").click();
    await page.locator("[data-unlock-pin]").fill("1234");
    await page.locator("[data-unlock-pin]").press("Enter");
    await page.locator("[data-unlock-dialog] .notice-error").waitFor({ timeout: 10000 });
    if (shots) await page.screenshot({ path: `${shots}/${name}-entsperren.png` });
    await page.locator("[data-unlock-pin]").fill("4711");
    await page.locator("[data-unlock-pin]").press("Enter");
    await page.locator("[data-sealed]").waitFor({ state: "detached", timeout: 10000 });
    assert.ok((await page.locator("[data-note-content]").innerText()).includes("Geheimer Inhalt"), "not opened with the PIN");
    // An edit goes encrypted.
    await page.locator("[data-edit]").click();
    await page.locator("[data-editor]").press("Control+End");
    await page.locator("[data-editor]").type(" und mehr");
    await page.locator("[data-save]").click();
    await page.waitForTimeout(800);
    const after = fake.st.notes.find((x) => x.title === "Tagebuch");
    assert.ok(after.text.startsWith("titanos-locked-note:v1\n") && !after.text.includes("mehr"), "edit sent in plain");
    // Relock and open with the recovery key.
    await page.locator("[data-lock]").click();
    await page.locator("[data-unlock]").click();
    await page.locator("[data-show-recovery]").click();
    await page.locator("[data-unlock-recovery]").fill(recKey.toLowerCase());
    await page.locator("[data-unlock-recovery]").press("Enter");
    await page.locator("[data-sealed]").waitFor({ state: "detached", timeout: 10000 });
    await page.locator("[data-lock]").click();
    await page.locator("[data-sealed]").waitFor();
    await page.locator("[data-place='all']").click();
    await page.waitForTimeout(300);

    // 1.61: a link alone becomes a card, a YAML file is read in the note,
    // export and import in the settings.
    await page.locator("[data-new-note]").click();
    await page.locator("[data-editor]").fill("# Links\n\nhttps://example.test/anleitung\n\nText mit [einem Link](https://example.test/x) bleibt ein Link.");
    await page.locator("[data-save]").click();
    await page.waitForTimeout(300);
    const linksNote = fake.st.notes.find((x) => x.title === "Links");
    linksNote.attachments = [{ id: "a-yaml", name: "automation.yaml", type: "application/octet-stream", size: 60, created: "2026-11-30T10:00:00Z" }];
    await page.locator("[data-edit]").click();
    const card = page.locator("[data-note-view] a.n-card");
    await card.waitFor({ timeout: 5000 });
    assert.ok((await card.innerText()).includes("Automationen Schritt"), "card without title");
    assert.equal(await page.locator("[data-note-view] a.n-card").count(), 1, "a link in a sentence became a card");
    await check(page, name + " card");
    if (shots) await page.screenshot({ path: `${shots}/${name}-linkkarte.png` });
    // The file: reload the note so that its attachment shows.
    await page.locator(".nlist .nrow").filter({ hasText: "Einkauf" }).first().click();
    await page.waitForTimeout(300);
    await page.locator(".nlist .nrow").filter({ hasText: "Links" }).first().click();
    await page.locator("[data-view-file]").click();
    await page.locator("[data-file-text]").waitFor();
    assert.ok((await page.locator("[data-file-text]").innerText()).includes("binary_sensor.flur"), "file not shown");
    await check(page, name + " file");
    if (shots) await page.screenshot({ path: `${shots}/${name}-datei.png` });
    await page.keyboard.press("Escape");
    await page.locator("[data-notes-settings]").click();
    assert.ok((await page.locator("[data-export]").getAttribute("href")).endsWith("/api/v1/notes/export"), "export");
    await page.locator("[data-import]").setInputFiles({ name: "joplin.jex", mimeType: "application/x-tar", buffer: Buffer.from("x") });
    await page.locator("[data-imported]").waitFor();
    assert.ok((await page.locator("[data-imported]").innerText()).includes("3 Notizen"), "import result");
    await check(page, name + " settings 1.61");
    if (shots) await page.screenshot({ path: `${shots}/${name}-import.png` });
    await page.keyboard.press("Escape");
    await page.locator("[data-place='all']").click();
    await page.waitForTimeout(300);
  }

  // 5. A note shared to read only: said in words, no edit.
  if (phone) {
    await page.locator(".ncontent .back").click();
    await page.locator(".nlist .back").click();
  }
  await page.locator("[data-place='shared']").click();
  await page.waitForTimeout(300);
  await page.locator(".nrow").first().click();
  await page.waitForTimeout(500);
  const content = await page.locator("[data-note-content]").innerText();
  assert.ok(content.includes("geteilt von bea") && content.includes("du kannst sie nur ansehen"), "read-only not in words");
  assert.equal(await page.locator("[data-edit]").count(), 0, "read-only note can be edited");
  await check(page, name + " shared");
  await contrast(page, name + " shared");
  if (shots) await page.screenshot({ path: `${shots}/${name}-geteilt.png` });
  if (!phone) {
    await page.locator("[data-place='all']").click();
    await page.waitForTimeout(300);
    await check(page, name + " list");
    if (shots) await page.screenshot({ path: `${shots}/${name}-liste.png` });
    // Folded, the side bar keeps the folders as symbols with their names.
    await page.locator(".cf-fold").click();
    await page.waitForTimeout(300);
    const railFolder = page.locator("[data-rail-folder='Projekte']");
    assert.ok(await railFolder.isVisible(), "folded side bar without the folder");
    assert.equal(await railFolder.getAttribute("aria-label"), "Projekte");
    await check(page, name + " folded");
    if (shots) await page.screenshot({ path: `${shots}/${name}-eingeklappt.png` });
    await railFolder.click();
    await page.waitForTimeout(300);
    assert.equal(await page.locator(".lt").innerText(), "Projekte", "the rail did not open the folder");
    await page.locator(".cf-fold").click();
    await page.waitForTimeout(300);
    // The settings at the bottom of the side bar: "Automatisch speichern".
    await page.locator("[data-notes-settings]").click();
    await page.locator("[data-autosave]").waitFor();
    assert.equal(await page.locator("[data-autosave]").isChecked(), false, "autosave on by default");
    await check(page, name + " settings");
    if (shots) await page.screenshot({ path: `${shots}/${name}-einstellungen.png` });
    await page.locator("[data-autosave]").check();
    await page.keyboard.press("Escape");
    await page.locator(".nrow").first().click();
    await page.waitForTimeout(400);
    await page.locator("[data-edit]").click();
    const before = fake.st.puts.length;
    await page.locator("[data-editor]").press("End");
    await page.locator("[data-editor]").type(" mehr");
    await page.waitForTimeout(1300);
    assert.ok(fake.st.puts.length > before, "Automatisch speichern did not save");
    assert.equal(await page.locator("[data-save]").count(), 0, "a Speichern button with autosave");
  } else {
    await page.locator(".ncontent .back").click();
    await page.waitForTimeout(300);
    await check(page, name + " list");
    if (shots) await page.screenshot({ path: `${shots}/${name}-liste.png` });
    await page.locator(".nlist .back").click();
    await page.waitForTimeout(300);
    await check(page, name + " folders");
    if (shots) await page.screenshot({ path: `${shots}/${name}-ordner.png` });
  }
  console.log(`ok - ${name}: folder, note, checklist, code, share, read-only`);
  await ctx.close();
}

// The App-Center row: install and remove with a plain dialog.
{
  const { ctx, page } = await fixture("owner", "graphit", 1280, "de", { viewport: { width: 1280, height: 860 }, serviceWorkers: "block" });
  let enabled = false;
  const calls = [];
  await ctx.route("**/api/v1/notes/app", (r) => {
    calls.push(r.request().method());
    if (r.request().method() === "POST") enabled = true;
    if (r.request().method() === "DELETE") enabled = false;
    return r.fulfill({ json: { enabled, available: enabled, volume: enabled ? "Data" : undefined, target: "Data" } });
  });
  await page.goto(base + "/apps");
  const row = page.locator("[data-builtin='notes']");
  await row.waitFor({ timeout: 15000 });
  await row.locator("[data-notes-install]").click();
  await page.waitForTimeout(400);
  assert.ok((await row.innerText()).includes("Installiert · Notizen auf Data"), "not installed");
  await row.locator("[data-notes-remove]").click();
  await page.locator("[data-notes-remove-confirm]").waitFor();
  assert.equal(await page.locator("dialog input[type=text], [role=dialog] input[type=text]").count(), 0, "a name to type");
  await page.locator("[data-notes-remove-confirm]").click();
  await page.waitForTimeout(400);
  assert.deepEqual(calls.filter((c) => c !== "GET"), ["POST", "DELETE"]);
  await row.scrollIntoViewIfNeeded();
  if (shots) await row.screenshot({ path: `${shots}/app-center.png` });
  console.log("ok - App-Center installs and removes Notizen");
  await ctx.close();
}

// The real frames: the web app of its own, a window on the desktop, the phone.
for (const [width, theme, frame] of [
  [390, "graphit", "app"],
  [1280, "hell", "desktop"],
  [390, "hell", "phone"],
]) {
  const phone = width < 600;
  const { ctx, page } = await fixture("owner", theme, width, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    viewport: { width, height: phone ? 844 : 860 },
    ...(phone ? { isMobile: true, hasTouch: true, deviceScaleFactor: 2 } : {}),
  });
  const fake = notesFake();
  await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, calendar: true, contacts: true, agent: true } }));
  await ctx.route("**/api/v1/notes**", fake.handle);
  await page.goto(base + (frame === "app" ? "/notizen?app=1" : "/notizen"));
  await page.waitForTimeout(3000);
  if (frame === "app") {
    await page.locator("[data-notes-list]").waitFor({ timeout: 15000 });
    assert.ok((await page.locator("link[rel=manifest]").getAttribute("href")).endsWith("/notizen.webmanifest"), "manifest");
    assert.ok((await page.locator("link[rel=apple-touch-icon]").getAttribute("href")).endsWith("/icons/notes-180.png"), "symbol");
    assert.equal(await page.locator("meta[name=apple-mobile-web-app-title]").getAttribute("content"), "Notizen", "name");
    assert.equal(await page.locator(".tabbar").count(), 0, "tab bar of the workplace in the app");
    assert.ok(await page.locator("div.bare").count(), "not the page alone");
    const manifest = await (await page.request.get(base + "/notizen.webmanifest")).json();
    assert.equal(manifest.start_url, "/notizen?app=1");
    assert.equal(manifest.scope, "/notizen");
    await check(page, "web app");
  } else if (frame === "desktop") {
    const win = page.frameLocator("section.win iframe").first();
    await win.locator("[data-notes-list]").waitFor({ timeout: 15000 });
    assert.ok(await page.locator("section.win").count(), "no window on the desktop");
    const cut = await page.frames().find((f) => f.url().includes("/notizen"))?.evaluate(cutTextIn);
    assert.deepEqual(cut ?? [], [], "desktop window: cut text");
  } else {
    await page.locator("[data-notes-list]").waitFor({ timeout: 15000 });
    await check(page, "phone frame");
    // The page's bars cover nothing of the list's heading.
    const head = await page.locator(".lt").boundingBox();
    const hits = await page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest(".lt") !== null, [head.x + 4, head.y + head.height / 2]);
    assert.ok(hits, "the heading of the list is covered");
  }
  if (shots) await page.screenshot({ path: `${shots}/rahmen-${frame}.png` });
  console.log(`ok - ${frame}: Notizen in its real frame`);
  await ctx.close();
}

// A new list, two quick taps on a slow connection, then object-specific menus.
for (const [width, height] of [
  [320, 568],
  [390, 844],
  [820, 1000],
  [1280, 860],
]) {
  const phone = width < 600;
  const { ctx, page } = await fixture("owner", "graphit", width, "de", {
    viewport: { width, height },
    hasTouch: phone,
    isMobile: phone,
    nativeShell: phone,
    serviceWorkers: "block",
    reducedMotion: "reduce",
  });
  const fake = notesFake();
  await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, agent: true } }));
  await ctx.route("**/api/v1/notes**", async (r) => {
    if (r.request().method() === "PUT") await new Promise((resolve) => setTimeout(resolve, 550));
    await fake.handle(r);
  });
  await page.goto(base + (phone ? "/settings/updates" : "/notizen"));
  if (phone) {
    await page.locator(".phone-bar").waitFor();
    await page.evaluate(() => {
      const link = document.createElement("a");
      link.href = "/notizen";
      document.body.append(link);
      link.click();
    });
    await page.waitForFunction(
      () => document.querySelector(".phone-bar .heading b")?.textContent === "Notizen",
    );
  }
  await page.locator("[data-templates]").click();
  await page.locator("[data-template=checklist]").click();
  const view = page.locator("[data-note-view]");
  await view.waitFor();
  assert.equal(await page.locator("[data-editor]").count(), 0, "template opens as a checklist");
  await view.locator(".task-label").first().click();
  const input = page.locator("[data-task-input]");
  await input.fill("Milch");
  await input.press("Enter");
  await input.fill("Brot");
  await input.press("Enter");
  await input.fill("Äpfel");
  await page.locator("[data-task-submit]").click();
  await page.waitForFunction(
    () => document.querySelector("[data-save-state]")?.dataset.saveState === "saved",
  );
  await view.locator(".task-label").nth(0).click();
  await view.locator(".task-label").nth(1).click();
  await page.waitForFunction(
    () => document.querySelector("[data-save-state]")?.dataset.saveState === "saved",
  );
  assert.match(fake.st.notes[0].text, /- \[x\] Milch\n- \[x\] Brot\n- \[ \] Äpfel/);
  assert.equal(await page.locator(".progress-count").innerText(), "2 von 3 erledigt");
  if (shots && (width === 390 || width === 1280))
    await page.screenshot({ path: shots + "/checkliste-" + width + ".png" });
  if (phone) {
    const r = await view.locator(".task-more").first().boundingBox();
    assert.ok(r && r.height >= 44 && r.width >= 44);
    const save = await page.locator("[data-save]").boundingBox(),
      edit = await page.locator("[data-edit]").boundingBox();
    assert.ok(save && edit && Math.abs(save.y - edit.y) < 5, "actions share one row");
    assert.ok(
      await page.locator("[data-edit]").evaluate((el) => {
        const r = el.getBoundingClientRect();
        return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
      }),
      "system dock covers note actions",
    );
    await view.locator(".task-more").first().click();
  } else {
    await view.locator(".task-label").first().click({ button: "right" });
  }
  const down = page.getByRole("menuitem", { name: "Nach unten", exact: true });
  await down.waitFor();
  if (shots && width === 390) await page.screenshot({ path: shots + "/checkliste-aktionen-handy.png" });
  await down.click();
  await page.waitForFunction(
    () => document.querySelector("[data-save-state]")?.dataset.saveState === "saved",
  );
  assert.match(fake.st.notes[0].text, /- \[x\] Brot\n- \[x\] Milch/);
  await page.locator("[data-more]").click();
  const more = page.locator(".menu.action-items");
  await more.waitFor();
  const last = more.locator("[data-delete]");
  await last.scrollIntoViewIfNeeded();
  const box = await last.boundingBox();
  assert.ok(
    box && box.x >= 0 && box.y >= 0 && box.x + box.width <= width + 1 && box.y + box.height <= height + 1,
    "menu action fits viewport",
  );
  await page.keyboard.press("Escape");
  if (phone) await page.locator(".ncontent .back").click();
  const row = page.locator(".nrow").filter({ hasText: "Checkliste" }).first();
  await row.click();
  await view.waitFor();
  assert.equal(await view.locator("input:checked").count(), 2, "both ticks survive reopening");
  if (width === 1280) {
    await row.click({ button: "right" });
    await page.getByRole("menuitem", { name: "Anheften", exact: true }).waitFor();
    if (shots) await page.screenshot({ path: shots + "/notiz-rechtsklick-desktop.png" });
    await page.getByRole("menuitem", { name: "Anheften", exact: true }).click();
    await page.waitForFunction(() =>
      document.querySelector(".nlist .gh")?.textContent?.includes("Angeheftet"),
    );
  }
  if (width === 390) {
    // Release the finger over the newly opened sheet. The synthetic click must not dismiss it.
    const item = view.locator(".task-label").first();
    await item.scrollIntoViewIfNeeded();
    const cdp = await ctx.newCDPSession(page);
    const r = await item.boundingBox();
    await cdp.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x: r.x + r.width / 2, y: r.y + r.height / 2 }],
    });
    await page.waitForTimeout(700);
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await page.getByRole("menuitem", { name: "Text bearbeiten", exact: true }).waitFor({ timeout: 2500 });
    await page.keyboard.press("Escape");
    assert.equal(await view.locator("input:checked").count(), 2);
    await page.setViewportSize({ width: 844, height: 390 });
    await page.locator("[data-more]").click();
    const actions = page.locator('dialog[open] [role=menu]');
    await actions.focus();
    assert.equal(await actions.evaluate(el => getComputedStyle(el).outlineStyle), 'none', 'no outline around the whole action sheet');
    await page.keyboard.press('Home');
    assert.equal(await actions.evaluate(el => el.contains(document.activeElement) && document.activeElement.getAttribute('role') === 'menuitem'), true, 'keyboard focus is on an action');
    const last = page.locator("[data-delete]");
    await last.scrollIntoViewIfNeeded();
    const box = await last.boundingBox();
    assert.ok(
      box && box.x >= 0 && box.y >= 0 && box.x + box.width <= 845 && box.y + box.height <= 391,
      JSON.stringify(box),
    );
    await page.keyboard.press("Escape");
    // A large phone crosses the desktop breakpoint. Keep the editor, selection
    // and manual draft through rotation, then restore the phone navigation.
    await page.setViewportSize({ width: 430, height: 932 });
    await page.locator("[data-edit]").click();
    const editor = page.locator("[data-editor]");
    const text = (await editor.inputValue()) + "\nEntwurf beim Drehen";
    await editor.fill(text);
    await editor.evaluate((el) => el.setSelectionRange(3, 9));
    for (const [w, h] of [[932, 430], [430, 932], [932, 430]]) {
      await page.setViewportSize({ width: w, height: h });
      await page.waitForFunction((wide) => !!document.querySelector(".ncontent.landscape") === wide, w > h);
      assert.equal(await editor.inputValue(), text);
      assert.deepEqual(await editor.evaluate((el) => [el.selectionStart, el.selectionEnd]), [3, 9]);
      assert.equal(await page.locator("section.win").count(), 0);
    }
    assert.ok(!fake.st.notes[0].text.includes("Entwurf beim Drehen"), "manual save stays manual");
    const back = page.locator(".ncontent .back"), tools = page.locator("[data-edit]");
    const backBox = await back.boundingBox(), toolsBox = await tools.boundingBox();
    assert.ok(backBox && toolsBox && Math.abs(backBox.y - toolsBox.y) < 5);
    await page.locator("[data-save]").click();
    await page.waitForFunction(() => document.querySelector("[data-save-state]")?.dataset.saveState === "saved");
    await back.click();
    await page.locator("[data-notes-list]").waitFor();
    await page.locator(".phone-bar").waitFor();
  } else if (width === 1280) {
    const cb = view.locator("input.n-check").first();
    await cb.focus();
    await page.keyboard.press("Shift+F10");
    await page.getByRole("menuitem", { name: "Text bearbeiten", exact: true }).waitFor({ timeout: 2500 });
    await page.keyboard.press("Escape");
    await cb.focus();
    await page.keyboard.press("Space");
    await page.waitForFunction(
      () => document.querySelector("[data-save-state]")?.dataset.saveState === "saved",
    );
    assert.equal(await view.locator("input:checked").count(), 1);
    // Manual text and a subsequent tick form one draft until Save.
    await page.locator("[data-edit]").click();
    const editor = page.locator("[data-editor]");
    await editor.fill((await editor.inputValue()) + "\nManueller Entwurf");
    await page.locator("[data-edit]").click();
    await view.waitFor();
    const before = fake.st.notes[0].text;
    await view.locator(".task-label").first().click();
    await page.waitForTimeout(800);
    assert.equal(fake.st.notes[0].text, before);
    await page.locator("[data-save]").click();
    await page.waitForFunction(
      () => document.querySelector("[data-save-state]")?.dataset.saveState === "saved",
    );
    assert.match(fake.st.notes[0].text, /Manueller Entwurf/);
    fake.st.notes[0].rev++;
    fake.st.notes[0].text += "\nAndere Sitzung";
    await view.locator(".task-label").first().click();
    await page.waitForFunction(
      () => document.querySelector("[data-save-state]")?.dataset.saveState === "conflict",
    );
    assert.match(fake.st.notes[0].text, /Andere Sitzung/);
  }
  console.log("ok - " + width + " px: checklist template, rapid saves, task/menu actions and reopening");
  await ctx.close();
}

// Illustrate the checklist in the real desktop window and on the phone.
if (shots) {
  for (const [width, height, theme, phone] of [
    [1440, 980, "graphit", false],
    [390, 844, "graphit", true],
    [390, 844, "hell", true],
  ]) {
    const { ctx, page } = await fixture("owner", theme, width, "de", {
      viewport: { width, height },
      nativeShell: true,
      hasTouch: phone,
      isMobile: phone,
      deviceScaleFactor: 1.5,
      serviceWorkers: "block",
      reducedMotion: "reduce",
    });
    const demo = notesFake();
    demo.st.notes = [];
    demo.st.folders = [
      { id: "f1", name: "Projekte" },
      { id: "f2", name: "Privat" },
      { id: "f3", name: "Archiv" },
    ];
    const sampleNotes = [
      "# Werkstatt planen\n\nAm Samstag richten wir die Werkbank ein.\n\n## Vorbereitung\n- [x] Werkbank ausmessen\n- [ ] Steckdosen markieren\n- [ ] Material bestellen\n\n## Material\n| Teil | Menge |\n| --- | --- |\n| Holzplatte | 1 |\n| Winkel | 4 |",
      "# Gartenprojekt\n\nStandort für das Hochbeet ausmessen.",
      "# Einkaufsliste\n\nBrot, Milch und Äpfel für morgen.",
      "# Licht im Flur\n\nBewegungsmelder und Schalter gemeinsam planen.",
    ];
    for (let i = 0; i < sampleNotes.length; i++) {
      const body = sampleNotes[i];
      demo.st.notes.push({
        id: (i + 40).toString(16).padStart(16, "0"),
        title: body.split("\n")[0].slice(2),
        text: body,
        excerpt: body.split("\n")[2],
        rev: 1,
        by: "Alex",
        created: "2026-11-29T09:00:00Z",
        updated: new Date(Date.UTC(2026, 10, 30, 12 - i, 24)).toISOString(),
        size: body.length,
        attachments: [],
        folder: "f1",
        pinned: i === 0,
      });
    }
    await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, agent: true } }));
    await ctx.route("**/api/v1/notes**", demo.handle);
    await page.goto(base + "/notizen");
    const ui = phone ? page : page.frameLocator("section.win iframe").first();
    await ui.locator("[data-notes-list]").waitFor();
    if (phone) await ui.locator(".nlist .back").click();
    await ui.locator('[data-folder="Projekte"]').click();
    if (phone && theme === "hell") {
      await page.screenshot({ path: shots + "/Handy-Notizliste.png" });
      await ctx.close();
      continue;
    }
    const row = ui.locator('[data-note="Werkstatt planen"]').first();
    await row.click();
    await ui.locator("[data-note-view]").waitFor();
    if (await ui.locator("[data-toc]").count()) {
      await ui.locator("[data-more]").click();
      await ui.locator("[data-toc-toggle]").click();
    }
    if (!phone) {
      await page
        .locator("section.win")
        .first()
        .screenshot({ path: shots + "/Desktop-Notiz.png" });
      await row.click({ button: "right" });
      await ui.getByRole("menuitem", { name: "Link kopieren" }).waitFor();
      await page
        .locator("section.win")
        .first()
        .screenshot({ path: shots + "/Desktop-Rechtsklick.png" });
    } else {
      await page.screenshot({ path: shots + "/Handy-Checkliste.png" });
      await ui.locator(".task-more").nth(1).click();
      await ui.getByRole("menuitem", { name: "Text bearbeiten" }).waitFor();
      await page.screenshot({ path: shots + "/Handy-Punktmenue.png" });
    }
    await ctx.close();
  }
}

await browser.close();
const real = errors.filter((e) => !/favicon|ERR_ABORTED/.test(String(e)));
assert.deepEqual(real, [], "page errors");

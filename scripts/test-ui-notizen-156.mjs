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
      return json({ folders: st.folders, notes: st.notes.map(meta) });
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
      };
      st.notes.unshift(x);
      return json(x, 201);
    }
    let m = /^\/notes\/(notes|folders)\/([^/]+)\/shares$/.exec(path);
    if (m) {
      if (method === "PUT") st.shares[m[2]] = body().shares;
      return json({ id: m[2], kind: m[1], shares: st.shares[m[2]] || [] });
    }
    m = /^\/notes\/notes\/([^/]+)$/.exec(path);
    if (m) {
      const x = st.notes.find((y) => y.id === decodeURIComponent(m[1]));
      if (!x) return json({ error: { code: "notes_not_found", message: "x" } }, 404);
      if (method === "GET") return json(x);
      if (method === "PUT") {
        const b = body();
        if (b.text !== undefined) {
          if (b.rev !== x.rev) return json({ error: { code: "notes_conflict", message: "x" } }, 409);
          Object.assign(x, { text: b.text, title: title(b.text), rev: x.rev + 1, updated: now(), size: b.text.length });
          st.puts.push(b.text);
        }
        if (b.pinned !== undefined) x.pinned = b.pinned;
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
  const rgb = (c) => (c.match(/[\d.]+/g) ?? []).slice(0, 4).map(Number);
  const lum = ([r, g, b]) => {
    const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
  };
  const fg = rgb(getComputedStyle(el).color);
  let bg = null;
  for (let n = el; n && !bg; n = n.parentElement) {
    const c = rgb(getComputedStyle(n).backgroundColor);
    if (c.length >= 3 && (c.length < 4 || c[3] > 0.5)) bg = c;
  }
  if (!bg)
    bg = getComputedStyle(document.documentElement).colorScheme.includes("dark") ? [0, 0, 0] : [255, 255, 255];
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
  await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, calendar: true, contacts: true } }));
  await ctx.route("**/api/v1/notes**", fake.handle);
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

  // 2. A note with a checklist and a code block (the code without a language).
  await page.locator("[data-new-note]").click();
  await page.locator("[data-editor]").waitFor();
  await page
    .locator("[data-editor]")
    .fill("# Einkauf\n- [ ] Milch\n- [ ] Brot\n\n```\nsudo apt update\ndocker ps\n```\nEnde");
  await page.waitForTimeout(1300);
  assert.ok(fake.st.puts.at(-1)?.includes("- [ ] Milch"), "note not saved by itself");
  assert.equal(fake.st.notes[0].folder, fake.st.folders[0].id, "note not in the open folder");
  await check(page, name + " editor");
  if (shots) await page.screenshot({ path: `${shots}/${name}-bearbeiten.png` });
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

  // 4. The share dialog: per person "Ansehen" or "Bearbeiten".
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

await browser.close();
const real = errors.filter((e) => !/favicon|ERR_ABORTED/.test(String(e)));
assert.deepEqual(real, [], "page errors");

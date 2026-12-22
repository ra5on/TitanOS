// 1.81 (mobile review of 1.78: all pages, five phone sizes, upright and
// sideways). Checks with isolated API data, nothing reaches a NAS:
// 1. Dialogs: a tap opens the dialogs of several pages at 390 × 844 and
//    844 × 390; in every one "Speichern"/"Abbrechen" (.dialog-actions) stay
//    at the bottom of the window while the content scrolls above them, and
//    at the end of the scrolling nothing lies under them. The list of the
//    dialogs that scroll is printed.
// 2. Sideways (844 × 390, 932 × 430, 667 × 375) the bar on top and the tab
//    bar take at most 90 px together (were 140), the tabs keep their names;
//    with the notch's insets (CDP) bar, tabs and page stay beside it.
//    Upright the bars are as before.
// 3. Keyboard (visualViewport made smaller, as iOS does): the tab bar hides,
//    the field with the focus moves above the keyboard and below the bar;
//    in a dialog the sheet stands on the keyboard with its buttons in sight.
//    Closed again, the tab bar is back.
// 4. Kontakte: no level (lists, list, contact, form) is wider than the
//    screen at 320, 375, 390 and 430 px.
// 5. Tap targets: on the main pages every button, link in a list, switch
//    and tab takes a touch on 44 × 44 px (the share is printed; was 54 of
//    304 = 17.8 %). A touch 21 px beside the centre of a target drawn
//    smaller still reaches it. With a mouse (1440 px) the sizes stay.
// 7. VM screen: by touch its buttons are 44 px high (were 28) and it keeps
//    beside the notch; with a mouse they stay 28 px.
//
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5190 node scripts/test-ui-181.mjs
// UI_ONLY=1,3 runs only those parts.
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory, smallTapTargets } from "./test-ui-fixtures.mjs";
import { contactsState, installContacts } from "./test-ui-kontakte-fixtures.mjs";
const pw = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await pw.chromium.launch({
  headless: true,
  ...(process.env.BROWSER_EXECUTABLE ? { executablePath: process.env.BROWSER_EXECUTABLE } : {}),
});
const base = process.env.UI_URL || "http://127.0.0.1:5190";
const out = process.env.UI_OUTPUT || "out/validation/ui-181";
const only = process.env.UI_ONLY?.split(",");
const part = (n) => !only || only.includes(String(n));
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);
const shot = (page, name) => page.screenshot({ path: `${out}/${name}.png` });

/** A phone (touch, pointer: coarse) of w × h in the phone's frame. */
async function phone(w, h, path, { role = "owner", ready } = {}) {
  const made = await create(role, "graphit", w, "de", {
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 2,
    viewport: { width: w, height: h },
    serviceWorkers: "block",
    nativeShell: true,
  });
  if (ready) await ready(made);
  await made.page.goto(base + path);
  return made;
}

/** The notch's insets, as an iPhone held sideways has them (CDP). */
async function notch(page, insets) {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets });
}

// ---------------------------------------------------------------- 1. dialogs
if (part(1)) {
  /** The last open dialog with .dialog-actions, measured at the top and at the end. */
  const measure = () => {
    const d = [...document.querySelectorAll("dialog[open]")].at(-1);
    const a = d?.querySelector(".dialog-actions");
    if (!d || !a || !d.querySelector("h2")) return null;
    const st = getComputedStyle(d);
    const inner = () => d.getBoundingClientRect().bottom - parseFloat(st.borderBottomWidth);
    d.scrollTop = 0;
    const scrolls = d.scrollHeight > d.clientHeight + 1;
    const top = a.getBoundingClientRect();
    const plate = getComputedStyle(a, "::before");
    const r = {
      title: d.querySelector("h2").textContent.trim(),
      scrolls,
      marked: d.hasAttribute("data-overflows"),
      plate: plate.content !== "none" && plate.position === "absolute",
      // In sight at the top: inside the window, above its bottom padding.
      seen: top.top >= d.getBoundingClientRect().top && top.bottom <= inner() + 1,
      gap: Math.round(inner() - top.bottom),
      pad: parseFloat(st.paddingBottom),
    };
    // At the end: the part before the buttons is not under them.
    d.scrollTop = d.scrollHeight;
    const end = a.getBoundingClientRect();
    const under = [...d.querySelectorAll("*")].filter((el) => {
      if (el.contains(a) || a.contains(el)) return false;
      // What follows the buttons (a note below them) is not content above them.
      if (a.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING) return false;
      const b = el.getBoundingClientRect();
      return b.height > 0 && b.width > 0 && b.bottom > end.top + 1 && b.top < end.bottom;
    });
    r.endFree = under.length === 0;
    r.under = under.slice(0, 3).map((el) => el.tagName + "." + el.className);
    d.scrollTop = 0;
    return r;
  };
  const pages = [
    "/shares",
    "/users",
    "/storage",
    "/vms",
    "/settings/network",
    "/tools/scripts",
    "/settings/backups/data",
    "/settings/api",
  ];
  for (const [w, h] of [
    [390, 844],
    [844, 390],
  ]) {
    const found = new Map();
    for (const path of pages) {
      const { ctx, page } = await phone(w, h, path);
      await page.locator(".phone-page").waitFor({ timeout: 15000 });
      await page.waitForTimeout(1200);
      const buttons = () => page.locator("main button:visible");
      const count = Math.min(await buttons().count(), 40);
      for (let i = 0; i < count; i++) {
        const button = buttons().nth(i);
        if (!(await button.count())) break;
        const at = page.url();
        try {
          await button.click({ timeout: 1500 });
        } catch {
          continue;
        }
        await page.waitForTimeout(350);
        const m = await page.evaluate(measure);
        if (m && !found.has(`${path} › ${m.title}`)) {
          found.set(`${path} › ${m.title}`, m);
          if (m.scrolls && found.size < 40)
            await shot(page, `1-dialog-${w}x${h}-${found.size}`);
        }
        if (await page.locator("dialog[open]").count()) {
          await page.keyboard.press("Escape");
          await page.waitForTimeout(200);
        }
        if ((await page.locator("dialog[open]").count()) || page.url() !== at) {
          await page.goto(base + path);
          await page.locator(".phone-page").waitFor({ timeout: 15000 });
          await page.waitForTimeout(800);
        }
      }
      await ctx.close();
    }
    const scrolling = [...found].filter(([, m]) => m.scrolls);
    console.log(`1. ${w}×${h}: ${found.size} dialogs with buttons, ${scrolling.length} scroll:`);
    for (const [name] of scrolling) console.log(`   ${name}`);
    assert.ok(found.size >= 10, `${w}×${h}: dialogs found (${found.size})`);
    assert.ok(scrolling.length >= (w > h ? 8 : 4), `${w}×${h}: dialogs that scroll`);
    for (const [name, m] of found) {
      assert.ok(m.seen, `${w}×${h} ${name}: buttons in sight (${JSON.stringify(m)})`);
      assert.equal(m.marked, m.scrolls, `${w}×${h} ${name}: marked as scrolling`);
      if (m.scrolls) {
        // They stand on the window's bottom padding, a plate behind them.
        assert.ok(Math.abs(m.gap - m.pad) <= 2, `${w}×${h} ${name}: at the bottom (${m.gap}/${m.pad})`);
        assert.ok(m.plate, `${w}×${h} ${name}: plate behind the buttons`);
        assert.ok(m.endFree, `${w}×${h} ${name}: nothing under the buttons at the end`);
      }
    }
  }
}

// ------------------------------------------------------------- 2. sideways
/** Height the bar on top and the tab bar take from the screen. */
const bars = () => {
  const bar = document.querySelector(".phone-bar").getBoundingClientRect();
  const tabs = document.querySelector("[data-phone-tabs]").getBoundingClientRect();
  return {
    bar: Math.round(bar.bottom),
    tabs: Math.round(innerHeight - tabs.top),
    covered: Math.round(bar.bottom + innerHeight - tabs.top),
    left: Math.round(tabs.left),
    right: Math.round(innerWidth - tabs.right),
    tabsBottom: Math.round(innerHeight - tabs.bottom),
    names: [...document.querySelectorAll("[data-phone-tabs] a")].map((a) => {
      const span = a.querySelector("span");
      const r = span.getBoundingClientRect();
      return { text: span.textContent.trim(), seen: r.width > 0 && r.height > 0, h: Math.round(a.getBoundingClientRect().height) };
    }),
    barPad: parseFloat(getComputedStyle(document.querySelector(".phone-bar")).paddingLeft),
    // The page's content (a toolbar may reach to the edge with its background).
    pageLeft: Math.round(
      Math.min(
        ...[...document.querySelectorAll(".phone-page :is(.tile, section, p, h2, .btn)")]
          .filter((el) => el.getClientRects().length && !el.closest(".win-toolbar"))
          .map((el) => el.getBoundingClientRect().left),
      ),
    ),
  };
};
if (part(2)) {
  for (const [w, h] of [
    [844, 390],
    [932, 430],
    [667, 375],
  ]) {
    for (const path of ["/storage", "/settings/network"]) {
      const { ctx, page } = await phone(w, h, path);
      await page.locator("[data-phone-tabs]").waitFor({ timeout: 15000 });
      await page.waitForTimeout(600);
      const m = await page.evaluate(bars);
      assert.ok(m.covered <= 90, `${w}×${h} ${path}: bars ${m.covered} px (bar ${m.bar}, tabs ${m.tabs})`);
      for (const n of m.names) {
        assert.ok(n.seen && n.text, `${w}×${h}: tab "${n.text}" with its name`);
        assert.ok(n.h >= 44, `${w}×${h}: tab "${n.text}" ${n.h} px high`);
      }
      assert.deepEqual(await page.evaluate(cutTextIn), [], `${w}×${h} ${path}: no cut text`);
      if (path === "/storage") {
        console.log(`2. ${w}×${h}: bar ${m.bar} + tabs ${m.tabs} = ${m.covered} px`);
        await shot(page, `2-quer-${w}x${h}`);
      }
      await ctx.close();
    }
  }
  // With the notch at the left and the home indicator below.
  {
    const { ctx, page } = await phone(844, 390, "/storage");
    await notch(page, { top: 0, left: 47, right: 47, bottom: 21 });
    await page.locator("[data-phone-tabs]").waitFor({ timeout: 15000 });
    await page.waitForTimeout(600);
    const m = await page.evaluate(bars);
    assert.ok(m.barPad >= 47, `notch: bar's padding ${m.barPad}`);
    assert.ok(m.left >= 47 && m.right >= 47, `notch: tabs beside it (${m.left}/${m.right})`);
    assert.ok(m.tabsBottom >= 21, `notch: tabs above the home indicator (${m.tabsBottom})`);
    assert.ok(m.pageLeft >= 47, `notch: the page beside it (${m.pageLeft})`);
    assert.ok(m.covered <= 90 + 21, `notch: bars ${m.covered} px`);
    await shot(page, "2-quer-notch");
    await ctx.close();
  }
  // Upright nothing changed: 64 px bar, names below the symbols.
  {
    const { ctx, page } = await phone(390, 844, "/storage");
    await page.locator("[data-phone-tabs]").waitFor({ timeout: 15000 });
    await page.waitForTimeout(600);
    const m = await page.evaluate(bars);
    assert.equal(m.bar, 64, "upright: bar as before");
    assert.ok(m.names.every((n) => n.seen && n.h >= 54), "upright: tabs as before");
    await ctx.close();
  }
}

// ------------------------------------------------------------- 3. keyboard
/**
 * The page's visualViewport replaced before any script runs: window.__keyboard(px)
 * makes what can be seen px lower, as iOS does when its keyboard opens
 * (the window keeps its height); __keyboard(0) closes it.
 */
function fakeViewport() {
  const fake = new EventTarget();
  let keyboard = 0;
  const get = {
    width: () => innerWidth,
    height: () => innerHeight - keyboard,
    offsetTop: () => 0,
    offsetLeft: () => 0,
    pageTop: () => scrollY,
    pageLeft: () => scrollX,
    scale: () => 1,
  };
  for (const [key, value] of Object.entries(get)) Object.defineProperty(fake, key, { get: value });
  Object.defineProperty(window, "visualViewport", { configurable: true, get: () => fake });
  window.__keyboard = (px) => {
    keyboard = px;
    fake.dispatchEvent(new Event("resize"));
  };
  // iOS pans what can be seen while someone scrolls with the keyboard open.
  window.__panned = () => fake.dispatchEvent(new Event("scroll"));
}
const KEYBOARD = 320;
if (part(3)) {
  const state = () =>
    page3.evaluate(() => {
      const tabs = document.querySelector("[data-phone-tabs]");
      const el = document.activeElement;
      const r = el.getBoundingClientRect();
      return {
        open: document.documentElement.hasAttribute("data-keyboard"),
        tabs: tabs ? getComputedStyle(tabs).visibility : "none",
        top: Math.round(r.top),
        bottom: Math.round(r.bottom),
        bar: Math.round(document.querySelector(".phone-bar")?.getBoundingClientRect().bottom ?? 0),
        field: el.tagName,
      };
    });
  let page3;
  // A field low on a page: under the tab bar before the keyboard opens.
  {
    const { ctx, page } = await phone(390, 844, "/shares", {
      ready: ({ ctx }) => ctx.addInitScript(fakeViewport),
    });
    page3 = page;
    await page.locator("[data-phone-tabs]").waitFor({ timeout: 15000 });
    await page.waitForTimeout(800);
    // The page's first text field, scrolled to where the tab bar lies.
    const placed = await page.evaluate(() => {
      const field = [...document.querySelectorAll(".phone-page input:not([type=checkbox], [type=radio], [type=range])")].find(
        (el) => el.getClientRects().length,
      );
      if (!field) return null;
      // Room above it, so that it can lie low on the screen.
      const room = document.createElement("div");
      room.style.height = "900px";
      document.querySelector(".phone-page").prepend(room);
      const tabs = document.querySelector("[data-phone-tabs]").getBoundingClientRect();
      window.scrollBy(0, field.getBoundingClientRect().top - (tabs.top + 6));
      field.focus({ preventScroll: true });
      const r = field.getBoundingClientRect();
      return { under: r.top < tabs.bottom && r.bottom > tabs.top };
    });
    assert.ok(placed?.under, "keyboard: the field lies under the tab bar first");
    await page.evaluate((px) => window.__keyboard(px), KEYBOARD);
    await page.waitForTimeout(250);
    let s = await state();
    assert.ok(s.open, "keyboard: noticed");
    assert.equal(s.tabs, "hidden", "keyboard: tab bar hidden");
    assert.ok(s.bottom <= 844 - KEYBOARD, `keyboard: field above it (${s.bottom})`);
    assert.ok(s.top >= s.bar, `keyboard: field below the bar (${s.top}/${s.bar})`);
    await shot(page, "3-tastatur-seite");
    // Scrolling with the keyboard open: the page stays where it was scrolled to.
    const scrolled = await page.evaluate(async () => {
      window.scrollBy(0, -300);
      const at = scrollY;
      window.__panned();
      await new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)));
      return { at, now: scrollY };
    });
    assert.equal(scrolled.now, scrolled.at, "keyboard open: scrolling is not pulled back to the field");
    await page.evaluate(() => document.activeElement.blur());
    await page.evaluate(() => window.__keyboard(0));
    await page.waitForTimeout(250);
    s = await state();
    assert.ok(!s.open && s.tabs === "visible", "keyboard closed: tab bar back");
    console.log("3. keyboard: tab bar hidden, field moved above it, back when closed");
    await ctx.close();
  }
  // In a dialog: the sheet stands on the keyboard, field and buttons in sight.
  {
    const { ctx, page } = await phone(390, 844, "/users", {
      ready: ({ ctx }) => ctx.addInitScript(fakeViewport),
    });
    page3 = page;
    await page.getByRole("button", { name: "Neues Konto" }).first().click();
    const dialog = page.locator("dialog[open]");
    await dialog.waitFor();
    const last = dialog.locator("input:not([type=checkbox])").last();
    await last.focus();
    await page.evaluate((px) => window.__keyboard(px), KEYBOARD);
    await page.waitForTimeout(300);
    const m = await page.evaluate(() => {
      const d = document.querySelector("dialog[open]");
      const a = d.querySelector(".dialog-actions").getBoundingClientRect();
      const f = document.activeElement.getBoundingClientRect();
      return {
        open: document.documentElement.hasAttribute("data-keyboard"),
        dialogBottom: Math.round(d.getBoundingClientRect().bottom),
        actions: Math.round(a.bottom),
        fieldTop: Math.round(f.top),
        fieldBottom: Math.round(f.bottom),
        dialogTop: Math.round(d.getBoundingClientRect().top),
      };
    });
    assert.ok(m.open, "dialog: keyboard noticed");
    assert.ok(m.dialogBottom <= 844 - KEYBOARD + 1, `dialog: on the keyboard (${m.dialogBottom})`);
    assert.ok(m.actions <= 844 - KEYBOARD, `dialog: buttons in sight (${m.actions})`);
    assert.ok(m.fieldBottom <= m.actions && m.fieldTop >= m.dialogTop, `dialog: field in sight ${JSON.stringify(m)}`);
    await shot(page, "3-tastatur-dialog");
    await ctx.close();
  }
}

// ------------------------------------------------------------- 4. Kontakte
if (part(4)) {
  // The levels with contacts, an empty address book, and the list that
  // could not be loaded (the shared fixtures have no contacts: the row
  // "‹ Listen" above the notice was 8 px wider than the screen).
  const empty = () => ({ ...contactsState(), contacts: [], groups: [] });
  const cases = [
    ...["?side=1", "", "?id=anna.vcf", "?id=anna.vcf&edit=1", "?new=1"].map((level) => [level, contactsState]),
    ["", empty],
    ["?id=anna.vcf", empty],
    ["", null],
    ["?side=1", null],
  ];
  for (const w of [320, 375, 390, 430]) {
    for (const [level, data] of cases) {
      const { ctx, page } = await phone(w, 844, "/contacts" + level, {
        role: "user",
        ready: ({ ctx }) => (data ? installContacts(ctx, data()) : null),
      });
      await page.locator(".contacts.levels.compact, .cf.levels.compact").first().waitFor({ timeout: 15000 });
      await page.waitForTimeout(900);
      const m = await page.evaluate(() => ({
        scroll: document.documentElement.scrollWidth,
        client: document.documentElement.clientWidth,
        wide: [...document.querySelectorAll("main *")]
          .filter((el) => el.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5)
          .slice(0, 3)
          .map((el) => el.tagName + "." + el.className),
      }));
      const tag = `Kontakte ${w} px ${level || "list"} ${data ? (data === empty ? "empty" : "") : "not loaded"}`;
      assert.ok(m.scroll <= m.client, `${tag}: ${m.scroll} > ${m.client} ${m.wide}`);
      assert.deepEqual(m.wide, [], `${tag}: nothing beyond the right edge`);
      if (w === 320 && level === "" && !data) await shot(page, "4-kontakte-320-nicht-geladen");
      await ctx.close();
    }
  }
  console.log("4. Kontakte: no level wider than 320, 375, 390, 430 px");
}

// ----------------------------------------------------------- 5. tap targets
const MAIN_PAGES = [
  "/",
  "/?phone=apps",
  "/files",
  "/settings",
  "/storage",
  "/shares",
  "/docker",
  "/docker/apps/web",
  "/vms",
  "/lxc",
  "/users",
  "/apps",
  "/plugins",
  "/contacts",
  "/mail",
  "/calendar",
  "/notifications",
  // (/nvr: the shared fixtures have no NVR set-up; its page throws there.)
  "/account",
  "/tools",
  "/tools/scripts",
  "/tools/tasks",
  "/tools/logs",
  "/tools/disks",
  "/settings/appearance",
  "/settings/network",
  "/settings/updates",
  "/settings/backups",
  "/settings/access",
  "/settings/notifications",
  "/settings/energy",
  "/settings/about",
];
/** A touch 21 px beside the centre of a target drawn smaller than 44 px reaches it. */
function reachedBeside() {
  const missed = [];
  const sel = 'button, a[href], [role="tab"], [role="switch"], summary, input[type="checkbox"]';
  for (const el of document.querySelectorAll(sel)) {
    // A check box in a label is touched through the label.
    const target = el.matches("input") && el.closest("label") ? el.closest("label") : el;
    const r = target.getBoundingClientRect();
    if (!r.width || (r.width >= 43.5 && r.height >= 43.5)) continue;
    if (el.closest('[aria-hidden="true"], [inert], [data-contact-index]')) continue;
    if (getComputedStyle(el).visibility !== "visible") continue;
    if (el.tagName === "A" && getComputedStyle(el).display === "inline" && el.closest("p, .hint, .muted, small")) continue;
    const cx = r.left + r.width / 2;
    const cy = r.top + r.height / 2;
    const points = [];
    if (r.height < 43.5) points.push([cx, cy - 21], [cx, cy + 21]);
    if (r.width < 43.5) points.push([cx - 21, cy], [cx + 21, cy]);
    // Only where the points are on the screen and not under a bar.
    if (points.some(([x, y]) => x < 0 || y < 70 || x > innerWidth || y > innerHeight - 90)) continue;
    for (const [x, y] of points) {
      const hit = document.elementFromPoint(x, y);
      if (!hit) continue;
      // Another target right beside it takes its own touch: not a miss of this one.
      const other = hit.closest(sel);
      if (other && other !== target && !target.contains(other) && !other.contains(target)) continue;
      if (!(hit === target || target.contains(hit) || (el.labels && [...el.labels].some((l) => l.contains(hit))))) {
        missed.push(`${el.tagName.toLowerCase()}.${el.className} "${(el.getAttribute("aria-label") || el.textContent).trim().slice(0, 24)}" at ${Math.round(x - cx)},${Math.round(y - cy)}`);
        break;
      }
    }
  }
  return missed;
}
if (part(5)) {
  let total = 0;
  const small = [];
  const missed = [];
  for (const path of MAIN_PAGES) {
    const { ctx, page } = await phone(390, 844, path);
    await page.waitForLoadState("networkidle").catch(() => {});
    await page.waitForTimeout(1500);
    const r = await page.evaluate(smallTapTargets);
    total += r.total;
    small.push(...r.small.map((s) => `${path}: ${s}`));
    missed.push(...(await page.evaluate(reachedBeside)).map((s) => `${path}: ${s}`));
    await ctx.close();
  }
  console.log(`5. tap targets: ${small.length} of ${total} under 44 × 44 px (${((100 * small.length) / total).toFixed(1)} %) on ${MAIN_PAGES.length} pages`);
  for (const s of small) console.log(`   ${s}`);
  assert.deepEqual(small, [], "every tap target 44 × 44 px");
  assert.deepEqual(missed, [], "a touch beside a small picture reaches it");
  // With a mouse the desktop's density stays.
  {
    const { ctx, page } = await create("owner", "graphit", 1440, "de", { viewport: { width: 1440, height: 900 } });
    await page.goto(base + "/settings/network");
    await page.locator(".srow-chev").first().waitFor({ timeout: 15000 });
    const net = await page.evaluate(() => ({
      coarse: matchMedia("(pointer: coarse)").matches,
      chev: [...document.querySelectorAll("button.srow-chev")].map((b) => Math.round(b.getBoundingClientRect().height)),
      tab: Math.round(document.querySelector(".tabs button")?.getBoundingClientRect().height ?? 0),
      rowBtn: [...document.querySelectorAll(".srow-ctl .btn")].map((b) => Math.round(b.getBoundingClientRect().height)),
    }));
    assert.equal(net.coarse, false, "mouse: no coarse pointer");
    assert.ok(net.chev.length && net.chev.every((h) => h === 28), `mouse: row arrows 28 px (${net.chev})`);
    assert.equal(net.tab, 34, "mouse: tabs 34 px");
    assert.ok(net.rowBtn.every((h) => h < 44), `mouse: row buttons compact (${net.rowBtn})`);
    await page.goto(base + "/settings/appearance");
    await page.locator("input.switch").first().waitFor({ timeout: 15000 });
    const look = await page.evaluate(() => {
      const s = document.querySelector("input.switch").getBoundingClientRect();
      const dot = document.querySelector(".pickdot")?.getBoundingClientRect();
      return { switch: [Math.round(s.width), Math.round(s.height)], dot: dot ? Math.round(dot.width) : 0 };
    });
    assert.deepEqual(look.switch, [51, 31], "mouse: switch 51 × 31");
    assert.equal(look.dot, 26, "mouse: colour dots 26 px");
    await ctx.close();
  }
  // By touch a switch looks the same: 51 × 31 drawn, 65 × 45 to the touch.
  {
    const { ctx, page } = await phone(390, 844, "/settings/appearance");
    await page.locator("input.switch").first().waitFor({ timeout: 15000 });
    const sw = await page.evaluate(() => {
      const el = document.querySelector("input.switch");
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return [Math.round(r.width - 2 * parseFloat(cs.borderLeftWidth)), Math.round(r.height - 2 * parseFloat(cs.borderTopWidth)), Math.round(r.width), Math.round(r.height)];
    });
    assert.deepEqual(sw, [51, 31, 65, 45], "touch: switch drawn 51 × 31, touched on 65 × 45");
    // Off and on alike: the clear border never takes the colour of the track.
    const clip = await page.evaluate(() =>
      [...document.querySelectorAll("input.switch")].map((el) => `${el.checked} ${getComputedStyle(el).backgroundClip}`),
    );
    assert.ok(clip.some((c) => c.startsWith("true")), `a switch that is on (${clip})`);
    assert.ok(clip.every((c) => c.endsWith("padding-box")), `touch: the track alone is coloured (${clip})`);
    await shot(page, "5-darstellung-touch");
    await ctx.close();
  }
}

// ------------------------------------------------------------ 7. VM screen
if (part(7)) {
  const running = async ({ ctx }) => {
    await ctx.route("**/api/v1/vms", (route) =>
      route.fulfill({
        json: {
          vms: [{ name: "source", displayName: "Source VM", state: "running", template: "linux", available: true }],
          kvm: true,
          bridge: false,
        },
      }),
    );
    // The picture's connection is not answered (no NAS); the frame is what counts.
  };
  const measure = () => {
    const win = getComputedStyle(document.querySelector(".window"));
    const bar = document.querySelector(".screen-bar");
    return {
      left: parseFloat(win.paddingLeft),
      right: parseFloat(win.paddingRight),
      barBottom: parseFloat(getComputedStyle(bar).paddingBottom),
      buttons: [...bar.querySelectorAll("button")].map((b) => Math.round(b.getBoundingClientRect().height)),
      keys: [...document.querySelectorAll(".keybar button")].map((b) => Math.round(b.getBoundingClientRect().height)),
    };
  };
  {
    const { ctx, page } = await phone(844, 390, "/vms/screen?vm=source", { ready: running });
    await notch(page, { top: 0, left: 47, right: 47, bottom: 21 });
    await page.locator(".screen-bar button").first().waitFor({ timeout: 15000 });
    await page.locator(".keybar").waitFor({ timeout: 15000 });
    await page.waitForTimeout(500);
    const m = await page.evaluate(measure);
    assert.ok(m.left >= 47 && m.right >= 47, `VM screen: beside the notch (${m.left}/${m.right})`);
    assert.ok(m.barBottom >= 21, `VM screen: above the home indicator (${m.barBottom})`);
    assert.ok(m.buttons.length >= 3 && m.buttons.every((h) => h >= 44), `VM screen: buttons ${m.buttons}`);
    assert.ok(m.keys.length && m.keys.every((h) => h >= 44), `VM screen: keys ${m.keys}`);
    assert.deepEqual(await page.evaluate(cutTextIn), [], "VM screen: no cut text");
    await shot(page, "7-vm-quer-notch");
    console.log(`7. VM screen by touch: buttons ${[...new Set(m.buttons)].join("/")} px, beside the notch ${m.left} px`);
    await ctx.close();
  }
  {
    const { ctx, page } = await create("owner", "graphit", 1440, "de", { viewport: { width: 1440, height: 900 } });
    await running({ ctx });
    await page.goto(base + "/vms/screen?vm=source");
    await page.locator(".screen-bar button").first().waitFor({ timeout: 15000 });
    const m = await page.evaluate(measure);
    assert.ok(m.buttons.every((h) => h === 28), `VM screen with a mouse: 28 px (${m.buttons})`);
    await ctx.close();
  }
}

await browser.close();
// noVNC without a NAS behind its connection (as in test-ui-docker-146).
const relevant = errors.filter((e) => !/Raw channel missing property/.test(e));
assert.deepEqual(relevant, [], relevant.join("\n"));
console.log("ok");

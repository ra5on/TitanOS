// 1.51 (PLAN 138-1, owner 29.11.2026: "unterschiedliche Transparenztöne,
// teilweise auch keine … so wie auf dem Startbildschirm. Gerade bei
// Docker"): with "Glas" every surface of a phone page – cards, groups of
// rows, segmented controls, filter pills, search fields, the bar on top –
// takes the one glass tone of the home screen. Graphit and hell, 390 px.
//   UI_URL=http://127.0.0.1:5291 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-phone-tones-151.mjs
// PROBE=1 prints the tones of every page instead of checking them.
import assert from "node:assert/strict";
import { cutTextIn, fixtureFactory, kyceVisible } from "./test-ui-fixtures.mjs";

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
async function phone(theme) {
  const made = await fixture("owner", theme, 390, "de", {
    nativeShell: true,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    isMobile: true,
    hasTouch: true,
    viewport: { width: 390, height: 844 },
  });
  made.data.prefs.appearance = {
    ...(made.data.prefs.appearance ?? {}),
    theme,
    style: "glass",
  };
  return made;
}

/** The surfaces of a page: large boxes, fields, pills and segmented
 * controls with a background of their own (not text, icons or coloured
 * symbol tiles, not status chips or buttons with an accent). */
const tones = (page) =>
  page.evaluate(() => {
    const out = new Map();
    const pick = (el) => {
      if (el.closest("dialog, [role=menu], .dropdown-panel, .toast")) return;
      const cs = getComputedStyle(el);
      if (cs.visibility === "hidden" || cs.display === "none") return;
      const r = el.getBoundingClientRect();
      if (
        r.width < 60 ||
        r.height < 28 ||
        r.bottom < 0 ||
        r.top > innerHeight * 3
      )
        return;
      const bg = cs.backgroundColor;
      const n = bg.match(/[\d.]+/g);
      if (!n || (n.length >= 4 && Number(n[3]) === 0)) return;
      // Skip what sits inside a surface (a selected segment, a button in a
      // row): only the outermost surface of a stack counts.
      let up = el.parentElement;
      while (up && up !== document.body) {
        const b = getComputedStyle(up).backgroundColor.match(/[\d.]+/g);
        if (
          b &&
          !(b.length >= 4 && Number(b[3]) === 0) &&
          up.getBoundingClientRect().width >= 60
        )
          return;
        up = up.parentElement;
      }
      if (
        el.matches(
          ".btn-primary, .btn-danger, .btn-warn, .chip.ok, .chip.warn, .chip.error, .chip.info, .srow-ico, img, svg, canvas, video, .switch, [aria-pressed=true], [aria-selected=true], [aria-checked=true], .on, .notice-warn, .notice-error, .notice-ok, .mono, pre, code, .pane, .pa-primary",
        )
      )
        return;
      const key = `${bg}`;
      const name = `${el.tagName.toLowerCase()}.${String(el.className).trim().split(/\s+/).slice(0, 2).join(".")}`;
      if (!out.has(key)) out.set(key, []);
      if (out.get(key).length < 4) out.get(key).push(name);
    };
    for (const el of document.querySelectorAll("body *")) pick(el);
    return [...out.entries()].map(([bg, names]) => `${bg}  ${names.join(" ")}`);
  });

const PAGES = [
  "/",
  "/docker",
  "/apps",
  "/files",
  "/storage",
  "/vms",
  "/settings",
  "/settings/network",
  "/settings/updates",
  "/notifications",
  "/shares",
  "/users",
  "/logs",
  "/lxc",
  "/tools",
  "/plugins",
  "/mail",
  "/calendar",
  "/contacts",
  "/settings/appearance",
  "/settings/backups",
  // Hidden since 1.98 (web/src/lib/kyce/visible.ts).
  ...(kyceVisible ? ["/settings/kyce"] : []),
  "/settings/homeassistant",
  "/settings/speech",
  "/settings/mcp",
  "/settings/phone",
  "/settings/users",
  "/settings/files",
];
const probe = process.env.PROBE === "1";
for (const theme of ["graphit", "hell"]) {
  const { ctx, page } = await phone(theme);
  const home = new Set();
  for (const path of PAGES) {
    await test(`${theme} ${path}: one glass tone like the home screen`, async () => {
      await page.goto(base + path);
      await page.waitForLoadState("networkidle").catch(() => {});
      await page.waitForTimeout(600);
      const found = await tones(page);
      if (probe) {
        console.log(`# ${theme} ${path}\n#   ` + found.join("\n#   "));
      }
      const bgs = found.map((l) => l.split("  ")[0]);
      if (path === "/") {
        for (const b of bgs) home.add(b);
        assert.ok(home.size >= 1, "home screen has a glass tone");
        return;
      }
      // Dark: the very tone of the home screen. Light: the home screen
      // stays dark (its own colours), the pages with dark text keep a
      // light glass – but one tone on the page besides the tab bar.
      const odd =
        theme === "graphit"
          ? found.filter((l) => !home.has(l.split("  ")[0]))
          : [...new Set(bgs.filter((b) => !home.has(b)))].slice(1);
      if (!probe) assert.deepEqual(odd, [], "tones beside the one glass tone");
      if (!probe)
        assert.deepEqual(await page.evaluate(cutTextIn), [], "no cut text");
    });
  }
  await ctx.close();
}
await browser.close();
if (errors.length) console.log("page errors:", errors.slice(0, 5));
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);

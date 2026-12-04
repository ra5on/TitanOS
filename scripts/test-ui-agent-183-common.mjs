// 1.83 (AP M): shared parts of the Agent UI checks for Aufträge
// (test-ui-agent-{template,approvals,kill,monitor}-183.mjs). Isolated API
// fixtures only: every request to /api/v1/personal-agent/** is answered here,
// nothing reaches a NAS.
//   UI_URL=http://127.0.0.1:5861 PLAYWRIGHT_MODULE=…/playwright/index.mjs \
//   [UI_ENGINE=chromium|webkit] [BROWSER_EXECUTABLE=…] [UI_OUTPUT=dir] node scripts/test-ui-agent-…-183.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

export const origin = process.env.UI_URL || "http://127.0.0.1:5861";
assert.ok(["localhost", "127.0.0.1", "[::1]"].includes(new URL(origin).hostname), "UI_URL must be loopback");
export const engine = process.env.UI_ENGINE || "chromium";
export const shots = process.env.UI_OUTPUT || "";

/** Desktop and phone, as the rule for the Agent asks (390 and 1280 px). */
export const sizes = [
  { width: 1280, height: 860, phone: false },
  { width: 390, height: 844, phone: true },
];

export async function launch() {
  const pw = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
  const browser = await pw[engine].launch({
    headless: true,
    executablePath: process.env.BROWSER_EXECUTABLE || undefined,
  });
  const errors = [];
  return { browser, errors, fixture: fixtureFactory(browser, errors) };
}

/** The Agent's state with an owner's settings; `over` replaces fields. */
export function agentState(over = {}) {
  return {
    chats: [],
    jobs: [],
    capabilities: [
      { id: "chat.ask", title: "chat.ask", app: "chat", effective: "auto", ceiling: "auto", preferred: "auto" },
    ],
    settings: {
      theme: "system",
      motion: "off",
      dotSize: 10,
      paused: false,
      colors: {},
      rights: {},
      notifications: { result: true, blocker: true, approval: true },
    },
    ...over,
  };
}

/**
 * Opens a context at `size` and routes the Agent's API to `handle(path, req)`,
 * which returns a JSON value (or undefined for the neutral answer). The
 * requests that change something are recorded in `calls`.
 */
export async function open(fixture, size, { role = "owner", locale = "de", handle, state }) {
  const { ctx, page } = await fixture(role, "graphit", size.width, locale, {
    serviceWorkers: "block",
    reducedMotion: "reduce",
    viewport: { width: size.width, height: size.height },
    ...(size.phone ? { isMobile: true, hasTouch: true, nativeShell: true } : {}),
  });
  const calls = [];
  await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { agent: true } }));
  await ctx.route("**/api/v1/personal-agent/**", async (r) => {
    const req = r.request();
    const url = new URL(req.url());
    const path = url.pathname.split("/personal-agent/")[1];
    const method = req.method();
    let body;
    try {
      body = req.postDataJSON();
    } catch {
      body = undefined;
    }
    // Presence (presence.ts) is no decision of the person; it stays out of the record.
    if (method !== "GET" && path !== "presence") calls.push({ method, path, body });
    const answer = await handle?.(path, { method, body, url });
    if (answer !== undefined) return r.fulfill({ json: answer });
    if (path === "state") return r.fulfill({ json: typeof state === "function" ? state() : state ?? agentState() });
    if (path === "model/readiness") return r.fulfill({ json: { state: "ready", model: "test-model" } });
    if (path === "tasks" || path === "templates" || path === "monitor/templates") return r.fulfill({ json: [] });
    if (path.startsWith("approvals")) return r.fulfill({ json: [] });
    if (path.startsWith("monitor/state")) return r.fulfill({ json: { settled: true, series: 0, rules: [] } });
    if (path === "memory") return r.fulfill({ json: { items: [] } });
    if (path === "skills") return r.fulfill({ json: { skills: [] } });
    return r.fulfill({ json: {} });
  });
  return { ctx, page, calls };
}

/** Opens Aufträge: on the desktop from the side bar, on the phone from the sheet behind ☰. */
export async function openJobs(page, size, locale = "de") {
  const label = locale === "en" ? "Jobs" : "Aufträge";
  if (size.phone) {
    await page.locator(".pa-phone-head .pa-round").first().click();
    await page.locator(".pa-drawer").getByRole("button", { name: new RegExp("^" + label) }).first().click();
  } else {
    await page.locator(".pa-nav-foot").getByRole("button", { name: new RegExp("^" + label) }).first().click();
  }
  await page.locator(".pa-sections").waitFor();
}

/** Chooses a section of Aufträge by its visible name. */
export async function section(page, name) {
  await page.locator(".pa-sections").getByRole("tab", { name }).click();
}

/**
 * No cut text and nothing wider than the screen: every element of `root`
 * fits its box (with a pixel of rounding) and the page has no sideways scroll.
 */
export async function fits(page, root, what) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  assert.ok(wide <= 1, `${what}: page scrolls sideways by ${wide}px`);
  const cut = await page.locator(root).first().evaluate((el) =>
    [el, ...el.querySelectorAll("*")]
      .filter((e) => {
        const s = getComputedStyle(e);
        if (s.display === "none" || s.visibility === "hidden" || e.closest("[hidden]")) return false;
        if (["auto", "scroll"].includes(s.overflowX)) return false;
        if (e.tagName === "svg" || e.closest("svg")) return false;
        return e.scrollWidth > e.clientWidth + 1 && e.clientWidth > 0;
      })
      .map((e) => `${e.tagName.toLowerCase()}.${[...e.classList].join(".")}: ${(e.textContent || "").trim().slice(0, 40)}`),
  );
  assert.deepEqual(cut, [], `${what}: text wider than its box`);
  const clamped = await page.locator(root).first().evaluate((el) =>
    [el, ...el.querySelectorAll("*")].filter((e) => {
      const s = getComputedStyle(e);
      return s.textOverflow === "ellipsis" || (s.webkitLineClamp && s.webkitLineClamp !== "none");
    }).length,
  );
  assert.equal(clamped, 0, `${what}: ellipsis or line clamp`);
}

export async function shot(page, name) {
  if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: false });
}

export function label(size) {
  return `${engine}, ${size.width}px`;
}

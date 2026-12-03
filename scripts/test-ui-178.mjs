// 1.78 (owner 03.12.2026): the switches of an account for its Agent in the
// account management, the rights rows of the Agent without a label around
// the choice, and the step "Prüfungen planen" after creating a volume.
//   UI_URL=http://127.0.0.1:5186 PLAYWRIGHT_MODULE=… node scripts/test-ui-178.mjs
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5186";
const shots = process.env.SHOTS || "/tmp/ui-178";
mkdirSync(shots, { recursive: true });
const browser = await playwright.chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE || undefined,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);

// 1. Account management: "KI-Agent" with its three switches.
{
  const { ctx, page } = await fixture("owner", "graphit", 1280, "de", {
    serviceWorkers: "block",
    reducedMotion: "reduce",
  });
  const access = { nas: false, cloud: false, admin: false };
  let tools = [];
  const puts = [];
  await ctx.route("**/api/v1/personal-agent/limits/**", (route) => {
    const req = route.request();
    if (req.method() === "PUT") {
      const body = req.postDataJSON();
      puts.push(body);
      Object.assign(access, body);
    }
    return route.fulfill({ json: access });
  });
  await ctx.route("**/api/v1/personal-agent/cloud-tools", (route) => {
    const req = route.request();
    if (req.method() === "PUT") tools = req.postDataJSON().accounts;
    return route.fulfill({ json: { accounts: tools } });
  });
  await page.goto(base + "/users");
  await page.getByRole("button", { name: /sam/ }).first().click();
  const section = page.getByRole("button", { name: /KI-Agent/ });
  await section.waitFor();
  await section.click();
  const nas = page.getByRole("switch", { name: /TitanOS steuern/ });
  await nas.waitFor();
  assert.equal(await nas.isChecked(), false, "user starts without TitanOS");
  await page.getByText(/Mit der Rolle Benutzer/).waitFor();
  const withTools = page.getByRole("switch", { name: /mit Werkzeugen/ });
  assert.equal(
    await withTools.isDisabled(),
    true,
    "tools need the cloud first",
  );
  await nas.click();
  await page.waitForFunction(() => true);
  await page.getByRole("switch", { name: /Externe KI \(OpenAI/ }).click();
  await assert.doesNotReject(() =>
    page.waitForFunction(
      () =>
        !document.querySelector('input[role="switch"][disabled]') ||
        [...document.querySelectorAll('input[role="switch"]')].length >= 3,
    ),
  );
  await withTools.click();
  await page.waitForTimeout(200);
  assert.deepEqual(
    puts,
    [{ nas: true }, { cloud: true }],
    "two PUTs with one field each",
  );
  assert.deepEqual(tools, ["sam"], "tools released for sam");
  await page.screenshot({ path: shots + "/account-agent.png", fullPage: true });
  // The agent admin page has no rights list any more.
  await page.goto(base + "/settings/agent");
  await page
    .getByRole("heading", { name: /Modell und Internet/ })
    .first()
    .waitFor();
  assert.equal(
    await page.locator('select[id^="pa-right-"]').count(),
    0,
    "no rights list",
  );
  assert.equal(
    await page.getByText("Konto", { exact: true }).count(),
    0,
    "no account picker",
  );
  await page.screenshot({ path: shots + "/agent-admin.png", fullPage: true });
  await ctx.close();
}

// 2. Creating a volume: the step that plans the checks.
{
  const { ctx, page } = await fixture("owner", "graphit", 1280, "de", {
    serviceWorkers: "block",
    reducedMotion: "reduce",
  });
  const planned = [
    {
      id: "j1",
      name: "Neu: RAID-Prüfung",
      kind: "raid-check",
      target: "Neu",
      enabled: true,
      every: "monthly",
      weekdays: [],
      monthDay: 1,
      time: "03:30",
    },
    {
      id: "j2",
      name: "SMART kurz: TEST4",
      kind: "smart-short",
      target: "TEST4",
      enabled: true,
      every: "weekly",
      weekdays: [3],
      monthDay: 0,
      time: "03:30",
    },
    {
      id: "j3",
      name: "SMART lang: TEST4",
      kind: "smart-long",
      target: "TEST4",
      enabled: true,
      every: "monthly",
      weekdays: [],
      monthDay: 15,
      time: "03:30",
    },
  ];
  let saved = null;
  await ctx.route("**/api/v1/storage/volumes", (route) =>
    route.request().method() === "POST"
      ? route.fulfill({ status: 201, json: { checks: { jobs: planned } } })
      : route.fallback(),
  );
  await ctx.route("**/api/v1/maintenance", (route) => {
    const req = route.request();
    if (req.method() === "PUT") {
      saved = req.postDataJSON();
      return route.fulfill({ json: { settings: saved } });
    }
    return route.fulfill({
      json: {
        settings: {
          enabled: true,
          volume: "Data",
          jobs: [
            {
              id: "old",
              name: "Alt",
              kind: "raid-check",
              target: "Data",
              every: "monthly",
              weekdays: [],
              monthDay: 2,
              time: "04:00",
            },
            ...planned,
          ],
        },
      },
    });
  });
  await page.goto(base + "/storage");
  await page.getByRole("button", { name: "Volume anlegen" }).first().click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name", { exact: false }).first().fill("Neu");
  await dialog.getByText("RAID 0", { exact: true }).first().click();
  await dialog.locator("label", { hasText: "vdd" }).first().click();
  await dialog
    .locator("label", { hasText: "unwiderruflich gelöscht" })
    .locator('input[type="checkbox"]')
    .check();
  await dialog.getByRole("button", { name: "Volume anlegen" }).last().click();
  await dialog.getByRole("heading", { name: "Prüfungen planen" }).waitFor();
  await page.screenshot({ path: shots + "/checks-step.png", fullPage: true });
  // Short test on Friday at 02:15, the long one left out.
  await dialog.getByLabel("Wochentag").selectOption("5");
  await dialog.getByLabel("Uhrzeit").nth(1).fill("02:15");
  await dialog.getByRole("checkbox", { name: /SMART-Langtest/ }).uncheck();
  await dialog.getByRole("button", { name: "Übernehmen" }).click();
  await page.waitForFunction(
    () => !document.querySelector('[role="dialog"] h3#checks-step-title'),
  );
  assert.ok(saved, "maintenance saved");
  const ids = saved.jobs.map((j) => j.id);
  assert.deepEqual(
    ids,
    ["old", "j1", "j2"],
    "the long test left out, the old job kept",
  );
  const short = saved.jobs.find((j) => j.id === "j2");
  assert.deepEqual([short.weekdays, short.time], [[5], "02:15"]);
  await ctx.close();
}

// 3. The Agent's rights: the rows are no label around the choice.
{
  const { ctx, page } = await fixture("owner", "graphit", 390, "de", {
    serviceWorkers: "block",
    reducedMotion: "reduce",
    isMobile: true,
    nativeShell: true,
    hasTouch: true,
    viewport: { width: 390, height: 844 },
  });
  const caps = ["calendar.search", "calendar.create", "nas.docker.change"].map(
    (id) => ({
      id,
      title: id,
      app: id.split(".")[0],
      effective: id.includes("search") ? "auto" : "ask",
      ceiling: "auto",
      preferred: id.includes("search") ? "auto" : "ask",
      change: !id.includes("search"),
    }),
  );
  const state = {
    chats: [],
    jobs: [],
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
  await ctx.route("**/api/v1/services/state", (r) =>
    r.fulfill({ json: { agent: true } }),
  );
  await ctx.route("**/api/v1/personal-agent/**", (route) => {
    const part = new URL(route.request().url()).pathname.split(
      "/personal-agent/",
    )[1];
    if (part === "state" || part === "settings")
      return route.fulfill({ json: state });
    if (part === "model/readiness")
      return route.fulfill({ json: { state: "ready", model: "m" } });
    return route.fulfill({
      json:
        part === "memory"
          ? { items: [] }
          : part === "skills"
            ? { skills: [] }
            : {},
    });
  });
  await page.goto(base + "/agent");
  await page.waitForTimeout(2500);
  await page.locator(".pa-phone-head .pa-round").first().click();
  await page.waitForTimeout(500);
  await page
    .locator(".pa-drawer")
    .getByRole("button", { name: /Einstellungen/ })
    .first()
    .click();
  await page.waitForTimeout(800);
  await page.locator('details[data-section="permissions"] summary').click();
  await page.locator(".pa-right-row").first().waitFor();
  assert.equal(
    await page.locator(".pa-rights label select").count(),
    0,
    "no select inside a label",
  );
  assert.ok((await page.locator(".pa-right-row select").count()) >= 2);
  await page.screenshot({ path: shots + "/agent-rights.png", fullPage: true });
  await ctx.close();
}

await browser.close();
assert.deepEqual(
  errors.filter((e) => !/favicon|ResizeObserver/.test(e)),
  [],
  "browser errors",
);
console.log("ui 178 ok");

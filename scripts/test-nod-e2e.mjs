// 2.00: end-to-end test of an account's Nod with the real Nod server
// (scripts/test-nod-e2e.sh starts everything and calls this). Chromium
// opens TitanOS by name (thor.local, mapped to 127.0.0.1 like mDNS would)
// and by IP address, on the desktop (1440 px) and on a phone (390 px), and
// checks that Nod's own page is visible on each way:
//   - the window on the desktop (direct: iframe through the app proxy,
//     with the account's pass and Nod's token),
//   - /nod (full screen, direct when the name is reached),
//   - the remote view (the viewer image with real Chromium on the NAS side,
//     opened by IP address and on the phone).
// It fails on page errors, failed requests to Nod and a blank page.
// 2.01: "desktop-app" opens Nod as the window of Nod's desktop app does
// (desktop/main/main.mjs, onBeforeSendHeaders): no pass of TitanOS, the
// desktop key as Bearer only on requests of the main frame of Nod's
// origin, nothing on others; any 401/403 on Nod's name fails it.
// NOD_E2E_ONLY=desktop runs only that.
// 2.02: copy and paste on every way (test-nod-e2e-clipboard.mjs);
// NOD_E2E_ONLY=clipboard runs only that.
// 2.03: NOD_E2E_ONLY=rights – the harness drives Nod with a model of the
// test (nod_e2e_rights_test.go); here the person confirms every card of Nod
// in the TitanOS UI ("Erlauben"), as on a NAS, until rights.json is there,
// then its cases are checked.
// Screenshots go to NOD_E2E_OUT.
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { mkdir, readFile, writeFile } from "node:fs/promises";

const pw = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const dir = process.env.NOD_E2E_DIR;
const out = process.env.NOD_E2E_OUT || `${dir}/shots`;
await mkdir(out, { recursive: true });
const info = JSON.parse(await readFile(`${dir}/info.json`, "utf8"));
const nodHost = new URL(info.nod).hostname;
const browser = await pw.chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
  args: [
    `--host-resolver-rules=MAP *.thor.local 127.0.0.1, MAP thor.local 127.0.0.1`,
  ],
});

const report = [];
const failures = [];

async function session(base, phone) {
  const ctx = await browser.newContext({
    ignoreHTTPSErrors: true,
    locale: "de-DE",
    viewport: phone
      ? { width: 390, height: 844 }
      : { width: 1440, height: 900 },
    ...(phone ? { isMobile: true, hasTouch: true, deviceScaleFactor: 2 } : {}),
  });
  const page = await ctx.newPage();
  const log = { errors: [], console: [], failed: [], nod: [] };
  page.on("pageerror", (e) => log.errors.push(String(e)));
  page.on("console", (m) => {
    if (m.type() === "error" || m.type() === "warning")
      log.console.push(`${m.type()}: ${m.text()} @ ${m.location().url}`);
  });
  page.on("requestfailed", (r) =>
    log.failed.push(`${r.method()} ${r.url()} ${r.failure()?.errorText}`),
  );
  page.on("response", (r) => {
    const u = new URL(r.url());
    if (u.hostname === nodHost)
      log.nod.push(`${r.status()} ${r.request().method()} ${u.pathname}`);
  });
  await page.goto(base + "/");
  const res = await page.evaluate(
    async ([name, password]) =>
      (
        await fetch("/api/v1/login", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ name, password }),
        })
      ).status,
    [info.user, info.password],
  );
  assert.equal(res, 200, "login");
  // The owner confirms the disclaimer once (its own dialog, not Nod's).
  await page.evaluate(async () => {
    const d = await (await fetch("/api/v1/system/disclaimer")).json();
    if (!d.accepted && d.version)
      await fetch("/api/v1/system/disclaimer", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ version: d.version }),
      });
  });
  return { ctx, page, log };
}

// Nod's page in a frame: rendered text of its own, not a blank page.
async function nodFrame(page, origin) {
  const deadline = Date.now() + 60000;
  while (Date.now() < deadline) {
    for (const f of page.frames()) {
      const u = new URL(f.url() || "about:blank");
      if (origin ? u.origin !== origin : u.hostname !== nodHost) continue;
      const text = await f
        .evaluate(() => document.body?.innerText?.trim() ?? "")
        .catch(() => "");
      // Past Nod's own "Opening Nod…" splash: its page with buttons.
      const buttons = await f
        .locator("button")
        .count()
        .catch(() => 0);
      if (text.length > 20 && !/^Opening Nod/.test(text) && buttons > 0)
        return { frame: f, text };
    }
    await page.waitForTimeout(500);
  }
  return null;
}

// The remote view's canvas shows more than one color (not blank).
async function remoteShown(page) {
  const deadline = Date.now() + 90000;
  while (Date.now() < deadline) {
    const colors = await page
      .evaluate(() => {
        const c = document.querySelector(".remote canvas");
        if (!c || !c.width) return 0;
        const d = c
          .getContext("2d")
          ?.getImageData(0, 0, c.width, c.height).data;
        if (!d) return 0;
        const seen = new Set();
        for (let i = 0; i < d.length; i += 4 * 97)
          seen.add((d[i] >> 4) * 256 + (d[i + 1] >> 4) * 16 + (d[i + 2] >> 4));
        return seen.size;
      })
      .catch(() => 0);
    if (colors > 8) return colors;
    await page.waitForTimeout(1000);
  }
  return 0;
}

async function check(name, base, phone, run) {
  const { ctx, page, log } = await session(base, phone);
  let result = "";
  try {
    result = await run(page);
  } catch (e) {
    result = "FAIL " + e.message;
  }
  await page.screenshot({ path: `${out}/${name}.png` });
  const bad = [
    ...log.errors.map((e) => "pageerror " + e),
    ...log.nod.filter((l) => /^(4|5)\d\d /.test(l)).map((l) => "nod " + l),
    // The service worker of the web UI is not registered over a
    // certificate the browser does not trust (the test's own; on a NAS
    // until its CA is installed): Chromium reports that, TitanOS works on.
    ...log.console.filter(
      (l) =>
        /^error/.test(l) &&
        !/favicon/.test(l) &&
        !/SSL certificate error occurred when fetching the script/.test(l) &&
        // VMs are not there in the test (503); by IP address the direct
        // way is refused on purpose (409 direct_unreachable).
        !/status of 503 \(\) @ \S+\/api\/v1\/vms\//.test(l) &&
        !/status of 409 \(\) @ \S+\/window\?direct=1/.test(l),
    ),
  ];
  report.push({
    name,
    base,
    phone,
    result,
    bad,
    console: log.console,
    failed: log.failed,
    nod: log.nod,
  });
  if (result.startsWith("FAIL") || bad.length)
    failures.push(`${name}: ${result} ${bad.join(" | ")}`);
  console.log(
    `${result.startsWith("FAIL") || bad.length ? "FAIL" : "ok  "} ${name}: ${result}${bad.length ? " | " + bad.join(" | ") : ""}`,
  );
  await ctx.close();
}

const byName = info.ui;
const byIP = info.ip;

const only = process.env.NOD_E2E_ONLY || "";

// 0. Nod's desktop app (2.01).
// 2.02: also by the desktop port on the NAS's address (base), no name.
async function desktopApp(phone, base = info.nod, label = "desktop-app") {
  const name = phone ? `${label}-narrow` : label;
  const ctx = await browser.newContext({
    ignoreHTTPSErrors: true,
    locale: "en-US",
    viewport: phone ? { width: 390, height: 844 } : { width: 1280, height: 820 },
  });
  const page = await ctx.newPage();
  const origin = new URL(base).origin;
  const log = { errors: [], nod: [], bearer: 0, bare: [] };
  page.on("pageerror", (e) => log.errors.push(String(e)));
  page.on("response", (r) => {
    const u = new URL(r.url());
    if (u.origin === origin) log.nod.push(`${r.status()} ${r.request().method()} ${u.pathname}`);
  });
  await page.route("**/*", (route) => {
    const req = route.request();
    let main = false;
    try {
      main = req.frame() === page.mainFrame();
    } catch {}
    if (new URL(req.url()).origin === origin && main) {
      log.bearer++;
      return route.continue({ headers: { ...req.headers(), authorization: `Bearer ${info.desktopKey}` } });
    }
    if (new URL(req.url()).origin === origin) log.bare.push(req.url());
    return route.continue();
  });
  let result = "";
  try {
    await page.goto(base + "/");
    const got = await nodFrame(page, origin);
    if (!got) throw new Error("no Nod page in the desktop app's window");
    await page.waitForTimeout(3000);
    result = "Nod shows: " + got.text.split("\n")[0];
  } catch (e) {
    result = "FAIL " + e.message;
  }
  await page.screenshot({ path: `${out}/${name}.png` });
  const bad = [
    ...log.errors.map((e) => "pageerror " + e),
    ...log.nod.filter((l) => /^(4|5)\d\d /.test(l)).map((l) => "nod " + l),
    ...log.bare.map((u) => "without Bearer " + u),
  ];
  report.push({ name, result, bad, nod: log.nod, bearer: log.bearer });
  if (result.startsWith("FAIL") || bad.length) failures.push(`${name}: ${result} ${bad.join(" | ")}`);
  console.log(`${result.startsWith("FAIL") || bad.length ? "FAIL" : "ok  "} ${name}: ${result} (${log.bearer} requests with the key)${bad.length ? " | " + bad.join(" | ") : ""}`);
  await ctx.close();
}
if (only === "" || only === "desktop") {
  if (info.desktopKey) {
    await desktopApp(false);
    await desktopApp(true);
    if (info.desktopIP) {
      await desktopApp(false, info.desktopIP, "desktop-app-ip");
      await desktopApp(true, info.desktopIP, "desktop-app-ip");
      // The connection check of the app itself, with Node's fetch.
      const { execFileSync } = await import("node:child_process");
      try {
        const said = execFileSync(process.execPath, [new URL("./test-nod-desktop-client.mjs", import.meta.url).pathname, info.desktopIP, info.desktopKey, `${dir}/ca.pem`], { encoding: "utf8" });
        console.log(said.trim().split("\n").map((l) => "     node: " + l).join("\n"));
        report.push({ name: "desktop-app-ip-node", result: said.trim() });
      } catch (e) {
        failures.push(`desktop-app-ip-node: ${e.stdout ?? ""}${e.stderr ?? ""}`);
      }
    } else failures.push("no desktop port address from the harness");
  } else failures.push("no desktop key from the harness");
}

if (only === "") {
// 1. Desktop by name: the window (direct).
await check("desktop-name-window", byName, false, async (page) => {
  await page.evaluate(() => localStorage.removeItem("titanos.layout"));
  await page.goto(byName + "/");
  await page.locator(".ico", { hasText: "Nod" }).first().click();
  const got = await nodFrame(page);
  if (!got) throw new Error("no Nod page in the window");
  await page.waitForTimeout(1500);
  return "direct, Nod shows: " + got.text.split("\n")[0];
});

// 2. /nod by name, desktop and phone (direct).
for (const phone of [false, true]) {
  await check(
    `${phone ? "phone" : "desktop"}-name-nod-page`,
    byName,
    phone,
    async (page) => {
      await page.goto(byName + "/nod");
      const got = await nodFrame(page);
      if (!got) {
        const colors = info.viewer ? await remoteShown(page) : 0;
        if (colors) return `remote view (${colors} colors)`;
        throw new Error("neither Nod's page nor the remote view");
      }
      await page.waitForTimeout(1500);
      return "direct, Nod shows: " + got.text.split("\n")[0];
    },
  );
}

// 3. The remote view: by IP address (desktop window and /nod), on the
// phone, and chosen by name with ?view=remote.
if (info.viewer) {
  await check("desktop-ip-window", byIP, false, async (page) => {
    await page.evaluate(() => localStorage.removeItem("titanos.layout"));
    await page.goto(byIP + "/");
    await page.locator(".ico", { hasText: "Nod" }).first().click();
    const colors = await remoteShown(page);
    if (!colors) throw new Error("remote view stays blank");
    await page.waitForTimeout(1500);
    return `remote view (${colors} colors)`;
  });
  for (const phone of [false, true]) {
    await check(
      `${phone ? "phone" : "desktop"}-ip-nod-page`,
      byIP,
      phone,
      async (page) => {
        await page.goto(byIP + "/nod");
        const colors = await remoteShown(page);
        if (!colors) throw new Error("remote view stays blank");
        await page.waitForTimeout(1500);
        return `remote view (${colors} colors)`;
      },
    );
  }
  await check("desktop-name-nod-remote", byName, false, async (page) => {
    await page.goto(byName + "/nod?view=remote");
    const colors = await remoteShown(page);
    if (!colors) throw new Error("remote view stays blank");
    await page.waitForTimeout(1500);
    return `remote view (${colors} colors)`;
  });
}

}

// 4. Copy and paste on every way (2.02, test-nod-e2e-clipboard.mjs).
if (only === "" || only === "clipboard") {
  const { clipboardChecks } = await import("./test-nod-e2e-clipboard.mjs");
  await clipboardChecks({ browser, info, out, report, failures, session, remoteShown, nodFrame });
}

// 5. The rights of Nod (2.03): confirm the cards in the TitanOS UI.
if (only === "rights") {
  const { ctx, page, log } = await session(byName, false);
  await page.goto(byName + "/");
  const deadline = Date.now() + 100 * 60 * 1000;
  let clicked = 0;
  // The person takes a moment: a card is confirmed 8 s after it shows, so
  // TitanOS's wait (3 s in the test) ends first and the model has to call
  // again with its own variant of the arguments.
  let since = 0;
  while (Date.now() < deadline && !existsSync(`${dir}/rights.json`)) {
    const card = page.locator("[data-approvals] article, [data-approvals] li, [data-approvals] > *").filter({ hasText: "Nod" }).first();
    const allow = page.locator("[data-approvals]").getByRole("button", { name: "Erlauben" }).first();
    if (!(await allow.count())) since = 0;
    else if (!since) since = Date.now();
    if (since && Date.now() - since > 8000) {
      since = 0;
      const said = (await card.innerText().catch(() => "")).replace(/\s+/g, " ").slice(0, 300);
      await page.screenshot({ path: `${out}/rights-card-${clicked + 1}.png` });
      await allow.click();
      clicked++;
      report.push({ name: `rights-card-${clicked}`, ok: true, detail: said });
      await page.waitForTimeout(1500);
      await page.screenshot({ path: `${out}/rights-card-${clicked}-after.png` });
    }
    await page.waitForTimeout(1000);
  }
  if (!existsSync(`${dir}/rights.json`)) failures.push("rights: the harness wrote no rights.json");
  else {
    const cases = JSON.parse(await readFile(`${dir}/rights.json`, "utf8"));
    for (const c of cases) {
      report.push({ name: `rights-${c.name}`, ok: !c.problems?.length, ...c });
      if (c.problems?.length) failures.push(`rights ${c.name}: ${c.problems.join("; ")}`);
    }
    const asked = cases.filter((c) => c.level === "ask").length;
    if (clicked < asked) failures.push(`rights: ${clicked} cards confirmed in the UI, ${asked} expected`);
  }
  if (log.errors.length) failures.push("rights: page errors " + log.errors.join(" | "));
  await ctx.close();
}

await browser.close();
await writeFile(`${out}/report.json`, JSON.stringify(report, null, 2));
assert.deepEqual(failures, [], failures.join("\n"));
console.log("ok");

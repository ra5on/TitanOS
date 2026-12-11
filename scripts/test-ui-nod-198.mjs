// 1.98 (owner 10.12.2026): Nod per account in the web UI, on a desktop and
// on a phone, with isolated API data only (nothing reaches a NAS):
//   1. Benutzer › Konto › Eigener Nod: "Rechte von Nod" (2.03: the one set), the line
//      "Nod x verfügbar" with "Auf Nod x aktualisieren" (also in the App-Center), and the model check of the
//      enable dialog with the hint OLLAMA_CONTEXT_LENGTH=65536;
//   2. Einstellungen › Nod: 2.03 a link "Rechte bearbeiten" for owners, nothing saved there;
//   3. the approval card in every view: Erlauben and Ablehnen send the
//      decision, the link of the notification (/?approval=<id>) shows it;
//   4. Kyce is hidden (desktop, settings);
//   5. the error page shows status, message and address, copyable;
//   6. links out of Nod in its direct window: the bridge of the app proxy
//      (backend/internal/appproxy/desktop.go, the real script) opens a link
//      in a new tab; when the browser blocks the tab the window shows the
//      address with "Öffnen"; a sign-in popup goes to a provider (test
//      routes) and its redirect comes back to Nod's callback.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5173 node scripts/test-ui-nod-198.mjs
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5173";
const out = process.env.UI_OUTPUT || "out/validation/nod-198";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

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

const areas = [
  { id: "files", write: true, ceiling: "write", actions: [{ id: "read", choice: "auto" }, { id: "write", choice: "ask" }, { id: "delete", choice: "ask" }] },
  { id: "mail", write: true, ceiling: "write", actions: [{ id: "read", choice: "auto" }, { id: "write", choice: "ask" }, { id: "send", choice: "ask" }, { id: "delete", choice: "ask" }] },
  { id: "docker", admin: true, write: true, ceiling: "write", actions: [{ id: "read", choice: "auto" }, { id: "write", choice: "ask" }] },
];
const channel = { current: "0.10.11", pinned: "0.10.11", available: "0.10.12", auto: false, checked: "2026-12-10T11:00:00Z" };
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

async function openAccount(page, label) {
  await page.goto(base + "/users");
  await page.locator('[data-account="sam"]').first().click();
  const apps = page.locator("button[aria-expanded]", { hasText: "Mail an" }).first();
  for (let i = 0; i < 10 && (await apps.getAttribute("aria-expanded")) !== "true"; i++) {
    await apps.click();
    await page.waitForTimeout(300);
  }
  await page.getByRole("switch", { name: "Eigener Nod" }).waitFor().catch(async (e) => {
    await page.screenshot({ path: `${out}/${label}-account-fail.png` });
    throw e;
  });
}

// 1. Account: rights, channel, model check.
for (const [label, width, phone] of views) {
  const { page } = await create("owner", "graphit", width, "de", phone ? phoneOpts(width) : {});
  const sent = { rights: [], install: 0, check: [] };
  await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) => r.fulfill({ json: { enabled: true } }));
  await page.route(/\/api\/v1\/users\/sam\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.route(/\/api\/v1\/users\/sam\/nod\/rights$/, (r) => {
    if (r.request().method() === "PUT") sent.rights.push(r.request().postDataJSON());
    r.fulfill({ json: { areas } });
  });
  await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.route(/\/api\/v1\/nod\/channel\/install$/, (r) => {
    sent.install++;
    r.fulfill({ json: { ...nodInfo, channel: { ...channel, current: "0.10.12", available: undefined } } });
  });
  await openAccount(page, label);
  // Rights of Nod (rows since 2.02): the ceiling of Docker › Ändern to "Nie".
  await page.locator("button[aria-expanded]", { hasText: "Rechte von Nod" }).first().click();
  const rights = page.locator("[data-nod-rights]");
  await rights.waitFor();
  await rights.getByRole("radiogroup", { name: "Docker (Apps und Container): Ändern" }).getByRole("radio", { name: "Nie" }).click().catch(async (e) => { await page.screenshot({ path: `${out}/${label}-rights-fail.png`, fullPage: true }); throw e; });
  await page.waitForTimeout(300);
  assert.equal(sent.rights.length, 1, label + ": rights saved");
  assert.equal(sent.rights[0].rights["docker:write"], "never", label + ": docker never");
  assert.equal(sent.rights[0].rights["files:read"], "auto", label + ": others kept");
  // Channel: "Nod 0.10.12 verfügbar", install.
  const line = page.locator("[data-nod-channel]").first();
  await line.getByText("Nod 0.10.12 verfügbar").waitFor();
  await page.screenshot({ path: `${out}/${label}-account-rights-channel.png`, fullPage: true });
  await line.getByRole("button", { name: "Auf Nod 0.10.12 aktualisieren" }).click();
  await line.getByText("Nod 0.10.12 ist aktuell.").waitFor();
  assert.equal(sent.install, 1, label + ": installed once");
  await page.close();
}

// The enable dialog of an account without Nod: the model check.
for (const [label, width, phone] of views) {
  const { page } = await create("owner", "graphit", width, "de", phone ? phoneOpts(width) : {});
  const asked = [];
  await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) => r.fulfill({ json: { enabled: true } }));
  await page.route(/\/api\/v1\/users\/sam\/nod$/, (r) => r.fulfill({ json: { ...nodInfo, nod: undefined } }));
  await page.route(/\/api\/v1\/nod\/model-check$/, (r) => {
    asked.push(r.request().postDataJSON());
    r.fulfill({ json: { reached: true, ollama: true, found: true, model: "gpt-oss:20b", tools: true, contextMax: 131072, need: 64000 } });
  });
  await openAccount(page, label);
  await page.getByRole("switch", { name: "Eigener Nod" }).click({ force: true });
  const dialog = page.getByRole("dialog");
  await dialog.waitFor();
  await dialog.getByText("Server im Heimnetz", { exact: false }).first().click();
  await dialog.locator('input[type="url"]').fill("http://192.168.10.5:11434");
  await dialog.getByRole("button", { name: "Modell prüfen" }).click();
  await dialog.getByText("gpt-oss:20b kann Werkzeuge aufrufen.").waitFor();
  await dialog.locator("[data-context-hint]").waitFor();
  assert.equal(await dialog.locator("pre").filter({ hasText: "OLLAMA_CONTEXT_LENGTH=65536" }).count(), 1, label + ": the line to set");
  await page.screenshot({ path: `${out}/${label}-enable-model-check.png` });
  assert.deepEqual(asked, [{ kind: "url", url: "http://192.168.10.5:11434", model: "gpt-oss:20b" }], label + ": checked by titand");
  await page.close();
}

// 2.01: Nod in the App-Center: "Auf Nod x aktualisieren" from the App Store;
// Einstellungen › Updates only points there.
for (const [label, width, phone] of views) {
  const { page } = await create("owner", "graphit", width, "de", phone ? phoneOpts(width) : {});
  let installs = 0;
  await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.route(/\/api\/v1\/nod\/channel\/install$/, (r) => {
    installs++;
    r.fulfill({ json: { ...nodInfo, channel: { ...channel, current: "0.10.12", available: undefined } } });
  });
  await page.goto(base + "/apps");
  const card = page.locator("[data-nod-app-center]");
  await card.getByText("Nod 0.10.12 verfügbar").waitFor();
  await page.screenshot({ path: `${out}/${label}-app-center-nod.png`, fullPage: true });
  await card.getByRole("button", { name: "Auf Nod 0.10.12 aktualisieren" }).click();
  await card.getByText("Nod 0.10.12 ist aktuell.").waitFor();
  assert.equal(installs, 1, label + ": updated once from the App-Center");
  await page.goto(base + "/settings/updates");
  await page.getByText("Nod-Updates stehen jetzt im App-Center.").waitFor();
  assert.equal(await page.locator("[data-nod-channel]").count(), 0, label + ": no Nod line in Updates");
  await page.close();
}

// 2. Einstellungen › Nod: only a link to the one set of rights.
for (const [label, width, phone] of views) {
  const { page } = await create("owner", "graphit", width, "de", phone ? phoneOpts(width) : {});
  const put = [];
  await page.route(/\/api\/v1\/nod\/rights$/, (r) => {
    if (r.request().method() === "PUT") put.push(r.request().postDataJSON());
    r.fulfill({ json: { areas, nod: true } });
  });
  await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
  await page.goto(base + "/settings/nod");
  await page.getByRole("heading", { name: "Rechte deines Nod" }).waitFor();
  assert.equal(await page.getByRole("link", { name: "Rechte bearbeiten" }).getAttribute("href"), "/users?account=alex&nod=rights");
  assert.equal(await page.locator("[data-nod-mine]").getByRole("radiogroup").count(), 0, label + ": no second place to edit");
  assert.equal(put.length, 0, label + ": nothing saved here");
  await page.getByText("Nod 0.10.12 verfügbar").waitFor();
  await page.screenshot({ path: `${out}/${label}-settings-nod.png`, fullPage: true });
  await page.close();
}

// 3. The approval card: allow, deny, the link of the notification.
for (const [label, width, phone] of views) {
  const { page } = await create("user", "graphit", width, "de", phone ? phoneOpts(width) : {});
  let open = [
    { id: "a1", by: "nod", tool: "calendar_create", summary: "Nod: Termin „Friseur“ am 12.11.2026 um 10:00 in Termine anlegen", expires: "2026-12-10T12:15:00Z" },
    { id: "b2", by: "nod", tool: "mail_send", summary: "Nod: Mail an kim@example.org senden: „Termin morgen“", expires: "2026-12-10T12:16:00Z" },
  ];
  const decided = [];
  await page.route(/\/api\/v1\/kyce-app\/approvals$/, (r) => r.fulfill({ json: { approvals: open } }));
  await page.route(/\/api\/v1\/kyce-app\/approvals\/[^/]+$/, (r) => {
    const id = r.request().url().split("/").pop();
    decided.push([id, r.request().postDataJSON().approve]);
    open = open.filter((a) => a.id !== id);
    r.fulfill({ json: { id, state: "approved" } });
  });
  await page.goto(base + "/?approval=b2");
  const cards = page.locator("[data-approvals]");
  await cards.waitFor();
  // The link's card first.
  const first = cards.locator("[data-approval]").first();
  assert.equal(await first.getAttribute("data-approval"), "b2", label + ": linked card first");
  await page.screenshot({ path: `${out}/${label}-approval-cards.png` });
  await first.getByRole("button", { name: "Ablehnen" }).click();
  await cards.locator('[data-approval="a1"]').getByRole("button", { name: "Erlauben" }).click();
  await cards.waitFor({ state: "detached" });
  assert.deepEqual(decided, [["b2", false], ["a1", true]], label + ": decisions sent");
  await page.close();
}

// 4. Kyce is hidden.
{
  const { ctx, page } = await create("owner", "graphit", 1440, "de", { serviceWorkers: "block" });
  await ctx.addInitScript(() => localStorage.removeItem("titanos.layout"));
  await page.goto(base + "/");
  await page.waitForSelector(".desktop, .home, .nord-home", { timeout: 15000 });
  await page.waitForTimeout(500);
  assert.equal(await page.locator(".ico", { hasText: "Kyce" }).count(), 0, "no Kyce on the desktop");
  await page.close();
}
{
  const { page } = await create("owner", "graphit", 1280, "de");
  await page.goto(base + "/settings");
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${out}/desktop-settings-home.png`, fullPage: true });
  await page.getByText("Was dein eigener Nod am NAS darf", { exact: false }).first().waitFor();
  assert.equal(await page.getByText("Kyce", { exact: true }).count(), 0, "no Kyce in the settings");
  await page.close();
}

// 5. The error page: a part of the program that cannot be loaded (the
// module of Über TitanOS is blocked during the navigation). The page shows
// status, message and address in full and copies them.
for (const [label, width, phone] of views) {
  const { ctx, page } = await create("owner", "graphit", width, "de", phone ? phoneOpts(width) : {});
  await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: base });
  await page.goto(base + "/settings");
  await page.getByText("Über TitanOS", { exact: true }).first().waitFor();
  await page.route(/\/src\/routes\/settings\/about\/\+page\.svelte/, (r) => r.abort());
  const before = errors.length;
  await page.getByText("Über TitanOS", { exact: true }).first().click();
  const tile = page.locator("section.tile[role=alert]");
  await tile.waitFor().catch(async (e) => {
    await page.screenshot({ path: `${out}/${label}-error-fail.png` });
    throw e;
  });
  const shown = await tile.locator("pre").innerText();
  assert.match(shown, /500/, label + ": status shown");
  assert.match(shown, /settings\/about/, label + ": address shown");
  assert.match(shown, /import|module|fetch/i, label + ": the real cause shown: " + shown);
  await tile.locator("button.btn").click();
  await tile.getByRole("status").waitFor();
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  assert.equal(copied, shown.trim(), label + ": the details copied");
  await page.screenshot({ path: `${out}/${label}-error-page.png` });
  // The blocked module was logged on purpose (hooks.client.ts).
  errors.splice(before);
  await page.close();
}

// 6. Links out of Nod's direct window.
const goSource = await readFile(new URL("../backend/internal/appproxy/desktop.go", import.meta.url), "utf8");
const bridge = goSource.split("const personalDesktopScript = `")[1].split("`")[0];
const NOD = "nod-ab12cd34ef";
const origin = `https://${NOD}.titan.local`;
const nodPage = `<!doctype html><html><head><script src="/.titanos/desktop.js"></script><title>Nod</title></head><body>
<p>Nod</p>
<a id="ext" href="https://docs.example.org/quelle">Quelle</a>
<button id="signin" onclick="window.nodDesktop.openExternal('https://provider.test/authorize?redirect_uri=' + encodeURIComponent(location.origin + '/api/models/oauth/callback') + '&state=s1')">Mit ChatGPT anmelden</button>
<button id="blocked" onclick="window.parent.postMessage({ titanos: 'open', url: 'https://accounts.example.org/o/oauth2/auth?x=1' }, '*')">blockiert</button>
<script>parent.postMessage({ type: 'titanos-direct', ok: true }, '*');</script>
</body></html>`;
for (const [label, width, phone] of views) {
  if (phone) continue; // the phone opens Nod in the remote view (test-ui-nod-open.mjs)
  const { ctx, page } = await create("owner", "graphit", width, "de", { serviceWorkers: "block" });
  await ctx.addInitScript(() => localStorage.removeItem("titanos.layout"));
  await page.route("**/api/v1/apps/mine", (r) =>
    r.fulfill({ json: { apps: [{ app: NOD, title: "Nod", icon: "/icons/nod.svg", url: origin, running: true, stream: "nod" }] } }),
  );
  await page.route(/\/api\/v1\/apps\/[^/]+\/window/, (r) =>
    r.fulfill({ json: { url: `${origin}/.titanos/enter?t=x`, expires: "2026-12-10T14:00:00Z" } }),
  );
  const callbacks = [];
  await ctx.route(`${origin}/**`, (r) => {
    const url = new URL(r.request().url());
    if (url.pathname === "/.titanos/desktop.js")
      return r.fulfill({ contentType: "text/javascript", body: bridge });
    if (url.pathname === "/api/models/oauth/callback") {
      callbacks.push(url.search);
      return r.fulfill({ contentType: "text/html", body: "<!doctype html><title>Angemeldet</title><p>Verbunden mit ChatGPT</p>" });
    }
    return r.fulfill({ contentType: "text/html", body: nodPage });
  });
  await ctx.route("https://docs.example.org/**", (r) => r.fulfill({ contentType: "text/html", body: "<!doctype html><title>Quelle</title><p>Quelle</p>" }));
  await ctx.route("https://accounts.example.org/**", (r) => r.fulfill({ contentType: "text/html", body: "<!doctype html><title>Anmeldung</title>" }));
  // The provider sends the person back to Nod's callback (by a script: a
  // 302 from route.fulfill ends in Chromium's error page in this harness).
  await ctx.route("https://provider.test/**", (r) => {
    const url = new URL(r.request().url());
    const back = url.searchParams.get("redirect_uri") + "?code=c1&state=" + url.searchParams.get("state");
    return r.fulfill({ contentType: "text/html", body: `<!doctype html><title>Anbieter</title><script>location.replace(${JSON.stringify(back)})</script>` });
  });
  await page.goto(base + "/nod");
  const frame = page.frameLocator(`iframe[src^="${origin}"]`);
  await frame.locator("#ext").waitFor();
  // A link to another site: a tab, the frame stays at Nod.
  const [tab] = await Promise.all([ctx.waitForEvent("page"), frame.locator("#ext").click()]);
  await tab.waitForLoadState();
  assert.equal(tab.url(), "https://docs.example.org/quelle", "link in a new tab");
  await tab.close();
  await frame.locator("#signin").waitFor();
  // The sign-in: a tab at the provider, its redirect back to Nod's callback.
  const [signin] = await Promise.all([ctx.waitForEvent("page"), frame.locator("#signin").click()]);
  await signin.waitForURL(`${origin}/api/models/oauth/callback**`).catch((e) => { throw new Error("sign-in tab at " + signin.url() + ": " + e.message); });
  await signin.getByText("Verbunden mit ChatGPT").waitFor();
  assert.deepEqual(callbacks, ["?code=c1&state=s1"], "the provider's redirect reached Nod");
  await signin.close();
  // A blocked tab: the window shows the address and opens it on a click.
  await frame.locator("#blocked").click();
  const ask = page.locator("[data-open-ask]");
  await ask.getByText("accounts.example.org", { exact: false }).first().waitFor();
  await page.screenshot({ path: `${out}/${label}-nod-open-ask.png` });
  const [opened] = await Promise.all([ctx.waitForEvent("page"), ask.getByRole("button", { name: "Öffnen" }).click()]);
  await opened.waitForLoadState();
  assert.match(opened.url(), /^https:\/\/accounts\.example\.org\/o\/oauth2\/auth/, "opened on the click");
  await ask.waitFor({ state: "detached" });
  await page.close();
}

await browser.close();
assert.deepEqual(errors, [], errors.join("\n"));
console.log("ok");

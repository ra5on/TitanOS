// 2.01 (owner 10.12.2026): "Desktop-App verbinden" for Nod's desktop app, on
// a desktop (1280 px) and a phone (390 px), in German and English, with
// isolated API data only (nothing reaches a NAS):
//   1. Einstellungen › Nod: off by default; switching on shows the server
//      address and the key (hidden until "Anzeigen"), the steps, the
//      certificate download; 2.02: the address of the desktop port
//      (https://<IP>:8753) first, the certutil line to copy, more addresses
//      (Tailscale, the tailnet name without certificate) below; "Schlüssel
//      erneuern" and "Desktop-Zugang aus" ask first and send the request;
//   2. Benutzer › own account › Eigener Nod: the same item; another account's
//      Nod switch has none (the key is the account's own);
//   3. no text is cut off: nothing in the part is wider than its box or the
//      screen, long address and key wrap.
// 2.03 (owner 11.12.2026: "Verbindung zum PC per IP ging nicht, nur per
// Tailscale"): only https://<nas>.<tailnet>.ts.net:8753 with "Kopieren", no
// IP, no ca.cer, no certutil, no "Weitere Adressen"; without Tailscale or
// its certificate a hint with the way there (link for administrators).
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5186 node scripts/test-ui-nod-desktop.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await chromium.launch({ headless: true, executablePath: process.env.BROWSER_EXECUTABLE });
const base = process.env.UI_URL || "http://127.0.0.1:5173";
const out = process.env.UI_OUTPUT || "out/validation/nod-desktop";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

const phoneOpts = (width) => ({ isMobile: true, hasTouch: true, deviceScaleFactor: 2, viewport: { width, height: 844 } });
const views = [
  ["desktop", 1280, false],
  ["phone", 390, true],
];
const text = {
  de: { enable: "Desktop-Zugang einschalten", show: "Anzeigen", renew: "Schlüssel erneuern", off: "Desktop-Zugang aus", title: "Desktop-App verbinden", more: "Weitere Adressen", user: "Eigener Nod", https: "HTTPS-Zertifikat von Tailscale" },
  en: { enable: "Turn desktop access on", show: "Show", renew: "Renew key", off: "Turn desktop access off", title: "Connect the desktop app", more: "More addresses", user: "Own Nod", https: "HTTPS certificate from Tailscale" },
};
const host = "nod-3f9a1c7be2.titan-test-mit-langem-namen.local";
const tsURL = "https://titan-test-mit-langem-namen.tail1a2b3c.ts.net:8753";
const addresses = [{ url: tsURL, kind: "tailnet", trusted: true }];
const tailscale = { state: "ok", name: "titan-test-mit-langem-namen.tail1a2b3c.ts.net" };
const off = { nod: true, enabled: false, address: "https://" + host, host, local: true, ip: "192.168.1.20", ca: true, port: 8753, portOpen: false, addresses, tailscale };
const keys = ["k7Qe_3bXr9LmT2vY8pW1sZ4nH6cJ0dF5gA-uR2iO8eK", "N2mB5vC8xZ1lK4jH7gF0dS3aP6oI9uY2tR5eW8qE1rT"];
const on = (n) => ({ ...off, enabled: true, portOpen: true, key: keys[n], since: "2026-12-10T20:00:00Z" });
const areas = [{ id: "files", write: true, ceiling: "write", actions: [{ id: "read", choice: "auto" }] }];
const nodInfo = {
  available: true, ready: true, version: "0.10.13", mcp: true, docker: true, proxy: true,
  channel: { current: "0.10.13", pinned: "0.10.13", auto: false },
  nod: { state: "running", version: "0.10.13", update: false, model: { kind: "later" } },
};

// Nothing in the part may be cut off: no element wider than its own box
// with hidden overflow, none past the right edge of the screen.
async function noClipping(page, root, where) {
  const bad = await page.locator(root).first().evaluate((el) => {
    const out = [];
    const right = document.documentElement.clientWidth;
    for (const node of [el, ...el.querySelectorAll("*")]) {
      const r = node.getBoundingClientRect();
      if (r.width === 0 && r.height === 0) continue;
      const style = getComputedStyle(node);
      if (r.right > right + 1) out.push(`${node.tagName}.${node.className} right ${Math.round(r.right)} > ${right}`);
      if (/(hidden|clip)/.test(style.overflowX) && node.scrollWidth > node.clientWidth + 1) out.push(`${node.tagName}.${node.className} overflows`);
      if (style.textOverflow === "ellipsis") out.push(`${node.tagName}.${node.className} ellipsis`);
    }
    return out;
  });
  assert.deepEqual(bad, [], `${where}: cut off`);
}

async function mockDesktop(page, sent, without) {
  const plain = without ? { ...off, addresses: [], tailscale: { state: without } } : off;
  let state = plain;
  await page.route(/\/api\/v1\/nod\/desktop$/, (r) => {
    if (r.request().method() === "PUT") {
      const body = r.request().postDataJSON();
      sent.push(["PUT", body.enabled]);
      state = body.enabled ? { ...on(0), addresses: plain.addresses, tailscale: plain.tailscale } : plain;
    }
    r.fulfill({ json: state });
  });
  await page.route(/\/api\/v1\/nod\/desktop\/renew$/, (r) => {
    sent.push(["POST", "renew"]);
    state = on(1);
    r.fulfill({ json: state });
  });
}

for (const lang of ["de", "en"]) {
  const T = text[lang];
  // 1. Einstellungen › Nod.
  for (const [label, width, phone] of views) {
    const { page } = await create("user", "graphit", width, lang, phone ? phoneOpts(width) : {});
    const sent = [];
    await page.route(/\/api\/v1\/nod\/rights$/, (r) => r.fulfill({ json: { areas, nod: true } }));
    await mockDesktop(page, sent);
    await page.goto(base + "/settings/nod");
    const part = page.locator("[data-nod-desktop]");
    await part.waitFor();
    await page.getByRole("heading", { name: T.title }).waitFor();
    assert.equal(await part.locator("[data-nod-key]").count(), 0, `${lang} ${label}: no key while off`);
    await part.getByRole("button", { name: T.enable }).click();
    await part.locator("[data-nod-address]").waitFor();
    assert.equal(await part.locator("[data-nod-address]").innerText(), tsURL, `${lang} ${label}: the tailnet name`);
    // Hidden until "Anzeigen".
    assert.equal(await part.locator("[data-nod-key]").count(), 0, `${lang} ${label}: key hidden at first`);
    await part.getByRole("button", { name: T.show, exact: true }).click();
    assert.equal(await part.locator("[data-nod-key]").innerText(), keys[0]);
    const all = await part.innerText();
    for (const gone of ["192.168.1.20", "100.101.102.103", "ca.cer", "certutil", T.more])
      assert.ok(!all.includes(gone), `${lang} ${label}: no ${gone}`);
    assert.equal(await part.locator("[data-nod-command], [data-nod-more], [data-nod-cert]").count(), 0);
    assert.equal(await part.locator("[data-nod-ts-hint]").count(), 0, `${lang} ${label}: no hint with Tailscale`);
    await noClipping(page, "[data-nod-desktop]", `${lang} ${label} settings`);
    await page.screenshot({ path: `${out}/${lang}-${label}-settings-on.png`, fullPage: true });
    // Renew: asks first, then a new key.
    await part.getByRole("button", { name: T.renew }).click();
    const dialog = page.getByRole("dialog");
    await dialog.waitFor();
    await page.screenshot({ path: `${out}/${lang}-${label}-renew-dialog.png` });
    await dialog.getByRole("button", { name: T.renew }).click();
    await dialog.waitFor({ state: "detached" });
    await part.getByRole("button", { name: T.show, exact: true }).click();
    assert.equal(await part.locator("[data-nod-key]").innerText(), keys[1]);
    // Off: asks first, then the key is gone.
    await part.getByRole("button", { name: T.off }).click();
    await page.getByRole("dialog").getByRole("button", { name: T.off }).click();
    await part.getByRole("button", { name: T.enable }).waitFor();
    assert.equal(await part.locator("[data-nod-key]").count(), 0);
    assert.deepEqual(sent, [["PUT", true], ["POST", "renew"], ["PUT", false]], `${lang} ${label}: requests`);
    await page.close();
  }

  // 1b. Without Tailscale or its certificate: a hint instead of an address.
  for (const [label, width, phone] of views) {
    for (const [role, without] of [["user", "missing"], ["owner", "https"]]) {
      const { page } = await create(role, "graphit", width, lang, phone ? phoneOpts(width) : {});
      await page.route(/\/api\/v1\/nod\/rights$/, (r) => r.fulfill({ json: { areas, nod: true } }));
      await mockDesktop(page, [], without);
      await page.goto(base + "/settings/nod");
      const part = page.locator("[data-nod-desktop]");
      await part.getByRole("button", { name: T.enable }).click();
      const h = part.locator("[data-nod-ts-hint]");
      await h.waitFor();
      assert.equal(await h.getAttribute("data-nod-ts-hint"), without);
      assert.equal(await part.locator("[data-nod-address]").count(), 0, `${lang} ${label} ${without}: no address`);
      const said = await h.innerText();
      assert.ok(said.includes("MagicDNS"), `${lang} ${label}: MagicDNS on the PC`);
      assert.ok(said.includes(T.https), `${lang} ${label}: certificate of Tailscale`);
      const link = part.locator("[data-nod-ts-link]");
      assert.equal(await link.count(), role === "owner" ? 1 : 0, `${lang} ${label}: link for administrators`);
      if (role === "owner") assert.equal(await link.getAttribute("href"), "/settings/network?tab=remote");
      await noClipping(page, "[data-nod-desktop]", `${lang} ${label} hint`);
      await page.screenshot({ path: `${out}/${lang}-${label}-hint-${without}.png`, fullPage: true });
      await page.close();
    }
  }

  // 2. The account's Nod switch: the item for the own account only.
  for (const [label, width, phone] of views) {
    const { page } = await create("owner", "graphit", width, lang, phone ? phoneOpts(width) : {});
    const sent = [];
    await mockDesktop(page, sent);
    await page.route(/\/api\/v1\/users\/[^/]+\/mail$/, (r) => r.fulfill({ json: { enabled: true } }));
    await page.route(/\/api\/v1\/users\/[^/]+\/nod$/, (r) => r.fulfill({ json: nodInfo }));
    await page.route(/\/api\/v1\/users\/[^/]+\/nod\/rights$/, (r) => r.fulfill({ json: { areas } }));
    await page.route(/\/api\/v1\/nod$/, (r) => r.fulfill({ json: nodInfo }));
    for (const [account, mine] of [["alex", true], ["sam", false]]) {
      await page.goto(base + "/users");
      await page.locator(`[data-account="${account}"]`).first().click();
      const apps = page.locator("button[aria-expanded]", { hasText: lang === "de" ? "Mail an" : "Mail on" }).first();
      for (let i = 0; i < 10 && (await apps.getAttribute("aria-expanded")) !== "true"; i++) {
        await apps.click();
        await page.waitForTimeout(300);
      }
      await page.getByRole("switch", { name: T.user }).waitFor().catch(async (e) => {
        await page.screenshot({ path: `${out}/${lang}-${label}-${account}-fail.png`, fullPage: true });
        throw e;
      });
      await page.waitForTimeout(500);
      const item = page.locator("button[aria-expanded]", { hasText: T.title });
      assert.equal(await item.count(), mine ? 1 : 0, `${lang} ${label}: item for ${account}`);
      if (mine) {
        assert.equal(await item.first().getAttribute("aria-expanded"), "false");
        // 2.03: closed, the chevron stands (it turned with the open group around it).
        assert.equal(await item.first().locator(".chev").evaluate((el) => getComputedStyle(el).transform), "none", `${lang} ${label}: chevron closed`);
        await item.first().click();
        assert.equal(await item.first().getAttribute("aria-expanded"), "true", `${lang} ${label}: open`);
        const turn = await item.first().locator(".chev").evaluate((el) => getComputedStyle(el).transform);
        assert.notEqual(turn, "none", `${lang} ${label}: chevron turned`);
        const part = page.locator("[data-nod-desktop]");
        await part.getByRole("button", { name: T.enable }).click();
        await part.getByRole("button", { name: T.show, exact: true }).click();
        await part.locator("[data-nod-key]").waitFor();
        await noClipping(page, "[data-nod-desktop]", `${lang} ${label} account`);
        await page.screenshot({ path: `${out}/${lang}-${label}-account.png`, fullPage: true });
      }
    }
    await page.close();
  }
}

await browser.close();
assert.deepEqual(errors, [], errors.join("\n"));
console.log("ok");

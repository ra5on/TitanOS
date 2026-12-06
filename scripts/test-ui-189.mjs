// 1.89: one Kyce in a TitanOS window. Isolated fixtures only, nothing
// reaches a NAS or a phone.
//   UI_URL=http://127.0.0.1:5173 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-189.mjs
// Checks as 1.88 (rail, phone conversation continues on the phone, a new
// question goes to TitanOS), and from 1.89: the bar holds only the phone and
// a labelled emergency stop; storage, pairing and the TitanOS tools open from
// the Kyce settings (storage right after the model); Enter sends and the
// input keeps the focus; the rail footer never covers the chat list; rows
// show date and device; a NAS change waiting for approval is decided in the
// chat; coming back to the window shows a new chat of the phone.
import assert from "node:assert/strict";
import { launch, open, agentState } from "./test-ui-agent-183-common.mjs";

const origin = process.env.UI_URL || "http://127.0.0.1:5861";
const now = Date.now();
let digest = "d";
const turns = [
  {
    id: "t1",
    thread: "incoming-abc",
    question: "Neue Nachricht von Daniel Wins · WhatsApp",
    answer: "**Daniel Wins** · WhatsApp\n> Schon lustig",
    time: now - 600000,
    device: "p1",
    title: "Daniel Wins · WhatsApp",
    kind: "incoming",
  },
  { id: "t2", thread: "c-phone", question: "Mach die Taschenlampe an", answer: "Ist an.", time: now - 300000, device: "p1" },
];
const phoneState = {
  agents: [{ id: "a1", name: "Kyce", shape: 2, color: "#e8622c", model: "m1", permit: {} }],
  models: [{ id: "m1", name: "gpt-oss:20b", type: "ollama" }],
  facts: [],
  catalog: [],
  links: [],
  prefs: { current: "a1", welcome: true, gradient: true, appearance: "night" },
};
const { browser, errors, fixture } = await launch();
try {
  for (const [width, height] of [
    [420, 800],
    [700, 760],
    [1000, 700],
    [1280, 800],
    [1800, 1000],
  ]) {
    const queued = [];
    const peer = { grant: "g".repeat(36), updated: new Date().toISOString(), caps: { write: true, rules: true }, pending: [], receipts: [], state: phoneState };
    const { ctx, page, calls } = await open(fixture, { width, height, phone: false }, {
      state: agentState({
        chats: [{ id: "nas-old", title: "Ordner aufräumen", created: new Date(now - 900000).toISOString() }],
        jobs: [
          {
            id: "w1",
            status: "waiting",
            token: "tok-w1",
            phase: "",
            preview: { title: "Notiz anlegen", text: "Einkauf: Milch, Brot" },
            request: { chatId: "nas-old", prompt: "Lege eine Notiz Einkauf an", tool: "notes.create" },
            created: new Date(now - 800000).toISOString(),
            updated: new Date(now - 800000).toISOString(),
            seen: false,
          },
        ],
      }),
      handle: (path, req) =>
        path === "jobs" && req.method === "POST"
          ? { id: "j1", status: "planned", request: { chatId: "nas-chat", prompt: req.body.prompt, tool: "chat.ask" }, created: new Date().toISOString(), updated: new Date().toISOString(), phase: "" }
          : undefined,
    });
    await ctx.route("**/api/v1/kyce/**", (r) => {
      const p = new URL(r.request().url()).pathname;
      if (p.endsWith("/devices")) return r.fulfill({ json: [{ id: "p1", name: "Pixel 10 Pro XL", online: true }] });
      if (p.endsWith("/chats")) return r.fulfill({ json: { digest, turns } });
      if (p.includes("/queue/")) {
        const body = r.request().postDataJSON() || {};
        if (body.method) {
          queued.push(body);
          peer.pending = [{ id: body.id, method: body.method, args: body.args, created: Date.now(), claimed: false, expires: 0 }];
        }
        return r.fulfill({ json: peer });
      }
      if (p.includes("/devices/")) {
        const { method: m, args } = r.request().postDataJSON();
        // The phone's own conversation with its approval card, and a chat only the phone has.
        const phoneJob = {
          id: "pj1", owner: "a1", thread: "incoming-abc", kind: "chat", run: "r1", time: now - 500000,
          status: queued.some((q) => q.method === "approve") ? "done" : "waiting", label: "Antwort senden",
          question: "Neue Nachricht von Daniel Wins · WhatsApp", answer: "**Daniel Wins** · WhatsApp\n> Schon lustig\n\nVorschlag: Finde ich auch!",
          pending: { tool: "device", args: { action: "reply", name: "Daniel Wins", text: "Finde ich auch!" } }, scene: 6,
        };
        const value =
          m === "state" ? phoneState
          : m === "capabilities" ? { write: true }
          : m === "thread" ? ""
          : m === "nudge" ? null
          : m === "conversation" && args.thread === "incoming-abc" ? [phoneJob]
          : m === "job" && args.id === "pj1" ? phoneJob
          : m === "threads" && /urlaub/i.test(args.query || "") ? [{ thread: "c-only-phone", title: "Urlaub planen", owner: "a1", time: now - 86400000, match: true }]
          : [];
        return r.fulfill({ json: { id: "x", value } });
      }
      return r.fulfill({ json: {} });
    });
    await page.goto(origin + "/agent");
    const frame = page.frameLocator("iframe.kyframe");
    await frame.locator("#composer").waitFor();
    await page.waitForTimeout(800);
    const what = `${width}px`;

    assert.equal(await page.locator(".kybar select").count(), 0, `${what}: device choice still there`);
    assert.match(await page.locator(".kybar .status").innerText(), /Pixel 10 Pro XL · verbunden/, `${what}: phone state`);
    // 1.89: only the phone and the labelled emergency stop stay in the bar.
    assert.deepEqual(
      (await page.locator(".kybar button").allInnerTexts()).map((t) => t.trim()),
      ["Pixel 10 Pro XL · verbunden", "Not-Aus"],
      `${what}: bar entries`,
    );
    const wide = width >= 900;
    if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT + "/w" + width + ".png" });
    assert.equal(await frame.locator("#rail").isVisible(), wide, `${what}: rail`);
    assert.equal(await frame.locator("#bar button[aria-label='Menü öffnen']").isVisible(), !wide, `${what}: menu button`);
    const sideways = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    assert.ok(sideways <= 1, `${what}: page scrolls sideways by ${sideways}px`);
    const inner = await page.frames().find((f) => f.url().includes("/kyce/index.html"))?.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    assert.ok(inner <= 1, `${what}: Kyce scrolls sideways by ${inner}px`);

    // The messenger conversation continues on the phone.
    if (wide) await frame.locator("#rail .thread", { hasText: "Daniel" }).click();
    else {
      await frame.locator("#bar button[aria-label='Menü öffnen']").click();
      await frame.locator("#drawer .thread", { hasText: "Daniel" }).click();
    }
    await frame.locator(".turn", { hasText: "Schon lustig" }).waitFor();
    // Handy-Freigaben in TitanOS: the phone's card, decided here, sent there.
    await frame.getByRole("button", { name: /Antwort senden · Prüfen/ }).click();
    await frame.getByText("Finde ich auch!").first().waitFor();
    await frame.getByRole("button", { name: "Einmal erlauben" }).click();
    await page.waitForTimeout(800);
    const phoneOk = queued.find((q) => q.method === "approve");
    assert.ok(phoneOk, `${what}: phone approval not queued`);
    assert.deepEqual([phoneOk.args.id, phoneOk.args.run, phoneOk.args.yes], ["pj1", "r1", true], `${what}: phone approval`);
    await page.waitForTimeout(5200);
    await frame.locator("#entry").fill("Antworte, dass ich es auch gut finde");
    await frame.locator("#entry").press("Enter");
    await page.waitForTimeout(1500);
    if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT + "/sent" + width + ".png" });
    assert.equal(await frame.locator("#entry").evaluate((e) => document.activeElement === e), true, `${what}: input lost the focus to ${await frame.locator("body").evaluate(() => document.activeElement?.outerHTML.slice(0, 120))}`);
    assert.equal(await frame.locator("#entry").inputValue(), "", `${what}: input not cleared`);
    const submit = queued.find((q) => q.method === "submit");
    assert.ok(submit, `${what}: nothing queued for the phone`);
    assert.equal(submit.args.thread, "incoming-abc", `${what}: wrong conversation`);
    assert.equal(calls.filter((c) => c.path === "jobs").length, 0, `${what}: phone conversation went to TitanOS`);
    await frame.getByText("Wird ans Handy übergeben").first().waitFor();
    const bar = await page.locator(".kybar").boundingBox();
    assert.ok(bar.height < 60, `${what}: bar wraps (${bar.height}px)`);

    // Gemeinsame Chatsuche: a chat only the phone has is found too.
    if (!wide) await frame.locator("#bar button[aria-label='Menü öffnen']").click();
    const box = wide ? "#rail" : "#drawer";
    await frame.locator(box + " .dock button[aria-label='Chats durchsuchen']").click();
    await frame.locator(box + " input[type=search]").fill("Urlaub");
    await frame.locator(box + " .thread", { hasText: "Urlaub planen" }).waitFor({ timeout: 6000 });
    await frame.locator(box + " .dock button[aria-label='Chats durchsuchen']").click();
    if (!wide) await page.keyboard.press("Escape");

    // A new question about the NAS goes to TitanOS.
    await frame.locator("#bar button[aria-label='Neues Gespräch']").click();
    await frame.locator("#entry").fill("Wie viel Speicher ist frei?");
    await frame.locator("#entry").press("Enter");
    await page.waitForTimeout(1200);
    assert.equal(calls.filter((c) => c.path === "jobs" && c.method === "POST").length, 1, `${what}: no TitanOS job`);
    assert.equal(queued.filter((q) => q.method === "submit").length, 1, `${what}: NAS question went to the phone`);

    // A NAS change waiting for approval: decided in the chat card.
    if (wide) await frame.locator("#rail .thread", { hasText: "Ordner aufräumen" }).click();
    else {
      await frame.locator("#bar button[aria-label='Menü öffnen']").click();
      await frame.locator("#drawer .thread", { hasText: "Ordner aufräumen" }).click();
    }
    await frame.getByRole("button", { name: /Notiz anlegen · Prüfen/ }).click();
    await frame.getByText("Einkauf: Milch, Brot").first().waitFor();
    await frame.getByRole("button", { name: "Einmal erlauben" }).click();
    await page.waitForTimeout(600);
    const approved = calls.find((c) => c.path === "jobs/w1/approve");
    assert.ok(approved, `${what}: approval not sent`);
    assert.equal(approved.body.token, "tok-w1", `${what}: approval token`);
    assert.equal(await page.locator("iframe.kyframe").isVisible(), true, `${what}: tools opened`);

    // Settings: storage right after the model, the TitanOS section, the tools.
    if (!wide) await frame.locator("#bar button[aria-label='Menü öffnen']").click();
    await frame.locator((wide ? "#rail" : "#drawer") + " .dock button[aria-label='Einstellungen']").click();
    await frame.locator(".item", { hasText: "Mit Enter senden" }).first().waitFor();
    const titles = await frame.locator(".item b").allInnerTexts();
    const m = titles.indexOf("Modell");
    assert.ok(m >= 0 && titles[m + 1] === "Speicherort", `${what}: storage not after the model (${titles.slice(0, 6)})`);
    for (const t of ["Abgleich mit dem Handy", "Handy koppeln", "TitanOS-Werkzeuge", "Mit Enter senden"])
      assert.ok(titles.includes(t), `${what}: ${t} missing`);
    await frame.locator(".item", { hasText: "Speicherort" }).first().click();
    await page.locator(".kypanel", { hasText: "Speicherort von Kyce" }).waitFor();
    await page.locator(".kypanel .dismiss").click();
    await frame.locator(".item", { hasText: "TitanOS-Werkzeuge" }).first().click();
    await page.getByRole("button", { name: "Zurück zu Kyce" }).click();
    await frame.locator("#composer").waitFor({ state: "attached" });
    await frame.locator("#bar button[aria-label='Neues Gespräch']").click().catch(() => {});

    if (wide) {
      // The footer of the rail never covers the chat list.
      const list = await frame.locator("#rail .threads").boundingBox();
      const dock = await frame.locator("#rail .dock").boundingBox();
      assert.ok(list.y + list.height <= dock.y + 1, `${what}: footer covers the list`);
      const meta = await frame.locator("#rail .thread", { hasText: "Daniel" }).locator(".meta").innerText();
      assert.match(meta, /Pixel 10 Pro XL/, `${what}: device in the row`);
      assert.match(await frame.locator("#rail .thread", { hasText: "Ordner" }).locator(".meta").innerText(), /TitanOS/, `${what}: NAS row`);
    }

    // Coming back to the window shows what the phone did meanwhile.
    turns.push({ id: "t3", thread: "c-new", question: "Wetter morgen", answer: "Sonnig.", time: Date.now(), device: "p1" });
    digest = "d" + turns.length;
    await page.waitForTimeout(4200);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    if (!wide) await frame.locator("#bar button[aria-label='Menü öffnen']").click();
    await frame.locator(wide ? "#rail .thread" : "#drawer .thread", { hasText: "Wetter morgen" }).waitFor({ timeout: 6000 });
    if (!wide) await page.keyboard.press("Escape");
    turns.pop();
    digest = "d";

    if (wide) {
      // Wider by dragging the edge, folded away, both kept after a reload.
      const grip = await frame.locator("#rail .grip").boundingBox();
      await page.mouse.move(grip.x + 5, grip.y + 200);
      await page.mouse.down();
      await page.mouse.move(grip.x + 125, grip.y + 200, { steps: 5 });
      await page.mouse.up();
      const before = (await frame.locator("#rail").boundingBox()).width;
      assert.ok(before > grip.x + 80, `${what}: rail not resized (${before})`);
      await frame.locator("#rail .fold").click();
      assert.equal(await frame.locator("#rail").isVisible(), false, `${what}: rail not folded`);
      await page.reload();
      await frame.locator("#composer").waitFor();
      await page.waitForTimeout(600);
      assert.equal(await frame.locator("#rail").isVisible(), false, `${what}: fold not kept`);
      await frame.locator("#bar button[aria-label='Seitenleiste ausklappen']").click();
      const after = (await frame.locator("#rail").boundingBox()).width;
      assert.ok(Math.abs(after - before) <= 2, `${what}: width not kept (${before} → ${after})`);
      // Pages from the menu open beside the rail, without a way back to it.
      await frame.locator("#rail .routes button", { hasText: "Mehr" }).click();
      await frame.locator("dialog#panel.side[open]").waitFor();
      const page_ = await frame.locator("dialog#panel").boundingBox();
      assert.ok(page_.x >= after - 2, `${what}: page covers the rail`);
      assert.equal(await frame.locator("#panelTop .back").count(), 0, `${what}: back to a visible menu`);
    }
    await ctx.close();
  }
  assert.deepEqual(errors.filter((e) => !/Failed to load resource/.test(e)), []);
  console.log("test-ui-189: ok");
} finally {
  await browser.close();
}

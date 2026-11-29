// 1.55 (PLAN §139): scheduled tasks on the page Aufträge – make one with
// a repetition, see it with its next run, pause it and delete it with a
// plain confirmation. Isolated fixtures only; desktop and 390 px.
//   UI_URL=http://127.0.0.1:5295 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-tasks-155.mjs
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5295";
const shots = process.env.SHOT_DIR;
const browser = await playwright.chromium.launch({ headless: true });
const fixture = fixtureFactory(browser, []);
for (const [w, h, mobile] of [[1280, 860, false], [390, 844, true]]) {
  const { ctx, page } = await fixture("owner", "graphit", w, "de", {
    serviceWorkers: "block", reducedMotion: "reduce", viewport: { width: w, height: h },
    ...(mobile ? { isMobile: true, hasTouch: true, nativeShell: true } : {}),
  });
  const tasks = [];
  const state = { chats: [], jobs: [], capabilities: [{ id: "chat.ask", title: "chat.ask", app: "chat", effective: "auto", ceiling: "auto", preferred: "auto" }],
    settings: { theme: "system", motion: "off", dotSize: 10, paused: false, colors: {}, rights: {}, notifications: { result: true, blocker: true, approval: true } } };
  await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { agent: true } }));
  await ctx.route("**/api/v1/personal-agent/**", (route) => {
    const req = route.request();
    const part = new URL(req.url()).pathname.split("/personal-agent/")[1];
    if (part === "tasks" && req.method() === "POST") {
      const t = { id: "t" + (tasks.length + 1), created: new Date().toISOString(), next: "2026-12-01T07:00:00Z", ...req.postDataJSON() };
      tasks.push(t);
      return route.fulfill({ json: t });
    }
    if (part === "tasks") return route.fulfill({ json: tasks });
    const m = /^tasks\/([^/]+)$/.exec(part);
    if (m && req.method() === "PUT") {
      const t = tasks.find((x) => x.id === m[1]);
      Object.assign(t, req.postDataJSON());
      return route.fulfill({ json: t });
    }
    if (m && req.method() === "DELETE") {
      tasks.splice(tasks.findIndex((x) => x.id === m[1]), 1);
      return route.fulfill({ json: { ok: true } });
    }
    if (part === "state") return route.fulfill({ json: state });
    if (part === "model/readiness") return route.fulfill({ json: { state: "ready", model: "m" } });
    return route.fulfill({ json: part === "memory" ? { items: [] } : part === "skills" ? { skills: [] } : {} });
  });
  await page.goto(base + "/agent");
  await page.waitForTimeout(2500);
  if (mobile) {
    await page.locator(".pa-phone-head .pa-round").first().click();
    await page.waitForTimeout(500);
    await page.locator(".pa-drawer").getByRole("button", { name: /Aufträge/ }).first().click();
  } else await page.locator(".pa-nav").getByRole("button", { name: "Aufträge", exact: true }).click();
  await page.waitForTimeout(800);
  await page.getByRole("button", { name: "Neue geplante Aufgabe" }).click();
  const dlg = page.getByRole("dialog");
  await dlg.waitFor();
  await dlg.getByLabel("Titel").fill("Wetter am Morgen");
  await dlg.getByLabel("Anweisung").fill("Wie wird das Wetter heute in 56170?");
  await dlg.getByLabel("Wiederholung").selectOption("weekdays");
  for (const d of ["Mo", "Mi", "Fr"]) await dlg.getByRole("button", { name: d, exact: true }).click();
  await dlg.getByLabel("Uhrzeit 1").fill("07:00");
  await dlg.getByRole("button", { name: "Uhrzeit hinzufügen" }).click();
  await dlg.getByLabel("Uhrzeit 2").fill("18:30");
  await dlg.getByLabel("Ende", { exact: false }).first().selectOption("count");
  await dlg.getByRole("spinbutton", { name: "Anzahl Läufe" }).fill("20");
  const black = await dlg.evaluate((el) => [...el.querySelectorAll("input, select, textarea")].filter((e) => {
    const m = getComputedStyle(e).backgroundColor.match(/[\d.]+/g).map(Number);
    return (m.length < 4 || m[3] > 0.6) && m[0] + m[1] + m[2] < 60;
  }).length);
  assert.equal(black, 0, "black fields in the editor");
  if (shots) await page.screenshot({ path: `${shots}/155-${mobile ? "phone" : "desktop"}-editor.png` });
  await dlg.getByRole("button", { name: "Speichern" }).click();
  await page.waitForTimeout(600);
  assert.equal(tasks.length, 1);
  assert.deepEqual(tasks[0].repeat.days, [1, 3, 5]);
  assert.deepEqual(tasks[0].repeat.times, ["07:00", "18:30"]);
  assert.equal(tasks[0].repeat.end, "count");
  assert.equal(tasks[0].repeat.endCount, 20);
  const row = page.locator(".pa-task").first();
  const text = await row.innerText();
  assert.ok(text.includes("Wetter am Morgen") && text.includes("Mo, Mi, Fr um 07:00, 18:30") && text.includes("Nächster Lauf"), text);
  const cut = await row.evaluate((el) => [...el.querySelectorAll("*")].some((e) => e.scrollWidth > e.clientWidth + 1));
  assert.equal(cut, false, "a row overflows");
  if (shots) await page.screenshot({ path: `${shots}/155-${mobile ? "phone" : "desktop"}-list.png` });
  await row.getByRole("button", { name: "Pausieren" }).click();
  await page.waitForTimeout(400);
  assert.equal(tasks[0].paused, true);
  assert.ok((await row.innerText()).includes("Pausiert"));
  await row.getByRole("button", { name: "Aufgabe löschen" }).click();
  const confirm = page.getByRole("dialog");
  assert.ok((await confirm.innerText()).includes("„Wetter am Morgen“ wird gelöscht"));
  assert.equal(await confirm.locator("input").count(), 0, "a confirmation asks to type");
  await confirm.getByRole("button", { name: "Aufgabe löschen" }).click();
  await page.waitForTimeout(400);
  assert.equal(tasks.length, 0);
  console.log(`ok - ${mobile ? "390 px" : "desktop"}: make, list, pause and delete a scheduled task`);
  await ctx.close();
}
await browser.close();

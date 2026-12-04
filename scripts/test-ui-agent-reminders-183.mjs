// Local, isolated fixtures: create a model-free reminder and use its push link.
// UI_URL and PLAYWRIGHT_MODULE follow the other Agent UI checks.
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";

const origin = process.env.UI_URL || "http://127.0.0.1:5861";
assert.ok(["localhost", "127.0.0.1", "[::1]"].includes(new URL(origin).hostname));
const engine = process.env.UI_ENGINE || "webkit";
const pw = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await pw[engine].launch({ headless: true, executablePath: process.env.BROWSER_EXECUTABLE });
const errors = [];
const fixture = fixtureFactory(browser, errors);
const due = "2027-01-21T19:25:00Z";
try {
  for (const [width, height, mobile] of [[1280, 860, false], [390, 844, true]]) {
    const { ctx, page } = await fixture("owner", "graphit", width, "de", {
      serviceWorkers: "block", reducedMotion: "reduce", viewport: { width, height },
      ...(mobile ? { isMobile: true, hasTouch: true } : {}),
    });
    let reminder, decision, requests = 0;
    const state = {
      chats: [], jobs: [], capabilities: [],
      settings: { theme: "system", motion: "off", dotSize: 10, paused: false, colors: {}, rights: {},
        notifications: { result: true, blocker: true, approval: true } },
    };
    await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { agent: true } }));
    await ctx.route("**/api/v1/personal-agent/**", async (r) => {
      const req = r.request();
      const path = new URL(req.url()).pathname.split("/personal-agent/")[1];
      if (path === "state") return r.fulfill({ json: state });
      if (path === "tasks" && req.method() === "POST") {
        reminder = { id: "local-reminder", created: "2027-01-20T08:00:00Z", next: due, ...req.postDataJSON() };
        return r.fulfill({ json: reminder });
      }
      if (path === "tasks") return r.fulfill({ json: [
        { id: "legacy", title: "Agent-Auftrag im Test", prompt: "Wetter", next: due,
          created: "2027-01-20T08:00:00Z", repeat: { kind: "once", times: ["20:25"], start: "2027-01-21" } },
        ...(reminder ? [reminder] : []),
      ] });
      if (path === "tasks/local-reminder/reminder") {
        requests++;
        decision = req.postDataJSON();
        reminder.lastReminder.decision = decision.action;
        reminder.snoozedUntil = "2027-01-21T19:35:00Z";
        return r.fulfill({ json: reminder });
      }
      return r.fulfill({ json: path === "model/readiness" ? { state: "offline" } : {} });
    });
    await page.goto(origin + "/agent?task=seed-entry");
    await page.getByRole("button", { name: "Neue geplante Aufgabe" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Art").selectOption("remind");
    await dialog.getByLabel("Titel").fill("Test-Erinnerung");
    await dialog.getByLabel("Erinnerungstext").fill("Backups einrichten");
    await dialog.getByLabel("Datum").fill("2027-01-21");
    await dialog.getByLabel("Uhrzeit 1").fill("20:25");
    await dialog.getByRole("button", { name: "Speichern" }).click();
    await page.locator(".pa-task").filter({ hasText: "Test-Erinnerung" }).waitFor();
    assert.equal(reminder.action, "remind");
    assert.equal(reminder.text, "Backups einrichten");
    assert.equal(reminder.repeat.kind, "once");
    assert.deepEqual(reminder.repeat.times, ["20:25"]);
    await page.locator(".pa-tasks").getByRole("button", { name: "Erinnerungen", exact: true }).click();
    assert.deepEqual(await page.locator(".pa-task b").allTextContents(), ["Test-Erinnerung"]);

    delete reminder.next;
    reminder.lastReminder = { due, status: "submitted" };
    await page.goto(origin + "/agent?task=local-reminder");
    await dialog.getByText("Backups einrichten", { exact: true }).waitFor();
    assert.equal(requests, 0, "visiting push link must not mutate");
    assert.equal(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth + 1), true, "dialog fits viewport");
    await dialog.getByRole("button", { name: "In 10 Minuten wieder" }).click();
    await page.getByText(/Schlummert bis/).waitFor();
    assert.equal(requests, 1);
    assert.deepEqual(decision, { due, action: "10min" });
    console.log(`ok - ${engine}, ${width}px: create, filter, open the notification link and snooze`);
    await ctx.close();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

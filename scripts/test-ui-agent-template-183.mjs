// 1.83 (AP H, AP M): Aufträge › Geplant › "Neu aus Vorlage". A task from a
// built-in template in one step, its state in words and with a symbol, and the
// way from the editor to limits and the autonomy profile. Desktop 1280 px and
// phone 390 px, German, then English on the desktop. Isolated fixtures only.
//   UI_URL=http://127.0.0.1:5861 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-template-183.mjs
import assert from "node:assert/strict";
import { agentState, fits, label, launch, open, openJobs, origin, shot, sizes } from "./test-ui-agent-183-common.mjs";

const template = {
  id: "weekly-overview",
  title: "Wöchentlicher Überblick",
  titleEn: "Weekly overview",
  about: "Einmal pro Woche: Termine und offene Aufgaben.",
  aboutEn: "Once a week: events and open tasks.",
  prompt: "Wöchentlicher Überblick. Plan: …",
  plan: ["Termine der Woche", "Offene Aufgaben"],
  planEn: ["Events of the week", "Open tasks"],
  repeat: { kind: "weekdays", every: 1, days: [1], times: ["07:30"], start: "" },
  params: [
    { key: "day", default: "1" },
    { key: "time", default: "07:30" },
  ],
  autonomy: "read",
  limits: { minutes: 10, calls: 24 },
  risk: "Liest nur deine eigenen Kalender. Ändert nichts.",
  riskEn: "Reads only your own calendars. Changes nothing.",
  builtin: true,
};
const autonomy = {
  enabled: true,
  classes: { read: "auto", own_low: "auto", own_change: "ask", critical: "ask" },
  foreign: { read: "auto", own_low: "auto", own_change: "ask", critical: "ask" },
  allow: [],
};

const { browser, errors, fixture } = await launch();
try {
  for (const [size, locale] of [...sizes.map((s) => [s, "de"]), [sizes[0], "en"]]) {
    const en = locale === "en";
    const tasks = [];
    const { ctx, page, calls } = await open(fixture, size, {
      locale,
      state: agentState(),
      handle(path, { method, body }) {
        if (path === "templates") return [template];
        if (path === "tasks/from-template" && method === "POST") {
          const task = {
            id: "t-weekly",
            title: body.title || (en ? template.titleEn : template.title),
            prompt: template.prompt,
            repeat: { ...template.repeat, days: [body.params.day], times: [body.params.time], start: "2027-01-18" },
            created: "2027-01-18T08:00:00Z",
            next: "2027-01-22T17:00:00Z",
            zone: "Europe/Berlin",
            action: "agent",
            template: template.id,
            limits: template.limits,
            state: "idle",
            autonomy,
          };
          tasks.push(task);
          return { task };
        }
        if (path === "tasks") return tasks;
        if (path === "tasks/t-weekly/runs") return [];
        return undefined;
      },
    });
    await page.goto(origin + "/agent");
    await openJobs(page, size, locale);
    // Geplant is the first section and is open.
    const tab = page.locator(".pa-sections [role=tab]").first();
    assert.equal(await tab.getAttribute("aria-selected"), "true");
    assert.equal((await tab.innerText()).trim(), en ? "Scheduled" : "Geplant");
    await page.getByRole("button", { name: en ? "New from template" : "Neu aus Vorlage" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText(en ? "Weekly overview" : "Wöchentlicher Überblick").first().click();
    await dialog.getByText(en ? /Reads only your own calendars/ : /Liest nur deine eigenen Kalender/).waitFor();
    if (size.phone) assert.ok(await dialog.evaluate((d) => d.classList.contains("sheet")), "template picker is a sheet on the phone");
    await fits(page, "dialog[open]", `${label(size)} ${locale}: template picker`);
    await shot(page, `183-template-${size.width}-${locale}`);
    await dialog.locator("[data-tpl-day]").selectOption("5");
    await dialog.locator("[data-tpl-time]").fill("18:00");
    await dialog.getByRole("button", { name: en ? "Create task" : "Auftrag anlegen" }).click();
    await page.locator(".pa-task").filter({ hasText: en ? "Weekly overview" : "Wöchentlicher Überblick" }).waitFor();
    const post = calls.find((c) => c.path === "tasks/from-template");
    assert.ok(post, "from-template was posted");
    assert.deepEqual(post.body, { template: "weekly-overview", params: { day: 5, time: "18:00" }, lang: locale, rules: false });
    // The state in words with its own symbol, and the next run.
    const row = page.locator(".pa-task").first();
    const state = row.locator("[data-task-state=idle]");
    assert.equal((await state.innerText()).trim(), en ? "Ready" : "Bereit");
    assert.equal(await state.locator("svg").count(), 1, "state has a symbol");
    assert.match(await row.innerText(), en ? /Next run/ : /Nächster Lauf/);
    await fits(page, ".pa-main", `${label(size)} ${locale}: Geplant`);
    // Bearbeiten leads to limits, allow list and the autonomy profile.
    await row.locator(".pa-task-main").click();
    await page.getByRole("dialog").locator("[data-task-runs]").click();
    const runs = page.getByRole("dialog");
    await runs.getByText(en ? "Autonomy profile" : "Autonomieprofil").waitFor();
    await fits(page, "dialog[open]", `${label(size)} ${locale}: run history`);
    await shot(page, `183-template-runs-${size.width}-${locale}`);
    console.log(`ok - ${label(size)} ${locale}: task from a template, state as text and symbol, editor leads to limits and autonomy`);
    await ctx.close();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

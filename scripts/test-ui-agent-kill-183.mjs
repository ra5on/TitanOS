// 1.83 (AP K.5, AP M): the emergency stop. Triggered after a plain question
// (on the desktop from Aufträge, on the phone from the round button in the
// head), its state in words and with a symbol, "Alle fortsetzen" locked, an
// open approval visible but not approvable, and lifting it only on purpose
// ("Alles fortsetzen"). Desktop 1280 px and phone 390 px, German, then English
// on the desktop. Isolated fixtures only.
//   UI_URL=http://127.0.0.1:5861 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-kill-183.mjs
import assert from "node:assert/strict";
import { agentState, fits, label, launch, open, openJobs, origin, section, shot, sizes } from "./test-ui-agent-183-common.mjs";

const { browser, errors, fixture } = await launch();
try {
  for (const [size, locale] of [...sizes.map((s) => [s, "de"]), [sizes[0], "en"]]) {
    const en = locale === "en";
    let kill;
    const approval = {
      id: "ap1", ref: "a1", runId: "run1", taskId: "t1", jobId: "j1", tool: "reminders.create",
      title: "Erinnerung anlegen", summary: "Erinnerung „Müll rausbringen“", kind: "change", sensitive: false,
      state: "pending", created: "2027-01-21T07:00:00Z", expires: "2027-01-24T07:00:00Z", taskTitle: "Wochenplan",
      job: { id: "j1", parent: "root", request: { tool: "reminders.create", requestId: "agent-j1", chatId: "c1" },
        status: "waiting", phase: "approval", token: "tok-j1", completedSteps: 0, totalSteps: 1,
        created: "2027-01-21T07:00:00Z", updated: "2027-01-21T07:00:00Z", seen: false,
        preview: { title: "Erinnerung anlegen", text: "Erinnerung „Müll rausbringen“", data: { title: "Müll rausbringen" } } },
    };
    const { ctx, page, calls } = await open(fixture, size, {
      locale,
      state: () => {
        const s = agentState({ jobs: [approval.job] });
        s.settings.paused = !!kill;
        if (kill) s.settings.kill = kill;
        return s;
      },
      handle(path, { method, body }) {
        if (path.startsWith("approvals") && method === "GET") return [{ ...approval, halted: !!kill }];
        if (path === "audit")
          return {
            total: 2,
            tools: ["mail_send"],
            entries: [
              { t: "2027-01-21T09:30:00Z", trigger: "browser", event: "kill", prevHash: "h1", hash: "h2" },
              { t: "2027-01-21T09:00:00Z", trigger: "time", task: "t1", tool: "mail_send", class: "critical",
                decision: "queued", foreign: ["mail"], argsHash: "x", summary: "anna@example.org", prevHash: "h0", hash: "h1" },
            ],
          };
        if (path === "audit/verify") return { status: "ok", lines: 2, archived: 0, checked: "2027-01-21T09:31:00Z" };
        if (path === "kill" && method === "POST") {
          kill = { at: "2027-01-21T09:30:00Z", by: "browser" };
          return { kill, paused: true, cancelled: 2, tasks: 3, rules: 1 };
        }
        if (path === "kill/resume" && method === "POST") {
          assert.deepEqual(body, { all: true });
          kill = undefined;
          return { paused: false, cancelled: 0, tasks: 3, rules: 1 };
        }
        return undefined;
      },
    });
    await page.goto(origin + "/agent");
    await openJobs(page, size, locale);
    if (size.phone) await page.locator(".pa-phone-head .pa-kill-round").click();
    else await page.locator(".pa-kill .pa-kill-button").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText(en ? /All running jobs of the Agent are cancelled/ : /Alle laufenden Aufträge des Agenten/).waitFor();
    assert.equal(calls.length, 0, "nothing is sent before the confirmation");
    await fits(page, "dialog[open]", `${label(size)} ${locale}: question`);
    await dialog.getByRole("button", { name: en ? "Trigger emergency stop" : "Not-Aus auslösen" }).click();
    await page.locator(".pa-kill-on").waitFor();
    assert.deepEqual(calls[0], { method: "POST", path: "kill", body: {} });
    const on = page.locator(".pa-kill-on");
    assert.match(await on.innerText(), en ? /Emergency stop on since/ : /Not-Aus aktiv seit/);
    assert.equal(await on.locator("svg").count(), 1, "state has a symbol");
    assert.equal(await page.locator(".pa-jobs .pa-title-row .pa-icon").isDisabled(), true, "continue all is locked");
    assert.match(await page.locator(".pa-phone-head .pa-kill-round, .pa-brand-kill .pa-kill-round").first().getAttribute("aria-label"), en ? /Emergency stop on since/ : /Not-Aus aktiv seit/);
    await fits(page, ".pa-main", `${label(size)} ${locale}: stop on`);
    await shot(page, `183-kill-${size.width}-${locale}`);
    // The approval stays visible, but cannot be approved.
    await section(page, en ? /^Approvals/ : /^Freigaben/);
    await page.locator(".pa-approvals .pa-row").first().click();
    const card = page.getByRole("dialog");
    await card.getByText(en ? /Paused – visible/ : /Pausiert – sichtbar/).waitFor();
    assert.equal(await card.getByRole("button", { name: en ? "Approve" : "Freigeben", exact: true }).count(), 0, "no approve while stopped");
    await page.keyboard.press("Escape");
    await card.waitFor({ state: "hidden" });
    // Lifting is a button of its own; "Alles fortsetzen" continues what the stop paused.
    await page.locator(".pa-kill").getByRole("button", { name: en ? "Resume" : "Wieder aufnehmen" }).click();
    await page.getByRole("dialog").getByRole("button", { name: en ? "Continue everything" : "Alles fortsetzen" }).click();
    await page.locator(".pa-kill .pa-kill-button").waitFor();
    assert.deepEqual(calls.at(-1), { method: "POST", path: "kill/resume", body: { all: true } });
    assert.equal(calls.filter((c) => c.path.startsWith("approvals")).length, 0, "nothing approved");
    // Protokoll: the stop and the queued mail, each decision as a word with a symbol; the chain checks.
    await section(page, en ? "Log" : "Protokoll");
    const log = page.locator("#pa-panel-audit");
    await log.locator(".pa-audit-list li").nth(1).waitFor();
    const heads = await log.locator(".pa-audit-head b").allInnerTexts();
    assert.deepEqual(heads, en ? ["Emergency stop", "Waits for approval"] : ["Not-Aus", "Wartet auf Freigabe"]);
    assert.equal(await log.locator(".pa-audit-head svg").count(), 2);
    await log.getByRole("button", { name: en ? "Check chain" : "Kette prüfen" }).click();
    await log.getByText(en ? /Chain unchanged: 2 entries/ : /Kette unverändert: 2 Einträge/).waitFor();
    await fits(page, ".pa-main", `${label(size)} ${locale}: Protokoll`);
    await shot(page, `183-audit-${size.width}-${locale}`);
    console.log(`ok - ${label(size)} ${locale}: stop after a question${size.phone ? " from the head" : ""}, state in words, approval halted, lifted on purpose, Protokoll`);
    await ctx.close();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

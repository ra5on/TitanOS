// 1.83 (AP E.3, AP M): the approval bundle of a run without the person. The
// push link /agent?approvals=<run> opens Aufträge › Freigaben with its count
// and the card (a sheet on the phone); "Alle ohne Warnung freigeben" takes the
// two plain entries, the sensitive mail is rejected with a reason. The task
// says "Wartet auf Freigabe (3)" in words and with a lock. Desktop 1280 px and
// phone 390 px, German, then English on the desktop. Isolated fixtures only.
//   UI_URL=http://127.0.0.1:5861 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-approvals-183.mjs
import assert from "node:assert/strict";
import { agentState, fits, label, launch, open, origin, section, shot, sizes } from "./test-ui-agent-183-common.mjs";

function job(id, tool, title, text, args) {
  return {
    id,
    parent: "root",
    request: { tool, requestId: "agent-" + id, chatId: "c-task" },
    status: "waiting",
    phase: "approval",
    token: "tok-" + id,
    completedSteps: 0,
    totalSteps: 1,
    created: "2027-01-21T07:00:00Z",
    updated: "2027-01-21T07:00:00Z",
    seen: false,
    // A created item carries its fields, a catalog call {tool, args} (proposal.ts).
    preview: { title, text, data: tool === "mail.new" ? { tool: "mail_send", args } : args },
  };
}
function approvals() {
  const base = { runId: "run1", taskId: "t-mail", kind: "change", created: "2027-01-21T07:00:00Z", expires: "2027-01-24T07:00:00Z", taskTitle: "Mails beantworten" };
  return [
    { ...base, id: "ap1", ref: "a1", jobId: "j1", tool: "mail.new", title: "Neue E-Mail senden", summary: "Mail senden an anna@example.org", sensitive: false, state: "pending",
      job: job("j1", "mail.new", "Neue E-Mail senden", "Mail senden an anna@example.org", { to: ["anna@example.org"], subject: "Termin am Freitag", text: "Hallo Anna, Freitag um 10 Uhr passt mir." }) },
    { ...base, id: "ap2", ref: "a2", jobId: "j2", tool: "reminders.create", title: "Erinnerung anlegen", summary: "Erinnerung „Rechnung bezahlen“", sensitive: false, state: "pending",
      job: job("j2", "reminders.create", "Erinnerung anlegen", "Erinnerung „Rechnung bezahlen“ anlegen", { title: "Rechnung bezahlen" }) },
    { ...base, id: "ap3", ref: "a3", jobId: "j3", tool: "mail.new", title: "Neue E-Mail senden", summary: "Mail senden an chef@example.org", sensitive: true, state: "pending",
      job: job("j3", "mail.new", "Neue E-Mail senden", "Mail senden an chef@example.org", { to: ["chef@example.org"], subject: "Urlaubsantrag", text: "Ich nehme die Woche ab dem 1. Februar frei." }) },
  ];
}

const { browser, errors, fixture } = await launch();
try {
  for (const [size, locale] of [...sizes.map((s) => [s, "de"]), [sizes[0], "en"]]) {
    const en = locale === "en";
    const list = approvals();
    const task = {
      id: "t-mail", title: "Mails beantworten", prompt: "Beantworte die Mails von Anna.",
      repeat: { kind: "days", every: 1, times: ["08:00"], start: "2027-01-01" },
      created: "2027-01-01T08:00:00Z", next: "2027-01-22T07:00:00Z", zone: "Europe/Berlin",
      action: "agent", state: "waiting_approval", approvals: 3, approvalsRun: "run1",
    };
    const { ctx, page, calls } = await open(fixture, size, {
      locale,
      state: () => agentState({ jobs: list.filter((a) => a.job.status === "waiting").map((a) => a.job) }),
      handle(path, { method, body }) {
        if (path === "tasks") return [task];
        if (path.startsWith("approvals") && method === "GET") return list;
        const m = /^approvals\/([^/]+)\/(approve|reject)$/.exec(path);
        if (m && method === "POST") {
          const a = list.find((x) => x.id === m[1]);
          assert.ok(a, "known approval " + m[1]);
          a.state = m[2] === "approve" ? "approved" : "rejected";
          if (body?.reason) a.reason = body.reason;
          a.job.status = m[2] === "approve" ? "running" : "canceled";
          return a;
        }
        return undefined;
      },
    });
    // The push link opens the card of the run.
    await page.goto(origin + "/agent?approvals=run1");
    const dialog = page.getByRole("dialog");
    await dialog.getByText("anna@example.org").first().waitFor();
    const tab = page.locator('.pa-sections [data-section="approvals"]');
    assert.equal(await tab.getAttribute("aria-selected"), "true", "Freigaben is the open section");
    assert.equal((await tab.locator(".pa-section-count").innerText()).trim(), "3");
    assert.equal(await tab.locator(".pa-section-count").getAttribute("aria-label"), en ? "3 open approvals" : "3 offene Freigaben");
    if (size.phone) assert.ok(await dialog.evaluate((d) => d.classList.contains("sheet")), "the card is a sheet on the phone");
    const card = await dialog.innerText();
    for (const s of ["Termin am Freitag", "Hallo Anna, Freitag um 10 Uhr passt mir.", "chef@example.org", "Urlaubsantrag"])
      assert.ok(card.includes(s), `card shows ${s}`);
    assert.match(card, en ? /Sensitive/ : /Sensibel/);
    await fits(page, "dialog[open]", `${label(size)} ${locale}: approval card`);
    await shot(page, `183-approvals-${size.width}-${locale}`);
    // Only the two entries without a warning go together.
    await dialog.getByRole("button", { name: en ? /Approve all without a warning \(2\)/ : /Alle ohne Warnung freigeben \(2\)/ }).click();
    await page.waitForFunction(() => document.querySelectorAll("dialog[open] .pa-approval-item").length === 3);
    await expectCalls(calls, [
      { method: "POST", path: "approvals/ap1/approve", body: { token: "tok-j1" } },
      { method: "POST", path: "approvals/ap2/approve", body: { token: "tok-j2" } },
    ]);
    // The sensitive mail is decided on its own: rejected with a reason.
    const item = dialog.locator(".pa-approval-item").filter({ hasText: "chef@example.org" });
    await item.getByRole("button", { name: en ? "Reject" : "Ablehnen" }).click();
    await item.locator("textarea").fill(en ? "Not now" : "Nicht jetzt");
    await item.getByRole("button", { name: en ? "Reject" : "Ablehnen" }).last().click();
    await item.getByText(en ? /Rejected: Not now/ : /Abgelehnt: Nicht jetzt/).waitFor();
    assert.deepEqual(calls.at(-1), { method: "POST", path: "approvals/ap3/reject", body: { reason: en ? "Not now" : "Nicht jetzt" } });
    assert.equal(calls.filter((c) => c.path.endsWith("/approve")).length, 2, "nothing sensitive approved");
    await page.keyboard.press("Escape");
    await dialog.waitFor({ state: "hidden" });
    // Geplant: the task waits for approval, in words and with a lock.
    await section(page, en ? "Scheduled" : "Geplant");
    const state = page.locator(".pa-task [data-task-state=waiting_approval]");
    assert.equal((await state.innerText()).trim(), en ? "Waiting for approval (3)" : "Wartet auf Freigabe (3)");
    assert.equal(await state.locator("svg").count(), 1);
    await fits(page, ".pa-main", `${label(size)} ${locale}: Geplant with a waiting task`);
    console.log(`ok - ${label(size)} ${locale}: push link, count, card${size.phone ? " as a sheet" : ""}, bundle without the sensitive one, reject with reason`);
    await ctx.close();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

async function expectCalls(calls, want) {
  for (let i = 0; i < 50 && want.some((w) => !calls.some((c) => c.path === w.path)); i++)
    await new Promise((r) => setTimeout(r, 100));
  for (const w of want) assert.deepEqual(calls.find((c) => c.path === w.path), w);
}

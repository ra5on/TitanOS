// 1.83 (AP G, AP M): Aufträge › Überwachung. An alarm's push link
// (/agent?monitor=1) opens the section; a rule is added from a template, shows
// its state in words and with a symbol, the firing count on the section, its
// last value and line, can be paused and sends a test. A user account has no
// Überwachung. Desktop 1280 px and phone 390 px, German, then English on the
// desktop. Isolated fixtures only (no disk, no Docker, no journal).
//   UI_URL=http://127.0.0.1:5861 PLAYWRIGHT_MODULE=… node scripts/test-ui-agent-monitor-183.mjs
import assert from "node:assert/strict";
import { fits, label, launch, open, openJobs, origin, shot, sizes } from "./test-ui-agent-183-common.mjs";

const rule = {
  id: "r1", title: "Volume über 85 %", metric: "disk_used", target: "tank", op: ">", threshold: 85,
  forMinutes: 5, severity: "warn", template: "volume-85", created: "2027-01-21T09:00:00Z",
};
const templates = [
  { id: "volume-85", title: "Volume über 85 % (Warnung)", titleEn: "Volume above 85 % (warning)", suggestion: true, rule },
  { id: "cpu-high", title: "CPU über 90 % für 10 Minuten", titleEn: "CPU above 90 % for 10 minutes", suggestion: true,
    rule: { ...rule, id: "", title: "CPU hoch", metric: "cpu", target: "", threshold: 90, forMinutes: 10 } },
];

const { browser, errors, fixture } = await launch();
try {
  for (const [size, locale] of [...sizes.map((s) => [s, "de"]), [sizes[0], "en"]]) {
    const en = locale === "en";
    let rules = [];
    const { ctx, page, calls } = await open(fixture, size, {
      locale,
      handle(path, { method, body }) {
        if (path === "monitor/templates") return templates;
        if (path.startsWith("monitor/state"))
          return { settled: true, series: rules.length, rules };
        if (path === "monitor/rules" && method === "POST") {
          assert.deepEqual(body, { template: "volume-85" });
          rules = [{
            rule: { ...rule }, status: "firing",
            targets: [{ target: "tank", phase: "firing", since: "2027-01-21T09:05:00Z", known: true, value: 91, text: "91 %",
              spark: [
                { at: "2027-01-21T08:30:00Z", value: 80 },
                { at: "2027-01-21T08:45:00Z", value: 86 },
                { at: "2027-01-21T09:00:00Z", value: 91 },
              ] }],
          }];
          return rule;
        }
        if (path === "monitor/rules/r1" && method === "PUT") {
          rules[0].rule.paused = !!body.paused;
          rules[0].status = body.paused ? "paused" : "firing";
          return rules[0].rule;
        }
        if (path === "monitor/rules/r1/test" && method === "POST") return { sent: true };
        return undefined;
      },
    });
    // The push of an alarm lands on Überwachung.
    await page.goto(origin + "/agent?monitor=1");
    const tab = page.locator('.pa-sections [data-section="monitor"]');
    await tab.waitFor();
    await page.waitForFunction(() => document.querySelector('.pa-sections [data-section="monitor"]')?.getAttribute("aria-selected") === "true");
    const pane = page.locator("#pa-panel-monitor");
    await pane.getByText(en ? /No monitoring rule yet/ : /Noch keine Überwachungsregel/).waitFor();
    await pane.locator("select").selectOption("volume-85");
    await pane.getByRole("button", { name: en ? "Add" : "Hinzufügen" }).click();
    const item = pane.locator(".pa-monitor-rule").first();
    await item.waitFor();
    assert.deepEqual(calls[0], { method: "POST", path: "monitor/rules", body: { template: "volume-85" } });
    const head = item.locator(".pa-monitor-head");
    assert.equal((await head.locator(".pa-monitor-state").innerText()).trim(), "Alarm");
    assert.equal(await head.locator("svg").count(), 1, "state has a symbol");
    assert.match(await item.innerText(), /91 %/);
    assert.ok(await item.locator("svg.pa-monitor-spark").getAttribute("aria-label"), "the line is described in words");
    await page.waitForFunction(() => document.querySelector('.pa-sections [data-section="monitor"] .pa-section-count')?.textContent === "1");
    assert.equal(await tab.locator(".pa-section-count").getAttribute("aria-label"), en ? "1 rules firing" : "1 Regeln lösen aus");
    await fits(page, ".pa-main", `${label(size)} ${locale}: Überwachung`);
    await shot(page, `183-monitor-${size.width}-${locale}`);
    await item.getByRole("button", { name: en ? "Send test" : "Test senden" }).click();
    await pane.getByText(en ? "Test alarm sent." : "Test-Alarm gesendet.").waitFor();
    await item.getByRole("button", { name: en ? "Pause" : "Pausieren" }).click();
    await item.locator(".pa-monitor-state").filter({ hasText: en ? "Paused" : "Pausiert" }).waitFor();
    assert.deepEqual(calls.map((c) => c.path), ["monitor/rules", "monitor/rules/r1/test", "monitor/rules/r1"]);
    assert.equal(calls[2].body.paused, true);
    console.log(`ok - ${label(size)} ${locale}: alarm link opens Überwachung, rule from a template, state and count, test, pause`);
    await ctx.close();
  }
  // An account without administration has no Überwachung (the routes answer 403 anyway).
  {
    const { ctx, page } = await open(fixture, sizes[1], { role: "user" });
    await page.goto(origin + "/agent");
    await openJobs(page, sizes[1]);
    assert.equal(await page.locator('.pa-sections [data-section="monitor"]').count(), 0);
    assert.equal(await page.locator("#pa-panel-monitor").count(), 0);
    console.log("ok - user account: no Überwachung");
    await ctx.close();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

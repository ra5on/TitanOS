import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
import { notesFake } from "./test-ui-notes-fixture.mjs";
const engine = process.env.ENGINE || "webkit";
const browser = await (await import(process.env.PLAYWRIGHT_MODULE || "playwright"))[engine].launch();
try {
  for (const phone of [true, false]) {
    const mode = phone ? "phone" : "desktop",
      w = phone ? 390 : 1440,
      errors = [];
    const { ctx, page } = await fixtureFactory(browser, errors)("owner", "graphit", w, "de", {
      nativeShell: true,
      isMobile: phone,
      hasTouch: phone,
      viewport: { width: w, height: phone ? 844 : 900 },
      reducedMotion: "reduce",
      serviceWorkers: "block",
    });
    page.setDefaultTimeout(7500);
    const fake = notesFake(),
      id = "aaaa222244446666";
    fake.st.notes.push({
      ...fake.st.notes[0],
      id,
      title: "Prüfstand",
      text: "# Prüfstand\n\nVorher.",
      by: "alex",
      readOnly: false,
      sharedBy: undefined,
      attachments: [],
    });
    let offline = false,
      failed = 0;
    await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, agent: true } }));
    await ctx.route("**/api/v1/notes**", (r) => {
      if (
        offline &&
        r.request().method() === "PUT" &&
        r
          .request()
          .url()
          .endsWith("/notes/" + id)
      ) {
        failed++;
        return r.fulfill({
          status: 503,
          json: { error: { code: "notes_unavailable", message: "Testvolume vorübergehend offline" } },
        });
      }
      return fake.handle(r);
    });
    await page.goto((process.env.UI_URL || "http://127.0.0.1:5349") + "/notizen");
    let p = page.mainFrame();
    if (!phone) p = await (await page.locator("section.win iframe").first().elementHandle()).contentFrame();
    async function lock(label) {
      const direct = p.locator("[data-lock]:visible");
      if (await direct.count()) await direct.click();
      else {
        await p.locator("[data-more]").click();
        await p.getByRole("menuitem", { name: label, exact: true }).click();
      }
    }
    async function unlock(method, value) {
      await p.locator("[data-unlock]").click();
      const field = p.locator("[data-unlock-" + method + "]");
      await field.fill(value);
      await field.press("Enter");
      await p.locator("[data-sealed]").waitFor({ state: "detached" });
    }
    await p.locator('[data-note="Prüfstand"]:visible').click();
    await lock("Notiz sperren");
    await p.locator("[data-setup-pin]").fill("5174");
    await p.locator("[data-setup-pin2]").fill("5174");
    await p.locator("[data-setup-use-password]").check();
    await p.locator("[data-setup-password]").fill("Testkonto-Eins");
    await p.locator("[data-setup-password2]").fill("Testkonto-Eins");
    await p.locator("[data-setup-next]").click();
    await p.locator("[data-recovery-stored]").check();
    await p.locator("[data-setup-finish]").click();
    await p.getByRole("dialog").waitFor({ state: "hidden" });
    await lock("Jetzt sperren");
    await p.locator("[data-sealed]").waitFor();
    await page.clock.install();
    await unlock("password", "Testkonto-Eins");
    await page.clock.fastForward(300010);
    await p.locator("[data-sealed]").waitFor();
    await unlock("pin", "5174");
    console.log(
      engine,
      mode,
      "Passwort und PIN erfolgreich, Inaktivitätssperre nach fünf simulierten Minuten",
    );
    const text = "# Prüfstand\n\nUngesicherte Messung";
    await p.locator("[data-edit]").click();
    await p.locator("[data-editor]").fill(text);
    offline = true;
    await lock("Jetzt sperren");
    await p.locator("[data-sealed]").waitFor();
    assert.equal(failed, 1);
    assert.ok(!(await p.locator("[data-note-content]").innerText()).includes("Ungesicherte Messung"));
    offline = false;
    const escrow = () =>
      p.evaluate(() =>
        Object.fromEntries(Object.entries(sessionStorage).filter(([k]) => k.includes("notes.lockedDraft."))),
      );
    const entries = await escrow();
    assert.equal(Object.keys(entries).length, 1);
    const record = Object.values(entries)[0];
    assert.match(record, /titanos-locked-note/);
    assert.ok(!record.includes("Messung"));
    await page.reload();
    p = page.mainFrame();
    if (!phone) p = await (await page.locator("section.win iframe").first().elementHandle()).contentFrame();
    await p.locator('[data-note="Prüfstand"]:visible').click();
    await p.locator("[data-sealed]").waitFor();
    await unlock("pin", "5174");
    await p.locator("[data-note-view]").getByText("Ungesicherte Messung", { exact: true }).waitFor();
    await p.locator("[data-save]").click();
    await p.locator("[data-save-state=saved]").waitFor();
    assert.equal(Object.keys(await escrow()).length, 0);
    await lock("Jetzt sperren");
    await unlock("password", "Testkonto-Eins");
    assert.ok((await p.locator("[data-note-view]").innerText()).includes("Ungesicherte Messung"));
    const stored = fake.st.notes.find((n) => n.id === id);
    assert.ok(stored.text.startsWith("titanos-locked-note:") && !stored.text.includes("Ungesicherte"));
    // Another client saved after this editor's revision. Recover locally, then explicitly reload the server version.
    const prior = stored.text,
      storeRev = stored.rev;
    await p.locator("[data-edit]").click();
    await p.locator("[data-editor]").fill("# Prüfstand\n\nKonkurrierender Entwurf");
    stored.rev++;
    await lock("Jetzt sperren");
    await p.locator("[data-sealed]").waitFor();
    await unlock("pin", "5174");
    await p.locator("[data-save-state=conflict]").waitFor();
    console.log(
      engine,
      mode,
      "Neuladen behält nur den verschlüsselten Entwurf im Tab. Konkurrierende Revision verhindert Überschreiben.",
    );
    assert.equal(stored.text, prior);
    assert.equal(stored.rev, storeRev + 1);
    assert.ok((await p.locator("[data-note-view]").innerText()).includes("Konkurrierender Entwurf"));
    await p.locator(".state button").click();
    await p.locator("[data-sealed]").waitFor();
    assert.equal(Object.keys(await escrow()).length, 0);
    await unlock("pin", "5174");
    if (phone) {
      await p.locator(".ncontent>.back:visible").click();
      await p.locator('[data-note="Prüfstand"]:visible').click();
      await p.locator("[data-sealed]").waitFor();
      await unlock("pin", "5174");
      console.log(engine, mode, "Die Rückkehr zur Seitenliste sperrt dieselbe Notiz.");
    }
    await p.locator("[data-more]").click();
    await p.locator("[data-remove-lock]").click();
    await p.waitForFunction(
      () =>
        !document.querySelector("[data-sealed]") &&
        document.querySelector("[data-lock]")?.getAttribute("aria-label") === "Notiz sperren",
    );
    assert.equal(stored.locked, false);
    assert.equal(stored.text, text);
    console.log(
      engine,
      mode,
      "Fehlender Zugriff auf das Volume beim Sperren: Entwurf nach Entsperren wieder da, erneut verschlüsselt gespeichert, nach erneutem Öffnen geprüft und Sperre entfernt",
    );
    assert.deepEqual(errors, []);
    await ctx.close();
  }
} finally {
  await browser.close();
}

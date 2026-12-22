// End-to-end workspace journeys with local fixtures and a real three-page PDF.
import assert from "node:assert/strict";
import { mkdirSync, readFileSync } from "node:fs";
import { fixtureFactory, kyceVisible } from "./test-ui-fixtures.mjs";
import { notesFake } from "./test-ui-notes-fixture.mjs";
const { chromium, webkit } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const engine = process.env.ENGINE || "webkit",
  base = process.env.UI_URL || "http://127.0.0.1:5349",
  out = process.env.SHOT_DIR;
if (out) mkdirSync(out, { recursive: true });
const browser = await { chromium, webkit }[engine].launch();
try {
  for (const mode of ["phone", "desktop"]) {
    const touch = mode === "phone",
      w = touch ? 390 : 1440,
      h = touch ? 844 : 900,
      errors = [];
    const { ctx, page, data } = await fixtureFactory(browser, errors)("owner", "graphit", w, "de", {
      nativeShell: true,
      viewport: { width: w, height: h },
      isMobile: touch,
      hasTouch: touch,
      serviceWorkers: "block",
      reducedMotion: "reduce",
    });
    page.setDefaultTimeout(9000);
    const fake = notesFake(),
      id = "aaaabbbb00000001",
      att = "aaaabbbb00000002",
      book = "aaaabbbb00000003",
      folder = "aaaabbbb00000004";
    const file = {
      id: att,
      name: "Verkabelungsplan.pdf",
      size: 2200,
      type: "application/pdf",
      created: "2026-11-28T10:00:00Z",
    };
    const fence = (b) => ["```titanos-note", JSON.stringify(b), "```"].join("\n");
    const pdf = {
      kind: "pdf",
      key: "quelle",
      page: 2,
      caption: "Anschluss neben der Werkbank",
      region: { x: 0.08, y: 0.44, w: 0.77, h: 0.1 },
      attachment: att,
    };
    const text =
      "# Werkstattplanung\n\nZwei Anschlüsse für die Werkbank. #projekt\n\n- [x] Kabelwege ausmessen\n- [ ] Anschlüsse beschriften\n\n" +
      fence(pdf) +
      "\n";
    fake.st.folders = [
      { id: book, name: "Haus & Technik" },
      { id: folder, name: "Planung", parent: book },
    ];
    fake.st.notes.push({
      ...fake.st.notes[0],
      id,
      title: "Werkstattplanung",
      folder: book,
      readOnly: false,
      by: "alex",
      sharedBy: undefined,
      attachments: [file],
      tags: ["projekt"],
      text,
    });
    const shortcuts = [];
    data.prefs.notesworkspace = { entries: shortcuts };
    // Since 1.92 the field is Kyce's (services.kyce or services.kyceApp).
    await ctx.route("**/api/v1/services/state", (r) =>
      r.fulfill({ json: { notes: true, agent: true, kyce: true, kyceApp: true } }),
    );
    await ctx.route("**/api/v1/notes**", fake.handle);
    await ctx.route("**/api/v1/**/attachments/" + att + "*", (r) =>
      r.fulfill({
        body: readFileSync(new URL("./testdata/editor-selection/Bereiche.pdf", import.meta.url)),
        contentType: "application/pdf",
      }),
    );
    await ctx.route("**/api/v1/preferences/notesworkspace", (r) => {
      const { entry, remove } = r.request().postDataJSON();
      const at = shortcuts.findIndex((v) => JSON.stringify(v) === JSON.stringify(entry));
      if (remove && at >= 0) shortcuts.splice(at, 1);
      if (!remove && at < 0) shortcuts.push(entry);
      return r.fulfill({ json: { entries: shortcuts } });
    });

    await page.goto(base + "/notizen");
    let p = page.mainFrame();
    if (!touch) {
      const iframe = await page.locator("section.win iframe").first().elementHandle();
      p = await iframe.contentFrame();
    } else await p.locator(".phone-bar").waitFor();
    await p.locator('[data-note="Werkstattplanung"]:visible').click();
    const pdfTool = p.locator("[data-tool=pdf]");
    await pdfTool.waitFor();
    await p
      .getByRole("checkbox", { name: /Anschlüsse beschriften/ })
      .first()
      .click();
    await p.waitForFunction(
      () => document.querySelectorAll("[data-note-view] input.n-check:checked").length === 2,
    );
    await pdfTool.getByRole("button", { name: "Quellstelle öffnen" }).click();
    await pdfTool.locator(".area").waitFor({ timeout: 20000 });
    assert.ok(await pdfTool.locator("canvas").evaluate((el) => el.width > 100 && el.height > 50));
    const selector = pdfTool.locator(".selector");
    await selector.focus();
    await selector.press("ArrowDown");
    await p.waitForFunction(
      () => parseFloat(document.querySelector("[data-tool=pdf] .area")?.style.top ?? "0") > 44,
    );
    if (out) await pdfTool.screenshot({ path: out + "/PDF-Quelle-" + engine + "-" + mode + ".png" });
    await pdfTool.getByRole("button", { name: "Lesezeichen setzen" }).click();
    await p.waitForFunction(
      () => document.querySelector("[data-tool=pdf] .mark")?.getAttribute("aria-pressed") === "true",
    );
    await pdfTool.getByRole("button", { name: "Schließen", exact: true }).click();
    async function quick(v) {
      if (touch) {
        const content = p.locator(".ncontent>.back:visible");
        const list = p.locator(".nlist .back:visible");
        if (await content.count()) await content.click();
        if (await list.count()) await list.click();
      }
      await p
        .locator("[data-quick=" + v + "]:visible")
        .first()
        .click();
    }
    await quick("marks");
    await p
      .getByRole("dialog")
      .getByRole("button", { name: /Werkstattplanung/ })
      .click();
    await pdfTool.waitFor();
    await p.locator(".more-wrap > button").click();
    await p.locator("[data-note-location]").click();
    await p.getByRole("dialog").locator("select").selectOption(folder);
    await p.getByRole("button", { name: "Verknüpfen", exact: true }).click();
    await p.waitForFunction(() =>
      document.querySelector("dialog[open] .entry")?.textContent.includes("Planung"),
    );
    await p.getByRole("dialog").getByRole("button", { name: "Schließen", exact: true }).click();
    await quick("filters");
    const dlg = p.getByRole("dialog");
    await dlg.locator("input").fill("#projekt has:pdf");
    await dlg.getByRole("button", { name: "Filter speichern" }).click();
    await dlg.getByRole("button", { name: "#projekt has:pdf" }).click();
    await p.locator('[data-note="Werkstattplanung"]:visible').click();
    await quick("tasks");
    await p.getByRole("dialog").getByText("Koffer", { exact: true }).waitFor();
    assert.equal(
      await p.getByRole("dialog").getByRole("button", { name: "„Koffer“ abhaken" }).isDisabled(),
      true,
    );
    assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
    await p.getByRole("dialog").getByRole("button", { name: "Schließen", exact: true }).click();

    for (const kind of ["filters", "marks"]) {
      await quick(kind);
      await dlg.locator(".entry .icon").click();
      await dlg.locator(".entry").waitFor({ state: "detached" });
      await dlg.getByRole("button", { name: "Schließen", exact: true }).click();
    }
    await quick("recent");
    await dlg.getByRole("button", { name: "Werkstattplanung", exact: true }).click();
    await pdfTool.waitFor();
    await p.locator("[data-more]").click();
    await p.locator("[data-note-location]").click();
    await dlg.locator(".entry .icon").click();
    await dlg.locator(".entry").waitFor({ state: "detached" });
    await dlg.getByRole("button", { name: "Schließen", exact: true }).click();
    assert.equal(shortcuts.length, 0);
    assert.ok(fake.st.notes.some((n) => n.id === id && n.folder === book));
    console.log(
      engine,
      mode,
      "Gespeicherten Filter, Lesezeichen und zweiten Ablageort entfernt, Seite aus Verlauf wieder geöffnet, Original erhalten",
    );
    console.log(
      engine,
      mode,
      "PDF-Quelle lesen und markieren, Lesezeichen anwählen, zweite Ablage verknüpfen, Filter speichern und ausführen, Leserecht bei Aufgaben",
    );
    async function showSettings() {
      const back = p.locator(".ncontent>.back:visible");
      if (touch && (await back.count())) await back.click();
      const list = p.locator(".nlist .back:visible");
      if (touch && (await list.count())) await list.click();
      await p.locator("[data-notes-settings]:visible").first().click();
    }
    await showSettings();
    const slider = p.locator("[data-notes-opacity]"),
      display = p.locator("[data-notes-mode]");
    assert.equal(await slider.inputValue(), "90");
    assert.equal(await display.inputValue(), "auto");
    await display.selectOption("light");
    await slider.fill("65");
    assert.equal(await p.locator(".notes-appearance").getAttribute("data-mode"), "light");
    await p.getByRole("dialog").getByRole("button", { name: "Schließen", exact: true }).click();
    await showSettings();
    assert.equal(await slider.inputValue(), "65");
    assert.equal(await display.inputValue(), "light");
    await display.selectOption("dark");
    assert.equal(await p.locator(".notes-appearance").getAttribute("data-mode"), "dark");
    await display.selectOption("auto");
    await slider.fill("90");
    await p.locator("[data-autosave]").check();
    await p.getByRole("dialog").getByRole("button", { name: "Schließen", exact: true }).click();
    if (touch) await p.locator("[data-place=all]:visible").first().click();
    await p.locator("[data-new-note]:visible").first().click();
    await p.locator("[data-editor]").fill("Kalkulation");
    async function add(type) {
      const btn = p.locator("[data-insert-tool=" + type + "]:visible").first();
      if (!(await btn.count())) await p.locator("[data-more]").click();
      await btn.click();
    }
    await add("calc");
    const calc = p.locator("[data-tool=calc]"),
      expr = calc.getByLabel("Rechnung", { exact: true });
    await expr.fill("1/0");
    assert.equal(await calc.locator("output").innerText(), "—");
    await expr.fill("(2,5 + 2) × 4");
    assert.equal(await calc.locator("output").innerText(), "18");
    for (const [kind, values, result] of [
      ["salary", [24, 40, 52], "4.160,00"],
      ["expenses", [12, 40, 8], "60,00"],
      ["budget", [2, 100, 10], "220,00"],
    ]) {
      await calc.locator("select").selectOption(kind);
      for (const [i, n] of values.entries()) {
        const f = calc.locator("input").nth(i);
        await f.fill(String(n));
        await f.press("Tab");
      }
      assert.ok((await calc.locator("output").innerText()).includes(result), kind);
    }
    await add("slides");
    const slides = p.locator("[data-tool=slides]");
    await slides.getByRole("button", { name: "Folie bearbeiten" }).click();
    await slides.getByLabel("Folientitel").fill("Netzplan");
    await slides.getByRole("button", { name: "Folie hinzufügen" }).click();
    await slides.getByLabel("Folientitel").fill("Anschlüsse");
    await slides.getByRole("button", { name: "Ansehen" }).click();
    await slides.getByRole("button", { name: "Vorherige Folie" }).click();
    assert.equal(await slides.locator("h3").innerText(), "Netzplan");
    await p.locator("[data-save-state=saved]").waitFor();
    await page.reload();
    if (!touch) p = await (await page.locator("section.win iframe").first().elementHandle()).contentFrame();
    else p = page.mainFrame();
    await p.locator('[data-note="Kalkulation"]:visible').click();
    assert.ok((await p.locator("[data-tool=calc] output").innerText()).includes("220,00"));
    await p.locator("[data-tool=slides]").getByRole("button", { name: "Nächste Folie" }).click();
    assert.equal(await p.locator("[data-tool=slides] h3").innerText(), "Anschlüsse");
    console.log(
      engine,
      mode,
      "Auto/Hell/Dunkel/Deckkraft, Autosave, vier Rechenmodi mit Fehlerfall, Präsentation mit zwei Folien nach Wiederöffnen",
    );

    const paragraph = p
      .locator("[data-note-view] [data-note-part]")
      .filter({ hasText: "Kalkulation" })
      .first();
    await paragraph.click();
    const field = p.locator("[data-block-writing]");
    await field.waitFor();
    await field.evaluate((el) => {
      el.focus();
      el.setSelectionRange(0, 5);
      el.dispatchEvent(new Event("select"));
      document.dispatchEvent(new Event("selectionchange"));
    });
    const agent = p.locator("[data-ask-passage]");
    if (kyceVisible) {
      await agent.waitFor();
      await agent.click();
      // The quote shows in the Kyce field (1.95: KycePanel).
      assert.equal(await p.locator("[data-kyce-field] blockquote:visible").innerText(), "Kalku");
      if (touch || (await p.getByRole("dialog", { name: /^(Kyce|Agent)$/ }).count()))
        await page.keyboard.press("Escape");
      else await p.locator("[data-agent-open]").click();
    } else assert.equal(await agent.count(), 0, "Kyce is hidden");
    await field.focus();
    await field.evaluate((el) => el.setSelectionRange(0, 5));
    await p.locator("[data-format]").click();
    await p.locator("[data-style=bold]").click();
    assert.ok((await field.inputValue()).startsWith("**Kalku**"));
    await p.locator("[data-undo]").click();
    assert.ok((await field.inputValue()).startsWith("Kalkulation"));
    await field.press("Control+Shift+z");
    assert.ok((await field.inputValue()).startsWith("**Kalku**"));
    await field.press("Control+z");
    await field.evaluate((el) => el.setSelectionRange(0, 5));
    await p.locator("[data-format]").click();
    const format = p.getByRole("dialog");
    await format.locator("select").first().selectOption("serif");
    await format.locator("select").nth(1).selectOption("20");
    await format.getByRole("button", { name: "Anwenden", exact: false }).click();
    assert.ok((await field.inputValue()).includes("serif"));
    await p.locator("[data-undo]").click();
    await p.locator("[data-save-state=saved]").waitFor();
    console.log(
      engine,
      mode,
      `${kyceVisible ? "Auswahl an Kyce übergeben (Zitat geprüft), " : ""}Fett, Rückgängig/Wiederholen, Schriftart und Größe`,
    );
    if (touch) {
      await p.locator(".ncontent>.back:visible").click();
      await p.locator(".nlist .back:visible").click();
    }
    await p.locator('[data-folder="Haus & Technik"]:visible').first().click();
    await p.locator("[data-section-new]").click();
    await p.locator("[data-folder-name]").fill("Einkauf");
    await p.getByRole("dialog").locator("button.btn-primary").click();
    const section = fake.st.folders.find((f) => f.name === "Einkauf");
    assert.equal(section?.parent, book);
    await p.locator('[data-section="' + section.id + '"]').click();
    await p.locator("[data-new-note]:visible").click();
    await p.locator("[data-editor]").fill("Bestellung für den Schaltschrank");
    await p.locator("[data-save-state=saved]").waitFor();
    assert.equal(
      fake.st.notes.find((n) => n.title === "Bestellung für den Schaltschrank")?.folder,
      section.id,
    );
    if (touch) await p.locator(".ncontent>.back:visible").click();
    await p.locator("[data-notes-search]:visible").fill("Schaltschrank");
    await p.locator('[data-note="Bestellung für den Schaltschrank"]:visible').click();
    console.log(engine, mode, "Notizbuch → Abschnitt anlegen → Seite schreiben → über Suche wieder öffnen");
    const title = "Bestellung für den Schaltschrank";
    const order = fake.st.notes.find((n) => n.title === title);
    async function menu(action) {
      await p.locator("[data-more]:visible").click();
      await p.locator(action).click();
    }
    await menu("[data-pin]");
    await menu("[data-switcher-menu]");
    const switcher = p.getByRole("dialog");
    await switcher.getByRole("button", { name: "Angeheftet", exact: true }).click();
    await switcher.locator("input").fill("Schaltschrank");
    await switcher.locator('[data-switch-note="' + order.id + '"]').click();
    assert.equal(order.pinned, true);
    await menu("[data-template-toggle]");
    if (touch) await p.locator(".ncontent>.back:visible").click();
    await p.locator("[data-templates]:visible").click();
    // Keep the template GET pending until the original editor is gone.
    let releaseTemplate;
    const templateRequest = new Promise((resolve) => (releaseTemplate = resolve));
    const templateURL = "**/api/v1/notes/notes/" + order.id;
    await ctx.route(templateURL, async (route) => {
      await templateRequest;
      await fake.handle(route);
    });
    await p.getByRole("menuitem", { name: title, exact: true }).click();
    try {
      await p.locator("[data-note-content] [data-editor]").waitFor({ state: "detached" });
    } finally {
      releaseTemplate();
    }
    await p.locator("[data-editor]").fill("Kopie Einkauf");
    await ctx.unroute(templateURL);
    await p.locator("[data-save-state=saved]").waitFor();
    assert.equal(order.text, title);
    const copy = fake.st.notes.find((n) => n.title === "Kopie Einkauf");
    assert.ok(copy && copy.id !== order.id);
    await menu("[data-move]");
    await p.locator("[data-move-select]").selectOption(book);
    await p.getByRole("dialog").locator("button.btn-primary").click();
    await p.getByRole("dialog").waitFor({ state: "hidden" });
    assert.equal(copy.folder, book);
    // Re-open by ID, even when moving removes it from the previous section.
    async function switchTo(id) {
      const current = p.locator("[data-more]:visible");
      if (await current.count()) await menu("[data-switcher-menu]");
      else await p.locator("[data-switcher]:visible").first().click();
      await p
        .getByRole("dialog")
        .locator('[data-switch-note="' + id + '"]')
        .click();
    }
    await switchTo(copy.id);
    const copyEditor = p.locator("[data-editor]:visible");
    if (!(await copyEditor.count()))
      await p.locator("[data-note-view]").getByText("Kopie Einkauf", { exact: true }).click();
    await copyEditor.fill("Kopie Einkauf aktualisiert");
    await p.locator("[data-save-state=saved]").waitFor();
    const downloadPromise = page.waitForEvent("download");
    await menu("[data-download-md]");
    const markdown = await downloadPromise;
    assert.match(markdown.suggestedFilename(), /^Kopie[ _]Einkauf[ _]aktualisiert\.md$/);
    const downloaded = await markdown.createReadStream();
    let contents = "";
    for await (const chunk of downloaded) contents += chunk.toString();
    assert.equal(contents, "Kopie Einkauf aktualisiert");
    await p.evaluate(() => {
      window.print = () => {
        document.documentElement.dataset.notePrint =
          document.querySelector("[data-note-view]")?.innerText ?? "";
      };
    });
    await menu("[data-print]");
    await p.waitForFunction(() =>
      document.documentElement.dataset.notePrint?.includes("Kopie Einkauf aktualisiert"),
    );
    console.log(
      engine,
      mode,
      "Markdown-Datei mit vollständigem Inhalt und Übergabe der Leseansicht an den Druckdialog",
    );
    const previous = copy.rev - 1;
    await menu("[data-versions]");
    await p.locator('[data-version="' + previous + '"]').click();
    assert.equal(await p.locator("[data-version-text]").innerText(), "Kopie Einkauf");
    await p.locator("[data-restore]").click();
    await p.locator("[data-save-state=saved]").waitFor();
    assert.equal(copy.text, "Kopie Einkauf");
    console.log(
      engine,
      mode,
      "Anheften → Seitenwechsler → eigene Vorlage kopieren → Kopie verschieben und frühere Version wiederherstellen",
    );
    async function lock(label) {
      const direct = p.locator("[data-lock]:visible");
      if (await direct.count()) await direct.click();
      else {
        await p.locator("[data-more]").click();
        await p.getByRole("menuitem", { name: label, exact: true }).click();
      }
    }
    await lock("Notiz sperren");
    await p.locator("[data-setup-pin]").fill("5174");
    await p.locator("[data-setup-pin2]").fill("5174");
    await p.locator("[data-setup-next]").click();
    const recovery = await p.locator("[data-recovery-key]").innerText();
    await p.locator("[data-recovery-stored]").check();
    await p.locator("[data-setup-finish]").click();
    await p.getByRole("dialog").waitFor({ state: "hidden" });
    await lock("Jetzt sperren");
    await p.locator("[data-sealed]").waitFor();
    assert.ok(copy.locked && !copy.text.includes("Kopie Einkauf"));
    await p.locator("[data-unlock]").click();
    await p.locator("[data-unlock-pin]").fill("1111");
    await p.locator("[data-unlock-pin]").press("Enter");
    await p.locator("[data-unlock-dialog] .notice-error").waitFor();
    await p.locator("[data-show-recovery]").click();
    await p.locator("[data-unlock-recovery]").fill(recovery);
    await p.locator("[data-unlock-recovery]").press("Enter");
    await p.locator("[data-sealed]").waitFor({ state: "detached" });
    await p.locator("[data-note-view]").getByText("Kopie Einkauf", { exact: true }).waitFor();
    console.log(
      engine,
      mode,
      "PIN einrichten → sperren → falsche PIN abweisen → mit Wiederherstellungsschlüssel öffnen",
    );
    assert.deepEqual(errors, []);
    await ctx.close();
  }
} finally {
  await browser.close();
}

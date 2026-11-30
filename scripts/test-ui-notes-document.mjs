// Device-shaped browser contexts exercise the real TitanOS shell. The physical-device
// acceptance is recorded separately; this script never connects to a NAS.
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { createServer } from "node:http";
import { once } from "node:events";
import { resolve } from "node:path";
import { candidateRoot, serveUI } from "./notes-preview-static.mjs";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
import { notesFake } from "./test-ui-notes-fixture.mjs";
const { chromium, webkit } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const engine = process.env.ENGINE || "webkit",
  candidateURL = process.env.UI_URL || "http://127.0.0.1:5347",
  dir = process.env.SHOT_DIR;
if (dir) mkdirSync(dir, { recursive: true });
const b = await { webkit, chromium }[engine].launch();
const hittable = (locator) =>
  locator.evaluate((el) => {
    const r = el.getBoundingClientRect(),
      v = window.visualViewport;
    const x = r.left + r.width / 2,
      y = r.top + r.height / 2;
    return (
      y >= (v?.offsetTop ?? 0) &&
      y <= (v?.height ?? innerHeight) + (v?.offsetTop ?? 0) &&
      el.contains(document.elementFromPoint(x, y))
    );
  });
async function reducedViewport(page, height) {
  await page.evaluate((height) => {
    const v = window.visualViewport;
    if (height) Object.defineProperty(v, "height", { configurable: true, value: height });
    else delete v.height;
    v.dispatchEvent(new Event("resize"));
  }, height);
}
const legacyPath = process.env.PUBLISHED_UI_DIR;
let root;
const server = legacyPath ? createServer((req, res) => serveUI(root, req, res)) : null;
if (server) {
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
}
const base = server ? "http://127.0.0.1:" + server.address().port : candidateURL;
try {
  for (const mode of (process.env.MODES || "phone,desktop").split(",")) {
    const phone = mode === "phone",
      width = phone ? 390 : 1440,
      errors = [];
    const { ctx, page } = await fixtureFactory(b, errors)("owner", "graphit", width, "de", {
      nativeShell: true,
      isMobile: phone,
      hasTouch: phone,
      viewport: { width, height: phone ? 844 : 900 },
      serviceWorkers: "block",
      reducedMotion: "reduce",
    });
    page.setDefaultTimeout(9000);
    const fake = notesFake(),
      id = "1111222233334444";
    const legacy = {
      kind: "draw",
      key: "plan",
      nodes: [
        { id: "a", symbol: "device", label: "Server", x: 25, y: 40 },
        { id: "b", symbol: "tailnet", label: "Switch", x: 70, y: 50 },
      ],
      edges: [["a", "b"]],
    };
    let text = [
      "# Werkstatt",
      "",
      "Übersicht [[Bauplan]] und #technik.",
      "",
      "| Teil | Anzahl |",
      "| --- | ---: |",
      "| Dose | 2 |",
      "",
      "- [ ] Aufmaß",
      "",
      "```titanos-note",
      JSON.stringify(legacy),
      "```",
      "",
    ].join("\n");
    fake.st.notes.push({
      ...fake.st.notes[0],
      id,
      by: "alex",
      sharedBy: undefined,
      readOnly: false,
      title: "Werkstatt",
      text,
    });
    await ctx.route("**/api/v1/services/state", (r) => r.fulfill({ json: { notes: true, agent: true } }));
    await ctx.route("**/api/v1/notes**", fake.handle);
    const shot = async (label) => {
      if (dir) await page.screenshot({ path: dir + "/" + engine + "-" + mode + "-" + label + ".png" });
    };
    root = legacyPath ? resolve(legacyPath) : candidateRoot;

    let app;
    if (phone) {
      await page.goto(base + "/");
      await page.locator(".tabbar").getByText("Apps", { exact: true }).click();
      await page.locator("[data-phone-apps]").getByText("Notizen", { exact: true }).click();
      await page.locator(".phone-bar").getByText("Notizen", { exact: true }).waitFor();
      app = page;
    } else {
      await page.goto(base + "/notizen");
      app = page.frameLocator("section.win iframe").first();
    }
    const open = () => app.locator('[data-note="Werkstatt"]:visible').click();
    if (legacyPath) {
      await open();
      await app.locator("[data-tool=draw] select").waitFor();
      await app.locator("[data-more]").click();
      await app.getByRole("menuitem", { name: "Markdown-Quelle bearbeiten" }).click();
      const old = app.locator("[data-editor]");
      assert.equal(await old.inputValue(), text);
      text = text.replace("Übersicht", "Übersicht vom Altstand");
      await old.fill(text);
      await app.locator("[data-save]").click();
      await app.locator("[data-save-state=saved]").waitFor();
      assert.equal(fake.st.notes.find((n) => n.id === id).text, text);
      // The released phone tab bar occasionally redelivers its dimensions. Keep
      // baseline diagnostics separate; any candidate page error still fails the test.
      for (const error of errors.splice(0)) {
        console.log(engine, mode, "1.66.0 before upgrade:", error);
        assert.equal(error, "ResizeObserver loop completed with undelivered notifications.");
      }
      root = candidateRoot;
      await page.reload({ waitUntil: "domcontentloaded", timeout: 30000 });
      console.log(engine, mode, "1.66.0: Altbestand bearbeitet, gespeichert, auf Prüfstand gewechselt");
    }
    await open();
    const cell = app.locator("[data-doc-cell]").nth(2),
      draw = app.locator("[data-tool=draw]");
    await cell.waitFor();
    assert.equal(await cell.inputValue(), "Dose");
    await cell.fill("");
    await cell.pressSequentially("Steckdose Nord");
    assert.equal(await cell.inputValue(), "Steckdose Nord");
    const first = app.locator("[data-doc-task]").first();
    await first.fill("Aufmaß prüfen");
    await first.press("Enter");
    const next = app.locator("[data-doc-task]").nth(1);
    await next.fill("Leitung prüfen");
    await app.getByRole("checkbox", { name: "Leitung prüfen", exact: true }).click();
    assert.equal(await draw.locator("[data-finish-drawing]").count(), 0);
    await shot("Dokument");
    for (const key of ["device", "tailnet"]) {
      const glyph = draw.locator("[data-glyph=" + key + "] svg path").first();
      assert.ok(
        await glyph.evaluate((el) => {
          const r = el.getBoundingClientRect();
          return r.width > 8 && r.height > 8 && getComputedStyle(el).fill !== "none";
        }),
        "vector " + key,
      );
    }
    assert.notEqual(
      await draw.locator("[data-glyph=device] path").first().getAttribute("d"),
      await draw.locator("[data-glyph=tailnet] path").first().getAttribute("d"),
    );
    await draw
      .locator(".board")
      .evaluate((el) => el.scrollIntoView({ block: "center", behavior: "instant" }));
    for (const key of ["device", "tailnet"]) {
      const glyph = draw.locator("[data-glyph=" + key + "]");
      assert.ok(
        await glyph.evaluate((el) => {
          const r = el.getBoundingClientRect();
          return !!document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.closest(".board");
        }),
        "preview is not covered",
      );
    }
    if (dir)
      await draw.locator(".board").screenshot({ path: dir + "/" + engine + "-" + mode + "-Piktogramme.png" });
    await draw.locator("button.surface").click();
    await draw.locator("[data-edit-drawing]").click();
    await draw.getByRole("button", { name: "Symbolbibliothek" }).click();
    const palette = app.getByRole("dialog", { name: "Symbolbibliothek" }),
      search = palette.getByRole("searchbox");
    {
      await search.fill("Steckdose");
      const hit = palette.locator("[data-symbol=socket]");
      await hit.waitFor();
      assert.ok(await hittable(hit), "first match hit before scroll");
      assert.ok(await hittable(palette.locator("[data-library-done]")), "Fertig in viewport");
      await shot("Symbolsuche");
      await search.fill("");
      await palette.locator(".tiles").evaluate((el) => (el.scrollTop = el.scrollHeight));
      assert.ok(await hittable(palette.locator("[data-symbol]").last()), "last tile hit in scroller");
      assert.ok(await hittable(palette.locator("[data-library-done]")), "Fertig after scrolling");
    }

    await search.fill("Steckdose");
    await palette.getByRole("button", { name: "Favoriten · Steckdose" }).click();
    await palette.getByRole("button", { name: "Favoriten", exact: true }).click();
    await palette.locator("[data-symbol=socket]").click();
    await draw.locator(".surface").click({ position: { x: 120, y: 150 } });
    const node = draw.getByRole("button", { name: "Steckdose", exact: true });
    await draw.getByRole("button", { name: "Verbinden", exact: true }).click();
    await draw.getByRole("button", { name: "Server", exact: true }).click();
    assert.equal(await draw.locator("svg line").count(), 2);
    const snap = draw.getByRole("button", { name: "Rasterfang" });
    await snap.click();
    assert.equal(await snap.getAttribute("aria-pressed"), "true");
    await node.scrollIntoViewIfNeeded();
    const box = await node.boundingBox();
    const line = draw.locator("svg line").last(),
      beforeX = await line.getAttribute("x1");
    const x = box.x + box.width / 2,
      y = box.y + box.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + 18, y - 12, { steps: 5 });
    await page.mouse.up();
    assert.notEqual(await line.getAttribute("x1"), beforeX, "connector follows the dragged socket");
    const connectorX = Number(await line.getAttribute("x1"));
    const symbolX = await node.evaluate((el) => parseFloat(el.style.left));
    assert.ok(Math.abs(connectorX - symbolX) < 0.001, "connector meets the moved symbol");
    assert.equal(symbolX % 5, 0, "drag snaps to the grid");
    await node.focus();
    await node.press("ArrowRight");
    await draw.getByRole("button", { name: "Symbolbibliothek" }).click();
    for (const category of ["Favoriten", "Zuletzt verwendet"]) {
      await palette.getByRole("button", { name: category, exact: true }).click();
      assert.equal(await palette.locator("[data-symbol]").count(), 1);
      assert.equal(await palette.locator("[data-symbol]").getAttribute("data-symbol"), "socket");
    }
    await palette.locator("[data-library-done]").click();
    await draw.getByRole("slider", { name: "Drehen" }).fill("45");
    await draw.getByRole("slider", { name: "Größe" }).fill("1.2");
    await draw.locator("[data-finish-drawing]").click();
    await draw
      .locator(".board")
      .evaluate((el) => el.scrollIntoView({ block: "center", behavior: "instant" }));
    if (dir)
      await draw
        .locator(".board")
        .screenshot({ path: dir + "/" + engine + "-" + mode + "-Steckdose-verbunden.png" });
    assert.equal(await draw.getByRole("slider").count(), 0);
    await app.locator(".doc-space").last().click();
    await app.locator("[data-block-writing]").fill("Montage am Freitag.");
    assert.equal(fake.st.notes.find((n) => n.id === id).text, text, "manual changes stay in the draft");
    await app.locator("[data-save]").click();
    await app.locator("[data-save-state=saved]").waitFor();
    let saved = fake.st.notes.find((n) => n.id === id).text;
    for (const keep of [
      "Steckdose Nord | 2",
      "---:",
      "- [x] Leitung prüfen",
      "[[Bauplan]]",
      "Montage am Freitag.",
      '"rotation":45',
      '"scale":1.2',
    ])
      assert.ok(saved.includes(keep), keep);
    const savedDraw = JSON.parse(saved.split("```titanos-note\n")[1].split("\n```")[0]);
    assert.equal(savedDraw.nodes.length, 3);
    assert.deepEqual(savedDraw.edges[0], legacy.edges[0]);
    assert.equal(savedDraw.edges.length, 2);
    await page.reload({ waitUntil: "domcontentloaded", timeout: 30000 });
    await open();
    assert.equal(await cell.inputValue(), "Steckdose Nord");
    assert.equal(await app.getByRole("checkbox", { name: "Leitung prüfen", exact: true }).isChecked(), true);
    assert.equal(await draw.locator(".node.preview").count(), 3);
    await app.getByText("Montage am Freitag.").waitFor();
    console.log(
      engine,
      mode,
      "Zelle → Checkliste → Zeichnung/Bibliothek/Verbindung/Transformation → Text → Speichern/Wiederöffnen",
    );
    const tableMenu = app.getByRole("button", { name: "Tabellenaktionen" });
    await cell.focus();
    await tableMenu.click();
    await app.getByRole("menuitem", { name: "Zeile darunter einfügen" }).click();
    assert.equal(await app.locator("[data-doc-cell]").count(), 6);
    await app.locator("[data-doc-cell]").last().focus();
    await tableMenu.click();
    await app.getByRole("menuitem", { name: "Spalte rechts einfügen" }).click();
    assert.equal(await app.locator("[data-doc-cell]").count(), 9);
    await app.locator("[data-doc-cell]").last().focus();
    await tableMenu.click();
    await app.getByRole("menuitem", { name: "Spalte entfernen" }).click();
    assert.equal(await app.locator("[data-doc-cell]").count(), 6);
    await app.locator("[data-doc-cell]").last().focus();
    await tableMenu.click();
    await app.getByRole("menuitem", { name: "Zeile entfernen" }).click();
    assert.equal(await app.locator("[data-doc-cell]").count(), 4);

    if (phone) {
      for (const [w, h] of [
        [390, 844],
        [844, 390],
      ]) {
        await page.setViewportSize({ width: w, height: h });
        for (const writing of [false, true]) {
          const usable = writing ? (w === 390 ? 465 : 225) : h;
          await reducedViewport(page, writing ? usable : 0);
          if (writing) await first.focus();
          for (const [name, trigger] of [
            ["app", page.locator(".phone-bar [aria-haspopup=menu]")],
            ["editor", app.locator("[data-more]")],
          ]) {
            await trigger.waitFor({ state: "visible" });
            assert.ok(await hittable(trigger), name + " trigger exceeds visible area");
            await trigger.click();
            const dialog = page.locator("dialog[open]").last(),
              menu = dialog.getByRole("menu");
            await menu.waitFor();
            const action = menu.locator("button:not(:disabled)").first();
            await action.scrollIntoViewIfNeeded();
            assert.ok(await hittable(action));
            assert.equal(
              await action.evaluate((el) => {
                const r = el.getBoundingClientRect();
                return (
                  document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.closest("button") === el
                );
              }),
              true,
            );
            const last = menu.locator("button:not(:disabled)").last();
            await last.scrollIntoViewIfNeeded();
            const box = await last.boundingBox();
            assert.ok(
              box.y >= 0 && box.y + box.height <= usable + 1,
              name + " last action outside visual viewport",
            );
            assert.ok(await hittable(last));
            await menu.focus();
            assert.equal(await menu.evaluate((el) => getComputedStyle(el).outlineStyle), "none");
            await page.keyboard.press("Home");
            await shot(name + "-" + w + (writing ? "-Eingabe" : ""));
            await page.keyboard.press("Escape");
            await dialog.waitFor({ state: "hidden" });
          }
          await reducedViewport(page, 0);
        }
      }
    }
    if (phone) {
      await page.setViewportSize({ width: 390, height: 844 });
      await draw.locator("button.surface").click();
      await draw.locator("[data-edit-drawing]").click();
      await draw.getByRole("button", { name: "Symbolbibliothek" }).click();
      await reducedViewport(page, 465);
      await search.fill("Steckdose");
      assert.ok(await hittable(palette.locator("[data-symbol=socket]")));
      assert.ok(await hittable(palette.locator("[data-library-done]")));
      await shot("Symbolsuche-kleiner-Sichtbereich");
      await search.fill("");
      await palette.locator(".tiles").evaluate((el) => (el.scrollTop = el.scrollHeight));
      assert.ok(await hittable(palette.locator("[data-symbol]").last()));
      assert.ok(await hittable(palette.locator("[data-library-done]")));
      await reducedViewport(page, 0);
      await palette.locator("[data-library-done]").click();
    }

    if (!phone) {
      await draw.locator("button.surface").click();
      await draw.locator("[data-edit-drawing]").click();
    }
    await draw.getByRole("button", { name: "Steckdose", exact: true }).click();
    const label = draw.getByRole("textbox", { name: "Beschriftung" });
    await label.fill("Steckdose Nordwand");
    await label.press("Tab");
    await draw.getByRole("button", { name: "Steckdose Nordwand" }).waitFor();
    await draw.getByRole("button", { name: "Symbol entfernen" }).click();
    assert.equal(await draw.locator(".node").count(), 2);
    assert.equal(await draw.locator("svg line").count(), 1);
    await draw.locator("[data-finish-drawing]").click();
    console.log(
      engine,
      mode,
      "Rasterfang, Favoriten, Verlauf, Beschriftung und Entfernen mit zugehöriger Verbindung geprüft",
    );
    assert.deepEqual(errors, []);
    await ctx.close();
  }
} finally {
  await b.close();
  server?.close();
}

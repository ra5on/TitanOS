// Run true canvas selections through the installed editors' normal UI up to
// the Kyce handoff dialog. The desktop and touch paths open anonymous files
// served by the Go HTTP test. (1.92: the old Agent's context hand-over and its
// stored jobs are gone; opening the account's Kyce instance is not exercised.)
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdir } from "node:fs/promises";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const examples = {
  "t-word": {
    name: "T-Word",
    ext: "docx",
    refs: [{ paragraph: 2 }, { paragraph: 3 }],
  },
  "t-exel": {
    name: "T-Exel",
    ext: "xlsx",
    refs: [{ sheet: "Planung", range: "B2:D7" }],
  },
  "t-pdf": {
    name: "T-PDF",
    ext: "pdf",
    refs: [{ page: 2 }, { page: 3 }],
  },
  "t-deck": {
    name: "T-Deck",
    ext: "pptx",
    refs: [{ slide: 2 }],
  },
};

const touchExamples = {
  "t-word": {
    refs: [{ paragraph: 3 }],
    labels: ["Absatz 3"],
  },
  "t-exel": {
    refs: [{ sheet: "Planung", range: "B2" }],
    labels: ["Planung · B2"],
  },
  "t-pdf": {
    refs: [{ page: 1 }, { page: 3 }],
    labels: ["Seite 1", "Seite 3"],
  },
  "t-deck": {
    refs: [{ slide: 2 }],
    labels: ["Folie 2"],
  },
};

async function frames(canvas) {
  // eframe queues input until a paint. Keep taps and screenshots on separate frames.
  await canvas.evaluate(async () => {
    for (let i = 0; i < 4; i++) await new Promise(requestAnimationFrame);
  });
}
async function chooseInsideEditor(id, page, canvas) {
  const box = await canvas.boundingBox();
  assert.ok(
    box && box.width > 1000 && box.height >= 590,
    "Open the regular 1440px desktop workspace",
  );
  const click = (x, y, modifiers = []) =>
    canvas.click({ position: { x, y }, modifiers });
  if (id === "t-word") {
    // Navigate by paragraphs so WebKit and Chromium may lay out the page differently.
    await click(box.width / 2, 310);
    for (const key of [
      "Control+Home",
      "Control+ArrowDown",
      "Control+Shift+ArrowDown",
      "Control+Shift+ArrowDown",
    ]) {
      await page.keyboard.press(key);
      await frames(canvas);
    }
  } else if (id === "t-exel") {
    await click(103, 239); // B2
    await frames(canvas);
    await click(209, 319, ["Shift"]); // D7
  } else if (id === "t-pdf") {
    await click(100, 400); // Seiten organisieren
    await frames(canvas);
    await click(673, 242);
    await frames(canvas);
    await click(860, 242, ["Control"]);
  } else {
    await click(106, 352); // Second slide in the filmstrip.
  }
  await frames(canvas);
}

async function chooseTouchSelection(id, canvas) {
  const tap = (x, y) => canvas.tap({ position: { x, y } });
  if (id === "t-word") {
    // Two taps select a word in the third paragraph of the saved fixture.
    await tap(159, 337);
    await tap(159, 337);
  } else if (id === "t-exel") {
    await tap(105, 240); // B2
  } else if (id === "t-pdf") {
    // Organize Pages → selection menu → odd pages of the three-page fixture.
    // Navigating to a thumbnail alone does not select it.
    await tap(160, 71); // workspace menu
    await frames(canvas);
    await tap(160, 125); // All tools
    await frames(canvas);
    await tap(100, 400); // Organize Pages
    await frames(canvas);
    await tap(364, 235); // Pages selected
    await frames(canvas);
    await tap(275, 378); // Odd pages
  } else {
    await tap(115, 349); // second slide in the filmstrip
  }
  await frames(canvas);
}

async function screenshot(locator, engine, id, name) {
  if (!process.env.UI_OUTPUT) return;
  await mkdir(process.env.UI_OUTPUT, { recursive: true });
  await locator.screenshot({
    path: join(process.env.UI_OUTPUT, engine + "-" + id + "-" + name + ".png"),
  });
}

export async function verifyNativeSelection({
  id,
  page,
  editor,
  show,
  dlg,
  apply,
  engine,
  expectManual = process.env.UI_OFFICE_EXPECT_MANUAL === "1",
  touch = false,
}) {
  const example = examples[id];
  const canvas = editor.locator("canvas").first();
  await show.click({ trial: true, timeout: 60000 });
  await canvas.waitFor({ state: "visible" });
  await frames(canvas);
  if (touch) await chooseTouchSelection(id, canvas);
  else await chooseInsideEditor(id, page, canvas);
  const sizes = await canvas.evaluate(() => window.officeViewport);
  if (sizes) {
    console.log(engine, id, "editor viewport from startup to selection", sizes);
    assert.equal(
      sizes.length,
      1,
      "The host toolbar must not resize the editor while opening the file",
    );
  }
  await screenshot(canvas, engine, id, "im-editor");
  if (touch) await show.tap();
  else await show.click();
  let expected = touch ? touchExamples[id].refs : example.refs;
  if (expectManual) {
    // This is a deliberate compatibility assertion for the old public WASM.
    await dlg.getByText("Bereich manuell wählen", { exact: true }).waitFor();
    if (id === "t-exel") {
      await dlg.getByLabel("Tabellenblatt").fill("Planung");
      await dlg.getByLabel("Zellbereich").fill("B2:D7");
    } else {
      const label = { "t-word": "Absatz", "t-pdf": "Seite", "t-deck": "Folie" }[
        id
      ];
      await dlg.getByLabel(label, { exact: true }).fill("2");
      if (id === "t-deck")
        await dlg.getByLabel("Absatz", { exact: true }).fill("1");
    }
    expected =
      id === "t-deck" ? [{ slide: 2, paragraph: 1 }] : example.refs.slice(0, 1);
  } else {
    await dlg.getByText("Im Editor ausgewählt", { exact: true }).waitFor();
    assert.equal(await dlg.locator("li").count(), expected.length);
    if (touch) {
      for (const label of touchExamples[id].labels)
        await dlg.getByText(label, { exact: true }).waitFor();
    }
  }
  await screenshot(
    dlg,
    engine,
    id,
    expectManual ? "manuelle-uebergabe" : "markierung-uebernommen",
  );
  assert.equal(await apply.isDisabled(), false, "the handoff is ready");
  console.log(
    engine,
    id,
    expectManual
      ? "manual compatibility assertion"
      : "native selection shown",
    JSON.stringify(expected),
  );
}

async function runLive() {
  const origin = process.env.UI_URL,
    root = process.env.UI_OFFICE_ROOT;
  assert.ok(
    process.env.UI_STORAGE_STATE && root === "share/Docs",
    "Run this through TestOfficeEditorSelectionLive",
  );
  assert.equal(new URL(origin).hostname, "127.0.0.1");
  const engine = process.env.UI_ENGINE || "chromium";
  const driver = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
  const expectManual = process.env.UI_OFFICE_EXPECT_MANUAL === "1";
  const touch = process.env.UI_OFFICE_TOUCH === "1";
  if (touch) {
    assert.ok(!expectManual, "The touch case reads a native editor selection");
  }
  const browser = await driver[engine].launch({
    executablePath: process.env.BROWSER_EXECUTABLE,
    args:
      engine === "chromium"
        ? ["--enable-unsafe-swiftshader", "--use-angle=swiftshader"]
        : [],
  });
  try {
    for (const [id, example] of Object.entries(examples)) {
      if (process.env.UI_OFFICE_APP && process.env.UI_OFFICE_APP !== id)
        continue;
      const ctx = await browser.newContext({
        baseURL: origin,
        ...(touch
          ? { ...driver.devices["iPhone 13"], deviceScaleFactor: 1 }
          : { viewport: { width: 1440, height: 900 } }),
        locale: "de-DE",
        storageState: process.env.UI_STORAGE_STATE,
        serviceWorkers: "block",
        reducedMotion: "reduce",
      });
      try {
        await ctx.addInitScript(() => {
          if (location.pathname.startsWith("/webapps/")) {
            window.officeViewport = [];
            const record = () => {
              const size = [innerWidth, innerHeight];
              if (
                size.every((n) => n > 0) &&
                size.join() !== window.officeViewport.at(-1)?.join()
              )
                window.officeViewport.push(size);
            };
            record();
            window.addEventListener("resize", record);
            return;
          }
          localStorage.setItem("titanos.locale", "de");
        });
        if (process.env.UI_OFFICE_TRACE === "1") {
          await ctx.addInitScript(() => {
            window.addEventListener("message", ({ data }) => {
              if (
                data?.type === "webapp-agent-selection-request" ||
                data?.type === "webapp-agent-selection"
              ) {
                console.info(
                  "office-selection",
                  Date.now(),
                  data.type,
                  data.requestId,
                  data.status,
                  JSON.stringify(data.items),
                );
              }
            });
          });
        }
        const page = await ctx.newPage(),
          errors = [];
        page.on("pageerror", (e) => {
          console.error(engine, id, "pageerror", e.stack || e.message);
          errors.push(e.message);
        });
        page.on("console", (m) => {
          if (
            process.env.UI_OFFICE_TRACE === "1" &&
            m.text().startsWith("office-selection")
          )
            console.log(engine, id, m.text());
          if (
            m.type() === "error" &&
            (m.location().url.includes("/webapps/") ||
              /wasm|panicked/i.test(m.text()))
          )
            console.error(engine, id, m.location().url, m.text());
        });
        page.setDefaultTimeout(25000);
        const doc = "Bereiche." + example.ext;
        const params = new URLSearchParams({ root, path: doc });
        const download = async () => {
          const resp = await ctx.request.get(
            "/api/v1/files/download?" + params,
          );
          assert.ok(resp.ok());
          const version = resp.headers()["x-titanos-file-version"];
          assert.match(version, /^[a-f0-9]{64}$/);
          return {
            version,
            sha256: createHash("sha256")
              .update(await resp.body())
              .digest("hex"),
          };
        };
        const before = await download();
        let files = page;
        if (touch) {
          await page.goto("/files?" + new URLSearchParams({ root }));
        } else {
          await page.goto("/");
          const notice = page.getByRole("dialog", {
            name: "Haftungsausschluss",
          });
          const offer = page
            .locator("dialog[open]")
            .filter({ hasText: "Office-Programme direkt im Browser" });
          await page.locator(".topbar").waitFor();
          if (await offer.isVisible())
            await offer
              .getByRole("button", { name: "Nicht mehr fragen" })
              .click();
          if (await notice.isVisible()) {
            await notice.getByRole("checkbox").check();
            await notice.getByRole("button", { name: "Weiter" }).click();
          }
          await page
            .locator(".ico")
            .filter({ hasText: "Dateien" })
            .first()
            .dblclick();
          files = page.frameLocator('iframe[data-app="app:files"]');
        }
        const row = files.locator('[data-file-name="' + doc + '"]:visible');
        if (touch) await row.locator("button.more").tap();
        else await row.click({ button: "right" });
        await files.getByRole("menuitem", { name: "Öffnen mit" }).click();
        await files
          .getByRole("menuitem", { name: new RegExp("^" + example.name) })
          .click();
        const dlg = page.getByRole("dialog", { name: "Mit Kyce bearbeiten" });
        const editor = page.frameLocator('iframe[data-webapp="' + id + '"]');
        const canvas = editor.locator("canvas").first();
        await canvas.waitFor({ state: "visible" });
        const desktopDocument = await page.evaluate(
          () => performance.timeOrigin,
        );
        const editorDocument = await canvas.evaluate(
          (el) => el.ownerDocument.defaultView.performance.timeOrigin,
        );
        await verifyNativeSelection({
          id,
          page,
          editor,
          show: page.locator(".agent-strip button:visible"),
          dlg,
          apply: dlg.getByRole("button", { name: "Auswahl in Kyce öffnen" }),
          engine,
          expectManual,
          touch,
        });
        if (!touch) {
          assert.equal(
            await page.evaluate(() => performance.timeOrigin),
            desktopDocument,
            "the handoff dialog replaced the desktop document",
          );
          assert.equal(
            await canvas.evaluate(
              (el) => el.ownerDocument.defaultView.performance.timeOrigin,
            ),
            editorDocument,
            "the handoff dialog replaced the live editor",
          );
        }
        assert.deepEqual(await download(), before, "Original file changed");
        assert.deepEqual(errors, []);
        console.log(
          engine,
          id,
          expectManual ? "1.7 manual fallback" : "native editor selection",
          "→ handoff ready, original verified",
        );
      } catch (err) {
        const current = ctx.pages()[0];
        if (current && process.env.UI_OUTPUT)
          await screenshot(current, engine, id, "fehlgeschlagen").catch(
            () => {},
          );
        throw err;
      } finally {
        await ctx.close();
      }
    }
  } finally {
    await browser.close();
  }
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  await runLive();

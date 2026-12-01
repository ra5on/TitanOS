// Run against scripts/notes-device-preview.mjs with synthetic data. Requires Poppler.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const browser = await chromium.launch();
try {
  const page = await browser.newPage({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    locale: "de-DE",
  });
  await page.goto((process.env.PREVIEW || "http://127.0.0.1:5349") + "/notizen");
  await page.locator('[data-note="Werkstatt"]:visible').first().click();
  await page.locator("[data-doc-cell]").first().waitFor();
  await page.evaluate(() => {
    window.print = () => {
      document.documentElement.dataset.printRequested = "1";
    };
  });
  await page.locator("[data-more]").click();
  await page.locator("[data-print]").click();
  await page.waitForFunction(() => document.documentElement.dataset.printRequested === "1");
  const pdf = await page.pdf({ format: "A4", printBackground: true });
  const extracted = execFileSync("pdftotext", ["-layout", "-", "-"], { input: pdf, encoding: "utf8" });
  const pages = (pdf) =>
    Number(/Pages:\s+(\d+)/.exec(execFileSync("pdfinfo", ["-"], { input: pdf, encoding: "utf8" }))[1]);
  const shortPages = pages(pdf);
  console.log("Werkstattnotiz:", shortPages, "Seite(n) im PDF");
  for (const word of ["Werkstatt", "Dose", "Aufmaß", "Server", "Switch"])
    assert.ok(extracted.includes(word), word);
  assert.ok(!extracted.includes("Weitere Aktionen"));
  await page.locator(".ncontent>.back:visible").click();
  await page.locator("[data-new-note]:visible").first().click();
  const lines = Array.from(
    { length: 80 },
    (_, i) => "Messpunkt " + String(i + 1).padStart(3, "0") + " mit Ergebnis",
  );
  await page.locator("[data-editor]").fill("# Druckprotokoll\n\n" + lines.join("\n\n"));
  await page.locator("[data-more]").click();
  await page.locator("[data-print]").click();
  const long = await page.pdf({ format: "A4", printBackground: true });
  const content = execFileSync("pdftotext", ["-layout", "-", "-"], { input: long, encoding: "utf8" });
  console.log(
    "Langnotiz:",
    pages(long),
    "Druckseiten,",
    lines.filter((l) => content.includes(l)).length,
    "von 80 Messpunkten im PDF",
  );
  assert.equal(shortPages, 1);
  for (const l of lines) assert.ok(content.includes(l), l);
  assert.ok(
    content
      .split("\f")
      .slice(0, -1)
      .every((p) => p.trim().length),
  );
  console.log(
    "Kurznotiz auf einer Seite und alle 80 Absätze mit Überschrift auf fortlaufenden Seiten ohne Leerseite.",
  );
} finally {
  await browser.close();
}

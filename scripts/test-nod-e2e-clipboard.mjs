// 2.02: copy and paste in Nod on every way (owner 10.12.2026: "Ich kann in
// Nod nicht kopieren und nicht einfügen"), with the real Nod 0.10.13 of
// scripts/test-nod-e2e.sh. Chromium has clipboard-read/clipboard-write.
// Nod's onboarding has no chat without a model; its "Report bug" dialog
// has the same composer (composer-editor.ts: Nod's own paste handler with
// text and pasted files), so the checks use that one:
//   direct (window and /nod by name, desktop and phone 390 px):
//     paste text (Ctrl+V) and a picture into Nod, copy with Ctrl+C,
//     and Nod's copy buttons (copyContent of src/web/lib/clipboard.ts:
//     navigator.clipboard.write with text/plain and text/html, run by a
//     click in Nod's page).
//   remote view (by IP address on desktop and phone, by name with
//     ?view=remote): paste with Ctrl+V on the picture (desktop) or with
//     the paste button of the remote view (phone), then the text in Nod
//     is copied in Nod (Ctrl+A, Ctrl+C) and must arrive on this device's
//     clipboard; the NAS side is read with xclip in the viewer container.
// The places in the remote picture come from Nod's own page opened with
// the desktop key at the same size (Nod lays out the same).
import { execFile } from "node:child_process";
import { promisify } from "node:util";

const run = promisify(execFile);

export async function clipboardChecks({ browser, info, out, report, failures, session, remoteShown, nodFrame }) {
  const results = [];
  const log = (name, ok, detail) => {
    const line = `${ok ? "ok  " : "FAIL"} clip ${name}: ${detail}`;
    console.log(line);
    results.push({ name, ok, detail });
    if (!ok) failures.push(`clip ${name}: ${detail}`);
  };

  // The NAS side: the CLIPBOARD selection in the newest viewer container.
  async function nasClipboard() {
    try {
      const { stdout: names } = await run("docker", ["ps", "--format", "{{.Names}}", "--filter", "name=^titanos-viewer-"]);
      const name = names.split("\n").filter(Boolean)[0];
      if (!name) return "(no viewer)";
      const { stdout } = await run("docker", ["exec", "-e", "DISPLAY=:99", name, "/usr/bin/xclip", "-selection", "clipboard", "-o"], { timeout: 5000 });
      return stdout;
    } catch (e) {
      return `(xclip: ${String(e.stderr || e.message).trim().split("\n")[0]})`;
    }
  }

  async function setClip(page, text) {
    await page.bringToFront();
    await page.evaluate((t) => navigator.clipboard.writeText(t), text);
  }
  async function getClip(page) {
    return page.evaluate(() => navigator.clipboard.readText()).catch((e) => `(read: ${e.message})`);
  }
  async function waitClip(page, want, ms = 5000) {
    const deadline = Date.now() + ms;
    let got = "";
    while (Date.now() < deadline) {
      got = await getClip(page);
      if (got.includes(want)) return got;
      await page.waitForTimeout(200);
    }
    return got;
  }

  // Opens Nod's "Report bug" dialog in a frame and returns its editor.
  // Past Nod's welcome ("Get started"): the step with "Report bug".
  async function pastWelcome(frame) {
    const start = frame.getByRole("button", { name: "Get started" });
    if (await start.count()) await start.first().click();
    await frame.locator("#feedback-launcher").waitFor({ timeout: 15000 });
  }
  async function feedbackEditor(frame) {
    await pastWelcome(frame);
    await frame.locator("#feedback-launcher").click();
    const editor = frame.locator('.dialog-portal [contenteditable="true"]').first();
    await editor.waitFor({ timeout: 15000 });
    return editor;
  }

  // ---- Direct: Nod's page in a frame of TitanOS ----
  async function direct(name, phone, open) {
    const { ctx, page } = await session(info.ui, phone);
    await ctx.grantPermissions(["clipboard-read", "clipboard-write"]);
    try {
      await open(page);
      const got = await nodFrame(page);
      if (!got) throw new Error("no Nod page");
      const frame = got.frame;
      const editor = await feedbackEditor(frame);

      // Paste text with Ctrl+V.
      const text = `Einfügen-${name}-${Date.now()}`;
      await setClip(page, text);
      await editor.click();
      await page.keyboard.press("Control+V");
      await page.waitForTimeout(500);
      const inNod = await editor.innerText();
      log(`${name} paste Ctrl+V`, inNod.includes(text), JSON.stringify(inNod.slice(0, 80)));

      // Copy with Ctrl+C (select what is in the editor).
      await editor.click();
      await page.keyboard.press("Control+A");
      await page.keyboard.press("Control+C");
      const copied = await waitClip(page, text, 3000);
      log(`${name} copy Ctrl+C`, copied.includes(text), JSON.stringify(copied.slice(0, 80)));

      // Paste a picture: Nod takes pasted files as attachments.
      const before = await frame.locator(".dialog-portal img, .dialog-portal [data-attachment], .dialog-portal li").count();
      await page.evaluate(async () => {
        const c = document.createElement("canvas");
        c.width = c.height = 8;
        const g = c.getContext("2d");
        g.fillStyle = "#c03";
        g.fillRect(0, 0, 8, 8);
        const blob = await new Promise((r) => c.toBlob(r, "image/png"));
        await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
      });
      await editor.click();
      await page.keyboard.press("Control+V");
      await page.waitForTimeout(1500);
      const after = await frame.locator(".dialog-portal img, .dialog-portal [data-attachment], .dialog-portal li").count();
      const names = await frame.locator(".dialog-portal").innerText();
      log(`${name} paste picture`, after > before || /image|\.png/i.test(names), `attachments ${before} -> ${after}`);

      // Nod's copy buttons: copyContent() after a click in Nod's page.
      const marker = `Knopf-${name}-${Date.now()}`;
      await frame.evaluate((m) => {
        const b = document.createElement("button");
        b.id = "titanos-test-copy";
        b.textContent = "copy";
        b.style.cssText = "position:fixed;left:4px;bottom:4px;z-index:2147483647;width:60px;height:30px";
        b.onclick = async () => {
          try {
            await navigator.clipboard.write([
              new ClipboardItem({
                "text/plain": new Blob([m], { type: "text/plain" }),
                "text/html": new Blob([`<p>${m}</p>`], { type: "text/html" }),
              }),
            ]);
            b.dataset.result = "ok";
          } catch (e) {
            b.dataset.result = String(e);
          }
        };
        // Inside the open dialog: Nod makes the rest of the page inert.
        (document.querySelector('.dialog-portal [role="dialog"]') || document.body).appendChild(b);
      }, marker);
      await frame.locator("#titanos-test-copy").click();
      await page.waitForTimeout(500);
      const result = await frame.locator("#titanos-test-copy").getAttribute("data-result");
      const viaButton = await waitClip(page, marker, 3000);
      log(`${name} copy button`, viaButton.includes(marker), `${result}; ${JSON.stringify(viaButton.slice(0, 60))}`);
    } catch (e) {
      log(`${name}`, false, e.message);
    }
    await page.screenshot({ path: `${out}/clip-${name}.png` });
    await ctx.close();
  }

  await direct("desktop-name-window", false, async (page) => {
    await page.evaluate(() => localStorage.removeItem("titanos.layout"));
    await page.goto(info.ui + "/");
    await page.locator(".ico", { hasText: "Nod" }).first().click();
  });
  await direct("desktop-name-nod-page", false, (page) => page.goto(info.ui + "/nod"));
  await direct("phone-name-nod-page", true, (page) => page.goto(info.ui + "/nod"));

  // ---- Remote view ----
  // Where Nod's "Report bug" button and its editor are at a size.
  async function layout(width, height) {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width, height } });
    const page = await ctx.newPage();
    const origin = new URL(info.nod).origin;
    await page.route("**/*", (route) => {
      const req = route.request();
      if (new URL(req.url()).origin === origin)
        return route.continue({ headers: { ...req.headers(), authorization: `Bearer ${info.desktopKey}` } });
      return route.continue();
    });
    await page.goto(info.nod + "/onboarding");
    const got = await nodFrame(page);
    if (!got) throw new Error("no Nod page for the layout");
    const startBtn = page.getByRole("button", { name: "Get started" });
    const start = (await startBtn.count()) ? await startBtn.first().boundingBox() : null;
    await pastWelcome(page.mainFrame());
    const launcher = await page.locator("#feedback-launcher").boundingBox();
    await page.locator("#feedback-launcher").click();
    const ed = page.locator('.dialog-portal [contenteditable="true"]').first();
    await ed.waitFor({ timeout: 15000 });
    const editor = await ed.boundingBox();
    await ctx.close();
    return { start, launcher, editor };
  }

  async function remote(name, base, phone, url, mac = false) {
    const { ctx, page } = await session(base, phone);
    // A Mac: ⌘ instead of Ctrl (the page reads navigator.platform).
    if (mac) await ctx.addInitScript(() => Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" }));
    const mod = mac ? "Meta" : "Control";
    await ctx.grantPermissions(["clipboard-read", "clipboard-write"]);
    try {
      if (typeof url === "function") await url(page);
      else await page.goto(url);
      if (!(await remoteShown(page))) throw new Error("remote view stays blank");
      await page.waitForTimeout(2500);
      // The browser on the NAS is shared by all ways of this account: close
      // what an earlier way left open (Nod's dialog, a menu).
      await page.locator(".remote canvas").focus();
      await page.keyboard.press("Escape");
      await page.waitForTimeout(300);
      await page.keyboard.press("Escape");
      await page.waitForTimeout(800);
      const box = await page.locator(".remote canvas").boundingBox();
      const at = await layout(Math.round(box.width), Math.round(box.height));
      const center = (b) => ({ x: box.x + b.x + b.width / 2, y: box.y + b.y + b.height / 2 });
      const tap = async (p) => {
        await page.mouse.click(p.x, p.y);
        await page.waitForTimeout(300);
      };
      // Past the welcome as in the layout: "Get started", then "Report bug".
      if (at.start) {
        await tap(center(at.start));
        await page.waitForTimeout(2000);
      }
      await tap(center(at.launcher));
      await page.waitForTimeout(1500);
      await tap(center(at.editor));
      // To the end of what an earlier way left in Nod's draft.
      await page.locator(".remote canvas").focus();
      await page.keyboard.press("Control+End");
      await page.waitForTimeout(300);

      const text = `Fern-${name}-${Date.now()}`;
      if (mac) {
        // ⌘ + V cannot be played on Linux (the browser here pastes only on
        // Ctrl + V): on a "Mac" the text is typed, ⌘ + A/C copy it below.
        await page.locator(".remote canvas").focus();
        await page.keyboard.type(text);
      } else {
        await setClip(page, text);
        if (phone) {
          // The phone has no Ctrl+V: the paste button of the remote view
          // (2.02), else the keyboard field with the browser's paste.
          const button = page.getByRole("button", { name: /^(Einfügen|Paste)$/ });
          if (await button.count()) await button.first().click();
          else {
            await page.evaluate(() => document.querySelector(".remote input.ime")?.focus());
            await page.keyboard.press("Control+V");
          }
        } else {
          await page.locator(".remote canvas").focus();
          await page.keyboard.press(`${mod}+V`);
        }
      }
      await page.waitForTimeout(1500);
      const nas = await nasClipboard();
      if (!mac) log(`${name} paste reaches the NAS clipboard`, nas.includes(text), JSON.stringify(nas.slice(0, 80)));

      // Typed after the pasted text: what Nod's editor holds now is copied
      // in Nod (the NAS clipboard then differs from what was pasted) and
      // must arrive on this device.
      await setClip(page, "leer");
      await page.locator(".remote canvas").focus();
      await page.keyboard.press("Control+End");
      await page.keyboard.type("-ok");
      await page.waitForTimeout(300);
      await page.keyboard.press(`${mod}+A`);
      await page.keyboard.press(`${mod}+C`);
      await page.waitForTimeout(800);
      const nasAfter = await nasClipboard();
      log(`${name} ${mac ? "⌘ + A, ⌘ + C copy in Nod" : "paste lands in Nod"}`, nasAfter.includes(text + "-ok"), `copied in Nod on the NAS: ${JSON.stringify(nasAfter.slice(0, 80))}`);
      const mine = await waitClip(page, text + "-ok", 4000);
      log(`${name} copy reaches this device`, mine.includes(text + "-ok"), JSON.stringify(mine.slice(0, 80)));

      // A right click opens the menu of the browser on the NAS ("Paste"):
      // this device's clipboard must be there by then.
      if (!phone && !mac) {
        const menuText = `Menue-${name}-${Date.now()}`;
        await setClip(page, menuText);
        const p = center(at.editor);
        await page.mouse.click(p.x, p.y, { button: "right" });
        await page.waitForTimeout(1200);
        const nasMenu = await nasClipboard();
        log(`${name} right click brings the clipboard`, nasMenu.includes(menuText), JSON.stringify(nasMenu.slice(0, 80)));
        await page.keyboard.press("Escape");
      }
    } catch (e) {
      log(name, false, e.message);
    }
    await page.screenshot({ path: `${out}/clip-${name}.png` });
    await ctx.close();
  }

  if (info.viewer) {
    await remote("desktop-ip-window", info.ip, false, async (page) => {
      await page.evaluate(() => localStorage.removeItem("titanos.layout"));
      await page.goto(info.ip + "/");
      await page.locator(".ico", { hasText: "Nod" }).first().click();
    });
    await remote("desktop-ip-nod-page", info.ip, false, info.ip + "/nod");
    await remote("phone-ip-nod-page", info.ip, true, info.ip + "/nod");
    await remote("desktop-name-nod-remote", info.ui, false, info.ui + "/nod?view=remote");
    await remote("mac-ip-nod-page", info.ip, false, info.ip + "/nod", true);
  }
  report.push({ name: "clipboard", results });
}

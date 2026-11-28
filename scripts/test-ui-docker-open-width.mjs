// 1.41 (§127-4): an app with an "App öffnen" button (Bambu Studio, Selkies)
// must not make the container list scroll sideways at any window width.
import assert from "node:assert/strict";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const pw = await import(process.env.PLAYWRIGHT_MODULE);
const browser = await pw.chromium.launch();
const errors = [];
const OUT = process.env.UI_OUTPUT;
const { page, data } = await fixtureFactory(browser, errors)(
  "owner",
  "graphit",
  1440,
  "de",
  {
    nativeShell: true,
    viewport: { width: 1440, height: 950 },
    serviceWorkers: "block",
    reducedMotion: "reduce",
  },
);
const mk = (app, svc, image, webui, ports) => ({
  id: app + svc,
  name: app + "-" + svc + "-1",
  image,
  state: "running",
  since: new Date().toISOString(),
  ports,
  app,
  service: svc,
  managed: true,
  cpuPercent: 1.2,
  memoryBytes: 900e6,
  cpuHistory: [],
  webui,
  publicUrl: "",
  icon: "",
  updateAvailable: false,
});
data.dockerApps = ["bambu-lab", "searxng", "home-assistant"];
data.dockerContainers = [
  mk(
    "bambu-lab",
    "bambustudio",
    "lscr.io/linuxserver/bambustudio:latest",
    "https://[host]:3003",
    [
      { host: 3002, container: 3000, protocol: "tcp" },
      { host: 3003, container: 3001, protocol: "tcp" },
    ],
  ),
  mk("searxng", "searxng", "searxng/searxng:latest", "8580", [
    { host: 8580, container: 8080, protocol: "tcp" },
  ]),
  mk(
    "home-assistant",
    "homeassistant",
    "ghcr.io/home-assistant/home-assistant:stable",
    "8123",
    [],
  ),
];
await page.goto(new URL(process.env.UI_URL).origin + "/docker");
const iframe = page.locator('iframe[data-app="app:docker"]').last();
const frame = iframe.contentFrame();
await frame.locator(".app-table, main").first().waitFor({ timeout: 30000 });
await page.waitForTimeout(800);
const win = iframe.locator(
  'xpath=ancestor::*[contains(concat(" ",normalize-space(@class)," ")," win ")][1]',
);
for (const w of [1400, 1100, 900, 700, 520]) {
  if (await win.count())
    await win.evaluate((n, width) => {
      n.style.width = width + "px";
      n.style.maxWidth = width + "px";
    }, w);
  await page.waitForTimeout(250);
  const r = await frame.locator("body").evaluate(() => {
    const d = document.documentElement;
    const wide = [];
    for (const el of document.querySelectorAll("body *")) {
      const s = getComputedStyle(el);
      if (
        el.scrollWidth > el.clientWidth + 1 &&
        /(auto|scroll)/.test(s.overflowX)
      )
        wide.push([
          el.tagName + "." + [...el.classList].join("."),
          el.clientWidth,
          el.scrollWidth,
        ]);
    }
    const tw = document.querySelector(".table-wrap");
    const right = tw.getBoundingClientRect().right;
    const out = [];
    for (const el of tw.querySelectorAll("*")) {
      const b = el.getBoundingClientRect();
      if (b.width && b.right > right + 0.5)
        out.push(
          el.tagName +
            "." +
            [...el.classList].join(".") +
            " " +
            Math.round(b.right - right) +
            " w" +
            Math.round(b.width),
        );
    }
    return {
      doc: [d.clientWidth, d.scrollWidth],
      wide: wide.slice(0, 8),
      beyond: out.slice(0, 10),
    };
  });
  console.log(w, JSON.stringify(r));
  assert.deepEqual(r.beyond, [], w + ": nothing beyond the list");
  assert.deepEqual(r.wide, [], w + ": no sideways scrolling");
  if (OUT) await page.screenshot({ path: `${OUT}/docker-${w}.png` });
}
assert.deepEqual(errors, []);
console.log("chromium docker open-app width passed");
await browser.close();

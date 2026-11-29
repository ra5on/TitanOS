// 1.46 "Docker" (§127): the apps as grouped rows in the iOS look – tile,
// name, image broken only after "/" or ":", state as symbol and word, short
// figures, "Öffnen", Start/Stop and ⋯ –, the filters with their counts, the
// search, the summary line, and on the app page the switch "Im Tailnet
// veröffentlichen" (hidden without an active Tailscale plugin, off by
// default, switching it on opens the publish dialog). Then every Docker
// page – apps, app page (basic, advanced, compose file), images, volumes,
// networks, clean-up, HTTPS names, App-Center list, install and progress,
// own container – in windows of 1440, 1100 and 800 px and on a 390 px
// phone, dark ("graphit") and light ("hell"): nothing scrolls sideways (the
// page or a box inside it), nothing sticks out at the right, no text is
// cut, no word breaks mid-word. Local web UI only, isolated API fixtures;
// nothing reaches a NAS or a Docker daemon.
//   UI_URL=http://127.0.0.1:5277 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-docker-146.mjs
// UI_SHOTS=<folder> saves screenshots; UI_ONLY=<part of a case name> runs
// some cases; UI_SOFT=1 lists every layout finding instead of stopping at
// the first (for a survey of the pages).
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5277";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const shots = process.env.UI_SHOTS || "";
if (shots) await mkdir(shots, { recursive: true });
const only = process.env.UI_ONLY || "";
const soft = process.env.UI_SOFT === "1";
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);
const findings = [];
const note = (text) => {
  findings.push(text);
  if (soft) console.log(" !", text);
};
const themes = (process.env.UI_THEMES || "graphit,hell").split(",");
const GB = 1e9;
const time = "2026-11-28T17:00:00Z";

// --- data ----------------------------------------------------------------------
const port = (host, container = host) => ({ host, container, protocol: "tcp" });
const container = (app, service, image, o = {}) => ({
  id: `${app}-${service}`,
  name: `${app}-${service}-1`,
  image,
  state: o.state ?? "running",
  since: time,
  ports: o.ports ?? [],
  app,
  service,
  managed: true,
  cpuPercent: o.cpu ?? 1,
  memoryBytes: o.mem ?? 120e6,
  cpuHistory: [],
  webui: o.webui ?? "",
  publicUrl: "",
  icon: "",
  updateAvailable: !!o.update,
  ...(o.host ? { hostNetwork: true } : {}),
});
const containers = () => [
  container("bambu-lab", "bambustudio", "lscr.io/linuxserver/bambustudio:latest", {
    cpu: 1.2,
    mem: 900e6,
    webui: "https://[host]:3003",
    ports: [port(3002, 3000), port(3003, 3001)],
  }),
  container(
    "home-assistant",
    "homeassistant",
    "ghcr.io/home-assistant/home-assistant:stable",
    { cpu: 3.1, mem: 410e6, webui: "8123", host: true },
  ),
  container("immich", "server", "ghcr.io/immich-app/immich-server:release", {
    cpu: 1.6,
    mem: 1.1e9,
    webui: "2283",
    ports: [port(2283)],
  }),
  container("immich", "ml", "ghcr.io/immich-app/immich-machine-learning:release", {
    cpu: 0.3,
    mem: 300e6,
  }),
  container("immich", "redis", "docker.io/valkey/valkey:8-bookworm", {
    cpu: 0.1,
    mem: 20e6,
  }),
  container("immich", "database", "ghcr.io/immich-app/postgres:14-vectorchord0.4.3", {
    cpu: 0.2,
    mem: 180e6,
  }),
  container("searxng", "searxng", "searxng/searxng:latest", {
    cpu: 0.2,
    mem: 120e6,
    webui: "8580",
    ports: [port(8580, 8080)],
    update: true,
  }),
  container("paperless", "webserver", "ghcr.io/paperless-ngx/paperless-ngx:latest", {
    cpu: 0.8,
    mem: 350e6,
    webui: "8010",
    ports: [port(8010, 8000)],
  }),
  container("paperless", "broker", "docker.io/library/redis:7", {
    state: "exited",
  }),
  container("nextcloud", "nextcloud", "nextcloud:30", {
    state: "exited",
    ports: [port(8081, 80)],
    update: true,
  }),
];
const appNames = ["bambu-lab", "home-assistant", "immich", "searxng", "paperless", "nextcloud"];
const compose = (name) => `services:
  ${name}:
    image: lscr.io/linuxserver/bambustudio:latest
    restart: unless-stopped
    ports: ["3002:3000", "3003:3001"]
    volumes: ["./config:/config", "/mnt/Data/Projekte/3D-Druck:/data"]
    environment:
      PUID: "1000"
      PGID: "100"
      TZ: Europe/Berlin
      CUSTOM_USER: alex
      DRINIT: /usr/bin/bambu-studio-mit-einem-sehr-langen-startbefehl
    labels:
      titanos.webui: "https://[host]:3003"
`;
// A stack with four services of real length: the page offers one button each.
const immichCompose = `services:
  immich-server:
    image: ghcr.io/immich-app/immich-server:release
    ports: ["2283:2283"]
    labels:
      titanos.webui: "2283"
  immich-machine-learning:
    image: ghcr.io/immich-app/immich-machine-learning:release
  redis:
    image: docker.io/valkey/valkey:8-bookworm
  database:
    image: ghcr.io/immich-app/postgres:14-vectorchord0.4.3
`;
const template = `x-titanos:
  name: Immich
  main: immich-server
  variables:
    DB_PASSWORD: { label: Datenbank-Passwort, secret: generate }
    TZ: { label: Zeitzone }
  paths:
    /usr/src/app/upload: { label: Fotos und Videos, suggest: media }
  ports:
    "2283": { label: Weboberfläche, webui: true }
services:
  immich-server:
    image: ghcr.io/immich-app/immich-server:v1.135.3
    restart: unless-stopped
    ports: ["8096:2283"]
    volumes: ["./upload:/usr/src/app/upload"]
    environment:
      TZ: UTC
      DB_PASSWORD: ""
  database:
    image: ghcr.io/immich-app/postgres:14
`;
const day = 86400e3;
const images = () =>
  [
    ["sha256:a1", ["ghcr.io/immich-app/immich-server:release"], 1.6, [["immich", "immich-server-1"]]],
    ["sha256:a2", ["lscr.io/linuxserver/bambustudio:latest"], 2.4, [["bambu-lab", "bambu-lab-bambustudio-1"]]],
    ["sha256:b1", ["ghcr.io/immich-app/immich-server:v1.129.0"], 1.6, []],
    ["sha256:b2", ["nginx:alpine"], 0.05, []],
    ["sha256:3f2a9c1d00ee", [], 0.76, []],
    ["sha256:v1", ["titanos/viewer:1.46"], 0.9, [], "viewer"],
  ].map(([id, repoTags, size, used, prot], i) => ({
    id,
    repoTags,
    size: size * GB,
    sharedSize: 0,
    created: new Date(Date.parse(time) - (i + 1) * 9 * day).toISOString(),
    usedBy: used.map(([app, c]) => ({ app, container: c })),
    dangling: repoTags.length === 0,
    ...(prot ? { protected: prot } : {}),
  }));
const volumes = () => [
  { name: "immich_pgdata", driver: "local", size: 0.8 * GB, usedBy: [{ app: "immich", container: "immich-database-1" }], titanos: false },
  { name: "paperless_redisdata", driver: "local", size: 0.02 * GB, usedBy: [], titanos: false, anonymous: false },
  { name: "titanos-cache", driver: "local", size: 0.001 * GB, usedBy: [], titanos: true, anonymous: false },
  {
    name: "a3f9c0e8b1d24c6f9e0a7b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f9a8b7c6d5e",
    driver: "local",
    size: -1,
    usedBy: [],
    titanos: false,
    anonymous: true,
  },
];
const net = (name, kind, o = {}) => ({
  id: "n-" + name,
  name,
  driver: "bridge",
  scope: "local",
  kind,
  subnets: o.subnets ?? [],
  gateways: [],
  internal: false,
  usedBy: o.usedBy ?? [],
  app: o.app,
  protected: kind !== "user",
});
const networks = () => [
  net("frontend", "user", { subnets: ["172.30.0.0/24"] }),
  net("immich_default", "app", { app: "immich", usedBy: [{ app: "immich", container: "immich-server-1" }] }),
  net("bridge", "system", { subnets: ["172.17.0.0/16"] }),
  net("host", "system"),
];
const df = {
  anonymousReclaimable: 0,
  measuring: false,
  images: { count: 6, size: 7.3 * GB, reclaimable: 2.4 * GB },
  containers: { count: 10, size: 0.01 * GB, reclaimable: 0 },
  volumes: { count: 4, size: 0.82 * GB, reclaimable: 0.02 * GB },
  buildCache: { count: 12, size: 0.5 * GB, reclaimable: 0.5 * GB },
};
const catalog = () => ({
  sources: [
    { id: "titanos", name: "TitanOS-Apps", builtin: true, count: 3 },
    { id: "casa", name: "CasaOS App Store", url: "https://github.com/IceWhaleTech/CasaOS-AppStore", count: 1 },
  ],
  apps: [
    ["immich", "Immich", "photos", "Fotos und Videos vom Handy auf das NAS sichern, mit Gesichtern, Orten und einer Suche nach dem, was auf den Bildern zu sehen ist.", "ghcr.io/immich-app/immich-server", 4],
    ["bambu-lab", "Bambu Studio", "productivity", "Die Software für Bambu-Lab-Drucker im Browser, mit Slicer und Fernsteuerung.", "lscr.io/linuxserver/bambustudio", 1],
    ["searxng", "SearXNG", "network", "Eine Suchmaschine, die viele andere fragt und nichts über dich speichert.", "searxng/searxng", 1],
    ["paperless-ngx", "Paperless-ngx", "productivity", "Dokumente scannen, erkennen und wiederfinden.", "ghcr.io/paperless-ngx/paperless-ngx", 3],
  ].map(([id, name, category, de, image, services], i) => ({
    icon: "",
    id,
    source: i === 3 ? "casa" : "titanos",
    name,
    category,
    description: { de, en: de },
    image,
    services,
  })),
});
const proxy = (state) => ({
  domain: "",
  suffixes: ["titan-test.local"],
  mdns: true,
  defaultLocalName: "titan-test",
  localName: "",
  off: false,
  tailnet: { available: true, keySet: true },
  apps: state.published
    ? [
        {
          app: "bambu-lab",
          name: "bambu-lab",
          port: 3003,
          enabled: true,
          scheme: "https",
          urls: [],
          tailscale: true,
          tailnetOnly: true,
          tailnet: { state: "running", url: "https://bambu-lab.tail1234.ts.net" },
        },
      ]
    : [],
  targets: [],
});

/** A context with the Docker API mocked; o.tailscale = false: no active plugin. */
async function open(width, theme, phone = false, o = {}) {
  const options = phone
    ? {
        nativeShell: true,
        serviceWorkers: "block",
        reducedMotion: "reduce",
        isMobile: true,
        hasTouch: true,
        viewport: { width, height: 844 },
      }
    : {
        nativeShell: true,
        serviceWorkers: "block",
        reducedMotion: "reduce",
        viewport: { width, height: 950 },
      };
  const made = await fixture("owner", theme, width, "de", options);
  const state = {
    containers: containers(),
    jobs: {},
    calls: [],
    published: !!o.published,
    tailscale: o.tailscale ?? true,
    deletes: [],
  };
  await made.ctx.route("**/api/v1/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const p = url.pathname.slice(7);
    const method = req.method();
    const json = (body, status = 200) => route.fulfill({ status, json: body });
    if (p === "/docker" && method === "GET")
      return json({
        settings: { enabled: true, volume: "Data" },
        running: true,
        version: "27.5.1",
        containers: state.containers,
        apps: appNames,
        jobs: state.jobs,
        updatesChecked: time,
      });
    const action = /^\/docker\/containers\/([^/]+)\/(start|stop|restart)$/.exec(p);
    if (action) {
      state.calls.push(`${action[2]} ${action[1]}`);
      const c = state.containers.find((entry) => entry.id === action[1]);
      if (c) c.state = action[2] === "stop" ? "exited" : "running";
      return route.fulfill({ status: 204, body: "" });
    }
    if (p === "/docker/apps" && method === "POST") {
      state.jobs.photos = {
        state: "running",
        output: "immich-server Pulling\na2318d6c47ec Downloading [===>  ]  520MB/890MB",
      };
      return route.fulfill({ status: 202, body: "" });
    }
    const appPath = /^\/docker\/apps\/([^/]+)$/.exec(p);
    if (appPath && method === "GET")
      return json({
        compose: appPath[1] === "immich" ? immichCompose : compose(decodeURIComponent(appPath[1])),
      });
    if (p === "/docker/proxy" && method === "GET") return json(proxy(state));
    if (/^\/docker\/proxy\/apps\/[^/]+\/tailnet/.test(p)) {
      state.calls.push(`${method} ${p}`);
      if (p.endsWith("/check"))
        return json({ url: "https://bambu-lab.tail1234.ts.net", reachable: true, status: 200 });
      state.published = method === "POST";
      if (method === "DELETE") return route.fulfill({ status: 204, body: "" });
      return json(proxy(state));
    }
    if (p === "/plugins/tailscale" && !state.tailscale)
      return json({ active: false, state: "inactive", name: "", ips: [] });
    if (p === "/docker/images" && method === "GET") {
      const list = images();
      const unused = list.filter((i) => !i.usedBy.length && !i.protected);
      const dangling = unused.filter((i) => i.dangling);
      return json({
        images: list,
        totals: {
          count: list.length,
          size: list.reduce((s, i) => s + i.size, 0),
          unusedCount: unused.length,
          unusedSize: unused.reduce((s, i) => s + i.size, 0),
          danglingCount: dangling.length,
          danglingSize: dangling.reduce((s, i) => s + i.size, 0),
        },
      });
    }
    if (p === "/docker/volumes" && method === "GET") return json({ volumes: volumes() });
    if (p === "/docker/networks/all") return json({ networks: networks() });
    if (p === "/docker/df") return json(df);
    if (p === "/apps" && method === "GET") return json(catalog());
    if (p === "/apps/access")
      return json({
        newApps: "admins",
        apps: appNames.map((app) => ({ app, icon: "", url: "", webui: "", running: true, gate: false, users: [] })),
        accounts: [
          { name: "alex", role: "owner", disabled: false },
          { name: "mia", role: "user", disabled: false },
        ],
      });
    const tpl = (text) => ({
      compose: text,
      timezone: "Europe/Berlin",
      uid: 1000,
      gid: 100,
      appdata: "/mnt/Data/appdata",
      listening: [],
      missingDevices: [],
      cpuMissing: [],
    });
    if (p === "/apps/blank")
      return json(tpl('services:\n  app:\n    image: ""\n    restart: unless-stopped\n'));
    if (/^\/apps\/sources\/[^/]+\/apps\/[^/]+$/.test(p)) return json(tpl(template));
    if (p === "/hardware/container-devices")
      return json([
        { id: "0000:00:02.0", title: "Intel UHD 770", kind: "igpu", vendor: "8086", available: true, reason: "" },
      ]);
    return route.fallback();
  });
  return { ...made, state };
}

/** A window of this width on a wide desktop (as scripts/test-ui-windows.mjs does). */
async function openWindow(app, href, width, theme = "graphit", o = {}) {
  const made = await open(1600, theme, false, o);
  await made.ctx.addInitScript(
    ({ app, href, w, advanced }) => {
      localStorage.setItem(
        "titanos.desktop.windows.alex",
        JSON.stringify([
          { id: "w1", app, href, title: app === "app:docker" ? "Docker" : "App-Center", x: 60, y: 30, w, h: 880, z: 10, minimized: false, snap: null },
        ]),
      );
      if (advanced) localStorage.setItem("titanos.appform.advanced", "1");
    },
    { app, href, w: width, advanced: !!o.advanced },
  );
  await made.page.goto(base + "/");
  return made;
}
async function windowFrame(page) {
  for (let i = 0; i < 60; i++) {
    const el = await page.$("iframe[data-window]");
    const frame = await el?.contentFrame();
    if (frame) return frame;
    await page.waitForTimeout(250);
  }
  return page.mainFrame();
}

/** What breaks the rules of the page: cut text, mid-word breaks, sideways scrolling. */
function layoutProblems() {
  const out = [];
  const d = document.documentElement;
  if (d.scrollWidth > d.clientWidth + 1)
    out.push(`page scrolls sideways by ${d.scrollWidth - d.clientWidth} px`);
  const ok = 'pre, textarea, .xterm, .cm-editor, [data-scroll-x], .yaml';
  const name = (el) =>
    el.tagName.toLowerCase() +
    (typeof el.className === "string" && el.className.trim()
      ? "." + el.className.trim().split(/\s+/).slice(0, 3).join(".")
      : "");
  for (const el of document.querySelectorAll("body *")) {
    if (el.closest(ok)) continue;
    const s = getComputedStyle(el);
    if (el.scrollWidth > el.clientWidth + 1 && /(auto|scroll)/.test(s.overflowX))
      out.push(`${name(el)} scrolls sideways (${el.clientWidth} < ${el.scrollWidth})`);
  }
  // Nothing sticks out at the right of the page (127-4 hid a column there).
  const right = d.clientWidth;
  for (const el of document.querySelectorAll("main *")) {
    if (el.closest(`${ok}, dialog, [role="menu"], .sr-only`)) continue;
    const b = el.getBoundingClientRect();
    if (!b.width || !b.height) continue;
    if (b.right > right + 1 && getComputedStyle(el).position !== "fixed") {
      out.push(`${name(el)} sticks out by ${Math.round(b.right - right)} px`);
      break;
    }
  }
  return out;
}
async function checkLayout(target, label) {
  const problems = [
    ...(await target.evaluate(cutTextIn)),
    ...(await target.evaluate(layoutProblems)),
  ];
  if (soft) {
    for (const p of problems) note(`${label}: ${p}`);
    return;
  }
  assert.deepEqual(problems, [], `${label}: layout`);
}
/** Contrast of texts against what lies under them (glass: the theme's surface stands in). */
async function contrastIn(target, label, selectors) {
  const low = await target.evaluate((selectors) => {
    const ctx = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
    const rgba = (c) => {
      ctx.clearRect(0, 0, 1, 1);
      ctx.fillStyle = "rgba(0,0,0,0)";
      ctx.fillStyle = c;
      ctx.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
      return [r, g, b, a / 255];
    };
    const over = (top, below) => [0, 1, 2].map((i) => top[i] * top[3] + below[i] * (1 - top[3])).concat(1);
    const lum = ([r, g, b]) => {
      const f = (v) => {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    const surface = rgba(getComputedStyle(document.documentElement).getPropertyValue("--surface").trim() || "#fff");
    const background = (el) => {
      const layers = [];
      for (let at = el; at; at = at.parentElement) {
        const c = rgba(getComputedStyle(at).backgroundColor);
        if (c[3] > 0) {
          layers.push(c);
          if (c[3] >= 1) break;
        }
      }
      let bg = [...surface.slice(0, 3), 1];
      for (const layer of layers.reverse()) bg = over(layer, bg);
      return bg;
    };
    const out = [];
    let checked = 0;
    for (const sel of selectors)
      for (const el of document.querySelectorAll(sel)) {
        if (!el.getClientRects().length || !el.textContent.trim()) continue;
        if (el.closest(":disabled, [aria-disabled='true']")) continue;
        const bg = background(el);
        const fg = over(rgba(getComputedStyle(el).color), bg);
        const [l1, l2] = [lum(fg), lum(bg)].sort((a, b) => b - a);
        const ratio = (l1 + 0.05) / (l2 + 0.05);
        checked++;
        if (ratio < 4.5) out.push(`${sel} "${el.textContent.trim().slice(0, 30)}" ${ratio.toFixed(2)}`);
      }
    return { out, checked };
  }, selectors);
  if (soft) {
    for (const p of low.out) note(`${label}: contrast ${p}`);
    return;
  }
  assert.deepEqual(low.out, [], `${label}: contrast under 4.5:1`);
  assert.ok(low.checked >= 4, `${label}: only ${low.checked} texts measured`);
}
async function shot(page, name) {
  if (!shots) return;
  await page.waitForTimeout(400);
  await page.screenshot({ path: `${shots}/${name}.png` });
}

// --- the pages and how to know they are there ----------------------------------
const PAGES = [
  { id: "apps", app: "app:docker", href: "/docker", ready: /bambu-lab/ },
  { id: "app", app: "app:docker", href: "/docker/apps/bambu-lab", ready: /Repository/ },
  { id: "app-advanced", app: "app:docker", href: "/docker/apps/bambu-lab", ready: /CPU-Kerne/, advanced: true },
  { id: "app-compose", app: "app:docker", href: "/docker/apps/bambu-lab", ready: /Repository/, compose: true },
  { id: "images", app: "app:docker", href: "/docker/images", ready: /immich-server|nginx/ },
  { id: "volumes", app: "app:docker", href: "/docker/volumes", ready: /immich_pgdata/ },
  { id: "networks", app: "app:docker", href: "/docker/networks", ready: /frontend/ },
  { id: "cleanup", app: "app:docker", href: "/docker/cleanup", ready: /Build-Cache|Abbilder|Images/ },
  { id: "proxy", app: "app:docker", href: "/settings/proxy", ready: /titan-test/ },
  { id: "app-stack", app: "app:docker", href: "/docker/apps/immich", ready: /immich-machine-learning/ },
  { id: "store", app: "app:appcenter", href: "/apps", ready: /Immich/ },
  { id: "store-installed", app: "app:appcenter", href: "/apps", ready: /Immich/, click: /^Installiert/ },
  { id: "store-sources", app: "app:appcenter", href: "/apps", ready: /Immich/, click: /^(App-)?Quellen$/, then: /CasaOS/ },
  { id: "install", app: "app:appcenter", href: "/apps/install/titanos/immich", ready: /Immich installieren/ },
  { id: "progress", app: "app:appcenter", href: "/apps/install/titanos/immich", ready: /Immich installieren/, progress: true },
  { id: "own", app: "app:appcenter", href: "/apps/new", ready: /Eigenen Container/ },
];
async function prepare(target, pg) {
  await target.locator("main").first().waitFor({ timeout: 30000 });
  await target.getByText(pg.ready).first().waitFor({ timeout: 30000 });
  if (pg.compose) {
    await target.getByRole("button", { name: "Als Compose-Datei bearbeiten" }).click();
    await target.locator("textarea.yaml").waitFor();
  }
  if (pg.id === "app-stack") {
    const lines = await target
      .locator(".segments.services button")
      .evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().height)));
    assert.ok(lines.length === 4 && lines.every((h) => h <= 44), `service buttons on one line: ${lines}`);
  }
  if (pg.click) {
    await target.getByRole("button", { name: pg.click }).first().click();
    if (pg.then) await target.getByText(pg.then).first().waitFor({ timeout: 15000 });
  }
  if (pg.progress) {
    await target.locator("#app-name").fill("photos");
    await target.getByRole("button", { name: "Installieren", exact: true }).click();
    await target.getByText("photos wird installiert").waitFor({ timeout: 15000 });
  }
}

const onlyPages = (process.env.UI_PAGES || "").split(",").filter(Boolean);
const pagesShown = () => PAGES.filter((pg) => !onlyPages.length || onlyPages.includes(pg.id));
const widths = (process.env.UI_WIDTHS || "1440,1100,800").split(",").map(Number);
const cases = [];
const test = (name, fn) => cases.push([name, fn]);

test("apps: rows, filters, search, summary", async () => {
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page, state } = await openWindow("app:docker", "/docker", 1440, theme);
    try {
      const f = await windowFrame(page);
      const list = f.locator(".app-rows");
      await list.waitFor({ timeout: 30000 });
      const row = (name) => f.locator(`.app-row[data-app="${name}"]`);
      await row("bambu-lab").waitFor();
      // One row per app; a stack is one row.
      assert.equal(await f.locator(".app-row[data-app]").count(), 6);
      assert.match(await row("immich").innerText(), /4 Container/);
      // The image breaks only after "/" or ":" – each part is unbreakable.
      const parts = await row("home-assistant").locator(".image-part").allInnerTexts();
      assert.deepEqual(parts, ["ghcr.io/", "home-assistant/", "home-assistant:", "stable"]);
      assert.equal(
        await row("home-assistant").locator(".image-part").first().evaluate((e) => getComputedStyle(e).display),
        "inline-block",
      );
      // State as symbol and word, never colour alone.
      const word = (name) => row(name).locator(".state-word").innerText();
      assert.equal(await word("bambu-lab"), "Läuft");
      assert.equal(await word("nextcloud"), "Gestoppt");
      assert.equal(await word("paperless"), "1 von 2 laufen");
      assert.equal(await word("searxng"), "Läuft");
      const marks = await f.locator(".app-row[data-app] .state .mark").evaluateAll((els) =>
        els.map((e) => {
          const c = getComputedStyle(e);
          return c.clipPath !== "none" ? "triangle" : c.borderStyle === "solid" ? "ring" : "dot";
        }),
      );
      assert.deepEqual([...new Set(marks)].sort(), ["dot", "ring"], "a mark of its own shape beside the word");
      assert.equal(await row("searxng").locator(".update-word svg").count(), 1, "update: a symbol too");
      // An update is said in addition to the run state, also for a stopped app.
      assert.match(await row("searxng").locator(".update-word").innerText(), /Update da/);
      assert.match(await row("nextcloud").locator(".update-word").innerText(), /Update da/);
      // Short figures, ports, the host network.
      assert.match(await row("bambu-lab").locator(".figures").innerText(), /CPU 1 % · RAM 900 MB/);
      assert.match(await row("bambu-lab").innerText(), /3002, 3003/);
      assert.match(await row("home-assistant").innerText(), /Host-Netz/);
      assert.equal(await row("nextcloud").locator(".figures").innerText().catch(() => ""), "");
      // Öffnen as a pill, Start/Stop, ⋯ – all reachable by keyboard.
      assert.equal(await row("bambu-lab").getByRole("link", { name: "Öffnen" }).count(), 1);
      assert.equal(await row("nextcloud").getByRole("link", { name: "Öffnen" }).count(), 0);
      await row("nextcloud").getByRole("button", { name: "nextcloud starten" }).waitFor();
      await row("bambu-lab").getByRole("button", { name: "bambu-lab stoppen" }).click();
      await page.waitForTimeout(400);
      assert.ok(state.calls.includes("stop bambu-lab-bambustudio"), "stop sent");
      await row("bambu-lab").getByRole("button", { name: "bambu-lab starten" }).waitFor();
      // Segmented filter with counts.
      const seg = f.getByRole("group", { name: "Filter" });
      assert.match(await seg.innerText(), /Alle\s*6/);
      assert.match(await seg.innerText(), /Laufen\s*4/);
      assert.match(await seg.innerText(), /Gestoppt\s*2/);
      assert.match(await seg.innerText(), /Updates\s*2/);
      await seg.getByRole("button", { name: /Gestoppt/ }).click();
      assert.equal(await f.locator(".app-row[data-app]").count(), 2);
      await seg.getByRole("button", { name: /Updates/ }).click();
      assert.deepEqual(
        (await f.locator(".app-row[data-app]").evaluateAll((rows) => rows.map((r) => r.dataset.app))).sort(),
        ["nextcloud", "searxng"],
      );
      await seg.getByRole("button", { name: /Alle/ }).click();
      // The search pill.
      await f.getByRole("searchbox", { name: "App suchen" }).fill("immich");
      assert.equal(await f.locator(".app-row[data-app]").count(), 1);
      await f.getByRole("searchbox", { name: "App suchen" }).fill("");
      // App installieren and the summary line below.
      await f.getByRole("link", { name: "App installieren" }).waitFor();
      const summary = await f.locator(".summary").innerText();
      assert.match(summary, /CPU gesamt/);
      assert.match(summary, /Daten auf Volume Data/);
      assert.match(summary, /Updates geprüft/);
      assert.match(summary, /27\.5\.1/);
      // A stack opens to its containers.
      await row("immich").getByRole("button", { name: "Container von immich zeigen" }).click();
      assert.equal(await f.locator(".app-row.member").count(), 4);
      await row("immich").getByRole("button", { name: "Container von immich zeigen" }).click();
      assert.equal(await f.locator(".app-row.member").count(), 0);
      // ⋯ has every action; a right click opens the same menu.
      await row("immich").getByRole("button", { name: /Aktionen für immich/ }).click();
      const menu = f.getByRole("menu");
      await menu.waitFor();
      for (const item of ["Neu starten", "Protokoll: server", "Konsole: server", "Bearbeiten", "Entfernen"])
        assert.ok((await menu.getByRole("menuitem", { name: new RegExp(item) }).count()) > 0, item);
      await page.keyboard.press("Escape");
      await row("searxng").click({ button: "right", position: { x: 300, y: 20 } });
      await f.getByRole("menu").waitFor();
      await page.keyboard.press("Escape");
      // The name is a link to the app's page.
      assert.equal(
        await row("searxng").getByRole("link", { name: "searxng", exact: true }).getAttribute("href"),
        "/docker/apps/searxng",
      );
      await contrastIn(f, `apps ${theme}`, [".app-row .name-link", ".app-row .image", ".state-word", ".update-word", ".figures", ".summary span"]);
      await checkLayout(f, `apps 1440 ${theme}`);
      await shot(page, `docker-desktop-${theme}`);
    } finally {
      await ctx.close();
    }
  }
});

test("apps: narrow window and phone stack the rows", async () => {
  {
    const { ctx, page } = await openWindow("app:docker", "/docker", 800);
    try {
      const f = await windowFrame(page);
      await f.locator('.app-row[data-app="bambu-lab"]').waitFor({ timeout: 30000 });
      await page.waitForTimeout(500);
      // The state sits under the name; Öffnen and ⋯ stay at the right.
      const b = await f.locator('.app-row[data-app="bambu-lab"]').evaluate((r) => {
        const box = (s) => r.querySelector(s).getBoundingClientRect();
        return { name: box(".name-link"), state: box(".state"), acts: box(".acts"), row: r.getBoundingClientRect() };
      });
      assert.ok(b.state.top >= b.name.bottom - 1, "state under the name");
      assert.ok(b.acts.right <= b.row.right + 1, "actions inside the row");
      await checkLayout(f, "apps 800");
      await shot(page, "docker-desktop-narrow-graphit");
    } finally {
      await ctx.close();
    }
  }
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page } = await open(390, theme, true);
    try {
      await page.goto(`${base}/docker`);
      const row = page.locator('.app-row[data-app="home-assistant"]');
      await row.waitFor({ timeout: 30000 });
      await page.waitForTimeout(500);
      assert.equal(await row.locator(".state-word").innerText(), "Läuft");
      assert.match(await row.innerText(), /Host-Netz/);
      await page.locator('.app-row[data-app="bambu-lab"]').getByRole("link", { name: "Öffnen" }).waitFor();
      // Lines of the image: whole parts only.
      const lines = await row.locator(".image-part").evaluateAll((parts) => parts.map((p) => p.getClientRects().length));
      assert.ok(lines.every((n) => n === 1), "no image part over two lines");
      const figs = await page.locator(".app-row[data-app] .fig").evaluateAll((els) => els.map((e) => e.getClientRects().length));
      assert.ok(figs.length > 4 && figs.every((n) => n === 1), "a figure stays with its unit");
      // Beside "Öffnen" only ⋯ (as in the draft); Stop is in the menu.
      const bambu = page.locator('.app-row[data-app="bambu-lab"]');
      assert.equal(await bambu.getByRole("button", { name: "bambu-lab stoppen" }).isVisible(), false);
      await bambu.getByRole("button", { name: /Aktionen für bambu-lab/ }).click();
      await page.getByRole("menu").getByRole("menuitem", { name: "Stoppen" }).waitFor();
      await page.keyboard.press("Escape");
      await contrastIn(page, `phone ${theme}`, [".app-row .name-link", ".app-row .image", ".state-word", ".figures"]);
      await checkLayout(page, `phone apps ${theme}`);
      await shot(page, `docker-phone-${theme}`);
    } finally {
      await ctx.close();
    }
  }
});

test("app page: tailnet switch", async () => {
  // Without an active Tailscale plugin there is no switch.
  {
    const { ctx, page } = await openWindow("app:docker", "/docker/apps/bambu-lab", 1100, "graphit", {
      tailscale: false,
    });
    try {
      const f = await windowFrame(page);
      await f.getByText("Repository").first().waitFor({ timeout: 30000 });
      await page.waitForTimeout(800);
      assert.equal(await f.getByRole("switch", { name: "Im Tailnet veröffentlichen" }).count(), 0);
      assert.equal(await f.getByRole("button", { name: "Im Tailnet veröffentlichen" }).count(), 0);
    } finally {
      await ctx.close();
    }
  }
  // With the plugin: a switch, off by default, with one sentence; on = the publish dialog.
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page, state } = await openWindow("app:docker", "/docker/apps/bambu-lab", 1100, theme);
    try {
      const f = await windowFrame(page);
      const sw = f.getByRole("switch", { name: "Im Tailnet veröffentlichen" });
      await sw.waitFor({ timeout: 30000 });
      assert.equal(await sw.isChecked(), false, "off by default");
      const rowText = await f.locator(".form-row", { has: f.locator("#tailnet-switch") }).innerText();
      assert.match(rowText, /Aus/);
      assert.match(rowText, /eigenen Gerät/);
      await sw.scrollIntoViewIfNeeded();
      await shot(page, `docker-app-tailnet-off-${theme}`);
      await sw.focus();
      await page.keyboard.press("Space");
      const dialog = f.getByRole("dialog");
      await dialog.getByText("„bambu-lab“ im Tailnet veröffentlichen").waitFor();
      await shot(page, `docker-app-tailnet-dialog-${theme}`);
      await dialog.getByRole("button", { name: "Abbrechen" }).click();
      await dialog.waitFor({ state: "hidden" });
      assert.equal(await sw.isChecked(), false, "cancel leaves it off");
      // Publishing goes through the dialog's own button.
      await sw.click();
      await dialog.getByRole("button", { name: "Veröffentlichen" }).click();
      await page.waitForTimeout(500);
      assert.ok(state.calls.some((c) => c.startsWith("POST /docker/proxy/apps/bambu-lab/tailnet")), state.calls.join());
      await checkLayout(f, `app tailnet ${theme}`);
    } finally {
      await ctx.close();
    }
  }
  // Published: the switch is on; switching off asks before removing.
  {
    const { ctx, page } = await openWindow("app:docker", "/docker/apps/bambu-lab", 1100, "graphit", {
      published: true,
      tailscale: false,
    });
    try {
      const f = await windowFrame(page);
      const sw = f.getByRole("switch", { name: "Im Tailnet veröffentlichen" });
      await sw.waitFor({ timeout: 30000 });
      assert.equal(await sw.isChecked(), true);
      assert.match(await f.locator(".tailnet-row").innerText(), /An/);
      assert.match(await f.locator(".form-row", { has: f.locator("#tailnet-switch") }).innerText(), /Ausschalten nimmt sie wieder heraus/);
      await sw.click();
      await f.getByRole("dialog").getByText("„bambu-lab“ aus dem Tailnet nehmen?").waitFor();
      await shot(page, "docker-app-tailnet-on-remove");
    } finally {
      await ctx.close();
    }
  }
});

test("every page: windows of 1440, 1100, 800", async () => {
  for (const theme of themes)
    for (const width of widths)
      for (const pg of pagesShown()) {
        const { ctx, page } = await openWindow(pg.app, pg.href, width, theme, { advanced: pg.advanced });
        try {
          const f = await windowFrame(page);
          await prepare(f, pg);
          await page.waitForTimeout(600);
          await checkLayout(f, `${pg.id} ${width} ${theme}`);
          if (theme === "graphit" || width === 1100) await shot(page, `${pg.id}-${width}-${theme}`);
        } catch (err) {
          if (!soft) throw err;
          note(`${pg.id} ${width} ${theme}: ${String(err.message).split("\n")[0]}`);
        } finally {
          await ctx.close();
        }
      }
});

test("every page: phone", async () => {
  for (const theme of themes)
    for (const pg of pagesShown()) {
      const { ctx, page } = await open(390, theme, true);
      try {
        if (pg.advanced) await page.addInitScript(() => localStorage.setItem("titanos.appform.advanced", "1"));
        await page.goto(base + pg.href);
        await prepare(page, pg);
        await page.waitForTimeout(600);
        await checkLayout(page, `${pg.id} phone ${theme}`);
        await shot(page, `${pg.id}-phone-${theme}`);
      } catch (err) {
        if (!soft) throw err;
        note(`${pg.id} phone ${theme}: ${String(err.message).split("\n")[0]}`);
      } finally {
        await ctx.close();
      }
    }
});

try {
  for (const [name, fn] of cases) {
    if (only && !name.includes(only)) continue;
    try {
      await fn();
    } catch (err) {
      if (soft) {
        note(`${name}: ${String(err.message).split("\n")[0]}`);
        console.log("failed –", name);
        continue;
      }
      console.error("failed –", name, "\npage errors:", errors);
      throw err;
    }
    console.log("ok –", name);
  }
  if (soft) {
    console.log(`findings (${findings.length}):`);
    for (const f of findings) console.log(" -", f);
  }
  const relevant = errors.filter((e) => !/favicon|ResizeObserver|Raw channel missing property|Failed to load resource|net::ERR|WebSocket/.test(e));
  if (soft) console.log("page errors:", relevant);
  else assert.deepEqual(relevant, []);
  console.log("docker 1.46: ok");
} finally {
  await browser.close();
}

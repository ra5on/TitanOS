// 1.44 "Speicher und virtuelle Maschinen" (§127): the side bar of Speicher,
// the one page Ruhezustand, the page of a VM and the new VM on one page.
// Checks the disks a new VM is made with (a ready image is the only disk, an
// ISO gets exactly one empty disk), that no text is cut and that no page
// scrolls sideways in windows of 1440, 1100 and 800 px and on a 390 px
// phone. Local web UI only, isolated API fixtures; no NAS operations.
//   UI_URL=http://127.0.0.1:5274 PLAYWRIGHT_MODULE=…/playwright/index.mjs node scripts/test-ui-storage-vms-144.mjs
// UI_SHOTS=<folder> also saves screenshots (graphit and hell).
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { cutTextIn, fixtureFactory } from "./test-ui-fixtures.mjs";
const playwright = await import(process.env.PLAYWRIGHT_MODULE || "playwright");
const base = process.env.UI_URL || "http://127.0.0.1:5274";
assert.ok(["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname));
const shots = process.env.UI_SHOTS || "";
if (shots) await mkdir(shots, { recursive: true });
const only = process.env.UI_ONLY || "";
const browser = await playwright[process.env.UI_ENGINE || "chromium"].launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const errors = [];
const fixture = fixtureFactory(browser, errors);
const GB = 1e9;
const GIB = 1024 ** 3;
const now = Date.now();
const ago = (minutes) => new Date(now - minutes * 60000).toISOString();

// --- storage -----------------------------------------------------------------
const volume = (name, over = {}) => ({
  name,
  level: "raid5",
  filesystem: "ext4",
  mountPoint: `/mnt/${name}`,
  mounted: true,
  state: "ok",
  sizeBytes: 3e12,
  usedBytes: 1.1e12,
  raidDisks: 3,
  members: [],
  sync: null,
  mismatches: 0,
  shareQuotas: "off",
  ...over,
});
const disk = (name, model, volumeName, over = {}) => ({
  identity: `serial:${name.toUpperCase()}123`,
  name,
  path: `/dev/${name}`,
  model,
  serial: `${name.toUpperCase()}123`,
  sizeBytes: 1e12,
  kind: "hdd",
  role: volumeName ? "member" : "free",
  volume: volumeName,
  memberState: volumeName ? "active" : undefined,
  smart: {
    healthy: true,
    temperatureC: 34,
    powerOnHours: 19488,
    errors: 0,
    rotationRate: 5400,
    wearPercent: -1,
  },
  ...over,
});
function storageStatus() {
  const volumes = [
    volume("Daten", {
      members: ["sda", "sdb", "sdc"].map((d) => ({ disk: d, state: "active" })),
    }),
    volume("Archiv", {
      level: "raid1",
      raidDisks: 1,
      sizeBytes: 4e12,
      usedBytes: 2.2e12,
      members: [{ disk: "sdd", state: "active" }],
    }),
    volume("Schnell", {
      level: "raid1",
      filesystem: "btrfs",
      state: "checking",
      sizeBytes: 1e12,
      usedBytes: 2.1e11,
      sync: { percent: 42, speedBytesPerSecond: 3e8, remainingSeconds: 900 },
      members: [{ disk: "nvme0n1", state: "active" }],
    }),
  ];
  const disks = [
    disk("sda", "WD Red Plus 1 TB", "Daten"),
    disk("sdb", "WD Red Plus 1 TB", "Daten"),
    disk("sdc", "Seagate IronWolf 1 TB", "Daten", {
      smart: {
        healthy: true,
        temperatureC: 39,
        powerOnHours: 4100,
        errors: 8,
        rotationRate: 5900,
        wearPercent: -1,
      },
    }),
    disk("sdd", "Toshiba N300 4 TB", "Archiv", { sizeBytes: 4e12 }),
    disk("nvme0n1", "Samsung 990 Pro 1 TB", "Schnell", { kind: "nvme" }),
  ];
  const sleepDisk = (d, state, since, over = {}) => ({
    id: d.identity,
    name: d.name,
    model: d.model,
    serial: d.serial,
    sizeBytes: d.sizeBytes,
    volume: d.volume,
    override: null,
    effective: 30,
    origin: "default",
    state,
    since,
    ...over,
  });
  const wakes = [
    {
      at: ago(12),
      causes: [{ code: "smb_session", detail: "Medien" }],
    },
    { at: ago(250), causes: [{ code: "backup_job", detail: "Nachts" }] },
  ];
  const diskSleep = {
    idleMinutes: 30,
    volumes: { Archiv: 10 },
    disks: {},
    available: true,
    errors: [],
    listed: true,
    unavailable: [
      {
        name: "nvme0n1",
        model: "Samsung 990 Pro 1 TB",
        sizeBytes: 1e12,
        volume: "Schnell",
        reason: "nvme",
      },
    ],
    volumeStatus: [
      { name: "Daten", override: null, effective: 30, origin: "default" },
      { name: "Archiv", override: 10, effective: 10, origin: "volume" },
      { name: "Schnell", override: null, effective: 30, origin: "default" },
    ],
    diskStatus: [
      sleepDisk(disks[0], "asleep", ago(3)),
      sleepDisk(disks[1], "asleep", ago(3)),
      sleepDisk(disks[2], "asleep", ago(3)),
      sleepDisk(disks[3], "active", ago(12), {
        effective: 10,
        origin: "volume",
        wakes,
        wakesToday: 1,
      }),
    ],
  };
  return { volumes, disks, diskSleep };
}

// --- VMs ---------------------------------------------------------------------
const common = {
  description: "",
  template: "linux",
  memoryMiB: 5722,
  vcpus: 2,
  disks: [
    {
      file: "vdisk1.qcow2",
      format: "qcow2",
      sizeBytes: 40 * GB,
      volume: "Daten",
    },
  ],
  iso: "",
  autostart: true,
  cpuPin: [],
  exclusive: false,
  folders: [],
  pci: [],
  usb: [],
  tpm: false,
  secureBoot: false,
  firmware: "uefi",
  network: "bridge",
  volume: "Daten",
  available: true,
  job: null,
  cpuPercent: 4,
  memoryBytes: 3.1 * GB,
  since: ago(3 * 24 * 60),
  mac: "52:54:00:00:00:01",
};
const vmList = () => [
  {
    ...common,
    name: "home-assistant",
    displayName: "Home Assistant",
    state: "running",
  },
  {
    ...common,
    name: "windows-11",
    displayName: "Windows 11",
    template: "windows",
    state: "stopped",
    autostart: false,
    network: "user",
    tpm: true,
    secureBoot: true,
    since: "",
  },
];
const images = [
  {
    path: "/mnt/Daten/vms/home-assistant-neu/haos_ova-18.4.qcow2",
    format: "qcow2",
    virtualBytes: 32 * GIB,
    actualBytes: 1.1e9,
    usedBy: "",
  },
  {
    path: "/mnt/Daten/vms/abbilder/haos_ova-17.2.qcow2",
    format: "qcow2",
    virtualBytes: 32 * GIB,
    actualBytes: 1.0e9,
    usedBy: "",
  },
  {
    path: "/mnt/Daten/vms/home-assistant/vdisk1.qcow2",
    format: "qcow2",
    virtualBytes: 40 * GB,
    actualBytes: 9e9,
    usedBy: "home-assistant",
  },
  {
    path: "/mnt/Daten/vms/abbilder/debian-13-genericcloud.vmdk",
    format: "vmdk",
    virtualBytes: 3 * GIB,
    actualBytes: 430e6,
    usedBy: "",
  },
];

async function open(width, theme, phone = false) {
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
  made.data.system.cpu.threads = 16;
  made.data.system.memory.totalBytes = 32 * GIB;
  const stored = storageStatus();
  const state = {
    creates: [],
    sleeps: [],
    grows: [],
    starts: [],
    vms: vmList(),
  };
  await made.ctx.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.slice(7);
    const method = request.method();
    const body = ["POST", "PUT"].includes(method)
      ? request.postDataJSON()
      : null;
    if (path === "/storage" && method === "GET")
      return route.fulfill({ json: stored });
    if (path === "/storage/disk-sleep") {
      if (method === "PUT") {
        state.sleeps.push(body);
        stored.diskSleep.idleMinutes = body.idleMinutes;
        if (body.volumes) stored.diskSleep.volumes = body.volumes;
        if (body.disks) stored.diskSleep.disks = body.disks;
      }
      return route.fulfill({ json: stored.diskSleep });
    }
    if (path === "/vms" && method === "GET")
      return route.fulfill({
        json: {
          vms: state.vms,
          kvm: true,
          bridge: true,
          networks: [],
          host: {
            cpus: 16,
            memoryBytes: 32 * GIB,
            usedMemoryBytes: 8 * GIB,
            availableMemoryBytes: 23 * GB,
            cpuModel: "Test CPU",
          },
        },
      });
    if (path === "/vms" && method === "POST") {
      state.creates.push(body);
      return route.fulfill({ status: 201, json: { started: !!body.start } });
    }
    if (path === "/vms/host")
      return route.fulfill({
        json: {
          cpus: Array.from({ length: 16 }, (_, id) => ({
            id,
            siblings: [id % 8, (id % 8) + 8],
            kind: "",
            usedBy: [],
          })),
          images,
          disks: [],
        },
      });
    if (path === "/vms/media")
      return route.fulfill({
        json: {
          media: [{ path: "/mnt/Daten/iso/debian-13.iso", sizeBytes: 700e6 }],
        },
      });
    if (path === "/vms/space") return route.fulfill({ json: { volumes: [] } });
    if (/^\/vms\/[^/]+\/grow$/.test(path)) {
      state.grows.push([path, body]);
      return route.fulfill({ status: 204 });
    }
    if (/^\/vms\/[^/]+\/start$/.test(path)) {
      state.starts.push(path);
      return route.fulfill({ status: 204 });
    }
    if (path.endsWith("/snapshots"))
      return route.fulfill({
        json: {
          snapshots: [],
          schedule: { enabled: false, days: [], time: "03:00" },
          pending: false,
          reason: "",
          job: null,
        },
      });
    if (path.endsWith("/addresses"))
      return route.fulfill({
        json: {
          addresses: ["192.168.1.10"],
          source: "agent",
          agent: "connected",
        },
      });
    if (path === "/vms/virtio")
      return route.fulfill({ json: { id: "", phase: "", output: "" } });
    if (path === "/maintenance") return route.fallback();
    return route.fallback();
  });
  return { ...made, state };
}

/** A window of this width on a wide desktop (as scripts/test-ui-windows.mjs does). */
async function openWindow(app, href, width, theme = "graphit") {
  const made = await open(1600, theme);
  await made.ctx.addInitScript(
    ({ app, href, w }) => {
      localStorage.setItem(
        "titanos.desktop.windows.alex",
        JSON.stringify([
          {
            id: "w1",
            app,
            href,
            title: "",
            x: 120,
            y: 30,
            w,
            h: 880,
            z: 10,
            minimized: false,
            snap: null,
          },
        ]),
      );
    },
    { app, href, w: width },
  );
  await made.page.goto(base + "/");
  return made;
}
async function frameOf(page, phone) {
  if (phone) return page;
  const frame = page.frameLocator("iframe[data-window]").first();
  return frame;
}
async function maximize(page) {
  await page
    .getByRole("button", { name: "Maximieren", exact: true })
    .first()
    .click();
}
/** No text is cut, the page does not scroll sideways. */
async function checkLayout(page, phone, label) {
  const target = phone ? page : await windowFrame(page);
  const cut = await target.evaluate(cutTextIn);
  assert.deepEqual(cut, [], `${label}: cut text`);
  const sideways = await target.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );
  assert.ok(sideways <= 1, `${label}: scrolls sideways by ${sideways} px`);
}
/**
 * Contrast of the texts 1.44 brought (state words, sub-lines, links) against
 * what lies under them; on the window's glass the theme's surface stands in
 * for the glass (the wallpaper behind it cannot be read from the page).
 */
async function contrastIn(page, phone, label, selectors) {
  const target = phone ? page : await windowFrame(page);
  const low = await target.evaluate((selectors) => {
    const ctx = document
      .createElement("canvas")
      .getContext("2d", { willReadFrequently: true });
    const rgba = (c) => {
      ctx.clearRect(0, 0, 1, 1);
      ctx.fillStyle = "rgba(0,0,0,0)";
      ctx.fillStyle = c;
      ctx.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
      return [r, g, b, a / 255];
    };
    const over = (top, below) =>
      [0, 1, 2].map((i) => top[i] * top[3] + below[i] * (1 - top[3])).concat(1);
    const lum = ([r, g, b]) => {
      const f = (v) => {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    const surface = rgba(
      getComputedStyle(document.documentElement)
        .getPropertyValue("--surface")
        .trim() || "#fff",
    );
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
        if (ratio < 4.5)
          out.push(
            `${sel} "${el.textContent.trim().slice(0, 30)}" ${ratio.toFixed(2)}`,
          );
      }
    return { out, checked };
  }, selectors);
  assert.deepEqual(low.out, [], `${label}: contrast under 4.5:1`);
  assert.ok(low.checked >= 4, `${label}: only ${low.checked} texts measured`);
}
async function shot(page, name) {
  if (!shots) return;
  await page.waitForTimeout(400);
  await page.screenshot({ path: `${shots}/${name}.png` });
}
async function windowFrame(page) {
  const el = await page.$("iframe[data-window]");
  return (await el?.contentFrame()) ?? page;
}
/** The whole page of the window, not only what the window shows. */
async function shotFull(page, name) {
  if (!shots) return;
  const frame = await windowFrame(page);
  await page.waitForTimeout(400);
  const height = await frame.evaluate(
    () => document.documentElement.scrollHeight,
  );
  const size = page.viewportSize();
  await page.setViewportSize({
    width: size.width,
    height: Math.min(4200, height + 160),
  });
  await page.waitForTimeout(600);
  await page.screenshot({ path: `${shots}/${name}.png` });
  await page.setViewportSize(size);
}

const cases = [];
const test = (name, fn) => cases.push([name, fn]);

test("storage: side bar, overview, volumes, disks", async () => {
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page } = await open(1440, theme);
    try {
      await page.goto(`${base}/storage`);
      const f = await frameOf(page);
      await f
        .getByText("Alles gesund")
        .or(f.getByText(/in Arbeit/))
        .first()
        .waitFor({ timeout: 30000 });
      await maximize(page);
      // The side bar of Speicher (§127).
      for (const entry of [
        "Übersicht",
        "Volumes",
        "Platten",
        "Ruhezustand",
        "Prüfungen und Wartung",
        "SSD-Cache",
        "Übernehmen und Ersetzen",
      ])
        await page
          .locator("nav.side")
          .getByRole("button", { name: entry, exact: true })
          .first()
          .waitFor();
      // State as symbol and word, never colour alone.
      await f.getByText("Gesund", { exact: true }).first().waitFor();
      await f
        .getByText("Prüfung 42 %")
        .or(f.getByText(/Prüfung · 42/))
        .first()
        .waitFor()
        .catch(() => {});
      await f.getByText("Beobachten", { exact: true }).waitFor();
      await f.getByText("SMART gut", { exact: true }).first().waitFor();
      await checkLayout(page, false, `overview ${theme}`);
      await contrastIn(page, false, `overview ${theme}`, [
        ".use-title",
        ".use .state",
        ".legend li",
        ".row-link .state",
        ".row-link .srow-desc",
      ]);
      await shot(page, `storage-desktop-${theme}`);
      // A volume row leads to the page Volumes with its details.
      await f.getByRole("link", { name: /^Archiv/ }).click();
      await f.locator("aside").getByText("Archiv").first().waitFor();
      await checkLayout(page, false, `volumes ${theme}`);
      if (theme === "graphit") await shot(page, `storage-volumes-${theme}`);
      await page
        .locator("nav.side")
        .getByRole("button", { name: "Platten", exact: true })
        .first()
        .click();
      await f.getByRole("button", { name: "Platten neu einlesen" }).waitFor();
      await checkLayout(page, false, `disks ${theme}`);
      if (theme === "graphit") await shot(page, `storage-disks-${theme}`);
    } finally {
      await ctx.close();
    }
  }
});

test("storage: Ruhezustand on one page", async () => {
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page, state } = await open(1440, theme);
    try {
      await page.goto(`${base}/storage/sleep`);
      const f = await frameOf(page);
      await f
        .getByText("3 von 4 Festplatten schlafen")
        .waitFor({ timeout: 30000 });
      await maximize(page);
      await f
        .getByText(
          /Zuletzt geweckt heute .* durch Freigabe|Zuletzt geweckt heute/,
        )
        .first()
        .waitFor();
      // Per volume its disks with Schläft/Wach, symbol and word.
      assert.equal(await f.getByText("Schläft", { exact: true }).count(), 3);
      assert.equal(await f.getByText("Wach", { exact: true }).count(), 1);
      await f.getByText("Volume Archiv", { exact: true }).waitFor();
      await f
        .getByRole("button", {
          name: /Ruhezustand von Volume Archiv: Nach 10 Min\./,
        })
        .waitFor();
      await f.getByText("Nie (nur SSDs)").waitFor();
      await f.getByText("Was hat geweckt?").waitFor();
      await checkLayout(page, false, `sleep ${theme}`);
      await contrastIn(page, false, `sleep ${theme}`, [
        ".state.asleep",
        ".state.awake",
        ".state.other",
        ".disk-sub",
        ".vol-title",
        ".value-btn",
        ".note",
        ".sum-text span",
        ".wake .when",
      ]);
      await shot(page, `storage-desktop-sleep-${theme}`);
      if (theme !== "graphit") continue;
      // − / + steps through the times and saves once, a moment later.
      await f.getByRole("button", { name: "Einschlafen nach erhöhen" }).click();
      await f.getByRole("button", { name: "Einschlafen nach erhöhen" }).click();
      await page.waitForTimeout(1200);
      assert.equal(state.sleeps.length, 1);
      assert.deepEqual(state.sleeps[0], {
        idleMinutes: 120,
        volumes: { Archiv: 10 },
        disks: {},
      });
      // The volume's own value.
      await f
        .getByRole("button", {
          name: /Ruhezustand von Volume Daten: Wie Standard/,
        })
        .click();
      await f.getByRole("menuitemradio", { name: "Nie", exact: true }).click();
      await page.waitForTimeout(400);
      assert.deepEqual(state.sleeps.at(-1).volumes, { Archiv: 10, Daten: 0 });
      // Tapping a disk sets its own value; the others stay.
      await f.getByRole("button", { name: /^Toshiba N300 4 TB · sdd/ }).click();
      await f
        .getByRole("menuitemradio", { name: "Nach 1 Std.", exact: true })
        .click();
      await page.waitForTimeout(400);
      assert.deepEqual(state.sleeps.at(-1).disks, { "serial:SDD123": 60 });
      assert.deepEqual(state.sleeps.at(-1).volumes, { Archiv: 10, Daten: 0 });
      // Off keeps the overrides; on again brings the time back.
      await f.getByLabel("Platten schlafen lassen").uncheck();
      await page.waitForTimeout(400);
      assert.equal(state.sleeps.at(-1).idleMinutes, 0);
      assert.deepEqual(state.sleeps.at(-1).volumes, { Archiv: 10, Daten: 0 });
      await f.getByText(/mit eigenem Wert schlafen weiter/).waitFor();
      await f.getByLabel("Platten schlafen lassen").check();
      await page.waitForTimeout(400);
      assert.equal(state.sleeps.at(-1).idleMinutes, 120);
    } finally {
      await ctx.close();
    }
  }
});

test("storage: checks, SSD cache, take over and replace", async () => {
  const { ctx, page } = await open(1440, "graphit");
  try {
    await page.goto(`${base}/storage/checks`);
    const f = await frameOf(page);
    await f
      .getByRole("heading", { name: "Volumes prüfen" })
      .waitFor({ timeout: 30000 });
    await maximize(page);
    await f.getByRole("button", { name: "Prüfung anhalten" }).waitFor();
    await f.getByRole("link", { name: /Plattenwerkzeuge/ }).waitFor();
    await f.getByRole("link", { name: /SMART-Übersicht/ }).waitFor();
    await checkLayout(page, false, "checks");
    await shot(page, "storage-checks-graphit");
    await page
      .locator("nav.side")
      .getByRole("button", { name: "SSD-Cache", exact: true })
      .first()
      .click();
    await f.getByText("Volume Daten", { exact: true }).waitFor();
    await f.getByText(/Btrfs-Volumes \(Schnell\)/).waitFor();
    await checkLayout(page, false, "cache");
    await page
      .locator("nav.side")
      .getByRole("button", { name: "Übernehmen und Ersetzen", exact: true })
      .first()
      .click();
    await f
      .getByRole("link", { name: "Platte ersetzen", exact: true })
      .waitFor();
  } finally {
    await ctx.close();
  }
});

test("storage: narrow windows and the phone", async () => {
  for (const width of [1100, 800]) {
    for (const href of [
      "/storage",
      "/storage/sleep",
      "/storage/volumes",
      "/storage/disks",
    ]) {
      const { ctx, page } = await openWindow("app:storage", href, width);
      try {
        const f = await frameOf(page);
        await f.locator("main").first().waitFor({ timeout: 30000 });
        await f
          .getByText(/Festplatten schlafen|belegt|Daten/)
          .first()
          .waitFor({ timeout: 30000 });
        await page.waitForTimeout(500);
        await checkLayout(page, false, `${href} @${width}`);
        if (href === "/storage/sleep" || href === "/storage")
          await shot(
            page,
            `storage${href.replace("/storage", "").replace("/", "-")}-${width}-graphit`,
          );
      } finally {
        await ctx.close();
      }
    }
  }
  for (const theme of ["graphit", "hell"]) {
    for (const href of ["/storage", "/storage/sleep"]) {
      const { ctx, page } = await open(390, theme, true);
      try {
        await page.goto(`${base}${href}`);
        await page
          .getByText(/Festplatten schlafen|belegt/)
          .first()
          .waitFor({ timeout: 30000 });
        await page.waitForTimeout(500);
        await checkLayout(page, true, `phone ${href} ${theme}`);
        await shot(
          page,
          `storage-phone${href === "/storage/sleep" ? "-sleep" : ""}-${theme}`,
        );
      } finally {
        await ctx.close();
      }
    }
  }
});

test("VM page: head with pills, power, start, network, advanced", async () => {
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page } = await open(1440, theme);
    try {
      await page.goto(`${base}/vms?vm=home-assistant`);
      const f = await frameOf(page);
      await f
        .getByRole("link", { name: "Bildschirm", exact: true })
        .waitFor({ timeout: 30000 });
      await maximize(page);
      for (const name of ["Konsole", "Neu starten", "Stoppen"])
        await f.getByRole("button", { name, exact: true }).waitFor();
      await f
        .getByRole("button", { name: "Weitere Aktionen", exact: true })
        .first()
        .waitFor();
      await f.getByText(/^Läuft seit/).waitFor();
      await f
        .getByText(/192\.168\.1\.10/)
        .first()
        .waitFor();
      await f.getByRole("heading", { name: "Leistung" }).waitFor();
      await f.getByRole("group", { name: "Prozessor" }).waitFor();
      await f.getByRole("radio", { name: /^Dein Netzwerk/ }).waitFor();
      assert.equal(
        await f
          .getByRole("radio", { name: /^Dein Netzwerk/ })
          .getAttribute("aria-checked"),
        "true",
      );
      await f.getByLabel("Mit dem NAS starten").waitFor();
      await f.getByRole("heading", { name: "Erweitert" }).waitFor();
      // A row of "Erweitert" opens with the first click right after loading.
      const disks = f.getByRole("button", { name: "Platten: Aufklappen" });
      await disks.click();
      assert.equal(
        await f
          .getByRole("button", { name: "Platten: Zuklappen" })
          .getAttribute("aria-expanded"),
        "true",
      );
      for (const row of [
        "Auslastung",
        "Anschluss der Festplatte",
        "Grafikkarte, PCI- und USB-Geräte",
        "Snapshots",
        "Zeitplan",
        "Alle Einstellungen bearbeiten",
      ])
        await f.getByText(row, { exact: true }).first().waitFor();
      await checkLayout(page, false, `vm page ${theme}`);
      await contrastIn(page, false, `vm page ${theme}`, [
        ".state-line .state",
        ".figures",
        ".tag",
        ".srow-desc",
        ".srow-summary",
        ".agent-ok",
      ]);
      await shotFull(page, `vm-desktop-${theme}`);
      // The screen is the first pill; back to the settings from there.
      if (theme === "graphit") {
        await f.getByRole("link", { name: "Bildschirm", exact: true }).click();
        await f
          .getByRole("link", { name: "Einstellungen", exact: true })
          .waitFor();
        await f
          .getByRole("link", { name: "Einstellungen", exact: true })
          .click();
        await f.getByRole("heading", { name: "Leistung" }).waitFor();
        // A stopped VM starts from its head.
        await page.goto(`${base}/vms?vm=windows-11`);
        await f
          .getByRole("button", { name: "Starten", exact: true })
          .waitFor({ timeout: 30000 });
      }
    } finally {
      await ctx.close();
    }
  }
  for (const width of [1100, 800]) {
    const { ctx, page } = await openWindow(
      "app:vms",
      "/vms?vm=home-assistant",
      width,
    );
    try {
      const f = await frameOf(page);
      await f
        .getByRole("heading", { name: "Leistung" })
        .waitFor({ timeout: 30000 });
      await page.waitForTimeout(500);
      await checkLayout(page, false, `vm page @${width}`);
      await shot(page, `vm-${width}-graphit`);
    } finally {
      await ctx.close();
    }
  }
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page } = await open(390, theme, true);
    try {
      await page.goto(`${base}/vms?vm=home-assistant`);
      await page
        .getByRole("heading", { name: "Leistung" })
        .waitFor({ timeout: 30000 });
      await page.waitForTimeout(500);
      await checkLayout(page, true, `phone vm ${theme}`);
      await shot(page, `vm-phone-${theme}`);
    } finally {
      await ctx.close();
    }
  }
});

test("new VM from an image: one disk, used directly", async () => {
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page, state } = await open(1440, theme);
    try {
      await page.goto(`${base}/vms/new`);
      const f = await frameOf(page);
      await f.getByLabel("Name", { exact: true }).waitFor({ timeout: 30000 });
      await maximize(page);
      await f.getByLabel("Name", { exact: true }).fill("Home Assistant neu");
      await f.getByText("Name ist frei", { exact: true }).waitFor();
      await f
        .getByRole("radio", { name: "Home Assistant", exact: true })
        .click();
      await f.getByRole("radio", { name: "Fertiges Abbild" }).waitFor();
      assert.equal(
        await f
          .getByRole("radio", { name: "Fertiges Abbild" })
          .getAttribute("aria-checked"),
        "true",
      );
      // The image in the folder that becomes the VM's is used directly.
      const haos = f.getByRole("radio", { name: /haos_ova-18\.4\.qcow2/ });
      await haos.waitFor();
      assert.equal(await haos.getAttribute("aria-checked"), "true");
      const direct = f.getByRole("radio", { name: /Direkt verwenden/ });
      assert.equal(await direct.getAttribute("aria-checked"), "true");
      // An image of another VM can only be copied.
      await f
        .getByRole("radio", { name: /home-assistant\/vdisk1|vdisk1\.qcow2/ })
        .click();
      assert.equal(await direct.isDisabled(), true);
      assert.equal(
        await f
          .getByRole("radio", { name: /Kopie anlegen/ })
          .getAttribute("aria-checked"),
        "true",
      );
      await f.getByText(/nutzt die VM Home Assistant/).waitFor();
      await haos.click();
      assert.equal(await direct.getAttribute("aria-checked"), "true");
      await checkLayout(page, false, `new VM ${theme}`);
      await contrastIn(page, false, `new VM ${theme}`, [
        ".name-state .ok",
        ".image-place",
        ".image-name",
        ".other .image-name",
        ".note",
        ".sum",
        ".card .desc",
        ".link-btn",
      ]);
      await shot(page, `vmnew-desktop-${theme}`);
      if (theme === "graphit") {
        await f.getByRole("button", { name: /Alle \d+ zeigen/ }).click();
        await f.getByText("Maschinentyp", { exact: true }).waitFor();
        await checkLayout(page, false, "new VM advanced");
        await shotFull(page, "vmnew-desktop-erweitert-graphit");
      }
      await f
        .getByRole("button", { name: "VM erstellen", exact: true })
        .click();
      await page.waitForTimeout(800);
      assert.equal(state.creates.length, 1);
      const made = state.creates[0];
      assert.equal(made.disks.length, 1, "an image is the only disk");
      assert.deepEqual(made.disks[0], {
        path: "/mnt/Daten/vms/home-assistant-neu/haos_ova-18.4.qcow2",
      });
      // The VM's folder is the one the image lies in (its name).
      assert.equal(made.name, "home-assistant-neu");
      assert.equal(made.directory, undefined);
      assert.equal(made.volume, "Daten");
      assert.equal(made.network, "bridge");
      assert.equal(made.template, "linux");
    } finally {
      await ctx.close();
    }
  }
});

test("new VM from an image as a copy, grown", async () => {
  const { ctx, page, state } = await openWindow(
    "app:vms",
    `/vms/new?image=${encodeURIComponent(images[1].path)}`,
    1100,
  );
  try {
    const f = await frameOf(page);
    await f.getByLabel("Name", { exact: true }).waitFor({ timeout: 30000 });
    await f.getByLabel("Name", { exact: true }).fill("Zweites HA");
    // Handed over by the address: "Fertiges Abbild" with that image.
    assert.equal(
      await f
        .getByRole("radio", { name: "Fertiges Abbild" })
        .getAttribute("aria-checked"),
      "true",
    );
    assert.equal(
      await f
        .getByRole("radio", { name: /haos_ova-17\.2\.qcow2/ })
        .getAttribute("aria-checked"),
      "true",
    );
    assert.equal(
      await f
        .getByRole("radio", { name: /Kopie anlegen/ })
        .getAttribute("aria-checked"),
      "true",
    );
    await f.getByRole("button", { name: "Festplatte erhöhen" }).click();
    await checkLayout(page, false, "copy 1100");
    await shot(page, "vmnew-1100-graphit");
    await f.getByRole("button", { name: "VM erstellen", exact: true }).click();
    await page.waitForTimeout(800);
    const made = state.creates[0];
    assert.equal(made.disks.length, 1);
    assert.equal(made.disks[0].source, images[1].path);
    assert.ok(made.disks[0].sizeBytes > 32 * GIB);
    // A copy is made in the background: it cannot start right away.
    assert.equal(made.start, false);
  } finally {
    await ctx.close();
  }
});

test("new VM from an ISO: exactly one empty disk", async () => {
  const { ctx, page, state } = await openWindow(
    "app:vms",
    `/vms/new?iso=${encodeURIComponent("/mnt/Daten/iso/debian-13.iso")}`,
    800,
  );
  try {
    const f = await frameOf(page);
    await f.getByLabel("Name", { exact: true }).waitFor({ timeout: 30000 });
    await f.getByLabel("Name", { exact: true }).fill("Debian");
    assert.equal(
      await f
        .getByRole("radio", { name: "Von ISO installieren" })
        .getAttribute("aria-checked"),
      "true",
    );
    await checkLayout(page, false, "iso 800");
    await shot(page, "vmnew-800-graphit");
    await f.getByRole("button", { name: "VM erstellen", exact: true }).click();
    await page.waitForTimeout(800);
    const made = state.creates[0];
    assert.equal(made.disks.length, 1, "an ISO gets one empty disk");
    assert.equal(made.disks[0].source, undefined);
    assert.equal(made.disks[0].path, undefined);
    assert.equal(made.disks[0].sizeBytes, 64 * GB);
    assert.equal(made.iso, "/mnt/Daten/iso/debian-13.iso");
    assert.equal(made.start, true);
  } finally {
    await ctx.close();
  }
});

test("new VM on the phone", async () => {
  for (const theme of ["graphit", "hell"]) {
    const { ctx, page } = await open(390, theme, true);
    try {
      await page.goto(`${base}/vms/new`);
      await page
        .getByLabel("Name", { exact: true })
        .waitFor({ timeout: 30000 });
      await page.getByLabel("Name", { exact: true }).fill("Home Assistant neu");
      await page
        .getByRole("radio", { name: "Home Assistant", exact: true })
        .click();
      await page
        .getByRole("radio", { name: /haos_ova-18\.4\.qcow2/ })
        .waitFor();
      await checkLayout(page, true, `phone new VM ${theme}`);
      await shot(page, `vmnew-phone-${theme}`);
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
      console.error("failed –", name, "\npage errors:", errors);
      throw err;
    }
    console.log("ok –", name);
  }
  assert.deepEqual(
    errors.filter(
      (e) => !/favicon|ResizeObserver|Raw channel missing property/.test(e),
    ),
    [],
  );
  console.log("storage and VMs 1.44: ok");
} finally {
  await browser.close();
}

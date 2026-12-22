// Runs the UI checks (scripts/test-ui-*.mjs) and says what passed.
//
//   node scripts/test-ui-all.mjs [options] [name …]
//     --group chromium,webkit,titand   which groups (default: chromium)
//     --shard 2/3    only this part; the parts are balanced by the times in
//                    scripts/test-ui-times.json
//     --jobs 2       how many checks at a time (default 1)
//     --out DIR      pictures and logs, one folder per check (default out/ui)
//     --dist DIR     the built UI (default backend/internal/webui/dist)
//     --titand FILE  titand with that UI (default backend/bin/titand)
//     --keep         keep the output of checks that passed, too
//     --times        write the measured times back into test-ui-times.json
//     --list         show the groups and stop; --check only compares the list
// Names (without test-ui- and .mjs) run just these checks, whatever their
// group; so a quarantined one can be tried again.
//
// Every check is a process of its own with its own web server, output folder
// and time limit. A check that fails runs once more; one that passes only
// then is reported as "wacklig" – it does not fail the run, but it is never
// silently green. The checks bring their own answers of the API; a request
// they do not answer gets a 500 from here and is noted in the log, nothing
// reaches a NAS. PLAYWRIGHT_MODULE=/abs/playwright/index.mjs as for the
// checks themselves.
//
// Chromium drops its requests whenever an address of the machine changes, so
// checks fail at random where a router announces IPv6 prefixes all the time.
// A network with nothing but localhost keeps that away:
//   unshare --map-current-user --keep-caps -n sh -c \
//     'ip link set lo up && node scripts/test-ui-all.mjs …'
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { appendFileSync, createWriteStream, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { mkdir, readFile, rm, stat } from "node:fs/promises";
import { createServer } from "node:http";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";
import { serveUI } from "./notes-preview-static.mjs";

const scripts = dirname(fileURLToPath(import.meta.url));
const root = resolve(scripts, "..");
const timesFile = join(scripts, "test-ui-times.json");

// --- The list ----------------------------------------------------------------
// Every scripts/test-ui-*.mjs stands here exactly once. A new file that does
// not is an error: a check nobody runs is worth nothing.

/** The built UI in Chromium with the answers of the API in the check itself. */
const CHROMIUM = `
  023 060 061 178 179 180 181 182 account-delete activity appearance appform
  cluster completion content-search contrast copy-confirmation copy-review
  danger-zones desktop desktop-125 direct disk-sleep-times disk-swap returned-disk dock-clear
  docker-146 docker-open-width docker-open-with docker-resources docker-table
  docker-window-width drive-format drive-transfers files-143 files-side-151
  firewall fixes-147 ha-connections ha-storage hints-cd
  hwcheck-unclassified intel-gpu iphone-setup kalender kalender-113
  kalender-115 kontakte-113 kontakte-115 large-copy lock
  login-appearance login-picker logs-harmless mail mail-113 mcp-user
  memory-images menubar mobile-settings-124 netbird nordlicht-desktop-apps
  nordlicht-fachansichten nordlicht-programs nordlicht-settings
  nordlicht-workspace notizen-156 nvidia-choice nvr nvr-live nvr-phone offline
  operations phone phone-fileviews phone-gestures phone-glass-148 phone-home
  phone-home-link phone-tones-151 phone-vm phone-zoom plugin-recommendations
  plugins power proxy pwa quickactions quicklook reliability-123 schedule
  scripts settings-147 settings-151 settings-home settings-nav share-quotas
  sprache-152 storage-analysis storage-vms-144 systemdata taskmanager
  teilen-149 temperature-alarms tmail-112 uas-mqtt update-interval updates
  url-download viewer vm-create vm-layout vms windows word-breaks workflows
`;
/** The same in WebKit, the engine of Safari and of every iPhone browser. */
const WEBKIT = `
  nordlicht nordlicht-cluster nordlicht-home notes-document notes-lock-drafts
  notes-workspace office-selection
`;
/** Against a real `titand -dev` with a throwaway configuration of its own. */
const TITAND = `crawl pim-visibility`;
/** Needs something this script cannot bring; run by hand. */
const MANUAL = {
  "desktop-inventory": "Bestandsaufnahme mit Bildern, kein Prüfergebnis; braucht titand -dev",
  "desktop-upgrade": "braucht ein zweites, älteres titand als Ausgangspunkt",
  "measure-kalender": "Messung ohne Prüfung",
  "measure-kontakte": "Messung ohne Prüfung",
  "measure-mail-requests": "Messung ohne Prüfung",
  "nordlicht-dialog-inventory": "gibt eine Liste aus, prüft nichts",
  "notes-print": "braucht scripts/notes-device-preview.mjs und Poppler",
  "office-native": "braucht die gebauten Office-Programme und titand (TITAND_BIN, UI_OFFICE_PACKAGES)",
  webapps: "lädt die gebauten Web-Programme von GitHub",
  "webapp-focus": "lädt T-PDF für das Web von GitHub",
};
/** Not run for now, each with its reason; visible in every summary. */
const QUARANTINE = {
  "ha-via": "die Wahl zwischen API und MCP ist mit Kyce seit 10.12.2026 ausgeblendet (web/src/lib/kyce/visible.ts)",
  kyce: "Kyce ist seit 10.12.2026 ausgeblendet (web/src/lib/kyce/visible.ts)",
  "kyce-apps": "Kyce ist seit 10.12.2026 ausgeblendet (web/src/lib/kyce/visible.ts)",
};
/** Used by the checks, no checks themselves. */
const HELPERS = `
  all fixtures kalender-fixtures kontakte-fixtures mail-fixtures notes-fixture
  nvr-fixtures office-server rfb-peer kontakte
`;
/** Seconds for one try; LIMIT for all others. */
const LIMIT = 300;
// crawl: every page and every button, 8:37 on GitHub in December 2026.
const LIMITS = { 181: 900, crawl: 1500, "docker-146": 900, windows: 900 };

const words = (text) => text.trim().split(/\s+/);
export const groups = {
  chromium: words(CHROMIUM),
  webkit: words(WEBKIT),
  titand: words(TITAND),
  manual: Object.keys(MANUAL),
  quarantine: Object.keys(QUARANTINE),
  helper: words(HELPERS),
};

/** What is wrong with the list: files not on it, names twice, names without a file. */
export function listProblems(files, lists = groups) {
  const present = files
    .map((name) => /^test-ui-(.+)\.mjs$/.exec(name)?.[1])
    .filter(Boolean);
  const listed = Object.values(lists).flat();
  return [
    ...present
      .filter((name) => !listed.includes(name))
      .map((name) => `scripts/test-ui-${name}.mjs steht in keiner Gruppe von scripts/test-ui-all.mjs`),
    ...listed
      .filter((name, i) => listed.indexOf(name) !== i)
      .map((name) => `${name} steht mehrfach in der Liste`),
    ...listed
      .filter((name) => !present.includes(name))
      .map((name) => `${name} steht in der Liste, aber scripts/test-ui-${name}.mjs fehlt`),
  ];
}

/** The names of part index (from 1) of count, the longest checks first to the
 * part with the least to do. Unmeasured checks count like a middling one. */
export function shard(names, index, count, times) {
  const known = names.map((n) => times[n]).filter((t) => t > 0).sort((a, b) => a - b);
  const middle = known[Math.floor(known.length / 2)] ?? 30;
  const cost = (name) => times[name] || middle;
  const parts = Array.from({ length: count }, () => ({ sum: 0, names: [] }));
  for (const name of [...names].sort((a, b) => cost(b) - cost(a) || (a < b ? -1 : 1))) {
    const part = parts.reduce((least, p) => (p.sum < least.sum ? p : least));
    part.names.push(name);
    part.sum += cost(name);
  }
  return parts[index - 1].names;
}

// --- One check ---------------------------------------------------------------

// These narrow a check or write elsewhere: a leftover in the caller's shell
// must not turn a run into half a run.
const FOREIGN =
  /^(UI_|README_SCREENSHOTS$|WINDOWS_|CONTRAST_|MEASURE_|SETTINGS_|PIM_|FOCUS_|MODES$|ENGINE$|BROWSER_ENGINE$|DOCKER_ONLY$|PREVIEW$|PROBE$|PUBLISHED_UI_DIR$|VIEWER_PICTURE$|LIVE_SECONDS$)/;

function environment(dir, url, extra) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !FOREIGN.test(name)));
  const shots = join(dir, "shots");
  return {
    ...env,
    UI_URL: url,
    TMPDIR: join(dir, "tmp"),
    // Each check names its folder for pictures in its own way.
    ...Object.fromEntries(
      ["UI_OUTPUT", "UI_SHOTS", "SHOTS", "SHOT_DIR", "NVR_SHOTS", "SYSDATA_SHOTS", "VMDISK_SHOTS", "WAKE_SHOTS", "SETTINGS_NAV_SHOTS"].map(
        (name) => [name, shots],
      ),
    ),
    ...extra,
  };
}

const listen = (server) =>
  new Promise((done, failed) => {
    server.once("error", failed);
    server.listen(0, "127.0.0.1", () => done(`http://127.0.0.1:${server.address().port}`));
  });

/** The built UI as titand serves it: every unknown path is index.html. */
async function staticServer(dist, log) {
  const server = createServer((req, res) => {
    const { pathname } = new URL(req.url, "http://ui.invalid");
    if (/^\/(api|webapps|dav|\.well-known)\//.test(pathname)) {
      log.write(`[server] unanswered by the check: ${req.method} ${pathname}\n`);
      res.writeHead(500, { "Content-Type": "text/plain" });
      return res.end("no NAS behind the UI checks");
    }
    void serveUI(dist, req, res);
  });
  const url = await listen(server);
  return {
    url,
    env: {},
    async close() {
      server.closeAllConnections();
      await new Promise((done) => server.close(done));
    },
  };
}

/** A development titand with an empty configuration (it changes no disks). */
async function titandServer(binary, dir, log, name) {
  const probe = createServer();
  const url = await listen(probe);
  await new Promise((done) => probe.close(done));
  const config = join(dir, "config");
  await rm(config, { recursive: true, force: true });
  await mkdir(join(config, "users"), { recursive: true });
  const daemon = spawn(binary, ["-dev", "-config", config, "-dev-listen", new URL(url).host], {
    stdio: ["ignore", "pipe", "pipe"],
  });
  const output = createWriteStream(join(dir, "titand.log"));
  daemon.stdout.pipe(output, { end: false });
  daemon.stderr.pipe(output, { end: false });
  const ended = new Promise((done) => daemon.once("close", done));
  const close = async () => {
    if (daemon.exitCode === null) daemon.kill("SIGTERM");
    await ended;
    output.end();
  };
  try {
    for (let i = 0; ; i++) {
      if (daemon.exitCode !== null || i === 150) throw Error("titand -dev does not answer, see titand.log");
      if ((await fetch(url + "/api/v1/session").catch(() => null))?.ok) break;
      await new Promise((done) => setTimeout(done, 200));
    }
    const env = {};
    if (name !== "pim-visibility") {
      // pim-visibility sets the first account up itself.
      const password = randomBytes(16).toString("hex");
      const res = await fetch(url + "/api/v1/setup", {
        method: "POST",
        headers: { "Content-Type": "application/json", Origin: url },
        body: JSON.stringify({ name: "crawler", password }),
      });
      if (!res.ok) throw Error(`setup of titand -dev: ${res.status}`);
      env.UI_LOGIN = `crawler:${password}`;
    }
    log.write(`[server] titand -dev on ${url}\n`);
    return { url, env, close };
  } catch (error) {
    await close();
    throw error;
  }
}

/** Ends a check with everything it started (browsers, servers of its own). */
function killGroup(child) {
  try {
    process.kill(-child.pid, "SIGKILL");
  } catch {
    // Gone already.
  }
}

async function attempt(name, dir, options) {
  await rm(dir, { recursive: true, force: true });
  await mkdir(join(dir, "shots"), { recursive: true });
  await mkdir(join(dir, "tmp"), { recursive: true });
  const log = createWriteStream(join(dir, "log.txt"));
  const started = Date.now();
  const done = async (ok, note = "") => {
    await new Promise((end) => log.end(end));
    return { ok, note, seconds: (Date.now() - started) / 1000 };
  };
  let server;
  try {
    server = groups.titand.includes(name)
      ? await titandServer(options.titand, dir, log, name)
      : await staticServer(options.dist, log);
  } catch (error) {
    log.write(String(error) + "\n");
    return done(false, String(error.message));
  }
  try {
    const child = spawn(process.execPath, [join(scripts, `test-ui-${name}.mjs`)], {
      cwd: root,
      env: environment(dir, server.url, server.env),
      stdio: ["ignore", "pipe", "pipe"],
      detached: true, // a process group of its own, to end it as a whole
    });
    running.add(child);
    child.stdout.pipe(log, { end: false });
    child.stderr.pipe(log, { end: false });
    const limit = LIMITS[name] ?? LIMIT;
    let late = false;
    const timer = setTimeout(() => {
      late = true;
      killGroup(child);
    }, limit * 1000);
    const [code, signal] = await new Promise((ended) => {
      child.once("error", () => ended([1, null]));
      child.once("exit", (...how) => ended(how));
    });
    clearTimeout(timer);
    killGroup(child);
    running.delete(child);
    if (late) return done(false, `nach ${limit} s abgebrochen`);
    return done(code === 0, code === 0 ? "" : signal ? `beendet durch ${signal}` : `Exit-Code ${code}`);
  } finally {
    await server.close();
    await rm(join(dir, "tmp"), { recursive: true, force: true });
    await rm(join(dir, "config"), { recursive: true, force: true });
  }
}

const running = new Set();

async function check(name, options) {
  const dir = join(options.out, name);
  const first = await attempt(name, dir, options);
  if (first.ok) {
    if (!options.keep) await rm(dir, { recursive: true, force: true });
    return { name, state: "ok", seconds: first.seconds, note: "" };
  }
  // The log and the pictures of the first try stay; the second gets its own.
  const again = await attempt(name, dir + ".2", options);
  return again.ok
    ? { name, state: "flaky", seconds: again.seconds, note: `erst im zweiten Versuch (zuerst ${first.note})` }
    : { name, state: "failed", seconds: again.seconds, note: again.note };
}

// --- The run -----------------------------------------------------------------

const SIGN = { ok: "bestanden", flaky: "WACKLIG", failed: "GESCHEITERT" };

function summary(results, seconds) {
  const of = (state) => results.filter((r) => r.state === state);
  const lines = [
    `### UI-Prüfungen: ${of("ok").length} bestanden, ${of("flaky").length} wacklig, ${of("failed").length} gescheitert (${Math.round(seconds)} s)`,
    "",
  ];
  for (const state of ["failed", "flaky"])
    for (const r of of(state)) lines.push(`- **${SIGN[state]}** \`test-ui-${r.name}\`: ${r.note}`);
  for (const [name, reason] of Object.entries(QUARANTINE))
    lines.push(`- in Quarantäne, nicht gelaufen: \`test-ui-${name}\`: ${reason}`);
  return lines.join("\n") + "\n";
}

async function main() {
  const { values, positionals } = parseArgs({
    allowPositionals: true,
    options: {
      group: { type: "string", default: "chromium" },
      shard: { type: "string", default: "1/1" },
      jobs: { type: "string", default: "1" },
      out: { type: "string", default: join(root, "out/ui") },
      dist: { type: "string", default: join(root, "backend/internal/webui/dist") },
      titand: { type: "string", default: join(root, "backend/bin/titand") },
      keep: { type: "boolean", default: false },
      times: { type: "boolean", default: false },
      list: { type: "boolean", default: false },
      check: { type: "boolean", default: false },
    },
  });
  const problems = listProblems(readdirSync(scripts));
  if (problems.length) {
    console.error(problems.join("\n"));
    return 2;
  }
  if (values.check) return 0;
  if (values.list) {
    for (const [group, names] of Object.entries(groups)) {
      console.log(`${group} (${names.length})`);
      for (const name of names) console.log(`  ${name}${MANUAL[name] || QUARANTINE[name] ? `: ${MANUAL[name] || QUARANTINE[name]}` : ""}`);
    }
    return 0;
  }
  const part = /^([1-9]\d*)\/([1-9]\d*)$/.exec(values.shard)?.slice(1).map(Number);
  const jobs = Number(values.jobs);
  const wanted = values.group.split(",");
  const wrong = [...wanted.filter((g) => !groups[g] || g === "helper" || g === "manual"), ...positionals.filter((n) => !Object.values(groups).flat().includes(n))];
  if (!part || part[0] > part[1] || !Number.isInteger(jobs) || jobs < 1 || wrong.length) {
    console.error(`unbekannt oder ungültig: ${wrong.join(", ") || "--shard oder --jobs"}`);
    return 2;
  }
  const times = JSON.parse(readFileSync(timesFile, "utf8"));
  const names = shard(positionals.length ? positionals : wanted.flatMap((g) => groups[g]), ...part, times);
  const options = { ...values, out: resolve(values.out), dist: resolve(values.dist), titand: resolve(values.titand) };
  if (names.some((n) => !groups.titand.includes(n))) await stat(join(options.dist, "index.html"));
  if (names.some((n) => groups.titand.includes(n))) await stat(options.titand);
  await mkdir(options.out, { recursive: true });
  console.log(`${names.length} Prüfungen, Teil ${values.shard}, ${jobs} gleichzeitig`);
  const started = Date.now();
  const results = [];
  const queue = [...names];
  await Promise.all(
    Array.from({ length: jobs }, async () => {
      for (let name; (name = queue.shift()); ) {
        const result = await check(name, options);
        results.push(result);
        console.log(`${SIGN[result.state].padEnd(12)}${name} (${result.seconds.toFixed(1)} s)${result.note ? " – " + result.note : ""}`);
        if (result.state === "ok") continue;
        const log = await readFile(join(options.out, name + (result.state === "failed" ? ".2" : ""), "log.txt"), "utf8");
        console.log(log.trimEnd().split("\n").slice(-25).map((line) => "    " + line.slice(0, 400)).join("\n"));
        if (process.env.GITHUB_ACTIONS)
          console.log(`::${result.state === "failed" ? "error" : "warning"} file=scripts/test-ui-${name}.mjs::${SIGN[result.state]}: ${result.note}`);
      }
    }),
  );
  const text = summary(results, (Date.now() - started) / 1000);
  console.log("\n" + text);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
  writeFileSync(join(options.out, `results-${part.join("-")}.json`), JSON.stringify(results, null, 2) + "\n");
  if (values.times) {
    for (const r of results) if (r.state !== "failed") times[r.name] = Math.ceil(r.seconds);
    const sorted = Object.fromEntries(Object.entries(times).filter(([n]) => Object.values(groups).flat().includes(n)).sort(([a], [b]) => (a < b ? -1 : 1)));
    writeFileSync(timesFile, JSON.stringify(sorted, null, 2) + "\n");
  }
  return results.some((r) => r.state === "failed") ? 1 : 0;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  for (const signal of ["SIGINT", "SIGTERM"])
    process.on(signal, () => {
      for (const child of running) killGroup(child);
      process.exit(130);
    });
  process.exitCode = await main();
}

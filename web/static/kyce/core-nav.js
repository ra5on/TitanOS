// Core navigation: theme, state reload and prefs, the tab bar, switching tabs and agents.
"use strict";
const fmt = (n) =>
  new Date(n).toLocaleString("de-DE", {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  });
const gb = (n) => (n / 1e9).toFixed(2).replace(".", ",") + " GB";
const darkMode = matchMedia("(prefers-color-scheme:dark)");
function theme() {
  setTimeout(widgetFigure, 600); // also at start: the widget gets the current figure
  const p = S.prefs,
    d =
      p.appearance === "night" || (p.appearance !== "day" && darkMode.matches);
  document.body.classList.toggle("night", d);
  document.body.classList.toggle("reduced", !!p.reduced || p.motion === "off");
  document.body.classList.toggle("calm", p.motion === "calm");
  document.body.classList.toggle("accent-icons", !!p.accentIcons);
  // Chat design, independent of colour scheme and motion.
  document.body.dataset.style = p.style || "klar";
  let color = p.accent || "#149bf3",
    rgb = [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16));
  document.body.style.setProperty("--accent", color);
  // Overlay card: how much of the app behind shows through (Darstellung → Overlay).
  document.body.style.setProperty("--quick-solid", 100 - Math.max(0, Math.min(70, p.overlayGlass ?? 0)) + "%");
  const light = rgb[0] * 0.22 + rgb[1] * 0.68 + rgb[2] * 0.1 > 143;
  document.body.style.setProperty("--on", light ? "#131a28" : "white");
  // Filled buttons with white text: a light accent (the default blue) is darkened just enough
  // for 4.5:1, so button labels stay readable; the hue stays the same.
  const lum = (c) => c.map((v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0);
  let solid = rgb;
  for (let k = 0; !light && k < 12 && 1.05 / (lum(solid) + 0.05) < 4.6; k++) solid = solid.map((v) => v * 0.93);
  document.body.style.setProperty("--accent-solid", "rgb(" + solid.map(Math.round).join(" ") + ")");
  api("theme", { dark: d });
}
darkMode.onchange = () => {
  if (S) {
    theme();
    presence();
  }
};
async function sync() {
  S = await api("state");
  S.agents.sort(
    (a, b) =>
      Number(!!b.star) - Number(!!a.star) || a.name.localeCompare(b.name),
  );
  if (!agent()) owner = agent(S.prefs.current)?.id || S.agents[0].id;
  theme();
  drawBar();
}
// The home screen widget shows the user's own figure (shape, colour, gradient): drawn here like
// the small figures in the app and handed over as a picture whenever it changes.
let figureSent = "";
function widgetFigure() {
  try {
    const a = agent();
    if (!a || document.body.classList.contains("quick")) return;
    const cv = document.createElement("canvas");
    Motion.small(cv, a, !!S.prefs.gradient);
    const png = cv.toDataURL("image/png");
    if (png === figureSent) return;
    figureSent = png;
    api("widgetFigure", { png }).catch(() => {});
  } catch (e) {}
}
async function reload() {
  await sync();
  await refresh();
  widgetFigure();
  if (tab) {
    const y = pane.scrollTop;
    await renderPane();
    pane.scrollTop = y;
  }
}
async function prefs(changes) {
  const receipt = await api("prefs", {...changes, _rev: S.prefs._rev || ""});
  if (receipt?.rev) S.prefs._rev = receipt.rev;
  Object.assign(S.prefs, changes);
  theme();
  presence();
  widgetFigure();
}
function drawBar() {
  const pick = btn("", agentsPicker, "plain agent");
  pick.append(make("span", "truncate", agent().name), glyph("down"));
  // Wide window with the rail folded away: the same button brings it back.
  const folded = wide() && document.body.classList.contains("railfolded");
  const menuButton = folded
    ? ico("sidebar", "Seitenleiste ausklappen", () => foldRail(false))
    : ico("menu", "Menü öffnen", () => openDrawer());
  // In a wide window the menu is a column beside the chat; no button for it.
  bar.replaceChildren(
    ...(wide() && !folded ? [] : [menuButton]),
    [0, 2].includes(tab) ? pick : make("h1", "", labels[tab]),
    make("span", "grow"),
  );
  if (!tab && S.links.some(l => l.id === "titan" && l.state === "paired") && !document.body.classList.contains("quick"))
    bar.append(btn("TitanOS", () => api("openNAS"), "plain"));
  if (!tab) bar.append(ico("edit", "Neues Gespräch", newChat));
  if (tab === 1) bar.append(ico("plus", "Agent erstellen", () => editAgent()));
  // Settings live in the menu (☰); only the settings page itself gets a close button here.
  if (tab === 4) bar.append(ico("x", "Zurück", () => go(0)));
  badges();
  reading();
}
function badges() {
  bar.firstChild?.classList.toggle(
    "alert",
    !wide() && (jobs.some((j) => j.status === "waiting") || S.facts.length > 0),
  );
  if (wide() && S) buildRail();
  if (menuShown()) updateThreads();
}
function go(n) {
  if (n !== 0 && document.body.classList.contains("quick"))
    return api("expand", { owner, thread });
  if (tab === 0 && n !== 0) endLive();
  if (drawer.open) drawer.close();
  const old = tab;
  if (old) panePos.set(old, pane.scrollTop);
  tab = n;
  chat.hidden = n !== 0;
  pane.hidden = n === 0;
  pane.scrollTop = 0;
  expanded = 0;
  drawBar();
  if (n) {
    let y = panePos.get(n) || 0;
    const draw = safe(renderPane)();
    if (n === 2)
      draw.then(() => {
        if (tab === n && !pane.scrollTop) pane.scrollTop = y;
      });
    else pane.scrollTop = y;
  } else {
    compose();
    presence();
    scrollEnd();
  }
  if (old !== n) move(n ? pane : chat, old > n ? -28 : 28);
}
async function renderPane() {
  if (tab === 1) team();
  if (tab === 2) await documents();
  if (tab === 3) tasks();
  if (tab === 4) settings();
}
async function switchTo(id, conversation) {
  endLive();
  owner = id;
  more = 0;
  mode = "";
  pending = null;
  recent = [];
  follow = true;
  if (photo) {
    api("remove", { kind: "photo", id: photo });
    photo = "";
  }
  entry.value = "";
  fit();
  thread = await api("thread", { owner, value: conversation });
  await prefs({ current: owner });
  close();
  drawBar();
  compose();
  await refresh();
  if (tab) await renderPane();
}
async function refresh() {
  if (checking) {
    again = true;
    return;
  }
  checking = true;
  try {
    do {
      again = false;
      let id = owner,
        selected = thread;
      let [list, own] = await Promise.all([
        api("jobs"),
        api("conversation", { owner: id, thread: selected }),
      ]);
      if (owner !== id || thread !== selected) {
        again = true;
        continue;
      }
      let done = list.some(
        (j) =>
          j.kind !== "chat" &&
          !open(j) &&
          !jobs.some((x) => x.id === j.id && x.status === j.status),
      );
      for (const j of list)
        if (
          j.kind === "download" &&
          j.status === "error" &&
          jobs.some((old) => old.id === j.id && open(old))
        )
          tell(j.question + " · " + j.progress);
      jobs = list;
      recent = own;
      // A job running elsewhere shows here too; jobs that run side by side (TitanOS) stay in
      // their own conversation.
      const extra = list.filter(
        (j) => j.owner === owner && open(j) && !j.parallel && !own.some((x) => x.id === j.id),
      );
      for (let j of extra) recent.push(await api("job", { id: j.id }));
      for (let k = 1; k <= more; k++)
        recent.push(
          ...(await api("conversation", {
            owner: id,
            thread: selected,
            offset: k * 45,
          })),
        );
      if (owner !== id || thread !== selected) {
        again = true;
        continue;
      }
      if (done) await sync();
      pending = recent.find((j) => open(j) && j.kind === "chat" && !j.parallel);
      badges();
      renderChat();
      if (tab === 3) tasks();
      if (tab === 2 && done) await documents();
      if (detail) await fillJob(detail);
      if (awaitJob) {
        let j = recent.find((k) => k.id === awaitJob);
        if (j && !open(j)) {
          awaitJob = "";
          if (speech && j.status === "done") await speak(j.answer);
          else if (speech) endLive();
        }
      }
    } while (again);
  } finally {
    checking = false;
  }
}
// Menu → Agenten: every agent with model and team, editing and a new one.
function agentsManage() {
  sheet("Agenten");
  C.append(sub("Jeder Agent hat eigenes Wissen, Modell, Rechte und Träumen. Tippen zum Bearbeiten, „Wechseln“ für den Chat."));
  for (const a of S.agents) {
    const row_ = item(
      mini(a),
      a.name + (a.id === owner ? " · aktiv" : ""),
      (a.star ? "Favorit · " : "") + (model(a)?.name || "Kein Modell") + (a.links?.length ? " · " + a.links.length + " im Team" : ""),
      () => editAgent(a, agentsManage),
    );
    C.append(row_);
    if (a.id !== owner)
      C.append(btn("Zu " + a.name + " wechseln", async () => (close(), switchTo(a.id)), "plain small-action", "chat"));
  }
  action("Agent erstellen", () => editAgent(null, agentsManage));
}
function agentsPicker() {
  sheet("Agent wählen");
  for (const a of S.agents)
    C.append(
      item(
        mini(a),
        a.name,
        (a.star ? "Favorit · " : "") + (model(a)?.name || "Kein Modell"),
        () => switchTo(a.id),
      ),
    );
  action("Agent erstellen", () => editAgent());
}

// A swipe to the right on a side page goes one page back (not on sliders or the colour wheel).
{
  let sx = 0,
    sy = 0,
    ok = false;
  modal.addEventListener("pointerdown", (e) => {
    sx = e.clientX;
    sy = e.clientY;
    ok = !e.target.closest?.("input, textarea, .wheel, .scene-chips, .chart, canvas");
  });
  modal.addEventListener("pointerup", (e) => {
    if (ok && modal.classList.contains("side") && e.clientX - sx > 90 && Math.abs(e.clientY - sy) < 60) close(true);
  });
}

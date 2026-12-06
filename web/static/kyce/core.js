// Core: bridge to Java (api, receive) and shared state. Loads right after motion.js and icons.js;
// every other script builds on it. Building blocks: core-ui.js; sheets: core-sheet.js; theme and
// navigation between the tabs: core-nav.js.
"use strict";
const $ = (s) => document.querySelector(s),
  make = (tag, cls = "", ...c) => {
    let e = document.createElement(tag);
    if (cls) e.className = cls;
    e.append(...c.filter((x) => x != null));
    return e;
  };
const bar = $("#bar"),
  chat = $("#chat"),
  pane = $("#pane"),
  feed = $("#messages"),
  entry = $("#entry"),
  modal = $("#panel"),
  C = $("#content"),
  foot = $("#panelFoot"),
  drawer = $("#drawer"),
  toast = $("#toast");
const live = Motion.mount($("#avatar")),
  callbacks = new Map(),
  uid = () => crypto.randomUUID?.() || Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2, "0")).join("");
let serial = 0,
  S,
  owner,
  thread = "",
  tab = 0,
  mode = "",
  sharedText = "",
  photo = "",
  speech = false,
  mic = false,
  talking = false,
  awaitJob = "",
  video,
  returnable = false;
let recent = [],
  jobs = [],
  pending,
  detail = "",
  preview,
  backPanel,
  later,
  checking = false,
  again = false,
  more = 0,
  expanded = 0;
const labels = ["Chat", "Agenten", "Wissen", "Aufträge", "Einstellungen"],
  scenes = [
    "Bereit",
    "Zuhören",
    "Denken",
    "Delegieren",
    "Recherche",
    "Tippen",
    "Freigabe",
    "Fertig",
    "Träumen",
  ];
const statusText = {
  queued: "Wartet",
  running: "Läuft",
  waiting: "Freigabe",
  done: "Erledigt",
  cancelled: "Gestoppt",
  error: "Fehler",
};
// Shared tables, used by several scripts.
const tones = [
  "#544cf2",
  "#ff915c",
  "#3ed4b8",
  "#539af8",
  "#e972aa",
  "#353d50",
];
const modeNames = {
  "": "Automatisch",
  search: "Websuche",
  deep: "Deep Research",
  photo: "KI-Bildbearbeitung",
};
const agent = (id = owner) => S.agents.find((v) => v.id === id),
  model = (a = agent()) => S.models.find((x) => x.id === a?.model);
const open = (j) => ["queued", "running", "waiting"].includes(j.status);
const short = (v = "", n = 60) => (v.length > n ? v.slice(0, n - 1) + "…" : v);
function api(method, value = {}) {
  return new Promise((resolve, reject) => {
    let n = ++serial;
    callbacks.set(n, { resolve, reject });
    Kyce.call(n, method, JSON.stringify(value));
  });
}
const safe =
  (fn) =>
  (...args) => {
    try {
      return Promise.resolve(fn(...args)).catch((e) => tell(e.message));
    } catch (e) {
      tell(e.message);
    }
  };
function tell(text) {
  (modal.open ? modal : document.body).append(toast);
  toast.hidden = false;
  toast.textContent = text;
  clearTimeout(later);
  later = setTimeout(() => (toast.hidden = true), 4100);
}
window.receive = safe(async ({ type, value: v }) => {
  if (type === "reply") {
    let r = callbacks.get(v.n);
    callbacks.delete(v.n);
    if (!r) return;
    v.error ? r.reject(new Error(v.error)) : r.resolve(v.value);
    return;
  }
  if (!S) return;
  if (type === "delta") {
    let j = recent.find(
      (x) => x.id === v.id && x.run === v.run && x.status === "running",
    );
    if (!j) return;
    Object.assign(j, v);
    let node = feed.querySelector('[data-id="' + CSS.escape(j.id) + '"]');
    if (node) {
      beforeAppend();
      renderTurn(node, j);
      presence();
      scrollEnd();
    }
    if (detail === v.id && jobAnswer) prose(jobAnswer, v.answer);
    return;
  }
  // Something changed elsewhere (a sync with TitanOS or the phone): the chat list too, not only
  // the open chat; its signature only knows running jobs.
  if (type === "change") {
    drawerSignature = "";
    return refresh();
  }
  if (type === "back") {
    if (modal.open) return close(true);
    if (drawer.open) return dismissDrawer();
    if (speech || video || talking) return endLive();
    if (tab) return go(0);
    return document.body.classList.contains("quick") ? leaveQuick() : api("exit");
  }
  if (type === "pause") {
    endLive();
    return;
  }
  if (type === "level") {
    live.level(v);
    return;
  }
  if (type === "partial" && speech) {
    entry.value = v;
    fit();
  }
  if (type === "mic" && speech) {
    mic = true;
    presence();
  }
  if (type === "speech" && speech) {
    mic = false;
    entry.value = v;
    try {
      await send();
    } catch (e) {
      endLive();
      throw e;
    }
  }
  if (type === "speechFail") {
    if (talking && !modal.open && !drawer.open) {
      sheet("Sprachausgabe");
      C.append(
        sub(
          v +
            " · Prüfe in Android, ob eine deutsche Stimme installiert und für die Offline-Nutzung verfügbar ist.",
        ),
      );
      action("Android öffnen", () => api("ttsSettings"));
    }
    endLive();
    tell(v);
  }
  if (type === "spoken") {
    talking = false;
    if (speech) await listen();
    presence();
  }
  if (type === "toast") {
    tell(v);
    return;
  }
  if (type === "titanLink") {
    // The TitanOS pairing link (QR code or "Auf diesem Handy öffnen") starts the pairing.
    go(0);
    await titan(null, v);
    return;
  }
  if (type === "sharedImage") {
    close();
    go(0);
    if (photo && photo !== v) api("remove", { kind: "photo", id: photo });
    photo = v;
    tell("Bild angehängt. Was soll ich damit machen?");
    compose();
    entry.focus();
    return;
  }
  if (type === "shared") {
    close();
    go(0);
    entry.value = v.text;
    sharedText = v.text;
    returnable = v.returnable;
    fit();
    entry.focus();
  }
  if (type === "open") {
    close();
    if (v !== "auto") {
      const j = await api("job", { id: v });
      if (j.status === "done" && j.kind === "chat")
        return jumpChat(j.owner, j.thread);
    }
    go(3);
    if (v !== "auto")
      try {
        await inspect(v);
      } catch (e) {}
  }
  if (type === "quick") {
    // Assistant overlay: a fresh conversation in a card over the current app.
    const fresh = document.body.classList.contains("quick") && !recent.length;
    document.body.classList.add("quick");
    close();
    if (drawer.open) drawer.close();
    if (!fresh) await newChat();
    $("#screenChip")?.remove();
    if (v?.screen) {
      // Off by default: screen text is someone else's content. A tap includes it, and questions
      // that point at the screen ("das", "hier", "zusammenfassen") switch it on by themselves.
      const chip = btn("Bildschirm · " + (v.app || "App"), () => {
        chip.classList.toggle("on");
        chip.dataset.set = "1";
        chip.setAttribute("aria-pressed", chip.classList.contains("on"));
      }, "chip");
      chip.id = "screenChip";
      chip.setAttribute("aria-pressed", "false");
      $("#composer").prepend(chip);
    }
    // From the home screen widget: "Frag Kyce …" opens the keyboard, the microphone listens.
    if (v?.type) setTimeout(() => entry.focus(), 120);
    if (v?.voice) setTimeout(() => startVoice(), 200);
    // A widget's question (signed in Java): asked right away.
    if (v?.ask) {
      entry.value = v.ask;
      fit();
      setTimeout(() => send().catch((e) => tell(e.message || String(e))), 150);
    }
    return;
  }
  if (type === "show") {
    // From a widget: the Home Assistant connection or the replies waiting for the user.
    close();
    if (v === "home")
      editLink(S.links.find((x) => x.id === "home") || { id: "home", type: "home", name: "Home Assistant" });
    if (v === "waiting") await waitingPage(await api("capabilities"));
    return;
  }
  if (type === "chat") {
    await jumpChat(v.owner, v.thread);
    return;
  }
  if (type === "assist") {
    close();
    go(0);
    entry.focus();
  }
});

// Same shell as Android. Only the parent owns the NAS session and the
// selected device. No connection, token or executable code in messages.
"use strict";
const nas = location.hash === "#nas";
let tickBusy = false,
  ready = false;
window.Kyce = {
  call(n, method, raw) {
    const args = JSON.parse(raw);
    if (method === "ready") ready = true;
    if (
      ["ready", "theme", "widgetFigure", "visible", "stop"].includes(method) ||
      (method === "prefs" && Object.keys(args).every((k) => ["_rev", "current"].includes(k)))
    ) {
      receive({ type: "reply", value: { n, value: true } });
      return;
    }
    if (method === "copy") {
      navigator.clipboard.writeText(args.text).then(
        () => receive({ type: "reply", value: { n, value: true } }),
        () => receive({ type: "reply", value: { n, error: "Kopieren nicht möglich" } }),
      );
      return;
    }
    parent.postMessage({ kyce: true, n, method, args }, location.origin);
  },
};
window.addEventListener("message", async (e) => {
  if (e.origin !== location.origin || e.source !== parent || !e.data?.kyce) return;
  if (e.data.people && S) {
    await safe(async () => {
      await sync();
      await peoplePage(await api("capabilities"));
    })();
    return;
  }
  if (e.data.back) {
    receive({ type: "back" });
    return;
  }
  if (e.data.tick) {
    if (tickBusy || !ready || document.hidden) return;
    tickBusy = true;
    try {
      if (!modal.open && !drawer.open && !tab && e.data.state) await sync();
      await refresh();
    } catch (e) {
      tell(e.message);
    } finally {
      tickBusy = false;
    }
    return;
  }
  if (e.data.thread) thread = e.data.thread;
  receive({ type: "reply", value: e.data });
});
if (nas) {
  const openTools = (section, id = "") => api("tools", { section, id, thread, text: entry.value });
  chooseModel = () => openTools("model");
  startVoice = () => openTools("voice");
  attachments = modes = toolsMenu = () => openTools("context");
  inspect = (id) => openTools("job", id);
  dropChat = (t) => openTools("history", t.thread);
  agentsPicker = agentsManage = editAgent = () => openTools("settings");
  projectsList = () => openTools("jobs");
  moreMenu = () => openTools("context");
  const baseGo = go;
  go = (n) => (n === 0 ? baseGo(n) : openTools(n === 3 ? "jobs" : "settings"));
  ideasFor = () => [
    ["Kalender", "Welche Termine habe ich heute?"],
    ["Kontakte", "Suche in meinen Kontakten nach "],
    ["Mail", "Zeige meine neuesten E-Mails"],
    ["Fotos", "Suche Fotos im Ordner "],
    ["Notiz", "Erstelle eine Notiz mit "],
  ];
  // Every NAS result retains its original source links, preview and token
  // in the account workspace, including approvals for nested jobs.
  const original = renderTurn;
  renderTurn = (el, j) => {
    original(el, j);
    if (!j.mirror && !el.lastChild.querySelector(".nas-detail"))
      el.lastChild.append(btn("Details und Quellen", () => inspect(j.id), "nas-detail plain"));
  };
}
if (!nas) {
  // 1.88: the phone's Kyce inside TitanOS. "TitanOS" (open the NAS) makes no
  // sense here; the TitanOS tools are in the bar of the window.
  const phoneBar = drawBar;
  drawBar = () => {
    phoneBar();
    for (const b of bar.querySelectorAll("button"))
      if (b.textContent.trim() === "TitanOS") b.remove();
  };
  const fallbackPick = pick;
  pick = async (mode, opts) => {
    if (mode !== "contact") return fallbackPick(mode, opts);
    const query = prompt("Namen im Adressbuch des Handys suchen");
    if (!query?.trim()) return;
    const hits = await api("contacts", { query });
    if (!hits.length) {
      tell("Kein passender Kontakt");
      return;
    }
    const entries = hits.map((h) => h.name + " · " + h.number);
    const which = prompt(
      "Kontakt auswählen · Nummer der Zeile eingeben\n" +
        entries.map((x, i) => i + 1 + ". " + x).join("\n"),
    );
    return entries[Number(which) - 1];
  };
}

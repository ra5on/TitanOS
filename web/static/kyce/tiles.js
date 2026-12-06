// Tiles for Android actions in the chat: what Kyce did, the state it left, and one tap for the
// obvious next step (pause, next song, light off again, volume as a slider). Battery and charts
// are in charts.js; alarm, timer, event and music start keep their confirmation card in chat.js.
"use strict";
const tileAct = async (args, label) => {
  try {
    const said = await api("tileAction", args);
    tell(label || said || "Erledigt");
  } catch (e) {
    tell(e.message);
  }
};
function tile(icon, title, detail, ...actions) {
  const card = make("div", "action-tile");
  card.append(
    make("span", "tile-icon", glyph(icon)),
    // A bare number ("40 %") is the tile's value and reads in the text colour.
    make("div", "grow", make("b", "", title), detail ? make("small", /^\d+(?:[.,]\d+)?\s?%?$/.test(detail) ? "tile-value" : "", detail) : null),
  );
  if (actions.length) card.append(make("div", "tile-actions", ...actions));
  return card;
}
const tileBtn = (icon, label, fn) => ico(icon, label, safe(fn), "tile-btn");

// Previous / play-pause / next, for every music answer.
function mediaControls() {
  let playing = true;
  const pp = tileBtn("pause", "Pause", async () => {
    await tileAct({ action: "media", key: playing ? "pause" : "play" }, playing ? "Pausiert" : "Läuft weiter");
    playing = !playing;
    pp.replaceChildren(glyph(playing ? "pause" : "play"));
    pp.ariaLabel = playing ? "Pause" : "Weiter";
  });
  return [
    tileBtn("prev", "Vorheriger Titel", () => tileAct({ action: "media", key: "previous" }, "Vorheriger Titel")),
    pp,
    tileBtn("next", "Nächster Titel", () => tileAct({ action: "media", key: "next" }, "Nächster Titel")),
  ];
}

function slider(value, onSet) {
  const r = make("input");
  r.type = "range";
  r.min = 0;
  r.max = 100;
  r.value = value;
  r.className = "tile-range";
  let timer;
  r.oninput = () => {
    clearTimeout(timer);
    timer = setTimeout(() => onSet(+r.value), 250);
  };
  return r;
}

// Gerätezustand: heat, storage, memory, network in one tile with bars.
function statusTile() {
  const card = make("div", "status-tile");
  card.append(sub("Liest den Zustand …"));
  const gbs = (b) => (b / 1e9).toFixed(1).replace(".", ",") + " GB";
  const meter = (label, used, total, text) => {
    const bar = make("div", "meter"),
      fill = make("span");
    fill.style.width = Math.min(100, Math.round((100 * used) / total)) + "%";
    bar.append(fill);
    return make("div", "meter-row", make("span", "grow", label), make("b", "", text), bar);
  };
  api("deviceStatus")
    .then((s) => {
      const heatLevel = ["normal", "leicht warm", "warm", "heiß", "sehr heiß", "kritisch", "schaltet ab"].indexOf(s.heat);
      card.replaceChildren(
        make("div", "status-head", make("span", "tile-icon heat h" + Math.max(0, heatLevel), glyph("sun")), make("div", "grow", make("b", "", "Wärme: " + s.heat), make("small", "", (s.batteryTemp ? "Akku " + String(s.batteryTemp).replace(".", ",") + " °C" : "") + (s.headroom !== undefined ? " · " + s.headroom + " % bis zur Drosselung" : "")))),
        meter("Speicher", s.storageTotal - s.storageFree, s.storageTotal, gbs(s.storageFree) + " frei von " + gbs(s.storageTotal)),
        meter("Arbeitsspeicher", s.ramTotal - s.ramFree, s.ramTotal, gbs(s.ramFree) + " frei"),
        make("div", "status-chips",
          make("span", "chip", s.network + (s.online ? " · online" : "")),
          s.bluetooth !== undefined ? make("span", "chip", "Bluetooth " + (s.bluetooth ? "an" : "aus")) : null,
          make("span", "chip", "Akku " + s.battery + " %" + (s.charging ? " · lädt" : "")),
          s.powerSave ? make("span", "chip", "Energiesparmodus") : null,
          make("span", "chip", "Android " + s.android),
        ),
        sub("Die CPU-Temperatur selbst gibt Android nur System-Apps heraus; „Wärme“ ist die Einschätzung des Systems."),
      );
    })
    .catch(() => card.replaceChildren(sub("Zustand nicht lesbar.")));
  return card;
}

function actionTile(j) {
  const did = j.deviceDone;
  if (j.status !== "done" || !did) return null;
  const on = did.on !== false;
  switch (did.action) {
    case "media":
    case "now_playing": {
      const title = did.action === "now_playing" ? (j.answer || "").replace(/^Läuft gerade: |^Pausiert: /, "") : { play: "Musik läuft", pause: "Musik pausiert", next: "Nächster Titel", previous: "Vorheriger Titel" }[did.key] || "Musik";
      return tile("speak", title, did.action === "now_playing" ? (j.answer || "").startsWith("Pausiert") ? "Pausiert" : "Läuft gerade" : "Steuern", ...mediaControls());
    }
    case "torch":
      return tile("sun", on ? "Taschenlampe an" : "Taschenlampe aus", null, btn(on ? "Ausschalten" : "Einschalten", () => tileAct({ action: "torch", on: !on }, on ? "Taschenlampe aus" : "Taschenlampe an"), "chip"));
    case "dnd":
      return tile("moon", on ? "Bitte nicht stören an" : "Bitte nicht stören aus", null, btn(on ? "Beenden" : "Einschalten", () => tileAct({ action: "dnd", on: !on }), "chip"));
    case "rotation":
      return tile("phone", on ? "Automatisch drehen an" : "Automatisch drehen aus", null, btn(on ? "Ausschalten" : "Einschalten", () => tileAct({ action: "rotation", on: !on }), "chip"));
    case "volume": {
      const stream = did.stream || "media";
      const names = { media: "Medien", ring: "Klingelton", alarm: "Wecker", notification: "Benachrichtigungen", call: "Anrufe" };
      return tile("speak", "Lautstärke " + (names[stream] || ""), did.percent + " %", slider(did.percent, (v) => tileAct({ action: "volume", percent: v, stream }, "Lautstärke " + v + " %")));
    }
    case "brightness":
      return tile("sun", "Helligkeit", did.percent + " %", slider(did.percent, (v) => tileAct({ action: "brightness", percent: v }, "Helligkeit " + v + " %")));
    case "navigate":
    case "map":
      return tile("pin", did.action === "navigate" ? "Route" : "Karte", did.query || "", btn("Erneut öffnen", () => api("geo", { url: "geo:0,0?q=" + encodeURIComponent(did.query || "") }), "chip"));
    case "status":
      return statusTile();
    case "reminder":
      return tile("bell", "Erinnerung", (j.answer || "").replace(/^Erinnerung /, ""));
    case "call":
      return tile("phone", "Anruf", did.name || did.number || "");
    case "message":
    case "whatsapp":
    case "sms":
      return did.via || did.action !== "message" ? tile("chat", "Nachricht vorbereitet", (did.name || did.number || "") + (did.text ? " · „" + short(did.text, 60) + "“" : "")) : null;
    case "location":
      return tile("pin", "Standort", (j.answer || "").split("\n")[0]);
    default:
      return null;
  }
}

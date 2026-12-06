// Core UI building blocks: buttons, list items, fields, selects, the permission editor and toggles.
"use strict";
function btn(label, fn, cls = "", icon = "") {
  let b = make("button", cls, icon ? glyph(icon) : null, label || null);
  b.type = "button";
  b.onclick = safe(fn);
  return b;
}
function ico(name, label, fn, cls = "plain") {
  let b = btn("", fn, "icon " + cls, name);
  b.setAttribute("aria-label", label);
  return b;
}
function item(icon, title, desc, fn) {
  let b = btn("", fn, "item");
  if (icon) b.append(typeof icon === "string" ? glyph(icon) : icon);
  b.append(
    make(
      "div",
      "grow",
      make("b", "", title),
      desc ? make("small", "", desc) : null,
    ),
    glyph("next"),
  );
  return b;
}
const row = (...c) => make("div", "row", ...c),
  sub = (t) => make("small", "", t),
  head = (t) => make("h3", "", t);
function mini(a) {
  let c = make("canvas", "mini");
  c.ariaHidden = "true";
  Motion.small(c, a, !!S.prefs.gradient);
  return c;
}
function field(label, value = "", type = "text", box = C) {
  let i = make(type === "area" ? "textarea" : "input");
  if (type === "area") i.rows = 4;
  else i.type = type;
  i.value = value;
  i.autocomplete = "off";
  box.append(make("label", "field", label, i));
  return i;
}
function select(label, values, value, box = C) {
  let s = make("select");
  for (let [id, t] of Object.entries(values)) s.add(new Option(t, id));
  if (value != null && Object.hasOwn(values, value)) s.value = value;
  box.append(make("label", "field", label, s));
  return s;
}
// Grouped, collapsible permissions. Tools have one rule each; every Android action can
// follow the Android default or carry its own rule (permit.device_actions).
const permGroups = [
  ["Wissen und Internet", [["knowledge", "Eigenes Wissen lesen"], ["web", "Internetrecherche und Wetter"]]],
  [
    "E-Mail",
    [
      ["mail_read", "Lesen"],
      ["mail_send", "Senden"],
      ["device:email", "Entwurf öffnen"],
    ],
  ],
  [
    "Nachrichten und Telefon",
    [
      ["device:call", "Direkt anrufen"],
      ["device:contact_find", "Nummern suchen"],
      ["device:contact_add", "Kontakt speichern"],
      ["device:reply", "Auf Benachrichtigungen antworten"],
      ["device:call_answer", "Anruf annehmen"],
      ["device:call_end", "Auflegen"],
      ["device:notifications", "Benachrichtigungen lesen"],
      ["device:notifications_clear", "Benachrichtigungen entfernen"],
      ["device:message", "Nachricht an Kontakt"],
      ["device:whatsapp", "WhatsApp-Entwurf"],
      ["device:sms", "SMS-Entwurf"],
      ["device:dial", "Nummer wählen"],
      ["device:contacts", "Kontakte öffnen"],
      ["device:contact", "Kontakt anlegen"],
      ["device:share", "Text teilen"],
    ],
  ],
  [
    "Medien",
    [
      ["device:play", "Musik abspielen"],
      ["device:now_playing", "Was läuft gerade?"],
      ["device:spotify", "Spotify"],
      ["device:youtube", "YouTube"],
      ["device:media", "Wiedergabe steuern"],
      ["device:volume", "Medienlautstärke"],
    ],
  ],
  [
    "Zeit und Termine",
    [
      ["device:alarm", "Wecker stellen"],
      ["device:alarms", "Wecker anzeigen"],
      ["device:alarm_dismiss", "Wecker beenden"],
      ["device:alarm_snooze", "Schlummern"],
      ["device:timer", "Timer"],
      ["device:timer_dismiss", "Timer beenden"],
      ["device:reminder", "Erinnerung"],
      ["device:agenda", "Termine lesen"],
      ["device:event", "Termin eintragen"],
      ["device:event_move", "Termin verschieben"],
      ["device:event_delete", "Termin löschen"],
      ["device:schedule", "Einplanen"],
      ["device:calendar", "Termin vorbereiten"],
      ["device:meeting", "Meeting beitreten"],
    ],
  ],
  [
    "Orte und Browser",
    [
      ["device:location", "Standort"],
      ["device:map", "Karte"],
      ["device:navigate", "Navigation"],
      ["device:browser", "Browser"],
      ["device:chrome", "Chrome"],
      ["device:search", "Suche im Browser"],
    ],
  ],
  [
    "Gerät",
    [
      ["device:torch", "Taschenlampe"],
      ["device:battery", "Akku lesen"],
      ["device:dnd", "Bitte nicht stören"],
      ["device:focus", "Schlaf- und Fokusmodus"],
      ["device:brightness", "Helligkeit"],
      ["device:screen_timeout", "Display-Timeout"],
      ["device:rotation", "Automatisch drehen"],
      ["device:ringer", "Klingelmodus"],
      ["device:clipboard", "Zwischenablage"],
      ["device:camera", "Kamera"],
      ["device:video", "Video"],
      ["device:settings", "Einstellungsseiten"],
      ["device:launch", "Apps öffnen"],
    ],
  ],
  ["Smart Home", [["home_read", "Lesen"], ["home_call", "Steuern"]]],
  ["MCP", [["mcp_list", "Werkzeuge anzeigen"], ["mcp_call", "Werkzeuge ausführen"]]],
  ["Team", [["delegate", "Aufgaben weitergeben"]]],
];
const ruleNames = { deny: "Nie", ask: "Nachfragen", allow: "Automatisch" };
// Inline segmented choice instead of a native picker. Looks like a select to the caller:
// .value, change events (bubbling), and .note for a hint line under the label.
function segmented(label, values, value, box = C) {
  const wrap = make("div", "seg"),
    head = make("div", "seglabel", label),
    note = make("small", "segnote"),
    bar = make("div", "segbar");
  bar.setAttribute("role", "radiogroup");
  bar.setAttribute("aria-label", label);
  let current = Object.hasOwn(values, value) ? value : Object.keys(values)[0];
  const buttons = Object.entries(values).map(([id, text]) => {
    const b = make("button", "", text);
    b.type = "button";
    b.setAttribute("role", "radio");
    b.onclick = () => {
      if (current === id) return;
      current = id;
      paint();
      wrap.dispatchEvent(new Event("change", { bubbles: true }));
    };
    return [id, b];
  });
  const paint = () =>
    buttons.forEach(([id, b]) => {
      b.classList.toggle("on", id === current);
      b.setAttribute("aria-checked", id === current);
    });
  paint();
  bar.append(...buttons.map(([, b]) => b));
  head.append(note);
  wrap.append(head, bar);
  Object.defineProperty(wrap, "value", { get: () => current });
  wrap.note = note;
  box.append(wrap);
  return wrap;
}
function permissionEditor(permit = {}, box = C) {
  const own = permit.device_actions || {},
    legacy = permit.device_ask || [],
    inputs = {},
    summaries = [];
  // Old 0.2.2 exception list: those actions keep asking.
  const start = (k) =>
    own[k] ||
    (legacy.includes(k) && permit.device === "allow" ? "ask" : "inherit");
  const general = make("details", "perm");
  general.append(make("summary", null, "Android allgemein"));
  inputs.device = segmented(
    "Standard für alle Android-Aktionen",
    ruleNames,
    permit.device || "ask",
    general,
  );
  general.append(
    sub(
      "Gilt für jede Android-Aktion auf „Standard“. Automatische Aktionen führt die geöffnete App sofort aus.",
    ),
  );
  box.append(general);
  for (const [title, entries] of permGroups) {
    const group = make("details", "perm"),
      head = make("summary", null, title),
      state = make("small", "state");
    head.append(state);
    group.append(head);
    for (const [key, label] of entries) {
      const short = { deny: "Nie", ask: "Fragen", allow: "Automatisch" };
      if (key.startsWith("device:"))
        inputs[key] = segmented(
          label,
          { inherit: "Standard", ...short },
          start(key.slice(7)),
          group,
        );
      else inputs[key] = segmented(label, short, permit[key] || "ask", group);
    }
    const show = () => {
      const count = {};
      for (const [key] of entries) {
        let v = inputs[key].value;
        inputs[key].note.textContent =
          v === "inherit" ? "· " + ruleNames[inputs.device.value] : "";
        if (v === "inherit") v = inputs.device.value;
        count[v] = (count[v] || 0) + 1;
      }
      state.textContent = ["allow", "ask", "deny"]
        .filter((k) => count[k])
        .map((k) => ({ allow: "Auto", ask: "Fragen", deny: "Nie" })[k] + " " + count[k])
        .join(" · ");
    };
    summaries.push(show);
    group.addEventListener("change", show);
    box.append(group);
  }
  inputs.device.addEventListener("change", () => summaries.forEach((f) => f()));
  summaries.forEach((f) => f());
  return () => {
    const out = { device_actions: {} };
    for (const [key, input] of Object.entries(inputs))
      if (key.startsWith("device:")) {
        if (input.value !== "inherit") out.device_actions[key.slice(7)] = input.value;
      } else out[key] = input.value;
    for (const k of ["app", "apps"])
      if (out.device_actions.launch) out.device_actions[k] = out.device_actions.launch;
    return out;
  };
}
function toggle(label, v, box = C) {
  let i = make("input");
  i.type = "checkbox";
  i.checked = !!v;
  box.append(make("label", "toggle", label, i));
  return i;
}

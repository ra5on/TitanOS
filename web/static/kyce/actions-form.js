// Action forms: one Android action by hand, approval details, agent rights and notification prefs.
"use strict";
function actionForm(key, def, back, extra = {}) {
  const device = Object.hasOwn(actions, key);
  sheet(def[0], back);
  C.append(sub(def[1]));
  const fields = {};
  for (let [k, v] of Object.entries(def[2] || {})) {
    let [title, type = "text", value] = Array.isArray(v) ? v : [v];
    if (type === "date")
      value = new Date(Date.now() - new Date().getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 10);
    let input =
      typeof type === "object"
        ? select(title, type, value)
        : field(title, value, type);
    input.required = !title.includes("optional");
    fields[k] = input;
  }
  action("Im Chat starten", async () => {
    let args = device ? { action: key } : { ...extra };
    for (let [k, f] of Object.entries(fields)) {
      if (!f.reportValidity()) return;
      if (!f.value.trim()) {
        if (f.required) throw Error("Bitte die Eingabe prüfen.");
        continue;
      }
      args[k] =
        f.type === "number" || k === "day"
          ? Number(f.value)
          : k === "on" || k === "play"
            ? f.value === "true"
            : ["arguments", "data"].includes(k)
              ? JSON.parse(f.value)
              : f.value.trim();
    }
    if (key === "alarm") {
      [args.hour, args.minute] = args.time.split(":").map(Number);
      delete args.time;
    }
    if (key === "timer") {
      args.seconds = args.minutes * 60;
      delete args.minutes;
    }
    if (args.end && args.end <= args.start)
      throw Error("Das Ende muss nach dem Beginn liegen.");
    const label =
      def[0] +
      ([args.query, args.weather, args.title, fields.time?.value].find(Boolean)
        ? " · " +
          [args.query, args.weather, args.title, fields.time?.value].find(
            Boolean,
          )
        : "");
    await direct(device ? "device" : key, args, label);
  });
}
async function direct(tool, args, question) {
  let id = await api("submit", {
    kind: "chat",
    owner,
    thread,
    question,
    mode: "direct",
    command: { tool, args },
  });
  close();
  go(0);
  follow = true;
  await refresh();
  const p = agent().permit || {},
    rule =
      tool === "device"
        ? p.device_actions?.[args.action] ||
          (p.device === "allow" && p.device_ask?.includes(args.action)
            ? "ask"
            : p.device)
        : p[tool];
  if (rule !== "allow") await inspect(id);
}
function reviewArgs(cmd) {
  const x = cmd.args || {},
    def =
      cmd.tool === "device"
        ? actions[x.action]
        : cmd.tool === "web" && !x.weather
          ? null
          : serviceActions[cmd.tool];
  let box = make("div", "review");
  if (def) box.append(make("b", "", def[0]), sub(def[1]));
  if (cmd.tool === "web" && !x.weather) box.append(sub(searchProvider()));
  let clock =
    cmd.tool === "device" &&
    x.action === "alarm" &&
    Number.isInteger(x.hour) &&
    Number.isInteger(x.minute);
  if (clock)
    box.append(
      sub("Uhrzeit"),
      make(
        "div",
        "prose",
        [x.hour, x.minute].map((v) => String(v).padStart(2, "0")).join(":"),
      ),
    );
  for (const [k, v] of Object.entries(x)) {
    if (
      (k === "action" && def && cmd.tool === "device") ||
      (clock && (k === "hour" || k === "minute"))
    )
      continue;
    let f = def?.[2]?.[k],
      title =
        typeof f === "string"
          ? f
          : f?.[0] ||
            {
              hour: "Stunde",
              minute: "Minute",
              seconds: "Sekunden",
              label: "Bezeichnung",
              query: "Suchbegriff",
              action: "Aktion",
            }[k] ||
            k;
    let label =
      Array.isArray(f) && typeof f[1] === "object" ? f[1][String(v)] : null;
    box.append(
      sub(title.replace(" (optional)", "")),
      make(
        "div",
        "prose",
        label || (typeof v === "string" ? v : JSON.stringify(v, null, 2)),
      ),
    );
  }
  return box;
}
function rights(back) {
  sheet("Berechtigungen · " + agent().name, back);
  C.append(
    sub(
      "Die strengste Regel der beteiligten Agenten gilt. Änderungen widerrufen laufende Freigaben. Web erlaubt auch Standortabfragen per Ortsname oder PLZ bei Open-Meteo und Zippopotam.us.",
    ),
  );
  const readPermit = permissionEditor(agent().permit);
  action("Speichern", async () => {
    await api("saveAgent", { ...agent(), permit: readPermit() });
    close();
    await reload();
    tell("Rechte gespeichert");
  });
}
function notificationPrefs() {
  sheet("Benachrichtigungen");
  let alerts = toggle(
    "Antworten in anderen Chats melden",
    S.prefs.chatAlerts !== false,
  );
  C.append(
    sub(
      "Eine Meldung pro Gespräch. Beim Öffnen verschwindet sie. Freigaben, Fehler und Downloads haben eigene Meldungen.",
    ),
    item(
      "bell",
      "Android-Benachrichtigungen",
      S.notifications ? "Kanäle anpassen" : "Aktivieren",
      notices,
    ),
  );
  action("Speichern", async () => {
    await prefs({ chatAlerts: alerts.checked });
    close();
  });
}

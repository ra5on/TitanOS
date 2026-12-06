// Tools menu: web search and weather, the tool list and the Android menu.
"use strict";
function searchProvider() {
  return (
    { brave: "Brave Search", searx: "SearXNG" }[
      S.links.find((x) => x.id === "search")?.provider
    ] || "DuckDuckGo · ohne Schlüssel"
  );
}
function webTools(back) {
  sheet("Internet", back);
  for (const k of ["search", "deep"])
    C.append(
      item(
        k === "search" ? "search" : "book",
        modeNames[k],
        k === "search"
          ? searchProvider()
          : "Bis zu vier Suchfragen und zwölf Quellen",
        () => {
          mode = k;
          close();
          go(0);
          entry.focus();
        },
      ),
    );
  C.append(
    item("home", ...serviceActions.web.slice(0, 2), () =>
      actionForm("web", serviceActions.web, webTools),
    ),
    item("settings", "Suchdienst wählen", searchProvider(), () =>
      editLink(
        S.links.find((x) => x.id === "search") || {
          id: "search",
          type: "search",
          name: "Websuche",
        },
        webTools,
      ),
    ),
    item("globe", "Nachrichtenquellen", newsSummary(), () => newsSources(() => webTools(back))),
    sub(
      "Die Webfreigabe gilt auch für Wetter. Bei Ortsnamen wird der erste Treffer verwendet. Prüfe die angezeigte Region.",
    ),
  );
}
// Where "Aktuelle News" come from: several newsrooms at once, mixed, each line with its source.
const NEWS_SOURCES = {
  tagesschau: ["tagesschau", "ARD, öffentlich-rechtlich"],
  zdf: ["ZDFheute", "ZDF, öffentlich-rechtlich"],
  dlf: ["Deutschlandfunk", "Kurzmeldungen, öffentlich-rechtlich"],
  spiegel: ["Spiegel", "Schlagzeilen"],
  zeit: ["Zeit", "Eilmeldungen und dpa"],
  faz: ["FAZ", "Frankfurter Allgemeine"],
  sz: ["Süddeutsche", "Topthemen"],
  google: ["Google News", "Bei Themen („News zu Fußball“): viele weitere Zeitungen und Sportseiten"],
};
function newsSummary() {
  const off = S.prefs.news?.off || [];
  const on = Object.keys(NEWS_SOURCES).filter((k) => !off.includes(k));
  return on.length === Object.keys(NEWS_SOURCES).length ? "Alle " + on.length + " Quellen" : on.length + " von " + Object.keys(NEWS_SOURCES).length + " Quellen";
}
function newsSources(back) {
  sheet("Nachrichtenquellen", back);
  C.append(sub("Bei „Aktuelle News“ mischt Kyce die Top-Meldungen aller eingeschalteten Quellen. Dieselbe Meldung aus mehreren Redaktionen wird eine Zeile mit allen Namen, und jede Zeile sagt, woher sie kommt. Ist eine Quelle nicht erreichbar, steht das darunter."));
  const off = new Set(S.prefs.news?.off || []);
  for (const [k, [name, about]] of Object.entries(NEWS_SOURCES)) {
    const t = toggle(name, !off.has(k));
    C.append(sub(about));
    t.addEventListener("change", async () => {
      t.checked ? off.delete(k) : off.add(k);
      if (off.size === Object.keys(NEWS_SOURCES).length) {
        off.delete(k);
        t.checked = true;
        return tell("Mindestens eine Quelle bleibt an");
      }
      await prefs({ news: { ...(S.prefs.news || {}), off: [...off] } });
    });
  }
}
function toolsMenu(back) {
  if (document.body.classList.contains("quick")) return api("expand", { owner, thread });
  sheet("Werkzeuge", back);
  // Frequent everyday actions one tap away; the full list stays under Android.
  C.append(head("Schnellzugriff"));
  for (let k of ["timer", "alarm", "reminder", "agenda", "contact", "torch"])
    C.append(
      item(null, actions[k][0], actions[k][1], () =>
        actionForm(k, actions[k], toolsMenu),
      ),
    );
  C.append(
    head("Alle Werkzeuge"),
    item("phone", "Android", "Apps, Telefon und Gerätesteuerung", () => androidMenu(toolsMenu)),
    item("search", "Internet", "Wetter, Recherche und Websuche", () => webTools(toolsMenu)),
  );
  for (let [k, c] of Object.entries(serviceActions)) {
    if (k === "web") continue;
    const service = k.split("_")[0],
      ready =
        service === "knowledge" || S.links.some((l) => l.type === service);
    C.append(
      item(
        service === "knowledge" ? "book" : service,
        c[0],
        ready ? c[1] : "Zuerst verbinden",
        () => (ready ? actionForm(k, c, toolsMenu) : links()),
      ),
    );
  }
  for (let p of S.links.filter((p) => p.type === "mcp")) {
    C.append(
      item("link", p.name, "MCP-Werkzeuge anzeigen", () =>
        direct("mcp_list", { server: p.id }, p.name + " · Werkzeugliste"),
      ),
      item("link", p.name + " · Aufruf", "Mit eigener Freigabe", () =>
        actionForm(
          "mcp_call",
          [
            "MCP-Aufruf",
            p.name,
            {
              name: "Werkzeugname",
              arguments: ["Parameter als JSON", "area", "{}"],
            },
          ],
          toolsMenu,
          { server: p.id },
        ),
      ),
    );
  }
  C.append(
    item(
      "link",
      "Verbindungen verwalten",
      "Home Assistant, E-Mail, MCP und Suche",
      () => links(toolsMenu),
    ),
  );
}
async function androidMenu(back) {
  if (document.body.classList.contains("quick")) return api("expand", { owner, thread });
  const caps = await api("capabilities");
  sheet("Android", back);
  C.append(
    item(
      "lock",
      "Rechte und Verfügbarkeit",
      caps.assistant
        ? "Kyce ist deine Assistenz-App"
        : "Apps und Systemrechte prüfen",
      () => androidAccess(caps),
    ),
    item("more", "App öffnen", "Installierte Apps in diesem Profil", () =>
      appChooser(caps),
    ),
  );
  C.append(item("mail", "Nachrichten", "Messenger zum Senden, Antwortvorschläge", () => messagesPrefs()));
  C.append(item("star", "Standard-Apps und Orte", "Musik, Radio, Navigation, Anrufe; Zuhause und Arbeit", () => appsPrefs()));

  let packages = {
    spotify: "com.spotify.music",
    youtube: "com.google.android.youtube",
    chrome: "com.android.chrome",
  };
  for (let [group, keys] of Object.entries({
    Medien: "play now_playing spotify youtube media volume",
    "Zeit und Termine":
      "alarm alarm_dismiss alarm_snooze timer timer_dismiss alarms reminder schedule agenda event event_move event_delete calendar meeting",
    Kommunikation:
      "message call contact_find call_answer call_end notifications notifications_clear reply whatsapp dial sms email share contacts contact contact_add",
    "Orte und Internet": "location map navigate browser chrome search",
    Gerät:
      "battery torch focus dnd ringer brightness screen_timeout rotation clipboard camera video settings",
  })) {
    C.append(head(group));
    for (let k of keys.split(" ")) {
      let [title, desc] = actions[k];
      let missing =
        (packages[k] && !caps.apps.some((x) => x.pkg === packages[k])) ||
        (k === "torch" && !caps.flash);
      let button = item(
        null,
        title,
        missing ? "Im aktuellen Profil nicht verfügbar" : desc,
        () => actionForm(k, actions[k], androidMenu),
      );
      button.disabled = !!missing;
      C.append(button);
    }
  }
}

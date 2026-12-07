// Settings pages: about, messages, chats, notifications, system, ideas, appearance and model use.
"use strict";
async function about() {
  const u = await api("update", { op: "state" }).catch(() => null);
  sheet("Über Kyce");
  C.append(make("div", "rights-summary ok", make("b", "", "Kyce " + (S.version || "")), sub("Privater Test · " + S.device)));
  if (u) {
    C.append(head("Updates"));
    if (u.available) C.append(updateCard(u, false));
    const checked = u.checked ? "Zuletzt gesucht " + new Date(u.checked).toLocaleString("de-DE", { day: "numeric", month: "numeric", hour: "2-digit", minute: "2-digit" }) : "Noch nicht gesucht";
    const status = u.error || u.missing || (u.available ? "Kyce " + u.version + " ist verfügbar." : u.checked ? "Kyce " + u.installed + " ist aktuell." : "");
    C.append(
      item("download", "Nach Updates suchen", checked + (status ? " · " + status : ""), async () => {
        tell("Sucht nach Updates …");
        const now = await api("update", { op: "check" });
        tell(now.error || (now.available ? "Kyce " + now.version + " ist verfügbar." : "Kyce ist aktuell."));
        await about();
      }),
    );
    const auto = toggle("Automatisch nach Updates suchen", u.auto);
    auto.onchange = safe(async () => {
      await api("update", { op: "auto", on: auto.checked });
      tell(auto.checked ? "Kyce sucht täglich nach Updates." : "Automatische Suche aus.");
    });
    C.append(sub("Immer die neueste veröffentlichte Version von GitHub. Vor dem Installieren prüft Kyce Prüfsumme und Signatur, Android fragt dann noch einmal nach."));
  }
  C.append(
    item("file", "Lizenz von Kyce", "Fair Source · FSL-1.1-ALv2", async () => {
      const lic = await api("license");
      sheet("Lizenz von Kyce", about);
      C.append(
        sub("Jeder darf Kyce nutzen, ändern und weitergeben, auch im Unternehmen, für Lehre und Forschung. Nicht erlaubt ist, Kyce als konkurrierendes kommerzielles Produkt oder als Dienst anzubieten. Jede Version wird zwei Jahre nach Erscheinen zur Apache License 2.0. Maßgeblich ist der englische Text."),
        make("p", "prose", lic.text || ""),
      );
    }),
    item("file", "Hinweise zu Drittsoftware", "Lizenzen der verwendeten Bibliotheken", async () => {
      const licenses = await api("licenses");
      sheet("Drittsoftware", about);
      C.append(sub("AndroidX, Google LiteRT / LiteRT-LM, Kotlin und OkHttp · Apache 2.0. jsoup · MIT. Jakarta Mail / Activation · siehe beigefügte Hinweise."));
      for (const [name, text] of Object.entries(licenses))
        C.append(make("details", "", make("summary", "", name), make("p", "prose", text)));
    }),
  );
}

// A newer Kyce: version, release notes as plain text, "Aktualisieren" and "Später".
function updateCard(u, banner) {
  const notes = make("p", "", u.notes || "");
  notes.style.whiteSpace = "pre-line";
  notes.style.margin = "6px 0 10px";
  const card = make("div", "rights-summary", make("b", "", "Kyce " + u.version + " ist verfügbar"), notes);
  card.append(
    row(
      btn("Aktualisieren", async () => {
        tell("Lädt das Update …");
        tell(await api("update", { op: "install" }));
      }, "primary"),
      btn("Später", async () => {
        await api("update", { op: "dismiss" });
        if (banner) card.remove();
        else tell("Erinnert wieder bei der nächsten Version.");
      }),
    ),
  );
  return card;
}

// The banner in the app when an update waits (checked at start and daily, see update/Updates.java).
async function updateBanner() {
  if (document.body.classList.contains("quick") || $("#updateBanner")) return;
  const u = await api("update", { op: "state" });
  if (!u.available || u.dismissed === u.version) return;
  const card = updateCard(u, true);
  card.id = "updateBanner";
  Object.assign(card.style, { position: "fixed", left: "12px", right: "12px", bottom: "calc(96px + env(safe-area-inset-bottom))", zIndex: "40", maxHeight: "45vh", overflow: "auto", boxShadow: "0 8px 30px rgb(0 0 0 / 18%)" });
  document.body.append(card);
}
document.addEventListener("DOMContentLoaded", () => setTimeout(safe(updateBanner), 6000));
document.addEventListener("visibilitychange", () => !document.hidden && setTimeout(safe(updateBanner), 1500));

// Which messenger "Schreib Schatz …" uses, and the reply suggestions for incoming messages.
async function messagesPrefs() {
  const caps = await api("capabilities");
  sheet("Nachrichten");
  const options = { ask: "Immer fragen" };
  for (const m of caps.messengers || []) options[m.id] = m.name;
  C.append(head("Nachrichten senden mit"));
  const current = options[S.prefs.messenger] ? S.prefs.messenger : "ask";
  for (const [id, label] of Object.entries(options))
    C.append(
      item(id === current ? "check" : make("span", "icon-gap"), label, id === "ask" ? "Kyce zeigt eine Kachel je Messenger" : "Ohne Nachfrage", async () => {
        await prefs({ messenger: id });
        tell("Gespeichert: " + label);
        await messagesPrefs();
      }),
    );
  C.append(
    sub("„Immer fragen“ zeigt nach „Schreib Schatz …“ eine Kachel je Messenger. Messages schickt als RCS, wo möglich (auch an iPhones mit RCS), sonst als SMS. Sagst du „per WhatsApp“ oder „per Telegram“, gilt das immer."),
    head("Eingehende Nachrichten"),
  );
  if (caps.notificationListener)
    C.append(
      item("chat", "Antwortvorschläge", "Kyce schlägt Antworten vor, du sendest", () => incomingPrefs(caps)),
      item("person", "Personen", peopleSummary(), () => peoplePage(caps)),
      item("model", "Antwortmodell", replyModelName(), replyModelPage),
      item("clock", "Wochenrückblick", "Was Kyce selbst beantwortet hat, wo es gefragt hat und was offen ist", weekReview),
    );
  else C.append(sub("Antwortvorschläge gibt es in der full-Version mit Benachrichtigungszugriff."));
}
// 0.22: the model that writes and picks answers to contacts.
function replyModelName(v = S.prefs.replyModel || "auto") {
  if (v === "auto") return "TitanOS, sonst Handy";
  if (v === "phone") return "Modell des Agenten";
  return S.models.find((m) => m.id === v)?.name || "TitanOS, sonst Handy";
}
function replyModelPage() {
  sheet("Antwortmodell", messagesPrefs);
  const current = S.prefs.replyModel || "auto";
  const options = { auto: "TitanOS, sonst Handy", phone: "Modell des Agenten" };
  for (const m of S.models) options[m.id] = m.name;
  for (const [id, label] of Object.entries(options))
    C.append(
      item(id === current ? "check" : make("span", "icon-gap"), label, id === "auto" ? "Das Modell auf dem NAS, solange TitanOS gekoppelt und erreichbar ist" : id === "phone" ? agent().name + " · " + (model()?.name || "–") : "", async () => {
        await prefs({ replyModel: id });
        tell("Gespeichert: " + label);
        replyModelPage();
      }),
    );
  C.append(sub("Dieses Modell schreibt und wählt Antworten an Kontakte. Antwortet TitanOS nicht, übernimmt das Modell des Agenten. Bei externen Modellen verlassen die Nachrichten das Gerät."));
}

// Which app plays music, radio, podcasts, navigates and makes messenger calls, and the addresses
// for "nach Hause" and "zur Arbeit". Naming an app once ("… auf Deezer") also sets it here.
async function appsPrefs() {
  const d = await api("defaultApps");
  sheet("Standard-Apps und Orte");
  // Fresh from Java: "… auf Deezer" in a chat may have set a choice since S.prefs was loaded.
  const chosen = {};
  for (const c of d.categories) if (c.chosen) chosen[c.id] = c.chosen;
  C.append(sub("Reihenfolge: die App, die du nennst, dann die hier gewählte, dann Androids Standard, dann die gerade spielende App, dann die üblichen Apps."));
  for (const c of d.categories) {
    const options = { "": "Automatisch" + (c.system ? " (Android: " + c.system + ")" : "") };
    for (const o of c.options) options[o.pkg] = o.name;
    const s = select(c.label, options, c.chosen || "");
    s.onchange = safe(async () => {
      if (s.value) chosen[c.id] = s.value;
      else delete chosen[c.id];
      await prefs({ apps: { ...chosen } });
      tell("Gespeichert: " + c.label + " · " + options[s.value]);
    });
  }
  C.append(head("Orte"));
  const places = S.prefs.places || {};
  const home = field("Zuhause (Adresse)", places.home || "");
  const work = field("Arbeit (Adresse)", places.work || "");
  C.append(
    btn("Orte speichern", async () => {
      await prefs({ places: { home: home.value.trim(), work: work.value.trim() } });
      tell("Orte gespeichert");
    }, "primary"),
    sub("Für „Bring mich nach Hause“ und „Navigiere zur Arbeit“. Bleibt auf dem Handy."),
    head("Von Android festgelegt"),
  );
  const names = { dialer: "Telefon", sms: "SMS", browser: "Browser", alarm: "Wecker", calendar: "Kalender", camera: "Kamera" };
  C.append(sub(d.system.map((f) => (names[f.id] || f.id) + ": " + (f.app || "keine gewählt, Android fragt")).join(" · ")));
  C.append(sub("Diese Standards änderst du in den Android-Einstellungen unter Apps › Standard-Apps."));
}

// All chats in one place: open, share as text, delete one or all.
async function chatsManage() {
  const all = [];
  for (let offset = 0; offset < 1200; offset += 60) {
    const page = await api("threads", { query: "", offset });
    all.push(...page);
    if (page.length < 60) break;
  }
  sheet("Chats verwalten");
  C.append(sub(all.length ? all.length + (all.length === 1 ? " Chat" : " Chats") + ". Tippen für Öffnen, Teilen oder Löschen." : "Noch keine Chats."));
  for (const t of all) {
    const a = agent(t.owner);
    C.append(
      item(projectOf(t.thread) ? "folder" : "chat", t.title || "Gespräch", (a?.name || "") + (t.running ? " · läuft" : t.waiting ? " · wartet auf Freigabe" : ""), () => chatMenu(t)),
    );
  }
  if (all.length)
    C.append(
      btn("Alle Chats löschen", () =>
        confirmAction(
          "Alle Chats löschen?",
          all.length + " Chats mit allen Antworten, Bildern und Abläufen werden gelöscht. Wissen, Erinnerungen und Projekte bleiben. Laufende Aufträge werden gestoppt.",
          "Alle löschen",
          async () => {
            for (const t of all) await api("dropThread", { owner: t.owner, thread: t.thread });
            tell("Alle Chats gelöscht");
            await newChat();
            await chatsManage();
          },
          chatsManage,
        ),
        "plain danger",
      ),
    );
}

function chatMenu(t) {
  sheet(short(t.title || "Gespräch", 60), chatsManage);
  C.append(
    item("chat", "Öffnen", "Im Chat weitermachen", () => (close(), jumpChat(t.owner, t.thread))),
    item("link", "Teilen", "Den Verlauf als Text weitergeben", async () => {
      const turns = await api("conversation", { owner: t.owner, thread: t.thread, offset: 0 });
      const text = turns
        .slice()
        .reverse()
        .map((j) => "Du: " + j.question + (j.answer ? "\n" + (agent(t.owner)?.name || "Kyce") + ": " + j.answer : ""))
        .join("\n\n");
      await api("share", { text });
    }),
    item("jobs", "Mit Ablauf teilen", "Mit jedem Schritt, Werkzeug und Fehler: zum Auswerten", async () => {
      const turns = await api("conversation", { owner: t.owner, thread: t.thread, offset: 0 });
      const clock = (x) => new Date(x).toLocaleTimeString("de-DE");
      const text =
        "Kyce " + (S.version || "") + " · " + new Date().toLocaleString("de-DE") + "\n\n" +
        turns
          .slice()
          .reverse()
          .map((j) => {
            const steps = (j.log || []).map((l) => "  " + clock(l.time) + " " + (l.text || l));
            return [
              "Du (" + clock(j.time) + "): " + j.question,
              "Status: " + j.status + (j.direct ? " · direkt" : "") + (j.progress && j.status === "error" ? " · " + j.progress : ""),
              ...(steps.length ? ["Ablauf:", ...steps] : []),
              (agent(t.owner)?.name || "Kyce") + ": " + (j.answer || j.error || "(keine Antwort)"),
            ].join("\n");
          })
          .join("\n\n────────\n\n");
      await api("share", { text });
    }),
    btn("Chat löschen", () =>
      confirmAction("Chat löschen?", "„" + (t.title || "Gespräch") + "“ mit allen Antworten, Bildern und Abläufen wird gelöscht.", "Löschen", async () => {
        await api("dropThread", { owner: t.owner, thread: t.thread });
        if (t.owner === owner && t.thread === thread) await newChat();
        await chatsManage();
      }, () => chatMenu(t)),
      "plain danger",
    ),
  );
}
async function notices() {
  try {
    await api("notices", { settings: S.notifications });
  } catch {
    await api("notices", { settings: true });
  }
  await reload();
}
function system() {
  sheet("Sprache und Android");
  let v = toggle("Systemerkennung erlauben", S.prefs.systemVoice);
  C.append(
    sub(
      "Aus erzwingt lokale Spracherkennung und eine lokale deutsche Stimme. Die Systemerkennung kann Sprache an einen Anbieter übertragen. Der erkannte Text geht an das Modell des Agenten.",
    ),
    item(
      "wave",
      "Digitale Assistenz-App",
      "Kyce über den Android-Assistenten öffnen.",
      () => api("assistant"),
    ),
    sub(
      "Du kannst Kyce auch als Kachel in die Schnelleinstellungen legen oder Texte über das Android-Menü teilen.",
    ),
    item("speak", "Sprachausgabe", "Deutsche Stimme und Sprachpakete", () =>
      api("ttsSettings"),
    ),
    head("Geräteaktionen"),
    sub(
      "Wecker, Timer, Medien, Lautstärke, Taschenlampe, Akku, Kalenderübersicht, Erinnerungen, App-Start und Geräteeinstellungen. Für Anrufe, SMS, Kalender, Kontakte, Kamera, Karten und Chrome öffnet Kyce die Ziel-App. Jede Geräteaktion braucht deine Freigabe.",
    ),
  );
  action("Übernehmen", async () => {
    await prefs({ systemVoice: v.checked });
    close();
  });
}
// Suggestion pool: [id, label, text]. "%home" becomes the learned standard place.
const ideaPool = [
  ["wetter", "Wetter morgen", "Wie wird das Wetter morgen in %home"],
  ["timer", "Timer 10 Min.", "Stell einen Timer für 10 Minuten"],
  ["termine", "Was steht heute an?", "Welche Termine habe ich heute"],
  ["essen", "Restaurant in der Nähe", "Restaurant in der Nähe"],
  ["morgen", "Jeden Morgen Wetter", "Sag mir jeden Morgen um 7 Uhr das Wetter in %home"],
  ["tanken", "Günstig tanken", "Wo tanke ich in %home am günstigsten"],
  ["musik", "Musik an", "Spiel meine Lieblingsmusik ab"],
  ["licht", "Taschenlampe", "Taschenlampe an"],
  ["ruhe", "Bitte nicht stören", "Schalte Bitte nicht stören ein"],
  ["schlaf", "Schlafmodus", "Schlafmodus an"],
  ["wecker", "Wecker 7 Uhr", "Stell einen Wecker für 7 Uhr"],
  ["erinnern", "Erinnere mich …", "Erinnere mich in 30 Minuten an "],
  ["apotheke", "Apotheke", "Apotheke in der Nähe"],
  ["news", "Nachrichten", "Aktuelle Nachrichten"],
  ["akku", "Akku", "Wie viel Akku habe ich noch"],
  ["wo", "Wo bin ich?", "Wo bin ich"],
  ["kaffee", "Café in der Nähe", "Café in der Nähe"],
  ["lautlos", "Lautlos", "Stell das Handy auf lautlos"],
];
function ideasFor() {
  const cfg = S.prefs.ideas || {};
  if (cfg.hidden) return [];
  const home = S.home || "";
  const off = new Set(cfg.off || []);
  let pool = ideaPool
    .filter(([id]) => !off.has(id))
    // Without a learned place, only ideas that end with it can stay (the user types it).
    .filter(([, , t]) => home || !t.includes("%home") || t.endsWith("%home"))
    .map(([, label, text]) => [label, text.replace("%home", home || "").replace(/ in $/, " in ")]);
  // Without a known place, place ideas end open so the user adds it.
  pool = pool.map(([l, t]) => [l, home ? t : t.replace(/ in $/, " in ")]);
  for (const own of cfg.custom || []) if (own.trim()) pool.push([short(own, 26), own]);
  for (let i = pool.length - 1; i > 0; i--) {
    const k = Math.floor(Math.random() * (i + 1));
    [pool[i], pool[k]] = [pool[k], pool[i]];
  }
  // Own ideas first, then the shuffled rest.
  const mine = pool.filter(([, t]) => (cfg.custom || []).includes(t));
  return [...mine, ...pool.filter((p) => !mine.includes(p))].slice(0, 5);
}
function ideaPrefs() {
  sheet("Vorschläge");
  const cfg = S.prefs.ideas || {};
  const shown = toggle("Vorschläge auf dem Startbildschirm", !cfg.hidden);
  const initiative = toggle("Eigeninitiative: Kyce fragt bei Projekten nach und erinnert an Bevorstehendes", S.prefs.initiative !== false);
  C.append(head("Eigene Vorschläge"));
  const own = field("Ein Vorschlag pro Zeile", (cfg.custom || []).join("\n"), "area");
  C.append(head("Mitgelieferte Vorschläge"));
  const boxes = {};
  for (const [id, label] of ideaPool) boxes[id] = toggle(label, !(cfg.off || []).includes(id));
  C.append(sub("Bei jedem neuen Gespräch erscheinen fünf davon, eigene zuerst."));
  action("Speichern", async () => {
    await prefs({
      initiative: initiative.checked,
      ideas: {
        hidden: !shown.checked,
        custom: own.value.split("\n").map((x) => x.trim()).filter(Boolean).slice(0, 20),
        off: Object.keys(boxes).filter((k) => !boxes[k].checked),
      },
    });
    close();
    await refresh();
  });
}
function appearance() {
  sheet("Darstellung");
  let pref = S.prefs;
  // First on the page and saved at once: the line under the greeting (model name) in the app and
  // in the overlay of the power button.
  C.append(head("Startbildschirm"));
  const line = segmented("Modellname unter der Begrüßung", { model: "Anzeigen", custom: "Eigener Text", hide: "Ausblenden" }, pref.modelLine || "model");
  const lineText = field("Eigener Text", pref.modelText || "");
  lineText.maxLength = 60;
  lineText.placeholder = "z. B. Mein Assistent";
  const showText = () => (lineText.closest("label").hidden = line.value !== "custom");
  line.addEventListener("change", () => {
    showText();
    prefs({ modelLine: line.value }).catch(() => {});
  });
  lineText.addEventListener("change", () => prefs({ modelText: lineText.value.trim() }).catch(() => {}));
  showText();
  C.append(sub("Gilt sofort, in der App und im Overlay (Power-Taste lange drücken)."));
  C.append(head("Design"));
  // Live preview of the chosen chat design.
  const sample = make("div", "style-preview");
  sample.append(
    make("div", "question", "Wie wird das Wetter morgen?"),
    make("div", "answer", "Morgen in Bendorf: sonnig, 4 bis 9\u00a0°C."),
  );
  const style = segmented(
    "Chat",
    { klar: "Klar", farbig: "Farbig", edel: "Edel" },
    pref.style || "klar",
  );
  C.append(sample);
  const showStyle = () => (sample.dataset.style = style.value);
  style.addEventListener("change", showStyle);
  showStyle();
  C.append(
    sub(
      "Klar wirkt wie die Systemeinstellungen. Farbig nutzt Verläufe in deiner Akzentfarbe. Edel setzt auf Glas, feine Linien und ruhige Typografie.",
    ),
    head("Farben"),
  );
  let d = segmented(
    "Farbschema",
    { system: "System", night: "Dunkel", day: "Hell" },
    pref.appearance || "system",
  );
  let color = pref.accent || "#149bf3";
  colors(color, (v) => {
    color = v;
    // Live: the whole app shows the colour while choosing; "Anwenden" keeps it.
    document.body.style.setProperty("--accent", v);
  });
  C.append(head("Animationen"));
  const motion = segmented(
    "Figur und Übergänge",
    { lively: "Lebendig", calm: "Ruhig", off: "Aus" },
    pref.motion || (pref.reduced ? "off" : "lively"),
  );
  C.append(
    sub(
      "Lebendig: die Figur atmet und schaut sich um. Ruhig: nur Szenen wie Denken oder Suchen. Aus: keine Bewegung, Text erscheint sofort.",
    ),
  );
  const g = toggle("Weiche Textur", pref.grain !== false);
  const tint = toggle("Symbole in Akzentfarbe", !!pref.accentIcons);
  C.append(sub("Aus: Symbole in Schriftfarbe, die Akzentfarbe bleibt für Auswahl und Hauptknöpfe."));
  C.append(head("Overlay"));
  const glassLabel = make("small", "", "Transparenz des Overlays: " + (pref.overlayGlass ?? 0) + " %");
  const glass = make("input");
  glass.type = "range";
  glass.min = 0;
  glass.max = 70;
  glass.step = 5;
  glass.value = pref.overlayGlass ?? 0;
  glass.className = "range-field";
  glass.oninput = () => {
    glassLabel.textContent = "Transparenz des Overlays: " + glass.value + " %";
    document.body.style.setProperty("--quick-solid", 100 - glass.value + "%");
  };
  C.append(glassLabel, glass, sub("0 % ist deckend. Je höher, desto mehr scheint die App dahinter durch (weichgezeichnet)."));
  action("Anwenden", async () => {
    await prefs({
      appearance: d.value,
      reduced: motion.value === "off",
      motion: motion.value,
      style: style.value,
      grain: g.checked,
      accentIcons: tint.checked,
      accent: color,
      overlayGlass: +glass.value,
    });
    close();
  });
}
async function assign(m) {
  if (!m) return;
  function save() {
    return api("saveAgent", { ...agent(), model: m.id }).then(async () => {
      close();
      await reload();
      go(0);
      await offerNotifications();
    });
  }
  if (m.type !== "local")
    confirmAction(
      m.name,
      "An " +
        m.url +
        " gehen deine Eingaben, Verlauf, Bilder und freigegebene Daten. Es können Kosten entstehen. Träumen verwendet dasselbe Modell.",
      "Verwenden",
      save,
      chooseModel,
    );
  else await save();
}
// The first time Kyce gets going (model chosen, download, plan), Android asks for every runtime
// permission in one series instead of only notifications; special accesses stay in "Rechte einrichten".
async function offerNotifications() {
  if (!S.prefs.asked) {
    await prefs({ asked: true });
    try {
      await api("grantAll");
      S.notifications = !!(await api("capabilities")).POST_NOTIFICATIONS;
    } catch {}
  }
}

// 0.22: what Kyce did with messages in the last seven days, from the log of automatic replies
// (Incoming.log, 200 entries) and the answers still waiting for the user.
async function weekReview() {
  const [log, list] = await Promise.all([api("autolog"), api("jobs").catch(() => [])]);
  sheet("Wochenrückblick", messagesPrefs);
  const since = Date.now() - 7 * 86400000;
  const items = (log.items || []).filter((e) => e.time >= since);
  const sent = items.filter((e) => e.reply && /^gesendet/.test(e.outcome || ""));
  const asked = items.filter((e) => !sent.includes(e));
  const open = (list || []).filter((j) => j.status === "waiting" && String(j.thread || "").startsWith("incoming-") && j.time >= since);
  C.append(
    sub(
      sent.length + " selbst beantwortet · " + asked.length + " ausgelassen oder gefragt · " + open.length + " offen",
    ),
  );
  const people = new Map();
  for (const e of sent) people.set(e.name || "?", (people.get(e.name || "?") || 0) + 1);
  if (people.size)
    C.append(
      sub(
        "Am häufigsten: " +
          [...people.entries()]
            .sort((a, b) => b[1] - a[1])
            .slice(0, 3)
            .map(([n, k]) => n + " (" + k + ")")
            .join(", "),
      ),
    );
  if (open.length) {
    C.append(head("Offen"));
    for (const j of open)
      C.append(item("lock", j.label || j.question || "Antwort", fmt(j.time) + " · Prüfen und senden", () => inspect(j.id)));
  }
  C.append(head("Selbst beantwortet"));
  if (!sent.length) C.append(sub("Diese Woche hat Kyce niemandem selbst geantwortet."));
  for (const e of sent)
    C.append(item("chat", (e.name || "?") + (e.app ? " · " + e.app : "") + " · " + fmt(e.time), [e.incoming ? "„" + e.incoming + "“" : "", "→ " + e.reply].filter(Boolean).join(" "), () => {}));
  C.append(head("Ausgelassen oder gefragt"));
  if (!asked.length) C.append(sub("Nichts."));
  for (const e of asked)
    C.append(item("dots", (e.name || "?") + (e.app ? " · " + e.app : "") + " · " + fmt(e.time), [e.outcome, e.incoming ? "„" + e.incoming + "“" : ""].filter(Boolean).join(" · "), () => {}));
}

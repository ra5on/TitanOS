// Incoming messages and people: reply suggestions and the rules per person.
"use strict";
// Reply suggestions for incoming messenger messages. Nothing is ever sent without "Senden".
const AUTO_TAG = "(automatisch gesendet vom KI-Assistenten)";
// Ready notes under automatic replies; {Name} = your first name, {Assistent} = the agent's name.
const TAGS = {
  neutral: AUTO_TAG,
  name: "(🤖 automatisch von {Name}s KI-Assistent)",
  assistent: "– {Assistent}, {Name}s Assistent 🤖",
  kurz: "(Antwort von {Assistent} 🤖)",
  herz: "(dein {Name} lässt grüßen – geschrieben von {Assistent} 💬)",
};
function tagPreview(t) {
  const own = (S.prefs.incoming?.ownName || "").trim() || "Alex";
  return (t || AUTO_TAG).replaceAll("{Name}", own).replaceAll("{Assistent}", agent()?.name || "Kyce");
}
const AWAY_DETAIL = { none: "Nichts", rough: "Grob", exact: "Genau" };
function incomingPrefs(caps) {
  sheet("Eingehende Nachrichten", messagesPrefs);
  const cfg = structuredClone(S.prefs.incoming || { apps: {} });
  cfg.apps ||= {};
  C.append(
    sub(
      "Kommt eine Nachricht, schreibt Kyce nach kurzer Pause einen Antwortvorschlag. Du entscheidest in der Benachrichtigung: Senden, Ändern (eigener Text) oder Verwerfen. Gruppen werden übersprungen.",
    ),
  );
  if (!caps.notificationAccess)
    C.append(
      item("bell", "Benachrichtigungen lesen fehlt", "Ohne diesen Zugriff sieht Kyce keine Nachrichten", () =>
        rightsSetup(() => incomingPrefs(caps)),
      ),
    );
  C.append(head("Apps"));
  const boxes = {};
  for (const [pkg, label] of Object.entries({
    "com.whatsapp": "WhatsApp",
    "com.whatsapp.w4b": "WhatsApp Business",
    "org.thoughtcrime.securesms": "Signal",
    "org.telegram.messenger": "Telegram",
    "com.google.android.apps.messaging": "Messages (SMS)",
    "ch.threema.app": "Threema",
    "com.facebook.orca": "Messenger",
    "com.instagram.android": "Instagram",
  }))
    boxes[pkg] = toggle(label, !!cfg.apps[pkg]);
  C.append(head("Regeln"));
  const contacts = toggle("Nur Personen aus meinen Kontakten", !!cfg.contacts),
    quiet = toggle("Nachts ruhig (22 bis 7 Uhr)", !!cfg.quiet);
  const m = model();
  C.append(
    sub(
      m && m.type !== "local"
        ? "Achtung: " + m.name + " läuft nicht auf dem Handy. Nachrichtentexte gehen an diesen Server."
        : "Das Modell läuft auf dem Handy; Nachrichtentexte verlassen es nicht.",
    ),
  );
  action("Speichern", async () => {
    for (const [pkg, box] of Object.entries(boxes)) cfg.apps[pkg] = box.checked;
    cfg.contacts = contacts.checked;
    cfg.quiet = quiet.checked;
    await prefs({ incoming: cfg });
    tell("Gespeichert");
    await messagesPrefs();
  });
}

// Rules per person (Einstellungen → Nachrichten → Personen): which messenger Kyce writes with,
// whether it sends without asking, and how it treats their messages: no suggestion, ask first,
// or answer alone when sure (in all or chosen messengers), with a note on the tone.
const MESSENGERS = {
  "com.whatsapp": "WhatsApp",
  "com.whatsapp.w4b": "WhatsApp Business",
  "org.thoughtcrime.securesms": "Signal",
  "org.telegram.messenger": "Telegram",
  "com.google.android.apps.messaging": "Messages (SMS/RCS)",
  "ch.threema.app": "Threema",
  "com.facebook.orca": "Messenger",
  "com.instagram.android": "Instagram",
};
const REPLY = { off: "Nie", suggest: "Nachfragen", auto: "Selbst, wenn sicher", agent: "Automatisch" };
function peopleList() {
  if (S.prefs.people) return structuredClone(S.prefs.people);
  // Earlier "Selbst antworten" entries become people that Kyce answers alone.
  return (S.prefs.incoming?.auto || []).map((r) => ({ name: r.name, number: r.number || "", write: "default", direct: false, reply: "auto", apps: r.app ? [r.app] : [], note: r.note || "" }));
}
function peopleSummary() {
  const n = peopleList().length;
  return n ? n + (n === 1 ? " Person" : " Personen") + " mit eigenen Regeln" : "Je Person: Messenger, ohne Rückfrage, selbst antworten";
}
async function savePeople(list) {
  await prefs({ people: list });
}
async function peoplePage(caps) {
  await sync();
  const waiting = (await api("waiting")) || [];
  sheet("Personen", messagesPrefs);
  const list = peopleList();
  C.append(
    sub(
      "Für jede Person eigene Regeln: womit Kyce ihr schreibt, ob ohne Rückfrage, und ob Kyce auf ihre Nachrichten nicht, nach Rückfrage oder selbst antwortet. Alle anderen folgen den allgemeinen Einstellungen.",
    ),
  );
  if (!caps.notificationAccess)
    C.append(item("bell", "Benachrichtigungen lesen fehlt", "Ohne diesen Zugriff sieht Kyce keine Nachrichten", () => rightsSetup(() => peoplePage(caps))));
  C.append(
    item("chat", "Wartet auf dich" + (waiting.length ? " (" + waiting.length + ")" : ""),
      waiting.length ? [...new Set(waiting.map((w) => w.name))].join(", ") : "Gerade wartet niemand auf eine Antwort", () => waitingPage(caps)),
  );
  C.append(head("Für alle in einem Messenger"));
  const every = S.prefs.incoming?.everyone || {};
  for (const [pkg, label] of Object.entries(MESSENGERS)) {
    const e = every[pkg];
    const on = e && e.reply && e.reply !== "off";
    C.append(item("chat", label, on ? REPLY[e.reply] + (e.away && e.reply !== "agent" ? " · Zwischenantwort" : "") + ((e.except || []).length ? " · " + e.except.length + " Ausnahmen" : "") : "Nur einzeln eingetragene Personen", () => everyonePage(caps, pkg)));
  }
  C.append(head("Personen"));
  if (!list.length) C.append(sub("Noch niemand. Füge unten eine Person aus deinen Kontakten hinzu."));
  list.forEach((r, i) => {
    const write = r.write && r.write !== "default" ? (r.write === "ask" ? "fragt nach Messenger" : "schreibt mit " + ((caps.messengers || []).find((m) => m.id === r.write)?.name || r.write)) : "";
    const apps = (r.apps || []).length ? (r.apps || []).map((p) => MESSENGERS[p] || p).join(", ") : "alle Messenger";
    const bits = [write, r.direct ? "ohne Rückfrage" : "", "Antworten: " + REPLY[r.reply || "suggest"] + (r.reply === "off" ? "" : " · " + apps)].filter(Boolean);
    C.append(item("person", r.name || r.number, bits.join(" · "), () => personPage(caps, list, i)));
  });
  C.append(
    btn("Aus Kontakten hinzufügen", async () => {
      const c = await pick("contact");
      if (!c) return;
      const [name, number] = String(c).split(" · ");
      list.push({ name: (name || "").trim(), number: (number || "").trim(), write: "default", direct: false, reply: "suggest", apps: [], note: "" });
      personPage(caps, list, list.length - 1, true);
    }, "plain"),
    btn("Name oder Nummer eingeben", () => {
      list.push({ name: "", number: "", write: "default", direct: false, reply: "suggest", apps: [], note: "" });
      personPage(caps, list, list.length - 1, true);
    }, "plain"),
  );
  const cfg = structuredClone(S.prefs.incoming || { apps: {} });
  C.append(head("Selbst antworten"));
  const pause = toggle("Selbst antworten pausieren (Not-Aus)", !!cfg.autoPause);
  pause.onchange = safe(async () => {
    cfg.autoPause = pause.checked;
    await prefs({ incoming: cfg });
    tell(pause.checked ? "Pausiert: Kyce schlägt nur noch vor" : "Kyce antwortet wieder selbst, wenn sicher");
  });
  C.append(
    item("jobs", "Protokoll", "Was Kyce selbst beantwortet oder gefragt hat", async () => {
      const log = await api("autolog");
      sheet("Protokoll", () => peoplePage(caps));
      const items = log.items || [];
      if (!items.length) C.append(sub("Noch keine automatischen Antworten."));
      for (const e of items)
        C.append(item("chat", (e.name || "?") + " · " + fmt(e.time), [e.outcome, e.incoming ? "„" + e.incoming + "“" : "", e.reply ? "→ " + e.reply : ""].filter(Boolean).join(" · "), () => {}));
    }),
  );
  // The note under automatic replies, for everyone; per person it can be its own or switched off.
  const nowTag = cfg.autoTag || AUTO_TAG;
  const tagKind = select("Hinweis unter automatischen Antworten", { neutral: "Neutral", name: "Mit deinem Namen", assistent: "Assistent mit Namen", kurz: "Kurz", herz: "Persönlich", eigen: "Eigener Text" }, Object.keys(TAGS).find((k) => TAGS[k] === nowTag) || "eigen");
  const tagText = field("Eigener Hinweis ({Name} = dein Vorname, {Assistent} = Name des Agenten)", Object.values(TAGS).includes(nowTag) ? "" : nowTag);
  tagText.maxLength = 100;
  const tagNote = sub("");
  C.append(tagNote);
  const showTag = () => {
    tagText.closest("label").hidden = tagKind.value !== "eigen";
    const t = tagKind.value === "eigen" ? tagText.value.trim() : TAGS[tagKind.value];
    tagNote.textContent = "So sieht es aus: „Hallo! 😊 " + tagPreview(t) + "“";
    return t;
  };
  showTag();
  const saveTag = () => {
    cfg.autoTag = showTag().replace(/\s+/g, " ").slice(0, 100) || AUTO_TAG;
    prefs({ incoming: cfg });
    tell("Gespeichert");
  };
  tagKind.addEventListener("change", saveTag);
  tagText.addEventListener("input", showTag);
  tagText.addEventListener("change", saveTag);
  const limit = segmented("Automatische Antworten pro Person und Tag", { 5: "5", 10: "10", 20: "20" }, String(cfg.autoLimit || 10));
  limit.addEventListener("change", () => {
    cfg.autoLimit = +limit.value;
    prefs({ incoming: cfg });
  });
  C.append(
    sub(
      "Selbst beantwortet Kyce nur Grüße, Dank und kurze Bestätigungen, und erst nach 30 Sekunden: bis dahin kannst du in der Mitteilung stoppen oder ändern. Immer zu dir: alles andere, Geld, Codes, Adressen, Gesundheit, Dringendes, Links, Fotos, Videos, Sprachnachrichten, Terminänderungen, Gruppen. Höchstens eine automatische Antwort pro Person in 30 Minuten, 20 am Tag insgesamt. Antwortet jemand sofort auf eine automatische Antwort, pausiert Kyce für diese Person bis morgen (Schutz vor Bot-Schleifen). „Nachts ruhig“ unter Antwortvorschläge gilt auch hier.",
    ),
  );
  C.append(head("Abwesenheit und Übersicht"));
  const absent = toggle("Abwesend (Urlaub, unterwegs)", !!cfg.absent?.on);
  const until = field("Bis einschließlich", cfg.absent?.until || "", "date");
  // The message: a ready one or the user's own words; {Name} and {bis} are filled in.
  const ABSENT = {
    weg: "{Name} ist bis {bis} nicht erreichbar und meldet sich danach.",
    urlaub: "{Name} ist bis {bis} im Urlaub und meldet sich danach. 🌴",
    unterwegs: "{Name} ist bis {bis} unterwegs und liest Nachrichten nur selten.",
    krank: "{Name} ist bis {bis} krank und meldet sich, sobald es geht.",
    arbeit: "{Name} ist bis {bis} beruflich eingespannt und antwortet danach.",
  };
  const now = cfg.absent?.text || ABSENT.weg;
  const which = Object.keys(ABSENT).find((k) => ABSENT[k] === now) || "eigen";
  const kind = select("Nachricht", { weg: "Nicht erreichbar", urlaub: "Urlaub", unterwegs: "Unterwegs", krank: "Krank", arbeit: "Beruflich eingespannt", eigen: "Eigener Text" }, which);
  const own = field("Eigener Text ({Name} und {bis} werden ersetzt)", which === "eigen" ? now : "", "area");
  own.rows = 2;
  own.maxLength = 240;
  const absentNote = sub("");
  C.append(absentNote);
  const preview = () => {
    const t = (kind.value === "eigen" ? own.value.trim() || ABSENT.weg : ABSENT[kind.value]);
    const until2 = until.value ? new Date(until.value + "T12:00").toLocaleDateString("de-DE", { weekday: "long", day: "numeric", month: "numeric" }) + "." : "Sonntag, 14.12.";
    own.closest("label").hidden = kind.value !== "eigen";
    absentNote.textContent = "Solange du abwesend bist, schreibt Kyce allen Personen mit „Zwischenantwort, wenn ich nicht reagiere“ nach einer Minute: „" +
      t.replaceAll("{Name}", cfg.ownName || "Dein Name").replaceAll("{bis}", until2.replace(/\.\.$/, ".")) + "“ Einmal am Tag pro Person. Nach dem Datum endet die Abwesenheit von selbst.";
    return t;
  };
  preview();
  const saveAbsent = () => {
    if (absent.checked && !until.value) return tell("Bitte das Datum angeben, bis wann");
    cfg.absent = { on: absent.checked, until: until.value, text: preview() };
    prefs({ incoming: cfg });
    tell(absent.checked ? "Abwesend bis " + until.value : "Abwesenheit beendet");
  };
  absent.addEventListener("change", saveAbsent);
  until.addEventListener("change", () => (preview(), absent.checked && saveAbsent()));
  kind.addEventListener("change", () => (preview(), absent.checked && saveAbsent()));
  own.addEventListener("input", preview);
  own.addEventListener("change", () => absent.checked && saveAbsent());
  const evening = toggle("Abendübersicht um 20:30", cfg.evening !== false);
  evening.addEventListener("change", () => {
    cfg.evening = evening.checked;
    prefs({ incoming: cfg });
  });
  C.append(sub("Abends eine kurze Mitteilung: wem Kyce heute selbst oder mit einer Zwischenantwort geantwortet hat und wer noch auf dich wartet. Nur, wenn es etwas gibt."));
}

// Open reply suggestions: who waits since when, and what Kyce already answered in between.
async function waitingPage(caps) {
  const waiting = (await api("waiting")) || [];
  sheet("Wartet auf dich", () => peoplePage(caps));
  if (!waiting.length) C.append(sub("Gerade wartet niemand auf eine Antwort."));
  for (const w of waiting)
    C.append(
      item(w.relay ? "chat" : "person", w.name + " · " + w.app + (w.time ? " · " + fmt(w.time) : ""),
        [w.relay ? "Hat dir etwas ausrichten lassen" : "", "„" + w.text + "“", w.away ? "Kyce hat geantwortet: „" + w.away + "“" : ""].filter(Boolean).join(" · "),
        () => inspect(w.id)),
    );
}
function personPage(caps, list, i, fresh = false) {
  const r = list[i];
  sheet(r.name || r.number || "Neue Person", () => peoplePage(caps));
  const name = field("Name, wie er im Messenger erscheint", r.name || "");
  const number = field("Telefonnummer (für Nachrichten ohne Namen)", r.number || "", "tel");
  const isGroup = toggle("Das ist eine Gruppe (Name wie im Messenger)", !!r.group);
  C.append(head("Wenn du Kyce schreiben lässt"));
  const writeOptions = { default: "Wie allgemein eingestellt", ask: "Immer fragen" };
  for (const m of caps.messengers || []) writeOptions[m.id] = m.name;
  const write = select("Schreiben mit", writeOptions, r.write || "default");
  const direct = toggle("Ohne Rückfrage senden", !!r.direct);
  C.append(
    sub(
      "Ohne Rückfrage: Kyce fragt nicht nochmal nach. Ist von dieser Person gerade eine Nachricht offen, antwortet Kyce direkt in deren Antwortfeld. Sonst bereitet Kyce die Nachricht im Messenger vor, und du tippst dort auf Senden (Android lässt Apps neue Nachrichten nicht unbemerkt verschicken).",
    ),
  );
  C.append(head("Wenn diese Person dir schreibt"));
  const reply = segmented("Antworten", REPLY, r.reply || "suggest");
  const replyNote = sub("");
  C.append(replyNote);
  const appsHead = make("div", "seglabel", "In diesen Messengern (keiner gewählt = alle)");
  C.append(appsHead);
  const boxes = {};
  for (const [pkg, label] of Object.entries(MESSENGERS)) boxes[pkg] = toggle(label, (r.apps || []).includes(pkg));
  const appsNote = sub("In Signal, Telegram und anderen Messengern kann sich jeder „" + (r.name || "so") + "“ nennen. Selbst antworten, Zwischenantwort und Alarm gelten dort nur, wenn der Messenger hier angehakt ist. WhatsApp und SMS zeigen Unbekannte mit Nummer und gelten immer.");
  C.append(appsNote);
  const tag = toggle("Hinweis anhängen: „" + tagPreview(r.tagText || S.prefs.incoming?.autoTag || AUTO_TAG) + "“", r.tag !== false);
  const ownTag = field("Eigener Hinweis nur für diese Person (leer = wie allgemein)", r.tagText || "");
  ownTag.maxLength = 100;
  ownTag.placeholder = "z. B. (Alexs Assistent, Alex meldet sich gleich ❤️)";
  // "Wenn ich nicht reagiere": an away reply in the third person after the set minutes.
  const awayHead = head("Wenn ich nicht reagiere");
  C.append(awayHead);
  const away = toggle("Zwischenantwort, wenn ich nicht reagiere", !!r.away);
  const awayMin = segmented("Nach", { 0: "Sofort", 5: "5 Min.", 10: "10", 20: "20", 30: "30", 60: "60" }, String(r.awayMin ?? 10));
  const awayDetail = segmented("Was Kyce verraten darf", AWAY_DETAIL, r.awayDetail || "rough");
  const awayAsk = toggle("Fragen, ob ich etwas ausrichten soll", !!r.awayAsk);
  const ownName = field("Dein Vorname (für „… ist gerade beschäftigt“ und Gruppen)", S.prefs.incoming?.ownName || "");
  const awayNote = sub("");
  C.append(awayNote);
  const urgentHead = head("Dringendes");
  C.append(urgentHead);
  const urgent = toggle("Dringendes darf mich durch „Nicht stören“ holen", !!r.urgent);
  const urgentNote = sub("Bei Notfall-Wörtern („Notfall“, „Ruf mich sofort an“, „Unfall“) oder drei Nachrichten in zwei Minuten klingelt Kyce laut, auch bei „Nicht stören“, wenn Kyce den Zugriff auf „Nicht stören“ hat.");
  C.append(urgentNote);
  const note = field("Hinweis zum Ton (optional)", r.note || "", "area");
  note.placeholder = "z. B. meine Frau, locker und herzlich, gern mit Emoji";
  note.rows = 2;
  const explain = () => {
    replyNote.textContent =
      reply.value === "off"
        ? "Keine Vorschläge und keine Antworten für diese Person."
        : reply.value === "suggest"
          ? "Kyce schlägt eine Antwort vor; du sendest, änderst oder verwirfst in der Mitteilung (auch wenn der Messenger allgemein aus ist)."
          : reply.value === "agent"
            ? "Kyce entscheidet bei jeder Nachricht selbst: eine feste Antwort, wo sie passt (Gruß, Dank, Lob, Foto, „Wie geht's?“), sonst sofort der passende nächste Schritt (Kalender, Frage an dich weitergeben, „ist gerade beschäftigt, soll ich etwas ausrichten?“). Was deine eigene Antwort braucht, bleibt für dich als Vorschlag offen."
            : "Sichere, harmlose Antworten sendet Kyce selbst und sagt dir danach Bescheid. Bei Unsicherheit fragt Kyce dich.";
    const show = reply.value !== "off";
    appsHead.hidden = !show;
    for (const b of Object.values(boxes)) b.closest("label").hidden = !show;
    appsNote.hidden = !show || isGroup.checked;
    note.closest("label").hidden = !show;
    const grp = isGroup.checked;
    if (grp) replyNote.textContent = reply.value === "off" ? "Keine Vorschläge für diese Gruppe." : "In Gruppen schlägt Kyce nur vor, und nur, wenn du mit deinem Vornamen oder @ angesprochen wirst. Selbst antwortet Kyce in Gruppen nie.";
    const agent = reply.value === "agent" && !grp;
    tag.closest("label").hidden = grp || (reply.value !== "auto" && !agent && !away.checked);
    ownTag.closest("label").hidden = tag.closest("label").hidden || !tag.checked;
    awayHead.hidden = !show || grp;
    away.closest("label").hidden = !show || grp || agent;
    urgentHead.hidden = !show || grp;
    urgent.closest("label").hidden = !show || grp;
    urgentNote.hidden = !show || grp;
    const on = show && away.checked && !grp && !agent;
    awayAsk.closest("label").hidden = !on;
    (awayMin.closest(".seg") || awayMin.parentElement).hidden = !on;
    (awayDetail.closest(".seg") || awayDetail.parentElement).hidden = !on && !agent;
    ownName.closest("label").hidden = !on && !agent && !(grp && show);
    awayNote.hidden = !on;
    const n = ownName.value.trim() || "Dein Name";
    const example = { none: n + " ist gerade beschäftigt und meldet sich später.", rough: n + " ist gerade in einem Termin und meldet sich danach.", exact: n + " ist bis 15:00 Uhr in einem Termin und meldet sich danach." }[awayDetail.value];
    awayNote.textContent =
      (awayMin.value === "0" ? "Kyce schreibt sofort, wenige Sekunden nach der Nachricht, zum Beispiel: „" : "Hast du nach " + awayMin.value + " Minuten weder im Messenger noch in Kyce reagiert, schreibt Kyce zum Beispiel: „") + example + (awayAsk.checked ? " Soll ich " + n + " etwas ausrichten?" : "") + "“" +
      (awayAsk.checked ? " Was die Person dann schreibt, bekommst du als „Nachricht für dich“, und Kyce bedankt sich einmal: „Danke, ich richte es " + n + " aus!“" : "") + " Nachts (22 bis 7 Uhr): „" + n + (awayDetail.value === "none" ? " meldet sich morgen früh." : " schläft schon und meldet sich morgen früh.") +
      "“ Das gilt auch, wenn „Nachts ruhig“ an ist. Schreibt die Person weiter, antwortet Kyce erneut, frühestens nach 15 Minuten und höchstens fünfmal am Tag. Kalendertitel und Orte verrät Kyce nie. Nie bei Geld, Codes, Links, Betrugsverdacht, Streit, Notfällen und in Gruppen. Hast du den Chat geöffnet oder weggewischt, schickt Kyce nichts.";
  };
  for (const el of [away, awayMin, awayDetail, isGroup, awayAsk, tag]) el.addEventListener("change", explain);
  ownName.addEventListener("input", explain);
  reply.addEventListener("change", explain);
  explain();
  if (!fresh)
    C.append(
      btn("Person entfernen", async () => {
        list.splice(i, 1);
        await savePeople(list);
        peoplePage(caps);
      }, "danger plain"),
    );
  action("Speichern", async () => {
    if (!name.value.trim() && number.value.replace(/\D/g, "").length < 6) return tell("Bitte Name oder Nummer angeben");
    if ((away.checked && reply.value !== "off" || reply.value === "agent" && !isGroup.checked) && !ownName.value.trim()) return tell("Bitte deinen Vornamen für die Zwischenantwort eintragen");
    if (ownName.value.trim() !== (S.prefs.incoming?.ownName || ""))
      await prefs({ incoming: { ...structuredClone(S.prefs.incoming || { apps: {} }), ownName: ownName.value.trim().slice(0, 40) } });
    list[i] = {
      name: name.value.trim(),
      number: number.value.trim(),
      write: write.value,
      direct: direct.checked,
      reply: isGroup.checked && (reply.value === "auto" || reply.value === "agent") ? "suggest" : reply.value,
      group: isGroup.checked,
      awayAsk: awayAsk.checked,
      urgent: urgent.checked,
      apps: Object.entries(boxes).filter(([, b]) => b.checked).map(([p]) => p),
      note: note.value.trim().slice(0, 300),
      tag: tag.checked,
      tagText: ownTag.value.replace(/\s+/g, " ").trim().slice(0, 100),
      away: away.checked,
      awayMin: +awayMin.value,
      awayDetail: awayDetail.value,
    };
    await savePeople(list);
    tell("Gespeichert");
    peoplePage(caps);
  });
}

// "Für alle in <Messenger>": one rule for every saved contact in that messenger, with exceptions.
// A person's own rule always wins; groups and unknown numbers never count.
function everyonePage(caps, pkg) {
  const cfg = structuredClone(S.prefs.incoming || { apps: {} });
  cfg.everyone = cfg.everyone || {};
  const e = structuredClone(cfg.everyone[pkg] || { reply: "off", except: [] });
  e.except = e.except || [];
  sheet("Alle in " + MESSENGERS[pkg], () => peoplePage(caps));
  C.append(sub("Gilt für jeden gespeicherten Kontakt, der dir in " + MESSENGERS[pkg] + " schreibt, außer den Ausnahmen. Personen mit eigener Regel behalten ihre Regel. Gruppen und unbekannte Nummern zählen nie dazu."));
  const reply = segmented("Antworten", REPLY, e.reply || "off");
  const note = sub("");
  C.append(note);
  const away = toggle("Zwischenantwort, wenn ich nicht reagiere", !!e.away);
  const awayMin = segmented("Nach", { 0: "Sofort", 5: "5 Min.", 10: "10", 20: "20", 30: "30", 60: "60" }, String(e.awayMin ?? 10));
  const awayDetail = segmented("Was Kyce verraten darf", AWAY_DETAIL, e.awayDetail || "none");
  const awayAsk = toggle("Fragen, ob ich etwas ausrichten soll", !!e.awayAsk);
  const ownName = field("Dein Vorname (für „… ist gerade beschäftigt“)", cfg.ownName || "");
  const tag = toggle("Hinweis anhängen: „" + tagPreview(S.prefs.incoming?.autoTag || AUTO_TAG) + "“", e.tag !== false);
  if (!["com.whatsapp", "com.whatsapp.w4b", "com.google.android.apps.messaging"].includes(pkg))
    C.append(sub("In " + MESSENGERS[pkg] + " kann jeder den Namen eines Kontakts übernehmen. Die Zwischenantwort verrät hier deshalb nichts über deinen Tag."));
  C.append(head("Ausnahmen"));
  const box = make("div", "");
  C.append(box);
  const paint = () => {
    box.replaceChildren();
    if (!e.except.length) box.append(sub("Keine Ausnahmen."));
    e.except.forEach((n, i) => box.append(item("person", n, "Tippen zum Entfernen", () => (e.except.splice(i, 1), paint()))));
  };
  paint();
  const add = field("Name hinzufügen (wie im Messenger)", "");
  C.append(
    btn("Hinzufügen", () => {
      const n = add.value.trim();
      if (n && !e.except.includes(n)) e.except.push(n);
      add.value = "";
      paint();
    }, "plain"),
    btn("Aus Kontakten auswählen", async () => {
      const c = await pick("contact");
      if (!c) return;
      const n = String(c).split(" · ")[0].trim();
      if (n && !e.except.includes(n)) e.except.push(n);
      paint();
    }, "plain"),
  );
  const show = () => {
    const vis = reply.value !== "off", agent = reply.value === "agent";
    for (const el of [away, awayAsk, tag]) el.closest("label").hidden = !vis;
    away.closest("label").hidden = !vis || agent;
    (awayMin.closest(".seg") || awayMin.parentElement).hidden = !vis || agent || !away.checked;
    (awayDetail.closest(".seg") || awayDetail.parentElement).hidden = !vis || !(agent || away.checked);
    awayAsk.closest("label").hidden = !vis || agent || !away.checked;
    ownName.closest("label").hidden = !vis || !(agent || away.checked);
    note.hidden = !agent;
    note.textContent = "Automatisch: Kyce entscheidet bei jeder Nachricht selbst. Eine feste Antwort, wo sie passt, sonst sofort der nächste Schritt (Kalender, Frage an dich weitergeben, „ist gerade beschäftigt, soll ich etwas ausrichten?“). Immer nur eins, nie in falscher Reihenfolge.";
  };
  for (const el of [reply, away]) el.addEventListener("change", show);
  show();
  action("Speichern", async () => {
    if ((away.checked && reply.value !== "off" || reply.value === "agent") && !ownName.value.trim()) return tell("Bitte deinen Vornamen für die Zwischenantwort eintragen");
    cfg.ownName = ownName.value.trim().slice(0, 40);
    cfg.everyone[pkg] = { reply: reply.value, away: away.checked, awayMin: +awayMin.value, awayDetail: awayDetail.value, awayAsk: awayAsk.checked, tag: tag.checked, except: e.except };
    await prefs({ incoming: cfg });
    tell("Gespeichert");
    peoplePage(caps);
  });
}

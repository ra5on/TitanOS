// Knowledge: documents, notes, search and the dreaming review.
"use strict";
async function importDoc() {
  if (await pick("document", { owner })) {
    tell("Text ins Wissen übernommen");
    if (tab === 2) await documents();
  }
}
function note() {
  sheet("Wissen hinzufügen");
  let title = field("Titel"),
    body = field("Wissen", "", "area");
  body.rows = 7;
  action("Übernehmen", async () => {
    await api("note", {
      owner,
      title: title.value || short(body.value),
      text: body.value,
    });
    close();
    await documents();
  });
}
async function documents() {
  let current = owner,
    list = await api("docs", { owner, offset: expanded * 100 });
  if (tab !== 2 || owner !== current) return;
  pane.replaceChildren(
    row(
      btn("Notiz", note, "tinted", "plus"),
      btn("Datei", importDoc, "", "file"),
      ico("search", "Wissen durchsuchen", lookup),
    ),
  );
  pane.append(
    item(
      "moon",
      "Träumen",
      dreams[agent().dream || "off"] +
        " · " +
        S.facts.filter((p) => p.owner === owner).length +
        " Vorschläge",
      dream,
    ),
  );
  if (expanded)
    pane.append(
      btn("Zurück", () => {
        expanded--;
        return documents();
      }),
    );
  if (!list.length)
    pane.append(
      make(
        "p",
        "empty",
        "Hier sammelt " +
          agent().name +
          " eigene Notizen, Dokumente und Erinnerungen.",
      ),
    );
  for (let d of list)
    pane.append(
      item(
        d.memory ? "moon" : "file",
        short(d.name),
        short(d.summary, 100),
        () => doc(d),
      ),
    );
  if (list.length === 100)
    pane.append(
      btn("Weiter", () => {
        expanded++;
        return documents();
      }),
    );
}
function lookup() {
  sheet("Wissen durchsuchen");
  let query = field("Suchwörter"),
    list = make("div", "col");
  C.append(list);
  action("Suchen", async () => {
    list.replaceChildren();
    for (let r of await api("lookup", { owner, query: query.value }))
      list.append(item("file", r.name, short(r.text, 240), () => doc(r, lookup)));
    if (!list.children.length) list.append(sub("Keine Treffer"));
  });
}
async function doc(d, back) {
  sheet(short(d.name, 66), back);
  let offset = 0,
    body = make("div", "prose");
  if (d.memory)
    C.append(btn("Quellgespräch", () => inspect(d.source), "plain"));
  let next = btn("Weiterlesen", moreText, "plain");
  C.append(body, next);
  async function moreText() {
    const text = await api("body", { id: d.id, offset });
    body.append(text);
    offset += 32;
    next.hidden = text.length < 43000;
  }
  action(
    "Entfernen",
    () =>
      erase("doc", d.id, "Dieser Wissenseintrag wird gelöscht.", () => doc(d)),
    "danger",
  );
  if (d.chars <= 42000)
    action("Bearbeiten", async () => {
      sheet("Wissen bearbeiten", () => doc(d));
      let v = field("Text", body.textContent, "area");
      v.rows = 9;
      action("Speichern", async () => {
        let id = await api("note", { owner, title: d.name, text: v.value });
        if (id !== d.id) await api("remove", { kind: "doc", id: d.id });
        close();
        await documents();
      });
    });
  await moreText();
}
// Dreaming on its own page: the mode, a run now, open suggestions, and everything Kyce
// remembers, each editable or removable.
async function dream() {
  const a = agent();
  const mems = await api("memories", { owner });
  sheet("Träumen");
  C.append(
    sub(
      "Etwa täglich beim Laden liest " + a.name + " deine eigenen Nachrichten und merkt sich, was dauerhaft gilt: Wohnort, Familie, Vorlieben, Termine mit Datum. Fremde Nachrichten fließen nie ein.",
    ),
  );
  const mode = segmented("Modus", { off: "Aus", ask: "Fragen", important: "Wichtiges fragen", auto: "Automatisch" }, a.dream || "off");
  mode.addEventListener("change", safe(async () => {
    await api("saveAgent", { ...agent(), dream: mode.value });
    await reload();
    tell(dreams[mode.value]);
  }));
  C.append(sub("Aus: nichts merken. Fragen: jeder Vorschlag wartet auf dich. Wichtiges fragen: nur Heikles wartet. Automatisch: Kyce übernimmt selbst, du kannst unten alles ändern."));
  if ((a.dream || "off") !== "off")
    C.append(
      btn("Jetzt auswerten", async () => {
        const id = await api("submit", { kind: "dream", owner, question: "Träumen" });
        close();
        go(3);
        await inspect(id);
      }, "tinted", "moon"),
    );
  // Open suggestions: preselected, one tap saves them all, edits included.
  const facts = S.facts.filter((f) => f.owner === owner);
  if (facts.length) {
    C.append(head("Vorschläge · " + facts.length));
    const choices = [];
    for (const f of facts) {
      const card = make("div", "fact-card");
      const check = toggle(short(f.text, 70), true, card),
        text = field("Text", f.text, "area", card);
      if (f.replaces) card.append(sub("Ersetzt: " + f.replaces));
      card.append(btn("Zur Quelle", () => inspect(f.source), "plain"));
      C.append(card);
      choices.push([f.id, check, text]);
    }
    C.append(
      row(
        btn("Übernehmen", async () => {
          for (const [id, c, t] of choices) await api("fact", { id, text: c.checked ? t.value : "" });
          await reload();
          await dream();
        }, "primary"),
        btn("Alle verwerfen", async () => {
          for (const [id] of choices) await api("fact", { id, text: "" });
          await reload();
          await dream();
        }, "plain"),
      ),
    );
  }
  const facts_ = mems.filter((m) => !m.lesson),
    ways = mems.filter((m) => m.lesson);
  C.append(head("Gemerkt · " + facts_.length));
  if (!facts_.length) C.append(sub("Noch nichts. Erzähl etwas über dich, zum Beispiel „Ich wohne in 56170“."));
  for (const m of facts_)
    C.append(item("moon", m.text, "Seit " + fmtDay(m.time) + (m.today !== m.text + " (Stand " + fmtDay(m.time) + ")" ? " · " + m.today.replace(/^.*\(Stand [^;)]*;?\s*/, "").replace(/\)$/, "") : ""), () => memoryEdit(m)));
  if (ways.length) {
    C.append(head("Gelernte Wege · " + ways.length), sub("Was beim zweiten Versuch funktioniert hat, zum Beispiel bei der Websuche."));
    for (const m of ways) C.append(item("check", m.text.replace(/^Erfahrung · /, ""), "Seit " + fmtDay(m.time), () => memoryEdit(m)));
  }
  C.append(item("plus", "Selbst etwas eintragen", "Eine Erinnerung von Hand", () => memoryEdit(null)));
}
const fmtDay = (t) => new Date(t).toLocaleDateString("de-DE", { day: "numeric", month: "numeric", year: "numeric" });

function memoryEdit(m) {
  sheet(m ? "Erinnerung" : "Neue Erinnerung", dream);
  const text = field("Text", m ? m.text : "", "area");
  text.maxLength = 1000;
  if (m) C.append(sub("Gelernt am " + fmtDay(m.time) + ". Angaben wie „21. Woche“ oder „in 3 Wochen“ rechnet Kyce ab diesem Tag weiter."));
  if (m)
    C.append(
      btn("Vergessen", async () => {
        await api("remove", { kind: "doc", id: m.id });
        tell("Vergessen");
        await dream();
      }, "plain danger"),
    );
  action("Speichern", async () => {
    const value = text.value.trim();
    if (!value) throw new Error("Bitte einen Text eingeben.");
    if (m) await api("editMemory", { id: m.id, owner, text: value });
    else await api("note", { owner, title: short(value, 56), text: value, memory: true });
    await dream();
  });
}

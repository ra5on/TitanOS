// Chat composer: input, modes, sending, stopping, attachments and editing text.
"use strict";
let composerKey;
function compose() {
  if (!S) return;
  const key = [
    owner,
    mode,
    agent(mode.slice(5))?.name,
    photo,
    pending?.id,
    speech,
    talking,
    thread,
  ].join();
  if (composerKey === key) return;
  composerKey = key;
  projectChip();
  let b = $("#composebar");
  b.replaceChildren(
    ico("plus", "Foto und mehr", attachments),
    btn(
      short(modeNames[mode] || agent(mode.slice(5))?.name || "Teamauftrag", 18),
      modes,
      "mode plain",
      "down",
    ),
    make("div", "grow"),
  );
  b.append(
    ico(
      speech || talking ? "x" : "wave",
      speech || talking ? "Gespräch beenden" : "Sprachgespräch",
      () => (speech || talking ? endLive() : startVoice()),
      speech ? "tinted" : "plain",
    ),
  );
  b.append(
    ico(
      pending ? "stop" : "up",
      pending ? "Auftrag stoppen" : "Senden",
      () => (pending ? stopJob(pending) : send()),
      "primary",
    ),
  );
  const extras = $("#extras");
  extras.replaceChildren();
  if (photo)
    extras.append(
      image(photo, "thumb"),
      btn("Anpassen", localEdit, "plain", "edit"),
      ico("x", "Anhang entfernen", async () => {
        await api("remove", { kind: "photo", id: photo });
        photo = "";
        renderChat();
      }),
    );
}
function modes() {
  sheet("Arbeitsweise");
  for (let [k, title] of Object.entries(modeNames))
    C.append(
      item(
        { "": "chat", search: "search", deep: "book", photo: "photo" }[k],
        title,
        {
          "": "Der Agent wählt erlaubte Werkzeuge.",
          search: "Eine Suchfrage mit verlinkten Quellen.",
          deep: "Bis zu vier Suchfragen. Mehrere Modellaufrufe.",
          photo: "Benötigt ein Bild und ein Gemini-Bildmodell.",
        }[k],
        () => {
          mode = k;
          close();
          compose();
        },
      ),
    );
  const team = (agent().links || []).map((id) => agent(id)).filter(Boolean);
  if (team.length) {
    C.append(
      head("Auftrag an ausgewählte Agenten"),
      sub(
        "Die Agenten bearbeiten die Frage nacheinander. Der Hauptagent fasst ihre Antworten zusammen.",
      ),
    );
    const selected = team.map((a) =>
      toggle(
        a.name + " · " + (model(a)?.name || "Kein Modell"),
        mode.includes(a.id),
      ),
    );
    action("Team verwenden", () => {
      let ids = team.filter((a, i) => selected[i].checked).map((a) => a.id);
      if (!ids.length || ids.length > 6)
        throw new Error("Bitte ein bis sechs Agenten wählen.");
      mode = "team:" + ids.join(",");
      close();
      compose();
    });
  }
}
async function send() {
  let question = entry.value.trim();
  if (pending) return inspect(pending.id);
  if (!question) {
    entry.focus();
    return;
  }
  let frame = video ? await snapshot() : photo;
  if (mode === "photo" && !frame) throw new Error("Bitte ein Bild anhängen.");
  if (frame && model()?.vision === false)
    throw new Error("Dieses Modell ist für Text eingerichtet.");
  const job = await api("submit", {
    kind: "chat",
    question,
    image: frame,
    owner,
    thread,
    mode,
    screen:
      !!$("#screenChip.on") ||
      (!!$("#screenChip") &&
        !$("#screenChip").dataset.set &&
        /\b(das|dies\w*|hier|bildschirm|seite|text|zusammenfass\w*|übersetz\w*|erklär\w*|antwort\w* darauf)\b/i.test(
          question,
        )),
    shared: sharedText && question.includes(sharedText.slice(0, 40)),
  });
  sharedText = "";
  if (speech) awaitJob = job;
  photo = "";
  entry.value = "";
  fit();
  // A keyboard stays in the input for the next question; a touch screen closes its keyboard.
  if (enterSends()) entry.focus();
  else entry.blur();
  follow = true;
  await refresh();
}
async function stopJob(j) {
  await api("cancel", { id: j.id });
  endLive();
  await refresh();
}
function pick(mode, options = {}) {
  return api("pick", { mode, ...options });
}
function attachments() {
  sheet("Zur Nachricht");
  if(S.links.some(l=>l.id==="titan"&&l.state==="paired"))C.append(item("book","TitanOS-Daten verwenden","Quelle für das gewählte Modell auswählen",nasSource));
  C.append(
    head("Anhängen"),
    item("photo", "Foto", "Aus der Galerie, geht mit der Frage mit", async () => {
      close();
      let file = await pick("image");
      if (file) {
        if (photo) await api("remove", { kind: "photo", id: photo });
        photo = file;
        renderChat();
      }
    }),
    item("camera", "Kamera", "Live-Bild zu jeder Frage", cameraInfo),
    item("file", "Dokument", "PDF, Word oder Text als Wissen", async () => {
      close();
      await importDoc();
    }),
    head("Einfügen"),
    item("person", "Kontakt", "Name und Nummer einfügen", async () => {
      close();
      let c = await pick("contact");
      if (c) {
        entry.value += (entry.value ? " " : "") + c;
        fit();
      }
    }),
    item("edit", "Text bearbeiten", "Korrigieren, kürzen, übersetzen", () =>
      editText(entry.value),
    ),
    head("Mehr"),
    item("more", "Werkzeuge", "Android, Internet und Verbindungen", () => toolsMenu(attachments)),
  );
}
function editText(value) {
  sheet("Textwerkstatt");
  const text = field("Text", value, "area");
  text.rows = 9;
  C.append(
    row(
      ...["Korrigieren", "Kürzen", "Umformulieren", "Übersetzen"].map((x) =>
        btn(x, () => {
          go(0);
          entry.value = x + ":\n\n" + text.value;
          fit();
          close();
        }),
      ),
    ),
  );
  C.append(
    row(
      btn("Teilen", () => api("share", { text: text.value })),
      btn("Datei", () => pick("saveText", { text: text.value })),
      btn("Kopieren", () => api("copy", { text: text.value })),
    ),
  );
  C.append(
    btn(
      "Ins Wissen übernehmen",
      async () => {
        await api("note", {
          owner,
          title: short(text.value, 60),
          text: text.value,
        });
        tell("Gespeichert für " + agent().name);
      },
      "plain",
      "book",
    ),
  );
  if (returnable)
    C.append(
      btn(
        "In Ursprungs-App übernehmen",
        () => api("return", { text: text.value }),
        "tinted",
      ),
    );
  action("In Chat einfügen", () => {
    go(0);
    entry.value = text.value;
    fit();
    close();
  });
}

"use strict";
function abilities() {
  sheet("Fähigkeiten");
  C.append(
    sub(
      "Beide Geräte kennen diese Abläufe. Welche davon verfügbar sind, hängt von Modell, Gerät, Diensten und Rechten ab.",
    ),
  );
  const q = field("Funktion oder Gerät suchen", ""),
    list = make("div", "col");
  C.append(list);
  const draw = () => {
    list.replaceChildren();
    for (const row of capabilityCatalog.filter((r) =>
      (r.platform + " " + r.id + " " + r.title).toLowerCase().includes(q.value.toLowerCase()),
    )) {
      const box = make("details", "", make("summary", "", row.platform + " · " + row.title));
      if (row.description) box.append(sub(row.description));
      if (row.example)
        box.append(
          btn(row.example, () => {
            close();
            go(0);
            entry.value = (location.hash === "#nas" ? "Handy: " : "") + row.example;
            fit();
            entry.focus();
          }),
        );
      list.append(box);
    }
  };
  q.oninput = draw;
  draw();
}
function nasSource() {
  sheet("TitanOS-Daten", attachments);
  C.append(
    sub(
      "Nur für Lesezugriffe, die in TitanOS auf Automatisch stehen. Du prüfst das Ergebnis vor der Übernahme in deine Frage.",
    ),
  );
  const tool = select(
    "Quelle",
    {
      contacts_search: "Kontakte",
      calendar_search: "Kalender",
      mail_search: "Mail",
      notes_search: "Notizen",
      files_search: "Fotos und Dateien",
    },
    "contacts_search",
  );
  const q = field("Suchbegriff", ""),
    root = field("Freigabe für Dateien, z. B. share/Fotos", "");
  const today = new Date().toLocaleDateString("sv-SE"),
    from = field("Kalender ab", today),
    to = field("Kalender bis", today);
  from.type = to.type = "date";
  action("Abrufen", async () => {
    const args = { query: q.value };
    if (tool.value === "calendar_search") {
      args.from = from.value;
      args.to = to.value;
    }
    if (tool.value === "files_search") args.root = root.value;
    const text = await api("nasSource", { tool: tool.value, args });
    sheet("Ergebnis aus TitanOS", nasSource);
    C.append(
      sub(
        "Beim Senden erhält das gewählte Modell diese Daten · " + (model()?.name || "Kein Modell"),
      ),
      make("p", "prose", text),
    );
    action("An Frage anhängen", () => {
      sharedText = text;
      entry.value += "\n\nQuelle aus TitanOS\n" + text;
      fit();
      close();
      entry.focus();
    });
  });
}

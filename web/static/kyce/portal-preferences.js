"use strict";
async function portalPage(back) {
  const state = await api("portal");
  sheet("Kyce in TitanOS", back);
  C.append(
    sub(
      "Das gekoppelte Konto kann bei aktiver Verbindung deine Handy-Chats, Profile, Projekte, Nachrichten und dein Wissen lesen. Ein Stand von Profilen und Einstellungen samt Kontaktregeln bleibt auf dem NAS auch offline lesbar, bis du das Gerät dort beendest.",
    ),
  );
  const on = toggle("Fernzugriff erlauben", state.on);
  const write = toggle("Aufträge starten, Wissen bearbeiten und Antworten senden", state.write);
  const rules = toggle("Profile, Einstellungen und automatische Antworten ändern", state.rules);
  const chats = toggle(
    "Abgeschlossene Chats von " + agent().name + " und TitanOS abgleichen",
    state.chats,
  );
  if (state.synced) C.append(sub("Letzter Abgleich · " + new Date(state.synced).toLocaleString()));
  const memory = toggle(
    "Erinnerungen von " + agent().name + " und TitanOS beidseitig verwenden",
    state.memory,
  );
  C.append(
    sub(
      "Die freigegebenen Erinnerungen können an das jeweils gewählte Modell gehen. Eine Änderung der Freigaben verwirft offene Aufträge der bisherigen Freigabe. " +
        (state.status || ""),
    ),
  );
  action("Speichern", async () => {
    await api("portal", {
      on: on.checked,
      write: write.checked,
      rules: rules.checked,
      memory: memory.checked,
      chats: chats.checked,
      owner,
    });
    await back();
  });
}

async function outboxPage() {
  sheet("TitanOS-Aufträge");
  const text = field("Auftrag", "", "area");
  C.append(
    sub(
      "Kyce wartet, bis TitanOS erreichbar ist. Das Ergebnis und offene Freigaben stehen unter TitanOS.",
    ),
  );
  action("Auftrag vormerken", async () => {
    await api("nasQueue", { text: text.value });
    await outboxPage();
  });
  for (const job of await api("nasQueue"))
    C.append(
      item(
        "chat",
        job.text,
        job.error ||
          (job.taken
            ? "Übernommen"
            : job.claimed
              ? "Wartet auf Bestätigung"
              : "Wartet auf TitanOS"),
        async () => {
          if (job.claimed) return api("openNAS");
          confirmAction(
            "Auftrag zurückziehen?",
            job.text,
            "Zurückziehen",
            async () => {
              await api("nasQueue", { withdraw: job.id });
              await outboxPage();
            },
            outboxPage,
          );
        },
      ),
    );
}
async function offlinePage() {
  sheet("Offline verfügbar");
  C.append(
    sub(
      "Du wählst einzelne Kopien und aktualisierst sie selbst. Beim Trennen in Kyce werden diese Kopien entfernt.",
    ),
    item("folder", "Fotos und Dateien auswählen", "TitanOS-Freigaben", () =>
      offlineBrowse({ op: "roots" }, offlinePage),
    ),
    item("mail", "Mails auswählen", "Nachrichtentext ohne Anhänge", () =>
      offlineBrowse({ op: "accounts" }, offlinePage),
    ),
  );
  for (const f of await api("offline", { op: "list" }))
    C.append(
      item("file", f.name, fmt(f.time), () => {
        sheet(f.name, offlinePage);
        const run = (op) => api("offline", { op, id: f.id });
        C.append(
          btn("Öffnen", async () => {
            const text = await run("open");
            if (f.mail) {
              sheet(f.name, offlinePage);
              C.append(make("p", "prose", text));
            }
          }),
          btn("Aktualisieren", async () => {
            await run("refresh");
            await offlinePage();
          }),
          btn(
            "Offlinekopie entfernen",
            async () => {
              await run("forget");
              await offlinePage();
            },
            "plain danger",
          ),
        );
      }),
    );
}
async function offlineBrowse(req, back) {
  const result = await api("offline", req),
    here = () => offlineBrowse(req, back);
  sheet(req.path || req.folder || "TitanOS", back);
  for (const f of result.list || result.messages || []) {
    const name = f.subject || f.email || f.name || "(ohne Betreff)";
    const next = {
      roots: { op: "files", root: f.id, path: "" },
      files: {
        ...req,
        op: f.dir ? "files" : "file",
        path: [req.path, f.name].filter(Boolean).join("/"),
      },
      accounts: { op: "folders", account: f.id },
      folders: { op: "messages", account: req.account, folder: f.path },
      messages: { ...req, op: "mail", uid: f.uid },
    }[req.op];
    const leaf = ["mail", "file"].includes(next.op);
    C.append(
      item(leaf ? "download" : "folder", name, leaf ? "Offline speichern" : "Öffnen", async () => {
        if (!leaf) return offlineBrowse(next, here);
        await api("offline", { ...next, name });
        tell("Offline gespeichert");
      }),
    );
  }
  if (result.next)
    C.append(btn("Weitere", () => offlineBrowse({ ...req, before: result.next }, here)));
}

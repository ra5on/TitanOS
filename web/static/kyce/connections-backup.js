// Backup to folders and WebDAV, and archives.
"use strict";
function backup() {
  sheet("Sicherung");
  let p = S.prefs;
  C.append(
    sub(
      "Enthält Agenten, Gespräche, Erinnerungen und importierte Texte. Bilder, Originaldateien, Modelle, Kontoverbindungen und Zugangsschlüssel bleiben außen vor.",
    ),
    item(
      "file",
      "Archiv erstellen",
      "Speicherort und optionales Passwort wählen.",
      () => archive("export"),
    ),
    item(
      "lock",
      "Wiederherstellen",
      "Ersetzt Agenten, Wissen und Gespräche.",
      () => archive("restore"),
    ),
    head("Automatische Sicherung"),
    sub(
      "Etwa täglich beim Laden. Wähle einen beschreibbaren TitanOS-, lokalen oder Cloud-Ordner. Manche Anbieter erlauben nur einzelne Dateien. Jede Sicherung erzeugt eine neue Datei.",
    ),
    item(
      "book",
      p.tree && !p.dav ? "Aktiv · Android-Ordner" : "Android-Ordner wählen",
      p.tree && !p.dav ? decodeURI(p.tree) : "Android-Dateiauswahl",
      async () => {
        if (await pick("tree")) {
          await sync();
          backup();
        }
      },
    ),
  );
  let web = S.links.find((x) => x.id === "dav");
  C.append(
    item(
      "link",
      p.dav ? "Aktiv · WebDAV" : "WebDAV verbinden",
      web?.url || "HTTPS · zum Beispiel Nextcloud",
      () => webdav(web),
    ),
  );
  if (web)
    C.append(
      btn(
        "Archive auf WebDAV",
        async () => {
          const files = await api("davList");
          sheet("Auf WebDAV", backup);
          if (!files.length) C.append(sub("Keine passenden Archive gefunden."));
          for (let file of files.slice(0, 200))
            C.append(
              item("lock", file, "Zur Wiederherstellung auswählen", () =>
                archive("restore", file),
              ),
            );
        },
        "tinted",
      ),
    );
  if (p.tree || p.dav) {
    C.append(
      item(
        "lock",
        p.auto ? "Zeitplan aktiv" : "Zeitplan aus",
        p.locked ? "Mit Passwort" : "Ohne Passwort",
        () => archive("auto"),
      ),
      btn("Jetzt in den Ordner sichern", async () => {
        const run = async () => {
          let id = await api("submit", {
            kind: "backup",
            question: "Sicherung",
          });
          close();
          go(3);
          await inspect(id);
        };
        if (p.locked) await run();
        else
          confirmAction(
            "Ohne Passwort speichern?",
            "Alle mit Dateizugriff können das Archiv lesen.",
            "Sichern",
            run,
            backup,
          );
      }),
    );
  }
  if (S.last.time)
    C.append(sub("Rückleseprüfung bestanden · " + fmt(S.last.time)));
}
function webdav(cfg) {
  sheet("WebDAV-Ziel", backup);
  const p = cfg || { type: "dav", id: "dav", name: "WebDAV" };
  const url = field("Bestehender Sicherungsordner · HTTPS", p.url, "url"),
    user = field("Benutzername", p.user),
    key = secretField(p, "App-Passwort");
  C.append(
    sub(
      "Der Ordner muss Schreiben und Lesen unterstützen. Nach einem Zielwechsel den Sicherungszeitplan erneut aktivieren.",
    ),
  );
  if (cfg)
    C.append(
      btn(
        "Zugang entfernen",
        () =>
          erase(
            "link",
            "dav",
            "Archive auf dem Server bleiben erhalten.",
            backup,
            backup,
          ),
        "danger plain",
      ),
    );
  action("Als Ziel wählen", async () => {
    await api("saveLink", {
      ...p,
      url: url.value.trim(),
      user: user.value.trim(),
      ...key(),
    });
    await sync();
    backup();
  });
}
function archive(type, file) {
  sheet(
    type === "auto"
      ? "Zeitplan"
      : type === "export"
        ? "Archiv erstellen"
        : "Archiv einlesen",
    backup,
  );
  let restoring = type === "restore",
    p = S.prefs;
  let schedule = type === "auto" ? toggle("Beim Laden sichern", p.auto) : null;
  let enc = toggle(
    restoring ? "Archiv hat ein Passwort" : "Passwortschutz",
    type === "auto" ? p.locked : true,
  );
  let pw = field("Passwort", "", "password"),
    pw2 = !restoring ? field("Passwort wiederholen", "", "password") : null;
  if (p.locked && type === "auto") pw.placeholder = "Leer zum Beibehalten";
  enc.onchange = () => {
    for (let v of [pw, pw2]) if (v) v.parentNode.hidden = !enc.checked;
  };
  enc.onchange();
  C.append(
    sub(
      restoring
        ? "Nur eigene Archive öffnen. Nach dem Einlesen Modelle und Freigaben neu setzen. Hintergrundfunktionen sind anschließend aus."
        : "Ohne Passwort kann jeder mit Dateizugriff die Sicherung lesen. Ein vergessenes Passwort kann Kyce nicht wiederherstellen.",
    ),
  );
  action(
    restoring ? "Weiter" : type === "auto" ? "Übernehmen" : "Archiv erstellen",
    async () => {
      const keep =
        type === "auto" && enc.checked && p.locked && !pw.value && !pw2.value;
      if (
        enc.checked &&
        !keep &&
        (!pw.value ||
          (!restoring && (pw.value !== pw2.value || pw.value.length < 10)))
      )
        throw new Error(
          "Passwort prüfen. Neue Passwörter benötigen mindestens zehn Zeichen.",
        );
      let password = keep ? undefined : enc.checked ? pw.value : "";
      if (schedule) {
        await api("auto", { enabled: schedule.checked, password });
        await sync();
        backup();
        return;
      }
      const apply = async () => {
        if (
          file
            ? await api("davRestore", { file, password })
            : await pick(type, { password })
        ) {
          close();
          await reload();
          if (restoring) {
            await switchTo(owner);
            go(0);
          }
          tell(
            restoring ? "Archiv übernommen" : "Archiv geschrieben und geprüft",
          );
        }
      };
      if (restoring)
        confirmAction(
          "Daten ersetzen?",
          "Alle bisherigen Agenten, Gespräche und Wissenseinträge werden nach erfolgreicher Prüfung durch die Archivdaten ersetzt.",
          file ? "Einlesen" : "Datei wählen",
          apply,
          backup,
        );
      else await apply();
    },
  );
}

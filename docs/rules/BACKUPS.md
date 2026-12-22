# Backups und Sicherung des Sticks

Festgelegte Regeln (aus CLAUDE.md). Inhaltlich unverändert aus der Projektdatei `CLAUDE.md` hierher verschoben (30.10.2026); sie gelten weiter verbindlich. Kernregeln stehen in `CLAUDE.md`, das Verzeichnis aller Regeldateien in `docs/rules/README.md`. Neue Regeln dieses Bereichs hier ergänzen. Verweise wie „siehe unten“ oder „siehe ‚Zugang‘“ beziehen sich auf die frühere Gesamtdatei; den genannten Abschnitt über `docs/rules/README.md` finden.

Bereich: Datensicherung, Stick-/Konfigurationssicherung, USB-Kopie, SMB-Kopie, Meldungstöne.

## Backups (aus Abschnitt „Web-UI“)

**Backups** (Einstellungen › Sicherungen › Datensicherung, nur für Besitzer und Administratoren)
- **Persönlicher Sicherungsauftrag (1.28):** Das Konto wählt seine PIM-Sammlungen unter „Mein Konto“. Ein eigener restic-Auftrag sichert die Datei `TitanOS-<konto>.tar.age`. Jedes Archiv wird mit dem öffentlichen age-Schlüssel des Kontos verschlüsselt. Nur das Konto erhält den privaten Schlüssel. Bei einer Änderung der Auswahl während des Laufs wird kein Stand angelegt. Eine neue Freigabe mit anderem Schlüssel oder ein neu angelegtes gleichnamiges Konto muss dem Auftrag neu zugeordnet werden. Der Ablauf zur Rückholung steht in [Kalender, Kontakte und Aufgaben](../KALENDER.md#sicherung).
- Paket `backup`, Werkzeug restic (Debian-Paket, rund 24 MB). Ein Auftrag sichert Freigaben an ein Ziel: anderes Volume dieses NAS (nie dasselbe wie das der Freigaben), S3-kompatibler Speicher, ein Server über SFTP oder ein restic-REST-Server. Aufträge in `/config/backup/jobs.json`.
- Jeder Auftrag bekommt beim Anlegen ein zufälliges Passwort, mit dem restic verschlüsselt. Die Seite zeigt es direkt danach und später nach erneuter Passwort-Eingabe – ohne dieses Passwort ist ein Backup wertlos, wenn das NAS verloren geht. Geheimnisse des Ziels (Secret Key, Passwort des REST-Servers) gibt die API nie heraus; sie stehen nur in der Umgebung von restic, nie auf einer Kommandozeile. Ein leeres Geheimnis beim Bearbeiten behält das gespeicherte nur für denselben Server und dasselbe Konto (S3: Typ, Endpoint, Access Key; REST: Typ, Adresse, Benutzer), sonst muss es neu eingegeben werden.
- Auftragsnamen `smb`, `target`, `progress`, `folders` und `ssh-key` (ohne Rücksicht auf Groß-/Kleinschreibung) sind für feste Routen neben `/api/v1/backups/{id}` reserviert. Ein Formular mit `destination`, das an `PUT /backups/smb` bzw. `/backups/target` geht, wird als Änderung des gleichnamigen Auftrags behandelt.
- SFTP: Das NAS hat einen eigenen Schlüssel (`/config/backup/ssh/id_ed25519`), den die Seite zum Eintragen auf dem Server zeigt. Der Server wird beim ersten Verbinden gemerkt (`known_hosts`); meldet sich später ein anderer unter dem Namen, bricht das Backup ab. Während eines Laufs liegen Schlüssel und `known_hosts` in einem eigenen Ordner je Aufruf unter `/run/titanos-backup` (Snapshots ansehen während eines Laufs nimmt dem Backup den Schlüssel nicht weg); neu gelernte Server werden mit dem gespeicherten `known_hosts` zusammengeführt. Ist `known_hosts` auf dem Stick nicht lesbar (nicht bloß fehlend), bricht der Aufruf ab.
- Zeitplan wie unten beschrieben; ein verpasster Termin wird nach dem Start nachgeholt, das erste Backup beginnt gleich nach dem Anlegen. Aufbewahren: siehe „Aufbewahren“ unten. Ein Auftrag nach dem anderen.
- Ausgelassen werden `.recycle` und halbe Uploads (`*.titanos-part`). Der Cache von restic und was ein Auftrag über seine Läufe weiß, liegen auf dem Volume der ersten Freigabe (`.titanos/backup/`), nicht im RAM und nicht auf dem Stick.
- Wiederherstellen: ein Stand in einen neuen Ordner `/mnt/<volume>/restored/<auftrag>-<zeit>-<zufall>/`, nie über die Freigabe. Was man braucht, holt man sich von dort. Eine fehlgeschlagene Wiederherstellung steht in `restoreError`, nicht in `lastError`: Sie ist kein fehlgeschlagenes Backup.
- Abbrechen beendet restic samt ssh (eigene Prozessgruppe). Ein abgebrochener Lauf (`lastError` = `cancelled`) wird nicht nach 30 Minuten wiederholt, sondern wartet auf seinen nächsten Termin. Fehlgeschlagene Läufe ergeben eine Meldung (`backup_failed`); konnte restic einzelne Dateien nicht lesen, gilt das Backup mit Warnung.
- Fehlt eine gewählte Freigabe (ihr Volume ist nicht eingebunden) oder `/config`, wird der Rest gesichert, der Lauf bekommt eine Warnung, es gibt die Meldung `backup_incomplete`, und `forget --prune` entfällt für diesen Lauf: Die alten Stände sind dann die einzige Kopie. Aus demselben Grund macht ein solcher Lauf auch bei vollem Ziel keinen Platz (`rolling`, `whenFull: "oldest"`): Er endet mit `backup_no_space` und nennt, was fehlt. `appdata`/`vms` folgen weiterhin den gerade eingebundenen Volumes.
- Anwendungen eines Auftrags werden erst gestoppt, wenn das Ziel geöffnet bzw. angelegt ist (`cat config`/`init`, `unlock`); ein unerreichbares Ziel stoppt sie bei den Wiederholungen nicht.
- Getestet in QEMU: Backup auf ein zweites Volume, zweiter Lauf, Wiederherstellen (Prüfsumme gleich, Freigabe unberührt), das Passwort öffnet das Repository auch von Hand, SFTP zum NAS selbst mit dessen Schlüssel, unerreichbarer Server. Nicht getestet: S3 und REST-Server gegen echte Dienste (nur Adresse und Umgebung im Unit-Test).
- **Zeitplan** (`backup/schedule.go`): stündlich (alle 1, 2, 3, 4, 6 oder 12 Stunden), täglich mit bis zu acht Uhrzeiten, an gewählten Wochentagen oder monatlich (Tag 1–28); optional ein Zeitfenster (`windowFrom`–`windowTo`, darf über Mitternacht gehen), in dem Läufe beginnen – ein fälliger Lauf wartet, bis es öffnet, ein laufender wird nicht abgebrochen. Ein fehlgeschlagener Versuch (zum Beispiel ist das andere NAS aus) wird nach 30 Minuten wiederholt, bis der fällige Termin erfüllt ist. Die Seite zeigt den nächsten Lauf (`next`). Termine folgen der aktuell eingestellten Zeitzone des NAS (`Timezone`), auch nach einer Änderung ohne Neustart von titand. `DueSoon` (Wartung stellt sich zurück) zählt nur Aufträge mit bekanntem Zustand als fällig; ein Auftrag ohne Zustand (Volume fehlt, titand gerade gestartet) nur mit seinem nächsten Termin. Aufträge aus der Zeit davor (`every` daily/weekly mit `weekday` und `time`) laufen unverändert; leere Listen bedeuten „das eine `weekday`“ bzw. „die eine `time`“.
- **Auswahl** (`backup/selection.go`): je Freigabe ganz, „alles außer …“ (`skip`: `freigabe/ordner`) oder „nur ausgewählte Ordner“ (`folders`), dazu Muster (`patterns`, zum Beispiel `*.tmp`) und eigene Bereiche (`extras`): `appdata` (`/mnt/<volume>/appdata` jedes eingebundenen Volumes), `vms` (`/mnt/<volume>/vms`) und `config` (`/config` des Sticks, mit Konten und Geheimnissen – das Backup ist verschlüsselt). Ordner werden relativ zur Freigabe gespeichert, nie als Gerätename. Die Ordnerliste der Seite kommt aus `GET /api/v1/backups/folders` (nur Ordner, ohne `.recycle` und ohne Links, über `os.Root`). Ein gewählter Ordner, der fehlt, ergibt eine Warnung, nicht einen Fehler. Auf ein lokales Ziel wird dessen eigenes Volume nie gesichert. Laufende VMs werden nur absturzkonsistent gesichert.
- **Ziel „Anderes TitanOS“** (Paket `backuptarget`, Einstellungen › Sicherungen › Datensicherung › „Backups anderer TitanOS annehmen“): Das NAS betreibt einen kleinen Server nach dem REST-Protokoll von restic (Version 2, ohne weiteres Debian-Paket) und lauscht **nur auf seinen Tailscale-Adressen** (100.64.0.0/10, `fd7a:115c:a1e0::/48`), Port 8750; ohne Tailscale oder ohne eingebundenes Volume lauscht es nirgends. Jede Quelle hat einen Namen (`[A-Za-z][A-Za-z0-9-]{0,30}`) und einen zufälligen Token (32 Byte, nur als SHA-256 in `/config/backup/target.json`) und erreicht nur ihren Ordner `/mnt/<volume>/.titanos/backup-target/<name>/`. Die Seite erzeugt einen Kopplungscode (`titanos-backup:` + base64url-JSON mit Adresse, Name und Token), der **einmal** angezeigt wird. Auf dem sendenden NAS wählt man „Anderes TitanOS“ und fügt ihn ein; das ergibt ein ganz gewöhnliches Ziel `rest` (Adresse, Name und Token landen wie dort im Auftrag). Daten sind mit dem Passwort des Auftrags verschlüsselt; das Ziel kann sie nicht lesen. Jede Anfrage hält das eingebundene Volume fest (`volumedata.OpenVolume`, Mount-ID unter `/mnt`) und arbeitet über `os.Root`; ist es nicht (mehr) eingebunden, antwortet der Server 503 und schreibt nichts ins RAM darunter. Blobs werden unter einem versteckten Namen geschrieben und am Ende per Hardlink veröffentlicht, Vorhandenes wird nie überschrieben (403, auch bei zwei gleichzeitigen Uploads), die Konfiguration des Repositorys nie gelöscht. Jede Datei außer der Konfiguration muss zu ihrem Namen passen (SHA-256 des Inhalts, wie bei rest-server), sonst 400 und nichts wird gespeichert. Eine Anfrage, bei der 2 Minuten lang kein Byte fließt, wird beendet (keine Gesamtfrist, große Packs über langsame Leitungen dürfen dauern); so hält ein stehengebliebener Sender das Volume nicht fest (seit 1.04). Entfernen einer Quelle löscht ihre Daten nur auf ausdrücklichen Wunsch; dann muss das Volume eingebunden sein, und die Quelle wird erst nach vollständigem Löschen vergessen (sonst Fehler, sie bleibt gekoppelt). Während des Löschens wird sie abgewiesen, die anderen laufen weiter. Getestet mit einem Go-Client gegen das Protokoll und mit Zugriffsversuchen anderer Quellen; zusätzlich mit echtem restic geprüft: Initialisieren, Sichern, Datenprüfung und identische Wiederherstellung gegen den lokalen Testserver. Zwei echte NAS über Tailscale bleiben zu prüfen.
- **Replikation** (seit 0.29.0, Paket `replication`, `docs/REPLICATION.md`): Btrfs-Volume per `btrfs send -p`/`receive -e` auf ein anderes TitanOS, über den Server von „Anderes TitanOS“ (nur Tailscale, gleicher Kopplungscode/Token, Pfad `/<sender>/_replica/`). Sender-Snapshots unter `.titanos/replicated/<auftrag>/`, behält zwei; Empfänger unter `.titanos/replicas/<sender>/`, empfängt in `.incoming` und veröffentlicht erst danach mit `btrfs subvolume snapshot -r` (ein schreibgeschütztes Subvolume lässt sich nicht in einen anderen Ordner umbenennen; die `received_uuid` bleibt für den nächsten Teillauf erhalten), Aufbewahrung 2–365 Stände. Aufträge in `/config/backup/replication.json`, Token nie über die API; Zustand nur im RAM, `Busy()` hält App-Updates/Wartung an, Fehlschlag → `replication_failed`, neuer Versuch nach 30 Minuten. Wiederherstellen als beschreibbarer Snapshot unter `restored/`. API `/api/v1/replication`. Echte Übertragung zwischen zwei NAS noch offen.
- **Überfällig** (`overdue` in `backup/schedule.go`): Ist für einen eingeschalteten Auftrag seit mindestens zwei geplanten Terminen und mindestens 48 Stunden kein Backup gelungen, gibt es einmal die Warnung `backup_overdue`; erneut erst, nachdem eines gelungen ist (gemerkt im RAM, nach einem Neustart von titand also höchstens einmal neu). Ein Auftrag, der nie versucht wurde, ist nicht überfällig; einer, dem noch nie eines gelang, zählt ab seinem ersten Fehlschlag (`failingSince` im Zustand, beim nächsten Erfolg geleert). Ein Auftrag, dessen Freigaben alle fehlen und der deshalb nicht laufen kann, wird nach denselben Regeln ab dem ersten Bemerken (nur RAM) überfällig. Geprüft wird jede Minute aus dem Zustand im Speicher, ohne Zugriff auf `/config`.
- **Prüfen** (0.14.0): `restic check`, optional `--read-data-subset=N%`; Ergebnis als `lastCheck`/`checkError` im Zustand des Auftrags, Fehler als Meldung `backup_check_failed`. Ein fehlgeschlagener Check ist kein fehlgeschlagenes Backup.
- **Einzelne Dateien** (0.14.0): `GET /api/v1/backups/{id}/snapshots/{snapshot}/files?path=` listet einen Ordner (`restic ls` ohne `--recursive`, Ordner zuerst, Seiten zu 500, Grenze 50.000); `POST …/restore` mit `paths` (höchstens 200, absolute Pfade ohne `..`) stellt per `--include` in einen neuen Ordner wieder her, nie über die Freigabe. Beide Routen im MCP-Werkzeugkatalog (`backup_files`, `backup_restore_files`).
- Getestet mit nachgebautem restic; echtes restic für `check`/`ls`/`--include` noch zu prüfen.
- **Ziele und Art (0.41.0, Entscheidung 31.10.2026):** Die Seite bietet einheitlich Volume, USB-Laufwerk, SMB-Freigabe, anderes TitanOS, S3, SFTP und REST. Bei Volume, USB und SMB wählt der Nutzer **lesbare Kopie** (`local-copy`, `usb-copy`, `smb-copy`) oder **verschlüsselte Versionen** (`local`, `usb`, `smb`, restic); S3, SFTP, REST und anderes TitanOS sind immer verschlüsselt. Die Art ist nach dem Anlegen fest. `usb`/`smb` binden Laufwerk bzw. Freigabe für jeden restic-Aufruf ein und halten sie gesperrt (`holdTarget`), auch für Versionsliste, Prüfen und Wiederherstellen. Laufwerksname nur zur Anzeige in `deviceName`.
- **Aufbewahren (0.42.0, Entscheidung 31.10.2026):** Die Oberfläche bietet überall nur noch eine Zahl, „Die letzten [N] Sicherungen/Snapshots behalten“ (`keep.last`, `retention.Keep.Last`; titand wählt die neuesten N und ruft `restic forget --prune <IDs>` auf). Datensicherung (alle Ziele, lesbare Kopie nur mit Datumsordnern) und Replikation bieten zusätzlich „Behalten, bis … voll ist“ (`mode: "rolling"`). Stick-Sicherung, geplante Snapshots und VM-Snapshots nicht, weil sie auf demselben Daten-Volume liegen wie Freigaben, Docker und VMs. Die Stufen nach Tag, Woche und Monat, „vom Lauf um/am“, „wenn voll, älteste löschen“ und `maxAgeMonths` setzt die Oberfläche nicht mehr; vorhandene Aufträge behalten sie, bis man sie bearbeitet (die Seite zeigt dann die Summe der Stufen als Zahl). Ältere Versionen kennen `last` nicht und behalten bei Anzahlen 0 alles.
- **Versionsregeln im Backend (0.41.0, `backup/retention.go`, weiter gelesen):** `keep` hat optional `dailyAt`, `weeklyDay` (1 = Montag … 7 = Sonntag) + `weeklyAt`, `monthlyDay` (1–28, −1 = letzter Tag) oder `monthlyNth` (1–4, −1 = letzter) + `monthlyWeekday`, `monthlyAt`. Je Stufe bleibt der gewählte Lauf der Periode, fehlt er, der nächste danach in derselben Periode, sonst der neueste; die neueste Version bleibt immer. Mit diesen Feldern wählt titand selbst und ruft `restic forget --prune <IDs>` auf, ohne sie wie bisher `--keep-*`. `mode: "rolling"` behält jeden Lauf (Anzahlen 0, ältere Versionen behalten dann ebenfalls alles), optional `maxAgeMonths`. `whenFull: "oldest"` (bei `rolling` immer): meldet das Ziel „voll“ (ENOSPC, Kontingent, 507, QuotaExceeded), wird die älteste Version gelöscht und der Lauf wiederholt, bis er passt oder nur noch die neueste übrig ist – nicht, solange eine Quelle des Auftrags fehlt; Meldung `backup_space_freed`, Warnung nennt die gelöschten Stände. Ohne Erlaubnis: Fehler mit Code `backup_no_space`, nichts wird gelöscht.
- **Lesbare Kopie (0.41.0, `backup/copy_versions.go`):** optional `copy.mirror` (auf dem NAS Gelöschtes wandert im Ziel nach `<Ordner>/_gelöscht/<Datum>/…` und wird nach `copy.mirrorDays`, ab Werk 30, entfernt; nur wenn die Quelle wirklich fehlt, nie bei fehlender Freigabe/fehlendem Volume; ein dort am selben Tag schon belegter Name bekommt `-2`, `-3` …, auch wenn eine Datei liegt, wo ein Ordner nötig ist; ersetzt wird nichts) oder `copy.dated` (jeder Lauf in `<Ordner>/<JJJJ-MM-TT_HHMM>/…`, Unverändertes als harter Link auf den Lauf davor, wo das Dateisystem es kann, nicht auf FAT32/exFAT; die Läufe sind Versionen nach `keep`, mit Erlaubnis bei Platzmangel älteste zuerst). Ältere Versionen ignorieren `copy` und kopieren dann direkt in den Ordner.
- **Quellen (0.41.0):** zusätzlich `volumes` (ganze Volumes) und `places` (`volume/ordner` außerhalb von Freigaben, Ordnerliste über `GET /api/v1/backups/folders?volume=`) sowie das Extra `lxc` (`/mnt/<volume>/lxc`). `.titanos`, `.snapshots` und Papierkörbe werden nie gesichert. In lesbaren Kopien liegen Volumes unter `Volume-<name>/`. Ältere Versionen ignorieren die Felder; ein Auftrag nur mit ihnen scheitert dort sichtbar.
- **Gleiche Versionsregeln überall (0.41.0, Plan 17h, Paket `retention`):** Geplante Snapshots (Wartungsauftrag `snapshot`, Feld `versions`), Replikation (`versions`; der Sender schickt die Regeln als Abfrageparameter `versions` mit, ein Empfänger vor 0.41.0 behält wie bisher die neuesten `keep`) und die Sicherung des Sticks (`versions` in `system/backup.json`) behalten seit 0.42.0 die neuesten `keep` (Regeln nach Tag, Woche und Monat aus 0.41.0 gelten weiter, bis man speichert). Nur die Replikation kann zusätzlich `versions: {"mode":"rolling"}`: der Empfänger (ab 0.42.0) behält dann jeden Stand und löscht vor jedem Empfang die ältesten, bis wieder 10 % des Volumes frei sind (`btrfs subvolume sync` wartet auf den freien Platz); läuft der Empfang trotzdem voll, löscht er den ältesten und antwortet 507, der nächste Lauf versucht es erneut. Der neueste Stand bleibt immer (Elternteil des nächsten). Der Sender setzt dabei `keep` auf 365, damit ein Empfänger vor 0.42.0 die neuesten 365 behält. Gesperrte Snapshots bleiben immer.
- **3-2-1-Übersicht (0.41.0, Entscheidung 31.10.2026, `web/src/lib/backup-321.ts`, `routes/settings/backups/Rule321.svelte`):** Die Übersicht unter Einstellungen › Sicherungen zeigt, ob die Daten ≥ 3 Kopien (Original + je ein Ziel), ≥ 2 Arten von Speicher und ≥ 1 Kopie außer Haus haben, mit Text „erfüllt“/„fehlt“ je Punkt (nicht nur Farbe). Berechnet nur in der Oberfläche aus `GET /api/v1/backups`: eingeschaltete Aufträge; gleiche Ziele (Art + Volume/Ordner, Laufwerk, SMB-/TitanOS-Ziel, S3-Endpunkt/Bucket/Präfix, SFTP-Konto/Host/Port/Pfad, REST-URL) zählen einmal. Arten: Platten dieses NAS (Original, `local`/`local-copy`), USB (`usb`/`usb-copy`), Netzwerkfreigabe (`smb`/`smb-copy`), anderes TitanOS, Cloud (S3), Server (SFTP/REST). Außer Haus: `s3`, `sftp`, `rest`, `titanos`. Grenzen: ob jede Freigabe in jedem Auftrag steckt, prüft die Seite nicht (Hinweis auf die Sicherungsabdeckung); ein anderes TitanOS im selben Haus zählt trotzdem als außer Haus; Erfolg der Läufe zählt nicht mit (Fehler stehen darüber); Replikation und Stick-Sicherung zählen nicht. Geprüft mit `tests/backup-321.test.mjs` und Screenshots mit Testdaten.
- **Bandbreite** (seit 0.28.0, `backup/bandwidth.go`): optionales Feld `bandwidth` je Auftrag (`limit`, `windowFrom`, `windowTo`, `windowLimit`, ganze MiB/s 1–10.000, 0 = unbegrenzt); Fenster wie das Startfenster des Zeitplans (über Mitternacht, NAS-Zeitzone). Eine Einstellung, die nichts begrenzt, wird nicht gespeichert; ältere titand ignorieren das Feld. restic bekommt `--limit-upload`/`--limit-download` (KiB/s) für alle Aufrufe eines Laufs einschließlich `forget --prune`; die Grenze zum Start gilt für den ganzen Lauf. Prüfen, Proben, Wiederherstellen und Snapshot-Listen laufen unbegrenzt. USB-/SMB-Ordnerkopie begrenzt titand selbst (geschriebene und zum Vergleich zurückgelesene Bytes, folgt Fensterwechseln, kein Nachholschub über eine Sekunde). Laufende Aufträge zeigen die geltende Grenze (`state.bandwidthLimit`, nur RAM). Doku `docs/SMB-COPY-BACKUPS.md`; reale Raten gegen S3/SFTP/REST und auf Hardware noch offen.

## Sicherung des Sticks (aus Abschnitt „Web-UI“)

**Sicherung des Sticks** (Einstellungen › Sicherungen › Systemkonfiguration und die Ersteinrichtungsseite)
- Paket `configbackup`. Eine Sicherung ist eine Datei `config-<Zeit>-<Prüfsumme>.tar.gz` in `/mnt/<volume>/.titanos/backups` (Ordner nur für root) mit allem aus `/config`, also auch Passwort-Hashes, 2FA-Geheimnissen und den `.env`-Dateien der Apps. Ausgenommen sind die TitanOS-Zertifizierungsstelle samt ausgestellten Zertifikaten (`tls/ca-key.pem`, `tls/ca-cert.pem`, `tls/ca-leaf-*.pem`) und der Schlüssel der App-Fenster (`tls/app-gate.key`, Liste `config.NotBackedUp`); sie werden auch aus älteren Sicherungen nie zurückgespielt, und der Bereich „config“ der Datensicherung (restic) schließt sie per `--exclude` ebenfalls aus. Nach einer Wiederherstellung entsteht eine neue Zertifizierungsstelle, die die Geräte neu installieren (`docs/APP-WINDOWS.md`). Die erste Datei im Archiv, `titanos-backup.json`, nennt Format, Zeit, Name des NAS und Version.
- Ab Werk eingeschaltet, Ziel ist ein gewähltes Volume, sonst das Systemdaten-Volume (ein Volume, dessen Platten nie schlafen, sonst das nach Namen erste; `docs/rules/STORAGE.md`, Ruhemodus). Kopien auf anderen Volumes bleiben in der Liste und wiederherstellbar; 14 Kopien bleiben je Ziel. Einstellungen in `/config/system/backup.json`.
- **Wann gesichert wird** (PLAN 79-8, Inhaber 11.11.2026; Feld `pace` in `/config/system/backup.json`): `daily` = wenige Minuten nach einer Änderung, aber höchstens einmal in 24 Stunden (weitere Änderungen warten auf die nächste Sicherung); `change` = wenige Minuten nach jeder Änderung (Verhalten bis 0.76). Ohne das Feld und **auch ohne gespeicherte Datei** gilt `change`: Ein Update macht die Sicherung eines Bestands-NAS nie von selbst seltener (ein NAS ohne Einstellungsdatei ist von einem neuen nicht sicher zu unterscheiden). `daily` als Vorgabe bekommt nur eine neue Installation, bei der es beim Anlegen des Besitzerkontos einmal gespeichert wird (`configbackup.NewInstall`). Eine Anfrage ohne `pace` (ältere Oberfläche) behält den Wert. Die Sicherung nach dem Start und der zusätzliche Zeitplan bleiben unabhängig davon; ältere titand ignorieren das Feld und sichern nach jeder Änderung. Die Wahl steht unter Systemsteuerung › Daten und Sicherung › Systemdaten („Wann sichern“) und auf der Seite der Konfigurationssicherung.
- **Hinweise des letzten Laufs in der Oberfläche** (PLAN 79-9/79-13; `web/src/lib/backup-notes.ts`, `BackupNotes.svelte`, `VmDisksChoice.svelte`): Die Sicherungsseite zeigt `state.problems` und `state.notices` als gegliederte, aufklappbare Einträge („Fertig mit Hinweisen“: Anzahl, Erklärung, die ersten drei Pfade, „Alle anzeigen“ für die gelieferten Pfade und „… und n weitere“) in der Sprache der Seite (`backup.note.<kennung>.one|many|text`); der englische Satz `state.warning` erscheint nur noch, wenn ein Zustand keine Kennungen hat (titand vor 0.77). Jede Kennung aus `backup/copy.go` braucht Texte in `de.json` und `en.json`; `web/tests/lib/backup-notes.test.ts` prüft das für die Liste in `backup-notes.ts` – eine neue Kennung im Backend dort nachtragen. Der Auftragseditor lesbarer Kopien zeigt die Gruppe „Laufende VMs“ nur, wenn die gewählten Quellen VM-Platten enthalten (`GET /backups/vm-disks`): je Platte der Weg, der gerade greift, die Wahl „So sichern / Überspringen“ (`vmDisks.mode`), „Bitte wählen“ ohne gespeicherte Wahl, der Schalter „Snapshot der VM-Verwaltung nutzen“ (`vmDisks.libvirtSnapshot`, ab Werk aus, nur bei qcow2 ohne Btrfs sichtbar; der Text nennt ehrlich, was geprüft ist und was nicht) und für Platten ohne Snapshot (Roh-Abbilder sowie qcow2 ohne diesen Schalter, Grund `vm_disk_snapshot_unproven`) **eine** Wahl je Auftrag (`vmDisks.raw`: „Überspringen und melden“ = in diesem Lauf nicht gelesen, vorige Kopie bleibt, Hinweis `vm_disk_skipped`; „Kurz anhalten“) – nicht je Platte, und sie gilt für alle Platten einer solchen VM. Eine VM, die nach einer unterbrochenen Sicherung gehalten wird (Fehler `vm_backup_recovery` beim Start), zeigt auf der VM-Seite die Erklärung und den Knopf „Platten zurückführen …“ mit einfachem Bestätigungsdialog (`POST /api/v1/vms/{name}/backup-recovery`); seit PLAN 80-2 zeigt die VM-Liste ihn als „gesperrt“ (Schloss, Wort, Erklärung) und die VM-Seite die Erklärung schon vor einem Startversuch: titand merkt sich das Ergebnis des letzten Blicks auf die Reste der VM (`backupHeld` in `GET /api/v1/vms`, aus der Prüfung nach dem Start, einem abgelehnten Start oder dem Zurückführen; die Liste liest dafür nichts vom Volume, damit schlafende Platten schlafen). Prüfung: `scripts/test-ui-systemdata.mjs`.
- Gesichert wird einmal nach jedem Start und fünf Minuten nach der letzten Änderung. Ob sich etwas geändert hat, sagt ein Zähler im `config.Store` (jede tatsächliche Änderung der Konfiguration zählt hoch; unveränderte Inhalte, Zustandsdaten nach `config.State` – etwa Anmeldungen und der Zeiger einer laufenden Anwendungssicherung – und nie gesicherte Dateien zählen nicht, siehe `docs/rules/STORAGE.md`) – der Stick wird dafür nicht geweckt. Eine neue Datei entsteht nur, wenn sich der Inhalt von der neuesten Kopie unterscheidet. Ist das Ziel-Volume nicht eingebunden, wird nichts geschrieben (der Ordner läge sonst im RAM).
- Herunterladen einer Kopie („optional extern“) nur für Besitzer und Administratoren und nach der konfigurierten erneuten Passwort-/TOTP-Bestätigung (Einstellung unter Zugang, siehe Terminal und Konsolen). Schlägt eine Sicherung fehl, gibt es eine Meldung (`config_backup_failed`). Findet sie seit 24 Stunden kein Ziel-Volume, gibt es einmal `config_backup_no_volume` (erneut erst nach einer gelungenen Sicherung). Eine Sicherung, die die Grenzen der Wiederherstellung überschreitet (20.000 Dateien, 256 MiB Inhalt, 64 MiB Archiv), wird nicht abgelegt, sondern schlägt mit Meldung fehl.
- **Stick ersetzen:** neuen Stick mit dem Zip bespielen und starten. Solange es kein Konto gibt, bietet die Ersteinrichtungsseite „Konfiguration wiederherstellen“ an. TitanOS kennt auf einem neuen Stick seine Volumes nicht; es sieht deshalb in alle laufenden md-Arrays mit ext4 oder XFS und in jedes Btrfs-Dateisystem (einmal je UUID, auch auf ganzen Platten ohne Partition) hinein – nur lesend und ohne das Journal nachzuspielen (`ro,noload`, `ro,norecovery` bzw. `ro,nologreplay,degraded`), unter `/run/titanos-restore`, und hängt sie sofort wieder aus. Die Seite fragt drei Minuten lang alle zehn Sekunden erneut, solange nichts gefunden ist (ein degradiertes Array startet erst nach einer Weile), und zeigt Fehler beim Durchsuchen an. Alternativ lässt sich eine heruntergeladene Kopie hochladen. Danach startet das NAS neu.
- Stammt eine gefundene Sicherung von einer neueren Release-Version als der laufenden (`newer`), warnt die Seite und empfiehlt, zuerst das ZIP dieser Version auf den Stick zu spielen; die Wiederherstellung bleibt möglich. Nicht zurückgespielt werden `system/update-pending.json` (sonst meldet der neue Stick ein Update-Ergebnis, das es nie gab) und `.accounts.lock`. Nach dem Ablegen einer Sicherung wird der Ordner per fsync gesichert.
- Geprüft in QEMU mit `backend/tests/stick_restore_qemu.py` (Btrfs-RAID1, ext4-RAID1, ext4-RAID1 mit fehlender Platte nach dem Stickwechsel): Sicherung entsteht, frischer Stick findet sie, Wiederherstellung, Anmeldung mit altem Konto, Volume, Freigabe und Hostname zurück. Ergebnisse unter `docs/validation/`; echte Hardware nicht geprüft.
- Das Wiederherstellen braucht keine Anmeldung (es gibt noch kein Konto) und ist nur möglich, solange keines existiert. Es verschafft niemandem Zugang: Es bringt die Konten der Sicherung zurück. Eine Sicherung wird vollständig geprüft, bevor etwas geschrieben wird (nur gewöhnliche Dateien mit Pfaden innerhalb von `/config`, mindestens ein Konto, Obergrenzen für Größe und Anzahl); die Konten werden zuletzt geschrieben, damit ein abgebrochener Vorgang wiederholt werden kann.
- Nicht umgesetzt: Zurückspielen eines älteren Stands auf ein laufendes, eingerichtetes NAS und ein Hinweis bei Lesefehlern des Sticks. Externe Sicherung von `/config` ist über den ausdrücklich gewählten Bereich `config` eines verschlüsselten restic-Auftrags möglich; die automatische `configbackup`-Ablage selbst bleibt auf einem Daten-Volume.

## USB-Kopie, Konfigurationssicherung und Meldungstöne

- Seit 1.03 liegt während eines Laufs der lesbaren Kopie (USB, SMB, Volume) `.titanos-copy-run` im Zielordner und wird an jedem Ende entfernt. Findet ein Lauf sie (Stromausfall, Absturz, Laufwerk gezogen), entfernt er vorher im Ziel genau die temporären Dateien/Links `.titanos-copy-<rand.Text>`; keine Ordner, keine Links verfolgt, nie `.titanos-part` des Dateimanagers.
- USB-Kopie-Backups: `backup/copy.go`, Ziel `usb-copy` mit Dateisystem-UUID.
  Keine Löschweitergabe und keine Versionierung/Verschlüsselung; ausschließlich
  Freigaben, reguläre Dateien, symbolische Verknüpfungen und einfache
  Namensmuster. `os.Root` hält das
  geprüfte Ziel-Dateisystem fest, keine Ausweichschreibzugriffe ins RAM.
  Die USB-Verwaltung sperrt während einer Kopie nur Auswerfen dieses Laufwerks
  sowie Formatieren/Partitionieren (`usb.Manager.inUse`), nicht die anderen
  Laufwerke. Seit 0.41.0 (Entscheidung 31.10.2026): Einzelne Problemdateien
  (FAT32-4-GB-Grenze, unzulässige Namen, nur Groß-/Kleinschreibung verschieden,
  unlesbar, während des Kopierens geändert) und fehlende Freigaben/Ordner werden
  übersprungen und als Warnung mit Anzahl und Beispielen gezeigt; nur Fehler
  des Ziels (voll, schreibgeschützt, E/A-Fehler, abgezogen) beenden den Lauf.
  **Hinweise als Kennung** (PLAN 79-9, 11.11.2026): `state.problems` nennt je
  Ursache `code`, `count` und bis zu 20 `paths` (`source_unavailable`,
  `folder_unavailable`, `read_error`, `case_conflict`, `too_large`,
  `name_not_allowed`, `changed`, `link_unsupported`, `mirror_failed`, `other`
  sowie für Platten laufender VMs `vm_disk_changed`, `vm_disk_busy`,
  `vm_disk_passthrough`, `vm_disk_backing_chain`, `vm_disk_no_space`,
  `vm_disk_snapshot_failed`, `vm_disk_pause_failed`, `vm_disk_pause_timeout`,
  `vm_disk_undo_failed`); die Oberfläche übersetzt sie (`backup.problem.<code>`)
  und zeigt die Pfade gegliedert. `state.warning` trägt dasselbe weiterhin als
  englischen Satz für ältere Oberflächen, MCP und Home Assistant; neue
  Ursachen bekommen eine Kennung, keinen neuen Satz.
  **Verknüpfungen und Sonderdateien:** Symbolische Verknüpfungen werden als
  Verknüpfung mit demselben Ziel gesichert (nie verfolgt, das Ziel wird nicht
  über sie kopiert; unverändert bleibt sie, geändert wird sie ersetzt). Wechselt
  in der Quelle die Art, folgt die Kopie im nächsten Lauf: Aus einer
  Verknüpfung wurde ein Ordner → nur die Verknüpfung der Kopie wird entfernt
  (nie ihr Ziel) und der Ordner angelegt; aus einem Ordner wurde eine
  Verknüpfung → der Ordner der Kopie wird nach `<Ordner>/_gelöscht/<Datum>/…`
  verschoben, nie gelöscht (mit Spiegel-Option wie dessen Inhalt nach
  `mirrorDays` entfernt); ebenso, wenn aus einer Datei ein Ordner wurde oder
  umgekehrt (Datei bzw. Ordner der Kopie nach `_gelöscht/<Datum>/…`, seit
  1.01). Bei datierten Ordnern bleibt der Lauf mit der letzten Kopie einer
  Datei oder eines Ordners, den ein Lauf nicht lesen konnte (`read_error`,
  `changed`), von Aufbewahrung und Platzschaffen ausgenommen; Platz wird nie
  mit dem Lauf geschaffen, der die letzte Kopie einer VM-Platte hält, solange
  noch offen ist, ob der laufende Lauf sie sichert (seit 1.01). Der Zielordner des Auftrags selbst darf weiterhin
  keine Verknüpfung sein. Kann das Ziel-Dateisystem
  keine halten (FAT32, exFAT, SMB ohne Unix-Erweiterungen), steht sie unter
  `link_unsupported`. Sockets, FIFOs und Gerätedateien sind keine Daten: Sie
  werden still übergangen und nur als Zahl im Journal vermerkt, nie als
  Hinweis am Auftrag.
  **Platten laufender VMs** (PLAN 79-9, Entscheidungen des Inhabers vom
  11.11.2026; `backup/copy.go`, `backup/copy_frozen.go`,
  `backup/vmdisks_preview.go`, `vm/diskbackup.go`, `storage.BackupSnapshot`):
  Abbilddateien laufender VMs ändern sich beim Lesen. Der Auftrag entscheidet
  mit dem optionalen Feld `vmDisks` (nur lesbare Kopien; ältere titand
  ignorieren es): `{"mode":"consistent"}` nimmt je Platte den besten Weg,
  `{"mode":"consistent","raw":"pause"}` erlaubt dazu das kurze Anhalten für
  Abbilder ohne Snapshot-Weg, `"libvirtSnapshot": true` (nur mit `consistent`,
  ab Werk aus) erlaubt den libvirt-Snapshot, `{"mode":"skip"}` lässt Platten
  laufender VMs ganz aus. **Ohne gespeicherte Wahl** (alle Aufträge vor dieser Version)
  ändert ein Update nichts Riskantes: Der Lauf nutzt nur, was keine VM
  anfasst (Btrfs-Snapshot, sonst direktes Lesen wie bisher mit
  `vm_disk_changed`), und meldet den Hinweis `vm_disk_choice_needed`, damit
  die Oberfläche fragt. Platten ausgeschalteter VMs werden immer normal kopiert.
  Reihenfolge bei `consistent`:
  (1) **Btrfs-Snapshot:** Liegt das Abbild auf einem Btrfs-Volume, legt der
  Lauf beim ersten solchen Abbild einen schreibgeschützten Snapshot des Volumes
  unter `.titanos/backup-source/` an (kein Snapshot des Nutzers: nicht
  gelistet, keine Vorgängerversion), liest **nur diese Abbilder** daraus und
  löscht ihn am Ende des Laufs, auch nach Abbruch. Ein liegen gebliebener
  (titand beendet, Stromausfall) würde dauerhaft Platz binden; er wird deshalb
  nach jedem Start entfernt, sobald das Volume eingebunden ist, außerdem zu
  Beginn jedes Kopierlaufs für dessen Quell-Volumes und vor jedem neuen
  Snapshot (`storage.CleanBackupSnapshots`). Warten auf andere Speicherarbeiten
  und das Löschen sind begrenzt und folgen dem Abbruch des Laufs. Alles andere
  wird weiter direkt gelesen, weil ein Btrfs-Snapshot nicht in
  darunterliegende Subvolumes reicht (LXC-Container, Docker-Schichten); fehlt
  das Abbild im Snapshot, wird es direkt gelesen.
  (2) **libvirt-Snapshot** (qcow2 auf ext4/XFS, **nur mit
  `"libvirtSnapshot": true` im Auftrag**; ohne diese Angabe gilt für solche
  Platten Punkt 3, die Vorschau nennt als Grund `vm_disk_snapshot_unproven`):
  TitanOS legt neben jeder Platte selbst eine Zwischenschicht
  `<abbild>.<id>.titanos-overlay` an (`qemu-img create -u -b`, Gruppe und
  Rechte wie die Abbilder – libvirt ändert in TitanOS keine Besitzer, eine von
  libvirt angelegte Datei könnte QEMU nicht öffnen), dann `virsh
  snapshot-create-as <vm> --disk-only --atomic --no-metadata
  --reuse-external`, mit `--quiesce`, wenn der QEMU-Gastagent antwortet (sonst,
  oder wenn das Einfrieren scheitert, ohne: absturzkonsistent, Hinweis
  `vm_disk_crash_consistent`, kein Fehler). Der Befehl läuft **nicht** unter
  dem Abbruch des Laufs (eigene Grenze 3 Minuten): libvirt würde den Snapshot
  trotz abgebrochenem `virsh` fertigstellen. Das nun stillstehende Abbild wird
  kopiert, danach wird die Zwischenschicht zurückgeführt und gelöscht. Vorher
  geprüft: alle Platten der VM sind qcow2-Dateien ohne eigene Backing-Kette
  oder externe Datendatei (`vm_disk_backing_chain`, solche VMs werden nie
  angefasst, auch nicht angehalten), keine durchgereichte ganze Platte
  (`vm_disk_passthrough`), keine andere Aktion der VM läuft und sie ist im
  Zustand „running“ (`vm_disk_busy`), neben jeder Platte ist Platz für die
  Zwischenschicht (ein Zehntel der Plattengröße, mindestens 4 GiB, höchstens
  die Plattengröße; sonst `vm_disk_no_space`). Scheitert der Snapshot, ist
  nichts verändert (`vm_disk_snapshot_failed`). In all diesen Fällen wird die
  Platte in diesem Lauf nicht gelesen, die Kopie des vorigen Laufs bleibt.
  **Platz während des Laufs:** Alle 5 Sekunden wird der freie Platz neben den
  Zwischenschichten geprüft; unter 1 GiB wird die Kopie dieser VM abgebrochen
  (`vm_disk_no_space`, vorige Kopie bleibt) und zurückgeführt, bevor das Volume
  vollläuft. Hat QEMU die VM dabei wegen voller Platte angehalten
  (`error_policy=stop`), wird sie nach dem Zurückführen fortgesetzt – nur dann,
  nie eine aus anderem Grund angehaltene VM.
  **Zurückführen:** Maßgeblich ist allein, was libvirt über die laufende VM
  sagt (`virsh domblklist`, je Platte neu gefragt). Nutzt die VM die
  Zwischenschicht, wird zuerst nach einem Blockauftrag gesehen (`virsh blockjob
  --info --raw`): keiner → `blockcommit --active --wait --pivot`; einer läuft
  schon (titand wurde neu gestartet, Zeitgrenze von 30 Minuten) → er wird nicht
  neu gestartet (QEMU lehnt das ab) und **nie abgebrochen**, sondern abgewartet
  und mit `blockjob --pivot` beendet; läuft die Grenze vorher ab, arbeitet er
  in QEMU weiter und der nächste Versuch übernimmt ihn. Eine Zwischenschicht
  wird erst gelöscht und der Eintrag erst entfernt, wenn die Blockkette sie
  nicht mehr nennt. Nutzt die VM sie (noch) nicht und ist nicht sicher, dass
  libvirt fertig ist (Snapshot-Befehl an seiner Grenze abgeschnitten, Eintrag
  jünger als 6 Minuten), wird nichts entschieden: Eintrag und Datei bleiben,
  `vm_disk_undo_failed`, neuer Versuch mit jeder Runde der VM-Schleife.
  (3) **Abbilder ohne Snapshot-Weg** (raw, sowie qcow2 ohne
  `libvirtSnapshot`): mit `raw: "pause"` wird die VM angehalten (`virsh
  suspend`), kopiert und fortgesetzt (Hinweis `vm_disk_paused`), mit fester
  Obergrenze von 15 Minuten – danach läuft die VM wieder, die Platte gilt als
  nicht gesichert (`vm_disk_pause_timeout`). Ohne diese Erlaubnis (`raw`
  fehlt oder `skip`, Vorgabe) gilt **übersprungen heißt übersprungen**
  (Inhaber): Die Platte wird in diesem Lauf nicht gelesen, die frühere Kopie
  bleibt wie bei `mode: skip` unberührt, Hinweis `vm_disk_skipped`. Hat eine VM
  ein solches Abbild, gilt das für alle ihre Platten.
  **Nie bleibt eine VM angehalten oder auf einer Zwischenschicht:** Die
  Platten einer VM werden erst nach allem anderen und VM für VM kopiert. Vor
  dem ersten Befehl steht in `.titanos/vmbackup/<uuid>.json` auf dem Volume der
  VM (nie in `/config`), was läuft (Weg, Platten, Zwischenschichten). Ende,
  Abbruch, Kopierfehler und Zeitgrenze laufen durch dasselbe Zurückstellen
  (`DiskBackup.End`, immer per `defer`); nach einem Neustart von titand, zu
  Beginn jedes Kopierlaufs, vor jedem Start der VM und vor jedem Vorgang an
  ihren Platten (Vergrößern, Klonen, Snapshot anlegen/wiederherstellen,
  Ändern, Löschen, Anwendungssicherung; `vm.diskOperation`) wird aus dem
  Eintrag zurückgestellt: angehaltene VM fortsetzen, Zwischenschicht einer
  laufenden VM zurückführen, die einer gestoppten VM (NAS ging aus) per
  `qemu-img commit` – erst danach startet die VM bzw. läuft der Vorgang;
  gelingt das nicht, wird er abgelehnt. Angefasst wird nur, was der Eintrag
  nennt, nie eigene Snapshots des Nutzers. Scheitert das Zurückstellen, bleibt
  der Eintrag, es gibt `vm_disk_undo_failed` am Auftrag und die Meldung
  `vm_backup_undo_failed`, und es wird erneut versucht. **Unlesbarer oder
  fremder Eintrag:** Liegt keine Zwischenschicht einer Sicherung neben den
  Platten, kann er nichts mehr bedeuten – er wird zur Seite gelegt
  (`<uuid>.unreadable-<zeit>`) und die VM ist frei. Liegen Zwischenschichten
  da, rät TitanOS nicht: Start und Plattenvorgänge werden mit
  `vm_backup_recovery` abgelehnt (Meldung `vm_backup_undo_failed`), bis ein
  Besitzer/Administrator `POST /api/v1/vms/{name}/backup-recovery` auslöst
  (`vm.RepairDiskBackup`): bei laufender VM wird zurückgeführt, was die
  Blockkette tatsächlich nutzt; bei gestoppter VM nur, wenn je Platte genau
  eine Zwischenschicht liegt und sie diese Platte als Unterlage nennt – sonst
  wird nichts geändert und die Dateien bleiben zur Ansicht liegen. Während die
  Platten stillstehen, hält die Sicherung die Aktionssperre der VM (Snapshot,
  Klon, Neustart werden solange abgelehnt). Herunterfahren und Ausschalten der
  VM über TitanOS gehen vor: Die Sicherung gibt die VM frei (Zwischenschicht
  zurückführen bzw. fortsetzen), die Platte gilt in diesem Lauf als nicht
  gesichert (`vm_disk_busy`), erst dann wird die VM gestoppt. Dateien
  `*.titanos-overlay` werden nie gesichert. Wird eine VM während eines Laufs
  gestartet, gilt ihre Platte ab dann als die einer laufenden VM (der Zustand
  wird vor dem Öffnen der Datei neu erfragt).
  **Prüfstand (12.11.2026):** Go-Tests mit nachgestelltem `virsh`/`qemu-img`
  für alle Zweige. Dazu **ein** Lauf gegen echtes libvirt 11.3.0 / QEMU 10.0.13
  in einem Wegwerf-TitanOS-Gast (`scripts/test-vm-diskbackup-qemu.py`,
  `TestRealLibvirtDiskBackup`; Abbild vom 1.11.2026, Kernel 6.12.113): Snapshot
  → Abbild lesen → Zurückführen mit Pivot; Abbruch 0–300 ms nach Beginn;
  titand-Neustart mit in QEMU zurückgelassenem Blockauftrag, mit VM auf der
  Zwischenschicht und mit angehaltener VM; Anhalten/Fortsetzen; gestoppte VM
  mit Zwischenschicht (`qemu-img commit`). Dieser Lauf fand zwei Fehler, die
  die nachgestellten Tests nicht zeigen konnten (Besitzer der Zwischenschicht,
  Blockauftrags-Ausgabe auf stderr). **Nicht** echt geprüft: eine VM mit
  Betriebssystem, die während der Kopie schreibt (die Test-VM hat keines – die
  zurückgeführten Daten wurden also nie verglichen), `--quiesce` mit
  Gastagent, mehrere Platten, große Abbilder, volles Volume, Abbruch genau
  während des Snapshot-Befehls, echte Hardware. Deshalb bleibt der
  libvirt-Snapshot ausdrücklich zu wählen (`libvirtSnapshot`), bis das belegt ist.
  **`skip`:** Die Datei wird nicht geöffnet; die frühere Kopie am Ziel bleibt
  unberührt (kein Ersetzen, die Spiegel-Option verschiebt sie nicht, bei
  datierten Ordnern bleibt der Lauf mit der letzten Kopie der Platte von
  Aufbewahrung und Platzschaffen ausgenommen – das gilt auch für Platten, die
  ein Lauf nicht sichern konnte). Der Lauf meldet den Hinweis
  `vm_disk_skipped`. **Hinweise** stehen in `state.notices` (gleiche Form wie
  `problems`), zählen nicht zu `skipped`, setzen kein `warning` und machen den
  Lauf nicht zur Warnung.
  **Vorschau für den Auftragseditor:** `GET /api/v1/backups/vm-disks` (nur
  Besitzer/Administratoren, nicht in `publicRoutes`, nicht im Werkzeugkatalog)
  mit `?job=<id>` oder `?source=…&volume=…&place=…` (mehrfach), optional
  `mode`/`raw` für eine noch nicht gespeicherte Wahl. Antwort: `choice`,
  `choiceNeeded` und `disks` mit `vm`, `path`, `file`, `format`, `sizeBytes`,
  `state` (`running`/`stopped`), `way` (`copy`, `btrfs_snapshot`,
  `libvirt_snapshot`, `pause`, `as_is` (nur ohne gespeicherte Wahl), `skip`,
  `none`), `agent`, `reason` (Kennung, warum kein besserer Weg, darunter
  `vm_disk_raw_image` und `vm_disk_snapshot_unproven`), `needBytes`/`freeBytes`;
  zusätzlich `libvirtSnapshot=true` als Abfrageparameter. libvirt, Gastagent
  und Abbildköpfe werden je VM höchstens alle 30 Sekunden und mit Zeitgrenze
  (15 Sekunden) gefragt. Sie öffnet
  keine Datei der Quellen (Pfade aus der VM-Konfiguration); nur für laufende
  VMs ohne Btrfs und nur bei `mode=consistent` fragt sie libvirt, den Kopf der
  Abbilder und den freien Platz ab. Verschlüsselte Sicherungen (restic) lesen
  Abbilder laufender VMs weiterhin direkt; dort sichert der koordinierte
  Anwendungsweg (`applications`, VM wird heruntergefahren) verlässlich.
  Platzprüfung vorab, Prozentanzeige, `syncfs` am Ende. Gleich große Dateien
  werden weiterhin byteweise verglichen. Meldung nur beim ersten Fehlschlag
  einer Serie und beim Wiederanlaufen; ein fehlgeschlagener Auftrag startet beim
  Anstecken seines Laufwerks sofort. Bekannte Ursachen haben einen Code
  (`state.lastErrorCode`) mit übersetztem Text. Siehe
  `docs/USB-COPY-BACKUPS.md`; Tests niemals auf Host-Platten ausführen.
- Stick-Konfiguration verschlüsselt (0.41.0, Plan 6e, `configbackup/crypt.go`): optional mit Passwort (`encrypt` in `system/backup.json`, Passwort in `system/backup-password` auf dem Stick); scrypt + XChaCha20-Poly1305, das Manifest bleibt lesbar. Wiederherstellen fragt dann nach dem Passwort (Upload-Kopf `X-Backup-Password`). Ältere Versionen ignorieren `encrypt` und sichern unverschlüsselt. Hinweise nur bei Bedarf: Liegt die Sicherung ohne Passwort auf einem unverschlüsselten Volume (laut Speicherstatus), warnt der Zustandsbereich; die Volume-Auswahl nennt verschlüsselt/unverschlüsselt. Über der Liste warnt die Seite nur, wenn Kopien ohne Passwort darunter sind (Klartext-Geheimnisse beim Herunterladen). Ist der Speicherstatus nicht lesbar, erscheint kein Volume-Hinweis.
- Stick-Konfiguration: zusätzlicher täglicher/wöchentlicher Zeitplan in
  `/config/system/backup.json`; NAS-Zeitzone, Startsicherung und Änderungsbündelung
  bleiben aktiv. Unveränderte Konfiguration wird nicht doppelt archiviert.
- Benachrichtigungstöne pro Nutzer in `sound.json`, standardmäßig aus. Lokale
  Web-Audio-Sinustöne, nur nach Browserinteraktion, keine Wiedergabe alter
  Meldungen beim Laden und höchstens ein Ton je zehn Sekunden. `docs/BETA7.md`.
- Projektinhaber meldet USB-Installation, Neustarts, RAID, Freigaben sowie USB
  und GPU auf echter Server-Hardware mit Beta 2 erfolgreich; keine pauschale
  Hardware-Abnahme neuer Beta-7-Funktionen daraus ableiten.

Versionierte Sicherungen schützen beim automatischen Freimachen auch den letzten vom Auftrag bestätigten vollständigen restic-Snapshot. Bei lesbaren Datumsordnern wird der neue Ordnername vor dem Entfernen älterer Stände synchronisiert. Bei undatierten Kopien und Spiegeln schützt ein lesbarer Checkpoint im Zielordner die vorige Generation über mehrere unvollständige Läufe hinweg. Die [Anleitung zum Zurückholen](../USB-COPY-BACKUPS.md#vorigen-stand-einer-abgebrochenen-lesbaren-kopie-zurückholen) beschreibt den Pfad und die unterstützten Metadaten. Der Fehler- und Neustartnachweis steht in [Dateitransfers und Sicherungen](../NORDLICHT-STABILITAET-DATEN.md).

## SMB-Kopie-Backups

- Ziel auf einem zweiten NAS mit SMB-Zugangsdaten, Freigabenauswahl, Quellordnern und Zeitplan. Neue/geänderte Dateien kopieren; gelöschte Quelldateien im Ziel behalten. Keine Versionierung. Weiterhin als Beta gekennzeichnet; `docs/SMB-COPY-BACKUPS.md`.
- Docker-Apps zeigen ihren eingetragenen App-Namen; technische Container-Namen bleiben Identität und Suchmerkmal. Aktuelles Layout siehe nächster Abschnitt.
- Der Backup-Buddy (gegenseitiges Sichern zweier TitanOS, PLAN 54-G) gehörte zum KI-Agenten und ist mit 1.92 entfernt; seine Einstellungen `system/agent-buddy.json` räumt `internal/retire` auf.

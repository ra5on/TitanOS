# Notizen (seit 1.56)

Inhaber 29.11.2026 (PLAN §140): „eine eigene Notiz-App mit Ordnern, mit allem drum und dran, was man da so braucht, Code-Schnipselerkennung und die Möglichkeit, unter TitanOS, unter den Benutzern, auch Notizen teilen zu können.“ Entscheidungen der Fragerunde und der Nachträge: eigene App auf dem NAS, Markdown, Ordner und Unterordner, Anheften, Suche, Checklisten, Bilder und Anhänge, Code-Blöcke erkannt und farbig, Teilen je Person mit „Ansehen“ oder „Bearbeiten“ wie bei den Kalendern (§133), Handy und Desktop, kein iPhone-Abgleich; Agent mit eigenen Rechten; Name „Notizen“; Daten auf dem Volume der Web-Apps; Eintrag im App-Center; zusätzlich eigene Web-App unter `/notizen`. Am 30.11.2026 ohne Entwurfsrunde gebaut.

## Installieren und entfernen

- **App-Center › Programme für den Browser › Notizen.** Notizen ist in TitanOS eingebaut, es wird nichts heruntergeladen. „Installieren“ (Besitzer und Administratoren) schaltet das Programm für alle Konten ein, die nicht gesperrt sind; danach steht es im Startmenü und auf dem Handy wie die anderen Programme (`/services/state` meldet `notes`).
- **„Entfernen“** fragt mit einem einfachen Dialog und schaltet das Programm aus. Es wird nichts gelöscht: Nach dem erneuten Installieren sind alle Notizen wieder da.
- Schalter: `/config/system/notes.json` `{enabled, volume}` (beide Felder optional, geschrieben nur beim Installieren und Entfernen, nie bei einer lesenden Anfrage). Ältere Versionen kennen die Datei nicht.

## Speicherort

- `<volume>/.titanos/notes/<konto>/` mit `index.json` (Besitzer mit Anlegezeit, Ordner, Notizen, Freigaben, eigene Anheftungen geteilter Notizen), `n/<id>.md` (der Text) und `a/<id>` (Anhänge). Alles gehört root (Ordner 0700, Dateien 0600), wird atomar geschrieben (temporäre Datei, fsync, Umbenennen) und liegt nie auf dem Stick oder im RAM.
- **Das Volume wird beim ersten Installieren einmal gewählt** nach der Regel von WordCraft: das Volume der installierten Web-Apps, sonst das von Docker, sonst das erste eingebundene. Danach bleibt es fest, auch wenn die Web-Apps umziehen. Ist es nicht eingebunden, antwortet jede Route `503 notes_unavailable` („Das Volume der Notizen ist gerade nicht erreichbar“); TitanOS weicht nie auf ein anderes Volume aus. Ist das gewählte Volume gar nicht mehr eingerichtet, wählt das nächste Installieren neu.
- Im Entwicklungsmodus (`titand -dev`) liegen die Notizen in einem temporären Ordner.
- **Pro Konto getrennt.** Der Ordner nennt sein Konto mit dessen Anlegezeit: Ein neues Konto gleichen Namens sieht nichts davon, der alte Ordner geht mit dem ersten Schreiben weg. Wird ein Konto gelöscht oder neu angelegt, entfernt TitanOS seinen Ordner und jede Freigabe an es (wie bei den Kalendern, `pimForgetUser`).

## Bedienung

- **Drei Spalten** (am Desktop und in breiten Fenstern): links „Alle Notizen“, „Mit mir geteilt“, „Meine Ordner“ als Baum (Unterordner bis 8 Ebenen) und „Geteilte Ordner“; in der Mitte die Notizen des Ortes (Angeheftete zuerst, dann nach letzter Änderung) mit Suche; rechts die Notiz. Am Handy und unter 620 px eine Ebene nach der anderen mit „Zurück“. Die Spalten lassen sich breiter ziehen und einklappen (gemeinsamer Rahmen von Mail, Kontakte und Kalender).
- **Notiz:** Markdown. Die erste Zeile mit Text ist der Titel. Das Stift-Symbol zeigt den Text zum Schreiben, das Auge die gestaltete Ansicht; ein Doppelklick (am Handy ein Tippen) auf die Ansicht schreibt sofort. Das Schreibfeld ist so hoch wie sein Text, die ganze Notiz rollt (kein Kasten mit eigenem Rollbalken).
- **Speichern (seit 1.58, Entscheidung 30.11.2026, PLAN §146):** ab Werk von Hand mit „Speichern“ oder Strg/⌘+S. Wer eine geänderte Notiz verlässt (andere Notiz, „Neue Notiz“, „Zurück“), wird gefragt: „Nicht speichern“, „Abbrechen“, „Speichern“; Fenster und Browser-Tab fragen beim Schließen ebenso. „Automatisch speichern“ unter „Einstellungen“ unten in der linken Leiste (je Gerät, Browserspeicher) speichert wie bis 1.57 einen Moment nach dem Tippen. Nimmt das NAS den Text nicht an, versucht es die Seite nach 5 Sekunden wieder, dann in doppelt so langen Abständen bis höchstens 5 Minuten (nicht, wenn die Notiz anderswo geändert wurde); bis der Text gespeichert ist, fragt auch hier das Verlassen der Seite nach. Was man tippt, während die Notiz gesperrt oder entsperrt wird, bleibt stehen und wird erst danach gespeichert, bei einer gesperrten Notiz verschlüsselt. Ein abgehaktes Kästchen in der Ansicht speichert immer sofort. Der Zustand steht in Worten daneben („Gespeichert“, „Wird gespeichert …“, „Nicht gespeichert“).
- **Zurück (seit 1.58):** „Rückgängig“ und „Wiederholen“ (Symbole, Strg/⌘+Z, Strg/⌘+Umschalt+Z bzw. Strg/⌘+Y), bis 200 Schritte, solange die Notiz offen ist. „… › Frühere Versionen“ zeigt die letzten 20 gespeicherten Stände mit Datum und Autor; einer lässt sich ansehen und wiederherstellen (das ist eine normale Änderung, der Stand davor wird selbst eine Version). Ein Stand wird Version, wenn er mindestens 5 Minuten stand, ein anderes Konto ihn schrieb oder beim langen Schreiben alle 5 Minuten – „Automatisch speichern“ füllt die Liste also nicht mit Sekunden-Ständen. Höchstens 8 MiB je Notiz; mit der Notiz werden ihre Versionen gelöscht.
- **Leiste (seit 1.58, Inhaber: „zu groß gemacht“):** eine schmale Zeile kleiner Symbole ohne Rahmen – Schreiben/Ansicht, Rückgängig, Wiederholen, Checkliste, Bild oder Datei, „…“ – und rechts „Speichern“. Im „…“-Menü: Code-Block, Überschrift, Fett, Anheften, Teilen, In Ordner verschieben, Frühere Versionen, Löschen. Am Handy sitzt die Leiste unten am Bildschirm.
- **Rechtsklick im Text (seit 1.58):** Ausschneiden, Kopieren, Einfügen (nur über HTTPS, sonst Strg/⌘+V), Rückgängig, Wiederholen, Fett, Überschrift, Checkliste, Als Code-Block, Bild oder Datei; in der Ansicht Kopieren und Bearbeiten. Umschalt + Rechtsklick und am Handy langes Drücken behalten das Menü des Systems.
- **Code von selbst (seit 1.58):** Eingefügter Code (YAML mit Einrückung, JSON, mehrzeiliges Shell, Go, Python, SQL, Dockerfile, JavaScript, INI) bekommt seinen Block mit Sprache; daneben „Als Code eingefügt (YAML) · Rückgängig“. Einzeilige Befehle, „Name: Wert“-Zeilen, Listen und Sätze bleiben Text; in einem Block wird nichts umgesetzt. ``` (mit oder ohne Sprache) und Enter setzt die schließenden Backticks selbst darunter. Selbst getippter Text wird nie umgeformt.
- **Änderungen von anderswo (seit 1.58):** Liste und offene Notiz laden alle 20 Sekunden und beim Zurückkommen ins Fenster nach, wenn nichts ungespeichert ist – auch, was Kyce geändert hat. Hat jemand anderes die Notiz inzwischen geändert, überschreibt TitanOS nichts („Nicht gespeichert: Die Notiz wurde inzwischen anderswo geändert.“ mit „Neu laden“; jede Notiz hat eine Revision, `409 notes_conflict`). Kam nur die Antwort eines eigenen Speicherns nicht an, ist das kein Konflikt: Die Seite liest dann den Stand auf dem NAS und macht weiter, wenn dort genau der zuvor gesendete Text steht (gesperrte Notizen entschlüsselt verglichen).
- **Checklisten:** „Checkliste“ setzt `- [ ] ` an den Zeilenanfang; in der Ansicht sind die Kästchen anklickbar und haken genau ihre Zeile ab (auch hinter einem Code-Block, in dem `[ ]` steht). Erledigte Punkte sind durchgestrichen und für Vorleseprogramme als „erledigt“ benannt.
- **Code-Blöcke:** „Code-Block“ setzt einen Block mit drei Backticks ein. Ohne Sprache erkennt TitanOS Shell, JSON, Go, Python, SQL, Dockerfile, JavaScript, INI und YAML am Inhalt und schreibt über den Block z. B. „Shell · erkannt“; mit Sprache im Block (` ```go `) steht nur ihr Name. Gefärbt mit dem eigenen kleinen Tokenizer von TitanOS (`lib/code-highlight.ts`, keine neue Bibliothek). Lange Zeilen scrollen im Block seitwärts.
- **Bilder und Anhänge:** „Bild oder Datei“, Ziehen in die Notiz oder Einfügen (Strg/⌘+V, seit 1.58) lädt Dateien hoch (je Datei bis 25 MiB, je Notiz bis 50). Bilder (PNG, JPEG, GIF, WebP – der Typ wird am Inhalt erkannt, nie vom Browser übernommen) erscheinen im Text als `![name](att:<id>)`, andere Dateien als Link. Unter der Notiz stehen alle Anhänge mit Größe zum Herunterladen und Löschen. Die Dateien gehören zu der Notiz, in der das Hochladen begann: Wer währenddessen eine andere öffnet oder die Notiz sperrt, findet sie dort unter „Anhänge“ (ohne Verweis im Text, eine Meldung sagt es); für eine gesperrte Notiz gehen alle verschlüsselt hoch. Bricht das Hochladen ab, nennt die Meldung die fehlenden Dateien.
- **Anheften, Ordner, Suche:** „Anheften“ stellt eine Notiz nach oben (bei geteilten Notizen nur in der eigenen Ansicht). „In Ordner verschieben“ verschiebt eine eigene Notiz. Eingeklappt zeigt die linke Leiste „Alle Notizen“, „Mit mir geteilt“ und jeden Ordner als Symbol mit dem Anfangsbuchstaben, der Name steht im Tooltip und für Vorleseprogramme (seit 1.58). Die Suche findet Notizen, die alle Wörter enthalten (Titel und Text, ohne Rücksicht auf Groß- und Kleinschreibung), und zeigt die ganze erste passende Zeile.
- **Papierkorb (seit 1.60, PLAN §147):** „… › Löschen“ legt eine eigene Notiz ohne Nachfrage in den Papierkorb, mit „Rückgängig“ in der Liste. Dort bleibt sie 30 Tage und wird dann beim nächsten Blick endgültig gelöscht; „Wiederherstellen“ holt sie zurück (in ihren Ordner, wenn es ihn noch gibt, sonst nach oben), „Endgültig löschen“ und „Papierkorb leeren“ fragen mit einem schlichten Dialog („Abbrechen“ vorn, nie ein Name zum Eintippen). Im Papierkorb ist eine Notiz nur anzusehen; Suche, Kyce und Empfänger einer Freigabe sehen sie nicht. Ein gelöschter Ordner legt seine Notizen in den Papierkorb. Eine in einem geteilten Ordner mit „Bearbeiten“ gelöschte Notiz liegt im Papierkorb des Besitzers.
- **Tags (seit 1.60):** `#wort` im Text (mit mindestens einem Buchstaben, nicht in Code; „# Titel“ bleibt eine Überschrift) ist ein Tag. Tags stehen links unter „Tags“ mit ihrer Zahl und filtern die Liste; ein Tag in der Ansicht ist anklickbar. „Neue Notiz“ in einem Tag setzt ihn in die neue Notiz.
- **Vorlagen (seit 1.60):** Der Pfeil neben „Neue Notiz“ bietet Besprechung, Einkaufsliste, Projekt, Tagebuch und Checkliste ({date} und {time} werden eingesetzt) und eigene Vorlagen: „… › Als Vorlage speichern“ an einer eigenen Notiz.
- **Sortieren (seit 1.60):** Zuletzt geändert, Zuletzt erstellt oder Titel A–Z (je Gerät); Angeheftete bleiben oben.
- **Verknüpfungen (seit 1.60):** `[[Titel]]` (auch `[[Titel|andere Worte]]`) verlinkt eine andere Notiz; ein Klick öffnet sie oder fragt, ob sie angelegt werden soll. Unter einer Notiz stehen die „Verweise auf diese Notiz“ (alle Notizen, die sie mit ihrem Titel verlinken).
- **Inhaltsverzeichnis (seit 1.60):** ab zwei Überschriften über der Ansicht, Klick springt hin; „… › Inhaltsverzeichnis ausblenden“ (je Gerät).
- **Kyce in Notizen:** Ist für das Konto ein Modell gewählt, öffnet das Funkeln in der Leiste (Handy: „…“ › Kyce) das Kyce-Feld rechts neben der Notiz, mit der offenen Notiz und, wenn markiert, der gewählten Textstelle („KI fragen“) als Zitat. Seit 1.95 bietet es Zusammenfassen, Checkliste daraus, Weiterschreiben (mit Hinweis), Rechtschreibung korrigieren und Übersetzen und eine eigene Frage; die Antwort kommt im Feld. Checkliste, Weiterschreiben und Korrigieren ändern die Notiz nur, wenn Kyce Notizen ändern darf (*Nachfragen*: Freigabekarte im Feld), sonst steht das Ergebnis in der Antwort. Nach einem Lauf, der ändern durfte, liest die Notiz sich neu, wenn du gerade nicht schreibst; das Feld bleibt offen. Kyce liest und ändert Notizen über `notes_read` und `notes_update` nach den Rechten im Bereich Notizen. Bei gesperrten Notizen gibt es den Knopf nicht. Mit echtem Ollama noch nicht geprüft (`docs/KYCE.md`).
- **Gesperrte Notizen (seit 1.62, PLAN §147, „wie bei Apple Notizen“):** Das Schloss in der Leiste sperrt eine eigene, nicht geteilte Notiz. Beim ersten Mal wird die Sperre eingerichtet: Notiz-PIN (4–12 Ziffern), Kontopasswort und/oder Passkey bzw. Face ID – mindestens eins –, dazu einmal angezeigt ein Wiederherstellungsschlüssel (24 Zeichen), den man bestätigt aufbewahrt zu haben. Eine gesperrte Notiz zeigt nur Titel und „Entsperren“; entsperrt bleibt sie offen, bis man sie verlässt, „Jetzt sperren“ tippt, 5 Minuten nichts tut oder die Seite schließt. „… › Sperre entfernen“ macht sie wieder normal. „Einstellungen › Sperre einrichten …“ richtet PIN, Passwort, Passkey und einen neuen Wiederherstellungsschlüssel neu ein (nach einmaligem Entsperren), z. B. nach einer Passwortänderung.
  - **Verschlüsselung im Browser (WebCrypto):** ein Notizschlüssel je Konto (AES-256-GCM), umhüllt je Art in `<konto>/lock.json` (eigene Datei neben `index.json`): PIN und Passwort über PBKDF2-SHA256 mit 600 000 Runden, Salz und einem Pfeffer dieses NAS aus `/config/system/notes.json` (nicht auf dem Volume), Passkey über die Erweiterung PRF und HKDF, der Wiederherstellungsschlüssel über PBKDF2 ohne Pfeffer (öffnet auch nach Verlust des Sticks). Text als Umschlag `titanos-locked-note:v1`, Anhänge verschlüsselt (als Download, Bilder entschlüsselt im Browser gezeigt), die Kennung der Notiz als Zusatzdaten. PIN, Passwort, Wiederherstellungsschlüssel und Notizschlüssel verlassen den Browser nie.
  - **Was das NAS durchsetzt:** Klartext in eine gesperrte Notiz wird abgewiesen (`409 notes_locked`, auch das „Anhängen“ des Agenten); keine Versionen (beim Sperren gelöscht), keine Tags, keine Verknüpfungen, Suche nur im Titel, nicht teilbar und für Empfänger eines geteilten Ordners unsichtbar; Kyce liest und ändert sie nicht; der ZIP-Export lässt sie aus und nennt sie in „Gesperrte Notizen.txt“. Erkannt wird die Sperre auch am Text selbst, falls eine ältere Version das Merkmal im Index verliert.
  - **Braucht HTTPS** (WebCrypto gibt es nur auf sicheren Seiten); ohne HTTPS erklärt die App das statt zu sperren.
- **Link-Karten (seit 1.61, PLAN §147):** Ein Link allein in seinem Absatz wird zur Karte mit Titel, Seite, Beschreibung und Bild; ein Link im Satz bleibt ein Link. Die Seite holt das NAS mit dem abgesicherten Web-Abruf von titand (nur öffentliches Internet, auch nach Weiterleitungen, höchstens 768 KiB), das Bild (PNG, JPEG, WebP, GIF bis 320 KiB) kommt als `data:`-Adresse mit – der Browser fragt keinen fremden Host, auch nicht beim Ansehen einer geteilten Notiz. Karten bleiben einen Tag im RAM (höchstens 500). Abschaltbar unter „Einstellungen“ › „Link-Vorschau“ (je Gerät).
- **Dateien ansehen (seit 1.61):** kleine Textdateien unter den Anhängen (YAML, JSON, Text, Markdown, Log, INI/conf/TOML, Shell, Python, JavaScript, Go, SQL, CSV, XML, .env; bis 256 KiB) öffnet „Ansehen“ farbig wie einen Code-Block.
- **Export und Import (seit 1.61):** „… › Als Markdown herunterladen“ (die Notiz als .md), „… › Drucken oder als PDF sichern“ (nur die Notiz). Unter „Einstellungen“: „Alle Notizen exportieren (ZIP)“ – eigene Notizen außerhalb des Papierkorbs als `<Ordner>/<Titel>.md`, Anhänge in `<Titel>.dateien/`, Verweise im Text zeigen dorthin – und „Importieren …“: ein ZIP mit Markdown-Dateien (Ordner werden Ordner, Bilder und Dateien neben den Notizen werden Anhänge), ein Joplin-Export (.jex; Notizbücher, Notizen, Ressourcen; verschlüsselte Joplin-Notizen werden übersprungen; Angaben zur Notiz sind nur der letzte Block der Datei, Zeilen wie „Telefon: 0221 123“ am Ende des Textes bleiben Text) oder eine Markdown-Datei. Alles kommt in einen neuen Ordner „Import <Datum>“; bis 256 MiB je Datei, die Grenzen für Notizen, Ordner und Anhänge gelten wie beim Anlegen von Hand.
- **Tabellen (seit 1.60):** „… › Tabelle“ (auch im Rechtsklick-Menü) öffnet die Tabelle an der Schreibmarke als Raster zum Ausfüllen, mit Zeile/Spalte hinzufügen und entfernen; ohne Tabelle dort entsteht eine neue (3 × 3). „Übernehmen“ schreibt sie als Markdown-Tabelle zurück (ausgerichtet, `|` in Zellen geschützt).
- **Menüleiste** (Desktop): Ablage › Neue Notiz, Neuer Ordner.
- Text wird nie abgeschnitten (Titel und Ordnernamen brechen zwischen ganzen Wörtern um), Felder tragen den Glaston (`color-mix(in srgb, Textfarbe 9 %, transparent)`), Zustände stehen in Worten, nicht nur in Farbe.

## Eigene Web-App unter /notizen

- Das Programm hat die Adresse `/notizen`. Im Arbeitsplatz öffnet es sich als Fenster, am Handy als Seite – wie jedes Programm.
- Für den iPhone-Home-Bildschirm hat `/notizen` ein eigenes Manifest (`/notizen.webmanifest`: Name „TitanOS Notizen“, Kurzname „Notizen“, `id` und `scope` `/notizen`, Start `/notizen?app=1`) und ein eigenes Symbol (`/icons/notes-180|192|512.png`, Notizblock auf Gelb). In Safari `https://<nas>/notizen` öffnen, „Zum Home-Bildschirm“: Die App startet ohne Arbeitsplatz, nur mit den Notizen (`lib/notes-app.ts`). Nicht auf einem echten iPhone geprüft.

## Teilen zwischen Konten

Wie bei Kalendern, Erinnerungs-Listen und Adressbüchern (§133, `docs/KALENDER.md` „Teilen zwischen Konten“):

- **Was:** eine einzelne Notiz oder ein Ordner mit allem darin („Teilen“ an der Notiz bzw. „⋯ › Teilen“ am Ordner). Je Konto „Nicht geteilt“, „Ansehen“ oder „Bearbeiten“; „Speichern“ setzt die Liste, „Teilen beenden …“ fragt schlicht.
- **Rechte:** „Ansehen“ liest Notizen und Anhänge. „Bearbeiten“ ändert Notizen und fügt Anhänge hinzu; in einem geteilten Ordner legt es auch Notizen an und löscht sie. Ordner anlegen, umbenennen, verschieben und löschen, Notizen zwischen Ordnern verschieben und Teilen bleiben beim Besitzer. Eine einzeln geteilte Notiz löscht nur der Besitzer; die andere Person kann sie nur aus ihrer Ansicht „Entfernen“ (nichts wird gelöscht).
- **Einmal gespeichert, beim Besitzer.** Die Person sieht geteilte Notizen unter „Mit mir geteilt“ bzw. „Geteilte Ordner“ mit „geteilt von <Konto>“ und „nur ansehen“ in Worten. Sie kennt sie unter einer eigenen Kennung (UUID der Freigabe, `<freigabe>` oder `<freigabe>.<id>`); die Kennungen des Besitzers führen für andere zu `404`.
- **Serverseitig je Anfrage geprüft:** Jede Route löst die Kennung für das fragende Konto neu auf; die Freigabe trägt die Anlegezeit des Empfängers (ein neues Konto gleichen Namens erbt nichts). Teilen beenden, Verschieben einer Notiz aus dem geteilten Ordner, Löschen oder ein gelöschtes Konto wirken bei der nächsten Anfrage. Geschrieben wird unter der Sperre der Notizen nach erneuter Prüfung.
- **Kontoliste:** `GET /api/v1/notes/share-accounts` nennt nur Namen, ohne das eigene Konto.

## Kyce

Kyce erreicht Notizen nur über die Werkzeuge `notes_search`, `notes_read`, `notes_create` und `notes_update` (eingebaut seit 1.94, `docs/KYCE.md`; Kyce für Android über MCP mit `pim:read`/`pim:write`, `docs/MCP.md`), im Bereich Notizen nach Obergrenze des Administrators und eigener Wahl; geteilte Notizen nur mit den Rechten der Person. Löschen kann Kyce Notizen nicht. Nicht über andere API-Tokens oder den Cluster.

## Schnittstelle

Alle Routen sind `user` + `clusterLocal` + `browserOnly` (eine Web-Sitzung dieses Knotens; keine Tokens, kein MCP, keine In-Process-Aufrufe, nicht über den Cluster), keine steht in `publicRoutes` oder im Werkzeugkatalog (`TestNotesRouteRights`). Installieren und Entfernen nur Besitzer/Administratoren. Ohne Installation antwortet jede Route außer `/notes/app` `404 notes_off`.

```
GET    /api/v1/notes/app                     Zustand (Volume nur für Besitzer/Administratoren)
POST   /api/v1/notes/app                     installieren
DELETE /api/v1/notes/app                     entfernen (löscht nichts)
GET    /api/v1/notes                         Ordner und Notizen (eigene und geteilte)
GET    /api/v1/notes/search?q=               Suche
GET    /api/v1/notes/share-accounts          andere Konten (nur Namen)
POST   /api/v1/notes/notes                   {folder, text}
GET    /api/v1/notes/notes/{id}              mit Text
PUT    /api/v1/notes/notes/{id}              {text, rev[, title]} | {folder} | {pinned} | {template} | {restore: true} | {text, rev, title, lock: true} | {text, rev, unlock: true}
GET|PUT /api/v1/notes/lock                   der umhüllte Notizschlüssel (lock.json, mit kid) und der Pfeffer (1.62)
POST   /api/v1/notes/lock/pepper             legt den Pfeffer beim ersten Einrichten an (1.62)
GET    /api/v1/notes/preview?url=            Karte eines Links, vom NAS gelesen (1.61; 404 notes_preview, wenn nicht lesbar)
GET    /api/v1/notes/export                  alle eigenen Notizen als ZIP (1.61)
POST   /api/v1/notes/import?kind=zip|jex|md  die Datei als Körper, in einen neuen Ordner (1.61)
GET    /api/v1/notes/trash                   der Papierkorb mit {notes, days} (1.60)
DELETE /api/v1/notes/trash                   Papierkorb leeren (1.60)
GET    /api/v1/notes/notes/{id}/backlinks    Notizen, die mit [[Titel]] hierher verweisen (1.60)
GET    /api/v1/notes/notes/{id}/versions     frühere Versionen ohne Text, neueste zuerst (1.58)
GET    /api/v1/notes/notes/{id}/versions/{rev}   eine Version mit Text (1.58)
DELETE /api/v1/notes/notes/{id}              in den Papierkorb; aus dem Papierkorb endgültig (1.60)
POST   /api/v1/notes/notes/{id}/attachments?name=[&encrypted=1|&unlocking=1]   Datei als Körper (1.62: verschlüsselt; Klartext in eine gesperrte Notiz nur mit unlocking=1 beim Entfernen der Sperre)
GET    /api/v1/notes/notes/{id}/attachments/{att}   Bilder inline, sonst Download (?download=1 immer)
DELETE /api/v1/notes/notes/{id}/attachments/{att}
POST   /api/v1/notes/folders                 {name, parent}
PUT    /api/v1/notes/folders/{id}            {name} | {parent}
GET    /api/v1/notes/folders/{id}/content    was Löschen mitnimmt
DELETE /api/v1/notes/folders/{id}
GET|PUT|DELETE /api/v1/notes/notes/{id}/shares, /api/v1/notes/folders/{id}/shares
DELETE /api/v1/notes/shared/{id}             Empfänger entfernt eine Freigabe aus seiner Ansicht
```

Fehlercodes `notes_*` (`notes_off`, `notes_unavailable`, `notes_not_found`, `notes_read_only`, `notes_owner_only`, `notes_conflict`, `notes_invalid`, `notes_too_big`, `notes_full`, `notes_share_invalid`, `notes_no_volume`, `notes_volume_missing`), Texte in `web/src/lib/i18n/features/notes156.*.json`.

**Anhänge anderer Konten laufen nie in der Seite:** Nur am Inhalt erkannte PNG-, JPEG-, GIF- und WebP-Bilder kommen inline; alles andere (auch SVG und HTML) als `application/octet-stream` mit `Content-Disposition: attachment`, immer mit `X-Content-Type-Options: nosniff` und `Content-Security-Policy: default-src 'none'; sandbox`. HTML im Markdown bleibt Text (`html: false`), Links nur zu http(s), mailto, Seiten von TitanOS und eigenen Anhängen; Bilder lädt die Seite nur aus den Anhängen der Notiz; jede andere Bildadresse (fremder Host oder eine Seite von TitanOS) bleibt ein Link, damit eine geteilte Notiz beim Ansehen keine Anfragen im Namen der lesenden Person auslöst.

## Grenzen

- Kein Abgleich mit dem iPhone (keine Notizen-App von Apple, kein CalDAV/WebDAV-Weg) – bewusst so entschieden.
- Eine ältere Version (1.59 und davor) kennt den Papierkorb nicht: Speichert sie die Notizen, erscheinen Notizen aus dem Papierkorb wieder in der Liste (es geht nichts verloren). Tags, Vorlagen und Verknüpfungen zeigt sie nicht. Die persönliche Sicherung und das Archiv der Kalender nehmen Notizen nicht mit; Datensicherungen des Volumes erfassen `.titanos/notes` nur, wenn sie `.titanos` sichern.
- Kein gleichzeitiges Bearbeiten in Echtzeit: Ändern zwei Personen dieselbe Notiz, gewinnt die erste, die zweite bekommt den Hinweis und lädt neu. Andere Fenster laden alle 20 Sekunden nach.
- Je Notiz höchstens 1 MiB Text, je Konto 10 000 Notizen und 1 000 Ordner, je Notiz oder Ordner höchstens 100 Konten.
- Die Suche liest die Texte bei jeder Anfrage (kein Index); für sehr viele große Notizen ist sie langsamer.
- Rückgängig gilt nur, solange die Notiz offen ist; danach helfen die Versionen. „Automatisch speichern“ gilt je Gerät.
- Gesperrte Notizen: Eine kurze PIN schützt vor anderen Konten, Kyce, der Suche und vor einer Kopie des Volumes oder einer Sicherung allein (der Pfeffer liegt auf dem Stick) – nicht vor jemandem mit Zugriff auf Volume und Stick zugleich (eine 4-stellige PIN ist dann in Sekunden durchprobiert; Kontopasswort oder Passkey sind stärker) und nicht vor einem NAS, dessen Oberfläche manipuliert wurde und die PIN mitliest. Wer PIN, Passwort, Passkey und Wiederherstellungsschlüssel verliert, kommt nicht mehr an die Notiz. Nach einer Änderung des Kontopassworts öffnet das alte Passwort die Notizen, das neue erst nach „Sperre einrichten …“. Speichert eine ältere Version (1.61 und davor) `notes.json` neu, fehlt der Pfeffer: dann öffnen nur Passkey und Wiederherstellungsschlüssel. Die Namen der Anhänge bleiben wie der Titel lesbar (der Inhalt ist verschlüsselt). Der Notizschlüssel eines Kontos ist festgelegt (Kennung `kid` in `lock.json` und in jedem Umschlag): ein zweites Einrichten auf einem anderen Gerät ersetzt ihn nie (`409`), ein Umschlag mit fremdem Schlüssel wird abgewiesen. Der Pfeffer entsteht erst beim ersten Einrichten (`POST /notes/lock/pepper`), steht nicht im Diagnosepaket und ist in der Stick-Sicherung enthalten.
- Nicht geprüft: ein echtes NAS mit Volume, ein echtes iPhone (Home-Bildschirm, Tastatur), Safari.

## Geprüft (1.63)

- Oberfläche: `scripts/test-ui-notizen-156.mjs` erweitert (Seitenfeld des Agenten, Schnellaktion mit der Kennung der Notiz in der Frage, Antwort, Karte freigeben; Bilder `Entwuerfe/163-notizen/`). Nicht geprüft: ein echtes Modell.

## Geprüft (1.62)

- Go: `backend/internal/notes/lock_test.go` (Umschlag nur mit Sperren, kein gesperrtes Anlegen, Sperren löscht Klartext-Anhänge und Versionen, Klartext und Agent-„Anhängen“ abgewiesen, neuer Umschlag behält den Titel ohne Version, Suche nur im Titel, nicht teilbar, im geteilten Ordner unsichtbar, `lock.json` übersteht das Neuschreiben des Index, zweiter Schlüssel und Keyring ohne Kennung abgewiesen, Umschlag mit fremdem Schlüssel abgewiesen, Schreiber eines geteilten Ordners können eine gesperrte Notiz weder ändern noch löschen, Klartext-Anhang nur beim Entfernen der Sperre, Entsperren, verlorenes Merkmal am Text erkannt; Pfeffer je Konto und nie durch Lesen angelegt).
- Web: `web/tests/lib/notes-162.test.ts` (Umhüllungen öffnen nur mit ihrem Geheimnis und Pfeffer, Wiederherstellungsschlüssel auch klein und ohne Striche auf einem neuen NAS, Passkey-Umhüllung, Text nur in seiner Notiz, Anhänge hin und zurück).
- Oberfläche: `scripts/test-ui-notizen-156.mjs` erweitert (Sperre mit PIN einrichten, Wiederherstellungsschlüssel erst nach Bestätigung, beim NAS nur Umschlag und keine PIN, Jetzt sperren, falsche PIN abgewiesen, richtige PIN, Bearbeiten geht verschlüsselt, Entsperren mit dem Wiederherstellungsschlüssel; Bilder `Entwuerfe/162-notizen/`).
- Nicht geprüft: Passkey mit PRF auf echten Geräten (iPhone, Android, Windows Hello) und Safari.

## Geprüft (1.61)

- Go: `backend/internal/notes/transfer_test.go` (Export mit Ordnern und Anhang, Import desselben ZIP für ein anderes Konto mit umgeschriebenem Bildverweis, kein ZIP abgelehnt; Joplin-Export mit Notizbuch, Notiz und Bild sowie mit Textzeilen, die wie Angaben aussehen, und einem Dateinamen mit Leerzeichen und Klammern) und `backend/internal/api/notes_161_test.go` (Karte mit Titel, Seite, Beschreibung und Bild als `data:`, Heimnetz-Adresse nicht gelesen, `file:` abgelehnt, Export und Import über HTTP).
- Oberfläche: `scripts/test-ui-notizen-156.mjs` erweitert (Link-Karte nur für den Link allein, YAML-Anhang ansehen, Export-Link, Import mit Ergebnis; Bilder `Entwuerfe/161-notizen/`).
- Nicht geprüft: echte Seiten aus dem Internet, ein echter Joplin- oder Obsidian-Export, Drucken in Safari.

## Geprüft (1.60)

- Go: `backend/internal/notes/organize_test.go` (Tags ohne Code und Überschriften, Verknüpfungen, Papierkorb: weg aus Liste, Suche und Freigabe, kein Bearbeiten darin, Wiederherstellen, Rückverweise, Ordner löschen legt Notizen in den Papierkorb, nach 31 Tagen endgültig, Leeren, Vorlage).
- Web: `web/tests/lib/notes-158.test.ts` erweitert (Tabelle an der Schreibmarke lesen und zurückschreiben, neue Tabelle, `[[…]]`, `#tag`, Überschriften für das Inhaltsverzeichnis auch mit Checkliste).
- Oberfläche: `scripts/test-ui-notizen-156.mjs` erweitert (Vorlage, Tabellen-Editor, Inhaltsverzeichnis, Verknüpfung mit Rückverweis, Tag-Filter, Sortierung, Papierkorb mit Rückgängig, Endgültig löschen; Bilder `Entwuerfe/160-notizen/`).

## Geprüft (1.58)

- Go: `backend/internal/notes/versions_test.go` (Versionen beim schnellen Speichern zusammengefasst, nach 5 Minuten neu, höchstens 20, nur mit Leserecht, Datei root 0600, mit der Notiz gelöscht).
- Web: `web/tests/lib/notes-158.test.ts` (Code beim Einfügen erkannt, Sätze/Listen/„Name: Wert“ nicht, nicht in einem Block, ``` + Enter, Checkliste/Überschrift/Fett/Code der Menüs).
- Oberfläche: `scripts/test-ui-notizen-156.mjs` erweitert (kein Speichern ohne Knopf, Nachfrage mit „Abbrechen“, Strg+S, eingefügtes YAML mit Block und Rückgängig, ``` + Enter, Schreibfeld wächst auf 80 Zeilen ohne eigenen Rollbalken, Rechtsklick-Menü, „…“-Menü im Bild, Versionen, eingeklappte Leiste mit Ordner, Einstellungen mit „Automatisch speichern“, Leiste unten und Tippen zum Schreiben am Handy; 1280 und 390 px, hell und dunkel, kein abgeschnittener Text, keine dunklen Felder, Kontrast ab 4,5:1). Bilder: `Entwuerfe/158-notizen/`.
- Nicht geprüft: ein echtes NAS, ein echtes iPhone (Tastatur, langes Drücken), Safari.

## Geprüft (1.56)

- Go: `backend/internal/notes/notes_test.go` (Speichern, Revision, Ordner mit Tiefe und Verschieben, Teilen von Notiz und Ordner mit Lesen/Schreiben, Ende sofort, Kennungen, Bindung an das Konto, Neustart, Konto löschen, Anhänge mit Typerkennung, Suche, Titel, ohne Volume, Volume fest beim Installieren) und `backend/internal/api/notes_156_test.go` (jede Route nur Web-Sitzung, Installieren/Entfernen nur Admin ohne Datenverlust, Teilen und Anhänge über HTTP mit Kopfzeilen, Agent-Rechte, Karte vor dem Schreiben, kein Überschreiben nach Änderung, nur-lesend geteilte Notiz).
- Web: `web/tests/lib/notes-156.test.ts` (Kästchen je Zeile, Spracherkennung, sichere Links, Baum, App-Modus), Svelte-Prüfung, alle Webtests.
- Oberfläche: `scripts/test-ui-notizen-156.mjs` (isolierte Testdaten über `ctx.route`): Ordner, Notiz mit Checkliste und Code-Block, Abhaken, Teilen-Dialog, nur-lesend geteilte Notiz, App-Center; bei 1280 px und 390 px, hell und dunkel, ohne abgeschnittenen Text, ohne deckend dunkle Felder und mit Kontrast ab 4,5:1 der Titel, Zeilen, Zustände und Überschriften; dazu die echten Rahmen: `/notizen?app=1` als Seite allein mit eigenem Manifest, Symbol und Namen, das Fenster am Arbeitsplatz (1280 px) und die Seite im Handy-Rahmen (390 px). Bilder unter `Entwuerfe/156-notizen/`.
- Bestehende Oberflächenprüfungen nach den Änderungen an gemeinsamen Teilen: `test-ui-teilen-149` (Teilen-Dialog), `test-ui-personal-agent` und `test-ui-desktop` grün; `test-ui-webapps` scheitert im Schritt 4 (Handy-Startraster `.home .app`, das es seit dem Nordlicht-Start 1.37 nicht mehr gibt) – unabhängig von 1.56.

## Checklisten und Objektmenüs ab 1.64

„Neue Notiz aus Vorlage“ öffnet Checklisten und Einkaufslisten mit bedienbaren Aufgaben. Auf eine leere Zeile tippen, den Text eingeben und mit Enter gleich den nächsten Punkt erfassen. Ein Tipp auf die beschriftete Zeile wechselt den Haken. Die Zahl der erledigten Punkte steht bei „Punkt hinzufügen“. Das Menü am Punkt bietet Text bearbeiten, einen weiteren Punkt, Verschieben, Duplizieren und Löschen. Bereits vorhandene Markdown-Notizen verwenden dieselbe Darstellung, auch bei Aufgaben zwischen Absätzen und Code. Ein Haken wird sofort gespeichert. Enthält die Notiz manuelle, noch ungespeicherte Textänderungen, sichert „Speichern“ den gemeinsamen Entwurf. Mehrere schnelle Einzeländerungen warten auf die Revision der vorigen Antwort.

Rechtsklick oder Umschalt+F10 auf einer Notiz, einem Ordner, Anhang oder Aufgabenpunkt öffnet die passenden Aktionen. Am Touchscreen sind sie über „…“ und langes Drücken auf dem Eintrag erreichbar. Die Textauswahl im Schreibfeld bleibt beim System. Die Notizliste zeigt einen kurzen Auszug unter dem Titel. Bei gesperrten Notizen bleibt der Auszug leer. Der Notizbereich verwendet die TitanOS-Oberflächenfarbe, gerundete Gruppen und Menüs. Auf schmalen Geräten fasst das Aktionsmenü die selteneren Werkzeuge zusammen.

## Schreiben, Werkzeuge und Navigation

Neue Notizen öffnen ein leeres Schreibfeld. Im Desktopfenster stehen Tabelle, Rechner, Zeichnung, Präsentation und PDF-Quelle als beschriftete Werkzeuge über der Seite. Auf dem Handy sind sie über „…“ erreichbar. „Aa“ öffnet beim Schreiben die Textformatierung. Bei genügend Platz sind Schriftgröße, Fett und Kursiv auch direkt erreichbar. Über „Weiterschreiben“ lässt sich normaler Text zwischen den Werkzeugen einfügen. Beim Markieren von Text erscheint die Aktion für Kyce, wenn für das Konto ein Modell gewählt ist. Im Seitenfeld bleibt sichtbar, auf welche Passage sich die Frage bezieht.

Der freie Rechner akzeptiert Klammern, Dezimalzahlen, Prozent sowie die vier Grundrechenarten. Die Gehaltsvorlage berechnet das durchschnittliche monatliche Brutto aus Stundenlohn, Wochenstunden und bezahlten Wochen im Jahr. Die Ausgabenvorlage summiert drei Beträge. Die Planung berechnet Menge × Stückpreis einschließlich einer prozentualen Reserve.

In der Zeichnung ein Symbol einfügen und beschriften. Verschieben geht mit Finger, Maus oder Pfeiltasten. „Verbinden“ und das zweite Symbol erzeugen eine gerade Linie. Sie folgt beiden Symbolen. Unter „Verbindungen“ lässt sie sich einzeln lösen. Eine Präsentation enthält Folien mit Titel und Text sowie Vor- und Zurück-Schaltflächen. „PDF-Quelle“ öffnet einen PDF-Anhang auf einer bestimmten Seite. Den gewünschten Bereich kann man aufziehen oder mit der Tastatur anpassen. Seitenzahl, Markierung und Beschriftung bleiben in der Notiz.

Die oberste Ordnerebene dient als Notizbuch, seine direkten Unterordner erscheinen als Abschnittsregister. Gespeicherte Filter können Wörter mit `#tag`, `is:pinned`, `has:files` und `has:pdf` kombinieren. Lesezeichen führen zu einer Seite oder einem Werkzeug, weitere Ablageorte verweisen auf dieselbe Seite. Lesezeichen, Ablageorte und Filter gehören zum Konto. „Zuletzt geöffnet“ wird pro Konto und Browser geführt. Die Übersicht „Offene Aufgaben“ führt zur Quellzeile und erlaubt das Abhaken bei Schreibrecht.

Die Notizen-Einstellungen übernehmen standardmäßig das globale Erscheinungsbild von TitanOS. Die Auswahl „Hell“ oder „Dunkel“ überschreibt die Helligkeit. Der Deckkraftregler beginnt bei 90 % (10 % Transparenz). Die Auswahl gilt für diesen Browser. Die Systemeinstellungen für reduzierte Transparenz und reduzierte Bewegung werden berücksichtigt.

## Handy im Querformat ab 1.65

Beim Drehen bleibt die Notiz geöffnet, auch wenn ein breites Smartphone 900 CSS-Pixel überschreitet. In einer geöffneten Notiz stehen „Zurück“ und die Werkzeuge nebeneinander. Im TitanOS-Rahmen bleibt das App-Menü über den schmalen App-Kopf erreichbar. Die untere Systemleiste erscheint wieder in der Notizliste. Das Inhaltsverzeichnis lässt sich bei Bedarf öffnen. Die Darstellung gilt auch für die vom Home-Bildschirm gestartete Notizen-App.

## Schreiben im Dokument

Tabellenzellen und die Beschriftung eines Checklistenpunkts lassen sich im Dokument bearbeiten. Ein Häkchen erledigt den Punkt. Enter wechselt zum nächsten freien Punkt oder legt einen an. Die drei Punkte neben der Tabelle bearbeiten Zeilen und Spalten. Ein breites Tabellenblatt scrollt im eigenen Bereich. In „Weitere Aktionen“ öffnet „Markdown-Quelle bearbeiten“ den vollständigen Quelltext.

Eine eingebettete Zeichnung zeigt zunächst nur ihren Inhalt. Auf die Zeichenfläche tippen und „Bearbeiten“ wählen, um Symbole einzufügen oder zu verändern. Die Symbolbibliothek bietet Vorschauen, Suche, Kategorien, Favoriten und zuletzt verwendete Symbole. Nach der Auswahl bestimmt ein Klick auf die Zeichenfläche die Position. Zum Verbinden ein Symbol auswählen, „Verbinden“ drücken und das Ziel wählen. Die Endpunkte folgen den Symbolen. „Fertig“ beendet das Zeichnen. Die freien Zeilen vor und nach der Zeichnung nehmen Text direkt auf.

Die Piktogramme stammen aus dem lokal gebündelten Paket Phosphor Icons (MIT, siehe THIRD_PARTY_LICENSES). Die technischen Zeichen für Steckdose, Sicherung, Verteiler, Ventil, Pumpe, Netzwerkswitch, Router und Werkbank sind eigene TitanOS-Grafiken unter der Projektlizenz. Für die Bibliothek ist keine Verbindung zu einem Grafikdienst erforderlich.

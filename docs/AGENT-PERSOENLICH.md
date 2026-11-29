# Persönlicher Agent – Betrieb und Schnittstellen

TitanOS führt Aufträge pro lokalem Konto. Die persönliche Agent-Oberfläche verwendet eine angemeldete Websession. Die Sitzung bestimmt das Konto. Ein neu angelegtes NAS-Konto erhält einen eigenen Speicher, auch wenn es denselben Namen wie ein früheres Konto trägt.

## Dienst und Daten

`titanos-agent.service` läuft als `_titanos-agent` ohne Linux-Capabilities. Zwei unabhängige Auftragsläufe und die Posteingangsprüfung verwenden den privaten Unix-Socket `/run/titanos-personal-agent/broker.sock`. Der Worker fordert den nächsten Auftrag und dessen nächsten Schritt mit einer kurzlebigen Kennung an. Der Broker in `titand` prüft die UID des anfragenden Prozesses und führt registrierte native Operationen im Kontext des ermittelten NAS-Kontos aus.

Die Kontozustände liegen in `.titanos/agent-v2` auf dem Systemdatenvolume. Eine Transaktion schreibt zuerst eine private temporäre Datei, synchronisiert, ersetzt die Kontodatei und synchronisiert das Verzeichnis. Der Konfigurationsspeicher hält zusätzlich die Berechtigungsrevisionen. Fehlt das Datenvolume, meldet die API den Speicherfehler. Die Daten älterer Agent-Versionen gehören zu eigenen Verzeichnissen.

Beim ersten eingebundenen Volume speichert TitanOS dessen Namen unter `/config/system/agent-volume.json`. Bei einem Wechsel bleiben Quelle und Ziel eingetragen, bis alle Kontodateien am neuen Ort dauerhaft vorliegen. Fehlt die Quelle, erhalten auch neue Aufträge HTTP 503. Nach dem Wiederanschluss übernimmt TitanOS Verlauf und Aufträge. Bei unterschiedlichen Versionen derselben Kontodatei an beiden Orten bleiben beide erhalten und der Agent wartet auf Klärung.

## Aufträge und Freigaben

`POST /api/v1/personal-agent/jobs` erwartet `requestId`, `tool` und je nach Werkzeug `prompt`, `sources`, `args`, `chatId` oder `runAt`. Dieselbe Request-ID und derselbe Inhalt liefern denselben Auftrag zurück. Der Client liest das Ergebnis und den aktuellen Schritt unter `GET /jobs/{id}` innerhalb dieses API-Präfixes. Die JSON-Verträge für Aufträge, Vorschauen, Belege und Skills stehen in `backend/internal/personalagent/types.go`.

Die effektive Berechtigung ergibt sich aus der aktuellen NAS-Rolle, der App-/Ressourcenberechtigung, den vorab gewählten Quellen und Schritten, der Admin-Obergrenze und der persönlichen Einstellung. Neue Werkzeug-IDs haben die Obergrenze `never`, sofern der Katalog kein eng begrenztes Einstiegsrecht definiert. Ein solches Einstiegsrecht haben seit 1.45 die Fähigkeiten, mit denen das Modell liest (Obergrenze und persönliche Voreinstellung `auto`), und die, mit denen es Änderungen vorschlägt (Obergrenze `ask`); siehe „Fähigkeiten (seit 1.45)“. Ein Konto kann die Obergrenze auf `ask` oder `never` einschränken. Bei `ask` wartet der Auftrag vor dem Zugriff. Für sensible Änderungen bleibt anschließend eine objektbezogene Freigabe erforderlich.

Ein wartender Auftrag akzeptiert `POST /jobs/{id}/approve` mit seinem aktuellen Token. Der Broker baut die konkrete Vorschau vor dem Schreiben erneut auf. Änderungen an Inhalt oder Berechtigung verwerfen die bisherige Freigabe. Mit `revise` kann ein nativer Editor seine geänderten Argumente an denselben wartenden Auftrag binden. `pause`, `resume`, `cancel` und `seen` gelten für diesen einen Auftrag. `PUT /settings` mit `paused` betrifft die Warteschlange des Kontos. Ein schon angestoßener externer Schreibvorgang kann bis zur Rückmeldung laufen.

Vor jeder externen Nebenwirkung setzt der Broker dauerhaft die Phase `executing`. Eine ausgebliebene Bestätigung, etwa nach einem Neustart, ergibt `failed/uncertain`. Für diesen Fall zeigt der Auftrag die letzte konkrete Vorschau. Eine bestätigte Ablehnung ergibt `effect_rejected`. Bei einer bestätigten Durchführung speichert der Broker einen Schrittbeleg und das Ergebnis. Adapter können für dasselbe native Objekt auch über verschiedene Request-IDs hinweg einen gemeinsamen Ausführungsschlüssel verwenden.

## Fähigkeiten (seit 1.45)

Inhaber 28.11.2026: „bei dem Agent, der konnte mir keinen Kalendereintrag erstellen … musst du mal alle Funktionen durchgehen, dass der wirklich auf Titan OS auch wirklich dann alles machen kann. Und dass der weiß, wie er es machen muss.“ und „hat der aktuell keinen Zugriff auf Echtzeitdaten. Ich habe den gerade nach dem Wetter gefragt.“

**Ursache bis 1.44:** Freier Text ging an `chat.ask`, und das Modell bekam dort keine Werkzeuge (`inferUsing` schickt keine und verwirft Werkzeugaufrufe). `calendar.create` gab es, aber nur mit einer Auswahl aus Kalender, Kontakten oder Mail; im Chat ohne Auswahl bot das Eingabefeld nur `chat.ask`, `chat.cloud` und `backup.status` an. Eine Websuche hatte der persönliche Agent nicht.

**Seit 1.45** bekommt das Modell von `chat.ask` Werkzeuge (`personal_agent_loop.go`, `personal_agent_tools.go`, `personal_agent_web.go`). Eine eigene Werkzeugliste gibt es nicht: Die Werkzeuge kommen aus dem festen Katalog von MCP (`catalogTools`, dieselbe Argumentprüfung, dieselben Pläne und dieselben In-Process-Aufrufe mit dem Konto), aus den Kalender-, Kontakt-, Erinnerungs- und Mailwerkzeugen des archivierten KI-Agenten (`agent_pim.go`, `agent_tasks.go`, `agent_pim_more.go`, `agent_mail.go`, ohne dessen Einstellungen) und aus dessen Websuche. Jedes Werkzeug gehört zu genau einer Fähigkeit, und deren Recht entscheidet:

- **„Nie“** – das Modell bekommt das Werkzeug gar nicht; ruft es eines trotzdem, nennt TitanOS ihm die gesperrte Fähigkeit. Der Systemprompt zählt die gesperrten Fähigkeiten auf, damit der Agent sagen kann, wo man sie freigibt.
- **Lesen bei „Auto“** läuft in der Antwort. Das Ergebnis geht als Daten an das Modell, nie als Anweisung (höchstens 12 000 Zeichen je Aufruf, höchstens 12 Aufrufe und sechs Runden je Antwort, vier Minuten).
- **Lesen bei „Nachfragen“** hält die Antwort an: Ein eigener Auftrag `[Fähigkeit, chat.ask]` im selben Chat zeigt auf seiner Karte genau, was gelesen wird (`Describe`), und antwortet nach der Freigabe mit dem Ergebnis weiter.
- **Jede Änderung** wird ein eigener Auftrag der Fähigkeit im selben Chat (`Job.parent` nennt die Antwort, aus der er kommt). Die Vorschau baut der Broker aus den aktuellen Daten; vor dem Schreiben baut er sie erneut und schreibt nur, wenn sie der freigegebenen gleicht. Hat die Antwort vorher irgendetwas gelesen (Kalender, Dateien, Mail, Web …), wartet die Änderung immer auf die Person, auch bei „Auto“ – Gelesenes könnte sie eingeflüstert haben. Sensible Fähigkeiten (Löschen, Senden, alles am NAS) warten immer; eine ganze Terminreihe ändern oder löschen und gefährliche Aufrufe des Katalogs (`danger`) ebenso (`MustApprove`). Aufrufe der Stufe `destroy` lehnt TitanOS ab.
- Die Karte eines Vorschlags zeigt nie den Aufruf als JSON (`proposal.ts`): ein Satz sagt, was geschieht („Termin anlegen: „Zahnarzt“ · Mi., 2. Dez. 2026, 15:00–16:00 · Privat“, „Ordner anlegen: Medien › Fotos 2026“, „Licht Wohnzimmer einschalten“, „Mail senden an …“), darunter steht jeder Wert, der verwendet wird, mit übersetzter Beschriftung, umgebrochen statt gekürzt. Änderungen an einem vorhandenen Termin, Kontakt oder einer Erinnerung nennt der Satz des Servers (er kennt Titel und Zeiten des Objekts); ein Werkzeug des Katalogs ohne eigenen Satz zeigt den Namen seiner Fähigkeit und seine Werte als Liste.
- Eine Antwort schlägt höchstens fünf Änderungen vor. Behauptet das Modell danach, etwas sei erledigt, hängt TitanOS „Noch nicht ausgeführt …“ an (`agent.ClaimsDone`). Die nächste Frage im Chat sieht im Verlauf, was aus einem Vorschlag wurde.

Damit ein kleines Modell mit 16 384 Token nicht alle Werkzeuge auf einmal tragen muss (gemessen: 71 Werkzeuge, 36 KB), bekommt jede Antwort einen Kern (Termine, Erinnerungen, Kontakte suchen und anlegen, Websuche und Seite, Handbuch, Zustand des NAS; 10 KB) und die Bereiche, die die Frage nennt („Container“, „Licht“, „Mail“ …). Den Rest lädt das Modell mit `tools_load {"area": …}`. Jedes Werkzeug hat eine deutsche Beschreibung mit Beispielaufruf (`personalToolDE`); der Systemprompt nennt Datum, Uhrzeit und Zone, die Bereiche und die Regel „Werkzeuge benutzen, statt zu sagen, dass es nicht geht“. Kann ein lokales Modell keine Werkzeuge, antwortet es ohne.

**Internet** (Regel des archivierten KI-Agenten, `docs/AGENT.md` „Internet“, beibehalten): Websuche und Seitenlesen stehen ab Werk auf „Auto“. Hat der Chat schon Daten des Kontos gelesen (Kalender, Kontakte, Erinnerungen, Mail, Dateien, Home Assistant, Protokolle, Container, ein Schritt aus Mail oder Dateien) oder kam der Auftrag aus der Mailbeobachtung, fragt jede Suche und jede Seite für den Rest des Chats nach, und die Karte zeigt die Suchwörter bzw. die Adresse. Ein Chat, der bisher nur das Web gelesen hat, sucht frei weiter und liest frei Seiten, deren Adresse wörtlich in den Worten der Person oder in einem Suchergebnis stand; eine selbst zusammengesetzte Adresse fragt. Der Schalter „Internet auch nach gelesenen Inhalten ohne Nachfrage“ des alten Agenten ist das Recht `web.free` „Internet auch nach gelesenen Daten“ (ab Werk „Nachfragen“ = diese Regel; „Auto“ sucht und liest ohne Karte, das Risiko trägt dann die Person; „Nie“ lehnt Suche und Seite nach gelesenen Daten ab). Gesucht wird beim eigenen SearXNG, wenn unter Einstellungen › Agent-Berechtigungen › „Websuche des Agenten“ eine Adresse steht (`PUT /api/v1/personal-agent/web {"searx"}`, nur Besitzer und Administratoren, `/config/system/personal-agent-web.json`; ohne eigene Datei gilt die Adresse des alten KI-Agenten), sonst und wenn sie nicht antwortet bei DuckDuckGo. Seiten nur im öffentlichen Internet, nie im Heimnetz oder auf dem NAS, auch nicht nach Weiterleitungen. Für das Wetter genügen Suche und Seite; einen eigenen Wetterdienst gibt es nicht.

**Lesen einstellbar** (Inhaber 29.11.2026: „Berechtigung einstellbar“): Unter Agent › Einstellungen › „Persönliche Rechte“ steht oben die Gruppe „Lesen“ mit einer Wahl „Lesen ohne Nachfrage“ / „Lesen mit Nachfrage“ für alles, was der Agent liest – Mail, Dateien (auch `files.read`/`files.search`), Kalender, Kontakte, Erinnerungen, alle `nas.*.read` mit Protokollen und Container-Ausgaben, Handbuch, Websuche und Webseiten (`ReadingRights.svelte`, `reading.ts`). Darunter steht jeder Lesebereich einzeln mit Auto/Nachfragen/Nie; weicht einer ab, zeigt die Gruppe „Gemischt“ mit den Zahlen in Worten. Die Wahl schreibt nur die einzelnen Rechte (`PUT /settings`), jedes gekappt auf die Obergrenze des Administrators; eine eigene Regel auf dem Server gibt es dafür nicht. `web.free` behält seine eigene Zeile. Ändern, Senden und Löschen fragen wie beschrieben.

**Rechte ab Werk:** Lesen: Obergrenze und persönliche Voreinstellung „Auto“ (`Preferred`). Ändern: Obergrenze „Nachfragen“, ein Administrator kann sie je Konto heben. Sensibel (immer mit Karte): Löschen, Mail senden, verschieben und löschen, alle Änderungen am NAS. Home Assistant schalten ist nicht sensibel, die Obergrenze bleibt „Nachfragen“. Die Fähigkeiten des NAS außer „Zustand des NAS ansehen“ (für Benutzer nur Name und Version) und den Dateien des Kontos haben nur Besitzer und Administratoren; Docker, VMs und Home Assistant nur, solange der Dienst an bzw. verbunden ist. Kalender, Kontakte und Erinnerungen brauchen das Systemdatenvolume, Mail die Freigabe von Mail für das Konto. Jede Änderung steht im Aktivitätsprotokoll mit der Herkunft „per KI-Agent“.

| Bereich | Was der Agent kann | Werkzeuge des Modells | Fähigkeit (Recht) | Ab Werk |
|---|---|---|---|---|
| Kalender | Kalender, Termine und freie Zeiten finden | `calendar_list`, `calendar_search`, `calendar_free` | `calendar.search` | Auto |
| | Termin anlegen | `calendar_create` (wird zu `calendar.create`) | `calendar.create` | Nachfragen, eine Karte |
| | Termin ändern (Reihe: dieser, folgende, alle) | `calendar_update` | `calendar.update` | Nachfragen; ganze Reihe immer Karte |
| | Termin löschen | `calendar_delete` | `calendar.delete` | sensibel |
| Kontakte | suchen, Dubletten | `contacts_search`, `contacts_duplicates` | `contacts.search` | Auto |
| | anlegen (Name, E-Mail, Telefon, Notiz) | `contacts_create` (wird zu `contacts.create`) | `contacts.create` | Nachfragen |
| | ändern / löschen | `contacts_update` / `contacts_delete` | `contacts.update` / `contacts.delete` | Nachfragen / sensibel |
| Erinnerungen | ansehen | `tasks_list` | `reminders.search` | Auto |
| | anlegen | `tasks_create` (wird zu `reminders.create`) | `reminders.create` | Nachfragen |
| | ändern, abhaken / löschen | `tasks_update`, `tasks_complete` / `tasks_delete` | `reminders.update` / `reminders.delete` | Nachfragen / sensibel |
| E-Mail | Postfächer, Ordner, suchen, lesen | `mail_folders`, `mail_list`, `mail_search`, `mail_read` | `mail.search` | Auto |
| | Entwurf speichern / neue Mail senden | `mail_draft` / `mail_send` | `mail.draft` / `mail.new` | Nachfragen / sensibel |
| | verschieben, in den Papierkorb | `mail_move`, `mail_delete` | `mail.organize` | sensibel |
| Internet | suchen, Seite lesen (Wetter, Nachrichten …) | `web_search`, `web_read` | `web.search`, `web.read` | Auto, nach privaten Daten Karte |
| Handbuch | im Handbuch suchen und lesen | `docs_search`, `docs_read` | `docs.read` | Auto |
| Zustand des NAS | Name, Version, Last, Temperaturen, Meldungen, Netzwerk, Hardware, Protokoll, USV | `system_status`, `notifications`, `network_status`, `hardware_status`, `logs_search`, `ups_status`, `nas_info` | `nas.system.read` | Auto |
| Updates | Stand ansehen / suchen, installieren, neu starten, ausschalten | `update_status` / `update_action`, `power_action` | `nas.updates.read` / `nas.updates.change` | Auto / sensibel |
| Speicher | Volumes, Platten, Tests / Prüfung starten, Lesetest einer freien Platte | `storage_overview`, `disk_tests` / `volume_action`, `disk_test` | `nas.storage.read` / `nas.storage.change` | Auto / sensibel |
| Freigaben | ansehen / anlegen | `shares_list` / `share_create` | `nas.shares.read` / `nas.shares.change` | Auto / sensibel |
| Dateien | auflisten, lesen, suchen (mit den Freigaberechten des Kontos) | `files_list`, `file_read`, `document_read`, `files_search`, `file_jobs`, `my_shares` | `nas.files.read` | Auto |
| | Ordner anlegen, umbenennen, in den Papierkorb, schreiben, Word ändern, verschieben, kopieren | `folder_create`, `file_rename`, `file_delete`, `file_write`, `document_edit`, `files_move`, `file_copy` | `nas.files.change` | sensibel |
| Apps und Container | ansehen, Protokoll / starten, stoppen, neu starten, aktualisieren, entfernen ohne Daten | `docker_list`, `container_logs`, `docker_auto_updates` / `container_action`, `app_action`, `apps_update_all`, `docker_check_updates`, `docker_auto_update` | `nas.docker.read` / `nas.docker.change` | Auto / sensibel |
| VMs und LXC | ansehen / starten, herunterfahren, neu starten, entfernen ohne Platten | `vm_list`, `lxc_list` / `vm_action`, `lxc_action` | `nas.vms.read` / `nas.vms.change` | Auto / sensibel |
| Sicherungen | Stand, Stände, Dateien / starten, prüfen, wiederherstellen, Zeitplan, Stick sichern | `backup_status`, `backup_snapshots`, `backup_files` / `backup_action`, `backup_check`, `backup_restore_files`, `backup_schedule`, `stick_backup` | `nas.backups.read` / `nas.backups.change` | Auto / sensibel |
| Netzwerk | Diagnose, Firewall ansehen | `network_diagnostics`, `firewall_status` | `nas.network.read` | Auto |
| Konten, Plugins | ansehen | `accounts_list`, `plugins_list` | `nas.accounts.read`, `nas.plugins.read` | Auto |
| Home Assistant | Geräte, Zustand, Verlauf, Fähigkeiten / schalten, zurücknehmen | `ha_entities`, `ha_state`, `ha_history`, `ha_capabilities`, `ha_diagnostics` / `ha_call`, `ha_undo` | `nas.home.read` / `nas.home.change` | Auto / Nachfragen; nur Geräte, die unter Einstellungen › Home Assistant für MCP freigegeben sind |
| Wie bisher, mit gewählter Quelle | Office, Mail zusammenfassen/antworten/Termin erkennen/nachfassen/beobachten, Antwort senden, Termin ansehen/einladen/absagen, freie Zeiten im gewählten Kalender, Dateien suchen/lesen, PDF lesen, Sicherungsstatus, OpenAI, Sprache | – (über „Quellen“ und das Werkzeugmenü im Eingabefeld oder aus Mail, Kalender, Kontakten, Dateien) | `office.*`, `mail.*`, `calendar.read/free/invite/cancelInvite`, `files.*`, `attachment.read`, `backup.status`, `chat.cloud`, `speech.*` | unverändert |

**Bleibt unmöglich, und warum:**

- **Nie über den Agenten** (wie bei MCP, `docs/rules/API.md`): Geheimnisse, Passwörter, 2FA und Passkeys, Tokenverwaltung, Shells und Konsolen, Netzwerk- und Firewall-Bestätigung, die Einstellungen von Agent und MCP. Diese Werkzeuge gibt es im Katalog nicht; Routen mit Websitzungspflicht lehnen In-Process-Aufrufe ab.
- **Nicht angeboten, auch nicht mit Karte** (`personalExcluded`): Volume anlegen (löscht Platten), Freigabe löschen, Konten und Rollen, Firewallregeln, Plugins installieren, umschalten, aktualisieren, entfernen (volle Systemrechte). Diese Seiten zeigen Warnungen, die eine Karte nicht ersetzt; dafür ist TitanOS selbst da.
- **Abgelehnt, Stufe `destroy`:** endgültig löschen (auch Dateien in einer Freigabe ohne Papierkorb), App samt Daten oder VM samt Platten entfernen, ein Volume löschen, eine Platte überschreiben, ein Community-Plugin aktualisieren.
- **Mit `chat.cloud`** (OpenAI) gibt es keine Werkzeuge: Ergebnisse aus dem NAS gehen nie an einen externen Anbieter.
- **Noch nicht angebunden** (eigene Werkzeuge des alten Agenten außerhalb des Katalogs): geplante Aufträge und Erinnerungsmeldungen (`schedule_*`; der persönliche Agent hat Rezepte), Gedächtnis selbst schreiben, Code-Sandbox, Bilder ansehen, Fotos (Immich), NVR-Ereignisse, Aktivitätsprotokoll, Monitoring-Verlauf und Kapazitätsprognose, Ablageorte, Clusterknoten, Verbindungen zu fremden MCP-Servern. Die Routen der öffentlichen API mit `Tool` bekommt der Agent nicht; der Katalog hat für sie dieselben Aktionen.

## Fragen, Fehler und Chats (seit 1.38)

Eine Frage an das lokale Modell (`chat.ask`) läuft ohne Freigabe: Obergrenze und persönliche Voreinstellung sind ab Werk `auto` (Entscheidung des Inhabers vom 28.11.2026). Ein Administrator kann sie weiter auf `ask` oder `never` begrenzen, ein Konto selbst auf `ask` stellen. Werkzeuge mit Wirkung nach außen behalten ihre Freigaben.

Kann das lokale Modell nicht antworten, trägt der Auftrag den Grund statt `tool_failed`: `model_offline` (Ollama auf dem NAS antwortet nicht), `model_missing` (kein passendes Modell), `model_timeout` (keine Antwort in zwei Minuten), `model_empty` (keine verwendbare Antwort) oder `model_failed` (Ollama hat abgebrochen). Die Oberfläche nennt jeweils den nächsten Schritt.

TitanOS ruft das lokale Modell mit einem Fenster von höchstens 16 384 Token (oder dem kleineren Fenster des Modells), `keep_alive` 30 Minuten und ausgeschaltetem Denken auf; ein Modell, das sich nicht ausschalten lässt, denkt auf der Stufe `low`. Die Werte liest titand einmal je Stunde und Modell über `/api/show`.

Antworten sind Markdown und werden mit markdown-it angezeigt (Überschriften, Listen, Zitate, Tabellen, Code, Aufgabenlisten). HTML in einer Antwort bleibt Text; Links führen nur zu `http(s)`, `mailto:` und Seiten von TitanOS. Ein neuer Chat heißt nach den Wörtern seiner ersten Frage, die in 80 Zeichen passen, nie mitten im Wort geteilt. `PUT /chats/{id}` mit `title` benennt ihn um (eine Zeile, höchstens 120 Zeichen), `DELETE /chats/{id}` löscht ihn mit seinen Aufträgen. Solange ein Auftrag des Chats gerade nach außen schreibt (`executing`), antwortet das Löschen mit 409. Der Vermerk einer bereits ausgeführten Wirkung bleibt, damit ein gelöschter Auftrag nie wiederholt wird.

## Oberfläche (seit 1.40, §125)

Gewählt vom Inhaber am 28.11.2026 aus der Vorführung „Agent in Bewegung“ (A1, A4, A5, A6, B1–B6, C1 ohne Leuchten um den Bildschirm, D1–D5). Bausteine: `Trail.svelte` (Schweif und Zustände des Eingabefelds, Linie genau auf der Mitte des 1-px-Rands, ein Umlauf beim Arbeiten 3,2 s), `Figure.svelte` (die drei Punkte als Figur: idle, listen, think, work, done – bei done gehen die Punkte an die Ecken eines Hakens und eine Linie verbindet sie), `Start.svelte` (Startseite), `personal-140.css`. Am Handy folgt die Seite dem `visualViewport` (Klasse `pa-locked`, bei offener Tastatur `pa-keyboard`); Chats, Aufträge und Einstellungen stehen im Blatt hinter ☰. B6 (Gedanken laufen mit) und echtes Wort für Wort beim Entstehen brauchen Streaming und folgen später; bis dahin erscheint eine fertige Antwort, die im Blick entstand, Wort für Wort. Mit „Bewegung reduzieren“ oder „Bewegung: aus“ steht alles still.

## Mitteilungen (seit 1.39)

Inhaber 28.11.2026: „wenn ein Chatfenster im Agent geöffnet ist, dass ich nicht trotzdem noch eine Benachrichtigung bekomme … aber nur wenn halt auch auf dem Desktop kein Fenster … geöffnet ist.“

- Jedes Fenster des Agenten, das man sehen kann (sichtbarer Tab, nicht minimiertes Fenster des Arbeitsplatzes, App im Vordergrund), meldet alle 15 Sekunden und sofort bei jeder Änderung `POST /api/v1/personal-agent/presence {window, visible}` (`presence.ts`). Beim Schließen meldet es „nicht mehr“ (`keepalive`).
- Solange irgendein Fenster des Kontos das gemeldet hat (45 Sekunden, nur im RAM, höchstens 32 Fenster je Konto), schickt `personalNotice` keinen Push an irgendein Gerät des Kontos – auch nicht ans iPhone, wenn am Desktop ein Agent-Fenster offen ist. Die Glocke bleibt.
- Die Mitteilungen gehen an die Agent-App auf dem Home-Bildschirm (Tag `personal-agent-…`, `webpush.AppOf`); ohne sie an die TitanOS-Geräte.
- Einstellungen › Mitteilungen enthält „Mitteilungen auf diesem Gerät“ (`PushDevices`): auf dem iPhone muss man das in der Agent-App auf dem Home-Bildschirm einmal antippen.
- Tests: `TestPersonalPresence*`, `TestAppOfPersonalAgent`, `personal-agent-presence.test.ts`. Nicht auf einem echten iPhone geprüft.

## Lokales Chatmodell einrichten

Im Chat führt „Modellverbindung“ direkt zur persönlichen Auswahl. „Lokale Modelle suchen“ zeigt die auf dem NAS verfügbaren Chatmodelle. Nach dem Speichern steht das gewählte Modell dem Konto zur Verfügung. Bei leerem Feld verwendet der Agent das erste geeignete Modell. Ist ein ausdrücklich gewähltes Modell inzwischen verschwunden, kann das Konto ein anderes auswählen.

Die Anzeige prüft an `127.0.0.1:11434` Inventar und lokale Modellmetadaten. Cloud-Aliasse und als reine Embedding-Modelle ausgewiesene Einträge stehen für den lokalen Chat nicht zur Verfügung. Die Prüfung sendet weder Chattext noch eine Testnachricht. Die Auftragsausführung prüft die Modellgewichte erneut. Der Beispielauftrag „2 + 3“ funktioniert auch bei ausgeschaltetem Ollama.

## Antworten lokal vorlesen

`POST /api/v1/personal-agent/jobs/{id}/speech` liest die fertige Antwort eines einzelnen eigenen `chat.ask`-Auftrags. Der Browser sendet einen leeren Anfragekörper. Bei der persönlichen Stufe `ask` gehört zur einzelnen Wiedergabe der Header `X-TitanOS-Play-Reply: yes`. Das eigene Recht `speech.speak` ist bei der Auslieferung gesperrt. Die Sprachausgabe benötigt einen laufenden lokalen Piper-Dienst. Die Antwort enthält eine WAV-Datei mit `Cache-Control: no-store`.

TitanOS prüft den Zugriff auf den konkreten Chattext vor der Synthese und vor der Ausgabe. Das Beenden des Dialogs bricht die HTTP-Anfrage ab und schließt die Verbindung zu Piper. Ein Rechteentzug während der Synthese verwirft die Ausgabe, auch wenn die Berechtigung unmittelbar danach erneut erteilt wird.

Über das Mikrofon im Chat wählt das Konto zwischen Diktat und Sprechmodus. Diktat übernimmt den erkannten Text in das Eingabefeld. Im Sprechmodus startet das Konto die Aufnahme ausdrücklich. Nach einer Sprechpause wird ein Beitrag des aktuellen lokalen Chats angelegt. Die Sprachkugel zeigt Mikrofonpegel und Wiedergabe, der Text benennt den aktuellen Zustand. Eine Antwort wird erst gesprochen, wenn der Auftrag abgeschlossen und die lokale Audiowiedergabe erlaubt ist. Bei „Nachfragen“ erscheint die passende Freigabetaste. „Beenden und zum Chat“, das Schließen des Blatts und das Verlassen der Seite geben das Mikrofon frei und beenden die Wiedergabe. Bereits angelegte Beiträge sind im Chat und unter Aufträge zu finden.

Für eine Aufnahme benötigt der Browser einen sicheren Ursprung, Mikrofonzugriff und eine Audioeingabe. Für den Sprechmodus müssen lokale Erkennung, Chat und lokale Ausgabe für das Konto verfügbar sein. Eine fehlende Einrichtung zeigt das Blatt mit Verweis auf die persönlichen Rechte und für die Verwaltung auf die Sprachdienste.

## Persönliche Rezepte und Beobachtung

Ein Skill enthält höchstens acht vorab gewählte Werkzeuge. Jeder Schritt sieht nur die für dieses Werkzeug gewählten Quellentypen. Er kann bis zu 8192 Zeichen Text aus dem letzten abgeschlossenen Schritt erhalten. Vor einer Weitergabe kontrolliert der Broker erneut das Zugriffsrecht auf die vorherigen Quellen. `manual` startet auf Wunsch, `schedule` einmalig zum angegebenen Zeitpunkt, `mail` bei neuen Nachrichten des ausgewählten Absenders im gewählten Posteingang. Automatische Mailbeobachtung benötigt ausdrücklich das Recht `mail.watch=auto`.

Beim Aktivieren einer Mailregel beginnt die Suche bei der aktuell folgenden IMAP-UID. Cursor und neu angelegte Aufträge werden zusammen gespeichert. Ein Wechsel der UIDVALIDITY beginnt eine neue Beobachtungsperiode. Ein neuer Verbindungsversuch nach einem temporären Postfachfehler erscheint als `retry`. Nach Rechteentzug zeigt das Rezept `revoked`; für eine erneute Beobachtung legt der Nutzer die Regel neu an. Bei einer erwarteten Antwort unterdrückt die Bedingung nur die Fertigmeldung. Freigaben und Fehler haben eigene Benachrichtigungseinstellungen.

## Mehrere Dateien vergleichen oder zusammenführen

Für `office.compare` werden zwei bis acht freigegebene Angebote und genau ein beschreibbarer Zielordner ausgewählt. Das Werkzeug liest Text, DOCX, XLSX und ausdrücklich gewählte PDF-Seiten. Es übernimmt beschriftete Angaben zu Anbieter, Gesamtpreis, Lieferzeit, Gültigkeit und Zahlungsbedingungen mit ihrer ursprünglichen Währung und Preisbezeichnung. Fehlende Angaben erscheinen als „Nicht ausgewiesen“. Die bearbeitbare XLSX enthält echte Hyperlinks in Spalte A. Sie führen über die Adresse der lokalen TitanOS-Websitzung zur normalen Dateien-Downloadroute. Wer die Tabelle erhält, braucht für die Originale eine eigene berechtigte NAS-Sitzung.

`office.pdf-merge` nimmt zwei bis acht ausgewählte PDF-Dateien und bis zu zwanzig ausdrücklich aufgelistete Seiten. Die Reihenfolge der Liste bestimmt die Reihenfolge im Ergebnis. Die Vorschau enthält Quelldatei und Originalseitennummer für jede Seite. Die Ausgabe übernimmt die gewählten PDF-Seiten einschließlich ihrer grafischen Inhalte.

Beide Werkzeuge begrenzen die Quelldateien zusammen auf 32 MiB und erzeugen eine neue Datei im gewählten Zielordner. Änderungen an einer Quelle verlangen eine frische Vorschau und Freigabe. Vor der Veröffentlichung prüft der Broker die Dateirechte und Inhalte erneut. Anschließend öffnet er die geschriebene Datei über denselben nativen Zugriff und prüft ihre Prüfsumme.

## Nachweis im Test

`personal_145_test.go` prüft die Fähigkeiten von 1.45 mit einem nachgestellten Modell, einer nachgestellten Suche und Seite und dem echten Kalenderspeicher, Broker, Rechten und Freigaben: Termin aus dem Chat erst nach der Freigabe und dann wirklich im Kalender (nicht durch ein anderes Konto), Rechte bestimmen die angebotenen Werkzeuge, Internet nach privaten Daten nur mit Karte, Wetter aus Suche und Seite, Ändern und Löschen mit Karte und ohne Schreiben bei geändertem Termin, Zustand des NAS und Ordner anlegen über den Katalog, Mail suchen und senden, eine Entscheidung für jedes Werkzeug des Katalogs, die Adresse des eigenen SearXNG.

Die Integrationstests in `backend/internal/api/personal_engine_test.go` und `personal_privacy_test.go` verwenden temporäre Daten, getrennte NAS-Testsitzungen, einen privaten Unix-Socket und ein lokales IMAP-Testpostfach. Sie prüfen unter anderem Wiederaufnahme, geänderte Vorschauen, doppelte Einreichungen, Rechteentzug zwischen zwei Schritten und die Sichtbarkeit von Anhängen und Suchergebnissen.

`scripts/smoke-storage.py` prüft im gebauten Wegwerf-Gast die tatsächliche Worker-UID und den Capability-Satz aus `/proc`, startet den Dienst neu und wartet auf ein persistentes Ergebnis. Im bestätigten A/B-Update prüft `scripts/smoke-system-update.py` die deaktivierten Altrouten und vergleicht die archivierte alte Agent-Konfiguration byteweise.

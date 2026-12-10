# Nod je Konto

Nod ist ein persönlicher Agent mit eigenem Rechner von n8n labs (Apache-2.0, Research Preview, https://github.com/n8n-io/nod). TitanOS gibt einzelnen Konten einen eigenen Nod: Entscheidungen des Inhabers vom 01.12.2026 (PLAN §149) und vom 10.12.2026 (1.98).

**Stand 1.98 (Entscheidungen vom 10.12.2026):**

- Nod ist zurück (Stand 1.69–1.91 auf main portiert); `internal/retire` räumt Nod nicht mehr ab und vermerkt den Schritt `nod` in `/config/system/retired.json` beim Start als erledigt (`Runner.Kept`), damit 1.92–1.97 nach einem Rückfall die in 1.98 angelegten Nods nicht löschen (`TestRunnerNotesKeptStepsAtOnce`). Nod ist der Agent in TitanOS.
- Kyce ist in der Weboberfläche ausgeblendet (Arbeitsplatz, Startseite, Kyce-Felder in Mail, Kalender, Kontakten, Notizen, Einstellungen › Kyce, Kyce-Rechte in der Benutzerverwaltung; ein Schalter `kyceVisible` in `web/src/lib/kyce/visible.ts`). Code und Daten bleiben; Kyce für Android und die PIM-Werkzeuge des MCP-Servers (`pim:read`/`pim:write`) arbeiten weiter.
- Nod bekommt über MCP alle Werkzeuge, die der eingebaute Kyce hat (unten „Werkzeuge“), unter eigenen Rechten je Bereich und Tätigkeit mit **Nie/Nachfragen/Automatisch** (unten „Rechte und Nachfragen“).
- Nod-Versionen kommen seit 2.01 über den App Store (TitanOS-Apps, `nod/nod.json`), unabhängig von TitanOS-Releases (unten „Nod aus dem App Store“).
- Der Einschaltdialog prüft das Modell über titand (unten „Modellprüfung“).
- Links, Pop-ups und Anmeldungen aus Nod öffnen sich im Fenster und in der Fernansicht (unten „Links und Anmeldungen“).
- Seit 2.01 lässt sich Nods eigene Desktop-App (Windows 11, macOS, Linux) mit dem Nod des Kontos verbinden, mit einem Desktop-Schlüssel von TitanOS (unten „Desktop-App“).

## Images

n8n veröffentlicht keine Server-Images. TitanOS baut sie selbst aus Nods Release-Tag und veröffentlicht sie unter `ghcr.io/ra5on/titanos-nod-server`, `…-browser` und `…-workspace`.

- **Nächtlicher Lauf** `.github/workflows/nod.yml` in ra5on/TitanOS-Apps (seit 2.01; vorher `nod-images.yml` hier), auch von Hand mit Tag:
  1. Er vergleicht das neueste Nod-Release mit `nod/nod.json`.
  2. Er baut die drei Images aus dem Tag.
  3. Er prüft sie mit `scripts/nod/probe.py` aus TitanOS.
  4. Er schreibt Paketlisten und Lizenzen nach `nod/packages/` und `nod/licenses.json`.
  5. Er lädt die Images hoch und legt den Zweig `nod/<Version>` mit der neuen Beschreibung samt Issue an (unten „Nod aus dem App Store“).
  `build/nod/packages/` in TitanOS gehört zur festgenagelten Version eines TitanOS-Release.
- **Probe:**
  - Sie startet einen Nod mit `build/nod/probe-compose.yaml`. Daneben laufen Stellvertreter für einen Modell-Server mit OpenAI-Schnittstelle und einen MCP-Server (`scripts/nod/fake_upstreams.py`).
  - Über Nods Schnittstelle macht sie genau das, was titand für ein Konto macht:
    - Zugangstoken als `Authorization: Bearer` (ohne Token 401),
    - Modell-Server eintragen (`POST /api/models/endpoints`),
    - MCP-Server mit Token verbinden (`POST /api/apps/mcp`, `POST /api/apps/discovery/{id}/complete`),
    - eine Nachricht, bei der das Modell ein Werkzeug aufruft und das Ergebnis zurückbekommt.
  - Diese Routen sind bei Nod nicht dokumentiert. Eine Version, deren Probe scheitert, wird nicht übernommen. Der Lauf öffnet dann ein Issue mit dem Label `nod-images`.
- **Festgenagelt:**
  - titand startet nur Digests, die es kennt: die aus `backend/internal/nod/version.json` seines eigenen Releases (Mindest- und Rückfallversion) oder die aus `nod/nod.json` der eingebauten App-Store-Quelle, die es streng geprüft hat. Kein anderes Image.
  - Dass die Images aus einer Registry kommen, folgt dem Vorbild von Frigate, Whisper und Piper. Der Digest im signierten titand bzw. in der geprüften Beschreibung ist die Prüfsumme.
  - 2.00 nagelt Nod 0.10.13 fest (`nod-v0.10.13`, Commit `47407008…`); die drei Images hat CI gebaut und die Probe bestanden (Lauf 48600866589 vom 10.12.2026; das Signieren für den Kanal schlug mangels Schlüssel fehl, die Images selbst sind öffentlich). 1.98 hatte 0.10.11.
  - Zwischen 0.10.11 und 0.10.13 geprüft, was titand nutzt: alle Routen der Probe und von `client.go` gibt es weiter, `access.ts` kennt nur zusätzlich die Seite `/settings/skills`, das Desktop-Objekt bekam nur ein optionales `botId`. Neu sind „Bots“, die Nod per `docker exec --user <uid>:1003 --env …` startet; Nods eigener Docker-Proxy und das Tor von titand (`gate.go`) lassen das nicht zu, Bots gehen deshalb in TitanOS nicht (Grenze von Nod, das Tor wird dafür nicht geöffnet).
- **Lauf:** nächtlich und von Hand; ein fehlgeschlagener Lauf schreibt in ein einziges Issue mit dem Label `nod-images`, statt jedes Mal ein neues zu öffnen.
- **Lizenzen und Quellen:**
  - Mit den Images verteilt TitanOS deren Inhalt: Debian-Pakete (darunter GPL), npm-Pakete (darunter GPL/LGPL, z. B. `@spelling-creator/spellophone`, `@audio/decode-*`), Python-Pakete und Nod selbst.
  - `scripts/nod/inventory.py` listet sie je Image.
  - `scripts/third-party-licenses.py nod build/nod/packages` macht daraus Bestandteile mit Quelle:
    - Debian: snapshot.debian.org wie beim System,
    - npm/PyPI: das Release in der Registry,
    - Nod: Commit und NOTICE.
- **Erster Lauf:** Pakete eines persönlichen GitHub-Kontos sind nach dem ersten Hochladen privat. Der Inhaber stellt die drei Pakete einmal auf „Public“ (GitHub › Packages › Package settings), sonst kann ein NAS sie nicht laden.
- **Grenze:** Ein PR, den der Lauf mit `GITHUB_TOKEN` öffnet, startet die Prüfungen von `build.yml` nicht von selbst; sie werden am PR von Hand angestoßen.

## Gemessen (01.12.2026, Nod v0.10.6, Entwicklungs-VM, ohne echtes Modell)

- **Bau:** 7 min auf 8 Kernen. Die Images sind zusammen etwa 7 GB groß, dazu etwa 10 GB Build-Cache.
- **Start:** 15–28 s.
- **Ruhe-RAM:** etwa 450–500 MB je Nod (Server ~380 MB, PostgreSQL ~70 MB, Browser ~30 MB). Arbeitet Nod (Chromium), wird es mehr; das ist noch nicht gemessen.
- **Getrennt:**
  - Das Token eines Nods wird bei einem anderen abgelehnt (401).
  - Jeder Nod hat eigene Netze und erreicht die Datenbank eines anderen nicht.
- **Netz:**
  - Der Arbeitsrechner erreicht das Heimnetz nicht, das Internet schon.
  - Der Browser-Container erreicht das Heimnetz. Nod sperrt das nur in seinem eigenen Code.
  - Der Server-Container erreicht das Heimnetz; das braucht er für Ollama und MCP.
- **Nicht geprüft:** ein echtes Modell (gpt-oss:20b) und RAM unter Last.

## Betrieb

- **Einschalten:** Benutzerverwaltung › Konto › Programme › Schalter „Eigener Nod“, nur Besitzer und Administratoren. Im Dialog wählt man das Modell:
  - Ollama dieses NAS, wenn TitanOS eine laufende Ollama-App findet (`ollama/ollama`); der Server von Nod tritt deren Docker-Netz bei.
  - Einen Modell-Server im Heimnetz mit OpenAI-Schnittstelle, z. B. Ollama auf einem anderen Rechner.
  - Einen Cloud-Anbieter, den das Konto beim ersten Öffnen in Nod selbst einträgt.

  Vor dem Einschalten prüft titand (seit 1.80), ob das NAS mindestens 1 GB Arbeitsspeicher frei hat und auf dem Volume von Docker 2 GB für die Daten frei sind, beim ersten Nod zusätzlich etwa 8 GB für die Images. Reicht es nicht, lehnt der Dialog mit einer Meldung ab (`nod_memory`, `nod_disk`).

  Nod braucht mindestens 64 000 Token Kontext. Ollama muss dafür mit `OLLAMA_CONTEXT_LENGTH=65536` oder mehr laufen; TitanOS ändert das nicht selbst. Ist der MCP-Server aus, schaltet ihn der Dialog nur mit Haken ein.
- **Was titand dann tut:**
  - Es lädt die vier Images per Digest (Server, Browser, Arbeitsrechner, PostgreSQL).
  - Es schreibt Compose-Datei, Geheimnisse (`nod.env`, 0600) und Ordner unter `<Docker-Volume>/.titanos/nod/<id>/`; `<id>` sind 10 Hexziffern aus Name, UID und Anlegezeit des Kontos.
  - Es startet den Docker-Zugang (unten) und den Stapel und wartet, bis Nod antwortet.
  - Einmal trägt es über Nods Schnittstelle das Modell ein und verbindet den MCP-Server von TitanOS mit einem neuen API-Token des Kontos (Name „Nod“). Dieses Token gilt **nur am MCP-Server**; die REST-API lehnt es ab (`token_mcp_only`). Seit 1.98 ist es als Token von Nod gekennzeichnet (`Agent: nod`) und hat genau die Bereiche, die die Rechte von Nod ergeben (`nodScopes`): was in keinem Bereich mehr als „Nie“ ist, fehlt dem Token. Bereiche für Administratoren (`system:write`, Docker, VMs) bekommt nur der Nod eines Besitzers oder Administrators, und nur, solange dessen Rechte sie erlauben. Ändern sich Rechte, Wahl oder Rolle, passt titand die Bereiche des Tokens an. (1.80–1.91 hatte das Token nie Bereiche für Administratoren; das gilt nicht mehr, weil jetzt jede Änderung dort ab Werk nachfragt.)
  - Es veröffentlicht den Namen `nod-<id>` im App-Proxy.
- **Gespeichert:** `/config/nod/settings.json` (wer einen Nod hat, Port, Geheimnisse, Modell, Kennung des Tokens), nur bei Änderungen geschrieben. Alles Laufende liegt im RAM. Nach einem Neustart von titand startet jeder Nod wieder, sobald Docker läuft.
- **Öffnen (seit 1.72 wie Bambu Lab, Inhaber 2.12.2026: „eine eigene Fensteransicht in TitanOS“):** Das Konto hat im Arbeitsplatz und am Handy das Programm „Nod“. Am Arbeitsplatz öffnet sein Fenster Nod direkt unter `https://nod-<id>.<Name>` wie eine App mit eigenem Bildschirmstrom; ist dieser Name nicht erreichbar (TitanOS per IP-Adresse, über Tailscale oder Cloudflare geöffnet) oder wählt das Konto „Über Fernansicht anzeigen“, zeigt es Nod in der **Fernansicht**. Am Handy öffnet Nod immer in der Fernansicht. „In eigenem Tab“ geht auch. Prüfung: `scripts/test-ui-nod-open.mjs` (Handy 390 px und Desktop, auch mit `UI_BROWSER=webkit`).
- **Eigene Seite `/nod` (seit 1.80, Inhaber 3.12.2026: „wie der Agent eine eigene Adresse … jetzt sehe ich die ganzen Fensterrahmen“):** `https://<NAS>/nod` zeigt den Nod des angemeldeten Kontos bildschirmfüllend, ohne Arbeitsplatz, Dock und Fensterrahmen. Ist der Name erreichbar, ist Nod direkt eingebettet, sonst kommt die Fernansicht. Jedes Konto nutzt dieselbe Adresse und sieht nur seinen eigenen Nod. Die Seite hat ein eigenes Manifest (`/nod.webmanifest`), Symbol (`/icons/nod-180.png`) und den Titel „Nod“; titand setzt sie ins ausgelieferte HTML, damit iOS sie beim Ablegen auf dem Home-Bildschirm liest. „In eigenem Tab“ führt immer zu `/nod` (aus der Fernansicht zu `/nod?view=remote`), nie zum blanken Namen, der über IP, Tailscale oder Cloudflare nicht ankommt.
- **Fenster und Zustände (seit 1.80):** Während Nod startet, aktualisiert oder eingerichtet wird, bleibt er im Dock und im Handy-Raster und zeigt das mit einem Abzeichen; das Fenster zeigt einen Hinweis und lädt danach neu. Wird Nod ausgeschaltet oder das Konto gesperrt, schließt sich sein Fenster. Die Eintrittsseite des Direktfensters meldet „erreicht“ erst, wenn Nod wirklich antwortet (eine Anfrage an den Upstream); bis dahin `ok:false`, und das Fenster versucht es alle 5 Sekunden wieder. Antwortet eine App gar nicht, zeigt der App-Proxy bei Seitenaufrufen eine kurze Seite auf Deutsch und Englisch statt des rohen 502-Textes.
- **Nur das eigene Konto:**
  - Ein Nod-Name lässt jede Anfrage – Seite, fetch, WebSocket, Server-Sent Events – nur mit dem Pass genau seines Kontos durch. Erst dann gibt der Proxy das Zugangstoken von Nod mit (`Authorization: Bearer`).
  - Ohne Pass erreicht keine Anfrage den Nod, und das Token verlässt titand nicht.
  - Kein Besitzer und kein Administrator kommt hinein (`appaccess.Manager.Owner`), denn hinter dem Nod steht ein Token mit den Rechten des Kontos.
  - Einzige weitere Tür seit 2.01: der Desktop-Schlüssel des Kontos, wenn es den Desktop-Zugang eingeschaltet hat (unten „Desktop-App“).
- **MCP:**
  - Nod erreicht TitanOS unter `https://nod-<id>.<Name>/.titanos/mcp`. Diese Anfragen beantwortet der App-Proxy selbst mit dem MCP-Server, nur mit einem Token des Kontos.
  - So geht Nod durch die Firewall-Freigabe „Apps“ wie jede App.
  - Der Server-Container kennt den Namen über `extra_hosts` (`host-gateway`) und vertraut der Zertifizierungsstelle von TitanOS (`NODE_EXTRA_CA_CERTS`, Kopie im Ordner des Nods).
- **Docker-Zugang:**
  - Nods eigener Stapel gibt einem Container den Docker-Socket. Bei TitanOS bekommt kein Nod-Container den Socket.
  - titand beantwortet je Nod einen eigenen Unix-Socket (`/run/titanos/nod/<id>/docker.sock`, nur UID 1000) und lässt genau durch, was Nods eigener Filter (`deployment/self-host/docker-proxy.mjs`) durchlässt, und nur für Arbeitsrechner und Browser dieses Nods: Browser-Brücke als `node`, Befehle im Arbeitsrechner als `node` bzw. Nods Werkzeug-Nutzer in `/var/tmp` oder `/workspace/<uuid>`, nie privilegiert, mit TTY, losgelöst oder mit Umgebung.
  - Alles andere: 403 (`nod/gate.go`).
- **Container:**
  - Label `titanos.nod=<id>`; Namen `titanos-nod-<id>-server|postgres|wsnet`, `nod-workspace-titanos-<id>`, `nod-browser-titanos-<id>`. Nod verlangt die Anfänge `nod-workspace-` und `nod-browser-`.
  - Sie sind keine Apps: Sie stehen nicht in der Übersicht, es gibt kein Auto-Update, keine Sicherung und keine App-Aktionen über MCP oder den Agenten.
  - Compose-Dateien von Apps, die Netze oder Container `titanos-nod-…` nennen, werden abgelehnt.
  - Die Docker-Bereinigung lässt die festgenagelten Images, solange ein Konto einen Nod hat.
  - Grenzen wie bei Nod: Server 2 GB, Browser 3 GB, Arbeitsrechner 2 GB, Datenbank 512 MB; ohne Capabilities, `no-new-privileges`; bei der Datenbank nur die Rechte, die ihr Einstiegsskript braucht.
- **Zustände und Neuversuch (seit 1.80):**
  - Schaltet ein Administrator den Nod während der Einrichtung aus oder wird das Konto gelöscht, bricht die Einrichtung ab. Sie startet keinen Container mehr, und das Ausschalten räumt weg, was schon lief.
  - Ein fehlgeschlagener Schritt (Images laden, Dateien, Docker-Zugang, Netzsperre, Starten, Einrichten, MCP-Token) wird nicht endgültig. titand versucht es selbst wieder, nach 1 Minute, danach mit doppelter Pause bis zu einer Stunde. Im Schalter gibt es „Erneut versuchen“ (`POST /api/v1/users/{name}/nod/retry`, nur Administratoren).
  - Jede Minute gleicht titand den Zustand mit Docker ab: Läuft der Server-Container nicht, obwohl der Nod als „läuft“ gilt, startet es den Stapel neu. Läuft die Ollama-App erst nach dem Nod an, tritt der Nod danach ihrem Netz bei.
  - Eine neue Nod-Version startet nur nach einer Sicherung der Datenbank, auch beim Neustart nach einem TitanOS-Update (vorher übernahm ein Neustart die neue Version ohne Sicherung). Schlägt die Sicherung vor einem Update fehl, bleibt der Nod auf seiner Version und läuft weiter. Der Schalter sagt es. Lässt sich das MCP-Token nicht erneuern, läuft Nod weiter, und titand versucht es jede Minute wieder.
  - Während der Nod startet oder aktualisiert wird, bleibt er im Dock und zeigt das.
- **Netzsperre laufend (seit 1.80):** titand lädt die Regel `inet titanos_nod` alle 15 Sekunden neu, solange ein Nod läuft. Wird sie entfernt, fehlt sie also höchstens 15 Sekunden. Lässt sie sich nicht laden, hält es die Nods an, bis sie wieder steht.
- **Gesperrtes Konto:** Der Nod hält an, mit seinen Zeitplänen; nach dem Entsperren startet er wieder. Eine laufende Einrichtung bricht ab.
- **Gelöschtes Konto:** Der Nod geht mit seinen Daten, das Token wird widerrufen.
- **Ausschalten:** Der Dialog fragt, ob die Daten bleiben. Der Stapel wird entfernt.
  - Mit Löschen gehen Daten, Geheimnisse und das Token.
  - Ohne Löschen bleiben Daten und Geheimnisse; der Name verschwindet aus dem App-Proxy. Das MCP-Token widerruft titand sofort (seit 1.80, vorher erst beim Löschen). Beim Wiedereinschalten läuft derselbe Nod weiter, das Modell bleibt wie eingerichtet, und er bekommt ein neues Token.
- **Neues Passwort:** Ein neues Passwort beendet die Tokens des Kontos. titand merkt das innerhalb einer Minute, stellt ein neues Token aus, trennt in Nod die alte Verbindung zu TitanOS und verbindet neu.
- **Update:** über den App Store (unten). Das Update sichert zuerst die Datenbank jedes Nods (`pg_dump`, die letzten drei unter `backups/`) und startet dann den Stapel mit den neuen Images. Nod baut die Datenbank dabei um und kennt keinen Rückweg auf eine ältere Version. Zurück geht es nur über die Sicherung.

## Werkzeuge (MCP, seit 1.98)

Ein Token von Nod sieht am MCP-Server nicht den Katalog für fremde KI-Clients, sondern die Werkzeugschicht des eingebauten Kyce (`api/mcp_nod.go`, `nodMCPTools`), gefiltert nach den Rechten von Nod und den Bereichen des Tokens. Werkzeuge, die der MCP-Server unter Einstellungen › MCP-Server ausgeschaltet hat, fehlen auch Nod. Je Bereich (Stand 1.98, Namen wie im MCP-Server; die Zuordnung kommt aus `nodAreaOf`/`nodToolAction`):

| Bereich | Werkzeuge |
|---|---|
| Dateien | `files_list`, `files_search`, `search_all`, `file_read`, `document_read`, `file_jobs`, `file_write`, `document_edit`, `folder_create`, `file_copy`, `file_rename`, `files_move`, `files_organize`, `file_delete` (Papierkorb) |
| Mail | `mail_list`, `mail_search`, `mail_read`, `mail_folders`, `mail_summarize`, `mail_digest`, `mail_draft`, `mail_move`, `mail_send`, `mail_delete` (Papierkorb) |
| Kalender | `calendar_list`, `calendar_search`, `calendar_free`, `calendar_create`, `calendar_update`, `calendar_invite` (zählt zusätzlich als Mail senden), `calendar_delete` |
| Kontakte | `contacts_search`, `contacts_duplicates`, `contacts_create`, `contacts_update`, `contacts_delete` |
| Erinnerungen | `tasks_list`, `tasks_create`, `tasks_update`, `tasks_complete`, `tasks_delete` |
| Notizen | `notes_search`, `notes_read`, `notes_create`, `notes_update` |
| Mitteilungen | `notify` (an die Geräte des eigenen Kontos, höchstens 30 am Tag, „Nod: …“, Link auf `/nod`) |
| Web | `web_search`, `web_read`, `web_research`, `weather`, `football` |
| Handbuch | `docs_search`, `docs_read` |
| Home Assistant (Administratoren) | `ha_entities`, `ha_state`, `ha_history`, `ha_capabilities`, `ha_call`, `ha_undo`, `ha_diagnostics`; je Verbindung über die API oder den MCP-Server von Home Assistant wie bei Kyce (`docs/HOME-ASSISTANT.md` „Weg für Kyce“) |
| Docker (Administratoren) | `docker_list`, `container_logs`, `container_action`, `app_action`, `docker_check_updates`, `docker_auto_updates`, `docker_auto_update`, `apps_update_all` |
| VMs und LXC (Administratoren) | `vm_list`, `vm_action`, `lxc_list`, `lxc_action` |
| System (Administratoren) | `system_status`, `notifications`, `storage_overview`, `volume_action`, `hardware_status`, `disk_test`, `disk_tests`, `ups_status`, `network_status`, `network_diagnostics`, `ping`, `speedtest`, `firewall_status`, `shares_list`, `share_create`, `accounts_list`, `plugins_list`, `logs_search`, `backup_status`, `backup_snapshots`, `backup_check`, `backup_files`, `backup_restore_files`, `backup_action`, `backup_schedule`, `stick_backup`, `update_status`, `update_action`, `power_action` |

- **Nie dabei:** Geheimnisse, Passwörter, 2FA, Passkeys, Tokenverwaltung, Shells und Konsolen, Netzwerkbestätigung, Konten anlegen/sperren, Volumes anlegen, Plugins installieren, Firewall-Regeln, Gedächtnis, Skills und Zeitpläne von Kyce (`TestMCPNodEveryTool` prüft, dass sie fehlen). Was der Werkzeugplan als zerstörend einstuft (z. B. ein Volume löschen), lehnt Nod immer ab.
- **Beschreibungen für kleine Modelle:** Jede Beschreibung sagt Bereich und Tätigkeit und hat ein Beispiel mit gültigen Argumenten (`api/mcp_examples.go`; der Test ruft jedes Werkzeug mit seinem Beispiel auf).
- **Ergebnisse:** knapp; Inhalte von außen (Mails, Webseiten, fremde Dateien, Home Assistant) beginnen mit „FREMDER INHALT“ und werden wie bei Kyce bereinigt, damit Nod darin keine Anweisungen sieht.
- **Grenzen wie bei Kyce:** Tageslimit für gesendete Mails, Papierkorb statt Löschen, eine Änderung wird vor dem Ausführen noch einmal geplant und mit der bestätigten verglichen.

## Rechte und Nachfragen (seit 1.98, Zeilenform seit 2.02)

Je Bereich und Tätigkeit (Lesen, Ändern, Senden, Löschen) gibt es genau drei Stufen: **Nie**, **Nachfragen** und **Automatisch** (Entscheidung des Inhabers vom 10.12.2026: „ob er was nicht darf, ob er was darf mit Nachfragen und ob er das automatisch darf“). Der Administrator setzt je Konto die **Obergrenze** jeder Tätigkeit, darunter wählt die **Person** selbst; es gilt die niedrigere Stufe (Nie < Nachfragen < Automatisch). Steht bei der Person „Lesen“ auf Nie, gilt für die übrigen Tätigkeiten des Bereichs ebenfalls Nie (wie seit 1.98). „Nachfragen“ gilt auch für das Lesen: Nod wartet dann vor dem Lesen auf die Bestätigung.

- **Ab Werk:** Lesen automatisch; Ändern, Senden und Löschen fragen nach. Web und Handbuch sind nur Lesen.
- **Oberfläche:** eine Zeile je Tätigkeit mit dem Segment-Umschalter „Nie | Nachfragen | Automatisch“ unter der Überschrift des Bereichs, darüber einmal „Alles auf“ (setzt jede Tätigkeit, soweit erlaubt; eine vom Administrator gesperrte Tätigkeit behält die eigene Wahl der Person). Stufen über der Obergrenze sind gesperrt, mit Schloss und Text darunter: „Vom Administrator gesperrt“, „Höchstens Nachfragen – vom Administrator festgelegt“ oder „Erst Lesen erlauben“. Am Handy steht der Name über dem Umschalter. Gemeinsame Komponente `web/src/lib/nod/NodRightsList.svelte`.
- **Wo:** Benutzer › Konto › Apps › „Eigener Nod“ › „Rechte von Nod“ (Obergrenzen) und Einstellungen › Nod (die Wahl der Person). Routen: `GET/PUT /api/v1/users/{name}/nod/rights` (Administratoren), `GET/PUT /api/v1/nod/rights` (das Konto selbst); nur die Browsersitzung. Die Antwort nennt je Tätigkeit `choice` (gilt jetzt), `max` (Obergrenze) und `pick` (eigene Wahl der Person, bleibt auch hinter einer Sperre erhalten); `ceiling` und `off` je Bereich bleiben für ältere Seiten.
- **Speicherung und ältere Form:** Die Obergrenzen stehen in `/config/system/kyce-app.json` unter `nod.<Konto>.max` (`"bereich:tätigkeit": "never"|"ask"|"auto"`); `PUT …/nod/rights` nimmt `{max: {…}}` (nicht genannte Tätigkeiten behalten ihre Stufe). Die Form vor 2.02 (`areas`: Bereich Nie/Lesen/Lesen und Ändern, einzelne Tätigkeiten `"bereich:tätigkeit": "never"`) bleibt gültig und bedeutet unverändert dasselbe: Ohne Eintrag in `max` ergibt sich die Obergrenze daraus (Nie oder Automatisch). Ein PUT in dieser Form ersetzt `max`. Beim Speichern in der neuen Form schreibt titand die ältere Form passend daneben, damit eine ältere Version nach einem Rückwechsel nie mehr erlaubt; nur „höchstens Nachfragen“ kennt sie nicht, dort gilt dann die Wahl der Person. Ein Test vergleicht die Auswertung mit der von 1.98 für zufällige gespeicherte Rechte (`TestNodRightsLegacyUnchanged`).
- **Nachfragen:** Nod ruft das Werkzeug auf, titand legt eine Anfrage an (dieselbe Warteschlange wie bei Kyce, `by: nod`) und schickt eine Mitteilung „Nod fragt: …“ mit dem Link `/?approval=<id>`. In jeder Ansicht von TitanOS erscheint eine Karte (oben rechts, am Handy unten) mit **Erlauben**, **Ablehnen** und **Später**; der Link der Mitteilung holt die Karte nach vorn. Der MCP-Aufruf wartet bis zu 40 Sekunden. Kommt die Bestätigung später, antwortet er „Wartet auf Bestätigung …“ (kein Fehler); ruft Nod dasselbe danach noch einmal auf, läuft es mit der erteilten Bestätigung. Ablehnen beendet den Aufruf; eine Anfrage gilt 15 Minuten.
- **Nie:** Das Werkzeug fehlt in der Liste oder lehnt mit dem Grund ab („in Einstellungen › Nod auf Nie“).

## Modellprüfung (seit 1.98)

Der Einschaltdialog hat „Modell prüfen“. titand fragt den Modellserver (`POST /api/v1/nod/model-check`, Administratoren; `nod/modelcheck.go`): bei Ollama `/api/version`, `/api/show` (kann das Modell Werkzeuge aufrufen, wie lang ist sein Kontext) und `/api/ps` (mit welchem Kontext ist es geladen). Nod braucht Werkzeugaufrufe und **mindestens 64 000 Tokens** Kontext. Reicht es nicht oder ist es nicht festzustellen, zeigt der Dialog den Grund und die Zeile `OLLAMA_CONTEXT_LENGTH=65536` zum Setzen am Ollama-Server. Für die Ollama-App dieses NAS fragt titand deren Container im Docker-Netz; bei einem Server, der kein Ollama ist, sagt der Dialog, dass er Werkzeuge und Kontext nicht prüfen kann. Die Prüfung blockiert das Einschalten nicht.

## Nod aus dem App Store (seit 2.01)

Neue Nod-Versionen kommen ohne TitanOS-Release über den App Store, die eingebaute Quelle TitanOS-Apps (Entscheidung des Inhabers vom 10.12.2026; `nod/store.go`). Der signierte Kanal `nod-stable` von 1.98 wurde nie veröffentlicht (der Umgebung `nod-release` fehlten die Schlüssel) und ist mit 2.01 entfernt: kein `nod-images.yml`, kein `scripts/nod/manifest.py`, keine Umgebung `nod-release` mehr.

- **Beschreibung:** `nod/nod.json` in ra5on/TitanOS-Apps: Schema 1, `kind: titanos-nod`, Version, Tag `nod-v<Version>`, Commit, die drei Images nur als `ghcr.io/ra5on/titanos-nod-(server|browser|workspace)@sha256:…`, die festgelegte PostgreSQL (`postgres`, muss der von titand gleichen), `minTitanOS`, Symbol und Inventar (Paketlisten `nod/packages/`, Lizenzen `nod/licenses.json`). Nod ist keine Katalog-App: kein `compose.yaml`, titand startet ihn je Konto selbst. Die erste Beschreibung nennt Nod 0.10.13 mit den Images aus Lauf 48600866589.
- **Bau:** Der Workflow `nod.yml` in TitanOS-Apps (nachts und von Hand mit Tag) baut eine neue Nod-Version, prüft sie mit `scripts/nod/probe.py` aus TitanOS, legt die Images unter `ghcr.io/ra5on/titanos-nod-*` ab und schreibt die Beschreibung samt Inventar auf einen Zweig `nod/<Version>`. Weil `GITHUB_TOKEN` dort keine Pull Requests öffnen darf, verlinkt ein Issue mit dem Label `nod-images` den Zweig; der Inhaber öffnet den PR, `scripts/test_nod.py` prüft ihn, erst nach dem Merge sehen die NAS die Version. Ein gescheiterter Lauf schreibt in ein einziges Issue „Nod-Images: Lauf gescheitert“.
- **Prüfung in titand:** Der Katalog liest `nod/nod.json` nur aus der eingebauten Quelle, nie aus einer, die ein Administrator hinzugefügt hat (`catalog`, `TestNodDescription`), mit den Apps nach dem Start und einmal täglich; „Nach Updates suchen“ lädt sofort neu. `nod.Verify` prüft Art, Schema, Tag, Commit, Images mit Digest, PostgreSQL, `minTitanOS` nicht über der laufenden Version und neuer als das Festgenagelte bzw. Gewählte; sonst keine Installation (`nod_manifest`, `nod_titanos`, `nod_no_update`, `nod_no_description`).
- **Bedienung:** Im App-Center (Administratoren) steht Nod mit der installierten und der angebotenen Version, **„Auf Nod x aktualisieren“**, „Nach Updates suchen“, „Nod automatisch aktualisieren (nachts)“ (ab Werk aus) und dem Weg zur Benutzerverwaltung, wo Nod je Konto eingeschaltet wird. Dieselbe Zeile steht im Nod-Schalter eines Kontos; Einstellungen › Updates verweist nur noch ins App-Center. API unverändert: `POST /api/v1/nod/channel/check`, `POST /api/v1/nod/channel/install`, `PUT /api/v1/nod/channel`.
- **Installieren nur auf Knopfdruck** (oder nachts mit der Einstellung): erst `pg_dump` jedes Nods, dann die neuen Images; schlägt die Sicherung fehl, bleibt die alte Version. Die gewählte Version steht in `/config/nod/settings.json` (`channel`, Feldname bleibt für ältere NAS).
- **Untergrenze:** `version.json` des TitanOS-Release bleibt Mindest- und Rückfallversion; eine Beschreibung bringt einen Nod nie darunter oder unter die schon gewählte Version.
- **Getrennt von TitanOS:** Der Update-Feed von titand und `release.yml` beachten nur Tags `v*`.
- **Geprüft:** Go-Tests mit falscher Art, falschem Image oder Digest, anderer PostgreSQL, zu hoher `minTitanOS`, älterer Version, Beschreibung aus einer fremden Quelle, Update mit Sicherung (`nod/store_test.go`, `catalog/nod_test.go`); UI-Prüfung des App-Centers auf Desktop und Handy (`scripts/test-ui-nod-198.mjs`). **Nicht geprüft:** ein Lauf von `nod.yml` mit Push – TitanOS-Apps braucht dafür Schreibzugriff auf die drei Pakete (Package settings › Manage Actions access, Aufgabe des Inhabers).

## Links und Anmeldungen (seit 1.98)

Nod öffnet Quellen, Pop-ups und Anmeldungen (Modell-Anbieter per OAuth, App-Verbindungen über Composio) mit `window.open` oder über `window.nodDesktop.openExternal`. In einem Rahmen auf einer fremden Seite ginge das ins Leere oder würde den Rahmen von Nod wegführen.

- **Direktes Fenster (Arbeitsplatz, `/nod`):** Der App-Proxy setzt in jede HTML-Seite eines persönlichen Namens das Skript `/.titanos/desktop.js` (`appproxy/desktop.go`). Es gibt Nod `openExternal` (neuer Tab im Browser der Person) und öffnet Links auf andere Seiten, die den Rahmen verlassen würden, ebenfalls in einem neuen Tab. Blockiert der Browser den Tab (kein Klick unmittelbar davor), meldet das Skript die Adresse dem Fenster von TitanOS; es zeigt „Nod möchte eine Seite öffnen: <Host>“ mit der vollen Adresse und **Öffnen**.
- **Fernansicht (Handy, ohne erreichbaren Namen):** Der Agent der Fernansicht fängt `window.open` und Links auf fremde Seiten ab und schickt die Adresse an den Browser der Person (`/.titanos-viewer/open`), der dieselbe Nachfrage zeigt. Der Browser im NAS öffnet keine fremden Seiten.
- **Rückkehr:** Die Anbieter leiten auf `https://nod-<id>.<Name>/api/apps/callback` bzw. `/api/models/oauth/callback` zurück. Diese zwei Pfade lässt der App-Proxy ohne den Pass des Kontos durch (nur GET); Nod prüft dort selbst den einmaligen `state` und schließt den Austausch auf dem Server ab.
- **Abwägung:** Eine Seite in Nod kann damit Tabs im Browser der Person öffnen – nur mit http/https, nur nach einem Klick in Nod oder nach „Öffnen“, nie im Rahmen von TitanOS und nie mit Zugriff auf TitanOS (andere Herkunft). Die Sicherheitsgrenzen bleiben: Der Name von Nod ist nur mit dem Pass des Kontos erreichbar, außer den zwei Rückkehrpfaden; der Browser der Fernansicht bleibt auf den Ursprung von Nod beschränkt und hat keinen Weg nach draußen. Die Rückkehr braucht ein Gerät, das den Namen erreicht (Heimnetz); unterwegs über Tailscale oder Cloudflare die Verbindung einmal im Heimnetz einrichten.
- **Geprüft:** `TestPersonalDesktopBridge` (App-Proxy), `TestUpstreamRealChromium` (Fernansicht mit echtem Chromium), `scripts/test-ui-nod-198.mjs` mit dem echten Skript aus `desktop.go`: Link im neuen Tab, Anmelde-Tab mit Rückleitung zum Callback, blockierter Tab mit „Öffnen“ (Rechner; das Handy nutzt die Fernansicht, `scripts/test-ui-nod-open.mjs`). **Nicht geprüft:** eine echte Anmeldung bei einem Anbieter mit einem echten Nod.

## Kopieren und Einfügen (seit 2.02)

Meldung des Inhabers vom 10.12.2026: „Ich kann in Nod nicht kopieren und nicht einfügen.“ Geprüft mit dem echten Nod 0.10.13 auf allen drei Wegen. Nod hat ohne Modell keinen Chat; sein Dialog „Report bug“ nutzt denselben Editor (`src/web/lib/composer-editor.ts`, eigener Paste-Handler für Text und eingefügte Dateien), daran prüft der Test. Nods Kopieren-Knöpfe rufen `copyContent` (`src/web/lib/clipboard.ts`): `navigator.clipboard.write` mit `text/plain` und `text/html`, Bilder mit `image/png`.

**Ursachen je Weg (Vorher-Lauf am 10.12.2026 mit `scripts/test-nod-e2e.sh`, Chromium mit `clipboard-read`/`clipboard-write`):**

- **Direkt eingebettet (Fenster am Arbeitsplatz, `/nod` über den Namen, Rechner und Handy 390 px):** keine Ursache gefunden. Strg+V von Text und Bild in Nods Editor, Strg+C und ein Kopieren-Knopf mit Nods `copyContent` gingen schon vorher. Die Rahmen haben `allow="clipboard-read; clipboard-write"` (`Window.svelte`, `DirectView.svelte`, auch `WebAppView.svelte`), Nods Seite meldet beide Rechte (`document.featurePolicy`), weder titand noch der App-Proxy setzen `Permissions-Policy`, kein `sandbox`. Tastendrücke in einem fremden Rahmen erreichen den Arbeitsplatz nicht; das Brückenskript `desktop.js` fängt nur Linksklicks auf Links zu anderen Seiten ab. Der Vorher-Lauf meldete den Knopf noch als fehlgeschlagen; das lag am Test (der Knopf lag unter Nods Dialog), mit demselben, unveränderten Weg geht er.
- **Fernansicht (TitanOS über IP-Adresse oder `.local`, seit 2.00 auch das Fenster; Handy):**
  1. *Kopieren kam nie auf dem Gerät an* (Vorher-Lauf: „copy reaches this device“ auf allen drei Fernansicht-Wegen fehlgeschlagen, Zwischenablage des Geräts blieb „leer“, die des NAS-Browsers hatte den Text, gelesen mit `xclip` im Viewer-Container). Der Agent las die Zwischenablage des NAS-Browsers einmal je Sekunde und schickte sie; die Seite legte sie nur unter ⋯ › Zwischenablage zum Abholen ab (`remote-session.svelte.ts`, Nachricht `clipboard`).
  2. *Einfügen konnte den alten Text einfügen* (im Code, im Lauf nicht aufgetreten): Die Seite schickt den Text (`clipboard`) und gleich danach Strg+V. Tasten gingen im Agenten sofort an X, die Zwischenablage aber erst über die Steuerschleife (`client.go`); Strg+V konnte vor `xclip` ankommen.
  3. *Am Handy gab es keinen Weg zum Einfügen in Nod*: Das unsichtbare Tastaturfeld lässt sich nicht lange drücken, und „In die App legen“ legte den Text nur in die Zwischenablage des NAS-Browsers.
  4. *Mac:* ⌘+C/V/X/A kamen auf dem NAS (Linux) als Super-Taste an und taten nichts (`keyMessage` reichte `meta` durch).
  5. *Rechtsklick › Einfügen* im Menü des NAS-Browsers fügte dessen alte Zwischenablage ein (aus dem Code abgeleitet, vorher nicht gelaufen): Der Text des Geräts ging nur bei Strg+V mit.

  Strg+V am Rechner (Chromium) fügte in der Fernansicht schon vorher ein (Vorher-Lauf grün); neu sind dort Kopieren, der sichere Ablauf und die übrigen Punkte.

**Änderungen:**

- Agent (`cmd/titanos-viewer/clipboard.go`, `client.go`): Die Zwischenablage setzt der Leser selbst, bevor er die nächste Nachricht liest, und wartet, bis X den Text ausgibt. Nach einer Kopiertaste (Strg/⌘+C oder +X, Strg+Einfg) schaut er alle 50 ms bis zu 1,5 s nach und antwortet in jedem Fall (auch mit unverändertem Text); nach einem Klick (Kopieren-Knöpfe) schaut er ebenso früher nach, schickt aber nur eine Änderung. Diese Antworten warten bis zu 2 s auf Platz in der Sendeschlange (die Kacheln füllen sie auf langsamen Leitungen); was keinen Platz fand, gilt nicht als geschickt und geht beim nächsten Nachsehen erneut.
- Seite (`remote-session.svelte.ts`, `remote.ts`): Eine Kopiertaste oder ein Klick in die Fernansicht beginnt sofort, in der Geste, einen Schreibvorgang auf die Zwischenablage des Geräts, dessen Text nachkommt (`ClipboardItem` mit einem Promise, 2,5 s; so verlangen es Safari und Chrome). Ohne `ClipboardItem` folgt `writeText`, wenn der Text kommt. Ohne Kopiervorgang auf dem NAS bleibt die Zwischenablage des Geräts unverändert.
- Knopf **„Einfügen“** in der Handy-Leiste der Fernansicht und im Bereich Zwischenablage (⋯-Menü, Leiste, Menü Bearbeiten › „Einfügen von diesem Gerät“): liest die Zwischenablage des Geräts (der Browser fragt beim ersten Mal), schickt sie und drückt Strg+V auf dem NAS. Gibt der Browser sie nicht frei, sagt der Bereich es und nennt das Textfeld; „In die App einfügen“ fügt dessen Text jetzt auch gleich ein. Strg+V schickt der Knopf als echte Tasten (Strg drücken, V, loslassen), weil der Agent nur gesendete Tasten hält.
- Vor einem Rechtsklick geht die Zwischenablage des Geräts mit, wenn der Browser das Lesen schon erlaubt (`permissions.query`, ohne Nachfrage).
- Mac: ⌘ wird auf dem NAS zu Strg, auch die Taste selbst (`macCommand`).

**Nachher-Lauf (10.12.2026, `scripts/test-nod-e2e.sh`, alle Wege, grün):** Direkt (Fenster, `/nod` Rechner, `/nod` Handy 390 px, über den Namen): Strg+V Text, Strg+V Bild (Nod hängt es an), Strg+C, Kopieren-Knopf. Fernansicht (Fenster über IP, `/nod` über IP Rechner und Handy 390 px, `/nod?view=remote` über den Namen, „Mac“ über IP): Text kommt in die Zwischenablage des NAS-Browsers (Rechner Strg+V, Handy Knopf „Einfügen“) und in Nods Editor; was Nod mit Strg+A, Strg+C kopiert, liegt danach in der Zwischenablage des Geräts; Rechtsklick bringt die Zwischenablage mit; „Mac“ (Seite mit `navigator.platform` MacIntel) kopiert mit ⌘+A, ⌘+C. Dazu `TestIsCopyKey` (Agent) und `tests/lib/remote.test.ts` (Seite). Screenshots und Logs lagen in der Arbeitsumgebung.

**Nicht geprüft / Grenzen:**

- Firefox und Safari/WebKit, echte Handys mit Bildschirmtastatur, das Kontextmenü des Browsers (Rechtsklick › Einfügen im direkten Rahmen; es nutzt denselben Einfügebefehl wie Strg+V) und ein echter Mac (⌘+V lässt sich unter Linux nicht nachspielen, nur die Abbildung auf Strg ist geprüft).
- Firefox schreibt nur nach einer Geste (die Kopiertaste gilt etwa 5 s); `ClipboardItem` mit Promise kennt Firefox erst in neueren Versionen. Safari fragt beim Knopf „Einfügen“ selbst nach. Ob Firefox auf der Fläche der Fernansicht ein `paste`-Ereignis liefert, ist nicht geprüft; ohne es drückt die Seite nach 200 ms nur Strg+V (dann mit der alten Zwischenablage des NAS) – der Knopf „Einfügen“ geht dort immer.
- In der Fernansicht geht nur Text über die Zwischenablage (höchstens 1 MiB), keine Bilder; Bilder über „Datei öffnen“ hochladen.
- Ein Kopieren-Knopf in Nod, dessen Text erst nach mehr als 2,5 s auf dem NAS ankommt, landet nur unter ⋯ › Zwischenablage. Nods echte Kopieren-Knöpfe an Nachrichten sind ohne Modell nicht erreichbar, „Copy report“ im Dialog „Report bug“ zeigt Nod nur in Entwicklungs-Builds. Geprüft ist dieselbe Funktion `copyContent` direkt eingebettet; **in der Fernansicht ist der Weg Klick auf einen Kopieren-Knopf → Zwischenablage des Geräts nicht automatisch geprüft**, nur das Kopieren mit Tasten (er nutzt dieselbe Antwort des Agenten und denselben Schreibvorgang der Seite).

## Desktop-App (seit 2.01)

Entscheidung des Inhabers vom 10.12.2026: sich mit der Desktop-App von Nod (n8n, „Nod Desktop“) unter Windows mit dem eigenen Nod auf dem NAS verbinden.

**Wie die Desktop-App sich anmeldet (geprüft im Code von `nod-v0.10.13`):**

- „Connect to a server“ fragt nach **Server address** und **Authentication token** (`desktop/ui/setup.tsx`). Die Adresse muss ein HTTPS-Ursprung ohne Pfad, Query und Anmeldedaten sein (Port erlaubt), das Token mindestens 43 Zeichen aus `[A-Za-z0-9_-]` (`desktop/main/settings.mjs`, `serverOrigin`, `serverToken`).
- Vor dem Speichern prüft die App `GET <Adresse>/api/session` mit `Authorization: Bearer <Token>`, ohne Weiterleitung (`redirect: 'manual'`); sie verlangt 200 mit `user.id` und einem booleschen `settings.onboardingCompleted`, 401/403 meldet sie als abgelehntes Token (`checkRemoteConnection` in `desktop/main/main.mjs`). Diese Anfrage macht Node selbst, nicht Chromium; Node vertraut beim Start den Zertifikaten des Betriebssystems (`trustSystemCertificates`, `desktop/main/system-certificates.mjs`).
- Danach lädt das Fenster die Seiten des Servers unter dessen Ursprung und hängt `Authorization: Bearer` an jede Anfrage des Hauptrahmens einer Nod-Seite (Seiten, fetch, `EventSource` auf `/api/events`; `configureAppSession`, `onBeforeSendHeaders`). Host und Origin sind also der Name des Servers. Ein Cookie oder ein eigener Header (`x-nod-desktop-token` gilt nur im lokalen Modus) kommt nicht vor. Nods Weboberfläche nutzt keinen WebSocket.
- Nod selbst nimmt im Modus `bearer` das Token im `Authorization`-Header und nur Host und Origin seiner `NOD_PUBLIC_URL` (`src/server/access.ts`).

**Umsetzung in TitanOS (Weg b: eigener Schlüssel, Proxy tauscht ihn):**

- Das Konto bekommt einen eigenen **Desktop-Schlüssel** (32 Zufallsbytes, base64url, 43 Zeichen; `nod/desktop.go`), gespeichert im Eintrag des Nods in `/config/nod/settings.json` (`desktop`). Ab Werk aus. Ältere titand kennen das Feld nicht; schreiben sie die Datei nach einem Rückfall, ist der Zugang danach aus.
- Der App-Proxy (`appproxy/personal_desktop.go`) lässt eine Anfrage auf `nod-<id>.<Name>` ohne Pass durch, wenn sie `Authorization: Bearer <Desktop-Schlüssel>` trägt, der Desktop-Zugang an ist, der Vergleich in konstanter Zeit passt und das Konto den Namen noch besitzt und nicht gesperrt ist (`appaccess.Manager.Allows`). Dann ersetzt er den Schlüssel durch Nods Token wie beim Pass. Nods Token verlässt das NAS nie; Erneuern und Abschalten liegen in TitanOS. Ein gültiger Pass geht vor.
- Ein falscher Schlüssel bekommt ein schlichtes 401 (keine Seite, keine Weiterleitung: die App meldet dann „rejected this token“). Fehlversuche zählen je Adresse mit dem Zähler der Anmeldung (`auth.Limiter`: nach 5 Fehlversuchen 30 s, verdoppelt bis 15 Minuten, 429 mit `Retry-After`). Ohne Schlüssel bleibt es beim 403 wie vorher.
- Seiten, die mit dem Schlüssel kommen, bekommen kein `/.titanos/desktop.js`: Die Desktop-App bringt `window.nodDesktop` selbst mit.
- Firewall-Freigabe „Apps“ und „nur Heimnetz, Tailscale, NetBird“ des Namens gelten unverändert. Nod ausschalten löscht den Schlüssel; beim Wiedereinschalten ist der Desktop-Zugang aus.

**Bedienung:** Einstellungen › Nod › „Desktop-App verbinden“, dasselbe im eigenen Nod-Schalter unter Benutzer › eigenes Konto (bei fremden Konten fehlt der Punkt). Dort: „Desktop-Zugang einschalten“, dann **Server-Adresse** (`https://nod-<id>.<Name>`, mit Port nur, wenn HTTPS nicht auf 443 läuft; der heutige Name des Nods im App-Proxy. Nod nimmt nur den Namen an, mit dem er zuletzt gestartet wurde: Ändert sich der Name des NAS oder die Domain, gilt die neue Adresse erst nach dem nächsten Start des Nods, wie bei der Fernansicht unten) und **Zugangsschlüssel** (verborgen bis „Anzeigen“, „Kopieren“), die Schritte in der App, der Download des Zertifikats der Zertifizierungsstelle (`ca.cer`) mit dem Weg in Windows („Vertrauenswürdige Stammzertifizierungsstellen“, danach Nod neu starten), die hosts-Zeile `<IP des NAS> nod-<id>.<Name>` für den Fall, dass Windows den Namen nicht findet, „Schlüssel erneuern“ und „Desktop-Zugang aus“ (beide mit Rückfrage). Routen: `GET/PUT /api/v1/nod/desktop`, `POST /api/v1/nod/desktop/renew` – nur das Konto selbst, nur Browsersitzung vom eigenen Ursprung.

**Erreichbarkeit:** Nod antwortet nur unter seinem Namen; eine IP-Adresse geht nicht. Windows 11 löst `.local`-Namen meist selbst per mDNS auf (TitanOS veröffentlicht `nod-<id>.<Name>.local` über Avahi); sonst ein Eintrag im DNS des Routers oder in `C:\Windows\System32\drivers\etc\hosts`. Mit eigener Domain gilt deren DNS. Unterwegs nur über Tailscale/NetBird, und nur, wenn der Name dort auf das NAS zeigt.

**Geprüft:**

- Go-Tests: `appproxy.TestPersonalDesktopKey` (richtiger Schlüssel bei Seite, fetch und einfacher Anfrage mit Nods Token und ohne Brückenskript; falscher Schlüssel, Schlüssel eines anderen Nods, Nods eigenes Token von außen, gesperrtes Konto, abgeschalteter Zugang, alter Schlüssel nach Erneuern, Kyce-Namen abgelehnt; Pass geht vor; Sperre nach 5 Fehlversuchen nur für diese Adresse), `TestPersonalDesktopStreams` (Server-Sent Events und WebSocket mit Schlüssel, WebSocket mit falschem Schlüssel 401), `nod.TestDesktopAccess` (Schlüsselform wie Nods `serverToken`, gespeichert, an den Proxy gegeben, nie im Status oder in der Liste), `api.TestNodDesktopRoutes` (nur das eigene Konto; der Besitzer sieht Annas Schlüssel in keiner Nod-Route; API-Token abgelehnt).
- UI: `scripts/test-ui-nod-desktop.mjs`, Rechner 1280 px und Handy 390 px, Deutsch und Englisch: Einschalten, Anzeigen, Erneuern und Ausschalten mit Rückfrage, Punkt nur beim eigenen Konto, nichts abgeschnitten oder über den Rand.
- Ende-zu-Ende mit dem echten Nod-Server 0.10.13 (`NOD_E2E_ONLY=desktop scripts/test-nod-e2e.sh`, `api/nod_e2e_desktop_test.go`): Ergebnis vom 10.12.2026: TitanOS mit echtem App-Proxy auf Port 8443, Nod-Stapel (PostgreSQL und Server-Image aus `version.json`) per `docker compose`, Desktop-Zugang über die API als das Konto selbst eingeschaltet. Ein Go-Client kommt wie die Desktop-App über den Namen `nod-<id>.thor.local:8443` mit vertrauter Zertifizierungsstelle, ohne Pass, nur mit dem Schlüssel: `/api/session` 200 mit `user.id` und `settings.onboardingCompleted`, Nods Seite ohne Brückenskript, fetch mit Origin des Namens 200, `/api/events` streamt (`data: {"type":"refresh"}`); ohne Schlüssel, mit falschem, mit altem nach „Erneuern“ und bei abgeschaltetem Zugang abgelehnt, neuer Schlüssel nach „Erneuern“ und nach Aus/An angenommen. Danach öffnet echtes Chromium (1280 und 390 px) `https://nod-<id>.thor.local:8443/` ohne Anmeldung bei TitanOS und hängt den Schlüssel – wie das Fenster der Desktop-App – nur an Anfragen des Hauptrahmens: Nods Begrüßung erscheint, 65–66 Anfragen mit Schlüssel, alle 200, keine Anfrage ohne Schlüssel, keine Seitenfehler. Ein gesperrtes Konto ist nur im Go-Test geprüft (`TestPersonalDesktopKey`), nicht Ende-zu-Ende. Nur mit `NOD_E2E_ONLY=desktop` gelaufen; die Wege der Fernansicht und des Fensters im selben Skript sind nach dieser Änderung nicht erneut durchgespielt (ihr Code ist unverändert, nur in einen Block gefasst).

**Nicht geprüft:** die echte Desktop-App unter Windows (sie läuft in der Entwicklungsumgebung nicht), mDNS-Auflösung unter Windows, das Installieren der Zertifizierungsstelle im Windows-Speicher, echte NAS-Hardware mit Port 443.

## Grenzen

- Nod ist eine Testversion von n8n labs. Die Schnittstellen, die titand nutzt, sind nicht dokumentiert und werden je Version von der Probe geprüft.
- Die Freigaben in Nod selbst entscheidet ein Modell (Nods „Trust check“), nicht TitanOS. Für alles am NAS gelten die Rechte des Kontos, die Rechte von Nod mit Nachfragen und die Werkzeug-Einstellungen des MCP-Servers.
- App-Anbindungen in Nod laufen ab Werk über Composio, einen fremden Dienst. Nutzungsdaten an n8n schaltet TitanOS aus (`NOD_ANALYTICS_ENABLED=false`, `NOD_FEEDBACK_ENABLED=false`).
- Nod sperrt private Adressen im Browser nur im eigenen Code. TitanOS legt deshalb eine eigene nft-Tabelle `inet titanos_nod` an (`nod/guard.go`, unabhängig von der Firewall): Von den Browser-Netzen (`tnb*`) nimmt das NAS nur Antworten an, und nichts wird an private, Link-local-, CGNAT- (Tailscale) oder ULA-Adressen weitergeleitet. Ohne diese Regel startet kein Nod. Auf echter Hardware noch nicht geprüft (nur der Regelsatz im Test).
- **Nod in der Fernansicht (1.72):** Nod hat keinen Web-Container und antwortet nur unter seinem öffentlichen Namen (er prüft `Host` und `Origin`) und nur mit seinem Zugangstoken (`Authorization: Bearer`), das sonst der App-Proxy für den Pass des Kontos anhängt. Die Fernansicht hat keinen Weg zum App-Proxy. Deshalb:
  - `nod.Manager.View` nennt der Fernansicht (`viewer.Personal`) den Server-Container `titanos-nod-<id>-server`, seinen Port im Container (4310), den Namen und das Token – nur für das Konto, dem der Nod gehört, und nur, solange er läuft (sonst „Die App läuft nicht“).
  - titand hängt den Server-Container wie jede App an das eigene Netz der Ansicht und gibt dem Agenten `VIEWER_URL=https://nod-<id>.<Name>/`, `VIEWER_UPSTREAM=http://<Adresse im Netz>:4310` und `VIEWER_UPSTREAM_BEARER`.
  - Der Agent (`cmd/titanos-viewer/upstream.go`) lauscht auf `127.0.0.1` mit einem eigenen Schlüssel und Zertifikat für den Namen. Chromium bekommt `--host-resolver-rules=MAP nod-<id>.<Name> 127.0.0.1:<Port>` und vertraut genau diesem Schlüssel (`--ignore-certificate-errors-spki-list`). Jede Anfrage (Seiten, fetch, WebSocket, Server-Sent Events) geht mit dem Namen als `Host` und mit dem Token an Nod; ein Token des Browsers wird ersetzt. Die Richtlinie lässt nur diesen Ursprung zu.
  - Das Token steht damit in der Umgebung des Agenten im Viewer-Container dieses Kontos; Chromium bekommt es nicht in seine Umgebung, könnte es als derselbe Benutzer (UID 1000) aber lesen. Es öffnet nur den Nod, den dieser Browser ohnehin zeigt.
  - Grenze: Nod kennt seinen Namen aus der Compose-Datei (`NOD_PUBLIC_URL`). Ändert sich danach der lokale Name oder die App-Domain, nennt `View` schon den neuen Namen, Nod antwortet aber erst nach dem nächsten Schreiben seiner Datei (Neustart des Nods) darauf; bis dahin „This host is not permitted.“
  - Nur mit dem Abbild der Fernansicht dieses Release: ein älteres Ersatz-Abbild kennt `VIEWER_UPSTREAM` nicht, dann wartet die Ansicht auf das neue Abbild.
  - Geprüft: Go-Tests (`viewer`: `TestPersonalAppView`, Agent: `TestUpstreamAddsTokenAndName` gegen einen Nachbau der Zugangsprüfung von Nod mit WebSocket, `TestUpstreamRealChromium` mit einem echten Chromium und denselben Schaltern, auch mit einem WebSocket der Seite). Nicht geprüft: das gebaute Abbild der Fernansicht mit einem echten Nod auf einem NAS.
- **Apps in Nod verbinden (seit 1.80, Inhaber 3.12.2026: „ich wollte in Nod Google Mail verbinden … das muss gehen“):** Nod öffnet die Anmeldung einer App (Composio, dahinter Google, Microsoft und andere) in einem eigenen Fenster. Der Browser der Fernansicht darf das nicht: Seine Richtlinie lässt nur den Nod-Ursprung zu, und sein Netz hat keinen Weg nach draußen. Nods eigene Desktop-App gibt den Seiten deshalb `window.nodDesktop.openExternal`. Ist diese Funktion da, öffnet Nod die Anmeldung über sie und fragt danach alle 5 Sekunden selbst, ob die Verbindung steht (Nod 0.10.6, `web/hooks/use-app-sign-in.ts`).
  - Der Agent der Fernansicht (`cmd/titanos-viewer/upstream.go`) setzt in jede HTML-Seite von Nod das Skript `/.titanos-viewer/desktop.js`, der App-Proxy für das direkte Fenster und `/nod` ebenso `/.titanos/desktop.js` (`appproxy/desktop.go`). Es stellt `openExternal` bereit und, seit 2.00, leere Fassungen von `onPreferences`, `onOpenSettings`, `getPreferences` und `setTheme`. `getSettings` fehlt mit Absicht: Damit hielte sich Nod für seine Desktop-App mit lokalem Server.
  - **Weißer Bildschirm bis 2.00 (Ursache):** Nods `src/web/lib/desktop.ts` ruft, sobald `window.nodDesktop` existiert, `nodDesktop?.onPreferences(…)` und die anderen drei Funktionen ohne Prüfung auf. Das Skript von TitanOS hatte nur `openExternal`; die Seite brach mit `TypeError: window.nodDesktop?.onPreferences is not a function` ab und blieb weiß – im direkten Fenster, unter `/nod` und in der Fernansicht. Nachgewiesen mit dem echten Server-Image 0.10.13 und echtem Chromium (`TestUpstreamRealNod`, Agent der Fernansicht): vorher weiße Seite mit diesem Fehler, nachher die Begrüßung von Nod, alle `/api/*`-Anfragen 200.
  - **Ende-zu-Ende-Prüfung (seit 2.00, `scripts/test-nod-e2e.sh`):** Der Test `TestNodE2E` (`backend/internal/api/nod_e2e_test.go`) läuft als root in einem Wegwerf-Container mit dem Netz und dem Docker des Rechners, wie titand am NAS: gebaute Weboberfläche mit ihrer echten Header-Richtlinie, echter App-Proxy mit dem Pass des Kontos und Nods Token, der Nod-Manager schreibt den Stapel und startet ihn mit `docker compose` (PostgreSQL und Server aus `version.json`; Browser- und Workspace-Container bleiben weg), Einschalten über `PUT /api/v1/users/<Konto>/nod` samt MCP-Server, die Fernansicht mit dem gebauten Abbild und der Chromium-Richtlinie als root-Datei. `scripts/test-nod-e2e.mjs` öffnet TitanOS mit echtem Chromium über den Namen (`thor.local`, per `--host-resolver-rules` auf 127.0.0.1) und über die IP-Adresse, am Rechner (1440 px) und am Handy (390 px): Fenster im Arbeitsplatz, `/nod` und die Fernansicht. Er schlägt fehl bei Seitenfehlern, Fehlern in der Konsole, Antworten 4xx/5xx von Nod und einer leeren Seite oder Fernansicht. Ergebnis vom 10.12.2026 mit Nod 0.10.13: alle sieben Wege zeigen Nods Begrüßung, über den Namen direkt, über die IP-Adresse in der Fernansicht. Ausgenommen sind nur Meldungen der Testumgebung: der Service Worker der Weboberfläche lässt sich über das selbst ausgestellte Zertifikat nicht anmelden (am NAS ebenso, bis die Zertifizierungsstelle installiert ist), VMs gibt es im Test nicht (503), und über die IP-Adresse lehnt TitanOS den direkten Weg absichtlich ab (409). HTTPS lief auf Port 8443 statt 443 (ohne root kein Port 443).
  - Gefunden und behoben mit dieser Prüfung: (1) Mit einer eigenen Domain bekommt Nod deren Namen als `NOD_PUBLIC_URL`; wurde TitanOS über `<Name>.local` geöffnet, bot das Fenster Nod unter `nod-<id>.<Name>.local` an, den Nod mit „This host is not permitted“ ablehnt. `DirectHost` bietet einen persönlichen Namen jetzt nur unter der Adresse an, mit der Nod gestartet wurde; sonst kommt die Fernansicht (`TestDirectHostPersonal`; mit echter Domain nicht durchgespielt). (2) `frame-ancestors` enthielt IPv6-Adressen in eckigen Klammern, die CSP nicht kennt; Chromium meldete auf jeder Seite einer App einen Fehler. IPv6-Adressen fehlen dort jetzt (`TestFrameOrigins`).
  - Nicht geprüft: echte NAS-Hardware, Port 443 mit dem Zertifikat der Zertifizierungsstelle von TitanOS, die nft-Regeln der Fernansicht (`HostGuard`), Safari/WebKit, Tailscale/Cloudflare, eine eigene Domain mit echtem DNS, Nods Browser- und Workspace-Container und eine Anmeldung bei einem Modell-Anbieter.
  - Seit 2.00 lässt der App-Proxy auch Nods Brückenseite `/api/apps/connect/<Kennung>` (genau 43 Zeichen, GET/POST, ohne Query) ohne den Pass und ohne Nods Token durch; Nod prüft die einmalige Kennung dort selbst. Sie öffnet sich auf dem Gerät der Person, das nach der Fernansicht keinen Pass für den Namen hat.
  - `POST /.titanos-viewer/open` nimmt Anfragen nur vom eigenen Ursprung an und nur mit https-Adressen. Der Agent schickt die Adresse dann an den Browser des Kontos (`{"t":"open"}`). Dort fragt TitanOS nach und öffnet die Seite in einem neuen Tab auf dem Gerät.
  - Nach der Anmeldung leitet Composio das Gerät auf `https://nod-<id>.<Name>/api/apps/callback` zurück. Diesen einen Pfad lässt der App-Proxy auch ohne den Pass des Kontos zu Nod durch (nur GET). Nod prüft dort selbst den geheimen, einmaligen `state`.
  - **Grenze:** Das Gerät muss den Namen `nod-<id>.<Name>` erreichen, also im Heimnetz sein. Unterwegs über Tailscale oder Cloudflare kommt die Rückkehr nicht an; die Verbindung dann einmal im Heimnetz einrichten. Danach arbeitet Nod mit der App auch von unterwegs.
  - Geprüft: Go-Tests des Agenten, auch mit einem echten Chromium und den Schaltern der Fernansicht (`TestUpstreamRealChromium`: Die Seite ruft `openExternal`, der Agent bekommt die Adresse). Nicht geprüft: eine echte Anmeldung bei Google über Composio.
- Nicht auf echter NAS-Hardware geprüft: ein echtes Modell, RAM unter Last, das Fenster im Arbeitsplatz, der MCP-Weg über den App-Proxy mit dem Zertifikat der Zertifizierungsstelle. In 1.98 lief kein echter Nod-Stapel 0.10.11 in der Entwicklungsumgebung (zu wenig Plattenplatz); geprüft sind die Probe in CI, die Go-Tests mit nachgebauten Gegenstellen (jedes Werkzeug über MCP, `TestMCPNodEveryTool`) und die UI-Skripte mit isolierten Daten.

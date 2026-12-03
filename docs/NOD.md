# Nod je Konto

Nod ist ein persönlicher Agent mit eigenem Rechner von n8n labs (Apache-2.0, Research Preview, https://github.com/n8n-io/nod). TitanOS gibt einzelnen Konten einen eigenen Nod: Entscheidungen des Inhabers vom 01.12.2026 (PLAN §149). Der eingebaute KI-Agent bleibt unverändert.

## Images

n8n veröffentlicht keine Server-Images. TitanOS baut sie selbst aus Nods Release-Tag und veröffentlicht sie unter `ghcr.io/ra5on/titanos-nod-server`, `…-browser` und `…-workspace`.

- **Nächtlicher Lauf** `.github/workflows/nod-images.yml` (auch von Hand mit Tag):
  1. Er vergleicht das neueste Nod-Release mit `backend/internal/nod/version.json`.
  2. Er baut die drei Images aus dem Tag.
  3. Er prüft sie mit `scripts/nod/probe.py`.
  4. Er schreibt die Paketlisten nach `build/nod/packages/`.
  5. Er lädt die Images hoch und öffnet einen PR mit den Digests.
- **Probe:**
  - Sie startet einen Nod mit `build/nod/probe-compose.yaml`. Daneben laufen Stellvertreter für einen Modell-Server mit OpenAI-Schnittstelle und einen MCP-Server (`scripts/nod/fake_upstreams.py`).
  - Über Nods Schnittstelle macht sie genau das, was titand für ein Konto macht:
    - Zugangstoken als `Authorization: Bearer` (ohne Token 401),
    - Modell-Server eintragen (`POST /api/models/endpoints`),
    - MCP-Server mit Token verbinden (`POST /api/apps/mcp`, `POST /api/apps/discovery/{id}/complete`),
    - eine Nachricht, bei der das Modell ein Werkzeug aufruft und das Ergebnis zurückbekommt.
  - Diese Routen sind bei Nod nicht dokumentiert. Eine Version, deren Probe scheitert, wird nicht übernommen. Der Lauf öffnet dann ein Issue mit dem Label `nod-images`.
- **Festgenagelt:**
  - titand startet nur die Digests aus `backend/internal/nod/version.json` seines eigenen Releases, kein anderes Image.
  - Eine neue Nod-Version erreicht ein NAS also mit dem nächsten TitanOS-Release, nie von selbst.
  - Dass die Images aus einer Registry kommen, folgt dem Vorbild von Frigate, Whisper und Piper. Der Digest im signierten titand ist die Prüfsumme.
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
  - Einmal trägt es über Nods Schnittstelle das Modell ein und verbindet den MCP-Server von TitanOS mit einem neuen API-Token des Kontos (Name „Nod“). Seit 1.80 gilt dieses Token **nur am MCP-Server**; die REST-API lehnt es ab (`token_mcp_only`). Es hat nie die Bereiche für Administratoren (`system:write`, Docker, VMs), auch nicht beim Nod eines Administrators: Nod ist der Agent eines Dritten, dessen Freigaben ein Modell entscheidet, und verwaltet das NAS nicht. Ein Token eines Nods von vor 1.80 ersetzt titand innerhalb einer Minute.
  - Es veröffentlicht den Namen `nod-<id>` im App-Proxy.
- **Gespeichert:** `/config/nod/settings.json` (wer einen Nod hat, Port, Geheimnisse, Modell, Kennung des Tokens), nur bei Änderungen geschrieben. Alles Laufende liegt im RAM. Nach einem Neustart von titand startet jeder Nod wieder, sobald Docker läuft.
- **Öffnen (seit 1.72 wie Bambu Lab, Inhaber 2.12.2026: „eine eigene Fensteransicht in TitanOS“):** Das Konto hat im Arbeitsplatz und am Handy das Programm „Nod“. Am Arbeitsplatz öffnet sein Fenster Nod direkt unter `https://nod-<id>.<Name>` wie eine App mit eigenem Bildschirmstrom; ist dieser Name nicht erreichbar (TitanOS per IP-Adresse, über Tailscale oder Cloudflare geöffnet) oder wählt das Konto „Über Fernansicht anzeigen“, zeigt es Nod in der **Fernansicht**. Am Handy öffnet Nod immer in der Fernansicht. „In eigenem Tab“ geht auch. Prüfung: `scripts/test-ui-nod-open.mjs` (Handy 390 px und Desktop, auch mit `UI_BROWSER=webkit`).
- **Eigene Seite `/nod` (seit 1.80, Inhaber 3.12.2026: „wie der Agent eine eigene Adresse … jetzt sehe ich die ganzen Fensterrahmen“):** `https://<NAS>/nod` zeigt den Nod des angemeldeten Kontos bildschirmfüllend, ohne Arbeitsplatz, Dock und Fensterrahmen. Ist der Name erreichbar, ist Nod direkt eingebettet, sonst kommt die Fernansicht. Jedes Konto nutzt dieselbe Adresse und sieht nur seinen eigenen Nod. Die Seite hat ein eigenes Manifest (`/nod.webmanifest`), Symbol (`/icons/nod-180.png`) und den Titel „Nod“; titand setzt sie ins ausgelieferte HTML, damit iOS sie beim Ablegen auf dem Home-Bildschirm liest. „In eigenem Tab“ führt immer zu `/nod` (aus der Fernansicht zu `/nod?view=remote`), nie zum blanken Namen, der über IP, Tailscale oder Cloudflare nicht ankommt.
- **Fenster und Zustände (seit 1.80):** Während Nod startet, aktualisiert oder eingerichtet wird, bleibt er im Dock und im Handy-Raster und zeigt das mit einem Abzeichen; das Fenster zeigt einen Hinweis und lädt danach neu. Wird Nod ausgeschaltet oder das Konto gesperrt, schließt sich sein Fenster. Die Eintrittsseite des Direktfensters meldet „erreicht“ erst, wenn Nod wirklich antwortet (eine Anfrage an den Upstream); bis dahin `ok:false`, und das Fenster versucht es alle 5 Sekunden wieder. Antwortet eine App gar nicht, zeigt der App-Proxy bei Seitenaufrufen eine kurze Seite auf Deutsch und Englisch statt des rohen 502-Textes.
- **Nur das eigene Konto:**
  - Ein Nod-Name lässt jede Anfrage – Seite, fetch, WebSocket, Server-Sent Events – nur mit dem Pass genau seines Kontos durch. Erst dann gibt der Proxy das Zugangstoken von Nod mit (`Authorization: Bearer`).
  - Ohne Pass erreicht keine Anfrage den Nod, und das Token verlässt titand nicht.
  - Kein Besitzer und kein Administrator kommt hinein (`appaccess.Manager.Owner`), denn hinter dem Nod steht ein Token mit den Rechten des Kontos.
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
- **Update:**
  - Kommt mit einem TitanOS-Release eine neuere Nod-Version, zeigt der Schalter „Auf Nod x aktualisieren“.
  - Das Update sichert zuerst die Datenbank jedes Nods (`pg_dump`, die letzten drei unter `backups/`) und startet dann den Stapel mit den neuen Images.
  - Nod baut die Datenbank dabei um und kennt keinen Rückweg auf eine ältere Version. Zurück geht es nur über die Sicherung.

## Grenzen

- Nod ist eine Testversion von n8n labs. Die Schnittstellen, die titand nutzt, sind nicht dokumentiert und werden je Version von der Probe geprüft.
- Die Freigaben in Nod entscheidet ein Modell (Nods „Trust check“), nicht TitanOS. Für alles am NAS gelten die Rechte des Kontos und die Werkzeug-Einstellungen des MCP-Servers.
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
  - Der Agent der Fernansicht (`cmd/titanos-viewer/upstream.go`) setzt in jede HTML-Seite von Nod das Skript `/.titanos-viewer/desktop.js`. Es enthält nur `openExternal`, damit Nod sich weiter wie ein Browser verhält.
  - `POST /.titanos-viewer/open` nimmt Anfragen nur vom eigenen Ursprung an und nur mit https-Adressen. Der Agent schickt die Adresse dann an den Browser des Kontos (`{"t":"open"}`). Dort fragt TitanOS nach und öffnet die Seite in einem neuen Tab auf dem Gerät.
  - Nach der Anmeldung leitet Composio das Gerät auf `https://nod-<id>.<Name>/api/apps/callback` zurück. Diesen einen Pfad lässt der App-Proxy auch ohne den Pass des Kontos zu Nod durch (nur GET). Nod prüft dort selbst den geheimen, einmaligen `state`.
  - **Grenze:** Das Gerät muss den Namen `nod-<id>.<Name>` erreichen, also im Heimnetz sein. Unterwegs über Tailscale oder Cloudflare kommt die Rückkehr nicht an; die Verbindung dann einmal im Heimnetz einrichten. Danach arbeitet Nod mit der App auch von unterwegs.
  - Geprüft: Go-Tests des Agenten, auch mit einem echten Chromium und den Schaltern der Fernansicht (`TestUpstreamRealChromium`: Die Seite ruft `openExternal`, der Agent bekommt die Adresse). Nicht geprüft: eine echte Anmeldung bei Google über Composio.
- Nicht auf echter NAS-Hardware geprüft: ein echtes Modell, RAM unter Last, das Fenster im Arbeitsplatz, der MCP-Weg über den App-Proxy mit dem Zertifikat der Zertifizierungsstelle.

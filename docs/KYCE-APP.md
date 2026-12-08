# Kyce als App je Konto

Grundlage sind die Entscheidungen des Inhabers vom 07.12.2026: Kyce kommt aus dem App-Center, jedes Konto bekommt eine eigene, abgeschottete Instanz, der Administrator legt die Rechte je Konto und Bereich fest, und Updates laufen über das App-Center. Der eingebaute KI-Agent fliegt samt Code und Daten aus TitanOS. Weil bisher nur der Inhaber ihn nutzt, wird nichts übernommen. Kyce wird neu installiert und neu gekoppelt.

## Ziel

- TitanOS stellt nur noch eine **versionierte Schnittstelle** bereit, verwaltet die Instanzen und setzt die Rechte durch. Das Denken (Modell, Routing, Chats, Agenten, Routinen) übernimmt Kyce.
- **Ein Kyce:** Handy und NAS verwenden denselben Kern. Auf dem NAS läuft er ohne Oberfläche auf der JVM in einem Container, auf dem Handy als Android-App.
- **Ohne Handy nutzbar:** Das Fenster in TitanOS zeigt die Oberfläche der eigenen Instanz im TitanOS-Look. Das Handy ist ein weiteres Gerät dieser Instanz.

## Instanz je Konto

- **Katalog:** Im Katalog `ra5on/TitanOS-Apps` erscheint der Eintrag „Kyce“ mit der neuen Erweiterung `x-titanos.perAccount: kyce`. Solche Einträge werden nicht NAS-weit installiert, sondern je Konto über *Benutzerverwaltung › Konto › Programme › „Kyce“*. Das dürfen nur Besitzer und Administratoren.
- **Image und Digest:** Das Image heißt `ghcr.io/ra5on/kyce-server@sha256:…`. Ein Kyce-Release baut es und öffnet einen PR in `TitanOS-Apps` mit dem neuen Digest. Danach zeigt das App-Center „Update verfügbar“, ein TitanOS-Release ist dafür nicht nötig.
- **Token:** titand übergibt das Konto-Token nur an einen Container, dessen laufendes Image genau den Digest aus der eingebauten Quelle „TitanOS-Apps“ hat. Eine eigene Quelle oder ein geändertes Image bekommt kein Token.
- **Abschottung:**
  - je Konto eine eigene Compose-Datei, ein eigenes internes Netz und ein eigener Ordner unter `.titanos/kyce/<konto>` (gehört root). In den Container wird nur dessen Unterordner `data/` eingebunden, der UID 1000 gehört (0700). Compose-Datei, Env-Datei und Zustand liegen daneben, außerhalb der Einbindung.
  - nicht privilegiert, keine Capabilities, `no-new-privileges`, kein Port nach außen
  - Erreichbar ist der Container nur über den App-Proxy von titand unter einem eigenen Namen `https://kyce-<id>.<nas>`. Der Proxy lässt nur die Sitzung genau dieses Kontos durch. Weil der Ursprung eigen ist, kann die Oberfläche von Kyce nie auf die Sitzung von TitanOS zugreifen. Das Fenster in TitanOS bettet diese Adresse ein.
  - Das Modell erreicht er nur über titand (`POST model`), nicht über das Docker-Netz der Ollama-App.
- **Vor dem Einschalten** prüft titand den freien Arbeitsspeicher: frei sein müssen die Grenze der Instanz (ab Werk 1 GiB) und 256 MiB dazu. Beim Installieren muss auf dem Docker-Volume außerdem mindestens 2 GiB frei sein (Image, Daten der Instanz, Luft zum Wachsen); ist der freie Platz nicht lesbar, wird nicht abgelehnt. Gemessen am 07.12.2026 mit Kyce 0.24.0 unter genau diesen Grenzen, ohne Modell und ohne erreichbares titand: rund 57 MiB RAM im Leerlauf, 23 Threads, Image 350 MB (unkomprimiert, amd64). Unter Last mit Modellantworten ist das noch nicht gemessen.
- **Umgesetzt (Verwalter, Paket `kyceapp`):**
  - **Verwalten:** `GET /api/v1/kyce-app/instances` zeigt die Instanzen mit Zustand. `POST /api/v1/kyce-app/instances/{konto}` mit `{action: install|start|stop|remove}` ist nur für Besitzer und Administratoren; die Instanz des Besitzers ändert nur ein Besitzer. `install` auf eine vorhandene Instanz holt den Digest, der jetzt in der Quelle steht (Update). `remove` löscht Container, Netz, Token und Daten. Die Seite schickt dazu nach dem einfachen Dialog den Kontonamen selbst als `confirm` mit, wie `deleteData` bei Docker-Apps; eingetippt wird nichts.
  - **Not-Aus der Person:** `GET /api/v1/kyce-app/mine/instance`, `POST /api/v1/kyce-app/mine/stop` und `…/mine/start`. Die Person kann nur ihren eigenen Halt aufheben, nicht den eines Administrators (`kyce_admin_stop`). Ein Halt des Administrators bleibt einer, auch wenn die Person zusätzlich anhält.
  - Alle diese Routen gelten nur in der Sitzung, nur auf diesem Knoten, nicht in `publicRoutes` und nicht als MCP-Werkzeug. Ändern geht nur von einer Seite von TitanOS selbst (`kyceFromTitanOS`), nie vom Ursprung einer Instanz. Wird ein Konto gelöscht, verschwindet seine Instanz samt Daten.
  - **Image:** Es kommt nur aus dem Eintrag mit `x-titanos.perAccount: kyce` (oder `true` beim App-Namen `kyce`) der eingebauten Quelle `titanos` (`catalog.PerAccountImage`). Genommen wird nur `ghcr.io/ra5on/kyce-server@sha256:<64 Hex>`, kein Tag, kein anderes Repository, keine eigene Quelle. titand zieht es per Digest, schreibt `pull_policy: never` und prüft nach `up`, dass der Container genau dieses Image (Image-ID) ausführt. Sonst wird das Token widerrufen und der Container angehalten. Steht in der Quelle ein neuer Digest, zeigt der Status `update: true`; übernommen wird er erst mit `install`. Ist der Katalog nach dem Start noch nicht geladen (kein Netz), läuft die Instanz mit dem installierten Digest weiter, und das Token bleibt.
  - **Token:** 32 Zufallsbytes. titand behält nur den SHA-256 in `state.json`. Das Token im Klartext steht nur in `kyce.env` (root, 0600) mit `KYCE_TOKEN`, `KYCE_TITAN_URL` und `KYCE_PROXY_SECRET`. Die eigene Adresse erfährt Kyce aus jeder Anfrage, weil der Proxy den Host des Browsers weitergibt. Diese Datei liest `docker compose`, der Container bekommt die Werte als Umgebung. Ein neues Token gibt es bei neuem Digest und bei geänderter Adresse von titand. Widerrufen wird es beim Entfernen, beim Löschen des Kontos und beim Sperren: Sofort, weil `Lookup` das Konto bei jedem Aufruf prüft, und spätestens nach einer Minute auch auf dem Volume (Hash weg, Env-Datei weg, Container angehalten). Entsperrt bekommt die Instanz ein neues Token. `Lookup` vergleicht den Hash in konstanter Zeit mit dem jeder Instanz, ohne vorzeitigen Abbruch.
  - **Not-Aus:** Der Halt steht mit dem, der ihn gesetzt hat, in `system/kyce-instances.json` auf dem Stick. Das ist die einzige Datei dort; sie wird nur beim Installieren, Entfernen, Anhalten und Starten geschrieben. Angehalten liefert `Lookup` `stopped`, die Schnittstelle antwortet `kyce_stopped`, und der Container steht. Das gilt auch nach einem Neustart von titand.
  - **Entfernen ohne Docker:** Läuft Docker nicht, lehnt titand das Entfernen ab (`kyce_no_docker`), weil der Container mit Docker von selbst wiederkäme. Die Instanz eines gelöschten Kontos bleibt dann aufgeführt, `Lookup` lehnt sie ab, und sie wird entfernt, sobald Docker läuft.
  - **Grenzen des Containers:** `user: 1000:1000`, `read_only`, `/tmp` als tmpfs (256 MiB), `cap_drop: ALL`, `no-new-privileges`, `pids_limit` 256, `mem_limit` und `memswap_limit` 1 GiB, kein Port, kein Docker-Socket. Eingebunden sind nur `data/` als `/data` und die Zertifizierungsstelle von TitanOS (nur lesend, `KYCE_TITAN_CA`, immer: ohne sie startet keine Instanz, weil Kyce nur ihr vertraut). Die Kyce-Oberfläche lauscht auf `KYCE_PORT` (8080).
  - **App-Proxy:** Der Name `kyce-<id>` steht nur im RAM (`appproxy.Personal` mit `Host` = Adresse des Containers und `Strict`). Jede Anfrage braucht den Pass genau dieses Kontos (`/.titanos/enter`, `appaccess.Owner`). Besitzer und Administratoren des NAS kommen nicht hinein. Ohne Pass erreicht keine Anfrage den Container. Auf dem Namen gibt es weder MCP noch einen Rückruf-Pfad. Der Proxy schickt `KYCE_PROXY_SECRET` als Bearer mit, damit die Oberfläche nur über den Proxy antwortet; in titand öffnet dieser Wert nichts. Sitzungs- und Gerätecookies von TitanOS (`titanos_session`, `titanos_device` und die `__Host-`-Formen) entfernt der Proxy aus jeder weitergeleiteten Anfrage, und Apps können sie nicht setzen. Ein Name `kyce-…`, zu dem gerade keine Instanz veröffentlicht ist, antwortet mit 404 und fällt nie auf die Weboberfläche oder `/api/v1` durch. Auch mit Instanz geht `/api/v1/…` auf diesem Namen an den Container, nie an titand.
  - **Docker:** Die Objekte heißen `titanos-kyce-<id>` (Projekt, Container, Netz) und tragen das Label `titanos.kyce`. Sie erscheinen nicht als Apps, eine App darf ihre Netze nicht verwenden, und die Aufräumfunktion behält die installierten Images.

## Rechte

- **Obergrenze je Konto und Bereich**, gesetzt vom Administrator in der Benutzerverwaltung: *Nie / Lesen / Lesen und Schreiben*.
  - Bereiche: Dateien, Dokumente, Mail, Kalender, Kontakte, Erinnerungen, Notizen, Suche, Benachrichtigungen, Home Assistant, NAS ansehen, NAS steuern.
  - Die letzten drei (Home Assistant, NAS ansehen, NAS steuern) gibt es nur für Besitzer und Administratoren.
  - Ab Werk: Lesen bei den persönlichen Bereichen, Nie bei Home Assistant und beim NAS.
- **Die Person** wählt je Bereich *Auto / Nachfragen / Nie*, nie über die Obergrenze hinaus (`GET/PUT /api/v1/kyce-app/mine`, in TitanOS und im Kyce-Fenster). *Auto* heißt: Was erlaubt ist, macht Kyce sofort, ohne zu fragen (Besitzer 07.12.2026: „Agent heißt, er macht es automatisch“). Ab Werk gilt Auto für Lesen und Ändern (Notiz schreiben, Word-Dokument anlegen, auf Freigaben zugreifen, im Internet suchen) und Nachfragen für Senden und Löschen (Mail schicken, Einladungen, in den Papierkorb legen); Einzelheiten unter „Wahl je Tätigkeit“.
  - *Nachfragen:* Eine Änderung in diesem Bereich läuft erst, wenn die Person sie in TitanOS bestätigt hat. Der Plan liefert dann eine Freigabe-ID. `do` läuft nur mit einer Freigabe, die die Person angemeldet im Browser gegeben hat (`/api/v1/kyce-app/approvals`), nie per Token. Sie ist an Konto, Werkzeug, Satz und Argumente gebunden, gilt einmal und nur 15 Minuten. Lesen fragt nie nach.
  - *Nie:* Kyce darf in dem Bereich auch nicht lesen.
  - Die Wahl liegt in titand, nicht im Container. Die Instanz kann sie lesen, aber nicht ändern. Am Handy „Über TitanOS“ gilt dieselbe Wahl; „Eigenständig“ hat das Handy seine eigene (heutige) Einstellung. WhatsApp und andere Messenger schickt das Handy selbst, nach der Einstellung dort.
- **titand setzt das bei jedem Aufruf durch:** Obergrenze, Wahl der Person, Freigabestufe des Speichers (`personalShareGate`), Kontorechte, Sperre des Kontos und Not-Aus der Instanz. Ein manipulierter Container kann nie mehr als die Obergrenze und nie an „Nachfragen“ vorbei.
- **Not-Aus** gibt es in TitanOS je Instanz, für die Person und den Administrator. titand weist dann jeden Aufruf des Tokens ab und hält den Container an.

## Modelle

Die Modelle legt der Administrator fest, nicht die Person (Inhaber 07.12.2026).
- **Wo:** Unter *Einstellungen › Kyce* wählt er aus den Modellen der Ollama-App des NAS:
  - **Textmodell**
  - **Bildmodell:** versteht Bilder. Ein Modell mit Bildverständnis kann beides sein.
  - **Videomodell:** Ollama bietet heute keines, das Feld bleibt leer, bis es eines gibt.
  - **Kontextlänge** (`num_ctx`) und **Denkstufe** (aus, niedrig, mittel, hoch; nur bei Modellen, die das können) je Modell.
- **Je Konto:** In der Benutzerverwaltung kann er das je Konto abweichend einstellen. Ab Werk gilt die Vorgabe des NAS.
- **Weitergabe:**
  - Die Instanz liest die Modelle über `GET account` und nutzt sie.
  - Gekoppelte Android-Geräte bekommen sie über die Instanz. Kyce zeigt dort keine Modellwahl mehr für das NAS-Modell, nur noch den Hinweis „vom Administrator festgelegt“.
  - Ein Modell auf dem Handy selbst (offline) bleibt eine Sache des Geräts.
- **Durchsetzung:** titand reicht an Ollama nur das freigegebene Modell mit dessen Kontext weiter. Die Instanz spricht Ollama über titand an (`POST model`), nicht direkt. So gilt die Wahl auch für einen veränderten Container.

## Schnittstelle `/api/v1/kyce-app/v1/`

Zugang nur mit dem Token der Instanz (Bearer), nicht mit einer Browsersitzung und nicht über `publicRoutes`.

| Route | Zweck |
|---|---|
| `GET tools` | Werkzeuge mit Bereich, Lesen/Schreiben, wirksamer Obergrenze, Beschreibung und Schema |
| `POST read` `{tool,args}` | ein lesendes Werkzeug ausführen (`read` des Werkzeugs) |
| `POST plan` `{tool,args}` | eine Änderung prüfen und in Worten beschreiben, ohne sie auszuführen (`plan`). Liefert Satz, Werte und eine Planmarke. Kyce zeigt das auf der Freigabekarte. |
| `POST do` `{tool,args,summary,approval}` | die Änderung ausführen. titand plant neu und schreibt nur, wenn das Ergebnis dem freigegebenen Plan gleicht (wie heute der Broker). Steht im Aktivitätsprotokoll mit der Herkunft „per Kyce“. |
| `POST model` | Chat mit dem freigegebenen Text- oder Bildmodell, gestreamt. titand setzt Modell, Kontext und Denkstufe. |
| `POST notify` | Mitteilung an die Geräte des Kontos |
| `GET events?after=<n>&wait=<s>` | JSON-Long-Poll (kein SSE): Meldungen des NAS, neue Mail, fällige Erinnerung, Entscheidung über eine Freigabe, Zustandswechsel beobachteter Home-Assistant-Entitäten |
| `GET/PUT watch` | Home-Assistant-Entitäten, deren Wechsel in `events` kommen (`{"entities":[…]}`, höchstens 50, Bereich „Zuhause“ mindestens Lesen) |
| `GET account` | Name, Rolle, Bereiche (Obergrenzen), `choices` (Wahl der Person je Bereich und Tätigkeit samt Obergrenze), Modelle, Freigaben, Version der Schnittstelle |

- **Werkzeuge:** Die Werkzeugschicht des heutigen Agenten bleibt: `personalModelTool` mit `read`, `plan` und `do`, die Zuordnung Werkzeug → Fähigkeit und die Toolboxen. Sie heißt künftig `agentTool`. Weg fallen Schleife, Chats, Aufträge, Speicher, Oberfläche und Push des Agenten. Die Fähigkeiten werden den Bereichen der Obergrenze zugeordnet. Die Werkzeuge kommen aus den heutigen Toolboxen. Der Go-Code wandert, statt neu geschrieben zu werden, in ein Paket `kyceapi`:
  - Dateien und Office (Katalog)
  - `search_all`
  - Mail (`agent_mail.go`, Zusammenfassung ohne Modell)
  - Kalender, Kontakte und Erinnerungen (`agent_pim*.go`, `agent_tasks.go`)
  - Notizen
  - Home Assistant und die NAS-Werkzeuge des Katalogs (nur Admin-Konten)
  - Überwachung (`metrics_*`, `smart_history`, `raid_status`, `container_health`)
  - `ping` und `speedtest`
- **Websuche und Seitenlesen über titand:** Die Suche des NAS (eigenes SearXNG, sonst DuckDuckGo vom NAS) ist besser als eine eigene. Deshalb sucht die Instanz über titand (`web_search`, `web_read`, `web_research`, Bereich „Internet“, ab Werk Lesen). Seiten liest titand nur im öffentlichen Internet, wie heute.
- **Im Container selbst:** Gedächtnis, Routinen und Pläne. Wetter und Fußball holt die Instanz über titand (`weather`, `football`), wie die Suche. Der Container erreicht weder Internet noch Heimnetz, nur titand (siehe „Grenzen › Netz“).
- **Versionierung:** `v1` bleibt kompatibel. Neue Felder kommen nur dazu, Breaking Changes gibt es nur als `v2` neben `v1`.

## Handy „Über TitanOS“

- Im Modus „Über TitanOS“ denkt die Instanz des Kontos. Chats, Agenten und Einstellungen liegen dort, nicht auf dem Handy. Das Handy zeigt dieselbe Seite und schickt ihre Befehle (`Kyce.call`) an die Instanz, statt sie im eigenen Kern auszuführen. Einen Spiegel gibt es nicht mehr.
- **Weg:** `POST /api/v1/kyce-app/phone/call` (Befehl, bis 24 MiB) und `GET /api/v1/kyce-app/phone/events?after=<n>&wait=<s>` (Long-Poll, höchstens 50 s) in titand (`kyce_app_phone.go`). titand leitet an `/titan/v1/phone/call` bzw. `/titan/v1/phone/events` der Instanz weiter, mit dem Proxy-Secret als Bearer, wie bei Home Assistant. Zurück gehen nur Status und JSON, keine Kopfzeilen der Instanz. Antworten sind auf 32 MiB begrenzt.
- **Wer:** nur eine Sitzung einer gekoppelten Kyce-App (`appdevices.KyceApp`) des Kontos selbst. Kein Browser, kein API-Token, nicht die TitanOS-App und keine Uhr (403 `kyce_phone_only`). Läuft die Instanz nicht, kommt 503 `kyce_not_running`. Weder Instanz-Token noch Proxy-Secret gelangen aufs Handy, und am App-Proxy gibt es keinen zweiten Zugang.
- **Eigenständig:** Das Handy nutzt keine dieser Routen. Seine Rechte stellt die Person in der App ein (dasselbe Modell aus Bereichen und Tätigkeiten).
- **Seit 1.93** (Inhaber 09.12.2026: die App je Konto wird zurückgenommen, der Rückbau folgt mit 1.94): Kyce für Android ab 0.25 läuft eigenständig und erreicht TitanOS nur über den MCP-Server mit einem persönlichen Token (`mcp`, `pim:read`, `pim:write`). Für dessen Kalender-, Kontakt-, Erinnerungs-, Mail- und Notizwerkzeuge gelten dieselben Rechte wie für eine Instanz (Obergrenze, Wahl der Person, Papierkorb, Tageslimit), ohne dass eine Instanz installiert sein muss; „Nachfragen“ heißt dort `confirm: true` des Handys statt einer Freigabe in TitanOS (`docs/MCP.md`).
- **Offen:** Die Fähigkeiten des Handys für die Instanz (Taschenlampe, Anrufe, Nachrichten) kommen als nächster Schritt über denselben Weg: Die Instanz stellt Aufträge in den Ereignisstrom, das Handy antwortet per `call`.

## Entscheidungen vom 07.12.2026

- **Wahl je Tätigkeit:** Die Person stellt je Bereich *Lesen, Ändern, Senden* (Mail, Einladungen) und *Löschen* einzeln auf Auto, Nachfragen oder Nie. Ab Werk gilt Auto für Lesen und Ändern, Nachfragen für Senden und Löschen.
- **Admin je Tätigkeit:** Die Obergrenze des Administrators gibt es auch je Tätigkeit. So lässt sich zum Beispiel „Senden: nie“ setzen, obwohl Ändern erlaubt ist.
- **Löschen** nur in den Papierkorb, nie endgültig. Mails und Dateien in Freigaben mit Papierkorb gehen dorthin. Was endgültig löschen würde (Mail aus dem Papierkorb, Freigabe ohne Papierkorb), lehnt titand ab. Termine, Kontakte und Erinnerungen haben keinen eigenen Papierkorb: bevor Kyce dort löscht (`calendar_delete`, `contacts_delete`, `tasks_delete`), legt titand eine Kopie unter `.titanos/kyce-trash/<konto>/` auf dem Systemdaten-Volume ab (0600, nie im Ordner der Instanz). Ohne Kopie keine Löschung. Die Kopien bleiben 30 Tage (höchstens 500 je Konto) und lassen sich unter Einstellungen › Kyce › „Von Kyce gelöscht“ zurückholen (`GET /api/v1/kyce-app/trash`, `POST /api/v1/kyce-app/trash/{id}/restore`, nur angemeldet im Browser, nicht mit dem Token der Instanz). Das Zurückholen prüft die Rechte am Kalender, an der Liste oder am Adressbuch erneut und überschreibt nichts, was inzwischen neu angelegt oder geändert wurde; bei einem einzelnen Termin einer Serie nur den Stand direkt nach der Löschung. Notizen kann Kyce nicht löschen.
- **Fremde Empfänger:** Eine Mail an jemanden, der weder Absender der beantworteten Mail ist noch in den Kontakten steht, wartet immer auf die Freigabe, auch bei Senden=Auto.
- **Nachrichten am Handy** (WhatsApp, SMS, Anrufe): Im Modus „Über TitanOS“ ist das ein eigener Bereich in TitanOS mit Lesen und Senden. Eigenständig regelt es die App.
- **Rechte am Handy:** Die Kyce-App hat dasselbe Rechtemodell: Bereich mal Tätigkeit, jeweils Auto, Nachfragen oder Nie. Gekoppelt kommt es aus TitanOS (`GET v1/account` mit `choices`). Die App zeigt es dann nur an und führt zu Einstellungen › Kyce in TitanOS. Eigenständig stellt man es in der App selbst ein, mit denselben Werten ab Werk.
- **Cloud-KI** mit NAS-Daten gibt es nur per Admin-Schalter je Konto, ab Werk aus.
- **HA Assist:** TitanOS bietet Home Assistant eine Assist-Schnittstelle und gibt die Sprachbefehle an die Kyce-Instanz des gewählten Kontos weiter (Einstellungen › Kyce › Home Assistant, ab Werk niemand). Vertrag: `POST http://<instanz>:8080/titan/v1/assist` mit `Authorization: Bearer <KYCE_PROXY_SECRET>`, Anfrage `{"text","from":"homeassistant"}`, Antwort `{"text"}`, Zeitlimit 45 s. Antwortet die Instanz nicht, sagt Assist das in einem gesprochenen Satz; der alte Agent springt nicht ein.
  - **Umgesetzt:** Die Ollama-Fassade liegt unter `/agent-ollama` (`api.AssistPath`) und antwortet auch auf dem einfachen HTTP-Port (`assistOverHTTP` in `cmd/titand`), weil die Ollama-Integration von Home Assistant ein eigenes Zertifikat oft nicht annimmt. Jede Anfrage braucht den Schlüssel aus Einstellungen › Kyce › Home Assistant als Bearer (`assistKey` in `/config/system/kyce-app.json`, Vergleich in konstanter Zeit, sonst 401). Die Seite zeigt Adresse und Schlüssel nur Administratoren und erst auf Klick; „Neuer Schlüssel“ fragt vorher, weil der alte sofort nicht mehr gilt. Beim ersten Start von 1.92 übernimmt titand Konto und Schlüssel aus den Einstellungen des alten Agenten (`homeassistant.assistAs`/`assistKey` in `system/agent.json`), wenn dort Assist an war. Home Assistant braucht dann keinen neuen Schlüssel.
- **Ein Release:** Alles kommt auf einmal: Kyce-App, Server-Image, Entfernen von altem Agent, Nod und Altdaten. Der allgemeine Schutz gegen ändernde Anfragen von App-Subdomains besteht schon: `http.CrossOriginProtection` liegt vor allen Routen (`api.go`) und lehnt `Sec-Fetch-Site: same-site` ebenso ab wie fremde Seiten (`TestSameSitePagesChangeNothing`). Die Kyce-Personenrouten verlangen zusätzlich einen passenden `Origin` (`kyceFromTitanOS`).

## Grenzen

- **Ereignisse:** `GET v1/events?after=<n>&wait=<s>` liefert die Meldungen des NAS (an das Konto gerichtete bei „Benachrichtigungen“, die des ganzen NAS bei „NAS ansehen“), aus einem Ringpuffer im RAM (1000). Darauf baut Kyce Überwachung, Routinen auf Ereignisse, Vorausschau und Rückblick. Dazu kommen neue Mail, fällige Kalender-Erinnerungen, Entscheidungen über Freigaben und Zustandswechsel von Home Assistant, jeweils nur mit dem Lesen-Recht ihres Bereichs.
- **Netz:** Die Instanz braucht weder Heimnetz noch Internet. Wetter, Fußball, Suche und Seitenlesen laufen über titand.
  - **Aufbau:** titand legt je Instanz selbst ein internes Docker-Netz `titanos-kyce-<id>` an (`--internal`, Bridge `tky<id>`, Label `titanos.kyce`) und liest dessen Gateway. Im Compose ist das Netz `external`. `extra_hosts` lässt `titand.kyce.local` (`kyceapp.TitanName`, nie per DNS aufgelöst) auf dieses Gateway zeigen. `KYCE_TITAN_URL` ist `https://titand.kyce.local[:Port]`. Für genau diesen Namen zeigt titand immer ein Zertifikat der TitanOS-Zertifizierungsstelle (`tlscert.Manager.Internal`, `tls/ca-leaf-internal.pem`), auch wenn die Weboberfläche ein Zertifikat von Let's Encrypt oder ein eigenes nutzt. Die Instanz vertraut nur dieser Stelle (`/etc/titanos/ca.pem`, schreibgeschützt eingebunden). Den Container erreicht der Proxy über dessen Adresse im Netz, weil ein internes Netz keine Ports veröffentlicht.
  - **Gemessen** am 07.12.2026 auf der Entwicklungs-VM (Docker 29.1.3, nicht auf TitanOS mit Debians Docker 26) mit einem Wegwerf-Container in einem `--internal`-Netz (`cap_drop ALL`, `no-new-privileges`, UID 1000, `read_only`):
    - `host-gateway` zeigt auf `docker0` (172.17.0.1). Aus dem internen Netz ist es nicht erreichbar („Network unreachable“). Deshalb nimmt titand das Gateway des eigenen Netzes.
    - Das Gateway des eigenen Netzes (172.18.0.1) ist erreichbar. Erreichbar ist damit jeder Dienst des Hosts, der auf allen Adressen lauscht: Ein Testdienst auf 0.0.0.0 antwortete, und SSH (Port 22) war offen.
    - Nicht erreichbar waren: die LAN-Adresse des Hosts, der Router (192.168.178.1), die Tailscale-Adresse, das Internet (1.1.1.1:443) und Container in anderen Docker-Netzen. Ein auf 0.0.0.0 veröffentlichter Port eines anderen Containers lief über das Gateway in eine Zeitüberschreitung.
    - DNS gibt es im Container nicht (nur `extra_hosts`).
    - Ein Port, den der Container auf 127.0.0.1 veröffentlicht, ist vom Host nicht erreichbar. Die Adresse des Containers ist es.
  - **Erreichte Abschottung:** Ohne weitere Regel kommt der Container nur an die Dienste des NAS selbst, nicht ins Heimnetz und nicht ins Internet. Damit es nur titand ist, lädt titand die nft-Tabelle `titanos_kyce` (`kyceapp/guard.go`, unabhängig von der Firewall). Von den Bridges `tky*` nimmt der Host nur Antworten an und neue Verbindungen auf den HTTPS-Port von titand; weitergeleitet wird nichts. Ohne geladene Regel startet keine Instanz, und laufende werden angehalten (alle 15 Sekunden erneut geladen). Die Regel ist nur als Skripttext getestet. Auf der VM konnte sie ohne root nicht geladen werden; gemessen wurde ohne sie.
  - **Firewall:** Ist die Firewall von TitanOS an, prüft sie Anfragen aus den Docker-Netzen zusätzlich. Ob sie den HTTPS-Port aus `tky*` durchlässt, ist auf echter Hardware noch zu prüfen.
- **Verwalter:** Was umgesetzt ist, steht oben unter „Instanz je Konto › Umgesetzt“.
  - **Geprüft** mit Go-Tests und Docker-Fake (`kyceapp/manager_test.go`): Token, Pinnen des Digests samt neuem Token bei neuem Digest, gleiches Token vor und nach dem Veröffentlichen und nach einem Neustart, Entfernen ohne Docker, Compose, `Lookup`, Not-Aus auch nach einem Neustart, Widerruf beim Sperren, Entfernen, gelöschte und neu angelegte Konten, falsches Image. Dazu `api/kyce_app_manage_test.go` (Rechte, Herkunft, Token, Not-Aus der Person) und `appproxy` `TestKycePersonalStrict` (Pass, kein MCP, keine Cookies, kein `/api/v1` von titand).
  - **Nicht geprüft:** echtes Docker mit dem Verwalter (das Image `kyce-server` gibt es noch nicht), die nft-Regel auf dem NAS, Ruhe-RAM und Plattenbedarf, die Fernansicht bzw. das Fenster mit der Instanz.
  - **Offen:** keine Prüfung des Plattenplatzes; keine Anzeige von RAM-Verbrauch; Fenster und Fernansicht (`viewer.Personal`) kennen die Instanz noch nicht.

## Was aus TitanOS verschwindet

In derselben Version, in der die Schnittstelle kommt:

- **Code (erledigt):** der persönliche Agent mit allen Routen `/api/v1/personal-agent/*`, `/api/v1/agent/*` und der Seite `/agent`, die Reste des archivierten Agenten und der Kyce-Spiegel `/api/v1/kyce/*` mit `Portal.svelte` und `Devices.svelte`. Geblieben ist nur die Werkzeugschicht, die `v1` braucht (`personalModelTools`, Toolboxen, Freigabe-Prüfung), dazu `GET /api/v1/users/{name}/account-data` (vorher `agent-data`) für die Frage vor dem Löschen eines Kontos, jetzt nur mit Mailkonten, Terminen, Kontakten und Erinnerungen. Der Dienst `titanos-agent.service` des Systemabbilds startet `titand -personal-agent-worker` weiter; der Schalter bleibt deshalb und wartet nur, bis er gestoppt wird (fällt mit dem nächsten vollen Release weg). Die Uhr hat keine Agent-Routen mehr. Der Ransomware-Wächter sperrte Freigaben über den Agenten; diese Sperre gilt nicht mehr, eine gesperrte Freigabe öffnet man im normalen Formular wieder.
- **Daten:** Schritt „agent“ von `internal/retire`, sieben Tage nach der Bestätigung (wie der Schritt „nod“): `.titanos/agent` und `.titanos/agent-v2` auf jedem Daten-Volume (Chats, Gedächtnis, Freigaben, Zeitpläne, versiegeltes Archiv des Spiegels) und auf dem Stick `system/agent-buddy.json`, `system/agent-photos.key`, `system/agent-volume.json`, `system/personal-agent-resource-epoch.json` sowie je Konto `assist-consent.json`, `personal-agent-epoch.json` und `kyce-archive-*.key`. Fehlt ein Volume (gesperrt, nicht eingebunden), bleibt der Schritt offen und versucht es stündlich nur auf den Volumes; der Stick wird dabei nur einmal gelesen. **Bleiben:** die Freigabe „KI-Agent“ mit Chats als Markdown, Dokumenten und Notizen (gehört der Person, Datenregel), `.titanos/agent-old` (kann Kopien dieser Freigabe aus einem Umzug enthalten), `system/agent.json` sowie Websuche und Speedtest-Server (`system/personal-agent-web.json`), die Kyces Werkzeuge weiter nutzen, und `.titanos/kyce-trash`. Die Release-Notiz sagt das deutlich.
- **Nod je Konto** ist raus (Inhaber 07.12.2026, erledigt): Code, Oberfläche, Images-Workflow, `build/nod`, `scripts/nod`, `docs/NOD.md`. Die Altdaten nimmt `internal/retire` (Schritt „nod“): sieben Tage, nachdem das System und die App bestätigt sind (kein Update auf Probe), entfernt titand die Container mit dem Label `titanos.nod`, ihre Netze und Images, die MCP-Tokens der Nods, `<Docker-Volume>/.titanos/nod` und `/config/nod`. Bis dahin bleibt ein Rückfall auf 1.91 mit Daten möglich. Fortschritt in `/config/system/retired.json`. Docker zeigt Nod-Container bis dahin weiter nicht als Apps (`docker.NodLabel`).
- **Bleiben:** der MCP-Server für externe Clients, die Office-Erzeugung, die Sprach-Apps.
- **Rückweg:** Innerhalb der sieben Tage findet ein Rückfall auf 1.91 alle Daten von Agent und Nod. Danach startet 1.91 mit einem leeren Agenten. Das wurde hingenommen, weil es nur den Inhaber betrifft.

## Kyce-Seite

- **Neues Modul `:core`** (reines Java, ohne Android): agent/, router/ und die titan-Logik ohne Android. Der Speicher liegt hinter einer Schnittstelle: auf dem Handy die heutige SQLite-Implementierung, auf dem Server SQLite über JDBC.
- **Modul `:server`:** HTTP-Server mit der Kyce-Oberfläche (die gemeinsamen Assets) und der Geräte-Kopplung für das Handy, gebaut als Image `kyce-server`.
- **Handy:** Das Handy koppelt sich mit der eigenen NAS-Instanz über den App-Namen der Instanz und ein Gerätetoken der Instanz und gleicht Chats, Agenten und Einstellungen ab. Handy-Fähigkeiten (WhatsApp, SMS, Benachrichtigungen, Gerät) bleiben auf dem Handy, und die Instanz ruft sie dort auf.
- **Zwei Betriebsarten auf dem Handy** (Inhaber 07.12.2026). Man wählt sie beim ersten Start und jederzeit unter Einstellungen.
  - **Über TitanOS:** Das Handy koppelt sich mit der Instanz seines Kontos. Chats, Agenten, Routinen und Einstellungen liegen auf der Instanz, die Modelle bestimmt der Administrator. Das Handy liefert seine Fähigkeiten zu (WhatsApp, SMS, Benachrichtigungen, Kalender, Gerät, Ort) und zeigt dieselben Chats wie das Fenster in TitanOS. Ist das NAS nicht erreichbar, sagt Kyce das. Es fällt nur dann auf das Modell auf dem Gerät zurück, wenn die Person das unter Einstellungen erlaubt.
  - **Eigenständig:** Kyce läuft wie heute nur auf dem Handy: Modell auf dem Gerät oder ein selbst gewählter Server, Zustand nur auf dem Handy, keine Kopplung nötig. Alles muss ohne TitanOS gehen, auch die Websuche, die Nachrichtenquellen, Wetter und Fußball. Das Handy sucht dann selbst. Ist es gekoppelt, sucht es bevorzugt über TitanOS und nimmt die eigene Suche nur, wenn TitanOS nicht erreichbar ist (beides bleibt nutzbar).
  - Wechselt man die Betriebsart, bleibt der Zustand der anderen Art erhalten. Es wird nichts vermischt.
- **TitanOS-Look:** Im Fenster lädt die Oberfläche die Theme-Variablen von TitanOS (Glas, Zurück auf jeder Unterseite, Not-Aus als Gefahrknopf). Auf dem Handy bleibt der Kyce-Look.

## Reihenfolge

1. **Kyce 0.23** (Handy, fertige Fehlerbehebungen) und **TitanOS 1.91** veröffentlichen.
2. **Kyce:** `:core` herauslösen, danach `:server` mit Image, gemessen im Container.
3. **TitanOS 1.92:**
   - Instanzen je Konto
   - Schnittstelle `kyce-app/v1`
   - Rechte-Obergrenzen
   - Proxy und Fenster
   - Entfernen des alten Agenten samt Datenlauf
   - UI-Test `test-ui-192.mjs` ersetzt `test-ui-personal-agent.mjs`
4. **Kyce 0.24:** Server-Image im Katalog, Handy koppelt mit der Instanz.
5. Danach Stufe 1 auf dieser Grundlage: Rechner, Übersetzen, Routinen, Daumen runter, Dokumente.

## Übernahme: alles, was der alte Agent konnte (Besitzer 07.12.2026: „Alles kann Kyce“)

Bestand vom 07.12.2026 (Grundlage: die Dateien `personal_*`, `agent_*`, `kyce*` und die Kyce-App). Der alte Agent wird erst gelöscht, wenn alles hier erledigt ist.

1. **v1-Werkzeuge ergänzen:**
   - Erledigt: `activity_log`, `monitoring_history`, `capacity_forecast` und `nvr_events` (nur Besitzer und Administratoren). Antworten im Mail-Verlauf gehen schon mit `mail_send` und `reply`. Word, Excel, PowerPoint und PDF legt `file_write` mit `format` an, Ändern geht über `document_edit`.
   - Erledigt außerdem: `calendar_invite` (Einladen und Absagen als Mail mit termin.ics; zum Senden braucht die Instanz zusätzlich „Mail: Schreiben“).
   - Offen: PDF zusammenführen, Lesen von Mail-Anhängen (PDF), Fotos (Immich), HA-Automationen, HA-Skripte, HA-Statistik, `mail_digest` mit Cursor.
2. **Ereignis-Strom ausbauen:** erledigt: Meldungen des NAS, neue Mail im Posteingang (`mail_new` mit Postfach, uid, Absender, Betreff; Bereich Mail). Ebenfalls erledigt: fällige Kalender-Erinnerung (`calendar_reminder` mit Id für `calendar_search`, Beginn und Ort; Bereich Kalender, unabhängig davon, ob die Person sich Erinnerungen pushen lässt) und die Entscheidung der Person über eine Freigabe (`approval_approved`/`approval_denied` mit `approval`). Alarme der Überwachung kommen als Meldungen des NAS (Quelle nas). Ebenfalls erledigt: Home Assistant. Die Instanz meldet mit `PUT v1/watch` bis zu 50 Entitäten an; titand folgt ihnen mit seinem Beobachter auf der ersten Verbindung (`SetWatchedFor("kyce:<konto>")`) und stellt jeden Wechsel als `ha_state` (Quelle `home`, mit `entity`, `previous`, `state`) für die Konten in den Strom, die die Entität beobachten und im Bereich „Zuhause“ lesen dürfen. Die Listen stehen nur im RAM; nach einem Neustart von titand fängt die Zählung neu an, und die Instanz schickt ihre Liste erneut.
3. **Von TitanOS zur Instanz weiterleiten:**
   - Seitenleisten in Mail, Kalender, Kontakte und Notizen, mit Entwürfen
   - Office-Übergabe, „Mit Kyce öffnen“ im Dateimanager
   - „Kyce fragen“ in der Glocke, Widget mit Status
   - Das Antworten im Mail-Schreiben läuft heute über einen Agent-Auftrag und muss vorher nach T-Mail selbst.
4. **Dienste, die ohne Agent in titand bleiben:**
   - Messwerte im Minutentakt und die Regel-Engine (Hysterese, Abkühlzeit), deren Alarme in den Strom gehen
   - Piper und Whisper für die Instanz
   - Office-Erzeugung
   - HA Assist (Ollama-Fassade, die an die Instanz weiterleitet): erledigt
   - Admin-Schalter „externe KI mit NAS-Daten“
5. **Verwaltung der Instanz:**
   - Not-Aus mit Route und Oberfläche
   - Protokoll mit Lesezugriffen, Ablehnungen und Hash-Kette
   - Tageslimit für gesendete Mails: erledigt, höchstens 100 Mails und Einladungen je Konto und Tag (`kyce_mail_limit`, 429), gezählt im RAM wie die Mitteilungen (30 am Tag)
   - Oberflächen für Rechte, eigene Wahl, Freigaben und die Stufen je Freigabe
6. **In Kyce bauen:**
   - alle Wiederholungsarten von Aufgaben, Lauf-Journal mit Eskalation, Vorlagen, Skills, Überwachungsregeln
   - Belegprüfung, Zusammenfassen langer Chats, Dokumenten-Gedächtnis mit Fristen, Medien
   - Ruhezeiten und Push-Bündelung, kein Push bei offenem Fenster
7. **Alten Spiegel `/api/v1/kyce/*` ersetzen:** Das Handy koppelt mit der Instanz statt mit titand. Das betrifft Aufträge ans Handy, Chat-Abgleich und Modell.

Entfällt:
- Clusterknoten im Agenten
- Snapshot vor Änderungen
- Gedächtnis-Spiegel

Ransomware-Wächter und Notfallhandbuch sind NAS-Funktionen. Sie laufen heute nicht und kommen, wenn gewünscht, als eigene TitanOS-Funktion.

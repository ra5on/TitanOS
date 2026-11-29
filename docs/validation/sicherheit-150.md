# Sicherheitsdurchsicht 1.50 – Agenten mit geteilten Sammlungen, Ping und Speedtest

Gegenstand: (1) der eingebaute KI-Agent und der persönliche Agent sehen seit 1.50 Kalender, Erinnerungs-Listen und Adressbücher, die andere Konten mit der Person geteilt haben (Entscheidung des Inhabers vom 29.11.2026, PLAN §133 Ende; `docs/AGENT-PERSOENLICH.md` „Geteilte Kalender, Listen und Adressbücher (seit 1.50)“); (2) Ping und Speedtest des persönlichen Agenten (PLAN §137). Ergänzt `docs/validation/sicherheit-149.md`: dort galt Punkt 5 „Agenten nur eigene Daten“; er ist durch Punkt 1 unten ersetzt. Erster Durchgang nach dem Bau gegen den Unterschied des Zweigs `feat/150-ping-speedtest` zu 1.49; ein zweiter, unabhängiger Durchgang folgt unten („Zweite Durchsicht“).

## Bedrohungsbild

- Ein Agent (Modell, Mail-Inhalt, Webseite) will mehr lesen oder schreiben als die Person: fremde, nicht geteilte Sammlungen, die Pfade des Besitzers, eine nur zum Ansehen geteilte Sammlung beschreiben, Aktionen des Besitzers (Umbenennen, Löschen, Teilen).
- Eine Freigabe endet, während der Agent schreibt.
- Ein Modell schmuggelt über Ping oder Speedtest Daten nach außen (DNS-Namen, Adressen, Anfragekörper) oder bringt titand zu einem Programmaufruf mit fremden Argumenten.
- Ein Speedtest füllt die Leitung ohne Ende oder mehrfach gleichzeitig.

## Bestätigt

1. **Agenten mit den Rechten der Person, nie mehr.** Jede Sammlung eines Werkzeugs geht durch `store.Resolve` mit dem Konto der Person (`agent_pim_shared.go`: `pimCols`, `pimResolve`); Listen nennen nach den eigenen genau die Freigaben dieses Kontos (`SharedRefs`).
   - Nicht geteilte Sammlungen anderer und die Pfade des Besitzers (`cal:arbeit/…` statt der Freigabe-Id) sind für das Werkzeug „nicht da“ (`TestAgentSharedCalendars`).
   - „Ansehen“: `calendar_create|update|delete`, `contacts_update|delete`, `tasks_*` und die Fähigkeiten `calendar.create`, `contacts.create`, `reminders.create` lehnen ab, bevor eine Vorschau entsteht, mit klarer Antwort an das Modell (`pimReadOnly`). Entwürfe (`calendarUpdateDraft`, `contactDraft`) prüfen dasselbe.
   - „Ansehen und bearbeiten“: geschrieben wird in die Sammlung des Besitzers, jedes Schreiben mit `store.Guard` unter der Sperre der Sammlung (`PutOptions.BeforeCommit`, `DeleteObjectGuarded`); beim persönlichen Agenten zusätzlich mit erneuter Auflösung und `pa.CheckConsent` beim Ausführen nach der Freigabe.
   - Ende des Teilens wirkt sofort, auch für einen schon geplanten Schritt (`TestAgentSharedCalendars`: Schreiben und Lesen danach scheitern).
   - Aktionen nur des Besitzers haben keine Werkzeuge; käme `ErrOwnerOnly` doch, nennt das Werkzeug den Besitzer.
   - Die Rechte des Agenten gelten zusätzlich: eine Änderung fragt weiter nach den Regeln von 1.45, Löschen bleibt sensibel.
   - Neu angelegte Kontakte gehen weiter ins eigene Adressbuch; Geburtstage, Dubletten, Vorschläge und Quellen aus der Auswahl bleiben bei eigenen Sammlungen.
2. **Ping ohne Einschleusen.** `nettest.Host` lässt nur eine IP-Adresse oder einen Namen aus Buchstaben, Ziffern und Bindestrichen zu, nie mit „-“ am Anfang, keine Zone, keine Multicast-, Broadcast- oder unbestimmte Adresse (`TestHost`: `-c 100 x`, `$(id)`, `x;rm`, URL …). Der Name wird in Go aufgelöst; an das System-`ping` geht nur das von `netip` ausgegebene Adressliteral als letztes Argument einer festen Liste, ohne Shell, mit `LC_ALL=C`, festem `PATH` und Zeitgrenze (`exec.CommandContext`, 10 s). Inhalt der Pakete fest.
3. **Keine Daten hinaus über Ping.** Ein Host, den die Person im Chat geschrieben hat (ganzes Wort, `personalHostSaid`), läuft gleich; nach gelesenen Kontodaten fragt ein vom Modell gebildeter Host nach „Internet auch nach gelesenen Daten“ (ab Werk Karte, „Nie“ lehnt ab) – wie `web_read` (`TestPersonalAgentPingAfterPrivateData`). Wörter aus Webseiten zählen nicht als Worte der Person.
4. **Speedtest ohne freies Argument.** Nur `cloudflare` oder `own` (die Adresse setzt ein Besitzer oder Administrator, `PUT /personal-agent/web`, `browserOnly`, geprüft: http/https, Host, kein Login, kein `?`/`#`). Anfragen ohne Proxy, Kompression, Weiterleitung und Cookies, User-Agent „TitanOS“, Upload aus festen Füllbytes. Die öffentliche Adresse des NAS wird nicht abgefragt (`getIP` nie, Kopf `cf-meta-ip` nie gelesen).
5. **Begrenzt.** Ein Speedtest je NAS (`TryLock`, sonst Hinweis), höchstens 45 s und 86 MB herunter / 41 MB hoch, jede Antwort mit `LimitReader`; höchstens vier Pings gleichzeitig, je 4 Pakete in 10 s (`TestMeasureBounded`, `TestMeasureBusy`).
6. **Nur für die Verwaltung.** Ping und Speedtest sind Fähigkeiten des NAS (`nas.network.*`): Benutzer ohne Verwaltung bekommen sie nicht (`TestPersonalAgentNetRights`).

7. **Wer die Werkzeugkiste noch nutzt.** Dieselben PIM-Werkzeuge laufen auch für Home Assistant Assist mit dem Konto der Person. Assist bleibt bei den eigenen Sammlungen (zweite Durchsicht, M1). Erinnerungs-Hinweise, Push und die Android-App bleiben ebenfalls eigen.
8. **Quellen aus der Auswahl.** Öffnet die Person den Agenten an einem Termin, Kontakt oder einer Erinnerung einer geteilten Sammlung (`calendar.read`, `contacts.read`, `reminders.read`, `calendar.free`), löst der Broker die Id mit Leserechten auf (`TestPersonalAgentSharedSources`); eine nicht geteilte fremde Sammlung bleibt unerreichbar. Einladen und Absagen gehen nur aus eigenen Kalendern und sagen das.

## Grenzen

- Das eigene ICMP-Socket als root und ein echter LibreSpeed-Server sind nicht geprüft; geprüft sind das System-`ping` und Cloudflare vom Entwicklungsrechner (`docs/AGENT-PERSOENLICH.md`).
- Ein Ping ins Heimnetz zeigt, welche Geräte antworten; das ist gewollt und nur Besitzern und Administratoren erlaubt.

## Zweite Durchsicht (unabhängig, 29.11.2026)

Ein eigener Durchgang mit frischem Blick gegen den ganzen Zweig fand keinen kritischen und keinen hohen Fund, zwei mittlere, vier niedrige und drei Hinweise. Alle sind behoben und mit Tests belegt.

| Nr. | Stufe | Fund | Behoben |
|---|---|---|---|
| M1 | mittel | Home Assistant Assist sah über dieselben Werkzeuge auch die mit dem Konto geteilten Sammlungen. Seine Zustimmung von 1.11 deckt nur die eigenen Daten des Kontos, und die Entscheidung des Inhabers nannte nur die beiden Agenten. | `agentToolbox.pimShared()` ist falsch, sobald Assist handelt (`assistActing`). `pimCols`, `contactsSearch`, `pimResolve` und `tasksService` lassen Freigaben dann aus; eine Freigabe-Id ist für Assist „nicht da“ (`TestAssistSeesNoSharedCollections`). |
| M2 | mittel | `personalTaskInto` nahm den letzten Treffer eines Namens: Eine geteilte Liste gleichen Namens ersetzte die eigene Liste der Person. | Gemeinsame Regel `pimPick`: zuerst die Id; ein bloßer Name trifft nur eigene Sammlungen (der erste gewinnt); eine geteilte nur über die genaue Form „Name (von besitzer)“, verglichen mit dem Besitzer der Freigabe; zwei solche Treffer werden mit klarer Antwort abgelehnt (`TestAgentSharedNamesCannotSpoof`). |
| L3 | niedrig | `tasks_update` konnte eine Erinnerung in eine fremde Liste verschieben. Die Karte sagte nur „Erinnerung ändern: …“ und nannte die Liste als UUID. | Die Karte nennt das Ziel („→ verschieben nach Einkauf (von anna)“). Ein Verschieben in eine fremde Liste oder aus ihr heraus wartet immer auf die Person, auch bei „Auto“ (`TestAgentTaskMoveIntoSharedList`). `tasks_create` nennt die Liste ebenfalls. |
| L4 | niedrig | Pings galten immer als neutral. Nach Webinhalten konnte das Modell so das Heimnetz abtasten und danach über DNS-Namen etwas hinaustragen. | Ein Ping ins Heimnetz (privat, Loopback, Link-local, ULA, CGNAT/Tailscale `100.64.0.0/10`, `nettest.Public`), ohne Adresse, ohne Antwort oder mit Fehler macht den Chat „privat“, auch auf dem Weg mit Karte. Hat der Chat irgendetwas gelesen, auch nur das Web, pingt ein vom Modell gebildeter Host nur nach „Internet auch nach gelesenen Daten“ (`TestPersonalAgentPingMarksHomeNetwork`). |
| L5 | niedrig | Kein Abstand zwischen Speedtests. Der Zwischenspeicher hing an Name und Argumenten: `{}`, `cloudflare` und `own` ergaben drei Tests in einer Antwort (bis etwa 380 MB). | Höchstens ein Speedtest je Antwort, gleich welche Argumente. Auf dem NAS höchstens einer alle 10 Minuten (`personalSpeedOnce`): Derselbe Server bekommt das letzte Ergebnis noch einmal, als „wiederverwendet“ mit der Uhrzeit, auch auf der Karte. Ein anderer Server muss bis zum genannten Zeitpunkt warten (`TestPersonalAgentSpeedtestOncePerGap`). |
| L6 | niedrig | `pimColMatch` und `calendar_free` erkannten geteilte Kalender schon am bloßen Namen. Ein Teilender konnte einen Kalender „Familie (von anna)“ nennen und so einen fremden vortäuschen. | Dieselbe Regel `pimPick` für `calendar_search`, `calendar_free`, `calendar_create` und das Ziel eigener Fähigkeiten. Getestet: Ein Kalender von carl namens „Familie (von anna)“ wird nie als annas gewählt, ein bloßer Name trifft keine Freigabe (`TestAgentSharedNamesCannotSpoof`). |
| Hinweis | – | `nettest.Host` nahm Einzelbezeichnungen wie `0x7f000001` an. `usable()` prüfte IPv4 in IPv6-Form nicht, und `x.x.x.255` ging durch. Der Fehlertext des Speedtests reichte die Adresse des eigenen Servers an das Modell weiter. | Eine letzte Bezeichnung als Hex-Zahl wird abgelehnt (dezimale und oktale Zahlen waren es schon). Adressen werden vor den Prüfungen entpackt, `x.x.x.255` wird abgelehnt (`TestHost`, `TestPublic`). Der Fehlertext ist neutral, ohne Adresse und ohne Fehlerdetails (geprüft in `TestPersonalAgentSpeedtestOncePerGap`). |


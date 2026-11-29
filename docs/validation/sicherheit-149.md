# Sicherheitsdurchsicht 1.49 – Teilen zwischen Konten

Gegenstand: Kalender, Erinnerungs-Listen und das Adressbuch mit anderen Konten teilen (PLAN 133, Entscheidungen des Inhabers vom 29.11.2026; `docs/KALENDER.md` „Teilen zwischen Konten (1.49)“). Geprüft wurde der ganze Unterschied des Zweigs `feat/149-teilen` zu 1.48 in einem eigenen Durchgang nach dem Bau, mit frischem Blick (ohne die Annahmen des Baus) gegen neun Eigenschaften. Danach wurden die Funde behoben und die Prüfungen wiederholt.

## Bedrohungsbild

- Ein Konto (Rolle Benutzer genügt) will Daten eines anderen lesen oder ändern: über fremde Ids, über die Pfade des Besitzers, über Ids einer anderen Art (Kalender gegen Erinnerungs-Liste), über die Web-API, CalDAV/CardDAV, den KI-Agenten oder eine Sicherung.
- Ein Empfänger mit „Ansehen“ will schreiben, umbenennen, löschen oder weiter teilen.
- Ein Konto wird gelöscht und unter gleichem Namen neu angelegt; es darf nichts erben.
- Eine Freigabe endet, während eine Anfrage noch läuft.
- Ein Lesefehler der Platte darf keine Freigabe beenden: iOS würde sonst seine Kopie löschen.

## Bestätigt

1. **Nur eigene oder ausdrücklich geteilte Sammlungen.** Freigaben werden je Betrachter und Art nachgeschlagen (`byID[viewer]`).
   - Eine fremde Freigabe-Id, eine Id der anderen Art und der Pfad des Besitzers ergeben `404`, nie `403`.
   - Der Pfad-Teil `/caldav/<konto>/` muss das angemeldete Konto sein.
   - Ein eigener Name, der Id einer Freigabe ist, wird nicht angelegt (`grantIDUsed`, DAV `405`).
2. **„Ansehen“ schreibt nie.**
   - Web-API: Termine, Erinnerungen, Kontakte und Bilder antworten `403 pimshare_read_only`.
   - Import, Gruppen und Zusammenführen erreichen nur eigene Sammlungen.
   - DAV: `PUT`/`DELETE` antworten `403` mit `DAV:need-privileges`, `PROPPATCH` `403` je Eigenschaft, `MOVE`/`COPY` `403`.
   - Jedes Schreiben prüft die Freigabe noch einmal unter der Sperre der Sammlung (`Guard` in `PutOptions.BeforeCommit`, `DeleteObjectGuarded`). `SetShares` ändert die Freigaben unter derselben Sperre. Teilen beenden und ein laufendes Schreiben kommen so nicht durcheinander (`TestShareGuardUnderLock`).
3. **Nur der Besitzer** benennt um, färbt, löscht und teilt (`403 pimshare_owner_only`). `DELETE` eines Empfängers (Web und DAV) entfernt nur seine eigene Freigabe.
4. **Ende sofort.** Die Anlegezeiten von Besitzer und Empfänger werden bei jeder Anfrage verglichen (`grantValid`).
   - `ForgetUser` räumt den Index und die Dateien der anderen Besitzer auf.
   - Eine gelöschte Sammlung nimmt ihre Freigaben mit.
   - Der Live-Strom meldet „weg“.
   - Ein neues Konto gleichen Namens erbt nichts (`TestShareSurvivesRestartAndBindsAccounts`).
5. **Agenten nur eigene Daten.** `shared` wird nur in `pimDataArea.register` gesetzt. Agent, persönlicher Agent, Erinnerungs-Hinweise, Android-App und die Erinnerungs-Werkzeuge (`tasks.Service` ohne `Shared`) lösen keine Freigabe auf (`TestShareAgentOwnOnly`).
   - **Nachtrag 1.50:** Für die Agenten ersetzt durch `docs/validation/sicherheit-150.md` Punkt 1 – ihre Werkzeuge lösen Freigaben mit den Rechten der Person auf (Entscheidung des Inhabers vom 29.11.2026); der Bereich `pimDataArea` ohne `shared` bleibt eigen (`TestShareAgentArea`), Erinnerungs-Hinweise und Android-App unverändert.
6. **Sicherungen.** `WriteArchive` und `ArchiveCollections` nehmen nur eigene Sammlungen; eine Wiederherstellung schreibt nie `shares.json`. Die Sicherung des Sticks sichert `.titanos` nicht.
7. **Dateien und Sperren.**
   - Reihenfolge der Sperren: Sammlung → `shareMu`; Mitteilungen erst nach dem Freigeben.
   - Grenzen: höchstens 100 Konten je Sammlung, `shares.json` höchstens 256 KiB.
   - Eine Datei, die einen anderen Besitzer nennt, gibt nichts frei.
   - Einträge enden auf `.ics`/`.vcf`, `shares.json` ist über DAV nicht erreichbar.
   - Das Journal nennt nur Konto- und Sammlungs-Ids.
8. **Neue Routen:** alle `user` + `clusterLocal` + `browserOnly`, unter `CrossOriginProtection`, nicht in `publicRoutes`, kein MCP-Werkzeug (`TestCalendarRouteRights`, `TestContactRouteRights`, `TestPIMDataRouteRights`, `TestPIMDataCrossSite` mit den neuen Routen). `share-accounts` nennt nur Namen.

## Funde und Behebung

| Nr. | Schwere | Fund | Behoben |
|---|---|---|---|
| T-1 | mittel | Ein Lesefehler (EIO, EACCES) an `shares.json` oder `owner.json` beim ersten Lesen galt als „nicht geteilt“ und blieb bis zum Neustart. iOS hätte den geteilten Kalender gelöscht, der Besitzer sah „nicht geteilt“. | Nur eine kaputte oder zu große Datei gibt nichts frei. Ein Fehler des Dateisystems lässt das Lesen scheitern (`503`), nichts wird gemerkt, die nächste Anfrage liest neu (`ioError`, `TestShareIOErrorIsNoEnd`). |
| T-2 | gering | Freigaben „Ansehen und bearbeiten“ melden `DAV:write`, das laut RFC 3744 auch `write-properties` umfasst; `PROPPATCH` ist aber `403`. | Bewusst so gelassen: iOS zeigt eine Sammlung ohne `DAV:write` nur zum Lesen (Erfahrung aus 1.11, `props.go`). Name, Farbe und Reihenfolge bleiben beim Besitzer; ein Farbwechsel am iPhone des Empfängers wird abgelehnt. In `docs/KALENDER.md` vermerkt. |
| T-3 | gering | Eine Änderung der Rechte änderte weder ctag noch ETag: iPhone und Seite behielten den alten Stand, Schreiben scheiterte wiederholt. | Der ctag einer geteilten Sammlung trägt die Rechte (`…~r`, `…~w`, `sharedCTag`). Zuhause, Liste und Live-Strom sehen die Änderung. |
| T-4 | gering | Laufende Antworten (Multiget, sync-collection, Export als `.ics`/`.vcf`) liefen nach dem Ende der Freigabe weiter. | Jeder Eintrag prüft die Freigabe (`Check`). Vor dem Beginn kommt `404`, danach bricht die Antwort ab. |
| T-5 | gering | Ein Ordner eines Kontos, der nicht lesbar ist, lässt das Lesen aller Freigaben dieser Art scheitern (`503` für alle). | Bewusst so: lieber `503` als eine Freigabe, die verschwindet (siehe T-1). Das betrifft nur einen Plattenfehler im Ordner des Systemdaten-Volumes, den das Journal ohnehin meldet. |
| T-6 | gering | Keine Zustimmung des Empfängers; erneutes Teilen hebt „Entfernen“ auf; keine Grenze für empfangene Freigaben. | Entscheidung des Inhabers: Teilen mit einzelnen Konten ohne Annahme. Begrenzt durch die 50 Sammlungen je Besitzer und Art und die Zahl der Konten. Eine Sperrliste je Empfänger ist ein Vorschlag für später (PLAN 133). |
| T-7 | gering | Schreibende Handler behandelten nur „nur ansehen“ als Fehler des Auflösers. Andere Fehler (`503`) liefen mit leerem Ref weiter; sie scheiterten nur zufällig. | Jeder Fehler des Auflösers beendet die Anfrage mit seinem Code. |
| T-8 | gering | Rückbau beim Verschieben (Termin, Erinnerung) löschte ohne ETag und ohne erneute Prüfung. | Mit ETag und `Guard`. |
| T-9 | gering | Fehlercodes `share_*` gab es schon für Freigaben (SMB); die Oberfläche hätte „Diese Freigabe gibt es nicht“ gezeigt. | Eigene Codes `pimshare_*` mit Texten in de/en. |
| T-10 | Hinweis | Vorschläge aus T-Mail konnten in ein geteiltes Adressbuch mit Schreibrecht geschrieben werden; Zusammenführen erreichte ein geteiltes Buch nur zufällig nicht. | Beide nur im eigenen Buch (`403 pimshare_owner_only`, `ownBook`). |
| T-11 | Hinweis | `docs/KALENDER.md` sagte noch „Kein Teilen“, PLAN 133 nannte den Agenten mit Freigaben. | Vertrag neu geschrieben. PLAN: Agenten sehen in 1.49 nur eigene Sammlungen. |
| T-12 | Hinweis | `share-accounts` nennt auch gesperrte Konten. Der Zwischenspeicher der Adressbücher behält Einträge geendeter Freigaben bis zur Verdrängung (nur RAM, nicht erreichbar). | Bewusst: Namen zeigt im Heimnetz schon die Anmeldeseite. Ein gesperrtes Konto meldet sich nicht an. Konto löschen leert den Zwischenspeicher auch für fremde Bücher des Kontos (`pimCache.forget` nach Besitzer). |

## Geprüft

- `go vet ./...`, `staticcheck ./...`
- `go test ./internal/pim/... ./internal/davsync/... ./internal/api/...`, darunter:
  - `shares_test.go` (10 Fälle);
  - drei neue iOS-Abläufe `testdata/ios26/shared-calendar.txt`, `shared-contacts.txt` und `shared-reminders.txt`: Liste im Zuhause des Empfängers, Lesen, Schreiben erlaubt und abgewiesen, sync-collection nach Änderungen beider Seiten, Ende → `404`, Entfernen am iPhone, ohne Volume `503`, Besitzer gelöscht;
  - `pim_share_test.go`.
- Oberfläche: `scripts/test-ui-teilen-149.mjs`.

Nicht geprüft: mit einem echten iPhone (insbesondere, ob iOS eine Freigabe mit „Ansehen“ ohne Fehlermeldung als nur lesbar führt und wie es auf `403` bei einem Farbwechsel reagiert).

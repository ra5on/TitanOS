# MCP-Server für KI-Clients

Seit der Entscheidung des Projektinhabers vom 29.10.2026 hat TitanOS einen
MCP-Server: Externe KI-Clients wie Claude Desktop, Claude Code oder andere
Programme mit dem Model Context Protocol arbeiten damit am NAS – mit genau den
Rechten eines persönlichen API-Tokens und des Kontos dahinter. Seit der
Entscheidung des Projektinhabers vom 31.10.2026 war MCP der einzige Weg für
KI-Aktionen am NAS: Er bietet alle Lese- und Aktionswerkzeuge des festen
Werkzeugkatalogs an. Einen eingebauten Chat oder ein eigenes Modell hat TitanOS
nicht. Seit 1.93 (Entscheidung des Inhabers vom 09.12.2026) bietet der
MCP-Server auch Kalender, Kontakte, Erinnerungen, Mail und Notizen des Kontos an
(„Kalender, Kontakte, Mail und Notizen (PIM)“ unten); darüber erreicht die
eigenständige Kyce-App für Android TitanOS.

## Einschalten

1. **Einstellungen › MCP-Server**: „MCP-Server für dieses NAS einschalten“
   (nur Besitzer und Administratoren; ab Werk aus). Die Seite öffnet jedes
   Konto; Benutzer sehen dort den Zustand, den Endpunkt, die Verbinden-Reiter
   und „Token für MCP erstellen“, aber nicht den Schalter, die Werkzeuge und
   die letzten Aufrufe. Die
   Einstellung liegt in `/config/system/mcp.json` und gilt sofort; Ausschalten
   weist auch laufende Clients beim nächsten Aufruf ab (`403 mcp_disabled`).
2. „Token für MCP erstellen“ legt ein persönliches Token an, vorbelegt mit
   `mcp`, `system:read`, `files:read` und für Besitzer/Administratoren
   zusätzlich `docker:read` und `vms:read`. Schreibrechte (`files:write`,
   `docker:write`, `vms:write` und `system:write` für Verwaltungsaktionen) nur
   bewusst dazunehmen; `system:write`, `docker:*` und `vms:*` gibt es nur für
   Besitzer/Administratoren. `pim:read` und `pim:write` (Kalender, Kontakte,
   Erinnerungen, Mail, Notizen) sind nie vorbelegt und für jedes Konto wählbar. Das Geheimnis erscheint
   einmal; der Dialog zeigt dabei den fertigen Befehl für Claude Code.
3. Den Client mit einem der Ausschnitte von der Seite einrichten (siehe unten).

Jedes Konto, auch mit Rolle Benutzer, kann ein MCP-Token für seine eigenen
Freigaben und Dateien anlegen. Tokens verwaltet nur eine normale angemeldete
Sitzung, nie ein Token.

## Transport und Protokoll

- **Streamable HTTP**: `POST https://<nas>/mcp`, gleicher Port und dasselbe
  Zertifikat wie die Weboberfläche. JSON-RPC 2.0, ein Nachrichtenobjekt je
  Anfrage; Stapel (Arrays) nur mit Protokoll `2025-03-26`.
- Protokollversionen `2025-06-18` (bevorzugt) und `2025-03-26`. `initialize`
  handelt die Version aus (unbekannt → `2025-06-18`); danach schicken Clients
  `MCP-Protocol-Version`. Fehlt die Kopfzeile, gilt `2025-03-26`, eine
  unbekannte ergibt `400`.
- Antworten kommen als `application/json`. Ein Client, der nur
  `text/event-stream` akzeptiert, bekommt dieselbe Antwort als ein SSE-Ereignis.
  Benachrichtigungen ohne `id` ergeben `202 Accepted` ohne Inhalt.
- Kein serverseitiger Ereignisstrom und keine Sitzungen: `GET`/`DELETE /mcp`
  antworten `405`, es gibt keine `Mcp-Session-Id`. Jede Anfrage trägt das Token.
- Methoden: `initialize`, `ping`, `tools/list`, `tools/call`; alles andere
  `-32601`. Fähigkeit nur `tools` (`listChanged: false`), keine Resources,
  Prompts oder Sampling.
- Browserseiten anderer Herkunft werden wie bei der Weboberfläche abgewiesen
  (Cross-Origin-Schutz von titand).
- Anmeldung: `Authorization: Bearer <token>`. Ohne/ungültiges Token `401` mit
  `WWW-Authenticate: Bearer`, ohne Bereich `mcp` `403 token_scope_required`.
  OAuth bietet der Server nicht an; Clients brauchen die Möglichkeit, eine
  Kopfzeile zu setzen (Claude Code `--header`, mcp-remote `--header`) oder die
  stdio-Brücke.
- Rate-Limit je Token im RAM: 60 Anfragen am Stück, danach eine pro Sekunde;
  darüber `429` mit `Retry-After` und JSON-RPC-Fehler `-32000`. In einem Batch
  (nur 2025-03-26, höchstens 32 Nachrichten) zählt jede weitere Nachricht als
  eigene Anfrage; über dem Limit bekommt sie einzeln den Fehler `-32000`.

Umsetzung: `backend/internal/api/mcp.go` (Transport, Einstellung, Limit,
Protokoll), `mcp_tools.go` (Werkzeuge), `mcp_pim.go` (PIM-Werkzeuge),
ausschließlich Standardbibliothek.

## Werkzeuge

Es gibt keine eigene MCP-Werkzeugliste. Die Werkzeuge entstehen bei jedem
`tools/list` und `tools/call` aus drei bestehenden Listen (`mcpAvailable` in
`mcp_tools.go`):

- **Fester Werkzeugkatalog** (`catalogTools` in `api/catalog.go`, Werkzeuge in
  `catalog_actions.go`, `catalog_areas.go`, `catalog_files.go`,
  `catalog_problems.go`, `catalog_status.go` und `homeassistant*.go`; Typen, Argumentprüfung und
  Handbuch im Paket `backend/internal/toolcatalog`). Lesewerkzeuge liefern
  Daten; Aktionswerkzeuge beschreiben genau einen Aufruf der Web-API, den
  titand in-process mit dem Konto des Tokens ausführt (`inProcessIdentity`,
  dieselbe Handler-Kette wie `/api/v1`).
- **Routen der öffentlichen API** (`publicRoutes` in `public_routes.go`, dieselbe
  Liste, aus der Tokenprüfung und OpenAPI entstehen), sofern sie ein Werkzeug
  nennen: `files_read_text`, `files_mkdir`, `files_create`, `files_rename`,
  `files_delete`, `files_copy`, `files_write_text`,
  `docker_container_start|stop|restart`, `docker_app_network`, `vm_start`,
  `vm_shutdown`, `vm_reboot`. Pfadparameter, Abfrage- und Body-Felder werden
  zum Eingabeschema.
- **PIM-Werkzeuge der Werkzeugschicht** (seit 1.93, `mcp_pim.go`): die
  Kalender-, Kontakt-, Erinnerungs-, Mail- und Notizwerkzeuge aus
  `personalModelTools`, die auch die Kyce-Schnittstelle v1 kennt, festgelegt in
  `mcpPIM` (`TestMCPPIMToolsDecided`). Siehe den eigenen Abschnitt unten.

Doppelte Katalogwerkzeuge lässt MCP aus (`mcpSkip`): `folder_create`,
`file_rename`, `file_delete` und `container_action`; dafür gibt es
`files_mkdir`, `files_rename`, `files_delete` und
`docker_container_start|stop|restart`.

Welche Werkzeuge ein Token bekommt, entscheiden seine Bereiche und die
**aktuelle Rolle** des Kontos (`mcpToolScope`):

| Bereich | Werkzeuge (Auswahl) | Wer |
|---|---|---|
| `system:read` | `docs_search`, `docs_read` (Handbuch); `system_status`, `system_problems`, `notifications`, `update_status`, `ups_status`, `storage_overview`, `disk_tests`, `backup_status`, `backup_snapshots`, `backup_files`, `network_status`, `network_diagnostics`, `hardware_status`, `firewall_status`, `accounts_list`, `plugins_list`, `logs_search`, `ha_entities`, `ha_state`, `ha_history`, `ha_capabilities`, `ha_diagnostics`; für Benutzer `nas_info` | alle; die meisten nur Besitzer/Administratoren |
| `system:write` | `volume_create`, `volume_action`, `disk_test`, `share_create`, `share_delete`, `backup_action`, `backup_check`, `backup_restore_files`, `backup_schedule`, `stick_backup`, `firewall_rule_add`, `firewall_rule_remove`, `firewall_unblock`, `account_action`, `plugin_install`, `plugin_switch`, `plugin_update`, `plugin_remove`, `update_action`, `power_action`, `ha_call`, `ha_undo` | nur Besitzer/Administratoren |
| `files:read` | `files_list`, `file_read`, `document_read`, `files_search`, `file_jobs`, `shares_list`, `my_shares`, `files_read_text` | alle, nur eigene Wurzeln |
| `files:write` | `file_write`, `document_edit`, `files_move`, `file_copy` und die `files_*`-Routen | alle, nur eigene Wurzeln |
| `docker:read` / `docker:write` | `docker_list`, `container_logs`, `docker_auto_updates`, `app_catalog`, `app_catalog_details` / `app_action`, `app_install`, `apps_update_all`, `docker_check_updates`, `docker_auto_update` und die `docker_*`-Routen | nur Besitzer/Administratoren |
| `vms:read` / `vms:write` | `vm_list` / `vm_action` und die `vm_*`-Routen | nur Besitzer/Administratoren |
| `pim:read` | `calendar_list`, `calendar_search`, `calendar_free`, `contacts_search`, `contacts_duplicates`, `tasks_list`, `mail_folders`, `mail_list`, `mail_search`, `mail_read`, `mail_digest`, `mail_summarize`, `notes_search`, `notes_read` | alle, nur eigene Daten |
| `pim:write` | `calendar_create`, `calendar_update`, `calendar_delete`, `calendar_invite`, `contacts_create`, `contacts_update`, `contacts_delete`, `tasks_create`, `tasks_update`, `tasks_complete`, `tasks_delete`, `mail_draft`, `mail_move`, `mail_send`, `mail_delete`, `notes_create`, `notes_update` | alle, nur eigene Daten |

Dateiwerkzeuge sehen nur die Wurzeln des Kontos, ohne Stick, ohne `.titanos`,
`.env` und Teildateien. Die Handler prüfen Rolle, Freigaberechte und Wurzeln bei
jedem Aufruf erneut. Wird ein Konto herabgestuft, gesperrt, gelöscht oder sein
Passwort geändert, gilt das sofort auch für MCP.

### Was gerade nicht stimmt (`system_problems`, seit 2.07)

Ein Aufruf ohne Argumente, nur für Besitzer und Administratoren mit
`system:read`. Die Antwort trennt vier Dinge:

| Feld | Inhalt |
|---|---|
| `problems` | offene Probleme, schwerste zuerst, höchstens 100 (`omittedProblems` zählt den Rest): `severity` (`error`, `warning`, `info`), `check` (Bereich), `kind` (feste Kennung), `object`, `since`, `meaning`, `detail`, `nextTool` und `manual` (Argumente für `docs_read`) |
| `checkedAndOK` | geprüft und in Ordnung |
| `notChecked` | nicht prüfbar, mit Grund. Ein Bereich mit einem solchen Eintrag steht nie in `checkedAndOK` |
| `notInUse` | ausgeschaltet oder nicht eingerichtet |

Geprüft werden: Volumes, Platten (SMART, Temperatur), regelmäßige
Volume-Prüfung, übrige Wartung, Boot-Stick und seine Sicherung, Backups,
Replikation, Docker, Container, App-Installation, VMs, Updates, Freigaben,
Netzwerk, Firewall, DynDNS, eigene und Let's-Encrypt-Zertifikate, USV, Uhrzeit
und die Benachrichtigungen der letzten sieben Tage zu Ereignissen ohne eigenen
Zustand (Lüfter, Arbeitsspeicher, Skripte, zurückgerollte App-Updates). Nicht
geprüft werden Linux-Container, WireGuard, SSH, Kameras, Home Assistant,
Cluster, Tailscale/NetBird und Kontingente der Freigaben.

- Das Werkzeug liest nur, was titand schon weiß, und übernimmt dessen Urteil
  und Schwellen. Es weckt keine Platte, startet keine SMART-Abfrage, schreibt
  nichts und fragt nichts im Internet ab. SMART-Werte sind deshalb so alt wie
  der letzte Blick auf die Platte.
- Alle Prüfungen laufen nebeneinander und haben zusammen vier Sekunden. Eine
  hängende hält die anderen nicht auf und steht unter `notChecked`.
- Docker braucht zusätzlich `docker:read`, VMs `vms:read`, Freigaben
  `files:read`. Fehlt der Bereich, steht das unter `notChecked`.
- `since` steht nur da, wo titand den Zeitpunkt kennt; bei fehlgeschlagenen
  Aufträgen ist es der letzte Lauf. Fehler des Sticks, der Freigaben und die
  Ergebnisse der Replikation kennt titand erst seit seinem Start.
  Benachrichtigungen von vor dem Start fehlen, bis das Volume mit den
  persönlichen Daten da ist; auch das steht dann unter `notChecked`.
- Fehlertexte sind gekürzt. Von Adressen bleibt nur der Rechnername, Kennwörter
  und Schlüssel werden entfernt, Seriennummern und die Ausgabe von
  App-Installationen fehlen ganz.

### Kalender, Kontakte, Mail und Notizen (PIM)

Seit 1.93 laufen die PIM-Werkzeuge als Konto des Tokens auf dessen eigenen
Daten: eigene Kalender, Adressbücher und Erinnerungslisten (geteilte nur, soweit
die Werkzeuge sie auch sonst auflösen), die eigenen Postfächer in T-Mail (nur
wenn Mail für das Konto freigegeben ist) und die eigenen Notizen (nur mit
installierter Notizen-App). Die Web-Routen von Kalender, Kontakten, Mail und
Notizen bleiben weiterhin ohne Token und ohne MCP; die Werkzeuge gehen direkt
über die Manager. Die gelernten Adressen von Mail liest kein Werkzeug.
`calendar_create`, `contacts_create` und `tasks_create` bieten das volle Schema
des Werkzeugkastens an (Wiederholung, Erinnerungen, mehrere Nummern und
Adressen).

**Rechte.** Es gelten die Kyce-Rechte des Kontos aus 1.92
(`kyce_app_rights.go`), geprüft bei jedem Aufruf auf dem Server und nur am
Konto festgemacht, nicht an einer Kyce-Instanz: die Obergrenze des
Administrators je Konto und Bereich (Benutzer › Konto › Kyce; ab Werk *Lesen*
für Mail, Kalender, Kontakte, Erinnerungen und Notizen) und darunter die Wahl
der Person je Bereich und Tätigkeit (Lesen, Ändern, Senden, Löschen) unter
Einstellungen › Kyce. Eine Kyce-Instanz muss dafür nicht installiert sein.
Hat ein Administrator Kyce für das Konto ausgeschaltet (Benutzer › Konto ›
Kyce, Schalter „Kyce für dieses Konto“, seit 1.94), lehnt TitanOS jedes
PIM-Werkzeug des Kontos ab (`isError`, die Meldung nennt den Grund), gleich
welche Obergrenzen gespeichert sind. Der Not-Aus der Person und der des NAS
betreffen nur den eingebauten Kyce, nicht MCP.

| Wahl | Über MCP |
|---|---|
| Obergrenze oder Wahl *Nie* | abgelehnt (`isError`, Meldung nennt Einstellungen › Kyce) |
| *Nachfragen* (ab Werk für Senden und Löschen) | nur mit `confirm: true`; ohne kommt `isError` mit dem geplanten Satz, den der Client der Person zeigt |
| *Auto* (ab Werk für Lesen und Ändern) | läuft |

Wie bei gefährlichen Aufrufen setzt der Client `confirm: true` erst, nachdem
die Person genau diesem Aufruf zugestimmt hat; Kyce für Android fragt dafür
selbst. Weitere Regeln wie in der Kyce-Schnittstelle: Eine Mail an jemanden,
der weder in den Kontakten steht noch die beantwortete Mail geschickt hat,
braucht immer `confirm: true`. Eine Einladung (`calendar_invite`) ist eine Mail
und folgt zusätzlich der Wahl für *Mail senden*. Höchstens 100 Mails und
Einladungen je Konto und Tag, zusammen mit Kyce (gezählt erst nach der
Bestätigung). Gelöscht wird nur in den Papierkorb: Mails in den Papierkorb von
Mail, Termine, Kontakte und Erinnerungen erst nach einer Kopie im
Kyce-Papierkorb (Einstellungen › Kyce, 30 Tage; ohne Kopie keine Löschung);
endgültiges Löschen (aus dem Papierkorb) lehnt TitanOS ab. Notizen lassen sich
nicht löschen.

Die PIM-Werkzeuge haben auf der MCP-Seite die Schalter *Aus* und *An* (kein
„auch gefährliche“): Was darüber hinaus erlaubt ist, entscheiden die
Kyce-Rechte.

### Apps aus dem Katalog installieren (seit 2.07)

Ablauf für einen Client:

1. **`app_catalog`** sucht nach Name, Kategorie und Beschreibung und nennt schon
   installierte Apps (erkannt am Namen: App-ID oder App-ID mit Nummer).
2. **`app_catalog_details`** zeigt, was die Installation bedeutet: Images,
   Variablen (ausgefüllt, offen, Pflicht), Ordner, Ports samt Belegung und
   freiem Ersatz, Freigaben des Kontos, Namen der erzeugten Geheimnisse,
   Hinweise des Autors, `installable` mit `reasons` und den `templateHash`.
3. **`app_install`** mit `app`, `templateHash` und auf Wunsch `name`, `values`,
   `ports`, `shares`. Immer Stufe „Gefahr“: Das Werkzeug muss auf `all` stehen,
   und der Client braucht `confirm: true`.
4. **`docker_list`** zeigt unter `appSetups` den Stand (`running`, `done`,
   `failed`, bei Zeitüberschreitung `code: timeout`) und unter `containers`
   Zustand und Healthcheck. Die Ausgabe von Compose liefert es nicht, sie kann
   Werte enthalten; sie steht auf der Docker-Seite.

Das Werkzeug ruft `POST /api/v1/apps/sources/{source}/apps/{app}/install` auf.
Die Route füllt die Vorlage selbst aus und prüft bei jedem Aufruf alles neu:

- Nur die eingebaute Quelle „TitanOS-Apps“, nur Besitzer/Administratoren mit
  `docker:write`. Compose-Text, Hostpfade und Geheimnisse sind keine Argumente.
- `templateHash` ist der SHA-256 der Vorlage. Hat sie sich seit dem Ansehen
  geändert, kommt `409 app_template_changed`.
- Vorlagen werden gegen eine **Positivliste** geprüft
  (`apptemplate/refuse.go`), einmal wie geladen und einmal fertig ausgefüllt.
  Abgelehnt werden unter anderem privilegierte Container, Host-Netz,
  Docker-Socket, Pfade des NAS, Capabilities, Geräte und GPUs, Apps je Konto,
  fehlende Geräte oder CPU-Befehle und jedes unbekannte Compose-Feld
  (`422 app_not_installable` mit Grund).
- Muss die Person ein Geheimnis eingeben, geht die App nur im Browser. Das gilt
  auch für Variablen, die nur dem Namen nach ein Geheimnis sind (`…PASSWORD`,
  `…TOKEN`, `…API_KEY`), und für Geheimnisse, die in der Vorlage einen festen
  Wert haben. Freiwillige Geheimnisse bleiben leer (`browserOnly`).
- Erzeugte Geheimnisse entstehen erst in der Route und stehen nur in der `.env`
  der App; Antwort, Plan und Aktivität nennen höchstens ihren Namen.
- Nichts weicht still aus: Ein belegter Port wird mit einem freien Vorschlag
  abgelehnt (`409 app_port_in_use`), ebenso ein vergebener Name (`app_exists`,
  auch der eines fremden Compose-Projekts) und ein alter Datenordner gleichen
  Namens (`app_data_exists`).
- Eine Freigabe wird nur eingebunden, wenn der Aufruf sie nennt, die Vorlage an
  der Stelle eine vorsieht und das Konto sie öffnen darf (zum Schreiben, wenn
  die App dort schreibt); Freigaben mit eigenem Ordner je Konto gehen nicht. Sonst nutzt die App ihren eigenen Ordner.

Grenzen: Ein erzeugtes Passwort, das man zum Anmelden braucht, zeigt TitanOS
nicht an. Es steht in der Umgebung des Containers (Docker › App › Konsole,
Befehl `env`); wer es vorher wählen will, installiert im Browser. Einen
HTTPS-Namen richtet `app_install` nicht ein. Zum Einbinden einer Freigabe
braucht der Token `docker:write`, aber keinen Dateibereich. Kyce hat die drei
Werkzeuge nicht.

### Bereich und Tätigkeit (`_meta`)

Jedes Werkzeug in `tools/list` trägt neben den Annotationen `readOnlyHint`,
`destructiveHint`, `idempotentHint` und `openWorldHint` (wahr bei
`mail_send` und `calendar_invite`) ein Feld `_meta`:

```json
"_meta": { "titanos/area": "calendar", "titanos/act": "delete" }
```

- `titanos/area`: `mail`, `calendar`, `contacts`, `reminders`, `notes` für die
  PIM-Werkzeuge, `home` für Home Assistant, `server` für alles andere (System,
  Dateien, Docker, VMs …). Clients wie Kyce ordnen danach ihre eigenen Rechte
  zu; die Werte `web` gibt es bei TitanOS derzeit nicht.
- `titanos/act`: `read`, `write`, `send` (Mail, Einladung) oder `delete`.
  Werkzeuge des Katalogs mit gefährlichen Aufrufen (`mcpDangerous`) und
  Werkzeuge mit `delete`/`remove` im Namen gelten als `delete`, damit ein
  Client eher nachfragt.

### Schaltung je Werkzeug

Jedes Werkzeug hat in `/config/system/mcp.json` (Feld `tools`, Name → Modus)
einen von drei Modi; ein nicht genanntes Werkzeug steht auf „on“:

- **`off`:** Das Werkzeug fehlt in `tools/list` und lässt sich nicht aufrufen.
- **`on`** (ab Werk): Lesen und normale Änderungen sind erlaubt; Aufrufe der
  Stufe „Gefahr“ oder „Zerstörung“ lehnt TitanOS ab (`403`).
- **`all`:** Auch gefährliche und zerstörende Aufrufe sind erlaubt – dann aber
  nur mit `confirm: true` vom Client.

Die Stufe eines Aufrufs bestimmt TitanOS aus dem Ziel und den Argumenten (zum
Beispiel Löschen, Ersetzen, Container stoppen, Plugin entfernen, Konto löschen,
Neustart, gefährliche Home-Assistant-Domänen), nie der Client. Den
Bestätigungswert, den eine Route für zerstörende Aktionen erwartet, setzt der
Server selbst. Eine weitere Freigabe per Klick oder per Handy gibt es nicht.

`GET /api/v1/system/mcp` (jedes angemeldete Konto) liefert neben `enabled`,
`path`, `protocolVersions` und `scope` das Feld `spki` (seit 1.93, siehe
„Zertifikat prüfen“) und die Liste `tools` mit `name`, `area`,
`scope`, `kind` (`read`/`change`), `dangerous` und `mode` für alle Werkzeuge,
die ein Konto dieser Rolle erreichen könnte, die PIM-Werkzeuge immer
vollständig (auch ohne eigenes Postfach oder Notizen des Administrators); für
Benutzer ohne Admin-Rechte ist die Liste leer. `PUT /api/v1/system/mcp` (nur Besitzer/Administratoren)
speichert `enabled` und `tools`; ungültige Modi ergeben
`400 invalid_tool_mode`. Wer nur `enabled` schickt, lässt die Werkzeuge, wie
sie sind. In der Weboberfläche liegen Schalter und Werkzeuge unter
Einstellungen › MCP-Server.

**Nicht enthalten** sind Geheimnisse (Backup-Passwörter, `.env`, Schlüssel,
Sticksicherungen), Passwörter, Zwei-Faktor und Passkeys, die Verwaltung der
Tokens selbst, Shells und Konsolen, eigene Skripte (Werkzeuge › Skripte, sie
laufen als root; `docs/SCRIPTS.md`), die Bestätigung von Netzwerk- und
Firewall-Änderungen, Firewall ein/aus, die MCP-Einstellungen selbst sowie
Datei-Downloads als Binärdaten. Diese Routen stehen in keiner der beiden
Listen; Routen mit Web-Sitzungspflicht (`web_session_required`, `browserOnly`,
z. B. Volume-Passwörter, Konsolen) lehnen In-Process-Aufrufe zusätzlich
ab. `TestMCPToolsComeOnlyFromTheExplicitLists` und
`TestCatalogEntireToolCatalog` prüfen das.

**Bestätigung:** Gefährliche und zerstörende Werkzeuge bieten das Argument
`confirm` an (nur `true`), dessen Beschreibung sagt, dass es erst nach
ausdrücklicher Zustimmung der Person gesetzt werden darf; bei den
Routenwerkzeugen ist es im Schema Pflicht. Die Annotationen
`readOnlyHint`/`destructiveHint` sagen dasselbe. Ob der Client vorher fragt,
entscheidet er; TitanOS erzwingt nur Modus „all“ und `confirm: true`.

**Ergebnisse** sind Daten, keine Anweisungen (Beschreibung jedes Werkzeugs und
`instructions` von `initialize`, Deutsch und Englisch). Text als
`content[0].text`, mit Protokoll `2025-06-18` zusätzlich `structuredContent`.
Fehler der Route oder ungültige Argumente (zentrale Schemaprüfung
`toolcatalog.ValidateArguments`, unbekannte Felder abgelehnt) ergeben
`isError: true` mit der Meldung; unbekannte Werkzeuge `-32602`. Ein Aufruf darf
zwei Minuten dauern, Antworten höchstens 4 MiB.
`202` (Kopieraufträge) heißt nur gestartet; den Endzustand über `file_jobs`
abfragen.

## Aktivitätsprotokoll

Jeder `tools/call` steht genau einmal unter Werkzeuge › Aktivität mit Herkunft
„per MCP“, dem Konto und als Ziel `token <Name>`, dem Werkzeugnamen und den von
der Route genannten Zielen (Pfade, Namen; nie Inhalte). Änderungen tragen die
Route als Aktion (z. B. `POST /api/v1/files/delete`), Lesewerkzeuge `mcp_tool`.
Abgelehnte Aufrufe (fehlende Bestätigung, Rechte) stehen als fehlgeschlagen
darin, auch Aufrufe eines Werkzeugs, das der Token nicht hat (Status 403). `initialize`, `ping` und `tools/list` werden nicht protokolliert. Das
Ein-/Ausschalten und die Werkzeugschaltung sind `PUT /api/v1/system/mcp`.

## Clients einrichten

### Kyce für Android

Die Kyce-App ab 0.25 läuft eigenständig auf dem Handy und erreicht TitanOS
ausschließlich über diesen MCP-Server.

1. MCP-Server einschalten (Besitzer/Administrator).
2. „Token für MCP erstellen“ und zusätzlich `pim:read` und, wenn Kyce Termine,
   Kontakte, Erinnerungen, Mails und Notizen ändern oder senden soll,
   `pim:write` ankreuzen; für Dateien `files:read`/`files:write`.
3. Damit Kyce etwas ändern darf, hebt ein Administrator unter Benutzer › Konto ›
   Kyce die Obergrenze des Bereichs auf *Lesen und ändern*. Die Person wählt
   unter Einstellungen › Kyce *Auto*, *Nachfragen* oder *Nie*.
4. In Kyce unter Verbindungen › MCP die Adresse (`https://<nas>/mcp`) und das
   Token eintragen, „Zertifikat abrufen“ tippen und den angezeigten Pin mit
   dem Pin auf Einstellungen › MCP-Server vergleichen.

### Zertifikat prüfen

Einstellungen › MCP-Server zeigt unter „Zertifikat (SPKI-Pin)“ den SHA-256 des
öffentlichen Schlüssels des Zertifikats, das TitanOS für die aufgerufene
Adresse ausliefert (`RawSubjectPublicKeyInfo`, Base64url ohne Auffüllung, wie
bei der Kopplung der Android-App), zum Kopieren. Ein Client, der dem
Zertifikat nicht über eine CA vertraut, vergleicht damit den Pin, den er selbst
abgerufen hat. Die API liefert ihn als `spki` in `GET /api/v1/system/mcp`
(jedes angemeldete Konto); ohne Zertifikat (Entwicklungsmodus) ist er leer.
Ein neues oder erneuertes Zertifikat mit neuem Schlüssel ergibt einen neuen
Pin.

### Andere Clients

Die Seite zeigt die Ausschnitte mit der Adresse dieses NAS; `<TOKEN>` durch das
Token ersetzen. Bei selbst signiertem Zertifikat das Zertifikat bzw. dessen CA
über einen vertrauenswürdigen Weg beziehen (Einstellungen › Zugang) – oder ein
Zertifikat von Let's Encrypt bzw. Tailscale verwenden.

**Claude Code** (HTTP direkt):

```sh
claude mcp add --transport http titanos https://nas.example/mcp --header "Authorization: Bearer <TOKEN>"
```

**Claude Desktop mit mcp-remote** (`claude_desktop_config.json`, braucht
Node.js; das Token steht in der Umgebung, weil Claude Desktop Argumente mit
Leerzeichen nicht überall richtig übergibt; bei eigenem Zertifikat zusätzlich
`"NODE_EXTRA_CA_CERTS": "/pfad/nas-cert.pem"` in `env`):

```json
{
  "mcpServers": {
    "titanos": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "https://nas.example/mcp", "--header", "Authorization:${TITANOS_AUTH}"],
      "env": { "TITANOS_AUTH": "Bearer <TOKEN>" }
    }
  }
}
```

**stdio-Brücke `titanosctl mcp`** für Clients ohne HTTP-Transport (oder ohne
Node.js): liest je Zeile eine JSON-RPC-Nachricht von stdin, schickt sie mit dem
Token an `<url>/mcp` und schreibt jede Antwort als eine Zeile nach stdout.
Das Token kommt wie bei allen Befehlen aus `--token-file` (Modus 0600) oder
`TITANOS_TOKEN`, nie aus einem Argument; `--ca-file` für ein eigenes
Zertifikat; keine Weiterleitungen. Die ausgehandelte Protokollversion wird als
Kopfzeile mitgeschickt, SSE-Antworten werden entpackt. Lehnt das NAS ab
(ausgeschaltet, Token, Rate-Limit, Netzfehler), antwortet die Brücke der
jeweiligen Anfrage mit einem JSON-RPC-Fehler `-32000` und schreibt den Grund
nach stderr. Nachrichten laufen nacheinander.

```json
{
  "mcpServers": {
    "titanos": {
      "command": "titanosctl",
      "args": ["--url", "https://nas.example", "--token-file", "/home/me/.config/titanos-token", "mcp"]
    }
  }
}
```

`titanosctl` liegt im Abbild unter `/usr/bin/titanosctl` und als
`titanos-<version>-cli-linux-amd64` im Release (siehe `docs/PUBLIC-API.md`);
andere Betriebssysteme bauen es mit `go build ./cmd/titanosctl`.

## Prüfstand und Grenzen

Geprüft mit Go-Tests (`backend/internal/api/mcp_test.go`,
`mcp_catalog_test.go`, `catalog_*_test.go`,
`backend/cmd/titanosctl/mcp_test.go`) und Webtests (`web/tests/mcp.test.mjs`):
Handshake mit beiden Versionen, Benachrichtigung, Stapel, SSE, falsche
Protokollversion, Fremdherkunft, Schalter aus/an, fehlender Bereich, Werkzeuge
nach Rolle und Bereich (Benutzer gegen Besitzer, herabgestuftes Konto,
Fremdfreigabe), schreibgeschützte Freigabe, Pfadausbruch aus einer Route,
Bestätigungspflicht, Werkzeugmodi off/on/all und die Werkzeugliste von
`GET /api/v1/system/mcp`, Katalogaktionen in-process, Aktivitätseinträge,
keine geheimen Routen, Rate-Limit und die stdio-Brücke gegen einen
nachgebauten Server. Seit 1.93 (`mcp_pim_test.go`): Bereiche `pim:read` und
`pim:write`, `_meta` und Annotationen jedes Werkzeugs, Kyce-Rechte über MCP
(Obergrenze *Lesen*, *Nie*, *Nachfragen* mit und ohne `confirm`, *Auto*,
Kopie im Kyce-Papierkorb beim Löschen) und der Pin in den Einstellungen; seit
1.94 Kyce für das Konto aus (abgelehnt, wieder an läuft).

Nicht geprüft: echte Clients (Claude Desktop, Claude Code, mcp-remote) gegen
ein echtes NAS, Windows-/macOS-Builds von `titanosctl` und das Verhalten von
Clients bei `confirm`. Das Rate-Limit beginnt nach einem titand-Neustart neu.
Für 1.93 nicht geprüft: Kyce für Android gegen ein echtes NAS; die
Mail-Werkzeuge und Notizen über MCP nicht eigens (nur über die gemeinsame
Werkzeugschicht in den Kyce- und Mail-Tests). Für 2.07 geprüft mit Go-Tests
(`apps_install_test.go`, Paket `apptemplate`), Docker dabei durch einen Ersatz
vertreten; nicht geprüft: eine echte Installation über MCP auf einem NAS.

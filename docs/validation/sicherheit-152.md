# Sicherheitsdurchsicht 1.52 – Sprache über Docker-Apps

Stand 29.11.2026. Gegenstand: PLAN §138-2 (Seite Sprache, Wahl je Richtung aus erkannten Katalog-Apps, Umzug von den verwalteten Sprachdiensten), Code `backend/internal/speech/apps.go`, `compose.go`, `manager.go` (Ziel je Richtung), `proxy.go` (unverändert), `backend/internal/docker/speechapps.go`, `docker/apps.go` (Netz vor `compose up`), `backend/internal/api/speech.go`, `personal_voice.go`, `personal_reply_voice.go`, Seite `web/src/routes/settings/speech/+page.svelte`, Katalog-Apps `whisper-wyoming`, `piper-wyoming`, `phonon` (ra5on/TitanOS-Apps#38).

Vorgehen: eigene Durchsicht der Punkte unten, danach eine unabhängige Gegenprüfung durch einen Subagenten ohne meine Schlussfolgerungen (Abschnitt „Gegenprüfung“). Jeder Fund ist behoben oder mit Grund belassen.

## 1. Kein Internet für Whisper (Wyoming) und Piper (Wyoming)

- Die Vorlagen hängen den Dienst nur an das externe Netz `titanos-speech`; titand legt es als Bridge mit `Internal: true` und Label `titanos.speech` an (`SpeechNetworkEnsure`, unverändert aus 0.84) und lehnt ein gleichnamiges fremdes Netz ohne Label oder ohne `internal` ab. Neu: vor jedem `compose up` einer App, die das Netz nennt (`usesSpeechNetwork`), damit auch eine Installation aus dem App-Center es vorfindet und Compose es nie selbst (mit Weg nach draußen) anlegen muss – Compose legt ein `external`-Netz nie an.
- Beim Eintragen (`configureCompose`) baut titand den Dienst aus einer Positivliste neu (`image`, `restart`, `environment`, `labels`, `logging`, `healthcheck`, Grenzen für CPU/Speicher; dazu von titand `networks: [titanos-speech]`, `volumes`, `security_opt: [no-new-privileges=true]`, `x-titanos-hardware`) – alles andere (Ports, Geräte, Capabilities, Namensräume des Hosts …) fällt weg. Eine Datei mit `include`, mehr als einem Dienst, Ankern/Aliasen, Merge-Schlüsseln oder `extends` im Dienst lehnt es ab (nach der Gegenprüfung, S-1).
- **Maßgeblich ist der laufende Container**, nicht die Datei: `problem()` verlangt laut Inspect genau ein Netz, und zwar das echte (`NetworkID` gleich der ID des Netzes, das `internal` ist und das Label trägt – S-3), keine Portbindung, kein Host-Netz, keine Capabilities, keine Geräte außer den CDI-Namen der gewählten Karte (nur Whisper), keine Namensräume des Hosts, kein `unconfined` (S-2); sonst bekommt die App keine Verbindung (`refused`). Eine von Hand ins Internet gehängte App spricht also nicht mehr für Agent und Home Assistant.
- Echter Lauf (`TestRealSpeechApps`): aus beiden App-Containern scheitert `curl https://huggingface.co` mit „Could not resolve host“ (der DNS von Docker leitet in internen Netzen nicht nach draußen weiter, ein Weg gibt es ohnehin nicht).
- Grenze: Andere Apps dieses NAS, die sich selbst an `titanos-speech` hängen, erreichen die Wyoming-Ports der Container ohne Passwort – wie unter „Nur Home Assistant“ ohnehin erlaubt (Apps dieses NAS). Sie bekommen dadurch kein Internet für die Sprach-Apps.

## 2. Pfade

- Whisper/Piper bekommen genau `<MountRoot>/<volume>/.titanos/speech/whisper` bzw. `…/piper` an `/config`, als Bind mit `create_host_path: false`: fehlt das Volume, startet der Container nicht, statt in den RAM/Overlay zu schreiben (Regel „verschwundenes Volume ist nie ein beschreibbarer Ersatz“). Das Volume ist geprüft (`Settings.Check`: ≤ 64 Zeichen, kein `/` oder `\`), der Ordner kommt aus `hostPath`, nie aus der Datei.
- `configureCompose` ersetzt alle anderen Einträge unter `volumes` des Dienstes (Whisper/Piper brauchen keine), also auch einen von Hand ergänzten Ordner von `.titanos` oder darüber.
- Inspect-Prüfung: jeder andere Mount als der eigene Ordner an `/config` → `mounts`. Phonon (Internet) darf nur Ordner unter `appdata/<app>` auf einem Volume, benannte Volumes des Projekts und `/etc/localtime` einbinden; Links werden vorher aufgelöst (`EvalSymlinks`); `/config`, `docker.sock`, ein Volume oder eine andere App → `mounts` (Positivliste nach der Gegenprüfung, S-5). Phonon darf nicht am Netz `titanos-speech` hängen.
- Eingetragen wird ein Ordner nur, wenn das Volume gewählt und eingehängt ist (S-6).
- Der Umzug verschiebt, kopiert und löscht keine Datei; die Modelle bleiben in `.titanos/speech` (Test prüft Größe und Änderungszeit von `model.bin` vor und nach dem Umzug, echt und mit Fakes).
- Rechte im Container: `PUID`/`PGID` = titand (root auf dem NAS) wie bei den verwalteten Diensten seit 0.84, weil `.titanos` root gehört (0700). Die Vorlagen setzen `no-new-privileges`.

## 3. Fremde oder veränderte Compose-Dateien

- Erkannt werden nur Container von Apps, die TitanOS kennt (`/config/apps/<name>`), mit gültigen Labels (`stt`/`tts`, `whisper`/`piper`/`phonon`, Port 1–65535); Phonon zusätzlich am Abbild. Speaches (Katalog-App „Whisper“) hat weder Labels noch passendes Abbild und erscheint nie.
- Die Labels haben eigene Schlüssel (`titanos.speech.role` …), damit eine App nie als verwalteter Dienst (`titanos.speech=1`) gilt – solche Container blendet die Docker-Schicht aus und speech verwaltet sie über ihren Namen.
- Wählen (`PUT /speech/settings`) nimmt nur eine App an, die gerade als Sprach-App dieser Richtung erkannt ist (`CheckChoice`); der Name ist zusätzlich gegen `^[a-z0-9][a-z0-9_-]{0,31}$` geprüft.
- `configureCompose` schreibt nur, wenn genau ein Dienst Rolle und Engine trägt und sein Abbild-Repository zur Engine passt (`lscr.io/linuxserver/faster-whisper`, `…/piper`, `ghcr.io/gradium-ai/ptts-openai-server`); sonst `ErrNotSpeech`, nichts wird geschrieben. Die Abbilder setzt titand selbst auf die festgenagelten Digests.
- Inspect-Prüfung zusätzlich: Abbild-ID gleich der des Digests, den diese Version für Engine und Gerät festnagelt (Whisper CPU oder CUDA, Piper – nicht irgendeiner der drei, S-2), nicht privilegiert.
- Umzug: eine vorhandene App namens `whisper-wyoming`/`piper-wyoming`, die etwas anderes ist, wird nie übernommen (Abbruch, Test); `CreateApp` lehnt einen belegten Namen ab.
- Grenze: Phonon läuft mit `:latest` und eigenem Netz (Entscheidung des Inhabers, Internet für sein Modell); titand prüft dort nur Repository, Privilegien und Ordner. Wer Apps anlegen darf, ist Administrator und hat über Docker ohnehin volle Rechte am NAS; die Prüfungen schützen gegen versehentliche Änderungen und gegen ein Weiterreichen an etwas Unerwartetes, nicht gegen einen böswilligen Administrator.

## 4. Hugging-Face-Schlüssel nie in TitanOS

- `HF_TOKEN` steht als Geheimnis der Katalog-App in deren `.env`; die Compose-Datei verweist mit `${HF_TOKEN}`. `configureCompose` ändert bei Phonon nur `PHONON_LANG` (Test: `${HF_TOKEN}` bleibt).
- `SpeechApps` liest die Umgebung des Containers nur, um `Token bool` zu setzen; der Wert wird in keine Struktur übernommen (Test: kein Teil des Ergebnisses enthält den Wert). `SpeechMount.Source` und die Umgebung haben `json:"-"` bzw. gehen nicht in die API; `AppView` enthält nur `token: true/false`.
- Keine Protokollzeile von speech enthält Umgebung oder Compose-Text (`slog`-Aufrufe in `apps.go`: App-Name, Rolle, Fehler). Fehlertexte von `docker compose` (Job-Ausgabe) können Dateiinhalt nennen; die Compose-Datei enthält den Schlüssel nicht, nur `${HF_TOKEN}`.
- Die Seite hat kein Feld für den Schlüssel, nur einen Link zur App (UI-Test prüft: kein Passwort-/Token-Feld).

## 5. Rechte

- Alle Routen der Seite (`GET /speech`, `PUT /speech/settings`, `POST /speech/migrate`, Downloads, Löschen, Hörprobe) nur mit `requireAdmin`; der Agent über `requireAgent` und nur bei „Im KI-Agenten“; nichts in `publicRoutes`, nichts im MCP-Katalog (API-Test: einfaches Konto bekommt 403 auch für `/speech/migrate`).
- Die Wahl gilt NAS-weit, eingestellt nur von Besitzer/Admin (Entscheidung des Inhabers).
- Die Wyoming-Anschlüsse 10300/10200 bleiben hinter der Absenderregel von 0.84 (`proxy.go`, unverändert), jetzt mit dem Ziel der gewählten App.

## 6. Stick und Aufträge

- Kein `/config`-Zugriff im 15-s-Takt: Erkennung über die Docker-API, die Liste der Apps liest die Docker-Schicht einmal und hält sie (`knownApps`). Compose-Dateien werden nur beim Speichern der Seite und beim Umzug gelesen und nur bei einer Änderung geschrieben.
- Der Umzug läuft als Auftrag im RAM (Zustand `running/done/failed` auf der Seite); bricht titand ab, ist nichts halb umgestellt: die Einstellungen ändern sich erst am Ende in einem Schreibvorgang.

## Gegenprüfung

Ein unabhängiger Subagent (Sicherheitsprüfer, ohne meine Schlussfolgerungen, nur lesend; eine Nachstellung von `configureCompose` im eigenen Arbeitsordner) hat Code, Tests und diese Durchsicht geprüft. Kein hoher Fund. Bestätigt: Rechte, Schlüssel bleibt in der App, Präfix-Vergleich der Pfade (`/mnt/Data` gegen `/mnt/Data2`), kein Stick-Zugriff im Takt, keine Verklemmung, Rückwärtsverträglichkeit von `speech.json`. Funde und Umgang:

| Nr. | Schwere | Fund | Umgang |
|---|---|---|---|
| S-1 | mittel | `configureCompose` entfernte nur sechs Schlüssel, nur direkt im Dienst; Merge-Schlüssel, `extends`, `devices`, `pid`, `security_opt`, ein zweiter Dienst mit `volumes_from` blieben (nachgestellt). Auch eine geänderte Katalogvorlage beim Umzug ginge durch. | Behoben: Positivliste, Ablehnung von `include`, mehr als einem Dienst, Ankern/Aliasen/Merge/`extends` (Tests „merge“, „extends“, „helper“, „include“, „devices/pid/cap_add fallen weg“). Eine abgelehnte Katalogvorlage fällt beim Umzug auf die eingebettete zurück. |
| S-2 | niedrig | Inspect prüfte keine Geräte, Capabilities, Namensräume, `SecurityOpt`; Abbild-ID gegen alle drei Digests. | Behoben (`CapAdd`, `Devices`, `DeviceRequests`, `PidMode`/`IpcMode`/`UsernsMode`, `unconfined`; Abbild je Engine und Gerät), Tests „cap“, „device“, „pid“, „seccomp“, „gpu“, „piper image“. |
| S-3 | niedrig | Netz nur am Namen erkannt; eine Datei mit `name: titanos-${X}` hätte ein Netz mit Weg nach draußen anlegen lassen können. | Behoben: Ziel nur, wenn die Netz-ID des Containers die des echten Netzes ist (`SpeechNetworkID`: `internal` und Label); Test „fake net“, im echten Lauf grün. |
| S-4 | niedrig | Ziel bis zu 15 s alt; während eines App-Auftrags oder nach einem Wechsel liefen Verbindungen weiter. | Behoben: sieht titand beim Blick einen laufenden Auftrag der App, reicht es nichts weiter; wechselt das Ziel, trennt titand die bestehenden Verbindungen (`gate.drop`). Bleibt: bis zum nächsten Blick (≤ 15 s, eine Änderung der Seite Sprache stößt ihn sofort an) gilt die zuletzt geprüfte Adresse. |
| S-5 | niedrig | Phonon: Ordner nur per Sperrliste, Links ungeprüft, `titanos-speech` erlaubt. | Behoben: Positivliste mit aufgelösten Links, `titanos-speech` verboten (Tests „volume“, „other“, „config“, „socket“, „network“). Das `init` von Phonon (gleiches Abbild) wird nicht mehr als App gezählt. |
| S-6 | niedrig | Fehlendes Volume nicht im echten Lauf geprüft; Eintragen ohne gewähltes Volume hätte `/mnt/.titanos/speech/…` ergeben. | Eintragen verlangt ein gewähltes, eingehängtes Volume. `create_host_path: false` ist im echten Lauf nicht mit einem verschwundenen Volume geprüft (offen, siehe Release-Notizen). App-Container werden bei fehlendem Volume nicht gestoppt, nur nicht mehr bedient. |
| S-7 | Hinweis | Phonons eigener Port 10220 geht an der Absenderregel vorbei. | Die Zeile von Phonon sagt das jetzt („keine Anmeldung, an TitanOS vorbei“). Der Port bleibt Teil der Katalog-App (Entscheidung zu Phonon vor 1.52). |
| S-8 | Hinweis | Fehlertext von `docker compose config` beim Eintragen ging wörtlich an die Seite. | Behoben: fester Text `speech_apply`, Einzelheiten auf der Docker-Seite der App. |
| S-9 | Hinweis | Abgewählte Stimme: die App behält die alte, deren Dateien lassen sich löschen. | Belassen: nur auf ausdrücklichen Wunsch (Löschen mit Rückfrage); die Seite bietet „keine Stimme“ nicht an. |
| S-10 | Hinweis | Abgewählte App behält den Ordner in ihrer Datei. | Belassen: sie bekommt keine Verbindung mehr; erneutes Auswählen trägt neu ein. |
| S-11 | Hinweis | Nicht antwortende App löste alle 2 s einen ganzen Blick aus. | Behoben: 2 s, 4 s … bis 32 s. |
| S-12 | Hinweis | Kein `appLifecycle`-Schloss an den Routen. | Belassen: die Docker-Schicht lehnt während einer Anwendungssicherung selbst ab (`begin`, `CreateApp`); ein Umzug scheitert dann sauber. |

Richtiggestellt in dieser Durchsicht: §1 (Merge/extends, Geräte und Namensräume – vorher nicht zutreffend), §2 (Phonon-Ordner), §3 (Abbild je Engine), §6: „nichts halb umgestellt“ gilt für die Einstellungen; nach einem Abbruch sind die Apps installiert und laufen neben den verwalteten Diensten, ohne Datenverlust.

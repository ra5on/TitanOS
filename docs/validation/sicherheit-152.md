# Sicherheitsdurchsicht 1.52 – Sprache über Docker-Apps

Stand 29.11.2026. Gegenstand: PLAN §138-2 (Seite Sprache, Wahl je Richtung aus erkannten Katalog-Apps, Umzug von den verwalteten Sprachdiensten), Code `backend/internal/speech/apps.go`, `compose.go`, `manager.go` (Ziel je Richtung), `proxy.go` (unverändert), `backend/internal/docker/speechapps.go`, `docker/apps.go` (Netz vor `compose up`), `backend/internal/api/speech.go`, `personal_voice.go`, `personal_reply_voice.go`, Seite `web/src/routes/settings/speech/+page.svelte`, Katalog-Apps `whisper-wyoming`, `piper-wyoming`, `phonon` (ra5on/TitanOS-Apps#38).

Vorgehen: eigene Durchsicht der Punkte unten, danach eine unabhängige Gegenprüfung durch einen Subagenten ohne meine Schlussfolgerungen (Abschnitt „Gegenprüfung“). Jeder Fund ist behoben oder mit Grund belassen.

## 1. Kein Internet für Whisper (Wyoming) und Piper (Wyoming)

- Die Vorlagen hängen den Dienst nur an das externe Netz `titanos-speech`; titand legt es als Bridge mit `Internal: true` und Label `titanos.speech` an (`SpeechNetworkEnsure`, unverändert aus 0.84) und lehnt ein gleichnamiges fremdes Netz ohne Label oder ohne `internal` ab. Neu: vor jedem `compose up` einer App, die das Netz nennt (`usesSpeechNetwork`), damit auch eine Installation aus dem App-Center es vorfindet und Compose es nie selbst (mit Weg nach draußen) anlegen muss – Compose legt ein `external`-Netz nie an.
- Beim Eintragen (`configureCompose`) setzt titand `networks: [titanos-speech]` und entfernt `ports`, `expose`, `network_mode`, `privileged`, `cap_add` – auch wenn die Datei von Hand geändert wurde.
- **Maßgeblich ist der laufende Container**, nicht die Datei: `problem()` verlangt laut Inspect genau ein Netz (`titanos-speech`), keine Portbindung, kein Host-Netz; sonst bekommt die App keine Verbindung (`refused`/`network`). Eine von Hand ins Internet gehängte App spricht also nicht mehr für Agent und Home Assistant.
- Echter Lauf (`TestRealSpeechApps`): aus beiden App-Containern scheitert `curl https://huggingface.co` mit „Could not resolve host“ (der DNS von Docker leitet in internen Netzen nicht nach draußen weiter, ein Weg gibt es ohnehin nicht).
- Grenze: Andere Apps dieses NAS, die sich selbst an `titanos-speech` hängen, erreichen die Wyoming-Ports der Container ohne Passwort – wie unter „Nur Home Assistant“ ohnehin erlaubt (Apps dieses NAS). Sie bekommen dadurch kein Internet für die Sprach-Apps.

## 2. Pfade

- Whisper/Piper bekommen genau `<MountRoot>/<volume>/.titanos/speech/whisper` bzw. `…/piper` an `/config`, als Bind mit `create_host_path: false`: fehlt das Volume, startet der Container nicht, statt in den RAM/Overlay zu schreiben (Regel „verschwundenes Volume ist nie ein beschreibbarer Ersatz“). Das Volume ist geprüft (`Settings.Check`: ≤ 64 Zeichen, kein `/` oder `\`), der Ordner kommt aus `hostPath`, nie aus der Datei.
- `configureCompose` ersetzt alle anderen Einträge unter `volumes` des Dienstes (Whisper/Piper brauchen keine), also auch einen von Hand ergänzten Ordner von `.titanos` oder darüber.
- Inspect-Prüfung: jeder andere Mount als der eigene Ordner an `/config` → `mounts`; ein Ordner von `.titanos`, ein Ordner darüber (Volume, `/mnt`, `/`) → `mounts` (`seesTitanOS`). Für Phonon (eigener Ordner im App-Verzeichnis) gilt nur das Zweite.
- Der Umzug verschiebt, kopiert und löscht keine Datei; die Modelle bleiben in `.titanos/speech` (Test prüft Größe und Änderungszeit von `model.bin` vor und nach dem Umzug, echt und mit Fakes).
- Rechte im Container: `PUID`/`PGID` = titand (root auf dem NAS) wie bei den verwalteten Diensten seit 0.84, weil `.titanos` root gehört (0700). Die Vorlagen setzen `no-new-privileges`.

## 3. Fremde oder veränderte Compose-Dateien

- Erkannt werden nur Container von Apps, die TitanOS kennt (`/config/apps/<name>`), mit gültigen Labels (`stt`/`tts`, `whisper`/`piper`/`phonon`, Port 1–65535); Phonon zusätzlich am Abbild. Speaches (Katalog-App „Whisper“) hat weder Labels noch passendes Abbild und erscheint nie.
- Die Labels haben eigene Schlüssel (`titanos.speech.role` …), damit eine App nie als verwalteter Dienst (`titanos.speech=1`) gilt – solche Container blendet die Docker-Schicht aus und speech verwaltet sie über ihren Namen.
- Wählen (`PUT /speech/settings`) nimmt nur eine App an, die gerade als Sprach-App dieser Richtung erkannt ist (`CheckChoice`); der Name ist zusätzlich gegen `^[a-z0-9][a-z0-9_-]{0,31}$` geprüft.
- `configureCompose` schreibt nur, wenn genau ein Dienst Rolle und Engine trägt und sein Abbild-Repository zur Engine passt (`lscr.io/linuxserver/faster-whisper`, `…/piper`, `ghcr.io/gradium-ai/ptts-openai-server`); sonst `ErrNotSpeech`, nichts wird geschrieben. Die Abbilder setzt titand selbst auf die festgenagelten Digests.
- Inspect-Prüfung zusätzlich: Abbild-ID gleich der eines festgenagelten Digests (CPU/CUDA/Piper), nicht privilegiert.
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

(wird nach der unabhängigen Durchsicht ergänzt)

# Sprache: Sprache zu Text und Text zu Sprache

Seite: Einstellungen › Apps, KI und Smart Home › **Sprache** (`/settings/speech`, bis 1.51 „Sprachdienste“), nur Besitzer und Administratoren. Seit **1.52** (PLAN §138-2, Entscheidungen des Inhabers vom 29.11.2026) kommen beide Richtungen aus **Docker-Apps des Katalogs**; die von TitanOS verwalteten Container aus 0.84 (PLAN 92) laufen nur noch bis zum Umzug. Ab Werk ist nichts gewählt.

## Was es ist

- **Je Richtung genau eine App**, gewählt aus den erkannten installierten Apps:
  - Sprache zu Text: **Whisper (Wyoming)** (Katalog-App `whisper-wyoming`, [faster-whisper](https://github.com/SYSTRAN/faster-whisper), LinuxServer.io-Abbild).
  - Text zu Sprache: **Piper (Wyoming)** (`piper-wyoming`, [Piper](https://github.com/rhasspy/piper)) oder **Phonon** (`phonon`, Gradium).
  - Die Katalog-App „Whisper“ (Speaches) wird **nicht** angeboten (kein Wyoming; sie bleibt im Katalog für Programme mit OpenAI-Schnittstelle).
- Die Wahl gilt **für das ganze NAS**: Home Assistant, die Uhr-App und alle Konten. Der Schalter „In Kyce“ (Feld `agent`) gibt die Dienste für `/api/v1/agent/speech…` frei oder nimmt sie weg, die Wahl bleibt. Die Routen stehen Konten offen, für die ein Kyce-Modell gewählt ist; eine Sprachausgabe des eingebauten Kyce (`docs/KYCE.md`) ist noch offen; der eingebaute KI-Agent, der die Dienste bis 1.91 für Mikrofon, „Vorlesen“ und Sprechmodus nutzte, ist entfernt.
- Alles über **Wyoming**: titand spricht das Protokoll selbst (`speech/wyoming.go`), für die eigenen Routen wie für die Durchreichung zu Home Assistant.

## Aufbau

- **Paket `backend/internal/speech`:** Einstellungen und Modellliste (`model.go`), Abruf von Hugging Face (`fetch.go`), Downloads und – bis zum Umzug – die verwalteten Container (`manager.go`), Sprach-Apps: Erkennung, Prüfung, Eintragen, Umzug (`apps.go`), Umschreiben der Compose-Datei einer App (`compose.go`), eingebettete Vorlagen der beiden Apps für den Umzug ohne Katalog (`apps/*.yaml`), Durchreichung der Anschlüsse (`proxy.go`), Wyoming-Client (`wyoming.go`). Docker-Schicht `docker/speech.go` (verwaltete Container, Netz) und `docker/speechapps.go` (Apps finden, `AppJob`), API `api/speech.go`, Verdrahtung `cmd/titand/wiring_speech.go`.
- **Einstellungen** in `/config/system/speech.json`: wie bisher `enabled` (verwaltete Dienste an), `volume`, `device`, `whisperModel`, `language`, `voice`, `speed`, `reach`, `agent`; neu (alle mit `omitempty`, ältere Versionen lesen die Datei weiter und übergehen sie) `sttApp`, `ttsApp` (Name der gewählten App, leer = keine) und `phononLanguage` (`de`, `en`, `fr`, `es`, `pt` oder leer = wie in der App).
- **Modelle und Stimmen** liegen weiter auf dem gewählten Volume unter `.titanos/speech/` (`whisper/<modell>/`, `piper/<stimme>.onnx` und `.onnx.json`, `voices.json`). Whisper (Wyoming) und Piper (Wyoming) binden genau `whisper/` bzw. `piper/` als `/config` ein. Das Volume lässt sich nur wechseln, solange weder die verwalteten Dienste an sind noch eine App gewählt ist.

## Erkennung

- titand liest die Container der **bekannten Apps** (`/config/apps/<name>`) über die Docker-API, im Takt von 15 s – nie den Stick. Eine Sprach-App trägt am Dienst die Labels `titanos.speech.role` (`stt`/`tts`), `titanos.speech.engine` (`whisper`/`piper`/`phonon`) und `titanos.speech.wyoming` (Wyoming-Port im Container). Phonon wird auch ohne Labels an seinem Abbild `ghcr.io/gradium-ai/ptts-openai-server` erkannt (installiert vor den Labels; eine Katalogänderung schreibt installierte Dateien nicht um).
- Die Labels haben eigene Schlüssel: ein Container mit `titanos.speech` ist ein verwalteter Dienst und erscheint nicht als App.
- **Weitergereicht wird nur an einen Container, der so läuft wie vorgesehen** – geprüft am laufenden Container (Inspect), nicht an der Datei: Abbild-Repository passt zur Engine; nicht privilegiert, keine Capabilities, keine Geräte (außer bei Whisper die CDI-Namen der gewählten Karte), keine Namensräume des Hosts, kein `unconfined`. Whisper/Piper zusätzlich: nur das echte Netz `titanos-speech` (dieselbe Netz-ID wie das interne Netz mit Label), kein veröffentlichter Port, kein Host-Netz, Abbild-ID gleich dem Digest für Engine und Gerät, einzig der eigene Ordner an `/config`. Phonon: nicht am Netz `titanos-speech`, nur Ordner unter `appdata/<app>`, benannte Volumes des Projekts und `/etc/localtime` (Links aufgelöst). Sonst zeigt die Seite „Von Hand verändert“ mit Grund (`image`, `network`, `privileged`, `mounts`); Auswählen und Speichern richtet Whisper/Piper wieder ein. Während eines Auftrags der App reicht titand nichts weiter; wechselt das Ziel, trennt es bestehende Verbindungen.

## Eintragen

- TitanOS trägt **beim Speichern der Seite und beim Umzug** – nie im Hintergrund – die Einstellungen in die gespeicherte Compose-Datei der gewählten App ein und bringt sie mit `compose up` neu hoch (nur wenn sich die Datei ändert): bei Whisper das Abbild (CPU- oder CUDA-Digest je nach „Rechnen auf“), `x-titanos-hardware` mit der Grafikkarte, `PUID`/`PGID` (titand), `LOCAL_ONLY=1`, `WHISPER_MODEL=/config/<modell>`, `WHISPER_LANG`, `WHISPER_BEAM`; bei Piper `PIPER_VOICE`, `PIPER_LENGTH` (Kehrwert des Tempos); dazu der Ordner als einziges Bind ohne `create_host_path` (fehlt das Volume, startet die App nicht, statt in den RAM zu schreiben), nur das Netz `titanos-speech`, `no-new-privileges`. Der Dienst wird dabei aus einer Positivliste neu aufgebaut (`image`, `restart`, `environment`, `labels`, `logging`, `healthcheck`, CPU-/Speichergrenzen); Ports, Geräte, Capabilities und Ähnliches fallen weg. Eine Datei mit `include`, mehr als einem Dienst, Ankern, Merge-Schlüsseln oder `extends` lehnt titand ab. Beschreibung und Kommentare der Datei bleiben. Bei Phonon nur `PHONON_LANG`; alles andere einschließlich `${HF_TOKEN}` bleibt.
- Fehlt das Modell bzw. die Stimme, wird nichts eingetragen; die Richtung zeigt „Modell oder Stimme fehlt“.
- Das Netz `titanos-speech` (Bridge, `internal`, Label `titanos.speech`) legt titand vor jedem `compose up` einer App an, die es nennt – auch beim Installieren aus dem App-Center.

## Internet

- **Whisper (Wyoming) und Piper (Wyoming) haben kein Internet:** nur am internen Netz, keine Ports; Modelle und Stimmen lädt titand mit Größen- und Prüfsummenprüfung wie bisher.
- **Ausnahme Phonon:** lädt sein Modell selbst von Hugging Face und hat dafür sein eigenes Netz mit Weg nach draußen; die Zeile sagt das. Die deutsche Stimme braucht einen Hugging-Face-Schlüssel (`HF_TOKEN`, Einstellung der Katalog-App). Fehlt er, sagt die Seite „Deutsche Stimme braucht einen Hugging-Face-Schlüssel“ mit Link zur App; Englisch geht ohne. **Der Schlüssel bleibt in der App** (ihre `.env`): titand liest am laufenden Container nur, ob einer gesetzt ist, legt ihn nie ab, schreibt ihn nie in Einstellungen, API-Antworten oder Logs.
- Phonons eigene Ports (8880, 10220) sind Sache der App und ohne Anmeldung (Hinweis im Katalog).

## Umzug („Zu Apps umziehen“)

- Nur angeboten, solange die verwalteten Dienste an sind. Ein Klick: titand installiert Whisper (Wyoming) und Piper (Wyoming) aus der Vorlage des offiziellen Katalogs (ohne Katalog die eingebettete, gleiche Vorlage) mit Modell, Sprache, Stimme, Tempo und Grafikkarte von heute. **Die Dateien bleiben, wo sie sind** – die Apps binden dieselben Ordner ein; nichts wird neu geladen, kopiert oder gelöscht. Die Abbilder sind dieselben, also ist meist nichts herunterzuladen.
- Eine schon installierte App des Namens wird übernommen, wenn sie die richtige Sprach-App ist, sonst bricht der Umzug ab.
- Erst wenn beide Apps antworten (höchstens 30 Minuten), wählt titand sie und schaltet die verwalteten Dienste ab; deren Container gehen beim nächsten Blick. Die Anschlüsse 10300 und 10200 bleiben (titand hört weiter selbst darauf).
- Scheitert etwas, laufen die verwalteten Dienste unverändert weiter und nichts ist gewählt; schon installierte Apps bleiben und werden bei einem neuen Versuch übernommen. Mit Grafikkarte wird der verwaltete Whisper während des Umzugs angehalten (zwei große Modelle passen nicht), bei einem Fehlschlag startet er wieder.
- Beim Update auf 1.52 passiert nichts von selbst.

## Grafikkarte

- „Rechnen auf“ listet jede NVIDIA-Karte, die TitanOS Containern anbietet, mit belegtem und freiem Speicher, und den Prozessor; eine an eine VM durchgereichte oder ohne Treiber ist sichtbar, aber nicht wählbar.
- Nur **Sprache zu Text** nutzt die Karte (CUDA-Abbild über `x-titanos-hardware`, CDI wie bei allen Apps). Piper und Phonon laufen auf dem Prozessor.
- Ist die Karte nicht da, sagt das Speichern „Die gewählte Grafikkarte ist nicht verfügbar“ und trägt nichts ein – kein stilles Ausweichen.

## Anschlüsse und Home Assistant

- titand hört auf **10300** (Sprache zu Text) und **10200** (Text zu Sprache), solange eine Richtung genutzt wird, und reicht eine Verbindung an die gewählte App (bei Phonon an deren Wyoming-Port 10200 im Container) bzw. den verwalteten Dienst durch – nur wenn der Absender darf: „Nur Home Assistant“ (ab Werk) oder „Heimnetz“, Regeln unverändert (`proxy.go`, eingetragene Verbindungen, Assist mit Schlüssel `speech-peers.json`, Apps dieses NAS, das NAS selbst).
- In Home Assistant: Integration „Wyoming Protocol“ mit Host = NAS und Port 10300, dann noch einmal mit 10200; unter Sprachassistenten die Dienste und als Gesprächsagent die Ollama-Integration mit TitanOS, die an Kyce weitergibt (`docs/HOME-ASSISTANT.md`, „Assist an Kyce“).

## Zustände

Je Richtung (`status.whisper` = Sprache zu Text, `status.piper` = Text zu Sprache, Namen von 0.84) mit `source` (`app`, `managed`), `app`, `engine`: `off`, `missing` (App nicht gefunden), `model`, `stopped`, `starting` (läuft, antwortet noch nicht), `running` (antwortet), `refused` (von Hand verändert, Grund in `message`), `error` (`volume`, `docker`, `device` oder die Worte von Docker). Für die verwalteten Dienste wie bisher zusätzlich `pulling`. Dazu `status.apps` (erkannte Apps mit `running`, `busy`, `problem`, bei Phonon `token`, `internet`) und `status.migration`.

## API

Besitzer und Administratoren: `GET /api/v1/speech`, `PUT /api/v1/speech/settings` (prüft eine neu gewählte App gegen die erkannten Apps dieser Richtung und trägt danach ein), `POST /api/v1/speech/migrate`, `POST`/`DELETE /api/v1/speech/download`, `DELETE /api/v1/speech/{kind}/{id}`, `POST /api/v1/speech/say` (`{text, voice}` → WAV; bei Phonon ohne Stimme), `POST /api/v1/speech/hear` (WAV 16 Bit → `{text}`).
Bei „In Kyce“: `GET /api/v1/agent/speech`, `POST /api/v1/agent/speech/say`, `POST /api/v1/agent/speech/hear` für Besitzer und die Konten, die in `system/agent.json` eingetragen sind (`requireAgent`, aus der Zeit des KI-Agenten); die Uhr-App nutzt `say` und `hear`. Über API-Tokens und MCP nicht erreichbar.

## Rückweg

Ein Rückfall auf 1.51 liest `speech.json` weiter (die neuen Felder werden übergangen). Nach dem Umzug steht dort `enabled: false`: 1.51 reicht nichts an die Apps durch; wieder einschalten heißt dort die Sprachdienste einschalten. Modelle und Stimmen liegen unverändert auf dem Volume, die Apps bleiben installiert.

## Prüfstand

Stand 1.52 (29.11.2026) in `docs/releases/v1.52.0.md`. Prüfstand 0.84 der verwalteten Dienste (echter Lauf `TITANOS_SPEECH_REAL=<ordner> go test ./internal/speech -run TestRealSpeech`, Grenzen: keine NVIDIA-Karte, kein echtes Home Assistant) gilt für diese weiter.

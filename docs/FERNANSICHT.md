# Fernansicht für Docker-Apps (PLAN 63)

Seit 0.61.0 öffnet das Fenster einer Docker-App die App **nicht mehr im Browser des Nutzers**, sondern TitanOS öffnet sie auf dem NAS in einem eigenen Browser (Chromium in einem Container) und überträgt Bild und Ton über die TitanOS-Adresse ins Fenster. Das geht überall, wo TitanOS selbst erreichbar ist (Heimnetz, VPN, Cloudflare-Tunnel, Handy), weil nur HTTPS und WebSocket zur TitanOS-Adresse nötig sind. Entscheidung des Projektinhabers vom 6.11.2026: „Immer Fernansicht“ (PLAN 62-4, 63, 63-1).

## Aufbau

```
Browser (Fenster)  ──WebSocket (TitanOS-Adresse, Anmeldung)──▶  titand  ──WebSocket (internes Netz, Sitzungsschlüssel)──▶  Agent im Viewer-Container
   WebCodecs: H.264 → Canvas, Opus → Lautstärke                     Rechte, Ende bei Abmelden/Sperre/Trennzeit          Xvfb + Chromium (Kiosk, nur die App) + GStreamer + PulseAudio
```

- **Abbild** `titanos-viewer`: Debian trixie, Chromium, Xvfb, GStreamer (x264, VA-API), PulseAudio, xclip, Schriften, der Agent `titanos-viewer` (Go, `backend/cmd/titanos-viewer`). Gebaut im Release, als signierte Release-Datei (`manifest.json` → `viewer`), auf dem NAS bei der ersten Fernansicht geladen, geprüft (Signatur des Manifests, SHA-256, Größe) und mit `docker load` eingespielt. Kein Zug aus einer Registry.
- **Container** je Benutzer und App (`titanos-viewer-<hash>`, Labels nennen Konto und App): nicht root (UID 1000), `--cap-drop ALL`, `no-new-privileges`, Wurzel nur lesbar, beschreibbar nur `/profile` (Browserprofil auf einem Daten-Volume unter `.titanos/viewer/profiles/<user>/<app>`) und tmpfs `/tmp`. GPU nur mit Einstellung (`/dev/dri`).
- **Chromium-Sandbox: aus (`--no-sandbox`).** Chromiums eigene Sandbox braucht Benutzer-Namensräume (oder das setuid-Hilfsprogramm). Mit `--cap-drop ALL` und Dockers Standard-Seccomp/AppArmor sind Namensräume verboten, und das setuid-Hilfsprogramm geht mit `no-new-privileges` nicht. `--disable-namespace-sandbox` bzw. `--disable-setuid-sandbox` statt `--no-sandbox` wurden mit den Container-Einstellungen von titand geprüft (7.11.2026): Chromium startet dann nicht („No usable sandbox“); die Seccomp-BPF-Schicht lässt sich ohne die erste Schicht nicht allein einschalten. Ohne Sandbox laufen die Renderer daher ohne eigene Trennung voneinander und vom Browserprozess; eine Lücke in Chromium gibt die Rechte von UID 1000 **im Container**. Die Grenze ist der Container: Wurzel nur lesbar, keine Capabilities, `no-new-privileges`, Docker-Seccomp, eigenes internes Netz ohne Weg nach draußen und zum NAS, Richtlinie nur lesbar eingebunden, beschreibbar nur `/tmp` und das Profil dieses Benutzers für diese App. Deshalb wird das Abbild bei Sicherheitsupdates von Chromium (und x264, GStreamer, Mesa) und spätestens nach 7 Tagen neu gebaut, nicht wiederverwendet (`scripts/viewer-image-reuse.py`).
- **Platz:** Hochladen nur, wenn auf dem Profil-Volume danach mindestens 1 GiB frei bleibt und Hochgeladenes plus Downloads je Profil höchstens 4 GiB sind (geprüft vor dem Hochladen und vor jedem Teil; sonst `uploaded` mit `error: "no_space"`). Laufende und dann die ältesten Downloads werden gelöscht, wenn die Grenzen überschritten sind. „Hochgeladen“ wird beim Start und Ende des Containers geleert, Downloads älter als 24 Stunden beim Start gelöscht.
- **Netz:** je Ansicht ein eigenes internes Docker-Netz `titanos-viewer-<hash>` (ohne Weg nach draußen, Bridge `tvw<12 hex>` auf dem Host); darin nur dieser Viewer und der Web-Container dieser App, solange die Ansicht besteht. Der Host verwirft neue Verbindungen aus diesen Netzen (nft, siehe unten). Chromium-Richtlinien (`proto.ChromiumPolicy`) erlauben nur die Adresse der App (`URLBlocklist: *`, `URLAllowlist: <App>`), keine Entwicklerwerkzeuge, kein `file://`; titand schreibt sie auf dem Host und bindet die Datei nur lesbar ein.

## Protokoll Browser ↔ titand ↔ Agent

Ein WebSocket, `GET /api/v1/viewer/{app}/stream` (Anmeldung, Recht auf die App wie beim App-Fenster). titand reicht Nachrichten unverändert zwischen Browser und Agent durch (der Agent ist unter `ws://<container>:7300/stream` mit dem Sitzungsschlüssel im Kopf `X-Viewer-Key` erreichbar; ein Schlüssel in der Adresse gilt nicht), prüft aber Richtung Agent die Länge und den Typ.

**Binäre Nachrichten** – erstes Byte ist der Typ:

| Typ | Richtung | Inhalt |
|---|---|---|
| `0x01` Video | Agent → Browser | Byte 1: Flags (Bit 0 = Schlüsselbild); Byte 2–9: Zeitstempel in µs (uint64, big endian); Rest: eine H.264-Zugriffseinheit (Annex B, mit Startcodes) |
| `0x02` Ton | Agent → Browser | Byte 1–8: Zeitstempel in µs; Rest: ein Opus-Paket (48 kHz, Stereo, 20 ms) |
| `0x03` Datei-Teil | Browser → Agent | Hochladen: Byte 1–4 Upload-Nummer (uint32), Rest Daten (höchstens 256 KiB je Nachricht) |
| `0x04` Kachel (seit 0.68) | Agent → Browser | Byte 1: 1 = JPEG, 2 = PNG (verlustfrei), 3 = WebP verlustfrei (seit 0.69, nur wenn der Browser `webp: true` in `size`/`quality` schickt); Byte 2–9: x, y, Breite, Höhe (je uint16, big endian); Rest: das Bild dieses Bereichs. Nur während `hello.codec` `"tiles"` ist |
| `0x05` Ton unkomprimiert (seit 2.07) | Agent → Browser | Byte 1–8: Zeitstempel in µs; Rest: 20 ms Ton, 48 kHz, Stereo, 16 Bit big endian, links und rechts abwechselnd. Nur wenn der Browser `pcm: true` geschickt hat; Stille wird nicht gesendet |

**Text-Nachrichten** – JSON mit `"t"`:

Agent → Browser:
- `{"t":"hello","codec":"avc1.42E01F","width":1280,"height":800,"gpu":"vaapi"|"nvenc"|"cpu","audio":true}` – nach dem Verbinden und nach jeder Größenänderung (neuer Decoder, danach kommt ein Schlüsselbild).
- `{"t":"hello","codec":"tiles",…}` (seit 0.68): Kachel-Betrieb, kein Decoder; danach kommen `0x04`-Kacheln, zuerst der ganze Bildschirm.
- `{"t":"mode","mode":"tiles"|"video"}` (seit 0.68) – welche Übertragung gerade läuft (Anzeige im ⋯-Menü).
- `{"t":"stats","fps":59,"kbps":4200,"latencyMs":18}` – jede Sekunde.
- `{"t":"clipboard","text":"…"}` – die Zwischenablage im NAS-Browser hat sich geändert (höchstens 1 MiB). Seit 2.02 auch nach einer Kopiertaste (Strg/⌘+C, +X, Strg+Einfg) innerhalb von 1,5 s, dann immer, auch unverändert; nach einem Klick früher als im Sekundentakt. Die Seite legt den Text auf die Zwischenablage des Geräts, wenn die Person gerade kopiert oder geklickt hat.
- `{"t":"download","name":"bild.jpg","size":12345,"id":"d1"}` – eine Datei wurde heruntergeladen; abholen über `GET /api/v1/viewer/{app}/downloads/{id}`.
- `{"t":"cursor","shape":"pointer"|"text"|"default"|…}` – Mauszeigerform (der Zeiger wird nicht ins Bild gezeichnet).
- `{"t":"bye","reason":"idle"|"logout"|"stopped"|"error","text":"…"}`.

Browser → Agent:
- `{"t":"size","width":1280,"height":800,"scale":2}` – sichtbare Fläche in CSS-Pixeln und Gerätefaktor; der Agent stellt den Bildschirm darauf ein (gerundet auf gerade Zahlen, 320–3840 × 240–2160). Seit 2.07 sagt die Seite hier auch, was ihr fehlt: `tilesOnly: true` (kein Video-Decoder) und `pcm: true` (kein Opus-Decoder); siehe „Ohne HTTPS“.
- `{"t":"mouse","x":100,"y":50,"buttons":1}` – absolute Lage in Bildpunkten des Bildschirms und gedrückte Tasten (Bitmaske wie `MouseEvent.buttons`).
- `{"t":"wheel","dx":0,"dy":-120}`.
- `{"t":"key","code":"KeyA","key":"a","down":true,"mods":{"shift":false,"ctrl":false,"alt":false,"meta":false}}` – beide Felder gehen immer mit. Der Viewer drückt für ein Zeichen die **Taste der US-Belegung, die es trägt** (unabhängig von der Tastatur des Nutzers: deutsches „z“ ist dort die Taste `KeyY`, im Viewer `KeyZ`), als echte Taste mit Drücken und Loslassen; braucht das Zeichen dort eine andere Umschalt-Stellung („/“, „#“, „+“), wird es mit passender Umschalttaste angetippt. Mit Strg/Alt/Meta zählt bei Buchstaben ebenfalls der Buchstabe auf der Taste (Strg+Z bleibt Strg+Z). Zeichen ohne US-Taste: ä ö ü Ä Ö Ü ß € § ° µ haben vom Start an eine eigene Taste; alle übrigen (é, ñ, …) werden über eine nachträglich umbelegte Taste getippt. Alles andere geht über `code`.
- `{"t":"text","text":"Hallo"}` – Text tippen (Handy-Tastatur, Einfügen).
- `{"t":"clipboard","text":"…"}` – Zwischenablage des Nutzers in den NAS-Browser legen. Seit 2.02 setzt der Agent sie, bevor er die nächste Nachricht (meist Strg+V) liest.
- `{"t":"keyframe"}` – Schlüsselbild anfordern (nach Fehler im Decoder).
- `{"t":"quality","mode":"auto"|"high"|"balanced"|"low","fps":30|60,"transport":"auto"|"video"}` (`transport` seit 0.68, darf fehlen).
- `{"t":"upload","id":1,"name":"a.pdf","size":123}` → danach Teile `0x03`, Agent antwortet `{"t":"uploaded","id":1}`; die Datei liegt im NAS-Browser unter „Hochgeladen“ zur Auswahl im Dateidialog.
- `{"t":"touch", …}` gibt es nicht: das Handy schickt `mouse`/`wheel` (Tippen = Klick, Wischen = Rad, langes Tippen = Rechtsklick).

### Tasten in Programmen, die selbst mitlesen (seit PLAN 90-3)

Bis 0.81 wurden alle Zeichen, deren Taste auf der US-Belegung ein anderes Zeichen trägt (deutsche Tastatur: z, y, ö, ä, ü, ß, #, +, - und die meisten Umschalt-Zeichen), über eine nachträglich umbelegte Taste getippt. Chromium liest die Tastenbelegung nur beim Start: so eine Taste liefert zwar das Zeichen (Textfelder gewöhnlicher Webseiten nahmen es), der Tastendruck selbst kommt aber ohne Namen an (`key ""`, `keyCode 0`). Programme, die den Tastendruck selbst auswerten und weiterschicken – **Selkies** in den linuxserver-Apps (Bambu Studio, OrcaSlicer …), andere Fernsteuerungen, Spiele – verwarfen ihn; gemeldet vom Inhaber am 14.11.2026 („Bambu Lab unterstützt nicht alle Tasten, z. B. z“). Nachgestellt mit einer Seite, die jeden Tastendruck protokolliert, und am Web-Client aus `lscr.io/linuxserver/bambustudio` nachgelesen (er wertet nur `keydown` aus).

Grenze: Zeichen ohne US-Taste außerhalb der elf oben (z. B. é, ñ, å) kommen in solchen Programmen weiterhin nicht an; in gewöhnlichen Textfeldern schon. `viewer/test-integration.sh` prüft die deutschen Tasten gegen den echten Viewer; mit Bambu Studio selbst ist es nicht durchgespielt.

## Einstellungen

`GET/PUT /api/v1/viewer/settings` (Administratoren), `/config/viewer/settings.json`:
`{"gpu":"auto"|"off"|"/dev/dri/renderD128","quality":"auto","fps":30,"transport":"auto"|"video","audio":true,"volume":"<Volume für Profile>"}`. Ab Werk 30 fps (seit 0.66.0, Inhaber 7.11.2026; vorher 60); ein gespeicherter Wert bleibt. `transport` seit 0.68 (fehlt: `auto`; ältere Versionen ignorieren das Feld).

## App-Gefühl im Fenster (seit 0.68)

- **Startbild:** Bis das erste Bild da ist, zeigt das Fenster das Symbol der App groß, ihren Namen und einen laufenden Balken (Entwurf 66-01) statt des Kreisels.
- **Dateien ins Fenster ziehen:** Abgelegte Dateien gehen über den vorhandenen Upload (`upload` + `0x03`) in die App unter „Hochgeladen“; ein Hinweis nennt den Ort (Entwurf 66-04).
- Im ⋯-Menü unter „Qualität“: „Kacheln, bei Bewegung Video“ oder „Immer Video“, je App im Browser gemerkt; die Statuszeile nennt die laufende Übertragung.

## Ohne HTTPS (seit 2.07)

Browser geben WebCodecs (Video- und Ton-Decoder) nur Seiten mit HTTPS oder `localhost`. Bis 2.06 zeigte das Fenster über `http://` deshalb nur einen Hinweis. Seit 2.07 läuft die Fernansicht auch dort:
- Die Seite meldet mit `size`, was ihr fehlt (`lacksOf` in `web/src/lib/desktop/remote.ts`). Der Agent bleibt dann im Kachel-Betrieb, auch wenn sich viel bewegt oder „Immer Video“ eingestellt ist, und schickt den Ton unkomprimiert (1,5 Mbit/s, bei Stille nichts).
- Dasselbe gilt für Browser ohne WebCodecs oder ohne H.264 (manche Chromium-Ausgaben unter Linux). Nur der Ton kommt unkomprimiert, wenn allein der Ton-Decoder fehlt (Safari vor Version 26).
- Im ⋯-Menü steht unter „Qualität“ statt der Wahl der Übertragung, warum Bilder statt Video kommen.
- **Kopieren:** Ohne HTTPS fehlt auch die Zwischenablage des Browsers; „Kopieren“ und Strg+C gehen über ein unsichtbares Feld (`lib/copy-text.ts`). Einfügen geht mit Strg+V oder über das Feld „Text für die App“, nicht über den Einfügen-Knopf.
- **Grenzen:** Bewegte Bilder (Videos, schnelles Scrollen auf großen Bildschirmen) brauchen mehr Daten und laufen weniger flüssig als mit H.264. Apps, die ihren Desktop selbst streamen (DirectView), brauchen weiter ihren HTTPS-Namen.
- **Prüfung:** `viewer/test-integration.sh` (Phase `plain`) und `scripts/test-ui-viewer.mjs`.

## Kachel-Betrieb (PLAN 66/72, seit 0.68)

Nach dem Vorbild von KasmVNC, selbst geschrieben (`backend/cmd/titanos-viewer/tiles.go`, `stream.go`):
- **Erfassen:** eine zweite GStreamer-Leitung liefert rohe Bilder (`ximagesrc … ! videoconvert ! BGRx ! fdsink fd=3`) mit der eingestellten Bildrate.
- **Vergleichen:** Kacheln von 64 × 64 Bildpunkten, Zeile für Zeile mit dem zuletzt **gesendeten** Stand verglichen. Nur geänderte Kacheln gehen raus, waagrecht benachbarte einer Zeile als ein Rechteck.
- **Qualität je Bereich:** JPEG, wo sich etwas bewegt (in 3 der letzten 5 Bilder geändert) mit niedrigerer Qualität, sonst höher (`auto` 80/55, `high` 90/75, `balanced` 75/50, `low` 55/35).
- **Nachschärfen:** Ein Bereich, der verlustbehaftet gesendet wurde und 300 ms ruhig ist, kommt verlustfrei (höchstens 48 Kacheln je Bild). Text ist nach dem Scrollen wieder gestochen scharf.
  - Seit 0.69 kommt er als **WebP verlustfrei**, kodiert mit `nativewebp` (reines Go, MIT, ohne libwebp). Das ist kleiner und schneller als PNG.
  - Ältere Seiten melden kein `webp` und bekommen weiter PNG.
  - Verlustbehaftetes WebP gibt es in Go nicht ohne cgo; die bewegten Bereiche bleiben JPEG. So fällt auch KasmVNC ohne Zeitbudget auf JPEG zurück.
- **Alle Kerne** (seit 0.69): Die Bereiche eines Bildes werden parallel kodiert, höchstens 8 gleichzeitig, und in ihrer Reihenfolge gesendet.
- **Volle Leitung:** Passt eine Kachel nicht mehr in die Sendewarteschlange, wird sie nicht als gesendet gemerkt und beim nächsten Bild erneut geschickt; es gibt keinen Rückstau.
- **Videomodus:** Ändern sich mindestens 45 % des Bildschirms oder seit 2.02 mindestens 1280 × 720 Bildpunkte 1 Sekunde lang (bis 2.01: nur 45 %, 5 Sekunden; einzelne ruhige Bilder bis 400 ms zwischen zwei Radschritten unterbrechen nicht), startet der bisherige H.264-Weg (`hello` mit avc-Codec, `mode: video`); eine langsame Erfassung (4 Bilder/s) misst weiter. Nach 3 Sekunden unter 45 % geht es zurück zu Kacheln (neues `hello` `tiles`, alle Kacheln neu).
  - Seit 0.69 ist das Video im Videomodus **höchstens 1920 × 1080**, wie bei KasmVNC: Ein größerer Bildschirm wird mit gleichem Seitenverhältnis verkleinert (CPU: `videoscale`, VA-API: auf der GPU im Postprozessor). Die Bitrate richtet sich nach der kleineren Größe.
  - `hello` nennt weiter die Bildschirmgröße; der Browser zieht das Bild beim Zeichnen auf die Leinwand, Mauskoordinaten bleiben die des Bildschirms.
  - „Immer Video“ behält die volle Größe.
- **Skalierung im Browser** (seit 0.69, wie KasmVNC): Bei ganzzahliger Vergrößerung (in Gerätepixeln 2×, 3× …) zeichnet die Leinwand ohne Weichzeichnen (`image-rendering: pixelated`), sonst geglättet.
- **Browser:** Kacheln werden parallel dekodiert (`createImageBitmap`), aber in Ankunftsreihenfolge gezeichnet; die Leinwand wird beim Wechsel nicht geleert, wenn die Größe gleich bleibt.
- **Umgebung:** `VIEWER_TRANSPORT=auto|video` (ab Werk `auto`). „Immer Video“ ist der Weg bis 0.67.
- **Gemessen** (8.11.2026, `viewer/test-integration.sh`, 1280×800, CPU, Testseite mit blinkender Schreibmarke): erstes Bild 95 KiB (39 JPEG- und 17 PNG-Kacheln), danach ruhig etwa 7 KB/s (nur die Schreibmarke), Tippen schickt 8 % der Fläche; Vollbild-Animation schaltet nach 5–8 s auf Video und 3,3 s nach dem Ende zurück. Nicht gemessen: Verzögerung Eingabe → Bild, gedrosselte Leitungen, 4K, GPU, echte Apps.
- **Gemessen 0.69** (8.11.2026, gleicher Test): Die 21 nachgeschärften Kacheln kamen alle als WebP, ein ruhiger Bildschirm braucht etwa 2,4 KB/s, Video nach 7,8 s und zurück nach 3,3 s. Die verkleinerte Pipeline (3840 × 2160 → 1920 × 1080, x264) lief im Abbild mit `videotestsrc`. Nicht gemessen: echter 4K-Bildschirm mit Videomodus, VA-API-Verkleinerung, Gewinn durch alle Kerne auf echter Hardware.
- **Flüssiger auf großen Bildschirmen (2.02, Inhaber 10.12.2026: „Vollbild ist sehr stockelig und hakelig“, sehr breiter Monitor):** `viewer/test-perf.sh` startet den Viewer mit den Container-Einstellungen von titand (auch dessen Grenze von 2 Kernen, `--cpus 2`), eine lange Gesprächsseite (Spalte 820 px, Kopf- und Fußleiste) und dreht mit dem Testclient 8 s lang alle 40 ms das Rad (`testclient -phase scroll`: `stats` je Sekunde, Moduswechsel, Bytes, Zeit vom Radschritt bis zum ersten Bild). Gemessen am 10.12.2026, Entwicklungs-VM, nur Prozessor:

  | Bildschirm | vorher (2.01) | nachher (2.02) |
  |---|---|---|
  | 3440 × 1440 | 15,6 Bilder/s, 17,4 Mbit/s, immer Kacheln | 27,4 Bilder/s im Mittel (Video nach 1,1 s, danach 28–31), 5,2 Mbit/s (nach dem Wechsel 2,3–3,2) |
  | 2560 × 1440 | 18,9 Bilder/s, 21,0 Mbit/s, immer Kacheln | 28,1 Bilder/s (Video nach 1,2 s), 6,3 Mbit/s (danach 2,9–4,2) |
  | 1920 × 1080 | 28,6 Bilder/s, 23,0 Mbit/s, immer Kacheln | 27,8 Bilder/s (Video nach 1,8 s), 6,4 Mbit/s (danach 3,1–4,2) |

  „Immer Video“ (volle Größe) schaffte vorher schon 30 Bilder/s bei 7,4 Mbit/s (3440 × 1440). **Ursache:** Eine gescrollte Spalte ist auf breiten Bildschirmen weit unter 45 % der Fläche; die Ansicht blieb im Kachel-Betrieb, der jedes Bild voll erfasst, vergleicht und große Flächen in reinem Go als JPEG kodiert (auf 2 Kernen). Die Zeit vom Radschritt bis zum ersten Bild lag vorher und nachher bei 50–100 ms. Im Videomodus wird das Bild wie bisher auf höchstens 1920 × 1080 verkleinert (beim Scrollen weicher, danach wieder gestochen scharf als Kacheln).
  - **GPU:** Die Wahl trifft `chooseGPU` (`viewer/gpu.go`, mit „auto“ VA-API vor NVENC; das Gerät geht als `/dev/dri/renderD*` in den Container, `VIEWER_GPU=vaapi`, Chromium ohne `--disable-gpu`). Der Kachel-Betrieb kodiert aber immer auf dem Prozessor (`hello.gpu` „cpu“); die Grafik hilft erst im Videomodus, in den eine lange Textseite auf einem breiten Bildschirm bis 2.01 kaum kam. VA-API ist hier nicht gemessen (keine Intel-Grafik in der Entwicklungs-VM); ebenso nicht das Zeichnen und Dekodieren im Browser der Person bei 3440 × 1440, echte Netze und Handys.

`GET /api/v1/viewer/status`: Abbild geladen/lädt/fehlt, GPU-Geräte, offene Ansichten mit RAM, geschätzter Platz für weitere.

## Lebenslauf einer Ansicht

1. Fenster öffnet `…/stream`. titand prüft Recht, Anzahl und Speicher (siehe „Grenzen je Ansicht“), lädt bei Bedarf das Abbild, legt Profilordner an, startet den Container und hängt die App ans interne Netz.
2. Der Agent startet Xvfb, PulseAudio und Chromium mit der App-Adresse, dann Bild- und Tonstrom.
3. Ende: Fenster zu → Container läuft 2 Minuten weiter (schnelles Wiederöffnen), dann wird er gestoppt und entfernt; das Profil bleibt. Abmelden, Sperren, Passwortwechsel, Entzug des Rechts und die Trennzeit der Konsolen beenden den Strom wie bei Konsolen (Prüfung alle 3 s).

## titand-Seite im Einzelnen (Teil B)

Code: `backend/internal/viewer/` (Einstellungen, Abbild, Container, Prüfung der Nachrichten, Weiterleitung), `backend/internal/docker/viewer.go` (die einzigen Docker-Aufrufe der Fernansicht), `backend/internal/api/viewer.go` (Routen), `backend/internal/plugins/release_assets.go` (signiertes Manifest und Release-Dateien, gemeinsam mit der NVIDIA-Bauumgebung).

### Routen (nur Weboberfläche, nicht in `publicRoutes`, kein MCP, keine Kyce-Instanz)

| Route | Wer | Antwort |
|---|---|---|
| `GET /api/v1/viewer/settings` | Besitzer/Admin | `{"gpu":"auto","quality":"auto","fps":30,"audio":true,"volume":""}` |
| `PUT /api/v1/viewer/settings` | Besitzer/Admin | gleiche Form (fehlende Felder behalten den bisherigen Wert); 400 `viewer_settings_invalid` bei unbekannter GPU (nur `id` aus `status.gpus`), `quality` außer `auto|high|balanced|low`, `fps` außer 30/60, nicht eingebundenem Volume. `volume: ""` = Volume von Docker |
| `GET /api/v1/viewer/status` | jedes Konto | siehe unten; Benutzer sehen nur ihre eigenen Ansichten und keine GPU-Liste |
| `POST /api/v1/viewer/image` | Besitzer/Admin | Abbild jetzt laden (sonst mit der ersten Ansicht; nach einem Fehler sofort neu); Antwort wie `status.image` |
| `GET /api/v1/viewer/{app}/stream` | Recht auf die App | WebSocket (siehe Protokoll) |
| `GET /api/v1/viewer/{app}/downloads/{id}` | Recht auf die App, eigene offene Ansicht | Datei als `attachment` (`application/octet-stream`, `nosniff`, Name nach RFC 5987); 404 `viewer_no_session` ohne offene Ansicht, 403 `app_forbidden` |

`GET /api/v1/viewer/status`:

```json
{
  "image": {"state": "missing|downloading|loading|ready|error", "version": "0.61.0",
            "bytes": 123, "size": 456, "progress": 0.27, "error": "…", "dev": false},
  "gpu": "vaapi|nvenc|cpu",
  "gpus": [{"id": "/dev/dri/renderD128", "kind": "vaapi", "vendor": "8086", "title": "Intel … · 0000:00:02.0",
            "available": true, "reason": ""}],
  "sessions": [{"user": "anna", "app": "immich", "state": "starting|open|idle", "since": "2026-11-06T21:00:00Z",
                "windows": 1, "gpu": "vaapi", "memoryBytes": 314572800}],
  "memory": {"availableBytes": 6000000000, "reserveBytes": 734003200, "perViewBytes": 1073741824, "more": 12},
  "idleMinutes": 15
}
```

`gpu` ist der Kodierer einer jetzt geöffneten Ansicht. `idleMinutes` ist die Trennzeit der Konsolen, die auch Ansichten beendet (0 = nie). Nach einem Fehler beim Laden des Abbilds versucht titand es frühestens nach einer Minute erneut (außer per `POST …/image`). `gpus[].id` ist bei Intel/AMD der Render-Knoten, bei NVIDIA die PCI-Adresse; `reason` ist `vm` (an eine VM gegeben) oder `driver`. NVIDIA braucht das Treiber-Plugin (CDI `nvidia.com/gpu=<UUID>`). `state: idle` heißt: kein Fenster verbunden, der Container wartet noch bis zu 2 Minuten.

### Ergänzungen am Protokoll

Ein Browser kann die Antwort eines abgelehnten WebSocket-Handshakes nicht lesen. Deshalb nimmt titand die Verbindung jeder angemeldeten Sitzung an und meldet Probleme als Nachricht, danach schließt es mit Code 1008 und dem Fehlercode als Grund:

- `{"t":"starting"}` – titand → Browser, sofort nach dem Verbinden (Recht geprüft), bevor der Container startet.
- `{"t":"error","code":"…","text":"…"}` – titand → Browser, danach Ende. Codes: `app_forbidden`, `viewer_image` (mit `"image": {…}` wie im Status; das Abbild wird geladen: Status abfragen und neu verbinden), `viewer_memory` (mit `"memory": {…}`; auch wenn die Höchstzahl aus dem RAM erreicht ist), `viewer_limit` (das Konto hat schon 4 Ansichten offen), `viewer_hostnet` (App im Host-Netz: „In eigenem Tab“ anbieten), `viewer_no_webui`, `viewer_not_running`, `viewer_volume` (kein eingebundenes Volume für Profile), `viewer_agent` (Agent antwortet nicht binnen 15 s), `viewer_name`, `viewer_unavailable`, `viewer_error`.
- `{"t":"bye","reason":"…"}` von titand: `idle` (Trennzeit der Konsolen ohne Eingabe), `logout` (Abmeldung, Sperre, Passwortwechsel, Konto gesperrt/gelöscht), `forbidden` (Recht entzogen, Rolle geändert), `replaced` (dasselbe Konto hat die App in einem anderen Fenster geöffnet; das neue Fenster übernimmt denselben Container), `stopped` (Container beendet), `error` (unzulässige Nachricht vom Browser).

Richtung Agent lässt titand nur durch: Text-JSON ≤ 6 MiB (`proto.MaxTextMessage`; 1 MiB Zwischenablage kann maskiert bis zum Sechsfachen wachsen) mit `t` aus `size, mouse, wheel, key, text, clipboard, keyframe, quality, upload`; binär nur Typ `0x03` mit 4 Byte Upload-Nummer und 1 Byte bis 256 KiB Daten. Kein JSON, unbekanntes `t`, zu groß oder anderer Binärtyp beendet die Ansicht (`bye` `error`). Bekannte Nachrichten mit Werten außerhalb der Grenzen (`proto.ParseClient`) verwirft titand still, wie es der Agent täte. Als Eingabe (gegen die Trennzeit) zählen `mouse, wheel, key, text, clipboard, upload` und `0x03`. Richtung Browser geht alles unverändert durch (Lesegrenze 16 MiB je Nachricht).

### Container und Umgebung

- Ordner: `<volume>/.titanos/viewer/`, `…/image/`, `…/profiles/` und `…/profiles/<konto>/` gehören root mit 0700 (Docker bindet als root ein, der Container sieht nur `/profile`). Ausnahme von der Regel „private Betriebsdaten gehören root“ (`docs/rules/STORAGE.md`): der Profilordner `…/profiles/<konto>/<app>` gehört UID 1000 mit 0700, weil Chromium im Container dort schreibt. titand legt jeden Ordner ohne Verfolgen von Links an (`os.Root`) und lehnt fremde Besitzer oder für andere beschreibbare Ordner ab.
- Name `titanos-viewer-<16 Hex>` (SHA-256 von Konto und App, damit sich `a-b`/`c` und `a`/`b-c` nicht treffen); Labels `titanos.viewer=1`, `titanos.viewer.user`, `titanos.viewer.app`. Erstellt immer aus der Image-ID (`sha256:…`), nie aus einem Tag.
- Umgebung für den Agenten: `VIEWER_URL` (z. B. `http://app:3001/photos`: seit 1.80 der feste Name `app` des App-Containers im Netz der Ansicht – vorher seine Adresse dort, die sich mit jedem neuen Netz änderte und mit ihr der Ursprung, sodass die Anmeldung der App jedes Mal weg war (Inhaber 3.12.2026, Immich); der Name kommt als Alias beim Verbinden (`docker.ViewerAppAlias`), das Profil gibt es je Konto und App, ein Name für alle Apps reicht; **Container-Port** hinter dem veröffentlichten Port des HTTPS-Namens bzw. des Labels `titanos.webui`, Pfad aus dem Label; Schema `https`, wenn der HTTPS-Name, das Label (`https://[host]:…`) oder ein TLS-Handshake am Port der App es sagt – seit 1.41, §127-3 –, sonst `http`), `VIEWER_KEY` (32 Zufallsbytes hex, nur im RAM), `VIEWER_GPU` (`vaapi|nvenc|cpu`), `VIEWER_AUDIO` (`1|0`), `VIEWER_QUALITY`, `VIEWER_FPS`, `VIEWER_TRANSPORT` (seit 0.68), `VIEWER_GPU_DEVICE` (Render-Knoten, nur bei VA-API), `VIEWER_TRUST_KEY` (seit 0.70, nur bei HTTPS-Apps: SHA-256 des öffentlichen Schlüssels, den titand beim Start der Ansicht selbst an der Adresse der App liest), `HOME=/profile`.
- Netz: `titanos-viewer-<16 hex>` (gleicher Name wie der Container), `Internal`, Labels wie der Container, Bridge-Name `tvw<12 hex>` (`com.docker.network.bridge.name`). Der Web-Container der App wird mit dem Alias `titanos-viewer-attached` angehängt; titand nimmt nur Endpunkte mit diesem Alias wieder ab. Vor dem Verbinden prüft titand den Container per ID: läuft er nicht mehr oder hat er im Netz der Ansicht eine andere Adresse, wird die Ansicht beendet und einmal neu gestartet.
- Host-Regeln: eigene nft-Tabelle `inet titanos_viewer` (unabhängig davon, ob die Firewall von TitanOS an ist; vor jedem Start neu geladen, nicht im Entwicklungsmodus): im Eingang des Hosts von `iifname "tvw*"` nur Antworten (`ct state established,related`), alles Neue wird verworfen. Ein Browser in einer Ansicht erreicht so über das Gateway seines Netzes keinen Dienst des NAS; titand selbst verbindet sich von außen zum Agenten, dessen Antworten kommen als „established“ zurück.
- Richtlinie: `/run/titanos/viewer/<container>/titanos.json` (Ordner root 0755, Datei 0444, im RAM), nur lesbar eingebunden als `/etc/chromium/policies/managed/titanos.json` (`proto.PolicyPath`; der Ordner im Abbild gehört root und enthält sonst nichts). Wird mit der Ansicht gelöscht; beim Start von titand der ganze Ordner `/run/titanos/viewer`.
- titand wartet, bis `http://<viewer-ip>:7300/healthz` (ohne Schlüssel) antwortet, und verbindet sich dann mit `ws://<viewer-ip>:7300/stream`; Downloads holt es von `http://<viewer-ip>:7300/downloads/<id>` (der Agent nennt den Dateinamen in `Content-Disposition`). Der Sitzungsschlüssel geht immer im Kopf `X-Viewer-Key`, nie in der Adresse (insgesamt höchstens 15 s bis zur Verbindung). `hello` (mit `codec` aus dem Strom, z. B. `avc1.42C020`, und `scale`) und alle anderen Nachrichten des Agenten reicht titand unverändert durch.
- Ende: Fenster zu → 2 Minuten Nachlauf, dann Container stoppen (10 s Zeit, damit Chromium Cookies und Profil schreibt; ebenso bei Abmelden, Sperre, Rechtsentzug und beim Aufräumen nach einem Neustart von titand) und entfernen, App vom Netz der Ansicht nehmen, Netz und Richtlinie löschen. Trennzeit, Abmelden, Sperre, Rechtsentzug → sofort. Ebenso sofort: Löschen des Kontos (dazu werden seine Profile unter `.titanos/viewer/profiles/<konto>` ohne Verfolgen von Links gelöscht), Entfernen der App, Entzug des App-Rechts unter Programme (auch für Ansichten, die gerade auf ihr Fenster warten). Beim Start von titand (sobald Docker antwortet) werden übrig gebliebene Viewer-Container und Viewer-Netze entfernt (nur mit Label `titanos.viewer=1` **und** Namensanfang `titanos-viewer-`), angehängte Apps vorher abgenommen.
- Eigene Objekte: Container und Netze nur mit Label `titanos.viewer=1` und Namensanfang `titanos-viewer-`; Abbilder nur mit `titanos.viewer.image=1` und `titanos.viewer.release`. Alle Docker-Routen für Apps (Start/Stopp, Entfernen, Logs, Konsole) und damit auch MCP und Kyce lehnen Viewer-Container ab (Label oder Name). Compose-Dateien mit Netzen namens `titanos-viewer…` (auch extern oder als `network_mode`) lehnt titand ab.

### Grenzen je Ansicht

- Speicher: jede Ansicht hat 1 GiB Limit (gemessen 230–400 MB in Gebrauch). Für jede offene, wartende oder startende Ansicht ist dieses Limit reserviert (was sie noch nicht nutzt, zählt zusätzlich zu MemAvailable). Eine neue Ansicht startet nur, wenn danach noch 700 MB frei bleiben, sonst `viewer_memory`.
- Höchstzahl gesamt aus dem RAM: (MemTotal − 2 GiB) / 1 GiB, mindestens 1 (`viewer_memory`); je Konto 4 (`viewer_limit`; dasselbe Programm in einem zweiten Fenster zählt nicht).
- CPU: höchstens 2 CPUs je Ansicht (`NanoCpus`), Gewicht 512 statt 1024 (`CpuShares`), damit Apps und VMs vorgehen. Starts laufen nacheinander.

### Aktivitätsprotokoll

- Aktivitätsprotokoll: `viewer_start` (App, bei Fehler mit Code) und `viewer_end` (App, Grund); keine Schlüssel.

### Abbild

1. `GET …/releases/download/v<titand-Version>/manifest.json` + `.minisig`, geprüft mit den Schlüsseln wie die NVIDIA-Bauumgebung; Version und Tag müssen passen. Die eigene titand-Version, nicht die Basis: ein App-Release bringt sein eigenes Abbild.
2. Eintrag `viewer`: `asset` = `titanos-viewer-<version>.tar.zst`, `sha256`, `size` ≤ 2 GiB, `imageId` = `sha256:<64 hex>` (Config-Digest).
3. Gibt es die Image-ID schon in Docker: fertig. Sonst Download nach `<volume>/.titanos/viewer/image/<asset>.part` (fortsetzbar, Größe und SHA-256 geprüft), umbenennen, `docker load` (zstd erkennt Docker 26 selbst, geprüft mit Debian-trixie-Docker 26.1.5), danach muss `docker image inspect <imageId>` genau diese ID liefern. Das Archiv wird danach gelöscht; Archive anderer Versionen ebenso. Danach entfernt titand ältere Abbilder mit dem Label `titanos.viewer.image=1` (aus `viewer/Dockerfile`), nie mit Gewalt: eines, das ein Container noch nutzt, bleibt.
4. Entwicklungsmodus (`titand -dev`): nur das lokale Abbild `titanos-viewer:dev` (aus `scripts/build-viewer-image.sh`), kein Download; Profile in einem temporären Ordner, nie auf einem Daten-Volume.
5. **Das bisherige Abbild springt ein (seit 0.98, Entscheidung des Inhabers vom 16.11.2026):** Solange das Abbild dieses Release geholt wird, und wenn das Release gar nicht gefragt werden kann (kein Netz, DNS), startet eine Ansicht mit dem neuesten Abbild der Fernansicht, das noch in Docker liegt (`imageState.spare`, Label `titanos.viewer.image=1`). Es wurde beim Laden gegen das signierte Manifest seines eigenen Release geprüft. `ImageStatus.usable` sagt der Oberfläche, dass ein Fenster aufgehen kann; die Einstellungen zeigen den Download weiter an. Ist das neue Abbild geladen, übernimmt es beim nächsten Öffnen, und die älteren werden wie bisher entfernt. **Preis:** bis dahin läuft der Browser des vorigen Abbilds, höchstens so alt wie das letzte Release, das eines mitbrachte. Ein Protokollwechsel zwischen titand und Agent (`internal/viewer/proto`) würde mit einem älteren Abbild nicht funktionieren; dafür gibt es keine Prüfung – ein solcher Wechsel muss beim Einführen bedacht werden. Ganz ohne geladenes Abbild (erste Einrichtung) bleibt es beim Warten.

**Wann ein Release ein neues Abbild baut** (`scripts/viewer-image-reuse.py`, sonst wird das des vorigen Release mit derselben ID übernommen und kein NAS lädt neu): Rezept, Agent, Protokoll oder Bau-Skript geändert; das Abbild älter als sieben Tage; ein Sicherheitsupdate von Debian für Chromium oder die Grafik- und Videobibliotheken; oder – seit 0.98 – eine Änderung an den Go-Modulen, **aus denen der Agent gebaut wird** (`go list -deps ./cmd/titanos-viewer` im Vergleich zum Stand des vorigen Release, samt Go-Version). Vorher baute jede Änderung an `go.mod`/`go.sum` neu: 0.96 brachte eine Bibliothek nur für titand, und jedes NAS lud 320 MB neu. Lässt sich der Vergleich nicht ziehen, wird gebaut.

### Grenzen (Stand Teil B)

- Apps im Host-Netz bzw. mit `network_mode: container:/service:` gehen nicht (`viewer_hostnet`).
- Wird der App-Container während einer Ansicht neu erstellt (Update, Bearbeiten), hängt der neue nicht am Netz; die Ansicht muss neu geöffnet werden.
- HTTPS-Apps mit eigenem Zertifikat (z. B. Bambu Studio, linuxserver/Selkies): Seit 0.70 (PLAN 74, Inhaber 8.11.2026) liest titand beim Start der Ansicht das Zertifikat der App an ihrer Adresse im Netz der Ansicht und gibt Chromium genau diesen Schlüssel als vertrauenswürdig mit (`--ignore-certificate-errors-spki-list`, ein einziger Schlüssel, vom Agenten auf Form geprüft). Die Warnseite entfällt; jede andere Seite und die App mit einem anderen Schlüssel werden wie bisher geprüft. Antwortet die App beim Start noch nicht, bleibt es beim alten Verhalten (Warnseite) bis zum nächsten Öffnen.
- `imageId` setzt den klassischen Image-Speicher von Docker voraus (Debian trixie); mit dem containerd-Speicher wäre die ID eine andere.


## Direkt im Fenster (0.71, PLAN 75-14)

Apps, die ihren Desktop selbst streamen, zeigt das Fenster **direkt** unter ihrem HTTPS-Namen statt über Chromium auf dem NAS – wie bei Kasm Workspaces. Reine Web-Apps (Immich, Jellyfin …) bleiben in der Fernansicht.

- **Erkennung** (`api/app_access.go` `appStream`, Feld `stream` in `GET /apps/mine`): Abbild `jlesage/…` → `novnc`, `kasmweb/…` → `kasmvnc`, `linuxserver/…` mit WebUI auf Container-Port 3000/3001 → `selkies`.
- **Öffnen:** `POST /apps/{app}/window?direct=1` gibt die Einstiegsadresse unter dem Namen der App für die Endung, über die die Oberfläche erreicht ist (`appproxy.DirectHost`); erreicht über eine IP oder einen fremden Namen (Tunnel): `409 direct_unreachable`. Die Einstiegsseite (`/.titanos/enter?…&frame=1`, `appproxy/direct.go`) setzt das Gate-Cookie und meldet dem Fenster per `postMessage` (nur an die Ursprünge der Oberfläche) `titanos-direct`, dann geht sie zur App.
- **Rückfall:** Keine Meldung binnen 8 s oder 409: das Fenster zeigt die Fernansicht; im ⋯-Menü steht dann „Direkt nicht erreichbar“.
- **Umschalter je App** im ⋯-Menü („Über Fernansicht anzeigen“ / „Direkt anzeigen“), gemerkt in diesem Browser (`titanos.direct`).
- **Sicherheit:** Die Seite erlaubt `frame-src https:`, der Header von titand engt das auf `https://*.<Endung>` der App-Namen ein (`api/ui.go` `narrowFrames`); beide Richtlinien gelten. Die Anmeldung der App selbst bleibt an (`WEB_AUTHENTICATION`, `CUSTOM_USER`): das Gate prüft WebSockets nicht.
- **Fehlt direkt:** Zwischenablage über TitanOS (die App nutzt die des Browsers selbst; Rahmen mit `clipboard-read`/`clipboard-write`), Hochladen in Freigaben, „Öffnen mit“, Leerlauf-Ende und die Speichergrenzen der Fernansicht. Am Handy bleibt es bei der Fernansicht.
- **HTTPS-Apps:** Automatische App-Namen übernehmen jetzt `https` aus dem WebUI-Label (`appproxy.WebUIHTTPS`); vorher wurden jlesage (5800) und Selkies (3001) per http angesprochen – auch von der Fernansicht. Seit 1.41 (§127-3, Bambu Lab zeigte „The plain HTTP request was sent to HTTPS port“) prüft titand außerdem selbst: Eine Route zu einer App auf diesem NAS ohne `https` und ohne Zertifikatsprüfung wird über HTTPS angesprochen, wenn der Port einen TLS-Handshake beantwortet (`appproxy.speaksTLS`, je Route einmal, solange die App nicht antwortet bei jeder Anfrage neu); die Fernansicht nimmt das Label und denselben Handshake auch ohne HTTPS-Namen.

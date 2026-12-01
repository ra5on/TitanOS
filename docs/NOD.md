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

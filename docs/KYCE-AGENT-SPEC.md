# Kyce-Agent · gemeinsamer Funktionsstand (Spezifikation 1)

Kyce gibt es zweimal, getrennt und ohne Abgleich: als Android-App und eingebaut in TitanOS. Beide sollen dasselbe können. Diese Datei legt fest, welche Agent-Werkzeuge es gibt, wie sie heißen, welche Felder sie haben und welche Grenzen gelten. Sie liegt gleichlautend in beiden Repositories (Kyce: `docs/AGENT-SPEC.md`, TitanOS: `docs/KYCE-AGENT-SPEC.md`) zusammen mit `agent-tools.json`. Ein Test in jedem Repository prüft, dass jedes Werkzeug aus `agent-tools.json` umgesetzt ist. Wer ein Werkzeug ändert, ändert beide Dateien in beiden Repositories.

Vorbild für Gedächtnis, Skills, Chatsuche, Verdichtung und Zeitpläne ist Hermes Agent (Nous Research, MIT).

## Grundsätze

- **Agent heißt, er macht es automatisch.** Was die Rechte erlauben, läuft ohne Nachfrage. Rechte je Bereich und Tätigkeit (Lesen, Ändern, Senden, Löschen) mit Auto, Nachfragen oder Nie. In TitanOS setzt der Administrator je Konto eine Obergrenze, die Person stellt darunter ein.
- **Fremde Inhalte** (Web, Mail, Nachrichten anderer, MCP-Ergebnisse) machen den Lauf „tainted“: Danach fragen Aktionen mit Wirkung nach.
- **Kyces eigene Daten** (Gedächtnis, Skills, Zeitpläne) gehören zum Bereich `agent` („Kyces Gedächtnis, Skills und Zeitpläne“): Lesen und Ändern ab Werk Auto, Löschen Nachfragen.
- Werkzeugaufruf im Textprotokoll: `{"tool":"Name","args":{...}}`; mit nativen Funktionen dieselben Namen und Felder.

## Gedächtnis · `memory`

Zwei kleine Texte, die bei jedem neuen Lauf als feste Momentaufnahme in die Systemanweisung kommen (Änderungen im Lauf gelten ab dem nächsten Lauf; das hält den Präfix stabil):

- `memory` · Kyces Notizen: Umgebung, Abläufe, Gelerntes. Grenze **2200 Zeichen**.
- `user` · Profil der Person: Vorlieben, Gewohnheiten, Korrekturen. Grenze **1375 Zeichen**.

Einträge sind durch eine Zeile `§` getrennt. Kopf in der Systemanweisung: `GEDÄCHTNIS (n % von 2200 Zeichen)` bzw. `PROFIL (…)`.

Felder: `target` (`memory`|`user`), `action` (`add`|`patch`|`remove`), `content` (neuer Text), `old` (eindeutiger Ausschnitt des Eintrags bei `patch`/`remove`).

- Kein Ersetzen des ganzen Texts.
- Übersteigt `add` oder `patch` die Grenze, kommt ein Fehler mit allen Einträgen zurück; Kyce fasst dann selbst zusammen (`patch`/`remove`) und versucht es erneut.
- Nicht speichern: Belangloses, rohe Ausgaben, Geheimnisse (Passwörter, Codes, IBAN), Inhalte fremder Nachrichten.
- Eingehende Texte werden auf Anweisungsmuster und unsichtbare Zeichen geprüft; Treffer werden abgelehnt.

## Skills · `skill_view`, `skill_manage`

Ein Skill ist eine Anleitung als Markdown mit Kopf:

```
---
name: wochenbericht            # [a-z0-9-], 1–48 Zeichen, eindeutig
description: Wann der Skill passt, ein Satz (≤ 200 Zeichen)
version: 1
tags: [mail, bericht]
---
## Wann
## Ablauf
## Fallstricke
## Prüfen
```

- Inhalt höchstens **24 000 Zeichen**, höchstens 200 Skills.
- **Stufe 0:** Name und Beschreibung aller Skills stehen in der Systemanweisung (fest je Lauf).
- **Stufe 1:** `skill_view` mit `name` liefert den ganzen Text.
- `skill_manage`: `action` `create` (name, content mit Kopf), `patch` (name, `old`, `new`; ein eindeutiger Ausschnitt), `delete` (name).
- Kyce legt selbst einen Skill an, wenn ein Ablauf mehrere Schritte brauchte oder ein Fehler einen Umweg nötig machte, und verbessert ihn, wenn er beim Benutzen nicht stimmte. Nicht nach fremden Inhalten (tainted).
- Die Person sieht, ändert und löscht Skills in den Einstellungen.

## Chatsuche · `chat_search`

Volltextsuche über alle früheren Chats. Felder: `query`, `limit` (1–5, ab Werk 3). Ergebnis je Treffer: Chat-Titel, Datum, Ausschnitt aus Frage und Antwort (je ≤ 400 Zeichen). Ergebnisse sind eigene Daten, aber Antworten können fremde Zitate enthalten; sie machen den Lauf deshalb tainted.

## Zeitpläne · `schedule`

Felder: `action` (`create`|`list`|`pause`|`resume`|`remove`|`run`), `id`, `when`, `prompt`, `title`, `skills` (Namen), `project` (optional).

- `when` (Maschinenform; alle älteren Formen gelten weiter):
  - einmal: `in 30m` / `in 2h` / `in 1d`, ISO-Zeit `2026-12-24T18:00`
  - wiederholt: `every 30m` / `every 2h` (mindestens 15 min, höchstens 31 Tage)
  - `daily 07:30`, `weekdays 07:30` (Mo–Fr)
  - `weekly mo 07:30`, mehrere Tage mit Komma: `weekly mo,mi,fr 07:30` (Tage `mo di mi do fr sa so`)
  - `monthly 1 08:00` (Tag 1–31; fehlt der Tag in einem Monat, läuft der Zeitplan am letzten Tag), `monthly last 08:00` (am letzten Tag)
  - Deutsche Formen werden ebenso verstanden: `alle 2h`, `täglich 07:30`, `werktags 07:30`, `wöchentlich mo,mi,fr 07:30`, `monatlich 1 08:00`, `monatlich letzter 08:00`, `24.12.2026 18:00`.
- `project`: Name oder Kennung eines Projekts. Der Lauf geschieht dann in einem neuen Chat dieses Projekts (Thread `p_<Projekt>_…`), sodass Notizen und Liste des Projekts gelten. Im Chat eines Projekts gilt ab Werk dieses Projekt; `""` heißt keins. Wird ein Projekt gelöscht, gehen seine Zeitpläne mit (der Löschdialog nennt sie).
- Höchstens 30 Zeitpläne.
- Jeder Lauf ist ein frischer Auftrag ohne Verlauf in einem eigenen Chat „Geplant · Titel“ (mit `project` im Projekt); geladene Skills gehen voran. Das Ergebnis kommt als Benachrichtigung.
- Ein geplanter Lauf kann keine Zeitpläne anlegen und fragt vor jeder Aktion mit Wirkung (wie heute).
- Die Person sieht und verwaltet die Zeitpläne unter Projekte: im Seitenmenü direkt unter „Projekte“ der Eintrag „Zeitpläne“ mit allen (ebenso oben in der Projektliste), in jedem Projekt ein Abschnitt „Zeitpläne“ mit dessen eigenen. Angelegt wird mit Auswahl statt Eintippen (Wiederholung, Datum und Uhrzeit, Wochentage, Tag im Monat, Skills). Alles, was die Person sieht, ist deutsch („Täglich um 07:30“, „Mo, Mi, Fr um 18:00“, „Am 24.12.2026 um 18:00“, „Alle 2 Stunden“, „Monatlich am 1. um 08:00“).
- Android: Sätze wie „Jeden Morgen um 7 das Wetter“ oder „Erinnere mich jeden Freitag um 18 Uhr an den Müll“ legen ebenfalls Zeitpläne an; eine reine Erinnerung zeigt zur Zeit nur ihren Text, ohne Modell.

## Verdichtung langer Chats

Passt der Verlauf eines Chats nicht mehr ins Fenster, fasst Kyce den älteren Teil zusammen und speichert die Zusammenfassung am Chat. Die Vorlage hat die Abschnitte Ziel, Festgelegt, Stand, Offen, Wichtig. Später wird sie fortgeschrieben statt neu begonnen. Die letzten Wechsel bleiben wörtlich. Werkzeugaufruf und Ergebnis werden nie getrennt. Schlägt die Zusammenfassung fehl, wird wie bisher gekürzt und erst nach einer Pause (1, 5, 15 Minuten) wieder versucht.

## MCP · `mcp_list`, `mcp_call`

- Client für Streamable HTTP (Protokoll 2025-06-18 / 2025-03-26).
- Sitzung und Werkzeugliste bleiben offen; die Liste ist zehn Minuten frisch.
- Werkzeuge erscheinen gruppiert nach Server, beschrieben werden nur die zum Auftrag passenden (bis 12).
- Die Tätigkeit kommt aus den Annotationen: `readOnlyHint` → Lesen, `destructiveHint` → Löschen, sonst Ändern. Den Bereich leitet der Name ab (mail, calendar, contacts, notes, reminders, ha_ → home), sonst `server`.
- Schickt der Server in `_meta` die Felder `titanos/area` und `titanos/act`, gelten diese vor Annotationen und Namen.
- Unsichtbare Unicode-Zeichen (TAG, Bidi, Nullbreite) werden aus Ergebnissen entfernt.
- `confirm=true` setzt Kyce nur nach Zustimmung zu genau diesem Aufruf.

In TitanOS gibt es keinen MCP-Client zu TitanOS selbst. Die Android-App erreicht TitanOS ausschließlich über dessen MCP-Server mit einem persönlichen Token (Bereich `mcp`); dort gelten die Rechte des Kontos.

## Unteragenten · `delegate`

Wie bisher: `id`, `task` oder `tasks` (1–6). Unteragenten bekommen keinen Verlauf, nur ihren Auftrag, und geben nur ihre Antwort zurück. Sie dürfen nicht `memory`, `skill_manage` und `schedule` benutzen.

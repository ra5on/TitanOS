// Einstellungen → Proaktive Hinweise: one switch for all proactive notices and one per card
// (jobs.Notices, cards.Proactive). Defaults as in Proactive.DEFAULTS: only the morning briefing
// and calendar conflicts are on. Code decides on every notice: at most 6 a day, quiet hours
// 22–7, three digests (7:00, 12:30, 18:30), a notice ignored three times only in the digest.
const hintCards = [
  ["morgen_briefing", "Morgen-Briefing nach dem Wecker", true],
  ["kalender_konflikt", "Termine überschneiden sich", true],
  ["termin_losfahren", "Losfahren vor Terminen mit Ort", false],
  ["akku_vor_aufbruch", "Akku knapp vor dem Aufbruch", false],
  ["akku_niedrig", "Akku niedrig", false],
  ["wetter_warnung", "Wetterwarnung am Morgen", false],
  ["nachricht_unbeantwortet", "Unbeantwortete Nachricht nach 4 Stunden", false],
  ["geburtstag", "Geburtstage aus den Kontakten", false],
  ["verpasster_anruf", "Verpasster Anruf", false],
  ["paket_benachrichtigung", "Pakete", false],
  ["nachbereitung_termin", "Nachbereitung nach Besprechungen", false],
  ["schlafenszeit", "Schlafenszeit beim Laden am Abend", false],
  ["haus_geraet_fertig", "Haushaltsgerät fertig", false],
  ["proaktiv_sammeln", "Sammelmeldung um 7:00, 12:30 und 18:30", false],
];
function hintPrefs() {
  sheet("Proaktive Hinweise");
  const cfg = S.prefs.proactive || {};
  const cards = cfg.cards || {};
  const all = toggle("Proaktive Hinweise", cfg.on !== false);
  C.append(sub("Höchstens 6 Hinweise am Tag. Von 22 bis 7 Uhr nur Dringendes, der Rest kommt in die Sammelmeldung. Was dreimal weggewischt wird, kommt nur noch dort."));
  C.append(head("Einzeln"));
  const boxes = {};
  for (const [id, label, on] of hintCards) boxes[id] = toggle(label, id in cards ? cards[id] : on);
  C.append(sub("Geburtstage brauchen das Recht „Kontakte“, Losfahren und Konflikte das Recht „Kalender“."));
  action("Speichern", async () => {
    const chosen = {};
    for (const id in boxes) chosen[id] = boxes[id].checked;
    await prefs({ proactive: { on: all.checked, cards: chosen } });
    close();
    await refresh();
  });
}
function proactiveLine() {
  const cfg = S.prefs.proactive || {};
  if (cfg.on === false) return "Aus";
  const cards = cfg.cards || {};
  const n = hintCards.filter(([id, , on]) => (id in cards ? cards[id] : on)).length;
  return n + " von " + hintCards.length + " an · Briefing, Losfahren, Konflikte";
}

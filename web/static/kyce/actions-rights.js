// Android rights: the step-by-step setup, device access and the app chooser.
"use strict";
// One place for every Android right Kyce can use: runtime permissions in one go, special
// access pages one tap each. Status refreshes when the user comes back from Android.
let rightsOpen = null,
  rightsShown = false;
// Rights, step by step: normal Android rights in one go, then each special access as a card
// with what it is for, its state, and a button straight to the right Android page.
async function rightsSetup(back) {
  const caps = await api("capabilities");
  sheet("Rechte einrichten", back);
  rightsOpen = typeof back === "function" ? back : null;
  rightsShown = true;
  const runtime = [
    ["POST_NOTIFICATIONS", "Benachrichtigungen"],
    ["RECORD_AUDIO", "Mikrofon"],
    ["CAMERA", "Kamera und Taschenlampe"],
    ["READ_CALENDAR", "Kalender lesen"],
    ["WRITE_CALENDAR", "Kalender schreiben"],
    ["READ_CONTACTS", "Kontakte"],
    ["CALL_PHONE", "Anrufen"],
    ["ANSWER_PHONE_CALLS", "Anrufe annehmen und beenden"],
    ["ACCESS_COARSE_LOCATION", "Ungefährer Standort"],
  ];
  const open = runtime.filter(([k]) => !caps[k]);
  const steps = specialSteps(caps);
  const missing = steps.filter((x) => !x.done).length + (open.length ? 1 : 0);
  C.append(
    make(
      "div",
      "rights-summary" + (missing ? "" : " ok"),
      make("b", "", missing ? missing + (missing === 1 ? " Schritt offen" : " Schritte offen") : "Alles eingerichtet"),
      sub(missing ? "Arbeite die Karten von oben nach unten ab. Nach jedem Schritt einfach zurück zu Kyce, der Status aktualisiert sich." : "Kyce kann alle Funktionen dieses Handys nutzen."),
    ),
  );
  // Step 0: the ordinary rights, one Android dialog per right.
  C.append(
    stepCard({
      n: 1,
      title: "Normale Rechte",
      done: !open.length,
      why: "Mikrofon, Kamera, Kalender, Kontakte, Anrufe, Standort und Benachrichtigungen. Android fragt einmal je Recht.",
      detail: open.length ? "Noch offen: " + open.map(([, l]) => l).join(", ") : "",
      actions: [["Alle freigeben", async () => (await api("grantAll"), rightsSetup(back))]],
    }),
  );
  steps.forEach((x, i) => C.append(stepCard({ n: i + 2, ...x })));
  C.append(sub("Jedes Recht lässt sich in den Android-Einstellungen wieder entziehen."));
}

function specialSteps(caps) {
  const steps = [];
  if (caps.notificationListener) {
    const locked = caps.restricted === true;
    steps.push({
      title: "Benachrichtigungen lesen",
      done: caps.notificationAccess,
      why: "Damit Kyce Nachrichten vorlesen und beantworten, Antworten vorschlagen und Musik direkt abspielen kann.",
      guide: [
        "„Einstellung öffnen“ tippen und den Schalter „Benachrichtigungszugriff erlauben“ einschalten.",
        "Ist der Schalter ausgegraut oder kommt „App wurde Zugriff verweigert“ / „Eingeschränkte Einstellung“: den Hinweis mit „Schließen“ bestätigen.",
        "„App-Info öffnen“ tippen, oben rechts auf ⋮ (drei Punkte) und „Eingeschränkte Einstellungen zulassen“ wählen, mit PIN oder Fingerabdruck bestätigen.",
        "Zurück zu Kyce und noch einmal „Einstellung öffnen“, jetzt lässt sich der Schalter einschalten.",
      ],
      detail:
        caps.restricted === false && !caps.notificationAccess
          ? "Eingeschränkte Einstellungen sind schon zugelassen, jetzt nur noch den Schalter einschalten."
          : locked
            ? "Android sperrt das für Apps außerhalb des Play Store. Die drei Punkte erscheinen erst, nachdem du den Schalter einmal versucht hast."
            : "",
      actions: [
        ["Einstellung öffnen", () => api("notificationAccess")],
        ["App-Info öffnen", () => api("androidSettings"), "plain"],
      ],
    });
    steps.push({
      title: "Play Protect bei Updates",
      done: null,
      why: "Google Play Protect blockiert die Installation der full-Version (mit Benachrichtigungszugriff), wenn sie aus dem Browser kommt. Das betrifft nur das Installieren, nicht das Benutzen.",
      guide: [
        "Vor einem Update: „Play Protect öffnen“ tippen. Klappt der direkte Sprung nicht, öffnet sich der Play Store: oben rechts Profilbild → Play Protect.",
        "Oben rechts das Zahnrad und „Apps mit Play Protect scannen“ ausschalten (oder pausieren).",
        "Die neue Kyce-full-APK installieren.",
        "Danach Play Protect wieder einschalten, Kyce bleibt installiert.",
      ],
      actions: [["Play Protect öffnen", () => api("playProtect")]],
    });
  }
  steps.push(
    {
      title: "Bitte nicht stören und lautlos",
      done: caps.dndAccess,
      why: "Für „Schalte lautlos“, „Bitte nicht stören an“ und den Fokusmodus.",
      guide: ["In der Liste Kyce suchen und den Zugriff erlauben."],
      actions: [["Einstellung öffnen", () => api("dndAccess")]],
    },
    {
      title: "Pünktliche Wecker und Erinnerungen",
      done: caps.exactAlarms,
      why: "Damit Erinnerungen und Zeitpläne auf die Minute genau kommen, auch im Energiesparmodus.",
      guide: ["„Wecker und Erinnerungen“ für Kyce einschalten."],
      actions: [["Einstellung öffnen", () => api("exactAlarmAccess")]],
    },
    {
      title: "Systemeinstellungen ändern",
      done: caps.writeSettings,
      why: "Für Helligkeit, Bildschirm-Timeout und automatisches Drehen.",
      guide: ["„Ändern von Systemeinstellungen zulassen“ einschalten."],
      actions: [["Einstellung öffnen", () => api("writeSettingsAccess")]],
    },
    {
      title: "Kyce als digitaler Assistent",
      done: caps.assistant,
      why: "Langer Druck auf die Ein-Taste öffnet Kyce als kleine Karte über jeder App.",
      guide: ["„Digitale Assistenz-App“ antippen und Kyce wählen.", "Unter „Ein-Taste gedrückt halten“ den Assistenten auswählen, falls dein Pixel danach fragt."],
      actions: [["Einstellung öffnen", () => api("assistant")]],
    },
  );
  return steps;
}

function stepCard({ n, title, done, why, guide, detail, actions = [] }) {
  const card = make("details", "step" + (done ? " done" : done === null ? " info" : ""));
  card.open = done === false;
  const state = done ? "✓ Erledigt" : done === null ? "Bei Bedarf" : "Offen";
  card.append(
    make("summary", "", make("span", "step-n", done ? "✓" : String(n)), make("span", "grow", title), make("small", "step-state", state)),
  );
  const body = make("div", "step-body");
  body.append(make("p", "", why));
  if (detail) body.append(make("p", "step-detail", detail));
  if (guide?.length) {
    const ol = make("ol", "step-guide");
    for (const g of guide) ol.append(make("li", "", g));
    body.append(ol);
  }
  const row_ = make("div", "row step-actions");
  for (const [label, fn, cls] of actions) row_.append(btn(label, fn, cls || "tinted"));
  body.append(row_);
  card.append(body);
  return card;
}
document.addEventListener("visibilitychange", () => {
  if (!document.hidden && rightsShown && modal.open && $("#panelTop")?.textContent.includes("Rechte einrichten"))
    safe(() => rightsSetup(rightsOpen))();
});
function androidAccess(caps) {
  sheet("Gerätezugriff", androidMenu);
  C.append(
    sub(S.device + " · " + agent().name),
    item("lock", "Rechte einrichten", "Alle Android-Rechte auf einen Blick", () =>
      rightsSetup(() => androidAccess(caps)),
    ),
    item(
      "lock",
      "Agentenrechte",
      "Nie, Nachfragen oder Automatisch je Aktion",
      () => rights(() => androidAccess(caps)),
    ),
    item(
      "wave",
      "Assistenz-App",
      caps.assistant ? "Kyce ausgewählt" : "In Android auswählen",
      () => api("assistant"),
    ),
  );
  for (let [key, label] of Object.entries({
    RECORD_AUDIO: "Mikrofon",
    CAMERA: "Kamera",
    READ_CALENDAR: "Kalender lesen",
    POST_NOTIFICATIONS: "Benachrichtigungen",
    voice: "Offline-Spracherkennung",
    flash: "Taschenlampe",
    dndAccess: "Bitte nicht stören",
    READ_CONTACTS: "Kontakte lesen",
    CALL_PHONE: "Direkt anrufen",
    ANSWER_PHONE_CALLS: "Anrufe annehmen und beenden",
    WRITE_CALENDAR: "Kalender schreiben",
    ACCESS_COARSE_LOCATION: "Standort",
  }))
    C.append(
      row(
        make("span", "grow", label),
        sub(caps[key] ? "Verfügbar" : "Nicht aktiv"),
      ),
    );
  C.append(
    sub(
      "Android fragt bei der ersten Nutzung nach Rechten. Übergaben brauchen eine passende App. Mit „Benachrichtigungen lesen“ sieht Kyce eingehende Hinweise anderer Apps, etwa neue Gmail-Mails oder WhatsApp-Nachrichten, nur im Arbeitsspeicher und nur, wenn ein Agent danach fragt. Kyce liest keine Chatverläufe, kein SMS-Postfach und keine Browser-Sitzungen und hat keine privilegierten Gemini-Rechte.",
    ),
    caps.notificationListener
      ? item(
          "bell",
          "Benachrichtigungen lesen",
          caps.notificationAccess ? "Freigegeben" : "In Android freigeben",
          () => api("notificationAccess"),
        )
      : sub(
          "Benachrichtigungen lesen fehlt in der GitHub-Version. Play Protect sperrt Apps mit diesem Zugriff, wenn sie über den Browser installiert werden. Die Variante „full“ enthält ihn und lässt sich per adb installieren.",
        ),
    item(
      "clock",
      "Pünktliche Erinnerungen",
      caps.exactAlarms ? "Freigegeben" : "„Wecker und Erinnerungen“ erlauben",
      () => api("exactAlarmAccess"),
    ),
    item(
      "sun",
      "Systemeinstellungen ändern",
      caps.writeSettings
        ? "Freigegeben · Helligkeit, Timeout, Drehen"
        : "Für Helligkeit, Timeout und Drehen erlauben",
      () => api("writeSettingsAccess"),
    ),
    item(
      "moon",
      "Bitte nicht stören steuern",
      caps.dndAccess ? "Freigegeben" : "In Android freigeben",
      () => api("dndAccess"),
    ),
  );
  action("Android-Berechtigungen", () => api("androidSettings"));
}
function appChooser(caps) {
  sheet("App öffnen", androidMenu);
  let filter = field("Apps durchsuchen", "", "search"),
    list = make("div", "col");
  C.append(list);
  const apps = [...new Map(caps.apps.map((v) => [v.pkg, v])).values()].sort(
    (a, b) => a.name.localeCompare(b.name),
  );
  function show() {
    list.replaceChildren(
      ...apps
        .filter((v) =>
          v.name.toLowerCase().includes(filter.value.toLowerCase()),
        )
        .map((v) =>
          item(null, v.name, v.pkg, () =>
            direct(
              "device",
              { action: "app", package: v.pkg },
              "Öffne " + v.name,
            ),
          ),
        ),
    );
  }
  filter.oninput = show;
  show();
}

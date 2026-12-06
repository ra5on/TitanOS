// Settings: agents and their look (colours, figure, profile) and the settings page itself.
// Other settings pages: settings-app.js.
"use strict";
const dreams = {
  off: "Aus",
  ask: "Immer nachfragen",
  important: "Bei wichtigen Angaben nachfragen",
  auto: "Automatisch merken",
};
// Colour wheel: angle is the hue, distance from the centre the saturation; a slider sets the
// brightness. Every move applies live, the swatches stay as quick picks.
function hsl(h, sat, l) {
  const a = sat * Math.min(l, 1 - l),
    f = (n) => {
      const k = (n + h / 30) % 12;
      return Math.round(255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1))))
        .toString(16)
        .padStart(2, "0");
    };
  return "#" + f(0) + f(8) + f(4);
}
function colors(base, apply) {
  const wheel = make("div", "wheel"),
    knob = make("div", "knob"),
    dot = make("div", "wheel-dot");
  wheel.append(knob, dot);
  wheel.setAttribute("role", "slider");
  wheel.setAttribute("aria-label", "Farbrad");
  let hue = 210,
    sat = 0.85,
    light = 0.52;
  const pal = row(
    ...tones.map((v) => {
      let b = btn("", () => change(v), "swatch plain");
      b.ariaLabel = v;
      b.style.setProperty("--color", v);
      return b;
    }),
  );
  C.append(wheel, pal);
  // Own colours: kept across changes; long press removes one.
  const mine = row();
  mine.classList.add("my-colors");
  const drawMine = () => {
    mine.replaceChildren(
      ...(S.prefs.colors || []).map((v) => {
        const b = btn("", () => change(v), "swatch plain");
        b.ariaLabel = "Eigene Farbe " + v;
        b.style.setProperty("--color", v);
        let hold;
        b.addEventListener("pointerdown", () => {
          hold = setTimeout(async () => {
            await prefs({ colors: (S.prefs.colors || []).filter((c) => c !== v) });
            apply(code.value); // prefs() re-applied the saved accent; keep the live choice.
            drawMine();
          }, 600);
        });
        for (const ev of ["pointerup", "pointerleave", "pointercancel"])
          b.addEventListener(ev, () => clearTimeout(hold));
        return b;
      }),
      btn("Farbe merken", async () => {
        const v = code.value;
        if (!/^#[0-9a-f]{6}$/i.test(v)) return;
        await prefs({ colors: [v, ...(S.prefs.colors || []).filter((c) => c !== v)].slice(0, 10) });
        apply(v);
        drawMine();
        tell("Farbe gemerkt");
      }, "plain"),
    );
  };
  C.append(head("Meine Farben"), mine);
  const bright = field("Helligkeit", "52", "range"),
    code = field("Eigene Farbe · Hex", base);
  drawMine();
  bright.min = 28;
  bright.max = 72;
  function change(v, fromWheel) {
    code.value = v;
    dot.style.background = v;
    if (!fromWheel) knob.hidden = true;
    apply(v);
  }
  function pick(e) {
    const r = wheel.getBoundingClientRect(),
      x = e.clientX - r.left - r.width / 2,
      y = e.clientY - r.top - r.height / 2,
      radius = r.width / 2;
    hue = ((Math.atan2(y, x) * 180) / Math.PI + 450) % 360;
    sat = Math.min(1, Math.hypot(x, y) / radius);
    const d = sat * radius;
    knob.hidden = false;
    knob.style.left = radius + d * Math.cos(((hue - 90) * Math.PI) / 180) + "px";
    knob.style.top = radius + d * Math.sin(((hue - 90) * Math.PI) / 180) + "px";
    change(hsl(hue, sat, light), true);
  }
  wheel.addEventListener("pointerdown", (e) => {
    wheel.setPointerCapture(e.pointerId);
    pick(e);
  });
  wheel.addEventListener("pointermove", (e) => {
    if (wheel.hasPointerCapture(e.pointerId)) pick(e);
  });
  bright.oninput = () => {
    light = +bright.value / 100;
    change(hsl(hue, sat, light), true);
  };
  code.oninput = () => {
    if (/^#?[0-9a-f]{6}$/i.test(code.value)) change("#" + code.value.slice(-6));
  };
  code.onfocus = () => code.select();
  knob.hidden = true;
  dot.style.background = base;
}
function team() {
  pane.replaceChildren(
    sub(
      "Jeder Agent hat sein eigenes Wissen, Modell und seine eigenen Freigaben.",
    ),
  );
  for (let a of S.agents)
    pane.append(
      item(
        mini(a),
        a.name,
        (a.star ? "Favorit · " : "") +
          (model(a)?.name || "Modell wählen") +
          (a.links?.length ? " · " + a.links.length + " im Team" : ""),
        () => editAgent(a),
      ),
    );
  pane.append(btn("Neuer Agent", () => editAgent(), "tinted", "plus"));
}
function erase(kind, id, warning, back, after) {
  confirmAction(
    "Eintrag löschen?",
    warning,
    "Löschen",
    async () => {
      await api("remove", { kind, id });
      close();
      await reload();
      if (after) await after();
    },
    back,
  );
}
// Shape, colour and a live figure with the animation scenes; changes go into a.
function lookEditor(a, extra = {}) {
  const display = make("canvas", "stage"),
    grid = make("div", "grid");
  C.append(display);
  // Scenes as chips instead of a system dropdown.
  const scene = { value: 0 },
    chips = make("div", "scene-chips");
  scenes.forEach((label, i) => {
    const b = btn(label, () => {
      scene.value = i;
      for (const c of chips.children) c.classList.toggle("on", c === b);
      paint();
    }, "chip" + (i === 0 ? " on" : ""));
    chips.append(b);
  });
  C.append(chips, head("Form"), grid);
  preview = Motion.mount(display);
  preview.level(0.65);
  function paint() {
    const others = (a.links || []).map((id) => agent(id)).filter(Boolean);
    if (!others.length)
      others.push(
        { shape: 9, color: "#ff915c" },
        { shape: 2, color: "#3ed4b8" },
      );
    preview.show([a, ...others.slice(0, 2)], +scene.value, { ...S.prefs, ...extra });
    grid.replaceChildren(
      ...Motion.names.map((label, i) => {
        const b = btn("", () => {
          a.shape = i;
          paint();
        });
        b.append(mini({ ...a, shape: i }));
        b.ariaLabel = label;
        b.ariaPressed = String(a.shape === i);
        return b;
      }),
    );
  }
  paint();
  C.append(head("Farbe"));
  colors(a.color, (v) => {
    a.color = v;
    paint();
  });
  return paint;
}

// Design → Figur: the look of the current agent, with the gradient switch, live.
function figure(id = owner) {
  const a = structuredClone(agent(id));
  sheet("Figur · " + a.name);
  const extra = { gradient: !!S.prefs.gradient };
  const paint = lookEditor(a, extra);
  C.append(head("Farbverlauf"));
  const grad = toggle("Farbverlauf", extra.gradient);
  C.append(sub("Die Farbe läuft von unten dunkler nach oben heller."));
  grad.addEventListener("change", () => {
    extra.gradient = grad.checked;
    paint();
  });
  action("Speichern", async () => {
    await api("saveAgent", a);
    if (grad.checked !== !!S.prefs.gradient) await prefs({ gradient: grad.checked });
    close();
    await reload();
  });
}

function editAgent(original, back) {
  sheet(original ? "Agent bearbeiten" : "Agent erstellen", back);
  let a = original
    ? structuredClone(original)
    : {
        name: "",
        id: uid(),
        shape: S.agents.length % 10,
        color: tones[S.agents.length % 6],
        permit: { knowledge: "allow" },
        role: "",
        links: [],
        model: agent()?.model,
      };
  if (!original) lookEditor(a);
  else
    C.append(
      item(mini(a), "Aussehen", "Form, Farbe und Farbverlauf unter Design → Figur", () => figure(a.id)),
    );
  let name = field("Name", a.name),
    fav = toggle("Als Favorit anzeigen", a.star),
    role = field("Aufgabe und Anweisungen", a.role, "area");
  name.maxLength = 60;
  role.maxLength = 6000;
  let models = select(
    "Modell",
    {
      "": "Später wählen",
      ...Object.fromEntries(S.models.map((m) => [m.id, m.name])),
    },
    a.model,
  );
  C.append(
    sub(
      "Das Modell verarbeitet auch Gesprächsverlauf, freigegebenes Wissen, Bilder und Werkzeugergebnisse. Bei externen Modellen verlassen diese Daten das Gerät.",
    ),
  );
  const fallback = select("Wenn Ollama nicht erreichbar ist", {
    "": "Anhalten und Fehler anzeigen",
    ...Object.fromEntries(S.models.filter(m => m.type === "local").map(m => [m.id, m.name + " · auf diesem Handy"]))
  }, a.fallback || "");
  const allowed = {};
  C.append(head("Was darf " + (a.name || "der Agent") + "?"));
  const readPermit = permissionEditor(a.permit);
  C.append(
    head("Delegation"),
    sub(
      "Nur ausgewählte Agenten dürfen übernehmen. Die strengste Regel der Kette gilt. Der Teilauftrag geht an das Modell des jeweiligen Agenten.",
    ),
  );
  for (let other of S.agents)
    if (other.id !== a.id)
      allowed[other.id] = toggle(
        other.name + " · " + (model(other)?.name || "Kein Modell"),
        a.links?.includes(other.id),
      );
  if (original) C.append(item("moon", "Träumen", dreams[a.dream || "off"] + " · eigene Seite", () => dream()));
  if (original) {
    C.append(
      btn(
        "Gespräch öffnen",
        async () => {
          await switchTo(a.id);
          go(0);
        },
        "tinted",
        "chat",
      ),
    );
    if (S.agents.length > 1)
      C.append(
        btn(
          "Agent entfernen",
          () =>
            erase(
              "agent",
              a.id,
              "Alle Gespräche, Bilder und das Wissen dieses Agenten werden gelöscht.",
              () => editAgent(original),
              () => switchTo(owner),
            ),
          "plain danger",
        ),
      );
  }
  action("Speichern", async () => {
    a.name = name.value.trim();
    a.model = models.value;
    a.fallback = fallback.value;
    a.star = fav.checked;
    a.role = role.value;
    a.dream = original ? original.dream : "auto";
    a.permit = readPermit();
    a.links = Object.keys(allowed).filter((k) => allowed[k].checked);
    await api("saveAgent", a);
    close();
    await reload();
    if (!original) await switchTo(a.id);
  });
}
// Settings, grouped the way people look for things: who Kyce is, how it looks, your data,
// messages and phone, connections and models, and the system around it.
function settings() {
  const t = S.links.find((x) => x.id === "titan");
  pane.replaceChildren(
    head(agent().name),
    item(mini(agent()), "Profil und Team", "Name, Aufgabe und Delegation", () => editAgent(agent())),
    item("model", "Modell", model()?.name || "Jetzt wählen", chooseModel),
    item("lock", "Berechtigungen", "Was darf " + agent().name + "?", () => rights()),
    item("moon", "Träumen", dreams[agent().dream || "off"] + " · Erinnerungen ansehen und ändern", () => dream()),
    head("Design"),
    item("star", "Figur", "Form, Farbe und Farbverlauf", () => figure()),
    item("sun", "Darstellung", "Chat-Design, Hell/Dunkel, Akzentfarbe, Animationen", appearance),
    item("edit", "Vorschläge", "Ideen auf dem Startbildschirm", ideaPrefs),
    head("Chats und Daten"),
    ...(t?.state === "paired" ? [item("download", "Offline verfügbar", "Mails, Fotos und Dateien von TitanOS auswählen",offlinePage),item("chat","TitanOS-Auftrag vormerken","Auch ohne Empfang",outboxPage)] : []),
    item("chat", "Chats verwalten", "Öffnen, teilen, einzeln oder alle löschen", () => chatsManage()),
    item("book", "Wissen", "Dokumente, Notizen und Suche", () => (close(), go(2))),
    item("folder", "Projekte", "Listen, Notizen, Dateien", () => projectsList()),
    item("download", "Sicherung", "Datei, WebDAV/TitanOS und Cloud-Ordner", backup),
    head("Nachrichten und Telefon"),
    item("mail", "Nachrichten", "Messenger zum Senden, Antwortvorschläge", () => messagesPrefs()),
    item("star", "Standard-Apps und Orte", "Musik, Radio, Navigation, Anrufe; Zuhause und Arbeit", () => appsPrefs()),
    item("phone", "Android", "Apps, Geräteaktionen und Systemrechte", () => androidMenu()),
    item("bell", "Proaktive Hinweise", proactiveLine(), hintPrefs),
    item("bell", "Benachrichtigungen", S.notifications ? "Aktiv · Kanäle anpassen" : "Tippen zum Aktivieren", notificationPrefs),
    head("Verbindungen und KI"),
    item("link", "Verbindungen", (t?.state === "paired" ? "TitanOS gekoppelt · " : "TitanOS, ") + "E-Mail, Home Assistant, MCP", () => links()),
    item("search", "Websuche und Wetter", searchProvider(), () => webTools()),
    item("model", "Modelle", "Auf dem Handy, Ollama und Cloud", models),
    head("System"),
    item("wave", "Sprache und Assistent", "Spracherkennung, Ein-Taste, Assistenz-App", system),
    item("lock", "Rechte einrichten", "Sonderrechte Schritt für Schritt", () => rightsSetup()),
    item("dots", "Über Kyce", "Version " + (S.version || "") + " · Updates · Drittsoftware", about),
  );
}

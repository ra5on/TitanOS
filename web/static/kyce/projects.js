// Projects: folders with a checklist, notes and their own chats. A project chat's thread id
// starts with "p_<project>_", so the agent sees the list there and "Bremsen sind fertig" works.
const projectOf = (t = thread) => (t?.startsWith("p_") ? t.split("_")[1] : "");

async function projectsList() {
  const list = await api("projects");
  sheet("Projekte", () => openDrawer());
  C.append(
    sub(
      "Ein Projekt sammelt Liste, Notizen und eigene Chats. Kyce kennt darin den Stand, hakt auf Zuruf ab („Bremsen sind fertig“) und fragt nach, wenn länger nichts passiert ist.",
    ),
  );
  for (const p of list) {
    const open = p.items.filter((x) => !x.done).length,
      done = p.items.length - open;
    const dot = make("span", "project-dot");
    dot.style.background = p.color || "var(--accent)";
    C.append(
      item(
        dot,
        p.name,
        p.items.length
          ? open
            ? open + " offen · " + done + " erledigt"
            : "Alles erledigt"
          : "Noch keine Punkte",
        () => projectView(p.id),
      ),
    );
  }
  if (!list.length) C.append(make("div", "empty", "Noch keine Projekte"));
  action("Neues Projekt", () => projectEdit({ items: [] }));
}

async function projectView(id) {
  const p = (await api("projects")).find((x) => x.id === id);
  if (!p) return projectsList();
  sheet(p.name, projectsList);
  const open = p.items.filter((x) => !x.done),
    done = p.items.filter((x) => x.done);
  if (p.notes) C.append(make("p", "project-notes", p.notes));
  if (p.items.length) {
    const bar = make("div", "project-bar"),
      fill = make("span");
    fill.style.width = Math.round((100 * done.length) / p.items.length) + "%";
    bar.append(fill);
    C.append(bar, sub(done.length + " von " + p.items.length + " erledigt"));
  }
  C.append(
    btn(
      "Neuer Chat im Projekt",
      () => {
        close();
        return jumpChat(owner, "p_" + p.id + "_" + uid());
      },
      "primary",
      "chat",
    ),
  );
  C.append(head("Liste"));
  const check = (it) => {
    const box = make("input");
    box.type = "checkbox";
    box.checked = !!it.done;
    const label = make("label", "check" + (it.done ? " done" : ""), box, make("span", "grow", it.text));
    if (it.done && it.by) label.append(make("small", "", it.by));
    box.onchange = safe(async () => {
      label.classList.toggle("done", box.checked);
      await api("checkItem", { project: p.id, item: it.id, done: box.checked });
      if (box.checked) navigator.vibrate?.(10);
      // Re-sort after the tick animation, unless the user has moved on meanwhile.
      const v = panelVersion;
      setTimeout(() => modal.open && panelVersion === v && safe(projectView)(p.id), 260);
    });
    return label;
  };
  for (const it of open) C.append(check(it));
  const add = make("input");
  add.placeholder = "Neuer Punkt";
  add.enterKeyHint = "done";
  const addNow = safe(async () => {
    const text = add.value.trim();
    if (!text) return;
    // Fresh copy: ticks made meanwhile (chat, dreaming) must survive; files stay on the server.
    const { files, ...fresh } = (await api("projects")).find((x) => x.id === p.id) || p;
    fresh.items.push({ text, done: false });
    await api("saveProject", fresh);
    await projectView(p.id);
  });
  add.onkeydown = (e) => e.key === "Enter" && addNow();
  C.append(make("div", "add-row", add, ico("plus", "Hinzufügen", addNow)));
  if (done.length) {
    C.append(head("Erledigt"));
    for (const it of done) C.append(check(it));
  }
  // Files and photos: photos as a grid, other files as rows; readable texts become knowledge.
  const files = p.files || [];
  C.append(head("Dateien und Fotos"));
  const pics = files.filter((f) => f.type === "image");
  if (pics.length) {
    const grid = make("div", "project-photos");
    for (const f of pics) {
      const b = btn("", () => projectPhoto(p, f), "photo-tile");
      b.append(image(f.media));
      b.ariaLabel = f.name;
      grid.append(b);
    }
    C.append(grid);
  }
  for (const f of files.filter((x) => x.type !== "image"))
    C.append(
      item(
        "file",
        f.name,
        [f.size ? (f.size > 1e6 ? (f.size / 1e6).toFixed(1).replace(".", ",") + " MB" : Math.max(1, Math.round(f.size / 1e3)) + " KB") : "", f.doc ? "im Wissen durchsuchbar" : ""]
          .filter(Boolean)
          .join(" · "),
        () => projectFileMenu(p, f),
      ),
    );
  C.append(
    btn(
      "Dateien oder Fotos hinzufügen",
      async () => {
        const added = await api("pick", { mode: "projectFile", project: p.id, owner });
        if (added) tell(added === 1 ? "Hinzugefügt" : added + " Dateien hinzugefügt");
        await projectView(p.id);
      },
      "tinted",
      "plus",
    ),
  );
  if (S.links.some((x) => x.id === "titan" && x.state === "paired"))
    C.append(
      btn(
        "Als TitanOS-Notiz",
        async () => {
          tell("Notiz „" + (await api("projectToNote", { project: p.id })) + "“ in TitanOS aktualisiert");
        },
        "plain",
        "file",
      ),
    );
  if (S.links.some((x) => x.id === "dav"))
    C.append(
      btn(
        "In TitanOS ablegen",
        async () => {
          tell("Wird abgelegt …");
          tell("In TitanOS: " + (await api("projectToTitan", { project: p.id })));
        },
        "plain",
        "link",
      ),
      sub("Legt Liste.md (Notizen und Liste) und alle Dateien im WebDAV-Ordner unter Kyce-Projekte ab, Notizen-App und Dateien in TitanOS zeigen sie dann."),
    );
  // All chats of the project, not only those among the newest 60.
  const chats = [];
  for (let offset = 0; offset < 600; offset += 60) {
    const page = await api("threads", { query: "", offset });
    chats.push(...page.filter((t) => projectOf(t.thread) === p.id));
    if (page.length < 60) break;
  }
  if (chats.length) {
    C.append(head("Chats"));
    for (const t of chats)
      C.append(item("chat", t.title || "Gespräch", agent(t.owner)?.name || "", () => (close(), jumpChat(t.owner, t.thread))));
  }
  C.append(
    head("Projekt"),
    item("edit", "Bearbeiten", "Name, Notizen, Nachfragen", () => projectEdit(p)),
  );
}

function projectPhoto(p, f) {
  sheet(f.name, () => projectView(p.id));
  C.append(image(f.media, "project-photo-big"));
  C.append(
    btn(
      "Im Projekt-Chat dazu fragen",
      async () => {
        close();
        await jumpChat(owner, "p_" + p.id + "_" + uid());
        photo = await api("copyPhoto", { photo: f.media });
        renderChat();
        entry.focus();
      },
      "primary",
      "chat",
    ),
    btn("Auf dem Handy sichern", () => pick("savePhoto", { id: f.media }), "plain", "download"),
    btn(
      "Aus dem Projekt entfernen",
      async () => {
        await api("dropProjectFile", { project: p.id, file: f.id });
        await projectView(p.id);
      },
      "plain danger",
    ),
  );
}

function projectFileMenu(p, f) {
  sheet(f.name, () => projectView(p.id));
  C.append(
    item("file", "Öffnen", "Mit einer passenden App ansehen", () => api("openProjectFile", { project: p.id, file: f.id })),
    f.doc
      ? sub("Der Text dieser Datei ist im Wissen. Im Projekt-Chat kann Kyce daraus antworten.")
      : sub("Diese Datei liegt im Projekt; ihr Inhalt ist nicht als Text lesbar."),
    btn(
      "Aus dem Projekt entfernen",
      async () => {
        await api("dropProjectFile", { project: p.id, file: f.id });
        await projectView(p.id);
      },
      "plain danger",
    ),
  );
}

function projectEdit(p) {
  sheet(p.id ? "Projekt bearbeiten" : "Neues Projekt", p.id ? () => projectView(p.id) : projectsList);
  const name = field("Name", p.name || ""),
    notes = field("Notizen, Ziel, Maße, Teilenummern …", p.notes || "", "area");
  if (!p.id && p.items.length)
    C.append(sub(p.items.length + " Punkte aus der Antwort kommen auf die Liste: " + short(p.items.map((x) => x.text).join(", "), 140)));
  const list = p.id ? null : field(p.items.length ? "Weitere Punkte, einer pro Zeile" : "Punkte, einer pro Zeile (optional)", "", "area");
  const nudge = toggle("Kyce darf nachfragen, wenn länger nichts passiert", p.nudge !== false);
  let color = p.color || tones[0];
  const swatches = make("div", "row swatches");
  for (const t of tones) {
    const b = btn("", () => {
      color = t;
      for (const x of swatches.children) x.classList.toggle("on", x === b);
    }, "swatch" + (t === color ? " on" : ""));
    b.style.background = t;
    b.ariaLabel = "Farbe " + t;
    swatches.append(b);
  }
  C.append(head("Farbe"), swatches);
  if (p.id)
    C.append(
      btn(
        "Projekt löschen",
        () =>
          confirmAction(
            "Projekt löschen?",
            "„" + p.name + "“ mit Liste, Notizen, Dateien und Fotos wird gelöscht. Die Chats bleiben erhalten.",
            "Löschen",
            async () => {
              await api("dropProject", { project: p.id });
              projectChip();
              await projectsList();
            },
            () => projectEdit(p),
          ),
        "plain danger",
      ),
    );
  action("Speichern", async () => {
    const now = p.id ? (await api("projects")).find((x) => x.id === p.id) || p : p;
    const { files, ...base } = now;
    const items = [...(base.items || [])];
    if (list) for (const t of list.value.split("\n").map((x) => x.trim()).filter(Boolean)) items.push({ text: t, done: false });
    const saved = await api("saveProject", { ...base, name: name.value.trim(), notes: notes.value.trim(), nudge: nudge.checked, color, items });
    projectChip();
    await projectView(saved.id);
  });
}

// "Als Projekt speichern" under answers with a list: the points become a new project, or in a
// project chat they go onto its list.
function listTile(j) {
  const points = [...(j.answer || "").matchAll(/^\s*(?:[-•*]|\d+\.)\s+(.+)$/gm)]
    .map((m) => m[1].replace(/\*\*/g, "").replace(/\s*\[\d+(?:,\s*\d+)*\]/g, "").replace(/:\s*$/, "").trim())
    .filter((x) => x.length > 1)
    .slice(0, 40);
  if (points.length < 3) return null;
  const own = projectOf(j.thread);
  if (own)
    return [
      "Auf die Projektliste",
      safe(async () => {
        const p = (await api("projects")).find((x) => x.id === own);
        if (!p) return;
        p.items.push(...points.map((text) => ({ text: text.slice(0, 200), done: false })));
        await api("saveProject", p);
        tell(points.length + " Punkte auf der Liste");
      }),
    ];
  return [
    "Als Projekt speichern",
    () =>
      projectEdit({
        name: short(
          (j.question || "")
            .replace(/^(?:erstell\w*|mach\w*|schreib\w*) (?:mir )?(?:eine )?(?:liste|checkliste) (?:für|zu|zum|zur) /i, "")
            .replace(/^(?:die|der|das|den|dem|meine?[nm]?|unsere?[nm]?)\s+/i, "")
            .replace(/[?.!]+$/, "")
            .replace(/^./, (c) => c.toUpperCase()),
          60,
        ),
        items: points.map((text) => ({ text: text.slice(0, 200), done: false })),
      }),
  ];
}

// In a project chat the composer shows which project Kyce works in; a tap opens it.
function projectChip() {
  $("#projectChip")?.remove();
  const id = projectOf();
  if (!id || document.body.classList.contains("quick")) return;
  api("projects").then((list) => {
    const p = list.find((x) => x.id === id);
    if (!p || projectOf() !== id || $("#projectChip")) return;
    const chip = btn("Projekt · " + p.name, () => projectView(p.id), "chip on", "folder");
    chip.id = "projectChip";
    $("#composer").prepend(chip);
  });
}

// Initiative on a fresh chat: one question about an untouched project, or a dated memory that
// is close. Answers are tiles; nothing happens without a tap.
async function nudgeCard(box) {
  if (document.body.classList.contains("quick") || !model()) return;
  if (await setupCard(box)) return;
  let n;
  try {
    n = await api("nudge", { owner });
  } catch {
    return;
  }
  if (!n || !box.isConnected) return;
  const card = make("div", "nudge");
  const text = make("div", "nudge-text");
  inline(text, n.text);
  const tiles = make("div", "follow");
  const done = (msg) => {
    card.classList.add("out");
    if (msg) tell(msg);
    setTimeout(() => card.remove(), 260);
  };
  if (n.kind === "project") {
    for (const it of n.items)
      tiles.append(
        btn("✓ " + it.text, async (e) => {
          const tile = e.currentTarget;
          await api("checkItem", { project: n.project, item: it.id, done: true });
          tile.remove();
          navigator.vibrate?.(10);
          if (!tiles.querySelector(".tick")) done("Abgehakt. Weiter so!");
        }, "chip tick"),
      );
    tiles.append(
      btn("Noch nicht", () => done(), "chip"),
      btn("Projekt öffnen", () => projectView(n.project), "chip"),
    );
    api("nudged", { project: n.project });
  } else {
    tiles.append(
      btn("Erinnerung anlegen", () => {
        entry.value = "Erinnere mich ";
        fit();
        entry.focus();
        done();
      }, "chip"),
      btn("Danke", () => done(), "chip"),
    );
    api("nudged", { doc: n.doc });
  }
  card.append(text, tiles);
  box.prepend(card);
}

// Start screen while special rights are missing: one card, "Später" hides it for a day,
// "Nicht mehr anzeigen" for good.
async function setupCard(box) {
  if (S.prefs.hints?.setup === false || Date.now() - (S.prefs.hints?.setupLater || 0) < 864e5) return false;
  let caps;
  try {
    caps = await api("capabilities");
  } catch {
    return false;
  }
  const missing = specialSteps(caps).filter((x) => x.done === false);
  if (!missing.length || !box.isConnected) return false;
  const card = make("div", "nudge");
  const text = make("div", "nudge-text");
  inline(
    text,
    "Für alle Funktionen fehlen noch **" + missing.length + (missing.length === 1 ? " Sonderrecht" : " Sonderrechte") + "**: " + missing.map((x) => x.title).join(", ") + ".",
  );
  const tiles = make("div", "follow");
  const hide = async (value) => {
    await prefs({ hints: { ...(S.prefs.hints || {}), ...value } });
    card.classList.add("out");
    setTimeout(() => card.remove(), 260);
  };
  tiles.append(
    btn("Einrichten", () => rightsSetup(), "chip", "lock"),
    btn("Später", () => hide({ setupLater: Date.now() }), "chip"),
    btn("Nicht mehr anzeigen", () => hide({ setup: false }), "chip"),
  );
  card.append(text, tiles);
  box.prepend(card);
  return true;
}

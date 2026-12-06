// Jobs: task list, sources, the job detail view (Ablauf) and schedules.
"use strict";
let taskMore = [];
function tasks() {
  let all = [...jobs, ...taskMore],
    prio = { waiting: 3, running: 2, queued: 1 };
  all.sort(
    (a, b) => (prio[b.status] || 0) - (prio[a.status] || 0) || b.time - a.time,
  );
  let list = all.map((j) =>
    item(
      j.kind === "download"
        ? "download"
        : agent(j.owner)
          ? mini(agent(j.owner))
          : "jobs",
      short(j.question),
      statusText[j.status] +
        " · " +
        (open(j) ? short(j.progress, 75) : fmt(j.time)),
      () => inspect(j.id),
    ),
  );
  list.forEach((b, i) =>
    b
      .querySelector("b")
      .classList.toggle("shimmer", all[i].status === "running"),
  );
  pane.replaceChildren(btn("Zeitpläne", plans, "tinted", "bell"), ...list);
  if (!list.length)
    pane.append(
      make(
        "p",
        "empty",
        "Sobald dein Agent loslegt, findest du hier die einzelnen Schritte.",
      ),
    );
  if (all.length && all.length % 45 === 0)
    pane.append(
      btn("Weitere laden", async () => {
        taskMore.push(...(await api("jobs", { offset: all.length })));
        tasks();
      }),
    );
  if (!S.notifications)
    pane.append(
      btn("Benachrichtigungen aktivieren", notices, "tinted", "bell"),
    );
}
function showSources(j) {
  sheet("Quellen", () => inspect(j.id));
  for (let s of j.sources || [])
    C.append(
      item("link", "[" + s.n + "] " + s.title, s.type + " · " + s.url, () =>
        api(s.url.startsWith("geo:") ? "geo" : "browser", { url: s.url }),
      ),
    );
}
let jobKey, jobAnswer, sceneData;
async function inspect(id) {
  sheet("Auftragsablauf");
  detail = id;
  jobKey = null;
  let stage = make("canvas", "stage");
  C.append(stage);
  preview = Motion.mount(stage);
  sceneData = make("div", "col");
  C.append(sceneData);
  await fillJob(id);
}
async function fillJob(id) {
  const j = await api("job", { id });
  if (detail !== id) return;
  let a = agent(j.owner) || agent(),
    other = agent(j.acting);
  if (j.kind !== "download" || j.status !== "running" || lowMotion())
    preview.show(
      party(j, a, other),
      !open(j) && j.status !== "done" ? 0 : (j.scene ?? 0),
      S.prefs,
    );
  if (j.kind === "download" && j.status === "running") downloadPreview(j);
  const key = [
    j.id,
    j.status,
    j.progress,
    j.run,
    j.log?.length,
    j.sources?.length,
  ].join(":");
  if (key === jobKey) {
    if (jobAnswer && j.answer !== jobAnswer.value) {
      jobAnswer.value = j.answer;
      prose(jobAnswer, j.answer || "");
    }
    return;
  }
  jobKey = key;
  let block = sceneData;
  block.replaceChildren();
  foot.replaceChildren();
  block.append(
    sub(statusText[j.status] + " · " + fmt(j.time)),
    make("b", j.status === "running" ? "shimmer" : "", j.progress),
  );
  if (j.kind === "download" && j.status === "running" && !lowMotion())
    block.append(
      sub(
        "Animationsvorschau · Der Download läuft auch bei geschlossenem Dialog weiter.",
      ),
    );
  if (j.status === "waiting") {
    let cmd = j.pending,
      params = cmd.args || {},
      who = other || a;
    let link = cmd.tool.startsWith("mcp")
      ? S.links.find((x) => x.id === params.server)
      : S.links.find((x) => x.type === cmd.tool.split("_")[0]);
    let to =
      cmd.tool === "delegate"
        ? (params.tasks || [params])
            .map((task) => agent(task.id))
            .filter(Boolean)
        : null;
    block.append(
      head(who.name + " bittet um Freigabe"),
      sub(
        to
          ? "An " +
              to
                .map((a) => a.name + " (" + (model(a)?.name || "–") + ")")
                .join(", ")
          : j.direct
            ? "Direkte Aktion ohne Modellaufruf" +
              (link ? " · " + (link.url || link.user || link.name) : "")
            : "Ergebnis geht an " +
              (model(who)?.name || "das Modell") +
              (link ? " · " + (link.url || link.user) : ""),
      ),
      reviewArgs(cmd),
    );
    if (!j.direct && cmd.tool === "device" && params.action === "agenda")
      block.append(
        sub(
          "Die Titel und Zeiten sichtbarer Kalendereinträge dieses Zeitraums werden an das Modell übergeben.",
        ),
      );
    if (cmd.tool === "web" && params.deep)
      block.append(
        sub(
          "Bis zu vier Suchanfragen und zwölf Quellen. Dabei können Modellkosten entstehen.",
        ),
      );
    const decide = async (yes) => {
      await api("approve", { id: j.id, run: j.run, yes });
      jobKey = null;
      if (
        tab === 0 &&
        j.owner === owner &&
        j.thread === thread &&
        detail === j.id
      )
        close();
      await refresh();
    };
    action("Ablehnen", () => decide(false), "danger");
    action("Einmal erlauben", () => decide(true));
  } else if (open(j)) action("Stoppen", () => stopJob(j), "danger");
  else if (j.kind === "download") {
    action(j.status === "done" ? "Modell wählen" : "Zum Katalog", async () => {
      await sync();
      let m = S.models.find((m) => m.id === j.file);
      m ? editModel(m) : catalog();
    });
  } else if (j.kind === "dream" && agent(j.owner))
    action("Erinnerungen", async () => {
      await switchTo(j.owner);
      go(2);
      dream();
    });
  else if (j.kind === "chat" && agent(j.owner))
    action("Zum Gespräch", async () => {
      await switchTo(j.owner, j.thread);
      go(0);
    });
  block.append(head("Auftrag"), make("div", "prose", j.question));
  if (j.sources?.length)
    block.append(
      btn(
        j.sources.length + " Quellen ansehen",
        () => showSources(j),
        "tinted",
        "book",
      ),
    );
  for (let line of j.log || [])
    block.append(
      make(
        "div",
        "mark",
        sub(
          new Date(line.time).toLocaleTimeString("de-DE") +
            " · " +
            (agent(line.who)?.name || "Kyce"),
        ),
        make("p", "", line.text),
      ),
    );
  jobAnswer = make("div", "answer");
  jobAnswer.value = j.answer;
  prose(jobAnswer, j.answer || "");
  block.append(jobAnswer);
  if (!open(j)) {
    if (j.kind === "chat")
      block.append(
        btn(
          "Frage erneut bearbeiten",
          async () => {
            await switchTo(j.owner, j.thread);
            go(0);
            entry.value = j.question;
            fit();
          },
          "plain",
          "edit",
        ),
      );
    block.append(
      btn(
        "Auftrag löschen",
        () =>
          erase(
            "job",
            j.id,
            "Frage, Antwort, Bilder und Ablauf werden gelöscht.",
            () => inspect(j.id),
            () => {
              taskMore = [];
              return refresh();
            },
          ),
        "plain danger",
      ),
    );
  }
}

async function plans() {
  sheet("Zeitpläne");
  let { epoch, plans: all } = await api("plans");
  C.append(
    sub(
      "Die Planung läuft auf diesem Gerät. Android kann den Start verschieben. Änderungen an Agenten oder Zugängen pausieren bestehende Pläne.",
    ),
  );
  for (let p of all)
    C.append(
      item(
        "bell",
        short(p.question),
        (p.epoch !== epoch
          ? "Pausiert"
          : p.error
            ? "Übersprungen"
            : p.daily
              ? "Täglich"
              : "Einmalig") +
          " · " +
          agent(p.owner)?.name +
          " · " +
          fmt(p.when),
        () => newPlan(p),
      ),
    );
  action("Auftrag planen", () => newPlan());
}
function newPlan(p = {}) {
  sheet("Auftrag planen", plans);
  const who = select(
    "Agent",
    Object.fromEntries(
      S.agents.map((a) => [
        a.id,
        a.name + " · " + (model(a)?.name || "Kein Modell"),
      ]),
    ),
    p.owner || owner,
  );
  const prompt = field("Auftrag", p.question, "area"),
    m = select(
      "Arbeitsweise",
      { "": "Automatisch", search: "Websuche", deep: "Deep Research" },
      p.mode,
    );
  const next = new Date(Math.max(p.when || 0, Date.now() + 3600 * 1000));
  const when = field(
    "Frühester Start",
    new Date(next.getTime() - next.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16),
    "datetime-local",
  );
  const daily = toggle("Etwa alle 24 Stunden wiederholen", p.daily),
    charge = toggle("Nur beim Laden", p.charge);
  C.append(
    sub(
      "Die Modell- und Werkzeugfreigaben des Agenten gelten auch im Hintergrund. Externe Aufrufe können Kosten verursachen. Ein bereits beschäftigter Agent überspringt den Termin.",
    ),
  );
  if (p.error) C.append(sub(p.error));
  if (p.id)
    C.append(
      btn(
        "Zeitplan löschen",
        async () => {
          await api("dropPlan", { id: p.id });
          await plans();
        },
        "plain danger",
      ),
    );
  action("Aktivieren", async () => {
    if (
      !prompt.value.trim() ||
      !when.value ||
      Date.parse(when.value) <= Date.now()
    )
      throw new Error("Auftrag und künftigen Zeitpunkt eingeben.");
    if (!model(agent(who.value)))
      throw new Error("Dem Agenten zuerst ein Modell zuweisen.");
    await offerNotifications();
    // New plan first: if it is refused, the old one is still there.
    await api("plan", {
      owner: who.value,
      question: prompt.value.trim(),
      mode: m.value,
      when: Date.parse(when.value),
      charge: charge.checked,
      daily: daily.checked,
    });
    if (p.id) await api("dropPlan", { id: p.id });
    await plans();
  });
}

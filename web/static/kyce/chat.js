// Chat: feed scrolling, greeting and the presence line. Answers: chat-answer.js; turns and
// the feed: chat-turn.js; composer, sending and attachments: chat-compose.js.
"use strict";
// A touch freezes the visible answer immediately. A deliberate return to the end reattaches it.
let follow = true,
  finger = false,
  downY = 0,
  moved = false,
  holdAt = 0,
  program = -1;
const bottom = $("#bottom"),
  atEnd = () => feed.scrollHeight - feed.scrollTop - feed.clientHeight <= 7;
// A scroll event may be coalesced with the next streamed packet. Check
// against the old content height before increasing it.
function beforeAppend() {
  if (tab || finger || !feed.clientHeight || !feed.children.length) return;
  if (atEnd()) follow = true;
  else if (program >= 0 && feed.scrollTop < program - 8) follow = false;
}
function scrollEnd() {
  if (follow && !finger && !window.getSelection()?.toString()) {
    feed.scrollTop = feed.scrollHeight;
    program = feed.scrollTop;
  }
  bottom.hidden = atEnd() || !feed.children.length;
}
document.addEventListener(
  "touchstart",
  (e) => {
    if (tab || modal.open || drawer.open) return;
    finger = true;
    downY = e.touches[0].pageY;
    holdAt = Date.now();
    moved = false;
  },
  { passive: true },
);
document.addEventListener(
  "touchmove",
  (e) => {
    if (finger && Math.abs(e.touches[0].pageY - downY) > 5) {
      moved = true;
      follow = false;
    }
  },
  { passive: true },
);
for (let k of ["touchend", "touchcancel"])
  document.addEventListener(
    k,
    (e) => {
      if (!finger || e.touches.length) return;
      finger = false;
      if (moved || Date.now() - holdAt > 240) follow = atEnd();
      scrollEnd();
    },
    { passive: true },
  );
feed.onscroll = () => {
  if (Math.abs(feed.scrollTop - program) > 1 || finger) {
    program = -1;
    follow = atEnd();
    bottom.hidden = follow;
  }
};
bottom.append(glyph("down"));
bottom.onclick = () => {
  follow = true;
  scrollEnd();
};
new ResizeObserver(scrollEnd).observe(feed);
function party(j, a, child) {
  if (j?.batch)
    return [
      a,
      ...j.batch
        .slice(0, 2)
        .map((id) => agent(id))
        .filter(Boolean),
    ];
  return child && child.id !== a.id ? [a, child] : [a];
}
// A greeting for the start screen that fits the time of day; a new one for every new chat,
// stable within a chat (picked by the chat's id, so it does not flicker while rendering).
const greetings = {
  morning: ["Guten Morgen!", "Schon wach?", "Kaffee läuft?", "Morgen! Was steht heute an?", "Frisch in den Tag", "Na, ausgeschlafen?", "Was planst du heute?"],
  noon: ["Mahlzeit!", "Halbzeit für heute", "Kurze Pause?", "Was steht an?", "Wie läuft der Tag?", "Mittag! Womit kann ich helfen?"],
  afternoon: ["Was steht an?", "Wie läuft’s?", "Noch was zu erledigen?", "Kaffee und Kuchen?", "Endspurt für heute?", "Womit kann ich helfen?"],
  evening: ["Guten Abend!", "Feierabend?", "Wie war dein Tag?", "Ganz entspannt heute?", "Was machen wir heute Abend?", "Noch was vor?"],
  night: ["Na, Nachteule?", "Noch wach?", "Nachtschicht?", "Schlaflos?", "Späte Runde?", "Die Sterne sind draußen", "Psst, die anderen schlafen"],
  weekend: ["Schönes Wochenende!", "Wochenende! Was steht an?", "Endlich Wochenende", "Ausflug geplant?"],
  friday: ["Fast Wochenende!", "Freitag! Was steht noch an?"],
  monday: ["Neue Woche, neues Glück", "Montag. Wir schaffen das."],
};
function greeting() {
  const now = new Date(),
    h = now.getHours(),
    day = now.getDay();
  let pool =
    h >= 23 || h < 5 ? greetings.night
    : h < 11 ? greetings.morning
    : h < 14 ? greetings.noon
    : h < 18 ? greetings.afternoon
    : greetings.evening;
  // Now and then the day itself: weekend, Friday afternoon, Monday morning.
  if ((day === 0 || day === 6) && h >= 8 && h < 20) pool = pool.concat(greetings.weekend);
  if (day === 5 && h >= 12) pool = pool.concat(greetings.friday);
  if (day === 1 && h < 12) pool = pool.concat(greetings.monday);
  let seed = 0;
  for (const c of String(thread || "")) seed = (seed * 31 + c.charCodeAt(0)) >>> 0;
  return pool[seed % pool.length];
}
function presence() {
  const a = agent();
  if (!a) return;
  const j = pending || recent.find((x) => open(x) && x.kind === "dream");
  let sc =
    mic || talking
      ? 1
      : j
        ? (j.scene ?? 2)
        : recent[0]?.status === "done" && Date.now() - recent[0].end < 1900
          ? 7
          : 0;
  const download = jobs.find((x) => x.kind === "download" && open(x));
  const demo =
    download?.status === "running" &&
    !j &&
    !mic &&
    !talking &&
    !chat.classList.contains("working") &&
    !S.prefs.reduced &&
    !matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (demo) {
    sc = Math.floor((Date.now() - download.time) / 4300) % scenes.length;
    live.level(0.68);
  }
  const busy = !!(mic || talking || j);
  chat.classList.toggle("busy", busy);
  $("#presence").classList.toggle(
    "shimmer",
    !mic && !talking && (j || download)?.status === "running",
  );
  const label = mic
    ? "Ich höre zu"
    : talking
      ? "Spricht · Tippen zum Stoppen"
      : j
        ? j.status === "running" && j.scene === 5 && j.answer
          ? "Schreibt die Antwort"
          : j.progress
        : download
          ? download.progress + " · " + download.question
          : !model()
            ? "Lokal auf dem Handy oder mit einem Server"
            : S.prefs.modelLine === "hide"
              ? ""
              : S.prefs.modelLine === "custom"
                ? S.prefs.modelText || ""
                : model().name;
  let child = j && agent(j.acting);
  live.show(
    demo
      ? [a, { color: "#dd9055", shape: 6 }, { color: "#42c59f", shape: 2 }]
      : party(j, a, child),
    sc,
    S.prefs,
  );
  $("#avatar").ariaLabel = a.name + " · " + scenes[sc];
  if (!demo && sc === 7)
    setTimeout(() => {
      if (S) presence();
    }, 2050);
  $("#greet").textContent = demo
    ? "Vorschau · " + scenes[sc]
    : mic
      ? "Sprich mit mir"
      : model()
        ? greeting()
        : "Willkommen bei Kyce";
  $("#presence").textContent = short(label, 70);
  $("#presence").hidden = !label;
  $("#presence").onclick = safe(() =>
    talking
      ? endLive()
      : j
        ? inspect(j.id)
        : download
          ? inspect(download.id)
          : chooseModel(),
  );
  const first = $("#first"),
    key = [!!model(), !!download, S.models.length, thread, JSON.stringify(S.prefs.ideas || {})].join();
  if (first.dataset.key !== key) {
    first.dataset.key = key;
    first.replaceChildren();
    if (!model() && !download)
      first.append(
        btn(
          S.models.length ? "Modell wählen" : "Modell einrichten",
          chooseModel,
          "primary",
          "model",
        ),
      );
    first.append(btn("Werkzeuge", toolsMenu, "plain", "more"));
    // Five ideas, new on every fresh chat; editable under Einstellungen → Vorschläge.
    const pick = ideasFor();
    if (pick.length) {
      const ideas = make("div", "ideas");
      for (const [label, text] of pick)
        ideas.append(
          btn(label, () => {
            entry.value = text;
            fit();
            if (text.endsWith(" ")) entry.focus();
            else send();
          }, "chip"),
        );
      first.append(ideas);
    }
    nudgeCard(first);
  }
  $("#avatar").onclick = safe(() =>
    document.body.classList.contains("quick")
      ? api("expand", { owner, thread })
      : j
        ? inspect(j.id)
        : model()
          ? editAgent(agent())
          : chooseModel(),
  );
}

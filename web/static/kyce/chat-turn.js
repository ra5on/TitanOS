// Chat turns: one question and answer with tools and tiles, reply tiles and the feed.
"use strict";
function renderTurn(el, j) {
  if (!el.children.length) {
    el.append(make("div", "question", j.question));
    if (j.image) el.append(image(j.image));
    const thought = make("details", "thought");
    thought.append(make("summary", null, "Gedankengang"), make("div", "prose"));
    thought.hidden = true;
    el.append(thought, make("div", "answer"), make("div", "col"));
    holdMenu(el.querySelector(".question"), j, "question");
    holdMenu(el.querySelector(".answer"), j, "answer");
  }
  // Keep the job the long-press menu works on current.
  for (const node of el.querySelectorAll(".question, .answer")) node.job = j;
  const badge = el.querySelector(".answer");
  if (badge) badge.dataset.reaction = j.reaction || "";
  // Reasoning stays folded away; while the model only thinks, the summary says so.
  const thought = el.querySelector(".thought");
  if (thought) {
    thought.hidden = !j.thinking;
    const thinkingNow = open(j) && !j.answer;
    thought.classList.toggle("now", thinkingNow);
    thought.firstChild.textContent = thinkingNow ? "Denkt nach …" : "Gedankengang";
    if (j.thinking && thought.lastChild.textContent !== j.thinking)
      thought.lastChild.textContent = j.thinking;
  }
  const answer = el.querySelector(".answer"),
    extras = el.lastChild;
  const text = answerText(j);
  if (el.value !== text) {
    // New text types itself in when it arrives live; loading an old chat shows it at once.
    const live = el.value !== undefined || open(j);
    el.value = text;
    if (live && text) reveal(el, answer, text);
    else {
      el.shown = (text || "").length;
      prose(answer, text || "");
    }
  }
  // The battery card says it all; its text stays for reading aloud and copying.
  answer.hidden = !j.answer || (j.status === "done" && j.deviceDone?.action === "battery");
  const key = [j.status, j.progress, j.run, j.sources?.length].join("|");
  if (key === el.view) return;
  el.view = key;
  extras.replaceChildren();
  if (j.usedModel && j.status === "done") extras.append(make("small", "muted", j.usedModel));
  if (j.mirror) return;
  if (open(j)) {
    if (j.status === "waiting") {
      extras.append(
        btn(j.label + " · Prüfen", () => inspect(j.id), "tinted", "lock"),
      );
      // Reply choices: one tap sends that text instead of the suggestion.
      if (j.choices?.length && !j.autoAt) {
        const row = document.createElement("div");
        row.className = "choices";
        for (const text of j.choices.slice(0, 3))
          row.append(
            btn(text, async () => {
              await api("approve", { id: j.id, run: j.run, yes: true, text });
              el.view = null;
            }, "plain"),
          );
        extras.append(row);
      }
    }
    else
      extras.append(
        btn(
          j.status === "running" ? "Arbeitsschritte" : short(j.progress, 62),
          () => inspect(j.id),
          "plain",
          "jobs",
        ),
      );
  } else if (j.status !== "done") {
    extras.append(sub(j.progress));
    // A missing Android right: one tap to the matching settings page.
    const card = accessCard(accessFor(j.progress || ""));
    if (card) extras.append(card);
    extras.append(btn("Details", () => inspect(j.id), "plain"));
  }
  else {
    // A finished answer that still mentions a missing right gets the same shortcut.
    const card = j.status === "done" ? accessCard(accessFor(j.answer || "")) : null;
    if (card) extras.append(card);
    // Confirmation card for things Kyce set quietly: tap opens the clock or calendar.
    const did = j.deviceDone;
    const music =
      did && (did.action === "play" || (["spotify", "youtube"].includes(did.action) && did.play));
    if (j.status === "done" && did && (music || ["alarm", "timer", "event"].includes(did.action))) {
      const time = music
        ? (!did.query || /^(?:meine |die |etwas |mal |was )?(?:lieblings ?)?musik$/i.test(did.query) ? "Zuletzt gehört" : did.query) +
          (did.action === "play" ? "" : " · " + (did.action === "spotify" ? "Spotify" : "YouTube"))
        : did.action === "alarm"
          ? String(did.hour).padStart(2, "0") + ":" + String(did.minute).padStart(2, "0")
          : did.action === "timer"
            ? Math.round(did.seconds / 60) + " Min."
            : (did.start || "").replace("T", " · ").slice(0, 18);
      const card = btn(
        null,
        () =>
          api("showClock", {
            what: did.action,
            time: did.start ? new Date(did.start).getTime() : undefined,
          }),
        "done-card",
        music ? "speak" : did.action === "event" ? "jobs" : "clock",
      );
      card.append(
        make(
          "span",
          "grow",
          make(
            "b",
            "",
            music
              ? "Spielt"
              : did.action === "alarm"
                ? "Wecker"
                : did.action === "timer"
                  ? "Timer"
                  : did.title || "Termin",
          ),
          make("small", "", time + (music ? "" : " · aktiv")),
        ),
        make("small", "open", music ? "App öffnen" : did.action === "event" ? "Kalender" : "Uhr öffnen"),
      );
      extras.append(card);
      if (music) extras.append(tile("speak", "Wiedergabe steuern", null, ...mediaControls()));
    }
    // Tiles for the other Android actions (state and the obvious next tap).
    const t = actionTile(j);
    if (t) extras.append(t);
    // Place cards (nearby search, fuel prices): tap opens the default map app.
    if (j.status === "done" && j.places?.length) {
      const list = make("div", "place-list");
      // (charts follow below the places)
      for (const p of j.places) {
        const card = btn(null, () => api("geo", { url: p.url }), "place-card", "pin");
        card.append(
          make("span", "grow", make("b", "truncate", p.name), make("small", "truncate", p.detail || "")),
          make("small", "km", (p.km ?? 0).toFixed(1).replace(".", ",") + "\u00a0km"),
        );
        list.append(card);
      }
      extras.append(list);
    }
    // Charts: the battery at once, everything else as a tile that opens the chart.
    if (j.status === "done" && j.deviceDone?.action === "battery") extras.append(batteryCard());
    if (j.chart?.series?.length) extras.append(chartTile(j.chart));
    if (j.output)
      extras.append(
        image(j.output),
        btn(
          "Bild sichern",
          () => pick("savePhoto", { id: j.output }),
          "tinted",
        ),
      );
    if (j.sources?.length)
      extras.append(
        btn(
          j.sources.length + (j.sources.length === 1 ? " Quelle" : " Quellen"),
          () => showSources(j),
          "tinted",
          "book",
        ),
      );
    extras.append(resultTools(j));
    const next = followUps(j);
    if (next.length) {
      const box = make("div", "follow");
      const said = next.filter(([, t]) => typeof t === "string");
      if (said.length && said.every(([l, t]) => t.startsWith("Mehr zu " + l)))
        box.append(make("small", "follow-label", "Mehr dazu"));
      for (const [label, text] of next)
        box.append(
          typeof text === "function"
            ? btn(label, text, "chip save", "folder")
            : btn(label, () => {
                entry.value = text;
                fit();
                send();
              }, "chip"),
        );
      extras.append(box);
    }
  }
}
// Reply tiles under the newest answer, built from the answer itself, no extra model call:
// a closing question gets Ja/Nein, news-style headings "Mehr zu …", weather the next days,
// place and petrol cards the route to the nearest hit.
function followUps(j) {
  if (j.status !== "done" || !j.answer) return [];
  // The last action can be taken back (switch, mode, own timer, calendar): "Rückgängig" first.
  if (j.undo) return [["Rückgängig", "Rückgängig"], ...followUps({ ...j, undo: false })].slice(0, 3);
  // "Womit soll ich schreiben?": one tile per installed messenger.
  if (j.choose?.length) return j.choose.map((c) => [c.label, c.text]);
  const out = [],
    text = j.answer,
    q = j.question || "";
  const tail = text.trim().split(/(?<=[.!?])\s+/).pop() || "";
  if (tail.endsWith("?") && !/^(?:was|wie|wo|wann|welche)/i.test(tail))
    out.push(["Ja, bitte", "Ja, bitte"], ["Nein, danke", "Nein, danke"]);
  const zip = /wetter/i.test(q) && (text.match(/\b\d{5}\b/) || [])[0];
  if (zip && !/morgen/i.test(q)) out.push(["Und morgen?", "Wetter morgen in " + zip]);
  if (zip && !/übermorgen/i.test(q)) out.push(["Übermorgen", "Wetter übermorgen in " + zip]);
  const near = j.places?.[0];
  if (j.placesAsk) out.push(["Weitere Orte", "Weitere"]);
  if (near?.name)
    out.push([
      "Route zu " + short(near.name.split(" · ")[0], 22),
      "Navigiere zu " + near.name.split(" · ")[0] + (near.detail ? ", " + near.detail.split(" · ").pop() : ""),
    ]);
  const save = typeof listTile === "function" ? listTile(j) : null;
  if (out.length) return save ? [...out.slice(0, 2), save] : out.slice(0, 3);
  // Topic list (news and the like): every heading is a tile, one tap goes deeper. After that,
  // the topics of this answer come first, then those of earlier lists not asked about yet.
  // 0.23: a news line with its article link ("- **Titel** · … [Mehr](https://…)") becomes a
  // tile for that article, however long its title; Kyce then reads the article itself.
  const topics = (t) =>
    [...(t || "").matchAll(/^\s*(?:[-•*]|\d+\.)\s+\*\*([^*\n]{3,160}?):?\*\*(.*)$/gm)]
      .map((m) => {
        const url = (m[2].match(/\[Mehr\]\((https:\/\/[^\s)]+)\)/) || [])[1];
        return { title: m[1].replace(/:$/, "").trim(), url };
      })
      .filter((x) => (x.url || x.title.length <= 40) && !/^(?:E5|E10|Diesel)$/i.test(x.title));
  const earlier = recent
    .filter((x) => x.thread === j.thread && x.kind === "chat" && x.time < j.time)
    .sort((a, b) => b.time - a.time)
    .slice(0, 8);
  const asked = new Set(
    [j, ...earlier].map((x) =>
      (x.question || "").replace(/^mehr zu /i, "").replace(/\s*https:\/\/\S+$/, "").trim().toLowerCase(),
    ),
  );
  const seen = new Set();
  let news = false;
  for (const src of [j, ...earlier])
    for (const { title, url } of topics(src.answer)) {
      const k = title.toLowerCase();
      if (asked.has(k) || seen.has(k)) continue;
      seen.add(k);
      if (url) news = true;
      out.push([title, "Mehr zu " + title + (url ? " " + url : "")]);
    }
  // A news list offers every article of it.
  const max = news ? 8 : 6;
  return save ? [...out.slice(0, max - 1), save] : out.slice(0, max);
}
let renderKey = "";
function renderChat() {
  beforeAppend();
  const tail = recent
      .filter((j) => j.kind === "chat" && j.thread === thread)
      .reverse(),
    key = owner + thread;
  $("#older").hidden = tail.length < 45 * (more + 1);
  $("#older").onclick = safe(async () => {
    let node = feed.firstChild;
    follow = false;
    more++;
    await refresh();
    node?.scrollIntoView({ block: "start" });
  });
  if (key !== renderKey) {
    feed.replaceChildren();
    follow = true;
    renderKey = key;
  }
  chat.classList.toggle("working", !!(tail.length || video || photo));
  let map = new Map([...feed.children].map((e) => [e.dataset.id, e]));
  tail.forEach((j, k) => {
    let node = map.get(j.id);
    if (!node) {
      node = make("article", "turn");
      node.dataset.id = j.id;
    }
    if (feed.children[k] !== node)
      feed.insertBefore(node, feed.children[k] || null);
    renderTurn(node, j);
    map.delete(j.id);
  });
  map.forEach((node) => node.remove());
  presence();
  compose();
  scrollEnd();
}
function fit() {
  entry.style.height = "auto";
  entry.style.height = entry.scrollHeight + "px";
}
entry.oninput = fit;
// With a keyboard and mouse (a TitanOS window, Android desktop mode): Enter sends, Shift+Enter
// starts a new line. On a touch screen Enter stays a new line, as before. "kyce.enter" ("on" or
// "off", set in the TitanOS settings) overrides the default; TitanOS sends with Enter by default.
// The phone's WebView has no DOM storage (localStorage is null there), so reading it must not throw.
function enterSends() {
  let v = null;
  try {
    v = window.localStorage && localStorage.getItem("kyce.enter");
  } catch (e) {}
  if (v) return v === "on";
  return !!window.kyceDesk || matchMedia("(pointer: fine)").matches;
}
entry.addEventListener("keydown", (e) => {
  if (e.key !== "Enter" || e.shiftKey || e.isComposing || !enterSends()) return;
  e.preventDefault();
  if (entry.value.trim()) safe(send)();
});

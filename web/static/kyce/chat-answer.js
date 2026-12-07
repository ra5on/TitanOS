// Chat answers: inline Markdown, the typewriter, missing-right cards and the message menu.
"use strict";
// Bold, inline code and source numbers inside one line; stray *emphasis* loses its stars.
function inline(target, text) {
  for (const bit of text.split(
    /(\*\*[^*\n]+\*\*|\x60[^\x60\n]+\x60|\[[^\]\n]{1,60}\]\(https:\/\/[^\s)]+\)|\[\d{1,2}(?:,\s*\d{1,2})*\])/g,
  )) {
    if (!bit) continue;
    // 0.23: [Mehr](https://…) is a link that opens in the browser, never raw Markdown.
    const link = bit.match(/^\[([^\]\n]{1,60})\]\((https:\/\/[^\s)]+)\)$/);
    if (link) {
      const a = make("a", "inline-link", link[1]);
      a.href = link[2];
      a.onclick = (e) => {
        e.preventDefault();
        api("browser", { url: link[2] });
      };
      target.append(a);
      continue;
    }
    if (bit.length > 4 && bit.startsWith("**") && bit.endsWith("**"))
      target.append(make("strong", "", bit.slice(2, -2)));
    else if (/^\x60[^\x60]+\x60$/.test(bit))
      target.append(make("code", "", bit.slice(1, -1)));
    else if (/^\[\d{1,2}(?:,\s*\d{1,2})*\]$/.test(bit))
      for (const n of bit.slice(1, -1).split(/,\s*/))
        target.append(make("sup", "cite", n));
    else
      target.append(
        bit
          .replace(/(^|[\s(])\*(?!\s)([^*\n]+?)\*(?=[\s.,:;!?)]|$)/g, "$1$2")
          .replace(/\*\*/g, ""),
      );
  }
}
// Model answers in light Markdown: lists, headings, code blocks; everything else as written.
function prose(target, value) {
  target.replaceChildren();
  value.split("\x60\x60\x60").forEach((part, i) => {
    if (i % 2) {
      target.append(make("pre", "", part.replace(/^[\w+-]*\n/, "")));
      return;
    }
    const lines = part.split("\n");
    lines.forEach((line, n) => {
      const item = line.match(/^\s*([*•-]|\d{1,2}[.)])\s+(.+)$/),
        title = line.match(/^#{1,4}\s+(.+)$/);
      if (item) {
        const li = make("div", "li");
        li.dataset.mark = /\d/.test(item[1]) ? item[1] : "•";
        inline(li, item[2]);
        target.append(li);
      } else if (title) {
        const h = make("div", "h");
        inline(h, title[1].replace(/\*\*/g, ""));
        target.append(h);
      } else inline(target, line + (n < lines.length - 1 ? "\n" : ""));
    });
  });
}
// Answers from tools with their own data (weather, places, fuel, battery, device actions) are
// not model claims: the generic "no single citations" note does not belong under them.
const NO_CITES = /\s*Das Modell hat keine Einzelbelege gesetzt\. Bitte die Aussagen mit den verlinkten Quellen abgleichen\.\s*$/;
function answerText(j) {
  const text = j.answer || "";
  return j.chart || j.places?.length || j.placesAsk || j.deviceDone || j.direct ? text.replace(NO_CITES, "") : text;
}
function resultTools(j) {
  return row(
    ico("copy", "Kopieren", async () => {
      await api("copy", { text: answerText(j) });
      tell("Antwort kopiert");
    }),
    ico("speak", "Vorlesen", () => (talking ? endLive() : speak(answerText(j)))),
    ico("edit", "Antwort bearbeiten", () => editText(answerText(j))),
    btn("Ablauf", () => inspect(j.id), "plain", "jobs"),
  );
}
// Typewriter: characters follow the incoming text, faster when far behind, so long answers
// never lag more than a moment. Reduced motion shows text at once.
// The part of a growing answer that can be shown without its layout changing later: no half
// "**bold**", no half "[1]", and a new line only once it holds more than its list dash, number
// or heading mark (otherwise "* " shows as text first and then jumps into the list).
function settled(text) {
  let t = text.replace(/\[[\d,\s]*$/, "").replace(/\*+$/, "");
  if ((t.match(/\*\*/g) || []).length % 2) t = t.slice(0, t.lastIndexOf("**"));
  const nl = t.lastIndexOf("\n"),
    last = t.slice(nl + 1);
  if (nl >= 0 && /^\s*(?:[*•-]|\d{1,2}[.)]?|#{1,4})?\s*$/.test(last)) t = t.slice(0, nl);
  return t.replace(/\n+$/, "");
}
function reveal(el, answer, goal) {
  el.goal = goal;
  // A final text that differs from what was typed keeps the common start instead of retyping.
  const was = el.typed ?? "";
  if (!goal.startsWith(was.slice(0, Math.min(el.shown || 0, goal.length)))) {
    let k = 0;
    while (k < was.length && k < goal.length && was[k] === goal[k]) k++;
    el.shown = k;
  }
  if (
    S?.prefs.reduced ||
    matchMedia("(prefers-reduced-motion:reduce)").matches ||
    document.hidden
  ) {
    el.shown = goal.length;
    el.typed = goal;
    answer.classList.remove("typing");
    prose(answer, goal);
    return;
  }
  if (el.typing) return;
  el.typing = true;
  answer.classList.add("typing");
  let last = 0;
  const step = (t) => {
    const target = el.goal,
      behind = target.length - (el.shown || 0);
    if (behind <= 0) {
      el.typing = false;
      answer.classList.remove("typing");
      prose(answer, target);
      el.typed = target;
      scrollEnd();
      return;
    }
    if (t - last >= 16) {
      last = t;
      el.shown = Math.min(target.length, (el.shown || 0) + Math.max(1, Math.ceil(behind / 22)));
      const typed = settled(target.slice(0, el.shown));
      // Only a visible change re-renders: fewer layout passes, no flicker.
      if (typed !== el.typed) {
        el.typed = typed;
        prose(answer, typed);
        scrollEnd();
      }
    }
    requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}
function accessFor(text) {
  const t = text.toLowerCase();
  if (t.includes("bitte nicht stören")) return ["Zugriff erlauben", () => api("dndAccess"), "dnd", "Bitte nicht stören"];
  if (t.includes("benachrichtigungen lesen") || t.includes("keine benachrichtigungen lesen"))
    return ["Benachrichtigungen freigeben", () => api("notificationAccess"), "notes", "Benachrichtigungen lesen"];
  if (t.includes("systemeinstellungen")) return ["Einstellungen erlauben", () => api("writeSettingsAccess"), "write", "Systemeinstellungen ändern"];
  if (t.includes("wecker und erinnerungen")) return ["Erinnerungen erlauben", () => api("exactAlarmAccess"), "alarm", "Pünktliche Erinnerungen"];
  if (/nicht freigegeben|nicht erteilt|zugriff fehlt|berechtigung/.test(t))
    return ["Rechte einrichten", () => rightsSetup(), "rights", "ein Android-Recht"];
  return null;
}
// A missing right in the chat: a card that says what is missing, opens the right page or the
// step-by-step guide, and can be switched off for good.
function accessCard(fix) {
  if (!fix || S.prefs.hints?.[fix[2]] === false) return null;
  const card = make("div", "access-card");
  card.append(
    make("b", "", "Dafür fehlt: " + fix[3]),
    sub("Ein Tipp führt direkt zur passenden Android-Seite. Die Anleitung erklärt jeden Schritt."),
  );
  const tiles = make("div", "follow");
  tiles.append(
    btn(fix[0], fix[1], "chip", "lock"),
    btn("Anleitung", () => rightsSetup(), "chip"),
    btn("Nicht mehr anzeigen", async () => {
      await prefs({ hints: { ...(S.prefs.hints || {}), [fix[2]]: false } });
      card.remove();
      tell("Hinweis aus. Unter Einstellungen → Android → Rechte findest du die Anleitung weiter.");
    }, "chip"),
  );
  card.append(tiles);
  return card;
}
// Long press on a message: the message lifts, the chat behind dims, reactions above and
// actions below (Antworten, Kopieren, Auswählen, Vorlesen, Teilen, Ablauf).
function holdMenu(target, j, kind) {
  let timer, start;
  target.addEventListener("pointerdown", (e) => {
    start = [e.clientX, e.clientY];
    timer = setTimeout(() => messageMenu(target, target.job || j, kind), 430);
  });
  target.addEventListener("pointermove", (e) => {
    if (start && Math.hypot(e.clientX - start[0], e.clientY - start[1]) > 9) clearTimeout(timer);
  });
  for (const ev of ["pointerup", "pointercancel", "pointerleave"])
    target.addEventListener(ev, () => clearTimeout(timer));
  target.addEventListener("contextmenu", (e) => e.preventDefault());
}
function messageMenu(target, j, kind) {
  if (target.classList.contains("selectable")) return;
  navigator.vibrate?.(12);
  const text = kind === "question" ? j.question : j.answer || "";
  const layer = make("div", "msgmenu");
  const shut = () => {
    layer.classList.add("out");
    setTimeout(() => layer.remove(), 160);
  };
  layer.onclick = (e) => e.target === layer && shut();
  const r = target.getBoundingClientRect();
  const lifted = target.cloneNode(true);
  lifted.classList.add("lifted");
  const reactions = make("div", "reactions");
  if (kind === "answer")
    for (const v of ["👍", "👎", "❤️", "😂", "🎉", "😮"]) {
      const b = btn(v, async () => {
        await api("react", { id: j.id, value: j.reaction === v ? "" : v });
        shut();
        await refresh();
      }, "react" + (j.reaction === v ? " on" : ""));
      b.ariaLabel = "Reaktion " + v;
      reactions.append(b);
    }
  const menu = make("div", "menu");
  const entry_ = (icon, label, fn) => menu.append(btn(label, () => (shut(), fn()), "plain", icon));
  entry_("back", "Antworten", () => {
    entry.value = "„" + short(text.replace(/\s+/g, " "), 120) + "“\n";
    fit();
    entry.focus();
  });
  entry_("copy", "Kopieren", async () => {
    await api("copy", { text });
    tell("Kopiert");
  });
  entry_("edit", "Auswählen", () => {
    // The real message becomes selectable with all text marked; Android's handles adjust it.
    target.classList.add("selectable");
    const sel = getSelection();
    sel.removeAllRanges();
    const range = document.createRange();
    range.selectNodeContents(target);
    sel.addRange(range);
    const done = () => {
      if (!getSelection().toString()) {
        target.classList.remove("selectable");
        document.removeEventListener("selectionchange", done);
      }
    };
    setTimeout(() => document.addEventListener("selectionchange", done), 300);
  });
  entry_("speak", "Vorlesen", () => speak(text));
  entry_("link", "Teilen", () => api("share", { text }));
  if (j.id) entry_("jobs", "Ablauf", () => inspect(j.id));
  layer.append(reactions, lifted, menu);
  document.body.append(layer);
  // Keep the lifted message where it was, but make room for the menu below it.
  const menuH = menu.offsetHeight + 16,
    height = Math.min(r.height, innerHeight * 0.45),
    top = Math.max(76, Math.min(r.top, innerHeight - menuH - height - 16));
  lifted.style.cssText = `top:${top}px;left:${r.left}px;width:${r.width}px;max-height:${height}px`;
  reactions.style.top = top - 58 + "px";
  menu.style.top = top + height + 10 + "px";
  menu.style.left = Math.min(r.left, innerWidth - menu.offsetWidth - 12) + "px";
}

"use strict";
let visibleTag = "",
  chatList,
  drawerSearch,
  queryToken = 0,
  drawerSignature = "",
  drawerMotion;
// Resizable windows (TitanOS, Android desktop mode, unfolded phones): from 900 px the menu stays
// as a column beside the chat instead of sliding in over it.
const wideQuery = matchMedia("(min-width: 900px)"),
  wide = () => wideQuery.matches && !document.body.classList.contains("quick"),
  rail = $("#rail"),
  menuShown = () => drawer.open || (wide() && !rail.hidden);
const lowMotion = () =>
  S.prefs.reduced || matchMedia("(prefers-reduced-motion: reduce)").matches;
function reading() {
  let shown = tab === 0 && !drawer.open ? thread : "";
  if (visibleTag === owner + shown) return;
  visibleTag = owner + shown;
  api("visible", { owner, thread: shown });
}
async function jumpChat(id, t) {
  if (drawer.open) drawer.close();
  if (modal.open && wide() && modal.classList.contains("side")) close();
  await switchTo(id, t);
  go(0);
  if (wide()) markThread();
}
// The rail stays visible: the open conversation is marked without loading the list again.
function markThread() {
  for (const b of rail.querySelectorAll(".thread"))
    if (b.dataset.key === owner + "/" + thread) b.setAttribute("aria-current", "page");
    else b.removeAttribute("aria-current");
}
function dropChat(t) {
  if (drawer.open) drawer.close();
  confirmAction(
    "Gespräch löschen?",
    "„" + (t.title || "Gespräch") + "“ mit allen Antworten, Bildern und Abläufen wird gelöscht. Laufende Aufträge werden gestoppt.",
    "Löschen",
    async () => {
      await api("dropThread", { owner: t.owner, thread: t.thread });
      close();
      if (t.owner === owner && t.thread === thread) await newChat();
      else await refresh();
      tell("Gespräch gelöscht");
    },
  );
}
function newChat() {
  return jumpChat(owner, uid());
}
function animateDrawer(start, end, closing = false) {
  drawerMotion?.cancel();
  const finish = () => {
    drawer.style.transform = "";
    if (closing) drawer.close();
  };
  if (lowMotion()) return finish();
  const draw = (x) => "translateX(" + x + "px)";
  drawerMotion = drawer.animate(
    [{ transform: draw(start) }, { transform: draw(end) }],
    { duration: closing ? 185 : 295, easing: "cubic-bezier(.2,.78,.25,1)" },
  );
  drawerMotion.onfinish = finish;
}
// No leftover motion, offset or transparency from the last time the menu was shown.
function resetDrawer() {
  for (const a of drawer.getAnimations()) a.cancel();
  drawerMotion = null;
  drawer.style.transform = "";
  drawer.style.opacity = "";
}
function dismissDrawer() {
  animateDrawer(0, -drawer.clientWidth, true);
}
function openDrawer(drag = false, pop = false) {
  // Back from a page while the menu is still gliding away: it simply comes back.
  if (pop && drawer.open) {
    resetDrawer();
    if (!lowMotion())
      drawer.animate([{ transform: "translateX(-28%)", opacity: 0.5 }, { transform: "none", opacity: 1 }], {
        duration: 295,
        easing: "cubic-bezier(.2,.78,.25,1)",
      });
    return;
  }
  if (wide()) {
    if (document.body.classList.contains("railfolded")) foldRail(false);
    // Back to the menu from a page: the rail is already there.
    if (pop && modal.open) close();
    if (rail.hidden || !rail.firstChild) buildRail();
    (drawerSearch.hidden ? rail.querySelector(".routes button") : drawerSearch)?.focus();
    return;
  }
  if ((modal.open && !pop) || drawer.open) return;
  // The overlay has no menu: anything beyond the quick card continues in the full app.
  if (document.body.classList.contains("quick"))
    return api("expand", { owner, thread });
  document.activeElement.blur();
  resetDrawer();
  drawer.replaceChildren(...menuParts(false));
  drawer.showModal();
  reading();
  // The last list at once, refreshed as soon as the app answers: no empty menu while waiting.
  if (chatCache && chatCache.owner === owner) renderThreads(chatCache.chats, 0, "");
  updateThreads();
  // Back from a page: the menu comes back from the left, as the previous page.
  if (pop && !lowMotion())
    drawer.animate([{ transform: "translateX(-28%)", opacity: 0.5 }, { transform: "none", opacity: 1 }], {
      duration: 295,
      easing: "cubic-bezier(.2,.78,.25,1)",
    });
  else if (!drag && !pop) animateDrawer(-drawer.clientWidth, 0);
}
function menuParts(inRail) {
  drawerSignature = "";
  const routes = make("div", "routes");
  const link = (title, k, fn) => {
    let b = btn(
      "",
      () => {
        // Opened from the menu: the menu stays where it is and the new page pushes in over it
        // from the right, like turning a page; the menu moves a little to the left and goes.
        sideMode = true;
        if (inRail) {
          if (modal.open) close();
          sideMode = true;
          return Promise.resolve(fn()).finally(() => {
            if (!(modal.open && modal.classList.contains("side"))) sideMode = false;
          });
        }
        return Promise.resolve(fn()).finally(() => {
          if (modal.open && modal.classList.contains("side")) {
            if (!lowMotion()) {
              // Held at the end until the menu is closed, then removed: a kept end state would
              // show the next menu shifted and half transparent.
              const away = drawer.animate(
                [{ transform: "none", opacity: 1 }, { transform: "translateX(-28%)", opacity: 0.5 }],
                { duration: 295, easing: "cubic-bezier(.2,.78,.25,1)", fill: "forwards" },
              );
              away.onfinish = () => {
                drawer.close();
                away.cancel();
              };
            } else drawer.close();
          } else {
            drawer.close();
            sideMode = false;
          }
        });
      },
      "plain",
    );
    b.append(
      typeof k === "string" ? glyph(k) : k,
      make("span", "truncate", title),
    );
    routes.append(b);
  };
  link("Startseite", "home", newChat);
  link("Fähigkeiten", "book", abilities);
  link(agent().name, mini(agent()), agentsPicker);
  link("Agenten", "team", agentsManage);
  link("Projekte", "folder", projectsList);
  link("Mehr", "more", moreMenu);
  link("Einstellungen", "settings", () => go(4));
  const approvals = jobs.filter((j) => j.status === "waiting").length;
  if (approvals) link("Freigaben · " + approvals, "lock", () => go(3));
  drawerSearch = make("input");
  drawerSearch.type = "search";
  drawerSearch.placeholder = "Alle Chats durchsuchen";
  drawerSearch.ariaLabel = drawerSearch.placeholder;
  drawerSearch.hidden = true;
  let timer;
  drawerSearch.oninput = () => {
    clearTimeout(timer);
    timer = setTimeout(
      safe(() => loadThreads()),
      200,
    );
  };
  chatList = make("section", "threads");
  return [
    routes,
    drawerSearch,
    make("strong", "chatheading", "Chats"),
    chatList,
    make(
      "footer",
      "dock",
      btn("Neu", newChat, "primary", "edit"),
      make(
        "div",
        "island",
        ico("search", "Chats durchsuchen", () => {
          drawerSearch.hidden = !drawerSearch.hidden;
          routes.hidden = !drawerSearch.hidden;
          if (!drawerSearch.hidden) drawerSearch.focus();
          else {
            drawerSearch.value = "";
            return loadThreads();
          }
        }),
        ico("gear", "Einstellungen", () => go(4)),
      ),
    ),
    ...(inRail ? [] : [ico("x", "Menü schließen", dismissDrawer, "plain dismiss")]),
  ];
}
// The rail can be folded away and made wider or narrower by dragging its edge; both are kept.
const railStore = {
  get(k) {
    try {
      return localStorage.getItem("kyce.rail." + k);
    } catch (e) {
      return null;
    }
  },
  set(k, v) {
    try {
      localStorage.setItem("kyce.rail." + k, v);
    } catch (e) {}
  },
};
function railWidth(px) {
  const w = Math.round(Math.max(220, Math.min(560, px, innerWidth * 0.5)));
  document.body.style.setProperty("--rail", w + "px");
  return w;
}
function foldRail(folded) {
  document.body.classList.toggle("railfolded", folded);
  railStore.set("folded", folded ? "1" : "");
  if (S) drawBar();
}
function railGrip() {
  const grip = make("div", "grip");
  grip.setAttribute("role", "separator");
  grip.setAttribute("aria-orientation", "vertical");
  grip.setAttribute("aria-label", "Breite der Seitenleiste");
  grip.tabIndex = 0;
  grip.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    grip.setPointerCapture(e.pointerId);
    document.body.classList.add("resizing");
    const moveTo = (ev) => railWidth(ev.clientX);
    const stop = (ev) => {
      grip.removeEventListener("pointermove", moveTo);
      document.body.classList.remove("resizing");
      railStore.set("width", String(railWidth(ev.clientX)));
    };
    grip.addEventListener("pointermove", moveTo);
    grip.addEventListener("pointerup", stop, { once: true });
    grip.addEventListener("pointercancel", stop, { once: true });
  });
  grip.addEventListener("dblclick", () => {
    document.body.style.removeProperty("--rail");
    railStore.set("width", "");
  });
  grip.addEventListener("keydown", (e) => {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    railStore.set("width", String(railWidth(rail.offsetWidth + (e.key === "ArrowLeft" ? -16 : 16))));
  });
  return grip;
}
let railKey = "";
function buildRail() {
  const key = owner + "/" + agent()?.name + "/" + jobs.filter((j) => j.status === "waiting").length;
  if (!rail.hidden && rail.firstChild && key === railKey) return;
  railKey = key;
  const search = !rail.hidden && drawerSearch && !drawerSearch.hidden ? drawerSearch.value : "";
  drawerSignature = "";
  rail.replaceChildren(
    ico("sidebar", "Seitenleiste einklappen", () => foldRail(true), "plain fold"),
    ...menuParts(true),
    railGrip(),
  );
  rail.hidden = false;
  if (search) {
    drawerSearch.hidden = false;
    drawerSearch.value = search;
    rail.querySelector(".routes").hidden = true;
  }
  if (chatCache && chatCache.owner === owner) renderThreads(chatCache.chats, 0, "");
  updateThreads();
}
// Called when the window changes between narrow (menu slides in) and wide (menu as a column).
function layoutMenu() {
  const on = wide() && !!S;
  document.body.classList.toggle("wide", on);
  if (on) {
    const w = Number(railStore.get("width"));
    if (w) railWidth(w);
    document.body.classList.toggle("railfolded", railStore.get("folded") === "1");
    if (drawer.open) drawer.close();
    railKey = "";
    buildRail();
  } else if (!rail.hidden) {
    rail.hidden = true;
    rail.replaceChildren();
  }
  if (S) drawBar();
}
wideQuery.addEventListener("change", () => layoutMenu());
function updateThreads() {
  const key =
    owner +
    jobs
      .filter((j) => j.kind === "chat")
      .map((j) => j.id + j.status)
      .join();
  if (key === drawerSignature) return;
  drawerSignature = key;
  safe(() => loadThreads(0, true))();
}
let chatCache = null;
async function loadThreads(offset = 0, keep = false) {
  let version = ++queryToken,
    query = drawerSearch.value;
  const chats = await api("threads", { query, offset });
  if (!offset && !query) chatCache = { owner, chats };
  if (version !== queryToken || !menuShown() || query !== drawerSearch.value)
    return;
  renderThreads(chats, offset, query, keep || offset);
}
function renderThreads(chats, offset, query, keep = false) {
  let y = keep ? chatList.scrollTop : 0;
  if (!offset) chatList.replaceChildren();
  else chatList.lastChild?.remove();
  for (let t of chats) {
    const a = agent(t.owner);
    if (!a) continue;
    let b = btn("", () => jumpChat(t.owner, t.thread), "plain thread");
    b.dataset.key = t.owner + "/" + t.thread;
    // Long press (or the context menu) offers to delete this conversation.
    let hold;
    const ask = () => {
      clearTimeout(hold);
      b.dataset.held = "1";
      dropChat(t);
    };
    b.addEventListener("pointerdown", () => (hold = setTimeout(ask, 550)));
    for (const e of ["pointerup", "pointerleave", "pointercancel"])
      b.addEventListener(e, () => clearTimeout(hold));
    b.addEventListener("contextmenu", (e) => (e.preventDefault(), ask()));
    b.addEventListener(
      "click",
      (e) => {
        if (b.dataset.held) {
          e.stopImmediatePropagation();
          delete b.dataset.held;
        }
      },
      true,
    );
    b.append(
      make(
        "span",
        "truncate" + (t.running ? " shimmer" : ""),
        t.title || "Gespräch",
      ),
    );
    // When and where: two chats of the same title stay apart ("Heute · Pixel 10 Pro XL").
    if (t.time > 1e12) {
      const d = new Date(t.time),
        today = new Date().toDateString() === d.toDateString();
      b.querySelector(".truncate").after(
        make(
          "small",
          "meta",
          (today ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) : d.toLocaleDateString([], { day: "numeric", month: "short" })) +
            (t.device ? " · " + t.device : ""),
        ),
      );
    }
    if (t.waiting) b.append(glyph("lock"));
    if (projectOf(t.thread)) b.prepend(glyph("folder"));
    if (a.id !== owner) b.append(make("small", "truncate", a.name));
    if (t.owner === owner && t.thread === thread)
      b.setAttribute("aria-current", "page");
    chatList.append(b);
  }
  if (!chats.length && !offset)
    chatList.append(
      sub(query ? "Kein Treffer" : "Hier erscheinen deine Gespräche."),
    );
  else if (!offset)
    chatList.append(
      sub(
        matchMedia("(pointer: fine)").matches
          ? "Rechtsklick, um ein Gespräch zu löschen."
          : "Lange drücken, um ein Gespräch zu löschen.",
      ),
    );
  if (chats.length === 60)
    chatList.append(
      btn("Ältere Chats", () => loadThreads(offset + 60), "plain"),
    );
  chatList.scrollTop = y;
}
function moreMenu() {
  sheet("Mehr", toDrawer);
  for (let i of [1, 2, 3])
    C.append(
      item(
        ["", "team", "book", "jobs"][i],
        labels[i],
        [
          "",
          "Team und Favoriten",
          "Dokumente und Erinnerungen",
          "Ablauf, Freigaben und Zeitpläne",
        ][i],
        () => {
          close();
          go(i);
        },
      ),
    );
  C.append(
    item("tools", "Werkzeuge", "Direkt im Chat verwenden", () => toolsMenu(moreMenu)),
    item("phone", "Android", "Apps und Geräteaktionen", () => androidMenu(moreMenu)),
    item("globe", "Internet", "Websuche, Wetter und Deep Research", () => webTools(moreMenu)),
  );
}
function welcome() {
  sheet("Willkommen bei Kyce");
  C.append(
    sub(
      "Wähle dein Farbschema. Während ein Modell lädt, kannst du die App schon nutzen.",
    ),
  );
  const chips = row();
  for (const [k, n] of Object.entries({
    system: "System",
    day: "Hell",
    night: "Dunkel",
  })) {
    const b = btn(
      n,
      async () => {
        await prefs({ appearance: k });
        for (let x of chips.children)
          x.className = x === b ? "grow primary" : "grow";
      },
      k === (S.prefs.appearance || "system") ? "primary grow" : "grow",
    );
    chips.append(b);
  }
  C.append(
    chips,
    item(
      "download",
      "Auf dem Smartphone",
      "Geprüfte Modelle herunterladen",
      catalog,
    ),
    item("link", "Server oder Cloud", "Ollama oder eigener API-Schlüssel", () =>
      editModel(),
    ),
  );
  C.append(
    item("lock", "Rechte einrichten", "Android-Rechte für Aktionen jetzt freigeben", () =>
      rightsSetup(welcome),
    ),
  );
  action("Erst umsehen", () => close(), "plain");
  safe(() => prefs({ welcome: true }))();
}
function downloadPreview(job) {
  if (!preview || lowMotion() || detail !== job.id) return;
  const scene = Math.floor((Date.now() - job.time) / 4300) % scenes.length;
  preview.show(
    [agent(), { color: "#dd9055", shape: 6 }, { color: "#42c59f", shape: 2 }],
    scene,
    S.prefs,
  );
  preview.level(0.68);
}
function initNavigation() {
  for (const d of [modal, drawer]) {
    let outside = false;
    function backdrop(e) {
      let b = d.getBoundingClientRect();
      return (
        e.target === d &&
        (e.clientX < b.left ||
          e.clientX > b.right ||
          e.clientY < b.top ||
          e.clientY > b.bottom)
      );
    }
    d.addEventListener("pointerdown", (e) => (outside = backdrop(e)));
    d.addEventListener("click", (e) => {
      if (outside && backdrop(e)) {
        d === modal ? close() : dismissDrawer();
        outside = false;
      }
    });
    d.addEventListener("close", () => {
      reading();
      live.resume();
    });
  }
  drawer.oncancel = (e) => {
    e.preventDefault();
    dismissDrawer();
  };
  drawer.addEventListener("close", () => {
    if (!drawer.open) resetDrawer();
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      live.resume();
      preview?.resume();
    }
  });
  let g;
  document.addEventListener(
    "touchstart",
    (e) => {
      if (
        e.touches.length !== 1 ||
        !S ||
        document.body.classList.contains("quick") ||
        window.getSelection()?.toString() ||
        e.target.closest("input,textarea,select,pre,video")
      )
        return;
      const { clientX: x, clientY: y } = e.touches[0];
      if (modal.open && !e.target.closest("#panelTop")) return;
      // Leave both Android back edges alone, except a band in the middle of the left edge that
      // the app keeps for itself (Main: gesture exclusion, 200 dp): a swipe there opens the menu.
      const band = Math.abs(y - innerHeight / 2) < 96;
      if (!drawer.open && !modal.open && ((x < 28 && !band) || x > innerWidth * 0.55))
        return;
      g = { x, y, closing: drawer.open, sheet: modal.open };
    },
    { passive: true },
  );
  document.addEventListener(
    "touchmove",
    (e) => {
      if (!g || e.touches.length !== 1) return;
      let dx = e.touches[0].clientX - g.x,
        dy = e.touches[0].clientY - g.y;
      if (g.sheet) {
        g.down = dy > 72 && dy > Math.abs(dx) * 1.6;
        return;
      }
      let d = g.closing ? -dx : dx;
      if (!g.drag) {
        if ((Math.abs(dy) > 11 && Math.abs(dy) > Math.abs(d)) || d < -14) {
          g = null;
          return;
        }
        if (d < 14 || d < Math.abs(dy) * 1.6) return;
        g.drag = true;
        if (!g.closing) openDrawer(true);
        drawerMotion?.cancel();
        g.width = drawer.clientWidth;
      }
      g.distance = d;
      g.p = Math.max(-g.width, Math.min(0, dx - (g.closing ? 0 : g.width)));
      drawer.style.transform = "translateX(" + g.p + "px)";
    },
    { passive: true },
  );
  for (let kind of ["touchend", "touchcancel"])
    document.addEventListener(
      kind,
      (e) => {
        if (g?.drag) {
          const end = e.changedTouches[0]?.clientX;
          const final =
            end == null ? g.distance : (end - g.x) * (g.closing ? -1 : 1);
          const changed =
            kind === "touchend" && final > Math.min(64, g.width * 0.18);
          const hide = g.closing === changed;
          animateDrawer(g.p, hide ? -g.width : 0, hide);
        } else if (g?.down && kind === "touchend") close();
        g = null;
      },
      { passive: true },
    );
  setInterval(() => {
    if (!S || document.hidden) return;
    const j = jobs.find((x) => x.kind === "download" && x.status === "running");
    if (j) {
      if (!tab) presence();
      downloadPreview(j);
    }
  }, 1100);
}

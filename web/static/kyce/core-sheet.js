// Core sheets: the side panel (sheet, close, back), its bottom actions and confirmations.
"use strict";
function move(e, dx = 24) {
  if (S?.prefs.reduced || matchMedia("(prefers-reduced-motion:reduce)").matches)
    return;
  e.animate(
    [
      { transform: "translateX(" + dx + "px)", opacity: 0.5 },
      { transform: "none", opacity: 1 },
    ],
    { duration: 330, easing: "cubic-bezier(.18,.8,.2,1)" },
  );
}
function clearPreview() {
  preview?.destroy();
  preview = null;
  detail = "";
}
const panelPos = new Map(),
  panePos = new Map();
let sheetKey = "",
  panelVersion = 0;
function savePanel() {
  if (modal.open && sheetKey) panelPos.set(sheetKey, C.scrollTop);
}
// Pages opened from the menu (☰) or the tabs slide in from the side like the menu itself and
// go back with a swipe; sheets opened from the chat still rise from below.
let sideMode = false,
  goingBack = false;
const toDrawer = () => openDrawer();
function sheet(title, back) {
  savePanel();
  const side = sideMode || tab !== 0;
  sheetKey =
    /^(Modelle|Verbindungen|Modell für |Modelle laden|Android|Werkzeuge|Mehr|Agent wählen|Sicherung|Zeitpläne|Modellkatalog|Auf das Handy laden|Auf dem Smartphone)/.test(
      title,
    )
      ? owner + "/" + title
      : "";
  const scroll = panelPos.get(sheetKey) || 0,
    version = ++panelVersion;
  clearPreview();
  // Handlers passed straight to item() get the click event: only a function is a way back.
  backPanel = typeof back === "function" ? back : side && sideMode ? toDrawer : null;
  // A wide window keeps the menu beside the page: no way back to it needed.
  if (backPanel === toDrawer && wide()) backPanel = null;
  const heading = make("h2", "", title);
  heading.id = "panelTitle";
  modal.setAttribute("aria-labelledby", "panelTitle");
  modal.classList.toggle("side", side);
  $("#panelTop").replaceChildren(
    ...(side && backPanel ? [ico("left", "Zurück", () => close(true), "plain back")] : []),
    heading,
    ico("x", "Schließen", () => close(side ? false : true)),
  );
  C.replaceChildren();
  foot.replaceChildren();
  if (!modal.open) modal.showModal();
  else if (side && !lowMotion())
    // One page further, or back: the content slides like a page.
    C.animate(
      [{ transform: `translateX(${goingBack ? -36 : 36}px)`, opacity: 0 }, { transform: "none", opacity: 1 }],
      { duration: 295, easing: "cubic-bezier(.2,.78,.25,1)" },
    );
  else move(C);
  goingBack = false;
  reading();
  C.scrollTop = 0;
  if (scroll)
    requestAnimationFrame(() => {
      if (version === panelVersion && modal.open) C.scrollTop = scroll;
    });
}
function close(ret = false) {
  savePanel();
  let cb = backPanel;
  backPanel = null;
  // A side page goes back within the panel; back to the menu, the menu returns in place.
  if (ret && cb && modal.classList.contains("side") && cb !== toDrawer) {
    goingBack = true;
    safe(cb)();
    return;
  }
  if (ret && cb === toDrawer && modal.classList.contains("side")) {
    clearPreview();
    modal.close();
    sideMode = false;
    document.body.append(toast);
    reading();
    openDrawer(false, true);
    return;
  }
  clearPreview();
  modal.close();
  sideMode = false;
  document.body.append(toast);
  reading();
  if (ret && cb) safe(cb)();
}
modal.oncancel = (e) => {
  e.preventDefault();
  close(true);
};
function action(title, fn, cls = "primary") {
  let b = btn(
    title,
    async () => {
      if (b.disabled) return;
      b.disabled = true;
      try {
        await fn();
      } finally {
        b.disabled = false;
      }
    },
    cls,
  );
  foot.append(b);
  return b;
}
function confirmAction(title, text, ok, fn, back) {
  sheet(title, back);
  C.append(make("p", "", text));
  action("Zurück", () => close(true), "");
  action(ok, fn);
}
function image(id, cls = "") {
  let img = make("img", cls);
  img.src = "/media/" + encodeURIComponent(id);
  img.alt = "Bild";
  return img;
}

// Boot: loads last, after every other script, and starts the app.
"use strict";
document.addEventListener("visibilitychange", () => {
  if (!document.hidden && S) safe(refresh)();
});
const quickStart = location.hash === "#quick";
if (quickStart) document.body.classList.add("quick");
safe(async () => {
  initNavigation();
  await sync();
  // The overlay always starts a fresh conversation; the full app continues the last one.
  thread = quickStart ? uid() : await api("thread", { owner });
  go(0);
  layoutMenu();
  await refresh();
  if (!quickStart && !S.prefs.welcome && !S.models.length && !jobs.length) welcome();
  await api("ready");
})();

// Overlay: a tap on the dimmed area around the card closes it, after the card slid down.
function leaveQuick() {
  if (document.body.classList.contains("leaving")) return;
  document.body.classList.add("leaving");
  setTimeout(() => api("exit"), document.body.classList.contains("reduced") ? 0 : 230);
}
$("#main").addEventListener("click", (e) => {
  if (document.body.classList.contains("quick") && e.target === $("#main")) leaveQuick();
});

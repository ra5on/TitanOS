// Runs before the page paints: the assistant overlay must never flash the full app's background.
if (location.hash === "#quick") document.documentElement.classList.add("quick");

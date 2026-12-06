// Connections: models and the model catalog, downloads and the model editor. Links: connections-links.js;
// backup, WebDAV and archives: connections-backup.js; TitanOS: connections-titan.js.
"use strict";
function chooseModel() {
  if (document.body.classList.contains("quick")) return api("expand", { owner, thread });
  sheet("Modell für " + agent().name);
  for (let m of S.models)
    C.append(
      item(
        "model",
        m.name,
        m.type === "local" ? "Smartphone · " + m.backend : m.url,
        () => assign(m),
      ),
    );
  C.append(
    item(
      "download",
      "Auf das Handy laden",
      "Gemma 4, Gemma 3 und Qwen",
      catalog,
    ),
    item(
      "link",
      "Server verbinden",
      "API-Schlüssel oder Ollama im Heimnetz",
      () => editModel(),
    ),
  );
  action("Modelle verwalten", models, "");
}
function models() {
  sheet("Modelle");
  C.append(
    item("download", "Modelle laden", gb(S.free) + " verfügbar", catalog),
    item("plus", "API oder Ollama", "Externe Modellverbindung anlegen", () =>
      editModel(),
    ),
    item(
      "file",
      "Datei importieren",
      "Nur vertrauenswürdige .litertlm-Dateien.",
      async () => {
        tell("Import startet nach Dateiauswahl");
        let id = await pick("model");
        if (id) {
          await sync();
          editModel(S.models.find((m) => m.id === id));
        }
      },
    ),
  );
  for (let m of S.models)
    C.append(item("model", m.name, m.backend || m.model, () => editModel(m)));
  C.append(
    btn(
      "Lokales Modell aus RAM entladen",
      async () => {
        await api("unload");
        tell("Modell entladen");
      },
      "plain",
    ),
  );
}
async function catalog() {
  if (document.body.classList.contains("quick")) return api("expand", { owner, thread });
  await sync();
  sheet("Auf dem Smartphone", models);
  C.append(
    sub(
      S.device +
        " · " +
        gb(S.free) +
        " frei. Nach dem Download läuft das Modell lokal. Die Gerätebeschleunigung hängt vom Modell und vom Gerät ab.",
    ),
  );
  // On a Tensor G5 phone the TPU file is fastest by far: first and marked as recommended.
  const order = [...S.catalog].sort(
    (a, b) => (S.tensor ? Number(!!b.tpu) - Number(!!a.tpu) : Number(!!a.tpu) - Number(!!b.tpu)),
  );
  for (let m of order) {
    let installed = S.models.find((x) => x.id === m.id),
      work = jobs.find((j) => open(j) && j.file === m.id);
    let text =
      (S.tensor && m.tpu ? "Empfohlen für dein Pixel · " : "") +
      (m.tpu ? "TPU · Tensor G5" : "CPU / GPU") +
      " · " +
      gb(m.size) +
      " · " +
      (m.vision ? "Bild & Text" : "Text");
    if (installed) text += " · Installiert";
    else if (m.partial) text += " · " + gb(m.partial) + " geladen";
    const best = S.tensor && m.tpu;
    const row_ = (
      item(installed ? "check" : best ? "star" : "download", m.name, text, () =>
        installed
          ? editModel(installed)
          : work
            ? inspect(work.id)
            : download(m),
      )
    );
    if (best) {
      row_.classList.add("recommended");
      row_.prepend(make("span", "badge", "Empfohlen"));
    }
    C.append(row_);
  }
  C.append(
    item(
      "lock",
      "Hugging Face",
      S.hf ? "Token hinterlegt" : "Optional für geschützte Dateien",
      () => {
        sheet("Hugging-Face-Token", catalog);
        let k = field("Lesetoken", "", "password");
        C.append(sub("Leer speichern entfernt das vorhandene Token."));
        action("Speichern", async () => {
          await api("hf", { key: k.value.trim() });
          await catalog();
        });
      },
    ),
  );
}
function download(m) {
  sheet(m.name, catalog);
  C.append(
    sub(gb(m.size) + " · " + (m.tpu ? "TPU für Tensor G5" : "CPU oder GPU")),
    item("link", "Quelle und Nutzungsbedingungen", m.source, () =>
      api("browser", { url: m.source }),
    ),
    sub("Die Datei wird nach dem Download gegen SHA-256 geprüft."),
    make("div", "code", m.hash),
  );
  if (m.tpu && !S.tensor) {
    C.append(sub("Diese Version ist für Tensor G5 reserviert."));
    return;
  }
  const wifi = toggle("Nur in ungetakteten Netzen", true);
  if (m.partial)
    C.append(
      btn(
        "Teildatei entfernen",
        async () => {
          await api("remove", { kind: "partial", id: m.id });
          await catalog();
        },
        "danger",
      ),
    );
  action(m.partial ? "Fortsetzen" : "Herunterladen", async () => {
    await offerNotifications();
    let id = await api("submit", {
      kind: "download",
      file: m.id,
      wifi: wifi.checked,
      question: m.name + (m.tpu ? " · TPU" : " · CPU / GPU"),
    });
    close();
    go(0);
    await refresh();
    tell("Download gestartet. Du kannst Kyce weiter einrichten.");
  });
}
function secretField(p, label = "API-Schlüssel") {
  let k = field(label, "", "password");
  if (p.auth) k.placeholder = "Hinterlegt · leer lassen zum Behalten";
  const e = p.auth ? toggle("Vorhandenen Schlüssel löschen", false) : null;
  return () => ({ key: k.value, erase: !!e?.checked });
}
const urls = {
  openai: "https://api.openai.com/v1",
  ollama: "http://192.168.1.2:11434",
  gemini: "https://generativelanguage.googleapis.com/v1beta",
  anthropic: "https://api.anthropic.com/v1",
};
function editModel(existing) {
  sheet(existing ? "Modell bearbeiten" : "Modell verbinden", models);
  let p = existing || { id: uid() },
    save;
  if (p.type === "local") {
    let n = field("Name", p.name),
      b = select(
        "Beschleunigung",
        p.backend === "TPU"
          ? { TPU: "Tensor G5 · TPU" }
          : { CPU: "CPU", GPU: "GPU" },
        p.backend,
      ),
      tokens = select(
        "Kontextgröße",
        { 4096: "4.096", 8192: "8.192", 16384: "16.384" },
        p.context,
      ),
      vision = toggle("Bildfragen zulassen", p.vision);
    if (p.model === "181938105e0eefd10596") {
      tokens.add(new Option("32.768 · hoher RAM-Bedarf", 32768));
      if (p.context === 32768) tokens.value = 32768;
    }
    const recall = toggle("Passende ältere Nachrichten einbeziehen", p.recall);
    C.append(
      sub(
        "Durchsucht nur dieses Gespräch lokal. Größerer Kontext braucht mehr RAM. LiteRT-LM legt das Cache-Format fest. Bei der TPU kann die Datei ein festes Fenster vorgeben.",
      ),
    );
    C.append(
      sub(
        "Wähle nur Optionen, die deine Modelldatei unterstützt. Falls GPU oder TPU scheitert, probiere die CPU-Datei mit CPU.",
      ),
    );
    save = () => ({
      ...p,
      name: n.value,
      backend: b.value,
      context: +tokens.value,
      recall: recall.checked,
      vision: vision.checked,
    });
  } else {
    const type = select(
      "Protokoll",
      {
        openai: "OpenAI-kompatibel",
        ollama: "Ollama",
        gemini: "Google Gemini",
        anthropic: "Anthropic",
      },
      p.type,
    );
    let host = field("Basisadresse", p.url || urls[type.value], "url"),
      name = field("Anzeigename (optional)", p.name),
      id = field("Modellkennung", p.model),
      key = secretField(p),
      lan = toggle("HTTP im privaten Netz erlauben", p.lan);
    id.placeholder = "Modellname beim Anbieter";
    const serverOptions = make("div", "col");
    const requested = select(
      "Kontext in Tokens",
      {
        0: "Servervorgabe",
        4096: "4.096",
        8192: "8.192",
        16384: "16.384",
        32768: "32.768",
        65536: "65.536",
      },
      p.context || 0,
      serverOptions,
    );
    serverOptions.append(
      sub(
        "Optional am Ollama-Server Flash Attention und OLLAMA_KV_CACHE_TYPE=q8_0 aktivieren. Die Wahl gilt serverweit.",
      ),
    );
    C.append(serverOptions);
    const showServer = () => (serverOptions.hidden = type.value !== "ollama");
    type.addEventListener("change", showServer);
    showServer();
    const found = make("div");
    C.append(
      btn(
        "Modelle vom Server abrufen",
        async () => {
          const selected = type.value,
            address = host.value;
          let ids = await api("discover", save());
          if (type.value !== selected || host.value !== address) return;
          found.replaceChildren();
          const list = select(
            "Verfügbare Modelle",
            {
              "": "Bitte wählen",
              ...Object.fromEntries(ids.map((v) => [v, v])),
            },
            id.value,
            found,
          );
          list.onchange = () => (id.value = list.value);
        },
        "tinted",
        "search",
      ),
      found,
    );
    host.oninput = () => found.replaceChildren();
    type.onchange = () => {
      host.value = urls[type.value];
      id.value = "";
      found.replaceChildren();
    };
    C.append(
      sub(
        "Bei geändertem Server wird der bisherige Schlüssel entfernt. HTTP überträgt Inhalte und Schlüssel unverschlüsselt. Verwende nach Möglichkeit HTTPS.",
      ),
    );
    save = () => ({
      ...p,
      type: type.value,
      name: name.value.trim() || id.value.trim(),
      url: host.value.trim(),
      model: id.value.trim(),
      context: type.value === "ollama" ? +requested.value : 0,
      lan: lan.checked,
      ...key(),
    });
  }
  if (existing)
    C.append(
      btn(
        "Modell entfernen",
        () =>
          erase(
            "model",
            p.id,
            "Verbindung und gegebenenfalls Modelldatei werden entfernt.",
            () => editModel(p),
            models,
          ),
        "danger plain",
      ),
    );
  async function store() {
    await api("saveModel", save());
    await reload();
  }
  action(
    "Speichern",
    async () => {
      await store();
      models();
    },
    "",
  );
  action("Verwenden", async () => {
    await store();
    await assign(S.models.find((x) => x.id === p.id));
  });
}

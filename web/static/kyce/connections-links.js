// Links: web search, mail, Home Assistant (with its device list) and MCP.
"use strict";
function links(back) {
  if (document.body.classList.contains("quick")) return api("expand", { owner, thread });
  sheet("Verbindungen", back);
  const t = S.links.find((x) => x.id === "titan");
  C.append(
    item(
      "home",
      "TitanOS",
      t?.state === "paired" ? "Gekoppelt · Notizen und Projekte" : t?.state === "claimed" ? "Wartet auf Bestätigung in TitanOS" : "Mit deinem TitanOS koppeln",
      () => titan(() => links(back)),
    ),
  );
  const standard = [
    ["search", "Websuche"],
    ["mail", "E-Mail"],
    ["home", "Home Assistant"],
    ["fuel", "Spritpreise"],
  ];
  for (let [kind, title] of standard) {
    let p = S.links.find((x) => x.id === kind);
    C.append(
      item(
        kind,
        title,
        p?.user ||
          p?.url ||
          p?.provider ||
          (kind === "search"
            ? "DuckDuckGo · ohne Schlüssel"
            : kind === "fuel" && p?.auth
              ? "Tankerkönig · Schlüssel hinterlegt"
              : "Einrichten"),
        () => editLink(p || { id: kind, type: kind, name: title }),
      ),
    );
  }
  C.append(head("MCP · Streamable HTTP"));
  for (let l of S.links.filter((l) => l.type === "mcp"))
    C.append(item("link", l.name, l.url, () => editLink(l)));
  action("MCP-Server hinzufügen", () =>
    editLink({ type: "mcp", id: uid(), name: "MCP" }),
  );
}
function editLink(p, parent = links) {
  sheet(p.name, parent);
  let read;
  if (p.type === "fuel") {
    let key = secretField(p, "Tankerkönig-API-Schlüssel");
    C.append(
      sub(
        "Live-Preise der Markttransparenzstelle für Kraftstoffe. Den kostenlosen persönlichen Schlüssel gibt es nach Registrierung auf creativecommons.tankerkoenig.de. Bei einer Abfrage gehen Ort und Schlüssel an Tankerkönig.",
      ),
      item("link", "Schlüssel beantragen", "creativecommons.tankerkoenig.de", () =>
        api("browser", { url: "https://creativecommons.tankerkoenig.de/" }),
      ),
    );
    read = () => ({ ...key(), name: "Spritpreise" });
  } else if (p.type === "mail") {
    let u = field("E-Mail-Adresse", p.user, "email"),
      imap = field("IMAP-Server · TLS 993", p.imap),
      smtp = field("SMTP-Server", p.smtp),
      tls = toggle("STARTTLS 587 statt TLS 465", p.starttls);
    let key = secretField(p, "App-Passwort");
    // Known providers fill in their servers; Gmail needs a Google app password (2-step login).
    const presets = {
      "gmail.com": ["imap.gmail.com", "smtp.gmail.com"],
      "googlemail.com": ["imap.gmail.com", "smtp.gmail.com"],
      "gmx.de": ["imap.gmx.net", "mail.gmx.net"],
      "gmx.net": ["imap.gmx.net", "mail.gmx.net"],
      "web.de": ["imap.web.de", "smtp.web.de"],
      "icloud.com": ["imap.mail.me.com", "smtp.mail.me.com"],
      "t-online.de": ["secureimap.t-online.de", "securesmtp.t-online.de"],
    };
    const fill = () => {
      const hit = presets[u.value.trim().split("@")[1]?.toLowerCase()];
      if (!hit) return;
      if (!imap.value) imap.value = hit[0];
      if (!smtp.value) smtp.value = hit[1];
      tls.checked = /web\.de|mail\.me\.com/.test(hit[1]);
    };
    u.addEventListener("change", fill);
    C.append(
      item("mail", "Vorlage Gmail", "Server für Gmail eintragen", () => {
        imap.value = "imap.gmail.com";
        smtp.value = "smtp.gmail.com";
        tls.checked = false;
      }),
      sub(
        "Gmail: In deinem Google-Konto die Bestätigung in zwei Schritten aktivieren, unter myaccount.google.com/apppasswords ein App-Passwort erzeugen und hier eintragen. GMX, Web.de, iCloud und T-Online füllt Kyce nach der Adresse aus. Es werden Auszüge aus den letzten 100 Nachrichten im Posteingang durchsucht. Ohne Postfach sieht Kyce neue Gmail-Mails über „Benachrichtigungen lesen“.",
      ),
    );
    read = () => ({
      ...key(),
      imap: imap.value.trim(),
      smtp: smtp.value.trim(),
      starttls: tls.checked,
      user: u.value.trim(),
    });
  } else {
    let name = p.type === "mcp" ? field("Servername", p.name) : null;
    let provider =
      p.type === "search"
        ? select(
            "Suchdienst",
            {
              ddg: "DuckDuckGo · HTML",
              ...(S.links.some((x) => x.id === "titan" && x.state === "paired")
                ? { titan: "TitanOS · Suche des NAS" }
                : {}),
              brave: "Brave Search · API",
              searx: "SearXNG · JSON",
            },
            p.provider,
          )
        : null;
    let host = field(
        p.type === "mcp" ? "Vollständiger MCP-Endpunkt" : "Serveradresse",
        p.url,
        "url",
      ),
      lan = toggle("Unverschlüsseltes HTTP im LAN erlauben", p.lan);
    let token = secretField(
      p,
      p.type === "home"
        ? "Langlebiges Zugriffstoken"
        : provider
          ? "Schlüssel · Brave / SearXNG"
          : "Bearer-Token",
    );
    if (provider) {
      provider.onchange = () => {
        lan.parentNode.hidden = host.parentNode.hidden =
          provider.value !== "searx";
      };
      provider.onchange();
      C.append(
        sub(
          "DuckDuckGo kann automatische Suchen begrenzen. TitanOS sucht über das gekoppelte NAS (eigenes SearXNG oder DuckDuckGo) und braucht dort das Recht „Internet“; antwortet es nicht, sucht das Handy selbst. Deep Research ruft Seiten ab und übermittelt Auszüge und Suchfragen an das zugewiesene Modell.",
        ),
      );
    }
    C.append(
      sub(
        "Nur vertrauenswürdige Server verwenden. Bei HTTP können Daten im lokalen Netz mitgelesen werden.",
      ),
    );
    // Alarm code: its own secret, only sent when the panel asks for one, never to the model.
    let alarm = null;
    if (p.type === "home") {
      const code = field("Code für die Alarmanlage (optional)", "", "password");
      if (p.alarmSet) code.placeholder = "Hinterlegt · leer lassen zum Behalten";
      const drop = p.alarmSet ? toggle("Hinterlegten Code löschen", false) : null;
      C.append(
        sub(
          "Scharf- und Unscharfschalten fragt immer nach. Den Code schickt Kyce nur, wenn die Alarmanlage einen verlangt.",
        ),
      );
      alarm = () => ({ alarmCode: code.value, alarmErase: !!drop?.checked });
    }
    if (p.type === "home" && S.links.some((x) => x.id === "home")) homeDevices(() => editLink(p));
    read = () => ({
      ...token(),
      ...(alarm ? alarm() : {}),
      name: name?.value || p.name,
      provider: provider?.value,
      url: !provider || provider.value === "searx" ? host.value.trim() : "",
      lan: lan.checked,
    });
  }
  if (S.links.some((x) => x.id === p.id))
    C.append(
      btn(
        "Verbindung entfernen",
        () =>
          erase(
            "link",
            p.id,
            "Verbindung und gespeicherter Schlüssel werden entfernt.",
            () => editLink(p),
            links,
          ),
        "danger plain",
      ),
    );
  action("Speichern", async () => {
    await api("saveLink", { ...p, ...read() });
    await reload();
    parent();
  });
}
// The device list Kyce keeps from Home Assistant: count, age, refresh and the list itself.
function homeDevices(back) {
  C.append(head("Geräte"));
  const info = sub("Geräteliste wird geladen …"),
    kinds = { light: "Lichter", switch: "Schalter", cover: "Rollläden und Tore", climate: "Heizung und Klima", media_player: "Medien", fan: "Lüfter", lock: "Schlösser", scene: "Szenen", script: "Skripte", input_boolean: "Helfer", sensor: "Sensoren", binary_sensor: "Melder", vacuum: "Saugroboter" };
  const show = (list) => {
    const items = list?.items || [];
    info.textContent = items.length
      ? items.length + " Geräte · Stand " + fmt(list.time) + (list.rooms ? " · mit Räumen" : "") + ". Kyce frischt die Liste täglich auf und sucht Geräte darin, bevor es schaltet."
      : "Noch keine Geräteliste. Mit „Jetzt aktualisieren“ lädt Kyce sie aus Home Assistant.";
    view.hidden = !items.length;
  };
  const view = btn("Geräteliste ansehen", async () => {
    const list = await api("homeDevices");
    sheet("Geräte in Home Assistant", back);
    const groups = {};
    for (const d of list.items || []) (groups[kinds[d.domain] || d.domain] ||= []).push(d);
    for (const [g, items] of Object.entries(groups).sort()) {
      C.append(head(g + " · " + items.length));
      for (const d of items.sort((a, b) => a.name.localeCompare(b.name, "de")))
        C.append(make("div", "row" + (d.hidden ? " muted" : ""), make("span", "grow truncate", d.name), make("small", "", (d.area ? d.area + " · " : "") + (d.hidden ? "Einstellung" : d.entity))));
    }
  }, "plain");
  const refresh = btn("Jetzt aktualisieren", async () => {
    refresh.disabled = true;
    info.textContent = "Lädt aus Home Assistant …";
    try {
      show(await api("homeRefresh"));
    } catch (e) {
      info.textContent = "Nicht geladen: " + (e.message || e);
    } finally {
      refresh.disabled = false;
    }
  }, "plain");
  C.append(info, refresh, view);
  api("homeDevices").then(show, () => show(null));
}

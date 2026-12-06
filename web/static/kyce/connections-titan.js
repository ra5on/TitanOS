// TitanOS pairing and notes.
"use strict";
// TitanOS: pair Kyce like the TitanOS app (link from Mein Konto › Geräte, confirmed there with
// the account password), then notes and projects. No password is stored on the phone.
let titanPoll = 0,
  titanConfirmed = false;
async function titan(back, link) {
  if (document.body.classList.contains("quick")) return api("expand", { owner, thread });
  clearTimeout(titanPoll);
  sheet("TitanOS", back);
  let st = await api("titanStatus");
  // A pairing link can come from any page or app: pair only after the user confirms here, and
  // an existing pairing stays until TitanOS confirms the new one.
  if (link && !titanConfirmed) {
    const servers = [...String(link).matchAll(/[?&]a=([^&#]+)/g)].map((m) => {
      try {
        return decodeURIComponent(m[1]).replace(/!.*$/, "");
      } catch {
        return "";
      }
    }).filter(Boolean);
    return confirmAction(
      "Mit TitanOS koppeln?",
      "Ein Kopplungslink möchte Kyce mit " + (servers.join(" oder ") || "einem TitanOS-Server") + " verbinden." +
        (st.state === "paired" ? " Nach deiner Bestätigung in TitanOS ersetzt das die Kopplung mit " + st.server + "." : "") +
        " Nur koppeln, wenn du den Link gerade selbst in TitanOS geöffnet hast.",
      "Koppeln",
      async () => {
        titanConfirmed = true;
        try {
          await titan(back, link);
        } finally {
          titanConfirmed = false;
        }
      },
      () => titan(back),
    );
  }
  if (link) {
    try {
      const r = await api("titanClaim", { link });
      st = { state: r.state, server: r.server, fingerprint: r.fingerprint };
    } catch (e) {
      C.append(make("div", "access-card", make("b", "", "Kopplung nicht möglich"), sub(e.message)));
    }
  }
  if (st.state === "paired") {
    C.append(
      make(
        "div",
        "rights-summary ok",
        make("b", "", "Gekoppelt" + (st.user ? " als " + st.user : "")),
        sub(st.server + (st.online === false ? " · gerade nicht erreichbar: " + (st.problem || "") : " · erreichbar")),
      ),
      item("chat", "Kyce auf TitanOS", "Chats, Kontakte, Kalender, Mail, Dateien, Notizen und Aufgaben", () => api("openNAS")),
      item("settings", "Verbindung und Freigaben", "Steuerung im Browser, Kontaktregeln und Gedächtnis", () => portalPage(() => titan(back))),
      item("plus", "Ollama von TitanOS als Modell hinzufügen", "Danach je Profil Modell und lokales Ersatzmodell wählen.", async () => {
        await api("saveModel",{id:"titan-ollama",name:"TitanOS · Ollama",type:"titan",model:"local",context:8192});
        await sync(); editAgent(agent());
      }),
      sub("Sag zum Beispiel „Notiere in TitanOS: Reifen wechseln“, „Suche in meinen Notizen nach Reifen“ oder „Zeig meine TitanOS-Notizen“. Projekte legst du unter dem jeweiligen Projekt als Notiz ab."),
      item("file", "Notizen ansehen", "Die neuesten Notizen aus TitanOS", () => titanNotes(() => titan(back))),
      btn("Trennen", () =>
        confirmAction("TitanOS trennen?", "Kyce vergisst den Schlüssel. In TitanOS unter Einstellungen › Handy kannst du das Gerät zusätzlich beenden.", "Trennen", async () => {
          await api("titanUnpair");
          await reload();
          await titan(back);
        }, () => titan(back)),
        "plain danger",
      ),
    );
    return;
  }
  if (st.state === "claimed") {
    C.append(
      make("div", "rights-summary", make("b", "", "Jetzt in TitanOS bestätigen"), sub("Im Browser erscheint „" + "Kyce möchte sich anmelden“. Mit Kontopasswort bestätigen.")),
    );
    if (st.fingerprint)
      C.append(sub("Vergleiche diesen Fingerabdruck mit dem im Browser:"), make("p", "fingerprint", st.fingerprint));
    C.append(sub("Kyce wartet …"));
    const v = panelVersion;
    const tick = async () => {
      if (!modal.open || panelVersion !== v) return;
      let state;
      try {
        state = await api("titanWait");
      } catch (e) {
        tell(e.message);
        return;
      }
      if (state === "paired") {
        tell("Mit TitanOS gekoppelt");
        await reload();
        return titan(back);
      }
      if (state === "rejected" || state === "expired") {
        tell(state === "rejected" ? "In TitanOS abgelehnt" : "Code abgelaufen");
        await reload();
        return titan(back);
      }
      titanPoll = setTimeout(tick, 2500);
    };
    titanPoll = setTimeout(tick, 1500);
    C.append(btn("Abbrechen", async () => (await api("titanUnpair"), titan(back)), "plain"));
    return;
  }
  if (st.state === "ended")
    C.append(make("div", "access-card", make("b", "", "Kopplung beendet"), sub("TitanOS kennt dieses Handy nicht mehr. Bitte neu koppeln.")));
  C.append(
    sub("Kyce meldet sich bei TitanOS wie die TitanOS-App an: mit einem eigenen Schlüssel auf diesem Handy, ohne Passwort. Danach kann Kyce Notizen lesen und anlegen und Projekte als Notiz ablegen."),
    stepCard({
      n: 1,
      title: "QR-Code in TitanOS anzeigen",
      done: false,
      why: "Im Browser in TitanOS: Einstellungen › Handy › „Android-App koppeln“.",
      guide: ["Den QR-Code mit der Kamera dieses Handys scannen und „Kyce“ wählen.", "Oder „Auf diesem Handy öffnen“ / den Link kopieren und unten einfügen."],
    }),
  );
  const field_ = field("Kopplungslink (titanos://pair?…)", "");
  C.append(
    btn("Koppeln", async () => {
      if (!field_.value.trim()) throw new Error("Bitte den Link einfügen.");
      await titan(back, field_.value.trim());
    }, "primary"),
    sub("Voraussetzung: ein TitanOS, das Kyce als App kennt. Sonst meldet TitanOS „unbekannte App“."),
  );
}

async function titanNotes(back) {
  const list = await api("titanNotes", { query: "" });
  sheet("TitanOS-Notizen", back);
  const notes = list.filter((n) => !n.trashed).slice(0, 60);
  if (!notes.length) C.append(make("div", "empty", "Keine Notizen"));
  for (const n of notes)
    C.append(
      item("file", n.title || "Ohne Titel", n.excerpt || "", async () => {
        const full = await api("titanNote", { note: n.id });
        sheet(n.title || "Notiz", () => titanNotes(back));
        const body = make("div", "prose");
        prose(body, full.text || "");
        C.append(body);
      }),
    );
}

async function portalPage(back) {
  const state = await api("portal");
  sheet("Kyce in TitanOS", back);
  C.append(sub("Das gekoppelte Konto kann bei aktiver Verbindung deine Handy-Chats, Profile, Projekte, Nachrichten und dein Wissen lesen. Ein Stand von Profilen und Einstellungen samt Kontaktregeln bleibt auf dem NAS auch offline lesbar, bis du das Gerät dort beendest."));
  const on = toggle("Fernzugriff erlauben", state.on);
  const write = toggle("Aufträge starten, Wissen bearbeiten und Antworten senden", state.write);
  const rules = toggle("Profile, Einstellungen und automatische Antworten ändern", state.rules);
  const chats = toggle("Abgeschlossene Chats von " + agent().name + " und TitanOS abgleichen", state.chats);
  if(state.synced) C.append(sub("Letzter Abgleich · " + new Date(state.synced).toLocaleString()));
  const memory = toggle("Erinnerungen von " + agent().name + " und TitanOS beidseitig verwenden", state.memory);
  C.append(sub("Die freigegebenen Erinnerungen können an das jeweils gewählte Modell gehen. Erneutes Speichern verwirft offene Aufträge der bisherigen Freigabe. " + (state.status || "")));
  action("Speichern", async () => {
    await api("portal",{on:on.checked,write:write.checked,rules:rules.checked,memory:memory.checked,chats:chats.checked,owner});
    await back();
  });
}

async function outboxPage() {
  sheet("TitanOS-Aufträge");
  const text=field("Auftrag","","area");
  C.append(sub("Kyce wartet, bis TitanOS erreichbar ist. Das Ergebnis und offene Freigaben stehen unter TitanOS."));
  action("Auftrag vormerken",async()=>{await api("nasQueue",{text:text.value});await outboxPage()});
  for(const job of await api("nasQueue"))
    C.append(item("chat",job.text,job.error || (job.taken?"Übernommen":job.claimed?"Wartet auf Bestätigung":"Wartet auf TitanOS"),async()=>{
      if(job.claimed)return api("openNAS");
      confirmAction("Auftrag zurückziehen?",job.text,"Zurückziehen",async()=>{
        await api("nasQueue",{withdraw:job.id});await outboxPage();
      },outboxPage);
    }));
}
async function offlinePage() {
  sheet("Offline verfügbar");
  C.append(sub("Du wählst einzelne Kopien und aktualisierst sie selbst. Beim Trennen in Kyce werden diese Kopien entfernt."),
    item("folder","Fotos und Dateien auswählen","TitanOS-Freigaben",()=>offlineBrowse({op:"roots"},offlinePage)),
    item("mail","Mails auswählen","Nachrichtentext ohne Anhänge",()=>offlineBrowse({op:"accounts"},offlinePage)));
  for(const f of await api("offline",{op:"list"})) C.append(item("file",f.name,fmt(f.time),()=>{
    sheet(f.name,offlinePage);
    const run=op=>api("offline",{op,id:f.id});
    C.append(btn("Öffnen",async()=>{
      const text=await run("open");
      if(f.mail){sheet(f.name,offlinePage);C.append(make("p","prose",text));}
    }),btn("Aktualisieren",async()=>{await run("refresh");await offlinePage();}),
    btn("Offlinekopie entfernen",async()=>{await run("forget");await offlinePage();},"plain danger"));
  }));
}
async function offlineBrowse(req,back){
  const result=await api("offline",req), here=()=>offlineBrowse(req,back);
  sheet(req.path||req.folder||"TitanOS",back);
  for(const f of result.list||result.messages||[]){
    const name=f.subject||f.email||f.name||"(ohne Betreff)";
    const next={
      roots:{op:"files",root:f.id,path:""},
      files:{...req,op:f.dir?"files":"file",path:[req.path,f.name].filter(Boolean).join("/")},
      accounts:{op:"folders",account:f.id},
      folders:{op:"messages",account:req.account,folder:f.path},
      messages:{...req,op:"mail",uid:f.uid}
    }[req.op];
    const leaf=["mail","file"].includes(next.op);
    C.append(item(leaf?"download":"folder",name,leaf?"Offline speichern":"Öffnen",async()=>{
      if(!leaf)return offlineBrowse(next,here);
      await api("offline",{...next,name});tell("Offline gespeichert");
    }));
  }
  if(result.next)C.append(btn("Weitere",()=>offlineBrowse({...req,before:result.next},here)));
}

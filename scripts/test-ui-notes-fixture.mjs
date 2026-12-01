// Isolated note API with revision and permission fixtures for browser acceptance tests.
export function notesFake() {
  const now = () => new Date().toISOString();
  let n = 0;
  const id = () => (++n).toString(16).padStart(16, "0");
  const st = {
    folders: [],
    notes: [
      {
        id: "6a1c0d6d-6f1a-4a3b-9c1d-2e3f4a5b6c7d",
        title: "Urlaubsplanung mit einem sehr langen Titel, der umbrechen muss",
        created: "2026-11-28T10:00:00Z",
        updated: "2026-11-28T10:00:00Z",
        rev: 3,
        size: 40,
        by: "bea",
        sharedBy: "bea",
        readOnly: true,
        attachments: [],
        text: "# Urlaubsplanung mit einem sehr langen Titel, der umbrechen muss\n- [ ] Koffer\n",
      },
    ],
    shares: {},
    puts: [],
    versions: {},
  };
  const title = (t) =>
    (t.split("\n").find((l) => l.trim()) || "").replace(/^[#\s>*+-]*(\[[ xX]\]\s*)?/, "").trim();
  const meta = (x) => {
    const { text: _t, ...m } = x;
    return { ...m, shares: (st.shares[x.id] || []).length };
  };
  async function handle(route) {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname.replace("/api/v1", "");
    const method = req.method();
    const body = () => req.postDataJSON() || {};
    const json = (v, status = 200) => route.fulfill({ status, json: v });
    if (path === "/notes" && method === "GET")
      return json({ folders: st.folders, notes: st.notes.filter((x) => !x.trashed).map(meta) });
    if (path === "/notes/lock/pepper") return json({ pepper: "cGVwcGVyLW9mLXRoaXMtbmFz" });
    if (path === "/notes/lock") {
      if (method === "PUT") st.keyring = body().keyring;
      return json({ keyring: st.keyring ?? null, pepper: st.keyring ? "cGVwcGVyLW9mLXRoaXMtbmFz" : "" });
    }
    if (path === "/notes/preview")
      return json({
        url: url.searchParams.get("url"),
        site: "Beispiel-Seite",
        title: "Home Assistant: Automationen Schritt für Schritt erklärt",
        description: "Eine Anleitung mit Beispielen für Bewegungsmelder, Licht und Zeitpläne.",
        image: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkqDOrBwADqQGVf3JD+QAAAABJRU5ErkJggg==",
      });
    if (path === "/notes/import" && method === "POST")
      return json({ folder: "f-import", notes: 3, folders: 1, attachments: 2 });
    if (/\/attachments\/a-yaml$/.test(path))
      return route.fulfill({ status: 200, contentType: "application/octet-stream", body: "trigger:\n  - platform: state\n    entity_id: binary_sensor.flur\n" });
    if (path === "/notes/trash" && method === "GET")
      return json({ notes: st.notes.filter((x) => x.trashed).map(meta), days: 30 });
    if (path === "/notes/trash" && method === "DELETE") {
      st.notes = st.notes.filter((x) => !x.trashed);
      return json({ deleted: 1 });
    }
    if (path === "/notes/app") return json({ enabled: true, available: true, volume: "Data" });
    if (path === "/notes/share-accounts") return json([{ name: "bea" }, { name: "carl-mit-langem-namen" }]);
    if (path === "/notes/search") {
      const q = (url.searchParams.get("q") || "").toLowerCase();
      return json(
        st.notes
          .filter((x) => (x.title + x.text).toLowerCase().includes(q))
          .map((x) => ({ note: meta(x), line: x.text.split("\n").find((l) => l.toLowerCase().includes(q)) })),
      );
    }
    if (path === "/notes/folders" && method === "POST") {
      const b = body();
      const f = { id: id(), name: b.name.trim(), parent: b.parent || undefined };
      st.folders.push(f);
      return json(f, 201);
    }
    if (path === "/notes/notes" && method === "POST") {
      const b = body();
      const x = {
        id: id(),
        folder: b.folder || undefined,
        title: title(b.text),
        created: now(),
        updated: now(),
        rev: 1,
        size: b.text.length,
        by: "alex",
        attachments: [],
        text: b.text,
        tags: [...b.text.matchAll(/(?:^|\s)#([\p{L}][\p{L}\p{N}_-]*)/gu)].map((m) => m[1].toLowerCase()),
      };
      st.notes.unshift(x);
      return json(x, 201);
    }
    let m = /^\/notes\/(notes|folders)\/([^/]+)\/shares$/.exec(path);
    if (m) {
      if (method === "PUT") st.shares[m[2]] = body().shares;
      return json({ id: m[2], kind: m[1], shares: st.shares[m[2]] || [] });
    }
    m = /^\/notes\/notes\/([^/]+)\/versions(?:\/(\d+))?$/.exec(path);
    if (m) {
      const list = st.versions[decodeURIComponent(m[1])] || [];
      if (m[2]) return json(list.find((v) => v.rev === Number(m[2])));
      return json({ versions: list.map(({ text: _x, ...v }) => v) });
    }
    m = /^\/notes\/notes\/([^/]+)\/backlinks$/.exec(path);
    if (m) {
      const target = st.notes.find((y) => y.id === decodeURIComponent(m[1]));
      return json({ notes: st.notes.filter((y) => !y.trashed && target && y.id !== target.id && y.text.toLowerCase().includes("[[" + target.title.toLowerCase() + "]]")).map(meta) });
    }
    m = /^\/notes\/notes\/([^/]+)$/.exec(path);
    if (m) {
      const x = st.notes.find((y) => y.id === decodeURIComponent(m[1]));
      if (!x) return json({ error: { code: "notes_not_found", message: "x" } }, 404);
      if (method === "GET") return json(x);
      if (method === "DELETE") {
        if (x.trashed) st.notes = st.notes.filter((y) => y !== x);
        else x.trashed = now();
        return route.fulfill({ status: 204, body: "" });
      }
      if (method === "PUT") {
        const b = body();
        if (b.text !== undefined) {
          if (b.rev !== x.rev) return json({ error: { code: "notes_conflict", message: "x" } }, 409);
          (st.versions[x.id] ||= []).unshift({ rev: x.rev, saved: x.updated, by: "alex", title: x.title, size: x.text.length, text: x.text });
          if (b.lock) x.locked = true;
          if (b.unlock) x.locked = false;
          if (x.locked && !b.text.startsWith("titanos-locked-note:v1\n")) return json({ error: { code: "notes_locked", message: "x" } }, 409);
          Object.assign(x, { text: b.text, title: x.locked ? b.title || x.title : title(b.text), rev: x.rev + 1, updated: now(), size: b.text.length, tags: [...b.text.matchAll(/(?:^|\s)#([\p{L}][\p{L}\p{N}_-]*)/gu)].map((m) => m[1].toLowerCase()) });
          st.puts.push(b.text);
        }
        if (b.pinned !== undefined) x.pinned = b.pinned;
        if (b.template !== undefined) x.template = b.template;
        if (b.restore) delete x.trashed;
        if (b.folder !== undefined) x.folder = b.folder || undefined;
        return json(x);
      }
    }
    return json({ error: { code: "not_found", message: path } }, 404);
  }
  return { st, handle };
}

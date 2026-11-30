// Device acceptance with synthetic in-memory accounts and notes. Serves only
// the built static UI and fixture responses, with no route to a live TitanOS.
import http from "node:http";
import https from "node:https";
import { readFile, stat } from "node:fs/promises";
import { resolve } from "node:path";
import { candidateRoot, serveUI } from "./notes-preview-static.mjs";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
import { notesFake } from "./test-ui-notes-fixture.mjs";

await stat(resolve(candidateRoot, "index.html"));
const host = process.env.TEST_ADDRESS || "127.0.0.1",
  port = Number(process.env.TEST_PORT || 5349);
const fake = notesFake();
const drawing = {
  kind: "draw",
  key: "plan",
  nodes: [
    { id: "a", symbol: "device", label: "Server", x: 25, y: 40 },
    { id: "b", symbol: "tailnet", label: "Switch", x: 70, y: 50 },
  ],
  edges: [["a", "b"]],
};
fake.st.notes.push({
  ...fake.st.notes[0],
  id: "1111222233334444",
  by: "alex",
  sharedBy: undefined,
  readOnly: false,
  title: "Werkstatt",
  text: [
    "# Werkstatt",
    "",
    "Übersicht [[Bauplan]] und #technik.",
    "",
    "| Teil | Anzahl |",
    "| --- | ---: |",
    "| Dose | 2 |",
    "",
    "- [ ] Aufmaß",
    "",
    "```titanos-note",
    JSON.stringify(drawing),
    "```",
    "",
  ].join("\n"),
});
let serveShell;
const fixtureContext = {
  addInitScript() {},
  route(_pattern, fn) {
    serveShell = fn;
  },
  routeWebSocket() {},
  newPage() {
    return { setDefaultTimeout() {}, on() {} };
  },
};
await fixtureFactory({ newContext: () => fixtureContext }, [])("owner", "graphit", 390, "de", {
  nativeShell: true,
});
const handler = async (req, res) => {
  try {
    const url = new URL(req.url, "http://preview.invalid");
    res.setHeader("Cache-Control", "no-store");
    if (url.pathname.startsWith("/api/v1/")) {
      const chunks = [];
      let size = 0;
      for await (const chunk of req) {
        size += chunk.length;
        if (size > 2 ** 20) {
          res.writeHead(413);
          res.end();
          return;
        }
        chunks.push(chunk);
      }
      const body = Buffer.concat(chunks).toString();
      const route = {
        request: () => ({
          url: () => url.href,
          method: () => req.method,
          postDataJSON: () => (body ? JSON.parse(body) : {}),
          headers: () => req.headers,
        }),
        fulfill: ({ status = 200, json, body, contentType, headers = {} }) => {
          res.writeHead(status, {
            "Content-Type": contentType || (json !== undefined ? "application/json" : "text/plain"),
            ...headers,
          });
          res.end(json !== undefined ? JSON.stringify(json) : body);
        },
      };
      if (url.pathname === "/api/v1/services/state")
        return route.fulfill({ json: { notes: true, agent: true } });
      if (url.pathname.startsWith("/api/v1/notes")) return await fake.handle(route);
      return await serveShell(route);
    }
    await serveUI(candidateRoot, req, res);
  } catch (error) {
    if (!res.headersSent) res.writeHead(error.code === "ENOENT" ? 404 : 500);
    res.end();
  }
};
const tls = process.env.TEST_TLS_CERT && process.env.TEST_TLS_KEY;
const server = tls
  ? https.createServer(
      { cert: await readFile(process.env.TEST_TLS_CERT), key: await readFile(process.env.TEST_TLS_KEY) },
      handler,
    )
  : http.createServer(handler);
server.listen(port, host, () =>
  console.log(`Notizen-Prüfstand mit Beispieldaten: ${tls ? "https" : "http"}://${host}:${port}/`),
);

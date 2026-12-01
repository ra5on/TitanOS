// Both the physical preview and the same-origin upgrade use ordinary HTTP resources.
import { readFile } from "node:fs/promises";
import { dirname, extname, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

export const candidateRoot = resolve(
  dirname(fileURLToPath(import.meta.url)),
  "../backend/internal/webui/dist",
);
const mime = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript",
  ".mjs": "text/javascript",
  ".json": "application/json",
  ".css": "text/css",
  ".svg": "image/svg+xml",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".webp": "image/webp",
  ".jpg": "image/jpeg",
  ".woff2": "font/woff2",
  ".wasm": "application/wasm",
  ".pdf": "application/pdf",
};

export async function serveUI(root, req, res) {
  try {
    if (req.method !== "GET" && req.method !== "HEAD") {
      res.writeHead(405);
      res.end();
      return;
    }
    const pathname = decodeURIComponent(new URL(req.url, "http://preview.invalid").pathname);
    let path = resolve(root, "." + pathname);
    if (path !== root && !path.startsWith(root + sep)) {
      res.writeHead(404);
      res.end();
      return;
    }
    if (!extname(path)) path = resolve(root, "index.html");
    const bytes = await readFile(path);
    res.writeHead(200, {
      "Cache-Control": "no-store",
      "Content-Type": mime[extname(path)] || "application/octet-stream",
    });
    res.end(req.method === "HEAD" ? undefined : bytes);
  } catch (error) {
    res.writeHead(error.code === "ENOENT" ? 404 : 500);
    res.end();
  }
}

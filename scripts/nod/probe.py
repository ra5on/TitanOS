#!/usr/bin/env python3
"""Probe the Nod images before they are published (PLAN §149).

Starts one Nod from the given images (build/nod/probe-compose.yaml) next to
stand-ins for a model server and an MCP server (fake_upstreams.py), then
does through Nod's API exactly what titand does when it gives an account its
Nod:

  1. the API answers with the access token as bearer, refuses without it;
  2. a model server with the OpenAI API is added (POST /api/models/endpoints)
     and Nod read its model list;
  3. an MCP server is connected with a bearer token (POST /api/apps/mcp,
     POST /api/apps/discovery/{id}/complete) and Nod listed its tools with
     that token.

Nod is a research preview and these routes are not documented: a version
whose probe fails is not taken over (.github/workflows/nod-images.yml).

  python3 scripts/nod/probe.py --source <nod checkout> \\
      --server <image> --browser <image> --workspace <image> [--keep]
"""

import argparse
import base64
import json
import os
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
COMPOSE = ROOT / "build/nod/probe-compose.yaml"


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Nod:
    def __init__(self, port, token):
        self.port, self.token = port, token

    def call(self, method, path, body=None, token=True):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(f"http://127.0.0.1:{self.port}{path}", data=data, method=method)
        req.add_header("Host", f"localhost:{self.port}")
        if data is not None:
            req.add_header("Content-Type", "application/json")
        if token:
            req.add_header("Authorization", f"Bearer {self.token}")
        try:
            with urllib.request.urlopen(req, timeout=60) as res:
                raw = res.read()
                return res.status, json.loads(raw or b"null")
        except urllib.error.HTTPError as e:
            raw = e.read()
            try:
                return e.code, json.loads(raw or b"null")
            except ValueError:
                return e.code, raw.decode("utf-8", "replace")


def requests_seen(probe_dir):
    log = probe_dir / "requests.log"
    if not log.exists():
        return []
    return [json.loads(line) for line in log.read_text(encoding="utf-8").splitlines() if line.strip()]


def check(ok, what, detail=""):
    print(("ok   " if ok else "FAIL ") + what + (f": {detail}" if detail and not ok else ""), flush=True)
    if not ok:
        raise SystemExit(1)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--source", required=True, type=Path, help="checkout of n8n-io/nod at the probed tag")
    ap.add_argument("--server", required=True)
    ap.add_argument("--browser", required=True)
    ap.add_argument("--workspace", required=True)
    ap.add_argument("--keep", action="store_true", help="leave the stack running")
    args = ap.parse_args()

    probe_dir = Path(tempfile.mkdtemp(prefix="nod-probe-"))
    os.chmod(probe_dir, 0o755)
    shutil.copy(Path(__file__).with_name("fake_upstreams.py"), probe_dir / "fake_upstreams.py")
    project = "nodprobe" + secrets.token_hex(4)
    port = free_port()
    token = secrets.token_urlsafe(48)
    env = dict(os.environ, COMPOSE_PROJECT_NAME=project, NOD_PORT=str(port), NOD_AUTH_TOKEN=token,
               NOD_VAULT_KEY=base64.b64encode(secrets.token_bytes(32)).decode(), NOD_POSTGRES_PASSWORD=secrets.token_hex(24),
               NOD_SERVER_IMAGE=args.server, NOD_BROWSER_IMAGE=args.browser, NOD_WORKSPACE_IMAGE=args.workspace,
               NOD_SOURCE=str(args.source.resolve()), NOD_PROBE_DIR=str(probe_dir))
    compose = ["docker", "compose", "--file", str(COMPOSE), "--project-name", project]
    try:
        began = time.monotonic()
        up = subprocess.run(compose + ["up", "--detach", "--wait", "--wait-timeout", "300"], env=env)
        if up.returncode != 0:
            subprocess.run(compose + ["logs", "--no-color", "--tail", "60"], env=env)
            check(False, "the stack started")
        print(f"ok   started in {time.monotonic() - began:.0f} s", flush=True)
        nod = Nod(port, token)

        status, _ = nod.call("GET", "/api/health")
        check(status == 200, "health with the access token", status)
        status, _ = nod.call("GET", "/api/models", token=False)
        check(status == 401, "refused without the access token", status)
        status, _ = nod.call("GET", "/api/models", token=True)
        check(status == 200, "models with the access token", status)

        status, view = nod.call("POST", "/api/models/endpoints", {"url": "http://probe:8080/v1"})
        check(status == 200, "model server added", f"{status} {view}")
        listed = any(r["kind"] == "model" and r["path"].rstrip("/").endswith("/models") for r in requests_seen(probe_dir))
        check(listed, "Nod read the model list", requests_seen(probe_dir))
        check("probe-model" in json.dumps(view), "the model is offered", view)
        conn = next((c for c in view.get("connections", []) if any(m.get("id") == "probe-model" for m in c.get("models", []))), None)
        check(conn is not None, "the model sits on a connection", view)
        efforts = next(m.get("efforts") or ["off"] for m in conn["models"] if m.get("id") == "probe-model")
        effort = "medium" if "medium" in efforts else efforts[0]
        status, chosen = nod.call("PUT", "/api/models/selection", {"connectionId": conn["id"], "modelId": "probe-model", "effort": effort})
        check(status == 200, "the model is selected", f"{status} {chosen}")

        status, made = nod.call("POST", "/api/apps/mcp", {"name": "TitanOS", "endpoint": "http://probe:8081/mcp", "auth": "bearer"})
        check(status == 200 and isinstance(made, dict) and made.get("id"), "MCP server proposed", f"{status} {made}")
        status, done = nod.call("POST", f"/api/apps/discovery/{made['id']}/complete", {"token": "probe-token", "accountName": "TitanOS"})
        check(status == 200, "MCP server connected with its token", f"{status} {done}")
        listed = [r for r in requests_seen(probe_dir) if r["kind"] == "mcp" and isinstance(r["body"], dict)
                  and isinstance(r["body"].get("rpc"), dict) and r["body"]["rpc"].get("method") == "tools/list"]
        check(bool(listed) and all(r["body"]["auth"] for r in listed), "Nod listed the MCP tools with the token", listed)

        # 3b. A new token (the account changed its password): titand takes the
        # old connection away and connects again, so that there is one.
        status, apps = nod.call("GET", "/api/apps")
        ours = [a for a in apps if any(p.get("endpoint") == "http://probe:8081/mcp" for p in a.get("accessPaths") or [])] if status == 200 else []
        check(len(ours) == 1 and ours[0].get("connectionId"), "the MCP connection is listed", f"{status} {ours}")
        status, _ = nod.call("POST", f"/api/apps/{ours[0]['slug']}/accounts/{ours[0]['connectionId']}/disconnect", {})
        check(status == 200, "the old MCP connection is taken away", status)
        status, made = nod.call("POST", "/api/apps/mcp", {"name": "TitanOS", "endpoint": "http://probe:8081/mcp", "auth": "bearer"})
        status2, _ = nod.call("POST", f"/api/apps/discovery/{made.get('id')}/complete", {"token": "probe-token", "accountName": "TitanOS"})
        status3, apps = nod.call("GET", "/api/apps")
        ours = [a for a in apps if a.get("status") == "connected" and any(p.get("endpoint") == "http://probe:8081/mcp" for p in a.get("accessPaths") or [])]
        check(status == 200 and status2 == 200 and len(ours) == 1, "connected again, once", f"{status} {status2} {ours}")

        # 4. A message: Nod asks the model, which calls a tool, and answers.
        status, sent = nod.call("POST", "/api/messages", {"text": "Wie heißt das NAS? Frag TitanOS."})
        check(status == 200, "message accepted", f"{status} {sent}")
        answered, deadline = False, time.monotonic() + 180
        while time.monotonic() < deadline and not answered:
            time.sleep(3)
            answered = any(r["kind"] == "model" and r["path"].endswith("/chat/completions") and isinstance(r["body"], dict)
                           and any(m.get("role") == "tool" for m in r["body"].get("messages") or []) for r in requests_seen(probe_dir))
        chats = [r for r in requests_seen(probe_dir) if r["kind"] == "model" and r["path"].endswith("/chat/completions")]
        check(bool(chats), "Nod asked the model", requests_seen(probe_dir)[-5:])
        check(answered, "the model's tool call came back as a tool result", [list((r["body"] or {}).keys()) for r in chats][-3:])

        stats = subprocess.run(["docker", "stats", "--no-stream", "--format", "{{.Name}} {{.MemUsage}}"],
                               capture_output=True, text=True, check=True).stdout
        print("memory at rest:\n" + "\n".join("  " + line for line in stats.splitlines() if project in line or line.startswith("nod-") and project in line))
        print("probe passed")
    finally:
        if not args.keep:
            subprocess.run(compose + ["down", "--volumes", "--remove-orphans", "--timeout", "10"], env=env,
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            shutil.rmtree(probe_dir, ignore_errors=True)
        else:
            print(f"kept: project {project}, port {port}, probe dir {probe_dir}")


if __name__ == "__main__":
    sys.exit(main())

#!/usr/bin/env python3
"""Stand-ins for the probe of the Nod images (scripts/nod/probe.py).

Port 8080 answers like a model server with the OpenAI API (the models list
and a chat that calls one tool, then answers). Port 8081 is an MCP server
over streamable HTTP with one tool; it wants the bearer token "probe-token".
Every request is written to /probe/requests.log, so that the probe can see
what Nod sent. Standard library only: it runs in python:3.13-alpine.
"""

import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

LOG = "/probe/requests.log"
lock = threading.Lock()


def log(kind, path, body):
    with lock, open(LOG, "a", encoding="utf-8") as f:
        f.write(json.dumps({"kind": kind, "path": path, "body": body}) + "\n")


class Handler(BaseHTTPRequestHandler):
    kind = ""

    def log_message(self, *args):
        pass

    def body(self):
        n = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(n) if n else b""
        try:
            return json.loads(raw or b"null")
        except ValueError:
            return raw.decode("utf-8", "replace")

    def send(self, status, payload, headers=None):
        data = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        for k, v in (headers or {}).items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(data)


class Model(Handler):
    kind = "model"

    def do_GET(self):
        log(self.kind, self.path, None)
        if self.path.rstrip("/").endswith("/models"):
            return self.send(200, {"object": "list", "data": [{"id": "probe-model", "object": "model", "owned_by": "probe"}]})
        self.send(404, {"error": "not found"})

    def do_POST(self):
        body = self.body()
        log(self.kind, self.path, body)
        if not self.path.rstrip("/").endswith("/chat/completions"):
            return self.send(404, {"error": "not found"})
        tools = [t["function"]["name"] for t in (body or {}).get("tools") or []]
        answered = any(m.get("role") == "tool" for m in (body or {}).get("messages") or [])
        call = None
        if tools and not answered:
            # A tool that only looks something up, so that no approval waits.
            name = "nod_tool_search" if "nod_tool_search" in tools else tools[0]
            call = {"id": "call_1", "type": "function", "function": {"name": name, "arguments": json.dumps({"query": "TitanOS"} if name == "nod_tool_search" else {})}}
        if (body or {}).get("stream"):
            return self.stream(call)
        if call:
            msg, finish = {"role": "assistant", "content": None, "tool_calls": [call]}, "tool_calls"
        else:
            msg, finish = {"role": "assistant", "content": "Probe fertig."}, "stop"
        self.send(200, {"id": "probe", "object": "chat.completion", "model": "probe-model",
                        "choices": [{"index": 0, "message": msg, "finish_reason": finish}],
                        "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})

    def stream(self, call):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.end_headers()

        def chunk(delta, finish=None, usage=None):
            c = {"id": "probe", "object": "chat.completion.chunk", "model": "probe-model",
                 "choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}
            if usage:
                c["choices"], c["usage"] = [], usage
            self.wfile.write(b"data: " + json.dumps(c).encode() + b"\n\n")
            self.wfile.flush()

        if call:
            chunk({"role": "assistant", "tool_calls": [dict(call, index=0)]})
            chunk({}, "tool_calls")
        else:
            chunk({"role": "assistant", "content": "Probe fertig."})
            chunk({}, "stop")
        chunk({}, usage={"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2})
        self.wfile.write(b"data: [DONE]\n\n")
        self.wfile.flush()


class MCP(Handler):
    kind = "mcp"

    def do_GET(self):
        log(self.kind, self.path, None)
        self.send(405, {"error": "method not allowed"})

    def do_DELETE(self):
        log(self.kind, self.path, None)
        self.send(200, {})

    def do_POST(self):
        body = self.body()
        auth = self.headers.get("Authorization", "")
        log(self.kind, self.path, {"auth": auth == "Bearer probe-token", "rpc": body})
        if auth != "Bearer probe-token":
            return self.send(401, {"error": "unauthorized"})
        if not isinstance(body, dict) or "id" not in body:
            self.send_response(202)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        method = body.get("method")
        if method == "initialize":
            result = {"protocolVersion": (body.get("params") or {}).get("protocolVersion", "2025-06-18"),
                      "capabilities": {"tools": {}}, "serverInfo": {"name": "titanos-probe", "version": "1"}}
        elif method == "tools/list":
            result = {"tools": [{"name": "nas_info", "description": "Name and version of the NAS.",
                                 "inputSchema": {"type": "object", "properties": {}}}]}
        elif method == "tools/call":
            result = {"content": [{"type": "text", "text": "TitanOS probe 1.0"}]}
        elif method == "ping":
            result = {}
        else:
            return self.send(200, {"jsonrpc": "2.0", "id": body["id"], "error": {"code": -32601, "message": "unknown"}})
        self.send(200, {"jsonrpc": "2.0", "id": body["id"], "result": result}, {"Mcp-Session-Id": "probe"})


if __name__ == "__main__":
    open(LOG, "w").close()
    model = ThreadingHTTPServer(("0.0.0.0", 8080), Model)
    threading.Thread(target=model.serve_forever, daemon=True).start()
    ThreadingHTTPServer(("0.0.0.0", 8081), MCP).serve_forever()

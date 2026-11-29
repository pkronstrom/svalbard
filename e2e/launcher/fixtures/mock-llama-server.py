#!/usr/bin/env python3
# A stand-in for llama.cpp's llama-server in the e2e fixture vault. It takes
# llama-server's flags, binds the --host and --port it is given, and answers
# the OpenAI-compatible routes the drive's AI clients use with one fixed
# reply, so the atlas's AI path runs without a model.
import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

REPLY = "MOCK-AI: hello from the fixture"


def flag(name, default):
    args = sys.argv[1:]
    return args[args.index(name) + 1] if name in args and args.index(name) + 1 < len(args) else default


HOST = flag("--host", "127.0.0.1")
PORT = int(flag("--port", "8080"))
MODEL = Path(flag("-m", flag("--model", "mock.gguf"))).stem


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("mock-llama-server: " + fmt % args + "\n")

    def send_json(self, value, status=200):
        body = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        path = self.path.split("?")[0]
        if path == "/health":
            self.send_json({"status": "ok"})
        elif path in ("/v1/models", "/models"):
            self.send_json({"object": "list", "data": [{"id": MODEL, "object": "model", "owned_by": "mock"}]})
        elif path in ("/props", "/slots"):
            self.send_json({})
        else:
            self.send_json({"error": "not found"}, 404)

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        try:
            request = json.loads(self.rfile.read(length) or b"{}")
        except json.JSONDecodeError:
            request = {}
        path = self.path.split("?")[0]
        if path not in ("/v1/chat/completions", "/chat/completions"):
            self.send_json({"error": "not found"}, 404)
            return
        created = int(time.time())
        usage = {"prompt_tokens": 1, "completion_tokens": 8, "total_tokens": 9}
        if not request.get("stream"):
            self.send_json({
                "id": "mock", "object": "chat.completion", "created": created, "model": MODEL,
                "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": REPLY}}],
                "usage": usage,
            })
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.send_header("Connection", "close")
        self.end_headers()

        def chunk(delta, finish=None, extra=None):
            event = {"id": "mock", "object": "chat.completion.chunk", "created": created, "model": MODEL,
                     "choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}
            event.update(extra or {})
            self.wfile.write(b"data: " + json.dumps(event).encode() + b"\n\n")
            self.wfile.flush()

        chunk({"role": "assistant", "content": ""})
        words = REPLY.split(" ")
        for i, word in enumerate(words):
            chunk({"content": word + (" " if i < len(words) - 1 else "")})
        chunk({}, "stop")
        if (request.get("stream_options") or {}).get("include_usage"):
            self.wfile.write(b"data: " + json.dumps({"id": "mock", "object": "chat.completion.chunk", "created": created,
                                                       "model": MODEL, "choices": [], "usage": usage}).encode() + b"\n\n")
        self.wfile.write(b"data: [DONE]\n\n")
        self.wfile.flush()
        self.close_connection = True


ThreadingHTTPServer((HOST, PORT), Handler).serve_forever()

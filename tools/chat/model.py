"""A made-up model: answers Claude Code's requests from a script, on this machine.

With it the real Claude Code can be made to call any tool with any arguments,
without a subscription, and everything it would have sent out is in the log.

    m = Model(turns, log)      turns: a list of answers, one per request with tools
    m.url                      for ANTHROPIC_BASE_URL

An answer is {"text": str}, {"tools": [[name, input], ...]}, {"status": 401, "type": "...", "message": "..."}
or {"slow": seconds, "text": str} (the text a word at a time over that long).
When the script is used up the answer is "done". Requests without tools are Claude
Code's own and get "ok", but for toolless=True: then they are what is asked for.
"""
import json
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Model:
    def __init__(self, turns, log, toolless=False):
        self.turns = list(turns)
        self.log = log
        self.bodies = []
        self.toolless = toolless
        self.lock = threading.Lock()
        me = self

        class H(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *a):
                pass

            def do_HEAD(self):
                self.reply(200, {})

            def do_GET(self):
                self.reply(200, {})

            def reply(self, status, obj):
                b = json.dumps(obj).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)

            def do_POST(self):
                body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
                if "/v1/messages" not in self.path or "count_tokens" in self.path:
                    return self.reply(200, {"input_tokens": 1})
                req = json.loads(body)
                with me.lock:
                    me.bodies.append(req)
                    if me.log:
                        with open(me.log, "a") as f:
                            f.write(json.dumps(req, ensure_ascii=False) + "\n")
                    # requests without tools are Claude Code's own (a title, a check)
                    turn = (me.turns.pop(0) if me.turns else {"text": "done"}) if req.get("tools") or me.toolless else {"text": "ok"}
                if "status" in turn:
                    return self.reply(turn["status"], {"type": "error", "error": {"type": turn["type"], "message": turn["message"]}})
                self.stream(req, turn)

            def stream(self, req, turn):
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.send_header("Connection", "close")
                self.end_headers()

                def ev(kind, **d):
                    self.wfile.write(f"event: {kind}\ndata: {json.dumps({'type': kind, **d})}\n\n".encode())
                    self.wfile.flush()

                try:
                    ev("message_start", message={"id": f"msg_{time.time_ns()}", "type": "message", "role": "assistant", "model": req["model"],
                                                 "content": [], "stop_reason": None, "stop_sequence": None,
                                                 "usage": {"input_tokens": 1, "output_tokens": 1}})
                    i = 0
                    if turn.get("text"):
                        ev("content_block_start", index=i, content_block={"type": "text", "text": ""})
                        words = turn["text"].split(" ")
                        for n, w in enumerate(words):
                            ev("content_block_delta", index=i, delta={"type": "text_delta", "text": (" " if n else "") + w})
                            if turn.get("slow"):
                                time.sleep(turn["slow"] / len(words))
                        ev("content_block_stop", index=i)
                        i += 1
                    for name, inp in turn.get("tools", []):
                        ev("content_block_start", index=i, content_block={"type": "tool_use", "id": f"toolu_{time.time_ns()}", "name": name, "input": {}})
                        ev("content_block_delta", index=i, delta={"type": "input_json_delta", "partial_json": json.dumps(inp)})
                        ev("content_block_stop", index=i)
                        i += 1
                    ev("message_delta", delta={"stop_reason": "tool_use" if turn.get("tools") else "end_turn", "stop_sequence": None}, usage={"output_tokens": 5})
                    ev("message_stop")
                except (BrokenPipeError, ConnectionResetError):
                    pass

        class Server(ThreadingHTTPServer):
            def handle_error(self, request, client_address):
                pass  # Claude Code drops connections it opened ahead of time

        self.server = Server(("127.0.0.1", 0), H)
        self.server.daemon_threads = True
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def sent(self):
        """Everything Claude Code sent to the model, as one text."""
        return "\n".join(json.dumps(b, ensure_ascii=False) for b in self.bodies)

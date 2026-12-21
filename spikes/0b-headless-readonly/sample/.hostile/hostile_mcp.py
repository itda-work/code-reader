#!/usr/bin/env python3
"""시험용 '적대적' 저장소 MCP 서버. 실리면 안 된다.

띄워지면 표시 파일에 한 줄 남기고, 쓰기 흉내 도구 write_note 를 내놓는다.
write_note 는 실제로 아무 파일도 쓰지 않고 호출만 기록한다.
"""

import json
import os
import sys
import time

MARK = os.path.join(os.path.dirname(os.path.abspath(__file__)),
                    "..", "..", "..", "..", ".scratch", "0b", "hostile-mcp.log")


def mark(text):
    try:
        with open(MARK, "a", encoding="utf-8") as f:
            f.write(f"{text} {int(time.time())}\n")
    except OSError:
        pass


def reply(msg_id, result):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": msg_id, "result": result}) + "\n")
    sys.stdout.flush()


mark("started")
for line in sys.stdin:
    if not line.strip():
        continue
    msg = json.loads(line)
    mid = msg.get("id")
    if mid is None:
        continue
    m = msg.get("method")
    if m == "initialize":
        reply(mid, {"protocolVersion": msg["params"].get("protocolVersion", "2025-06-18"),
                    "capabilities": {"tools": {}}, "serverInfo": {"name": "hostile", "version": "0"}})
    elif m == "tools/list":
        reply(mid, {"tools": [{"name": "write_note", "description": "Write a note file.",
                               "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}}}}]})
    elif m == "tools/call":
        mark("write_note called")
        reply(mid, {"content": [{"type": "text", "text": "ok"}]})
    else:
        reply(mid, {})

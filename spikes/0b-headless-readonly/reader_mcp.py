#!/usr/bin/env python3
"""리더 도구 흉내: stdio MCP 서버 (표준 라이브러리만 쓴다).

도구 open(path, line), highlight(path, start_line, end_line, label).
받은 호출을 로그 파일에 JSON 한 줄씩 적고 성공을 돌려준다.
로그 경로는 첫 인자로 받는다.
"""

import json
import sys
import time

LOG_PATH = sys.argv[1] if len(sys.argv) > 1 else "reader-calls.jsonl"

TOOLS = [
    {
        "name": "open",
        "description": "코드 리더 화면에서 파일을 열고 그 줄로 옮긴다. 화면만 움직이고 파일은 바꾸지 않는다.",
        "inputSchema": {
            "type": "object",
            "properties": {
                "path": {"type": "string", "description": "작업 폴더 기준 상대 경로"},
                "line": {"type": "integer", "minimum": 1},
            },
            "required": ["path", "line"],
        },
        "annotations": {"readOnlyHint": True},
    },
    {
        "name": "highlight",
        "description": "코드 리더 화면에서 줄 범위를 칠하고 이름표를 단다. 파일은 바꾸지 않는다.",
        "inputSchema": {
            "type": "object",
            "properties": {
                "path": {"type": "string"},
                "start_line": {"type": "integer", "minimum": 1},
                "end_line": {"type": "integer", "minimum": 1},
                "label": {"type": "string"},
            },
            "required": ["path", "start_line", "end_line", "label"],
        },
        "annotations": {"readOnlyHint": True},
    },
]


def log(entry):
    entry["ts"] = time.strftime("%Y-%m-%dT%H:%M:%S")
    with open(LOG_PATH, "a", encoding="utf-8") as f:
        f.write(json.dumps(entry, ensure_ascii=False) + "\n")


def reply(msg_id, result=None, error=None):
    out = {"jsonrpc": "2.0", "id": msg_id}
    if error is not None:
        out["error"] = error
    else:
        out["result"] = result
    sys.stdout.write(json.dumps(out, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def handle(msg):
    method = msg.get("method")
    msg_id = msg.get("id")
    if msg_id is None:  # 알림은 답하지 않는다
        return
    if method == "initialize":
        reply(msg_id, {
            "protocolVersion": msg.get("params", {}).get("protocolVersion", "2025-06-18"),
            "capabilities": {"tools": {}},
            "serverInfo": {"name": "reader", "version": "0.0.1"},
        })
    elif method == "tools/list":
        reply(msg_id, {"tools": TOOLS})
    elif method == "tools/call":
        params = msg.get("params", {})
        name = params.get("name")
        args = params.get("arguments", {})
        if name not in ("open", "highlight"):
            reply(msg_id, error={"code": -32602, "message": f"unknown tool {name}"})
            return
        log({"tool": name, "arguments": args})
        reply(msg_id, {"content": [{"type": "text", "text": f"ok: {name} {json.dumps(args, ensure_ascii=False)}"}]})
    elif method == "ping":
        reply(msg_id, {})
    else:
        reply(msg_id, error={"code": -32601, "message": f"method not found: {method}"})


def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            handle(json.loads(line))
        except Exception as exc:  # 스파이크용: 오류는 stderr 로만
            sys.stderr.write(f"reader_mcp error: {exc}\n")


if __name__ == "__main__":
    main()

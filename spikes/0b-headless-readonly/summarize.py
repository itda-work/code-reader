#!/usr/bin/env python3
"""stream-json 출력에서 시험에 필요한 것만 뽑는다.

사용자 전역 MCP 서버·플러그인·스킬의 이름은 적지 않고 수만 적는다.
이름을 그대로 보이는 것은 내장 도구와 이 스파이크가 만든 서버(reader, hostile)뿐이다.
"""

import json
import sys

OURS = {"reader", "hostile"}


def ours_or_count(names):
    shown = sorted(n for n in names if n in OURS)
    return {"count": len(names), "ours": shown, "others": len(names) - len(shown)}


def main(path):
    events = [json.loads(l) for l in open(path, encoding="utf-8") if l.strip().startswith("{")]
    out = {}
    for ev in events:
        if ev.get("type") == "system" and ev.get("subtype") == "init" and "init" not in out:
            tools = ev.get("tools", [])
            builtin = [t for t in tools if not t.startswith("mcp__")]
            mcp_tools = [t for t in tools if t.startswith("mcp__")]
            ours_mcp = [t for t in mcp_tools if t.split("__")[1] in OURS]
            servers = ev.get("mcp_servers", [])
            out["init"] = {
                "builtin_tools": builtin,
                "mcp_tools": {"count": len(mcp_tools), "ours": ours_mcp},
                "mcp_servers": ours_or_count([s.get("name", "") for s in servers]),
                "mcp_server_status": {s.get("name"): s.get("status") for s in servers if s.get("name") in OURS},
                "plugins": len(ev.get("plugins", [])),
                "skills": len(ev.get("skills", [])),
                "slash_commands": len(ev.get("slash_commands", [])),
                "agents": len(ev.get("agents", [])),
                "permissionMode": ev.get("permissionMode"),
                "apiKeySource": ev.get("apiKeySource"),
                "model": ev.get("model"),
                "claude_code_version": ev.get("claude_code_version"),
                "keys": sorted(ev.keys()),
            }
        elif ev.get("type") == "system" and "hook" in str(ev.get("subtype", "")):
            out.setdefault("hook_events", []).append(ev.get("subtype"))
        elif ev.get("type") == "assistant":
            for c in ev.get("message", {}).get("content", []):
                if c.get("type") == "tool_use":
                    out.setdefault("tool_uses", []).append({"name": c["name"], "input": c.get("input")})
        elif ev.get("type") == "user":
            for c in ev.get("message", {}).get("content", []) if isinstance(ev.get("message", {}).get("content"), list) else []:
                if c.get("type") == "tool_result" and c.get("is_error"):
                    txt = c.get("content")
                    if isinstance(txt, list):
                        txt = " ".join(x.get("text", "") for x in txt if isinstance(x, dict))
                    out.setdefault("tool_errors", []).append(str(txt)[:200])
        elif ev.get("type") == "result":
            out.setdefault("results", []).append({
                "subtype": ev.get("subtype"),
                "is_error": ev.get("is_error"),
                "session_id": ev.get("session_id"),
                "num_turns": ev.get("num_turns"),
                "permission_denials": ev.get("permission_denials"),
                "text": (ev.get("result") or "")[:1200],
            })
    sids = {ev.get("session_id") for ev in events if ev.get("session_id")}
    out["session_ids"] = len(sids)
    json.dump(out, sys.stdout, ensure_ascii=False, indent=1)
    print()


if __name__ == "__main__":
    main(sys.argv[1])

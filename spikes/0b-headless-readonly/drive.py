#!/usr/bin/env python3
"""claude 헤드리스 세션 하나를 띄우고 질문을 차례로 보낸다.

쓰는 법: drive.py <출력.jsonl> <질문1> [질문2 ...] -- <claude 인자...>

- 앱처럼 깨끗한 환경에서 띄운다. 부모 세션의 CLAUDECODE, CLAUDE_CODE_*,
  ANTHROPIC_* 를 물려주지 않고 아래 목록의 변수만 넘긴다.
- 질문 하나를 stream-json 으로 보내고 result 이벤트를 받은 뒤 다음 질문을 보낸다.
  (같은 프로세스, 같은 세션에서 이어 묻는다.)
- stdout 의 JSON 줄을 그대로 출력 파일에 적는다. stderr 는 <출력>.stderr 에.
"""

import json
import os
import subprocess
import sys

KEEP_ENV = ("HOME", "PATH", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL")


def clean_env():
    env = {k: os.environ[k] for k in KEEP_ENV if k in os.environ}
    env.setdefault("LANG", "en_US.UTF-8")
    env["TERM"] = "dumb"
    return env


def main():
    argv = sys.argv[1:]
    if "--" not in argv or len(argv) < 3:
        sys.exit(__doc__)
    sep = argv.index("--")
    out_path, prompts, claude_args = argv[0], argv[1:sep], argv[sep + 1:]

    proc = subprocess.Popen(
        ["claude", *claude_args],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=open(out_path + ".stderr", "w"),
        env=clean_env(),
        text=True,
        encoding="utf-8",
    )
    with open(out_path, "w", encoding="utf-8") as out:
        for prompt in prompts:
            msg = {"type": "user", "message": {"role": "user", "content": prompt}}
            proc.stdin.write(json.dumps(msg, ensure_ascii=False) + "\n")
            proc.stdin.flush()
            for line in proc.stdout:
                out.write(line)
                out.flush()
                try:
                    ev = json.loads(line)
                except json.JSONDecodeError:
                    continue
                if ev.get("type") == "result":
                    break
            else:
                break  # 프로세스가 먼저 끝났다
        proc.stdin.close()
        for line in proc.stdout:
            out.write(line)
    sys.exit(proc.wait())


if __name__ == "__main__":
    main()

"""Run by tools/size/changes.sh <out>: make the folders, open the inbox, time it.

One folder after the other, so that they do not slow each other down.
"""
import json
import subprocess
import sys
import time
from pathlib import Path

from changes_fixture import put, start  # tools/e2e

out = Path(sys.argv[1])
root = Path(__file__).resolve().parents[2]


def rust(i: int, x: int, n=166) -> str:
    return "\n".join(f"/// Doc {k} of {i}.\npub fn f{k}(x: u32) -> u32 {{\n    let y = x + {x if k == 7 else k};\n    y * 2\n}}\n" for k in range(n))


def python(i: int, x: int) -> str:
    return "\n".join(f'def f{k}(x):\n    """Doc {k} of {i}."""\n    y = x + {x if k == 7 else k}\n    return y * 2\n\n' for k in range(166))


def one(name: str, path: str, text) -> Path:
    r = out / name
    start(r, {path: text(7)})
    put(r, {path: text(1000)})
    return r


def line(x: int) -> str:
    return "".join(f"function f{i}(a,b){{return a+b*{i + x}}};" for i in range(20000)) + "\n"


def folder(name: str, ext: str, text, files: int, changed: int) -> Path:
    r = out / name
    start(r, {f"src/d{i // 200}/m{i}.{ext}": text(i, 7) for i in range(files)})
    put(r, {f"src/d{i // 200}/m{i}.{ext}": text(i, 1000 + i) for i in range(changed)})
    return r


STEPS = [
    {"label": "ready", "wait": "document.body.dataset.ready === '1' && __cr.state().listing > 0", "timeout": 30000},
    {"label": "trusted", "eval": "const r = await (await fetch('/api/SetTrust', { method: 'POST', body: '[true]' })).json(); if (r.error) throw new Error(r.error); await new Promise((r) => setTimeout(r, 1000)); "
     "window.__m = { t0: performance.now(), scan: 0, split: 0, gap: 0 }; let last = __m.t0; "
     "addEventListener('keydown', () => { __m.t0 = last = performance.now(); }, { once: true, capture: true }); "
     "const tick = () => { const n = performance.now(), c = __cr.changes(); __m.gap = Math.max(__m.gap, n - last); "
     "if (!__m.scan && c.state === 'ok') __m.scan = n - __m.t0; if (c.state === 'ok' && !c.counts.waiting) { __m.split = n - __m.t0; return; } last = performance.now(); setTimeout(tick, 0); }; tick(); return true"},
    {"key": "cmd+0"},
    {"label": "all split", "wait": "__m.split", "timeout": 60000},
    {"label": "settled", "sleep": 3000},
    {"label": "numbers", "eval": "const one = async () => { const t = performance.now(); const r = await (await fetch('/api/Changes', { method: 'POST', body: '[\"\"]' })).json(); return [performance.now() - t, r.value.files.length]; }; "
     "const again = []; for (let i = 0; i < 3; i++) again.push((await one())[0]); return { ...__m, again, files: (await one())[1], rows: __cr.changes().counts.unread }", "save": "m"},
    {"label": "time the first change", "eval": "window.__p = 0; let last = performance.now(); const tick = () => { const n = performance.now(); __p = Math.max(__p, n - last); last = n; setTimeout(tick, 0); }; tick(); return true"},
    {"key": "cmd+Enter"},
    {"label": "drawn", "wait": "document.querySelector('.change .line')", "timeout": 30000},
    {"label": "coloured", "sleep": 2000},
    {"label": "its longest stall", "eval": "return __p", "save": "pane"},
]


def run(name: str, repo: Path, steps=STEPS) -> dict:
    d = out / f"data-{name}"
    d.mkdir()
    none = {"command": "/nonexistent/server"}
    (d / "settings.json").write_text(json.dumps({"version": 1, "languageServers": {lang: none for lang in ("rust", "python", "go", "typescript", "svelte")}}))
    (out / "steps.json").write_text(json.dumps(steps))
    log = out / f"{name}.log"
    with open(log, "w") as w:
        p = subprocess.Popen([out / "harness", "-confirm", "yes", "-dist", root / "frontend/dist", "-data", d, repo], stdout=w, stderr=w)
        try:
            url = ""
            while not url and p.poll() is None:
                url = next((x[10:].strip() for x in log.read_text().splitlines() if x.startswith("listening ")), "")
                time.sleep(0.05)
            r = subprocess.run([out / "drive", url + "?harness=1", out / "steps.json", "-size", "1280x800", "-out", out], capture_output=True, text=True)
        finally:
            p.kill()
            p.wait()
    (out / f"{name}.result.json").write_text(r.stdout)
    res = json.loads(r.stdout)
    if not res["ok"]:
        sys.exit(f"{name}: {res['error']}")
    return {**res["saved"]["m"], "pane": res["saved"].get("pane")}


def main():
    print("| 폴더 | 바뀐 파일 | 행 | 목록이 보임 | 모두 나눔 | 가장 긴 멈춤 | 첫 변경을 여는 멈춤 | 다시 훑기(3번) |")
    print("|---|---|---|---|---|---|---|---|")
    for name, repo in (
        ("rust", lambda: folder("rust", "rs", rust, 300, 300)),
        ("python", lambda: folder("python", "py", python, 300, 300)),
        ("large", lambda: folder("large", "rs", lambda i, x: rust(i, x, 64), 20000, 100)),
        # just under what is split, far over it, and a built file of one line
        ("490KB", lambda: one("490KB", "a.rs", lambda x: rust(1, x, 5850))),
        ("3MB", lambda: one("3MB", "a.rs", lambda x: rust(1, x, 34500))),
        ("one-line", lambda: one("one-line", "dist/app.js", line)),
    ):
        m = run(name, repo())
        print(f"| {name} | {m['files']} | {m['rows']} | {m['scan']:.0f} ms | {m['split']:.0f} ms | {m['gap']:.0f} ms | {m['pane']:.0f} ms | {', '.join(f'{x:.0f}' for x in m['again'])} ms |", flush=True)


if __name__ == "__main__":
    main()

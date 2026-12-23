"""What tools/e2e/changes.py, commits.py and shell.py share: steps for tools/webdrive, and
a run of them on the real core with a data folder of its own."""
import json
import os
import subprocess
import sys
import time
from pathlib import Path

out = Path(sys.argv[1])
here = Path(__file__).resolve().parent
root = here.parents[1]
bad: list[str] = []


def check(ok, what):
    if not ok:
        bad.append(what)
        print("FAIL:", what, flush=True)


HELPERS = r"""
window.__t = {
  sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  ok: (c, m) => { if (!c) throw new Error(m + ' ' + JSON.stringify(__cr.changes())); },
  api: (m, ...a) => fetch('/api/' + m, { method: 'POST', body: JSON.stringify(a) }).then((r) => r.json()),
  c: () => __cr.changes(),
  still: () => { const c = __t.c(); return c.open && c.state === 'ok' && !c.scanning && !c.counts.checking && !c.items.some((i) => i.startsWith('file ') && i.endsWith(' wait')); },
  rows: () => __t.c().items.filter((i) => !i.startsWith('file ')),
  row: (state, name) => __t.c().items.some((i) => i.startsWith(state + ' ') && i.endsWith(name)),
  at: (name) => (__t.c().pane?.key ?? '').includes(name),
  text: (id) => document.querySelector(`[data-testid=${id}]`)?.textContent.trim() ?? null,
  starts: async () => (await __t.api('HistoryStats')).value.starts,
};
return true
"""


class Steps(list):
    def ev(self, label, js, save=None):
        self.append({"label": label, "eval": js, **({"save": save} if save else {})})

    def wait(self, label, expr, timeout=8000, save=None):
        self.append({"label": label, "wait": expr, "timeout": timeout, **({"save": save} if save else {})})

    def key(self, label, key, until=None, most=60):
        """One press, or presses until something holds; with most=1 one press, then a wait for it."""
        self.append({"label": label, "key": key, **({"until": until, "max": most} if until and most > 1 else {})})
        if until and most == 1:
            self.wait(label, until)

    def agent(self, go):
        self.append({"label": f"the agent's {go} go", "sh": f"python3 '{here}/changes_fixture.py' {go} '{out}/repo'"})

    def snap(self, name):
        self.append({"sleep": 250})
        self.append({"snapshot": name})


def begin() -> Steps:
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1' && __cr.state().listing > 0", 20000)
    s.ev("helpers", HELPERS)
    return s


def run(name: str, steps: Steps, repo: Path | None, data: str, wails=False, size="1280x800", settings: dict | None = None, drive=(), whole=False):
    """Start the app's core, drive the screen, and kill the core as a crash would.
    Without a repo no folder is named to the app. whole: give all of the result, not only what was saved."""
    d = out / data
    d.mkdir(exist_ok=True)
    f = d / "settings.json"
    if not f.exists():
        # no language server: this is about git and the parser in the screen
        none = {"command": "/nonexistent/server"}
        f.write_text(json.dumps({"version": 1, "languageServers": {lang: none for lang in ("rust", "python", "go", "typescript", "svelte")}, **(settings or {})}))
    (out / f"{name}.json").write_text(json.dumps(steps, ensure_ascii=False, indent=1))
    log = out / f"{name}.log"
    with open(log, "w") as w:  # there before the first look at it
        p = subprocess.Popen([out / "harness", "-confirm", "yes", "-dist", os.environ.get("SCREEN_DIST") or root / "frontend/dist", "-data", d, *(["-wails", os.environ["CHANGES_WAILS"]] if wails else []), *([repo] if repo else [])], stdout=w, stderr=w)
        try:
            url = ""
            for _ in range(200):
                url = next((x[10:].strip() for x in log.read_text().splitlines() if x.startswith("listening ")), "")
                if url:
                    break
                time.sleep(0.05)
            r = subprocess.run([out / "drive", url + ("" if wails else "?harness=1"), out / f"{name}.json", "-scheme", "wails" if wails else "http", "-scale", "2", "-size", size, "-out", out, *drive],
                               capture_output=True, text=True)
        finally:
            p.kill()
            p.wait()
    (out / f"{name}.result.json").write_text(r.stdout)
    res = json.loads(r.stdout) if r.stdout else {"ok": False, "error": r.stderr, "saved": {}}
    check(res["ok"], f"{name}: {res.get('error')}")
    return res if whole else res["saved"]


CHECK_TEXT = """
__t.ok(window.__pwned === undefined, 'a script ran');
__t.ok(!document.querySelector('.app img, .app script, .app .change .text b, .app .commit .subject img'), 'markup became an element');
"""

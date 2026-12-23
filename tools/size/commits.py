"""Run by tools/size/commits.sh <out>: time a commit, then marks and what they keep."""
import hashlib
import json
import os
import statistics
import subprocess
import time
import urllib.request

from changes import STEPS, folder, out, root, run, rust
from changes_fixture import git, put, start  # tools/e2e

# ---- a commit, on the screen ----
repo = folder("commits", "rs", lambda i, x: rust(i, x, 64), 20000, 300)
git(repo, "commit", "-qam", "Three hundred files")

ready, begin, _, split, settled, *_ = STEPS
steps = [
    ready,
    {"label": "the inbox", "eval": "await fetch('/api/SetTrust', { method: 'POST', body: '[true]' }); await new Promise((r) => setTimeout(r, 1000)); return true"},
    {"key": "cmd+0"},
    {"label": "nothing is open", "wait": "__cr.changes().state === 'ok' && !__cr.changes().scanning", "timeout": 60000},
    {"key": "shift+cmd+0"},
    {"label": "listed", "wait": "document.querySelectorAll('.commit').length === 2"},
    # the same clock as for the work tree; it runs from the key, once the state is that of the commit
    {**begin, "eval": begin["eval"].replace("c.state === 'ok'", "c.range && c.state === 'ok'")},
    {"key": "alt+Enter"},
    split,
    settled,
    {"label": "numbers", "save": "m", "eval": """
const api = async (m, ...a) => (await (await fetch('/api/' + m, { method: 'POST', body: JSON.stringify(a) })).json()).value;
const [, first] = __cr.changes().range, again = [];
let n = 0;
for (let i = 0; i < 3; i++) { const t = performance.now(); n = (await api('CommitChanges', [first])).files.length; again.push(performance.now() - t); }
return { ...__m, again, files: n, rows: __cr.changes().counts.unread }"""},
]
m = run("commits", repo, steps)
print("| 바뀐 파일 | 행 | 목록이 보임 | 모두 나눔 | 가장 긴 멈춤 | 다시 훑기(3번) |\n|---|---|---|---|---|---|")
print(f"| {m['files']} | {m['rows']} | {m['scan']:.0f} ms | {m['split']:.0f} ms | {m['gap']:.0f} ms | {', '.join(f'{x:.0f}' for x in m['again'])} ms |", flush=True)

# ---- marks, by the calls the screen makes ----
N = 60
marks = out / "marks"
body = lambda i, k: "".join(f"// line {j} of {i}, {k}\n" for j in range(4000))  # about 90 KB
names = [f"d{i}/{leaf}" for i in range(N) for leaf in ("a.rs", ".env")]
start(marks, {n: body(n, 1) for n in names})
put(marks, {n: body(n, 2) for n in names})
data = out / "data-marks"
data.mkdir()
log = out / "marks.log"
with open(log, "w") as w:
    p = subprocess.Popen([out / "harness", "-confirm", "yes", "-dist", root / "frontend/dist", "-data", data, marks], stdout=w, stderr=w)
try:
    url = ""
    while not url and p.poll() is None:
        url = next((x[10:].strip() for x in log.read_text().splitlines() if x.startswith("listening ")), "")
        time.sleep(0.05)

    def api(method, *args):
        req = urllib.request.Request(f"{url.rstrip('/')}/api/{method}", json.dumps(args).encode(), {"Content-Type": "application/json"})
        r = json.loads(urllib.request.urlopen(req).read())
        assert not r.get("error"), (method, r)
        return r.get("value")

    api("OpenRepo", str(marks))
    api("SetTrust", True)
    set_id = api("Changes", "")["id"]
    tokens = {n: api("ChangeText", set_id, n)["token"] for n in names}
    turn = 0

    def mark(leaf):
        """A new mark for every file of this name, each timed."""
        global turn
        turn += 1
        times = []
        for n in names:
            if n.endswith(leaf):
                t = time.perf_counter()
                assert api("SetRead", set_id, n, tokens[n], {"": [f"{turn:064x}"]}, False) == "saved"
                times.append((time.perf_counter() - t) * 1000)
        return times

    print("\n| 표시 60번 | 가운데값 | 가장 긴 것 | 남은 사본 |\n|---|---|---|---|")

    def say(what, times):
        print(f"| {what} | {statistics.median(times):.1f} ms | {max(times):.1f} ms | {api('KeptTexts')['here'] / 2**20:.1f} MB |", flush=True)

    say("비밀 이름이라 사본을 남기지 않음", mark(".env"))
    say("90 KB 글의 사본을 남김", mark("a.rs"))
    texts = next((data / "read").glob("*.texts"))

    def fill(size, n, tag, ago):
        for i in range(n):
            b = (f"{tag} {i} ".encode() + b"x" * size)[:size]
            f = texts / hashlib.sha256(b).hexdigest()
            f.write_bytes(b)
            os.utime(f, (time.time() - ago - i, time.time() - ago - i))

    fill(5000, 13500, "small", 0)  # none is over ten minutes old for the first 600: those beyond are spare
    say("5 KB 사본 13,500개 가운데 13,000개쯤을 버림", mark("a.rs"))
    fill(4 << 20, 16, "large", 60)
    say("4 MB 사본 16개로 64 MB 한도를 넘김", mark("a.rs"))
    for f in list(texts.iterdir()):
        os.utime(f)  # all young, so that only the limit takes them
    for i in range(13000):
        b = f"young {i} ".encode() + b"y" * 5000
        (texts / hashlib.sha256(b).hexdigest()).write_bytes(b)
    say("새 5 KB 사본 13,000개로 한도를 넘긴 채", mark("a.rs"))
    kept = api("KeptTexts")["here"]
    assert kept <= 64 << 20, kept
    t = time.perf_counter()
    api("ClearTexts", False)
    print(f"\n지우기: {(time.perf_counter() - t) * 1000:.0f} ms, 남은 것 {api('KeptTexts')['here']} B")
finally:
    p.kill()
    p.wait()

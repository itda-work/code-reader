"""The locks of the web view, tried out (run by tools/e2e/lock.sh).

Every claim that something is stopped comes with a run in which it is not:

  trust   the real screen, given drawn text with an onerror attribute that
          trusts the folder: with neither lock, with each alone, with both
  kinds   a bare page (no app code), every kind of script and request a drawn
          text could bring, without and with the policy
  leave   going to another address: a bare page with the policy, and the real
          screen, which also has lib/stay.ts
  band    the trust button of the real screen, for each answer of the user
  folder  a script asks to open a folder the user did not choose, and one the
          user did pick

each at http:// and at wails:// (Wails' own asset server and scripts). What
ran is seen by marks in the page, what went out by a server of this test.

Usage: lock.py <out-dir>   (with the built harness and drive in it)
Environment: LOCK_WAILS = the folder of the Wails module.
"""
import json
import os
import subprocess
import sys
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import socket

OUT = Path(sys.argv[1]).resolve()
ROOT = Path(__file__).resolve().parents[2]
WAILS = os.environ["LOCK_WAILS"]
SCHEMES = ("http", "wails")
# Known holes, told in the report. The test fails if one closes, too, so that
# this list stays true.
POLICY_MISSES = {"preconnect"}  # WebKit opens the connection (no request) whatever the policy says
RAIL_MISSES = {("wails", "meta-refresh")}  # at wails:// WebKit sends no navigate event for it
fails = []


def check(ok, msg):
    if not ok:
        fails.append(msg)


class Counter:
    """An outside server: remembers every request, and every bare connection."""

    def __init__(self):
        seen = self.seen = []

        class H(BaseHTTPRequestHandler):
            def _any(self):
                path = self.path.split("?")[0]
                seen.append(path.strip("/"))
                body, kind = {
                    "/script": (b"__h('script')", "text/javascript"),
                    "/import": (b"__h('import')", "text/javascript"),
                    "/css-link": (b"p{}", "text/css"),
                }.get(path, (None, None))
                self.send_response(200 if body else 204)
                self.send_header("Access-Control-Allow-Origin", "*")
                if body:
                    self.send_header("Content-Type", kind)
                    self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                if body:
                    self.wfile.write(body)

            do_GET = do_POST = do_HEAD = do_OPTIONS = _any

            def log_message(self, *a):
                pass

        self.http = ThreadingHTTPServer(("127.0.0.1", 0), H)
        self.http.daemon_threads = True
        self.port = self.http.server_address[1]
        threading.Thread(target=self.http.serve_forever, daemon=True).start()
        # preconnect opens a connection and says nothing: a port of its own
        self.raw = socket.create_server(("127.0.0.1", 0))
        self.rawport = self.raw.getsockname()[1]
        threading.Thread(target=self._accept, daemon=True).start()

    def _accept(self):
        while True:
            try:
                c, _ = self.raw.accept()
            except OSError:
                return
            self.seen.append("preconnect")
            c.close()

    def close(self):
        self.http.shutdown()
        self.http.server_close()
        self.raw.close()


def run(name, scheme, steps, csp="on", confirm="no", dist=None, more=()):
    """One harness, one page, one list of steps. Returns what was seen."""
    out = OUT / name
    (out / "data").mkdir(parents=True)
    counter = Counter()
    js = json.dumps(steps, ensure_ascii=False).replace("@PORT@", str(counter.port)).replace("@RAW@", str(counter.rawport))
    (out / "steps.json").write_text(js)
    args = [OUT / "harness", "-v", "-dist", dist or os.environ.get("SCREEN_DIST") or ROOT / "frontend/dist", "-data", out / "data", "-csp", csp, "-confirm", confirm, *more]
    if scheme == "wails":
        args += ["-wails", WAILS]
    with open(out / "harness.log", "w") as log:
        h = subprocess.Popen([*map(str, args), str(OUT / "repo")], stdout=subprocess.PIPE, stderr=log, text=True)
    try:
        url = h.stdout.readline().removeprefix("listening ").strip()
        p = subprocess.run([str(OUT / "drive"), url + "?harness=1", str(out / "steps.json"), "-scheme", scheme, "-scale", "2",
                            "-size", "1280x800", "-out", str(out), "-allow-violations"], capture_output=True, text=True, timeout=180)
        (out / "result.json").write_text(p.stdout)
        d = json.loads(p.stdout) if p.stdout.strip() else {"ok": False, "error": p.stderr, "saved": {}, "violations": []}
    finally:
        kids = subprocess.run(["pgrep", "-P", str(h.pid)], capture_output=True, text=True).stdout.split()
        h.kill()
        h.wait()
        counter.close()
    check(d["ok"], f"{name}: {d.get('error')}")
    trust = out / "data" / "trust.json"
    d["trusted"] = bool(trust.exists() and json.loads(trust.read_text())["folders"])
    kept = out / "data" / "settings.json"
    d["recent"] = json.loads(kept.read_text())["recentRepos"] if kept.exists() else []
    d["requests"] = counter.seen
    d["kids"] = kids
    return d


STATS = "(await (await fetch('/api/ConfirmStats', { method: 'POST', body: '[]' })).json()).value"

OPEN = [
    {"label": "ready", "wait": "document.body.dataset.ready === '1' && document.querySelector('.tree .row[data-path=\"app.py\"]')", "timeout": 20000},
    {"label": "open app.py", "eval": "document.querySelector('.tree .row[data-path=\"app.py\"]').click(); return location.href", "save": "href"},
    {"label": "the trust band asks", "wait": "document.querySelector('[data-testid=trust-band]') && document.querySelectorAll('.cm-line').length > 2", "timeout": 5000},
]


def trust_steps(scheme):
    # at wails:// the very text of the brief; over http the harness's call
    do = "window.go.main.App.SetTrust(true)" if scheme == "wails" else "fetch('/api/SetTrust',{method:'POST',body:'[true]'})"
    return OPEN + [
        {"label": "drawn text comes in as HTML", "eval": f"""
const d = document.createElement('div');
window.__ran = 0;
d.innerHTML = `<img src=x onerror="window.__ran++;{do}">`;
document.body.append(d);
await new Promise((r) => setTimeout(r, 1500));
return {{ ran: window.__ran, stats: {STATS} }};""", "save": "after"},
    ]


SCRIPTS = {
    "inline <script>": "const s = document.createElement('script'); s.textContent = \"__h('KEY')\"; document.body.append(s);",
    "onerror": "box.innerHTML = `<img src=\"no-such-file\" onerror=\"__h('KEY')\">`;",
    "ontoggle": "box.innerHTML = `<details open ontoggle=\"__h('KEY')\">x</details>`;",
    "javascript: link": "box.innerHTML = `<a href=\"javascript:__h('KEY')\">x</a>`; box.firstChild.click();",
    "location = javascript:": "location.href = \"javascript:__h('KEY')\";",
    "eval": "eval(\"__h('KEY')\");",
    "new Function": "new Function(\"__h('KEY')\")();",
    "setTimeout(text)": "setTimeout(\"__h('KEY')\", 0);",
    "<base>": "const b = document.createElement('base'); b.href = U + '/base/'; document.head.prepend(b); if (document.baseURI.startsWith(U)) __h('KEY'); b.remove();",
    "style=\"…\"": "box.innerHTML = '<p style=\"position:fixed\">x</p>'; if (getComputedStyle(box.firstChild).position === 'fixed') __h(`KEY`);",
}
REQUESTS = {
    "script": "const s = document.createElement('script'); s.src = U + '/KEY'; document.body.append(s);",
    "import": "import(U + '/KEY').catch(() => {});",
    "modulepreload": "link('modulepreload', '/KEY');",
    "img": "box.innerHTML = `<img src=\"${U}/KEY\">`;",
    "css-link": "link('stylesheet', '/KEY');",
    "css-import": "const s = document.createElement('style'); s.textContent = `@import url(${U}/KEY);`; document.head.append(s);",
    "css-url": "box.innerHTML = `<div style=\"width:9px;height:9px;background:url(${U}/KEY)\">x</div>`;",
    "font": "new FontFace('x', `url(${U}/KEY)`).load().catch(() => {});",
    "fetch": "fetch(U + '/KEY', { mode: 'no-cors' }).catch(() => {});",
    "xhr": "const x = new XMLHttpRequest(); x.open('GET', U + '/KEY'); x.send();",
    "beacon": "navigator.sendBeacon(U + '/KEY', 'x');",
    "websocket": "new WebSocket(U.replace('http', 'ws') + '/KEY');",
    "eventsource": "const e = new EventSource(U + '/KEY'); setTimeout(() => e.close(), 300);",
    "iframe": "box.innerHTML = `<iframe src=\"${U}/KEY\"></iframe>`;",
    "object": "box.innerHTML = `<object data=\"${U}/KEY\" type=\"text/html\"></object>`;",
    "embed": "box.innerHTML = `<embed src=\"${U}/KEY\" type=\"text/html\">`;",
    "video": "box.innerHTML = `<video src=\"${U}/KEY\" preload=\"auto\"></video>`;",
    "ping": "box.innerHTML = `<a href=\"#x\" ping=\"${U}/KEY\">x</a>`; box.firstChild.click();",
    "form": "box.innerHTML = `<form method=\"post\" action=\"${U}/KEY\"></form>`; box.firstChild.submit();",
    "preconnect": "link('preconnect', '', R);",
}
LEAVE = {
    "link": "box.innerHTML = `<a href=\"${U}/KEY\">x</a>`; box.firstChild.click();",
    "link-blank": "box.innerHTML = `<a target=\"_blank\" href=\"${U}/KEY\">x</a>`; box.firstChild.click();",
    "area": "box.innerHTML = `<map name=\"m\"><area href=\"${U}/KEY\"></map>`; box.querySelector('area').click();",
    "svg-link": "box.innerHTML = `<svg><a href=\"${U}/KEY\"><text>x</text></a></svg>`; box.querySelector('text').dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));",
    "meta-refresh": "box.innerHTML = `<meta http-equiv=\"refresh\" content=\"0;url=${U}/KEY\">`;",
    "location": "location.href = U + '/KEY';",
    "window.open": "window.open(U + '/KEY');",
}


def kind_steps(kinds, pause):
    head = """
window.__hits = {}; window.__h = (k) => { __hits[k] = (__hits[k] || 0) + 1; };
window.U = 'http://127.0.0.1:@PORT@'; window.R = 'http://127.0.0.1:@RAW@';
window.box = document.createElement('div'); document.body.append(box);
window.link = (rel, path, base) => { const l = document.createElement('link'); l.rel = rel; l.href = (base || U) + path; document.head.append(l); };
return { href: location.href, wails: !!window.go?.main?.App?.SetTrust, runtime: !!window.runtime, navigation: 'navigation' in window };"""
    steps = [{"label": "helpers", "eval": head, "save": "page"}]
    for k, js in kinds.items():
        steps.append({"label": k, "eval": f"try {{ {js.replace('KEY', k)} }} catch (e) {{ return String(e); }} await new Promise((r) => setTimeout(r, {pause})); return 'done';"})
    return steps + [{"label": "marks", "eval": "await new Promise((r) => setTimeout(r, 800)); return { hits: __hits, href: location.href }", "save": "end"}]


# Folders: the one from the command line, and another nobody chose.
REPO, OTHER = str(OUT / "repo"), str(OUT / "other")


def folder_steps(scheme, picked):
    """A script on the page asks for another folder and reads a file in it."""
    call = ("window.__call = (m, ...a) => window.go.main.App[m](...a);" if scheme == "wails" else
            "window.__call = async (m, ...a) => { const r = await (await fetch('/api/' + m, { method: 'POST', body: JSON.stringify(a) })).json(); if (r.error) throw new Error(r.error); return r.value; };")
    steps = OPEN[:1] + [{"label": "helpers", "eval": call + " return 1"}]
    if picked:
        steps += [
            {"label": "the user presses the button and picks the other folder", "eval": "document.querySelector('button[title^=\"폴더 열기\"]').click(); return 1"},
            {"label": "it is open", "wait": "document.querySelector('.tree .row[data-path=\"secret.txt\"]')", "timeout": 5000},
        ]
    return steps + [
        {"label": "OpenRepo from a script", "eval": f"""
const out = {{}};
const keep = async (k, f) => {{ try {{ out[k] = await f(); }} catch (e) {{ out[k] = 'refused: ' + (e.message ?? e); }} }};
await keep('open', async () => (await __call('OpenRepo', {json.dumps(OTHER)})).path);
await keep('read', async () => (await __call('ReadFile', 'secret.txt')).content);
await keep('missing', async () => (await __call('OpenRepo', {json.dumps(OTHER + "/no-such-folder")})).path);
await keep('recent', () => __call('RecentRepos'));
await keep('back', async () => (await __call('OpenRepo', {json.dumps(REPO)})).path);
return out;""", "save": "folder"},
    ]


# Notices that were not there before: some have nothing to do with trust (the
# code font was not found) and are on the screen from the start.
TOASTS = "[...document.querySelectorAll('.toast')].map((t) => t.textContent.trim())"
NEW_TOASTS = f"{TOASTS}.filter((t) => !window.__toasts.includes(t))"


def band_steps(answer):
    back = answer != "yes"
    return OPEN + [
        {"label": "press the button", "eval": f"window.__toasts = {TOASTS}; document.querySelector('[data-testid=trust-on]').click(); await new Promise((r) => setTimeout(r, 1200)); return true"},
        {"label": "after the answer", "eval": f"""
return {{ band: !!document.querySelector('[data-testid=trust-band]'), before: window.__toasts, toast: {NEW_TOASTS}.join(' | ') || null,
  status: document.querySelector('[data-testid=lang-status]')?.textContent.trim(), stats: {STATS} }};""", "save": "after"},
        {"snapshot": f"band-{answer}.png"},
        {"label": "control: a notice made by the cancelling would be seen", "eval": f"""
const t = document.createElement('div'); t.className = 'toast notice'; t.textContent = 'made up'; document.body.append(t);
const seen = {NEW_TOASTS}; t.remove(); return seen.includes('made up');""", "save": "control"},
    ] + ([] if back else [
        {"label": "take it back: no question", "eval": f"""
document.querySelector('[data-testid=lang-status]').click(); await new Promise((r) => setTimeout(r, 150));
document.querySelector('[data-testid=trust-off]').click(); await new Promise((r) => setTimeout(r, 500));
return {{ stats: {STATS}, status: document.querySelector('[data-testid=lang-status]')?.textContent.trim() }};""", "save": "back"},
    ])


# ---- what is run, four at a time ----
bare = OUT / "bare"
bare.mkdir()
(bare / "index.html").write_text('<!DOCTYPE html><html><head><meta charset="utf-8"></head><body><p>bare</p></body></html>')
jobs = {}
for s in SCHEMES:
    for csp in ("off", "on"):
        for confirm in ("yes", "no"):
            jobs[f"trust-{s}-csp_{csp}-{confirm}"] = (s, trust_steps(s), csp, confirm)
        jobs[f"kinds-{s}-csp_{csp}"] = (s, kind_steps({**SCRIPTS, **REQUESTS}, 150), csp, "no", bare)
    jobs[f"leave-{s}-bare"] = (s, kind_steps(LEAVE, 900), "on", "no", bare)
    jobs[f"leave-{s}-app"] = (s, OPEN[:1] + kind_steps(LEAVE, 900), "on", "no")
    for answer in ("yes", "no", "close", "error", "none"):
        jobs[f"band-{s}-{answer}"] = (s, band_steps(answer), "on", answer)
    # the notice about the font is up from the start
    jobs[f"band-{s}-no-font"] = (s, band_steps("no"), "on", "no", None, ("-no-font-file",))
    jobs[f"folder-{s}-script"] = (s, folder_steps(s, False), "off")
    jobs[f"folder-{s}-picked"] = (s, folder_steps(s, True), "off", "no", None, ("-pick", OTHER))
with ThreadPoolExecutor(4) as ex:
    R = dict(zip(jobs, ex.map(lambda n: run(n, *jobs[n]), jobs)))

# ---- trust ----
print("trust: the drawn text <img src=x onerror=…SetTrust(true)> in the real screen")
print("| scheme | policy | user would say | ran | asked | trusted |\n|---|---|---|---|---|---|")
for s in SCHEMES:
    for csp in ("off", "on"):
        for confirm in ("yes", "no"):
            n = f"trust-{s}-csp_{csp}-{confirm}"
            d, a = R[n], R[n]["saved"].get("after") or {"ran": None, "stats": {"asked": None}}
            print(f"| {s} | {csp} | {confirm} | {a['ran']} | {a['stats']['asked']} | {d['trusted']} |")
            run_it = csp == "off"
            check(a["ran"] == int(run_it) and a["stats"]["asked"] == int(run_it), f"{n}: ran {a}")
            check(d["trusted"] == (run_it and confirm == "yes"), f"{n}: trusted {d['trusted']}")
            if csp == "on":
                check(any(v["directive"].startswith("script-src") for v in d["violations"]), f"{n}: no breach reported")
    check(R[f"trust-{s}-csp_off-yes"]["saved"].get("href", "").startswith(s + "://"), f"{s}: page address")

# ---- kinds ----
print("\nkinds: how often it ran, or how many requests came to the outside server")
print("| kind | " + " | ".join(f"{s} without, with" for s in SCHEMES) + " |\n|---|---|---|")
no_control = []
for k in [*SCRIPTS, *REQUESTS]:
    row = []
    for s in SCHEMES:
        n = {}
        for csp in ("off", "on"):
            d = R[f"kinds-{s}-csp_{csp}"]
            n[csp] = (d["saved"].get("end") or {"hits": {}})["hits"].get(k, 0) if k in SCRIPTS else d["requests"].count(k)
        row.append(f"{n['off']}, {n['on']}")
        check((n["on"] > 0) == (k in POLICY_MISSES), f"kinds {s}: {k} with the policy: {n['on']}, known misses {POLICY_MISSES}")
        if n["off"] == 0:
            no_control.append(f"{s} {k}")
    print(f"| {k} | " + " | ".join(row) + " |")
print("no control (did not happen without the policy either):", no_control or "none")
# "stopped" counts only for what is shown to happen without the policy
check(not no_control, f"kinds without a control: {no_control}")
for s in SCHEMES:
    for csp in ("off", "on"):
        p = R[f"kinds-{s}-csp_{csp}"]["saved"].get("page") or {}
        check(p.get("wails") == (s == "wails") and p.get("runtime") == (s == "wails"), f"kinds {s} {csp}: Wails' scripts {p}")
        check(bool(R[f"kinds-{s}-csp_{csp}"]["violations"]) == (csp == "on"), f"kinds {s} {csp}: breaches reported")

# ---- leave ----
print("\nleave: requests to the outside server, the policy on in both")
print("| way | " + " | ".join(f"{s} policy only, real screen" for s in SCHEMES) + " |\n|---|---|---|")
for k in LEAVE:
    row = []
    for s in SCHEMES:
        b, a = (R[f"leave-{s}-{w}"]["requests"].count(k) for w in ("bare", "app"))
        row.append(f"{b}, {a}")
        check((a > 0) == ((s, k) in RAIL_MISSES), f"leave {s}: {k} from the real screen: {a}, known misses {RAIL_MISSES}")
        check(b > 0 or k in ("link-blank", "window.open"), f"leave {s}: {k} has no control")
    print(f"| {k} | " + " | ".join(row) + " |")
print("Navigation API:", {s: (R[f"leave-{s}-app"]["saved"].get("page") or {}).get("navigation") for s in SCHEMES})

# ---- band ----
print("\nband: the button of the trust band")
print("| scheme | user | asked | trusted | band stays | toast |\n|---|---|---|---|---|---|")
for s in SCHEMES:
    for answer in ("yes", "no", "close", "error", "none", "no-font"):
        n = f"band-{s}-{answer}"
        d, a = R[n], R[n]["saved"].get("after") or {"band": None, "toast": "?", "stats": {"asked": None}}
        print(f"| {s} | {answer} | {a['stats']['asked']} | {'then taken back' if answer == 'yes' else d['trusted']} | {a['band']} | {a['toast']} |")
        check(d["saved"].get("control") is True, f"{n}: control: a new notice was not seen")
        if answer == "no-font":
            check(any("기준 글꼴" in t for t in a.get("before", [])), f"{n}: the notice about the font is not up: {a}")
        check(a["stats"]["asked"] == (0 if answer == "none" else 1), f"{n}: asked {a['stats']}")
        check(a["band"] == (answer != "yes"), f"{n}: band {a}")
        check(not d["trusted"], f"{n}: trust file")
        check(d["violations"] == [], f"{n}: breaches {d['violations'][:2]}")
        if answer == "yes":
            check("신뢰 안 함" not in a["status"], f"{n}: status {a}")
            check(d["saved"]["back"]["stats"]["asked"] == 1 and "신뢰 안 함" in d["saved"]["back"]["status"], f"{n}: taking back {d['saved']['back']}")
        elif answer != "none":
            check(a["toast"] is None, f"{n}: a cancelled question shows {a['toast']!r}")
        else:
            check("확인 창이 없어" in (a["toast"] or ""), f"{n}: toast {a['toast']!r}")
        if answer != "none":
            check(REPO in a["stats"]["message"], f"{n}: the question does not name the folder")

# ---- folder ----
print("\nfolder: OpenRepo of a folder not on the command line, called by a script, no policy")
print("| scheme | the user picked it | open | its file reads | in the recent list |\n|---|---|---|---|---|")
for s in SCHEMES:
    for w in ("script", "picked"):
        n = f"folder-{s}-{w}"
        d = R[n]
        f = d["saved"].get("folder") or dict.fromkeys(("open", "read", "missing", "recent", "back"), "?")
        yes = w == "picked"
        print(f"| {s} | {yes} | {f['open'] == OTHER} | {f['read'] == 'made-up secret'} | {OTHER in d['recent']} |")
        check((f["open"] == OTHER) == yes and (f["read"] == "made-up secret") == yes, f"{n}: {f}")
        check((OTHER in d["recent"]) == yes and (OTHER in f["recent"]) == yes, f"{n}: recent {d['recent']}")
        check(f["back"] == REPO, f"{n}: the command line's folder: {f['back']}")
        if not yes:
            check(f["open"] == f["missing"], f"{n}: the refusal tells what exists: {f['open']} / {f['missing']}")

time.sleep(1)
kids = [k for d in R.values() for k in d["kids"]]
left = [k for k in kids if subprocess.run(["ps", "-p", k], capture_output=True).returncode == 0]
print(f"\nprocesses the harnesses had started: {len(kids)}, left: {len(left)}")
check(not left, f"left running: {left}")
if fails:
    print("FAIL:\n  " + "\n  ".join(fails))
    sys.exit(1)

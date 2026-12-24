"""The conversation panel on the built screen (run by tools/e2e/chat.sh).

The real screen and the real Go core, with tools/fakeclaude in the place of
Claude Code: no login, no network, the same answers every time. Every scenario
but the last runs at http:// and at wails://, at most four at once:

  talk      notice, keys, what goes along, the answer as it comes, places,
            stopping, the secret file, the menu, the width; the screen with the
            panel closed is the same as before it was ever opened, pixel by
            pixel (and as an older build's, if CHAT_BASE names its folder)
  resume    the app started again: go on with the last conversation, or not
  problems  every screen for when it does not work; the code stays readable
  draw      hostile and long answers: nothing is asked of any server, and an
            answer that comes in pieces looks like one that comes whole
  bound     the app's own way (Wails' asset server, its scripts and bindings,
            which the test's probe is not part of): ask, follow a place, stop

Usage: chat.py <out-dir>   (with the built harness, drive and claude in it)
Environment: CHAT_WAILS = the folder of the Wails module, CHAT_DIST = the
built screen (frontend/dist), CHAT_BASE = an older build to compare with.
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

OUT = Path(sys.argv[1]).resolve()
ROOT = Path(__file__).resolve().parents[2]
DIST = os.environ.get("CHAT_DIST") or os.environ.get("SCREEN_DIST") or str(ROOT / "frontend/dist")
BASE = os.environ.get("CHAT_BASE")
WAILS = os.environ["CHAT_WAILS"]
fails = []


def check(ok, msg):
    if not ok:
        fails.append(msg)


# ---- the opened folder (made up) ----
REPO = OUT / "repo"
RUST = "".join(f"/// Adds {i}.\npub fn add_{i}(x: u32) -> u32 {{\n    x + {i}\n}}\n\n" for i in range(1, 41))
FILES = {"src/lib.rs": RUST, "src/other.rs": "fn other() {\n    // 여기\n}\n", ".env": "SECRET_TOKEN=made-up\n", "한글/읽기.md": "# 읽기\n\n글\n"}


def make_repo():
    for name, text in FILES.items():
        p = REPO / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)
    git = ["env", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "git", "-C", str(REPO)]
    subprocess.run([*git, "init", "-q", "-b", "main"], check=True)
    subprocess.run([*git, "add", "-A"], check=True)
    subprocess.run([*git, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture"], check=True)


# ---- steps ----
HELPERS = r"""
window.__t = {
  sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  ok: (c, m) => { if (!c) throw new Error(m); },
  q: (id) => document.querySelector('[data-testid=' + id + ']'),
  text: (id) => __t.q(id)?.textContent.replace(/\s+/g, ' ').trim() ?? null,
  key: (o, el) => (el || document.activeElement || window).dispatchEvent(new KeyboardEvent('keydown', Object.assign({ bubbles: true, cancelable: true }, o))),
  mouse: (el, type, x, y, extra) => el.dispatchEvent(new MouseEvent(type, Object.assign({ bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y }, extra || {}))),
  write: (s) => { const i = __t.q('chat-input'); i.focus(); i.value = s; i.dispatchEvent(new Event('input', { bubbles: true })); },
  enter: (more) => __t.key(Object.assign({ key: 'Enter', code: 'Enter' }, more || {}), __t.q('chat-input')),
  until: async (f, m, ms) => { const end = performance.now() + (ms || 8000); for (;;) { const v = await f(); if (v) return v; if (performance.now() > end) throw new Error('not in time: ' + m); await __t.sleep(15); } },
  ask: async (s) => { __t.write(s); await __t.sleep(20); __t.enter(); await __t.until(() => __cr.chat().busy, 'busy after ' + s); },
  done: (ms) => __t.until(() => !__cr.chat().busy, 'the end of the answer', ms),
  last: () => { const t = __cr.chat().turns; return t[t.length - 1]; },
  chips: () => [...document.querySelectorAll('[data-testid=chat-chips] .chip')].map((e) => e.textContent.replace('×', '').trim()),
  toggle: () => __t.key({ key: 'ç', code: 'KeyC', ctrlKey: true, altKey: true }),
  sent: () => __cr.chat().turns.length,
};
"""


class Steps(list):
    def ev(self, label, js, save=None):
        self.append({"label": label, "eval": js, **({"save": save} if save else {})})

    def wait(self, label, expr, timeout=8000):
        self.append({"label": label, "wait": expr, "timeout": timeout})

    def snap(self, name):
        self.append({"snapshot": name})


def begin(open_file="src/lib.rs"):
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1' && __cr.state().listing > 0", 20000)
    s.ev("helpers", HELPERS + f"await __cr.open({json.dumps(open_file)}); await __t.sleep(300);")
    return s


# ---- a run ----
def start(name, scheme, answers=None, data=None, csp="on", **script):
    """A harness with its own fake Claude Code; returns (folder, url, process)."""
    d = OUT / f"{name}-{scheme}"
    (d / "bin").mkdir(parents=True, exist_ok=True)
    data = data or d / "data"
    data.mkdir(exist_ok=True)
    claude = d / "bin/claude"
    if not claude.exists():
        claude.symlink_to(OUT / "claude")
    write_script(d, answers=answers or [], **script)
    settings = data / "settings.json"
    st = json.loads(settings.read_text()) if settings.exists() else {"version": 1}
    st["chat"] = {"command": str(claude), "language": "한국어"}
    settings.write_text(json.dumps(st))
    dist = script.pop("dist", None) or DIST
    log = open(d / f"harness-{time.time_ns()}.log", "w+")
    args = [str(OUT / "harness"), "-dist", dist, "-data", str(data), "-csp", csp]
    if name == "bound":
        args += ["-wails", WAILS]
    p = subprocess.Popen([*args, str(REPO)], stdout=log, stderr=log)
    for _ in range(200):
        got = [l for l in Path(log.name).read_text().splitlines() if l.startswith("listening ")]
        if got:
            return d, got[0].split()[1], p
        time.sleep(0.05)
    raise RuntimeError(f"{name}: the harness did not start")


def write_script(d, **script):
    script.pop("dist", None)
    (d / "bin/fake.json").write_text(json.dumps(script, ensure_ascii=False))


def drive(d, url, scheme, steps, tag="", more=()):
    f = d / f"steps{tag}.json"
    f.write_text(json.dumps(steps, ensure_ascii=False, indent=1))
    page = url + ("" if d.name.startswith("bound") else "?harness=1")
    r = subprocess.run([str(OUT / "drive"), page, str(f), "-scale", "2", "-size", "1280x800", "-out", str(d), "-scheme", scheme, *more],
                       capture_output=True, text=True, timeout=240)
    (d / f"result{tag}.json").write_text(r.stdout or r.stderr)
    try:
        res = json.loads(r.stdout)
    except json.JSONDecodeError:
        res = {"ok": False, "error": r.stderr[-400:], "saved": {}}
    check(res["ok"], f"{d.name}{tag}: {res.get('error')}")
    return res.get("saved") or {}


def asked(d):
    f = d / "bin/asked.jsonl"
    rows = [json.loads(l) for l in f.read_text().splitlines()] if f.exists() else []
    return [r["message"]["content"] for r in rows if r["type"] == "user" and r["message"]["content"] != "/context"]


def starts(d):
    f = d / "bin/starts.jsonl"
    rows = [json.loads(l) for l in f.read_text().splitlines()] if f.exists() else []
    return [r["args"] for r in rows if r["args"] != ["--version"]]


def text(s):
    return {"text": s}


def tool(name, result="ok", denied=False, error=False, **inp):
    return {"tool": name, "input": inp, "result": result, "denied": denied, "error": error}


# ---- talk ----
TALK = [
    {"every": 25, "stream": 6, "steps": [
        text("먼저 파일을 읽겠습니다."),
        tool("Read", file_path="$REPO/src/lib.rs"), tool("Grep", pattern="fn other", path="$REPO/src"),
        tool("Read", file_path="$REPO/.env", result="File is in a directory that is denied by your permission settings.", denied=True),
        text("`add_3`은 **3을 더합니다**. src/lib.rs:12-14 에 있고, `src/other.rs:2`는 상관없습니다.\n\n"
             "- 없는 줄: src/other.rs:99\n- 없는 파일: src/none.rs:1\n- 밖: ../repo/src/lib.rs:1\n- 한글: 한글/읽기.md:1\n\n"
             "```rust\npub fn add_3(x: u32) -> u32 {\n    x + 3 // src/lib.rs:12\n}\n```\n\n| 이름 | 값 |\n|---|---|\n| add_3 | 3 |\n")]},
    {"every": 30, "stream": 2, "steps": [text("아주 천천히 오는 답입니다. " * 200)]},
    {"steps": [text("멈춘 뒤에도 이어집니다.")]},
]


def talk(scheme):
    d, url, p = start("talk", scheme, TALK)
    try:
        s = begin()
        s.ev("closed at first", "__t.ok(!__cr.chat().open, 'open'); __t.ok(!document.querySelector('.chat'), 'a panel is there'); document.activeElement?.blur();")
        s.ev("the minimap is drawn, and not again", "const none = document.createElement('canvas'); let was = '', since = 0; for (const end = performance.now() + 10000; performance.now() < end; await __t.sleep(50)) { const c = document.querySelector('.cm-minimap canvas'), is = c?.toDataURL() ?? ''; if (c) { none.width = c.width; none.height = c.height; } if (!c || is === none.toDataURL() || is !== was) { was = is; since = performance.now(); } else if (performance.now() - since > 400) return true; } throw new Error('it is not drawn');")
        s.snap("closed-before.png")
        s.ev("⌃⌥C opens it, the field has the focus, and it says where questions go", """
          __t.toggle(); await __t.sleep(200);
          __t.ok(__cr.chat().open && document.activeElement === __t.q('chat-input'), 'not open or not focused');
          return __t.text('chat-notice');""", "notice")
        s.wait("what would go along", "__t.chips().length === 2")
        s.ev("chips", "return __t.chips();", "chips")
        s.snap("first.png")
        s.ev("the notice goes and stays away", "__t.q('chat-notice').querySelector('button').click(); await __t.sleep(100); __t.ok(!__t.q('chat-notice'), 'still there');")
        s.ev("⌃⌥C closes it", "__t.toggle(); await __t.sleep(200); __t.ok(!document.querySelector('.chat'), 'still there'); document.activeElement?.blur(); await __t.sleep(50);")
        s.snap("closed-after.png")
        s.ev("⌥⏎ opens it with the selection", """
          __cr.selectRange('pub fn add_2', 'x + 2'); document.querySelector('.cm-content').focus();
          __t.key({ key: 'Enter', code: 'Enter', altKey: true });
          await __t.until(() => __t.chips().length === 3, 'the selection chip');
          return __t.chips();""", "chipsSel")
        s.ev("taken out one by one, and back with a new selection", """
          const out = [];
          __t.q('chip-visible').querySelector('button').click(); await __t.sleep(200); out.push(__t.chips());
          __t.q('chip-selection').querySelector('button').click(); await __t.sleep(200); out.push(__t.chips());
          __t.q('chip-file').querySelector('button').click(); await __t.sleep(200); out.push(__t.chips());
          document.querySelector('[data-testid=chat-chips] button').click(); await __t.sleep(200); out.push(__t.chips());
          __cr.selectRange('pub fn add_3', 'x + 3'); await __t.sleep(200); out.push(__t.chips());
          return out;""", "chipsOut")
        s.ev("⇧⏎ and ⏎ while a syllable is being made do not send", """
          __t.write('add_3은 뭘 하나요?');
          __t.enter({ shiftKey: true }); __t.enter({ isComposing: true }); __t.enter({ keyCode: 229, which: 229 });
          await __t.sleep(200);
          __t.ok(__t.sent() === 0, 'sent');""")
        s.ev("⏎ sends; the text grows while it comes", """
          __t.enter();
          await __t.until(() => __cr.chat().busy, 'busy');
          const seen = new Set();
          await __t.until(() => { const t = __t.last(); const i = t.items[t.items.length - 1]; if (i?.drawn) seen.add(i.drawn.length); return !__cr.chat().busy; }, 'the end', 20000);
          return { sizes: seen.size, draft: __cr.chat().draft, with: __t.text('chat-sent-with'), tools: document.querySelector('[data-testid=chat-tools] summary').textContent };""", "first")
        s.wait("places are checked", "document.querySelectorAll('.cite.ok').length === 3 && document.querySelectorAll('.cite.unknown').length === 3")
        s.ev("places and tools", """
          document.querySelector('[data-testid=chat-tools]').open = true; await __t.sleep(50);
          return { ok: [...document.querySelectorAll('.cite.ok')].map((e) => e.textContent), unknown: [...document.querySelectorAll('.cite.unknown')].map((e) => e.textContent),
            mark: getComputedStyle(document.querySelector('.cite.unknown'), '::after').content, inCode: document.querySelectorAll('.cm-doc-pre .cite').length,
            tools: [...document.querySelectorAll('.tool')].map((e) => e.textContent.replace(/\\s+/g, ' ').trim()), coloured: document.querySelectorAll('.cm-doc-pre span').length };""", "places")
        s.snap("answer.png")
        s.ev("an unknown place does nothing, a known one goes there and is in back/forward", """
          const at = () => ({ path: __cr.state().path, sel: __cr.lsp().selection, mark: document.querySelectorAll('.cm-target').length });
          const n = __cr.history().entries.length;
          for (const e of document.querySelectorAll('.cite.unknown')) e.click();
          await __t.sleep(300);
          __t.ok(__cr.history().entries.length === n && __cr.state().path === 'src/lib.rs', 'an unknown place went somewhere');
          const other = [...document.querySelectorAll('.cite.ok')].find((e) => e.textContent === 'src/other.rs:2');
          other.click(); await __t.until(() => __cr.state().path === 'src/other.rs', 'other.rs');
          await __t.sleep(200); const a = at();
          document.querySelector('.cite.ok').click(); await __t.until(() => __cr.state().path === 'src/lib.rs', 'lib.rs');
          await __t.sleep(200); const b = at();
          return { a, b };""", "jumps")
        s.snap("place.png")
        s.ev("back and forward", """
          __t.key({ key: '[', code: 'BracketLeft', metaKey: true }); await __t.until(() => __cr.state().path === 'src/other.rs', 'back');
          __t.key({ key: ']', code: 'BracketRight', metaKey: true }); await __t.until(() => __cr.state().path === 'src/lib.rs', 'forward');""")
        s.ev("closing keeps the answer coming; stopping", """
          await __t.ask('길게');
          await __t.until(() => (__t.last().items[0]?.text ?? '').length > 20, 'some text');
          __t.toggle(); await __t.sleep(300); const a = __t.last().items[0].text.length;
          await __t.sleep(400); const b = __t.last().items[0].text.length;
          __t.toggle(); await __t.sleep(200);
          __t.ok(b > a, 'nothing came while closed: ' + a + ' ' + b);
          __t.ok(document.querySelectorAll('.answer').length === 3, 'answers after opening again: ' + document.querySelectorAll('.answer').length);
          __t.q('chat-stop').click(); await __t.done(3000);
          return { stopped: __t.last().stopped, words: __t.text('chat-stopped'), problem: __t.last().problem };""", "stopped")
        s.snap("stopped.png")
        s.ev("the conversation goes on", "await __t.ask('이어서'); await __t.done(); return __t.last().items[0].text;", "after")
        s.ev("a secret file is not attached", """
          await __cr.open('.env'); __cr.selectRange('SECRET', 'made-up');
          await __t.until(() => __t.q('chat-secret'), 'the words');
          const words = __t.text('chat-secret');
          await __t.ask('이 파일은?'); await __t.done();
          return { words, with: __t.text('chat-sent-with') , last: [...document.querySelectorAll('[data-testid=chat-sent-with]')].pop().textContent.trim() };""", "secret")
        s.snap("secret.png")
        s.ev("the menu: the clicked line, or the selection the click is in", """
          await __cr.open('src/other.rs'); __cr.place('other');
          const menu = async (text) => {
            const c = __cr.coordsOf(text); const el = document.querySelector('.cm-content');
            __t.mouse(el, 'contextmenu', c.x, c.y, { button: 2 }); await __t.sleep(100);
            const it = [...document.querySelectorAll('[data-testid=context-menu] .item')].find((e) => e.textContent.includes('이 코드에 대해 묻기'));
            it.click(); await __t.sleep(250); return { keys: it.textContent, sel: __cr.lsp().selection, chips: __t.chips() };
          };
          __t.toggle(); await __t.sleep(100);
          const line = await menu('여기');
          __cr.selectRange('other() {', '여기'); await __t.sleep(100);
          const kept = await menu('여기');
          __t.ok(document.activeElement === __t.q('chat-input'), 'the field has no focus');
          return { line, kept };""", "menu")
        s.ev("the width", """
          const w = () => Math.round(document.querySelector('.chat').getBoundingClientRect().width);
          const e = __t.q('chat-edge'), r = e.getBoundingClientRect(), a = w();
          __t.mouse(e, 'mousedown', r.left + 3, 300); __t.mouse(window, 'mousemove', r.left - 57, 300); await __t.sleep(50); const b = w();
          __t.mouse(window, 'mouseup', r.left - 97, 300); await __t.sleep(200);
          return [a, b, w()];""", "width")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if not got:
        return
    n = d.name
    check(got["notice"] == "이 기기의 Claude Code를 실행합니다. 질문과, Claude Code가 읽은 파일의 내용이 Anthropic으로 갑니다. 확인", f"{n}: notice {got['notice']}")
    check(got["chips"][0] == "src/lib.rs" and got["chips"][1].startswith("보이는 1-"), f"{n}: chips {got['chips']}")
    check(got["chipsSel"][2].startswith("선택 7-8줄"), f"{n}: selection chip {got['chipsSel']}")
    o = got["chipsOut"]
    check([len(x) for x in o] == [2, 1, 0, 1, 2], f"{n}: taken out {o}")
    f = got["first"]
    check(f["sizes"] > 5 and f["draft"] == "" and f["tools"] == "읽음 1 · 찾음 1 · 거부 1", f"{n}: first {f}")
    check(f["with"].startswith("src/lib.rs · 선택 12-13줄"), f"{n}: sent with {f['with']}")
    pl = got["places"]
    check(pl["ok"] == ["src/lib.rs:12-14", "src/other.rs:2", "한글/읽기.md:1"] and pl["unknown"] == ["src/other.rs:99", "src/none.rs:1", "../repo/src/lib.rs:1"], f"{n}: places {pl}")
    check("확인 안 됨" in pl["mark"] and pl["inCode"] == 0 and pl["coloured"] > 3, f"{n}: marks {pl}")
    check(pl["tools"] == ["읽음 src/lib.rs", "글 찾기 fn other · src", "읽음 .env 거부됨"], f"{n}: tools {pl['tools']}")
    j = got["jumps"]
    check(j["a"]["path"] == "src/other.rs" and j["a"]["sel"] == "    // 여기" and j["a"]["mark"] > 0, f"{n}: jump {j['a']}")
    check(j["b"]["sel"] == "pub fn add_3(x: u32) -> u32 {\n    x + 3\n}" and j["b"]["mark"] >= 3, f"{n}: jump {j['b']}")
    check(got["stopped"] == {"stopped": True, "words": "멈췄습니다. 대화는 이어집니다.", "problem": None}, f"{n}: stopped {got['stopped']}")
    check(got["after"] == "멈춘 뒤에도 이어집니다.", f"{n}: after {got['after']}")
    check(got["secret"]["words"] == "비밀 파일이라 붙이지 않음: .env" == got["secret"]["last"], f"{n}: secret {got['secret']}")
    m = got["menu"]
    check("⌥⏎" in m["line"]["keys"] and m["line"]["sel"] == "    // 여기", f"{n}: menu on a line {m['line']}")
    check(m["kept"]["sel"] == "other() {\n    // 여기", f"{n}: menu in a selection {m['kept']}")
    w = got["width"]
    check(w[0] == 400 and w[1] == 460 and w[2] == 500, f"{n}: width {w}")
    kept = json.loads((d / "data/settings.json").read_text())["chatPanel"]
    check(kept == {"open": True, "width": 500, "noticed": True}, f"{n}: remembered {kept}")
    same_picture(d / "closed-before.png", d / "closed-after.png", f"{n}: closed again")
    q = asked(d)
    check(len(q) == 4 and len(starts(d)) == 1, f"{n}: {len(q)} questions in {len(starts(d))} starts")
    check("pub fn add_3(x: u32) -> u32 {\n    x + 3" in q[0] and "selected lines: 12-13" in q[0] and q[0].endswith("[질문]\nadd_3은 뭘 하나요?") and "lines on screen" not in q[0], f"{n}: question 1 {q[0]!r}")
    check(q[3] == "[질문]\n이 파일은?", f"{n}: the question about the secret file {q[3]!r}")
    check("made-up" not in "".join(q), f"{n}: the secret went out")


def same_picture(a, b, what):
    x, y = a.read_bytes(), b.read_bytes()
    check(x == y, f"{what}: the pictures differ ({a.name}, {b.name})")


# ---- the closed screen against an older build ----
def older(scheme):
    shots = []
    for tag, dist in (("new", DIST), ("old", BASE)):
        d, url, p = start(f"closed-{tag}", scheme, dist=dist)
        try:
            s = begin()
            s.ev("settled", "document.activeElement?.blur(); await __t.sleep(500);")
            s.snap("closed.png")
            s.ev("elsewhere", "__cr.scrollTo(60); __cr.selectRange('pub fn add_14', 'x + 14'); await __cr.open('한글/읽기.md'); await __t.sleep(500);")
            s.snap("closed2.png")
            drive(d, url, scheme, s)
        finally:
            p.kill()
        shots.append(d)
    for f in ("closed.png", "closed2.png"):
        same_picture(shots[0] / f, shots[1] / f, f"closed {scheme}: against the older build")
    # control: pictures of different screens differ
    check((shots[0] / "closed.png").read_bytes() != (shots[0] / "closed2.png").read_bytes(), "control: two different screens gave the same picture")


# ---- resume ----
def resume(scheme):
    d, url, p = start("resume", scheme, [{"steps": [text("첫 답")]}])
    try:
        s = begin()
        s.ev("a first conversation", "__t.toggle(); await __t.sleep(100); await __t.ask('하나'); await __t.done(); return __t.last().items[0].text;", "a")
        drive(d, url, scheme, s, "-1")
        p.kill()
        d, url, p = start("resume", scheme, [{"steps": [text("첫 답")]}, {"steps": [text("이은 답")]}, {"steps": [text("새 답")]}])
        s = begin()
        s.ev("open as it was left, and asks which", """
          __t.ok(__cr.chat().open, 'not open'); await __t.until(() => __t.q('chat-earlier'), 'the choice');
          __t.ok(!__t.q('chat-notice'), 'the notice came again');
          __t.write('둘'); __t.enter(); await __t.sleep(200); __t.ok(__t.sent() === 0, 'sent before choosing');
          return __t.text('chat-earlier');""", "choice")
        s.snap("choice.png")
        s.ev("go on", "__t.q('chat-resume').click(); await __t.until(() => __t.q('chat-resumed'), 'the words'); return __t.text('chat-resumed');", "words")
        s.snap("resumed.png")
        s.ev("ask", "__t.enter(); await __t.until(() => __cr.chat().busy, 'busy'); await __t.done(); return __t.last().items[0].text;", "b")
        s.ev("a new one", "__t.q('chat-new').click(); await __t.sleep(200); __t.ok(__t.sent() === 0, 'turns left'); await __t.ask('셋'); await __t.done(); return __t.last().items[0].text;", "c")
        got = drive(d, url, scheme, s, "-2")
    finally:
        p.kill()
    if not got:
        return
    check("이 폴더에서 나눈 대화가 있습니다" in got["choice"] and "다시 보이지 못하지만" in got["words"], f"{d.name}: words {got}")
    check((got["b"], got["c"]) == ("이은 답", "새 답"), f"{d.name}: answers {got}")
    st = starts(d)
    check(["--resume" in a for a in st] == [False, True, False], f"{d.name}: starts {['--resume' in a for a in st]}")
    check(st[1][:-2] == st[0], f"{d.name}: resumed with other options")


# ---- problems ----
PROBLEMS = {
    "notInstalled": None,
    "tooOld": {"version": "2.1.200"},
    "mismatch": {"init": {"tools": ["Glob", "Grep", "Read", "Bash"], "mcp_servers": [{"name": "made-up"}]}},
    "login": {"answers": [{"fail": "login"}]},
    "limit": {"answers": [{"fail": "limit"}]},
    "network": {"answers": [{"fail": "network", "every": 1200}]},
    "died": {"answers": [{"steps": [{"text": "여기까지 오고"}], "fail": "die"}]},
}


def problems(scheme):
    for code, script in PROBLEMS.items():
        d, url, p = start(f"problem-{code}", scheme, **(script or {}))
        try:
            if script is None:
                f = d / "data/settings.json"
                st = json.loads(f.read_text())
                st["chat"]["command"] = str(d / "nothing/claude")
                f.write_text(json.dumps(st))
            s = begin()
            s.ev("ask", "__t.toggle(); await __t.sleep(100); await __t.ask('이 코드는?');")
            if code == "network":
                s.wait("it says that it tries again", "(__t.text('chat-wait') || '').includes('다시 시도하는 중 (1/10)')")
            s.ev("the problem, and the question back in the field", """
              await __t.done(); await __t.until(() => __t.q('chat-problem'), 'the problem');
              return { code: __t.q('chat-problem').dataset.code, words: __t.text('chat-problem'), draft: __cr.chat().draft };""", "p")
            s.snap(f"{code}.png")
            s.ev("reading goes on", """
              await __cr.open('src/other.rs'); __cr.scrollTo(1); await __t.sleep(100);
              __t.key({ key: '[', code: 'BracketLeft', metaKey: true }); await __t.until(() => __cr.state().path === 'src/lib.rs', 'back');
              __cr.scrollTo(50); await __t.sleep(200); __t.ok(__cr.state().line >= 49, 'line ' + __cr.state().line);""")
            got = drive(d, url, scheme, s)
        finally:
            p.kill()
        if got:
            print(f"{scheme} {code}: {got['p']['words']}")
            check(got["p"]["code"] == code and got["p"]["draft"] == "이 코드는?", f"{d.name}: {got['p']}")
            if code in ("notInstalled", "tooOld", "mismatch"):
                check(asked(d) == [], f"{d.name}: the question went out")


# ---- draw ----
class Counter:
    """A server outside the app: remembers what is asked of it."""

    def __init__(self):
        seen = self.seen = []

        class H(BaseHTTPRequestHandler):
            def do_GET(self):
                seen.append(self.path)
                self.send_response(204)
                self.end_headers()

            def log_message(self, *a):
                pass

        class S(ThreadingHTTPServer):
            def get_request(self):
                r = super().get_request()
                seen.append("connection")
                return r

        self.server = S(("127.0.0.1", 0), H)
        self.server.daemon_threads = True
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()


def nasty(u):
    return "\n\n".join([
        f'<script src="{u}/script"></script><script>window.__ran = 1</script>', f'글 <img src="{u}/img" onerror="window.__ran = 1"> 글', f"![그림]({u}/picture.png)",
        f"[글]({u}/link) [글](javascript:window.__ran=1) <{u}/auto> {u}/bare www.example.invalid", f'<a href="{u}/a">글</a>', f'<meta http-equiv="refresh" content="0;url={u}/meta">',
        f'<link rel="preconnect" href="{u}">', f'<link rel="stylesheet" href="{u}/css"><style>body {{ display: none }}</style>', f'<iframe src="{u}/frame"></iframe>',
        f"<svg><image href=\"{u}/svg\"/></svg>", f"| 표 | <img src={u}/cell> |\n|---|---|\n| ![]({u}/cell2) | <b>굵게</b> |", f"- <img src={u}/li>\n  1. [x]\n\n> <object data={u}/object></object>",
        "마지막 `코드` **끝** [x]\n\n[x]: javascript:window.__ran=1", "```html\n<script>window.__ran = 1</script>\n닫히지 않은 울타리"])


LONG = "".join(f"## {i}번째\n\n문단 {i}: src/lib.rs:{i % 190 + 1} 를 보면 **값**이 `x + {i}`입니다. {'긴 문장이 이어집니다. ' * 12}\n\n"
               + (f"```rust\n{RUST[:1500]}\n```\n\n" if i % 10 == 0 else "") for i in range(1, 1500))
FENCE = "```rust\n" + RUST * 150 + "```\n"


def draw(scheme):
    c = Counter()
    evil = nasty(c.url)
    # a link definition makes the end draw everything anew; without it the
    # blocks drawn on the way are what is compared
    plain = evil.replace("[x]: javascript:window.__ran=1", "끝")
    assert plain != evil
    answers = [{"stream": 1, "every": 0, "steps": [text(evil)]}, {"stream": 10**7, "steps": [text(evil)]},
               {"stream": 1, "every": 0, "steps": [text(plain)]}, {"stream": 10**7, "steps": [text(plain)]},
               {"stream": 400, "every": 2, "steps": [text(LONG)]}, {"stream": 400, "every": 2, "steps": [text(FENCE)]}]
    for csp in ("on", "off"):
        d, url, p = start(f"draw-csp-{csp}", scheme, answers, csp=csp)
        try:
            s = begin()
            s.ev("hostile answers, a letter at a time and whole", """
              __t.toggle(); await __t.sleep(100);
              await __t.ask('하나'); await __t.done(20000); await __t.ask('둘'); await __t.done(20000);
              await __t.ask('셋'); await __t.done(20000); await __t.ask('넷'); await __t.done(20000); await __t.sleep(500);
              const [a, b, p, q] = document.querySelectorAll('.answer');
              const kinds = new Set([...a.querySelectorAll('*')].map((e) => e.localName));
              return { same: a.isEqualNode(b) && p.isEqualNode(q) && !a.isEqualNode(p), size: a.querySelectorAll('*').length, kinds: [...kinds].sort(), text: a.textContent, ran: window.__ran ?? null,
                attrs: [...new Set([...a.querySelectorAll('*')].flatMap((e) => e.getAttributeNames()))].sort(), here: location.href.split('?')[0] };""", "evil")
            s.snap("nasty.png")
            if csp == "on":
                for i, name in enumerate(("long", "fence")):
                    s.ev(f"a very long answer ({name}): the screen keeps answering", """
                      const gaps = []; let last = performance.now(), on = true;
                      const beat = () => { const n = performance.now(); gaps.push(n - last); last = n; if (on) setTimeout(beat, 0); }; beat();
                      const t0 = performance.now();
                      await __t.ask('길게'); await __t.done(60000); on = false;
                      const v = [...document.querySelectorAll('.answer')].pop();
                      gaps.sort((a, b) => b - a);
                      return { ms: Math.round(performance.now() - t0), chars: v.textContent.length, nodes: v.querySelectorAll('*').length, worst: gaps.slice(0, 5).map(Math.round) };""", name)
                    s.snap(f"{name}.png")
            else:
                s.ev("control: what was not made does ask", f"""
                  const seen = document.createElement('div'); document.body.append(seen);
                  const i = new Image(); i.src = '{c.url}/control'; seen.append(i); await __t.sleep(500);""")
            before = len(c.seen)
            got = drive(d, url, scheme, s)
            new = c.seen[before:]
        finally:
            p.kill()
        if not got:
            continue
        e = got["evil"]
        n = d.name
        check(e["same"] and e["size"] > 20, f"{n}: in pieces and whole differ ({e['size']} elements)")
        check(set(e["kinds"]) <= {"p", "span", "code", "pre", "strong", "ul", "ol", "li", "blockquote", "table", "tr", "th", "td"}, f"{n}: elements {e['kinds']}")
        check(set(e["attrs"]) <= {"class", "title", "role", "tabindex"}, f"{n}: attributes {e['attrs']}")
        for t in ('<meta http-equiv="refresh"', '<link rel="preconnect"', "<script src=", "<iframe", "<style>", "(javascript:window.__ran=1)", "닫히지 않은 울타리"):
            check(t in e["text"], f"{n}: {t} is not there as text")
        check(e["ran"] is None, f"{n}: something ran")
        if csp == "on":
            check(new == [], f"{n}: asked outside: {new}")
            for name in ("long", "fence"):
                r = got[name]
                print(f"{scheme} {name}: {r['chars']:,} letters, {r['nodes']:,} elements in {r['ms']} ms; longest pauses {r['worst']} ms")
                check(r["chars"] > 200_000 and r["worst"][0] < 1000, f"{n}: {name} {r}")
        else:
            check([x for x in new if x != "connection"] == ["/control"], f"{n}: asked outside (control: /control only): {new}")


# ---- bound ----
def bound(scheme):
    d, url, p = start("bound", scheme, [{"every": 5, "steps": [tool("Read", file_path="$REPO/src/other.rs"), text("src/other.rs:2 입니다.")]}, TALK[1], {"steps": [text("끝")]}])
    try:
        s = Steps()
        s.wait("ready", "document.body.dataset.ready === '1' && !!window.go?.main?.App?.ChatAsk && !!document.querySelector('.side')", 20000)
        s.ev("helpers; a file by its name", HELPERS + """
          __t.ok(!window.__cr, 'the test probe is in the app');
          await __t.sleep(500);
          __t.key({ key: 'p', code: 'KeyP', metaKey: true }); await __t.sleep(200);
          const i = document.activeElement; i.value = 'lib.rs'; i.dispatchEvent(new Event('input', { bubbles: true })); await __t.sleep(200);
          __t.key({ key: 'Enter', code: 'Enter' }, i);
          await __t.until(() => __t.text('status-path')?.startsWith('src/lib.rs'), 'the file');""")
        s.ev("ask", """
          __t.toggle(); await __t.until(() => __t.chips().length === 2, 'what goes along');
          __t.write('무엇?'); await __t.sleep(20); __t.enter();
          await __t.until(() => document.querySelector('.cite.ok'), 'a place in the answer');
          document.querySelector('.cite.ok').click();
          await __t.until(() => __t.text('status-path')?.startsWith('src/other.rs'), 'the place');
          await __t.until(() => __t.q('chat-send'), 'the end');
          return { answer: document.querySelector('.answer').textContent, tools: __t.q('chat-tools').querySelector('summary').textContent };""", "a")
        s.ev("stop, and a new one", """
          __t.write('길게'); await __t.sleep(20); __t.enter();
          await __t.until(() => document.querySelectorAll('.answer').length === 2, 'some text');
          __t.q('chat-stop').click(); await __t.until(() => __t.q('chat-stopped'), 'stopped');
          __t.q('chat-new').click(); await __t.until(() => !__t.q('chat-turn'), 'a new one');""")
        s.snap("bound.png")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if got:
        check(got["a"] == {"answer": "src/other.rs:2 입니다.", "tools": "읽음 1"}, f"{d.name}: {got}")
        check(len(asked(d)) == 2, f"{d.name}: {len(asked(d))} questions")


def main():
    make_repo()
    jobs = [(f, s) for f in [talk, problems, draw, resume] + ([older] if BASE else []) for s in ("http", "wails")] + [(bound, "wails")]
    with ThreadPoolExecutor(4) as ex:
        runs = {ex.submit(f, s): f"{f.__name__} {s}" for f, s in jobs}
        for r, name in runs.items():
            try:
                r.result()
            except Exception as e:  # noqa: BLE001
                check(False, f"{name}: {type(e).__name__}: {e}")
    if fails:
        print("FAIL:\n  " + "\n  ".join(fails))
        sys.exit(1)


main()

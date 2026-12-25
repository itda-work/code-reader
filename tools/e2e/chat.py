"""The conversation panel on the built screen (run by tools/e2e/chat.sh).

The real screen and the real Go core, with tools/fakeclaude in the place of
Claude Code: no login, no network, the same answers every time. Every scenario
but the last two runs at http:// and at wails://, at most four at once:

  talk      notice, keys, what goes along, the answer as it comes, places,
            stopping, the secret file, the menu, the width; the screen with the
            panel closed is the same as before it was ever opened, pixel by
            pixel (and as an older build's, if CHAT_BASE names its folder)
  resume    the app started again: go on with the last conversation, or not
  problems  every screen for when it does not work; the code stays readable
  draw      hostile and long answers: nothing is asked of any server, and an
            answer that comes in pieces looks like one that comes whole
  pressed   the question after a pressed place has nothing selected
  walk      the places of an answer with ⌥⌘J, ⌥⌘K, the buttons and a press: from the
            code, the field and the inbox, with a Korean layout; nothing is
            selected, what is selected or typed stays, and so does the focus; a
            file that got shorter or longer since; the answer before
  shown     a place that the answering side shows (the reader's own tool): opened by
            itself only while nothing at all stands against it, one by one; a hostile name
  kept      a place does not open over what the reader has in hands: the side pane, the
            field to find, the box of a name, the tree; what goes along stays, too
  hand      with real presses: what is painted, selected and found is all seen; the
            pane a question is about is the one with the keys, whatever else is
            pressed; a jump's name goes along while it is in sight, and gives way
  sight     a comment drawn as prose is not its lines in sight; what opens or closes without
            scrolling is told, too; a file that changed in two places at once, also while
            one reads the line under the second
  unanswered  a question to a language server in a folder that is not trusted
  lookup    a question to a real language server (ty), at http:// only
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
HOSTILE = "src/<img src=x onerror=alert(1)>\u202e.rs"
FILES = {"src/lib.rs": RUST, "src/other.rs": "fn other() {\n    // 여기\n}\n", ".env": "SECRET_TOKEN=made-up\n", "한글/읽기.md": "# 읽기\n\n글\n"}


def make_repo(repo=REPO, more=()):
    for name, text in {**FILES, **dict(more)}.items():
        p = repo / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)
    git = ["env", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "git", "-C", str(repo)]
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
def start(name, scheme, answers=None, data=None, csp="on", repo=REPO, servers=False, **script):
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
    if repo != REPO and not servers:  # these are trusted, for the inbox; no language server is part of it
        st["languageServers"] = {lang: {"command": "/nonexistent/server"} for lang in ("rust", "python", "go", "typescript", "svelte")}
    settings.write_text(json.dumps(st))
    dist = script.pop("dist", None) or DIST
    log = open(d / f"harness-{time.time_ns()}.log", "w+")
    args = [str(OUT / "harness"), "-dist", dist, "-data", str(data), "-csp", csp, *(["-confirm", "yes"] if repo != REPO else [])]
    if name == "bound":
        args += ["-wails", WAILS]
    p = subprocess.Popen([*args, str(repo)], stdout=log, stderr=log)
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
          const at = () => ({ path: __cr.state().path, sel: __cr.lsp().selection, mark: [...document.querySelectorAll('.cm-target')].map((e) => e.textContent), chips: __t.chips().length });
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
    check(got["notice"] == "이 기기의 Claude Code를 실행합니다. 질문과, Claude Code가 읽은 파일의 내용, 언어 서버의 답이 Anthropic으로 갑니다. 확인", f"{n}: notice {got['notice']}")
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
    check(j["a"]["path"] == "src/other.rs" and j["a"]["sel"] == "" and "".join(j["a"]["mark"]) == "    // 여기" and j["a"]["chips"] == 2, f"{n}: jump {j['a']}")
    check(j["b"]["sel"] == "" and "".join(j["b"]["mark"]) == "pub fn add_3(x: u32) -> u32 {    x + 3}" and j["b"]["chips"] == 1, f"{n}: jump {j['b']}")
    check(got["stopped"] == {"stopped": True, "words": "멈췄습니다. 대화는 이어집니다.", "problem": None}, f"{n}: stopped {got['stopped']}")
    check(got["after"] == "멈춘 뒤에도 이어집니다.", f"{n}: after {got['after']}")
    check(got["secret"]["words"] == "비밀 파일이라 붙이지 않음: .env" == got["secret"]["last"], f"{n}: secret {got['secret']}")
    m = got["menu"]
    check("⌥⏎" in m["line"]["keys"] and m["line"]["sel"] == "    // 여기", f"{n}: menu on a line {m['line']}")
    check(m["kept"]["sel"] == "other() {\n    // 여기", f"{n}: menu in a selection {m['kept']}")
    w = got["width"]
    check(w[0] == 400 and w[1] == 460 and w[2] == 500, f"{n}: width {w}")
    kept = json.loads((d / "data/settings.json").read_text())["chatPanel"]
    check(kept == {"open": True, "width": 500, "noticedLookup": True, "reasonsNoticed": False}, f"{n}: remembered {kept}")
    same_picture(d / "closed-before.png", d / "closed-after.png", f"{n}: closed again")
    q = asked(d)
    check(len(q) == 4 and len(starts(d)) == 1, f"{n}: {len(q)} questions in {len(starts(d))} starts")
    check("pub fn add_3(x: u32) -> u32 {\n    x + 3" in q[0] and "selected lines: 12-13" in q[0] and q[0].endswith("[질문]\nadd_3은 뭘 하나요?") and "lines on screen" not in q[0], f"{n}: question 1 {q[0]!r}")
    check(all("selected lines" not in x for x in q[1:]), f"{n}: a place that was opened went along as selected")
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


# ---- the places of an answer ----
MORE = r"""
Object.assign(__t, {
  is: (a, b, m) => { if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(m + ': ' + JSON.stringify(a) + ' is not ' + JSON.stringify(b)); },
  tour: () => { const t = __cr.chat().tour; return t.index + '/' + t.count; },
  // as a Korean layout gives it
  next: (el) => __t.key({ key: 'ㅓ', code: 'KeyJ', altKey: true, metaKey: true }, el), prev: (el) => __t.key({ key: 'ㅏ', code: 'KeyK', altKey: true, metaKey: true }, el),
  paint: () => [...document.querySelectorAll('.code .cm-target')].map((e) => e.textContent).join('|'),
  // what is selected is drawn behind the line with s in it
  grey: (s, side) => {
    const root = document.querySelector(side ? '.side-view' : '.code'), l = [...root.querySelectorAll('.cm-line')].find((e) => e.textContent.includes(s)).getBoundingClientRect(), y = l.top + l.height / 2;
    return [...root.querySelectorAll('.cm-picked-layer .cm-picked')].some((e) => { const r = e.getBoundingClientRect(); return r.width > 4 && r.top <= y && r.bottom >= y && getComputedStyle(e).backgroundColor === 'rgb(68, 71, 90)'; });
  },
  // backgrounds in the painted lines that would hide what is behind them
  solid: () => [...document.querySelectorAll('.code .cm-target')].flatMap((e) => [e, ...e.querySelectorAll('*')]).filter((e) => getComputedStyle(e).backgroundColor.startsWith('rgb(')).map((e) => e.className),
  now: () => [...document.querySelectorAll('.chat [aria-current]')].map((e) => e.textContent.trim()).join('|'),
  at: () => __cr.state().path + ':' + __cr.lsp().caret.line,
  to: async (tour, at) => { await __t.until(() => __t.tour() === tour && (!at || __t.at() === at), tour + ' at ' + at + ', not ' + __t.tour() + ' at ' + __t.at()); await __t.sleep(150); },
  field: () => document.activeElement === __t.q('chat-input'),
  inCode: () => document.activeElement === document.querySelector('.code .cm-content'),
  trust: async () => {
    const r = await (await fetch('/api/SetTrust', { method: 'POST', body: JSON.stringify([true]) })).json(); __t.ok(!r.error, 'trust: ' + r.error);
    await __t.until(() => __cr.lsp().trusted, 'the trust');
  },
  change: async () => {
    document.querySelector('.code .cm-content').focus(); __t.key({ key: '0', code: 'Digit0', metaKey: true }); await __t.until(() => __cr.changes().items.some((i) => i.startsWith('unread')), 'a change');
    await __t.until(() => document.activeElement?.closest('.inbox'), 'the list'); __t.key({ key: 'ArrowDown', code: 'ArrowDown', altKey: true, metaKey: true });
    await __t.until(() => __cr.changes().pane, 'the pane ' + JSON.stringify(__cr.changes()));
  },
  seen: (e) => { const a = e.getBoundingClientRect(), b = __t.q('chat-log').getBoundingClientRect(); return a.top >= b.top && a.bottom <= b.bottom; },
});
"""
WALK = [
    {"steps": [text("먼저 `src/lib.rs:12-14`와 src/lib.rs:12-14, 없는 src/none.rs:1, 그리고 src/lib.rs:102 입니다.\n\n다음은 src/other.rs:2, 한글/읽기.md:3, src/lib.rs:7-8 입니다.")]},
    {"steps": [text("자리가 없는 답입니다.")]},
    {"steps": [text("src/short.rs:5 다음에 src/long.rs:2 다음에 src/other.rs:1 입니다.")]},
    {"every": 25, "stream": 4, "steps": [text("src/other.rs:2 부터 봅니다.\n\n" + "길게 이어지는 글입니다.\n\n" * 60 + "끝으로 src/lib.rs:3 입니다.")]},
]


def walk(scheme):
    repo = OUT / f"repo-walk-{scheme}"
    make_repo(repo, {"src/short.rs": "// 1\n// 2\n// 3\n// 4\n// 5\n", "src/long.rs": "// a\n// b\n// c\n"})
    (repo / "src/lib.rs").write_text(RUST.replace("x + 20\n", "x + 20 + 0\n"))  # for the inbox
    d, url, p = start("walk", scheme, WALK, repo=repo)
    try:
        s = begin()
        s.ev("an answer with places; none is gone to yet", MORE + """
          await __t.trust(); __t.toggle(); await __t.sleep(100); __t.next(); await __t.sleep(50); __t.ok(__cr.lsp().notice.includes('자리가 없습니다'), __cr.lsp().notice);
          await __t.ask('어디인가요?'); await __t.done(); await __t.until(() => __t.tour() === '0/5', 'five places, not ' + __t.tour());
          __t.is([__t.text('chat-tour').slice(0, 5), __t.now(), __cr.state().path], ['자리 5곳', '', 'src/lib.rs'], 'at first');""")
        s.ev("from the field, while one writes: what is typed and the focus stay", """
          __t.write('쓰던 글'); const f = __t.q('chat-input'); f.setSelectionRange(1, 3);
          __t.next(); await __t.to('1/5', 'src/lib.rs:12');
          __t.is([__t.field(), f.value, f.selectionStart, f.selectionEnd, __cr.lsp().selection, __t.now()], [true, '쓰던 글', 1, 3, '', 'src/lib.rs:12-14'], 'the first');
          __t.is(__t.paint(), 'pub fn add_3(x: u32) -> u32 {|    x + 3|}', 'painted');
          const e = new KeyboardEvent('keydown', { key: 'Process', code: 'KeyJ', altKey: true, metaKey: true, isComposing: true, bubbles: true, cancelable: true }); f.dispatchEvent(e);
          __t.ok(e.defaultPrevented, 'the key went on'); await __t.to('2/5', 'src/lib.rs:102');
          __t.is([__t.field(), f.value, __t.now(), __t.chips().length], [true, '쓰던 글', 'src/lib.rs:102', 2], 'the second');
          __t.write('');""")
        s.snap("walk.png")
        s.ev("lines in sight are painted where they are", """
          const line = __cr.state().line; __cr.place('add_20(x'); __t.prev(); await __t.to('1/5', 'src/lib.rs:12'); __t.next(); await __t.to('2/5', 'src/lib.rs:102');
          const sc = document.querySelector('.code .cm-scroller'), y = sc.scrollTop, n = __cr.history().entries.length;
          __cr.place('add_20(x'); __t.now(); document.querySelector('.cite[aria-current]').click(); await __t.sleep(300);
          __t.is([sc.scrollTop, __cr.history().entries.length, __t.at(), __t.inCode()], [y, n, 'src/lib.rs:102', true], 'pressed');""")
        s.ev("from the code; ⌘[ goes back, and the place of the answer stays", """
          __t.next(); await __t.to('3/5', 'src/other.rs:2');
          __t.is([__t.inCode(), __t.paint(), __cr.lsp().selection], [true, '    // 여기', ''], 'other.rs');
          __t.key({ key: '[', code: 'BracketLeft', metaKey: true }); await __t.until(() => __cr.state().path === 'src/lib.rs', 'back'); await __t.sleep(100);
          __t.is([__t.tour(), __t.now()], ['3/5', 'src/other.rs:2'], 'after ⌘[');
          __cr.scrollTo(60); await __t.sleep(150); __t.is(__t.tour(), '3/5', 'after scrolling');""")
        s.ev("a selection on screen stays, and is all that goes along", """
          __cr.selectRange('pub fn add_2(', 'x + 2'); await __t.sleep(200); const was = __cr.lsp().selection;
          __t.prev(); await __t.until(() => __t.tour() === '2/5' && __t.paint().startsWith('    x + 20') || __t.paint().includes('add_21'), 'line 102, not ' + __t.paint()); await __t.sleep(200);
          __t.is([__cr.lsp().selection, was.length > 20, __cr.state().line > 80], [was, true, true], 'the selection');
          return __t.chips();""", "chips")
        s.ev("in a file that comes on screen nothing is selected, though it was when it was left", """
          await __cr.open('src/lib.rs', 'name'); __cr.selectRange('pub fn add_2(', 'x + 2'); await __t.sleep(100);
          __t.next(); await __t.to('3/5', 'src/other.rs:2'); __t.next(); await __t.to('4/5', '한글/읽기.md:3'); __t.next(); await __t.to('5/5', 'src/lib.rs:7');
          __t.is([__cr.lsp().selection, __t.paint(), __t.chips().length], ['', 'pub fn add_2(x: u32) -> u32 {|    x + 2', 2], 'lib.rs again');""")
        s.ev("the end says so; the buttons leave the focus", """
          __t.next(); await __t.sleep(50); __t.ok(__cr.lsp().notice.startsWith('마지막 자리입니다'), __cr.lsp().notice); __t.is(__t.tour(), '5/5', 'still');
          __cr.place('add_1('); const [prev] = __t.q('chat-tour').querySelectorAll('button'); __t.q('chat-input').focus();
          const down = new MouseEvent('mousedown', { bubbles: true, cancelable: true }); prev.dispatchEvent(down); __t.ok(down.defaultPrevented, 'the focus would go'); prev.click();
          await __t.to('4/5', '한글/읽기.md:3'); __t.ok(__t.field(), 'the field lost the focus');""")
        s.ev("in the inbox: the code comes, the list keeps the focus; ⌥⌘↓ is the inbox's as before", """
          await __t.change();
          await __t.sleep(200); __t.ok(__cr.changes().pane, 'the pane went'); __t.is(__t.tour(), '4/5', 'not of the answer');
          const el = document.activeElement; __t.ok(el.closest('.inbox'), 'not in the list');
          __t.prev(); await __t.to('3/5', 'src/other.rs:2'); __t.ok(!__cr.changes().pane && document.activeElement === el, 'the pane, or the focus');
          __t.key({ key: 'Enter', code: 'Enter', metaKey: true }); await __t.sleep(100);
          document.querySelector('.side [role=tab]').click(); await __t.sleep(200);""")
        s.ev("not with a picker or the settings open", """
          const quiet = async (open, m) => { __t.key(open); await __t.sleep(150); __t.next(); await __t.sleep(250); __t.is(__t.tour(), '3/5', m); __t.key({ key: 'w', code: 'KeyW', metaKey: true }); await __t.sleep(150); };
          await quiet({ key: 'p', code: 'KeyP', metaKey: true }, 'quick open'); await quiet({ key: ',', code: 'Comma', metaKey: true }, 'settings');""")
        s.ev("an answer without places leaves them; one with places has its own", """
          await __t.ask('하나'); await __t.done(); await __t.sleep(200); __t.is(__t.tour(), '3/5', 'no places');
          await __t.ask('둘'); await __t.done(); await __t.until(() => __t.tour() === '0/3', 'the new ones, not ' + __t.tour());""")
        s.append({"label": "one file gets shorter, one gets another first line", "sh": f"printf '// 1\\n' > '{repo}/src/short.rs'; printf '// new\\n// a\\n// b\\n// c\\n' > '{repo}/src/long.rs'"})
        s.ev("the line that is gone: nothing moves; the changed file: there, not painted; each says so", """
          const was = __t.at(); __t.next(); await __t.until(() => __t.tour() === '0/2', 'the place is no place any more'); __t.is(__t.at(), was, 'it moved');
          const gone = [...document.querySelectorAll('.cite.unknown')].pop(); __t.is(gone.textContent, 'src/short.rs:5', 'said there'); __t.ok(__t.seen(gone), 'not in sight');
          __t.next(); await __t.to('1/2', 'src/long.rs:2'); const ch = document.querySelector('.cite.changed');
          __t.is([ch.textContent, __t.paint(), getComputedStyle(ch, '::after').content.includes('파일이 바뀌었습니다')], ['src/long.rs:2', '', true], 'the changed one');""")
        s.snap("changed.png")
        s.ev("a press on a place of an older answer makes it that one", """
          const old = [...document.querySelectorAll('.cite.ok')].find((e) => e.textContent === '한글/읽기.md:3'); old.click();
          await __t.to('4/5', '한글/읽기.md:3'); __t.ok(__t.inCode(), 'a press goes to the code'); __t.prev(); await __t.to('3/5', 'src/other.rs:2');""")
        s.ev("while an answer comes: the conversation goes along and stays there, until the end is scrolled to", """
          await __t.ask('길게'); await __t.until(() => __t.tour() === '0/1' && __t.q('chat-log').scrollHeight > __t.q('chat-log').clientHeight + 300, 'some of it');
          await __t.sleep(200); const log = __t.q('chat-log'), end = () => log.scrollHeight - log.scrollTop - log.clientHeight;
          __t.ok(end() < 24, 'control: it follows the end');
          __t.next(); await __t.to('1/1', 'src/other.rs:2'); const e = document.querySelector('.cite[aria-current]'), y = log.scrollTop, h = log.scrollHeight;
          __t.ok(__t.seen(e), 'the place is not in sight'); await __t.until(() => log.scrollHeight > h + 100, 'more text'); __t.is([log.scrollTop, __t.seen(e)], [y, true], 'dragged away');
          __t.next(); await __t.sleep(50); __t.ok(__cr.lsp().notice.startsWith('아직 답이 오는 중'), __cr.lsp().notice);
          log.scrollTop = log.scrollHeight; await __t.sleep(100); const h2 = log.scrollHeight; await __t.until(() => log.scrollHeight > h2 + 100, 'more text'); __t.ok(end() < 60, 'the end is not followed again: ' + end());
          await __t.done(20000); await __t.until(() => __t.tour() === '1/2', 'the last place');""")
        s.ev("the panel closed: the keys still go", "__t.toggle(); await __t.sleep(200); __t.next(); await __t.to('2/2', 'src/lib.rs:3');")
        s.ev("a new conversation has none", "__t.toggle(); await __t.sleep(100); __t.q('chat-new').click(); await __t.sleep(200); __t.is([__t.tour(), !!__t.q('chat-tour')], ['0/0', false], 'left over');")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if got:
        q = asked(d)
        check(len(q) == 4 and all("selected lines" not in x for x in q), f"{d.name}: selections went along {q}")
        check(len(got["chips"]) == 3 and got["chips"][2].startswith("선택 7-8줄"), f"{d.name}: the reader's own selection {got['chips']}")


def pressed(scheme):
    """A place is pressed and the next question asked at once: what the answer led to does not go along as selected."""
    d, url, p = start("pressed", scheme, [{"steps": [text("src/other.rs:2 입니다.")]}, {"steps": [text("네.")]}])
    try:
        s = begin()
        s.ev("ask, press, ask", """
          __t.toggle(); await __t.sleep(100); await __t.ask('어디?'); await __t.done(); await __t.until(() => document.querySelector('.cite.ok'), 'the place');
          document.querySelector('.cite.ok').click(); await __t.until(() => __cr.state().path === 'src/other.rs', 'other.rs'); await __t.sleep(200);
          await __t.ask('이어서'); await __t.done();""")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if got is not None:
        q = asked(d)
        check(len(q) == 2 and "src/other.rs" in q[1] and "selected lines" not in q[1], f"{d.name}: the next question {q[1:]}")


def reader(which, **inp):
    return {"tool": f"mcp__reader__{which}", "input": inp}


SLOW = "먼저 이 글이 천천히 옵니다. 그 사이에 무엇인가 달라집니다. "


def shown(scheme):
    repo = OUT / f"repo-shown-{scheme}"
    make_repo(repo, {HOSTILE: "// 1\n// 2\n"})
    (repo / "src/lib.rs").write_text(RUST.replace("x + 20\n", "x + 20 + 0\n"))
    there = {"every": 25, "stream": 2, "steps": [text(SLOW), reader("show", path="src/other.rs", **{"from": 2, "to": 3}), text("그리고 한글/읽기.md:1 도 봅니다.")]}
    # what stands against it, once the question is out: and what takes it away again
    against = [
        ("the panel is closed", "__t.toggle();", "__t.toggle();"),
        ("something is typed", "__t.write('다음 질문');", "__t.write('');"),
        ("another file was opened", "await __cr.open('한글/읽기.md');", ""),
        ("one scrolled on", "__cr.scrollTo(90);", ""),
        ("something was selected meanwhile", "__cr.selectRange('pub fn add_9', 'x + 9');", "__cr.place('add_9');"),
        ("a file is on its way", "__t.stall('ReadFile', '읽기.md'); __cr.open('한글/읽기.md');", "__t.go(); await __t.until(() => __cr.state().path === '한글/읽기.md', 'the file');"),
        ("a change is on screen", "await __t.change();", "document.querySelector('.side [role=tab]').click();"),
        ("quick open", "__t.key({ key: 'p', code: 'KeyP', metaKey: true });", "__t.shut();"),
        ("the settings", "__t.key({ key: ',', code: 'Comma', metaKey: true });", "__t.shut();"),
        ("a menu", "const c = __cr.coordsOf('add_9'); __t.mouse(document.querySelector('.code .cm-content'), 'contextmenu', c.x, c.y, { button: 2 });", "__t.shut();"),
        ("a peek", "document.querySelector('.code .cm-content').focus(); __t.key({ key: ' ', code: 'Space', altKey: true }); await __t.until(() => document.querySelector('.cm-peek'), 'the peek');", "__t.key({ key: 'Escape', code: 'Escape' });"),
        ("a relation picture", "__t.stall('Calls'); document.querySelector('.code .cm-content').focus(); __t.key({ key: 'h', code: 'KeyH', altKey: true, ctrlKey: true }); await __t.until(() => __t.q('relation-pending'), 'the picture');", "__t.key({ key: 'Escape', code: 'Escape' }); __t.go();"),
        ("the search", "__t.key({ key: 'f', code: 'KeyF', shiftKey: true, metaKey: true }); await __t.until(() => __cr.search(), 'the search');", "__t.key({ key: 'Escape', code: 'Escape' });"),
        ("the errors", "__t.key({ key: '6', code: 'Digit6', metaKey: true }); await __t.until(() => __cr.shell().problems, 'the list');", "__t.key({ key: 'Escape', code: 'Escape' });"),
    ]
    asked_so = [
        ("asked with a selection", "__cr.selectRange('pub fn add_9', 'x + 9'); await __t.sleep(150);", "__cr.place('add_9');"),
        ("asked from the side pane", "__cr.setSidebar(false); await __t.sleep(100); __t.key({ key: '\\\\', code: 'Backslash', metaKey: true }); await __t.until(() => __cr.shell().side && __cr.shell().sideWidth, 'the side pane'); await __t.sleep(200); document.querySelector('.side-view .cm-content').focus(); await __t.sleep(100); __t.is(__cr.shell().chatFrom, 'side', 'the pane');",
         "__t.key({ key: '\\\\', code: 'Backslash', metaKey: true }); __cr.setSidebar(true);"),
    ]
    answers = [there] * (1 + len(against) + len(asked_so)) + [
        {"every": 25, "stream": 2, "steps": [text(SLOW), reader("show", path="src/lib.rs", **{"from": 42, "to": 43})]},
        {"steps": [reader("show", path="src/other.rs", **{"from": 99}), reader("show", path=".env", **{"from": 1}), reader("show", path=HOSTILE, **{"from": 1}), reader("show", path="src/lib.rs", **{"from": 3}),
                   reader("lookup", what="references", path="src/lib.rs", line=2, name="add_1")]},
        {"steps": [text("긴 글입니다.\n\n" * 80)], "fail": "limit"},
    ]
    d, url, p = start("shown", scheme, answers, repo=repo)
    home = "await __cr.open('src/lib.rs'); __cr.scrollTo(40); __cr.place('add_9'); await __t.sleep(250);"
    try:
        s = begin()
        s.ev("nothing against it: it opens, painted and not selected, and the field keeps the focus", MORE + """
          Object.assign(__t, {
            shut: () => __t.key({ key: 'w', code: 'KeyW', metaKey: true }),
            row: () => [...document.querySelectorAll('[data-testid=chat-place]')].pop()?.textContent.replace(/\\s+/g, ' ').trim(),
            rows: () => document.querySelectorAll('[data-testid=chat-place]').length,
          });
          const real = window.fetch; let held = null, only = '', wait = null;
          __t.stall = (m, body = '') => { held = m; only = body; wait = new Promise((r) => (__t.go = () => { held = null; r(); })); };
          window.fetch = async (u, o) => { if (held && String(u).endsWith('/' + held) && String(o?.body).includes(only)) await wait; return real(u, o); };
          await __t.trust(); __t.toggle(); await __t.sleep(150);""" + home + """
          await __t.ask('어디?'); __t.ok(!__t.rows(), 'too early'); await __t.done();
          await __t.to('1/2', 'src/other.rs:2');
          __t.is([__t.row(), __t.now(), __t.paint(), __cr.lsp().selection, __t.field(), __t.chips().length], ['보인 자리 src/other.rs:2-3', 'src/other.rs:2-3', '    // 여기|}', '', true, 2], 'opened');
          __t.ok(__cr.shell().tabs.includes('~src/other.rs'), 'not in passing: ' + __cr.shell().tabs);
          __t.key({ key: '[', code: 'BracketLeft', metaKey: true }); await __t.until(() => __cr.state().path === 'src/lib.rs' && __cr.state().line === 40, 'back to line 40');""")
        s.snap("shown.png")
        for name, do, undo in against:
            s.ev(f"not opened: {name}", home + f"""
              const n = __t.rows(); __t.q('chat-input').focus(); await __t.ask('어디?'); {do}
              await __t.done(); await __t.sleep(200);
              __t.ok(__cr.state().path !== 'src/other.rs' && !__t.paint().includes('여기'), 'it opened');
              __t.is(__t.tour(), '0/2', 'gone to'); {undo} await __t.sleep(250);
              __t.is([__t.rows(), __t.row()], [n + 1, '보인 자리 src/other.rs:2-3'], 'the row');""")
        for name, do, undo in asked_so:
            s.ev(f"not opened: {name}", home + f"""
              {do} await __t.ask('어디?'); await __t.done(); await __t.sleep(200);
              __t.ok(__cr.state().path === 'src/lib.rs' && __t.tour() === '0/2', 'it opened'); {undo} await __t.sleep(250); __t.is(__t.row(), '보인 자리 src/other.rs:2-3', 'the row');""")
        s.ev("the row can be pressed, and the key goes to it", """
          __t.q('chat-input').focus(); __t.next(); await __t.to('1/2', 'src/other.rs:2'); __t.ok(__t.field(), 'the focus went'); __t.next(); await __t.to('2/2', '한글/읽기.md:1');
          [...document.querySelectorAll('[data-testid=chat-place] .cite')].pop().click(); await __t.to('1/2', 'src/other.rs:2'); __t.ok(__t.inCode(), 'a press goes to the code');""")
        s.ev("lines in sight are painted though one writes and has something selected; nothing moves", home + """
          __cr.selectRange('pub fn add_9', 'x + 9'); await __t.sleep(100); const sc = document.querySelector('.code .cm-scroller'), y = sc.scrollTop, was = __cr.lsp().selection;
          await __t.ask('여기?'); __t.write('쓰는 중'); await __t.done(); await __t.to('1/1');
          __t.is([__t.paint(), sc.scrollTop, __cr.lsp().selection, __t.q('chat-input').value, __t.field()], ['pub fn add_9(x: u32) -> u32 {|    x + 9', y, was, '쓰는 중', true], 'painted');
          __t.is([__t.grey('pub fn add_9'), __t.grey('x + 9'), __t.solid()], [true, true, []], 'what is selected, under the paint'); __t.write('');
          return __t.chips();""", "chips")
        s.snap("insight.png")
        s.ev("refused, failed, a hostile name, the second of an answer, a lookup", home + """
          const n = __t.rows(); await __t.ask('여러 가지'); await __t.done(); await __t.sleep(300); const turn = [...document.querySelectorAll('[data-testid=chat-turn]')].pop();
          for (const e of turn.querySelectorAll('details')) e.open = true;
          return { rows: __t.rows() - n, row: turn.querySelector('[data-testid=chat-place]')?.textContent.replace(/\\s+/g, ' ').trim(), images: document.querySelectorAll('.chat img').length,
            lines: [...turn.querySelectorAll('summary')].map((e) => e.textContent), tools: [...turn.querySelectorAll('.tool')].map((e) => e.textContent.replace(/\\s+/g, ' ').trim()), calls: __t.last().items };""", "mixed")
        s.snap("mixed.png")
        s.ev("a problem whose card is out of sight has a line over the field", """
          await __t.ask('한도'); await __t.done(); await __t.sleep(200); const log = __t.q('chat-log');
          __t.ok(__t.q('chat-problem') && !__t.q('chat-problem-line'), 'the card is in sight, and a line is there'); log.scrollTop = 0; await __t.until(() => __t.q('chat-problem-line'), 'the line');
          __t.ok(__t.q('chat-problem').textContent.includes(__t.text('chat-problem-line')), __t.text('chat-problem-line'));
          log.scrollTop = log.scrollHeight; await __t.until(() => !__t.q('chat-problem-line'), 'the line goes');""")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if not got:
        return
    n = d.name
    check(len(got["chips"]) == 3, f"{n}: the reader's own selection {got['chips']}")
    m = got["mixed"]
    print(f"{scheme} shown: {json.dumps(m, ensure_ascii=False)}")
    check(m["rows"] == 1 and m["images"] == 0 and m["row"] == "보인 자리 src/<img src=x onerror=alert(1)>•202e.rs:1", f"{n}: the hostile name {m['row']}")
    check(sum(t.startswith("보이기") for t in m["tools"]) == 3 and any(t.startswith("사용처 add_1 · src/lib.rs:2") for t in m["tools"]), f"{n}: tools {m['tools']}")
    q = asked(d)
    with_sel = [i for i, x in enumerate(q) if "selected lines" in x]
    check(with_sel == [1 + len(against), 1 + len(against) + len(asked_so)], f"{n}: selections went along with {with_sel}")


DOCS = "".join(f"/// Adds {i}.\n///\n/// More of {i}.\npub fn add_{i}(x: u32) -> u32 {{\n    x + {i}\n}}\n\n" for i in range(1, 31))


def kept(scheme):
    """What the reader has in hands elsewhere than in the code and the conversation is not taken, and goes along as it was."""
    repo = OUT / f"repo-kept-{scheme}"
    make_repo(repo, {"src/docs.rs": DOCS})
    there = {"every": 25, "stream": 2, "steps": [text(SLOW), reader("show", path="src/other.rs", **{"from": 2, "to": 3}), text("그리고 한글/읽기.md:1 도 봅니다.")]}
    side = "__cr.setSidebar(false); await __cr.beside('src/docs.rs', 1); await __t.until(() => __cr.shell().side && __cr.shell().sideWidth, 'the side pane'); await __t.sleep(200); __t.main();"
    away = "__t.key({ key: '\\\\', code: 'Backslash', metaKey: true }); __cr.setSidebar(true);"
    # while the answer comes; what must hold when it is over; what takes it away
    against = [
        ("selected at the side", side + "__t.sideOf().focus(); __t.pick(5, 6);", "__t.is([__cr.shell().chatFrom, __cr.shell().chat.path, !!__cr.shell().chat.selection], ['side', 'src/docs.rs', true], 'what goes along');", away),
        ("read at the side", side + "__t.sideOf().focus();", "__t.is([__cr.shell().chatFrom, __cr.shell().chat.path], ['side', 'src/docs.rs'], 'what goes along');", away),
        ("typing to find", "__t.main(); __t.key({ key: 'f', code: 'KeyF', metaKey: true }); const f = await __t.until(() => document.querySelector('.code .cm-search input'), 'the field'); f.focus(); f.value = 'add_1'; f.setSelectionRange(2, 4);",
         "__t.is([document.activeElement === f, f.isConnected, f.value, f.selectionStart, f.selectionEnd], [true, true, 'add_1', 2, 4], 'the field');", "__t.key({ key: 'Escape', code: 'Escape' }, f);"),
        ("the field to find is open, the keys in the code", "__t.main(); __t.key({ key: 'f', code: 'KeyF', metaKey: true }); await __t.until(() => document.querySelector('.code .cm-search'), 'the field'); __t.main();",
         "__t.ok(document.querySelector('.code .cm-search') && __t.inCode(), 'the field, or the focus');", "__t.key({ key: 'Escape', code: 'Escape' });"),
        ("the box of a name", "__t.main(); __t.key({ key: 'F1', code: 'F1' }); await __t.until(() => __t.q('hover'), 'the box');", "__t.ok(__t.q('hover') && __t.inCode(), 'the box is gone');", "__t.key({ key: 'Escape', code: 'Escape' });"),
        ("arrows in the tree", "const tree = document.querySelector('[role=tree]'); tree.focus(); __t.key({ key: 'ArrowDown', code: 'ArrowDown' }); await __t.sleep(50); const on = document.querySelector('.tree .focused')?.dataset.path; __t.ok(on, 'no row');",
         "__t.is([document.activeElement === tree, document.querySelector('.tree .focused')?.dataset.path], [true, on], 'the row');", "__t.main();"),
    ]
    look = {"every": 25, "stream": 2, "steps": [text(SLOW), reader("show", path="src/docs.rs", **{"from": 25, "to": 26})]}
    long = {"every": 10, "stream": 4, "steps": [text("src/other.rs:2 부터 봅니다.\n\n" + "길게 이어지는 글입니다.\n\n" * 60 + "끝으로 src/lib.rs:3 입니다.")]}
    answers = [there] * (1 + len(against)) + [{"steps": [text("네.")]}, look, long, {"steps": [text("네.")]}]
    d, url, p = start("kept", scheme, answers, repo=repo)
    home = "await __cr.open('src/lib.rs'); __cr.scrollTo(40); __cr.place('add_9'); await __t.sleep(250);"
    try:
        s = begin()
        s.ev("control: with the keys in the code it opens", MORE + """
          Object.assign(__t, {
            main: () => document.querySelector('.code .cm-content').focus(), sideOf: () => document.querySelector('.side-view .cm-content'),
            row: () => [...document.querySelectorAll('[data-testid=chat-place]')].pop()?.textContent.replace(/\\s+/g, ' ').trim(),
            pick: (a, b) => { const l = [...__t.sideOf().querySelectorAll('.cm-line')]; document.getSelection().setBaseAndExtent(l[a], 0, l[b], l[b].childNodes.length); },
          });
          const real = window.fetch, server = { lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }, at = { line: 1, col: 0 };
          window.fetch = async (u, o) => String(u).endsWith('/Hover') ? new Response(JSON.stringify({ value: { state: 'final', server, text: 'Made up.', lang: 'rust', truncated: false, places: [], start: at, end: at } })) : real(u, o);
          __t.toggle(); await __t.sleep(150);""" + home + """
          await __t.ask('어디?'); __t.main(); await __t.done(); await __t.to('1/2', 'src/other.rs:2');
          const paint = getComputedStyle(document.querySelector('.code .cm-target')).backgroundColor, sel = getComputedStyle(document.querySelector('.code .cm-line'), '::selection').backgroundColor;
          return { paint, sel };""", "colours")
        for name, do, held, undo in against:
            s.ev(f"not opened: {name}", home + f"""
              await __t.ask('어디?'); {do} await __t.sleep(150); await __t.done(); await __t.sleep(200);
              __t.ok(__cr.state().path === 'src/lib.rs' && __t.tour() === '0/2', 'it opened'); __t.is(__t.row(), '보인 자리 src/other.rs:2-3', 'the row');
              {held} {undo} await __t.sleep(250);""")
        s.ev("selected at the side, a step by key, a question", side + """
          __t.sideOf().focus(); __t.pick(5, 6); await __t.sleep(200); __t.q('chat-input').focus(); await __t.sleep(50);
          const old = [...document.querySelectorAll('.cite.ok')].find((e) => e.textContent === '한글/읽기.md:1'); __t.ok(old, 'a place');
          __t.next(); await __t.to('1/2', 'src/other.rs:2'); __t.is([__cr.shell().chatFrom, __cr.shell().chat.path, !!__cr.shell().chat.selection], ['side', 'src/docs.rs', true], 'what goes along');
          await __t.ask('고른 것'); await __t.done();
          old.click(); await __t.until(() => __cr.shell().chatFrom === 'main', 'a press is for the main pane'); """ + away)
        s.ev("lines in sight are painted by themselves, and the caret, a comment opened by it and the box stay", """
          await __cr.open('src/docs.rs'); __cr.scrollTo(8); await __t.sleep(200); await __t.ask('여기?'); __t.main(); __cr.place('More of 3'); await __t.sleep(100);
          const was = JSON.stringify(__cr.lsp().caret), open = () => [...document.querySelectorAll('.code .cm-line')].some((e) => e.textContent.includes('/// More of 3'));
          __t.ok(open(), 'control: the comment is open'); __t.key({ key: 'F1', code: 'F1' }); await __t.until(() => __t.q('hover'), 'the box'); const y = document.querySelector('.code .cm-scroller').scrollTop;
          await __t.done(); await __t.to('1/1'); __t.ok(__t.paint().includes('add_4'), 'painted ' + __t.paint());
          __t.is([JSON.stringify(__cr.lsp().caret), open(), !!__t.q('hover'), document.querySelector('.code .cm-scroller').scrollTop], [was, true, true, y], 'something moved');
          __t.key({ key: 'Escape', code: 'Escape' });""")
        s.ev("the panel closed and opened again follows the end; what a step came to is told", """
          await __t.ask('길게'); await __t.until(() => __t.tour() === '0/1' && __t.q('chat-log').scrollHeight > __t.q('chat-log').clientHeight + 200, 'some of it');
          __t.next(); await __t.to('1/1', 'src/other.rs:2'); __t.is(__t.text('chat-tour-told'), '자리 1/1, src/other.rs:2', 'told'); await __t.sleep(100);
          const end = () => { const l = __t.q('chat-log'); return l.scrollHeight - l.scrollTop - l.clientHeight; }; __t.ok(end() > 60, 'control: it stays at the place');
          __t.toggle(); await __t.sleep(150); __t.toggle(); await __t.sleep(300); __t.ok(end() < 60 && __cr.chat().busy, 'not at the end: ' + end());
          await __t.done(20000); await __t.sleep(200); __t.ok(end() < 60, 'not at the end when it is over: ' + end());
          __t.is([__t.tour(), __t.text('chat-tour-told')], ['1/2', '자리 1/1, src/other.rs:2'], 'more places are not told');""")
        s.snap("kept.png")
        s.ev("a file opened in the main pane while the keys are at the side", side + """
          await __t.sleep(50); __t.is(__cr.shell().chatFrom, 'main', 'control: the keys are in the main one'); __t.sideOf().focus(); await __t.sleep(50);
          await __cr.open('src/other.rs'); await __t.sleep(100); __t.ok(document.activeElement === __t.sideOf(), 'the focus');
          __t.is([__cr.state().path, __cr.shell().chatFrom, __cr.shell().chat.path], ['src/other.rs', 'side', 'src/docs.rs'], 'opened');
          await __t.ask('옆의 것'); await __t.done(); """ + away)
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if not got:
        return
    c = got["colours"]
    check(c["paint"] == "rgba(12, 116, 199, 0.35)" and c["paint"] != c["sel"], f"{d.name}: the colours {c}")
    q = asked(d)
    n = 1 + len(against)
    check(len(q) == n + 4 and "selected lines" in q[n] and 'file: "src/docs.rs"' in q[n] and 'file: "src/docs.rs"' in q[n + 3], f"{d.name}: what went along {q[n:]}")


HAND = MORE + r"""
// the window of the test is out of sight, and its mouse events tell of no button held down
Object.defineProperty(MouseEvent.prototype, 'buttons', { get() { return this.type === 'mousedown' || this.type === 'mousemove' && window.__held ? 1 : 0; } });
addEventListener('mousedown', () => (window.__held = true), true); addEventListener('mouseup', () => (window.__held = false), true);
Object.assign(__t, {
  main: () => document.querySelector('.code .cm-content').focus(),
  line: (s, side) => [...document.querySelectorAll((side ? '.side-view' : '.code') + ' .cm-line')].find((e) => e.textContent.includes(s)),
  mid: (e) => { const r = e.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; },
  tab: (path, part) => __t.mid([...document.querySelectorAll('[data-testid=tabs] .tab')].find((e) => e.dataset.path === path).querySelector(part)),
  about: () => { const { chatFrom, chat } = __cr.shell(); return [chatFrom, chat.path, chat.selection && [chat.selection.from, chat.selection.to]]; },
  side: async () => { __cr.setSidebar(false); await __cr.beside('src/docs.rs', 1); await __t.until(() => __cr.shell().side && __cr.shell().sideWidth, 'the side pane'); await __t.sleep(200); },
  away: async () => { __t.key({ key: '\\', code: 'Backslash', metaKey: true }); await __t.until(() => !__cr.shell().side, 'no side pane'); },
  // ⌘B to add_1 in src/lib.rs, by an answer made up
  jump: async () => {
    await __cr.open('src/calls.rs'); await __t.sleep(150); __t.main(); __cr.place('add_1('); await __t.sleep(100); __t.key({ key: 'b', code: 'KeyB', metaKey: true });
    await __t.until(() => __cr.state().path === 'src/lib.rs' && __cr.lsp().selection === 'add_1', 'the definition'); await __t.sleep(300);
  },
});
{
  const real = window.fetch, server = { lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }, items = [{ path: 'src/lib.rs', start: { line: 2, col: 7 }, end: { line: 2, col: 12 }, preview: '' }];
  let held = '', wait = null;
  __t.hold = (what) => { held = what; wait = new Promise((r) => (__t.go = () => { held = ''; r(); })); };
  window.fetch = async (u, o) => {
    if (String(u).endsWith('/Definition')) return new Response(JSON.stringify({ value: { state: 'final', server, truncated: false, items } }));
    if (held && String(u).endsWith('/ReadFile') && String(o?.body).includes(held)) await wait;
    return real(u, o);
  };
}
"""


def hand(scheme):
    """What is seen of a selection beside the paint, and whose it is; the pane that is read. The presses are real ones."""
    repo = OUT / f"repo-hand-{scheme}"
    make_repo(repo, {"src/docs.rs": DOCS, "src/calls.rs": "fn go() {\n    add_1(2);\n}\n", "data.txt": "a\0b\0c\n" * 50})
    lib = repo / "src/lib.rs"
    ok = {"steps": [text("네.")]}
    answers = [{"steps": [text("src/lib.rs:3 그리고 src/lib.rs:8 입니다.")]}, ok, ok,
               {"steps": [reader("show", path="src/other.rs", **{"from": 2, "to": 3}), text("그리고 src/lib.rs:102 입니다.")]}, ok, ok, ok, {"steps": [text("src/lib.rs:102 입니다.")]}]
    d, url, p = start("hand", scheme, answers, repo=repo)

    def spot(s, side=False, dx=10):
        r = f"__t.line({s!r}, {'true' if side else 'false'}).getBoundingClientRect()"
        return [f"{r}.left + {dx}", f"{r}.top + 8"]

    def of(js):
        return [f"({js})[0]", f"({js})[1]"]

    def press(s, label, a):
        s.append({"label": label, "mouse": [["down", *a], ["up", *a]]})

    def drag(s, label, a, b):
        s.append({"label": label, "mouse": [["down", *a], ["drag", *b], ["up", *b]]})

    def disk(s, label, a, b):
        s.ev(f"{label}: before", "window.__lines = __cr.state().docLines;")
        s.append({"label": label, "sh": f"python3 -c \"import pathlib; p = pathlib.Path('{lib}'); t = p.read_text(); assert {a!r} in t; p.write_text(t.replace({a!r}, {b!r}, 1))\""})
        s.wait(f"{label}: on screen", "__cr.state().docLines !== window.__lines")

    try:
        s = begin()
        s.ev("what is selected is seen, wherever the keys are", HAND + """
          __t.toggle(); await __t.sleep(200); __t.q('chat-notice').querySelector('button').click(); __t.main();
          __t.ok(!document.querySelector('.cm-picked'), 'control: nothing is selected'); __cr.selectRange('pub fn add_1(', 'x + 2'); await __t.sleep(150);
          __t.is([__t.inCode(), __t.grey('x + 1'), __t.grey('x + 2'), __t.grey('pub fn add_3')], [true, true, true, false], 'the keys in the code');
          __t.q('chat-input').focus(); await __t.sleep(100); __t.is([__t.field(), __t.grey('x + 1'), __t.grey('x + 2')], [true, true, true], 'the keys in the field');""")
        s.ev("the painted line is seen in it, and which one", """
          await __t.ask('무엇?'); await __t.done(); await __t.until(() => __t.tour() === '0/2', 'the places');
          for (const [go, tour, line] of [[__t.next, '1/2', '    x + 1'], [__t.next, '2/2', '    x + 2'], [__t.prev, '1/2', '    x + 1']]) {
            go(); await __t.to(tour); __t.is([__t.paint(), __t.solid(), __t.grey(line.trim()), __t.about()], [line, [], true, ['main', 'src/lib.rs', [2, 8]]], tour);
          }""")
        s.snap("hand-paint.png")
        s.ev("what is found is the brightest, in a painted line too", """
          __t.main(); __cr.place('add_1('); __t.next(); await __t.to('2/2'); __t.key({ key: 'f', code: 'KeyF', metaKey: true });
          const f = await __t.until(() => document.querySelector('.code .cm-search input[name=search]'), 'the field'); f.value = 'x + 2'; f.dispatchEvent(new Event('change', { bubbles: true }));
          document.querySelector('.code .cm-search button[name=next]').click(); await __t.sleep(200); const m = document.querySelector('.code .cm-target .cm-searchMatch-selected'); __t.ok(m, 'not found in the painted line');
          const back = (e) => getComputedStyle(e).backgroundColor, over = [...m.querySelectorAll('*')].map(back).filter((c) => c !== 'rgba(0, 0, 0, 0)');
          __t.is([m.textContent, back(m), over], ['x + 2', 'rgb(138, 143, 58)', []], 'the found one');""")
        s.snap("hand-found.png")
        s.ev("the field closed", "__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('.code .cm-search input')); await __t.sleep(100); __t.is(__t.paint(), '    x + 2', 'painted');")
        disk(s, "a line comes in above the painted one", "    x + 2\n", "    let y = 0;\n    x + 2\n")
        s.ev("the paint stays with its line", "await __t.sleep(200); __t.is([__t.line('let y') !== undefined, __t.paint()], [true, '    x + 2'], 'painted');")
        # the pane that is read
        s.ev("the side pane", "await __cr.open('src/other.rs', 'name'); await __cr.open('src/lib.rs', 'name'); __cr.scrollTo(1); await __t.side(); __t.main();")
        drag(s, "select in the main pane", spot("add_2("), spot("x + 2", dx=60))
        s.ev("it is selected", "await __t.sleep(200); __t.is(__t.about(), ['main', 'src/lib.rs', [7, 9]], 'selected'); window.__w = __cr.shell().sideWidth;")
        edge = of("__t.mid(__t.q('side-edge'))")
        drag(s, "the width of the side pane", edge, [f"{edge[0]} - 40", edge[1]])
        s.ev("it is still the main one", "await __t.sleep(200); __t.ok(__cr.shell().sideWidth > window.__w, 'control: it is as wide as before'); __t.is(__t.about(), ['main', 'src/lib.rs', [7, 9]], 'after the drag'); await __t.ask('넓히고'); await __t.done();")
        drag(s, "select at the side", spot("add_2(", True), spot("x + 2", True, 60))
        s.ev("the side is read", "await __t.sleep(200); __t.is(__t.about(), ['side', 'src/docs.rs', [11, 12]], 'selected'); [...document.querySelectorAll('[data-testid=tabs] .close')].forEach((e) => (e.style.visibility = 'visible'));")
        press(s, "the × of a tab", of("__t.tab('src/other.rs', '.close')"))
        s.ev("it is still the side", "await __t.sleep(200); __t.ok(!__cr.shell().tabs.join().includes('other.rs'), 'control: the tab is there'); __t.is(__t.about(), ['side', 'src/docs.rs', [11, 12]], 'after the ×'); await __t.ask('닫고'); await __t.done(); await __t.away();")
        # what a jump selects
        s.ev("the name a jump came to goes along, and the place of the answer opens by itself", "await __t.jump(); __t.is(__t.about(), ['main', 'src/lib.rs', [2, 2]], 'the name'); await __t.ask('이 함수는?'); await __t.done(); await __t.to('1/2', 'src/other.rs:2');")
        s.ev("out of sight it does not, and in sight again it does; a place gone to by key takes its place", """
          await __t.jump(); const seen = []; for (const y of [150, 1]) { __cr.scrollTo(y); await __t.sleep(400); seen.push(__t.about()[2]); } __t.is(seen, [null, [2, 2]], 'far, near');
          __t.next(); await __t.to('2/2', 'src/lib.rs:102'); __t.is([__cr.lsp().selection, __t.about()], ['', ['main', 'src/lib.rs', null]], 'the name is left'); await __t.ask('여기는?'); await __t.done();""")
        # a file without text takes no keys
        s.ev("two tabs", "await __cr.open('data.txt', 'name'); await __cr.open('src/lib.rs', 'name'); await __t.side();")
        press(s, "read at the side", spot("add_3(", True))
        s.ev("the side", "await __t.sleep(200); __t.is(__t.about().slice(0, 2), ['side', 'src/docs.rs'], 'control');")
        press(s, "the tab of a binary file", of("__t.tab('data.txt', '.name')"))
        s.ev("the question is about it", "await __t.until(() => __cr.state().path === 'data.txt', 'the file'); await __t.sleep(200); __t.is([__cr.state().kind !== 'text', __t.about()], [true, ['main', 'data.txt', null]], 'the tab'); await __t.ask('이 파일은?'); await __t.done();")
        # a file on its way
        s.ev("a search", """
          await __cr.open('src/lib.rs', 'name'); __t.main(); __t.key({ key: 'f', code: 'KeyF', metaKey: true, shiftKey: true }); const f = await __t.until(() => document.querySelector('.bottom input'), 'the field');
          f.focus(); f.value = 'fn other'; f.dispatchEvent(new Event('input', { bubbles: true })); await __t.until(() => document.querySelector('.bottom .hit'), 'found'); await __t.sleep(100); __t.hold('other.rs');""")
        press(s, "what was found", of("__t.mid(document.querySelector('.bottom .hit'))"))
        press(s, "the side pane, meanwhile", spot("add_3(", True))
        s.ev("the file comes", "await __t.sleep(200); __t.ok(__cr.state().path === 'src/lib.rs', 'control: it is there already'); __t.go(); await __t.until(() => __cr.state().path === 'src/other.rs', 'the file'); await __t.sleep(300);")
        drag(s, "select at the side again", spot("add_2(", True), spot("x + 2", True, 60))
        s.ev("it is the side", "await __t.sleep(300); __t.is(__t.about(), ['side', 'src/docs.rs', [11, 12]], 'selected'); await __t.ask('고른 이것은?'); await __t.done(); await __t.away();")
        # what was selected goes from the file
        s.ev("a place far away", "await __cr.open('src/lib.rs', 'name'); __cr.scrollTo(1); __t.main(); await __t.ask('어디?'); await __t.done(); await __t.until(() => __t.tour() === '0/1', 'the place'); __t.main();")
        drag(s, "select what goes", spot("add_2("), spot("x + 2", dx=60))
        s.ev("it is selected", "await __t.sleep(200); __t.is(__t.about(), ['main', 'src/lib.rs', [7, 9]], 'selected');")
        disk(s, "it is gone", "pub fn add_2(x: u32) -> u32 {\n    let y = 0;\n    x + 2\n}\n", "")
        s.ev("the caret goes along to the place", "await __t.sleep(200); __t.is([__cr.lsp().selection, __t.about()[2]], ['', null], 'nothing is selected'); __t.next(); await __t.to('1/1', 'src/lib.rs:102');")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if got is None:
        return
    want = [("src/lib.rs", "2-8"), ("src/lib.rs", "7-9"), ("src/docs.rs", "11-12"), ("src/lib.rs", "2-2"), ("src/lib.rs", None), ("data.txt", None), ("src/docs.rs", "11-12"), ("src/lib.rs", None)]
    q = asked(d)
    for i, (path, sel) in enumerate(want):
        x = q[i] if i < len(q) else ""
        check(f'file: "{path}"' in x and (f"selected lines: {sel}" in x if sel else "selected lines" not in x), f"{d.name}: question {i + 1} is not about {path} {sel}: {x[:300]}")


# lines 14-53 are a comment, which is lower as prose; the function is 54-58
TALL = ("".join(f"const C{i}: u32 = {i};\n" for i in range(1, 13)) + "\n" + "".join(f"/// 짧은 줄 {i} 입니다.\n" for i in range(40))
        + "pub fn open(at: u32) -> u32 {\n    let a = at;\n    let b = a;\n    a + b\n}\n" + "".join(f"\nfn t{i}() {{}}\n" for i in range(70)))


READ = "use std::fmt;\n\n" + "".join(f"pub fn work_{i}(x: u32) -> u32 {{\n" + "".join(f"    let v{i}_{j} = x + {j};\n" for j in range(20)) + "    x\n}\n\n" for i in range(12))


def sight(scheme):
    """What is in sight: of a comment drawn as prose not its lines, and not what was before something opened."""
    repo = OUT / f"repo-sight-{scheme}"
    make_repo(repo, {"src/tall.rs": TALL, "src/calls.rs": "fn go() {\n    add_1(2);\n}\n", "src/read.rs": READ})
    f = repo / "src/tall.rs"
    ok = {"steps": [text("네.")]}
    d, url, p = start("sight", scheme, [{"steps": [reader("show", path="src/tall.rs", **{"from": 50, "to": 58})]}, {"steps": [text("src/tall.rs:50-52 그리고 src/tall.rs:54-58 입니다.")]}, ok, ok], repo=repo)
    first_mark = "document.querySelector('.code .cm-doc-toggle').getBoundingClientRect()"
    mark = [f"{first_mark}.left + 3", f"{first_mark}.top + 6"]
    try:
        s = begin("src/tall.rs")
        s.ev("asked with the function selected, and shown with some of its comment: the screen stays", HAND + """
          Object.assign(__t, {
            prose: () => document.querySelectorAll('.code .cm-doc-block').length,
            row: () => [...document.querySelectorAll('[data-testid=chat-place]')].pop()?.textContent.replace(/\\s+/g, ' ').trim(),
            top: () => document.querySelector('.code .cm-scroller').scrollTop,
            // the numbers of the lines one sees some of
            lines: () => {
              const sc = document.querySelector('.code .cm-scroller').getBoundingClientRect(), n = [...document.querySelectorAll('.code .cm-lineNumbers .cm-gutterElement')].filter((e) => { const r = e.getBoundingClientRect(); return r.height && r.bottom > sc.top + 1 && r.top < sc.bottom - 1; }).map((e) => Number(e.textContent.replace(/\\D/g, '')));
              return Math.min(...n) + '-' + Math.max(...n);
            },
            // the painted lines, and whether one sees all of each
            painted: () => { const sc = document.querySelector('.code .cm-scroller').getBoundingClientRect(); return [...document.querySelectorAll('.code .cm-target')].map((e) => { const r = e.getBoundingClientRect(); return [e.textContent.trim(), r.top >= sc.top && r.bottom <= sc.bottom]; }); },
          });
          const real = window.fetch, server = { lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }, items = [{ path: 'src/tall.rs', start: { line: 54, col: 7 }, end: { line: 54, col: 11 }, preview: '' }];
          window.fetch = async (u, o) => String(u).endsWith('/Definition') ? new Response(JSON.stringify({ value: { state: 'final', server, truncated: false, items } })) : real(u, o);
          __t.toggle(); await __t.sleep(200); __t.q('chat-notice').querySelector('button').click(); __t.main(); __cr.selectRange('pub fn open', 'a + b'); await __t.sleep(200);
          __t.is(__t.prose(), 1, 'control: the comment is prose'); const y = __t.top(), was = __cr.lsp().selection, at = __t.line('pub fn open').getBoundingClientRect().top;
          await __t.ask('이 함수는?'); await __t.done(); await __t.sleep(400);
          __t.is([__t.top(), __t.line('pub fn open').getBoundingClientRect().top, __t.prose(), __cr.lsp().selection, __t.paint()], [y, at, 1, was, ''], 'it moved');
          __t.is([__t.tour(), __t.row()], ['0/1', '보인 자리 src/tall.rs:50-58'], 'the row');""")
        s.snap("sight-kept.png")
        s.ev("ask for places in the comment", "__cr.place('const C3'); await __t.ask('어디?'); await __t.done(); await __t.until(() => __t.tour() === '0/2', 'the places'); await __t.sleep(150); __t.is(__t.prose(), 1, 'control: prose');")
        cite = "__t.mid([...document.querySelectorAll('.cite.ok')].find((e) => e.textContent === 'src/tall.rs:50-52'))"
        s.append({"label": "a press on one", "mouse": [["down", f"({cite})[0]", f"({cite})[1]"], ["up", f"({cite})[0]", f"({cite})[1]"]]})
        s.ev("its lines are painted, and seen", "await __t.to('1/2'); await __t.sleep(300); __t.is(__t.painted(), [36, 37, 38].map((i) => [`/// 짧은 줄 ${i} 입니다.`, true]), 'painted');")
        s.snap("sight-pressed.png")
        # two places at once
        s.ev("the function", "__t.next(); await __t.to('2/2'); await __t.sleep(200); __t.is(__t.painted().length, 5, 'control'); window.__lines = __cr.state().docLines;")
        edit = f"import pathlib; p = pathlib.Path('{f}'); t = p.read_text(); p.write_text(t.replace('let a = at;', 'let a = at;\\n    new_a();').replace('    a + b', '    new_b();\\n    a - b'))"
        s.append({"label": "two lines come in and a word changes, at once", "sh": f'python3 -c "{edit}"'})
        s.wait("on screen", "__cr.state().docLines === window.__lines + 2")
        s.ev("the paint is on the lines it was on", "await __t.sleep(200); __t.ok(__t.line('new_a') && __t.line('new_b'), 'control: they are there'); __t.is(__t.painted().map((x) => x[0]), ['pub fn open(at: u32) -> u32 {', 'let a = at;', 'let b = a;', 'a - b', '}'], 'painted');")
        s.snap("sight-changed.png")
        # what is in sight after ¶
        s.ev("a jump to the name under the comment", """
          await __cr.open('src/calls.rs'); await __t.sleep(150); __t.main(); __cr.place('add_1('); await __t.sleep(100); __t.key({ key: 'b', code: 'KeyB', metaKey: true });
          await __t.until(() => __cr.state().path === 'src/tall.rs' && __cr.lsp().selection === 'open', 'the definition'); await __t.sleep(400);
          __t.is([__t.prose(), __t.about()], [1, ['main', 'src/tall.rs', [54, 54]]], 'control: the name goes along');""")
        s.append({"label": "the mark of the comment", "mouse": [["down", *mark], ["up", *mark]]})
        s.ev("the name is out of sight, and does not go along; the lines are those on screen", """
          await __t.sleep(500); __t.is([__t.prose(), __cr.lsp().selection, __t.about()], [0, 'open', ['main', 'src/tall.rs', null]], 'after the mark');
          const lines = __t.lines(); __t.ok(__t.chips().includes('보이는 ' + lines + '줄'), lines + ' and ' + __t.chips()); await __t.ask('지금 보이는 것은?'); await __t.done(); return lines;""", "open")
        s.append({"label": "the mark again", "mouse": [["down", *mark], ["up", *mark]]})
        s.ev("in sight again, it goes along", "await __t.sleep(500); __t.is([__t.prose(), __t.about()], [1, ['main', 'src/tall.rs', [54, 54]]], 'closed'); await __t.ask('이 이름은?'); await __t.done();")
        # a function that is read from its first line, which a press on its row at the top brought there
        s.ev("the function read", """
          await __cr.open('src/read.rs'); await __t.sleep(300); __cr.scrollTo(159);
          const row = await __t.until(() => [...document.querySelectorAll('.code .cm-sticky-row')].find((e) => e.textContent.includes('work_6')), 'the row, at ' + JSON.stringify([__cr.state().path, __cr.state().line, __cr.state().docLines])), r = row.getBoundingClientRect(); window.__fn = row.textContent.match(/pub fn work_\\d+/)[0]; __t.mouse(row, 'mousedown', r.left + 80, r.top + 5); __t.mouse(row, 'mouseup', r.left + 80, r.top + 5);
          window.__at = () => { const sc = document.querySelector('.code .cm-scroller').getBoundingClientRect(), l = [...document.querySelectorAll('.code .cm-content > .cm-line')].find((e) => e.getBoundingClientRect().bottom > sc.top + 9); return [l.textContent.split('(')[0], Math.round(l.getBoundingClientRect().top - sc.top)]; };
          await __t.until(() => __at()[0] === __fn, 'the function at the top'); await __t.sleep(900); window.__was = __at(); __t.is([__was[0], Math.abs(__was[1]) < 9], [__fn, true], 'control: at the top'); window.__lines = __cr.state().docLines; return __fn;""", "read")
        edit = f"import pathlib, re; p = pathlib.Path('{repo / 'src/read.rs'}'); t = p.read_text().replace('use std::fmt;', 'use std::fmt;\\nuse std::io;'); i = t.index('pub fn work_6('); p.write_text(t[:i] + 'pub fn fresh() {{\\n' + '    fresh();\\n' * 24 + '}}\\n\\n' + t[i:])"
        s.append({"label": "a line comes in far above, and a function right above it, at once", "sh": f'python3 -c "{edit}"'})
        s.wait("they are there", "__cr.state().docLines === window.__lines + 28")
        s.ev("it is read where it was", "await __t.sleep(1000); __t.is(__at(), __was, 'the line at the top');")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if not got:
        return
    check(got["read"] == "pub fn work_6", f"{d.name}: another function was read, {got['read']}")
    q = asked(d)
    check(len(q) == 4 and f"lines on screen: {got['open']}\n" in q[2] and "selected lines" not in q[2] and "selected lines: 54-54" in q[3], f"{d.name}: {got} {q[2:]}")


def unanswered(scheme):
    """Nobody trusted the folder: the question to the language server got no answer, which is not an answer that finds nothing."""
    d, url, p = start("unanswered", scheme, [{"steps": [tool("Read", file_path="$REPO/src/lib.rs"), reader("lookup", what="callers", path="src/lib.rs", line=2, name="add_1"), text("모릅니다.")]}])
    try:
        s = begin()
        s.ev("ask", """
          __t.toggle(); await __t.sleep(100); await __t.ask('누가 부르나요?'); await __t.done(); await __t.sleep(200); __t.q('chat-tools').open = true;
          return { trusted: __cr.lsp().trusted, line: document.querySelector('[data-testid=chat-tools] summary').textContent, why: __t.text('chat-unanswered'), told: __t.text('chat-told') };""", "a")
        s.snap("unanswered.png")
        got = drive(d, url, scheme, s)
    finally:
        p.kill()
    if got:
        check(got["a"] == {"trusted": False, "line": "읽음 1 · 답 못 함 1", "why": "답하지 못함: 신뢰하지 않은 폴더", "told": None}, f"{d.name}: {got['a']}")


def lookup(scheme):
    """The one scenario with a real language server (ty): the files whose lines went out are named under the call."""
    repo = OUT / f"repo-lookup-{scheme}"
    make_repo(repo, {"py/a.py": "def parse(x):\n    return x\n", "py/b.py": "from a import parse\n\nprint(parse(1))\n"})
    d, url, p = start("lookup", scheme, [{"steps": [reader("lookup", what="references", path="py/a.py", line=1, name="parse"), text("py/b.py:3 입니다.")]}], repo=repo, servers=True)
    try:
        s = begin("py/a.py")
        s.ev("trust", MORE + "await __t.trust();")
        s.wait("the language server", "['ready', 'unknown'].includes(__cr.lsp().langs.python)", 30000)
        s.ev("ask", """
          __t.toggle(); await __t.sleep(100); await __t.ask('누가 쓰나요?'); await __t.done(25000); await __t.sleep(200); __t.q('chat-tools').open = true;
          return { line: document.querySelector('[data-testid=chat-tools] summary').textContent, told: __t.text('chat-told'), tool: document.querySelector('.tool').textContent.replace(/\\s+/g, ' ').trim() };""", "a")
        s.snap("lookup.png")
        got = drive(d, url, scheme, s)
    finally:
        p.terminate()
        p.wait()
    if got:
        a = got["a"]
        check(a["line"] == "사용처 1" and "py/b.py" in (a["told"] or "") and a["tool"] == "사용처 parse · py/a.py:1", f"{d.name}: {a}")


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
    jobs = [(f, s) for f in [talk, pressed, walk, shown, kept, hand, sight, unanswered, problems, draw, resume] + ([older] if BASE else []) for s in ("http", "wails")] + [(bound, "wails"), (lookup, "http")]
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

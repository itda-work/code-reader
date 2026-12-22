"""Run by tools/e2e/changes.sh <out>: read a change to its end, by keyboard.

Three goes of an agent with a commit in the middle and a change taken back
(brief 3a, tests 13, 17 and 18), the app killed and started again in between,
and a folder with 5,001 changed files (test 14). A run in a narrow window has
names that do not fit, files that come and go, and no base to start from. The
last one is short and at wails://, through the calls the app itself makes (no __cr there).
"""
import json
import os
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import changes_fixture as fixture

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


def run(name: str, steps: Steps, repo: Path, data: str, wails=False, size="1280x800"):
    """Start the app's core, drive the screen, and kill the core as a crash would."""
    d = out / data
    d.mkdir(exist_ok=True)
    f = d / "settings.json"
    if not f.exists():
        # no language server: this is about git and the parser in the screen
        none = {"command": "/nonexistent/server"}
        f.write_text(json.dumps({"version": 1, "languageServers": {"rust": none, "python": none}}))
    (out / f"{name}.json").write_text(json.dumps(steps, ensure_ascii=False, indent=1))
    log = out / f"{name}.log"
    with open(log, "w") as w:  # there before the first look at it
        p = subprocess.Popen([out / "harness", "-confirm", "yes", "-dist", root / "frontend/dist", "-data", d, *(["-wails", os.environ["CHANGES_WAILS"]] if wails else []), repo], stdout=w, stderr=w)
        try:
            url = ""
            for _ in range(200):
                url = next((x[10:].strip() for x in log.read_text().splitlines() if x.startswith("listening ")), "")
                if url:
                    break
                time.sleep(0.05)
            r = subprocess.run([out / "drive", url + ("" if wails else "?harness=1"), out / f"{name}.json", "-scheme", "wails" if wails else "http", "-scale", "2", "-size", size, "-out", out],
                               capture_output=True, text=True)
        finally:
            p.kill()
            p.wait()
    (out / f"{name}.result.json").write_text(r.stdout)
    res = json.loads(r.stdout) if r.stdout else {"ok": False, "error": r.stderr, "saved": {}}
    check(res["ok"], f"{name}: {res.get('error')}")
    return res["saved"]


CHECK_TEXT = """
__t.ok(window.__pwned === undefined, 'a script ran');
__t.ok(!document.querySelector('.app img, .app script, .app .change .text b, .app .commit .subject img'), 'markup became an element');
"""


def reading():
    repo = out / "repo"
    fixture.first(repo)
    s = begin()
    s.ev("the code, before the inbox was ever open", "await __cr.open('src/pot.rs'); await __t.sleep(600); return true")
    s.snap("0-closed.png")

    s.key("open the inbox", "cmd+0")
    s.wait("it asks for trust", "__t.c().state === 'untrusted' && __t.text('change-untrusted')")
    s.ev("no git object was read", "__t.ok(await __t.starts() === 0, 'git'); return [__t.text('change-untrusted'), __t.c().items]", "untrusted")
    s.snap("1-untrusted.png")
    s.ev("trust", "document.querySelector('[data-testid=change-untrusted] button').click(); return true")
    s.wait("all is split", "__t.still()", 20000)
    s.ev("the list", "return __t.c()", "list")
    s.snap("2-list.png")

    # hostile text (17)
    s.ev("control: as HTML the path would be an element",
         f"const t = document.createElement('template'); t.innerHTML = {json.dumps(fixture.EVIL)}; __t.ok(t.content.querySelector('img'), 'control'); "
         f"const n = [...document.querySelectorAll('.inbox .row.file .name')].map((x) => x.textContent).find((x) => x.includes('<img')); __t.ok(n === {json.dumps('docs/' + fixture.EVIL + '.md')}, 'the path is drawn as it is: ' + n); " + CHECK_TEXT + "return n", "evilPath")
    s.key("to the declaration whose name is markup", "ArrowDown", "__t.at('Tag<') && __t.at('fn say')")
    s.ev("it is text", CHECK_TEXT + "const t = document.querySelector('.change .title').textContent; __t.ok(t.includes('<img src=x'), t); return [t, __t.c().pane.lines]", "evilName")
    s.key("to the file whose text is markup", "ArrowDown", "__t.c().pane?.path.includes('<img') && __t.c().pane.key !== null")
    s.wait("drawn", "document.querySelector('.change .line')")
    s.ev("it is text, and the sign that turns text around is seen",
         CHECK_TEXT + "const t = document.querySelector('.change .lines').textContent; __t.ok(t.includes('<script>') && t.includes('•202e'), t); return t", "evilText")
    s.snap("3-hostile.png")
    s.key("to the link", "ArrowDown", "__t.c().pane?.path === 'docs/latest' && __t.c().pane.key !== null")
    s.wait("drawn", "document.querySelector('.change dl')")
    s.ev("only where it points", "const t = document.querySelector('.change dl').textContent; __t.ok(t.includes('링크 → notes.md') && t.includes('링크 → ../../outside.txt'), t); return t", "link")
    s.snap("4-link.png")
    s.ev("the commits", "document.querySelector('[data-testid=change-base]').click(); return true")
    s.wait("listed", "document.querySelectorAll('.commit').length === 2")
    s.ev("their words are text", CHECK_TEXT + "const t = document.querySelector('.commit').textContent; __t.ok(t.includes('<img src=x') && t.includes('A &amp; B') && document.querySelectorAll('.commit')[0].querySelectorAll('b').length === 1, t); return t", "commit")
    s.snap("5-commits.png")
    s.key("menu away", "Escape", "!document.querySelector('.commit')", 1)

    # the first go: only the pot is read
    s.key("to the top of the list", "Home")
    s.key("mark until the pot is read", "cmd+Enter", "!__t.c().items.some((i) => /^unread src.pot.rs/.test(i))", 30)
    s.ev("read", "return [__t.c().counts, __t.rows()]", "pot")
    s.key("the last one back", "cmd+0", "!__t.c().open", 1)
    s.key("the inbox again", "cmd+0", "__t.still()", 1)
    s.key("to a read one", "ArrowUp", "__t.at('fn fill')")
    s.key("its mark back", "cmd+shift+Enter")
    s.wait("not read", "__t.row('unread', 'fn fill')")
    s.key("and read again", "cmd+Enter")
    s.wait("read", "__t.row('read', 'fn fill')")
    s.key("to the declaration taken out", "ArrowUp", "__t.at('fn is_cold')")
    s.wait("its old lines", "(__t.c().pane?.lines ?? []).length > 3")
    s.ev("all of them old", "const l = __t.c().pane.lines; __t.ok(l.every((x) => x.startsWith('o ')), 'lines'); return l", "removed")
    s.snap("6-removed.png")

    # the second go: a commit, and the base stays (13)
    s.ev("before the commit", "window.__was = [__t.c().base, __t.rows().length]; return __was", "before")
    s.agent("second")
    s.wait("one is open again", "__t.row('again', 'fn fill') && __t.text('change-ahead') === '기준 뒤 커밋 1개' && __t.still()", save="msAgain")
    s.ev("nothing else moved", "const c = __t.c(); __t.ok(c.base === __was[0] && __t.rows().length === __was[1], 'was ' + JSON.stringify(__was)); return [c.counts, __t.rows()]", "again")
    s.key("to it", "alt+cmd+ArrowUp", "__t.at('fn fill')")
    s.snap("7-again.png")
    s.key("open it in the code", "Enter", "!__t.c().pane && __cr.state().path === 'src/pot.rs' && document.activeElement.closest('.cm-editor')", 1)
    s.ev("at the line that changed", "await __t.sleep(100); const t = __cr.lineText(__cr.lsp().caret.line); __t.ok(t.includes('n >= MAX'), t); return t", "place")
    s.key("without the pane the key marks nothing", "cmd+Enter", "__t.c().pane", 1)
    s.ev("still open", "__t.ok(__t.row('again', 'fn fill'), 'marked unseen'); return true")
    s.key("esc: to the code", "Escape", "!__t.c().pane && document.activeElement.closest('.cm-editor')", 1)
    s.key("to the inbox", "cmd+0", "document.activeElement.closest('.inbox')", 1)
    s.key("and closed", "cmd+0", "!__t.c().open", 1)
    s.ev("the tree is back", "await __t.sleep(500); return !!document.querySelector('.tree')", "tree")
    one = run("run1", s, repo, "data")

    # the app starts again: base and marks are there; without them all would be empty
    s = begin()
    look = "await __t.sleep(600); document.querySelector('.cm-content').focus(); await __t.sleep(100); return true"
    s.ev("the code, before the inbox was open", "await __cr.open('src/pot.rs'); " + look)
    s.snap("closed-before.png")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.ev("the list", "return __t.c()", "list")
    s.key("a change is on screen", "F7", "__t.c().pane", 1)
    s.snap("closed-control.png")
    s.key("esc", "Escape", "!__t.c().pane", 1)
    s.key("to the inbox", "cmd+0", "document.activeElement.closest('.inbox')", 1)
    s.key("and closed", "cmd+0", "!__t.c().open", 1)
    s.ev("the code again", look)
    s.snap("closed-after.png")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    head = fixture.git(repo, "rev-parse", "HEAD")
    s.ev("control: from HEAD there is nothing", f"await __t.api('RecentCommits'); const r = await __t.api('Changes', '{head}'); __t.ok(r.value.state === 'ok', JSON.stringify(r)); return r.value.files.length", "fromHead")
    s.agent("third")
    s.wait("taken back, gone, and new",
           "__t.row('reverted', 'fn brew') && __t.row('gone', 'fn left') && __t.row('unread', 'fn late') && __t.c().items.includes('arrived') && __t.still()", save="msThird")
    s.ev("the list now", "return [__t.c().counts, __t.rows()]", "third")
    s.snap("8-third.png")
    s.key("read to the end", "cmd+Enter", "__t.c().allRead", 60)
    s.ev("it says so", "await __t.sleep(100); __t.ok(__t.text('change-all-read') === '모두 읽었습니다', 'words'); return [__t.c().counts, __t.rows()]", "end")
    s.snap("9-all-read.png")
    s.append({"label": "one more change", "sh": f"printf 'pub fn late() -> u32 {{\\n    2\\n}}\\n' > '{repo}/src/aaa.rs'"})
    s.wait("and it is not said any more", "__t.row('again', 'fn late') && !__t.c().allRead && __t.text('change-all-read') === null")
    two = run("run2", s, repo, "data")

    if not bad:
        check(two["list"]["base"] == one["before"][0], f"the base after a restart: {two['list']['base']}")
        check(two["list"]["counts"] == one["again"][0], f"the marks after a restart: {two['list']['counts']} was {one['again'][0]}")
        shots = [(out / f"closed-{n}.png").read_bytes() for n in ("before", "after", "control")]
        check(shots[0] == shots[1], "the closed screen is not as it was (closed-before.png, closed-after.png)")
        check(shots[0] != shots[2], "control: the pane does not show in a picture")
        check(two["fromHead"] == 0, f"control: {two['fromHead']} files from HEAD")
    return {"run1": one, "run2": two}


def many():
    """5,001 changed files: one is left out, and that is said (14)."""
    repo = out / "many"
    fixture.many(repo, 5001)
    s = begin()
    s.ev("trust", "const r = await __t.api('SetTrust', true); return r.error ?? null", "trust")
    s.key("open the inbox", "cmd+0")
    s.wait("the first files are split", "__t.c().state === 'ok' && !__t.c().scanning && __t.c().counts.waiting === 4700", 30000, "msSplit")
    s.ev("what it says", "const c = __t.c(); __t.ok(c.counts.skipped === 1 && !c.allRead && __t.text('change-all-read') === null, 'counts'); return [c.counts, __t.text('change-counts')]", "many")
    s.snap("10-many.png")
    return run("many", s, repo, "data-many")


def awkward():
    """What a reader met: the keys after the code, long names, new folders, no base."""
    repo = out / "awkward"
    fixture.awkward(repo)
    focus = "document.activeElement?.closest('.inbox .list')"
    in_code = "!__t.c().pane && document.activeElement?.closest('.cm-editor')"
    s = begin()
    s.ev("trust, and what is in sight of a name", """
const r = await __t.api('SetTrust', true);
__t.whole = (n) => { const b = n.getBoundingClientRect(), p = n.parentElement.getBoundingClientRect(); return n.scrollWidth <= n.clientWidth + 1 && b.width > 0 && b.left >= p.left && b.right <= p.right + 1; };
return r.error ?? null""")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)

    s.key("to the built file", "cmd+Enter", "__t.c().pane?.path === 'dist/app.js' && document.querySelector('.change .line .cut')", 1)
    s.ev("few elements, and it says what is left out",
         "const n = document.querySelectorAll('.change .line *').length, t = document.querySelector('.change').textContent; "
         "__t.ok(n < 4000 && t.includes('앞의 10,000자까지만 보입니다') && t.includes('자는 그리지 않았습니다'), n); return n", "elements")
    s.snap("12-one-line.png")
    s.key("to a long name", "F7", "__t.at('calculate_the_closing')")
    s.ev("the end of each name is in sight, the start gives way", """
const ends = [...document.querySelectorAll('.inbox .name .end')], t = document.querySelector('.change .title');
__t.ok(ends.length > 6 && ends.every(__t.whole), 'an end is cut: ' + ends.filter((n) => !__t.whole(n)).map((n) => n.textContent));
__t.ok(__t.whole(t.querySelector('.end')), 'the header cuts the name');
// what the eye gets of a name: its beginning as far as there is room, and its end
const eye = (n) => { const h = n.querySelector('.head'), cs = getComputedStyle(h), c = document.createElement('canvas').getContext('2d'); c.font = cs.font;
  let s = h.textContent; if (h.scrollWidth > h.clientWidth) while (s && c.measureText(s + '…').width > h.clientWidth) s = s.slice(0, -1); return s + '…' + n.querySelector('.end').textContent; };
const seen = [...document.querySelectorAll('.inbox .name')].filter((n) => n.title.includes('calculate_')).map(eye);
__t.ok(seen.length === 6 && new Set(seen).size === 6, 'two rows look the same: ' + seen);
const dirs = [...document.querySelectorAll('.inbox .name .dir')];
__t.ok(dirs.length && dirs.every((n) => n.scrollWidth > n.clientWidth || __t.whole(n.parentElement.querySelector('.end'))), 'control');
__t.ok(dirs.some((n) => n.scrollWidth > n.clientWidth), 'control: nothing had to give way');
__t.ok(t.title.startsWith('services/payments/') && t.title.includes('fn calculate_the_closing_window_of_'), t.title);
return [seen, t.title]""", "names")
    s.snap("13-long-names.png")

    s.key("to the long function", "F7", "__t.at('fn big')")
    s.key("to its code", "Enter", in_code, 1)
    top = "document.querySelector('.change .body').scrollTop"
    for i, key in enumerate(("cmd+Enter", "F7", "alt+cmd+ArrowDown")):
        s.key(f"back with {key}: the same change, not the next", key, f"__t.at('fn big') && {focus}", 1)
        s.ev("nothing was marked", "__t.ok(__t.row('unread', 'fn big'), 'marked'); return true")
        s.ev("from the top", f"{top[:-10]}.scrollTop = 0; return true")
        s.key("Space turns the page", " ", f"{top} > 100", 1)
        s.key("Enter goes to the code", "Enter", in_code, 1)
    s.key("back in the list, without the pane", "cmd+0", f"!__t.c().pane && {focus}", 1)
    s.key("Enter shows the change", "Enter", f"__t.at('fn big') && {focus}", 1)
    s.key("and Enter again its code", "Enter", in_code, 1)
    s.key("back once more", "cmd+Enter", f"__t.at('fn big') && {focus}", 1)

    s.append({"sleep": 500})
    s.ev("texts parsed so far", "window.__n = __t.c().pane.parsed; __t.ok(__n > 0, 'control'); return __n")
    s.append({"label": "another file", "sh": f"mkdir '{repo}/src/new' && printf 'fn other() {{}}\\n' > '{repo}/src/other.rs'"})
    s.wait("it is there", "__t.row('unread', 'fn other') && __t.still()")
    s.append({"sleep": 500})
    s.ev("the change on screen was not parsed again", "const n = __t.c().pane.parsed; __t.ok(n === __n, n + ' was ' + __n); return n", "parsed")
    s.append({"label": "control: its own file", "sh": f"printf '// more\\n' >> '{repo}/src/big.rs'"})
    s.wait("parsed again", "__t.c().pane?.parsed > __n && __t.still()")

    s.append({"label": "a byte order mark next to its other changes", "sh": f"python3 -c \"p='{repo}/src/big.rs'; b=open(p,'rb').read(); open(p,'wb').write(b'\\xef\\xbb\\xbf'+b)\""})
    s.wait("is a row of the file", "__t.c().items.includes('unread src/big.rs › 파일 전체') && __t.still()")

    # the folder has been there, and empty, for longer than the watch waits
    s.append({"sleep": 2500})
    s.append({"label": "a file in the folder that was empty", "sh": f"printf 'fn born() {{ 1 }}\\n' > '{repo}/src/new/b.rs'"})
    s.wait("it is seen", "__t.row('unread', 'fn born') && __t.still()", save="msBorn")
    s.key("to it", "F7", "__t.at('fn born')")
    s.key("read", "cmd+Enter", "__t.row('read', 'fn born')", 1)
    s.append({"label": "it is deleted", "sh": f"python3 -c \"import os; os.remove('{repo}/src/new/b.rs')\""})
    s.wait("and that is said", "__t.row('gone', 'fn born') && __t.still() && !__t.c().allRead")
    s.key("closed", "cmd+0", "!__t.c().open", 1)
    s.key("open again", "cmd+0", "__t.still()", 1)
    s.ev("it is said still", "__t.ok(__t.row('gone', 'fn born'), 'lost'); return __t.rows()", "gone")
    s.key("to it", "F7", "__t.at('fn born')")
    s.snap("14-gone.png")
    one = run("awkward1", s, repo, "data-awkward", size="1000x600")

    def start_without(name: str, picture: str):
        s = begin()
        s.key("open the inbox", "cmd+0")
        s.wait("there is no base", "__t.c().state === 'noBase' && __t.text('change-nobase')")
        s.ev("nothing is called read or unchanged", "__t.ok(!__t.c().allRead && !__t.c().items.length && __t.text('change-counts') === null, 'counts'); return __t.text('change-nobase')", "words")
        s.key("a key says what to do", "cmd+Enter", "document.body.textContent.includes('기준을 먼저 고르세요')", 1)
        s.snap(picture)
        s.ev("choose", "document.querySelector('[data-testid=change-nobase] button').click(); return true")
        s.wait("the commits", "document.querySelectorAll('.commit').length === 1")
        s.key("the first", "Enter", f"__t.c().state === 'ok' && __t.still() && {focus}", 1)
        s.ev("the changes are back", "__t.ok(__t.row('unread', 'fn big'), 'rows'); return __t.c().counts", "counts")
        return run(name, s, repo, "data-awkward", size="1000x600")

    marks = next((out / "data-awkward/read").glob("*.json"))
    stored = json.loads(marks.read_text())
    marks.write_text(json.dumps({**stored, "base": "0" * 40}))
    lost = start_without("awkward2", "15-no-base.png")
    # choosing stored the marks again, under the same name
    marks.write_text(marks.read_text()[:-9])
    broken = start_without("awkward3", "16-broken-marks.png")
    return {"awkward": one, "lostBase": lost, "brokenMarks": broken}


def bound():
    """The seven calls and the event as the app makes them."""
    repo = out / "bound"
    fixture.start(repo, {"a.rs": "fn one() {}\n\nfn two() {}\n"})
    fixture.put(repo, {"a.rs": "fn one() { 1 }\n\nfn two() { 2 }\n"})
    states = "[...document.querySelectorAll('.inbox .row[data-key]')].map((x) => x.dataset.state).join()"
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1' && !!window.go?.main?.App?.Changes && !window.__cr && !!document.querySelector('.side')", 20000)
    s.append({"sleep": 500})
    s.key("open the inbox", "cmd+0", "document.querySelector('[data-testid=change-untrusted] button')", 1)
    s.ev("trust", "document.querySelector('[data-testid=change-untrusted] button').click(); return true")
    s.wait("the rows", f"{states} === 'unread,unread'")
    s.key("the first", "cmd+Enter", "document.querySelector('.change .line.new')", 1)
    s.key("read it", "cmd+Enter", f"{states} === 'read,unread'", 1)
    s.append({"label": "it is changed", "sh": f"printf 'fn one() {{ 3 }}\\n\\nfn two() {{ 2 }}\\n' > '{repo}/a.rs'"})
    s.wait("open again", f"{states} === 'again,unread'")
    s.append({"sleep": 800})
    s.key("to the end", "cmd+Enter", "document.querySelector('[data-testid=change-all-read]')", 10)
    s.ev("the commits", "document.querySelector('[data-testid=change-base]').click(); return true")
    s.wait("listed", "document.querySelectorAll('.commit').length === 1")
    s.key("start again from here", "Enter", f"!document.querySelector('.commit') && {states} === 'read,read'", 1)
    s.snap("11-bound.png")
    return run("bound", s, repo, "data-bound", wails=True)


with ThreadPoolExecutor() as pool:
    a, b, c, d = pool.submit(reading), pool.submit(many), pool.submit(bound), pool.submit(awkward)
    saved = {**a.result(), **d.result(), "many": b.result(), "bound": c.result()}
print(json.dumps(saved, ensure_ascii=False, indent=1))
sys.exit(1 if bad else 0)

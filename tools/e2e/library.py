"""Run by tools/e2e/library.sh <out> [names…]: what the screen shows of the
answers of the real language servers and of cargo check (1 f).

shell.py has the same screen with answers made up in the page; here none is.
Each run has a folder, a data folder and a home of its own.
"""
import glob
import hashlib
import json
import os
import shutil
import subprocess
import sys
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import library_fixture as fixture
from changes_lib import SCREEN, Steps, bad, check, out, run

only = sys.argv[2:]
home = Path.home()
GIVEN = {"typescript": "CODE_READER_TEST_TSC", "svelte": "CODE_READER_TEST_SVELTESERVER"}
PROGRAM = {"rust": "rust-analyzer", "go": "gopls", "python": "ty"}
FONT = "DroidSansMonoSlashed.ttf"


def server(lang: str) -> str:
    """The program of a language's server, "" when there is none here."""
    if lang in GIVEN:
        return os.environ.get(GIVEN[lang], "")
    more = [str(home / d) for d in (".local/bin", "go/bin", ".cargo/bin")]
    return shutil.which(PROGRAM[lang], path=os.pathsep.join([os.environ["PATH"], "/opt/homebrew/bin", "/usr/local/bin", *more])) or ""


def font() -> str:
    """The code's font. The core looks for it below its home folder, which here is another one."""
    places = [*glob.glob(f"/Applications/PyCharm*.app/Contents/jbr/Contents/Home/lib/fonts/{FONT}"), str(home / "Library/Fonts" / FONT), f"/Library/Fonts/{FONT}"]
    return next((p for p in places if Path(p).exists()), "")


PAGE = SCREEN.rsplit("return true", 1)[0] + r"""
window.__l = {
  box: () => document.querySelector('[data-testid=hover]'),
  said: () => document.querySelector('[data-testid=verdict]')?.textContent.trim() ?? '',
  band: () => document.querySelector('[data-testid=outside-band]')?.textContent ?? '',
  // the pointer comes to the n-th place of a text in the code and rests there
  rest: async (text, n = 0) => {
    const at = __cr.coordsOf(text, n), to = document.elementFromPoint(at.x, at.y);
    for (const dx of [-2, 0]) to.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: at.x + dx, clientY: at.y }));
  },
  away: () => document.querySelector('.code .cm-content').dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 5, clientY: 5 })),
  // the caret on the n-th place of a text, with the keys in the code
  caret: (text, n = 0) => { const at = __cr.place(text, n); document.querySelector('.code .cm-content').focus(); return at; },
  // how many lines the place of the last jump is below the top: six, more with prose above it, in the middle (16) only when it would not be on screen
  below: () => {
    const line = document.querySelector('.code .cm-line').getBoundingClientRect().height;
    return Math.round((document.querySelector('.code .cm-target').getBoundingClientRect().top - document.querySelector('.code .cm-scroller').getBoundingClientRect().top) / line);
  },
  uses: () => __cr.overlays().uses.map((u) => `${u.line} ${u.text}`),
  marked: (kind) => [...document.querySelectorAll('.code .cm-problem-' + kind)].map((e) => e.textContent).join(''),
};
return true
"""


def begin() -> Steps:
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1' && __cr.state().listing > 0", 20000)
    s.ev("helpers", PAGE)
    return s


def name(s: Steps, path: str):
    """⌘P, the name, ⏎."""
    s.key("quick open", "cmd+p", "__cr.shell().quick === 'open'", 1)
    s.ev(f"type {path}", f"__s.type({json.dumps(path)}); return true")
    s.key("open it", "Enter", f"__cr.state().path === {json.dumps(path)}", 1)


def trust(s: Steps, *langs: str):
    s.ev("nothing runs before trust", "__s.ok(Object.values(__cr.lsp().langs).every((x) => x === 'untrusted'), __cr.lsp()); __s.is(__l.said(), '검사 안 함 (신뢰 안 함)', 'errors'); return true")
    s.ev("trust", "document.querySelector('[data-testid=trust-on]').click(); return true")
    for lang in langs:
        s.wait(f"{lang} is ready", f"__cr.lsp().langs.{lang} === 'ready'", 90000)


def children(pid: int) -> dict[int, str]:
    """What the core started, and what that started: pid to command."""
    of: dict[int, list[tuple[int, str]]] = {}
    for line in subprocess.run(["ps", "-axo", "pid=,ppid=,command="], capture_output=True, text=True).stdout.splitlines():
        p, pp, cmd = line.split(None, 2)
        of.setdefault(int(pp), []).append((int(p), cmd))
    got, todo = {}, [pid]
    while todo:
        for p, cmd in of.get(todo.pop(), []):
            got[p] = cmd
            todo.append(p)
    return got


def alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False


def tree(repo: Path) -> dict[str, str]:
    return {str(p.relative_to(repo)): hashlib.sha256(p.read_bytes()).hexdigest() for p in repo.rglob("*") if p.is_file()}


def go(what: str, s: Steps, repo: Path, langs: tuple[str, ...], edits=False) -> dict:
    """Run the steps with the servers of these languages and no others."""
    h = out / f"{what}-home"
    h.mkdir(exist_ok=True)
    servers = {lang: {"command": server(lang) if lang in langs else "/nonexistent/server"} for lang in (*PROGRAM, *GIVEN)}
    before, started = tree(repo), {}

    def follow(pid: int):
        # all the while: a run that ends with trust taken back has stopped its servers
        def look():
            while (now := children(pid)) or not started:
                started.update({p: c for p, c in now.items() if not (c.startswith("(") and p in started)})  # (name): it is ending
                time.sleep(0.3)
                if not alive(pid):
                    return
        threading.Thread(target=look, daemon=True).start()

    got = run(what, s, repo, f"data-{what}", settings={"languageServers": servers, "typography": {"fontPath": font()}},
              env={"HOME": str(h), "RUSTUP_HOME": os.environ.get("RUSTUP_HOME", str(home / ".rustup"))}, started=follow)
    (out / f"{what}-started.txt").write_text("\n".join(started.values()))
    after = tree(repo)
    check(set(before) == set(after), f"{what}: files came or went in the folder: {sorted(set(before) ^ set(after))[:5]}")
    check(edits or before == after, f"{what}: the folder changed: {[p for p in before if after.get(p) != before[p]][:5]}")
    check(started, f"{what}: control: no server was seen running")
    for _ in range(50):
        now = {p: c for p, c in children(1).items() if started.get(p) == c}
        if not now:
            break
        time.sleep(0.1)
    check(not now, f"{what}: left running after the core was killed: {now}")
    return {**got, "servers": sorted({os.path.basename(c.split()[0]) for c in started.values() if c[0] != "("})}


def box(s: Steps, word: str, n: int, says: str, shot: str = ""):
    """By the pointer, and by F1."""
    s.ev(f"the pointer rests on {word}", f"await __l.rest({json.dumps(word)}, {n}); return performance.now()")
    s.wait("the box", f"__l.box()?.textContent.includes({json.dumps(says)})")
    if shot:
        s.snap(shot)
    s.ev("away", "__l.away(); return true")
    s.wait("it closes", "!__l.box()")
    s.ev(f"the caret on {word}", f"return __l.caret({json.dumps(word)}, {n})")
    s.key("F1", "F1", f"__l.box()?.textContent.includes({json.dumps(says)})", 1)
    s.key("esc", "Escape", "!__l.box() && __s.focus() === 'code'", 1)


def into(s: Steps, word: str, n: int, label: str, rel: str, line: str, inner: str, leads: str, shot: str):
    """⌘B into a library, a few lines below the top; there the box, the uses and a
    definition again (from inner to a line with leads); not into the conversation; back."""
    s.ev(f"the caret on {word}", f"window.__from = __cr.state().path; return __l.caret({json.dumps(word)}, {n})")
    s.key("its definition", "cmd+b", f"__l.band().includes({json.dumps(label)})", 1)
    s.ev("where it is", f"""
      await __s.sleep(500); const c = __cr.lsp().caret; __s.ok(__l.band().includes('저장소 밖') && __l.band().includes({json.dumps(rel)}), __l.band());
      __s.ok(__cr.lineText(c.line).includes({json.dumps(line)}), 'the line', c, __cr.lineText(c.line)); const v = __cr.shell().chat; __s.is([v.path, v.visible], ['', null], 'chat');
      __s.ok(!document.querySelector('.status').textContent.includes('/Users') && !document.title.includes('/Users'), 'a path of this disk', document.title);
      const rows = __l.below(); __s.ok(rows > 5 && rows < 14, 'the definition is', rows, 'lines below the top');
      const tab = document.querySelector('.tab.on .name'), name = document.createRange(); name.selectNodeContents(tab); // offsetWidth is rounded, and a hair is enough for the ellipsis
      const wide = [name, tab].map((x) => x.getBoundingClientRect().width); __s.ok(wide[0] > 0 && wide[0] <= wide[1] + 0.001, 'the name on the tab is cut', ...wide);
      __s.is(__l.said(), '', 'errors'); window.__lib = __cr.state().path; return [c.line, __cr.lineText(c.line).trim(), __l.band()]""", "library")
    s.snap(shot)
    s.wait("the outline is there", "__cr.overlays().outline === 'final'", 30000)
    s.ev("no counts of uses, no authors, no types", "await __s.sleep(300); const o = __cr.overlays(); __s.is([o.uses.length, o.authors.length, o.types.length], [0, 0, 0], 'hints'); return o.crumbs", "crumbs")
    s.key("the box there", "F1", "__l.box()", 1)
    s.ev("what it says", "return __l.box().textContent.slice(0, 200)", "boxInside")
    s.key("esc", "Escape", "!__l.box()", 1)
    s.key("the uses there", "alt+F7", "['final', 'provisional'].includes(__cr.lsp().panel?.state)", 1)
    s.ev("the list", "return [__cr.lsp().panel.state, __cr.lsp().panel.n, document.querySelector('[data-testid=location-note]').textContent]", "usesInside")
    s.snap(shot.replace(".png", "-uses.png"))
    s.key("esc", "Escape", "!__cr.lsp().panel", 1)
    s.ev(f"the caret on {inner}", f"return __l.caret({json.dumps(inner)})", "innerAt")
    s.key("a definition from there", "cmd+b", f"__l.band() && __cr.lineText(__cr.lsp().caret.line).includes({json.dumps(leads)})", 1)
    s.ev("where that led", "return [__l.band(), __cr.lsp().caret.line, __cr.lineText(__cr.lsp().caret.line)]", "inner")
    s.key("ask about it", "alt+Enter", "__s.notice().includes('대화에 붙이지 않습니다')", 1)
    s.ev("the core refuses too", "let why = ''; try { await __s.api('ChatAttach', { text: 'x', path: __lib, hash: '', visible: { from: 1, to: 2 }, selection: null }); } catch (e) { why = e.message; } return why", "attach")
    for i in range(6):
        s.ev("back", "if (__cr.state().path !== __from) document.querySelector('.status .nav button').click(); await __s.sleep(250); return __cr.state().path")
    s.ev("where it began", "__s.is([__cr.state().path, __l.band()], [__from, ''], 'back'); return __cr.lsp().caret", "back")


def distrust(s: Steps, word: str, n: int):
    """Trust taken back while a library's file is on screen."""
    s.ev(f"the caret on {word}", f"return __l.caret({json.dumps(word)}, {n})")
    s.key("into the library", "cmd+b", "__l.band()", 1)
    s.ev("the button of the status bar", "document.querySelector('[data-testid=lang-status]').click(); await __s.until(() => document.querySelector('[data-testid=trust-off]'), 'detail'); return document.querySelector('[data-testid=lang-detail]').textContent", "detail")
    s.ev("trust taken back", "window.__lib = __cr.state().path; document.querySelector('[data-testid=trust-off]').click(); return true")
    s.wait("the library's file is gone", "!__l.band() && !__cr.state().path?.startsWith('/') && !__cr.shell().tabs.some((t) => t.replace('~', '').startsWith('/'))")
    s.ev("it cannot be read", "let why = ''; try { await __s.api('ReadOutside', __lib); } catch (e) { why = e.message; } __s.ok(why, 'it was read'); return why", "refused")
    s.wait("nothing runs", "Object.values(__cr.lsp().langs).every((x) => x === 'untrusted')")


def rust() -> dict:
    repo = out / "kiln"
    fixture.rust(repo)
    s = begin()
    name(s, "src/lib.rs")
    trust(s, "rust")
    box(s, "count", 0, "HashMap<String, u32>", "rust-1-box.png")
    # a link that somebody wrote in a comment: into the folder it is followed, out of it not
    s.ev("the links of the box", "__l.caret('count'); return true")
    s.key("F1", "F1", "__l.box()?.textContent.includes('유약')", 1)
    s.ev("one can be followed", "const l = [...__l.box().querySelectorAll('.cm-hover-link')]; __s.is(l.map((x) => x.textContent), ['유약'], 'links'); __s.press(l[0]); return __l.box()?.textContent ?? ''", "links")
    s.wait("the place in the folder", "__cr.state().path === 'src/glaze.rs' && !__l.box()")
    s.ev("its line", "return [__cr.lsp().caret.line, __cr.lineText(__cr.lsp().caret.line)]", "link")
    s.key("back", "cmd+[", "__cr.state().path === 'src/lib.rs'", 1)
    s.wait("the count: used three times, and nothing at the function that nobody uses", "JSON.stringify(__l.uses()) === '[\"7 사용처 3\"]'", 20000)
    # the same name: written and read
    s.ev("the caret on sum", "return __l.caret('sum')")
    s.wait("three places, two of them written", "__cr.shell().names === '같은 이름 3곳 (쓰기 2)'")
    s.ev("in two colours", "__s.is([document.querySelectorAll('.code .cm-name-write').length, document.querySelectorAll('.code .cm-name-read').length], [2, 1], 'marks'); return true")
    s.snap("rust-2-names.png")
    into(s, "with_capacity", 0, "Rust 표준 라이브러리", "hash/map.rs", "fn with_capacity", "with_capacity_and_hasher(capacity, D", "fn with_capacity_and_hasher(", "rust-3-library.png")
    distrust(s, "with_capacity", 0)
    return go("rust", s, repo, ("rust",))


def golang() -> dict:
    repo = out / "loom"
    fixture.go(repo)
    s = begin()
    name(s, "loom.go")
    trust(s, "go")
    box(s, "Thread", 1, "func Thread(line string) []string", "go-1-box.png")
    s.ev("the caret on n", "return __l.caret('n :=')")
    s.wait("three places, two of them written", "__cr.shell().names === '같은 이름 3곳 (쓰기 2)'")
    s.wait("no error in this file", "__l.said() === 'gopls가 알린 오류 0'")
    into(s, "Fields", 0, "Go 표준 라이브러리", "strings/strings.go", "func Fields(s string) []string", "asciiSpace[", "var asciiSpace", "go-2-library.png")
    # errors: the server is asked
    name(s, "broken/broken.go")
    s.wait("the error is said and underlined", "__l.said() === '오류 1' && __l.marked('error') === '\"not a number\"'", 20000)
    s.ev("to the top", "__l.caret('package'); return true")
    s.key("F2", "F2", "__cr.lsp().caret.line === 4 && __l.box()?.textContent.includes('cannot use')", 1)
    s.snap("go-3-error.png")
    s.key("esc", "Escape", "!__l.box()", 1)
    s.key("the list", "cmd+6", "__s.focus() === 'bottom' && document.querySelectorAll('[data-testid=problem-list] .row').length === 1", 1)
    s.key("of the folder", "ArrowRight", "document.querySelector('[data-testid=problem-list]').dataset.scope === 'folder' && document.querySelectorAll('[data-testid=problem-list] .file').length === 1", 1)
    s.ev("what it says", "return document.querySelector('[data-testid=problems-says]').textContent.trim()", "folder")
    s.snap("go-4-list.png")
    s.key("esc", "Escape", "!__cr.shell().problems", 1)
    name(s, "loom.go")
    distrust(s, "Fields", 0)
    return go("go", s, repo, ("go",))


def python() -> dict:
    repo = out / "jar"
    fixture.python(repo)
    fixture.elsewhere(out / "elsewhere")
    s = begin()
    name(s, "jar.py")
    trust(s, "python")
    box(s, "save", 0, "def save", "python-1-box.png")
    s.ev("the caret on text", "return __l.caret('text')")
    s.wait("three places, two of them written", "__cr.shell().names === '같은 이름 3곳 (쓰기 2)'")
    s.wait("no error in this file", "__l.said() === 'ty가 알린 오류 0'")
    into(s, "dumps", 0, "typeshed", "stdlib/json/__init__.pyi", "def dumps(", "JSONEncoder] | None", "class JSONEncoder", "python-2-library.png")
    # extra-paths leads to a folder beside this one: where it is, and no more.
    # Control: the server did follow it (the value is in the box), and the file is there to be read.
    s.ev("the caret on LID", "return __l.caret('LID', 1)")
    s.key("the server read the file", "F1", "__l.box()?.textContent.includes('LID') || __l.box()", 1)
    s.ev("the box", "return __l.box().textContent", "lidBox")
    s.key("esc", "Escape", "!__l.box()", 1)
    s.ev("the server's answer", "const a = await __s.api('Definition', 'jar.py', __cr.lsp().caret.line, __cr.lsp().caret.col); return a.items.map((x) => [x.path ?? '', x.outside ?? '', x.source ?? null, x.preview ?? ''])", "lid")
    s.key("its definition", "cmd+b", "__s.notice().includes('저장소 밖에 있어 열지 않습니다')", 1)
    s.ev("the screen stays", "__s.is([__cr.state().path, __l.band()], ['jar.py', ''], 'screen'); return __s.notice()", "lidSaid")
    s.snap("python-3-elsewhere.png")
    s.ev("the core refuses the path", f"let why = ''; try {{ await __s.api('ReadOutside', {json.dumps(str(out / 'elsewhere/secret_tool.py'))}); }} catch (e) {{ why = e.message; }} __s.ok(why, 'it was read'); return why", "lidRefused")
    name(s, "broken.py")
    s.wait("the error", "__l.said() === '오류 1' && __l.marked('error')", 20000)
    s.ev("what is underlined", "return __l.marked('error')", "underlined")
    name(s, "jar.py")
    distrust(s, "dumps", 0)
    got = go("python", s, repo, ("python",))
    lid = (got.get("lid") or [["", "", None, ""]])[0]
    check(lid[0] == "" and lid[1].endswith("elsewhere/secret_tool.py") and lid[2] is None and lid[3] == "", f"control: the server's answer does not lead to the folder beside: {lid}")
    return got


def cargo() -> dict:
    """The words for cargo check that passes, finds errors, passes again, and does not look at a file."""
    repo = out / "cargo"
    fixture.rust(repo)
    edit = f"python3 -c \"import sys; p, a, b = sys.argv[1:]; t = open(p).read(); assert a in t; open(p, 'w').write(t.replace(a, b, 1))\""
    s = begin()
    name(s, "src/lib.rs")
    trust(s, "rust")
    s.ev("before it ran", "return __l.said()", "first")
    s.wait("passed", "__l.said() === 'cargo check 통과'", 60000)
    s.ev("no colour of good news", "return getComputedStyle(document.querySelector('[data-testid=verdict]')).color", "colour")
    s.snap("cargo-1-passed.png")
    name(s, "src/orphan.rs")
    s.wait("a file that no mod names", "__l.said() === '이 파일은 검사에 들지 않음'", 20000)
    s.ev("why", "return document.querySelector('[data-testid=verdict]').title", "orphan")
    s.snap("cargo-2-orphan.png")
    s.append({"label": "two errors", "sh": f"{edit} '{repo}/src/lib.rs' 'let mut sum = 0;' 'let mut sum = 0; let _bad: u32 = \"one\";' && {edit} '{repo}/src/glaze.rs' 'Self {{ heat }}' 'Self {{ heat: \"two\" }}'"})
    name(s, "src/lib.rs")
    s.wait("one is in this file", "__l.said() === '오류 1' && __l.marked('error') === '\"one\"'", 60000)
    s.ev("to the top", "__l.caret('지어낸'); return true")
    s.key("F2", "F2", "__cr.lineText(__cr.lsp().caret.line).includes('_bad') && __l.box()?.textContent.includes('mismatched types')", 1)
    s.snap("cargo-3-error.png")
    s.key("esc", "Escape", "!__l.box()", 1)
    s.key("the list", "cmd+6", "__s.focus() === 'bottom'", 1)
    s.key("of the folder", "ArrowRight", "document.querySelectorAll('[data-testid=problem-list] .file').length === 2 && document.querySelector('[data-testid=problems-says]').textContent.trim() === '오류 2'", 1)
    s.snap("cargo-4-list.png")
    s.key("down", "ArrowDown")
    s.key("the other one", "Enter", "__cr.state().path === 'src/glaze.rs' && __cr.lineText(__cr.lsp().caret.line).includes('\"two\"')", 1)
    s.key("esc", "Escape", "!__cr.shell().problems", 1)
    s.append({"label": "both are put right", "sh": f"{edit} '{repo}/src/lib.rs' ' let _bad: u32 = \"one\";' '' && {edit} '{repo}/src/glaze.rs' 'heat: \"two\"' 'heat'"})
    s.ev("said until the next check", "await __s.sleep(800); return [__l.said(), document.querySelector('[data-testid=verdict]').className]", "between")
    s.wait("checked again by itself, and passed", "__l.said() === 'cargo check 통과' && !__l.marked('error')", 60000)
    got = go("cargo", s, repo, ("rust",), edits=True)
    check("cargo check 통과" not in str(got.get("first")), f"said to have passed before it ran: {got.get('first')}")
    return got


def nolock() -> dict:
    """Without a Cargo.lock cargo check cannot run: it did not pass, and the app makes none."""
    repo = out / "nolock"
    fixture.rust(repo, lock=False)
    s = begin()
    name(s, "src/lib.rs")
    s.ev("trust", "document.querySelector('[data-testid=trust-on]').click(); return true")
    s.wait("it failed", "__l.said() === '⚠ 검사 실패'", 90000)
    s.ev("why", "const t = document.querySelector('[data-testid=verdict]').title; __s.ok(t.includes('Cargo.lock이 없습니다'), t); return t", "why")
    s.ev("to the top", "__l.caret('지어낸'); return true")
    s.key("F2", "F2", "__s.notice().includes('검사 실패')", 1)
    s.key("the list", "cmd+6", "__s.focus() === 'bottom' && document.querySelector('[data-testid=problems-why]').textContent.includes('Cargo.lock')", 1)
    s.snap("nolock.png")
    return go("nolock", s, repo, ("rust",))


def web() -> dict:
    """TypeScript and Svelte: a count that may be short says so."""
    repo = out / "web"
    fixture.web(repo)
    s = begin()
    name(s, "src/math.ts")
    trust(s, "typescript")
    box(s, "add", 0, "function add(a: number, b: number): number", "web-1-box.png")
    s.ev("the links of the box", "__l.caret('add'); return true")
    s.key("F1", "F1", "__l.box()?.querySelector('.cm-hover-link')", 1)
    s.ev("the server's own link", "const l = [...__l.box().querySelectorAll('.cm-hover-link')]; __s.is(l.map((x) => x.textContent), ['Row'], 'links'); __s.press(l[0]); return true")
    s.wait("the interface", "__cr.lineText(__cr.lsp().caret.line).includes('interface Row') && !__l.box()")
    # the uses in .svelte files are not among those the server gives: "2+", and nothing
    # at the function where it found none (line 10)
    s.wait("the counts", "JSON.stringify(__l.uses()) === '[\"2 사용처 2+\",\"6 사용처 1+\",\"14 사용처 1+\"]'", 20000)
    s.wait("an author at each declaration, not at the function in map(…)", "JSON.stringify(__cr.overlays().authors.map((a) => a.line)) === '[2,6,10,14]'", 20000)
    s.ev("they say why", "const t = [...document.querySelectorAll('.code .cm-inlay-uses')].map((e) => e.title); __s.ok(t.length === 3 && t.every((x) => x.includes('.svelte 안의 사용처는 빠집니다')), t); return t", "counts")
    s.snap("web-2-counts.png")
    s.ev("a click on one", "__s.press(document.querySelector('.code .cm-inlay-uses')); return true")
    s.wait("its list", "__cr.lsp().panel?.state === 'provisional' && __cr.lsp().panel.n === 2")
    s.ev("what the list says", "const t = document.querySelector('[data-testid=location-note]').textContent; __s.ok(t.includes('.svelte 안의 사용처는 빠집니다'), t); return t", "note")
    s.snap("web-3-uses.png")
    s.key("esc", "Escape", "!__cr.lsp().panel", 1)
    s.ev("the calls", "__l.caret('add'); return true")
    s.key("the picture of calls", "ctrl+alt+h", "__cr.relation()?.view", 1)
    s.wait("what it says of itself", "document.querySelector('[data-testid=relation-state]')?.textContent.includes('.svelte 안의 사용처는 빠집니다')")
    s.snap("web-4-calls.png")
    s.key("esc", "Escape", "!__cr.relation()", 1)
    into(s, "map(", 0, "TypeScript 기본 타입", "lib.es5.d.ts", "map<U>(", "ConcatArray<T>[]", "interface ConcatArray<T>", "web-5-library.png")
    name(s, "src/use.ts")
    s.wait("the error", "__l.said() === '오류 1' && __l.marked('error') === 'five'", 20000)
    # Svelte
    name(s, "src/Child.svelte")
    s.wait("svelte is ready", "__cr.lsp().langs.svelte === 'ready'", 90000)
    box(s, "add", 1, "add(a: number, b: number): number", "web-6-svelte.png")
    into(s, "$props", 0, "svelte", "types/index.d.ts", "declare function $props(): any;", "ComponentConstructorOptions<Props", "interface ComponentConstructorOptions<", "web-7-rune.png")
    name(s, "src/App.svelte")
    s.wait("the error in the markup", "__l.said().startsWith('오류 1')", 20000)
    s.ev("underlined", "return [__l.said(), __l.marked('error')]", "svelteError")
    # the second Svelte file: the outline is asked in the same breath as the file is opened
    s.wait("its uses and its author", "JSON.stringify(__l.uses()) === '[\"4 사용처 1\"]' && document.querySelector('.code .cm-inlay-author')?.textContent === 'fixture'", 20000)
    s.snap("web-8-svelte-error.png")
    name(s, "src/math.ts")
    distrust(s, "map(", 0)
    got = go("web", s, repo, ("typescript", "svelte"))
    return got


RUNS = {"cargo": (cargo, ("rust",)), "rust": (rust, ("rust",)), "web": (web, ("typescript", "svelte")), "go": (golang, ("go",)), "python": (python, ("python",)), "nolock": (nolock, ("rust",))}
with ThreadPoolExecutor(3) as pool:
    jobs, saved, left = {}, {}, []
    for n, (f, langs) in RUNS.items():
        if only and n not in only:
            continue
        gone = [GIVEN.get(lang) or PROGRAM[lang] for lang in langs if not server(lang)]
        if gone:
            left.append(f"{n} ({', '.join(gone)})")
        else:
            jobs[n] = pool.submit(f)
    for n, j in jobs.items():
        try:
            saved[n] = j.result()
        except Exception as e:  # noqa: BLE001 - the others are still to be told of
            check(False, f"{n}: {type(e).__name__} {e}")
print(json.dumps(saved, ensure_ascii=False, indent=1))
for x in left:
    print("LEFT OUT, no server:", x)
check(jobs, "nothing was run")
sys.exit(1 if bad else 0)

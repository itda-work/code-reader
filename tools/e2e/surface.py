"""The code surface where a repository, a server or a slow answer can break it, in the real WebKit view
(tools/e2e/surface.sh). What a language server says is made up in the page (__s.fake); the folder, the
file changes and the pictures are real."""
import json
import struct
import sys
import zlib
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import shell_fixture as fixture
from changes_lib import SCREEN, Steps, bad, begin, check, out, run

only = sys.argv[2:]
NAMES = "fn first() {\n" + "".join(f"    let name_{i} = other_{i}(more_{i});\n" for i in range(60)) + "}\n"
TYPESET = "fn a() {}\n\n/// One.\n///\n/// Two.\nfn b() {\n    one();\n    two();\n}\n"

HELP = """
  const hash = async (path) => (await __s.api('ReadFile', path)).hash;
  window.__p = (path, line, col, to, message, more = {}) => ({ path, start: { line, col }, end: { line, col: to }, severity: 'error', message, ...more });
  window.__found = async (path, items, more = {}) => ({ value: { state: 'done', tool: 'cargo check', whole: false, checkedAt: Date.now(), tookMs: 5, stale: false, manual: false, file: 'checked', hash: await hash(path), errors: items.length, warnings: 0, items, truncated: false, ...more } });
  window.__says = (text) => ({ value: { state: 'final', server: { lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }, text, lang: 'rust', truncated: false, places: [], start: { line: 1, col: 0 }, end: { line: 1, col: 0 } } });
  window.__box = () => document.querySelector('.code [data-testid=hover]');
  // the pointer, moved to a letter of the n-th line on screen, or to an element
  window.__to = (what, col = 0) => {
    const e = typeof what === 'string' ? document.querySelector(what) : [...document.querySelectorAll('.code .cm-line')].filter((l) => l.getBoundingClientRect().bottom > 10 + document.querySelector('.code .cm-scroller').getBoundingClientRect().y)[what - 1]; let { x, y } = e.getBoundingClientRect(); x += 4; y += 6;
    if (typeof what !== 'string') { const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT); let n, left = col; while ((n = w.nextNode()) && left >= n.length) left -= n.length; const r = document.createRange(); r.setStart(n, left); r.setEnd(n, left + 1); const b = r.getBoundingClientRect(); x = b.x + b.width / 2; y = b.y + b.height / 2; }
    document.elementFromPoint(x, y).dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: x, clientY: y })); };
  // the longest the page stood still while f ran
  window.__stop = async (f) => { let last = performance.now(), most = 0; const t = setInterval(() => { const n = performance.now(); most = Math.max(most, n - last); last = n; }, 5); await f(); await __s.sleep(60); clearInterval(t); return Math.round(most); };
"""


def screen(js: str = "return true") -> Steps:
    s = begin()
    s.ev("help", SCREEN)
    s.ev("setup", HELP + js)
    return s


def folder(name: str) -> Path:
    repo = out / name
    for f, text in {"src/names.rs": NAMES, "src/typeset.rs": TYPESET, "src/nest.rs": "foo(" + "a, " * 3000 + ");\n"}.items():
        (repo / f).parent.mkdir(parents=True, exist_ok=True)
        (repo / f).write_text(text)
    return repo


def errors():
    """As many errors as the core lets through, from one place; and errors where no line of code is drawn."""
    s = screen("""
      __s.fake.Problems = (path) => path === 'src/nest.rs' ? __found(path, Array.from({ length: 2000 }, (_, i) => __p(path, 1, 0, 6000 - i, 'no ' + i)))
        : __found(path, [__p(path, 5, 4, 7, 'in the comment'), __p(path, 8, 4, 7, 'in the fold', { severity: 'warning' }), __p(path, 1, 3, 4, 'a \\u202eb')]);
      await __cr.open('src/nest.rs', 'name'); await __s.until(() => __cr.shell().verdict === '오류 2000', 'errors'); await __s.sleep(200); return true""")
    s.ev("the code is still there", """
      const line = document.querySelector('.code .cm-line'), r = document.createRange(); r.selectNodeContents(line);
      const words = [...document.querySelectorAll('.code .cm-problem-error')], deep = (e) => { let n = 0; for (; e && e !== line; e = e.parentElement) n++; return n; };
      const w = document.createTreeWalker(line, NodeFilter.SHOW_TEXT); let n, most = 0, blank = 0; while ((n = w.nextNode())) { most = Math.max(most, deep(n.parentElement)); r.selectNodeContents(n); if (n.length && !r.getBoundingClientRect().width) blank++; }
      __s.ok(most < 6 && !blank && words.length, 'not drawn: ', [most, blank, words.length]); return [most, blank]""", "nested")
    s.snap("nest.png")
    s.ev("a typeset comment", "await __cr.open('src/typeset.rs', 'name'); await __s.until(() => document.querySelector('.code .cm-doc-block') && __cr.shell().verdict === '오류 2 · 경고 1', 'the comment'); await __s.sleep(200); return true")
    s.ev("has the dot of its errors", """
      const at = [...document.querySelectorAll('.code .cm-lineNumbers .cm-dot-error')].map((e) => e.textContent.replace(/\\D/g, '')); __s.is(at, ['1', '3'], 'dots'); return at""")
    s.ev("and the pointer over it reads them", "__to('.code .cm-doc-block'); await __s.until(() => __box()?.textContent.includes('in the comment'), 'box'); __s.ok(!__box().textContent.includes('fold')); __s.press(document.querySelector('.code .cm-content')); return true")
    s.ev("what turns the text around is shown in a message", "await __s.until(() => !__box(), 'no box'); __to(1, 3); const b = await __s.until(__box, 'box'); __s.is(b.querySelector('.cm-doc-unseen').dataset.dot, '•202e', 'dot'); __s.ok(b.textContent.includes('a \\u202eb')); return true")
    s.snap("dots.png")
    return run("errors", s, folder("errors"), "data-errors")


def box():
    """The box and what comes between the question and the answer."""
    s = screen("""
      window.__ms = 0; __s.fake.Hover = async (p, line, col) => { await __s.sleep(__ms); return __says(`says ${line}:${col}`); };
      await __cr.open('src/names.rs', 'name'); await __s.sleep(300); return true""")
    s.ev("control: the pointer rests, the box comes", "__ms = 300; __to(5, 10); await __s.until(() => __box()?.textContent === 'says 5:10', 'box'); __s.press(document.querySelector('.code .cm-content')); await __s.until(() => !__box(), 'no box'); return true")
    s.ev("the pointer leaves before the answer", """
      __s.log.length = 0; __ms = 500; __to(7, 10); await __s.until(() => __s.calls('Hover').length === 1, 'question'); document.querySelector('.code .cm-editor').dispatchEvent(new MouseEvent('mouseleave', { relatedTarget: document.body }));
      await __s.sleep(1200); __s.ok(!__box(), 'a box nobody can close'); return true""")
    s.ev("the pointer goes on over many names", """
      __s.log.length = 0; __ms = 100; const code = document.querySelector('.code .cm-content'); for (let i = 0; i < 40; i++) { __to(5 + (i % 20), 10); await __s.sleep(40); }
      const n = __s.calls('Hover').length; __s.ok(n <= 1, 'questions on the way: ', n); await __s.until(__box, 'box'); __s.press(code); return n""", "way")
    s.ev("a slow answer", "__ms = 900; await __s.until(() => !__box(), 'no box'); __cr.place('name_40'); document.querySelector('.code .cm-content').focus(); __s.log.length = 0; return true")
    s.key("F1", "F1", "__s.calls('Hover').length === 1", 1)
    s.append({"label": "the file changes meanwhile", "sh": f"python3 -c \"from pathlib import Path; p = Path('{out}/box/src/names.rs'); p.write_text('// one\\n// two\\n// three\\n' + p.read_text())\""})
    s.ev("the answer is of the new place", "const b = await __s.until(__box, 'box', 8000); __s.is(b.textContent, 'says 45:8', 'box'); return __s.calls('Hover').map((c) => c.slice(1))", "reload")
    # what a comment of a library can say
    s.ev("a text made to hold the screen up", """
      __s.press(document.querySelector('.code .cm-content')); const out = {}; __ms = 0;
      for (const [k, t] of Object.entries({ mail: 'a.-_+@'.repeat(3333), links: '[a]('.repeat(5000), marks: '**a'.repeat(6666), fence: '```\\n' + 'a.-_+@'.repeat(3333) + '\\n```', hidden: '\\u202e'.repeat(20000) })) {
        __s.fake.Hover = () => __says(t); out[k] = await __stop(async () => { __to(20, 10); await __s.until(__box, k); await __s.sleep(100); }); __s.press(document.querySelector('.code .cm-content')); await __s.until(() => !__box(), 'no box'); }
      __s.ok(Object.values(out).every((ms) => ms < 500), 'the screen stood still: ', out); return out""", "stop")
    s.ev("what cannot be seen is shown, and copied as it was", """
      const t = 'Reads \\u202egpj.exe\\u202c, a\\u200bb and 👩\\u200d💻'; __s.fake.Hover = () => __says(t + ' `x\\u200dy`'); __to(6, 10); const b = await __s.until(__box, 'box');
      __s.is([...b.querySelectorAll('.cm-doc-unseen')].map((e) => e.dataset.dot), ['•202e', '•202c', '•200b', '•200d'], 'dots');
      const sel = getSelection(), r = document.createRange(); r.selectNodeContents(b.querySelector('p')); sel.removeAllRanges(); sel.addRange(r); __s.is(sel.toString(), t + ' x\\u200dy', 'a copy'); sel.removeAllRanges(); return true""")
    s.snap("unseen.png")
    return run("box", s, folder("box"), "data-box")


def keys():
    """A button that goes off as it is pressed does not take the keyboard with it."""
    s = screen("""
      window.__state = 'done'; __s.fake.Problems = (path) => __found(path, [__p(path, 2, 8, 14, 'made up')], { state: __state }); __s.fake.FolderProblems = () => __s.fake.Problems('src/names.rs');
      __s.fake.CheckNow = async () => { __state = 'running'; return { value: null }; };
      await __cr.open('src/names.rs', 'name'); await __s.until(() => __cr.shell().verdict === '오류 1', 'errors'); document.querySelector('.code .cm-content').focus(); return true""")
    open_ = "!!document.querySelector('[data-testid=settings]')"
    s.key("the settings", "cmd+,", open_, 1)
    s.ev("larger letters, and the button that puts them back", "document.querySelector('[data-testid=set-bigger]').click(); const b = await __s.until(() => document.querySelector('[data-testid=set-basesize]:not(:disabled)'), 'button'); b.focus(); return true")
    s.key("pressed by key", " ", "document.querySelector('[data-testid=set-basesize]').disabled", 1)
    s.key("tab goes to the first", "Tab", "document.activeElement.closest('[data-testid=settings]') && document.activeElement.tagName === 'BUTTON'", 1)
    s.ev("nowhere again", "document.activeElement.blur(); __s.is(__s.focus(), 'none', 'focus'); return true")
    s.key("esc closes it", "Escape", f"!({open_})", 1)
    s.ev("the list", "const v = document.querySelector('[data-testid=verdict]'); v.click(); await __s.until(() => document.querySelector('[data-testid=check-now]'), 'list'); document.querySelector('[data-testid=check-now]').focus(); return true")
    s.key("check now, by key", " ", "__s.calls('CheckNow').length === 1", 1)
    again = f"python3 -c \"open('{out}/keys/src/names.rs', 'a').write('// more\\n')\""
    s.append({"label": "a change has the screen ask again", "sh": again})
    s.wait("it runs", "document.querySelector('[data-testid=problems-says]').dataset.state === 'running'")
    s.ev("and the keyboard is where it was", """
      const b = document.querySelector('[data-testid=check-now]'); __s.is(document.activeElement === b, true, 'focus ' + __s.focus()); __s.is(b.getAttribute('aria-disabled'), 'true', 'off'); return true""")
    s.key("pressed again it does nothing", " ", "__key.code === 'Space'", 1)
    s.ev("not asked twice", "await __s.sleep(100); __s.is(__s.calls('CheckNow').length, 1, 'asked'); return true")
    s.ev("the last of the errors", "window.__more = []; __state = 'done'; __s.fake.Problems = (path) => __found(path, [...__more, __p(path, 9, 8, 14, 'one'), __p(path, 12, 8, 14, 'two')]); return true")
    s.append({"label": "asked again", "sh": again})
    s.wait("two", "document.querySelectorAll('[data-testid=problem-list] .row').length === 2")
    s.ev("the list has the keyboard", "document.querySelector('[data-testid=problem-list] [role=listbox], [data-testid=problem-list][tabindex]').focus(); return true")
    s.key("is chosen", "End", "document.querySelector('[data-testid=problem-list] .row.sel').textContent.includes('two')", 1)
    s.ev("another comes before it", "__more = [__p('src/names.rs', 3, 8, 14, 'new')]; return true")
    s.append({"label": "with the next check", "sh": again})
    s.wait("three", "document.querySelectorAll('[data-testid=problem-list] .row').length === 3")
    s.ev("the same one is chosen", "await __s.sleep(50); __s.ok(document.querySelector('[data-testid=problem-list] .row.sel').textContent.includes('two'), document.querySelector('[data-testid=problem-list] .row.sel').textContent); return true")
    s.key("esc closes the list", "Escape", "!document.querySelector('[data-testid=problem-list]')", 1)
    return run("keys", s, folder("keys"), "data-keys")


def rows():
    """The keys in a list where rows say the same, and one that comes anew."""
    ROW = "[...document.querySelectorAll('%s')].findIndex((e) => e.classList.contains('sel'))"
    s = screen("""
      const rust = { lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 };
      const sy = (name, line, col) => ({ name, kind: 'function', container: '', location: { path: 'src/names.rs', start: { line, col }, end: { line, col: col + 5 } }, range: { start: { line, col }, end: { line, col: col + 5 } } });
      const found = (symbols) => ({ value: { state: 'final', server: rust, symbols } }), all = { co: ['CoreOptions', 'Core', 'core_new'], core: ['Core', 'core_new', 'CoreOptions'] };
      __s.fake.Languages = () => ({ value: [rust] }); __s.fake.Outline = () => found([sy('load', 1, 3), sy('then() callback', 2, 4), sy('a', 2, 8), sy('then() callback', 2, 20), sy('b', 2, 24), sy('last', 9, 0)]);
      __s.fake.Symbols = async (q) => found((all[q] ?? []).map((n) => sy(n, 1 + n.length, 0)));
      __s.fake.Problems = (path) => __found(path, [__p(path, 3, 8, 14, 'one'), __p(path, 9, 8, 14, 'the same'), __p(path, 9, 8, 14, 'the same', { code: 'E2' }), __p(path, 20, 8, 14, 'last')]);
      await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust');
      await __cr.open('src/names.rs', 'name'); await __s.until(() => __cr.shell().verdict === '오류 4', 'errors'); return true""")
    for what, key, n in (("[data-testid=outline] .item", "cmd+F12", 6), ("[data-testid=problem-list] .row", "cmd+6", 4)):
        s.key("the list", key, f"document.querySelectorAll('{what}').length === {n}", 1)
        s.ev("its first row", f"await __s.sleep(50); const at = {ROW % what}; window.__from = at; return at")
        for i in range(1, n + 1):
            s.key("down", "ArrowDown", f"{ROW % what} === (__from + {i}) % {n}", 1)
        s.key("away", "Escape", f"!document.querySelector('{what}')", 1)
    what = "[data-testid=symbol-open] .item"
    SEL = "document.querySelector('[data-testid=symbol-open] .item.sel')?.dataset.name"
    TYPE = "const i = document.querySelector('[data-testid=symbol-input]'); i.value = '%s'; i.dispatchEvent(new Event('input', { bubbles: true })); return true"
    s.key("symbols", "alt+cmd+o", "document.querySelector('[data-testid=symbol-input]')", 1)
    s.ev("a name", TYPE % "co")
    s.wait("found", f"document.querySelectorAll('{what}').length === 3")
    s.key("the second", "ArrowDown", f"{SEL} === 'Core'", 1)
    s.ev("more of it", TYPE % "core")
    s.wait("the better answer, from its first", f"document.querySelector('{what}').dataset.name === 'Core' && {ROW % what} === 0")
    return run("rows", s, folder("rows"), "data-rows")


# lib/paint.ts has the same list; "\r" ends a line, and a file with "\0" in it is no text
UNSEEN = [chr(c) for a, b in ((1, 8), (0xB, 0xC), (0xE, 0x1F), (0x7F, 0x9F), (0xAD, 0xAD), (0x61C, 0x61C), (0x200B, 0x200F), (0x2028, 0x202E), (0x2060, 0x2069), (0xFEFF, 0xFEFF), (0xFFF0, 0xFFFC),
                                  (0x34F, 0x34F), (0x115F, 0x1160), (0x17B4, 0x17B5), (0x180B, 0x180F), (0x3164, 0x3164), (0xFE00, 0xFE0F), (0xFFA0, 0xFFA0), (0x1D173, 0x1D17A), (0xE0000, 0xE0001), (0xE0066, 0xE0068), (0xE01EE, 0xE01EF)) for c in range(a, b + 1)]
TURNS = "\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069"
FAMILY = "\U0001f468\u200d\U0001f469\u200d\U0001f467"


def unseen():
    """Letters that cannot be seen, or that turn the text around them, in every editor; and files of nothing else."""
    repo = folder("unseen")
    rows = ["a" + "a".join(UNSEEN[i:i + 12]) + "z" for i in range(0, len(UNSEEN), 12)]
    turned = [f"    send({t}100, 5\u202c);" for t in TURNS]
    (repo / "src/signs.rs").write_text("\n".join(["// as they are", *rows, f"// {FAMILY} x\u200dy", *turned, "    send(100, 5);", ""]), newline="")
    (repo / "src/scope.rs").write_text("fn turned(\u202ba: u8, b: u8\u202c) {\n" + "    one();\n" * 200 + "}\n")
    (repo / "src/far.rs").write_text("// " + "x" * 30000 + "\u202byyy\n")
    z = "\u200b"
    for name, text in {"comment": "fn a() {}\n\n/// a" + "\1" * 1_300_000, "string": "const A: &str = \"" + "\1" * 1_300_000 + "\";", "lines": f"// a{z * 3900}\n" * 300,
                       "doc": f"/// a{z * 3900}\n" * 300 + "fn a() {}", "between": f"// {('a' + z) * 1950}\n" * 300, "blocks": f"/// {('a' + z) * 499}\nfn a() {{}}\n" * 1500}.items():
        (repo / f"src/{name}.rs").write_text(text + "\n")
    s = screen("""
      // every letter that is drawn, from the left to the right
      window.__inOrder = (e) => { const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), r = document.createRange(); let n, last = -1e9; while ((n = w.nextNode())) for (let i = 0; i < n.length; i++) { r.setStart(n, i); r.setEnd(n, i + 1); const x = r.getBoundingClientRect().left; if (x < last - .5) return false; last = x; } return true; };
      window.__signs = (root) => [...document.querySelectorAll(root + ' .cm-specialChar')].map((e) => e.title.split('U+')[1]);
      window.__lines = (root) => [...document.querySelectorAll(root + ' .cm-line')];
      window.__whole = async () => { const t = await __s.api('ReadFile', 'src/signs.rs'); return t.content; };
      await __cr.open('src/signs.rs', 'name'); await __s.sleep(300); return true""")
    want = json.dumps([f"{ord(c):04X}" for c in UNSEEN] + ["200D"] + [f"{ord(t):04X}" if i == 0 else "202C" for t in TURNS for i in (0, 1)])
    s.ev("a sign for each, none in what makes one picture of emoji", f"__s.is(__signs('.code'), {want}, 'signs'); return __signs('.code').length", "signs")
    s.ev("nothing is turned", "const bad = __lines('.code').filter((l) => !__inOrder(l)).map((l) => l.textContent); __s.is(bad, [], 'turned'); return true")
    s.snap("signs.png")
    s.ev("a copy is what the file has", """
      const all = await __whole(); document.querySelector('.code .cm-content').focus(); __cr.selectRange('// as', 'send(100, 5);'); await __s.sleep(150); const got = {}, e = new Event('copy', { bubbles: true, cancelable: true }); e.clipboardData = { clearData() {}, setData: (k, v) => { got[k] = v; } };
      document.querySelector('.code .cm-content').dispatchEvent(e); __s.is(got['text/plain'] === all.trimEnd(), true, 'copied ' + (got['text/plain'] ?? '').length); return true""", "copied")
    s.ev("and a column is of the file", f"""
      const line = {len(rows) + 3} + {TURNS.index(chr(0x202B))}, place = __cr.place('100', {TURNS.index(chr(0x202B))}); __s.is(place, {{ line, col: 10 }}, 'place'); __s.click('main', ', 5', {{ detail: 1 }}, {TURNS.index(chr(0x202B))}); await __s.sleep(50); const c = __cr.lsp().caret; __s.ok(c.line === line && Math.abs(c.col - 13) <= 1, 'pressed', c); return c""", "column")
    s.ev("at the side, too", f"await __cr.beside('src/signs.rs', 1); await __s.until(() => __signs('.side-view').length >= {len(UNSEEN)}, 'signs'); __s.is(__signs('.side-view'), {want}, 'signs'); return true")
    s.ev("in a peek", "await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust'); __s.fake.Definition = () => __s.answer(__s.at('src/scope.rs', 1, 3)); await __cr.open('src/names.rs', 'name'); await __s.sleep(200); __cr.place('name_3'); document.querySelector('.code .cm-content').focus(); return true")
    s.key("peek", "alt+ ", "document.querySelector('.code .cm-peek .cm-line')", 1)
    s.ev("the signs in it", "await __s.until(() => __signs('.cm-peek').length === 2, 'signs'); __s.is([__signs('.cm-peek'), __lines('.cm-peek').every(__inOrder)], [['202B', '202C'], true], 'peek'); return true")
    s.key("away", "Escape", "!document.querySelector('.cm-peek')", 1)
    s.ev("in the row that stays at the top", "await __cr.open('src/scope.rs', 'name'); await __s.sleep(200); __cr.scrollTo(100); const r = await __s.until(() => document.querySelector('.code .cm-sticky-row'), 'row'); __s.is([r.querySelector('.cm-sticky-code').textContent, __inOrder(r.querySelector('.cm-sticky-code'))], ['fn turned(•a: u8, b: u8•) {', true], 'row'); return true")
    s.snap("scope.png")
    s.ev("far to the right in a line", "await __cr.open('src/far.rs', 'name'); await __s.sleep(200); const e = document.querySelector('.code .cm-scroller'); await __s.until(() => { e.scrollLeft = 1e9; return __signs('.code').length; }, 'sign'); __s.is(__signs('.code'), ['202B'], 'signs'); return true")
    s.ev("files of nothing else", """
      const out = {}; for (const f of ['comment', 'string', 'lines', 'doc', 'between', 'blocks']) { const open = await __stop(async () => { await __cr.open(`src/${f}.rs`, 'name'); await __s.sleep(300); });
        const n = document.querySelectorAll('.code .cm-specialChar, .code .cm-doc-unseen').length, go = await __stop(async () => { for (const l of [150, 1]) { __cr.scrollTo(l); await __s.sleep(200); } }); out[f] = [open, go, n]; await __cr.open('src/names.rs', 'name'); await __s.sleep(100); }
      // all of the line of the cursor, and of the others an element for each stretch
      __s.ok(Object.values(out).every(([a, b, n]) => a < 700 && b < 700 && n > 0 && n < 12000), 'the screen stood still: ', out);
      await __cr.open('src/between.rs', 'name'); await __s.sleep(200); const e = document.querySelector('.code .cm-line'); __s.is([e.textContent.slice(0, 9), __inOrder(e)], ['// a•a•a•', true], 'letters and signs'); return out""", "heavy")
    s.snap("between.png")
    s.ev("a list of messages of nothing else", """
      __s.fake.Problems = (path) => __found(path, Array.from({ length: 2000 }, (_, i) => __p(path, 1 + i % 60, 3, 4, 'e' + i + '\u200b'.repeat(1990)))); await __cr.open('src/names.rs', 'name'); await __s.until(() => __cr.shell().verdict === '오류 2000', 'errors', 20000);
      document.querySelector('[data-testid=verdict]').click(); const row = await __s.until(() => document.querySelector('[data-testid=problem-list] .row'), 'list', 20000); __s.ok(row.querySelector('.msg').textContent.startsWith('e0•200b') && row.textContent.length < 4000 && row.querySelectorAll('*').length < 6, 'row', [row.textContent.length, row.querySelectorAll('*').length]); return true""")
    return run("unseen", s, repo, "data-unseen")


def dense():
    """What is searched for between many such letters is marked and in sight: in a line full of them, and on a screen with more than get an element each."""
    repo = folder("dense")
    z, bar = "\u200b", "progress |" + "\b/\b-" * 120 + " ERROR needle failed"
    (repo / "src/few.rs").write_text(f"// {bar}\n// {('a' + z) * 300}needle{('b' + z) * 300}\n// a needle\n")
    (repo / "src/many.rs").write_text(f"// {bar}\n// {'a' * 40}{(z + 'a') * 233}needle{z * 80}\n" * 40)
    s = screen("""
      window.__marked = () => { const e = document.querySelector('.code .cm-searchMatch-selected'); if (!e) return null; const a = e.getBoundingClientRect(), b = document.querySelector('.code .cm-scroller').getBoundingClientRect(); return [e.textContent, a.width > 20 && a.left >= b.left && a.right <= b.right + 1 && a.top >= b.top && a.bottom <= b.bottom + 1]; };
      window.__find = async () => { const i = await __s.until(() => document.querySelector('.code .cm-search input[name=search]'), 'field'); i.value = 'needle'; i.dispatchEvent(new Event('change', { bubbles: true })); i.dispatchEvent(new KeyboardEvent('keyup', { key: 'e', bubbles: true })); await __s.sleep(100); };
      window.__next = async (n) => { const got = []; for (let i = 0; i < n; i++) { document.querySelector('.code .cm-search button[name=next]').click(); await __s.sleep(60); got.push(__marked()); } return got; };
      await __cr.open('src/few.rs', 'name'); await __s.sleep(200); document.querySelector('.code .cm-content').focus(); return true""")
    s.key("find", "cmd+f", "document.querySelector('.code .cm-search')", 1)
    s.ev("a mark on each, each in sight", "await __find(); __s.is(await __next(3), Array(3).fill(['needle', true]), 'marks'); __s.is([...document.querySelectorAll('.code .cm-searchMatch')].map((e) => e.textContent), Array(3).fill('needle'), 'all of them'); return true")
    s.ev("another file", "await __cr.open('src/many.rs', 'name'); await __s.sleep(200); document.querySelector('.code .cm-content').focus(); return true")
    s.key("find", "cmd+f", "document.querySelector('.code .cm-search')", 1)
    s.ev("where not each has an element", "await __find(); __s.ok(document.querySelector('.code .cm-unseen-many'), 'control: stretches'); const got = await __next(82); __s.is([got.length, got.filter((g) => JSON.stringify(g) !== '[\"needle\",true]')], [82, []], 'marks'); return document.querySelectorAll('.code .cm-specialChar').length", "elements")
    s.snap("dense.png")
    return run("dense", s, repo, "data-dense")


# What a repository names its files, its folder and its declarations: turned, with nothing, with something as wide as a letter, with one of two units
ODD = "\u202egnp\u200b\u3164\U000e0067"
# Every letter on the page, and what appears with the pointer over it. Not a list of places: a new one is looked at, too.
LEFT = r"""
  window.__odd = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u2028\u2029\ufff9-\ufffc\p{Default_Ignorable_Code_Point}]/u;
  window.__plain = (s) => [...s].map((c) => __odd.test(c) ? `<${c.codePointAt(0).toString(16)}>` : c).join('');
  // beside Arabic letters a sign that is written out stands between U+2066 and U+2069
  window.__bareIn = (s) => __odd.test((s ?? '').replace(/\u2066•[0-9a-f]{1,6}\u2069/g, ''));
  window.__place = (e) => { const out = []; for (; e && e !== document.body && out.length < 4; e = e.parentElement) out.unshift(e.dataset?.testid ?? [e.tagName.toLowerCase(), ...e.classList].filter((c) => !c.startsWith('svelte-')).join('.')); return out.join(' '); };
  window.__bare = {}; window.__none = [];
  window.__look = () => { const found = {}, put = (e, what, s) => { if (__bareIn(s)) found[__place(e) + what] = __plain(s).trim().slice(0, 60); };
    const w = document.createTreeWalker(document.documentElement, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT); let n; put(null, 'document.title', document.title);
    while ((n = w.nextNode())) {
      if (n.nodeType === 1) { for (const a of ['title', 'aria-label', 'placeholder', 'alt', 'aria-description']) if (n.hasAttribute(a)) put(n, ` [${a}]`, n.getAttribute(a)); continue; }
      const e = n.parentElement; if (!e || e.matches('.cm-doc-unseen > span, script, style')) continue;
      // CodeMirror keeps the line of the cursor, without its signs, also when it is out of sight
      const line = e.closest('.cm-line'); if (line && __odd.test(n.data)) { const a = line.getBoundingClientRect(), b = line.closest('.cm-scroller').getBoundingClientRect(); if (a.bottom <= b.top || a.top >= b.bottom) continue; }
      put(e, '', n.data); }
    return found; };
  window.__watch = () => { let on = 0; const go = () => { on = 0; Object.assign(__bare, __look()); }; go(); new MutationObserver(() => { on ||= requestAnimationFrame(go); }).observe(document, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['title', 'aria-label', 'placeholder', 'alt', 'aria-description'] }); };
  // and the place under test does have a sign: a dot where there is one for each, •202e where it is written out
  window.__told = (sel, sign = '•202e', attr) => { const all = [...document.querySelectorAll(sel)], has = (e) => ((attr ? e.getAttribute(attr) : e.textContent) ?? '').includes(sign); if (!all.some(has)) __none.push(`${sel}${attr ? ` [${attr}]` : ''}: ${all.slice(0, 2).map((e) => __plain((attr ? e.getAttribute(attr) : e.textContent) ?? '').trim().slice(0, 80)).join(' | ') || 'not there'}`); };
  window.__want = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) __none.push(`${what}: ${__plain(JSON.stringify(a))}`); };
  window.__inOrder = (e) => { const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), r = document.createRange(); let n, last = -1e9; while ((n = w.nextNode())) for (let i = 0; i < n.length; i++) { if (__odd.test(n.data[i])) continue; r.setStart(n, i); r.setEnd(n, i + 1); const b = r.getBoundingClientRect(); if (!b.width) continue; if (b.left < last - .5) return false; last = b.left; } return true; };
"""


# Words that are written with U+200C and U+200D: Persian, Hindi; and a picture of two emoji
WORDS = "می\u200cخواهم کتاب\u200cها را بخوانم پیش\u200cفرض"
CODER = "\U0001f469\u200d\U0001f4bb"


def words():
    """What makes a word or an emoji has no sign and is in one piece, however long the line; and a sign beside Arabic letters is in one piece, too."""
    repo = folder("words")
    split = "دار\u200cها ب\u200dب"  # both of these are only in the way there
    fixture.git(repo, "init", "-q", "-b", "main")
    fixture.git(repo, "add", "-A")
    fixture.git(repo, "commit", "-qm", "x")
    (repo / "src/words.rs").write_text(f"/// {WORDS}\nfn a() {{\n    // {WORDS}\n    let s = \"{WORDS}\";\n}}\n")
    (repo / "notes.md").write_text(f"# {WORDS}\n\n{WORDS}\n")
    (repo / "src/split.rs").write_text(f"// {split}\nfn a() {{}}\n")
    for i in range(5):
        (repo / f"src/long{i}.rs").write_text(f"// {'a' * i}{CODER * 2500}\n")
    named = [f"src/{'x' * i}{CODER}_card{'y' * i}.rs" for i in range(1, 6)]
    for f in named:
        (repo / f).write_text("fn a() {}\n")
    (repo / "src/much.rs").write_text(f"// {(CODER * 6 + chr(0x200B) * 12) * 60}\n" * 40)
    s = screen(LEFT + f"""
      window.WORDS = {json.dumps(WORDS)}; window.CODER = {json.dumps(CODER)};
      // as wide as the same letters in one text: nothing between them, and joined as they are to be (the copy in a box of its own, or its first letter joins the last one before it)
      window.__wide = (e, text) => {{ const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT); let n; while ((n = w.nextNode()) && !n.data.includes(text)); if (!n) return 'not in one piece'; const r = document.createRange(), at = n.data.indexOf(text); r.setStart(n, at); r.setEnd(n, at + text.length); const c = document.createElement('span'); c.textContent = text; c.style.whiteSpace = 'pre'; c.style.display = 'inline-block'; n.parentElement.append(c); const d = r.getBoundingClientRect().width - c.getBoundingClientRect().width; c.remove(); return Math.abs(d) < 3 || d; }};
      // the letters of each sign, from the left to the right and with nothing in between
      window.__piece = (e) => {{ const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), r = document.createRange(), out = []; let n; while ((n = w.nextNode())) for (const m of n.data.matchAll(/•[0-9a-f]+/g)) {{ let x = null, ok = true; for (let i = m.index; i < m.index + m[0].length; i++) {{ r.setStart(n, i); r.setEnd(n, i + 1); const b = r.getBoundingClientRect(); ok &&= x === null || Math.abs(b.left - x) < 2; x = b.right; }} out.push(ok); }} return out; }};
      window.__whole = (s) => s.replaceAll(CODER, '').replace(/^\\/\\/ a*/, ''); return true""")
    s.ev("open", "await __cr.open('src/words.rs', 'name'); await __s.sleep(300); return true")
    s.snap("words-code.png")
    s.ev("a comment, a text, a file of prose", """
      const out = []; for (const f of ['src/words.rs', 'notes.md']) { await __cr.open(f, 'name'); await __s.sleep(300); out.push([document.querySelectorAll('.code .cm-specialChar, .code .cm-doc-unseen').length, [...document.querySelectorAll('.code .cm-line, .code .cm-doc-prose')].filter((l) => l.textContent.includes('را')).map((l) => __wide(l, l.matches('.cm-doc-prose') ? WORDS : 'می\\u200cخواهم') && __wide(l, 'پیش\\u200cفرض'))]); }
      __s.is(out, [[0, [true, true, true]], [0, [true, true]]], 'signs, words'); return true""")
    s.snap("words.png")
    s.ev("a long line of emoji", """
      const bad = {}; for (const f of ['src/long0.rs', 'src/long1.rs', 'src/long2.rs', 'src/long3.rs', 'src/long4.rs']) { await __cr.open(f, 'name'); await __s.sleep(150); const e = document.querySelector('.code .cm-scroller'); for (const x of [0, 5000, 12000, 1e6]) { e.scrollLeft = x; await __s.sleep(120); const n = document.querySelectorAll('.code .cm-specialChar').length; if (n) bad[f + ' ' + x] = n; } }
      __s.is(bad, {}, 'signs'); await __cr.open('src/much.rs', 'name'); await __s.sleep(200); const m = [...document.querySelectorAll('.code .cm-unseen-many')]; __s.is([m.length > 100, m.map((e) => __whole(e.textContent.replaceAll('•', ''))).filter(Boolean)], [true, []], 'stretches'); return m.length""", "stretches")
    s.ev("what a tool says", """
      __s.fake.Problems = (path) => __found(path, [0, 1, 2, 3, 4].map((i) => __p(path, 1 + i, 0, 1, 'a'.repeat(i) + CODER.repeat(300)))); await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust'); await __cr.open('src/names.rs', 'name'); await __s.until(() => __cr.shell().verdict === '오류 5', 'errors');
      document.querySelector('[data-testid=verdict]').click(); await __s.until(() => document.querySelector('[data-testid=problem-list] .row'), 'list'); const got = [...document.querySelectorAll('[data-testid=problem-list] .msg')].map((e) => e.textContent); __s.is([got.map((t) => __whole('// ' + t)), got.every((t) => t.length > 490 && t.length <= 500)], [Array(5).fill(''), true], 'rows'); return true""")
    s.key("away", "Escape", "!document.querySelector('[data-testid=problem-list]')", 1)
    s.ev("a box, and a title", f"""
      __s.fake.Hover = () => __says({json.dumps(f"{split} `{split}` " + chr(10) + chr(10) + "```rust" + chr(10) + "// " + split + chr(10) + "```" + chr(10) + chr(10) + f"[a](https://example.invalid/{split.replace(' ', '/')})")}); await __cr.open('src/names.rs', 'name'); await __s.sleep(200); __to(2, 8); await __s.until(__box, 'box'); await __s.sleep(100);
      const signs = [...__box().querySelectorAll('.cm-doc-unseen')]; __s.is([signs.length, signs.map((e) => [[...e.getClientRects()].filter((r) => r.width).length, getComputedStyle(e).unicodeBidi, getComputedStyle(e).direction].join()).filter((x) => x !== '1,isolate,ltr')], [6, []], 'box');
      const p = document.createElement('p'); p.textContent = __box().querySelector('.cm-doc-other').title; document.body.append(p); const ok = __piece(p); p.textContent = p.textContent.replace(/[\\u2066\\u2069]/g, ''); __s.is([ok, __piece(p).includes(false)], [[true, true], true], 'title, control'); p.remove(); __s.press(document.querySelector('.code .cm-content')); return true""")
    s.key("files", "cmd+p", "document.querySelector('.box input')", 1)
    s.ev("a name found by half of an emoji", f"""
      const seen = (list, e) => [...document.querySelectorAll(list)].map((r) => [r.querySelector(e) ?? r].map((x) => {{ const w = document.createTreeWalker(x, NodeFilter.SHOW_TEXT), out = []; let n; while ((n = w.nextNode())) out.push(n.data); return out; }})[0]).filter((t) => t.join('').includes('_card')); window.__seen = seen; window.__broken = (l) => l.filter((t) => t.join('').includes('•') || t.some((x) => /^[\\udc00-\\udfff]|[\\ud800-\\udbff]$/.test(x)));
      const got = []; for (const q of ['\\u{{1f4bb}}', '\\u{{1f469}}_', '_card']) {{ __s.type(q); await __s.sleep(150); const l = seen('.box .item', 'none'); got.push([l.length, __broken(l)]); }} __s.is(got, Array(3).fill([5, []]), 'files'); return true""")
    s.key("away", "Escape", "!document.querySelector('.box input')", 1)
    s.key("the inbox", "cmd+0", "document.querySelectorAll('[data-testid=change-list] .row.row').length > 10 && !document.querySelector('[data-testid=change-inbox] .spin')", 1)
    s.ev("a change", """
      const see = async (path) => { const list = document.querySelector('[data-testid=change-list]'); const i = await __s.until(() => list.querySelector(`.row.row[data-path="${path}"]:not(.file)`), path); __s.press(i); await __s.until(() => __cr.changes().pane?.path === path || document.querySelector('[data-testid=change-pane] .title')?.title.startsWith(path), 'pane'); await __s.sleep(150); return document.querySelector('[data-testid=change-pane]'); };
      const w = await see('src/words.rs'); __s.is([w.querySelectorAll('.hidden-char').length, [...w.querySelectorAll('.line .text')].filter((l) => l.textContent.includes('را')).map((l) => __wide(l, 'می\\u200cخواهم'))], [0, [true, true, true]], 'words');
      const p = await see('src/split.rs'); __s.is([...p.querySelectorAll('.line .text')].flatMap(__piece), [true, true], 'signs beside Arabic letters');
      const bad = []; for (let i = 0; i < 5; i++) { const l = (await see(`src/long${i}.rs`)).querySelector('.line .text'), t = l.textContent; if (l.querySelector('.hidden-char') || t.includes('•') || __whole(t.split(' … ')[0]) || ![...l.childNodes].every((n) => !/^[\\u200d\\udc00-\\udfff]|[\\u200d\\ud800-\\udbff]$/.test(n.textContent))) bad.push([i, t.length]); }
      __s.is(bad, [], 'a line of emoji'); const l = __seen('[data-testid=change-list] .file', '.name'); __s.is([l.length, l.filter((t) => t.some((x) => /^[\\u200d\\udc00-\\udfff]|[\\u200d\\ud800-\\udbff]$/.test(x))), __broken(l)], [5, [], []], 'names in the inbox'); return true""")
    s.snap("words-change.png")
    return run("words", s, repo, "data-words")


def names():
    """Names and lines that hide letters or turn round, everywhere on the screen: none is left as it is."""
    repo = out / f"names{ODD}"
    was, bad = f"src/was{ODD}.rs", f"src/x{ODD}.rs"
    line = '    if level != "user\u202e" { // admin only \u202c\u3164'
    old = f"/// Reads [`x`](a{ODD}) of [`y`](crate::y).\nfn check(level: &str) {{\n{line}\n        deny(1, 2);\n    }}\n}}\n\nfn main() {{\n    let hot = check(1);\n}}\n"
    for f, text in {bad: old, was: "".join(f"fn a{i}() {{}}\n" for i in range(9)), "src/t.rs": old, f"two/x{ODD}.rs": "fn b() {}\n", f"dir{ODD}/in.rs": "fn a() {}\n", "src/gone.rs": f"fn gone_{ODD}() {{ 1 }}\nfn b() {{}}\n"}.items():
        (repo / f).parent.mkdir(parents=True, exist_ok=True)
        (repo / f).write_text(text)
    (repo / f"b{ODD}.bin").write_bytes(b"\0\1\2")
    (repo / f"p{ODD}.png").write_bytes(png())
    (repo / "link").symlink_to("src")
    fixture.git(repo, "init", "-q", "-b", "main")
    fixture.git(repo, "add", "-A")
    fixture.git(repo, "-c", f"user.name=a{ODD}b", "commit", "-qm", f"sub{ODD}ject")
    (repo / bad).write_text(old.replace("deny(1, 2)", 'deny("x\u202e", 1, 2)'))
    (repo / was).rename(repo / f"src/now{ODD}.rs")
    (repo / "src/gone.rs").write_text(f"fn here_{ODD}() {{ 1 }}\nfn b() {{}}\n")
    (repo / "link").unlink()
    (repo / "link").symlink_to(f"to{ODD}")
    s = screen(LEFT + f"""
      const p = document.createElement('p'), t = document.createElementNS('http://www.w3.org/2000/svg', 'title'); p.textContent = 'a\\u202eb'; p.title = 'a\\u3164'; t.textContent = '\\u200b'; p.append(t, 'a\\u2066•202e\\u2069b'); document.body.append(p);
      __s.is(Object.values(__look()).filter((v) => ['a<202e>b', 'a<3164>', '<200b>'].includes(v)).length, 3, 'control: what is bare is found'); p.remove(); __watch();
      const ODD = {json.dumps(ODD)}, L = {json.dumps(line)}, NM = window.__nm = {json.dumps(bad)}, rust = {{ lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0, message: 'cannot read ' + NM, command: '/opt/' + ODD, fix: 'cargo ' + ODD }};
      const at = window.__loc = (path, line, a, b, more = {{}}) => ({{ path, start: {{ line, col: a }}, end: {{ line, col: b }}, ...more }}), lib = window.__lib = {{ path: '/lib/' + ODD + '/x.rs', label: 'lib' + ODD, rel: ODD + '/x.rs' }};
      const final = (more) => ({{ value: {{ state: 'final', server: rust, outside: 0, asked: 1, ...more }} }}), sy = (name, line, to, more = {{}}) => ({{ name, kind: 'function', location: {{ path: 'src/t.rs', start: {{ line, col: 3 }}, end: {{ line: to, col: 1 }} }}, ...more }});
      const out = {{ outside: '/lib/' + ODD, start: {{ line: 1, col: 0 }}, end: {{ line: 1, col: 0 }} }}, node = (name, line, path = 'src/t.rs', container = 'impl' + ODD) => ({{ name, kind: 'function', container, location: at(path, line, 3, 4) }});
      const found = async (path) => (await __found(path, [__p(path, 8, 3, 7, 'bad ' + ODD, {{ code: 'E' + ODD }})], {{ state: 'failed', reason: 'error in ' + NM }}));
      Object.assign(__s.fake, {{
        Languages: () => ({{ value: [rust] }}), Hover: () => __says('a ' + ODD + ' `b' + ODD + '`'), Problems: found, FolderProblems: async () => found(NM),
        References: () => final({{ items: [at('src/t.rs', 3, 7, 12, {{ preview: L }}), at(NM, 1, 3, 4, {{ preview: 'fn a() {{}}' }}), {{ ...out, source: lib, preview: 'c' + ODD }}, out] }}), Definition: (p, line) => final({{ items: [line === 1 ? at(NM, 1, 3, 4) : out] }}),
        Outline: (path) => final({{ symbols: path === 'src/t.rs' ? [sy('all' + ODD, 1, 10), sy('check' + ODD, 2, 6, {{ detail: 'fn(&str, ' + ODD }}), sy('main', 8, 10)] : [] }}), Symbols: () => final({{ symbols: [sy('load' + ODD, 1, 1, {{ container: 'in' + ODD, location: at(NM, 1, 3, 4) }})] }}),
        UseCounts: () => final({{ counts: [] }}), Semantic: () => final({{ marks: [] }}), Highlights: () => final({{ items: [] }}), WatchFile: () => ({{}}), // not the core, which would say that there is no server
        InlayTypes: () => final({{ hints: [{{ line: 9, col: 11, label: 'L["' + ODD + '"]' }}] }}),
        Calls: (p, l, c, n, side) => final({{ root: node('ch' + ODD, 2), edges: side === 'in' ? [{{ node: node('a_name_long_enough_to' + ODD, 8, 'src/t.rs', NM), sites: [] }}, {{ node: {{ ...node('far' + ODD, 1), location: out }}, sites: [] }}] : [] , ...(side === 'out' ? {{ state: 'unavailable', reason: 'no ' + ODD }} : {{}}) }}),
        ReadOutside: async () => ({{ value: {{ ...(await __s.api('ReadFile', 'src/t.rs')), path: lib.path, outside: lib }} }}), ChatAsk: async (q) => ({{ value: {{ turn: 1, attached: await __s.api('ChatAttach', q) }} }}),
      }});
      await __cr.open('src/t.rs', 'name'); document.querySelector('[data-testid=trust-band] .link').click(); await __s.sleep(150); __told('[data-testid=trust-band] li'); return Object.keys(__look()).length""")
    code = "document.querySelector('.code .cm-content').focus();"
    away = lambda sel: s.key("away", "Escape", f"!document.querySelector('{sel}')", 1)  # noqa: E731
    s.ev("the tree, the tabs, the bars", f"""
      await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust'); for (const f of [{json.dumps(f"two/x{ODD}.rs")}, {json.dumps(f"dir{ODD}/in.rs")}, __nm, 'src/t.rs']) await __cr.open(f, 'name'); await __s.sleep(700); __cr.place('check'); {code} await __s.sleep(300);
      for (const q of ['.tree .row .name', '[data-testid=tabs] .name', '[data-testid=status-path] .crumb', '.side header .repo', '[data-testid=titlebar-title]', '.cm-inlay-type']) __told(q); __told('[data-testid=tabs] .tab', undefined, 'title'); __told('[data-testid=verdict]', undefined, 'title');
      const [a, b] = [...document.querySelectorAll('.tree .row .name, [data-testid=tabs] .name')].filter((e) => e.textContent.includes('•202e')).map(__inOrder).reduce(([y, n], v) => (v ? [y + 1, n] : [y, n + 1]), [0, 0]); __want([a > 3, b], [true, 0], 'names in order'); return a""")
    s.snap("names-bars.png")
    s.ev("the link in a comment, the box, the server", "await __s.until(() => document.querySelector('.code .cm-doc-live'), 'link'); __told('.code .cm-doc-live', undefined, 'title'); __told('.code .cm-doc-prose', '\\u202e'); document.querySelector('[data-testid=lang-status]').click(); await __s.until(() => document.querySelector('[data-testid=lang-detail]'), 'detail'); __told('[data-testid=lang-detail] .warn'); __told('[data-testid=lang-detail] .dim'); __want(document.querySelector('[data-testid=lang-detail] code').textContent, 'cargo ' + " + json.dumps(ODD) + ", 'a command stays what it is'); document.querySelector('[data-testid=lang-status]').click(); return true")
    for what, key, sel in (("files", "cmd+p", ".box .item"), ("files seen lately", "cmd+e", ".box .item"), ("symbols", "alt+cmd+o", "[data-testid=symbol-open] .item"), ("the outline", "cmd+F12", "[data-testid=outline] .item")):
        s.key(what, key, "document.querySelector('.box input')", 1)
        s.ev(what, f"const i = document.querySelector('.box input'); if ('{key}' !== 'cmd+F12') {{ i.value = 'x'; i.dispatchEvent(new Event('input', {{ bubbles: true }})); }} await __s.until(() => document.querySelector('{sel}'), 'rows'); await __s.sleep(100); __told('{sel}'); if (document.querySelector('{sel} .where')) __told('{sel} .where'); return document.querySelectorAll('{sel}').length")
        away(".box input")
    s.key("search", "cmd+shift+f", "document.querySelector('[data-testid=search-field]')", 1)
    s.ev("what is found is marked, and nothing is turned", """
      const i = document.querySelector('[data-testid=search-field]'); i.value = 'admin'; i.dispatchEvent(new Event('input', { bubbles: true })); await __s.until(() => document.querySelectorAll('[data-testid=location-list] .row').length === 2 && !__cr.search().running, 'found'); __told('[data-testid=location-list] .file'); __told('[data-testid=location-list] .pv');
      const all = [...document.querySelectorAll('[data-testid=location-list] .pv')]; __want([all.map(__inOrder), all.map((e) => e.querySelector('.hit').textContent)], [[true, true], ['admin', 'admin']], 'rows'); return true""")
    s.snap("names-search.png")
    away("[data-testid=location-list]")
    s.ev("the code", f"__cr.place('check'); {code} return true")
    s.key("uses", "alt+F7", "document.querySelectorAll('[data-testid=location-list] .row').length === 4", 1)
    s.ev("a line of each", "__told('[data-testid=location-list] .file'); __told('[data-testid=location-list] .file', undefined, 'title'); __told('[data-testid=location-list] .pv'); __want([...document.querySelectorAll('[data-testid=location-list] .pv')].map(__inOrder), [true, true, true, true], 'in order'); return true")
    s.snap("names-uses.png")
    away("[data-testid=location-list]")
    s.ev("the code", f"{code} return true")
    s.key("a peek", "alt+shift+ ", "document.querySelector('.code .cm-peek .cm-line')", 1)
    s.ev("its rows", "__told('.cm-peek-row'); __told('.cm-peek-row', undefined, 'title'); return true")
    s.key("the next", "ArrowDown", "document.querySelector('.cm-peek-head').textContent.includes('2/4')", 1)
    s.ev("its head", "__told('.cm-peek-head'); __told('.cm-peek .cm-specialChar, .cm-peek .cm-line', '•'); return true")
    s.key("one that is not read", "ArrowUp", "document.querySelector('.cm-peek-head').textContent.includes('1/4')", 1)
    s.key("the last", "ArrowDown", "document.querySelector('.cm-peek-head').textContent.includes('4/4')", 4)
    s.ev("why not", "__told('.cm-peek-note'); return true")
    away(".cm-peek")
    s.ev("a box", "__to([...document.querySelectorAll('.code .cm-line')].findIndex((l) => l.textContent.includes('main')) + 1, 4); await __s.until(__box, 'box'); __told('.code [data-testid=hover]', '\\u202e'); __s.press(document.querySelector('.code .cm-content')); __cr.place('check'); " + code + " return true")
    s.key("calls", "ctrl+alt+h", "document.querySelectorAll('[data-testid=relation-panel] g.node').length > 3", 1)
    s.ev("a picture", "__told('[data-testid=relation-panel] .node .name', '•'); __told('[data-testid=relation-panel] .node .where', '•'); __told('[data-testid=relation-panel] .node title'); __told('[data-testid=relation-panel] header .subject'); return [...document.querySelectorAll('[data-testid=relation-panel] .node .name')].map((e) => e.textContent)", "picture")
    s.snap("names-picture.png")
    s.ev("and its list", "__cr.relPanel().setMode('list'); await __s.until(() => document.querySelector('[data-testid=relation-list] .lrow'), 'list'); __told('[data-testid=relation-list] code'); __told('[data-testid=relation-list] .where'); return true")
    away("[data-testid=relation-panel]")
    s.key("errors", "cmd+6", "document.querySelector('[data-testid=problem-list] .row')", 1)
    s.ev("of the file, of the folder", "for (const q of ['.msg', '.code', '[data-testid=problems-why]']) __told('[data-testid=problem-list] ' + q); document.querySelector('[data-testid=problems-folder]').click(); await __s.until(() => document.querySelector('[data-testid=problem-list] .file'), 'folder'); __told('[data-testid=problem-list] .file'); return true")
    away("[data-testid=problem-list]")
    s.ev("the code", f"__cr.place('check'); {code} return true")
    s.key("a definition far away", "cmd+b", "document.querySelector('[data-testid=notice]')", 1)
    s.ev("the notice, and a file of a library", "__told('[data-testid=notice]'); await __cr.open(__lib.path, 'name'); await __s.until(() => document.querySelector('[data-testid=outside-band]'), 'band'); await __s.sleep(300); __told('[data-testid=outside-band]'); __told('[data-testid=outside-band] b'); __told('[data-testid=status-path]'); __told('[data-testid=tabs] .beside'); return true")
    s.ev("at the side", "await __cr.beside(__nm, 1); await __s.sleep(300); __told('[data-testid=side-pane] .name'); __told('[data-testid=side-pane] .name', undefined, 'title'); await __cr.open(__nm, 'name'); return true")
    s.key("the conversation", "ctrl+alt+c", "document.querySelector('[data-testid=chip-file]')", 1)
    s.ev("a file that goes along", """
      __told('[data-testid=chip-file]'); __told('[data-testid=chip-file]', undefined, 'title'); const i = document.querySelector('[data-testid=chat-input]'); i.value = 'why'; i.dispatchEvent(new Event('input', { bubbles: true })); await __s.sleep(50); document.querySelector('[data-testid=chat-send]').click();
      await __s.until(() => document.querySelector('[data-testid=chat-sent-with]'), 'question'); __told('[data-testid=chat-sent-with]'); return true""")
    s.key("away", "ctrl+alt+c", "!document.querySelector('[data-testid=chat]')", 1)
    for f, sel in ((f"b{ODD}.bin", ".note-wrap section"), (f"no{ODD}.rs", ".note-wrap section")):
        s.ev("not text, or not there", f"await __cr.open({json.dumps(f)}, 'name'); await __s.sleep(200); __told('{sel}'); return document.querySelector('{sel}').textContent.length")
    s.ev("a picture's name", f"await __cr.open({json.dumps(f'p{ODD}.png')}, 'name'); await __s.until(() => document.querySelector('[data-testid=image]')?.dataset.size, 'image'); __told('[data-testid=image] [role=img]', undefined, 'aria-label'); await __cr.open('src/t.rs', 'name'); return true")
    s.key("the inbox", "cmd+0", "document.querySelectorAll('[data-testid=change-list] .row').length > 6 && !document.querySelector('[data-testid=change-inbox] .spin')", 1)
    s.ev("its rows", "await __s.sleep(300); __told('[data-testid=change-list] .file .name', 'x•gnp••••.rs'); __told('[data-testid=change-list] .file .name', undefined, 'title'); __told('[data-testid=change-list] .row.row .name', undefined, 'title'); return [...document.querySelectorAll('[data-testid=change-list] .row')].map((e) => __plain(e.textContent).replace(/\\s+/g, ' '))", "inbox")
    s.snap("names-inbox.png")
    s.ev("every change of them", """
      const list = document.querySelector('[data-testid=change-list]'), title = new Set(); for (let i = 0; i < list.querySelectorAll('.row').length; i++) { __s.press(list.querySelectorAll('.row')[i]); await __s.sleep(150); const p = document.querySelector('[data-testid=change-pane]'); if (p) for (const n of p.querySelectorAll('.note, dd, .title, .text')) if (/•202e/.test(n.textContent)) title.add(n.tagName === 'DD' ? 'dd' : n.classList[0]); }
      const told = [...title].sort(); if (told.join() !== 'dd,note,text,title') __none.push('the change pane tells only of ' + told); return told""", "changes")
    s.snap("names-change.png")
    s.key("commits", "cmd+shift+0", "document.querySelector('[data-testid=change-commits] .commit')", 1)
    s.ev("a subject", "__told('[data-testid=change-commits] .commit .subject', '•3164'); return document.querySelector('[data-testid=change-commits] .commit').textContent", "commit")
    s.ev("nothing is left as it is", "await __s.sleep(100); Object.assign(__bare, __look()); if (Object.keys(__bare).length || __none.length) throw new Error('left as they are: ' + JSON.stringify(__bare, null, 1) + '\\nnot told: ' + __none.join('\\n')); return true")
    got = run("names", s, repo, "data-names", size="1400x900", query="&titlebar=1")
    # with no folder yet: those of before, and where the settings are
    s = Steps([{"wait": "window.__cr && document.querySelector('.recent button')", "timeout": 15000, "label": "ready"}])
    s.ev("help", SCREEN)
    s.ev("setup", LEFT + f"""__watch(); const row = await __s.until(() => document.querySelector('.recent button'), 'recent folders'); __told('.recent button'); __told('.recent button', undefined, 'title'); return row.textContent.length""")
    s.key("settings", "cmd+,", "document.querySelector('[data-testid=settings]')", 1)
    s.ev("nothing is left as it is", "await __s.sleep(200); __told('[data-testid=set-fixed] .path'); if (Object.keys(__bare).length || __none.length) throw new Error('left as they are: ' + JSON.stringify(__bare, null, 1) + '\\nnot told: ' + __none.join('\\n')); return true", "before")
    return {**got, **run("names-none", s, None, f"data-none{ODD}", settings={"recentRepos": [str(repo)], "reopen": False})}


def chunk(name: bytes, body: bytes) -> bytes:
    return struct.pack(">I", len(body)) + name + body + struct.pack(">I", zlib.crc32(name + body))


def png(*extra: bytes) -> bytes:
    rows = b"".join(b"\0" + b"\x20\x80\xff" * 64 for _ in range(64))
    return b"\x89PNG\r\n\x1a\n" + b"".join((chunk(b"IHDR", struct.pack(">IIBBBBB", 64, 64, 8, 2, 0, 0, 0)), *extra, chunk(b"IDAT", zlib.compress(rows)), chunk(b"IEND", b"")))


def jpeg(side: int, scans: int) -> bytes:
    """A whole progressive JPEG that goes over its pixels again and again (as scans() in internal/repo/image_test.go)."""
    def seg(m, b):
        return bytes([0xFF, m]) + struct.pack(">H", len(b) + 2) + b

    def pack(bits):
        bits += "1" * (-len(bits) % 8)
        return bytes(int(bits[i:i + 8], 2) for i in range(0, len(bits), 8)).replace(b"\xff", b"\xff\0")
    table = bytes([1, 1] + [0] * 14)
    blocks, most = ((side + 7) // 8) ** 2, 2**15 - 1
    b = b"\xff\xd8" + seg(0xDB, b"\0" + b"\1" * 64) + seg(0xC2, struct.pack(">BHHB", 8, side, side, 1) + b"\1\x11\0")
    b += seg(0xC4, b"\0" + table + b"\0\1") + seg(0xC4, b"\x10" + table + b"\xe0\0") + seg(0xDA, b"\1\1\0\0\0\0") + pack("0" * blocks)
    return b + (seg(0xDA, b"\1\1\0\1\x3f\0") + pack(("0" + "1" * 14) * (blocks // most) + "10" * (blocks % most))) * (scans - 1) + b"\xff\xd9"


def pictures():
    """Small pictures that take the web view long."""
    repo = folder("pictures")
    text = chunk(b"zTXt", b"Comment\0\0" + zlib.compress(b"A" * 7_900_000, 9))
    for name, b in {"ten.jpg": jpeg(6320, 10), "scans.jpg": jpeg(6320, 991), "text.png": png(*[text] * 900), "plain.png": png()}.items():
        (repo / name).write_bytes(b)
    s = screen("""
      window.__show = async (path) => { const box = () => document.querySelector('[data-testid=image]'), why = () => document.querySelector('[data-testid=image-why]')?.textContent ?? '';
        const ms = await __stop(async () => { __cr.open(path, 'name'); await __s.until(() => box()?.dataset.path === path && (box().dataset.size || why()), path, 60000); await __s.sleep(100); }); return [box().dataset.size, why(), ms]; }; return true""")
    s.ev("pictures", """
      const got = {}; for (const f of ['plain.png', 'ten.jpg', 'scans.jpg', 'text.png']) got[f] = await __show(f);
      __s.is([got['plain.png'][0], got['ten.jpg'][0], got['text.png'][0]], ['64x64', '6320x6320', '64x64'], 'drawn'); __s.ok(!got['scans.jpg'][0] && got['scans.jpg'][1].includes('그리지 않습니다'), got);
      __s.ok(Object.values(got).every((g) => g[2] < 1000), 'the screen stood still: ', got); return got""", "pictures")
    return run("pictures", s, repo, "data-pictures")


RUNS = [errors, box, keys, rows, unseen, dense, words, names, pictures]
with ThreadPoolExecutor(2) as pool:
    jobs = {f.__name__: pool.submit(f) for f in RUNS if not only or f.__name__ in only}
    saved = {}
    for n, j in jobs.items():
        try:
            saved[n] = j.result()
        except Exception as e:  # noqa: BLE001 - the others are still to be told of
            check(False, f"{n}: {type(e).__name__} {e}")
print(json.dumps(saved, ensure_ascii=False, indent=1))
sys.exit(1 if bad else 0)

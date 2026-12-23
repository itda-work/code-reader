"""The code surface where a repository, a server or a slow answer can break it, in the real WebKit view
(tools/e2e/surface.sh). What a language server says is made up in the page (__s.fake); the folder, the
file changes and the pictures are real."""
import json
import struct
import sys
import zlib
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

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
    s.append({"label": "a change has the screen ask again", "sh": f"python3 -c \"open('{out}/keys/src/names.rs', 'a').write('// more\\n')\""})
    s.wait("it runs", "document.querySelector('[data-testid=problems-says]').dataset.state === 'running'")
    s.ev("and the keyboard is where it was", """
      const b = document.querySelector('[data-testid=check-now]'); __s.is(document.activeElement === b, true, 'focus ' + __s.focus()); __s.is(b.getAttribute('aria-disabled'), 'true', 'off'); return true""")
    s.key("pressed again it does nothing", " ", "__key.code === 'Space'", 1)
    s.ev("not asked twice", "await __s.sleep(100); __s.is(__s.calls('CheckNow').length, 1, 'asked'); return true")
    s.key("esc closes the list", "Escape", "!document.querySelector('[data-testid=problem-list]')", 1)
    return run("keys", s, folder("keys"), "data-keys")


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


RUNS = [errors, box, keys, pictures]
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

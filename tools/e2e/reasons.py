"""Run by tools/e2e/reasons.sh <out> [names…]: what was written along with a change (3 c).

`rows`, `off`, `narrow`, `keys`, `still` and `gone` have answers made up in the page, so that they can be late
or hold what a repository seldom does: what is tested is the screen. `job`,
`bound` and `speed` have those of the real core.
"""
import json
import re
import sys
from concurrent.futures import ThreadPoolExecutor

import reasons_fixture as fixture
from changes_lib import CHECK_TEXT, Steps, begin, bad, check, here, out, run

only = sys.argv[2:]

PAGE = r"""
window.__real = window.fetch.bind(window);
window.__asked = []; window.__fake = {}; window.__hold = null;
window.fetch = async (u, o) => {
  const m = String(u).split('/').pop(), args = o?.body ? JSON.parse(o.body) : [];
  __asked.push([m, args]);
  const hold = m === 'ChangeReasons' ? __hold : null;
  const r = __fake[m] ? new Response(JSON.stringify({ value: __fake[m](...args) })) : __real(u, o);
  if (hold) await hold.p;
  return r;
};
window.__r = {
  box: () => document.querySelector('.change .body'),
  rows: () => __t.c().pane?.reasons.rows ?? [],
  // where a line of code is on the screen, by its text
  y: (text) => { const l = [...document.querySelectorAll('.change .line')].find((x) => x.querySelector('.text').textContent.includes(text)); return l ? l.getBoundingClientRect().top : null; },
  changed: () => document.querySelector('.change .line.old, .change .line.new').getBoundingClientRect().top,
  why: (g) => document.querySelector(`.change .why[data-group="${g}"]`),
  hold: () => { let go; const p = new Promise((r) => (go = r)); __hold = { p, go }; },
  go: async () => { __hold.go(); __hold = null; await __t.sleep(80); },
  at: () => { const a = document.activeElement; return !a || a === document.body ? 'nothing' : a === __r.box() ? 'pane' : a.dataset.group ? 'row ' + a.dataset.group : a.textContent; },
  // the first line that is wholly in sight
  first: () => { const t = __r.box().getBoundingClientRect().top; return [...document.querySelectorAll('.change .line, .change .reason')].filter((e) => e.getBoundingClientRect().top >= t - 1).sort((a, b) => a.getBoundingClientRect().top - b.getBoundingClientRect().top)[0].querySelector('.text, .words, button').textContent; },
  // the row of a group, that far under the top
  show: async (g, up) => { const b = __r.box(); for (b.scrollTop = 0; !__r.why(g); b.scrollTop += 300) { await __t.sleep(30); if (b.scrollTop + b.clientHeight >= b.scrollHeight - 1 && !__r.why(g)) throw new Error('no row ' + g); } b.scrollTop = __r.why(g).closest('.reason').offsetTop - up; await __t.sleep(60); return __r.why(g); },
  asked: (m) => __asked.filter((a) => a[0] === m),
  near: (a, b, m) => __t.ok(a !== null && b !== null && Math.abs(a - b) < 0.01, `${m}: ${a} and ${b}`),
};
const r = await __t.api('SetTrust', true); return r.error ?? null
"""
# An answer to any question: a commit with a body for the first group, two for the second, and so on.
ANSWERS = r"""
const none = { commits: [], uncommitted: 0, before: 0, unknown: 0, removedBy: '' };
const kinds = [{ commits: [0] }, { commits: [1, 2] }, { uncommitted: 2 }, { uncommitted: 1, before: 4 }, { commits: [1] }, { unknown: 2 }, { removedBy: '' }];
window.__title = 'Stop at 100 degrees'; window.__body = null; window.__first = null; window.__last = null;
__fake.ChangeReasons = (set, path, token, name, hunks) => ({ state: 'ok', reason: '', moreTests: 0, tests: [{ name: 'TestLimit', path: 'src/other.go', line: 3 }],
  hunks: hunks.map((h, i) => ({ ...none, ...((!i && __first) || (i === hunks.length - 1 && __last) || kinds[i % kinds.length]) })),
  commits: [{ hash: 'f44a34e' + '0'.repeat(33), title: __title, body: __body ?? ['The sensor gave 130 degrees twice.', '', '\u202eright <img src=x onerror=window.__pwned=1>'], more: __body ? 0 : 2, titleOnly: false },
    { hash: 'a1b2c3d' + '0'.repeat(33), title: 'Only a title', body: [], more: 0, titleOnly: false }, { hash: 'b1b2c3d' + '0'.repeat(33), title: '', body: [], more: 0, titleOnly: true }] });
return true
"""
ON = "__t.c().pane?.reasons.on"


def kettle(name):
    """The folder of 25 changes, at the kettle, with the rows on."""
    repo = out / name
    fixture.many(repo)
    s = begin()
    s.ev("trust", PAGE)
    s.ev("answers", ANSWERS)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.key("to the kettle", "F7", "document.querySelector('.change .line.new .text span')", 1)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('쓴 커밋')", 1)
    return repo, s


def edit(s, repo, label, a, b, path="src/kettle.go"):
    """The file on the disk is another one, and the pane has asked for it."""
    s.ev("so many were asked", "__r.n = __r.asked('ChangeReasons').length; return true")
    s.append({"label": label, "sh": f"python3 -c \"p='{repo}/{path}'; s=open(p).read(); assert '{a}' in s; open(p,'w').write(s.replace('{a}', '{b}', 1))\""})
    s.wait("asked again", "__r.asked('ChangeReasons').length > __r.n && __t.still() && __r.rows().length && !__r.rows()[0].includes('찾는 중')")
    s.append({"sleep": 200})


def rows():
    repo = out / "rows"
    fixture.many(repo)
    s = begin()
    s.ev("trust", PAGE)
    s.ev("answers", ANSWERS)
    s.key("without the inbox the key does nothing", "alt+cmd+y")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.key("without the pane neither", "alt+cmd+y")
    s.key("to the kettle", "F7", "__t.c().pane?.path === 'src/kettle.go' && document.querySelector('.change .line.new')", 1)
    s.wait("the language is known", "document.querySelector('.change .line .cm-doc-comment, .change .line .text span')")
    s.wait("the list is still", "__t.still() && !document.querySelector('.inbox .spin')")
    s.ev("off at first, and nothing is asked", f"__t.ok(!{ON} && !document.querySelector('.reason') && !__r.asked('ChangeReasons').length, 'on'); __r.y0 = __r.changed(); __r.list = document.querySelector('.inbox').innerHTML; __r.counts = JSON.stringify(__t.c().counts); __r.lines = JSON.stringify(__t.c().pane.lines); return __r.y0", "y0")

    # the answer is late: its place is there from the start (7)
    s.ev("hold the answer", "__r.hold(); return true")
    s.key("on", "alt+cmd+y", f"{ON} && document.querySelector('.reason')", 1)
    s.ev("it waits, and there is one row under each change", """
const rs = __r.rows(); __t.ok(rs.length === 25 && rs.every((x) => x === '근거를 찾는 중…'), JSON.stringify(rs));
__r.y1 = __r.changed(); __r.near(__r.y1, __r.y0, 'the first changed line moved'); __r.after = __r.y('return 1');
const w = __r.why(0).getBoundingClientRect(), l = [...document.querySelectorAll('.change .line.new')][1].getBoundingClientRect();
__r.near(w.top, l.bottom, 'the row is not under its change'); __r.near(w.height, l.height, 'its height'); return [w.height, __r.after]""", "waiting")
    s.key("reading goes on meanwhile: the page turns", "Tab")
    s.ev("the answer", "await __r.go(); return __r.rows()", "words")
    s.ev("nothing moved", "__r.near(__r.changed(), __r.y0, 'the first changed line'); __r.near(__r.y('return 1'), __r.after, 'the line under the row'); __t.ok(JSON.stringify(__t.c().pane.lines) === __r.lines, 'probe lines'); return true")
    s.ev("few rows are drawn", "const n = __t.c().pane.drawn, d = document.querySelectorAll('.change .line, .change .reason').length; __t.ok(n < 80 && d === n, [n, d]); return [n, __t.c().pane.lines.length]", "drawn")
    s.ev("the list knows nothing of it", "const now = document.querySelector('.inbox').innerHTML; let i = 0; while (i < now.length && now[i] === __r.list[i]) i++; __t.ok(now === __r.list, 'the list changed: ' + __r.list.slice(i - 80, i + 60) + ' ==> ' + now.slice(i - 80, i + 60)); __t.ok(JSON.stringify(__t.c().counts) === __r.counts, 'counts'); return true")

    # sideways (7)
    s.ev("600 px to the right it is where it was", "const a = __r.why(0).getBoundingClientRect(), c = __r.changed(); const line = () => document.querySelector('.change .line .no').getBoundingClientRect().left, l = line(); __r.box().scrollLeft = 600; await __t.sleep(100); const b = __r.why(0).getBoundingClientRect(); __t.ok(__r.box().scrollLeft === 600, 'control: it did not scroll'); __r.near(l - line(), 600, 'control: the code'); __r.near(a.left, b.left, 'left'); __r.near(a.width, b.width, 'width'); __r.box().scrollLeft = 0; await __t.sleep(60); return b.left", "sticky")

    # open and close, by the keys, and nothing leaks to the pane
    s.ev("to the first row", "__r.box().focus(); return true")
    s.key("Tab", "Tab", "document.activeElement === __r.why(0)", 1)
    s.ev("before", "__r.p = __r.why(0).getBoundingClientRect().top; __r.top = __r.box().scrollTop; __r.next = __r.y('return 1'); return true")
    s.key("Enter opens it", "Enter", "__t.c().pane?.reasons.open.length === 1", 1)
    s.ev("the texts, and the row stays", CHECK_TEXT + """
__r.near(__r.why(0).getBoundingClientRect().top, __r.p, 'the pressed row'); __r.near(__r.box().scrollTop, __r.top, 'scrolled');
const d = __t.c().pane.reasons.details[0], t = [...document.querySelectorAll('.detail')].map((x) => x.textContent).join('|');
__t.ok(t.includes('The sensor gave') && t.includes('•202e') && t.includes('<img') && !document.querySelector('.detail img'), t); return d""", "details")
    s.snap("open.png")
    s.key("Space closes it", " ", "__t.c().pane?.reasons.open.length === 0", 1)
    s.ev("all is where it was", "__r.near(__r.why(0).getBoundingClientRect().top, __r.p, 'the pressed row'); __r.near(__r.box().scrollTop, __r.top, 'Space turned the page'); __r.near(__r.y('return 1'), __r.next, 'the code under it'); return true")
    s.key("Enter again", "Enter", "__t.c().pane?.reasons.open.length === 1", 1)
    s.ev("to the comment", "const b = [...document.querySelectorAll('.detail.comment button')][0]; __t.ok(b.textContent.includes('// why 0'), b.textContent); __r.box().scrollTop = b.closest('.reason').offsetTop - 5; await __t.sleep(60); __t.ok(__r.y('// why 0') === null || __r.y('// why 0') < __r.box().getBoundingClientRect().top, 'control: in sight'); b.click(); await __t.sleep(100); const y = __r.y('// why 0') - __r.box().getBoundingClientRect().top; __t.ok(y >= 0 && y < 300 && document.querySelector('.line.marked .text').textContent.includes('why 0'), y); return y", "toComment")
    s.key("the keys are the pane's again: Enter is the code", "Enter", "!__t.c().pane && __cr.state().path === 'src/kettle.go'", 1)
    s.ev("at the first changed line", "await __t.sleep(100); const t = __cr.lineText(__cr.lsp().caret.line); __t.ok(t.includes('// why 0'), t); return t", "place")
    s.key("back", "cmd+Enter", "document.querySelector('.reason')", 1)

    # near the end nothing is left under it, and the row must not move
    s.ev("the last row opened and closed at the very end", """
const b = __r.box(); b.scrollTop = 1e9; await __t.sleep(80); const g = 24;
__r.why(g).click(); await __t.sleep(80); b.scrollTop = 1e9; await __t.sleep(80); __t.ok(__r.why(g), 'in sight');
const p = __r.why(g).getBoundingClientRect().top; __r.why(g).click(); await __t.sleep(120); __r.near(__r.why(g).getBoundingClientRect().top, p, 'the closed row'); b.scrollTop = 0; await __t.sleep(80); return p""", "atEnd")
    # Tab goes through all of them, those that are not drawn yet too
    s.ev("from the top", "__r.box().focus(); return true")
    s.key("Tab to the last row", "Tab", "document.activeElement?.dataset?.group === '24'", 60)
    s.key("and back", "shift+Tab", "document.activeElement?.dataset?.group === '0'", 60)
    s.ev("a row scrolled away gives the keys to the pane", "__r.box().scrollTop = 1500; await __t.sleep(120); __t.ok(document.activeElement === __r.box(), document.activeElement.className); __r.box().scrollTop = 0; await __t.sleep(60); return true")

    # other letters: the same row stays at the top (all are as high as a line)
    s.ev("a row at the top", "const b = __r.box(); b.scrollTop = __r.why(1) ? __r.why(1).closest('.reason').offsetTop : 0; await __t.sleep(80); __r.g = b.scrollTop / 23; __t.ok(__r.g > 5 && Number.isInteger(__r.g), __r.g); return __r.g")
    s.key("bigger", "cmd+=", "__cr.shell().lineHeight > 23", 1)
    s.ev("it is still there", "await __t.sleep(100); const h = __cr.shell().lineHeight, t = __r.why(1).getBoundingClientRect().top - __r.box().getBoundingClientRect().top; __t.ok(Math.abs(__r.box().scrollTop / h - __r.g) < 0.1 && Math.abs(t) < 2, [__r.box().scrollTop / h, t]); return h", "bigger")
    s.key("as before", "ctrl+0", "__cr.shell().lineHeight === 23", 1)
    s.ev("to the top", "__r.box().scrollTop = 0; await __t.sleep(60); return true")

    # a test beside it
    s.ev("open the first and choose the test", "if (!__t.c().pane.reasons.open.length) __r.why(0).click(); await __t.sleep(80); const b = document.querySelector('.detail.test button'); b.click(); return b.textContent", "test")
    s.wait("it is at the side, and the change is still here", "__cr.shell().side?.path === 'src/other.go' && __t.c().pane?.path === 'src/kettle.go'")
    s.key("the side pane away", "cmd+\\", "!__cr.shell().side", 1)

    # the file moves on the disk: asked again, and one stays where one was (screen)
    s.ev("somewhere in the middle, the third open", """
if (__t.c().pane.reasons.open.length) __r.why(0).click();
__r.box().scrollTop = __r.why(2).closest('.reason').offsetTop - 100; await __t.sleep(60); __r.why(2).click(); await __t.sleep(80);
__r.st = __r.box().scrollTop; __r.n = __r.asked('ChangeReasons').length; __r.token = __r.asked('ChangeReasons').at(-1)[1][2]; __r.d = JSON.stringify(__t.c().pane.reasons.details); return __r.st""")
    s.append({"label": "the last change is another one", "sh": f"python3 -c \"p='{repo}/src/kettle.go'; s=open(p).read(); open(p,'w').write(s.replace('return 24 + 1', 'return 24 + 2'))\""})
    s.wait("asked again for the new text", "__r.asked('ChangeReasons').at(-1)[1][2] !== __r.token && __t.still()")
    s.ev("scrolled and open as before", "await __t.sleep(200); __r.near(__r.box().scrollTop, __r.st, 'scrolled'); __t.ok(__t.c().pane.reasons.open.join() === '2' && JSON.stringify(__t.c().pane.reasons.details) === __r.d, 'open'); return true")

    # late answers (9)
    s.key("the next row", "alt+cmd+ArrowDown", "__t.c().pane?.path === 'src/other.go'", 1)
    s.wait("its row", "__r.rows().length === 1 && __r.rows()[0].includes('쓴 커밋')")
    s.ev("the answer for the kettle will be late", "__r.hold(); __r.late = __hold; return true")
    s.key("back to it", "alt+cmd+ArrowUp", "__t.c().pane?.path === 'src/kettle.go'", 1)
    s.ev("another title from now on", "await __t.sleep(100); __hold = null; __title = 'Another one'; return true")
    s.key("and away before it came", "alt+cmd+ArrowDown", "__t.c().pane?.path === 'src/other.go' && __r.rows()[0]?.includes('Another one')", 1)
    s.ev("it comes, and is not drawn", "__r.late.go(); await __t.sleep(120); __t.ok(__r.rows().length === 1 && __r.rows()[0].includes('Another one'), __r.rows()); return true")
    s.ev("a failure is said", "__fake.ChangeReasons = () => ({ state: 'failed', reason: '만든 까닭', hunks: null, commits: null, tests: null, moreTests: 0 }); return true")
    s.key("to the kettle", "alt+cmd+ArrowUp", "__r.rows()[0] === '근거를 읽지 못함: 만든 까닭'", 1)

    # off: as it was
    s.ev("at the top", "__r.box().scrollTop = 0; await __t.sleep(60); return true")
    s.ev("off, with the letter of a Korean layout", "window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ㅛ', code: 'KeyY', altKey: true, metaKey: true, bubbles: true, cancelable: true })); await __t.sleep(60); return true")
    s.wait("it is off", f"{ON} === false && !document.querySelector('.reason')")
    s.append({"label": "the text of before", "sh": f"python3 -c \"p='{repo}/src/kettle.go'; s=open(p).read(); open(p,'w').write(s.replace('return 24 + 2', 'return 24 + 1'))\""})
    s.wait("it is there", "__t.c().pane.lines.some((l) => l.includes('return 24 + 1')) && __t.still()")
    s.ev("where the keys were", "document.querySelector('.inbox .list').focus(); await __t.sleep(100); return true")
    # the turn itself, in the middle of the code
    s.ev("scroll", "__r.box().scrollTop = 1234; await __t.sleep(60); __r.l = document.elementFromPoint(__r.box().getBoundingClientRect().left + 200, __r.box().getBoundingClientRect().top + 2).closest('.line').textContent; __r.ly = [...document.querySelectorAll('.change .line')].find((x) => x.textContent === __r.l).getBoundingClientRect().top; return __r.l", "middle")
    s.key("on in the middle", "alt+cmd+y", "document.querySelector('.reason')", 1)
    s.ev("the line at the top stays", "await __t.sleep(60); __r.near([...document.querySelectorAll('.change .line')].find((x) => x.textContent === __r.l).getBoundingClientRect().top, __r.ly, 'the line'); return __r.box().scrollTop", "onInMiddle")
    s.ev("off with the button", "document.querySelector('[data-testid=change-reasons]').click(); await __t.sleep(60); __r.near(__r.box().scrollTop, 1234, 'scrolled'); return true")
    res = run("rows", s, repo, "data-rows")
    if res.get("words"):
        w = res["words"]
        for i, want in enumerate(["쓴 커밋 f44a34e “Stop at 100 degrees”, 본문 5줄 · 새 주석 1 · 새 시험 1", "커밋 2개가 씀 · 새 주석 1 · 새 시험 1", "커밋 안 됨 · 새 주석 1 · 새 시험 1",
                                  "커밋 안 됨 · 기준 앞의 커밋이 쓴 줄 4 · 새 주석 1 · 새 시험 1", "쓴 커밋 a1b2c3d “Only a title” · 새 주석 1 · 새 시험 1", "이 줄을 쓴 커밋을 알 수 없음 · 새 주석 1 · 새 시험 1"]):
            check(w[i] == want, f"rows: {w[i]!r} is not {want!r}")
    return res


def off():
    """Turned on, read and turned off again, the screen is as it was."""
    repo = out / "off"
    fixture.many(repo)
    s = begin()
    s.ev("trust", PAGE)
    s.ev("answers", ANSWERS)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.key("to the kettle", "F7", "document.querySelector('.change .line.new .text span')", 1)
    s.append({"sleep": 500})
    for at, top in (("top", 0), ("middle", 1234), ("end", 10 ** 9)):
        s.ev(at, f"__r.box().scrollTop = {top}; await __t.sleep(100); return __r.box().scrollTop")
        s.snap(f"off-{at}-before.png")
        s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('쓴 커밋')", 1)
        s.snap(f"off-{at}-control.png")
        s.ev("the last that is drawn opened and closed", "for (let i = 0; i < 2; i++) { [...document.querySelectorAll('.why')].at(-1).click(); await __t.sleep(60); } return true")
        s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
        s.snap(f"off-{at}-after.png")
    res = run("off", s, repo, "data-off")
    for at in ("top", "middle", "end"):
        shots = [out / f"off-{at}-{n}.png" for n in ("before", "after", "control")]
        if all(p.exists() for p in shots):
            a, b, c = (p.read_bytes() for p in shots)
            check(a == b, f"off is not as it was before, at the {at}")
            check(a != c, f"control: on does not show in a picture, at the {at}")
        else:
            check(False, f"no pictures of the {at}")
    return res


def narrow():
    """The conversation open in a small window: 340 px for the pane."""
    repo = out / "narrow"
    fixture.many(repo)
    s = begin()
    s.ev("trust", PAGE)
    s.ev("answers", ANSWERS + "")
    s.ev("a long title", "__title = 'A title that is a good deal longer than what there is room for in a pane as narrow as this'; await __t.api('SetChatPanel', { open: true, width: 400, noticed: true }); return true")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.key("the conversation", "ctrl+alt+c", "document.querySelector('.chat')", 1)
    s.ev("the keys are the list's", "document.querySelector('.inbox .list').focus(); return true")
    s.key("to the kettle", "F7", "document.querySelector('.change .line.new')", 1)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('f44a34e')", 1)
    s.ev("where it comes from is in sight, and the counts", """
const w = __r.why(0), b = w.getBoundingClientRect(), p = w.children; const inside = (e) => { const x = e.getBoundingClientRect(); return x.left >= b.left && x.right <= b.right; };
const t = w.querySelector('.subject'); __t.ok(t.scrollWidth > t.clientWidth, 'control: the title fits'); __t.ok(p[1].textContent.includes('f44a34e') && inside(p[1]), 'the commit is cut'); __t.ok(w.title.includes('as narrow as this'), 'title');
return [__r.box().clientWidth, inside(p[3]), p[3].textContent]""", "narrow")
    s.snap("narrow.png")
    # who took lines away, and lines that are not committed: more than there is room for
    s.ev("a mixed one", "__title = 'Stop at 100 degrees'; __first = { commits: [0], uncommitted: 4, before: 5 }; return true")
    s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('커밋 안 된 줄 4')", 1)
    s.ev("its title is still there, and the end shows that it is cut", """
const w = __r.why(0), b = w.getBoundingClientRect(), t = w.querySelector('.subject'), e = w.lastElementChild;
__t.ok(t.clientWidth >= 23, 'title ' + t.clientWidth); __t.ok(e.scrollWidth > e.clientWidth, 'control: all of it fits');
__t.ok(e.getBoundingClientRect().right <= b.right && getComputedStyle(e).textOverflow === 'ellipsis', 'cut without a sign'); return [t.clientWidth, e.clientWidth, e.scrollWidth]""", "mixed")
    s.snap("narrow-mixed.png")
    s.ev("a test is not opened where nobody would see it", "__r.why(0).click(); await __t.sleep(80); document.querySelector('.detail.test button').click(); await __t.sleep(200); __t.ok(!__cr.shell().side && __cr.lsp().notice.includes('창이 좁아 옆 면에서 열지 않았습니다'), __cr.lsp().notice); return __cr.lsp().notice", "said")
    return run("narrow", s, repo, "data-narrow", size="1000x600")


def keys():
    """Where the keys are: never nowhere, and Tab goes to what is not drawn yet."""
    repo, s = kettle("keys")
    pane = "await __t.sleep(100); __t.ok(__r.at() === 'pane', __r.at()); return true"
    s.ev("on a row", "__r.why(0).focus(); __t.ok(__r.at() === 'row 0', __r.at()); return true")
    s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
    s.ev("off: the pane has the keys", pane)
    s.key("and they work", "ArrowDown", "__r.box().scrollTop > 0", 3)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('쓴 커밋')", 1)
    for i, kind in enumerate(("comment", "test")):
        s.ev(f"on the link of a {kind}", f"__r.box().scrollTop = 0; await __t.sleep(60); if (!__t.c().pane.reasons.open.length) __r.why(0).click(); await __t.sleep(60); const b = document.querySelector('.detail.{kind} button'); b.focus(); __t.ok(__r.at() === b.textContent, __r.at()); return true")
        edit(s, repo, "far away", f"return 24 + {i + 1}", f"return 24 + {i + 2}")
        s.ev(f"the link of a {kind} was drawn anew: it has the keys", f"await __t.sleep(100); __t.ok(__r.at() === document.querySelector('.detail.{kind} button').textContent, __r.at()); return true")
    s.ev("control: on a row", "__r.why(0).focus(); return true")
    edit(s, repo, "far away", "return 24 + 3", "return 24 + 4")
    s.ev("control: the row keeps them", "__t.ok(__r.at() === 'row 0', __r.at()); return true")

    # lines come above it, and a change: the same row has the keys, by whatever number, and Enter is its own
    def at_two(label, a, b, g):
        s.ev(label, "(await __r.show(2, 300)).focus({ preventScroll: true }); __r.st = __r.box().scrollTop; return true")
        edit(s, repo, label, a, b)
        s.ev(f"{label}: row {g}", f"__t.ok(__r.at() === 'row {g}', __r.at()); return true")
        s.key("Enter", "Enter", f"__t.c().pane?.reasons.open.includes({g})", 1)
        s.key("and closed", "Enter", f"!__t.c().pane?.reasons.open.includes({g})", 1)
    at_two("a line in the first change", "return 0 + 1", "return 0 + 1; more()\\n\\tmore()", 2)
    at_two("lines at the top, near the first change", "package kettle", "package kettle; var lid = 1", 2)
    at_two("another change between", "// 1.4", "// 1.5 or so", 3)
    edit(s, repo, "without it", "// 1.5 or so", "// 1.4")
    edit(s, repo, "without the one at the top", "package kettle; var lid = 1", "package kettle")
    s.ev("the text of a link that goes away", "for (const g of [...__t.c().pane.reasons.open]) (await __r.show(g, 100)).click(); __r.box().scrollTop = 0; await __t.sleep(60); __r.why(0).click(); await __t.sleep(60); document.querySelector('.detail.test button').focus(); __body = []; return true")
    edit(s, repo, "another file", "var a = 1", "var a = 2", "src/other.go")
    s.ev("the pane has the keys", pane)

    # a body longer than what is drawn
    s.ev("a long body", "__body = Array.from({ length: 60 }, (_, i) => 'Told line ' + i); __r.why(0).click(); return true")
    edit(s, repo, "far away", "return 24 + 4", "return 24 + 5")
    for g in (0, 14):  # the first has a commit with that body, and so has each seventh after it
        s.ev(f"row {g}", f"(await __r.show({g}, 0)).focus({{ preventScroll: true }}); return true")
        s.key("open", "Enter", f"__t.c().pane.reasons.open.includes({g})", 1)
        s.ev("control: its links are not drawn", "await __t.sleep(60); __t.ok(!document.querySelector('.detail button'), 'drawn'); return true")
        s.key("Tab", "Tab")
        s.ev("at its comment", f"await __t.sleep(100); __t.ok(__r.at().startsWith('새 주석') && __r.at().endsWith('// why {g}'), __r.at()); return true")
        s.key("Tab", "Tab")
        s.ev("at its test", "await __t.sleep(60); __t.ok(__r.at().startsWith('새 시험 TestLimit'), __r.at()); return true")
        s.key("back", "shift+Tab")
        s.key("back", "shift+Tab")
        s.ev("at the row", f"await __t.sleep(100); __t.ok(__r.at() === 'row {g}', __r.at()); return true")
        s.key("closed", "Enter", "!__t.c().pane.reasons.open.length", 1)
    return run("keys", s, repo, "data-keys")


def still():
    """What is read stays where it is."""
    repo, s = kettle("still")
    s.ev("a long body", "__body = Array.from({ length: 40 }, (_, i) => 'Told line ' + i); return true")
    edit(s, repo, "far away", "return 24 + 1", "return 24 + 2")
    s.ev("open", "__r.why(0).click(); await __t.sleep(60); return true")
    # the seventh: far enough from the top that what is in sight can keep its place
    s.ev("another one with that body", "__r.why(0).click(); await __t.sleep(60); (await __r.show(7, 100)).click(); await __t.sleep(60); return true")
    mark = "const m = [...document.querySelectorAll('.change .line')].filter((e) => { const y = e.getBoundingClientRect(), b = __r.box().getBoundingClientRect(); return y.bottom > b.top && y.top < b.bottom; }).sort((a, b) => a.getBoundingClientRect().top - b.getBoundingClientRect().top)[0]; __r.m = m?.textContent; __r.my = m?.getBoundingClientRect().top; return [__r.m, __r.my]"
    kept = "await __t.sleep(60); const m = [...document.querySelectorAll('.change .line')].find((e) => e.textContent === __r.m); __r.near(m?.getBoundingClientRect().top ?? null, __r.my, __r.m); return true"
    for k in (0, 1, 30):
        s.ev(f"{k} lines under the seventh", f"await __r.show(7, {-k * 23}); {mark}", f"seventh{k}")
        s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
        # with 40 lines open there is no code in sight under the first of them
        s.ev(f"off, {k} lines under it", kept if k == 30 else "await __t.sleep(60); __t.ok(__r.first() === '}', __r.first()); return true")
        s.ev("the first line now", mark)
        s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('쓴 커밋')", 1)
        s.ev(f"on, {k} lines under it: it stays", kept)
        s.ev("open again", "if (!__t.c().pane.reasons.open.length) (await __r.show(7, 100)).click(); await __t.sleep(60); return true")
    n = 1
    for k in (10, 30):
        s.ev(f"{k} lines under it, before it is shorter", f"await __r.show(7, {-k * 23}); __r.k = 0; {mark}", f"shorter{k}")
        s.ev("shorter", "__body = ['Short.']; return true")
        edit(s, repo, "another file", f"var a = {n}", f"var a = {n + 1}", "src/other.go")
        s.ev(f"shorter, {k} lines under it", kept if k == 30 else "await __t.sleep(60); __t.ok(__r.first() === '}', __r.first()); return true")
        s.ev("longer", "__body = Array.from({ length: 40 }, (_, i) => 'Told line ' + i); return true")
        edit(s, repo, "another file", f"var a = {n + 1}", f"var a = {n}", "src/other.go")
    s.ev("the first open again", "(await __r.show(7, 100)).click(); await __t.sleep(60); __r.box().scrollTop = 0; await __t.sleep(60); __r.why(0).click(); await __t.sleep(60); return true")
    for k in (0, 1, 10):
        s.ev(f"{k} lines under the row at the top", f"await __r.show(0, {-k * 23}); return __r.first()", f"top{k}")
        s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
        s.ev(f"off, {k} lines under the row: the code after it is in sight", "await __t.sleep(60); __t.ok(__r.y('func step1') !== null && __r.box().scrollTop < 300, [__r.first(), __r.box().scrollTop]); return true")
        s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('쓴 커밋')", 1)
        s.ev("open", "__r.box().scrollTop = 0; await __t.sleep(60); if (!__t.c().pane.reasons.open.length) __r.why(0).click(); await __t.sleep(60); return true")
    s.ev("closed", "__r.why(0).click(); return true")

    # a commit that was made anew with a shorter message, near the end
    s.ev("the last has that body, too", "__last = { commits: [0] }; return true")
    edit(s, repo, "another file", "var a = 1", "var a = 2", "src/other.go")
    s.ev("open near the top", "(await __r.show(24, 100)).click(); await __t.sleep(80); await __r.show(24, 100); const b = __r.box(); __r.p = __r.why(24).getBoundingClientRect().top; __r.near(__r.p - b.getBoundingClientRect().top, 100, 'control: it did not get there'); __r.end = b.scrollHeight - b.clientHeight; __r.st = b.scrollTop; __body = ['Short.']; return true")
    edit(s, repo, "another file", "var a = 2", "var a = 3", "src/other.go")
    s.ev("shorter, and the row stays", "__t.ok(__t.c().pane.reasons.details[0].includes('Short.'), 'control: the old body'); __t.ok(__r.st > __r.end - 38 * 23, 'control: far from the end'); __r.near(__r.why(24)?.getBoundingClientRect().top ?? null, __r.p, 'the row'); __r.why(24).click(); return true")

    # the mark at a comment is of the text that was
    s.ev("to a comment", "(await __r.show(0, 100)).click(); await __t.sleep(60); document.querySelector('.detail.comment button').click(); await __t.sleep(60); __t.ok(document.querySelector('.line.marked .text').textContent.includes('why 0'), 'mark'); return true")
    edit(s, repo, "another file", "var a = 3", "var a = 4", "src/other.go")
    s.ev("control: another file leaves it", "__t.ok(document.querySelector('.line.marked .text')?.textContent.includes('why 0'), 'gone'); return true")
    edit(s, repo, "lines above", "package kettle", "package kettle; var lid = 1; var pot = 2")
    s.ev("no mark at another line", "__t.ok(!document.querySelector('.line.marked') && !__t.c().pane.reasons.marked, 'marked'); return true")

    # letters wider than was reckoned: the end is reached with the pane, not in a box of its own
    s.ev("a body in Tamil", "__body = ['அஆஇ '.repeat(49) + 'END']; return true")
    s.key("a file without long lines", "alt+cmd+ArrowDown", "__t.c().pane?.path === 'src/other.go' && __r.rows()[0]?.includes('쓴 커밋')", 1)
    s.ev("its end", "__r.why(0).click(); await __t.sleep(100); const b = __r.box(), d = [...document.querySelectorAll('.detail')].find((x) => x.textContent.endsWith('END')); b.scrollLeft = 1e9; await __t.sleep(80); const over = d.querySelector('.words').getBoundingClientRect().right - b.getBoundingClientRect().right; __t.ok(over <= 1 && b.scrollLeft > 0, [over, b.scrollLeft]); return over", "over")
    return run("still", s, repo, "data-still")


def gone():
    """Most of the change is taken back after rows were closed, or turned off: the pane is not empty."""
    repo, s = kettle("gone")
    s.ev("opened and closed in the middle", "(await __r.show(14, 300)).click(); await __t.sleep(60); __r.why(14).click(); await __t.sleep(60); return true")
    s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('쓴 커밋')", 1)
    s.ev("so many were asked", "__r.n = __r.asked('ChangeReasons').length; __t.ok(__r.box().scrollTop > 2000, 'control: near the top'); return true")
    s.append({"label": "taken back but for two", "sh": f"cd '{here}' && python3 -B -c \"import reasons_fixture as f; from pathlib import Path; f.back(Path('{repo}'))\""})
    s.wait("asked again", "__r.asked('ChangeReasons').length > __r.n && __t.still() && __r.rows().length === 2")
    s.ev("there is something to see", "await __t.sleep(200); const b = __r.box().getBoundingClientRect(), n = [...document.querySelectorAll('.change .line, .change .reason')].filter((e) => { const r = e.getBoundingClientRect(); return r.bottom > b.top && r.top < b.bottom; }).length; __t.ok(n > 10, n); return n", "seen")
    # titles in narrow letters: no gap after them
    for t in ("fix", "init", "i", "수정", "Stop at 100 degrees"):
        s.ev(t, f"__title = '{t}'; return true")
        s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
        s.key("on", "alt+cmd+y", f"__r.rows()[0]?.includes('“{t}”')", 1)
        s.ev(f"no gap after {t}", "const e = __r.why(0).querySelector('.subject'), r = document.createRange(); r.selectNodeContents(e); const gap = e.getBoundingClientRect().width - r.getBoundingClientRect().width; __t.ok(gap < 1.5, gap); return gap", f"gap {t}")
    return run("gone", s, repo, "data-gone")


def job():
    """The real core: who wrote what, reading to the end with the rows on, a commit, trust."""
    repo = out / "job"
    fixture.job(repo)
    base = fixture.git(repo, "rev-parse", "HEAD~2")
    # in the place of Claude Code: it tells that it was started, and does nothing
    claude = out / "claude-job"
    claude.write_text(f"#!/bin/sh\necho started >> '{out}/started'\nexit 1\n")
    claude.chmod(0o755)
    s = begin()
    s.ev("trust", PAGE)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.append({"label": "the base", "eval": f"await __t.api('RecentCommits', false); return (await __t.api('SetBase', '{base}')).error ?? null", "save": "base"})
    s.append({"label": "work that is not committed", "sh": f"cd '{out.parents[2]}/tools/e2e' && python3 -B -c \"import reasons_fixture as f; from pathlib import Path; f.work(Path('{repo}'))\""})
    s.wait("all of it", "__t.row('unread', 'fn other') && __t.row('unread', 'fn boil') && __t.row('unread', 'fn a') && __t.still()")
    s.ev("the counts", "return [__t.c().counts, __t.rows()]", "list")
    s.key("the first", "F7", "__t.c().pane", 1)
    s.key("on", "alt+cmd+y", ON, 1)
    said = "__r.rows().length && !__r.rows()[0].includes('찾는 중')"
    for i, name in enumerate(("fn a", "fn b", "fn boil", "fn pour", "fn drain", "fn other")):
        s.wait(f"at {name}", f"__t.at('{name}') && {said}")
        s.ev("the words", "const c = __t.c().pane; for (const w of document.querySelectorAll('.why[aria-expanded=false]')) w.click(); await __t.sleep(60); return [c.reasons.rows, __t.c().pane.reasons.details]", f"job:{name}")
        if name == "fn boil":
            s.snap("job-boil.png")
        if name == "fn pour":  # while it waits the key reads all the same (8)
            s.ev("the next answer is late", "__r.hold(); __r.late = __hold; return true")
        s.key("read, and on", "cmd+Enter", f"__t.row('read', '{name}')", 1)
        if name == "fn pour":
            s.wait("waiting", "__t.at('fn drain') && __r.rows()[0] === '근거를 찾는 중…'")
            s.ev("let it come", "await __r.go(); return true")
    s.key("to the end", "cmd+Enter", "__t.c().allRead", 10)
    s.ev("the marks are those of a reader without the rows", "return __t.c().counts", "end")

    # a change that was read is another one: the rows are only for the change from the base
    s.append({"label": "one more go", "sh": f"python3 -c \"p='{repo}/src/pot.rs'; s=open(p).read(); open(p,'w').write(s.replace('min(100)', 'min(99)'))\""})
    s.wait("open again", "__t.row('again', 'fn boil') && __t.still()")
    s.append({"sleep": 800})
    s.key("to it", "F7", "__t.at('fn boil') && __t.c().pane.view === 'read'", 1)
    s.ev("no rows", f"__t.ok({ON} && !document.querySelector('.reason') && !__r.rows().length, 'rows'); return true")
    s.key("the key says where", "alt+cmd+y", "__cr.lsp().notice === '기준부터(⌥⌘0)에서 볼 수 있습니다'", 1)
    s.key("from the base", "alt+cmd+0", f"__t.c().pane.view === 'base' && {said}", 1)
    s.ev("a line that is not committed", "return __r.rows()", "again")
    s.ev("the keys on a row", "__r.why(0).focus(); __t.ok(__r.at() === 'row 0', __r.at()); return true")
    s.key("since it was read", "alt+cmd+0", "__t.c().pane.view === 'read' && !document.querySelector('.reason')", 1)
    s.ev("the pane has them", "await __t.sleep(100); __t.ok(__r.at() === 'pane', __r.at()); return true")
    s.key("from the base again", "alt+cmd+0", f"__t.c().pane.view === 'base' && {said}", 1)

    # what is asked about it does not hold it, and nothing was started till then (10)
    s.append({"label": "nothing was started", "sh": f"test ! -e '{out}/started'"})
    s.key("the conversation", "ctrl+alt+c", "document.querySelector('.chat textarea')", 1)
    s.ev("ask", """
const n = document.querySelector('[data-testid=chat-notice] button'); if (n) { n.click(); await __t.sleep(100); }
const a = document.querySelector('.chat textarea'); a.focus(); a.value = 'why?'; a.dispatchEvent(new Event('input', { bubbles: true })); return true""")
    s.key("send", "Enter")
    s.append({"label": "control: now it was", "sh": f"for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do test -e '{out}/started' && exit 0; sleep 0.25; done; exit 1"})
    s.ev("what went", "return __r.asked('ChatAsk')", "sent")
    s.ev("the conversation away", "document.activeElement.blur(); return true")
    s.key("away", "ctrl+alt+c", "!document.querySelector('.chat')", 1)

    # commits (the tests are no links there), late over the change of lists, and trust
    s.ev("late", "__r.hold(); __r.late = __hold; return true")
    s.key("off and on", "alt+cmd+y", f"{ON} === false", 1)
    s.key("on", "alt+cmd+y", ON, 1)
    s.key("the commits", "shift+cmd+0", "document.querySelectorAll('.commit').length === 3", 1)
    s.ev("the one of 100 degrees", "const c = [...document.querySelectorAll('.commit')]; __t.ok(c[1].textContent.includes('Stop at 100'), c[1].textContent); return true")
    s.key("Home", "Home")
    s.key("down", "ArrowDown")
    s.ev("go", "__hold = null; return true")
    s.key("read it", "alt+Enter", "__t.c().range?.[2] === 1 && __t.still()", 1)
    s.key("its first", "F7", "__t.c().pane?.path === 'src/pot.rs'", 1)
    s.wait("its row", said)
    s.ev("the late one is not drawn", "const a = JSON.stringify(__r.rows()); __r.late.go(); await __t.sleep(150); __t.ok(JSON.stringify(__r.rows()) === a, 'drawn'); __r.why(0).click(); await __t.sleep(60); __t.ok(!document.querySelector('.detail.test button') && document.querySelector('.detail.test'), 'a link'); return [__r.rows(), __t.c().pane.reasons.details]", "commit")
    s.snap("job-commit.png")
    s.ev("the way back", "document.querySelector('[data-testid=change-to-work]')?.click(); return !!document.querySelector('[data-testid=change-to-work]')", "way")
    s.ev("trust taken back while one is asked", "__r.hold(); __r.late = __hold; await __t.api('SetTrust', false); __r.late.go(); await __t.sleep(300); return [__t.c().state, document.querySelectorAll('.reason').length]", "untrusted")
    res = run("job", s, repo, "data-job", settings={"chat": {"command": str(claude), "language": "한국어"}})
    if not bad:
        sent = json.dumps(res["sent"], ensure_ascii=False)
        check(res["sent"] and fixture.MARK not in sent and "Stop at 100" not in sent, f"job: what was asked holds the message: {sent}")
        r = {k[4:]: v for k, v in res.items() if k.startswith("job:")}
        head = {k: v[0][0] for k, v in r.items()}
        check(re.fullmatch("쓴 커밋 [0-9a-f]{7} “Stop at 100 degrees”, 본문 2줄 · 새 주석 0 · 새 시험 1", head["fn boil"]), f"job: boil: {head['fn boil']}")
        check(re.fullmatch("쓴 커밋 [0-9a-f]{7} “Do not pour below zero” · 그 밖에 적힌 것 없음", head["fn pour"]), f"job: pour: {head['fn pour']}")
        check(head["fn other"] == "커밋 안 됨 · 새 주석 1 · 새 시험 0", f"job: other: {head['fn other']}")
        check("old reason" not in json.dumps(r["fn b"]) and "Start" not in json.dumps(r["fn b"]) and "기준 앞의 커밋이 쓴 줄" in head["fn b"] and "새 주석 0" in head["fn b"], f"job: a body that was moved: {r['fn b']}")
        check(any(fixture.MARK in x for x in r["fn boil"][1][0]), "control: the body is on the screen")
        check("커밋 안 됨" in res["again"][0], f"job: again: {res['again']}")
        check(res["end"]["read"] == res["list"][0]["unread"], f"job: {res['end']} after {res['list'][0]}")
    return res


def bound():
    """The call as the app makes it."""
    repo = out / "bound"
    fixture.start(repo, {"a.rs": "fn one() {}\n", "b.rs": "fn two() {\n    2;\n    3\n}\n"})
    fixture.put(repo, {"a.rs": "fn one() {\n    // why\n    1\n}\n", "b.rs": "fn two() {\n    3\n}\n"})
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1' && !!window.go?.main?.App?.ChangeReasons && !window.__cr && !!document.querySelector('.side')", 20000)
    s.append({"sleep": 500})
    s.key("open the inbox", "cmd+0", "document.querySelector('[data-testid=change-untrusted] button')", 1)
    s.ev("trust", "document.querySelector('[data-testid=change-untrusted] button').click(); return true")
    s.wait("the row", "document.querySelector('.inbox .row[data-key]')")
    s.key("to it", "cmd+Enter", "document.querySelector('.change .line.new')", 1)
    s.key("on", "alt+cmd+y", "document.querySelector('.why')?.textContent.includes('커밋 안 됨 · 새 주석 1 · 새 시험 0')", 1)
    s.key("one that only takes a line away: with the base at HEAD that is not committed", "alt+cmd+ArrowDown", "document.querySelector('.why')?.textContent.includes('적힌 근거 없음 · 커밋 안 됨, 새 주석 0, 새 시험 0') && !document.querySelector('.change .line.new')", 1)
    return run("bound", s, repo, "data-bound", wails=True)


def speed():
    """70 files, all in one commit after the base: from the key to the words (11)."""
    repo = out / "speed"
    base = fixture.files(repo, 70)
    s = begin()
    s.ev("trust", PAGE)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.ev("the base", f"await __t.api('RecentCommits', false); return (await __t.api('SetBase', '{base}')).error ?? null")
    s.key("closed", "cmd+0", "!__t.c().open", 1)
    s.key("open", "cmd+0", "__t.still() && __t.c().counts.unread >= 140", 1)
    s.key("the first", "F7", "__t.c().pane", 1)
    s.key("on", "alt+cmd+y", ON, 1)
    s.ev("the first row of the list, then others", """
const ms = [], full = () => { const r = __r.rows(); return r.length && !r[0].includes('찾는 중'); };
for (let t = performance.now(); !full(); ) { if (performance.now() - t > 9000) throw new Error('never'); await __t.sleep(5); }
const first = __asked.length;
for (let i = 0; i < 40; i++) {
  const key = __t.c().cursor, t = performance.now();
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'F7', code: 'F7', bubbles: true, cancelable: true }));
  while (__t.c().cursor === key || !full()) { if (performance.now() - t > 9000) throw new Error('never ' + i); await new Promise((r) => setTimeout(r, 2)); }
  ms.push(performance.now() - t);
}
ms.sort((a, b) => a - b); return { median: ms[20], p90: ms[36], most: ms[39], words: __r.rows() }""", "ms")
    return run("speed", s, repo, "data-speed")


runs = {"rows": rows, "off": off, "narrow": narrow, "keys": keys, "still": still, "gone": gone, "job": job, "bound": bound, "speed": speed}
with ThreadPoolExecutor() as pool:
    going = {n: pool.submit(f) for n, f in runs.items() if n != "speed" and (not only or n in only)}
    saved = {n: f.result() for n, f in going.items()}
if not only or "speed" in only:
    saved["speed"] = speed()  # alone, for its times
print(json.dumps(saved, ensure_ascii=False, indent=1))
sys.exit(1 if bad else 0)

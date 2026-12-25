"""Run by tools/e2e/reasons.sh <out> [names…]: what was written along with a change (3 c).

`rows`, `off`, `narrow`, `keys`, `still` and `gone` have answers made up in the page, so that they can be late
or hold what a repository seldom does: what is tested is the screen. `job`,
`bound` and `speed` have those of the real core. `picks` and `thin` are of what the
AI picks from it (3 d), with answers made up in the page; `given` has the real core and
tools/fakeclaude in the place of Claude Code.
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
  const hold = __hold?.m === m ? __hold : null;
  const r = __fake[m] ? new Response(JSON.stringify({ value: __fake[m](...args) })) : __real(u, o);
  if (hold) await hold.p;
  return r;
};
window.__r = {
  box: () => document.querySelector('.change .body'),
  rows: () => __t.c().pane?.reasons.rows ?? [],
  asks: () => __t.c().pane?.asked.rows ?? [],
  // where a line of code is on the screen, by its text
  y: (text) => { const l = [...document.querySelectorAll('.change .line')].find((x) => x.querySelector('.text').textContent.includes(text)); return l ? l.getBoundingClientRect().top : null; },
  changed: () => document.querySelector('.change .line.old, .change .line.new').getBoundingClientRect().top,
  why: (g) => document.querySelector(`.change .why[data-group="${g}"]`),
  hold: (m = 'ChangeReasons') => { let go; const p = new Promise((r) => (go = r)); __hold = { m, p, go }; },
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
# never the one of this machine: it would use the subscription
NO_CLAUDE = {"chat": {"command": "/nonexistent/claude", "language": "한국어"}}
ON = "__t.c().pane?.reasons.on"
# What the AI would pick: known only once it was asked and its answer came.
PICKS = r"""
const none = { state: 'unasked', from: '', at: '', quote: '', gloss: '', cut: 0, shown: { commits: 0, comments: 0, tests: 0 }, model: '' }, shown = { commits: 3, comments: 1, tests: 0 };
window.__gloss = '폴링이 버스를 붙잡아 화면이 알림을 놓쳤다\u202e<img src=x onerror=window.__pwned=1>';
const kinds = [() => ({ state: 'picked', from: 'commit', at: 'f44a34e' + '0'.repeat(33), quote: 'Polling every 50 ms held the bus,\nand the screen missed it.\u202e', gloss: __gloss, shown }), () => ({ state: 'none', shown }), () => ({ state: 'none', cut: 120, shown }),
  () => ({ state: 'picked', from: 'comment', at: '4', quote: '// why 3', gloss: '셋째 까닭', shown }), () => ({ state: 'closed' }), () => ({ state: 'failed' }), () => ({})];
window.__k = {}; window.__pend = '';
const answer = (rows, known) => ({ state: 'ok', reason: '만든 까닭', stop: false, asked: 0, rows: rows.map((r) => r.groups.map((_, i) => ({ ...none, ...(known ? { model: 'claude-made-up-1', ...kinds[i % kinds.length]() } : { shown }) }))) });
__fake.AskReasons = (set, path, token, rows) => { const asked = __k[path] ? 0 : rows.length; if (__hold) __pend = path; else __k[path] = 1; return { ...answer(rows, true), asked }; };
__fake.KnownReasons = (set, path, token, rows) => answer(rows, __k[path]);
__fake.StopReasons = () => null;
__r.come = async () => { __k[__pend] = 1; await __r.go(); };
__r.under = (g) => document.querySelector(`.change .asked[data-asked="${g}"]`);
return true
"""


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


def picks():
    """⌥⏎: where it goes is told first, then file by file; the code stays where it is."""
    repo, s = kettle("picks")
    asked = "__r.asked('AskReasons').length"
    s.ev("picks", PICKS)
    s.wait("the list is still", "__t.still() && !document.querySelector('.inbox .spin')")
    s.ev("before", "__r.y0 = __r.changed(); __r.y1 = __r.y('return 1'); __r.list = document.querySelector('.inbox').innerHTML; __r.counts = JSON.stringify(__t.c().counts); __r.box().focus(); __t.ok(!document.querySelector('.asked') && !__r.asked('KnownReasons').length, 'before a press'); return true")
    s.key("the first press tells where it goes", "alt+Enter", "document.querySelector('[data-testid=ask-notice]')", 1)
    s.ev("nothing went, nothing moved, and the keys are there", f"__t.ok({asked} === 0 && !document.querySelector('.asked'), 'asked'); __r.near(__r.changed(), __r.y0, 'the code'); __t.ok(__r.at() === '묻기', __r.at()); return document.querySelector('[data-testid=ask-notice] p').textContent", "notice")
    s.snap("notice.png")
    s.key("Escape is a no, and the pane stays", "Escape", "!document.querySelector('[data-testid=ask-notice]') && __t.c().pane", 1)
    s.ev("the pane has the keys again", "__t.ok(__r.at() === 'pane', __r.at()); return true")
    s.key("again", "alt+Enter", "__r.at() === '묻기'", 1)
    s.key("a second press agrees to nothing", "alt+Enter")
    s.ev("still told", f"await __t.sleep(100); __t.ok({asked} === 0 && document.querySelector('[data-testid=ask-notice]'), 'gone'); return true")
    s.key("Tab", "Tab", "__r.at() === '그만두기'", 1)
    s.key("a no", "Enter", "!document.querySelector('[data-testid=ask-notice]')", 1)
    s.ev("nothing went", f"__t.ok({asked} === 0 && !__t.c().pane.asked.on && !document.querySelector('.asked'), 'asked'); return true")

    s.ev("the keys on a row; the answer will be late", "__r.why(1).focus({ preventScroll: true }); __r.hold('AskReasons'); return true")
    s.key("told once more", "alt+Enter", "__r.at() === '묻기'", 1)
    s.key("yes", "Enter", f"{asked} === 1 && document.querySelector('.asked')", 1)
    s.ev("a place under each, at once", """
const rs = __r.asks(); __t.ok(rs.length === 25 && rs.every((x) => x === '까닭을 찾는 중…'), JSON.stringify(rs));
__r.near(__r.changed(), __r.y0, 'the first changed line'); __r.y2 = __r.y('return 1'); __r.near(__r.y2, __r.y1 + 23, 'the line under it');
__t.ok(__r.at() === 'row 1', __r.at()); const b = document.querySelector('[data-testid=ask-stop]').textContent; __t.ok(b.includes('1/2') && b.includes('멈추기'), b); return b""", "running")
    s.key("the one that waits", "alt+cmd+ArrowDown", "__t.c().pane?.path === 'src/other.go' && __r.asks()[0] === '차례를 기다리는 중'", 1)
    s.key("back", "alt+cmd+ArrowUp", "__t.c().pane?.path === 'src/kettle.go' && __r.asks()[0] === '까닭을 찾는 중…'", 1)
    s.wait("its rows", "__r.rows()[0]?.includes('쓴 커밋')")
    s.ev("scrolled, the keys on a row", "(await __r.show(7, 100)).focus({ preventScroll: true }); __r.box().scrollTop += 7; await __t.sleep(60); __r.st = __r.box().scrollTop; __r.p = __r.why(7).getBoundingClientRect().top; return __r.st")
    s.ev("it comes", "await __r.come(); return true")
    s.wait("both", f"{asked} === 2 && !__t.c().pane.asked.run && __r.asks()[0].startsWith('AI 풀이')")
    s.ev("nothing moved, and the keys are where they were", CHECK_TEXT + "__r.near(__r.box().scrollTop, __r.st, 'scrolled'); __r.near(__r.why(7).getBoundingClientRect().top, __r.p, 'the row'); __t.ok(__r.at() === 'row 7', __r.at()); __r.box().scrollTop = 0; await __t.sleep(60); __r.near(__r.changed(), __r.y0, 'the first changed line'); __r.near(__r.y('return 1'), __r.y2, 'the line under it'); return __r.asks()", "words")
    s.ev("the list knows nothing of it", "const now = document.querySelector('.inbox').innerHTML; __t.ok(!now.includes('풀이') && !now.includes('버스'), 'a gloss in the list'); __t.ok(JSON.stringify(__t.c().counts) === __r.counts, 'counts'); return true")
    s.ev("one quiet colour, and no colour of the change", "const m = getComputedStyle(__r.why(0)).color; for (const e of document.querySelectorAll('.asked, .asked *')) __t.ok(getComputedStyle(e).color === m, getComputedStyle(e).color); return m", "colour")
    s.snap("picks.png")
    s.ev("open: what was picked is first", "__r.why(0).click(); await __t.sleep(80); const d = __t.c().pane.reasons.details[0]; __t.ok(d[0].startsWith('AI가 고른 근거: 커밋 f44a34e') && d[0].includes('claude-made-up-1') && d[1].startsWith('Polling every') && d[2].startsWith('and the screen'), d); const t = [...document.querySelectorAll('.detail')].map((x) => x.textContent); __t.ok(t[2].includes('•202e'), t[2]); __r.near(document.querySelector('.detail').getBoundingClientRect().top, __r.under(0).getBoundingClientRect().bottom, 'under the gloss'); return d", "details")
    s.snap("picks-open.png")
    s.ev("closed", "__r.why(0).click(); await __t.sleep(60); __r.y3 = __r.y('return 1'); return true")
    s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
    s.key("on: both are there, and nothing was asked for it", "alt+cmd+y", f"__r.asks()[0]?.startsWith('AI 풀이') && {asked} === 2", 1)
    s.ev("at the same place", "await __t.sleep(60); __r.near(__r.changed(), __r.y0, 'the first'); __r.near(__r.y('return 1'), __r.y3, 'the next'); return true")
    s.ev("what is known will be late", "__r.hold('KnownReasons'); return true")
    s.key("to the other file", "alt+cmd+ArrowDown", "__t.c().pane?.path === 'src/other.go' && __r.rows()[0]", 1)
    s.ev("the place is there before the answer", "await __t.sleep(100); const n = document.querySelectorAll('.asked').length; __t.ok(n === __r.rows().length && __r.asks().every((x) => !x), [n, __r.asks()]); await __r.go(); return true")
    s.wait("and then the answer", "__r.asks()[0]?.startsWith('AI 풀이')")
    s.key("back again", "alt+cmd+ArrowUp", "__t.c().pane?.path === 'src/kettle.go' && __r.asks()[0]?.startsWith('AI 풀이')", 1)
    s.key("once more: both go by the core again, which knows them", "alt+Enter", f"{asked} === 4 && !__t.c().pane.asked.run && __cr.lsp().notice === '더 물을 변경이 없습니다'", 1)
    s.ev("the one it stands on first", "const p = __r.asked('AskReasons').slice(2).map((a) => a[1][1]); __t.ok(p.join() === 'src/kettle.go,src/other.go', p); return true")

    # the keys in the side pane: about what is there, as before
    s.ev("a test beside it", "__r.n = __r.asked('AskReasons').length; __r.why(0).click(); await __t.sleep(80); document.querySelector('.detail.test button').click(); return true")
    s.wait("it is there", "__cr.shell().side?.path === 'src/other.go' && document.querySelector('.side-view .cm-content')")
    s.ev("the keys there", "document.querySelector('.side-view .cm-content').focus(); return true")
    s.key("the conversation, over the change", "alt+Enter", "document.querySelector('.chat') && __t.c().pane", 1)
    s.ev("nothing was asked", f"__t.ok({asked} === __r.n, 'asked'); return true")
    s.key("away", "ctrl+alt+c", "!document.querySelector('.chat')", 1)
    s.key("the side pane, too", "cmd+\\", "!__cr.shell().side", 1)
    s.ev("closed", "__r.why(0)?.click(); __r.box().focus(); return true")

    # the text is another one: the answers of the one before are gone; stopped, and late
    s.ev("not known, and late", "__k = {}; __r.hold('AskReasons'); return true")
    edit(s, repo, "far away", "return 24 + 1", "return 24 + 2")
    s.wait("no answer is left", "__r.asks().length === 25 && __r.asks().every((x) => !x.startsWith('AI'))")
    s.key("asked", "alt+Enter", "__r.asks()[0] === '까닭을 찾는 중…'", 1)
    s.append({"sleep": 800})  # a change must have been there a while before a mark counts for it
    s.key("reading goes on: read, and on", "cmd+Enter", "__t.c().pane?.path === 'src/other.go' && __t.c().counts.read === 1", 1)
    s.ev("back to the one that is read now", "const r = [...document.querySelectorAll('.inbox .row[data-key]')][0]; for (const t of ['mousedown', 'mouseup', 'click']) r.dispatchEvent(new MouseEvent(t, { bubbles: true, cancelable: true, button: 0 })); return true")
    s.wait("it still waits", "__t.c().pane?.path === 'src/kettle.go' && __r.asks()[0] === '까닭을 찾는 중…'")
    s.ev("stop", "__r.late = __hold; __hold = null; document.querySelector('[data-testid=ask-stop]').click(); await __t.sleep(100); __t.ok(__r.asked('StopReasons').length === 1 && !__t.c().pane.asked.run && document.querySelector('[data-testid=ask-reasons]'), 'stop'); return __r.asks()", "stopped")
    s.ev("the late one is not drawn, and no other file is asked", f"__r.n = {asked}; __r.late.go(); await __t.sleep(200); __t.ok({asked} === __r.n && __r.asks().every((x) => !x.startsWith('AI') && !x.includes('찾는 중') && !x.includes('차례')), __r.asks()); return true")

    # leaving the list ends it
    s.ev("late once more", "__r.hold('AskReasons'); return true")
    s.key("asked", "alt+Enter", f"{asked} > __r.n && __t.c().pane.asked.run", 1)
    s.key("the inbox away", "cmd+0", "!__t.c().open", 2)
    s.ev("it was stopped", "await __t.sleep(100); __t.ok(__r.asked('StopReasons').length === 2, __r.asked('StopReasons').length); __hold.go(); __hold = null; return true")

    # without the pane the key is what it was
    s.ev("so many", f"__r.n = {asked}; return true")
    s.key("the conversation", "alt+Enter", "document.querySelector('.chat textarea') && document.activeElement.closest('.chat')", 1)
    s.ev("not asked", f"__t.ok({asked} === __r.n, 'asked'); return true")
    res = run("picks", s, repo, "data-picks", settings=NO_CLAUDE)
    if res.get("words"):
        w = res["words"]
        for i, want in enumerate(["AI 풀이: 폴링이 버스를 붙잡아 화면이 알림을 놓쳤다", "적힌 까닭을 찾지 못함 · AI에게 보인 것: 커밋의 글 3, 새 주석 1, 새 시험 0", "앞 120줄만 보고 · 적힌 까닭을 찾지 못함 · AI에게 보인 것:",
                                  "AI 풀이: 셋째 까닭 · 새 주석 4줄 “// why 3”", "비밀 이름의 파일이라 묻지 않습니다", "묻지 못함: 만든 까닭", ""]):
            check(w[i].startswith(want) and (want or not w[i]), f"picks: {w[i]!r} does not begin with {want!r}")
    return res


def thin():
    """340 px: the gloss and where it is from are both in sight."""
    repo = out / "thin"
    fixture.many(repo)
    s = begin()
    s.ev("trust", PAGE)
    s.ev("answers", ANSWERS)
    s.ev("picks", PICKS)
    s.ev("the conversation is open", "await __t.api('SetChatPanel', { open: true, width: 400, noticed: true, reasonsNoticed: true }); return true")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.key("the conversation", "ctrl+alt+c", "document.querySelector('.chat')", 1)
    s.key("in it the key is not for the change", "alt+Enter")
    s.ev("the keys are the list's", "__t.ok(!__r.asked('AskReasons').length && !document.querySelector('[data-testid=ask-notice]'), 'asked'); document.querySelector('.inbox .list').focus(); return true")
    s.key("to the kettle", "F7", "document.querySelector('.change .line.new')", 1)
    s.key("the conversation has the keys", "ctrl+alt+c", "!document.querySelector('.chat')", 1)
    s.key("and is back", "ctrl+alt+c", "document.activeElement?.closest('.chat')", 1)
    s.key("not from there either", "alt+Enter")
    s.ev("the pane", "await __t.sleep(100); __t.ok(!__r.asked('AskReasons').length && !document.querySelector('[data-testid=ask-notice]'), 'asked'); __r.box().focus(); return true")
    s.key("ask", "alt+Enter", "document.querySelector('[data-testid=ask-notice]')", 1)
    s.snap("thin-notice.png")
    s.key("yes: the rows come with it", "Enter", "__r.asks()[0]?.startsWith('AI 풀이') && __r.rows().length === 25", 1)
    s.ev("both are in sight", """
const w = __r.under(0), b = w.getBoundingClientRect(), g = w.querySelector('.gloss'), q = w.querySelector('.source');
const seen = (e, n) => { const r = document.createRange(), t = e.firstChild; r.setStart(t, 0); r.setEnd(t, n); return r.getBoundingClientRect().right <= Math.min(e.getBoundingClientRect().right, b.right); };
__t.ok(g.scrollWidth > g.clientWidth, 'control: all of the gloss fits'); __t.ok(seen(g, 'AI 풀이: 폴링이 버스'.length), 'the gloss: ' + g.clientWidth); __t.ok(seen(q, ' · 커밋 f44a34e “P'.length), 'the quote: ' + q.clientWidth);
__t.ok(q.getBoundingClientRect().right <= b.right, 'over the edge'); return [__r.box().clientWidth, g.clientWidth, q.clientWidth]""", "thin")
    s.snap("thin.png")
    return run("thin", s, repo, "data-thin", size="1000x600", settings=NO_CLAUDE)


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


def sent(d, label=""):
    """How many questions went to the made-up Claude Code: noted, or with a label held against what was noted."""
    n = f"$(cat '{d}/asked.jsonl' | wc -l)"
    return {"label": label, "sh": f"test {n} -eq $(cat '{d}/noted')"} if label else {"label": "what went out so far", "sh": f"echo {n} > '{d}/noted'"}


def given():
    """The real core asks tools/fakeclaude: what is sent and when, a secret name, another text, a commit, a limit, trust."""
    repo = out / "given"
    fixture.job(repo)
    base = fixture.git(repo, "rev-parse", "HEAD~2")
    fixture.work(repo)
    (repo / ".env").write_text("TOKEN=never-to-be-sent\n")
    d = out / "given-claude"
    d.mkdir()
    (d / "claude").symlink_to(out / "claude")
    (d / "fake.json").write_text(json.dumps({"reasons": []}))
    ok, failed = {"wait": 0}, {"fail": "limit"}
    asked = "__r.asked('AskReasons').length"
    idle = f"!__t.c().pane?.asked.run && {asked}"
    s = begin()
    s.ev("trust", PAGE)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.ev("the base", f"await __t.api('RecentCommits', false); return (await __t.api('SetBase', '{base}')).error ?? null")
    s.key("away", "cmd+0", "!__t.c().open", 1)
    s.key("and back", "cmd+0", "__t.still() && __t.row('unread', 'fn boil')", 1)
    # 1: with the rows on, read from change to change, the file written ten times over: nothing starts
    s.key("the first", "F7", "__t.c().pane", 1)
    s.key("on", "alt+cmd+y", ON, 1)
    for i in range(10):
        s.append({"label": f"written {i}", "sh": f"echo '// {i}' >> '{repo}/src/pot.rs'"})
        s.key(f"on {i}", "alt+cmd+ArrowDown")
        s.append({"sleep": 150})
    s.append({"label": "ten lines away", "sh": f"python3 -c \"import re; p='{repo}/src/pot.rs'; s=open(p).read(); open(p,'w').write(re.sub(r'(// [0-9]\\n)+$', '', s))\""})
    s.ev("asked past the screen, before anything was told", "return (await __t.api('AskReasons', 1, 'src/pot.rs', 'x', [])).error ?? 'not refused'", "refused")
    s.append({"label": "nothing was started", "sh": f"test ! -e '{d}/starts.jsonl'"})
    s.wait("still", "__t.still()")
    s.ev("to boil", "for (let i = 0; i < 12 && !__t.at('fn boil'); i++) { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'F7', code: 'F7', bubbles: true, cancelable: true })); await __t.sleep(150); } __t.ok(__t.at('fn boil'), 'not there'); return true")
    s.key("told", "alt+Enter", "__r.at() === '묻기'", 1)
    s.append({"label": "still nothing", "sh": f"test ! -e '{d}/starts.jsonl'"})
    s.key("yes", "Enter", f"{idle} >= 2 && __r.asks()[0]?.startsWith('AI 풀이')", 1)
    s.ev("the words", "__r.why(0).click(); await __t.sleep(80); return [__r.asks(), __t.c().pane.reasons.details, __r.asked('AskReasons').map((a) => a[1][1])]", "boil")
    s.snap("given.png")
    s.append({"label": "control: now it was", "sh": f"test -e '{d}/starts.jsonl'"})
    s.append({"label": "control: the body was sent", "sh": f"grep -q '{fixture.MARK}' '{d}/asked.jsonl'"})
    for name in ("fn pour", "fn drain", "fn other"):
        s.ev(f"to {name}", f"for (let i = 0; i < 12 && !__t.at('{name}'); i++) {{ window.dispatchEvent(new KeyboardEvent('keydown', {{ key: 'F7', code: 'F7', bubbles: true, cancelable: true }})); await __t.sleep(200); }} await __t.sleep(200); return [__r.rows(), __r.asks()]", name)
    # a name that is a secret: standing on it
    s.ev("the secret", "const r = [...document.querySelectorAll('.inbox .row[data-key]')].find((e) => e.title?.includes('.env') || e.closest('[data-path]')?.dataset.path === '.env'); const i = __t.c().items.findIndex((x) => x.startsWith('unread .env')); __t.ok(i >= 0, 'no .env'); return i")
    s.ev("to it", "for (let i = 0; i < 12 && __t.c().pane?.path !== '.env'; i++) { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'F7', code: 'F7', bubbles: true, cancelable: true })); await __t.sleep(200); } __r.n = __r.asked('AskReasons').length; __t.ok(__t.c().pane.path === '.env', 'not there'); return true")
    s.wait("comments of a file without a grammar were not looked for to the end", "__r.rows()[0] === '커밋 안 됨 · 주석은 확인 못 함 · 새 시험 0'")
    s.append(sent(d))
    s.key("pressed", "alt+Enter", f"!__t.c().pane?.asked.run && __cr.lsp().notice === '더 물을 변경이 없습니다' && __r.asks()[0] === '비밀 이름의 파일이라 묻지 않습니다'", 1)
    s.append(sent(d, "nothing went out"))

    # 7: another text of the lines, and back
    s.ev("to boil", "for (let i = 0; i < 12 && !__t.at('fn boil'); i++) { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'F7', code: 'F7', bubbles: true, cancelable: true })); await __t.sleep(200); } return __t.at('fn boil')")
    s.wait("known, and not asked for again", "__r.asks()[0]?.startsWith('AI 풀이')")
    put = lambda a, b: f"python3 -c \"p='{repo}/src/pot.rs'; s=open(p).read(); assert '{a}' in s; open(p,'w').write(s.replace('{a}', '{b}'))\""
    s.append({"label": "elsewhere in the file", "sh": put("// four is", "// Four is")})
    s.wait("the answer holds", "__t.c().pane && __t.still() && __r.asked('KnownReasons').length && __r.asks()[0]?.startsWith('AI 풀이')")
    s.append({"label": "the lines themselves", "sh": put("min(100)", "min(99)")})
    s.wait("it does not", "__t.still() && __r.asks().length === 1 && __r.asks()[0] === ''")
    s.append({"label": "and back", "sh": put("min(99)", "min(100)")})
    s.wait("it holds again", "__t.still() && __r.asks()[0]?.startsWith('AI 풀이')")

    # 9: a limit: said, and no other file
    s.append({"label": "a limit", "sh": f"echo '{json.dumps({'reasons': [failed] * 99})}' > '{d}/fake.json'"})
    s.append({"label": "all is another text", "sh": put("min(100)", "min(98)") + "; " + f"echo '// why not' >> '{repo}/src/moved.rs'"})
    s.wait("not known", "__t.still() && __r.asks()[0] === ''")
    s.ev("so many", f"__r.n = {asked}; return true")
    s.key("asked", "alt+Enter", f"{idle} > __r.n && __r.asks()[0].startsWith('묻지 못함: ')", 1)
    s.ev("one file only, and it was said", f"__t.ok({asked} === __r.n + 1, 'files'); return [__r.asks(), __cr.lsp().notice, __r.rows()]", "limit")
    s.append({"label": "no limit any more", "sh": f"echo '{json.dumps({'reasons': [ok] * 99})}' > '{d}/fake.json'"})

    # commits: of the same lines, with answers of their own; then trust
    s.key("the commits", "shift+cmd+0", "document.querySelectorAll('.commit').length === 3", 1)
    s.key("Home", "Home")
    s.key("down", "ArrowDown")
    s.key("read it", "alt+Enter", "__t.c().range?.[2] === 1 && __t.still()", 1)
    s.key("its first", "F7", "__t.c().pane?.path === 'src/pot.rs' && __r.rows()[0]?.includes('쓴 커밋')", 1)
    s.ev("so many", f"__r.n = {asked}; return __r.asks()", "commitBefore")
    s.key("asked", "alt+Enter", f"{idle} > __r.n && __r.asks()[0]?.startsWith('AI 풀이')", 1)
    s.ev("the words", "return __r.asks()", "commit")
    s.ev("trust taken back", "await __t.api('SetTrust', false); await __t.sleep(300); return [__t.c().state, document.querySelectorAll('.reason').length]", "untrusted")
    res = run("given", s, repo, "data-given", settings={"chat": {"command": str(d / "claude"), "language": "한국어"}})
    if not bad:
        check("never-to-be-sent" not in (d / "asked.jsonl").read_text(), "given: the secret was sent")
        check("안내" in res["refused"], f"given: {res['refused']}")
        check(res["boil"][1][0][0].startswith("AI가 고른 근거: 커밋 ") and "made-up" in res["boil"][1][0][0], f"given: {res['boil'][1]}")
        check(list(dict.fromkeys(res["boil"][2][1:])) == ["src/pot.rs", "src/moved.rs"], f"given: asked {res['boil'][2]}")
        check(res["commit"][0].startswith("AI 풀이"), f"given: {res['commit']}")
        for x in (d / "starts.jsonl").read_text().splitlines():
            a = json.loads(x)["args"]
            check(a == ["--version"] or a[a.index("--tools") + 1] == "", f"given: started with tools: {a}")
    return res


NOTICE = "document.querySelector('[data-testid=ask-notice]')"
GO = lambda n: f"for (let i = 0; i < 14 && !__t.at('{n}'); i++) {{ window.dispatchEvent(new KeyboardEvent('keydown', {{ key: 'F7', code: 'F7', bubbles: true, cancelable: true }})); await __t.sleep(200); }} __t.ok(__t.at('{n}'), 'not there'); return true"


def click(s, label, rect, dx=8, dy=8):
    s.append({"label": label, "mouse": [[w, f"{rect}.left + {dx}", f"{rect}.top + {dy}"] for w in ("down", "up")]})


def real(name):
    """The folder of job, from its base, with the real core and tools/fakeclaude; at fn boil."""
    repo, d = out / name, out / f"{name}-claude"
    fixture.job(repo)
    base = fixture.git(repo, "rev-parse", "HEAD~2")
    fixture.work(repo)
    d.mkdir()
    (d / "claude").symlink_to(out / "claude")
    (d / "fake.json").write_text(json.dumps({"reasons": []}))
    s = begin()
    s.ev("trust", PAGE)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.ev("the base", f"await __t.api('RecentCommits', false); return (await __t.api('SetBase', '{base}')).error ?? null")
    s.key("away", "cmd+0", "!__t.c().open", 1)
    s.key("and back", "cmd+0", "__t.still() && __t.row('unread', 'fn boil')", 1)
    s.key("the first", "F7", "__t.c().pane", 1)
    s.ev("to boil", GO("fn boil"))
    return repo, d, s


def told():
    """What is told is of the row and the pane where it was asked for: with those gone no key agrees to it."""
    closed = lambda s: click(s, "닫기", "[...document.querySelectorAll('.change header button')].at(-1).getBoundingClientRect()")
    pour = lambda s: click(s, "fn pour in the list", "[...document.querySelectorAll('.inbox .row')].find((e) => e.textContent.includes('fn pour')).getBoundingClientRect()", 60)

    def closed_then(way):
        def go(s):
            closed(s)
            s.wait("the pane is gone", "!__t.c().pane")
            s.append({"sleep": 300})
            way(s)
        return go

    def code(s):
        click(s, "the changed lines", "document.querySelector('.change .body').getBoundingClientRect()", 200, 60)
        s.append({"sleep": 100})
        s.ev("the pane has the keys", "__r.box().focus(); return true")
        s.key("the code", "Enter", "!__t.c().pane", 1)
        s.key("the next change", "F7", "__t.c().pane", 1)

    def list_(s):
        s.key("the list away", "cmd+0", "!__t.c().open", 2)
        s.key("and back", "cmd+0", "__t.still()", 1)
        pour(s)

    def commits(s):
        s.key("the commits", "shift+cmd+0", "document.querySelectorAll('.commit').length === 3", 1)
        s.key("Home", "Home")
        s.key("read it", "alt+Enter", "__t.c().range && __t.still()", 1)
        s.key("its first", "F7", "__t.c().pane", 1)

    ways = {
        "closed, by mouse": closed_then(pour), "closed, by key": closed_then(lambda s: s.key("the next", "F7", "__t.c().pane", 1)),
        "the code": code, "a row, by key": lambda s: s.key("the next", "alt+cmd+ArrowDown", "__t.at('fn pour')", 1), "a row, by mouse": pour,
        "the list": list_, "commits": commits,
    }
    saved = {}

    def one(i, way, go):
        name = f"told-{i}"
        repo, d, s = real(name)
        s.key("told", "alt+Enter", "__r.at() === '묻기'", 1)
        go(s)
        s.append({"sleep": 400})
        s.ev("it is not told there", f"return [!!{NOTICE}, __r.at() === '묻기']", "there")
        s.key("Space", " ")
        s.append({"sleep": 150})
        s.key("Enter", "Enter")
        s.append({"sleep": 700})
        s.ev("nothing was asked", "return __r.asked('AskReasons').length", "asks")
        res = run(name, s, repo, f"data-{name}", settings={"chat": {"command": str(d / "claude"), "language": "한국어"}})
        kept = json.loads((out / f"data-{name}/settings.json").read_text()).get("chatPanel") or {}
        got = [res.get("there"), res.get("asks"), (d / "starts.jsonl").exists(), bool(kept.get("reasonsNoticed"))]
        check(got == [[False, False], 0, False, False], f"told: {way}: told and has the keys, asked, started, agreed: {got}")
        saved[way] = got
    with ThreadPoolExecutor(3) as pool:
        list(pool.map(lambda x: one(x[0], *x[1]), enumerate(ways.items())))
    # the keys go back to what had them, but not to a button of the pane: that is of another row by then
    def back(where, get, code):
        name = f"told-back-{where}"
        repo, d, s = real(name)
        if get:
            s.key("on", "alt+cmd+y", ON, 1)
            s.ev("the keys are there", get)
        else:
            s.ev("the list has the keys", "__t.ok(document.activeElement.closest('.inbox'), document.activeElement.className); return true")
        s.key("told", "alt+Enter", "__r.at() === '묻기'", 1)
        s.key("the next", "alt+cmd+ArrowDown", f"__t.at('fn pour') && !{NOTICE}", 1)
        s.append({"sleep": 200})
        s.ev("who has the keys", "const a = document.activeElement; return a === __r.box() ? 'pane' : a.closest('.inbox') ? 'list' : a.outerHTML.slice(0, 80)", "keys")
        s.key("Enter", "Enter")
        s.append({"sleep": 700})
        s.ev("the code is there", "return [!__t.c().pane, __r.asked('AskReasons').length]", "code")
        res = run(name, s, repo, f"data-{name}", settings={"chat": {"command": str(d / "claude"), "language": "한국어"}})
        saved[where] = [res.get("keys"), res.get("code")]
        check(saved[where] == [code, [True, 0]], f"told: back, {where}: {saved[where]}")
    back("row", "__r.why(0).focus(); __t.ok(document.activeElement === __r.why(0)); return true", "pane")
    back("foot", "const b = document.querySelector('[data-testid=ask-reasons]'); b.focus(); __t.ok(document.activeElement === b); return true", "pane")
    back("list", None, "list")
    # control: where it was told the same key does agree; and it stays over a scan
    repo, d, s = real("told-yes")
    s.key("told", "alt+Enter", "__r.at() === '묻기'", 1)
    s.append({"label": "a scan", "sh": f"echo x > '{repo}/new.md'"})
    s.wait("it was seen", "__t.still() && __t.c().items.some((x) => x.includes('new.md'))")
    s.ev("still told", f"__t.ok({NOTICE} && __r.at() === '묻기', __r.at()); return true")
    s.key("yes", " ", "__r.asked('AskReasons').length && !__t.c().pane.asked.run", 1)
    run("told-yes", s, repo, "data-told-yes", settings={"chat": {"command": str(d / "claude"), "language": "한국어"}})
    check((d / "starts.jsonl").exists(), "control: told: a yes asked nothing")
    return saved


def seat():
    """An answer that comes, or is asked for again, moves neither the keys nor the line that is read in a text that is open."""
    repo, s = kettle("seat")
    s.ev("picks", PICKS + "")
    s.ev("a long message and many tests", """
const f = __fake.ChangeReasons; __body = Array.from({ length: 40 }, (_, i) => 'Told line ' + i);
__fake.ChangeReasons = (...a) => ({ ...f(...a), tests: Array.from({ length: 6 }, (_, i) => ({ name: 'Test' + i, path: 'src/other.go', line: 3 })) });
__r.pos = () => { const k = __r.first(); return [k, __r.at(), Math.round(__r.box().scrollTop % 23)].join(' | '); };
return true""")
    s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('본문 40줄')", 1)
    s.ev("late", "__r.hold('AskReasons'); return true")
    s.key("told", "alt+Enter", "__r.at() === '묻기'", 1)
    s.key("yes", "Enter", "__r.asks()[0] === '까닭을 찾는 중…'", 1)
    # only the message in sight
    s.ev("in the message", "(await __r.show(7, 0)).click(); await __t.sleep(60); __r.box().focus(); __r.box().scrollTop += 23 * 6 + 5; await __t.sleep(80); __r.p = __r.pos(); __t.ok(__r.p.startsWith('Told line'), __r.p); return __r.p", "message")
    s.ev("it comes", "await __r.come(); return true")
    s.wait("there", "__r.asks()[7].startsWith('AI 풀이') && !__t.c().pane.asked.run")
    s.ev("the same line", "await __t.sleep(100); __t.ok(__r.pos() === __r.p, [__r.p, __r.pos()]); return true")

    def again(label, a, b):
        s.ev("known late", "__r.hold('KnownReasons'); return true")
        edit(s, repo, label, a, b)
        s.ev("while it is asked for", "__t.ok(__r.pos() === __r.p, [__r.p, __r.pos()]); await __r.go(); await __t.sleep(100); __t.ok(__r.pos() === __r.p && __r.asks()[7].startsWith('AI 풀이'), [__r.p, __r.pos()]); return true")
    again("far away", "return 24 + 1", "return 24 + 2")
    # the keys on a link
    s.ev("on a test", "for (let i = 0; i < 9 && ![...document.querySelectorAll('.detail.test button')][5]; i++) { __r.box().scrollTop += 150; await __t.sleep(50); } [...document.querySelectorAll('.detail.test button')].find((x) => x.textContent.includes('Test3')).focus({ preventScroll: true }); await __t.sleep(60); __r.p = __r.pos(); __t.ok(__r.at().includes('Test3'), __r.at()); return __r.p", "test")
    again("far away again", "return 24 + 2", "return 24 + 3")
    # an answer that comes when they are there
    s.ev("not known, and late", "__k = {}; __r.hold('AskReasons'); return true")
    edit(s, repo, "so it is gone", "return 24 + 3", "return 24 + 4")
    s.ev("the keys are there", "__t.ok(__r.at().includes('Test3') && __r.asks()[7] === '', [__r.at(), __r.asks()[7]]); return true")
    s.key("asked", "alt+Enter", "__r.asks()[7] === '까닭을 찾는 중…'", 1)
    s.ev("it comes", "await __r.come(); return true")
    s.wait("there", "__r.asks()[7].startsWith('AI 풀이')")
    s.ev("the keys are where they were", "await __t.sleep(100); __t.ok(__r.at().includes('Test3'), __r.at()); return true")
    # what was written cannot be read, and what was picked can
    s.ev("fails", "__fake.ChangeReasons = () => ({ state: 'failed', reason: '만든 까닭', hunks: null, commits: null, tests: null, moreTests: 0 }); __r.box().scrollTop = 0; __r.box().focus(); return true")
    s.key("off", "alt+cmd+y", "!document.querySelector('.reason')", 1)
    s.key("on", "alt+cmd+y", "__r.rows()[0]?.includes('만든 까닭')", 1)
    s.wait("known", "__r.asks()[0]?.startsWith('AI 풀이')")
    s.ev("its words", "for (const g of __t.c().pane.reasons.open) __r.why(g)?.click(); await __t.sleep(60); if (!__t.c().pane.reasons.open.includes(0)) __r.why(0).click(); await __t.sleep(80); const p = __t.c().pane; return [__r.asks()[1], p.reasons.details[p.reasons.open.indexOf(0)], [...document.querySelectorAll('.detail')].slice(0, 4).map((e) => e.textContent)]", "words")
    res = run("seat", s, repo, "data-seat", settings=NO_CLAUDE)
    if res.get("words"):
        none, texts, drawn = res["words"]
        check(none.count("근거를 읽지 못함") == 1, f"seat: {none}")
        check(len(texts) == 4 and texts[0].startswith("AI가 고른 근거") and texts[1].startswith("Polling every") and texts[3] == "근거를 읽지 못함: 만든 까닭", f"seat: {texts}")
        check([x[:8] for x in drawn] == [x[:8] for x in texts], f"seat: drawn {drawn}")
    return res


def again():
    """The real core: something to pick from came with another file, for a row that had an answer and for one that had nothing."""
    repo, d, s = real("again")
    idle = "!__t.c().pane?.asked.run && __r.asked('AskReasons').length"
    more = "__r.n = __r.asked('AskReasons').length; __cr.lsp().notice; return true"
    s.key("told", "alt+Enter", "__r.at() === '묻기'", 1)
    s.key("yes", "Enter", f"{idle} && __r.asks()[0]?.startsWith('AI 풀이')", 1)
    s.ev("to drain", GO("fn drain"))
    s.wait("nothing to pick from", "__r.asks()[0] === '' && __r.rows()[0]?.startsWith('적힌 근거 없음')")
    s.append(sent(d))
    s.key("pressed", "alt+Enter", "__cr.lsp().notice === '더 물을 변경이 없습니다' && !__t.c().pane.asked.run", 1)
    s.append(sent(d, "nothing went out"))
    s.ev("so many", more)
    test = "#[test]\\nfn both_hold() {\\n    assert_eq!(drain(1), boil(0));\\n}\\n"
    s.append({"label": "a test of both, not committed", "sh": f"printf '{test}' > '{repo}/tests/both_test.rs'"})
    s.wait("its name is there", "__t.still() && __r.rows()[0]?.includes('새 시험 1')")
    s.key("asked", "alt+Enter", f"{idle} > __r.n && __r.asks()[0]?.startsWith('AI 풀이')", 1)
    s.ev("what went", "return __r.asked('AskReasons').slice(__r.n).filter((a) => a[1][1] === 'src/pot.rs').map((a) => a[1][3].map((r) => r.name))", "names")
    s.append(sent(d))
    s.ev("so many", more)
    s.key("again", "alt+Enter", f"{idle} > __r.n && __cr.lsp().notice === '더 물을 변경이 없습니다'", 1)
    s.append(sent(d, "all is known"))
    s.ev("to boil", GO("fn boil"))
    s.wait("answered with it", "__r.asks()[0]?.startsWith('AI 풀이')")
    # a limit, and then there is nothing to pick from any more: the text of the file is the same, its old failure is not told
    s.ev("to drain", GO("fn drain"))
    s.append({"label": "a limit", "sh": f"echo '{json.dumps({'reasons': [{'fail': 'limit'}] * 99})}' > '{d}/fake.json'"})
    s.append({"label": "another test", "sh": f"printf '{test.replace('both_hold', 'both_stay')}' > '{repo}/tests/both_test.rs'"})
    s.wait("not known", "__t.still() && __r.rows()[0]?.includes('새 시험 1') && __r.asks()[0] === ''")
    s.key("asked", "alt+Enter", "!__t.c().pane.asked.run && __r.asks()[0]?.startsWith('묻지 못함: ')", 1)
    s.append({"label": "no test any more", "sh": f"printf '// none\\n' > '{repo}/tests/both_test.rs'"})
    s.wait("nothing to pick from", "__t.still() && __r.rows()[0]?.startsWith('적힌 근거 없음')")
    s.append({"sleep": 400})
    s.ev("the old failure", "return __r.asks()", "stale")
    res = run("again", s, repo, "data-again", settings={"chat": {"command": str(d / "claude"), "language": "한국어"}})
    if res.get("names"):
        check(res["names"] == [["drain", "boil", "pour", "other"]], f"again: {res['names']}")
    if "stale" in res:
        check(res["stale"] == [""], f"again: nothing to pick from, and still: {res['stale']}")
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
    s.key("back", "alt+cmd+ArrowUp", "document.querySelector('.change .line.new')", 1)
    s.key("why: told first", "alt+Enter", "document.querySelector('[data-testid=ask-notice]')", 1)
    s.key("yes", "Enter", "document.querySelector('.asked')?.textContent.startsWith('AI 풀이: ') && document.querySelector('[data-testid=ask-reasons]')", 1)
    s.ev("the words", "return document.querySelector('.asked').textContent", "asked")
    d = out / "bound-claude"
    d.mkdir()
    (d / "claude").symlink_to(out / "claude")
    res = run("bound", s, repo, "data-bound", wails=True, settings={"chat": {"command": str(d / "claude"), "language": "한국어"}})
    kept = json.loads((out / "data-bound/settings.json").read_text())["chatPanel"]
    check(kept.get("reasonsNoticed") is True, f"bound: that it was told is not kept: {kept}")
    return res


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


runs = {"rows": rows, "off": off, "narrow": narrow, "keys": keys, "still": still, "gone": gone, "picks": picks, "thin": thin, "given": given, "told": told, "seat": seat, "again": again, "job": job, "bound": bound, "speed": speed}
with ThreadPoolExecutor() as pool:
    going = {n: pool.submit(f) for n, f in runs.items() if n != "speed" and (not only or n in only)}
    saved = {n: f.result() for n, f in going.items()}
if not only or "speed" in only:
    saved["speed"] = speed()  # alone, for its times
print(json.dumps(saved, ensure_ascii=False, indent=1))
sys.exit(1 if bad else 0)

"""Write tools/e2e/reading_steps.json (the steps of tools/e2e/reading.sh).

The steps are kept here as Python so the JavaScript reads as code; the JSON
is what tools/webdrive runs. Run after editing: python3 tools/e2e/reading_steps.py
"""
import json
from pathlib import Path

S = []


def ev(label, js, save=None):
    S.append({"label": label, "eval": js, **({"save": save} if save else {})})


def wait(label, expr, timeout=5000, save=None):
    S.append({"label": label, "wait": expr, "timeout": timeout, **({"save": save} if save else {})})


def sh(label, cmd):
    S.append({"label": label, "sh": cmd})


def snap(name):
    S.append({"snapshot": name})


def count(name):
    sh(f"requests so far -> {name}", f'wc -l < "$E2E_OUT/requests.txt" | tr -d " " > "$E2E_OUT/{name}"')


HELPERS = r"""
window.__t = {
  sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  ok: (c, m) => { if (!c) throw new Error(m); },
  key: (o, el) => (el || document.activeElement || window).dispatchEvent(new KeyboardEvent('keydown', Object.assign({ bubbles: true, cancelable: true }, o))),
  mouse: (el, type, x, y, extra) => el.dispatchEvent(new MouseEvent(type, Object.assign({ bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y }, extra || {}))),
  press: (el) => { const r = el.getBoundingClientRect(); const x = r.left + Math.min(r.width / 2, 8), y = r.top + r.height / 2; for (const t of ['mousedown', 'mouseup', 'click']) __t.mouse(el, t, x, y); },
  type: async (sel, text) => { const i = document.querySelector(sel); i.value = ''; i.dispatchEvent(new Event('input', { bubbles: true })); for (const c of text) { i.value += c; i.dispatchEvent(new Event('input', { bubbles: true })); await __t.sleep(20); } },
  scroller: () => document.querySelector('.cm-scroller'),
  top: (text) => { const p = __cr.lineTop(text); return p ? p.top - __t.scroller().getBoundingClientRect().top : null; },
  near: (a, b, m) => __t.ok(a !== null && b !== null && Math.abs(a - b) < 0.5, m + ': ' + a + ' vs ' + b),
  port: new URLSearchParams(location.search).get('port'),
  // a check that does not stop the run: kept in localStorage (it outlives the
  // reload in C) and the last step fails if any was recorded, so one run of
  // old code shows every new check that fails
  soft: (c, m) => { if (!c) { const f = JSON.parse(localStorage.getItem('e2eFails') || '[]'); f.push(m); localStorage.setItem('e2eFails', JSON.stringify(f)); } return !!c; },
  // every line number on screen is beside its line (1 px); below: some line under the peek is checked
  aligned: (m, below) => { const g = __cr.gutterAlign(); __t.soft(g && g.rows > 0 && g.worst <= 1 && (!below || g.below > 0), 'numbers beside their lines (' + m + '): ' + JSON.stringify(g)); return g; },
  // where the rows of el's text break: each break must be at a space, except
  // inside a token longer than 40 characters (a word or address wider than the window)
  breaks: (el) => {
    const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT); const chars = [];
    for (let n = w.nextNode(); n; n = w.nextNode()) for (let i = 0; i < n.data.length; i++) {
      const r = document.createRange(); r.setStart(n, i); r.setEnd(n, i + 1); const b = r.getBoundingClientRect();
      chars.push({ c: n.data[i], top: b.width || b.height ? b.top : null });
    }
    const s = chars.map((x) => x.c).join(''); let prev = null, rows = 1; const bad = [];
    chars.forEach((x, i) => {
      if (x.top === null) return;
      if (prev !== null && x.top > chars[prev].top + 4) {
        rows++;
        const at = /\s/.test(s[i]) || /\s/.test(s[prev]) || /\s/.test(s[i - 1] || ' ');
        let a = i, z = i; while (a > 0 && !/\s/.test(s[a - 1])) a--; while (z < s.length && !/\s/.test(s[z])) z++;
        if (!at && z - a <= 40) bad.push(s.slice(Math.max(0, i - 6), i) + '|' + s.slice(i, i + 6));
      }
      prev = i;
    });
    return { rows, bad };
  },
  elems: () => document.querySelectorAll('.cm-content img, .cm-content iframe, .cm-content script, .cm-content a, .cm-content link, .cm-content style, .cm-content object, .cm-content embed, .cm-content video, .cm-content audio').length,
};
"""

# ---- A. untrusted: typesetting, nothing requested, the peek's word ----
wait("ready with the repository from the command line",
     "document.body.dataset.ready === '1' && __cr.state().repo === 'repo' && __cr.state().listing > 0", 20000)
ev("helpers; open src/lib.rs", HELPERS + "localStorage.removeItem('e2eFails'); await __cr.open('src/lib.rs'); return __t.port")
wait("untrusted, doc blocks typeset",
     "__cr.lsp().langs.rust === 'untrusted' && __cr.docBlocks().length === 4 && document.querySelectorAll('.cm-doc-block').length >= 3")
ev("typeset without trust: tags as letters, no loading element, links plain", r"""
const blocks = __cr.docBlocks();
const crate = document.querySelector('.cm-doc-block[data-line="1"]');
__t.ok(crate, 'crate block drawn');
const txt = crate.textContent;
__t.ok(txt.includes('<img src="http://127.0.0.1:' + __t.port + '/a">'), 'img tag shown as letters: ' + txt);
__t.ok(txt.includes('<script>window.__pwned = 1</script>') && txt.includes('<iframe src='), 'script and iframe as letters');
__t.ok(txt.includes('[그림: 그림 설명] (http://127.0.0.1:' + __t.port + '/b)'), 'picture as alt text and address');
__t.ok(txt.includes('밖 링크') && txt.includes('(http://127.0.0.1:' + __t.port + '/c)'), 'external link text and address');
__t.ok(__t.elems() === 0, 'no element that loads anything in the code: ' + __t.elems());
__t.ok(window.__pwned === undefined, 'no script ran');
__t.ok(document.querySelectorAll('.cm-doc-live').length === 0, 'no clickable code link before trust');
const codelinks = [...crate.querySelectorAll('.cm-doc-codelink')].map((e) => e.dataset.dest);
__t.ok(document.querySelector('[data-testid=minimap] canvas'), 'minimap drawn');
__t.ok(document.querySelector('.cm-doc-block .cm-doc-pre'), 'doc-test fence drawn');
const fence = document.querySelector('.cm-doc-block[data-line="10"] .cm-doc-pre').textContent;
__t.ok(!fence.includes('use demo::Thing') && fence.includes('Thing::make(3)'), 'hidden # line: ' + fence);
const nums = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].filter((e) => e.style.visibility !== 'hidden').map((e) => e.textContent.replace('¶', '')).filter(Boolean);
return { blocks, codelinks, fence, gutterFirst: nums.slice(0, 6), aligned: __t.aligned('typeset blocks on screen') };
""", "typesetUntrusted")
snap("e2e-1d-1-typeset.png")
ev("peek without trust says how", r"""
__cr.place('make(1)', 0); await __t.sleep(50);
__t.key({ key: ' ', code: 'Space', altKey: true }, window); await __t.sleep(300);
const p = __cr.peek(); __t.ok(p && p.message.includes('신뢰하면 엿볼 수 있습니다'), 'untrusted peek ' + JSON.stringify(p));
__t.key({ key: 'Escape', code: 'Escape' }, window); await __t.sleep(100);
__t.ok(__cr.peek() === null, 'Esc closes'); return p.message;
""", "peekUntrusted")
count("count-0.txt")
ev("press the external link, the picture and the addresses", r"""
const href = location.href;
for (const sel of ['.cm-doc-ext', '.cm-doc-img', '.cm-doc-url', '.cm-doc-codelink']) for (const e of document.querySelectorAll(sel)) __t.press(e);
await __t.sleep(1000);
__t.ok(location.href === href, 'the page did not go anywhere');
return document.querySelectorAll('.cm-doc-ext, .cm-doc-img, .cm-doc-url').length;
""", "pressed")
count("count-1.txt")
ev("positive control: the same comment as HTML through innerHTML", r"""
const raw = [__cr.lineText(3), __cr.lineText(4)].map((l) => l.replace(/^\/\/! ?/, '')).join('\n');
const html = raw.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, '<img alt="$1" src="$2">').replace(/\[([^\]]*)\]\(([^)]+)\)/g, '<a href="$2">$1</a>');
const div = document.createElement('div');
div.style.cssText = 'position:fixed;left:0;top:0;width:200px;height:200px;opacity:0.01';
div.innerHTML = html;
document.body.append(div);
await __t.sleep(1500);
const made = { img: div.querySelectorAll('img').length, iframe: div.querySelectorAll('iframe').length, a: div.querySelectorAll('a').length, html };
div.remove();
return made;
""", "control")
count("count-2.txt")

# ---- B. the reading line, raw on touch, copy, search, back/forward ----
ev("reading line at the top: pub fn first (right after the jump and once the blocks are drawn)", r"""
await __cr.open('README.md'); await __t.sleep(200); await __cr.open('src/lib.rs');
__cr.scrollTo(30); await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
const early = __t.top('pub fn first()'); await __t.sleep(600); window.__y0 = __t.top('pub fn first()');
__t.near(early, __y0, 'opened at line 30: the top line holds while blocks above are drawn');
return { early, y: __y0, line: __cr.state().line };
""", "readingStart")
ev("typesetting off and on keeps it", r"""
document.querySelector('[data-testid=toggle-doc]').click(); await __t.sleep(500);
const off = __t.top('pub fn first()'); const blocksOff = document.querySelectorAll('.cm-doc-block').length;
__t.ok(blocksOff === 0, 'off: no block'); __t.near(off, __y0, 'off');
document.querySelector('[data-testid=toggle-doc]').click(); await __t.sleep(500);
const on = __t.top('pub fn first()'); __t.near(on, __y0, 'on again');
return { y0: __y0, off, on, settings: __cr.overlays().view };
""", "toggleKeeps")
ev("one block above the top opened and closed by hand keeps it", r"""
__t.ok(__cr.toggleDoc(10), 'block 10'); await __t.sleep(400);
const raw = __cr.docBlocks().find((b) => b.first === 10).raw; const y1 = __t.top('pub fn first()');
__t.ok(raw, 'raw by hand'); __t.near(y1, __y0, 'opened');
__cr.toggleDoc(10); await __t.sleep(400); const y2 = __t.top('pub fn first()'); __t.near(y2, __y0, 'closed');
return { raw, y1, y2 };
""", "blockKeeps")
ev("the mark next to the number opens one block only", r"""
__cr.scrollTo(1); await __t.sleep(300);
const mark = document.querySelector('.cm-doc-toggle[data-from]');
const yTop = __t.top('pub mod ext;');
__t.mouse(mark, 'mousedown', 1, 1); await __t.sleep(300);
const bl = __cr.docBlocks(); __t.ok(bl[0].raw && bl.slice(1).every((b) => !b.raw), 'only the first raw ' + JSON.stringify(bl));
const nums = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].filter((e) => e.style.visibility !== 'hidden').map((e) => e.textContent.replace('¶', '')).filter(Boolean).slice(0, 8);
return { blocks: bl, nums, topBefore: yTop, topAfter: __t.top('pub mod ext;') };
""", "markOpens")
snap("e2e-1d-2-raw-by-hand.png")
ev("close it again", "__t.mouse(document.querySelector('.cm-doc-toggle[data-from]'), 'mousedown', 1, 1); await __t.sleep(200); return __cr.docBlocks()[0].raw")
ev("reading line for the disk change", "__cr.scrollTo(30); await __t.sleep(400); window.__y0 = __t.top('pub fn first()'); window.__reloaded = __cr.state().reloadedAt; window.__draws = __cr.minimap().draws; return __y0")
# (Foundation passes process arguments decomposed (NFD): no Hangul in sh steps, \u escapes instead)
sh("another editor adds three lines to the doc comment above",
   "python3 -c \"import sys; p=sys.argv[1]; L=open(p,encoding='utf-8').read().split('\\n'); "
   "L[10:10]=['/// \\uB354\\uD55C \\uC904 \\uD558\\uB098.', '/// \\uB354\\uD55C \\uC904 \\uB458.', '///']; "
   "open(p,'w',encoding='utf-8').write('\\n'.join(L))\" \"$E2E_REPO/src/lib.rs\"")
wait("reloaded with the longer block", "__cr.state().reloadedAt !== __reloaded && __cr.docBlocks().some((b) => b.first === 10 && b.last === 20)", 5000)
ev("the reading line did not move; the prose and the minimap followed", r"""
await __t.sleep(400);
const y = __t.top('pub fn first()'); __t.near(y, __y0, 'after disk change');
const b = document.querySelector('.cm-doc-block[data-line="10"]');
return { y, y0: __y0, prose: b ? b.textContent.slice(0, 40) : null, drawsBefore: __draws, drawsAfter: __cr.minimap().draws, aligned: __t.aligned('after the disk change made a block taller') };
""", "diskChange")
ev("a selection across a block shows it raw and copies the source", r"""
__cr.selectRange('/// 물건 하나.', 'pub struct Thing'); await __t.sleep(200);
const raw = __cr.docBlocks().find((b) => b.first === 10).raw;
const dt = new DataTransfer();
const e = new ClipboardEvent('copy', { clipboardData: dt, bubbles: true, cancelable: true });
document.querySelector('.cm-content').dispatchEvent(e);
const text = dt.getData('text/plain');
__t.ok(raw, 'raw while selected'); __t.ok(text.startsWith('/// 물건 하나.\n/// 더한 줄 하나.') && text.includes('/// ```') && text.endsWith('pub struct Thing'), 'copied ' + JSON.stringify(text));
__cr.place('pub fn second'); await __t.sleep(200);
return { raw, copied: text, rawAfterLeaving: __cr.docBlocks().find((b) => b.first === 10).raw };
""", "copy")
ev("a drag across a block: typeset while the button is held, raw once let go", r"""
__cr.scrollTo(1); await __t.sleep(300); __cr.place('pub mod shapes;'); await __t.sleep(100);
__t.ok(!__cr.docBlocks().find((b) => b.first === 10).raw, 'block 10 typeset before the drag');
const a = __cr.coordsOf('pub mod shapes'), b = __cr.coordsOf('pub struct Thing');
const c = document.querySelector('.cm-content');
__t.mouse(c, 'mousedown', a.x, a.y, { buttons: 1, detail: 1 }); await __t.sleep(50);
__t.mouse(c, 'mousemove', b.x, b.y - 2, { buttons: 1, detail: 1 }); await __t.sleep(50);
__t.mouse(c, 'mousemove', b.x, b.y, { buttons: 1, detail: 1 }); await __t.sleep(300);
const sel = __cr.lsp().selection;
const during = __cr.docBlocks().find((x) => x.first === 10).raw;
__t.mouse(document, 'mouseup', b.x, b.y, { detail: 1 }); await __t.sleep(400);
const after = __cr.docBlocks().find((x) => x.first === 10).raw;
__t.ok(sel && sel.includes('/// 물건 하나.'), 'the drag selected across the block ' + JSON.stringify(sel));
__t.soft(!during, 'drag: the block stays typeset while the button is held');
__t.soft(after, 'drag: the block is raw once the button is let go');
__cr.place('pub fn second'); await __t.sleep(200);
return { selected: sel.length, rawWhileHeld: during, rawAfter: after };
""", "dragSelect")
ev("search for a word inside a doc comment", "__cr.scrollTo(1); await __t.sleep(200); __t.key({ key: 'F', code: 'KeyF', metaKey: true, shiftKey: true }, window); await __t.sleep(100); await __t.type('[data-testid=search-field]', 'Thing::make(3)'); return true")
wait("found", "__cr.search() && !__cr.search().running && __cr.search().n === 1", 5000)
ev("open the result: the block opens raw and the place is marked", r"""
document.querySelector('[data-testid=location-list] .row').click(); await __t.sleep(600);
const b = __cr.docBlocks().find((x) => x.first === 10);
const mark = document.querySelector('.cm-target');
__t.ok(b.raw, 'block raw'); __t.ok(mark && mark.textContent === 'Thing::make(3)', 'marked ' + (mark && mark.textContent));
const st = __t.top('let t = Thing::make(3)');
__t.ok(st !== null && st >= 0 && st < __t.scroller().clientHeight, 'the line is on screen ' + st);
return { block: b, mark: mark.textContent, caret: __cr.lsp().caret };
""", "searchOpens")
snap("e2e-1d-3-search-into-comment.png")
ev("close search; leave the comment; back and forward", r"""
__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=search-field]')); await __t.sleep(100);
__cr.place('pub fn second'); await __t.sleep(200);
const left = __cr.docBlocks().find((x) => x.first === 10).raw;
__t.key({ key: '[', code: 'BracketLeft', metaKey: true }, window); await __t.sleep(400);
__t.key({ key: ']', code: 'BracketRight', metaKey: true }, window); await __t.sleep(400);
const b = __cr.docBlocks().find((x) => x.first === 10);
__t.ok(b.raw, 'forward to the comment line opens it raw ' + JSON.stringify(__cr.lsp().caret));
return { left, forward: b.raw, caret: __cr.lsp().caret };
""", "backForward")

ev("typeset prose breaks at spaces; the long word and the address wrap inside the block", r"""
__cr.scrollTo(__cr.state().docLines); await __t.sleep(500);
const last = __cr.docBlocks().at(-1);
const block = document.querySelector('.cm-doc-block[data-line="' + last.first + '"]');
__t.ok(block, 'the last block drawn ' + JSON.stringify(last));
const ps = [...block.querySelectorAll('.cm-doc-prose p')];
const br = ps.map((p) => __t.breaks(p));
const bad = br.flatMap((b) => b.bad);
__t.soft(bad.length === 0, 'typeset Rust prose breaks at spaces: ' + JSON.stringify(bad.slice(0, 8)));
__t.soft(br.filter((b) => b.rows > 1).length === 3, 'paragraph, word and address each wrap: ' + JSON.stringify(br.map((b) => b.rows)));
const prose = block.querySelector('.cm-doc-prose');
__t.soft(prose.scrollWidth <= prose.clientWidth + 1 && block.scrollWidth <= block.clientWidth + 1, 'nothing sticks out of the block: ' + [prose.scrollWidth, prose.clientWidth, block.scrollWidth, block.clientWidth]);
return { block: last, rows: br.map((b) => b.rows), bad: bad.slice(0, 8), aligned: __t.aligned('under the last block') };
""", "typesetBreaks")
snap("e2e-1d-3b-typeset-wrap.png")

# ---- C. prose files and the minimap (still untrusted) ----
ev("open README.md", "await __cr.open('README.md'); await __t.sleep(500); return __cr.state().docLines")
ev("prose wraps; continuations have no number; bullets hang", r"""
const v = document.querySelector('.cm-editor');
__t.ok(v.querySelector('.cm-lineWrapping'), 'wrapping on');
const lh = __cr.geometry().lineHeight;
const lines = [...document.querySelectorAll('.cm-line')];
const tall = lines.map((l) => Math.round(l.getBoundingClientRect().height / lh));
const nums = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].filter((e) => e.style.visibility !== 'hidden').filter((e) => e.textContent).length;
const hang = lines.filter((l) => (l.getAttribute('style') || '').includes('text-indent')).map((l) => l.textContent.slice(0, 6));
__t.ok(tall[2] > 3, 'paragraph wraps ' + tall); __t.ok(nums === __cr.state().docLines, 'one number per line: ' + nums);
__t.ok(hang.length === 2, 'list item and quote hang ' + JSON.stringify(hang));
__t.ok(document.querySelector('[data-testid=toggle-wrap]') && !document.querySelector('[data-testid=toggle-doc]'), 'switches');
const br = lines.map((l) => __t.breaks(l)).filter((b) => b.rows > 1);
const bad = br.flatMap((b) => b.bad);
__t.soft(bad.length === 0, 'README rows break at spaces: ' + JSON.stringify(bad.slice(0, 8)));
__t.soft(br.length >= 5, 'the long word and the address wrap too: ' + br.length + ' wrapped lines');
__t.soft(__t.scroller().scrollWidth <= __t.scroller().clientWidth, 'no sideways scroll: ' + __t.scroller().scrollWidth + ' > ' + __t.scroller().clientWidth);
return { rows: tall, numbers: nums, hang, breaks: br.map((b) => b.rows), badBreaks: bad.slice(0, 8), scrollWidth: __t.scroller().scrollWidth, clientWidth: __t.scroller().clientWidth };
""", "wrap")
snap("e2e-1d-4-wrap.png")
ev("wrap off", "document.querySelector('[data-testid=toggle-wrap]').click(); await __t.sleep(400); __t.ok(!document.querySelector('.cm-lineWrapping'), 'off'); return __t.scroller().scrollWidth > __t.scroller().clientWidth")
sh("settings after wrap off", 'cat "$E2E_OUT/data/settings.json" > "$E2E_OUT/settings-wrap-off.json"')
ev("reload the page", "window.__old = 1; setTimeout(() => location.reload(), 10); return true")
wait("ready again", "!window.__old && document.body.dataset.ready === '1' && window.__cr && __cr.state().listing > 0", 20000)
ev("wrap is remembered off; on again", HELPERS + r"""
await __cr.open('README.md'); await __t.sleep(400);
const remembered = !document.querySelector('.cm-lineWrapping') && __cr.overlays().view.wrap === false;
__t.ok(remembered, 'remembered off');
document.querySelector('[data-testid=toggle-wrap]').click(); await __t.sleep(300);
__t.ok(document.querySelector('.cm-lineWrapping'), 'on again');
await __cr.open('LICENSE'); await __t.sleep(300);
const license = !!document.querySelector('.cm-lineWrapping');
await __cr.open('src/lib.rs'); await __t.sleep(300);
__t.ok(!document.querySelector('.cm-lineWrapping'), 'code never wraps');
return { remembered, license };
""", "wrapRemembered")
ev("search in the wrapped README: the result line is on screen and numbered", r"""
await __cr.open('README.md'); await __t.sleep(300); __cr.scrollTo(1);
__t.key({ key: 'F', code: 'KeyF', metaKey: true, shiftKey: true }, window); await __t.sleep(100);
await __t.type('[data-testid=search-field]', '끝 줄'); return true;
""")
wait("found in README", "__cr.search() && !__cr.search().running && __cr.search().n === 1", 5000)
ev("open it", r"""
document.querySelector('[data-testid=location-list] .row').click(); await __t.sleep(600);
const mark = document.querySelector('.cm-target'); __t.ok(mark && mark.textContent === '끝 줄', 'marked');
const r = mark.getBoundingClientRect(), sc = __t.scroller().getBoundingClientRect();
__t.ok(r.top >= sc.top && r.bottom <= sc.bottom, 'on screen ' + JSON.stringify({ mark: [r.top, r.bottom], scroller: [sc.top, sc.bottom], st: __t.scroller().scrollTop, sh: __t.scroller().scrollHeight }));
// '끝 줄' is line 8; the first gutter element is the hidden width sizer
const num = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].find((g) => g.textContent === '8' && g.style.visibility !== 'hidden');
const line = mark.closest('.cm-line').getBoundingClientRect().top;
__t.ok(num && Math.abs(num.getBoundingClientRect().top - line) < 1, 'number 8 beside the line ' + JSON.stringify({ num: num && num.getBoundingClientRect().top, line, nums: [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].map((g) => [g.textContent, Math.round(g.getBoundingClientRect().top)]) }));
const out = { wrapped: !!document.querySelector('.cm-lineWrapping'), numberTop: num.getBoundingClientRect().top, lineTop: line, markTop: r.top, scrollerBottom: sc.bottom };
__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=search-field]')); await __t.sleep(100);
await __cr.open('src/lib.rs'); await __t.sleep(300);
return out;
""", "searchWrapped")
ev("minimap: press below the box jumps there", r"""
__cr.scrollTo(1); await __t.sleep(400);
const m = document.querySelector('[data-testid=minimap]'); const r = m.getBoundingClientRect();
const before = __cr.minimap();
__t.mouse(m, 'mousedown', r.left + 40, r.top + 250); __t.mouse(window, 'mouseup', r.left + 40, r.top + 250);
await __t.sleep(400);
const after = __cr.minimap();
__t.ok(after.scrollTop > before.scrollTop + 100, 'jumped ' + JSON.stringify([before, after]));
__t.ok(after.box.first <= 126 && after.box.last >= 126, 'the pressed line is on screen ' + JSON.stringify(after.box));
return { before, after };
""", "minimapPress")
ev("minimap: drag the box", r"""
const m = document.querySelector('[data-testid=minimap]'); const b = document.querySelector('.cm-minimap-box').getBoundingClientRect();
const s0 = __cr.minimap().scrollTop;
__t.mouse(m, 'mousedown', b.left + 40, b.top + 5); __t.mouse(window, 'mousemove', b.left + 40, b.top - 40); __t.mouse(window, 'mouseup', b.left + 40, b.top - 40);
await __t.sleep(300);
const s1 = __cr.minimap().scrollTop;
__t.ok(s1 < s0 - 50, 'dragged up ' + s0 + ' -> ' + s1);
return { s0, s1, stats: __cr.minimap() };
""", "minimapDrag")
snap("e2e-1d-5-minimap.png")
ev("minimap off and on", r"""
document.querySelector('[data-testid=toggle-minimap]').click(); await __t.sleep(300);
const off = !document.querySelector('[data-testid=minimap]') && getComputedStyle(__t.scroller()).marginRight === '0px';
document.querySelector('[data-testid=toggle-minimap]').click(); await __t.sleep(300);
__t.ok(off && document.querySelector('[data-testid=minimap]'), 'toggled');
return off;
""")

# ---- D. trust: code links and the peek ----
ev("trust the folder", "__cr.scrollTo(1); document.querySelector('[data-testid=trust-on]').click(); return true")
wait("rust-analyzer ready", "__cr.lsp().langs.rust === 'ready'", 180000, "msRustReady")
sh("language servers while trusted", "ps -axo ppid=,pid=,comm= | awk -v p=$E2E_HPID '$1==p' > \"$E2E_OUT/servers-running.txt\"")
wait("code links answered", "document.querySelectorAll('.cm-doc-block[data-line=\"1\"] .cm-doc-live').length >= 2", 60000)
ev("Thing and make are clickable; Vec (outside) is not", r"""
const spans = [...document.querySelectorAll('.cm-doc-block[data-line="1"] .cm-doc-codelink')];
const info = spans.map((e) => ({ dest: e.dataset.dest, live: e.classList.contains('cm-doc-live'), line: Number(e.dataset.line), col: Number(e.dataset.col) }));
const vec = info.find((i) => i.dest === 'Vec');
const a = await __cr.ask('definition', 'src/lib.rs', vec.line, vec.col);
const control = { state: a.state, items: a.items.map((l) => ({ path: l.path, outside: l.outside })) };
__t.ok(!vec.live, 'Vec not clickable');
__t.ok(a.items.length && a.items.every((l) => !l.path && l.outside), 'the server answers Vec outside the folder ' + JSON.stringify(control));
__t.ok(info.find((i) => i.dest === '`Thing`').live && info.find((i) => i.dest === 'Thing::make').live, 'Thing and make live');
return { info, vecAnswer: control };
""", "codeLinks")
snap("e2e-1d-6-code-links.png")
ev("press [`Thing`]: to its definition", "const e = [...document.querySelectorAll('.cm-doc-live')].find((x) => x.dataset.dest === '`Thing`'); window.__before = __cr.state().line; __t.mouse(e, 'mousedown', 1, 1); return true")
wait("at struct Thing", "__cr.lsp().caret && __cr.lsp().caret.line === 21", 3000)
ev("back with cmd+[", "__t.key({ key: '[', code: 'BracketLeft', metaKey: true }, window); await __t.sleep(400); return { line: __cr.state().line, before: __before, canForward: __cr.state().canForward }", "linkBack")
ev("uses of Thing (alt+F7)", "__cr.scrollTo(30); await __t.sleep(200); __cr.place('Thing {'); await __t.sleep(50); __t.key({ key: 'F7', code: 'F7', altKey: true }, window); return true")
wait("uses listed", "document.querySelectorAll('[data-testid=location-list] .row').length >= 3", 15000)
ev("a use inside the crate doc: the block opens raw and the place is marked", r"""
await __t.sleep(300);
const rows = [...document.querySelectorAll('[data-testid=location-list] .row')];
const texts = rows.map((r) => r.textContent.trim().slice(0, 60));
const inDoc = rows.find((r) => r.textContent.includes('[`Thing`]'));
// rust-analyzer (this version) does not list intra-doc links or doc tests as uses,
// so the list cannot point into a typeset block here: record what it lists; the
// list opens a row with the same jump as the search results (tested in B)
if (!inDoc) { document.querySelector('[data-testid=location-list] header .icon').click(); await __t.sleep(100); return { rows: texts, intoComment: false }; }
inDoc.click(); await __t.sleep(600);
const b = __cr.docBlocks().find((x) => x.first === 1);
const mark = document.querySelector('.cm-target');
__t.ok(b.raw && mark && mark.textContent === 'Thing', 'raw and marked ' + JSON.stringify(b) + ' ' + (mark && mark.textContent));
document.querySelector('[data-testid=location-list] header .icon').click(); await __t.sleep(100);
return { rows: texts, block: b, caret: __cr.lsp().caret };
""", "usesIntoComment")
ev("peek at make's definition from first()", r"""
__cr.scrollTo(28); await __t.sleep(300);
__cr.place('make(1)'); await __t.sleep(50);
window.__peekY = __t.top('let a = Thing::make(1)'); window.__aboveY = __t.top('pub fn first()');
__t.key({ key: ' ', code: 'Space', altKey: true }, window);
return __peekY;
""")
wait("peek drawn", "__cr.peek() && __cr.peek().items.length === 1 && __cr.peek().shown > 0", 10000)
ev("the peek: head, target, height; the line and above did not move", r"""
await __t.sleep(300);
const p = __cr.peek(); const lh = __cr.geometry().lineHeight;
__t.ok(p.head.startsWith('src/lib.rs:27'), 'head ' + p.head); __t.ok(p.target.includes('pub fn make'), 'target ' + p.target);
__t.ok(p.height <= 14 * lh + 4, 'at most 14 lines ' + p.height);
__t.near(__t.top('let a = Thing::make(1)'), __peekY, 'caret line'); __t.near(__t.top('pub fn first()'), __aboveY, 'line above');
const box = document.querySelector('[data-testid=peek]').getBoundingClientRect(); const line = __cr.lineTop('let a = Thing::make(1)');
__t.ok(box.top >= line.bottom - 1 && box.top - line.bottom < 8, 'right under the caret line');
__t.soft(p.targetShown, 'definition peek: the target line is in view ' + JSON.stringify(p));
return { peek: p, lineHeight: lh, focus: document.activeElement === document.querySelector('[data-testid=peek]'), aligned: __t.aligned('definition peek open', true) };
""", "peekDefinition")
snap("e2e-1d-7-peek-definition.png")
ev("no peek inside the peek", "__t.key({ key: ' ', code: 'Space', altKey: true }, document.querySelector('[data-testid=peek]')); await __t.sleep(300); return __cr.peek().kind")
ev("Enter opens it in the code (back/forward keeps it)", "__t.key({ key: 'Enter', code: 'Enter' }, document.querySelector('[data-testid=peek]')); await __t.sleep(400); __t.ok(__cr.peek() === null, 'closed'); return __cr.lsp().caret", "peekEnter")
ev("back", "__t.key({ key: '[', code: 'BracketLeft', metaKey: true }, window); await __t.sleep(400); return __cr.state().line")
ev("peek at make's uses", r"""
__cr.place('make(n'); await __t.sleep(50);
window.__peekY = __t.top('pub fn make(n');
__t.key({ key: ' ', code: 'Space', altKey: true, shiftKey: true }, window); return true;
""")
wait("uses peeked", "__cr.peek() && __cr.peek().kind === 'references' && __cr.peek().items.length >= 3 && __cr.peek().shown > 0", 10000)
ev("the uses peek opens with its list; the caret line is on screen", r"""
await __t.sleep(400);
const p0 = __cr.peek();
// the caret line was scrolled just past the top (the back jump put line 28 at the top):
// opening brought it to the top so the peek opens on screen; from here it holds
window.__hiddenBefore = __peekY; window.__peekY = __t.top('pub fn make(n');
__t.ok(__hiddenBefore < 0 && __peekY >= 0 && __peekY < 60, 'brought to the top ' + __hiddenBefore + ' -> ' + __peekY);
__t.ok(document.querySelectorAll('[data-testid=peek] .cm-peek-row').length === p0.items.length, 'the list is shown');
__t.soft(p0.targetShown, 'uses peek: the first place is in view');
const sticky = [...document.querySelectorAll('.cm-sticky-row')].reduce((m, r) => Math.max(m, r.getBoundingClientRect().bottom), 0);
const caret = __cr.lineTop('pub fn make(n');
__t.soft(caret.top >= sticky - 1, 'uses peek: the caret line is not under the sticky rows ' + JSON.stringify({ sticky, caret }));
return { first: p0, stickyBottom: sticky, caretTop: caret.top, aligned: __t.aligned('uses peek open', true) };
""", "peekUsesOpen")
snap("e2e-1d-8-peek-uses.png")
ev("arrow down picks the second place", r"""
__t.key({ key: 'ArrowDown', code: 'ArrowDown' }, document.querySelector('[data-testid=peek]')); await __t.sleep(500);
const p1 = __cr.peek(); __t.ok(p1.index === 1, 'index ' + p1.index);
__t.soft(p1.targetShown, 'uses peek: the second place is in view after arrow down');
__t.near(__t.top('pub fn make(n'), __peekY, 'open');
return { second: p1, aligned: __t.aligned('after arrow down in the peek', true) };
""", "peekUsesSecond")
snap("e2e-1d-8b-peek-uses-second.png")
ev("arrow up back to the first; Esc closes; the line stayed", r"""
__t.key({ key: 'ArrowUp', code: 'ArrowUp' }, document.querySelector('[data-testid=peek]')); await __t.sleep(500);
const p2 = __cr.peek(); __t.ok(p2.index === 0, 'index ' + p2.index);
__t.soft(p2.targetShown, 'uses peek: the first place is in view after arrow up');
const aligned = __t.aligned('after arrow up in the peek', true);
__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); await __t.sleep(300);
__t.ok(__cr.peek() === null, 'closed'); __t.near(__t.top('pub fn make(n'), __peekY, 'closed');
return { back: p2.index, caretLineBefore: __hiddenBefore, caretLineOpen: __peekY, aligned, closedAligned: __t.aligned('peek closed') };
""", "peekUses")
ev("peek from the last line on screen: scrolled just enough to show the box, the caret line stays", r"""
const sc = __t.scroller();
__cr.scrollTo(150); await __t.sleep(300);
// the visible bottom is the scroller's top plus its client height (a scroll bar is not visible code)
const bottom = () => sc.getBoundingClientRect().top + sc.clientHeight;
// the line's own box (its text is shorter than the line height)
const lineBox = () => [...document.querySelectorAll('.cm-content > .cm-line')].find((l) => l.textContent.includes('Thing::make(9)')).getBoundingClientRect();
for (let i = 0; i < 2; i++) { const l = lineBox(); sc.scrollTop += l.bottom - bottom(); await __t.sleep(300); }
const before = lineBox();
__t.ok(before.bottom <= bottom() + 1 && before.bottom > bottom() - 30, 'the caret line is the last on screen ' + JSON.stringify([before, bottom(), sc.getBoundingClientRect().bottom, sc.scrollTop, sc.scrollHeight, sc.clientHeight]));
__cr.place('make(9)'); await __t.sleep(50);
window.__st0 = sc.scrollTop;
window.__slog = []; const t0 = performance.now(); sc.addEventListener('scroll', () => __slog.push([Math.round(performance.now() - t0), Math.round(sc.scrollTop), document.querySelector('[data-testid=peek]') ? Math.round(document.querySelector('[data-testid=peek]').getBoundingClientRect().height) : 0]));
__t.key({ key: ' ', code: 'Space', altKey: true }, window);
return before;
""")
wait("bottom peek drawn", "__cr.peek() && __cr.peek().items.length === 1 && __cr.peek().shown > 0", 10000)
ev("the box's bottom is on screen and the caret line too", r"""
await __t.sleep(600);
const sc = __t.scroller(); const r = sc.getBoundingClientRect(); const scb = { top: r.top, bottom: r.top + sc.clientHeight };
const box = document.querySelector('[data-testid=peek]').getBoundingClientRect();
const line = [...document.querySelectorAll('.cm-content > .cm-line')].find((l) => l.textContent.includes('Thing::make(9)')).getBoundingClientRect();
__t.soft(box.bottom <= scb.bottom + 1, 'bottom peek: the box ends on screen ' + JSON.stringify({ box: [box.top, box.bottom], screen: [scb.top, scb.bottom] }));
__t.soft(line.top >= scb.top - 1 && line.bottom <= scb.bottom + 1, 'bottom peek: the caret line is on screen ' + JSON.stringify(line));
// the least scroll: the box's bottom is at the screen's bottom (within its 4 px of space)
__t.soft(box.bottom >= scb.bottom - 12, 'bottom peek: scrolled no more than needed ' + (scb.bottom - box.bottom));
const out = { box: [box.top, box.bottom], line: [line.top, line.bottom], screen: [scb.top, scb.bottom], scrolled: sc.scrollTop - __st0, scrolls: __slog, aligned: __t.aligned('peek opened at the bottom', false) };
return out;
""", "peekBottom")
snap("e2e-1d-8c-peek-bottom.png")
ev("close it", "__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); await __t.sleep(200); return __cr.peek() === null")
ev("Esc order: open the call picture of first(), then a peek", r"""
__cr.scrollTo(28); await __t.sleep(300); __cr.place('first()'); await __t.sleep(50);
__t.key({ key: 'h', code: 'KeyH', ctrlKey: true, altKey: true }, window);
return true;
""")
wait("call picture shown", "__cr.relation() && __cr.relation().view", 20000)
ev("peek at make(1) with the picture open", "__cr.place('make(1)'); await __t.sleep(50); __t.key({ key: ' ', code: 'Space', altKey: true }, window); return true")
wait("peek over the picture", "__cr.peek() && __cr.peek().shown > 0", 10000)
ev("Esc closes the peek first (focus in the peek), the picture stays", r"""
await __t.sleep(200);
__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); await __t.sleep(300);
const a = { peek: __cr.peek() !== null, picture: __cr.relation() !== null };
__t.soft(!a.peek && a.picture, 'Esc in the peek: the peek closes first ' + JSON.stringify(a));
if (a.peek) { __t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); await __t.sleep(200); }
if (!__cr.relation()) { __cr.place('first()'); __t.key({ key: 'h', code: 'KeyH', ctrlKey: true, altKey: true }, window); await __t.sleep(3000); }
// again with the focus elsewhere (the page body)
__cr.place('make(1)'); __t.key({ key: ' ', code: 'Space', altKey: true }, window); await __t.sleep(1500);
document.activeElement && document.activeElement.blur(); await __t.sleep(50);
__t.key({ key: 'Escape', code: 'Escape' }, document.body); await __t.sleep(300);
const b = { peek: __cr.peek() !== null, picture: __cr.relation() !== null };
__t.soft(!b.peek && b.picture, 'Esc elsewhere: the peek closes first ' + JSON.stringify(b));
__t.key({ key: 'Escape', code: 'Escape' }, document.body); await __t.sleep(300);
const c = { peek: __cr.peek() !== null, picture: __cr.relation() !== null };
__t.soft(!c.peek && !c.picture, 'the next Esc closes the picture ' + JSON.stringify(c));
if (__cr.peek()) { __t.key({ key: 'Escape', code: 'Escape' }, document.body); await __t.sleep(200); }
if (__cr.relation()) { __t.key({ key: 'Escape', code: 'Escape' }, document.body); await __t.sleep(200); }
return { inPeek: a, elsewhere: b, next: c };
""", "escOrder")
ev("peek at far(): its file is a link to outside the folder", "__cr.place('far()'); await __t.sleep(50); __t.key({ key: ' ', code: 'Space', altKey: true }, window); return true")
wait("answered", "__cr.peek() && (__cr.peek().items.length > 0 || (__cr.peek().message && __cr.peek().message !== '묻는 중…'))", 10000)
ev("where it is, not what it holds", r"""
const p = __cr.peek();
__t.ok(p.items.length === 1 && !p.items[0].path && p.items[0].outside, 'outside ' + JSON.stringify(p));
__t.ok(p.shown === 0 && p.note.includes('저장소 밖'), 'nothing read');
__t.ok(!document.querySelector('[data-testid=peek]').textContent.includes('저장소 밖의 줄'), 'the outside line is not on screen');
const raw = await __cr.ask('definition', 'src/lib.rs', __cr.lsp().caret.line, __cr.lsp().caret.col);
__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); await __t.sleep(100);
return { peek: p, answer: raw.items };
""", "peekOutsideLink")
sh("positive control: the outside file read directly", 'cat "$E2E_OUT/outside/ext.rs" > "$E2E_OUT/outside-read.txt"')
ev("peek at Vec::new (the standard library)", "__cr.place('Vec::new'); await __t.sleep(50); __t.key({ key: ' ', code: 'Space', altKey: true }, window); return true")
wait("answered", "__cr.peek() && (__cr.peek().items.length > 0 || (__cr.peek().message && __cr.peek().message !== '묻는 중…'))", 15000)
ev("outside: only where", r"""
const p = __cr.peek();
__t.ok(p.items.length >= 1 && p.items.every((i) => !i.path && i.outside) && p.shown === 0, 'std outside ' + JSON.stringify(p));
__t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); await __t.sleep(100);
return p;
""", "peekStd")
ev("peek at area (another file)", "__cr.place('area(2)'); await __t.sleep(50); __t.key({ key: ' ', code: 'Space', altKey: true }, window); return true")
wait("area peeked", "__cr.peek() && __cr.peek().items.length === 1 && __cr.peek().shown > 0", 10000)
sh("another editor adds two lines at the top of shapes.rs",
   "python3 -X utf8 -c \"import sys; p=sys.argv[1]; s=open(p).read(); open(p,'w').write('// one\\n// two\\n' + s)\" \"$E2E_REPO/src/shapes.rs\"")
wait("the peek follows the line", "__cr.peek() && __cr.peek().items[0].line === 4 && !__cr.peek().items[0].stale && __cr.peek().target.includes('pub fn area')", 10000, "msPeekFollow")
sh("another editor removes the line",
   "python3 -X utf8 -c \"import sys; p=sys.argv[1]; s=open(p).read(); open(p,'w').write(s.replace('pub fn area(w: u32) -> u32 {\\n', 'pub fn area2(w: u32) -> u32 {\\n'))\" \"$E2E_REPO/src/shapes.rs\"")
wait("the peek says stale", "__cr.peek() && __cr.peek().items[0].stale", 10000, "msPeekStale")
ev("stale peek", "const p = __cr.peek(); __t.key({ key: 'Escape', code: 'Escape' }, document.querySelector('[data-testid=peek]')); return p", "peekStale")
snap("e2e-1d-9-after-peeks.png")

# ---- E. Python: the docstring and what ty answers inside it ----
ev("open m.py", "await __cr.open('m.py'); await __t.sleep(300); return __cr.docBlocks()")
wait("ty ready", "__cr.lsp().langs.python === 'ready'", 120000, "msTyReady")
ev("docstrings typeset; ty asked inside a docstring", r"""
await __t.sleep(300);
const blocks = __cr.docBlocks();
__t.ok(blocks.length === 4, 'four docstrings ' + JSON.stringify(blocks));
const line = __cr.lineText(9); const col = line.indexOf('``Box``') + 2; const col2 = line.indexOf('`Box` ') + 1;
const inDoc = await __cr.ask('definition', 'm.py', 9, col);
const inDoc2 = await __cr.ask('definition', 'm.py', 9, col2);
const plain = await __cr.ask('definition', 'm.py', 16, __cr.lineText(16).indexOf('Box'));
const code = await __cr.ask('definition', 'm.py', 28, 7);
const fmt = (a) => ({ state: a.state, reason: a.reason || '', items: a.items.map((l) => l.path + ':' + l.start.line) });
const prose = [...document.querySelectorAll('.cm-doc-block')].map((b) => b.textContent.slice(0, 60));
__t.ok(code.items.some((l) => l.path === 'm.py' && (l.start.line === 8 || l.start.line === 7)), 'positive control: ty answers Box in code ' + JSON.stringify(code));
return { blocks, codeBox: fmt(code), insideDoubleBackticks: fmt(inDoc), insideBackticks: fmt(inDoc2), plainWordInDocstring: fmt(plain), prose };
""", "tyDocstring")
snap("e2e-1d-10-python.png")
ev("typeset Python prose breaks at spaces", r"""
__cr.scrollTo(__cr.state().docLines); await __t.sleep(500);
const last = __cr.docBlocks().at(-1);
const block = document.querySelector('.cm-doc-block[data-line="' + last.first + '"]');
__t.ok(block, 'the last docstring drawn ' + JSON.stringify(last));
const ps = [...block.querySelectorAll('.cm-doc-prose p')];
const br = ps.map((p) => __t.breaks(p)); const bad = br.flatMap((b) => b.bad);
__t.soft(bad.length === 0, 'typeset Python prose breaks at spaces: ' + JSON.stringify(bad.slice(0, 8)));
__t.soft(br.filter((b) => b.rows > 1).length === 3, 'Python paragraph, word and address each wrap: ' + JSON.stringify(br.map((b) => b.rows)));
const prose = block.querySelector('.cm-doc-prose');
__t.soft(prose.scrollWidth <= prose.clientWidth + 1, 'nothing sticks out of the docstring: ' + [prose.scrollWidth, prose.clientWidth]);
return { rows: br.map((b) => b.rows), bad: bad.slice(0, 8), aligned: __t.aligned('Python blocks') };
""", "pythonBreaks")
snap("e2e-1d-11-python-wrap.png")
ev("no check recorded a failure", "const f = JSON.parse(localStorage.getItem('e2eFails') || '[]'); if (f.length) throw new Error(f.length + ' checks failed:\\n' + f.join('\\n')); return 0", "softFails")

Path(__file__).with_name("reading_steps.json").write_text(json.dumps(S, ensure_ascii=False, indent=1) + "\n")
print(len(S), "steps")

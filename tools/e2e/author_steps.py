"""Write tools/e2e/author_steps.json (the steps of tools/e2e/author.sh).

Run after editing: python3 tools/e2e/author_steps.py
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


GIT = 'env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C "$E2E_REPO" -c user.name="Choi Dan" -c user.email=dan@example.com '


def edit(old, new):
    return f"python3 -c \"import sys; p=sys.argv[1]; s=open(p).read(); assert sys.argv[2] in s; open(p,'w').write(s.replace(sys.argv[2], sys.argv[3], 1))\" \"$E2E_REPO/src/lib.rs\" '{old}' '{new}'"


HELPERS = r"""
window.__t = {
  sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  ok: (c, m) => { if (!c) throw new Error(m); },
  // name shown on each line: { 3: '김하나', ... }
  who: () => Object.fromEntries(__cr.overlays().authors.map((a) => [a.line, a.text])),
  whole: (n) => (__cr.overlays().authors.find((a) => a.line === n) || {}).whole,
  starts: async () => (await (await fetch('/api/HistoryStats', { method: 'POST', body: '[]' })).json()).value.starts,
  asks: () => (window.__calls || {}).LastAuthors || 0,
  // every code line's height and the place of its first and last character, in CSS px
  grid: () => {
    const top = document.querySelector('.cm-scroller').getBoundingClientRect().top;
    return [...document.querySelectorAll('.cm-content > .cm-line')].map((l) => {
      const r = l.getBoundingClientRect();
      const w = document.createTreeWalker(l, NodeFilter.SHOW_TEXT, { acceptNode: (n) => (n.parentElement.closest('.cm-inlay') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT) });
      const at = [];
      for (let n = w.nextNode(); n; n = w.nextNode()) { const x = document.createRange(); x.selectNodeContents(n); const b = x.getBoundingClientRect(); at.push(b.left, b.right, b.top - top); }
      return [r.top - top, r.height, ...at].join(' ');
    });
  },
};
"""

wait("ready with the repository from the command line",
     "document.body.dataset.ready === '1' && __cr.state().repo === 'repo' && __cr.state().listing > 0", 20000)
ev("helpers; open src/lib.rs", HELPERS + "await __cr.open('src/lib.rs'); return true")
wait("untrusted, shown", "__cr.lsp().langs.rust === 'untrusted' && __cr.state().docLines > 20")
ev("nothing before trust, and no git for history",
   "await __t.sleep(1500); const o = __cr.overlays(); __t.ok(o.authors.length === 0 && o.authorNote === '', 'authors before trust'); "
   "__t.ok(await __t.starts() === 0 && __t.asks() === 0, 'git before trust'); return { authors: o.authors.length, starts: await __t.starts() }", "untrusted")
ev("the folded band says it too, on one line",
   "const s = document.querySelector('[data-testid=trust-band] .line > span'); __t.ok(s.textContent.includes('git 이력을 읽어 마지막 작성자를 보입니다'), s.textContent); "
   "const r = document.createRange(); r.selectNodeContents(s); const rows = new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size; __t.ok(rows === 1, rows + ' lines'); "
   "const k = document.querySelector('[data-testid=trust-band] .link').getBoundingClientRect(), b = document.querySelector('[data-testid=trust-on]').getBoundingClientRect(); return { rows, bandHeight: s.closest('.band').offsetHeight, spare: Math.round(b.left - k.right) }", "bandLine")
snap("e2e-1e-0-band-folded.png")
ev("the band says what is read",
   "document.querySelector('[data-testid=trust-band] .link').click(); await __t.sleep(100); const t = document.querySelector('[data-testid=trust-band]').textContent; "
   "__t.ok(t.includes('git: 이력(작성자, 커밋)과 커밋된 파일의 옛 내용을 읽어 화면에 보입니다'), t); return true")
snap("e2e-1e-1-band.png")
ev("trust the folder", "document.querySelector('[data-testid=trust-on]').click(); return true")

# git blame is held by the test's git (author.sh) until go exists
wait("counts are drawn although git has not answered",
     "__cr.overlays().uses.some((u) => u.line === 3 && u.text === '사용처 3') && __cr.overlays().types.length > 0", 180000, "msCountsWithoutGit")
ev("no author yet; the grid now",
   "await __t.sleep(300); __t.ok(__t.asks() > 0, 'asked'); __t.ok(__cr.overlays().authors.length === 0, 'too early'); window.__grid = __t.grid(); return { lines: __grid.length, uses: __cr.overlays().uses }", "countsFirst")
snap("e2e-1e-2-counts-only.png")
sh("let git answer", 'touch "$E2E_OUT/go"')
wait("authors drawn", "__cr.overlays().authors.length === 6", 10000, "msAuthorsAfterGit")
ev("who is shown where",
   "const w = __t.who(); const o = __cr.overlays(); "
   "__t.ok(w[3] === '김하나' && w[7] === '김하나' && w[12] === 'Bora Lim' && w[19] === '김하나' && w[24] === '김하나', 'names ' + JSON.stringify(w)); "
   "__t.ok(__t.whole(3) === '사용처 3 · 김하나', 'with a count: ' + __t.whole(3)); __t.ok(__t.whole(24) === '김하나', 'alone: ' + __t.whole(24)); "
   "const tip = o.authors.find((a) => a.line === 12).title; __t.ok(/^[0-9a-f]{8} · 2024-03-\\d\\d · bump by two$/.test(tip), 'tooltip ' + tip); "
   "__t.ok(!JSON.stringify(o.authors).includes('example.com') && !document.body.innerHTML.includes('example.com'), 'mail address'); return o.authors", "authors")
ev("a name that is markup is text",
   "const w = __t.who(); __t.ok(w[26].startsWith('&lt;img src=x') && [...w[26]].length === 24, 'name ' + w[26]); "
   "const probe = document.createElement('span'); probe.innerHTML = w[26]; __t.ok(probe.textContent.startsWith('<img'), 'control: read as HTML it would differ'); "
   "__t.ok(__cr.overlays().authors.find((a) => a.line === 26).title.endsWith('<b>odd</b>'), 'subject'); "
   "__t.ok(window.__pwned === undefined && !document.querySelector('.cm-inlay :not(span)'), 'markup ran'); return w[26]", "markup")
ev("not a pixel moved when the authors came",
   "const g = __t.grid(); const moved = g.map((x, i) => [i + 1, __grid[i], x]).filter((x) => x[1] !== x[2]); __t.ok(g.length === __grid.length && !moved.length, 'moved ' + JSON.stringify(moved.slice(0, 3))); "
   "const u = document.querySelector('.cm-inlay-uses'), a = document.querySelector('.cm-inlay-author'); const s = (e) => { const c = getComputedStyle(e); return [c.fontFamily, c.fontSize, c.color].join('|'); }; __t.ok(s(u) === s(a), 'look'); return { lines: g.length, same: true, look: s(a) }", "grid")
snap("e2e-1e-3-authors.png")

ev("git started so far", "window.__starts = await __t.starts(); return __starts", "startsFirst")
sh("a line is changed on disk", edit("total + helper()", "total + helper() + 1"))
wait("not committed", "__t.who()[19] === '커밋 안 됨' && __t.who()[3] === '김하나'", 8000, "msUncommitted")
ev("the change of content started no git", "__t.ok(await __t.starts() === __starts, 'git ' + (await __t.starts()) + ' vs ' + __starts); return true")
snap("e2e-1e-4-uncommitted.png")
sh("committed outside the app", GIT + "commit -qam 'plus one'")
wait("the name follows the commit", "__t.who()[19] === 'Choi Dan'", 3000, "msAfterCommit")
sh("reset outside the app", GIT + "reset -q --hard HEAD~1")
wait("and the reset", "__t.who()[19] === '김하나'", 3000, "msAfterReset")
sh("a line is only taken out", edit("        self.n += step;\n", ""))
wait("not committed either, and only there",
     "(() => { const w = __t.who(); return w[12] === '커밋 안 됨' && w[3] === '김하나' && w[7] === '김하나' && w[18] === '김하나' && w[23] === '김하나'; })()", 8000, "msLineTakenOut")
snap("e2e-1e-5-line-taken-out.png")
sh("the line is put back", GIT + "checkout -q -- src/lib.rs")
wait("the name is back", "__t.who()[12] === 'Bora Lim' && __t.who()[19] === '김하나'", 8000)

ev("a Python file", "await __cr.open('box.py'); return true")
wait("its names", "(() => { const w = __t.who(); return w[1] === '김하나' && w[2] === '김하나' && w[7] === '김하나'; })()", 30000)
sh("a method's last line is taken out", "python3 -c \"import sys; p=sys.argv[1]; s=open(p).read(); assert sys.argv[2] in s; open(p,'w').write(s.replace(sys.argv[2], '', 1))\" \"$E2E_REPO/box.py\" '        return n\n'")
wait("the method and its class are not committed, the function after them is",
     "(() => { const w = __t.who(); return w[1] === '커밋 안 됨' && w[2] === '커밋 안 됨' && w[6] === '김하나'; })()", 8000, "msPythonEnd")
snap("e2e-1e-6-python-end.png")
sh("the line is put back", GIT + "checkout -q -- box.py")
wait("the names are back", "__t.who()[1] === '김하나' && __t.who()[2] === '김하나'", 8000)
ev("back to the Rust file", "await __cr.open('src/lib.rs'); return true")
wait("its names again", "__cr.overlays().authors.length === 6 && __cr.overlays().uses.length > 0", 8000)

ev("switch off","document.querySelector('[data-testid=toggle-author]').click(); return true")
wait("names gone, counts stay", "__cr.overlays().authors.length === 0 && __cr.overlays().uses.length > 0", 3000)
ev("remembered; no git while off, whatever happens",
   "await __t.sleep(200); const r = await (await fetch('/api/Inlays', { method: 'POST', body: '[]' })).json(); __t.ok(r.value.lastAuthor === false && r.value.useCounts === true, JSON.stringify(r)); "
   "window.__starts = await __t.starts(); window.__asks = __t.asks(); await __cr.open('src/other.rs'); await __t.sleep(600); return r.value", "off")
sh("a commit while off", GIT + "commit -q --allow-empty -m nothing")
ev("back to the file; still nothing",
   "await __t.sleep(1300); await __cr.open('src/lib.rs'); await __t.sleep(500); __t.ok(await __t.starts() === __starts && __t.asks() === __asks, 'git while off'); __t.ok(__cr.overlays().authors.length === 0, 'drawn while off'); return true")
ev("switch on", "document.querySelector('[data-testid=toggle-author]').click(); return true")
wait("names again", "__cr.overlays().authors.length === 6", 5000, "msOn")

ev("take the trust back", "document.querySelector('[data-testid=lang-status]').click(); await __t.sleep(100); document.querySelector('[data-testid=trust-off]').click(); return true")
wait("names gone", "__cr.lsp().trusted === false && __cr.overlays().authors.length === 0", 5000)
sh("a commit in the folder not trusted any more", GIT + "commit -q --allow-empty -m nothing2")
ev("no git after it", "window.__starts = await __t.starts(); await __cr.open('src/other.rs'); await __cr.open('src/lib.rs'); await __t.sleep(1500); __t.ok(await __t.starts() === __starts, 'git after trust was taken back'); __t.ok(__cr.overlays().authors.length === 0, 'drawn'); return { starts: __starts }", "trustOff")
sh("processes of the harness (for the leftover check)", 'ps -axo ppid=,pid=,comm= | awk -v p=$E2E_HPID \'$1==p\' > "$E2E_OUT/servers-running.txt"')

out = Path(__file__).with_name("author_steps.json")
out.write_text(json.dumps(S, ensure_ascii=False, indent=1) + "\n")
print(f"{len(S)} steps -> {out.name}")

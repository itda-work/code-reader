"""Run by tools/e2e/commits.sh <out>: read commits, and what changed since a reading.

By keyboard (brief 3b, tests 13 and 14): one commit to its end, several, back to
the work tree as it was left, a declaration that changed again since it was read
and since the base, a mark taken back, the app killed and started again, the
kept texts deleted. A narrow window has more than 100 commits, commits that do
not follow each other, a shallow clone, a call that moves there and back, and
folders where only the kept texts can be deleted. The last run is at wails://,
through the calls the app itself makes (no __cr there).
"""
import json
import stat
import sys
from concurrent.futures import ThreadPoolExecutor

import commits_fixture as fixture
from changes_lib import CHECK_TEXT, Steps, begin, bad, check, here, out, run

MENU = "shift+cmd+0"
MENU_KEYS = "document.activeElement?.closest('.inbox .menu') && document.querySelectorAll('.commit').length"
AT = "(document.querySelector('.commit.at .subject')?.textContent ?? '').replace('여기서 새로 시작 · ', '')"
ON = "document.activeElement?.closest('[data-testid=change-texts] button')?.textContent"
HELP = "__t.text('change-texts-help')"
LIST = "document.activeElement?.closest('.inbox .list')"
TURN = "[...document.querySelectorAll('[data-testid=change-turn] button')].map((b) => b.getAttribute('aria-pressed')).join()"


def go(s: Steps, name: str):
    s.append({"label": f"the agent's {name} go", "sh": f"python3 '{here}/commits_fixture.py' {name} '{out}/repo'"})


def menu(s: Steps, subject: str, newest=False):
    """Open the menu, and put the keys on the commit whose subject begins so."""
    s.key("the commits", MENU, MENU_KEYS, 1)
    s.append({"sleep": 100})
    s.key("to the newest", "Home", "document.querySelector('.commit.at') === document.querySelector('.commit')", 1)
    if not newest:  # a key is pressed at least once
        s.key(f"to {subject}", "ArrowDown", f"{AT}.startsWith({json.dumps(subject)})", 20)


def only(s: Steps, subject: str, newest=False):
    menu(s, subject, newest)
    s.key("only this commit", "alt+Enter", f"__t.c().range?.[2] === 1 && __t.still() && {LIST}", 1)


def to_work(s: Steps, pane=True):
    """By key, from the change pane or from the list."""
    if pane:
        s.key("esc: to the code", "Escape", "!__t.c().pane", 1)
        s.key("to the list", "cmd+0", LIST, 1)
    s.key("esc: out of the commits", "Escape", "!__t.c().range", 1)
    s.wait("the work tree", f"__t.still() && {LIST}")


def reading():
    repo = out / "repo"
    fixture.first(repo)
    s = begin()
    s.ev("the code, before the inbox was ever open", "await __cr.open('src/pot.rs'); await __t.sleep(600); return true")
    s.key("open the inbox", "cmd+0", "__t.text('change-untrusted')", 1)
    s.ev("trust", "document.querySelector('[data-testid=change-untrusted] button').click(); return true")
    s.wait("all is split", "__t.still()", 20000)
    s.key("to the new file", "F7", "__t.at('fn cup')")
    s.ev("where the reader is", """
// without the word at the end of a file's name, which tells whether it is being looked at again
__t.place = () => { const c = __t.c(); return JSON.stringify([c.items.map((i) => i.replace(/^(file .*) \\w+$/, '$1')), c.cursor, c.base]); };
window.__was = __t.place(); return __was""", "work")

    s.key("the menu opens by its key", MENU, MENU_KEYS, 1)
    s.wait("at the base", f"{AT} === 'Brew longer' && document.querySelector('.commit.at').textContent.includes('지금 기준')")
    s.key("and the key closes it", MENU, f"!document.querySelector('.inbox .menu') && {LIST}", 1)
    s.ev("so does it when the key's letter is another one", """
const press = (code, key) => document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { code, key, metaKey: true, shiftKey: true, bubbles: true, cancelable: true }));
press('Digit0', ')'); await __t.sleep(300); __t.ok(document.querySelector('.inbox .menu'), 'closed');
press('Digit0', ')'); await __t.sleep(100); __t.ok(!document.querySelector('.inbox .menu'), 'open');
__t.ok(document.querySelector('[data-testid=change-base]').title.includes('⇧⌘0'), 'the tooltip'); return true""")
    # the menu (14: the subject is text)
    menu(s, "Raise the limit")
    s.ev("the words of the menu", CHECK_TEXT + """
const t = [...document.querySelectorAll('.commit .subject')].map((x) => x.textContent);
__t.ok(t.length === 7 && t.some((x) => x.includes('<img src=x')), 'subjects ' + t);
const h = __t.text('change-menu-help');
__t.ok(h.includes('여기부터 작업 트리까지') && h.includes('이 커밋이 바꾼 것만') && __t.text('change-only') === '이 커밋만', h);
__t.ok(__t.text('change-texts').includes('읽은 글 사본 0 B · 모든 저장소 0 B'), __t.text('change-texts'));
return [t, h, __t.text('change-texts')]""", "menu")
    s.snap("1-menu.png")

    # one commit, to its end
    s.key("only this commit", "alt+Enter", f"__t.c().range?.[2] === 1 && __t.still() && {LIST}", 1)
    s.ev("it is not the work tree", CHECK_TEXT + """
const t = __t.text('change-range');
__t.ok(/^커밋 [0-9a-f]{7} ▾\\s*작업 트리로\\s*Raise the limit <img/.test(t) && __t.text('change-tab').startsWith('커밋 '), t);
__t.ok(__t.c().counts.unread === 4 && !__t.c().items.some((i) => i.includes('cup') || i.includes('.env')), 'rows');
return [t, __t.c().items]""", "commit")
    s.key("to the hostile file", "ArrowDown", "__t.c().pane?.path === 'docs/evil.md' && __t.c().pane.lines.length")
    s.ev("its text is text", CHECK_TEXT + "const t = document.querySelector('.change .lines').textContent; __t.ok(t.includes('<img src=x') && t.includes('<script>'), t); return t")
    s.snap("2-commit.png")
    s.key("to the function", "ArrowUp", "__t.at('fn fill')")
    s.ev("no turning between readings", "__t.ok(__t.text('change-turn') === null, 'turn'); return __t.c().pane.lines", "commitLines")
    s.key("its code now", "Enter", "!__t.c().pane && __cr.state().path === 'src/pot.rs' && document.activeElement?.closest('.cm-editor')", 1)
    s.wait("it says the file is another by now", "document.querySelector('.app').textContent.includes('지금 파일은 이 커밋과 다릅니다')")
    s.ev("at the function", "const t = __cr.lineText(__cr.lsp().caret.line); __t.ok(t.includes('n > 11') || t.includes('fn fill') || t.includes('Fills'), t); return t", "place")
    s.snap("3-code-now.png")
    s.key("back to the change", "cmd+Enter", f"__t.at('fn fill') && {LIST}", 1)
    s.key("read to the end", "cmd+Enter", "__t.c().allRead", 20)
    s.ev("it says so", "await __t.sleep(100); __t.ok(__t.text('change-all-read') === '이 커밋을 모두 읽었습니다', __t.text('change-all-read')); return __t.c().counts", "commitEnd")
    s.snap("4-commit-read.png")
    to_work(s)
    s.ev("the list and the keys are where they were", "const c = __t.c(); __t.ok(__t.place() === __was, 'was ' + __was); __t.ok(c.pane && __t.text('change-tab').startsWith('변경'), 'tab'); return c.counts", "back")

    s.key("the commits", MENU, MENU_KEYS, 1)
    s.ev("the one that was read says so", """
const t = [...document.querySelectorAll('.commit')].filter((x) => x.textContent.includes('다 읽음')).map((x) => x.querySelector('.subject').textContent);
__t.ok(t.length === 1 && t[0].startsWith('Raise the limit'), t); return t""", "done")
    s.key("menu away", "Escape", LIST, 1)

    # the change that ends in the same text is another one
    only(s, "Lower it again")
    s.ev("not read", "__t.ok(__t.row('unread', 'fn fill') && __t.c().counts.read === 0, 'rows'); return __t.c().items", "lower")
    s.key("the commits", MENU, MENU_KEYS, 1)
    s.wait("at the one that is read", f"{AT} === 'Lower it again' && document.querySelector('.commit.at').textContent.includes('읽는 중')")
    s.snap("4b-menu-in-commit.png")
    # what is chosen has a commit of the other branch in it, and the range would not
    s.key("two more", "shift+ArrowDown", "document.querySelectorAll('.commit.sel').length === 3", 5)
    s.key("read them", "Enter", "__t.text('change-failed')", 1)
    s.ev("refused, with how many", """
const t = [__t.text('change-failed'), __t.text('change-range')];
__t.ok(/ 1개/.test(t[0]) && t[0].includes('이어져 있지 않습니다') && t[1].startsWith('고른 커밋 3개') && !__t.c().allRead && !__t.c().items.length, t); return t""", "interleaved")
    s.snap("4c-interleaved.png")
    # several commits
    menu(s, "Brew longer", newest=True)
    s.key("and down to the first change", "shift+ArrowDown", "document.querySelectorAll('.commit.sel').length === 6", 10)
    s.ev("what the keys do now", "const t = [__t.text('change-only'), __t.text('change-menu-help')]; __t.ok(t[0] === '이 커밋 6개' && t[1].includes('고른 커밋 6개가 바꾼 것만'), t); return t", "several")
    s.snap("5-choosing.png")
    s.key("read them", "Enter", f"__t.c().range?.[2] === 6 && __t.still() && {LIST}", 1)
    s.ev("the same change is read, a longer one is not", """
const t = __t.text('change-range'); __t.ok(/^커밋 6개 [0-9a-f]{7}…[0-9a-f]{7}/.test(t), t);
__t.ok(__cr.lsp().notice === '', 'the words about the commit before are still there');
__t.ok(__t.row('read', 'fn fill') && __t.row('read', 'def strong') && __t.row('unread', 'fn brew') && __t.c().items.some((i) => i.startsWith('unread docs/notes.md')), 'rows');
return [t, __t.c().items]""", "range")
    s.key("to the one that is not read", "F7", "__t.at('fn brew')")
    s.snap("6-range.png")
    s.key("read to the end", "cmd+Enter", "__t.c().allRead", 20)
    only(s, "Merge the side")
    s.ev("a merge says what it is held against", "__t.ok(document.querySelector('.inbox').textContent.includes('병합 커밋이라 첫 부모와 견주었습니다') && __t.rows().length === 1, 'merge'); return __t.c().items", "merge")
    s.snap("7-merge.png")
    s.ev("the button leads back too", "document.querySelector('[data-testid=change-to-work]').click(); return true")
    s.wait("the work tree", f"!__t.c().range && __t.still() && {LIST}")
    s.ev("still as it was", "const c = __t.c(); __t.ok(__t.place() === __was, 'was ' + __was); return true")

    # what changed since it was read
    s.key("read to the end", "cmd+Enter", "__t.c().allRead", 20)
    s.ev("of the work tree it says it the old way", "await __t.sleep(100); __t.ok(__t.text('change-all-read') === '모두 읽었습니다', 'words'); return true")
    go(s, "second")
    s.wait("two are open again", "__t.row('again', 'fn fill') && __t.c().items.some((i) => i.startsWith('again .env')) && __t.still()")
    s.append({"sleep": 900})
    s.ev("the kept text is slow", """
const real = window.fetch;
window.__free = null;
window.fetch = async (url, o) => { if (String(url).endsWith('/ReadText')) await new Promise((r) => (window.__free = r)); return real(url, o); };
window.__unhold = () => { window.fetch = real; window.__free(); }; return true""")
    s.key("to the function", "F7", "__t.at('fn fill') && __t.c().pane.since === 'wait' && !!window.__free")
    s.key("the key does not mark what is not drawn", "cmd+Enter")
    s.key("nor when pressed again", "cmd+Enter")
    s.ev("it is open still, and so is the whole file", """
await __t.sleep(300); __t.ok(__t.row('again', 'fn fill') && __t.at('fn fill') && !__t.c().pane.lines.length, 'marked');
[...document.querySelectorAll('.inbox .row.file')].find((x) => x.dataset.path === 'src/pot.rs').querySelector('.all').click();
await __t.sleep(300); __t.ok(__t.row('again', 'fn fill') && __cr.lsp().notice.includes('아직 여는 중'), 'marked by the file'); __unhold(); return true""")
    s.wait("drawn", "__t.at('fn fill') && __t.c().pane.since === 'ok'")
    s.ev("from the text that was read", CHECK_TEXT + f"""
const p = __t.c().pane, l = p.lines.filter((x) => !x.startsWith('s'));
__t.ok(p.view === 'read' && {TURN} === 'true,false' && l.length === 2 && l[0].includes('n > 11 {{ // <img src=x') && l[1].includes('n > 12'), 'lines');
window.__since = JSON.stringify(p.lines); return p""", "since")
    s.snap("8-since-read.png")
    s.key("its code", "Enter", "!__t.c().pane", 1)
    s.key("there is nothing to turn there", "alt+cmd+0", "__cr.lsp().notice.includes('변경 면이 닫혀 있습니다')", 1)
    s.key("back", "cmd+Enter", "__t.at('fn fill') && __t.c().pane.since === 'ok'", 1)
    s.ev("not turned", "__t.ok(__t.c().pane.view === 'read', 'view'); return true")
    s.key("from the base", "alt+cmd+0", f"__t.c().pane.view === 'base' && {TURN} === 'false,true'", 1)
    s.ev("the committed line is the old one", "const l = __t.c().pane.lines.filter((x) => !x.startsWith('s')); __t.ok(l.length === 2 && l[0].includes('n > 9 {'), 'lines'); return l", "base")
    s.snap("9-since-base.png")
    s.key("and back", "alt+cmd+0", "__t.c().pane.view === 'read'", 1)
    s.key("read", "cmd+Enter", "__t.row('read', 'fn fill')", 1)
    s.key("to it", "ArrowUp", "__t.at('fn fill')")
    s.ev("a read row has nothing to turn", "__t.ok(__t.text('change-turn') === null, 'turn'); return true")
    s.key("the mark back", "cmd+shift+Enter", "__t.row('again', 'fn fill') && __t.c().pane.since === 'ok'", 1)
    s.ev("and the text of the first reading with it", "__t.ok(JSON.stringify(__t.c().pane.lines) === __since, 'was ' + __since); return true")
    s.key("read again", "cmd+Enter", "__t.row('read', 'fn fill')", 1)
    go(s, "third")
    s.wait("open again", "__t.row('again', 'fn fill') && __t.still()")
    s.append({"sleep": 900})
    s.key("to the function", "F7", "__t.at('fn fill') && __t.c().pane.since === 'ok'")
    s.ev("from the second reading now", "const l = __t.c().pane.lines.filter((x) => !x.startsWith('s')); __t.ok(l.length === 2 && l[1].includes('n.min(12)'), 'lines'); window.__since = 0; return __t.c().pane.lines", "third")
    s.key("to the secret file", "F7", "__t.c().pane?.path === '.env' && __t.c().pane.since === 'no'")
    s.ev("no copy, and it says so", "const p = __t.c().pane; __t.ok(p.view === 'base' && p.notes.some((n) => n.includes('사본이 남아 있지 않아')) && document.querySelector('[data-testid=change-turn] button').disabled, 'notes'); return p", "secret")
    s.snap("10-no-copy.png")
    s.ev("the end of this run", "return __t.c()", "end")
    only(s, "Brew longer", newest=True)  # and the app dies while commits are read
    one = run("run1", s, repo, "data")

    data = out / "data/read"
    texts = [p for p in data.glob("*.texts/*")]
    check(texts and all(stat.S_IMODE(p.stat().st_mode) == 0o600 and stat.S_IMODE(p.parent.stat().st_mode) == 0o700 for p in texts), "the modes of the kept texts")
    check(any("n > 11" in p.read_text() or "n > 12" in p.read_text() for p in texts), "control: what was read is kept")
    check(not any(fixture.SECRET in p.read_text(errors="replace") for p in out.glob("data/**/*") if p.is_file()), "the secret file was kept")

    s = begin()
    look = "await __t.sleep(600); document.querySelector('.cm-content').focus(); await __t.sleep(100); return true"
    s.ev("the code", "await __cr.open('src/pot.rs'); " + look)
    s.snap("closed-before.png")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.ev("the work tree, not the commits", "__t.ok(!__t.c().range, 'range'); return __t.c()", "list")
    s.key("to the function", "F7", "__t.at('fn fill') && __t.c().pane.since === 'ok'")
    s.ev("the lines since the reading are there after the restart", "__t.ok(__t.c().pane.view === 'read', 'view'); return __t.c().pane.lines", "since")
    only(s, "Raise the limit")
    s.ev("the commit is read still", "__t.ok(__t.c().allRead && __t.c().counts.read === 4, 'read'); return __t.c().items", "commit")
    to_work(s, pane=False)

    s.key("the commits", MENU, MENU_KEYS, 1)
    s.wait("how much is kept", "document.querySelector('[data-testid=change-texts] button:not(:disabled)')")
    s.ev("said before", "const t = __t.text('change-texts'); __t.ok(/읽은 글 사본 [1-9]/.test(t) && t.includes('읽음 표시는 남습니다'), t); return t", "kept")
    s.key("to the first button", "Tab", f"{ON} === '지우기' && /이 저장소의 사본 [1-9].*지웁니다/.test({HELP})", 1)
    s.snap("11-kept.png")
    s.key("the arrows lead back to the commits", "ArrowDown", "document.activeElement?.matches('.inbox .menu')", 1)
    s.key("to it again", "Tab", f"{ON} === '지우기'", 1)
    s.key("delete", "Enter")
    s.wait("nothing is kept, and that is said", "__t.text('change-texts').includes('읽은 글 사본 0 B') && document.querySelector('.app').textContent.includes('읽은 글 사본을 지웠습니다. 읽음 표시는 그대로입니다.')")
    s.snap("12-deleted.png")
    s.key("menu away", "Escape", f"!document.querySelector('.commit') && {LIST}", 1)
    s.key("to the function", "alt+cmd+ArrowUp", "__t.at('fn fill') && __t.c().pane.since === 'no'")
    s.ev("from the base, and why", "const p = __t.c().pane; __t.ok(p.view === 'base' && p.lines.some((x) => x.startsWith('o') && x.includes('n > 9 {')) && p.notes.some((n) => n.includes('사본이 남아 있지 않아') && n.includes('기준부터의 변경을 모두 보입니다')), 'notes'); return p.notes", "deleted")
    s.key("the key says why too", "alt+cmd+0", "document.querySelector('.app').textContent.split('사본이 남아 있지 않아').length > 2", 1)
    s.snap("13-after-deleting.png")
    s.ev("what was read stays read", "return __t.c().counts", "counts")
    s.key("read it", "cmd+Enter", "__t.row('read', 'fn fill')", 1)
    go(s, "fourth")
    s.wait("open again", "__t.row('again', 'fn fill') && __t.still()")
    s.append({"sleep": 900})
    s.key("a new copy was made", "alt+cmd+ArrowUp", "__t.at('fn fill') && __t.c().pane.since === 'ok'")
    s.key("read to the end", "cmd+Enter", "__t.c().allRead", 20)
    s.wait("it is said", "__cr.lsp().notice === '모두 읽었습니다'")
    s.append({"label": "one more change", "sh": f"printf 'fn late() {{}}\\n' > '{repo}/src/late.rs'"})
    s.wait("not said any more, and long before the notice would go by itself", "__t.row('unread', 'fn late') && __cr.lsp().notice === ''", 4000)
    s.key("read it too", "cmd+Enter", "__t.c().allRead", 20)
    s.key("esc", "Escape", "!__t.c().pane", 1)
    s.key("to the inbox", "cmd+0", LIST, 1)
    s.key("and closed", "cmd+0", "!__t.c().open", 1)
    s.append({"label": "the code as it was", "sh": f"python3 -c \"p='{repo}/src/pot.rs'; s=open(p).read(); open(p,'w').write(s.replace('        n > 0\\n', '        true\\n'))\""})
    s.wait("nothing is said any more", "__cr.lsp().notice === ''", 10000)
    s.ev("the code again", "await __t.sleep(1500); await __cr.open('src/pot.rs'); " + look)
    s.snap("closed-after.png")
    two = run("run2", s, repo, "data")

    if not bad:
        check(two["list"]["base"] == one["end"]["base"], "the base after a restart")
        check(two["list"]["counts"] == one["end"]["counts"], f"the marks after a restart: {two['list']['counts']} was {one['end']['counts']}")
        check(two["since"] == one["third"], "the lines since the reading after a restart")
        check(two["counts"] == two["list"]["counts"], "the marks after the copies were deleted")
        check((out / "closed-before.png").read_bytes() == (out / "closed-after.png").read_bytes(), "the closed screen is not as it was (closed-before.png, closed-after.png)")
    return {"run1": one, "run2": two}


def refused():
    """More than 100 commits, some side by side; then the end of a shallow clone."""
    repo, cut = out / "long", out / "shallow"
    fixture.long(repo)
    fixture.shallow(cut, repo)
    trust = "const r = await __t.api('SetTrust', true); return r.error ?? null"
    s = begin()
    s.ev("trust", trust)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    menu(s, "On the right")
    s.key("and the one beside it", "shift+ArrowDown", "document.querySelectorAll('.commit.sel').length === 2", 1)
    s.key("read them", "Enter", "__t.text('change-failed')", 1)
    s.ev("refused, with the reason", "const t = __t.text('change-failed'); __t.ok(t.includes('이어져 있지 않습니다') && !__t.c().items.length && __t.text('change-counts') === null, t); return t", "apart")
    s.snap("14-apart.png")
    s.key("esc: back", "Escape", "!__t.c().range && __t.still()", 1)
    s.key("the commits", MENU)
    s.wait("a hundred", f"{MENU_KEYS} === 100 && __t.text('change-more') === '더 보기'")
    s.key("past the last of them", "ArrowDown", "document.querySelectorAll('.commit').length === 104", 110)
    s.ev("no more to ask for", "__t.ok(__t.text('change-more') === null && document.querySelector('.commit.at'), 'more'); return document.querySelector('.commit.at .subject').textContent", "more")
    s.snap("15-more.png")
    s.key("to the first of all", "ArrowDown", "document.querySelector('.commit.at .subject').textContent === 'step 000'")
    s.key("only it", "alt+Enter", "__t.c().range && __t.still()", 1)
    s.ev("all of it is new", "__t.ok(__t.rows().length === 1 && __t.row('unread', 'fn count'), 'rows'); return __t.c().items", "root")
    one = run("long", s, repo, "data-long", size="1000x600")
    s = begin()
    s.ev("trust", trust)
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    s.key("the commits", MENU, MENU_KEYS, 1)
    s.key("to the end of them", "ArrowDown", "document.querySelector('.commit.at') === [...document.querySelectorAll('.commit')].at(-1)", 10)
    s.key("only it", "alt+Enter", "__t.text('change-failed')", 1)
    s.ev("it does not call all of it new", "const t = __t.text('change-failed'); __t.ok(t.includes('얕은 복제') && !__t.c().items.length && !__t.c().allRead, t); return t", "cut")
    s.snap("16-shallow.png")
    return {"long": one, "shallow": run("shallow", s, cut, "data-shallow", size="1000x600")}


def moved():
    """A call that moves above what it calls, and back."""
    repo = out / "moves"
    fixture.moves(repo)
    s = begin()
    s.ev("trust", "const r = await __t.api('SetTrust', true); return r.error ?? null")
    s.key("open the inbox", "cmd+0", "__t.still()", 1)
    only(s, "Call it first")
    s.key("read to the end", "cmd+Enter", "__t.c().allRead", 10)
    s.ev("a row that only moved", "__t.ok(__t.rows().length === 1 && __t.c().counts.read === 1, 'rows'); return __t.rows()", "there")
    only(s, "Call it last again", newest=True)
    s.ev("the way back is not read", "__t.ok(__t.rows().length === 1 && __t.c().counts.unread === 1 && !__t.c().allRead, 'rows'); return __t.rows()", "back")
    s.snap("18-moved-back.png")
    only(s, "Call it first")
    s.ev("control: the first is", "__t.ok(__t.c().allRead, 'rows'); return __t.rows()", "again")
    return run("moves", s, repo, "data-moves", size="1000x600")


def elsewhere():
    """The kept texts, from folders that show no changes. The data folder is that of reading()."""
    repo, plain = out / "untrusted", out / "plain"
    fixture.moves(repo)
    plain.mkdir()
    (plain / "a.txt").write_text("made up\n")
    (plain / ".git").write_text("gitdir: nowhere\n")  # else the folder is part of the repository around it
    texts = lambda: len(list((out / "data/read").glob("*.texts/*")))
    check(texts() > 0, "control: something is kept")
    kept = "document.querySelector('[data-testid=change-texts] button:not(:disabled)') && /모든 저장소 [1-9]/.test(__t.text('change-texts'))"
    menu_open = "document.activeElement?.closest('.inbox .menu')"

    s = begin()
    s.key("the menu, by its key alone", MENU, f"__t.text('change-untrusted') && {menu_open} && {kept}", 1)
    s.ev("no commits, and why", "const t = __t.text('change-no-commits'); __t.ok(t.includes('신뢰하면') && !document.querySelector('.commit'), t); return t", "why")
    s.key("to the button", "Tab", f"{ON} === '모두 지우기' && /모든 저장소의 사본 [1-9].*묻습니다/.test({HELP})", 1)
    s.key("one press only asks", "Enter", f"{ON} === '정말 모두 지우기' && /되돌릴 수 없습니다/.test({HELP})", 1)
    s.snap("19-untrusted-sure.png")
    s.key("esc: not", "Escape", f"{ON} === '모두 지우기'", 1)
    s.ev("all is there", f"await __t.sleep(200); __t.ok({kept}, 'deleted'); return __t.text('change-texts')", "kept")
    s.key("asked again", "Enter", f"{ON} === '정말 모두 지우기'", 1)
    s.key("leaving the button forgets it", "Tab", f"{menu_open} && __t.text('change-texts').includes('정말') === false", 1)
    one = run("untrusted", s, repo, "data", size="1000x600")
    check(texts() > 0, "deleted without being asked twice")

    s = begin()
    # the screen hears of the trust while the menu is open and the first look is still out:
    # it closed the menu then, now and again
    s.ev("the answers are slow", """
const real = window.fetch, gate = {};
window.__held = {};
for (const m of ['Trust', 'Changes']) gate[m] = new Promise((r) => (window['__free' + m] = r));
window.fetch = async (url, o) => { const m = String(url).split('/').pop(), r = await real(url, o); if (gate[m]) { __held[m] = true; await gate[m]; } return r; };
window.__unhold = () => { window.fetch = real; }; return true""")
    s.ev("trust", "const r = await __t.api('SetTrust', true); return r.error ?? null")
    s.wait("the screen asks about it", "__held.Trust")
    s.key("the menu, by its key alone", MENU, f"__held.Changes && __t.c().scanning && {menu_open}", 1)
    s.ev("trusted: it stays", f"__freeTrust(); await __t.sleep(200); __t.ok({menu_open} && __cr.lsp().trusted, 'the menu went'); __freeChanges(); __unhold(); return true")
    s.wait("and when the look is over", f"['none', 'failed'].includes(__t.c().state) && {menu_open} && {kept}")
    s.snap("20-no-repository.png")
    s.key("away", "Escape", LIST, 1)
    s.ev("the scan fails", """
const real = window.fetch;
window.fetch = async (url, o) => (/\\/(Changes|RecentCommits)$/.test(String(url)) ? new Response('{"error":"made up"}') : real(url, o)); return true""")
    s.key("closed", "cmd+0", "!__t.c().open", 1)
    s.key("and the menu again", MENU, f"__t.c().error === 'made up' && {menu_open} && {kept}", 1)
    s.snap("21-scan-failed.png")
    s.key("to the button", "Tab", f"{ON} === '모두 지우기'", 1)
    s.key("asked", "Enter", f"{ON} === '정말 모두 지우기'", 1)
    s.key("delete all", "Enter", "__t.text('change-texts').includes('모든 저장소 0 B') && __cr.lsp().notice.includes('모든 저장소의 읽은 글 사본을 지웠습니다')", 1)
    s.snap("22-all-deleted.png")
    two = run("plain", s, plain, "data", size="1000x600")
    check(texts() == 0, "texts are left")
    return {"untrusted": one, "plain": two}


def bound():
    """The new calls as the app makes them."""
    repo = out / "bound"
    fixture.first(repo)
    states = "[...document.querySelectorAll('.inbox .row[data-key]')].map((x) => x.dataset.state).join()"
    lines = "document.querySelector('.change .lines')?.textContent"
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1' && !!window.go?.main?.App?.CommitChanges && !window.__cr && !!document.querySelector('.side')", 20000)
    s.append({"sleep": 500})
    s.key("open the inbox", "cmd+0", "document.querySelector('[data-testid=change-untrusted] button')", 1)
    s.ev("trust", "document.querySelector('[data-testid=change-untrusted] button').click(); return true")
    s.wait("the rows", f"{states} === 'unread,unread,unread,unread'")
    s.key("the commits", MENU, MENU_KEYS, 1)
    s.append({"sleep": 200})
    s.key("one down", "ArrowDown", "document.querySelector('.commit.at .subject').textContent === 'Merge the side'", 1)
    s.key("only it", "alt+Enter", f"document.querySelector('[data-testid=change-range]') && {states} === 'unread'", 1)
    s.key("its change", "cmd+Enter", f"{lines}?.includes('line twenty')", 1)
    s.key("read", "cmd+Enter", "document.querySelector('[data-testid=change-all-read]')?.textContent === '이 커밋을 모두 읽었습니다'", 1)
    s.key("back", "Escape", "!document.querySelector('[data-testid=change-range]')", 3)
    s.wait("the rows", f"{states} === 'unread,unread,unread,unread'")
    s.key("read all", "cmd+Enter", "document.querySelector('[data-testid=change-all-read]')", 10)
    s.append({"label": "the second go", "sh": f"python3 '{here}/commits_fixture.py' second '{repo}'"})
    s.wait("two are open again", f"{states}.split(',').filter((x) => x === 'again').length === 2")
    s.append({"sleep": 900})
    s.key("the function", "F7", f"{TURN} === 'true,false' && {lines}?.includes('n > 11')")
    s.key("from the base", "alt+cmd+0", f"{TURN} === 'false,true' && {lines}?.includes('n > 9 ')", 1)
    s.key("the commits", MENU, MENU_KEYS, 1)
    s.wait("how much is kept", "document.querySelector('[data-testid=change-texts] button:not(:disabled)')")
    s.key("to the button for all", "Tab", f"{ON} === '모두 지우기'", 5)
    s.key("asked", "Enter", f"{ON} === '정말 모두 지우기'", 1)
    s.key("delete all", "Enter")
    s.wait("nothing is kept", "document.querySelector('[data-testid=change-texts]').textContent.includes('모든 저장소 0 B')")
    s.key("menu away", "Escape", "!document.querySelector('.commit')", 1)
    s.wait("no lines since the reading", "document.querySelector('.change').textContent.includes('사본이 남아 있지 않아')")
    s.snap("17-bound.png")
    return run("bound", s, repo, "data-bound", wails=True)


with ThreadPoolExecutor() as pool:
    a, b, c, d = pool.submit(reading), pool.submit(refused), pool.submit(bound), pool.submit(moved)
    saved = {**a.result(), **b.result(), "bound": c.result(), "moves": d.result()}
saved |= elsewhere()
print(json.dumps(saved, ensure_ascii=False, indent=1))
sys.exit(1 if bad else 0)

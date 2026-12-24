"""Run by tools/e2e/shell.sh <out> [names…]: the shell of the screen (1 f).

Keys are pressed as the keyboard presses them. The language server's answers are
made up in the page (`fake`): what is tested is where they lead, not the server.
Each run has a data folder of its own, so they go side by side.
"""
import hashlib
import json
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import shell_fixture as fixture
from changes_lib import SCREEN, Steps, bad, check, out, run

only = sys.argv[2:]


def begin(ready="__cr.state().listing > 0") -> Steps:
    s = Steps()
    s.wait("ready", f"document.body.dataset.ready === '1' && {ready}", 20000)
    s.ev("helpers", SCREEN)
    return s


def name(s: Steps, path: str):
    """⌘P, the name, ⏎."""
    s.key("quick open", "cmd+p", "__cr.shell().quick === 'open'", 1)
    s.ev(f"type {path}", f"__s.type({json.dumps(path)}); return true")
    s.key("open it", "Enter", f"__cr.state().path === {json.dumps(path)}", 1)


def tabs():
    s = begin()
    s.ev("open the folders", "for (const d of ['src', 'many']) { __s.press(__s.row(d)); await __s.sleep(50); } return true")
    s.ev("a press in the tree passes", """
      __s.press(__s.row('src/pot.rs')); await __s.until(() => __cr.state().path === 'src/pot.rs', 'pot');
      __s.is([__s.tabs(), __cr.shell().strip], ['~src/pot.rs', false], 'one tab, no strip');
      __s.press(__s.row('src/cup.rs')); await __s.until(() => __cr.state().path === 'src/cup.rs', 'cup');
      __s.is([__s.tabs(), __cr.shell().strip], ['~src/cup.rs', false], 'the next one takes its place'); return true""")
    s.ev("two presses keep it", """
      const r = __s.row('src/cup.rs'); __s.press(r); __s.press(r); r.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
      await __s.until(() => __s.tabs() === 'src/cup.rs', 'kept tab'); return true""")
    s.ev("another in passing: the strip is there", """
      __s.press(__s.row('src/pot.rs')); await __s.until(() => __s.tabs() === 'src/cup.rs ~src/pot.rs', 'two tabs');
      __s.ok(getComputedStyle(document.querySelector('[data-testid=tabs] .passing .name')).fontStyle === 'italic', 'not in italics');
      __s.ok(document.querySelector('.code').getBoundingClientRect().top - document.querySelector('.main').getBoundingClientRect().top === 28, 'the code is not under the strip'); return true""")
    s.snap("01-two-tabs.png")
    # ten definitions in a row, from a file picked in the tree
    s.ev("follow ten definitions", """
      __s.fake.Definition = (path) => { const n = path.startsWith('many/') ? Number(path.slice(6, 8)) + 1 : 1; return __s.answer(__s.at(`many/f${String(n).padStart(2, '0')}.rs`, 40)); };
      return true""")
    for i in range(1, 11):
        s.key(f"definition {i}", "cmd+b", f"__cr.state().path === 'many/f{i:02}.rs'", 1)
    s.ev("the file it began in stays, and one passes", "__s.is(__s.tabs(), 'src/cup.rs src/pot.rs ~many/f10.rs', 'after ten'); return true")
    s.key("back", "cmd+[", "__cr.state().path === 'many/f09.rs'", 1)
    s.ev("back does not add tabs", "__s.is(__s.tabs(), 'src/cup.rs src/pot.rs ~many/f09.rs', 'after back'); return true")
    # from tab to tab, and each where it was left
    s.key("the next tab, around the end", "shift+cmd+]", "__cr.state().path === 'src/cup.rs'", 1)
    s.ev("read on, fold and select", "await __s.sleep(300); __cr.scrollTo(121); await __s.sleep(100); __cr.fold(128); await __s.sleep(200); return __cr.place('fill_021')")
    s.ev("where it is", "return [__cr.state().line, __cr.folded(), __cr.lsp().caret]", "left")
    s.key("the tab before", "shift+cmd+[", "__cr.state().path === 'many/f09.rs'", 1)
    s.key("ctrl+tab", "ctrl+Tab", "__cr.state().path === 'src/cup.rs'", 1)
    s.ev("it is where it was left", "await __s.sleep(300); return [__cr.state().line, __cr.folded(), __cr.lsp().caret]", "found")
    s.key("ctrl+shift+tab", "ctrl+shift+Tab", "__cr.state().path === 'many/f09.rs'", 1)
    s.ev("a press on a tab", """
      __s.press(document.querySelector('[data-testid=tabs] [data-path="src/pot.rs"]')); await __s.until(() => __cr.state().path === 'src/pot.rs', 'pot');
      document.querySelector('[data-testid=tabs] [data-path="many/f09.rs"]').dispatchEvent(new MouseEvent('dblclick', { bubbles: true })); await __s.until(() => !__s.tabs().includes('~'), 'all kept'); return true""")
    # closing: the one seen before it comes, and nothing more happens when none is left
    s.key("close", "cmd+w", "__cr.state().path === 'many/f09.rs' && __s.tabs() === 'src/cup.rs many/f09.rs'", 1)
    s.key("close", "cmd+w", "__cr.state().path === 'src/cup.rs' && __s.tabs() === 'src/cup.rs'", 1)
    s.key("close the last one", "cmd+w", "__cr.state().path === null && __s.tabs() === ''", 1)
    s.ev("no file", "__s.ok(document.querySelector('.panel h2').textContent === '파일을 고르세요', 'no note'); await __s.sleep(200); return true")
    s.snap("02-no-tabs.png")
    s.key("close with nothing to close", "cmd+w")
    s.ev("nothing happened", "__s.ok(__key.code === 'KeyW' && __key.taken && __cr.state().repo, 'the key went on', __key); return true")
    s.key("back to the last file", "cmd+[", "__cr.state().path === 'src/cup.rs'", 1)
    s.ev("where it was", "await __s.sleep(200); return __cr.state().line", "again")
    # no more than twelve
    s.ev("close all", "return true")
    for i in range(1, 14):
        name(s, f"many/f{i:02}.rs")
    s.ev("twelve", "const t = __cr.shell().tabs; __s.ok(t.length === 12 && !t.some((x) => x.endsWith('src/cup.rs') || x.endsWith('f01.rs')), 'the ones seen longest ago stay', t); return t.length")
    s.snap("03-twelve-tabs.png")
    name(s, "one/mod.rs")
    name(s, "two/mod.rs")
    s.ev("files of one name are told apart", """
      __s.is([...document.querySelectorAll('[data-testid=tabs] .beside')].map((e) => e.textContent), ['one', 'two'], 'beside');
      const e = document.querySelector('[data-testid=tabs] .on').getBoundingClientRect(), m = document.querySelector('[data-testid=tabs]').getBoundingClientRect();
      __s.ok(e.left >= m.left - 1 && e.right <= m.right + 1, 'the tab in front is out of sight'); return true""")
    # a file that goes
    s.append({"label": "two/mod.rs goes", "sh": f"python3 -c \"import os; os.rename('{out}/tabs/two/mod.rs', '{out}/tabs/two/gone.rs')\""})
    s.wait("struck through", "__cr.shell().gone.join() === 'two/mod.rs' && document.querySelector('[data-testid=tabs] .gone')?.dataset.path === 'two/mod.rs' && document.querySelector('.panel h2')?.textContent === '디스크에 없는 파일'")
    s.snap("04-gone.png")
    s.append({"label": "it comes back", "sh": f"python3 -c \"import os; os.rename('{out}/tabs/two/gone.rs', '{out}/tabs/two/mod.rs')\""})
    s.wait("not struck through", "__cr.shell().gone.length === 0 && __cr.state().kind === 'text'")
    got = run("tabs", s, folder("tabs"), "data-tabs")
    check(got.get("left") == got.get("found") and got.get("left", [0])[0] == 121 and got["left"][1] == [128], f"a tab is not where it was left: {got}")
    check(got.get("again") == 121, f"the closed file is not where it was left: {got.get('again')}")
    return got


def side():
    s = begin()
    s.ev("a file", "await __cr.open('src/pot.rs', 'name'); await __s.sleep(300); __cr.scrollTo(61); await __s.sleep(200); __cr.place('boil_011'); document.querySelector('.code .cm-content').focus(); return true")
    s.key("put it aside", "cmd+\\", "__cr.shell().side?.path === 'src/pot.rs'", 1)
    s.ev("at its place; the keys stay", """
      await __s.sleep(200); __s.is([__cr.shell().side.line, __cr.state().line, __s.focus()], [61, 61, 'code'], 'place');
      __s.ok(__cr.shell().sideWidth >= 320 && __cr.shell().mainWidth - __cr.shell().sideWidth >= 400, 'widths');
      __s.ok(!__cr.shell().minimap && !document.querySelector('.side-view .cm-minimap'), 'a minimap in the narrow main pane, or at the side'); return __cr.shell().sideWidth""", "width")
    s.ev("definitions", "__s.fake.Definition = () => __s.answer(__s.at('src/cup.rs', 200, 7)); __s.fake.References = () => __s.answer(__s.at('src/pot.rs', 14, 4), __s.at('src/lid.py', 9, 4)); return true")
    s.ev("⌥⌘ and a press: at the side", """
      __s.click('main', 'boil_012', { metaKey: true, altKey: true }); await __s.until(() => __cr.shell().side.path === 'src/cup.rs', 'cup at the side');
      await __s.sleep(200); __s.is([__cr.state().path, __s.tabs(), __s.focus()], ['src/pot.rs', 'src/pot.rs', 'side'], 'side'); const v = __cr.shell().chat.visible; __s.ok(v.from <= 200 && v.to >= 200, 'the definition is not in sight', v); return true""")
    s.snap("10-side.png")
    s.key("its own back", "cmd+[", "__cr.shell().side.path === 'src/pot.rs' && __cr.state().path === 'src/pot.rs'", 1)
    s.ev("where it was", "await __s.sleep(150); __s.is(__cr.shell().side.line, 61, 'line'); return true")
    s.key("its own forward", "cmd+]", "__cr.shell().side.path === 'src/cup.rs'", 1)
    s.ev("⌘ and a press at the side: in the main pane", """
      await __s.sleep(200); __s.fake.Definition = () => __s.answer(__s.at('src/lid.py', 81, 4)); __cr.side.place('fill_033'); __s.click('side', 'fill_034', { metaKey: true });
      await __s.until(() => __cr.state().path === 'src/lid.py', 'lid in the main pane'); __s.is([__cr.shell().side.path, __s.tabs(), __s.focus()], ['src/cup.rs', 'src/pot.rs ~src/lid.py', 'code'], 'main'); return true""")
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side'", 1)
    s.key("to the main pane", "alt+cmd+ArrowLeft", "__s.focus() === 'code'", 1)
    s.key("the definition at the side, by key", "ctrl+alt+b", "__cr.shell().side.path === 'src/lid.py' && __s.focus() === 'side'", 1)
    s.key("find is of the pane with the keys", "cmd+f", "document.activeElement?.closest('.side-view .cm-search') && !document.querySelector('.code .cm-search')", 1)
    s.key("close it", "Escape", "!document.querySelector('.cm-search')", 1)
    s.key("a line of the side's file", "cmd+l", "__cr.shell().quick === 'goto'", 1)
    s.ev("type it", "__s.type(':120:5'); return true")
    s.key("go", "Enter", "__cr.shell().side.line >= 104 && __cr.shell().side.line <= 114 && __s.focus() === 'side'", 1)
    # the list of uses asked for at the side opens in the main pane
    s.key("uses, from the side", "alt+F7", "__cr.lsp().panel?.n === 2", 1)
    s.ev("the file it was asked of", "return __s.calls('References').at(-1)", "asked")
    s.ev("the list is under both panes", "const b = document.querySelector('.bottom').getBoundingClientRect(), m = document.querySelector('.main').getBoundingClientRect(), v = document.querySelector('.side-view').getBoundingClientRect(); __s.ok(b.width === m.width && Math.abs(v.bottom - b.top) <= 1, 'places', [b, v]); return true")
    s.snap("11-side-and-list.png")
    s.key("open one", "Enter", "__cr.state().path === 'src/pot.rs'", 1)
    s.key("close the list", "Escape", "!__cr.lsp().panel", 1)
    # peek opens in the pressed pane
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side'", 1)
    s.key("peek there", "alt+ ", "document.querySelector('.side-view .cm-peek') && !document.querySelector('.code .cm-peek')", 1)
    s.key("esc", "Escape", "!document.querySelector('.cm-peek') && __s.focus() === 'side'", 1)
    # the disk
    s.append({"label": "the side's file changes", "sh": f"python3 -c \"p='{out}/side/src/lid.py'; t=open(p).read(); open(p,'w').write('# new first line\\n'+t)\""})
    s.wait("read again", "__cr.side.lineText(1) === '# new first line'")
    s.ev("the main pane's file is another one, and both are watched", "__s.ok(__cr.lineText(1) !== '# new first line', 'main'); return true")
    s.append({"label": "the main one's file changes", "sh": f"python3 -c \"p='{out}/side/src/pot.rs'; t=open(p).read(); open(p,'w').write('// new first line\\n'+t)\""})
    s.wait("read again", "__cr.lineText(1) === '// new first line'")
    # the conversation is about the pane with the keys
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side'", 1)
    s.ev("a place in it", "__cr.side.scrollTo(41); __cr.side.place('cover_011'); await __s.sleep(200); return true")
    s.key("ask about it: the window is too narrow for three", "alt+Enter", "__cr.chat().open && __cr.shell().side && !__cr.shell().side.shown", 1)
    s.ev("said, and kept", "__s.ok(__s.notice().includes('창이 좁아 옆 면을 감췄습니다'), __s.notice()); __s.is([__cr.shell().chat.path, __cr.shell().sideWidth], ['src/pot.rs', 0], 'what is not in sight does not go along'); return true")
    s.snap("12-narrow.png")
    s.ev("without the tree there is room", "__cr.setSidebar(false); await __s.until(() => __cr.shell().side.shown, 'side'); await __s.sleep(200); __s.is([__cr.shell().side.path, __s.notice()], ['src/lid.py', ''], 'what it held, and nothing said of a narrow window'); return true")
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side' && __cr.shell().chat.path === 'src/lid.py' && __cr.shell().chat.visible?.from > 30", 1)
    s.snap("13-side-and-chat.png")
    s.key("the conversation away", "ctrl+alt+c", "!__cr.chat().open", 1)
    s.key("the side away, by ⌘W from in it", "alt+cmd+ArrowRight", "__s.focus() === 'side'", 1)
    s.key("⌘W", "cmd+w", "!__cr.shell().side && __s.tabs().includes('src/pot.rs') && __s.focus() === 'code'", 1)
    s.ev("not watched any more", "__s.is(__s.calls('WatchSide').at(-1).slice(1), ['', ''], 'watch'); return true")
    s.key("and again", "cmd+\\", "__cr.shell().side", 1)
    s.key("⌘\\ puts it away", "cmd+\\", "!__cr.shell().side", 1)
    got = run("side", s, folder("side"), "data-side")
    check((got.get("asked") or [""])[1:2] == ["src/lid.py"], f"the uses were asked of {got.get('asked')}")
    return got


def lines():
    s = begin()
    s.key("a line, with no file", "cmd+l", "__cr.shell().quick === 'goto'", 1)
    s.ev("said", "__s.ok(document.querySelector('.box .empty').textContent.includes('글 파일을 먼저 여세요'), document.querySelector('.box .empty').textContent); return document.querySelector('.box .foot').textContent.replace(/\\s+/g, ' ')", "foot")
    s.ev("a file and a line", "__s.type('core.go:120:5'); return true")
    s.key("go", "Enter", "__cr.state().path === 'core.go' && __cr.lsp().caret.line === 120", 1)
    s.ev("the line is in sight", "await __s.sleep(200); const v = __cr.shell().chat.visible; __s.ok(v.from <= 120 && v.to >= 120, v); return v")
    s.ev("columns count from 1", "__s.is(__cr.lsp().caret, { line: 120, col: 4 }, 'caret'); __s.is([__s.tabs(), __s.focus()], ['core.go', 'code'], 'tab'); return true")
    # the caret stands after the colon, so digits go there
    s.key("a line", "cmd+l", "document.activeElement?.value === ':' && document.activeElement.selectionStart === 1", 1)
    for d in "50":
        s.key(f"type {d}", d)
    s.wait("said before", "document.querySelector('[data-testid=quick-line]')?.textContent.includes('50줄')")
    s.snap("20-line.png")
    s.key("go", "Enter", "__cr.lsp().caret.line === 50", 1)
    s.key("back", "cmd+[", "__cr.lsp().caret.line === 120 && __cr.lsp().caret.col === 4", 1)
    s.key("the other key", "alt+cmd+g", "__cr.shell().quick === 'goto'", 1)
    s.ev("past the end", "__s.type(':9999'); await __s.sleep(50); __s.ok(document.querySelector('[data-testid=quick-line]').textContent.includes('695줄까지'), 'not said before'); return true")
    s.key("go", "Enter", "__cr.lsp().caret.line === 695 && __s.notice().includes('695줄까지 있습니다')", 1)
    s.ev("CodeMirror's own does not come", "__s.ok(!document.querySelector('.cm-dialog, .cm-gotoLine, .cm-panel'), 'a panel'); return true")
    # recent files: two of them, back and forth
    name(s, "src/pot.rs")
    s.ev("read on", "await __s.sleep(300); __cr.scrollTo(181); await __s.sleep(200); return true")
    name(s, "src/cup.rs")
    s.key("recent files", "cmd+e", "__cr.shell().quick === 'recent'", 1)
    s.ev("the file before is chosen", "__s.is([...document.querySelectorAll('.box .item')].map((e) => e.textContent.trim() + (e.classList.contains('sel') ? '*' : '')), ['src/cup.rs', 'src/pot.rs*', 'core.go'], 'rows'); return true")
    s.snap("21-recent.png")
    s.key("to it", "Enter", "__cr.state().path === 'src/pot.rs' && __cr.state().line === 181", 1)
    s.key("recent files", "cmd+e", "__cr.shell().quick === 'recent'", 1)
    s.key("and back", "Enter", "__cr.state().path === 'src/cup.rs'", 1)
    s.key("recent files", "cmd+e", "__cr.shell().quick === 'recent'", 1)
    s.key("⌘W closes the list, not a tab", "cmd+w", "!__cr.shell().quick && __cr.state().path === 'src/cup.rs' && __cr.shell().tabs.length === 3", 1)
    return run("lines", s, folder("lines"), "data-lines")


def places_file(data: str, repo: Path) -> Path:
    return out / data / "places" / (hashlib.sha256(str(repo).encode()).hexdigest() + ".json")


def places():
    repo, data = folder("places"), "data-places"
    s = begin()
    name(s, "src/cup.rs")
    s.ev("where", "await __s.sleep(300); __cr.scrollTo(121); await __s.sleep(100); __cr.fold(128); await __s.sleep(200); __cr.place('fill_021'); return true")
    name(s, "src/pot.rs")
    s.ev("a passing one, one aside", "await __s.sleep(300); __cr.scrollTo(61); await __s.sleep(200); await __cr.beside('src/lid.py', 81); await __cr.open('web/app.ts', 'browse'); __s.press(document.querySelector('[data-testid=tabs] [data-path=\"src/pot.rs\"]')); await __s.until(() => __cr.state().path === 'src/pot.rs', 'pot'); return true")
    s.wait("written down a second later", "__s.calls('SetPlaces').length > 0 && __s.calls('SetPlaces').at(-1)[2].active === 'src/pot.rs'")
    s.ev("not again when nothing changed", "const n = __s.calls('SetPlaces').length; await __s.sleep(1500); __cr.scrollTo(62); __cr.scrollTo(61); await __s.sleep(1500); __s.ok(__s.calls('SetPlaces').length <= n + 1, 'written ' + (__s.calls('SetPlaces').length - n)); return __s.calls('SetPlaces').at(-1)[2]", "kept")
    s.ev("the folder is opened again; one leaves the window before its places came", f"""
      __s.fake.Places = async () => {{ await __s.sleep(1600); }}; __s.log.length = 0; const opened = __cr.openRepo('{repo}');
      await __s.until(() => __s.calls('Places').length, 'question'); await __s.sleep(300); window.dispatchEvent(new Event('blur')); await opened; // leaving the window writes them down
      await __s.until(() => __cr.state().path === 'src/pot.rs' && __cr.shell().side, 'all of it'); await __s.sleep(1200);
      const put = __s.calls('SetPlaces').map((c) => c[2]); __s.ok(put.length && put.every((p) => p.tabs.length === 3 && p.active === 'src/pot.rs'), 'written over', put); return put.length""", "put")
    s.ev("the page is read again", "setTimeout(() => location.reload(), 50); return true")
    s.append({"sleep": 600})
    s.wait("ready", "document.body.dataset.ready === '1' && __cr.state().listing > 0", 20000)
    s.ev("all is there", "await new Promise((r) => setTimeout(r, 300)); const x = __cr.shell(); return { tabs: x.tabs, path: __cr.state().path, line: __cr.state().line, side: [x.side?.path, x.side?.line], recent: x.recent }", "reloaded")
    s.snap("30-reloaded.png")
    one = run("places", s, repo, data)
    want = ["src/cup.rs", "src/pot.rs", "~web/app.ts"]
    r = one.get("reloaded") or {}
    check((r.get("tabs"), r.get("path"), r.get("line"), r.get("side")) == (want, "src/pot.rs", 61, ["src/lid.py", 81]), f"after reading the page again: {r}")
    f = places_file(data, repo)
    check(f.exists(), "no file of places")
    text = f.read_text()
    kept = json.loads(text)
    check(oct(f.stat().st_mode & 0o777) == "0o600", "others can read the places")

    # the app is started without a folder: the last one is opened, and one file went meanwhile
    (repo / "src/pot.rs").rename(repo / "src/kettle.rs")
    s = begin()
    s.ev("opened by itself", "await __s.sleep(300); const x = __cr.shell(); return { repo: __cr.state().repo, tabs: x.tabs, path: __cr.state().path, line: __cr.state().line, folded: __cr.folded(), caret: __cr.lsp().caret, side: x.side?.path, recent: x.recent }", "again")
    s.snap("31-reopened.png")
    # changed since: only the line is taken up
    two = run("places-again", s, None, data)
    r = two.get("again") or {}
    check(r.get("repo") == "places" and r.get("tabs") == ["src/cup.rs", "~web/app.ts"], f"the folder was not taken up: {r}")
    check(r.get("path") in ("src/cup.rs", "web/app.ts"), f"no file in place of the one that went: {r}")
    check(not any("pot.rs" in x for x in r.get("recent", ["pot.rs"])), f"the file that went is still known: {r}")
    (repo / "src/kettle.rs").rename(repo / "src/pot.rs")

    # the text is another one: the line only
    f.write_text(json.dumps({**kept, "active": "src/cup.rs", "side": ""}))
    s = begin()
    s.ev("folds and selection of the same text", "await __s.sleep(300); return [__cr.state().path, __cr.state().line, __cr.folded(), __cr.lsp().caret]", "same")
    same = run("places-same", s, None, data).get("same")
    check(same == ["src/cup.rs", 121, [128], {"line": 128, "col": 7 + len("fill_021") * 0}], f"control: the same text: {same}")
    f.write_text(json.dumps({**kept, "active": "src/cup.rs", "side": ""}))
    cup = repo / "src/cup.rs"
    was = cup.read_text()
    cup.write_text(was.replace("    hot * 2\n", "    hot * 3 // changed\n"))
    s = begin()
    s.ev("another text", "await __s.sleep(300); return [__cr.state().path, __cr.state().line, __cr.folded()]", "other")
    other = run("places-other", s, None, data).get("other")
    check(other == ["src/cup.rs", 121, []], f"places of another text were used: {other}")
    cup.write_text(was)

    # broken: as if there were none, and written anew. Newer: left alone.
    f.write_text("{ not json")
    s = begin()
    s.ev("nothing is open", "__s.is([__cr.state().repo, __cr.state().path, __s.tabs()], ['places', null, ''], 'broken file'); return true")
    name(s, "src/pot.rs")
    s.wait("written", "__s.calls('SetPlaces').at(-1)?.[2].active === 'src/pot.rs'")
    s.append({"sleep": 200})
    run("places-broken", s, None, data)
    check(json.loads(f.read_text())["active"] == "src/pot.rs", "a broken file is not written anew")
    newer = json.dumps({"version": 99, "active": "src/cup.rs"})
    f.write_text(newer)
    s = begin()
    s.ev("nothing is open", "__s.is([__cr.state().repo, __cr.state().path], ['places', null], 'newer file'); return true")
    name(s, "src/pot.rs")
    s.append({"sleep": 1500})
    s.ev("said once", "return __s.notice()", "said")
    said = run("places-newer", s, None, data).get("said")
    check(f.read_text() == newer, "a newer file was written over")

    # switched off: the recent folders, as before
    f.write_text(text)
    st = out / data / "settings.json"
    st.write_text(json.dumps({**json.loads(st.read_text()), "reopen": False}))
    s = Steps()
    s.wait("ready", "document.body.dataset.ready === '1'", 20000)
    s.ev("the recent folders", "return [__cr.state().repo, document.querySelectorAll('.recent button').length, document.querySelector('.panel').textContent.includes('여는 중')]", "off")
    off = run("places-off", s, None, data).get("off")
    check(off == [None, 1, False], f"switched off: {off}")
    return {"places": one.get("reloaded"), "again": r, "newer said": said}


def gone():
    """The folder of the last time cannot be opened by itself."""
    SAID = "return [document.querySelector('[data-testid=reopen-gone]')?.textContent ?? null, document.querySelector('.panel .error')?.textContent ?? null, __cr.state().repo]"
    other = folder("gone-other")

    def start(n: str, last: Path):
        s = Steps()
        s.wait("ready", "document.body.dataset.ready === '1' && document.querySelectorAll('.recent button').length", 20000)
        s.ev("what is said", SAID, "said")
        s.ev("in the colour of the text around it", "const e = document.querySelector('[data-testid=reopen-gone]'); return !e || getComputedStyle(e).color === getComputedStyle(e.parentElement).color", "calm")
        s.snap(f"32-{n}.png")
        return run(n, s, None, f"data-{n}", settings={"recentRepos": [str(last), str(other)]})
    got = {}
    missing = start("gone-missing", out / "made-up")
    got["missing"] = missing.get("said")
    check(got["missing"] == ["마지막에 보던 폴더가 없습니다: made-up", None, None] and missing.get("calm"), f"a folder that went: {got['missing']}")
    shut = out / "shut"
    shut.mkdir(0)
    got["shut"] = start("gone-shut", shut).get("said")
    check(got["shut"] == [None, f"열지 못했습니다: {shut} (읽을 권한이 없습니다)", None], f"control: a folder that may not be read: {got['shut']}")
    return got


def sizes():
    s = begin()
    s.ev("a file and one aside", "await __cr.open('src/pot.rs'); await __cr.beside('src/cup.rs', 181); __cr.scrollTo(181); await __s.sleep(300); return [__cr.shell().size, __cr.shell().lineHeight, __cr.state().line]", "first")
    s.ev("control: without measuring again the numbers stand apart", """
      const r = document.querySelector('.app'), was = r.style.cssText; r.style.setProperty('--code-font-size', '20px'); r.style.setProperty('--code-line-height', '29px');
      await __s.sleep(30); const d = __cr.gutterAlign().worst; r.style.cssText = was; await __s.sleep(300); return d""", "control")
    s.ev("every size, both ways", """
      const seen = {}, base = __cr.shell().size, press = async (c) => { await __s.api('Menu', c); await __s.sleep(90); };
      const look = () => { const x = __cr.shell(), a = __cr.gutterAlign(), b = __cr.side.gutterAlign(); seen[x.size] = [x.lineHeight, a.worst, b.worst, __cr.state().line, x.side.line, a.rows > 5]; };
      while (__cr.shell().size < 32) { await press('bigger'); look(); }
      await press('bigger'); __s.is(__cr.shell().size, 32, 'the biggest');
      while (__cr.shell().size > 10) { await press('smaller'); look(); }
      await press('smaller'); __s.is(__cr.shell().size, 10, 'the smallest');
      return seen""", "seen")
    s.snap("40-smallest.png")
    s.key("by key", "cmd+=", "__cr.shell().size === 11", 1)
    s.key("the size it had", "ctrl+0", "__cr.shell().size === 16 && __cr.gutterAlign().worst === 0", 1)
    s.key("bigger", "shift+cmd+=", "__cr.shell().size === 17", 1)
    for n in (18, 19, 20):
        s.key("bigger", "cmd+=", f"__cr.shell().size === {n}", 1)
    s.key("smaller", "cmd+-", "__cr.shell().size === 19", 1)
    # an open peek was measured in the old lines: it closes
    s.ev("definitions", "__s.fake.Definition = () => __s.answer(__s.at('src/cup.rs', 200, 7)); __cr.place('boil_032'); document.querySelector('.code .cm-content').focus(); return true")
    s.key("peek", "alt+ ", "document.querySelector('.code .cm-peek')", 1)
    s.key("bigger", "cmd+=", "__cr.shell().size === 20 && !document.querySelector('.cm-peek') && __s.focus() === 'code'", 1)
    s.snap("41-twenty.png")
    s.append({"sleep": 500})
    s.ev("kept", "return (await __s.api('Screen')).codeSize", "kept")
    got = run("sizes", s, folder("sizes"), "data-sizes")
    seen = got.get("seen") or {}
    check(sorted(map(int, seen)) == list(range(10, 33)), f"sizes seen: {sorted(seen)}")
    check((got.get("control") or 0) > 1, f"control: the numbers did not stand apart: {got.get('control')}")
    for size, (lh, a, b, line, sideline, rows) in seen.items():
        check(a == 0 and b == 0 and rows, f"at {size}px numbers and code stand {a} and {b} apart")
        check((line, sideline) == (181, 181), f"at {size}px the line at the top is {line}, {sideline}")
    check(got.get("first") == [16, 23, 181] and (seen.get("16") or [0])[0] == 23, f"the size it had: {got.get('first')} {seen.get('16')}")
    check(got.get("kept") == 20 and json.loads((out / "data-sizes/settings.json").read_text())["codeSize"] == 20, f"kept: {got.get('kept')}")
    # and at the next start, with the changes read in the same size
    (out / "sizes/src/pot.rs").write_text((out / "sizes/src/pot.rs").read_text().replace("hot * 2", "hot * 4"))
    s = begin()
    s.ev("the size is taken up", "await __s.sleep(300); __s.is([__cr.shell().size, __cr.gutterAlign()?.worst], [20, 0], 'size'); return true")
    s.ev("trust", "await __s.api('SetTrust', true); return true")
    s.key("the changes", "cmd+0", "__cr.changes().state === 'ok' && !__cr.changes().scanning && __cr.changes().items.length > 5 && !__cr.changes().counts.checking", 1)
    s.key("the file", "ArrowDown")
    s.key("its first change", "ArrowDown", "__cr.changes().pane?.drawn > 2", 1)
    ROWS = "(() => { const l = [...document.querySelectorAll('.change .line')].slice(0, 5).map((e) => e.getBoundingClientRect()); return [l[0].height, l[1].top - l[0].top]; })()"
    s.ev("its lines", f"__s.is({ROWS}, [__cr.shell().lineHeight, __cr.shell().lineHeight], 'lines'); return __cr.shell().lineHeight", "at20")
    s.key("smaller", "cmd+-", "__cr.shell().size === 19", 1)
    s.ev("its lines", f"await __s.sleep(100); __s.is({ROWS}, [__cr.shell().lineHeight, __cr.shell().lineHeight], 'lines'); return __cr.shell().lineHeight", "at19")
    s.snap("42-changes.png")
    two = run("sizes-again", s, out / "sizes", "data-sizes")
    check(two.get("at20", 0) > two.get("at19", 99), f"line heights {two}")
    return {"sizes": {k: v[0] for k, v in seen.items()}, "control": got.get("control")}


def pictures():
    s = begin()
    s.ev("a picture", "await __cr.open('pics/cup.png', 'browse'); await __s.until(() => __cr.shell().image, 'picture'); return __cr.state().kind", "kind")
    s.append({"sleep": 400})
    s.snap("50-picture.png")
    s.ev("the keys of the size are the picture's", "window.__before = document.querySelector('[data-testid=image]').innerText; return __before", "fit")
    s.key("bigger", "cmd+=")
    s.append({"sleep": 200})
    s.ev("the letters stay", "__s.is([__cr.shell().size, __s.calls('SetCodeSize').length, __key.taken], [16, 0, true], 'letters'); return document.querySelector('[data-testid=image]').innerText", "bigger")
    s.snap("51-picture-bigger.png")
    s.key("to fit", "ctrl+0")
    s.append({"sleep": 200})
    s.ev("as at first", "return document.querySelector('[data-testid=image]').innerText", "again")
    s.key("put it aside", "cmd+\\", "__cr.shell().side?.path === 'pics/cup.png' && document.querySelector('.side-view [data-testid=image]')", 1)
    s.ev("named like one, and a drawing", """
      await __cr.open('pics/named.png'); __s.ok(!__cr.shell().image && document.querySelector('.primary .panel h2').textContent === '바이너리 파일', 'named.png');
      await __cr.open('pics/drawing.svg'); __s.is([__cr.state().kind, __cr.lineText(1).slice(0, 4)], ['text', '<svg'], 'svg'); return true""")
    s.snap("52-picture-aside.png")
    s.key("bigger: the letters now", "cmd+=", "__cr.shell().size === 17", 1)
    got = run("pictures", s, folder("pictures"), "data-pictures")
    check(got.get("fit") != got.get("bigger") and got.get("fit") == got.get("again"), f"the picture's size: {got}")
    return got


LIB = "/made-up/registry/kettle-1.0.0/src/lib.rs"


def outside():
    s = begin()
    s.ev("trust, and a library", f"""
      await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust'); const lib = {{ path: '{LIB}', label: 'kettle 1.0.0', rel: 'src/lib.rs', lang: 'rust' }};
      window.__open = true;
      __s.fake.Definition = (path) => path === lib.path ? __s.answer(__s.at('src/cup.rs', 8, 7)) : __s.answer(__s.at(undefined, 30, 7, {{ outside: '~/kettle/src/lib.rs', source: lib }}));
      const content = Array.from({{ length: 60 }}, (_, i) => `pub fn lib_${{i + 1}}() {{}}`).join('\\n');
      __s.fake.ReadOutside = (p) => __open && p === lib.path ? {{ value: {{ path: p, kind: 'text', size: 9, content, invalidUtf8: false, invalidBytes: 0, lineEnding: 'lf', hash: 'made-up', modTime: 1, outside: lib }} }} : {{ error: 'no answer named this file' }};
      // a server that answers: then uses, types and authors are asked for what is on screen
      const ready = {{ lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }};
      __s.fake.Languages = () => ({{ value: [ready] }});
      for (const m of ['WatchFile', 'UseCounts', 'InlayTypes', 'Semantic', 'Highlights']) __s.fake[m] = () => ({{ value: {{ state: 'final', server: ready }} }});
      __s.fake.Outline = (p) => ({{ value: {{ state: 'final', server: ready, symbols: [{{ name: 'made_up', kind: 'function', location: __s.at(p, p === lib.path ? 30 : 62, 7) }}] }} }});
      await __s.until(() => __cr.state().listing, 'listing'); await __cr.openRepo('{out}/outside'); await __s.until(() => __cr.lsp().trusted, 'trust again');
      await __cr.open('src/pot.rs', 'name'); __cr.scrollTo(61); await __s.sleep(200); __cr.place('boil_011'); document.querySelector('.code .cm-content').focus();
      await __s.sleep(600); const inside = [...new Set(__s.log.filter((c) => c[1] === 'src/pot.rs').map((c) => c[0]))].sort(); __s.log.length = 0; return inside""", "inside")
    s.key("the definition is in a library", "cmd+b", f"__cr.state().path === '{LIB}' && document.querySelector('[data-testid=outside-band]')", 1)
    s.ev("said where it is; the disk's own path is nowhere on screen", f"""
      await __s.sleep(400); const band = document.querySelector('[data-testid=outside-band]').textContent; __s.ok(band.includes('저장소 밖') && band.includes('kettle 1.0.0') && band.includes('src/lib.rs'), band);
      __s.ok(!document.querySelector('.status').textContent.includes('/made-up') && !document.title.includes('/made-up'), 'the path is shown', document.title); __s.is(__s.tabs(), 'src/pot.rs ~{LIB}', 'tabs');
      __s.is(__cr.lsp().caret.line, 30, 'line'); return band""", "band")
    s.snap("60-outside.png")
    s.ev("nothing of the folder is asked about it", f"""
      const about = [...new Set(__s.log.filter((c) => JSON.stringify(c).includes('/made-up')).map((c) => c[0]))].sort();
      return about""", "asked")
    s.key("ask about it", "alt+Enter", "__s.notice().includes('저장소 밖 원문은 대화에 붙이지 않습니다') && !__cr.chat().open", 1)
    s.key("the conversation", "ctrl+alt+c", "__cr.chat().open && document.querySelector('[data-testid=chat-kept]')", 1)
    s.ev("it does not go along", "__s.is(__cr.shell().chat, { path: '', visible: null, selection: null }, 'chat'); return document.querySelector('[data-testid=chat-kept]').textContent", "chat")
    s.key("away", "ctrl+alt+c", "!__cr.chat().open", 1)
    for k, w in (("ctrl+alt+h", "그리지 않습니다"), ("ctrl+h", "그리지 않습니다"), ("ctrl+alt+m", "그리지 않습니다"), ("F2", "저장소 밖")):
        s.key(f"{k}: no picture, no errors", k, f"__s.notice().includes('{w}') && !__cr.relation()", 1)
        s.ev("forget the words", "await __s.until(() => true, ''); return true")
    s.key("in the library, a definition in the folder", "cmd+b", "__cr.state().path === 'src/cup.rs'", 1)
    s.key("back into the library", "cmd+[", f"__cr.state().path === '{LIB}'", 1)
    s.key("aside", "cmd+\\", f"__cr.shell().side?.path === '{LIB}'", 1)
    s.key("recent files name the library", "cmd+e", "[...document.querySelectorAll('.box .item')].some((e) => e.textContent.trim() === '저장소 밖 · kettle 1.0.0 · src/lib.rs')", 1)
    s.key("away", "Escape", "!__cr.shell().quick", 1)
    s.append({"sleep": 1300})
    s.ev("not written down", "const p = __s.calls('SetPlaces').at(-1)[2]; __s.ok(!JSON.stringify(p).includes('/made-up'), p); __s.is([p.active, p.side], ['src/pot.rs', ''], 'the last tab inside'); return true")
    # one that cannot be read any more: what is on screen stays
    s.ev("a file that is refused", """
      await __cr.open('src/pot.rs', 'name'); window.__open = false; __cr.place('boil_002'); document.querySelector('.code .cm-content').focus(); return true""")
    s.key("the definition", "cmd+b", "__s.notice().includes('저장소 밖 원문을 열지 못했습니다')", 1)
    s.ev("what was there is there", "__s.is([__cr.state().path, __cr.state().kind, __s.notice().includes('/made-up')], ['src/pot.rs', 'text', false], 'screen'); window.__open = true; return true")
    s.key("the library again", "cmd+b", f"__cr.state().path === '{LIB}'", 1)
    s.ev("trust taken back", "await __s.api('SetTrust', false); return true")
    s.wait("out of the library", f"__cr.state().path === 'src/pot.rs' && !__cr.shell().tabs.some((t) => t.includes('/made-up')) && !__cr.shell().side && !__cr.shell().recent.some((t) => t.includes('/made-up'))")
    s.ev("nor by back", "const h = __cr.history(); __s.ok(!h.entries.some((e) => e.path.startsWith('/')), h); return true")
    # trust taken back while the file is being read: it does not come after that, in either pane
    s.ev("reading takes its time", """
      const read = __s.fake.ReadOutside; __s.fake.ReadOutside = async (p) => { await __s.sleep(500); return read(p); };
      window.__trust = async (on) => { await __s.api('SetTrust', on); await __s.until(() => __cr.lsp().trusted === on, 'trust ' + on); };
      window.__pot = async () => { await __cr.open('src/pot.rs', 'name'); __cr.place('boil_002'); document.querySelector('.code .cm-content').focus(); __s.log.length = 0; };
      window.__gone = async () => { await __s.until(() => __s.calls('ReadOutside').length === 1, 'reading'); await __trust(false); await __s.sleep(900);
        __s.ok(__cr.state().path === 'src/pot.rs' && !JSON.stringify([__cr.shell().tabs, __cr.shell().recent, __cr.shell().side, __cr.history()]).includes('/made-up'), 'the library is open'); };
      await __trust(true); await __pot(); return true""")
    s.key("control: with trust it comes", "cmd+b", f"__cr.state().path === '{LIB}'", 1)
    s.ev("the folder's own file again", "await __pot(); return true")
    s.key("the definition, and trust goes", "cmd+b")
    s.ev("not in the main pane", "await __gone(); __s.ok(__s.notice().includes('신뢰'), __s.notice()); await __trust(true); await __pot(); return __s.notice()", "gone")
    s.key("at the side, and trust goes", "ctrl+alt+b")
    s.ev("not in the side pane", "await __gone(); __s.is(__cr.shell().side, null, 'side'); return true")
    got = run("outside", s, folder("outside"), "data-outside")
    allowed = {"ReadOutside", "Outline", "Definition", "Hover", "Highlights"}
    check({"UseCounts", "InlayTypes", "LastAuthors", "WatchFile", "Problems"} <= set(got.get("inside") or []), f"control: asked about a file inside it: {got.get('inside')}")
    check(set(got.get("asked") or ["?"]) <= allowed, f"asked about a file outside the folder: {got.get('asked')}")
    return got


HOVER = """__s.fake.Hover = (p, line, col) => ({ value: { state: 'final', server: { lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }, text: 'Says how `hot` it is. See [the other pot](place:0).', lang: 'rust', truncated: false,
        places: [__s.at('src/cup.rs', 200, 7)], start: { line, col }, end: { line, col } } });"""


def server():
    """What a language server says (made up in the page) and where the shell puts it: the box, the places of a name, the errors; and the settings."""
    s = begin()
    s.ev("a server and its errors", f"""
      {HOVER} const rust = {{ lang: 'rust', server: 'made up', state: 'ready', restarts: 0, gen: 0 }};
      const hash = (await __s.api('ReadFile', 'src/pot.rs')).hash, cup = (await __s.api('ReadFile', 'src/cup.rs')).hash;
      const p = (line, col, severity, message, more = {{}}) => ({{ path: 'src/pot.rs', start: {{ line, col }}, end: {{ line, col: col + 3 }}, severity, message, ...more }});
      const items = [p(63, 8, 'error', 'cannot find `hot`', {{ code: 'E0425' }}), p(201, 8, 'warning', 'unused `hot`', {{ unused: true }})];
      const answer = {{ state: 'done', tool: 'cargo check', whole: false, checkedAt: Date.now(), tookMs: 1200, stale: false, manual: false, file: 'checked', hash, errors: 1, warnings: 1, items, truncated: false }};
      __s.fake.Problems = (path) => ({{ value: path === 'src/pot.rs' ? answer : {{ ...answer, hash: cup, items: [], errors: 0, warnings: 0 }} }});
      __s.fake.FolderProblems = () => ({{ value: answer }});
      __s.fake.Highlights = (path, line) => ({{ value: {{ state: 'final', server: rust, hash: path === 'src/pot.rs' ? hash : cup, truncated: false, items: [3, 4].map((n) => ({{ start: {{ line: n, col: n === 3 ? 8 : 4 }}, end: {{ line: n, col: n === 3 ? 11 : 7 }}, kind: n === 3 ? 'write' : 'read' }})) }} }});
      await __cr.open('src/pot.rs', 'name'); await __s.sleep(300); __cr.place('hot'); document.querySelector('.code .cm-content').focus(); return true""")
    s.wait("the status bar says what was found", "__cr.shell().verdict === '오류 1 · 경고 1'")
    s.wait("and how often the name is there", "/2/.test(__cr.shell().names)")
    s.ev("its words", "return __cr.shell().names", "names")
    # the box
    s.key("the box", "F1", "document.querySelector('.code [data-testid=hover]')?.textContent.includes('Says how')", 1)
    s.snap("80-box.png")
    s.key("esc closes it, and nothing else", "Escape", "!document.querySelector('[data-testid=hover]') && __s.focus() === 'code'", 1)
    s.key("again", "F1", "document.querySelector('[data-testid=hover] .cm-hover-link')", 1)
    s.ev("its link", "__s.press(document.querySelector('[data-testid=hover] .cm-hover-link')); await __s.until(() => __cr.state().path === 'src/cup.rs' && __cr.lsp().caret.line === 200 && !document.querySelector('[data-testid=hover]'), 'the place'); return true")
    s.wait("a file without errors is not praised", "__cr.shell().verdict === 'cargo check 통과'")
    s.key("back", "cmd+[", "__cr.state().path === 'src/pot.rs' && __cr.lsp().caret.line === 3", 1)
    s.key("aside", "cmd+\\", "__cr.shell().side", 1)
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side'", 1)
    s.ev("a name there", "await __s.sleep(200); __cr.side.place('hot'); return true")
    # the errors are of the main pane's file, and are said to be: the side has none of its own
    s.ev("whose errors they are", """
      const e = document.querySelector('[data-testid=verdict]'); __s.is([e.textContent, e.title.includes('옆 면')], ['본문: 오류 1 · 경고 1', true], 'status bar');
      await __cr.open('src/cup.rs'); await __s.until(() => __cr.shell().verdict === 'cargo check 통과', 'cup'); __cr.side.place('hot'); document.querySelector('.side-view .cm-content').focus(); return e.textContent""", "whose")
    s.key("the next one, asked for at the side", "F2", "__s.notice().startsWith('본문: cargo check 통과')", 1)
    s.ev("the file before", "await __cr.open('src/pot.rs'); await __s.until(() => __cr.shell().verdict === '오류 1 · 경고 1', 'pot'); __cr.place('hot'); document.querySelector('.side-view .cm-content').focus(); return true")
    s.key("the box there", "F1", "document.querySelector('.side-view [data-testid=hover]') && !document.querySelector('.code [data-testid=hover]')", 1)
    s.key("away", "Escape", "!document.querySelector('[data-testid=hover]') && __cr.shell().side", 1)
    s.key("the side away", "cmd+w", "!__cr.shell().side && document.querySelector('[data-testid=verdict]').textContent === '오류 1 · 경고 1'", 1)
    # from error to error
    s.key("the next error", "F2", "__cr.lsp().caret.line === 63 && document.querySelector('.code [data-testid=hover]')?.textContent.includes('cannot find')", 1)
    s.snap("81-error.png")
    s.key("the next", "F2", "__cr.lsp().caret.line === 201", 1)
    s.key("around the end", "F2", "__cr.lsp().caret.line === 63", 1)
    s.key("before it", "shift+F2", "__cr.lsp().caret.line === 201", 1)
    s.key("back goes over the errors", "cmd+[", "__cr.lsp().caret.line === 63", 1)
    s.key("the list", "cmd+6", "__cr.shell().problems && __s.focus() === 'bottom'", 1)
    s.append({"sleep": 200})
    s.snap("82-list.png")
    s.key("the second", "ArrowDown")
    s.key("to it; one goes on in the list", "Enter", "__cr.lsp().caret.line === 201 && __s.focus() === 'bottom'", 1)
    s.key("to the code", "alt+cmd+ArrowLeft", "__s.focus() === 'code' && __cr.shell().problems", 1)
    s.key("the keys back to the list", "cmd+6", "__s.focus() === 'bottom'", 1)
    s.key("and away", "cmd+6", "!__cr.shell().problems && __s.focus() === 'code'", 1)
    s.ev("the button in the status bar", "document.querySelector('[data-testid=verdict]').click(); await __s.until(() => __cr.shell().problems, 'list'); return true")
    s.key("esc", "Escape", "!__cr.shell().problems", 1)
    # another text: the places are not of it
    s.append({"label": "the file changes", "sh": f"python3 -c \"p='{out}/server/src/pot.rs'; t=open(p).read(); open(p,'w').write('// new first line\\n'+t)\""})
    s.wait("read again", "__cr.lineText(1) === '// new first line'")
    s.key("the next error", "F2")
    s.append({"sleep": 200})
    s.ev("says that they are of the text before", "return __s.notice()", "old")
    # the settings
    s.key("the settings", "cmd+,", "__cr.shell().settings", 1)
    s.append({"sleep": 200})
    s.snap("83-settings.png")
    s.ev("a size in them", "document.querySelector('[data-testid=set-bigger]').click(); await __s.until(() => __cr.shell().size === 17 && document.querySelector('[data-testid=set-size]').textContent === '17 px', 'size'); return true")
    s.key("the keys of the size, over them", "cmd+-", "__cr.shell().size === 16 && __cr.shell().settings", 1)
    s.ev("not to open the last folder", "document.querySelector('[data-testid=set-reopen]').click(); await __s.sleep(200); __s.is((await __s.api('Screen')).reopen, false, 'reopen'); return true")
    # what cannot be saved is said over them, and holds until the app ends; only for the next start it is as it was
    s.append({"sleep": 400})  # the size of before is saved a moment later
    s.ev("nothing can be saved", """
      for (const m of ['SetInlays', 'SetView', 'SetCodeSize', 'SetReopen']) __s.fake[m] = () => ({ error: `the disk is full (${m})` });
      const seen = () => { const r = document.querySelector('[data-testid=notice]')?.getBoundingClientRect(); return !!r && [[0.05, 0.2], [0.5, 0.5], [0.95, 0.8]].every(([x, y]) => document.elementFromPoint(r.left + r.width * x, r.top + r.height * y)?.closest('[data-testid=notice]')); };
      const said = {}, look = async (id, m, words = '저장하지 못해 이번 실행에만 적용됩니다: ') => { document.querySelector(`[data-testid=${id}]`).click(); await __s.until(() => __s.notice().includes(`(${m})`), id); __s.ok(__s.notice().startsWith(words), id, __s.notice()); __s.ok(seen(), id + ': the words are covered'); said[id] = __s.notice(); await __s.api('Menu', 'closeTab'); await __s.until(() => !__cr.shell().settings, 'away'); __s.ok(__s.notice() !== '', 'gone with the settings'); await __s.api('Menu', 'settings'); await __s.until(() => __cr.shell().settings, 'settings'); };
      const checked = (id) => document.querySelector(`[data-testid=${id}]`).checked, was = ['set-minimap', 'set-useCounts', 'set-reopen'].map(checked);
      await look('set-minimap', 'SetView'); await look('set-useCounts', 'SetInlays'); await look('set-bigger', 'SetCodeSize'); await look('set-reopen', 'SetReopen', '설정을 저장하지 못했습니다: ');
      __s.is(['set-minimap', 'set-useCounts', 'set-reopen'].map(checked), [!was[0], !was[1], was[2]], 'the boxes'); __s.is(__cr.shell().size, 17, 'size');
      return said""", "unsaved")
    s.snap("84-not-saved.png")
    s.ev("it can again", "for (const m of ['SetInlays', 'SetView', 'SetCodeSize', 'SetReopen']) delete __s.fake[m]; await __s.api('Menu', 'smaller'); await __s.until(() => __cr.shell().size === 16, 'size'); return true")
    s.key("away", "cmd+w", "!__cr.shell().settings && __cr.state().path === 'src/pot.rs' && __s.focus() === 'code'", 1)
    s.key("again", "cmd+,", "__cr.shell().settings", 1)
    s.key("esc", "Escape", "!__cr.shell().settings", 1)
    return run("server", s, folder("server"), "data-server")


# what a key does, and where the keys were: (key, code, what the page is to have done)
TABLE = [
    ("cmd+w", "KeyW"), ("cmd+e", "KeyE"), ("cmd+l", "KeyL"), ("alt+cmd+g", "KeyG"), ("cmd+,", "Comma"), ("cmd+\\", "Backslash"), ("cmd+6", "Digit6"),
    ("cmd+=", "Equal"), ("cmd+-", "Minus"), ("ctrl+0", "Digit0"), ("shift+cmd+[", "BracketLeft"), ("shift+cmd+]", "BracketRight"),
    ("ctrl+Tab", "Tab"), ("ctrl+shift+Tab", "Tab"), ("ctrl+j", "KeyJ"), ("F1", "F1"), ("F2", "F2"), ("shift+F2", "F2"),
    ("ctrl+alt+b", "KeyB"), ("alt+cmd+ArrowLeft", "ArrowLeft"), ("alt+cmd+ArrowRight", "ArrowRight"),
]
CODE = "document.querySelector('.code .cm-content').focus();"
CONTEXTS = {
    "code": f"{CODE}",
    "tree": "document.querySelector('.tree').focus();",
    "find field": f"{CODE} document.querySelector('.code .cm-content').dispatchEvent(new KeyboardEvent('keydown', {{ key: 'f', code: 'KeyF', metaKey: true, bubbles: true, cancelable: true }})); await __s.until(() => document.activeElement?.closest('.cm-search'), 'find');",
    "peek": f"{CODE} __cr.place('boil_002'); document.querySelector('.code .cm-content').dispatchEvent(new KeyboardEvent('keydown', {{ key: ' ', code: 'Space', altKey: true, bubbles: true, cancelable: true }})); await __s.until(() => document.activeElement?.closest('.cm-peek'), 'peek');",
    "relation picture": f"{CODE} __cr.place('boil_002'); document.querySelector('.code .cm-content').dispatchEvent(new KeyboardEvent('keydown', {{ key: 'h', code: 'KeyH', ctrlKey: true, altKey: true, bubbles: true, cancelable: true }})); await __s.until(() => __cr.relation()?.view, 'picture'); __cr.relPanel()?.focus();",
    "chat": "if (!__cr.chat().open) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'c', code: 'KeyC', ctrlKey: true, altKey: true, bubbles: true, cancelable: true })); await __s.until(() => document.activeElement?.closest('.chat textarea'), 'chat'); document.activeElement.value = 'typed'; document.activeElement.dispatchEvent(new Event('input', { bubbles: true }));",
    "hover box": f"{CODE} __cr.place('boil_002'); document.querySelector('.code .cm-content').dispatchEvent(new KeyboardEvent('keydown', {{ key: 'F1', code: 'F1', bubbles: true, cancelable: true }})); await __s.until(() => document.querySelector('[data-testid=hover]'), 'box');",
    "side": "await __cr.beside('src/cup.rs', 1); await __s.until(() => __cr.shell().side?.shown, 'side'); document.querySelector('.side-view .cm-content').focus();",
    "inbox": "if (!__cr.changes().open) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '0', code: 'Digit0', metaKey: true, bubbles: true, cancelable: true })); await __s.until(() => document.activeElement?.closest('.inbox .list') && __cr.changes().items.length && !__cr.changes().scanning && !__cr.changes().counts.checking, 'inbox');",
    "quick open": "document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'p', code: 'KeyP', metaKey: true, bubbles: true, cancelable: true })); await __s.until(() => document.activeElement?.closest('.box'), 'quick open');",
    "settings": "document.body.dispatchEvent(new KeyboardEvent('keydown', { key: ',', code: 'Comma', metaKey: true, bubbles: true, cancelable: true })); await __s.until(() => __cr.shell().settings, 'settings');",
}
CONTEXTS["change pane"] = CONTEXTS["inbox"] + " for (let i = 0; i < 2 && !__cr.shell().pane; i++) { document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', code: 'ArrowDown', bubbles: true, cancelable: true })); await __s.sleep(30); } await __s.until(() => __cr.shell().pane, 'pane'); document.querySelector('.change .body').focus();"
RESET = """
  const esc = () => document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true }));
  for (let i = 0; i < 12; i++) {
    const x = __cr.shell();
    if (document.querySelector('[data-testid=hover]')) { esc(); await __s.sleep(30); continue; }
    if (!(x.settings || x.quick || x.problems || __cr.relation() || __cr.peek() || document.querySelector('.cm-search') || x.side || __cr.chat().open || __cr.changes().open)) break;
    if (x.settings || x.quick) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'w', code: 'KeyW', metaKey: true, bubbles: true, cancelable: true }));
    else if (__cr.chat().open) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'c', code: 'KeyC', ctrlKey: true, altKey: true, bubbles: true, cancelable: true }));
    else if (x.side) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '\\\\', code: 'Backslash', metaKey: true, bubbles: true, cancelable: true }));
    else if (__cr.changes().open) { document.querySelector('.inbox .list, .inbox')?.focus(); document.querySelector('.side header .tab')?.click(); }
    else { if (x.problems) document.querySelector('.bottom [tabindex], .bottom button')?.focus(); esc(); }
    await __s.sleep(60);
  }
  { const x = __cr.shell(); __s.ok(!(x.settings || x.quick || x.problems || __cr.relation() || __cr.peek() || document.querySelector('.cm-search') || x.side || __cr.chat().open || __cr.changes().open), 'something is still open'); }
  for (const p of ['src/cup.rs', 'src/pot.rs']) if (!__cr.shell().tabs.includes(p)) await __cr.open(p, 'name');
  await __cr.open('src/pot.rs', 'name'); __cr.setSidebar(true); await __s.api('Menu', 'resetSize'); await __s.sleep(60);
"""


def keys():
    """Each new key, with the keys in each part of the screen: it is always the page's, so the menu never hears it, and ⌘W never closes the window."""
    s = begin()
    s.ev("the server's answers", HOVER + """
      const node = (name, line) => ({ name, kind: 'function', container: 'pot', location: __s.at('src/pot.rs', line, 7) });
      __s.fake.Definition = () => __s.answer(__s.at('src/cup.rs', 200, 7));
      __s.fake.Calls = (p, l, c, n, side) => ({ value: { state: 'final', server: {}, root: node('boil_002', 14), edges: side === 'in' ? [{ node: node('boil_009', 56), sites: [] }] : [], outside: 0, asked: 1 } });
      await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust'); return true""")
    s.append({"label": "something changed", "sh": f"python3 -c \"p='{out}/keys/src/lid.py'; t=open(p).read(); open(p,'w').write(t.replace('size + 5', 'size - 5'))\""})
    LOOK = "(() => { const x = __cr.shell(); return { path: __cr.state().path, tabs: x.tabs.length, side: !!x.side, pane: x.pane, quick: x.quick, settings: x.settings, problems: x.problems, size: x.size, focus: __s.focus(), hover: !!document.querySelector('[data-testid=hover]'), notice: __s.notice(), repo: __cr.state().repo, chat: __cr.chat().draft }; })()"
    for where, how in CONTEXTS.items():
        for key, code in TABLE:
            s.ev(f"{where}: as at first", f"{RESET} {how} window.__key = null; window.__was = {LOOK}; return true")
            s.key(f"{where}: {key}", key)
            s.ev(f"{where}: {key} did", f"await __s.sleep(110); return [__key, __was, {LOOK}]", f"{where}|{key}")
    # controls: a key the page does not take goes on to the menu
    s.ev("the page takes nothing", "for (const t of ['keydown']) window.addEventListener(t, (e) => { if (e.code === 'KeyT') window.__t2 = true; }, true); return true")
    s.key("control: a key that is nobody's", "cmd+9")
    s.append({"sleep": 300})
    res = run("keys", s, folder("keys"), "data-keys", drive=("-menu", "we,l6=-\\9"), whole=True)
    got = res.get("saved", {})
    check(res.get("menu") == {"9": 1}, f"what the menu heard: {res.get('menu')} (the control is 9)")
    table, heard = {}, {}
    for where in CONTEXTS:
        for key, code in TABLE:
            v = got.get(f"{where}|{key}")
            if not v:
                bad.append(f"{where}: {key} was not looked at")
                continue
            k, was, now = v
            check(k and k["code"] == code and k["taken"], f"{where}: {key} went on: {k}")
            check(now["repo"] == "keys", f"{where}: {key}: the folder went")
            check(where != "chat" or now["chat"] == "typed", f"chat: {key} changed what was typed: {now['chat']!r}")
            table.setdefault(key, {})[where] = {x: now[x] for x in now if now[x] != was[x]}
            heard[key, where] = now["notice"]
    (out / "keys.table.json").write_text(json.dumps(table, ensure_ascii=False, indent=1))

    def did(key, where, **want):
        have = table.get(key, {}).get(where, {})
        check(all(have.get(k) == v for k, v in want.items()), f"{where}: {key} gave {have}, not {want}")
    for where in ("code", "tree", "find field", "chat", "relation picture", "peek", "inbox", "hover box"):
        did("cmd+w", where, tabs=len(["cup", "pot"]) - 1, path="src/cup.rs")
        did("shift+cmd+]", where, path="src/cup.rs")
        did("cmd+l", where, quick="goto")
        did("cmd+e", where, quick="recent")
        did("cmd+\\", where, side=True)
        did("cmd+,", where, settings=True)
        did("cmd+6", where, problems=True)
        did("cmd+=", where, size=17)
    for where in ("code", "tree", "find field", "chat", "relation picture", "side", "inbox"):
        did("F1", where, hover=True)
        did("ctrl+j", where, hover=True)
    check(heard.get(("F1", "peek"), "").startswith("엿보기 안에서는"), f"peek: F1 does not say why nothing comes: {heard.get(('F1', 'peek'))}")
    did("cmd+6", "side", problems=True)
    did("cmd+6", "change pane", problems=True)
    did("cmd+w", "side", side=False)
    did("cmd+w", "change pane", pane=False)
    did("cmd+w", "quick open", quick=None)
    did("cmd+w", "settings", settings=False)
    for where in ("change pane", "side", "quick open", "settings"):
        check("path" not in table.get("cmd+w", {}).get(where, {"path": 1}) and "tabs" not in table["cmd+w"][where], f"{where}: ⌘W closed a tab too")
    for key in ("cmd+l", "cmd+\\", "ctrl+alt+b", "F1", "ctrl+j", "F2", "shift+F2"):
        check(heard.get((key, "change pane")) == "변경을 보는 중입니다. ⏎로 코드를 연 뒤에 쓰세요.", f"change pane: {key} does not say why nothing comes: {heard.get((key, 'change pane'))}")
        check(set(table.get(key, {}).get("change pane", {})) <= {"notice"}, f"change pane: {key} did more: {table.get(key, {}).get('change pane')}")
    for key in ("cmd+e", "cmd+l", "cmd+\\", "cmd+6", "shift+cmd+]", "ctrl+alt+b"):
        check(set(table.get(key, {}).get("settings", {})) <= {"notice"}, f"settings: {key} did {table.get(key, {}).get('settings')}")
    return {"heard by the menu": res.get("menu")}


def menu():
    """The items of the menu 보기, and the layout of the panes with everything open."""
    s = begin()
    s.ev("the menu asks the same", """
      await __cr.open('src/pot.rs', 'name'); await __cr.open('src/cup.rs', 'name'); const m = async (c, f, what) => { await __s.api('Menu', c); await __s.until(f, what); };
      await m('prevTab', () => __cr.state().path === 'src/pot.rs', 'tab before'); await m('nextTab', () => __cr.state().path === 'src/cup.rs', 'next tab');
      await m('recent', () => __cr.shell().quick === 'recent', 'recent'); await m('goto', () => __cr.shell().quick === 'goto', 'goto over it'); await m('closeTab', () => !__cr.shell().quick, 'closed');
      await m('side', () => __cr.shell().side, 'side'); await m('side', () => !__cr.shell().side, 'side away');
      await m('problems', () => __cr.shell().problems, 'problems'); await m('settings', () => __cr.shell().settings, 'settings'); await m('settings', () => !__cr.shell().settings, 'settings away');
      await m('bigger', () => __cr.shell().size === 17, 'bigger'); await m('smaller', () => __cr.shell().size === 16, 'smaller'); await m('bigger', () => __cr.shell().size === 17, 'bigger'); await m('resetSize', () => __cr.shell().size === 16, 'reset');
      await m('closeTab', () => __cr.state().path === 'src/pot.rs', 'closed'); return true""")
    s.ev("a language without a picture says so", """
      await __cr.open('web/panel.svelte'); await __s.sleep(200); document.querySelector('.code .cm-content').focus(); return true""")
    s.key("modules", "ctrl+alt+m", "__s.notice() === 'Svelte의 모듈 그림은 아직 없습니다.'", 1)
    s.key("types", "ctrl+h", "__s.notice() === 'Svelte의 타입 그림은 아직 없습니다.'", 1)
    s.ev("all at once", """
      await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust');
      const node = (name, line) => ({ name, kind: 'function', container: 'pot', location: __s.at('src/pot.rs', line, 7) });
      __s.fake.Calls = (p, l, c, n, side) => ({ value: { state: 'final', server: {}, root: node('boil_002', 14), edges: side === 'in' ? [9, 10, 11].map((i) => ({ node: node('boil_0' + String(i).padStart(2, '0'), 6 * i + 2), sites: [] })) : [], outside: 0, asked: 1 } });
      await __cr.open('src/pot.rs', 'name'); await __cr.beside('src/cup.rs', 61); __cr.place('boil_002'); document.querySelector('.code .cm-content').focus(); return true""")
    s.key("the picture of calls", "ctrl+alt+h", "__cr.relation()?.view", 1)
    s.append({"sleep": 400})
    s.snap("70-side-and-picture.png")
    s.ev("the picture is under both", "const b = document.querySelector('.bottom').getBoundingClientRect(), v = document.querySelector('.side-view').getBoundingClientRect(), c = document.querySelector('.code').getBoundingClientRect(); __s.ok(Math.abs(v.bottom - b.top) <= 1 && Math.abs(c.bottom - b.top) <= 1 && c.right <= v.left + 1, [b, v, c]); return true")
    s.key("away", "Escape", "!__cr.relation()", 1)
    s.append({"label": "something changed", "sh": f"python3 -c \"p='{out}/menu/src/lid.py'; t=open(p).read(); open(p,'w').write(t.replace('size + 5', 'size - 5'))\""})
    s.key("the changes", "cmd+0", "__cr.changes().items.length > 0 && !__cr.changes().scanning && !__cr.changes().counts.checking", 1)
    s.key("the file", "ArrowDown")
    s.key("its first change", "ArrowDown", "__cr.shell().pane && __cr.shell().side", 1)
    s.ev("the change is over the main pane only", "await __s.sleep(200); const p = document.querySelector('.change-pane').getBoundingClientRect(), v = document.querySelector('.side-view').getBoundingClientRect(); __s.ok(p.right <= v.left + 1, [p, v]); return true")
    s.snap("71-side-and-change.png")
    s.ev("press at the side: the conversation is about it, not about what is under the change", "document.querySelector('.side-view .cm-content').focus(); await __s.sleep(150); __s.is(__cr.shell().chat.path, 'src/cup.rs', 'chat'); document.querySelector('.change .body').focus(); await __s.sleep(150); __s.is(__cr.shell().chat.path, '', 'under the change'); return true")
    return run("menu", s, folder("menu"), "data-menu", size="1440x900")


def late():
    """Answers that take their time, and a file that cannot be read any more."""
    repo = folder("late")
    s = begin()
    s.ev("the list of files takes its time", f"""
      __s.fake.ListFiles = async () => {{ await __s.sleep(1500); }}; __cr.openRepo('{repo}');
      await __s.until(() => __s.calls('ListFiles').length && __cr.state().repo && __cr.state().listing === null, 'a folder without its list'); return true""")
    s.key("quick open", "cmd+p", "__cr.shell().quick === 'open'", 1)
    s.ev("not said to be nowhere", "__s.type('cup.rs'); await __s.sleep(50); __s.ok(__cr.state().listing === null, 'the list came too soon'); return document.querySelector('.box .empty')?.textContent", "unlisted")
    s.wait("the list came", "document.querySelector('.box .item.sel')?.textContent.trim() === 'src/cup.rs'")
    s.ev("typing on", "delete __s.fake.ListFiles; __s.type('pot.rs'); await __s.until(() => document.querySelector('.box .item.sel')?.textContent.trim() === 'src/pot.rs', 'pot'); return true")
    s.key("open it", "Enter", "__cr.state().path === 'src/pot.rs'", 1)
    # files of the same name are written while one of them is being chosen
    ROWS = "[...document.querySelectorAll('.box .item')].map((e) => e.textContent.trim() + (e.classList.contains('sel') ? '*' : ''))"
    s.append({"label": "two more", "sh": f"python3 -c \"import os; os.mkdir('{repo}/a'); [open('{repo}/' + n, 'w').write('// new') for n in ('a/mod.rs', 'mod.rs')]\""})
    s.ev("the list is on its way", "__s.fake.ListFiles = async () => { await __s.sleep(1200); }; window.dispatchEvent(new Event('focus')); return true")
    s.key("quick open", "cmd+p", "__cr.shell().quick === 'open'", 1)
    s.ev("a name", "__s.type('mod.rs'); return true")
    s.key("the second", "ArrowDown", "document.querySelector('.box .item.sel')?.textContent.trim() === 'two/mod.rs'", 1)
    s.wait("the list came", f"{ROWS}.length === 4")
    s.ev("it is still the one chosen", f"await __s.sleep(50); return {ROWS}", "chosen")
    s.append({"label": "and it goes", "sh": f"python3 -c \"import os; os.rename('{repo}/two', '{repo}/three')\""})
    s.ev("the list again", f"const before = {ROWS}; window.dispatchEvent(new Event('focus')); await __s.until(() => {ROWS}.some((r) => r.startsWith('three')), 'list'); return [before, {ROWS}]", "went")
    s.key("open what is chosen", "Enter", "__cr.state().path?.endsWith('mod.rs')", 1)
    s.ev("the one on the row", "delete __s.fake.ListFiles; return __cr.state().path", "picked")
    s.key("away with it", "cmd+w", "__cr.state().path === 'src/pot.rs' && __s.tabs() === 'src/pot.rs'", 1)
    # a file that leads out of the folder by now
    for p in ("src/cup.rs", "src/lid.py"):
        name(s, p)
    moved = f"import os; os.rename('{repo}/src/cup.rs', '{repo}/src/kept.rs'); os.symlink('/etc/hosts', '{repo}/src/cup.rs')"
    s.append({"label": "cup.rs leads out", "sh": f'python3 -c "{moved}"'})
    s.key("back: it cannot be opened", "cmd+[", "document.querySelector('.panel h2')?.textContent === '열 수 없습니다'", 1)
    s.key("back goes past it", "cmd+[", "__cr.state().path === 'src/pot.rs'", 1)
    s.key("and forward", "cmd+]", "__cr.state().path === 'src/lid.py'", 1)
    s.append({"label": "cup.rs is itself again", "sh": f"python3 -c \"import os; os.rename('{repo}/src/kept.rs', '{repo}/src/cup.rs')\""})
    # keys pressed faster than files are read
    s.ev("reading takes its time", "for (const p of ['src/cup.rs', 'core.go']) await __cr.open(p, 'name'); __s.is(__s.tabs(), 'src/pot.rs src/cup.rs core.go src/lid.py', 'tabs'); __s.fake.ReadFile = async () => { await __s.sleep(400); }; return true")
    s.key("the next tab", "shift+cmd+]")
    s.key("and the next", "shift+cmd+]")
    s.append({"sleep": 1200})
    s.ev("two tabs, around the end", "return __cr.state().path", "two tabs")
    s.key("back", "cmd+[")
    s.key("and back", "cmd+[")
    s.append({"sleep": 1200})
    s.ev("two steps", "return __cr.state().path", "two back")
    got = run("late", s, repo, "data-late")
    check(got.get("chosen") and [r for r in got["chosen"] if r.endswith("*")] == ["two/mod.rs*"], f"another file was chosen by the list: {got.get('chosen')}")
    was, now = got.get("went") or ([], [])
    check([r.endswith("*") for r in was] == [r.endswith("*") for r in now] and got.get("picked", "-") + "*" in now, f"the chosen one went: {got.get('went')}, opened {got.get('picked')}")
    check(got.get("unlisted") == "파일 목록을 얻는 중입니다", f"before the list is there: {got.get('unlisted')}")
    check((got.get("two back"), got.get("two tabs")) == ("src/cup.rs", "src/pot.rs"), f"two quick presses: {got}")
    return got


def together():
    """The main pane, the side pane, the changes and ⌘E: each keeps its own place."""
    repo = folder("together")
    s = begin()
    s.ev("a file, aside too", "await __cr.open('src/pot.rs', 'name'); await __s.sleep(300); __cr.scrollTo(61); await __s.sleep(200); document.querySelector('.code .cm-content').focus(); return true")
    s.key("aside", "cmd+\\", "__cr.shell().side?.path === 'src/pot.rs'", 1)
    s.ev("the main pane goes on; the side is scrolled", "await __cr.open('src/cup.rs', 'name'); await __s.sleep(200); __cr.side.scrollTo(301); await __s.sleep(1500); __s.press(document.querySelector('[data-testid=tabs] [data-path=\"src/pot.rs\"]')); await __s.until(() => __cr.state().path === 'src/pot.rs', 'pot'); await __s.sleep(200); return [__cr.state().line, __cr.shell().side.line, __s.calls('SetPlaces').at(-1)[2].files.find((f) => f.path === 'src/pot.rs').line]", "tab")
    # a file that only the side pane has keeps the place it had there; it does not come between two of the main pane
    s.ev("another one aside", "await __cr.beside('src/lid.py', 121); await __s.sleep(1500); return __s.calls('SetPlaces').at(-1)[2].files.find((f) => f.path === 'src/lid.py').line", "aside")
    for a, b in (("src/pot.rs", "src/cup.rs"), ("src/cup.rs", "src/pot.rs")):
        s.key(f"⌘E ⏎ from {a}", "cmd+e", "__cr.shell().quick === 'recent'", 1)
        s.key(f"to {b}", "Enter", f"__cr.state().path === '{b}'", 1)
    # the conversation is about the file that was opened last
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side' && __cr.shell().chat.path === 'src/lid.py'", 1)
    s.ev("a press in the tree", "if (!__s.row('src/cup.rs')) { __s.press(__s.row('src')); await __s.sleep(50); } __s.row('src/cup.rs').focus(); __s.press(__s.row('src/cup.rs')); await __s.until(() => __cr.state().path === 'src/cup.rs', 'cup'); await __s.sleep(200); const c = __cr.shell().chat; __s.is([c.path, c.visible.from], ['src/cup.rs', __cr.state().line], 'chat'); return true")
    s.key("control: to the side again", "alt+cmd+ArrowLeft", "__s.focus() === 'code'", 1)
    s.key("to the side", "alt+cmd+ArrowRight", "__s.focus() === 'side' && __cr.shell().chat.path === 'src/lid.py'", 1)
    # files that go and come back (another branch, and back)
    s.ev("read on", "await __cr.open('src/pot.rs', 'name'); await __s.sleep(1300); __cr.scrollTo(401); __cr.side.scrollTo(201); await __s.sleep(100); return true")
    both = lambda a, b: f"python3 -c \"import os; [os.rename('{repo}/src/'+n+{a!r}, '{repo}/src/'+n+{b!r}) for n in ('pot.rs', 'lid.py')]\""
    s.append({"label": "both go", "sh": both("", ".off")})
    s.wait("gone", "__cr.state().kind === 'missing' && __cr.shell().side.kind === 'missing'")
    s.append({"sleep": 1500})
    s.append({"label": "and come back", "sh": both(".off", "")})
    s.wait("there again", "__cr.state().kind === 'text' && __cr.shell().side.kind === 'text'")
    s.ev("where they were", "await __s.sleep(1500); return [__cr.state().line, __cr.shell().side.line, __cr.shell().recent.find((f) => f.startsWith('src/pot.rs'))]", "back")
    # a tab closed while a change is read
    s.ev("the side away, two tabs", "await __s.api('Menu', 'side'); await __s.until(() => !__cr.shell().side, 'away'); await __cr.open('src/cup.rs', 'name'); return __s.tabs()")
    s.append({"label": "something changed", "sh": f"python3 -c \"p='{repo}/src/lid.py'; t=open(p).read(); open(p,'w').write(t.replace('size + 5', 'size - 5'))\""})
    s.ev("trust", "await __s.api('SetTrust', true); return true")
    s.key("the changes", "cmd+0", "__cr.changes().state === 'ok' && !__cr.changes().scanning && __cr.changes().items.length > 1 && !__cr.changes().counts.checking", 1)
    s.key("the file", "ArrowDown")
    s.key("its change", "ArrowDown", "__cr.shell().pane && __s.focus() === 'inbox'", 1)
    CLOSE = "__s.press(document.querySelector('[data-testid=tabs] [data-path=\"src/cup.rs\"] .close'))"
    s.ev("the tab under it is closed", f"{CLOSE}; await __s.until(() => __s.tabs() === 'src/pot.rs' && __cr.state().path === 'src/pot.rs', 'the next one under it'); await __s.sleep(300); return [__cr.shell().pane, __s.focus()]", "under")
    s.snap("95-under.png")
    s.key("away with the change", "Escape", "!__cr.shell().pane && __cr.state().path === 'src/pot.rs' && __cr.state().line === 401", 1)
    got = run("together", s, repo, "data-together")
    check(got.get("tab") == [61, 301, 61], f"the tab, the side, what is kept: {got.get('tab')}")
    check(got.get("aside") == 121, f"the place of a file at the side: {got.get('aside')}")
    check(got.get("back") == [401, 201, "src/pot.rs:401"], f"after they came back: {got.get('back')}")
    check(got.get("under") == [True, "inbox"], f"a tab closed under the change: {got.get('under')}")
    return got


BAR = "Object.fromEntries([['path', '.path'], ['names', '.names'], ['verdict', '.problems'], ['lang', '.lang'], ['utf', '.written.warn'], ['note', '.author-note'], ['font', '.font']].map(([k, c]) => { const e = document.querySelector('.status ' + c), r = e?.getBoundingClientRect(); return [k, r && r.width ? { text: e.textContent.trim(), width: Math.round(r.width), whole: e.scrollWidth <= Math.ceil(r.width) + 1 && r.right <= innerWidth, seen: r.right <= innerWidth, warn: e.classList.contains('warn') } : null]; }))"


def narrow():
    """The side pane where there is no room for it, and the status bar in windows of every width."""
    (folder("narrow") / "src/bad.rs").write_bytes(b"fn a() { let hot = 1; hot; }\n// \xff\xfe\n" * 30)

    def small(size: str, tree: bool):
        s = begin()
        s.ev("a file", f"__cr.setSidebar({json.dumps(tree)}); await __cr.open('src/pot.rs', 'name'); document.querySelector('.code .cm-content').focus(); return true")
        s.key("aside", "cmd+\\", "__cr.shell().side && !__cr.shell().side.shown && __s.notice()", 1)
        s.ev("what can be done", "return __s.notice()", "said")
        s.snap(f"96-{size}.png")
        if tree:
            s.ev("doing it", "__cr.setSidebar(false); await __s.until(() => __cr.shell().side.shown, 'side'); return true")
        else:
            s.key("again: away with it", "cmd+\\", "!__cr.shell().side && __s.notice() === '감춰 둔 옆 면을 닫았습니다.'", 1)
            s.wait("not kept", "__s.calls('SetPlaces').at(-1)?.[2].side === ''")
        return run(f"narrow-{size}", s, out / "narrow", f"data-narrow-{size}", size=size).get("said") or ""
    wide, tight = small("900x700", True), small("700x600", False)
    check("트리(⌘1)" in wide and "대화" not in wide, f"with the tree open: {wide}")
    check("창을 넓히" in tight and "트리" not in tight and "대화" not in tight, f"with nothing to fold: {tight}")

    def bar(size: str):
        s = begin()
        s.ev("a server that does not know the name", """
          const rust = { lang: 'rust', server: 'rust-analyzer', state: 'ready', restarts: 0, gen: 0 }, hash = (await __s.api('ReadFile', 'src/pot.rs')).hash;
          const p = (line, severity) => ({ path: 'src/pot.rs', start: { line, col: 8 }, end: { line, col: 11 }, severity, message: 'made up' });
          __s.fake.Problems = (path) => path === 'src/cup.rs' ? { value: { state: 'missing', reason: '이 폴더와 바로 아래 폴더에 Cargo.toml이 없어 cargo check를 돌릴 수 없습니다.', whole: false, checkedAt: 0, tookMs: 0, stale: false, manual: false, file: 'none', hash: '', errors: 0, warnings: 0, items: [], truncated: false } } : ({ value: { state: 'done', tool: 'cargo check', whole: false, checkedAt: Date.now(), tookMs: 1200, stale: false, manual: false, file: 'checked', hash, errors: 1, warnings: 1, items: [p(63, 'error'), p(201, 'warning')], truncated: false } });
          __s.fake.Languages = () => ({ value: [rust] }); for (const m of ['WatchFile', 'UseCounts', 'InlayTypes', 'Semantic']) __s.fake[m] = () => ({ value: { state: 'final', server: rust } });
          __s.fake.Highlights = () => ({ value: { state: 'unavailable', server: rust, hash: '', truncated: false, items: [] } });
          const sym = (name, kind, to, children = []) => ({ name, kind, location: { path: 'src/pot.rs', start: { line: 1, col: 0 }, end: { line: to, col: 0 } }, range: { start: { line: 1, col: 0 }, end: { line: to, col: 0 } }, children });
          __s.fake.Outline = () => ({ value: { state: 'final', server: rust, symbols: [sym('KettleController', 'struct', 400, [sym('pour_into_cup', 'function', 300)])] } });
          await __s.api('SetTrust', true); await __s.until(() => __cr.lsp().trusted, 'trust'); await __cr.open('src/pot.rs', 'name'); await __s.until(() => __cr.overlays().crumbs.length === 2, 'the symbols'); document.querySelector('.code .cm-content').focus(); __cr.place('hot'); return true""")
        s.wait("the same letters", "__cr.shell().names === '같은 글자 160곳 (이름만 같을 수 있음)'")
        s.ev("the bar", f"await __s.sleep(200); return {BAR}", "one")
        s.snap(f"97-bar-{size}.png")
        s.ev("beside the side pane", f"await __cr.beside('src/lid.py', 81); await __s.sleep(300); return {BAR}", "two")
        s.snap(f"98-bar-side-{size}.png")
        s.ev("a long word on the errors", f"await __cr.open('src/cup.rs', 'name'); __cr.place('hot'); await __s.until(() => __cr.shell().verdict.includes('Cargo.toml'), 'missing'); await __s.sleep(300); return {BAR}", "long")
        s.snap(f"99-bar-long-{size}.png")
        # all that can be told at once: errors in long words, a file that is not UTF-8, authors that are not known, a server with a word to say
        s.ev("a full bar", f"""
          const hash = (await __s.api('ReadFile', 'src/bad.rs')).hash, p = (line, more) => ({{ path: 'src/bad.rs', start: {{ line, col: 0 }}, end: {{ line, col: 2 }}, severity: 'error', message: 'made up', ...more }});
          const items = [...Array(120).fill(p(1)), ...Array(340).fill(p(2, {{ severity: 'warning' }})), ...Array(12).fill(p(3, {{ missingModule: true }}))];
          __s.fake.Problems = () => ({{ value: {{ state: 'running', tool: 'cargo check', whole: false, checkedAt: Date.now(), tookMs: 1200, stale: false, manual: false, file: 'checked', hash, errors: 120, warnings: 340, items, truncated: false }} }});
          const rust = {{ lang: 'rust', server: 'rust-analyzer', state: 'indexing', message: 'made up', restarts: 0, gen: 0 }}; __s.fake.Languages = () => ({{ value: [rust] }}); __s.fake.WatchFile = () => ({{ value: {{ state: 'final', server: rust }} }});
          __s.fake.LastAuthors = () => ({{ value: {{ state: 'failed', items: [], hash, reason: 'git 이력을 읽지 못해 마지막 작성자를 표시하지 않습니다: 얕은 저장소입니다' }} }});
          for (const on of [false, true]) await __s.api('SetTrust', on); await __s.until(() => __cr.lsp().trusted && document.querySelector('.status .lang').textContent.includes('⚠'), 'the word of the server');
          await __cr.open('src/bad.rs', 'name'); __cr.place('hot'); await __s.until(() => __cr.shell().verdict.includes('다시 검사 중'), 'errors'); await __s.sleep(500); return {BAR}""", "full")
        s.snap(f"99-bar-full-{size}.png")
        return run(f"bar-{size}", s, out / "narrow", f"data-bar-{size}", size=size)
    with ThreadPoolExecutor(3) as pool:
        bars = dict(zip(SIZES, pool.map(bar, SIZES)))
    for size, got in bars.items():
        for k, b in got.items():
            w = int(size.split("x")[0])
            check(b["path"] and b["path"]["width"] >= (100 if w >= 660 else 48), f"{size} {k}: the path has {b['path']}")
            check(b["verdict"] and (b["verdict"]["whole"] or k in ("long", "full") and w < 1400), f"{size} {k}: the errors: {b['verdict']}")
            check(b["lang"] and b["lang"]["whole"], f"{size} {k}: past the edge: {b['lang']}")
            for e in ("utf", "note"):  # their words are on the pointer
                check((b[e] and b[e]["seen"] and b[e]["width"] >= 11) or k != "full", f"{size} {k}: past the edge: {e} {b[e]}")
            check(w < 800 or b["names"], f"{size} {k}: there is room for the same names")
            if w >= 1280 and k in ("one", "two"):
                check(b["path"]["whole"] and b["names"]["whole"], f"{size} {k}: cut: {b['path']} {b['names']}")
            if b["font"]:
                check(b["font"]["warn"] or w >= 1600, f"{size} {k}: the font takes the room: {b['font']}")
            elif w >= 1920:
                check(False, f"{size} {k}: there is room for the font")
    return {"said": [wide, tight], "bars": bars}


SIZES = ["1920x1080", "1280x860", "1100x700", "900x600", "800x600", "760x600", "700x600", "640x600", "600x600", "480x600"]


def folder(name: str) -> Path:
    repo = out / name
    fixture.make(repo)
    return repo


RUNS = [keys, tabs, side, lines, places, gone, sizes, pictures, outside, server, menu, late, together, narrow]
with ThreadPoolExecutor(3) as pool:
    jobs = {f.__name__: pool.submit(f) for f in RUNS if not only or f.__name__ in only}
    saved = {}
    for n, j in jobs.items():
        try:
            saved[n] = j.result()
        except Exception as e:  # noqa: BLE001 - the others are still to be told of
            check(False, f"{n}: {type(e).__name__} {e}")
print(json.dumps(saved, ensure_ascii=False, indent=1))
sys.exit(1 if bad else 0)

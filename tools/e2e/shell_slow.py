"""Run by tools/e2e/shell.sh <out>/slow: a start where the disk of the last folder is asleep.

The core is built with a disk that can be made to wait (-overlay), as the
harness of a folder of its own. The sources are not touched.
"""
import json
import re
import subprocess
import sys
from pathlib import Path

import shell_fixture as fixture
from changes_lib import SCREEN, Steps, bad, check, out, root, run

SLOW = """package core

import (
	"os"
	"path/filepath"
	"strconv"
	"time"
)

var began = time.Now()

func after(env string) {
	ms, _ := strconv.Atoi(os.Getenv(env))
	time.Sleep(time.Until(began.Add(time.Duration(ms) * time.Millisecond)))
}

// onDisk is ask, with the disk of a folder named slowvol asleep until SLOW_DISK ms after the start.
func onDisk[T any](ask func(string) (T, error)) func(string) (T, error) {
	return func(p string) (T, error) {
		if filepath.Base(p) == "slowvol" {
			after("SLOW_DISK")
		}
		return ask(p)
	}
}
"""


def slow_core():
    ov = out / "overlay"
    ov.mkdir()
    replace, n = {str(root / "internal/core/slow.go"): str(ov / "slow.go")}, 0
    (ov / "slow.go").write_text(SLOW)
    for f in sorted((root / "internal/core").glob("*.go")):
        if f.name.endswith("_test.go"):
            continue
        text, k = re.subn(r"\b(os\.Stat|filepath\.EvalSymlinks)\(|\b(repo\.Open)\b(?!R)", lambda m: f"onDisk({m[1]})(" if m[1] else f"onDisk({m[2]})", f.read_text())
        head = "func (c *Core) ChatPanel() settings.ChatPanel {\n"  # the last thing but one that a start asks before it opens a folder
        if head in text:
            text, k = text.replace(head, head + '\tafter("SLOW_START")\n'), k + 100
        if k:
            (ov / f.name).write_text(text)
            replace[str(f)] = str(ov / f.name)
            n += k
    check(n >= 103, f"the slow core: {n} places")
    (ov / "overlay.json").write_text(json.dumps({"Replace": replace}))
    subprocess.run(["go", "build", "-overlay", ov / "overlay.json", "-o", out / "harness", "./tools/harness"], cwd=root, check=True)


def slow():
    """The last folder is on a drive that sleeps, or never answers: the window is there all the same, and a folder the user picks is not pushed out."""
    slow_core()
    lazy, other = out / "folders/slowvol", out / "folders/other"
    for f in (lazy, other):
        fixture.make(f)
    kept = {"recentRepos": [str(lazy), str(other)]}
    recents = lambda data: [Path(p).name for p in json.loads((out / data / "settings.json").read_text())["recentRepos"]]
    WAITS = "document.querySelector('[data-testid=reopening]')?.textContent.includes('slowvol')"
    OTHER = "[...document.querySelectorAll('.recent button')].find((b) => b.title.endsWith('/other'))"
    ASKED = "performance.getEntriesByType('resource').filter((e) => e.name.endsWith('/api/OpenRepo')).length"  # the ones that were answered

    def begin_slow(what: str, most: int) -> Steps:
        s = Steps()
        s.wait("the page", "window.__cr")
        s.wait("what the start waits for", what, most)
        return s

    def read(s: Steps):
        s.ev("helpers", SCREEN)
        s.ev("another folder is picked", f"__s.press({OTHER}); return true")
        s.wait("it is open", "__cr.state().repo === 'other' && __cr.state().listing > 0", 2500)
        s.ev("reading", "await __cr.open('src/pot.rs', 'name'); await __s.sleep(200); __cr.scrollTo(100); await __s.sleep(200); return true")
    HERE = "return [__cr.state().repo, __cr.state().path, __cr.state().line, __s.tabs(), (await __s.api('CurrentRepo')).name, __s.notice()]"
    want = ["other", "src/pot.rs", 100, "src/pot.rs", "other", ""]

    # it wakes up after another folder was picked
    s = begin_slow(WAITS, 1500)
    s.wait("the folders to pick from, the sleeping one too", f"{OTHER} && document.querySelectorAll('.recent button').length === 2", 1500)
    s.snap("90-asleep.png")
    read(s)
    s.ev("still asleep", f"__s.is({ASKED}, 1, 'answered'); return true")
    s.wait("it woke up", f"{ASKED} === 2", 20000)
    s.append({"sleep": 600})
    s.ev("nothing of it is seen", HERE, "late")
    s.append({"label": "the file on screen changes", "sh": f"python3 -c \"p='{other}/src/pot.rs'; t=open(p).read(); open(p,'w').write('// new first line\\n'+t)\""})
    s.wait("it is still watched", "__cr.lineText(1) === '// new first line'")
    late = run("slow-wakes", s, None, "data-slow-wakes", settings=kept, env={"SLOW_DISK": "7000"}).get("late")
    check(late == want, f"pushed out by the folder of the last time: {late}")
    check(recents("data-slow-wakes") == ["other", "slowvol"], f"the next start would open {recents('data-slow-wakes')}")

    # with nothing else picked it comes in the end (the control: it would have pushed the other one out)
    s = begin_slow(WAITS, 1500)
    s.wait("it comes", "__cr.state().repo === 'slowvol' && __cr.state().listing > 0", 10000)
    run("slow-comes", s, None, "data-slow-comes", settings=kept, env={"SLOW_DISK": "3000"})

    # what was picked instead cannot be opened: the one of the last time is waited for again, and that is said
    short, short_gone = out / "folders/short", out / "folders/short-gone"
    fixture.make(short)
    SHORT = OTHER.replace("/other", "/short")
    s = begin_slow(f"{WAITS} && {SHORT}", 1500)
    s.append({"label": "it goes", "sh": f"python3 -c \"import os; os.rename('{short}', '{short_gone}')\""})
    s.ev("helpers", SCREEN)
    s.ev("it is picked", f"__s.press({SHORT}); await __s.until(() => document.querySelector('.panel .error'), 'error'); return [document.querySelector('.panel .error').textContent, !!({WAITS})]", "failed")
    s.snap("91-failed.png")
    s.wait("the other one comes", "__cr.state().repo === 'slowvol' && __cr.state().listing > 0", 10000)
    failed = run("slow-failed", s, None, "data-slow-failed", settings={"recentRepos": [str(lazy), str(short)]}, env={"SLOW_DISK": "5000"}).get("failed")
    check(failed == [f"열지 못했습니다: {short} (폴더가 없습니다)", True], f"nothing tells that the last folder is still to come: {failed}")

    # it never answers: the app is ended, and the next start leaves it alone, once
    mark = out / "data-slow-dead/places/opening"
    dead = {"settings": kept, "env": {"SLOW_DISK": "900000"}}
    run("slow-dead", begin_slow(f"{WAITS} && {OTHER}", 1500), None, "data-slow-dead", **dead)
    check(mark.exists() and mark.read_text() == str(lazy), "the folder that never answers is not written down")
    s = begin_slow("document.body.dataset.ready === '1'", 3000)
    s.wait("the recent folders", "document.querySelectorAll('.recent button').length === 2", 1500)
    s.ev("nothing is being opened", f"return [__cr.state().repo, !!({WAITS})]", "second")
    second = run("slow-second", s, None, "data-slow-dead", **dead).get("second")
    check(second == [None, False], f"the second start: {second}")
    run("slow-third", begin_slow(WAITS, 1500), None, "data-slow-dead", **dead)

    # picked before the start got as far as opening the last one
    s = begin_slow(OTHER, 1500)
    read(s)
    s.ev("the start is not there yet", "__s.is(document.body.dataset.ready ?? null, null, 'ready'); return true")
    s.wait("the start is over", "document.body.dataset.ready === '1'", 10000)
    s.append({"sleep": 500})
    s.ev("what was picked is there, and was opened once", f"return [...await (async () => {{ {HERE} }})(), {ASKED}]", "early")
    early = run("slow-start", s, None, "data-slow-start", settings=kept, env={"SLOW_START": "6000"}).get("early")
    check(early == [*want, 1], f"pushed out by the start: {early}")
    return {"late": late, "failed": failed, "second": second, "early": early}


try:
    print(json.dumps(slow(), ensure_ascii=False, indent=1))
except Exception as e:  # noqa: BLE001 - said like the others
    check(False, f"slow: {type(e).__name__} {e}")
sys.exit(1 if bad else 0)

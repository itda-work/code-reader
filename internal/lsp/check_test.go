package lsp

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/watch"
)

// checkFixture is an opened, trusted folder in which cargo check runs with short
// pauses. There is no rust-analyzer: a check does not need one.
type checkFixture struct {
	*fixture
	cargo, rustc string
	cargoHome    string
	interval     time.Duration // of looking at the disk, 0: 50 ms

	mu    sync.Mutex
	moved int // events
}

func needCargo(t testing.TB) (cargo, rustc string) {
	t.Helper()
	f := Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin:/usr/bin", Only: true}
	cargo, ok := f.Look("cargo")
	rustc, ok2 := f.Look("rustc")
	if !ok || !ok2 || IsRustupProxy(cargo) || IsRustupProxy(rustc) {
		t.Skip("no cargo and rustc outside rustup on this machine")
	}
	return cargo, rustc
}

func crate(name, more string) string {
	return "[package]\nname = \"" + name + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n" + more
}

// newCheck writes files (names may lead out of the folder with ../) and makes
// their lock files, in the folders of locks, with a home of its own.
func newCheck(t *testing.T, files map[string]string, locks ...string) *checkFixture {
	t.Helper()
	cargo, rustc := needCargo(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CARGO_HOME", filepath.Join(home, "cargo"))
	c := &checkFixture{fixture: newFixture(t, files, true), cargo: cargo, rustc: rustc, cargoHome: filepath.Join(home, "cargo")}
	for _, d := range locks {
		cmd := exec.Command(cargo, "generate-lockfile", "--offline")
		cmd.Dir = filepath.Join(c.root, d)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("lock file: %v %s", err, out)
		}
	}
	c.remake(t, nil)
	return c
}

// remake makes the manager again with the programs of finder.
func (c *checkFixture) remake(t *testing.T, finder *Finder) {
	t.Helper()
	c.m.Close()
	if finder == nil {
		finder = &Finder{PathEnv: filepath.Dir(c.cargo), Only: true}
	}
	c.m = NewManager(Options{Repo: c.repo, Trust: c.trust, CacheDir: filepath.Join(c.data, "cache"), Finder: finder, Interval: cmp.Or(c.interval, 50*time.Millisecond),
		Servers: map[string]settings.LanguageServer{"rust": {Command: "/nonexistent/rust-analyzer"}},
		OnProblems: func(ProblemsMoved) {
			c.mu.Lock()
			c.moved++
			c.mu.Unlock()
		}})
	c.m.probs.check.t = checkTimes{quiet: 150 * time.Millisecond, far: 50 * time.Millisecond, gap: 100 * time.Millisecond, slow: time.Minute, limit: 2 * time.Minute}
}

func (c *checkFixture) running() bool {
	k := &c.m.probs.check
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.run != nil
}

// check has one check made and returns when it has ended.
func (c *checkFixture) check(t *testing.T) *checkRun {
	t.Helper()
	before := c.m.probs.check.finished()
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Minute, "the check", func() bool { r := c.m.probs.check.finished(); return r != before && r != nil && !c.running() })
	return c.m.probs.check.finished()
}

func (c *checkFixture) of(rel string) ProblemAnswer { return c.m.Problems(context.Background(), rel) }

// brief is the part of an answer from which the screen makes its words.
func brief(a ProblemAnswer) string {
	s := fmt.Sprintf("%s whole=%v file=%s stale=%v errors=%d warnings=%d", a.State, a.Whole, a.File, a.Stale, a.Errors, a.Warnings)
	if a.Reason != "" {
		s += " | " + a.Reason
	}
	if a.FileReason != "" {
		s += " | file: " + a.FileReason
	}
	return s
}

// saysNothingWrong is the one thing that must not be said without ground: the
// screen writes "cargo check 통과" (frontend/src/lib/problems.ts).
func saysNothingWrong(a ProblemAnswer) bool {
	return a.State == CheckDone && a.File == CoverChecked && len(a.Items) == 0 && a.Errors == 0
}

// want is what an answer must have; reason is a part of Reason, file one of FileReason.
type want struct {
	state        CheckState
	whole        bool
	file         Coverage
	errors       int
	reason, why  string
	mayBeAllGood bool
}

func (w want) check(t *testing.T, rel string, a ProblemAnswer) {
	t.Helper()
	t.Logf("%-24s %s", rel, brief(a))
	if a.State != w.state || a.Whole != w.whole || a.File != w.file || a.Errors != w.errors || !strings.Contains(a.Reason, w.reason) || !strings.Contains(a.FileReason, w.why) ||
		(w.reason == "") != (a.Reason == "") || (w.why == "") != (a.FileReason == "") {
		t.Errorf("%s: want %+v", rel, w)
	}
	if saysNothingWrong(a) != w.mayBeAllGood {
		t.Errorf("%s: says that nothing is wrong: %v", rel, !w.mayBeAllGood)
	}
	if a.Tool != checkTool || a.Items == nil || a.Stale || a.CheckedAt == 0 {
		t.Errorf("%s: %+v", rel, a)
	}
}

// two members, of which the second needs the first
func pair(more map[string]string) map[string]string {
	files := map[string]string{
		"Cargo.toml":      "[workspace]\nresolver = \"2\"\nmembers = [\"one\", \"two\"]\n",
		"one/Cargo.toml":  crate("one", ""),
		"one/src/lib.rs":  "pub fn f() -> u32 { 1 }\n",
		"two/Cargo.toml":  crate("two", "[dependencies]\none = { path = \"../one\" }\n"),
		"two/src/lib.rs":  "pub mod side;\npub fn g() -> u32 { one::f() }\n",
		"two/src/side.rs": "pub fn h() -> u32 { 2 }\n",
	}
	for k, v := range more {
		files[k] = v
	}
	return files
}

const (
	pass       = "" // no reason
	inCrate    = "끝까지 컴파일되지 않아"
	noCrate    = "어디에도 들어 있지 않은"
	otherCrate = "다른 crate는 끝까지 보지 못했습니다"
)

// Every way a check can end without a word about the code. All but the first
// have an empty list, like the first: the control is that nothing else in it
// tells them apart, and the test is that the answer does.
func TestCheckNeverSaysCleanWithoutGround(t *testing.T) {
	good := want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}
	spared := want{state: CheckDone, file: CoverChecked, reason: otherCrate, mayBeAllGood: true}
	for _, tc := range []struct {
		name   string
		files  map[string]string
		nolock bool
		before func(t *testing.T, c *checkFixture)
		want   map[string]want
		folder want
	}{
		{name: "passes", files: pair(map[string]string{
			"one/build.rs": "fn main() {}\n", "one/src/main.rs": "fn main() {}\n", "one/tests/it.rs": "#[test]\nfn t() {}\n", "one/examples/ex.rs": "fn main() {}\n",
			"one/src/lost.rs": "pub fn f() -> u32 { \"x\" }\n", // no mod names it
			"one/src/text.rs": "not rust", "two/src/lib.rs": "pub mod side;\npub const T: &str = include_str!(\"../../one/src/text.rs\");\npub fn g() -> u32 { one::f() }\n",
			"two/examples/needs.rs": "fn main() { nope }\n", "two/Cargo.toml": crate("two", "[dependencies]\none = { path = \"../one\" }\n[features]\nmore = []\n[[example]]\nname = \"needs\"\nrequired-features = [\"more\"]\n"),
		}), want: map[string]want{
			"one/src/lib.rs": good, "two/src/side.rs": good, "one/build.rs": good, "one/src/main.rs": good, "one/tests/it.rs": good, "one/examples/ex.rs": good,
			"one/src/lost.rs":       {state: CheckDone, whole: true, file: CoverNone, why: noCrate},
			"two/examples/needs.rs": {state: CheckDone, whole: true, file: CoverNone, why: noCrate},
			"one/src/text.rs":       {state: CheckDone, whole: true, file: CoverPartial, why: "include_str!"},
		}, folder: good},
		{name: "no lock file", files: pair(nil), nolock: true, want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverNone, reason: "Cargo.lock이 없습니다", why: "이 파일까지 가지 못했습니다"},
		}, folder: want{state: CheckFailed, file: CoverNone, reason: "Cargo.lock이 없습니다"}},
		{name: "lock file out of date", files: pair(nil), before: func(t *testing.T, c *checkFixture) {
			writeFiles(t, c.root, map[string]string{"one/Cargo.toml": strings.Replace(crate("one", ""), "0.1.0", "0.2.0", 1)})
		}, want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverNone, reason: "Cargo.toml과 맞지 않습니다", why: "이 파일까지 가지 못했습니다"},
		}, folder: want{state: CheckFailed, file: CoverNone, reason: "맞지 않습니다"}},
		{name: "a dependency that is not here", files: pair(nil), before: func(t *testing.T, c *checkFixture) {
			writeFiles(t, c.root, map[string]string{"one/Cargo.toml": crate("one", "[dependencies]\nnot-here = \"1\"\n")})
		}, want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverNone, reason: "의존성이 이 기기에 없습니다", why: "이 파일까지 가지 못했습니다"},
		}, folder: want{state: CheckFailed, file: CoverNone, reason: "cargo fetch"}},
		{name: "Cargo.toml does not parse", files: pair(nil), before: func(t *testing.T, c *checkFixture) {
			writeFiles(t, c.root, map[string]string{"one/Cargo.toml": "[package\n"})
		}, want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverNone, reason: "unclosed table", why: "이 파일까지 가지 못했습니다"},
		}, folder: want{state: CheckFailed, file: CoverNone, reason: "unclosed table"}},
		{name: "the compiler dies", files: pair(nil), before: func(t *testing.T, c *checkFixture) {
			// it stands for one that is killed for lack of memory
			c.withRustc(t, "case \"$*\" in *\"--crate-name two\"*) kill -9 $$;; esac\n")
		}, want: map[string]want{
			"one/src/lib.rs":  spared,
			"two/src/lib.rs":  {state: CheckFailed, file: CoverPartial, reason: "two: 컴파일러가 도중에 죽었습니다 (signal: 9", why: inCrate},
			"two/src/side.rs": {state: CheckFailed, file: CoverPartial, reason: "도중에 죽었습니다", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "도중에 죽었습니다", why: "crate가 있습니다"}},
		{name: "the compiler dies over the tests only", files: pair(map[string]string{
			// "test = false" does not keep --all-targets from compiling them
			"two/Cargo.toml": crate("two", "[lib]\ntest = false\n[dependencies]\none = { path = \"../one\" }\n"),
		}), before: func(t *testing.T, c *checkFixture) {
			c.withRustc(t, "case \"$*\" in *\"--crate-name two\"*--test*) kill -9 $$;; esac\n")
		}, want: map[string]want{
			"one/src/lib.rs": spared,
			"two/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "two: 컴파일러가 도중에 죽었습니다", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "도중에 죽었습니다", why: "crate가 있습니다"}},
		{name: "the compiler dies over a feature", files: pair(map[string]string{
			// one is compiled a third time, for the build script of two
			"one/Cargo.toml": crate("one", "[features]\nmore = []\n"),
			"two/Cargo.toml": crate("two", "[dependencies]\none = { path = \"../one\" }\n[build-dependencies]\none = { path = \"../one\", features = [\"more\"] }\n"),
			"two/build.rs":   "fn main() { one::f(); }\n",
		}), before: func(t *testing.T, c *checkFixture) {
			c.withRustc(t, "case \"$*\" in *\"--crate-name one\"*'feature=\"more\"'*) kill -9 $$;; esac\n")
		}, want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "one: 컴파일러가 도중에 죽었습니다", why: inCrate},
			"two/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "one: 컴파일러가 도중에 죽었습니다", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "도중에 죽었습니다", why: "crate가 있습니다"}},
		{name: "does not link", files: pair(map[string]string{
			"Cargo.toml":     "[workspace]\nresolver = \"2\"\nmembers = [\"one\", \"two\", \"mac\"]\n",
			"mac/Cargo.toml": crate("mac", "[lib]\nproc-macro = true\n"),
			"mac/src/lib.rs": "#[link(name = \"no_such_library_here\")]\nextern \"C\" { fn nothing() -> i32; }\n#[proc_macro]\npub fn m(t: proc_macro::TokenStream) -> proc_macro::TokenStream { if unsafe { nothing() } == 3 { return Default::default(); } t }\n",
			"two/Cargo.toml": crate("two", "[dependencies]\none = { path = \"../one\" }\nmac = { path = \"../mac\" }\n"),
		}), want: map[string]want{
			"one/src/lib.rs": spared,
			"mac/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "mac: linking with `cc` failed", why: inCrate},
			"two/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "mac: linking with `cc` failed", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "linking with", why: "crate가 있습니다"}},
		{name: "a build script fails", files: pair(map[string]string{"two/build.rs": "fn main() { panic!(\"missing C library\"); }\n"}), want: map[string]want{
			"one/src/lib.rs": spared,
			"two/build.rs":   {state: CheckFailed, file: CoverPartial, reason: "two: 빌드 스크립트", why: inCrate}, // passed, but in a crate that is not known
			"two/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "two: 빌드 스크립트가 실패했습니다. missing C library", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "missing C library", why: "crate가 있습니다"}},
		{name: "what the tests need fails", files: pair(map[string]string{
			// one passes, its tests are never begun, and rustc has nothing to say of that
			"one/Cargo.toml": crate("one", "[lib]\ntest = false\n[dev-dependencies]\ntwo = { path = \"../two\" }\n"), "two/Cargo.toml": crate("two", ""),
			"two/build.rs": "fn main() { panic!(\"no\"); }\n", "two/src/lib.rs": "pub mod side;\n",
			"one/src/lib.rs": "pub fn f() -> u32 { 1 }\n#[cfg(test)]\nmod tests { fn t() -> u32 { \"x\" } }\n",
		}), want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "two: 빌드 스크립트", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "two: 빌드 스크립트", why: "crate가 있습니다"}},
		{name: "it takes too long", files: pair(map[string]string{"two/build.rs": "fn main() { std::thread::sleep(std::time::Duration::from_secs(60)); }\n"}), before: func(t *testing.T, c *checkFixture) {
			c.m.probs.check.t.limit = 4 * time.Second
		}, want: map[string]want{
			"one/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "4s 안에 끝나지 않아", why: inCrate},
			"two/src/lib.rs": {state: CheckFailed, file: CoverPartial, reason: "4s 안에 끝나지 않아", why: inCrate},
		}, folder: want{state: CheckFailed, file: CoverPartial, reason: "4s 안에 끝나지 않아", why: "crate가 있습니다"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locks := []string{"."}
			if tc.nolock {
				locks = nil
			}
			c := newCheck(t, tc.files, locks...)
			if tc.before != nil {
				tc.before(t, c)
			}
			r := c.check(t)
			for _, j := range r.jobs { // control
				if len(j.items) != 0 {
					t.Errorf("the case is no use, there is something in the list: %v", j.items)
				}
			}
			for _, rel := range slices.Sorted(mapKeys(tc.want)) {
				tc.want[rel].check(t, rel, c.of(rel))
			}
			tc.folder.check(t, "(folder)", c.m.FolderProblems(context.Background(), Rust))
			if tc.nolock {
				if _, err := os.Stat(filepath.Join(c.root, "Cargo.lock")); err == nil {
					t.Error("a lock file was made")
				}
			}
		})
	}
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// withRustc puts a rustc first that runs the lines before before the real one.
func (c *checkFixture) withRustc(t *testing.T, before string) {
	t.Helper()
	bin := filepath.Join(filepath.Dir(c.root), "bin")
	shScript(t, filepath.Join(bin, "rustc"), before+"exec '"+c.rustc+"' \"$@\"\n")
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.cargo), Only: true})
}

func shScript(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Errors in one crate: where they are, and what is said of the files around them.
func TestCheckFindsErrors(t *testing.T) {
	c := newCheck(t, pair(map[string]string{
		"two/src/lib.rs":   "pub mod side;\npub mod other;\nmacro_rules! bad { () => { let _x: u32 = \"m\"; } }\npub fn g() { bad!(); }\n",
		"two/src/side.rs":  "pub fn h() -> u32 {\n    let _s = \"🦀🦀 글자\"; let n: u32 = \"x\"; n\n}\n",
		"two/src/other.rs": "pub fn o() {}\n",
		// one's library and main.rs share util.rs; only main.rs has an error
		"one/src/lib.rs": "mod util;\npub mod alone;\npub fn f() -> u32 { util::u() }\n", "one/src/util.rs": "pub fn u() -> u32 { 1 }\n", "one/src/alone.rs": "",
		"one/src/main.rs": "mod util;\nfn main() { let _: () = util::u(); }\n",
	}), ".")
	c.check(t)
	a := c.of("two/src/side.rs")
	t.Log(brief(a))
	if a.State != CheckDone || a.Whole || a.File != CoverPartial || a.Errors != 1 || a.Reason != "" {
		t.Errorf("%+v", a)
	}
	// 41: after two emoji, each two units
	if p := a.Items[0]; p.Path != "two/src/side.rs" || p.Start != (Position{2, 37}) || p.End != (Position{2, 40}) || p.Code != "E0308" || p.Severity != "error" ||
		p.Message != "mismatched types\nexpected `u32`, found `&str`" {
		t.Errorf("%+v", p)
	}
	a = c.of("two/src/lib.rs")
	t.Log(brief(a))
	if len(a.Items) == 0 || a.Items[0].Start.Line != 3 && a.Items[0].Start.Line != 4 {
		t.Errorf("an error in a macro: %+v", a)
	}
	if a := c.of("one/src/util.rs"); saysNothingWrong(a) || a.File != CoverPartial {
		t.Errorf("a file of a target that failed: %s", brief(a))
	}
	if a := c.of("one/src/alone.rs"); !saysNothingWrong(a) {
		t.Errorf("a file only in what passed: %s", brief(a))
	}
	f := c.m.FolderProblems(context.Background(), Rust)
	t.Log(brief(f))
	if f.State != CheckDone || f.Whole || f.File != CoverPartial || f.Errors != 3 || len(f.Items) != f.Errors+f.Warnings {
		t.Errorf("%s %+v", brief(f), f.Items)
	}

	// An error in one file keeps rustc from the one in another: there is one in
	// other.rs, and the list for it is empty.
	hidden := map[string]string{"two/src/other.rs": "pub fn o() -> u32 { \"x\" }\n", "two/src/lib.rs": "pub mod side;\npub mod other;\npub fn u() { let unused = 1; }\n"}
	hidden["two/src/side.rs"] = "pub fn h() {\n"
	writeFiles(t, c.root, hidden)
	c.check(t)
	want{state: CheckDone, file: CoverPartial, errors: 1, why: inCrate}.check(t, "two/src/side.rs", c.of("two/src/side.rs"))
	want{state: CheckDone, file: CoverPartial, why: inCrate}.check(t, "two/src/other.rs", c.of("two/src/other.rs"))
	writeFiles(t, c.root, map[string]string{"two/src/side.rs": "pub fn h() {}\n"}) // control: it is there
	c.check(t)
	want{state: CheckDone, file: CoverPartial, errors: 1, why: inCrate}.check(t, "two/src/other.rs", c.of("two/src/other.rs"))
	writeFiles(t, c.root, map[string]string{"two/src/other.rs": "pub fn o() {}\n"})
	c.check(t)
	if a := c.of("two/src/lib.rs"); a.Errors != 0 || a.Warnings != 1 || !a.Items[0].Unused || a.File != CoverChecked || a.State != CheckDone {
		t.Errorf("%s %+v", brief(a), a.Items)
	}
}

// rustc does not count a byte order mark; the text on screen has it.
func TestCheckAfterByteOrderMark(t *testing.T) {
	c := newCheck(t, map[string]string{"Cargo.toml": crate("p", ""), "src/lib.rs": "\ufeffpub const N: u32 = \"x\";\npub const M: u32 = \"y\";\n"}, ".")
	c.check(t)
	a := c.of("src/lib.rs")
	if len(a.Items) != 2 {
		t.Fatalf("%+v", a)
	}
	for i, text := range []string{`"x"`, `"y"`} {
		at := c.posOf(t, "src/lib.rs", text, 0)
		if p := a.Items[i]; p.Start != at || p.End != (Position{at.Line, at.Col + 3}) {
			t.Errorf("%s is at %+v, not %+v-%+v", text, at, p.Start, p.End)
		}
	}
}

// A file that does not parse, and one in it that is then never read.
func TestCheckSyntaxError(t *testing.T) {
	c := newCheck(t, pair(map[string]string{"two/src/side.rs": "pub fn h() -> u32 {\n"}), ".")
	c.check(t)
	want{state: CheckDone, file: CoverPartial, errors: 1, why: inCrate}.check(t, "two/src/side.rs", c.of("two/src/side.rs"))
	want{state: CheckDone, file: CoverPartial, why: inCrate}.check(t, "two/src/lib.rs", c.of("two/src/lib.rs"))
	want{state: CheckDone, file: CoverChecked, mayBeAllGood: true}.check(t, "one/src/lib.rs", c.of("one/src/lib.rs"))
}

// Changed while cargo runs: the result is one of an unknown text. It is said to
// be old, and another check follows.
func TestCheckChangedWhileRunning(t *testing.T) {
	c := newCheck(t, pair(map[string]string{"two/build.rs": "fn main() { std::thread::sleep(std::time::Duration::from_millis(700)); }\n"}), ".")
	c.m.SetProblems(settings.ProblemsManual) // nothing follows by itself
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "cargo to run", func() bool {
		return len(globDeps(filepath.Join(c.m.checkCache(), "target/debug/deps"), "one", time.Time{})) > 0
	})
	if a := c.of("two/src/side.rs"); a.State != CheckRunning || a.CheckedAt != 0 || a.File != CoverNone || saysNothingWrong(a) {
		t.Errorf("running for the first time: %s", brief(a))
	}
	writeFiles(t, c.root, map[string]string{"two/src/side.rs": "pub fn h() -> u32 { \"x\" }\n"})
	waitFor(t, time.Minute, "the end of the first", func() bool { return c.m.probs.check.ran() })
	for _, rel := range []string{"two/src/side.rs", "one/src/lib.rs"} {
		a := c.of(rel)
		t.Log(rel, brief(a))
		if !a.Stale {
			t.Errorf("%s: not said to be old", rel)
		}
	}
	// asked again while it runs: one more, for the text that came meanwhile
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "cargo to run", c.running)
	time.Sleep(300 * time.Millisecond)
	writeFiles(t, c.root, map[string]string{"two/src/side.rs": "pub fn h() -> u32 { \"y\" }\n"})
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	waitFor(t, time.Minute, "the check that was asked for", func() bool { a := c.of("two/src/side.rs"); return a.State == CheckDone && !a.Stale && a.Errors == 1 })
	writeFiles(t, c.root, map[string]string{"two/src/side.rs": "pub fn h() -> u32 { \"z\" }\n"})
	c.m.SetProblems(settings.ProblemsAuto)
	waitFor(t, time.Minute, "the next check, by itself", func() bool { a := c.of("two/src/side.rs"); return a.State == CheckDone && !a.Stale && a.Errors == 1 })

	// after a check: at once for the file itself, within the interval for others
	writeFiles(t, c.root, map[string]string{"one/src/lib.rs": "pub fn f() -> u32 { 3 }\n"})
	if a := c.of("one/src/lib.rs"); !a.Stale || a.Hash == "" {
		t.Errorf("an old result is not said to be old: %s", brief(a))
	}
	waitFor(t, 5*time.Second, "others to be old", func() bool { return c.of("two/src/side.rs").Stale })
	waitFor(t, time.Minute, "a new check", func() bool { a := c.of("one/src/lib.rs"); return a.State == CheckDone && !a.Stale })
}

// The same without a word from the disk: the check itself looks at what it read.
func TestCheckSeesChangesItself(t *testing.T) {
	c := newCheck(t, pair(map[string]string{"two/build.rs": "fn main() { std::thread::sleep(std::time::Duration::from_millis(700)); }\n"}), ".")
	c.interval = time.Hour
	c.remake(t, nil)
	c.m.SetProblems(settings.ProblemsManual)
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "cargo to run", func() bool {
		return len(globDeps(filepath.Join(c.m.checkCache(), "target/debug/deps"), "one", time.Time{})) > 0
	})
	writeFiles(t, c.root, map[string]string{"two/src/side.rs": "pub fn h() -> u32 { 5 }\n"})
	waitFor(t, time.Minute, "the end", func() bool { return c.m.probs.check.ran() })
	if a := c.of("one/src/lib.rs"); !a.Stale {
		t.Errorf("%s", brief(a))
	}
	c.check(t) // control
	if a := c.of("one/src/lib.rs"); a.Stale {
		t.Errorf("%s", brief(a))
	}
}

// cargo compiles again what is newer than its output. An older file put in the
// place of another is not, and cargo says that the text before it passed. The
// control is cargo's own word on it.
func TestCheckCompilesOlderFiles(t *testing.T) {
	c := newCheck(t, map[string]string{
		"Cargo.toml": crate("p", "[dependencies]\nnear = { path = \"../near\" }\n"), "src/lib.rs": "pub mod side;\npub fn g() -> u32 { near::n() }\n", "src/side.rs": "pub fn h() -> u32 { 2 }\n",
		"../near/Cargo.toml": crate("near", ""), "../near/src/lib.rs": "pub fn n() -> u32 { 1 }\n",
		"kept/bad.rs": "pub fn h() -> u32 { \"x\" }\n", "kept/good.rs": "pub fn h() -> u32 { 3 }\n",
		"kept/near.rs": "pub fn n() -> u32 { \"x\" }\n",
	}, ".")
	c.m.SetProblems(settings.ProblemsManual)
	move := func(from, to string) {
		t.Helper()
		from, to = filepath.Join(c.root, from), filepath.Join(c.root, to)
		old := time.Unix(1_000_000_000, 0)
		if err := os.Chtimes(from, old, old); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	good := want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}
	bad := want{state: CheckDone, file: CoverPartial, errors: 1, why: inCrate}
	c.check(t)
	good.check(t, "src/side.rs", c.of("src/side.rs"))

	move("kept/bad.rs", "src/side.rs")
	cache := c.m.checkCache()
	control := cargoRunner{m: c.m, tools: map[string]string{"cargo": c.cargo, "rustc": c.rustc}, target: filepath.Join(cache, "target")}
	control.env = checkEnv(cache, control.tools)
	if end := control.run(context.Background(), c.root, []string{"check", "--all-targets", "--locked", "--offline"}, func(io.Reader) {}); end.code != 0 {
		t.Errorf("control: cargo sees it by itself: %+v", end)
	}
	c.check(t)
	bad.check(t, "src/side.rs", c.of("src/side.rs"))

	c.remake(t, nil) // the app was closed meanwhile
	c.m.SetProblems(settings.ProblemsManual)
	move("kept/good.rs", "src/side.rs")
	c.check(t)
	good.check(t, "src/side.rs", c.of("src/side.rs"))
	c.m.Close()
	writeFiles(t, c.root, map[string]string{"kept/bad.rs": "pub fn h() -> u32 { \"y\" }\n"})
	move("kept/bad.rs", "src/side.rs")
	c.remake(t, nil)
	c.m.SetProblems(settings.ProblemsManual)
	c.check(t)
	bad.check(t, "src/side.rs", c.of("src/side.rs"))

	// a crate outside the folder and the workspace
	writeFiles(t, c.root, map[string]string{"src/side.rs": "pub fn h() {}\n"})
	c.check(t)
	good.check(t, "src/lib.rs", c.of("src/lib.rs"))
	move("kept/near.rs", "../near/src/lib.rs")
	c.check(t)
	want{state: CheckFailed, file: CoverPartial, reason: "near: mismatched types", why: inCrate}.check(t, "src/lib.rs", c.of("src/lib.rs"))

	// nothing is known of what is in the output folder: a check was cut short
	writeFiles(t, c.root, map[string]string{"../near/src/lib.rs": "pub fn n() -> u32 { 1 }\n", "kept/bad.rs": "pub fn h() -> u32 { \"z\" }\n"})
	c.check(t)
	good.check(t, "src/side.rs", c.of("src/side.rs"))
	if err := os.Remove(control.madeFile(c.root)); err != nil {
		t.Fatal(err)
	}
	move("kept/bad.rs", "src/side.rs")
	c.check(t)
	bad.check(t, "src/side.rs", c.of("src/side.rs"))
}

// slowBuild is a workspace whose check does not end by itself: the build script
// writes its process id and stays, with a child of its own.
func slowBuild(pids string) map[string]string {
	return pair(map[string]string{"two/build.rs": "fn main() {\n    let mut c = std::process::Command::new(\"/bin/sleep\").arg(\"300\").spawn().unwrap();\n" +
		"    std::fs::write(r\"" + pids + "\", format!(\"{} {}\", std::process::id(), c.id())).unwrap();\n    c.wait().unwrap();\n}\n"})
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitPids(t *testing.T, file string) []int {
	t.Helper()
	var a, b int
	waitFor(t, time.Minute, "the build script", func() bool {
		n, _ := fmt.Sscanf(readLog(file), "%d %d", &a, &b)
		return n == 2 && alive(a) && alive(b) // control
	})
	return []int{a, b}
}

func gone(t *testing.T, what string, pids []int) {
	t.Helper()
	waitFor(t, 3*time.Second, what+": processes to be gone", func() bool { return !slices.ContainsFunc(pids, alive) })
}

// Trust taken back, "off" and closing the folder end what runs, all of it.
func TestCheckStops(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "pids")
	c := newCheck(t, slowBuild(pids), ".")
	start := func() []int {
		os.Remove(pids)
		if err := c.m.CheckNow(Rust); err != nil {
			t.Fatal(err)
		}
		return waitPids(t, pids)
	}

	p := start()
	for _, pid := range p {
		if out, _ := exec.Command("ps", "-o", "nice=", "-p", itoa(pid)).Output(); strings.TrimSpace(string(out)) != "10" {
			t.Errorf("not at a low priority: %q", out)
		}
	}
	if err := c.m.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(p, alive) {
		time.Sleep(100 * time.Millisecond) // killed, not yet collected
	}
	gone(t, "trust taken back", p)
	a := c.of("one/src/lib.rs")
	t.Log("trust taken back:", brief(a))
	if a.State != CheckUntrusted || a.File != CoverNone || a.CheckedAt != 0 || len(a.Items) != 0 {
		t.Errorf("%+v", a)
	}
	if err := c.m.CheckNow(Rust); err != ErrNotTrusted {
		t.Errorf("CheckNow without trust: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if c.running() || c.m.probs.check.ran() {
		t.Error("runs or has a result without trust")
	}
	c.m.SetTrust(true)
	if a := c.of("one/src/lib.rs"); a.State != CheckWaiting && a.State != CheckRunning || a.CheckedAt != 0 {
		t.Errorf("trusted again: %s", brief(a))
	}
	c.m.SetProblems(settings.ProblemsOff)

	c.m.SetProblems(settings.ProblemsManual)
	p = start()
	c.m.SetProblems(settings.ProblemsOff)
	gone(t, "off", p)
	if a := c.of("one/src/lib.rs"); a.State != CheckOff || c.m.CheckNow(Rust) == nil || c.running() {
		t.Errorf("off: %s", brief(a))
	}

	c.m.SetProblems(settings.ProblemsAuto)
	p = start()
	c.m.Close()
	gone(t, "closed", p)
	c.of("one/src/lib.rs")
	if c.m.CheckNow(Rust) == nil {
		t.Error("a check in a closed folder")
	}
	time.Sleep(400 * time.Millisecond)
	if c.running() {
		t.Error("runs in a closed folder")
	}
}

// What a build script leaves running goes when cargo has ended.
func TestCheckLeavesNothingBehind(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "pids")
	c := newCheck(t, pair(map[string]string{"two/build.rs": "use std::process::*;\nfn main() {\n    let c = Command::new(\"/bin/sleep\").arg(\"300\").stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).spawn().unwrap();\n" +
		"    std::fs::write(r\"" + pids + "\", format!(\"{} {}\", c.id(), c.id())).unwrap();\n}\n"}), ".")
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	p := waitPids(t, pids)
	waitFor(t, time.Minute, "the end of the check", func() bool { return saysNothingWrong(c.of("two/src/lib.rs")) })
	gone(t, "the check ended", p)
}

// The last lines of a program are read, however late.
func TestSpawnKeepsTheLastLines(t *testing.T) {
	f := newFixture(t, map[string]string{"sub/x": ""}, true)
	p, err := spawnIn(f.trust, f.root, filepath.Join(f.root, "sub"), "/bin/sh", []string{"-c", "echo first; pwd"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	<-p.exited
	time.Sleep(50 * time.Millisecond)
	if b, err := io.ReadAll(p.stdout); err != nil || string(b) != "first\n"+filepath.Join(f.root, "sub")+"\n" {
		t.Errorf("%q %v", b, err)
	}
	if _, err := spawnIn(f.trust, f.root, filepath.Dir(f.root), "/bin/sh", []string{"-c", "true"}, nil, nil); err == nil {
		t.Error("started in a folder that is not opened")
	}
}

// Without trust nothing is started, by whichever way it is asked.
func TestCheckNeedsTrust(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ran")
	c := newCheck(t, pair(nil), ".")
	bin := filepath.Join(filepath.Dir(c.root), "bin")
	shScript(t, filepath.Join(bin, "cargo"), "echo ran >> '"+mark+"'\nexec '"+c.cargo+"' \"$@\"\n")
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.rustc), Only: true})
	c.trust.Set(c.root, false)
	c.of("one/src/lib.rs")
	c.m.FolderProblems(context.Background(), Rust)
	c.m.CheckNow(Rust)
	// past every check but the one in spawn
	r := &checkRun{began: time.Now()}
	r.make(context.Background(), c.m, nil)
	if len(r.jobs) != 1 || r.jobs[0].state != CheckFailed || !strings.Contains(r.jobs[0].reason, "신뢰하지 않아") {
		t.Errorf("%+v", r.jobs)
	}
	time.Sleep(300 * time.Millisecond)
	if s := readLog(mark); s != "" {
		t.Errorf("cargo ran without trust: %q", s)
	}
	c.trust.Set(c.root, true) // control
	c.check(t)
	if readLog(mark) == "" {
		t.Error("control: cargo did not run with trust either")
	}
}

// When a check begins: only after somebody asked, once for one state of the
// files, after they are quiet, and never by itself in a slow folder.
func TestCheckSchedule(t *testing.T) {
	log := filepath.Join(t.TempDir(), "runs")
	c := newCheck(t, pair(nil), ".")
	bin := filepath.Join(filepath.Dir(c.root), "bin")
	shScript(t, filepath.Join(bin, "cargo"), "case \"$1\" in check) echo x >> '"+log+"';; esac\nexec '"+c.cargo+"' \"$@\"\n")
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.rustc), Only: true})
	runs := func() int { return strings.Count(readLog(log), "x") }
	k := &c.m.probs.check
	ready := func() bool { a := c.of("one/src/lib.rs"); return a.State == CheckDone && !a.Stale }

	time.Sleep(500 * time.Millisecond)
	if runs() != 0 {
		t.Fatal("ran though nobody asked")
	}
	waitFor(t, time.Minute, "the first check", ready)
	for range 20 {
		c.of("two/src/lib.rs")
		time.Sleep(20 * time.Millisecond)
	}
	if n := runs(); n != 1 {
		t.Fatalf("%d checks though nothing changed", n)
	}

	// a change, and nobody asks
	writeFiles(t, c.root, map[string]string{"one/src/lib.rs": "pub fn f() -> u32 { 2 }\n"})
	time.Sleep(600 * time.Millisecond)
	if n := runs(); n != 1 {
		t.Fatalf("%d: ran though nobody asked", n)
	}
	// it keeps changing: not before it is quiet
	k.t.quiet = 700 * time.Millisecond
	for i := range 12 {
		writeFiles(t, c.root, map[string]string{"one/src/lib.rs": fmt.Sprintf("pub fn f() -> u32 { %d }\n", i+10)})
		c.of("one/src/lib.rs")
		time.Sleep(100 * time.Millisecond)
	}
	if n := runs(); n != 1 {
		t.Fatalf("%d: ran while the files were changing", n)
	}
	waitFor(t, time.Minute, "the check after the changes", ready)
	if n := runs(); n != 2 {
		t.Fatalf("%d checks for one burst of changes", n)
	}

	// a failure is not tried again until something changes
	writeFiles(t, c.root, map[string]string{"one/Cargo.toml": "[package\n"})
	waitFor(t, time.Minute, "the failure", func() bool { a := c.of("one/src/lib.rs"); return a.State == CheckFailed && !a.Stale })
	n := runs()
	for range 20 {
		c.of("one/src/lib.rs")
		time.Sleep(20 * time.Millisecond)
	}
	if runs() != n {
		t.Error("tried again though nothing changed")
	}
	writeFiles(t, c.root, map[string]string{"one/Cargo.toml": crate("one", "")})
	waitFor(t, time.Minute, "the check after the repair", ready)

	// too slow: from now on only by hand, also when it is fast again
	k.t.slow = time.Nanosecond
	c.check(t)
	k.t.slow = time.Minute
	n = runs()
	writeFiles(t, c.root, map[string]string{"one/src/lib.rs": "pub fn f() -> u32 { 4 }\n"})
	waitFor(t, 5*time.Second, "the change", func() bool { return c.of("two/src/lib.rs").Stale })
	time.Sleep(time.Second)
	if a := c.of("one/src/lib.rs"); runs() != n || !a.Manual || !a.Stale || a.State != CheckDone {
		t.Errorf("slow folder: %d runs, %s manual=%v", runs()-n, brief(a), a.Manual)
	}
	c.check(t)
	if a := c.of("one/src/lib.rs"); !a.Manual || a.Stale || !saysNothingWrong(a) {
		t.Errorf("by hand: %s manual=%v", brief(a), a.Manual)
	}

	// "manual"
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.rustc), Only: true})
	c.m.SetProblems(settings.ProblemsManual)
	n = runs()
	if a := c.of("one/src/lib.rs"); a.State != CheckWaiting || !a.Manual || a.Reason != pressToCheck {
		t.Errorf("manual: %s", brief(a))
	}
	time.Sleep(500 * time.Millisecond)
	if runs() != n {
		t.Error("manual: ran by itself")
	}
	c.check(t)
	if a := c.of("one/src/lib.rs"); !saysNothingWrong(a) || !a.Manual {
		t.Errorf("manual, asked: %s", brief(a))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.moved == 0 {
		t.Error("the screen was not told")
	}
}

// The first check waits for rust-analyzer, but not when the user asks.
func TestCheckWaitsForServer(t *testing.T) {
	c := newCheck(t, pair(nil), ".")
	c.m.Close()
	log := filepath.Join(t.TempDir(), "fake.log")
	c.m = NewManager(Options{Repo: c.repo, Trust: c.trust, CacheDir: filepath.Join(c.data, "cache"), Finder: &Finder{PathEnv: filepath.Dir(c.cargo), Only: true},
		Servers: map[string]settings.LanguageServer{"rust": {Command: os.Args[0], Args: []string{"fake-lsp", "quiescent", log}}}, Interval: 50 * time.Millisecond})
	s, _ := c.m.Ensure(Rust)
	s.spec.Readiness = ReadyQuiescent
	waitFor(t, 5*time.Second, "indexing", c.m.indexing)
	for range 10 {
		if a := c.of("one/src/lib.rs"); a.State != CheckWaiting || !strings.Contains(a.Reason, "언어 서버") {
			t.Fatalf("%s", brief(a))
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.conn.Notify("test/ready", nil)
	waitFor(t, time.Minute, "the check", func() bool { return saysNothingWrong(c.of("one/src/lib.rs")) })
}

// A build script that writes a source file at every check does not have the
// folder checked for ever.
func TestCheckDoesNotFollowItself(t *testing.T) {
	for name, after := range map[string]string{"seen after the check": "0", "seen during the check": "300"} {
		t.Run(name, func(t *testing.T) { checkDoesNotFollowItself(t, after) })
	}
}

func checkDoesNotFollowItself(t *testing.T, after string) {
	log := filepath.Join(t.TempDir(), "runs")
	c := newCheck(t, pair(map[string]string{
		"two/build.rs":   "fn main() {\n    std::fs::write(\"src/made.rs\", \"pub fn made() {}\\n\").unwrap();\n    std::thread::sleep(std::time::Duration::from_millis(" + after + "));\n}\n",
		"two/src/lib.rs": "pub mod made;\n",
	}), ".")
	bin := filepath.Join(filepath.Dir(c.root), "bin")
	shScript(t, filepath.Join(bin, "cargo"), "case \"$1\" in check) echo x >> '"+log+"';; esac\nexec '"+c.cargo+"' \"$@\"\n")
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.rustc), Only: true})
	end := time.Now().Add(6 * time.Second)
	for time.Now().Before(end) {
		c.of("two/src/lib.rs")
		time.Sleep(50 * time.Millisecond)
	}
	n := strings.Count(readLog(log), "x")
	t.Logf("%d checks in 6 s", n)
	if a := c.of("two/src/made.rs"); n < 1 || n > 3 || !saysNothingWrong(a) || a.Stale {
		t.Errorf("%d checks, %s", n, brief(a))
	}

	// but a file that went to another text and back during a check is not known
	k := &c.m.probs.check
	c.m.SetProblems(settings.ProblemsManual)
	waitFor(t, time.Minute, "rest", func() bool { return !c.running() })
	k.mu.Lock()
	defer k.mu.Unlock()
	r, prev := &checkRun{began: time.Now()}, k.last
	for rel, content := range map[string]string{"one/src/lib.rs": "pub fn f() -> u32 { 1 }\n", "two/src/lib.rs": "pub mod made;\n"} {
		if err := os.WriteFile(filepath.Join(c.root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	between := map[string]bool{"two/src/lib.rs": true}
	if !k.countLocked(r, prev, between, []watch.Change{{Path: "two/src/lib.rs", Kind: watch.Changed}}) {
		t.Error("a file that is back at its text of the last check, but had another when this one began")
	}
	if k.countLocked(r, prev, between, []watch.Change{{Path: "one/src/lib.rs", Kind: watch.Changed}}) {
		t.Error("a file written again as it was counts as changed")
	}
}

// What happened to a file before a check began is not a change after it, however
// late it is seen; what happened after is one, however it was done.
func TestCheckTellsBeforeFromAfter(t *testing.T) {
	c := newCheck(t, pair(map[string]string{"two/build.rs": "fn main() {}\n"}), ".")
	c.m.SetProblems(settings.ProblemsManual)
	writeFiles(t, c.root, map[string]string{"spare/lib.rs": "pub mod side;\npub fn g() -> u32 { \"x\" }\n", "spare/side.rs": "pub fn h() {}\n", "moved.rs": "pub fn h() -> u32 { \"x\" }\n"})
	c.check(t)
	time.Sleep(200 * time.Millisecond)
	for range 5 {
		writeFiles(t, c.root, map[string]string{"two/src/side.rs": fmt.Sprintf("pub fn h() -> u32 { %d }\n", time.Now().Nanosecond())})
		c.check(t) // at once: the follower has not seen it yet
		time.Sleep(150 * time.Millisecond)
		if a := c.of("two/src/side.rs"); a.Stale || !saysNothingWrong(a) {
			t.Fatalf("a change from before the check: %s", brief(a))
		}
	}
	at := func(p string) string { return filepath.Join(c.root, p) }
	old := time.Unix(1_000_000_000, 0)
	other := map[string]string{"an old file moved in": "one/src/lib.rs", "a folder moved in": "one/src/lib.rs", "written, with the time of before": "two/build.rs", "deleted": "one/src/lib.rs"}
	for name, do := range map[string]func() error{
		"an old file moved in": func() error {
			os.Chtimes(at("moved.rs"), old, old)
			time.Sleep(20 * time.Millisecond)
			return os.Rename(at("moved.rs"), at("two/src/side.rs"))
		},
		"a folder moved in": func() error {
			if err := os.Rename(at("two/src"), at("aside")); err != nil {
				return err
			}
			return os.Rename(at("spare"), at("two/src"))
		},
		"written, with the time of before": func() error {
			fi, err := os.Stat(at("one/src/lib.rs"))
			if err != nil {
				return err
			}
			if err := os.WriteFile(at("one/src/lib.rs"), []byte("pub fn f() -> u32 { 77 }\n"), 0o644); err != nil {
				return err
			}
			return os.Chtimes(at("one/src/lib.rs"), fi.ModTime(), fi.ModTime())
		},
		"deleted": func() error { return os.Remove(at("two/src/side.rs")) },
	} {
		c.check(t)
		if a := c.of("one/src/lib.rs"); a.Stale {
			t.Fatalf("%s: old before anything was done", name)
		}
		if err := do(); err != nil {
			t.Fatal(err)
		}
		// asked of a file that is as it was: the hash of the others tells of itself
		waitFor(t, 3*time.Second, name, func() bool { return c.of(other[name]).Stale })
		if name == "deleted" {
			writeFiles(t, c.root, map[string]string{"two/src/side.rs": "pub fn h() {}\n"})
		}
	}
}

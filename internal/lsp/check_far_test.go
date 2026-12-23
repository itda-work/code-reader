package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// countRuns puts a cargo first that notes each check, and gives how many there were.
func (c *checkFixture) countRuns(t *testing.T) func() int {
	t.Helper()
	log := filepath.Join(t.TempDir(), "runs")
	bin := filepath.Join(filepath.Dir(c.root), "bin")
	shScript(t, filepath.Join(bin, "cargo"), "case \"$1\" in check) echo x >> '"+log+"';; esac\nexec '"+c.cargo+"' \"$@\"\n")
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.rustc), Only: true})
	return func() int { return strings.Count(readLog(log), "x") }
}

// told gives how many events there were since it was asked last.
func (c *checkFixture) told() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.moved
	c.moved = 0
	return n
}

// moves writes files, which nothing but the checker follows, and wants the screen
// told once.
func (c *checkFixture) moves(t *testing.T, rel string, runs func() int, files map[string]string) {
	t.Helper()
	if n := c.outdates(t, rel, runs, files); n != 1 {
		t.Errorf("told %d times", n)
	}
}

// outdates writes files and wants the screen told that the result of the last
// check is old, without a question and without a run of cargo. It gives how often
// that was told.
func (c *checkFixture) outdates(t *testing.T, rel string, runs func() int, files map[string]string) int {
	t.Helper()
	time.Sleep(300 * time.Millisecond) // the events of the check itself
	c.told()
	n := runs()
	writeFiles(t, c.root, files)
	waitFor(t, 5*time.Second, "the screen to be told", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.moved > 0
	})
	time.Sleep(600 * time.Millisecond)
	told := c.told()
	if runs() != n {
		t.Error("cargo ran though nobody asked")
	}
	mode := c.m.problemsMode()
	c.m.SetProblems(settings.ProblemsManual) // a question does not begin a check
	if a := c.of(rel); !a.Stale {
		t.Errorf("not said to be old: %s", brief(a))
	}
	c.m.SetProblems(mode)
	return told
}

// next asks until there is a result for the files as they are.
func (c *checkFixture) next(t *testing.T, rel string) ProblemAnswer {
	t.Helper()
	waitFor(t, time.Minute, "the next check", func() bool { a := c.of(rel); return a.State != CheckRunning && a.CheckedAt > 0 && !a.Stale })
	return c.of(rel)
}

// A path dependency outside the folder is not followed on disk. The screen is
// told all the same when it changes, also when it is repaired, and in the mode
// "manual" too, where nothing runs.
func TestCheckToldOfFilesOutside(t *testing.T) {
	good := map[string]string{"../shared/src/deep.rs": "pub fn made() -> u32 { 1 }\n"}
	bad := map[string]string{"../shared/src/deep.rs": "pub fn made() -> u32 { \"x\" }\n"}
	c := newCheck(t, map[string]string{
		"Cargo.toml": crate("demo", "[dependencies]\nshared = { path = \"../shared\" }\n"), "src/lib.rs": "pub fn n() -> u32 { shared::deep::made() }\n",
		"../shared/Cargo.toml": crate("shared", ""), "../shared/src/lib.rs": "pub mod deep;\n", "../shared/src/deep.rs": good["../shared/src/deep.rs"],
	}, ".")
	runs := c.countRuns(t)
	if a := c.next(t, "src/lib.rs"); !saysNothingWrong(a) {
		t.Fatal(brief(a))
	}
	c.moves(t, "src/lib.rs", runs, bad)
	if a := c.next(t, "src/lib.rs"); a.State != CheckFailed || !strings.Contains(a.Reason, "shared: mismatched types") {
		t.Errorf("broken: %s", brief(a))
	}
	c.moves(t, "src/lib.rs", runs, good)
	if a := c.next(t, "src/lib.rs"); !saysNothingWrong(a) {
		t.Errorf("repaired: %s", brief(a))
	}
	c.m.SetProblems(settings.ProblemsManual)
	c.moves(t, "src/lib.rs", runs, map[string]string{"../shared/Cargo.toml": crate("shared", "[features]\nmore = []\n")})
	c.check(t)
	c.moves(t, "src/lib.rs", runs, bad)
	n := runs()
	time.Sleep(500 * time.Millisecond)
	if a := c.of("src/lib.rs"); runs() != n || !a.Stale {
		t.Errorf("manual: %d checks, %s", runs()-n, brief(a))
	}
}

// Changed outside while cargo runs: what was compiled is not known.
func TestCheckOutsideChangedWhileRunning(t *testing.T) {
	c := newCheck(t, map[string]string{
		"Cargo.toml": crate("demo", "[dependencies]\nshared = { path = \"../shared\" }\n"), "src/lib.rs": "pub fn n() -> u32 { shared::made() }\n",
		"build.rs":             "fn main() { std::thread::sleep(std::time::Duration::from_millis(1500)); }\n",
		"../shared/Cargo.toml": crate("shared", ""), "../shared/src/lib.rs": "pub fn made() -> u32 { 1 }\n",
	}, ".")
	c.m.SetProblems(settings.ProblemsManual)
	if err := c.m.CheckNow(Rust); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, "the dependency to be compiled", func() bool {
		return len(globDeps(filepath.Join(c.m.checkCache(), "target/debug/deps"), "shared", time.Time{})) > 0
	})
	time.Sleep(200 * time.Millisecond)
	writeFiles(t, c.root, map[string]string{"../shared/src/lib.rs": "pub fn made() -> u32 { \"x\" }\n"})
	waitFor(t, time.Minute, "the end", func() bool { return c.m.probs.check.ran() })
	if a := c.of("src/lib.rs"); !a.Stale {
		t.Errorf("not said to be old: %s", brief(a))
	}
}

func following() int {
	b := make([]byte, 4<<20)
	return strings.Count(string(b[:runtime.Stack(b, true)]), "(*checker).follow(")
}

// Looking at the files outside ends with the folder, with trust and with the app.
func TestCheckStopsLookingOutside(t *testing.T) {
	c := newCheck(t, map[string]string{
		"Cargo.toml": crate("demo", "[dependencies]\nshared = { path = \"../shared\" }\n"), "src/lib.rs": "pub fn n() -> u32 { shared::made() }\n",
		"../shared/Cargo.toml": crate("shared", ""), "../shared/src/lib.rs": "pub fn made() -> u32 { 1 }\n",
	}, ".")
	for name, end := range map[string]func(){
		"trust taken back": func() { c.m.SetTrust(false) },
		"closed":           func() { c.m.Close() },
	} {
		c.remake(t, nil)
		c.m.SetTrust(true)
		c.check(t)
		c.check(t)
		if n := following(); n != 1 {
			t.Fatalf("control: %d are looking", n)
		}
		end()
		waitFor(t, time.Second, name+": nobody to be looking", func() bool { return following() == 0 })
		c.told()
		writeFiles(t, c.root, map[string]string{"../shared/src/lib.rs": "pub fn made() -> u32 { " + itoa(len(name)) + " }\n"})
		time.Sleep(400 * time.Millisecond)
		if n := c.told(); n != 0 {
			t.Errorf("%s: told %d times", name, n)
		}
	}
}

// buildScript makes a function whose type is what is in file.
func buildScript(says, file string) string {
	return "fn main() {\n    println!(\"" + says + "\");\n    let t = std::fs::read_to_string(\"" + file + "\").unwrap();\n    let out = std::env::var(\"OUT_DIR\").unwrap();\n" +
		"    std::fs::write(format!(\"{out}/gen.rs\"), format!(\"pub fn made() -> {} {{ Default::default() }}\\n\", t.trim())).unwrap();\n}\n"
}

// What a build script reads is no Rust, and rustc does not name it. Where the
// script says what it reads, that is looked at: folders too, and through links.
// Where it does not, cargo takes the whole package for it.
func TestCheckBuildScriptInputs(t *testing.T) {
	for _, tc := range []struct{ name, says, file string }{
		{"a file", "cargo:rerun-if-changed=schema.txt", "schema.txt"},
		{"a file, two colons", "cargo::rerun-if-changed=schema.txt", "schema.txt"},
		{"a folder", "cargo:rerun-if-changed=defs", "defs/deep/er/schema.txt"},
		{"a folder with a link to a folder", "cargo:rerun-if-changed=links", "defs/deep/er/schema.txt"},
		{"outside", "cargo:rerun-if-changed=../elsewhere/schema.txt", "../elsewhere/schema.txt"},
		{"nothing", "a word for nobody", "defs/schema.txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"Cargo.toml": crate("demo", ""), "src/lib.rs": "include!(concat!(env!(\"OUT_DIR\"), \"/gen.rs\"));\npub mod user;\n", "src/user.rs": "pub fn n() -> u32 { crate::made() }\n",
				"build.rs": buildScript(tc.says, tc.file), tc.file: "u32", "defs/x": "", "links/x": "",
			}
			c := newCheck(t, files, ".")
			gitInit(t, c.root)
			for from, to := range map[string]string{"links/defs": "../defs", "links/up": "..", "defs/self": "."} {
				if err := os.Symlink(to, filepath.Join(c.root, from)); err != nil {
					t.Fatal(err)
				}
			}
			runs := c.countRuns(t)
			if a := c.next(t, "src/user.rs"); !saysNothingWrong(a) {
				t.Fatal(brief(a))
			}
			if n := len(c.m.probs.check.finished().far); n > 30 { // links that lead back
				t.Errorf("%d are looked at", n)
			}
			n := runs()
			for range 10 {
				c.of("src/user.rs")
				time.Sleep(50 * time.Millisecond)
			}
			if runs() != n {
				t.Error("checked again though nothing changed")
			}
			c.moves(t, "src/user.rs", runs, map[string]string{tc.file: "String"})
			a := c.next(t, "src/user.rs")
			if a.Errors != 1 || a.Items[0].Code != "E0308" {
				t.Errorf("%s", brief(a))
			}
			for _, a := range []ProblemAnswer{a, c.m.FolderProblems(context.Background(), Rust)} {
				if b, _ := json.Marshal(a); strings.Contains(string(b), "elsewhere") || strings.Contains(string(b), "schema") {
					t.Errorf("what the script reads is in the answer: %s", b)
				}
			}
			c.moves(t, "src/user.rs", runs, map[string]string{tc.file: "u32"})
			if a := c.next(t, "src/user.rs"); !saysNothingWrong(a) {
				t.Errorf("repaired: %s", brief(a))
			}
		})
	}
}

// The same in a dependency of which git tells nothing: outside the folder, or
// ignored in it.
func TestCheckBuildScriptOfDependency(t *testing.T) {
	for name, dep := range map[string]string{"outside": "../dep", "ignored": "gen/dep"} {
		t.Run(name, func(t *testing.T) {
			c := newCheck(t, map[string]string{
				"Cargo.toml": crate("demo", "[dependencies]\ndep = { path = \""+dep+"\" }\n[workspace]\nexclude = [\"gen\"]\n"), "src/lib.rs": "pub fn n() -> u32 { dep::made() }\n", ".gitignore": "/gen\n",
				dep + "/Cargo.toml": crate("dep", ""), dep + "/src/lib.rs": "include!(concat!(env!(\"OUT_DIR\"), \"/gen.rs\"));\n",
				dep + "/build.rs": buildScript("", "in/schema.txt"), dep + "/in/schema.txt": "u32",
			}, ".")
			gitInit(t, c.root)
			runs := c.countRuns(t)
			if a := c.next(t, "src/lib.rs"); !saysNothingWrong(a) {
				t.Fatal(brief(a))
			}
			c.moves(t, "src/lib.rs", runs, map[string]string{dep + "/in/schema.txt": "String"})
			if a := c.next(t, "src/lib.rs"); a.Errors != 1 {
				t.Error(brief(a))
			}
		})
	}
}

// An older file put in the place of one that a build script reads: cargo itself
// does not see it (the control) and would say again that everything passed.
func TestCheckBuildScriptOlderInput(t *testing.T) {
	for name, says := range map[string]string{"told": "cargo:rerun-if-changed=schema.txt", "not told": ""} {
		t.Run(name, func(t *testing.T) {
			c := newCheck(t, map[string]string{
				"Cargo.toml": crate("demo", ""), "src/lib.rs": "include!(concat!(env!(\"OUT_DIR\"), \"/gen.rs\"));\npub fn n() -> u32 { made() }\n", "schema.txt": "u32", "old.txt": "String",
				"build.rs": buildScript(says, "schema.txt"),
			}, ".")
			old := time.Unix(1_000_000_000, 0)
			if err := os.Chtimes(filepath.Join(c.root, "old.txt"), old, old); err != nil {
				t.Fatal(err)
			}
			c.check(t)
			c.check(t)
			if a := c.of("src/lib.rs"); !saysNothingWrong(a) || a.Stale {
				t.Fatal(brief(a))
			}
			if err := os.Rename(filepath.Join(c.root, "old.txt"), filepath.Join(c.root, "schema.txt")); err != nil {
				t.Fatal(err)
			}
			cache := c.m.checkCache()
			control := cargoRunner{m: c.m, tools: map[string]string{"cargo": c.cargo, "rustc": c.rustc}, target: filepath.Join(cache, "target")}
			control.env = checkEnv(cache, control.tools)
			if end := control.run(context.Background(), c.root, []string{"check", "--all-targets", "--locked", "--offline"}, func(io.Reader) {}); end.code != 0 {
				t.Errorf("control: cargo sees it by itself: %+v", end)
			}
			c.check(t)
			if a := c.of("src/lib.rs"); a.Errors != 1 {
				t.Errorf("%s", brief(a))
			}
		})
	}
}

// A build script that failed because of what it reads is run again once that is repaired.
func TestCheckBuildScriptRepaired(t *testing.T) {
	c := newCheck(t, map[string]string{
		"Cargo.toml": crate("demo", ""), "src/lib.rs": "pub fn f() {}\n", "other.txt": "",
		"build.rs": "fn main() {\n    println!(\"cargo:rerun-if-changed=schema.txt\");\n    std::fs::read_to_string(\"schema.txt\").expect(\"no schema\");\n}\n",
	}, ".")
	runs := c.countRuns(t)
	if a := c.next(t, "src/lib.rs"); a.State != CheckFailed || !strings.Contains(a.Reason, "no schema") {
		t.Fatal(brief(a))
	}
	c.moves(t, "src/lib.rs", runs, map[string]string{"schema.txt": "x"})
	if a := c.next(t, "src/lib.rs"); !saysNothingWrong(a) {
		t.Error(brief(a))
	}
}

// Sources that git ignores are not followed on disk when their folder is
// ignored as a whole. cargo reads them all the same.
func TestCheckIgnoredSources(t *testing.T) {
	c := newCheck(t, map[string]string{
		"Cargo.toml": crate("demo", ""), ".gitignore": "/src/made/\n/src/one.rs\n", "src/made/mod.rs": "pub mod deep;\n", "src/made/deep.rs": "pub fn made() -> u32 { 1 }\n", "src/one.rs": "pub fn one() -> u32 { 1 }\n",
		"src/lib.rs": "pub mod made;\npub mod one;\npub mod user;\n", "src/user.rs": "pub fn n() -> u32 { crate::made::deep::made() + crate::one::one() }\n",
	}, ".")
	gitInit(t, c.root)
	runs := c.countRuns(t)
	if a := c.next(t, "src/user.rs"); !saysNothingWrong(a) {
		t.Fatal(brief(a))
	}
	for file, text := range map[string]string{"src/made/deep.rs": "pub fn made() -> %s { Default::default() }\n", "src/one.rs": "pub fn one() -> %s { Default::default() }\n"} {
		n := runs()
		c.outdates(t, "src/user.rs", runs, map[string]string{file: fmt.Sprintf(text, "String")})
		if a := c.next(t, "src/user.rs"); a.Errors == 0 {
			t.Errorf("%s: %s", file, brief(a))
		}
		for range 20 {
			c.of("src/user.rs")
			time.Sleep(50 * time.Millisecond)
		}
		if runs() != n+1 {
			t.Errorf("%s: %d checks for one change", file, runs()-n)
		}
		writeFiles(t, c.root, map[string]string{file: fmt.Sprintf(text, "u32")})
		c.check(t)
	}
}

// A file that both look at, the follower of the folder and the checker, whoever
// is first: one check for one change.
func TestCheckOnceForOneChange(t *testing.T) {
	for name, tree := range map[string]time.Duration{"the folder's follower first": 10 * time.Millisecond, "the checker first": 700 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			c := newCheck(t, pair(nil), ".")
			c.interval = tree
			runs := c.countRuns(t)
			c.next(t, "one/src/lib.rs")
			k, p := &c.m.probs.check, filepath.Join(c.root, "one/src/lib.rs")
			for i := range 4 {
				c.next(t, "one/src/lib.rs")
				time.Sleep(tree + 200*time.Millisecond)
				k.mu.Lock()
				r := *k.last
				r.far = map[string]fileStamp{p: stampOf(p)}
				k.last = &r
				k.mu.Unlock()
				n := runs()
				writeFiles(t, c.root, map[string]string{"one/src/lib.rs": fmt.Sprintf("pub fn f() -> u32 { %d }\n", 100+i)})
				for range 30 {
					c.of("one/src/lib.rs")
					time.Sleep(50 * time.Millisecond)
				}
				if runs() != n+1 {
					t.Errorf("%d checks", runs()-n)
				}
			}
		})
	}
}

// More files than are looked at: that is said, with what to do.
func TestCheckTooManyToFollow(t *testing.T) {
	old := maxFar
	maxFar = 40
	defer func() { maxFar = old }()
	files := map[string]string{"Cargo.toml": crate("demo", ""), "src/lib.rs": "pub fn f() {}\n", "build.rs": "fn main() {}\n"}
	for i := range 60 {
		files[fmt.Sprintf("data/%d.txt", i)] = ""
	}
	c := newCheck(t, files, ".")
	c.check(t)
	for _, a := range []ProblemAnswer{c.of("src/lib.rs"), c.m.FolderProblems(context.Background(), Rust)} {
		if a.Reason != farLeft || !saysNothingWrong(a) {
			t.Errorf("%s", brief(a))
		}
	}
	if n := len(c.m.probs.check.finished().far); n > maxFar || n < maxFar/2 {
		t.Errorf("%d are looked at", n)
	}
	maxFar = old // control
	c.check(t)
	if a := c.of("src/lib.rs"); a.Reason != "" || !saysNothingWrong(a) {
		t.Errorf("%s", brief(a))
	}
}

// The lock file is made as the app says, and git ignores it. Its folder is that
// of the workspace, which may be above the opened one.
func TestCheckIgnoredLock(t *testing.T) {
	for name, files := range map[string]map[string]string{
		".":  {"Cargo.toml": crate("demo", ""), ".gitignore": "Cargo.lock\n", "src/lib.rs": "pub fn f() {}\n"},
		"..": {"../Cargo.toml": "[workspace]\nresolver = \"2\"\nmembers = [\"repo\"]\n", "Cargo.toml": crate("demo", ""), "src/lib.rs": "pub fn f() {}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCheck(t, files)
			gitInit(t, c.root)
			runs := c.countRuns(t)
			if a := c.next(t, "src/lib.rs"); !strings.Contains(a.Reason, "Cargo.lock이 없습니다") {
				t.Fatal(brief(a))
			}
			cmd := exec.Command(c.cargo, "generate-lockfile", "--offline")
			cmd.Dir = c.root
			c.told()
			n := runs()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			waitFor(t, 5*time.Second, "the screen to be told", func() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.moved > 0 })
			if a := c.next(t, "src/lib.rs"); !saysNothingWrong(a) {
				t.Error(brief(a))
			}
			time.Sleep(300 * time.Millisecond)
			c.of("src/lib.rs")
			time.Sleep(500 * time.Millisecond)
			if runs() != n+1 {
				t.Errorf("%d checks for one lock file", runs()-n)
			}
		})
	}
}

// Crates of the folder that no check had: the folder is not passed off as
// checked, and it is said which they are.
func TestCheckNamesCratesLeftOut(t *testing.T) {
	folder := func(c *checkFixture) ProblemAnswer { return c.m.FolderProblems(context.Background(), Rust) }
	bad := "fn main() { let n: u32 = \"x\"; }\n"
	t.Run("excluded", func(t *testing.T) {
		c := newCheck(t, map[string]string{
			"Cargo.toml":     "[workspace]\nresolver = \"2\"\nmembers = [\"one\"]\nexclude = [\"fuzz\"]\n",
			"one/Cargo.toml": crate("one", ""), "one/src/lib.rs": "pub fn f() -> u32 { 1 }\n",
			"fuzz/Cargo.toml": crate("fuzz", ""), "fuzz/src/main.rs": bad,
			// no crates: a workspace of nothing, output, and a copy that cargo vendor made
			"target/CACHEDIR.TAG": "", "target/package/old/Cargo.toml": crate("old", ""),
			"empty/Cargo.toml": "[workspace]\n", "vendor/dep/Cargo.toml": crate("dep", ""), "vendor/dep/.cargo-checksum.json": "{}", "vendor/dep/src/lib.rs": "",
		}, ".", "fuzz")
		c.check(t)
		want{state: CheckDone, file: CoverPartial, why: "crate 1개는 검사하지 않았습니다: fuzz."}.check(t, "(folder)", folder(c))
		want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}.check(t, "one/src/lib.rs", c.of("one/src/lib.rs"))
		want{state: CheckDone, whole: true, file: CoverNone, why: noCrate}.check(t, "fuzz/src/main.rs", c.of("fuzz/src/main.rs"))
		// control: with fuzz a member everything was looked at
		writeFiles(t, c.root, map[string]string{"Cargo.toml": "[workspace]\nresolver = \"2\"\nmembers = [\"one\", \"fuzz\"]\n", "fuzz/src/main.rs": "fn main() {}\n"})
		cmd := exec.Command(c.cargo, "generate-lockfile", "--offline")
		cmd.Dir = c.root
		cmd.Run()
		c.check(t)
		want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}.check(t, "(folder)", folder(c))
	})
	t.Run("deeper", func(t *testing.T) {
		c := newCheck(t, map[string]string{
			"tool/Cargo.toml": crate("tool", ""), "tool/src/lib.rs": "pub fn f() -> u32 { 1 }\n",
			"services/api/Cargo.toml": crate("api", ""), "services/api/src/main.rs": bad,
		}, "tool", "services/api")
		c.check(t)
		want{state: CheckDone, file: CoverPartial, why: "crate 1개는 검사하지 않았습니다: services/api."}.check(t, "(folder)", folder(c))
		writeFiles(t, c.root, map[string]string{"tool/src/lib.rs": bad})
		c.check(t)
		want{state: CheckDone, file: CoverPartial, errors: 1, why: "crate가 있습니다.\ncrate 1개는"}.check(t, "(folder)", folder(c))
	})
	t.Run("many", func(t *testing.T) {
		files := map[string]string{"Cargo.toml": crate("tool", "[workspace]\n"), "src/lib.rs": ""}
		for i := range 300 {
			files[fmt.Sprintf("tests/data/case%03d/Cargo.toml", i)] = crate("x", "")
		}
		c := newCheck(t, files, ".")
		c.check(t)
		a := folder(c)
		want{state: CheckDone, file: CoverPartial, why: "crate 300개는 검사하지 않았습니다: tests/data/case000, tests/data/case001, tests/data/case002 등."}.check(t, "(folder)", a)
		if n := len([]rune(a.FileReason)); n > 160 {
			t.Errorf("%d characters", n)
		}
	})
}

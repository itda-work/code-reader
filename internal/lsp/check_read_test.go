package lsp

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// "Passed" is said of the text that is there now, or not at all. The tests here
// have files go and come back, and change while a check runs.

func (c *checkFixture) folder() ProblemAnswer {
	return c.m.FolderProblems(context.Background(), Rust)
}

// settled asks until a second went by without a check and with nothing to check,
// and gives what is said then of the folder and of rel.
func (c *checkFixture) settled(t *testing.T, rel string) (folder, file ProblemAnswer) {
	t.Helper()
	end := time.Now().Add(time.Minute)
	for since := time.Now(); time.Since(since) < time.Second; time.Sleep(20 * time.Millisecond) {
		if file = c.of(rel); c.running() || file.CheckedAt == 0 || file.Stale {
			since = time.Now()
		}
		if time.Now().After(end) {
			t.Fatalf("no rest in a minute: %s", brief(file))
		}
	}
	return c.folder(), file
}

func passed(a ProblemAnswer) bool { return a.Whole && saysNothingWrong(a) }

// judge compares what is said at rest with what a check says that has nothing from
// before. good is what that must be, the control.
func (c *checkFixture) judge(t *testing.T, look string, good bool) {
	t.Helper()
	said, file := c.settled(t, look)
	c.m.Close()
	if err := os.RemoveAll(filepath.Join(c.data, "cache")); err != nil {
		t.Fatal(err)
	}
	c.remake(t, nil)
	if truth, _ := c.settled(t, look); passed(truth) != good {
		t.Fatalf("control: %s", brief(truth))
	}
	if passed(said) != good || passed(file) != good || !good && said.Errors == 0 && said.State != CheckFailed {
		t.Errorf("good: %v, said:\n folder %s\n file   %s", good, brief(said), brief(file))
	}
}

func (c *checkFixture) git(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", c.root, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// the feature "gone" has the crate one not compile
const notGone = "#[cfg(feature = \"gone\")]\ncompile_error!(\"gone\");\n"

var (
	manifestGood = crate("one", "[features]\ngone = []\n")
	manifestBad  = crate("one", "[features]\ndefault = [\"gone\"]\ngone = []\n")
)

// A text that was there before, and was found to be broken then, comes back when
// another one has passed. No time is short here.
func TestCheckBrokenTextComesBack(t *testing.T) {
	files := map[string]string{"Cargo.toml": manifestGood, "src/lib.rs": notGone + "pub fn f() {}\n", "tests/ok.rs": "#[test]\nfn a() { one::f() }\n"}
	manifest := func(bad bool) map[string]string {
		if bad {
			return map[string]string{"Cargo.toml": manifestBad}
		}
		return map[string]string{"Cargo.toml": manifestGood}
	}
	for name, do := range map[string]func(t *testing.T, c *checkFixture, rest func(good bool)){
		"a new file, stashed and popped": func(t *testing.T, c *checkFixture, rest func(bool)) {
			writeFiles(t, c.root, map[string]string{"tests/it.rs": "#[test]\nfn b() { one::nowhere() }\n"})
			rest(false)
			c.git(t, "stash", "-q", "-u")
			rest(true)
			c.git(t, "stash", "pop", "-q")
		},
		"Cargo.toml, repaired together with a source": func(t *testing.T, c *checkFixture, rest func(bool)) {
			writeFiles(t, c.root, manifest(true))
			rest(false)
			writeFiles(t, c.root, manifest(false))
			writeFiles(t, c.root, map[string]string{"Also.rs": "// a source, and first by its name\n"})
			rest(true)
			writeFiles(t, c.root, manifest(true))
		},
		"Cargo.toml, repaired and 'check now' pressed at once": func(t *testing.T, c *checkFixture, rest func(bool)) {
			writeFiles(t, c.root, manifest(true))
			rest(false)
			writeFiles(t, c.root, manifest(false))
			c.check(t)
			rest(true)
			writeFiles(t, c.root, manifest(true))
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCheck(t, files, ".")
			gitInit(t, c.root)
			c.interval = 700 * time.Millisecond // a change is not seen at once
			c.remake(t, nil)
			rest := func(good bool) {
				t.Helper()
				if a, _ := c.settled(t, "src/lib.rs"); passed(a) != good {
					t.Fatalf("on the way: %s", brief(a))
				}
			}
			rest(true)
			do(t, c, rest)
			c.judge(t, "src/lib.rs", false)
		})
	}
}

// stages is a folder in which a check stops twice: before the sources of the
// crate one are compiled (cargo has read each Cargo.toml by then), and after.
type stages struct {
	*checkFixture
	marks [2]string
}

const (
	begins = iota // the app has begun a check
	atWork        // one is about to be compiled
	read          // one is compiled
)

func staged(t *testing.T, more map[string]string) *stages {
	t.Helper()
	d := t.TempDir()
	s := &stages{marks: [2]string{filepath.Join(d, "reading"), filepath.Join(d, "read")}}
	stop := func(mark string) string {
		return "fn main() {\n" + alwaysRuns + "    std::fs::write(r\"" + mark + "\", \"\").unwrap();\n    std::thread::sleep(std::time::Duration::from_millis(600));\n}\n"
	}
	files := map[string]string{
		"Cargo.toml":     "[workspace]\nmembers = [\"one\", \"two\"]\nresolver = \"2\"\n",
		"one/Cargo.toml": manifestGood, "one/build.rs": stop(s.marks[0]), "one/src/lib.rs": notGone + "pub mod user;\n", "one/src/user.rs": "pub fn f() {}\n",
		"two/Cargo.toml": crate("two", "[build-dependencies]\none = { path = \"../one\" }\n"), "two/build.rs": stop(s.marks[1]), "two/src/lib.rs": "",
	}
	for k, v := range more {
		files[k] = v
	}
	s.checkFixture = newCheck(t, files, ".")
	gitInit(t, s.root)
	return s
}

// stagedBefore is staged, but the first stop is in a crate that one needs, and one
// has no build script.
func stagedBefore(t *testing.T, more map[string]string) *stages {
	t.Helper()
	files := map[string]string{
		"Cargo.toml":      "[workspace]\nmembers = [\"zero\", \"one\", \"two\"]\nresolver = \"2\"\n",
		"zero/Cargo.toml": crate("zero", ""), "zero/src/lib.rs": "",
		"one/Cargo.toml": crate("one", "[features]\ngone = []\n[dependencies]\nzero = { path = \"../zero\" }\n[build-dependencies]\nzero = { path = \"../zero\" }\n"),
	}
	maps.Copy(files, more)
	s := staged(t, files)
	if err := os.Rename(filepath.Join(s.root, "one/build.rs"), filepath.Join(s.root, "zero/build.rs")); err != nil {
		t.Fatal(err)
	}
	return s
}

// during does something at the stages of the next check, and is false when none
// begins, or it ends before.
func (s *stages) during(t *testing.T, do map[int]func()) bool {
	t.Helper()
	const look = "one/src/user.rs"
	for _, m := range s.marks {
		os.Remove(m)
	}
	for end := time.Now().Add(15 * time.Second); !s.running(); time.Sleep(time.Millisecond) {
		if s.of(look); time.Now().After(end) {
			return false
		}
	}
	for at := begins; at <= read; at++ {
		if do[at] == nil {
			continue
		}
		for at > begins {
			if _, err := os.Stat(s.marks[at-1]); err == nil {
				break
			}
			if !s.running() {
				return false
			}
			time.Sleep(time.Millisecond)
		}
		time.Sleep(30 * time.Millisecond)
		do[at]()
	}
	waitFor(t, 20*time.Second, "the end of the check", func() bool { return !s.running() })
	return true
}

func (s *stages) put(t *testing.T, rel, text string) func() {
	return func() { t.Helper(); writeFiles(t, s.root, map[string]string{rel: text}) }
}

// Somebody tries another text while a check runs and puts the first one back
// before it ends, in one check or in two that follow one another. What was
// compiled is not what is there.
func TestCheckTriedWhileItRuns(t *testing.T) {
	const user, broken, fine = "one/src/user.rs", "pub fn f() { nowhere() }\n", "pub fn f() {}\n"
	for _, tc := range []struct{ name, file, bad, good string }{
		{"Cargo.toml", "one/Cargo.toml", manifestBad, manifestGood},
		{"a source", user, broken, fine},
	} {
		for times := 1; times <= 2; times++ {
			t.Run(fmt.Sprintf("%s, in %d checks", tc.name, times), func(t *testing.T) {
				s := staged(t, nil)
				s.settled(t, user)
				s.put(t, tc.file, tc.bad)()
				time.Sleep(200 * time.Millisecond)
				s.settled(t, user)
				s.put(t, "one/src/lib.rs", notGone+"pub mod user;\n// more\n")()
				for i := range times {
					if !s.during(t, map[int]func(){begins: s.put(t, tc.file, tc.good), read: s.put(t, tc.file, tc.bad)}) {
						t.Logf("no check %d", i+1)
					}
				}
				s.judge(t, user, false)
			})
		}
	}
	// as an editor or sed -i does it: the file that comes back has the times it had
	t.Run("a source, moved away and back", func(t *testing.T) {
		s := staged(t, map[string]string{user: "pub fn f() { crate::g() }\n", "one/src/lib.rs": "pub mod user;\npub fn g() {}\n"})
		for _, dir := range []string{"one", "two"} { // not compiled again by chance in the check after
			b, _ := os.ReadFile(filepath.Join(s.root, dir, "build.rs"))
			s.put(t, dir+"/build.rs", strings.Replace(string(b), "not/there", "../again", 1))()
		}
		s.put(t, "again", "1")()
		s.settled(t, user)
		s.put(t, "again", "2")()
		s.put(t, "one/src/lib.rs", "pub mod user;\n")()
		at := filepath.Join(s.root, user)
		if !s.during(t, map[int]func(){
			atWork: func() { os.Rename(at, at+".bak"); s.put(t, user, fine)() },
			read:   func() { os.Rename(at+".bak", at) },
		}) {
			t.Fatal("no check")
		}
		s.judge(t, user, false)
	})
}

// The last of two texts that were written while two checks in a row ran is broken:
// outside of the folder, where nothing is read, and in a file of it that is no
// Rust by its name.
func TestCheckEditedInTwoChecks(t *testing.T) {
	const user = "one/src/user.rs"
	for name, tc := range map[string]struct {
		file  string
		files map[string]string
	}{
		"outside":  {"../dep/src/lib.rs", map[string]string{user: "pub fn f() -> u32 { dep::one() }\n", "one/Cargo.toml": crate("one", "[features]\ngone = []\n[dependencies]\ndep = { path = \"../../dep\" }\n"), "../dep/Cargo.toml": crate("dep", "")}},
		"include!": {"one/src/table.in", map[string]string{user: "include!(\"table.in\");\npub fn f() -> u32 { one() }\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			tc.files[tc.file] = "pub fn one() -> u32 { 1 }\n"
			s := staged(t, tc.files)
			for i, text := range []string{"pub fn one() -> u32 { 2 }\n", "pub fn one() -> u32 { \"x\" }\n"} {
				if !s.during(t, map[int]func(){read: s.put(t, tc.file, text)}) {
					t.Fatalf("no check %d", i+1)
				}
				t.Logf("after check %d: %s", i+1, brief(s.of(user)))
			}
			s.judge(t, user, false)
		})
	}
	// one after the other, the workspaces of a folder that has no Cargo.toml itself
	t.Run("outside, of the first of two workspaces", func(t *testing.T) {
		mark := filepath.Join(t.TempDir(), "mark")
		c := newCheck(t, map[string]string{
			"a/Cargo.toml": crate("a", "[dependencies]\ndep = { path = \"../../dep\" }\n"), "a/src/lib.rs": "pub fn n() -> u32 { dep::one() }\n",
			"b/Cargo.toml": crate("b", ""), "b/src/lib.rs": "",
			"b/build.rs":        "fn main() {\n" + alwaysRuns + "    std::fs::write(r\"" + mark + "\", \"\").unwrap();\n    std::thread::sleep(std::time::Duration::from_millis(600));\n}\n",
			"../dep/Cargo.toml": crate("dep", ""), "../dep/src/lib.rs": "pub fn one() -> u32 { 1 }\n",
		}, "a", "b")
		for _, text := range []string{"pub fn one() -> u32 { 2 }\n", "pub fn one() -> u32 { \"x\" }\n"} {
			waitFor(t, 20*time.Second, "the second workspace", func() bool { c.of("a/src/lib.rs"); _, err := os.Stat(mark); return err == nil })
			writeFiles(t, c.root, map[string]string{"../dep/src/lib.rs": text})
			os.Remove(mark)
		}
		c.judge(t, "a/src/lib.rs", false)
	})
}

// A folder outside, or the link that leads to one, is another one after it was
// compiled: the files in it are as old as before.
func TestCheckOutsideReplacedWhileItRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		before, during func(up string) error
	}{
		"the folder": {
			func(up string) error { return os.Rename(up+"/dep1", up+"/dep") },
			func(up string) error {
				if err := os.Rename(up+"/dep", up+"/dep1"); err != nil {
					return err
				}
				return os.Rename(up+"/dep2", up+"/dep")
			}},
		"a link to it": {
			func(up string) error { return os.Symlink("dep1", up+"/dep") },
			func(up string) error {
				if err := os.Remove(up + "/dep"); err != nil {
					return err
				}
				return os.Symlink("dep2", up+"/dep")
			}},
	} {
		t.Run(name, func(t *testing.T) {
			s := staged(t, map[string]string{"one/src/user.rs": "pub fn f() { dep::one() }\n", "../dep1/Cargo.toml": crate("dep", ""), "../dep1/src/lib.rs": "pub fn one() {}\n", "../dep2/Cargo.toml": crate("dep", ""), "../dep2/src/lib.rs": "pub fn two() {}\n"})
			up := filepath.Dir(s.root)
			if err := tc.before(up); err != nil {
				t.Fatal(err)
			}
			writeFiles(t, s.root, map[string]string{"one/Cargo.toml": crate("one", "[features]\ngone = []\n[dependencies]\ndep = { path = \"../../dep\" }\n")})
			cmd := exec.Command(s.cargo, "generate-lockfile", "--offline")
			cmd.Dir = s.root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			time.Sleep(50 * time.Millisecond)
			if !s.during(t, map[int]func(){read: func() {
				if err := tc.during(up); err != nil {
					t.Error(err)
				}
			}}) {
				t.Fatal("no check")
			}
			s.judge(t, "one/src/user.rs", false)
		})
	}
}

// How many checks it takes until something is said for good. What the build
// writes before it is compiled is what was compiled, whatever it is.
func TestCheckAsOftenAsNeeded(t *testing.T) {
	made := func(text string) string { return "    fs::write(\"src/made.rs\", " + text + ").unwrap();\n" }
	same, other := "\"pub fn made() {}\\n\"", "format!(\"pub const T: u128 = {};\\n\", "+theTime+")"
	compiled := map[string]string{"src/lib.rs": "pub mod made;\npub mod user;\n", "src/made.rs": ""}
	slow := "    std::thread::sleep(std::time::Duration::from_millis(500));\n"
	outside := func(text string) map[string]string {
		return map[string]string{"Cargo.toml": crate("demo", "[dependencies]\ndep = { path = \"../dep\" }\n"), "src/lib.rs": "pub mod user;\n", "src/user.rs": "pub fn f() {}\n",
			"../dep/Cargo.toml": crate("dep", ""), "../dep/src/lib.rs": "pub mod made;\n", "../dep/src/made.rs": "", "../dep/build.rs": "#![allow(unused)]\nuse std::fs;\nfn main() {\n" + alwaysRuns + made(text) + "}\n"}
	}
	edit := func(rel, text string) func(t *testing.T, c *checkFixture) {
		return func(t *testing.T, c *checkFixture) { writeFiles(t, c.root, map[string]string{rel: text}) }
	}
	meanwhile := func(rel, text string) func(t *testing.T, c *checkFixture) {
		return func(t *testing.T, c *checkFixture) {
			waitFor(t, 10*time.Second, "the build script", func() bool {
				c.of("src/user.rs")
				b, _ := filepath.Glob(filepath.Join(c.m.checkCache(), "target/debug/build/demo-*/invoked.timestamp"))
				return c.running() && len(b) > 0
			})
			time.Sleep(100 * time.Millisecond)
			edit(rel, text)(t, c)
		}
	}
	for _, tc := range []struct {
		name   string
		files  map[string]string
		during func(t *testing.T, c *checkFixture) // the first check
		first  int                                 // checks, at most
		do     func(t *testing.T, c *checkFixture)
		then   int // checks
	}{
		{"nothing is written, then a source is edited", buildWrites("    println!(\"cargo:rerun-if-changed=build.rs\");\n", nil), nil, 1, edit("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 1},
		{"a source is saved again as it is", buildWrites("    println!(\"cargo:rerun-if-changed=build.rs\");\n", nil), nil, 1, edit("src/user.rs", "pub fn f() {}\n"), 0},
		{"Cargo.toml is saved again as it is", buildWrites(alwaysRuns, nil), nil, 1, edit("Cargo.toml", crate("demo", "")), 0},
		{"a compiled source, the same each time", buildWrites(alwaysRuns+made(same), compiled), nil, 1, edit("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 1},
		{"a compiled source, another each time", buildWrites(alwaysRuns+made(other), compiled), nil, 1, edit("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 1},
		{"the same, by a script that says nothing of what it reads", buildWrites(made(same), compiled), nil, 2, edit("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 2},
		{"a compiled source, made when its input changes", buildWrites("    println!(\"cargo:rerun-if-changed=in.txt\");\n"+made(same), map[string]string{"src/lib.rs": "pub mod made;\npub mod user;\n", "src/made.rs": "", "in.txt": "1"}), nil, 1, edit("in.txt", "2"), 1},
		{"a compiled source outside, another each time", outside(other), nil, 1, edit("../dep/src/lib.rs", "pub mod made;\npub fn more() {}\n"), 1},
		{"somebody makes a file at the root meanwhile", buildWrites("    println!(\"cargo:rerun-if-changed=build.rs\");\n"+slow, nil), meanwhile("memo.md", "x"), 1, nil, 0},
		{"the same, and the script names a file that is not there", buildWrites(alwaysRuns+slow, nil), meanwhile("memo.md", "x"), 2, nil, 0},
		{"fresh from a clone: a source that git ignores is made", buildWrites(made(same), map[string]string{".gitignore": "/target\n/src/made.rs\n", "src/lib.rs": "pub mod made;\npub mod user;\n"}), nil, 2, edit("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 2},
		{"fresh from a clone: a folder that git ignores is made", buildWrites("    fs::create_dir_all(\"gen\").unwrap();\n    fs::write(\"gen/out.txt\", \"x\").unwrap();\n", map[string]string{".gitignore": "/target\n/gen/\n"}), nil, 2, edit("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 2},
		{"somebody builds in a terminal meanwhile, and the script says nothing", buildWrites(slow, map[string]string{".gitignore": "/target\n"}), meanwhile("target/CACHEDIR.TAG", ""), 2, nil, 0},
		{"a source is edited just before it is compiled", buildWrites("    println!(\"cargo:rerun-if-changed=build.rs\");\n"+slow, nil), meanwhile("src/user.rs", "pub fn f() -> u32 { 2 }\n"), 1, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCheck(t, tc.files, ".")
			gitInit(t, c.root)
			runs := c.countRuns(t)
			if tc.during != nil {
				tc.during(t, c)
			}
			c.settled(t, "src/user.rs")
			if n := runs(); n > tc.first || n < 1 {
				t.Errorf("%d checks, want %d at most", n, tc.first)
			}
			if tc.do != nil {
				time.Sleep(300 * time.Millisecond) // more than right after the check
				n := runs()
				tc.do(t, c)
				time.Sleep(200 * time.Millisecond)
				c.settled(t, "src/user.rs")
				if n := runs() - n; n > tc.then || n < min(1, tc.then) {
					t.Errorf("then %d checks, want %d", n, tc.then)
				}
			}
			for _, a := range []ProblemAnswer{c.of("src/user.rs"), c.folder()} {
				if !passed(a) {
					t.Errorf("%s", brief(a))
				}
			}
		})
	}
}

// A file that comes after cargo has looked for it, and before the first look of
// the follower at a large folder, or right before "check now" is pressed again.
func TestCheckFileNobodyHasSeen(t *testing.T) {
	files := func() map[string]string {
		return map[string]string{"Cargo.toml": crate("demo", ""), "src/lib.rs": "pub fn f() {}\n", "tests/README.md": ""}
	}
	late := map[string]string{"tests/new.rs": "#[test]\nfn b() { demo::nowhere() }\n"}
	compiles := func(t *testing.T, c *checkFixture) {
		waitFor(t, 30*time.Second, "cargo to have looked", func() bool {
			b, _ := filepath.Glob(filepath.Join(c.m.checkCache(), "target/debug/.fingerprint/demo-*/invoked.timestamp"))
			return len(b) > 0
		})
	}
	t.Run("before the first look", func(t *testing.T) {
		all := files()
		for i := range 6000 {
			all[fmt.Sprintf("data/d%d/x.rs", i)] = "// x\n"
		}
		c := newCheck(t, all, ".")
		gitInit(t, c.root)
		c.of("src/lib.rs")
		compiles(t, c)
		writeFiles(t, c.root, late)
		c.judge(t, "src/lib.rs", false)
	})
	t.Run("pressed", func(t *testing.T) {
		c := newCheck(t, files(), ".")
		gitInit(t, c.root)
		c.interval = time.Hour
		c.remake(t, nil)
		c.m.CheckDisk(context.Background())
		c.m.SetProblems(settings.ProblemsManual)
		c.m.CheckNow(Rust)
		compiles(t, c)
		writeFiles(t, c.root, late)
		c.m.CheckNow(Rust)
		waitFor(t, 20*time.Second, "the checks", func() bool { return c.m.probs.check.ran() && !c.running() })
		if a := c.folder(); a.Errors != 1 || a.Stale {
			t.Errorf("%s", brief(a))
		}
	})
}

// The folder of a module comes while a check runs and is gone before its end, in
// two checks. That it was not there after the first says nothing of the second.
func TestCheckModuleFolderTriedTwice(t *testing.T) {
	const lib = "one/src/lib.rs"
	s := stagedBefore(t, map[string]string{lib: "pub mod sub;\n"})
	s.settled(t, lib)
	for i := range 2 {
		s.put(t, lib, strings.Repeat("// more\n", i+1)+"pub mod sub;\n")()
		if !s.during(t, map[int]func(){atWork: s.put(t, "one/src/sub/mod.rs", "pub fn f() {}\n"), read: func() { os.RemoveAll(filepath.Join(s.root, "one/src/sub")) }}) {
			t.Fatalf("no check %d", i+1)
		}
		if a, _ := s.settled(t, lib); passed(a) {
			t.Errorf("after check %d: %s", i+1, brief(a))
		}
	}
	s.judge(t, lib, false)
}

// The input of a build script that says nothing of what it reads comes when the
// check has listed the files, and before the script runs. It is followed from then
// on: nothing else tells that it is broken later.
func TestCheckFollowsInputThatCame(t *testing.T) {
	s := stagedBefore(t, nil)
	s.put(t, "one/build.rs", "fn main() {\n    if let Ok(s) = std::fs::read_to_string(\"schema.txt\") {\n        if s.contains(\"BAD\") {\n            panic!(\"schema\")\n        }\n    }\n}\n")()
	if !s.during(t, map[int]func(){atWork: s.put(t, "one/schema.txt", "ok")}) {
		t.Fatal("no check")
	}
	if a, _ := s.settled(t, "one/src/user.rs"); !passed(a) {
		t.Fatal(brief(a))
	}
	time.Sleep(300 * time.Millisecond)
	s.put(t, "one/schema.txt", "BAD")()
	time.Sleep(300 * time.Millisecond)
	s.judge(t, "one/src/user.rs", false)
}

// What cargo looks for outside of the folder, and nothing there names: it is gone
// for a check and comes back, or is written. No time is short here.
func TestCheckOutsideComesBack(t *testing.T) {
	const lib, dep = "#![allow(unexpected_cfgs)]\n#[cfg(bad)]\ncompile_error!(\"bad\");\npub fn f() {}\n", "[dependencies]\ndep = { path = \"../deps/dep\" }\n"
	shared := "[workspace]\nmembers = [\"dep\"]\nresolver = \"2\"\n"
	for name, tc := range map[string]struct {
		files      map[string]string
		file       string
		bad, other string // other is what is there in between, "" for nothing
	}{
		"the build script of a crate": {map[string]string{"Cargo.toml": crate("demo", dep)}, "../deps/dep/build.rs", "fn main() { panic!(\"no\") }\n", ""},
		"cargo's settings":            {nil, "../.cargo/config.toml", "[build]\nrustflags = [\"--cfg\", \"bad\"]\n", ""},
		"the workspace above":         {nil, "../Cargo.toml", "[workspace]\nmembers = []\n", ""},
		"the workspace of a crate":    {map[string]string{"Cargo.toml": crate("demo", dep), "../deps/dep/Cargo.toml": "[package]\nname = \"dep\"\nversion = \"0.1.0\"\nedition.workspace = true\n"}, "../deps/Cargo.toml", shared, shared + "[workspace.package]\nedition = \"2021\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"Cargo.toml": crate("demo", ""), "src/lib.rs": lib, "../deps/dep/Cargo.toml": crate("dep", ""), "../deps/dep/src/lib.rs": "pub fn one() {}\n"}
			maps.Copy(files, tc.files)
			if tc.other != "" {
				files[tc.file] = tc.other
			}
			c := newCheck(t, files, ".")
			gitInit(t, c.root)
			c.remake(t, nil)
			at := filepath.Join(c.root, tc.file)
			rest := func(good bool) {
				t.Helper()
				time.Sleep(300 * time.Millisecond)
				if a, _ := c.settled(t, "src/lib.rs"); passed(a) != good {
					t.Fatalf("want good %v: %s", good, brief(a))
				}
			}
			rest(true)
			writeFiles(t, c.root, map[string]string{tc.file: tc.bad})
			rest(false)
			if tc.other != "" {
				writeFiles(t, c.root, map[string]string{tc.file: tc.other})
			} else if err := os.Rename(at, at+".off"); err != nil {
				t.Fatal(err)
			}
			rest(true)
			if tc.other != "" {
				writeFiles(t, c.root, map[string]string{tc.file: tc.bad})
			} else if err := os.Rename(at+".off", at); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)
			c.judge(t, "src/lib.rs", false)
		})
	}
}

// A broken test file is away while cargo lists the targets, in the first check and
// between two looks of the follower: name, size, time and inode are as before.
func TestCheckAwayInTheFirst(t *testing.T) {
	c := newCheck(t, map[string]string{"Cargo.toml": crate("demo", ""), "src/lib.rs": "pub fn f() {}\n", "tests/README.md": "", "tests/it.rs": "#[test]\nfn a() { nowhere() }\n"}, ".")
	gitInit(t, c.root)
	c.interval = time.Hour
	bin, file, mark := filepath.Join(filepath.Dir(c.root), "bin"), filepath.Join(c.root, "tests/it.rs"), filepath.Join(t.TempDir(), "mark")
	shScript(t, filepath.Join(bin, "cargo"), "if [ \"$1\" = check ] && [ ! -e '"+mark+"' ]; then\n  : > '"+mark+"'\n  /bin/mv '"+file+"' '"+file+".bak'\n  '"+c.cargo+"' \"$@\"\n  code=$?\n  /bin/mv '"+file+".bak' '"+file+"'\n  exit $code\nfi\nexec '"+c.cargo+"' \"$@\"\n")
	c.remake(t, &Finder{PathEnv: bin + ":" + filepath.Dir(c.rustc), Only: true})
	c.m.CheckDisk(context.Background())
	c.judge(t, "src/lib.rs", false)
	if _, err := os.Stat(mark); err != nil {
		t.Error("it was not moved")
	}
}

// Only of a build script that ran may be said that something was written meanwhile.
func TestCheckScriptThatDidNotRun(t *testing.T) {
	c := newCheck(t, map[string]string{"Cargo.toml": crate("demo", ""), "src/lib.rs": "", "build.rs": "fn main() {}\n"}, ".")
	run := cargoRunner{m: c.m, target: filepath.Join(c.data, "none"), of: &checkRun{read: map[string]reading{}}}
	out := newCargoOut(c.m, c.root)
	out.scripts["demo"], out.manifest["demo"] = nil, filepath.Join(c.root, "Cargo.toml")
	reads := run.scriptReads(context.Background(), out, nil, time.Now())
	if len(reads) != 1 || len(reads[0].files) == 0 || !reads[0].ended.IsZero() {
		t.Errorf("%+v", reads)
	}
}

// The reason must not blame the build for what somebody else may have written.
func TestCheckReasonBlamesNobody(t *testing.T) {
	for _, s := range []string{writesAgain, renewsNoMore} {
		if strings.Contains(s, "빌드가") {
			t.Error(s)
		}
	}
}

// When something happened to a file: only the system says that, for a file that was
// put there with a time of its own as for one in a folder that was.
func TestTouches(t *testing.T) {
	d, _ := filepath.EvalSymlinks(t.TempDir())
	at := func(p string) string { return filepath.Join(d, p) }
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	writeFiles(t, d, map[string]string{"in/sub/a.rs": "a", "in/b.rs": "b", "other/sub/a.rs": "c", "far/x": ""})
	do(os.Symlink("a.rs", at("in/sub/link.rs")))
	do(os.Symlink("sub", at("in/to")))
	do(os.Symlink("round", at("in/round")))
	do(os.Symlink("way/x", at("in/way")))
	for _, tc := range []struct {
		name     string
		do       func()
		yes, not []string
	}{
		{"a new file", func() { writeFiles(t, d, map[string]string{"in/sub/new.rs": ""}) }, []string{"in/sub/new.rs", "in/sub", "in/sub/none.rs", "in/to/none.rs"}, []string{"in/sub/a.rs", "in/b.rs", "in/to/a.rs", "in/none/x.rs"}},
		{"written", func() { writeFiles(t, d, map[string]string{"in/sub/a.rs": "z"}) }, []string{"in/sub/a.rs", "in/to/a.rs", "in/sub/link.rs"}, []string{"in/b.rs", "in/sub/none.rs"}},
		{"given an old time", func() { do(os.Chtimes(at("in/b.rs"), time.Unix(1e9, 0), time.Unix(1e9, 0))) }, []string{"in/b.rs"}, []string{"in/sub/a.rs"}},
		{"its folder moved away and back", func() { do(os.Rename(at("in/sub"), at("in/tmp"))); do(os.Rename(at("in/tmp"), at("in/sub"))) }, []string{"in/sub/a.rs", "in/to/a.rs"}, []string{"in/b.rs"}},
		{"another folder over it", func() { do(os.Rename(at("in"), at("out"))); do(os.Rename(at("out"), at("in"))) }, []string{"in/sub/a.rs", "in/b.rs", "in/none/x.rs"}, []string{"other/sub/a.rs"}},
		{"a link to its folder made anew", func() { do(os.Remove(at("in/to"))); do(os.Symlink("../other/sub", at("in/to"))) }, []string{"in/to/a.rs"}, []string{"in/sub/a.rs", "other/sub/a.rs"}},
		{"where the link leads moved", func() { do(os.Rename(at("other"), at("tmp"))); do(os.Rename(at("tmp"), at("other"))) }, []string{"in/to/a.rs", "other/sub/a.rs"}, []string{"in/sub/a.rs"}},
		{"taken away", func() { do(os.Remove(at("in/b.rs"))) }, []string{"in/b.rs"}, []string{"in/sub/a.rs"}},
		{"with its folder", func() { do(os.RemoveAll(at("in/sub"))) }, []string{"in/sub/a.rs"}, []string{"other/sub/a.rs"}},
	} {
		time.Sleep(2 * time.Millisecond)
		t0 := time.Now()
		time.Sleep(2 * time.Millisecond)
		tc.do()
		seen := touches{}
		for _, p := range tc.yes {
			if !seen.of(at(p)).After(t0) {
				t.Errorf("%s: %s is not touched", tc.name, p)
			}
		}
		for _, p := range tc.not {
			if seen.of(at(p)).After(t0) {
				t.Errorf("%s: %s is touched", tc.name, p)
			}
		}
	}
	for _, p := range []string{"in/round", "in/way", "in/round/x", "in/way/x"} { // links that lead back
		touches{}.of(at(p))
	}
	if whole := time.Unix(100, 0); !changeTime(syscall.NsecToTimespec(whole.UnixNano())).Equal(time.Unix(101, 0)) || !changeTime(syscall.NsecToTimespec(whole.UnixNano()+5)).Equal(time.Unix(100, 5)) {
		t.Error("a time in whole seconds is not taken for the end of its second")
	}
}

package lsp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// rest asks, as the screen does, until no check has begun for a while, and gives
// how many there were since n.
func (c *checkFixture) rest(t *testing.T, rel string, runs func() int, n int) int {
	t.Helper()
	since := time.Now()
	for end := time.Now().Add(30 * time.Second); time.Since(since) < time.Second; time.Sleep(20 * time.Millisecond) {
		if a := c.of(rel); a.State != CheckDone || a.Stale || c.running() {
			since = time.Now()
		}
		if time.Now().After(end) {
			t.Errorf("it goes on: %d checks in 30 s", runs()-n)
			break
		}
	}
	return runs() - n
}

const (
	alwaysRuns = "    println!(\"cargo:rerun-if-changed=not/there\");\n"
	theTime    = "std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap().as_nanos()"
)

// buildWrites is a crate whose build script has the lines build.
func buildWrites(build string, more map[string]string) map[string]string {
	files := map[string]string{"Cargo.toml": crate("demo", ""), "src/lib.rs": "pub mod user;\n", "src/user.rs": "pub fn f() {}\n", "build.rs": "#![allow(unused)]\nuse std::fs;\nfn main() {\n" + build + "}\n"}
	for k, v := range more {
		files[k] = v
	}
	return files
}

// A build script that writes files, and has them written again by the check that
// they ask for. What its reader read after that, or nobody reads, is no reason for
// another check, whatever the text; the rest asks for five more and no others, and
// then nothing is passed off as checked.
func TestCheckEndsThoughTheBuildWrites(t *testing.T) {
	sys := "#![allow(unused)]\n#[cfg(target_os = \"macos\")]\nmod macos;\n#[cfg(target_os = \"linux\")]\nmod linux;\npub mod user;\n"
	common := func(build string) map[string]string {
		return map[string]string{
			"a/Cargo.toml": crate("a", "[dependencies]\ncommon = { path = \"../common\" }\n"), "a/src/lib.rs": "pub mod user;\n", "a/src/user.rs": "pub fn f() { common::f() }\n",
			"b/Cargo.toml": crate("b", "[dependencies]\ncommon = { path = \"../common\" }\n"), "b/src/lib.rs": "pub fn f() { common::f() }\n",
			"common/Cargo.toml": crate("common", ""), "common/src/lib.rs": "pub const T: &str = include_str!(\"../stamp.txt\");\npub fn f() {}\n", "common/stamp.txt": "x",
			"common/build.rs": "fn main() {\n" + alwaysRuns + build + "}\n",
		}
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
		locks []string
		held  bool
	}{
		{"control: runs always, writes nothing", buildWrites(alwaysRuns, nil), nil, false},
		{"code for each system, ignored", buildWrites(alwaysRuns+"    for os in [\"macos\", \"linux\"] { fs::write(format!(\"src/{os}.rs\"), \"pub const N: u32 = 1;\\n\").unwrap(); }\n",
			map[string]string{".gitignore": "/src/macos.rs\n/src/linux.rs\n", "src/lib.rs": sys}), nil, false},
		{"code that nothing compiles, listed", buildWrites(alwaysRuns+"    fs::create_dir_all(\"gen\").unwrap(); fs::write(\"gen/made.rs\", \"pub fn made() {}\\n\").unwrap();\n", nil), nil, false},
		{"an input of two workspaces, the same again", common("    std::fs::write(\"stamp.txt\", \"x\").unwrap();\n"), []string{"a", "b", "common"}, false},
		{"a new name each time in the folder it reads", buildWrites("    println!(\"cargo:rerun-if-changed=assets\");\n    fs::create_dir_all(\"assets\").unwrap(); fs::write(format!(\"assets/{}.txt\", "+theTime+"), \"x\").unwrap();\n", nil), nil, true},
		{"another text each time, ignored and compiled", buildWrites(alwaysRuns+"    fs::write(\"src/made.rs\", format!(\"pub const T: u128 = {};\\n\", "+theTime+")).unwrap();\n",
			map[string]string{".gitignore": "/src/made.rs\n", "src/lib.rs": "pub mod made;\npub mod user;\n"}), nil, false},
		{"another text each time, ignored, and nothing compiles it", buildWrites(alwaysRuns+"    fs::create_dir_all(\"gen\").unwrap(); fs::write(\"gen/made.rs\", format!(\"// {}\\n\", "+theTime+")).unwrap();\n",
			map[string]string{".gitignore": "/gen/\n"}), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locks, look := tc.locks, "a/src/user.rs"
			if locks == nil {
				locks, look = []string{"."}, "src/user.rs"
			}
			c := newCheck(t, tc.files, locks...)
			gitInit(t, c.root)
			count := c.countRuns(t)
			runs := func() int { return count() / len(locks) }
			folder := func() ProblemAnswer { return c.m.FolderProblems(context.Background(), Rust) }
			says := func(what string) {
				t.Helper()
				for _, a := range []ProblemAnswer{c.of(look), folder()} {
					held := a.File == CoverPartial && !a.Whole && a.FileReason == writesAgain && a.Errors == 0
					if a.State != CheckDone || a.Stale || a.Manual || held != tc.held || saysNothingWrong(a) == tc.held {
						t.Errorf("%s: %s", what, brief(a))
					}
				}
			}
			n := c.rest(t, look, runs, 0)
			t.Logf("%d checks", n)
			if tc.held && n != 1+maxOwn || !tc.held && n > 2 {
				t.Errorf("%d checks", n)
			}
			says("at rest")
			if !tc.held {
				return
			}
			// what the build did not do asks again, each time as at first
			for _, does := range []struct {
				what string
				do   func()
			}{
				{"a source", func() { writeFiles(t, c.root, map[string]string{look: "pub fn f() -> u32 { \"x\" }\n"}) }},
				{"the source repaired", func() { writeFiles(t, c.root, map[string]string{look: "pub fn f() {}\n"}) }},
				{"check now", func() { c.m.CheckNow(Rust) }},
				{"the setting", func() { c.m.SetProblems(settings.ProblemsManual); c.m.SetProblems(settings.ProblemsAuto) }},
			} {
				time.Sleep(200 * time.Millisecond) // more than right after the check
				n := runs()
				does.do()
				waitFor(t, 5*time.Second, does.what+": a check", func() bool { c.of(look); return runs() > n })
				if n := c.rest(t, look, runs, n); n < maxOwn || n > 1+maxOwn {
					t.Errorf("%s: %d checks", does.what, n)
				}
				if does.what == "a source" {
					if a := c.of(look); a.Errors != 1 || a.State != CheckDone || a.Stale {
						t.Errorf("with an error: %s", brief(a))
					}
				} else {
					says(does.what)
				}
			}
		})
	}
}

// The files outside the folder and the inputs of build scripts are still looked
// at when the build's own writing begins no check any more.
func TestCheckHeldSeesOthersOutside(t *testing.T) {
	c := newCheck(t, buildWrites("    println!(\"cargo:rerun-if-changed=assets\");\n    println!(\"cargo:rerun-if-changed=schema.txt\");\n    fs::write(format!(\"assets/{}.txt\", "+theTime+"), \"x\").unwrap();\n",
		map[string]string{"assets/a.txt": "", "schema.txt": "x"}), ".")
	gitInit(t, c.root)
	runs := c.countRuns(t)
	if n := c.rest(t, "src/user.rs", runs, 0); n != 1+maxOwn {
		t.Fatalf("%d checks", n)
	}
	time.Sleep(300 * time.Millisecond)
	c.moves(t, "src/user.rs", runs, map[string]string{"schema.txt": "y"})
	n := runs()
	if n := c.rest(t, "src/user.rs", runs, n); n == 0 {
		t.Error("no check")
	}
}

// Somebody who writes sources only while checks run, each time after they were
// read: the checks go on, and the last text is the one that is told of.
func TestCheckGoesOnWhileSourcesChange(t *testing.T) {
	for name, write := range map[string]func(i int) (string, string){
		"another text": func(i int) (string, string) { return "src/user.rs", fmt.Sprintf("pub fn f() -> u32 { %d }\n", i) },
		"a new file":   func(i int) (string, string) { return fmt.Sprintf("src/n%d.rs", i), "pub fn n() {}\n" },
	} {
		t.Run(name, func(t *testing.T) {
			mark := filepath.Join(t.TempDir(), "mark")
			c := newCheck(t, map[string]string{
				"Cargo.toml": crate("demo", "[workspace]\nmembers = [\"last\"]\n"), "src/lib.rs": "pub mod user;\n", "src/user.rs": "pub fn f() {}\n",
				"last/Cargo.toml": crate("last", "[build-dependencies]\ndemo = { path = \"..\" }\n"), "last/src/lib.rs": "",
				"last/build.rs": "fn main() {\n" + alwaysRuns + "    std::fs::write(r\"" + mark + "\", \"\").unwrap();\n    std::thread::sleep(std::time::Duration::from_millis(300));\n}\n",
			}, ".")
			gitInit(t, c.root)
			runs := c.countRuns(t)
			i := 0
			for end := time.Now().Add(time.Minute); i < 5 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if a := c.of("src/user.rs"); strings.Contains(a.FileReason, writesAgain) {
					t.Fatalf("after %d: %s", i, brief(a))
				}
				if _, err := os.Stat(mark); err == nil && c.running() { // the build script waits
					os.Remove(mark)
					i++
					rel, text := write(i)
					writeFiles(t, c.root, map[string]string{rel: text})
				}
			}
			if i < 5 || runs() < 5 {
				t.Fatalf("%d checks for %d changes", runs(), i)
			}
			c.rest(t, "src/user.rs", runs, runs())
			if a := c.of("src/user.rs"); !saysNothingWrong(a) || a.Stale {
				t.Errorf("at rest: %s", brief(a))
			}
			if n := runs(); n > 7 {
				t.Errorf("%d checks for 5 changes", n)
			}
		})
	}
}

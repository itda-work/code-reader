package lsp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// renewFast makes the pauses of renew.go short.
func renewFast(t *testing.T) {
	quiet, most, begin := renewQuiet, renewMost, renewBegin
	t.Cleanup(func() { renewQuiet, renewMost, renewBegin = quiet, most, begin })
	renewQuiet, renewMost, renewBegin = 400*time.Millisecond, 4*time.Second, 500*time.Millisecond
}

// renews opens the folder of fakeManager with a server that can be asked to read
// and build again, or that knows no such question.
func renews(t *testing.T, mode string, files map[string]string, with ...func(*Options)) (f *fixture, asked func(method string) int) {
	renewFast(t)
	f, log, s := quiescentFake(t, mode, with...)
	writeFiles(t, f.root, files)
	gitInit(t, f.root)
	ready(t, f, s)
	time.Sleep(200 * time.Millisecond)
	f.settle(t, Rust, 10*time.Second)
	f.m.CheckDisk(context.Background()) // the follower's first look
	return f, func(method string) int { return strings.Count(readLog(log), "got "+method+"\n") }
}

// When the Cargo.toml or the Cargo.lock of any crate comes, changes or goes,
// rust-analyzer reads the project again, once for changes that follow one
// another, and nothing is final from the change on until it has.
func TestRustReadsTheProjectAgain(t *testing.T) {
	told := make(chan struct{}, 100) // the screen is told of a change
	f, asked := renews(t, "renews", map[string]string{"Cargo.toml": "a\n", "gone/Cargo.toml": "a\n", "b.rs": "fn b() {}\n"}, func(o *Options) { o.OnChanged = func(Changed) { told <- struct{}{} } })
	for len(told) > 0 { // of the files made at first
		<-told
	}
	for _, c := range []struct {
		what string
		do   []func()
		want int
	}{
		{"another file", []func(){func() { writeFiles(t, f.root, map[string]string{"b.rs": "fn c() {}\n"}) }}, 0},
		{"changed", []func(){func() { writeFiles(t, f.root, map[string]string{"Cargo.toml": "b\n"}) }}, 1},
		{"changed again", []func(){func() { writeFiles(t, f.root, map[string]string{"Cargo.toml": "c\n"}) }}, 1},
		{"a new crate, then its lock file, then another file", []func(){
			func() { writeFiles(t, f.root, map[string]string{"new/Cargo.toml": "a\n"}) },
			func() { writeFiles(t, f.root, map[string]string{"Cargo.lock": "a\n"}) },
			func() { writeFiles(t, f.root, map[string]string{"new/lib.rs": "\n"}) }}, 1},
		{"one is gone", []func(){func() { os.Remove(filepath.Join(f.root, "gone/Cargo.toml")) }}, 1},
	} {
		n := asked(readAgain)
		for _, do := range c.do {
			do()
			// a file that is gone is seen when the folder is listed again, which is not at every check
			select {
			case <-told:
				if st := f.m.Status(Rust).State; (st == StateReady) != (c.want == 0) {
					t.Errorf("%s: %s when the screen was told", c.what, st)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: the change was not seen", c.what)
			}
			time.Sleep(200 * time.Millisecond)
		}
		f.settle(t, Rust, 5*time.Second)
		if got := asked(readAgain) - n; got != c.want {
			t.Errorf("%s: asked %d times when it was ready again, want %d", c.what, got, c.want)
		}
		time.Sleep(700 * time.Millisecond)
		if got := asked(readAgain) - n; got != c.want {
			t.Errorf("%s: asked %d times", c.what, got)
		}
	}
	n := asked(readAgain)
	writeFiles(t, f.root, map[string]string{"Cargo.toml": "c\n"}) // written, but the text it had
	f.m.CheckDisk(context.Background())
	if time.Sleep(700 * time.Millisecond); asked(readAgain) != n {
		t.Error("asked though the text is the same")
	}
	if asked(buildAgain) != 0 {
		t.Errorf("built again %d times", asked(buildAgain))
	}
}

// A macro that changed is built again; the user need not do anything.
func TestRustBuildsMacrosAgain(t *testing.T) {
	f, asked := renews(t, "renews", map[string]string{"Cargo.toml": "a\n"})
	s := f.m.Servers()[Rust]
	for i := range 4 { // each time after a change of a source
		writeFiles(t, f.root, map[string]string{"x.rs": fmt.Sprintf("fn main() {} // %d\n", i)})
		f.m.CheckDisk(context.Background())
		s.conn.Notify("test/macro", nil)
		waitFor(t, 5*time.Second, "it to be built", func() bool { return asked(buildAgain) == i+1 })
		if st := f.settle(t, Rust, 5*time.Second); st.Message != "" {
			t.Errorf("%+v", st)
		}
	}
}

// A build that writes a file with another text each time does not have the project
// read for ever, whether git lists that file or not.
func TestRustRenewsEnd(t *testing.T) {
	for name, ignore := range map[string]string{"ignored": "/gen/\n", "listed": ""} {
		t.Run(name, func(t *testing.T) { rustRenewsEnd(t, ignore) })
	}
}

func rustRenewsEnd(t *testing.T, ignore string) {
	f, asked := renews(t, "renews", map[string]string{"Cargo.toml": "a\n", ".gitignore": ignore, "gen/Cargo.toml": "a\n"})
	writeFiles(t, f.root, map[string]string{"writes": "gen/Cargo.toml"}) // not when it starts
	time.Sleep(time.Second)                                              // more than right after what it built then
	for i, rel := range []string{"Cargo.toml", "Cargo.toml", "x.rs"} {   // any source
		n := asked(readAgain)
		writeFiles(t, f.root, map[string]string{rel: fmt.Sprintf("// %d\n", i)})
		f.m.CheckDisk(context.Background())
		if st := f.m.Status(Rust); st.State != StateIndexing {
			t.Errorf("after a change of %s: %+v", rel, st)
		}
		waitFor(t, 15*time.Second, "it to end", func() bool { return f.m.Status(Rust).Message == renewsNoMore })
		time.Sleep(time.Second)
		if got, st := asked(readAgain)-n, f.m.Status(Rust); got != 1+maxOwn || st.State != StateReady {
			t.Errorf("asked %d times; %+v", got, st)
		}
		if a := f.m.References(context.Background(), "x.rs", Position{Line: 1}); a.State != AnswerProvisional || a.Reason == "" {
			t.Errorf("%s %q", a.State, a.Reason)
		}
	}
}

// A rust-analyzer that knows neither question is ready again all the same, and
// says what is wrong.
func TestRustCannotRenew(t *testing.T) {
	f, asked := renews(t, "quiescent", map[string]string{"Cargo.toml": "a\n"})
	s := f.m.Servers()[Rust]
	writeFiles(t, f.root, map[string]string{"Cargo.toml": "b\n"})
	f.m.CheckDisk(context.Background())
	waitFor(t, 5*time.Second, "it to be asked", func() bool { return asked(readAgain) == 1 })
	if st := f.settle(t, Rust, 5*time.Second); st.Message != "" {
		t.Errorf("%+v", st)
	}
	s.conn.Notify("test/macro", nil)
	waitFor(t, 5*time.Second, "it to be asked", func() bool { return asked(buildAgain) == 1 })
	if st := f.settle(t, Rust, 5*time.Second); st.Message != macrosChangedWhy {
		t.Errorf("%+v", st)
	}
}

// lockFile writes the Cargo.lock as the user would, or fails to.
func lockFile(t *testing.T, root string) {
	t.Helper()
	cargo, _ := needCargo(t)
	cmd := exec.Command(cargo, "generate-lockfile", "--offline")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

// openRustFolder opens a folder with rust-analyzer itself.
func openRustFolder(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	needServer(t, Rust)
	f := newFixtureWith(t, files, true, func(o *Options) { o.Finder = &Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin", Only: true} })
	lockFile(t, f.root)
	return f
}

// A crate added to an open workspace is among the uses. What rust-analyzer runs
// to read the project again has what it was started with: no network, nothing
// written beside the sources, Cargo.lock left as it is.
func TestRustAnalyzerSeesNewCrate(t *testing.T) {
	top := func(members string) string { return "[workspace]\nresolver = \"2\"\nmembers = [" + members + "]\n" }
	for name, c := range map[string]struct{ before, after string }{
		"members by a pattern":  {top(`"crates/*"`), ""},
		"named":                 {top(`"crates/a"`), top(`"crates/a", "crates/b"`)},
		"named, with a package": {crate("top", top(`"crates/a"`)), crate("top", top(`"crates/a", "crates/b"`))},
	} {
		t.Run(name, func(t *testing.T) {
			f := openRustFolder(t, map[string]string{"Cargo.toml": c.before, "src/lib.rs": "", "crates/a/Cargo.toml": crate("a", ""),
				"crates/a/src/lib.rs": "pub fn helper() -> u32 { 1 }\npub fn n() -> u32 { helper() }\n"})
			env := filepath.Join(t.TempDir(), "env")
			const file = "crates/a/src/lib.rs"
			f.m.Viewed(file)
			f.settle(t, Rust, 2*time.Minute)
			at := f.posOf(t, file, "helper", 0)
			f.waitRefs(t, file, at, 1, 20*time.Second)
			f.m.CheckDisk(context.Background())

			more := map[string]string{"crates/b/Cargo.toml": crate("b", "[dependencies]\na = { path = \"../a\" }\n"), "crates/b/src/lib.rs": "pub fn m() -> u32 { a::helper() }\n",
				"crates/b/build.rs": "fn main() { let v = |k| std::env::var(k).unwrap_or_default(); std::fs::write(r\"" + env + "\", format!(\"{}\\n{}\\n{}\", v(\"CARGO_NET_OFFLINE\"), v(\"CARGO_TARGET_DIR\"), v(\"OUT_DIR\"))).unwrap(); }\n"}
			if c.after != "" {
				more["Cargo.toml"] = c.after
			}
			writeFiles(t, f.root, more)
			lockFile(t, f.root)
			f.m.CheckDisk(context.Background())
			if a := f.m.References(context.Background(), file, at); a.State == AnswerFinal && len(a.Items) != 2 {
				t.Errorf("right after the change: %s %v", a.State, locKeys(a))
			}
			f.waitRefs(t, file, at, 2, time.Minute)
			waitFor(t, 20*time.Second, "the build script of the new crate", func() bool { _, err := os.Stat(env); return err == nil })
			cache := filepath.Join(f.data, "cache") + "/"
			if v := strings.Split(readLog(env), "\n"); v[0] != "true" || !strings.HasPrefix(v[1], cache) || !strings.HasPrefix(v[2], cache) {
				t.Errorf("it ran with %q", v)
			}

			// a crate that the lock file does not know
			lock := readLog(filepath.Join(f.root, "Cargo.lock"))
			writeFiles(t, f.root, map[string]string{"crates/b/Cargo.toml": crate("b", "[dependencies]\na = { path = \"../a\" }\nzz-not-there = \"1\"\n")})
			f.m.CheckDisk(context.Background())
			waitFor(t, time.Minute, "it to say what is wrong", func() bool { st := f.m.Status(Rust); return st.State == StateReady && st.Message != "" })
			if st := f.m.Status(Rust); !strings.Contains(st.Message, "Cargo.lock") && !strings.Contains(st.Message, "네트워크") {
				t.Errorf("%q", st.Message)
			}
			if _, err := os.Stat(filepath.Join(f.root, "target")); err == nil || readLog(filepath.Join(f.root, "Cargo.lock")) != lock {
				t.Error("something was written into the folder")
			}
		})
	}
}

// A macro that changed is built again, and what it makes now is seen. Broken, it
// is said that the project is not whole.
func TestRustAnalyzerBuildsMacros(t *testing.T) {
	mac := func(calls string) string {
		return "use proc_macro::TokenStream;\n#[proc_macro]\npub fn make(_: TokenStream) -> TokenStream { \"pub fn made() -> u32 { " + calls + " }\".parse().unwrap() }\n"
	}
	f := openRustFolder(t, map[string]string{
		"Cargo.toml":     crate("top", "[workspace]\nmembers = [\"mac\"]\n[dependencies]\nmac = { path = \"mac\" }\n"),
		"src/lib.rs":     "pub fn helper() -> u32 { 1 }\npub fn n() -> u32 { helper() + made() }\nmac::make!();\n",
		"mac/Cargo.toml": crate("mac", "[lib]\nproc-macro = true\n"), "mac/src/lib.rs": mac("1"),
	})
	const file = "src/lib.rs"
	f.m.Viewed(file)
	f.settle(t, Rust, 2*time.Minute)
	at := f.posOf(t, file, "helper", 0)
	f.waitRefs(t, file, at, 1, 20*time.Second)
	f.m.CheckDisk(context.Background())
	for _, text := range []string{"// a comment\n" + mac("1"), mac("1")} {
		writeFiles(t, f.root, map[string]string{"mac/src/lib.rs": text})
		f.m.CheckDisk(context.Background())
		waitFor(t, 5*time.Second, "it to begin", func() bool { return f.m.Status(Rust).State == StateIndexing })
		if st := f.settle(t, Rust, time.Minute); st.Message != "" {
			t.Errorf("%+v", st)
		}
		if a := f.m.References(context.Background(), file, at); a.State != AnswerFinal || len(a.Items) != 1 {
			t.Errorf("%s %q %v", a.State, a.Reason, locKeys(a))
		}
	}
	// what it makes has another name now
	writeFiles(t, f.root, map[string]string{"mac/src/lib.rs": strings.Replace(mac("1"), "fn made", "fn other", 1)})
	made := f.posOf(t, file, "made", 0)
	waitFor(t, time.Minute, "made to be gone", func() bool {
		a := f.m.Definition(context.Background(), file, made)
		return a.State == AnswerFinal && len(a.Items) == 0
	})
	writeFiles(t, f.root, map[string]string{"mac/src/lib.rs": mac("1") + "}\n"})
	waitFor(t, time.Minute, "it to say what is wrong", func() bool { st := f.m.Status(Rust); return st.State == StateReady && st.Message != "" })
	if a := f.m.References(context.Background(), file, at); a.State != AnswerProvisional {
		t.Errorf("with a broken macro: %s", a.State)
	}
}

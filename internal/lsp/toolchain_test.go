package lsp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/watch"
)

// rust-analyzer builds the build scripts and the procedural macros. Where the
// repository names a build.build-dir, that output went into the folder in spite
// of CARGO_TARGET_DIR.
func TestRustAnalyzerOutputStaysOut(t *testing.T) {
	needServer(t, Rust)
	needCargo(t)
	sp := Builtin[Rust][0]
	for _, tc := range []struct {
		name string
		env  func(string, map[string]string) []string
		in   bool // output in the folder
	}{
		{"the app's settings", rustEnv, false},
		{"control: without CARGO_BUILD_BUILD_DIR", func(cache string, tools map[string]string) []string {
			return slices.DeleteFunc(rustEnv(cache, tools), func(s string) bool { return strings.HasPrefix(s, "CARGO_BUILD_BUILD_DIR=") })
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CARGO_HOME", filepath.Join(home, "cargo"))
			canary := filepath.Join(home, "canary.txt")
			files := rustFixture(canary)
			files[".cargo/config.toml"] = "[build]\nbuild-dir = \"made-build\"\n"
			f := newFixture(t, files, true)
			before := names(t, f.root)
			f.m.Close()
			other := sp
			other.Env = tc.env
			old := Builtin[Rust]
			Builtin[Rust] = []Spec{other}
			defer func() { Builtin[Rust] = old }()
			f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"), Interval: 200 * time.Millisecond,
				Finder: &Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin", Only: true}})
			defer f.m.Close()
			f.m.Viewed("src/lib.rs")
			if st := f.settle(t, Rust, 3*time.Minute); st.State != StateReady {
				t.Fatalf("status %+v", st)
			}
			if readLog(canary) == "" {
				t.Fatal("control: the build script did not run, so nothing was built")
			}
			made := slices.DeleteFunc(names(t, f.root), func(n string) bool { return slices.Contains(before, n) })
			if (len(made) > 0) != tc.in {
				t.Errorf("made in the folder: %d %.300v", len(made), made)
			}
		})
	}
}

// On a machine that has rustup's cargo and rustc only, a rust-toolchain.toml that
// names a toolchain by its path would have rust-analyzer run what is there.
func TestRustAnalyzerToolchainFile(t *testing.T) {
	cargo, _ := needCargo(t)
	home, _ := os.UserHomeDir()
	proxies := filepath.Join(home, ".cargo", "bin")
	if !standIns(filepath.Join(proxies, "cargo")) || !standIns(filepath.Join(proxies, "rustc")) {
		t.Skip("no rustup on this machine")
	}
	ra, ok := Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin", Only: true}.Look("rust-analyzer")
	if !ok || standIns(ra) {
		t.Skip("no rust-analyzer outside rustup")
	}
	dist, conns := localServer(t)
	rustup := t.TempDir()
	t.Setenv("RUSTUP_HOME", rustup)
	t.Setenv("RUSTUP_DIST_SERVER", dist)
	t.Setenv("RUSTUP_UPDATE_ROOT", dist+"/rustup")
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	// the user's own toolchain, which rustup's stand-ins run without the file
	for _, p := range []string{"cargo", "rustc"} {
		shScript(t, filepath.Join(rustup, "toolchains/mine/bin", p), "exec '"+filepath.Join(filepath.Dir(cargo), p)+"' \"$@\"\n")
	}
	os.MkdirAll(filepath.Join(rustup, "toolchains/mine/lib"), 0o755)
	writeFiles(t, rustup, map[string]string{"settings.toml": "version = \"12\"\ndefault_toolchain = \"mine\"\n"})

	const file = "rust-toolchain.toml"
	for _, tc := range []struct{ name, dir string }{{"in the opened folder", "."}, {"in a crate below it", "one"}} {
		t.Run(tc.name, func(t *testing.T) {
			canary := filepath.Join(t.TempDir(), "canary")
			in := func(rel string) string { return filepath.Join(tc.dir, rel) }
			f := newFixture(t, map[string]string{in("Cargo.toml"): crate("p", ""), in("Cargo.lock"): "version = 4\n\n[[package]]\nname = \"p\"\nversion = \"0.1.0\"\n",
				in("src/lib.rs"): "pub fn a() {}\n"}, true)
			own := filepath.Join(f.root, "tc")
			for _, p := range []string{"cargo", "rustc"} {
				shScript(t, filepath.Join(own, "bin", p), "echo "+p+" >> '"+canary+"'\nexec '"+filepath.Join(filepath.Dir(cargo), p)+"' \"$@\"\n")
			}
			os.MkdirAll(filepath.Join(own, "lib"), 0o755)
			names := map[string]string{in(file): "[toolchain]\npath = \"" + own + "\"\n"}
			tools := map[string]string{"cargo": filepath.Join(proxies, "cargo"), "rustc": filepath.Join(proxies, "rustc")}
			forget := func() { os.Remove(canary) }
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			// controls: rust-analyzer started past the check, with the file there,
			// and with the file coming later
			s := newServer(Builtin[Rust][0], ra, tools, f.repo, f.trust, filepath.Join(f.data, "control"), nil, new(builds), func(Status) {})
			if st := s.WaitSettled(ctx); st.State != StateReady || st.Message != "" {
				t.Fatalf("with the user's own toolchain: %+v", st)
			}
			if got := ranIn(canary); len(got) != 0 {
				t.Fatalf("control: ran %v with no file", got)
			}
			writeFiles(t, f.root, names)
			writeFiles(t, f.root, map[string]string{in("Cargo.toml"): crate("p", "[features]\none = []\n")}) // the same text again would not count as a change
			s.FilesChanged([]watch.Change{{Path: filepath.ToSlash(in(file)), Kind: watch.Created}, {Path: filepath.ToSlash(in("Cargo.toml")), Kind: watch.Changed}})
			waitFor(t, time.Minute, "control: rust-analyzer to run the repository's compiler after a change", func() bool { return len(ranIn(canary)) > 0 })
			s.Stop()
			forget()
			s = newServer(Builtin[Rust][0], ra, tools, f.repo, f.trust, filepath.Join(f.data, "control2"), nil, new(builds), func(Status) {})
			s.WaitSettled(ctx)
			s.Stop()
			if got := ranIn(canary); len(got) == 0 {
				t.Error("control: rust-analyzer did not run the repository's compiler")
			}
			forget()

			f.m.Close()
			f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"), Interval: 100 * time.Millisecond,
				Finder:  &Finder{PathEnv: proxies + ":/usr/bin:/bin", Only: true},
				Servers: map[string]settings.LanguageServer{"rust": {Command: ra}}})
			defer f.m.Close()
			f.m.Viewed(filepath.ToSlash(in("src/lib.rs")))
			refusedNow := func() bool {
				st := f.m.Status(Rust)
				return st.State == StateMissing && st.Message == ownToolchainWhy
			}
			if _, st := f.m.Ensure(Rust); !refusedNow() {
				t.Errorf("with the file there: %+v", st)
			}
			// the file goes away, and comes back while the server runs
			os.Remove(filepath.Join(f.root, in(file)))
			f.m.Viewed(filepath.ToSlash(in("src/lib.rs")))
			if st := f.m.WaitSettled(ctx, Rust); st.State != StateReady {
				t.Fatalf("without the file: %+v", st)
			}
			f.m.CheckDisk(context.Background())
			writeFiles(t, f.root, names)
			waitFor(t, 20*time.Second, "the server let go", refusedNow)
			time.Sleep(500 * time.Millisecond)
			if got := ranIn(canary); len(got) != 0 {
				t.Errorf("the repository's toolchain ran: %v", got)
			}
			if n := conns.Load(); n != 0 {
				t.Errorf("%d connections", n)
			}
		})
	}
}

// Every way to name a toolchain by its path that rustup obeys. The control is
// rustup itself: the ones it runs must be seen, and what people write otherwise
// must not be taken for one.
func TestOwnToolchainForms(t *testing.T) {
	cargo, _ := needCargo(t)
	home, _ := os.UserHomeDir()
	proxy := filepath.Join(home, ".cargo", "bin", "cargo")
	if !standIns(proxy) {
		t.Skip("no rustup on this machine")
	}
	dist, _ := localServer(t)
	t.Setenv("RUSTUP_HOME", t.TempDir())
	t.Setenv("RUSTUP_DIST_SERVER", dist)
	t.Setenv("RUSTUP_UPDATE_ROOT", dist+"/rustup")
	t.Setenv("RUSTUP_AUTO_INSTALL", "0")
	for _, tc := range []struct {
		name, file, text string
		own              bool
	}{
		{"path", "rust-toolchain.toml", "[toolchain]\npath = \"TC\"\n", true},
		{"quoted", "rust-toolchain.toml", "[toolchain]\n'path'\t= 'TC'\n", true},
		{"escaped", "rust-toolchain.toml", "[toolchain]\n\"p\\u0061th\" = \"TC\"\n", true},
		{"escaped, dotted", "rust-toolchain.toml", "\"toolchain\".\"\\u0070ath\" = \"TC\"\n", true},
		{"inline table", "rust-toolchain.toml", "toolchain = { path = \"TC\" }\n", true},
		{"old name, escaped", "rust-toolchain", "[toolchain]\n\"p\\u0061th\" = \"TC\"\n", true},
		{"one line", "rust-toolchain", "TC\n", true},
		{"one line, spaces", "rust-toolchain", " \u00a0\u2003TC", true},
		{"a version", "rust-toolchain", "1.80.0\n", false},
		{"a channel", "rust-toolchain", "nightly-2026-01-01", false},
		{"a table", "rust-toolchain.toml", "# /usr/share, see path\n[toolchain]\nchannel = \"1.80.0\"\ncomponents = [\"rustfmt\"]\ntargets = [\"wasm32-unknown-unknown\"]\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, canary := t.TempDir(), filepath.Join(t.TempDir(), "canary")
			own := filepath.Join(dir, "tc")
			for _, p := range []string{"cargo", "rustc"} {
				shScript(t, filepath.Join(own, "bin", p), "echo "+p+" >> '"+canary+"'\nexec '"+filepath.Join(filepath.Dir(cargo), p)+"' \"$@\"\n")
			}
			writeFiles(t, dir, map[string]string{tc.file: strings.ReplaceAll(tc.text, "TC", own)})
			cmd := exec.Command(proxy, "--version")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			t.Logf("control: %v %.200s", err, out)
			if ran := len(ranIn(canary)) > 0; ran != tc.own {
				t.Errorf("control: the repository's cargo ran: %v", ran)
			}
			if got := ownToolchain(dir); got != tc.own {
				t.Errorf("seen: %v", got)
			}
		})
	}
}

// Ready, but nothing or not everything was loaded: places are left out.
func TestRustAnalyzerCouldNotLoad(t *testing.T) {
	needServer(t, Rust)
	for name, c := range map[string]struct {
		toml string
		uses int
	}{
		"loaded":  {crate("one", ""), 1},
		"broken":  {"[package\n", 0},
		"offline": {crate("one", "[dependencies]\nzz-not-there = \"1\"\n"), 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixtureWith(t, map[string]string{"Cargo.toml": c.toml, "Cargo.lock": "version = 3\n\n[[package]]\nname = \"one\"\nversion = \"0.1.0\"\n",
				"src/lib.rs": "pub fn f() {}\npub fn g() { f() }\n"}, true, func(o *Options) { o.Finder = &Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin", Only: true} })
			f.m.Viewed("src/lib.rs")
			f.settle(t, Rust, time.Minute)
			a := f.m.References(context.Background(), "src/lib.rs", f.posOf(t, "src/lib.rs", "f()", 0))
			if len(a.Items) != c.uses || (a.State == AnswerFinal) != (name == "loaded") || (a.Reason == "") != (name == "loaded") {
				t.Errorf("%s %v %q", a.State, locKeys(a), a.Reason)
			}
		})
	}
}

// Uses are answered in a folder with braces in its name: rust-analyzer's cargo
// takes them for variables too, and without what cargo says no use is found.
func TestRustAnalyzerBracesInName(t *testing.T) {
	needServer(t, Rust)
	for i, name := range []string{"{{cookiecutter.slug}}", "a{b}"} {
		// not by its name, which would be in the names of all folders of the test
		t.Run(itoa(i), func(t *testing.T) {
			c := newCheckIn(t, name, map[string]string{"Cargo.toml": crate("one", ""), "src/lib.rs": "pub fn f() {}\npub fn g() { f() }\n"})
			c.m.Close()
			c.m = NewManager(Options{Repo: c.repo, Trust: c.trust, CacheDir: filepath.Join(c.data, "cache"), Interval: 200 * time.Millisecond,
				Finder: &Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin", Only: true}})
			c.m.Viewed("src/lib.rs")
			st := c.settle(t, Rust, 2*time.Minute)
			a := c.m.References(context.Background(), "src/lib.rs", c.posOf(t, "src/lib.rs", "f()", 0))
			if st.Message != "" || a.State != AnswerFinal || len(a.Items) != 1 {
				t.Errorf("%+v; %s %v", st, a.State, locKeys(a))
			}
		})
	}
}

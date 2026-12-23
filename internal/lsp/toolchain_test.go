package lsp

import (
	"context"
	"os"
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
			s := newServer(Builtin[Rust][0], ra, tools, f.repo, f.trust, filepath.Join(f.data, "control"), nil, func(Status) {})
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
			s = newServer(Builtin[Rust][0], ra, tools, f.repo, f.trust, filepath.Join(f.data, "control2"), nil, func(Status) {})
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
			f.m.CheckDisk()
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

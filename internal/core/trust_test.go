package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/lsp"
)

func lookTool(t *testing.T, name string) string {
	t.Helper()
	p, ok := lsp.DefaultFinder("").Look(name)
	if !ok {
		t.Skipf("%s not found on this machine", name)
	}
	return p
}

func write(t *testing.T, root string, files map[string]string, mode os.FileMode) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
}

// treeHash covers every entry under root, .git included: path, type,
// permissions, size, content and modification time.
func treeHash(t *testing.T, root string) (string, []string) {
	t.Helper()
	h := sha256.New()
	var names []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fi, err := os.Lstat(p)
		if err != nil {
			return nil
		}
		names = append(names, rel)
		fmt.Fprintf(h, "%s\x00%v\x00%d\x00%d\x00", rel, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			f, _ := os.Open(p)
			io.Copy(h, f)
			f.Close()
		}
		return nil
	})
	sort.Strings(names)
	return hex.EncodeToString(h.Sum(nil)), names
}

// children lists this process's child processes (other than ps itself).
func children(t *testing.T) []string {
	t.Helper()
	out, _ := exec.Command("ps", "-axo", "ppid=,pid=,comm=").Output()
	me := strconv.Itoa(os.Getpid())
	var kids []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == me && !strings.HasSuffix(f[2], "ps") {
			kids = append(kids, strings.Join(f[1:], " "))
		}
	}
	return kids
}

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

// canaryRepo writes a repository with four canaries. Each appends its name
// to canary (outside the repository) when it runs.
func canaryRepo(t *testing.T, dir, canary string) {
	rustc := lookTool(t, "rustc")
	py := "/usr/bin/python3"
	appendLine := func(name string) string {
		return `let _ = std::fs::OpenOptions::new().create(true).append(true).open(r"` + canary + `").and_then(|mut f| std::io::Write::write_all(&mut f, b"` + name + `\n"));`
	}
	write(t, dir, map[string]string{
		"Cargo.toml":     "[package]\nname = \"canary\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nmac = { path = \"mac\" }\n\n[workspace]\nmembers = [\"mac\"]\n",
		"Cargo.lock":     "version = 4\n\n[[package]]\nname = \"canary\"\nversion = \"0.1.0\"\ndependencies = [\n \"mac\",\n]\n\n[[package]]\nname = \"mac\"\nversion = \"0.1.0\"\n",
		"build.rs":       "fn main() { " + appendLine("build.rs") + " }\n",
		"mac/Cargo.toml": "[package]\nname = \"mac\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[lib]\nproc-macro = true\n",
		"mac/src/lib.rs": "use proc_macro::TokenStream;\n#[proc_macro]\npub fn make(_i: TokenStream) -> TokenStream {\n    " + appendLine("proc-macro") +
			"\n    \"pub fn made() -> u32 { 1 }\".parse().unwrap()\n}\n",
		"src/lib.rs":         "mac::make!();\n\npub fn helper() -> u32 { made() }\n\npub fn caller() -> u32 { helper() }\n",
		".cargo/config.toml": "[build]\nrustc = \"tools/rustc.sh\"\n",
		"app.py":             "def helper() -> int:\n    return 1\n\n\ndef caller() -> int:\n    return helper()\n",
		".venv/pyvenv.cfg":   "home = /usr/bin\ninclude-system-site-packages = false\nversion = 3.9.6\n",
		".venv/lib/python3.9/site-packages/.keep": "",
		".gitignore": "target/\n",
	}, 0o644)
	write(t, dir, map[string]string{
		"tools/rustc.sh":    "#!/bin/sh\necho build.rustc >> '" + canary + "'\nexec '" + rustc + "' \"$@\"\n",
		".venv/bin/python":  "#!/bin/sh\necho venv-python >> '" + canary + "'\nexec " + py + " \"$@\"\n",
		".venv/bin/python3": "#!/bin/sh\necho venv-python >> '" + canary + "'\nexec " + py + " \"$@\"\n",
	}, 0o755)
	gitInit(t, dir)
}

func canaries(canary string) []string {
	b, _ := os.ReadFile(canary)
	seen := map[string]bool{}
	var out []string
	for _, l := range strings.Fields(string(b)) {
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}

func newTrustCore(t *testing.T) (*Core, string) {
	data := filepath.Join(t.TempDir(), "data")
	c := New(Options{Name: "reader", DataDir: data, FontCandidates: []string{}, TreeInterval: 200 * time.Millisecond})
	t.Cleanup(c.Close)
	return c, data
}

// Tests 4 and 5.
func TestUntrustedThenTrusted(t *testing.T) {
	lookTool(t, "rust-analyzer")
	lookTool(t, "ty")
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	canary := filepath.Join(base, "canary.txt")
	canaryRepo(t, dir, canary)
	before, names := treeHash(t, dir)

	c, data := newTrustCore(t)
	if _, err := c.OpenRepo(dir); err != nil {
		t.Fatal(err)
	}
	// Test 4: open, view Rust and Python files, ask.
	for _, p := range []string{"src/lib.rs", "app.py"} {
		if err := c.WatchFile(p, ""); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := c.Definition("src/lib.rs", 5, 25)
	r, _ := c.References("app.py", 1, 4)
	if d.State != lsp.AnswerUnavailable || d.Server.State != lsp.StateUntrusted || r.Server.State != lsp.StateUntrusted {
		t.Errorf("untrusted answers: %+v / %+v", d, r)
	}
	time.Sleep(2 * time.Second)
	if k := children(t); len(k) != 0 {
		t.Errorf("processes started in an untrusted folder: %v", k)
	}
	if got := canaries(canary); len(got) != 0 {
		t.Errorf("canaries in an untrusted folder: %v", got)
	}
	for _, st := range c.Languages() {
		if st.State != lsp.StateUntrusted {
			t.Errorf("language %s: %s", st.Lang, st.State)
		}
	}
	if after, _ := treeHash(t, dir); after != before {
		t.Errorf("untrusted: repository changed")
	}

	// Test 5: trust it; the build script runs (positive control for test 4
	// and the sign that macros are on).
	info, err := c.SetTrust(true)
	if err != nil || !info.Trusted {
		t.Fatal(info, err)
	}
	for _, p := range []string{"src/lib.rs", "app.py"} {
		c.WatchFile(p, "")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := c.LangManager()
	if st := m.WaitSettled(ctx, lsp.Rust); st.State != lsp.StateReady {
		t.Fatalf("rust: %+v", st)
	}
	if st := m.WaitSettled(ctx, lsp.Python); st.State != lsp.StateReady {
		t.Fatalf("python: %+v", st)
	}
	d, _ = c.Definition("src/lib.rs", 3, 25) // made(), from the proc macro
	t.Logf("definition of macro-made fn: %s %v", d.State, d.Items)
	if len(d.Items) == 0 {
		t.Errorf("macro-made definition not found")
	}
	r, _ = c.References("app.py", 1, 4)
	if len(r.Items) != 1 {
		t.Errorf("python uses: %+v", r)
	}
	got := canaries(canary)
	t.Logf("canaries after trusting: %v", got)
	if !contains(got, "build.rs") || !contains(got, "proc-macro") {
		t.Errorf("trusted: build.rs and proc macro should have run, got %v", got)
	}
	if contains(got, "build.rustc") {
		t.Errorf("the repository's build.rustc ran although RUSTC is set by the app")
	}
	if contains(got, "venv-python") {
		t.Logf("NOTE: ty ran the repository's .venv/bin/python")
	}
	after, names2 := treeHash(t, dir)
	if after != before {
		t.Errorf("trusted: repository changed: before %d entries, after %d: %v", len(names), len(names2), diff(names, names2))
	}
	var targets []string
	filepath.WalkDir(filepath.Join(data, "cache"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "target" {
			targets = append(targets, p)
			return filepath.SkipDir
		}
		return nil
	})
	if len(targets) == 0 {
		t.Errorf("no build output in the app cache folder")
	}
	t.Logf("build output: %v", targets)
	c.Close()
	time.Sleep(500 * time.Millisecond)
	if k := children(t); len(k) != 0 {
		t.Errorf("processes left after Close: %v", k)
	}
}

// Positive control for "RUSTC beats the repository's build.rustc": cargo run
// the way rust-analyzer runs it, without and with RUSTC set.
func TestBuildRustcControl(t *testing.T) {
	cargo := lookTool(t, "cargo")
	rustc := lookTool(t, "rustc")
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	canary := filepath.Join(base, "canary.txt")
	canaryRepo(t, dir, canary)
	run := func(extra ...string) {
		cmd := exec.Command(cargo, "metadata", "--format-version", "1", "--locked", "--offline")
		cmd.Dir = dir
		cmd.Env = append([]string{"PATH=" + filepath.Dir(cargo) + ":/usr/bin:/bin", "HOME=" + os.Getenv("HOME"),
			"CARGO_HOME=" + filepath.Join(base, "cargo-home"), "CARGO_TARGET_DIR=" + filepath.Join(base, "target")}, extra...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("cargo metadata: %v %s", err, out)
		}
	}
	run()
	if got := canaries(canary); !contains(got, "build.rustc") {
		t.Fatalf("control: the repository's build.rustc did not run without RUSTC: %v", got)
	}
	os.Remove(canary)
	run("RUSTC=" + rustc)
	if got := canaries(canary); contains(got, "build.rustc") {
		t.Errorf("with RUSTC set the repository's build.rustc still ran")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func diff(a, b []string) []string {
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	var out []string
	for _, x := range b {
		if !m[x] {
			out = append(out, "+"+x)
		}
		delete(m, x)
	}
	for x := range m {
		out = append(out, "-"+x)
	}
	return out
}

// Test 6: a dependency from a registry on 127.0.0.1. Without offline cargo
// connects (positive control); the core's server does not, and the screen is
// told what is missing.
func TestNoNetwork(t *testing.T) {
	cargo := lookTool(t, "cargo")
	lookTool(t, "rust-analyzer")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var conns atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			c.Write([]byte("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	index := fmt.Sprintf("sparse+http://127.0.0.1:%d/", port)
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	cargoHome := filepath.Join(base, "cargo-home")
	t.Setenv("CARGO_HOME", cargoHome)
	write(t, dir, map[string]string{
		"Cargo.toml":         "[package]\nname = \"net\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nfoo = { version = \"1.0.0\", registry = \"fake\" }\n",
		".cargo/config.toml": "[registries.fake]\nindex = \"" + index + "\"\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"foo\"\nversion = \"1.0.0\"\nsource = \"registry+" + index + "\"\nchecksum = \"" + strings.Repeat("0", 64) + "\"\n\n" +
			"[[package]]\nname = \"net\"\nversion = \"0.1.0\"\ndependencies = [\n \"foo\",\n]\n",
		"src/lib.rs": "pub fn helper() -> u32 { 1 }\npub fn caller() -> u32 { helper() }\n",
	}, 0o644)
	before, _ := treeHash(t, dir)

	// positive control: cargo without offline reaches the registry
	cmd := exec.Command(cargo, "metadata", "--format-version", "1", "--locked")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + filepath.Dir(cargo) + ":/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "CARGO_HOME=" + filepath.Join(base, "cargo-home-control"),
		"CARGO_TARGET_DIR=" + filepath.Join(base, "target-control"), "CARGO_NET_RETRY=0", "CARGO_HTTP_TIMEOUT=5"}
	out, _ := cmd.CombinedOutput()
	control := conns.Load()
	t.Logf("control: %d connection(s); cargo said: %.300s", control, out)
	if control == 0 {
		t.Fatalf("positive control: cargo did not connect to the fake registry")
	}
	conns.Store(0)
	if h, _ := treeHash(t, dir); h != before {
		t.Logf("note: the control changed the repository (not the app)")
		before = h
	}

	c, _ := newTrustCore(t)
	c.OpenRepo(dir)
	c.SetTrust(true)
	c.WatchFile("src/lib.rs", "")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	st := c.LangManager().WaitSettled(ctx, lsp.Rust)
	time.Sleep(2 * time.Second)
	st = c.LangManager().Status(lsp.Rust)
	t.Logf("status: %s | %s | fix: %s", st.State, st.Message, st.Fix)
	if n := conns.Load(); n != 0 {
		t.Errorf("the core's language server connected %d time(s)", n)
	}
	if st.Message == "" || st.Fix == "" {
		t.Errorf("the missing dependency is not reported: %+v", st)
	}
	if after, _ := treeHash(t, dir); after != before {
		t.Errorf("repository changed")
	}
}

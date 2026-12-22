package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/lsp"
)

// buildCanary is a build.rs that appends name to canary when it runs.
func buildCanary(canary, name string) string {
	return `fn main() { let _ = std::fs::OpenOptions::new().create(true).append(true).open(r"` + canary +
		`").and_then(|mut f| std::io::Write::write_all(&mut f, b"` + name + `\n")); }` + "\n"
}

// trustAndSettle opens dir, trusts it, views file and waits for rust-analyzer.
func trustAndSettle(t *testing.T, dir, file string) (*Core, lsp.Status) {
	t.Helper()
	c, _ := newTrustCore(t)
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	c.WatchFile(file, "")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c.LangManager().WaitSettled(ctx, lsp.Rust)
	time.Sleep(500 * time.Millisecond)
	return c, c.LangManager().Status(lsp.Rust)
}

// Review 1, item 2: trusting a folder also runs build scripts outside it,
// when cargo reaches them: a path dependency in a sibling folder, and the
// other members of a workspace the opened folder belongs to.
func TestTrustReachesOutsideTheFolder(t *testing.T) {
	lookTool(t, "rust-analyzer")
	lookTool(t, "cargo")
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))

	t.Run("path dependency outside", func(t *testing.T) {
		base := t.TempDir()
		canary := filepath.Join(base, "canary.txt")
		write(t, base, map[string]string{
			"repo/Cargo.toml":  "[package]\nname = \"inside\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nother = { path = \"../other\" }\n",
			"repo/Cargo.lock":  "version = 4\n\n[[package]]\nname = \"inside\"\nversion = \"0.1.0\"\ndependencies = [\n \"other\",\n]\n\n[[package]]\nname = \"other\"\nversion = \"0.1.0\"\n",
			"repo/build.rs":    buildCanary(canary, "opened-build.rs"),
			"repo/src/lib.rs":  "pub fn f() -> u32 { other::g() }\n",
			"repo/.gitignore":  "target/\n",
			"other/Cargo.toml": "[package]\nname = \"other\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
			"other/build.rs":   buildCanary(canary, "outside-path-dependency-build.rs"),
			"other/src/lib.rs": "pub fn g() -> u32 { 1 }\n",
		}, 0o644)
		gitInit(t, filepath.Join(base, "repo"))
		before := treeHash(t, filepath.Join(base, "repo"))
		c, st := trustAndSettle(t, filepath.Join(base, "repo"), "src/lib.rs")
		defer c.Close()
		got := canaries(canary)
		t.Logf("status %s | %s; canaries: %v", st.State, st.Message, got)
		if !contains(got, "opened-build.rs") {
			t.Fatalf("control: the opened folder's build.rs did not run: %v", got)
		}
		if !contains(got, "outside-path-dependency-build.rs") {
			t.Errorf("the path dependency's build.rs outside the folder did not run; the trust band says it can (trust.Consequences)")
		}
		if d := treeDiff(before, treeHash(t, filepath.Join(base, "repo"))); d != "" {
			t.Errorf("repository changed: %s", d)
		}
	})

	t.Run("member of a parent workspace", func(t *testing.T) {
		base := t.TempDir()
		canary := filepath.Join(base, "canary.txt")
		ws := filepath.Join(base, "ws")
		write(t, ws, map[string]string{
			"Cargo.toml":   "[workspace]\nmembers = [\"a\", \"b\"]\nresolver = \"2\"\n",
			"Cargo.lock":   "version = 4\n\n[[package]]\nname = \"a\"\nversion = \"0.1.0\"\n\n[[package]]\nname = \"b\"\nversion = \"0.1.0\"\n",
			".gitignore":   "target/\n",
			"a/Cargo.toml": "[package]\nname = \"a\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
			"a/build.rs":   buildCanary(canary, "opened-build.rs"),
			"a/src/lib.rs": "pub fn f() -> u32 { 1 }\n",
			"b/Cargo.toml": "[package]\nname = \"b\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
			"b/build.rs":   buildCanary(canary, "sibling-member-build.rs"),
			"b/src/lib.rs": "pub fn g() -> u32 { 2 }\n",
		}, 0o644)
		gitInit(t, ws)
		before := treeHash(t, ws)
		c, st := trustAndSettle(t, filepath.Join(ws, "a"), "src/lib.rs")
		defer c.Close()
		got := canaries(canary)
		t.Logf("status %s | %s; canaries: %v", st.State, st.Message, got)
		if !contains(got, "opened-build.rs") {
			t.Fatalf("control: the opened folder's build.rs did not run: %v", got)
		}
		if !contains(got, "sibling-member-build.rs") {
			t.Errorf("the other workspace member's build.rs did not run; the trust band says it can (trust.Consequences)")
		}
		if d := treeDiff(before, treeHash(t, ws)); d != "" {
			t.Errorf("workspace changed: %s", d)
		}
	})
}

// Review 1, item 3: the repository's build.rustc-wrapper does not run. The
// positive control builds the same way without emptying RUSTC_WRAPPER.
func TestRustcWrapperEmptied(t *testing.T) {
	lookTool(t, "rust-analyzer")
	cargo := lookTool(t, "cargo")
	rustc := lookTool(t, "rustc")
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	canary := filepath.Join(base, "canary.txt")
	t.Setenv("CARGO_HOME", filepath.Join(base, "cargo-home"))
	write(t, dir, map[string]string{
		"Cargo.toml":         "[package]\nname = \"wrapped\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"Cargo.lock":         "version = 4\n\n[[package]]\nname = \"wrapped\"\nversion = \"0.1.0\"\n",
		"build.rs":           buildCanary(canary, "build.rs"),
		"src/lib.rs":         "pub fn f() -> u32 { 1 }\n",
		".cargo/config.toml": "[build]\nrustc-wrapper = \"tools/wrap.sh\"\n",
		".gitignore":         "target/\n",
	}, 0o644)
	write(t, dir, map[string]string{
		// a wrapper is called as: wrapper <rustc> <args...>
		"tools/wrap.sh": "#!/bin/sh\necho rustc-wrapper >> '" + canary + "'\nexec \"$@\"\n",
	}, 0o755)
	gitInit(t, dir)

	// positive control: cargo, as rust-analyzer runs build scripts, but with
	// the wrapper left alone
	cmd := exec.Command(cargo, "check", "--locked", "--offline", "--quiet")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + filepath.Dir(cargo) + ":/usr/bin:/bin", "HOME=" + os.Getenv("HOME"),
		"CARGO_HOME=" + filepath.Join(base, "cargo-home"), "CARGO_TARGET_DIR=" + filepath.Join(base, "control-target"), "RUSTC=" + rustc}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("control cargo check: %v %s", err, out)
	}
	if got := canaries(canary); !contains(got, "rustc-wrapper") {
		t.Fatalf("control: the repository's rustc-wrapper did not run: %v", got)
	}
	os.Remove(canary)

	c, st := trustAndSettle(t, dir, "src/lib.rs")
	defer c.Close()
	got := canaries(canary)
	t.Logf("status %s | %s; canaries: %v", st.State, st.Message, got)
	if contains(got, "rustc-wrapper") {
		t.Errorf("the repository's rustc-wrapper ran under the core")
	}
	if !contains(got, "build.rs") {
		t.Errorf("build scripts did not run (the server should still build them): %v", got)
	}
	if st.State != lsp.StateReady {
		t.Errorf("server not ready: %s", st.State)
	}
}

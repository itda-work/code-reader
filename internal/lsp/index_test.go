package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// manyUsesRust is a crate where helper is used once in each of n modules.
func manyUsesRust(n int) map[string]string {
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"many\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"many\"\nversion = \"0.1.0\"\n",
	}
	var lib strings.Builder
	lib.WriteString("pub fn helper() -> u32 { 1 }\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&lib, "pub mod m%d;\n", i)
		files[fmt.Sprintf("src/m%d.rs", i)] = fmt.Sprintf("pub fn use_%d() -> u32 { crate::helper() + %d }\n", i, i)
	}
	files["src/lib.rs"] = lib.String()
	return files
}

func manyUsesPython(n int) map[string]string {
	files := map[string]string{"pkg/__init__.py": "", "pkg/core.py": "def helper() -> int:\n    return 1\n"}
	for i := 0; i < n; i++ {
		files[fmt.Sprintf("pkg/m%d.py", i)] = fmt.Sprintf("from pkg.core import helper\n\n\ndef use_%d() -> int:\n    return helper() + %d\n", i, i)
	}
	return files
}

// rawRefs asks the server directly, without the readiness gate.
func rawRefs(t *testing.T, s *Server, root, rel string, at Position) int {
	t.Helper()
	var raw json.RawMessage
	err := s.call(context.Background(), "textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(root, rel))},
		"position":     map[string]any{"line": at.Line - 1, "character": at.Col},
		"context":      map[string]any{"includeDeclaration": false},
	}, &raw)
	if err != nil {
		t.Logf("raw references: %v", err)
		return -1
	}
	return len(decodeLocations(raw))
}

// Test 3 (Rust): asked right after opening, rust-analyzer gives part of the
// uses with nothing saying so (positive control). Through the manager the
// answer is "counting" until the server is quiescent, and the answer that
// stays equals the one after indexing.
func TestBeforeIndexRust(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	const n = 40
	f := newFixture(t, manyUsesRust(n), true)
	at := Position{Line: 1, Col: 7}
	s, _ := f.m.Ensure(Rust)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f.m.whenConnected(ctx, s)
	if err := s.Open("src/lib.rs"); err != nil {
		t.Fatal(err)
	}
	early := rawRefs(t, s, f.root, "src/lib.rs", at)
	a := f.m.References(ctx, "src/lib.rs", at)
	t.Logf("direct, right after open: %d uses; through the manager: state=%s items=%d server=%s", early, a.State, len(a.Items), a.Server.State)
	if a.State != AnswerCounting || len(a.Items) != 0 {
		t.Errorf("before indexing the manager must say counting, got %s with %d", a.State, len(a.Items))
	}
	st := f.settle(t, Rust, 3*time.Minute)
	final := f.m.References(ctx, "src/lib.rs", at)
	late := rawRefs(t, s, f.root, "src/lib.rs", at)
	t.Logf("after quiescent (gen %d): manager %s %d, direct %d", st.Gen, final.State, len(final.Items), late)
	if final.State != AnswerFinal || len(final.Items) != n || late != n {
		t.Errorf("after indexing: manager %s %d, direct %d, want %d", final.State, len(final.Items), late, n)
	}
	if early >= n {
		t.Errorf("positive control: the direct early answer was already complete (%d); the gate cannot be shown", early)
	}
}

// Test 3 (Python): ty computes the answer when asked, so the answer right
// after opening is already the whole one. This is the evidence for
// ReadyOnDemand.
func TestBeforeIndexPython(t *testing.T) {
	needServer(t, Python)
	const n = 500
	f := newFixture(t, manyUsesPython(n), true)
	at := Position{Line: 1, Col: 4}
	s, _ := f.m.Ensure(Python)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f.m.whenConnected(ctx, s)
	s.Open("pkg/core.py")
	early := rawRefs(t, s, f.root, "pkg/core.py", at)
	a := f.m.References(ctx, "pkg/core.py", at)
	t.Logf("ty: direct right after open %d, manager %s %d", early, a.State, len(a.Items))
	if early != n || a.State != AnswerFinal || len(a.Items) != n {
		t.Errorf("ty early answer %d / manager %s %d, want %d", early, a.State, len(a.Items), n)
	}
}

func appendFile(t *testing.T, p, s string) {
	t.Helper()
	fh, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fh.WriteString(s)
	fh.Close()
}

// waitRefs asks until the number of uses is want or the time is up.
func (f *fixture) waitRefs(t *testing.T, rel string, at Position, want int, d time.Duration) Answer {
	t.Helper()
	end := time.Now().Add(d)
	var a Answer
	for time.Now().Before(end) {
		a = f.m.References(context.Background(), rel, at)
		if a.State == AnswerFinal && len(a.Items) == want {
			return a
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("uses did not reach %d: state %s, %d items %v", want, a.State, len(a.Items), locKeys(a))
	return a
}

// Test 7: a call added to a file that is not open shows up in the uses.
func TestDiskChange(t *testing.T) {
	for _, l := range []Lang{Rust, Python} {
		t.Run(string(l), func(t *testing.T) {
			needServer(t, l)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			var f *fixture
			var at Position
			var defFile, other, add string
			if l == Rust {
				f = newFixture(t, manyUsesRust(3), true)
				defFile, at, other, add = "src/lib.rs", Position{Line: 1, Col: 7}, "src/m1.rs", "pub fn more() -> u32 { crate::helper() }\n"
			} else {
				f = newFixture(t, manyUsesPython(3), true)
				defFile, at, other, add = "pkg/core.py", Position{Line: 1, Col: 4}, "pkg/m1.py", "\n\ndef more() -> int:\n    return helper()\n"
			}
			f.m.Viewed(defFile)
			f.settle(t, l, 3*time.Minute)
			f.waitRefs(t, defFile, at, 3, 30*time.Second)
			appendFile(t, filepath.Join(f.root, other), add)
			t0 := time.Now()
			a := f.waitRefs(t, defFile, at, 4, 30*time.Second)
			t.Logf("%s: 3 -> 4 uses %v after the change (%v)", l, time.Since(t0).Round(time.Millisecond), locKeys(a))
			// a new file
			newFile := "src/m9.rs"
			body := "pub fn nine() -> u32 { crate::helper() }\n"
			if l == Python {
				newFile, body = "pkg/m9.py", "from pkg.core import helper\n\n\ndef nine() -> int:\n    return helper()\n"
			} else {
				appendFile(t, filepath.Join(f.root, "src/lib.rs"), "pub mod m9;\n")
			}
			writeFiles(t, f.root, map[string]string{newFile: body})
			f.waitRefs(t, defFile, at, 5, 30*time.Second)
		})
	}
}

// Test 8: started with PATH=/usr/bin:/bin (as from Finder) the servers are
// still found, and rust-analyzer finds cargo.
func TestPathless(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	needServer(t, Rust)
	needServer(t, Python)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	canary := filepath.Join(t.TempDir(), "canary.txt")
	files := rustFixture(canary)
	for k, v := range pythonFixture() {
		files[k] = v
	}
	f := newFixture(t, files, true)
	f.m.Viewed("src/lib.rs")
	f.m.Viewed("pkg/use.py")
	st := f.settle(t, Rust, 3*time.Minute)
	if st.Message != "" {
		t.Errorf("rust-analyzer reports a problem: %s", st.Message)
	}
	f.settle(t, Python, time.Minute)
	t.Logf("rust: %s, python: %s", f.m.Status(Rust).Command, f.m.Status(Python).Command)
	a := f.m.Definition(context.Background(), "src/lib.rs", f.posOf(t, "src/lib.rs", "answer()", 0))
	if len(a.Items) != 2 {
		t.Errorf("macro-made definition without the shell PATH: %v", locKeys(a))
	}
	if b, _ := os.ReadFile(canary); len(b) == 0 {
		t.Errorf("build script did not run: cargo not found by rust-analyzer?")
	}
	p := f.m.Definition(context.Background(), "pkg/use.py", f.posOf(t, "pkg/use.py", "helper()", 0))
	if len(p.Items) != 1 {
		t.Errorf("python definition: %v", locKeys(p))
	}
}

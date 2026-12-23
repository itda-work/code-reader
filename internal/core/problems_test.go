package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/settings"
)

// Looking for errors through the whole app: only with trust, without a change
// in the repository (.git too), and with nothing left running. The control is
// cargo check run plainly.
func TestProblemsLeaveTheRepositoryAlone(t *testing.T) {
	cargo := lookTool(t, "cargo")
	lookTool(t, "rust-analyzer")
	base := realTemp(t)
	t.Setenv("CARGO_HOME", filepath.Join(base, "cargo-home"))
	dir, canary := filepath.Join(base, "repo"), filepath.Join(base, "canary.txt")
	canaryRepo(t, dir, canary)
	before := treeHash(t, dir)

	var mu sync.Mutex
	told := 0
	c := New(Options{Name: "reader", DataDir: filepath.Join(base, "data"), FontCandidates: []fonts.Candidate{}, TreeInterval: 200 * time.Millisecond,
		ConfirmTrust: func(q TrustQuestion) (string, error) { return q.Yes, nil }})
	c.SetEmitter(emitFunc(func(name string, _ any) {
		if name == EventProblems {
			mu.Lock()
			told++
			mu.Unlock()
		}
	}))
	t.Cleanup(c.Close)
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if a, err := c.Problems("src/lib.rs"); err != nil || a.State != lsp.CheckUntrusted {
		t.Errorf("%+v %v", a, err)
	}
	if err := c.CheckNow("rust"); err == nil {
		t.Error("CheckNow without trust")
	}
	time.Sleep(3 * time.Second)
	if k, got := children(t), canaries(canary); len(k) != 0 || len(got) != 0 {
		t.Errorf("without trust: processes %v, ran %v", k, got)
	}

	if _, err := c.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	wait := func(what string, ok func(a, folder lsp.ProblemAnswer) bool) {
		t.Helper()
		var a, f lsp.ProblemAnswer
		for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			a, _ = c.Problems("src/lib.rs")
			if f, _ = c.FolderProblems("rust"); ok(a, f) {
				return
			}
		}
		t.Fatalf("%s: %+v %+v", what, a, f)
	}
	// by itself, once rust-analyzer is ready
	c.WatchFile("src/lib.rs", "")
	wait("the check", func(a, f lsp.ProblemAnswer) bool {
		return a.State == lsp.CheckDone && a.File == lsp.CoverChecked && !a.Stale && f.Whole
	})
	if got := canaries(canary); !contains(got, "build.rs") || !contains(got, "proc-macro") || contains(got, "build.rustc") {
		t.Errorf("ran %v", got)
	}
	if err := c.CheckNow("rust"); err != nil {
		t.Fatal(err)
	}
	wait("the second check", func(a, _ lsp.ProblemAnswer) bool { return a.State == lsp.CheckDone })
	if d := treeDiff(before, treeHash(t, dir)); d != "" {
		t.Errorf("the repository changed: %s", d)
	}
	mu.Lock()
	if told == 0 {
		t.Error("the screen was not told")
	}
	mu.Unlock()

	// off, while it runs; the language server stays
	c.SetView(settings.View{Problems: settings.ProblemsManual})
	if err := c.CheckNow("rust"); err != nil {
		t.Fatal(err)
	}
	c.SetView(settings.View{Problems: settings.ProblemsOff})
	if a, _ := c.Problems("src/lib.rs"); a.State != lsp.CheckOff || a.Errors != 0 {
		t.Errorf("off: %+v", a)
	}
	c.Close()
	time.Sleep(500 * time.Millisecond)
	if k := children(t); len(k) != 0 {
		t.Errorf("processes left after Close: %v", k)
	}
	if d := treeDiff(before, treeHash(t, dir)); d != "" {
		t.Errorf("the repository changed: %s", d)
	}

	cmd := exec.Command(cargo, "check", "--offline")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("control: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "target")); err != nil || treeDiff(before, treeHash(t, dir)) == "" {
		t.Errorf("control: cargo check left nothing in the repository: %v", err)
	}
}

type emitFunc func(string, any)

func (f emitFunc) Emit(name string, data any) { f(name, data) }

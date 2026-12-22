package core

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/repo"
)

type events struct {
	mu  sync.Mutex
	got []FileChanged
}

func (e *events) Emit(name string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if name == EventFileChanged {
		e.got = append(e.got, data.(FileChanged))
	}
}

func (e *events) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.got)
}

func TestCoreFlow(t *testing.T) {
	data := t.TempDir()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.rs"), []byte("fn main() {}\n"), 0o644)

	c := New(Options{Name: "reader", DataDir: data, Args: []string{"-flag", dir}, FontCandidates: []fonts.Candidate{},
		WatchInterval: 20 * time.Millisecond})
	defer c.Close()
	ev := &events{}
	c.SetEmitter(ev)

	if c.Info().InitialRepo != dir || c.Info().Name != "reader" {
		t.Fatalf("info %+v", c.Info())
	}
	if ty := c.Typography(); !ty.Font.Fallback || ty.Profile.LineHeight != 23 {
		t.Fatalf("typography %+v", ty)
	}
	if _, err := c.ListFiles(); !errors.Is(err, ErrNoRepo) {
		t.Fatal(err)
	}
	info, err := c.OpenRepo(dir)
	if err != nil || info.Name != filepath.Base(dir) {
		t.Fatalf("%+v %v", info, err)
	}
	if rec := c.RecentRepos(); len(rec) != 1 {
		t.Fatalf("recent %v", rec)
	}
	l, err := c.ListFiles()
	if err != nil || len(l.Files) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	f, err := c.ReadFile("main.rs")
	if err != nil || f.Kind != repo.KindText {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := c.ReadFile("../x"); !errors.Is(err, repo.ErrRejected) {
		t.Fatal(err)
	}
	if err := c.WatchFile("main.rs", f.Hash); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "main.rs"), []byte("fn main() { 1 }\n"), 0o644)
	deadline := time.Now().Add(2 * time.Second)
	for ev.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if ev.count() == 0 {
		t.Fatal("no file:changed event within 2s")
	}

	// a folder that disappeared drops out of the recent list
	if _, err := c.OpenRepo(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("opened a missing folder")
	}
}

package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
)

func TestWatch(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.rs")
	if err := os.WriteFile(p, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	f, _ := r.Read("a.rs")

	got := make(chan string, 10)
	w := New(20*time.Millisecond, func(path string) { got <- path })
	defer w.Stop()
	w.Watch(r, "a.rs", f.Hash)

	expect := func(what string) {
		t.Helper()
		select {
		case p := <-got:
			if p != "a.rs" {
				t.Fatalf("%s: path %q", what, p)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: no change event within 2s", what)
		}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case <-got:
			t.Fatalf("%s: unexpected event", what)
		case <-time.After(150 * time.Millisecond):
		}
	}

	quiet("no change")
	if err := os.WriteFile(p, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("rewrite")
	// touch without content change: no event
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	quiet("touch")
	// save by rename (editors do this)
	tmp := filepath.Join(dir, ".a.rs.tmp")
	if err := os.WriteFile(tmp, []byte("three\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	expect("rename over")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	expect("delete")
	if err := os.WriteFile(p, []byte("back\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("recreate")

	w.Stop()
	if err := os.WriteFile(p, []byte("after stop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quiet("stopped")
}

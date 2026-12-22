package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
)

func openFDs() int {
	ents, _ := os.ReadDir("/dev/fd")
	return len(ents)
}

type collect struct {
	mu  sync.Mutex
	got []Change
}

func (c *collect) add(ch []Change) {
	c.mu.Lock()
	c.got = append(c.got, ch...)
	c.mu.Unlock()
}

func (c *collect) has(p string, k ChangeKind) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range c.got {
		if x.Path == p && x.Kind == k {
			return true
		}
	}
	return false
}

// The size sample of step 1 a has 20 001 files. Following them must not hold
// file descriptors or take long per check.
func TestTreeLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("large")
	}
	dir := t.TempDir()
	const n = 20000
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("pkg%02d/mod%02d/item%d.rs", i%40, (i/40)%25, i))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("pub fn f() {}\n"), 0o644)
	}
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := &collect{}
	fd0 := openFDs()
	tr := NewTree(r, time.Hour, func(p string) bool { return strings.HasSuffix(p, ".rs") }, c.add)
	t0 := time.Now()
	tr.Start()
	for tr.Stats().Files == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	first := time.Since(t0)
	var worst time.Duration
	maxFD := 0
	for i := 0; i < 5; i++ {
		tr.CheckNow()
		if d := tr.Stats().LastScan; d > worst {
			worst = d
		}
		if f := openFDs(); f > maxFD {
			maxFD = f
		}
	}
	os.WriteFile(filepath.Join(dir, "pkg03/mod00/item3.rs"), []byte("pub fn g() {}\n// more\n"), 0o644)
	tr.CheckNow()
	changeScan := tr.Stats().LastScan
	os.WriteFile(filepath.Join(dir, "pkg03/mod04/new.rs"), []byte("x\n"), 0o644)
	tr.CheckNow()
	relistScan := tr.Stats().LastScan
	tr.Stop()
	st := tr.Stats()
	t.Logf("files %d, folders %d; first listing %v; check %v (worst of 5); check with a change %v; check with a new file (listing again) %v; fds before %d, max during checks %d",
		st.Files, st.Dirs, first.Round(time.Millisecond), worst.Round(time.Millisecond), changeScan.Round(time.Millisecond), relistScan.Round(time.Millisecond), fd0, maxFD)
	if !c.has("pkg03/mod00/item3.rs", Changed) || !c.has("pkg03/mod04/new.rs", Created) {
		t.Errorf("changes not seen: %v", c.got)
	}
	if maxFD > fd0+4 {
		t.Errorf("file descriptors grew from %d to %d", fd0, maxFD)
	}
	if worst > time.Second {
		t.Errorf("one check took %v", worst)
	}
}

func TestTreeKinds(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.rs"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "src/b.rs"), []byte("b\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("n\n"), 0o644)
	r, _ := repo.Open(dir)
	defer r.Close()
	c := &collect{}
	tr := NewTree(r, time.Hour, func(p string) bool { return strings.HasSuffix(p, ".rs") }, c.add)
	tr.Start()
	defer tr.Stop()
	for tr.Stats().Files == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	os.WriteFile(filepath.Join(dir, "src/a.rs"), []byte("a changed\n"), 0o644)
	os.Remove(filepath.Join(dir, "src/b.rs"))
	os.MkdirAll(filepath.Join(dir, "src/deep/er"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/deep/er/c.rs"), []byte("c\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("changed\n"), 0o644)
	tr.CheckNow()
	tr.CheckNow()
	for _, w := range []struct {
		p string
		k ChangeKind
	}{{"src/a.rs", Changed}, {"src/b.rs", Deleted}, {"src/deep/er/c.rs", Created}} {
		if !c.has(w.p, w.k) {
			t.Errorf("missing %v %s in %v", w.k, w.p, c.got)
		}
	}
	if c.has("notes.txt", Changed) {
		t.Errorf("irrelevant file reported")
	}
}

// Folders without a listed file are not read, so what appears in one is found
// by taking the listing again.
func TestTreeEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.rs"), []byte("a\n"), 0o644)
	os.Mkdir(filepath.Join(dir, "new"), 0o755)
	r, _ := repo.Open(dir)
	defer r.Close()
	c := &collect{}
	tr := NewTree(r, 10*time.Millisecond, func(string) bool { return true }, c.add)
	tr.Relist = 30 * time.Millisecond
	tr.List(context.Background())
	tr.Start()
	defer tr.Stop()
	time.Sleep(100 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "new/b.rs"), []byte("b\n"), 0o644)
	for t0 := time.Now(); !c.has("new/b.rs", Created); time.Sleep(5 * time.Millisecond) {
		if time.Since(t0) > 5*time.Second {
			t.Fatalf("not noticed: %v", c.got)
		}
	}
}

// A slow listing is not taken again at once, and Stop does not wait for it.
func TestTreeSlowListing(t *testing.T) {
	r, _ := repo.Open(t.TempDir())
	defer r.Close()
	tr := NewTree(r, time.Millisecond, func(string) bool { return true }, nil)
	tr.Relist = time.Millisecond
	n := 0
	tr.Files = func(ctx context.Context) ([]string, error) {
		if n++; n == 3 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		time.Sleep(10 * time.Millisecond)
		return nil, errors.New("no")
	}
	t0 := time.Now()
	tr.List(context.Background())
	tr.Start()
	time.Sleep(100 * time.Millisecond)
	tr.mu.Lock()
	next := tr.next
	tr.mu.Unlock()
	if d := next.Sub(t0); d < 200*time.Millisecond {
		t.Errorf("the next listing is due after %v", d)
	}
	time.Sleep(time.Second)
	over := make(chan struct{})
	go func() { tr.Stop(); close(over) }()
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop waits for the listing")
	}
}

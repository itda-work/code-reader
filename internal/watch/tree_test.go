package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// With Ignored, what git does not list is followed as well, where it is not much:
// beside listed files and in small folders of its own. The control is the same
// tree without it.
func TestTreeIgnored(t *testing.T) {
	was, wasAll := maxIgnored, maxAllIgnored
	defer func() { maxIgnored, maxAllIgnored = was, wasAll }()
	maxIgnored, maxAllIgnored = 8, 12
	for _, ignored := range []bool{false, true} {
		t.Run(fmt.Sprint(ignored), func(t *testing.T) {
			dir := t.TempDir()
			write := func(files ...string) {
				for _, f := range files {
					p := filepath.Join(dir, f)
					os.MkdirAll(filepath.Dir(p), 0o755)
					if err := os.WriteFile(p, []byte(time.Now().String()), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			listed := map[string]bool{"src/a.rs": true, "src/b.rs": true, "one/a.rs": true}
			for f := range listed {
				write(f)
			}
			write("src/made.rs", "gen/in/c.rs", "gen/notes.txt", "docs/x.txt", "node_modules/p/a.rs", "other/.git/HEAD", "other/a.rs", "cache/CACHEDIR.TAG", "cache/a.rs", "env/pyvenv.cfg", "env/a.rs")
			for i := range 9 {
				write(fmt.Sprintf("huge/%d.rs", i))
			}
			r, err := repo.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			lists := 0
			c := &collect{}
			tr := NewTree(r, time.Hour, func(p string) bool { return strings.HasSuffix(p, ".rs") }, c.add)
			tr.Ignored = ignored
			tr.Relist = time.Hour
			tr.Files = func(context.Context) (out []string, err error) {
				lists++
				for f := range listed {
					if ok, _ := r.Present(f); ok {
						out = append(out, f)
					}
				}
				return out, nil
			}
			tr.List(context.Background())
			step := func(what string, want ...Change) {
				t.Helper()
				if !ignored {
					want = nil
					if what == "no longer listed" {
						want = []Change{{"src/b.rs", Deleted}}
					}
				}
				c.got = nil
				tr.CheckNow()
				if !slices.Equal(c.got, want) {
					t.Errorf("%s: %v, want %v", what, c.got, want)
				}
			}
			step("nothing")
			write("src/made.rs", "gen/in/c.rs", "gen/notes.txt", "node_modules/p/a.rs", "other/a.rs", "cache/a.rs", "env/a.rs", "huge/1.rs")
			step("written again", Change{"gen/in/c.rs", Changed}, Change{"src/made.rs", Changed})
			n := lists
			write("gen/in/new/d.rs", "gen/in/x.txt")
			step("a new one in a small folder", Change{"gen/in/new/d.rs", Created})
			os.Remove(filepath.Join(dir, "gen/in/c.rs"))
			step("one less", Change{"gen/in/c.rs", Deleted})
			if lists != n {
				t.Errorf("git was asked %d times for what it does not list", lists-n)
			}
			write("src/more.rs")
			step("a new one beside listed files", Change{"src/more.rs", Created})
			delete(listed, "src/b.rs") // from now on ignored, but still there
			os.Remove(filepath.Join(dir, "src/made.rs"))
			step("no longer listed", Change{"src/made.rs", Deleted})
			// a folder that grows is let go of, which does not mean that its files are gone
			for i := range 9 {
				write(fmt.Sprintf("gen/in/%d.txt", i))
			}
			step("grown")
			write("gen/in/new/d.rs", "src/more.rs")
			step("after that", Change{"src/more.rs", Changed})
		})
	}
}

// together has n checks asked for while another holds the tree, and lets them go.
func together(tr *Tree, n int) {
	tr.one <- struct{}{}
	var wg sync.WaitGroup
	for range n {
		wg.Go(tr.CheckNow)
	}
	time.Sleep(200 * time.Millisecond) // until all wait
	<-tr.one
	wg.Wait()
}

// Checks asked for at the same time share one look at the disk. Each look here
// finds a change, since being told of one makes the next.
func TestTreeChecksTogether(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.rs")
	os.WriteFile(f, []byte("a"), 0o644)
	r, _ := repo.Open(dir)
	defer r.Close()
	looks, body := 0, "a"
	grow := func() { body += "a"; os.WriteFile(f, []byte(body), 0o644) }
	tr := NewTree(r, time.Hour, func(string) bool { return true }, func([]Change) { looks++; grow() })
	tr.List(context.Background())
	grow()
	for range 4 {
		tr.CheckNow()
	}
	if looks != 4 {
		t.Fatalf("control: %d looks for four checks one after another", looks)
	}
	looks = 0
	if together(tr, 4); looks == 0 || looks >= 4 {
		t.Errorf("%d looks for four checks at once", looks)
	}
}

// A look that began before a check was asked for does not stand for it: what was
// written in between is told of when the check returns.
func TestTreeCheckAskedDuringAnother(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.rs", "b.rs"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
	}
	r, _ := repo.Open(dir)
	defer r.Close()
	c := &collect{}
	looked, goOn := make(chan struct{}), make(chan struct{})
	var once sync.Once
	tr := NewTree(r, time.Hour, func(string) bool { return true }, func(ch []Change) {
		c.add(ch)
		once.Do(func() { close(looked); <-goOn })
	})
	tr.List(context.Background())
	os.WriteFile(filepath.Join(dir, "a.rs"), []byte("xx"), 0o644)
	first, second := make(chan struct{}), make(chan struct{})
	go func() { defer close(first); tr.CheckNow() }()
	<-looked // it has seen both files and is not at its end
	os.WriteFile(filepath.Join(dir, "b.rs"), []byte("xx"), 0o644)
	go func() { defer close(second); tr.CheckNow() }()
	time.Sleep(200 * time.Millisecond) // until it waits
	close(goOn)
	<-second
	if !c.has("b.rs", Changed) {
		t.Errorf("the check returned and b.rs is not told of: %v", c.got)
	}
	<-first
}

// Nor does one that did not get to its end: the listing failed, or its time was over.
func TestTreeCheckAfterOneThatFailed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.rs"), []byte("x"), 0o644)
	r, _ := repo.Open(dir)
	defer r.Close()
	c := &collect{}
	tr := NewTree(r, time.Hour, func(string) bool { return true }, c.add)
	tr.List(context.Background())
	os.WriteFile(filepath.Join(dir, "new.rs"), []byte("x"), 0o644)
	files, n := tr.Files, 0
	tr.Files = func(ctx context.Context) ([]string, error) {
		if n++; n == 1 {
			return nil, context.DeadlineExceeded
		}
		return files(ctx)
	}
	if together(tr, 2); !c.has("new.rs", Created) {
		t.Errorf("both returned after %d listings and new.rs is not told of: %v", n, c.got)
	}
}

package core

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/trust"
)

type eventLog struct {
	mu    sync.Mutex
	names []string
}

func (e *eventLog) Emit(name string, _ any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.names = append(e.names, name)
}

func (e *eventLog) count(name string) (n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, x := range e.names {
		if x == name {
			n++
		}
	}
	return n
}

// The core's part of last authors: trust and the switch reach the reader, and a
// commit outside the app is told to the screen.
func TestLastAuthors(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"notes.rs": "fn a() {}\n"}, 0o644)
	gitInit(t, dir)
	c, _ := newTrustCore(t)
	if _, err := c.LastAuthors("notes.rs", "", nil); err != ErrNoRepo {
		t.Errorf("without a folder: %v", err)
	}
	ev := &eventLog{}
	c.SetEmitter(ev)
	pickAndOpen(t, c, dir)
	ask := func() author.Answer {
		f, err := c.ReadFile("notes.rs")
		if err != nil {
			t.Fatal(err)
		}
		a, err := c.LastAuthors("notes.rs", f.Hash, []author.Decl{{Line: 1, End: 1}})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	n := gitlist.HistoryStarts()
	if _, err := c.ListFiles(); err != nil {
		t.Fatal(err)
	}
	if a := ask(); a.State != author.Untrusted || gitlist.HistoryStarts() != n {
		t.Fatalf("before trust: %+v, %d git", a, gitlist.HistoryStarts()-n)
	}
	// the record alone, so that no language server is wanted here
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	if a := ask(); a.State != author.Final || len(a.Items) != 1 || a.Items[0].Name != "fixture" {
		t.Fatalf("trusted: %+v", a)
	}
	cmd := exec.Command("git", "-C", dir, "-c", "user.name=Other", "-c", "user.email=other@example.com", "commit", "-q", "--allow-empty", "-m", "more")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for t0 := time.Now(); ev.count(EventGitChanged) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Since(t0) > 3*time.Second {
			t.Fatal("the commit was not told within 3 seconds")
		}
	}
	ask()
	// switched off: what was remembered is gone, so asking again starts git
	in := c.Inlays()
	in.LastAuthor = false
	if _, err := c.SetInlays(in); err != nil {
		t.Fatal(err)
	}
	n = gitlist.HistoryStarts()
	ask()
	if gitlist.HistoryStarts() == n {
		t.Error("switching off did not drop what was remembered")
	}
	if _, err := c.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	n = gitlist.HistoryStarts()
	if a := ask(); a.State != author.Untrusted || gitlist.HistoryStarts() != n {
		t.Errorf("trust taken back: %+v", a)
	}
	found := false
	for _, s := range trust.Consequences() {
		found = found || strings.HasPrefix(s, "git:")
	}
	if !found {
		t.Error("the trust band does not say that history is read")
	}
}

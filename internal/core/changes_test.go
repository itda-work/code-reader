package core

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
)

// The core's part of the change inbox: no folder, trust, the event, and trust
// taken back.
func TestChangeInbox(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"notes.rs": "fn a() {}\n"}, 0o644)
	gitInit(t, dir)
	write(t, dir, map[string]string{"notes.rs": "fn b() {}\n"}, 0o644)
	c, _ := newTrustCore(t)
	if _, err := c.Changes(""); err != ErrNoRepo {
		t.Errorf("without a folder: %v", err)
	}
	ev := &eventLog{}
	c.SetEmitter(ev)
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if s, err := c.Changes(""); err != nil || s.State != changes.Untrusted {
		t.Errorf("before trust: %+v %v", s, err)
	}
	if err := c.WatchChanges(true); err != nil {
		t.Fatal(err)
	}
	// the record alone, so that no language server is wanted here
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	s, err := c.Changes("")
	if err != nil || s.State != changes.OK || len(s.Files) != 1 {
		t.Fatalf("trusted: %+v %v", s, err)
	}
	v, err := c.ChangeText(s.ID, "notes.rs")
	if err != nil || v.Old == nil || v.Old.Content != "fn a() {}\n" || v.New.Content != "fn b() {}\n" {
		t.Fatalf("%+v %v", v, err)
	}
	if got, err := c.SetRead(s.ID, "notes.rs", v.Token, map[string][]string{"": {v.Token}}); err != nil || got != "saved" {
		t.Fatalf("%q %v", got, err)
	}
	time.Sleep(300 * time.Millisecond) // past the word that the watch gives when it starts late
	n := ev.count(EventChangesMoved)
	write(t, dir, map[string]string{"notes.rs": "fn longer() {}\n"}, 0o644)
	for t0 := time.Now(); ev.count(EventChangesMoved) == n; time.Sleep(20 * time.Millisecond) {
		if time.Since(t0) > 3*time.Second {
			t.Fatal("the edit was not told")
		}
	}
	if _, err := c.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if v, err := c.ChangeText(s.ID, "notes.rs"); err != nil || v.State != changes.Untrusted || v.New != nil {
		t.Errorf("trust taken back: %+v %v", v, err)
	}
	time.Sleep(50 * time.Millisecond)
	n = ev.count(EventChangesMoved)
	write(t, dir, map[string]string{"notes.rs": "fn even_longer() {}\n"}, 0o644)
	time.Sleep(500 * time.Millisecond)
	if ev.count(EventChangesMoved) != n {
		t.Error("watched on after trust was taken back")
	}
}

// The answers have the fields the screen's contract names, no more and no less.
func TestChangeAnswersMatchTypes(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "bridge", "types.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{
		"CommitRow": changes.CommitRow{}, "ChangedFile": changes.File{}, "ChangeSet": changes.Set{},
		"ChangeSides": changes.Sides{}, "ReadMark": readmarks.Mark{}, "FileData": repo.File{},
	} {
		_, body, ok := strings.Cut(string(src), "export interface "+name+" {\n")
		if !ok {
			t.Errorf("types.ts has no %s", name)
			continue
		}
		body, _, _ = strings.Cut(body, "\n}")
		var want []string
		for _, m := range regexp.MustCompile(`(?m)^  (\w+)\??:`).FindAllStringSubmatch(body, -1) {
			want = append(want, m[1])
		}
		slices.Sort(want)
		b, _ := json.Marshal(v)
		var got map[string]any
		json.Unmarshal(b, &got)
		if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
			t.Errorf("%s:\n Go    %v\n types %v", name, keys, want)
		}
	}
}

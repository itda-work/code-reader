package core

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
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
	if got, err := c.SetRead(s.ID, "notes.rs", v.Token, map[string][]string{"": {v.Token}}, false); err != nil || got != "saved" {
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

// What was written with a change: only with a folder, with trust and for a file
// of the list, and never by way of a conversation.
func TestChangeReasons(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"notes.rs": "fn a() {}\n"}, 0o644)
	gitInit(t, dir)
	write(t, dir, map[string]string{"notes.rs": "fn b() {}\n\n#[test]\nfn c() {\n    b();\n}\n"}, 0o644)
	c, _ := newTrustCore(t)
	hunks := []changes.Hunk{{OldFrom: 1, OldTo: 1, NewFrom: 1, NewTo: 1}}
	if _, err := c.ChangeReasons(1, "notes.rs", "", "", hunks); err != ErrNoRepo {
		t.Errorf("without a folder: %v", err)
	}
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if r, err := c.ChangeReasons(1, "notes.rs", "", "", hunks); err != nil || r.State != changes.Failed || r.Reason == "" {
		t.Errorf("before trust: %+v %v", r, err)
	}
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	s, err := c.Changes("")
	if err != nil || len(s.Files) != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	v, err := c.ChangeText(s.ID, "notes.rs")
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.ChangeReasons(s.ID, "notes.rs", v.Token, "b", hunks)
	if err != nil || r.State != changes.OK || len(r.Hunks) != 1 || r.Hunks[0].Uncommitted != 1 || len(r.Tests) != 1 || r.Tests[0] != (changes.NewTest{Name: "c", Path: "notes.rs", Line: 4}) {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := c.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if r, err := c.ChangeReasons(s.ID, "notes.rs", v.Token, "b", hunks); err != nil || r.State != changes.Failed || len(r.Tests)+len(r.Hunks) != 0 {
		t.Errorf("trust taken back: %+v %v", r, err)
	}
}

// What is kept of what was read: the names that never go into a conversation are
// not kept either, and the screen can count and clear the rest.
func TestReadTexts(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"first.rs": ""}, 0o644)
	gitInit(t, dir)
	write(t, dir, map[string]string{"notes.rs": "fn b() {}\n", ".env": "KEY=1\n", "Credentials.json": "{}\n", "keys/a.pem": "x\n"}, 0o644)
	c, _ := newTrustCore(t)
	if k, err := c.KeptTexts(); err != nil || k != (changes.Kept{}) {
		t.Errorf("without a folder: %+v %v", k, err)
	}
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	s, err := c.Changes("")
	if err != nil || len(s.Files) != 4 {
		t.Fatalf("%+v %v", s, err)
	}
	for _, f := range s.Files {
		v, err := c.ChangeText(s.ID, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.SetRead(s.ID, f.Path, v.Token, map[string][]string{"k": {"h"}}, false); err != nil || got != "saved" {
			t.Fatalf("%s: %q %v", f.Path, got, err)
		}
		text, err := c.ReadText(s.ID, f.Path, "k")
		if kept := f.Path == "notes.rs"; err != nil || (text != nil) != kept || kept && *text != v.New.Content {
			t.Errorf("%s: %v %v", f.Path, text, err)
		}
	}
	marks, err := c.ReadMarks(s.ID, []string{"notes.rs"})
	if b, _ := json.Marshal(marks); err != nil || string(b) != `{"notes.rs":{"k":{"hashes":["h"],"base":"`+s.Base+`"}}}` {
		t.Errorf("%s %v", b, err) // no name of the text
	}
	if k, err := c.KeptTexts(); err != nil || k.Here != 10 || k.All != 10 {
		t.Errorf("%+v %v", k, err)
	}
	if err := c.ClearTexts(true); err != nil {
		t.Fatal(err)
	}
	if text, err := c.ReadText(s.ID, "notes.rs", "k"); text != nil || err != nil {
		t.Errorf("cleared: %v %v", text, err)
	}

	rows, err := c.RecentCommits(true)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
	if s, err = c.CommitChanges([]string{rows[0].Hash}); err != nil || s.State != changes.OK || s.Scope != changes.Commits {
		t.Errorf("%+v %v", s, err)
	}
}

// The folder that holds the app's own data is opened: what was kept of another
// project does not go into a conversation, and can be cleared from anywhere.
func TestTextsStayWithTheApp(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "project")
	write(t, dir, map[string]string{"first.rs": ""}, 0o644)
	gitInit(t, dir)
	write(t, dir, map[string]string{"notes.rs": "fn kept() {}\n"}, 0o644)
	data := filepath.Join(home, "Library", "App Data")
	c := New(Options{DataDir: data, Args: []string{dir}})
	t.Cleanup(c.Close)
	if _, err := c.OpenRepo(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	s, err := c.Changes("")
	if err != nil || len(s.Files) != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	v, _ := c.ChangeText(s.ID, "notes.rs")
	if got, err := c.SetRead(s.ID, "notes.rs", v.Token, map[string][]string{"k": {"h"}}, false); got != "saved" || err != nil {
		t.Fatal(got, err)
	}
	texts, _ := filepath.Glob(filepath.Join(data, "read", "*.texts", "*"))
	if len(texts) != 1 {
		t.Fatalf("%q", texts)
	}
	rel, _ := filepath.Rel(home, texts[0])

	over := New(Options{DataDir: data, Args: []string{home}})
	t.Cleanup(over.Close)
	if err := over.ClearTexts(false); err != ErrNoRepo {
		t.Errorf("no folder: %v", err)
	}
	if _, err := over.OpenRepo(home); err != nil {
		t.Fatal(err)
	}
	for p, secret := range map[string]bool{rel: true, "project/notes.rs": false} {
		f, err := over.ReadFile(p)
		if err != nil || f.Content != "fn kept() {}\n" {
			t.Fatalf("control: %s: %+v %v", p, f, err)
		}
		att, err := over.ChatAttach(chat.Question{Path: p, Hash: f.Hash, Selection: &chat.Selection{From: 1, To: 1, ToCol: 5}})
		if err != nil || att.Secret != secret || (att.Bytes == 0) != secret {
			t.Errorf("%s: %+v %v", p, att, err)
		}
	}

	none := New(Options{DataDir: data})
	t.Cleanup(none.Close)
	if k, err := none.KeptTexts(); err != nil || k.Here != 0 || k.All != 13 {
		t.Errorf("%+v %v", k, err)
	}
	if err := none.ClearTexts(true); err != nil {
		t.Error(err)
	}
	if k, _ := none.KeptTexts(); k.All != 0 {
		t.Errorf("%+v", k)
	}
}

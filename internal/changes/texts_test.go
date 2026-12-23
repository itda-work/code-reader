package changes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
)

// readText is what the screen gets for a mark, "<none>" for nothing.
func (e *env) readText(id int, path, key string) string {
	e.t.Helper()
	v, err := e.ReadText(id, path, key)
	must(e.t, err)
	if v == nil {
		return "<none>"
	}
	return *v
}

// stored has the contents of every text kept.
func (e *env) stored() []string {
	files, _ := filepath.Glob(filepath.Join(e.data, "read", "*.texts", "*"))
	var out []string
	for _, p := range files {
		b, _ := os.ReadFile(p)
		out = append(out, string(b))
	}
	return out
}

// Test 6: only what the core read itself, and only plain text that is no secret.
func TestKeptWhat(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "one")
	for p, body := range map[string]string{
		"a.rs": "plain\n", ".env": "KEY=1\n", "sub/.env.local": "KEY=2\n", "sub/b.rs": "in sub\n", "bin": "a\x00b", "latin.txt": "caf\xe9\n",
		"big.txt": strings.Repeat("x", repo.MaxTextSize+1), "full.txt": strings.Repeat("y", repo.MaxTextSize),
	} {
		put(t, dir, p, body)
	}
	must(t, os.Symlink("a.rs", filepath.Join(dir, "link")))
	e := inbox(t, dir)
	s := e.scanFrom("")
	if len(s.Files) != 9 {
		t.Fatal(says(s))
	}
	for _, f := range s.Files {
		mark(t, e, s, f.Path, "k", "h")
		v := e.text(s, f.Path)
		want := "<none>"
		if f.Path == "a.rs" || f.Path == "sub/b.rs" || f.Path == "full.txt" {
			want = v.New.Content
		}
		if got := e.readText(s.ID, f.Path, "k"); got != want {
			t.Errorf("%s: %.30q", f.Path, got)
		}
		if m := e.marksOf(f.Path)[f.Path]["k"]; len(m.Hashes) != 1 || m.Text != "" {
			t.Errorf("%s: the mark as the screen gets it: %+v", f.Path, m)
		}
	}
	if n := len(e.stored()); n != 3 {
		t.Errorf("%d texts kept", n)
	}
	files, _ := filepath.Glob(filepath.Join(e.data, "read", "*.json"))
	b, err := os.ReadFile(files[0])
	must(t, err)
	if n := strings.Count(string(b), `"text":`); n != 3 { // not even the hash of the others
		t.Errorf("%d marks name a text", n)
	}
	// opened from inside, the name still counts from the work tree
	put(t, dir, ".env.d/c.rs", "KEY=3\n")
	in := inboxIn(t, filepath.Join(dir, ".env.d"), e.data, true)
	s = in.want("a secret folder opened", "ok added:c.rs")
	mark(t, in, s, "c.rs", "k", "h")
	if got := in.readText(s.ID, "c.rs", "k"); got != "<none>" || len(e.stored()) != 3 {
		t.Errorf("%q", got)
	}
	// without a list nothing is kept
	e.o.Secret = nil
	put(t, dir, "z.rs", "z\n")
	s = e.scanFrom("")
	mark(t, e, s, "z.rs", "k", "h")
	if got := e.readText(s.ID, "a.rs", "k"); got != "<none>" || len(e.stored()) != 3 {
		t.Errorf("no list of secrets: %q", got)
	}
}

// A file that moved on after it was drawn is neither marked nor kept.
func TestStaleIsNotKept(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "one")
	put(t, dir, "a.rs", "drawn\n")
	e := inbox(t, dir)
	s := e.scanFrom("")
	tok := e.text(s, "a.rs").Token
	put(t, dir, "a.rs", "moved\n")
	units := map[string][]string{"k": {"h"}}
	if got, err := e.SetRead(s.ID, "a.rs", tok, units, false); got != "stale" || err != nil || len(e.stored()) != 0 {
		t.Errorf("%q %v %q", got, err, e.stored())
	}
	put(t, dir, "a.rs", "drawn\n")
	if got, err := e.SetRead(s.ID, "a.rs", tok, units, false); got != "saved" || err != nil || len(e.stored()) != 1 {
		t.Errorf("control: %q %v", got, err)
	}
}

// Test 10, through the door: v1 read, v2, v3; read again; taken back.
func TestReadTextFollowsMarks(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "v0\n")
	commit(t, dir, "one")
	e := inbox(t, dir)
	version := func(v string) Set { put(t, dir, "a.rs", v+"\n"); return e.scanFrom("") }
	is := func(s Set, want string) {
		t.Helper()
		if got := e.readText(s.ID, "a.rs", "k"); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	s := version("v1")
	is(s, "<none>")
	mark(t, e, s, "a.rs", "k", "h1")
	version("v2")
	s = version("v3")
	is(s, "v1\n")
	mark(t, e, s, "a.rs", "k", "h3")
	s = version("v4")
	is(s, "v3\n")
	back := func(hashes ...string) {
		t.Helper()
		got, err := e.SetRead(s.ID, "a.rs", e.text(s, "a.rs").Token, map[string][]string{"k": hashes}, true)
		if err != nil || got != "saved" {
			t.Fatalf("%q %v", got, err)
		}
	}
	back("h1") // to what was read before v3
	is(s, "v1\n")
	// h1 read again in v4 and taken back is not v3 read
	mark(t, e, s, "a.rs", "k", "h3")
	mark(t, e, s, "a.rs", "k", "h1")
	is(s, "v4\n")
	back("h3")
	back("h1")
	is(s, "v1\n")
	is(version("v0"), "v1\n") // the file is as in the base again
	must(t, os.Remove(filepath.Join(dir, "a.rs")))
	is(e.scanFrom(""), "v1\n")             // and gone
	again := inboxIn(t, dir, e.data, true) // and after a restart
	if got := again.readText(again.scanFrom("").ID, "a.rs", "k"); got != "v1\n" {
		t.Errorf("%q", got)
	}
}

// Test 12: what the door does not give.
func TestReadTextDoor(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "v0\n")
	put(t, dir, "b.rs", "v0\n")
	one := commit(t, dir, "one")
	put(t, dir, "a.rs", "a, read\n")
	put(t, dir, "b.rs", "b, read\n")
	e := inbox(t, dir)
	s := e.scanFrom("")
	mark(t, e, s, "a.rs", "k", "h")
	mark(t, e, s, "b.rs", "k", "h")
	two := commit(t, dir, "two")
	if got := e.readText(s.ID, "b.rs", "k"); got != "b, read\n" {
		t.Fatalf("control: %q", got)
	}
	for _, key := range []string{"", "K", "k\x00", "../k"} {
		if got := e.readText(s.ID, "a.rs", key); got != "<none>" {
			t.Errorf("no such mark %q: %q", key, got)
		}
	}
	e.commits(one, two)
	s2, err := e.Changes(t.Context(), two) // from here nothing differs, and the marks are of another base
	must(t, err)
	if says(s2) != "ok" {
		t.Fatal(says(s2))
	}
	for _, p := range []string{"b.rs", "../b.rs", "", "nothing.rs"} {
		if v, err := e.ReadText(s2.ID, p, "k"); v != nil || !errors.Is(err, ErrNotInSet) {
			t.Errorf("not listed, %q: %v %v", p, v, err)
		}
	}
	for _, id := range []int{s.ID, 0, -1, s2.ID + 1} {
		if got := e.readText(id, "b.rs", "k"); got != "<none>" {
			t.Errorf("set %d: %q", id, got)
		}
	}
	c := e.commits(two, two)
	if got := e.readText(c.ID, "b.rs", "k"); got != "<none>" {
		t.Errorf("commits: %q", got)
	}
	mark(t, e, c, "b.rs", "k", "c")
	if got := e.readText(c.ID, "b.rs", "k"); got != "<none>" || len(e.stored()) != 2 {
		t.Errorf("a mark of commits kept a text: %q", got)
	}
	s = e.scanFrom("")
	if got := e.readText(s.ID, "b.rs", "k"); got != "b, read\n" {
		t.Errorf("control: %q", got)
	}
	must(t, e.store.Set(dir, false))
	if got := e.readText(s.ID, "b.rs", "k"); got != "<none>" {
		t.Errorf("without trust: %q", got)
	}
	if got, err := e.SetRead(s.ID, "b.rs", repo.Gone, map[string][]string{"k": {"h"}}, false); err == nil && got != "stale" {
		t.Errorf("marked without trust: %q", got)
	}
	must(t, e.store.Set(dir, true))
	if got := e.readText(s.ID, "b.rs", "k"); got != "b, read\n" { // the set was not dropped here
		t.Errorf("control: %q", got)
	}
	if k := e.KeptTexts(); k.Here != 16 || k.All != 16 {
		t.Errorf("%+v", k)
	}
	must(t, e.store.Set(dir, false)) // and clearing needs no trust, nor starts git
	n := gitlist.HistoryStarts()
	if k := e.KeptTexts(); k.Here != 16 || k.All != 16 {
		t.Errorf("without trust: %+v", k)
	}
	must(t, e.ClearTexts(false))
	if k := e.KeptTexts(); k.Here != 0 || k.All != 0 || gitlist.HistoryStarts() != n {
		t.Errorf("cleared without trust: %+v", k)
	}
	must(t, e.store.Set(dir, true))
	if got := e.readText(s.ID, "b.rs", "k"); got != "<none>" || len(e.marksOf("b.rs")["b.rs"]["k"].Hashes) != 1 {
		t.Errorf("cleared: %q", got)
	}
}

// Where there is no git repository only the texts of all can be cleared.
func TestClearWithoutGit(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "one")
	put(t, dir, "a.rs", "read\n")
	e := inbox(t, dir)
	s := e.scanFrom("")
	mark(t, e, s, "a.rs", "k", "h")
	plain, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	put(t, plain, ".git", "gitdir: nowhere\n") // make test keeps its folders in this repository
	for _, trusted := range []bool{true, false} {
		p := inboxIn(t, plain, e.data, trusted)
		if k := p.KeptTexts(); k.Here != 0 || k.All != 5 {
			t.Errorf("%+v", k)
		}
		if err := p.ClearTexts(false); err == nil || !strings.Contains(err.Error(), "git 저장소가 아니어서") || len(e.stored()) != 1 {
			t.Errorf("%v, %q", err, e.stored())
		}
	}
	must(t, inboxIn(t, plain, e.data, false).ClearTexts(true))
	if len(e.stored()) != 0 {
		t.Errorf("%q", e.stored())
	}
}

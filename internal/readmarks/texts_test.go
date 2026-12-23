package readmarks

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (s *Store) folder() string { return filepath.Join(s.place()) }

// read marks key of path read in text.
func (s *Store) read(t *testing.T, path, key, text string, hashes ...string) {
	t.Helper()
	must(t, s.Set(path, "b", map[string][]string{key: hashes}, &text))
}

// back takes the last mark of key back, to these hashes.
func (s *Store) back(t *testing.T, path, key string, hashes ...string) {
	t.Helper()
	must(t, s.Undo(path, "b", map[string][]string{key: hashes}))
}

func (s *Store) gives(t *testing.T, path, key, want string) {
	t.Helper()
	if got, ok := s.Text(path, key); !ok || got != want {
		t.Errorf("%s %s: %.20q %v, want %.20q", path, key, got, ok, want)
	}
}

func (s *Store) givesNone(t *testing.T, what, path, key string) {
	t.Helper()
	if got, ok := s.Text(path, key); ok || got != "" {
		t.Errorf("%s: %.20q", what, got)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range list {
		out = append(out, n.Name())
	}
	return out
}

// age makes a file look written d ago.
func age(t *testing.T, p string, d time.Duration) {
	t.Helper()
	at := time.Now().Add(-d)
	must(t, os.Chtimes(p, at, at))
}

func ageAll(t *testing.T, dir string) {
	t.Helper()
	for _, n := range names(t, dir) {
		age(t, filepath.Join(dir, n), time.Hour)
	}
}

// Test 6: where a text goes, once, and for the user only.
func TestTextIsKept(t *testing.T) {
	s, data := fresh(t)
	s.read(t, "a.rs", "fn a", "one\n", "h1")
	s.read(t, "b.rs", "fn b", "one\n", "h1")
	s.read(t, "c.rs", "", "", "h1") // an empty file is a text too
	s.gives(t, "a.rs", "fn a", "one\n")
	s.gives(t, "c.rs", "", "")
	want := []string{nameOf("one\n"), nameOf("")}
	slices.Sort(want)
	if got := names(t, s.folder()); !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
	if s.folder() != strings.TrimSuffix(s.path, ".json")+".texts" || filepath.Dir(filepath.Dir(s.folder())) != data {
		t.Error(s.folder())
	}
	for p, mode := range map[string]os.FileMode{s.folder(): 0o700, filepath.Join(s.folder(), want[0]): 0o600} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%v %v", fi.Mode(), err)
		}
	}
	must(t, s.Set("d.rs", "b", one("h"), nil))
	s.givesNone(t, "not to be kept", "d.rs", "fn a")
	s.givesNone(t, "no such key", "a.rs", "fn b")
	s.givesNone(t, "no such file", "z.rs", "fn a")
	must(t, s.SetCommits("e.rs", one("h")))
	s.givesNone(t, "commits", "e.rs", "fn a")
}

// Test 7: what is not the text that was written is not given. The file is put
// back each time, as the control.
func TestDamagedText(t *testing.T) {
	const text = "fn a() {}\n"
	s, data := fresh(t)
	p := filepath.Join(s.folder(), nameOf(text))
	same := filepath.Join(data, "same")
	must(t, os.WriteFile(same, []byte(text), 0o600))
	for what, harm := range map[string]func() error{
		"edited":             func() error { return os.WriteFile(p, []byte("fn b() {}\n"), 0o600) },
		"cut":                func() error { return os.Truncate(p, 4) },
		"longer":             func() error { return os.WriteFile(p, []byte(text+"x"), 0o600) },
		"huge":               func() error { return os.Truncate(p, 1<<40) },
		"gone":               func() error { return os.Remove(p) },
		"a link to the same": func() error { os.Remove(p); return os.Symlink(same, p) },
		"a link in the place": func() error {
			os.Remove(p)
			os.WriteFile(p+"x", []byte(text), 0o600)
			return os.Symlink(nameOf(text)+"x", p)
		},
		"a pipe":   func() error { os.Remove(p); return syscall.Mkfifo(p, 0o600) },
		"a folder": func() error { os.Remove(p); return os.Mkdir(p, 0o700) },
		"the folder a link": func() error {
			away := s.folder() + "-away"
			os.RemoveAll(away)
			os.Rename(s.folder(), away)
			return os.Symlink(away, s.folder())
		},
	} {
		os.RemoveAll(s.folder())
		s.read(t, "a.rs", "fn a", text, "h1")
		s.gives(t, "a.rs", "fn a", text)
		must(t, harm())
		s.givesNone(t, what, "a.rs", "fn a")
		if h := s.Load().Files["a.rs"]["fn a"].Hashes; len(h) != 1 {
			t.Errorf("%s: the mark went", what)
		}
		if what == "a folder" || what == "the folder a link" {
			continue
		}
		s.read(t, "b.rs", "fn b", text, "h") // reading it again heals it
		s.gives(t, "a.rs", "fn a", text)
	}
	if b, _ := os.ReadFile(same); string(b) != text {
		t.Error("written through a link")
	}
}

// A mark may name anything once its file was edited by hand.
func TestTextNamedByHand(t *testing.T) {
	s, _ := fresh(t)
	s.read(t, "a.rs", "fn a", "one\n", "h1")
	b, err := os.ReadFile(s.path)
	must(t, err)
	for _, name := range []string{"../" + filepath.Base(s.path), "..", ".", "/etc/hosts", strings.Repeat("0", 63), ""} {
		must(t, os.WriteFile(s.path, []byte(strings.Replace(string(b), nameOf("one\n"), name, 1)), 0o600))
		if s.Load().Problem != "" {
			t.Fatal("control: the file is broken")
		}
		s.givesNone(t, name, "a.rs", "fn a")
	}
}

// Test 7: a mark is saved also when there is no room for its text.
func TestMarkWithoutRoomForText(t *testing.T) {
	big := strings.Repeat("a line\n", 10_000)
	if data := os.Getenv("NO_ROOM_DATA"); data != "" {
		signal.Ignore(syscall.SIGXFSZ)
		must(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 4096, Max: 4096}))
		s := New(data, "/made/up")
		s.read(t, "small.rs", "", "small\n", "h")
		s.gives(t, "small.rs", "", "small\n") // control: what fits is kept
		s.read(t, "big.rs", "", big, "h")
		s.givesNone(t, "no room", "big.rs", "")
		return
	}
	s, data := fresh(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestMarkWithoutRoomForText$")
	cmd.Env = append(os.Environ(), "NO_ROOM_DATA="+data)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if m := s.Load(); m.Problem != "" || len(m.Files["big.rs"][""].Hashes) != 1 {
		t.Errorf("%+v", m)
	}
	if got := names(t, s.folder()); !slices.Equal(got, []string{nameOf("small\n")}) {
		t.Errorf("left behind: %v", got)
	}
	// nor where the folder of texts cannot be made
	s, _ = fresh(t)
	must(t, os.MkdirAll(filepath.Dir(s.path), 0o700))
	must(t, os.WriteFile(s.folder(), nil, 0o600))
	s.read(t, "a.rs", "", "x\n", "h")
	if len(s.Load().Files["a.rs"][""].Hashes) != 1 {
		t.Error("not marked")
	}
}

// Test 10, the core's part: which text belongs to a mark.
func TestWhichText(t *testing.T) {
	s, data := fresh(t)
	s.read(t, "a.rs", "k", "v1", "h1", "r1")
	s.read(t, "a.rs", "k", "v3", "h3", "r3")
	s.gives(t, "a.rs", "k", "v3")
	ageAll(t, s.folder())
	s.back(t, "a.rs", "k", "r1", "h1")
	s.gives(t, "a.rs", "k", "v1")
	s.read(t, "a.rs", "k", "v4", "h4")
	s.read(t, "a.rs", "k", "v5", "h5")
	s.back(t, "a.rs", "k", "h4")
	s.gives(t, "a.rs", "k", "v4")
	s.back(t, "a.rs", "k", "h1", "r1")
	s.gives(t, "a.rs", "k", "v1")
	s.back(t, "a.rs", "k") // none
	s.givesNone(t, "taken away", "a.rs", "k")

	// Marked, not taken back: the hashes may be of any earlier mark.
	s.read(t, "c.rs", "k", "v1", "h1")
	s.read(t, "c.rs", "k", "v2", "h2")
	s.read(t, "c.rs", "k", "v3, again as v1", "h1")
	s.gives(t, "c.rs", "k", "v3, again as v1")
	s.back(t, "c.rs", "k", "h2")
	s.gives(t, "c.rs", "k", "v2")
	s.back(t, "c.rs", "k", "h1")
	s.gives(t, "c.rs", "k", "v1")

	// Read, gone, and that acknowledged: the mark was taken away by a mark.
	s.read(t, "g.rs", "k", "with it", "h1")
	s.read(t, "g.rs", "k", "without it")
	s.givesNone(t, "acknowledged", "g.rs", "k")
	ageAll(t, s.folder())
	must(t, s.SetBase("b")) // sweeps
	s.back(t, "g.rs", "k", "h1")
	s.gives(t, "g.rs", "k", "with it")

	// Two declarations of one key, taken back in another order: what is asked
	// for was never read as it is, so there is a mark and no text.
	s.read(t, "a.rs", "d", "w1", "x")
	s.read(t, "a.rs", "d", "w2", "x", "y")
	s.gives(t, "a.rs", "d", "w2")
	s.back(t, "a.rs", "d", "y")
	s.givesNone(t, "not what is remembered", "a.rs", "d")
	if m := s.Load().Files["a.rs"]["d"]; !slices.Equal(m.Hashes, []string{"y"}) || m.Text != "" {
		t.Errorf("%+v", m)
	}
	s.back(t, "a.rs", "d", "x")
	s.gives(t, "a.rs", "d", "w1")

	// only within a run: a later one does not know, and does not make it up
	s.read(t, "b.rs", "k", "v1", "h1")
	s.read(t, "b.rs", "k", "v2", "h2")
	next := New(data, "/made/up")
	next.gives(t, "b.rs", "k", "v2")
	next.back(t, "b.rs", "k", "h1")
	next.givesNone(t, "another run", "b.rs", "k")
}

// A mark taken back is again of the base it was made under.
func TestUndoBringsTheBase(t *testing.T) {
	s, _ := fresh(t)
	text := "v"
	must(t, s.Set("a.rs", "old", one("h1"), &text))
	must(t, s.Set("a.rs", "new", one("h2"), &text))
	must(t, s.Undo("a.rs", "new", one("h1")))
	if m := s.Load().Files["a.rs"]["fn a"]; m.Base != "old" || m.Text != nameOf(text) {
		t.Errorf("%+v", m)
	}
}

// What can be taken back takes no more memory than its limit.
func TestUndoIsBounded(t *testing.T) {
	s, _ := fresh(t)
	for i := range maxUndo + 5 {
		s.read(t, "a.rs", "k", fmt.Sprint(i), fmt.Sprint("h", i))
	}
	if n := len(s.undo[past("a.rs", "k")]); n != maxUndo {
		t.Errorf("%d of one declaration", n)
	}
	if s.undoLimit != maxUndoBytes {
		t.Errorf("the limit is %d", s.undoLimit)
	}
	s.undoLimit = 5000
	peak := 0
	for i := range 100 {
		p := fmt.Sprint(i%30, ".rs")
		s.read(t, p, "k", fmt.Sprint("t", i), fmt.Sprint("h", i))
		sum := 0
		for name, list := range s.undo {
			for _, m := range list {
				sum += weight(name, m)
			}
		}
		if sum != s.held || sum > s.undoLimit {
			t.Fatalf("%d counted, %d there", s.held, sum)
		}
		peak = max(peak, sum)
		if i >= 30 { // the last mark can always be taken back
			s.back(t, p, "k", fmt.Sprint("h", i-30))
			s.gives(t, p, "k", fmt.Sprint("t", i-30))
			s.read(t, p, "k", fmt.Sprint("t", i), fmt.Sprint("h", i))
		}
	}
	if peak < 3000 {
		t.Errorf("control: never near the limit: %d", peak)
	}
	many := map[string][]string{}
	for i := range 100 {
		many[fmt.Sprint("k", i)] = []string{"h"}
	}
	must(t, s.Set("z.rs", "b", many, nil))
	if len(s.undo) != 0 || s.held != 0 {
		t.Errorf("one call past the limit: %d of %d declarations", s.held, len(s.undo))
	}
}

// A mark that could not be saved does not move what taking back goes to.
func TestUndoAfterFailedSave(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	s, _ := fresh(t)
	s.read(t, "a.rs", "k", "v1", "h1")
	s.read(t, "a.rs", "k", "v2", "h2")
	dir := filepath.Dir(s.path)
	must(t, os.Chmod(dir, 0o500))
	err := s.Undo("a.rs", "b", map[string][]string{"k": {"h1"}})
	must(t, os.Chmod(dir, 0o700))
	if err == nil {
		t.Fatal("control: it was saved")
	}
	s.back(t, "a.rs", "k", "h1")
	s.gives(t, "a.rs", "k", "v1")
}

// Test 8: texts no mark names go when marks are saved, but not one that may be
// needed to take a mark back, nor one another process may be about to name.
func TestSweep(t *testing.T) {
	s, data := fresh(t)
	s.read(t, "a.rs", "k", "v1", "h1")
	s.read(t, "a.rs", "k", "v2", "h2")
	s.read(t, "b.rs", "k", "v2", "h2")
	stranger := filepath.Join(s.folder(), nameOf("written by another process"))
	must(t, os.WriteFile(stranger, []byte("written by another process"), 0o600))
	other := []string{"notes.txt", strings.Repeat("B", 64), strings.Repeat("a", 65), "text.x.tmp"}
	for _, n := range other {
		must(t, os.WriteFile(filepath.Join(s.folder(), n), nil, 0o600))
	}
	half := filepath.Join(s.folder(), "text.123.tmp")
	must(t, os.WriteFile(half, nil, 0o600))
	link := filepath.Join(s.folder(), strings.Repeat("a", 64))
	outside := filepath.Join(data, "outside")
	must(t, os.WriteFile(outside, []byte("x"), 0o600))
	age(t, outside, time.Hour)
	must(t, os.Symlink(outside, link))

	has := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	must(t, s.SetBase("c"))
	if !has(stranger) || !has(half) {
		t.Error("a file written just now went: its mark may come next")
	}
	ageAll(t, s.folder())
	future := time.Now().Add(100 * time.Hour)
	must(t, os.Chtimes(half, future, future)) // a wrong clock does not keep it for good
	must(t, s.SetBase("d"))
	if has(stranger) || has(half) {
		t.Error("control: an old one stays")
	}
	s.gives(t, "a.rs", "k", "v2")
	s.back(t, "a.rs", "k", "h1")
	s.gives(t, "a.rs", "k", "v1") // it was needed for this
	for _, n := range other {
		if !has(filepath.Join(s.folder(), n)) {
			t.Errorf("%s is not of this app and went", n)
		}
	}
	if !has(link) || !has(outside) {
		t.Error("a link was followed")
	}
	// the next run cannot take it back, so v2 stays only for b.rs, and then not
	next := New(data, "/made/up")
	ageAll(t, s.folder())
	must(t, next.SetBase("e"))
	next.gives(t, "b.rs", "k", "v2")
	must(t, next.Set("b.rs", "e", map[string][]string{"k": nil}, nil))
	must(t, New(data, "/made/up").SetBase("f"))
	if has(filepath.Join(s.folder(), nameOf("v2"))) {
		t.Error("nothing names it and it stays")
	}
	next.gives(t, "a.rs", "k", "v1")
}

// Two windows save marks into one file and collect texts at the same time. Of
// the marks one may write over the other's, as before; but every mark that is
// there has its text.
func TestTwoProcesses(t *testing.T) {
	_, data := fresh(t)
	stores := []*Store{New(data, "/made/up"), New(data, "/made/up")}
	var wg sync.WaitGroup
	for n, s := range stores {
		wg.Go(func() {
			for i := range 60 {
				text := fmt.Sprint("text ", i/2, n*(i%2)) // some texts are the same in both
				if err := s.Set(fmt.Sprintf("%d-%d.rs", n, i), "b", one("h"), &text); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	files := stores[0].Load().Files
	for p := range files {
		if _, ok := stores[0].Text(p, "fn a"); !ok {
			t.Errorf("%s has a mark and no text", p)
		}
	}
	if len(files) < 60 {
		t.Errorf("control: %d marks", len(files))
	}

	// the narrow case: B has written the text and not yet the mark when A collects
	a, b := stores[0], stores[1]
	must(t, b.keep("late"))
	must(t, a.SetBase("c"))
	text := "late"
	must(t, b.Set("late.rs", "c", one("h"), &text))
	b.gives(t, "late.rs", "fn a", "late")
	// also when it was there before, old and unnamed: writing makes it young
	must(t, b.keep("again"))
	age(t, filepath.Join(b.folder(), nameOf("again")), time.Hour)
	must(t, b.keep("again"))
	must(t, a.SetBase("d"))
	if !slices.Contains(names(t, b.folder()), nameOf("again")) {
		t.Error("a text just written again was taken for an old one")
	}
}

// fill makes a folder of n texts of 4 MB that take no room, each a minute
// younger than the one before, the last one ago old.
func fill(t *testing.T, dir string, n int, ago time.Duration) (paths []string) {
	t.Helper()
	must(t, os.MkdirAll(dir, 0o700))
	for i := range n {
		p := filepath.Join(dir, nameOf(fmt.Sprint(dir, i)))
		must(t, os.WriteFile(p, nil, 0o600))
		must(t, os.Truncate(p, 4<<20))
		age(t, p, ago+time.Duration(n-i)*time.Minute)
		paths = append(paths, p)
	}
	return paths
}

// Test 8: 64 MB here, 256 MB in all, the oldest go first and the marks stay.
func TestLimits(t *testing.T) {
	s, data := fresh(t)
	s.read(t, "old.rs", "k", "old", "h")
	age(t, filepath.Join(s.folder(), nameOf("old")), 9*time.Hour)
	mine := fill(t, s.folder(), 16, 0) // all young, so only the limit can take them
	for _, p := range mine {
		age(t, p, 5*time.Minute)
	}
	age(t, mine[3], 8*time.Minute)
	if s.Kept() != 64<<20+3 {
		t.Fatal(s.Kept())
	}
	s.read(t, "new.rs", "k", "new", "h")
	left := names(t, s.folder())
	if s.Kept() > MaxHere || len(left) != 16 || slices.Contains(left, filepath.Base(mine[3])) {
		t.Errorf("%d bytes, %d texts", s.Kept(), len(left))
	}
	s.gives(t, "new.rs", "k", "new")
	s.givesNone(t, "the oldest", "old.rs", "k")
	if len(s.Load().Files["old.rs"]["k"].Hashes) != 1 {
		t.Error("the mark went with its text")
	}

	// others: five trees of 48 MB, the third one the oldest
	read := filepath.Join(data, Folder)
	var others [][]string
	for i := range 5 {
		ago := time.Hour
		if i == 2 {
			ago = 50 * time.Hour
		}
		others = append(others, fill(t, filepath.Join(read, nameOf(fmt.Sprint("tree", i))+".texts"), 12, ago))
	}
	notOurs := fill(t, filepath.Join(read, "photos"), 40, 99*time.Hour)
	if n := KeptAll(data); n <= MaxAll {
		t.Fatalf("control: %d", n)
	}
	must(t, s.SetBase("c"))
	if n := KeptAll(data); n <= MaxAll {
		t.Error("control: a save that adds no text looks at all of them")
	}
	s.read(t, "new.rs", "k", "newer", "h2")
	if n := KeptAll(data); n > MaxAll || n < MaxAll-4<<20 {
		t.Errorf("%d in all", n)
	}
	for i, list := range others {
		for j, p := range list {
			_, err := os.Stat(p)
			if gone := err != nil; gone && i != 2 || i == 2 && j == 0 && !gone {
				t.Errorf("tree %d, text %d: gone %v", i, j, gone)
			}
		}
	}
	if _, err := os.Stat(notOurs[0]); err != nil {
		t.Error("a folder that is not of this app was touched")
	}
}

// Test 8: clearing takes the texts and nothing else.
func TestClear(t *testing.T) {
	s, data := fresh(t)
	other := New(data, "/made/elsewhere")
	s.read(t, "a.rs", "k", "here", "h")
	other.read(t, "a.rs", "k", "there!", "h")
	read := filepath.Join(data, Folder)
	outside := filepath.Join(data, "outside")
	must(t, os.MkdirAll(outside, 0o700))
	victim := filepath.Join(outside, nameOf("victim"))
	must(t, os.WriteFile(victim, []byte("victim"), 0o600))
	stay := []string{victim, s.path, other.path, filepath.Join(s.folder(), "notes.txt"), filepath.Join(s.folder(), nameOf("x")), filepath.Join(read, "x.texts", nameOf("x"))}
	must(t, os.WriteFile(stay[3], nil, 0o600))
	must(t, os.Symlink(victim, stay[4]))
	must(t, os.MkdirAll(filepath.Dir(stay[5]), 0o700))
	must(t, os.WriteFile(stay[5], []byte("x"), 0o600))
	must(t, os.Symlink(outside, filepath.Join(read, nameOf("linked")+".texts")))
	if s.Kept() != 4 || other.Kept() != 6 || KeptAll(data) != 10 {
		t.Errorf("%d %d %d", s.Kept(), other.Kept(), KeptAll(data))
	}
	must(t, s.Clear())
	s.givesNone(t, "cleared", "a.rs", "k")
	other.gives(t, "a.rs", "k", "there!")
	s.read(t, "a.rs", "k", "new", "h2")
	must(t, ClearAll(data))
	s.givesNone(t, "all cleared", "a.rs", "k")
	other.givesNone(t, "all cleared", "a.rs", "k")
	if KeptAll(data) != 0 || len(s.Load().Files) != 1 || len(other.Load().Files) != 1 {
		t.Error("marks went, or texts did not")
	}
	for _, p := range stay {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("gone: %v", reason(err))
		}
	}
	must(t, New(t.TempDir(), "/x").Clear()) // nothing there
	must(t, ClearAll(t.TempDir()))
}

// Test 9: version 1 is read as it is; the next save writes version 2.
func TestVersionOne(t *testing.T) {
	s, _ := fresh(t)
	must(t, os.MkdirAll(filepath.Dir(s.path), 0o700))
	v1 := `{"version":1,"base":"b","files":{"a.rs":{"fn a":{"hashes":["h"],"base":"b"}}}}`
	must(t, os.WriteFile(s.path, []byte(v1), 0o600))
	if m := s.Load(); m.Problem != "" || *m.Base != "b" || m.Files["a.rs"]["fn a"].Hashes[0] != "h" || len(m.Commits) != 0 {
		t.Errorf("%+v", m)
	}
	s.givesNone(t, "read before texts were kept", "a.rs", "fn a")
	if b, _ := os.ReadFile(s.path); string(b) != v1 {
		t.Error("reading wrote it")
	}
	must(t, s.SetCommits("c.rs", one("c")))
	s.read(t, "b.rs", "k", "text", "h2")
	b, err := os.ReadFile(s.path)
	must(t, err)
	var d data
	must(t, json.Unmarshal(b, &d))
	if d.Version != 2 || *d.Base != "b" || d.Files["a.rs"]["fn a"].Hashes[0] != "h" || d.Files["b.rs"]["k"].Text != nameOf("text") || d.Commits["c.rs"]["fn a"].Hashes[0] != "c" {
		t.Errorf("%s", b)
	}
}

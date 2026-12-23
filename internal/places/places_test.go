package places

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var hash = strings.Repeat("ab", 32)

func sample() Places {
	return Places{Version: Version, Tabs: []Tab{{"src/a.rs", true}, {"b.go", false}}, Active: "b.go", Side: "src/a.rs",
		Files: []File{
			{Path: "b.go", Line: 7, Anchor: [2]int{9, 3}, Head: [2]int{9, 8}, Folds: [][2]int{{10, 40}, {50, 60}}, Hash: hash},
			{Path: "src/a.rs", Line: 1, Anchor: [2]int{1, 0}, Head: [2]int{1, 0}, Folds: [][2]int{}, Hash: ""},
		}}
}

func TestSaveAndLoad(t *testing.T) {
	data := filepath.Join(t.TempDir(), "not made yet")
	s := New(data, "/work/tea")
	if p := s.Load(); p.Tabs == nil || p.Files == nil || len(p.Tabs)+len(p.Files) != 0 || p.Version != Version {
		t.Errorf("nothing kept: %+v", p)
	}
	if err := s.Save(sample()); err != nil {
		t.Fatal(err)
	}
	if p := New(data, "/work/tea").Load(); !reflect.DeepEqual(p, sample()) {
		t.Errorf("%+v", p)
	}
	if p := New(data, "/work/tea2").Load(); len(p.Tabs) != 0 {
		t.Errorf("another folder has them too: %+v", p)
	}
	for path, want := range map[string]fs.FileMode{s.path: 0o600, filepath.Dir(s.path): 0o700} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v %v", filepath.Base(path), fi.Mode(), err)
		}
	}
	if strings.Contains(filepath.Base(s.path), "tea") {
		t.Error("the file is named after the folder")
	}

	// the same again is not written
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(s.path, old, old)
	if err := s.Save(sample()); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(s.path); !fi.ModTime().Equal(old) {
		t.Error("written although nothing changed")
	}
	next := sample()
	next.Active = "src/a.rs"
	if err := s.Save(next); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(s.path); fi.ModTime().Equal(old) || s.Load().Active != "src/a.rs" {
		t.Error("control: a change is not written")
	}
	left, _ := os.ReadDir(filepath.Dir(s.path))
	if len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

// What cannot be read counts as nothing, and the next save takes its place.
func TestBrokenFile(t *testing.T) {
	good, _ := json.Marshal(sample())
	for name, body := range map[string]string{
		"empty": "", "cut": string(good[:len(good)/2]), "no json": "hello", "list": "[]", "null": "null",
		"no version": `{"tabs":[{"path":"a.rs"}]}`, "version 0": `{"version":0,"tabs":[{"path":"a.rs"}]}`,
		"version is text": `{"version":"1","tabs":[{"path":"a.rs"}]}`, "other shape": `{"version":1,"tabs":{"path":"a.rs"}}`,
		"too large": `{"version":1,"tabs":[{"path":"a.rs"}],"x":"` + strings.Repeat("x", MaxBytes) + `"}`,
	} {
		s := New(t.TempDir(), "/r")
		os.MkdirAll(filepath.Dir(s.path), 0o700)
		os.WriteFile(s.path, []byte(body), 0o600)
		if p := s.Load(); len(p.Tabs) != 0 || len(p.Files) != 0 || p.Tabs == nil {
			t.Errorf("%s: %+v", name, p)
		}
		if err := s.Save(sample()); err != nil || !reflect.DeepEqual(s.Load(), sample()) {
			t.Errorf("%s: not written over: %v", name, err)
		}
	}
}

// A file of a newer app stays as it is, whatever else is in it and wherever the
// version stands.
func TestNewerFile(t *testing.T) {
	for _, body := range []string{
		`{"version":2,"tabs":[{"path":"a.rs","keep":true}]}`,
		`{"panes":[{"tabs":["a.rs"]}],"tabs":"none","version":7}`,
		`{"version":2,"x":"` + strings.Repeat("x", MaxBytes) + `"}`,
	} {
		s := New(t.TempDir(), "/r")
		os.MkdirAll(filepath.Dir(s.path), 0o700)
		os.WriteFile(s.path, []byte(body), 0o600)
		if p := s.Load(); len(p.Tabs) != 0 {
			t.Errorf("used: %+v", p)
		}
		if err := s.Save(sample()); !errors.Is(err, ErrNewer) {
			t.Errorf("Save: %v", err)
		}
		if b, _ := os.ReadFile(s.path); string(b) != body {
			t.Errorf("changed: %.80s", b)
		}
	}
}

// Whoever calls Save, and whatever is in the file, only plain names inside the
// folder and no more than the limits come out.
func TestOnlyPlainNames(t *testing.T) {
	bad := []string{"", ".", "..", "../secret", "a/../../secret", "a/../b.rs", "./a.rs", "a//b.rs", "/etc/hosts", "a\x00b", strings.Repeat("d/", maxPath) + "a.rs"}
	p := Places{Version: Version}
	for _, b := range bad {
		p.Tabs = append(p.Tabs, Tab{Path: b})
		p.Files = append(p.Files, File{Path: b})
	}
	p.Tabs = append(p.Tabs, Tab{Path: "ok.rs"}, Tab{Path: "ok.rs", Keep: true})
	p.Files = append(p.Files, File{Path: "ok.rs", Line: -4, Anchor: [2]int{0, -1}, Head: [2]int{1 << 40, 1 << 40}, Hash: "../x", Folds: [][2]int{{1, 2}}}, File{Path: "ok.rs", Line: 9},
		File{Path: "folds.rs", Hash: hash, Folds: [][2]int{{-1, 4}, {5, 5}, {9, 3}, {3, 9}, {0, 1 << 40}}})
	check := func(what string, got Places) {
		t.Helper()
		if !reflect.DeepEqual(got.Tabs, []Tab{{Path: "ok.rs"}}) || got.Active != "" || got.Side != "" || len(got.Files) != 2 {
			t.Errorf("%s: %+v", what, got)
			return
		}
		if f := got.Files[0]; f.Line != 1 || f.Anchor != [2]int{1, 0} || f.Head != [2]int{maxPos, maxPos} || f.Hash != "" || len(f.Folds) != 0 {
			t.Errorf("%s: %+v", what, f)
		}
		if f := got.Files[1]; !reflect.DeepEqual(f.Folds, [][2]int{{3, 9}}) {
			t.Errorf("%s: %+v", what, f)
		}
	}
	for _, b := range bad {
		p.Active, p.Side = b, b
		s := New(t.TempDir(), "/r")
		if err := s.Save(p); err != nil {
			t.Fatal(err)
		}
		if raw, _ := os.ReadFile(s.path); strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "etc") {
			t.Fatalf("written: %s", raw)
		}
		check("saved", s.Load())
		// the same put there by hand
		raw, _ := json.Marshal(p)
		if len(raw) > MaxBytes {
			t.Fatal("control: the file is too large to be read")
		}
		os.WriteFile(s.path, raw, 0o600)
		check("by hand", s.Load())
	}
}

func TestLimits(t *testing.T) {
	var p Places
	for i := range 3 * MaxFiles {
		name := fmt.Sprintf("%s%d.rs", strings.Repeat("folder/", 300), i)
		p.Tabs = append(p.Tabs, Tab{Path: name})
		f := File{Path: name, Hash: hash}
		for k := range 3 * MaxFolds {
			f.Folds = append(f.Folds, [2]int{1_000_000_000 + k, 1_000_000_001 + k})
		}
		p.Files = append(p.Files, f)
	}
	c := clean(p)
	if len(c.Tabs) != MaxTabs || len(c.Files) != MaxFiles || len(c.Files[0].Folds) != MaxFolds {
		t.Errorf("%d tabs, %d files, %d folds", len(c.Tabs), len(c.Files), len(c.Files[0].Folds))
	}
	if b, _ := json.Marshal(c); len(b) <= MaxBytes {
		t.Fatalf("control: only %d bytes", len(b))
	}
	s := New(t.TempDir(), "/r")
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(s.path)
	if err != nil || fi.Size() > MaxBytes {
		t.Fatalf("%v %v", fi, err)
	}
	got := s.Load()
	if len(got.Tabs) != MaxTabs || len(got.Files) == 0 || got.Files[0].Path != p.Files[0].Path {
		t.Errorf("the last seen are not what stays: %d tabs, %d files", len(got.Tabs), len(got.Files))
	}
}

func TestOnly(t *testing.T) {
	asked := map[string]int{}
	got := sample().Only(func(p string) bool { asked[p]++; return p == "src/a.rs" })
	if len(got.Tabs) != 1 || len(got.Files) != 1 || got.Active != "" || got.Side != "src/a.rs" {
		t.Errorf("%+v", got)
	}
	if asked["src/a.rs"] != 1 || asked["b.go"] != 1 || len(asked) != 2 {
		t.Errorf("asked %v", asked)
	}
}

// A folder that cannot be written leaves what was there, and the error does not
// tell where the data folder is.
func TestCannotWrite(t *testing.T) {
	data := t.TempDir()
	os.WriteFile(filepath.Join(data, Folder), []byte("a file in the way"), 0o600)
	err := New(data, "/r").Save(sample())
	if err == nil || strings.Contains(err.Error(), data) {
		t.Errorf("%v", err)
	}
}

func TestOpening(t *testing.T) {
	data := t.TempDir()
	if got := LeftOpening(data); got != "" {
		t.Errorf("%q", got)
	}
	open := func(root string) {
		if err := Opening(data, root); err != nil {
			t.Fatal(err)
		}
	}
	open("/a")
	Opened(data, "/a")
	if got := LeftOpening(data); got != "" {
		t.Errorf("ended, still %q", got)
	}
	open("/a")
	Opened(data, "/b")
	if got := LeftOpening(data); got != "/a" {
		t.Errorf("%q", got)
	}
	if got := LeftOpening(data); got != "" {
		t.Errorf("told twice: %q", got)
	}
}

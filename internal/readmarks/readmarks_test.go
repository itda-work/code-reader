package readmarks

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func fresh(t *testing.T) (*Store, string) {
	t.Helper()
	data := t.TempDir()
	return New(data, "/made/up"), data
}

func one(h string) map[string][]string { return map[string][]string{"fn a": {h}} }

func TestSetAndLoad(t *testing.T) {
	s, data := fresh(t)
	if m := s.Load(); m.Base != nil || len(m.Files) != 0 || m.Problem != "" {
		t.Errorf("before anything: %+v", m)
	}
	if err := s.Set("src/a.rs", "base1", one("h1"), nil); err != nil {
		t.Fatal(err)
	}
	// another window on the same work tree writes in between
	other := New(data, "/made/up")
	if err := other.Set("src/b.rs", "base2", one("h2"), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("src/a.rs", "base2", map[string][]string{"": {"t"}}, nil); err != nil {
		t.Fatal(err)
	}
	m := New(data, "/made/up").Load()
	if m.Base == nil || *m.Base != "base1" {
		t.Errorf("the first mark stores the base: %v", m.Base)
	}
	if a := m.Files["src/a.rs"]; len(a) != 2 || a["fn a"].Hashes[0] != "h1" || a["fn a"].Base != "base1" || a[""].Base != "base2" || m.Files["src/b.rs"] == nil {
		t.Errorf("%+v", m.Files)
	}
	if len(New(data, "/made/elsewhere").Load().Files) != 0 {
		t.Error("another work tree sees the marks")
	}
	if err := s.Set("src/b.rs", "base2", map[string][]string{"fn a": nil}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBase(""); err != nil {
		t.Fatal(err)
	}
	if m = s.Load(); m.Files["src/b.rs"] != nil || m.Base == nil || *m.Base != "" {
		t.Errorf("%+v", m)
	}
	fi, err := os.Stat(s.path)
	if err != nil || fi.Mode().Perm() != 0o600 || filepath.Dir(s.path) != filepath.Join(data, "read") {
		t.Errorf("%s %v %v", s.path, fi.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(data, "read", "*.tmp")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Test 15: whatever is wrong with the file, nothing in it counts as read.
func TestBadFiles(t *testing.T) {
	good := `{"version":1,"base":"b","files":{"a.rs":{"fn a":{"hashes":["h"],"base":"b"}}}}`
	for _, c := range []struct {
		name, body string
		anew       bool // choosing a base puts it aside; else it is not touched
	}{
		{"cut off", good[:len(good)-9], true},
		{"empty", "", true},
		{"no version", `{"files":{"a.rs":{"fn a":{"hashes":["h"]}}}}`, true},
		{"another shape", `{"version":1,"base":"b","files":[1]}`, true},
		{"no base", `{"version":1,"files":{}}`, true}, // it would mean "never used"
		{"no base, version 2", `{"version":2,"files":{}}`, true},
		{"marks without a base", `{"version":2,"base":null,"files":{"a.rs":{"fn a":{"hashes":["h"],"base":"b"}}}}`, true},
		{"newer", `{"version":3,"files":{"a.rs":{"fn a":{"hashes":["h"],"base":"b"}}}}`, false},
		{"newer, another shape", `{"version":7,"files":[1]}`, false},
		{"unreadable", good, false},
	} {
		s, _ := fresh(t)
		if err := s.SetBase("b"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.path, []byte(good), 0o600); err != nil {
			t.Fatal(err)
		}
		if m := s.Load(); m.Files["a.rs"]["fn a"].Hashes == nil || m.Problem != "" {
			t.Fatalf("control: %+v", m)
		}
		os.WriteFile(s.path, []byte(c.body), 0o600)
		if c.name == "unreadable" {
			if os.Getuid() == 0 {
				continue
			}
			os.Chmod(s.path, 0)
		}
		// said again by a second start: nothing but a choice makes it new
		for _, s := range []*Store{s, s, {path: s.path}} {
			if m := s.Load(); len(m.Files) != 0 || m.Base != nil || m.Problem == "" || strings.Contains(m.Problem, s.path) {
				t.Errorf("%s: %+v", c.name, m)
			}
		}
		if err := s.Set("b.rs", "b", one("h"), nil); err == nil {
			t.Errorf("%s: a mark was saved, and with it a base nobody chose", c.name)
		}
		if err := s.SetBase("c"); (err == nil) != c.anew {
			t.Errorf("%s: choosing: %v", c.name, err)
		}
		aside, _ := filepath.Glob(s.path + ".broken-*")
		os.Chmod(s.path, 0o600)
		now, _ := os.ReadFile(s.path)
		switch {
		case c.anew:
			if m := s.Load(); m.Problem != "" || m.Base == nil || *m.Base != "c" || len(m.Files) != 0 {
				t.Errorf("%s: after choosing: %+v", c.name, m)
			}
			if kept, _ := os.ReadFile(append(aside, "none")[0]); len(aside) != 1 || string(kept) != c.body {
				t.Errorf("%s: put aside %v %q", c.name, aside, kept)
			}
		case len(aside) != 0 || string(now) != c.body:
			t.Errorf("%s: the file was touched: %v %q", c.name, aside, now)
		}
	}
}

// Where the new file cannot be written (a full disk) the broken one stays: a
// missing one would mean "never used". The limit on file size is for a whole
// process, so the test runs itself again.
func TestBrokenStaysWhenDiskIsFull(t *testing.T) {
	if data := os.Getenv("FULL_DISK_DATA"); data != "" {
		signal.Ignore(syscall.SIGXFSZ)
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{}); err != nil {
			t.Fatal(err)
		}
		if err := New(data, "/made/up").SetBase("base1"); err == nil {
			t.Error("control: it was written")
		}
		return
	}
	s, data := fresh(t)
	if err := s.SetBase("base1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(s.path, 5); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrokenStaysWhenDiskIsFull$")
	cmd.Env = append(os.Environ(), "FULL_DISK_DATA="+data)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if m := s.Load(); m.Problem != ErrBroken.Error() {
		t.Errorf("%+v", m)
	}
}

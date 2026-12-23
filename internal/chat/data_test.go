package chat

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itda-work/code-reader/internal/repo"
)

// dataLab opens root and gives the app's data folder data, both under one new
// folder. A text the user read before is in it, and a link in root leads there.
func dataLab(t *testing.T, root, data string) (r *repo.Repo, dataDir string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, data = filepath.Join(base, root), filepath.Join(base, data)
	for p, text := range map[string]string{
		filepath.Join(data, "read/x.texts/abc"): "KEPT\n", filepath.Join(data, "read/x.json"): "KEPT\n", filepath.Join(data, "trust.json"): "KEPT\n",
		filepath.Join(root, "a.rs"): "plain\n",
	} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if r, err = repo.Open(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, data
}

// The folder that holds the app's data is opened: nothing of the data goes along
// with a question, by whatever name.
func TestDataIsNotAttached(t *testing.T) {
	r, data := dataLab(t, "home", "home/Library/App Data/reader")
	for link, to := range map[string]string{"link.txt": "Library/App Data/reader/read/x.texts/abc", "folder": "Library/App Data", "twice.txt": "link.txt"} {
		if err := os.Symlink(to, filepath.Join(r.Path(), link)); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(r.Path(), "Library/App Data/reader2"), 0o755)
	os.WriteFile(filepath.Join(r.Path(), "Library/App Data/reader2/a"), []byte("plain\n"), 0o644)
	alias := filepath.Join(filepath.Dir(r.Path()), "alias")
	if err := os.Symlink(data, alias); err != nil {
		t.Fatal(err)
	}
	try := func(data, p string) (Attached, string) {
		t.Helper()
		f, err := r.Read(p)
		if err != nil || f.Kind != repo.KindText {
			t.Logf("control: %s is not opened on this disk: %+v %v", p, f, err)
			return Attached{Secret: true}, ""
		}
		q := Question{Text: "?", Path: p, Hash: f.Hash, Visible: &Lines{1, 1}, Selection: &Selection{From: 1, To: 1, ToCol: 4}}
		att, text, err := Attach(r, data, q)
		if err != nil {
			t.Errorf("%s: %v", p, err)
		}
		if _, msg, err := compose(r, data, q); err != nil || att.Secret && (strings.Contains(msg, "KEPT") || strings.Contains(msg, "reader-")) {
			t.Errorf("%s: %q %v", p, msg, err)
		}
		return att, text
	}
	for _, d := range []string{data, alias} {
		for _, p := range []string{"Library/App Data/reader/read/x.texts/abc", "Library/App Data/reader/read/x.json", "Library/App Data/reader/trust.json",
			"library/app data/READER/read/X.texts/abc", "link.txt", "folder/reader/read/x.texts/abc", "twice.txt"} {
			if att, text := try(d, p); !att.Secret || text != "" || att.Visible != nil {
				t.Errorf("%s: %+v %q", p, att, text)
			}
		}
	}
	for _, p := range []string{"a.rs", "Library/App Data/reader2/a"} {
		if att, text := try(data, p); att.Secret || text != "plai" {
			t.Errorf("control: %s: %+v %q", p, att, text)
		}
	}
	if att, text := try(t.TempDir(), "link.txt"); att.Secret || text != "KEPT" {
		t.Errorf("control: with the data elsewhere: %+v %q", att, text)
	}
}

func TestDataRules(t *testing.T) {
	for _, c := range []struct{ root, data, want string }{
		{"home", "home/Library/App Data/reader", "Library/App*Data/reader"},
		{"home", "home/a (1)/한글, [x]*/r", "a*1*/*x*/r"},
		{"home", "home", "*"},
		{"data/read", "data", "*"},
		{"home/work", "home/data", ""},
		{"home", "home2", ""},
	} {
		r, data := dataLab(t, c.root, c.data)
		got, err := dataName(r.Path(), data)
		if err != nil || got != c.want {
			t.Errorf("%s in %s: %q %v, want %q", c.data, c.root, got, err, c.want)
		}
		args, err := options(launch{root: r.Path(), data: data})
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range []string{"Read(**/" + c.want + ")", "Read(**/" + c.want + "/**)"} {
			if slices.Contains(args, rule) != (c.want != "") {
				t.Errorf("%s in %s: %s in %q", c.data, c.root, rule, args)
			}
		}
		if slices.Contains(args, "Read(**/)") || !slices.Contains(args, "Read(**/.env)") {
			t.Errorf("%q", args)
		}
	}
	// not known where: no session, rather than an open one
	for _, bad := range []string{"", filepath.Join(t.TempDir(), "none")} {
		if _, err := options(launch{root: t.TempDir(), data: bad}); err != errData {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// The rules reach the program that is started, also when the data folder was
// not there before.
func TestStartedWithDataRules(t *testing.T) {
	l := newLab(t, nil, nil)
	l.data = filepath.Join(l.root, "app data")
	l.open()
	l.ask("질문")
	if a := l.wait(); a.end.Problem != nil {
		t.Fatalf("%+v", a.end.Problem)
	}
	if st := l.starts(); len(st) != 1 || !slices.Contains(st[0].Args, "Read(**/app*data/**)") {
		t.Errorf("%+v", st)
	}
}

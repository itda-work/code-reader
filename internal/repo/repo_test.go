package repo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"
)

func open(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func TestCleanRelRejects(t *testing.T) {
	for _, bad := range []string{"", ".", "/etc/passwd", "../x", "a/../../x", "a/..", "a/../b", "..", "a\x00b"} {
		if _, err := CleanRel(bad); !errors.Is(err, ErrRejected) {
			t.Errorf("CleanRel(%q) = %v, want ErrRejected", bad, err)
		}
	}
	for in, want := range map[string]string{"a/b.rs": "a/b.rs", "./a": "a", "a//b": "a/b", "한글/파일.py": "한글/파일.py"} {
		if got, err := CleanRel(in); err != nil || got != want {
			t.Errorf("CleanRel(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestReadConfinement(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	write(t, root, "in.txt", []byte("inside\n"))
	write(t, root, "sub/deep.txt", []byte("deep\n"))
	write(t, outside, "secret.txt", []byte("secret\n"))
	link := func(target, name string) {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(outside, "secret.txt"), "abs-out")   // absolute target outside
	link("../outside/secret.txt", "rel-out")                // relative target outside
	link("rel-out", "link-to-link-out")                     // link to a link that leaves
	link(outside, "dir-out")                                // folder outside
	link("in.txt", "ok-link")                               // stays inside
	link("ok-link", "ok-link-link")                         // link to link, inside
	link("sub", "ok-dir")                                   // folder inside
	link(filepath.Join(outside, "nothing"), "dangling-out") // dangling, outside
	r := open(t, root)

	for _, name := range []string{
		"../outside/secret.txt", filepath.Join(outside, "secret.txt"), "/etc/hosts",
		"abs-out", "rel-out", "link-to-link-out", "dir-out/secret.txt", "dangling-out", "sub/../../outside/secret.txt",
	} {
		f, err := r.Read(name)
		if !errors.Is(err, ErrRejected) {
			t.Errorf("Read(%q) = kind %q, err %v; want ErrRejected", name, f.Kind, err)
		}
		if strings.Contains(f.Content, "secret") {
			t.Errorf("Read(%q) leaked outside content", name)
		}
	}
	for _, name := range []string{"in.txt", "ok-link", "ok-link-link", "ok-dir/deep.txt", "sub/deep.txt"} {
		f, err := r.Read(name)
		if err != nil || f.Kind != KindText {
			t.Errorf("Read(%q) = %q, %v; want text", name, f.Kind, err)
		}
	}
}

func TestReadKinds(t *testing.T) {
	dir := newGitRepo(t, map[string]string{"gone.rs": "fn main() {}\n", "keep.rs": "x\n"})
	write(t, dir, "big.txt", bytes.Repeat([]byte("a"), MaxTextSize+1))
	write(t, dir, "exact.txt", bytes.Repeat([]byte("b\n"), MaxTextSize/2))
	write(t, dir, "bin.dat", []byte{0x89, 'P', 'N', 'G', 0, 0, 1, 2})
	write(t, dir, "latin1.txt", []byte("caf\xe9 na\xefve\n"))
	write(t, dir, "empty.txt", nil)
	write(t, dir, "crlf.txt", []byte("a\r\nb\r\n"))
	write(t, dir, "mixed.txt", []byte("a\r\nb\n"))
	write(t, dir, "한글.py", []byte("# 주석\n"))
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "gone.rs")); err != nil { // tracked, deleted on disk
		t.Fatal(err)
	}
	r := open(t, dir)

	check := func(name string, want Kind) File {
		t.Helper()
		f, err := r.Read(name)
		if err != nil {
			t.Fatalf("Read(%q): %v", name, err)
		}
		if f.Kind != want {
			t.Fatalf("Read(%q).Kind = %q, want %q", name, f.Kind, want)
		}
		return f
	}
	if f := check("big.txt", KindTooLarge); f.Content != "" || f.Size != MaxTextSize+1 {
		t.Errorf("big: content %d bytes, size %d", len(f.Content), f.Size)
	}
	if f := check("exact.txt", KindText); len(f.Content) != MaxTextSize {
		t.Errorf("exact: %d", len(f.Content))
	}
	if f := check("bin.dat", KindBinary); f.Content != "" || f.Size != 8 {
		t.Errorf("binary: %+v", f)
	}
	f := check("latin1.txt", KindText)
	if !f.InvalidUTF8 || f.InvalidBytes != 2 || !utf8.ValidString(f.Content) || f.Content != "caf� na�ve\n" {
		t.Errorf("latin1: %+v", f)
	}
	if f := check("empty.txt", KindText); f.Content != "" || f.Size != 0 || f.LineEnding != "" || f.InvalidUTF8 {
		t.Errorf("empty: %+v", f)
	}
	if f := check("crlf.txt", KindText); f.Content != "a\r\nb\r\n" || f.LineEnding != "crlf" {
		t.Errorf("crlf: %+v", f)
	}
	if f := check("mixed.txt", KindText); f.LineEnding != "mixed" {
		t.Errorf("mixed: %+v", f)
	}
	if f := check("한글.py", KindText); f.Content != "# 주석\n" || f.LineEnding != "lf" {
		t.Errorf("hangul: %+v", f)
	}
	check("gone.rs", KindMissing)
	check("never-existed.rs", KindMissing)
	check("pipe", KindNotFile) // must not hang
	check("keep.rs", KindText)

	// git still has the deleted tracked file, but the listing holds only names
	// that exist; reading it says missing (above)
	l, err := r.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != "git" || slices.Contains(l.Files, "gone.rs") || !slices.Contains(l.Files, "keep.rs") {
		t.Errorf("listing should hold keep.rs and not the deleted gone.rs: %+v", l)
	}
	if l.Dropped < 1 {
		t.Errorf("confirm should report the dropped name: %+v", l)
	}
}

func TestFilesGit(t *testing.T) {
	dir := newGitRepo(t, map[string]string{
		".gitignore":      "target/\n*.log\n",
		"src/main.rs":     "fn main() {}\n",
		"한글 폴더/설명.md":     "# 설명\n",
		"docs/guide.md":   "x\n",
		".github/ci.yaml": "on: push\n",
	})
	write(t, dir, "untracked.py", []byte("print(1)\n"))
	write(t, dir, "새파일.rs", []byte("\n"))
	write(t, dir, "target/debug/out", []byte("x"))
	write(t, dir, "run.log", []byte("x"))
	r := open(t, dir)
	l, err := r.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != "git" {
		t.Fatalf("source %q", l.Source)
	}
	slices.Sort(l.Files)
	want := []string{".github/ci.yaml", ".gitignore", "docs/guide.md", "src/main.rs", "untracked.py", "새파일.rs", "한글 폴더/설명.md"}
	slices.Sort(want)
	if !slices.Equal(l.Files, want) {
		t.Errorf("files\n got %q\nwant %q", l.Files, want)
	}

	// a subfolder opened on its own is the root; paths are relative to it
	sub := open(t, filepath.Join(dir, "docs"))
	l, err = sub.Files(context.Background())
	if err != nil || !slices.Equal(l.Files, []string{"guide.md"}) {
		t.Errorf("subfolder listing %v %v", l.Files, err)
	}

	// an ignored folder opened on its own: git lists nothing, so walk it
	ign := open(t, filepath.Join(dir, "target"))
	l, err = ign.Files(context.Background())
	if err != nil || l.Source != "walk" || !slices.Equal(l.Files, []string{"debug/out"}) {
		t.Errorf("ignored folder listing %+v %v", l, err)
	}
}

func TestFilesWalk(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.rs", []byte("x"))
	write(t, dir, "src/b.py", []byte("x"))
	write(t, dir, "한글/다.txt", []byte("x"))
	write(t, dir, ".hidden/c.txt", []byte("x"))
	write(t, dir, ".env.example", []byte("x"))
	write(t, dir, "src/.cache/d", []byte("x"))
	outside := t.TempDir()
	write(t, outside, "o.txt", []byte("x"))
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	r := open(t, dir)
	l, err := r.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != "walk" {
		t.Fatalf("source %q (is the temp folder inside a git work tree?)", l.Source)
	}
	slices.Sort(l.Files)
	// the folder symlink is listed as an entry but not descended into
	want := []string{".env.example", "a.rs", "linked", "src/b.py", "한글/다.txt"}
	if !slices.Equal(l.Files, want) {
		t.Errorf("files\n got %q\nwant %q", l.Files, want)
	}
	if f, err := r.Read("linked/o.txt"); !errors.Is(err, ErrRejected) {
		t.Errorf("read through folder link: %+v %v", f, err)
	}
}

func TestStat(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", []byte("1"))
	r := open(t, dir)
	s1, err := r.Stat("a.txt")
	if err != nil || !s1.Exists || s1.Size != 1 {
		t.Fatalf("%+v %v", s1, err)
	}
	if s, err := r.Stat("none"); err != nil || s.Exists {
		t.Fatalf("%+v %v", s, err)
	}
	// below a file there is nothing, below a link that leaves the folder it is not known
	if s, err := r.Stat("a.txt/b/c.txt"); err != nil || s.Exists {
		t.Fatalf("%+v %v", s, err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Stat("out/x"); err == nil {
		t.Fatal("outside: no error")
	}
	if _, err := r.Stat("../x"); !errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}
}

// Present: nothing there is false; a file, a folder, or a link (even one that
// leaves the root) is there. A path through a link that leaves the root is an
// error, not "nothing there", and the outside is not read.
func TestPresent(t *testing.T) {
	base := t.TempDir()
	root, away := filepath.Join(base, "root"), filepath.Join(base, "away")
	for _, d := range []string{filepath.Join(root, "dir"), away} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "a.rs"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(away, "x.rs"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(away, "x.rs"), filepath.Join(root, "lnk.rs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, c := range []struct {
		rel     string
		present bool
		err     bool
	}{
		{"a.rs", true, false},
		{"dir", true, false},
		{"lnk.rs", true, false},
		{"gone.rs", false, false},
		{"dir/gone.rs", false, false},
		{"out/x.rs", false, true},
		{"../away/x.rs", false, true},
	} {
		got, err := r.Present(c.rel)
		if got != c.present || (err != nil) != c.err {
			t.Errorf("Present(%q) = %v, %v; want %v, error %v", c.rel, got, err, c.present, c.err)
		}
	}
	// positive control: the link does lead to a file outside
	if _, err := os.Stat(filepath.Join(root, "out", "x.rs")); err != nil {
		t.Fatalf("control: %v", err)
	}
}

package repo

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gitID(body string) string {
	s := sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(body), body))
	return hex.EncodeToString(s[:])
}

// The hashes are git's, also when a CRLF lies across two pieces read.
func TestSum(t *testing.T) {
	dir := t.TempDir()
	bodies := []string{"", "a\n", "a\r\nb\r\n", "\r", "\r\r\n\n\r", "end\r",
		strings.Repeat("x", 64<<10-1) + "\r\nrest\r\n", strings.Repeat("x", 64<<10-1) + "\rrest", strings.Repeat("\r\n", 100_000)}
	for i, b := range bodies {
		write(t, dir, fmt.Sprintf("f%d", i), []byte(b))
	}
	must(t, os.Symlink("f1", filepath.Join(dir, "link")))
	r, err := Open(dir)
	must(t, err)
	defer r.Close()
	sum := func(name, want string) Sum {
		n, ok, err := r.Names().Find(name)
		if !ok || err != nil {
			t.Fatal(name, ok, err)
		}
		s, err := r.Sum(t.Context(), n, want)
		must(t, err)
		return s
	}
	for i, b := range bodies {
		name := fmt.Sprintf("f%d", i)
		s := sum(name, strings.Repeat("0", 40))
		if s.ID != gitID(b) {
			t.Errorf("%s: %s", name, s.ID)
		}
		lf := ""
		if strings.Contains(b, "\r\n") {
			lf = gitID(strings.ReplaceAll(b, "\r\n", "\n"))
		}
		if s.LF != lf {
			t.Errorf("%s: LF %q, want %q", name, s.LF, lf)
		}
		if s = sum(name, gitID(b)); s.LF != "" {
			t.Errorf("%s: LF worked out for nothing", name)
		}
	}
	if s := sum("link", strings.Repeat("0", 40)); s.ID != gitID("f1") {
		t.Errorf("a link is its text: %+v", s)
	}
	want := sha256.Sum256([]byte("blob 2\x00a\n"))
	if s := sum("f1", strings.Repeat("0", 64)); s.ID != hex.EncodeToString(want[:]) {
		t.Errorf("SHA-256: %+v", s)
	}
}

// What was looked up is what is read, or nothing: a link put in its place
// between the two is not followed.
func TestSwappedForALink(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", []byte("a\n"))
	write(t, dir, "secret.txt", []byte("s\n"))
	r, err := Open(dir)
	must(t, err)
	defer r.Close()
	n, ok, err := r.Names().Find("a.txt")
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	must(t, os.Remove(filepath.Join(dir, "a.txt")))
	must(t, os.Symlink("secret.txt", filepath.Join(dir, "a.txt")))
	if s, err := r.Sum(t.Context(), n, strings.Repeat("0", 40)); !errors.Is(err, ErrMoved) {
		t.Errorf("%+v %v", s, err)
	}
	if f, err := r.Read("a.txt"); err != nil || f.Content != "s\n" {
		t.Errorf("control: Read follows it: %+v %v", f, err)
	}
	if e, err := r.Exact(t.Context(), "a.txt"); err != nil || e.Link != "secret.txt" || e.File.Content != "" {
		t.Errorf("%+v %v", e, err)
	}
	for _, bad := range []string{"../a", "/etc/hosts", ""} {
		if _, err := r.Exact(t.Context(), bad); !errors.Is(err, ErrRejected) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if e, err := r.Exact(t.Context(), "none.txt"); err != nil || e.Token != Gone || e.File != nil {
		t.Errorf("%+v %v", e, err)
	}
}

// Two names of one file (a hard link) are not taken for each other.
func TestFindHardLink(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "pan.txt", []byte("x\n"))
	must(t, os.Link(filepath.Join(dir, "pan.txt"), filepath.Join(dir, "Pot.txt")))
	r, err := Open(dir)
	must(t, err)
	defer r.Close()
	if n, ok, _ := r.Names().Find("pot.txt"); ok {
		t.Errorf("found as %s", n.Path)
	}
	if _, err := os.Lstat(filepath.Join(dir, "pot.txt")); err != nil {
		return // a disk that tells case apart
	}
	if n, ok, _ := r.Names().FindAnyCase("pot.txt"); !ok || n.Path != "Pot.txt" {
		t.Errorf("%v %s", ok, n.Path)
	}
}

// endsAfter is a context that ends after it was asked n times.
type endsAfter struct {
	context.Context
	n int
}

func (e *endsAfter) Err() error {
	if e.n--; e.n < 0 {
		return context.Canceled
	}
	return nil
}

// Reading ends in the middle of a file, not after it.
func TestReadingEnds(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "big", nil)
	must(t, os.Truncate(filepath.Join(dir, "big"), 64<<30)) // sparse: takes no room
	r, err := Open(dir)
	must(t, err)
	defer r.Close()
	n, _, err := r.Names().Find("big")
	must(t, err)
	if _, err := r.Sum(&endsAfter{t.Context(), 5}, n, strings.Repeat("0", 40)); !errors.Is(err, context.Canceled) {
		t.Errorf("Sum: %v", err)
	}
	// past the first MaxTextSize, which is read in another way
	if _, err := r.Exact(&endsAfter{t.Context(), 1000}, "big"); !errors.Is(err, context.Canceled) {
		t.Errorf("Exact: %v", err)
	}
}

// A stamp moves when only the permission does.
func TestStampHasMode(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.sh", []byte("a\n"))
	r, err := Open(dir)
	must(t, err)
	defer r.Close()
	stamps := func() [2]Stamp {
		a, err := r.Stat("a.sh")
		must(t, err)
		d, err := r.DirStamps(".")
		must(t, err)
		return [2]Stamp{a, d["a.sh"]}
	}
	before := stamps()
	must(t, os.Chmod(filepath.Join(dir, "a.sh"), 0o755))
	if after := stamps(); after[0] == before[0] || after[1] == before[1] {
		t.Errorf("%+v", after)
	}
}

package repo

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The confirm step on its own, without git: whatever names come in, only the
// ones that exist inside the root come out, in the same order.
func TestConfirm(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	write(t, outside, "secret.txt", []byte("s\n"))
	write(t, outside, "sub/deep.txt", []byte("d\n"))
	write(t, dir, "a.rs", []byte("a\n"))
	write(t, dir, "src/b.rs", []byte("b\n"))
	write(t, dir, "한글 폴더/설명.md", []byte("k\n"))
	must(t, os.Symlink(outside, filepath.Join(dir, "out")))                               // folder link leaving the root
	must(t, os.Symlink("src", filepath.Join(dir, "srclink")))                             // folder link staying inside
	must(t, os.Symlink("a.rs", filepath.Join(dir, "alink")))                              // file link staying inside
	must(t, os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "leak"))) // file link leaving
	must(t, os.Symlink("nowhere", filepath.Join(dir, "dangling")))
	write(t, dir, "\u1112\u1161\u11ab.txt", []byte("nfd\n")) // "한.txt" stored decomposed

	in := []string{
		"a.rs",
		"missing.rs", // not on disk
		"../" + filepath.Base(outside) + "/secret.txt",
		"src/../a.rs",                        // ".." inside, even though it would land inside
		filepath.Join(outside, "secret.txt"), // absolute
		"/etc/hosts",
		"out/secret.txt", // under a folder link that leaves the root
		"out/sub/deep.txt",
		"out",          // the link itself is in the root
		"srclink/b.rs", // under a folder link that stays inside
		"alink",
		"leak", // last segment is a link: the link is there; Read refuses the target
		"dangling",
		"src/b.rs",
		"한글 폴더/설명.md",
		"한글 폴더/없음.md",
		"한.txt", // asked for composed (as git with precomposeUnicode stores it)
		"./a.rs", "a.rs/", "src//b.rs", "", "a\x00b",
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got := r.confirm(in)
	want := []string{"a.rs", "out", "srclink/b.rs", "alink", "leak", "dangling", "src/b.rs", "한글 폴더/설명.md", "한.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("confirm:\n got  %q\n want %q", got, want)
	}
	// what was kept but points outside is still refused by Read
	if _, err := r.Read("leak"); err == nil {
		t.Fatal("Read followed a link out of the root")
	}
	if f, err := r.Read("dangling"); err != nil || f.Kind != KindMissing {
		t.Fatalf("dangling: %+v %v", f, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

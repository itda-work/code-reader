package changes

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/gitlist"
)

// What the watch has to notice so that "nothing left to read" stays true.
func TestWatchSeesAll(t *testing.T) {
	const nfd = "\u1112\u1161\u11ab.txt" // 한.txt as other programs may write it
	dir := newRepo(t)
	for _, f := range []string{"a.rs", "gen/out.txt", nfd} {
		put(t, dir, f, "v0\n")
	}
	commit(t, dir, "one")
	put(t, dir, ".gitignore", "gen/\nbuild/\n")
	put(t, dir, "build/x", "x\n")
	git(t, dir, "rm", "-q", "-r", "--cached", "gen")
	e := inbox(t, dir)
	e.scanFrom("")
	e.Watch(true)
	settle := func() int64 { time.Sleep(400 * time.Millisecond); return e.moved.Load() }
	for _, c := range []struct {
		what  string
		do    func()
		moves bool
	}{
		{"an empty folder", func() { must(t, os.MkdirAll(filepath.Join(dir, "src/new/deep"), 0o755)) }, false},
		{"a file in it", func() { put(t, dir, "src/new/deep/b.py", "b\n") }, true},
		{"an edit of that file", func() { put(t, dir, "src/new/deep/b.py", "b, longer\n") }, true},
		{"chmod", func() { must(t, os.Chmod(filepath.Join(dir, "a.rs"), 0o755)) }, true},
		{"a file of the base that is ignored now", func() { put(t, dir, "gen/out.txt", "v1, longer\n") }, true},
		{"a name with letters taken apart", func() { put(t, dir, nfd, "v1, longer\n") }, true},
		{"an ignored file", func() { put(t, dir, "build/deep/y", "y\n") }, false},
	} {
		n := settle()
		c.do()
		if c.moves {
			waitFor(t, c.what, func() bool { return e.moved.Load() > n })
		} else if got := settle(); got != n {
			t.Errorf("%s: told %d times", c.what, got-n)
		}
	}
}

// A marks file that cannot be used does not move the base: the reader is asked,
// at every start, until there is a choice.
func TestBrokenMarksAskForTheBase(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		harm  func(p string) error
		keeps bool // the file can be replaced, so the choice outlives this run
	}{
		{"broken", func(p string) error { return os.Truncate(p, 20) }, true},
		{"newer", func(p string) error { return os.WriteFile(p, []byte(`{"version":9}`), 0o600) }, false},
		{"unreadable", func(p string) error { return os.Chmod(p, 0) }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "unreadable" && os.Getuid() == 0 {
				t.Skip("root reads everything")
			}
			dir := newRepo(t)
			put(t, dir, "a.rs", "a0\n")
			put(t, dir, "b.rs", "b0\n")
			first := commit(t, dir, "one")
			put(t, dir, "a.rs", "a1\n")
			put(t, dir, "b.rs", "b1\n")
			e := inbox(t, dir)
			mark(t, e, e.want("first use pins HEAD", "ok changed:a.rs changed:b.rs"), "a.rs", "k", "h")
			commit(t, dir, "the agent commits, b.rs is not read yet")
			files, _ := filepath.Glob(filepath.Join(e.data, "read", "*.json"))
			must(t, c.harm(files[0]))

			for range 2 {
				e = inboxIn(t, dir, e.data, true)
				if s := e.want("a start", "noBase"); s.Reason == "" || strings.Contains(s.Reason, e.data) {
					t.Errorf("%+v", s)
				}
				if m := e.marksOf("a.rs"); len(m["a.rs"]) != 0 {
					t.Errorf("shown as read: %v", m)
				}
			}
			if _, err := e.Recent(ctx, false); err != nil {
				t.Fatal(err)
			}
			must(t, e.SetBase(ctx, first))
			s := e.want("chosen", "ok changed:a.rs changed:b.rs")
			if s.Base != first || (s.MarksProblem == "") != c.keeps {
				t.Errorf("%+v", s)
			}
			next := inboxIn(t, dir, e.data, true)
			if c.keeps {
				next.want("the start after", "ok changed:a.rs changed:b.rs")
			} else {
				next.want("the start after", "noBase")
			}
		})
	}
	t.Run("the file goes away", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", "a0\n")
		commit(t, dir, "one")
		put(t, dir, "a.rs", "a1\n")
		e := inbox(t, dir)
		mark(t, e, e.scanFrom(""), "a.rs", "k", "h")
		commit(t, dir, "two")
		e = inboxIn(t, dir, e.data, true)
		e.want("before", "ok changed:a.rs")
		must(t, os.RemoveAll(filepath.Join(e.data, "read")))
		e.want("after", "ok changed:a.rs")
	})
}

// "mode" is said only when nothing else changed; else the file is named.
func TestModeWithMore(t *testing.T) {
	dir := newRepo(t)
	for _, f := range []string{"both.sh", "ends.sh", "mode.sh", "text.sh", "conv.bin"} {
		put(t, dir, f, "one\ntwo\n")
	}
	must(t, os.Symlink("text.sh", filepath.Join(dir, "link")))
	commit(t, dir, "one")
	put(t, dir, ".git/info/attributes", "*.bin filter=x\n")
	must(t, os.Remove(filepath.Join(dir, "link")))
	put(t, dir, "both.sh", "more\n")
	put(t, dir, "ends.sh", "one\r\ntwo\r\n")
	put(t, dir, "text.sh", "more\n")
	put(t, dir, "conv.bin", "more\n")
	put(t, dir, "link", "a file now\n")
	put(t, dir, "new.txt", "x\n")
	put(t, dir, "new\u202e.sh", "x\n")
	for _, f := range []string{"both.sh", "ends.sh", "mode.sh", "conv.bin", "link", "new\u202e.sh"} {
		must(t, os.Chmod(filepath.Join(dir, f), 0o755))
	}
	s := inbox(t, dir).want("modes", "ok changed:both.sh unknown:conv.bin changed:ends.sh type:link mode:mode.sh added:new.txt added:new\u202e.sh changed:text.sh")
	if len(s.Notes) != 2 || s.Notes[0] != "실행 권한도 바뀐 파일: both.sh, conv.bin, ends.sh 외 1개" || s.Notes[1] != "실행할 수 있는 새 파일: new.sh" {
		t.Errorf("%q", s.Notes)
	}
}

// One huge file does not hold a scan, a text or a mark past the time limit or
// past taking trust back.
func TestHugeFile(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.bin", "a\n")
	commit(t, dir, "one")
	put(t, dir, "a.bin", "b\n")
	e := inbox(t, dir)
	s := e.want("small", "ok changed:a.bin")
	token := e.text(s, "a.bin").Token
	must(t, os.Truncate(filepath.Join(dir, "a.bin"), 200<<30)) // sparse
	// quick runs f and takes trust back while it reads
	quick := func(what string, f func()) {
		t.Helper()
		over := make(chan struct{})
		go func() { defer close(over); f() }()
		time.Sleep(300 * time.Millisecond)
		select {
		case <-over:
			t.Errorf("control: %s was over before trust was taken back", what)
		default:
		}
		must(t, e.store.Set(dir, false))
		e.Drop()
		select {
		case <-over:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s goes on without trust", what)
		}
		must(t, e.store.Set(dir, true))
	}
	quick("SetRead", func() {
		if got, err := e.SetRead(s.ID, "a.bin", token, map[string][]string{"": {"x"}}, false); got != "stale" || err != nil {
			t.Errorf("SetRead: %q %v", got, err)
		}
	})
	quick("Changes", func() {
		if s := e.scanFrom(""); s.State != Untrusted {
			t.Errorf("%+v", s)
		}
	})
	must(t, os.Truncate(filepath.Join(dir, "a.bin"), 3))
	s = e.scanFrom("")
	must(t, os.Truncate(filepath.Join(dir, "a.bin"), 200<<30))
	quick("Text", func() {
		if v := e.text(s, "a.bin"); v.State != Untrusted {
			t.Errorf("%+v", v)
		}
	})
	e.o.Timeout = 700 * time.Millisecond
	t0 := time.Now()
	if s := e.scanFrom(""); s.State != Failed || s.Reason == "" || time.Since(t0) > 3*time.Second {
		t.Errorf("the time limit: %v %+v", time.Since(t0), s)
	}
}

// A commit cannot make the inbox show what is in .git.
func TestDotGitInCommit(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.txt", "a\n")
	commit(t, dir, "one")
	blob := git(t, dir, "rev-parse", "HEAD:a.txt")
	for i, name := range []string{".git/config", ".GIT/config", ".g\u200cit/config", "sub/.Git", ".gitx"} {
		raw, _ := treeObject(name, blob)
		p := filepath.Join(filepath.Dir(dir), "rawtree")
		must(t, os.WriteFile(p, raw, 0o644))
		tree := git(t, dir, "hash-object", "-t", "tree", "-w", "--literally", p)
		git(t, dir, "update-ref", "HEAD", git(t, dir, "commit-tree", "-m", "crafted", tree))
		s := inbox(t, dir).scanFrom("")
		if i == 4 { // control: an ordinary name is listed
			if says(s) != "ok renamed:a.txt<.gitx/renamed" || s.Skipped != 0 {
				t.Errorf("control: %q", says(s))
			}
		} else if says(s) != "ok added:a.txt" || s.Skipped != 1 || !noted(s, "둘 수 없는 이름의 파일이 1개") {
			t.Errorf("%q: %q %+v", name, says(s), s)
		}
	}
}

// A filter can have the name of the word that says there is none.
func TestFilterNamedUnset(t *testing.T) {
	for _, word := range []string{"unset", "unspecified"} {
		dir := newRepo(t)
		put(t, dir, ".gitattributes", "named.txt filter="+word+"\noff.txt -filter\n")
		for _, f := range []string{"named.txt", "off.txt", "plain.txt"} {
			put(t, dir, f, "text\n")
		}
		git(t, dir, "config", "filter."+word+".clean", "tr a-z A-Z")
		git(t, dir, "config", "filter."+word+".smudge", "tr A-Z a-z")
		commit(t, dir, "one")
		if got := git(t, dir, "show", "HEAD:named.txt"); got != "TEXT" {
			t.Fatalf("control: git did not run the filter %s: %q", word, got)
		}
		put(t, dir, "off.txt", "more\n")
		put(t, dir, "plain.txt", "more\n")
		want := map[string]string{
			// "-filter" is told in the same word, so off.txt cannot be told either
			"unset":       "ok unknown:named.txt unknown:off.txt changed:plain.txt",
			"unspecified": "ok unknown:named.txt changed:off.txt unknown:plain.txt",
		}[word]
		e := inbox(t, dir)
		e.want(word, want)
		git(t, dir, "config", "--remove-section", "filter."+word)
		e.want("no such filter", "ok changed:named.txt changed:off.txt changed:plain.txt")
	}
}

// With a split index git itself moves one time stamp, and nothing else.
func TestSplitIndex(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "a\n")
	commit(t, dir, "one")
	git(t, dir, "update-index", "--split-index")
	shared, _ := filepath.Glob(filepath.Join(dir, ".git/sharedindex.*"))
	if len(shared) != 1 {
		t.Fatal(shared)
	}
	old := time.Now().Add(-1000 * time.Hour)
	must(t, os.Chtimes(shared[0], old, old))
	before := treeOf(t, dir)
	if _, err := gitlist.List(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	inbox(t, dir).want("scan", "ok")
	if treeOf(t, dir) == before {
		t.Error("git leaves the time alone now: say so in gitlist and trust.Consequences")
	}
	must(t, os.Chtimes(shared[0], old, old))
	if treeOf(t, dir) != before {
		t.Error("more than the time of the shared index moved")
	}
}

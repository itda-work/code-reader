package changes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/gitlist"
)

// reasons4 asks about the hunks of path; each is {oldFrom, oldTo, newFrom, newTo}.
func (e *env) reasons4(s Set, path, name string, hunks ...[4]int) Reasons {
	e.t.Helper()
	hs := []Hunk{}
	for _, h := range hunks {
		hs = append(hs, Hunk{h[0], h[1], h[2], h[3]})
	}
	r, err := e.Reasons(e.t.Context(), s.ID, path, e.text(s, path).Token, name, hs)
	must(e.t, err)
	return r
}

// tells gives an answer as "title+title u1 b1 ?1 removed | ...".
func tells(r Reasons) string {
	if r.State != OK {
		return string(r.State)
	}
	var out []string
	for _, h := range r.Hunks {
		var w []string
		for _, i := range h.Commits {
			w = append(w, r.Commits[i].Title)
		}
		parts := []string{}
		if len(w) > 0 {
			parts = append(parts, strings.Join(w, "+"))
		}
		for _, n := range []struct {
			sign string
			n    int
		}{{"u", h.Uncommitted}, {"b", h.Before}, {"?", h.Unknown}} {
			if n.n > 0 {
				parts = append(parts, fmt.Sprint(n.sign, n.n))
			}
		}
		if h.RemovedBy != "" {
			parts = append(parts, "removed")
		}
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, " | ")
}

func (e *env) wantReasons(what, want string, s Set, path string, hunks ...[4]int) Reasons {
	e.t.Helper()
	r := e.reasons4(s, path, "", hunks...)
	if got := tells(r); got != want {
		e.t.Errorf("%s: %q, want %q (%s)", what, got, want, r.Reason)
	}
	return r
}

func add(from, to int) [4]int    { return [4]int{0, 0, from, to} }
func remove(from, to int) [4]int { return [4]int{from, to, 0, 0} }

// Test 2: a body moved without a commit is new in the file and old in the
// history. The commit that once wrote it is not named.
func TestReasonsBeforeTheBase(t *testing.T) {
	dir := newRepo(t)
	steps := "    fill();\n    // counted twice\n    measure();\n    heat();\n    wait();\n    pour();\n"
	put(t, dir, "k.rs", "fn brew() {\n"+steps+"}\n\nfn serve() {\n    cup();\n}\n")
	old := commit(t, dir, "long before")
	put(t, dir, "x", "")
	base := commit(t, dir, "the base")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "x", "1")
	head := commit(t, dir, "after")
	put(t, dir, "k.rs", "fn serve() {\n    cup();\n"+steps+"}\n")
	s := e.want("moved", "ok changed:k.rs changed:x")
	if s.Base != base || s.Head != head {
		t.Fatalf("%+v", s)
	}
	r := e.wantReasons("the moved body", "b6", s, "k.rs", add(3, 8))
	if len(r.Commits) != 0 {
		t.Errorf("%+v", r.Commits)
	}
	// control: git itself names the old commit for these lines
	said, err := gitlist.BlameAll(t.Context(), e.store, dir, head, "k.rs")
	must(t, err)
	if c := said.Commits[said.Lines[1].Commit]; c.Hash != old {
		t.Errorf("control: blame names %+v", c)
	}
}

// Test 3: who wrote the lines, in the folder.
func TestReasonsWork(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n2\n3\n4\n5\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")

	put(t, dir, "a.rs", "1\nx\n3\n4\n5\n")
	n := gitlist.HistoryStarts()
	s := e.scanFrom("")
	n = gitlist.HistoryStarts()
	e.wantReasons("HEAD is the base", "u1", s, "a.rs", [4]int{2, 2, 2, 2})
	if got := gitlist.HistoryStarts() - n; got > 2 { // the old text, for Text and for the range
		t.Errorf("git started %d times though nothing was committed", got)
	}

	commit(t, dir, "two\n\nBecause of x.")
	put(t, dir, "a.rs", "1\nx\ny\n3\n5\n")
	commit(t, dir, "three")
	put(t, dir, "a.rs", "1\nx\ny\nz\n3\n5\nlast\n")
	put(t, dir, "new.rs", "n\n")
	s = e.scanFrom("")
	r := e.wantReasons("each line its own", "two+three u1 | removed | u1", s, "a.rs", [4]int{2, 2, 2, 4}, remove(4, 4), add(7, 7))
	if len(r.Commits) != 2 || !slices.Equal(r.Commits[0].Body, []string{"Because of x."}) || len(r.Commits[1].Body) != 0 || r.Commits[0].Hash != git(t, dir, "rev-parse", "HEAD^") {
		t.Errorf("%+v", r.Commits)
	}
	e.wantReasons("not committed at all, with the empty last line", "u2", s, "new.rs", add(1, 2))
	e.wantReasons("another order", "u1 | two", s, "a.rs", add(7, 7), add(2, 2))
	n = gitlist.HistoryStarts()
	r, err := e.Reasons(t.Context(), s.ID, "a.rs", e.repoToken("a.rs"), "", []Hunk{{2, 2, 2, 4}})
	if err != nil || tells(r) != "two+three u1" || gitlist.HistoryStarts() != n {
		t.Errorf("asked again: %q %v, git started %d times", tells(r), err, gitlist.HistoryStarts()-n)
	}
	// only the end of the last line: git has no line for it
	put(t, dir, "a.rs", "1\nx\ny\n3\n5")
	s = e.scanFrom("")
	e.wantReasons("no line break at the end", "two | b1", s, "a.rs", add(2, 2), add(5, 5))
	put(t, dir, "a.rs", "1\nx\ny\n3\n5\n")
	s = e.scanFrom("")
	e.wantReasons("nothing but the last break", "?1", s, "a.rs", add(6, 6))
	// line breaks as the screen counts them
	put(t, dir, "cr.rs", "a\rb\r\nc\n")
	commit(t, dir, "breaks")
	s = e.scanFrom("")
	// git takes the first two for one line and names who changed either of them last
	e.wantReasons("a lone CR", "breaks ?2", s, "cr.rs", add(1, 3))
	must(t, e.SetBase(t.Context(), s.Head))
	put(t, dir, "x.rs", "x\n")
	head := commit(t, dir, "more")
	put(t, dir, "cr.rs", "a\rb\r\nC\n")
	e.wantReasons("a lone CR before the base", "u1 b2", e.scanFrom(""), "cr.rs", add(1, 3))
	put(t, dir, "cr.rs", "a\rB\r\nc\n")
	head = commit(t, dir, "one of two")
	e.wantReasons("a lone CR, that commit alone", "one of two", e.commits(head, head), "cr.rs", [4]int{2, 2, 2, 2})
}

// A name whose letters are in parts on the disk, in the commit or in both, with
// either setting of git.
func TestReasonsComposedNames(t *testing.T) {
	const parts, whole = "d/\u1112\u1161\u11ab.rs", "d/\ud55c.rs"
	for _, set := range []string{"true", "false"} {
		for _, in := range []string{parts, whole} {
			for _, on := range []string{parts, whole} {
				what := fmt.Sprintf("setting %s, commit %+q, disk %+q", set, in, on)
				dir := newRepo(t)
				git(t, dir, "config", "core.precomposeUnicode", set)
				put(t, dir, "x", "x\n")
				commit(t, dir, "base")
				e := inbox(t, dir)
				e.scanFrom("")
				// fast-import takes the name as it is
				stream := "commit refs/heads/main\ncommitter F <f@example.com> 2000000000 +0000\ndata 5\nadded\nfrom refs/heads/main^0\nM 100644 inline " + in + "\ndata 4\n1\n2\n\n"
				p := filepath.Join(filepath.Dir(dir), "stream")
				must(t, os.WriteFile(p, []byte(stream), 0o644))
				if out, err := tryGit(dir, "-c", "alias.load=!git fast-import --quiet < '"+p+"'", "load"); err != nil {
					t.Fatal(out)
				}
				git(t, dir, "reset", "-q")
				put(t, dir, on, "1\n2\n3\n")
				if tree := git(t, dir, "ls-tree", "-r", "-z", "HEAD"); !strings.Contains(tree, in) {
					t.Fatalf("%s: control: %+q", what, tree)
				}
				s := e.scanFrom("")
				if len(s.Files) != 1 {
					t.Fatalf("%s: %+v", what, s)
				}
				e.wantReasons(what+", work", "added | u1", s, s.Files[0].Path, add(1, 2), add(3, 3))
				head := git(t, dir, "rev-parse", "HEAD")
				c := e.commits(head, head)
				e.wantReasons(what+", the commit", "added", c, c.Files[0].Path, add(1, 2))
				put(t, dir, "x", "y\n")
				git(t, dir, "add", "x")
				git(t, dir, "commit", "-q", "-m", "next")
				c = e.commits(head, git(t, dir, "rev-parse", "HEAD"))
				for _, f := range c.Files {
					if f.Path != "x" {
						e.wantReasons(what+", two commits", "added", c, f.Path, add(1, 2))
					}
				}
			}
		}
	}
}

// The same with the opened folder itself, as plain git commits it.
func TestReasonsComposedFolders(t *testing.T) {
	const parts, whole = "\u1112\u1161\u11ab", "\ud55c"
	for _, folder := range []string{parts, whole} {
		dir := newRepo(t)
		git(t, dir, "config", "core.precomposeUnicode", "true")
		names := []string{"a.rs", parts + "1.rs", whole + "2.rs"}
		write := func(text string) {
			for _, n := range names {
				put(t, dir, folder+"/"+n, text)
			}
		}
		write("1\n")
		base := commit(t, dir, "base")
		write("1\n2\n")
		two := commit(t, dir, "two")
		write("1\n2\n3\n")
		three := commit(t, dir, "three")
		write("1\n2\n3\n4\n")
		for _, open := range []string{dir, filepath.Join(dir, folder)} {
			e := inbox(t, open)
			_, err := e.Recent(t.Context(), false)
			must(t, err)
			must(t, e.SetBase(t.Context(), base))
			s, c := e.scanFrom(""), Set{}
			if len(s.Files) != len(names) {
				t.Fatalf("%+q: %+v", open, s)
			}
			for _, f := range s.Files {
				e.wantReasons(fmt.Sprintf("folder %+q, opened %v, %+q, work", folder, open != dir, f.Path), "two | three | u1", s, f.Path, add(2, 2), add(3, 3), add(4, 4))
			}
			c = e.commits(two, three)
			for _, f := range c.Files {
				e.wantReasons(fmt.Sprintf("folder %+q, opened %v, %+q, commits", folder, open != dir, f.Path), "two | three", c, f.Path, add(2, 2), add(3, 3))
			}
		}
	}
}

// Whatever keeps blame from finding a file that the commit lists, its lines are
// not said to be uncommitted.
func TestReasonsNotFoundByBlame(t *testing.T) {
	const parts, whole = "\u1112\u1161\u11ab.rs", "\ud55c.rs"
	dir := newRepo(t)
	git(t, dir, "config", "core.precomposeUnicode", "true")
	put(t, dir, "a.rs", "1\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "a.rs", "1\n2\n")
	put(t, dir, parts, "1\n") // git composes the name
	commit(t, dir, "after")
	put(t, dir, "new.rs", "1\n")
	bin, err := exec.LookPath("git")
	must(t, err)
	fake := t.TempDir()
	must(t, os.WriteFile(filepath.Join(fake, "git"), []byte("#!/bin/sh\ncase \" $* \" in *\" blame \"*) echo 'fatal: no such path x in HEAD' >&2; exit 128;; esac\nexec '"+bin+"' \"$@\"\n"), 0o755))
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
	s := e.scanFrom("")
	e.wantReasons("listed by its name", "?1", s, "a.rs", add(2, 2))
	e.wantReasons("control: not in the commit", "u1", s, "new.rs", add(1, 1))
	for _, f := range s.Files {
		if f.Path == parts || f.Path == whole {
			e.wantReasons("listed by another spelling", "?1", s, f.Path, add(1, 1))
			return
		}
	}
	t.Errorf("%+v", s.Files)
}

// The screen pairs the first closing brace with the old one, blame the second.
// Of one commit held against its parent, all that is new is its own.
func TestReasonsOneCommit(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "a();\nif err {\n    return 1;\n}\nnext();\nlast(1);\n")
	commit(t, dir, "base")
	put(t, dir, "a.rs", "a();\nif err {\n    return 2;\n}\nif gone {\n    return 3;\n}\nnext();\nlast(2);\n")
	one := commit(t, dir, "adds")
	e := inbox(t, dir)
	e.wantReasons("one commit", "adds | adds | adds", e.commits(one, one), "a.rs", [4]int{3, 3, 3, 3}, add(5, 7), [4]int{6, 6, 9, 9})
	said, err := gitlist.BlameAll(t.Context(), e.store, dir, one, "a.rs")
	must(t, err)
	if c := said.Commits[said.Lines[6].Commit]; c.Subject != "base" {
		t.Errorf("control: blame names %+v", c)
	}
}

// Many messages to read do not keep the text of the next row waiting.
func TestReasonsLeaveRoom(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "")
	put(t, dir, "b.rs", "1\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")
	text := ""
	for i := range 20 {
		text += fmt.Sprintln(i)
		put(t, dir, "a.rs", text)
		commit(t, dir, fmt.Sprint("c", i))
	}
	put(t, dir, "b.rs", "2\n")
	s := e.scanFrom("")
	token := e.text(s, "a.rs").Token
	started := slowGit(t, "--format=%B")
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Reasons(ctx, s.ID, "a.rs", token, "", []Hunk{{0, 0, 1, 20}})
	}()
	waitFor(t, "a message", func() bool { _, err := os.Stat(started); return err == nil })
	time.Sleep(200 * time.Millisecond) // the others have begun, too
	read := make(chan Sides, 1)
	go func() { v, _ := e.Text(t.Context(), s.ID, "b.rs"); read <- v }()
	select {
	case v := <-read:
		if v.State != OK {
			t.Errorf("%+v", v)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Error("the next row waits for the messages")
	}
	stop()
	<-done
}

// Titles of megabytes do not keep others, such as Drop, waiting.
func TestRecentLeavesTheLock(t *testing.T) {
	dir := newRepo(t)
	var in strings.Builder
	title := strings.Repeat("some words of a title ", 2<<20/22)
	for i := range 3 {
		fmt.Fprintf(&in, "commit refs/heads/main\ncommitter F <f@example.com> %d +0000\ndata %d\n%s\nM 100644 inline a.rs\ndata 2\n%d\n\n", 1700000000+i, len(title), title, i)
	}
	p := filepath.Join(filepath.Dir(dir), "stream")
	must(t, os.WriteFile(p, []byte(in.String()), 0o644))
	if out, err := tryGit(dir, "-c", "alias.load=!git fast-import --quiet < '"+p+"'", "load"); err != nil {
		t.Fatal(out)
	}
	git(t, dir, "reset", "-q", "--hard")
	e := inbox(t, dir)
	done := make(chan int, 1)
	go func() { rows, _ := e.Recent(t.Context(), false); done <- len(rows) }()
	var longest time.Duration
	begun := time.Now()
	for {
		t0 := time.Now()
		e.mu.Lock()
		longest = max(longest, time.Since(t0))
		e.mu.Unlock()
		select {
		case n := <-done:
			if all := time.Since(begun); n != 3 || longest > max(all/3, 50*time.Millisecond) {
				t.Errorf("%d rows, the lock was held for %v of %v", n, longest, all)
			}
			return
		case <-time.After(time.Millisecond):
		}
	}
}

func (e *env) repoToken(path string) string {
	e.t.Helper()
	x, err := e.repo.Exact(e.t.Context(), path)
	must(e.t, err)
	return x.Token
}

// Test 3: a base that is not an ancestor, merges, a rename in the history, and a
// history that does not meet.
func TestReasonsHistories(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n2\n3\n4\n5\n6\n7\n8\n")
	commit(t, dir, "root")
	put(t, dir, "a.rs", "1\nb\n3\n4\n5\n6\n7\n8\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "a.rs", "1\nB\n3\n4\n5\n6\n7\n8\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "--amend", "-m", "amended")
	s := e.scanFrom("")
	if s.Ahead != -1 {
		t.Fatalf("control: the base is still in the history: %+v", s)
	}
	e.wantReasons("amended", "amended | b1", s, "a.rs", [4]int{2, 2, 2, 2}, add(3, 3))

	git(t, dir, "checkout", "-q", "-b", "side")
	put(t, dir, "a.rs", "1\nB\n3\n4\n5\n6\n7\nside\n")
	commit(t, dir, "on the side")
	git(t, dir, "checkout", "-q", "main")
	put(t, dir, "a.rs", "main\nB\n3\n4\n5\n6\n7\n8\n")
	commit(t, dir, "on main")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "side")
	s = e.scanFrom("")
	e.wantReasons("over a merge", "on main | on the side", s, "a.rs", [4]int{1, 1, 1, 1}, [4]int{8, 8, 8, 8})

	git(t, dir, "mv", "a.rs", "b.rs")
	commit(t, dir, "rename")
	put(t, dir, "b.rs", "main\nB\n3\n4\n5\n6\n7\nside\nmore\n")
	commit(t, dir, "more")
	s = e.scanFrom("")
	e.wantReasons("a new name", "on main+amended b5 | on the side+more", s, "b.rs", add(1, 7), add(8, 9))

	git(t, dir, "checkout", "-q", "--orphan", "other")
	commit(t, dir, "orphan")
	s = e.scanFrom("")
	e.wantReasons("histories that do not meet", "?9", s, "b.rs", add(1, 9))

	// back before the base: what is there is older than it
	git(t, dir, "checkout", "-q", "main")
	s = e.scanFrom("")
	must(t, e.SetBase(t.Context(), s.Head))
	git(t, dir, "reset", "-q", "--hard", "HEAD~3")
	s = e.scanFrom("")
	e.wantReasons("reset", "b8", s, "a.rs", add(1, 8))
}

func TestLineage(t *testing.T) {
	parents := map[string][]string{"h": {"m"}, "m": {"a", "s"}, "a": {"base"}, "s": {"r"}, "base": {"r"}, "r": {"old"}}
	ok := lineageOf(parents, map[string]bool{"base": true, "r": true}, "h")
	for c, want := range map[string]origin{"h": "h", "m": "m", "s": "s", "a": "a", "base": before, "r": before, "older than was listed": before} {
		if got := ok.of(c); got != want {
			t.Errorf("%s: %s, want %s", c, got, want)
		}
	}
	far := lineageOf(map[string][]string{"h": {"x"}}, map[string]bool{"base": true}, "h")
	cut := lineageOf(map[string][]string{"h": {"base", "x"}}, map[string]bool{"base": true}, "h")
	for what, c := range map[string]struct {
		l            *lineage
		commit, want string
	}{
		"never met": {far, "h", "unknown"}, "never met, the base": {far, "base", "before"}, "never met, another": {far, "x", "unknown"},
		"met": {cut, "h", "h"}, "past the list": {cut, "x", "unknown"},
	} {
		if got := c.l.of(c.commit); string(got) != c.want {
			t.Errorf("%s: %s, want %s", what, got, c.want)
		}
	}
}

// Test 3: a history that is longer than what is listed.
func TestReasonsLongHistory(t *testing.T) {
	dir := newRepo(t)
	var in strings.Builder
	for i := range 1105 {
		fmt.Fprintf(&in, "commit refs/heads/main\ncommitter Fixture <fixture@example.com> %d +0000\ndata %d\nc%d\n", 1000+i, len(fmt.Sprint(i))+1, i)
		text := fmt.Sprintf("first\n%d\n", i/1100)
		fmt.Fprintf(&in, "M 100644 inline a.rs\ndata %d\n%s\n", len(text), text)
	}
	p := filepath.Join(filepath.Dir(dir), "import")
	must(t, os.WriteFile(p, []byte(in.String()), 0o644))
	if out, err := tryGit(dir, "-c", "alias.load=!git fast-import --quiet < '"+p+"'", "load"); err != nil {
		t.Fatal(out)
	}
	git(t, dir, "checkout", "-q", "main~20")
	e := inbox(t, dir)
	e.scanFrom("")
	git(t, dir, "checkout", "-q", "main")
	s := e.scanFrom("")
	e.wantReasons("a near base: the oldest line is known to be older", "c1100 b1", s, "a.rs", add(1, 2))
	// the base more than 1,000 commits back
	git(t, dir, "checkout", "-q", "main~1050")
	must(t, e.SetBase(t.Context(), e.scanFrom("").Head))
	git(t, dir, "checkout", "-q", "main")
	s = e.scanFrom("")
	e.wantReasons("a far base", "?1", s, "a.rs", add(2, 2))
}

// Test 3: HEAD far behind the base, where a branch from an old place was merged
// lately. The parent of that branch is not where the two histories meet.
func TestReasonsFarBehind(t *testing.T) {
	dir := newRepo(t)
	var in strings.Builder
	n, text := 0, ""
	c := func(ref, title, from, file, text string) {
		n++
		fmt.Fprintf(&in, "commit refs/heads/%s\nmark :%d\ncommitter F <f@example.com> %d +0000\ndata %d\n%s\n%sM 100644 inline %s\ndata %d\n%s\n",
			ref, n, 1_700_000_000+n*60, len(title), title, from, file, len(text), text)
	}
	for i := 1; i <= 6; i++ {
		text += fmt.Sprintln(i)
		c("main", fmt.Sprint("old", i), "", "a.rs", text)
	}
	for i := range 1005 {
		c("main", "m", "", "a.rs", fmt.Sprintln("n", i))
	}
	c("side", "side", "from :2\n", "b.rs", "b\n")
	c("main", "merge", fmt.Sprintf("from :%d\nmerge :%d\n", n-1, n), "b.rs", "b\n")
	fmt.Fprint(&in, "reset refs/heads/behind\nfrom :6\n\n")
	p := filepath.Join(filepath.Dir(dir), "stream")
	must(t, os.WriteFile(p, []byte(in.String()), 0o644))
	if out, err := tryGit(dir, "-c", "alias.load=!git fast-import --quiet < '"+p+"'", "load"); err != nil {
		t.Fatal(out)
	}
	git(t, dir, "reset", "-q", "--hard")
	e := inbox(t, dir)
	e.scanFrom("")
	git(t, dir, "checkout", "-q", "behind")
	e.wantReasons("all of it is before the base", "?6", e.scanFrom(""), "a.rs", add(1, 6))
}

// Test 3: commits read by themselves.
func TestReasonsCommits(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n2\n3\n4\n5\n")
	root := commit(t, dir, "root")
	put(t, dir, "a.rs", "1\ntwo\n3\n4\n5\n")
	two := commit(t, dir, "two")
	git(t, dir, "checkout", "-q", "-b", "side")
	put(t, dir, "side.rs", "s\n")
	commit(t, dir, "side")
	git(t, dir, "checkout", "-q", "main")
	put(t, dir, "a.rs", "1\ntwo\n3\nfour\n")
	four := commit(t, dir, "four")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "side")
	merge := git(t, dir, "rev-parse", "HEAD")
	put(t, dir, "a.rs", "not committed\n")
	e := inbox(t, dir)
	e.wantReasons("the root", "root", e.commits(root, root), "a.rs", add(1, 6))
	e.wantReasons("one", "four | four", e.commits(four, four), "a.rs", [4]int{4, 4, 4, 4}, remove(5, 5))
	// The screen sends changed lines only. Line 2 is not one, and is not looked
	// up: against its only parent, all that is new is the commit's own.
	e.wantReasons("one, a line that did not change", "four", e.commits(four, four), "a.rs", add(2, 2))
	e.wantReasons("two of them", "two | four | removed", e.commits(two, four), "a.rs", add(2, 2), add(4, 4), remove(5, 5))
	// the merge alone: the commit that wrote the line is shown, but was not chosen
	e.wantReasons("a merge", "?1", e.commits(merge, merge), "side.rs", add(1, 1))
	put(t, dir, "a.rs", "1\ntwo\n3\nfour\n")
	git(t, dir, "rm", "-q", "side.rs")
	git(t, dir, "commit", "-q", "--amend", "-m", "merge that drops a file")
	merge = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "mv", "a.rs", "b.rs")
	moved := commit(t, dir, "moved")
	e.wantReasons("a name of the history, and a commit that is in it but not chosen", "two | ?1", e.commits(two, moved), "b.rs", add(2, 2), add(4, 4))
	rows, err := e.Recent(t.Context(), false)
	must(t, err)
	s, err := e.CommitChanges(t.Context(), hashes(rows)[:len(rows)-1])
	must(t, err)
	e.wantReasons("all of them", "two | four", s, "b.rs", add(2, 2), add(4, 4))
	if s := e.commits(merge, merge); len(s.Files) != 0 {
		t.Errorf("%+v", s)
	}
}

// Test 3: where the history was cut nobody is named, and what is not on this
// machine is not fetched.
func TestReasonsCutHistories(t *testing.T) {
	src := newRepo(t)
	for i := range 5 {
		put(t, src, "a.rs", strings.Join(strings.Split("01234"[:i+1], ""), "\n")+"\n")
		commit(t, src, fmt.Sprint("c", i))
	}
	dir := filepath.Join(filepath.Dir(src), "clone")
	git(t, src, "clone", "-q", "--depth=3", "file://"+src, dir) // c2 looks as if it had written 0, 1 and 2
	if out := git(t, dir, "log", "-1", "--format=%s", "--", "a.rs"); out != "c4" {
		t.Fatal(out)
	}
	e := inbox(t, dir)
	head := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", "--orphan", "empty")
	git(t, dir, "rm", "-q", "-r", "--cached", ".")
	must(t, os.Remove(filepath.Join(dir, "a.rs")))
	if s := e.scanFrom(""); s.Base != "" {
		t.Fatalf("%+v", s)
	}
	git(t, dir, "checkout", "-q", head)
	s := e.scanFrom("")
	e.wantReasons("everything is new", "c3+c4 ?3", s, "a.rs", add(1, 5))
	must(t, e.SetBase(t.Context(), head))
	git(t, dir, "checkout", "-q", "HEAD~2")
	must(t, e.SetBase(t.Context(), e.scanFrom("").Head))
	git(t, dir, "checkout", "-q", head)
	e.wantReasons("the base is where it was cut", "c3+c4 b3", e.scanFrom(""), "a.rs", add(1, 5))

	// a side branch that was cut: with this setting blame does not say so
	side := newRepo(t)
	put(t, side, "m.rs", "m\n")
	commit(t, side, "root")
	git(t, side, "checkout", "-q", "-b", "side")
	for _, c := range []string{"wrote it", "another", "the tip"} {
		put(t, side, map[bool]string{true: "a.rs", false: "z.rs"}[c == "wrote it"], c+"\n")
		commit(t, side, c)
	}
	git(t, side, "checkout", "-q", "main")
	for _, c := range []string{"m1", "m2"} {
		put(t, side, "m.rs", c+"\n")
		commit(t, side, c)
	}
	git(t, side, "merge", "-q", "--no-ff", "-m", "merge", "side")
	dir = filepath.Join(filepath.Dir(side), "cut")
	git(t, side, "clone", "-q", "--depth=3", "file://"+side, dir)
	git(t, dir, "config", "blame.showRoot", "true")
	e = inbox(t, dir)
	_, err := e.Recent(t.Context(), false)
	must(t, err)
	must(t, e.SetBase(t.Context(), git(t, dir, "rev-parse", "HEAD^1")))
	e.wantReasons("blame.showRoot", "?1", e.scanFrom(""), "a.rs", add(1, 1))
	if out := git(t, dir, "blame", "--porcelain", "HEAD", "--", "a.rs"); !strings.Contains(out, "summary another") || strings.Contains(out, "boundary") {
		t.Errorf("control: %s", out)
	}

	git(t, src, "config", "uploadpack.allowFilter", "true")
	part := filepath.Join(filepath.Dir(src), "part")
	git(t, src, "clone", "-q", "--filter=blob:none", "file://"+src, part)
	base := git(t, part, "rev-parse", "HEAD~2")
	mark := part + "-mark"
	git(t, part, "config", "remote.origin.url", "ext::touch "+mark)
	git(t, part, "config", "protocol.ext.allow", "always")
	e = inbox(t, part)
	_, err = e.Recent(t.Context(), false)
	must(t, err)
	must(t, e.SetBase(t.Context(), base))
	s = e.scanFrom("")
	r, err := e.Reasons(t.Context(), s.ID, "a.rs", e.repoToken("a.rs"), "", []Hunk{{0, 0, 4, 5}, {1, 1, 0, 0}})
	if err != nil || tells(r) != "?2 | removed" {
		t.Errorf("a partial clone: %q %s %v", tells(r), r.Reason, err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the remote's command ran")
	}
	tryGit(part, "blame", "--porcelain", "HEAD", "--", "a.rs")
	if _, err := os.Stat(mark); err != nil {
		t.Error("control: plain git blame did not run the remote's command")
	}
}

// A repository can list commits that blame is to look past; the line would then
// be laid to an older one.
func TestReasonsIgnoredCommits(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "one\n")
	commit(t, dir, "before")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "a.rs", "one!\n")
	after := commit(t, dir, "after")
	put(t, dir, ".git/skip", after+"\n")
	git(t, dir, "config", "blame.ignoreRevsFile", ".git/skip")
	e.wantReasons("ignored", "after", e.scanFrom(""), "a.rs", [4]int{1, 1, 1, 1})
	said, err := gitlist.Blame(t.Context(), e.store, dir, after, "a.rs")
	if err != nil || said.Commits[0].Subject != "before" {
		t.Errorf("control: %+v %v", said, err)
	}
}

// Test 1: nothing the repository names runs.
func TestReasonsTraps(t *testing.T) {
	dir, ran := traps(t)
	e := inbox(t, dir)
	first := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "config", "trailer.co.key", "Co-Authored-By")
	git(t, dir, "config", "trailer.co.cmd", "touch "+dir+"-trailer")
	e.scanFrom("")
	put(t, dir, "d_mod.txt", "changed again\n")
	attrs, err := os.ReadFile(filepath.Join(dir, ".git/info/attributes"))
	must(t, err)
	put(t, dir, ".git/info/attributes", "") // so that this commit gets through
	git(t, dir, "-c", "core.fsmonitor=false", "commit", "-q", "-m", "second\n\nwhy\n\nCo-Authored-By: A <a@example.com>", "d_mod.txt")
	put(t, dir, ".git/info/attributes", string(attrs))
	ran()
	s := e.scanFrom("")
	if s.Base != first {
		t.Fatalf("%+v", s)
	}
	r := e.wantReasons("work", "second", s, "d_mod.txt", [4]int{1, 1, 1, 1})
	if len(r.Commits) != 1 || !slices.Equal(r.Commits[0].Body, []string{"why"}) {
		t.Errorf("%+v", r.Commits)
	}
	head := git(t, dir, "rev-parse", "HEAD")
	e.wantReasons("a commit", "second", e.commits(head, head), "d_mod.txt", [4]int{1, 1, 1, 1})
	if got := ran(); len(got) != 0 {
		t.Errorf("the repository's programs ran: %v", got)
	}
	if _, err := os.Stat(dir + "-trailer"); err == nil {
		t.Error("the trailer command ran")
	}
	// controls, with every defence of this app
	for want, args := range map[string][]string{
		"textconv": {"log", "-n", "1", "-p", "--no-show-signature", "--encoding=UTF-8", "--format=%B", head, "--"},
		"gpg":      {"log", "-n", "1", "--no-show-signature", "--format=%G?", first, "--"},
	} {
		cmd := exec.Command("git", append(append([]string{}, gitlist.HardeningArgs...), args...)...)
		cmd.Dir, cmd.Env = dir, gitlist.Env(gitlist.Repo{GitDir: filepath.Join(dir, ".git"), WorkTree: dir})
		cmd.Run()
		if got := ran(); !contains(got, want) {
			t.Errorf("control: git %v ran %v, not %s", args, got, want)
		}
	}
}

// Test 4: messages.
func TestCleanMessage(t *testing.T) {
	long := strings.Repeat("가", 300)
	many := "t\n" + strings.Repeat("\nline", 50)
	for _, c := range []struct {
		what, raw, title string
		body             []string
		more             int
	}{
		{"a title", "Fix it\n", "Fix it", nil, 0},
		{"empty", "\n", "", nil, 0},
		{"no blank line after the title", "Fix it\n- one\n- two\n", "Fix it", []string{"- one", "- two"}, 0},
		{"paragraphs", "\n\nFix it\n\none\n\n\n\ntwo\n\n", "Fix it", []string{"one", "", "two"}, 0},
		{"trailers", "Fix it\n\nwhy\n\nCo-Authored-By: A <a@example.com>\nReviewed-by: B\nChange-Id: I123\n", "Fix it", []string{"why"}, 0},
		{"a folded trailer", "Fix it\n\nwhy\n\nSigned-off-by: A\n  Long Name\n", "Fix it", []string{"why"}, 0},
		{"only trailers", "Fix it\n\nSigned-off-by: A\n", "Fix it", nil, 0},
		{"a reason in the shape of a trailer", "Fix it\n\nWhy: the server hangs\n", "Fix it", []string{"Why: the server hangs"}, 0},
		{"a reason among trailers", "Fix it\n\nWhy: the server hangs\nCo-Authored-By: A <a@example.com>\n", "Fix it", []string{"Why: the server hangs"}, 0},
		{"trailers in the middle", "Fix it\n\nFixes: #1\n\nwhy", "Fix it", []string{"Fixes: #1", "", "why"}, 0},
		{"trailers right after the title", "Fix it\nSigned-off-by: A\n", "Fix it", []string{"Signed-off-by: A"}, 0},
		{"addresses", "By a@example.com now\n\nask b@example.com\nor <c@host>\nor d＠example.com\nor e@exa\u200bmple.com\n@types/node stays\n", "By [이메일] now", []string{"@types/node stays"}, 0},
		{"no addresses", "Bump svelte@5.2.1\n\nsvelte@5.2.1 forgets\nactions/checkout@v4.1.1\n- `@pytest.fixture` once\n(@pytest.fixture) too\n@app.get\n", "Bump svelte@5.2.1",
			[]string{"svelte@5.2.1 forgets", "actions/checkout@v4.1.1", "- `@pytest.fixture` once", "(@pytest.fixture) too", "@app.get"}, 0},
		{"no address in the title", "`@app.get` 대신 라우터를 쓴다", "`@app.get` 대신 라우터를 쓴다", nil, 0},
		{"addresses in other places", "t\n\n(kim@example.com)\na@example.com으로\n`kim@a-b.example.co.kr`\nkim.lee+x@example.org,\nmailto:a@example.com\n한@보기.한국\nstays", "t", []string{"stays"}, 0},
		{"a reason after Fixes", "t\n\nFixes: 타이머가 두 번 울리면 문이 다시 열리던 문제", "t", []string{"Fixes: 타이머가 두 번 울리면 문이 다시 열리던 문제"}, 0},
		{"a reason after Caused-by", "t\n\nCaused-by: the timer fires twice", "t", []string{"Caused-by: the timer fires twice"}, 0},
		{"a reason after Resolves", "t\n\nResolves: hang on startup, because the lock was held", "t", []string{"Resolves: hang on startup, because the lock was held"}, 0},
		{"numbers, commits and links", "t\n\nFixes: #12\nCloses: #12, #13\nRefs: a/b#4 1234567890ab,AB-12\nIssue: 12 13\nSee-also: https://example.com/a https://example.com/b\nAssisted-by: B C", "t", nil, 0},
		{"a reason that begins like a number", "t\n\nFixes: UTF-8 이름의 파일에서 멈추던 문제", "t", []string{"Fixes: UTF-8 이름의 파일에서 멈추던 문제"}, 0},
		{"a reason of words with numbers", "t\n\nReason: IPv6 HTTP2", "t", []string{"Reason: IPv6 HTTP2"}, 0},
		{"a reason after a number", "t\n\nCloses: #12 the door opens", "t", []string{"Closes: #12 the door opens"}, 0},
		{"a reason that begins like a commit", "t\n\nFixes: abcdef0 문이 열리던 문제", "t", []string{"Fixes: abcdef0 문이 열리던 문제"}, 0},
		{"hidden", "a\u202eb\x00c\u200b\n\n\u2066d\x1b[31m\n", "abc", []string{"d[31m"}, 0},
		{"CRLF", "t\r\n\r\none\r\ntwo\r\n", "t", []string{"one", "two"}, 0},
		{"not UTF-8", "t\xff\n", "t\ufffd", nil, 0},
		{"long lines", long + "\n\n" + long, strings.Repeat("가", 199) + "…", []string{strings.Repeat("가", 199) + "…"}, 0},
		{"many lines", many, "t", slices.Repeat([]string{"line"}, 40), 10},
	} {
		got := cleanMessage(c.raw)
		if got.Title != c.title || !slices.Equal(got.Body, c.body) || got.More != c.more || got.Body == nil {
			t.Errorf("%s: %+v", c.what, got)
		}
	}
	// a message is untrusted: a long line must not take long
	t0 := time.Now()
	cleanMessage("t\n\n" + strings.Repeat("a-", 32<<10) + "\n\n" + strings.Repeat("@", 60<<10))
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestReasonsMessages(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "0\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")
	file := filepath.Join(filepath.Dir(dir), "message")
	write := func(line, message string, args ...string) {
		t.Helper()
		put(t, dir, "a.rs", line+"\n")
		git(t, dir, "add", "-A")
		must(t, os.WriteFile(file, []byte(message), 0o644))
		git(t, dir, append(args, "commit", "-q", "--allow-empty-message", "--cleanup=verbatim", "-F", file)...)
	}
	ask := func() CommitText {
		t.Helper()
		s := e.scanFrom("")
		r := e.reasons4(s, "a.rs", "", [4]int{1, 1, 1, 1})
		if len(r.Commits) != 1 {
			t.Fatalf("%+v", r)
		}
		return r.Commits[0]
	}
	write("1", "Big one by a@example.com\n\n"+strings.Repeat("all of it\n", 1<<20))
	if c := ask(); !c.TitleOnly || c.Title != "Big one by [이메일]" || len(c.Body) != 0 || c.Body == nil {
		t.Errorf("10 MB: %+v", c)
	}
	head := git(t, dir, "rev-parse", "HEAD")
	r := e.reasons4(e.commits(head, head), "a.rs", "", [4]int{1, 1, 1, 1})
	if len(r.Commits) != 1 || !r.Commits[0].TitleOnly || r.Commits[0].Title != "Big one by [이메일]" {
		t.Errorf("10 MB, a commit: %+v", r)
	}
	git(t, dir, "config", "i18n.logOutputEncoding", "EUC-KR")
	write("2", "고침\n\n답이 없는 서버를 기다리지 않는다\n")
	if c := ask(); c.Title != "고침" || !slices.Equal(c.Body, []string{"답이 없는 서버를 기다리지 않는다"}) || c.TitleOnly {
		t.Errorf("EUC-KR: %+v", c)
	}
	if out := git(t, dir, "log", "-1", "--format=%s"); out == "고침" {
		t.Error("control: plain git gives UTF-8 here")
	}
	write("3", "")
	if c := ask(); c.Title != "" || len(c.Body) != 0 || c.Hash == "" {
		t.Errorf("empty: %+v", c)
	}
}

// Test 6: what is refused, and answers that come too late.
func TestReasonsDoor(t *testing.T) {
	ctx := t.Context()
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n2\n3\n")
	put(t, dir, "same.rs", "1\n")
	commit(t, dir, "one")
	put(t, dir, "long.rs", strings.Repeat("x\n", 3000))
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "a.rs", "1\nb\n3\n4\n")
	head := commit(t, dir, "two")
	s := e.scanFrom("")
	token := e.text(s, "a.rs").Token
	good := []Hunk{{2, 2, 2, 2}, {0, 0, 4, 4}}
	if r, err := e.Reasons(ctx, s.ID, "a.rs", token, "", good); err != nil || tells(r) != "two | two" {
		t.Fatalf("control: %+v %v", r, err)
	}
	many := make([]Hunk, 300_000)
	for i := range many {
		many[i] = Hunk{NewFrom: i + 1, NewTo: i + 1}
	}
	for n, want := range map[int]error{2000: nil, 2001: ErrBadHunks} {
		if _, err := e.Reasons(ctx, s.ID, "long.rs", e.repoToken("long.rs"), "", many[:n]); !errors.Is(err, want) {
			t.Errorf("%d hunks: %v", n, err)
		}
	}
	for what, hs := range map[string][]Hunk{
		"backwards": {{0, 0, 3, 2}}, "overlapping": {{0, 0, 1, 2}, {0, 0, 2, 3}}, "overlapping, another order": {{0, 0, 3, 3}, {0, 0, 1, 3}},
		"old sides overlapping": {{1, 2, 0, 0}, {2, 2, 1, 1}}, "past the end": {{0, 0, 4, 6}}, "old past the end": {{2, 5, 0, 0}}, "far past the end": {{0, 0, 1, 1 << 60}},
		"negative": {{0, 0, -1, 2}}, "from nowhere": {{0, 0, 0, 2}}, "to nowhere": {{0, 0, 2, 0}}, "nothing": {{}}, "300,000": many,
	} {
		if r, err := e.Reasons(ctx, s.ID, "a.rs", token, "", hs); !errors.Is(err, ErrBadHunks) || len(r.Commits) != 0 {
			t.Errorf("%s: %+v %v", what, r, err)
		}
	}
	if r, err := e.Reasons(ctx, s.ID, "a.rs", token, strings.Repeat("a", 201), good); err == nil {
		t.Errorf("a long name: %+v", r)
	}
	for _, p := range []string{"same.rs", "none.rs", "../x", "", ".git/config"} {
		if r, err := e.Reasons(ctx, s.ID, p, token, "", good); !errors.Is(err, ErrNotInSet) || r.State != Old {
			t.Errorf("%q: %+v %v", p, r, err)
		}
	}
	old := func(what string, id int, token string) {
		t.Helper()
		r, err := e.Reasons(ctx, id, "a.rs", token, "", good)
		if err != nil || r.State != Old || asJSON(t, r) != `{"state":"old","reason":"","hunks":[],"commits":[],"tests":[],"moreTests":0}` {
			t.Errorf("%s: %s %v", what, asJSON(t, r), err)
		}
	}
	old("another text", s.ID, "x")
	now := e.scanFrom("")
	old("the list before", s.ID, token)
	put(t, dir, "a.rs", "1\nb\n3\n4\n5\n")
	old("written since", now.ID, token)
	put(t, dir, "a.rs", "1\nb\n3\n4\n")
	c := e.commits(head, head)
	old("the folder's token for a commit", c.ID, token)
	old("the folder's list, reading a commit", now.ID, token)

	// another row ends the question before it; trust taken back gives nothing
	s = e.scanFrom("")
	word := "blame"
	started := slowGit(t, word)
	ask := func() chan Reasons {
		must(t, os.RemoveAll(started))
		got := make(chan Reasons, 1)
		go func() { r, _ := e.Reasons(ctx, s.ID, "a.rs", token, "", good); got <- r }()
		waitFor(t, word, func() bool { _, err := os.Stat(started); return err == nil })
		return got
	}
	first := ask()
	if r, err := e.Reasons(ctx, s.ID, "a.rs", token, "", []Hunk{{0, 0, 4, 4}}); err != nil || tells(r) != "two" {
		t.Errorf("the second question: %+v %v", r, err)
	}
	if r := <-first; r.State != Failed || len(r.Commits) != 0 {
		t.Errorf("the first question: %+v", r)
	}
	for _, word = range []string{"blame", "--format=%B"} { // the second is the last git there is
		started = slowGit(t, word)
		must(t, e.store.Set(dir, true))
		s = e.scanFrom("")
		got := ask()
		must(t, e.store.Set(dir, false))
		if r := <-got; r.State != Failed || r.Reason == "" || len(r.Commits)+len(r.Hunks)+len(r.Tests) != 0 {
			t.Errorf("trust taken back during %s: %+v", word, r)
		}
	}
	n := gitlist.HistoryStarts()
	if r, err := e.Reasons(ctx, s.ID, "a.rs", token, "", good); err != nil || r.State != Failed || len(r.Commits) != 0 {
		t.Errorf("without trust: %+v %v", r, err)
	}
	if gitlist.HistoryStarts() != n {
		t.Error("git was started without trust")
	}
	e.Drop()
	must(t, e.store.Set(dir, true))
	old("dropped", s.ID, token)
	if e.facts != nil {
		t.Error("something is still remembered")
	}
}

// Test 5: the names of tests.
func TestTestsIn(t *testing.T) {
	for _, c := range []struct{ lang, text, want string }{
		{"rust", "#[test]\nfn a() {\n    x();\n}\n#[tokio::test(flavor = \"x\")]\nasync fn b() {}\nfn helper() {}\n#[cfg(test)]\nmod tests {\n    #[test]\n    #[ignore = \"slow; {\"]\n    // why\n    pub fn c() {\n        y();\n    }\n    #[test_case(1; \"one\")]\n    fn d(n: u8) {}\n}\n// #[test]\nfn e() {}\n#[test] fn f() {}\n",
			"a:2 b:6 c:13 d:17 f:21"},
		{"python", "def test_a():\n    pass\n\nclass TestB:\n    async def test_b(self):\n        pass\n\ndef testing():\n    pass\ndef helper(): pass\n", "test_a:1 test_b:5"},
		{"go", "func TestA(t *testing.T) {\n}\nfunc (s *Suite) TestB() {\n}\nfunc TestMain(m *testing.M) {\n}\nfunc helper() {}\n// func TestC\n", "TestA:1 TestB:3"},
		{"js", "test('a (1)', () => {\n});\ndescribe(\"no\", () => {\n  it.only(\"it's b\", () => {});\n  it.each([1, 2])(\"c %d\", (n) => {});\n  test(\n    `d\\``,\n    () => {},\n  );\n});\ntest.describe('no', () => {});\nlatest('no');\nx.test(\"no\");\ntest(name, f);\n",
			"a (1):1 it's b:4 c %d:5 d`:6"},
	} {
		var got []string
		for _, x := range testsIn(c.lang, strings.ReplaceAll(c.text, "\n", "\r\n")) {
			got = append(got, fmt.Sprintf("%s:%d", x.name, x.line))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.lang, s, c.want)
		}
	}
	// names in any letters, more shapes of each, attributes of several lines
	for _, c := range []struct{ lang, text, want string }{
		{"rust", "#[test]\nfn 물을_붓는다() {}\n#[test]\nfn opens_오븐() {}\n", "물을_붓는다:2 opens_오븐:4"},
		{"rust", "#[rstest]\n#[case(\n    Oven { on: true },\n    ']',\n)]\nfn heats() {}\n#[test]\n#[should_panic(\n    expected = \"a; ]b\"\n)]\nfn panics() {}\n#[rstest]\n#[case(\"fn main() {}\", 1)]\nfn counts() {}\nfn helper() {}\n", "heats:6 panics:11 counts:14"},
		{"rust", "#[rstest]\n#[case('[', '\"')]\n#[case(']', '한')]\n#[case('\\'', '[')]\n#[case::<'a>('\\\\', \"'[\")]\nfn opens<'a>() {}\n", "opens:6"},
		{"python", "def test_굽는다():\n    pass\ndef test_식힌다():\n    pass\n", "test_굽는다:1 test_식힌다:3"},
		{"go", "func Test물을_붓는다(t *testing.T) {\n}\nfunc TestPour_물(t *testing.T) {\n}\n", "Test물을_붓는다:1 TestPour_물:3"},
		{"js", "it.each(Object.entries(cases))(\"entries\", f);\nit.each<[string, number]>([[\"a\", 1]])(\"typed\", f);\nit.each`\n  a | b\n  ${f(1)} | ${2}\n`(\"tagged $a\", f);\nit.each([[new Date(0)]])(\"date\", f);\nit.each([\n  [\"a (\", 1],\n])(\"table\", f);\nit.skipIf(on())(\"skip\", f);\n",
			"entries:1 typed:2 tagged $a:3 date:7 table:8 skip:11"},
	} {
		var got []string
		for _, x := range testsIn(c.lang, c.text) {
			got = append(got, fmt.Sprintf("%s:%d", x.name, x.line))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.lang, s, c.want)
		}
	}
	// The text of a test goes on over a string or a comment at the left edge, and
	// begins with what is above the name. It has nothing of the tests around it.
	for _, c := range []struct{ lang, what, text string }{
		{"python", "a string", "def test_a():\n    body = \"\"\"\\\nheat=1\n\"\"\"\n    inside(body)\n\ndef outside(): pass\n"},
		{"python", "a comment", "def test_a():\n    x = 1\n# why\n    inside(x)\n\ndef outside(): pass\n"},
		{"python", "decorators", "outside()\n\n@slow\n@parametrize(\"kind\", [\n    inside,\n])\ndef test_a(kind):\n    pass\n\n@outside\ndef helper(): pass\n"},
		{"rust", "a raw string", "#[test]\nfn a() {\n    let body = r#\"\n{\n  \"heat\": 1\n}\n\"#;\n    inside(body);\n}\nfn outside() {}\n"},
		{"rust", "attributes", "fn outside() {}\n#[rstest]\n#[case(inside::new())]\nfn a() {}\nfn outside() {}\n"},
		{"go", "a string", "func TestA(t *testing.T) {\n\tbody := `\n}\n`\n\tinside(body)\n}\nfunc outside() {}\n"},
		{"js", "a string", "test(\"a\", () => {\n  const body = `\n}\n`;\n  inside(body);\n});\noutside();\n"},
		{"js", "a head of several lines", "test(\"a\", async ({\n  page,\n}) => {\n  inside(page);\n});\noutside();\n"},
	} {
		x := testsIn(c.lang, c.text)
		if len(x) != 1 || !hasWord(x[0].text, "inside") || hasWord(x[0].text, "outside") {
			t.Errorf("%s, %s: %+v", c.lang, c.what, x)
		}
	}
	two := testsIn("rust", "#[test]\nfn a() {\n    // r\"\n}\n#[test]\n#[case(second)]\nfn b() {}\n") // the first seems to have no end
	if len(two) != 2 || hasWord(two[0].text, "second") || !hasWord(two[1].text, "second") {
		t.Errorf("%+v", two)
	}
	// also untrusted: what never closes must not take long
	t0 := time.Now()
	testsIn("js", strings.Repeat("it.each(((((", 20000))
	testsIn("js", strings.Repeat("it.each([\"(\n", 50000))
	testsIn("rust", "#[test]\n"+strings.Repeat("#[a(\n", 50000))
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	// a test ends where it ends: what follows it does not speak for it
	for lang, text := range map[string]string{
		"rust":   "#[test]\nfn a(\n    x: u8,\n) {\n    inside();\n}\nfn outside() {}\n",
		"python": "def test_a(\n    x,\n):\n    inside()\n\ndef outside(): pass\n",
		"go":     "func TestA(t *testing.T) {\n\tinside()\n}\nfunc outside() {}\n",
		"js":     "test(\n  \"a\",\n  () => {\n    inside();\n  },\n);\noutside();\n",
	} {
		x := testsIn(lang, text)
		if len(x) != 1 || !hasWord(x[0].text, "inside") || hasWord(x[0].text, "outside") {
			t.Errorf("%s: %+v", lang, x)
		}
	}
	for _, c := range []struct {
		text, word string
		want       bool
	}{{"parse_row()", "parse_row", true}, {"parse_rows(parse_row)", "parse_row", true}, {"parse_rows", "parse_row", false}, {"reparse", "parse", false}, {"가나 나", "나", true}, {"가나", "나", false}} {
		if hasWord(c.text, c.word) != c.want {
			t.Errorf("%q in %q: not %v", c.word, c.text, c.want)
		}
	}
}

func TestPairs(t *testing.T) {
	for _, c := range []struct {
		p, test string
		want    bool
	}{
		{"a/foo.go", "a/foo_test.go", true}, {"a/foo.go", "b/foo_test.go", false}, {"a/foo.go", "a/foobar_test.go", false},
		{"a/foo.ts", "a/foo.test.ts", true}, {"a/foo.ts", "tests/foo.spec.ts", true}, {"a/foo.ts", "b/foo.test.ts", false}, {"a/foo.tsx", "a/foo.test.tsx", true},
		{"a/foo.svelte.ts", "a/foo.svelte.test.ts", true}, {"a/foo.svelte.ts", "a/foo.test.ts", false}, {"a/foo.md", "a/foo.test.ts", false}, {"a/foo.test.ts", "a/foo.test.ts", false},
		{"a/foo.py", "a/test_foo.py", true}, {"a/foo.py", "tests/test_foo.py", true}, {"a/foo.py", "tests/test_foo_bar.py", false},
	} {
		if isPair(c.p, c.test) != c.want {
			t.Errorf("%s and %s: not %v", c.p, c.test, c.want)
		}
	}
}

// The rule is the same as the screen's, which reads this table too.
func TestTestPaths(t *testing.T) {
	b, err := os.ReadFile("testdata/testpaths.json")
	must(t, err)
	var table []struct {
		Path string
		Test bool
	}
	must(t, json.Unmarshal(b, &table))
	if len(table) < 20 {
		t.Fatal(len(table))
	}
	for _, c := range table {
		if isTestPath(c.Path) != c.Test {
			t.Errorf("%s: not %v", c.Path, c.Test)
		}
	}
}

func TestReasonsTests(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "src/lib.rs", "fn brew() {}\n\n#[test]\nfn was_there() {\n    brew();\n}\n")
	put(t, dir, "pot.go", "package pot\n")
	put(t, dir, "pot_test.go", "package pot\n\nfunc TestOld(t *testing.T) {\n}\n")
	put(t, dir, "pour.py", "def pour(): pass\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "src/lib.rs", "fn brew() { 1 }\nfn brewer() { 1 }\n\n#[test]\nfn was_there() {\n    brew();\n    brewer();\n}\n\n#[test]\nfn brews() {\n    brew();\n}\n\n#[test]\nfn other() {\n    brewing();\n}\n")
	put(t, dir, "src/same.rs", "fn heat() { 1 }\n\nmod tests {\n    #[test]\n    fn heat() {\n        super::heat();\n    }\n}\n")
	put(t, dir, "pot.go", "package pot\n\nvar x int\n")
	put(t, dir, "pot_test.go", "package pot\n\nfunc TestOld(t *testing.T) {\n}\n\nfunc TestNew(t *testing.T) {\n}\n")
	put(t, dir, "pour.py", "def pour(): return 1\n")
	put(t, dir, "tests/test_pour.py", "def test_hot():\n    pour()\n")
	put(t, dir, "src/extra.py", "def test_hot():\n    pour()\n")
	var many strings.Builder
	for i := range 13 {
		fmt.Fprintf(&many, "it(\"steep %d\", () => {\n  steep();\n});\n", i)
	}
	put(t, dir, "steep.ts", "export const steep = 1;\n")
	put(t, dir, "steep.test.ts", many.String())
	check := func(where string, s Set) {
		t.Helper()
		for _, c := range []struct {
			path, name string
			line       int
			want       string
			more       int
		}{
			{"src/lib.rs", "brew", 1, "src/lib.rs:11:brews", 0},
			{"src/lib.rs", "brewer", 2, "", 0}, // only in a test that was there
			{"src/lib.rs", "brews", 11, "", 0}, // itself
			{"src/lib.rs", "_", 1, "", 0},
			{"src/same.rs", "heat", 1, "src/same.rs:5:heat", 0}, // another of its name
			{"src/same.rs", "heat", 5, "", 0},
			{"pot.go", "", 3, "pot_test.go:6:TestNew", 0},
			{"pour.py", "pour", 1, "tests/test_pour.py:1:test_hot", 0},
			{"pour.py", "", 1, "tests/test_pour.py:1:test_hot", 0},
			{"steep.ts", "", 1, "steep.test.ts:1:steep 0", 3},
		} {
			r := e.reasons4(s, c.path, c.name, add(c.line, c.line))
			var got []string
			for _, x := range r.Tests {
				got = append(got, fmt.Sprintf("%s:%d:%s", x.Path, x.Line, x.Name))
			}
			if c.more > 0 && len(got) == 10 {
				got = got[:1]
			}
			if s := strings.Join(got, " "); s != c.want || r.MoreTests != c.more || r.State != OK {
				t.Errorf("%s, %s %s: %q and %d more (%s)", where, c.path, c.name, s, r.MoreTests, r.Reason)
			}
		}
	}
	check("work", e.scanFrom(""))
	head := commit(t, dir, "all")
	s := e.commits(head, head)
	put(t, dir, "steep.test.ts", "") // a commit is read from the commit
	check("a commit", s)
}

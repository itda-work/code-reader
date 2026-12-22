package author

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
)

func put(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// git runs a fixture's git, apart from the user's own settings.
func gitAs(t *testing.T, dir, who string, when int, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	date := fmt.Sprintf("%d +0000", 1_700_000_000+when)
	mail := strings.ToLower(strings.Fields(who + " x")[0]) + "@example.com"
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME="+who, "GIT_AUTHOR_EMAIL="+mail, "GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_NAME="+who, "GIT_COMMITTER_EMAIL="+mail, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitAs(t, dir, "Fixture", 0, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func commit(t *testing.T, dir, who string, when int, msg string) {
	t.Helper()
	git(t, dir, "add", "-A")
	if out, err := gitAs(t, dir, who, when, "commit", "-q", "--allow-empty", "-m", msg); err != nil {
		t.Fatalf("commit: %v %s", err, out)
	}
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(dir, 0o755)
	git(t, dir, "init", "-q", "-b", "main")
	return dir
}

type env struct {
	*Reader
	t     *testing.T
	store *trust.Store
	repo  *repo.Repo
	moved atomic.Int64
}

func reader(t *testing.T, dir string, trusted bool) *env {
	t.Helper()
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, repo: r, store: trust.NewStore(filepath.Join(t.TempDir(), "data"))}
	if trusted {
		if err := e.store.Set(r.Path(), true); err != nil {
			t.Fatal(err)
		}
	}
	e.Reader = New(Options{Repo: r, Trust: e.store, Interval: 50 * time.Millisecond, OnChange: func() { e.moved.Add(1) }})
	t.Cleanup(func() { e.Close(); r.Close() })
	return e
}

// ask asks about line ranges of path as it is on disk now.
func (e *env) ask(path string, ranges ...[2]int) Answer {
	e.t.Helper()
	f, err := e.repo.Read(path)
	if err != nil {
		e.t.Fatal(err)
	}
	var ds []Decl
	for _, r := range ranges {
		ds = append(ds, Decl{Line: r[0], End: r[1]})
	}
	return e.Ask(context.Background(), path, f.Hash, ds)
}

// says gives the answer as "<line>:<name>" ("+" for not committed).
func says(a Answer) string {
	out := []string{string(a.State)}
	for _, i := range a.Items {
		n := i.Name
		if i.Uncommitted {
			n = "+"
		}
		out = append(out, fmt.Sprintf("%d:%s", i.Line, n))
	}
	return strings.Join(out, " ")
}

func (e *env) want(what, want string, a Answer) {
	e.t.Helper()
	if got := says(a); got != want {
		e.t.Errorf("%s: %q, want %q (%s)", what, got, want, a.Reason)
	}
}

func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Lstat(p)
		line := fmt.Sprintf("%s %v %d %v", p, fi.Mode(), fi.Size(), fi.ModTime())
		if fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			line += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		out = append(out, line)
		return nil
	})
	sort.Strings(out)
	s := sha256.Sum256([]byte(strings.Join(out, "\n")))
	return hex.EncodeToString(s[:])
}

const twoFns = "fn one() {\n    1\n}\n\nfn two() {\n    2\n}\n"

// twoAuthors: Ann wrote both functions, Bo then edited the second.
func twoAuthors(t *testing.T) string {
	dir := newRepo(t)
	put(t, dir, "a.rs", twoFns)
	commit(t, dir, "Ann", 0, "both functions")
	put(t, dir, "a.rs", strings.Replace(twoFns, "    2", "    22", 1))
	commit(t, dir, "Bo", 100, "edit two")
	return dir
}

var both = [][2]int{{1, 3}, {5, 7}}

// Test 5: the answers are right.
// Lines only taken out: a declaration they were inside is not committed, one
// they were next to is as it was.
func TestLinesTakenOut(t *testing.T) {
	const old = `// about one
fn one() {
    1
    11
}
// about two
fn two() {
    2
}

impl T {
    fn m() {
        3
        33
    }

    fn n() {
        3
        33
    }
}
`
	const twice = "class A:\n    x = 1\n    def get(self):\n        return 1\n    def get(self):\n        return 2\n        # end\n"
	for _, c := range []struct {
		name, old, out string // out is taken out of old, once
		ranges         [][2]int
		want           string
	}{
		{"nothing (control)", old, "", [][2]int{{2, 5}, {7, 9}, {11, 21}, {12, 15}, {17, 20}}, "2:Ann 7:Ann 11:Ann 12:Ann 17:Ann"},
		{"one in the middle", old, "    1\n", [][2]int{{2, 4}, {6, 8}, {10, 20}}, "2:+ 6:Ann 10:Ann"},
		{"the last before the brace", old, "    11\n", [][2]int{{2, 4}, {6, 8}}, "2:+ 6:Ann"},
		{"just above the first line", old, "// about one\n", [][2]int{{1, 4}, {6, 8}}, "1:Ann 6:Ann"},
		{"just below one, just above the other", old, "// about two\n", [][2]int{{2, 5}, {6, 8}}, "2:Ann 6:Ann"},
		{"the first of two neighbours", old, "fn one() {\n    1\n    11\n}\n", [][2]int{{3, 5}, {7, 17}}, "3:Ann 7:Ann"},
		{"the second of two neighbours", old, "fn two() {\n    2\n}\n", [][2]int{{2, 5}, {8, 18}}, "2:Ann 8:Ann"},
		{"inside a method", old, "        3\n", [][2]int{{2, 5}, {11, 20}, {12, 14}, {16, 19}}, "2:Ann 11:+ 12:+ 16:Ann"},
		{"a whole method", old, "    fn m() {\n        3\n        33\n    }\n\n", [][2]int{{7, 9}, {11, 16}, {12, 15}}, "7:Ann 11:+ 12:Ann"},
		{"the last method", old, "\n    fn n() {\n        3\n        33\n    }\n", [][2]int{{11, 16}, {12, 15}}, "11:+ 12:Ann"},
		// the two first lines read the same, so the text alone could also say
		// that the body went and the second first line with it
		{"the first of two that begin alike", twice, "    def get(self):\n        return 1\n", [][2]int{{1, 5}, {3, 5}}, "1:+ 3:Ann"},
		{"the body of one of them", twice, "        return 2\n", [][2]int{{1, 6}, {3, 4}, {5, 6}}, "1:+ 3:Ann 5:+"},
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			dir := newRepo(t)
			put(t, dir, "a.rs", c.old)
			commit(t, dir, "Ann", 0, "one")
			e := reader(t, dir, true)
			put(t, dir, "a.rs", strings.ReplaceAll(strings.Replace(c.old, c.out, "", 1), "\n", eol))
			e.want(fmt.Sprintf("%s %q", c.name, eol), "final "+c.want, e.ask("a.rs", c.ranges...))
		}
	}
	// past the limits of the comparison nothing is said, lines missing or not
	b := gitlist.Blamed{Commits: []gitlist.Commit{{Hash: strings.Repeat("a", 40), Author: "Ann"}}, Lines: make([]gitlist.Line, 9)}
	if got := decide(b, []int{0, 3, Unknown, 8}, []Decl{{Line: 1, End: 4}}, false); len(got) != 0 {
		t.Errorf("not compared: %+v", got)
	}
}

// Python declarations have no closing line: what went from their end is just
// after the last line left. Lines missing there are theirs when the first one
// is indented deeper than the declaration.
func TestPythonEndTakenOut(t *testing.T) {
	const old = `def one():
    a = 1

    return a


class A:
    def m(self):
        x = 1
        return x

    def n(self):
        return 2


print(one())


def last():
    y = 1
    return y
`
	const tabs = "def one():\n\ta = 1\n\treturn a\n\n\ndef two():\n\treturn 2\n"
	const mixed = "class A:\n\tdef m(self):\n\t\tx = 1\n        return x\n\n\tz = 1\n"
	all := [][2]int{{1, 4}, {7, 13}, {8, 10}, {12, 13}, {19, 21}}
	for _, c := range []struct {
		name, old, out string // out is taken out of old, once
		ranges         [][2]int
		want           string
		rust           string // the same text as a Rust file; "" when it is the same
	}{
		{"nothing (control)", old, "", all, "1:Ann 7:Ann 8:Ann 12:Ann 19:Ann", ""},
		{"a function's last line", old, "    return a\n", [][2]int{{1, 2}, {6, 12}, {18, 20}}, "1:+ 6:Ann 18:Ann", "1:Ann 6:Ann 18:Ann"},
		{"with the empty line before it", old, "\n    return a\n", [][2]int{{1, 2}, {5, 11}}, "1:+ 5:Ann", "1:Ann 5:Ann"},
		{"a method's last line, in the middle of the class", old, "        return x\n", [][2]int{{1, 4}, {7, 12}, {8, 9}, {11, 12}}, "1:Ann 7:+ 8:+ 11:Ann", "1:Ann 7:+ 8:Ann 11:Ann"},
		{"the last method's only line", old, "        return 2\n", [][2]int{{7, 12}, {8, 10}, {12, 12}}, "7:+ 8:Ann 12:+", "7:Ann 8:Ann 12:Ann"},
		{"the last method whole", old, "    def n(self):\n        return 2\n", [][2]int{{7, 10}, {8, 10}}, "7:+ 8:Ann", "7:Ann 8:Ann"},
		{"a statement after the class", old, "print(one())\n", [][2]int{{7, 13}, {12, 13}, {18, 20}}, "7:Ann 12:Ann 18:Ann", ""},
		{"the neighbour after it, whole", old, "class A:\n    def m(self):\n        x = 1\n        return x\n\n    def n(self):\n        return 2\n\n\n", [][2]int{{1, 4}, {10, 12}}, "1:Ann 10:Ann", ""},
		{"at the end of the file", old, "    return y\n", [][2]int{{1, 4}, {19, 20}}, "1:Ann 19:+", "1:Ann 19:Ann"},
		{"the last function whole", old, "\n\ndef last():\n    y = 1\n    return y\n", [][2]int{{7, 13}, {12, 13}}, "7:Ann 12:Ann", ""},
		{"tabs", tabs, "\treturn a\n", [][2]int{{1, 2}, {5, 6}}, "1:+ 5:Ann", "1:Ann 5:Ann"},
		{"tabs and spaces that cannot be compared", mixed, "        return x\n", [][2]int{{2, 3}}, "2:Ann", ""},
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			dir := newRepo(t)
			put(t, dir, "a.py", c.old)
			put(t, dir, "a.rs", c.old)
			commit(t, dir, "Ann", 0, "one")
			e := reader(t, dir, true)
			now := strings.ReplaceAll(strings.Replace(c.old, c.out, "", 1), "\n", eol)
			put(t, dir, "a.py", now)
			put(t, dir, "a.rs", now)
			e.want(fmt.Sprintf("%s %q", c.name, eol), "final "+c.want, e.ask("a.py", c.ranges...))
			if c.rust == "" {
				c.rust = c.want
			}
			e.want(fmt.Sprintf("%s %q, a Rust file", c.name, eol), "final "+c.rust, e.ask("a.rs", c.ranges...))
		}
	}
}

func TestAnswers(t *testing.T) {
	t.Run("a long name, a long subject", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", twoFns)
		commit(t, dir, strings.Repeat("n", 100), 0, strings.Repeat("s", 72))
		put(t, dir, "b.rs", twoFns)
		commit(t, dir, "Ann", 0, strings.Repeat("s", 73))
		e := reader(t, dir, true)
		if i := e.ask("a.rs", both...).Items[0]; i.Name != strings.Repeat("n", 23)+"…" || i.Subject != strings.Repeat("s", 72) {
			t.Errorf("%+v", i)
		}
		if i := e.ask("b.rs", both...).Items[0]; i.Subject != strings.Repeat("s", 71)+"…" {
			t.Errorf("%+v", i)
		}
	})
	t.Run("two authors, tooltip", func(t *testing.T) {
		e := reader(t, twoAuthors(t), true)
		a := e.ask("a.rs", both...)
		e.want("committed", "final 1:Ann 5:Bo", a)
		if i := a.Items[1]; len(i.Commit) != 8 || i.Subject != "edit two" || i.Date != time.Unix(1_700_000_100, 0).Format("2006-01-02") {
			t.Errorf("%+v", i)
		}
	})
	t.Run("lines not committed", func(t *testing.T) {
		dir := twoAuthors(t)
		e := reader(t, dir, true)
		now, _ := os.ReadFile(filepath.Join(dir, "a.rs"))
		text := string(now)
		put(t, dir, "a.rs", strings.Replace(text, "    1\n", "    1\n    more\n", 1))
		e.want("a line put in", "final 1:+ 6:Bo", e.ask("a.rs", [2]int{1, 4}, [2]int{6, 8}))
		put(t, dir, "a.rs", strings.Replace(text, "    1\n", "    one\n", 1))
		e.want("a line changed", "final 1:+ 5:Bo", e.ask("a.rs", both...))
		put(t, dir, "a.rs", strings.Replace(text, "    22\n", "", 1))
		e.want("a line taken out", "final 1:Ann 5:+", e.ask("a.rs", [2]int{1, 3}, [2]int{5, 6}))
		put(t, dir, "a.rs", strings.Replace(text, "fn two", "fn new() {\n    3\n}\n\nfn two", 1))
		e.want("a function put between", "final 1:Ann 5:+ 9:Bo", e.ask("a.rs", [2]int{1, 3}, [2]int{5, 7}, [2]int{9, 11}))
		put(t, dir, "a.rs", strings.ReplaceAll(text, "\n", "\r\n"))
		e.want("CRLF on disk only", "final 1:Ann 5:Bo", e.ask("a.rs", both...))
		put(t, dir, "a.rs", strings.TrimSuffix(text, "\n"))
		e.want("last line break taken off", "final 1:Ann 5:Bo", e.ask("a.rs", both...))
		put(t, dir, "new.rs", twoFns)
		e.want("a new file", "none", e.ask("new.rs", both...))
		put(t, dir, "a.rs", "")
		e.want("emptied", "final", e.ask("a.rs", both...))
	})
	t.Run("special files", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "crlf.rs", strings.ReplaceAll(twoFns, "\n", "\r\n"))
		put(t, dir, "empty.rs", "")
		put(t, dir, "nobreak.rs", strings.TrimSuffix(twoFns, "\n"))
		put(t, dir, "폴더/한글 파일.rs", twoFns)
		put(t, dir, ":(top)odd.rs", twoFns)
		put(t, dir, "-dash.rs", twoFns)
		put(t, dir, "bad.rs", "fn one() {\n    \"\xff\xfe\"\n}\n")
		os.Symlink("crlf.rs", filepath.Join(dir, "link.rs"))
		commit(t, dir, "Ann", 0, "files")
		e := reader(t, dir, true)
		for _, p := range []string{"crlf.rs", "nobreak.rs", "폴더/한글 파일.rs", ":(top)odd.rs", "-dash.rs", "link.rs"} {
			e.want(p, "final 1:Ann 5:Ann", e.ask(p, both...))
		}
		e.want("empty.rs", "final", e.ask("empty.rs", both...))
		e.want("bytes that are not UTF-8", "final 1:Ann", e.ask("bad.rs", [2]int{1, 3}))
	})
	t.Run("renamed file, subfolder opened", func(t *testing.T) {
		dir := twoAuthors(t)
		os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
		git(t, dir, "mv", "a.rs", "sub/b.rs")
		commit(t, dir, "Cy", 200, "move")
		e := reader(t, dir, true)
		e.want("renamed", "final 1:Ann 5:Bo", e.ask("sub/b.rs", both...))
		s := reader(t, filepath.Join(dir, "sub"), true)
		s.want("subfolder", "final 1:Ann 5:Bo", s.ask("b.rs", both...))
	})
	t.Run("shallow clone", func(t *testing.T) {
		src := twoAuthors(t)
		dst := filepath.Join(t.TempDir(), "dst")
		git(t, src, "clone", "-q", "--depth", "1", "file://"+src, dst)
		// control: git itself credits everything to the edge commit
		if out := git(t, dst, "blame", "--porcelain", "HEAD", "--", "a.rs"); !strings.Contains(out, "author Bo") || strings.Contains(out, "author Ann") {
			t.Fatalf("control: %s", out)
		}
		e := reader(t, dst, true)
		e.want("edge commit", "final", e.ask("a.rs", both...))
		put(t, dst, "a.rs", strings.Replace(twoFns, "    1", "    11", 1))
		commit(t, dst, "Cy", 200, "on top")
		e.want("commit on top of the edge", "final 1:Cy 5:Cy", e.ask("a.rs", both...))
		git(t, dst, "fetch", "-q", "--unshallow")
		put(t, dst, "a.rs", strings.Replace(twoFns, "    2", "    22", 1))
		commit(t, dst, "Dee", 300, "back")
		git(t, dst, "reset", "-q", "--hard", "HEAD~2")
		e.want("deepened", "final 1:Ann 5:Bo", e.ask("a.rs", both...))
	})
	t.Run("the first commit of a whole repository is known", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", twoFns)
		commit(t, dir, "Ann", 0, "root")
		e := reader(t, dir, true)
		e.want("root commit", "final 1:Ann 5:Ann", e.ask("a.rs", both...))
	})
	t.Run("nothing to tell", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", twoFns)
		e := reader(t, dir, true)
		e.want("before the first commit", "none", e.ask("a.rs", both...))
		commit(t, dir, "Ann", 0, "first")
		e.want("after it", "final 1:Ann 5:Ann", e.ask("a.rs", both...))
		a := e.Ask(context.Background(), "a.rs", "another content", []Decl{{Line: 1, End: 3}})
		e.want("another content on screen", "stale", a)
	})
	t.Run("ignoreRevsFile and mailmap", func(t *testing.T) {
		dir := twoAuthors(t)
		git(t, dir, "config", "blame.ignoreRevsFile", "not-there")
		if out, err := gitAs(t, dir, "x", 0, "blame", "--porcelain", "HEAD", "--", "a.rs"); err == nil {
			t.Fatalf("control: blame should fail with a missing ignoreRevsFile: %s", out)
		}
		e := reader(t, dir, true)
		e.want("ignoreRevsFile is not there", "final 1:Ann 5:Bo", e.ask("a.rs", both...))
		e.want("still nothing for a new path", "none", func() Answer { put(t, dir, "n.rs", "x\n"); return e.ask("n.rs", [2]int{1, 1}) }())
		put(t, dir, "revs", strings.TrimSpace(git(t, dir, "rev-parse", "HEAD"))+"\n")
		git(t, dir, "config", "blame.ignoreRevsFile", filepath.Join(dir, "revs"))
		e.want("ignored commit", "final 1:Ann 5:Ann", e.ask("a.rs", both...))
		put(t, dir, ".mailmap", "Ann Renamed <ann@example.com>\n")
		e.want("mailmap", "final 1:Ann Renamed 5:Ann Renamed", e.ask("a.rs", both...))
	})
	t.Run("names chosen to mislead", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", twoFns)
		commit(t, dir, "<img src=x onerror=window.__pwned=1>", 0, "\u202eevil\u2066 subject")
		put(t, dir, "a.rs", strings.Replace(twoFns, "    2", "    22", 1))
		commit(t, dir, strings.Repeat("긴이름", 70), 100, "x")
		a := reader(t, dir, true).ask("a.rs", both...)
		if len(a.Items) != 2 || a.Items[0].Subject != "evil subject" || len([]rune(a.Items[0].Name)) != 24 || len([]rune(a.Items[1].Name)) != 24 {
			t.Errorf("%+v", a)
		}
	})
}

// canaryConfig makes a repository name a program for everything git can run
// while reading, and returns a count of what ran.
func canaryConfig(t *testing.T, dir string, attributes ...string) func() map[string]int {
	t.Helper()
	aux := t.TempDir()
	marker := filepath.Join(aux, "marker")
	script := func(tag, then string) string {
		put(t, aux, tag+".sh", "echo "+tag+" >> '"+marker+"'\n"+then+"\n")
		return "sh '" + filepath.Join(aux, tag+".sh") + "'"
	}
	for k, v := range map[string]string{
		"filter.x.clean": script("clean", "cat"), "filter.x.smudge": script("smudge", "cat"),
		"diff.x.textconv": script("textconv", `cat "$1"`), "diff.external": script("external", ""),
		"gpg.program": script("gpg", ""), "core.fsmonitor": script("fsmonitor", ""), "log.showSignature": "true",
	} {
		git(t, dir, "config", k, v)
	}
	for _, a := range attributes {
		put(t, dir, a, "*.rs filter=x diff=x\n")
	}
	return func() map[string]int {
		out := map[string]int{}
		b, _ := os.ReadFile(marker)
		for _, l := range strings.Fields(string(b)) {
			out[l]++
		}
		return out
	}
}

// Test 1: no program the repository names runs, also in a trusted folder.
func TestRunsNoProgram(t *testing.T) {
	for _, attr := range []string{".gitattributes", ".git/info/attributes"} {
		t.Run(attr, func(t *testing.T) {
			dir := twoAuthors(t)
			ran := canaryConfig(t, dir, attr)
			// an uncommitted edit: the case where the work tree would be read
			put(t, dir, "a.rs", strings.Replace(twoFns, "    1", "    one", 1))

			// positive control: the same hardening, but blaming the work tree
			g, ok := gitlist.Discover(dir)
			if !ok {
				t.Fatal("no repository")
			}
			for _, args := range [][]string{{"--porcelain"}, {"--no-textconv", "--porcelain"}} {
				before := ran()
				cmd := exec.Command("git", append(append(slices.Clone(gitlist.HardeningArgs), "blame"), append(args, "--", "a.rs")...)...)
				cmd.Dir, cmd.Env = dir, gitlist.Env(g)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("control: %v %s", err, out)
				}
				after := ran()
				if after["clean"] == before["clean"] {
					t.Fatalf("control: blame %v of the work tree did not run the clean filter: %v", args, after)
				}
				t.Logf("control: hardened blame %v of the work tree: before %v, after %v", args, before, after)
			}
			before := fmt.Sprint(ran())
			e := reader(t, dir, true)
			e.want("the app's way", "final 1:+ 5:Ann", e.ask("a.rs", [2]int{1, 3}, [2]int{5, 5}))
			if after := fmt.Sprint(ran()); after != before {
				t.Errorf("the app's way ran something: %s -> %s", before, after)
			}
		})
	}
}

// Test 2: four ways a repository can lead to someone else's history. git
// follows them; the app does not before the folder is trusted, and does after.
func TestTrustIsTheGate(t *testing.T) {
	theirs := newRepo(t)
	put(t, theirs, "a.rs", twoFns)
	commit(t, theirs, "Stranger", 0, "theirs")
	head := strings.TrimSpace(git(t, theirs, "rev-parse", "HEAD"))
	theirGit := filepath.Join(theirs, ".git")

	fresh := func(t *testing.T) string {
		dir := newRepo(t)
		put(t, dir, "a.rs", twoFns)
		return dir
	}
	cases := map[string]func(t *testing.T) string{
		"alternates": func(t *testing.T) string {
			dir := fresh(t)
			put(t, dir, ".git/objects/info/alternates", filepath.Join(theirGit, "objects")+"\n")
			put(t, dir, ".git/refs/heads/main", head+"\n")
			return dir
		},
		"objects link": func(t *testing.T) string {
			dir := fresh(t)
			os.Rename(filepath.Join(dir, ".git", "objects"), filepath.Join(dir, ".git", "objects-old"))
			os.Symlink(filepath.Join(theirGit, "objects"), filepath.Join(dir, ".git", "objects"))
			put(t, dir, ".git/refs/heads/main", head+"\n")
			return dir
		},
		".git file": func(t *testing.T) string {
			dir := t.TempDir()
			put(t, dir, "a.rs", twoFns)
			put(t, dir, ".git", "gitdir: "+theirGit+"\n")
			if _, ok := gitlist.Discover(dir); ok {
				t.Error("the listing's rule should refuse this .git file")
			}
			return dir
		},
		"made-up worktree folder": func(t *testing.T) string {
			dir, _ := filepath.EvalSymlinks(t.TempDir())
			put(t, dir, "a.rs", twoFns)
			put(t, dir, "admin/HEAD", head+"\n")
			put(t, dir, "admin/commondir", theirGit+"\n")
			put(t, dir, "admin/gitdir", filepath.Join(dir, ".git")+"\n")
			put(t, dir, ".git", "gitdir: "+filepath.Join(dir, "admin")+"\n")
			if _, ok := gitlist.Discover(dir); !ok {
				t.Error("the listing's rule lets this one through (which is why trust is the gate)")
			}
			return dir
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			dir := build(t)
			if out := git(t, dir, "blame", "--porcelain", "HEAD", "--", "a.rs"); !strings.Contains(out, "author Stranger") {
				t.Fatalf("control: git did not follow to their history: %s", out)
			}
			e := reader(t, dir, false)
			n := gitlist.HistoryStarts()
			for range 3 {
				a := e.ask("a.rs", both...)
				e.want("before trust", "untrusted", a)
			}
			time.Sleep(150 * time.Millisecond) // the watch must not run either
			e.mu.Lock()
			watching := e.stop != nil
			e.mu.Unlock()
			if got := gitlist.HistoryStarts(); got != n || watching {
				t.Errorf("before trust: %d git started, watching %v", got-n, watching)
			}
			e.store.Set(dir, true)
			e.want("trusted", "final 1:Stranger 5:Stranger", e.ask("a.rs", both...))
			if gitlist.HistoryStarts() == n {
				t.Error("control: the count of started git did not move")
			}
			e.store.Set(dir, false)
			n = gitlist.HistoryStarts()
			e.want("trust taken back", "untrusted", e.ask("a.rs", both...))
			if gitlist.HistoryStarts() != n {
				t.Error("git started after trust was taken back")
			}
		})
	}
}

// Test 4: nothing is written, nothing is fetched.
func TestReadsOnly(t *testing.T) {
	dir := twoAuthors(t)
	put(t, dir, "a.rs", strings.Replace(twoFns, "    1", "    one", 1)) // stale index
	git(t, dir, "config", "core.untrackedCache", "true")
	before := treeHash(t, dir)
	e := reader(t, dir, true)
	e.want("answer", "final 1:+ 5:+", e.ask("a.rs", both...))
	time.Sleep(120 * time.Millisecond)
	if treeHash(t, dir) != before {
		t.Error("the repository changed (.git included)")
	}
	git(t, dir, "add", "a.rs")
	if treeHash(t, dir) == before {
		t.Error("control: the hash did not see git add")
	}
}

func TestPartialCloneFetchesNothing(t *testing.T) {
	src := twoAuthors(t)
	git(t, src, "config", "uploadpack.allowFilter", "true")
	base := t.TempDir()
	marker := filepath.Join(base, "marker")
	put(t, base, "remote.sh", "echo ran >> '"+marker+"'\n")
	clone := func(name string) string {
		dst := filepath.Join(base, name)
		git(t, base, "clone", "-q", "--filter=blob:none", "file://"+src, dst)
		git(t, dst, "config", "remote.origin.url", "ext::sh "+filepath.Join(base, "remote.sh"))
		git(t, dst, "config", "protocol.ext.allow", "always")
		return dst
	}
	count := func() int { b, _ := os.ReadFile(marker); return strings.Count(string(b), "\n") }
	gitAs(t, clone("control"), "x", 0, "blame", "--no-textconv", "--porcelain", "HEAD", "--", "a.rs")
	n := count()
	if n == 0 {
		t.Fatal("control: a plain blame did not go to the remote for the missing blob")
	}
	e := reader(t, clone("dst"), true)
	a := e.ask("a.rs", both...)
	e.want("missing objects", "failed", a)
	if a.Reason == "" || strings.Contains(a.Reason, "fatal") || strings.Contains(a.Reason, "blob") {
		t.Errorf("reason: %q", a.Reason)
	}
	if count() != n {
		t.Errorf("the app went to the remote")
	}
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) time.Duration {
	t.Helper()
	t0 := time.Now()
	for !ok() {
		if time.Since(t0) > d {
			t.Fatalf("%s: not within %v", what, d)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return time.Since(t0)
}

// HEAD moving outside the app is noticed without starting git; an unmoved HEAD
// costs no git at all.
func TestFollowsHead(t *testing.T) {
	main := twoAuthors(t)
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, main, "worktree", "add", "-q", "-b", "side", wt)
	noReflog := twoAuthors(t)
	git(t, noReflog, "config", "core.logAllRefUpdates", "false")
	os.RemoveAll(filepath.Join(noReflog, ".git", "logs"))
	for name, dir := range map[string]string{"repository": twoAuthors(t), "linked worktree": wt, "no reflog": noReflog} {
		t.Run(name, func(t *testing.T) {
			e := reader(t, dir, true)
			e.want("first", "final 1:Ann 5:Bo", e.ask("a.rs", both...))
			n := gitlist.HistoryStarts()
			put(t, dir, "a.rs", strings.Replace(twoFns, "    1", "    one", 1))
			e.want("content changed", "final 1:+ 5:Ann", e.ask("a.rs", [2]int{1, 3}, [2]int{5, 5}))
			time.Sleep(200 * time.Millisecond)
			if got := gitlist.HistoryStarts(); got != n {
				t.Errorf("%d git started although HEAD did not move", got-n)
			}
			if e.moved.Load() != 0 {
				t.Error("told of a move that did not happen")
			}
			moves := []struct {
				what string
				do   func()
				want string
			}{
				{"commit", func() { commit(t, dir, "Cy", 300, "one") }, "final 1:Cy 5:Cy"},
				{"reset", func() { git(t, dir, "reset", "-q", "--hard", "HEAD~1") }, "final 1:Ann 5:Bo"},
				{"checkout", func() { git(t, dir, "checkout", "-q", "--detach", "HEAD~1") }, "final 1:Ann 5:Ann"},
			}
			for _, m := range moves {
				before, starts := e.moved.Load(), gitlist.HistoryStarts()
				m.do()
				waitFor(t, m.what, 3*time.Second, func() bool { return e.moved.Load() > before })
				if gitlist.HistoryStarts() != starts {
					t.Errorf("%s: noticing it started git", m.what)
				}
				e.want("after "+m.what, m.want, e.ask("a.rs", both...))
			}
		})
	}
}

// slowGit makes every blame wait (until its file go exists), and logs starts
// and process numbers.
func slowGit(t *testing.T) (dir string, blames func() []string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	dir = t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\ncase \" $* \" in *' blame '*) echo $$ >> '" + log + "'; while [ ! -e '" + dir + "/go' ]; do sleep 0.02; done;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir, func() []string { b, _ := os.ReadFile(log); return strings.Fields(string(b)) }
}

func alive(pid string) bool { return exec.Command("ps", "-p", pid).Run() == nil }

// Another file, trust taken back and time running out all end a running blame;
// only one runs at a time.
func TestStopsWork(t *testing.T) {
	dir := twoAuthors(t)
	put(t, dir, "b.rs", twoFns)
	commit(t, dir, "Cy", 200, "b")
	slow, blames := slowGit(t)
	e := reader(t, dir, true)
	start := func(path string) chan Answer {
		ch := make(chan Answer, 1)
		go func() { ch <- e.ask(path, both...) }()
		return ch
	}
	first := start("a.rs")
	waitFor(t, "first blame", 5*time.Second, func() bool { return len(blames()) == 1 })
	second := start("b.rs")
	e.want("the file before", "canceled", <-first)
	waitFor(t, "second blame", 5*time.Second, func() bool { return len(blames()) == 2 })
	if alive(blames()[0]) {
		t.Error("the first blame still runs beside the second")
	}
	// the same file asked again meanwhile: one git, both answered
	third := start("b.rs")
	time.Sleep(150 * time.Millisecond)
	if n := len(blames()); n != 2 {
		t.Errorf("%d blames, want 2", n)
	}
	e.store.Set(dir, false)
	e.Drop()
	for _, ch := range []chan Answer{second, third} {
		if a := <-ch; a.State != Canceled && a.State != Untrusted || len(a.Items) != 0 {
			t.Errorf("trust taken back: %+v", a)
		}
	}
	waitFor(t, "end of the second blame", 3*time.Second, func() bool { return !alive(blames()[1]) })
	if len(e.memory) != 0 {
		t.Error("something is remembered after trust was taken back")
	}
	// time runs out: said so, and not tried again for the same commit
	e.store.Set(dir, true)
	e.o.Timeout = 300 * time.Millisecond
	a := e.ask("a.rs", both...)
	e.want("too slow", "failed", a)
	if !strings.Contains(a.Reason, "오래") {
		t.Errorf("reason %q", a.Reason)
	}
	n := len(blames())
	e.ask("a.rs", both...)
	if len(blames()) != n {
		t.Error("tried again although nothing changed")
	}
	// control: the same git, let go, answers
	put(t, slow, "go", "")
	e.Drop()
	e.o.Timeout = Timeout
	e.want("let go", "final 1:Ann 5:Bo", e.ask("a.rs", both...))
}

func TestRemembersFewFiles(t *testing.T) {
	dir := newRepo(t)
	for i := range maxFiles + 3 {
		put(t, dir, fmt.Sprintf("f%d.rs", i), twoFns)
	}
	commit(t, dir, "Ann", 0, "files")
	e := reader(t, dir, true)
	for i := range maxFiles + 3 {
		e.want("file", "final 1:Ann", e.ask(fmt.Sprintf("f%d.rs", i), both[0]))
	}
	if len(e.memory) != maxFiles {
		t.Errorf("%d files remembered, want %d", len(e.memory), maxFiles)
	}
}

// Test 8: 10,000 lines, 1,000 commits.
func TestSize(t *testing.T) {
	const nLines, nCommits = 10_000, 1000
	dir := newRepo(t)
	text := make([]string, nLines)
	for i := range text {
		text[i] = fmt.Sprintf("line %d", i)
	}
	var in strings.Builder
	for c := range nCommits {
		for i := range 10 {
			text[(c*37+i*991)%nLines] = fmt.Sprintf("line by commit %d.%d", c, i)
		}
		body := strings.Join(text, "\n") + "\n"
		msg := fmt.Sprintf("commit %d", c)
		fmt.Fprintf(&in, "commit refs/heads/main\nauthor Author%d <a%d@example.com> %d +0000\ncommitter C <c@example.com> %d +0000\ndata %d\n%s\nM 100644 inline big.rs\ndata %d\n%s\n",
			c%20, c%20, 1_700_000_000+c, 1_700_000_000+c, len(msg), msg, len(body), body)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(in.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	git(t, dir, "reset", "-q", "--hard")
	var decls [][2]int
	for l := 1; l < nLines; l += 10 {
		decls = append(decls, [2]int{l, l + 9})
	}
	e := reader(t, dir, true)
	timed := func(what string) Answer {
		t0 := time.Now()
		a := e.ask("big.rs", decls...)
		t.Logf("%s: %v, %d declarations answered", what, time.Since(t0).Round(100*time.Microsecond), len(a.Items))
		if a.State != Final || len(a.Items) != len(decls) {
			t.Fatalf("%s: %s %d", what, a.State, len(a.Items))
		}
		return a
	}
	timed("first blame")
	timed("remembered")
	n := gitlist.HistoryStarts()
	put(t, dir, "big.rs", strings.Replace(strings.Join(text, "\n")+"\n", "\n", "\nnew line\n", 1))
	timed("content changed")
	for i := range text {
		text[i] = fmt.Sprintf("all new %d", i)
	}
	put(t, dir, "big.rs", strings.Join(text, "\n")+"\n")
	timed("every line changed")
	if gitlist.HistoryStarts() != n {
		t.Error("a change of content started git")
	}
}

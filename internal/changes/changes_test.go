package changes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
)

func repoInode(fi fs.FileInfo) uint64 { return fi.Sys().(*syscall.Stat_t).Ino }

// traps makes a repository whose settings name programs for every occasion.
// Each program appends its name to the returned file. The index is older than
// the files, so git looks into them again whenever it compares.
func traps(t *testing.T) (dir string, ran func() []string) {
	dir = newRepo(t)
	base := filepath.Dir(dir)
	mark := filepath.Join(base, "mark")
	script := func(name, body string) string {
		p := filepath.Join(base, name+".sh")
		must(t, os.WriteFile(p, []byte("#!/bin/sh\necho "+name+" >> '"+mark+"'\n"+body+"\n"), 0o755))
		return p
	}
	old := time.Now().Add(-1000 * time.Second)
	age := func(d string, names ...string) {
		for _, n := range names {
			must(t, os.Chtimes(filepath.Join(d, n), old, old))
		}
	}
	sub := filepath.Join(base, "subsrc")
	must(t, os.MkdirAll(sub, 0o755))
	git(t, sub, "init", "-q", "-b", "main")
	put(t, sub, "s.txt", "one\n")
	commit(t, sub, "sub")

	for _, f := range []string{"x_mod.txt", "x_same.txt", "p_mod.txt", "p_same.txt", "d_mod.txt", "e_mod.txt"} {
		put(t, dir, f, "line "+f+"\n")
		age(dir, f)
	}
	git(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	commit(t, dir, "first")
	// a commit that claims to be signed
	raw, err := tryGit(dir, "cat-file", "commit", "HEAD")
	must(t, err)
	head, msg, _ := strings.Cut(raw, "\n\n")
	signed := filepath.Join(base, "signed")
	must(t, os.WriteFile(signed, []byte(head+"\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n iQFAKE\n -----END PGP SIGNATURE-----\n\n"+msg+"\n"), 0o644))
	git(t, dir, "update-ref", "HEAD", git(t, dir, "hash-object", "-t", "commit", "-w", signed))

	attrs := "x*.txt filter=x\np*.txt filter=p\nd*.txt diff=x\ne*.txt diff=y\n"
	put(t, dir, ".git/info/attributes", attrs)
	for k, v := range map[string]string{
		"filter.x.clean": script("clean", "cat"), "filter.x.smudge": script("smudge", "cat"),
		"filter.p.process": script("process", "exit 1"), "diff.x.textconv": script("textconv", `cat "$1"`),
		"diff.y.command": script("diffcommand", ""), "diff.external": script("external", ""),
		"core.fsmonitor": script("fsmonitor", "exit 1"), "gpg.program": script("gpg", "exit 1"), "log.showSignature": "true",
	} {
		git(t, dir, "config", k, v)
	}
	put(t, dir, ".git/modules/sub/info/attributes", "*.txt filter=sx\n")
	git(t, filepath.Join(dir, "sub"), "config", "filter.sx.clean", script("subclean", "cat"))
	put(t, dir, "sub/s.txt", "ONE\n")
	for _, f := range []string{"x_mod.txt", "p_mod.txt", "d_mod.txt", "e_mod.txt"} {
		put(t, dir, f, "changed "+f+"\n")
	}
	put(t, dir, "x_new.txt", "new\n")
	older := old.Add(-500 * time.Second)
	must(t, os.Chtimes(filepath.Join(dir, ".git/index"), older, older))
	must(t, os.WriteFile(mark, nil, 0o644))
	return dir, func() []string {
		b, _ := os.ReadFile(mark)
		must(t, os.WriteFile(mark, nil, 0o644))
		return strings.Fields(string(b))
	}
}

func contains(list []string, s string) bool {
	return strings.Contains(" "+strings.Join(list, " ")+" ", " "+s+" ")
}

// Test 1: nothing the repository names runs.
func TestTraps(t *testing.T) {
	dir, ran := traps(t)
	e := inbox(t, dir)
	s := e.want("traps", "ok changed:d_mod.txt changed:e_mod.txt unknown:p_mod.txt unknown:x_mod.txt added:x_new.txt")
	if !noted(s, "하위 저장소 1개") {
		t.Errorf("notes %q", s.Notes)
	}
	for _, f := range s.Files {
		v := e.text(s, f.Path)
		if v.State != OK || v.New == nil || f.Kind != Added && (v.Old == nil || v.Old.Content != "line "+f.Path+"\n") {
			t.Errorf("%s: %+v", f.Path, v)
		}
		if _, err := e.SetRead(s.ID, f.Path, v.Token, map[string][]string{"": {v.Token}}, false); err != nil {
			t.Error(err)
		}
	}
	if _, err := e.Recent(context.Background(), false); err != nil {
		t.Error(err)
	}
	if got := ran(); len(got) != 0 {
		t.Errorf("the repository's programs ran: %v", got)
	}

	// controls: plain git runs them
	for _, c := range []struct {
		want []string
		args []string
	}{
		{[]string{"process"}, []string{"status"}},
		{[]string{"clean", "fsmonitor"}, []string{"status"}},
		{[]string{"subclean"}, []string{"status"}},
		{[]string{"smudge"}, []string{"cat-file", "--filters", "HEAD:x_mod.txt"}},
		{[]string{"textconv"}, []string{"cat-file", "--textconv", "HEAD:d_mod.txt"}},
		{[]string{"external"}, []string{"diff", "--", "d_mod.txt"}},
		{[]string{"diffcommand"}, []string{"diff", "--", "e_mod.txt"}},
		{[]string{"gpg"}, []string{"log", "-1"}},
	} {
		if c.want[0] == "clean" { // process ends git before clean is reached
			git(t, dir, "config", "--unset", "filter.p.process")
		}
		tryGit(dir, c.args...)
		got := ran()
		for _, w := range c.want {
			if !contains(got, w) {
				t.Errorf("control: git %v ran %v, not %s", c.args, got, w)
			}
		}
	}
	// and so does diff-index with every defence of this app
	older := time.Now().Add(-1500 * time.Second)
	must(t, os.Chtimes(filepath.Join(dir, ".git/index"), older, older))
	head := git(t, dir, "rev-parse", "HEAD")
	ran()
	cmd := exec.Command("git", append(append([]string{}, gitlist.HardeningArgs...), "diff-index", "--raw", "-z", "--no-renames", "--ignore-submodules=all", head, "--")...)
	cmd.Dir = dir
	cmd.Env = gitlist.Env(gitlist.Repo{GitDir: filepath.Join(dir, ".git"), WorkTree: dir})
	cmd.Run()
	if got := ran(); !contains(got, "clean") {
		t.Errorf("control: the defended diff-index ran %v", got)
	}
}

// Test 2: objects that are not here are not fetched.
func TestPartialClone(t *testing.T) {
	src := newRepo(t)
	put(t, src, "a.rs", "fn a() {}\n")
	put(t, src, "b.rs", "fn b() {}\n")
	commit(t, src, "one")
	git(t, src, "config", "uploadpack.allowFilter", "true")
	for _, c := range []struct {
		filter  string
		control []string
	}{{"blob:none", []string{"cat-file", "blob", "HEAD:a.rs"}}, {"tree:0", []string{"ls-tree", "-r", "-z", "HEAD"}}} {
		dir := filepath.Join(filepath.Dir(src), "clone-"+c.filter[:4])
		git(t, src, "clone", "-q", "--no-checkout", "--filter="+c.filter, "file://"+src, dir)
		mark := dir + "-mark"
		git(t, dir, "config", "remote.origin.url", "ext::touch "+mark)
		git(t, dir, "config", "protocol.ext.allow", "always")
		put(t, dir, "a.rs", "fn a2() {}\n")
		put(t, dir, "b.rs", "fn b() {}\n")
		e := inbox(t, dir)
		s := e.scanFrom("")
		if c.filter == "tree:0" {
			if s.State != Failed || s.Reason == "" || len(s.Files) != 0 {
				t.Errorf("no tree: %+v", s)
			}
		} else {
			if got := says(s); got != "ok changed:a.rs" {
				t.Errorf("no blobs: %q %s", got, s.Reason)
			}
			v := e.text(s, "a.rs")
			if v.State != MissingOld || v.Old != nil || v.New == nil || v.New.Content != "fn a2() {}\n" || v.Reason == "" {
				t.Errorf("no blob: %+v", v)
			}
		}
		if _, err := os.Stat(mark); err == nil {
			t.Fatalf("%s: the remote's command ran", c.filter)
		}
		tryGit(dir, c.control...)
		if _, err := os.Stat(mark); err != nil {
			t.Errorf("control: plain git %v did not run the remote's command", c.control)
		}
	}
}

// slowGit puts a git in front of PATH that creates the file started and then
// waits when its arguments hold word.
func slowGit(t *testing.T, word string) (started string) {
	real, err := exec.LookPath("git")
	must(t, err)
	dir := t.TempDir()
	started = filepath.Join(dir, "started")
	must(t, os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\ncase \" $* \" in *\" "+word+" \"*) : > '"+started+"'; sleep 0.5;; esac\nexec '"+real+"' \"$@\"\n"), 0o755))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return started
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for t0 := time.Now(); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Since(t0) > 10*time.Second {
			t.Fatalf("%s did not happen", what)
		}
	}
}

// Test 4: without trust git does not start, and trust taken back while git runs
// gives nothing.
func TestTrust(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "old\n")
	commit(t, dir, "one")
	put(t, dir, "a.rs", "new\n")
	e := inboxIn(t, dir, filepath.Join(filepath.Dir(dir), "data"), false)
	n := gitlist.HistoryStarts()
	if s := e.scanFrom(""); s.State != Untrusted || len(s.Files) != 0 {
		t.Errorf("%+v", s)
	}
	if v, err := e.Text(context.Background(), 1, "a.rs"); err != nil || v.State != Untrusted || v.New != nil {
		t.Errorf("%+v %v", v, err)
	}
	if _, err := e.Recent(context.Background(), false); !errors.Is(err, gitlist.ErrNotTrusted) {
		t.Errorf("recent: %v", err)
	}
	if err := e.SetBase(context.Background(), ""); !errors.Is(err, gitlist.ErrNotTrusted) {
		t.Errorf("set base: %v", err)
	}
	if m := e.marksOf("a.rs"); len(m["a.rs"]) != 0 {
		t.Errorf("marks: %v", m)
	}
	e.Watch(true)
	if got := gitlist.HistoryStarts(); got != n {
		t.Fatalf("git started %d times without trust", got-n)
	}
	must(t, e.store.Set(dir, true))
	s := e.want("trusted", "ok changed:a.rs")
	if v := e.text(s, "a.rs"); v.Old == nil || v.Old.Content != "old\n" || gitlist.HistoryStarts() == n {
		t.Fatalf("control: %+v", v)
	}

	started := slowGit(t, "cat-file")
	got := make(chan Sides, 1)
	go func() { v, _ := e.Text(context.Background(), s.ID, "a.rs"); got <- v }()
	waitFor(t, "cat-file", func() bool { _, err := os.Stat(started); return err == nil })
	must(t, e.store.Set(dir, false)) // the record only: the last look at trust has to see it
	if v := <-got; v.State != Untrusted || v.Old != nil || v.New != nil {
		t.Errorf("trust taken back while git ran: %+v", v)
	}

	must(t, e.store.Set(dir, true))
	started = slowGit(t, "ls-tree")
	sets := make(chan Set, 1)
	e.Drop() // forgets the tree, so that git is asked again
	go func() { v, _ := e.Changes(context.Background(), ""); sets <- v }()
	waitFor(t, "ls-tree", func() bool { _, err := os.Stat(started); return err == nil })
	must(t, e.store.Set(dir, false))
	t0 := time.Now()
	e.Drop()
	if v := <-sets; v.State != Untrusted || len(v.Files) != 0 || v.Head != "" {
		t.Errorf("trust taken back while scanning: %+v", v)
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Errorf("the scan went on for %v", d)
	}
	must(t, e.store.Set(dir, true))
	if v := e.text(s, "a.rs"); v.State != Old {
		t.Errorf("a set from before trust was taken back: %+v", v)
	}
}

// Test 5: the door gives only what the last scan listed.
func TestDoor(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "one\n")
	put(t, dir, "same.rs", "same\n")
	first := commit(t, dir, "one")
	put(t, dir, "a.rs", "two\n")
	second := commit(t, dir, "two")
	put(t, dir, "a.rs", "three\n")
	must(t, os.WriteFile(filepath.Join(filepath.Dir(dir), "outside.txt"), []byte("secret\n"), 0o644))
	e := inbox(t, dir)
	ctx := context.Background()
	s := e.want("control", "ok changed:a.rs")
	if v := e.text(s, "a.rs"); v.Old.Content != "two\n" || v.New.Content != "three\n" {
		t.Errorf("control: %+v", v)
	}
	for _, p := range []string{"same.rs", "../outside.txt", "/etc/hosts", ".git/config", "", "A.RS", "./a.rs"} {
		if v, err := e.Text(ctx, s.ID, p); !errors.Is(err, ErrNotInSet) || v.New != nil || v.Old != nil {
			t.Errorf("%q: %+v %v", p, v, err)
		}
		if _, err := e.SetRead(s.ID, p, repo.Gone, map[string][]string{"": {"x"}}, false); !errors.Is(err, ErrNotInSet) {
			t.Errorf("mark %q: %v", p, err)
		}
	}
	for _, bad := range []string{first, first[:12], "HEAD", "main", strings.Repeat("0", 40), "--all"} {
		if _, err := e.Changes(ctx, bad); !errors.Is(err, ErrNotOffered) {
			t.Errorf("base %q: %v", bad, err)
		}
		if err := e.SetBase(ctx, bad); !errors.Is(err, ErrNotOffered) {
			t.Errorf("set base %q: %v", bad, err)
		}
	}
	if s2 := e.scanFrom(second); s2.State != OK { // HEAD, which the set gave out
		t.Errorf("%+v", s2)
	}
	rows, err := e.Recent(ctx, false)
	if err != nil || len(rows) != 2 || rows[0].Hash != second || rows[1].Hash != first || rows[1].Subject != "one" || rows[0].Parents[0] != first {
		t.Fatalf("%+v %v", rows, err)
	}
	if j := asJSON(t, rows[1]); !strings.Contains(j, `"parents":[]`) {
		t.Error(j)
	}
	s3, err := e.Changes(ctx, first)
	if err != nil || s3.Base != first || s3.Ahead != 1 {
		t.Fatalf("a commit given out: %+v %v", s3, err)
	}
	if v := e.text(s3, "a.rs"); v.Old.Content != "one\n" {
		t.Errorf("%+v", v)
	}
	if v := e.text(s, "a.rs"); v.State != Old || v.New != nil {
		t.Errorf("an old set: %+v", v)
	}
	if got, err := e.SetRead(s.ID, "a.rs", "x", nil, false); got != "stale" || err != nil {
		t.Errorf("marking an old set: %q %v", got, err)
	}
	for _, bad := range []map[string][]string{{"k": {""}}, {"k": {"a b"}}, {"k": {strings.Repeat("a", 200)}}, {strings.Repeat("k", 5000): {"a"}}} {
		if _, err := e.SetRead(s3.ID, "a.rs", e.text(s3, "a.rs").Token, bad, false); !errors.Is(err, ErrBadMark) {
			t.Errorf("a mark that is none: %v", err)
		}
	}
}

// ignoresCase reports whether the disk under dir takes names in any case.
func ignoresCase(t *testing.T, dir string) bool {
	put(t, dir, "CaseProbe", "")
	defer os.Remove(filepath.Join(dir, "CaseProbe"))
	_, err := os.Lstat(filepath.Join(dir, "caseprobe"))
	return err == nil
}

// Test 6: whether a name of the base is still there.
func TestPresence(t *testing.T) {
	const nfc, nfd = "한글/\u00c9t\u00e9.txt", "\u1112\u1161\u11ab\u1100\u1173\u11af/E\u0301te\u0301.txt"
	t.Run("only the case of a name", func(t *testing.T) {
		dir := newRepo(t)
		if !ignoresCase(t, filepath.Dir(dir)) {
			t.Skip("this disk tells case apart")
		}
		put(t, dir, "src/Pot.txt", "pot\n")
		put(t, dir, "Dir/x.txt", "x\n")
		commit(t, dir, "one")
		git(t, dir, "mv", "src/Pot.txt", "src/pot.txt")
		if _, err := os.Lstat(filepath.Join(dir, "src/Pot.txt")); err != nil {
			t.Error("control: Lstat does not find the old name")
		}
		e := inbox(t, dir)
		e.want("git mv", "ok renamed:src/pot.txt<src/Pot.txt/renamed")
		// without telling git, whose listing then still has the old names
		must(t, os.Rename(filepath.Join(dir, "Dir"), filepath.Join(dir, "dir")))
		put(t, dir, "dir/x.txt", "y\n")
		s := e.want("mv", "ok removed:Dir/x.txt added:dir/x.txt renamed:src/pot.txt<src/Pot.txt/renamed")
		if v := e.text(s, "Dir/x.txt"); v.New != nil || v.Token != repo.Gone || v.Old.Content != "x\n" {
			t.Errorf("%+v", v)
		}
	})
	t.Run("a link in place of a folder", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "dir/x.txt", "x\n")
		put(t, dir, "other/x.txt", "x\n")
		commit(t, dir, "one")
		must(t, os.RemoveAll(filepath.Join(dir, "dir")))
		must(t, os.Symlink("other", filepath.Join(dir, "dir")))
		if _, err := os.Lstat(filepath.Join(dir, "dir/x.txt")); err != nil {
			t.Error("control: Lstat does not find the file behind the link")
		}
		inbox(t, dir).want("link", "ok added:dir removed:dir/x.txt")
	})
	t.Run("composed and decomposed", func(t *testing.T) {
		dir := newRepo(t)
		git(t, dir, "config", "core.precomposeunicode", "false")
		put(t, dir, nfd, "x\n")
		// the base has the composed name, as another machine would commit it
		blob := git(t, dir, "hash-object", "-w", nfd)
		git(t, dir, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+nfc)
		git(t, dir, "commit", "-q", "-m", "one")
		e := inbox(t, dir)
		e.want("unchanged", "ok")
		put(t, dir, nfd, "y\n")
		s := e.want("changed", "ok changed:"+nfc)
		if v := e.text(s, nfc); v.New == nil || v.New.Content != "y\n" {
			t.Errorf("%+v", v)
		}
	})
	t.Run("names that leave", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.txt", "a\n")
		put(t, filepath.Dir(dir), "out", "outside\n")
		commit(t, dir, "one")
		blob := git(t, dir, "rev-parse", "HEAD:a.txt")
		raw, sum := treeObject("../out", blob)
		p := filepath.Join(filepath.Dir(dir), "rawtree")
		must(t, os.WriteFile(p, raw, 0o644))
		if got := git(t, dir, "hash-object", "-t", "tree", "-w", "--literally", p); got != sum {
			t.Fatalf("%s %s", got, sum)
		}
		git(t, dir, "update-ref", "HEAD", git(t, dir, "commit-tree", "-m", "crafted", sum))
		if out := git(t, dir, "ls-tree", "-r", "HEAD"); !strings.Contains(out, "../out") {
			t.Fatalf("control: %s", out)
		}
		s := inbox(t, dir).want("crafted", "ok added:a.txt")
		if s.Skipped != 1 || !noted(s, "둘 수 없는 이름") {
			t.Errorf("%+v", s)
		}
	})
}

// Test 7: a link shows where it points, never what is there.
func TestLinks(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "one.txt", "text of one\n")
	put(t, dir, "two.txt", "text of two\n")
	put(t, dir, "file", "was a file\n")
	must(t, os.Symlink("one.txt", filepath.Join(dir, "link")))
	must(t, os.Symlink("one.txt", filepath.Join(dir, "plain")))
	commit(t, dir, "one")
	for _, n := range []string{"link", "plain", "file"} {
		must(t, os.Remove(filepath.Join(dir, n)))
	}
	must(t, os.Symlink("two.txt", filepath.Join(dir, "link")))
	put(t, dir, "plain", "now a file\n")
	must(t, os.Symlink("../outside", filepath.Join(dir, "file")))
	e := inbox(t, dir)
	s := e.want("links", "ok type:file changed:link type:plain")
	v := e.text(s, "link")
	if v.OldLink != "one.txt" || v.NewLink != "two.txt" || strings.Contains(asJSON(t, v), "text of") {
		t.Errorf("%s", asJSON(t, v))
	}
	if f, err := e.repo.Read("link"); err != nil || f.Content != "text of two\n" {
		t.Errorf("control: Read gives %+v %v", f, err)
	}
	if v := e.text(s, "plain"); v.OldLink != "one.txt" || v.New.Content != "now a file\n" || v.NewLink != "" {
		t.Errorf("%+v", v)
	}
	if v := e.text(s, "file"); v.Old.Content != "was a file\n" || v.NewLink != "../outside" || v.New.Content != "" {
		t.Errorf("%+v", v)
	}
}

// Test 8: a git folder kept elsewhere still says what is ignored.
func TestSeparateGitDir(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	dir := filepath.Join(base, "repo")
	must(t, os.MkdirAll(dir, 0o755))
	git(t, dir, "init", "-q", "-b", "main", "--separate-git-dir", filepath.Join(base, "gitdir"))
	put(t, dir, ".gitignore", "out/\n")
	put(t, dir, "a.rs", "a\n")
	commit(t, dir, "one")
	put(t, dir, "out/built.txt", "x\n")
	put(t, dir, "b.rs", "b\n")
	e := inbox(t, dir)
	e.want("separate", "ok added:b.rs")
	l, err := e.repo.Files(context.Background())
	if err != nil || !contains(l.Files, "out/built.txt") {
		t.Errorf("control: Files gives %v %v", l.Files, err)
	}
}

// Test 9: the cases with a name.
func TestNamedCases(t *testing.T) {
	t.Run("no commit", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", "a\n")
		e := inbox(t, dir)
		s := e.want("no commit", "ok added:a.rs")
		if s.Base != "" || s.Head != "" || s.Ahead != 0 {
			t.Errorf("%+v", s)
		}
		commit(t, dir, "first") // the base stays before it
		if s = e.want("then one", "ok added:a.rs"); s.Head == "" || s.Ahead != 1 {
			t.Errorf("%+v", s)
		}
	})
	t.Run("no repository", func(t *testing.T) {
		dir := filepath.Join(newRepo(t), "..", "plain")
		put(t, dir, "a.rs", "a\n")
		// the temporary folder may itself be inside a repository
		e := inbox(t, dir)
		if _, _, err := gitlist.WorkTree(e.store, e.repo.Path()); err == nil {
			t.Skip("the temporary folder is inside a repository")
		}
		e.want("none", "none")
	})
	t.Run("graft", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", "1\n")
		first := commit(t, dir, "one")
		put(t, dir, "a.rs", "2\n")
		second := commit(t, dir, "two")
		put(t, dir, ".git/info/grafts", second+"\n")
		if out := git(t, dir, "log", "--format=%P", "-1"); strings.Contains(out, first) {
			t.Error("control: plain git still gives the parent")
		}
		e := inbox(t, dir)
		rows, err := e.Recent(context.Background(), false)
		if err != nil || len(rows) != 2 || len(rows[0].Parents) != 1 {
			t.Errorf("%+v %v", rows, err)
		}
	})
	t.Run("line ends", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "a.rs", "one\ntwo\n")
		put(t, dir, "crlf.rs", "one\r\ntwo\r\n") // CRLF in the base itself
		put(t, dir, "big.txt", strings.Repeat("0123456789abcde\n", 10000))
		commit(t, dir, "one")
		put(t, dir, "a.rs", "one\r\ntwo\r\n")
		put(t, dir, "big.txt", strings.Repeat("0123456789abcde\r\n", 10000))
		e := inbox(t, dir)
		e.want("crlf", "ok lineEndings:a.rs/lineEndings lineEndings:big.txt/lineEndings")
		put(t, dir, "a.rs", "one\r\nTWO\r\n")
		put(t, dir, "big.txt", strings.Repeat("0123456789abcde\r", 10000))
		e.want("more than line ends", "ok changed:a.rs changed:big.txt")
	})
	t.Run("filter and mode", func(t *testing.T) {
		dir := newRepo(t)
		for _, f := range []string{"a.bin", "same.bin", "u16.txt", "id.txt", "run.sh", "both.sh"} {
			put(t, dir, f, f+"\n")
		}
		commit(t, dir, "one")
		put(t, dir, ".gitattributes", "*.bin filter=lfs\nu16.txt working-tree-encoding=UTF-16\nid.txt ident\n")
		for _, f := range []string{"a.bin", "u16.txt", "id.txt", "both.sh"} {
			put(t, dir, f, "other\n")
		}
		must(t, os.Chmod(filepath.Join(dir, "run.sh"), 0o755))
		must(t, os.Chmod(filepath.Join(dir, "both.sh"), 0o755))
		s := inbox(t, dir).want("filter", "ok added:.gitattributes unknown:a.bin changed:both.sh unknown:id.txt mode:run.sh unknown:u16.txt")
		if s.Files[1].Reason != converted || !noted(s, "실행 권한도 바뀐 파일: both.sh") {
			t.Errorf("%+v", s)
		}
	})
	t.Run("sparse", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "in/a.rs", "a\n")
		put(t, dir, "out/b.rs", "b\n")
		put(t, dir, "in/c.rs", "c\n")
		commit(t, dir, "one")
		git(t, dir, "sparse-checkout", "set", "in")
		must(t, os.Remove(filepath.Join(dir, "in/c.rs")))
		s := inbox(t, dir).want("sparse", "ok removed:in/c.rs")
		if !noted(s, "꺼내지 않은 파일 1개") {
			t.Errorf("%q", s.Notes)
		}
	})
	t.Run("sha256", func(t *testing.T) {
		dir := newRepo(t, "--object-format=sha256")
		put(t, dir, "a.rs", "a\n")
		put(t, dir, "b.rs", "b\n")
		put(t, dir, "c.rs", "c\n")
		commit(t, dir, "one")
		put(t, dir, "b.rs", "b2\n")
		must(t, os.Rename(filepath.Join(dir, "c.rs"), filepath.Join(dir, "d.rs")))
		e := inbox(t, dir)
		s := e.want("sha256", "ok changed:b.rs renamed:d.rs<c.rs/renamed")
		if v := e.text(s, "d.rs"); v.Old == nil || v.Old.Path != "c.rs" || v.Old.Content != "c\n" || v.New.Content != "c\n" {
			t.Errorf("%+v", v)
		}
	})
	t.Run("a subfolder", func(t *testing.T) {
		dir := newRepo(t)
		put(t, dir, "top.rs", "a\n")
		put(t, dir, "sub/a.rs", "a\n")
		put(t, dir, "sub/deep/b.rs", "b\n")
		commit(t, dir, "one")
		for _, f := range []string{"top.rs", "sub/a.rs", "sub/deep/b.rs", "sub/new.rs"} {
			put(t, dir, f, "changed\n")
		}
		e := inbox(t, filepath.Join(dir, "sub"))
		s := e.want("subfolder", "ok changed:a.rs changed:deep/b.rs added:new.rs")
		if !noted(s, "연 폴더 안의") {
			t.Errorf("%q", s.Notes)
		}
		if v := e.text(s, "deep/b.rs"); v.Old.Content != "b\n" {
			t.Errorf("%+v", v)
		}
		mark(t, e, s, "deep/b.rs", "k", "h1")
		// the whole work tree opened with the same data shares the mark
		whole := inboxIn(t, dir, e.data, true)
		whole.scanFrom("")
		if m := whole.marksOf("sub/deep/b.rs"); m["sub/deep/b.rs"]["k"].Hashes == nil {
			t.Errorf("%v", m)
		}
	})
	t.Run("not UTF-8, binary, large", func(t *testing.T) {
		dir := newRepo(t)
		big := strings.Repeat("a line of text\n", repo.MaxTextSize/15+10)
		put(t, dir, "latin.txt", "caf\xe9\n")
		put(t, dir, "bin", "a\x00b")
		put(t, dir, "big.txt", big)
		commit(t, dir, "one")
		put(t, dir, "latin.txt", "caf\xe9s\n")
		put(t, dir, "bin", "a\x00c")
		put(t, dir, "big.txt", big+"more\n")
		e := inbox(t, dir)
		s := e.want("odd contents", "ok changed:big.txt changed:bin changed:latin.txt")
		if v := e.text(s, "latin.txt"); !v.Old.InvalidUTF8 || v.Old.Content != "caf\ufffd\n" || v.New.InvalidBytes != 1 {
			t.Errorf("%+v", v)
		}
		if v := e.text(s, "bin"); v.Old.Kind != repo.KindBinary || !strings.HasPrefix(v.Token, "100644:") {
			t.Errorf("%+v", v)
		}
		if v := e.text(s, "big.txt"); v.State != OK || v.Old.Kind != repo.KindTooLarge || v.Old.Size != UnknownSize || v.New.Kind != repo.KindTooLarge || v.New.Size != int64(len(big)+5) {
			t.Errorf("%+v", v)
		}
	})
	t.Run("staged and put back, rm --cached, deleted, lock, nested", func(t *testing.T) {
		dir := newRepo(t)
		for _, f := range []string{"back.rs", "kept.rs", "gone.rs", "go.sum"} {
			put(t, dir, f, f+"\n")
		}
		commit(t, dir, "one")
		put(t, dir, "back.rs", "staged\n")
		git(t, dir, "add", "back.rs")
		put(t, dir, "back.rs", "back.rs\n")
		git(t, dir, "rm", "-q", "--cached", "kept.rs")
		must(t, os.Remove(filepath.Join(dir, "gone.rs")))
		put(t, dir, "go.sum", "x\n")
		put(t, dir, "nested/a.rs", "x\n")
		git(t, filepath.Join(dir, "nested"), "init", "-q")
		commit(t, filepath.Join(dir, "nested"), "own")
		s := inbox(t, dir).want("index and disk", "ok changed:go.sum/lock removed:gone.rs")
		if !noted(s, "하위 저장소 1개") {
			t.Errorf("%q", s.Notes)
		}
	})
	t.Run("a file that cannot be read", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root reads everything")
		}
		dir := newRepo(t)
		put(t, dir, "a.rs", "a\n")
		put(t, dir, "d/b.rs", "b\n")
		commit(t, dir, "one")
		must(t, os.Chmod(filepath.Join(dir, "a.rs"), 0))
		must(t, os.Chmod(filepath.Join(dir, "d"), 0))
		t.Cleanup(func() { os.Chmod(filepath.Join(dir, "d"), 0o755) })
		e := inbox(t, dir)
		s := e.want("unreadable", "ok unknown:a.rs unknown:d/b.rs")
		if v := e.text(s, "a.rs"); v.State != Failed || v.Reason == "" || strings.Contains(v.Reason, dir) {
			t.Errorf("%+v", v)
		}
	})
}

// Test 10: the repository is not written to.
func TestNothingWritten(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "a\n")
	put(t, dir, "b.rs", "b\n")
	commit(t, dir, "one")
	put(t, dir, "b.rs", "changed\n")
	now := time.Now().Add(5 * time.Second)
	must(t, os.Chtimes(filepath.Join(dir, "a.rs"), now, now)) // the index is out of date
	before := treeOf(t, dir)
	e := inbox(t, dir)
	s := e.want("scan", "ok changed:b.rs")
	mark(t, e, s, "b.rs", "k", "h1")
	must(t, e.SetBase(context.Background(), s.Head))
	if treeOf(t, dir) != before {
		t.Error("the repository changed")
	}
	git(t, dir, "status")
	if treeOf(t, dir) == before {
		t.Error("control: plain git status changed nothing")
	}
}

func mark(t *testing.T, e *env, s Set, path, key string, hashes ...string) {
	t.Helper()
	got, err := e.SetRead(s.ID, path, e.text(s, path).Token, map[string][]string{key: hashes}, false)
	if err != nil || got != "saved" {
		t.Fatalf("marking %s: %q %v", path, got, err)
	}
}

// Test 11, the part the core has: a mark stays, and its file stays listed, when
// the file goes back to the base or away.
func TestMarkedFilesStayListed(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "v0\n")
	first := commit(t, dir, "one")
	put(t, dir, "a.rs", "v1\n")
	put(t, dir, "new.rs", "n\n")
	e := inbox(t, dir)
	s := e.want("v1", "ok changed:a.rs added:new.rs")
	mark(t, e, s, "a.rs", "fn a", "h1")
	mark(t, e, s, "new.rs", "fn n", "n1")
	mark(t, e, s, "a.rs", "fn b", "b1") // the other key stays
	mark(t, e, s, "a.rs", "fn a", "h2") // replaced, not added to
	m := e.marksOf("a.rs", "none.rs")
	if h := m["a.rs"]["fn a"]; len(h.Hashes) != 1 || h.Hashes[0] != "h2" || h.Base != first || m["a.rs"]["fn b"].Hashes[0] != "b1" {
		t.Errorf("%+v", m)
	}
	if j := asJSON(t, m["none.rs"]); j != "{}" {
		t.Errorf("a file without marks: %s", j)
	}
	put(t, dir, "a.rs", "v0\n")
	must(t, os.Remove(filepath.Join(dir, "new.rs")))
	s = e.want("back and gone", "ok same:a.rs same:new.rs")
	if v := e.text(s, "a.rs"); v.Old.Content != "v0\n" || v.New.Content != "v0\n" {
		t.Errorf("%+v", v)
	}
	if v := e.text(s, "new.rs"); v.Old != nil || v.New != nil || v.Token != repo.Gone {
		t.Errorf("%+v", v)
	}
	mark(t, e, s, "new.rs", "fn n") // undone
	e.want("mark taken away", "ok same:a.rs")
	// under another base the mark does not list the file
	put(t, dir, "c.rs", "c\n")
	second := commit(t, dir, "two")
	if _, err := e.Recent(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if got := says(e.scanFrom(second)); got != "ok" {
		t.Errorf("another base: %q", got)
	}
}

// Test 12: a mark is refused when the file is no longer what was drawn.
func TestStale(t *testing.T) {
	dir := newRepo(t)
	big := strings.Repeat("x", repo.MaxTextSize+100)
	for _, f := range []string{"text.rs", "big.txt", "gone.rs"} {
		put(t, dir, f, "old\n")
	}
	commit(t, dir, "one")
	put(t, dir, "text.rs", "drawn\n")
	put(t, dir, "big.txt", big)
	must(t, os.Remove(filepath.Join(dir, "gone.rs")))
	e := inbox(t, dir)
	s := e.want("drawn", "ok changed:big.txt removed:gone.rs changed:text.rs")
	tokens := map[string]string{}
	for _, f := range s.Files {
		tokens[f.Path] = e.text(s, f.Path).Token
		mark(t, e, s, f.Path, "", tokens[f.Path]) // control: nothing moved, it is saved
	}
	hashOf := func() string { f, err := e.repo.Read("big.txt"); must(t, err); return f.Hash }
	was := hashOf()
	put(t, dir, "text.rs", "moved\n")
	put(t, dir, "big.txt", big[1:]+"y")
	put(t, dir, "gone.rs", "back again\n")
	for p, tok := range tokens {
		got, err := e.SetRead(s.ID, p, tok, map[string][]string{"": {"other"}}, false)
		if err != nil || got != "stale" {
			t.Errorf("%s: %q %v", p, got, err)
		}
		if h := e.marksOf(p)[p][""].Hashes; len(h) != 1 || h[0] != tok {
			t.Errorf("%s: the mark moved to %v", p, h)
		}
	}
	if hashOf() != was {
		t.Error("control: File.Hash tells the two large files apart")
	}
}

// Test 13: the base stays when the agent commits, and after a restart.
func TestPinnedBase(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "v0\n")
	first := commit(t, dir, "one")
	put(t, dir, "a.rs", "v1\n")
	e := inbox(t, dir)
	s := e.want("before", "ok changed:a.rs")
	second := commit(t, dir, "the agent commits")
	s = e.want("after a commit", "ok changed:a.rs")
	if s.Base != first || s.Head != second || s.Ahead != 1 {
		t.Errorf("%+v", s)
	}
	if got := says(e.scanFrom(second)); got != "ok" {
		t.Errorf("control: with HEAD as the base: %q", got)
	}
	// nothing stored yet: a new run begins at HEAD
	if s := inboxIn(t, dir, e.data, true).scanFrom(""); s.Base != second {
		t.Errorf("%+v", s)
	}
	s = e.scanFrom("")
	mark(t, e, s, "a.rs", "k", "h")
	again := inboxIn(t, dir, e.data, true)
	if s = again.want("after a restart", "ok changed:a.rs"); s.Base != first {
		t.Errorf("%+v", s)
	}
	must(t, again.SetBase(context.Background(), s.Head)) // start again from here
	if s = inboxIn(t, dir, e.data, true).want("moved", "ok"); s.Base != second {
		t.Errorf("%+v", s)
	}
	// a stored commit that is gone
	st, _, err := again.marks()
	must(t, err)
	must(t, st.SetBase(strings.Repeat("12", 20)))
	lost := inboxIn(t, dir, e.data, true)
	if s = lost.scanFrom(""); s.State != NoBase || s.Reason == "" || s.Head != second {
		t.Errorf("%+v", s)
	}
	if _, err := lost.Recent(context.Background(), false); err != nil {
		t.Error(err)
	}
	must(t, lost.SetBase(context.Background(), first))
	lost.want("chosen again", "ok changed:a.rs")
}

func TestAhead(t *testing.T) {
	c := func(h string, ps ...string) gitlist.LogEntry { return gitlist.LogEntry{Hash: h, Parents: ps} }
	// b was made beside base and merged later: it is new although it is older
	log := []gitlist.LogEntry{c("m", "base", "b"), c("base", "root"), c("b", "root"), c("root")}
	for base, want := range map[string]int{"m": 0, "base": 2, "root": 3, "other": -1, "": 4} {
		if got := ahead(log, base); got != want {
			t.Errorf("%q: %d, want %d", base, got, want)
		}
	}
}

// Test 14: what is left out is counted.
func TestTooMany(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "one")
	for i := range MaxFiles + 1 {
		put(t, dir, fmt.Sprintf("d%02d/f%04d.txt", i%50, i), "x\n")
	}
	s := inbox(t, dir).scanFrom("")
	if s.State != OK || len(s.Files) != MaxFiles || s.Skipped != 1 || s.Files[0].Path != "d00/f0000.txt" {
		t.Errorf("%s %d files, %d skipped", s.State, len(s.Files), s.Skipped)
	}
}

// Test 15, seen from here: marks that cannot be read are no marks, and it is said.
func TestMarksProblem(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "v0\n")
	commit(t, dir, "one")
	put(t, dir, "a.rs", "v1\n")
	e := inbox(t, dir)
	s := e.scanFrom("")
	mark(t, e, s, "a.rs", "k", "h")
	files, _ := filepath.Glob(filepath.Join(e.data, "read", "*.json"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	must(t, os.WriteFile(files[0], []byte(`{"version":3,"files":{"a.rs":{"k":{"hashes":["h"]}}}}`), 0o600))
	if s = e.want("newer", "noBase"); s.Reason == "" {
		t.Errorf("%+v", s)
	}
	must(t, e.SetBase(context.Background(), s.Head))
	s = e.want("newer, chosen", "ok changed:a.rs")
	if s.MarksProblem == "" || len(e.marksOf("a.rs")["a.rs"]) != 0 {
		t.Errorf("%+v", s)
	}
	if got, err := e.SetRead(s.ID, "a.rs", e.text(s, "a.rs").Token, map[string][]string{"k": {"h"}}, false); err == nil {
		t.Errorf("saved into a newer file: %q", got)
	}
}

// Answers have lists and maps where the screen expects them.
func TestShapes(t *testing.T) {
	dir := newRepo(t)
	e := inboxIn(t, dir, filepath.Join(filepath.Dir(dir), "data"), false)
	if j := asJSON(t, e.scanFrom("")); !strings.Contains(j, `"files":[]`) || !strings.Contains(j, `"notes":[]`) {
		t.Error(j)
	}
	must(t, e.store.Set(dir, true))
	if v := e.answer(context.Background(), Set{}, nil, gitlist.ErrNotRepo); v.State != None {
		t.Errorf("no repository: %+v", v)
	}
	if v := e.answer(context.Background(), Set{}, nil, context.DeadlineExceeded); v.State != Failed || v.Reason == "" {
		t.Errorf("too slow: %+v", v)
	}
	if j := asJSON(t, e.scanFrom("")); !strings.Contains(j, `"files":[]`) || !strings.Contains(j, `"notes":[]`) {
		t.Error(j)
	}
	rows, err := e.Recent(context.Background(), false)
	if j := asJSON(t, rows); err != nil || j != "[]" {
		t.Error(j, err)
	}
}

// The watch tells of edits, of new files and of commits, and only of those.
func TestWatch(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, ".gitignore", "out/\n")
	put(t, dir, "a.rs", "v0\n")
	commit(t, dir, "one")
	e := inbox(t, dir)
	e.Watch(true)
	e.scanFrom("")
	time.Sleep(200 * time.Millisecond)
	if n := e.moved.Load(); n != 0 {
		t.Errorf("told %d times of nothing", n)
	}
	for _, c := range []struct {
		what string
		do   func()
	}{
		{"an edit", func() { put(t, dir, "a.rs", "v1 longer\n") }},
		{"a new file", func() { put(t, dir, "new/b.rs", "b\n") }},
		{"a commit", func() { git(t, dir, "commit", "-q", "--allow-empty", "-m", "two") }},
	} {
		n := e.moved.Load()
		c.do()
		waitFor(t, c.what, func() bool { return e.moved.Load() > n })
		time.Sleep(150 * time.Millisecond)
	}
	e.Watch(false)
	n := e.moved.Load()
	put(t, dir, "a.rs", "v2 longer still\n")
	time.Sleep(200 * time.Millisecond)
	if e.moved.Load() != n {
		t.Error("told after the watch ended")
	}
	// scanned first, watched later: what lies between may have been missed
	e.Watch(true)
	waitFor(t, "the first word", func() bool { return e.moved.Load() > n })
}

// A second scan reads no file again, and a rewritten file is seen.
func TestHashMemory(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "v0\n")
	commit(t, dir, "one")
	p := filepath.Join(dir, "a.rs")
	old := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(p, old, old))
	e := inbox(t, dir)
	e.want("first", "ok")
	if len(e.memory) != 1 {
		t.Errorf("remembered %d", len(e.memory))
	}
	// same size, same inode, a time just now: read, and not remembered
	put(t, dir, "a.rs", "v1\n")
	e.want("rewritten", "ok changed:a.rs")
	if len(e.memory) != 0 {
		t.Error("a file written just now was remembered")
	}
}

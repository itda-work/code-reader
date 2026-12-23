package changes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/readmarks"
)

// ends is the choice of the oldest and the newest of some commits.
func ends(first, last string) []string {
	if first == last {
		return []string{first}
	}
	return []string{last, first}
}

func hashes(rows []CommitRow) (out []string) {
	for _, r := range rows {
		out = append(out, r.Hash)
	}
	return out
}

// commits asks for the changes from first to last, after listing them.
func (e *env) commits(first, last string) Set {
	e.t.Helper()
	_, err := e.Recent(context.Background(), false)
	must(e.t, err)
	s, err := e.CommitChanges(context.Background(), ends(first, last))
	must(e.t, err)
	return s
}

func (e *env) wantCommits(what, first, last, want string) Set {
	e.t.Helper()
	s := e.commits(first, last)
	if got := says(s); got != want || s.Scope != Commits {
		e.t.Errorf("%s:\n got  %q\n want %q (%s)", what, got, want, s.Reason)
	}
	return s
}

// asGit holds a set of commits against git diff-tree: names, modes and objects.
func asGit(t *testing.T, dir string, s Set, files map[string]File) {
	t.Helper()
	base := s.Base
	if base == "" {
		base = git(t, dir, "hash-object", "-t", "tree", "/dev/null")
	}
	var want, got []string
	out := git(t, dir, "diff-tree", "-r", "-z", "--raw", "--no-renames", "--relative", base, s.Head)
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for ; len(f) > 1; f = f[2:] {
		// :<mode> <mode> <object> <object> <letter>
		h := strings.Fields(f[0][1:])
		for i := range 2 {
			if h[i] == "160000" { // another repository is not a file of this one
				h[i], h[i+2] = "000000", strings.Repeat("0", len(h[i+2]))
			}
		}
		if h[2] != h[3] || h[0] != h[1] {
			want = append(want, strings.Join(append(h[:4], f[1]), " "))
		}
	}
	say := func(p string, was, is gitlist.Entry) {
		for _, e := range []*gitlist.Entry{&was, &is} {
			if e.ID == "" {
				*e = gitlist.Entry{Mode: "000000", ID: strings.Repeat("0", len(s.Head))}
			}
		}
		got = append(got, strings.Join([]string{was.Mode, is.Mode, was.ID, is.ID, p}, " "))
	}
	for _, f := range files {
		if f.OldPath != "" {
			say(f.OldPath, f.old, gitlist.Entry{})
			say(f.Path, gitlist.Entry{}, f.new)
			continue
		}
		say(f.Path, f.old, f.new)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%.7s..%.7s\n got  %q\n want %q", s.Base, s.Head, got, want)
	}
}

// Test 3: the named cases.
func TestCommitCases(t *testing.T) {
	dir := newRepo(t)
	for _, f := range []string{"a.rs", "both.sh", "mode.sh", "move.txt", "gone.rs", "sub/b.rs", "file", "go.sum", "ends.txt"} {
		put(t, dir, f, f+"\n")
	}
	must(t, os.Symlink("a.rs", filepath.Join(dir, "link")))
	root := commit(t, dir, "root")
	e := inbox(t, dir)
	s := e.wantCommits("root", root, root, "ok added:a.rs added:both.sh added:ends.txt added:file added:go.sum/lock added:gone.rs added:link added:mode.sh added:move.txt added:sub/b.rs")
	if s.Base != "" || s.Head != root {
		t.Errorf("%+v", s)
	}
	asGit(t, dir, s, e.files)
	if v := e.text(s, "a.rs"); v.Old != nil || v.New.Content != "a.rs\n" || len(v.Token) != 64 {
		t.Errorf("%+v", v)
	}

	put(t, dir, "a.rs", "two\n")
	put(t, dir, "both.sh", "two\n")
	put(t, dir, "go.sum", "two\n")
	put(t, dir, "new.sh", "new\n")
	put(t, dir, "ends.txt", "ends.txt\r\n")
	for _, f := range []string{"both.sh", "mode.sh", "new.sh"} {
		must(t, os.Chmod(filepath.Join(dir, f), 0o755))
	}
	must(t, os.Rename(filepath.Join(dir, "move.txt"), filepath.Join(dir, "sub/move.txt")))
	for _, f := range []string{"gone.rs", "link", "file"} {
		must(t, os.Remove(filepath.Join(dir, f)))
	}
	must(t, os.Symlink("sub", filepath.Join(dir, "link")))
	must(t, os.Symlink("../outside", filepath.Join(dir, "file")))
	two := commit(t, dir, "two")
	// the folder moves on; what a commit changed does not
	put(t, dir, "a.rs", "not committed\n")
	must(t, os.Remove(filepath.Join(dir, "both.sh")))
	s = e.wantCommits("two", two, two, "ok changed:a.rs changed:both.sh changed:ends.txt type:file changed:go.sum/lock removed:gone.rs changed:link mode:mode.sh added:new.sh renamed:sub/move.txt<move.txt/renamed")
	asGit(t, dir, s, e.files)
	if s.Base != root || !slices.Equal(s.Notes, []string{"실행 권한도 바뀐 파일: both.sh", "실행할 수 있는 새 파일: new.sh"}) {
		t.Errorf("%+v", s)
	}
	for p, want := range map[string][4]string{ // old, new, old link, new link
		"a.rs": {"a.rs\n", "two\n"}, "gone.rs": {"gone.rs\n", ""}, "sub/move.txt": {"move.txt\n", "move.txt\n"},
		"link": {"", "", "a.rs", "sub"}, "file": {"file\n", "", "", "../outside"},
	} {
		v := e.text(s, p)
		var got [4]string
		if v.Old != nil {
			got[0] = v.Old.Content
		}
		if v.New != nil {
			got[1] = v.New.Content
		}
		got[2], got[3] = v.OldLink, v.NewLink
		if v.State != OK || got != want {
			t.Errorf("%s: %q %+v", p, got, v)
		}
	}
	if v := e.text(s, "sub/move.txt"); v.Old.Path != "move.txt" {
		t.Errorf("%+v", v.Old)
	}

	in := inbox(t, filepath.Join(dir, "sub"))
	s = in.wantCommits("a subfolder", two, two, "ok added:move.txt")
	if !noted(s, "연 폴더 안의") {
		t.Errorf("%q", s.Notes)
	}
	asGit(t, filepath.Join(dir, "sub"), s, in.files)
	s = in.wantCommits("a subfolder, root", root, root, "ok added:b.rs")
	asGit(t, filepath.Join(dir, "sub"), s, in.files)
}

// Test 3: one commit, several, a merge, and commits that do not follow each other.
func TestCommitRanges(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n")
	one := commit(t, dir, "one")
	git(t, dir, "checkout", "-q", "-b", "side")
	put(t, dir, "side.rs", "s\n")
	side := commit(t, dir, "side")
	git(t, dir, "checkout", "-q", "main")
	put(t, dir, "a.rs", "2\n")
	two := commit(t, dir, "two")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "side")
	merge := git(t, dir, "rev-parse", "HEAD")
	put(t, dir, "a.rs", "3\n")
	three := commit(t, dir, "three")
	e := inbox(t, dir)
	const merged = "병합 커밋"
	for _, c := range []struct {
		what, first, last, want, base string
		note                          bool
	}{
		{"one", two, two, "ok changed:a.rs", one, false},
		{"the merge, against its first parent", merge, merge, "ok added:side.rs", two, true},
		{"a range over the merge has the side", two, three, "ok changed:a.rs added:side.rs", one, false},
		{"from the merge", merge, three, "ok changed:a.rs added:side.rs", two, true},
		{"from the side", side, merge, "ok changed:a.rs added:side.rs", one, false},
		{"from the root", one, three, "ok added:a.rs added:side.rs", "", false},
	} {
		s := e.wantCommits(c.what, c.first, c.last, c.want)
		if s.Base != c.base || s.Head != c.last || noted(s, merged) != c.note {
			t.Errorf("%s: %+v", c.what, s)
		}
		asGit(t, dir, s, e.files)
	}
	for _, c := range [][2]string{{two, side}, {side, two}, {three, two}} {
		if s := e.commits(c[0], c[1]); s.State != Failed || !strings.Contains(s.Reason, "이어져 있지 않습니다") || !strings.Contains(s.Reason, "개가 들어 있지 않습니다") || len(s.Files) != 0 {
			t.Errorf("not in line: %+v", s)
		}
	}
}

// The list mixes the commits of branches. What was chosen and is not shown is
// refused, what is shown and was not chosen is told.
func TestChosenAcrossBranches(t *testing.T) {
	dir := newRepo(t)
	at := 1_700_000_000
	next := func(file string) string {
		at += 100
		put(t, dir, file, fmt.Sprintln(at))
		git(t, dir, "add", "-A")
		when := fmt.Sprintf("%d +0000", at)
		t.Setenv("GIT_AUTHOR_DATE", when)
		t.Setenv("GIT_COMMITTER_DATE", when)
		git(t, dir, "commit", "-q", "-m", file)
		return git(t, dir, "rev-parse", "HEAD")
	}
	old := next("old.rs")
	base := next("base.rs")
	git(t, dir, "checkout", "-q", "-b", "side")
	s1 := next("side.rs")
	git(t, dir, "checkout", "-q", "main")
	hidden := next("main.rs")
	git(t, dir, "checkout", "-q", "side")
	s2 := next("side.rs")
	git(t, dir, "checkout", "-q", "main")
	at += 100
	when := fmt.Sprintf("%d +0000", at)
	t.Setenv("GIT_AUTHOR_DATE", when)
	t.Setenv("GIT_COMMITTER_DATE", when)
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "side")
	merge := git(t, dir, "rev-parse", "HEAD")

	e := inbox(t, dir)
	rows, err := e.Recent(t.Context(), false)
	must(t, err)
	if got, want := hashes(rows), []string{merge, s2, hidden, s1, base, old}; !slices.Equal(got, want) {
		t.Fatalf("control: the list does not mix the branches: %q, want %q", got, want)
	}
	const extra = "고르지 않은 커밋"
	for _, c := range []struct {
		what         string
		commits      []string
		want, reason string // the part of the reason or of a note; "" for none
	}{
		{"one of another branch between", []string{s2, hidden, s1}, "failed", "1개"},
		{"the newest of another branch", []string{hidden, s1}, "failed", "1개"},
		{"the wrong way round", []string{s1, s2}, "failed", "2개"},
		{"both branches and the merge", []string{merge, s2, hidden, s1}, "ok added:main.rs added:side.rs", ""},
		{"all", hashes(rows), "ok added:base.rs added:main.rs added:old.rs added:side.rs", ""},
		{"the merge alone", []string{merge}, "ok added:side.rs", extra + " 2개"},
		{"main without the side", []string{merge, hidden}, "ok added:main.rs added:side.rs", extra + " 2개"},
		{"one branch", []string{s2, s1}, "ok added:side.rs", ""},
	} {
		s, err := e.CommitChanges(t.Context(), c.commits)
		must(t, err)
		if got := says(s); got != c.want || s.State == Failed && !strings.Contains(s.Reason, c.reason) {
			t.Errorf("%s: %q %s", c.what, got, s.Reason)
		}
		if s.State == OK && (c.reason != "" && !noted(s, c.reason) || c.reason == "" && noted(s, extra)) {
			t.Errorf("%s: notes %q", c.what, s.Notes)
		}
	}
	for what, list := range map[string][]string{
		"nothing": nil, "one that was not offered": {s2, strings.Repeat("0", 40), s1}, "more than were offered": append(hashes(rows), base),
	} {
		if s, err := e.CommitChanges(t.Context(), list); !errors.Is(err, ErrNotOffered) {
			t.Errorf("%s: %+v %v", what, s, err)
		}
	}
}

// A side branch that began before the list does: how many commits came with it
// is not known, and that is said.
func TestChosenPastTheList(t *testing.T) {
	a, b, c, m := "a", "b", "c", "m"
	rows := map[string]row{m: {parents: []string{b, c}}, b: {parents: []string{a}}, a: {parents: []string{"unlisted"}}, c: {parents: []string{"older"}}}
	if out, extra, beyond := span(rows, []string{m, b}); out != 0 || extra != 1 || !beyond {
		t.Error(out, extra, beyond)
	}
	if out, extra, beyond := span(rows, []string{b, a}); out != 0 || extra != 0 || beyond { // what is before the oldest is not shown
		t.Error("control:", out, extra, beyond)
	}
	rows[c] = row{cut: true}
	if _, _, beyond := span(rows, []string{m, b}); !beyond {
		t.Error("a side whose history was cut")
	}
}

// Test 1: only commits that Recent gave, in this run and since trust was given.
func TestCommitDoor(t *testing.T) {
	ctx := context.Background()
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n")
	one := commit(t, dir, "one")
	put(t, dir, "a.rs", "2\n")
	two := commit(t, dir, "two")
	e := inbox(t, dir)
	refused := func(what string, names ...string) {
		t.Helper()
		for _, x := range names {
			for _, c := range [][2]string{{x, x}, {one, x}, {x, two}} {
				if s, err := e.CommitChanges(ctx, ends(c[0], c[1])); !errors.Is(err, ErrNotOffered) {
					t.Errorf("%s, %.12q to %.12q: %+v %v", what, c[0], c[1], s, err)
				}
			}
		}
	}
	e.scanFrom("") // gives HEAD as a base, not as something to read
	refused("nothing listed", one, two)
	e.commits(one, two)
	refused("listed", "", "HEAD", "main", two[:12], strings.Repeat("0", 40), git(t, dir, "rev-parse", "HEAD^{tree}"), "--all")

	s := e.commits(two, two)
	if v, err := e.Text(ctx, s.ID, "b.rs"); !errors.Is(err, ErrNotInSet) || v.New != nil {
		t.Errorf("%+v %v", v, err)
	}
	work := e.scanFrom("")
	if v := e.text(s, "a.rs"); v.State != Old || v.New != nil {
		t.Errorf("a set that is not the last one: %+v", v)
	}
	s = e.commits(two, two)
	if v := e.text(work, "a.rs"); v.State != Old {
		t.Errorf("the scan before it: %+v", v)
	}

	started := slowGit(t, "cat-file")
	got := make(chan Sides, 1)
	go func() { v, _ := e.Text(ctx, s.ID, "a.rs"); got <- v }()
	waitFor(t, "cat-file", func() bool { _, err := os.Stat(started); return err == nil })
	must(t, e.store.Set(dir, false))
	if v := <-got; v.State != Untrusted || v.Old != nil || v.New != nil {
		t.Errorf("trust taken back while git ran: %+v", v)
	}
	n := gitlist.HistoryStarts()
	if s, err := e.CommitChanges(ctx, []string{two}); err != nil || s.State != Untrusted || s.Scope != Commits || len(s.Files) != 0 || s.Head != "" {
		t.Errorf("without trust: %+v %v", s, err)
	}
	if got := gitlist.HistoryStarts(); got != n {
		t.Errorf("git started %d times without trust", got-n)
	}
	e.Drop()
	must(t, e.store.Set(dir, true))
	refused("trusted again, not listed", one, two)
}

// Only two lengths of the list can be asked for.
func TestRecentMore(t *testing.T) {
	dir := newRepo(t)
	var in strings.Builder
	for i := range 1005 {
		fmt.Fprintf(&in, "commit refs/heads/main\ncommitter Fixture <fixture@example.com> %d +0000\ndata 1\nx\n", 1000+i)
	}
	p := filepath.Join(filepath.Dir(dir), "import")
	must(t, os.WriteFile(p, []byte(in.String()), 0o644))
	if out, err := tryGit(dir, "-c", "alias.load=!git fast-import --quiet < '"+p+"'", "load"); err != nil {
		t.Fatal(out)
	}
	e := inbox(t, dir)
	few, err := e.Recent(context.Background(), false)
	must(t, err)
	many, err := e.Recent(context.Background(), true)
	must(t, err)
	if len(few) != 100 || len(many) != 1000 || few[99].Hash != many[99].Hash {
		t.Errorf("%d %d", len(few), len(many))
	}
	if s, err := e.CommitChanges(context.Background(), hashes(many)); err != nil || s.State != OK {
		t.Errorf("the whole list: %+v %v", s, err)
	}
}

// Test 3: where the history was cut nothing is claimed.
func TestCommitsOfShallowClone(t *testing.T) {
	src := newRepo(t)
	var all []string
	for i := range 4 {
		put(t, src, "a.rs", fmt.Sprintln(i))
		put(t, src, fmt.Sprintf("f%d.rs", i), "x\n")
		all = append(all, commit(t, src, fmt.Sprint(i)))
	}
	dir := filepath.Join(filepath.Dir(src), "clone")
	git(t, src, "clone", "-q", "--depth=2", "file://"+src, dir)
	if out := git(t, dir, "show", "--format=", "--name-status", all[2]); !strings.Contains(out, "A\ta.rs") {
		t.Errorf("control: plain git does not call every file new: %s", out)
	}
	e := inbox(t, dir)
	e.wantCommits("whole", all[3], all[3], "ok changed:a.rs added:f3.rs")
	for _, last := range all[2:] {
		if s := e.commits(all[2], last); s.State != Failed || !strings.Contains(s.Reason, "얕은 복제") || len(s.Files) != 0 {
			t.Errorf("where it was cut: %+v", s)
		}
	}
	// the list is from before the rest came; it must not turn into "all is new"
	git(t, dir, "fetch", "-q", "--unshallow")
	if s, err := e.CommitChanges(context.Background(), []string{all[2]}); err != nil || s.State != Failed {
		t.Errorf("an old list: %+v %v", s, err)
	}
	e.wantCommits("listed again", all[2], all[2], "ok changed:a.rs added:f2.rs")
}

// Test 3: another repository inside is not looked into.
func TestCommitSubmodules(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "a\n")
	put(t, dir, "becomes", "a file\n")
	one := commit(t, dir, "one")
	link := func(hash, path string) {
		git(t, dir, "update-index", "--add", "--replace", "--cacheinfo", "160000,"+hash+","+path)
	}
	next := func(msg string) string {
		git(t, dir, "commit", "-q", "-m", msg)
		return git(t, dir, "rev-parse", "HEAD")
	}
	link(one, "sub")
	link(one, "still")
	link(one, "becomes")
	two := next("two")
	link(two, "sub")
	git(t, dir, "update-index", "--add", "--replace", "--cacheinfo", "100644,"+git(t, dir, "rev-parse", "HEAD:a.rs")+",becomes")
	three := next("three")
	e := inbox(t, dir)
	s := e.wantCommits("added", two, two, "ok removed:becomes")
	asGit(t, dir, s, e.files)
	if !noted(s, "하위 저장소 3개") {
		t.Errorf("%q", s.Notes)
	}
	s = e.wantCommits("moved", three, three, "ok added:becomes")
	asGit(t, dir, s, e.files)
	if !noted(s, "하위 저장소 2개") {
		t.Errorf("%q", s.Notes)
	}
}

// Test 3, at random: every range of a made-up history, held against git.
func TestCommitsAsGit(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 2))
	dir := newRepo(t)
	names := []string{"a", "b.rs", "d/a", "d/b", "d/e/f", "x y", "한글.txt", "d.txt"}
	step := func() {
		for range 1 + r.IntN(4) {
			n := names[r.IntN(len(names))]
			p := filepath.Join(dir, n)
			os.MkdirAll(filepath.Dir(p), 0o755)
			switch r.IntN(6) {
			case 0:
				os.Remove(p)
			case 1:
				os.Remove(p)
				must(t, os.Symlink(fmt.Sprint(r.IntN(2)), p))
			case 2:
				if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
					must(t, os.Chmod(p, fi.Mode()^0o111))
				}
			case 3:
				to := filepath.Join(dir, names[r.IntN(len(names))])
				os.MkdirAll(filepath.Dir(to), 0o755)
				os.Rename(p, to)
			default:
				os.Remove(p)
				put(t, dir, n, fmt.Sprintln(r.IntN(4)))
			}
		}
	}
	for i := range 14 {
		step()
		commit(t, dir, fmt.Sprint(i))
		if i%5 == 3 {
			git(t, dir, "checkout", "-q", "-b", fmt.Sprint("side", i), "HEAD~2")
			put(t, dir, fmt.Sprint("side", i), "s\n")
			commit(t, dir, "side")
			git(t, dir, "checkout", "-q", "main")
			git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", fmt.Sprint("side", i))
		}
	}
	e := inbox(t, dir)
	rows, err := e.Recent(context.Background(), false)
	must(t, err)
	kinds, apart := map[Kind]int{}, 0
	for i, last := range rows {
		for _, first := range rows[i:] {
			s, err := e.CommitChanges(context.Background(), ends(first.Hash, last.Hash))
			must(t, err)
			_, err = tryGit(dir, "merge-base", "--is-ancestor", first.Hash, last.Hash)
			if (s.State == OK) != (err == nil) {
				t.Errorf("%.7s to %.7s: %s %s, git says %v", first.Hash, last.Hash, s.State, s.Reason, err)
			}
			if s.State != OK {
				apart++
				continue
			}
			asGit(t, dir, s, e.files)
			for _, f := range s.Files {
				kinds[f.Kind]++
			}
		}
	}
	if len(rows) < 18 || apart == 0 || len(kinds) != 6 {
		t.Errorf("control: %d commits, %d not in line, %v", len(rows), apart, kinds)
	}
}

// Test 2: reading commits runs nothing the repository names.
func TestCommitTraps(t *testing.T) {
	dir, ran := traps(t)
	git(t, dir, "config", "--unset", "filter.p.process") // it only ends git
	commit(t, dir, "second")
	ran()
	e := inbox(t, dir)
	rows, err := e.Recent(context.Background(), true)
	must(t, err)
	for _, first := range rows {
		s, err := e.CommitChanges(context.Background(), ends(first.Hash, rows[0].Hash))
		must(t, err)
		if s.State != OK || len(s.Files) < 5 {
			t.Errorf("%+v", s)
		}
		for _, f := range s.Files {
			v := e.text(s, f.Path)
			if v.State != OK {
				t.Errorf("%s: %+v", f.Path, v)
			}
			mark(t, e, s, f.Path, "", v.Token)
		}
	}
	if got := ran(); len(got) != 0 {
		t.Errorf("the repository's programs ran: %v", got)
	}
	tryGit(dir, "show", "HEAD")
	if got := ran(); !contains(got, "external") && !contains(got, "textconv") {
		t.Errorf("control: git show ran %v", got)
	}
}

// Objects that are not here: an old side is said to be missing, a new one fails,
// and nothing is fetched.
func TestCommitsWithoutObjects(t *testing.T) {
	src := newRepo(t)
	put(t, src, "a.rs", "1\n")
	commit(t, src, "one")
	put(t, src, "a.rs", "2\n")
	two := commit(t, src, "two")
	git(t, src, "config", "uploadpack.allowFilter", "true")
	dir := filepath.Join(filepath.Dir(src), "clone")
	git(t, src, "clone", "-q", "--filter=blob:none", "file://"+src, dir) // checked out: has the new one
	mark := dir + "-mark"
	git(t, dir, "config", "remote.origin.url", "ext::touch "+mark)
	git(t, dir, "config", "protocol.ext.allow", "always")
	e := inbox(t, dir)
	s := e.wantCommits("two", two, two, "ok changed:a.rs")
	if v := e.text(s, "a.rs"); v.State != MissingOld || v.Reason == "" || v.Old != nil || v.New.Content != "2\n" {
		t.Errorf("%+v", v)
	}
	s = e.wantCommits("one", s.Base, s.Base, "ok added:a.rs")
	if v := e.text(s, "a.rs"); v.State != Failed || v.Reason == "" || v.New != nil {
		t.Errorf("%+v", v)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the remote's command ran")
	}
	tryGit(dir, "show", s.Head)
	if _, err := os.Stat(mark); err != nil {
		t.Error("control: plain git did not run the remote's command")
	}
}

// Test 4, the part the core has: the token of a file is of both sides.
func TestCommitTokens(t *testing.T) {
	dir := newRepo(t)
	var all []string
	for _, body := range []string{"A", "B", "C", "B", "A", "B"} {
		put(t, dir, "f.bin", body+"\x00")
		all = append(all, commit(t, dir, body))
	}
	must(t, os.Rename(filepath.Join(dir, "f.bin"), filepath.Join(dir, "g.bin")))
	moved := commit(t, dir, "moved")
	must(t, os.Chmod(filepath.Join(dir, "g.bin"), 0o755))
	mode := commit(t, dir, "mode")
	must(t, os.Remove(filepath.Join(dir, "g.bin")))
	put(t, dir, "h.bin", "B\x00")
	commit(t, dir, "another name")
	must(t, os.Rename(filepath.Join(dir, "h.bin"), filepath.Join(dir, "g.bin")))
	from := commit(t, dir, "moved from there")
	e := inbox(t, dir)
	token := func(first, last, path string) string { t.Helper(); return e.text(e.commits(first, last), path).Token }
	ab, cb, ba, ab2 := token(all[1], all[1], "f.bin"), token(all[3], all[3], "f.bin"), token(all[4], all[4], "f.bin"), token(all[5], all[5], "f.bin")
	s := e.commits(all[1], all[1])
	mark(t, e, s, "f.bin", "", ab)
	became := e.files["f.bin"].new
	read := func(first, last, path, tok string) bool {
		t.Helper()
		e.commits(first, last)
		return slices.Contains(e.marksOf(path)[path][""].Hashes, tok)
	}
	if read(all[3], all[3], "f.bin", cb) || e.files["f.bin"].new != became {
		t.Error("another change to the same content is read; or it is not the same content (control)")
	}
	if read(all[4], all[4], "f.bin", ba) {
		t.Error("the way back is read")
	}
	if ab2 != ab || !read(all[5], all[5], "f.bin", ab2) {
		t.Error("the same change in another commit is another one")
	}
	if tok := token(all[1], all[3], "f.bin"); tok != ab || !read(all[1], all[3], "f.bin", tok) {
		t.Error("the same change seen over several commits is another one")
	}
	seen := map[string]bool{ab: true, cb: true, ba: true}
	for _, tok := range []string{token(all[0], all[0], "f.bin"), token(moved, moved, "g.bin"), token(mode, mode, "g.bin"), token(moved, mode, "g.bin"), token(from, from, "g.bin")} {
		if seen[tok] {
			t.Error("two changes with one token")
		}
		seen[tok] = true
	}
	s = e.commits(all[1], all[1])
	if got, err := e.SetRead(s.ID, "f.bin", cb, map[string][]string{"": {cb}}, false); got != "stale" || err != nil {
		t.Errorf("the token of another change: %q %v", got, err)
	}
	// a mark holds what was read in many commits, more than one call may bring in the work tree
	long := make([]string, 1500)
	for i := range long {
		long[i] = fmt.Sprint("h", i)
	}
	mark(t, e, s, "f.bin", "k", long...)
	if h := e.marksOf("f.bin")["f.bin"]["k"].Hashes; len(h) != 1000 || h[0] != "h500" || h[999] != "h1499" {
		t.Errorf("%d kept, %v", len(h), h[:1])
	}
	if _, err := e.SetRead(s.ID, "f.bin", ab, map[string][]string{"k": append(long, long...)}, false); !errors.Is(err, ErrBadMark) {
		t.Errorf("without end: %v", err)
	}
}

// A declaration that only moved has the same hashes on both sides, so the screen
// puts the file's token into its mark. It must name both texts, whichever way
// it is seen, and hold as a mark.
func TestCommitTokensOfMoves(t *testing.T) {
	dir := newRepo(t)
	var all []string
	for _, body := range []string{"a = 1\nmain()\n", "main()\na = 1\n", "a = 1\nmain()\n", "# x\nmain()\na = 1\n", "main()\na = 1\n"} {
		put(t, dir, "a.py", body)
		all = append(all, commit(t, dir, "x"))
	}
	e := inbox(t, dir)
	seen := map[string]int{}
	for i, c := range all[1:] {
		s := e.commits(c, c)
		v := e.text(s, "a.py")
		if was, ok := seen[v.Token]; ok || v.Token == v.New.Hash || v.Token == v.Old.Hash {
			t.Errorf("the change %d has the token of %d", i, was)
		}
		seen[v.Token] = i
		if n := len(e.marksOf("a.py")["a.py"]["top"].Hashes); n != 0 {
			t.Errorf("%d: read already", i)
		}
		if i == 0 {
			mark(t, e, s, "a.py", "top", v.Token)
			if got := e.marksOf("a.py")["a.py"]["top"].Hashes; !slices.Equal(got, []string{v.Token}) {
				t.Errorf("control: %q", got)
			}
			mark(t, e, s, "a.py", "top")
		}
	}
	// there, back and there again, seen as one, is the first of them
	if i, ok := seen[e.text(e.commits(all[1], all[4]), "a.py").Token]; !ok || i != 0 {
		t.Error("the same change over several commits has another token")
	}
}

// Test 5: reading commits and reading the work tree do not touch each other.
func TestCommitsStayApart(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n")
	one := commit(t, dir, "one")
	put(t, dir, "a.rs", "2\n")
	e := inbox(t, dir)
	e.want("pins the base", "ok changed:a.rs")
	two := commit(t, dir, "two")
	put(t, dir, "a.rs", "3\n")

	// commits first: they store no base
	s := e.commits(two, two)
	mark(t, e, s, "a.rs", "fn a", "c1")
	st, _, err := e.marks()
	must(t, err)
	if m := st.Load(); m.Base != nil || len(m.Files) != 0 || m.Problem != "" || m.Commits["a.rs"]["fn a"].Hashes[0] != "c1" {
		t.Errorf("%+v", m)
	}
	s = e.want("the pinned base holds", "ok changed:a.rs")
	if s.Base != one || s.Scope != Work || len(e.marksOf("a.rs")["a.rs"]) != 0 {
		t.Errorf("%+v %v", s, e.marksOf("a.rs"))
	}
	if again := inboxIn(t, dir, e.data, true).scanFrom(""); again.Base != two {
		t.Errorf("a mark of a commit stored a base: %+v", again)
	}
	mark(t, e, s, "a.rs", "fn a", "w1")
	before := st.Load()

	s = e.commits(one, two)
	if m := e.marksOf("a.rs")["a.rs"]["fn a"]; len(m.Hashes) != 1 || m.Hashes[0] != "c1" || m.Base != "" {
		t.Errorf("%+v", m)
	}
	mark(t, e, s, "a.rs", "fn a", "c1", "c2")
	mark(t, e, s, "a.rs", "fn b", "c3")
	mark(t, e, s, "a.rs", "fn b")
	after := st.Load()
	if *after.Base != one || !maps.EqualFunc(after.Files["a.rs"], before.Files["a.rs"], func(a, b readmarks.Mark) bool { return asJSON(t, a) == asJSON(t, b) }) {
		t.Errorf("marks of commits moved those of the work tree: %+v %+v", before, after)
	}
	if len(after.Commits["a.rs"]) != 1 || len(after.Commits["a.rs"]["fn a"].Hashes) != 2 {
		t.Errorf("%+v", after.Commits)
	}
	s = e.want("the work tree again", "ok changed:a.rs")
	if s.Base != one || e.marksOf("a.rs")["a.rs"]["fn a"].Hashes[0] != "w1" {
		t.Errorf("%+v", s)
	}
	mark(t, e, s, "a.rs", "fn a", "w2")
	if m := st.Load().Commits["a.rs"]["fn a"]; len(m.Hashes) != 2 {
		t.Errorf("a mark of the work tree moved those of commits: %+v", m)
	}
	next := inboxIn(t, dir, e.data, true)
	next.commits(two, two)
	if m := next.marksOf("a.rs")["a.rs"]["fn a"]; len(m.Hashes) != 2 {
		t.Errorf("the next start: %+v", m)
	}
}

// While commits are read the watch goes on with the files of the folder.
func TestCommitsLeaveTheWatch(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.rs", "1\n")
	one := commit(t, dir, "one")
	put(t, dir, "a.rs", "2\n")
	e := inbox(t, dir)
	s := e.scanFrom("")
	mark(t, e, s, "a.rs", "k", "h")
	was := e.listed
	e.commits(one, one)
	if len(was) != 1 || !maps.Equal(e.listed, was) || e.tree.commit != one {
		t.Errorf("%v %v", was, e.listed)
	}
}

// Names that cannot be in the folder count only when they changed.
func TestCommitOddNames(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.txt", "a\n")
	one := commit(t, dir, "one")
	raw, _ := treeObject(".git/config", git(t, dir, "rev-parse", "HEAD:a.txt"))
	p := filepath.Join(filepath.Dir(dir), "rawtree")
	must(t, os.WriteFile(p, raw, 0o644))
	tree := git(t, dir, "hash-object", "-t", "tree", "-w", "--literally", p)
	two := git(t, dir, "commit-tree", "-m", "two", "-p", one, tree)
	three := git(t, dir, "commit-tree", "-m", "three", "-p", two, tree)
	git(t, dir, "update-ref", "HEAD", three)
	e := inbox(t, dir)
	if s := e.wantCommits("it came", two, two, "ok removed:a.txt"); s.Skipped != 1 || !noted(s, "둘 수 없는 이름의 바뀐 파일 1개") {
		t.Errorf("%+v", s)
	}
	if s := e.wantCommits("it stayed", three, three, "ok"); s.Skipped != 0 || len(s.Notes) != 0 {
		t.Errorf("%+v", s)
	}
}

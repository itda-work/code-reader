package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/itda-work/code-reader/internal/gitlist"
)

// The app's git call is `git ls-files -z --cached --others --exclude-standard`
// with gitlist.HardeningArgs in front. These tests build repositories whose
// own config tries to run a command, show that a plain git call with the same
// subcommand really runs it (positive control), and then show that opening
// the repository through the core does not.

// markerHook writes a shell script that appends a line to marker. The script is
// run as `sh <script>`, so it needs no execute bit.
func markerHook(t *testing.T, dir, marker, tag string) string {
	t.Helper()
	p := filepath.Join(dir, tag+".sh")
	if err := os.WriteFile(p, fmt.Appendf(nil, "echo %s >> '%s'\n", tag, marker), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func markerLines(t *testing.T, marker string) int {
	t.Helper()
	b, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

// plainLsFiles is the same subcommand as the app's, without hardening and
// with the inherited environment (as a naive implementation would run it).
func plainLsFiles(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = dir
	cmd.Env = gitEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plain ls-files: %v %s", err, out)
	}
}

func TestAdversarialFsmonitor(t *testing.T) {
	dir := newGitRepo(t, map[string]string{"a.rs": "fn a() {}\n"})
	write(t, dir, "untracked.rs", []byte("x\n"))
	aux := t.TempDir()
	marker := filepath.Join(aux, "marker")
	hook := markerHook(t, aux, marker, "fsmonitor")
	git(t, dir, "config", "core.fsmonitor", "sh "+hook)

	plainLsFiles(t, dir)
	n := markerLines(t, marker)
	if n == 0 {
		t.Fatal("positive control failed: plain git ls-files did not run core.fsmonitor, so this test proves nothing")
	}
	t.Logf("positive control: plain git ls-files ran core.fsmonitor (%d line)", n)

	r := open(t, dir)
	for i := 0; i < 3; i++ {
		l, err := r.Files(context.Background())
		if err != nil || l.Source != "git" || len(l.Files) != 2 {
			t.Fatalf("listing: %+v %v", l, err)
		}
	}
	if got := markerLines(t, marker); got != n {
		t.Fatalf("core listing ran core.fsmonitor: marker went from %d to %d lines", n, got)
	}
}

// Hooks are the other way repository config names commands. ls-files never
// writes the index, so post-index-change (the only hook an index write runs)
// is not reached even by a plain call. The fixture is proven live with
// `git add` of changed content, which always writes the index. (`git status`
// only rewrites the index when its stat refresh finds something to record,
// which depends on timestamps, and made this control flaky.)
func TestAdversarialHooks(t *testing.T) {
	dir := newGitRepo(t, map[string]string{"a.rs": "fn a() {}\n"})
	aux := t.TempDir()
	marker := filepath.Join(aux, "marker")
	hooks := filepath.Join(aux, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Appendf(nil, "#!/bin/sh\necho post-index-change >> '%s'\n", marker)
	if err := os.WriteFile(filepath.Join(hooks, "post-index-change"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "config", "core.hooksPath", hooks)
	// a work tree change, so that the hardened listing has something to see
	write(t, dir, "a.rs", []byte("fn a() { 1 }\n"))

	plainLsFiles(t, dir)
	afterLs := markerLines(t, marker)
	t.Logf("plain git ls-files ran post-index-change %d times (expected 0: ls-files does not write the index)", afterLs)

	r := open(t, dir)
	if _, err := r.Files(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := markerLines(t, marker); got != afterLs {
		t.Fatalf("core listing ran a hook: %d -> %d", afterLs, got)
	}

	// positive control for the fixture itself: changed content always rewrites the index
	git(t, dir, "add", "a.rs")
	if markerLines(t, marker) == afterLs {
		t.Fatal("fixture is dead: git add did not run post-index-change either")
	}
}

// treeHash hashes every entry under dir, .git included: path, type, mode, size,
// content (or link target). Modification times are included for files so
// that a rewrite with identical bytes is still caught.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%s %v %d", rel, info.Mode(), info.Size())
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			line += " -> " + target
		case info.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			line += " " + hex.EncodeToString(sum[:]) + " " + info.ModTime().String()
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func TestReadOnly(t *testing.T) {
	dir := newGitRepo(t, map[string]string{
		"src/lib.rs": "pub fn f() {}\n", "py/app.py": "def g():\n    pass\n", "README.md": "# r\n",
	})
	write(t, dir, "untracked.txt", []byte("u\n"))
	write(t, dir, "src/lib.rs", []byte("pub fn f() { 2 }\n")) // dirty work tree: stale index
	git(t, dir, "config", "core.untrackedCache", "true")
	git(t, dir, "config", "core.fsmonitor", "true") // built-in daemon setting, also pinned off
	before := treeHash(t, dir)

	r := open(t, dir)
	l, err := r.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range l.Files {
		if _, err := r.Read(p); err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if _, err := r.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()
	if after := treeHash(t, dir); after != before {
		t.Fatalf("repository changed (.git included): %s -> %s", before, after)
	}
}

// core.worktree in the repository's config points git at another folder.
// A plain call lists that folder's files; the core must list only the work
// tree that contains the opened folder.
func TestAdversarialWorktreeConfig(t *testing.T) {
	dir := newGitRepo(t, map[string]string{"inside.rs": "fn i() {}\n"})
	other := t.TempDir()
	write(t, other, "outside-secret.txt", []byte("x\n"))
	git(t, dir, "config", "core.worktree", other)

	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "outside-secret.txt") {
		t.Fatalf("positive control failed: plain ls-files did not follow core.worktree: %q", out)
	}
	t.Logf("positive control: plain git ls-files listed %q", strings.ReplaceAll(string(out), "\x00", " "))

	// the core names the repository with GIT_DIR and GIT_WORK_TREE
	r := open(t, dir)
	l, err := r.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(l.Files, "outside-secret.txt") {
		t.Fatalf("core listing shows a file outside the opened folder: %v", l.Files)
	}
	if l.Source != "git" || !slices.Equal(l.Files, []string{"inside.rs"}) {
		t.Fatalf("core listing: %+v", l)
	}

	// a subfolder of that repository, opened on its own
	write(t, dir, "sub/deep.rs", []byte("x\n"))
	sub := open(t, filepath.Join(dir, "sub"))
	l, err = sub.Files(context.Background())
	if err != nil || !slices.Equal(l.Files, []string{"deep.rs"}) {
		t.Fatalf("subfolder listing: %+v %v", l, err)
	}
}

// A linked worktree (git worktree add): its .git is a file pointing into the
// main repository. Opening it, or a subfolder of it, lists its own files.
func TestFilesLinkedWorktree(t *testing.T) {
	main := newGitRepo(t, map[string]string{"common.rs": "x\n", "lib/a.rs": "a\n"})
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, main, "worktree", "add", "-q", "-b", "feature", wt)
	write(t, wt, "lib/only-in-wt.rs", []byte("w\n"))
	git(t, wt, "add", "lib/only-in-wt.rs")
	git(t, wt, "commit", "-q", "-m", "wt")
	write(t, main, "only-in-main-untracked.rs", []byte("m\n"))
	if fi, err := os.Lstat(filepath.Join(wt, ".git")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf(".git of the worktree should be a file: %v %v", fi, err)
	}

	l, err := open(t, wt).Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(l.Files)
	if l.Source != "git" || !slices.Equal(l.Files, []string{"common.rs", "lib/a.rs", "lib/only-in-wt.rs"}) {
		t.Fatalf("worktree listing: %+v", l)
	}
	l, err = open(t, filepath.Join(wt, "lib")).Files(context.Background())
	slices.Sort(l.Files)
	if err != nil || !slices.Equal(l.Files, []string{"a.rs", "only-in-wt.rs"}) {
		t.Fatalf("worktree subfolder listing: %+v %v", l, err)
	}
	l, err = open(t, main).Files(context.Background())
	slices.Sort(l.Files)
	if err != nil || !slices.Equal(l.Files, []string{"common.rs", "lib/a.rs", "only-in-main-untracked.rs"}) {
		t.Fatalf("main listing: %+v %v", l, err)
	}
}

// A partial clone (--filter=blob:none) fetches missing objects from its
// promisor remote on demand. With remote.origin.url = ext::<command> and
// protocol.ext.allow = always, any git command that reads such an object runs
// that command. The app's listing (ls-files) reads no objects, so this tests
// the hardening itself, with an object-reading probe (cat-file), as later
// slices (blame, log) will read objects.
func TestAdversarialLazyFetch(t *testing.T) {
	src := newGitRepo(t, map[string]string{"f.txt": "blob content\n"})
	git(t, src, "config", "uploadpack.allowFilter", "true")
	base := t.TempDir()
	dst := filepath.Join(base, "dst")
	git(t, base, "clone", "-q", "--filter=blob:none", "--no-checkout", "file://"+src, dst)
	aux := t.TempDir()
	marker := filepath.Join(aux, "marker")
	hook := markerHook(t, aux, marker, "ext-remote")
	git(t, dst, "config", "remote.origin.url", "ext::sh "+hook)
	git(t, dst, "config", "protocol.ext.allow", "always")

	probe := []string{"cat-file", "-p", "HEAD:f.txt"}
	plain := exec.Command("git", probe...)
	plain.Dir = dst
	plain.Env = gitEnv()
	_ = plain.Run() // fails: the "remote" answers nothing useful
	n := markerLines(t, marker)
	if n == 0 {
		t.Fatal("positive control failed: plain cat-file did not run the ext:: remote (is the clone really partial?)")
	}
	t.Logf("positive control: plain git cat-file ran the ext:: remote command (%d line)", n)

	r, ok := gitlist.Discover(dst)
	if !ok {
		t.Fatal("no repository found")
	}
	// cat-file is not on the app's list, so the probe is built here from the
	// same parts (HardeningArgs, Env) as every command of the app
	hardened := func() *exec.Cmd {
		c := exec.Command("git", append(slices.Clone(gitlist.HardeningArgs), probe...)...)
		c.Dir = dst
		c.Env = gitlist.Env(r)
		return c
	}
	if _, err := gitlist.Command(context.Background(), r, dst, probe...); !errors.Is(err, gitlist.ErrNotAllowed) {
		t.Fatalf("cat-file should not be on the app's list: %v", err)
	}
	cmd := hardened()
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("hardened cat-file should fail without the missing object, got %q", out)
	}
	if got := markerLines(t, marker); got != n {
		t.Fatalf("hardened git ran the ext:: remote: %d -> %d lines (%s)", n, got, out)
	}

	// each of the two environment settings is enough on its own
	for _, keep := range []string{"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL="} {
		c := hardened()
		var env []string
		for _, kv := range c.Env {
			if (kv == "GIT_NO_LAZY_FETCH=1" || kv == "GIT_ALLOW_PROTOCOL=") && kv != keep {
				continue
			}
			env = append(env, kv)
		}
		c.Env = env
		_ = c.Run()
		if got := markerLines(t, marker); got != n {
			t.Fatalf("with only %s the remote ran", keep)
		}
	}
	// and the listing itself still works in a partial clone
	if _, err := open(t, dst).Files(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := markerLines(t, marker); got != n {
		t.Fatalf("core listing ran the ext:: remote")
	}
}

// A .git file can say "gitdir: <any repository>". A plain git call then lists
// that repository's file names as if they were in the opened folder. The core
// accepts .git files only in the shapes git creates (linked worktree,
// submodule) and otherwise walks the folder.
func TestAdversarialGitdirFile(t *testing.T) {
	other := newGitRepo(t, map[string]string{"other-secret.rs": "s\n"})
	dir := t.TempDir()
	write(t, dir, "mine.rs", []byte("m\n"))
	write(t, dir, ".git", []byte("gitdir: "+filepath.Join(other, ".git")+"\n"))

	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, _ := cmd.Output()
	if !strings.Contains(string(out), "other-secret.rs") {
		t.Fatalf("positive control failed: plain ls-files did not follow the gitdir file: %q", out)
	}
	t.Logf("positive control: plain git ls-files listed %q", strings.ReplaceAll(string(out), "\x00", " "))

	l, err := open(t, dir).Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(l.Files, "other-secret.rs") {
		t.Fatalf("core listing shows another repository's file names: %+v", l)
	}
	if l.Source != "walk" || !slices.Contains(l.Files, "mine.rs") {
		t.Fatalf("core listing: %+v", l)
	}
}

// A submodule's .git file points into the superproject's .git/modules.
func TestFilesSubmodule(t *testing.T) {
	src := newGitRepo(t, map[string]string{"sub.rs": "s\n", "inner/x.rs": "x\n"})
	super := newGitRepo(t, map[string]string{"top.rs": "t\n"})
	git(t, super, "-c", "protocol.file.allow=always", "submodule", "add", "-q", "file://"+src, "vendor/dep")
	git(t, super, "commit", "-q", "-m", "add submodule")
	l, err := open(t, filepath.Join(super, "vendor", "dep")).Files(context.Background())
	slices.Sort(l.Files)
	if err != nil || l.Source != "git" || !slices.Equal(l.Files, []string{"inner/x.rs", "sub.rs"}) {
		t.Fatalf("submodule listing: %+v %v", l, err)
	}
}

// .git is a symbolic link to someone else's .git. git, run exactly as the app
// runs it (gitlist.List: the same hardening and environment, GIT_DIR and
// GIT_WORK_TREE included), answers with that repository's tracked names. The
// listing keeps only names that exist in the opened folder.
func TestAdversarialGitLink(t *testing.T) {
	other := newGitRepo(t, map[string]string{
		"keys.txt": "k\n", "secret/plan-2027.md": "p\n", "README.md": "theirs\n",
	})
	dir := t.TempDir()
	write(t, dir, "mine.rs", []byte("m\n"))
	write(t, dir, "README.md", []byte("mine\n"))
	must(t, os.Symlink(filepath.Join(other, ".git"), filepath.Join(dir, ".git")))

	names, err := gitlist.List(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(names, "keys.txt") || !slices.Contains(names, "secret/plan-2027.md") {
		t.Fatalf("positive control failed: hardened git did not list the other repository's names: %q", names)
	}
	t.Logf("positive control: hardened git ls-files listed %q", names)

	l, err := open(t, dir).Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(l.Files)
	// README.md is in the opened folder (git happens to track a file of the
	// same name over there); mine.rs is untracked, not ignored, and real
	if !slices.Equal(l.Files, []string{"README.md", "mine.rs"}) {
		t.Fatalf("listing: %+v", l)
	}
	if f, _ := open(t, dir).Read("README.md"); f.Content != "mine\n" {
		t.Fatalf("README.md content should be the opened folder's: %q", f.Content)
	}
}

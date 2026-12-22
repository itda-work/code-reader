package gitlist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlainRel(t *testing.T) {
	for p, want := range map[string]bool{
		"a.rs": true, "src/a.rs": true, "한글/파일.py": true, ".github/x": true,
		"../x": false, "a/../b": false, "/etc/hosts": false, "a//b": false, "./a": false, "a/.": false,
	} {
		if got := plainRel(p); got != want {
			t.Errorf("plainRel(%q) = %v", p, got)
		}
	}
}

func TestDiscover(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.MkdirAll(filepath.Join(repo, "a", "b"), 0o755)
	r, ok := Discover(filepath.Join(repo, "a", "b"))
	if !ok || r.WorkTree != repo || r.GitDir != filepath.Join(repo, ".git") {
		t.Fatalf("%+v %v", r, ok)
	}
	// a sibling folder must not see repo (it may still find one further up,
	// for example when the temporary folder is inside this repository)
	os.MkdirAll(filepath.Join(base, "plain"), 0o755)
	if r, ok := Discover(filepath.Join(base, "plain")); ok && r.WorkTree == repo {
		t.Fatal("found a sibling's repository")
	}
}

func TestGitFileTrusted(t *testing.T) {
	base := t.TempDir()
	main := filepath.Join(base, "main")
	wt := filepath.Join(base, "wt")
	admin := filepath.Join(main, ".git", "worktrees", "wt")
	os.MkdirAll(admin, 0o755)
	os.MkdirAll(wt, 0o755)
	os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+admin+"\n"), 0o644)
	os.WriteFile(filepath.Join(admin, "gitdir"), []byte(filepath.Join(wt, ".git")+"\n"), 0o644)
	if !gitFileTrusted(filepath.Join(wt, ".git"), wt) {
		t.Error("linked worktree rejected")
	}

	// a .git file pointing at someone else's repository
	evil := filepath.Join(base, "evil")
	os.MkdirAll(evil, 0o755)
	os.WriteFile(filepath.Join(evil, ".git"), []byte("gitdir: "+filepath.Join(main, ".git")+"\n"), 0o644)
	if gitFileTrusted(filepath.Join(evil, ".git"), evil) {
		t.Error("foreign gitdir accepted")
	}
	// pointing at a worktree admin folder that belongs to another work tree
	os.WriteFile(filepath.Join(evil, ".git"), []byte("gitdir: "+admin+"\n"), 0o644)
	if gitFileTrusted(filepath.Join(evil, ".git"), evil) {
		t.Error("someone else's worktree admin folder accepted")
	}

	// submodule: <super>/.git/modules/<name>, super is an ancestor
	super := filepath.Join(base, "super")
	mod := filepath.Join(super, ".git", "modules", "sub")
	sub := filepath.Join(super, "sub")
	os.MkdirAll(mod, 0o755)
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, ".git"), []byte("gitdir: ../.git/modules/sub\n"), 0o644)
	if !gitFileTrusted(filepath.Join(sub, ".git"), sub) {
		t.Error("submodule rejected")
	}
	// modules of a superproject that does not contain the work tree
	os.WriteFile(filepath.Join(evil, ".git"), []byte("gitdir: "+mod+"\n"), 0o644)
	if gitFileTrusted(filepath.Join(evil, ".git"), evil) {
		t.Error("modules folder of an unrelated superproject accepted")
	}
	os.WriteFile(filepath.Join(evil, ".git"), []byte("not a gitfile\n"), 0o644)
	if gitFileTrusted(filepath.Join(evil, ".git"), evil) {
		t.Error("garbage accepted")
	}
}

// Names in a .git never reach the app, however the index came to hold them.
func TestNamesInDotGit(t *testing.T) {
	raw := ".git/config\x00a/.GIT/x\x00.g\u200cit\x00\ufeff.git/y\x00.gitignore\x00.github/z\x00x.git/b\x00a.txt\x00"
	got, _ := names([]byte(raw))
	if s := strings.Join(got, " "); s != ".gitignore .github/z x.git/b a.txt" {
		t.Errorf("%q", s)
	}
}

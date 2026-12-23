package changes

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	must(t, os.WriteFile(p, []byte(body), 0o644))
}

// tryGit runs a fixture's git: plain git, apart from the user's own settings.
func tryGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.com", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.com")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := tryGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

func newRepo(t *testing.T, args ...string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	dir := filepath.Join(base, "repo")
	must(t, os.MkdirAll(dir, 0o755))
	git(t, dir, append([]string{"init", "-q", "-b", "main"}, args...)...)
	return dir
}

type env struct {
	*Inbox
	t     *testing.T
	store *trust.Store
	repo  *repo.Repo
	data  string
	moved atomic.Int64
}

// inbox opens dir, trusted, with its own data folder.
func inbox(t *testing.T, dir string) *env {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	return inboxIn(t, dir, filepath.Join(base, "data"), true)
}

func inboxIn(t *testing.T, dir, data string, trusted bool) *env {
	t.Helper()
	r, err := repo.Open(dir)
	must(t, err)
	e := &env{t: t, repo: r, data: data, store: trust.NewStore(data)}
	if trusted {
		must(t, e.store.Set(r.Path(), true))
	}
	e.Inbox = New(Options{Repo: r, Trust: e.store, DataDir: data, Interval: 50 * time.Millisecond,
		Secret:  func(p string) bool { return strings.Contains("/"+p, "/.env") }, // the real list is tried in internal/core
		OnMoved: func() { e.moved.Add(1) }})
	t.Cleanup(func() { e.Close(); r.Close() })
	return e
}

func (e *env) scanFrom(base string) Set {
	e.t.Helper()
	s, err := e.Changes(context.Background(), base)
	must(e.t, err)
	return s
}

func (e *env) text(s Set, path string) Sides {
	e.t.Helper()
	v, err := e.Text(context.Background(), s.ID, path)
	must(e.t, err)
	return v
}

// marksOf gives the marks of paths for the last scan.
func (e *env) marksOf(paths ...string) map[string]readmarks.FileMarks {
	return e.ReadMarks(e.lastID, paths)
}

// says gives a set as "state kind:path[<oldPath][/fold] ...".
func says(s Set) string {
	out := []string{string(s.State)}
	for _, f := range s.Files {
		w := string(f.Kind) + ":" + f.Path
		if f.OldPath != "" {
			w += "<" + f.OldPath
		}
		if f.Fold != "" {
			w += "/" + f.Fold
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

func (e *env) want(what, want string) Set {
	e.t.Helper()
	s := e.scanFrom("")
	if got := says(s); got != want {
		e.t.Errorf("%s:\n got  %q\n want %q (%s)", what, got, want, s.Reason)
	}
	return s
}

func noted(s Set, part string) bool {
	return slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, part) })
}

// tree fingerprints every entry under dir.
func treeOf(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %v %d %v %v\n", p, fi.Mode(), fi.Size(), fi.ModTime().UnixNano(), repoInode(fi))
		return nil
	}))
	return b.String()
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return string(b)
}

// treeObject is a git tree with one file, whatever its name, and its hash.
func treeObject(name, blob string) (raw []byte, id string) {
	b, _ := hex.DecodeString(blob)
	raw = append([]byte("100644 "+name+"\x00"), b...)
	sum := sha1.Sum(append(fmt.Appendf(nil, "tree %d\x00", len(raw)), raw...))
	return raw, hex.EncodeToString(sum[:])
}

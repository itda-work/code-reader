package gitlist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/trust"
)

// History: which commit is checked out, and who wrote each line of a file in
// it (tree.go: what a commit holds). Everything here takes the trust store and the opened folder and checks
// trust itself (runHistory, Marks); no caller can pass its own idea of trust.

var (
	revParseHead    = []string{"rev-parse", "--verify", "HEAD^{commit}"}
	revParseShallow = []string{"rev-parse", "--is-shallow-repository"}
)

// ErrNoCommit means the repository has no commit yet.
var ErrNoCommit = errors.New("gitlist: no commit yet")

// ErrNoPath means the commit does not have the file.
var ErrNoPath = errors.New("gitlist: the commit does not have the file")

// ErrTooBig means git's answer was larger than the limit of the question.
var ErrTooBig = errors.New("gitlist: history answer too large")

// ErrUnreadable means git could not read the history: an object is not there (a
// partial clone, an alternate that is gone) or the repository is broken.
var ErrUnreadable = errors.New("gitlist: history cannot be read")

// maxHistory bounds what one history command may print.
const maxHistory = 64 << 20

var historyStarts atomic.Int64

// HistoryStarts is how many git processes were started to read history, for
// tests and tools.
func HistoryStarts() int64 { return historyStarts.Load() }

// limited collects output up to a limit; the write past it fails, which ends
// the command.
type limited struct {
	buf bytes.Buffer
	max int
	hit bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		l.hit = true
		return 0, ErrTooBig
	}
	return l.buf.Write(p)
}

// runHistory runs one history command in folder, with in on its standard input
// and at most max bytes of answer. It is the only place that starts git to read
// objects. Trust is checked right here, immediately before the process starts.
func runHistory(ctx context.Context, store *trust.Store, folder string, args []string, in []byte, max int) (stdout []byte, stderr string, err error) {
	if store == nil || !store.Trusted(folder) {
		return nil, "", ErrNotTrusted
	}
	if _, err := checkArgs(args); err != nil {
		return nil, "", err
	}
	if err := checkInput(args, in); err != nil {
		return nil, "", err
	}
	r, ok := discoverAsGit(folder)
	if !ok {
		return nil, "", ErrNotRepo
	}
	cmd, err := command(ctx, r, folder, args)
	if err != nil {
		return nil, "", err
	}
	out, msg := &limited{max: max}, &limited{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, msg
	if len(in) > 0 {
		cmd.Stdin = bytes.NewReader(in)
	}
	cmd.WaitDelay = 2 * time.Second
	if !store.Trusted(folder) {
		return nil, "", ErrNotTrusted
	}
	historyStarts.Add(1)
	err = cmd.Run()
	switch {
	case ctx.Err() != nil:
		return nil, "", ctx.Err()
	case out.hit:
		return nil, "", ErrTooBig
	}
	return out.buf.Bytes(), msg.buf.String(), err
}

// discoverAsGit finds the repository of a trusted folder the way git does: the
// nearest .git going up that is a git directory, or a .git file, wherever it
// points. (Discover, for folders not trusted, refuses .git files that point
// elsewhere.)
func discoverAsGit(dir string) (Repo, bool) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return Repo{}, false
	}
	for {
		g := filepath.Join(d, ".git")
		if fi, err := os.Stat(g); err == nil {
			if fi.Mode().IsRegular() {
				_, ok := gitDirOf(g)
				return Repo{GitDir: g, WorkTree: d}, ok // git stops here too
			}
			if fi.IsDir() && isGitDir(g) {
				return Repo{GitDir: g, WorkTree: d}, true
			}
		}
		parent := filepath.Dir(d)
		if parent == d {
			return Repo{}, false
		}
		d = parent
	}
}

// isGitDir is git's own test: a HEAD, and objects and refs in the common folder.
func isGitDir(g string) bool {
	if _, err := os.Lstat(filepath.Join(g, "HEAD")); err != nil {
		return false
	}
	c := commonDir(g)
	for _, n := range []string{"objects", "refs"} {
		if fi, err := os.Stat(filepath.Join(c, n)); err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}

// readSmall reads a small regular file ("" when it is not one or is larger).
func readSmall(p string) string {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 64<<10 {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// gitDirOf follows a .git entry: itself when it is a folder, else the folder
// its "gitdir:" line names.
func gitDirOf(g string) (string, bool) {
	fi, err := os.Stat(g)
	if err != nil {
		return "", false
	}
	if fi.IsDir() {
		return g, true
	}
	target, ok := strings.CutPrefix(readSmall(g), "gitdir:")
	if !ok {
		return "", false
	}
	target = strings.TrimSpace(target)
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(g), target)
	}
	return target, isGitDir(target)
}

// commonDir is where a linked worktree's shared parts are; for any other git
// folder, the folder itself.
func commonDir(gitDir string) string {
	c := readSmall(filepath.Join(gitDir, "commondir"))
	if c == "" {
		return gitDir
	}
	if !filepath.IsAbs(c) {
		c = filepath.Join(gitDir, c)
	}
	return c
}

// Mark is a cheap fingerprint of the git files that say where HEAD is and how
// history is read, taken without starting git. Head moves when a commit, a
// checkout or a reset happens; Rules when the same commit may read differently
// (a shallow clone deepened, .mailmap or the configuration edited, objects
// reachable from elsewhere).
type Mark struct {
	Head  string
	Rules string
}

func stamp(b *strings.Builder, p string) {
	fi, err := os.Stat(p)
	if err != nil {
		b.WriteString("-;")
		return
	}
	var ino uint64
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
		ino = sys.Ino
	}
	fmt.Fprintf(b, "%d,%d,%d;", fi.Size(), fi.ModTime().UnixNano(), ino)
}

// Marks fingerprints the repository of a trusted folder. A folder without a
// repository has a mark too (an empty one), so that a later "git init" is seen.
func Marks(store *trust.Store, folder string) (Mark, error) {
	if store == nil || !store.Trusted(folder) {
		return Mark{}, ErrNotTrusted
	}
	r, ok := discoverAsGit(folder)
	if !ok {
		return Mark{}, nil
	}
	dir, _ := gitDirOf(r.GitDir)
	common := commonDir(dir)
	var head, rules strings.Builder
	head.WriteString(dir + ";")
	stamp(&head, filepath.Join(dir, "HEAD"))
	stamp(&head, filepath.Join(dir, "logs", "HEAD"))
	// The branch itself, for repositories that keep no reflog.
	if ref := headRef(dir); ref != "" {
		head.WriteString(ref + ";")
		stamp(&head, filepath.Join(common, filepath.FromSlash(ref)))
	}
	stamp(&head, filepath.Join(common, "packed-refs"))
	stamp(&head, filepath.Join(dir, "reftable", "tables.list"))
	stamp(&head, filepath.Join(common, "reftable", "tables.list"))
	for _, p := range []string{
		filepath.Join(common, "shallow"), filepath.Join(common, "config"),
		filepath.Join(common, "objects", "info", "alternates"), filepath.Join(r.WorkTree, ".mailmap"),
	} {
		stamp(&rules, p)
	}
	return Mark{Head: head.String(), Rules: rules.String()}, nil
}

// headRef is the branch HEAD names ("refs/heads/main"), "" when it names a
// commit or anything that is not a plain name.
func headRef(gitDir string) string {
	ref, ok := strings.CutPrefix(readSmall(filepath.Join(gitDir, "HEAD")), "ref:")
	ref = strings.TrimSpace(ref)
	if !ok || !strings.HasPrefix(ref, "refs/") || !plainRel(ref) {
		return ""
	}
	return ref
}

// unborn reports whether HEAD names a branch that does not exist yet.
func unborn(folder string) bool {
	r, ok := discoverAsGit(folder)
	if !ok {
		return false
	}
	dir, _ := gitDirOf(r.GitDir)
	common := commonDir(dir)
	ref := headRef(dir)
	if ref == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(common, filepath.FromSlash(ref))); err == nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(common, "packed-refs"))
	return err != nil || !strings.Contains(string(b), " "+ref+"\n")
}

// Head is the commit checked out in folder.
func Head(ctx context.Context, store *trust.Store, folder string) (string, error) {
	out, _, err := runHistory(ctx, store, folder, revParseHead, nil, maxHistory)
	if err != nil {
		if isGitFailure(err) {
			if unborn(folder) {
				return "", ErrNoCommit
			}
			return "", ErrUnreadable
		}
		return "", err
	}
	h := strings.TrimSpace(string(out))
	if !isHash(h) {
		return "", ErrUnreadable
	}
	return h, nil
}

// isGitFailure tells "git ran and said no" from the errors of this package and
// of the context.
func isGitFailure(err error) bool {
	for _, e := range []error{ErrNotTrusted, ErrNotAllowed, ErrNotRepo, ErrNoGit, ErrTooBig, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return false
		}
	}
	return true
}

// Commit is what blame tells about a commit. Text is as git gave it: the
// repository decides it, so it must be cleaned before it is shown. The author's
// mail address is not kept.
type Commit struct {
	Hash     string
	Author   string
	Time     int64 // author time, unix seconds
	Subject  string
	Boundary bool // blame could not look past this commit
}

// Blamed is a file as of one commit, with the commit each line came from.
type Blamed struct {
	Commits []Commit
	Lines   []Line
	Shallow bool // a shallow clone: a Boundary commit is not the real origin
}

// Line is one line of the file: its bytes without the line break, and the
// index of its commit in Commits.
type Line struct {
	Text   []byte
	Commit int
}

// Blame reads who last changed each line of rel (relative to folder) in commit.
func Blame(ctx context.Context, store *trust.Store, folder, commit, rel string) (Blamed, error) {
	args := []string{"blame", "--no-textconv", "--porcelain", commit, "--", rel}
	out, msg, err := runHistory(ctx, store, folder, args, nil, maxHistory)
	if err != nil && isGitFailure(err) && !strings.Contains(msg, "no such path") {
		// blame.ignoreRevsFile may name a file that is not there: once more without it
		out, msg, err = runHistory(ctx, store, folder, append([]string{"blame", noIgnoreRevs}, args[1:]...), nil, maxHistory)
	}
	return blamed(ctx, store, folder, out, msg, err)
}

// BlameAll is Blame without the repository's list of commits to look past
// (blame.ignoreRevsFile): it names the commit that did write the line. rel is
// looked for letter by letter as it is, composed or not, and then the way git
// does by itself: the setting also keeps git from composing the name of the
// opened folder, which a commit has composed.
func BlameAll(ctx context.Context, store *trust.Store, folder, commit, rel string) (Blamed, error) {
	args := []string{"blame", noIgnoreRevs, "--no-textconv", "--porcelain", commit, "--", rel}
	out, msg, err := runHistory(ctx, store, folder, append(slices.Clone(namesAsWritten), args...), nil, maxHistory)
	if err != nil && strings.Contains(msg, "no such path") {
		out, msg, err = runHistory(ctx, store, folder, args, nil, maxHistory)
	}
	return blamed(ctx, store, folder, out, msg, err)
}

func blamed(ctx context.Context, store *trust.Store, folder string, out []byte, msg string, err error) (Blamed, error) {
	if err != nil {
		if !isGitFailure(err) {
			return Blamed{}, err
		}
		if strings.Contains(msg, "no such path") {
			return Blamed{}, ErrNoPath
		}
		return Blamed{}, ErrUnreadable
	}
	b, err := parsePorcelain(out)
	if err != nil {
		return Blamed{}, err
	}
	if b.Shallow, err = Shallow(ctx, store, folder); err != nil {
		return Blamed{}, err
	}
	return b, nil
}

// Shallow tells whether the history was cut when it was cloned: a commit said to
// have no parent may then have one.
func Shallow(ctx context.Context, store *trust.Store, folder string) (bool, error) {
	out, err := ask(ctx, store, folder, revParseShallow, nil, maxHistory)
	return strings.TrimSpace(string(out)) != "false", err
}

// parsePorcelain reads "git blame --porcelain": for each line a header
// "<commit> <line there> <line here> [<count>]", the commit's fields the first
// time it is seen, then a tab and the line.
func parsePorcelain(out []byte) (Blamed, error) {
	var b Blamed
	index := map[string]int{}
	cur := -1
	for len(out) > 0 {
		var line []byte
		if i := bytes.IndexByte(out, '\n'); i >= 0 {
			line, out = out[:i], out[i+1:]
		} else {
			line, out = out, nil
		}
		if cur < 0 {
			f := strings.Fields(string(line))
			if len(f) < 3 || !isHash(f[0]) {
				return Blamed{}, ErrUnreadable
			}
			if n, err := strconv.Atoi(f[2]); err != nil || n != len(b.Lines)+1 {
				return Blamed{}, ErrUnreadable
			}
			i, ok := index[f[0]]
			if !ok {
				i = len(b.Commits)
				index[f[0]] = i
				b.Commits = append(b.Commits, Commit{Hash: f[0]})
			}
			cur = i
			continue
		}
		if len(line) > 0 && line[0] == '\t' {
			b.Lines = append(b.Lines, Line{Text: line[1:], Commit: cur})
			cur = -1
			continue
		}
		key, val, _ := strings.Cut(string(line), " ")
		c := &b.Commits[cur]
		switch key {
		case "author":
			c.Author = val
		case "author-time":
			c.Time, _ = strconv.ParseInt(val, 10, 64)
		case "summary":
			c.Subject = val
		case "boundary":
			c.Boundary = true
		}
	}
	if cur >= 0 {
		return Blamed{}, ErrUnreadable
	}
	return b, nil
}

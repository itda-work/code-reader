// Package gitlist is the only place in the app that runs git.
//
// The opened repository is untrusted: its .git/config can make a plain git
// invocation run commands (core.fsmonitor, hooks via core.hooksPath, a
// promisor remote whose URL is ext::<command>), reach the network, or look at
// another folder (core.worktree). Every call here therefore
//
//   - finds the repository itself and names it to git with GIT_DIR and
//     GIT_WORK_TREE, which take precedence over core.worktree, so git only
//     ever sees the work tree that contains the opened folder;
//   - forbids every transport with GIT_ALLOW_PROTOCOL="" and turns lazy
//     fetching of missing objects off with GIT_NO_LAZY_FETCH=1. Environment
//     variables win over any config; "-c protocol.allow=never" does not
//     (a repository's protocol.<name>.allow still applies);
//   - pins the command-running settings off on the command line, where -c
//     takes precedence over repository config for the same key;
//   - drops every inherited GIT_* variable and takes no optional locks.
//
// Nothing is written to the repository.
//
// git is asked for two things, and only through the subcommands checkArgs
// lists, each in exactly the shape written there:
//
//   - listing files (ls-files), in any opened folder. No git object is read.
//   - history (rev-parse, blame), only in a folder the user trusts. The
//     functions in history.go take the trust store and check it themselves,
//     immediately before git starts; Command refuses to build these. In a
//     trusted folder git's own way of finding the repository is followed,
//     so alternates, links and .git files may lead to objects outside the
//     opened folder (#17).
//
// History never runs a program the repository names, trusted or not: blame
// is always given a commit (blaming the work tree runs clean filters) and
// --no-textconv (textconv and smudge filters).
package gitlist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotRepo means the folder is not inside a git work tree (or git refused it).
// Callers fall back to walking the folder.
var ErrNotRepo = errors.New("gitlist: not a git work tree")

// ErrNoGit means no git executable was found.
var ErrNoGit = errors.New("gitlist: git not found")

// HardeningArgs are put before every git subcommand.
var HardeningArgs = []string{
	"--no-pager",
	"--no-optional-locks",
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.untrackedCache=false",
	"-c", "core.quotePath=false",
	// harmless for ls-files; they keep read commands from running programs
	// or writing to the repository
	"-c", "log.showSignature=false",
	"-c", "gc.auto=0",
	"-c", "maintenance.auto=false",
	"-c", "submodule.recurse=false",
}

// Repo is a discovered repository: the git directory (a folder, or a .git
// file that points to one, as in a linked worktree) and its work tree.
type Repo struct {
	GitDir   string
	WorkTree string
}

// Discover walks up from dir to the nearest folder containing a .git entry,
// as git's own discovery does. It reports false when there is none, and when
// the .git entry is a file whose "gitdir:" target is not this work tree's own
// (see gitFileTrusted): such a file can point at any repository on the disk
// and git would list that repository's file names.
func Discover(dir string) (Repo, bool) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return Repo{}, false
	}
	for {
		g := filepath.Join(d, ".git")
		if fi, err := os.Stat(g); err == nil && (fi.IsDir() || fi.Mode().IsRegular()) {
			if fi.Mode().IsRegular() && !gitFileTrusted(g, d) {
				return Repo{}, false
			}
			return Repo{GitDir: g, WorkTree: d}, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return Repo{}, false
		}
		d = parent
	}
}

// gitFileTrusted accepts a .git file (at gitFile, in work tree wt) only in the
// two shapes git itself creates:
//
//   - a linked worktree (git worktree add): the target folder has a "gitdir"
//     file that points back at this .git file;
//   - a submodule: the target is <super>/.git/modules/<name> where <super> is
//     this work tree or one of its ancestors.
func gitFileTrusted(gitFile, wt string) bool {
	b, err := os.ReadFile(gitFile)
	if err != nil {
		return false
	}
	line := strings.TrimSpace(string(b))
	target, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return false
	}
	target = strings.TrimSpace(target)
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(gitFile), target)
	}
	target = realPath(target)
	if back, err := os.ReadFile(filepath.Join(target, "gitdir")); err == nil {
		p := strings.TrimSpace(string(back))
		if !filepath.IsAbs(p) {
			p = filepath.Join(target, p)
		}
		if realPath(p) == realPath(gitFile) {
			return true
		}
	}
	sep := string(filepath.Separator) + filepath.Join(".git", "modules") + string(filepath.Separator)
	if i := strings.Index(target, sep); i > 0 {
		super := target[:i]
		w := realPath(wt)
		if w == super || strings.HasPrefix(w, super+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// plainRel reports whether p is a relative path with no "", "." or ".." segment.
func plainRel(p string) bool {
	if strings.HasPrefix(p, "/") {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Env builds the environment for git in r: the inherited environment without
// any GIT_* variables, plus the repository named explicitly and every way out
// to the network closed.
func Env(r Repo) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GIT_DIR="+r.GitDir,
		"GIT_WORK_TREE="+r.WorkTree,
		"GIT_ALLOW_PROTOCOL=", // no transport at all, whatever the config says
		"GIT_NO_LAZY_FETCH=1", // never fetch missing objects (partial clones)
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_PAGER=cat",
		"LC_ALL=C",
	)
}

// ErrNotAllowed means the subcommand, or the shape of its arguments, is not on
// the list of what this app runs. git is not started.
var ErrNotAllowed = errors.New("gitlist: git command not allowed")

// ErrNotTrusted means history was asked for in a folder that is not trusted.
// git is not started.
var ErrNotTrusted = errors.New("gitlist: folder is not trusted")

// noIgnoreRevs turns blame.ignoreRevsFile off ("-c blame.ignoreRevsFile="
// does not); blame fails when the setting names a file that is not there.
const noIgnoreRevs = "--no-ignore-revs-file"

// checkArgs is the whole list of git commands the app runs. needsTrust says the
// command reads git objects.
func checkArgs(args []string) (needsTrust bool, err error) {
	switch {
	case slices.Equal(args, lsFilesArgs):
		return false, nil
	case slices.Equal(args, revParseHead), slices.Equal(args, revParseShallow):
		return true, nil
	case len(args) > 0 && args[0] == "blame":
		rest := args[1:]
		if len(rest) > 0 && rest[0] == noIgnoreRevs {
			rest = rest[1:]
		}
		// --no-textconv --porcelain <commit> -- <path>
		if len(rest) == 5 && rest[0] == "--no-textconv" && rest[1] == "--porcelain" &&
			isHash(rest[2]) && rest[3] == "--" && plainRel(rest[4]) {
			return true, nil
		}
	}
	return false, fmt.Errorf("%w: %.40q", ErrNotAllowed, strings.Join(args, " "))
}

// isHash reports whether s is a full object name (SHA-1 or SHA-256, hex).
func isHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range []byte(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Command builds a hardened git command for r, run in dir (which must be
// inside r.WorkTree). args is the subcommand and its arguments; anything not on
// the list is ErrNotAllowed, and commands that read history are ErrNotTrusted
// here (see history.go for the way in).
func Command(ctx context.Context, r Repo, dir string, args ...string) (*exec.Cmd, error) {
	needsTrust, err := checkArgs(args)
	if err != nil {
		return nil, err
	}
	if needsTrust {
		return nil, ErrNotTrusted
	}
	return command(ctx, r, dir, args)
}

// command builds the command; callers have checked args.
func command(ctx context.Context, r Repo, dir string, args []string) (*exec.Cmd, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return nil, ErrNoGit
	}
	full := append(append([]string{}, HardeningArgs...), args...)
	cmd := exec.CommandContext(ctx, bin, full...)
	cmd.Dir = dir
	cmd.Env = Env(r)
	return cmd, nil
}

// lsFilesArgs lists tracked files plus untracked files that are not ignored,
// relative to the working directory (the opened folder), NUL separated.
var lsFilesArgs = []string{"ls-files", "-z", "--cached", "--others", "--exclude-standard"}

// List returns the files git knows about under dir, as slash-separated paths
// relative to dir. Paths with a directory suffix (nested repositories) and
// duplicates are dropped.
func List(ctx context.Context, dir string) ([]string, error) {
	r, ok := Discover(dir)
	if !ok {
		return nil, ErrNotRepo
	}
	cmd, err := Command(ctx, r, dir, lsFilesArgs...)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := stderr.String()
		if strings.Contains(msg, "not a git repository") || strings.Contains(msg, "dubious ownership") ||
			strings.Contains(msg, "outside repository") {
			return nil, ErrNotRepo
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("gitlist: %v: %s", err, strings.TrimSpace(msg))
	}
	raw := stdout.Bytes()
	out := make([]string, 0, bytes.Count(raw, []byte{0}))
	seen := make(map[string]struct{}, cap(out))
	for p := range bytes.SplitSeq(raw, []byte{0}) {
		if len(p) == 0 || p[len(p)-1] == '/' {
			continue
		}
		s := string(p)
		if !plainRel(s) { // a crafted index can hold any name; never show one that leaves
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out, nil
}

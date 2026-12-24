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
// Nothing is written to the repository, but for one time stamp: where the index
// is split (git update-index --split-index), every git command that reads it
// sets the modification time of .git/sharedindex.* to now, and no option or
// variable stops that.
//
// git is asked for three things, and only through the subcommands checkArgs
// lists, each in exactly the shape written there:
//
//   - listing files (ls-files), in any opened folder. No git object is read.
//   - history (rev-parse, blame, log, also for the whole message of one
//     commit), only in a folder the user trusts. The
//     functions in history.go and tree.go take the trust store and check it
//     themselves, immediately before git starts; Command refuses to build
//     these. In a trusted folder git's own way of finding the repository is
//     followed, so alternates, links and .git files may lead to objects
//     outside the opened folder (#17).
//   - what a commit holds (ls-tree, cat-file blob), and what git thinks of the
//     names in the folder (ls-files -v, check-attr, and config for the names of
//     two filters), under the same trust.
//
// None of these runs a program the repository names, trusted or not: blame
// is always given a commit (blaming the work tree runs clean filters) and
// --no-textconv (textconv and smudge filters), and no command that compares
// with the work tree is on the list. status, diff, diff-index, diff-files and
// ls-files -m put files through the repository's clean filters whatever
// options they are given; internal/changes reads and hashes the files itself.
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
	// else blame does not say where the history of a shallow clone was cut
	"-c", "blame.showRoot=false",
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

// inDotGit reports whether a segment of p is a name the disk may take for .git:
// in any letter case, and with the invisible characters HFS+ ignores in names.
// git refuses to check out the same ones (is_hfs_dotgit in its utf8.c).
func inDotGit(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		seg = strings.Map(func(r rune) rune {
			switch {
			case r >= 0x200c && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x206a && r <= 0x206f, r == 0xfeff:
				return -1
			}
			return r
		}, seg)
		if strings.EqualFold(seg, ".git") {
			return true
		}
	}
	return false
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
		"GIT_GRAFT_FILE=/dev/null", // info/grafts can hide a commit's parents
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

// namesAsWritten, before blame, keeps git from composing the letters of the path
// it is given (core.precomposeUnicode, which git init sets on a Mac): it would
// not find a name that the commit has in parts.
var namesAsWritten = []string{"-c", "core.precomposeUnicode=false"}

// checkArgs is the whole list of git commands the app runs. needsTrust says the
// command reads git objects.
func checkArgs(args []string) (needsTrust bool, err error) {
	switch {
	case slices.Equal(args, lsFilesArgs):
		return false, nil
	case slices.Equal(args, revParseHead), slices.Equal(args, revParseShallow),
		slices.Equal(args, sparseArgs), slices.Equal(args, checkAttrArgs), slices.Equal(args, oddFilterArgs):
		return true, nil
	case len(args) == 4 && slices.Equal(args[:3], lsTreeArgs) && isHash(args[3]),
		len(args) == 3 && slices.Equal(args[:2], catBlobArgs) && isHash(args[2]),
		len(args) == len(logArgs)+2 && (slices.Equal(args[:len(logArgs)], logArgs) || slices.Equal(args[:len(logArgs)], moreLogArgs)) &&
			isHash(args[len(logArgs)]) && args[len(logArgs)+1] == "--",
		len(args) == len(messageArgs)+2 && slices.Equal(args[:len(messageArgs)], messageArgs) &&
			isHash(args[len(messageArgs)]) && args[len(messageArgs)+1] == "--":
		return true, nil
	case len(args) > 0 && args[0] == "blame", len(args) > 2 && slices.Equal(args[:2], namesAsWritten) && args[2] == "blame":
		rest := args[slices.Index(args, "blame")+1:]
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

// checkInput says what may be written to a command's standard input: NUL ended
// names that stay in the folder, and only for check-attr.
func checkInput(args []string, in []byte) error {
	if len(in) == 0 {
		return nil
	}
	if !slices.Equal(args, checkAttrArgs) || in[len(in)-1] != 0 {
		return fmt.Errorf("%w: input", ErrNotAllowed)
	}
	for name := range strings.SplitSeq(string(in[:len(in)-1]), "\x00") {
		if !plainRel(name) {
			return fmt.Errorf("%w: input", ErrNotAllowed)
		}
	}
	return nil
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
	out, _ := names(stdout.Bytes())
	return out, nil
}

// names reads the answer to lsFilesArgs. nested counts the entries that are
// repositories of their own.
func names(raw []byte) (out []string, nested int) {
	out = make([]string, 0, bytes.Count(raw, []byte{0}))
	seen := make(map[string]struct{}, cap(out))
	for p := range bytes.SplitSeq(raw, []byte{0}) {
		if len(p) == 0 {
			continue
		}
		if p[len(p)-1] == '/' {
			nested++
			continue
		}
		s := string(p)
		if !plainRel(s) || inDotGit(s) { // a crafted index can hold any name
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out, nested
}

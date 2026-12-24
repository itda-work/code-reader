package gitlist

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/trust"
)

// What a commit holds, for the change inbox (internal/changes). As in
// history.go, every function takes the trust store and runHistory checks it.
// Paths are relative to the opened folder: git runs there, and both ls-tree and
// ls-files then keep to it.

var (
	lsTreeArgs  = []string{"ls-tree", "-r", "-z"} // + commit
	catBlobArgs = []string{"cat-file", "blob"}    // + object
	sparseArgs  = []string{"ls-files", "-v", "-z"}
	logArgs     = logOf(MaxCommits)  // + commit, --
	moreLogArgs = logOf(MoreCommits) // + commit, --
	// the message alone: -p would run textconv, %G? and --show-signature gpg
	messageArgs   = []string{"log", "-n", "1", "--no-show-signature", "--encoding=UTF-8", "--format=%B"} // + commit, --
	checkAttrArgs = []string{"check-attr", "-z", "--stdin", "filter", "text", "eol", "working-tree-encoding", "ident"}
	// filters whose name is a word check-attr also uses for "none"
	oddFilterArgs = []string{"config", "-z", "--name-only", "--get-regexp", `^filter\.(unset|unspecified)\.`}
)

// MaxCommits is how many commits Commits gives, MoreCommits how many when asked
// for more. There is no other number.
const (
	MaxCommits  = 100
	MoreCommits = 1000
)

func logOf(n int) []string {
	return []string{"log", "-z", "--no-show-signature", "--encoding=UTF-8", "-n", strconv.Itoa(n), "--format=%H%x00%P%x00%at%x00%an%x00%s"}
}

// Entry is one name in a commit: its mode ("100644", "100755", "120000" for a
// link, "160000" for a submodule) and its object.
type Entry struct{ Mode, ID string }

// ask runs one command whose failure means the history cannot be read.
func ask(ctx context.Context, store *trust.Store, folder string, args []string, in []byte, max int) ([]byte, error) {
	out, _, err := runHistory(ctx, store, folder, args, in, max)
	if err != nil && isGitFailure(err) {
		return nil, ErrUnreadable
	}
	return out, err
}

// WorkTree tells which work tree a trusted folder is in, and where in it: ""
// for the work tree itself, else "sub/folder/".
func WorkTree(store *trust.Store, folder string) (root, prefix string, err error) {
	if store == nil || !store.Trusted(folder) {
		return "", "", ErrNotTrusted
	}
	return WorkTreeOf(folder)
}

// WorkTreeOf is WorkTree for a folder that need not be trusted: it only looks
// where the .git is. It serves to find what the app itself keeps for the work
// tree; to read history trust is needed.
func WorkTreeOf(folder string) (root, prefix string, err error) {
	r, ok := discoverAsGit(folder)
	if !ok {
		return "", "", ErrNotRepo
	}
	rel, err := filepath.Rel(r.WorkTree, folder)
	if err != nil {
		return "", "", err
	}
	if rel == "." {
		return r.WorkTree, "", nil
	}
	return r.WorkTree, filepath.ToSlash(rel) + "/", nil
}

// Tree lists the files of commit under folder. odd has those that are not among
// files because they cannot be a name in the folder ("..", not UTF-8) or are in
// a .git, which git would not check out and which may hold the user's secrets.
func Tree(ctx context.Context, store *trust.Store, folder, commit string) (files, odd map[string]Entry, err error) {
	out, err := ask(ctx, store, folder, append(append([]string{}, lsTreeArgs...), commit), nil, maxHistory)
	if err != nil {
		return nil, nil, err
	}
	files, odd = make(map[string]Entry, bytes.Count(out, []byte{0})), map[string]Entry{}
	for rec := range bytes.SplitSeq(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		// <mode> SP <type> SP <object> TAB <name>
		head, name, ok := strings.Cut(string(rec), "\t")
		f := strings.Fields(head)
		if !ok || len(f) != 3 || !isHash(f[2]) {
			return nil, nil, ErrUnreadable
		}
		mode := f[0]
		if mode == "100664" { // very old repositories; git reads it as 100644
			mode = "100644"
		}
		into := files
		if !plainRel(name) || inDotGit(name) || !utf8.ValidString(name) {
			into = odd
		}
		into[name] = Entry{Mode: mode, ID: f[2]}
	}
	return files, odd, nil
}

// ListTrusted is List for a trusted folder: the repository is found the way git
// finds it, so a git folder kept elsewhere (git init --separate-git-dir) counts
// and its ignore rules hold. nested counts repositories inside the folder.
func ListTrusted(ctx context.Context, store *trust.Store, folder string) (files []string, nested int, err error) {
	out, err := ask(ctx, store, folder, lsFilesArgs, nil, maxHistory)
	if err != nil {
		return nil, 0, err
	}
	files, nested = names(out)
	return files, nested, nil
}

// Sparse gives the tracked files that the repository says need not be on disk
// (sparse checkout, skip-worktree).
func Sparse(ctx context.Context, store *trust.Store, folder string) (map[string]bool, error) {
	out, err := ask(ctx, store, folder, sparseArgs, nil, maxHistory)
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for rec := range bytes.SplitSeq(out, []byte{0}) {
		// "S name"; the letter is small when the file is also assumed unchanged
		if len(rec) > 2 && (rec[0] == 'S' || rec[0] == 's') && rec[1] == ' ' {
			files[string(rec[2:])] = true
		}
	}
	return files, nil
}

// LogEntry is one commit of Commits. Author and Subject are as the repository
// has them and must be cleaned before they are shown.
type LogEntry struct {
	Hash    string
	Parents []string
	Time    int64 // author time, unix seconds
	Author  string
	Subject string
}

// Commits gives the last MaxCommits commits up to head (MoreCommits with more),
// newest first.
func Commits(ctx context.Context, store *trust.Store, folder, head string, more bool) ([]LogEntry, error) {
	args := logArgs
	if more {
		args = moreLogArgs
	}
	out, err := ask(ctx, store, folder, append(append([]string{}, args...), head, "--"), nil, maxHistory)
	if err != nil {
		return nil, err
	}
	f := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(f)%5 != 0 {
		return nil, ErrUnreadable
	}
	list := make([]LogEntry, 0, len(f)/5)
	for ; len(f) > 0; f = f[5:] {
		if !isHash(f[0]) {
			return nil, ErrUnreadable
		}
		at, _ := strconv.ParseInt(f[2], 10, 64)
		list = append(list, LogEntry{Hash: f[0], Parents: strings.Fields(f[1]), Time: at, Author: f[3], Subject: f[4]})
	}
	return list, nil
}

// maxMessage is how long a message may be to be read.
const maxMessage = 64 << 10

// Message is the whole message of one commit, ErrTooBig when it is longer than
// maxMessage. It is as the repository has it, with the mail addresses in it, and
// must be cleaned before it is shown. Only internal/changes may call it (a test
// in internal/core holds this), for commits it found itself.
func Message(ctx context.Context, store *trust.Store, folder, commit string) (string, error) {
	out, err := ask(ctx, store, folder, append(append([]string{}, messageArgs...), commit, "--"), nil, maxMessage)
	return string(out), err
}

// Blob is the content of the object id, ErrTooBig when it is longer than max.
// Only internal/changes may call it (a test in internal/core holds this): it is
// how earlier file contents reach the screen.
func Blob(ctx context.Context, store *trust.Store, folder, id string, max int) ([]byte, error) {
	return ask(ctx, store, folder, append(append([]string{}, catBlobArgs...), id), nil, max)
}

// Converted tells which of paths git changes on the way between the folder and
// its objects (a filter, another encoding, ident), so that comparing bytes
// says nothing. Line ends are not counted: the caller compares those itself.
func Converted(ctx context.Context, store *trust.Store, folder string, paths []string) (map[string]bool, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	in := []byte(strings.Join(paths, "\x00") + "\x00")
	out, err := ask(ctx, store, folder, checkAttrArgs, in, maxHistory)
	if err != nil {
		return nil, err
	}
	f := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(f)%3 != 0 {
		return nil, ErrUnreadable
	}
	found := map[string]bool{}
	unsure := map[string][]string{} // by the word given for filter
	for ; len(f) > 0; f = f[3:] {
		name, attr, val := f[0], f[1], f[2]
		if val == "unspecified" || val == "unset" {
			if attr == "filter" {
				unsure[val] = append(unsure[val], name)
			}
			continue
		}
		if attr == "filter" || attr == "ident" || attr == "working-tree-encoding" {
			found[name] = true
		}
	}
	// "filter=unset" is told in the same word as "-filter", and git does run a
	// filter of that name. Only the settings tell whether there is one.
	if len(unsure) == 0 {
		return found, nil
	}
	out, _, err = runHistory(ctx, store, folder, oddFilterArgs, nil, maxHistory)
	var exit interface{ ExitCode() int }
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1: none
		if isGitFailure(err) {
			err = ErrUnreadable
		}
		return nil, err
	}
	for val, names := range unsure {
		if bytes.Contains(out, []byte("filter."+val+".")) {
			for _, n := range names {
				found[n] = true
			}
		}
	}
	return found, nil
}

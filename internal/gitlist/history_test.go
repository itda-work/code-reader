package gitlist

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itda-work/code-reader/internal/trust"
)

const someHash = "0123456789abcdef0123456789abcdef01234567"

// loggingGit puts a git in front of PATH that writes its arguments to the
// returned file and then is the real git.
func loggingGit(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return log
}

func logged(log string) int {
	b, _ := os.ReadFile(log)
	return strings.Count(string(b), "\n")
}

// Test 3: what is not on the list never starts git.
func TestAllowList(t *testing.T) {
	log := loggingGit(t)
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	os.MkdirAll(dir, 0o755)
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	store := trust.NewStore(filepath.Join(base, "data"))
	if err := store.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	r, ok := Discover(dir)
	if !ok {
		t.Fatal("no repository")
	}
	ctx := context.Background()
	n := logged(log)
	if n == 0 {
		t.Fatal("control: the logging git was not used")
	}
	refused := [][]string{
		nil, {""}, {"status"}, {"log"}, {"cat-file", "-p", "HEAD"}, {"diff"}, {"show"}, {"fetch"}, {"config", "x.y", "z"},
		{"config", "-z", "--name-only", "--get-regexp", "."}, append(slices.Clone(oddFilterArgs), "x"),
		{"ls-files"}, {"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--recurse-submodules"},
		{"rev-parse", "HEAD"}, {"rev-parse", "--verify", "HEAD"}, {"rev-parse", "--git-dir"},
		{"-c", "alias.x=!true", "x"},
		{"blame", "a.rs"},
		{"blame", "--porcelain", someHash, "--", "a.rs"},                                           // no --no-textconv
		{"blame", "--no-textconv", someHash, "--", "a.rs"},                                         // no --porcelain
		{"blame", "--no-textconv", "--porcelain", "--", "a.rs"},                                    // the work tree
		{"blame", "--no-textconv", "--porcelain", "HEAD", "--", "a.rs"},                            // not a hash
		{"blame", "--no-textconv", "--porcelain", someHash[:12], "--", "a.rs"},                     // a short one
		{"blame", "--no-textconv", "--porcelain", someHash, "a.rs"},                                // no --
		{"blame", "--no-textconv", "--porcelain", someHash, "--", "../a.rs"},                       // leaves
		{"blame", "--no-textconv", "--porcelain", someHash, "--", "/a.rs"},                         //
		{"blame", "--no-textconv", "--porcelain", "--contents", "-", someHash, "--", "a.rs"},       // work tree text
		{"blame", "--textconv", "--no-textconv", "--porcelain", someHash, "--", "a.rs"},            //
		{"blame", noIgnoreRevs, noIgnoreRevs, "--no-textconv", "--porcelain", someHash, "--", "a"}, //
		{"-c", "core.precomposeUnicode=false", "log"},
		{"-c", "core.precomposeUnicode=false"},
		{"-c", "core.precomposeUnicode=false", "blame", "--no-textconv", "--porcelain", "HEAD", "--", "a.rs"},
		{"-c", "core.precomposeUnicode=true", "blame", "--no-textconv", "--porcelain", someHash, "--", "a.rs"},
		{"-c", "core.fsmonitor=x", "blame", "--no-textconv", "--porcelain", someHash, "--", "a.rs"},
		// these put work tree files through the repository's filters
		{"status", "--porcelain"}, {"diff", "--no-ext-diff"}, {"diff-files", "--raw", "-z"}, {"ls-files", "-m", "-z"},
		{"diff-index", "--raw", "-z", "--no-renames", "--ignore-submodules=all", someHash, "--"},
		{"diff-tree", "-r", "-z", someHash},
		{"cat-file", "--filters", someHash}, {"cat-file", "--textconv", someHash}, {"cat-file", "--batch"},
		{"cat-file", "blob"}, {"cat-file", "blob", "HEAD"}, {"cat-file", "blob", someHash[:12]}, {"cat-file", "blob", someHash, someHash},
		{"cat-file", "blob", someHash + ":a.rs"}, {"cat-file", "blob", strings.ToUpper(someHash)},
		{"ls-tree", "-r", "-z", "HEAD"}, {"ls-tree", "-r", "-z", someHash[:12]}, {"ls-tree", "-r", "-z", someHash, "../x"}, {"ls-tree", "-r", someHash},
		{"ls-files", "-v"}, {"ls-files", "-v", "-z", "--recurse-submodules"},
		append(slices.Clone(logArgs), "HEAD", "--"), append(slices.Clone(logArgs), someHash), append(slices.Clone(logArgs), someHash, "--", "a.rs"),
		append(slices.Clone(moreLogArgs), "HEAD", "--"), append(slices.Clone(moreLogArgs), someHash, "--", "a.rs"),
		append(logOf(101), someHash, "--"), append(logOf(10_000), someHash, "--"), append(logOf(-1), someHash, "--"),
		{"log", "-z", "--format=%G?", someHash, "--"},
		append(slices.Clone(messageArgs), someHash), append(slices.Clone(messageArgs), "HEAD", "--"), append(slices.Clone(messageArgs), someHash[:12], "--"),
		append(slices.Clone(messageArgs), someHash, "--", "a.rs"), append(slices.Clone(messageArgs), "-p", someHash, "--"),
		append(slices.Clone(messageArgs), "--show-signature", someHash, "--"), append(slices.Clone(messageArgs), someHash, someHash, "--"),
		{"log", "-n", "2", "--no-show-signature", "--encoding=UTF-8", "--format=%B", someHash, "--"},
		{"log", "-n", "1", "--encoding=UTF-8", "--format=%B", someHash, "--"},
		{"log", "-n", "1", "--no-show-signature", "--format=%B", someHash, "--"},
		{"log", "-n", "1", "--no-show-signature", "--encoding=UTF-8", "--format=%G?", someHash, "--"},
		{"log", "-n", "1", "--no-show-signature", "--encoding=UTF-8", "--format=%B%(trailers)", someHash, "--"},
		{"check-attr", "-z", "--stdin", "-a"}, {"check-attr", "filter", "a.rs"}, append(slices.Clone(checkAttrArgs), "a.rs"),
	}
	for _, args := range refused {
		if cmd, err := Command(ctx, r, dir, args...); cmd != nil || !errors.Is(err, ErrNotAllowed) {
			t.Errorf("Command(%q) = %v, %v", args, cmd, err)
		}
		if _, _, err := runHistory(ctx, store, dir, args, nil, maxHistory); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("runHistory(%q): %v", args, err)
		}
	}
	history := [][]string{
		revParseHead, revParseShallow,
		{"blame", "--no-textconv", "--porcelain", someHash, "--", "a.rs"},
		{"-c", "core.precomposeUnicode=false", "blame", noIgnoreRevs, "--no-textconv", "--porcelain", someHash, "--", "a.rs"},
		{"blame", noIgnoreRevs, "--no-textconv", "--porcelain", someHash, "--", ":(top)a.rs"},
		{"ls-tree", "-r", "-z", someHash}, {"cat-file", "blob", someHash}, sparseArgs, checkAttrArgs, oddFilterArgs,
		append(logOf(100), someHash, "--"), append(logOf(1000), someHash, "--"), append(slices.Clone(messageArgs), someHash, "--"),
		{"cat-file", "blob", strings.Repeat("ab", 32)}, // a SHA-256 repository
	}
	untrusted := trust.NewStore(filepath.Join(base, "other-data"))
	for _, args := range history {
		if cmd, err := Command(ctx, r, dir, args...); cmd != nil || !errors.Is(err, ErrNotTrusted) {
			t.Errorf("Command(%q) should not build a history command: %v", args, err)
		}
		for _, s := range []*trust.Store{nil, untrusted} {
			if _, _, err := runHistory(ctx, s, dir, args, nil, maxHistory); !errors.Is(err, ErrNotTrusted) {
				t.Errorf("untrusted runHistory(%q): %v", args, err)
			}
		}
	}
	for _, c := range []struct {
		args []string
		in   string
	}{
		{revParseHead, "a.rs\x00"}, {[]string{"cat-file", "blob", someHash}, someHash + "\n"}, {lsFilesArgs, "a.rs\x00"},
		{checkAttrArgs, "../x\x00"}, {checkAttrArgs, "/etc/hosts\x00"}, {checkAttrArgs, "a.rs\x00../x\x00"},
		{checkAttrArgs, "a.rs"}, {checkAttrArgs, "a.rs\x00\x00"}, {checkAttrArgs, "\x00"}, {checkAttrArgs, "a/./b\x00"},
	} {
		if _, _, err := runHistory(ctx, store, dir, c.args, []byte(c.in), maxHistory); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("input %q to %q: %v", c.in, c.args, err)
		}
	}
	if _, err := Marks(untrusted, dir); !errors.Is(err, ErrNotTrusted) {
		t.Errorf("Marks in a folder not trusted: %v", err)
	}
	if got := logged(log); got != n {
		t.Fatalf("git was started %d times for refused commands", got-n)
	}
	// control: what is on the list does start git
	if _, err := Command(ctx, r, dir, lsFilesArgs...); err != nil {
		t.Errorf("ls-files: %v", err)
	}
	for _, args := range history {
		runHistory(ctx, store, dir, args, nil, maxHistory)
	}
	if out, _, err := runHistory(ctx, store, dir, checkAttrArgs, []byte("a.rs\x00한글/b c.py\x00"), maxHistory); err != nil || !strings.Contains(string(out), "한글/b c.py") {
		t.Errorf("control: check-attr with names: %q %v", out, err)
	}
	if got := logged(log); got != n+len(history)+1 {
		t.Fatalf("control: git was started %d times, want %d", got-n, len(history)+1)
	}
}

func TestParsePorcelain(t *testing.T) {
	h2 := strings.Repeat("ab", 20)
	out := someHash + " 1 1 2\nauthor Ann\nauthor-mail <ann@example.com>\nauthor-time 100\nsummary one\nboundary\nfilename a\n\tx\n" +
		someHash + " 2 2\n\tauthor Mallory\n" +
		h2 + " 3 3 1\nauthor Bo\nauthor-time 200\nsummary two\nprevious " + someHash + " a\nfilename a\n\t\n"
	b, err := parsePorcelain([]byte(out))
	if err != nil || len(b.Lines) != 3 || len(b.Commits) != 2 {
		t.Fatalf("%+v %v", b, err)
	}
	if c := b.Commits[0]; c.Author != "Ann" || c.Time != 100 || c.Subject != "one" || !c.Boundary {
		t.Errorf("%+v", c)
	}
	if b.Commits[1].Boundary || string(b.Lines[1].Text) != "author Mallory" || b.Lines[2].Commit != 1 || len(b.Lines[2].Text) != 0 {
		t.Errorf("%+v", b)
	}
	for _, bad := range []string{"x\n", someHash + " 1 1 1\nauthor A\n", someHash + " 1 2 1\n\tx\n"} {
		if _, err := parsePorcelain([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if b, err := parsePorcelain(nil); err != nil || len(b.Lines) != 0 {
		t.Errorf("an empty file: %+v %v", b, err)
	}
}

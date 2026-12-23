package chat

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// secretNames are the file and folder names whose contents never go into a
// conversation. This is the only list: Claude Code's file tools get it as deny
// rules, and what the app itself attaches to a question is checked against it.
// Upper and lower case are the same (macOS opens .ENV as .env; see fold).
//
// The examples (.env.example and the like) are refused too: a deny rule has no
// way to let some of what it covers through.
var secretNames = []string{
	".env", ".env.*",
	"*.pem", "*.key", "*.p12", "*.pfx",
	"id_rsa*", "id_ed25519*",
	".netrc", ".npmrc", ".pypirc",
	"credentials*",
	".git",
}

// Secret reports whether rel, a path inside the opened folder, is on the list
// or inside a folder that is.
func Secret(rel string) bool {
	for _, seg := range strings.Split(fold(rel), "/") {
		for _, name := range secretNames {
			if ok, _ := path.Match(name, seg); ok {
				return true
			}
		}
	}
	return false
}

// fold makes names equal that the disk takes for equal. Lower case alone is not
// enough: APFS also opens "credentials" as "credential\u017f" (the long s), so
// a letter outside ASCII that folds to one inside becomes that one.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < unicode.MaxASCII {
				return unicode.ToLower(f)
			}
		}
		return unicode.ToLower(r)
	}, s)
}

// The app's data folder is closed as a whole. It has the texts of files the
// user read, of every repository, and a folder that holds it (the home folder)
// can be opened.

var errData = errors.New("chat: the data folder cannot be found")

// within gives where in dir the real path p is ("" for dir itself). Folders are
// compared as the disk knows them, whatever case or name they are written in.
func within(dir, p string) (rel string, ok bool) {
	want, err := os.Stat(dir)
	if err != nil {
		return "", false
	}
	for {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, want) {
			return rel, true
		}
		up := filepath.Dir(p)
		if up == p {
			return "", false
		}
		rel, p = path.Join(filepath.Base(p), rel), up
	}
}

var unplain = regexp.MustCompile(`[^A-Za-z0-9._/-]+`)

// dataName is the data folder as a name for denyRules: "" when it is not in
// root (nothing outside root can be read), "*", all, when root is in it.
// What could mean something in a rule, or be spelled in two ways, becomes "*",
// which closes too much rather than too little.
func dataName(root, data string) (string, error) {
	abs, err := filepath.Abs(data)
	if err != nil || data == "" {
		return "", errData
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errData
	}
	if _, ok := within(real, root); ok {
		return "*", nil
	}
	rel, _ := within(root, real)
	return unplain.ReplaceAllString(rel, "*"), nil
}

// denyRules is the list, and more, as Claude Code's permission rules. A Read
// rule covers Glob and Grep too, follows links, and does not tell upper from
// lower case (measured: tools/chat/real.py).
func denyRules(more ...string) []string {
	var out []string
	for _, name := range slices.Concat(secretNames, more) {
		out = append(out, "Read(**/"+name+")", "Read(**/"+name+"/**)")
	}
	return out
}

package chat

import (
	"path"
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

// denyRules is the list as Claude Code's permission rules. A Read rule covers
// Glob and Grep too, follows links, and does not tell upper from lower case
// (measured: tools/chat/real.py).
func denyRules() []string {
	var out []string
	for _, name := range secretNames {
		out = append(out, "Read(**/"+name+")", "Read(**/"+name+"/**)")
	}
	return out
}

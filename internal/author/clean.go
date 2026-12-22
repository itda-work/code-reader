package author

import (
	"strings"
	"unicode"
)

// maxText is how many characters of a name or a subject are shown.
const maxText = 24

const (
	zwnj = '\u200c'
	zwj  = '\u200d'
)

// Clean makes text a repository chose fit to show on one line: control
// characters and direction marks are taken out, runs of space become one
// space, and what is longer than maxText characters is cut with "…".
func Clean(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToValidUTF8(s, "\ufffd") {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		// Cf holds the direction marks and other invisible characters; the
		// joiners stay, scripts and emoji need them
		if unicode.IsControl(r) || (unicode.Is(unicode.Cf, r) && r != zwj && r != zwnj) {
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	rs := []rune(b.String())
	if len(strings.Trim(b.String(), string([]rune{zwj, zwnj}))) == 0 {
		return ""
	}
	if len(rs) <= maxText {
		return string(rs)
	}
	cut := maxText - 1
	// not inside a character made of several code points
	for cut > 1 && (joins(rs[cut]) || rs[cut-1] == zwj) {
		cut--
	}
	return strings.TrimRight(string(rs[:cut]), " ") + "…"
}

// joins reports whether r belongs to the character before it: a combining mark,
// a joiner, a skin tone, or a decomposed Hangul vowel or final.
func joins(r rune) bool {
	return unicode.Is(unicode.M, r) || r == zwj || r == zwnj ||
		(r >= 0x1f3fb && r <= 0x1f3ff) || (r >= 0x1160 && r <= 0x11ff)
}

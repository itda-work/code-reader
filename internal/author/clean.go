package author

import (
	"strings"
	"unicode"
)

// How many characters are shown of a name (at the end of a code line) and of a
// commit's subject (in the tooltip).
const (
	maxName    = 24
	maxSubject = 72
)

const (
	zwnj = '\u200c'
	zwj  = '\u200d'
)

// Clean makes text a repository chose fit to show on one line: control
// characters and direction marks are taken out, runs of space become one
// space, and what is longer than limit characters is cut with "…".
func Clean(s string, limit int) string {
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
	if len(strings.Trim(b.String(), string([]rune{zwj, zwnj}))) == 0 {
		return ""
	}
	return Cut(b.String(), limit)
}

// Cut makes s no longer than limit characters, with "…" at the end of what was
// longer.
func Cut(s string, limit int) string {
	rs := []rune(s)
	if len(rs) <= limit {
		return s
	}
	cut := limit - 1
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

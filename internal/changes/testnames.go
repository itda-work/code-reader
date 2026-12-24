package changes

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
)

// The names of tests in a text, found by the shape of their lines. This is no
// parser: what looks like a test inside a string counts as one.

// testPath is TEST in the screen's changes.svelte.ts. Both are tried against
// testdata/testpaths.json.
var testPath = regexp.MustCompile(`(^|/)(tests?|__tests__|testdata|specs?|e2e|fixtures?)/|(^|/)(test_[^/]*|conftest\.py)$|[._-](test|spec)s?\.[^/.]+$`)

func isTestPath(p string) bool {
	return testPath.MatchString(strings.Map(func(r rune) rune { // ASCII only, as in the screen's
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, p))
}

// testName is a test: its name, the line that is on, and its text with the
// attributes or decorators above, which begin on line first.
type testName struct {
	name  string
	line  int
	first int
	text  string
}

var (
	rustTest = regexp.MustCompile(`^\s*#\[\s*(?:\w+\s*::\s*)*(?:test|rstest|test_case|quickcheck|\w+_test)\s*[\](]`)
	rustFn   = regexp.MustCompile(`\bfn\s+(?:r#)?([\p{L}\p{M}\p{N}_]+)`)
	pyTest   = regexp.MustCompile(`^\s*(?:async\s+)?def\s+(test_[\p{L}\p{M}\p{N}_]*)`)
	goTest   = regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?(Test[\p{L}\p{M}\p{N}_]*)\s*\(`)
	jsTest   = regexp.MustCompile("(?m)^[ \\t]*(?:test|it)(?:\\.(?:only|skip|todo|concurrent|sequential|serial|fails|failing|fixme|slow|(?:each|for|runIf|skipIf)\\s*(?:<[^\\n]*?>\\s*)?(?:`[^`]*`|" + parens(4) + ")))*" +
		"\\s*\\(\\s*(?:\"((?:[^\"\\\\\\n]|\\\\.)*)\"|'((?:[^'\\\\\\n]|\\\\.)*)'|`((?:[^`\\\\]|\\\\.)*)`)")
	jsQuoted = regexp.MustCompile("\\\\([\"'`\\\\])")
)

// parens matches a pair of parentheses with up to n pairs inside of each other.
func parens(n int) string {
	in := "\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*'|`(?:[^`\\\\]|\\\\.)*`|[^()]"
	if n > 0 {
		in += "|" + parens(n-1)
	}
	return "\\((?:" + in + ")*\\)"
}

// testLang is the kind of test a file can hold, "" for none.
func testLang(p string) string {
	switch ext := strings.ToLower(path.Ext(p)); ext {
	case ".rs":
		return "rust" // tests are written next to the code
	case ".go":
		if strings.HasSuffix(p, "_test.go") {
			return "go"
		}
	case ".py":
		if isTestPath(p) {
			return "python"
		}
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		if isTestPath(p) {
			return "js"
		}
	}
	return ""
}

// testsIn finds the tests of a text.
func testsIn(lang, text string) []testName {
	lines := screenLines(text)
	var out []testName
	add := func(first, i int, name string) {
		out = append(out, testName{name: name, line: i + 1, first: first + 1})
	}
	switch lang {
	case "rust":
		marked, open, first := false, 0, 0 // open: brackets of an attribute that goes on
		for i, l := range lines {
			if (!marked || open > 0) && rustTest.MatchString(l) { // also after an attribute that never seemed to end
				marked, open, first = true, 0, i
			}
			if !marked {
				continue
			}
			rest := strings.TrimSpace(l)
			for open > 0 || strings.HasPrefix(rest, "#[") {
				if rest, open = pastAttr(rest, open); open > 0 {
					break
				}
			}
			if strings.HasPrefix(rest, "//") {
				continue
			}
			if m := rustFn.FindStringSubmatch(rest); m != nil {
				add(first, i, m[1])
				marked = false
			} else if strings.ContainsAny(rest, "{};") {
				marked = false // the attribute was of something else
			}
		}
	case "python", "go":
		re := pyTest
		if lang == "go" {
			re = goTest
		}
		for i, l := range lines {
			if m := re.FindStringSubmatch(l); m != nil && m[1] != "TestMain" {
				first := i
				if lang == "python" {
					first = decorated(lines, i)
				}
				add(first, i, m[1])
			}
		}
	case "js":
		joined := strings.Join(lines, "\n")
		line, seen := 0, 0
		for _, m := range jsTest.FindAllStringSubmatchIndex(joined, -1) {
			for g := 2; g < len(m); g += 2 {
				if m[g] >= 0 {
					line += strings.Count(joined[seen:m[0]], "\n")
					seen = m[0]
					add(line, line, jsQuoted.ReplaceAllString(joined[m[g]:m[g+1]], "$1"))
				}
			}
		}
	}
	for i := range out {
		end := len(lines)
		if i+1 < len(out) {
			end = out[i+1].first - 1
		}
		from := out[i].line - 1
		out[i].text = strings.Join(lines[out[i].first-1:max(from+1, testEnd(lang, lines, from, end))], "\n")
	}
	return out
}

// rustChar is a character of Rust; a lifetime has no second quote.
var rustChar = regexp.MustCompile(`^'(?:[^\\']|\\.)'`)

// pastAttr gives what follows the Rust attribute that s begins with, or goes on
// with when open brackets of it are left, and how many are open after s.
func pastAttr(s string, open int) (string, int) {
	quoted := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quoted && c == '\\':
			i++
		case !quoted && c == '\'':
			i += max(len(rustChar.FindString(s[i:])), 1) - 1
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[':
			open++
		case c == ']':
			if open--; open == 0 {
				return strings.TrimSpace(s[i+1:]), 0
			}
		}
	}
	return "", open
}

func deep(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }

// decorated is the first line of the decorators above the def on line at.
func decorated(lines []string, at int) int {
	first, own := at, deep(lines[at])
	for i := at - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || deep(lines[i]) < own || deep(lines[i]) == own && !strings.ContainsAny(l[:1], "@#)]}") {
			break
		}
		if l[0] == '@' && deep(lines[i]) == own {
			first = i
		}
	}
	return first
}

// longQuote begins a string that may hold line breaks.
var longQuote = map[string]*regexp.Regexp{
	"python": regexp.MustCompile(`"""|'''`), "rust": regexp.MustCompile(`\bb?r#*"`), "go": regexp.MustCompile("`"), "js": regexp.MustCompile("`"),
}

// longString tells what would end the string that is open after the line l, when
// open would end the one that was open before it; "" for none.
func longString(lang, l, open string) string {
	for {
		if open != "" {
			i := strings.Index(l, open)
			if i < 0 {
				return open
			}
			l = l[i+len(open):]
		}
		at := longQuote[lang].FindStringIndex(l)
		if at == nil {
			return ""
		}
		open, l = l[at[0]:at[1]], l[at[1]:]
		if lang == "rust" {
			open = `"` + strings.Repeat("#", strings.Count(open, "#"))
		}
	}
}

// testEnd is the line after the test that begins at from, by its indent, and
// never more than end.
func testEnd(lang string, lines []string, from, end int) int {
	own, inside, open := deep(lines[from]), false, longString(lang, lines[from], "")
	for i := from + 1; i < end; i++ {
		l := strings.TrimSpace(lines[i])
		within := open != ""
		open = longString(lang, lines[i], open)
		if l == "" || within || lang == "python" && l[0] == '#' {
			continue
		}
		if deep(lines[i]) > own {
			inside = true
			continue
		}
		switch {
		case lang == "js" && strings.ContainsAny(l[:1], ")}") && strings.HasSuffix(l, "{"), lang != "js" && l[0] == ')', l == "{": // the head goes on
		case lang == "python":
			return i
		case strings.HasPrefix(l, "}"), strings.HasPrefix(l, ")"):
			return i + 1
		case !inside:
			return i // all on one line
		}
	}
	return end
}

// hasWord tells whether word is in text and not a part of a longer one.
func hasWord(text, word string) bool {
	part := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for at := 0; ; {
		i := strings.Index(text[at:], word)
		if i < 0 {
			return false
		}
		i += at
		l, _ := utf8.DecodeLastRuneInString(text[:i])
		r, _ := utf8.DecodeRuneInString(text[i+len(word):])
		if !part(l) && !part(r) {
			return true
		}
		_, n := utf8.DecodeRuneInString(text[i:])
		at = i + n
	}
}

var jsSuffix = regexp.MustCompile(`\.(?:test|spec)$`)

// isPair tells whether test is the test file of the source file p by its name:
// foo_test.go for foo.go, foo.test.ts for foo.ts, test_foo.py for foo.py. One
// that lies next to other sources is theirs; a folder of tests is for all.
func isPair(p, test string) bool {
	lang := testLang(test)
	dir, base := path.Split(p)
	in, name := path.Split(test)
	stem := func(s string) string { return strings.TrimSuffix(s, path.Ext(s)) }
	near := dir == in || isTestPath(in)
	switch ext := strings.ToLower(path.Ext(base)); lang {
	case "go":
		return ext == ".go" && dir == in && stem(name) == stem(base)+"_test"
	case "python":
		return ext == ".py" && near && stem(name) == "test_"+stem(base)
	case "js":
		s := stem(name)
		cut := jsSuffix.ReplaceAllString(s, "")
		switch ext {
		case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".svelte", ".vue":
			return cut != s && near && (cut == stem(base) || cut == base) // also changes.svelte.ts, Pane.svelte
		}
	}
	return false
}

// maxHeld bounds the texts of tests that are remembered for a set; what is past
// it is read again.
const maxHeld = 64 << 20

// newTests names the tests of the set that the change added and that speak of
// the declaration name, or belong to the file p when name is "". hunks are the
// changes of the declaration.
func (b *Inbox) newTests(ctx context.Context, known *facts, set Set, p, name string, hunks []Hunk) ([]NewTest, int, error) {
	if name == "_" { // Rust's name for none
		return nil, 0, nil
	}
	var files []File
	for _, f := range set.Files {
		if testLang(f.Path) != "" && (f.Kind == Added || f.Kind == Changed || f.Kind == Type) && (name != "" || isPair(p, f.Path)) {
			files = append(files, f)
		}
	}
	found := make([][]NewTest, len(files))
	err := spread(ctx, len(files), func(ctx context.Context, i int) (err error) {
		found[i], err = b.testsOf(ctx, known, set, files[i], p, name, hunks)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	all := slices.Concat(found...)
	n := min(len(all), maxTests)
	return all[:n], len(all) - n, nil
}

func (b *Inbox) testsOf(ctx context.Context, known *facts, set Set, f File, p, name string, hunks []Hunk) ([]NewTest, error) {
	lang := testLang(f.Path)
	known.mu.Lock()
	tests, ok := known.tests[f.Path]
	known.mu.Unlock()
	if !ok {
		now, err := b.newSide(ctx, set, f)
		if err != nil {
			return nil, err
		}
		tests = testsIn(lang, textIn(now))
		size := 0
		for _, t := range tests {
			size += len(t.text)
		}
		known.mu.Lock()
		if known.held+size <= maxHeld {
			known.held += size
			known.tests[f.Path] = tests
		}
		known.mu.Unlock()
	}
	// a test is no reason for itself; one that only has its name is
	itself := func(t testName) bool {
		return f.Path == p && slices.ContainsFunc(hunks, func(h Hunk) bool { return h.NewFrom <= t.line && t.line <= h.NewTo })
	}
	var out []NewTest
	for _, t := range tests {
		if name == "" || hasWord(t.text, name) && !itself(t) {
			out = append(out, NewTest{Name: t.name, Path: f.Path, Line: t.line})
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	had, err := recall(known, known.had, f.Path, func() (map[string]bool, error) {
		old, _, err := b.committed(ctx, oldPath(f), f.old)
		names := map[string]bool{}
		if old != nil && old.Kind != repo.KindText {
			names = nil
		}
		for _, t := range testsIn(lang, textIn(old)) {
			names[t.name] = true
		}
		if errors.Is(err, gitlist.ErrUnreadable) { // not on this machine
			names, err = nil, nil
		}
		return names, err
	})
	if err != nil || had == nil { // what is new cannot be told
		return nil, err
	}
	out = slices.DeleteFunc(out, func(t NewTest) bool { return had[t.Name] })
	for i := range out {
		out[i].Name = author.Clean(out[i].Name, maxRowName)
	}
	return out, nil
}

// newSide is the new side of a file of the set; nil when it is not there now.
func (b *Inbox) newSide(ctx context.Context, set Set, f File) (*repo.File, error) {
	if set.Scope == Commits {
		now, _, err := b.committed(ctx, f.Path, f.new)
		return now, err
	}
	now, err := b.o.Repo.Exact(ctx, f.Path)
	if errors.Is(err, repo.ErrMoved) {
		return nil, nil // it is being written, and a new scan follows
	}
	return now.File, err
}

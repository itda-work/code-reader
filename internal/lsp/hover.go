package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/repo"
)

// What a server says about a name, and where in the file the same name is. Both
// are asked only of a server that is ready: while it loads, rust-analyzer gives
// types as {unknown} and other answers that are simply wrong.
//
// The text does not come through the door to files outside (outside.go). A
// server puts the value of a constant and the comment over it into its text,
// from whatever file the folder's settings lead it to.

const (
	maxHover      = 20_000 // UTF-16 units of markdown sent to the screen
	maxLinks      = 500    // places in one text
	maxHighlights = 5000
	// atOnce is how long the two may take: the pointer has moved on by then.
	atOnce = 3 * time.Second
)

// HoverAnswer is what the server says about the name at a place.
type HoverAnswer struct {
	State  AnswerState `json:"state"` // final only from a ready server
	Reason string      `json:"reason,omitempty"`
	Server Status      `json:"server"`
	// Text is markdown. Links to files are rewritten to "place:N", an index
	// into Places; no absolute path is left in a link. "" : nothing to say.
	Text      string     `json:"text"`
	Lang      string     `json:"lang"` // language of code blocks without a name
	Truncated bool       `json:"truncated"`
	Places    []Location `json:"places"` // through repo.Locate, as every answer
	Start     Position   `json:"start"`
	End       Position   `json:"end"`
}

// Highlight is one place in the file with the same name.
type Highlight struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
	Kind  string   `json:"kind"` // "read", "write" or "text" (not said)
}

// HighlightAnswer is the result of Highlights.
type HighlightAnswer struct {
	State     AnswerState `json:"state"`
	Reason    string      `json:"reason,omitempty"`
	Server    Status      `json:"server"`
	Hash      string      `json:"hash"`  // content the places are for
	Items     []Highlight `json:"items"` // sorted; at most 5000
	Truncated bool        `json:"truncated"`
}

// Hover asks what the name at name:at is. name is a file of the folder, or a
// library's file that an answer opened (prepareAny).
func (m *Manager) Hover(ctx context.Context, name string, at Position) HoverAnswer {
	said := m.askAt(ctx, "textDocument/hover", "hoverProvider", name, at, false)
	out := HoverAnswer{State: said.state, Reason: said.reason, Server: said.server, Lang: string(said.server.Lang),
		Places: []Location{}, Start: at, End: at}
	var res struct {
		Contents json.RawMessage `json:"contents"`
		Range    *lspRange       `json:"range"`
	}
	if json.Unmarshal(said.raw, &res) != nil || len(res.Contents) == 0 {
		return out
	}
	if res.Range != nil {
		out.Start, out.End = toPos(res.Range.Start), toPos(res.Range.End)
	}
	out.Text, out.Places = m.placeLinks(hoverText(res.Contents))
	out.Text, out.Truncated = cutText(m.hidePaths(out.Text), maxHover)
	return out
}

// Highlights asks where in the file the name at name:at is.
func (m *Manager) Highlights(ctx context.Context, name string, at Position) HighlightAnswer {
	said := m.askAt(ctx, "textDocument/documentHighlight", "documentHighlightProvider", name, at, true)
	out := HighlightAnswer{State: said.state, Reason: said.reason, Server: said.server, Hash: said.hash, Items: []Highlight{}}
	var res []struct {
		Range lspRange `json:"range"`
		Kind  int      `json:"kind"`
	}
	json.Unmarshal(said.raw, &res)
	kinds := map[int]string{2: "read", 3: "write"}
	if said.server.Server == "vtsls" {
		// It sends VS Code's numbers, which are one less. An answer with a 3 in
		// it would be from a version that does not.
		most := 0
		for _, h := range res {
			most = max(most, h.Kind)
		}
		if most < 3 {
			kinds = map[int]string{1: "read", 2: "write"}
		}
	}
	for _, h := range res {
		out.Items = append(out.Items, Highlight{Start: toPos(h.Range.Start), End: toPos(h.Range.End), Kind: cmp.Or(kinds[h.Kind], "text")})
	}
	order := func(a, b Position) int { return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Col, b.Col)) }
	rank := func(h Highlight) int { return strings.Index("write read text", h.Kind) }
	slices.SortFunc(out.Items, func(a, b Highlight) int {
		return cmp.Or(order(a.Start, b.Start), order(a.End, b.End), cmp.Compare(rank(a), rank(b)))
	})
	out.Items = slices.CompactFunc(out.Items, func(a, b Highlight) bool { return a.Start == b.Start && a.End == b.End })
	if len(out.Items) > maxHighlights {
		out.Items, out.Truncated = out.Items[:maxHighlights], true
	}
	return out
}

// said is an answer about a place in a file. raw is set only when it is final.
type said struct {
	state  AnswerState
	reason string
	server Status
	raw    json.RawMessage
	hash   string // the content the answer is for, when asked for
}

// askAt asks a ready server one question about a place in a file. With hashed the
// answer names its content, and is asked for again when that changed on the way.
func (m *Manager) askAt(ctx context.Context, method, capName, name string, at Position, hashed bool) said {
	no := func(st Status, reason string) said {
		return said{state: AnswerUnavailable, reason: m.hidePaths(reason), server: st}
	}
	for try := 0; ; try++ {
		s, st, ok := m.prepareAny(ctx, name)
		switch {
		case !ok && st.State != StateStarting && st.State != StateIndexing:
			return no(st, unavailable(st))
		case !ok || stateFor(st) == AnswerCounting:
			return said{state: AnswerCounting, server: st}
		case !s.hasCap(capName):
			return no(st, st.Server+"은(는) 이것을 주지 않습니다.")
		case stateFor(st) != AnswerFinal:
			return no(st, st.Server+"은(는) 준비되었는지 알리지 않습니다. 준비되기 전의 답은 틀릴 수 있어 묻지 않습니다.")
		}
		hash := ""
		if hashed {
			if hash = m.contentOf(s, name); hash == "" {
				return no(st, "글로 보이는 파일이 아닙니다.")
			}
		}
		var raw json.RawMessage
		qctx, cancel := context.WithTimeout(ctx, atOnce)
		err := s.call(qctx, method, map[string]any{"textDocument": map[string]any{"uri": s.uri(name)}, "position": m.toLSP(name, at)}, &raw)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return no(s.Status(), "언어 서버가 "+itoa(int(atOnce.Seconds()))+"초 안에 답하지 않았습니다.")
		}
		if err != nil {
			if empty, reason := s.failure(err); !empty {
				return no(s.Status(), reason)
			}
		}
		if st = s.Status(); stateFor(st) != AnswerFinal {
			return said{state: AnswerCounting, server: st}
		}
		if hashed && m.contentOf(s, name) != hash {
			if try < 3 {
				continue
			}
			return no(st, "파일이 계속 바뀌고 있습니다.")
		}
		return said{state: AnswerFinal, server: st, raw: raw, hash: hash}
	}
}

// contentOf is the hash of the content that a server answers for: what it was
// given of an open file, what is on disk of a library's. "" when it is no text.
func (m *Manager) contentOf(s *Server, name string) string {
	if filepath.IsAbs(name) {
		f, err := m.out.Read(name)
		if err != nil || f.Kind != repo.KindText {
			return ""
		}
		return f.Hash
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.docs[name]; d != nil {
		return d.hash
	}
	return ""
}

// hoverText makes one markdown text of the shapes a hover answer can have.
func hoverText(raw json.RawMessage) string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one
	}
	var many []json.RawMessage
	if json.Unmarshal(raw, &many) == nil {
		var parts []string
		for _, r := range many {
			if t := hoverText(r); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	var c struct{ Kind, Language, Value string }
	json.Unmarshal(raw, &c)
	switch {
	case c.Value == "" || c.Kind == "markdown":
		return c.Value
	case c.Language != "":
		return fenced(c.Language, c.Value)
	}
	return fenced("text", c.Value) // plain text: its letters are no markup
}

func fenced(lang, text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + lang + "\n" + strings.TrimSuffix(text, "\n") + "\n" + fence
}

var (
	// where a link, the definition of one, or an address in brackets begins
	linkStart = regexp.MustCompile(`\]\(\s*|(?m:^ {0,3}\[[^\]\n]+\]:\s*)|<(?i:file:)`)
	// a line that begins or ends a piece of code
	fenceLine = regexp.MustCompile("(?m)^ {0,3}(?:(```+)[^`\n]*|(~~~+).*)$")
	escaped   = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	// #27,6 (gopls), #4,14-4,19 (tsc), #L27
	linkPlace = regexp.MustCompile(`^L?(\d{1,9})(?:[,:C](\d{1,9}))?(?:-L?(\d{1,9})[,:C](\d{1,9}))?$`)
)

// placeLinks takes the addresses of files out of the links of a text and gives
// the places they lead to, in the order of the numbers in "place:N". A place in
// the folder has its path, by the same rules as every answer.
//
// A place outside can be opened (Source) only if another answer opened that file
// already. A link is not enough: nothing tells one that the server made from one
// that somebody wrote in a comment of the folder ([x](file:///...) goes through
// rust-analyzer, tsc and gopls as it is), and what may be read outside is not for
// the folder's text to choose.
func (m *Manager) placeLinks(text string) (string, []Location) {
	l := linker{m: m, places: []Location{}, seen: map[string]string{}}
	var b strings.Builder
	open := "" // the fence of the code we are in
	for text != "" {
		at := fenceLine.FindStringSubmatchIndex(text)
		if at == nil {
			at = []int{len(text), len(text), -1, -1, -1, -1}
		}
		before, line := text[:at[0]], text[at[0]:at[1]]
		if open == "" {
			before = l.rewrite(before)
		}
		b.WriteString(before)
		b.WriteString(line)
		text = text[at[1]:]
		fence := strings.TrimRight(strings.TrimSpace(line), "\r")
		switch mark := fence[:len(fence)-len(strings.TrimLeft(fence, "`~"))]; {
		case open == "":
			open = mark
		case strings.HasPrefix(mark, open) && mark == fence:
			open = ""
		}
	}
	return b.String(), l.places
}

type linker struct {
	m      *Manager
	places []Location
	seen   map[string]string // address -> "place:N"
}

// rewrite does it for text that is not code.
func (l *linker) rewrite(text string) string {
	var b strings.Builder
	for {
		at := linkStart.FindStringIndex(text)
		if at == nil {
			b.WriteString(text)
			return b.String()
		}
		head, rest := text[:at[1]], text[at[1]:]
		kind := opening(text[:at[0]+1])
		if kind == noLink { // \[x](file:///a.go): its letters are shown
			b.WriteString(head)
			text = rest
			continue
		}
		if text[at[0]] == '<' { // <file:///a.go>: a link without a text of its own
			end := strings.IndexAny(rest, "<>\n")
			if end < 0 || rest[end] != '>' {
				b.WriteString(head)
				text = rest
				continue
			}
			dest := text[at[0]+1:at[1]] + rest[:end]
			b.WriteString(text[:at[0]] + "[" + literal(baseOf(dest)) + "](" + l.place(dest) + ")")
			text = rest[end+1:]
			continue
		}
		dest, n := destination(rest)
		to := rest[:n]
		if kind == image { // its address is shown, not followed
			if isFile(dest) {
				to = url.PathEscape(baseOf(dest))
			}
		} else if p := l.place(dest); p != "" {
			to = p
		}
		b.WriteString(head)
		b.WriteString(to)
		text = rest[n:]
	}
}

// destination reads the address at the start of s, and how long it is there.
func destination(s string) (string, int) {
	if strings.HasPrefix(s, "<") {
		if end := strings.IndexAny(s[1:], "<>\n"); end >= 0 && s[1+end] == '>' {
			return unescape(s[1 : 1+end]), end + 2
		}
	}
	depth := 0
	for i, r := range s {
		switch {
		case unicode.IsSpace(r):
			return unescape(s[:i]), i
		case i > 0 && s[i-1] == '\\':
		case r == '(':
			depth++
		case r == ')':
			if depth--; depth < 0 {
				return unescape(s[:i]), i
			}
		}
	}
	return unescape(s), len(s)
}

func unescape(s string) string { return escaped.ReplaceAllString(s, "$1") }

// literal writes a name so that markdown takes none of its letters for markup.
func literal(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r < utf8.RuneSelf && unicode.In(r, unicode.P, unicode.S) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

const (
	link = iota
	image
	noLink
)

// opening tells what a mark that ends s (the "]" after a link's text, or "<")
// belongs to. A "[" that is not in s was before another link in the same text.
func opening(s string) int {
	escaped := func(i int) bool {
		n := i
		for n > 0 && s[n-1] == '\\' {
			n--
		}
		return (i-n)%2 == 1
	}
	last := len(s) - 1
	if escaped(last) {
		return noLink
	}
	kind, depth := link, 0
	for i := last; i >= 0 && s[last] == ']'; i-- {
		switch {
		case s[i] == '[' && escaped(i):
			if depth == 1 { // \[x]: only letters, unless a real one is before it
				kind = noLink
			}
		case s[i] == ']' && !escaped(i):
			depth++
		case s[i] == '[':
			if depth--; depth > 0 {
				continue
			}
			if i > 0 && s[i-1] == '!' && !escaped(i-1) {
				return image
			}
			return link
		}
	}
	return kind
}

func baseOf(dest string) string {
	u, err := url.Parse(dest)
	if err != nil {
		return "file"
	}
	return path.Base(u.Path)
}

// isFile tells whether an address is one of a file of this machine.
func isFile(dest string) bool {
	return len(dest) >= 5 && strings.EqualFold(dest[:5], "file:") || strings.HasPrefix(dest, "/") && !strings.HasPrefix(dest, "//")
}

// place gives "place:N" for the address of a file, "" for any other address.
func (l *linker) place(dest string) string {
	if !isFile(dest) {
		if strings.HasPrefix(dest, "place:") { // not one of ours: it leads nowhere
			return "place:"
		}
		return ""
	}
	if to := l.seen[dest]; to != "" {
		return to
	}
	u, err := url.Parse(dest)
	if err != nil || u.Path == "" || len(l.places) >= maxLinks {
		return "place:"
	}
	start, end := lspPos{}, lspPos{}
	if p := linkPlace.FindStringSubmatch(u.Fragment); p != nil {
		n := func(i int) int { v, _ := strconv.Atoi(p[i]); return max(v-1, 0) }
		start = lspPos{Line: n(1), Character: n(2)}
		if end = start; p[3] != "" {
			end = lspPos{Line: n(3), Character: n(4)}
		}
	}
	found := l.m.locationsWith([]lspLocation{{URI: fileURI(u.Path), Range: lspRange{Start: start, End: end}}}, func(Location) bool { return false })
	loc := found[0]
	if loc.abs != "" {
		loc.Source = l.m.opened(loc.abs)
	}
	to := "place:" + itoa(len(l.places))
	l.places = append(l.places, loc)
	l.seen[dest] = to
	return to
}

// hidePaths writes the folder's paths as the screen names them, and the home
// folder as ~, wherever they are in a text: tsc calls a module by its whole path,
// and a comment can hold any.
func (m *Manager) hidePaths(text string) string {
	root := anyWay(m.o.Repo.Path())
	text = replaceAt(regexp.MustCompile(root+"/"), text, "", func(before, after string) bool {
		b, _ := utf8.DecodeLastRuneInString(before)
		a, _ := utf8.DecodeRuneInString(after)
		return !strings.ContainsRune("/._-~%", b) && !isWord(b) && (isWord(a) || strings.ContainsRune("._-~@$%([+\\", a))
	})
	home, _ := os.UserHomeDir()
	real, _ := filepath.EvalSymlinks(home)
	for _, h := range []string{home, real} {
		if !filepath.IsAbs(h) || h == "/" {
			continue
		}
		text = replaceAt(regexp.MustCompile(anyWay(filepath.Clean(h))), text, "~", func(_, after string) bool { return !longerName(after) })
	}
	return text
}

// longerName reports whether a name goes on: /Users/me-too is not /Users/me.
func longerName(after string) bool {
	after = strings.TrimPrefix(after, `\`)
	r, n := utf8.DecodeRuneInString(after)
	if r == '.' { // the end of a sentence, or me.bak
		r, _ = utf8.DecodeRuneInString(after[n:])
		return isWord(r)
	}
	return isWord(r) || r == '-' || r == '%'
}

func isWord(r rune) bool {
	return r != utf8.RuneError && (r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r))
}

func replaceAt(re *regexp.Regexp, text, with string, ok func(before, after string) bool) string {
	var b strings.Builder
	last := 0
	for _, at := range re.FindAllStringIndex(text, -1) {
		if ok(text[:at[0]], text[at[1]:]) {
			b.WriteString(text[last:at[0]])
			b.WriteString(with)
			last = at[1]
		}
	}
	b.WriteString(text[last:])
	return b.String()
}

// anyWay is a pattern for a path as it is, with markdown's backslashes in it, or
// as in an address.
func anyWay(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r == '/' {
			b.WriteByte('/')
			continue
		}
		b.WriteString("(?:")
		if r < utf8.RuneSelf && unicode.In(r, unicode.P, unicode.S) {
			b.WriteString(`\\?`)
		}
		b.WriteString(regexp.QuoteMeta(string(r)) + "|(?i:")
		for _, c := range []byte(string(r)) {
			fmt.Fprintf(&b, "%%%02X", c)
		}
		b.WriteString("))")
	}
	return b.String()
}

// cutText cuts a text to at most n UTF-16 units, at the end of a line when there
// is one near.
func cutText(s string, n int) (string, bool) {
	used := 0
	for i, r := range s {
		used++
		if r > 0xffff {
			used++
		}
		if used > n {
			s = s[:i]
			if nl := strings.LastIndexByte(s, '\n'); nl > len(s)*4/5 {
				s = s[:nl+1]
			}
			return s, true
		}
	}
	return s, false
}

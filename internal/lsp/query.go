package lsp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/search"
)

func cacheKey(p string) string {
	sum := sha256.Sum256([]byte(p))
	// cargo takes what is in braces for variables of its own (build.build-dir)
	return strings.NewReplacer("{", "_", "}", "_").Replace(filepath.Base(p)) + "-" + hex.EncodeToString(sum[:6])
}

// Position is a place in a file: 1-based line, 0-based column in UTF-16 code
// units (what LSP and the screen's CodeMirror both count).
type Position struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Location is one place an answer points at.
type Location struct {
	// Path is the relative name inside the folder. Empty when Outside is set.
	Path string `json:"path,omitempty"`
	// Outside names a place outside the folder (home shown as ~). It is only
	// named; what may be opened there is in Source.
	Outside string `json:"outside,omitempty"`
	// Source is set when that place is a library's source file which
	// ReadOutside gives (#18; admit fills it).
	Source *outside.Source `json:"source,omitempty"`
	Start  Position        `json:"start"`
	End    Position        `json:"end"`
	// Preview is the text of the start line, read through repo.Read.
	Preview string `json:"preview,omitempty"`
	// abs is the path the server gave for a place outside, from which Source is
	// judged. It never leaves the core.
	abs string
	// imported: the place is in an import statement (read with Preview).
	imported bool
}

// AnswerState says how far an answer can be trusted.
type AnswerState string

const (
	AnswerFinal       AnswerState = "final"       // server ready: the complete answer
	AnswerCounting    AnswerState = "counting"    // server still indexing: ask again when it is ready
	AnswerProvisional AnswerState = "provisional" // server has no readiness signal: maybe incomplete
	AnswerUnavailable AnswerState = "unavailable" // no answer: see Reason
)

// Answer is the result of a navigation question.
type Answer struct {
	State   AnswerState `json:"state"`
	Reason  string      `json:"reason,omitempty"`
	Server  Status      `json:"server"`
	Items   []Location  `json:"items"`
	Outside int         `json:"outside"` // how many items are outside the folder

	by *Server // who gave the items, for admit
}

// Symbol is one entry of a file outline or of a symbol search.
type Symbol struct {
	Name      string   `json:"name"`
	Detail    string   `json:"detail,omitempty"`
	Kind      string   `json:"kind"`
	Container string   `json:"container,omitempty"`
	Location  Location `json:"location"`
	Children  []Symbol `json:"children,omitempty"`
}

// SymbolAnswer is the result of Outline and Symbols.
type SymbolAnswer struct {
	State   AnswerState `json:"state"`
	Reason  string      `json:"reason,omitempty"`
	Server  Status      `json:"server"`
	Symbols []Symbol    `json:"symbols"`
}

type lspPos struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}
type lspRange struct {
	Start lspPos `json:"start"`
	End   lspPos `json:"end"`
}
type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
	// LocationLink fields
	TargetURI            string   `json:"targetUri"`
	TargetSelectionRange lspRange `json:"targetSelectionRange"`
}

func toPos(p lspPos) Position { return Position{Line: p.Line + 1, Col: p.Character} }

// unavailable explains why a server cannot answer.
func unavailable(st Status) string {
	switch st.State {
	case StateUntrusted:
		return "이 폴더를 신뢰하지 않아 언어 서버를 띄우지 않았습니다."
	case StateMissing:
		if st.Message != "" {
			return st.Message
		}
		return "이 파일에는 언어 서버가 없습니다."
	case StateRestart, StateFailed:
		return "언어 서버가 멈췄습니다. " + st.Message
	case StateStopped:
		return "언어 서버가 꺼져 있습니다."
	}
	return st.Message
}

// prepare finds the server for rel and makes sure rel is open in it. A nil
// server comes with the answer to give instead.
func (m *Manager) prepare(ctx context.Context, rel string) (*Server, Status, bool) {
	if _, err := repo.CleanRel(rel); err != nil {
		return nil, Status{State: StateMissing, Message: "잘못된 경로입니다."}, false
	}
	s, st, ok := m.connect(ctx, LangOf(rel))
	if !ok {
		return nil, st, false
	}
	if err := s.Open(rel); err != nil {
		return nil, st, false
	}
	return s, s.Status(), true
}

// connect finds the server for l and waits until it can be asked.
func (m *Manager) connect(ctx context.Context, l Lang) (*Server, Status, bool) {
	find, only := m.Ensure, ctx.Value(runningOnly{}) != nil
	if only {
		find = m.running
	}
	s, st := find(l)
	if s == nil || only && st.State == StateRestart { // it is down: not waited for
		return nil, st, false
	}
	m.whenConnected(ctx, s)
	return s, s.Status(), s.connected()
}

type runningOnly struct{}

// RunningOnly makes a question that is asked with the context go to a server
// that runs already, or to none: a server runs what the folder names (build.rs).
// One starts when a file of its language is on the screen of a trusted folder
// (Viewed). A show of the conversation can bring that about; a question cannot.
func RunningOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, runningOnly{}, true)
}

// running is Ensure without starting anything.
func (m *Manager) running(l Lang) (*Server, Status) {
	if l == "" {
		return nil, Status{State: StateMissing}
	}
	if !m.Trusted() {
		return nil, Status{Lang: l, State: StateUntrusted}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.servers[l]; s != nil {
		return s, s.Status()
	}
	if miss, ok := m.missing[l]; ok {
		return nil, miss
	}
	return nil, Status{Lang: l, State: StateStopped}
}

func stateFor(st Status) AnswerState {
	switch st.State {
	case StateReady:
		return AnswerFinal
	case StateUnknown:
		return AnswerProvisional
	}
	return AnswerCounting
}

// question is one kind of navigation question.
type question struct {
	method, cap string
	extra       map[string]any
	needReady   bool // nothing is shown of an answer from before the server is ready
	// library: a library's file may be asked about too (prepareAny)
	library bool
	// want says for which places inside the folder the preview is read (nil: all)
	want func(Location) bool
}

func (m *Manager) navigate(ctx context.Context, q question, name string, at Position) Answer {
	prepare := m.prepare
	if q.library {
		prepare = m.prepareAny
	}
	s, st, ok := prepare(ctx, name)
	if !ok {
		if st.State == StateStarting || st.State == StateIndexing {
			return Answer{State: AnswerCounting, Server: st, Items: []Location{}}
		}
		return Answer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Items: []Location{}}
	}
	if !s.hasCap(q.cap) {
		return Answer{State: AnswerUnavailable, Reason: "언어 서버(" + st.Server + ")는 이 질문에 답하지 않습니다.", Server: st, Items: []Location{}}
	}
	state := stateFor(st)
	if q.needReady && state == AnswerCounting {
		// Before indexing ends a server answers with part of the uses and no
		// sign that it is partial (rust-analyzer gave 0 of 2). Do not show it.
		return Answer{State: AnswerCounting, Server: st, Items: []Location{}}
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": s.uri(name)},
		"position":     m.toLSP(name, at),
	}
	for k, v := range q.extra {
		params[k] = v
	}
	var raw json.RawMessage
	unsure := s.unsure()
	if err := s.call(ctx, q.method, params, &raw); err != nil {
		if s.holds() { // the question waited for the project, longer than one may
			return Answer{State: AnswerCounting, Server: s.Status(), Items: []Location{}}
		}
		empty, reason := s.failure(err)
		if !empty {
			return Answer{State: AnswerUnavailable, Reason: reason, Server: s.Status(), Items: []Location{}}
		}
	}
	// The state may have moved while asking.
	st = s.Status()
	state = stateFor(st)
	if q.needReady && state == AnswerCounting {
		return Answer{State: AnswerCounting, Server: st, Items: []Location{}}
	}
	locs := decodeLocations(raw)
	ans := Answer{State: state, Server: st, Items: m.locationsWith(locs, q.want), by: s}
	for _, it := range ans.Items {
		if it.Outside != "" {
			ans.Outside++
		}
	}
	if q.needReady && state == AnswerFinal {
		what := uses
		if q.method == "textDocument/implementation" {
			what = implementations
		}
		if why := cmp.Or(s.lacks(what, name), unsure); why != "" {
			ans.State, ans.Reason = AnswerProvisional, why
		}
	}
	return ans
}

// failure sorts a server's error. empty: it is how gopls says that there is
// nothing at the place, where other servers give null. Else reason is what to
// say. The words are gopls's; when it changes them, nothing found reads as an
// error again, and never the other way round.
func (s *Server) failure(err error) (empty bool, reason string) {
	if errors.Is(err, ErrTimeout) {
		return false, "언어 서버가 답하지 않습니다 (" + RequestTimeout.String() + " 넘음)."
	}
	var re *ResponseError
	if s.spec.Lang == Go && errors.As(err, &re) {
		has := func(words ...string) bool {
			return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(re.Message, w) })
		}
		if has("no package metadata for file", "no object found for", "no views") {
			return false, "이 파일은 지금 빌드에 들지 않아 답할 수 없습니다 (빌드 태그, 다른 운영체제, 읽지 못한 go.mod)."
		}
		if has("no identifier found", "identifier not found", "not a type name", "is not a function", "is a function, not a method", "not a type") {
			return true, ""
		}
	}
	return false, "언어 서버가 답하지 못했습니다: " + err.Error()
}

func decodeLocations(raw json.RawMessage) []lspLocation {
	var many []lspLocation
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	var one lspLocation
	if json.Unmarshal(raw, &one) == nil && (one.URI != "" || one.TargetURI != "") {
		return []lspLocation{one}
	}
	return nil
}

// toLSP turns a screen position into an LSP one. Both count UTF-16 code
// units; only the line base differs.
func (m *Manager) toLSP(_ string, p Position) lspPos {
	line := p.Line - 1
	if line < 0 {
		line = 0
	}
	col := p.Col
	if col < 0 {
		col = 0
	}
	return lspPos{Line: line, Character: col}
}

// locations filters and converts server locations, reading previews through
// repo.Read. Duplicates are dropped and the result is sorted by path and line.
func (m *Manager) locations(in []lspLocation) []Location {
	return m.locationsWith(in, nil)
}

// locationsWith is locations reading previews (and so files) only for the
// places want keeps; nil reads them all. A place inside the folder that want
// leaves out has its path and no preview.
func (m *Manager) locationsWith(in []lspLocation, want func(Location) bool) []Location {
	files := map[string][]string{}
	seen := map[string]bool{}
	out := []Location{}
	for _, l := range in {
		u, r := l.URI, l.Range
		if l.TargetURI != "" {
			u, r = l.TargetURI, l.TargetSelectionRange
		}
		loc := Location{Start: toPos(r.Start), End: toPos(r.End)}
		p, ok := uriPath(u)
		if rel, inside := m.o.Repo.Locate(p); ok && inside {
			loc.Path = rel
			if want == nil || want(loc) {
				lines, ok := files[rel]
				if !ok {
					if f, err := m.o.Repo.Read(rel); err == nil && f.Kind == repo.KindText {
						lines = strings.Split(f.Content, "\n")
					}
					files[rel] = lines
				}
				loc.read(lines)
			}
		} else {
			if ok {
				loc.abs = p
			} else {
				p = u
			}
			loc.Outside = outsideName(p)
		}
		key := loc.Path + "\x00" + loc.Outside + "\x00" + itoa(loc.Start.Line) + ":" + itoa(loc.Start.Col)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, loc)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Outside == "") != (b.Outside == "") {
			return a.Outside == ""
		}
		if a.Path+a.Outside != b.Path+b.Outside {
			return a.Path+a.Outside < b.Path+b.Outside
		}
		if a.Start.Line != b.Start.Line {
			return a.Start.Line < b.Start.Line
		}
		return a.Start.Col < b.Start.Col
	})
	return out
}

// outsideName writes a path outside the folder for the screen: home as ~.
func outsideName(p string) string {
	if home, _ := os.UserHomeDir(); home != "" && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

// read fills what is told of a place by the lines of its file.
func (l *Location) read(lines []string) {
	if strings.HasSuffix(cmp.Or(l.abs, l.Path), "node_modules/svelte/types/index.d.ts") {
		l.belowBlank(lines)
	}
	if i := l.Start.Line - 1; i >= 0 && i < len(lines) {
		l.Preview = preview(lines[i])
		l.imported = isImport(LangOf(l.Path), lines, l.Start)
	}
}

// belowBlank moves a place in Svelte's own types to where it is. svelteserver
// reads that file with the block declare module '*.svelte' {...} made blank, line
// ends and all, so all below (the runes: $state, $props) is given that many
// lines too high. A place that is a whole name is right as it is.
func (l *Location) belowBlank(lines []string) {
	name := func(line int) bool {
		if line < 1 || line > len(lines) || l.Start.Line != l.End.Line {
			return false
		}
		u := utf16.Encode([]rune(lines[line-1]))
		from, to := l.Start.Col, l.End.Col
		in := func(i int) bool { return i >= 0 && i < len(u) && (isWord(rune(u[i])) || u[i] == '$') }
		if from >= to || in(from-1) || in(to) {
			return false
		}
		for i := from; i < to; i++ {
			if !in(i) {
				return false
			}
		}
		return true
	}
	top := slices.IndexFunc(lines, func(s string) bool { return strings.HasPrefix(s, "declare module '*.svelte' {") })
	if top < 0 {
		return
	}
	n := slices.IndexFunc(lines[top:], func(s string) bool { return strings.HasPrefix(s, "}") })
	if n > 0 && l.Start.Line > top+1 && !name(l.Start.Line) && name(l.Start.Line+n) {
		l.Start.Line += n
		l.End.Line += n
	}
}

func itoa(n int) string {
	b := [20]byte{}
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func preview(s string) string {
	s = strings.TrimRight(s, "\r")
	units := 0
	for i, r := range s {
		if units += max(1, utf16.RuneLen(r)); units > 300 {
			return s[:search.WholeCut(s, i)] + "…"
		}
	}
	return s
}

func definition(library bool) question {
	return question{method: "textDocument/definition", cap: "definitionProvider", library: library}
}

// Definition asks where the symbol at name:at is defined. name is a file of the
// folder, or a library's file that an answer opened (prepareAny).
func (m *Manager) Definition(ctx context.Context, name string, at Position) Answer {
	a := m.navigate(ctx, definition(true), name, at)
	if a.Server.Lang == Go {
		a.Items = onePackagePlace(a.Items)
		a.Outside = countOutside(a.Items)
	}
	m.admit(a.by, a.Items, true)
	return a
}

// onePackagePlace keeps one place of a package: asked at an import path, gopls
// gives the package clause of each of its files. doc.go is the one written to be
// read, then the file named as the folder, then the first.
func onePackagePlace(in []Location) []Location {
	if len(in) < 2 {
		return in
	}
	name := func(l Location) string { return l.Path + l.Outside }
	dir, seen, best, rank := path.Dir(name(in[0])), map[string]bool{}, 0, 0
	folder, _, _ := strings.Cut(path.Base(dir), "@") // v2@v2.1.0 in the module cache
	for i, l := range in {
		f := name(l)
		if path.Dir(f) != dir || seen[f] || path.Ext(f) != ".go" {
			return in // not a package
		}
		seen[f] = true
		r := 0
		switch path.Base(f) {
		case "doc.go":
			r = 2
		case folder + ".go":
			r = 1
		}
		if r > rank {
			best, rank = i, r
		}
	}
	return in[best : best+1]
}

func countOutside(ls []Location) int {
	n := 0
	for _, l := range ls {
		if l.Outside != "" {
			n++
		}
	}
	return n
}

// References asks where the symbol at rel:at is used. The declaration itself
// and imports are left out, in every language but Go: rust-analyzer is told so
// (references.excludeImports), ty does not report imports, and what a server
// still gives in an import is dropped here (isImport). name can be a library's
// file that an answer opened (prepareAny), and the places outside can be opened.
// The count at the end of a declaration line (UseCounts) comes from the same
// referencesWith, but asks about the folder's files alone and opens nothing.
func (m *Manager) References(ctx context.Context, name string, at Position) Answer {
	a := m.referencesWith(ctx, name, at, true, nil)
	m.admit(a.by, a.Items, false)
	return a
}

// referencesWith is References reading previews only for the places want
// keeps (nil: all). Only those can be found to be imports and left out, so
// want must keep every place that may be an import line.
func (m *Manager) referencesWith(ctx context.Context, name string, at Position, library bool, want func(Location) bool) Answer {
	a := m.navigate(ctx, question{method: "textDocument/references", cap: "referencesProvider", needReady: true, library: library, want: want,
		extra: map[string]any{"context": map[string]any{"includeDeclaration": false}}}, name, at)
	if len(a.Items) > 0 && a.by.spec.Tsserver {
		m.dropDeclaration(ctx, name, at, library, &a)
	}
	dropImports(&a)
	if a.State == AnswerFinal && m.commonJS(name, a.Items) {
		a.State, a.Reason = AnswerProvisional, commonJSLack
	}
	return a
}

const commonJSLack = "module.exports로 내보낸 이름은 다른 파일의 사용처가 빠질 수 있습니다"

var jsExports = regexp.MustCompile(`\bmodule\.exports\b|\bexports\.[\pL_$]`)

// commonJS reports whether the asked file, or a place in the answer, hands out
// names the old way: the servers do not follow those to other files (tsc gives
// no use at all of exports.five = ...), and do not say so.
func (m *Manager) commonJS(rel string, found []Location) bool {
	old := func(rel string) bool { // not .mjs, which has no such exports
		e := strings.ToLower(path.Ext(rel))
		return e == ".js" || e == ".cjs" || e == ".jsx"
	}
	if LangOf(rel) != TypeScript {
		return false
	}
	if old(rel) {
		if f, err := m.o.Repo.Read(rel); err == nil && jsExports.MatchString(f.Content) {
			return true
		}
	}
	return slices.ContainsFunc(found, func(l Location) bool { return old(l.Path) && jsExports.MatchString(l.Preview) })
}

// dropDeclaration leaves out the declaration, which a server with a tsserver in
// it gives among the uses when it is asked at one of them.
func (m *Manager) dropDeclaration(ctx context.Context, name string, at Position, library bool, a *Answer) {
	q := definition(library)
	q.want = func(Location) bool { return false }
	d := m.navigate(ctx, q, name, at)
	a.Items = slices.DeleteFunc(a.Items, func(u Location) bool {
		return slices.ContainsFunc(d.Items, func(l Location) bool {
			return l.Path == u.Path && l.Outside == u.Outside && l.Start == u.Start
		})
	})
	a.Outside = countOutside(a.Items)
}

// dropImports leaves out the uses in imports.
func dropImports(a *Answer) {
	a.Items = slices.DeleteFunc(a.Items, func(l Location) bool { return l.imported })
	a.Outside = countOutside(a.Items)
}

// fillPreviews reads, through repo.Read, the previews of the places inside
// the folder that have none and that want keeps.
func (m *Manager) fillPreviews(items []Location, want func(Location) bool) {
	files := map[string][]string{}
	for i := range items {
		l := &items[i]
		if l.Path == "" || l.Preview != "" || !want(*l) {
			continue
		}
		lines, ok := files[l.Path]
		if !ok {
			if f, err := m.o.Repo.Read(l.Path); err == nil && f.Kind == repo.KindText {
				lines = strings.Split(f.Content, "\n")
			}
			files[l.Path] = lines
		}
		l.read(lines)
	}
}

// isImport reports whether the place at at of a file of language l is in an
// import.
func isImport(l Lang, lines []string, at Position) bool {
	line := lines[at.Line-1]
	if l == TypeScript || l == Svelte {
		return inTSImport(lines, at)
	}
	return isImportLine(l, line)
}

// tsImport is a whole import statement, or an export that passes on what another
// file has. Not import("x") and import.meta, nor export { a } of the file's own.
var tsImport = regexp.MustCompile(`^\s*(?:import\s*(?:type\s)?(?:[^\s"'{}()*;=.,]+\s*,?\s*)?(?:\*\s*as\s+[^\s"'{}();=]+|\{[^{}]*\})?\s*(?:from\s*)?["'][^"'\n]*["']` +
	`|import\s+(?:type\s+)?[^\s"'{}()*;=.,]+\s*=\s*[^\n]*` +
	`|export\s*(?:type\s*)?(?:\*(?:\s*as\s+[^\s"'{}();=]+)?|\{[^{}]*\})\s*from\s*["'][^"'\n]*["'])`)

var tsImportHead = regexp.MustCompile(`^(import|export)([^\pL\pN_$]|$)`)

// inTSImport looks up from at for the line its statement begins on. In between
// there are only names, so the look ends at once in other code.
func inTSImport(lines []string, at Position) bool {
	const longest = 400 // lines of names
	last := at.Line - 1
	for first := last; first >= 0 && last-first < longest; first-- {
		s := strings.TrimSpace(lines[first])
		if tsImportHead.MatchString(s) {
			text := strings.Join(lines[first:min(len(lines), last+longest)], "\n")
			end := len(tsImport.FindString(text))
			for _, l := range lines[first:last] {
				end -= len(l) + 1
			}
			// end is now counted from the start of the place's line, in bytes
			return end > 0 && at.Col < utf16Count(lines[last][:min(end, len(lines[last]))])
		}
		if first < last && !namesOnly(s) {
			return false
		}
	}
	return false
}

// namesOnly: what a line between the braces of an import can hold.
func namesOnly(s string) bool {
	if strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/*") || strings.HasPrefix(s, "*") {
		return true
	}
	s, _, _ = strings.Cut(s, "//")
	return !strings.ContainsAny(s, "(){}[]=;:<>+?!&|`")
}

// isImportLine reports whether line starts an import in language l: Rust
// `use` (any visibility) and `extern crate`, Python `import` and
// `from ... import`. Continuation lines of an import that spans lines are
// not seen here; the servers leave those out themselves. Go's are not left
// out: the uses of a package's name are its imports, and nothing else has a use
// in one.
func isImportLine(l Lang, line string) bool {
	s := strings.TrimSpace(line)
	switch l {
	case Rust:
		if strings.HasPrefix(s, "pub") {
			rest := strings.TrimPrefix(s, "pub")
			if strings.HasPrefix(rest, "(") {
				if i := strings.IndexByte(rest, ')'); i >= 0 {
					rest = rest[i+1:]
				}
			}
			s = strings.TrimSpace(rest)
		}
		return strings.HasPrefix(s, "use ") || strings.HasPrefix(s, "extern crate ")
	case Python:
		if strings.HasPrefix(s, "import ") {
			return true
		}
		if strings.HasPrefix(s, "from ") {
			return strings.Contains(s, " import ")
		}
	}
	return false
}

// Implementation asks where the trait/interface/method at name:at is implemented,
// in the files that Definition takes.
func (m *Manager) Implementation(ctx context.Context, name string, at Position) Answer {
	a := m.navigate(ctx, question{method: "textDocument/implementation", cap: "implementationProvider", needReady: true, library: true}, name, at)
	m.admit(a.by, a.Items, true)
	return a
}

var symbolKinds = []string{"", "file", "module", "namespace", "package", "class", "method", "property", "field",
	"constructor", "enum", "interface", "function", "variable", "constant", "string", "number", "boolean",
	"array", "object", "key", "null", "enumMember", "struct", "event", "operator", "typeParameter"}

func kindName(k int) string {
	if k > 0 && k < len(symbolKinds) {
		return symbolKinds[k]
	}
	return "symbol"
}

type lspSymbol struct {
	Name           string      `json:"name"`
	Detail         string      `json:"detail"`
	Kind           int         `json:"kind"`
	Range          *lspRange   `json:"range"`
	SelectionRange *lspRange   `json:"selectionRange"`
	Children       []lspSymbol `json:"children"`
	// SymbolInformation / WorkspaceSymbol
	Location      json.RawMessage `json:"location"`
	ContainerName string          `json:"containerName"`
}

// Outline returns the symbol tree of a file that Definition takes. Each symbol's
// Location starts at its name and ends where the whole symbol ends.
func (m *Manager) Outline(ctx context.Context, name string) SymbolAnswer {
	s, st, ok := m.prepareAny(ctx, name)
	if !ok {
		if st.State == StateStarting || st.State == StateIndexing {
			return SymbolAnswer{State: AnswerCounting, Server: st, Symbols: []Symbol{}}
		}
		return SymbolAnswer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Symbols: []Symbol{}}
	}
	if s.holds() { // the outline would wait too
		return SymbolAnswer{State: AnswerCounting, Server: s.Status(), Symbols: []Symbol{}}
	}
	if !s.hasCap("documentSymbolProvider") {
		return SymbolAnswer{State: AnswerUnavailable, Reason: "언어 서버(" + st.Server + ")는 개요를 주지 않습니다.", Server: st, Symbols: []Symbol{}}
	}
	var raw []lspSymbol
	params := map[string]any{"textDocument": map[string]any{"uri": s.uri(name)}}
	if err := s.call(ctx, "textDocument/documentSymbol", params, &raw); err != nil {
		_, reason := s.failure(err)
		return SymbolAnswer{State: AnswerUnavailable, Reason: reason, Server: s.Status(), Symbols: []Symbol{}}
	}
	var lines []string
	if LangOf(name) == Svelte {
		if f, err := m.o.Repo.Read(name); err == nil {
			lines = strings.Split(f.Content, "\n")
		}
	}
	here := Location{Path: name}
	if filepath.IsAbs(name) {
		here = Location{Outside: outsideName(name), Source: m.opened(name)}
	}
	from := func(r lspRange) Location {
		l := here
		l.Start, l.End = toPos(r.Start), toPos(r.End)
		return l
	}
	var conv func([]lspSymbol, string) []Symbol
	conv = func(in []lspSymbol, container string) []Symbol {
		out := []Symbol{}
		for _, x := range in {
			sym := Symbol{Name: x.Name, Detail: x.Detail, Kind: kindName(x.Kind), Container: container}
			switch {
			case x.Range != nil:
				sym.Location = from(*x.Range)
				if x.SelectionRange != nil {
					// Start at the name, end at the end of the whole symbol, so
					// "where am I" can test containment and a jump lands on the name.
					sym.Location.Start = toPos(x.SelectionRange.Start)
				}
				if lines != nil {
					sym.Location.Start = nameAt(lines, sym.Location, sym.Name)
				}
			case len(x.Location) > 0:
				var l lspLocation
				json.Unmarshal(x.Location, &l)
				sym.Location = from(l.Range)
				sym.Container = x.ContainerName
			}
			if len(x.Children) > 0 {
				sym.Children = conv(x.Children, x.Name)
			}
			out = append(out, sym)
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Location.Start.Line < out[j].Location.Start.Line })
		return out
	}
	// The outline is syntax: complete whatever the indexing state.
	return SymbolAnswer{State: AnswerFinal, Server: s.Status(), Symbols: conv(raw, "")}
}

// nameAt finds the name of a symbol on the line it starts on: svelteserver and
// vtsls point at the statement ("export function reload"), not at the name.
func nameAt(lines []string, l Location, name string) Position {
	if i := l.Start.Line - 1; i < len(lines) && name != "" {
		u := utf16.Encode([]rune(lines[i]))
		n := utf16.Encode([]rune(name))
		word := func(i int) bool {
			return i >= 0 && i < len(u) && (u[i] == '$' || isIdent(string(utf16.Decode(u[i:i+1]))))
		}
		for c := l.Start.Col; c+len(n) <= len(u); c++ {
			if slices.Equal(u[c:c+len(n)], n) && !word(c-1) && !word(c+len(n)) {
				return Position{Line: l.Start.Line, Col: c}
			}
		}
	}
	return l.Start
}

// Symbols searches symbols across the folder in language l. Results outside
// the folder are left out (they cannot be opened).
func (m *Manager) Symbols(ctx context.Context, l Lang, query string) SymbolAnswer {
	s, st := m.Ensure(l)
	if s == nil {
		return SymbolAnswer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Symbols: []Symbol{}}
	}
	m.whenConnected(ctx, s)
	st = s.Status()
	if !s.connected() {
		if st.State == StateStarting || st.State == StateIndexing {
			return SymbolAnswer{State: AnswerCounting, Server: st, Symbols: []Symbol{}}
		}
		return SymbolAnswer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Symbols: []Symbol{}}
	}
	if s.holds() { // the other languages' answers would wait for this one
		return SymbolAnswer{State: AnswerCounting, Server: s.Status(), Symbols: []Symbol{}}
	}
	if !s.hasCap("workspaceSymbolProvider") {
		return SymbolAnswer{State: AnswerUnavailable, Reason: "언어 서버(" + st.Server + ")는 심볼 찾기에 답하지 않습니다.", Server: st, Symbols: []Symbol{}}
	}
	var raw []lspSymbol
	unsure := s.unsure()
	if err := s.call(ctx, "workspace/symbol", map[string]any{"query": query}, &raw); err != nil {
		_, reason := s.failure(err)
		return SymbolAnswer{State: AnswerUnavailable, Reason: reason, Server: s.Status(), Symbols: []Symbol{}}
	}
	st = s.Status()
	// svelteserver gives what is in .ts files too, which the TypeScript server
	// gives better
	other := l == Svelte && m.Status(TypeScript).State == StateReady
	out := []Symbol{}
	var locs []lspLocation
	for _, x := range raw {
		var l lspLocation
		json.Unmarshal(x.Location, &l)
		locs = append(locs, l)
	}
	for i, x := range raw {
		conv := m.locations([]lspLocation{locs[i]})
		if len(conv) == 0 || conv[0].Path == "" {
			continue
		}
		if other && LangOf(conv[0].Path) == TypeScript {
			continue
		}
		if l == TypeScript || l == Svelte { // vtsls and svelteserver: "helper()", at the statement
			x.Name = strings.TrimSuffix(x.Name, "()")
			at := nameAt([]string{conv[0].Preview}, Location{Start: Position{Line: 1, Col: conv[0].Start.Col}}, x.Name)
			conv[0].Start.Col = at.Col
		}
		out = append(out, Symbol{Name: x.Name, Kind: kindName(x.Kind), Container: x.ContainerName, Location: conv[0]})
	}
	a := SymbolAnswer{State: stateFor(st), Server: st, Symbols: out}
	if a.State == AnswerFinal {
		if why := cmp.Or(s.lacks(symbols, ""), unsure); why != "" {
			a.State, a.Reason = AnswerProvisional, why
		}
	}
	return a
}

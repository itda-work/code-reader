package lsp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/repo"
)

func cacheKey(p string) string {
	sum := sha256.Sum256([]byte(p))
	return filepath.Base(p) + "-" + hex.EncodeToString(sum[:6])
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
	// ReadOutside gives (#18).
	Source *outside.Source `json:"source,omitempty"`
	Start  Position        `json:"start"`
	End    Position        `json:"end"`
	// Preview is the text of the start line, read through repo.Read.
	Preview string `json:"preview,omitempty"`
	// abs is the path the server gave for a place outside, from which Source is
	// judged. It never leaves the core.
	abs string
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
	s, st := m.Ensure(LangOf(rel))
	if s == nil {
		return nil, st, false
	}
	m.whenConnected(ctx, s)
	st = s.Status()
	if !s.connected() {
		return nil, st, false
	}
	if err := s.Open(rel); err != nil {
		return nil, st, false
	}
	return s, s.Status(), true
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

func (m *Manager) navigate(ctx context.Context, method, capName, rel string, at Position, extra map[string]any, needReady bool) Answer {
	return m.navigateWith(ctx, method, capName, rel, at, extra, needReady, nil)
}

// navigateWith is navigate reading previews only for the places want keeps
// (nil: all).
func (m *Manager) navigateWith(ctx context.Context, method, capName, rel string, at Position, extra map[string]any, needReady bool, want func(Location) bool) Answer {
	s, st, ok := m.prepare(ctx, rel)
	if !ok {
		if st.State == StateStarting || st.State == StateIndexing {
			return Answer{State: AnswerCounting, Server: st, Items: []Location{}}
		}
		return Answer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Items: []Location{}}
	}
	if !s.hasCap(capName) {
		return Answer{State: AnswerUnavailable, Reason: st.Server + "은(는) 이 질문에 답하지 않습니다.", Server: st, Items: []Location{}}
	}
	state := stateFor(st)
	if needReady && state == AnswerCounting {
		// Before indexing ends a server answers with part of the uses and no
		// sign that it is partial (rust-analyzer gave 0 of 2). Do not show it.
		return Answer{State: AnswerCounting, Server: st, Items: []Location{}}
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), rel))},
		"position":     m.toLSP(rel, at),
	}
	for k, v := range extra {
		params[k] = v
	}
	var raw json.RawMessage
	if err := s.call(ctx, method, params, &raw); err != nil {
		reason := "언어 서버가 답하지 못했습니다: " + err.Error()
		if errors.Is(err, ErrTimeout) {
			reason = "언어 서버가 답하지 않습니다 (" + RequestTimeout.String() + " 넘음)."
		}
		return Answer{State: AnswerUnavailable, Reason: reason, Server: s.Status(), Items: []Location{}}
	}
	// The state may have moved while asking.
	st = s.Status()
	state = stateFor(st)
	if needReady && state == AnswerCounting {
		return Answer{State: AnswerCounting, Server: st, Items: []Location{}}
	}
	locs := decodeLocations(raw)
	ans := Answer{State: state, Server: st, Items: m.locationsWith(locs, want)}
	for _, it := range ans.Items {
		if it.Outside != "" {
			ans.Outside++
		}
	}
	return ans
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
	home, _ := os.UserHomeDir()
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
				if loc.Start.Line-1 < len(lines) && loc.Start.Line >= 1 {
					loc.Preview = preview(lines[loc.Start.Line-1])
				}
			}
		} else {
			if !ok {
				p = u
			} else if home != "" && strings.HasPrefix(p, home+"/") {
				p = "~" + p[len(home):]
			}
			loc.Outside = p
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
	if u := utf16.Encode([]rune(s)); len(u) > 300 {
		s = string(utf16.Decode(u[:300])) + "…"
	}
	return s
}

// Definition asks where the symbol at rel:at is defined.
func (m *Manager) Definition(ctx context.Context, rel string, at Position) Answer {
	return m.navigate(ctx, "textDocument/definition", "definitionProvider", rel, at, nil, false)
}

// References asks where the symbol at rel:at is used. The declaration itself
// and import lines are left out, in every language: rust-analyzer is told so
// (references.excludeImports), ty does not report imports, and what a server
// still gives on a line that starts an import is dropped here. The uses list
// and the count at the end of a declaration line (UseCounts) both come from
// this function.
func (m *Manager) References(ctx context.Context, rel string, at Position) Answer {
	return m.referencesWith(ctx, rel, at, nil)
}

// referencesWith is References reading previews only for the places want
// keeps (nil: all). Only those can be found to be imports and left out, so
// want must keep every place that may be an import line.
func (m *Manager) referencesWith(ctx context.Context, rel string, at Position, want func(Location) bool) Answer {
	a := m.navigateWith(ctx, "textDocument/references", "referencesProvider", rel, at,
		map[string]any{"context": map[string]any{"includeDeclaration": false}}, true, want)
	dropImports(&a)
	return a
}

// dropImports leaves out the uses on import lines (by their previews).
func dropImports(a *Answer) {
	kept := a.Items[:0:0]
	for _, it := range a.Items {
		if it.Path != "" && isImportLine(LangOf(it.Path), it.Preview) {
			continue
		}
		kept = append(kept, it)
	}
	if len(kept) != len(a.Items) {
		a.Items = kept
		a.Outside = 0
		for _, it := range kept {
			if it.Outside != "" {
				a.Outside++
			}
		}
	}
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
		if l.Start.Line-1 < len(lines) && l.Start.Line >= 1 {
			l.Preview = preview(lines[l.Start.Line-1])
		}
	}
}

// isImportLine reports whether line starts an import in language l: Rust
// `use` (any visibility) and `extern crate`, Python `import` and
// `from ... import`. Continuation lines of an import that spans lines are
// not seen here; the servers leave those out themselves.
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

// Implementation asks where the trait/interface/method at rel:at is implemented.
func (m *Manager) Implementation(ctx context.Context, rel string, at Position) Answer {
	return m.navigate(ctx, "textDocument/implementation", "implementationProvider", rel, at, nil, true)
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

// Outline returns the symbol tree of rel. Each symbol's Location starts at its
// name and ends where the whole symbol ends.
func (m *Manager) Outline(ctx context.Context, rel string) SymbolAnswer {
	s, st, ok := m.prepare(ctx, rel)
	if !ok {
		if st.State == StateStarting || st.State == StateIndexing {
			return SymbolAnswer{State: AnswerCounting, Server: st, Symbols: []Symbol{}}
		}
		return SymbolAnswer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Symbols: []Symbol{}}
	}
	if !s.hasCap("documentSymbolProvider") {
		return SymbolAnswer{State: AnswerUnavailable, Reason: st.Server + "은(는) 개요를 주지 않습니다.", Server: st, Symbols: []Symbol{}}
	}
	var raw []lspSymbol
	params := map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), rel))}}
	if err := s.call(ctx, "textDocument/documentSymbol", params, &raw); err != nil {
		return SymbolAnswer{State: AnswerUnavailable, Reason: "언어 서버가 답하지 못했습니다: " + err.Error(), Server: s.Status(), Symbols: []Symbol{}}
	}
	var conv func([]lspSymbol, string) []Symbol
	conv = func(in []lspSymbol, container string) []Symbol {
		out := []Symbol{}
		for _, x := range in {
			sym := Symbol{Name: x.Name, Detail: x.Detail, Kind: kindName(x.Kind), Container: container}
			switch {
			case x.Range != nil:
				sym.Location = Location{Path: rel, Start: toPos(x.Range.Start), End: toPos(x.Range.End)}
				if x.SelectionRange != nil {
					// Start at the name, end at the end of the whole symbol, so
					// "where am I" can test containment and a jump lands on the name.
					sym.Location.Start = toPos(x.SelectionRange.Start)
				}
			case len(x.Location) > 0:
				var l lspLocation
				json.Unmarshal(x.Location, &l)
				sym.Location = Location{Path: rel, Start: toPos(l.Range.Start), End: toPos(l.Range.End)}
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
	if !s.hasCap("workspaceSymbolProvider") {
		return SymbolAnswer{State: AnswerUnavailable, Reason: st.Server + "은(는) 심볼 찾기에 답하지 않습니다.", Server: st, Symbols: []Symbol{}}
	}
	var raw []lspSymbol
	if err := s.call(ctx, "workspace/symbol", map[string]any{"query": query}, &raw); err != nil {
		return SymbolAnswer{State: AnswerUnavailable, Reason: "언어 서버가 답하지 못했습니다: " + err.Error(), Server: s.Status(), Symbols: []Symbol{}}
	}
	st = s.Status()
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
		out = append(out, Symbol{Name: x.Name, Kind: kindName(x.Kind), Container: x.ContainerName, Location: conv[0]})
	}
	return SymbolAnswer{State: stateFor(st), Server: st, Symbols: out}
}

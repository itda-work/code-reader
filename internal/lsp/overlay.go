package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/itda-work/code-reader/internal/repo"
)

// What is drawn over the code: inferred types of variables and semantic
// marks. Both are asked only of a ready server (before that the state is
// "counting" and nothing is to be drawn) and both are plain values with
// positions in 1-based lines and UTF-16 columns.

// Hint is an inferred type: the variable ends at Line:Col and has the type
// Label (without the leading colon).
type Hint struct {
	Line  int    `json:"line"`
	Col   int    `json:"col"`
	Label string `json:"label"`
}

// HintAnswer is the result of InlayTypes.
type HintAnswer struct {
	State  AnswerState `json:"state"`
	Reason string      `json:"reason,omitempty"`
	Server Status      `json:"server"`
	Hints  []Hint      `json:"hints"`
}

// MarkAnswer is the result of Semantic.
type MarkAnswer struct {
	State  AnswerState `json:"state"`
	Reason string      `json:"reason,omitempty"`
	Server Status      `json:"server"`
	Marks  []Mark      `json:"marks"`
}

// marks remembers the semantic marks of a file until the language's epoch
// moves (the same moments as counts).
type marks struct {
	mu    sync.Mutex
	epoch map[Lang]uint64
	memo  map[string][]Mark // key: lang + "\x00" + rel
}

func (c *marks) bump(l Lang) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch == nil {
		c.epoch = map[Lang]uint64{}
	}
	c.epoch[l]++
	for k := range c.memo {
		if strings.HasPrefix(k, string(l)+"\x00") {
			delete(c.memo, k)
		}
	}
}

func (c *marks) epochOf(l Lang) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.epoch[l]
}

func (c *marks) get(l Lang, rel string) ([]Mark, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.memo[string(l)+"\x00"+rel]
	return v, ok
}

func (c *marks) put(l Lang, rel string, epoch uint64, v []Mark) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch[l] != epoch {
		return
	}
	if c.memo == nil {
		c.memo = map[string][]Mark{}
	}
	c.memo[string(l)+"\x00"+rel] = v
}

// readyServer prepares rel and says whether its server is ready to give
// complete answers. When it is not, the second result is the answer state
// to report and the third the reason.
func (m *Manager) readyServer(ctx context.Context, rel, capName string) (*Server, Status, AnswerState, string) {
	s, st, ok := m.prepare(ctx, rel)
	if !ok {
		if st.State == StateStarting || st.State == StateIndexing {
			return nil, st, AnswerCounting, ""
		}
		return nil, st, AnswerUnavailable, unavailable(st)
	}
	if !s.hasCap(capName) {
		return nil, st, AnswerUnavailable, "언어 서버(" + st.Server + ")는 이것을 주지 않습니다."
	}
	if state := stateFor(st); state != AnswerFinal {
		// counting: not yet; provisional: a server without a readiness
		// signal, whose overlays could be partial without saying so
		return nil, st, state, ""
	}
	return s, st, AnswerFinal, ""
}

// Semantic returns the semantic marks of rel (see semantic.go for which).
func (m *Manager) Semantic(ctx context.Context, rel string) MarkAnswer {
	l := LangOf(rel)
	epoch := m.marks.epochOf(l)
	if v, ok := m.marks.get(l, rel); ok {
		return MarkAnswer{State: AnswerFinal, Server: m.Status(l), Marks: v}
	}
	s, st, state, reason := m.readyServer(ctx, rel, "semanticTokensProvider")
	if s == nil {
		return MarkAnswer{State: state, Reason: reason, Server: st, Marks: []Mark{}}
	}
	var prov struct {
		Legend struct {
			TokenTypes     []string `json:"tokenTypes"`
			TokenModifiers []string `json:"tokenModifiers"`
		} `json:"legend"`
	}
	s.mu.Lock()
	json.Unmarshal(s.caps["semanticTokensProvider"], &prov)
	s.mu.Unlock()
	var res struct {
		Data []uint32 `json:"data"`
	}
	params := map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), rel))}}
	if err := s.call(ctx, "textDocument/semanticTokens/full", params, &res); err != nil {
		_, reason := s.failure(err)
		return MarkAnswer{State: AnswerUnavailable, Reason: reason, Server: s.Status(), Marks: []Mark{}}
	}
	if stateFor(s.Status()) != AnswerFinal {
		return MarkAnswer{State: AnswerCounting, Server: s.Status(), Marks: []Mark{}}
	}
	out := decodeTokens(res.Data, compileLegend(prov.Legend.TokenTypes, prov.Legend.TokenModifiers))
	m.marks.put(l, rel, epoch, out)
	return MarkAnswer{State: AnswerFinal, Server: st, Marks: out}
}

// InlayTypes returns the inferred types of variables declared without one on
// lines from..to (1-based, inclusive) of rel. Only hints of kind Type are
// kept, whatever else a server sends.
func (m *Manager) InlayTypes(ctx context.Context, rel string, from, to int) HintAnswer {
	s, st, state, reason := m.readyServer(ctx, rel, "inlayHintProvider")
	if s == nil {
		return HintAnswer{State: state, Reason: reason, Server: st, Hints: []Hint{}}
	}
	// A range past the end of the file gets no answer from rust-analyzer
	// (null): clamp it to the file as it is on disk.
	f, err := m.o.Repo.Read(rel)
	if err != nil || f.Kind != repo.KindText {
		return HintAnswer{State: AnswerFinal, Server: st, Hints: []Hint{}}
	}
	lines := strings.Split(f.Content, "\n")
	if from < 1 {
		from = 1
	}
	if to > len(lines) {
		to = len(lines)
	}
	if from > to {
		return HintAnswer{State: AnswerFinal, Server: st, Hints: []Hint{}}
	}
	end := len(utf16.Encode([]rune(strings.TrimRight(lines[to-1], "\r"))))
	params := map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), rel))},
		"range": map[string]any{
			"start": map[string]any{"line": from - 1, "character": 0},
			"end":   map[string]any{"line": to - 1, "character": end},
		},
	}
	var raw []struct {
		Position lspPos          `json:"position"`
		Label    json.RawMessage `json:"label"`
		Kind     int             `json:"kind"`
	}
	if err := s.call(ctx, "textDocument/inlayHint", params, &raw); err != nil {
		_, reason := s.failure(err)
		return HintAnswer{State: AnswerUnavailable, Reason: reason, Server: s.Status(), Hints: []Hint{}}
	}
	if stateFor(s.Status()) != AnswerFinal {
		return HintAnswer{State: AnswerCounting, Server: s.Status(), Hints: []Hint{}}
	}
	out := []Hint{}
	for _, h := range raw {
		if h.Kind != 1 { // 1: Type, 2: Parameter
			continue
		}
		label := hintLabel(h.Label)
		label = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(label), ":"))
		if label == "" {
			continue
		}
		out = append(out, Hint{Line: h.Position.Line + 1, Col: h.Position.Character, Label: label})
	}
	// gopls gives them kind by kind, not from the top down
	slices.SortStableFunc(out, func(a, b Hint) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Col, b.Col))
	})
	return HintAnswer{State: AnswerFinal, Server: st, Hints: out}
}

// hintLabel joins an inlay hint label, a string or a list of parts.
func hintLabel(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Value string `json:"value"`
	}
	json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Value)
	}
	return b.String()
}

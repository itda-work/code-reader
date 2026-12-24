package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/repo"
)

// Relations for the pictures (4 a): who calls a function and what it calls,
// and how types are tied (parents and children). One question gives one
// step from one symbol; the screen asks again to unfold a node.
//
// Everything a server gives goes through Manager.locations (repo.Locate): a
// node inside the folder has a relative path, one outside only names where it
// is (Outside), and can be opened when it is in a library's source (admit).
// It is not unfolded: these questions are asked of the folder's files alone.
// The server's own items never leave this file; what is kept of them is
// remembered here, by position (see relMemo).

// Side is the side of the picture a question unfolds: In is the left side
// (callers, or the types above: traits implemented, parent classes), Out the
// right side (callees, or the types below: implementing types, child
// classes).
type Side string

const (
	SideIn  Side = "in"
	SideOut Side = "out"
)

// RelNode is one symbol in a picture.
type RelNode struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
	// Container is where the symbol sits: the type, impl or class around it,
	// else the file. For a node outside the folder it is empty.
	Container string `json:"container,omitempty"`
	// Location is the symbol's name; Path inside the folder, Outside else.
	Location Location `json:"location"`
	// Nth tells apart symbols of one name in one container of a file (a name
	// defined twice, overloads): 0 for the first in the file, 1 for the next.
	// The screen keys a symbol by file, container, name and Nth, never by
	// line, so a branch stays when lines move.
	Nth int `json:"nth,omitempty"`
}

// RelEdge ties the asked symbol to one node. For calls, Sites are the places
// of the calls (in the caller's file); there can be several.
type RelEdge struct {
	Node  RelNode    `json:"node"`
	Sites []Location `json:"sites,omitempty"`
}

// RelAnswer is the result of Calls and Types.
type RelAnswer struct {
	State  AnswerState `json:"state"`
	Reason string      `json:"reason,omitempty"`
	Server Status      `json:"server"`
	// Root is the asked symbol as found now. Nil when there is none at the
	// place (Gone tells whether it was there before: a name was asked for).
	Root *RelNode `json:"root,omitempty"`
	// Gone: the symbol asked for by name is not in its file any more.
	Gone  bool      `json:"gone,omitempty"`
	Edges []RelEdge `json:"edges"`
	// Outside counts the edges whose node is outside the folder.
	Outside int `json:"outside"`
	// Unsupported says the server does not tell this side (Edges is empty
	// then and must not be read as "none").
	Unsupported string `json:"unsupported,omitempty"`
	// Via names how the answer was made when the server has no question for
	// it (Rust types: implementations followed by definitions).
	Via string `json:"via,omitempty"`
	// Asked is how many requests went to the server for this answer.
	Asked int `json:"asked"`
	// Callers only (Calls with SideIn): Uses is the number of uses of the
	// symbol (References, the same as the count at the end of its line), and
	// Elsewhere the uses that are no caller's call site: outside any function
	// (a static, a module-level call) or not given as a call. So the sites of
	// the edges and Elsewhere together are the uses list. Nil Uses: the uses
	// could not be asked.
	Uses      *int       `json:"uses,omitempty"`
	Elsewhere []Location `json:"elsewhere,omitempty"`
	// Not for the screen, whose picture says neither. Short: callees may be
	// missing. Others: how many more symbols the server gave for the place.
	Short  bool `json:"-"`
	Others int  `json:"-"`
}

// lspHierItem is a CallHierarchyItem or TypeHierarchyItem.
type lspHierItem struct {
	Name           string   `json:"name"`
	Kind           int      `json:"kind"`
	Detail         string   `json:"detail"`
	URI            string   `json:"uri"`
	Range          lspRange `json:"range"`
	SelectionRange lspRange `json:"selectionRange"`
}

// relKey names a remembered server item: the symbol whose name starts at
// (rel, line, col) and is called name, asked in the language's epoch.
type relKey struct {
	lang  Lang
	kind  string // "call" or "type"
	rel   string
	line  int
	col   int
	name  string
	epoch uint64
}

// relMemo remembers the server's items by position until the language's
// epoch moves (files of the language changed on disk, or the server's state
// changed). An item an answer gave is remembered under its own position, so
// unfolding a node costs one request; after the epoch moves the item is found
// again from its position (and, if the file changed, by its name in the
// file's outline).
type relMemo struct {
	mu       sync.Mutex
	epoch    map[Lang]uint64
	items    map[relKey]json.RawMessage
	outlines map[string]outlineMemo // lang + "\x00" + rel
	asked    atomic.Int64           // requests sent by Calls and Types, all calls
}

type outlineMemo struct {
	epoch uint64
	syms  []Symbol
}

func (r *relMemo) epochOf(l Lang) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.epoch[l]
}

func (r *relMemo) bump(l Lang) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.epoch == nil {
		r.epoch = map[Lang]uint64{}
	}
	r.epoch[l]++
	for k := range r.items {
		if k.lang == l {
			delete(r.items, k)
		}
	}
	for k := range r.outlines {
		if strings.HasPrefix(k, string(l)+"\x00") {
			delete(r.outlines, k)
		}
	}
}

func (r *relMemo) get(k relKey) (json.RawMessage, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.items[k]
	return v, ok
}

func (r *relMemo) put(k relKey, v json.RawMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.epoch[k.lang] != k.epoch {
		return
	}
	if r.items == nil {
		r.items = map[relKey]json.RawMessage{}
	}
	r.items[k] = v
}

// RelStats reports how many requests Calls and Types sent since the manager
// was made.
func (m *Manager) RelStats() int64 { return m.rel.asked.Load() }

// relAsk is one question's bookkeeping.
type relAsk struct {
	m     *Manager
	s     *Server
	lang  Lang
	epoch uint64
	asked int
	// others is how many more items than the first the server gave for a place
	others int
}

func (q *relAsk) call(ctx context.Context, method string, params, result any) error {
	q.asked++
	q.m.rel.asked.Add(1)
	return q.s.call(ctx, method, params, result)
}

// relBegin finds the server for rel and says whether it can answer now. A
// non-nil answer is to be returned as it is.
func (m *Manager) relBegin(ctx context.Context, rel string) (*relAsk, *RelAnswer) {
	s, st, ok := m.prepare(ctx, rel)
	if !ok {
		if st.State == StateStarting || st.State == StateIndexing {
			return nil, &RelAnswer{State: AnswerCounting, Server: st, Edges: []RelEdge{}}
		}
		return nil, &RelAnswer{State: AnswerUnavailable, Reason: unavailable(st), Server: st, Edges: []RelEdge{}}
	}
	if stateFor(st) == AnswerCounting {
		// Before indexing ends an answer can be part of the truth with no sign
		// of it (rust-analyzer gave 0 of 40 uses). Nothing is drawn then.
		return nil, &RelAnswer{State: AnswerCounting, Server: st, Edges: []RelEdge{}}
	}
	return &relAsk{m: m, s: s, lang: LangOf(rel), epoch: m.rel.epochOf(LangOf(rel))}, nil
}

func (q *relAsk) finish(a *RelAnswer, err error) RelAnswer {
	a.Asked = q.asked
	if a.Edges == nil {
		a.Edges = []RelEdge{}
	}
	if err != nil {
		empty, reason := q.s.failure(err)
		if !empty {
			return RelAnswer{State: AnswerUnavailable, Reason: reason, Server: q.s.Status(), Edges: []RelEdge{}, Asked: q.asked}
		}
	}
	st := q.s.Status()
	a.Server = st
	a.State = stateFor(st)
	if a.State == AnswerCounting {
		// the server went back to indexing while answering
		return RelAnswer{State: AnswerCounting, Server: st, Edges: []RelEdge{}, Asked: q.asked}
	}
	for _, e := range a.Edges {
		if e.Node.Location.Outside != "" {
			a.Outside++
		}
	}
	return *a
}

// item finds the server's item for the symbol at rel:at. With a name, the
// item must carry it: if the place now holds something else (the file
// changed), the symbol is looked for by name in the file's outline, nearest
// to the old line first. ok=false with gone=true: asked by name, not found.
func (q *relAsk) item(ctx context.Context, kind, method, rel string, at Position, name string) (raw json.RawMessage, it lspHierItem, gone bool, err error) {
	k := relKey{q.lang, kind, rel, at.Line, at.Col, name, q.epoch}
	if name != "" {
		if v, ok := q.m.rel.get(k); ok {
			json.Unmarshal(v, &it)
			return v, it, false, nil
		}
	}
	try := func(p Position) (json.RawMessage, lspHierItem, error) {
		var items []json.RawMessage
		params := map[string]any{
			"textDocument": map[string]any{"uri": fileURI(filepath.Join(q.m.o.Repo.Path(), rel))},
			"position":     q.m.toLSP(rel, p),
		}
		if err := q.call(ctx, method, params, &items); err != nil {
			if empty, _ := q.s.failure(err); empty {
				err = nil
			}
			return nil, lspHierItem{}, err
		}
		for _, v := range items {
			var x lspHierItem
			json.Unmarshal(v, &x)
			x.Name = fileName(x.Name)
			if name == "" || x.Name == name {
				q.others = len(items) - 1
				return v, x, nil
			}
		}
		return nil, lspHierItem{}, nil
	}
	raw, it, err = try(at)
	if err != nil {
		return nil, it, false, err
	}
	if raw == nil && name != "" {
		// The place moved or holds another symbol: look for the name.
		syms := q.m.relOutline(ctx, q, rel)
		var cands []Position
		var walk func([]Symbol)
		walk = func(ss []Symbol) {
			for _, s := range ss {
				if _, bare := declName(q.lang, s.Name); bare == name {
					cands = append(cands, s.Location.Start)
				}
				walk(s.Children)
			}
		}
		walk(syms)
		sort.SliceStable(cands, func(i, j int) bool { return abs(cands[i].Line-at.Line) < abs(cands[j].Line-at.Line) })
		for _, p := range cands {
			if p == at {
				continue
			}
			if raw, it, err = try(p); err != nil || raw != nil {
				break
			}
		}
		if err != nil {
			return nil, it, false, err
		}
		if raw == nil {
			return nil, it, true, nil
		}
	}
	if raw != nil {
		q.remember(kind, raw, it)
	}
	return raw, it, false, nil
}

// remember keeps an item under its own position (inside the folder only).
func (q *relAsk) remember(kind string, raw json.RawMessage, it lspHierItem) {
	p, ok := uriPath(it.URI)
	if !ok {
		return
	}
	rel, inside := q.m.o.Repo.Locate(p)
	if !inside {
		return
	}
	start := toPos(it.SelectionRange.Start)
	q.m.rel.put(relKey{q.lang, kind, rel, start.Line, start.Col, it.Name, q.epoch}, raw)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// relOutline is the outline of rel, remembered for the epoch. It costs one
// request the first time.
func (m *Manager) relOutline(ctx context.Context, q *relAsk, rel string) []Symbol {
	key := string(q.lang) + "\x00" + rel
	m.rel.mu.Lock()
	o, ok := m.rel.outlines[key]
	m.rel.mu.Unlock()
	if ok && o.epoch == q.epoch {
		return o.syms
	}
	q.asked++
	m.rel.asked.Add(1)
	a := m.Outline(ctx, rel)
	if a.State != AnswerFinal {
		return nil
	}
	m.rel.mu.Lock()
	if m.rel.epoch[q.lang] == q.epoch {
		if m.rel.outlines == nil {
			m.rel.outlines = map[string]outlineMemo{}
		}
		m.rel.outlines[key] = outlineMemo{epoch: q.epoch, syms: a.Symbols}
	}
	m.rel.mu.Unlock()
	return a.Symbols
}

// around returns the innermost symbol of syms that holds at without starting
// there (the type, impl or class around a method), and the symbol that starts
// at at, if any.
func around(syms []Symbol, at Position) (outer, self *Symbol) {
	var walk func([]Symbol)
	walk = func(ss []Symbol) {
		for i := range ss {
			s := &ss[i]
			if s.Location.Start == at {
				self = s
				walk(s.Children)
				continue
			}
			if holds(s, at) {
				outer = s
				walk(s.Children)
			}
		}
	}
	walk(syms)
	return outer, self
}

// holds reports whether at lies in s (from the line of its name to its end).
func holds(s *Symbol, at Position) bool {
	st, en := s.Location.Start, s.Location.End
	if at.Line < st.Line || at.Line > en.Line {
		return false
	}
	if at.Line == en.Line && at.Col > en.Col {
		return false
	}
	return true
}

// node turns a server item into a node. Inside the folder the container is
// read from the file's outline.
func (q *relAsk) node(ctx context.Context, it lspHierItem) RelNode {
	locs := q.m.locations([]lspLocation{{URI: it.URI, Range: it.SelectionRange}})
	n := RelNode{Name: it.Name, Kind: kindName(it.Kind), Detail: firstLine(it.Detail)}
	if len(locs) > 0 {
		q.m.admit(q.s, locs, false)
		n.Location = locs[0]
		n.Location.Preview = ""
	}
	if n.Location.Path != "" {
		n.Container = q.containerOf(ctx, n.Location.Path, n.Location.Start)
		n.Nth = q.nthOf(ctx, n.Location.Path, n.Location.Start, n.Name)
	}
	return n
}

// nthOf counts the symbols of the same name that come before the one at at
// among its siblings in the file's outline (the same container): 0 for the
// first. A name defined twice, or overloads, get 0, 1, ...
func (q *relAsk) nthOf(ctx context.Context, rel string, at Position, name string) int {
	if LangOf(rel) != q.lang {
		return 0
	}
	nth, container := -1, ""
	if _, self := around(q.m.relOutline(ctx, q, rel), at); self != nil {
		container, _ = declName(q.lang, self.Name)
	}
	var walk func([]Symbol) bool
	walk = func(ss []Symbol) bool {
		k := 0
		for i := range ss {
			if in, bare := declName(q.lang, ss[i].Name); bare != name || in != container {
				continue
			}
			if ss[i].Location.Start == at {
				nth = k
				return true
			}
			k++
		}
		for i := range ss {
			if walk(ss[i].Children) {
				return true
			}
		}
		return false
	}
	walk(q.m.relOutline(ctx, q, rel))
	if nth < 0 {
		return 0
	}
	return nth
}

func (q *relAsk) containerOf(ctx context.Context, rel string, at Position) string {
	if LangOf(rel) != q.lang {
		return rel
	}
	outer, self := around(q.m.relOutline(ctx, q, rel), at)
	if outer != nil {
		return outer.Name
	}
	if self != nil {
		if in, _ := declName(q.lang, self.Name); in != "" {
			return in
		}
	}
	return rel
}

// declName splits the outline's name of a Go method into the type it is on and
// the name that every other answer uses: "(*Clay).Heat" is "Clay" and "Heat",
// "(Pair[A, B]).Swap" is "Pair" and "Swap". gopls does not put methods under
// their type. Any other name is itself.
func declName(l Lang, name string) (container, bare string) {
	recv, method, ok := strings.Cut(name, ").")
	if l != Go || !ok || !strings.HasPrefix(recv, "(") {
		return "", name
	}
	recv, _, _ = strings.Cut(strings.TrimLeft(recv, "(*"), "[")
	return recv, method
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if u := utf16.Encode([]rune(s)); len(u) > 120 {
		s = string(utf16.Decode(u[:120])) + "…"
	}
	return s
}

// sites converts call ranges in the file uri into locations, sorted.
func (q *relAsk) sites(uri string, ranges []lspRange) []Location {
	in := make([]lspLocation, len(ranges))
	for i, r := range ranges {
		in[i] = lspLocation{URI: uri, Range: r}
	}
	return q.m.locations(in)
}

// Calls answers one step of the call picture from the symbol at rel:at: with
// SideIn the functions that call it, with SideOut the ones it calls. name is
// the symbol's name when the place is a node already drawn ("" for the first
// question, from a place in the code). Before the server is ready the state
// is "counting" and nothing is to be drawn.
func (m *Manager) Calls(ctx context.Context, rel string, at Position, name string, side Side) RelAnswer {
	q, done := m.relBegin(ctx, rel)
	if done != nil {
		return *done
	}
	if !q.s.hasCap("callHierarchyProvider") {
		st := q.s.Status()
		return RelAnswer{State: AnswerUnavailable, Reason: "언어 서버(" + st.Server + ")는 호출 관계에 답하지 않습니다.", Server: st, Edges: []RelEdge{}}
	}
	unsure := q.s.unsure()
	raw, it, gone, err := q.item(ctx, "call", "textDocument/prepareCallHierarchy", rel, at, name)
	a := &RelAnswer{Gone: gone}
	if err != nil || raw == nil {
		if err == nil && !gone && name == "" {
			a.Reason = "여기에는 함수가 없습니다."
		}
		return q.finish(a, err)
	}
	root := q.node(ctx, it)
	a.Root, a.Others = &root, q.others
	// The uses (for the left side's "함수 밖") are asked at the same time as
	// the callers, without previews; elsewhere reads only the lines it needs.
	var uses chan Answer
	if side == SideIn && root.Location.Path != "" {
		q.asked++
		q.m.rel.asked.Add(1)
		uses = make(chan Answer, 1)
		go func() {
			uses <- q.m.referencesWith(ctx, root.Location.Path, root.Location.Start, false, func(Location) bool { return false })
		}()
	}
	method := "callHierarchy/incomingCalls"
	if side == SideOut {
		method = "callHierarchy/outgoingCalls"
	}
	var calls []struct {
		From       json.RawMessage `json:"from"`
		To         json.RawMessage `json:"to"`
		FromRanges []lspRange      `json:"fromRanges"`
	}
	if err := q.call(ctx, method, map[string]any{"item": raw}, &calls); err != nil {
		return q.finish(a, err)
	}
	// One edge per symbol: a server may give a symbol once per call.
	index := map[string]int{}
	for _, c := range calls {
		other := c.From
		siteURI := ""
		if side == SideOut {
			other = c.To
			siteURI = it.URI // outgoing: the calls are in the asked function
		}
		var o lspHierItem
		if json.Unmarshal(other, &o) != nil || o.URI == "" {
			continue
		}
		if side == SideIn {
			siteURI = o.URI // incoming: the calls are in the caller
		}
		o.Name = fileName(o.Name)
		q.remember("call", other, o)
		if o.Name == "init" && kindName(o.Kind) == "variable" {
			o.Name = q.initialized(ctx, o)
		}
		n := q.node(ctx, o)
		key := n.Location.Path + "\x00" + itoa(n.Location.Start.Line) + ":" + itoa(n.Location.Start.Col) + "\x00" + n.Name
		if n.Location.Outside != "" {
			// outside the folder only the name and the file are shown: the
			// overloads of one function (ty gives each) are one node
			key = "\x00outside\x00" + n.Location.Outside + "\x00" + n.Name
		}
		sites := q.sites(siteURI, c.FromRanges)
		for i := range sites { // the calls in a caller outside: in the file it is in
			if sites[i].abs != "" && sites[i].abs == n.Location.abs {
				sites[i].Source = n.Location.Source
			}
		}
		if i, ok := index[key]; ok {
			a.Edges[i].Sites = mergeSites(a.Edges[i].Sites, sites)
			continue
		}
		index[key] = len(a.Edges)
		a.Edges = append(a.Edges, RelEdge{Node: n, Sites: sites})
	}
	sortEdges(a.Edges)
	if uses != nil {
		q.elsewhere(a, <-uses)
	}
	out := q.finish(a, nil)
	if side == SideIn && out.State == AnswerFinal {
		if why := cmp.Or(q.s.lacks(callers, rel), unsure); why != "" { // a caller may be missing as a use may
			out.State, out.Reason = AnswerProvisional, why
		} else if m.commonJS(rel, nil) {
			out.State, out.Reason = AnswerProvisional, commonJSLack
		}
	}
	out.Short = side == SideOut && cmp.Or(q.s.lacks(callees, rel), unsure) != ""
	return out
}

// fileName shortens the name of a caller that is a file (code outside of any
// function): tsc 7.0 gives its whole path, 7.1 and others the last part.
func fileName(name string) string {
	if strings.HasPrefix(name, "/") {
		return path.Base(name)
	}
	return name
}

// initialized names a caller that gopls calls init: the package variable whose
// first value makes the call. The place is the variable's.
func (q *relAsk) initialized(ctx context.Context, it lspHierItem) string {
	if p, ok := uriPath(it.URI); ok {
		if rel, in := q.m.o.Repo.Locate(p); in {
			if _, self := around(q.m.relOutline(ctx, q, rel), toPos(it.SelectionRange.Start)); self != nil {
				return self.Name
			}
		}
	}
	return it.Name
}

// elsewhere takes the uses of the root (References, the function the uses
// list and the count at the end of a line come from, asked without previews)
// and keeps in a.Elsewhere those that are no edge's call site: uses outside
// any function (a static, a const) and uses the server does not give as
// calls. So the left side of a picture accounts for every use the list shows.
// A call site is never an import line, so only the other uses have their
// line read, for the import filter: with 300 callers this does not read 300
// files.
func (q *relAsk) elsewhere(a *RelAnswer, refs Answer) {
	if refs.State != AnswerFinal && refs.State != AnswerProvisional {
		return
	}
	isSite := func(r Location) bool {
		for _, e := range a.Edges {
			for _, s := range e.Sites {
				if sameSpot(s, r) {
					return true
				}
			}
		}
		return false
	}
	q.m.fillPreviews(refs.Items, func(r Location) bool { return !isSite(r) })
	dropImports(&refs)
	n := len(refs.Items)
	a.Uses = &n
	for _, r := range refs.Items {
		if !isSite(r) {
			r.Preview = ""
			a.Elsewhere = append(a.Elsewhere, r)
		}
	}
	a.Elsewhere = mergeSites(nil, a.Elsewhere)
}

// sameSpot: two places in one file whose ranges share a point (a call site
// may cover the whole path, crate::chain::leaf, a use only its name).
func sameSpot(a, b Location) bool {
	if a.Path != b.Path || a.Outside != b.Outside {
		return false
	}
	before := func(p, q Position) bool { return p.Line < q.Line || (p.Line == q.Line && p.Col < q.Col) }
	return !before(a.End, b.Start) && !before(b.End, a.Start)
}

func mergeSites(a, b []Location) []Location {
	seen := map[string]bool{}
	out := []Location{}
	for _, l := range append(a, b...) {
		k := l.Path + "\x00" + l.Outside + "\x00" + itoa(l.Start.Line) + ":" + itoa(l.Start.Col)
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Start.Line != out[j].Start.Line {
			return out[i].Start.Line < out[j].Start.Line
		}
		return out[i].Start.Col < out[j].Start.Col
	})
	return out
}

// sortEdges puts nodes inside the folder first, then by path, line and name.
func sortEdges(es []RelEdge) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i].Node.Location, es[j].Node.Location
		if (a.Outside == "") != (b.Outside == "") {
			return a.Outside == ""
		}
		if a.Path+a.Outside != b.Path+b.Outside {
			return a.Path+a.Outside < b.Path+b.Outside
		}
		if a.Start.Line != b.Start.Line {
			return a.Start.Line < b.Start.Line
		}
		return es[i].Node.Name < es[j].Node.Name
	})
}

// NoSide is what a picture says for a side the server does not tell.
const NoSide = "이 언어 서버는 이 방향을 알려 주지 않는다."

// Types answers one step of the type picture from the type at rel:at: with
// SideIn the types above (parent classes, traits implemented), with SideOut
// the types below (child classes, implementing types). A server with type
// hierarchy (ty) answers itself. For Rust (rust-analyzer has none) the
// answer is made from implementations followed by definitions: below a
// trait are the types of its impls; above a struct or enum are the traits of
// its impls. What cannot be made so (the supertraits of a trait) is said to
// be unsupported, never left empty.
func (m *Manager) Types(ctx context.Context, rel string, at Position, name string, side Side) RelAnswer {
	if l := LangOf(rel); l == TypeScript || l == Svelte {
		return RelAnswer{State: AnswerUnavailable, Reason: noPicture(l, "타입"), Server: m.Status(l), Edges: []RelEdge{}}
	}
	q, done := m.relBegin(ctx, rel)
	if done != nil {
		return *done
	}
	if !q.s.hasCap("typeHierarchyProvider") {
		if q.lang == Rust && q.s.hasCap("implementationProvider") && q.s.hasCap("definitionProvider") {
			return m.rustTypes(ctx, q, rel, at, name, side)
		}
		st := q.s.Status()
		return RelAnswer{State: AnswerUnavailable, Reason: "언어 서버(" + st.Server + ")는 타입 관계에 답하지 않습니다.", Server: st, Edges: []RelEdge{}}
	}
	raw, it, gone, err := q.item(ctx, "type", "textDocument/prepareTypeHierarchy", rel, at, name)
	a := &RelAnswer{Gone: gone}
	if err != nil || raw == nil {
		if err == nil && !gone && name == "" {
			a.Reason = "여기에는 타입이 없습니다."
		}
		return q.finish(a, err)
	}
	root := q.node(ctx, it)
	a.Root = &root
	method := "typeHierarchy/supertypes"
	if side == SideOut {
		method = "typeHierarchy/subtypes"
	}
	var items []json.RawMessage
	if err := q.call(ctx, method, map[string]any{"item": raw}, &items); err != nil {
		return q.finish(a, err)
	}
	seen := map[string]bool{}
	for _, v := range items {
		var o lspHierItem
		if json.Unmarshal(v, &o) != nil || o.URI == "" {
			continue
		}
		key := o.URI + "\x00" + itoa(o.SelectionRange.Start.Line) + ":" + itoa(o.SelectionRange.Start.Character)
		if seen[key] {
			continue
		}
		seen[key] = true
		n := q.node(ctx, o)
		if q.lang == Go && unreachable(n) {
			continue
		}
		q.remember("type", v, o)
		a.Edges = append(a.Edges, RelEdge{Node: n})
	}
	sortEdges(a.Edges)
	return q.finish(a, nil)
}

// noPicture says that a language has no picture of a kind yet, which an empty
// picture would not.
func noPicture(l Lang, what string) string {
	return l.Label() + "의 " + what + " 그림은 아직 없습니다."
}

// unreachable: an interface of another package that nobody outside of it can
// name (context.stringer). gopls ties every type with a String method to each of
// them. The built-in error is not one.
func unreachable(n RelNode) bool {
	r, _ := utf8.DecodeRuneInString(n.Name)
	return n.Location.Outside != "" && !unicode.IsUpper(r) && path.Base(n.Location.Outside) != "builtin.go"
}

// rustTypes makes a type step for Rust from implementations and definitions.
func (m *Manager) rustTypes(ctx context.Context, q *relAsk, rel string, at Position, name string, side Side) RelAnswer {
	a := &RelAnswer{Via: "구현 찾기 + 정의 찾기"}
	// What is at the place: the outline says the kind; a place in the code
	// that is not a declaration goes to its definition first.
	sym := q.symbolAt(ctx, rel, at, name)
	if sym == nil && name == "" {
		var locs []lspLocation
		if err := q.call(ctx, "textDocument/definition", q.params(rel, at), &locs); err != nil {
			return q.finish(a, err)
		}
		conv := m.locations(locs)
		if len(conv) > 0 && conv[0].Path != "" {
			rel, at = conv[0].Path, conv[0].Start
			sym = q.symbolAt(ctx, rel, at, "")
		}
	}
	if sym == nil {
		a.Gone = name != ""
		if !a.Gone {
			a.Reason = "여기에는 타입이 없습니다."
		}
		return q.finish(a, nil)
	}
	root := RelNode{Name: sym.Name, Kind: sym.Kind, Location: Location{Path: rel, Start: sym.Location.Start, End: sym.Location.Start}}
	root.Location.End.Col += utf16Count(sym.Name)
	root.Container = q.containerOf(ctx, rel, sym.Location.Start)
	root.Nth = q.nthOf(ctx, rel, sym.Location.Start, sym.Name)
	a.Root = &root
	trait := sym.Kind == "interface"
	typ := sym.Kind == "struct" || sym.Kind == "enum" || sym.Kind == "class" || sym.Kind == "union"
	switch {
	case !trait && !typ:
		a.Reason = "타입이 아닙니다: " + sym.Name + " (" + sym.Kind + ")"
		a.Root = nil
		return q.finish(a, nil)
	case trait && side == SideIn:
		a.Unsupported = NoSide + " (rust-analyzer는 상위 trait을 주지 않는다)"
		return q.finish(a, nil)
	case typ && side == SideOut:
		a.Unsupported = "Rust 타입에는 아래 방향(자식 타입)이 없다."
		return q.finish(a, nil)
	}
	var locs []lspLocation
	if err := q.call(ctx, "textDocument/implementation", q.params(rel, sym.Location.Start), &locs); err != nil {
		return q.finish(a, err)
	}
	impls := m.locations(locs)
	m.admit(q.s, impls, true)
	seen := map[string]bool{}
	texts := map[string][]string{} // files read for impl heads
	for _, im := range impls {
		if im.Path == "" {
			// an impl outside the folder: its name is known when it can be read
			n := RelNode{Name: wordAt(im.Preview, im.Start.Col), Kind: "impl", Location: im}
			n.Location.Preview = ""
			a.Edges = append(a.Edges, RelEdge{Node: n})
			continue
		}
		// The impl points at its self type (impl Trait for Type, impl Type).
		// Below a trait: that type. Above a type: the trait named in the line.
		target := im.Start
		if typ {
			lines, ok := texts[im.Path]
			if !ok {
				if f, err := m.o.Repo.Read(im.Path); err == nil && f.Kind == repo.KindText {
					lines = strings.Split(f.Content, "\n")
				}
				texts[im.Path] = lines
			}
			p, ok := implTraitAt(lines, im.Start)
			if !ok {
				continue // impl Type { ... }: no trait
			}
			target = p
		}
		var defs []lspLocation
		if err := q.call(ctx, "textDocument/definition", q.params(im.Path, target), &defs); err != nil {
			return q.finish(a, err)
		}
		found := m.locations(defs)
		m.admit(q.s, found, true)
		for _, d := range found {
			key := d.Path + "\x00" + d.Outside + "\x00" + itoa(d.Start.Line) + ":" + itoa(d.Start.Col)
			if seen[key] {
				continue
			}
			seen[key] = true
			n := RelNode{Name: wordAt(d.Preview, d.Start.Col), Location: d}
			n.Location.Preview = ""
			if d.Path != "" {
				if s := q.symbolAt(ctx, d.Path, d.Start, ""); s != nil {
					n.Name, n.Kind = s.Name, s.Kind
				}
				n.Container = q.containerOf(ctx, d.Path, d.Start)
				n.Nth = q.nthOf(ctx, d.Path, d.Start, n.Name)
			} else if n.Kind == "" {
				n.Kind = map[bool]string{true: "struct", false: "interface"}[trait]
			}
			a.Edges = append(a.Edges, RelEdge{Node: n, Sites: []Location{im}})
		}
	}
	sortEdges(a.Edges)
	return q.finish(a, nil)
}

func (q *relAsk) params(rel string, at Position) map[string]any {
	return map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(q.m.o.Repo.Path(), rel))},
		"position":     q.m.toLSP(rel, at),
	}
}

// symbolAt finds the declaration of the outline at at (its name holds at),
// or, with a name, the symbol of that name nearest to at.
func (q *relAsk) symbolAt(ctx context.Context, rel string, at Position, name string) *Symbol {
	syms := q.m.relOutline(ctx, q, rel)
	var best *Symbol
	var walk func([]Symbol)
	walk = func(ss []Symbol) {
		for i := range ss {
			s := &ss[i]
			st := s.Location.Start
			if name == "" {
				if !isIdent(s.Name) {
					// "impl Shape for Square": a block, not a declaration
				} else if st.Line == at.Line && at.Col >= st.Col && at.Col <= st.Col+utf16Count(s.Name) {
					best = s
				}
			} else if s.Name == name && (best == nil || abs(st.Line-at.Line) < abs(best.Location.Start.Line-at.Line)) {
				best = s
			}
			walk(s.Children)
		}
	}
	walk(syms)
	return best
}

func isIdent(s string) bool {
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			return false
		}
	}
	return s != ""
}

func utf16Count(s string) int { return len(utf16.Encode([]rune(s))) }

// wordAt reads the identifier at UTF-16 column col of line.
func wordAt(line string, col int) string {
	u := utf16.Encode([]rune(line))
	if col < 0 || col > len(u) {
		return ""
	}
	rs := []rune(string(utf16.Decode(u[col:])))
	end := 0
	for end < len(rs) && (unicode.IsLetter(rs[end]) || unicode.IsDigit(rs[end]) || rs[end] == '_') {
		end++
	}
	return string(rs[:end])
}

// implTraitAt finds the trait of an impl, given the place of its self type
// (what the server's implementation answer points at): the head is read
// back from there to the keyword impl, over lines when rustfmt split it
// ("impl<T> Trait<A>\n    for Type<T>"). It returns the place of the
// trait's name (the last segment of a path), or ok=false for an inherent
// impl (no "for"). The lines are the file as repo.Read gave it; the trait's
// definition is then asked of the server.
func implTraitAt(lines []string, at Position) (Position, bool) {
	if at.Line < 1 || at.Line > len(lines) {
		return Position{}, false
	}
	first := max(1, at.Line-16)
	var b strings.Builder
	var starts []int
	for l := first; l <= at.Line; l++ {
		starts = append(starts, b.Len())
		line := strings.TrimRight(lines[l-1], "\r")
		if l == at.Line {
			u := utf16.Encode([]rune(line))
			if at.Col > len(u) {
				return Position{}, false
			}
			line = string(utf16.Decode(u[:at.Col]))
		} else {
			line += "\n"
		}
		b.WriteString(line)
	}
	head := b.String()
	word := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	j := -1
	for i := strings.LastIndex(head, "impl"); i >= 0; i = strings.LastIndex(head[:i], "impl") {
		if (i == 0 || !word(head[i-1])) && i+4 < len(head) && (head[i+4] == '<' || space(head[i+4])) {
			j = i
			break
		}
	}
	if j < 0 {
		return Position{}, false
	}
	k := j + 4
	skipSpace := func() {
		for k < len(head) && space(head[k]) {
			k++
		}
	}
	skipGenerics := func() {
		if k >= len(head) || head[k] != '<' {
			return
		}
		depth := 0
		for ; k < len(head); k++ {
			switch head[k] {
			case '<':
				depth++
			case '>':
				if head[k-1] == '-' { // -> inside Fn(A) -> B
					continue
				}
				depth--
				if depth == 0 {
					k++
					return
				}
			}
		}
	}
	skipSpace()
	skipGenerics()
	skipSpace()
	if k < len(head) && head[k] == '!' {
		k++
	}
	start := k
	for k < len(head) && !space(head[k]) && head[k] != '<' {
		k++
	}
	tr := head[start:k]
	skipGenerics()
	skipSpace()
	// a trait impl goes on with the keyword for, then the self type
	if !strings.HasPrefix(head[k:], "for") || (k+3 < len(head) && !space(head[k+3])) || tr == "" {
		return Position{}, false
	}
	off := start
	if c := strings.LastIndex(tr, "::"); c >= 0 {
		off = start + c + 2
	}
	li := len(starts) - 1
	for li > 0 && starts[li] > off {
		li--
	}
	return Position{Line: first + li, Col: utf16Count(head[starts[li]:off])}, true
}

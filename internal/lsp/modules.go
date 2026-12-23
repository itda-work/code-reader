package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/watch"
)

// Module relations (4 a, second slice): which files a file imports, and
// which files import it.
//
// The places come from the language server alone. A file's semantic tokens
// give where module names are written (token type namespace; in Rust also
// the keywords super and crate at the head of a path); each such place that
// ends a module path (crate::a::f gives a, not crate) is asked for its
// definition, and the file of the answer, through repo.Locate, is the file
// imported. In Rust every place counts: use lines of one or many lines,
// a use inside a function, and paths written without use (crate::a::f()).
// In Python only places on import statements count (with their parentheses
// and continuation lines): ty resolves the import statements and gives odd
// answers for module names used later (pkg.m.f()). Declarations (mod a;) and
// names in documentation are not imports.
//
// "Imported by" is the relation turned around, so it needs every file of the
// language first: an index made the first time a module question is asked
// for the language (never when the folder opens: servers start late), asked
// a few files at a time, and kept up with the disk by asking again only the
// files that changed. Before it has seen every file it says how many it has
// seen and gives no importers: a partial list would read as "nobody else".

// ModNode is one end of a module edge: a file inside the folder, or a module
// outside it (named only, never opened).
type ModNode struct {
	Path    string `json:"path,omitempty"`
	Outside string `json:"outside,omitempty"`
	// Name is the module's name as written at the first place (outside
	// modules; inside ones are named by their file).
	Name string `json:"name,omitempty"`
}

// ModEdge is one importing file and one imported module, with the places in
// the importing file that name the module (one per line).
type ModEdge struct {
	From  string     `json:"from"`
	To    ModNode    `json:"to"`
	Sites []Location `json:"sites"`
}

// AnswerCollecting: the index has not seen every file of the language yet.
// Seen and Total say how far it is; no importers are given.
const AnswerCollecting AnswerState = "collecting"

// ModAnswer is the result of Modules.
type ModAnswer struct {
	State  AnswerState `json:"state"`
	Reason string      `json:"reason,omitempty"`
	Server Status      `json:"server"`
	Lang   Lang        `json:"lang"`
	Path   string      `json:"path"`
	Dir    bool        `json:"dir"`
	// Files are the files of the language the question covered: the file
	// itself, or those directly in the folder.
	Files []string `json:"files"`
	// Gone: the file or folder asked about is not there.
	Gone    bool      `json:"gone,omitempty"`
	Edges   []ModEdge `json:"edges"`
	Outside int       `json:"outside"`
	// Seen and Total: how many of the language's files the index has seen.
	Seen  int `json:"seen"`
	Total int `json:"total"`
	// Failed counts the files whose server answer failed (timeout); their
	// imports are missing.
	Failed int `json:"failed,omitempty"`
	// Asked is how many requests went to the server for this answer.
	Asked int `json:"asked"`
}

// ModProgress tells how far the index of a language is.
type ModProgress struct {
	Lang  Lang `json:"lang"`
	Seen  int  `json:"seen"`
	Total int  `json:"total"`
	Done  bool `json:"done"`
	// Dropped: the index was thrown away (the server lost readiness, trust
	// was taken back); it is made again by the next question.
	Dropped bool `json:"dropped,omitempty"`
}

// ModParallel is how many files the index asks about at once. Each file is
// one semantic tokens request and then one definition request per module
// name, one after another, so at most ModParallel requests of the index wait
// at the server at a time and a question from the screen (go to definition)
// waits behind at most that many. The report gives the measurements.
var ModParallel = 2

// modWait bounds how long an answer waits for files that changed on disk to
// be asked again by the index.
var modWait = 5 * time.Second

// modNoGate draws the left side from a half-made index: only tests set it, to
// show what the collecting gate keeps off the screen (the positive control).
var modNoGate = false

// modUseOnly keeps a module's places at its use statements when it has one;
// only tests clear it (the control of the names used in code).
var modUseOnly = true

// modPyPackageRule leaves out the package's __init__.py when a from ...
// import statement imports only modules of that package; only tests clear it.
var modPyPackageRule = true

// modDropMissing leaves out answers inside the folder at files it does not
// have (modMissing); only tests clear it.
var modDropMissing = true

// modMissingWide is review 1's rule (every answer inside the folder that the
// folder check refuses is left out); only the control of review 2 sets it.
var modMissingWide = false

var errModNotReady = errors.New("lsp: the server is not ready")

// modSpan is one place naming a module: line (1-based), column and end
// column (UTF-16).
// modSpan is a place: 1-based line, columns, and whether it is inside a use
// statement (Rust).
type modSpan struct {
	line, col, end int
	use            bool
}

type modImport struct {
	to    ModNode
	sites []modSpan
}

type modEntry struct {
	ver        int // the file's version when it was asked
	imports    []modImport
	unresolved bool // a module name had no definition (may resolve once a file is created)
	failed     bool
}

// modIndex is the index of one language.
type modIndex struct {
	m      *Manager
	lang   Lang
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	cond    *sync.Cond
	listed  bool
	built   bool           // every file was seen once
	files   map[string]int // the language's files -> version (grows with each change)
	entries map[string]*modEntry
	started time.Time
	took    time.Duration // until built
	lastOut time.Time

	asked atomic.Int64 // requests the index sent
}

// ModStats reports the requests module questions and indexes sent, and per
// language how long the index took to be built and how many files it holds.
type ModStats struct {
	Asked int64             `json:"asked"`
	Index map[Lang]ModIndex `json:"index"`
}

// ModIndex is the state of one language's index.
type ModIndex struct {
	Files   int     `json:"files"`
	Seen    int     `json:"seen"`
	Built   bool    `json:"built"`
	TookMs  float64 `json:"tookMs"`
	Asked   int64   `json:"asked"`
	Imports int     `json:"imports"` // edges held
	Sites   int     `json:"sites"`   // places held
}

func (m *Manager) ModStats() ModStats {
	m.mu.Lock()
	idx := make(map[Lang]*modIndex, len(m.mods))
	for l, x := range m.mods {
		idx[l] = x
	}
	m.mu.Unlock()
	out := ModStats{Asked: m.modAsked.Load(), Index: map[Lang]ModIndex{}}
	for l, x := range idx {
		x.mu.Lock()
		st := ModIndex{Files: len(x.files), Seen: x.seenLocked(), Built: x.built, TookMs: float64(x.took.Microseconds()) / 1000, Asked: x.asked.Load()}
		for _, e := range x.entries {
			st.Imports += len(e.imports)
			for _, im := range e.imports {
				st.Sites += len(im.sites)
			}
		}
		x.mu.Unlock()
		out.Index[l] = st
	}
	return out
}

// dropMods throws away the index of l ("" for every language).
func (m *Manager) dropMods(l Lang) {
	m.mu.Lock()
	var gone []*modIndex
	for k, x := range m.mods {
		if l == "" || k == l {
			gone = append(gone, x)
			delete(m.mods, k)
		}
	}
	m.mu.Unlock()
	for _, x := range gone {
		x.cancel()
		x.mu.Lock()
		x.cond.Broadcast()
		x.mu.Unlock()
		if m.o.OnModules != nil {
			m.o.OnModules(ModProgress{Lang: x.lang, Dropped: true})
		}
	}
}

// modIndexFor returns the index of l, starting one if there is none.
func (m *Manager) modIndexFor(l Lang) *modIndex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	if x := m.mods[l]; x != nil {
		return x
	}
	if m.mods == nil {
		m.mods = map[Lang]*modIndex{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	x := &modIndex{m: m, lang: l, ctx: ctx, cancel: cancel, files: map[string]int{}, entries: map[string]*modEntry{}, started: time.Now()}
	x.cond = sync.NewCond(&x.mu)
	m.mods[l] = x
	go x.run()
	return x
}

func (x *modIndex) seenLocked() int {
	n := 0
	for f, v := range x.files {
		if e := x.entries[f]; e != nil && e.ver == v {
			n++
		}
	}
	return n
}

func (x *modIndex) freshLocked(f string) bool {
	v, ok := x.files[f]
	e := x.entries[f]
	return ok && e != nil && e.ver == v
}

func (x *modIndex) progress(force bool) {
	if x.m.o.OnModules == nil {
		return
	}
	x.mu.Lock()
	if !force && time.Since(x.lastOut) < 150*time.Millisecond {
		x.mu.Unlock()
		return
	}
	x.lastOut = time.Now()
	p := ModProgress{Lang: x.lang, Seen: x.seenLocked(), Total: len(x.files)}
	p.Done = x.listed && p.Seen == p.Total
	x.mu.Unlock()
	if x.ctx.Err() == nil {
		x.m.o.OnModules(p)
	}
}

// run lists the language's files and asks about every file that is not
// fresh, ModParallel at a time, until the index is dropped. Files that
// change on disk become stale again (invalidate) and are asked anew.
func (x *modIndex) run() {
	lctx, cancel := context.WithTimeout(x.ctx, time.Minute)
	l, err := x.m.o.Repo.Files(lctx)
	cancel()
	if err != nil {
		x.m.dropMods(x.lang)
		return
	}
	x.mu.Lock()
	for _, f := range l.Files {
		if LangOf(f) == x.lang {
			x.files[f]++
		}
	}
	x.listed = true
	x.cond.Broadcast()
	x.mu.Unlock()
	x.progress(true)
	for {
		x.mu.Lock()
		var todo []string
		for x.ctx.Err() == nil {
			todo = todo[:0]
			for f := range x.files {
				if !x.freshLocked(f) {
					todo = append(todo, f)
				}
			}
			if len(todo) > 0 {
				break
			}
			if !x.built {
				x.built = true
				x.took = time.Since(x.started)
				x.cond.Broadcast()
				x.mu.Unlock()
				x.progress(true)
				x.mu.Lock()
				continue
			}
			x.cond.Wait()
		}
		x.mu.Unlock()
		if x.ctx.Err() != nil {
			return
		}
		sort.Strings(todo)
		jobs := make(chan string)
		var wg sync.WaitGroup
		var notReady atomic.Bool
		for w := 0; w < max(1, ModParallel); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for f := range jobs {
					x.mu.Lock()
					v, ok := x.files[f]
					x.mu.Unlock()
					if !ok || notReady.Load() || x.ctx.Err() != nil {
						continue
					}
					e, asked, err := x.m.fileImports(x.ctx, x.lang, f)
					x.asked.Add(int64(asked))
					if errors.Is(err, errModNotReady) {
						notReady.Store(true)
						continue
					}
					if err != nil {
						if x.ctx.Err() != nil {
							continue
						}
						e = &modEntry{failed: true}
					}
					e.ver = v
					x.mu.Lock()
					if x.files[f] == v {
						x.entries[f] = e
					}
					x.cond.Broadcast()
					x.mu.Unlock()
					x.progress(false)
				}
			}()
		}
		for _, f := range todo {
			if x.ctx.Err() != nil || notReady.Load() {
				break
			}
			jobs <- f
		}
		close(jobs)
		wg.Wait()
		if notReady.Load() {
			// the server lost readiness under the index
			x.m.dropMods(x.lang)
			return
		}
		x.progress(true)
	}
}

// invalidate makes the files that changed on disk stale: they are asked
// again. A deleted file leaves the index, and the files that imported it are
// asked again; a created file makes the files with an unresolved module name
// stale (the name may resolve now).
func (x *modIndex) invalidate(changes []watch.Change) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.listed {
		return // the listing comes after these changes
	}
	moved := false
	for _, c := range changes {
		if LangOf(c.Path) != x.lang {
			continue
		}
		moved = true
		switch c.Kind {
		case watch.Deleted:
			delete(x.files, c.Path)
			delete(x.entries, c.Path)
			for f, e := range x.entries {
				for _, im := range e.imports {
					if im.to.Path == c.Path {
						x.files[f]++
						break
					}
				}
			}
		case watch.Created:
			x.files[c.Path]++
			for f, e := range x.entries {
				if e.unresolved {
					x.files[f]++
				}
			}
		default:
			x.files[c.Path]++
		}
	}
	if moved {
		x.cond.Broadcast()
	}
}

// waitFor waits until ok holds (checked with x.mu held) or d passes or ctx
// ends; it reports whether ok holds.
func (x *modIndex) waitFor(ctx context.Context, d time.Duration, ok func() bool) bool {
	wctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	stop := context.AfterFunc(wctx, func() {
		x.mu.Lock()
		x.cond.Broadcast()
		x.mu.Unlock()
	})
	defer stop()
	x.mu.Lock()
	defer x.mu.Unlock()
	for !ok() {
		if wctx.Err() != nil || x.ctx.Err() != nil {
			return ok()
		}
		x.cond.Wait()
	}
	return true
}

// Modules answers one step of the module picture from path, a file or a
// folder ("." is the root) of language lang ("": the file's language). With
// SideOut it gives what the file (or each file directly in the folder)
// imports, at once: from the index when it holds the file as it is on disk,
// else asked now. With SideIn it gives the files that import it, once the
// index has seen every file of the language; before that the state is
// "collecting" with how many files were seen.
func (m *Manager) Modules(ctx context.Context, lang Lang, p string, side Side) ModAnswer {
	if p == "" {
		p = "."
	}
	if p != "." {
		c, err := repo.CleanRel(p)
		if err != nil {
			return ModAnswer{State: AnswerUnavailable, Reason: "잘못된 경로입니다.", Path: p, Edges: []ModEdge{}, Files: []string{}}
		}
		p = c
	}
	if lang == "" {
		lang = LangOf(p)
	}
	a := ModAnswer{Lang: lang, Path: p, Edges: []ModEdge{}, Files: []string{}}
	switch lang {
	case Rust, Python:
	case "":
		a.State, a.Reason = AnswerUnavailable, "언어 서버가 없는 파일입니다."
		return a
	default: // what fileImports reads from the tokens is Rust's and Python's
		a.State, a.Reason, a.Server = AnswerUnavailable, noPicture(lang, "모듈"), m.Status(lang)
		return a
	}
	st0, err := m.o.Repo.Stat(p)
	if err != nil || !st0.Exists {
		a.Gone = true
	}
	a.Dir = st0.Dir || p == "."
	if !a.Dir && !a.Gone && LangOf(p) != lang {
		a.State, a.Reason = AnswerUnavailable, "이 파일은 "+string(lang)+" 파일이 아닙니다."
		return a
	}
	s, st := m.Ensure(lang)
	if s == nil {
		a.State, a.Reason, a.Server = AnswerUnavailable, unavailable(st), st
		return a
	}
	m.whenConnected(ctx, s)
	st = s.Status()
	a.Server = st
	if !s.connected() || stateFor(st) == AnswerCounting {
		if st.State == StateStarting || st.State == StateIndexing {
			a.State = AnswerCounting
		} else {
			a.State, a.Reason = AnswerUnavailable, unavailable(st)
		}
		return a
	}
	if stateFor(st) != AnswerFinal {
		a.State, a.Reason = AnswerUnavailable, "언어 서버("+st.Server+")는 준비 신호가 없어 모듈 그림을 그리지 않습니다."
		return a
	}
	if !s.hasCap("semanticTokensProvider") || !s.hasCap("definitionProvider") {
		a.State, a.Reason = AnswerUnavailable, "언어 서버("+st.Server+")는 모듈 관계에 쓸 답(의미 토큰, 정의 찾기)을 주지 않습니다."
		return a
	}
	x := m.modIndexFor(lang)
	if x == nil {
		a.State, a.Reason = AnswerUnavailable, "언어 서버가 꺼져 있습니다."
		return a
	}
	if a.Gone {
		a.State = AnswerFinal
		return a
	}
	// the files the question covers
	if a.Dir {
		x.waitFor(ctx, time.Minute, func() bool { return x.listed })
		x.mu.Lock()
		for f := range x.files {
			if path.Dir(f) == p {
				a.Files = append(a.Files, f)
			}
		}
		x.mu.Unlock()
		sort.Strings(a.Files)
	} else {
		a.Files = []string{p}
	}
	if side == SideOut {
		for _, f := range a.Files {
			// the index's entry when it is as on disk (a file being asked
			// again after a change is waited for)
			var e *modEntry
			x.waitFor(ctx, modWait, func() bool {
				_, known := x.files[f]
				return !x.built || !known || x.freshLocked(f) || x.entries[f] == nil
			})
			x.mu.Lock()
			if x.freshLocked(f) {
				e = x.entries[f]
			}
			x.mu.Unlock()
			if e == nil {
				var n int
				var err error
				e, n, err = m.fileImports(ctx, lang, f)
				a.Asked += n
				if errors.Is(err, errModNotReady) {
					a.State = AnswerCounting
					a.Edges = []ModEdge{}
					return a
				}
				if err != nil {
					e = &modEntry{failed: true}
				}
			}
			if e.failed {
				a.Failed++
			}
			for _, im := range e.imports {
				a.Edges = append(a.Edges, ModEdge{From: f, To: im.to, Sites: spans(f, im.sites)})
			}
		}
	} else {
		// every file must be as on disk: wait a little after a change, but
		// not for the first making of the index (the screen shows progress)
		x.mu.Lock()
		built := x.built
		x.mu.Unlock()
		if built {
			x.waitFor(ctx, modWait, func() bool { return x.seenLocked() == len(x.files) })
		}
		x.mu.Lock()
		a.Seen, a.Total = x.seenLocked(), len(x.files)
		if !modNoGate && (!x.listed || a.Seen < a.Total) {
			x.mu.Unlock()
			a.State = AnswerCollecting
			return a
		}
		want := map[string]bool{}
		for _, f := range a.Files {
			want[f] = true
		}
		for from, e := range x.entries {
			if e.failed {
				a.Failed++
			}
			for _, im := range e.imports {
				if want[im.to.Path] {
					a.Edges = append(a.Edges, ModEdge{From: from, To: im.to, Sites: spans(from, im.sites)})
				}
			}
		}
		x.mu.Unlock()
	}
	sort.SliceStable(a.Edges, func(i, j int) bool {
		ei, ej := a.Edges[i], a.Edges[j]
		if (ei.To.Outside == "") != (ej.To.Outside == "") {
			return ei.To.Outside == ""
		}
		if ei.From != ej.From {
			return ei.From < ej.From
		}
		return ei.To.Path+ei.To.Outside < ej.To.Path+ej.To.Outside
	})
	for _, e := range a.Edges {
		if e.To.Outside != "" {
			a.Outside++
		}
	}
	x.mu.Lock()
	a.Seen, a.Total = x.seenLocked(), len(x.files)
	x.mu.Unlock()
	a.State = AnswerFinal
	// the server may have lost readiness while answering
	if stateFor(s.Status()) != AnswerFinal {
		a.State, a.Edges = AnswerCounting, []ModEdge{}
	}
	return a
}

func spans(rel string, ss []modSpan) []Location {
	out := make([]Location, len(ss))
	for i, s := range ss {
		out[i] = Location{Path: rel, Start: Position{Line: s.line, Col: s.col}, End: Position{Line: s.line, Col: s.end}}
	}
	return out
}

// modLegend is what a server's semantic tokens legend says about module
// names.
type modLegend struct {
	namespace, keyword, selfKeyword int // token type indexes, -1 if none
	declaration, skip               uint32
}

func (s *Server) modLegend() modLegend {
	var prov struct {
		Legend struct {
			TokenTypes     []string `json:"tokenTypes"`
			TokenModifiers []string `json:"tokenModifiers"`
		} `json:"legend"`
	}
	s.mu.Lock()
	json.Unmarshal(s.caps["semanticTokensProvider"], &prov)
	s.mu.Unlock()
	lg := modLegend{namespace: -1, keyword: -1, selfKeyword: -1}
	for i, t := range prov.Legend.TokenTypes {
		switch t {
		case "namespace":
			lg.namespace = i
		case "keyword":
			lg.keyword = i
		case "selfKeyword":
			lg.selfKeyword = i
		}
	}
	for i, md := range prov.Legend.TokenModifiers {
		if i >= 32 {
			break
		}
		switch md {
		case "declaration":
			lg.declaration |= 1 << i
		case "injected", "intraDocLink", "documentation":
			lg.skip |= 1 << i
		}
	}
	return lg
}

// modToken is one semantic token with its place as a byte offset in the file.
type modToken struct {
	line, col, n int // 0-based line, UTF-16 column and length
	typ          int
	mods         uint32
	off, endOff  int // bytes in the file's text
	text         string
}

// fileImports asks the server what rel imports.
func (m *Manager) fileImports(ctx context.Context, lang Lang, rel string) (*modEntry, int, error) {
	asked := 0
	defer func() { m.modAsked.Add(int64(asked)) }()
	// a file the folder will not give (a link that leaves it, not text)
	// imports nothing that can be shown; it is not handed to the server, and
	// it must not look like a server that is not ready (that would start the
	// index over and over)
	f, err := m.o.Repo.Read(rel)
	if err != nil || f.Kind != repo.KindText {
		return &modEntry{}, 0, nil
	}
	s, st, ok := m.prepare(ctx, rel)
	if !ok || stateFor(st) != AnswerFinal {
		return nil, 0, errModNotReady
	}
	text := f.Content
	lg := s.modLegend()
	var res struct {
		Data []uint32 `json:"data"`
	}
	asked++
	params := map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), rel))}}
	if err := s.call(ctx, "textDocument/semanticTokens/full", params, &res); err != nil {
		return nil, asked, err
	}
	toks := decodeModTokens(text, res.Data)
	var pyLines map[int]int
	var pyStmts map[int]pyStmt
	if lang == Python {
		lines := strings.Split(text, "\n")
		pyLines = pyImportLines(lines)
		pyStmts = pyFromStatements(lines, pyLines)
	}
	isPath := func(t *modToken) bool {
		if t.typ == lg.namespace && lg.namespace >= 0 {
			return t.mods&lg.skip == 0
		}
		return lang == Rust && (t.typ == lg.keyword || t.typ == lg.selfKeyword) && (t.text == "crate" || t.text == "super" || t.text == "self")
	}
	at := map[int]*modToken{}
	for i := range toks {
		at[toks[i].off] = &toks[i]
	}
	// Rust: the spans of use statements (from the use keyword to its ;), to
	// tell an import from a path that uses a name a use brought in
	var uses [][2]int
	if lang == Rust {
		for i := range toks {
			if t := &toks[i]; t.typ == lg.keyword && t.text == "use" {
				uses = append(uses, [2]int{t.off, useEnd(text, t.endOff)})
			}
		}
	}
	inUse := func(off int) bool {
		for _, u := range uses {
			if off >= u[0] && off < u[1] {
				return true
			}
		}
		return false
	}
	var cands []*modToken
	for i := range toks {
		t := &toks[i]
		if !isPath(t) {
			continue
		}
		switch lang {
		case Rust:
			if t.typ == lg.namespace && t.mods&lg.declaration != 0 {
				continue // mod a; declares, it does not import
			}
			after := t.endOff
			sep := strings.HasPrefix(text[after:], "::")
			if t.typ != lg.namespace && !sep {
				continue // pub(crate), self.x
			}
			if sep {
				k := after + 2
				for k < len(text) && (text[k] == ' ' || text[k] == '\n' || text[k] == '\t' || text[k] == '\r') {
					k++
				}
				if k < len(text) && text[k] == '{' {
					if !groupNamesItem(text, k, at, isPath) {
						continue // crate::{a::f, b::g}: the modules inside are the ones
					}
				} else if n := at[k]; n != nil && isPath(n) {
					continue // crate::a::f: a is the module, not crate
				}
			}
			if t.text == "self" {
				continue // this module
			}
		case Python:
			if pyLines[t.line] == 0 {
				continue
			}
			if strings.HasPrefix(text[t.endOff:], ".") {
				if n := at[t.endOff+1]; n != nil && isPath(n) {
					continue // import pkg.m: m is the module
				}
			}
		}
		cands = append(cands, t)
	}
	e := &modEntry{}
	byTo := map[string]int{}
	add := func(to ModNode, t *modToken) {
		k := to.Path + "\x00" + to.Outside
		i, ok := byTo[k]
		if !ok {
			i = len(e.imports)
			byTo[k] = i
			e.imports = append(e.imports, modImport{to: to})
		}
		im := &e.imports[i]
		for _, sp := range im.sites {
			if sp.line == t.line+1 {
				return // one place per line
			}
		}
		im.sites = append(im.sites, modSpan{line: t.line + 1, col: t.col, end: t.col + t.n, use: inUse(t.off)})
	}
	answers := make([][]Location, len(cands))
	for i, t := range cands {
		var raw json.RawMessage
		asked++
		p := map[string]any{"textDocument": params["textDocument"], "position": lspPos{Line: t.line, Character: t.col}}
		if err := s.call(ctx, "textDocument/definition", p, &raw); err != nil {
			return nil, asked, err
		}
		var found []lspLocation
		for _, l := range decodeLocations(raw) {
			if !modDropMissing || !m.modMissing(l) {
				found = append(found, l)
			}
		}
		answers[i] = m.locationsWith(found, func(Location) bool { return false })
	}
	var skip map[*modToken]string
	if lang == Python && modPyPackageRule {
		skip = pyPackageSkips(cands, answers, pyLines, pyStmts)
	}
	for i, t := range cands {
		locs := answers[i]
		if len(locs) == 0 {
			e.unresolved = true
		}
		for _, l := range locs {
			switch {
			case l.Path != "" && skip[t] == l.Path:
				// from pkg import mod: the module, not the package's __init__
			case l.Path == rel:
				// this file (self, an inline module)
			case l.Path != "":
				if LangOf(l.Path) == lang {
					add(ModNode{Path: l.Path}, t)
				}
			default:
				add(ModNode{Outside: l.Outside, Name: t.text}, t)
			}
		}
	}
	if stateFor(s.Status()) != AnswerFinal {
		return nil, asked, errModNotReady
	}
	// a module brought in by a use and then named in code (use a::m; m::f())
	// has its place at the use: the other places are uses of the name
	for i := range e.imports {
		im := &e.imports[i]
		if modUseOnly && slices.ContainsFunc(im.sites, func(sp modSpan) bool { return sp.use }) {
			im.sites = slices.DeleteFunc(im.sites, func(sp modSpan) bool { return !sp.use })
		}
	}
	sort.SliceStable(e.imports, func(i, j int) bool {
		a, b := e.imports[i].to, e.imports[j].to
		if (a.Outside == "") != (b.Outside == "") {
			return a.Outside == ""
		}
		return a.Path+a.Outside < b.Path+b.Outside
	})
	return e, asked, nil
}

// modMissing tells an answer that points inside the open folder at a path
// where there is nothing (a module file just deleted that the server still
// names): it is not an edge, and not outside either; the name is left
// unresolved, so the file is asked again when the module file comes back.
// Whether something is there is asked of the repo (Present), which does not
// follow links out of the folder.
func (m *Manager) modMissing(l lspLocation) bool {
	u := l.URI
	if l.TargetURI != "" {
		u = l.TargetURI
	}
	p, ok := uriPath(u)
	if !ok {
		return false
	}
	if _, inside := m.o.Repo.Locate(p); inside {
		return false
	}
	r, err := filepath.Rel(m.o.Repo.Path(), p)
	if err != nil || filepath.IsAbs(r) || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return false
	}
	if modMissingWide {
		return true // review 1's rule: inside and not confirmed
	}
	// only nothing there: something the folder check refuses (a link that
	// leaves the folder) stays outside, where the picture shows where it is
	present, err := m.o.Repo.Present(filepath.ToSlash(r))
	return err == nil && !present
}

// useEnd is the end of the use statement whose keyword ends at from: past
// its ; outside braces (or the end of the text).
func useEnd(text string, from int) int {
	depth := 0
	for k := from; k < len(text); k++ {
		switch text[k] {
		case '{':
			depth++
		case '}':
			depth--
		case ';':
			if depth <= 0 {
				return k + 1
			}
		}
	}
	return len(text)
}

// decodeModTokens turns relative token data into tokens with byte offsets
// in text.
func decodeModTokens(text string, data []uint32) []modToken {
	var starts []int // byte offset of each line
	starts = append(starts, 0)
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	lineText := func(l int) string {
		if l < 0 || l >= len(starts) {
			return ""
		}
		end := len(text)
		if l+1 < len(starts) {
			end = starts[l+1] - 1
		}
		return text[starts[l]:end]
	}
	out := make([]modToken, 0, len(data)/5)
	line, col := 0, 0
	for i := 0; i+4 < len(data); i += 5 {
		dl, dc := int(data[i]), int(data[i+1])
		if dl > 0 {
			line += dl
			col = dc
		} else {
			col += dc
		}
		if line >= len(starts) {
			break
		}
		lt := lineText(line)
		b0 := byteAt(lt, col)
		b1 := byteAt(lt, col+int(data[i+2]))
		out = append(out, modToken{line: line, col: col, n: int(data[i+2]), typ: int(data[i+3]), mods: data[i+4],
			off: starts[line] + b0, endOff: starts[line] + b1, text: lt[b0:b1]})
	}
	return out
}

// byteAt is the byte offset of UTF-16 column u in s (the end when past it).
func byteAt(s string, u int) int {
	n := 0
	for i, r := range s {
		if n >= u {
			return i
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return len(s)
}

// groupNamesItem reads a use group crate::{...} (open is the brace) and
// reports whether it names an item of the module before it, not only
// modules below it: self, *, or a name that is not itself a module.
func groupNamesItem(text string, open int, at map[int]*modToken, isPath func(*modToken) bool) bool {
	depth := 0
	// A simple scan: items at depth one, split at commas.
	type item struct{ start, end int }
	var items []item
	cur := -1
	for i := open; i < len(text); i++ {
		c := text[i]
		switch c {
		case '{':
			depth++
			if depth == 1 {
				cur = i + 1
			}
		case '}':
			depth--
			if depth == 0 {
				items = append(items, item{cur, i})
				i = len(text)
			}
		case ',':
			if depth == 1 {
				items = append(items, item{cur, i})
				cur = i + 1
			}
		}
	}
	for _, it := range items {
		s := it.start
		for s < it.end && strings.ContainsRune(" \t\r\n", rune(text[s])) {
			s++
		}
		body := strings.TrimSpace(text[s:it.end])
		switch {
		case body == "":
			continue
		case body == "self" || strings.HasPrefix(body, "self ") || body == "*":
			return true
		case strings.Contains(body, "::") || strings.Contains(body, "{"):
			continue
		}
		if t := at[s]; t != nil && isPath(t) {
			continue // a module named in the group
		}
		return true
	}
	return false
}

// pyStmt is a from ... import statement: the byte offset of its import
// keyword in the file's text, and the names it imports.
type pyStmt struct {
	kwOff int
	names []string
}

// pyFromStatements reads each from ... import statement (statement ids from
// pyImportLines): where its import keyword is and the names it imports
// (without as aliases; * is kept as a name).
func pyFromStatements(lines []string, ids map[int]int) map[int]pyStmt {
	out := map[int]pyStmt{}
	starts := make([]int, len(lines))
	for i := 1; i < len(lines); i++ {
		starts[i] = starts[i-1] + len(lines[i-1]) + 1
	}
	for i := 0; i < len(lines); i++ {
		id := ids[i]
		if id == 0 || (i > 0 && ids[i-1] == id) {
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "from ") {
			continue
		}
		st := pyStmt{kwOff: -1}
		var rest strings.Builder
		for j := i; j < len(lines) && ids[j] == id; j++ {
			t := lines[j]
			if k := strings.IndexByte(t, '#'); k >= 0 {
				t = t[:k]
			}
			if st.kwOff < 0 {
				if k := pyImportWord(t); k >= 0 {
					st.kwOff = starts[j] + k
					rest.WriteString(t[k+len("import"):])
				}
			} else {
				rest.WriteString(" " + t)
			}
		}
		if st.kwOff < 0 {
			continue
		}
		list := strings.NewReplacer("(", " ", ")", " ", "\\", " ").Replace(rest.String())
		for _, item := range strings.Split(list, ",") {
			if f := strings.Fields(item); len(f) > 0 {
				st.names = append(st.names, f[0])
			}
		}
		out[id] = st
	}
	return out
}

// pyImportWord is the byte column of the word import in a from line, or -1.
func pyImportWord(t string) int {
	for k := 0; ; {
		i := strings.Index(t[k:], "import")
		if i < 0 {
			return -1
		}
		i += k
		before := i == 0 || t[i-1] == ' ' || t[i-1] == '\t' || t[i-1] == ')'
		after := i+6 == len(t) || t[i+6] == ' ' || t[i+6] == '\t' || t[i+6] == '('
		if before && after && i > 0 {
			return i
		}
		k = i + 6
	}
}

// pyPackageSkips finds, for each from ... import statement whose names all
// resolve to modules inside the package named before import, that package's
// __init__.py: the edge from the package's name to it is not made (from
// pkg.base import util is util.py, as import pkg.m2 is m2.py). A name that is
// not a module (a function, a class, a name the package exports) keeps the
// __init__.py edge, since that name comes from there.
func pyPackageSkips(cands []*modToken, answers [][]Location, ids map[int]int, stmts map[int]pyStmt) map[*modToken]string {
	out := map[*modToken]string{}
	before := func(t *modToken, st pyStmt) bool {
		return t.off < st.kwOff
	}
	for id, st := range stmts {
		var pkg *modToken
		var pkgAt int
		for i, t := range cands {
			if ids[t.line] == id && before(t, st) && (pkg == nil || t.off > pkg.off) {
				pkg, pkgAt = t, i
			}
		}
		if pkg == nil || len(st.names) == 0 {
			continue
		}
		init := ""
		for _, l := range answers[pkgAt] {
			if path.Base(l.Path) == "__init__.py" {
				init = l.Path
			}
		}
		if init == "" {
			continue
		}
		dir := path.Dir(init)
		all := true
		for _, name := range st.names {
			mod := false
			for i, t := range cands {
				if ids[t.line] != id || before(t, st) || t.text != name {
					continue
				}
				for _, l := range answers[i] {
					if l.Path != "" && l.Path != init && strings.HasPrefix(l.Path, dir+"/") {
						mod = true
					}
				}
			}
			if !mod {
				all = false
			}
		}
		if all {
			out[pkg] = init
		}
	}
	return out
}

// pyImportLines finds the lines (0-based) of import statements: import ...
// and from ... import ..., with lines continued by parentheses or a
// backslash.
func pyImportLines(lines []string) map[int]int {
	out := map[int]int{}
	id := 0
	for i := 0; i < len(lines); i++ {
		s := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(s, "import ") && !(strings.HasPrefix(s, "from ") && strings.Contains(s, " import")) {
			continue
		}
		depth := 0
		id++
		for j := i; j < len(lines); j++ {
			out[j] = id
			t := lines[j]
			if k := strings.IndexByte(t, '#'); k >= 0 {
				t = t[:k]
			}
			depth += strings.Count(t, "(") - strings.Count(t, ")")
			t = strings.TrimRight(t, " \t\r")
			if depth <= 0 && !strings.HasSuffix(t, "\\") {
				i = j
				break
			}
			if j == len(lines)-1 {
				i = j
			}
		}
	}
	return out
}

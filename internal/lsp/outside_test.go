package lsp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/outside"
)

// Which questions open a library's file, by what the server points at in each.
// In every case a file that is in no library is pointed at as well: it can be
// read by anybody (the control), and stays a name.
func TestWhichAnswersOpen(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "pub trait Main { fn main() {} }\n"})
	ctx, at := context.Background(), Position{Line: 1, Col: 10}
	if b, err := os.ReadFile(f.secret); err != nil || !strings.Contains(string(b), "SECRET") {
		t.Fatalf("control: there is nothing to keep closed: %q %v", b, err)
	}
	f.say(t, toldScript{})
	f.m.Viewed("x.rs")
	f.settle(t, Rust, 10*time.Second)

	places := []any{toldAt(f.crate, 1, 7, 11), toldAt(f.secret, 0, 10, 16)}
	item := func(p, name string) map[string]any {
		r := toldAt(p, 1, 7, 11)["range"]
		return map[string]any{"name": name, "kind": 12, "uri": fileURI(p), "range": r, "selectionRange": r}
	}
	here := item(filepath.Join(f.root, "x.rs"), "main")
	here["range"], here["selectionRange"] = toldAt("/", 0, 10, 14)["range"], toldAt("/", 0, 10, 14)["range"]
	calls := []any{}
	for _, p := range []string{f.crate, f.secret} {
		calls = append(calls, map[string]any{"from": item(p, "pour"), "to": item(p, "pour"), "fromRanges": []any{toldAt("/", 1, 0, 3)["range"]}})
	}
	outline := []any{map[string]any{"name": "Main", "kind": 11, "range": toldAt("/", 0, 0, 30)["range"], "selectionRange": toldAt("/", 0, 10, 14)["range"]}}
	answers := map[string]any{
		"textDocument/definition": places, "textDocument/references": places, "textDocument/implementation": places,
		"textDocument/prepareCallHierarchy": []any{here}, "callHierarchy/incomingCalls": calls, "callHierarchy/outgoingCalls": calls,
		"textDocument/prepareTypeHierarchy": []any{here}, "typeHierarchy/subtypes": []any{item(f.crate, "Pot"), item(f.secret, "Pan")},
		"textDocument/documentSymbol": outline,
		"textDocument/hover":          map[string]any{"contents": "[a](" + fileURI(f.crate) + ") [b](" + fileURI(f.secret) + ")"},
		"workspace/symbol": []any{map[string]any{"name": "pour", "kind": 12, "location": toldAt(f.crate, 1, 7, 11)},
			map[string]any{"name": "SECRET", "kind": 14, "location": toldAt(f.secret, 0, 10, 16)}},
	}
	f.say(t, toldScript{Answers: answers})
	items := func(a Answer) []Location { return a.Items }
	nodes := func(a RelAnswer) (l []Location) {
		for _, e := range a.Edges {
			l = append(l, e.Node.Location)
			for _, s := range e.Sites {
				if s.Outside == e.Node.Location.Outside && s.Outside != "" { // in the same file: opened with it
					l = append(l, s)
				}
			}
		}
		return l
	}
	for _, c := range []struct {
		what  string
		ask   func() []Location
		opens bool
		n     int // places outside
	}{
		{"definition", func() []Location { return items(f.m.Definition(ctx, "x.rs", at)) }, true, 2},
		{"implementation", func() []Location { return items(f.m.Implementation(ctx, "x.rs", at)) }, true, 2},
		{"uses", func() []Location { return items(f.m.References(ctx, "x.rs", at)) }, true, 2},
		{"callers", func() []Location { return nodes(f.m.Calls(ctx, "x.rs", at, "", SideIn)) }, true, 4},
		{"callees", func() []Location { return nodes(f.m.Calls(ctx, "x.rs", at, "", SideOut)) }, true, 2},
		{"types", func() []Location { return nodes(f.m.Types(ctx, "x.rs", at, "", SideOut)) }, true, 2},
		{"types of Rust", func() []Location {
			s := f.m.Servers()[Rust] // rust-analyzer has no type hierarchy
			s.mu.Lock()
			had := s.caps["typeHierarchyProvider"]
			delete(s.caps, "typeHierarchyProvider")
			s.mu.Unlock()
			defer func() { s.mu.Lock(); s.caps["typeHierarchyProvider"] = had; s.mu.Unlock() }()
			return nodes(f.m.Types(ctx, "x.rs", at, "", SideOut))
		}, true, 2},
		// for the app's own ends, or by the hand of whoever wrote the text
		{"the uses that are counted", func() []Location { return items(f.m.referencesWith(ctx, "x.rs", at, false, nil)) }, false, 2},
		{"use counts", func() []Location { f.m.UseCounts(ctx, "x.rs", []Position{at}); return nil }, false, 0},
		{"symbol search", func() (l []Location) {
			for _, s := range f.m.Symbols(ctx, Rust, "pour").Symbols {
				l = append(l, s.Location)
			}
			return l
		}, false, 0},
		{"links in a hover text", func() []Location { return f.m.Hover(ctx, "x.rs", at).Places }, false, 2},
		{"outline", func() []Location { f.m.Outline(ctx, "x.rs"); return nil }, false, 0},
	} {
		f.m.out.Forget()
		if f.canRead(f.crate) || f.canRead(f.secret) {
			t.Fatalf("%s: open before it was asked", c.what)
		}
		got := c.ask()
		n := 0
		for _, l := range got {
			if l.Outside == "" {
				continue
			}
			n++
			crate := strings.HasSuffix(l.Outside, "/src/lib.rs")
			if crate != strings.HasPrefix(l.Outside, "~/.cargo/") {
				t.Errorf("%s: %q", c.what, l.Outside)
			}
			switch {
			case !crate && (l.Source != nil || l.Preview != ""):
				t.Errorf("%s: more than its name is told of a file in no library: %+v", c.what, l)
			case crate && (l.Source != nil) != c.opens:
				t.Errorf("%s: %+v", c.what, l)
			case crate && c.opens && (l.Source.Path != f.crate || l.Source.Label != "teapot 1.2.3" || l.Source.Rel != "src/lib.rs"):
				t.Errorf("%s: %+v", c.what, l.Source)
			}
			if want := map[string]string{"definition": "pub fn pour() {}", "implementation": "pub fn pour() {}"}[c.what]; crate && l.Preview != want {
				t.Errorf("%s: the line is %q, want %q", c.what, l.Preview, want)
			}
		}
		if n != c.n {
			t.Errorf("%s: %d places outside, want %d: %+v", c.what, n, c.n, got)
		}
		if f.canRead(f.crate) != c.opens {
			t.Errorf("%s: the crate's file is open: %v, want %v", c.what, !c.opens, c.opens)
		}
		if _, err := f.m.ReadOutside(f.secret); !errors.Is(err, outside.ErrNotNamed) {
			t.Errorf("%s opened a file of no library: %v", c.what, err)
		}
	}

	// A link says no more once an answer opened that file, but it can be followed.
	f.points(t, f.crate, f.secret)
	f.say(t, toldScript{Answers: answers})
	if p := f.m.Hover(ctx, "x.rs", at).Places; len(p) != 2 || p[0].Source == nil || p[0].Source.Path != f.crate || p[1].Source != nil {
		t.Errorf("links after the definition: %+v", p)
	}
}

// A name in the pictures of Rust that is only known from the file: read where it
// may be, left empty where not.
func TestTypeNamesOutside(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "pub trait Main {}\n"})
	f.points(t, f.crate)
	f.say(t, toldScript{Answers: map[string]any{
		"textDocument/documentSymbol": []any{map[string]any{"name": "Main", "kind": 11, "range": toldAt("/", 0, 0, 16)["range"], "selectionRange": toldAt("/", 0, 10, 14)["range"]}},
		"textDocument/implementation": []any{toldAt(f.crate, 1, 7, 11), toldAt(f.secret, 0, 10, 16)}}})
	s := f.m.Servers()[Rust]
	s.mu.Lock()
	delete(s.caps, "typeHierarchyProvider")
	s.mu.Unlock()
	a := f.m.Types(context.Background(), "x.rs", Position{Line: 1, Col: 10}, "", SideOut)
	names := map[string]bool{}
	for _, e := range a.Edges {
		names[e.Node.Name] = true
		if e.Node.Location.Preview != "" {
			t.Errorf("a node has a line: %+v", e.Node)
		}
	}
	if len(a.Edges) != 2 || !names["pour"] || !names[""] {
		t.Errorf("%+v", a)
	}
}

// The questions that a library's file can be asked, and that all others refuse
// it, though it is open and the server would answer.
func TestAskInALibrary(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	ctx, at := context.Background(), Position{Line: 2, Col: 7}
	home, _ := os.UserHomeDir()
	tilde := "~" + strings.TrimPrefix(f.crate, home)

	// before an answer names it, it is like any path: refused by all
	f.say(t, toldScript{})
	f.m.Viewed("x.rs")
	f.settle(t, Rust, 10*time.Second)
	refused := func(what string, st AnswerState, reason string) {
		t.Helper()
		if st != AnswerUnavailable || reason == "" {
			t.Errorf("%s: %s %q", what, st, reason)
		}
	}
	asked := func() string { return readLog(f.log) }
	six := func(p string) {
		t.Helper()
		a := f.m.Definition(ctx, p, at)
		refused("definition", a.State, a.Reason)
		a = f.m.Implementation(ctx, p, at)
		refused("implementation", a.State, a.Reason)
		a = f.m.References(ctx, p, at)
		refused("uses", a.State, a.Reason)
		h := f.m.Hover(ctx, p, at)
		refused("hover", h.State, h.Reason)
		g := f.m.Highlights(ctx, p, at)
		refused("highlights", g.State, g.Reason)
		o := f.m.Outline(ctx, p)
		refused("outline", o.State, o.Reason)
	}
	for _, p := range []string{f.crate, f.secret, filepath.Join(f.root, "x.rs"), "/etc/hosts", "../other/lib.rs", ""} {
		six(p)
	}
	if strings.Contains(asked(), "teapot") || strings.Contains(asked(), "other/lib.rs") {
		t.Errorf("the server heard of it: %s", asked())
	}

	f.points(t, f.crate, f.secret)
	f.say(t, toldScript{Answers: map[string]any{
		"textDocument/definition":           []any{toldAt(f.crate, 1, 7, 11)},
		"textDocument/implementation":       []any{toldAt(f.crate, 1, 7, 11)},
		"textDocument/references":           []any{toldAt(filepath.Join(f.root, "x.rs"), 0, 3, 7), toldAt(f.crate, 1, 7, 11)},
		"textDocument/hover":                map[string]any{"contents": "`pour`"},
		"textDocument/documentHighlight":    []any{map[string]any{"range": toldAt("/", 1, 7, 11)["range"]}},
		"textDocument/documentSymbol":       []any{map[string]any{"name": "pour", "kind": 12, "range": toldAt("/", 1, 0, 16)["range"], "selectionRange": toldAt("/", 1, 7, 11)["range"]}},
		"textDocument/inlayHint":            []any{map[string]any{"position": map[string]any{"line": 1, "character": 5}, "label": ": u32", "kind": 1}},
		"textDocument/semanticTokens/full":  map[string]any{"data": []int{1, 4, 1, 0, 1}},
		"textDocument/prepareCallHierarchy": []any{map[string]any{"name": "pour", "kind": 12, "uri": fileURI(f.crate), "range": toldAt("/", 1, 0, 16)["range"], "selectionRange": toldAt("/", 1, 7, 11)["range"]}},
	}})
	if a := f.m.Definition(ctx, f.crate, at); a.State != AnswerFinal || len(a.Items) != 1 || a.Items[0].Outside != tilde || a.Items[0].Source == nil {
		t.Errorf("definition: %+v", a)
	}
	if a := f.m.Implementation(ctx, f.crate, at); a.State != AnswerFinal || len(a.Items) != 1 || a.Items[0].Source == nil {
		t.Errorf("implementation: %+v", a)
	}
	if a := f.m.References(ctx, f.crate, at); a.State != AnswerFinal || len(a.Items) != 2 || a.Items[0].Path != "x.rs" || a.Items[1].Source == nil || a.Outside != 1 {
		t.Errorf("uses: %+v", a)
	}
	if h := f.m.Hover(ctx, f.crate, at); h.State != AnswerFinal || h.Text != "`pour`" || h.Lang != "rust" {
		t.Errorf("hover: %+v", h)
	}
	file, err := f.m.ReadOutside(f.crate)
	if g := f.m.Highlights(ctx, f.crate, at); g.State != AnswerFinal || len(g.Items) != 1 || g.Hash != file.Hash || err != nil {
		t.Errorf("highlights: %+v %v", g, err)
	}
	o := f.m.Outline(ctx, f.crate)
	if o.State != AnswerFinal || len(o.Symbols) != 1 || o.Symbols[0].Location.Path != "" || o.Symbols[0].Location.Outside != tilde || o.Symbols[0].Location.Source == nil {
		t.Errorf("outline: %+v", o)
	}
	if n := strings.Count(asked(), fileURI(f.crate)); n != 6 {
		t.Errorf("control: the server heard of the file %d times, want 6", n)
	}
	if strings.Contains(asked(), `didOpen {"textDocument":{"languageId":"rust","text":"//! A made-up`) {
		t.Error("the library's text was given to the server")
	}

	// The others, one by one. The server has an answer to each (above).
	before := strings.Count(asked(), "teapot")
	c := f.m.UseCounts(ctx, f.crate, []Position{at})
	refused("use counts", c.Counts[0].State, "it has none")
	hi := f.m.InlayTypes(ctx, f.crate, 1, 2)
	refused("inlay types", hi.State, hi.Reason)
	mk := f.m.Semantic(ctx, f.crate)
	refused("marks", mk.State, mk.Reason)
	for _, side := range []Side{SideIn, SideOut} {
		r := f.m.Calls(ctx, f.crate, at, "pour", side)
		refused("calls", r.State, r.Reason)
		r = f.m.Types(ctx, f.crate, at, "pour", side)
		refused("types", r.State, r.Reason)
		if md := f.m.Modules(ctx, Rust, f.crate, side); md.State != AnswerUnavailable && len(md.Edges)+len(md.Files) != 0 {
			t.Errorf("modules: %+v", md)
		}
	}
	if a := f.m.referencesWith(ctx, f.crate, at, false, nil); a.State != AnswerUnavailable {
		t.Errorf("the uses that are counted: %+v", a)
	}
	if e := f.m.Problems(ctx, f.crate); len(e.Items) != 0 || e.File != CoverNone {
		t.Errorf("problems: %+v", e)
	}
	f.m.Viewed(f.crate)
	time.Sleep(100 * time.Millisecond)
	if n := strings.Count(asked(), "teapot"); n != before {
		t.Errorf("the server was asked about it %d times more", n-before)
	}
	// and they do answer in the folder
	if hi := f.m.InlayTypes(ctx, "x.rs", 1, 2); hi.State != AnswerFinal {
		t.Errorf("control: %+v", hi)
	}
}

// Taking trust back closes what was open, also for an answer that is on its way.
func TestTrustTakenBackCloses(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	ctx, at := context.Background(), Position{Line: 1, Col: 3}
	a := f.points(t, f.crate)
	if len(a.Items) != 1 || a.Items[0].Source == nil || !f.canRead(f.crate) {
		t.Fatalf("%+v", a)
	}
	old := f.m.Servers()[Rust]
	if err := f.m.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.m.ReadOutside(f.crate); !errors.Is(err, ErrNotTrusted) {
		t.Errorf("without trust: %v", err)
	}
	if h := f.m.Hover(ctx, f.crate, at); h.State != AnswerUnavailable || h.Server.State != StateUntrusted {
		t.Errorf("without trust: %+v", h)
	}
	// Trust alone does not open it again: an answer has to name it anew.
	if err := f.m.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.m.ReadOutside(f.crate); !errors.Is(err, outside.ErrNotNamed) {
		t.Errorf("trusted again: %v", err)
	}
	late := []Location{{abs: f.crate, Outside: "~"}}
	f.m.admit(old, late, true)
	if late[0].Source != nil || late[0].Preview != "" || f.canRead(f.crate) {
		t.Errorf("an answer of the old server opened it: %+v", late)
	}
	// The control: the door itself has nothing against that file.
	if _, ok := f.m.out.Admit(f.crate); !ok || !f.canRead(f.crate) {
		t.Error("control: the door does not take the file at all")
	}

	// An answer that is on its way while trust goes.
	f.m.out.Forget()
	f.points(t, f.crate)
	f.m.out.Forget()
	gate := filepath.Join(t.TempDir(), "go")
	f.say(t, toldScript{Wait: gate, Answers: map[string]any{"textDocument/definition": []any{toldAt(f.crate, 1, 7, 11)}}})
	n := strings.Count(readLog(f.log), "textDocument/definition")
	done := make(chan Answer)
	go func() { done <- f.m.Definition(ctx, "x.rs", at) }()
	waitFor(t, 5*time.Second, "the question", func() bool { return strings.Count(readLog(f.log), "textDocument/definition") > n })
	writeFiles(t, filepath.Dir(gate), map[string]string{"go": "\n"})
	if err := f.m.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	<-done
	if _, ok := f.m.out.Named(f.crate); ok {
		t.Error("an answer on its way opened it")
	}
}

// The same with many answers at once (run with -race).
func TestTrustWhileAnswering(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	f.points(t, f.crate)
	opened := 0
	for range 5 {
		if err := f.m.SetTrust(true); err != nil {
			t.Fatal(err)
		}
		f.m.Viewed("x.rs")
		f.settle(t, Rust, 10*time.Second)
		var wg sync.WaitGroup
		var mu sync.Mutex
		stop := make(chan struct{})
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
					}
					if a := f.m.Definition(context.Background(), "x.rs", Position{Line: 1, Col: 3}); len(a.Items) == 1 && a.Items[0].Source != nil {
						mu.Lock()
						opened++
						mu.Unlock()
					}
				}
			}()
		}
		time.Sleep(20 * time.Millisecond)
		if err := f.m.SetTrust(false); err != nil {
			t.Fatal(err)
		}
		if _, ok := f.m.out.Named(f.crate); ok {
			t.Error("open right after trust was taken back")
		}
		close(stop)
		wg.Wait()
		if _, ok := f.m.out.Named(f.crate); ok {
			t.Error("a late answer opened it")
		}
	}
	if opened == 0 {
		t.Error("control: no answer opened anything")
	}
}

// The manager of a folder that is closed reads nothing any more, though the
// folder is trusted still, and an answer of its server opens nothing.
func TestClosedFolderCloses(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	f.points(t, f.crate)
	if !f.canRead(f.crate) {
		t.Fatal("control: it was not open")
	}
	s := f.m.Servers()[Rust]
	f.m.Close()
	if !f.m.Trusted() || f.canRead(f.crate) {
		t.Error("open after the folder was closed")
	}
	f.m.admit(s, []Location{{abs: f.crate}}, true)
	if _, ok := f.m.out.Admit(f.crate); ok || f.canRead(f.crate) {
		t.Error("opened after the folder was closed")
	}
}

// Many places outside: the first files are read for their lines, all can be opened.
func TestOutsidePreviewsAreFew(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	dir := filepath.Dir(f.crate)
	var paths []string
	for i := range maxOutsidePreviews + 5 {
		p := filepath.Join(dir, "m"+itoa(i)+".rs")
		writeFiles(t, dir, map[string]string{filepath.Base(p): "\npub fn pour() {}\n"})
		paths = append(paths, p, p)
	}
	a := f.points(t, paths...)
	lines, open := 0, 0
	for _, l := range a.Items {
		if l.Preview != "" {
			lines++
		}
		if l.Source != nil {
			open++
		}
	}
	if lines != maxOutsidePreviews || open != maxOutsidePreviews+5 {
		t.Errorf("%d lines, %d open of %d", lines, open, len(a.Items))
	}
}

// svelteserver counts the lines of Svelte's own types without a block that it
// takes out (the real one: TestLibrariesOpen, a rune).
func TestBelowTheBlankInSvelte(t *testing.T) {
	const file = "node_modules/svelte/types/index.d.ts"
	lines := strings.Split("declare module 'svelte' {\n\tfoo: 1;\n}\ndeclare module '*.svelte' {\n\ta;\n\tb;\n}\n\n// the rune\ndeclare function $state(): any;\nlet $state2;\n", "\n")
	at := func(line, from, to int) Location {
		return Location{Path: file, Start: Position{line, from}, End: Position{line, to}}
	}
	for _, c := range []struct {
		what string
		l    Location
		want int
	}{
		{"below the block", at(7, 17, 23), 10},
		{"given as it is", at(10, 17, 23), 10},
		{"above the block", at(2, 1, 4), 2},
		{"part of a name, there and here", at(8, 5, 10), 8},
		{"past the end", at(99, 1, 4), 99},
		{"in another file", Location{Path: "src/index.d.ts", Start: Position{7, 17}, End: Position{7, 23}}, 7},
		{"outside the folder", Location{abs: "/lib/" + file, Start: Position{7, 17}, End: Position{7, 23}}, 10},
	} {
		n := c.l.End.Line - c.l.Start.Line
		c.l.read(lines)
		if c.l.Start.Line != c.want || c.l.End.Line-c.l.Start.Line != n || c.want == 10 && c.l.Preview != "declare function $state(): any;" {
			t.Errorf("%s: %+v, want line %d", c.what, c.l, c.want)
		}
	}
	short := at(7, 17, 23)
	short.read(lines[:5]) // the block does not end
	if short.Start.Line != 7 {
		t.Errorf("%+v", short)
	}
}

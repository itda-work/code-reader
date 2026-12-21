package lsp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// edgeKeys writes each edge as name@path:line (where) xN (N call sites when
// more than one); a node outside the folder is name@outside.
func edgeKeys(a RelAnswer) []string {
	var out []string
	for _, e := range a.Edges {
		n := e.Node
		k := n.Name + "@"
		if n.Location.Outside != "" {
			k += "outside"
		} else {
			k += n.Location.Path + ":" + itoa(n.Location.Start.Line)
		}
		if len(e.Sites) > 1 {
			k += " x" + itoa(len(e.Sites))
		}
		out = append(out, k)
	}
	return out
}

type relCase struct {
	what  string
	types bool
	file  string
	at    string // "fn leaf": the symbol's name is the last word
	n     int    // which occurrence of at
	side  Side
	want  []string
	// missing are callers the picture is expected not to show (the limits
	// written on the picture)
	missing []string
}

func runRelCases(t *testing.T, f *fixture, cases []relCase) {
	ctx := context.Background()
	for _, c := range cases {
		p := f.posOf(t, c.file, c.at, c.n)
		p.Col += utf16Len(c.at[:strings.LastIndex(c.at, " ")+1])
		var a RelAnswer
		if c.types {
			a = f.m.Types(ctx, c.file, p, "", c.side)
		} else {
			a = f.m.Calls(ctx, c.file, p, "", c.side)
		}
		got := edgeKeys(a)
		root := ""
		if a.Root != nil {
			root = a.Root.Name + " (" + a.Root.Kind + ", " + a.Root.Container + ")"
		}
		t.Logf("%-32s %-3s root=%s state=%s asked=%d edges=%v unsupported=%q via=%q", c.what, c.side, root, a.State, a.Asked, got, a.Unsupported, a.Via)
		if a.State != AnswerFinal {
			t.Errorf("%s: state %s (%s)", c.what, a.State, a.Reason)
		}
		if c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s %s: edges %v, want %v", c.what, c.side, got, c.want)
		}
		for _, m := range c.missing {
			for _, g := range got {
				if strings.HasPrefix(g, m+"@") {
					t.Errorf("%s: %s was expected to be missed by the server but is there", c.what, m)
				}
			}
		}
	}
}

// Test 2 (Rust): the pictures' edges on a made-up crate.
func TestRelationsRealRust(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	f := newFixture(t, relRustFixture(), true)
	f.m.Viewed("src/chain.rs")
	f.settle(t, Rust, 3*time.Minute)
	runRelCases(t, f, []relCase{
		{what: "leaf callers", file: "src/chain.rs", at: "fn leaf", side: SideIn, want: []string{"lower@src/chain.rs:10", "uses_std@src/chain.rs:28", "pointer@src/extra.rs:3", "area@src/shapes.rs:13"}, missing: []string{"via_macro"}},
		{what: "leaf callers from a call", file: "src/chain.rs", at: "    leaf", side: SideIn, want: []string{"lower@src/chain.rs:10", "uses_std@src/chain.rs:28", "pointer@src/extra.rs:3", "area@src/shapes.rs:13"}},
		{what: "top callees", file: "src/chain.rs", at: "fn top", side: SideOut, want: []string{"middle@src/chain.rs:6"}},
		{what: "middle callees", file: "src/chain.rs", at: "fn middle", side: SideOut, want: []string{"lower@src/chain.rs:10 x2"}},
		{what: "lower callers", file: "src/chain.rs", at: "fn lower", side: SideIn, want: []string{"middle@src/chain.rs:6 x2"}},
		{what: "uses_std callees", file: "src/chain.rs", at: "fn uses_std", side: SideOut, want: []string{"len@outside", "drop@outside"}},
		{what: "via_macro callees", file: "src/chain.rs", at: "fn via_macro", side: SideOut, want: []string{}},
		{what: "fact callers", file: "src/cycle.rs", at: "fn fact", side: SideIn, want: []string{"fact@src/cycle.rs:1"}},
		{what: "fact callees", file: "src/cycle.rs", at: "fn fact", side: SideOut, want: []string{"fact@src/cycle.rs:1"}},
		{what: "is_even callers", file: "src/cycle.rs", at: "fn is_even", side: SideIn, want: []string{"is_odd@src/cycle.rs:9"}},
		{what: "is_even callees", file: "src/cycle.rs", at: "fn is_even", side: SideOut, want: []string{"is_odd@src/cycle.rs:9"}},
		{what: "trait area callers", file: "src/shapes.rs", at: "fn area", side: SideIn, want: []string{"total@src/shapes.rs:28", "total_generic@src/shapes.rs:32", "square_area@src/shapes.rs:36"}},
		{what: "Square::area callers", file: "src/shapes.rs", at: "fn area", n: 1, side: SideIn, want: []string{"square_area@src/shapes.rs:36"}, missing: []string{"total"}},
		{what: "total callees", file: "src/shapes.rs", at: "fn total", side: SideOut, want: []string{"area@src/shapes.rs:2"}},
		{what: "total_generic callees", file: "src/shapes.rs", at: "fn total_generic", side: SideOut, want: []string{"area@src/shapes.rs:2"}},
		{what: "square_area callees", file: "src/shapes.rs", at: "fn square_area", side: SideOut, want: []string{"area@src/shapes.rs:13"}},
		{types: true, what: "Shape below", file: "src/shapes.rs", at: "trait Shape", side: SideOut, want: []string{"Square@src/shapes.rs:9", "Circle@src/shapes.rs:10"}},
		{types: true, what: "Shape above", file: "src/shapes.rs", at: "trait Shape", side: SideIn, want: []string{}},
		{types: true, what: "Square above", file: "src/shapes.rs", at: "struct Square", side: SideIn, want: []string{"Shape@src/shapes.rs:1", "Named@src/shapes.rs:5"}},
		{types: true, what: "Square below", file: "src/shapes.rs", at: "struct Square", side: SideOut, want: []string{}},
		{types: true, what: "Named below", file: "src/shapes.rs", at: "trait Named", side: SideOut, want: []string{"Square@src/shapes.rs:9"}},
		{types: true, what: "Square from a use", file: "src/shapes.rs", at: "for Square", side: SideIn, want: []string{"Shape@src/shapes.rs:1", "Named@src/shapes.rs:5"}},
		// impl heads split over lines (review 1, item 6)
		{types: true, what: "Wrap above (multi-line impls)", file: "src/extra.rs", at: "struct Wrap", side: SideIn, want: []string{"Convert@src/extra.rs:9"}},
		{types: true, what: "Convert below", file: "src/extra.rs", at: "trait Convert", side: SideOut, want: []string{"Wrap@src/extra.rs:7"}},
	})
}

// Test 2 (Python).
func TestRelationsRealPython(t *testing.T) {
	needServer(t, Python)
	f := newFixture(t, relPythonFixture(), true)
	f.m.Viewed("pkg/chain.py")
	f.settle(t, Python, time.Minute)
	runRelCases(t, f, []relCase{
		{what: "leaf callers", file: "pkg/chain.py", at: "def leaf", side: SideIn, want: []string{"lower@pkg/chain.py:14", "uses_std@pkg/chain.py:26", "extra@pkg/extra.py:1", "main@pkg/extra.py:20", "area@pkg/shapes.py:14"}, missing: []string{"via_getattr"}},
		{what: "top callees", file: "pkg/chain.py", at: "def top", side: SideOut, want: []string{"middle@pkg/chain.py:10"}},
		{what: "middle callees", file: "pkg/chain.py", at: "def middle", side: SideOut, want: []string{"lower@pkg/chain.py:14 x2"}},
		{what: "lower callers", file: "pkg/chain.py", at: "def lower", side: SideIn, want: []string{"middle@pkg/chain.py:10 x2"}},
		{what: "uses_std callees", file: "pkg/chain.py", at: "def uses_std", side: SideOut, want: []string{"leaf@pkg/chain.py:18", "str@outside", "join@outside", "join@outside"}},
		{what: "via_getattr callees", file: "pkg/chain.py", at: "def via_getattr", side: SideOut, missing: []string{"leaf"}},
		{what: "fact callers", file: "pkg/cycle.py", at: "def fact", side: SideIn, want: []string{"fact@pkg/cycle.py:1"}},
		{what: "fact callees", file: "pkg/cycle.py", at: "def fact", side: SideOut, want: []string{"fact@pkg/cycle.py:1"}},
		{what: "is_even callers", file: "pkg/cycle.py", at: "def is_even", side: SideIn, want: []string{"is_odd@pkg/cycle.py:9"}},
		{what: "is_even callees", file: "pkg/cycle.py", at: "def is_even", side: SideOut, want: []string{"is_odd@pkg/cycle.py:9"}},
		{what: "Base.area callers", file: "pkg/shapes.py", at: "def area", side: SideIn, want: []string{"total@pkg/shapes.py:23"}},
		{what: "Square.area callers", file: "pkg/shapes.py", at: "def area", n: 1, side: SideIn, want: []string{"square_area@pkg/shapes.py:27"}, missing: []string{"total"}},
		{what: "total callees", file: "pkg/shapes.py", at: "def total", side: SideOut, want: []string{"area@pkg/shapes.py:5"}},
		{what: "square_area callees", file: "pkg/shapes.py", at: "def square_area", side: SideOut, want: []string{"Square@pkg/shapes.py:13", "area@pkg/shapes.py:14"}},
		{types: true, what: "Base below", file: "pkg/shapes.py", at: "class Base", side: SideOut, want: []string{"Mid@pkg/shapes.py:9", "Circle@pkg/shapes.py:18"}},
		{types: true, what: "Base above", file: "pkg/shapes.py", at: "class Base", side: SideIn, want: []string{"object@outside"}},
		{types: true, what: "Square above", file: "pkg/shapes.py", at: "class Square", side: SideIn, want: []string{"Mid@pkg/shapes.py:9"}},
		{types: true, what: "Mid below", file: "pkg/shapes.py", at: "class Mid", side: SideOut, want: []string{"Square@pkg/shapes.py:13"}},
	})
}

// rawIncoming asks rust-analyzer directly for the callers of the function at
// at, without the readiness gate. -1 when there was no item.
func rawIncoming(t *testing.T, s *Server, root, rel string, at Position) int {
	t.Helper()
	ctx := context.Background()
	var items []json.RawMessage
	if err := s.call(ctx, "textDocument/prepareCallHierarchy", map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(root, rel))},
		"position":     map[string]any{"line": at.Line - 1, "character": at.Col},
	}, &items); err != nil || len(items) == 0 {
		t.Logf("raw prepare: %v, %d items", err, len(items))
		return -1
	}
	var calls []json.RawMessage
	if err := s.call(ctx, "callHierarchy/incomingCalls", map[string]any{"item": items[0]}, &calls); err != nil {
		t.Logf("raw incoming: %v", err)
		return -1
	}
	return len(calls)
}

// Test 5 (Rust): asked right after opening, rust-analyzer gives no callers
// (or part of them) with nothing saying so (positive control). Through the
// core the answer is "counting" until the server is ready; then complete.
func TestRelationsBeforeIndexRust(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	const n = 40
	f := newFixture(t, manyUsesRust(n), true)
	at := Position{Line: 1, Col: 7}
	s, _ := f.m.Ensure(Rust)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f.m.whenConnected(ctx, s)
	if err := s.Open("src/lib.rs"); err != nil {
		t.Fatal(err)
	}
	early := rawIncoming(t, s, f.root, "src/lib.rs", at)
	a := f.m.Calls(ctx, "src/lib.rs", at, "", SideIn)
	t.Logf("direct, right after open: %d callers; through the core: state=%s edges=%d root=%v server=%s", early, a.State, len(a.Edges), a.Root != nil, a.Server.State)
	if a.State != AnswerCounting || len(a.Edges) != 0 || a.Root != nil {
		t.Errorf("before indexing the core must say counting with nothing, got %s with %d", a.State, len(a.Edges))
	}
	f.settle(t, Rust, 3*time.Minute)
	final := f.m.Calls(ctx, "src/lib.rs", at, "", SideIn)
	late := rawIncoming(t, s, f.root, "src/lib.rs", at)
	t.Logf("after ready: core %s %d, direct %d", final.State, len(final.Edges), late)
	if final.State != AnswerFinal || len(final.Edges) != n || late != n {
		t.Errorf("after indexing: core %s %d, direct %d, want %d", final.State, len(final.Edges), late, n)
	}
	if early >= n {
		t.Errorf("positive control: the direct early answer was already complete (%d)", early)
	}
}

// Test 8: a function called from 300 places (one per module). The time to
// the first picture (both sides of the middle, as the screen asks) and the
// requests sent to the server.
func TestRelationsManyCallersReal(t *testing.T) {
	for _, c := range []struct {
		lang  Lang
		files map[string]string
		file  string
		at    Position
	}{
		{Rust, manyUsesRust(300), "src/lib.rs", Position{Line: 1, Col: 7}},
		{Python, manyUsesPython(300), "pkg/core.py", Position{Line: 1, Col: 4}},
	} {
		t.Run(string(c.lang), func(t *testing.T) {
			needServer(t, c.lang)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			f := newFixture(t, c.files, true)
			f.m.Viewed(c.file)
			f.settle(t, c.lang, 3*time.Minute)
			ctx := context.Background()
			before := f.m.RelStats()
			start := time.Now()
			var in, out RelAnswer
			done := make(chan struct{})
			go func() { out = f.m.Calls(ctx, c.file, c.at, "", SideOut); close(done) }()
			in = f.m.Calls(ctx, c.file, c.at, "", SideIn)
			<-done
			took := time.Since(start)
			asked := f.m.RelStats() - before
			t.Logf("%s: first picture in %v, %d requests (in %d, out %d), %d callers", c.lang, took.Round(time.Millisecond), asked, in.Asked, out.Asked, len(in.Edges))
			if len(in.Edges) != 300 || in.State != AnswerFinal {
				t.Errorf("callers = %d (%s)", len(in.Edges), in.State)
			}
			// the same picture again: items and outlines come from memory
			start = time.Now()
			again := f.m.Calls(ctx, c.file, in.Root.Location.Start, in.Root.Name, SideIn)
			t.Logf("%s: asked again in %v with %d requests", c.lang, time.Since(start).Round(time.Millisecond), again.Asked)
			// review 2, item 3: what the remaining time is. The uses question
			// alone (one references request over 300 files) and its share.
			start = time.Now()
			refs := f.m.References(ctx, c.file, in.Root.Location.Start)
			t.Logf("%s: references alone in %v (%d uses)", c.lang, time.Since(start).Round(time.Millisecond), len(refs.Items))
		})
	}
}

// Review 1, item 2: the left side of a call picture matches the uses list.
// For every function and method of the samples, the call sites of the
// callers plus the uses outside any caller ("함수 밖") are the uses the line
// end counts (UseCounts), and every use of the list is in one of them.
func checkUsesMatch(t *testing.T, f *fixture, files ...string) {
	ctx := context.Background()
	bad := 0
	for _, d := range f.decls(t, files...) {
		a := f.m.Calls(ctx, d.path, d.at, "", SideIn)
		if a.Root == nil || (a.Root.Kind != "function" && a.Root.Kind != "method") {
			continue
		}
		cnt := f.m.UseCounts(ctx, d.path, []Position{d.at}).Counts[0]
		refs := f.m.References(ctx, d.path, d.at)
		sites := 0
		placed := map[string]bool{}
		mark := func(l Location) {
			placed[l.Path+l.Outside+":"+itoa(l.Start.Line)+":"+itoa(l.Start.Col)] = true
		}
		for _, e := range a.Edges {
			sites += len(e.Sites)
			for _, s := range e.Sites {
				mark(s)
			}
		}
		for _, s := range a.Elsewhere {
			mark(s)
		}
		left := sites + len(a.Elsewhere)
		var lost []string
		for _, r := range refs.Items {
			found := false
			for _, e := range a.Edges {
				for _, s := range e.Sites {
					if sameSpot(s, r) {
						found = true
					}
				}
			}
			for _, s := range a.Elsewhere {
				if sameSpot(s, r) {
					found = true
				}
			}
			if !found {
				lost = append(lost, r.Path+":"+itoa(r.Start.Line)+":"+itoa(r.Start.Col)+" "+strings.TrimSpace(r.Preview))
			}
		}
		uses := -1
		if a.Uses != nil {
			uses = *a.Uses
		}
		ok := left == cnt.Count && len(lost) == 0
		t.Logf("%-28s callers=%d sites=%d elsewhere=%d sum=%d useCount=%d (answer uses=%d) %s lost=%v",
			d.path+":"+d.name, len(a.Edges), sites, len(a.Elsewhere), left, cnt.Count, uses, map[bool]string{true: "ok", false: "DIFFERENT"}[ok], lost)
		if !ok {
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("%d functions whose left side does not match the uses list", bad)
	}
}

func TestRelationsUsesMatchRust(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	f := newFixture(t, relRustFixture(), true)
	f.m.Viewed("src/chain.rs")
	f.settle(t, Rust, 3*time.Minute)
	checkUsesMatch(t, f, "src/chain.rs", "src/cycle.rs", "src/shapes.rs", "src/extra.rs")
}

func TestRelationsUsesMatchPython(t *testing.T) {
	needServer(t, Python)
	f := newFixture(t, relPythonFixture(), true)
	f.m.Viewed("pkg/chain.py")
	f.settle(t, Python, time.Minute)
	checkUsesMatch(t, f, "pkg/chain.py", "pkg/cycle.py", "pkg/shapes.py", "pkg/extra.py")
}

// Review 1, item 5: a name defined twice in one module is two symbols. The
// answers tell them apart by Nth (the screen's key has no line), and each is
// asked on its own.
func TestRelationsSameNamePython(t *testing.T) {
	needServer(t, Python)
	f := newFixture(t, relPythonFixture(), true)
	f.m.Viewed("pkg/extra.py")
	f.settle(t, Python, time.Minute)
	ctx := context.Background()
	var roots []RelNode
	for n := 0; n < 2; n++ {
		p := f.posOf(t, "pkg/extra.py", "def twice", n)
		p.Col += 4
		a := f.m.Calls(ctx, "pkg/extra.py", p, "", SideIn)
		if a.Root == nil {
			t.Fatalf("twice #%d: no root (%s)", n, a.Reason)
		}
		// asked again as a drawn node: by its place and name
		again := f.m.Calls(ctx, "pkg/extra.py", a.Root.Location.Start, a.Root.Name, SideIn)
		t.Logf("twice #%d: root line %d nth %d container %q, callers %v (again from line %d: %v)", n, a.Root.Location.Start.Line, a.Root.Nth, a.Root.Container, edgeKeys(a), again.Root.Location.Start.Line, edgeKeys(again))
		if again.Root.Location.Start != a.Root.Location.Start {
			t.Errorf("twice #%d asked again landed on line %d", n, again.Root.Location.Start.Line)
		}
		roots = append(roots, *a.Root)
	}
	if roots[0].Nth != 0 || roots[1].Nth != 1 {
		t.Errorf("nth = %d, %d, want 0, 1", roots[0].Nth, roots[1].Nth)
	}
	if roots[0].Container != roots[1].Container || roots[0].Name != roots[1].Name {
		t.Errorf("the control is off: the two differ in more than Nth (%+v / %+v)", roots[0], roots[1])
	}
	// callers of first_user see twice; its callee is one of the two
	p := f.posOf(t, "pkg/extra.py", "def first_user", 0)
	p.Col += 4
	out := f.m.Calls(ctx, "pkg/extra.py", p, "", SideOut)
	for _, e := range out.Edges {
		t.Logf("first_user calls %s line %d nth %d", e.Node.Name, e.Node.Location.Start.Line, e.Node.Nth)
	}
}

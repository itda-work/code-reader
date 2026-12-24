package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

const relFakeX = `// fake calls
fn top -> mid
fn mid -> low low @out @link @std
fn low -> leaf
fn leaf ->
`

// relFake starts the fake server with a readiness signal over a folder with
// x.rs and y.rs (fakeCalls reads them), a sibling folder outside and a link
// in the folder that leads to it.
func relFake(t *testing.T) (*fixture, string, *Server) {
	t.Helper()
	f := newFixture(t, map[string]string{"x.rs": relFakeX, "y.rs": "fn other -> leaf leaf\n"}, true)
	base := filepath.Dir(f.root)
	writeFiles(t, base, map[string]string{"outside/c.fk": "secret\n", "outside/d.fk": "secret\n"})
	if err := os.Symlink(filepath.Join(base, "outside"), filepath.Join(f.root, "escape")); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(base, "fake.log")
	old := Builtin[Rust]
	Builtin[Rust] = []Spec{{Name: "fake-ra", Lang: Rust, Command: filepath.Base(os.Args[0]), Readiness: ReadyQuiescent, Config: noConfig}}
	t.Cleanup(func() { Builtin[Rust] = old })
	f.m.Close()
	f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"),
		Servers:  map[string]settings.LanguageServer{"rust": {Command: os.Args[0], Args: []string{"fake-lsp", "quiescent", logPath}}},
		Interval: 100 * time.Millisecond})
	t.Cleanup(f.m.Close)
	s, st := f.m.Ensure(Rust)
	if s == nil {
		t.Fatalf("no server: %+v", st)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f.m.whenConnected(ctx, s)
	return f, logPath, s
}

func prepAsked(logPath string) int {
	return strings.Count(readLog(logPath), "got textDocument/prepareCallHierarchy")
}

// Test 1 and 5 (core): before the server is ready nothing is asked and the
// state is "counting"; then both sides decode, call sites are counted, and
// nodes outside the folder only say where they are.
func TestCallsFake(t *testing.T) {
	f, logPath, s := relFake(t)
	ctx := context.Background()
	mid := Position{Line: 3, Col: 3}

	a := f.m.Calls(ctx, "x.rs", mid, "", SideOut)
	if a.State != AnswerCounting || len(a.Edges) != 0 || a.Root != nil {
		t.Fatalf("before ready: %+v", a)
	}
	if n := prepAsked(logPath); n != 0 {
		t.Errorf("asked the server %d times before it was ready", n)
	}
	// positive control: the server itself answers right away (a real one,
	// before indexing ends, answers with part of the truth; test 5 real)
	var items []map[string]any
	if err := s.call(ctx, "textDocument/prepareCallHierarchy", map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(f.root, "x.rs"))}, "position": f.m.toLSP("x.rs", mid)}, &items); err != nil || len(items) != 1 {
		t.Fatalf("control: the fake server should answer: %v %v", err, items)
	}

	ready(t, f, s)
	a = f.m.Calls(ctx, "x.rs", mid, "", SideOut)
	if a.State != AnswerFinal || a.Root == nil || a.Root.Name != "mid" || a.Root.Location.Path != "x.rs" || a.Root.Container != "x.rs" {
		t.Fatalf("out of mid: %+v", a)
	}
	if got := edgeKeys(a); !slices.Equal(got, []string{"low@x.rs:4 x2", "len@outside", "secret_fn@outside", "linked@outside"}) {
		t.Errorf("out of mid = %v", got)
	}
	if a.Outside != 3 {
		t.Errorf("outside = %d", a.Outside)
	}
	for _, e := range a.Edges {
		if e.Node.Location.Outside != "" && (e.Node.Location.Path != "" || e.Node.Location.Preview != "") {
			t.Errorf("an outside node carries a path or text: %+v", e.Node)
		}
	}
	if s := a.Edges[0].Sites; len(s) != 2 || s[0].Path != "x.rs" || s[0].Start != (Position{3, 10}) || s[1].Start != (Position{3, 14}) || s[0].Preview == "" {
		t.Errorf("call sites of low = %+v", s)
	}

	in := f.m.Calls(ctx, "x.rs", Position{Line: 5, Col: 3}, "leaf", SideIn)
	if got := edgeKeys(in); !slices.Equal(got, []string{"low@x.rs:4", "other@y.rs:1 x2"}) || in.State != AnswerFinal {
		t.Errorf("into leaf = %v (%s)", got, in.State)
	}
	// a place on a call means the function called
	onCall := f.m.Calls(ctx, "x.rs", Position{Line: 4, Col: 11}, "", SideIn)
	if onCall.Root == nil || onCall.Root.Name != "leaf" {
		t.Errorf("from a call: %+v", onCall.Root)
	}

	// unfolding a node an answer gave costs one request: its item is remembered
	low := a.Edges[0].Node
	before := prepAsked(logPath)
	b := f.m.Calls(ctx, low.Location.Path, low.Location.Start, low.Name, SideOut)
	if b.Asked != 1 || prepAsked(logPath) != before {
		t.Errorf("unfolding low asked %d requests (%d prepares)", b.Asked, prepAsked(logPath)-before)
	}
	if got := edgeKeys(b); !slices.Equal(got, []string{"leaf@x.rs:5"}) {
		t.Errorf("out of low = %v", got)
	}
}

// Test 6 (core): an item outside the folder. Positive control first: taking
// the server's path as it is gives a name that opens as if it were inside
// (through the link) and one that leaves the folder; through the core they
// are only "outside".
func TestCallsOutsideFake(t *testing.T) {
	f, _, s := relFake(t)
	ready(t, f, s)
	a := f.m.Calls(context.Background(), "x.rs", Position{Line: 3, Col: 3}, "mid", SideOut)
	reached := 0
	for _, e := range a.Edges {
		if e.Node.Location.Outside == "" {
			continue
		}
		// what the screen would get without repo.Locate: the server's own path
		// made relative to the folder
		naive := ""
		for _, raw := range []string{filepath.Join(f.root, "escape", "c.fk"), filepath.Join(f.root, "..", "outside", "d.fk")} {
			if strings.HasSuffix(raw, filepath.Base(e.Node.Location.Outside)) {
				naive, _ = filepath.Rel(f.root, raw)
			}
		}
		if naive == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(f.root, naive))
		if err == nil && strings.Contains(string(b), "secret") {
			reached++
			t.Logf("control: %q would open and show %q", naive, strings.TrimSpace(string(b)))
		}
		if _, err := f.repo.Read(naive); err == nil {
			if fl, _ := f.repo.Read(naive); fl.Kind == "text" {
				t.Errorf("repo.Read opened %q", naive)
			}
		}
	}
	if reached != 2 {
		t.Errorf("control: want both outside items readable by their raw path, got %d", reached)
	}
	if a.Outside != 3 {
		t.Errorf("outside = %d: %+v", a.Outside, a.Edges)
	}
}

// Test 1 and 7 (core): asked with an item from before a disk change. The
// remembered items are forgotten; the symbol is found again by its name
// when lines moved, and said to be gone when it was removed.
func TestCallsStaleFake(t *testing.T) {
	f, logPath, s := relFake(t)
	ready(t, f, s)
	ctx := context.Background()
	f.m.Viewed("x.rs")
	low := Position{Line: 4, Col: 3}
	if a := f.m.Calls(ctx, "x.rs", low, "low", SideOut); a.Root == nil || a.Root.Location.Start != low {
		t.Fatalf("low before: %+v", a)
	}
	// two lines are put above low
	writeFiles(t, f.root, map[string]string{"x.rs": strings.Replace(relFakeX, "fn low", "fn new1 -> leaf\nfn new2 -> \nfn low", 1)})
	f.m.CheckDisk(context.Background())
	waitFor(t, 3*time.Second, "the change given to the server", func() bool { return strings.Contains(readLog(logPath), "new1") })
	// positive control: the old place now holds another function
	var items []lspHierItem
	s.call(ctx, "textDocument/prepareCallHierarchy", map[string]any{
		"textDocument": map[string]any{"uri": fileURI(filepath.Join(f.root, "x.rs"))}, "position": f.m.toLSP("x.rs", low)}, &items)
	if len(items) != 1 || items[0].Name != "new1" {
		t.Fatalf("control: the old place should hold new1: %+v", items)
	}
	a := f.m.Calls(ctx, "x.rs", low, "low", SideOut)
	if a.Gone || a.Root == nil || a.Root.Name != "low" || a.Root.Location.Start != (Position{Line: 6, Col: 3}) {
		t.Errorf("low after lines moved: gone=%v root=%+v", a.Gone, a.Root)
	}
	if got := edgeKeys(a); !slices.Equal(got, []string{"leaf@x.rs:7"}) {
		t.Errorf("out of low after the change = %v", got)
	}
	// low is removed
	writeFiles(t, f.root, map[string]string{"x.rs": strings.Replace(relFakeX, "fn low -> leaf\n", "", 1)})
	f.m.CheckDisk(context.Background())
	waitFor(t, 3*time.Second, "the removal given to the server", func() bool {
		b, _ := os.ReadFile(filepath.Join(f.root, "x.rs"))
		return !strings.Contains(string(b), "fn low") && strings.Count(readLog(logPath), "didChange") >= 2
	})
	time.Sleep(100 * time.Millisecond)
	a = f.m.Calls(ctx, "x.rs", Position{Line: 6, Col: 3}, "low", SideOut)
	if !a.Gone || a.Root != nil || len(a.Edges) != 0 {
		t.Errorf("removed low: %+v", a)
	}
}

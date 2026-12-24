package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// quiescentFake starts the fake server as if it were a server with a
// readiness signal (like rust-analyzer): indexing until the test sends
// "test/ready". x.rs has an import on its first line.
func quiescentFake(t *testing.T, mode string, with ...func(*Options)) (*fixture, string, *Server) {
	t.Helper()
	f := newFixture(t, map[string]string{
		"x.rs": "use crate::thing;\nfn main() { thing(); }\nlet mut x = y += 1;\n    self.a = x;\n",
	}, true)
	base := filepath.Dir(f.root)
	logPath := filepath.Join(base, "fake.log")
	old := Builtin[Rust]
	Builtin[Rust] = []Spec{{Name: "fake-ra", Lang: Rust, Command: filepath.Base(os.Args[0]), Readiness: ReadyQuiescent, Config: noConfig}}
	t.Cleanup(func() { Builtin[Rust] = old })
	f.m.Close()
	o := Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"),
		Servers:  map[string]settings.LanguageServer{"rust": {Command: os.Args[0], Args: []string{"fake-lsp", mode, logPath}}},
		Interval: 100 * time.Millisecond}
	for _, w := range with {
		w(&o)
	}
	f.m = NewManager(o)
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

func ready(t *testing.T, f *fixture, s *Server) {
	t.Helper()
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	conn.Notify("test/ready", nil)
	waitFor(t, 5*time.Second, "ready", func() bool { return s.Status().State == StateReady })
}

func refsAsked(logPath string) int {
	return strings.Count(readLog(logPath), "got textDocument/references")
}

// Uses counts: nothing before the server is ready, then the length of the
// uses list without the import; remembered, asked once per declaration;
// forgotten when files change on disk or the server's state changes.
func TestUseCountsRememberAndForget(t *testing.T) {
	f, logPath, s := quiescentFake(t, "quiescent")
	ctx := context.Background()
	at := []Position{{Line: 2, Col: 3}, {Line: 3, Col: 0}}

	// before the server is ready: counting, and no question to the server
	a := f.m.UseCounts(ctx, "x.rs", at)
	for _, c := range a.Counts {
		if c.State != AnswerCounting {
			t.Errorf("before ready: %+v", c)
		}
	}
	if n := refsAsked(logPath); n != 0 {
		t.Errorf("before ready the server was asked %d times", n)
	}
	// positive control: asked directly, the fake gives an answer at once (a
	// count of 0 would be shown on every declaration otherwise)
	if n := rawRefs(t, s, f.root, "x.rs", at[0]); n == 0 {
		t.Fatalf("control: direct answer empty")
	}
	base := refsAsked(logPath)

	ready(t, f, s)
	a = f.m.UseCounts(ctx, "x.rs", at)
	got := []int{a.Counts[0].Count, a.Counts[1].Count}
	// asked at line 2 (0-based 1): 2 uses + the import; line 3: 3 + import
	if !slices.Equal(got, []int{2, 3}) || a.Counts[0].State != AnswerFinal || a.Asked != 2 {
		t.Errorf("counts %v (%+v), asked %d", got, a.Counts, a.Asked)
	}
	// the same number as the uses list
	list := f.m.References(ctx, "x.rs", at[0])
	if len(list.Items) != a.Counts[0].Count {
		t.Errorf("list %d != count %d", len(list.Items), a.Counts[0].Count)
	}
	if refsAsked(logPath)-base != 3 {
		t.Errorf("server asked %d times for 2 counts and 1 list", refsAsked(logPath)-base)
	}

	// remembered: no question the second time
	before := refsAsked(logPath)
	a = f.m.UseCounts(ctx, "x.rs", at)
	if a.Asked != 0 || refsAsked(logPath) != before || a.Counts[1].Count != 3 {
		t.Errorf("second time: asked %d (%d to the server), counts %+v", a.Asked, refsAsked(logPath)-before, a.Counts)
	}
	// only the new declaration is asked
	a = f.m.UseCounts(ctx, "x.rs", append(at, Position{Line: 4, Col: 0}))
	if a.Asked != 1 || a.Counts[2].Count != 4 {
		t.Errorf("one new declaration: asked %d, %+v", a.Asked, a.Counts)
	}

	// a change on disk (after the first look at it): forgotten
	waitFor(t, 3*time.Second, "the first listing", func() bool { return f.m.TreeStats().Files > 0 })
	writeFiles(t, f.root, map[string]string{"y.rs": "fn y() {}\n"})
	f.m.CheckDisk(context.Background())
	waitFor(t, 3*time.Second, "forgotten after a disk change", func() bool {
		return f.m.UseCounts(ctx, "x.rs", at[:1]).Asked == 1
	})

	// the server indexing again: forgotten, and counting until ready
	f.m.UseCounts(ctx, "x.rs", at)
	s.mu.Lock()
	s.conn.Notify("test/indexing", nil)
	s.mu.Unlock()
	waitFor(t, 3*time.Second, "indexing", func() bool { return s.Status().State == StateIndexing })
	if a := f.m.UseCounts(ctx, "x.rs", at); a.Counts[0].State != AnswerCounting {
		t.Errorf("while indexing again: %+v", a.Counts[0])
	}
	ready(t, f, s)
	if a := f.m.UseCounts(ctx, "x.rs", at); a.Asked != 2 {
		t.Errorf("after indexing again asked %d, want 2", a.Asked)
	}
	asked, mem := f.m.CountStats()
	t.Logf("count questions to the server %d, from memory %d", asked, mem)
}

// A count that leaves places out says why and is remembered like a final one.
func TestUseCountsThatCanBeShort(t *testing.T) {
	ctx := context.Background()
	at := []Position{{Line: 2, Col: 3}, {Line: 3, Col: 0}}
	numbers := func(a CountAnswer) (out []int) {
		for _, c := range a.Counts {
			out = append(out, c.Count)
		}
		return out
	}
	f, _, s := quiescentFake(t, "quiescent")
	ready(t, f, s)
	const why = "어느 폴더의 사용처는 빠집니다"
	s.mu.Lock()
	s.seen = &survey{lack: why}
	s.mu.Unlock()
	for _, asked := range []int{2, 0} {
		a := f.m.UseCounts(ctx, "x.rs", at)
		if !slices.Equal(numbers(a), []int{2, 3}) || a.Asked != asked || a.Counts[0].State != AnswerProvisional || a.Counts[1].Reason != why {
			t.Errorf("asked %d, want %d: %+v", a.Asked, asked, a.Counts)
		}
	}
	// control: with nothing left out they are final
	s.mu.Lock()
	s.seen = nil
	s.mu.Unlock()
	f.m.forget(Rust)
	if a := f.m.UseCounts(ctx, "x.rs", at); a.Counts[0].State != AnswerFinal || a.Counts[0].Reason != "" {
		t.Errorf("control: %+v", a.Counts)
	}

}

// One from a server that does not tell when it is ready is asked for each time.
func TestUseCountsWithoutReadiness(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	at := []Position{{Line: 2, Col: 3}, {Line: 3, Col: 0}}
	f, _ := fakeManager(t, "normal", true)
	f.m.WaitSettled(ctx, Rust)
	for range 2 {
		a := f.m.UseCounts(ctx, "x.rs", at)
		if a.Asked != 2 || a.Counts[0].State != AnswerProvisional || a.Counts[0].Reason != "" || a.Counts[0].Count == 0 {
			t.Errorf("no readiness signal: asked %d, %+v", a.Asked, a.Counts)
		}
	}
}

// An answer that comes after the files changed is not remembered: the next
// question goes to the server again.
func TestUseCountsLateAnswerNotKept(t *testing.T) {
	f, logPath, s := quiescentFake(t, "slowrefs")
	ready(t, f, s)
	ctx := context.Background()
	at := []Position{{Line: 2, Col: 3}}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); f.m.UseCounts(ctx, "x.rs", at) }()
	waitFor(t, 3*time.Second, "question sent", func() bool { return refsAsked(logPath) == 1 })
	f.m.forget(Rust) // what a disk change does while the answer is on its way
	wg.Wait()
	if a := f.m.UseCounts(ctx, "x.rs", at); a.Asked != 1 {
		t.Errorf("the late answer was remembered (asked %d)", a.Asked)
	}
	// control: without the change, the answer is remembered
	if a := f.m.UseCounts(ctx, "x.rs", at); a.Asked != 0 {
		t.Errorf("control: not remembered (asked %d)", a.Asked)
	}
}

// Semantic tokens: decoded through the table; inferred types: only kind Type,
// asked for a range clamped to the file.
func TestSemanticAndInlayFake(t *testing.T) {
	f, logPath, s := quiescentFake(t, "quiescent")
	ctx := context.Background()
	if a := f.m.Semantic(ctx, "x.rs"); a.State != AnswerCounting {
		t.Errorf("semantic before ready: %+v", a)
	}
	if a := f.m.InlayTypes(ctx, "x.rs", 1, 10); a.State != AnswerCounting {
		t.Errorf("hints before ready: %+v", a)
	}
	ready(t, f, s)
	m := f.m.Semantic(ctx, "x.rs")
	want := []Mark{{Line: 2, Col: 4, Len: 1, Look: "mutable"}, {Line: 2, Col: 7, Len: 1, Look: "mutable"}, {Line: 3, Col: 4, Len: 4, Look: "self"}}
	if m.State != AnswerFinal || !slices.Equal(m.Marks, want) {
		t.Errorf("marks %+v, want %+v", m.Marks, want)
	}
	h := f.m.InlayTypes(ctx, "x.rs", 1, 100)
	wantH := []Hint{{Line: 2, Col: 5, Label: "u32"}, {Line: 3, Col: 3, Label: "Vec<u8>"}}
	if h.State != AnswerFinal || !slices.Equal(h.Hints, wantH) {
		t.Errorf("hints %+v, want %+v", h.Hints, wantH)
	}
	// the range was clamped to the file's 5 lines (the last is empty)
	if !strings.Contains(readLog(logPath), `"end":{"character":0,"line":4}`) {
		t.Errorf("range not clamped: %s", readLog(logPath))
	}
}

func TestDecodeTokens(t *testing.T) {
	// ty's legend
	lg := compileLegend([]string{"namespace", "class", "parameter", "selfParameter", "clsParameter", "variable"},
		[]string{"definition", "readonly"})
	got := decodeTokens([]uint32{0, 10, 4, 3, 1, 0, 6, 1, 2, 1, 2, 4, 3, 4, 0, 0, 5, 1, 5, 0}, lg)
	want := []Mark{{Line: 1, Col: 10, Len: 4, Look: "self"}, {Line: 3, Col: 4, Len: 3, Look: "self"}}
	if !slices.Equal(got, want) {
		t.Errorf("ty: %+v, want %+v", got, want)
	}
	// a legend without "mutable": the rule cannot apply
	if got := decodeTokens([]uint32{0, 0, 1, 5, 0}, lg); len(got) != 0 {
		t.Errorf("no mutable modifier: %+v", got)
	}
	// a self parameter that is also mutable takes both looks
	both := compileLegend([]string{"selfParameter", "operator"}, []string{"mutable"})
	if got := decodeTokens([]uint32{0, 2, 4, 0, 1, 0, 6, 2, 1, 1}, both); !slices.Equal(got, []Mark{{Line: 1, Col: 2, Len: 4, Look: "mutable self"}}) {
		t.Errorf("both looks, operator left out: %+v", got)
	}
	// short data is ignored, not read past
	if got := decodeTokens([]uint32{0, 0, 1}, lg); len(got) != 0 {
		t.Errorf("short data: %+v", got)
	}
}

func TestIsImportLine(t *testing.T) {
	yes := map[Lang][]string{
		Rust:   {"use crate::a;", "  pub use a::b;", "pub(crate) use x::{y, z};", "extern crate core;"},
		Python: {"import os", "from a.b import c", "    from . import x"},
	}
	no := map[Lang][]string{
		Rust:   {"user();", "let used = 1;", "pub fn usex() {}", "// use a;"},
		Python: {"important()", "from_x = 1", "x = 'from a import b'"},
	}
	for l, ls := range yes {
		for _, s := range ls {
			if !isImportLine(l, s) {
				t.Errorf("%s %q is an import", l, s)
			}
		}
	}
	for l, ls := range no {
		for _, s := range ls {
			if isImportLine(l, s) {
				t.Errorf("%s %q is not an import", l, s)
			}
		}
	}
}

// The line of a use is cut at 300 units, and not within one picture.
func TestPreviewOfALongLine(t *testing.T) {
	for s, want := range map[string]string{
		"a\r":                           "a",
		strings.Repeat("a", 300):        strings.Repeat("a", 300),
		strings.Repeat("a", 301):        strings.Repeat("a", 300) + "…",
		strings.Repeat("a", 299) + "🦀b": strings.Repeat("a", 299) + "…",
		strings.Repeat("a", 296) + "👩\u200d💻👩":     strings.Repeat("a", 296) + "…",
		strings.Repeat("a", 295) + "👩\u200d💻 more": strings.Repeat("a", 295) + "👩\u200d💻…",
	} {
		if got := preview(s); got != want {
			t.Errorf("%q, want %q", got[max(0, len(got)-30):], want[max(0, len(want)-30):])
		}
	}
}

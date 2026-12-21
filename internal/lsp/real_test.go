package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func dump(t *testing.T, label string, v any) {
	b, _ := json.Marshal(v)
	t.Logf("%s: %s", label, b)
}

func symbolNames(syms []Symbol, depth int) []string {
	var out []string
	for _, s := range syms {
		out = append(out, s.Kind+" "+s.Name+"@"+itoa(s.Location.Start.Line)+":"+itoa(s.Location.Start.Col))
		if depth > 0 {
			out = append(out, symbolNames(s.Children, depth-1)...)
		}
	}
	return out
}

// Test 2 (Rust): definition, uses, implementations, outline and symbols on a
// made-up crate, with Korean and emoji before symbols and a proc macro.
func TestRealRust(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	canary := filepath.Join(t.TempDir(), "canary.txt")
	f := newFixture(t, rustFixture(canary), true)
	ctx := context.Background()
	f.m.Viewed("src/lib.rs")
	st := f.settle(t, Rust, 3*time.Minute)
	dump(t, "status", st)

	// definition of helper at its call after "한글🦀🦀" (UTF-16 columns)
	call := f.posOf(t, "src/lib.rs", "helper()", 1)
	def := f.m.Definition(ctx, "src/lib.rs", call)
	dump(t, "definition", def)
	if got := locKeys(def); !slices.Equal(got, []string{"src/lib.rs:4:7"}) || def.State != AnswerFinal {
		t.Errorf("definition of helper = %v (%s), want src/lib.rs:4:7", got, def.State)
	}

	// definition of the macro-made answer: the macro call
	ans := f.m.Definition(ctx, "src/lib.rs", f.posOf(t, "src/lib.rs", "answer()", 0))
	dump(t, "definition answer", ans)
	// Only resolvable when the proc macro was built and expanded: the macro
	// definition and the call that made the function.
	if got := locKeys(ans); !slices.Equal(got, []string{"mac/src/lib.rs:3:7", "src/lib.rs:8:0"}) {
		t.Errorf("definition of macro-made answer = %v, want the macro and its call", got)
	}

	refs := f.m.References(ctx, "src/lib.rs", f.posOf(t, "src/lib.rs", "helper", 0))
	dump(t, "references", refs)
	// 10:43 is the UTF-16 column after "한글🦀🦀" (bytes would give 51,
	// characters 41). The call inside the macro's output is not reported as a
	// use: its tokens carry the macro call's span (see the report).
	want := []string{"src/lib.rs:10:43", "src/lib.rs:13:4", "src/shapes.rs:10:35"}
	if got := locKeys(refs); !slices.Equal(got, want) || refs.State != AnswerFinal {
		t.Errorf("uses of helper = %v (%s), want %v", got, refs.State, want)
	}
	if len(refs.Items) > 0 && refs.Items[0].Preview != `pub fn first() -> u32 { let _s = "한글🦀🦀"; helper() + answer() }` {
		t.Errorf("preview = %q", refs.Items[0].Preview)
	}
	// uses of the macro-made function
	ra := f.m.References(ctx, "src/lib.rs", f.posOf(t, "src/lib.rs", "answer()", 0))
	dump(t, "references answer", ra)
	if got := locKeys(ra); !slices.Equal(got, []string{"src/lib.rs:8:0", "src/lib.rs:10:54"}) {
		t.Errorf("uses of answer = %v", got)
	}

	impl := f.m.Implementation(ctx, "src/shapes.rs", f.posOf(t, "src/shapes.rs", "Shape", 0))
	dump(t, "implementation", impl)
	if got := locKeys(impl); !slices.Equal(got, []string{"src/shapes.rs:9:15", "src/shapes.rs:13:15"}) {
		t.Errorf("implementations of Shape = %v", got)
	}

	out := f.m.Outline(ctx, "src/lib.rs")
	dump(t, "outline", out)
	if got := symbolNames(out.Symbols, 1); !slices.Equal(got, []string{"module shapes@2:8", "function helper@4:7", "function first@10:7", "function second@12:7"}) {
		t.Errorf("outline = %v", got)
	}

	syms := f.m.Symbols(ctx, Rust, "Square")
	dump(t, "symbols", syms)
	found := false
	for _, s := range syms.Symbols {
		if s.Name == "Square" && s.Location.Path == "src/shapes.rs" && s.Location.Start.Line == 6 {
			found = true
		}
	}
	if !found {
		t.Errorf("symbol Square not found: %v", syms.Symbols)
	}
	if b, err := os.ReadFile(canary); err != nil || len(b) == 0 {
		t.Errorf("build.rs did not run in a trusted folder (proc macros and build scripts are on): %v", err)
	}
}

// Test 2 (Python).
func TestRealPython(t *testing.T) {
	needServer(t, Python)
	f := newFixture(t, pythonFixture(), true)
	ctx := context.Background()
	f.m.Viewed("pkg/use.py")
	st := f.settle(t, Python, time.Minute)
	dump(t, "status", st)

	def := f.m.Definition(ctx, "pkg/use.py", f.posOf(t, "pkg/use.py", "helper()", 0))
	dump(t, "definition", def)
	if got := locKeys(def); !slices.Equal(got, []string{"pkg/core.py:14:4"}) {
		t.Errorf("definition of helper = %v, want pkg/core.py:14:4", got)
	}
	refs := f.m.References(ctx, "pkg/core.py", f.posOf(t, "pkg/core.py", "helper", 1))
	dump(t, "references", refs)
	// 4:25 is the UTF-16 column after "한글🐍🐍". ty does not count the
	// import as a use.
	want := []string{"pkg/core.py:11:15", "pkg/use.py:4:25", "pkg/use.py:8:11"}
	if got := locKeys(refs); !slices.Equal(got, want) || refs.State != AnswerFinal {
		t.Errorf("uses of helper = %v (%s), want %v", got, refs.State, want)
	}
	impl := f.m.Implementation(ctx, "pkg/core.py", f.posOf(t, "pkg/core.py", "run", 0))
	dump(t, "implementation", impl)
	if got := locKeys(impl); !slices.Equal(got, []string{"pkg/core.py:5:8", "pkg/core.py:10:8"}) {
		t.Errorf("implementations of Base.run = %v", got)
	}
	out := f.m.Outline(ctx, "pkg/core.py")
	dump(t, "outline", out)
	if got := symbolNames(out.Symbols, 1); !slices.Equal(got, []string{"class Base@4:6", "method run@5:8", "class Impl@9:6", "method run@10:8", "function helper@14:4"}) {
		t.Errorf("outline = %v", got)
	}
	syms := f.m.Symbols(ctx, Python, "Impl")
	dump(t, "symbols", syms)
	found := false
	for _, s := range syms.Symbols {
		if s.Name == "Impl" && s.Location.Path == "pkg/core.py" {
			found = true
		}
	}
	if !found {
		t.Errorf("symbol Impl not found")
	}
}

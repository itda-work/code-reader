package lsp

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// countedKinds are the outline kinds that get a use count on screen
// (frontend/src/lib/inlays.ts has the same list): functions, methods and
// types. Fields, variables and constants do not.
var countedKinds = []string{"function", "method", "struct", "enum", "interface", "class"}

func rustCountFixture() map[string]string {
	return map[string]string{
		"Cargo.toml": "[package]\nname = \"counts\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"counts\"\nversion = \"0.1.0\"\n",
		"src/lib.rs": `pub mod util;
pub mod shapes;
use crate::util::helper;
use crate::util::{
    twice,
    Kind,
};
use crate::shapes::{Shape, Square};

pub fn first() -> u32 {
    let mut total = helper();
    total += twice(2);
    total
}

pub fn second(k: Kind) -> u32 {
    match k { Kind::A => helper(), Kind::B => Square.area() }
}

pub fn third() -> u32 { crate::util::helper() + first() }
`,
		"src/util.rs": `pub fn helper() -> u32 {
    1
}

pub fn twice(x: u32) -> u32 {
    x * 2
}

pub fn unused() {}

pub const LIMIT: u32 = 3;

pub enum Kind { A, B }
`,
		"src/shapes.rs": `use crate::util::helper;

pub trait Shape {
    fn area(&self) -> u32;
}

pub struct Square;

impl Shape for Square {
    fn area(&self) -> u32 { helper() + 1 }
}
`,
	}
}

func pythonCountFixture() map[string]string {
	return map[string]string{
		"pyproject.toml":  "[project]\nname = \"counts\"\nversion = \"0.1.0\"\n",
		"pkg/__init__.py": "",
		"pkg/util.py": `LIMIT = 3


def helper() -> int:
    return 1


def twice(x: int) -> int:
    return x * 2


def unused() -> None:
    pass


class Base:
    def run(self) -> int:
        return helper()
`,
		"pkg/main.py": `import pkg.util
from pkg.util import helper
from pkg.util import (
    twice,
    Base,
)


class Impl(Base):
    def run(self) -> int:
        return helper() + twice(2)


def first() -> int:
    return pkg.util.helper() + Impl().run()
`,
	}
}

type decl struct {
	path string
	name string
	at   Position
}

func (f *fixture) decls(t *testing.T, files ...string) []decl {
	t.Helper()
	var out []decl
	var walk func(path string, syms []Symbol)
	walk = func(path string, syms []Symbol) {
		for _, s := range syms {
			if slices.Contains(countedKinds, s.Kind) {
				out = append(out, decl{path, s.Name, s.Location.Start})
			}
			walk(path, s.Children)
		}
	}
	for _, p := range files {
		o := f.m.Outline(context.Background(), p)
		if o.State != AnswerFinal {
			t.Fatalf("outline of %s: %+v", p, o)
		}
		walk(p, o.Symbols)
	}
	return out
}

// importLines are the lines (path:line) that belong to imports, multi-line
// ones included.
func importLines(files map[string]string) map[string]bool {
	out := map[string]bool{}
	for p, body := range files {
		l := LangOf(p)
		if l == "" {
			continue
		}
		in := false
		for i, line := range strings.Split(body, "\n") {
			s := strings.TrimSpace(line)
			if isImportLine(l, line) {
				in = !strings.HasSuffix(s, ";") && strings.Contains(s, "{") || strings.HasSuffix(s, "(")
				out[fmt.Sprintf("%s:%d", p, i+1)] = true
				continue
			}
			if in {
				out[fmt.Sprintf("%s:%d", p, i+1)] = true
				if strings.Contains(s, "}") || strings.Contains(s, ")") {
					in = false
				}
			}
		}
	}
	return out
}

// Test 2: on the real servers, the count at every declaration equals the
// length of its uses list, and no use is an import line in either language.
// Positive control first: asked as slice 1 b asked (references.excludeImports
// not set, no filter in the core), rust-analyzer counts the use lines.
func TestCountsEqualListsReal(t *testing.T) {
	for _, l := range []Lang{Rust, Python} {
		t.Run(string(l), func(t *testing.T) {
			needServer(t, l)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			files, src := rustCountFixture(), []string{"src/lib.rs", "src/util.rs", "src/shapes.rs"}
			if l == Python {
				files, src = pythonCountFixture(), []string{"pkg/util.py", "pkg/main.py"}
			}
			imports := importLines(files)

			if l == Rust {
				// positive control: rust-analyzer as configured in slice 1 b
				old := Builtin[Rust]
				sp := old[0]
				sp.Config = func(c string) map[string]any {
					conf := RustAnalyzerConfig(c)
					delete(conf, "references")
					return conf
				}
				Builtin[Rust] = []Spec{sp}
				cf := newFixture(t, files, true)
				cf.m.Viewed("src/util.rs")
				cf.settle(t, Rust, 3*time.Minute)
				s := cf.m.Servers()[Rust]
				at := cf.posOf(t, "src/util.rs", "helper", 0)
				var raw []lspLocation
				params := map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(cf.root, "src/util.rs"))},
					"position": map[string]any{"line": at.Line - 1, "character": at.Col}, "context": map[string]any{"includeDeclaration": false}}
				if err := s.call(context.Background(), "textDocument/references", params, &raw); err != nil {
					t.Fatal(err)
				}
				var onImports []string
				for _, loc := range cf.m.locations(raw) {
					if k := fmt.Sprintf("%s:%d", loc.Path, loc.Start.Line); imports[k] {
						onImports = append(onImports, k)
					}
				}
				t.Logf("control (1 b settings, no core filter): uses of helper %d, on import lines %v", len(raw), onImports)
				if len(onImports) == 0 {
					t.Fatalf("control: no use line counted; the change cannot be shown")
				}
				cf.m.Close()
				Builtin[Rust] = old
			}

			f := newFixture(t, files, true)
			f.m.Viewed(src[0])
			f.settle(t, l, 3*time.Minute)
			ds := f.decls(t, src...)
			ctx := context.Background()
			var table []string
			for _, p := range src {
				var at []Position
				var mine []decl
				for _, d := range ds {
					if d.path == p {
						at = append(at, d.at)
						mine = append(mine, d)
					}
				}
				ca := f.m.UseCounts(ctx, p, at)
				for i, d := range mine {
					c := ca.Counts[i]
					list := f.m.References(ctx, p, d.at)
					table = append(table, fmt.Sprintf("%s %s@%d count=%d list=%d", p, d.name, d.at.Line, c.Count, len(list.Items)))
					if c.State != AnswerFinal || list.State != AnswerFinal || c.Count != len(list.Items) {
						t.Errorf("%s %s: count %d (%s) != list %d (%s)", p, d.name, c.Count, c.State, len(list.Items), list.State)
					}
					for _, it := range list.Items {
						if k := fmt.Sprintf("%s:%d", it.Path, it.Start.Line); imports[k] {
							t.Errorf("%s %s: a use on an import line %s", p, d.name, k)
						}
					}
				}
			}
			t.Logf("declarations and counts:\n  %s", strings.Join(table, "\n  "))
			if len(ds) < 6 {
				t.Errorf("only %d declarations found: %v", len(ds), ds)
			}
		})
	}
}

// Semantic marks and inferred types from the real servers: `mut` bindings
// underlined (not &mut parameters, not operators), Python self and cls;
// types only for variables without one (no closure parameters, no argument
// names, no chained calls).
func TestOverlaysReal(t *testing.T) {
	for _, l := range []Lang{Rust, Python} {
		t.Run(string(l), func(t *testing.T) {
			needServer(t, l)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			var files map[string]string
			var rel string
			var wantMarks []string
			var wantHints []string
			if l == Rust {
				rel = "src/lib.rs"
				files = map[string]string{
					"Cargo.toml": "[package]\nname = \"ov\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
					"Cargo.lock": "version = 4\n\n[[package]]\nname = \"ov\"\nversion = \"0.1.0\"\n",
					rel: `pub fn first(count: u32) -> usize {
    let mut total = 0u32;
    let v = vec![1u32, 2];
    let n = v.iter().map(|x| x + 1).filter(|x| *x > 1).count();
    total += count;
    let typed: u8 = 1;
    n + total as usize + typed as usize
}
pub fn bump(mut x: u32, y: &mut u32) -> u32 { x += 1; *y += 1; x }
`,
				}
				// `y: &mut u32` too since review 1 (its declaration and *y += 1)
				wantMarks = []string{"2:12 total mutable", "5:4 total mutable", "7:8 total mutable", "9:16 x mutable", "9:24 y mutable", "9:46 x mutable", "9:55 y mutable", "9:63 x mutable"}
				// `typed` has its type written; closure parameters and the
				// chained calls get nothing
				wantHints = []string{"2:17 u32", "3:9 Vec<u32>", "4:9 usize"}
			} else {
				rel = "pkg/a.py"
				files = map[string]string{
					"pkg/__init__.py": "",
					rel: `def helper(a: int, b: int) -> int:
    return a + b


class A:
    def m(self) -> int:
        x = helper(1, 2)
        y: int = 2
        return x + y

    @classmethod
    def c(cls) -> object:
        return cls
`,
				}
				wantMarks = []string{"6:10 self self", "12:10 cls self", "13:15 cls self"}
				wantHints = []string{"7:9 int"}
			}
			f := newFixture(t, files, true)
			f.m.Viewed(rel)
			f.settle(t, l, 3*time.Minute)
			ctx := context.Background()
			lines := strings.Split(files[rel], "\n")
			word := func(line, col, n int) string {
				r := []rune(lines[line-1])
				return string(r[col : col+n]) // ASCII fixture: UTF-16 = runes
			}
			ma := f.m.Semantic(ctx, rel)
			var gotMarks []string
			for _, mk := range ma.Marks {
				gotMarks = append(gotMarks, fmt.Sprintf("%d:%d %s %s", mk.Line, mk.Col, word(mk.Line, mk.Col, mk.Len), mk.Look))
			}
			if ma.State != AnswerFinal || !slices.Equal(gotMarks, wantMarks) {
				t.Errorf("marks %v (%s), want %v", gotMarks, ma.State, wantMarks)
			}
			ha := f.m.InlayTypes(ctx, rel, 1, 1000)
			var gotHints []string
			for _, h := range ha.Hints {
				gotHints = append(gotHints, fmt.Sprintf("%d:%d %s", h.Line, h.Col, h.Label))
			}
			if ha.State != AnswerFinal || !slices.Equal(gotHints, wantHints) {
				t.Errorf("hints %v (%s), want %v", gotHints, ha.State, wantHints)
			}
			t.Logf("marks %v; hints %v", gotMarks, gotHints)
		})
	}
}

// Review 1, item 3: underlines on names through which a value can change.
// `mut` bindings and `&mut` ones (parameters, `&mut self`), declaration and
// uses, inside macro calls too; not `&self`, not `&T`, not `+=`.
func TestMutableMarksReal(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	const src = `use std::fmt;
pub struct P { pub v: u32 }
pub fn bump(y: &mut u32, z: &u32) -> u32 { *y += *z; println!("{}", y); *y }
impl P {
    pub fn set(&mut self, n: u32) { self.v = n; }
    pub fn get(&self) -> u32 { self.v }
}
impl fmt::Display for P {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result { write!(f, "{}", self.v) }
}
pub fn local() -> u32 { let mut a = 1; let r = &mut a; *r += 1; a }
`
	rel := "src/lib.rs"
	f := newFixture(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"mm\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"mm\"\nversion = \"0.1.0\"\n",
		rel:          src,
	}, true)
	f.m.Viewed(rel)
	f.settle(t, Rust, 3*time.Minute)
	lines := strings.Split(src, "\n")
	a := f.m.Semantic(context.Background(), rel)
	var got []string
	for _, mk := range a.Marks {
		got = append(got, fmt.Sprintf("%d:%d %s %s", mk.Line, mk.Col, string([]rune(lines[mk.Line-1])[mk.Col:mk.Col+mk.Len]), mk.Look))
	}
	t.Logf("marks: %v", got)
	want := []string{
		"3:12 y mutable", "3:44 y mutable", "3:68 y mutable", "3:73 y mutable", // y: &mut u32, *y +=, println!(…, y), *y
		"5:20 self mutable", "5:36 self mutable", // &mut self and self.v = n
		"9:18 f mutable", "9:66 f mutable", // f: &mut Formatter, write!(f, …)
		"11:32 a mutable", "11:43 r mutable", "11:52 a mutable", "11:56 r mutable", "11:64 a mutable", // let mut a, let r = &mut a
	}
	// nothing else: not z (&u32), not self of &self, not += (operators)
	if !slices.Equal(got, want) {
		t.Errorf("marks %v\nwant  %v", got, want)
	}
	for _, g := range got {
		if strings.Contains(g, " z ") || strings.Contains(g, "+=") || strings.HasPrefix(g, "6:") || strings.HasPrefix(g, "9:12 ") {
			t.Errorf("should not be marked: %q", g)
		}
	}
}

// Test 3 through UseCounts: right after opening, rust-analyzer's direct
// answer is short (positive control in TestBeforeIndexRust); the counts are
// "counting" until it is ready, then right.
func TestCountsBeforeIndexReal(t *testing.T) {
	needServer(t, Rust)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	const n = 40
	f := newFixture(t, manyUsesRust(n), true)
	at := []Position{{Line: 1, Col: 7}}
	s, _ := f.m.Ensure(Rust)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f.m.whenConnected(ctx, s)
	s.Open("src/lib.rs")
	direct := rawRefs(t, s, f.root, "src/lib.rs", at[0])
	early := f.m.UseCounts(ctx, "src/lib.rs", at)
	t.Logf("right after open: direct %d uses; UseCounts %s %d", direct, early.Counts[0].State, early.Counts[0].Count)
	if early.Counts[0].State == AnswerFinal {
		t.Errorf("a count was given before indexing ended: %+v", early.Counts[0])
	}
	if direct >= n {
		t.Logf("note: the direct answer was already complete this time (%d)", direct)
	}
	f.settle(t, Rust, 3*time.Minute)
	late := f.m.UseCounts(ctx, "src/lib.rs", at)
	if late.Counts[0].State != AnswerFinal || late.Counts[0].Count != n {
		t.Errorf("after indexing: %+v, want %d", late.Counts[0], n)
	}
}

// Test 5 in the core: a call added to a file that is not open raises the
// count, asked again after the change was told (as the screen does on
// lsp:changed), within the time the screen waits.
func TestCountsFollowDiskReal(t *testing.T) {
	for _, l := range []Lang{Rust, Python} {
		t.Run(string(l), func(t *testing.T) {
			needServer(t, l)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			var files map[string]string
			var defFile, other, add string
			var at Position
			if l == Rust {
				files, defFile, at, other, add = manyUsesRust(3), "src/lib.rs", Position{Line: 1, Col: 7}, "src/m1.rs", "pub fn more() -> u32 { crate::helper() }\n"
			} else {
				files, defFile, at, other, add = manyUsesPython(3), "pkg/core.py", Position{Line: 1, Col: 4}, "pkg/m1.py", "\n\ndef more() -> int:\n    return helper()\n"
			}
			f := newFixture(t, files, true)
			changed := make(chan Changed, 8)
			f.m.o.OnChanged = func(c Changed) { changed <- c }
			f.m.Viewed(defFile)
			f.settle(t, l, 3*time.Minute)
			ctx := context.Background()
			if c := f.m.UseCounts(ctx, defFile, []Position{at}).Counts[0]; c.Count != 3 {
				t.Fatalf("before: %+v", c)
			}
			appendFile(t, filepath.Join(f.root, other), add)
			t0 := time.Now()
			select {
			case <-changed:
			case <-time.After(10 * time.Second):
				t.Fatal("no change told")
			}
			told := time.Since(t0)
			// the screen asks again 300 ms after the change was told
			time.Sleep(300 * time.Millisecond)
			var c UseCount
			tries := 0
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); tries++ {
				c = f.m.UseCounts(ctx, defFile, []Position{at}).Counts[0]
				if c.State == AnswerFinal && c.Count == 4 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Logf("%s: told after %v, count %d (%s) after %v, %d question(s) after the screen's wait",
				l, told.Round(time.Millisecond), c.Count, c.State, time.Since(t0).Round(time.Millisecond), tries+1)
			if c.Count != 4 {
				t.Errorf("count did not follow: %+v", c)
			}
			if tries > 0 {
				t.Errorf("the first question after the screen's wait gave a stale count (%d tries)", tries+1)
			}
		})
	}
}

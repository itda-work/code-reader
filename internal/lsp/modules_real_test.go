package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// modKeys writes the edges of an answer as to@line,line (out) or
// from@line,line (in); a module outside is outside:name.
func modKeys(a ModAnswer, side Side) []string {
	var out []string
	for _, e := range a.Edges {
		k := e.To.Path
		if side == SideIn {
			k = e.From
		}
		if e.To.Outside != "" {
			k = "outside:" + e.To.Name
		}
		var ls []string
		for _, s := range e.Sites {
			ls = append(ls, itoa(s.Start.Line))
		}
		out = append(out, k+"@"+strings.Join(ls, ","))
	}
	sort.Strings(out)
	return out
}

func modFixture(t *testing.T, l Lang) *fixture {
	t.Helper()
	needServer(t, l)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	files, first := modShapesRust(), "src/lib.rs"
	if l == Python {
		files, first = modShapesPython(), "pkg/m1.py"
	}
	f := newFixture(t, files, true)
	f.m.Viewed(first)
	f.settle(t, l, 3*time.Minute)
	return f
}

// waitBuilt asks the left side until the index has seen every file.
func waitBuilt(t *testing.T, f *fixture, l Lang, rel string) ModAnswer {
	t.Helper()
	ctx := context.Background()
	var a ModAnswer
	end := time.Now().Add(2 * time.Minute)
	for time.Now().Before(end) {
		a = f.m.Modules(ctx, l, rel, SideIn)
		if a.State != AnswerCollecting {
			return a
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("index not built: %+v", a)
	return a
}

type modCase struct {
	file string
	side Side
	want []string
}

func runModCases(t *testing.T, f *fixture, l Lang, cases []modCase) {
	t.Helper()
	ctx := context.Background()
	for _, c := range cases {
		a := f.m.Modules(ctx, l, c.file, c.side)
		got := modKeys(a, c.side)
		if a.State != AnswerFinal || !slices.Equal(got, c.want) {
			t.Errorf("%s %s: state %s\n got  %q\n want %q", c.file, c.side, a.State, got, c.want)
		} else {
			t.Logf("%s %s: %q (asked %d)", c.file, c.side, got, a.Asked)
		}
	}
}

// Test 2 (Rust): the shapes, from rust-analyzer.
func TestModulesRealRust(t *testing.T) {
	f := modFixture(t, Rust)
	waitBuilt(t, f, Rust, "src/d.rs")
	runModCases(t, f, Rust, []modCase{
		// one line, many lines (use crate::{c::{..}, d::..}), inside a
		// function, a path without use (crate::a::inner::fi), std (its
		// module, collections, outside)
		{"src/b.rs", SideOut, []string{"outside:collections@6", "src/a/inner.rs@11", "src/a/mod.rs@1", "src/c.rs@3", "src/d.rs@4", "src/e.rs@9"}},
		// use super::x, use super::sib::y, use self::deep (this file), crate::top()
		{"src/a/inner.rs", SideOut, []string{"src/a/mod.rs@1", "src/a/sib.rs@2", "src/lib.rs@12"}},
		// use crate::a::sib; then sib::fs() and crate::a::sib::fs(): the use is the place
		{"src/f.rs", SideOut, []string{"src/a/sib.rs@1"}},
		// mod a; declares, it does not import
		{"src/lib.rs", SideOut, nil},
		{"src/a/mod.rs", SideOut, nil},
		// turned around
		{"src/a/mod.rs", SideIn, []string{"src/a/inner.rs@1", "src/b.rs@1"}},
		{"src/e.rs", SideIn, []string{"src/b.rs@9", "src/d.rs@2"}},
	})
}

// Control of the use-only places: without it, the names a use brought in and
// the full path in code are places too.
func TestModulesRealUseOnlyControl(t *testing.T) {
	f := modFixture(t, Rust)
	modUseOnly = false
	defer func() { modUseOnly = true }()
	runModCases(t, f, Rust, []modCase{{"src/f.rs", SideOut, []string{"src/a/sib.rs@1,4"}}})
}

// Control of the package rule (review 1): without it, from pkg.sub import
// deep and from pkg import m2, m3 also lead to the package's __init__.py.
func TestModulesRealPackageControl(t *testing.T) {
	f := modFixture(t, Python)
	modPyPackageRule = false
	waitBuilt(t, f, Python, "pkg/m2.py")
	defer func() { modPyPackageRule = true }()
	runModCases(t, f, Python, []modCase{
		{"pkg/m11.py", SideOut, []string{"pkg/__init__.py@3", "pkg/m2.py@3", "pkg/m3.py@3", "pkg/sub/__init__.py@1,2", "pkg/sub/deep.py@1,2"}},
		{"pkg/m1.py", SideOut, []string{"outside:os@1", "pkg/__init__.py@9", "pkg/m2.py@2", "pkg/m3.py@3", "pkg/m4.py@7", "pkg/m6.py@13", "pkg/sub/__init__.py@8", "pkg/sub/deep.py@8"}},
	})
}

// Test 2 (Python): the shapes, from ty.
func TestModulesRealPython(t *testing.T) {
	f := modFixture(t, Python)
	waitBuilt(t, f, Python, "pkg/m2.py")
	runModCases(t, f, Python, []modCase{
		// import os (outside), import pkg.m2, from pkg.m3 import (...) over
		// lines, from . import m4, from .sub import deep (the package and the
		// module), from pkg import passed (the package), import inside a function
		{"pkg/m1.py", SideOut, []string{"outside:os@1", "pkg/__init__.py@9", "pkg/m2.py@2", "pkg/m3.py@3", "pkg/m4.py@7", "pkg/m6.py@13", "pkg/sub/deep.py@8"}},
		// from a package: modules only (the modules, not __init__), a module
		// and a function (both), modules of the top package (the modules)
		{"pkg/m11.py", SideOut, []string{"pkg/m2.py@3", "pkg/m3.py@3", "pkg/sub/__init__.py@2", "pkg/sub/deep.py@1,2"}},
		// from ..m2 import f2
		{"pkg/sub/deep.py", SideOut, []string{"pkg/m2.py@1"}},
		{"pkg/m2.py", SideIn, []string{"pkg/m1.py@2", "pkg/m11.py@3", "pkg/sub/deep.py@1"}},
	})
}

// lineMethod is 4 a's measuring method (test 9): the module named on each
// import line read at the head of a line, then its definition.
func lineMethod(t *testing.T, f *fixture, l Lang, rel string) []string {
	t.Helper()
	text := readFixture(t, f, rel)
	got := map[string]bool{}
	for _, p := range importSpots(l, text) {
		for _, it := range f.m.Definition(context.Background(), rel, p).Items {
			if it.Path != "" && it.Path != rel {
				got[it.Path] = true
			} else if it.Outside != "" {
				got["outside"] = true
			}
		}
	}
	var out []string
	for k := range got {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func readFixture(t *testing.T, f *fixture, rel string) string {
	t.Helper()
	r, err := f.repo.Read(rel)
	if err != nil {
		t.Fatal(err)
	}
	return r.Content
}

func targets(a ModAnswer) []string {
	var out []string
	for _, e := range a.Edges {
		if e.To.Outside != "" {
			out = append(out, "outside")
		} else {
			out = append(out, e.To.Path)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

func missingFrom(want, got []string) []string {
	var out []string
	for _, w := range want {
		if !slices.Contains(got, w) {
			out = append(out, w)
		}
	}
	return out
}

// Test 2, positive control: 4 a's line method misses what the semantic
// tokens find (many-line use groups, paths without use, super and crate).
func TestModulesLineMethodMisses(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		lang Lang
		file string
		miss []string // what the line method must miss
		left []string // what the line method finds and the picture leaves out on purpose
	}{
		{Rust, "src/b.rs", []string{"src/a/inner.rs", "src/c.rs", "src/d.rs"}, nil},
		{Rust, "src/a/inner.rs", []string{"src/a/mod.rs", "src/lib.rs"}, nil},
		// from .sub import deep: the line method reads the package, the picture
		// keeps the module only (review 1)
		{Python, "pkg/m1.py", []string{"pkg/m4.py", "pkg/sub/deep.py"}, []string{"pkg/sub/__init__.py"}},
	} {
		t.Run(string(c.lang)+"/"+c.file, func(t *testing.T) {
			f := modFixture(t, c.lang)
			old := lineMethod(t, f, c.lang, c.file)
			now := targets(f.m.Modules(ctx, c.lang, c.file, SideOut))
			missed := missingFrom(now, old)
			t.Logf("line method: %v; semantic tokens: %v; missed by the line method: %v", old, now, missed)
			for _, m := range c.miss {
				if !slices.Contains(missed, m) {
					t.Errorf("control: the line method found %s", m)
				}
			}
			if extra := missingFrom(old, now); !slices.Equal(extra, c.left) {
				t.Errorf("the line method found what the tokens did not: %v", extra)
			}
		})
	}
}

// Test 3: what is left out or mixed in, as it really comes out. These are
// the grounds of the limits written on the picture.
func TestModulesRealLimits(t *testing.T) {
	t.Run("rust", func(t *testing.T) {
		f := modFixture(t, Rust)
		waitBuilt(t, f, Rust, "src/d.rs")
		runModCases(t, f, Rust, []modCase{
			// a re-export used: c names relay (the file passed through), not d
			{"src/c.rs", SideOut, []string{"src/relay.rs@2"}},
			{"src/relay.rs", SideOut, []string{"src/d.rs@1"}},
			// an import under a cfg that is off is in
			{"src/d.rs", SideOut, []string{"src/e.rs@2"}},
			// the module a macro made: its body's crate::e::fe() is not seen
			// (lib.rs imports nothing); a path to the made module leads to the
			// file that calls the macro
			{"src/lib.rs", SideOut, nil},
			{"src/e.rs", SideOut, []string{"src/lib.rs@6"}},
		})
	})
	t.Run("python", func(t *testing.T) {
		f := modFixture(t, Python)
		waitBuilt(t, f, Python, "pkg/m2.py")
		runModCases(t, f, Python, []modCase{
			// import inside try is in; importlib.import_module("pkg.m10") is
			// not (only importlib, outside)
			{"pkg/m8.py", SideOut, []string{"outside:importlib@5", "pkg/m9.py@2"}},
			// from . import helper (a function of the package): no module
			// name is written, nothing is drawn
			{"pkg/sub/other.py", SideOut, []string{"pkg/sub/deep.py@2"}},
			// a re-export: m1 names the package, not m5
			{"pkg/m5.py", SideIn, []string{"pkg/__init__.py@1"}},
			{"pkg/m10.py", SideIn, nil},
		})
	})
}

// Test 5: the picture follows the disk. An import line added makes a node, its
// removal takes it away, a deleted file is said gone, and the server is asked
// again only about the changed file.
func TestModulesRealDisk(t *testing.T) {
	for _, l := range []Lang{Rust, Python} {
		t.Run(string(l), func(t *testing.T) {
			f := modFixture(t, l)
			ctx := context.Background()
			src, target, line, gone := "src/a/sib.rs", "src/c.rs", "use crate::c;\n", "src/e.rs"
			if l == Python {
				src, target, line, gone = "pkg/m4.py", "pkg/m3.py", "import pkg.m3\n", "pkg/m6.py"
			}
			before := waitBuilt(t, f, l, target)
			if slices.Contains(fromFiles(before), src) {
				t.Fatalf("%s already imports %s", src, target)
			}
			asked := func() int64 { return f.m.ModStats().Index[l].Asked }
			base := asked()
			body := readFixture(t, f, src)
			writeFiles(t, f.root, map[string]string{src: line + body})
			f.m.CheckDisk(context.Background())
			start := time.Now()
			var a ModAnswer
			waitFor(t, time.Minute, "new importer", func() bool {
				a = f.m.Modules(ctx, l, target, SideIn)
				return a.State == AnswerFinal && slices.Contains(fromFiles(a), src)
			})
			took := time.Since(start)
			delta := asked() - base
			// what one file costs: ask it directly
			_, one, err := f.m.fileImports(ctx, l, src)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("added: %q in %v; the index asked %d requests, one file is %d", modKeys(a, SideIn), took.Round(time.Millisecond), delta, one)
			if delta != int64(one) {
				t.Errorf("after one change the index asked %d requests, one file is %d (status %+v)", delta, one, f.m.ModStats().Index[l])
			}
			if st := f.m.ModStats().Index[l]; !st.Built || st.Seen != st.Files {
				t.Errorf("index after the change: %+v", st)
			}
			// the line taken away
			writeFiles(t, f.root, map[string]string{src: body})
			f.m.CheckDisk(context.Background())
			waitFor(t, time.Minute, "importer gone", func() bool {
				a = f.m.Modules(ctx, l, target, SideIn)
				return a.State == AnswerFinal && !slices.Contains(fromFiles(a), src)
			})
			// a deleted file: gone, and out of the others' pictures
			if err := os.Remove(filepath.Join(f.root, gone)); err != nil {
				t.Fatal(err)
			}
			f.m.CheckDisk(context.Background())
			if g := f.m.Modules(ctx, l, gone, SideIn); !g.Gone {
				t.Errorf("deleted %s: %+v", gone, g)
			}
			waitFor(t, time.Minute, "deleted file out of the index", func() bool {
				st := f.m.ModStats().Index[l]
				return st.Built && st.Files == st.Seen && st.Files == before.Total-1
			})
			// the files that imported it: no edge to it, and nothing outside
			// in its place (the server may still name the deleted file)
			importer := map[Lang]string{Rust: "src/b.rs", Python: "pkg/m1.py"}[l]
			outs := func() []string {
				var o []string
				for _, e := range f.m.Modules(ctx, l, importer, SideOut).Edges {
					o = append(o, e.To.Path+e.To.Outside)
				}
				return o
			}
			got := outs()
			for _, o := range got {
				if strings.HasSuffix(o, gone) {
					t.Errorf("%s still leads to the deleted %s: %q", importer, gone, got)
				}
			}
			// control: without leaving out answers at missing files, the
			// deleted file comes back as a place outside the folder
			modDropMissing = false
			f.m.dropMods(l)
			waitBuilt(t, f, l, importer)
			ctrl := outs()
			modDropMissing = true
			if !slices.ContainsFunc(ctrl, func(o string) bool { return strings.HasSuffix(o, gone) }) {
				t.Errorf("control: without the rule the deleted %s should come back outside, got %q", gone, ctrl)
			}
			t.Logf("after deleting %s, %s leads to %q; control %q", gone, importer, got, ctrl)
		})
	}
}

// fromFiles lists the files at the start of an answer's edges.
func fromFiles(a ModAnswer) []string {
	var out []string
	for _, e := range a.Edges {
		out = append(out, e.From)
	}
	return out
}

// Review 2: what the real servers answer for a module file in the folder that
// is a link to a file outside it. The answer must stay an outside node (where
// it is), not vanish.
func TestModulesRealLinkOut(t *testing.T) {
	for _, l := range []Lang{Rust, Python} {
		t.Run(string(l), func(t *testing.T) {
			needServer(t, l)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			away := t.TempDir()
			files, first, link, user := modShapesRust(), "src/lib.rs", "src/lnk.rs", "src/b.rs"
			body, use := "pub fn fl() -> u32 {\n    7\n}\n", "use crate::lnk::fl;\n"
			if l == Python {
				files, first, link, user = modShapesPython(), "pkg/m1.py", "pkg/lnk.py", "pkg/m2.py"
				body, use = "def fl() -> int:\n    return 7\n", "from pkg import lnk\n"
			}
			target := filepath.Join(away, filepath.Base(link))
			if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if l == Rust {
				files["src/lib.rs"] += "pub mod lnk;\n"
			}
			files[user] = use + files[user]
			f := newFixture(t, files, true)
			if err := os.Symlink(target, filepath.Join(f.root, link)); err != nil {
				t.Fatal(err)
			}
			f.m.Viewed(first)
			f.settle(t, l, 3*time.Minute)
			waitBuilt(t, f, l, first)
			a := f.m.Modules(context.Background(), l, user, SideOut)
			var outs []string
			for _, e := range a.Edges {
				if e.To.Outside != "" && e.Sites[0].Start.Line == 1 {
					outs = append(outs, e.To.Outside)
				}
			}
			t.Logf("%s: line 1 (%q) leads outside to %q; all: %q", l, strings.TrimSpace(use), outs, modKeys(a, SideOut))
			if len(outs) == 0 {
				t.Errorf("the import of the link vanished: %q", modKeys(a, SideOut))
			}
		})
	}
}

package lsp

// Test 9: measuring module dependencies (not drawn; the numbers decide the
// next slice). For each file, "the files it imports" are found by asking the
// server for the definition of the module named on each import line (Rust
// `use crate::a::b`, Python `import a.b` / `from a.b import c`); "the files
// that import it" are that relation turned around, which needs every file's
// imports first. rust-analyzer's parentModule and childModules give where a
// file is declared (`mod x;`) and what it declares: containment, not use.

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// modRust makes n modules; module i uses the functions of three others. The
// odd cases at the end are what the reports says is missed.
func modRust(n int) map[string]string {
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"mods\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"mods\"\nversion = \"0.1.0\"\n",
	}
	var lib strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&lib, "pub mod m%d;\n", i)
		var b strings.Builder
		for _, j := range []int{(i + 1) % n, (i*7 + 3) % n, (i*13 + 5) % n} {
			if j != i {
				fmt.Fprintf(&b, "use crate::m%d::f%d;\n", j, j)
			}
		}
		fmt.Fprintf(&b, "\npub fn f%d() -> u32 {\n    %d\n}\n", i, i)
		files[fmt.Sprintf("src/m%d.rs", i)] = b.String()
	}
	// a re-export: m0 passes on f5; m1 uses it through m0
	files["src/m0.rs"] = "pub use crate::m5::f5 as passed;\n" + files["src/m0.rs"]
	files["src/m1.rs"] = "use crate::m0::passed;\n" + files["src/m1.rs"]
	// a conditional import (feature off)
	files["src/m2.rs"] = "#[cfg(feature = \"never\")]\nuse crate::m9::f9;\n" + files["src/m2.rs"]
	// a module a macro makes
	lib.WriteString("macro_rules! make_mod { ($n:ident) => { pub mod $n { pub fn g() -> u32 { crate::m4::f4() } } }; }\nmake_mod!(made);\n")
	files["src/lib.rs"] = lib.String()
	return files
}

func modPython(n int) map[string]string {
	files := map[string]string{"pyproject.toml": "[project]\nname = \"mods\"\nversion = \"0.1.0\"\n"}
	for i := 0; i < n; i++ {
		var b strings.Builder
		for _, j := range []int{(i + 1) % n, (i*7 + 3) % n, (i*13 + 5) % n} {
			if j != i {
				fmt.Fprintf(&b, "from pkg.m%d import f%d\n", j, j)
			}
		}
		fmt.Fprintf(&b, "\n\ndef f%d() -> int:\n    return %d\n", i, i)
		files[fmt.Sprintf("pkg/m%d.py", i)] = b.String()
	}
	// a re-export through the package, a conditional import, a dynamic one
	files["pkg/__init__.py"] = "from pkg.m5 import f5 as passed\n"
	files["pkg/m1.py"] = "from pkg import passed\n" + files["pkg/m1.py"]
	files["pkg/m2.py"] = "try:\n    import pkg.m9\nexcept ImportError:\n    pass\n" + files["pkg/m2.py"]
	files["pkg/m3.py"] = "import importlib\nmod = importlib.import_module(\"pkg.m11\")\n" + files["pkg/m3.py"]
	return files
}

// importSpots finds the module names on import lines: the position of the
// last module segment (Rust: the segment before the item; Python: the last
// dotted part of the module).
func importSpots(l Lang, text string) []Position {
	var out []Position
	for i, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		col := func(sub string) int {
			k := strings.Index(line, sub)
			return len(utf16.Encode([]rune(line[:k])))
		}
		switch l {
		case Rust:
			s = strings.TrimPrefix(s, "pub ")
			if !strings.HasPrefix(s, "use ") {
				continue
			}
			path := strings.TrimSuffix(strings.Fields(s[4:])[0], ";")
			segs := strings.Split(path, "::")
			if len(segs) < 2 {
				continue
			}
			mod := segs[len(segs)-2]
			if mod == "crate" || mod == "self" || mod == "super" {
				continue
			}
			out = append(out, Position{Line: i + 1, Col: col("::"+mod+"::") + 2})
		case Python:
			var mod string
			switch {
			case strings.HasPrefix(s, "from ") && strings.Contains(s, " import "):
				mod = strings.Fields(s)[1]
			case strings.HasPrefix(s, "import "):
				mod = strings.Fields(s)[1]
			default:
				continue
			}
			last := mod
			if k := strings.LastIndex(mod, "."); k >= 0 {
				last = mod[k+1:]
			}
			out = append(out, Position{Line: i + 1, Col: col(mod) + len(mod) - len(last)})
		}
	}
	return out
}

func TestModuleDepsMeasure(t *testing.T) {
	const n = 200
	for _, c := range []struct {
		lang  Lang
		files map[string]string
		dir   string
		ext   string
	}{
		{Rust, modRust(n), "src", ".rs"},
		{Python, modPython(n), "pkg", ".py"},
	} {
		t.Run(string(c.lang), func(t *testing.T) {
			needServer(t, c.lang)
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			f := newFixture(t, c.files, true)
			first := c.dir + "/m0" + c.ext
			f.m.Viewed(first)
			f.settle(t, c.lang, 3*time.Minute)
			ctx := context.Background()
			var rels []string
			for k := range c.files {
				if strings.HasSuffix(k, c.ext) {
					rels = append(rels, k)
				}
			}
			sort.Strings(rels)
			imports := map[string]map[string]bool{}
			var perFile []time.Duration
			requests := 0
			whole := time.Now()
			for _, rel := range rels {
				t0 := time.Now()
				out := map[string]bool{}
				for _, p := range importSpots(c.lang, c.files[rel]) {
					requests++
					a := f.m.Definition(ctx, rel, p)
					for _, it := range a.Items {
						if it.Path != "" && it.Path != rel {
							out[it.Path] = true
						}
					}
				}
				imports[rel] = out
				perFile = append(perFile, time.Since(t0))
			}
			wholeTook := time.Since(whole)
			sort.Slice(perFile, func(i, j int) bool { return perFile[i] < perFile[j] })
			importedBy := map[string][]string{}
			for from, tos := range imports {
				for to := range tos {
					importedBy[to] = append(importedBy[to], from)
				}
			}
			sum := 0
			for _, tos := range imports {
				sum += len(tos)
			}
			t.Logf("%s: %d files, %d import lines asked, %d edges found", c.lang, len(rels), requests, sum)
			t.Logf("%s: one file's imports: median %v, max %v; every file (and so any file's importers): %v",
				c.lang, perFile[len(perFile)/2].Round(time.Microsecond), perFile[len(perFile)-1].Round(time.Microsecond), wholeTook.Round(time.Millisecond))
			show := func(rel string) {
				var out []string
				for k := range imports[rel] {
					out = append(out, k)
				}
				sort.Strings(out)
				t.Logf("%s: %s imports %v; imported by %d files", c.lang, rel, out, len(importedBy[rel]))
			}
			for _, k := range []string{"m0", "m1", "m2", "m3", "m4", "m5"} {
				show(c.dir + "/" + k + c.ext)
			}
			if c.lang == Rust {
				s, _ := f.m.Ensure(Rust)
				for _, m := range []string{"experimental/parentModule", "experimental/childModules"} {
					for _, rel := range []string{"src/m3.rs", "src/lib.rs"} {
						var raw json.RawMessage
						t0 := time.Now()
						err := s.call(ctx, m, map[string]any{
							"textDocument": map[string]any{"uri": fileURI(filepath.Join(f.root, rel))},
							"position":     map[string]any{"line": 0, "character": 0}}, &raw)
						locs := f.m.locations(decodeLocations(raw))
						var names []string
						for _, l := range locs {
							names = append(names, l.Path+":"+itoa(l.Start.Line))
						}
						if len(names) > 6 {
							names = append(names[:6], fmt.Sprintf("… (%d)", len(locs)))
						}
						t.Logf("rust: %s %s -> %v in %v (err %v)", m, rel, names, time.Since(t0).Round(time.Microsecond), err)
					}
				}
			}
		})
	}
}

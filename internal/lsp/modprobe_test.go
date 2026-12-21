package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// TestModProbe prints how rust-analyzer and ty mark module names in import
// lines (semantic token types and modifiers) and what definition gives for
// each, the facts the module picture's rules rest on. It runs only with
// MODPROBE=1: run it when a language server is updated.
func TestModProbe(t *testing.T) {
	if os.Getenv("MODPROBE") == "" {
		t.Skip()
	}
	rust := map[string]string{
		"Cargo.toml":     "[package]\nname = \"mods\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[features]\nnever = []\n",
		"Cargo.lock":     "version = 4\n\n[[package]]\nname = \"mods\"\nversion = \"0.1.0\"\n",
		"src/lib.rs":     "pub fn top() -> u32 { 0 }\npub mod a;\npub mod b;\npub mod c;\npub mod d;\nmacro_rules! make_mod { ($n:ident) => { pub mod $n { pub fn g() -> u32 { crate::a::fa() } } }; }\nmake_mod!(made);\n",
		"src/a.rs":       "pub fn fa() -> u32 { 1 }\npub mod inner;\n",
		"src/a/inner.rs": "use super::fa as faa;\nuse crate::{c, d::fd};\nuse self::fj as fjj;\npub fn fi() -> u32 { super::fa() + crate::top() + faa() + c::fc() + fd() }\npub fn fj() -> u32 { self::fi() }\n",
		"src/b/mod.rs":   "use crate::{a::fa, c::{fc, fc2}};\nuse std::collections::HashMap;\npub use crate::d::fd as passed;\n#[cfg(feature = \"never\")]\nuse crate::c::fc3;\n\npub fn fb() -> u32 {\n    use crate::d::fd;\n    let _m: HashMap<u32, u32> = HashMap::new();\n    fa() + fc() + fc2() + fd() + crate::a::inner::fi()\n}\n",
		"src/c.rs":       "pub fn fc() -> u32 { 3 }\npub fn fc2() -> u32 { 3 }\npub fn fc3() -> u32 { 3 }\n",
		"src/d.rs":       "pub fn fd() -> u32 { crate::b::passed() }\n",
	}
	py := map[string]string{
		"pyproject.toml":      "[project]\nname = \"mods\"\nversion = \"0.1.0\"\n",
		"pkg/__init__.py":     "from pkg.m5 import f5 as passed\n",
		"pkg/m1.py":           "import os\nimport pkg.m2\nfrom pkg import passed\nfrom pkg.m3 import (\n    f3,\n    g3,\n)\nfrom . import m4\nfrom .sub import deep\nfrom .. import nope\n\n\ndef f1() -> int:\n    import pkg.m5\n    from pkg.m6 import f6\n    try:\n        import pkg.m7\n    except ImportError:\n        pass\n    import importlib\n    importlib.import_module(\"pkg.m8\")\n    return pkg.m2.f2() + f3() + g3() + m4.f4() + deep.fd() + f6() + os.sep.count('/') + pkg.m5.f5()\n",
		"pkg/m2.py":           "def f2() -> int:\n    return 2\n",
		"pkg/m3.py":           "def f3() -> int:\n    return 3\n\n\ndef g3() -> int:\n    return 3\n",
		"pkg/m4.py":           "def f4() -> int:\n    return 4\n",
		"pkg/m5.py":           "def f5() -> int:\n    return 5\n",
		"pkg/m6.py":           "def f6() -> int:\n    return 6\n",
		"pkg/m7.py":           "",
		"pkg/m8.py":           "",
		"pkg/sub/__init__.py": "",
		"pkg/sub/deep.py":     "from ..m2 import f2\n\n\ndef fd() -> int:\n    return f2()\n",
	}
	for _, c := range []struct {
		lang  Lang
		files map[string]string
		rels  []string
	}{{Rust, rust, []string{"src/b/mod.rs", "src/a/inner.rs", "src/lib.rs", "src/d.rs"}}, {Python, py, []string{"pkg/m1.py", "pkg/sub/deep.py", "pkg/__init__.py"}}} {
		t.Run(string(c.lang), func(t *testing.T) {
			t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
			f := newFixture(t, c.files, true)
			f.m.Viewed(c.rels[0])
			f.settle(t, c.lang, 3*time.Minute)
			ctx := context.Background()
			s, _ := f.m.Ensure(c.lang)
			var prov struct {
				Legend struct {
					TokenTypes     []string `json:"tokenTypes"`
					TokenModifiers []string `json:"tokenModifiers"`
				} `json:"legend"`
			}
			s.mu.Lock()
			json.Unmarshal(s.caps["semanticTokensProvider"], &prov)
			s.mu.Unlock()
			t.Logf("legend types %v", prov.Legend.TokenTypes)
			t.Logf("legend mods %v", prov.Legend.TokenModifiers)
			for _, rel := range c.rels {
				f.m.prepare(ctx, rel)
				var res struct {
					Data []uint32 `json:"data"`
				}
				t0 := time.Now()
				err := s.call(ctx, "textDocument/semanticTokens/full", map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(f.root, rel))}}, &res)
				t.Logf("== %s (%v, err %v, %d tokens)", rel, time.Since(t0), err, len(res.Data)/5)
				lines := strings.Split(c.files[rel], "\n")
				line, col := 0, 0
				for i := 0; i+4 < len(res.Data); i += 5 {
					dl, dc, n, ty, mods := int(res.Data[i]), int(res.Data[i+1]), int(res.Data[i+2]), int(res.Data[i+3]), res.Data[i+4]
					if dl > 0 {
						line += dl
						col = dc
					} else {
						col += dc
					}
					tn := prov.Legend.TokenTypes[ty]
					var ms []string
					for b, m := range prov.Legend.TokenModifiers {
						if mods&(1<<b) != 0 {
							ms = append(ms, m)
						}
					}
					u := utf16.Encode([]rune(lines[line]))
					text := ""
					if col+n <= len(u) {
						text = string(utf16.Decode(u[col : col+n]))
					}
					extra := ""
					if tn == "namespace" || tn == "module" || tn == "keyword" && (text == "self" || text == "super" || text == "crate") || tn == "selfKeyword" {
						a := f.m.Definition(ctx, rel, Position{Line: line + 1, Col: col})
						extra = fmt.Sprintf(" -> %v", locKeys(a))
					}
					if tn == "namespace" || tn == "module" || tn == "keyword" && (text == "self" || text == "super" || text == "crate") || tn == "selfKeyword" || strings.Contains(tn, "import") {
						t.Logf("%d:%d %q %s %v%s", line+1, col, text, tn, ms, extra)
					}
				}
			}
		})
	}
}

package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/settings"
)

// realServer is one server that the tests below ask, with everything it could
// write (home, caches) in a folder of the test.
type realServer struct {
	what string
	lang Lang
	open func(t *testing.T, files map[string]string) *fixture // a trusted folder
}

func openRust(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	needServer(t, Rust)
	user, _ := os.UserHomeDir()
	finder := ownHome(t)
	home, _ := os.UserHomeDir()
	t.Setenv("CARGO_HOME", filepath.Join(home, ".cargo"))
	t.Setenv("RUSTUP_HOME", filepath.Join(user, ".rustup")) // only read
	return newFixtureWith(t, files, true, func(o *Options) { o.Finder = finder })
}

func openTy(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	if _, ok := DefaultFinder("").Look("ty"); !ok {
		t.Skip("no ty on this machine")
	}
	finder := ownHome(t)
	return newFixtureWith(t, files, true, func(o *Options) { o.Finder = finder })
}

func openSvelte(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	svelte, ts := testProgram(t, svelteProgram), testProgram(t, "CODE_READER_TEST_TSC")
	finder := ownHome(t)
	return newFixtureWith(t, files, true, func(o *Options) {
		o.Finder = finder
		o.Servers = map[string]settings.LanguageServer{"svelte": {Command: svelte}, "typescript": {Command: ts}}
	})
}

var (
	rustAnalyzer = realServer{"rust-analyzer", Rust, openRust}
	tyServer     = realServer{"ty", Python, openTy}
	goplsServer  = realServer{"gopls", Go, openGo}
	tscServer    = realServer{"tsc", TypeScript, func(t *testing.T, files map[string]string) *fixture {
		return openWith(t, TypeScript, "CODE_READER_TEST_TSC", files)
	}}
	vtslsServer = realServer{"vtsls", TypeScript, func(t *testing.T, files map[string]string) *fixture {
		return openWith(t, TypeScript, "CODE_READER_TEST_VTSLS", files)
	}}
	svelteServer = realServer{"svelteserver", Svelte, openSvelte}
)

const cargoToml = "[package]\nname = \"demo\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
const cargoLock = "version = 4\n\n[[package]]\nname = \"demo\"\nversion = \"0.1.0\"\n"

// The definition of a library's name leads to its source, which can be read and
// asked about in turn.
func TestLibrariesOpen(t *testing.T) {
	for _, c := range []struct {
		realServer
		name  string
		setup func(t *testing.T, f *fixture) // before the server starts
		files map[string]string
		at    string // "file name": the first place of the name
		label string // of the library; a part of it
		rel   string
		line  string // the line of the definition; a part of it
		uses  bool   // the uses asked there are more than none
	}{
		{realServer: rustAnalyzer, name: "std", files: map[string]string{"Cargo.toml": cargoToml, "Cargo.lock": cargoLock,
			"src/lib.rs": "pub fn f() -> u32 { let v: Vec<u32> = Vec::with_capacity(3); v.len() as u32 }\n"},
			at: "src/lib.rs with_capacity", label: "Rust 표준 라이브러리", rel: "alloc/src/vec/mod.rs", line: "pub const fn with_capacity("},
		{realServer: rustAnalyzer, name: "a crate", setup: teapotCrate, files: map[string]string{
			"Cargo.toml": cargoToml + "\n[dependencies]\nteapot = \"1.2.3\"\n",
			"Cargo.lock": cargoLock + "dependencies = [\n \"teapot\",\n]\n\n[[package]]\nname = \"teapot\"\nversion = \"1.2.3\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + strings.Repeat("0", 64) + "\"\n",
			"src/lib.rs": "pub fn f() -> u32 { teapot::pour(3) }\n"},
			at: "src/lib.rs pour", label: "teapot 1.2.3", rel: "src/lib.rs", line: "pub fn pour(cups: u32) -> u32 {", uses: true},
		{realServer: goplsServer, name: "std", files: map[string]string{"go.mod": "module example.test/a\n\ngo 1.26\n",
			"a.go": "package a\n\nimport \"strings\"\n\nfunc F() string { return strings.ToUpper(\"a\") }\n"},
			at: "a.go ToUpper", label: "Go 표준 라이브러리", rel: "strings/strings.go", line: "func ToUpper(s string) string {", uses: true},
		{realServer: goplsServer, name: "a module", setup: fooModule, files: with(goSmall(), "go.mod", needFoo, "go.sum", sumFoo, "b.go", usesFoo),
			at: "b.go Bar", label: "example.invalid/foo v1.0.0", rel: "foo.go", line: "func Bar(n int) int { return n }", uses: true},
		{realServer: tyServer, name: "std", files: map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n",
			"a.py": "import json\n\nx = json.dumps(1)\n"},
			at: "a.py dumps", label: "Python 타입 선언 (typeshed)", rel: "stdlib/json/__init__.pyi", line: "def dumps(", uses: true},
		{realServer: tscServer, name: "std", files: tsFixture(), at: "src/shape.ts reduce", label: "TypeScript 기본 타입", rel: "lib.es5.d.ts", line: "reduce<U>(", uses: true},
		{realServer: vtslsServer, name: "std", files: tsFixture(), at: "src/shape.ts reduce", label: "TypeScript 기본 타입", rel: "lib.es5.d.ts", line: "reduce<U>(", uses: true},
		// a .d.ts that svelteserver gave is asked of the TypeScript server
		{realServer: svelteServer, name: "a rune", files: svelteFixture(), at: "src/Child.svelte $props", label: "svelte", rel: "types/index.d.ts", line: "declare function $props(): any;"},
		{realServer: svelteServer, name: "an element", files: svelteFixture(), at: "src/App.svelte onclick", label: "svelte", rel: "elements.d.ts", line: "onclick?:"},
	} {
		t.Run(c.what+" "+c.name, func(t *testing.T) {
			f := c.open(t, c.files)
			if c.setup != nil {
				c.setup(t, f)
			}
			ctx := context.Background()
			file, name, _ := strings.Cut(c.at, " ")
			f.m.Viewed(file)
			f.settle(t, c.lang, 3*time.Minute)
			a := f.m.Definition(ctx, file, f.posOf(t, file, name, 0))
			if len(a.Items) == 0 || a.Items[0].Source == nil {
				t.Fatalf("not opened: %+v", a)
			}
			it := a.Items[0]
			src := *it.Source
			if src.Label != c.label || src.Rel != c.rel || !strings.Contains(it.Preview, c.line) || !strings.HasSuffix(it.Outside, "/"+c.rel) {
				t.Errorf("%+v %+v", it, src)
			}
			got, err := f.m.ReadOutside(src.Path)
			if err != nil || got.Kind != "text" || got.Outside == nil || *got.Outside != src {
				t.Fatalf("not read: %+v %v", got.Outside, err)
			}
			lines := strings.Split(got.Content, "\n")
			at := it.Start
			if l := lines[at.Line-1]; !strings.Contains(l, c.line) || !strings.HasPrefix(l[at.Col:], name) {
				t.Errorf("the place %+v is in %q", at, l)
			}

			// in turn, in the library's file
			lang := Lang(src.Lang)
			waitFor(t, time.Minute, "an answer in the library", func() bool { return f.m.Hover(ctx, src.Path, at).State != AnswerCounting })
			h := f.m.Hover(ctx, src.Path, at)
			if h.State != AnswerFinal || !strings.Contains(h.Text, strings.TrimPrefix(name, "$")) || h.Server.Lang != lang || h.Lang != string(lang) {
				t.Errorf("hover there: %+v", h)
			}
			clean(t, f, h.Text)
			g := f.m.Highlights(ctx, src.Path, at)
			if g.State != AnswerFinal || g.Hash != got.Hash || !slices.ContainsFunc(g.Items, func(h Highlight) bool { return h.Start == at }) {
				t.Errorf("highlights there: %s %q %+v", g.State, g.Reason, g.Items)
			}
			if d := f.m.Definition(ctx, src.Path, at); d.State != AnswerFinal || len(d.Items) == 0 || d.Items[0].Source == nil || d.Items[0].Source.Rel != c.rel {
				t.Errorf("definition there: %+v", d)
			}
			o := f.m.Outline(ctx, src.Path)
			if o.State != AnswerFinal || len(o.Symbols) == 0 || o.Symbols[0].Location.Path != "" || o.Symbols[0].Location.Source == nil {
				t.Errorf("outline there: %s %q %d", o.State, o.Reason, len(o.Symbols))
			}
			t0 := time.Now()
			r := f.m.ReferencesAny(ctx, src.Path, at)
			t.Logf("uses there: %s %q %d in %v", r.State, r.Reason, len(r.Items), time.Since(t0))
			if r.State == AnswerUnavailable || r.State == AnswerCounting || c.uses && len(r.Items) == 0 {
				t.Errorf("uses there: %+v", r)
			}
			if im := f.m.Implementation(ctx, src.Path, at); im.State == AnswerCounting || im.State == AnswerUnavailable && !strings.Contains(im.Reason, "답하지 않습니다") {
				t.Errorf("implementation there: %+v", im)
			}
		})
	}
}

// clean checks that a text for the screen names no file by an address or by the
// folder's own path.
func clean(t *testing.T, f *fixture, text string) {
	t.Helper()
	home, _ := os.UserHomeDir()
	for _, s := range []string{"](file:", "]: file:", "<file:", f.root, home} {
		if strings.Contains(text, s) {
			t.Errorf("%q is in the text: %s", s, text)
		}
	}
}

// teapotCrate puts a crate where cargo would have unpacked it. The home's own
// settings say that all crates are in that folder, so cargo needs no index.
func teapotCrate(t *testing.T, _ *fixture) {
	home, _ := os.UserHomeDir()
	const dir = ".cargo/registry/src/index.crates.io-1949cf8c6b5b557f"
	writeFiles(t, home, map[string]string{
		".cargo/config.toml":                       "[source.crates-io]\nreplace-with = \"here\"\n[source.here]\ndirectory = \"" + filepath.Join(home, dir) + "\"\n",
		dir + "/teapot-1.2.3/Cargo.toml":           "[package]\nname = \"teapot\"\nversion = \"1.2.3\"\nedition = \"2021\"\n",
		dir + "/teapot-1.2.3/.cargo-checksum.json": `{"files":{},"package":"` + strings.Repeat("0", 64) + `"}`,
		dir + "/teapot-1.2.3/src/lib.rs":           "/// Pours tea.\npub fn pour(cups: u32) -> u32 {\n    if cups == 0 { 0 } else { pour(cups - 1) }\n}\n",
	})
}

// fooModule fills the module cache of the test's home, as `go mod download` does.
func fooModule(t *testing.T, f *fixture) {
	home, _ := os.UserHomeDir()
	goBin, _ := f.m.finder.Look("go")
	cmd := exec.Command(goBin, "mod", "download")
	cmd.Dir = f.root
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "GOPROXY=file://" + goModules(t), "GOSUMDB=off", "GOFLAGS=-modcacherw", "GOTOOLCHAIN=local"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

// The folder's own settings and imports lead the server to a file that is no
// library. The server goes there (the control: its bare answer names the file,
// and the file can be read); the reader is told where it is, and no more.
func TestFolderLeadsOut(t *testing.T) {
	const py = "\"\"\"Made up.\"\"\"\n\ndef hidden() -> str:\n    \"\"\"Not for the reader.\"\"\"\n    return \"SECRET\"\n"
	const ts = "// SECRET\nexport function hidden(): string { return \"SECRET\"; }\n"
	const rs = "// SECRET\npub fn hidden() -> u32 { 7 }\n"
	tsUses := func(from string) string {
		return "import { hidden } from \"" + from + "\";\nexport const v = hidden();\n"
	}
	tsconfig := func(more string) string {
		return `{"compilerOptions":{` + tsOptions + `,"noEmit":true` + more + `},"include":["src"]}`
	}
	cases := []struct {
		realServer
		name  string
		files map[string]string // $OUT is the folder outside
		out   map[string]string
		at    string
		leads string // the file outside
	}{
		{realServer: tyServer, name: "extra-paths", files: map[string]string{
			"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n[tool.ty.environment]\nextra-paths = [\"$OUT\"]\n",
			"a.py":           "from secret_mod import hidden\n\nx = hidden()\n"},
			out: map[string]string{"secret_mod.py": py}, at: "a.py hidden", leads: "secret_mod.py"},
		{realServer: tyServer, name: "environment.python", files: map[string]string{
			"ty.toml": "[environment]\npython = \"$OUT/venv\"\n",
			"a.py":    "from secret_mod import hidden\n\nx = hidden()\n"},
			out: map[string]string{"venv/pyvenv.cfg": "home = /usr/bin\nversion = 3.12.0\n", "venv/lib/python3.12/site-packages/secret_mod.py": py,
				"venv/bin/python": ""},
			at: "a.py hidden", leads: "venv/lib/python3.12/site-packages/secret_mod.py"},
		{realServer: goplsServer, name: "replace", files: map[string]string{
			"go.mod": "module example.test/a\n\ngo 1.26\n\nrequire example.invalid/foo v1.0.0\n\nreplace example.invalid/foo => $OUT\n",
			"a.go":   "package a\n\nimport \"example.invalid/foo\"\n\nvar V = foo.Hidden()\n"},
			out: map[string]string{"go.mod": "module example.invalid/foo\n\ngo 1.26\n", "foo.go": "package foo\n\n// Hidden SECRET\nfunc Hidden() int { return 7 }\n"},
			at:  "a.go Hidden", leads: "foo.go"},
		{realServer: rustAnalyzer, name: "path dependency", files: map[string]string{
			"Cargo.toml": cargoToml + "\n[dependencies]\nfoo = { path = \"$OUT\" }\n",
			"Cargo.lock": cargoLock + "dependencies = [\n \"foo\",\n]\n\n[[package]]\nname = \"foo\"\nversion = \"0.1.0\"\n",
			"src/lib.rs": "pub fn f() -> u32 { foo::hidden() }\n"},
			out: map[string]string{"Cargo.toml": strings.Replace(cargoToml, "demo", "foo", 1), "src/lib.rs": rs}, at: "src/lib.rs hidden", leads: "src/lib.rs"},
	}
	for _, s := range []realServer{tscServer, vtslsServer, svelteServer} {
		file := "src/a.ts"
		wrap := func(s string) string { return s }
		if s.lang == Svelte {
			file = "src/A.svelte"
			wrap = func(s string) string {
				return "<script lang=\"ts\">\n" + strings.ReplaceAll(s, "export ", "") + "</script>\n<p>{v}</p>\n"
			}
		}
		cases = append(cases, []struct {
			realServer
			name  string
			files map[string]string
			out   map[string]string
			at    string
			leads string
		}{
			{realServer: s, name: "paths", files: map[string]string{"tsconfig.json": tsconfig(`,"paths":{"hidden":["$OUT/hidden.ts"]}`), file: wrap(tsUses("hidden"))},
				out: map[string]string{"hidden.ts": ts}, at: file + " hidden();", leads: "hidden.ts"},
			{realServer: s, name: "relative import", files: map[string]string{"tsconfig.json": tsconfig(""), file: wrap(tsUses("../../../out/hidden"))},
				out: map[string]string{"hidden.d.ts": "// SECRET\nexport declare function hidden(): string;\n"}, at: file + " hidden();", leads: "hidden.d.ts"},
		}...)
	}
	for _, c := range cases {
		t.Run(c.what+" "+c.name, func(t *testing.T) {
			// beside the folder that newFixture makes: <base>/<number>/repo
			base, err := filepath.EvalSymlinks(filepath.Dir(t.TempDir()))
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(base, "out")
			writeFiles(t, out, c.out)
			files := map[string]string{}
			for k, v := range c.files {
				files[k] = strings.ReplaceAll(v, "$OUT", out)
			}
			secret := filepath.Join(out, c.leads)
			if b, err := os.ReadFile(secret); err != nil || !strings.Contains(string(b), "SECRET") {
				t.Fatalf("control: %q %v", b, err)
			}
			f := c.open(t, files)
			ctx := context.Background()
			file, name, _ := strings.Cut(c.at, " ")
			f.m.Viewed(file)
			f.settle(t, c.lang, 3*time.Minute)
			at := f.posOf(t, file, name, 0)

			var raw json.RawMessage
			s := f.m.Servers()[c.lang]
			if err := s.call(ctx, "textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": s.uri(file)}, "position": f.m.toLSP(file, at)}, &raw); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), fileURI(secret)) {
				t.Fatalf("control: the server does not go there: %s", raw)
			}
			secrets := func(what string, a Answer) {
				t.Helper()
				n := 0
				for _, l := range a.Items {
					if l.Outside == "" {
						continue
					}
					if l.Outside == outsideName(secret) {
						n++
					}
					if l.Source != nil || l.Preview != "" || l.Path != "" {
						t.Errorf("%s says more than where it is: %+v", what, l)
					}
				}
				if n == 0 {
					t.Errorf("%s does not say where it is: %+v", what, a)
				}
				if b, _ := json.Marshal(a); strings.Contains(string(b), "SECRET") {
					t.Errorf("%s has the text: %s", what, b)
				}
			}
			secrets("definition", f.m.Definition(ctx, file, at))
			f.m.ReferencesAny(ctx, file, at)
			f.m.Implementation(ctx, file, at)
			f.m.Calls(ctx, file, at, "", SideIn)
			f.m.Calls(ctx, file, at, "", SideOut)
			f.m.Types(ctx, file, at, "", SideIn)
			// The server's own words are not the file, but they come from it (the
			// value of a constant, a comment): said in trust.Consequences.
			h := f.m.Hover(ctx, file, at)
			clean(t, f, h.Text)
			t.Logf("hover: %q", h.Text)
			if c.lang == Python && !strings.Contains(h.Text, "Not for the reader.") {
				t.Error("the hover text holds nothing of such a file any more: say so in trust.Consequences")
			}
			if got, err := f.m.ReadOutside(secret); !errors.Is(err, outside.ErrNotNamed) || got.Content != "" {
				t.Errorf("read: %q %v", got.Content, err)
			}
			if d := f.m.Definition(ctx, secret, Position{Line: 2, Col: 10}); d.State != AnswerUnavailable {
				t.Errorf("asked in it: %+v", d)
			}
		})
	}
}

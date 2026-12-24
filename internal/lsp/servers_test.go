package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

func TestLangOf(t *testing.T) {
	for p, want := range map[string]struct {
		l  Lang
		id string
	}{
		"a.go": {Go, "go"}, "a.ts": {TypeScript, "typescript"}, "a.d.ts": {TypeScript, "typescript"}, "a.mts": {TypeScript, "typescript"},
		"a.cts": {TypeScript, "typescript"}, "a.tsx": {TypeScript, "typescriptreact"}, "a.js": {TypeScript, "javascript"},
		"a.mjs": {TypeScript, "javascript"}, "a.cjs": {TypeScript, "javascript"}, "a.jsx": {TypeScript, "javascriptreact"},
		"A.svelte": {Svelte, "svelte"}, "store.svelte.ts": {TypeScript, "typescript"}, "a.rs": {Rust, "rust"}, "a.py": {Python, "python"}, "go.mod": {"", ""},
	} {
		if l := LangOf(p); l != want.l || l.languageID(p) != want.id {
			t.Errorf("%s: %q %q", p, l, l.languageID(p))
		}
	}
	for _, c := range []struct {
		l    Lang
		p    string
		want bool
	}{
		{Go, "x/a.go", true}, {Go, "go.mod", true}, {Go, "sub/go.sum", true}, {Go, "go.work", true}, {Go, "vendor/modules.txt", true}, {Go, "modules.txt", false}, {Go, "a.ts", false},
		{TypeScript, "a.jsx", true}, {TypeScript, "p/tsconfig.app.json", true}, {TypeScript, "jsconfig.json", true}, {TypeScript, "package.json", true}, {TypeScript, "data.json", false}, {TypeScript, "A.svelte", false},
		{Svelte, "A.svelte", true}, {Svelte, "a.ts", true}, {Svelte, "tsconfig.json", true}, {Svelte, "a.go", false},
	} {
		if got := c.l.relevant(c.p); got != c.want {
			t.Errorf("%s %s: %v", c.l, c.p, got)
		}
	}
}

// Where Finder's PATH, which has none of the shell's, leads to.
func TestFinderKnowsGoFolders(t *testing.T) {
	home := t.TempDir()
	f := Finder{Home: home, PathEnv: "/usr/bin:/bin"}
	dirs := f.Dirs()
	brew, mine, installer := slices.Index(dirs, "/opt/homebrew/bin"), slices.Index(dirs, filepath.Join(home, "go/bin")), slices.Index(dirs, "/usr/local/go/bin")
	if brew < 0 || mine < brew || installer < brew {
		t.Errorf("%v", dirs)
	}
	writeFiles(t, home, map[string]string{"go/bin/gopls-made-up": "#!/bin/sh\n"})
	os.Chmod(filepath.Join(home, "go/bin/gopls-made-up"), 0o755)
	if p, ok := f.Look("gopls-made-up"); !ok || p != filepath.Join(home, "go/bin/gopls-made-up") {
		t.Errorf("%q %v", p, ok)
	}
}

func program(t *testing.T, path string) string {
	t.Helper()
	writeFiles(t, filepath.Dir(path), map[string]string{filepath.Base(path): "#!/bin/sh\nsleep 60\n"})
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// tscPackage lays a TypeScript out as npm does, with the native program beside
// it for 7 and later.
func tscPackage(t *testing.T, dir, version string) (cmd, native string) {
	nm := filepath.Join(dir, "node_modules")
	program(t, filepath.Join(nm, "typescript/bin/tsc"))
	n := nativeName(t)
	writeFiles(t, nm, map[string]string{"typescript/package.json": `{"name":"typescript","version":"` + version + `"}`,
		"@typescript/" + n + "/package.json": `{"name":"@typescript/` + n + `","version":"` + version + `"}`})
	native = program(t, filepath.Join(nm, "@typescript", n, "lib/tsc"))
	os.MkdirAll(filepath.Join(nm, ".bin"), 0o755)
	cmd = filepath.Join(nm, ".bin/tsc")
	if err := os.Symlink("../typescript/bin/tsc", cmd); err != nil {
		t.Fatal(err)
	}
	return cmd, native
}

func nativeName(t *testing.T) string {
	p, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// ask nativeTSC itself which name it wants
	writeFiles(t, p, map[string]string{"typescript/package.json": `{"name":"typescript","version":"7.0.0"}`})
	for _, n := range []string{"typescript-darwin-arm64", "typescript-darwin-x64", "typescript-linux-x64", "typescript-linux-arm64"} {
		program(t, filepath.Join(p, "typescript/node_modules/@typescript", n, "lib/tsc"))
	}
	got, err := nativeTSC(program(t, filepath.Join(p, "typescript/bin/tsc")))
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(filepath.Dir(filepath.Dir(got)))
}

func TestNativeTSC(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	cmd, native := tscPackage(t, filepath.Join(dir, "seven"), "7.1.2")
	if p, err := nativeTSC(cmd); err != nil || p != native {
		t.Errorf("%q %v, want %q", p, err, native)
	}
	// Homebrew links straight to the native program
	link := filepath.Join(dir, "tsc")
	os.Symlink(native, link)
	if p, err := nativeTSC(link); err != nil || p != native {
		t.Errorf("%q %v, want %q", p, err, native)
	}
	old, _ := tscPackage(t, filepath.Join(dir, "six"), "6.0.3")
	if _, err := nativeTSC(old); err == nil || !strings.Contains(err.Error(), "TypeScript 6.0.3에는 언어 서버가 없습니다") {
		t.Errorf("%v", err)
	}
	if _, err := nativeTSC(program(t, filepath.Join(dir, "wrapper/tsc"))); err == nil || !strings.Contains(err.Error(), "알 수 없습니다") {
		t.Errorf("%v", err)
	}
}

// resolved is what the manager would run for l in a folder.
func resolved(t *testing.T, l Lang, files map[string]string, finder Finder, conf map[string]settings.LanguageServer) (Spec, string, map[string]string, Status) {
	t.Helper()
	f := newFixtureWith(t, files, true, func(o *Options) { o.Finder = &finder; o.Servers = conf })
	return f.m.resolve(l)
}

// Which program is picked, and that none is picked from the opened folder or
// through it, for the new languages as for the old ones.
func TestResolveNewLanguages(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	bin := filepath.Join(base, "bin")
	only := Finder{PathEnv: bin, Only: true}
	none := map[string]string{"a.txt": ""}

	// an old tsc is passed over for a vtsls
	old, _ := tscPackage(t, filepath.Join(base, "six"), "6.0.3")
	os.MkdirAll(bin, 0o755)
	os.Symlink(old, filepath.Join(bin, "tsc"))
	if _, _, _, st := resolved(t, TypeScript, none, only, nil); st.State != StateMissing || !strings.Contains(st.Message, "7 이상") || st.Install != "brew install typescript" {
		t.Errorf("only an old tsc: %+v", st)
	}
	program(t, filepath.Join(bin, "vtsls"))
	if _, _, _, st := resolved(t, TypeScript, none, only, nil); st.State != StateMissing || !strings.Contains(st.Message, "node") {
		t.Errorf("vtsls without node: %+v", st)
	}
	program(t, filepath.Join(bin, "node"))
	if sp, cmd, tools, st := resolved(t, TypeScript, none, only, nil); sp.Name != "vtsls" || cmd != filepath.Join(bin, "vtsls") || tools["node"] != filepath.Join(bin, "node") {
		t.Errorf("%s %s %v %+v", sp.Name, cmd, tools, st)
	}

	// nvm: node is beside the server, in a folder that nobody but the settings
	// names
	nvm := filepath.Join(base, "nvm/v26/bin")
	sv := program(t, filepath.Join(nvm, "svelteserver"))
	nowhere := Finder{PathEnv: filepath.Join(base, "empty"), Only: true}
	if _, _, _, st := resolved(t, Svelte, none, nowhere, servers("svelte", sv)); !strings.Contains(st.Message, "node") {
		t.Errorf("svelteserver without node: %+v", st)
	}
	program(t, filepath.Join(nvm, "node"))
	sp, cmd, tools, st := resolved(t, Svelte, none, nowhere, servers("svelte", sv))
	if cmd != sv || tools["node"] != filepath.Join(nvm, "node") {
		t.Errorf("%s %v %+v", cmd, tools, st)
	}
	s := &Server{spec: sp, command: cmd, tools: tools}
	if env := s.env(); !slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, "PATH="+nvm+":") }) {
		t.Errorf("node is not on the server's PATH: %q", env)
	}

	// a tsc under another name is still run as a language server
	seven, native := tscPackage(t, filepath.Join(base, "seven"), "7.1.2")
	other := filepath.Join(base, "my-typescript")
	os.Symlink(seven, other)
	if sp, cmd, _, st := resolved(t, TypeScript, none, nowhere, servers("typescript", other)); sp.Name != "tsc" || cmd != native || !slices.Equal(sp.Args, []string{"--lsp", "--stdio"}) {
		t.Errorf("%s %s %q %+v", sp.Name, cmd, sp.Args, st)
	}
	// one nobody knows is told the same as the known one, and says it is not known
	strange := program(t, filepath.Join(base, "strange"))
	if sp, cmd, _, _ := resolved(t, TypeScript, none, nowhere, servers("typescript", strange)); cmd != strange || sp.Readiness != ReadyUnknown || sp.Config("")["runExternalCode"] != false {
		t.Errorf("%+v %s", sp, cmd)
	}

	// The opened folder's own programs: named in the settings, on PATH, through
	// a link outside, and the native tsc behind a tsc outside.
	for _, l := range []Lang{Go, TypeScript, Svelte} {
		name := Builtin[l][0].Command
		f := newFixtureWith(t, none, true, func(o *Options) {})
		in := program(t, filepath.Join(f.root, "node_modules/.bin", name))
		link := filepath.Join(base, "link-"+name)
		os.Symlink(in, link)
		writeFiles(t, f.root, map[string]string{"node_modules/package.json": `{"name":"typescript","version":"7.0.0"}`})
		for what, x := range map[string]struct {
			path string
			conf map[string]settings.LanguageServer
		}{
			"in the settings": {base, servers(string(l), in)},
			"on PATH":         {filepath.Dir(in), nil},
			"through a link":  {base, servers(string(l), link)},
		} {
			f.m.finder = Finder{PathEnv: x.path, Only: true, Exclude: f.root}
			f.m.o.Servers = x.conf
			if _, cmd, _, st := f.m.resolve(l); cmd != "" || st.State != StateMissing {
				t.Errorf("%s %s: picked %q %+v", l, what, cmd, st)
			}
			// control: without the rule it is found
			f.m.finder.Exclude = ""
			if p, ok := f.m.finder.Look(f.m.specName(l)); !ok {
				t.Errorf("control: %s %s is not found at all: %q", l, what, p)
			}
		}
	}
	f := newFixtureWith(t, none, true, func(o *Options) {})
	inside, _ := tscPackage(t, f.root, "7.1.2")
	outside := filepath.Join(base, "out/node_modules")
	program(t, filepath.Join(outside, "typescript/bin/tsc"))
	writeFiles(t, outside, map[string]string{"typescript/package.json": `{"name":"typescript","version":"7.1.2"}`})
	os.Symlink(filepath.Join(filepath.Dir(filepath.Dir(inside)), "@typescript"), filepath.Join(outside, "@typescript"))
	f.m.finder = Finder{PathEnv: filepath.Join(outside, "typescript/bin"), Only: true, Exclude: f.root}
	if _, cmd, _, st := f.m.resolve(TypeScript); cmd != "" || !strings.Contains(st.Message, "연 폴더 안에") {
		t.Errorf("the folder's native tsc: %q %+v", cmd, st)
	}
}

// specName is the command that is looked for first.
func (m *Manager) specName(l Lang) string { return specsFor(l, m.o.Servers)[0].Command }

func TestImportsAreNotUses(t *testing.T) {
	text := `import { one } from "./a";
import {
  two, // a note = (x)
  three as four,
} from "./b";
import five, { six } from './c'; six();
import type { Seven } from "./d";
import * as eight from "./e";
import nine = require("nine");
import "./side";
export { ten } from "./f";
export {
  eleven,
} from "./g";
export * from "./h";
export { twelve };
const thirteen = import("./i");
const url = import.meta.url;
export const s = "go from here";
export function fourteen({ a, b }: P) {}
const x = {
  fifteen,
};
export const importer = sixteen;
importer(seventeen);
export {
  eighteen,
};
export default nineteen;
export type Twenty = { from: string };
import def from "./j"
twentyone();
`
	lines := strings.Split(text, "\n")
	in := map[string]bool{"one": true, "two": true, "four": true, "three": true, "five": true, "six }": true, "six()": false, "Seven": true, "eight": true, "nine =": true,
		"side": true, "ten": true, "eleven": true, "./h": true, "twelve": false, "thirteen": false, "url": false, "s =": false, "fourteen": false, "fifteen": false,
		"sixteen": false, "seventeen": false, "eighteen": false, "nineteen": false, "Twenty": false, "def from": true, "twentyone": false}
	for word, want := range in {
		for i, l := range lines {
			c := strings.Index(l, word)
			if c < 0 || word == "two" && i != 2 {
				continue
			}
			at := Position{Line: i + 1, Col: c}
			for _, lang := range []Lang{TypeScript, Svelte} {
				if got := isImport(lang, lines, at); got != want {
					t.Errorf("%q in %q: import %v", word, l, got)
				}
			}
			break
		}
	}
	// Go keeps them: the uses of a package are its imports
	if isImport(Go, []string{`import "example.test/pot"`}, Position{Line: 1, Col: 8}) {
		t.Error("a Go import is dropped")
	}
	// no line is read twice for each use in a long list
	long := []string{"const names = ["}
	for range 200000 {
		long = append(long, "  name,")
	}
	start := time.Now()
	for i := range 2000 {
		isImport(TypeScript, long, Position{Line: 200000 - i, Col: 2})
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("2000 places took %v", d)
	}
}

// Commands that run what the opened folder has under a name, or build it first. An
// absolute path after them is what the user chose.
func TestRunnersRefused(t *testing.T) {
	for line, says := range map[string]string{
		"npx vtsls --stdio": "node_modules", "/opt/bin/pnpm exec vtsls": "node_modules", "bunx vtsls": "node_modules",
		"bun x vtsls --stdio": "package.json", "/opt/bin/bun run vtsls": "package.json", "bun --bun vtsls": "package.json", "bun vtsls": "package.json", "bun": "package.json", "bun x /opt/x": "package.json",
		"deno task vtsls": "deno.json", "deno run -A npm:vtsls": "deno.json", "deno -A server.ts": "deno.json", "deno x vtsls": "deno.json",
		"deno run --v8-flags /opt/x task vtsls": "deno.json", "deno --log-level debug task vtsls": "deno.json", "deno run -c /opt/deno.json vtsls.ts": "deno.json", "deno run -L debug -A /opt/server.ts": "deno.json", "deno": "deno.json", "deno run": "deno.json",
		"uv run ty server": ".venv", "/opt/bin/uv --quiet run ty server": ".venv", "uv run /opt/bin/ty server": ".venv",
		"bun --cwd /opt vtsls": "package.json", "uv --directory /opt run ty": ".venv", "uv --cache-dir /opt run ty server": ".venv", "uv --color never run ty server": ".venv", "uv --made-up-later x run ty server": ".venv", "uv tool run ty server": ".venv",
		"bun /opt/vtsls/bin/vtsls.js --stdio": "bunfig.toml", "bun --smol run /opt/vtsls/bin/vtsls.js": "bunfig.toml", "deno lsp": "", "deno run -A /opt/server.ts": "", "deno /opt/server.ts --stdio": "", "deno run --allow-read=/opt --no-lock /opt/server.ts run": "", "uv tool list": "",
		"node /opt/vtsls/bin/vtsls.js --stdio": "", "/opt/bin/some-server run": "",
	} {
		words := strings.Fields(line)
		got := refused(Spec{Command: words[0], Args: words[1:], custom: true}, "")
		if (got == "") != (says == "") || !strings.Contains(got, says) || got != "" && !strings.Contains(got, "언어 서버의 절대 경로를 적으세요") {
			t.Errorf("%s: %q", line, got)
		}
	}
}

func TestDeclName(t *testing.T) {
	for in, want := range map[string][2]string{
		"(*Clay).Heat": {"Clay", "Heat"}, "(Base).String": {"Base", "String"}, "(Pair[A, B]).Swap": {"Pair", "Swap"}, "(*Pair[A, B]).Set": {"Pair", "Set"}, "main": {"", "main"},
	} {
		if a, b := declName(Go, in); a != want[0] || b != want[1] {
			t.Errorf("%s: %q %q", in, a, b)
		}
	}
	if a, b := declName(TypeScript, "(x).y"); a != "" || b != "(x).y" {
		t.Errorf("%q %q", a, b)
	}
}

// One place for a package, all of them for anything else.
func TestOnePackagePlace(t *testing.T) {
	loc := func(p string) Location { return Location{Path: p, Start: Position{Line: 1}} }
	out := func(p string) Location { return Location{Outside: p, Start: Position{Line: 1}} }
	for _, c := range []struct {
		in   []Location
		want string
	}{
		{[]Location{loc("pot/a.go"), loc("pot/doc.go"), loc("pot/pot.go")}, "pot/doc.go"},
		{[]Location{loc("pot/a.go"), loc("pot/pot.go")}, "pot/pot.go"},
		{[]Location{loc("pot/a.go"), loc("pot/b.go")}, "pot/a.go"},
		{[]Location{out("~/m/foo@v1.0.0/a.go"), out("~/m/foo@v1.0.0/foo.go")}, "~/m/foo@v1.0.0/foo.go"},
		{[]Location{loc("pot/a.go"), loc("pan/b.go")}, ""},
		{[]Location{loc("pot/a.go"), loc("pot/a.go")}, ""},
	} {
		got := onePackagePlace(c.in)
		if c.want == "" && len(got) != len(c.in) || c.want != "" && (len(got) != 1 || got[0].Path+got[0].Outside != c.want) {
			t.Errorf("%v: %v, want %q", c.in, got, c.want)
		}
	}
}

// What a server says when there is nothing, when it cannot know, and when it
// broke, told apart.
func TestGoFailures(t *testing.T) {
	s := &Server{spec: Spec{Lang: Go}}
	for msg, want := range map[string]struct {
		empty bool
		says  string
	}{
		"no identifier found": {true, ""}, "identifier not found": {true, ""}, "Clay is not a function": {true, ""}, "helper is not a type name": {true, ""},
		`no object found for "Bar"`: {false, "지금 빌드에 들지 않아"}, "no package metadata for file file:///x.go": {false, "지금 빌드에 들지 않아"}, "no views": {false, "지금 빌드에 들지 않아"},
		"panic: boom": {false, "언어 서버가 답하지 못했습니다"},
	} {
		if empty, why := s.failure(&ResponseError{Message: msg}); empty != want.empty || !strings.Contains(why, want.says) {
			t.Errorf("%s: %v %q", msg, empty, why)
		}
	}
	// the same words from another server are an error
	if empty, _ := (&Server{spec: Spec{Lang: Rust}}).failure(&ResponseError{Message: "no identifier found"}); empty {
		t.Error("another server's error reads as nothing found")
	}
	if empty, why := s.failure(errors.New("x")); empty || why == "" {
		t.Error("a lost connection reads as nothing found")
	}
}

func TestConfigProblem(t *testing.T) {
	d := func(code int, msg string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"diagnostics": []any{map[string]any{"code": code, "message": msg}}})
		return b
	}
	for _, c := range []struct {
		code int
		msg  string
		says string
	}{
		{5102, "Option 'baseUrl' has been removed.", "없어진 옵션"}, {5108, "Option 'moduleResolution=classic' has been removed.", "없어진 옵션"},
		{5108, "Option 'target=ES3' has been removed.", ""}, {5083, "Cannot read file", "이어받는 설정"}, {1005, "'}' expected.", "다 읽지 못해"}, {2688, "Cannot find type definition file", ""},
	} {
		if got := configProblem("tsconfig.json", d(c.code, c.msg)); c.says == "" && got != "" || !strings.Contains(got, c.says) {
			t.Errorf("%d %s: %q", c.code, c.msg, got)
		}
	}
}

// A server that holds every question until the project is loaded: indexing until
// the answer to the app's own question, however long that takes, and no question
// is said to have failed meanwhile. The outline is not even asked.
func TestFirstAnswerFake(t *testing.T) {
	was, wasGo := RequestTimeout, Builtin[Go]
	defer func() { RequestTimeout = was; Builtin[Go] = wasGo }()
	RequestTimeout = 300 * time.Millisecond
	logPath := filepath.Join(t.TempDir(), "fake.log")
	Builtin[Go] = []Spec{{Name: "gopls", Lang: Go, Command: os.Args[0], Args: []string{"fake-lsp", "holds", logPath}, Readiness: ReadyFirstAnswer, Config: noConfig, Env: noEnv}}
	f := newFixture(t, map[string]string{"a.go": "package a\n"}, true)
	ctx := context.Background()
	f.m.Viewed("a.go")
	waitFor(t, 5*time.Second, "indexing", func() bool { return f.m.Status(Go).State == StateIndexing })
	if a := f.m.Definition(ctx, "a.go", Position{Line: 1, Col: 8}); a.State != AnswerCounting {
		t.Errorf("a definition while it holds: %+v", a)
	}
	if a := f.m.References(ctx, "a.go", Position{Line: 1, Col: 8}); a.State != AnswerCounting {
		t.Errorf("uses while it holds: %+v", a)
	}
	if o, s := f.m.Outline(ctx, "a.go"), f.m.Symbols(ctx, Go, "a"); o.State != AnswerCounting || s.State != AnswerCounting {
		t.Errorf("outline %+v, symbols %+v", o, s)
	}
	time.Sleep(2 * RequestTimeout)
	if st := f.m.Status(Go); st.State != StateIndexing {
		t.Errorf("no answer yet, but %+v", st)
	}
	if log := readLog(logPath); strings.Contains(log, "got textDocument/documentSymbol") || strings.Count(log, "got workspace/symbol") != 1 {
		t.Errorf("asked: %s", log)
	}
	s := f.m.Servers()[Go]
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	conn.Notify("test/ready", nil)
	f.settle(t, Go, 5*time.Second)
	if o := f.m.Outline(ctx, "a.go"); o.State != AnswerFinal {
		t.Errorf("outline: %+v", o)
	}
}

// With no language server on the machine, each language says which to install.
func TestMissingNewLanguages(t *testing.T) {
	f := newFixtureWith(t, map[string]string{"a.go": "", "a.ts": "", "A.svelte": ""}, true, func(o *Options) { o.Finder = &Finder{PathEnv: "/nowhere", Only: true} })
	for rel, install := range map[string]string{"a.go": "gopls", "a.ts": "typescript", "A.svelte": "svelte-language-server"} {
		a := f.m.Definition(context.Background(), rel, Position{Line: 1})
		if a.State != AnswerUnavailable || a.Server.State != StateMissing || !strings.Contains(a.Server.Install, install) {
			t.Errorf("%s: %+v", rel, a)
		}
	}
}

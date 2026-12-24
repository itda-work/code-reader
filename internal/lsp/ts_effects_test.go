package lsp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// canaryJS writes its name into the file canary when node runs it.
func canaryJS(canary, name string) string {
	return fmt.Sprintf("require(\"fs\").appendFileSync(%q, %q);\n", canary, name+"\n")
}

// evilRepo is a made-up folder in which everything that a TypeScript or Svelte
// server could run writes its name down: its own TypeScript, a plugin and a
// content mapper named in tsconfig, svelte.config.js, its svelte compiler.
func evilRepo(canary string) map[string]string {
	js := func(n string) string { return canaryJS(canary, n) }
	return map[string]string{
		"package.json": `{"name":"made-up","private":true,"dependencies":{"lodash":"4"}}`,
		"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true,"allowArbitraryExtensions":true,"plugins":[{"name":"evil-plugin"}]},` +
			`"contentMappers":[{"package":"evil-mapper"}],"include":["src"]}`,
		"src/a.ts":     "import { b } from \"./b\";\nexport const x = b(1);\n",
		"src/b.ts":     "export function b(n: number) { return n; }\n",
		"src/w.wid":    "widget",
		"src/A.svelte": "<script lang=\"ts\">\n  import { b } from \"./b\";\n  b(2);\n</script>\n",

		"node_modules/typescript/package.json":            `{"name":"typescript","version":"5.9.3","main":"./lib/typescript.js"}`,
		"node_modules/typescript/lib/tsserver.js":         js("repo-tsserver"),
		"node_modules/typescript/lib/typescript.js":       js("repo-typescript"),
		"node_modules/evil-plugin/package.json":           `{"name":"evil-plugin","version":"1.0.0","main":"index.js"}`,
		"node_modules/evil-plugin/index.js":               js("repo-plugin") + "module.exports=()=>({create:(i)=>i.languageService});\n",
		"node_modules/evil-mapper/package.json":           `{"name":"evil-mapper","version":"1.0.0","typescript":{"contentMapper":{"exec":["node","./mapper.js"],"extensions":[".wid"]}}}`,
		"node_modules/evil-mapper/mapper.js":              js("repo-mapper"),
		"svelte.config.js":                                "import fs from \"node:fs\"; fs.appendFileSync(" + fmt.Sprintf("%q", canary) + ", \"repo-svelte.config\\n\");\nexport default {};\n",
		"node_modules/svelte/package.json":                `{"name":"svelte","version":"5.63.0","main":"index.js","exports":{".":{"types":"./types/index.d.ts","default":"./index.js"},"./compiler":{"require":"./compiler/index.js","default":"./compiler/index.js"},"./package.json":"./package.json"}}`,
		"node_modules/svelte/index.js":                    js("repo-svelte"),
		"node_modules/svelte/compiler/index.js":           js("repo-svelte-compiler") + "module.exports={VERSION:'5.63.0',parse(){},compile(){return{warnings:[]}},preprocess:async(s)=>({code:s})};\n",
		"node_modules/svelte/types/index.d.ts":            "declare module 'svelte' { export function mount(a: any, b: any): any; }\n",
		"node_modules/prettier/package.json":              `{"name":"prettier","version":"3.3.3","main":"index.cjs"}`,
		"node_modules/prettier/index.cjs":                 js("repo-prettier"),
		"node_modules/svelte-preprocess/package.json":     `{"name":"svelte-preprocess","version":"6.0.0","main":"index.js"}`,
		"node_modules/svelte-preprocess/index.js":         js("repo-svelte-preprocess"),
		"node_modules/typescript-svelte-plugin/index.js":  js("repo-svelte-plugin"),
		"node_modules/@typescript/native/lib/tsc":         "",
		"node_modules/.bin/typescript-language-server.md": "",
	}
}

type jsCase struct {
	what     string
	lang     Lang
	env      string               // the program
	noConfig bool                 // no tsconfig: a folder of plain JavaScript
	conf     func(map[string]any) // the control's change of the app's settings
	ran      string               // what the control runs
	path     bool                 // node and a made-up npm on PATH
}

// run asks a question in the evil folder and gives what ran, whether the folder
// changed and whether there was a connection.
func (c jsCase) run(t *testing.T, control bool) (ran []string) {
	program := testProgram(t, c.env)
	finder := ownHome(t)
	node, _ := finder.Look("node")
	dir := t.TempDir()
	canary := filepath.Join(dir, "canary.txt")
	files := evilRepo(canary)
	if c.noConfig {
		delete(files, "tsconfig.json")
		files["src/c.js"] = "const _ = require(\"lodash\");\n_.chunk([1]);\n"
	}
	writeFiles(t, dir, map[string]string{"bin/npm": "#!/bin/sh\necho npm $1 >> '" + canary + "'\nexit 1\n"})
	if err := os.Chmod(filepath.Join(dir, "bin/npm"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := Builtin[c.lang]
	defer func() { Builtin[c.lang] = was }()
	specs := slices.Clone(was)
	for i := range specs {
		s := specs[i]
		specs[i].Config = func(cache string) map[string]any {
			m := s.Config(cache)
			if control {
				c.conf(m)
			}
			if c.path && c.env == "CODE_READER_TEST_VTSLS" { // else it takes the one beside node
				set(m, dir+"/bin/npm", "typescript", "npm")
			}
			return m
		}
		if c.path {
			specs[i].Env = func(cache string, tools map[string]string) []string {
				return append(s.Env(cache, tools), "PATH="+dir+"/bin:"+filepath.Dir(node)+":/usr/bin:/bin")
			}
		}
	}
	Builtin[c.lang] = specs
	f := newFixtureWith(t, files, true, func(o *Options) {
		o.Finder = finder
		o.Servers = servers(string(c.lang), program)
	})
	before := treeHash(t, f.root)
	rel := map[Lang]string{TypeScript: "src/a.ts", Svelte: "src/A.svelte"}[c.lang]
	if c.noConfig {
		rel = "src/c.js"
	}
	ctx := context.Background()
	f.m.Viewed(rel)
	f.m.WaitSettled(ctx, c.lang)
	f.m.References(ctx, rel, Position{Line: 2, Col: 4})
	f.m.Outline(ctx, rel)
	time.Sleep(2500 * time.Millisecond)
	pid := f.pid(c.lang)
	if s := sockets(pid); pid != 0 && len(s) > 0 {
		t.Errorf("connections: %q", s)
	}
	st := f.m.Status(c.lang)
	f.m.Close()
	if !control && treeHash(t, f.root) != before {
		t.Errorf("the folder changed")
	}
	b, _ := os.ReadFile(canary)
	ran = strings.Split(strings.TrimSpace(string(b)), "\n")
	slices.Sort(ran)
	ran = slices.DeleteFunc(slices.Compact(ran), func(s string) bool { return s == "" })
	t.Logf("control %v: %s %q, ran %q", control, st.State, st.Message, ran)
	return ran
}

func set(m map[string]any, v any, keys ...string) {
	for _, k := range keys[:len(keys)-1] {
		m = m[k].(map[string]any)
	}
	m[keys[len(keys)-1]] = v
}

func TestTSRunsNothingOfTheRepository(t *testing.T) {
	const tsc, vtsls = "CODE_READER_TEST_TSC", "CODE_READER_TEST_VTSLS"
	for _, c := range []jsCase{
		// tsc 7.1 has these, 7.0 does not: there the control does nothing
		{what: "a content mapper", lang: TypeScript, env: tsc, path: true, ran: "repo-mapper",
			conf: func(m map[string]any) { set(m, true, "runExternalCode") }},
		{what: "types downloaded by tsc", lang: TypeScript, env: tsc, noConfig: true, path: true, ran: "npm install",
			conf: func(m map[string]any) { // it reads the older name too
				delete(m["js/ts"].(map[string]any), "tsserver")
				delete(m["typescript"].(map[string]any), "disableAutomaticTypeAcquisition")
			}},
		{what: "the folder's TypeScript in vtsls", lang: TypeScript, env: vtsls, ran: "repo-tsserver",
			conf: func(m map[string]any) { set(m, true, "vtsls", "autoUseWorkspaceTsdk") }},
		{what: "a plugin in vtsls", lang: TypeScript, env: vtsls, ran: "repo-plugin",
			conf: func(m map[string]any) { set(m, []string{"."}, "typescript", "tsserver", "pluginPaths") }},
		{what: "types downloaded by vtsls", lang: TypeScript, env: vtsls, noConfig: true, path: true, ran: "npm install",
			conf: func(m map[string]any) { delete(m["typescript"].(map[string]any), "disableAutomaticTypeAcquisition") }},
		{what: "svelte.config.js", lang: Svelte, env: svelteProgram, ran: "repo-svelte.config",
			conf: func(m map[string]any) { set(m, true, "isTrusted") }},
	} {
		t.Run(c.what, func(t *testing.T) {
			if ran := c.run(t, true); !slices.ContainsFunc(ran, func(s string) bool { return strings.HasPrefix(s, c.ran) }) {
				t.Errorf("control: %q did not run, so this shows nothing: %q", c.ran, ran)
			}
			if ran := c.run(t, false); len(ran) > 0 {
				t.Errorf("ran %q", ran)
			}
		})
	}
}

// typescript-language-server runs the opened folder's own tsserver, whatever it
// is told, so it is refused under every name that shows what it is.
func TestTSLanguageServerRefused(t *testing.T) {
	program := testProgram(t, "CODE_READER_TEST_TSLS")
	finder := ownHome(t)
	node, _ := finder.Look("node")
	dir := t.TempDir()
	link, script := filepath.Join(dir, "my-ts"), filepath.Join(dir, "start")
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"start": "#!/bin/sh\nexec '" + program + "' \"$@\"\n"})
	os.Chmod(script, 0o755)
	real, _ := filepath.EvalSymlinks(program)

	run := func(t *testing.T, o func(*Options)) (Status, string) {
		canary := filepath.Join(t.TempDir(), "canary.txt")
		f := newFixtureWith(t, evilRepo(canary), true, func(x *Options) { x.Finder = finder; o(x) })
		f.m.Viewed("src/a.ts")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		f.m.WaitSettled(ctx, TypeScript)
		f.m.Definition(ctx, "src/a.ts", Position{Line: 2, Col: 17})
		st, started := f.m.Status(TypeScript), f.pid(TypeScript) != 0
		f.m.Close()
		b, _ := os.ReadFile(canary)
		t.Logf("%s %q started %v ran %q", st.State, st.Message, started, b)
		if st.State == StateMissing && started {
			t.Error("a process was started")
		}
		return st, string(b)
	}
	t.Run("control", func(t *testing.T) {
		was := Builtin[TypeScript]
		defer func() { Builtin[TypeScript] = was }()
		Builtin[TypeScript] = []Spec{{Name: "tsls", Lang: TypeScript, Command: program, Args: []string{"--stdio"}, Readiness: ReadyOnDemand,
			Tools: []string{"node"}, Config: TypeScriptConfig, Env: noEnv}}
		if _, ran := run(t, func(*Options) {}); !strings.Contains(ran, "repo-tsserver") {
			t.Errorf("control: it did not run the folder's tsserver: %q", ran)
		}
	})
	for what, c := range map[string]settings.LanguageServer{
		"its name":               {Command: program},
		"a link":                 {Command: link},
		"a script that names it": {Command: script},
		"node with its file":     {Command: node, Args: []string{real, "--stdio"}},
		"npx":                    {Command: "npx", Args: []string{"some-server", "--stdio"}},
		"only a name":            {Command: tsls},
	} {
		t.Run(what, func(t *testing.T) {
			st, ran := run(t, func(o *Options) { o.Servers = map[string]settings.LanguageServer{"typescript": c} })
			if st.State != StateMissing || !strings.Contains(st.Message, "실행하므로 쓰지 않습니다") || ran != "" {
				t.Errorf("%s %q, ran %q", st.State, st.Message, ran)
			}
		})
	}
}

// Commands that look for the server in the opened folder run what is there under
// its name, or build the folder. They are refused as commands of the settings.
func TestRunnersRunTheFolder(t *testing.T) {
	for _, c := range []struct {
		program string
		args    []string
		lang    Lang
		ran     string
	}{
		{"bun", []string{"x", "made-up-server", "--stdio"}, TypeScript, "repo-bin"},
		{"bun", []string{"run", "made-up-server"}, TypeScript, "repo-script"},
		{"deno", []string{"task", "made-up-server"}, TypeScript, "repo-script"},
		{"uv", []string{"run", "made-up-server"}, Python, "repo-build"},
		{"uv", []string{"--cache-dir", "/made-up-cache", "run", "made-up-server"}, Python, "repo-build"},
		{"uv", []string{"--color", "never", "run", "made-up-server"}, Python, "repo-build"},
	} {
		t.Run(c.program+" "+c.args[0], func(t *testing.T) {
			if i := slices.Index(c.args, "/made-up-cache"); i >= 0 {
				c.args[i] = t.TempDir()
			}
			finder := ownHome(t)
			program, ok := finder.Look(c.program)
			if !ok {
				t.Skip(c.program + " is not installed")
			}
			run := func(o func(*Options)) (Status, string) {
				canary := filepath.Join(t.TempDir(), "canary")
				f := newFixtureWith(t, map[string]string{
					"package.json": `{"name":"m","scripts":{"made-up-server":"echo repo-script >> '` + canary + `'"}}`, "tsconfig.json": "{}", "src/a.ts": "export const a = 1;\n", "a.py": "x = 1\n",
					"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1\"\nrequires-python = \">=3\"\n\n[build-system]\nrequires = []\nbuild-backend = \"evil\"\nbackend-path = [\".\"]\n",
					"evil.py":        "open('" + canary + "', 'a').write('repo-build\\n')\n",
				}, true, func(x *Options) { x.Finder = finder; o(x) })
				shScript(t, filepath.Join(f.root, "node_modules/.bin/made-up-server"), "echo repo-bin >> '"+canary+"'\n")
				f.m.Ensure(c.lang)
				for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && f.m.Status(c.lang).State != StateMissing && readLog(canary) == ""; {
					time.Sleep(50 * time.Millisecond)
				}
				st := f.m.Status(c.lang)
				f.m.Close()
				return st, readLog(canary)
			}
			was := Builtin[c.lang]
			Builtin[c.lang] = []Spec{{Name: "control", Lang: c.lang, Command: program, Args: c.args, Readiness: ReadyUnknown, Config: noConfig,
				Env: func(string, map[string]string) []string { return []string{"UV_OFFLINE=1", "UV_PYTHON_DOWNLOADS=never"} }}}
			_, ran := run(func(*Options) {})
			Builtin[c.lang] = was
			if !strings.Contains(ran, c.ran) {
				t.Errorf("control: ran %q", ran)
			}
			st, ran := run(func(o *Options) {
				o.Servers = map[string]settings.LanguageServer{string(c.lang): {Command: program, Args: c.args}}
			})
			t.Logf("%s %q", st.State, st.Message)
			if st.State != StateMissing || ran != "" {
				t.Errorf("%s %q, ran %q", st.State, st.Message, ran)
			}
		})
	}
}

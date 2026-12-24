package lsp

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// The programs come from the environment, each an absolute path:
// CODE_READER_TEST_TSC (7 or later), CODE_READER_TEST_VTSLS,
// CODE_READER_TEST_SVELTESERVER. Without them the tests are skipped, also where
// one is installed: they are written for known versions.
func testProgram(t testing.TB, env string) string {
	t.Helper()
	p := os.Getenv(env)
	if p == "" {
		t.Skipf("%s is not set to the program to test with", env)
	}
	if !isExec(p) {
		t.Fatalf("%s=%s is not a program", env, p)
	}
	return p
}

// ownHome gives the servers an empty home, and a finder that knows the real one.
func ownHome(t testing.TB) *Finder {
	t.Helper()
	f := DefaultFinder("")
	h := filepath.Join(t.TempDir(), "home")
	writeFiles(t, h, map[string]string{".keep": ""})
	t.Setenv("HOME", h)
	return &f
}

// openWith is a trusted folder with the language's server set to the program
// that env names, as a user would set it.
func openWith(t testing.TB, l Lang, env string, files map[string]string) *fixture {
	t.Helper()
	p := testProgram(t, env)
	finder := ownHome(t)
	return newFixtureWith(t, files, true, func(o *Options) {
		o.Finder = finder
		o.Servers = map[string]settings.LanguageServer{string(l): {Command: p}}
	})
}

// eachTS runs a test with both TypeScript servers.
func eachTS(t *testing.T, test func(t *testing.T, env string)) {
	for _, env := range []string{"CODE_READER_TEST_TSC", "CODE_READER_TEST_VTSLS"} {
		t.Run(strings.ToLower(strings.TrimPrefix(env, "CODE_READER_TEST_")), func(t *testing.T) { test(t, env) })
	}
}

const tsOptions = `"target":"ES2022","module":"ESNext","moduleResolution":"bundler","strict":true,"types":[]`

// tsFixture is one project with every kind of file, a path alias, a global
// type, an import over several lines, Korean and emoji before names.
func tsFixture() map[string]string {
	return map[string]string{
		"package.json":  `{"name":"made-up","private":true}`,
		"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true,"allowJs":true,"checkJs":true,"jsx":"preserve","paths":{"@lib/*":["./src/*"]}},"include":["src","types"]}`,
		"src/shape.ts": `/** A shape with an area. */
export interface Shape {
  area(): number;
}

export abstract class Base implements Shape {
  abstract area(): number;
}

export class Circle implements Shape {
  constructor(readonly r: number) {}
  area() { return helper(this.r); }
}

export class Square extends Base {
  constructor(private side: number) { super(); }
  area() { return helper(this.side); }
}

/** Squares a number. */
export function helper(n: number): number {
  return n * n;
}

export const total = (list: Shape[]) => list.reduce((s, x) => s + x.area(), 0);
`,
		"src/use.ts": `import {
  helper, // the one
  Circle,
  total,
} from "@lib/shape";
import type { Shape } from "./shape";
import { old } from "./legacy.js";

export function first() { const _s = "한글🦀🦀"; return helper(3) + old(1); }

export function second(): Shape {
  const c = new Circle(2);
  const sum = total([c]);
  const n = helper(sum) + BUILD_NUMBER;
  return n > 3 ? c : { area: () => first() };
}
`,
		"src/view.tsx": `import { helper } from "./shape";
declare namespace JSX { interface IntrinsicElements { div: any } interface Element {} }
type Props = { size: number };
export function Box(props: Props) { return <div>{helper(props.size)}</div>; }
export const page = <Box size={helper(2)} />;
`,
		"src/legacy.js": `import { helper } from "./shape";
/** @param {number} n */
export function old(n) { const v = helper(n); return v; }
`,
		"src/index.ts":      "export { helper, Circle } from \"./shape\";\nexport * from \"./use\";\n",
		"types/global.d.ts": "declare const BUILD_NUMBER: number;\n",
	}
}

var helperUses = []string{"src/legacy.js:3:35", "src/shape.ts:12:18", "src/shape.ts:17:18", "src/use.ts:14:12", "src/use.ts:9:54", "src/view.tsx:4:49", "src/view.tsx:5:31"}

func TestTSAnswers(t *testing.T) { eachTS(t, testTSAnswers) }

func testTSAnswers(t *testing.T, env string) {
	f := openWith(t, TypeScript, env, tsFixture())
	ctx := context.Background()
	helper := f.at(t, "src/shape.ts", "function helper", 0)
	// the first answer that says it is whole is whole
	f.m.Viewed("src/shape.ts")
	var early Answer
	waitFor(t, 30*time.Second, "an answer", func() bool {
		early = f.m.References(ctx, "src/shape.ts", helper)
		return early.State == AnswerFinal
	})
	if got := sorted(locKeys(early)); !slices.Equal(got, helperUses) {
		t.Errorf("the first uses: %v, want %v", got, helperUses)
	}
	dump(t, "status", f.settle(t, TypeScript, time.Minute))
	for _, c := range []struct {
		what string
		ask  func(context.Context, string, Position) Answer
		file string
		at   string
		want []string
	}{
		{"definition after 한글🦀🦀, through an alias", f.m.Definition, "src/use.ts", "return helper", []string{"src/shape.ts:21:16"}},
		{"definition in tsx", f.m.Definition, "src/view.tsx", "<Box", []string{"src/view.tsx:4:16"}},
		{"definition in js", f.m.Definition, "src/legacy.js", "v = helper", []string{"src/shape.ts:21:16"}},
		{"definition of a js function", f.m.Definition, "src/use.ts", "+ old", []string{"src/legacy.js:3:16"}},
		{"implementations of an interface", f.m.Implementation, "src/shape.ts", "interface Shape", []string{"src/shape.ts:10:13", "src/shape.ts:15:13", "src/shape.ts:6:22"}},
		{"uses from a use", f.m.References, "src/view.tsx", "<div>{helper", helperUses},
		{"nothing in a comment", f.m.References, "src/shape.ts", "/** Squares", nil},
	} {
		at := f.at(t, c.file, c.at, 0)
		if strings.HasSuffix(c.at, "<Box") || strings.HasSuffix(c.at, "{helper") {
			at.Col = f.posOf(t, c.file, c.at, 0).Col + strings.LastIndexAny(c.at, "<{") + 1
		}
		a := c.ask(ctx, c.file, at)
		got := sorted(locKeys(a))
		t.Logf("%s: %s %v", c.what, a.State, got)
		if a.State != AnswerFinal || !slices.Equal(got, c.want) {
			t.Errorf("%s: %s %q %v, want %v", c.what, a.State, a.Reason, got, c.want)
		}
	}
	o := f.m.Outline(ctx, "src/shape.ts")
	names := symbolNames(o.Symbols, 0)
	t.Logf("outline: %s %v", o.State, names)
	for _, want := range []string{"interface Shape@2:17", "class Circle@10:13", "function helper@21:16"} {
		if !slices.Contains(names, want) {
			t.Errorf("outline lacks %s", want)
		}
	}
	sy := f.m.Symbols(ctx, TypeScript, "Circle")
	t.Logf("symbols: %s %v", sy.State, symbolNames(sy.Symbols, 0))
	if sy.State != AnswerFinal || !slices.Contains(symbolNames(sy.Symbols, 0), "class Circle@10:13") {
		t.Errorf("symbols: %+v", sy)
	}
	h := f.m.InlayTypes(ctx, "src/use.ts", 1, 40)
	sem := f.m.Semantic(ctx, "src/shape.ts")
	t.Logf("types: %s %+v; semantic %s %d", h.State, h.Hints, sem.State, len(sem.Marks))
	if h.State != AnswerFinal || !slices.Contains(h.Hints, Hint{Line: 13, Col: 11, Label: "number"}) || sem.State != AnswerFinal {
		t.Errorf("overlays: %+v %s %q", h, sem.State, sem.Reason)
	}
	c := f.m.UseCounts(ctx, "src/shape.ts", []Position{helper, f.at(t, "src/shape.ts", "class Circle", 0)})
	if c.Counts[0].State != AnswerFinal || c.Counts[0].Count != len(helperUses) || c.Counts[1].Count != 1 {
		t.Errorf("counts: %+v", c)
	}
	if m := f.m.Modules(ctx, TypeScript, "src/use.ts", SideOut); m.State != AnswerUnavailable || m.Reason != "TypeScript·JavaScript의 모듈 그림은 아직 없습니다." {
		t.Errorf("modules: %+v", m)
	}
	if m := f.m.Types(ctx, "src/shape.ts", f.at(t, "src/shape.ts", "interface Shape", 0), "", SideOut); m.State != AnswerUnavailable || m.Reason != "TypeScript·JavaScript의 타입 그림은 아직 없습니다." {
		t.Errorf("types: %+v", m)
	}
	runRelCases(t, f, []relCase{
		{what: "helper callers", file: "src/shape.ts", at: "function helper", side: SideIn, want: []string{"old@src/legacy.js:3", "area@src/shape.ts:12", "area@src/shape.ts:17", "first@src/use.ts:9", "second@src/use.ts:11", "view.tsx@src/view.tsx:1", "Box@src/view.tsx:4"}},
		{what: "second callees", file: "src/use.ts", at: "function second", side: SideOut, want: []string{"Circle@src/shape.ts:10", "helper@src/shape.ts:21", "total@src/shape.ts:25", "first@src/use.ts:9"}},
	})
}

// tsMulti is three projects, the root's tsconfig only naming them.
func tsMulti(references bool) map[string]string {
	conf := func(more string) string {
		return `{"compilerOptions":{` + tsOptions + `,"composite":true,"outDir":"out"` + more + `},"include":["src"]`
	}
	app := conf(`,"paths":{"@core/*":["../core/src/*"]}`)
	if references {
		app += `,"references":[{"path":"../core"}]`
	}
	return map[string]string{
		"tsconfig.json":               `{"files":[],"references":[{"path":"packages/core"},{"path":"packages/app"},{"path":"packages/web"}]}`,
		"packages/core/tsconfig.json": conf("") + "}",
		"packages/app/tsconfig.json":  app + "}",
		"packages/web/tsconfig.json":  app + "}",
		"packages/core/src/index.ts":  "export function shared(n: number) { return n; }\nexport interface Job { run(): void }\nshared(0);\n",
		"packages/app/src/a.ts":       "import { shared, type Job } from \"@core/index\";\nexport class AppJob implements Job { run() { shared(1); } }\nshared(2);\n",
		"packages/web/src/b.ts":       "import { shared, type Job } from \"@core/index\";\nexport class WebJob implements Job { run() { shared(3); } }\n",
		// in no project
		"packages/core/test/t.ts": "import { shared } from \"../src/index\";\nshared(4);\n",
		"tools/tool.mjs":          "import { shared } from \"../packages/core/src/index\";\nshared(5);\n",
	}
}

var sharedUses = []string{"packages/app/src/a.ts:2:45", "packages/app/src/a.ts:3:0", "packages/core/src/index.ts:3:0", "packages/core/test/t.ts:2:0", "packages/web/src/b.ts:2:45", "tools/tool.mjs:2:0"}

// Uses in other projects of the folder and in files of no project are there from
// the first answer. Control: without the app's look at the projects they are
// silently missing.
func TestTSProjects(t *testing.T) {
	eachTS(t, func(t *testing.T, env string) {
		for _, references := range []bool{true, false} {
			for _, control := range []bool{true, false} {
				was := Builtin[TypeScript]
				if control {
					b := slices.Clone(was)
					for i := range b {
						b[i].Projects = nil
					}
					Builtin[TypeScript] = b
				}
				f := openWith(t, TypeScript, env, tsMulti(references))
				const file = "packages/core/src/index.ts"
				f.m.Viewed(file)
				start := time.Now()
				f.settle(t, TypeScript, time.Minute)
				took := time.Since(start)
				a := f.m.References(context.Background(), file, f.at(t, file, "function shared", 0))
				im := f.m.Implementation(context.Background(), file, f.at(t, file, "interface Job", 0))
				got := sorted(locKeys(a))
				ca := f.m.Calls(context.Background(), file, f.at(t, file, "function shared", 0), "", SideIn)
				t.Logf("implementations %s %q %v; callers %s %q %v", im.State, im.Reason, locKeys(im), ca.State, ca.Reason, edgeKeys(ca))
				t.Logf("references %v control %v: ready in %v, %s %q %v; %d implementations", references, control, took.Round(time.Millisecond), a.State, a.Reason, got, len(im.Items))
				f.m.Close()
				Builtin[TypeScript] = was
				if control && len(got) >= len(sharedUses) {
					t.Errorf("control: all uses are there without the look, so this shows nothing")
				}
				if !control && (a.State != AnswerFinal || !slices.Equal(got, sharedUses) || im.State == AnswerFinal && len(im.Items) != 2 || ca.State == AnswerFinal && len(ca.Edges) != 6) {
					t.Errorf("uses %s %v, want %v; implementations %v", a.State, got, sharedUses, locKeys(im))
				}
			}
		}
	})
}

// A folder of plain JavaScript with no tsconfig: every file is in no project.
// Names that go through module.exports are not followed, and it is said.
func TestTSPlainJavaScript(t *testing.T) {
	eachTS(t, func(t *testing.T, env string) {
		f := openWith(t, TypeScript, env, map[string]string{
			"a.js": "function old(n) { return n; }\nold(0);\nmodule.exports = { old };\n", "b.js": "const { old } = require(\"./a\");\nold(1);\n",
			"c.js": "export function shared(n) { return n; }\nshared(0);\n", "d.mjs": "import { shared } from \"./c.js\";\nshared(2);\n", "lib/e.js": "import { shared } from \"../c.js\";\nshared(3);\n"})
		ctx := context.Background()
		f.m.Viewed("a.js")
		f.settle(t, TypeScript, time.Minute)
		a := f.m.References(ctx, "c.js", f.at(t, "c.js", "function shared", 0))
		if got := sorted(locKeys(a)); a.State != AnswerFinal || !slices.Equal(got, []string{"c.js:2:0", "d.mjs:2:0", "lib/e.js:2:0"}) {
			t.Errorf("%s %q %v", a.State, a.Reason, got)
		}
		at := f.at(t, "a.js", "function old", 0)
		b := f.m.References(ctx, "a.js", at)
		c := f.m.Calls(ctx, "a.js", at, "", SideIn)
		t.Logf("%s %q %v; callers %s %q", b.State, b.Reason, locKeys(b), c.State, c.Reason)
		if b.State != AnswerProvisional || b.Reason != commonJSLack || c.State != AnswerProvisional || c.Reason != commonJSLack {
			t.Errorf("%s %q %v; callers %s %q", b.State, b.Reason, locKeys(b), c.State, c.Reason)
		}
	})
}

// Above the limits the answer says that it may be short.
func TestTSTooManyProjects(t *testing.T) {
	was, wasLoose := maxProjects, maxLoose
	defer func() { maxProjects, maxLoose = was, wasLoose }()
	eachTS(t, func(t *testing.T, env string) {
		for _, c := range []struct {
			projects, loose int
			says            string
		}{{1, 500, "프로젝트(tsconfig)가 많아 1개까지만 봅니다"}, {64, 1, "tsconfig에 들지 않은 파일이 많아 1개까지만 봅니다"}} {
			maxProjects, maxLoose = c.projects, c.loose
			f := openWith(t, TypeScript, env, tsMulti(true))
			const file = "packages/core/src/index.ts"
			f.m.Viewed(file)
			f.settle(t, TypeScript, time.Minute)
			a := f.m.References(context.Background(), file, f.at(t, file, "function shared", 0))
			if a.State != AnswerProvisional || a.Reason != c.says {
				t.Errorf("%s %q %v", a.State, a.Reason, locKeys(a))
			}
			f.m.Close()
		}
	})
}

// Uses in .svelte files are not among a TypeScript server's, and the answer says
// it, also when the first .svelte file comes later.
func TestTSSaysSvelteIsMissing(t *testing.T) {
	eachTS(t, func(t *testing.T, env string) {
		f := openWith(t, TypeScript, env, tsFixture())
		ctx := context.Background()
		f.m.Viewed("src/shape.ts")
		f.settle(t, TypeScript, time.Minute)
		helper := f.at(t, "src/shape.ts", "function helper", 0)
		if a := f.m.References(ctx, "src/shape.ts", helper); a.State != AnswerFinal {
			t.Fatalf("%s %q", a.State, a.Reason)
		}
		writeFiles(t, f.root, map[string]string{"src/App.svelte": "<script lang=\"ts\">\n  import { helper } from \"./shape\";\n  helper(9);\n</script>\n"})
		const why = ".svelte 안의 사용처는 빠집니다"
		waitFor(t, 20*time.Second, "the reason", func() bool {
			a := f.m.References(ctx, "src/shape.ts", helper)
			return a.State == AnswerProvisional && a.Reason == why && len(a.Items) == len(helperUses)
		})
		if d := f.m.Definition(ctx, "src/use.ts", f.at(t, "src/use.ts", "return helper", 0)); d.State != AnswerFinal {
			t.Errorf("a definition is not short: %s %q", d.State, d.Reason)
		}
		if c := f.m.Calls(ctx, "src/shape.ts", helper, "", SideIn); c.State != AnswerProvisional || c.Reason != why {
			t.Errorf("callers: %s %q", c.State, c.Reason)
		}
		if c := f.m.UseCounts(ctx, "src/shape.ts", []Position{helper}); c.Counts[0].State != AnswerProvisional {
			t.Errorf("counts: %+v", c)
		}
	})
}

// Options that TypeScript 7 dropped take answers away, and it is said.
func TestTSSaysOldOptions(t *testing.T) {
	for _, c := range []struct{ what, conf, says string }{
		{"baseUrl", `{"compilerOptions":{` + tsOptions + `,"noEmit":true,"baseUrl":"src"}}`, "baseUrl"},
		{"extends a missing file", `{"extends":"./nowhere.json","compilerOptions":{` + tsOptions + `,"noEmit":true}}`, "이어받는 설정 파일이 없어"},
		{"target ES3: nothing is lost", `{"compilerOptions":{"target":"ES5","module":"ESNext","moduleResolution":"bundler","types":[],"noEmit":true}}`, ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			f := openWith(t, TypeScript, "CODE_READER_TEST_TSC", map[string]string{"tsconfig.json": c.conf,
				"src/lib/a.ts": "export function one() { return 1; }\none();\n", "src/b.ts": "import { one } from \"lib/a\";\none();\n"})
			ctx := context.Background()
			f.m.Viewed("src/lib/a.ts")
			f.settle(t, TypeScript, time.Minute)
			one := f.at(t, "src/lib/a.ts", "function one", 0)
			var a Answer
			for range 20 {
				if a = f.m.References(ctx, "src/lib/a.ts", one); c.says == "" || a.State == AnswerProvisional {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			st := f.m.Status(TypeScript)
			t.Logf("%s %q %v; status %q", a.State, a.Reason, locKeys(a), st.Message)
			if c.says == "" && (a.State != AnswerFinal || st.Message != "") || c.says != "" && (a.State != AnswerProvisional || !strings.Contains(a.Reason, c.says) || !strings.Contains(st.Message, c.says)) {
				t.Errorf("%s %q; status %q", a.State, a.Reason, st.Message)
			}
			if c.says == "" {
				return
			}
			writeFiles(t, f.root, map[string]string{"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true,"paths":{"*":["./src/*"]}}}`})
			waitFor(t, 20*time.Second, "both uses", func() bool {
				a = f.m.References(ctx, "src/lib/a.ts", one)
				return a.State == AnswerFinal && len(a.Items) == 2
			})
			if st := f.m.Status(TypeScript); st.Message != "" {
				t.Errorf("still says %q", st.Message)
			}
		})
	}
}

// Without the file that a tsconfig builds on, options of the project are gone and
// errors with them. The list of errors says so.
func TestTSErrorsWithoutBase(t *testing.T) {
	files := map[string]string{"package.json": `{"name":"made-up","private":true}`, "tsconfig.json": `{"extends":"./base.json","include":["src"]}`,
		"src/a.ts": "export function first(xs: number[]): number { return xs[0]; }\n"}
	base := map[string]string{"base.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true,"noUncheckedIndexedAccess":true}}`}
	f := tscServer.open(t, files)
	ctx := context.Background()
	f.m.Viewed("src/a.ts")
	f.settle(t, TypeScript, time.Minute)
	ask := func() []ProblemAnswer {
		return []ProblemAnswer{f.m.Problems(ctx, "src/a.ts"), f.m.FolderProblems(ctx, TypeScript)}
	}
	time.Sleep(500 * time.Millisecond) // it tells of a tsconfig after a file was asked about
	for _, a := range ask() {
		t.Log(brief(a))
		if a.State != CheckDone || a.File != CoverPartial || !strings.Contains(a.FileReason, "이어받는 설정 파일이 없어") || !strings.Contains(a.FileReason, "검사 옵션") {
			t.Errorf("no base: %s", brief(a))
		}
	}
	// control: with it the error is there
	writeFiles(t, f.root, base)
	writeFiles(t, f.root, map[string]string{"tsconfig.json": files["tsconfig.json"] + "\n"})
	waitFor(t, 20*time.Second, "the error", func() bool {
		as := ask()
		return as[0].Errors == 1 && as[0].File == CoverChecked && as[1].Errors == 1 && as[1].File == CoverChecked
	})
}

// What is wrong in the tsconfig of another project of the folder says nothing of
// the errors in a file. What the file's own project is made of does: the nearest
// tsconfig, what it builds on, also through a package of the folder, and the
// project that the server names. The folder's list has them all.
func TestTSErrorsOfOneProject(t *testing.T) {
	const opts = `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`
	const broken = `{"extends":"./gone.json","include":["src"]}`
	base := map[string]string{"package.json": `{"name":"m","private":true}`, "good/tsconfig.json": opts, "good/src/a.ts": "export const x = 1;\n", "other/tsconfig.json": broken, "other/src/b.ts": "export const q = 1;\n"}
	for _, c := range []struct {
		name string
		more map[string]string
		link string // node_modules/@m/conf leads to it
		file string
		says bool
	}{
		{"another project's", nil, "", "good/src/a.ts", false},
		{"its own", nil, "", "other/src/b.ts", true},
		{"what its own builds on", map[string]string{"good/tsconfig.json": `{"extends":["./more"],"include":["src"]}`, "good/more.json": `{"extends":"../conf/base.json"}`, "conf/base.json": `{"extends":"./gone.json"}`}, "", "good/src/a.ts", true},
		{"what its own builds on, in a package of the folder", map[string]string{"good/tsconfig.json": `{"extends":"@m/conf/base.json","include":["src"]}`, "conf/base.json": `{"extends":"./gone.json"}`}, "conf", "good/src/a.ts", true},
		{"a sound one in a package of the folder", map[string]string{"good/tsconfig.json": `{"extends":"@m/conf/base.json","include":["src"]}`, "conf/base.json": `{"compilerOptions":{` + tsOptions + `}}`}, "conf", "good/src/a.ts", false},
		{"another one that the root's refers to", map[string]string{"tsconfig.json": `{"files":[],"references":[{"path":"./tsconfig.app.json"},{"path":"./tsconfig.node.json"}]}`, "tsconfig.app.json": `{"compilerOptions":{` + tsOptions + `,"composite":true},"include":["src"]}`,
			"tsconfig.node.json": `{"extends":"./gone.json","compilerOptions":{"composite":true},"include":["node"]}`, "src/m.ts": "export {};\n", "node/n.ts": "export {};\n"}, "", "src/m.ts", false},
		{"the root's, of which it is no part", map[string]string{"tsconfig.json": `{"extends":"./gone.json","include":["scripts"]}`, "scripts/s.ts": "export {};\n"}, "", "good/src/a.ts", false},
		{"the one that the nearest refers to", map[string]string{"good/tsconfig.json": `{"files":[],"references":[{"path":"./tsconfig.app.json"}]}`, "good/tsconfig.app.json": `{"extends":"./gone.json","compilerOptions":{"composite":true},"include":["src"]}`}, "", "good/src/a.ts", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{}
			maps.Copy(files, base)
			maps.Copy(files, c.more)
			f := tscServer.open(t, files)
			if c.link != "" {
				os.MkdirAll(filepath.Join(f.root, "node_modules/@m"), 0o755)
				if err := os.Symlink("../../"+c.link, filepath.Join(f.root, "node_modules/@m/conf")); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			f.m.Viewed(c.file)
			f.settle(t, TypeScript, time.Minute)
			waitFor(t, 5*time.Second, "the broken one to be told of", func() bool { return f.m.FolderProblems(ctx, TypeScript).File == CoverPartial })
			time.Sleep(300 * time.Millisecond)
			a := f.m.Problems(ctx, c.file)
			if says := strings.Contains(a.FileReason, "검사 옵션"); a.State != CheckDone || says != c.says || (a.File == CoverPartial) != c.says {
				t.Errorf("%s", brief(a))
			}
		})
	}
}

// A library with a broken tsconfig of its own takes nothing away from what is
// asked in the folder's files, only from what is asked in the library's. A
// tsconfig above the folder is the folder's own.
func TestTSConfigOfLibrary(t *testing.T) {
	const lib = "node_modules/lib/src/i.ts"
	f := tscServer.open(t, map[string]string{
		"package.json": `{"name":"m","dependencies":{"lib":"1"}}`, "tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`,
		"src/a.ts": "import { b } from \"lib\";\nexport const x = b(1);\nexport const y = x + x;\n", "src/c.ts": "import { x } from \"./a\";\nexport const z = x;\n",
		"node_modules/lib/package.json":  `{"name":"lib","version":"1.0.0","types":"./src/i.ts","main":"./src/i.ts"}`,
		"node_modules/lib/tsconfig.json": `{"extends":"../../nowhere.json","include":["src"]}`,
		lib:                              "export function b(n: number) { return n; }\n"})
	ctx := context.Background()
	f.m.Viewed("src/a.ts")
	f.settle(t, TypeScript, time.Minute)
	f.m.Viewed(lib)
	const why = "node_modules/lib/tsconfig.json이 이어받는 설정 파일이 없어"
	waitFor(t, 10*time.Second, "the library's reason", func() bool {
		a := f.m.References(ctx, lib, f.posOf(t, lib, "b(n", 0))
		return a.State == AnswerProvisional && strings.Contains(a.Reason, why)
	})
	if a := f.m.Problems(ctx, lib); a.File != CoverPartial || !strings.Contains(a.FileReason, why) {
		t.Errorf("errors in the library: %s", brief(a))
	}
	f.m.forget(TypeScript)
	at := f.posOf(t, "src/a.ts", "x = b", 0)
	if a := f.m.References(ctx, "src/a.ts", at); a.State != AnswerFinal || len(a.Items) != 3 {
		t.Errorf("uses: %s %q %v", a.State, a.Reason, locKeys(a))
	}
	if c := f.m.UseCounts(ctx, "src/a.ts", []Position{at}).Counts[0]; c.State != AnswerFinal || c.Count != 3 {
		t.Errorf("count: %+v", c)
	}
	if a, b := f.m.Problems(ctx, "src/a.ts"), f.m.FolderProblems(ctx, TypeScript); a.File != CoverChecked || b.File != CoverChecked {
		t.Errorf("errors: %s, folder %s", brief(a), brief(b))
	}
	if st := f.m.Status(TypeScript); st.Message != "" {
		t.Errorf("status: %q", st.Message)
	}
	f.m.Close()

	f = tscServer.open(t, map[string]string{"src/a.ts": "export const x = 1;\nexport const y = x;\n"})
	writeFiles(t, filepath.Dir(f.root), map[string]string{"tsconfig.json": `{"extends":"./nothing.json"}`})
	f.m.Viewed("src/a.ts")
	f.settle(t, TypeScript, time.Minute)
	waitFor(t, 10*time.Second, "the reason above", func() bool {
		a := f.m.References(ctx, "src/a.ts", f.posOf(t, "src/a.ts", "x = 1", 0))
		return a.State == AnswerProvisional && strings.Contains(a.Reason, "이어받는 설정 파일이 없어")
	})
}

func TestTSFollowsDisk(t *testing.T) {
	eachTS(t, func(t *testing.T, env string) {
		f := openWith(t, TypeScript, env, tsMulti(true))
		const file = "packages/core/src/index.ts"
		f.m.Viewed(file)
		f.settle(t, TypeScript, time.Minute)
		at := f.at(t, file, "function shared", 0)
		n := len(sharedUses)
		f.waitRefs(t, file, at, n, 20*time.Second)
		// a file of an open project, not open itself
		writeFiles(t, f.root, map[string]string{"packages/web/src/c.ts": "import { shared } from \"../../core/src/index\";\nshared(6);\nshared(7);\n"})
		f.waitRefs(t, file, at, n+2, 20*time.Second)
		// a file of no project
		writeFiles(t, f.root, map[string]string{"packages/core/test/u.ts": "import { shared } from \"../src/index\";\nshared(8);\n"})
		f.waitRefs(t, file, at, n+3, 20*time.Second)
		// a new project
		writeFiles(t, f.root, map[string]string{"packages/more/src/d.ts": "import { shared } from \"@core/index\";\nshared(9);\n", "packages/more/tsconfig.json": tsMulti(true)["packages/app/tsconfig.json"]})
		f.waitRefs(t, file, at, n+4, 20*time.Second)
		// the file kept open for its project goes away
		if err := os.Remove(filepath.Join(f.root, "packages/web/src/b.ts")); err != nil {
			t.Fatal(err)
		}
		f.waitRefs(t, file, at, n+3, 20*time.Second)
		if err := os.Remove(filepath.Join(f.root, "tools/tool.mjs")); err != nil {
			t.Fatal(err)
		}
		f.waitRefs(t, file, at, n+2, 20*time.Second)
	})
}

// A tsconfig that lets go of a file, which nothing else keeps in sight then.
func TestTSFollowsConfig(t *testing.T) {
	eachTS(t, func(t *testing.T, env string) {
		files := tsMulti(true)
		const more, conf, file = "packages/web/src/c.ts", "packages/web/tsconfig.json", "packages/core/src/index.ts"
		files[more] = "import { shared } from \"../../core/src/index\";\nshared(6);\n"
		f := openWith(t, TypeScript, env, files)
		f.m.Viewed(file)
		f.settle(t, TypeScript, time.Minute)
		s := f.m.Servers()[TypeScript]
		kept := func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.docs[more] != nil && s.docs[more].kept
		}
		if kept() {
			t.Fatal("the file is kept open though its project is")
		}
		at := f.at(t, file, "function shared", 0)
		f.waitRefs(t, file, at, len(sharedUses)+1, 20*time.Second)
		writeFiles(t, f.root, map[string]string{conf: strings.Replace(files[conf], `"include":["src"]`, `"include":["src/b.ts"]`, 1)})
		f.m.CheckDisk(context.Background()) // at once: vtsls watches the disk itself and may not know yet
		waitFor(t, 20*time.Second, "the file to be kept open", kept)
		f.waitRefs(t, file, at, len(sharedUses)+1, 20*time.Second)
	})
}

// A file that is in a project only because another one imports it goes on being
// seen when the import does not.
func TestTSFollowsImports(t *testing.T) {
	conf := func(roots string) string {
		return `{"compilerOptions":{` + tsOptions + `,"noEmit":true},` + roots + `}`
	}
	const core, use = "export function helper(n: number) { return n; }\n", "import { helper } from \"../src/core\";\nexport function run() { return helper(1); }\n"
	eachTS(t, func(t *testing.T, env string) {
		for _, c := range []struct {
			what  string
			files map[string]string
			then  string // of src/main.ts; "" deletes it
		}{
			{"the import is cut", map[string]string{"tsconfig.json": conf(`"include":["src"]`), "src/main.ts": "import { run } from \"../tools/run\";\nrun();\n"}, "export const nothing = 1;\n"},
			{"the file with the import is gone", map[string]string{"tsconfig.json": conf(`"include":["src"]`), "src/main.ts": "import { run } from \"../tools/run\";\nrun();\n"}, ""},
			{"the project has one entry", map[string]string{"tsconfig.json": conf(`"files":["src/main.ts"]`), "src/main.ts": "export * from \"./core\";\nexport * from \"../tools/run\";\n"}, "export * from \"./core\";\n"},
		} {
			t.Run(c.what, func(t *testing.T) {
				c.files["src/core.ts"], c.files["tools/run.ts"] = core, use
				f := openWith(t, TypeScript, env, c.files)
				var told atomic.Bool
				f.m.o.OnChanged = func(Changed) { told.Store(true) }
				ctx := context.Background()
				f.m.Viewed("src/core.ts")
				f.settle(t, TypeScript, time.Minute)
				at := f.at(t, "src/core.ts", "function helper", 0)
				f.waitRefs(t, "src/core.ts", at, 1, 20*time.Second)
				time.Sleep(500 * time.Millisecond) // the follower's first look
				if c.then == "" {
					os.Remove(filepath.Join(f.root, "src/main.ts"))
				} else {
					writeFiles(t, f.root, map[string]string{"src/main.ts": c.then})
				}
				f.m.CheckDisk(context.Background()) // at once: vtsls watches the disk itself and may not know yet
				waitFor(t, 5*time.Second, "the screen to be told", told.Load)
				for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
					a, n := f.m.References(ctx, "src/core.ts", at), f.m.UseCounts(ctx, "src/core.ts", []Position{at}).Counts[0]
					if a.State == AnswerFinal && len(a.Items) != 1 || n.State == AnswerFinal && n.Count != 1 {
						t.Fatalf("%s %v, count %+v", a.State, locKeys(a), n)
					}
				}
			})
		}
	})
}

// The outline of a file that was opened this moment, as the screen asks for it:
// with a question before its didOpen, vtsls gave an empty one for some of them.
func TestTSOutlineOfJustOpened(t *testing.T) {
	const n = 40
	files := map[string]string{"package.json": `{"name":"m"}`, "tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`, "src/a.ts": "export {};\n"}
	var body strings.Builder
	for i := range 3000 {
		body.WriteString("/** What it is for, in a few words. */ export function f" + itoa(i) + "(a: number, s: string) { return a + s.length; }\n")
	}
	for i := range n {
		files["src/b"+itoa(i)+".ts"] = body.String()
	}
	eachTS(t, func(t *testing.T, env string) {
		f := openWith(t, TypeScript, env, files)
		ctx := context.Background()
		f.m.Viewed("src/a.ts")
		f.settle(t, TypeScript, time.Minute)
		for i := range n {
			rel := "src/b" + itoa(i) + ".ts"
			go f.m.Viewed(rel)
			go f.m.Semantic(ctx, rel)
			if o := f.m.Outline(ctx, rel); o.State != AnswerFinal || len(o.Symbols) != 3000 {
				t.Errorf("%s: %s %q %d", rel, o.State, o.Reason, len(o.Symbols))
			}
		}
	})
}

// Taking back trust does not wait for a long look at the folder's projects.
func TestTSStopsWhileLooking(t *testing.T) {
	var slow atomic.Bool // the server takes its time
	started := make(chan struct{}, 1)
	was := Builtin[TypeScript]
	defer func() { Builtin[TypeScript] = was }()
	b := slices.Clone(was)
	b[0].Projects = func(ctx context.Context, s *Server, rel string) project {
		if !slow.Load() {
			return projectInfo(ctx, s, rel)
		}
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return project{}
	}
	Builtin[TypeScript] = b
	f := openWith(t, TypeScript, "CODE_READER_TEST_TSC", tsMulti(true))
	f.m.Viewed("packages/core/src/index.ts")
	f.settle(t, TypeScript, time.Minute)
	pid := f.pid(TypeScript)
	slow.Store(true)
	writeFiles(t, f.root, map[string]string{"packages/web/tsconfig.json": "{}"})
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the change was not looked at")
	}
	start := time.Now()
	if err := f.m.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 3*time.Second || len(groupMembers(pid)) != 0 {
		t.Errorf("stopping took %v; left: %q", took, groupMembers(pid))
	}
}

// slowProjects has tsc take its time to say which project a file is in, as long as
// what is returned is set, and counts the questions.
func slowProjects(t *testing.T, each time.Duration) (slow *atomic.Bool, asked *atomic.Int64) {
	slow, asked = new(atomic.Bool), new(atomic.Int64)
	was := Builtin[TypeScript]
	t.Cleanup(func() { Builtin[TypeScript] = was })
	b := slices.Clone(was)
	b[0].Projects = func(ctx context.Context, s *Server, rel string) project {
		asked.Add(1)
		if slow.Load() {
			select {
			case <-ctx.Done():
			case <-time.After(each):
			}
		}
		return projectInfo(ctx, s, rel)
	}
	Builtin[TypeScript] = b
	return slow, asked
}

// A long look at the projects after a change holds nothing up: the follower of the
// disk goes on, and the screen is told at once and again when it is over. No
// answer is final until then, also when more files change meanwhile.
func TestTSLongLook(t *testing.T) {
	slow, _ := slowProjects(t, 100*time.Millisecond)
	const use = "import { helper } from \"../src/core\";\nexport function run() { return helper(1); }\n"
	files := map[string]string{"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`,
		"src/core.ts": "export function helper(n: number) { return n; }\n", "src/main.ts": "import { run } from \"../tools/run\";\nrun();\n", "tools/run.ts": use}
	for i := range 12 {
		files["other/o"+itoa(i)+".ts"] = "export {};\n"
	}
	f := openWith(t, TypeScript, "CODE_READER_TEST_TSC", files)
	var told atomic.Int64
	f.m.o.OnChanged = func(Changed) { told.Add(1) }
	ctx := context.Background()
	f.m.Viewed("src/core.ts")
	f.settle(t, TypeScript, time.Minute)
	at := f.at(t, "src/core.ts", "function helper", 0)
	f.waitRefs(t, "src/core.ts", at, 1, 20*time.Second)
	time.Sleep(500 * time.Millisecond) // the follower's first look
	slow.Store(true)
	change := func(files map[string]string) {
		t.Helper()
		n, t0 := told.Load(), time.Now()
		writeFiles(t, f.root, files)
		if f.m.CheckDisk(context.Background()); time.Since(t0) > 500*time.Millisecond {
			t.Errorf("the follower waited %v", time.Since(t0))
		}
		waitFor(t, 800*time.Millisecond, "the screen to be told", func() bool { return told.Load() > n })
		a, c, y := f.m.References(ctx, "src/core.ts", at), f.m.UseCounts(ctx, "src/core.ts", []Position{at}).Counts[0], f.m.Symbols(ctx, TypeScript, "helper")
		if a.State != AnswerProvisional || a.Reason != looking || c.State != AnswerProvisional || c.Reason != looking || y.State != AnswerProvisional || y.Reason != looking {
			t.Errorf("while it looks: %s %q, count %+v, symbols %s %q", a.State, a.Reason, c, y.State, y.Reason)
		}
	}
	change(map[string]string{"src/main.ts": "export const nothing = 1;\n"}) // tools/run.ts is in no project now
	change(map[string]string{"tools/more.ts": use})
	n := told.Load()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		seen := told.Load()
		a, c := f.m.References(ctx, "src/core.ts", at), f.m.UseCounts(ctx, "src/core.ts", []Position{at}).Counts[0]
		if a.State == AnswerFinal && len(a.Items) != 2 || c.State == AnswerFinal && c.Count != 2 {
			t.Fatalf("%s %v, count %+v", a.State, locKeys(a), c)
		}
		if a.State == AnswerFinal && c.State == AnswerFinal { // the look may end between the two
			if waitFor(t, time.Second, "the screen to be told again", func() bool { return told.Load() > n }); seen > n+1 {
				t.Errorf("told %d times that it is over", seen-n)
			}
			return
		}
		if time.Now().After(end) {
			t.Fatal("no final answer")
		}
	}
}

// A file that comes while the first look goes on is not forgotten when it is over.
func TestTSChangedDuringTheFirstLook(t *testing.T) {
	slow, asked := slowProjects(t, 100*time.Millisecond)
	slow.Store(true)
	files := map[string]string{"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`,
		"src/core.ts": "export function helper(n: number) { return n; }\nhelper(1);\n"}
	for i := range 12 {
		files["other/o"+itoa(i)+".ts"] = "export {};\n"
	}
	f := openWith(t, TypeScript, "CODE_READER_TEST_TSC", files)
	f.m.Viewed("src/core.ts")
	f.m.CheckDisk(context.Background())
	waitFor(t, 10*time.Second, "the look", func() bool { return asked.Load() > 2 })
	writeFiles(t, f.root, map[string]string{"more/use.ts": "import { helper } from \"../src/core\";\nhelper(2);\n"})
	f.m.CheckDisk(context.Background())
	f.settle(t, TypeScript, time.Minute)
	if a := f.m.References(context.Background(), "src/core.ts", f.at(t, "src/core.ts", "function helper", 0)); len(a.Items) != 2 && a.State == AnswerFinal {
		t.Errorf("%s %q %v", a.State, a.Reason, locKeys(a))
	}
}

// What a tsconfig names under extends is looked for in the folder alone.
func TestBaseConfigStaysInTheFolder(t *testing.T) {
	const conf = `{"compilerOptions":{}}`
	f := newFixture(t, map[string]string{"a/tsconfig.json": conf, "a/base.json": conf, "packages/conf/base.json": conf, "node_modules/lib/tsconfig.json": conf}, true)
	base := filepath.Dir(f.root)
	writeFiles(t, base, map[string]string{"outside/base.json": conf})
	os.MkdirAll(filepath.Join(f.root, "node_modules/@m"), 0o755)
	for name, to := range map[string]string{"node_modules/@m/conf": "../../packages/conf", "node_modules/@m/out": filepath.Join(base, "outside"), "a/out.json": "../../outside/base.json"} {
		if err := os.Symlink(to, filepath.Join(f.root, name)); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{repo: f.repo}
	for name, want := range map[string][]string{
		"./base": {"a/base.json"}, "./base.json": {"a/base.json"}, f.root + "/a/base.json": {"a/base.json"}, "@m/conf/base.json": {"packages/conf/base.json"}, "@m/conf/base": {"packages/conf/base.json"},
		"lib": nil, "gone": nil, "./gone": nil, "../../outside/base.json": nil, base + "/outside/base.json": nil, "./out.json": nil, "@m/out/base.json": nil, "x/../../../../outside/base.json": nil,
	} {
		if got, ok := s.baseConfig("a", name); !ok || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v, want %v", name, got, ok, want)
		}
	}
	if _, ok := s.baseConfig("a", "@m/conf"); ok {
		t.Error("a package that says itself which file it is: known")
	}
}

// At a limit no further file is asked about, and the projects are known by then
// although the files in none of them are listed first.
func TestTSLimitEndsTheLook(t *testing.T) {
	was := maxLoose
	defer func() { maxLoose = was }()
	maxLoose = 10
	_, asked := slowProjects(t, 0)
	files := tsMulti(true)
	for i := range 200 {
		files["a/"+itoa(i%4)+"/o"+itoa(i)+".ts"] = "export {};\n"
	}
	f := openWith(t, TypeScript, "CODE_READER_TEST_TSC", files)
	const file = "packages/core/src/index.ts"
	f.m.Viewed(file)
	f.settle(t, TypeScript, time.Minute)
	if n := asked.Load(); n > 40 {
		t.Errorf("%d questions", n)
	}
	a := f.m.References(context.Background(), file, f.at(t, file, "function shared", 0))
	var in []string
	for _, k := range locKeys(a) {
		if strings.HasPrefix(k, "packages/") && !strings.Contains(k, "/test") {
			in = append(in, k)
		}
	}
	var want []string
	for _, k := range sharedUses {
		if strings.HasPrefix(k, "packages/") && !strings.Contains(k, "/test") {
			want = append(want, k)
		}
	}
	if slices.Sort(in); !slices.Equal(in, want) || a.State != AnswerProvisional || !strings.Contains(a.Reason, "10개까지만") {
		t.Errorf("%s %q %v, want %v", a.State, a.Reason, in, want)
	}
}

// Files opened to answer from do not push out those kept open for their
// projects. Control: when they may be closed, uses go missing.
func TestTSKeepsProjectsOpen(t *testing.T) {
	files := tsMulti(false)
	for i := range maxOpenDocs + 10 {
		files["packages/core/src/n"+itoa(i)+".ts"] = "export const n = 1;\n"
	}
	eachTS(t, func(t *testing.T, env string) {
		f := openWith(t, TypeScript, env, files)
		ctx := context.Background()
		const file = "packages/core/src/index.ts"
		f.m.Viewed(file)
		f.settle(t, TypeScript, time.Minute)
		at := f.at(t, file, "function shared", 0)
		openAll := func() {
			for i := range maxOpenDocs + 10 {
				f.m.Outline(ctx, "packages/core/src/n"+itoa(i)+".ts")
			}
		}
		openAll()
		s := f.m.Servers()[TypeScript]
		s.mu.Lock()
		free, all := len(s.freeDocsLocked("")), len(s.docs)
		s.mu.Unlock()
		if got := sorted(locKeys(f.m.References(ctx, file, at))); !slices.Equal(got, sharedUses) || free > maxOpenDocs || all <= free {
			t.Errorf("%d open, %d of them free; uses %v", all, free, got)
		}
		s.mu.Lock()
		for _, d := range s.docs {
			d.kept = false
		}
		s.mu.Unlock()
		openAll()
		if got := locKeys(f.m.References(ctx, file, at)); len(got) >= len(sharedUses) {
			t.Errorf("control: nothing is missing with the files closed: %v", got)
		}
	})
}

// tsc gives only the tokens whose names the client says it knows.
func TestTSTokenNames(t *testing.T) {
	was := tokenTypes
	sem := clientCapabilities["textDocument"].(map[string]any)["semanticTokens"].(map[string]any)
	defer func() { sem["tokenTypes"] = was }()
	count := func() int {
		f := openWith(t, TypeScript, "CODE_READER_TEST_TSC", tsFixture())
		f.m.Viewed("src/shape.ts")
		f.settle(t, TypeScript, time.Minute)
		var res struct{ Data []uint32 }
		s := f.m.Servers()[TypeScript]
		s.Open("src/shape.ts")
		if err := s.call(context.Background(), "textDocument/semanticTokens/full", map[string]any{"textDocument": map[string]any{"uri": s.uri("src/shape.ts")}}, &res); err != nil {
			t.Fatal(err)
		}
		return len(res.Data)
	}
	n := count()
	sem["tokenTypes"] = []string{}
	if none := count(); n == 0 || none != 0 {
		t.Errorf("%d numbers with the names, %d without", n, none)
	}
}

func TestTSComesAndGoes(t *testing.T) {
	eachTS(t, func(t *testing.T, env string) {
		f := openWith(t, TypeScript, env, tsFixture())
		comesAndGoes(t, TypeScript, tsFixture(), "src/shape.ts", f)
	})
}

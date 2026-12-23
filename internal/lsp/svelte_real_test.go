package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const svelteProgram = "CODE_READER_TEST_SVELTESERVER"

// svelteFixture is two components and a .ts file, Korean and emoji before names.
func svelteFixture() map[string]string {
	return map[string]string{
		"package.json":  `{"name":"made-up","private":true}`,
		"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`,
		"src/math.ts":   "export function add(a: number, b: number) { return a + b; }\nexport const two = add(1, 1);\nexport interface Row { id: number }\n",
		"src/Child.svelte": `<script lang="ts">
  import { add, type Row } from "./math";
  let { row }: { row: Row } = $props();
  export function focus() { return add(row.id, 1); }
</script>

<p>{add(row.id, 2)}</p>
`,
		"src/App.svelte": `<script lang="ts">
  import {
    add,
  } from "./math";
  import Child from "./Child.svelte";
  const label = "한글🦀🦀"; const sum = add(1, 2);
  function twice(n: number) { return add(n, n); }
  export async function reload() { return twice(sum); }
</script>

<h1>{label} {twice(add(3, 4))}</h1>
<button onclick={reload}>다시</button>
<Child row={{ id: 1 }} />
`,
	}
}

var addUses = []string{"src/App.svelte:11:19", "src/App.svelte:6:38", "src/App.svelte:7:37", "src/Child.svelte:4:35", "src/Child.svelte:7:4", "src/math.ts:2:19"}

func TestSvelteAnswers(t *testing.T) {
	f := openWith(t, Svelte, svelteProgram, svelteFixture())
	ctx := context.Background()
	f.m.Viewed("src/App.svelte")
	var early Answer
	waitFor(t, time.Minute, "an answer", func() bool {
		early = f.m.References(ctx, "src/App.svelte", f.posOf(t, "src/App.svelte", "add(1", 0))
		return early.State == AnswerFinal
	})
	if got := sorted(locKeys(early)); !slices.Equal(got, addUses) {
		t.Errorf("the first uses: %v, want %v", got, addUses)
	}
	dump(t, "status", f.settle(t, Svelte, time.Minute))
	for _, c := range []struct {
		what string
		ask  func(context.Context, string, Position) Answer
		file string
		at   string
		want []string
	}{
		{"definition after 한글🦀🦀", f.m.Definition, "src/App.svelte", "add(1", []string{"src/math.ts:1:16"}},
		{"definition from the markup", f.m.Definition, "src/App.svelte", "twice(add", []string{"src/App.svelte:7:11"}},
		{"definition of a component", f.m.Definition, "src/App.svelte", "Child row", nil},
		{"uses in the markup too", f.m.References, "src/App.svelte", "twice(n:", []string{"src/App.svelte:11:13", "src/App.svelte:8:42"}},
		{"uses from the markup, without the declaration", f.m.References, "src/App.svelte", "twice(add", []string{"src/App.svelte:11:13", "src/App.svelte:8:42"}},
		{"nothing in text", f.m.References, "src/App.svelte", "다시", []string{}},
	} {
		a := c.ask(ctx, c.file, f.posOf(t, c.file, c.at, 0))
		got := sorted(locKeys(a))
		t.Logf("%s: %s %v", c.what, a.State, got)
		if a.State != AnswerFinal || c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s: %s %q %v, want %v", c.what, a.State, a.Reason, got, c.want)
		}
	}
	im := f.m.Implementation(ctx, "src/Child.svelte", f.posOf(t, "src/Child.svelte", "Row }", 1))
	t.Logf("implementations: %s %q %v", im.State, im.Reason, locKeys(im))
	o := f.m.Outline(ctx, "src/App.svelte")
	names := symbolNames(o.Symbols, 0)
	t.Logf("outline: %s %v", o.State, names)
	// at the names, not at the statements: use counts and pictures ask there
	for _, want := range []string{"function twice@7:11", "function reload@8:24"} {
		if !slices.Contains(names, want) {
			t.Errorf("outline lacks %s", want)
		}
	}
	sy := f.m.Symbols(ctx, Svelte, "twice")
	t.Logf("symbols: %s %v", sy.State, symbolNames(sy.Symbols, 0))
	if sy.State != AnswerFinal || !slices.Contains(symbolNames(sy.Symbols, 0), "function twice@7:11") {
		t.Errorf("symbols: %+v", sy)
	}
	h := f.m.InlayTypes(ctx, "src/App.svelte", 1, 40)
	sem := f.m.Semantic(ctx, "src/App.svelte")
	t.Logf("types: %s %+v; semantic %s %d", h.State, h.Hints, sem.State, len(sem.Marks))
	if h.State != AnswerFinal || !slices.Contains(h.Hints, Hint{Line: 6, Col: 35, Label: "number"}) || sem.State != AnswerFinal {
		t.Errorf("overlays: %+v %s %q", h, sem.State, sem.Reason)
	}
	c := f.m.UseCounts(ctx, "src/App.svelte", []Position{f.posOf(t, "src/App.svelte", "twice(n:", 0)})
	if c.Counts[0].State != AnswerFinal || c.Counts[0].Count != 2 {
		t.Errorf("counts: %+v", c)
	}
	if m := f.m.Modules(ctx, Svelte, "src/App.svelte", SideOut); m.State != AnswerUnavailable || m.Reason != "Svelte의 모듈 그림은 아직 없습니다." {
		t.Errorf("modules: %+v", m)
	}
	if m := f.m.Types(ctx, "src/App.svelte", Position{Line: 3}, "", SideOut); m.State != AnswerUnavailable || m.Reason != "Svelte의 타입 그림은 아직 없습니다." {
		t.Errorf("types: %+v", m)
	}
	runRelCases(t, f, []relCase{
		{what: "twice callers", file: "src/App.svelte", at: "function twice", side: SideIn, want: []string{"App.svelte@src/App.svelte:1", "reload@src/App.svelte:8"}},
		{what: "reload callees", file: "src/App.svelte", at: "async function reload", side: SideOut, want: []string{"twice@src/App.svelte:7"}},
	})
}

// The screen says that a file is shown and asks for its outline in one breath,
// also when the server has long been ready.
func TestSvelteNextFile(t *testing.T) {
	f := openWith(t, Svelte, svelteProgram, svelteFixture())
	f.m.Viewed("src/App.svelte")
	f.settle(t, Svelte, time.Minute)
	f.m.Viewed("src/Child.svelte")
	if o := f.m.Outline(context.Background(), "src/Child.svelte"); o.State != AnswerFinal || len(o.Symbols) == 0 {
		t.Errorf("the outline of the next file: %s %q %v", o.State, o.Reason, symbolNames(o.Symbols, 0))
	}
}

// svelteserver answers from the project of the asked file: with two in the
// folder a use in the other one is missing, and it is said.
func TestSvelteSaysOtherProjects(t *testing.T) {
	files := svelteFixture()
	delete(files, "tsconfig.json")
	files["src/tsconfig.json"] = `{"compilerOptions":{` + tsOptions + `,"noEmit":true}}`
	files["other/tsconfig.json"] = files["src/tsconfig.json"]
	files["other/Use.svelte"] = "<script lang=\"ts\">\n  import { add } from \"../src/math\";\n  add(5, 5);\n</script>\n"
	f := openWith(t, Svelte, svelteProgram, files)
	ctx := context.Background()
	f.m.Viewed("src/App.svelte")
	f.settle(t, Svelte, time.Minute)
	a := f.m.References(ctx, "src/App.svelte", f.posOf(t, "src/App.svelte", "add(1", 0))
	t.Logf("%s %q %v", a.State, a.Reason, locKeys(a))
	if a.State != AnswerProvisional || a.Reason != "이 파일의 tsconfig 밖에 있는 곳은 빠집니다" || slices.Contains(locKeys(a), "other/Use.svelte:3:2") {
		t.Errorf("%s %q %v", a.State, a.Reason, locKeys(a))
	}
	// one project left: whole again
	for _, n := range []string{"other/tsconfig.json", "other/Use.svelte"} {
		if err := os.Remove(filepath.Join(f.root, n)); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, 20*time.Second, "a whole answer", func() bool {
		a = f.m.References(ctx, "src/App.svelte", f.posOf(t, "src/App.svelte", "add(1", 0))
		t.Logf("%s %q %v", a.State, a.Reason, locKeys(a))
		return a.State == AnswerFinal && slices.Equal(sorted(locKeys(a)), addUses)
	})
}

func TestSvelteWithoutConfig(t *testing.T) {
	files := svelteFixture()
	delete(files, "tsconfig.json")
	f := openWith(t, Svelte, svelteProgram, files)
	f.m.Viewed("src/App.svelte")
	f.settle(t, Svelte, time.Minute)
	a := f.m.References(context.Background(), "src/App.svelte", f.posOf(t, "src/App.svelte", "add(1", 0))
	if got := sorted(locKeys(a)); a.State != AnswerFinal || !slices.Equal(got, addUses) {
		t.Errorf("%s %q %v", a.State, a.Reason, got)
	}
}

func TestSvelteFollowsDisk(t *testing.T) {
	f := openWith(t, Svelte, svelteProgram, svelteFixture())
	f.m.Viewed("src/App.svelte")
	f.settle(t, Svelte, time.Minute)
	at := f.posOf(t, "src/App.svelte", "add(1", 0)
	n := len(addUses)
	f.waitRefs(t, "src/App.svelte", at, n, 20*time.Second)
	writeFiles(t, f.root, map[string]string{"src/New.svelte": "<script lang=\"ts\">\n  import { add } from \"./math\";\n  add(5, 5);\n</script>\n{add(6, 6)}\n"})
	f.waitRefs(t, "src/App.svelte", at, n+2, 20*time.Second)
	writeFiles(t, f.root, map[string]string{"src/more.ts": "import { add } from \"./math\";\nadd(7, 7);\n"})
	f.waitRefs(t, "src/App.svelte", at, n+3, 20*time.Second)
	f.m.Outline(context.Background(), "src/Child.svelte") // now it is open
	if err := os.Remove(filepath.Join(f.root, "src/Child.svelte")); err != nil {
		t.Fatal(err)
	}
	f.waitRefs(t, "src/App.svelte", at, n+1, 20*time.Second)
}

func TestSvelteComesAndGoes(t *testing.T) {
	f := openWith(t, Svelte, svelteProgram, svelteFixture())
	comesAndGoes(t, Svelte, svelteFixture(), "src/App.svelte", f)
}

// With both servers running, a name in a .ts file is given once.
func TestSymbolsOnce(t *testing.T) {
	tsc, sv := testProgram(t, "CODE_READER_TEST_TSC"), testProgram(t, svelteProgram)
	finder := ownHome(t)
	f := newFixtureWith(t, svelteFixture(), true, func(o *Options) {
		o.Finder = finder
		o.Servers = servers("typescript", tsc, "svelte", sv)
	})
	ctx := context.Background()
	f.m.Viewed("src/App.svelte")
	f.settle(t, Svelte, time.Minute)
	alone := f.m.Symbols(ctx, Svelte, "add")
	f.m.Viewed("src/math.ts")
	f.settle(t, TypeScript, time.Minute)
	both := f.m.Symbols(ctx, Svelte, "add")
	ts := f.m.Symbols(ctx, TypeScript, "add")
	t.Logf("alone %v, with tsc %v, tsc's %v", symbolNames(alone.Symbols, 0), symbolNames(both.Symbols, 0), symbolNames(ts.Symbols, 0))
	in := func(a SymbolAnswer) bool {
		return slices.ContainsFunc(a.Symbols, func(s Symbol) bool { return s.Name == "add" && s.Location.Path == "src/math.ts" })
	}
	if !in(alone) || in(both) || !in(ts) {
		t.Errorf("add of math.ts: alone %v, with tsc %v, tsc's own %v", in(alone), in(both), in(ts))
	}
}

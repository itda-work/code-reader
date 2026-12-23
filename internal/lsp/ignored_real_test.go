package lsp

import (
	"context"
	"strings"
	"testing"
	"time"
)

// madeCase is a folder with generated code, which one file uses and which uses
// helper in turn. In the texts MADE is where it is, seen from the user, and CORE
// where helper is, seen from it.
type madeCase struct {
	server       realServer
	beside, in   string // the generated file: beside the user, in a folder of its own
	files        map[string]string
	core, user   string
	before, then string // its text: then breaks the user and has one use more
	names        map[string][2]string
}

var madeCases = []madeCase{
	{server: tyServer, beside: "made.py", in: "made/one.py", core: "core.py", user: "user.py",
		files: map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n", "core.py": "def helper(n: int) -> int:\n    return n\n",
			"user.py": "from MADE import make\n\nx: int = make(1)\n"},
		before: "from core import helper\n\n\ndef make(n: int) -> int:\n    return helper(n)\n", then: "from core import helper\n\n\ndef make(n: int, m: int) -> int:\n    return helper(n) + helper(m)\n",
		names: map[string][2]string{"made.py": {"made", ""}, "made/one.py": {"made.one", ""}}},
	{server: goplsServer, beside: "use/made.go", in: "made/one.go", core: "core/core.go", user: "use/user.go",
		files: map[string]string{"go.mod": "module example.test/mine\n\ngo 1.26\n", "core/core.go": "package core\n\nfunc helper(n int) int { return n }\n\nfunc Helper(n int) int { return n }\n",
			"use/user.go": "package use\n\nMADE(1)\n"},
		before: "CORE\n\nimport \"example.test/mine/core\"\n\nfunc Make(n int) int { return core.Helper(n) }\n", then: "CORE\n\nimport \"example.test/mine/core\"\n\nfunc Make(n, m int) int { return core.Helper(n) + core.Helper(m) }\n",
		names: map[string][2]string{"use/made.go": {"var X int = Make", "package use"}, "made/one.go": {"import \"example.test/mine/made\"\n\nvar X int = made.Make", "package made"}}},
	{server: tscServer, beside: "src/made.ts", in: "src/made/one.ts", core: "src/core.ts", user: "src/user.ts", files: tsMade, before: tsMadeBefore, then: tsMadeThen, names: tsMadeNames},
	{server: vtslsServer, beside: "src/made.ts", in: "src/made/one.ts", core: "src/core.ts", user: "src/user.ts", files: tsMade, before: tsMadeBefore, then: tsMadeThen, names: tsMadeNames},
	{server: svelteServer, beside: "src/made.ts", in: "src/made/one.ts", core: "src/Core.svelte", user: "src/User.svelte",
		files: map[string]string{"package.json": tsMade["package.json"], "tsconfig.json": tsMade["tsconfig.json"], "src/core.ts": tsMade["src/core.ts"],
			"src/Core.svelte": "<script lang=\"ts\">\n  import { helper } from \"./core\";\n  helper(0);\n</script>\n",
			"src/User.svelte": "<script lang=\"ts\">\n  import { make } from \"./MADE\";\n  const x: number = make(1);\n</script>\n\n<p>{x}</p>\n"},
		before: tsMadeBefore, then: tsMadeThen, names: tsMadeNames},
	{server: rustAnalyzer, beside: "src/made.rs", in: "src/made/mod.rs", core: "src/lib.rs", user: "src/lib.rs",
		files:  map[string]string{"Cargo.toml": cargoToml, "Cargo.lock": cargoLock, "src/lib.rs": "pub mod made;\npub fn helper(n: u32) -> u32 { n }\n"},
		before: "pub fn make(n: u32) -> u32 { crate::helper(n) }\n", then: "pub fn make(n: u32, m: u32) -> u32 { crate::helper(n) + crate::helper(m) }\n"},
}

var (
	tsMade = map[string]string{"package.json": `{"name":"made-up","private":true}`, "tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`,
		"src/core.ts": "export function helper(n: number) { return n; }\n", "src/user.ts": "import { make } from \"./MADE\";\nexport const x: number = make(1);\n"}
	tsMadeNames  = map[string][2]string{"src/made.ts": {"made", "./core"}, "src/made/one.ts": {"made/one", "../core"}}
	tsMadeBefore = "import { helper } from \"CORE\";\nexport function make(n: number) { return helper(n); }\n"
	tsMadeThen   = "import { helper } from \"CORE\";\nexport function make(n: number, m: number) { return helper(n) + helper(m); }\n"
)

// Generated code that git ignores is followed as the rest is: when it changes, a
// file that uses it is found to be broken, and its uses are counted anew. The
// control is the same change in a file that git lists.
func TestIgnoredFilesAreFollowed(t *testing.T) {
	for _, tc := range madeCases {
		for _, c := range []struct{ what, made, ignore string }{
			{"control", tc.beside, ""}, {"beside listed files", tc.beside, "/" + tc.beside + "\n"}, {"in an ignored folder", tc.in, "/" + tc.in[:strings.LastIndex(tc.in, "/")] + "/\n"},
		} {
			t.Run(tc.server.what+"/"+c.what, func(t *testing.T) {
				put := func(s string) string {
					return strings.NewReplacer("MADE", tc.names[c.made][0], "CORE", tc.names[c.made][1]).Replace(s)
				}
				files := map[string]string{c.made: put(tc.before)}
				if c.ignore != "" {
					files[".gitignore"] = c.ignore
				}
				for k, v := range tc.files {
					files[k] = put(v)
				}
				f := tc.server.open(t, files)
				gitInit(t, f.root)
				ctx := context.Background()
				f.m.Viewed(tc.user)
				f.settle(t, tc.server.lang, time.Minute)
				needle, n := "helper(", 0
				if tc.server.lang == Go {
					needle = "Helper("
				}
				if tc.server.lang == Svelte {
					n = 1
				}
				at := f.posOf(t, tc.core, needle, 0)
				uses := func() int {
					f.m.UseCounts(ctx, tc.core, []Position{at}) // what is remembered goes too
					return len(f.m.References(ctx, tc.core, at).Items)
				}
				if got := uses(); got != 1+n {
					t.Fatalf("before: %d uses", got)
				}
				before := f.m.Problems(ctx, tc.user)
				if pulls := before.State == CheckDone; pulls && before.Errors != 0 {
					t.Fatalf("before: %s", brief(before))
				}
				time.Sleep(500 * time.Millisecond) // the follower's first look
				writeFiles(t, f.root, map[string]string{c.made: put(tc.then)})
				told := func(ok func() bool) bool {
					for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
						if ok() {
							return true
						}
					}
					return false
				}
				if !told(func() bool {
					return uses() == 2+n && f.m.UseCounts(ctx, tc.core, []Position{at}).Counts[0].Count == 2+n
				}) {
					a := f.m.References(ctx, tc.core, at)
					t.Errorf("uses: %s %v, count %+v", a.State, locKeys(a), f.m.UseCounts(ctx, tc.core, []Position{at}).Counts)
				}
				if before.State == CheckDone && !told(func() bool { return f.m.Problems(ctx, tc.user).Errors == 1 }) {
					t.Errorf("%s: %s", tc.user, brief(f.m.Problems(ctx, tc.user)))
				}
			})
		}
	}
}

// ty leaves out what git ignores unless it is told not to; the other servers do
// not. The errors in such files are not listed, and it is said.
func TestTyLooksAtIgnoredFiles(t *testing.T) {
	was := maxAskedFiles
	defer func() { maxAskedFiles = was }()
	const use = "from core import helper\n\na = helper(1)\n"
	f := openTy(t, map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n\n[tool.ty.src]\nexclude = [\"left_out/\"]\n", ".gitignore": "/gen_pb.py\n/build/\n/.agent/\n",
		"core.py": "def helper(n: int) -> int:\n    return n\n", "gen_pb.py": use, "build/old.py": "n: int = \"x\"\n",
		"left_out/user.py": use, "build/lib/user.py": use, ".agent/worktrees/x/user.py": use})
	gitInit(t, f.root)
	f.settle(t, Python, time.Minute)
	ctx := context.Background()
	at := f.posOf(t, "core.py", "helper", 0)
	if a := f.m.References(ctx, "core.py", at); a.State != AnswerFinal || len(a.Items) != 1 {
		t.Errorf("uses: %s %v", a.State, locKeys(a))
	} else if a.Items[0].Path != "gen_pb.py" {
		t.Errorf("uses: %v", locKeys(a))
	}
	for what, files := range map[string]int{"file by file": was, "as a whole": 0} {
		maxAskedFiles = files
		f.m.CheckNow(Python)
		a := f.m.FolderProblems(ctx, Python)
		t.Logf("%s: %s", what, brief(a))
		if a.State != CheckDone || a.Errors != 0 || len(a.Items) != 0 || files == 0 && (a.File != CoverPartial || !strings.Contains(a.FileReason, "git이 무시하는 파일")) {
			t.Errorf("%s: %s", what, brief(a))
		}
	}
}

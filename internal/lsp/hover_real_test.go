package lsp

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// What each server says of a name, and where the same name is. The comments hold
// links to files and whole paths, as anybody could write them.
func TestHoverAndHighlights(t *testing.T) {
	const evil = "[x](file:///etc/hosts) ![p](file:///etc/hosts) <file:///etc/hosts> $HOME/notes and $ROOT/src/a.txt."
	for _, c := range []struct {
		realServer
		files  map[string]string // $HOME and $ROOT are the real ones
		at     string            // "file text": its last word is asked about
		says   []string
		places []string
		same   []string // line:col-col kind
		marks  string   // where the same name is asked, "" for at
	}{
		{realServer: rustAnalyzer, files: map[string]string{"Cargo.toml": cargoToml, "Cargo.lock": cargoLock, "src/a.txt": "",
			"src/lib.rs": "pub struct Cup;\n/// Pours into a [`Cup`]. " + evil + "\npub fn pour(cup: u32) -> u32 {\n    let s = \"한글🦀🦀\"; let mut level = cup; level += 1; drop(s); level\n}\n"},
			at: "src/lib.rs pub fn pour", says: []string{"pub fn pour(cup: u32) -> u32", "Pours into a"},
			places: []string{"outside:/etc/hosts:1:0"}, marks: "src/lib.rs let mut level", same: []string{"4:30-35 write", "4:43-48 write", "4:64-69 read"}},
		{realServer: tyServer, files: map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n", "src/a.txt": "",
			"a.py": "def pour(cup: int) -> int:\n    \"\"\"Pours. " + evil + "\"\"\"\n    s = \"한글🦀🦀\"; level = cup; level += 1; print(s); return level\n"},
			at: "a.py def pour", says: []string{"def pour(cup: int) -> int", "Pours."},
			places: []string{"outside:/etc/hosts:1:0"}, marks: "a.py level", same: []string{"3:18-23 write", "3:31-36 write", "3:60-65 read"}},
		{realServer: goplsServer, files: map[string]string{"go.mod": "module example.test/a\n\ngo 1.26\n", "src/a.txt": "",
			"a.go": "package a\n\ntype Cup struct{}\n\n// Pour pours into a [Cup]. " + evil + "\n//\n// See the [notes].\n//\n// [notes]: file:///etc/passwd\nfunc Pour(cup int) int {\n\ts := \"한글🦀🦀\"; level := cup; level += 1; println(s); return level\n}\n"},
			at: "a.go func Pour", says: []string{"func Pour(cup int) int", "Pour pours into a"},
			// gopls takes the marks out of a comment, but for links with a definition
			places: []string{"a.go:3:5", "outside:/etc/passwd:1:0"}, marks: "a.go \"; level", same: []string{"11:16-21 write", "11:30-35 write", "11:61-66 read"}},
		{realServer: tscServer, files: hoverTS(evil), at: "src/a.ts function pour", says: []string{"function pour(cup: number): number", "Pours into"},
			places: []string{"src/a.ts:1:13", "outside:/etc/hosts:1:0"},
			marks:  "src/a.ts let level", same: []string{"4:26-31 write", "4:39-44 write", "4:59-64 write", "4:75-80 read"}},
		{realServer: vtslsServer, files: hoverTS(evil), at: "src/a.ts function pour", says: []string{"function pour(cup: number): number", "Pours into"},
			places: []string{"src/a.ts:1:0", "outside:/etc/hosts:1:0"},
			marks:  "src/a.ts let level", same: []string{"4:26-31 write", "4:39-44 write", "4:59-64 write", "4:75-80 read"}},
		{realServer: svelteServer, files: map[string]string{"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`, "src/a.txt": "",
			"src/A.svelte": "<script lang=\"ts\">\n  /** Pours. " + evil + " */\n  function pour(cup: number): number { return cup; }\n  const s = \"한글🦀🦀\"; let level = pour(1); level = 2;\n</script>\n<p>{s}{level}</p>\n"},
			at: "src/A.svelte function pour", says: []string{"function) pour(cup: number): number", "Pours."},
			places: []string{"outside:/etc/hosts:1:0"}, marks: "src/A.svelte let level", same: []string{"4:26-31 write", "4:43-48 write", "6:7-12 read"}},
	} {
		t.Run(c.what, func(t *testing.T) {
			f := c.open(t, c.files)
			home, _ := os.UserHomeDir()
			for rel, body := range c.files {
				c.files[rel] = strings.NewReplacer("$HOME", home, "$ROOT", f.root).Replace(body)
			}
			writeFiles(t, f.root, c.files)
			ctx := context.Background()
			file, text, _ := strings.Cut(c.at, " ")
			at := f.at(t, file, text, 0)
			f.m.Viewed(file)
			f.settle(t, c.lang, 3*time.Minute)

			s := f.m.Servers()[c.lang]
			var raw struct{ Contents any }
			if err := s.call(ctx, "textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": s.uri(file)}, "position": f.m.toLSP(file, at)}, &raw); err != nil {
				t.Fatal(err)
			}
			t.Logf("raw %q", raw.Contents)
			h := f.m.Hover(ctx, file, at)
			t.Logf("text %q", h.Text)
			if h.State != AnswerFinal || h.Lang != string(c.lang) || h.Truncated || h.Start != at || h.End.Col <= at.Col {
				t.Errorf("%+v", h)
			}
			clean(t, f, strings.Replace(h.Text, `\[x](file:///etc/hosts) !\[p](file:///etc/hosts) \<file:///etc/hosts>`, "", 1))
			for _, want := range append(c.says, "~/notes", "src/a") {
				if !strings.Contains(h.Text, want) {
					t.Errorf("%q is not in %q", want, h.Text)
				}
			}
			got := locKeys(Answer{Items: h.Places})
			if !slices.Equal(got, c.places) {
				t.Errorf("places %q, want %q", got, c.places)
			}
			for _, p := range h.Places {
				if p.Source != nil {
					t.Errorf("a link opened %+v", p)
				}
			}
			if f.canRead("/etc/hosts") {
				t.Error("a link in a comment opened a file")
			}
			for i := range c.places {
				if !strings.Contains(h.Text, "](place:"+itoa(i)+")") && !strings.Contains(h.Text, "]: place:"+itoa(i)) {
					t.Errorf("place:%d is not in %q", i, h.Text)
				}
			}

			if c.marks != "" {
				file, text, _ = strings.Cut(c.marks, " ")
				at = f.at(t, file, text, 0)
			}
			g := f.m.Highlights(ctx, file, at)
			var same []string
			for _, x := range g.Items {
				same = append(same, itoa(x.Start.Line)+":"+itoa(x.Start.Col)+"-"+itoa(x.End.Col)+" "+x.Kind)
			}
			now, _ := f.repo.Read(file)
			if g.State != AnswerFinal || !slices.Equal(same, c.same) || g.Hash != now.Hash {
				t.Errorf("same names %s %q, want %q", g.State, same, c.same)
			}
			// a place with no name
			if h := f.m.Hover(ctx, file, Position{Line: 9999, Col: 0}); h.State != AnswerFinal && h.State != AnswerUnavailable || h.Text != "" {
				t.Errorf("past the end: %+v", h)
			}
		})
	}
}

func hoverTS(evil string) map[string]string {
	return map[string]string{"tsconfig.json": `{"compilerOptions":{` + tsOptions + `,"noEmit":true},"include":["src"]}`, "src/a.txt": "",
		"src/a.ts": "export class Cup {}\n/** Pours into {@link Cup}. " + evil + " */\nexport function pour(cup: number): number {\n  const s = \"한글🦀🦀\"; let level = cup; level += 1; void s; level++; return level;\n}\n"}
}

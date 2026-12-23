package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every shape of a link to a file, and what is left of it for the screen.
func TestPlaceLinks(t *testing.T) {
	f := newFixture(t, map[string]string{"src/a b.rs": "\n\n\nfn x() {}\n", "src/(p).rs": "\n", "src/a.rs": "\n"}, false)
	in := func(rel, frag string) string { return fileURI(filepath.Join(f.root, rel)) + frag }
	raw := filepath.Join(f.root, "src/a.rs")
	for _, c := range []struct {
		text, want string
		places     []string
	}{
		{"nothing, [a page](https://example.test/a#1,2) and `[i]`", "nothing, [a page](https://example.test/a#1,2) and `[i]`", nil},
		{"[x](" + in("src/a.rs", "#4,3") + ") [y](" + in("src/a.rs", "#4,3") + ")", "[x](place:0) [y](place:0)", []string{"src/a.rs:4:2"}},
		{"[x](" + in("src/a b.rs", "#4,3-5,6") + ").", "[x](place:0).", []string{"src/a b.rs:4:2-5:5"}},
		{"[x](" + in("src/a.rs", "#L4%2C3") + ")", "[x](place:0)", []string{"src/a.rs:4:2"}},
		{"[x](" + in("src/a.rs", "#L4") + ")", "[x](place:0)", []string{"src/a.rs:4:0"}},
		{"[x](" + in("src/a.rs", "#made-up") + ")", "[x](place:0)", []string{"src/a.rs:1:0"}},
		{"[x](" + in("src/a.rs", "") + " \"a title\")", "[x](place:0 \"a title\")", []string{"src/a.rs:1:0"}},
		{"[x](<file://" + f.root + "/src/a b.rs>)", "[x](place:0)", []string{"src/a b.rs:1:0"}},
		{"[x](file://" + f.root + "/src/(p).rs) after", "[x](place:0) after", []string{"src/(p).rs:1:0"}},
		{"[x](file://" + f.root + `/src/\(p\).rs)`, "[x](place:0)", []string{"src/(p).rs:1:0"}},
		{"see [`x`][1]\n\n[1]: " + in("src/a.rs", "#4,1") + "\n", "see [`x`][1]\n\n[1]: place:0\n", []string{"src/a.rs:4:0"}},
		{"see <" + in("src/a.rs", "") + ">", "see [a\\.rs](place:0)", []string{"src/a.rs:1:0"}},
		{"[x](" + raw + ") [z](FILE://" + raw + ")", "[x](place:0) [z](place:1)", []string{"src/a.rs:1:0", "src/a.rs:1:0"}},
		{"[x](file:///nonexistent/lib.rs#9,1)", "[x](place:0)", []string{"outside:/nonexistent/lib.rs:9:0"}},
		{"![x](file:///etc/hosts) ![y](https://example.test/a.png)", "![x](hosts) ![y](https://example.test/a.png)", nil},
		{"[![x](file:///etc/hosts)](" + in("src/a.rs", "") + ")", "[![x](hosts)](place:0)", []string{"src/a.rs:1:0"}},
		// escaped (gopls does it to a comment's own marks): letters, not links
		{`\[x](file:///a) !\[y](file:///a) \<file:///a> \\[z](file:///b)`, `\[x](file:///a) !\[y](file:///a) \<file:///a> \\[z](place:0)`, []string{"outside:/b:1:0"}},
		{`[a \[b\] \[c](file:///b) \![d](file:///b)`, `[a \[b\] \[c](place:0) \![d](place:0)`, []string{"outside:/b:1:0"}},
		{`[a [b] c](file:///b) ![a [b]](file:///b/p.png)`, `[a [b] c](place:0) ![a [b]](p.png)`, []string{"outside:/b:1:0"}},
		// written in a comment to look like one of ours
		{"[x](place:0) [y](" + in("src/a.rs", "") + ")", "[x](place:) [y](place:0)", []string{"src/a.rs:1:0"}},
		{"[x](file://%zz) [y](file:)", "[x](place:) [y](place:)", nil},
		// code stays as it is written
		{"```rust\n// [x](file:///etc/hosts)\n```\n[y](file:///etc/hosts)", "```rust\n// [x](file:///etc/hosts)\n```\n[y](place:0)", []string{"outside:/etc/hosts:1:0"}},
		{"~~~~\n```\n[x](file:///a)\n~~~\n~~~~\n[y](file:///b)", "~~~~\n```\n[x](file:///a)\n~~~\n~~~~\n[y](place:0)", []string{"outside:/b:1:0"}},
	} {
		got, places := f.m.placeLinks(c.text)
		var at []string
		for _, p := range places {
			k := locKeys(Answer{Items: []Location{p}})[0]
			if p.End != p.Start {
				k += "-" + itoa(p.End.Line) + ":" + itoa(p.End.Col)
			}
			at = append(at, k)
			if p.Source != nil || p.Preview != "" {
				t.Errorf("%s: opened by a link: %+v", c.text, p)
			}
		}
		if got != c.want || !slices.Equal(at, c.places) {
			t.Errorf("%q\n got %q %q\nwant %q %q", c.text, got, at, c.want, c.places)
		}
	}
	many, places := f.m.placeLinks(strings.Repeat("[x](file:///n) ", 3) + strings.Join(func() (l []string) {
		for i := range maxLinks + 5 {
			l = append(l, "[x](file:///n"+itoa(i)+")")
		}
		return
	}(), " "))
	if len(places) != maxLinks || strings.Contains(many, "file:") {
		t.Errorf("%d places", len(places))
	}
}

// A path in the letters of a text says as little as the screen does elsewhere.
func TestHidePaths(t *testing.T) {
	home := filepath.Join(t.TempDir(), "me.of_here")
	writeFiles(t, home, map[string]string{".keep": ""})
	t.Setenv("HOME", home)
	f := newFixture(t, map[string]string{"src/a.ts": "\n"}, false)
	esc := strings.NewReplacer(".", `\.`, "_", `\_`, "-", `\-`).Replace
	for _, c := range [][2]string{
		{`module "` + f.root + `/src/a"`, `module "src/a"`},
		{"in " + esc(f.root) + "/src/a", "in src/a"},
		{f.root + "/", f.root + "/"},
		{f.root + "-too/a", f.root + "-too/a"},
		{"/x" + f.root + "/a", "/x" + f.root + "/a"},
		{"at " + home + "/notes.txt.", "at ~/notes.txt."},
		{"at " + esc(home) + "/x and " + home, "at ~/x and ~"},
		{"the home " + home + ".", "the home ~."},
		{home + "-too " + home + "2 " + home + ".bak", home + "-too " + home + "2 " + home + ".bak"},
		{"file://" + strings.ReplaceAll(home, "_", "%5F") + "/x", "file://~/x"},
	} {
		if got := f.m.hidePaths(c[0]); got != c[1] {
			t.Errorf("%q\n got %q\nwant %q", c[0], got, c[1])
		}
	}
	// the home may be reached by a link; servers answer with the real path
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(home)
	t.Setenv("HOME", link)
	if got := f.m.hidePaths(link + "/a " + real + "/b"); got != "~/a ~/b" {
		t.Errorf("%q", got)
	}
}

func TestHoverShapes(t *testing.T) {
	for raw, want := range map[string]string{
		`null`:                              "",
		`"plain *md*"`:                      "plain *md*",
		`{"kind":"markdown","value":"# a"}`: "# a",
		`{"kind":"plaintext","value":"a_b_ <c>"}`:                              "```text\na_b_ <c>\n```",
		`{"language":"go","value":"func f()"}`:                                 "```go\nfunc f()\n```",
		`{"language":"md","value":"` + "```\\nx\\n```" + `"}`:                  "````md\n```\nx\n```\n````",
		`["one",{"language":"ts","value":"let x"},"",{"kind":"","value":"t"}]`: "one\n\n```ts\nlet x\n```\n\n```text\nt\n```",
		`7`: "",
	} {
		if got := hoverText(json.RawMessage(raw)); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	for _, c := range []struct {
		in   string
		n    int
		want string
		cut  bool
	}{{"abc", 3, "abc", false}, {"abcd", 3, "abc", true}, {"a🦀b", 3, "a🦀", true}, {"a🦀b", 2, "a", true}, {"0123456789\nab", 12, "0123456789\n", true}, {"0\n23456789ab", 11, "0\n23456789a", true}} {
		if got, cut := cutText(c.in, c.n); got != c.want || cut != c.cut {
			t.Errorf("%q to %d: %q %v", c.in, c.n, got, cut)
		}
	}
}

// Both questions wait for a ready server, and never ask one that is not.
func TestHoverWaits(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	ctx, at := context.Background(), Position{Line: 1, Col: 3}
	answers := map[string]any{
		"textDocument/hover": map[string]any{"contents": map[string]any{"kind": "markdown", "value": "wrong while it loads"}, "range": toldAt("/x", 0, 3, 7)["range"]},
		"textDocument/documentHighlight": []any{
			map[string]any{"range": toldAt("/x", 2, 1, 5)["range"], "kind": 1},
			map[string]any{"range": toldAt("/x", 0, 3, 7)["range"]},
			map[string]any{"range": toldAt("/x", 0, 3, 7)["range"], "kind": 3},
			map[string]any{"range": toldAt("/x", 1, 3, 7)["range"], "kind": 2},
		}}
	f.say(t, toldScript{Busy: true, Answers: answers})
	f.m.Viewed("x.rs")
	waitFor(t, 10*time.Second, "indexing", func() bool { return f.m.Status(Rust).State == StateIndexing })
	h, g := f.m.Hover(ctx, "x.rs", at), f.m.Highlights(ctx, "x.rs", at)
	if h.State != AnswerCounting || h.Text != "" || h.Places == nil || g.State != AnswerCounting || g.Items == nil || len(g.Items) != 0 {
		t.Errorf("while it loads: %+v %+v", h, g)
	}
	if l := readLog(f.log); strings.Contains(l, "textDocument/hover") || strings.Contains(l, "textDocument/documentHighlight") {
		t.Errorf("asked while it loads: %s", l)
	}
	f.say(t, toldScript{Answers: answers})
	f.m.Servers()[Rust].conn.Notify("test/ready", nil)
	f.settle(t, Rust, 10*time.Second)
	h, g = f.m.Hover(ctx, "x.rs", at), f.m.Highlights(ctx, "x.rs", at)
	if h.State != AnswerFinal || h.Text != "wrong while it loads" || h.Lang != "rust" || h.Start != at || h.End != (Position{Line: 1, Col: 7}) {
		t.Errorf("%+v", h)
	}
	file, _ := f.repo.Read("x.rs")
	want := []Highlight{{at, Position{1, 7}, "write"}, {Position{2, 3}, Position{2, 7}, "read"}, {Position{3, 1}, Position{3, 5}, "text"}}
	if g.State != AnswerFinal || g.Hash != file.Hash || !slices.Equal(g.Items, want) || g.Truncated {
		t.Errorf("%+v", g)
	}

	// nothing there is an answer, and an answer too long says so
	f.say(t, toldScript{})
	if h, g := f.m.Hover(ctx, "x.rs", at), f.m.Highlights(ctx, "x.rs", at); h.State != AnswerFinal || h.Text != "" || h.Places == nil || g.State != AnswerFinal || len(g.Items) != 0 || g.Items == nil {
		t.Errorf("nothing: %+v %+v", h, g)
	}
	var many []any
	for i := range maxHighlights + 1 {
		many = append(many, map[string]any{"range": toldAt("/x", maxHighlights-i, 0, 1)["range"]})
	}
	f.say(t, toldScript{Answers: map[string]any{"textDocument/hover": map[string]any{"contents": strings.Repeat("🦀", maxHover)}, "textDocument/documentHighlight": many}})
	h, g = f.m.Hover(ctx, "x.rs", at), f.m.Highlights(ctx, "x.rs", at)
	if !h.Truncated || utf16Len(h.Text) != maxHover || !g.Truncated || len(g.Items) != maxHighlights || g.Items[0].Start.Line != 1 {
		t.Errorf("too long: %v %d %v %d", h.Truncated, utf16Len(h.Text), g.Truncated, len(g.Items))
	}
}

// The places are for the content that they name, though the file changes while
// the server thinks.
func TestHighlightsFollowTheFile(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	gate := filepath.Join(t.TempDir(), "go")
	f.say(t, toldScript{})
	f.m.Viewed("x.rs")
	f.settle(t, Rust, 10*time.Second)
	f.say(t, toldScript{Wait: gate})
	done := make(chan HighlightAnswer)
	go func() { done <- f.m.Highlights(context.Background(), "x.rs", Position{Line: 1, Col: 3}) }()
	waitFor(t, 5*time.Second, "the question", func() bool { return strings.Contains(readLog(f.log), "textDocument/documentHighlight") })
	writeFiles(t, f.root, map[string]string{"x.rs": "// new\nfn main() {}\n"})
	now, _ := f.repo.Read("x.rs")
	f.m.Servers()[Rust].Open("x.rs")
	writeFiles(t, filepath.Dir(gate), map[string]string{"go": "\n"})
	g := <-done
	if g.State != AnswerFinal || g.Hash != now.Hash {
		t.Errorf("%+v, want the hash %s", g, now.Hash)
	}
	if n := strings.Count(readLog(f.log), "textDocument/documentHighlight"); n != 2 {
		t.Errorf("asked %d times", n)
	}
}

// A server that does not answer costs the reader a moment, and no more.
func TestHoverGivesUp(t *testing.T) {
	f := toldFake(t, map[string]string{"x.rs": "fn main() {}\n"})
	f.say(t, toldScript{})
	f.m.Viewed("x.rs")
	f.settle(t, Rust, 10*time.Second)
	f.say(t, toldScript{Wait: filepath.Join(t.TempDir(), "never")})
	t0 := time.Now()
	h := f.m.Hover(context.Background(), "x.rs", Position{Line: 1, Col: 3})
	if d := time.Since(t0); h.State != AnswerUnavailable || !strings.Contains(h.Reason, "초 안에") || d > atOnce+2*time.Second {
		t.Errorf("%+v after %v", h, d)
	}
}

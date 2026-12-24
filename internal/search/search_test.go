package search

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/repo"
)

func write(t testing.TB, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func open(t testing.TB, root string) *repo.Repo {
	t.Helper()
	r, err := repo.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func run(t testing.TB, r *repo.Repo, o Options) ([]Match, Summary) {
	t.Helper()
	var mu sync.Mutex
	var all []Match
	sum, err := Run(context.Background(), r, o, func(ms []Match) {
		mu.Lock()
		all = append(all, ms...)
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(all, func(a, b Match) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		if a.Start.Line != b.Start.Line {
			return a.Start.Line - b.Start.Line
		}
		return a.Start.Col - b.Start.Col
	})
	return all, sum
}

func keys(ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, fmt.Sprintf("%s:%d:%d-%d:%d", m.Path, m.Start.Line, m.Start.Col, m.End.Line, m.End.Col))
	}
	return out
}

// The three options, on a folder that is not a git repository (walked).
func TestOptions(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"a.rs": "fn helper() {}\nfn helpers() { Helper; }\nlet x = helper_x + helper;\n",
		"b.py": "HELPER = 1\n",
	})
	r := open(t, root)
	cases := []struct {
		name string
		o    Options
		want []string
	}{
		{"default: any case", Options{Query: "helper"}, []string{"a.rs:1:3-1:9", "a.rs:2:3-2:9", "a.rs:2:15-2:21", "a.rs:3:8-3:14", "a.rs:3:19-3:25", "b.py:1:0-1:6"}},
		{"case sensitive", Options{Query: "helper", CaseSensitive: true}, []string{"a.rs:1:3-1:9", "a.rs:2:3-2:9", "a.rs:3:8-3:14", "a.rs:3:19-3:25"}},
		{"whole word", Options{Query: "helper", CaseSensitive: true, Word: true}, []string{"a.rs:1:3-1:9", "a.rs:3:19-3:25"}},
		{"regexp", Options{Query: `help\w+s\b`, Regexp: true}, []string{"a.rs:2:3-2:10"}},
		{"regexp across lines", Options{Query: `\{\}\nfn`, Regexp: true}, []string{"a.rs:1:12-2:2"}},
		{"literal is not a pattern", Options{Query: "x +"}, []string{"a.rs:3:15-3:18"}},
	}
	for _, c := range cases {
		got, _ := run(t, r, c.o)
		if !slices.Equal(keys(got), c.want) {
			t.Errorf("%s: %v, want %v", c.name, keys(got), c.want)
		}
	}
	if _, err := Compile(Options{Query: "(", Regexp: true}); err == nil {
		t.Error("an invalid pattern compiled")
	}
	if _, err := Compile(Options{}); err != ErrEmpty {
		t.Errorf("empty query: %v", err)
	}
}

// Columns count UTF-16 units, as the screen does: Korean is one unit, an
// emoji two. Whole words know Korean letters.
func TestKoreanAndEmoji(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"k.rs": "let s = \"한글🦀🦀\"; helper(); // 도움말helper\n"})
	r := open(t, root)
	got, _ := run(t, r, Options{Query: "helper", CaseSensitive: true})
	// "let s = \"" is 9, 한글 2, two crabs 4, "\"; " 3: 18; then
	// "helper(); // " 13 and 도움말 3: 34
	if want := []string{"k.rs:1:18-1:24", "k.rs:1:34-1:40"}; !slices.Equal(keys(got), want) {
		t.Errorf("columns %v, want %v", keys(got), want)
	}
	got, _ = run(t, r, Options{Query: "helper", CaseSensitive: true, Word: true})
	if want := []string{"k.rs:1:18-1:24"}; !slices.Equal(keys(got), want) {
		t.Errorf("whole word next to Korean %v, want %v", keys(got), want)
	}
	got, _ = run(t, r, Options{Query: "한글🦀", CaseSensitive: true})
	if want := []string{"k.rs:1:9-1:13"}; !slices.Equal(keys(got), want) {
		t.Errorf("Korean and emoji query %v, want %v", keys(got), want)
	}
	if got[0].Preview != "let s = \"한글🦀🦀\"; helper(); // 도움말helper" {
		t.Errorf("preview %q", got[0].Preview)
	}
}

// The limit stops the search and says there are more; one file over the
// limit too.
func TestLimit(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"one.txt": strings.Repeat("needle\n", 30)}
	for i := range 20 {
		files[fmt.Sprintf("f%02d.txt", i)] = "a needle here\n"
	}
	write(t, root, files)
	r := open(t, root)
	got, sum := run(t, r, Options{Query: "needle", Max: 10})
	if len(got) != 10 || !sum.More || sum.Matches != 10 {
		t.Errorf("limit 10: %d matches, more=%v, summary %+v", len(got), sum.More, sum)
	}
	// 50 in all
	got, sum = run(t, r, Options{Query: "needle", Max: 49})
	if len(got) != 49 || !sum.More {
		t.Errorf("limit 49 of 50: %d, more=%v", len(got), sum.More)
	}
	got, sum = run(t, r, Options{Query: "needle", Max: 50})
	if len(got) != 50 || sum.More {
		t.Errorf("limit 50 of 50: %d, more=%v", len(got), sum.More)
	}
	// a single file holding more than the limit
	root2 := t.TempDir()
	write(t, root2, map[string]string{"one.txt": strings.Repeat("needle\n", 30)})
	got, sum = run(t, open(t, root2), Options{Query: "needle", Max: 30})
	if len(got) != 30 || sum.More {
		t.Errorf("exactly the limit in one file: %d more=%v", len(got), sum.More)
	}
	got, sum = run(t, open(t, root2), Options{Query: "needle", Max: 29})
	if len(got) != 29 || !sum.More {
		t.Errorf("one file over the limit: %d more=%v", len(got), sum.More)
	}
}

// Binary files and files over the size limit are skipped.
func TestSkipsBinaryAndLarge(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"text.txt":   "needle\n",
		"binary.bin": "needle\x00needle\n",
		"large.txt":  "needle\n" + strings.Repeat("x", repo.MaxTextSize),
	})
	r := open(t, root)
	got, sum := run(t, r, Options{Query: "needle"})
	if want := []string{"text.txt:1:0-1:6"}; !slices.Equal(keys(got), want) {
		t.Errorf("matches %v, want only the text file", keys(got))
	}
	if sum.Searched != 1 || sum.Skipped != 2 || sum.Files != 3 {
		t.Errorf("summary %+v", sum)
	}
	// positive control: the bytes are there for anyone who reads the files directly
	for _, n := range []string{"binary.bin", "large.txt"} {
		b, _ := os.ReadFile(filepath.Join(root, n))
		if !strings.Contains(string(b), "needle") {
			t.Fatalf("control: %s has no needle", n)
		}
	}
}

// Test 6: a link in the folder that leads to a file outside it. Following the
// link, as a search that reads paths directly would, finds the word that is
// only in the outside file (positive control). The core's search does not.
func TestLinkOutsideIsNotRead(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	write(t, root, map[string]string{"inside.txt": "nothing here\n"})
	write(t, base, map[string]string{"outside/secret.txt": "zebracorn-only-outside\n"})
	if err := os.Symlink(filepath.Join(base, "outside", "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "outside"), filepath.Join(root, "dirlink")); err != nil {
		t.Fatal(err)
	}
	r := open(t, root)
	l, err := r.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// positive control: read every listed name by plain path, following links
	naive := 0
	for _, rel := range l.Files {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err == nil && strings.Contains(string(b), "zebracorn") {
			naive++
		}
	}
	t.Logf("listing %v; following links finds the word in %d file(s)", l.Files, naive)
	if naive == 0 {
		t.Fatal("control: following the link did not find the word; the test shows nothing")
	}
	got, sum := run(t, r, Options{Query: "zebracorn"})
	if len(got) != 0 {
		t.Errorf("the core's search read outside the folder: %v", keys(got))
	}
	if sum.Skipped == 0 {
		t.Errorf("the link was not skipped: %+v", sum)
	}
}

// One 3.9 MB line (a minified bundle) with a common word: the work and the
// memory stay in proportion to the file. Before the fix the same input took
// 5.7 s and allocated 22 GB (.scratch/longline-163441, the positive control;
// the numbers are in the report).
func TestLongLineCost(t *testing.T) {
	unit := "function a(b){return b+1};"
	one := strings.Repeat(unit, 3_900_000/len(unit))
	for _, q := range []string{"function", "e"} {
		re, _ := Compile(Options{Query: q})
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		t0 := time.Now()
		got := FindIn(re, false, "x", one, DefaultMax+1)
		d := time.Since(t0)
		runtime.ReadMemStats(&m1)
		alloc := m1.TotalAlloc - m0.TotalAlloc
		t.Logf("one line %d bytes, %q: %d matches, %v, allocated %.1f MiB", len(one), q, len(got), d, float64(alloc)/1048576)
		if len(got) != DefaultMax+1 {
			t.Errorf("%q: %d matches", q, len(got))
		}
		if alloc > uint64(2*len(one)) {
			t.Errorf("%q: allocated %d bytes for a %d-byte file", q, alloc, len(one))
		}
		for _, m := range got[:3] {
			if utf16Len(m.Preview) > PreviewMax+2 {
				t.Errorf("preview of %d units", utf16Len(m.Preview))
			}
		}
	}
}

// A match in the middle of a long line: the preview shows the piece around
// it, cut with "…" on both sides, and says where the piece starts; the
// column is the line's real column. The hash is the whole line's.
func TestPreviewLeavesPicturesWhole(t *testing.T) {
	for _, one := range []string{"👩\u200d💻", "می\u200cخواهم ", "👍🏽", "1\ufe0f\u20e3"} {
		for i := range 12 {
			line := strings.Repeat("a", i) + strings.Repeat(one, 200) + "needle" + strings.Repeat("b", i) + strings.Repeat(one, 200)
			re, _ := Compile(Options{Query: "needle"})
			m := FindIn(re, false, "x", line, 0)[0]
			p := strings.TrimSuffix(strings.TrimPrefix(m.Preview, "…"), "…")
			u := utf16.Encode([]rune(line))
			if want := string(utf16.Decode(u[m.PreviewCol : m.PreviewCol+utf16Len(p)])); want != p {
				t.Fatalf("%q %d: %q is not at %d", one, i, p, m.PreviewCol)
			}
			at := strings.Index(line, p)
			if joined(line, at) || joined(line, at+len(p)) {
				t.Errorf("%q %d: cut in the middle: %q", one, i, m.Preview)
			}
			if before := m.Start.Col - m.PreviewCol; before < PreviewBefore || utf16Len(p) > PreviewMax || !strings.Contains(p, "needle") {
				t.Errorf("%q %d: %d before the match, %d in all", one, i, before, utf16Len(p))
			}
		}
	}
	// nothing but joiners: the cut is where it was, or a little before
	line := strings.Repeat("\u200d", 1000) + "needle" + strings.Repeat("\u200d", 1000)
	re, _ := Compile(Options{Query: "needle"})
	if m := FindIn(re, false, "x", line, 0)[0]; !strings.Contains(m.Preview, "needle") || utf16Len(m.Preview) > PreviewMax+2 || m.Start.Col-m.PreviewCol != PreviewBefore+joinMax {
		t.Errorf("%d before the match in %q", m.Start.Col-m.PreviewCol, m.Preview)
	}
}

func TestLongLinePreview(t *testing.T) {
	left := strings.Repeat("가a", 3000)  // 6000 UTF-16 units
	right := strings.Repeat("🦀b", 2000) // 6000 units
	line := left + "needle" + right
	content := "first\n" + line + "\r\nlast\n"
	re, _ := Compile(Options{Query: "needle"})
	got := FindIn(re, false, "x", content, 0)
	if len(got) != 1 {
		t.Fatalf("%d matches", len(got))
	}
	m := got[0]
	if m.Start != (Pos{2, 6000}) || m.End != (Pos{2, 6006}) {
		t.Errorf("position %+v %+v", m.Start, m.End)
	}
	if !strings.HasPrefix(m.Preview, "…") || !strings.HasSuffix(m.Preview, "…") || !strings.Contains(m.Preview, "needle") {
		t.Errorf("preview %q", m.Preview)
	}
	// the piece read from the line at PreviewCol is the preview without its ellipses
	piece := strings.TrimSuffix(strings.TrimPrefix(m.Preview, "…"), "…")
	u := utf16.Encode([]rune(line))
	if want := string(utf16.Decode(u[m.PreviewCol : m.PreviewCol+utf16Len(piece)])); want != piece {
		t.Errorf("piece at %d: %q != %q", m.PreviewCol, piece, want)
	}
	if m.Start.Col-m.PreviewCol != PreviewBefore {
		t.Errorf("%d before the match, want %d", m.Start.Col-m.PreviewCol, PreviewBefore)
	}
	if m.LineHash != fnv32a(line) {
		t.Errorf("hash is not the whole line's (CR left out)")
	}
	// the same vectors as frontend/src/lib/inlays.test.ts
	if fnv32a("") != 2166136261 || fnv32a("a") != 0xe40c292c || fnv32a("foobar") != 0xbf9cf968 || fnv32a("한글") != fnv32aBytes([]byte("한글")) {
		t.Errorf("fnv32a vectors")
	}
	// a short line: the whole line, no ellipsis, column 0
	got = FindIn(re, false, "x", "  a needle here\n", 0)
	if got[0].Preview != "  a needle here" || got[0].PreviewCol != 0 {
		t.Errorf("short line %+v", got[0])
	}
	// the cut never splits an emoji: a match right after many crabs
	got = FindIn(re, false, "x", strings.Repeat("🦀", 500)+"needle", 0)
	if !utf8.ValidString(got[0].Preview) || strings.ContainsRune(got[0].Preview, utf8.RuneError) {
		t.Errorf("split rune in %q", got[0].Preview)
	}
	if got[0].Start.Col != 1000 || got[0].Start.Col-got[0].PreviewCol != 2*PreviewBefore {
		t.Errorf("emoji columns %+v col %d", got[0].Start, got[0].PreviewCol)
	}
}

func fnv32aBytes(b []byte) uint32 {
	h := fnv.New32a()
	h.Write(b)
	return h.Sum32()
}

// Results come in the listing's order, every time. The first file is the
// largest, so with readers side by side the later files are read first.
func TestOrder(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"a/0-big.txt": strings.Repeat("hay hay hay\n", 200000) + "needle\n"}
	for i := range 40 {
		files[fmt.Sprintf("b/%02d.txt", i)] = "needle\n"
	}
	write(t, root, files)
	r := open(t, root)
	l, _ := r.Files(context.Background())
	var want []string
	for _, f := range l.Files {
		want = append(want, f)
	}
	for k := range 10 {
		var got []string
		Run(context.Background(), r, Options{Query: "needle"}, func(ms []Match) {
			for _, m := range ms {
				if len(got) == 0 || got[len(got)-1] != m.Path {
					got = append(got, m.Path)
				}
			}
		})
		if !slices.Equal(got, want) {
			t.Fatalf("run %d: order %v, listing %v", k, got, want)
		}
	}
}

// A search that is cancelled stops and says so.
func TestCancel(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{}
	for i := range 300 {
		files[fmt.Sprintf("d%d/f%d.txt", i%10, i)] = strings.Repeat("hay\n", 200) + "needle\n"
	}
	write(t, root, files)
	r := open(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	sum, err := Run(ctx, r, Options{Query: "needle"}, func(ms []Match) {
		n += len(ms)
		cancel()
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.Canceled || n >= 300 {
		t.Errorf("cancelled search: %d matches, %+v", n, sum)
	}
}

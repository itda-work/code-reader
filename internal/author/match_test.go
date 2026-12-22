package author

import (
	"bytes"
	"fmt"
	"math/rand"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func lines(s string) [][]byte { return split(s) }

// lcs is the textbook length of the longest common subsequence.
func lcs(a, b [][]byte) int {
	row := make([]int, len(b)+1)
	for i := range a {
		diag := 0
		for j := range b {
			up := row[j+1]
			if bytes.Equal(a[i], b[j]) {
				row[j+1] = diag + 1
			} else {
				row[j+1] = max(up, row[j])
			}
			diag = up
		}
	}
	return row[len(b)]
}

// checkMatch verifies what Match promises: paired lines read the same, and
// pairs do not cross.
func checkMatch(t *testing.T, old, now [][]byte, m []int) (paired int) {
	t.Helper()
	if len(m) != len(now) {
		t.Fatalf("%d results for %d lines", len(m), len(now))
	}
	last := -1
	for j, i := range m {
		if i < 0 {
			continue
		}
		if i <= last {
			t.Fatalf("pairs cross at line %d: %v", j, m)
		}
		last = i
		if !bytes.Equal(bytes.TrimSuffix(old[i], []byte("\r")), bytes.TrimSuffix(now[j], []byte("\r"))) {
			t.Fatalf("line %d %q paired with %q", j, now[j], old[i])
		}
		paired++
	}
	return paired
}

func TestMatch(t *testing.T) {
	u := Uncommitted
	for _, c := range []struct {
		name, old, now string
		want           []int
	}{
		{"same", "a\nb\n", "a\nb\n", []int{0, 1}},
		{"added", "a\nb\n", "a\nx\nb\n", []int{0, u, 1}},
		{"deleted", "a\nx\nb\n", "a\nb\n", []int{0, 2}},
		{"changed", "a\nx\nb\n", "a\ny\nb\n", []int{0, u, 2}},
		{"crlf", "a\nb\n", "a\r\nb\r\n", []int{0, 1}},
		{"no last break", "a\nb\n", "a\nb", []int{0, 1}},
		{"was empty", "", "a\n", []int{u}},
		{"now empty", "a\n", "", []int{}},
		{"swapped", "a\nb\n", "b\na\n", nil},
		// the new function's own brace and blank line are the new ones
		{"function put between", "fn a {\n1\n}\n\nfn b {\n2\n}\n", "fn a {\n1\n}\n\nfn c {\n3\n}\n\nfn b {\n2\n}\n", []int{0, 1, 2, 3, u, u, u, u, 4, 5, 6}},
		{"function put between, first one edited", "fn a {\n1\n}\n\nfn b {\n2\n}\nend\n", "fn a {\n9\n}\n\nfn c {\n3\n}\n\nfn b {\n2\n}\nEND\n",
			[]int{0, u, 2, 3, u, u, u, u, 4, 5, 6, u}},
	} {
		old, now := lines(c.old), lines(c.now)
		got := Match(old, now)
		checkMatch(t, old, now, got)
		if c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Made-up texts of few different lines, where many pairings are possible: the
// promises hold and as many lines are paired as can be.
func TestMatchRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := range 20000 {
		words := 1 + rng.Intn(8)
		text := func() [][]byte {
			var out [][]byte
			for range rng.Intn(25) {
				out = append(out, fmt.Appendf(nil, "w%d", rng.Intn(words)))
			}
			return out
		}
		old, now := text(), text()
		if i%2 == 0 { // an edited copy
			now = nil
			for _, l := range old {
				switch rng.Intn(8) {
				case 0:
				case 1:
					now = append(now, l, fmt.Appendf(nil, "w%d", rng.Intn(words)))
				default:
					now = append(now, l)
				}
			}
		}
		m := Match(old, now)
		if n, want := checkMatch(t, old, now, m), lcs(old, now); n != want {
			t.Fatalf("%d paired, %d possible\n%q\n%q", n, want, old, now)
		}
	}
}

// Past the limits the ends are still paired and the middle is not known; it is
// never called uncommitted.
func TestMatchLimits(t *testing.T) {
	old := lines("top\n" + strings.Repeat("a\nb\nc\n", 50) + "bottom\n")
	now := lines("top\n" + strings.Repeat("c\na\na\nb\n", 50) + "bottom\n")
	for _, lim := range [][2]int{{5, maxSteps}, {maxEdits, 5}} {
		m := match(old, now, lim[0], lim[1])
		checkMatch(t, old, now, m)
		if m[0] != 0 || m[len(m)-1] != len(old)-1 {
			t.Errorf("ends: %d %d", m[0], m[len(m)-1])
		}
		for j, i := range m[1 : len(m)-1] {
			if i != Unknown {
				t.Fatalf("line %d: %d, want Unknown", j+1, i)
			}
		}
	}
	if m := Match(old, now); slices.Contains(m, Unknown) {
		t.Error("control: within the limits nothing is unknown")
	}
}

// Test 8: comparing big files, in the worst shapes.
func TestMatchSize(t *testing.T) {
	const n = 10_000
	make1 := func(f func(i int) string) [][]byte {
		out := make([][]byte, n)
		for i := range out {
			out[i] = []byte(f(i))
		}
		return out
	}
	rng := rand.New(rand.NewSource(2))
	shuffled := rng.Perm(n)
	for _, c := range []struct {
		name     string
		old, now [][]byte
	}{
		{"all lines different", make1(func(i int) string { return fmt.Sprintf("old line %d", i) }), make1(func(i int) string { return fmt.Sprintf("new line %d", i) })},
		{"same lines, shuffled", make1(func(i int) string { return fmt.Sprint("line ", i) }), make1(func(i int) string { return fmt.Sprint("line ", shuffled[i]) })},
		{"few words, random", make1(func(int) string { return fmt.Sprint(rng.Intn(4)) }), make1(func(int) string { return fmt.Sprint(rng.Intn(4)) })},
		{"every 100th line edited", make1(func(i int) string { return fmt.Sprint("line ", i) }), make1(func(i int) string {
			if i%100 == 0 {
				return "edited"
			}
			return fmt.Sprint("line ", i)
		})},
	} {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		t0 := time.Now()
		m := Match(c.old, c.now)
		took := time.Since(t0)
		runtime.ReadMemStats(&b)
		paired := checkMatch(t, c.old, c.now, m)
		unknown := 0
		for _, i := range m {
			if i == Unknown {
				unknown++
			}
		}
		t.Logf("%s: %v, %.1f MB allocated, %d paired, %d unknown", c.name, took.Round(10*time.Microsecond), float64(b.TotalAlloc-a.TotalAlloc)/1e6, paired, unknown)
		if took > 3*time.Second {
			t.Errorf("%s: %v", c.name, took)
		}
	}
}

func TestClean(t *testing.T) {
	long := strings.Repeat("가나다라", 50)
	for in, want := range map[string]string{
		"Ann Example":                            "Ann Example",
		"  Ann \t\n Example ":                    "Ann Example",
		"A\x00\x1b[31mnn\x7f":                    "A[31mnn",
		"ab\u202ecd\u2066e\u200ff":               "abcdef",
		"a\u2028b":                               "a b",
		"\ufeffAnn\u061c":                        "Ann",
		"\u202e\u2066":                           "",
		"\u200d\u200c":                           "",
		"":                                       "",
		"<img src=x>":                            "<img src=x>",
		`<img src=x onerror="window.__pwned=1">`: `<img src=x onerror="win…`,
		long:                                     string([]rune(long)[:23]) + "…",
		strings.Repeat("a", 24):                  strings.Repeat("a", 24),
		strings.Repeat("a", 25):                  strings.Repeat("a", 23) + "…",
		"\xff\xfeAnn":                            "\ufffdAnn",
		// a family emoji is not cut in the middle
		strings.Repeat("a", 21) + "👩\u200d👩\u200d👧bcdef": strings.Repeat("a", 21) + "…",
	} {
		got := Clean(in, maxName)
		if got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
		if n := len([]rune(got)); n > maxName {
			t.Errorf("Clean(%q): %d characters", in, n)
		}
	}
}

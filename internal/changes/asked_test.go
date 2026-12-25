package changes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/gitlist"
)

func hunk4(hs ...[4]int) []Hunk {
	var out []Hunk
	for _, h := range hs {
		out = append(out, Hunk{h[0], h[1], h[2], h[3]})
	}
	return out
}

func (e *env) asks(s Set, path string, rows ...Row) ([][]Group, error) {
	e.t.Helper()
	return e.Asked(e.t.Context(), s.ID, path, e.text(s, path).Token, rows)
}

func evidence(g Group) string {
	var out []string
	for _, w := range g.Written {
		at := w.At
		if w.From == "title" || w.From == "text" {
			at = at[:4]
		}
		out = append(out, w.From+" "+at+" "+w.Text)
	}
	return strings.Join(out, "\n")
}

// What goes to the one who asks: the lines as a diff, and each text by itself.
func TestAsked(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "k.go", "package k\n\nvar a = 1\nvar b = 2\nvar c = 3\nvar z = 0\n")
	commit(t, dir, "base")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "k.go", "package k\n\nvar a = 10\nvar b = 2\n// Three was\n// too few.\nvar c = 30\n")
	put(t, dir, "k_test.go", "package k\n\nfunc TestC(t *testing.T) {}\n")
	hash := commit(t, dir, "The title\n\nFirst paragraph,\nin two lines.\n\n- one point\n  goes on\n- another\nmail me@example.com about it\n\nSigned-off-by: X <x@example.com>")[:4]
	put(t, dir, "k.go", "package k\n\nvar a = 10\nvar b = 2\n// Three was\n// too few.\nvar c = 30\nvar d = 4 // not in yet\n")
	s := e.scanFrom("")
	// the same declaration order on neither side: rows are held to the rule each by itself
	rows := []Row{
		{Hunks: hunk4([4]int{3, 3, 3, 3}, [4]int{5, 6, 5, 8}), Groups: []ReasonGroup{
			{Hunks: []int{0, 1}, Comments: []LineRange{{5, 6}, {8, 8}}}}},
		{Hunks: hunk4([4]int{5, 5, 0, 0}, [4]int{3, 3, 3, 3}), Groups: []ReasonGroup{{Hunks: []int{1}}, {Hunks: []int{0}}}},
		{Name: "none"},
	}
	got, err := e.asks(s, "k.go", rows...)
	if err != nil || len(got) != 3 || len(got[0]) != 1 || len(got[1]) != 2 || len(got[2]) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if d := got[0][0].Diff; d != "-var a = 1\n+var a = 10\n var b = 2\n-var c = 3\n-var z = 0\n+// Three was\n+// too few.\n+var c = 30\n+var d = 4 // not in yet" {
		t.Errorf("%s", d)
	}
	want := "title " + hash + " The title\ntext " + hash + " First paragraph, in two lines.\ntext " + hash + " - one point goes on\ntext " + hash + " - another\n" +
		"comment 5 Three was too few.\ncomment 8 var d = 4 // not in yet\ntest TestC TestC"
	if w := evidence(got[0][0]); w != want {
		t.Errorf("got\n%s\nwant\n%s", w, want)
	}
	if got[1][0].Diff != "-var a = 1\n+var a = 10" || got[1][1].Diff != "-var c = 3" {
		t.Errorf("%+v", got[1])
	}
	if e.Of(s.ID) != "work "+s.Base || e.Of(s.ID-1) != "" {
		t.Errorf("%q", e.Of(s.ID))
	}
}

// A comment that is new in the file and old in the history is no evidence.
func TestAskedLeavesOutOldComments(t *testing.T) {
	dir := newRepo(t)
	steps := "    fill();\n    // counted twice\n    measure();\n    heat();\n    wait();\n    pour();\n"
	put(t, dir, "k.rs", "fn brew() {\n"+steps+"}\n\nfn serve() {\n    cup();\n}\n")
	commit(t, dir, "long before")
	e := inbox(t, dir)
	e.scanFrom("")
	put(t, dir, "x", "1")
	commit(t, dir, "after")
	put(t, dir, "k.rs", "fn serve() {\n    cup();\n"+steps+"    // new here\n}\n")
	s := e.scanFrom("")
	got, err := e.asks(s, "k.rs", Row{Hunks: hunk4(add(3, 9)), Groups: []ReasonGroup{{Hunks: []int{0}, Comments: []LineRange{{4, 4}, {9, 9}}}}})
	if err != nil || evidence(got[0][0]) != "comment 9 new here" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestDiffOf(t *testing.T) {
	olds, news := []string{"a", "b", "c", "d", "e"}, []string{"a", "x", "c", "y", "z", "d"}
	for name, c := range map[string]struct {
		hunks []Hunk
		want  string
	}{
		"both, then new":      {hunk4([4]int{2, 2, 2, 2}, [4]int{0, 0, 4, 5}), "-b +x  c +y +z"},
		"both, new, then old": {hunk4([4]int{2, 2, 2, 2}, [4]int{0, 0, 4, 5}, [4]int{5, 5, 0, 0}), "-b +x  c +y +z  d -e"},
		"old, then both":      {hunk4([4]int{1, 1, 0, 0}, [4]int{3, 3, 2, 2}), "-a  b -c +x"},
		"old, then new":       {hunk4([4]int{2, 2, 0, 0}, [4]int{0, 0, 4, 5}), "-b +y +z"}, // what is between is not known
		"the order turned":    {hunk4([4]int{4, 4, 4, 4}, [4]int{2, 2, 2, 2}), "-d +y -b +x"},
		"new, old, new":       {hunk4([4]int{0, 0, 2, 2}, [4]int{4, 4, 0, 0}, [4]int{0, 0, 5, 5}), "+x -d +z"}, // no line in a wrong place
		"nothing in between":  {hunk4([4]int{1, 1, 0, 0}, [4]int{2, 2, 2, 2}), "-a -b +x"},
	} {
		g := ReasonGroup{}
		for i := range c.hunks {
			g.Hunks = append(g.Hunks, i)
		}
		if got := strings.ReplaceAll(diffOf(g, c.hunks, olds, news), "\n", " "); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestBare(t *testing.T) {
	for line, want := range map[string]string{
		"  // why ": "why", "/// why": "why", "//! why": "why", "# why": "why", "/* why */": "why", " * why": "why", "*/": "", "-- why": "why",
		"<!-- why -->": "why", "; why": "why", "{- why -}": "why", `"""why"""`: "why", "//": "", "why": "why",
		"x = 1 // why": "x = 1 // why", "#[test]": "#[test]", "*p = 1": "*p = 1", "--x;": "--x;", "#!/bin/sh": "#!/bin/sh", "a */": "a",
	} {
		if got := bare(line); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
	long := "a" + strings.Repeat(" ", 1<<20) + "b" // time grows with the length only
	if got := bare("/* " + long + " */"); got != long {
		t.Errorf("a long line: %d characters, want %d", len(got), len(long))
	}
}

// Test 13: what is not a question about a file of the list is refused.
func TestAskedDoor(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.txt", "1\n2\n3\n")
	put(t, dir, "b.txt", "same\n")
	put(t, dir, "bin", "a\n")
	commit(t, dir, "base")
	put(t, dir, "a.txt", "1\nx\ny\n3\n")
	put(t, dir, "bin", "a\xff\n")
	must(t, os.Symlink("a.txt", filepath.Join(dir, "link")))
	e := inbox(t, dir)
	s := e.scanFrom("")
	ok := func() Row {
		return Row{Hunks: hunk4([4]int{2, 2, 2, 3}), Groups: []ReasonGroup{{Hunks: []int{0}, Comments: []LineRange{{2, 2}}}}}
	}
	if _, err := e.asks(s, "a.txt", ok(), ok()); err != nil { // control; two rows may have the same lines
		t.Fatal(err)
	}
	many := make([]Hunk, 300_000)
	for i := range many {
		many[i] = Hunk{NewFrom: i + 1, NewTo: i + 1}
	}
	for name, change := range map[string]func(*Row){
		"turned round":      func(r *Row) { r.Hunks[0].NewFrom, r.Hunks[0].NewTo = 3, 2 },
		"past the new side": func(r *Row) { r.Hunks[0].NewTo = 9 },
		"past the old side": func(r *Row) { r.Hunks[0].OldTo = 9 },
		"overlapping":       func(r *Row) { r.Hunks = append(r.Hunks, Hunk{0, 0, 3, 3}) },
		"300,000":           func(r *Row) { r.Hunks = many },
		"a long name":       func(r *Row) { r.Name = strings.Repeat("x", 201) },
		"no such hunk":      func(r *Row) { r.Groups[0].Hunks = []int{1} },
		"a negative hunk":   func(r *Row) { r.Groups[0].Hunks = []int{-1} },
		"no hunk":           func(r *Row) { r.Groups[0].Hunks = nil },
		"a hunk twice":      func(r *Row) { r.Groups[0].Hunks = []int{0, 0} },
		"in two groups":     func(r *Row) { r.Groups = append(r.Groups, ReasonGroup{Hunks: []int{0}}) },
		"one left out between": func(r *Row) {
			r.Hunks = hunk4(add(1, 1), add(2, 2), add(3, 3))
			r.Groups = []ReasonGroup{{Hunks: []int{0, 2}}}
		},
		"a comment elsewhere": func(r *Row) { r.Groups[0].Comments = []LineRange{{1, 1}} },
		"a comment too long":  func(r *Row) { r.Groups[0].Comments = []LineRange{{2, 4}} },
		"a comment turned":    func(r *Row) { r.Groups[0].Comments = []LineRange{{3, 2}} },
		"comments twice":      func(r *Row) { r.Groups[0].Comments = []LineRange{{2, 2}, {2, 2}} },
		"many comments":       func(r *Row) { r.Groups[0].Comments = make([]LineRange, 300_000) },
	} {
		r := ok()
		change(&r)
		if _, err := e.asks(s, "a.txt", r); !errors.Is(err, ErrBadHunks) {
			t.Errorf("%s: %v", name, err)
		}
	}
	half := Row{Hunks: many[:1001]}
	if err := CheckRows([]Row{half, half}); !errors.Is(err, ErrBadHunks) {
		t.Errorf("2,002 in two rows: %v", err)
	}
	half.Hunks = many[:1000]
	if err := CheckRows([]Row{half, half}); err != nil {
		t.Errorf("control: 2,000 in two rows: %v", err)
	}
	token := e.text(s, "a.txt").Token
	if _, err := e.Asked(t.Context(), s.ID, "b.txt", token, []Row{ok()}); !errors.Is(err, ErrNotInSet) {
		t.Errorf("not in the list: %v", err)
	}
	if _, err := e.Names(s.ID, "b.txt"); !errors.Is(err, ErrNotInSet) {
		t.Errorf("its names: %v", err)
	}
	if _, err := e.Asked(t.Context(), s.ID-1, "a.txt", token, []Row{ok()}); !errors.Is(err, ErrOld) {
		t.Errorf("an old list: %v", err)
	}
	if _, err := e.Asked(t.Context(), s.ID, "a.txt", "x", []Row{ok()}); !errors.Is(err, ErrOld) {
		t.Errorf("another text: %v", err)
	}
	one := Row{Hunks: hunk4(add(1, 1)), Groups: []ReasonGroup{{Hunks: []int{0}}}}
	for _, p := range []string{"bin", "link"} {
		if _, err := e.asks(s, p, one); !errors.Is(err, ErrNotText) || e.Why(err) == "" {
			t.Errorf("%s: %v", p, err)
		}
	}
	must(t, e.store.Set(dir, false))
	if _, err := e.Asked(t.Context(), s.ID, "a.txt", token, []Row{ok()}); !errors.Is(err, gitlist.ErrNotTrusted) || !strings.Contains(e.Why(err), "신뢰") {
		t.Errorf("not trusted: %v", err)
	}
}

// Neither question ends the other, nor waits for it.
func TestAskedBesideReasons(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.txt", "1\n")
	commit(t, dir, "base")
	put(t, dir, "a.txt", "2\n")
	e := inbox(t, dir)
	s := e.scanFrom("")
	token := e.text(s, "a.txt").Token
	e.slow <- struct{}{} // Asked gets no further than its first git
	done := make(chan error, 1)
	go func() {
		_, err := e.Asked(t.Context(), s.ID, "a.txt", token, []Row{{Hunks: hunk4([4]int{1, 1, 1, 1}), Groups: []ReasonGroup{{Hunks: []int{0}}}}})
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	for range 3 {
		e.wantReasons("while it is asked", "u1", s, "a.txt", [4]int{1, 1, 1, 1})
	}
	select {
	case err := <-done:
		t.Fatalf("control: it did not wait: %v", err)
	default:
	}
	<-e.slow
	if err := <-done; err != nil {
		t.Errorf("ended: %v", err)
	}
	// and the other way round
	e.asking <- struct{}{}
	if _, err := e.asks(s, "a.txt", Row{Hunks: hunk4([4]int{1, 1, 1, 1}), Groups: []ReasonGroup{{Hunks: []int{0}}}}); err != nil {
		t.Error(err)
	}
	<-e.asking
}

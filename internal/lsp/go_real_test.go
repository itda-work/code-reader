package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// goFixture is a made-up module: an interface and an embedded one, methods with
// both receivers, generics, tests in the package and beside it, files that are
// not in this build, Korean and emoji before names.
func goFixture() map[string]string {
	return map[string]string{
		"go.mod":     "module example.test/kitchen\n\ngo 1.26\n",
		".gitignore": "bin/\n",
		"main.go": `// Command kitchen is made up for tests.
package main

import (
	"fmt"
	"os"

	"example.test/kitchen/pot"
	brew "example.test/kitchen/pot/brew"
	_ "example.test/kitchen/side"
	. "example.test/kitchen/util"
)

func main() {
	p := pot.NewClay(3)
	total := 0
	for i, h := range pot.Heaters(p) {
		total += i
		h.Heat(brew.Limit)
	}
	s := "한글🦀🦀"; fmt.Println(s, Max(total, 2), pot.Describe(p))
	brew.Pour(p)
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error { return nil }
`,
		"pot/doc.go": "// Package pot has pots.\npackage pot\n",
		"pot/pot.go": `package pot

import "fmt"

// Heater can be heated.
type Heater interface {
	Heat(n int) int
	fmt.Stringer
}

// Wide is a Heater with width.
type Wide interface {
	Heater
	Width() int
}

// Base is embedded.
type Base struct{ name string }

func (b Base) String() string { return b.name }

// Clay is a pot of clay 🏺.
type Clay struct {
	Base
	size int // cups
}

// NewClay makes one.
func NewClay(size int) *Clay { return &Clay{Base: Base{"clay"}, size: size} }

// Heat heats it.
func (c *Clay) Heat(n int) int {
	c.size += n
	return c.size
}

// Iron is a pot of iron.
type Iron struct{ Base }

func (i Iron) Heat(n int) int { return helper(n) }
func (i Iron) Width() int     { return 2 }

func helper(n int) int { return n + 1 }

var preheated = helper(1)

// Heaters lists.
func Heaters(hs ...Heater) []Heater { return hs }

// Describe calls through the interface.
func Describe(h Heater) string { h.Heat(1); return h.String() }
`,
		"pot/pot_test.go": `package pot

import "testing"

type fake struct{ Base }

func (fake) Heat(n int) int { return n }

func TestHeat(t *testing.T) {
	if NewClay(1).Heat(1) != 2 || helper(1) != 2 {
		t.Fatal("heat")
	}
	Describe(fake{})
}
`,
		"pot/ext_test.go": `package pot_test

import (
	"testing"

	"example.test/kitchen/pot"
)

func TestDescribe(t *testing.T) { _ = pot.Describe(pot.NewClay(2)) }
`,
		"pot/brew/brew.go": `// Package brew pours.
package brew

import "example.test/kitchen/pot"

// Limit is the most cups.
const Limit = 5

// Pour pours p.
func Pour(p *pot.Clay) { p.Heat(Limit) }
`,
		"side/side.go": `// Package side has a side effect.
package side

func init() { ready = true }

var ready bool
`,
		"util/util.go": `package util

// Number is any number.
type Number interface{ ~int | ~float64 }

// Pair holds two.
type Pair[A, B any] struct {
	Left  A
	Right B
}

// Swap swaps.
func (p Pair[A, B]) Swap() Pair[B, A] { return Pair[B, A]{p.Right, p.Left} }

// Max returns the larger.
func Max[T Number](a, b T) T {
	if a > b {
		return a
	}
	return b
}
`,
		"util/util_linux.go": `package util

// OnlyLinux is built on Linux alone.
func OnlyLinux() int { return Max(1, 2) }
`,
		"util/tagged.go": `//go:build special

package util

// Tagged needs a tag.
func Tagged() int { return Max(3, 4) }
`,
	}
}

// goHome gives the server a home of its own, so that a test neither reads nor
// writes the user's caches.
func goHome(t *testing.T) string {
	t.Helper()
	h := filepath.Join(t.TempDir(), "home")
	writeFiles(t, h, map[string]string{".keep": ""})
	for _, k := range []string{"GOPATH", "GOMODCACHE", "GOFLAGS", "GOENV", "GOPROXY", "GOCACHE", "GOTOOLCHAIN", "GOPRIVATE"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", h)
	return h
}

// openGo is a trusted folder with gopls, found before the home is moved.
func openGo(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	needServer(t, Go)
	finder := DefaultFinder("")
	goHome(t)
	return newFixtureWith(t, files, true, func(o *Options) { o.Finder = &finder })
}

func (f *fixture) at(t testing.TB, rel, text string, n int) Position { // the last word of text
	t.Helper()
	p := f.posOf(t, rel, text, n)
	p.Col += utf16Len(text[:strings.LastIndexAny(text, " .(\t\"")+1])
	return p
}

func sorted(s []string) []string { slices.Sort(s); return s }

// Every kind of answer, with the first questions asked before the server has
// loaded the module.
func TestGoAnswers(t *testing.T) {
	f := openGo(t, goFixture())
	ctx := context.Background()
	f.m.Viewed("main.go")
	early := f.m.References(ctx, "pot/pot.go", f.at(t, "pot/pot.go", "func NewClay", 0))
	if early.State == AnswerFinal && len(early.Items) != 3 || early.State != AnswerFinal && early.State != AnswerCounting {
		t.Errorf("a first answer that is short: %s %v", early.State, locKeys(early))
	}
	f.settle(t, Go, time.Minute)

	for _, c := range []struct {
		what string
		ask  func(context.Context, string, Position) Answer
		file string
		at   string
		n    int
		want []string
	}{
		{"definition after 한글🦀🦀", f.m.Definition, "main.go", ", Max", 0, []string{"util/util.go:16:5"}},
		{"definition of a method", f.m.Definition, "pot/brew/brew.go", "p.Heat", 0, []string{"pot/pot.go:32:15"}},
		{"definition of an import: the file to read first", f.m.Definition, "main.go", `"example.test/kitchen/pot`, 0, []string{"pot/doc.go:2:0"}},
		{"references of helper, tests too", f.m.References, "pot/pot.go", "func helper", 0, []string{"pot/pot.go:40:39", "pot/pot.go:45:16", "pot/pot_test.go:10:31"}},
		{"references of NewClay in three packages", f.m.References, "pot/pot.go", "func NewClay", 0, []string{"main.go:15:10", "pot/ext_test.go:9:55", "pot/pot_test.go:10:4"}},
		// gopls does not give the import in pot/ext_test.go
		{"references of the package name are its imports", f.m.References, "pot/pot.go", "package pot", 0, []string{"main.go:8:1", "pot/brew/brew.go:4:7"}},
		{"implementations of Heater", f.m.Implementation, "pot/pot.go", "type Heater", 0, []string{"pot/pot.go:12:5", "pot/pot.go:23:5", "pot/pot.go:38:5", "pot/pot_test.go:5:5"}},
		{"implementations of the method Heat", f.m.Implementation, "pot/pot.go", "	Heat", 0, []string{"pot/pot.go:32:15", "pot/pot.go:40:14", "pot/pot_test.go:7:12"}},
	} {
		a := c.ask(ctx, c.file, f.at(t, c.file, c.at, c.n))
		got := sorted(locKeys(a))
		t.Logf("%s: %s %v", c.what, a.State, got)
		if a.State != AnswerFinal || c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s: %s %q %v, want %v", c.what, a.State, a.Reason, got, c.want)
		}
	}
	o := f.m.Outline(ctx, "pot/pot.go")
	names := symbolNames(o.Symbols, 0)
	t.Logf("outline: %s %v", o.State, names)
	if o.State != AnswerFinal || !slices.Contains(names, "method (*Clay).Heat@32:15") {
		t.Errorf("outline: %s %v", o.State, names)
	}
	sy := f.m.Symbols(ctx, Go, "Clay")
	t.Logf("symbols: %s %v", sy.State, symbolNames(sy.Symbols, 0))
	for _, s := range sy.Symbols {
		if s.Location.Path == "" {
			t.Errorf("a symbol outside the folder: %+v", s)
		}
	}
	if sy.State != AnswerFinal || len(sy.Symbols) == 0 {
		t.Errorf("symbols: %+v", sy)
	}
	h := f.m.InlayTypes(ctx, "main.go", 1, 40)
	dump(t, "hints", h)
	sem := f.m.Semantic(ctx, "pot/pot.go")
	t.Logf("semantic: %s %d", sem.State, len(sem.Marks))
	if !slices.IsSortedFunc(h.Hints, func(a, b Hint) int { return (a.Line-b.Line)*1000 + a.Col - b.Col }) {
		t.Errorf("the screen needs them from the top down: %+v", h.Hints)
	}
	if h.State != AnswerFinal || len(h.Hints) == 0 || sem.State != AnswerFinal {
		t.Errorf("overlays: %+v %+v", h, sem.Reason)
	}
	c := f.m.UseCounts(ctx, "pot/pot.go", []Position{f.at(t, "pot/pot.go", "func helper", 0), f.at(t, "pot/pot.go", "func NewClay", 0)})
	if c.Counts[0].State != AnswerFinal || c.Counts[0].Count != 3 || c.Counts[1].Count != 3 {
		t.Errorf("counts: %+v", c)
	}
	if m := f.m.Modules(ctx, Go, "main.go", SideOut); m.State != AnswerUnavailable || m.Reason != "Go의 모듈 그림은 아직 없습니다." {
		t.Errorf("modules: %+v", m)
	}
}

// Asking where there is nothing is no fault: gopls says so with errors.
func TestGoNothingHere(t *testing.T) {
	f := openGo(t, goFixture())
	ctx := context.Background()
	f.m.Viewed("pot/pot.go")
	f.settle(t, Go, time.Minute)
	comment := f.at(t, "pot/pot.go", "// Heat", 0)
	keyword := f.posOf(t, "pot/pot.go", "func helper", 0)
	for what, a := range map[string]Answer{
		"definition in a comment":     f.m.Definition(ctx, "pot/pot.go", comment),
		"references in a comment":     f.m.References(ctx, "pot/pot.go", comment),
		"references of a keyword":     f.m.References(ctx, "pot/pot.go", keyword),
		"implementation in a comment": f.m.Implementation(ctx, "pot/pot.go", comment),
		"implementation of a func":    f.m.Implementation(ctx, "pot/pot.go", f.at(t, "pot/pot.go", "func helper", 0)),
		"implementation of a value":   f.m.Implementation(ctx, "pot/pot.go", f.at(t, "pot/pot.go", "var preheated", 0)),
	} {
		t.Logf("%s: %s %q %v", what, a.State, a.Reason, locKeys(a))
		if a.State != AnswerFinal || len(a.Items) != 0 {
			t.Errorf("%s: %s %q %v", what, a.State, a.Reason, locKeys(a))
		}
	}
	for what, a := range map[string]RelAnswer{
		"calls in a comment": f.m.Calls(ctx, "pot/pot.go", comment, "", SideIn),
		"calls of a type":    f.m.Calls(ctx, "pot/pot.go", f.at(t, "pot/pot.go", "type Clay", 0), "", SideIn),
		"types in a comment": f.m.Types(ctx, "pot/pot.go", comment, "", SideIn),
		"types of a func":    f.m.Types(ctx, "pot/pot.go", f.at(t, "pot/pot.go", "func helper", 0), "", SideIn),
	} {
		t.Logf("%s: %s %q root %v %v", what, a.State, a.Reason, a.Root, edgeKeys(a))
		if a.State != AnswerFinal || len(a.Edges) != 0 {
			t.Errorf("%s: %s %q %v", what, a.State, a.Reason, edgeKeys(a))
		}
	}
	// a file that this build leaves out: not "0 uses"
	const why = "이 파일은 지금 빌드에 들지 않아"
	a := f.m.References(ctx, "util/tagged.go", f.at(t, "util/tagged.go", "func Tagged", 0))
	t.Logf("a tagged file: %s %q %v", a.State, a.Reason, locKeys(a))
	if a.State != AnswerUnavailable || !strings.Contains(a.Reason, why) {
		t.Errorf("a file behind a build tag: %s %q", a.State, a.Reason)
	}
	b := f.m.References(ctx, "util/util_linux.go", f.at(t, "util/util_linux.go", "func OnlyLinux", 0))
	t.Logf("a linux file: %s %q %v", b.State, b.Reason, locKeys(b))
}

func TestGoRelations(t *testing.T) {
	f := openGo(t, goFixture())
	f.m.Viewed("pot/pot.go")
	f.settle(t, Go, time.Minute)
	runRelCases(t, f, []relCase{
		{what: "helper callers, a variable's value too", file: "pot/pot.go", at: "func helper", side: SideIn, want: []string{"Heat@pot/pot.go:40", "preheated@pot/pot.go:45", "TestHeat@pot/pot_test.go:9"}},
		{what: "Clay.Heat callers", file: "pot/pot.go", at: "func (c *Clay) Heat", side: SideIn, want: []string{"main@main.go:14", "Pour@pot/brew/brew.go:10", "Describe@pot/pot.go:51", "TestHeat@pot/pot_test.go:9"}},
		{what: "Iron.Heat callees", file: "pot/pot.go", at: "func (i Iron) Heat", side: SideOut, want: []string{"helper@pot/pot.go:43"}},
		{what: "main callees", file: "main.go", at: "func main", side: SideOut, want: []string{"run@main.go:28", "Pour@pot/brew/brew.go:10", "Heat@pot/pot.go:7", "NewClay@pot/pot.go:29", "Heaters@pot/pot.go:48", "Describe@pot/pot.go:51", "Max@util/util.go:16", "Println@outside", "Exit@outside"}},
		{types: true, what: "Heater below", file: "pot/pot.go", at: "type Heater", side: SideOut, want: []string{"Wide@pot/pot.go:12", "Clay@pot/pot.go:23", "Iron@pot/pot.go:38", "fake@pot/pot_test.go:5"}},
		{types: true, what: "Heater above", file: "pot/pot.go", at: "type Heater", side: SideIn, want: []string{"Stringer@outside"}},
		{types: true, what: "Clay above", file: "pot/pot.go", at: "type Clay", side: SideIn, want: []string{"Heater@pot/pot.go:6", "Stringer@outside"}},
		{types: true, what: "Clay below", file: "pot/pot.go", at: "type Clay", side: SideOut, want: []string{}},
	})
}

// The disk changes: a new use, a use taken away, a new file, a deleted one that
// is open.
func TestGoFollowsDisk(t *testing.T) {
	files := goFixture()
	f := openGo(t, files)
	ctx := context.Background()
	f.m.Viewed("pot/pot.go")
	f.settle(t, Go, time.Minute)
	helper := f.at(t, "pot/pot.go", "func helper", 0)
	f.waitRefs(t, "pot/pot.go", helper, 3, 20*time.Second)
	f.m.Definition(ctx, "pot/pot_test.go", Position{Line: 1, Col: 0}) // now it is open
	writeFiles(t, f.root, map[string]string{"pot/more.go": "package pot\n\nvar more = helper(2) + helper(3)\n"})
	f.waitRefs(t, "pot/pot.go", helper, 5, 20*time.Second)
	if err := os.Remove(filepath.Join(f.root, "pot/pot_test.go")); err != nil {
		t.Fatal(err)
	}
	f.waitRefs(t, "pot/pot.go", helper, 4, 20*time.Second)
	writeFiles(t, f.root, map[string]string{"pot/more.go": "package pot\n"})
	f.waitRefs(t, "pot/pot.go", helper, 2, 20*time.Second)

	// a picture's method after the lines moved: found by its bare name, though
	// the outline calls it "(Iron).Width"
	width := f.at(t, "pot/pot.go", "func (i Iron) Width", 0)
	writeFiles(t, f.root, map[string]string{"pot/pot.go": strings.Replace(files["pot/pot.go"], "package pot\n", "package pot\n\n// more\n// lines\n", 1),
		"pot/more.go": "package pot\n\nfunc wide(w Wide) int { return w.Width() }\n"})
	var a RelAnswer
	waitFor(t, 20*time.Second, "the caller of the moved method", func() bool {
		a = f.m.Calls(ctx, "pot/pot.go", width, "Width", SideIn)
		return a.State == AnswerFinal && slices.Contains(edgeKeys(a), "wide@pot/more.go:3")
	})
	if a.Root == nil || a.Root.Name != "Width" || a.Root.Container != "Iron" || a.Root.Location.Start.Line != width.Line+3 {
		t.Errorf("root %+v", a.Root)
	}
}

// What is wrong with go.mod is said, and is gone when it is put right.
func TestGoSaysWhatIsWrong(t *testing.T) {
	for _, c := range []struct{ what, mod, says, fix string }{
		{"a newer Go", "module example.test/kitchen\n\ngo 1.99.0\n", "새 Go를 바랍니다", "brew upgrade go"},
		{"not a go.mod", "module example.test/kitchen\n\nmaybe 1\n", "go.mod나 go.work를 읽지 못했습니다", "go mod edit -json"},
	} {
		t.Run(c.what, func(t *testing.T) {
			files := goFixture()
			files["go.mod"] = c.mod
			f := openGo(t, files)
			f.m.Viewed("pot/pot.go")
			f.settle(t, Go, time.Minute)
			// it says why a second after it answered
			waitFor(t, 20*time.Second, "the message", func() bool { return f.m.Status(Go).Message != "" })
			st := f.m.Status(Go)
			dump(t, "status", st)
			if !strings.Contains(st.Message, c.says) || st.Fix != c.fix || st.State != StateReady {
				t.Errorf("%s says %q, fix %q", st.State, st.Message, st.Fix)
			}
			a := f.m.References(context.Background(), "pot/pot.go", f.at(t, "pot/pot.go", "func helper", 0))
			t.Logf("references: %s %q %v", a.State, a.Reason, locKeys(a))
			if a.State == AnswerFinal && len(a.Items) < 3 {
				t.Errorf("a short answer looks whole: %+v", a)
			}
			writeFiles(t, f.root, map[string]string{"go.mod": goFixture()["go.mod"]})
			waitFor(t, 20*time.Second, "the message to go", func() bool { return f.m.Status(Go).Message == "" })
			f.waitRefs(t, "pot/pot.go", f.at(t, "pot/pot.go", "func helper", 0), 3, 20*time.Second)
		})
	}
}

// Two modules, one using the other: without a go.work the uses in the other are
// missing, and it is said; with one they are there.
func TestGoSaysOtherModules(t *testing.T) {
	files := map[string]string{
		"go.mod":       "module example.test/a\n\ngo 1.26\n",
		"a.go":         "package a\n\n// Helper helps.\nfunc Helper() int { return 1 }\n\nvar own = Helper()\n",
		"b/go.mod":     "module example.test/b\n\ngo 1.26\n\nrequire example.test/a v0.0.0\n\nreplace example.test/a => ../\n",
		"b/b.go":       "package b\n\nimport \"example.test/a\"\n\nvar B = a.Helper()\n",
		"tools/go.mod": "module example.test/tools\n\ngo 1.26\n",
		"tools/t.go":   "package tools\n",
	}
	f := openGo(t, files)
	ctx := context.Background()
	f.m.Viewed("a.go")
	f.settle(t, Go, time.Minute)
	at := f.at(t, "a.go", "func Helper", 0)
	a := f.m.References(ctx, "a.go", at)
	t.Logf("%s %q %v", a.State, a.Reason, locKeys(a))
	if a.State != AnswerProvisional || a.Reason != "go.work가 없어 다른 모듈(go.mod)에서 쓰는 곳은 빠집니다" || len(a.Items) != 1 {
		t.Errorf("%s %q %v", a.State, a.Reason, locKeys(a))
	}
	writeFiles(t, f.root, map[string]string{"go.work": "go 1.26\n\nuse (\n\t.\n\t./b\n)\n"})
	waitFor(t, 20*time.Second, "both uses", func() bool {
		a = f.m.References(ctx, "a.go", at)
		return a.State == AnswerFinal && len(a.Items) == 2
	})
	// a module beside it that does not use it takes nothing away
	delete(files, "b/go.mod")
	delete(files, "b/b.go")
	f = openGo(t, files)
	f.m.Viewed("a.go")
	f.settle(t, Go, time.Minute)
	if a := f.m.References(ctx, "a.go", at); a.State != AnswerFinal {
		t.Errorf("%s %q", a.State, a.Reason)
	}
}

// Nothing starts before trust; nothing stays after Close; the folder with its
// .git is as before.
func TestGoComesAndGoes(t *testing.T) {
	needServer(t, Go)
	comesAndGoes(t, Go, goFixture(), "pot/pot.go", openGo(t, goFixture()))
}

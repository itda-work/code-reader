package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// modFake starts the fake server in a module mode (fake_test.go: "use NAME"
// imports NAME.rs, "mod NAME" declares) as a server with a readiness signal,
// ready at once.
func modFake(t *testing.T, mode string, files map[string]string) (*fixture, string, func() []ModProgress) {
	t.Helper()
	f := newFixture(t, files, true)
	logPath := filepath.Join(filepath.Dir(f.root), "fake.log")
	old := Builtin[Rust]
	Builtin[Rust] = []Spec{{Name: "fake-ra", Lang: Rust, Command: filepath.Base(os.Args[0]), Readiness: ReadyQuiescent, Config: noConfig}}
	t.Cleanup(func() { Builtin[Rust] = old })
	var mu sync.Mutex
	var progress []ModProgress
	prog := func() []ModProgress {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(progress)
	}
	f.m.Close()
	f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"),
		Servers:  map[string]settings.LanguageServer{"rust": {Command: os.Args[0], Args: []string{"fake-lsp", mode, logPath}}},
		Interval: 100 * time.Millisecond,
		OnModules: func(p ModProgress) {
			mu.Lock()
			progress = append(progress, p)
			mu.Unlock()
		}})
	t.Cleanup(f.m.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if st := f.m.WaitSettled(ctx, Rust); st.State != StateReady {
		t.Fatalf("fake server not ready: %+v", st)
	}
	return f, logPath, prog
}

// tokensAsked counts the semantic tokens requests the fake got per file.
func tokensAsked(logPath string) map[string]int {
	out := map[string]int{}
	for _, l := range strings.Split(readLog(logPath), "\n") {
		if name, ok := strings.CutPrefix(l, "mods tokens "); ok {
			out[name]++
		}
	}
	return out
}

func builtFake(t *testing.T, f *fixture, rel string) ModAnswer {
	t.Helper()
	var a ModAnswer
	waitFor(t, 10*time.Second, "index built", func() bool {
		a = f.m.Modules(context.Background(), Rust, rel, SideIn)
		return a.State == AnswerFinal
	})
	return a
}

var modFakeFiles = map[string]string{
	"a.rs": "use b\nuse c\nuse stdx\nuse nothing\n",
	"b.rs": "use c\n",
	"c.rs": "mod a\n",
	"d.rs": "fn d\n",
}

// Test 1: the index is made, turned around, and kept to the disk by asking
// again only the files that changed.
func TestModulesIndexFake(t *testing.T) {
	f, logPath, prog := modFake(t, "mods", modFakeFiles)
	ctx := context.Background()

	// the right side comes at once, before the index is made
	out := f.m.Modules(ctx, Rust, "a.rs", SideOut)
	if got := modKeys(out, SideOut); !slices.Equal(got, []string{"b.rs@1", "c.rs@2", "outside:stdx@3"}) || out.Outside != 1 {
		t.Errorf("a.rs out = %q (outside %d)", got, out.Outside)
	}
	for _, e := range out.Edges {
		if e.To.Outside != "" && (!strings.Contains(e.To.Outside, "stdlib") || e.To.Path != "") {
			t.Errorf("outside module: %+v", e.To)
		}
	}
	// mod a declares: not an import
	if got := modKeys(f.m.Modules(ctx, Rust, "c.rs", SideOut), SideOut); len(got) != 0 {
		t.Errorf("c.rs out = %q", got)
	}

	// the left side waits for every file
	in := builtFake(t, f, "c.rs")
	if got := modKeys(in, SideIn); !slices.Equal(got, []string{"a.rs@2", "b.rs@1"}) {
		t.Errorf("c.rs in = %q", got)
	}
	if got := modKeys(f.m.Modules(ctx, Rust, "d.rs", SideIn), SideIn); len(got) != 0 {
		t.Errorf("d.rs in = %q", got)
	}
	if in.Seen != 4 || in.Total != 4 {
		t.Errorf("seen %d of %d", in.Seen, in.Total)
	}
	asked := tokensAsked(logPath)
	t.Logf("tokens asked after the index: %v", asked)
	// the index asks every file once; a.rs and c.rs may also have been
	// asked for the right side, when the index did not have them yet (the
	// index starts with the first question, so which comes first is a race)
	for rel, n := range asked {
		lo, hi := 1, 1
		if rel == "a.rs" || rel == "c.rs" {
			hi = 2
		}
		if n < lo || n > hi {
			t.Errorf("%s asked %d times, want %d to %d (%v)", rel, n, lo, hi, asked)
		}
	}
	if len(asked) != 4 {
		t.Errorf("asked %v", asked)
	}
	// the right side now comes from the index
	if a := f.m.Modules(ctx, Rust, "a.rs", SideOut); a.Asked != 0 || len(a.Edges) != 3 {
		t.Errorf("a.rs out from the index: asked %d, %d edges", a.Asked, len(a.Edges))
	}
	waitFor(t, 2*time.Second, "done told", func() bool {
		return slices.ContainsFunc(prog(), func(p ModProgress) bool { return p.Done && p.Total == 4 })
	})

	// one file changes: only it is asked again
	writeFiles(t, f.root, map[string]string{"b.rs": "use d\n"})
	f.m.CheckDisk(context.Background())
	if got := modKeys(f.m.Modules(ctx, Rust, "d.rs", SideIn), SideIn); !slices.Equal(got, []string{"b.rs@1"}) {
		t.Errorf("d.rs in after the change = %q", got)
	}
	if got := modKeys(f.m.Modules(ctx, Rust, "c.rs", SideIn), SideIn); !slices.Equal(got, []string{"a.rs@2"}) {
		t.Errorf("c.rs in after the change = %q", got)
	}
	after := tokensAsked(logPath)
	t.Logf("tokens asked after b.rs changed: %v", after)
	for rel, n := range after {
		want := asked[rel]
		if rel == "b.rs" {
			want++
		}
		if n != want {
			t.Errorf("%s asked %d times after one change, want %d", rel, n, want)
		}
	}

	// positive control: the counter sees a whole new index (drop and ask
	// again: every file is asked once more)
	f.m.dropMods(Rust)
	builtFake(t, f, "c.rs")
	again := tokensAsked(logPath)
	for rel, n := range again {
		if n != after[rel]+1 {
			t.Errorf("control: %s asked %d times after a new index, want %d", rel, n, after[rel]+1)
		}
	}

	// a deleted file leaves the index; the files that imported it are asked again
	if err := os.Remove(filepath.Join(f.root, "c.rs")); err != nil {
		t.Fatal(err)
	}
	f.m.CheckDisk(context.Background())
	gone := f.m.Modules(ctx, Rust, "c.rs", SideIn)
	if !gone.Gone || len(gone.Edges) != 0 {
		t.Errorf("deleted c.rs: %+v", gone)
	}
	if got := modKeys(f.m.Modules(ctx, Rust, "a.rs", SideOut), SideOut); !slices.Equal(got, []string{"b.rs@1", "outside:stdx@3"}) {
		t.Errorf("a.rs out after c.rs was deleted = %q", got)
	}
	// a created file: files with a name that did not resolve are asked again
	writeFiles(t, f.root, map[string]string{"nothing.rs": "fn n\n"})
	f.m.CheckDisk(context.Background())
	if got := modKeys(f.m.Modules(ctx, Rust, "nothing.rs", SideIn), SideIn); !slices.Equal(got, []string{"a.rs@4"}) {
		t.Errorf("nothing.rs in after it was created = %q", got)
	}
}

// Test 1: a file that changes while the index is being made is asked again.
func TestModulesChangeWhileBuildingFake(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < 12; i++ {
		files[itoa(10+i)+".rs"] = "fn x\n"
	}
	f, logPath, _ := modFake(t, "mods-slow", files)
	ctx := context.Background()
	if a := f.m.Modules(ctx, Rust, "21.rs", SideIn); a.State != AnswerCollecting {
		t.Fatalf("first question: %s", a.State)
	}
	// wait until 10.rs (asked first) has been asked, then change it
	waitFor(t, 5*time.Second, "10.rs asked", func() bool { return tokensAsked(logPath)["10.rs"] == 1 })
	mid := f.m.Modules(ctx, Rust, "21.rs", SideIn)
	if mid.State != AnswerCollecting || mid.Seen >= mid.Total {
		t.Fatalf("not in the middle: %+v", mid)
	}
	writeFiles(t, f.root, map[string]string{"10.rs": "use 21\n"})
	f.m.CheckDisk(context.Background())
	a := builtFake(t, f, "21.rs")
	if got := modKeys(a, SideIn); !slices.Equal(got, []string{"10.rs@1"}) {
		t.Errorf("21.rs in = %q", got)
	}
	if n := tokensAsked(logPath)["10.rs"]; n != 2 {
		t.Errorf("10.rs asked %d times, want 2 (before and after the change)", n)
	}
}

// Test 1: the index is thrown away when the server stops being ready and
// when trust is taken back; the next question makes it again.
func TestModulesDroppedFake(t *testing.T) {
	f, logPath, prog := modFake(t, "mods", modFakeFiles)
	ctx := context.Background()
	builtFake(t, f, "c.rs")
	s := f.m.Servers()[Rust]
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	conn.Notify("test/indexing", nil)
	waitFor(t, 5*time.Second, "dropped", func() bool {
		f.m.mu.Lock()
		defer f.m.mu.Unlock()
		return f.m.mods[Rust] == nil
	})
	if a := f.m.Modules(ctx, Rust, "c.rs", SideIn); a.State != AnswerCounting {
		t.Errorf("while indexing: %s", a.State)
	}
	if !slices.ContainsFunc(prog(), func(p ModProgress) bool { return p.Dropped }) {
		t.Errorf("drop not told: %+v", prog())
	}
	conn.Notify("test/ready", nil)
	waitFor(t, 5*time.Second, "ready", func() bool { return s.Status().State == StateReady })
	before := tokensAsked(logPath)["d.rs"]
	builtFake(t, f, "c.rs")
	if n := tokensAsked(logPath)["d.rs"]; n != before+1 {
		t.Errorf("not made again: d.rs asked %d -> %d", before, n)
	}
	f.m.SetTrust(false)
	f.m.mu.Lock()
	left := f.m.mods[Rust]
	f.m.mu.Unlock()
	if left != nil {
		t.Errorf("index kept after trust was taken back")
	}
	if a := f.m.Modules(ctx, Rust, "c.rs", SideIn); a.State != AnswerUnavailable || a.Server.State != StateUntrusted {
		t.Errorf("untrusted: %+v", a)
	}
}

// Test 1: a folder: the files directly in it.
func TestModulesFolderFake(t *testing.T) {
	f, _, _ := modFake(t, "mods", map[string]string{
		"a.rs":     "use b\n",
		"b.rs":     "fn b\n",
		"sub/c.rs": "fn c\n",
	})
	ctx := context.Background()
	builtFake(t, f, "b.rs")
	a := f.m.Modules(ctx, Rust, ".", SideOut)
	if !a.Dir || !slices.Equal(a.Files, []string{"a.rs", "b.rs"}) || len(a.Edges) != 1 || a.Edges[0].From != "a.rs" {
		t.Errorf("root folder out: %+v", a)
	}
	a = f.m.Modules(ctx, Rust, "sub", SideIn)
	if !a.Dir || !slices.Equal(a.Files, []string{"sub/c.rs"}) || len(a.Edges) != 0 || a.State != AnswerFinal {
		t.Errorf("sub in: %+v", a)
	}
}

// Test 4: before every file was seen the left side is not drawn. Positive
// control: with the gate off, the half-made index turned around misses files
// that import the file.
func TestModulesBeforeAllSeenFake(t *testing.T) {
	files := map[string]string{"21.rs": "fn x\n"}
	var want []string
	for i := 0; i < 11; i++ {
		files[itoa(10+i)+".rs"] = "use 21\n"
		want = append(want, itoa(10+i)+".rs@1")
	}
	f, logPath, prog := modFake(t, "mods-slow", files)
	ctx := context.Background()
	if a := f.m.Modules(ctx, Rust, "21.rs", SideIn); a.State != AnswerCollecting {
		t.Fatalf("first question: %s", a.State)
	}
	waitFor(t, 5*time.Second, "a few files asked", func() bool { return len(tokensAsked(logPath)) >= 3 })
	mid := f.m.Modules(ctx, Rust, "21.rs", SideIn)
	if mid.State != AnswerCollecting || mid.Seen == 0 || mid.Seen >= mid.Total || len(mid.Edges) != 0 {
		t.Fatalf("gate: %+v", mid)
	}
	modNoGate = true
	half := f.m.Modules(ctx, Rust, "21.rs", SideIn)
	modNoGate = false
	if half.State != AnswerFinal || len(half.Edges) == 0 || len(half.Edges) >= len(want) {
		t.Fatalf("control: a half-made index should give some but not all importers, got %q", modKeys(half, SideIn))
	}
	t.Logf("control: half-made index (seen %d / %d) gives %d of %d importers", half.Seen, half.Total, len(half.Edges), len(want))
	a := builtFake(t, f, "21.rs")
	if got := modKeys(a, SideIn); !slices.Equal(got, want) {
		t.Errorf("21.rs in = %q", got)
	}
	// the screen is told how far it is, and when it is done
	ps := prog()
	if len(ps) == 0 || !ps[len(ps)-1].Done || ps[len(ps)-1].Seen != 12 {
		t.Errorf("progress: %+v", ps)
	}
}

// Review 2: an answer at a link in the folder that leads out of it stays an
// "outside" node (where it is is shown); only an answer where nothing is
// (a deleted module file) is left out. Positive control: review 1's wider rule
// makes the link's import vanish without a word.
func TestModulesLinkOutFake(t *testing.T) {
	away := filepath.Join(t.TempDir(), "away.rs")
	if err := os.WriteFile(away, []byte("fn away\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, _, _ := modFake(t, "mods", map[string]string{"a.rs": "use lnk\nuse gone\nuse b\n", "b.rs": "fn b\n", "gone.rs": "fn g\n"})
	if err := os.Symlink(away, filepath.Join(f.root, "lnk.rs")); err != nil {
		t.Fatal(err)
	}
	// gone.rs is deleted later; the fake still names its path (fakeModDef
	// answers gone… by name, as rust-analyzer does for a deleted module file)
	ctx := context.Background()
	keys := func() []string { return modKeys(f.m.Modules(ctx, Rust, "a.rs", SideOut), SideOut) }
	// the link is a file of the folder the repo will not read: the index
	// still gets built (it once took it for a server that is not ready and
	// started over and over)
	if in := builtFake(t, f, "b.rs"); !slices.Equal(modKeys(in, SideIn), []string{"a.rs@3"}) {
		t.Errorf("b.rs in = %q", modKeys(in, SideIn))
	}
	if got := keys(); !slices.Equal(got, []string{"b.rs@3", "gone.rs@2", "outside:lnk@1"}) {
		t.Fatalf("before: %q", got)
	}
	if err := os.Remove(filepath.Join(f.root, "gone.rs")); err != nil {
		t.Fatal(err)
	}
	f.m.CheckDisk(context.Background())
	f.m.dropMods(Rust)
	got := keys()
	if !slices.Equal(got, []string{"b.rs@3", "outside:lnk@1"}) {
		t.Errorf("after deleting gone.rs: %q, want the link outside and nothing for gone.rs", got)
	}
	out := f.m.Modules(ctx, Rust, "a.rs", SideOut)
	for _, e := range out.Edges {
		if e.To.Outside != "" && !strings.HasSuffix(e.To.Outside, "lnk.rs") {
			t.Errorf("outside node is not the link's place: %+v", e.To)
		}
	}
	// the rules are read by an index that is being built: change them after it
	rule := func(which *bool, on bool) { builtFake(t, f, "b.rs"); *which = on }
	// without leaving out where nothing is, the deleted file comes back outside
	rule(&modDropMissing, false)
	f.m.dropMods(Rust)
	if got := keys(); !slices.Contains(got, "outside:gone@2") {
		t.Errorf("control of the deleted file: %q", got)
	}
	rule(&modDropMissing, true)
	// control: review 1's rule
	rule(&modMissingWide, true)
	f.m.dropMods(Rust)
	ctrl := keys()
	rule(&modMissingWide, false)
	if !slices.Equal(ctrl, []string{"b.rs@3"}) {
		t.Errorf("control: with review 1's rule the link's import should vanish, got %q", ctrl)
	}
	t.Logf("link kept outside: %q; control (review 1's rule): %q", got, ctrl)
}

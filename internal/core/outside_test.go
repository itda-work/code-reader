package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/trust"
)

// libraryCore has a trusted folder open where the definition of json.dumps can
// be asked. ty is the only program there is: no question reaches Claude Code.
func libraryCore(t *testing.T) (c *Core, dir string, dumps lsp.Position) {
	t.Helper()
	ty := lookTool(t, "ty")
	base := realTemp(t)
	bin, home := filepath.Join(base, "bin"), filepath.Join(base, "home")
	dir = filepath.Join(base, "tea")
	write(t, home, map[string]string{".keep": ""}, 0o644)
	write(t, bin, map[string]string{".keep": ""}, 0o644)
	write(t, dir, map[string]string{"a.py": "import json\n\nx = json.dumps(1)\n", "pyproject.toml": "[project]\nname = \"tea\"\nversion = \"0.1.0\"\n"}, 0o644)
	if err := os.Symlink(ty, filepath.Join(bin, "ty")); err != nil {
		t.Fatal(err)
	}
	gitInit(t, dir)
	t.Setenv("HOME", home)
	c = New(Options{Name: "reader", DataDir: filepath.Join(base, "data"), FontCandidates: []fonts.Candidate{},
		Finder: &lsp.Finder{PathEnv: bin, Only: true}, ConfirmTrust: func(q TrustQuestion) (string, error) { return q.Yes, nil }})
	t.Cleanup(c.Close)
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	return c, dir, lsp.Position{Line: 3, Col: 9}
}

// openLibrary asks for the definition until the library's file is open.
func openLibrary(t *testing.T, c *Core, at lsp.Position) outside.Source {
	t.Helper()
	for t0 := time.Now(); time.Since(t0) < 30*time.Second; time.Sleep(20 * time.Millisecond) {
		a, err := c.Definition("a.py", at.Line, at.Col)
		if err != nil {
			t.Fatal(err)
		}
		if a.State != lsp.AnswerFinal {
			continue
		}
		if len(a.Items) != 1 || a.Items[0].Source == nil {
			t.Fatalf("%+v", a)
		}
		return *a.Items[0].Source
	}
	t.Fatal("no answer")
	return outside.Source{}
}

// Trust taken back while a library's file is read: what was read is not given.
func TestReadOutsideWhileTrustGoes(t *testing.T) {
	c, _, at := libraryCore(t)
	src := openLibrary(t, c, at)
	if _, err := c.ReadOutside(src.Path); err != nil {
		t.Fatalf("control: %v", err)
	}
	// The trust file is a pipe for the first look at it, which finds trust. The
	// file without it is in its place before that look has ended.
	file := filepath.Join(c.dataDir, trust.FileName)
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file+".none", []byte(`{"version":1,"folders":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file, file+".was"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(file, 0o600); err != nil {
		t.Fatal(err)
	}
	told := make(chan error, 1)
	go func() {
		w, err := os.OpenFile(file, os.O_WRONLY, 0) // waits for the look
		if err == nil {
			_, err = w.Write(good)
			err = errors.Join(err, os.Rename(file+".none", file), w.Close())
		}
		told <- err
	}()
	f, err := c.ReadOutside(src.Path)
	if e := <-told; e != nil {
		t.Fatal(e)
	}
	if !errors.Is(err, lsp.ErrNotTrusted) || f.Content != "" {
		t.Errorf("%v, %d bytes", err, len(f.Content))
	}
}

// A library's file that is open: what a script in the web view can do with its
// path. Reading and the six questions work (the control); every other method that
// takes a path refuses it. A new method has to be put in one of the lists.
func TestOutsideStaysOutside(t *testing.T) {
	c, dir, at := libraryCore(t)
	src := openLibrary(t, c, at)
	p := src.Path
	f, err := c.ReadOutside(p)
	if err != nil || !strings.Contains(f.Content, "def dumps(") || f.Outside == nil || src.Label != "Python 타입 선언 (typeshed)" {
		t.Fatalf("control: %+v %v", src, err)
	}
	line := 1 + strings.Count(f.Content[:strings.Index(f.Content, "def dumps(")], "\n")
	const col = len("def ")

	final := func(what string, s lsp.AnswerState, reason string, err error) {
		t.Helper()
		if s != lsp.AnswerFinal || err != nil {
			t.Errorf("control: %s in the library: %s %q %v", what, s, reason, err)
		}
	}
	d, err := c.Definition(p, line, col)
	final("Definition", d.State, d.Reason, err)
	r, err := c.References(p, line, col)
	final("References", r.State, r.Reason, err)
	if !slices.ContainsFunc(r.Items, func(l lsp.Location) bool { return l.Path == "a.py" }) {
		t.Errorf("uses: %+v", r.Items)
	}
	if im, err := c.Implementation(p, line, col); err != nil || im.State != lsp.AnswerFinal && im.State != lsp.AnswerUnavailable {
		t.Errorf("Implementation: %+v %v", im, err)
	}
	h, err := c.Hover(p, line, col)
	final("Hover", h.State, h.Reason, err)
	g, err := c.Highlights(p, line, col)
	final("Highlights", g.State, g.Reason, err)
	o, err := c.Outline(p)
	final("Outline", o.State, o.Reason, err)
	if h.Text == "" || g.Hash != f.Hash || len(g.Items) == 0 || len(o.Symbols) == 0 {
		t.Errorf("control: %q %d %d", h.Text, len(g.Items), len(o.Symbols))
	}

	set, err := c.Changes("")
	if err != nil || set.State != changes.OK {
		t.Fatalf("control: %+v %v", set, err)
	}
	rejected := func(err error) string {
		if errors.Is(err, repo.ErrRejected) {
			return ""
		}
		return "error " + errText(err)
	}
	state := func(s lsp.AnswerState, err error) string {
		if err == nil && s == lsp.AnswerUnavailable {
			return ""
		}
		return string(s) + " " + errText(err)
	}
	refuse := map[string]func(p string) string{ // "" when it refuses
		"ReadFile":  func(p string) string { _, err := c.ReadFile(p); return rejected(err) },
		"ReadImage": func(p string) string { _, err := c.ReadImage(p); return rejected(err) },
		"WatchFile": func(p string) string { return rejected(c.WatchFile(p, f.Hash)) },
		"WatchSide": func(p string) string { return rejected(c.WatchSide(p, f.Hash)) },
		"SetPlaces": func(p string) string {
			if err := c.SetPlaces(dir, places.Places{Tabs: []places.Tab{{Path: p}}, Active: p, Side: p, Files: []places.File{{Path: p, Line: 1}}}); err != nil {
				return ""
			}
			if got, _ := c.Places(); len(got.Tabs)+len(got.Files) != 0 || got.Active+got.Side != "" {
				return "kept"
			}
			return ""
		},
		"UseCounts": func(p string) string {
			a, err := c.UseCounts(p, []lsp.Position{{Line: line, Col: col}})
			return state(a.Counts[0].State, err)
		},
		"Calls":      func(p string) string { a, err := c.Calls(p, line, col, "", "in"); return state(a.State, err) },
		"Types":      func(p string) string { a, err := c.Types(p, line, col, "", "in"); return state(a.State, err) },
		"InlayTypes": func(p string) string { a, err := c.InlayTypes(p, 1, 9); return state(a.State, err) },
		"Semantic":   func(p string) string { a, err := c.Semantic(p); return state(a.State, err) },
		"Modules": func(p string) string {
			a, err := c.Modules("python", p, "out")
			if err != nil || len(a.Edges)+len(a.Files) == 0 {
				return ""
			}
			return "a picture"
		},
		"Problems": func(p string) string {
			a, err := c.Problems(p)
			if err == nil && len(a.Items) == 0 && a.File == lsp.CoverNone {
				return ""
			}
			return string(a.State) + " " + errText(err)
		},
		"LastAuthors": func(p string) string {
			a, err := c.LastAuthors(p, f.Hash, []author.Decl{{Line: 1, End: 1}})
			if err != nil || a.State != author.Final {
				return ""
			}
			return string(a.State)
		},
		"ChangeText": func(p string) string {
			v, err := c.ChangeText(set.ID, p)
			if err != nil || v.Old == nil && v.New == nil {
				return ""
			}
			return "a text"
		},
		"ChangeReasons": func(p string) string {
			v, err := c.ChangeReasons(set.ID, p, f.Hash, "", []changes.Hunk{{NewFrom: 1, NewTo: 1}})
			if err != nil || v.State != changes.OK {
				return ""
			}
			return "reasons"
		},
		"KnownReasons": func(p string) string {
			v, err := c.KnownReasons(set.ID, p, f.Hash, []ReasonRow{{Hunks: []changes.Hunk{{NewFrom: 1, NewTo: 1}}, Groups: []changes.ReasonGroup{{Hunks: []int{0}}}}})
			if err != nil || v.State != changes.OK {
				return ""
			}
			return "reasons"
		},
		"AskReasons": func(p string) string {
			c.SetChatPanel(settings.ChatPanel{ReasonsNoticed: true})
			_, err := c.AskReasons(set.ID, p, f.Hash, []ReasonRow{{Hunks: []changes.Hunk{{NewFrom: 1, NewTo: 1}}, Groups: []changes.ReasonGroup{{Hunks: []int{0}}}}})
			if err != nil {
				return ""
			}
			return "reasons"
		},
		"ReadText": func(p string) string {
			v, err := c.ReadText(set.ID, p, "")
			if err != nil || v == nil {
				return ""
			}
			return "a text"
		},
		"SetRead": func(p string) string {
			if v, err := c.SetRead(set.ID, p, f.Hash, map[string][]string{"": {f.Hash}}, false); err == nil && v == "saved" {
				return v
			}
			return ""
		},
		"ReadMarks": func(p string) string {
			if m, err := c.ReadMarks(set.ID, []string{p}); err == nil && len(m[p]) != 0 {
				return "marks"
			}
			return ""
		},
		"ChatAttach": func(p string) string {
			_, err := c.ChatAttach(chat.Question{Text: "a", Path: p, Hash: f.Hash, Visible: &chat.Lines{From: 1, To: 9},
				Selection: &chat.Selection{From: 1, To: 2}})
			return rejected(err)
		},
		"ChatAsk": func(p string) string {
			_, err := c.ChatAsk(chat.Question{Text: "a", Path: p, Hash: f.Hash, Visible: &chat.Lines{From: 1, To: 9}})
			return rejected(err)
		},
		"CheckPlaces": func(p string) string {
			got, err := c.CheckPlaces([]chat.Place{{Path: p, From: line, To: line}})
			if b, _ := json.Marshal(got); err != nil || strings.Contains(string(b), "dumps") || slices.ContainsFunc(got, func(x chat.Checked) bool { return x.OK }) {
				return string(b)
			}
			return ""
		},
	}
	takesIt := []string{"ReadOutside", "Definition", "References", "Implementation", "Outline", "Hover", "Highlights"}
	noFile := []string{"OpenRepo" /* a folder, by its own rule */, "PickRepo", "CurrentRepo", "RecentRepos", "ListFiles", "Places", "Search", "CancelSearch", "Trust", "SetTrust",
		"Languages", "Symbols", "FolderProblems", "CheckNow", "Changes", "CommitChanges", "RecentCommits", "KeptTexts", "ClearTexts", "SetBase", "WatchChanges",
		"StopReasons", "ChatState", "ChatStop", "ChatNew", "ChatResume", "Info", "Typography", "Inlays", "SetInlays", "View", "SetView", "Screen", "SetCodeSize", "SetReopen",
		"ChatPanel", "SetChatPanel", "SettingsInfo", "CopySettingsPath", "SetTitle", "DragWindow"}
	for _, m := range screenMay {
		if refuse[m] == nil && !slices.Contains(takesIt, m) && !slices.Contains(noFile, m) {
			t.Errorf("%s: can it be given a path outside the folder?", m)
		}
	}
	for name, ask := range refuse {
		if said := ask(p); said != "" {
			t.Errorf("%s takes a path outside: %s", name, said)
		}
		if _, err := c.ReadOutside(p); err != nil {
			t.Fatalf("control: closed by %s: %v", name, err)
		}
	}
	// and in the folder they do answer, for as far as it says something here
	for _, name := range []string{"ReadFile", "WatchFile", "WatchSide", "UseCounts", "InlayTypes", "Semantic", "ChatAttach", "SetPlaces"} {
		if name == "ChatAttach" { // it names its content too
			a, _ := c.ReadFile("a.py")
			if got, err := c.ChatAttach(chat.Question{Text: "a", Path: "a.py", Hash: a.Hash, Visible: &chat.Lines{From: 1, To: 2}}); err != nil || got.Visible == nil {
				t.Errorf("control: %+v %v", got, err)
			}
			continue
		}
		if refuse[name]("a.py") == "" {
			t.Errorf("control: %s refuses a file of the folder too", name)
		}
	}
}

func errText(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}

// Another folder closes what the one before had opened, trusted or not, and so
// does taking trust back.
func TestOutsideCloses(t *testing.T) {
	c, dir, at := libraryCore(t)
	src := openLibrary(t, c, at)
	read := func() error { _, err := c.ReadOutside(src.Path); return err }
	if err := read(); err != nil {
		t.Fatalf("control: %v", err)
	}
	other := filepath.Join(filepath.Dir(dir), "other")
	write(t, other, map[string]string{"b.py": "x = 1\n"}, 0o644)
	if _, err := pickAndOpen(t, c, other); err != nil {
		t.Fatal(err)
	}
	if err := read(); !errors.Is(err, lsp.ErrNotTrusted) {
		t.Errorf("in another folder: %v", err)
	}
	if _, err := c.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	if err := read(); !errors.Is(err, outside.ErrNotNamed) {
		t.Errorf("in another folder that is trusted: %v", err)
	}
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if err := read(); !errors.Is(err, outside.ErrNotNamed) {
		t.Errorf("back in the first folder: %v", err)
	}
	if again := openLibrary(t, c, at); again.Rel != src.Rel || read() != nil {
		t.Errorf("control: an answer opens it again: %+v %v", again, read())
	}
	if _, err := c.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if err := read(); !errors.Is(err, lsp.ErrNotTrusted) {
		t.Errorf("trust taken back: %v", err)
	}
	if _, err := c.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	if err := read(); !errors.Is(err, outside.ErrNotNamed) {
		t.Errorf("trusted again: %v", err)
	}
}

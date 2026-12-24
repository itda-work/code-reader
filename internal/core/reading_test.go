package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
)

// realTemp is a temporary folder by its real path, as OpenRepo wants it.
func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Every new question without a server: it says why, starts nothing, and never
// looks like a complete answer of nothing.
func TestQuestionsWithoutServer(t *testing.T) {
	dir, data := realTemp(t), t.TempDir()
	write(t, dir, map[string]string{"a.rs": "fn a() {}\n", "a.py": "x = 1\n", "a.go": "package a\n", "a.ts": "let x = 1;\n", "a.svelte": "<p/>\n", "a.md": "# a\n"}, 0o644)
	c := New(Options{DataDir: data, Args: []string{dir}, FontCandidates: []fonts.Candidate{}, Finder: &lsp.Finder{Only: true}})
	t.Cleanup(c.Close)
	if _, err := c.Hover("a.rs", 1, 3); err != ErrNoRepo {
		t.Errorf("without a folder: %v", err)
	}
	if _, err := c.Problems("a.rs"); err != ErrNoRepo {
		t.Errorf("without a folder: %v", err)
	}
	if _, err := c.OpenRepo(dir); err != nil {
		t.Fatal(err)
	}
	check := func(trusted bool) {
		t.Helper()
		for _, p := range []string{"a.rs", "a.py", "a.go", "a.ts", "a.svelte", "a.md", "../a.rs", dir + "/a.rs"} {
			h, err := c.Hover(p, 1, 3)
			if err != nil || h.State != lsp.AnswerUnavailable || h.Reason == "" || h.Places == nil || h.Text != "" {
				t.Errorf("trusted %v: Hover(%s): %+v %v", trusted, p, h, err)
			}
			g, err := c.Highlights(p, 1, 3)
			if err != nil || g.State != lsp.AnswerUnavailable || g.Reason == "" || g.Items == nil {
				t.Errorf("trusted %v: Highlights(%s): %+v %v", trusted, p, g, err)
			}
			e, err := c.Problems(p)
			if err != nil || e.State != lsp.CheckMissing && (trusted || e.State != lsp.CheckUntrusted) || e.Reason == "" || e.Items == nil || e.File != lsp.CoverNone || e.CheckedAt != 0 {
				t.Errorf("trusted %v: Problems(%s): %+v %v", trusted, p, e, err)
			}
		}
		for _, l := range []string{"rust", "python", "go", "typescript", "svelte", "", "made-up"} {
			e, err := c.FolderProblems(l)
			if err != nil || e.State != lsp.CheckMissing && (trusted || e.State != lsp.CheckUntrusted) || e.Reason == "" || e.Items == nil {
				t.Errorf("trusted %v: FolderProblems(%s): %+v %v", trusted, l, e, err)
			}
			if err := c.CheckNow(l); err == nil {
				t.Errorf("trusted %v: CheckNow(%s) says it runs", trusted, l)
			}
			m, err := c.Modules(l, ".", "out")
			if err != nil || m.State != lsp.AnswerUnavailable || m.Reason == "" || m.Edges == nil || m.Files == nil {
				t.Errorf("trusted %v: Modules(%s): %+v %v", trusted, l, m, err)
			}
		}
		if n := children(t); len(n) != 0 {
			t.Errorf("trusted %v: started %v", trusted, n)
		}
	}
	check(false)
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	check(true)

	// switched off while the folder is open
	v := c.View()
	v.Problems = settings.ProblemsOff
	if _, err := c.SetView(v); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Problems("a.rs"); e.State != lsp.CheckOff {
		t.Errorf("off: %+v", e)
	}
	v.Problems = "always"
	if got, err := c.SetView(v); err == nil || got.Problems != settings.ProblemsOff {
		t.Errorf("%+v %v", got, err)
	}
}

// No answer has named a place outside, so nothing outside is read, there or not.
func TestReadOutsideRefuses(t *testing.T) {
	dir, other := realTemp(t), realTemp(t)
	write(t, dir, map[string]string{"a.rs": "fn a() {}\n"}, 0o644)
	write(t, other, map[string]string{"lib.rs": "secret\n"}, 0o644)
	c := New(Options{DataDir: t.TempDir(), Args: []string{dir}, FontCandidates: []fonts.Candidate{}, Finder: &lsp.Finder{Only: true}})
	t.Cleanup(c.Close)
	if _, err := c.ReadOutside(other + "/lib.rs"); err != ErrNoRepo {
		t.Error(err)
	}
	c.OpenRepo(dir)
	if b, err := os.ReadFile(other + "/lib.rs"); err != nil || string(b) != "secret\n" {
		t.Fatalf("control: there is nothing to refuse: %q %v", b, err)
	}
	refused := func(want error) {
		t.Helper()
		for _, p := range []string{other + "/lib.rs", other + "/gone.rs", "/etc/hosts", "a.rs", dir + "/a.rs", "../x", ""} {
			if f, err := c.ReadOutside(p); !errors.Is(err, want) || f.Content != "" || f.Size != 0 {
				t.Errorf("%q: %+v %v", p, f, err)
			}
		}
	}
	refused(lsp.ErrNotTrusted)
	c.trust.Set(dir, true)
	refused(outside.ErrNotNamed)
}

func TestReadImageAndText(t *testing.T) {
	dir := realTemp(t)
	gif := "GIF89a\x01\x00\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"
	write(t, dir, map[string]string{"dot.gif": gif}, 0o644)
	c := New(Options{DataDir: t.TempDir(), Args: []string{dir}, FontCandidates: []fonts.Candidate{}})
	t.Cleanup(c.Close)
	if _, err := c.ReadImage("dot.gif"); err != ErrNoRepo {
		t.Error(err)
	}
	c.OpenRepo(dir)
	if img, err := c.ReadImage("dot.gif"); err != nil || img.Reason != "" || string(img.Data) != gif || img.Width != 1 {
		t.Errorf("%+v %v", img, err)
	}
	if _, err := c.ReadImage(dir + "/dot.gif"); !errors.Is(err, repo.ErrRejected) {
		t.Error(err)
	}
}

func TestPlaces(t *testing.T) {
	base := realTemp(t)
	dir, other, data := filepath.Join(base, "tea"), filepath.Join(base, "other"), filepath.Join(base, "data")
	write(t, dir, map[string]string{"a.rs": "a\n", "b.rs": "b\n", "gone.rs": "x\n", "sub/c.rs": "c\n"}, 0o644)
	write(t, other, map[string]string{"secret.txt": "s\n"}, 0o644)
	if err := os.Symlink(filepath.Join(other, "secret.txt"), filepath.Join(dir, "out.txt")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "out.txt")); err != nil || string(b) != "s\n" {
		t.Fatalf("control: the link does not lead out: %q %v", b, err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.rs"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(Options{DataDir: data, Args: []string{dir}, FontCandidates: []fonts.Candidate{}})
	t.Cleanup(c.Close)
	if _, err := c.Places(); err != ErrNoRepo {
		t.Error(err)
	}
	if err := c.SetPlaces(dir, places.Places{}); err != ErrNoRepo {
		t.Error(err)
	}
	c.OpenRepo(dir)
	before := treeHash(t, dir)
	p := places.Places{Tabs: []places.Tab{{Path: "a.rs", Keep: true}, {Path: "gone.rs"}, {Path: "sub"}, {Path: "pipe.rs"}, {Path: "out.txt"}, {Path: "../other/secret.txt"},
		{Path: other + "/secret.txt"}, {Path: "never.rs"}, {Path: "sub/c.rs"}}, Active: "gone.rs", Side: "b.rs"}
	for _, x := range p.Tabs {
		p.Files = append(p.Files, places.File{Path: x.Path, Line: 3})
	}
	if err := c.SetPlaces(dir, p); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "gone.rs"), filepath.Join(base, "gone.rs")); err != nil {
		t.Fatal(err)
	}
	got, err := c.Places()
	if err != nil || !slices.Equal(got.Tabs, []places.Tab{{Path: "a.rs", Keep: true}, {Path: "sub/c.rs"}}) || got.Active != "" || got.Side != "b.rs" || len(got.Files) != 2 || got.Files[1].Line != 3 {
		t.Errorf("%+v %v", got, err)
	}
	files, _ := filepath.Glob(filepath.Join(data, "places", "*.json"))
	if len(files) != 1 {
		t.Fatalf("%q", files)
	}
	raw, _ := os.ReadFile(files[0])
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), base) {
		t.Errorf("a place outside is kept: %s", raw)
	}

	// said late, for a folder that is not open: nothing of it is kept anywhere
	for _, root := range []string{other, "", dir + "/", filepath.Join(dir, "sub")} {
		if err := c.SetPlaces(root, places.Places{Tabs: []places.Tab{{Path: "late.rs"}}}); err != nil {
			t.Errorf("%q: %v", root, err)
		}
	}
	if again, _ := os.ReadFile(files[0]); string(again) != string(raw) {
		t.Errorf("written over: %s", again)
	}
	if n, _ := filepath.Glob(filepath.Join(data, "places", "*.json")); len(n) != 1 {
		t.Errorf("%q", n)
	}
	if err := os.Rename(filepath.Join(base, "gone.rs"), filepath.Join(dir, "gone.rs")); err != nil {
		t.Fatal(err)
	}
	after := treeHash(t, dir)
	delete(before, ".") // its time moved with gone.rs
	delete(after, ".")
	if d := treeDiff(before, after); d != "" {
		t.Errorf("the folder changed: %s", d)
	}
}

// Which folder opens by itself, start after start with the same data.
func TestReopen(t *testing.T) {
	base := realTemp(t)
	at := func(n string) string { return filepath.Join(base, n) }
	for _, n := range []string{"first", "last"} {
		write(t, at(n), map[string]string{"a.rs": "a\n"}, 0o644)
	}
	start := func(args ...string) *Core {
		t.Helper()
		return New(Options{DataDir: at("data"), Args: args, FontCandidates: []fonts.Candidate{}})
	}
	want := func(c *Core, folder string) {
		t.Helper()
		if got := c.Info().Reopen; got != folder {
			t.Errorf("reopen %q, want %q", got, folder)
		}
	}
	c := start()
	want(c, "")
	pickAndOpen(t, c, at("first"))
	pickAndOpen(t, c, at("last"))
	want(c, "") // one is open
	if err := c.SetPlaces(at("last"), places.Places{}); err != nil {
		t.Fatal(err)
	}
	c.Close()

	c = start()
	want(c, at("last"))
	want(c, at("last")) // the page may ask again
	want(start(at("first")), "")
	want(start("-flag", at("first")), "")

	// it opens, and the app ends before the screen is at rest: closed in good
	// order or not makes no difference
	if _, err := c.OpenRepo(c.Info().Reopen); err != nil {
		t.Fatalf("the folder the app named cannot be opened: %v", err)
	}
	c.Close()
	want(start(), "")         // skipped
	want(start(), at("last")) // once

	// a late word about another folder does not count
	c = start()
	pickAndOpen(t, c, at("last"))
	c.SetPlaces(at("first"), places.Places{})
	want(start(), "")
	c.SetPlaces(at("last"), places.Places{})
	want(start(), at("last"))

	// a folder that cannot be opened is not an opening that did not end
	pickAndOpen(t, c, at("nowhere"))
	want(start(), at("last"))

	if s, err := c.SetReopen(false); err != nil || s.Reopen {
		t.Errorf("%+v %v", s, err)
	}
	want(start(), "")
	if s, err := c.SetReopen(true); err != nil || !s.Reopen {
		t.Errorf("%+v %v", s, err)
	}
	want(start(), at("last"))
	c.Close()

	// gone, or a link to elsewhere now: that is seen when it is opened, for the
	// disk is not asked before; nothing is opened in its place, also when the
	// link leads to a folder that was chosen, too
	refuse := func(why error, says string) {
		t.Helper()
		c := start()
		want(c, at("last"))
		if _, err := c.OpenRepo(at("last")); !errors.Is(err, why) || err.Error() != says || c.CurrentRepo() != nil {
			t.Errorf("%v, open %v, want %v", err, c.CurrentRepo(), says)
		}
		want(start(), at("last")) // it is not an opening that did not end
	}
	if err := os.Rename(at("last"), at("away")); err != nil {
		t.Fatal(err)
	}
	refuse(fs.ErrNotExist, "폴더가 없습니다")
	if err := os.Mkdir(at("last"), 0); err != nil {
		t.Fatal(err)
	}
	refuse(fs.ErrPermission, "읽을 권한이 없습니다")
	if err := os.Remove(at("last")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("first"), at("last")); err != nil {
		t.Fatal(err)
	}
	refuse(ErrNotChosen, ErrNotChosen.Error())
	c = start(at("last")) // control: named by the user now, the link is followed
	t.Cleanup(c.Close)
	if info, err := c.OpenRepo(at("last")); err != nil || info.Path != at("first") {
		t.Errorf("%+v %v", info, err)
	}
}

// Folders asked for one over the other, on disks of different speed: what the
// user picked last stays, with everything that belongs to it.
func TestOvertaken(t *testing.T) {
	base := realTemp(t)
	at := func(n string) string { return filepath.Join(base, n) }
	for _, n := range []string{"slow", "quick", "last"} {
		write(t, at(n), map[string]string{"main.rs": "1\n"}, 0o644)
	}
	store := settings.NewStore(at("data"))
	for _, n := range []string{"last", "quick", "slow"} {
		if _, err := store.AddRecent(at(n)); err != nil {
			t.Fatal(err)
		}
	}
	c := New(Options{DataDir: at("data"), FontCandidates: []fonts.Candidate{}, WatchInterval: 10 * time.Millisecond})
	t.Cleanup(c.Close)
	ev := &pathLog{}
	c.SetEmitter(ev)
	asked, answer := make(chan bool), make(chan bool)
	c.open = func(dir string) (*repo.Repo, error) {
		if dir == at("slow") {
			asked <- true
			<-answer
		}
		return repo.Open(dir)
	}
	begin := func() chan error { // the slow one, up to where its disk is asked
		done := make(chan error, 1)
		go func() {
			_, err := c.OpenRepo(at("slow"))
			done <- err
		}()
		<-asked
		return done
	}
	open := func(name string, want error) {
		t.Helper()
		if _, err := c.OpenRepo(at(name)); !errors.Is(err, want) {
			t.Fatalf("%s: %v, want %v", name, err, want)
		}
	}
	is := func(name string, first ...string) {
		t.Helper()
		if now := c.CurrentRepo(); now == nil || now.Path != at(name) {
			t.Errorf("open: %v, want %s", now, name)
		}
		if got := c.RecentRepos(); filepath.Base(got[0]) != name {
			t.Errorf("recent: %v, want %s first", got, name)
		}
	}

	done := begin()
	if got := places.LeftOpening(at("data")); got != at("slow") {
		t.Errorf("marked %q while its disk is asked", got)
	}
	open("quick", nil)
	f, _ := c.ReadFile("main.rs")
	c.WatchFile("main.rs", f.Hash)
	answer <- true
	if err := <-done; !errors.Is(err, ErrOvertaken) {
		t.Errorf("the slow one: %v", err)
	}
	is("quick")
	if err := c.SetPlaces(at("quick"), places.Places{}); err != nil {
		t.Error(err)
	}
	if got := places.LeftOpening(at("data")); got != "" {
		t.Errorf("still marked: %q", got)
	}
	write(t, at("quick"), map[string]string{"main.rs": "two\n"}, 0o644)
	for t0 := time.Now(); ev.main.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Since(t0) > 2*time.Second {
			t.Fatal("the file on screen is not watched any more")
		}
	}

	// one asked for later that cannot be opened takes nothing from the slow one
	done = begin()
	open("nowhere", ErrNotChosen)
	answer <- true
	if err := <-done; err != nil {
		t.Errorf("control: the slow one alone: %v", err)
	}
	is("slow")

	// it is not over when the later one is: a third one counts as well
	done = begin()
	open("quick", nil)
	open("last", nil)
	answer <- true
	if err := <-done; !errors.Is(err, ErrOvertaken) {
		t.Errorf("the slow one: %v", err)
	}
	is("last")
}

// Switched while the settings cannot be saved: it holds until the app ends, in
// the next folder too.
func TestViewNotSaved(t *testing.T) {
	base := realTemp(t)
	for _, n := range []string{"one", "two"} {
		write(t, filepath.Join(base, n), map[string]string{"a.rs": "fn a() {}\n"}, 0o644)
	}
	data := filepath.Join(base, "data")
	c := New(Options{DataDir: data, FontCandidates: []fonts.Candidate{}, Finder: &lsp.Finder{Only: true}})
	t.Cleanup(c.Close)
	is := func(off bool) {
		t.Helper()
		if e, err := c.Problems("a.rs"); err != nil || (e.State == lsp.CheckOff) != off {
			t.Errorf("off %v: %+v %v", off, e, err)
		}
	}
	pickAndOpen(t, c, filepath.Join(base, "one"))
	is(false)
	file := filepath.Join(data, settings.FileName)
	good, _ := os.ReadFile(file)
	os.WriteFile(file, []byte("{"), 0o600) // one that does not parse is not written over
	v := c.View()
	v.Problems = settings.ProblemsOff
	if _, err := c.SetView(v); err == nil {
		t.Fatal("control: it was saved")
	}
	is(true)
	os.WriteFile(file, good, 0o600)
	pickAndOpen(t, c, filepath.Join(base, "two"))
	is(true)
	v.Problems = settings.ProblemsAuto
	if _, err := c.SetView(v); err != nil {
		t.Fatal(err)
	}
	is(false)
}

func TestScreenSettings(t *testing.T) {
	data := t.TempDir()
	write(t, data, map[string]string{settings.FileName: `{"version":1,"languageServers":{"python":{"command":"/opt/ty","args":["server"]},"zig":{"command":"zls"}},
		"chat":{"command":"/opt/claude","model":"m"}}`}, 0o600)
	c := New(Options{DataDir: data, FontCandidates: []fonts.Candidate{}})
	t.Cleanup(c.Close)
	if s := c.Screen(); s != (ScreenSettings{Reopen: true}) {
		t.Errorf("%+v", s)
	}
	if s, err := c.SetCodeSize(20); err != nil || s.CodeSize != 20 {
		t.Errorf("%+v %v", s, err)
	}
	if s, err := c.SetCodeSize(99); err == nil || s.CodeSize != 20 {
		t.Errorf("%+v %v", s, err)
	}
	in := c.SettingsInfo()
	want := SettingsInfo{Path: filepath.Join(data, settings.FileName), ChatCommand: "/opt/claude", ChatModel: "m", ChatLanguage: "한국어"}
	for _, l := range lsp.Langs {
		s := ServerInfo{Language: string(l)}
		if l == lsp.Python {
			s.Command, s.Args = "/opt/ty", []string{"server"}
		}
		want.Servers = append(want.Servers, s)
	}
	want.Servers = append(want.Servers, ServerInfo{Language: "zig", Command: "zls"})
	if !reflect.DeepEqual(in, want) || c.SettingsPath() != in.Path {
		t.Errorf("%+v", in)
	}
	// edited while the app runs
	os.WriteFile(in.Path, []byte(`{"chat":`), 0o600)
	if in := c.SettingsInfo(); in.Problem == "" || in.ChatCommand != "" || len(in.Servers) == 0 {
		t.Errorf("%+v", in)
	}
}

// Whatever the setters are given, the commands, the font file and the recent
// folders in the settings file stay as the user wrote them.
func TestScreenCannotChangeCommands(t *testing.T) {
	data := t.TempDir()
	write(t, data, map[string]string{settings.FileName: `{"version":1,"typography":{"fontPath":"/fonts/mine.ttf","fontSize":14},"recentRepos":["/work/tea"],
		"languageServers":{"rust":{"command":"/opt/ra"}},"chat":{"command":"/opt/claude","model":"m","language":"English"}}`}, 0o600)
	c := New(Options{DataDir: data, FontCandidates: []fonts.Candidate{}})
	t.Cleanup(c.Close)
	kept := func() settings.Settings {
		st, err := c.store.Load()
		if err != nil {
			t.Fatal(err)
		}
		return settings.Settings{Typography: st.Typography, RecentRepos: st.RecentRepos, LanguageServers: st.LanguageServers, Chat: st.Chat}
	}
	before := kept()
	const evil = "/tmp/evil"
	for name, call := range map[string]func(){
		"SetInlays": func() { c.SetInlays(settings.Inlays{}) },
		"SetView": func() {
			c.SetView(settings.View{Problems: settings.ProblemsManual})
			c.SetView(settings.View{Problems: evil})
		},
		"SetChatPanel": func() { c.SetChatPanel(settings.ChatPanel{Width: 1 << 40, Open: true}) },
		"SetCodeSize":  func() { c.SetCodeSize(30); c.SetCodeSize(-30) },
		"SetReopen":    func() { c.SetReopen(false) },
		"SetPlaces":    func() { c.SetPlaces(evil, places.Places{Tabs: []places.Tab{{Path: evil}}}) },
		"SetBase":      func() { c.SetBase(evil) },
		"SetRead":      func() { c.SetRead(0, evil, evil, nil, false) },
		"SetTrust":     func() { c.SetTrust(true) },
		"OpenRepo":     func() { c.OpenRepo("/") },
		"CheckNow":     func() { c.CheckNow(evil) },
	} {
		call()
		if now := kept(); !reflect.DeepEqual(now, before) {
			t.Fatalf("%s changed them: %+v", name, now)
		}
	}
	// every Set method of App is tried, but the title of the window
	for _, m := range screenMay {
		if strings.HasPrefix(m, "Set") && m != "SetTitle" && m != "SettingsInfo" {
			src, _ := os.ReadFile("reading_test.go")
			if !strings.Contains(string(src), `"`+m+`": `) {
				t.Errorf("%s is not tried here", m)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(data, settings.FileName)); strings.Contains(string(b), "evil") || !strings.Contains(string(b), `"codeSize": 30`) {
		t.Errorf("control: the setters did nothing, or too much: %s", b)
	}
}

// pathLog counts file:changed events by path.
type pathLog struct{ main, side atomic.Int32 }

func (e *pathLog) Emit(name string, data any) {
	if ch, ok := data.(FileChanged); ok && name == EventFileChanged {
		if ch.Path == "main.rs" {
			e.main.Add(1)
		} else {
			e.side.Add(1)
		}
	}
}

func TestWatchSide(t *testing.T) {
	dir := realTemp(t)
	write(t, dir, map[string]string{"main.rs": "1\n", "side.rs": "1\n"}, 0o644)
	c := New(Options{DataDir: t.TempDir(), Args: []string{dir}, FontCandidates: []fonts.Candidate{}, WatchInterval: 10 * time.Millisecond})
	t.Cleanup(c.Close)
	ev := &pathLog{}
	c.SetEmitter(ev)
	if err := c.WatchSide("side.rs", ""); err != ErrNoRepo {
		t.Error(err)
	}
	if err := c.WatchSide("", ""); err != nil {
		t.Error(err)
	}
	c.OpenRepo(dir)
	hash := func(p string) string { f, _ := c.ReadFile(p); return f.Hash }
	c.WatchFile("main.rs", hash("main.rs"))
	if err := c.WatchSide("side.rs", hash("side.rs")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../x", "/etc/hosts", dir + "/side.rs"} {
		if err := c.WatchSide(p, ""); !errors.Is(err, repo.ErrRejected) {
			t.Errorf("%s: %v", p, err)
		}
	}
	told := func(n *atomic.Int32, want int32) bool {
		for t0 := time.Now(); time.Since(t0) < 2*time.Second; time.Sleep(5 * time.Millisecond) {
			if n.Load() >= want {
				return true
			}
		}
		return false
	}
	write(t, dir, map[string]string{"main.rs": "two\n", "side.rs": "two\n"}, 0o644)
	if !told(&ev.main, 1) || !told(&ev.side, 1) {
		t.Fatalf("main %d, side %d", ev.main.Load(), ev.side.Load())
	}
	c.WatchSide("", "")
	n := ev.side.Load()
	write(t, dir, map[string]string{"main.rs": "three\n", "side.rs": "three\n"}, 0o644)
	if !told(&ev.main, 2) {
		t.Error("the main pane is not watched any more")
	}
	time.Sleep(100 * time.Millisecond)
	if ev.side.Load() != n {
		t.Error("the closed side pane is still watched")
	}
}

// A file in the side pane does not stop the history being read for the main
// pane. The control is WatchFile, which does.
func TestWatchSideLeavesAuthors(t *testing.T) {
	dir := realTemp(t)
	write(t, dir, map[string]string{"main.rs": "fn a() {}\n", "side.rs": "fn b() {}\n"}, 0o644)
	gitInit(t, dir)
	// the finder finds nothing: no language server is wanted here
	c := New(Options{DataDir: t.TempDir(), Args: []string{dir}, FontCandidates: []fonts.Candidate{}, Finder: &lsp.Finder{Only: true}})
	t.Cleanup(c.Close)
	if _, err := c.OpenRepo(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.trust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	f, _ := c.ReadFile("main.rs")
	during := func(watch func(rel, hash string) error) author.Answer {
		t.Helper()
		c.authors().Drop() // nothing is answered from memory
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
					watch("side.rs", "")
				}
			}
		}()
		a, err := c.LastAuthors("main.rs", f.Hash, []author.Decl{{Line: 1, End: 1}})
		close(stop)
		<-done
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := during(c.WatchFile); a.State != author.Canceled {
		t.Errorf("control: %+v", a)
	}
	if a := during(c.WatchSide); a.State != author.Final || len(a.Items) != 1 {
		t.Errorf("stopped by the side pane: %+v", a)
	}
}

package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/watch"
)

// The test binary doubles as a fake language server: run with the arguments
// "fake-lsp <mode> <log file>" it speaks LSP on stdin/stdout.
func TestMain(m *testing.M) {
	if len(os.Args) >= 4 && os.Args[1] == "fake-lsp" {
		fakeServer(os.Args[2], os.Args[3])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeServer(mode, logPath string) {
	if mode == "told" {
		toldServer(logPath)
		return
	}
	logf, _ := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	defer logf.Close()
	var lmu sync.Mutex
	logLine := func(s string) {
		lmu.Lock()
		fmt.Fprintln(logf, s)
		lmu.Unlock()
	}
	logLine("start " + mode)
	r := bufio.NewReader(os.Stdin)
	var wmu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		wmu.Lock()
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(b), b)
		wmu.Unlock()
	}
	said := func(quiescent bool, message string) {
		health := map[bool]string{true: "ok", false: "warning"}[message == ""]
		send(map[string]any{"jsonrpc": "2.0", "method": "experimental/serverStatus", "params": map[string]any{"health": health, "quiescent": quiescent, "message": message}})
	}
	var root string
	var held []any // mode "holds": requests that wait for the project
	for {
		msg, err := readMessage(r)
		if err != nil {
			logLine("eof")
			return
		}
		if msg.Method != "" {
			logLine("got " + msg.Method)
		}
		reply := func(result any) {
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
		}
		if mode == "holds" && msg.ID != nil && msg.Method != "" && msg.Method != "initialize" && msg.Method != "shutdown" && held != nil {
			held = append(held, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
			continue
		}
		switch msg.Method {
		case "initialize":
			held = []any{}
			if mode == "noinit" {
				continue
			}
			var p struct {
				RootPath string `json:"rootPath"`
			}
			json.Unmarshal(msg.Params, &p)
			root = p.RootPath
			if strings.HasPrefix(mode, "mods") {
				reply(map[string]any{"capabilities": map[string]any{
					"definitionProvider": true, "documentSymbolProvider": true,
					"semanticTokensProvider": map[string]any{"full": true, "legend": map[string]any{
						"tokenTypes": []string{"namespace", "keyword", "function"}, "tokenModifiers": []string{"declaration"},
					}},
				}, "serverInfo": map[string]any{"name": "fake"}})
				continue
			}
			reply(map[string]any{"capabilities": map[string]any{
				"definitionProvider": true, "referencesProvider": true, "documentSymbolProvider": true,
				"implementationProvider": false, "workspaceSymbolProvider": true,
				"callHierarchyProvider": true,
				"inlayHintProvider":     map[string]any{},
				"semanticTokensProvider": map[string]any{"full": true, "legend": map[string]any{
					"tokenTypes":     []string{"function", "variable", "parameter", "selfParameter", "operator"},
					"tokenModifiers": []string{"declaration", "mutable", "reference"},
				}},
			}, "serverInfo": map[string]any{"name": "fake"}})
		case "initialized":
			// a server-to-client request; the answer is logged
			send(map[string]any{"jsonrpc": "2.0", "id": "c1", "method": "workspace/configuration",
				"params": map[string]any{"items": []any{map[string]any{"section": "fake"}}}})
			send(map[string]any{"jsonrpc": "2.0", "id": "c2", "method": "client/registerCapability",
				"params": map[string]any{"registrations": []any{map[string]any{"id": "w", "method": "workspace/didChangeWatchedFiles",
					"registerOptions": map[string]any{"watchers": []any{map[string]any{"globPattern": "**/*.fk"}}}}}}})
			if strings.HasPrefix(mode, "mods") {
				send(map[string]any{"jsonrpc": "2.0", "method": "experimental/serverStatus",
					"params": map[string]any{"health": "ok", "quiescent": true}})
			}
			if mode == "quiescent" || mode == "slowrefs" {
				// indexing until the test says "test/ready"
				send(map[string]any{"jsonrpc": "2.0", "method": "experimental/serverStatus",
					"params": map[string]any{"health": "ok", "quiescent": false}})
			}
			if mode == "crash" {
				logLine("crashing")
				fmt.Fprintln(os.Stderr, "crash "+strings.Repeat("x", 2000))
				os.Exit(3)
			}
		case "textDocument/definition":
			if mode == "hang" {
				continue
			}
			if strings.HasPrefix(mode, "mods") {
				reply(fakeModDef(root, msg.Params))
				continue
			}
			loc := func(p string, line int) map[string]any {
				return map[string]any{"uri": fileURI(p), "range": map[string]any{
					"start": map[string]any{"line": line, "character": 2}, "end": map[string]any{"line": line, "character": 5}}}
			}
			reply([]any{
				loc(filepath.Join(root, "a.fk"), 1),
				loc(filepath.Join(root, "sub", "b.fk"), 0),
				loc(filepath.Join(root, "escape", "c.fk"), 0), // through a link that leads out
				loc(filepath.Join(root, "..", "outside", "d.fk"), 0),
				loc("/nonexistent/stdlib/lib.rs", 10),
				loc(filepath.Join(root, "a.fk"), 1), // duplicate
			})
		case "test/ready":
			for _, v := range held {
				send(v)
			}
			held = nil
			send(map[string]any{"jsonrpc": "2.0", "method": "experimental/serverStatus",
				"params": map[string]any{"health": "ok", "quiescent": true}})
		case "test/indexing":
			send(map[string]any{"jsonrpc": "2.0", "method": "experimental/serverStatus",
				"params": map[string]any{"health": "ok", "quiescent": false}})
		case "textDocument/references":
			// Asked at line L (0-based): the import on line 0 of x.rs and L+1
			// uses on line 1. Counts thus differ by the asked line.
			if mode == "slowrefs" {
				time.Sleep(400 * time.Millisecond)
			}
			var p struct {
				Position lspPos `json:"position"`
			}
			json.Unmarshal(msg.Params, &p)
			at := func(line, col int) map[string]any {
				return map[string]any{"uri": fileURI(filepath.Join(root, "x.rs")), "range": map[string]any{
					"start": map[string]any{"line": line, "character": col}, "end": map[string]any{"line": line, "character": col + 1}}}
			}
			locs := []any{at(0, 4)}
			for i := 0; i <= p.Position.Line; i++ {
				locs = append(locs, at(1, i))
			}
			reply(locs)
		case "textDocument/semanticTokens/full":
			if strings.HasPrefix(mode, "mods") {
				var p struct {
					TextDocument struct{ URI string } `json:"textDocument"`
				}
				json.Unmarshal(msg.Params, &p)
				pth, _ := uriPath(p.TextDocument.URI)
				logLine("mods tokens " + filepath.Base(pth))
				if mode == "mods-slow" {
					time.Sleep(40 * time.Millisecond)
				}
				reply(map[string]any{"data": fakeModTokens(pth)})
				continue
			}
			// line 2: `mut x` (variable, declaration+mutable), `y` (&mut:
			// parameter, mutable+reference), `+=` (operator, mutable);
			// line 3 col 4: self (selfParameter)
			reply(map[string]any{"data": []int{
				1, 4, 1, 1, 0b011, // variable declaration|mutable -> mutable
				0, 3, 1, 2, 0b110, // parameter mutable|reference (&mut) -> mutable
				0, 2, 2, 4, 0b010, // operator mutable -> nothing
				1, 4, 4, 3, 0, // selfParameter -> self
				0, 6, 1, 1, 0, // plain variable -> nothing
			}})
		case "textDocument/inlayHint":
			logLine("hint range " + string(msg.Params))
			reply([]any{
				map[string]any{"position": map[string]any{"line": 1, "character": 5}, "label": ": u32", "kind": 1},
				map[string]any{"position": map[string]any{"line": 1, "character": 9}, "label": "count:", "kind": 2},
				map[string]any{"position": map[string]any{"line": 2, "character": 3}, "kind": 1,
					"label": []any{map[string]any{"value": ": "}, map[string]any{"value": "Vec", "location": map[string]any{}}, map[string]any{"value": "<u8>"}}},
			})
		case "textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "textDocument/documentSymbol":
			reply(fakeCalls(root, msg.Method, msg.Params))
		case readAgain, buildAgain:
			if mode != "renews" {
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": codeMethodNotFound, "message": "unknown request"}})
				continue
			}
			reply(nil)
			said(false, "")
			go func() { // a build script that writes, when there is one
				n, _ := os.ReadFile(filepath.Join(root, "writes"))
				for _, rel := range strings.Fields(string(n)) {
					os.WriteFile(filepath.Join(root, rel), []byte("# "+time.Now().String()+"\n"), 0o644)
				}
				time.Sleep(200 * time.Millisecond)
				said(true, "")
			}()
		case "test/macro":
			said(true, "Proc-macros and/or build scripts have changed and need to be rebuilt.")
		case "shutdown":
			reply(nil)
		case "exit":
			logLine("exit")
			return
		case "workspace/didChangeWatchedFiles":
			logLine("changes " + string(msg.Params))
		case "textDocument/didOpen", "textDocument/didChange":
			logLine("doc " + string(msg.Params))
		case "":
			if msg.ID != nil {
				logLine("answer " + string(*msg.ID) + " " + string(msg.Result))
			}
		}
	}
}

func fakeManager(t *testing.T, mode string, trusted bool) (*fixture, string) {
	t.Helper()
	f := newFixture(t, map[string]string{
		"a.fk":     "zero\none two\n",
		"sub/b.fk": "b\n",
		"x.rs":     "fn main() {}\n",
	}, trusted)
	base := filepath.Dir(f.root)
	writeFiles(t, base, map[string]string{"outside/c.fk": "secret\n", "outside/d.fk": "secret\n"})
	if err := os.Symlink(filepath.Join(base, "outside"), filepath.Join(f.root, "escape")); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(base, "fake.log")
	f.m.Close()
	f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"),
		Servers:  map[string]settings.LanguageServer{"rust": {Command: os.Args[0], Args: []string{"fake-lsp", mode, logPath}}},
		Interval: 100 * time.Millisecond})
	return f, logPath
}

func readLog(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Test 1: framing, answering the server's requests, filtering locations.
func TestFakeServerAnswers(t *testing.T) {
	f, logPath := fakeManager(t, "normal", true)
	ctx := context.Background()
	a := f.m.Definition(ctx, "x.rs", Position{Line: 1, Col: 0})
	if a.State != AnswerProvisional {
		t.Errorf("a server without a readiness signal must not give final answers: %s", a.State)
	}
	got := locKeys(a)
	inside := []string{}
	outside := 0
	for _, it := range a.Items {
		if it.Path != "" {
			inside = append(inside, it.Path+":"+itoa(it.Start.Line)+":"+itoa(it.Start.Col))
		} else {
			outside++
			if strings.Contains(it.Preview, "secret") {
				t.Errorf("outside location carries a preview: %+v", it)
			}
		}
	}
	if !slices.Equal(inside, []string{"a.fk:2:2", "sub/b.fk:1:2"}) {
		t.Errorf("inside = %v (all: %v)", inside, got)
	}
	if outside != 3 || a.Outside != 3 {
		t.Errorf("want 3 outside (link out, .. out, absolute), got %d / %d: %v", outside, a.Outside, got)
	}
	if a.Items[0].Preview != "one two" {
		t.Errorf("preview = %q", a.Items[0].Preview)
	}
	waitFor(t, 2*time.Second, "configuration answer", func() bool { return strings.Contains(readLog(logPath), "answer \"c1\" [null]") })
	if !strings.Contains(readLog(logPath), `"text":"fn main() {}\n"`) {
		t.Errorf("file was not opened with its content: %s", readLog(logPath))
	}
	// unsupported question
	if im := f.m.Implementation(ctx, "x.rs", Position{Line: 1}); im.State != AnswerUnavailable {
		t.Errorf("implementation on a server without it: %+v", im)
	}
}

// Servers exposes running servers to tests.
func (m *Manager) Servers() map[Lang]*Server {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[Lang]*Server{}
	for l, s := range m.servers {
		out[l] = s
	}
	return out
}

func TestFakeServerWatchedFiles(t *testing.T) {
	f, logPath := fakeManager(t, "normal", true)
	f.m.Viewed("x.rs")
	waitFor(t, 5*time.Second, "registration", func() bool { return strings.Contains(readLog(logPath), "answer \"c2\"") })
	s := f.m.Servers()[Rust]
	waitFor(t, 2*time.Second, "watchers", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.watchers) > 0
	})
	s.FilesChanged([]watch.Change{{Path: "sub/new.fk", Kind: watch.Created}, {Path: "other.txt", Kind: watch.Created}})
	waitFor(t, 2*time.Second, "change notice", func() bool { return strings.Contains(readLog(logPath), "changes ") })
	l := readLog(logPath)
	if !strings.Contains(l, "sub/new.fk") || strings.Contains(l, "other.txt") {
		t.Errorf("watched-file notice: %s", l)
	}

	// A change on disk, found by the follower, is told to the screen after it
	// was given to the server, only for the language's files.
	var mu sync.Mutex
	var told []Changed
	f.m.o.OnChanged = func(c Changed) {
		mu.Lock()
		told = append(told, c)
		mu.Unlock()
	}
	writeFiles(t, f.root, map[string]string{"x.rs": "fn main() { other(); }\n", "a.fk": "changed\n"})
	f.m.CheckDisk(context.Background())
	waitFor(t, 3*time.Second, "changed told", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) > 0
	})
	mu.Lock()
	defer mu.Unlock()
	if told[0].Lang != Rust || !slices.Equal(told[0].Paths, []string{"x.rs"}) {
		t.Errorf("told: %+v", told)
	}
}

// Test 1: a server that dies is started again, with a growing pause, and the
// state says so.
func TestFakeServerRestart(t *testing.T) {
	old := FirstBackoff
	FirstBackoff = 50 * time.Millisecond
	t.Cleanup(func() { FirstBackoff = old })
	f, logPath := fakeManager(t, "crash", true)
	var states []State
	var mu sync.Mutex
	f.m.o.OnStatus = func(st Status) {
		mu.Lock()
		states = append(states, st.State)
		mu.Unlock()
	}
	f.m.Viewed("x.rs")
	waitFor(t, 10*time.Second, "three starts", func() bool { return strings.Count(readLog(logPath), "start crash") >= 3 })
	st := f.m.Status(Rust)
	if st.Restarts < 2 {
		t.Errorf("restarts = %d", st.Restarts)
	}
	mu.Lock()
	sawRestart := slices.Contains(states, StateRestart)
	mu.Unlock()
	if !sawRestart {
		t.Errorf("no restarting state reported: %v", states)
	}
	// pauses grow: 50ms, 100ms, 200ms ...
	if !strings.Contains(st.Message, "다시 띄웁니다") && st.State == StateRestart {
		t.Errorf("message = %q", st.Message)
	}
}

// Test 1: a request the server never answers ends with a timeout.
func TestFakeServerTimeout(t *testing.T) {
	old := RequestTimeout
	RequestTimeout = 300 * time.Millisecond
	t.Cleanup(func() { RequestTimeout = old })
	f, _ := fakeManager(t, "hang", true)
	t0 := time.Now()
	a := f.m.Definition(context.Background(), "x.rs", Position{Line: 1})
	if a.State != AnswerUnavailable || !strings.Contains(a.Reason, "답하지 않습니다") {
		t.Errorf("hanging request: %+v", a)
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

// Test 1: initialize that never comes back: the server is killed and started again.
func TestFakeServerNoInit(t *testing.T) {
	oldI, oldB := InitTimeout, FirstBackoff
	InitTimeout, FirstBackoff = 300*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { InitTimeout, FirstBackoff = oldI, oldB })
	f, logPath := fakeManager(t, "noinit", true)
	f.m.Viewed("x.rs")
	waitFor(t, 5*time.Second, "second start", func() bool { return strings.Count(readLog(logPath), "start noinit") >= 2 })
	if !strings.Contains(f.m.Status(Rust).Message, ErrTimeout.Error()) && f.m.Status(Rust).State == StateRestart {
		t.Errorf("status = %+v", f.m.Status(Rust))
	}
}

// The trust check is in spawn itself.
func TestSpawnRefusesUntrusted(t *testing.T) {
	f, logPath := fakeManager(t, "normal", false)
	if _, err := spawn(f.trust, f.root, os.Args[0], []string{"fake-lsp", "normal", logPath}, nil, nil); !errors.Is(err, ErrNotTrusted) {
		t.Fatalf("spawn without trust: %v", err)
	}
	if _, err := spawn(nil, f.root, os.Args[0], nil, nil, nil); !errors.Is(err, ErrNotTrusted) {
		t.Fatalf("spawn without a store: %v", err)
	}
	a := f.m.Definition(context.Background(), "x.rs", Position{Line: 1})
	if a.State != AnswerUnavailable || a.Server.State != StateUntrusted {
		t.Errorf("untrusted answer: %+v", a)
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Errorf("a server was started: %s", readLog(logPath))
	}
	// positive control: the same call starts the fake server once trusted
	f.trust.Set(f.root, true)
	a = f.m.Definition(context.Background(), "x.rs", Position{Line: 1})
	if len(a.Items) == 0 || !strings.Contains(readLog(logPath), "start normal") {
		t.Errorf("trusted call did not start the server: %+v", a)
	}
	// taking trust back stops it
	f.m.SetTrust(false)
	waitFor(t, 3*time.Second, "exit", func() bool {
		return strings.Contains(readLog(logPath), "eof") || strings.Contains(readLog(logPath), "exit")
	})
	if len(f.m.Running()) != 0 {
		t.Errorf("servers still running after trust was taken back")
	}
}

func TestGlob(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"/r/**/*.rs", "/r/src/a.rs", true},
		{"/r/**/*.rs", "/r/a.rs", true},
		{"/r/**/*.rs", "/r/a.py", false},
		{"/r/**/Cargo.{toml,lock}", "/r/x/Cargo.lock", true},
		{"/r/**/Cargo.{toml,lock}", "/r/x/Cargo.txt", false},
		{"**", "/r/anything/at/all", true},
		{"*.py", "/r/a.py", true},
		{"*.py", "/r/sub/a.py", false},
	}
	for _, c := range cases {
		g, ok := compileGlob(c.pat, "/r")
		if !ok {
			t.Fatalf("compile %q", c.pat)
		}
		if g.match(c.path) != c.want {
			t.Errorf("%q ~ %q = %v", c.pat, c.path, !c.want)
		}
	}
	raw := json.RawMessage(`{"baseUri":"file:///r/sub","pattern":"**/*.py"}`)
	g, ok := parseGlobPattern(raw, "/x")
	if !ok || !g.match("/r/sub/a/b.py") || g.match("/r/a.py") {
		t.Errorf("relative pattern")
	}
}

func TestReadMessage(t *testing.T) {
	in := "Content-Length: 17\r\nContent-Type: application/vscode-jsonrpc\r\n\r\n{\"method\":\"a/b\"}\n" +
		"Content-Length: 999999999999\r\n\r\n"
	r := bufio.NewReader(strings.NewReader(in))
	m, err := readMessage(r)
	if err != nil || m.Method != "a/b" {
		t.Fatalf("%v %+v", err, m)
	}
	if _, err := readMessage(r); err == nil {
		t.Fatal("oversized length accepted")
	}
}

func TestFinderSkipsRepoAndRelative(t *testing.T) {
	base := t.TempDir()
	repoBin := filepath.Join(base, "repo", "bin")
	other := filepath.Join(base, "other")
	writeExec := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	}
	writeExec(filepath.Join(repoBin, "ty"))
	writeExec(filepath.Join(other, "ty"))
	f := Finder{PathEnv: "bin:.:" + repoBin + ":" + other, Exclude: filepath.Join(base, "repo")}
	if p, ok := f.Look("ty"); !ok || p != filepath.Join(other, "ty") {
		t.Errorf("Look = %q %v", p, ok)
	}
	if _, ok := f.Look("bin/ty"); ok {
		t.Error("relative path with folder resolved")
	}
	// positive control: without the exclusion the repository's copy wins
	f.Exclude = ""
	if p, _ := f.Look("ty"); p != filepath.Join(repoBin, "ty") {
		t.Errorf("control: %q", p)
	}
}

// Review 2, item 4: Exclude given through a link to the opened folder still
// keeps the folder's programs out. The test makes its own link and resolves
// the temporary folder first, so it does not depend on where TMPDIR points.
// Positive control: the comparison before the fix (candidate resolved,
// Exclude as written) calls the folder's program outside, and Look picks it.
func TestFinderExcludeThroughLink(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	repoBin := filepath.Join(repo, "bin")
	other := filepath.Join(base, "other")
	for _, p := range []string{filepath.Join(repoBin, "ty"), filepath.Join(other, "ty")} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	}
	link := filepath.Join(base, "link-to-repo")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	f := Finder{PathEnv: repoBin + ":" + other, Exclude: link, Only: true}
	if p, ok := f.Look("ty"); !ok || p != filepath.Join(other, "ty") {
		t.Errorf("Look = %q %v, want the copy outside the folder", p, ok)
	}
	if p, ok := f.Look(filepath.Join(repoBin, "ty")); ok {
		t.Errorf("absolute path inside the folder picked: %q", p)
	}
	if p, ok := f.Look(filepath.Join(link, "bin", "ty")); ok {
		t.Errorf("absolute path through the link picked: %q", p)
	}
	// a folder link in the opened folder that leads out of it
	if err := os.Symlink(other, filepath.Join(repo, "tools")); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(repo, "tools")
	if !isExec(filepath.Join(via, "ty")) || f.inside(via) || f.inside(filepath.Join(via, "ty")) {
		t.Fatal("control: the link does not lead to a program outside")
	}
	for _, d := range []string{via, filepath.Join(link, "tools")} {
		if p, ok := f.Look(filepath.Join(d, "ty")); ok {
			t.Errorf("absolute path through a link of the folder picked: %q", p)
		}
		if p, ok := (Finder{PathEnv: d, Exclude: link, Only: true}).Look("ty"); ok {
			t.Errorf("PATH through a link of the folder picked: %q", p)
		}
	}
	// positive control: the old comparison
	old := func(p string) bool { return under(resolve(p), filepath.Clean(f.Exclude)) }
	if old(filepath.Join(repoBin, "ty")) {
		t.Fatal("control: the old comparison already excluded the folder")
	}
	picked := ""
	for _, d := range filepath.SplitList(f.PathEnv) { // Dirs already uses the fixed comparison
		if p := filepath.Join(d, "ty"); isExec(p) && !old(p) {
			picked = p
			break
		}
	}
	if picked != filepath.Join(repoBin, "ty") {
		t.Errorf("control: old comparison picked %q, want the folder's copy", picked)
	}
}

// A rustup proxy earlier on PATH loses to a real program later on it, and is
// used when nothing else is found.
func TestFinderPrefersRealOverRustupProxy(t *testing.T) {
	base := t.TempDir()
	proxies := filepath.Join(base, "cargo-bin")
	real := filepath.Join(base, "brew")
	os.MkdirAll(proxies, 0o755)
	os.MkdirAll(real, 0o755)
	os.WriteFile(filepath.Join(proxies, "rustup"), []byte("#!/bin/sh\n"), 0o755)
	os.Symlink("rustup", filepath.Join(proxies, "rust-analyzer"))
	os.Symlink("rustup", filepath.Join(proxies, "made-up-tool"))
	os.WriteFile(filepath.Join(real, "rust-analyzer"), []byte("#!/bin/sh\n"), 0o755)
	f := Finder{PathEnv: proxies + ":" + real}
	if p, _ := f.Look("rust-analyzer"); p != filepath.Join(real, "rust-analyzer") {
		t.Errorf("rust-analyzer = %q, want the real one", p)
	}
	if p, ok := f.Look("made-up-tool"); !ok || p != filepath.Join(proxies, "made-up-tool") {
		t.Errorf("made-up-tool = %q %v, want the proxy (nothing else)", p, ok)
	}
}

// Review 1, item 6: a server that keeps crashing does not grow its log file
// without end. Positive control: without the limit the same run grows it.
func TestServerLogIsCapped(t *testing.T) {
	old, oldMax, oldKeep := FirstBackoff, LogMax, LogKeep
	FirstBackoff = 20 * time.Millisecond
	t.Cleanup(func() { FirstBackoff, LogMax, LogKeep = old, oldMax, oldKeep })
	run := func(max, keep int64) int64 {
		LogMax, LogKeep = max, keep
		f, logPath := fakeManager(t, "crash", true)
		logDir := filepath.Join(filepath.Dir(logPath), "logs")
		f.m.o.LogDir = logDir
		f.m.Viewed("x.rs")
		waitFor(t, 20*time.Second, "eight starts", func() bool { return strings.Count(readLog(logPath), "start crash") >= 8 })
		f.m.Close()
		fi, err := os.Stat(filepath.Join(logDir, filepath.Base(os.Args[0])+".log"))
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	grown := run(1<<40, 1<<20)
	t.Logf("without a limit: %d bytes after 8 crashes", grown)
	if grown < 7*2000 {
		t.Fatalf("control: the log did not grow (%d bytes)", grown)
	}
	capped := run(5000, 1000)
	t.Logf("with LogMax 5000: %d bytes after 8 crashes", capped)
	if capped > 2*5000+200 {
		t.Errorf("log grew to %d bytes", capped)
	}
}

func TestTrimLogKeepsTheEnd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.log")
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "line %04d\n", i)
	}
	os.WriteFile(p, []byte(b.String()), 0o600)
	trimLog(p, 20000, 5000) // under the limit: untouched
	if got, _ := os.ReadFile(p); len(got) != b.Len() {
		t.Fatalf("trimmed under the limit: %d", len(got))
	}
	trimLog(p, 5000, 1000)
	got, _ := os.ReadFile(p)
	s := string(got)
	if len(got) > 1100 || !strings.HasSuffix(s, "line 0999\n") || !strings.HasPrefix(s, "[앞부분을 잘라 냈습니다]\nline ") {
		t.Errorf("trimmed: %d bytes, %q ... %q", len(got), s[:min(60, len(s))], s[max(0, len(s)-20):])
	}
}

// fakeCalls answers call hierarchy and outlines from the files on disk. A
// line "fn NAME -> A B A" declares NAME (its name at column 3) calling A
// twice and B once (the call sites are the words after "->"). Targets
// starting with @ point out of the folder: @out (a sibling folder through
// ".."), @link (through a link in the folder that leads out), @std (an
// absolute path elsewhere).
func fakeCalls(root, method string, params json.RawMessage) any {
	type fn struct {
		name  string
		line  int
		calls []string
		cols  []int
	}
	read := func(uri string) []fn {
		p, _ := uriPath(uri)
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var out []fn
		for i, l := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(l, "fn ") {
				continue
			}
			f := fn{line: i}
			head, rest, _ := strings.Cut(l[3:], "->")
			f.name = strings.TrimSpace(head)
			rest = strings.TrimPrefix(rest, " ")
			col := 3 + len(head) + 3
			for _, w := range strings.Split(rest, " ") {
				if w != "" {
					f.calls = append(f.calls, w)
					f.cols = append(f.cols, col)
				}
				col += len(w) + 1
			}
			out = append(out, f)
		}
		return out
	}
	rng := func(line, col, n int) map[string]any {
		return map[string]any{"start": map[string]any{"line": line, "character": col}, "end": map[string]any{"line": line, "character": col + n}}
	}
	item := func(uri string, f fn) map[string]any {
		return map[string]any{"name": f.name, "kind": 12, "detail": "fn " + f.name + "()", "uri": uri,
			"range": rng(f.line, 0, 3+len(f.name)), "selectionRange": rng(f.line, 3, len(f.name)), "data": "fake:" + f.name}
	}
	special := map[string]map[string]any{
		"@out":  item(fileURI(filepath.Join(root, "..", "outside", "d.fk")), fn{name: "secret_fn", line: 0}),
		"@link": item(fileURI(filepath.Join(root, "escape", "c.fk")), fn{name: "linked", line: 0}),
		"@std":  item(fileURI("/nonexistent/stdlib/lib.rs"), fn{name: "len", line: 10}),
	}
	files := []string{}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".rs") {
			files = append(files, fileURI(filepath.Join(root, e.Name())))
		}
	}
	switch method {
	case "textDocument/documentSymbol":
		var p struct {
			TextDocument struct{ URI string } `json:"textDocument"`
		}
		json.Unmarshal(params, &p)
		out := []any{}
		for _, f := range read(p.TextDocument.URI) {
			out = append(out, map[string]any{"name": f.name, "kind": 12, "range": rng(f.line, 0, 3+len(f.name)), "selectionRange": rng(f.line, 3, len(f.name))})
		}
		return out
	case "textDocument/prepareCallHierarchy":
		var p struct {
			TextDocument struct{ URI string } `json:"textDocument"`
			Position     lspPos               `json:"position"`
		}
		json.Unmarshal(params, &p)
		fs := read(p.TextDocument.URI)
		for _, f := range fs {
			if f.line == p.Position.Line {
				if p.Position.Character < 3+len(f.name) {
					return []any{item(p.TextDocument.URI, f)}
				}
				// on a call: the called function
				for i, c := range f.calls {
					if p.Position.Character >= f.cols[i] && p.Position.Character <= f.cols[i]+len(c) {
						for _, u := range files {
							for _, g := range read(u) {
								if g.name == c {
									return []any{item(u, g)}
								}
							}
						}
					}
				}
			}
		}
		return nil
	}
	var p struct {
		Item struct {
			Name string `json:"name"`
			URI  string `json:"uri"`
			Data string `json:"data"`
		} `json:"item"`
	}
	json.Unmarshal(params, &p)
	if p.Item.Data != "fake:"+p.Item.Name {
		return nil // not an item this server gave
	}
	out := []any{}
	if method == "callHierarchy/outgoingCalls" {
		for _, f := range read(p.Item.URI) {
			if f.name != p.Item.Name {
				continue
			}
			type to struct {
				it     map[string]any
				ranges []any
			}
			order := []string{}
			by := map[string]*to{}
			for i, c := range f.calls {
				if by[c] == nil {
					var it map[string]any
					if sp, ok := special[c]; ok {
						it = sp
					}
					for _, u := range files {
						for _, g := range read(u) {
							if g.name == c {
								it = item(u, g)
							}
						}
					}
					if it == nil {
						continue
					}
					by[c] = &to{it: it}
					order = append(order, c)
				}
				by[c].ranges = append(by[c].ranges, rng(f.line, f.cols[i], len(c)))
			}
			for _, c := range order {
				out = append(out, map[string]any{"to": by[c].it, "fromRanges": by[c].ranges})
			}
		}
		return out
	}
	for _, u := range files {
		for _, f := range read(u) {
			var ranges []any
			for i, c := range f.calls {
				if c == p.Item.Name {
					ranges = append(ranges, rng(f.line, f.cols[i], len(c)))
				}
			}
			if len(ranges) > 0 {
				out = append(out, map[string]any{"from": item(u, f), "fromRanges": ranges})
			}
		}
	}
	return out
}

// fakeModTokens gives the semantic tokens of a module sample: on a line
// "use NAME" (or "mod NAME", a declaration) NAME is a namespace token.
func fakeModTokens(p string) []int {
	b, _ := os.ReadFile(p)
	data := []int{}
	prev := 0
	for i, l := range strings.Split(string(b), "\n") {
		for _, kw := range []string{"use ", "mod "} {
			if !strings.HasPrefix(l, kw) {
				continue
			}
			name := strings.TrimSpace(l[4:])
			mods := 0
			if kw == "mod " {
				mods = 1
			}
			data = append(data, i-prev, 4, len(name), 0, mods)
			prev = i
		}
	}
	return data
}

// fakeModDef answers a definition on a module sample: NAME is NAME.rs in the
// folder when there is one, a file outside when NAME starts with "std", and
// nothing else.
func fakeModDef(root string, params json.RawMessage) any {
	var p struct {
		TextDocument struct{ URI string } `json:"textDocument"`
		Position     lspPos               `json:"position"`
	}
	json.Unmarshal(params, &p)
	pth, _ := uriPath(p.TextDocument.URI)
	b, _ := os.ReadFile(pth)
	lines := strings.Split(string(b), "\n")
	if p.Position.Line >= len(lines) {
		return nil
	}
	name := strings.TrimSpace(lines[p.Position.Line][min(p.Position.Character, len(lines[p.Position.Line])):])
	target := filepath.Join(root, name+".rs")
	if strings.HasPrefix(name, "std") {
		target = "/nonexistent/stdlib/" + name + ".rs"
	} else if _, err := os.Stat(target); err != nil && !strings.HasPrefix(name, "gone") {
		return nil // gone…: named even when deleted, as rust-analyzer does
	}
	return []any{map[string]any{"uri": fileURI(target), "range": map[string]any{
		"start": map[string]any{"line": 0, "character": 0}, "end": map[string]any{"line": 0, "character": 0}}}}
}

// A question about a file waits until another one has told the server that it is
// open. The screen asks several at once when a file is shown, and svelteserver
// answers with an error when the question comes first.
func TestOpenIsToldBeforeAsking(t *testing.T) {
	r, w := io.Pipe() // nobody reads yet, so the first one stays in its write
	answers, end := io.Pipe()
	defer end.Close()
	s := &Server{spec: Spec{Lang: Svelte}, repo: newFixture(t, map[string]string{"A.svelte": "<p>a</p>\n"}, true).repo,
		conn: NewConn(answers, w, nil, handler{}), docs: map[string]*doc{}}
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- s.Open("A.svelte") }()
	waitFor(t, 5*time.Second, "the file to be known as open", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.docs["A.svelte"] != nil
	})
	go func() { second <- s.Open("A.svelte") }()
	select {
	case err := <-second:
		t.Fatalf("the second one went on (%v) before the server was told", err)
	case <-time.After(200 * time.Millisecond):
	}
	go io.Copy(io.Discard, r)
	for _, c := range []chan error{first, second} {
		select {
		case err := <-c:
			if err != nil {
				t.Errorf("opening: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting after the server was told")
		}
	}
	w.Close()
}

// Two questions about a file that is being written: the text read first is told
// first. Else the server goes on with the old one, and answers from it.
func TestOpenTellsTheLastText(t *testing.T) {
	r, w := io.Pipe()
	answers, end := io.Pipe()
	defer end.Close()
	go io.Copy(io.Discard, r)
	f := newFixture(t, map[string]string{"A.svelte": ""}, true)
	s := &Server{spec: Spec{Lang: Svelte}, repo: f.repo, conn: NewConn(answers, w, nil, handler{}), docs: map[string]*doc{}}
	body := strings.Repeat("<p>a</p>\n", 100_000)
	for i := range 100 {
		var wg sync.WaitGroup
		for range 3 { // some read before the change, some after
			wg.Go(func() { s.Open("A.svelte") })
		}
		writeFiles(t, f.root, map[string]string{"A.svelte": itoa(i) + body})
		wg.Go(func() { s.Open("A.svelte") }) // what FilesChanged does
		wg.Wait()
		if on, err := f.repo.Read("A.svelte"); err != nil || s.openHash("A.svelte") != on.Hash {
			t.Fatalf("change %d: the server is left with an old text", i)
		}
	}
	w.Close()
}

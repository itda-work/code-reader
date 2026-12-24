package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// A second fake language server, "fake-diag <folder>". What it can do and says
// is in files of that folder, read when it is needed: caps, file and folder
// (answers to textDocument/diagnostic and workspace/diagnostic: {"result": ...}
// or {"error": ...}, none when there is no such file). It writes what it was
// asked to log.
func init() {
	if len(os.Args) >= 3 && os.Args[1] == "fake-diag" {
		fakeDiag(os.Args[2])
		os.Exit(0)
	}
}

func fakeDiag(dir string) {
	in := bufio.NewReader(os.Stdin)
	send := func(v map[string]any) {
		v["jsonrpc"] = "2.0"
		b, _ := json.Marshal(v)
		fmt.Printf("Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	for {
		msg, err := readMessage(in)
		if err != nil {
			return
		}
		if f, err := os.OpenFile(filepath.Join(dir, "log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			fmt.Fprintln(f, msg.Method)
			f.Close()
		}
		say := func(file string) {
			var m map[string]any
			b, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				return
			}
			if err := json.Unmarshal(b, &m); err != nil {
				panic(err)
			}
			m["id"] = msg.ID
			send(m)
		}
		status := func(quiet bool) {
			send(map[string]any{"method": "experimental/serverStatus", "params": map[string]any{"health": "ok", "quiescent": quiet}})
		}
		switch msg.Method {
		case "initialize":
			say("caps")
		case "initialized":
			status(false)
		case "test/ready":
			status(true)
		case "test/refresh":
			send(map[string]any{"id": "r", "method": "workspace/diagnostic/refresh"})
		case "textDocument/diagnostic":
			say("file")
		case "workspace/diagnostic":
			say("folder")
		case "shutdown":
			send(map[string]any{"id": msg.ID, "result": nil})
		case "exit":
			return
		}
	}
}

// diagFake is a folder with one .py file whose server is fakeDiag.
type diagFake struct {
	*fixture
	dir   string
	mu    sync.Mutex
	moved int
}

func newDiagFake(t *testing.T, caps string) *diagFake {
	t.Helper()
	f := &diagFake{fixture: newFixture(t, map[string]string{"a.py": "import os\nx = 1\n", "sub/b.py": "y = 1\n", "c.txt": "c\n"}, true), dir: t.TempDir()}
	f.say(t, "caps", `{"result":{"capabilities":{`+caps+`}}}`)
	f.m.Close()
	f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"), Interval: 50 * time.Millisecond,
		Servers: map[string]settings.LanguageServer{"python": {Command: os.Args[0], Args: []string{"fake-diag", f.dir}}},
		OnProblems: func(p ProblemsMoved) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if p.Lang == Python {
				f.moved++
			}
		}})
	return f
}

func (f *diagFake) say(t *testing.T, file, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, file), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *diagFake) asked(method string) int {
	return strings.Count(readLog(filepath.Join(f.dir, "log")), method+"\n")
}

func (f *diagFake) events() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.moved
}

// start starts the server as one that tells when it is ready.
func (f *diagFake) start(t *testing.T) *Server {
	t.Helper()
	was, name := Builtin[Python], filepath.Base(os.Args[0])
	Builtin[Python] = []Spec{{Name: name, Lang: Python, Command: name, Readiness: ReadyQuiescent, Config: noConfig, Env: noEnv}}
	t.Cleanup(func() { Builtin[Python] = was })
	t.Cleanup(f.m.Close)
	s, _ := f.m.Ensure(Python)
	waitFor(t, 5*time.Second, "the server to index", func() bool { return s.Status().State == StateIndexing })
	return s
}

func (f *diagFake) ready(t *testing.T, s *Server) {
	t.Helper()
	s.conn.Notify("test/ready", nil)
	waitFor(t, 5*time.Second, "the server to be ready", func() bool { return s.Status().State == StateReady })
}

const (
	canDiag   = `"diagnosticProvider":{"interFileDependencies":true,"workspaceDiagnostics":false}`
	canFolder = `"diagnosticProvider":{"interFileDependencies":true,"workspaceDiagnostics":true}`
)

// Everything a server may say when asked for errors, and what is made of it.
// The control is the first case: an empty list that does mean "nothing found".
func TestPullAnswers(t *testing.T) {
	old := RequestTimeout
	RequestTimeout = 700 * time.Millisecond
	t.Cleanup(func() { RequestTimeout = old })
	f := newDiagFake(t, canDiag)
	s := f.start(t)

	// not ready: the empty list that it would give is not taken, not even asked for
	f.say(t, "file", `{"result":{"kind":"full","items":[]}}`)
	a := f.m.Problems(context.Background(), "a.py")
	t.Log(brief(a))
	if a.State != CheckWaiting || a.File != CoverNone || a.CheckedAt != 0 || !strings.Contains(a.Reason, "읽는 중") || f.asked("textDocument/diagnostic") != 0 {
		t.Errorf("not ready: %s", brief(a))
	}
	if a := f.m.FolderProblems(context.Background(), Python); a.State == CheckDone || a.File != CoverNone {
		t.Errorf("not ready, folder: %s", brief(a))
	}
	before := f.events()
	f.ready(t, s)
	waitFor(t, 2*time.Second, "the screen to be told", func() bool { return f.events() > before })

	const at = `"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":1}}`
	for _, tc := range []struct {
		name, say    string
		state        CheckState
		file         Coverage
		errors, warn int
		reason, why  string
	}{
		{"nothing found", `{"result":{"kind":"full","items":[]}}`, CheckDone, CoverChecked, 0, 0, "", ""},
		{"without a kind (gopls)", `{"result":{"items":[]}}`, CheckDone, CoverChecked, 0, 0, "", ""},
		{"null", `{"result":null}`, CheckFailed, CoverNone, 0, 0, "목록이 없는 답", ""},
		{"no list", `{"result":{"kind":"full"}}`, CheckFailed, CoverNone, 0, 0, "목록이 없는 답", ""},
		{"unchanged since what?", `{"result":{"kind":"unchanged","resultId":"1","items":[]}}`, CheckFailed, CoverNone, 0, 0, "목록이 없는 답", ""},
		{"an error", `{"error":{"code":-32603,"message":"panicked at x"}}`, CheckFailed, CoverNone, 0, 0, "panicked at x", ""},
		{"gave up", `{"error":{"code":-32802,"message":"server cancelled"}}`, CheckWaiting, CoverNone, 0, 0, "아직 답하지 못했습니다", ""},
		{"out of the build (gopls)", `{"error":{"code":0,"message":"no package metadata for file file:///x.go"}}`, CheckDone, CoverNone, 0, 0, "", "어느 꾸러미에도"},
		{"one of each", `{"result":{"items":[{` + at + `,"severity":2,"message":"w","tags":[1],"code":null},{` + at + `,"severity":1,"message":"e","code":2322},{` + at +
			`,"severity":3,"message":"hint"},{` + at + `,"severity":4,"message":"hint"},{` + at + `,"message":"not said","code":"x"}]}}`, CheckDone, CoverChecked, 2, 1, "", ""},
		{"a module that is not here", `{"result":{"items":[{` + at + `,"severity":1,"message":"Cannot resolve imported module ` + "`yaml`" + `","code":"unresolved-import"}]}}`, CheckDone, CoverPartial, 0, 0, "", "찾지 못한 모듈이 1개"},
	} {
		f.say(t, "file", tc.say)
		a := f.m.Problems(context.Background(), "a.py")
		t.Logf("%-26s %s", tc.name, brief(a))
		if a.State != tc.state || a.File != tc.file || a.Errors != tc.errors || a.Warnings != tc.warn || !strings.Contains(a.Reason, tc.reason) || !strings.Contains(a.FileReason, tc.why) ||
			(a.Reason == "") != (tc.reason == "") || (a.FileReason == "") != (tc.why == "") || a.Whole || a.Items == nil || (a.CheckedAt == 0) != (tc.state != CheckDone) && tc.file != CoverNone {
			t.Errorf("%s: %+v", tc.name, a)
		}
		if tc.name == "one of each" {
			if it := a.Items; len(it) != 3 || !it[0].Unused || it[0].Code != "" || it[1].Code != "2322" || it[1].Start != (Position{2, 0}) || it[2].Code != "x" {
				t.Errorf("%+v", it)
			}
		}
		if f := f.m.FolderProblems(context.Background(), Python); f.State != CheckMissing || f.Reason == "" || f.File != CoverNone {
			t.Errorf("folder, not possible with this server: %s", brief(f))
		}
	}

	os.Remove(filepath.Join(f.dir, "file")) // it does not answer
	if a := f.m.Problems(context.Background(), "a.py"); a.State != CheckFailed || !strings.Contains(a.Reason, "답하지 않습니다") || a.File != CoverNone {
		t.Errorf("no answer: %s", brief(a))
	}

	// many: all are counted
	var many []string
	for range maxFileProblems + 5 {
		many = append(many, `{`+at+`,"severity":1,"message":"e"}`)
	}
	f.say(t, "file", `{"result":{"items":[`+strings.Join(many, ",")+`]}}`)
	if a := f.m.Problems(context.Background(), "a.py"); !a.Truncated || a.Errors != maxFileProblems+5 || len(a.Items) != maxFileProblems {
		t.Errorf("many: %v %d %d", a.Truncated, a.Errors, len(a.Items))
	}

	if a := f.m.Problems(context.Background(), "c.txt"); a.State != CheckMissing || a.Reason == "" {
		t.Errorf("another language: %s", brief(a))
	}
	if a := f.m.Problems(context.Background(), "../a.py"); a.State != CheckMissing || a.Reason == "" {
		t.Errorf("out of the folder: %s", brief(a))
	}
	if a := f.m.Problems(context.Background(), "gone.py"); a.File != CoverNone || a.Reason+a.FileReason == "" {
		t.Errorf("no such file: %s", brief(a))
	}

	// the server is gone
	s.Stop()
	if a := f.m.Problems(context.Background(), "a.py"); a.State == CheckDone || a.File != CoverNone || a.Reason == "" {
		t.Errorf("after the end of the server: %s", brief(a))
	}
}

// A server that was never asked because it does not know the question.
func TestPullWithoutCapability(t *testing.T) {
	f := newDiagFake(t, `"definitionProvider":true`)
	f.say(t, "file", `{"result":{"kind":"full","items":[]}}`)
	f.ready(t, f.start(t))
	for _, a := range []ProblemAnswer{f.m.Problems(context.Background(), "a.py"), f.m.FolderProblems(context.Background(), Python)} {
		if a.State != CheckMissing || a.Reason != "이 언어 서버의 오류는 아직 보이지 않습니다." || a.File != CoverNone || a.Tool != "" {
			t.Errorf("%+v", a)
		}
	}
	if f.asked("textDocument/diagnostic") != 0 {
		t.Error("asked")
	}
}

// A server of which it is not known when it is ready: what it gives is shown,
// but no list of it is called whole.
func TestPullUnknownReadiness(t *testing.T) {
	f := newDiagFake(t, canDiag)
	f.say(t, "file", `{"result":{"kind":"full","items":[]}}`)
	a := f.m.Problems(context.Background(), "a.py")
	if a.State != CheckDone || a.File != CoverPartial || a.FileReason == "" {
		t.Errorf("%s", brief(a))
	}
}

// The folder: asked once for one state of the files, and again when the files,
// the server or the user say so.
func TestPullFolder(t *testing.T) {
	f := newDiagFake(t, canFolder)
	s := f.start(t)
	f.ready(t, s)
	item := func(p string, n int) string {
		return `{"uri":"` + fileURI(p) + `","kind":"full","items":[` + strings.TrimSuffix(strings.Repeat(`{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"severity":1,"message":"e"},`, n), ",") + `]}`
	}
	f.say(t, "folder", `{"result":{"items":[`+strings.Join([]string{item(filepath.Join(f.root, "sub/b.py"), 1), item(filepath.Join(f.root, "a.py"), 2),
		item("/nonexistent/lib.py", 3), item(filepath.Join(f.root, "../data/x.py"), 1)}, ",")+`]}}`)
	ctx := context.Background()
	a := f.m.FolderProblems(ctx, Python)
	t.Log(brief(a))
	if a.State != CheckDone || a.File != CoverChecked || a.Errors != 3 || len(a.Items) != 3 || a.Items[0].Path != "a.py" || a.Items[2].Path != "sub/b.py" {
		t.Errorf("%+v", a)
	}
	n := func() int { return f.asked("workspace/diagnostic") }
	for range 5 {
		f.m.FolderProblems(ctx, Python)
	}
	if n() != 1 {
		t.Errorf("asked %d times", n())
	}
	again := func(why string, want int) {
		t.Helper()
		waitFor(t, 3*time.Second, why, func() bool { f.m.FolderProblems(ctx, Python); return n() == want })
	}
	writeFiles(t, f.root, map[string]string{"a.py": "x = 2\n"})
	again("a change", 2)
	before := f.events()
	s.conn.Notify("test/refresh", nil)
	waitFor(t, 3*time.Second, "the screen to be told", func() bool { return f.events() > before })
	again("the server's word", 3)
	if err := f.m.CheckNow(Python); err != nil {
		t.Fatal(err)
	}
	again("the user's word", 4)

	f.say(t, "folder", `{"result":null}`)
	f.m.CheckNow(Python)
	if a := f.m.FolderProblems(ctx, Python); a.State != CheckFailed || a.File != CoverNone {
		t.Errorf("null: %s", brief(a))
	}

	// "manual": not before the user asks; then the old answer is said to be old
	f.say(t, "folder", `{"result":{"items":[]}}`)
	f.say(t, "file", `{"result":{"items":[]}}`)
	f.m.SetProblems(settings.ProblemsManual)
	f.m.probs.drop()
	k := n()
	for _, rel := range []string{"", "a.py"} {
		a := f.m.Problems(ctx, "a.py")
		if rel == "" {
			a = f.m.FolderProblems(ctx, Python)
		}
		if a.State != CheckWaiting || !a.Manual || a.Reason != pressToCheck || a.CheckedAt != 0 {
			t.Errorf("manual, not asked: %s", brief(a))
		}
	}
	if n() != k || f.asked("textDocument/diagnostic") != 0 {
		t.Error("manual: the server was asked")
	}
	f.m.CheckNow(Python)
	if a, b := f.m.Problems(ctx, "a.py"), f.m.FolderProblems(ctx, Python); a.State != CheckDone || b.State != CheckDone || a.Stale || b.Stale || !a.Manual || n() != k+1 {
		t.Errorf("manual, asked: %s, %s", brief(a), brief(b))
	}
	writeFiles(t, f.root, map[string]string{"a.py": "x = 3\n"})
	waitFor(t, 3*time.Second, "the old answer", func() bool { return f.m.Problems(ctx, "a.py").Stale && f.m.FolderProblems(ctx, Python).Stale })
	if n() != k+1 {
		t.Error("manual: asked again by itself")
	}

	f.m.SetProblems(settings.ProblemsOff)
	if a := f.m.Problems(ctx, "a.py"); a.State != CheckOff || len(a.Items) != 0 || f.m.CheckNow(Python) == nil {
		t.Errorf("off: %s", brief(a))
	}
}

// What a server is asked while it is being told of a change it answers from the
// text before. That is not kept as the answer after it, and the screen is told to
// ask once more.
func TestPullFolderWhileBeingTold(t *testing.T) {
	f := newDiagFake(t, canFolder)
	s := f.start(t)
	f.ready(t, s)
	f.say(t, "folder", `{"result":{"items":[]}}`)
	ctx := context.Background()
	n := func() int { return f.asked("workspace/diagnostic") }
	f.m.FolderProblems(ctx, Python)
	time.Sleep(200 * time.Millisecond) // the follower's first look, and what the start has to say
	s.telling.Lock()
	disk := func() uint64 { f.m.probs.mu.Lock(); defer f.m.probs.mu.Unlock(); return f.m.probs.disk[Python] }
	gen := disk()
	writeFiles(t, f.root, map[string]string{"a.py": "x = 2\n"})
	waitFor(t, 3*time.Second, "the change to be seen", func() bool { return disk() != gen })
	f.m.FolderProblems(ctx, Python)
	before, asked := f.events(), n()
	s.telling.Unlock()
	time.Sleep(500 * time.Millisecond)
	if got := f.events() - before; got != 1 {
		t.Errorf("the screen was told %d times", got)
	}
	f.m.FolderProblems(ctx, Python)
	if n() != asked+1 {
		t.Errorf("asked %d times, then %d: the answer from before is kept", asked, n())
	}
}

// The folder is asked about once at a time, however often the screen is told.
func TestPullFolderOneAtATime(t *testing.T) {
	f := newDiagFake(t, canFolder)
	f.ready(t, f.start(t))
	f.say(t, "folder", `{"result":{"items":[]}}`)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if a := f.m.FolderProblems(context.Background(), Python); a.State != CheckDone {
				t.Errorf("%s", brief(a))
			}
		})
	}
	wg.Wait()
	if n := f.asked("workspace/diagnostic"); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// A server that holds its answer is asked about one file after another, and when
// those are too many it is said.
func TestPullFolderHeld(t *testing.T) {
	wasWait, wasMax, wasEach := folderWait, maxAskedFiles, eachFile
	defer func() { folderWait, maxAskedFiles, eachFile = wasWait, wasMax, wasEach }()
	folderWait, maxAskedFiles = 300*time.Millisecond, 1
	f := newDiagFake(t, canFolder)
	f.ready(t, f.start(t))
	eachFile = append(slices.Clone(wasEach), f.m.Status(Python).Server)
	f.say(t, "file", `{"result":{"items":[]}}`)
	a := f.m.FolderProblems(context.Background(), Python)
	if a.State != CheckDone || a.File != CoverPartial || !strings.Contains(a.FileReason, "앞의 1개만") || f.asked("workspace/diagnostic") != 1 || f.asked("textDocument/diagnostic") != 1 {
		t.Errorf("%s, asked %d and %d", brief(a), f.asked("workspace/diagnostic"), f.asked("textDocument/diagnostic"))
	}
	// one whose answers about closed files are not known to be right is not
	eachFile = wasEach
	was := RequestTimeout
	defer func() { RequestTimeout = was }()
	RequestTimeout = 300 * time.Millisecond
	f.m.CheckNow(Python)
	if a := f.m.FolderProblems(context.Background(), Python); a.State != CheckFailed || f.asked("textDocument/diagnostic") != 1 {
		t.Errorf("%s", brief(a))
	}
}

// A Python folder with nothing wrong in it. ty holds the answer about a folder
// for as long as it has nothing to say.
func TestTyCleanFolder(t *testing.T) {
	was := maxAskedFiles
	defer func() { maxAskedFiles = was }()
	f := openTy(t, map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n", "a.py": "x = 1\n", "b.py": "import a\n\ny: int = a.x\n"})
	ctx := context.Background()
	f.settle(t, Python, time.Minute)
	waitFor(t, 3*time.Second, "the first listing", func() bool { return f.m.TreeStats().Files > 0 })
	for what, files := range map[string]int{"file by file": was, "as a whole": 0} {
		maxAskedFiles = files
		for errors, text := range []string{"x = 1\n", "x = \"1\"\n"} {
			writeFiles(t, f.root, map[string]string{"a.py": text})
			f.m.CheckDisk(context.Background())
			f.m.CheckNow(Python)
			t0 := time.Now()
			a := f.m.FolderProblems(ctx, Python)
			took := time.Since(t0)
			t.Logf("%s, %d wrong: %s in %v", what, errors, brief(a), took.Round(time.Millisecond))
			if a.State != CheckDone || a.File != CoverChecked || a.Errors != errors || took > 3*time.Second {
				t.Errorf("%s, %d wrong: %s in %v", what, errors, brief(a), took)
			}
		}
	}
}

// The list of the folder's errors, on screen while files change: it asks when it
// is told to and at no other time (ProblemList.svelte).
func TestFolderListFollowsDisk(t *testing.T) {
	for _, tc := range diagCases {
		if tc.folder == nil || tc.broken == "" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			server := map[string]realServer{"ty": tyServer, "gopls": goplsServer, "tsc": tscServer}[tc.name]
			files := map[string]string{}
			for rel, text := range tc.files {
				if tc.want[rel].errors == 0 && tc.want[rel].missing == 0 {
					files[rel] = text
				}
			}
			f := server.open(t, files)
			ctx := context.Background()
			var mu sync.Mutex
			var last ProblemAnswer
			seq, told := 0, 0
			f.m.o.OnProblems = func(p ProblemsMoved) {
				if p.Lang != tc.lang {
					return
				}
				mu.Lock()
				told++
				seq++
				my := seq
				mu.Unlock()
				go func() {
					a := f.m.FolderProblems(ctx, tc.lang)
					mu.Lock()
					defer mu.Unlock()
					if my == seq {
						last = a
					}
				}()
			}
			shown := func() ProblemAnswer { mu.Lock(); defer mu.Unlock(); return last }
			f.m.Viewed(tc.broken)
			f.settle(t, tc.lang, time.Minute)
			waitFor(t, 10*time.Second, "the first list", func() bool { return shown().State == CheckDone })
			time.Sleep(time.Second)
			for i := range 4 {
				mu.Lock()
				told = 0
				mu.Unlock()
				for rel := range tc.breakIt {
					writeFiles(t, f.root, map[string]string{rel: []string{tc.breakIt[rel], tc.files[rel]}[i%2]})
				}
				want := 1 - i%2
				for end := time.Now().Add(5 * time.Second); shown().Errors != want && time.Now().Before(end); {
					time.Sleep(50 * time.Millisecond)
				}
				time.Sleep(700 * time.Millisecond)
				mu.Lock()
				if last.Errors != want || last.State != CheckDone || last.Stale || told > 4 {
					t.Errorf("change %d: want %d errors, %s, told %d times", i, want, brief(last), told)
				}
				mu.Unlock()
			}
		})
	}
}

func TestNotInstalled(t *testing.T) {
	f := newFixture(t, map[string]string{"go.mod": "module example.test/mine\n\ngo 1.26\n", "pkg/__init__.py": "", "one.py": "", "src/two/__init__.py": "",
		"docker/Dockerfile": "", "sub/deep/__init__.py": "", "sub/deep/inner.py": ""}, true)
	for _, tc := range []struct {
		lang      Lang
		code, msg string
		want      bool
	}{
		{Python, "unresolved-import", "Cannot resolve imported module `docker`", true}, // docker/ has no Python in it
		{Python, "unresolved-import", "Cannot resolve imported module `deep.nothing`", false},
		{Python, "unresolved-import", "Cannot resolve imported module `inner`", true}, // beside the file, but in a package
		{Python, "unresolved-import", "Cannot resolve imported module `yaml`", true},
		{Python, "unresolved-import", "Cannot resolve imported module `yaml.nodes`", true},
		{Python, "unresolved-import", "Cannot resolve imported module `pkg.nothing`", false},
		{Python, "unresolved-import", "Cannot resolve imported module `one.x`", false},
		{Python, "unresolved-import", "Cannot resolve imported module `two`", false},
		{Python, "unresolved-import", "Cannot resolve imported module `.near`", false},
		{Python, "reportMissingImports", `Import "yaml" could not be resolved`, true},
		{Python, "invalid-assignment", "Object of type `yaml` is not assignable", false},
		{"go", "BrokenImport", `could not import example.invalid/foo (no required module provides package "example.invalid/foo")`, true},
		{"go", "BrokenImport", `could not import example.test/mine/nothing (package is not in std)`, false},
		{"typescript", "2307", "Cannot find module 'left-pad' or its corresponding type declarations.", true},
		{"typescript", "2307", "Cannot find module '@scope/left-pad' or its corresponding type declarations.", true},
		{"typescript", "2307", "Cannot find module './nothing' or its corresponding type declarations.", false},
		{"typescript", "2307", "Cannot find module '../nothing' or its corresponding type declarations.", false},
		{"typescript", "2307", "Cannot find module '@/nothing' or its corresponding type declarations.", false},
		{"typescript", "2322", "Type 'string' is not assignable to type 'number'.", false},
	} {
		if got := f.m.notInstalled(tc.lang, "sub/deep/asked", tc.code, tc.msg); got != tc.want {
			t.Errorf("%s %q: %v", tc.lang, tc.msg, got)
		}
	}
}

// A module of the folder itself that is named wrongly is a fault of the code,
// also when what it is part of is not at the top of the folder.
func TestOwnModuleIsNoLibrary(t *testing.T) {
	for _, c := range []struct {
		server realServer
		files  map[string]string
		rel    string
		errors int
	}{
		{tyServer, map[string]string{"backend/pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n", "backend/app/__init__.py": "", "backend/app/store.py": "",
			"backend/app/main.py": "import app.stores\nimport made_up_module\n"}, "backend/app/main.py", 1},
		{goplsServer, map[string]string{"svc/go.mod": "module example.test/svc\n\ngo 1.26\n",
			"svc/main.go": "package main\n\nimport \"example.test/svc/stores\"\nimport \"example.invalid/foo\"\n\nfunc main() { stores.Open(); foo.X() }\n"}, "svc/main.go", 1},
	} {
		t.Run(c.server.what, func(t *testing.T) {
			f := c.server.open(t, c.files)
			f.m.Viewed(c.rel)
			f.settle(t, c.server.lang, time.Minute)
			diagWant{CheckDone, CoverPartial, c.errors, 1, nil, "찾지 못한 모듈이 1개"}.check(t, c.rel, f.m.Problems(context.Background(), c.rel))
		})
	}
}

func TestPlainText(t *testing.T) {
	t.Setenv("HOME", "/Users/made-up")
	for in, want := range map[string]string{
		"one\ntwo\n\nthree": "one\ntwo",
		"Cannot resolve\ninfo: Searched in /somewhere/x": "Cannot resolve",
		"in /Users/made-up/x/y and /Users/made-up-too/z": "in ~/x/y and /Users/made-up-too/z",
		strings.Repeat("가", maxProblemText+1):            strings.Repeat("가", maxProblemText) + "…",
	} {
		if got := plainText(in); got != want {
			t.Errorf("%.40q: %.60q", in, got)
		}
	}
}

// diagCase is one language's server asked about files that are not open. To add
// a server: a row here, and its name in eachFile (problems.go) if it cannot be
// asked about a folder but is right about files that are not open.
type diagCase struct {
	name    string
	lang    Lang
	env     string // the program to test with; "": the language's own, found as the app does
	files   map[string]string
	want    map[string]diagWant // by file
	folder  *diagWant           // nil: it cannot be asked about the folder
	breakIt map[string]string   // files that, changed, break the file broken, which stays as it is
	broken  string
}

type diagWant struct {
	state   CheckState
	file    Coverage
	errors  int // -1: some
	missing int
	codes   []string // of the errors that count, in order
	why     string   // part of FileReason
}

var diagCases = []diagCase{
	{name: "ty", lang: Python, files: map[string]string{
		"pyproject.toml": "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n",
		"core.py":        "def helper(n: int) -> int:\n    return n\n",
		"fine.py":        "from core import helper\n\nx: int = helper(1)\n",
		"broken.py":      "s = \"한글🦀🦀\"; n: int = \"x\"\nn.nothing()\n",
		"wants.py":       "import made_up_module\nimport core.nothing\n",
		"syntax.py":      "def f(:\n",
	}, want: map[string]diagWant{
		"fine.py":   {CheckDone, CoverChecked, 0, 0, nil, ""},
		"broken.py": {CheckDone, CoverChecked, 2, 0, nil, ""},
		"wants.py":  {CheckDone, CoverPartial, 1, 1, nil, "찾지 못한 모듈이 1개"},
		"syntax.py": {CheckDone, CoverChecked, -1, 0, nil, ""},
	}, folder: &diagWant{state: CheckDone, file: CoverPartial, errors: -1, missing: 1, why: "찾지 못한 모듈이 1개"},
		breakIt: map[string]string{"core.py": "def helper(n: int, m: int) -> int:\n    return n\n"}, broken: "fine.py"},
	{name: "gopls", lang: "go", files: map[string]string{
		"go.mod":      "module example.test/mine\n\ngo 1.26\n",
		"core.go":     "package mine\n\nfunc helper(n int) int { return n }\n",
		"fine.go":     "package mine\n\nvar X int = helper(1)\n",
		"b/broken.go": "package b\n\nvar s, n = \"한글🦀🦀\", 1 + \"x\"\nvar M int = \"y\"\n",
		"c/wants.go":  "package c\n\nimport (\n\t\"example.invalid/foo\"\n\t\"example.test/mine/nothing\"\n)\n\nvar X = foo.Y\nvar Z = nothing.Z\n",
		"d/ok.go":     "package d\n", // without it gopls does look at the other one
		"d/other.go":  "//go:build made_up\n\npackage d\n\nvar N int = \"x\"\n",
	}, want: map[string]diagWant{
		"fine.go":     {CheckDone, CoverChecked, 0, 0, nil, ""},
		"b/broken.go": {CheckDone, CoverChecked, 2, 0, nil, ""},
		"c/wants.go":  {CheckDone, CoverPartial, 1, 1, []string{"BrokenImport"}, "찾지 못한 모듈이 1개"},
		"d/other.go":  {CheckDone, CoverNone, 0, 0, nil, "어느 꾸러미에도 들지 않은"},
	}, folder: &diagWant{state: CheckDone, file: CoverPartial, errors: 3, missing: 1, why: "보지 못한 파일이 1개"},
		breakIt: map[string]string{"core.go": "package mine\n\nfunc helper(n, m int) int { return n }\n"}, broken: "fine.go"},
	{name: "tsc", lang: "typescript", env: "CODE_READER_TEST_TSC", files: tsDiagFiles, want: tsDiagWant,
		folder:  &diagWant{state: CheckDone, file: CoverPartial, errors: 3, missing: 1, why: "찾지 못한 모듈이 1개"},
		breakIt: map[string]string{"src/core.ts": "export function helper(n: number, m: number) { return n; }\n"}, broken: "src/fine.ts"},
	{name: "vtsls", lang: "typescript", env: "CODE_READER_TEST_VTSLS", files: tsDiagFiles, want: map[string]diagWant{"src/fine.ts": {state: CheckMissing, file: CoverNone}},
		folder: &diagWant{state: CheckMissing, file: CoverNone}},
	{name: "svelteserver", lang: "svelte", env: "CODE_READER_TEST_SVELTESERVER", files: map[string]string{
		"package.json":      `{"name":"made-up","private":true}`,
		"tsconfig.json":     `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"bundler","strict":true,"types":[],"noEmit":true},"include":["src"]}`,
		"src/core.ts":       "export function helper(n: number) { return n; }\n",
		"src/Fine.svelte":   "<script lang=\"ts\">\n  import { helper } from \"./core\";\n  const x: number = helper(1);\n</script>\n\n<p>{x}</p>\n",
		"src/Broken.svelte": "<script lang=\"ts\">\n  const s = \"한글🦀🦀\"; const n: number = \"x\";\n</script>\n\n<p>{n} {s}</p>\n",
	}, want: map[string]diagWant{
		"src/Fine.svelte":   {CheckDone, CoverChecked, 0, 0, nil, ""},
		"src/Broken.svelte": {CheckDone, CoverChecked, 1, 0, []string{"2322"}, ""},
	}, breakIt: map[string]string{"src/core.ts": "export function helper(n: number, m: number) { return n; }\n"}, broken: "src/Fine.svelte"},
}

var tsDiagFiles = map[string]string{
	"package.json":  `{"name":"made-up","private":true}`,
	"tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"bundler","strict":true,"types":[],"noEmit":true,"allowJs":true},"include":["src"]}`,
	"src/core.ts":   "export function helper(n: number) { return n; }\n",
	"src/fine.ts":   "import { helper } from \"./core\";\nexport const x: number = helper(1);\n",
	"src/broken.ts": "const s = \"한글🦀🦀\"; const n: number = \"x\";\nn.nothing();\nexport { s };\n",
	"src/wants.ts":  "import a from \"left-pad\";\nimport b from \"./nothing\";\nexport { a, b };\n",
	"src/plain.js":  "const n = 1;\nn.nothing();\n",
}

var tsDiagWant = map[string]diagWant{
	"src/fine.ts":   {CheckDone, CoverChecked, 0, 0, nil, ""},
	"src/broken.ts": {CheckDone, CoverChecked, 2, 0, []string{"2322", "2339"}, ""},
	"src/wants.ts":  {CheckDone, CoverPartial, 1, 1, []string{"2307"}, "찾지 못한 모듈이 1개"},
	"src/plain.js":  {CheckDone, CoverPartial, 0, 0, nil, "checkJs"},
}

func (w diagWant) check(t *testing.T, what string, a ProblemAnswer) {
	t.Helper()
	t.Logf("%-20s %s", what, brief(a))
	missing := 0
	var codes []string
	for _, p := range a.Items {
		if p.MissingModule {
			missing++
		} else if p.Severity == "error" {
			codes = append(codes, p.Code)
		}
		if p.Path == "" || p.Message == "" || p.Start.Line < 1 || strings.Contains(p.Message, "\n\n") {
			t.Errorf("%s: %+v", what, p)
		}
	}
	if a.State != w.state || a.File != w.file || w.errors >= 0 && a.Errors != w.errors || w.errors < 0 && a.Errors == 0 || missing != w.missing || !strings.Contains(a.FileReason, w.why) || w.codes != nil && !slices.Equal(codes, w.codes) {
		t.Errorf("%s: want %+v, got %s missing=%d %v", what, w, brief(a), missing, codes)
		for _, p := range a.Items {
			t.Logf("  %+v", p)
		}
	}
	if w.state == CheckMissing && a.Reason != noDiagnostics {
		t.Errorf("%s: %q", what, a.Reason)
	}
}

// Real servers, asked about files nobody opened, about files with a fault of
// each kind, and after a change in another file.
func TestDiagnosticsOfServers(t *testing.T) {
	for _, tc := range diagCases {
		t.Run(tc.name, func(t *testing.T) {
			if !slices.Contains(Langs, tc.lang) {
				t.Skipf("%s is not a language of the app yet", tc.lang)
			}
			o := map[string]settings.LanguageServer{}
			if tc.env != "" {
				p := os.Getenv(tc.env)
				if p == "" {
					t.Skipf("%s is not set to the program to test with", tc.env)
				}
				o[string(tc.lang)] = settings.LanguageServer{Command: p}
			} else {
				needServer(t, tc.lang)
			}
			finder := DefaultFinder("") // knows the real home; the servers do not
			t.Setenv("HOME", t.TempDir())
			f := newFixture(t, tc.files, true)
			f.m.Close()
			moved := make(chan struct{}, 1000)
			f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"), LogDir: filepath.Join(f.data, "logs"),
				Interval: 100 * time.Millisecond, Finder: &finder, Servers: o, OnProblems: func(p ProblemsMoved) {
					if p.Lang == tc.lang {
						moved <- struct{}{}
					}
				}})
			ctx := context.Background()
			ask := func(rel string) ProblemAnswer {
				t.Helper()
				var a ProblemAnswer
				waitFor(t, time.Minute, "an answer about "+rel, func() bool {
					if a = f.m.Problems(ctx, rel); rel == "" {
						a = f.m.FolderProblems(ctx, tc.lang)
					}
					if a.State == CheckWaiting && (a.File != CoverNone || a.CheckedAt != 0 || a.Reason == "") {
						t.Errorf("not ready, and %+v", a)
					}
					return a.State != CheckWaiting
				})
				return a
			}
			// the folder first: no file is open
			if tc.folder != nil {
				tc.folder.check(t, "(folder)", ask(""))
			} else if a := ask(""); a.State != CheckMissing || a.Reason == "" {
				t.Errorf("folder: %s", brief(a))
			}
			for _, rel := range slices.Sorted(mapKeys(tc.want)) {
				tc.want[rel].check(t, rel, ask(rel))
			}
			if tc.broken == "" {
				return
			}
			// asking does not have the server ask to be asked again, for ever
			for len(moved) > 0 {
				<-moved
			}
			for range 10 {
				ask(tc.broken)
				time.Sleep(50 * time.Millisecond)
			}
			if n := len(moved); n > 1 {
				t.Errorf("%d times told to ask again though nothing changed", n)
			}
			writeFiles(t, f.root, tc.breakIt)
			waitFor(t, 20*time.Second, tc.broken+" to be broken by another file", func() bool { return f.m.Problems(ctx, tc.broken).Errors > 0 })
			if tc.folder != nil {
				waitFor(t, 20*time.Second, "the same for the folder", func() bool {
					return slices.ContainsFunc(f.m.FolderProblems(ctx, tc.lang).Items, func(p Problem) bool { return p.Path == tc.broken })
				})
			}
		})
	}
}

// What no answer of ty gives away: a file that its settings leave out has an
// empty list, open or not. When this fails, ty tells, and put can say so.
func TestTyDoesNotTellWhatItLeavesOut(t *testing.T) {
	needServer(t, Python)
	finder := DefaultFinder("")
	t.Setenv("HOME", t.TempDir())
	project := "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n"
	f := newFixture(t, map[string]string{"pyproject.toml": project + "[tool.ty.src]\nexclude = [\"out.py\"]\n", "out.py": "n: int = \"x\"\n"}, true)
	f.m.finder = finder
	var a ProblemAnswer
	ask := func() CheckState { a = f.m.Problems(context.Background(), "out.py"); return a.State }
	waitFor(t, time.Minute, "an answer", func() bool { return ask() != CheckWaiting })
	if a.Tool != "ty" {
		t.Skipf("%s", a.Tool)
	}
	if a.State != CheckDone || a.File != CoverChecked || a.Errors != 0 {
		t.Errorf("%s", brief(a))
	}
	time.Sleep(time.Second)                                             // the follower's first look at the folder
	writeFiles(t, f.root, map[string]string{"pyproject.toml": project}) // control
	waitFor(t, 20*time.Second, "the error that is there", func() bool { return ask() == CheckDone && a.Errors == 1 })
}

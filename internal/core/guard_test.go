package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// startCalls are the standard library ways to start or become another program,
// besides importing os/exec.
var startCalls = map[string][]string{
	"os":                    {"StartProcess"},
	"syscall":               {"ForkExec", "Exec", "StartProcess"},
	"golang.org/x/sys/unix": {"Exec", "ForkExec"},
}

// startsPrograms lists the ways a Go source file can start other programs:
// importing os/exec, calling os.StartProcess, syscall.ForkExec, syscall.Exec
// or syscall.StartProcess (also under another import name), a dot import of
// those packages (the calls would not be visible), and cgo (import "C").
func startsPrograms(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return nil, err
	}
	var found []string
	names := map[string]string{} // import name in this file -> package path
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		local := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			local = imp.Name.Name
		}
		switch {
		case path == "os/exec":
			found = append(found, "import os/exec")
		case path == "C":
			found = append(found, "cgo")
		case local == "." && startCalls[path] != nil:
			found = append(found, "dot import "+path)
		}
		names[local] = path
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj != nil { // id.Obj != nil: a local variable, not a package
			return true
		}
		path := names[id.Name]
		if slices.Contains(startCalls[path], sel.Sel.Name) {
			found = append(found, path+"."+sel.Sel.Name)
		}
		return true
	})
	return found, nil
}

// Positive control: the finder catches each way in made-up sources, and
// passes ordinary code.
func TestStartsProgramsFinder(t *testing.T) {
	cases := []struct {
		src  string
		want []string
	}{
		{`package a; import "os/exec"; func f() { exec.Command("x").Run() }`, []string{"import os/exec"}},
		{`package a; import "os"; func f() { os.StartProcess("/bin/x", nil, &os.ProcAttr{}) }`, []string{"os.StartProcess"}},
		{`package a; import "syscall"; func f() { syscall.ForkExec("/bin/x", nil, nil) }`, []string{"syscall.ForkExec"}},
		{`package a; import "syscall"; func f() { syscall.Exec("/bin/x", nil, nil) }`, []string{"syscall.Exec"}},
		{`package a; import sc "syscall"; func f() { sc.StartProcess("/bin/x", nil, nil) }`, []string{"syscall.StartProcess"}},
		{`package a; import o "os"; func f() { g := o.StartProcess; _ = g }`, []string{"os.StartProcess"}},
		{`package a; import . "syscall"; func f() { ForkExec("/bin/x", nil, nil) }`, []string{"dot import syscall"}},
		{`package a; import "golang.org/x/sys/unix"; func f() { unix.Exec("/bin/x", nil, nil) }`, []string{"golang.org/x/sys/unix.Exec"}},
		{`package a; import "C"`, []string{"cgo"}},
		// ordinary code passes
		{`package a; import ("os"; "syscall"); func f() { os.Open("x"); syscall.Kill(1, 0) }`, nil},
		{`package a; type T struct{}; func (T) Exec() {}; func f() { var syscall T; syscall.Exec() }`, nil},
	}
	for _, c := range cases {
		got, err := startsPrograms("case.go", []byte(c.src))
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s\n  got %v, want %v", c.src, got, c.want)
		}
	}
}

// startsInC are the ways C and Objective-C start a program or reach a function
// by its name. The one file with cgo (drag_darwin.go moves the window) must
// have none of them.
var startsInC = regexp.MustCompile(`NSTask|NSWorkspace|NSAppleScript|NSUserUnixTask|NSClassFromString|NSSelectorFromString|performSelector|objc_msgSend|posix_spawn|\b(v?fork|exec[lv]\w*|system|popen|dlopen|dlsym|syscall)\s*\(`)

func TestStartsInC(t *testing.T) {
	for _, s := range []string{`system("x")`, `execve(a, b, c)`, `fork ()`, `[NSTask new]`, `posix_spawnp(&p)`, `popen("x", "r")`, `dlsym(h, "system")`} {
		if !startsInC.MatchString(s) {
			t.Errorf("%s passes", s)
		}
	}
	if s := `dispatch_sync(q, ^{ [NSScreen screens]; }); // the system does it`; startsInC.MatchString(s) {
		t.Errorf("%s caught", s)
	}
}

// appCode gives every Go file of the app: not tests, not tools/ (test-only
// programs).
func appCode(t *testing.T, each func(rel string, src []byte)) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case rel == ".":
				return nil
			case strings.HasPrefix(d.Name(), "."), d.Name() == "node_modules", rel == "tools", rel == "spikes", rel == "frontend", rel == "build":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			return nil
		}
		each(rel, src)
		return nil
	})
}

// screenMay are all methods of App that are bound: what a script in the web view
// can call. A new one fails the test below until it is written here too, by
// someone who has asked what a script could do with it.
//
// None of them, and none to come, may change
//   - a command that is run: languageServers and chat.command (SettingsInfo only
//     shows them),
//   - typography.fontPath: the file it names goes out as the font,
//   - the recent folders: OpenRepo opens what is in them (mayOpen); only a
//     folder the user chose gets there.
//
// So there is no method that takes the settings as a whole, and none that opens
// the settings file: the user edits that. TestScreenCannotChangeCommands tries
// every setter there is.
var screenMay = []string{
	// the folder and its files
	"OpenRepo", "PickRepo", "CurrentRepo", "RecentRepos", "ListFiles", "ReadFile", "ReadImage", "ReadOutside", "WatchFile", "WatchSide",
	"Places", "SetPlaces", "Search", "CancelSearch",
	// trust: yes is said in a system dialog
	"Trust", "SetTrust",
	// language servers and history
	"Languages", "Definition", "References", "Implementation", "Outline", "Symbols", "UseCounts", "Calls", "Types", "Modules", "InlayTypes",
	"Semantic", "Hover", "Highlights", "Problems", "FolderProblems", "CheckNow", "LastAuthors",
	// the change inbox
	"Changes", "CommitChanges", "RecentCommits", "ChangeText", "ChangeReasons", "AskReasons", "KnownReasons", "StopReasons", "ReadMarks", "ReadText", "KeptTexts", "ClearTexts", "SetRead", "SetBase", "WatchChanges",
	// the conversation
	"ChatState", "ChatAsk", "ChatAttach", "ChatStop", "ChatNew", "ChatResume", "CheckPlaces",
	// settings, each its own; CopySettingsPath takes no text
	"Info", "Typography", "Inlays", "SetInlays", "View", "SetView", "Screen", "SetCodeSize", "SetReopen", "ChatPanel", "SetChatPanel",
	"SettingsInfo", "CopySettingsPath",
	// the window
	"SetTitle", "DragWindow",
}

// appMethods are the exported methods of App, in any file of the main package:
// Wails binds them all.
func appMethods(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob("../../*.go")
	var out []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m, err := methodsOf(file, src, "App")
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m...)
	}
	return out
}

func methodsOf(name string, src []byte, typ string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !fn.Name.IsExported() {
			continue
		}
		on := fn.Recv.List[0].Type
		if star, ok := on.(*ast.StarExpr); ok {
			on = star.X
		}
		if id, ok := on.(*ast.Ident); ok && id.Name == typ {
			out = append(out, fn.Name.Name)
		}
	}
	return out, nil
}

func TestBoundMethods(t *testing.T) {
	// control: a method is seen with and without a pointer, others are not
	got, err := methodsOf("case.go", []byte(`package a; type App struct{}; type B struct{}
		func (a *App) One() {}; func (App) Two() {}; func (a *App) three() {}; func (B) Four() {}; func Five() {}`), "App")
	if err != nil || !slices.Equal(got, []string{"One", "Two"}) {
		t.Fatalf("%v %v", got, err)
	}
	app := appMethods(t)
	for _, m := range app {
		if !slices.Contains(screenMay, m) {
			t.Errorf("App.%s is new: what could a script on the screen do with it? Then add it to screenMay", m)
		}
	}
	for _, m := range screenMay {
		if !slices.Contains(app, m) {
			t.Errorf("App.%s is gone: take it out of screenMay", m)
		}
	}
	// Wails also binds what an embedded type has, and any other bound value
	src, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`Bind:\s+\[\]interface\{\}\{app\},`).Match(src) {
		t.Error("main.go binds something besides app")
	}
	src, err = os.ReadFile("../../app.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "app.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if ts, ok := n.(*ast.TypeSpec); ok && ts.Name.Name == "App" {
			for _, fd := range ts.Type.(*ast.StructType).Fields.List {
				if len(fd.Names) == 0 {
					t.Error("App embeds a type: its methods are bound too")
				}
			}
		}
		return true
	})
}

const outsidePath = "github.com/itda-work/code-reader/internal/outside"

func imports(name string, src []byte, path string) (bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == strconv.Quote(path) }), nil
}

// Files outside the folder are read by one package, which only the language
// servers' manager and the core know.
func TestOnlyTwoPlacesReadOutside(t *testing.T) {
	// control
	for src, want := range map[string]bool{
		`package a; import "` + outsidePath + `"`:   true,
		`package a; import o "` + outsidePath + `"`: true,
		`package a; import . "` + outsidePath + `"`: true,
		`package a; import "` + gitlistPath + `"`:   false,
	} {
		if got, err := imports("case.go", []byte(src), outsidePath); err != nil || got != want {
			t.Errorf("%s: %v %v", src, got, err)
		}
	}
	n := 0
	appCode(t, func(rel string, src []byte) {
		uses, err := imports(rel, src, outsidePath)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
		}
		if !uses {
			return
		}
		n++
		if dir := filepath.Dir(rel); dir != "internal/lsp" && dir != "internal/core" {
			t.Errorf("%s uses internal/outside; only internal/lsp and internal/core may", rel)
		}
	})
	if n == 0 {
		t.Error("nothing uses internal/outside: the walk misses it")
	}
}

const gitlistPath = "github.com/itda-work/code-reader/internal/gitlist"

// readsGit counts the places in a source file that use the function what of
// gitlist, under any import name; a dot import of gitlist counts as one.
func readsGit(name string, src []byte, what string) (int, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return 0, err
	}
	n, local := 0, ""
	for _, imp := range f.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path == gitlistPath {
			local = "gitlist"
			if imp.Name != nil {
				local = imp.Name.Name
			}
		}
	}
	if local == "." {
		n++
	}
	ast.Inspect(f, func(x ast.Node) bool {
		if sel, ok := x.(*ast.SelectorExpr); ok && sel.Sel.Name == what {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && id.Name == local {
				n++
			}
		}
		return true
	})
	return n, nil
}

// Earlier file contents and the messages of commits come through one place each,
// which checks the path against the last scan and trust again before it answers.
func TestOnlyChangesReadsBlobs(t *testing.T) {
	// control: made-up callers are caught
	for src, want := range map[string]int{
		`package a; import "` + gitlistPath + `"; func f() { gitlist.Blob() }`:                 1,
		`package a; import g "` + gitlistPath + `"; func f() { x := g.Blob; _ = x }`:           1,
		`package a; import . "` + gitlistPath + `"; func f() { Blob() }`:                       1,
		`package a; import "` + gitlistPath + `"; func f() { gitlist.Head() }`:                 0,
		`package a; type T struct{}; func (T) Blob() {}; func f(gitlist T) { gitlist.Blob() }`: 0,
	} {
		if got, err := readsGit("case.go", []byte(src), "Blob"); err != nil || got != want {
			t.Errorf("%s: %d, want %d (%v)", src, got, want, err)
		}
	}
	for what, only := range map[string]string{"Blob": "internal/changes/changes.go", "Message": "internal/changes/reasons.go"} {
		found := map[string]int{}
		appCode(t, func(rel string, src []byte) {
			n, err := readsGit(rel, src, what)
			if err != nil {
				t.Errorf("%s: %v", rel, err)
			}
			if n > 0 {
				found[rel] = n
			}
		})
		if len(found) != 1 || found[only] != 1 {
			t.Errorf("gitlist.%s is used in %v; only once in %s is allowed", what, found, only)
		}
	}
}

// Only three places in the app start other programs: internal/gitlist (git),
// internal/lsp/spawn.go (language servers, after the trust check) and
// internal/chat/spawn.go (the user's Claude Code). Test files and tools/
// (test-only programs) are not app code.
func TestOnlyThreePlacesStartPrograms(t *testing.T) {
	allowed := map[string]bool{"internal/gitlist/gitlist.go": true, "internal/lsp/spawn.go": true, "internal/chat/spawn.go": true}
	var found, checked []string
	appCode(t, func(rel string, src []byte) {
		ways, err := startsPrograms(rel, src)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			return
		}
		checked = append(checked, rel)
		for _, w := range ways {
			found = append(found, rel+": "+w)
			if w == "cgo" && rel == "drag_darwin.go" {
				if bad := startsInC.FindString(string(src)); bad != "" {
					t.Errorf("%s: %q in its C part", rel, bad)
				}
				continue
			}
			if !allowed[rel] {
				t.Errorf("%s starts programs (%s); only %v may", rel, w, allowed)
			}
		}
	})
	t.Logf("checked %d files; found: %v", len(checked), found)
	if !slices.Contains(checked, "app.go") || !slices.Contains(checked, "internal/lsp/server.go") || !slices.Contains(checked, "internal/chat/chat.go") {
		t.Errorf("the walk missed app code: %v", checked)
	}
}

// opens are the standard library ways to open a port or a socket for others.
var opens = map[string]*regexp.Regexp{
	"net":                   regexp.MustCompile(`^(Listen|FileListener|FilePacketConn)`), // Listen, ListenTCP, ListenConfig, ...
	"net/http":              regexp.MustCompile(`^(ListenAndServe|Serve|ServeTLS|Server)$`),
	"net/http/httptest":     regexp.MustCompile(`^New.*Server$`),
	"net/http/fcgi":         regexp.MustCompile(`^Serve$`),
	"net/rpc":               regexp.MustCompile(`^(Accept|HandleHTTP|Server|NewServer|ServeConn)$`),
	"crypto/tls":            regexp.MustCompile(`^(Listen|NewListener)$`),
	"syscall":               regexp.MustCompile(`^(Listen|Bind|Accept)$`),
	"golang.org/x/sys/unix": regexp.MustCompile(`^(Listen|Bind|Accept)$`),
}

// opensPorts lists what a source file has of them; a dot import counts as one.
func opensPorts(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return nil, err
	}
	var found []string
	names := map[string]string{}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		local := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			local = imp.Name.Name
		}
		if local == "." && opens[path] != nil {
			found = append(found, "dot import "+path)
		}
		names[local] = path
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil {
				if re := opens[names[id.Name]]; re != nil && re.MatchString(sel.Sel.Name) {
					found = append(found, names[id.Name]+"."+sel.Sel.Name)
				}
			}
		}
		return true
	})
	return found, nil
}

// The app opens no port: Claude Code reaches the reader's tools over the pipes
// it was started with.
func TestAppOpensNoPort(t *testing.T) {
	// control: made-up sources are caught, ordinary ones pass
	for src, want := range map[string]string{
		`package a; import "net"; func f() { net.Listen("tcp", "127.0.0.1:0") }`:                 "net.Listen",
		`package a; import n "net"; func f() { n.ListenUnix("unix", nil) }`:                      "net.ListenUnix",
		`package a; import "net"; var c net.ListenConfig`:                                        "net.ListenConfig",
		`package a; import "net/http"; func f() { http.ListenAndServe(":0", nil) }`:              "net/http.ListenAndServe",
		`package a; import "net/http"; var s = &http.Server{}`:                                   "net/http.Server",
		`package a; import . "net"; func f() { Listen("tcp", ":0") }`:                            "dot import net",
		`package a; import "syscall"; func f() { syscall.Bind(1, nil) }`:                         "syscall.Bind",
		`package a; import "net"; func f() { net.ParseIP("x") }`:                                 "",
		`package a; type T struct{}; func (T) Listen() {}; func f() { var net T; net.Listen() }`: "",
	} {
		if got, err := opensPorts("case.go", []byte(src)); err != nil || strings.Join(got, ",") != want {
			t.Errorf("%s: %v %v, want %q", src, got, err, want)
		}
	}
	n := 0
	appCode(t, func(rel string, src []byte) {
		n++
		got, err := opensPorts(rel, src)
		if err != nil || len(got) > 0 {
			t.Errorf("%s opens a port: %v %v", rel, got, err)
		}
	})
	if n < 50 {
		t.Errorf("the walk saw only %d files", n)
	}
}

// closesOutside lists the uses of Close in a source file, called or not, that are in no
// function but letGo: "func: what.Close".
func closesOutside(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, d := range f.Decls {
		in := "var"
		if fn, ok := d.(*ast.FuncDecl); ok {
			in = fn.Name.Name
			if in == "letGo" && fn.Recv == nil {
				continue
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Close" {
				found = append(found, in+": "+types.ExprString(sel))
			}
			return true
		})
	}
	return found, nil
}

// The parts of a folder are ended in one place, all at once. Every other place that
// ended them had an order of its own, and got it wrong.
func TestOnlyLetGoCloses(t *testing.T) {
	// control
	for src, want := range map[string]string{
		`package a; func f() { c.inbox.Close() }`:                    "f: c.inbox.Close",
		`package a; func (c *Core) letGo() { m.Close() }`:            "letGo: m.Close",
		`package a; func f() { atOnce(m.Close) }`:                    "f: m.Close",
		`package a; var end = m.Close`:                               "var: m.Close",
		`package a; func f() { c.manager().Close() }`:                "f: c.manager().Close",
		`package a; func letGo() { m.Close() }; func (C) Close() {}`: "",
	} {
		if got, err := closesOutside("case.go", []byte(src)); err != nil || strings.Join(got, ",") != want {
			t.Errorf("%s: %v %v, want %q", src, got, err, want)
		}
	}
	var found []string
	letsGo := false
	appCode(t, func(rel string, src []byte) {
		if filepath.Dir(rel) != "internal/core" {
			return
		}
		letsGo = letsGo || strings.Contains(string(src), "\nfunc letGo(")
		got, err := closesOutside(rel, src)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
		}
		found = append(found, got...)
	})
	// a folder that turned out to be another one: it has no parts yet
	if !slices.Equal(found, []string{"OpenRepo: r.Close"}) || !letsGo {
		t.Errorf("Close is used in %v; the parts of a folder are closed in letGo only", found)
	}
}

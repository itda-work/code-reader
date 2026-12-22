package core

import (
	"go/ast"
	"go/parser"
	"go/token"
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

// Only three places in the app start other programs: internal/gitlist (git),
// internal/lsp/spawn.go (language servers, after the trust check) and
// internal/chat/spawn.go (the user's Claude Code). Test files and tools/
// (test-only programs) are not app code.
func TestOnlyThreePlacesStartPrograms(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"internal/gitlist/gitlist.go": true, "internal/lsp/spawn.go": true, "internal/chat/spawn.go": true}
	var found, checked []string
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
		ways, err := startsPrograms(rel, src)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			return nil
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
		return nil
	})
	t.Logf("checked %d files; found: %v", len(checked), found)
	if !slices.Contains(checked, "app.go") || !slices.Contains(checked, "internal/lsp/server.go") || !slices.Contains(checked, "internal/chat/chat.go") {
		t.Errorf("the walk missed app code: %v", checked)
	}
}

package lsp

import (
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// What gopls and the go command would do without goEnv, and do not with it. In
// each case the control leaves out the entries named, so that the user's own go
// env file, or go's defaults, count again. Nothing leaves this machine: module
// and proxy addresses are of a server on 127.0.0.1.

type goCase struct {
	what     string
	files    map[string]string
	userEnv  string   // the user's go env file (go env -w); $TAP, $DIR, $MODS
	without  []string // entries of goEnv left out in the control
	ask      string   // "file name": uses of the name are asked for
	happened func(e goEffects) bool
}

type goEffects struct {
	hits    []string // requests at the server on 127.0.0.1
	ran     string   // what the canary programs wrote
	changed []string // files of the folder
	outside []string // processes not in the server's group
}

func goSmall() map[string]string {
	return map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.26\n",
		"a.go":   "package a\n\n// Helper helps.\nfunc Helper() int { return 1 }\n",
		"x/x.go": "package x\n\nimport \"example.test/a\"\n\nvar V = a.Helper()\n",
	}
}

func with(files map[string]string, more ...string) map[string]string {
	for i := 0; i < len(more); i += 2 {
		files[more[i]] = more[i+1]
	}
	return files
}

const needFoo = "module example.test/a\n\ngo 1.26\n\nrequire example.invalid/foo v1.0.0\n"
const usesFoo = "package a\n\nimport \"example.invalid/foo\"\n\nvar Y = foo.Bar(Helper())\n"

// without its sum go does not even try to download it
const sumFoo = "example.invalid/foo v1.0.0 h1:FpIymhIuR9Et3VrGMRMkKiFcMRZJMYbiwFQ4brZM+sQ=\nexample.invalid/foo v1.0.0/go.mod h1:jY3uCThhe7W52fnuWIT8CPULRhYOsmFvJ0q+71hnH/U=\n"

// goModules is a module proxy in a folder with example.invalid/foo in it.
func goModules(t *testing.T) string {
	dir := t.TempDir()
	mod := "module example.invalid/foo\n\ngo 1.26\n"
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, body := range map[string]string{"go.mod": mod, "foo.go": "// Package foo is made up.\npackage foo\n\n// Bar bars.\nfunc Bar(n int) int { return n }\n"} {
		w, err := z.Create("example.invalid/foo@v1.0.0/" + n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	z.Close()
	v := "example.invalid/foo/@v/"
	writeFiles(t, dir, map[string]string{v + "list": "v1.0.0\n", v + "v1.0.0.mod": mod, v + "v1.0.0.zip": b.String(),
		v + "v1.0.0.info": `{"Version":"v1.0.0","Time":"2026-01-01T00:00:00Z"}`})
	return dir
}

func fileList(t *testing.T, root string) map[string]string {
	m := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(root, p)
			m[rel] = string(b)
		}
		return nil
	})
	return m
}

func (c goCase) run(t *testing.T, control bool) goEffects {
	needServer(t, Go)
	finder := DefaultFinder("")
	gopls, _ := finder.Look("gopls")
	home := goHome(t)
	dir := t.TempDir()
	var mu sync.Mutex
	var hits []string
	tap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.Host+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
	}))
	defer tap.Close()
	// a folder of the user's own programs with gopls in it, as ~/go/bin
	canary := filepath.Join(dir, "canary.txt")
	bin := filepath.Join(dir, "bin")
	script := func(name, body string) {
		p := filepath.Join(bin, name)
		writeFiles(t, bin, map[string]string{name: "#!/bin/sh\necho " + name + " >> '" + canary + "'\n" + body + "\n"})
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script("toolexec", `exec "$@"`)
	script("cacheprog", "exit 1")
	if strings.Contains(c.what, "driver") {
		script("gopackagesdriver", "exit 1")
	}
	if err := os.Symlink(gopls, filepath.Join(bin, "gopls")); err != nil {
		t.Fatal(err)
	}
	finder.PathEnv = bin + ":" + finder.PathEnv
	expand := strings.NewReplacer("$TAP", tap.URL, "$DIR", dir, "$MODS", goModules(t)).Replace
	writeFiles(t, home, map[string]string{"Library/Application Support/go/env": expand(c.userEnv)})

	was := Builtin[Go]
	defer func() { Builtin[Go] = was }()
	sp := was[0]
	sp.Env = func(cache string, tools map[string]string) []string {
		env := goEnv(cache, tools)
		if control {
			env = slices.DeleteFunc(env, func(e string) bool {
				k, _, _ := strings.Cut(e, "=")
				return slices.Contains(c.without, k)
			})
		}
		// seen by the server above, whatever address it is for
		return append(env, "HTTPS_PROXY="+tap.URL, "HTTP_PROXY="+tap.URL)
	}
	Builtin[Go] = []Spec{sp}

	f := newFixtureWith(t, c.files, true, func(o *Options) { o.Finder = &finder })
	before := fileList(t, f.root)
	ctx := context.Background()
	rel, name, _ := strings.Cut(c.ask, " ")
	f.m.Viewed(rel)
	f.m.WaitSettled(ctx, Go)
	a := f.m.References(ctx, rel, f.posOf(t, rel, name, 0))
	time.Sleep(1800 * time.Millisecond) // what comes after the answer
	var e goEffects
	_, e.outside = below(f.pid(Go))
	f.m.Close()
	tap.Close()
	e.hits = hits
	if b, err := os.ReadFile(canary); err == nil {
		e.ran = strings.Join(slices.Compact(strings.Fields(string(b))), " ")
	}
	after := fileList(t, f.root)
	for p, body := range after {
		if before[p] != body {
			e.changed = append(e.changed, p)
		}
	}
	slices.Sort(e.changed)
	t.Logf("control %v: %s %q %v; %+v", control, a.State, a.Reason, locKeys(a), e)
	return e
}

func TestGoStaysInBounds(t *testing.T) {
	hit := func(e goEffects) bool { return len(e.hits) > 0 }
	ran := func(what string) func(goEffects) bool {
		return func(e goEffects) bool { return strings.Contains(e.ran, what) }
	}
	wrote := func(e goEffects) bool { return len(e.changed) > 0 }
	for _, c := range []goCase{
		{what: "a toolchain line downloads a Go", files: with(goSmall(), "go.mod", "module example.test/a\n\ngo 1.99.0\n\ntoolchain go1.99.0\n"),
			userEnv: "GOPROXY=$TAP\n", without: []string{"GOTOOLCHAIN", "GOENV", "GOPROXY"}, ask: "a.go Helper()", happened: hit},
		{what: "a missing module is downloaded", files: with(goSmall(), "go.mod", needFoo, "go.sum", sumFoo, "y.go", usesFoo),
			userEnv: "GOPROXY=$TAP\nGOSUMDB=off\n", without: []string{"GOENV", "GOPROXY"}, ask: "a.go Helper()", happened: hit},
		{what: "a private module goes around the proxy", files: with(goSmall(), "go.mod", needFoo, "y.go", usesFoo),
			userEnv: "GOPRIVATE=*.invalid\n", without: []string{"GOENV", "GONOPROXY", "GOVCS"}, ask: "a.go Helper()", happened: hit},
		{what: "the user's -toolexec runs", files: goSmall(),
			userEnv: "GOFLAGS=-toolexec=$DIR/bin/toolexec\n", without: []string{"GOENV", "GOFLAGS"}, ask: "a.go Helper()", happened: ran("toolexec")},
		{what: "the user's GOCACHEPROG runs", files: goSmall(),
			userEnv: "GOCACHEPROG=$DIR/bin/cacheprog\n", without: []string{"GOENV"}, ask: "a.go Helper()", happened: ran("cacheprog")},
		{what: "a driver on PATH runs", files: goSmall(),
			without: []string{"GOPACKAGESDRIVER"}, ask: "a.go Helper()", happened: ran("gopackagesdriver")},
		{what: "go.mod and go.sum are written", files: with(goSmall(), "y.go", usesFoo),
			userEnv: "GOFLAGS=-mod=mod -modcacherw\nGOPROXY=file://$MODS\nGOSUMDB=off\n", without: []string{"GOENV", "GOFLAGS", "GOPROXY", "GOSUMDB"}, ask: "a.go Helper()", happened: wrote},
		{what: "a process that the app cannot stop stays", files: goSmall(),
			without: []string{"GO_TELEMETRY_CHILD"}, ask: "a.go Helper()", happened: func(e goEffects) bool { return len(e.outside) > 0 }},
	} {
		t.Run(c.what, func(t *testing.T) {
			if e := c.run(t, true); !c.happened(e) {
				t.Errorf("control: it did not happen without %v, so this shows nothing: %+v", c.without, e)
			}
			if e := c.run(t, false); len(e.hits) > 0 || e.ran != "" || len(e.changed) > 0 || len(e.outside) > 0 {
				t.Errorf("with the app's environment: %+v", e)
			}
		})
	}
}

// The lines that name programs are not run (go generate runs them), and the C
// compiler is: the trust question says both.
func TestGoGenerateAndCgo(t *testing.T) {
	dir := t.TempDir()
	canary := filepath.Join(dir, "generated")
	files := with(goSmall(), "a.go", "package a\n\n// Helper helps.\nfunc Helper() int { return 1 }\n\n//go:generate /usr/bin/touch "+canary+"\n",
		"c/c.go", "package c\n\n/*\nstatic int three(void) { return 3; }\n*/\nimport \"C\"\n\nimport \"example.test/a\"\n\n// Three is three.\nfunc Three() int {\n\tx := C.three()\n\treturn int(x) + a.Helper()\n}\n")
	f := openGo(t, files)
	ctx := context.Background()
	f.m.Viewed("c/c.go")
	f.settle(t, Go, time.Minute)
	refs := f.m.References(ctx, "a.go", f.posOf(t, "a.go", "Helper()", 0))
	hints := f.m.InlayTypes(ctx, "c/c.go", 1, 40)
	t.Logf("uses %v, types %+v", locKeys(refs), hints.Hints)
	if !slices.Contains(locKeys(refs), "c/c.go:13:19") || len(hints.Hints) != 1 || !strings.Contains(hints.Hints[0].Label, "int") {
		t.Errorf("C code is not read: uses %v, types %+v", locKeys(refs), hints)
	}
	if _, err := os.Stat(canary); err == nil {
		t.Error("the program of a go:generate line ran")
	}
	gocmd, _ := f.m.finder.Look("go")
	cmd := exec.Command(gocmd, "generate", ".") // control
	cmd.Dir = f.root
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(canary); err != nil {
		t.Error("control: go generate did not run the line")
	}
}

// A vendor folder works, which -mod=readonly would break.
func TestGoVendor(t *testing.T) {
	files := with(goSmall(), "go.mod", needFoo, "y.go", usesFoo,
		"vendor/modules.txt", "# example.invalid/foo v1.0.0\n## explicit; go 1.26\nexample.invalid/foo\n",
		"vendor/example.invalid/foo/foo.go", "// Package foo is made up.\npackage foo\n\n// Bar bars.\nfunc Bar(n int) int { return n }\n")
	f := openGo(t, files)
	f.m.Viewed("y.go")
	f.settle(t, Go, time.Minute)
	a := f.m.Definition(context.Background(), "y.go", f.posOf(t, "y.go", "Bar(", 0))
	if got := locKeys(a); !slices.Equal(got, []string{"vendor/example.invalid/foo/foo.go:5:5"}) {
		t.Errorf("%s %q %v", a.State, a.Reason, got)
	}
}

package outside

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// The places here are all made up: a home and a "/" in the test's own folder.
// Nothing asks where the libraries of this machine are.

func realTemp(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	return dir
}

func dirs(fs []Folder) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.dir)
	}
	return out
}

// Every kind of folder: found, opened, and named in words.
func TestLabels(t *testing.T) {
	base := realTemp(t)
	const (
		brewPy = "sys/opt/homebrew/Cellar/python@3.14/3.14.7/Frameworks/Python.framework/Versions/3.14/lib/python3.14"
		std    = "/lib/rustlib/src/rust/library/core/src/option.rs"
	)
	type want struct{ label, rel, lang string }
	files := map[string]want{
		// Rust
		"sys/cellar/rust/1.99.0" + std:                                       {"Rust 표준 라이브러리", "core/src/option.rs", "rust"},
		"home/.rustup/toolchains/made-up" + std:                              {"Rust 표준 라이브러리", "core/src/option.rs", "rust"},
		"home/.cargo/registry/src/" + index + "/itoa-1.0.18/src/lib.rs":      {"itoa 1.0.18", "src/lib.rs", "rust"},
		"home/.cargo/registry/src/" + index + "/md-5-0.10.6/src/lib.rs":      {"md-5 0.10.6", "src/lib.rs", "rust"},
		"home/.cargo/registry/src/" + index + "/a-b-1.0.0-rc.1+x-2/build.rs": {"a-b 1.0.0-rc.1+x-2", "build.rs", "rust"},
		"home/.cargo/git/checkouts/my-kit-0123456789abcdef/9339ca9/a/b.rs":   {"my-kit (git 9339ca9)", "a/b.rs", "rust"},
		// Go
		"sys/cellar/go/libexec/src/fmt/print.go":                                                {"Go 표준 라이브러리", "fmt/print.go", "go"},
		"sys/cellar/go/libexec/src/math/floor_arm64.s":                                          {"Go 표준 라이브러리", "math/floor_arm64.s", "go"},
		"home/go/pkg/mod/golang.org/x/text@v0.44.0/width/width.go":                              {"golang.org/x/text v0.44.0", "width/width.go", "go"},
		"home/go/pkg/mod/example.invalid/!big!name/kit/v2@v2.0.1-!r!c1/kit.go":                  {"example.invalid/BigName/kit/v2 v2.0.1-RC1", "kit.go", "go"},
		"home/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.99.0.darwin-arm64/src/fmt/print.go":    {"Go 표준 라이브러리", "fmt/print.go", "go"},
		"home/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.99.0.darwin-arm64/misc/cgo/example.go": {"golang.org/toolchain v0.0.1-go1.99.0.darwin-arm64", "misc/cgo/example.go", "go"},
		// Python
		brewPy + "/json/__init__.py":                                                      {"Python 3.14 표준 라이브러리", "json/__init__.py", "python"},
		"sys/opt/homebrew/lib/python3.14/site-packages/requests/api.py":                   {"requests", "api.py", "python"},
		"sys/opt/homebrew/lib/python3.14/site-packages/six.py":                            {"six", "six.py", "python"},
		"sys/opt/homebrew/lib/python3.14/site-packages/kit-stubs/sub/a.pyi":               {"kit-stubs", "sub/a.pyi", "python"},
		"home/.local/share/uv/python/cpython-3.15.1-made-up/lib/python3.15t/os.py":        {"Python 3.15t 표준 라이브러리", "os.py", "python"},
		"cache/ty/vendored/typeshed/" + strings.Repeat("0a", 20) + "/stdlib/builtins.pyi": {"Python 타입 선언 (typeshed)", "stdlib/builtins.pyi", "python"},
		"npm/node_modules/pyright/dist/typeshed-fallback/stdlib/json/__init__.pyi":        {"Python 타입 선언 (typeshed)", "stdlib/json/__init__.pyi", "python"},
		"npm/node_modules/pyright/dist/typeshed-fallback/stubs/requests/requests/api.pyi": {"Python 타입 선언 (typeshed)", "stubs/requests/requests/api.pyi", "python"},
		// TypeScript, Svelte
		"npm/node_modules/typescript/lib/lib.es5.d.ts":          {"TypeScript 기본 타입", "lib.es5.d.ts", "typescript"},
		"npm/node_modules/svelte/types/index.d.ts":              {"svelte", "types/index.d.ts", "typescript"},
		"npm/node_modules/svelte/src/index-client.js":           {"svelte", "src/index-client.js", "typescript"},
		"npm/node_modules/svelte/src/store/shared/index-x.d.ts": {"svelte", "src/store/shared/index-x.d.ts", "typescript"},
	}
	// in the same folders, but not such a source file or not where one is put
	not := []string{
		"home/.cargo/registry/src/" + index + "/itoa-1.0.18/README.md",
		"home/.cargo/registry/src/" + index + "/itoa/src/lib.rs",
		"home/.cargo/registry/src/mine/work-1.0.0/src/lib.rs",
		"home/.cargo/git/checkouts/my-kit/9339ca9/src/lib.rs",
		"home/.cargo/git/checkouts/my-kit-0123456789abcdef/main/src/lib.rs",
		"home/go/pkg/mod/loose.go",
		"home/go/pkg/mod/mine/work/main.go",
		"home/go/pkg/mod/mine/@v/main.go",
		"home/go/pkg/mod/mine/work@home/main.go",
		"home/go/pkg/mod/cache/download/golang.org/x/text/@v/a.go",
		"home/go/pkg/mod/golang.org/x/text@v0.44.0/go.mod",
		"home/go/pkg/mod/golang.org/x/text@v0.44.0/testdata/secret.pem",
		brewPy + "/config.cfg",
		"sys/opt/homebrew/lib/python3.14/site-packages/requests/cacert.pem",
		"cache/ty/vendored/typeshed/notes/a.pyi",
		"cache/ty/other.pyi",
		"npm/node_modules/typescript/lib/tsserver.js",
		"npm/node_modules/typescript/lib/lib.ts",
		"npm/node_modules/typescript/package.json",
		"npm/node_modules/svelte/package.json",
		"npm/node_modules/other/index.d.ts",
	}
	extra := map[string]string{
		"sys/cellar/rust/1.99.0/bin/rustc":                      "#!/bin/sh\n",
		"sys/cellar/go/libexec/bin/go":                          "#!/bin/sh\n",
		"sys/cellar/go/libexec/src/builtin/builtin.go":          "package builtin\n",
		"npm/node_modules/pyright/langserver.index.js":          "",
		"npm/node_modules/svelte-language-server/bin/server.js": "",
		"repo/main.go": "package main\n",
	}
	put(t, base, extra)
	for p := range files {
		put(t, base, map[string]string{p: "text of " + p})
	}
	for _, p := range not {
		put(t, base, map[string]string{p: secret})
	}
	at := func(p string) string { return filepath.Join(base, p) }
	must(t, os.MkdirAll(at("sys/bin"), 0o755))
	for name, to := range map[string]string{"rustc": "cellar/rust/1.99.0/bin/rustc", "go": "cellar/go/libexec/bin/go"} {
		must(t, os.Symlink("../"+to, at("sys/bin/"+name)))
	}
	must(t, os.MkdirAll(at("npm/node_modules/.bin"), 0o755))
	for name, to := range map[string]string{"pyright-langserver": "pyright/langserver.index.js", "svelteserver": "svelte-language-server/bin/server.js"} {
		must(t, os.Symlink("../"+to, at("npm/node_modules/.bin/"+name)))
	}

	u := User{Home: at("home"), Getenv: noEnv, sys: at("sys")}
	d := New(at("repo"))
	defer d.Close()
	d.Allow(Rust(u, at("sys/bin/rustc"))...)
	d.Allow(Go(u, at("sys/bin/go"), at("home/config"))...)
	d.Allow(Python(u)...)
	d.Allow(Typeshed(at("cache"))...)
	d.Allow(Pyright(at("npm/node_modules/.bin/pyright-langserver"))...)
	d.Allow(TypeScript(at("npm/node_modules/.bin/svelteserver"))...)
	for p, w := range files {
		src, ok := d.Admit(at(p))
		if got := (Source{at(p), w.label, w.rel, w.lang}); !ok || src != got {
			t.Errorf("%s: %+v %v", p, src, ok)
			continue
		}
		if f, err := d.Read(src.Path); err != nil || f.Content != "text of "+p {
			t.Errorf("%s: %+v %v", p, f, err)
		}
	}
	for _, p := range not {
		reads(t, p, at(p), secret)
		shut(t, d, p, at(p))
	}
}

// A home or a variable that means nothing, or everything, opens nothing wide.
func TestStrangeHomes(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "users/someone")
	const crate = "/registry/src/" + index + "/dep-1.2.3/src/lib.rs"
	mine := []string{
		"users/someone/notes.go", "users/someone/notes.rs", "users/someone/notes.py", "users/someone/notes.d.ts", "users/someone/work/main.go",
		"users/someone/work/a/b.rs", "users/someone/work/src/lib.rs", "users/someone/work/tool.py", "users/other/a.go", "users/other/work/a.rs",
		"notes.go", "notes.py", "work/src/lib.rs",
	}
	for _, p := range mine {
		put(t, base, map[string]string{p: secret})
	}
	put(t, base, map[string]string{"cargo" + crate: lib, "repo/a.go": ""})
	must(t, os.Symlink(home, filepath.Join(base, "to-home")))
	names := []string{"CARGO_HOME", "RUSTUP_HOME", "GOMODCACHE", "GOPATH", "GOENV", "XDG_DATA_HOME", "UV_PYTHON_INSTALL_DIR", "MISE_DATA_DIR", "PYENV_ROOT", "WORKON_HOME"}
	values := []string{"", ".", "..", "work", "~", "/", "//", "/.", "/..", home, home + "/", home + "/work/..", filepath.Dir(home), base, filepath.Join(base, "to-home"), "$HOME", "\x00", home + "\x00", "/nothing/there"}
	homes := []string{"", ".", "work", "~", "/", "//", "/..", home, home + "/", filepath.Join(base, "to-home"), "/nothing/there"}
	all := func(u User) []Folder {
		return slices.Concat(Rust(u, ""), Go(u, "", ""), Python(u))
	}
	check := func(what string, u User) {
		t.Helper()
		got := all(u)
		for _, f := range got {
			// a home that is not the person's says nothing of the person's; what
			// such a folder opens is what counts, below
			if !filepath.IsAbs(f.dir) || f.dir == "/" || u.Home != "/nothing/there" && passes(home, f.dir) {
				t.Errorf("%s: %+v", what, f)
			}
		}
		d := New(filepath.Join(base, "repo"))
		defer d.Close()
		d.Allow(got...)
		for _, p := range mine {
			if src, ok := d.Admit(filepath.Join(base, p)); ok {
				t.Errorf("%s: opens %+v", what, src)
			}
		}
	}
	for _, h := range homes {
		check("HOME="+h, User{Home: h, Getenv: noEnv, sys: base})
		check("HOME="+h+", no environment", User{Home: h, sys: base})
		for _, v := range values {
			check("HOME="+h+", all="+v, User{Home: h, Getenv: func(string) string { return v }, sys: base})
		}
	}
	for _, n := range names {
		for _, v := range values {
			check(n+"="+v, User{Home: home, Getenv: env(n, v), sys: base})
		}
	}
	// control: with the places taken as they are written, the home is open
	d := New(filepath.Join(base, "repo"))
	defer d.Close()
	d.Allow(Folder{"go-std", "go", home, goEnds})
	for _, p := range []string{"users/someone/notes.go", "users/someone/work/main.go"} {
		p = filepath.Join(base, p)
		d.Admit(p)
		if f, err := d.Read(p); err != nil || f.Content != secret {
			t.Errorf("control: %+v %v", f, err)
		}
	}
	// control: a variable that means something is taken
	d.Allow(Rust(User{Home: home, Getenv: env("CARGO_HOME", filepath.Join(base, "cargo"))}, "")...)
	if _, ok := d.Admit(filepath.Join(base, "cargo"+crate)); !ok {
		t.Error("control: CARGO_HOME is not taken")
	}
	// without a home nothing is guessed from the place the app runs in
	if got := all(User{sys: base}); len(got) != 0 {
		t.Errorf("no home: %v", dirs(got))
	}
}

func TestFindGo(t *testing.T) {
	base := realTemp(t)
	at := func(p string) string { return filepath.Join(base, p) }
	put(t, base, map[string]string{
		"go/bin/go": "", "go/src/builtin/builtin.go": "", "go/bin/gofmt": "",
		"shims/tool": "", "not/bin/go": "",
		"c1/go/env": "# GOPATH=/comment\nGOPATH=" + at("w1") + "\ngomodcache=/small\nGOFLAGS=-mod=mod\n",
		"c2/go/env": "GOMODCACHE=" + at("m2") + "/\n GOPATH=/indented\nGOPATH=relative\nno value",
		"c3/go/env": "GOMODCACHE=relative\r\nGOPATH=" + at("a") + ":rel:" + at("b"),
		"other/env": "GOMODCACHE=" + at("elsewhere") + "\n",
		"home/x":    "",
	})
	must(t, os.MkdirAll(at("bin"), 0o755))
	must(t, os.Symlink("../go/bin/go", at("bin/go")))
	must(t, os.Symlink("tool", at("shims/go")))
	must(t, os.MkdirAll(at("pipe/go"), 0o755))
	must(t, syscall.Mkfifo(at("pipe/go/env"), 0o644))
	home := at("home")
	std := [3]string{at("go"), at("home/go"), at("home/go/pkg/mod")}
	for _, c := range []struct {
		what, bin, conf string
		env             []string
		want            [3]string
	}{
		{"nothing set", at("bin/go"), at("none"), nil, std},
		{"no folder for settings", at("bin/go"), "", nil, std},
		{"a relative folder for settings", at("bin/go"), "c1", nil, std},
		{"no go", "", at("none"), nil, [3]string{"", std[1], std[2]}},
		{"a relative go", "go/bin/go", at("none"), nil, [3]string{"", std[1], std[2]}},
		{"a go that is not there", at("nothing/go"), at("none"), nil, [3]string{"", std[1], std[2]}},
		{"a tool manager's go", at("shims/go"), at("none"), nil, [3]string{"", std[1], std[2]}},
		{"a go with no tree", at("not/bin/go"), at("none"), nil, [3]string{"", std[1], std[2]}},
		{"another program", at("go/bin/gofmt"), at("none"), nil, [3]string{"", std[1], std[2]}},
		{"go env -w GOPATH", at("bin/go"), at("c1"), nil, [3]string{at("go"), at("w1"), at("w1/pkg/mod")}},
		{"go env -w GOMODCACHE", at("bin/go"), at("c2"), nil, [3]string{at("go"), at("home/go"), at("m2")}},
		{"a list", at("bin/go"), at("c3"), nil, [3]string{at("go"), at("a") + ":" + at("b"), at("a/pkg/mod")}},
		{"the file is a pipe", at("bin/go"), at("pipe"), nil, std},
		{"GOPATH", at("bin/go"), at("c1"), []string{"GOPATH", at("w9")}, [3]string{at("go"), at("w9"), at("w9/pkg/mod")}},
		{"GOMODCACHE", at("bin/go"), at("c2"), []string{"GOMODCACHE", at("m9")}, [3]string{at("go"), at("home/go"), at("m9")}},
		{"relative GOPATH", at("bin/go"), at("c1"), []string{"GOPATH", "w9"}, [3]string{at("go"), at("w1"), at("w1/pkg/mod")}},
		{"relative GOMODCACHE", at("bin/go"), at("c2"), []string{"GOMODCACHE", "m9"}, [3]string{at("go"), at("home/go"), at("m2")}},
		{"GOENV=off", at("bin/go"), at("c1"), []string{"GOENV", "off"}, std},
		{"another GOENV is not read", at("bin/go"), at("c1"), []string{"GOENV", at("other/env")}, std},
	} {
		root, gopath, mod := FindGo(User{Home: home, Getenv: env(c.env...)}, c.bin, c.conf)
		if got := [3]string{root, gopath, mod}; got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.what, got, c.want)
		}
	}
	for _, h := range []string{"", "/", "home"} {
		if root, gopath, mod := FindGo(User{Home: h}, at("bin/go"), ""); root != at("go") || gopath != "" || mod != "" {
			t.Errorf("HOME=%q: %q %q %q", h, root, gopath, mod)
		}
	}
}

func TestPythonPlaces(t *testing.T) {
	base := realTemp(t)
	want := []string{
		"sys/opt/homebrew/Cellar/python@3.14/3.14.7/Frameworks/Python.framework/Versions/3.14/lib/python3.14",
		"sys/opt/homebrew/lib/python3.14",
		"sys/opt/homebrew/Caskroom/miniconda/base/lib/python3.12",
		"sys/opt/homebrew/Caskroom/miniforge/base/envs/kit/lib/python3.11",
		"sys/usr/local/lib/python3.13",
		"sys/Library/Frameworks/Python.framework/Versions/3.13/lib/python3.13",
		"sys/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework/Versions/3.9/lib/python3.9",
		"sys/Applications/Xcode.app/Contents/Developer/Library/Frameworks/Python3.framework/Versions/3.9/lib/python3.9",
		"home/.local/share/uv/python/cpython-3.12.1-made-up/lib/python3.12",
		"home/.local/share/mise/installs/python/3.12.1/lib/python3.12",
		"home/.pyenv/versions/3.12.1/lib/python3.12",
		"home/.asdf/installs/python/3.12.1/lib/python3.12",
		"home/miniconda3/lib/python3.12",
		"home/anaconda3/envs/kit/lib/python3.12",
		"home/.virtualenvs/kit/lib/python3.12",
		"home/.local/share/virtualenvs/kit-Ab12/lib/python3.12",
		"home/Library/Caches/pypoetry/virtualenvs/kit-Ab12-py3.12/lib/python3.12",
	}
	for _, p := range append([]string{"home/work/venv/lib/python3.12", "home/.venv/lib/python3.12", "sys/opt/homebrew/lib/ruby"}, want...) {
		must(t, os.MkdirAll(filepath.Join(base, p), 0o755))
	}
	got := dirs(Python(User{Home: filepath.Join(base, "home"), Getenv: noEnv, sys: filepath.Join(base, "sys")}))
	for i, p := range got {
		got[i] = strings.TrimPrefix(p, base+"/")
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// the letters of a variable are not a pattern
	odd := filepath.Join(base, `o*d [x]\`)
	must(t, os.MkdirAll(filepath.Join(odd, "versions/a/lib/python3.12"), 0o755))
	must(t, os.MkdirAll(filepath.Join(base, "oXd x", "versions/b/lib/python3.12"), 0o755))
	got = dirs(Python(User{Home: filepath.Join(base, "no-home"), Getenv: env("PYENV_ROOT", odd), sys: "/nothing"}))
	if want := []string{filepath.Join(odd, "versions/a/lib/python3.12")}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Where the TypeScript that a server carries is, in the ways it is installed.
func TestTypeScriptLayouts(t *testing.T) {
	const es5 = "/lib.es5.d.ts"
	for _, c := range []struct {
		what, server string
		files, want  []string
	}{
		{"npm install, vtsls", "node_modules/@vtsls/language-server/bin/vtsls.js",
			[]string{"node_modules/typescript/lib" + es5, "node_modules/svelte/package.json"}, []string{"node_modules/typescript/lib"}},
		{"npm install -g, vtsls", "lib/node_modules/@vtsls/language-server/bin/vtsls.js",
			[]string{"lib/node_modules/@vtsls/language-server/node_modules/typescript/lib" + es5, "lib/node_modules/typescript/lib" + es5},
			[]string{"lib/node_modules/@vtsls/language-server/node_modules/typescript/lib"}},
		{"npm install, svelteserver", "node_modules/svelte-language-server/bin/server.js",
			[]string{"node_modules/typescript/lib" + es5, "node_modules/svelte/package.json"}, []string{"node_modules/typescript/lib", "node_modules/svelte"}},
		{"npm install -g, svelteserver", "lib/node_modules/svelte-language-server/bin/server.js",
			[]string{"lib/node_modules/svelte-language-server/node_modules/typescript/lib" + es5, "lib/node_modules/svelte-language-server/node_modules/svelte/package.json"},
			[]string{"lib/node_modules/svelte-language-server/node_modules/typescript/lib", "lib/node_modules/svelte-language-server/node_modules/svelte"}},
		{"pnpm", ".pnpm/svelte-language-server@1.0.0/node_modules/svelte-language-server/bin/server.js",
			[]string{".pnpm/svelte-language-server@1.0.0/node_modules/typescript/lib" + es5}, []string{".pnpm/svelte-language-server@1.0.0/node_modules/typescript/lib"}},
		{"tsc 7 by npm", "node_modules/typescript/bin/tsc",
			[]string{"node_modules/typescript/lib/tsc.js", "node_modules/@typescript/typescript-made-up/lib" + es5}, []string{"node_modules/@typescript/typescript-made-up/lib"}},
		{"tsc 7 by npm, nested", "lib/node_modules/typescript/bin/tsc",
			[]string{"lib/node_modules/typescript/node_modules/@typescript/typescript-made-up/lib" + es5}, []string{"lib/node_modules/typescript/node_modules/@typescript/typescript-made-up/lib"}},
		{"the native tsc", "Cellar/typescript/7.1.2/libexec/lib/tsc", []string{"Cellar/typescript/7.1.2/libexec/lib" + es5}, []string{"Cellar/typescript/7.1.2/libexec/lib"}},
		{"none", "node_modules/typescript/bin/tsc", []string{"node_modules/typescript/lib/tsc.js"}, nil},
		{"a script in no node_modules", "work/server.js", []string{"work/typescript/lib" + es5, "node_modules/typescript/lib" + es5}, nil},
		{"above the outer node_modules", "a/node_modules/x/bin/x.js", []string{"node_modules/typescript/lib" + es5}, nil},
	} {
		base := realTemp(t)
		at := func(p string) string { return filepath.Join(base, p) }
		put(t, base, map[string]string{c.server: ""})
		for _, p := range c.files {
			put(t, base, map[string]string{p: "//\n"})
		}
		must(t, os.MkdirAll(at("bin"), 0o755))
		must(t, os.Symlink("../"+c.server, at("bin/server")))
		var want []string
		for _, p := range c.want {
			want = append(want, at(p))
		}
		for _, server := range []string{at("bin/server"), at(c.server)} {
			if got := dirs(TypeScript(server)); !slices.Equal(got, want) {
				t.Errorf("%s:\n got %q\nwant %q", c.what, got, want)
			}
		}
		// what the opened folder brings along is its own, whoever finds it
		d := New(base)
		d.Allow(TypeScript(at("bin/server"))...)
		if len(d.folders) != 0 {
			t.Errorf("%s: allowed in the opened folder", c.what)
		}
	}
	for _, p := range []string{"", "server", "/nothing/server", "/"} {
		if got := append(TypeScript(p), Pyright(p)...); got != nil {
			t.Errorf("%q: %v", p, dirs(got))
		}
	}
	if got := append(Typeshed(""), Typeshed("cache")...); got != nil {
		t.Errorf("a cache nowhere: %v", dirs(got))
	}
}

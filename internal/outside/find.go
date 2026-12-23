package outside

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Where the folders are. No program is run to find them and nothing of the
// opened folder is read: a program the app found by itself (lsp.Finder never
// takes one in the opened folder) tells by its own place where its library is,
// and the rest are the places the package managers use. Each folder ends in a
// name that only such a library has, or its files are taken only where the
// package manager puts them (label), so a strange home or variable gives no
// wide folder.

// User is the person's side of the machine.
type User struct {
	Home   string
	Getenv func(string) string // the app's own environment

	sys string // put before the system's places, for tests
}

// home gives a place in the home folder, "" when there is no usable home.
func (u User) home(p string) string {
	if !filepath.IsAbs(u.Home) || filepath.Clean(u.Home) == "/" {
		return ""
	}
	return filepath.Join(u.Home, p)
}

func (u User) get(name string) string {
	if u.Getenv == nil {
		return ""
	}
	return u.Getenv(name)
}

// env gives the absolute path in a variable, else fallback.
func (u User) env(name, fallback string) string {
	if v := u.get(name); filepath.IsAbs(v) && !strings.ContainsRune(v, 0) {
		return filepath.Clean(v)
	}
	return fallback
}

// at makes the folder p below base, which is absolute or "" for none. The home
// folder, and any that holds it, is no library whatever a variable says. Without
// a home that cannot be told, and there is none.
func (u User) at(kind, lang, base, p string, ends []string) []Folder {
	home := u.home("")
	if base == "" || home == "" {
		return nil
	}
	dir := filepath.Join(base, p)
	if passes(home, dir) {
		return nil
	}
	return []Folder{{kind, lang, dir, ends}}
}

var (
	rsEnds = []string{".rs"}
	goEnds = []string{".go", ".s"}
	pyEnds = []string{".py", ".pyi"}
	tsEnds = []string{".d.ts"} // the library's declarations; its programs are not the reader's
)

const rustSrc = "lib/rustlib/src/rust/library"

// Rust gives the library source beside rustc and of every rustup toolchain
// (rust-toolchain.toml picks one, so all that are installed), the registry's
// crates and the git checkouts. rustc is the program the app found; rustup's
// proxy is a link to rustup and tells nothing.
func Rust(u User, rustc string) []Folder {
	var out []Folder
	if real := program(rustc, "rustc"); real != "" {
		out = append(out, Folder{"rust-std", "rust", filepath.Join(filepath.Dir(filepath.Dir(real)), rustSrc), rsEnds})
	}
	for _, t := range glob(u.env("RUSTUP_HOME", u.home(".rustup")), "toolchains/*") {
		out = append(out, u.at("rust-std", "rust", t, rustSrc, rsEnds)...)
	}
	cargo := u.env("CARGO_HOME", u.home(".cargo"))
	out = append(out, u.at("crate", "rust", cargo, "registry/src", rsEnds)...)
	return append(out, u.at("crate-git", "rust", cargo, "git/checkouts", rsEnds)...)
}

// Go gives the standard library and the module cache; toolchains that go
// downloaded are in there too. See FindGo for the arguments.
func Go(u User, goBin, configDir string) []Folder {
	root, _, mod := FindGo(u, goBin, configDir)
	var out []Folder
	if root != "" {
		out = append(out, Folder{"go-std", "go", filepath.Join(root, "src"), goEnds})
	}
	return append(out, u.at("go-mod", "go", mod, "", goEnds)...)
}

// FindGo tells where Go keeps its sources, without running go. root (GOROOT) is
// two folders above the real go program goBin, "" when that is not a Go tree.
// gopath (GOPATH, may be a list) and modcache (GOMODCACHE) are found as go does:
// the app's environment, then what `go env -w` wrote into configDir/go/env
// (configDir is os.UserConfigDir), then the places in the home folder; only
// absolute paths count, and "" is none.
//
// These are what the user set, for a language server's environment. What may be
// read is judged after: Go leaves out a module cache that is the home folder.
func FindGo(u User, goBin, configDir string) (root, gopath, modcache string) {
	if real := program(goBin, "go"); real != "" {
		dir := filepath.Dir(filepath.Dir(real))
		if isFile(filepath.Join(dir, "src/builtin/builtin.go")) {
			root = dir
		}
	}
	// GOENV names another file, or "off", and go leaves the usual one alone.
	// The other is not read: it could be in the opened folder.
	set := map[string]string{}
	if u.get("GOENV") == "" && filepath.IsAbs(configDir) {
		set = goEnv(filepath.Join(configDir, "go/env"))
	}
	list := func(s string) string {
		all := filepath.SplitList(s)
		return strings.Join(slices.DeleteFunc(all, func(p string) bool { return !filepath.IsAbs(p) }), ":")
	}
	for _, s := range []string{u.get("GOPATH"), set["GOPATH"], u.home("go")} {
		if gopath = list(s); gopath != "" {
			break
		}
	}
	modcache = u.env("GOMODCACHE", "")
	if modcache == "" && filepath.IsAbs(set["GOMODCACHE"]) {
		modcache = filepath.Clean(set["GOMODCACHE"])
	}
	if modcache == "" && gopath != "" {
		modcache = filepath.Join(filepath.SplitList(gopath)[0], "pkg/mod")
	}
	return root, gopath, modcache
}

// goEnv reads the file as go does: NAME=value lines, nothing trimmed.
func goEnv(file string) map[string]string {
	out := map[string]string{}
	if !isFile(file) {
		return out
	}
	f, err := os.Open(file)
	if err != nil {
		return out
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	for l := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(strings.TrimSuffix(l, "\n"), "="); ok && k != "" && k[0] >= 'A' && k[0] <= 'Z' {
			out[k] = v
		}
	}
	return out
}

// Python gives the lib/python3.N, site-packages included, of every interpreter
// in the places the installers use and of the environments that tools keep in
// one place. An environment anywhere else is somebody's folder.
func Python(u User) []Folder {
	const lib = "lib/python3.*"
	var out []Folder
	add := func(base, pat string) {
		for _, d := range glob(base, pat) {
			out = append(out, u.at("py", "python", d, "", pyEnds)...)
		}
	}
	for _, brew := range []string{"/opt/homebrew", "/usr/local"} {
		brew = filepath.Join("/", u.sys, brew)
		add(brew, "Cellar/python@3.*/*/Frameworks/Python.framework/Versions/3.*/"+lib)
		add(brew, lib) // the site-packages that the ones above link to
		add(brew, "Caskroom/mini*/base/"+lib)
		add(brew, "Caskroom/mini*/base/envs/*/"+lib)
	}
	for _, versions := range []string{
		"/Library/Frameworks/Python.framework/Versions",
		"/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework/Versions",
		"/Applications/Xcode.app/Contents/Developer/Library/Frameworks/Python3.framework/Versions",
	} {
		add(filepath.Join("/", u.sys, versions), "3.*/"+lib)
	}
	data := u.env("XDG_DATA_HOME", u.home(".local/share"))
	in := func(base, p string) string { // base is "" without a home
		if base == "" {
			return ""
		}
		return filepath.Join(base, p)
	}
	add(u.env("UV_PYTHON_INSTALL_DIR", in(data, "uv/python")), "*/"+lib)
	add(u.env("MISE_DATA_DIR", in(data, "mise")), "installs/python/*/"+lib)
	add(u.env("PYENV_ROOT", u.home(".pyenv")), "versions/*/"+lib)
	add(u.home(".asdf"), "installs/python/*/"+lib)
	for _, conda := range []string{"miniconda3", "anaconda3", "miniforge3", "mambaforge"} {
		add(u.home(conda), lib)
		add(u.home(conda), "envs/*/"+lib)
	}
	add(u.env("WORKON_HOME", u.home(".virtualenvs")), "*/"+lib)
	add(in(data, "virtualenvs"), "*/"+lib) // pipenv
	add(u.home("Library/Caches/pypoetry/virtualenvs"), "*/"+lib)
	return out
}

// Typeshed gives the declarations ty carries. It writes them, a file when an
// answer first names it, into the cache folder the app gives it (cache, its
// XDG_CACHE_HOME). Only they are read there, not the rest of the app's data.
func Typeshed(cache string) []Folder {
	if !filepath.IsAbs(cache) {
		return nil
	}
	return []Folder{{"typeshed", "python", filepath.Join(cache, "ty/vendored/typeshed"), []string{".pyi"}}}
}

// Pyright gives the declarations it carries, beside its script. server is the
// program the app found.
func Pyright(server string) []Folder {
	real := program(server, "")
	if real == "" {
		return nil
	}
	return []Folder{{"typeshed", "python", filepath.Join(filepath.Dir(real), "dist/typeshed-fallback"), []string{".pyi"}}}
}

// TypeScript gives the declarations of the TypeScript that a server carries:
// tsc, vtsls or svelteserver, the program the app found. They are beside the
// native tsc, and for a script where Node finds the package from there. What the
// opened folder has in its own node_modules is in the opened folder.
//
// svelteserver also carries a svelte. For a folder without its own, that is where
// it finds the runes, the elements and the functions; their definitions are in
// .js files too.
func TypeScript(server string) []Folder {
	real := program(server, "")
	if real == "" {
		return nil
	}
	var out []Folder
	lib := func(dir string) bool {
		if !isFile(filepath.Join(dir, "lib.es5.d.ts")) {
			return false
		}
		out = append(out, Folder{"ts-lib", "typescript", dir, tsEnds})
		return true
	}
	if lib(filepath.Dir(real)) {
		return out
	}
	node(real, func(modules string) bool {
		// 7 has its library in a package for each kind of machine
		found := lib(filepath.Join(modules, "typescript/lib"))
		for _, m := range []string{modules, filepath.Join(modules, "typescript/node_modules")} {
			for _, d := range glob(m, "@typescript/typescript-*/lib") {
				found = lib(d) || found
			}
		}
		return found
	})
	if strings.Contains(real, "/node_modules/svelte-language-server/") {
		node(real, func(modules string) bool {
			dir := filepath.Join(modules, "svelte")
			if !isFile(filepath.Join(dir, "package.json")) {
				return false
			}
			out = append(out, Folder{"npm", "typescript", dir, []string{".d.ts", ".js"}})
			return true
		})
	}
	return out
}

// node shows the node_modules folders where Node looks for a package that the
// script needs, the nearest first, until found says it is there. The folders are
// only those of a script that is itself in one.
func node(script string, found func(modules string) bool) {
	top := strings.Index(script, "/node_modules/")
	if top < 0 {
		return
	}
	for dir := filepath.Dir(script); len(dir) >= top && dir != "/"; dir = filepath.Dir(dir) {
		if filepath.Base(dir) != "node_modules" && found(filepath.Join(dir, "node_modules")) {
			return
		}
	}
}

// program follows the links of a program the app found. "" when it is not there
// or, with a name given, is not that program.
func program(p, name string) string {
	if !filepath.IsAbs(p) {
		return ""
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil || name != "" && filepath.Base(real) != name || !isFile(real) {
		return ""
	}
	return real
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

var globEscape = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// glob is filepath.Glob below base, whose own letters mean nothing.
func glob(base, pat string) []string {
	if !filepath.IsAbs(base) {
		return nil
	}
	got, _ := filepath.Glob(filepath.Join(globEscape.Replace(base), pat))
	return got
}

var (
	crateName = regexp.MustCompile(`^(.+?)-(\d+\.\d+\.\d+.*)$`) // md-5-0.10.6
	hashed    = regexp.MustCompile(`^(.+)-[0-9a-f]{16}$`)       // itoa-0123456789abcdef
	commit    = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	capital   = regexp.MustCompile(`![a-z]`)             // in the module cache
	minor     = regexp.MustCompile(`^python(3\.\d+t?)$`) // t: without the global lock
)

// label says in words where the file rel of the folder is from, and its name
// there. ok is false for a file that is not where the package manager puts one.
func (f Folder) label(rel string) (from, name string, ok bool) {
	seg := strings.Split(rel, "/")
	rest := func(n int) string { return strings.Join(seg[n:], "/") }
	switch f.kind {
	case "rust-std":
		return "Rust 표준 라이브러리", rel, true
	case "crate": // index.crates.io-<hash>/<crate>-<version>/src/lib.rs
		if len(seg) > 2 && hashed.MatchString(seg[0]) {
			if m := crateName.FindStringSubmatch(seg[1]); m != nil {
				return m[1] + " " + m[2], rest(2), true
			}
		}
	case "crate-git": // <repository>-<hash>/<commit>/src/lib.rs
		if len(seg) > 2 && commit.MatchString(seg[1]) {
			if m := hashed.FindStringSubmatch(seg[0]); m != nil {
				return m[1] + " (git " + seg[1] + ")", rest(2), true
			}
		}
	case "go-std":
		return "Go 표준 라이브러리", rel, true
	case "go-mod": // golang.org/x/text@v0.44.0/width/width.go, capitals as !c
		for i, s := range seg[:len(seg)-1] {
			mod, version, ok := strings.Cut(s, "@")
			if !ok {
				continue
			}
			if mod == "" || !strings.HasPrefix(version, "v") {
				break
			}
			mod = strings.Join(append(seg[:i:i], mod), "/")
			if src, ok := strings.CutPrefix(rest(i+1), "src/"); ok && mod == "golang.org/toolchain" {
				return "Go 표준 라이브러리", src, true
			}
			from := capital.ReplaceAllStringFunc(mod+" "+version, func(s string) string { return strings.ToUpper(s[1:]) })
			return from, rest(i + 1), true
		}
	case "py":
		if len(seg) == 2 && seg[0] == "site-packages" { // a package of one file
			return strings.TrimSuffix(seg[1], filepath.Ext(seg[1])), seg[1], true
		}
		if seg[0] == "site-packages" && len(seg) > 2 {
			return seg[1], rest(2), true
		}
		if m := minor.FindStringSubmatch(filepath.Base(f.dir)); m != nil {
			return "Python " + m[1] + " 표준 라이브러리", rel, true
		}
	case "typeshed": // ty puts a commit first
		if commit.MatchString(seg[0]) {
			seg = seg[1:]
		}
		if len(seg) > 1 && (seg[0] == "stdlib" || seg[0] == "stubs") {
			return "Python 타입 선언 (typeshed)", rest(0), true
		}
	case "ts-lib":
		return "TypeScript 기본 타입", rel, true
	case "npm":
		return filepath.Base(f.dir), rel, true
	}
	return "", "", false
}

package lsp

import (
	"os"
	"path/filepath"
	"strings"
)

// Finder looks for executables without relying on the shell's PATH: an app
// started from Finder gets PATH=/usr/bin:/bin:/usr/sbin:/sbin.
//
// It looks in the absolute entries of the inherited PATH first, then in the
// usual install places. Entries that are relative (".", "bin") or inside the
// opened folder are skipped: the opened folder must not be able to supply the
// language server or the tools it runs.
type Finder struct {
	Home    string   // user's home folder
	PathEnv string   // inherited PATH
	Extra   []string // more folders, tried after PathEnv and before the usual places
	Exclude string   // opened folder; executables inside it are never picked
	Only    bool     // search PathEnv and Extra only, not the usual places (for tests)
}

// DefaultFinder uses this process's environment.
func DefaultFinder(exclude string) Finder {
	home, _ := os.UserHomeDir()
	return Finder{Home: home, PathEnv: os.Getenv("PATH"), Exclude: exclude}
}

// Dirs are the folders searched, in order.
func (f Finder) Dirs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" || !filepath.IsAbs(d) {
			return
		}
		d = filepath.Clean(d)
		if seen[d] || f.through(d) {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	for _, d := range filepath.SplitList(f.PathEnv) {
		add(d)
	}
	for _, d := range f.Extra {
		add(d)
	}
	if f.Only {
		return out
	}
	// Package-manager folders before ~/.cargo/bin: the programs there are
	// usually rustup proxies, which pick the toolchain from the opened
	// folder's rust-toolchain.toml (and fail for components not installed).
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		add(d)
	}
	if f.Home != "" {
		add(filepath.Join(f.Home, ".local/bin"))
		add(filepath.Join(f.Home, ".cargo/bin"))
		add(filepath.Join(f.Home, "go/bin")) // go install
	}
	add("/usr/local/go/bin") // the installer of go.dev
	for _, d := range []string{"/usr/bin", "/bin"} {
		add(d)
	}
	return out
}

// inside reports whether p is the opened folder or inside it. Both sides are
// compared with links resolved: a caller that passes Exclude through a link
// (/var -> /private/var on macOS) must not let the folder's own programs
// through. A side that cannot be resolved (a path that does not exist) is
// compared as written.
func (f Finder) inside(p string) bool {
	if f.Exclude == "" {
		return false
	}
	return under(resolve(p), resolve(f.Exclude))
}

// through reports whether p is inside the opened folder or its path, as
// written, passes through it. A link in the opened folder is the folder's too,
// wherever it leads now: the folder could turn it to another program.
func (f Finder) through(p string) bool {
	for p = filepath.Clean(p); ; p = filepath.Dir(p) {
		if f.inside(p) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

func resolve(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return filepath.Clean(p)
}

func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// Look returns the absolute path of the first executable named name.
func (f Finder) Look(name string) (string, bool) {
	if filepath.IsAbs(name) {
		name = filepath.Clean(name)
		if isExec(name) && !f.through(name) {
			return name, true
		}
		return "", false
	}
	if strings.ContainsRune(name, filepath.Separator) {
		return "", false // relative paths with folders are never resolved
	}
	// A rustup proxy (a link to the rustup program) is taken only when no
	// real program of that name is found: a proxy fails for components that
	// are not installed and picks its toolchain from the opened folder's
	// rust-toolchain.toml.
	proxy := ""
	for _, d := range f.Dirs() {
		p := filepath.Join(d, name)
		if !isExec(p) || f.inside(p) {
			continue
		}
		if IsRustupProxy(p) {
			if proxy == "" {
				proxy = p
			}
			continue
		}
		return p, true
	}
	return proxy, proxy != ""
}

// IsRustupProxy reports whether p is one of rustup's proxies (cargo, rustc,
// rust-analyzer ... linked to the rustup program).
func IsRustupProxy(p string) bool {
	if filepath.Base(p) == "rustup" {
		return false
	}
	real, err := filepath.EvalSymlinks(p)
	return err == nil && filepath.Base(real) == "rustup"
}

func isExec(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

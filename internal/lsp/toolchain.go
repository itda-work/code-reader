package lsp

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/itda-work/code-reader/internal/watch"
)

// rustup's stand-ins (cargo, rustc, rust-analyzer) obey the rustup file of the
// folder they are run in. One that names a toolchain by its path makes them run
// the programs there, so they are not run where there is one. A cargo and rustc
// outside rustup do not read the file.

const ownToolchainWhy = "rust-toolchain.toml이 컴파일러의 자리를 직접 정하고 있어 돌리지 않았습니다. 앱은 저장소가 정한 컴파일러를 쓰지 않습니다."

func standIns(programs ...string) bool { return slices.ContainsFunc(programs, IsRustupProxy) }

func toolchainFile(base string) bool {
	return base == "rust-toolchain.toml" || base == "rust-toolchain"
}

// ownToolchain says whether the rustup file for dir names a toolchain by its
// path.
func ownToolchain(dir string) bool {
	for ; ; dir = filepath.Dir(dir) {
		for _, n := range []string{"rust-toolchain.toml", "rust-toolchain"} {
			if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil && namesPath(b) {
				return true
			}
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// namesPath errs on the side of not running: a backslash can spell the key in
// another way (nothing that belongs in the file needs one), and a rust-toolchain
// of one line may be the path itself.
func namesPath(file []byte) bool {
	return pathKey.Match(file) || bytes.HasPrefix(bytes.TrimSpace(file), []byte("/"))
}

var pathKey = regexp.MustCompile(`\\|\bpath["']?\s*=`)

// namesCompiler says whether rust-analyzer, or the cargo and rustc it runs,
// would be the repository's. It runs them in the opened folder, or, when that
// has no Cargo.toml, in the folders right below that do.
func (m *Manager) namesCompiler(server string, tools map[string]string) bool {
	if !standIns(server, tools["cargo"], tools["rustc"]) {
		return false
	}
	root := m.o.Repo.Path()
	if ownToolchain(root) {
		return true
	}
	isCrate := func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, "Cargo.toml"))
		return err == nil
	}
	if isCrate(root) {
		return false
	}
	ents, _ := os.ReadDir(root)
	return slices.ContainsFunc(ents, func(e os.DirEntry) bool {
		dir := filepath.Join(root, e.Name())
		return isCrate(dir) && ownToolchain(dir)
	})
}

// movesToolchain: after this change rust-analyzer can run other programs.
func movesToolchain(c watch.Change) bool {
	base := path.Base(c.Path)
	return toolchainFile(base) || base == "Cargo.toml"
}

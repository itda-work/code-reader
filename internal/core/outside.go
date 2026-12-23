package core

import (
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/repo"
)

// OutsideFile is what ReadOutside gives, under a name the shell can use without
// knowing internal/outside (guard_test.go: only core and lsp do).
type OutsideFile = outside.File

// ReadOutside reads a library's source file outside the folder, one that an
// answer of a language server named (#18).
func (c *Core) ReadOutside(path string) (OutsideFile, error) {
	m := c.manager()
	if m == nil {
		return OutsideFile{}, ErrNoRepo
	}
	f, err := m.ReadOutside(path)
	if err == nil && !m.Trusted() { // trust may have been taken back while it was read
		return OutsideFile{}, lsp.ErrNotTrusted
	}
	return f, err
}

// ReadImage reads a picture of the open repository.
func (c *Core) ReadImage(rel string) (repo.Image, error) {
	r := c.current()
	if r == nil {
		return repo.Image{}, ErrNoRepo
	}
	return r.ReadImage(rel)
}

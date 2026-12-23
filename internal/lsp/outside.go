package lsp

import "github.com/itda-work/code-reader/internal/outside"

// ReadOutside reads a library's source file outside the folder, one that an
// answer of a language server named (Location.Source). No answer names one yet,
// so every path is refused.
func (m *Manager) ReadOutside(string) (outside.File, error) {
	if !m.Trusted() {
		return outside.File{}, ErrNotTrusted
	}
	return outside.File{}, outside.ErrNotNamed
}

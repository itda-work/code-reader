// Package outside reads library source files outside the opened folder: only
// inside folders the app found by itself, only source files of the language,
// and only files a language server's answer named (#18).
package outside

import "github.com/itda-work/code-reader/internal/repo"

// Source is a file outside the opened folder that may be read.
type Source struct {
	Path  string `json:"path"`  // absolute, links resolved: what ReadOutside takes
	Label string `json:"label"` // "itoa 1.0.18", "Rust 표준 라이브러리"
	Rel   string `json:"rel"`   // the place inside that library: "src/lib.rs"
	Lang  string `json:"lang"`
}

// File is a file read from outside. Its Path is the absolute path, so every
// door of the opened folder refuses it (repo.CleanRel).
type File struct {
	repo.File
	Outside *Source `json:"outside"`
}

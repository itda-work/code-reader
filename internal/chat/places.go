package chat

import (
	"path/filepath"
	"strings"

	"github.com/itda-work/code-reader/internal/repo"
)

// maxPlaces bounds one question about places.
const maxPlaces = 1000

// Place is a place an answer names: a path as written, and lines.
type Place struct {
	Path string `json:"path"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

// Checked is a place after a look at the opened folder. Only one with OK may
// be opened, by Rel.
type Checked struct {
	Place
	OK     bool   `json:"ok"`
	Rel    string `json:"rel"`
	Reason string `json:"reason"` // why not: "file" (not in the folder) or "lines"
	Hash   string `json:"hash"`   // with OK: of the file's content now
}

// Check looks each place up. An answer is only a claim: the file must be
// inside the opened folder (repo.Locate) and have the lines. A place outside
// and a place that is not there look the same.
func Check(r *repo.Repo, places []Place) []Checked {
	if len(places) > maxPlaces {
		places = places[:maxPlaces]
	}
	type file struct {
		lines int // 0: not a text file
		hash  string
	}
	files := map[string]file{} // by relative name
	out := make([]Checked, 0, len(places))
	for _, p := range places {
		c := Checked{Place: p, Reason: "file"}
		if rel, ok := locate(r, p.Path); ok {
			now, seen := files[rel]
			if !seen {
				if f, err := r.Read(rel); err == nil && f.Kind == repo.KindText {
					now = file{len(fileLines(f.Content)), f.Hash}
				}
				files[rel] = now
			}
			if now.lines > 0 {
				c.Reason = "lines"
				if p.From >= 1 && p.From <= p.To && p.To <= now.lines {
					c.OK, c.Rel, c.Reason, c.Hash = true, rel, "", now.hash
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// fileLines are the lines of a file; a line break at its end begins no other.
func fileLines(content string) []string {
	l := splitLines(content)
	if n := len(l); n > 1 && l[n-1] == "" {
		l = l[:n-1]
	}
	return l
}

func locate(r *repo.Repo, path string) (string, bool) {
	if strings.HasPrefix(path, "/") {
		return r.Locate(path)
	}
	rel, err := repo.CleanRel(path) // refuses ".." outright
	if err != nil {
		return "", false
	}
	return r.Locate(filepath.Join(r.Path(), rel))
}

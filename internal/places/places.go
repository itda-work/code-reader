// Package places keeps where the user was reading in each folder: the tabs, the
// file in front, the one in the side pane, and for each file the lines on
// screen, the selection and what was folded.
//
// One file per folder in the app's data folder, named by the hash of the
// folder's real path; nothing is written into the folder itself. It holds places
// only, no text. Losing it costs a few clicks, so a broken file counts as none
// and the next save takes its place.
package places

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/itda-work/code-reader/internal/repo"
)

// Folder holds the files, inside the data folder.
const Folder = "places"

// Version is written to each file. A larger one is of a newer app.
const Version = 1

// What is kept at most. The screen, which may be running a script of the
// repository, decides what is saved.
const (
	MaxTabs  = 12
	MaxFiles = 50
	MaxFolds = 200 // of one file
	MaxBytes = 256 << 10
	maxPath  = 4096
	maxPos   = 1 << 30
)

// File is where a file was being read.
type File struct {
	Path   string   `json:"path"`
	Line   int      `json:"line"`   // the top line on screen, from 1
	Anchor [2]int   `json:"anchor"` // of the selection: line from 1, column from 0 (UTF-16)
	Head   [2]int   `json:"head"`
	Folds  [][2]int `json:"folds"` // pairs of offsets (UTF-16), good only for the text of Hash
	Hash   string   `json:"hash"`  // of the content (repo.File.Hash)
}

// Tab is one tab.
type Tab struct {
	Path string `json:"path"`
	Keep bool   `json:"keep"` // false: the one tab the next file takes over
}

// Places is all that is kept of a folder.
type Places struct {
	Version int    `json:"version"`
	Tabs    []Tab  `json:"tabs"`   // in the order of the strip
	Active  string `json:"active"` // the file in front, "" for none
	Side    string `json:"side"`   // the file in the side pane, "" when closed
	Files   []File `json:"files"`  // the last seen first
}

// ErrNewer means a newer app wrote the file: it is neither used nor changed.
var ErrNewer = errors.New("더 새로운 판의 앱이 쓴 보던 자리입니다. 읽지도 고치지도 않습니다")

var errBroken = errors.New("places: broken file")

// Store is the places of one folder.
type Store struct {
	mu   sync.Mutex
	path string
}

// New is the store for the folder at root, a real path.
func New(dataDir, root string) *Store {
	sum := sha256.Sum256([]byte(root))
	return &Store{path: filepath.Join(dataDir, Folder, hex.EncodeToString(sum[:])+".json")}
}

// Load gives what was kept; nothing when there is no file, a broken one or one
// of a newer app.
func (s *Store) Load() Places {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, _, err := s.load()
	if err != nil {
		p = Places{}
	}
	return clean(p)
}

func (s *Store) load() (Places, []byte, error) {
	f, err := os.Open(s.path)
	if err != nil {
		return Places{}, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return Places{}, nil, err
	}
	// The version first: the rest of a newer file may have another shape, and it
	// may be larger than this app allows. Decoding stops where it is known.
	if v, ok := versionOf(b); !ok {
		return Places{}, b, errBroken
	} else if v > Version {
		return Places{}, b, ErrNewer
	}
	var p Places
	if len(b) > MaxBytes || json.Unmarshal(b, &p) != nil || p.Version < 1 {
		return Places{}, b, errBroken
	}
	return p, b, nil
}

// versionOf reads "version" of the object that b begins, which may be cut.
func versionOf(b []byte) (int, bool) {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return 0, false
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return 0, false
		}
		if key == "version" {
			var v int
			err := d.Decode(&v)
			return v, err == nil
		}
		var skip json.RawMessage
		if d.Decode(&skip) != nil {
			return 0, false
		}
	}
	return 0, false
}

// Save keeps p, without what may not be kept: names that are not of a file
// inside the folder, and what is over the limits. What is there already is not
// written again.
func (s *Store) Save(p Places) error {
	p = clean(p)
	b, err := json.Marshal(p)
	for err == nil && len(b) > MaxBytes && len(p.Files) > 0 {
		p.Files = p.Files[:len(p.Files)*3/4]
		b, err = json.Marshal(p)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, was, err := s.load()
	if errors.Is(err, ErrNewer) {
		return err
	}
	if err == nil && bytes.Equal(was, b) {
		return nil
	}
	if err := write(s.path, b); err != nil {
		return fmt.Errorf("보던 자리를 저장하지 못했습니다: %w", reason(err))
	}
	return nil
}

// write puts b at path in one step: a temporary file of the same folder, then a
// rename. The file is 0600, its folder 0700.
func write(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "places.*.tmp") // 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// reason is err without the path, which holds the user's name.
func reason(err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		return pe.Err
	case errors.As(err, &le):
		return le.Err
	}
	return err
}

// clean is p with only what this app could have written: each file once, by its
// plain name inside the folder.
func clean(p Places) Places {
	out := Places{Version: Version, Tabs: []Tab{}, Files: []File{}}
	name := func(path string) string { // "" when it is no such name
		if c, err := repo.CleanRel(path); err != nil || c != path || len(path) > maxPath {
			return ""
		}
		return path
	}
	seen := map[string]bool{}
	for _, t := range p.Tabs {
		if len(out.Tabs) == MaxTabs {
			break
		}
		if name(t.Path) != "" && !seen[t.Path] {
			seen[t.Path] = true
			out.Tabs = append(out.Tabs, t)
		}
	}
	out.Active, out.Side = name(p.Active), name(p.Side)
	clear(seen)
	for _, f := range p.Files {
		if len(out.Files) == MaxFiles {
			break
		}
		if name(f.Path) == "" || seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		g := File{Path: f.Path, Line: within(f.Line, 1), Anchor: spot(f.Anchor), Head: spot(f.Head), Folds: [][2]int{}}
		if b, err := hex.DecodeString(f.Hash); err == nil && len(b) == sha256.Size {
			g.Hash = f.Hash
			for _, x := range f.Folds {
				if len(g.Folds) < MaxFolds && x[0] >= 0 && x[0] < x[1] && x[1] <= maxPos {
					g.Folds = append(g.Folds, x)
				}
			}
		}
		out.Files = append(out.Files, g)
	}
	return out
}

func within(n, low int) int { return min(max(n, low), maxPos) }

func spot(p [2]int) [2]int { return [2]int{within(p[0], 1), within(p[1], 0)} }

// Only gives p without the files that there says are not there.
func (p Places) Only(there func(path string) bool) Places {
	known := map[string]bool{}
	ok := func(path string) bool {
		v, asked := known[path]
		if !asked {
			v = path != "" && there(path)
			known[path] = v
		}
		return v
	}
	out := Places{Version: p.Version, Tabs: []Tab{}, Files: []File{}}
	for _, t := range p.Tabs {
		if ok(t.Path) {
			out.Tabs = append(out.Tabs, t)
		}
	}
	for _, f := range p.Files {
		if ok(f.Path) {
			out.Files = append(out.Files, f)
		}
	}
	if ok(p.Active) {
		out.Active = p.Active
	}
	if ok(p.Side) {
		out.Side = p.Side
	}
	return out
}

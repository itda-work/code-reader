// Package readmarks keeps which declarations the user has read, and the commit
// the reading began at, in the app's data folder.
//
// One file per work tree, named by the hash of its real path; the paths in it
// are relative to the work tree, so a folder opened inside it shares them. A
// mark says "read" wrongly if it is ever made up, so whatever cannot be read
// counts as no marks at all, and the reason is told. The base is then not known
// either, and only SetBase, the reader's own choice, gives a broken file up.
package readmarks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Folder holds the files, inside the data folder.
const Folder = "read"

// version is written to each file. A larger one is of a newer app.
const version = 1

// Mark is what was read of one declaration.
type Mark struct {
	Hashes []string `json:"hashes"`
	Base   string   `json:"base"` // the base it was made under, "" for no commit
}

// FileMarks are the marks of one file by declaration key; "" is the file itself.
type FileMarks map[string]Mark

// ErrNewer means a newer app wrote the file: it is neither used nor changed.
var ErrNewer = errors.New("더 새로운 판의 앱이 쓴 읽음 표시입니다. 읽지도 고치지도 않습니다")

// ErrBroken means the file does not hold what this app writes.
var ErrBroken = errors.New("읽음 표시 파일이 깨져 있어 어디까지 읽었는지 알 수 없습니다")

type data struct {
	Version int `json:"version"`
	// Base is nil until the first mark or choice; "" is "before any commit".
	Base  *string              `json:"base"`
	Files map[string]FileMarks `json:"files"`
}

// Marks is one state of the store.
type Marks struct {
	Base  *string
	Files map[string]FileMarks
	// Problem says, in the app's words, why neither the base nor the marks are
	// known; "" if fine, also when there is no file yet.
	Problem string
}

// Store is the marks of one work tree.
type Store struct {
	mu   sync.Mutex
	path string
}

// New is the store for the work tree at root, a real path.
func New(dataDir, root string) *Store {
	sum := sha256.Sum256([]byte(root))
	return &Store{path: filepath.Join(dataDir, Folder, hex.EncodeToString(sum[:])+".json")}
}

// load reads the file. A broken one stays where it is, so that the next start
// finds it broken too and not missing, which would mean "never used".
func (s *Store) load() (data, error) {
	none := data{Version: version, Files: map[string]FileMarks{}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return none, nil
	}
	if err != nil {
		return none, fmt.Errorf("읽음 표시를 읽지 못했습니다: %w", reason(err))
	}
	// the version first: the rest of a newer file may have another shape
	var v struct {
		Version int `json:"version"`
	}
	var d data // not a copy of none: it would share its map with a half-read file
	err = json.Unmarshal(b, &v)
	if err == nil && v.Version > version {
		return none, ErrNewer
	}
	if err == nil {
		err = json.Unmarshal(b, &d)
	}
	if err != nil || v.Version < 1 || d.Base == nil { // every save writes a base
		return none, ErrBroken
	}
	if d.Files == nil {
		d.Files = map[string]FileMarks{}
	}
	return d, nil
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

// Load reads the marks. Whatever goes wrong, what cannot be trusted is empty.
func (s *Store) Load() Marks {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.load()
	m := Marks{Base: d.Base, Files: d.Files}
	if err != nil {
		m.Problem = err.Error()
	}
	return m
}

// change loads the file again (another window may have written it), changes it
// and saves it. With anew a broken file is put aside first, so that what may be
// saved from it by hand is not lost.
func (s *Store) change(anew bool, edit func(*data)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.load()
	aside := ""
	if anew && errors.Is(err, ErrBroken) {
		aside, err = fmt.Sprintf("%s.broken-%d", s.path, time.Now().UnixNano()), nil
	}
	if err != nil {
		return err
	}
	edit(&d)
	d.Version = version
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if err := s.write(b, aside); err != nil {
		return fmt.Errorf("읽음 표시를 저장하지 못했습니다: %w", reason(err))
	}
	return nil
}

// write puts b in the place of the file, which first goes to aside unless that
// is "". It goes only once b is on disk: with no file at all the next start
// would take HEAD for the base.
func (s *Store) write(b []byte, aside string) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "marks.*.tmp") // 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil && aside != "" {
		err = os.Rename(s.path, aside)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), s.path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// SetBase stores the base. It is the reader's choice, so it also begins anew
// where a broken file was.
func (s *Store) SetBase(base string) error {
	return s.change(true, func(d *data) { d.Base = &base })
}

// Set replaces the hashes of these declarations of the file at path; an empty
// list takes the mark away. The first mark also stores the base.
func (s *Store) Set(path, base string, units map[string][]string) error {
	return s.change(false, func(d *data) {
		if d.Base == nil {
			d.Base = &base
		}
		f := d.Files[path]
		if f == nil {
			f = FileMarks{}
			d.Files[path] = f
		}
		for k, hs := range units {
			if len(hs) == 0 {
				delete(f, k)
				continue
			}
			f[k] = Mark{Hashes: slices.Clone(hs), Base: base}
		}
		if len(f) == 0 {
			delete(d.Files, path)
		}
	})
}

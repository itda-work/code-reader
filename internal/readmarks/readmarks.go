// Package readmarks keeps which declarations the user has read, and the commit
// the reading began at, in the app's data folder.
//
// One file per work tree, named by the hash of its real path; the paths in it
// are relative to the work tree, so a folder opened inside it shares them. A
// mark says "read" wrongly if it is ever made up, so whatever cannot be read
// counts as no marks at all, and the reason is told. The base is then not known
// either, and only SetBase, the reader's own choice, gives a broken file up.
//
// What was read between commits is kept apart from what was read in the work
// tree, and has no base. The texts that were read are in texts.go.
package readmarks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Folder holds the files, inside the data folder.
const Folder = "read"

// version is written to each file. A larger one is of a newer app.
// Version 2 added the marks of commits and the name of the text of a mark; what
// version 1 wrote is read as it is.
const version = 2

// maxCommitHashes is how much is remembered of one declaration between commits,
// where nothing says that a change will not be seen again.
const maxCommitHashes = 1000

// maxUndo is how many earlier marks of a declaration can be gone back to.
const maxUndo = 20

// maxUndoBytes is about how much memory all of them may take. The screen, which
// may be running a script of the repository, decides how much is marked.
const maxUndoBytes = 32 << 20

// Mark is what was read of one declaration.
type Mark struct {
	Hashes []string `json:"hashes"`
	Base   string   `json:"base"` // the base it was made under, "" for no commit
	// Text names the file's text when it was read (its SHA-256); "" when that
	// is not kept. The text may be gone all the same.
	Text string `json:"text,omitempty"`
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
	Base    *string              `json:"base"`
	Files   map[string]FileMarks `json:"files"`
	Commits map[string]FileMarks `json:"commits,omitempty"`
}

// Marks is one state of the store.
type Marks struct {
	Base    *string
	Files   map[string]FileMarks
	Commits map[string]FileMarks // of what commits changed; without base
	// Problem says, in the app's words, why neither the base nor the marks are
	// known; "" if fine, also when there is no file yet.
	Problem string
}

// Store is the marks of one work tree.
type Store struct {
	mu   sync.Mutex
	path string
	// undo has, by path and key, what the marks made in this run took the place
	// of, the last one at the end; a zero Mark is "none".
	undo      map[string][]Mark
	held      int // the weight of undo
	undoLimit int
}

// New is the store for the work tree at root, a real path.
func New(dataDir, root string) *Store {
	sum := sha256.Sum256([]byte(root))
	return &Store{path: filepath.Join(dataDir, Folder, hex.EncodeToString(sum[:])+".json"), undoLimit: maxUndoBytes}
}

// load reads the file. A broken one stays where it is, so that the next start
// finds it broken too and not missing, which would mean "never used".
func (s *Store) load() (data, error) {
	none := data{Version: version, Files: map[string]FileMarks{}, Commits: map[string]FileMarks{}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return none, nil
	}
	if err != nil {
		return none, fmt.Errorf("읽음 표시를 읽지 못했습니다: %w", reason(err))
	}
	// the version first: the rest of a newer file may have another shape
	var v struct {
		Version int             `json:"version"`
		Base    json.RawMessage `json:"base"`
	}
	var d data // not a copy of none: it would share its map with a half-read file
	err = json.Unmarshal(b, &v)
	if err == nil && v.Version > version {
		return none, ErrNewer
	}
	if err == nil {
		err = json.Unmarshal(b, &d)
	}
	if err != nil || v.Version < 1 {
		return none, ErrBroken
	}
	// Every save writes a base. It is null only when nothing but commits was
	// read, so a missing one, or marks without it, are not this app's.
	if d.Base == nil && (v.Version < 2 || v.Base == nil || len(d.Files) > 0) {
		return none, ErrBroken
	}
	if d.Files == nil {
		d.Files = none.Files
	}
	if d.Commits == nil {
		d.Commits = none.Commits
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
	m := Marks{Base: d.Base, Files: d.Files, Commits: d.Commits}
	if err != nil {
		m.Problem = err.Error()
	}
	return m
}

// change loads the file again (another window may have written it), changes it
// and saves it. With anew a broken file is put aside first, so that what may be
// saved from it by hand is not lost. edit may give a text to be kept, and what to
// do once all is saved.
func (s *Store) change(anew bool, edit func(*data) (keep *string, saved func())) error {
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
	keep, saved := edit(&d)
	d.Version = version
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if err := s.write(b, aside, keep); err != nil {
		return fmt.Errorf("읽음 표시를 저장하지 못했습니다: %w", reason(err))
	}
	if saved != nil {
		saved()
	}
	s.sweep(d, keep != nil)
	return nil
}

// write puts b in the place of the file, which first goes to aside unless that
// is "". It goes only once b is on disk: with no file at all the next start
// would take HEAD for the base.
//
// keep is written after b and before b takes its place: a text on disk that no
// mark names yet is harmless, and on a full disk the marks come first. A mark is
// saved whether or not its text could be.
func (s *Store) write(b []byte, aside string, keep *string) error {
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
	if err == nil && keep != nil {
		s.keep(*keep)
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
	return s.change(true, func(d *data) (*string, func()) { d.Base = &base; return nil, nil })
}

// Set replaces the hashes of these declarations of the file at path; an empty
// list takes the mark away. The first mark also stores the base. text is the
// file as it was read, nil when it must not be kept.
func (s *Store) Set(path, base string, units map[string][]string, text *string) error {
	return s.change(false, func(d *data) (*string, func()) {
		id := ""
		if text != nil {
			id = nameOf(*text)
		}
		var keep *string
		was := map[string]Mark{}
		d.edit(path, base, func(f FileMarks) {
			for k, hs := range units {
				was[past(path, k)] = f[k]
				put(f, k, Mark{Hashes: slices.Clone(hs), Base: base, Text: id})
				if len(hs) > 0 {
					keep = text
				}
			}
		})
		return keep, func() { s.push(was) }
	})
}

// Undo takes the last mark of each of these declarations back. units has the
// hashes the caller goes back to; when they are those the last mark took the
// place of, that earlier mark returns as it was, with its text. Else what was
// read is not known here, and they stand without a text rather than a wrong one.
func (s *Store) Undo(path, base string, units map[string][]string) error {
	return s.change(false, func(d *data) (*string, func()) {
		var back []string
		d.edit(path, base, func(f FileMarks) {
			for k, hs := range units {
				m := Mark{Hashes: slices.Clone(hs), Base: base}
				if list := s.undo[past(path, k)]; len(list) > 0 && same(hs, list[len(list)-1].Hashes) {
					m = list[len(list)-1]
					s.touch(m.Text)
					back = append(back, past(path, k))
				}
				put(f, k, m)
			}
		})
		return nil, func() {
			for _, name := range back {
				list := s.undo[name]
				s.held -= weight(name, list[len(list)-1])
				if s.undo[name] = list[:len(list)-1]; len(list) == 1 {
					delete(s.undo, name)
				}
			}
		}
	})
}

// edit changes the marks of the file at path, made if there are none.
func (d *data) edit(path, base string, change func(FileMarks)) {
	if d.Base == nil {
		d.Base = &base
	}
	f := d.Files[path]
	if f == nil {
		f = FileMarks{}
		d.Files[path] = f
	}
	change(f)
	if len(f) == 0 {
		delete(d.Files, path)
	}
}

// past names a declaration of a file in Store.undo.
func past(path, key string) string { return path + "\x00" + key }

// weight is about how many bytes one entry of Store.undo takes.
func weight(name string, m Mark) int {
	n := 200 + len(name)
	for _, h := range m.Hashes {
		n += 16 + len(h)
	}
	return n
}

// push remembers the marks that were just written over. Past the limit only
// these stay, and if they are too much by themselves nothing does.
func (s *Store) push(was map[string]Mark) {
	add := func() {
		for name, m := range was {
			list := append(s.undo[name], m)
			s.held += weight(name, m)
			if len(list) > maxUndo {
				s.held -= weight(name, list[0])
				list = slices.Clone(list[1:])
			}
			s.undo[name] = list
		}
	}
	if s.undo == nil {
		s.undo = map[string][]Mark{}
	}
	add()
	if s.held > s.undoLimit {
		s.undo, s.held = map[string][]Mark{}, 0
		add()
	}
	if s.held > s.undoLimit {
		s.undo, s.held = nil, 0
	}
}

// SetCommits is Set for what commits changed. It touches neither the base nor
// the marks of Set, and keeps no text: git has it. Of a list that is too long
// the end stays.
func (s *Store) SetCommits(path string, units map[string][]string) error {
	return s.change(false, func(d *data) (*string, func()) {
		f := d.Commits[path]
		if f == nil {
			f = FileMarks{}
			d.Commits[path] = f
		}
		for k, hs := range units {
			put(f, k, Mark{Hashes: slices.Clone(hs[max(0, len(hs)-maxCommitHashes):])})
		}
		if len(f) == 0 {
			delete(d.Commits, path)
		}
		return nil, nil
	})
}

func put(f FileMarks, key string, m Mark) {
	if len(m.Hashes) == 0 {
		delete(f, key)
		return
	}
	f[key] = m
}

// same reports whether a and b have the same hashes, in any order.
func same(a, b []string) bool {
	set := func(list []string) map[string]bool {
		out := make(map[string]bool, len(list))
		for _, h := range list {
			out[h] = true
		}
		return out
	}
	return maps.Equal(set(a), set(b))
}

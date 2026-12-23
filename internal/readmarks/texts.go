package readmarks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
)

// The texts of files as they were when they were marked read, so that what
// changed since can be shown. Each is a file named by its SHA-256 in a folder
// beside the marks of the work tree. A text can always be missing: whatever is
// not what its name says is as good as gone, and a mark does not need it.
//
// Only names this app makes, in folders it makes, are ever read or deleted, and
// links are not followed: every step below goes through a handle on the folder
// itself.

const (
	// MaxHere is how many bytes of texts one work tree may have, MaxAll all of
	// them. Past it the oldest go.
	MaxHere = 64 << 20
	MaxAll  = 256 << 20

	// grace is how long a text that no mark names is left alone. Another window
	// or process may have written it for a mark it has not saved yet, or need
	// it to take a mark back.
	grace = 10 * time.Minute
)

var (
	folderName = regexp.MustCompile(`^[0-9a-f]{64}\.texts$`)
	textName   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	halfName   = regexp.MustCompile(`^text\.[0-9]+\.tmp$`) // being written, or left by a crash
)

func nameOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// place is the folder read/ and the name in it of the folder with the texts.
func (s *Store) place() (dir, name string) {
	return filepath.Dir(s.path), strings.TrimSuffix(filepath.Base(s.path), ".json") + ".texts"
}

// openTexts opens the folder name in dir, which must be a real folder.
func openTexts(dir, name string) (*os.Root, error) {
	in, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	fi, err := in.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fs.ErrInvalid
	}
	t, err := in.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	if at, err := t.Stat("."); err != nil || !os.SameFile(at, fi) { // a link by now
		t.Close()
		return nil, fs.ErrInvalid
	}
	return t, nil
}

// keep writes text. It is written anew even if it is there: that heals a damaged
// one, and makes it young again (see grace).
func (s *Store) keep(text string) error {
	dir, name := s.place()
	if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	t, err := openTexts(dir, name)
	if err != nil {
		return err
	}
	defer t.Close()
	half := fmt.Sprintf("text.%d.tmp", rand.Uint64())
	f, err := t.OpenFile(half, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, text)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = t.Rename(half, nameOf(text))
	}
	if err != nil {
		t.Remove(half)
	}
	return err
}

// touch makes the text id young again: a mark is about to name it.
func (s *Store) touch(id string) {
	if !textName.MatchString(id) {
		return
	}
	if t, err := openTexts(s.place()); err == nil {
		defer t.Close()
		if fi, err := t.Lstat(id); err == nil && fi.Mode().IsRegular() {
			t.Chtimes(id, time.Time{}, time.Now())
		}
	}
}

// Text is the text the mark of path's declaration key was made on, if it is
// still there and is what was written.
func (s *Store) Text(path, key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.load()
	id := d.Files[path][key].Text
	if err != nil || !textName.MatchString(id) {
		return "", false
	}
	t, err := openTexts(s.place())
	if err != nil {
		return "", false
	}
	defer t.Close()
	was, err := t.Lstat(id)
	if err != nil || !was.Mode().IsRegular() {
		return "", false
	}
	f, err := t.OpenFile(id, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if is, err := f.Stat(); err != nil || !os.SameFile(was, is) {
		return "", false
	}
	b, err := io.ReadAll(io.LimitReader(f, repo.MaxTextSize+1))
	if err != nil || nameOf(string(b)) != id {
		return "", false
	}
	return string(b), true
}

// kept is one file of this app in a folder of texts.
type kept struct {
	folder, name string
	size         int64
	at           time.Time
}

// texts lists the files of this app in one folder of texts.
func texts(dir, folder string) []kept {
	t, err := openTexts(dir, folder)
	if err != nil {
		return nil
	}
	defer t.Close()
	f, err := t.Open(".")
	if err != nil {
		return nil
	}
	defer f.Close()
	infos, _ := f.Readdir(-1)
	var out []kept
	for _, fi := range infos {
		if n := fi.Name(); fi.Mode().IsRegular() && (textName.MatchString(n) || halfName.MatchString(n)) {
			out = append(out, kept{folder, n, fi.Size(), fi.ModTime()})
		}
	}
	return out
}

// allTexts lists those of every work tree.
func allTexts(dir string) []kept {
	names, _ := os.ReadDir(dir)
	var out []kept
	for _, n := range names {
		if folderName.MatchString(n.Name()) {
			out = append(out, texts(dir, n.Name())...)
		}
	}
	return out
}

func remove(dir string, list []kept) error {
	var first error
	for _, k := range list {
		t, err := openTexts(dir, k.folder)
		if err == nil {
			err = t.Remove(k.name)
			t.Close()
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
			first = fmt.Errorf("읽은 글 사본을 지우지 못했습니다: %w", reason(err))
		}
	}
	return first
}

// oldest gives those to delete, the oldest first, so that the rest is no more
// than max bytes.
func oldest(list []kept, max int64) []kept {
	over := total(list) - max
	slices.SortFunc(list, func(a, b kept) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.name, b.name)) })
	n := 0
	for ; n < len(list) && over > 0; n++ {
		over -= list[n].size
	}
	return list[:n]
}

func total(list []kept) (n int64) {
	for _, k := range list {
		n += k.size
	}
	return n
}

// sweep deletes the texts nothing needs, and the oldest past the limits. d is
// what was just saved. Failures are left for the next time.
func (s *Store) sweep(d data, wrote bool) {
	needed := map[string]bool{}
	for _, f := range d.Files {
		for _, m := range f {
			needed[m.Text] = true
		}
	}
	for _, before := range s.undo {
		for _, m := range before {
			needed[m.Text] = true
		}
	}
	dir, folder := s.place()
	var stay, spare []kept
	for _, k := range texts(dir, folder) {
		// a time far ahead is a clock that was wrong, not a young file
		if age := time.Since(k.at); needed[k.name] || age < grace && age > -grace {
			stay = append(stay, k)
		} else {
			spare = append(spare, k)
		}
	}
	remove(dir, append(spare, oldest(stay, MaxHere)...))
	if wrote { // else there is no more than before
		remove(dir, oldest(allTexts(dir), MaxAll))
	}
}

// Kept is how many bytes of texts this work tree has.
func (s *Store) Kept() int64 { return total(texts(s.place())) }

// Clear deletes the texts of this work tree. The marks stay.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, folder := s.place()
	return remove(dir, texts(dir, folder))
}

// KeptAll is how many bytes of texts all work trees have.
func KeptAll(dataDir string) int64 { return total(allTexts(filepath.Join(dataDir, Folder))) }

// ClearAll deletes the texts of every work tree. The marks stay.
func ClearAll(dataDir string) error {
	dir := filepath.Join(dataDir, Folder)
	return remove(dir, allTexts(dir))
}

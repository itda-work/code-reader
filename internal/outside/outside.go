package outside

import (
	"container/list"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/itda-work/code-reader/internal/repo"
)

// The door. A file is read only when all of these hold:
//   - it is in a folder the app found by itself (find.go); no answer, no text
//     of the opened folder and nothing the screen says adds a folder;
//   - its name, links followed, ends like a source file of that folder's kind
//     and stands where the package manager puts one (Folder.label);
//   - a language server's answer named it (Admit), and trust was not taken back
//     since (Forget).
//
// Reading goes through repo.Repo, so FIFOs, large files, binaries and broken
// UTF-8 are judged as they are in the opened folder.
//
// Not kept out: a hard link in one of the folders to a file elsewhere, and a
// link put there and taken away again within the moment of a Read. Who can do
// either can write the same text there; and uv and pnpm install by hard links.
// Names that look secret are not refused either (chat.Secret is for the
// conversation): credentials.rs is an ordinary source file, and .env, *.pem and
// the like do not end like one.

// ErrNotNamed is the one refusal. It does not tell why, and not whether there
// is such a file.
var ErrNotNamed = errors.New("언어 서버의 답에 없는 파일입니다")

// maxNamed is how many files the door remembers. One more closes the file that
// was not named, asked about or read for the longest time; it opens again when
// an answer names it again. The uses of a common name of a standard library are
// in some hundreds of files, and no library here has this many.
const maxNamed = 10_000

// Folder is one folder whose source files may be read. Its fields are closed on
// purpose: only find.go can make one that opens anything.
type Folder struct {
	kind string   // "rust-std", "crate", ... (label)
	lang string   // language of its files
	dir  string   // absolute, as the app found it
	ends []string // endings of the names that may be read
}

// opened is a Folder that passed Allow.
type opened struct {
	Folder
	real string // dir, links followed when it was allowed
}

// place is a file that was named. It does not change.
type place struct {
	in  string // the folder (opened.real)
	rel string // the file in it
	src Source
}

// Door holds the folders and the files that were named. Its methods may be
// called from several goroutines.
type Door struct {
	exclude string // the opened folder, "" when it could not be found
	max     int    // maxNamed

	mu      sync.Mutex
	turn    int       // moves with Forget and Close
	closed  bool      // for good
	folders []*opened // never changed in place
	named   map[string]*list.Element
	order   *list.List // of *place, the last used first
}

// New makes a door that opens nothing yet. exclude is the opened folder: what is
// in there has its own door. When it cannot be found this one stays shut.
func New(exclude string) *Door {
	d := &Door{max: maxNamed, named: map[string]*list.Element{}, order: list.New()}
	if real, err := filepath.EvalSymlinks(exclude); err == nil && filepath.IsAbs(real) {
		d.exclude = real
	}
	return d
}

// Allow adds folders. One that is in the opened folder, holds it, or is reached
// through it (a link in there could lead anywhere) is left out. Where a folder
// is, is settled now: put a link in its place later and it is another folder.
// It need not be there yet (ty makes its folder when it first answers).
func (d *Door) Allow(fs ...Folder) {
	if d.exclude == "" {
		return
	}
	var add []*opened
	for _, f := range fs {
		if !filepath.IsAbs(f.dir) {
			continue
		}
		if real := follow(f.dir, nil); real != "" && !passes(f.dir, d.exclude) && !passes(d.exclude, real) {
			add = append(add, &opened{f, real})
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	all := slices.Clone(d.folders)
	for _, f := range add {
		if !slices.ContainsFunc(all, func(o *opened) bool { return o.kind == f.kind && o.real == f.real }) {
			all = append(all, f)
		}
	}
	d.folders = all
}

// Admit judges a path that a language server's answer gave. ok is false when
// the file may not be read; the path is then only a place to name.
func (d *Door) Admit(abs string) (Source, bool) {
	d.mu.Lock()
	folders, turn := d.folders, d.turn
	d.mu.Unlock()
	p := judge(folders, abs) // the disk is asked without the lock
	if p == nil || !d.keep(p, turn) {
		return Source{}, false
	}
	return p.src, true
}

// keep remembers a file that was judged in the given turn.
func (d *Door) keep(p *place, turn int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.turn != turn { // forgotten or closed meanwhile
		return false
	}
	if e := d.named[p.src.Path]; e != nil {
		e.Value = p
		d.order.MoveToFront(e)
		return true
	}
	d.named[p.src.Path] = d.order.PushFront(p)
	if d.order.Len() > d.max {
		last := d.order.Remove(d.order.Back()).(*place)
		delete(d.named, last.src.Path)
	}
	return true
}

func judge(folders []*opened, abs string) *place {
	if len(folders) == 0 || !filepath.IsAbs(abs) || strings.ContainsRune(abs, 0) {
		return nil
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil
	}
	for _, f := range folders {
		rel, in := strings.CutPrefix(real, f.real+"/")
		if !in || !slices.ContainsFunc(f.ends, func(e string) bool { return strings.HasSuffix(rel, e) }) {
			continue
		}
		label, name, ok := f.label(rel)
		if !ok {
			continue
		}
		if fi, err := os.Lstat(real); err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		return &place{f.real, rel, Source{Path: real, Label: label, Rel: name, Lang: f.lang}}
	}
	return nil
}

// use finds a named file and counts as a use of it (maxNamed).
func (d *Door) use(path string) *place {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.named[path]
	if e == nil {
		return nil
	}
	d.order.MoveToFront(e)
	return e.Value.(*place)
}

// Named gives the file at path if an answer named it.
func (d *Door) Named(path string) (Source, bool) {
	if p := d.use(path); p != nil {
		return p.src, true
	}
	return Source{}, false
}

// Read reads a file that was named. One that is gone since is KindMissing; one
// that is somewhere else now, because it or a folder on the way became a link,
// is not the file that was named.
func (d *Door) Read(path string) (File, error) {
	p := d.use(path)
	if p == nil {
		return File{}, ErrNotNamed
	}
	src := p.src
	missing := File{repo.File{Path: src.Path, Kind: repo.KindMissing}, &src}
	r, err := repo.Open(p.in)
	if errors.Is(err, fs.ErrNotExist) {
		return missing, nil
	}
	if err != nil {
		return File{}, ErrNotNamed
	}
	defer r.Close()
	if r.Path() != p.in { // opened through a link, even if that is gone by now
		return File{}, ErrNotNamed
	}
	// The folder's root keeps links from leading out of it, but follows those
	// inside: lib.rs could lead to the .env beside it by now. So the way is
	// followed again, before, and after for a link put there in between.
	if there, same := p.still(); !same {
		return File{}, ErrNotNamed
	} else if !there {
		return missing, nil
	}
	f, err := r.Read(p.rel)
	if err != nil {
		return File{}, ErrNotNamed
	}
	if there, same := p.still(); !same || !there && f.Kind != repo.KindMissing {
		return File{}, ErrNotNamed
	}
	f.Path = src.Path
	return File{f, &src}, nil
}

// still tells whether the file is where it was when it was named.
func (p *place) still() (there, same bool) {
	real, err := filepath.EvalSymlinks(p.src.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, true
	}
	return err == nil, err == nil && real == p.src.Path
}

// Forget closes every file named so far: trust was taken back. The folders stay
// known, so an answer that names a file later opens it; who calls Read asks for
// trust each time as well.
func (d *Door) Forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.forget()
}

func (d *Door) forget() {
	d.turn++
	clear(d.named)
	d.order.Init()
}

// Close closes the door for good: no folder, no file, and Allow adds none.
func (d *Door) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.forget()
	d.closed, d.folders = true, nil
}

// maxLinks is how many links follow takes, as filepath.EvalSymlinks does.
const maxLinks = 255

// follow goes the way of the absolute path p, link by link, and gives where it
// ends. Unlike filepath.EvalSymlinks it takes a path whose end is not there yet
// (that part stays as written), and shows every step to each: a folder, a link
// before it is followed, or the file. "" when the way cannot be told.
func follow(p string, each func(fs.FileInfo)) string {
	cur, links := "/", 0
	todo := strings.Split(p, "/")
	for len(todo) > 0 {
		seg := todo[0]
		todo = todo[1:]
		switch seg {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, seg)
		fi, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(append([]string{next}, todo...)...)
		}
		if err != nil {
			return ""
		}
		if each != nil {
			each(fi)
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			cur = next
			continue
		}
		to, err := os.Readlink(next)
		if links++; err != nil || links > maxLinks {
			return ""
		}
		if filepath.IsAbs(to) {
			cur = "/"
		}
		todo = append(strings.Split(to, "/"), todo...)
	}
	return cur
}

// passes tells whether the way to p goes over the folder dir or ends there. The
// disk says which folder is which, so letter case does not matter. dir "/" is
// on every way.
func passes(p, dir string) bool {
	want, err := os.Stat(dir)
	if err != nil {
		return false // nothing there to pass
	}
	if root, err := os.Stat("/"); err != nil || os.SameFile(root, want) {
		return true
	}
	over := false
	follow(p, func(fi fs.FileInfo) { over = over || os.SameFile(fi, want) })
	return over
}

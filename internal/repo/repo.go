// Package repo opens a folder read-only and is the single path by which the
// contents of files on disk reach the screen. (Contents of earlier commits come
// from internal/changes, by way of Decode.)
//
// All access goes through an os.Root, which follows symbolic links only while
// they stay inside the opened folder (links to links included) and refuses
// names that escape it. On top of that, Read refuses absolute names and any
// ".." segment outright, so a caller cannot even ask.
package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/gitlist"
)

// MaxTextSize is the largest file whose contents are returned. Bigger files
// come back as KindTooLarge with only their size.
const MaxTextSize = 4 << 20

// binarySniff is how many leading bytes are checked for a NUL (git's heuristic).
const binarySniff = 8000

// maxWalk caps the number of files collected when walking a non-git folder.
const maxWalk = 200_000

// ErrRejected is returned for names that are not plain relative paths inside
// the root: empty, absolute, containing "..", NUL, or resolving outside.
var ErrRejected = errors.New("repo: path rejected")

// Kind says what Read found.
type Kind string

const (
	KindText     Kind = "text"
	KindBinary   Kind = "binary"
	KindTooLarge Kind = "tooLarge"
	KindMissing  Kind = "missing"
	KindNotFile  Kind = "notFile" // directory, FIFO, device, socket
)

// File is what Read returns. Content is set only for KindText.
type File struct {
	Path         string `json:"path"`
	Kind         Kind   `json:"kind"`
	Size         int64  `json:"size"`
	Content      string `json:"content"`
	InvalidUTF8  bool   `json:"invalidUtf8"`  // some bytes were replaced with U+FFFD
	InvalidBytes int    `json:"invalidBytes"` // how many
	LineEnding   string `json:"lineEnding"`   // "lf", "crlf", "mixed" or "" (no line break)
	Hash         string `json:"hash"`         // sha256 of the bytes on disk, hex
	ModTime      int64  `json:"modTime"`      // unix milliseconds
	// Image is set for a file without text whose first bytes are of a picture
	// ReadImage may give: "png", "jpeg", "gif" or "webp".
	Image string `json:"image,omitempty"`
}

// Stamp is a cheap fingerprint used to notice changes on disk.
type Stamp struct {
	Exists  bool
	Size    int64
	ModTime time.Time
	Inode   uint64
	Dir     bool // a folder (DirStamps, Stat)
	Mode    fs.FileMode
}

// Listing is the result of Files.
type Listing struct {
	Files     []string `json:"files"`
	Source    string   `json:"source"` // "git" or "walk"
	Truncated bool     `json:"truncated"`
	// git only: how many names git gave, how many confirm dropped, and the
	// time confirm took, for the size report.
	Candidates int     `json:"candidates,omitempty"`
	Dropped    int     `json:"dropped,omitempty"`
	ConfirmMs  float64 `json:"confirmMs,omitempty"`
}

// Repo is an opened folder. The folder itself is the root, even when it is a
// subdirectory of a larger git work tree.
type Repo struct {
	path string // absolute, symlinks resolved
	root *os.Root
}

// Open opens dir as a root.
func Open(dir string) (*Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("repo: %s is not a folder", filepath.Base(real))
	}
	r, err := os.OpenRoot(real)
	if err != nil {
		return nil, err
	}
	return &Repo{path: real, root: r}, nil
}

// Path is the absolute path of the root.
func (r *Repo) Path() string { return r.path }

// Name is the folder name of the root.
func (r *Repo) Name() string { return filepath.Base(r.path) }

// Close releases the root handle.
func (r *Repo) Close() error { return r.root.Close() }

// CleanRel validates a caller-supplied relative name and returns it cleaned.
func CleanRel(rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) || strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
		return "", ErrRejected
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", ErrRejected
		}
	}
	c := path.Clean(rel)
	if c == "." || c == "" {
		return "", ErrRejected
	}
	return c, nil
}

// openName opens the file at rel through the root. Names outside the root are an
// error (ErrRejected); f is nil when nothing is there. The caller closes f and
// looks at fi: it may be a folder, a FIFO or a device.
func (r *Repo) openName(rel string) (name string, f *os.File, fi fs.FileInfo, err error) {
	if name, err = CleanRel(rel); err != nil {
		return "", nil, nil, err
	}
	// O_NONBLOCK so that opening a FIFO does not hang; regular files ignore it.
	f, err = r.root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return name, nil, nil, nil
	}
	if err != nil {
		// os.Root reports names that resolve outside as an error; so do loops.
		return "", nil, nil, fmt.Errorf("%w: %v", ErrRejected, err)
	}
	if fi, err = f.Stat(); err != nil {
		f.Close()
		return "", nil, nil, err
	}
	return name, f, fi, nil
}

// Read returns the file at rel. Names outside the root are an error
// (ErrRejected); a file that does not exist is not an error but KindMissing.
func (r *Repo) Read(rel string) (File, error) {
	name, f, fi, err := r.openName(rel)
	if err != nil {
		return File{}, err
	}
	out := File{Path: name}
	if f == nil {
		out.Kind = KindMissing
		return out, nil
	}
	defer f.Close()
	out.Size = fi.Size()
	out.ModTime = fi.ModTime().UnixMilli()
	if !fi.Mode().IsRegular() {
		out.Kind = KindNotFile
		return out, nil
	}
	if fi.Size() > MaxTextSize {
		out.Kind = KindTooLarge
		head := make([]byte, imageHead)
		n, _ := io.ReadFull(f, head)
		out.Image = imageKind(head[:n])
		return out, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxTextSize+1))
	if err != nil {
		return File{}, err
	}
	if len(data) > MaxTextSize { // grew between Stat and read
		out.Kind, out.Size, out.Image = KindTooLarge, int64(len(data)), imageKind(data)
		return out, nil
	}
	got := Decode(name, data)
	got.ModTime = out.ModTime
	return got, nil
}

// Decode makes the File for the bytes of a file that is not too large. Earlier
// contents (internal/changes) go through it too, so both sides of a change are
// judged alike.
func Decode(name string, data []byte) File {
	sum := sha256.Sum256(data)
	out := File{Path: name, Size: int64(len(data)), Hash: hex.EncodeToString(sum[:])}
	if isBinary(data) {
		out.Kind, out.Image = KindBinary, imageKind(data)
		return out
	}
	out.Kind = KindText
	out.LineEnding = lineEnding(data)
	if utf8.Valid(data) {
		out.Content = string(data)
	} else {
		out.Content, out.InvalidBytes = toValidUTF8(data)
		out.InvalidUTF8 = true
	}
	return out
}

// Locate turns an absolute path that another program gave (a language
// server's answer) into a relative name inside the root, by the same rules as
// Read and the listing: the name must pass CleanRel, be confirmed as an entry
// inside the root, and resolve inside the root through os.Root (so a link that
// leads out is not inside). ok is false otherwise; the path is then only a
// place to name, never to open.
func (r *Repo) Locate(abs string) (string, bool) {
	if !filepath.IsAbs(abs) || strings.ContainsRune(abs, 0) {
		return "", false
	}
	rel, ok := underRoot(r.path, filepath.Clean(abs))
	if !ok {
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return "", false
		}
		if rel, ok = underRoot(r.path, real); !ok {
			return "", false
		}
	}
	if len(r.confirm([]string{rel})) != 1 {
		return "", false
	}
	if _, err := r.root.Stat(rel); err != nil {
		return "", false
	}
	return rel, true
}

func underRoot(root, p string) (string, bool) {
	if !strings.HasPrefix(p, root+string(filepath.Separator)) {
		return "", false
	}
	rel := filepath.ToSlash(p[len(root)+1:])
	if c, err := CleanRel(rel); err != nil || c != rel {
		return "", false
	}
	return rel, true
}

// DirStamps fingerprints every entry of the folder dir ("." for the root),
// without following links, through the root: the folder is opened once,
// read, and closed. Followers of many files use it instead of one Stat per
// file.
func (r *Repo) DirStamps(dir string) (map[string]Stamp, error) {
	sub := r.root
	if dir != "." {
		name, err := CleanRel(dir)
		if err != nil {
			return nil, err
		}
		if sub, err = r.root.OpenRoot(name); err != nil {
			return nil, err
		}
		defer sub.Close()
	}
	d, err := sub.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	infos, err := d.Readdir(-1)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Stamp, len(infos))
	for _, fi := range infos {
		out[fi.Name()] = stampOf(fi)
	}
	return out, nil
}

// Present tells whether anything is at rel: a file, a folder or a link
// (the last part is not followed). It is false only when nothing is there.
// A path the root refuses (through a link that leaves it) is an error, not
// "nothing there"; nothing outside the root is read or followed.
func (r *Repo) Present(rel string) (bool, error) {
	name, err := CleanRel(rel)
	if err != nil {
		return false, err
	}
	if _, err := r.root.Lstat(name); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Stat fingerprints rel for change detection. A missing file gives
// Exists=false. "." is the root folder itself.
func (r *Repo) Stat(rel string) (Stamp, error) {
	name := "."
	if rel != "." {
		var err error
		if name, err = CleanRel(rel); err != nil {
			return Stamp{}, err
		}
	}
	fi, err := r.root.Stat(name)
	if err != nil {
		// below a file there is nothing either
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return Stamp{}, nil
		}
		return Stamp{}, err
	}
	return stampOf(fi), nil
}

// Files lists the files under the root: from git when the root is inside a
// work tree (tracked plus untracked-but-not-ignored), otherwise, or when git
// lists nothing, by walking the folder and skipping folders whose name starts
// with a dot.
//
// Names from git are only candidates. Whatever git was made to answer (a .git
// that is a link to someone else's repository, a crafted index, settings that
// point elsewhere), the listing holds only names that confirm finds inside the
// root. A tracked file deleted on disk is therefore not listed either.
func (r *Repo) Files(ctx context.Context) (Listing, error) {
	files, err := gitlist.List(ctx, r.path)
	if err == nil && len(files) > 0 {
		t0 := time.Now()
		kept := r.confirm(files)
		l := Listing{
			Files: kept, Source: "git",
			Candidates: len(files), Dropped: len(files) - len(kept),
			ConfirmMs: float64(time.Since(t0).Microseconds()) / 1000,
		}
		if len(kept) > 0 {
			return l, nil
		}
		// every candidate was dropped: show what is really there
	}
	// git found nothing: an empty repository, or a folder git ignores (for
	// example a build folder opened on its own). Walking shows what is there.
	if err == nil {
		return r.walk(ctx)
	}
	if ctx.Err() != nil {
		return Listing{}, ctx.Err()
	}
	if !errors.Is(err, gitlist.ErrNotRepo) && !errors.Is(err, gitlist.ErrNoGit) {
		return Listing{}, err
	}
	return r.walk(ctx)
}

// confirm keeps the names that exist inside the root, judged as Read judges
// them: CleanRel must accept the name, and os.Root must find it without
// leaving the root on the way. The last segment is not followed, so a link
// counts when the link itself is there (Read decides about its target); every
// folder on the way, links included, must resolve inside the root. Order is
// kept.
//
// Each folder is opened once, through the root (os.Root.OpenRoot refuses a
// folder that resolves outside), read, and closed; names are looked up in
// that folder's entries. A name not found that way gets one Lstat through the
// root,
// which settles spellings that differ only in Unicode normalization (git may
// store NFC where the disk has NFD).
func (r *Repo) confirm(names []string) []string {
	folders := map[string]map[string]struct{}{} // nil entry: refused or unreadable
	entries := func(dir string) (map[string]struct{}, bool) {
		if m, ok := folders[dir]; ok {
			return m, m != nil
		}
		folders[dir] = nil
		sub := r.root
		if dir != "." {
			var err error
			if sub, err = r.root.OpenRoot(dir); err != nil {
				return nil, false
			}
			defer sub.Close() // read once; no descriptor is held per folder
		}
		list, err := readNames(sub)
		if err != nil {
			return nil, false
		}
		m := make(map[string]struct{}, len(list))
		for _, n := range list {
			m[n] = struct{}{}
		}
		folders[dir] = m
		return m, true
	}
	kept := make([]string, 0, len(names))
	for _, n := range names {
		c, err := CleanRel(n)
		if err != nil || c != n {
			continue
		}
		dir, base := path.Split(n)
		dir = strings.TrimSuffix(dir, "/")
		if dir == "" {
			dir = "."
		}
		m, ok := entries(dir)
		if !ok {
			continue
		}
		if _, found := m[base]; !found {
			if _, err := r.root.Lstat(n); err != nil {
				continue
			}
		}
		kept = append(kept, n)
	}
	return kept
}

func readNames(r *os.Root) ([]string, error) {
	d, err := r.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.Readdirnames(-1)
}

func (r *Repo) walk(ctx context.Context) (Listing, error) {
	l := Listing{Source: "walk", Files: []string{}}
	err := fs.WalkDir(r.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return err
			}
			return nil // unreadable entry: skip it
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Name() == ".git" && p != "." { // a .git file or link, not content
			return nil
		}
		if d.IsDir() {
			if p != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if len(l.Files) >= maxWalk {
			l.Truncated = true
			return fs.SkipAll
		}
		l.Files = append(l.Files, p)
		return nil
	})
	if err != nil {
		return Listing{}, err
	}
	return l, nil
}

func isBinary(data []byte) bool {
	n := min(len(data), binarySniff)
	for _, b := range data[:n] {
		if b == 0 {
			return true
		}
	}
	return false
}

func lineEnding(data []byte) string {
	var lf, crlf int
	for i, b := range data {
		if b == '\n' {
			if i > 0 && data[i-1] == '\r' {
				crlf++
			} else {
				lf++
			}
		}
	}
	switch {
	case lf == 0 && crlf == 0:
		return ""
	case crlf == 0:
		return "lf"
	case lf == 0:
		return "crlf"
	default:
		return "mixed"
	}
}

// ValidUTF8 turns bytes into text the way Read does, so that text from
// elsewhere (a line of an earlier version) compares equal to Read's.
func ValidUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	s, _ := toValidUTF8(data)
	return s
}

// toValidUTF8 replaces every invalid byte with U+FFFD (one per byte, so the
// count is honest) and returns how many were replaced.
func toValidUTF8(data []byte) (string, int) {
	var b strings.Builder
	b.Grow(len(data) + 16)
	bad := 0
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			b.WriteRune(utf8.RuneError)
			bad++
		} else {
			b.Write(data[:size])
		}
		data = data[size:]
	}
	return b.String(), bad
}

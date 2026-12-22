package repo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// What is at a name itself, as git means a name: every letter as it is on
// disk, every folder on the way a real one, a link not followed. Read and
// Lstat are more generous: on a case-insensitive disk they find pot.txt under
// Pot.txt, and a file under a folder that has become a link.

// ErrMoved means a file changed while it was being read.
var ErrMoved = errors.New("repo: the file changed while it was read")

// Node is something found on disk.
type Node struct {
	Path string // the name as it is on disk
	info fs.FileInfo
}

// Mode is git's mode for the node: "100644", "100755", "120000" for a link,
// "" for anything git does not keep (a folder, a device).
func (n Node) Mode() string {
	switch m := n.info.Mode(); {
	case m&fs.ModeSymlink != 0:
		return "120000"
	case !m.IsRegular():
		return ""
	case m&0o100 != 0:
		return "100755"
	}
	return "100644"
}

// IsDir reports whether the node is a folder.
func (n Node) IsDir() bool { return n.info.IsDir() }

// Stamp fingerprints the node, as Stat does.
func (n Node) Stamp() Stamp { return stampOf(n.info) }

func stampOf(fi fs.FileInfo) Stamp {
	return Stamp{Exists: true, Size: fi.Size(), ModTime: fi.ModTime(), Dir: fi.IsDir(), Mode: fi.Mode(), Inode: inode(fi)}
}

func inode(fi fs.FileInfo) uint64 {
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
		return sys.Ino
	}
	return 0
}

// Names looks names up in the folder. Each folder is read once and
// remembered, so use a new one for every look. Not for use by several
// goroutines.
type Names struct {
	r       *Repo
	folders map[string]*folder
}

type folder struct {
	entries map[string]fs.FileInfo
	inodes  map[uint64][]string // made when a name is not found as written
	err     error
}

// Names begins a look at the folder.
func (r *Repo) Names() *Names { return &Names{r: r, folders: map[string]*folder{}} }

// Find gives what is at rel. A name that differs only in how Unicode composes
// its letters is the same name; one in other letter case is not. An error means
// it could not be told (a folder that cannot be read).
func (d *Names) Find(rel string) (Node, bool, error) { return d.find(rel, false) }

// FindAnyCase is Find, but letter case does not matter where the disk says so.
func (d *Names) FindAnyCase(rel string) (Node, bool, error) { return d.find(rel, true) }

func (d *Names) find(rel string, anyCase bool) (Node, bool, error) {
	if c, err := CleanRel(rel); err != nil || c != rel {
		return Node{}, false, nil // nothing can have this name
	}
	return d.at(rel, anyCase)
}

func (d *Names) at(rel string, anyCase bool) (Node, bool, error) {
	dir, base := "", rel
	var parent Node
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		var ok bool
		var err error
		if parent, ok, err = d.at(rel[:i], anyCase); err != nil || !ok || !parent.IsDir() {
			return Node{}, false, err
		}
		dir, base = parent.Path+"/", rel[i+1:]
	}
	f := d.folder(parent)
	if f.err != nil {
		return Node{}, false, f.err
	}
	if fi, ok := f.entries[base]; ok {
		return Node{Path: dir + base, info: fi}, true, nil
	}
	// The disk may know it under another spelling; its inode tells which.
	fi, err := d.r.root.Lstat(dir + base)
	if err != nil {
		return Node{}, false, nil
	}
	if f.inodes == nil {
		f.inodes = map[uint64][]string{}
		for n, e := range f.entries {
			f.inodes[inode(e)] = append(f.inodes[inode(e)], n)
		}
	}
	for _, n := range f.inodes[inode(fi)] {
		if sameSpelling(base, n, anyCase) {
			return Node{Path: dir + n, info: f.entries[n]}, true, nil
		}
	}
	return Node{}, false, nil
}

// sameSpelling tells, for two names the disk takes for the same file, whether
// they differ only in how letters are composed (and, with anyCase, in case).
// ASCII is never composed; other letters with case come in the same number and
// case in both forms of a name.
func sameSpelling(a, b string, anyCase bool) bool {
	if anyCase {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	if isASCII(a) || isASCII(b) {
		return a == b
	}
	return caseOf(a) == caseOf(b)
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func caseOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsUpper(r):
			b.WriteByte('U')
		case unicode.IsLower(r):
			b.WriteByte('l')
		}
	}
	return b.String()
}

// folder reads the entries of n (the root for the zero Node).
func (d *Names) folder(n Node) *folder {
	if f := d.folders[n.Path]; f != nil {
		return f
	}
	f := &folder{entries: map[string]fs.FileInfo{}}
	d.folders[n.Path] = f
	name := n.Path
	if name == "" {
		name = "."
	}
	h, err := d.r.root.Open(name)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			f.err = err
		}
		return f
	}
	defer h.Close()
	// a link may have been put there since the folder above was read
	if fi, err := h.Stat(); err != nil || n.info != nil && !os.SameFile(fi, n.info) {
		f.err = ErrMoved
		return f
	}
	infos, err := h.Readdir(-1)
	if err != nil {
		f.err = err
		return f
	}
	for _, fi := range infos {
		f.entries[fi.Name()] = fi
	}
	return f
}

// open opens the regular file n, and nothing else that may be there by now.
func (r *Repo) open(n Node) (*os.File, fs.FileInfo, error) {
	f, err := r.root.OpenFile(n.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = ErrMoved
		}
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err == nil && (!fi.Mode().IsRegular() || !os.SameFile(fi, n.info)) {
		err = ErrMoved
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// until reads in, and stops once ctx ends: one file can be larger than any time
// limit (a sparse file costs nothing to make).
type until struct {
	ctx context.Context
	in  io.Reader
}

func (u until) Read(b []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.in.Read(b)
}

// LinkText is where the link n points, as written in it.
func (r *Repo) LinkText(n Node) (string, error) { return r.root.Readlink(n.Path) }

// Sum is a file's name in git's object store.
type Sum struct {
	ID    string
	LF    string // the same with CRLF made LF; "" when not asked or no CRLF
	Stamp Stamp  // the file that was read
}

// Sum hashes n as git would without converting anything; for a link, the
// link's text. want is the object it is compared with: its length tells SHA-1
// from SHA-256, and LF is worked out only when ID is not want.
func (r *Repo) Sum(ctx context.Context, n Node, want string) (Sum, error) {
	newHash := sha1.New
	if len(want) == 64 {
		newHash = sha256.New
	}
	if n.Mode() == "120000" {
		text, err := r.LinkText(n)
		if err != nil {
			return Sum{}, err
		}
		id, _, err := blobID(newHash(), strings.NewReader(text), int64(len(text)), false)
		return Sum{ID: id, Stamp: n.Stamp()}, err
	}
	f, fi, err := r.open(n)
	if err != nil {
		return Sum{}, err
	}
	defer f.Close()
	s := Sum{Stamp: stampOf(fi)}
	id, crlf, err := blobID(newHash(), until{ctx, f}, fi.Size(), false)
	if err != nil {
		return Sum{}, err
	}
	s.ID = id
	if id == want || crlf == 0 {
		return s, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Sum{}, err
	}
	s.LF, _, err = blobID(newHash(), until{ctx, f}, fi.Size()-crlf, true)
	return s, err
}

// blobID hashes what in holds as a blob of size bytes. crlf is how many CRLF it
// saw; with toLF they are hashed as LF.
func blobID(h hash.Hash, in io.Reader, size int64, toLF bool) (id string, crlf int64, err error) {
	fmt.Fprintf(h, "blob %d\x00", size)
	buf := make([]byte, 64<<10)
	var n int64
	put := func(b []byte) { h.Write(b); n += int64(len(b)) }
	cr := false // a CR ended the last piece
	for {
		k, err := in.Read(buf)
		b := buf[:k]
		if k > 0 {
			ends := cr && b[0] == '\n'
			if ends {
				crlf++
			}
			if cr && toLF && !ends {
				put([]byte{'\r'})
			}
			cr = b[k-1] == '\r'
			crlf += int64(bytes.Count(b, []byte("\r\n")))
			if toLF {
				if cr {
					b = b[:k-1]
				}
				b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
			}
			put(b)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", 0, err
		}
	}
	if cr && toLF {
		put([]byte{'\r'})
	}
	if n != size {
		return "", 0, ErrMoved
	}
	return hex.EncodeToString(h.Sum(nil)), crlf, nil
}

// Gone is the token of a name with nothing at it.
const Gone = "gone"

// Exact is what is at one name now.
type Exact struct {
	File *File  // nil: nothing is there. For a link only its kind (KindNotFile)
	Link string // where a link points
	// Token names this content: the hash of a text, "<mode>:<hash>" for
	// anything else, Gone. It moves whenever the content does, also for files
	// too large for File to have a hash.
	Token string
}

// Exact reads what is at rel itself (see Names). It does not follow links, so
// what it gives is what a commit of the file would hold.
func (r *Repo) Exact(ctx context.Context, rel string) (Exact, error) {
	if _, err := CleanRel(rel); err != nil {
		return Exact{}, err
	}
	e, err := r.exact(ctx, rel)
	if errors.Is(err, ErrMoved) { // a save that puts a new file in place
		e, err = r.exact(ctx, rel)
	}
	return e, err
}

func (r *Repo) exact(ctx context.Context, rel string) (Exact, error) {
	n, ok, err := r.Names().Find(rel)
	if err != nil {
		return Exact{}, err
	}
	if !ok || n.IsDir() {
		return Exact{Token: Gone}, nil
	}
	out := File{Path: rel, Size: n.info.Size(), ModTime: n.info.ModTime().UnixMilli()}
	switch n.Mode() {
	case "":
		out.Kind = KindNotFile
		return Exact{File: &out, Token: "special:"}, nil
	case "120000":
		text, err := r.LinkText(n)
		if err != nil {
			return Exact{}, err
		}
		sum := sha256.Sum256([]byte(text))
		out.Kind = KindNotFile
		return Exact{File: &out, Link: ValidUTF8([]byte(text)), Token: "120000:" + hex.EncodeToString(sum[:])}, nil
	}
	f, fi, err := r.open(n)
	if err != nil {
		return Exact{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(until{ctx, f}, MaxTextSize+1))
	if err != nil {
		return Exact{}, err
	}
	if len(data) <= MaxTextSize {
		if int64(len(data)) != fi.Size() {
			return Exact{}, ErrMoved
		}
		out = Decode(rel, data)
		out.ModTime = fi.ModTime().UnixMilli()
		if out.Kind == KindText {
			return Exact{File: &out, Token: out.Hash}, nil
		}
		return Exact{File: &out, Token: n.Mode() + ":" + out.Hash}, nil
	}
	h := sha256.New()
	h.Write(data)
	rest, err := io.Copy(h, until{ctx, f})
	if err != nil {
		return Exact{}, err
	}
	out.Kind, out.Size = KindTooLarge, int64(len(data))+rest
	return Exact{File: &out, Token: n.Mode() + ":" + hex.EncodeToString(h.Sum(nil))}, nil
}

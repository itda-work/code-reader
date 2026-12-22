// Package author answers who last changed a declaration in the file on screen.
//
// git tells who wrote each line of the committed file (internal/gitlist, which
// checks trust itself and never blames the work tree). This package compares
// those lines with the text repo.Read gives now, so lines that are not
// committed are known without git reading the work tree, and remembers what git
// said by commit and path.
package author

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
)

const (
	// Timeout bounds the git work of one question.
	Timeout = 20 * time.Second
	// Interval is how often the git folder's marks are looked at. The promise
	// is that a commit shows within 3 seconds.
	Interval = time.Second
	// memory limits: files remembered, and the bytes of their lines
	maxFiles = 8
	maxBytes = 32 << 20
)

// State says what an Answer is.
type State string

const (
	// Final: Items hold what is known; a declaration that is not there is not known.
	Final State = "final"
	// Untrusted: the folder is not trusted, no history was read.
	Untrusted State = "untrusted"
	// None: there is no history for this file (no repository, no commit, a new file).
	None State = "none"
	// Stale: the file on disk is not the text the question was about.
	Stale State = "stale"
	// Canceled: another file was shown, or trust was taken back.
	Canceled State = "canceled"
	// Failed: history could not be read; Reason says why.
	Failed State = "failed"
)

// Decl is a declaration: its name is at Line:Col and it ends on line End (lines
// 1-based). Its range is Line..End.
type Decl struct {
	Line int `json:"line"`
	Col  int `json:"col"`
	End  int `json:"end"`
}

// Item is the last author of the declaration at Line:Col. Texts are cleaned.
type Item struct {
	Line        int    `json:"line"`
	Col         int    `json:"col"`
	Uncommitted bool   `json:"uncommitted,omitempty"`
	Name        string `json:"name,omitempty"`
	Commit      string `json:"commit,omitempty"` // short hash
	Date        string `json:"date,omitempty"`   // author date, this machine's time zone
	Subject     string `json:"subject,omitempty"`
}

// Answer is the reply to one question.
type Answer struct {
	State  State  `json:"state"`
	Reason string `json:"reason,omitempty"`
	Hash   string `json:"hash"` // content the items are for
	Items  []Item `json:"items"`
}

// Options configure a Reader.
type Options struct {
	Repo     *repo.Repo
	Trust    *trust.Store
	OnChange func()        // HEAD (or how history reads) moved
	Interval time.Duration // 0: Interval
	Timeout  time.Duration // 0: Timeout
}

type key struct{ head, path string }

// told is what git said about one file of one commit, or that it could not.
type told struct {
	key   key
	b     gitlist.Blamed
	err   error
	bytes int
}

type job struct {
	path string
	stop context.CancelFunc
}

// Reader answers for one opened folder.
type Reader struct {
	o    Options
	gate chan struct{} // one git at a time

	mu     sync.Mutex
	gen    int // moves when everything is dropped
	mark   gitlist.Mark
	marked bool   // mark is set: the watch compares with it
	head   string // the commit at mark, "" when not asked yet
	noHead error  // or why there is none
	memory []told // newest last
	jobs   map[*job]struct{}
	stop   chan struct{} // the watch, nil when it does not run
	closed bool
}

// New makes a Reader. Nothing runs until the first question.
func New(o Options) *Reader {
	if o.Interval <= 0 {
		o.Interval = Interval
	}
	if o.Timeout <= 0 {
		o.Timeout = Timeout
	}
	return &Reader{o: o, gate: make(chan struct{}, 1), jobs: map[*job]struct{}{}}
}

// Viewing says which file is on screen: work for any other file is stopped.
func (r *Reader) Viewing(path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for j := range r.jobs {
		if j.path != path {
			j.stop()
		}
	}
}

// Drop stops running work and the watch, and forgets everything (trust was
// taken back, or the hint was switched off). A later question starts anew.
func (r *Reader) Drop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropLocked()
}

func (r *Reader) dropLocked() {
	r.gen++
	for j := range r.jobs {
		j.stop()
	}
	if r.stop != nil {
		close(r.stop)
		r.stop = nil
	}
	r.mark, r.marked, r.head, r.noHead, r.memory = gitlist.Mark{}, false, "", nil, nil
}

// Close is Drop for good.
func (r *Reader) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.dropLocked()
}

// Ask tells who last changed each of decls in path. hash is the content the
// screen shows (repo.File.Hash); the answer is Stale when the file is not that
// any more.
func (r *Reader) Ask(ctx context.Context, path, hash string, decls []Decl) Answer {
	ans := Answer{Hash: hash, Items: []Item{}}
	fail := func(err error) Answer {
		ans.State, ans.Reason = explain(err)
		return ans
	}
	folder := r.o.Repo.Path()
	if !r.o.Trust.Trusted(folder) {
		r.Drop()
		return fail(gitlist.ErrNotTrusted)
	}
	r.Viewing(path)
	ctx, cancel := context.WithTimeout(ctx, r.o.Timeout)
	defer cancel()
	j := &job{path: path, stop: cancel}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return fail(context.Canceled)
	}
	gen := r.gen
	r.jobs[j] = struct{}{}
	r.watchLocked()
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.jobs, j)
		r.mu.Unlock()
	}()

	f, err := r.o.Repo.Read(path)
	if err != nil || f.Kind != repo.KindText || f.Hash != hash {
		ans.State = Stale
		return ans
	}
	t, err := r.blame(ctx, gen, path)
	// trust may have been taken back while git ran
	if !r.o.Trust.Trusted(folder) {
		return fail(gitlist.ErrNotTrusted)
	}
	if err == nil {
		err = t.err
	}
	if err != nil {
		return fail(err)
	}
	ans.State = Final
	ans.Items = decide(t.b, Match(texts(t.b), split(f.Content)), decls, noClosingLine(path))
	return ans
}

// explain turns an error into a state and the app's own words; what git printed
// is never shown.
func explain(err error) (State, string) {
	switch {
	case errors.Is(err, gitlist.ErrNotTrusted):
		return Untrusted, "이 폴더를 신뢰하지 않아 git 이력을 읽지 않았습니다."
	case errors.Is(err, gitlist.ErrNotRepo), errors.Is(err, gitlist.ErrNoCommit), errors.Is(err, gitlist.ErrNoPath):
		return None, ""
	case errors.Is(err, context.Canceled):
		return Canceled, ""
	case errors.Is(err, context.DeadlineExceeded):
		return Failed, "git 이력을 읽는 데 너무 오래 걸려 그만두었습니다."
	case errors.Is(err, gitlist.ErrNoGit):
		return Failed, "git을 찾지 못했습니다."
	case errors.Is(err, gitlist.ErrTooBig):
		return Failed, "파일의 이력이 너무 커서 읽지 않았습니다."
	}
	return Failed, "git 이력을 읽지 못했습니다. 이 기기에 없는 git 객체가 있거나 저장소가 깨졌을 수 있습니다."
}

// blame gives what git says about path at HEAD, from memory when HEAD has not
// moved since. One git runs at a time.
func (r *Reader) blame(ctx context.Context, gen int, path string) (told, error) {
	select {
	case r.gate <- struct{}{}:
		defer func() { <-r.gate }()
	case <-ctx.Done():
		return told{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return told{}, err
	}
	folder := r.o.Repo.Path()
	head, err := r.resolve(ctx, gen)
	if err != nil {
		return told{}, err
	}
	k := key{head, path}
	r.mu.Lock()
	for i, t := range r.memory {
		if t.key == k {
			r.memory = append(append(r.memory[:i:i], r.memory[i+1:]...), t)
			r.mu.Unlock()
			return t, nil
		}
	}
	r.mu.Unlock()
	t := told{key: k}
	t.b, t.err = gitlist.Blame(ctx, r.o.Trust, folder, head, r.inGit(path))
	if errors.Is(t.err, context.Canceled) || errors.Is(t.err, gitlist.ErrNotTrusted) {
		return told{}, t.err // says nothing about the file
	}
	// Failures are remembered too: a file that took too long is not tried
	// again until HEAD moves or the hint is switched off and on.
	for i := range t.b.Lines {
		l := &t.b.Lines[i]
		l.Text = []byte(repo.ValidUTF8(l.Text)) // own copy, read like the screen's text
		t.bytes += len(l.Text) + 40
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen == r.gen {
		r.memory = append(r.memory, t)
		total := 0
		for i := len(r.memory) - 1; i >= 0; i-- {
			total += r.memory[i].bytes
			if len(r.memory)-i > maxFiles || (total > maxBytes && i < len(r.memory)-1) {
				r.memory = append([]told(nil), r.memory[i+1:]...)
				break
			}
		}
	}
	return t, nil
}

// inGit is the name git knows path by: where a link inside the folder leads,
// since Read shows the text there and git would answer about the link itself.
func (r *Reader) inGit(path string) string {
	root := r.o.Repo.Path()
	real, err := filepath.EvalSymlinks(filepath.Join(root, path))
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(root, real)
	if err != nil {
		return path
	}
	if rel = filepath.ToSlash(rel); strings.HasPrefix(rel, "../") {
		return path
	}
	return rel
}

// resolve gives the commit at HEAD, asking git only when the marks moved.
func (r *Reader) resolve(ctx context.Context, gen int) (string, error) {
	folder := r.o.Repo.Path()
	// The marks are taken before git is asked: a commit in between moves
	// them again, and the watch sees that.
	m, err := gitlist.Marks(r.o.Trust, folder)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	if r.marked && m == r.mark && (r.head != "" || r.noHead != nil) {
		defer r.mu.Unlock()
		return r.head, r.noHead
	}
	r.mu.Unlock()
	head, err := gitlist.Head(ctx, r.o.Trust, folder)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, gitlist.ErrNotTrusted) {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen == r.gen {
		if r.marked && m.Rules != r.mark.Rules {
			r.memory = nil // the same commit may read differently now
		}
		r.mark, r.marked, r.head, r.noHead = m, true, head, err
	}
	return head, err
}

// watchLocked starts looking at the git folder's marks, if it is not already.
func (r *Reader) watchLocked() {
	if r.stop != nil || r.o.OnChange == nil {
		return
	}
	stop := make(chan struct{})
	r.stop = stop
	go r.watch(stop)
}

func (r *Reader) watch(stop chan struct{}) {
	t := time.NewTicker(r.o.Interval)
	defer t.Stop()
	var last gitlist.Mark // the change already told
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		m, err := gitlist.Marks(r.o.Trust, r.o.Repo.Path())
		r.mu.Lock()
		if r.stop != stop {
			r.mu.Unlock()
			return
		}
		if err != nil { // not trusted any more
			r.dropLocked()
			r.mu.Unlock()
			r.o.OnChange()
			return
		}
		moved := r.marked && m != r.mark && m != last
		last = m
		r.mu.Unlock()
		if moved {
			r.o.OnChange()
		}
	}
}

func texts(b gitlist.Blamed) [][]byte {
	out := make([][]byte, len(b.Lines))
	for i, l := range b.Lines {
		out[i] = l.Text
	}
	return out
}

// split gives the lines of a text; a line break at the very end starts no line.
func split(s string) [][]byte {
	if s == "" {
		return nil
	}
	return bytes.Split([]byte(strings.TrimSuffix(s, "\n")), []byte{'\n'})
}

// cut reports whether the commit has lines inside the declaration that the
// screen does not: between its lines from..to-1 (0-based), all of them paired.
// Lines missing just before or after it are not its own (but see cutEnd).
// Where the text allows the missing lines to be the ones just before it as well
// (two declarations that begin alike, the first taken out), they are taken to
// be those.
func cut(lines []gitlist.Line, at []int, from, to int) bool {
	text := func(i int) []byte { return bytes.TrimSuffix(lines[i].Text, []byte{'\r'}) }
	for j := from + 1; j < to; j++ {
		if at[j] == at[j-1]+1 {
			continue
		}
		s, e := at[j-1]+1, at[j] // missing: s..e-1
		i := j - 1               // the line on screen above them
		for i >= from && at[i] == s-1 && bytes.Equal(text(s-1), text(e-1)) {
			s, e, i = s-1, e-1, i-1
		}
		if i >= from {
			return true
		}
	}
	return false
}

// noClosingLine tells the languages whose declarations simply stop: nothing
// like a closing brace marks the end.
func noClosingLine(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py", ".pyi":
		return true
	}
	return false
}

// cutEnd is cut for the end of a declaration without a closing line (from..to-1
// on screen, all paired): whether the commit goes on, after its last line, with
// a line of its own that the screen does not have. The first line there that is
// not empty decides: missing on screen, and indented deeper than the first line
// of the declaration. Indents that do not begin alike (tabs, spaces) say no.
func cutEnd(lines []gitlist.Line, at []int, from, to int) bool {
	k := to // the next line on screen that may be line j of the commit
	for j := at[to-1] + 1; j < len(lines); j++ {
		for k < len(at) && at[k] == Uncommitted {
			k++
		}
		if k < len(at) && at[k] == Unknown {
			return false
		}
		shown := k < len(at) && at[k] == j
		if shown {
			k++
		}
		if len(bytes.TrimSpace(lines[j].Text)) == 0 {
			continue
		}
		own, first := indent(lines[j].Text), indent(lines[at[from]].Text)
		return !shown && len(own) > len(first) && bytes.HasPrefix(own, first)
	}
	return false
}

func indent(line []byte) []byte { return line[:len(line)-len(bytes.TrimLeft(line, " \t"))] }

// decide names the last author of each declaration of a file; open tells that
// its language has no closing line. at[i] is where line i+1 of the text on
// screen is in the commit (Match). A declaration with a line the commit does
// not have, or without one it has there, is not committed. One with a line that
// was not compared, or whose last commit is the edge of a shallow clone, is
// left out.
func decide(b gitlist.Blamed, at []int, decls []Decl, open bool) []Item {
	items := []Item{}
	for _, d := range decls {
		if d.Line < 1 || d.End < d.Line || d.Line > len(at) {
			continue
		}
		last, unknown, fresh := -1, false, false
		for _, o := range at[d.Line-1 : min(d.End, len(at))] {
			if o == Unknown {
				unknown = true
				break
			}
			if o == Uncommitted {
				fresh = true
				continue
			}
			if c := b.Lines[o].Commit; last < 0 || b.Commits[c].Time > b.Commits[last].Time {
				last = c
			}
		}
		if unknown {
			continue
		}
		from, to := d.Line-1, min(d.End, len(at))
		fresh = fresh || cut(b.Lines, at, from, to) || open && cutEnd(b.Lines, at, from, to)
		it := Item{Line: d.Line, Col: d.Col, Uncommitted: fresh}
		if !fresh {
			c := b.Commits[last]
			it.Name = Clean(c.Author, maxName)
			if it.Name == "" || (c.Boundary && b.Shallow) {
				continue
			}
			it.Commit = c.Hash[:8]
			it.Date = time.Unix(c.Time, 0).Format("2006-01-02")
			it.Subject = Clean(c.Subject, maxSubject)
		}
		items = append(items, it)
	}
	return items
}

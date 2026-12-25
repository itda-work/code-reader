// Package changes tells what differs between a base commit and the folder, for
// the change inbox.
//
// git only says what a commit holds and which names it knows
// (internal/gitlist, which checks trust). Files are read and hashed here, as
// git would, because every git command that looks at the work tree can run the
// filters a repository names.
//
// It also tells what commits changed (commits.go), which needs no look at the
// folder.
//
// Text is the second door by which file contents reach the screen (the first is
// repo.Read), ReadText (texts.go) the third, and Reasons (reasons.go) the one for
// the messages of commits. They open only for a path of the last scan: the
// screen never names a git object, a commit to read or a kept text.
package changes

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
	"github.com/itda-work/code-reader/internal/watch"
)

const (
	// Timeout bounds one scan.
	Timeout = 60 * time.Second
	// Interval is how often the folder is looked at while the inbox is shown.
	Interval = 2 * time.Second
	// MaxFiles is how many changed files a set holds.
	MaxFiles = 5000

	textTimeout = 20 * time.Second
	workers     = 4 // more read no faster
	maxAuthor   = 40
	maxSubject  = 100
)

// Kind is how a file differs from the base.
type Kind string

const (
	Added       Kind = "added"
	Removed     Kind = "removed"
	Changed     Kind = "changed"
	Renamed     Kind = "renamed" // the same content under another name
	Mode        Kind = "mode"    // only whether it may be run
	Type        Kind = "type"    // a link became a file, or the other way round
	LineEndings Kind = "lineEndings"
	Same        Kind = "same" // equal to the base; listed for its marks
	Unknown     Kind = "unknown"
)

// State says what a Set or Sides is.
type State string

const (
	OK         State = "ok"
	Untrusted  State = "untrusted"
	None       State = "none"   // no git repository
	NoBase     State = "noBase" // which commit is the base is not known, or it cannot be read
	Failed     State = "failed"
	Old        State = "old"        // the set asked about is not the last one
	MissingOld State = "missingOld" // the earlier content is not on this machine
)

// Scope says what a Set compares. The marks of the two are kept apart.
type Scope string

const (
	Work    Scope = "work"    // the base and the folder
	Commits Scope = "commits" // two commits
)

// File is a file that differs from the base, or holds a mark made under it.
type File struct {
	Path    string `json:"path"`
	OldPath string `json:"oldPath"`
	Kind    Kind   `json:"kind"`
	Reason  string `json:"reason"`
	Fold    string `json:"fold"`

	old gitlist.Entry // what the base has; ID "" when it has nothing

	// between commits only
	new   gitlist.Entry
	token string
}

// Set is the answer of one scan.
type Set struct {
	ID           int      `json:"id"`
	State        State    `json:"state"`
	Reason       string   `json:"reason"`
	Scope        Scope    `json:"scope"`
	Base         string   `json:"base"`
	Head         string   `json:"head"`
	Ahead        int      `json:"ahead"`
	Files        []File   `json:"files"`
	Skipped      int      `json:"skipped"`
	Notes        []string `json:"notes"`
	MarksProblem string   `json:"marksProblem"`

	chosen []string // between commits: those the reader chose, newest first
	merge  bool     // the only one chosen is a merge
}

// CommitRow is a commit the user can choose as the base. Texts are cleaned.
type CommitRow struct {
	Hash    string   `json:"hash"`
	Parents []string `json:"parents"`
	At      int64    `json:"at"`
	Author  string   `json:"author"`
	Subject string   `json:"subject"`
}

// Sides is one file at the base and now.
type Sides struct {
	State   State      `json:"state"`
	Reason  string     `json:"reason"`
	Old     *repo.File `json:"old"`
	New     *repo.File `json:"new"`
	OldLink string     `json:"oldLink"`
	NewLink string     `json:"newLink"`
	Token   string     `json:"token"`
}

// UnknownSize is the Size of an earlier content that was too large to read:
// git is stopped at the limit, so how large it is is not known.
const UnknownSize = -1

var (
	// ErrNotOffered refuses a commit this package did not give out.
	ErrNotOffered = errors.New("이 앱이 내놓은 적이 없는 커밋입니다")
	// ErrNotInSet refuses a path the last scan did not list.
	ErrNotInSet = errors.New("변경 목록에 없는 파일입니다")
	// ErrBadMark refuses hashes that cannot be a mark.
	ErrBadMark = errors.New("읽음 표시로 쓸 수 없는 값입니다")
)

// Options configure an Inbox.
type Options struct {
	Repo     *repo.Repo
	Trust    *trust.Store
	DataDir  string
	Secret   func(path string) bool // whose text is never kept; nil: no text is kept
	OnMoved  func()                 // the work tree or HEAD moved, while watching
	Timeout  time.Duration          // 0: Timeout
	Interval time.Duration          // 0: Interval
}

// Inbox answers for one opened folder.
type Inbox struct {
	o     Options
	gate  chan struct{} // one scan at a time
	reads chan struct{} // a few git processes reading contents at a time
	slow  chan struct{} // of these, the one Asked may have

	mu     sync.Mutex
	life   context.Context // ends when everything is dropped
	end    context.CancelFunc
	closed bool
	lastID int
	set    *Set // the last scan, when it is OK
	files  map[string]File
	listed map[string]File // the files of the last scan of the folder, for the watch
	pinned *string         // the base while none is stored: HEAD when first looked at
	held   *string         // the reader's choice while the marks file cannot be used
	given  map[string]bool // commits the screen may name as a base
	rows   map[string]row  // those Recent gave, which may be read by themselves
	store  *readmarks.Store
	root   string // the work tree store is for
	tree   tree   // the base's files, which never change
	memory map[string]remembered
	facts  *facts             // what Reasons read for the set
	hush   context.CancelFunc // ends the last question of Reasons

	asking chan struct{} // one question of Reasons at a time

	watching sync.Mutex // starting and stopping the watch
	wanted   bool       // the screen shows the inbox
	stop     func()     // ends the watch, nil when it does not run
}

// New makes an Inbox. Nothing runs until something is asked.
func New(o Options) *Inbox {
	if o.Timeout <= 0 {
		o.Timeout = Timeout
	}
	if o.Interval <= 0 {
		o.Interval = Interval
	}
	b := &Inbox{o: o, gate: make(chan struct{}, 1), reads: make(chan struct{}, workers+1), slow: make(chan struct{}, 1), asking: make(chan struct{}, 1), given: map[string]bool{}, rows: map[string]row{}}
	b.life, b.end = context.WithCancel(context.Background())
	return b
}

func (b *Inbox) folder() string { return b.o.Repo.Path() }
func (b *Inbox) trusted() bool  { return b.o.Trust.Trusted(b.folder()) }

// work is ctx that also ends with a time limit, and when everything is dropped.
func (b *Inbox) work(ctx context.Context, limit time.Duration) (context.Context, func()) {
	b.mu.Lock()
	life := b.life
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, limit)
	off := context.AfterFunc(life, cancel)
	return ctx, func() { off(); cancel() }
}

// Drop ends what is running and forgets every answer: trust was taken back.
func (b *Inbox) Drop() {
	b.mu.Lock()
	b.end()
	if !b.closed {
		b.life, b.end = context.WithCancel(context.Background())
	}
	b.set, b.files, b.listed, b.memory, b.tree, b.facts = nil, nil, nil, nil, tree{}, nil
	b.given, b.rows = map[string]bool{}, map[string]row{}
	b.mu.Unlock()
	b.watching.Lock()
	b.unwatch()
	b.watching.Unlock()
}

// Close ends everything, for good.
func (b *Inbox) Close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.Drop()
}

// marks is the store of the work tree the folder is in, and where in it the
// folder is. The store is nil when there is no work tree.
func (b *Inbox) marks() (*readmarks.Store, string, error) {
	root, prefix, err := gitlist.WorkTree(b.o.Trust, b.folder())
	if err != nil {
		return nil, "", err
	}
	return b.storeOf(root), prefix, nil
}

func (b *Inbox) storeOf(root string) *readmarks.Store {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.store == nil || b.root != root {
		b.store, b.root = readmarks.New(b.o.DataDir, root), root
	}
	return b.store
}

// head is the commit checked out, "" when there is none yet.
func (b *Inbox) head(ctx context.Context) (string, error) {
	h, err := gitlist.Head(ctx, b.o.Trust, b.folder())
	if errors.Is(err, gitlist.ErrNoCommit) {
		return "", nil
	}
	return h, err
}

// choose turns what the screen asked for into a base. "" is the stored one,
// else HEAD as it was when first looked at: a commit made since then must not
// empty the list. When there was a stored one that cannot be read, only the
// reader can say where to begin: HEAD would hide what was committed unread.
func (b *Inbox) choose(asked string, m readmarks.Marks, head string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	usual := &b.pinned
	switch {
	case m.Problem != "":
		usual = &b.held
		if head == "" && b.held == nil {
			b.held = &head // no commit to choose, and everything is new
		}
	case m.Base != nil:
		b.pinned = m.Base // stays when the file goes away
	case b.pinned == nil:
		b.pinned = &head
	}
	switch {
	case asked == "" && *usual == nil:
		return "", noBase{m.Problem + "."}
	case asked == "":
		return **usual, nil
	case *usual != nil && asked == **usual, b.given[asked]:
		return asked, nil
	}
	return "", ErrNotOffered
}

// Changes scans the folder against base ("" for the stored one, or HEAD). What
// goes wrong is said by State; an error is a base that is not allowed.
func (b *Inbox) Changes(ctx context.Context, base string) (Set, error) {
	set, err := b.run(ctx, Work, func(ctx context.Context) (Set, map[string]File, error) { return b.scan(ctx, base) })
	if err == nil && set.State == OK {
		b.rewatch()
	}
	return set, err
}

// run does one scan, when no other runs, and makes its answer the current set.
func (b *Inbox) run(ctx context.Context, scope Scope, scan func(context.Context) (Set, map[string]File, error)) (Set, error) {
	ctx, done := b.work(ctx, b.o.Timeout)
	defer done()
	select {
	case b.gate <- struct{}{}:
		defer func() { <-b.gate }()
	case <-ctx.Done():
		return b.answer(ctx, Set{Scope: scope}, nil, ctx.Err()), nil
	}
	set, files, err := scan(ctx)
	if errors.Is(err, ErrNotOffered) {
		return Set{}, err
	}
	set.Scope = scope
	return b.answer(ctx, set, files, err), nil
}

// answer numbers a set and makes it the current one. A set that failed takes
// the place of the one before it too, but nothing can be asked about it.
func (b *Inbox) answer(ctx context.Context, set Set, files map[string]File, err error) Set {
	trusted := b.trusted()
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		err = ctx.Err() // dropped just now: nothing of it may stay
	}
	set.State = OK
	var lost noBase
	switch {
	case !trusted, errors.Is(err, gitlist.ErrNotTrusted):
		set = Set{State: Untrusted, Scope: set.Scope}
	case errors.Is(err, gitlist.ErrNotRepo):
		set = Set{State: None, Scope: set.Scope}
	case errors.As(err, &lost):
		set.State, set.Reason = NoBase, lost.why
	case err != nil:
		set.State, set.Reason = Failed, b.why(err)
	}
	if set.State != OK {
		set.Files, set.Skipped, set.Notes, files = nil, 0, nil, nil
	}
	if set.Files == nil {
		set.Files = []File{}
	}
	if set.Notes == nil {
		set.Notes = []string{}
	}
	b.lastID++
	set.ID = b.lastID
	b.set, b.files, b.facts = nil, nil, nil
	if set.Scope == Work {
		b.listed = files
	}
	if set.State == OK {
		kept := set
		b.set, b.files = &kept, files
		if set.Head != "" {
			b.given[set.Head] = true // "start again from here"
		}
	}
	return set
}

// why puts an error in the app's words.
func (b *Inbox) why(err error) string {
	var no refusal
	switch {
	case errors.As(err, &no):
		return string(no)
	case errors.Is(err, context.DeadlineExceeded):
		return "정한 시간 안에 다 읽지 못했습니다"
	case errors.Is(err, context.Canceled):
		return "읽기를 그만두었습니다"
	case errors.Is(err, gitlist.ErrNoGit):
		return "git을 찾지 못했습니다"
	case errors.Is(err, gitlist.ErrTooBig):
		return "저장소가 너무 커서 목록을 다 읽지 못했습니다"
	case errors.Is(err, gitlist.ErrUnreadable):
		return "저장소를 읽을 수 없습니다. 객체가 이 기기에 없거나 저장소가 깨졌습니다"
	case errors.Is(err, repo.ErrMoved):
		return "읽는 동안 파일이 바뀌었습니다"
	}
	return "파일을 읽을 수 없습니다"
}

// Recent lists the last commits, many of them with more. They may then be asked
// for as a base, or to be read by themselves.
func (b *Inbox) Recent(ctx context.Context, more bool) ([]CommitRow, error) {
	ctx, done := b.work(ctx, textTimeout)
	defer done()
	rows := []CommitRow{}
	head, err := b.head(ctx)
	if err != nil || head == "" {
		return rows, err
	}
	shallow, err := gitlist.Shallow(ctx, b.o.Trust, b.folder())
	if err != nil {
		return rows, err
	}
	log, err := gitlist.Commits(ctx, b.o.Trust, b.folder(), head, more)
	if err != nil {
		return rows, err
	}
	// Titles can be megabytes long: they are cleaned before the lock is taken.
	known := make([]row, 0, len(log))
	for _, c := range log {
		known = append(known, row{parents: c.Parents, cut: shallow && len(c.Parents) == 0, subject: titleOf(c.Subject)})
		parents := c.Parents
		if parents == nil {
			parents = []string{}
		}
		rows = append(rows, CommitRow{Hash: c.Hash, Parents: parents, At: c.Time,
			Author: author.Clean(c.Author, maxAuthor), Subject: author.Clean(c.Subject, maxSubject)})
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ctx.Err() != nil { // dropped meanwhile
		return []CommitRow{}, ctx.Err()
	}
	for i, r := range known {
		b.given[rows[i].Hash] = true
		b.rows[rows[i].Hash] = r
	}
	return rows, nil
}

// current is the set with this id; ok is false when that is not the last one.
func (b *Inbox) current(id int) (set Set, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set == nil || b.set.ID != id {
		return Set{}, false
	}
	return *b.set, true
}

// file finds path in the set with this id. ok is false when that set is not the
// current one.
func (b *Inbox) file(id int, path string) (f File, set Set, ok bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set == nil || b.set.ID != id {
		return File{}, Set{}, false, nil
	}
	f, in := b.files[path]
	if !in {
		return File{}, Set{}, true, ErrNotInSet
	}
	return f, *b.set, true, nil
}

// Text gives both sides of a file of the set with this id. Trust is looked at
// before git starts (gitlist) and again before anything is given.
func (b *Inbox) Text(ctx context.Context, id int, path string) (Sides, error) {
	if !b.trusted() {
		return Sides{State: Untrusted}, nil
	}
	f, set, ok, err := b.file(id, path)
	if !ok || err != nil {
		return Sides{State: Old}, err
	}
	ctx, done := b.work(ctx, textTimeout)
	defer done()
	s, err := b.sides(ctx, f, set.Scope)
	if !b.trusted() {
		return Sides{State: Untrusted}, nil
	}
	if _, _, ok, _ := b.file(id, path); !ok {
		return Sides{State: Old}, nil
	}
	if err != nil {
		return Sides{State: Failed, Reason: b.why(err)}, nil
	}
	return s, nil
}

func (b *Inbox) sides(ctx context.Context, f File, scope Scope) (Sides, error) {
	s := Sides{State: OK}
	var err error
	if scope == Commits {
		s.Token = f.token
		if s.New, s.NewLink, err = b.committed(ctx, f.Path, f.new); err != nil {
			return s, err
		}
	} else {
		now, err := b.o.Repo.Exact(ctx, f.Path)
		if err != nil {
			return s, err
		}
		s.New, s.NewLink, s.Token = now.File, now.Link, now.Token
	}
	oldPath := f.Path
	if f.OldPath != "" {
		oldPath = f.OldPath
	}
	s.Old, s.OldLink, err = b.committed(ctx, oldPath, f.old)
	if errors.Is(err, gitlist.ErrUnreadable) {
		s.State, s.Reason, err = MissingOld, "옛 내용이 이 기기에 없습니다", nil
	}
	return s, err
}

// slowly marks a context whose work takes one place to run git in and no more:
// nobody on the screen waits for it alone (Asked).
type slowly struct{}

// slot waits for one of the few places to run git in.
func (b *Inbox) slot(ctx context.Context) (free func(), err error) {
	if ctx.Value(slowly{}) != nil {
		select {
		case b.slow <- struct{}{}:
			defer func() {
				if err != nil {
					<-b.slow
				} else {
					first := free
					free = func() { first(); <-b.slow }
				}
			}()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	select {
	case b.reads <- struct{}{}:
		return func() { <-b.reads }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// committed is what a commit has as e at path; nil for nothing.
func (b *Inbox) committed(ctx context.Context, path string, e gitlist.Entry) (f *repo.File, link string, err error) {
	if e.ID == "" {
		return nil, "", nil
	}
	free, err := b.slot(ctx)
	if err != nil {
		return nil, "", err
	}
	defer free()
	data, err := gitlist.Blob(ctx, b.o.Trust, b.folder(), e.ID, repo.MaxTextSize)
	switch {
	case errors.Is(err, gitlist.ErrTooBig):
		return &repo.File{Path: path, Kind: repo.KindTooLarge, Size: UnknownSize}, "", nil
	case err != nil:
		return nil, "", err
	case e.Mode == "120000":
		return &repo.File{Path: path, Kind: repo.KindNotFile, Size: int64(len(data))}, repo.ValidUTF8(data), nil
	}
	text := repo.Decode(path, data)
	return &text, "", nil
}

// ReadMarks gives the marks of these files for what the set with this id
// compares, an empty one for a file without. For a set that is not the last one
// all are empty: nothing may look read by mistake.
func (b *Inbox) ReadMarks(id int, paths []string) map[string]readmarks.FileMarks {
	out := make(map[string]readmarks.FileMarks, len(paths))
	for _, p := range paths {
		out[p] = readmarks.FileMarks{}
	}
	set, ok := b.current(id)
	if !ok {
		return out
	}
	store, prefix, err := b.marks()
	if err != nil {
		return out
	}
	m := store.Load()
	all := m.Files
	if set.Scope == Commits {
		all = m.Commits
	}
	for _, p := range paths {
		for k, mark := range all[prefix+p] {
			mark.Text = "" // the screen asks for a text by path and key only
			out[p][k] = mark
		}
	}
	return out
}

// Limits of one SetRead. The screen may be running a script of the repository;
// it can make false marks, but not fill the disk with one call.
const (
	maxUnits  = 20_000
	maxKey    = 4 << 10
	maxHashes = 1000
	maxHash   = 128
)

func markable(units map[string][]string, maxHashes int) bool {
	if len(units) > maxUnits {
		return false
	}
	for k, hs := range units {
		if len(k) > maxKey || len(hs) > maxHashes {
			return false
		}
		for _, h := range hs {
			if h == "" || len(h) > maxHash || strings.ContainsFunc(h, func(r rune) bool { return r <= ' ' || r > '~' }) {
				return false
			}
		}
	}
	return true
}

// SetRead saves which declarations of path are read, if the file is still what
// token names: it is read again here, whatever the screen says. The answer is
// "saved", or "stale" when the file or the set has moved on. The text that was
// just read here is kept with the mark, unless it is one that never is. undo:
// the last marks of these declarations are taken back (readmarks.Store.Undo).
// Between commits that is the same as marking, as no text is kept.
func (b *Inbox) SetRead(id int, path, token string, units map[string][]string, undo bool) (string, error) {
	const stale = "stale"
	f, set, ok, err := b.file(id, path)
	if err != nil {
		return "", err
	}
	if !ok {
		return stale, nil
	}
	limit := maxHashes
	if set.Scope == Commits {
		limit = 2 * maxHashes // what was marked and what is new; the store drops the oldest
	}
	if !markable(units, limit) {
		return "", ErrBadMark
	}
	store, prefix, err := b.marks()
	if err != nil {
		return "", err
	}
	if set.Scope == Commits {
		if f.token != token {
			return stale, nil
		}
		if err := store.SetCommits(prefix+path, units); err != nil {
			return "", err
		}
		return "saved", nil
	}
	ctx, done := b.work(context.Background(), textTimeout)
	defer done()
	now, err := b.o.Repo.Exact(ctx, path)
	if errors.Is(err, repo.ErrMoved) || err == nil && now.Token != token {
		return stale, nil
	}
	if _, ok := b.current(id); !ok || !b.trusted() { // dropped or scanned meanwhile
		return stale, nil
	}
	if err != nil {
		return "", errors.New(b.why(err))
	}
	if undo {
		err = store.Undo(prefix+path, set.Base, units)
	} else {
		err = store.Set(prefix+path, set.Base, units, b.toKeep(prefix+path, now.File))
	}
	if err != nil {
		return "", err
	}
	return "saved", nil
}

// SetBase stores the base, by the rule of Changes. Where the marks file cannot
// be replaced (a newer app wrote it, it cannot be read) the choice holds for
// this run, and the next start asks again.
func (b *Inbox) SetBase(ctx context.Context, base string) error {
	ctx, done := b.work(ctx, textTimeout)
	defer done()
	store, _, err := b.marks()
	if err != nil {
		return err
	}
	head, err := b.head(ctx)
	if err != nil {
		return err
	}
	marks := store.Load()
	if base, err = b.choose(base, marks, head); err != nil {
		return err
	}
	err = store.SetBase(base)
	if err != nil && marks.Problem != "" {
		b.mu.Lock()
		b.held = &base
		b.mu.Unlock()
		return nil
	}
	return err
}

// Watch begins or ends watching. While it is on, OnMoved is called when a
// listed file, the listing or HEAD moved. In a folder that is not trusted the
// watch begins with the first scan after it is.
func (b *Inbox) Watch(on bool) {
	b.watching.Lock()
	b.wanted = on
	if !on {
		b.unwatch()
	}
	b.watching.Unlock()
	if on {
		b.rewatch()
	}
}

// followed names the files the watch looks at: all that a scan reads, so also
// files of the base that git no longer lists (untracked and ignored since).
func (b *Inbox) followed(ctx context.Context) ([]string, error) {
	list, _, err := gitlist.ListTrusted(ctx, b.o.Trust, b.folder())
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	base, files := b.tree.files, b.listed // neither is changed once made
	b.mu.Unlock()
	list = slices.AppendSeq(list, maps.Keys(base))
	list = slices.AppendSeq(list, maps.Keys(files))
	names := b.o.Repo.Names()
	for i, p := range list {
		if strings.ContainsFunc(p, func(r rune) bool { return r > '~' }) {
			// git may compose letters that the disk keeps apart
			if n, ok, _ := names.FindAnyCase(p); ok {
				list[i] = n.Path
			}
		}
	}
	return list, nil
}

func (b *Inbox) unwatch() {
	if b.stop != nil {
		b.stop()
		b.stop = nil
	}
}

// rewatch starts the watch if it is wanted and does not run.
func (b *Inbox) rewatch() {
	b.watching.Lock()
	defer b.watching.Unlock()
	b.mu.Lock()
	closed, scanned := b.closed, b.lastID > 0 || len(b.gate) > 0
	b.mu.Unlock()
	if !b.wanted || b.stop != nil || closed {
		return
	}
	mark, err := gitlist.Marks(b.o.Trust, b.folder())
	if err != nil {
		return
	}
	moved := func() {
		if b.o.OnMoved != nil {
			b.o.OnMoved()
		}
	}
	t := watch.NewTree(b.o.Repo, b.o.Interval, func(string) bool { return true }, func([]watch.Change) { moved() })
	t.Files, t.Relist = b.followed, b.o.Interval
	ctx, done := b.work(context.Background(), b.o.Timeout)
	t.List(ctx)
	done()
	t.Start()
	quit, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		if scanned {
			// A scan began before the listing was taken; what changed in
			// between is known to neither.
			moved()
		}
		tick := time.NewTicker(b.o.Interval)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			m, err := gitlist.Marks(b.o.Trust, b.folder())
			if err == nil && m != mark {
				mark = m
				moved()
			}
		}
	}()
	b.stop = func() { close(quit); <-over; t.Stop() }
}

// ahead counts the commits of log (newest first, up to HEAD) that base does not
// have; -1 when base is not in it.
func ahead(log []gitlist.LogEntry, base string) int {
	if base == "" {
		if len(log) == gitlist.MaxCommits {
			return -1
		}
		return len(log)
	}
	if !slices.ContainsFunc(log, func(c gitlist.LogEntry) bool { return c.Hash == base }) {
		return -1
	}
	parents := map[string][]string{}
	for _, c := range log {
		parents[c.Hash] = c.Parents
	}
	had := map[string]bool{base: true}
	for next := []string{base}; len(next) > 0; {
		c := next[0]
		next = next[1:]
		for _, p := range parents[c] {
			if !had[p] {
				had[p] = true
				next = append(next, p)
			}
		}
	}
	n := 0
	for _, c := range log {
		if !had[c.Hash] {
			n++
		}
	}
	return n
}

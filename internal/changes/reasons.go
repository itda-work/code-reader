package changes

import (
	"cmp"
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
)

// What was written together with a change: the messages of the commits that
// wrote its lines, and the names of tests that came with it (testnames.go). New
// comments are found by the screen, which has the text and its syntax.
//
// Only what was written with this change counts. A line can be new in a file and
// old in the history (a body moved to another function), so a commit is named
// only when it is known to be after the base, or is one the reader chose.

// Hunk is one run of changed lines, with no line both sides have in it: line
// numbers from 1 as the screen counts them, both ends included, 0 where the side
// has no line.
type Hunk struct {
	OldFrom int `json:"oldFrom"`
	OldTo   int `json:"oldTo"`
	NewFrom int `json:"newFrom"`
	NewTo   int `json:"newTo"`
}

// HunkReasons tells who wrote the new lines of a hunk. Commits are places in
// Reasons.Commits, the others count lines.
type HunkReasons struct {
	Commits     []int  `json:"commits"`
	Uncommitted int    `json:"uncommitted"`
	Before      int    `json:"before"`
	Unknown     int    `json:"unknown"`
	RemovedBy   string `json:"removedBy"` // "unknown", for a hunk that only removes
}

// CommitText is a commit's message, cleaned: without lines that hold a mail
// address and without trailers. More is how many lines were left out at the end.
type CommitText struct {
	Hash      string   `json:"hash"`
	Title     string   `json:"title"`
	Body      []string `json:"body"`
	More      int      `json:"more"`
	TitleOnly bool     `json:"titleOnly"` // the message is too long to be read
}

// NewTest is a test that the change added.
type NewTest struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

// Reasons is the answer about the hunks of one row, in the order they were sent.
type Reasons struct {
	State     State         `json:"state"` // OK, Old or Failed
	Reason    string        `json:"reason"`
	Hunks     []HunkReasons `json:"hunks"`
	Commits   []CommitText  `json:"commits"`
	Tests     []NewTest     `json:"tests"`
	MoreTests int           `json:"moreTests"`
}

const (
	maxHunks    = 2000
	maxRowName  = 200
	maxBody     = 40  // lines of a message
	maxBodyLine = 200 // characters of one, and of a title
	maxTests    = 10

	removedUnknown = "unknown"
)

// ErrBadHunks refuses line ranges that cannot be the changes of the file.
var ErrBadHunks = errors.New("변경의 줄 범위가 맞지 않습니다")

// facts is what was read for one set. It goes when the set does.
type facts struct {
	mu       sync.Mutex
	line     *lineage
	subjects map[string]string // of commits in the history that was read
	wrote    map[string]wrote  // by path
	oldLines map[string]int    // by path
	messages map[string]CommitText
	tests    map[string][]testName      // of the new side, by path
	had      map[string]map[string]bool // names of the old side, by path
	held     int                        // bytes of test texts kept
}

// wrote is who wrote each line of a text.
type wrote struct {
	token string
	lines []origin
}

// origin is where a line came from: a commit, or one of the three below.
type origin string

const (
	fresh  origin = "uncommitted"
	before origin = "before"
	unsure origin = "unknown"
	noLine origin = "" // the empty line after the last line break
)

func newFacts() *facts {
	return &facts{wrote: map[string]wrote{}, oldLines: map[string]int{}, messages: map[string]CommitText{},
		tests: map[string][]testName{}, had: map[string]map[string]bool{}}
}

// recall gives what is remembered under key in m, else asks and remembers. The
// maps are of f.
func recall[T any](f *facts, m map[string]T, key string, ask func() (T, error)) (T, error) {
	f.mu.Lock()
	v, ok := m[key]
	f.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err := ask()
	if err == nil {
		f.mu.Lock()
		m[key] = v
		f.mu.Unlock()
	}
	return v, err
}

// factsOf is where what is read for the set with this id is kept; nil when that
// set is not the last one.
func (b *Inbox) factsOf(id int) *facts {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set == nil || b.set.ID != id {
		return nil
	}
	if b.facts == nil {
		b.facts = newFacts()
	}
	return b.facts
}

// Reasons tells what was written with the changes hunks of path, a file of the
// set with this id whose content token names. name is the declaration they are
// in, "" for none. The screen sends line ranges and never text; a commit is not
// something it can ask for. A new question ends the one before it.
func (b *Inbox) Reasons(ctx context.Context, id int, path, token, name string, hunks []Hunk) (Reasons, error) {
	if len(hunks) > maxHunks || len([]rune(name)) > maxRowName || !wellFormed(hunks) {
		return blank(Failed), ErrBadHunks
	}
	if !b.trusted() {
		return b.failed(gitlist.ErrNotTrusted), nil
	}
	f, set, ok, err := b.file(id, path)
	if !ok || err != nil {
		return blank(Old), err
	}
	ctx, done := b.work(ctx, textTimeout)
	defer done()
	b.mu.Lock()
	if b.hush != nil {
		b.hush()
	}
	b.hush = done
	b.mu.Unlock()
	select {
	case b.asking <- struct{}{}:
		defer func() { <-b.asking }()
	case <-ctx.Done():
		return b.failed(ctx.Err()), nil
	}
	known := b.factsOf(id)
	if known == nil {
		return blank(Old), nil
	}
	r := blank(OK)
	now, err := b.nowOf(ctx, f, set, token)
	if err == nil {
		r, err = b.reasons(ctx, known, f, set, token, name, hunks, now)
	}
	if errors.Is(err, ErrBadHunks) {
		return blank(Failed), err
	}
	if !b.trusted() {
		return b.failed(gitlist.ErrNotTrusted), nil
	}
	if _, ok := b.current(id); !ok || errors.Is(err, errStale) {
		return blank(Old), nil
	}
	if err != nil {
		return b.failed(err), nil
	}
	return r, nil
}

var errStale = errors.New("the file is not what the token names")

// blank is an answer that holds nothing.
func blank(s State) Reasons {
	return Reasons{State: s, Hunks: []HunkReasons{}, Commits: []CommitText{}, Tests: []NewTest{}}
}

func (b *Inbox) failed(err error) Reasons {
	r := blank(Failed)
	r.Reason = b.why(err)
	if errors.Is(err, gitlist.ErrNotTrusted) {
		r.Reason = "이 폴더를 신뢰하지 않아 이력을 읽지 않았습니다"
	}
	return r
}

// wellFormed tells whether hunks are ranges that do not overlap. Whether they
// are inside the file is seen once it is read.
func wellFormed(hunks []Hunk) bool {
	var olds, news [][2]int
	for _, h := range hunks {
		for _, s := range []struct {
			from, to int
			all      *[][2]int
		}{{h.OldFrom, h.OldTo, &olds}, {h.NewFrom, h.NewTo, &news}} {
			if s.from == 0 && s.to == 0 {
				continue
			}
			if s.from < 1 || s.to < s.from {
				return false
			}
			*s.all = append(*s.all, [2]int{s.from, s.to})
		}
		if h.OldFrom == 0 && h.NewFrom == 0 {
			return false
		}
	}
	for _, all := range [][][2]int{olds, news} {
		slices.SortFunc(all, func(x, y [2]int) int { return cmp.Compare(x[0], y[0]) })
		for i := 1; i < len(all); i++ {
			if all[i][0] <= all[i-1][1] {
				return false
			}
		}
	}
	return true
}

// together runs jobs side by side and gives the first error, which ends the
// others.
func together(ctx context.Context, jobs ...func(context.Context) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Go(func() {
			if err := job(ctx); err != nil {
				stop(err)
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

// spread runs do for 0 up to n, a few at a time. One place to run git in stays
// free for the text of the next row.
func spread(ctx context.Context, n int, do func(ctx context.Context, i int) error) error {
	var next atomic.Int64
	jobs := make([]func(context.Context) error, min(workers-1, n))
	for j := range jobs {
		jobs[j] = func(ctx context.Context) error {
			for i := int(next.Add(1)) - 1; i < n && ctx.Err() == nil; i = int(next.Add(1)) - 1 {
				if err := do(ctx, i); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return together(ctx, jobs...)
}

// nowOf reads the new side of f, which must be what token names.
func (b *Inbox) nowOf(ctx context.Context, f File, set Set, token string) (*repo.File, error) {
	if set.Scope == Commits {
		if f.token != token {
			return nil, errStale
		}
		now, _, err := b.committed(ctx, f.Path, f.new)
		return now, err
	}
	e, err := b.o.Repo.Exact(ctx, f.Path)
	if errors.Is(err, repo.ErrMoved) || err == nil && e.Token != token {
		return nil, errStale
	}
	return e.File, err
}

// reasons answers for the hunks of one row. now is what nowOf gave.
func (b *Inbox) reasons(ctx context.Context, known *facts, f File, set Set, token, name string, hunks []Hunk, now *repo.File) (Reasons, error) {
	r := blank(OK)
	lines := screenLines(textIn(now))
	oldEnd, adds := 0, false
	for _, h := range hunks {
		if h.NewTo > len(lines) {
			return r, ErrBadHunks
		}
		oldEnd, adds = max(oldEnd, h.OldTo), adds || h.NewFrom > 0
	}

	var who []origin
	var tests []NewTest
	err := together(ctx,
		func(ctx context.Context) error {
			if oldEnd == 0 {
				return nil
			}
			n, err := recall(known, known.oldLines, f.Path, func() (int, error) {
				old, _, err := b.committed(ctx, oldPath(f), f.old)
				if errors.Is(err, gitlist.ErrUnreadable) { // not on this machine: nothing to hold the range against
					return math.MaxInt, nil
				}
				return len(screenLines(textIn(old))), err
			})
			if err == nil && oldEnd > n {
				err = ErrBadHunks
			}
			return err
		},
		func(ctx context.Context) (err error) {
			if adds {
				who, err = b.origins(ctx, known, f, set, token, lines)
			}
			return err
		},
		func(ctx context.Context) (err error) {
			tests, r.MoreTests, err = b.newTests(ctx, known, set, f.Path, name, hunks)
			return err
		})
	if err != nil {
		return r, err
	}
	r.Tests = append(r.Tests, tests...)

	at := map[string]int{}
	name1 := func(h *HunkReasons, commit string) {
		i, ok := at[commit]
		if !ok {
			i = len(at)
			at[commit] = i
			r.Commits = append(r.Commits, CommitText{Hash: commit})
		}
		if !slices.Contains(h.Commits, i) {
			h.Commits = append(h.Commits, i)
		}
	}
	for _, h := range hunks {
		a := HunkReasons{Commits: []int{}}
		if h.NewFrom == 0 {
			// who removed lines is known only where there is but one who can have
			if len(set.chosen) == 1 && !set.merge {
				name1(&a, set.chosen[0])
			} else {
				a.RemovedBy = removedUnknown
			}
			r.Hunks = append(r.Hunks, a)
			continue
		}
		for _, o := range who[h.NewFrom-1 : h.NewTo] {
			switch o {
			case noLine:
			case fresh:
				a.Uncommitted++
			case before:
				a.Before++
			case unsure:
				a.Unknown++
			default:
				name1(&a, string(o))
			}
		}
		if len(a.Commits) == 0 && a.Uncommitted+a.Before+a.Unknown == 0 {
			a.Unknown = 1 // only the end of the last line changed
		}
		r.Hunks = append(r.Hunks, a)
	}
	return r, spread(ctx, len(r.Commits), func(ctx context.Context, i int) (err error) {
		hash := r.Commits[i].Hash
		r.Commits[i], err = recall(known, known.messages, hash, func() (CommitText, error) { return b.message(ctx, known, set, hash) })
		return err
	})
}

func oldPath(f File) string {
	if f.OldPath != "" {
		return f.OldPath
	}
	return f.Path
}

// textIn is the text of f, "" when it has none.
func textIn(f *repo.File) string {
	if f == nil || f.Kind != repo.KindText {
		return ""
	}
	return f.Content
}

// breaks makes every line break the screen knows (linesOf in changeview.ts) one
// LF.
var breaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// screenLines gives the lines of a text as the screen counts them: an empty text
// has none, and after a line break at the end comes one more, empty line.
func screenLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(breaks.Replace(text), "\n")
}

// origins tells who wrote each line of the new side of f.
func (b *Inbox) origins(ctx context.Context, known *facts, f File, set Set, token string, lines []string) ([]origin, error) {
	known.mu.Lock()
	w, ok := known.wrote[f.Path]
	known.mu.Unlock()
	if ok && w.token == token {
		return w.lines, nil
	}
	out, err := b.trace(ctx, known, f, set, lines)
	if err != nil {
		return nil, err
	}
	known.mu.Lock()
	known.wrote[f.Path] = wrote{token: token, lines: out}
	known.mu.Unlock()
	return out, nil
}

func (b *Inbox) trace(ctx context.Context, known *facts, f File, set Set, lines []string) ([]origin, error) {
	out := make([]origin, len(lines))
	for i := range out {
		out[i] = fresh
	}
	if set.Scope == Work && set.Head == set.Base { // also with no commit at all
		return out, nil
	}
	last := len(lines) - 1
	ended := last > 0 && lines[last] == "" // git knows no line there
	if len(set.chosen) == 1 && !set.merge {
		// Held against its only parent: whatever is new is its own. blame may pair
		// a closing brace with another one than the screen did.
		for i := range out {
			out[i] = origin(set.chosen[0])
		}
		if ended {
			out[last] = noLine
		}
		return out, nil
	}
	var said gitlist.Blamed
	var line *lineage
	err := together(ctx,
		func(ctx context.Context) (err error) {
			said, err = b.blame(ctx, set, f.Path)
			return err
		},
		func(ctx context.Context) (err error) {
			line, err = b.lineage(ctx, known, set)
			return err
		})
	if set.Scope == Work && errors.Is(err, gitlist.ErrNoPath) { // the commit does not have it: nothing of it is committed
		return out, nil
	}
	if errors.Is(err, gitlist.ErrNoPath) || errors.Is(err, gitlist.ErrUnreadable) || errors.Is(err, gitlist.ErrTooBig) {
		for i := range out {
			out[i] = unsure
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	known.mu.Lock()
	for _, c := range said.Commits { // older than those that were listed
		if _, ok := known.subjects[c.Hash]; !ok {
			known.subjects[c.Hash] = titleOf(c.Subject)
		}
	}
	known.mu.Unlock()
	// git's lines end with LF only. Of several in one of them it tells only who
	// changed one last.
	var old [][]byte
	var from []int
	var shared []bool
	for _, l := range said.Lines {
		text := strings.TrimSuffix(repo.ValidUTF8(l.Text), "\r")
		for s := range strings.SplitSeq(text, "\r") {
			old, from, shared = append(old, []byte(s)), append(from, l.Commit), append(shared, strings.Contains(text, "\r"))
		}
	}
	is := make([]origin, len(said.Commits))
	for i, c := range said.Commits {
		is[i] = line.of(c.Hash)
		if is[i] != before && c.Boundary && said.Shallow {
			is[i] = unsure // the history was cut here: the line may be older
		}
	}
	if ended {
		lines = lines[:last]
	}
	now := make([][]byte, len(lines))
	for i, l := range lines {
		now[i] = []byte(l)
	}
	for i, o := range author.Match(old, now) {
		switch o {
		case author.Uncommitted:
		case author.Unknown:
			out[i] = unsure
		default:
			out[i] = is[from[o]]
			if shared[o] && out[i] != before {
				out[i] = unsure
			}
		}
	}
	if ended && out[last-1] != fresh {
		out[last] = noLine
	}
	return out, nil
}

// blame asks who wrote path at the newest commit of the set.
func (b *Inbox) blame(ctx context.Context, set Set, path string) (gitlist.Blamed, error) {
	free, err := b.slot(ctx)
	if err != nil {
		return gitlist.Blamed{}, err
	}
	defer free()
	said, err := gitlist.BlameAll(ctx, b.o.Trust, b.folder(), set.Head, path)
	if set.Scope != Work || !errors.Is(err, gitlist.ErrNoPath) {
		return said, err
	}
	// The commit may have it in other letters: in another case, on a disk that
	// ignores that, or composed where the disk has them in parts. To say that it
	// is not committed would then be wrong, and so it would be of any file that
	// the commit lists: why blame did not find it is not known.
	files, _, err := gitlist.Tree(ctx, b.o.Trust, b.folder(), set.Head)
	if err != nil {
		return said, err
	}
	if _, ok := files[path]; ok {
		return said, gitlist.ErrUnreadable
	}
	names := b.o.Repo.Names()
	for name := range files {
		if strings.EqualFold(name, path) || beyondASCII(name) && beyondASCII(path) {
			if n, ok, _ := names.FindAnyCase(name); ok && n.Path == path {
				said, err := gitlist.BlameAll(ctx, b.o.Trust, b.folder(), set.Head, name)
				if errors.Is(err, gitlist.ErrNoPath) {
					err = gitlist.ErrUnreadable
				}
				return said, err
			}
		}
	}
	return said, gitlist.ErrNoPath
}

func beyondASCII(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r > '~' })
}

// lineage tells the commits of a history that are after a base from the others.
type lineage struct {
	all    bool            // there is no base: everything is after it
	after  map[string]bool // in the history of the head and not in the base's
	before map[string]bool // the base and what is known to be before it
	whole  bool            // after has all there are
	met    bool            // the two histories have a commit in common
	chosen map[string]bool // only these count; nil: all that are after
}

// lineageOf walks from head to its parents until it meets a commit of before.
// parents has the commits that were listed.
func lineageOf(parents map[string][]string, before map[string]bool, head string) *lineage {
	l := &lineage{after: map[string]bool{}, before: before, whole: true, met: before[head]}
	if l.met {
		return l
	}
	seen := map[string]bool{head: true}
	for next := []string{head}; len(next) > 0; {
		c := next[0]
		next = next[1:]
		ps, listed := parents[c]
		if !listed {
			l.whole = false
			continue
		}
		l.after[c] = true
		for _, p := range ps {
			if before[p] {
				l.met = true
			} else if !seen[p] {
				seen[p] = true
				next = append(next, p)
			}
		}
	}
	return l
}

// of tells what a commit that blame named is to the change: itself when its
// message was written with it.
func (l *lineage) of(commit string) origin {
	switch {
	case l.before[commit]:
		return before
	case l.all || l.met && l.after[commit]:
		if l.chosen != nil && !l.chosen[commit] {
			return unsure // in what is shown, but not one the reader chose
		}
		return origin(commit)
	case l.met && l.whole:
		return before // it is in the history of the head, and all that are after are known
	}
	return unsure
}

func (b *Inbox) lineage(ctx context.Context, known *facts, set Set) (*lineage, error) {
	known.mu.Lock()
	l := known.line
	known.mu.Unlock()
	if l != nil {
		return l, nil
	}
	parents, had, subjects := map[string][]string{}, map[string]bool{}, map[string]string{}
	if set.Scope == Commits {
		b.mu.Lock() // Recent may be adding to rows
		for h, r := range b.rows {
			parents[h], subjects[h] = r.parents, r.subject
		}
		if set.Base != "" {
			had = history(b.rows, set.Base)
		}
		b.mu.Unlock()
	} else {
		read := func(from string, each func(gitlist.LogEntry)) func(context.Context) error {
			return func(ctx context.Context) error {
				if from == "" {
					return nil
				}
				free, err := b.slot(ctx)
				if err != nil {
					return err
				}
				defer free()
				log, err := gitlist.Commits(ctx, b.o.Trust, b.folder(), from, true)
				for _, c := range log {
					each(c)
				}
				return err
			}
		}
		err := together(ctx,
			read(set.Head, func(c gitlist.LogEntry) { parents[c.Hash], subjects[c.Hash] = c.Parents, titleOf(c.Subject) }),
			read(set.Base, func(c gitlist.LogEntry) {
				// not its parents: past the end of the list, one of them would
				// look like the place where the two histories meet
				had[c.Hash] = true
			}))
		if err != nil {
			return nil, err
		}
	}
	l = lineageOf(parents, had, set.Head)
	l.all = set.Base == ""
	if set.Scope == Commits {
		l.chosen = map[string]bool{}
		for _, c := range set.chosen {
			l.chosen[c] = true
		}
	}
	known.mu.Lock()
	known.line, known.subjects = l, subjects
	known.mu.Unlock()
	return l, nil
}

// message reads and cleans the message of a commit that blame named.
func (b *Inbox) message(ctx context.Context, known *facts, set Set, hash string) (CommitText, error) {
	free, err := b.slot(ctx)
	if err != nil {
		return CommitText{}, err
	}
	raw, err := gitlist.Message(ctx, b.o.Trust, b.folder(), hash)
	free()
	if errors.Is(err, gitlist.ErrTooBig) {
		if _, err := b.lineage(ctx, known, set); err != nil {
			return CommitText{}, err
		}
		known.mu.Lock()
		defer known.mu.Unlock()
		return CommitText{Hash: hash, Title: known.subjects[hash], Body: []string{}, TitleOnly: true}, nil
	}
	t := cleanMessage(raw)
	t.Hash = hash
	return t, err
}

var (
	// Also "<name@host>", as git writes them. "svelte@5.2.1" and "`@app.get`" are
	// none: a host ends in letters, and a name is before the sign. The two joiners
	// are what author.Clean leaves of the invisible characters.
	mail = regexp.MustCompile(`[^\s<>@＠]*[\p{L}\p{M}\p{N}_+\x{200c}\x{200d}-][@＠](?:[\p{L}\p{M}\p{N}\x{200c}\x{200d}-]+\.)+[\p{L}\p{M}\x{200c}\x{200d}]{2,}|<[^\s<>]*[@＠][^\s<>]*>`)
	// A trailer: its key is for people, or all of its value is numbers, commits
	// and links, or one word.
	// "Why: the server hangs" and "Fixes: the door opens again" have the same shape
	// and are reasons, so a last paragraph with such a line stays.
	trailer = regexp.MustCompile(`(?i)^(?:(?:(?:signed-off|co-authored|co-developed|reviewed|acked|tested|reported|suggested|requested|approved|assisted|helped)-by|cc)\s*:\s*\S|` +
		`[a-z0-9-]+\s*:(?:[\s,]+(?:(?:[^\s,]*#)?\d+|[a-z][a-z0-9]*-\d+|[0-9a-f]{7,40}|https?://[^\s,]+))+\s*$|[a-z0-9-]+\s*:\s*\S+\s*$|\(cherry picked from commit )`)
)

// titleOf cleans a title. It is the one line that is not left out for an address
// in it: the address is.
func titleOf(s string) string {
	return author.Clean(mail.ReplaceAllString(author.Clean(s, math.MaxInt), "[이메일]"), maxBodyLine)
}

// cleanMessage makes the title and the body of a message fit to show.
func cleanMessage(raw string) CommitText {
	lines := strings.Split(strings.TrimSpace(breaks.Replace(raw)), "\n")
	t := CommitText{Title: titleOf(lines[0]), Body: []string{}}
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }
	body := lines[1:]
	// the last paragraph, when one is before it
	if i := len(body) - 1; i >= 0 {
		trailers := true
		for ; i >= 0 && !blank(body[i]); i-- {
			folded := body[i][0] == ' ' || body[i][0] == '\t'
			trailers = trailers && (trailer.MatchString(body[i]) || folded && i > 0 && !blank(body[i-1]))
		}
		if trailers && i >= 0 {
			body = body[:i]
		}
	}
	for _, l := range body {
		whole := author.Clean(l, math.MaxInt)
		if mail.MatchString(whole) || whole == "" && (len(t.Body) == 0 || t.Body[len(t.Body)-1] == "") {
			continue
		}
		t.Body = append(t.Body, author.Clean(whole, maxBodyLine))
	}
	if n := len(t.Body); n > 0 && t.Body[n-1] == "" {
		t.Body = t.Body[:n-1]
	}
	if n := len(t.Body) - maxBody; n > 0 {
		t.Body, t.More = t.Body[:maxBody], n
	}
	return t
}

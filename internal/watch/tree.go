package watch

import (
	"context"
	"path"
	"sort"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
)

// TreeInterval is how often Tree checks the files it follows.
const TreeInterval = time.Second

// RelistInterval is how often Tree takes the listing again though nothing it
// looks at moved. When a listing is slow the pause is relistPause times what it
// took, which keeps the cost to a twentieth of the time.
const (
	RelistInterval = 10 * time.Second
	relistPause    = 20
)

// ChangeKind is what happened to a file (the LSP FileChangeType values).
type ChangeKind int

const (
	Created ChangeKind = 1
	Changed ChangeKind = 2
	Deleted ChangeKind = 3
)

// Change is one file that changed on disk.
type Change struct {
	Path string
	Kind ChangeKind
}

// TreeStats describes the last check, for the size report.
type TreeStats struct {
	Files    int           // files followed
	Dirs     int           // folders read on each check
	LastScan time.Duration // time the last check took
	Relists  int           // how many times the listing was taken again
}

// Tree follows changes on disk across a whole repository, for the language
// servers (which must hear about changes to files that are not open).
//
// It polls. A check reads each folder that holds a listed file once, through
// the repo's os.Root (open, read the entries with their stamps, close), so no
// descriptor stays open between folders or checks and the count does not grow
// with the repository. A followed file whose stamp (size, modification time,
// inode) moved is reported as changed. When a folder's set of entry names
// moved (something was added, removed or renamed) the listing is taken again
// through repo.Files, so git's ignore rules apply, and the difference gives
// created and deleted files.
//
// Folders without a listed file (empty, or ignored like node_modules) are not
// read: only git can tell them apart, and the ignored ones can be huge. What
// appears in one is found by taking the listing again every Relist.
//
// With Ignored the relevant files that git does not list are followed too, for
// language servers, which read them all the same: those beside listed files, and
// those in folders of their own that are small. The big ones stay unread, and so
// do node_modules, other repositories and what tools keep for themselves
// (apart). A file that is let go of is not reported as deleted.
type Tree struct {
	// These are set before List and Start, or left alone.
	Files   func(context.Context) ([]string, error) // what to follow; repo.Files
	Relist  time.Duration                           // RelistInterval
	Ignored bool

	repo     *repo.Repo
	relevant func(rel string) bool
	onChange func([]Change)
	interval time.Duration

	one   chan struct{} // holds one while there is a check: one at a time. Before mu.
	whole time.Time     // when the last check that went to its end began. For who holds one.

	mu    sync.Mutex
	list  []string                   // the last listing
	files map[string]repo.Stamp      // followed files
	names map[string]map[string]bool // folder -> entry names at the last listing
	stray map[string]bool            // the folders of names without a listed file
	big   map[string]bool            // ignored folders that were too big
	stats TreeStats
	next  time.Time // when the listing is due again
	stop  context.CancelFunc
	done  chan struct{}
}

// NewTree follows the files of r for which relevant returns true. onChange is
// called from Tree's goroutine.
func NewTree(r *repo.Repo, interval time.Duration, relevant func(string) bool, onChange func([]Change)) *Tree {
	if interval <= 0 {
		interval = TreeInterval
	}
	files := func(ctx context.Context) ([]string, error) {
		l, err := r.Files(ctx)
		return l.Files, err
	}
	return &Tree{Files: files, Relist: RelistInterval, repo: r, relevant: relevant, onChange: onChange, interval: interval, one: make(chan struct{}, 1)}
}

// List takes the first listing now. A change after List returns is seen by the
// checks that Start begins; without List, only one after Start's own listing.
func (t *Tree) List(ctx context.Context) { t.relist(ctx, false) }

func (t *Tree) listed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.names != nil
}

// Start takes the first listing, if List did not, and begins checking.
func (t *Tree) Start() {
	t.mu.Lock()
	if t.stop != nil {
		t.mu.Unlock()
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	t.stop, t.done = stop, make(chan struct{})
	done := t.done
	t.mu.Unlock()
	go func() {
		defer close(done)
		if !t.listed() {
			t.Check(ctx)
		}
		tick := time.NewTicker(t.interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				t.Check(ctx)
			}
		}
	}()
}

// Stop ends checking and waits for the goroutine.
func (t *Tree) Stop() {
	t.mu.Lock()
	stop, done := t.stop, t.done
	t.stop = nil
	t.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
}

// Stats returns figures about the last check.
func (t *Tree) Stats() TreeStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// CheckNow runs one check (tests use it instead of waiting).
func (t *Tree) CheckNow() { t.Check(context.Background()) }

func nameSet(m map[string]repo.Stamp) map[string]bool {
	s := make(map[string]bool, len(m))
	for n := range m {
		s[n] = true
	}
	return s
}

// relist takes the listing again and the stamps of every followed file. It
// returns false when there was no listing to be had: then nothing was looked at.
func (t *Tree) relist(asked context.Context, report bool) bool {
	ctx, cancel := context.WithTimeout(asked, time.Minute)
	defer cancel()
	t0 := time.Now()
	defer func() {
		if asked.Err() != nil {
			return // whoever asks next need not wait
		}
		t.mu.Lock()
		t.next = time.Now().Add(max(t.Relist, relistPause*time.Since(t0)))
		t.mu.Unlock()
	}()
	list, err := t.Files(ctx)
	if err != nil {
		return false
	}
	if report {
		t.mu.Lock()
		t.stats.Relists++
		t.mu.Unlock()
	}
	t.look(list, report)
	return true
}

// look takes the stamps of every file to follow, with list for the listing.
func (t *Tree) look(list []string, report bool) {
	byDir := map[string][]string{".": nil}
	for _, f := range list {
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			if _, ok := byDir[d]; ok {
				break
			}
			byDir[d] = nil
		}
		if t.relevant(f) {
			d := path.Dir(f)
			byDir[d] = append(byDir[d], f)
		}
	}
	files := map[string]repo.Stamp{}
	names := map[string]map[string]bool{}
	stray := map[string]bool{}
	var unlisted []string // folders
	for d, fs := range byDir {
		ents, err := t.repo.DirStamps(d)
		if err != nil {
			continue
		}
		names[d] = nameSet(ents)
		for _, f := range fs {
			if st, ok := ents[path.Base(f)]; ok {
				files[f] = st
			}
		}
		if !t.Ignored {
			continue
		}
		for n, st := range ents {
			f := path.Join(d, n)
			if _, listed := byDir[f]; st.Dir && !listed {
				unlisted = append(unlisted, f)
			} else if !st.Dir && t.relevant(f) {
				files[f] = st
			}
		}
	}
	t.small(unlisted, func(d string, ents map[string]repo.Stamp) {
		names[d], stray[d] = nameSet(ents), true
		for n, st := range ents {
			if f := path.Join(d, n); !st.Dir && t.relevant(f) {
				files[f] = st
			}
		}
	})
	t.mu.Lock()
	old := t.files
	t.list, t.files, t.names, t.stray = list, files, names, stray
	t.stats.Files, t.stats.Dirs = len(files), len(names)
	t.mu.Unlock()
	if !report {
		return
	}
	var changes []Change
	for f, st := range files {
		if o, ok := old[f]; !ok {
			changes = append(changes, Change{f, Created})
		} else if o != st {
			changes = append(changes, Change{f, Changed})
		}
	}
	for f := range old {
		if _, ok := files[f]; ok {
			continue
		}
		if t.Ignored {
			if there, _ := t.repo.Present(f); there {
				continue // only let go of
			}
		}
		changes = append(changes, Change{f, Deleted})
	}
	t.emit(changes)
}

// Entries of the folders that git lists nothing of and that are read all the
// same: of one such folder, and of all. Tests make them small.
var maxIgnored, maxAllIgnored = 2000, 5000

// small gives follow the folders in and below dirs, each of which git lists
// nothing of, if they have relevant files and not too many entries. One that had
// too many is not looked at again as long as it is there.
func (t *Tree) small(dirs []string, follow func(dir string, ents map[string]repo.Stamp)) {
	sort.Strings(dirs)
	t.mu.Lock()
	were := t.big
	t.mu.Unlock()
	big, left := map[string]bool{}, maxAllIgnored
	for _, top := range dirs {
		if path.Base(top) == "node_modules" || were[top] {
			big[top] = were[top]
			continue
		}
		found, n, wanted := map[string]map[string]repo.Stamp{}, 0, false
		for todo := []string{top}; len(todo) > 0 && n <= maxIgnored; todo = todo[1:] {
			ents, err := t.repo.DirStamps(todo[0])
			if err != nil || apart(ents) {
				continue
			}
			n += len(ents)
			found[todo[0]] = ents
			for name, st := range ents {
				if f := path.Join(todo[0], name); !st.Dir {
					wanted = wanted || t.relevant(f)
				} else if name != "node_modules" {
					todo = append(todo, f)
				}
			}
		}
		if big[top] = n > maxIgnored; big[top] || !wanted || n > left {
			continue
		}
		left -= n
		for d, ents := range found {
			follow(d, ents)
		}
	}
	t.mu.Lock()
	t.big = big
	t.mu.Unlock()
}

// apart tells a folder that is no part of the code around it: another repository
// or a worktree, the cache of a tool (cargo's target, .ruff_cache), a Python
// environment.
func apart(ents map[string]repo.Stamp) bool {
	for _, n := range []string{".git", "CACHEDIR.TAG", "pyvenv.cfg"} {
		if _, ok := ents[n]; ok {
			return true
		}
	}
	return false
}

// Check looks at the disk once: what changed until now is told of before it
// returns. The first time it only takes the listing, or waits for that of Start.
// It does nothing more when ctx ends.
//
// Of several that ask at the same time not each looks for itself: a check that
// began after this one was asked for, and went to its end, saw all that this one
// has to, and has told of it (onChange returned before it let go of one).
func (t *Tree) Check(ctx context.Context) {
	asked := time.Now()
	select {
	case t.one <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-t.one }()
	if t.whole.After(asked) {
		return
	}
	t0 := time.Now()
	t.mu.Lock()
	moved := !t0.Before(t.next)
	names, stray := t.names, t.stray
	files, list := t.files, t.list
	t.mu.Unlock()
	if names == nil {
		if moved && t.relist(ctx, false) {
			t.whole = t0
		}
		return
	}
	strayed := false // moved, but nothing that git lists
	byDir := map[string][]string{}
	for f := range files {
		d := path.Dir(f)
		byDir[d] = append(byDir[d], f)
	}
	var changes []Change
	for d, known := range names {
		if moved {
			break // the listing looks at everything itself
		}
		ents, err := t.repo.DirStamps(d)
		same := err == nil && len(ents) == len(known)
		for n := range ents {
			same = same && known[n]
		}
		if !same {
			if !stray[d] {
				moved = true
				break
			}
			strayed = true
			continue
		}
		for _, f := range byDir[d] {
			if st := ents[path.Base(f)]; st != files[f] {
				changes = append(changes, Change{f, Changed})
			}
		}
	}
	whole := true
	if moved {
		whole = t.relist(ctx, true)
	} else if strayed {
		t.look(list, true)
	} else if len(changes) > 0 {
		t.mu.Lock()
		for _, c := range changes {
			ents, _ := t.repo.DirStamps(path.Dir(c.Path))
			t.files[c.Path] = ents[path.Base(c.Path)]
		}
		t.mu.Unlock()
		t.emit(changes)
	}
	if whole {
		t.whole = t0
	}
	t.mu.Lock()
	t.stats.LastScan = time.Since(t0)
	t.mu.Unlock()
}

func (t *Tree) emit(changes []Change) {
	if len(changes) == 0 || t.onChange == nil {
		return
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	t.onChange(changes)
}

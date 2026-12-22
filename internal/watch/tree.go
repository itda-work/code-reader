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
type Tree struct {
	// Both are set before List and Start, or left alone.
	Files  func(context.Context) ([]string, error) // what to follow; repo.Files
	Relist time.Duration                           // RelistInterval

	repo     *repo.Repo
	relevant func(rel string) bool
	onChange func([]Change)
	interval time.Duration

	mu    sync.Mutex
	files map[string]repo.Stamp      // followed files
	names map[string]map[string]bool // folder -> entry names at the last listing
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
	return &Tree{Files: files, Relist: RelistInterval, repo: r, relevant: relevant, onChange: onChange, interval: interval}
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
			t.relist(ctx, false)
		}
		tick := time.NewTicker(t.interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				t.check(ctx)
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
func (t *Tree) CheckNow() { t.check(context.Background()) }

func nameSet(m map[string]repo.Stamp) map[string]bool {
	s := make(map[string]bool, len(m))
	for n := range m {
		s[n] = true
	}
	return s
}

// relist takes the listing again and the stamps of every followed file.
func (t *Tree) relist(ctx context.Context, report bool) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	t0 := time.Now()
	defer func() {
		t.mu.Lock()
		t.next = time.Now().Add(max(t.Relist, relistPause*time.Since(t0)))
		t.mu.Unlock()
	}()
	list, err := t.Files(ctx)
	if err != nil {
		return
	}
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
	}
	t.mu.Lock()
	old := t.files
	t.files, t.names = files, names
	t.stats.Files, t.stats.Dirs = len(files), len(names)
	if report {
		t.stats.Relists++
	}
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
		if _, ok := files[f]; !ok {
			changes = append(changes, Change{f, Deleted})
		}
	}
	t.emit(changes)
}

func (t *Tree) check(ctx context.Context) {
	t0 := time.Now()
	t.mu.Lock()
	moved := !t0.Before(t.next)
	names := t.names
	files := t.files
	t.mu.Unlock()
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
		if err != nil || len(ents) != len(known) {
			moved = true
			break
		}
		for n := range ents {
			if !known[n] {
				moved = true
				break
			}
		}
		for _, f := range byDir[d] {
			if st := ents[path.Base(f)]; st != files[f] {
				changes = append(changes, Change{f, Changed})
			}
		}
	}
	if moved {
		t.relist(ctx, true)
	} else if len(changes) > 0 {
		t.mu.Lock()
		for _, c := range changes {
			ents, _ := t.repo.DirStamps(path.Dir(c.Path))
			t.files[c.Path] = ents[path.Base(c.Path)]
		}
		t.mu.Unlock()
		t.emit(changes)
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

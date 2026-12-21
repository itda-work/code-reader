// Package watch notices when the open file changes on disk.
//
// It polls a cheap fingerprint (size, modification time, inode) and, when that
// moves, re-reads the file through the repo and compares content hashes, so a
// touch without a content change does not disturb the reader. Polling rather
// than file-system events keeps it dependency-free and handles editors that
// save by renaming a new file over the old one.
package watch

import (
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
)

// Interval is how often the open file is checked. The promise is that a change
// shows within 2 seconds; the screen then needs one round trip to re-read.
const Interval = 400 * time.Millisecond

// Watcher watches at most one file at a time.
type Watcher struct {
	onChange func(path string)
	interval time.Duration

	mu    sync.Mutex
	gen   int
	stop  chan struct{}
	repo  *repo.Repo
	path  string
	stamp repo.Stamp
	hash  string
}

// New makes a watcher that calls onChange (from its own goroutine) with the
// relative path of the watched file whenever its content changes or it
// appears or disappears.
func New(interval time.Duration, onChange func(path string)) *Watcher {
	if interval <= 0 {
		interval = Interval
	}
	return &Watcher{onChange: onChange, interval: interval}
}

// Watch starts watching rel in r, replacing any earlier file. hash is the
// content hash the screen is showing ("" for a file it saw as missing or
// without content).
func (w *Watcher) Watch(r *repo.Repo, rel, hash string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopLocked()
	st, _ := r.Stat(rel)
	w.repo, w.path, w.hash, w.stamp = r, rel, hash, st
	w.gen++
	w.stop = make(chan struct{})
	go w.loop(w.gen, w.stop)
}

// Stop stops watching.
func (w *Watcher) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopLocked()
}

func (w *Watcher) stopLocked() {
	if w.stop != nil {
		close(w.stop)
		w.stop = nil
	}
}

func (w *Watcher) loop(gen int, stop chan struct{}) {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if p, changed := w.check(gen); changed {
				w.onChange(p)
			}
		}
	}
}

func (w *Watcher) check(gen int) (string, bool) {
	w.mu.Lock()
	r, rel, old, oldHash := w.repo, w.path, w.stamp, w.hash
	w.mu.Unlock()
	st, err := r.Stat(rel)
	if err != nil || st == old {
		return "", false
	}
	hash := ""
	if st.Exists {
		f, err := r.Read(rel)
		if err != nil {
			return "", false
		}
		hash = f.Hash
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if gen != w.gen {
		return "", false
	}
	w.stamp = st
	if hash == oldHash && st.Exists == old.Exists {
		return "", false
	}
	w.hash = hash
	return rel, true
}

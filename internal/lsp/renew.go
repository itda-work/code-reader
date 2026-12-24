package lsp

import (
	"context"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/watch"
)

// rust-analyzer does not find out everything by itself. It reads a Cargo.toml
// again that it knows, but not that of a crate which is new in a workspace, nor a
// Cargo.lock beside a workspace without a package; and it says that a procedural
// macro is to be built again, but does not (that happens when a file is saved in
// an editor). Its answers are short or old then, with no sign of it. So the app
// asks for both. What is run then is what it runs when it starts, in the same
// environment and with the same settings, in a folder that is trusted.
const (
	readAgain  = "rust-analyzer/reloadWorkspace"
	buildAgain = "rust-analyzer/rebuildProcMacros"
)

var (
	renewQuiet = 1500 * time.Millisecond // without a change before it is asked: longer than the follower's pause
	renewMost  = 15 * time.Second        // but not later than this after the first change
	renewBegin = 3 * time.Second         // for it to say that it has begun
)

const (
	macrosChanged    = "Proc-macros and/or build scripts have changed"
	macrosChangedWhy = "매크로나 빌드 스크립트가 바뀌었는데 언어 서버가 다시 짓지 못했습니다. 신뢰를 껐다가 다시 켜면 새로 짓습니다."
	renewsNoMore     = "프로젝트를 읽는 동안마다 파일이 다시 쓰여 저절로 다시 읽지 않습니다. 소스나 Cargo.toml을 고치면 다시 읽습니다."
)

// renewal is what one rust-analyzer process is asked to do again. The server's mu
// guards it.
type renewal struct {
	quiescent bool // what it said last
	msg, fix  string
	built     func() // ends its time in builds: from when it is asked, or not quiescent, until it is

	asks        map[string]bool // still to be asked
	first, last time.Time       // when files changed for that
	runs        bool            // it is, or will be, at it: the server is not ready

	texts map[string]string // hash of each Cargo.toml and Cargo.lock that changed

	// As for the checks (check.go): files that were written while something was
	// built may be written by the build each time, and ask only maxOwn times.
	other bool // something else changed since the last time
	own   int
	held  map[string]bool // not asked any more, until something else changes
}

// builds are the times at which the app had something built, by cargo check or by
// rust-analyzer. Each runs the build scripts, which may write into the folder,
// and what one writes the other sees.
type builds struct {
	mu    sync.Mutex
	times []*[2]time.Time // from, to; no end: it runs
}

// begin notes that something is built until what it returns is called.
func (b *builds) begin() (end func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.times = slices.DeleteFunc(b.times, func(t *[2]time.Time) bool { return !t[1].IsZero() && now.Sub(t[1]) > time.Minute })
	t := &[2]time.Time{now}
	b.times = append(b.times, t)
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if t[1].IsZero() {
			t[1] = time.Now()
		}
	}
}

// during says whether at was while something was built, or right after it.
func (b *builds) during(at time.Time, after time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.ContainsFunc(b.times, func(t *[2]time.Time) bool {
		return !at.Before(t[0]) && (t[1].IsZero() || !at.After(t[1].Add(after)))
	})
}

// said takes rust-analyzer's word on itself.
func (s *Server) said(quiescent bool, msg, fix string, macros bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.renewal
	r.quiescent, r.msg, r.fix = quiescent, msg, fix
	if !quiescent && r.built == nil {
		r.built = s.builds.begin()
	} else if quiescent {
		r.over()
	}
	if macros {
		s.askLocked(buildAgain)
	}
	s.cond.Broadcast()
	s.stateLocked()
}

func (r *renewal) over() {
	if r.built != nil {
		r.built()
		r.built = nil
	}
}

// stateLocked is the state by what it said and by what it is yet to do.
func (s *Server) stateLocked() {
	switch s.status.State {
	case StateStarting, StateIndexing, StateReady:
	default:
		return
	}
	r := &s.renewal
	switch {
	case r.runs: // what it said last is about to change
		s.setLocked(StateIndexing, "", "")
	case !r.quiescent:
		s.setLocked(StateIndexing, r.msg, r.fix)
	case len(r.held) > 0 && (r.msg == "" || r.msg == macrosChangedWhy):
		s.setLocked(StateReady, renewsNoMore, "")
	default:
		s.setLocked(StateReady, r.msg, r.fix)
	}
}

// askLocked has rust-analyzer asked for method once files no longer change.
func (s *Server) askLocked(method string) {
	r := &s.renewal
	if !r.other && r.own >= maxOwn {
		if r.held == nil {
			r.held = map[string]bool{}
		}
		r.held[method] = true
		return
	}
	if r.last = time.Now(); len(r.asks) == 0 {
		r.asks, r.first = map[string]bool{}, r.last
	}
	r.asks[method] = true
	if !r.runs {
		r.runs = true
		go s.renew(s.running)
	}
}

// renewAfter is called when rust-analyzer was told of the changes.
func (s *Server) renewAfter(changes []watch.Change) {
	other, texts := false, map[string]string{}
	at := touches{}
	for _, c := range changes {
		other = other || !s.builds.during(at.of(filepath.Join(s.repo.Path(), c.Path)), renewQuiet)
		if base := path.Base(c.Path); base == "Cargo.toml" || base == "Cargo.lock" {
			f, _ := s.repo.Read(c.Path)
			texts[c.Path] = string(f.Kind) + f.Hash
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.caps == nil { // it has read nothing yet
		return
	}
	r, cargo := &s.renewal, false
	r.other = r.other || other
	for rel, is := range texts {
		cargo = cargo || r.texts[rel] != is
		r.texts[rel] = is
	}
	if len(r.asks) > 0 {
		r.last = time.Now() // wait for the end of these too
	}
	if cargo {
		s.askLocked(readAgain)
	}
	if r.other {
		for method := range r.held {
			s.askLocked(method)
		}
	}
	s.stateLocked()
}

// renew asks for what is to be done again, until nothing is.
func (s *Server) renew(ctx context.Context) {
	wake := func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	}
	defer context.AfterFunc(ctx, wake)()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.renewal
	for ctx.Err() == nil {
		for ctx.Err() == nil {
			wait := time.Until(r.last.Add(renewQuiet))
			if wait = min(wait, time.Until(r.first.Add(renewMost))); wait <= 0 {
				break
			}
			s.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			s.mu.Lock()
		}
		if ctx.Err() != nil {
			return // another process may run by now
		}
		asks := maps.Clone(r.asks)
		clear(r.asks)
		if r.own++; r.other {
			r.own = 0
		}
		r.other = false
		clear(r.held)
		if r.built == nil { // from now on, not from when its word on it comes
			r.built = s.builds.begin()
		}
		s.mu.Unlock()
		began := false
		for _, method := range []string{readAgain, buildAgain} {
			if asks[method] && s.call(ctx, method, nil, nil) == nil {
				began = true
			}
		}
		s.mu.Lock()
		if began && r.quiescent && ctx.Err() == nil { // said before it was asked
			short, cancel := context.WithTimeout(ctx, renewBegin)
			stop := context.AfterFunc(short, wake)
			for r.quiescent && short.Err() == nil {
				s.cond.Wait()
			}
			stop()
			cancel()
		}
		for !r.quiescent && ctx.Err() == nil {
			s.cond.Wait()
		}
		if ctx.Err() != nil {
			return
		}
		r.over() // also when it did not begin
		if len(r.asks) == 0 {
			r.runs = false
			s.stateLocked()
			return
		}
	}
}

// macrosToBuild says that m, a message of rust-analyzer, asks for buildAgain.
func macrosToBuild(m string) bool { return strings.Contains(m, macrosChanged) }

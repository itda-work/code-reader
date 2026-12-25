package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/lsp"
)

// stuck holds up the watch of the inbox the first time it tells of something, as a
// disk does that takes long for a listing: the watch cannot end before.
type stuck struct {
	hold  time.Duration
	in    chan struct{} // closed when it is held up
	first sync.Once
}

func (s *stuck) Emit(name string, _ any) {
	if name == EventChangesMoved {
		s.first.Do(func() { close(s.in); time.Sleep(s.hold) })
	}
}

// stickWatch is back when the watch is held up.
func (l *askLab) stickWatch(hold time.Duration) {
	l.t.Helper()
	s := &stuck{hold: hold, in: make(chan struct{})}
	l.SetEmitter(s)
	if err := l.WatchChanges(true); err != nil { // it tells once when it begins after a scan
		l.t.Fatal(err)
	}
	select {
	case <-s.in:
	case <-time.After(10 * time.Second):
		l.t.Fatal("control: the watch is not held up")
	}
}

// The ways out of a folder, or of trust in it.
var leavings = map[string]func(*askLab){
	"folder": func(l *askLab) {
		if _, err := pickAndOpen(l.t, l.Core, realTemp(l.t)); err != nil {
			l.t.Error(err)
		}
	},
	"trust": func(l *askLab) {
		if _, err := l.SetTrust(false); err != nil {
			l.t.Error(err)
		}
	},
	"close": func(l *askLab) { l.Close() },
}

// Whatever way one leaves, and whatever is slow to end: what is asked ends at once,
// no text goes out and no Claude Code starts any more, and what is slow is waited
// for once.
func TestLeavingEndsWhatIsAsked(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	slow := map[string]struct {
		begin       func(*testing.T, *askLab) // before anything is asked
		during      func(*testing.T, *askLab)
		least, most time.Duration // that leaving takes; least is the control: it was waited for
	}{
		"watch": {during: func(t *testing.T, l *askLab) { l.stickWatch(3 * time.Second) }, least: 2 * time.Second, most: 4500 * time.Millisecond},
		"git": {during: func(t *testing.T, l *askLab) {
			token, dir, mark := l.token("b.py"), filepath.Join(l.bin, "slow"), filepath.Join(l.bin, "reading")
			write(t, dir, map[string]string{"git": "#!/bin/sh\ncase \"$*\" in *cat-file*) : > '" + mark + "'; exec /bin/sleep 20;; esac\nexec '" + git + "' \"$@\"\n"}, 0o755)
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			done := make(chan struct{})
			go func() { l.KnownReasons(l.set.ID, "b.py", token, first(1, 2)); close(done) }()
			t.Cleanup(func() { <-done })
			l.until("git is not reading", func() bool { _, err := os.Stat(mark); return err == nil })
		}, most: 2 * time.Second},
		"server": {begin: func(t *testing.T, l *askLab) { l.lateServer() }, least: time.Second, most: 8 * time.Second},
	}
	for what, s := range slow {
		for how, leave := range leavings {
			t.Run(how+", slow "+what, func(t *testing.T) {
				l, row := newLeaveLab(t)
				if s.begin != nil {
					s.begin(t, l)
				}
				got := l.ask(row)
				if s.during != nil {
					s.during(t, l)
				}
				before, t0, left := l.out(), time.Now(), make(chan time.Duration, 1)
				go func() { leave(l); left <- time.Since(t0) }()
				l.ends(got)
				if d := <-left; d < s.least || d > s.most {
					t.Errorf("leaving took %v", d)
				}
				time.Sleep(200 * time.Millisecond)
				if now := l.out(); now != before {
					t.Errorf("sessions and texts: %v before, %v after", before, now)
				}
			})
		}
	}
}

// Trust given again while the end of the last one is still waited for stays.
func TestTrustGivenAgainStays(t *testing.T) {
	l, _ := newLeaveLab(t)
	l.opts.ConfirmTrust = func(q TrustQuestion) (string, error) { return q.Yes, nil }
	l.stickWatch(3 * time.Second)
	back := make(chan error, 1)
	go func() { _, err := l.SetTrust(false); back <- err }()
	l.until("trust is not taken back", func() bool { return !l.trust.Trusted(l.dir) })
	time.Sleep(300 * time.Millisecond) // nobody answers the dialog sooner
	if in, err := l.SetTrust(true); err != nil || !in.Trusted {
		t.Fatalf("%+v %v", in, err)
	}
	select {
	case <-back:
		t.Error("control: nothing was waited for")
	default:
	}
	if err := <-back; err != nil {
		t.Error(err)
	}
	if !l.trust.Trusted(l.dir) {
		t.Error("it was taken back once more")
	}
}

// The parts of a folder end at the same time, and some use another: the conversation
// asks the servers, the reasons read the inbox. What is asked of a part that ends, or
// has ended, comes back without an answer, and starts nothing.
func TestPartsEndUnderEachOther(t *testing.T) {
	for how, leave := range leavings {
		t.Run(how, func(t *testing.T) {
			l, row := newLeaveLab(t)
			l.lateServer()
			m, inbox, set, token := l.manager(), l.inbox, l.set.ID, l.token("a.py")
			rows := []changes.Row{changes.Row(row)}
			// as the conversation asks, but with nobody to call it off
			look := func() chat.Facts {
				return facts(m)(context.Background(), chat.Fact{What: chat.Definition, Path: "a.py", Line: 1})
			}
			read := func() error { _, err := inbox.Asked(context.Background(), set, "a.py", token, rows); return err }
			if err := read(); err != nil {
				t.Fatalf("control: %v", err)
			}
			asked := make(chan chat.Facts, 1)
			go func() { asked <- look() }()
			l.until("the server is not asked", func() bool { return strings.Contains(l.read("late.heard"), "textDocument/definition") })

			stop, reading := make(chan struct{}), make(chan error, 1)
			go func() { // over and over, while all of it ends
				for {
					select {
					case <-stop:
						reading <- nil
						return
					default:
					}
					if err := read(); err != nil && !errors.Is(err, changes.ErrOld) && !errors.Is(err, context.Canceled) && inbox.Why(err) == "" {
						reading <- err
						return
					}
				}
			}()
			leave(l)
			close(stop)
			if err := <-reading; err != nil {
				t.Errorf("the inbox: %v", err)
			}
			select {
			case f := <-asked:
				if f.State != chat.FactsNone || len(f.Places) != 0 {
					t.Errorf("a question under way: %+v", f)
				}
			case <-time.After(time.Second):
				t.Error("a question under way hangs")
			}
			t0 := time.Now()
			if f := look(); f.State != chat.FactsNone || len(f.Places) != 0 {
				t.Errorf("a question afterwards: %+v", f)
			}
			if err := read(); err == nil {
				t.Error("the inbox still answers")
			}
			if d := time.Since(t0); d > time.Second {
				t.Errorf("afterwards it took %v", d)
			}
			if r := m.Running(); len(r) != 0 {
				t.Errorf("started: %v", r)
			}
			if _, st := m.Ensure(lsp.Python); st.State != lsp.StateStopped && st.State != lsp.StateUntrusted {
				t.Errorf("a server can start: %+v", st)
			}
		})
	}
}

// An app that never opened a folder ends, too.
func TestCloseWithoutAFolder(t *testing.T) {
	c := New(Options{DataDir: t.TempDir()})
	c.Close()
	c.Close()
}

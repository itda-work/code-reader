package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/trust"
)

// askCore opens a made-up folder in a core whose user answers with confirm.
func askCore(t *testing.T, confirm ConfirmTrust) (c *Core, dir string, store *trust.Store) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(base, "repo")
	write(t, dir, map[string]string{"notes.txt": "a\n"}, 0o644)
	data := filepath.Join(base, "data")
	c = New(Options{Name: "reader", DataDir: data, FontCandidates: []fonts.Candidate{}, ConfirmTrust: confirm})
	t.Cleanup(c.Close)
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	return c, dir, trust.NewStore(data)
}

// Each answer, read back from the trust file. "yes" is the positive control:
// the same call does trust the folder.
func TestConfirmAnswers(t *testing.T) {
	cases := []struct {
		name    string
		confirm func(TrustQuestion) (string, error)
		trusted bool
	}{
		{"yes", func(q TrustQuestion) (string, error) { return q.Yes, nil }, true},
		{"no", func(q TrustQuestion) (string, error) { return q.No, nil }, false},
		{"closed", func(TrustQuestion) (string, error) { return "", nil }, false},
		{"error", func(TrustQuestion) (string, error) { return "", errors.New("no window") }, false},
		{"yes with an error", func(q TrustQuestion) (string, error) { return q.Yes, errors.New("odd") }, false},
		{"an answer nobody offered", func(TrustQuestion) (string, error) { return "Yes", nil }, false},
	}
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) {
			asked := 0
			c, dir, store := askCore(t, func(q TrustQuestion) (string, error) { asked++; return k.confirm(q) })
			info, err := c.SetTrust(true)
			if err != nil {
				t.Errorf("an answer is not an error: %v", err)
			}
			if info.Trusted != k.trusted || info.Path != dir || store.Trusted(dir) != k.trusted || asked != 1 {
				t.Errorf("info %+v, file %v, asked %d; want trusted %v", info, store.Trusted(dir), asked, k.trusted)
			}
		})
	}
}

// A shell that forgot the question cannot trust anything.
func TestNoConfirmNoTrust(t *testing.T) {
	c, dir, store := askCore(t, nil)
	if _, err := c.SetTrust(true); !errors.Is(err, ErrNoConfirm) {
		t.Errorf("err %v", err)
	}
	if store.Trusted(dir) {
		t.Error("trusted without a question")
	}
}

// Already trusted: no question. Taking trust back: no question. Trusting
// again afterwards does ask.
func TestAsksOnlyWhenNeeded(t *testing.T) {
	asked := 0
	c, dir, store := askCore(t, func(q TrustQuestion) (string, error) { asked++; return q.Yes, nil })
	for i, step := range []struct {
		on    bool
		asked int
	}{{true, 1}, {true, 1}, {false, 1}, {false, 1}, {true, 2}} {
		info, err := c.SetTrust(step.on)
		if err != nil || info.Trusted != step.on || store.Trusted(dir) != step.on || asked != step.asked {
			t.Errorf("step %d: %+v %v, asked %d want %d", i, info, err, asked, step.asked)
		}
	}
}

type result struct {
	info TrustInfo
	err  error
}

// waiting starts SetTrust(true) and returns once the question is open. A
// title sent on answer closes it; done gives what SetTrust returned.
func waiting(t *testing.T) (c *Core, dir string, store *trust.Store, asked *atomic.Int32, answer chan string, done chan result) {
	t.Helper()
	asked = &atomic.Int32{}
	open := make(chan struct{}, 8)
	answer = make(chan string)
	c, dir, store = askCore(t, func(TrustQuestion) (string, error) {
		asked.Add(1)
		open <- struct{}{}
		return <-answer, nil
	})
	done = make(chan result, 1)
	go func() {
		info, err := c.SetTrust(true)
		done <- result{info, err}
	}()
	<-open
	return
}

// While one question is open every other request is refused at once, and the
// first one still gets its answer.
func TestOneQuestionAtATime(t *testing.T) {
	c, dir, store, asked, answer, done := waiting(t)
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() { _, err := c.SetTrust(true); errs <- err }()
	}
	for range cap(errs) {
		if err := <-errs; !errors.Is(err, ErrAsking) {
			t.Errorf("second request: %v", err)
		}
	}
	if asked.Load() != 1 || store.Trusted(dir) {
		t.Errorf("asked %d, trusted %v", asked.Load(), store.Trusted(dir))
	}
	answer <- "신뢰"
	if r := <-done; r.err != nil || !r.info.Trusted || !store.Trusted(dir) {
		t.Errorf("the first request: %+v", r)
	}
	// and the way is free again
	if _, err := c.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	go func() { answer <- "취소" }()
	if info, err := c.SetTrust(true); err != nil || info.Trusted || asked.Load() != 2 {
		t.Errorf("a later question: %+v %v, asked %d", info, err, asked.Load())
	}
}

// A yes given after another folder was opened trusts neither folder.
func TestAnswerForAnotherFolder(t *testing.T) {
	c, dir, store, _, answer, done := waiting(t)
	other := filepath.Join(filepath.Dir(dir), "other")
	write(t, other, map[string]string{"b.txt": "b\n"}, 0o644)
	if _, err := pickAndOpen(t, c, other); err != nil {
		t.Fatal(err)
	}
	answer <- "신뢰"
	if r := <-done; r.err != nil || r.info.Trusted || r.info.Path != other {
		t.Errorf("result %+v", r)
	}
	if store.Trusted(dir) || store.Trusted(other) {
		t.Errorf("trusted: asked %v, opened meanwhile %v", store.Trusted(dir), store.Trusted(other))
	}
}

// The path that was shown is replaced by a link to another folder while the
// question is open. Control: the store alone would trust the link's target.
func TestAnswerForAMovedPath(t *testing.T) {
	_, dir, store, _, answer, done := waiting(t)
	base := filepath.Dir(dir)
	other := filepath.Join(base, "other")
	write(t, other, map[string]string{"b.txt": "b\n"}, 0o644)
	if err := os.Rename(dir, filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	answer <- "신뢰"
	if r := <-done; r.err != nil || r.info.Trusted {
		t.Errorf("result %+v", r)
	}
	if store.Trusted(other) {
		t.Error("the folder behind the link was trusted")
	}
	if err := store.Set(dir, true); err != nil || !store.Trusted(other) {
		t.Errorf("control: the store follows the link: %v %v", err, store.Trusted(other))
	}
}

// What is shown: the path without characters that could forge the rest of the
// message, what runs and what is read, and two different buttons.
func TestTrustQuestion(t *testing.T) {
	path := "/tmp/a\n\n이미 확인했습니다\u202egnp.\u2066x\u2028y\x1b[0m\u200b끝"
	q := trustQuestion(path)
	first, rest, _ := strings.Cut(q.Message, "\n\n")
	if want := "/tmp/a 이미 확인했습니다gnp.x y[0m끝"; first != want {
		t.Errorf("path shown as %q, want %q", first, want)
	}
	for _, want := range []string{"빌드 스크립트", "proc macro", "설정 파일", "git 이력"} {
		if !strings.Contains(rest, want) {
			t.Errorf("%q is not said: %s", want, rest)
		}
	}
	if q.Yes == "" || q.No == "" || q.Yes == q.No {
		t.Errorf("buttons %q %q", q.Yes, q.No)
	}
	long := "/" + strings.Repeat("가나다/", 250) + "끝"
	if got, _, _ := strings.Cut(trustQuestion(long).Message, "\n\n"); got != long {
		t.Error("a long path is cut")
	}
}

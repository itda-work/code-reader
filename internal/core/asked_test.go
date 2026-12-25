package core

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/trust"
)

// askLab is a trusted folder whose files changed since its only commit, with a
// fake Claude Code.
type askLab struct {
	*Core
	t        *testing.T
	dir, bin string
	set      changes.Set
}

func newAskLab(t *testing.T, was, now map[string]string, script map[string]any) *askLab {
	t.Helper()
	base := realTemp(t)
	l := &askLab{t: t, dir: filepath.Join(base, "repo"), bin: filepath.Join(base, "bin")}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(l.bin, "claude"), "../../tools/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b, _ := json.Marshal(script)
	os.WriteFile(filepath.Join(l.bin, "fake.json"), b, 0o600)
	write(t, l.dir, was, 0o644)
	gitInit(t, l.dir)
	for name := range was {
		if _, ok := now[name]; !ok {
			os.Remove(filepath.Join(l.dir, name))
		}
	}
	write(t, l.dir, now, 0o644)
	l.Core = New(Options{DataDir: filepath.Join(base, "data"), Args: []string{l.dir}, FontCandidates: []fonts.Candidate{}, Finder: &lsp.Finder{PathEnv: l.bin, Only: true}})
	t.Cleanup(l.Close)
	if _, err := l.OpenRepo(l.dir); err != nil {
		t.Fatal(err)
	}
	if err := l.trust.Set(l.dir, true); err != nil {
		t.Fatal(err)
	}
	l.scan()
	return l
}

func (l *askLab) scan() {
	l.t.Helper()
	var err error
	if l.set, err = l.Changes(""); err != nil || l.set.State != changes.OK {
		l.t.Fatalf("%+v %v", l.set, err)
	}
}

func (l *askLab) token(path string) string {
	l.t.Helper()
	v, err := l.ChangeText(l.set.ID, path)
	if err != nil {
		l.t.Fatal(err)
	}
	return v.Token
}

func (l *askLab) read(file string) string {
	b, _ := os.ReadFile(filepath.Join(l.bin, file))
	return string(b)
}

func (l *askLab) notice() {
	if _, err := l.SetChatPanel(settings.ChatPanel{ReasonsNoticed: true}); err != nil {
		l.t.Fatal(err)
	}
}

// first is one hunk, the first line on each side that has one, and its comment.
func first(old, new int) []ReasonRow {
	g := changes.ReasonGroup{Hunks: []int{0}, Comments: []changes.LineRange{}}
	if new > 0 {
		g.Comments = append(g.Comments, changes.LineRange{From: 1, To: 1})
	}
	return []ReasonRow{{Hunks: []changes.Hunk{{OldFrom: min(old, 1), OldTo: old, NewFrom: min(new, 1), NewTo: new}}, Groups: []changes.ReasonGroup{g}}}
}

// Test 1: nothing goes out and nothing starts before the user was told what does.
func TestAskReasons(t *testing.T) {
	l := newAskLab(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "// It was too slow.\npackage b\n"}, nil)
	rows := append(first(1, 2), ReasonRow{Hunks: []changes.Hunk{}, Groups: []changes.ReasonGroup{}})
	token := l.token("a.go")
	for i := range 10 {
		if _, err := l.ChangeReasons(l.set.ID, "a.go", token, "", rows[0].Hunks); err != nil {
			t.Fatal(err)
		}
		if k, err := l.KnownReasons(l.set.ID, "a.go", token, rows); err != nil || k.State != changes.OK || len(k.Rows) != 2 || k.Rows[0][0].State != chat.Unasked || k.Rows[0][0].Shown.Comments != 1 || k.Rows[1] == nil {
			t.Fatalf("%d: %+v %v", i, k, err)
		}
		if _, err := l.AskReasons(l.set.ID, "a.go", token, rows); !errors.Is(err, ErrNotNoticed) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if s := l.read("starts.jsonl"); s != "" {
		t.Fatalf("started: %s", s)
	}
	l.notice()
	got, err := l.AskReasons(l.set.ID, "a.go", token, rows)
	if err != nil || got.State != changes.OK || got.Asked != 1 || got.Rows[0][0].Model != "made-up" || got.Rows[0][0].State != chat.Picked || got.Rows[0][0].Quote != "It was too slow." || got.Rows[0][0].At != "1" || got.Rows[0][0].Shown.Comments != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	// control: now it did, and what went has both sides
	if q := l.read("asked.jsonl"); !strings.Contains(q, `-package a\n+// It was too slow.\n+package b`) {
		t.Errorf("control: %s", q)
	}
	n := len(l.read("starts.jsonl"))
	if k, err := l.AskReasons(l.set.ID, "a.go", token, rows); err != nil || k.Asked != 0 || k.Rows[0][0] != got.Rows[0][0] {
		t.Errorf("known, and asked again: %+v %v", k, err)
	}
	l.scan()
	if k, _ := l.KnownReasons(l.set.ID, "a.go", token, rows); k.Rows[0][0] != got.Rows[0][0] {
		t.Errorf("another scan of the same: %+v", k)
	}
	// Test 7, 13
	if k, err := l.KnownReasons(l.set.ID-1, "a.go", token, rows); err != nil || k.State != changes.Old || k.Rows[0][0].State != chat.Unasked {
		t.Errorf("an old list: %+v %v", k, err)
	}
	if k, err := l.AskReasons(l.set.ID, "a.go", "x", rows); err != nil || k.State != changes.Old {
		t.Errorf("another text: %+v %v", k, err)
	}
	if _, err := l.AskReasons(l.set.ID, "b.go", token, rows); !errors.Is(err, changes.ErrNotInSet) {
		t.Errorf("not in the list: %v", err)
	}
	if _, err := l.AskReasons(l.set.ID, "a.go", token, first(1, 9)); !errors.Is(err, changes.ErrBadHunks) {
		t.Errorf("past the end: %v", err)
	}
	edit := func(text string) chat.AskedReason {
		write(t, l.dir, map[string]string{"a.go": text}, 0o644)
		l.scan()
		k, err := l.KnownReasons(l.set.ID, "a.go", l.token("a.go"), first(1, 2))
		if err != nil {
			t.Fatal(err)
		}
		return k.Rows[0][0]
	}
	if r := edit("// It was too slow.\npackage c\n"); r.State != chat.Unasked {
		t.Errorf("the hunk is another: %+v", r)
	}
	if r := edit("// It was too slow.\npackage b\n"); r != got.Rows[0][0] {
		t.Errorf("turned back: %+v", r)
	}
	if len(l.read("starts.jsonl")) != n {
		t.Error("something started")
	}
	// trust taken back, and given again
	if _, err := l.SetTrust(false); err != nil {
		t.Fatal(err)
	}
	if k, err := l.AskReasons(l.set.ID, "a.go", token, rows); err != nil || k.State != changes.Old && k.State != changes.Failed {
		t.Errorf("without trust: %+v %v", k, err)
	}
	l.trust.Set(l.dir, true)
	l.scan()
	if k, _ := l.KnownReasons(l.set.ID, "a.go", l.token("a.go"), rows); k.Rows[0][0].State != chat.Unasked {
		t.Errorf("kept over trust: %+v", k)
	}
}

// Test 2, with a real repository: the file's names, before and now.
func TestSecretsStayWithReasons(t *testing.T) {
	const mark = "KEY=MARK-7f3a"
	l := newAskLab(t, // .env goes, gone/.env is renamed, conf/a.pem is new
		map[string]string{".env": mark + "-1\n", "gone/.env": mark + "-2\n", "gone/plain.txt": mark + "-3\n", "x.go": "package x\n"},
		map[string]string{"moved.txt": mark + "-2\n", "conf/a.pem": mark + "-4\n", "x.go": "// one\npackage x\n", "open.txt": mark + "-5\n"}, nil)
	l.notice()
	names := map[string]string{}
	for _, f := range l.set.Files {
		names[f.Path] = f.OldPath
	}
	closed := 0
	for path, old := range names {
		o, n := 1, 1
		if path == ".env" || strings.HasPrefix(path, "gone/") {
			n = 0
		} else if old == "" && path != "x.go" {
			o = 0
		}
		got, err := l.AskReasons(l.set.ID, path, l.token(path), first(o, n))
		shut := chat.Secret(path) || old != "" && chat.Secret(old)
		if err != nil || (got.Rows[0][0].State == chat.Closed) != shut {
			t.Errorf("%s (was %q): %+v %v", path, old, got, err)
		}
		if shut {
			closed++
		}
		if q := l.read("asked.jsonl"); shut && strings.Contains(q, "file: "+path+`\n`) {
			t.Errorf("%s went out", path)
		}
	}
	if closed != 3 {
		t.Errorf("closed %d of %v", closed, names)
	}
	// control: the same line under an ordinary name does go
	if q := l.read("asked.jsonl"); !strings.Contains(q, mark+"-5") || strings.Contains(q, mark+"-1") || strings.Contains(q, mark+"-2") || strings.Contains(q, mark+"-4") || strings.Contains(q, "fixture@") {
		t.Errorf("control: %s", q)
	}
}

// Test 8: trust taken back and another folder end what is asked, and no process
// is left.
func TestAskReasonsEnds(t *testing.T) {
	for name, end := range map[string]func(*askLab){
		"trust": func(l *askLab) { l.SetTrust(false) },
		"folder": func(l *askLab) {
			if _, err := pickAndOpen(l.t, l.Core, realTemp(l.t)); err != nil {
				l.t.Error(err)
			}
		},
		"stop":  func(l *askLab) { l.StopReasons() },
		"close": func(l *askLab) { l.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := newAskLab(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "// why\npackage b\n"},
				map[string]any{"child": true, "deaf": true, "reasons": []any{map[string]any{"wait": 30000}}})
			l.notice()
			token, got := l.token("a.go"), make(chan AskedReasons, 1)
			go func() {
				r, _ := l.AskReasons(l.set.ID, "a.go", token, first(1, 2))
				got <- r
			}()
			for t0 := time.Now(); !strings.Contains(l.read("asked.jsonl"), "+package b"); time.Sleep(20 * time.Millisecond) {
				if time.Since(t0) > 20*time.Second {
					t.Fatal("control: not asked")
				}
			}
			pid := sessionPid(filepath.Join(l.bin, "starts.jsonl"))
			if len(inGroup(pid)) != 2 {
				t.Fatalf("control: %v", inGroup(pid))
			}
			end(l)
			select {
			case r := <-got:
				if r.Rows[0][0].State == chat.Picked || !r.Stop {
					t.Errorf("%+v", r)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("it goes on")
			}
			if left := inGroup(pid); len(left) != 0 {
				t.Errorf("left: %v", left)
			}
		})
	}
}

// late is a language server that does not leave when it is told to, and answers
// nothing but the greeting. It writes down what it is asked.
const late = `#!/usr/bin/python3
import json, signal, sys, time
signal.signal(signal.SIGTERM, signal.SIG_IGN)
while True:
    n = 0
    while True:
        l = sys.stdin.buffer.readline()
        if not l: time.sleep(60); sys.exit()
        if l.strip() == b"": break
        if l.lower().startswith(b"content-length:"): n = int(l.split(b":")[1])
    m = json.loads(sys.stdin.buffer.read(n))
    with open(sys.argv[0] + ".heard", "a") as f: f.write(m.get("method", "") + "\n")
    if m.get("method") == "initialize":
        b = json.dumps({"jsonrpc": "2.0", "id": m["id"], "result": {"capabilities": {"definitionProvider": True}}}).encode()
        sys.stdout.buffer.write(b"Content-Length: %d\r\n\r\n" % len(b) + b); sys.stdout.buffer.flush()
`

// manyRows is a file with 45 changed lines, each with a comment: three requests.
func manyRows() (was, now string, row ReasonRow) {
	var old, new strings.Builder
	for i := range 45 {
		old.WriteString("a = 1\nkeep = 1\n")
		new.WriteString("a = 2  # why\nkeep = 1\n")
		n := 2*i + 1
		row.Hunks = append(row.Hunks, changes.Hunk{OldFrom: n, OldTo: n, NewFrom: n, NewTo: n})
		row.Groups = append(row.Groups, changes.ReasonGroup{Hunks: []int{i}, Comments: []changes.LineRange{{From: n, To: n}}})
	}
	return old.String(), new.String(), row
}

// newLeaveLab has manyRows in a.py, a second file that changed, and half a second
// for every answer.
func newLeaveLab(t *testing.T) (*askLab, ReasonRow) {
	t.Helper()
	was, now, row := manyRows()
	wait := map[string]any{"wait": 500}
	l := newAskLab(t, map[string]string{"a.py": was, "b.py": "b = 1\n"}, map[string]string{"a.py": now, "b.py": "# why\nb = 2\n"}, map[string]any{"reasons": []any{wait, wait, wait}})
	l.notice()
	return l, row
}

// lateServer has the folder opened again with late for its Python, and waits for it.
func (l *askLab) lateServer() {
	l.t.Helper()
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		l.t.Skip("no /usr/bin/python3")
	}
	write(l.t, l.bin, map[string]string{"late": late}, 0o755)
	file := filepath.Join(l.dataDir, settings.FileName)
	var st map[string]any
	b, _ := os.ReadFile(file)
	json.Unmarshal(b, &st)
	st["languageServers"] = map[string]any{"python": map[string]any{"command": filepath.Join(l.bin, "late"), "args": []string{}}}
	b, _ = json.Marshal(st)
	os.WriteFile(file, b, 0o600)
	if _, err := l.OpenRepo(l.dir); err != nil {
		l.t.Fatal(err)
	}
	l.scan()
	if err := l.WatchFile("a.py", ""); err != nil {
		l.t.Fatal(err)
	}
	l.until("no server", func() bool { return l.manager().Status(lsp.Python).State == lsp.StateUnknown })
}

func (l *askLab) until(not string, there func() bool) {
	l.t.Helper()
	for t0 := time.Now(); !there(); time.Sleep(2 * time.Millisecond) {
		if time.Since(t0) > 20*time.Second {
			l.t.Fatal("control: " + not)
		}
	}
}

// out counts the sessions that were started and the texts that went out for reasons.
func (l *askLab) out() [2]int {
	return [2]int{strings.Count(l.read("starts.jsonl"), "--system-prompt"), strings.Count(l.read("asked.jsonl"), "The material is between")}
}

// ask asks about a.py, and is back when the first text is out.
func (l *askLab) ask(row ReasonRow) <-chan AskedReasons {
	l.t.Helper()
	token, got := l.token("a.py"), make(chan AskedReasons, 1)
	go func() {
		r, _ := l.AskReasons(l.set.ID, "a.py", token, []ReasonRow{row})
		got <- r
	}()
	l.until("not asked", func() bool { return l.out()[1] > 0 })
	return got
}

// ends holds the answer of ask to it that it came at once and picked nothing.
func (l *askLab) ends(got <-chan AskedReasons) {
	l.t.Helper()
	select {
	case r := <-got:
		if !r.Stop && r.State != changes.Old && r.State != changes.Failed || slices.ContainsFunc(r.Rows[0], func(a chat.AskedReason) bool { return a.State == chat.Picked }) {
			l.t.Errorf("%+v", r)
		}
	case <-time.After(time.Second):
		l.t.Error("it goes on")
	}
}

// Trust is taken back while a file of three requests is asked about, and a server
// takes seconds to leave: every door is shut before it is waited for.
func TestTrustClosesBeforeTheServers(t *testing.T) {
	l, row := newLeaveLab(t)
	l.lateServer()
	got := l.ask(row)
	before, t0, back := l.out(), time.Now(), make(chan error, 1)
	go func() { _, err := l.SetTrust(false); back <- err }()
	l.ends(got)
	// while the server is waited for
	if v, err := l.ChangeText(l.set.ID, "a.py"); err != nil || v.State != changes.Untrusted {
		t.Errorf("a text: %+v %v", v.State, err)
	}
	if a, err := l.Definition("a.py", 1, 0); err != nil || len(a.Items) != 0 {
		t.Errorf("the server: %+v %v", a, err)
	}
	if _, err := l.ReadOutside("/usr/lib/x.py"); !errors.Is(err, lsp.ErrNotTrusted) {
		t.Errorf("outside: %v", err)
	}
	select {
	case err := <-back:
		t.Errorf("control: the server was not waited for: %v", err)
	default:
	}
	if err := <-back; err != nil {
		t.Error(err)
	}
	if d := time.Since(t0); d < time.Second {
		t.Errorf("control: the server left after %v", d)
	}
	if now := l.out(); now != before {
		t.Errorf("sessions and texts: %v before, %v after", before, now)
	}
}

// A git that takes its time, while the screen looks for answers: neither another
// folder nor the end of the app waits for it.
func TestLeavingDoesNotWaitForGit(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, leave := range map[string]func(*askLab){
		"folder": func(l *askLab) {
			if _, err := pickAndOpen(l.t, l.Core, realTemp(l.t)); err != nil {
				l.t.Error(err)
			}
		},
		"close": func(l *askLab) { l.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			l := newAskLab(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "// why\npackage b\n"}, nil)
			token, slow, mark := l.token("a.go"), filepath.Join(l.bin, "slow"), filepath.Join(l.bin, "reading")
			write(t, slow, map[string]string{"git": "#!/bin/sh\ncase \"$*\" in *cat-file*) : > '" + mark + "'; exec /bin/sleep 20;; esac\nexec '" + real + "' \"$@\"\n"}, 0o755)
			t.Setenv("PATH", slow+":"+os.Getenv("PATH"))
			done := make(chan struct{})
			go func() { l.KnownReasons(l.set.ID, "a.go", token, first(1, 2)); close(done) }()
			for t0 := time.Now(); ; time.Sleep(5 * time.Millisecond) {
				if _, err := os.Stat(mark); err == nil {
					break
				} else if time.Since(t0) > 10*time.Second {
					t.Fatal("control: git is not reading")
				}
			}
			t0 := time.Now()
			leave(l)
			if d := time.Since(t0); d > 2*time.Second {
				t.Errorf("it took %v", d)
			}
			<-done
		})
	}
}

// A file whose folder made way for a file: its name is of no secret.
func TestReasonsBelowAFile(t *testing.T) {
	l := newAskLab(t, map[string]string{"lib/util.go": "package lib\n", "tool/run": "one\ntwo\nthree\nfour\n"}, map[string]string{"x.go": "package x\n"}, nil)
	for from, text := range map[string]string{"lib": "package other // of its own\n", "tool": "one\ntwo\nthree\nfour\n"} {
		os.Remove(filepath.Join(l.dir, from))
		write(t, l.dir, map[string]string{from: text}, 0o644)
	}
	l.scan()
	seen := map[string]bool{}
	for _, f := range l.set.Files {
		seen[f.OldPath+">"+f.Path] = true
		n := 1
		if f.Kind == changes.Removed {
			n = 0
		}
		o := 1 - n
		k, err := l.KnownReasons(l.set.ID, f.Path, l.token(f.Path), first(o, n))
		if err != nil || k.State != changes.OK || k.Rows[0][0].State != chat.Unasked {
			t.Errorf("%s, was %q: %+v %v", f.Path, f.OldPath, k, err)
		}
	}
	if !seen["tool/run>tool"] || !seen[">lib/util.go"] {
		t.Errorf("control: %v", seen)
	}
}

// When what was asked has ended, the record of trust is gone already: a question
// that begins right then is refused.
func TestTrustIsGoneBeforeTheDoorsClose(t *testing.T) {
	l := newAskLab(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "// why\npackage b\n"},
		map[string]any{"reasons": []any{map[string]any{"wait": 30000}}})
	l.notice()
	token, got := l.token("a.go"), make(chan struct{})
	go func() { l.AskReasons(l.set.ID, "a.go", token, first(1, 2)); close(got) }()
	for t0 := time.Now(); !strings.Contains(l.read("asked.jsonl"), "+package b"); time.Sleep(10 * time.Millisecond) {
		if time.Since(t0) > 20*time.Second {
			t.Fatal("control: not asked")
		}
	}
	// the record is behind a pipe: taking it back waits until somebody writes
	file := filepath.Join(l.dataDir, trust.FileName)
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Rename(file, file+".was"), syscall.Mkfifo(file, 0o600)); err != nil {
		t.Fatal(err)
	}
	back := make(chan error, 1)
	go func() { _, err := l.SetTrust(false); back <- err }()
	select {
	case <-got:
		t.Error("the question has ended, and the folder is still trusted")
	case <-time.After(500 * time.Millisecond):
	}
	if err := os.WriteFile(file, good, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("control: it goes on")
	}
	if err := <-back; err != nil || l.trust.Trusted(l.dir) {
		t.Errorf("control: %v", err)
	}
}

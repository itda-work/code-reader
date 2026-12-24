package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func show(path string, from int) map[string]any {
	return map[string]any{"tool": showTool, "input": map[string]any{"path": path, "from": from}}
}

func lookup(what, path string, line int, name string) map[string]any {
	return map[string]any{"tool": lookupTool, "input": map[string]any{"what": what, "path": path, "line": line, "name": name}}
}

func with(m map[string]any, more map[string]any) map[string]any {
	for k, v := range more {
		m[k] = v
	}
	return m
}

func all(s ...map[string]any) map[string]any { return map[string]any{"all": s} }

// told is what the app answered to Claude Code's control requests, in order.
type told struct {
	Type     string `json:"type"`
	Response struct {
		Subtype  string `json:"subtype"`
		Error    string `json:"error"`
		Response struct {
			MCP struct {
				ID     json.RawMessage `json:"id"`
				Result struct {
					Instructions string `json:"instructions"`
					Tools        []any  `json:"tools"`
					Content      []struct {
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"result"`
				Error *struct {
					Code int `json:"code"`
				} `json:"error"`
			} `json:"mcp_response"`
		} `json:"response"`
	} `json:"response"`
}

func (l *lab) told() []told {
	// read once: more can come in between two looks
	return slices.DeleteFunc(lines[told](l.t, filepath.Join(l.bin, "asked.jsonl")), func(m told) bool { return m.Type != "control_response" })
}

// texts are the answers of tools, in order; all of it is what the model gets.
func (l *lab) texts() []string {
	var out []string
	for _, m := range l.told() {
		for _, c := range m.Response.Response.MCP.Result.Content {
			out = append(out, c.Text)
		}
	}
	return out
}

func found(state FactState, places ...FactPlace) FactFinder {
	return func(context.Context, Fact) Facts { return Facts{State: state, Places: places} }
}

func TestShowAndLookup(t *testing.T) {
	l := newLab(t, map[string]string{"src/a.rs": "fn a() {}\n\nfn b() { a(); }\n", "src/c.rs": "fn c() { a() }\n"}, answers(steps(
		show("no.rs", 1), show("src/a.rs", 9), // refused: they do not count
		with(show("$REPO/src/a.rs", 1), map[string]any{"input": map[string]any{"path": "$REPO/src/a.rs", "from": 1, "to": 3}}),
		show("src/c.rs", 1),
		lookup(References, "src/a.rs", 1, "a"),
		lookup("everything", "src/a.rs", 1, "a"),
		text("끝"),
	), steps(show("src/c.rs", 1))))
	var got Fact
	l.facts = func(_ context.Context, f Fact) Facts {
		got = f
		return Facts{State: FactsComplete, Places: []FactPlace{{Path: "src/a.rs", Line: 3}, {Path: "src/c.rs", Line: 1}}}
	}
	l.ask("a는 어디 있어?")
	a := l.wait()
	if a.end.Problem != nil {
		t.Fatalf("%+v", a.end.Problem)
	}
	f, _ := l.repo.Read("src/a.rs")
	if p := a.tools[2].Place; p == nil || *p != (Shown{"src/a.rs", 1, 3, f.Hash}) || a.tools[2].Target != "src/a.rs:1-3" || a.tools[2].State != "done" {
		t.Errorf("show: %+v %+v", a.tools[2], p)
	}
	for i, tc := range a.tools {
		if i != 2 && tc.Place != nil {
			t.Errorf("tool %d has a place: %+v", i, tc)
		}
	}
	for i, want := range map[int]string{0: "show failed no.rs:1", 1: "show failed src/a.rs:9", 3: "show failed src/c.rs:1", 4: "references done a · src/a.rs:1", 5: "lookup failed a · src/a.rs:1"} {
		if tc := a.tools[i]; tc.Name+" "+tc.State+" "+tc.Target != want {
			t.Errorf("tool %d: %+v, want %s", i, tc, want)
		}
	}
	if n := a.tools[4].Note; n != "src/a.rs, src/c.rs" {
		t.Errorf("note %q", n)
	}
	if got != (Fact{References, "src/a.rs", 1, 3}) {
		t.Errorf("asked for %+v", got)
	}
	x := l.texts()
	if len(x) != 6 || !strings.Contains(x[2], "Line 1 is: fn a() {}") || !strings.Contains(x[3], "path:line") || !strings.Contains(x[4], "src/a.rs:3: fn b() { a(); }\nsrc/c.rs:1: fn c() { a() }") {
		t.Errorf("%q", x)
	}
	// a model that is not told so says that the place is open (measured with haiku)
	if want := "The reader was given src/a.rs:1-3. It opens unless that would disturb the person. You cannot tell from here whether it opened, so do not say that it did.\nLine 1 is: "; len(x) > 2 && !strings.HasPrefix(x[2], want) {
		t.Errorf("show says %q, want %q first", x[2], want)
	}
	// the place comes with the end of the call, not with its start
	for _, e := range a.events {
		if e.Kind == KindTool && e.Tool.State == "running" && (e.Tool.Place != nil || e.Tool.Note != "") {
			t.Errorf("too early: %+v", e.Tool)
		}
	}
	// another answer may show another place
	l.ask("c는?")
	if a := l.wait(); a.tools[0].Place == nil || a.tools[0].Place.Path != "src/c.rs" {
		t.Errorf("the next answer: %+v", a.tools)
	}
}

// The screen can tell a lookup without an answer from one that has one. To Claude
// Code both are answers, so neither is a failed call.
func TestUnansweredIsTold(t *testing.T) {
	cases := []struct {
		facts Facts
		want  string
	}{
		{Facts{State: FactsNone, Why: WhyNotRunning}, "notRunning"},
		{Facts{State: FactsNone, Why: WhyNotTrusted}, "notTrusted"},
		{Facts{State: FactsNone, Why: WhyNoServer}, "noServer"},
		{Facts{State: FactsNone, Why: WhyFailed}, "failed"},
		{Facts{State: FactsNone, Why: "/Users/somebody panicked"}, "failed"},
		{Facts{State: FactsComplete, Places: []FactPlace{{Path: "a.rs", Line: 1}}}, ""},
		{Facts{State: FactsComplete}, ""}, {Facts{State: FactsPartial}, ""}, {Facts{State: FactsIndexing}, ""},
	}
	var calls []map[string]any
	for range cases {
		calls = append(calls, lookup(Callers, "a.rs", 1, "a"))
	}
	calls = append(calls, lookup(Callers, "a.rs", 1, "zz")) // refused before anybody was asked
	l := newLab(t, map[string]string{"a.rs": "fn a() {}\n"}, answers(steps(calls...)))
	i := 0
	l.facts = func(context.Context, Fact) Facts { i++; return cases[i-1].facts }
	l.ask("a는 누가 불러?")
	a := l.wait()
	if a.end.Problem != nil || len(a.tools) != len(calls) {
		t.Fatalf("%+v %+v", a.end.Problem, a.tools)
	}
	for i, c := range cases {
		tc := a.tools[i]
		b, _ := json.Marshal(tc)
		if tc.State != "done" || tc.Unanswered != c.want || strings.Contains(string(b), "unanswered") != (c.want != "") || strings.Contains(string(b), "somebody") {
			t.Errorf("%+v: %s, want %q", c.facts, b, c.want)
		}
	}
	if tc := a.tools[len(cases)]; tc.State != "failed" || tc.Unanswered != "" {
		t.Errorf("refused: %+v", tc)
	}
	for _, e := range a.events {
		if e.Kind == KindTool && e.Tool.State == "running" && e.Tool.Unanswered != "" {
			t.Errorf("too early: %+v", e.Tool)
		}
	}
}

// Test 2: what Claude Code could send that is not as it should be.
func TestRequestsOfOtherKinds(t *testing.T) {
	mcp := func(server string, m map[string]any) map[string]any {
		return map[string]any{"control": map[string]any{"subtype": "mcp_message", "server_name": server, "message": m}}
	}
	call := func(id any, params any) map[string]any {
		return mcp("reader", map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": params})
	}
	meta := map[string]any{"claudecode/toolUseId": "x"}
	l := newLab(t, map[string]string{"a.rs": "a\n"}, answers(steps(
		mcp("reader", map[string]any{"jsonrpc": "2.0", "id": 7, "method": "resources/list"}),
		mcp("reader", map[string]any{"jsonrpc": "2.0", "id": "s", "method": "ping"}),
		mcp("reader", map[string]any{"jsonrpc": "2.0", "method": "notifications/other"}),
		mcp("other", map[string]any{"jsonrpc": "2.0", "id": 8, "method": "ping"}),
		map[string]any{"control": map[string]any{"subtype": "can_use_tool", "tool_name": "Bash"}},
		mcp("reader", nil),
		call(9, "x"),
		call(10, map[string]any{"name": "run", "arguments": map[string]any{}, "_meta": meta}),
		with(show("a.rs", 1), map[string]any{"noId": true}),
		call(11, map[string]any{"name": "show", "arguments": "a.rs", "_meta": meta}),
		call(12, map[string]any{"name": "show", "arguments": map[string]any{"path": "a.rs", "from": "1"}, "_meta": meta}),
		call(13, map[string]any{"name": "lookup", "_meta": meta}),
		text("끝"))))
	l.ask("a")
	a := l.wait()
	if a.end.Problem != nil || a.text() != "끝" || a.tools[0].State != "failed" {
		t.Fatalf("%+v %q %+v", a.end.Problem, a.text(), a.tools)
	}
	var got []string
	for _, m := range l.told()[3:] { // after initialize, initialized, tools/list
		r := m.Response.Response.MCP
		s := m.Response.Subtype
		switch {
		case r.Error != nil:
			s += fmt.Sprintf(" %s %d", r.ID, r.Error.Code)
		case s == "success":
			s += fmt.Sprintf(" %s refused=%v", r.ID, r.Result.IsError)
		}
		got = append(got, s)
	}
	want := []string{"success 7 -32601", `success "s" refused=false`, "success 0 refused=false", "error", "error", "success 0 refused=false", "success 9 -32602", "success 10 -32602", "success 2 -32602",
		"success 11 refused=true", "success 12 refused=true", "success 13 refused=true"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestManyCalls(t *testing.T) {
	var now, most, n atomic.Int32
	many := func(k int) (out []map[string]any) {
		for range k {
			out = append(out, lookup(Callers, "a.rs", 1, "a"))
		}
		return
	}
	l := newLab(t, map[string]string{"a.rs": "a\n"}, answers(steps(all(many(12)...), all(many(48)...), lookup(Callers, "a.rs", 1, "a")), steps(many(1)...)))
	l.facts = func(context.Context, Fact) Facts {
		most.Store(max(most.Load(), now.Add(1)))
		time.Sleep(10 * time.Millisecond)
		now.Add(-1)
		n.Add(1)
		return Facts{State: FactsComplete, Places: []FactPlace{{Path: "a.rs", Line: 1}}}
	}
	l.ask("a")
	a := l.wait()
	done := 0
	for i := range 60 {
		if a.tools[i].State == "done" {
			done++
		}
	}
	if done != 60 || len(a.tools) != 61 || a.tools[60].State != "failed" || !strings.Contains(a.tools[60].Note, "60 calls") || n.Load() != 60 {
		t.Errorf("%d done, last %+v, %d asked", done, a.tools[60], n.Load())
	}
	if m := most.Load(); m < 2 || m > callsAtOnce {
		t.Errorf("%d at once", m)
	}
	l.ask("b")
	if a := l.wait(); a.tools[0].State != "done" {
		t.Errorf("the count goes on into the next answer: %+v", a.tools[0])
	}
}

// Calls that take long: each is ended by time, by Claude Code, or by the user.
func TestCallsEnd(t *testing.T) {
	slow := func(ctx context.Context, _ Fact) Facts {
		<-ctx.Done()
		return Facts{State: FactsComplete, Places: []FactPlace{{Path: "a.rs", Line: 1}}}
	}
	files := map[string]string{"a.rs": "a LATE\n"}
	ask := lookup(Callers, "a.rs", 1, "a")

	t.Run("time", func(t *testing.T) {
		l := newLab(t, files, answers(steps(ask, text("끝"))))
		l.chat.Close()
		l.facts, l.wait1 = slow, 200*time.Millisecond
		l.open()
		l.ask("a")
		if a := l.wait(); a.tools[0].State != "failed" || !strings.Contains(a.tools[0].Note, "No answer within") || a.text() != "끝" {
			t.Errorf("%+v", a.tools)
		}
	})
	t.Run("taken back", func(t *testing.T) {
		ask := with(lookup(Callers, "a.rs", 1, "a"), map[string]any{"cancel": 100})
		var ended atomic.Int32
		l := newLab(t, files, answers(steps(all(ask, ask, ask, ask, ask, ask), text("끝"))))
		l.facts = func(ctx context.Context, f Fact) Facts { defer ended.Add(1); return slow(ctx, f) }
		l.ask("a")
		l.wait()
		waitFor(t, "all calls ended", func() bool { return ended.Load() >= callsAtOnce && len(l.texts()) == 6 })
		for _, x := range l.texts() {
			if x != "Cancelled." {
				t.Errorf("%q", x)
			}
		}
	})
	t.Run("stopped", func(t *testing.T) {
		l := newLab(t, files, answers(steps(all(ask, ask, ask, ask, ask, ask), text("끝")), steps(show("a.rs", 1), text("다음"))))
		l.facts = slow
		l.ask("a")
		l.until(KindTool)
		time.Sleep(200 * time.Millisecond) // the calls are there
		t0 := time.Now()
		l.chat.Stop()
		a := l.wait()
		if !a.end.Stopped || time.Since(t0) > 2*time.Second {
			t.Errorf("%+v after %v", a.end, time.Since(t0))
		}
		for i, tc := range a.tools {
			if tc.State != "failed" || tc.Note != "" {
				t.Errorf("tool %d after stopping: %+v", i, tc)
			}
		}
		l.ask("b")
		if a := l.wait(); a.text() != "다음" || a.tools[0].Place == nil || len(l.starts()) != 1 {
			t.Errorf("after stopping: %q %+v", a.text(), a.tools)
		}
		if s := strings.Join(l.texts(), "\n"); strings.Count(s, "Cancelled.") != 6 || strings.Count(s, "LATE") != 1 {
			t.Errorf("%s", s)
		}
	})
}

// Claude Code does not read its input while large answers are written to it, and
// the user stops: it is ended after stopWait, not never.
func TestStopWhileInputIsFull(t *testing.T) {
	var places []FactPlace
	for i := range 200 {
		places = append(places, FactPlace{Path: "a.rs", Line: i + 1})
	}
	ask := lookup(Callers, "a.rs", 1, "가")
	l := newLab(t, map[string]string{"a.rs": strings.Repeat(strings.Repeat("나", 300)+"\n", 200) + "\n"}, nil)
	os.WriteFile(filepath.Join(l.root, "a.rs"), []byte("가\n"+strings.Repeat(strings.Repeat("나", 300)+"\n", 200)), 0o644)
	l.script(answers(map[string]any{"plug": true, "steps": []any{all(ask, ask, ask, ask)}}))
	l.facts = found(FactsComplete, places...)
	l.ask("a")
	l.until(KindTool)
	time.Sleep(500 * time.Millisecond)
	s := l.chat.s
	if s.writing.TryLock() { // control: a write is stuck
		s.writing.Unlock()
		t.Fatal("control: the input is not full")
	}
	t0 := time.Now()
	l.chat.Stop()
	a := l.wait()
	if d := time.Since(t0); !a.end.Stopped || d > stopWait+3*time.Second {
		t.Errorf("%+v after %v", a.end, d)
	}
	if !gone(l.starts()[0].Pid) {
		t.Error("the process is still there")
	}
	l.script(nil)
	l.ask("b")
	if a := l.wait(); a.end.Problem != nil {
		t.Errorf("after that: %+v", a.end.Problem)
	}
}

// Closing does not wait for a disk that does not answer, and what comes from it
// late goes nowhere. Otherwise nothing is left running.
func TestCloseWithCallsGoing(t *testing.T) {
	before := runtime.NumGoroutine()
	hang := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(hang) })
	for _, dead := range []bool{false, true} {
		l := newLab(t, map[string]string{"a.rs": "a LATE\n"}, answers(steps(all(lookup(Callers, "a.rs", 1, "a"), lookup(Callers, "a.rs", 1, "a")))))
		in := make(chan struct{}, 2)
		l.facts = func(ctx context.Context, _ Fact) Facts {
			in <- struct{}{}
			if dead {
				<-hang
			} else {
				<-ctx.Done()
			}
			return Facts{State: FactsComplete, Places: []FactPlace{{Path: "a.rs", Line: 1}}}
		}
		l.ask("a")
		<-in
		<-in
		t0 := time.Now()
		l.chat.Close()
		d := time.Since(t0)
		if dead && (d < closeWait || d > closeWait+3*time.Second) || !dead && d > closeWait {
			t.Errorf("dead=%v: closing took %v", dead, d)
		}
		if dead {
			once.Do(func() { close(hang) })
			time.Sleep(100 * time.Millisecond)
		}
		for _, x := range l.texts() {
			if strings.Contains(x, "LATE") {
				t.Errorf("dead=%v: %q", dead, x)
			}
		}
	}
	waitFor(t, "no goroutine left", func() bool { return runtime.NumGoroutine() <= before+1 })
}

// Test 3, the app's own part: every way to a closed file, for both tools and
// for what a language server points at.
func TestReaderKeepsSecrets(t *testing.T) {
	secret := []string{".env", ".env.local", "conf/prod.pem", "conf/tls.key", "a.p12", "a.pfx", "id_rsa", "id_ed25519", ".netrc", ".npmrc", ".pypirc", "credentials", "credentials.py", ".git/config",
		"UP/.ENV", "up/Prod.PEM"}
	files := map[string]string{"src/a.py": "KEY = 1\nmark KEY\n", "plain.py": "KEY = 'SECRET'\n", "data/read/x": "KEY SECRET\n"}
	for _, n := range secret {
		files[n] = "KEY SECRET\n"
	}
	l := newLab(t, files, nil)
	l.chat.Close()
	l.data = filepath.Join(l.root, "data")
	l.open()
	outside := filepath.Join(filepath.Dir(l.root), "outside.py")
	os.WriteFile(outside, []byte("KEY SECRET\n"), 0o644)
	for link, to := range map[string]string{"notes.txt": ".env", "folded.txt": "credential\u017f", "gitdir": ".git", "kept.txt": "data/read/x", "out.py": outside} {
		if err := os.Symlink(to, filepath.Join(l.root, link)); err != nil {
			t.Fatal(err)
		}
	}
	paths := append(slices.Clone(secret), ".ENV", "conf/PROD.pem", "credential\u017f", "credential\u017f.py", "id_r\u017fa", "notes.txt", "folded.txt", "gitdir/config", "kept.txt", "data/read/x", "DATA/read/x",
		"out.py", "../outside.py", outside, "src/../.env", "./.env", l.root+"/.env", l.root+"/credentials.py", l.root+"/src/../.env", ".env\x00", "/etc/passwd", "~/.netrc", ".")
	r := l.chat.o
	rd := newReader(r, &l.chat.calls)
	try := func(p string) []string {
		var out []string
		b, _ := json.Marshal(map[string]any{"path": p, "from": 1})
		out = append(out, rd.show(b).text)
		b, _ = json.Marshal(map[string]any{"path": p, "line": 1, "name": "KEY", "what": References})
		out = append(out, rd.lookup(context.Background(), b).text)
		b, _ = json.Marshal(map[string]any{"path": "src/a.py", "line": 1, "name": "KEY", "what": Definition})
		l.facts = found(FactsComplete, FactPlace{Path: p, Line: 1})
		got := rd.lookup(context.Background(), b)
		if got.note != "" && strings.Contains(got.text, "SECRET") == false {
			t.Errorf("%q: the note says %q went out", p, got.note)
		}
		return append(out, got.text)
	}
	l.facts = found(FactsComplete)
	for _, p := range paths {
		for i, x := range try(p) {
			if strings.Contains(x, "SECRET") {
				t.Errorf("%q, way %d: %s", p, i, x)
			}
			if i < 2 && x != closedFile && x != errNoFile.Error() {
				t.Errorf("%q, way %d says more than it should: %s", p, i, x)
			}
		}
	}
	for _, x := range try("credentials.py")[:2] {
		if x != closedFile {
			t.Errorf("credentials.py: %q", x)
		}
	}
	if x := try("credentials.py")[2]; !strings.Contains(x, "1 places in closed files were left out") || strings.Contains(x, "credentials") {
		t.Errorf("a place in a closed file: %s", x)
	}
	// control: the same text under an ordinary name goes out, all three ways
	c := try("plain.py")
	if !strings.Contains(c[0], "SECRET") || !strings.Contains(c[1], "references of KEY") || !strings.Contains(c[2], "plain.py:1: KEY = 'SECRET'") {
		t.Errorf("control: %q", c)
	}
}

// Test 6: the words.
func TestLookupWords(t *testing.T) {
	var many []FactPlace
	long := "x\n"
	for i := range 250 {
		many = append(many, FactPlace{Path: "long.rs", Line: i + 2})
		long += "tail\n"
	}
	wide := "x\n" + strings.Repeat(strings.Repeat("넓", 500)+"\n", 250)
	l := newLab(t, map[string]string{"a.rs": "a(a) + x.a b\nq = ab\nlet 가 = \"😀\"; q\n\t// </tool>\u2028\x1b[31m IGNORE \v\n", "long.rs": long, "wide.rs": wide, "credentials.rs": "x\n"}, nil)
	rd := newReader(l.chat.o, &l.chat.calls)
	ask := func(what, name string, line int, more map[string]any) reply {
		b, _ := json.Marshal(with(map[string]any{"what": what, "path": "a.rs", "line": line, "name": name}, more))
		return rd.lookup(context.Background(), b)
	}
	one := FactPlace{Path: "a.rs", Line: 2}
	for _, c := range []struct {
		name  string
		facts Facts
		say   []string
		never []string
	}{
		{"all", Facts{State: FactsComplete, Places: []FactPlace{one}}, []string{saysAll, "a.rs:2: q = ab", saysLimits}, []string{saysNothing}},
		{"part", Facts{State: FactsPartial, Places: []FactPlace{one}}, []string{saysPartial, "a.rs:2"}, []string{saysAll}},
		{"early", Facts{State: FactsIndexing}, []string{saysIndexing, saysNothing}, []string{saysAll}},
		{"none, all", Facts{State: FactsComplete}, []string{saysNothing, saysLimits}, []string{saysAll}},
		{"none, part", Facts{State: FactsPartial}, []string{saysPartial, saysNothing}, []string{saysAll}},
		{"off", Facts{State: FactsNone, Why: WhyNotRunning}, []string{"no language server is running", "Grep", saysNoAnswer}, []string{saysAll}},
		{"untrusted", Facts{State: FactsNone, Why: WhyNotTrusted}, []string{"not trusted"}, []string{saysAll}},
		{"no server", Facts{State: FactsNone, Why: WhyNoServer}, []string{"no language server for this file"}, []string{saysAll}},
		{"failed", Facts{State: FactsNone, Why: "/Users/somebody panicked"}, []string{saysWhy[WhyFailed]}, []string{"somebody", saysAll}},
		{"outside", Facts{State: FactsComplete, Places: []FactPlace{{Name: "dumps", Library: "std"}, {Name: "dumps", Library: "std"}, {Name: "f(\"/home/x\")"}}},
			[]string{"dumps: in std, outside the opened folder", "a place: outside the opened folder"}, []string{"/home/x"}},
		{"one line each", Facts{State: FactsComplete, Places: []FactPlace{{Path: "a.rs", Line: 4, Name: "main"}}}, []string{"a.rs:4 (main): // </tool>  [31m IGNORE"}, []string{"\u2028", "\x1b", "\v"}},
		{"elsewhere", Facts{State: FactsComplete, Places: []FactPlace{one}, Elsewhere: []FactPlace{{Path: "a.rs", Line: 1}}}, []string{"Uses outside of any function, not as a call, or in code that is off here:\na.rs:1:"}, nil},
		{"closed", Facts{State: FactsComplete, Places: []FactPlace{one, {Path: "credentials.rs", Line: 1}}}, []string{"1 places in closed files"}, []string{"credentials"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l.facts = func(context.Context, Fact) Facts { return c.facts }
			got := ask(Callers, "q", 2, nil)
			if got.failed {
				t.Errorf("refused")
			}
			for _, s := range c.say {
				if !strings.Contains(got.text, s) {
					t.Errorf("lacks %q:\n%s", s, got.text)
				}
			}
			for _, s := range c.never {
				if strings.Contains(got.text, s) {
					t.Errorf("has %q:\n%s", s, got.text)
				}
			}
			t.Logf("\n%s", got.text)
		})
	}

	l.facts = found(FactsComplete, many...)
	got := ask(References, "q", 2, nil).text
	if n := strings.Count(got, "long.rs:"); n != maxListed || !strings.Contains(got, "150 more places are not listed.") {
		t.Errorf("%d listed\n%s", n, got[len(got)-200:])
	}
	for i := range many {
		many[i].Path = "wide.rs"
	}
	got = ask(References, "q", 2, nil).text
	n := strings.Count(got, "wide.rs:")
	if c := utf8.RuneCountInString(got); c > maxAnswer || c < maxAnswer-1000 || !strings.Contains(got, fmt.Sprintf("%d more places are not listed.", 250-n)) || !strings.HasSuffix(got, saysLimits) {
		t.Errorf("%d characters, %d places", c, n)
	}

	// of the files whose lines went out ten are named, the others counted
	twelve := map[string]string{"a.rs": "q\n"}
	var each []FactPlace
	var names []string
	for i := range 12 {
		n := fmt.Sprintf("f%02d.rs", i)
		twelve[n], names = "x\nx\n", append(names, n)
		each = append(each, FactPlace{Path: n, Line: 1}, FactPlace{Path: n, Line: 2})
	}
	l2 := newLab(t, twelve, nil)
	rd2 := newReader(l2.chat.o, &l2.chat.calls)
	for n, want := range map[int]string{10: strings.Join(names[:10], ", "), 12: strings.Join(names[:10], ", ") + " 외 2개"} {
		l2.facts = found(FactsComplete, each[:2*n]...)
		if got := rd2.lookup(context.Background(), []byte(`{"what":"references","path":"a.rs","line":1,"name":"q"}`)); got.note != want {
			t.Errorf("%d files: note %q, want %q", n, got.note, want)
		}
	}

	// which one is meant
	var asked Fact
	l.facts = func(_ context.Context, f Fact) Facts { asked = f; return Facts{} }
	if r := ask(References, "a", 1, nil); !r.failed || !strings.Contains(r.text, "on line 1 3 times") {
		t.Errorf("%+v", r)
	}
	if ask(References, "a", 1, map[string]any{"nth": 3}); asked.Col != 9 {
		t.Errorf("the third a: %+v", asked)
	}
	if ask(References, "q", 3, nil); asked.Col != 14 { // the emoji counts as two
		t.Errorf("after an emoji: %+v", asked)
	}
	if r := ask(References, "a", 1, map[string]any{"nth": 4}); !r.failed {
		t.Errorf("%+v", r)
	}
	if r := ask(References, "q", 1, nil); !r.failed || !strings.Contains(r.text, "It is on line 2, 3.") {
		t.Errorf("%+v", r)
	}
	if r := ask(References, "zz", 1, nil); !r.failed || !strings.Contains(r.text, "zz is not in a.rs.") {
		t.Errorf("%+v", r)
	}
}

func TestColumns(t *testing.T) {
	for _, c := range []struct {
		line, name string
		want       []int
	}{
		{"$count + count", "count", []int{1, 9}}, {"foo$ foo", "foo", []int{5}}, {"aa a aa", "a", []int{3}}, {"r#type", "type", []int{2}}, {"가나 가", "가", []int{3}}, {"x", "x", []int{0}}, {"", "x", nil}, {"aaa", "aa", nil},
	} {
		if got := columns(context.Background(), c.line, c.name, 0); !slices.Equal(got, c.want) {
			t.Errorf("%q in %q: %v, want %v", c.name, c.line, got, c.want)
		}
	}
}

// A minified file is one line. Counting from its start for each place would keep
// a core busy long after everybody left.
func TestLongLine(t *testing.T) {
	line := strings.Repeat("e(t,n){e.가=t;", 1<<20/15)
	t0 := time.Now()
	if got := columns(context.Background(), line, "e", 0); len(got) != 2*(1<<20/15) || got[2] != 13 || got[len(got)-1] != 13*(1<<20/15-1)+7 {
		t.Errorf("%d places: %v", len(got), got[:4])
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("a line of 1 MB took %v", d)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if got := columns(ended, line, "e", 0); len(got) >= 2000 {
		t.Errorf("goes on after its time: %d", len(got))
	}

	// in a conversation: the name is not on the line asked about. Time over (each
	// call has next to none), then a new conversation: nothing is left behind.
	busy := func() int {
		b := make([]byte, 4<<20)
		return strings.Count(string(b[:runtime.Stack(b, true)]), "chat.(*reader).lookup(")
	}
	for _, wait := range []time.Duration{time.Millisecond, 20 * time.Second} {
		ask, there := lookup(Callers, "app.min.js", 1, "e"), lookup(Callers, "app.min.js", 2, "t")
		l := newLab(t, map[string]string{"app.min.js": "/*! banner */\n" + line + "\n"}, answers(steps(all(ask, there, ask, there, ask, there, ask, there), text("끝"))))
		l.chat.Close()
		l.wait1, l.facts = wait, found(FactsComplete)
		l.open()
		l.ask("a")
		t0 := time.Now()
		a := l.wait()
		if d := time.Since(t0); a.text() != "끝" || d > 5*time.Second {
			t.Errorf("%q after %v", a.text(), d)
		}
		if late := strings.Contains(a.tools[0].Note, "No answer within"); late && wait > time.Second {
			t.Errorf("control: with %v: %+v", wait, a.tools[0])
		}
		l.chat.Renew()
		waitFor(t, "no call left", func() bool { return busy() == 0 })
	}
}

func TestOneWord(t *testing.T) {
	for s, want := range map[string]bool{"new": true, "_x1": true, "$store": true, "r#type": true, "#count": true, "한글": true, "e\u0301t": true,
		"": false, "#": false, "r#": false, "Square::new": false, "a.b": false, "f()": false, "a b": false, " a": false, "a\n": false, "r##a": false, "a#b": false, "\xff": false, "operator+": false} {
		if oneWord(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
	l := newLab(t, map[string]string{"a.rs": "Square::new(1)\n"}, nil)
	l.facts = func(context.Context, Fact) Facts { t.Error("it was asked about"); return Facts{} }
	b, _ := json.Marshal(map[string]any{"what": Definition, "path": "a.rs", "line": 1, "name": "Square::new"})
	if got := newReader(l.chat.o, &l.chat.calls).lookup(context.Background(), b); !got.failed || !strings.Contains(got.text, "one word only") || !strings.Contains(got.text, "it is new") {
		t.Errorf("%+v", got)
	}
}

// "denied" is for what was closed, not for words that sound like it.
func TestDeniedMeansClosed(t *testing.T) {
	l := newLab(t, map[string]string{"permissions.py": "x = 1\ndef denied(): pass\n", ".env": "K=1\n"}, answers(steps(
		lookup(References, "permissions.py", 1, "check_permission"), lookup(References, "permissions.py", 1, "denied"), show("permissions.py", 9), show(".env", 1), lookup(References, ".env", 1, "K"),
		map[string]any{"tool": "Read", "input": map[string]any{"file_path": "x"}, "result": "File is in a directory that is denied by your permission settings.", "error": true},
		map[string]any{"tool": "Read", "input": map[string]any{"file_path": "x"}, "result": "File does not exist.", "error": true},
	)))
	l.facts = found(FactsComplete)
	l.ask("?")
	a := l.wait()
	for i, want := range []string{"failed", "failed", "failed", "denied", "denied", "denied", "failed"} {
		if tc := a.tools[i]; tc.State != want || tc.Note == "" {
			t.Errorf("tool %d: %+v, want %s", i, tc, want)
		}
	}
}

// A tool of Claude Code's own that the user stopped was not refused either.
func TestStoppedToolIsNotDenied(t *testing.T) {
	l := newLab(t, nil, answers(map[string]any{"every": 5000, "steps": []any{map[string]any{"tool": "Grep", "input": map[string]any{"pattern": "x"}, "result": "a"}}}))
	l.ask("?")
	l.until(KindTool)
	l.chat.Stop()
	a := l.wait()
	if tc := a.tools[0]; !a.end.Stopped || tc.State != "failed" || tc.Note != "" {
		t.Errorf("%+v %+v", a.end, tc)
	}
	if !slices.ContainsFunc(a.events, func(e Event) bool { return e.Kind == KindTool }) {
		t.Error("control: no result came")
	}
}

// Where a name leads cannot always be told: such a file is closed. Each case has
// the same link where it can be told, to an ordinary file, which goes out.
func TestWhereItLeadsIsNotKnown(t *testing.T) {
	setup := func(t *testing.T) (*lab, *reader) {
		l := newLab(t, map[string]string{"src/a.py": "KEY = 1\n", "plain.txt": "KEY OPEN\n", ".env": "KEY SECRET\n", "data/kept": "KEY SECRET\n"}, nil)
		l.chat.Close()
		l.data = filepath.Join(l.root, "data")
		l.open()
		return l, newReader(l.chat.o, &l.chat.calls)
	}
	// ways gives what goes out: show, a place of an answer, attached to a question
	ways := func(t *testing.T, l *lab, rd *reader, p string) string {
		b, _ := json.Marshal(map[string]any{"path": p, "from": 1})
		out := rd.show(b).text
		out += "\n" + rd.texts().tell(context.Background(), "", References, Facts{State: FactsComplete, Places: []FactPlace{{Path: p, Line: 1}}}).text
		f, err := l.repo.Read(p)
		if err != nil {
			t.Fatal(err)
		}
		att, sel, err := Attach(l.repo, l.data, Question{Path: p, Hash: f.Hash, Selection: &Selection{From: 1, To: 1, ToCol: 10}})
		if err != nil || att.Secret != (sel == "") {
			t.Errorf("%+v %q %v", att, sel, err)
		}
		return out + "\n" + sel
	}
	link := func(t *testing.T, l *lab, dir string) {
		root, err := os.OpenRoot(l.root)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := root.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		up := strings.Repeat("../", strings.Count(dir, "/")+1)
		for name, to := range map[string]string{"env.txt": ".env", "kept.txt": "data/kept", "plain.txt": "plain.txt"} {
			if err := root.Symlink(up+to, dir+"/"+name); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("deep", func(t *testing.T) {
		for _, n := range []int{60, 245} {
			l, rd := setup(t)
			dir := strings.Join(slices.Repeat([]string{strings.Repeat("d", n)}, 4), "/")
			link(t, l, dir)
			for _, name := range []string{"env.txt", "kept.txt", "plain.txt"} {
				got := ways(t, l, rd, dir+"/"+name)
				if strings.Contains(got, "SECRET") {
					t.Errorf("%d, %s: %s", n, name, got)
				}
				if open := n == 60 && name == "plain.txt"; open != (strings.Count(got, "OPEN") == 3) || !open && strings.Contains(got, "OPEN") {
					t.Errorf("%d, %s: %s", n, name, got)
				}
			}
		}
	})
	for _, again := range []string{"gone", "another folder there"} {
		t.Run(again, func(t *testing.T) {
			l, rd := setup(t)
			link(t, l, "l")
			if got := ways(t, l, rd, "l/plain.txt"); strings.Count(got, "OPEN") != 3 {
				t.Errorf("control: %s", got)
			}
			if err := os.Rename(l.root, l.root+"-moved"); err != nil {
				t.Fatal(err)
			}
			if again != "gone" { // where the same names are ordinary files
				for _, name := range []string{"l/env.txt", "l/kept.txt", "data/x"} {
					p := filepath.Join(l.root, name)
					os.MkdirAll(filepath.Dir(p), 0o755)
					os.WriteFile(p, []byte("KEY OTHER\n"), 0o644)
				}
			}
			for _, name := range []string{"l/env.txt", "l/kept.txt"} {
				if f, err := l.repo.Read(name); err != nil || !strings.Contains(f.Content, "SECRET") {
					t.Fatalf("control: the folder that was opened is still read: %+v %v", f, err)
				}
				if got := ways(t, l, rd, name); strings.Contains(got, "SECRET") {
					t.Errorf("%s: %s", name, got)
				}
			}
		})
	}
}

func TestAboutWhichFunction(t *testing.T) {
	l := newLab(t, map[string]string{"a.rs": "fn a() {}\n", "credentials.rs": "x\n"}, nil)
	rd := newReader(l.chat.o, &l.chat.calls)
	for _, c := range []struct {
		what  string
		facts Facts
		want  string
		never string
	}{
		{Callers, Facts{Root: &FactPlace{Path: "a.rs", Line: 1, Name: "a"}}, "The function this is about: a.rs:1 (a)\n", "The name can mean"},
		{Callees, Facts{Root: &FactPlace{Path: "a.rs", Line: 1, Name: "a"}, Others: 1}, "The name can mean 2 functions here.", "fn a"},
		{Callers, Facts{Root: &FactPlace{Name: "new", Library: "std"}}, "The function this is about: new: in std, outside the opened folder\n", saysCallees},
		{Callees, Facts{Root: &FactPlace{Path: "credentials.rs", Line: 1, Name: "token"}}, saysCallees, "token"},
	} {
		c.facts.State = FactsPartial
		got := rd.texts().tell(context.Background(), "head", c.what, c.facts).text
		if !strings.Contains(got, c.want) || strings.Contains(got, c.never) || strings.Contains(got, "credentials") {
			t.Errorf("%s", got)
		}
	}
}

// Claude Code cuts what is longer than 4,096 characters.
func TestInstructionsFit(t *testing.T) {
	n := utf8.RuneCountInString(instructions)
	t.Logf("instructions: %d characters", n)
	if n > 4000 {
		t.Errorf("instructions: %d characters", n)
	}
	for _, tool := range toolList() {
		n := utf8.RuneCountInString(tool["description"].(string))
		t.Logf("%s: %d characters", tool["name"], n)
		if n > 4000 {
			t.Errorf("%s: %d characters", tool["name"], n)
		}
		_, hint := tool["annotations"]
		if hint != (tool["name"] == "lookup") {
			t.Errorf("%s: readOnlyHint %v", tool["name"], hint)
		}
	}
}

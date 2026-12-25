// Package chat talks with the user's own Claude Code about the opened folder.
//
// Claude Code is run as it is, with its own login: the app has no token and
// reads none. It can only read files of the opened folder, except the secret
// ones (secret.go), show a place on the screen and ask the language servers that
// run already (reader.go), and runs nothing the folder names, trusted or not. That
// rests on three things: the options of spawn.go, the look at the init message
// before any question goes out (stream.go, breaches), and that the text of the
// folder is given as data (question.go).
//
// One conversation is one process, started by the first question.
package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
)

// MinVersion is the oldest Claude Code that passed the whole of
// tools/chat/real.sh. The options of spawn.go are older, but with the reader's
// server 2.1.312 to 322 do not get over a conversation that is gone.
const MinVersion = "2.1.346"

// Options configure a Chat.
type Options struct {
	Repo     *repo.Repo
	DataDir  string
	Finder   *lsp.Finder          // nil: the usual places
	Settings func() settings.Chat // read when a process is started
	Emit     func(Event)          // called from one goroutine at a time
	Wait     time.Duration        // for the init message; 0: 30 s
	Facts    FactFinder           // asks the language servers; nil: there are none
	CallWait time.Duration        // for one use of a reader tool; 0: 20 s
}

// Event tells the screen how the answer to one question comes along. The
// answer is a list of items, texts and tool calls, in the order they came.
type Event struct {
	Turn int    `json:"turn"`
	Kind string `json:"kind"`
	Item int    `json:"item"`

	// "add": more text at the end of item Item. "text": all of its text.
	Text string `json:"text,omitempty"`
	// "tool": item Item is this tool call, or it changed
	Tool *ToolCall `json:"tool,omitempty"`
	// "retry": the service did not answer, trying again
	Attempt int `json:"attempt,omitempty"`
	Max     int `json:"max,omitempty"`
	// "end": the last event of a turn
	Stopped bool     `json:"stopped,omitempty"`
	Problem *Problem `json:"problem,omitempty"`
}

// The kinds of Event, besides the ones above: the process is being started,
// and the question is on its way.
const (
	KindStarting = "starting"
	KindAsked    = "asked"
	KindAdd      = "add"
	KindText     = "text"
	KindTool     = "tool"
	KindRetry    = "retry"
	KindEnd      = "end"
)

// ToolCall is one use of a reading tool.
type ToolCall struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	State  string `json:"state"` // "running", "done", "denied" or "failed"
	Note   string `json:"note"`  // why it was denied or failed; of a lookup that is done, the files whose lines went out
	// Place is what a show that is done asks the screen to open.
	Place *Shown `json:"place,omitempty"`
	// Unanswered is why the language server gave no answer to a lookup that is
	// done: "notRunning", "notTrusted", "noServer" or "failed". Claude Code got
	// that as an answer, so the call did not fail. "" when there was an answer.
	Unanswered string `json:"unanswered,omitempty"`
}

// Shown is a place that was looked up: lines of a file of the opened folder,
// and the hash of its content then.
type Shown struct {
	Path string `json:"path"`
	From int    `json:"from"`
	To   int    `json:"to"`
	Hash string `json:"hash"`
}

// Problem says what went wrong and what the user can do.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Todo    string `json:"todo"`
	Sent    bool   `json:"sent"` // the question had gone out
}

// State is what the screen needs when it draws the panel.
type State struct {
	Turn    int        `json:"turn"`    // the question being answered, 0 for none
	Going   bool       `json:"going"`   // a conversation is going on
	Resumed bool       `json:"resumed"` // it goes on from an earlier run
	Earlier *time.Time `json:"earlier"` // there is an earlier one: go on with it, or start anew?
}

// Asked is the answer to Ask.
type Asked struct {
	Turn     int      `json:"turn"`
	Attached Attached `json:"attached"`
}

var (
	ErrClosed = errors.New("폴더가 닫혔습니다")
	ErrBusy   = errors.New("앞 질문에 답하는 중입니다")
	ErrChoose = errors.New("지난 대화를 이을지 새로 시작할지 먼저 고르세요")
	ErrNone   = errors.New("이을 대화가 없습니다")
)

// Chat is the conversation about one opened folder.
type Chat struct {
	o     Options
	store *store

	mu      sync.Mutex
	closed  bool
	cur     *turn
	s       *session // the running process, if any
	id      string   // the conversation's session, "" before its first question
	resumed bool
	earlier *Saved // not chosen yet
	running sync.WaitGroup
	calls   sync.WaitGroup // what the readers of all sessions are at
}

// turns numbers the questions of the whole run, so an event of the folder
// that was open before cannot pass for one of this folder.
var turns atomic.Int64

type turn struct {
	id       int
	stop     chan struct{}
	stopOnce sync.Once
	items    int
	open     []int // text items still being streamed, in order
	tools    map[string]*toolItem
	add      strings.Builder // streamed text not sent to the screen yet
	sent     bool
	failure  *message // Claude Code's own message that a request failed
	round    *round   // what the reader's tools did for this answer
}

type toolItem struct {
	item   int
	reader bool // one of the app's own
	call   ToolCall
}

func (t *turn) halt() { t.stopOnce.Do(func() { close(t.stop) }) }

func (t *turn) stopped() bool {
	select {
	case <-t.stop:
		return true
	default:
		return false
	}
}

// New makes a Chat. It starts nothing.
func New(o Options) *Chat {
	if o.Wait == 0 {
		o.Wait = 30 * time.Second
	}
	if o.CallWait == 0 {
		o.CallWait = 20 * time.Second
	}
	c := &Chat{o: o, store: newStore(o.DataDir)}
	c.earlier = c.store.get(o.Repo.Path())
	return c
}

// State returns what is going on.
func (c *Chat) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := State{Going: c.id != "", Resumed: c.resumed}
	if c.cur != nil {
		st.Turn = c.cur.id
	}
	if c.earlier != nil {
		at := c.earlier.At
		st.Earlier = &at
	}
	return st
}

// Attach tells what would go with q.
func (c *Chat) Attach(q Question) (Attached, error) {
	a, _, err := Attach(c.o.Repo, c.o.DataDir, q)
	return a, err
}

// Check looks up places an answer names.
func (c *Chat) Check(places []Place) []Checked { return Check(c.o.Repo, places) }

// Renew ends the conversation; the next question starts a new one.
func (c *Chat) Renew() State {
	c.drop("", false)
	return c.State()
}

// Resume goes on with the folder's earlier conversation, with the next
// question. Only the session the app itself wrote down can be resumed.
func (c *Chat) Resume() (State, error) {
	c.mu.Lock()
	e := c.earlier
	c.mu.Unlock()
	if e == nil {
		return c.State(), ErrNone
	}
	c.drop(e.Session, true)
	return c.State(), nil
}

// drop ends the process and the turn, if any, and sets the conversation the
// next question belongs to.
func (c *Chat) drop(id string, resumed bool) {
	c.mu.Lock()
	s := c.s
	if c.cur != nil {
		c.cur.halt()
	}
	c.cur, c.s, c.id, c.resumed, c.earlier = nil, nil, id, resumed, nil
	if s != nil {
		s.reader.close() // under the lock: once Close has it, no call begins
	}
	c.mu.Unlock()
	if s != nil {
		s.end()
	}
}

// Stop ends the answer being given; the conversation goes on.
func (c *Chat) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur != nil {
		c.cur.halt()
	}
}

// closeWait is how long Close waits for the reader's tools: one that reads from
// a disk that does not answer cannot be ended. What it finds is dropped.
const closeWait = 2 * time.Second

// Close ends everything and waits until the process is gone.
func (c *Chat) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.drop("", false)
	c.running.Wait()
	done := make(chan struct{})
	go func() {
		c.calls.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(closeWait):
	}
}

// Ask sends a question. The answer comes as events.
func (c *Chat) Ask(q Question) (Asked, error) {
	att, text, err := compose(c.o.Repo, c.o.DataDir, q)
	if err != nil {
		return Asked{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.closed:
		return Asked{}, ErrClosed
	case c.cur != nil:
		return Asked{}, ErrBusy
	case c.earlier != nil:
		return Asked{}, ErrChoose
	}
	t := &turn{id: int(turns.Add(1)), stop: make(chan struct{}), tools: map[string]*toolItem{}}
	c.cur = t
	c.running.Add(1)
	go func() {
		defer c.running.Done()
		p := c.answer(t, text)
		c.mu.Lock()
		mine := c.cur == t
		if mine {
			c.cur = nil
		}
		c.mu.Unlock()
		if mine {
			if p != nil {
				p.Sent = t.sent
			}
			stopped := t.stopped()
			if stopped {
				p = nil
			}
			c.o.Emit(Event{Turn: t.id, Kind: KindEnd, Stopped: stopped, Problem: p})
		}
	}()
	return Asked{Turn: t.id, Attached: att}, nil
}

// emit sends e unless the turn was dropped.
func (c *Chat) emit(t *turn, e Event) {
	c.mu.Lock()
	mine := c.cur == t
	c.mu.Unlock()
	if mine {
		e.Turn = t.id
		c.o.Emit(e)
	}
}

// answer sees one question through.
func (c *Chat) answer(t *turn, text string) *Problem {
	c.mu.Lock()
	s := c.s
	c.mu.Unlock()
	if s != nil {
		alive, p := s.idle()
		if p != nil {
			c.quit(s)
			return p
		}
		if !alive { // it died between two questions
			c.quit(s)
			s = nil
		}
	}
	if s == nil {
		c.emit(t, Event{Kind: KindStarting})
		var p *Problem
		if s, p = c.start(t); p != nil {
			return p
		}
	}
	if t.stopped() {
		return nil
	}
	c.remember(t, s.id)
	t.round = s.reader.begin()
	defer s.reader.finish()
	if ok, p := c.put(t, s, text); !ok {
		return p
	}
	t.sent = true
	c.emit(t, Event{Kind: KindAsked})
	return c.follow(t, s)
}

// put sends the question. A Claude Code that does not read its input is ended a
// while after the user stopped. ok is false when it is over.
func (c *Chat) put(t *turn, s *session, text string) (ok bool, p *Problem) {
	sent := make(chan error, 1)
	go func() { sent <- s.say(text) }()
	stop := t.stop
	var late <-chan time.Time
	for {
		select {
		case err := <-sent:
			if err != nil {
				p = died(s)
				c.quit(s)
			}
			return err == nil, p
		case <-stop:
			stop, late = nil, time.After(stopWait)
		case <-late:
			c.quit(s)
			return false, nil
		}
	}
}

// quit ends s and forgets it. The conversation stays: the next question
// starts a process that resumes it.
func (c *Chat) quit(s *session) {
	c.mu.Lock()
	if c.s == s {
		c.s = nil
	}
	c.mu.Unlock()
	s.end()
}

// remember writes down the session of the conversation, with its first
// question and every later one.
func (c *Chat) remember(t *turn, id string) {
	c.mu.Lock()
	mine := c.cur == t
	if mine {
		c.id = id
	}
	c.mu.Unlock()
	if mine {
		c.store.set(c.o.Repo.Path(), &Saved{Session: id, At: time.Now()})
	}
}

// idle takes in what came since the last answer. alive is false when the
// process ended.
func (s *session) idle() (alive bool, p *Problem) {
	for {
		select {
		case m, ok := <-s.out:
			if !ok {
				return false, nil
			}
			if p := s.broken(m); p != nil {
				return true, p
			}
		default:
			return true, nil
		}
	}
}

// broken checks what every message must hold to, whenever it comes.
func (s *session) broken(m message) *Problem {
	if m.broken {
		return mismatch(s.kind, []string{"JSON이 아닌 출력"})
	}
	if m.Type == "system" && m.Subtype == "init" {
		if b, absent := breaches(s.kind, m); absent {
			return notJoined(b)
		} else if len(b) > 0 {
			return mismatch(s.kind, b)
		}
		if s.model = m.Model; s.kind == why {
			return unfit(m.Model)
		}
	}
	if s.kind == why && m.Type == "control_request" {
		return mismatch(s.kind, []string{"앱에 보낸 요청"})
	}
	return nil
}

// handshake makes Claude Code say its init message without asking the model:
// it answers this command itself. (Nothing comes before a first message, so
// the question cannot wait for the init message without one.) If a version
// ever passes it on to the model, it carries nothing of the opened folder.
const handshake = "/context"

// findClaude finds the user's Claude Code. What it gives is for a conversation.
func findClaude(o Options, set settings.Chat) (launch, *Problem) {
	f := lsp.DefaultFinder(o.Repo.Path())
	if o.Finder != nil {
		f = *o.Finder
		f.Exclude = o.Repo.Path()
	}
	name := set.Command
	if name == "" {
		name = "claude"
	}
	bin, ok := f.Look(name)
	if !ok {
		return launch{}, notInstalled(set.Command)
	}
	os.MkdirAll(o.DataDir, 0o700) // it cannot be closed (dataName) before it is there
	return launch{bin: bin, path: f.Dirs(), root: o.Repo.Path(), data: o.DataDir, language: set.Language}, nil
}

// usable checks the version of the program that l names.
func usable(l launch, stop <-chan struct{}) *Problem {
	version, p := versionOf(l, stop)
	if p == nil && !atLeast(version, MinVersion) {
		p = tooOld(l.kind, version)
	}
	return p
}

// start runs Claude Code for the conversation and checks its init message.
// The question goes out only after this has returned a session.
func (c *Chat) start(t *turn) (*session, *Problem) {
	set := c.o.Settings()
	l, p := findClaude(c.o, set)
	if p != nil {
		return nil, p
	}
	c.mu.Lock()
	l.model, l.resume = set.Model, c.id
	c.mu.Unlock()
	if p := usable(l, t.stop); p != nil {
		return nil, p
	}
	s, err := newSession(l, newReader(c.o, &c.calls))
	switch {
	case errors.Is(err, errModel):
		return nil, &Problem{Code: "settings", Message: "앱 설정의 모델 이름을 쓸 수 없습니다: " + short(set.Model), Todo: "설정 파일의 chat.model을 고치거나 비우세요."}
	case err != nil:
		return nil, &Problem{Code: "died", Message: "Claude Code를 실행하지 못했습니다: " + short(err.Error()), Todo: "터미널에서 claude가 실행되는지 확인하세요."}
	}
	c.mu.Lock()
	mine := c.cur == t
	if mine {
		c.s = s // from here on Close and Renew end it
	}
	c.mu.Unlock()
	if !mine {
		s.end()
		return nil, died(s)
	}
	if p := s.greet(t.stop, c.o.Wait); p != nil {
		c.quit(s)
		if p.Code == "resume" {
			c.mu.Lock()
			if c.cur == t {
				c.id, c.resumed = "", false
			}
			c.mu.Unlock()
			c.store.set(c.o.Repo.Path(), nil)
		}
		return nil, p
	}
	return s, nil
}

// greet sends the handshake and waits for the init message and the end of the
// handshake's own turn.
func (s *session) greet(stop <-chan struct{}, wait time.Duration) *Problem {
	s.say(handshake) // a process that is gone already shows below
	timer := time.NewTimer(wait)
	defer timer.Stop()
	seen := false
	for {
		select {
		case <-stop:
			return died(s)
		case <-timer.C:
			return mismatch(s.kind, []string{"초기화 이벤트가 오지 않음"})
		case m, ok := <-s.out:
			if !ok {
				return died(s)
			}
			if p := s.broken(m); p != nil {
				return p
			}
			switch {
			case m.Type == "system" && m.Subtype == "init":
				seen, s.id = true, m.Session
			case m.Type == "result" && m.Startup == "resume_target_not_found":
				return &Problem{Code: "resume", Message: "지난 대화를 Claude Code에서 찾지 못했습니다.", Todo: "다시 보내면 새 대화로 시작합니다."}
			case m.Type == "result" && !seen:
				return mismatch(s.kind, []string{"초기화 이벤트가 없음"})
			case m.Type == "result":
				if !sessionID.MatchString(s.id) {
					return mismatch(s.kind, []string{"대화 번호가 없음"})
				}
				return nil
			}
		}
	}
}

var versionText = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`)

// versionOf asks the program for its version.
func versionOf(l launch, stop <-chan struct{}) (string, *Problem) {
	l.kind = askVersion
	fail := func(why string) (string, *Problem) {
		return "", &Problem{Code: "died", Message: "Claude Code의 판을 알아내지 못했습니다: " + short(why), Todo: "터미널에서 claude --version이 되는지 확인하세요."}
	}
	var errText tail
	p, err := spawn(l, &errText)
	if err != nil {
		return fail(err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { // the only one to end it early
		select {
		case <-ctx.Done():
			p.kill()
		case <-stop:
			p.kill()
		case <-done:
		}
	}()
	p.stdin.Close()
	var out bytes.Buffer
	out.ReadFrom(p.stdout)
	p.reap()
	close(done)
	v := versionText.FindString(strings.TrimSpace(out.String()))
	if v == "" {
		return fail(out.String() + " " + errText.String())
	}
	return v, nil
}

func atLeast(have, want string) bool {
	h, w := strings.Split(have, "."), strings.Split(want, ".")
	for i := range w {
		a, _ := strconv.Atoi(h[i])
		b, _ := strconv.Atoi(w[i])
		if a != b {
			return a > b
		}
	}
	return true
}

const (
	// textEvery: streamed text goes to the screen in pieces this far apart.
	textEvery = 50 * time.Millisecond
	// stopWait: how long Claude Code has to stop by itself.
	stopWait = 5 * time.Second
)

// follow passes the answer on until its end.
func (c *Chat) follow(t *turn, s *session) *Problem {
	tick := time.NewTicker(textEvery)
	defer tick.Stop()
	stop := t.stop
	var late <-chan time.Time
	told := make(chan error, 1) // the wish to stop went out
	for {
		select {
		case <-tick.C:
			c.flush(t)
		case <-stop:
			stop = nil
			late = time.After(stopWait)
			s.reader.halt()
			go func() { told <- s.interrupt() }() // it may have to wait, this must not
		case err := <-told:
			if err != nil {
				c.quit(s)
				return nil
			}
		case <-late:
			c.quit(s) // the next question resumes the conversation
			return nil
		case m, ok := <-s.out:
			if !ok {
				c.flush(t)
				p := died(s)
				c.quit(s)
				return p
			}
			if p := s.broken(m); p != nil {
				c.quit(s)
				return p
			}
			if m.Type == "result" {
				c.flush(t)
				c.settle(t, m)
				if m.IsError && !t.stopped() {
					// Claude Code ends by itself after some failures, a moment
					// later; the next question must not run into that
					c.quit(s)
					return failed(t.failure, m)
				}
				return nil
			}
			c.take(t, m)
		}
	}
}

// flush sends the streamed text gathered so far.
func (c *Chat) flush(t *turn) {
	if t.add.Len() == 0 {
		return
	}
	text := t.add.String()
	t.add.Reset()
	c.emit(t, Event{Kind: KindAdd, Item: t.open[len(t.open)-1], Text: text})
}

func (c *Chat) take(t *turn, m message) {
	switch m.Type {
	case "stream_event":
		switch {
		case m.Event.Type == "message_start":
			// Texts still open were cut off (the connection broke) and come
			// again from the start in this message: what was drawn goes away.
			t.add.Reset()
			for _, item := range t.open {
				c.emit(t, Event{Kind: KindText, Item: item})
			}
			t.open = nil
		case m.Event.Type == "content_block_start" && m.Event.Block.Type == "text":
			c.flush(t)
			t.open = append(t.open, t.items)
			t.items++
		case m.Event.Type == "content_block_delta" && m.Event.Delta.Type == "text_delta" && len(t.open) > 0:
			t.add.WriteString(m.Event.Delta.Text)
		}
	case "assistant":
		if m.Error != "" {
			t.failure = &m // told once, at the end, in the app's words
			return
		}
		c.flush(t)
		for _, b := range m.blocks() {
			switch b.Type {
			case "text":
				// the whole text of a block that was streamed, or one that was not
				item := t.items
				if len(t.open) > 0 {
					item, t.open = t.open[0], t.open[1:]
				} else {
					t.items++
				}
				c.emit(t, Event{Kind: KindText, Item: item, Text: b.Text})
			case "tool_use":
				ti := &toolItem{item: t.items, reader: slices.Contains(readerTools, b.Name), call: ToolCall{Name: toolName(b), Target: c.target(b), State: "running"}}
				t.items++
				t.tools[b.ID] = ti
				c.emitTool(t, ti)
			}
		}
	case "user":
		for _, b := range m.blocks() {
			ti := t.tools[b.ToolUseID]
			if b.Type != "tool_result" || ti == nil {
				continue
			}
			ti.call.State = "done"
			got := t.round.outcome(b.ToolUseID)
			switch {
			case !b.IsError:
				ti.call.Place, ti.call.Note, ti.call.Unanswered = got.place, got.note, got.why
			case t.stopped():
				// ended by the user: Claude Code's words are for the model, and
				// speak of permission
				ti.call.State = "failed"
			default:
				why := strings.TrimSuffix(strings.TrimPrefix(b.text(), "<tool_use_error>"), "</tool_use_error>")
				ti.call.State, ti.call.Note = "failed", short(strings.ReplaceAll(why, c.o.Repo.Path()+"/", ""))
				// the reader's words have names of the code in them
				if ti.reader && got.shut || !ti.reader && refusal.MatchString(why) {
					ti.call.State = "denied"
				}
			}
			c.emitTool(t, ti)
		}
	case "system":
		if m.Subtype == "api_retry" {
			c.emit(t, Event{Kind: KindRetry, Attempt: m.Attempt, Max: m.MaxRetries})
		}
	}
}

// refusal are the words of Claude Code's refusals (measured, 2.1.354).
var refusal = regexp.MustCompile(`(?i)\bdenied\b|--restricted|permission`)

func (c *Chat) emitTool(t *turn, ti *toolItem) {
	call := ti.call
	c.emit(t, Event{Kind: KindTool, Item: ti.item, Tool: &call})
}

// settle marks the refusals the result lists, whatever words they came with.
func (c *Chat) settle(t *turn, m message) {
	for _, d := range m.Denials {
		if ti := t.tools[d.ID]; ti != nil && ti.call.State != "denied" {
			ti.call.State = "denied"
			c.emitTool(t, ti)
		}
	}
	for _, ti := range t.tools {
		if ti.call.State == "running" { // stopped in the middle
			ti.call.State = "failed"
			c.emitTool(t, ti)
		}
	}
}

// toolName is the tool as the screen knows it. A lookup goes by what it asks for.
func toolName(b block) string {
	switch what, _ := b.Input["what"].(string); {
	case b.Name == showTool:
		return "show"
	case b.Name == lookupTool && slices.Contains(whats, what):
		return what
	case b.Name == lookupTool:
		return "lookup"
	}
	return short(b.Name)
}

// target is what a tool call is about, on one line.
func (c *Chat) target(b block) string {
	str := func(k string) string { s, _ := b.Input[k].(string); return s }
	rel := func(p string) string {
		if r, err := filepath.Rel(c.o.Repo.Path(), p); filepath.IsAbs(p) && err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
		return p
	}
	var s string
	switch b.Name {
	case "Read":
		s = rel(str("file_path"))
		from, ok := b.Input["offset"].(float64)
		if !ok {
			from = 1
		}
		if n, ok := b.Input["limit"].(float64); ok {
			s += fmt.Sprintf(":%.0f-%.0f", from, from+n-1)
		}
	case "Grep", "Glob":
		s = str("pattern")
		for _, k := range []string{"path", "glob"} {
			if v := str(k); v != "" {
				s += " · " + rel(v)
			}
		}
	case showTool, lookupTool:
		s = rel(str("path"))
		num := func(k string) int { n, _ := b.Input[k].(float64); return int(n) }
		if b.Name == lookupTool {
			return short(fmt.Sprintf("%s · %s:%d", str("name"), s, num("line")))
		}
		s += fmt.Sprintf(":%d", num("from"))
		if to := num("to"); to > num("from") {
			s += fmt.Sprintf("-%d", to)
		}
	}
	return short(s)
}

// short makes text from outside fit on a line or two.
func short(s string) string { return author.Clean(s, 300) }

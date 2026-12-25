// Command fakeclaude stands in for Claude Code in tests: it speaks the same
// stream-json, as measured with Claude Code 2.1.357, and answers from a script.
// It asks the app's own MCP server ("reader", --mcp-config) as Claude Code does:
// for its tools at the start, so the init message has them only when the app
// answers, and for each step that uses one.
//
// The app gives it no settings through the environment or arguments, so it
// looks next to itself: <folder of the program>/fake.json (Script), read again
// for every question. What it was given goes to files there:
//
//	starts.jsonl  one line per start: arguments, environment, folder, pid
//	asked.jsonl   one line per message that came in
//
// Build it with -o <dir>/claude.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Script says how to behave.
type Script struct {
	Version string          `json:"version"` // of --version, "2.1.357" if empty
	Init    json.RawMessage `json:"init"`    // fields put over those of the right init message; null takes one out
	Greet   string          `json:"greet"`   // instead of the init message: "none", "garbage", "silent", "exit", "late" (a second, wrong one after the greeting)
	Child   bool            `json:"child"`   // start a child that outlives a closed input
	Deaf    bool            `json:"deaf"`    // ignore SIGTERM, the closed input and the wish to stop
	Gone    bool            `json:"gone"`    // the session to resume is not known
	Real    *Real           `json:"real"`    // become the real Claude Code instead
	Answers []Answer        `json:"answers"` // one per question, over all starts; then "답 N"
	// Reasons are the answers of sessions without tools (--tools ""), counted apart
	// from the others. When they are used up, or have no steps and do not fail, the
	// first "commit text", "new comment" or "new test" of every hunk is picked.
	Reasons []Answer `json:"reasons"`
}

// Real makes this program run the real Claude Code with more environment
// (a made-up model, a home of its own) and without or with other options, to
// show what they are for.
type Real struct {
	Bin  string            `json:"bin"`
	Env  map[string]string `json:"env"`
	Drop []string          `json:"drop"` // options taken out, with their values
	Add  []string          `json:"add"`
}

// Answer is what a question gets, step by step.
type Answer struct {
	Steps  []Step `json:"steps"`
	Fail   string `json:"fail"`   // "login", "limit", "limited" (429 over and over, and no end), "network", "other", "die", "garbage", "init"
	Stream int    `json:"stream"` // characters per piece, 0: 8
	Every  int    `json:"every"`  // milliseconds between pieces
	Wait   int    `json:"wait"`   // milliseconds before the first piece
	Model  string `json:"model"`  // that the text is said to be from
	Plug   bool   `json:"plug"`   // from here on nothing is read from the input (what was read ahead is)
}

// Step is a text or a tool call with its result. A tool of the app's own server
// (mcp__reader__show, mcp__reader__lookup) is asked of the app: Input goes there,
// and what the app answers is the result. Result, Error and Denied are not used.
type Step struct {
	// All are calls made at once; the other fields are not used.
	All []Step `json:"all"`
	// Control is sent as the request of a control_request, as it is. The step ends
	// with the app's response, which is in asked.jsonl like all that comes in.
	Control map[string]any `json:"control"`
	// NoID leaves the tool use id out of a call to the app.
	NoID bool `json:"noId"`
	// Cancel takes the call back after so many milliseconds, as Claude Code does.
	Cancel int `json:"cancel"`

	Text   string         `json:"text"`
	Cut    bool           `json:"cut"` // the connection breaks after the text, which is not given whole
	Tool   string         `json:"tool"`
	Input  map[string]any `json:"input"`
	Result string         `json:"result"`
	Error  bool           `json:"error"`
	Denied bool           `json:"denied"` // also in the list of the result
}

var (
	home  = filepath.Dir(self())
	out   sync.Mutex
	stop  = make(chan struct{}, 1)
	id    = "11111111-2222-4333-8444-555555555555"
	count int
)

func self() string {
	p, err := filepath.Abs(os.Args[0])
	if err != nil {
		panic(err)
	}
	return p
}

func script() Script {
	var s Script
	b, err := os.ReadFile(filepath.Join(home, "fake.json"))
	if err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			fmt.Fprintln(os.Stderr, "fake.json:", err)
			os.Exit(3)
		}
	}
	return s
}

func note(file string, v any) {
	b, _ := json.Marshal(v)
	f, err := os.OpenFile(filepath.Join(home, file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

type obj = map[string]any

func say(v obj) {
	v["session_id"] = id
	b, _ := json.Marshal(v)
	raw(string(b))
}

func raw(s string) {
	out.Lock()
	defer out.Unlock()
	if _, err := fmt.Println(s); err != nil {
		os.Exit(1) // nobody reads any more
	}
}

func arg(name string) string {
	for i, a := range os.Args {
		if a == name && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

func become(r *Real) {
	args := []string{r.Bin}
	for i := 1; i < len(os.Args); i++ {
		dropped := false
		for _, d := range r.Drop {
			dropped = dropped || d == os.Args[i]
		}
		if !dropped {
			args = append(args, os.Args[i])
			continue
		}
		for i+1 < len(os.Args) && !strings.HasPrefix(os.Args[i+1], "--") {
			i++
		}
	}
	env := slices.DeleteFunc(os.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		_, over := r.Env[k]
		return over
	})
	for k, v := range r.Env {
		env = append(env, k+"="+v)
	}
	err := syscall.Exec(r.Bin, append(args, r.Add...), env)
	fmt.Fprintln(os.Stderr, "exec:", err)
	os.Exit(3)
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "child" {
		signal.Ignore(syscall.SIGTERM, syscall.SIGHUP)
		time.Sleep(5 * time.Minute)
		return
	}
	s := script()
	dir, _ := os.Getwd()
	note("starts.jsonl", obj{"args": os.Args[1:], "env": os.Environ(), "dir": dir, "pid": os.Getpid()})
	if s.Real != nil {
		become(s.Real)
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		v := s.Version
		if v == "" {
			v = "2.1.357"
		}
		fmt.Println(v + " (Claude Code)")
		return
	}
	if s.Deaf {
		signal.Ignore(syscall.SIGTERM)
	}
	if s.Child {
		exec.Command(self(), "child").Start()
	}
	if r := arg("--resume"); r != "" {
		if s.Gone {
			say(obj{"type": "result", "subtype": "error_during_execution", "is_error": true, "num_turns": 0,
				"errors": []string{"No conversation found with session ID: " + r}, "startup_failure_reason": "resume_target_not_found"})
			os.Exit(1)
		}
		id = r
	}
	asked := make(chan string, 16)
	if strings.Contains(arg("--mcp-config"), `"reader"`) {
		go connect()
	} else {
		close(connected)
	}
	go func() {
		defer close(asked)
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(nil, 64<<20)
		for in.Scan() {
			var m struct {
				Type      string `json:"type"`
				RequestID string `json:"request_id"`
				Response  struct {
					RequestID string `json:"request_id"`
					Error     string `json:"error"`
					Response  struct {
						MCP *answered `json:"mcp_response"`
					} `json:"response"`
				} `json:"response"`
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			}
			json.Unmarshal(in.Bytes(), &m)
			note("asked.jsonl", json.RawMessage(in.Bytes()))
			if m.Type == "control_response" {
				a := m.Response.Response.MCP
				if a == nil {
					a = &answered{Error: &rpcError{Message: m.Response.Error}}
				}
				if ch, ok := waiting.LoadAndDelete(m.Response.RequestID); ok {
					ch.(chan *answered) <- a
				}
			}
			for plugged.Load() {
				time.Sleep(time.Hour)
			}
			if m.Type == "control_request" && !script().Deaf {
				say(obj{"type": "control_response", "response": obj{"subtype": "success", "request_id": m.RequestID}})
				select {
				case stop <- struct{}{}:
				default:
				}
			} else if m.Type == "user" {
				asked <- m.Message.Content
			}
		}
	}()
	for q := range asked {
		turn(q)
	}
	if s.Deaf {
		time.Sleep(5 * time.Minute)
	}
}

// answered is what the app said to a JSON-RPC message.
type answered struct {
	Result struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Content []obj `json:"content"`
		IsError bool  `json:"isError"`
	} `json:"result"`
	Error *rpcError `json:"error"`
}

type rpcError struct {
	Message string `json:"message"`
}

var (
	waiting   sync.Map // request id -> chan *answered
	requests  atomic.Int64
	plugged   atomic.Bool
	connected = make(chan struct{}) // the app's server was asked
	offered   []string              // its tools, nil when it did not answer
)

// control sends a control request; the answer comes on the channel.
func control(request any) chan *answered {
	id := fmt.Sprintf("req-%d", requests.Add(1))
	ch := make(chan *answered, 1)
	waiting.Store(id, ch)
	say(obj{"type": "control_request", "request_id": id, "request": request})
	return ch
}

func rpc(id int64, method string, params obj) chan *answered {
	m := obj{"jsonrpc": "2.0", "method": method, "params": params}
	if id >= 0 { // else a notification
		m["id"] = id
	}
	return control(obj{"subtype": "mcp_message", "server_name": "reader", "message": m})
}

func within(ch chan *answered, d time.Duration) *answered {
	select {
	case a := <-ch:
		return a
	case <-time.After(d):
		return nil
	}
}

// connect asks for the app's tools, before anything else is said.
func connect() {
	defer close(connected)
	a := within(rpc(0, "initialize", obj{"protocolVersion": "2025-11-25", "capabilities": obj{}, "clientInfo": obj{"name": "claude-code", "version": "2.1.357"}}), 3*time.Second)
	if a == nil || a.Error != nil {
		return
	}
	within(rpc(-1, "notifications/initialized", nil), 3*time.Second)
	if a = within(rpc(1, "tools/list", nil), 3*time.Second); a == nil || a.Error != nil {
		return
	}
	offered = []string{}
	for _, t := range a.Result.Tools {
		offered = append(offered, "mcp__reader__"+t.Name)
	}
}

var calls atomic.Int64

// ask gives a call to the app and waits for the answer. stopped: the user did not
// want to wait.
func ask(st Step, tid string, in obj, stopped <-chan struct{}) (content any, isError, ok bool) {
	id := 1 + calls.Add(1)
	meta := obj{"progressToken": id}
	if !st.NoID {
		meta["claudecode/toolUseId"] = tid
	}
	ch := rpc(id, "tools/call", obj{"name": strings.TrimPrefix(st.Tool, "mcp__reader__"), "arguments": in, "_meta": meta})
	var cancel <-chan time.Time
	if st.Cancel > 0 {
		cancel = time.After(time.Duration(st.Cancel) * time.Millisecond)
	}
	select {
	case a := <-ch:
		if a.Error != nil {
			return a.Error.Message, true, true
		}
		return a.Result.Content, a.Result.IsError, true
	case <-cancel:
		rpc(-1, "notifications/cancelled", obj{"requestId": id, "reason": "made-up"})
		return "cancelled", true, true
	case <-stopped:
		rpc(-1, "notifications/cancelled", obj{"requestId": id, "reason": "interrupted"})
		return nil, false, false
	}
}

// rejected is the result of a call that the user stopped (measured, 2.1.357).
const rejected = "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). " +
	"STOP what you are doing and wait for the user to tell you how to proceed. Correction to the text above: this call was stopped while running, not refused before it ran. " +
	"It may have run in part or in full, and its changes may have been written. No permission prompt was involved. " +
	"Work it started elsewhere (a remote command, a background process) may still be running, so check before starting the same work again. The instruction to stop and wait still stands."

// use makes the calls of a step, all at once, and gives their results. false: the
// user stopped it.
func use(all []Step, a Answer, denials *[]obj) bool {
	stopped := make(chan struct{})
	ended := make(chan struct{})
	defer close(ended)
	go func() {
		select {
		case <-stop:
			close(stopped)
		case <-ended:
		}
	}()
	var each sync.WaitGroup
	var mu sync.Mutex
	good := true
	say(obj{"type": "stream_event", "event": obj{"type": "message_start"}})
	for i, st := range all {
		count++
		tid := fmt.Sprintf("toolu_%d", count)
		in := obj{}
		for k, v := range st.Input {
			if s, ok := v.(string); ok {
				dir, _ := os.Getwd()
				v = strings.ReplaceAll(s, "$REPO", dir)
			}
			in[k] = v
		}
		say(obj{"type": "stream_event", "event": obj{"type": "content_block_start", "index": i, "content_block": obj{"type": "tool_use", "id": tid, "name": st.Tool}}})
		say(obj{"type": "assistant", "message": obj{"role": "assistant", "content": []obj{{"type": "tool_use", "id": tid, "name": st.Tool, "input": in}}}})
		each.Go(func() {
			var content any = st.Result
			isError, ok := st.Error || st.Denied, true
			select {
			case <-time.After(time.Duration(a.Every) * time.Millisecond):
				if strings.HasPrefix(st.Tool, "mcp__reader__") {
					content, isError, ok = ask(st, tid, in, stopped)
				}
			case <-stopped:
				ok = false
			}
			if !ok {
				mu.Lock()
				good = false
				mu.Unlock()
				content, isError = rejected, true
			}
			say(obj{"type": "user", "message": obj{"role": "user", "content": []obj{{"type": "tool_result", "tool_use_id": tid, "content": content, "is_error": isError}}}})
			if st.Denied && ok {
				mu.Lock()
				*denials = append(*denials, obj{"tool_name": st.Tool, "tool_use_id": tid, "tool_input": in})
				mu.Unlock()
			}
		})
	}
	each.Wait()
	return good
}

func hello(over json.RawMessage) {
	<-connected
	server := obj{"name": "reader", "status": "connected", "source": "sdk"}
	if offered == nil {
		server["status"] = "failed"
	}
	servers := []obj{server}
	if arg("--mcp-config") == "" {
		servers = []obj{}
	}
	m := obj{"type": "system", "subtype": "init", "cwd": "/", "tools": append([]string{"Glob", "Grep", "Read"}, offered...), "mcp_servers": servers,
		"permissionMode": "dontAsk", "model": "made-up", "claude_code_version": "2.1.357",
		"plugins": []obj{{"name": "agents-md", "path": "builtin", "source": "agents-md@builtin"}, {"name": "newer-one", "path": "builtin", "source": "newer-one@builtin"}}}
	if toolless() {
		m["tools"] = []string{}
	}
	var o map[string]any
	json.Unmarshal(over, &o)
	for k, v := range o {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	say(m)
}

func finish(fields obj) {
	m := obj{"type": "result", "subtype": "success", "is_error": false, "result": "", "permission_denials": []any{}}
	for k, v := range fields {
		m[k] = v
	}
	say(m)
}

// toolless: started with no tools at all, to be asked for reasons.
func toolless() bool { return slices.Contains(os.Args, "--tools") && arg("--tools") == "" }

var (
	aHunk     = regexp.MustCompile(`^== (h\d+) ==$`)
	aReason   = regexp.MustCompile(`^(\d+)\. \((?:commit text|new comment|new test)\) (.*)$`)
	itsReason = regexp.MustCompile(`^-- evidence for (h\d+) --$`)
)

// pickFirst answers a question for reasons.
func pickFirst(q string) string {
	var out []string
	in, picked := "", ""
	end := func() {
		if in != "" {
			out = append(out, in+" | "+picked)
		}
	}
	listed := false
	for l := range strings.Lines(q) {
		l = strings.TrimRight(l, "\n")
		if m := aHunk.FindStringSubmatch(l); m != nil {
			end()
			in, picked, listed = m[1], "- |", false
		} else if m := itsReason.FindStringSubmatch(l); m != nil && m[1] == in {
			listed = true
		} else if m := aReason.FindStringSubmatch(l); m != nil && listed && picked == "- |" {
			gloss := []rune(m[2])
			picked = m[1] + " | 풀이: " + string(gloss[:min(len(gloss), 40)])
		}
	}
	end()
	return strings.Join(out, "\n")
}

func turn(q string) {
	s := script()
	said := ""
	if strings.HasPrefix(q, "/") {
		switch s.Greet {
		case "silent":
			return
		case "exit":
			fmt.Fprintln(os.Stderr, "made-up failure at the start")
			os.Exit(1)
		case "garbage":
			raw(`{"type":"system","subtype":"init","tools":["Read"`)
		case "none":
		default:
			hello(s.Init)
		}
		finish(obj{"result": "/context isn't available in this environment.", "num_turns": 0})
		return
	}
	over := s.Init
	if s.Greet == "late" {
		over = json.RawMessage(`{"tools":["Glob","Grep","Read","mcp__reader__show","mcp__reader__lookup","Bash"]}`)
	}
	hello(over)
	// how many questions came before, over all starts
	n, counter, answers := 0, "count", s.Answers
	if toolless() {
		counter, answers = "count-reasons", s.Reasons
	}
	if b, err := os.ReadFile(filepath.Join(home, counter)); err == nil {
		fmt.Sscan(string(b), &n)
	}
	os.WriteFile(filepath.Join(home, counter), []byte(fmt.Sprint(n+1)), 0o600)
	a := Answer{Steps: []Step{{Text: fmt.Sprintf("답 %d", n+1)}}}
	if n < len(answers) {
		a = answers[n]
	} else if toolless() {
		a = Answer{}
	}
	if toolless() && a.Steps == nil && a.Fail == "" {
		a.Steps = []Step{{Text: pickFirst(q)}}
	}
	time.Sleep(time.Duration(a.Wait) * time.Millisecond)
	select {
	case <-stop: // left from before
	default:
	}
	if a.Plug {
		plugged.Store(true)
	}
	var denials []obj
	for _, st := range a.Steps {
		good := true
		switch {
		case st.Control != nil:
			within(control(st.Control), 5*time.Second)
		case st.All != nil:
			good = use(st.All, a, &denials)
		case st.Tool != "":
			good = use([]Step{st}, a, &denials)
		default:
			said = st.Text
			good = stream(st, a)
		}
		if !good {
			say(obj{"type": "user", "message": obj{"role": "user", "content": []obj{{"type": "text", "text": "[Request interrupted by user]"}}}})
			finish(obj{"subtype": "error_during_execution", "is_error": true, "terminal_reason": "aborted_streaming", "errors": []string{"[ede_diagnostic]"}})
			return
		}
	}
	failure := func(kind string, more obj, text string) {
		m := obj{"type": "assistant", "error": kind, "message": obj{"role": "assistant", "content": []obj{{"type": "text", "text": text}}}}
		for k, v := range more {
			m[k] = v
		}
		say(m)
		finish(obj{"is_error": true, "result": text})
	}
	switch a.Fail {
	case "login":
		failure("authentication_failed", obj{"api_error": "no_credential"}, "Not logged in · Please run /login")
		os.Exit(1)
	case "limit":
		failure("rate_limit", obj{"api_error_status": 429}, "You've hit your limit · resets 3pm")
	case "limited":
		for i := 1; ; i++ {
			say(obj{"type": "system", "subtype": "api_retry", "attempt": i, "max_retries": 10, "error_status": 429, "error": "rate_limit"})
			time.Sleep(100 * time.Millisecond)
		}
	case "network":
		say(obj{"type": "system", "subtype": "api_retry", "attempt": 1, "max_retries": 10, "error_status": nil, "error": "unknown"})
		time.Sleep(time.Duration(a.Every) * time.Millisecond)
		failure("server_error", obj{"api_error": "connection_failed"}, "Unable to connect to API")
	case "other":
		failure("server_error", obj{"api_error_status": 500}, "API Error: 500")
	case "die":
		fmt.Fprintln(os.Stderr, "made-up crash")
		os.Exit(7)
	case "garbage":
		raw("not json {")
		time.Sleep(5 * time.Second)
	default:
		if denials == nil {
			finish(obj{"result": said})
		} else {
			finish(obj{"result": said, "permission_denials": denials})
		}
	}
}

// stream sends text in pieces, then whole, as Claude Code does. It returns
// false when it was asked to stop.
func stream(st Step, a Answer) bool {
	text := st.Text
	size := a.Stream
	if size == 0 {
		size = 8
	}
	ev := func(e obj) { say(obj{"type": "stream_event", "event": e}) }
	ev(obj{"type": "message_start"})
	ev(obj{"type": "content_block_start", "index": 0, "content_block": obj{"type": "text", "text": ""}})
	r := []rune(text)
	for i := 0; i < len(r); i += size {
		select {
		case <-stop:
			say(obj{"type": "assistant", "message": obj{"role": "assistant", "content": []obj{{"type": "text", "text": string(r[:i])}}}})
			return false
		default:
		}
		ev(obj{"type": "content_block_delta", "index": 0, "delta": obj{"type": "text_delta", "text": string(r[i:min(i+size, len(r))])}})
		if a.Every > 0 {
			time.Sleep(time.Duration(a.Every) * time.Millisecond)
		}
	}
	if st.Cut {
		ev(obj{"type": "content_block_stop", "index": 0})
		ev(obj{"type": "message_stop"})
		say(obj{"type": "system", "subtype": "api_retry", "attempt": 1, "max_retries": 10, "error_status": nil, "error": "unknown"})
		return true
	}
	whole := obj{"role": "assistant", "content": []obj{{"type": "text", "text": text}}}
	if a.Model != "" {
		whole["model"] = a.Model
	}
	say(obj{"type": "assistant", "message": whole})
	ev(obj{"type": "content_block_stop", "index": 0})
	return true
}

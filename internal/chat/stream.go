package chat

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// maxLine bounds one line of Claude Code's output (a tool result holds a whole file).
const maxLine = 64 << 20

// message is one line of Claude Code's output, the parts the app uses.
type message struct {
	Type    string          `json:"type"`
	Subtype string          `json:"subtype"`
	Session string          `json:"session_id"`
	Message json.RawMessage `json:"message"` // body, for "assistant" and "user"
	Event   struct {        // "stream_event"
		Type  string `json:"type"`
		Block struct {
			Type string `json:"type"`
		} `json:"content_block"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`

	// "assistant" messages Claude Code writes itself when a request failed
	Error    string `json:"error"`
	APIError string `json:"api_error"`

	// "result"
	IsError bool     `json:"is_error"`
	Result  string   `json:"result"`
	Errors  []string `json:"errors"`
	Startup string   `json:"startup_failure_reason"`
	Denials []struct {
		ID string `json:"tool_use_id"`
	} `json:"permission_denials"`

	// "system" / "api_retry"
	Attempt    int  `json:"attempt"`
	MaxRetries int  `json:"max_retries"`
	Status     *int `json:"error_status"` // null: no answer at all

	line   []byte
	broken bool // the line is not JSON
}

type body struct {
	Content json.RawMessage `json:"content"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     map[string]any  `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// blocks are the content blocks of an "assistant" or "user" message.
func (m message) blocks() []block {
	var b body
	var out []block
	if json.Unmarshal(m.Message, &b) == nil {
		json.Unmarshal(b.Content, &out) // a plain string has none
	}
	return out
}

// text is what a tool result says.
func (b block) text() string {
	var s string
	if json.Unmarshal(b.Content, &s) == nil {
		return s
	}
	var parts []block
	json.Unmarshal(b.Content, &parts)
	for _, p := range parts {
		s += p.Text
	}
	return s
}

func parse(line []byte) message {
	m := message{line: line}
	err := json.Unmarshal(line, &m)
	var kind *json.UnmarshalTypeError
	// a field of another type than expected leaves only that field empty; what
	// must hold is read again, strictly, by breaches
	m.broken = err != nil && !errors.As(err, &kind)
	return m
}

// session is a running Claude Code and what it said.
type session struct {
	p    *process
	out  chan message // closed at the end of the output
	gone chan struct{}
	once sync.Once
	err  tail
	id   string
}

func newSession(l launch) (*session, error) {
	s := &session{out: make(chan message, 1024), gone: make(chan struct{})}
	p, err := spawn(l, &s.err)
	if err != nil {
		return nil, err
	}
	s.p = p
	go s.read()
	return s, nil
}

func (s *session) read() {
	defer s.p.reap()
	defer close(s.out)
	r := bufio.NewReaderSize(s.p.stdout, 64<<10)
	for {
		line, err := readLine(r)
		if len(line) > 0 {
			select {
			case s.out <- parse(line):
			case <-s.gone: // nobody listens any more; read on to the end
			}
		}
		if err != nil {
			return
		}
	}
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line) <= maxLine {
			line = append(line, part...) // a longer line stays cut, so it is broken JSON
		}
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

func (s *session) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.p.stdin.Write(append(b, '\n'))
	return err
}

func (s *session) say(text string) error {
	return s.send(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
}

func (s *session) interrupt() error {
	return s.send(map[string]any{"type": "control_request", "request_id": "stop-" + nonce(), "request": map[string]any{"subtype": "interrupt"}})
}

// end kills the process group. It may be called more than once.
func (s *session) end() {
	s.once.Do(func() {
		close(s.gone)
		s.p.kill()
	})
}

// tail keeps the last bytes written to it (Claude Code's error output).
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if n := len(t.buf) - 4096; n > 0 {
		t.buf = slices.Clone(t.buf[n:])
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// breaches lists what the init message says that is not as it must be: exactly
// the reading tools, no MCP server, only plugins built into Claude Code, and
// no asking. A part that is missing or of another shape is a breach as well.
//
// The built-in plugins are told by where they come from, not by name: their
// number changes from version to version.
func breaches(m message) []string {
	var i struct {
		Tools   *[]string `json:"tools"`
		Servers *[]struct {
			Name string `json:"name"`
		} `json:"mcp_servers"`
		Plugins *[]struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"plugins"`
		Mode string `json:"permissionMode"`
	}
	if err := json.Unmarshal(m.line, &i); err != nil {
		return []string{"초기화 이벤트를 읽을 수 없음"}
	}
	var out []string
	if i.Tools == nil {
		out = append(out, "도구 목록이 없음")
	} else {
		for _, t := range *i.Tools {
			if !slices.Contains(tools, t) {
				out = append(out, "도구 "+t)
			}
		}
		for _, t := range tools {
			if !slices.Contains(*i.Tools, t) {
				out = append(out, "도구 "+t+"이(가) 빠짐")
			}
		}
	}
	if i.Servers == nil {
		out = append(out, "MCP 서버 목록이 없음")
	} else {
		for _, s := range *i.Servers {
			out = append(out, "MCP 서버 "+s.Name)
		}
	}
	if i.Plugins == nil {
		out = append(out, "플러그인 목록이 없음")
	} else {
		for _, p := range *i.Plugins {
			if !strings.HasSuffix(p.Source, "@builtin") {
				out = append(out, "플러그인 "+p.Name)
			}
		}
	}
	if i.Mode != "dontAsk" {
		out = append(out, fmt.Sprintf("권한 방식 %q", i.Mode))
	}
	return out
}

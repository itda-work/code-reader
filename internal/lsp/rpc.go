package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

// ErrClosed means the connection to the server has ended.
var ErrClosed = errors.New("lsp: connection closed")

// ResponseError is an error answer from the server.
type ResponseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *ResponseError) Error() string { return fmt.Sprintf("lsp: %s (%d)", e.Message, e.Code) }

// Codes worth telling apart.
const (
	codeMethodNotFound  = -32601
	codeContentModified = -32801
	codeRequestCanceled = -32800
)

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *ResponseError   `json:"error,omitempty"`
}

// Handler answers what the server sends. Request returns the result (or an
// error) for a server-to-client request; Notify takes a notification.
type Handler interface {
	Request(method string, params json.RawMessage) (any, error)
	Notify(method string, params json.RawMessage)
}

// Conn is a JSON-RPC 2.0 connection with LSP base-protocol framing
// (Content-Length headers) over a byte stream.
type Conn struct {
	w       io.Writer
	closer  io.Closer
	handler Handler

	wmu     sync.Mutex
	mu      sync.Mutex
	next    int64
	pending map[int64]chan message
	done    chan struct{}
	err     error
}

// NewConn starts reading r. closer is closed by Close (it may be nil).
func NewConn(r io.Reader, w io.Writer, closer io.Closer, h Handler) *Conn {
	c := &Conn{w: w, closer: closer, handler: h, pending: map[int64]chan message{}, done: make(chan struct{})}
	go c.readLoop(bufio.NewReaderSize(r, 64<<10))
	return c
}

// Done is closed when the stream ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close closes the underlying stream.
func (c *Conn) Close() error {
	if c.closer != nil {
		return c.closer.Close()
	}
	return nil
}

func (c *Conn) write(m message) error {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	select {
	case <-c.done:
		return ErrClosed
	default:
	}
	if _, err := fmt.Fprintf(c.w, "Content-Length: %d\r\n\r\n", len(b)); err != nil {
		return err
	}
	_, err = c.w.Write(b)
	return err
}

func rawJSON(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	return json.RawMessage(b), err
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	p, err := rawJSON(params)
	if err != nil {
		return err
	}
	return c.write(message{Method: method, Params: p})
}

// Call sends a request and waits for the answer, the context's end (which
// sends $/cancelRequest), or the end of the stream. result may be nil.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	p, err := rawJSON(params)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan message, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	raw := json.RawMessage(strconv.FormatInt(id, 10))
	if err := c.write(message{ID: &raw, Method: method, Params: p}); err != nil {
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if result != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	case <-ctx.Done():
		c.Notify("$/cancelRequest", map[string]any{"id": id})
		return ctx.Err()
	case <-c.done:
		return ErrClosed
	}
}

func (c *Conn) readLoop(r *bufio.Reader) {
	defer func() {
		c.mu.Lock()
		close(c.done)
		c.mu.Unlock()
	}()
	for {
		m, err := readMessage(r)
		if err != nil {
			c.err = err
			return
		}
		switch {
		case m.ID != nil && m.Method != "":
			go c.answer(m)
		case m.ID != nil:
			id, err := strconv.ParseInt(strings.TrimSpace(string(*m.ID)), 10, 64)
			if err != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case m.Method != "":
			if c.handler != nil {
				c.handler.Notify(m.Method, m.Params)
			}
		}
	}
}

func (c *Conn) answer(m message) {
	var res any
	var err error
	if c.handler != nil {
		res, err = c.handler.Request(m.Method, m.Params)
	} else {
		err = &ResponseError{Code: codeMethodNotFound, Message: "no handler"}
	}
	out := message{ID: m.ID}
	if err != nil {
		var re *ResponseError
		if !errors.As(err, &re) {
			re = &ResponseError{Code: -32603, Message: err.Error()}
		}
		out.Error = re
	} else {
		b, merr := json.Marshal(res)
		if merr != nil {
			b = []byte("null")
		}
		out.Result = b
	}
	c.write(out)
}

// maxMessage bounds one message, so a broken server cannot make the app
// allocate without limit.
const maxMessage = 256 << 20

func readMessage(r *bufio.Reader) (message, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return message{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if length < 0 {
				continue // tolerate stray blank lines before a header
			}
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return message{}, fmt.Errorf("lsp: bad header %q", line)
		}
		if strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 0 || n > maxMessage {
				return message{}, fmt.Errorf("lsp: bad length %q", v)
			}
			length = n
		}
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return message{}, err
	}
	var m message
	if err := json.Unmarshal(buf, &m); err != nil {
		return message{}, fmt.Errorf("lsp: bad message: %w", err)
	}
	return m, nil
}

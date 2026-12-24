package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
	"github.com/itda-work/code-reader/internal/watch"
)

// State is where a server is.
type State string

const (
	StateUntrusted State = "untrusted" // folder not trusted: not started
	StateMissing   State = "missing"   // server or a tool it needs not found
	StateStarting  State = "starting"  // process started, initialize not answered
	StateIndexing  State = "indexing"  // loading the project or indexing
	StateReady     State = "ready"     // answers are complete
	StateUnknown   State = "unknown"   // running, no readiness signal known
	StateRestart   State = "restarting"
	StateFailed    State = "failed"
	StateStopped   State = "stopped"
)

// Status is what the screen and the reader tools see of a server.
type Status struct {
	Lang      Lang      `json:"lang"`
	Server    string    `json:"server"`
	Command   string    `json:"command,omitempty"` // resolved path
	State     State     `json:"state"`
	Readiness Readiness `json:"readiness,omitempty"`
	Message   string    `json:"message,omitempty"` // what is wrong or missing
	Fix       string    `json:"fix,omitempty"`     // a command the user can run (never run by the app)
	Install   string    `json:"install,omitempty"`
	Restarts  int       `json:"restarts"`
	Gen       int       `json:"gen"` // grows with every state change
}

// Timeouts.
var (
	InitTimeout    = 60 * time.Second
	RequestTimeout = 20 * time.Second
	ShutdownGrace  = 2 * time.Second
	MaxBackoff     = 60 * time.Second
	FirstBackoff   = 500 * time.Millisecond
)

// ErrTimeout is returned when the server did not answer in time.
var ErrTimeout = errors.New("lsp: the language server did not answer in time")

type doc struct {
	version int
	hash    string
	used    time.Time
	kept    bool // open for its project (anchors.go), not closed for others
}

// maxOpenDocs is how many files are kept open in a server at once, besides
// those kept for their project.
const maxOpenDocs = 32

// Server keeps one language server running for one (folder, language).
type Server struct {
	spec     Spec
	command  string
	tools    map[string]string
	repo     *repo.Repo
	trust    *trust.Store
	cacheDir string
	log      *serverLog
	onStatus func(Status)
	// onProblems is told when the server wants to be asked for errors again
	onProblems atomic.Pointer[func()]

	// telling is held from reading an open file until the server was told of it: a
	// second question about a file must not go out before its didOpen, and a text
	// read earlier must not be told after a later one. Taken before mu.
	telling sync.Mutex

	mu       sync.Mutex
	cond     *sync.Cond
	status   Status
	conn     *Conn
	proc     *process
	caps     map[string]json.RawMessage
	docs     map[string]*doc
	watchers map[string][]glob // registration id -> patterns
	loading  string            // token of the progress that says the project did not load (gopls)
	running  context.Context   // ends with the process
	seen     *survey           // of the projects (anchors.go)
	looks    chan struct{}     // closed when the look after a change is over; nil: none runs
	more     bool              // files changed since that look began
	renewal  renewal           // rust-analyzer (renew.go)
	stopped  bool
	stopCh   chan struct{}
	done     chan struct{}

	dropped func() bool // the manager has let go of it; nil in some tests
	builds  *builds     // the manager's

	badConfigs map[string]string // tsconfig (absolute) -> what may be missing, under mu
	svelte     atomic.Bool       // the folder has .svelte files
}

func newServer(spec Spec, command string, tools map[string]string, r *repo.Repo, t *trust.Store, cacheDir string, logf *serverLog, times *builds, onStatus func(Status)) *Server {
	s := &Server{spec: spec, command: command, tools: tools, repo: r, trust: t, cacheDir: cacheDir, log: logf,
		onStatus: onStatus, docs: map[string]*doc{}, watchers: map[string][]glob{},
		badConfigs: map[string]string{}, builds: times, stopCh: make(chan struct{}), done: make(chan struct{})}
	s.cond = sync.NewCond(&s.mu)
	s.status = Status{Lang: spec.Lang, Server: spec.Name, Command: command, State: StateStarting, Readiness: spec.Readiness}
	go s.supervise()
	return s
}

// Status returns the current status.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Server) setLocked(state State, msg, fix string) {
	if s.status.State == state && s.status.Message == msg && s.status.Fix == fix {
		return
	}
	s.status.State, s.status.Message, s.status.Fix = state, msg, fix
	s.status.Gen++
	st := s.status
	s.cond.Broadcast()
	if s.onStatus != nil {
		go s.onStatus(st)
	}
}

func (s *Server) set(state State, msg, fix string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setLocked(state, msg, fix)
}

// WaitSettled waits until the server is ready, has no readiness signal, or
// cannot answer, or until ctx ends. It returns the status then.
func (s *Server) WaitSettled(ctx context.Context) Status {
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for ctx.Err() == nil {
		switch s.status.State {
		case StateReady, StateUnknown, StateFailed, StateStopped, StateMissing, StateUntrusted:
			return s.status
		}
		s.cond.Wait()
	}
	return s.status
}

// Stop shuts the server down and waits for it.
func (s *Server) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		<-s.done
		return
	}
	s.stopped = true
	close(s.stopCh)
	s.mu.Unlock()
	<-s.done
}

func (s *Server) supervise() {
	defer close(s.done)
	backoff := FirstBackoff
	for {
		started := time.Now()
		err := s.runOnce()
		s.mu.Lock()
		stopped := s.stopped
		s.mu.Unlock()
		if stopped {
			s.set(StateStopped, "", "")
			return
		}
		if errors.Is(err, ErrNotTrusted) {
			s.set(StateUntrusted, "", "")
			return
		}
		if time.Since(started) > 2*MaxBackoff {
			backoff = FirstBackoff
		}
		s.mu.Lock()
		s.status.Restarts++
		s.setLocked(StateRestart, fmt.Sprintf("언어 서버가 멈췄습니다 (%v). %s 뒤에 다시 띄웁니다.", errText(err), backoff.Round(100*time.Millisecond)), "")
		s.mu.Unlock()
		select {
		case <-s.stopCh:
			s.set(StateStopped, "", "")
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > MaxBackoff {
			backoff = MaxBackoff
		}
	}
}

func errText(err error) string {
	if err == nil {
		return "끝남"
	}
	return err.Error()
}

// handler answers the server.
type handler struct{ s *Server }

func (h handler) Request(method string, params json.RawMessage) (any, error) {
	s := h.s
	switch method {
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		json.Unmarshal(params, &p)
		conf := s.spec.Config(s.cacheDir)
		out := make([]any, len(p.Items))
		for i, it := range p.Items {
			out[i] = section(conf, it.Section, s.spec.Name)
		}
		return out, nil
	case "client/registerCapability":
		var p struct {
			Registrations []struct {
				ID              string          `json:"id"`
				Method          string          `json:"method"`
				RegisterOptions json.RawMessage `json:"registerOptions"`
			} `json:"registrations"`
		}
		json.Unmarshal(params, &p)
		for _, r := range p.Registrations {
			if r.Method != "workspace/didChangeWatchedFiles" {
				continue
			}
			var o struct {
				Watchers []struct {
					GlobPattern json.RawMessage `json:"globPattern"`
				} `json:"watchers"`
			}
			json.Unmarshal(r.RegisterOptions, &o)
			var gs []glob
			for _, w := range o.Watchers {
				if g, ok := parseGlobPattern(w.GlobPattern, s.repo.Path()); ok {
					gs = append(gs, g)
				}
			}
			s.mu.Lock()
			s.watchers[r.ID] = gs
			s.mu.Unlock()
		}
		return nil, nil
	case "client/unregisterCapability":
		var p struct {
			Unregisterations []struct {
				ID string `json:"id"`
			} `json:"unregisterations"`
		}
		json.Unmarshal(params, &p)
		s.mu.Lock()
		for _, u := range p.Unregisterations {
			delete(s.watchers, u.ID)
		}
		s.mu.Unlock()
		return nil, nil
	case "window/workDoneProgress/create", "window/showMessageRequest", "workspace/codeLens/refresh",
		"workspace/semanticTokens/refresh", "workspace/inlayHint/refresh":
		return nil, nil
	case "workspace/diagnostic/refresh":
		if f := s.onProblems.Load(); f != nil {
			go (*f)()
		}
		return nil, nil
	case "workspace/workspaceFolders":
		return []any{s.folder()}, nil
	}
	return nil, &ResponseError{Code: codeMethodNotFound, Message: "not supported: " + method}
}

// section picks a dotted section out of conf. rust-analyzer asks for
// "rust-analyzer"; ty asks for "ty".
func section(conf map[string]any, sec, server string) any {
	if sec == "" || sec == server {
		return conf
	}
	cur := any(conf)
	for _, part := range strings.Split(strings.TrimPrefix(sec, server+"."), ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

func (h handler) Notify(method string, params json.RawMessage) {
	s := h.s
	switch method {
	case "experimental/serverStatus":
		if s.spec.Readiness != ReadyQuiescent {
			return
		}
		var p struct {
			Health    string `json:"health"`
			Quiescent bool   `json:"quiescent"`
			Message   string `json:"message"`
		}
		json.Unmarshal(params, &p)
		msg, fix := "", ""
		if p.Health != "ok" && p.Message != "" {
			msg, fix = explainRust(p.Message)
		}
		s.said(p.Quiescent, msg, fix, macrosToBuild(p.Message))
	case "$/progress":
		if s.spec.Lang == Go {
			s.goProgress(params)
		}
	case "textDocument/publishDiagnostics":
		if s.spec.Projects != nil {
			s.configChecked(params)
		}
	}
}

// goProgress keeps why gopls could not load the project. It says so with a piece
// of work that lasts until the project loads.
func (s *Server) goProgress(params json.RawMessage) {
	var p struct {
		Token json.RawMessage `json:"token"`
		Value struct {
			Kind    string `json:"kind"`
			Title   string `json:"title"`
			Message string `json:"message"`
		} `json:"value"`
	}
	json.Unmarshal(params, &p)
	s.mu.Lock()
	defer s.mu.Unlock()
	token := string(p.Token)
	switch {
	case p.Value.Kind == "begin" && p.Value.Title == "Error loading workspace":
		s.loading = token
		msg, fix := explainGo(p.Value.Message)
		s.setLocked(s.status.State, msg, fix)
	case p.Value.Kind == "report" && token == s.loading && p.Value.Message != "":
		msg, fix := explainGo(p.Value.Message)
		s.setLocked(s.status.State, msg, fix)
	case p.Value.Kind == "end" && token == s.loading:
		s.loading = ""
		s.setLocked(s.status.State, "", "")
	}
}

var goModLine = regexp.MustCompile(`go\.(mod|work):\d+`) // where in the file it is wrong

// explainGo turns gopls's message into what is missing and the command the user
// can run. The app never runs it.
func explainGo(m string) (string, string) {
	switch {
	case strings.Contains(m, "requires go >="), strings.Contains(m, "GOTOOLCHAIN=local"):
		return "go.mod가 이 기기에 깔린 것보다 새 Go를 바랍니다. 앱은 Go를 내려받지 않으므로 정의와 사용처를 찾지 못합니다.", "brew upgrade go"
	case strings.Contains(m, "inconsistent vendoring"):
		return "vendor 폴더가 go.mod와 맞지 않습니다. 앱은 고치지 않으므로 정의와 사용처를 찾지 못합니다.", "go mod vendor"
	case strings.Contains(m, "errors parsing go."), goModLine.MatchString(m):
		return "go.mod나 go.work를 읽지 못했습니다: " + clip(m), "go mod edit -json"
	}
	// The command shows go's own explanation; it changes nothing.
	return "언어 서버가 프로젝트를 다 읽지 못했습니다: " + clip(m), "go list -m"
}

func clip(m string) string {
	if r := []rune(m); len(r) > 600 {
		return string(r[:600]) + "…"
	}
	return m
}

// explainRust turns rust-analyzer's health message into what is missing and
// the command the user can run. The app never runs it.
func explainRust(m string) (string, string) {
	switch {
	case macrosToBuild(m): // the app has it do so (renew.go)
		return macrosChangedWhy, ""
	case strings.Contains(m, "cannot create the lock file") || strings.Contains(m, "lock file") && strings.Contains(m, "--locked"):
		if strings.Contains(m, "needs to be updated") {
			return "Cargo.lock이 Cargo.toml과 맞지 않습니다. 앱은 Cargo.lock을 고치지 않으므로 의존성 분석이 빠집니다.", "cargo update --workspace --offline"
		}
		return "Cargo.lock이 없습니다. 앱은 Cargo.lock을 만들지 않으므로 의존성 분석이 빠집니다.", "cargo generate-lockfile"
	case strings.Contains(m, "--offline") || strings.Contains(m, "offline") && (strings.Contains(m, "download") || strings.Contains(m, "registry") || strings.Contains(m, "failed to get")):
		return "의존성이 이 기기에 내려받아져 있지 않습니다. 앱은 네트워크로 나가지 않으므로 의존성 분석이 빠집니다.", "cargo fetch"
	case strings.Contains(m, "rustc") && strings.Contains(m, "not found"), strings.Contains(m, "cargo") && strings.Contains(m, "not found"):
		return "cargo 또는 rustc를 찾지 못했습니다.", "brew install rust"
	}
	if len(m) > 600 {
		m = m[:600] + "…"
	}
	// The command shows cargo's own explanation; it changes nothing.
	return "언어 서버가 프로젝트를 다 읽지 못했습니다: " + m, "cargo metadata --format-version 1 --locked --offline"
}

func (s *Server) folder() map[string]string {
	return map[string]string{"uri": fileURI(s.repo.Path()), "name": s.repo.Name()}
}

func fileURI(p string) string {
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func uriPath(u string) (string, bool) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "file" || pu.Path == "" {
		return "", false
	}
	return filepath.Clean(pu.Path), true
}

func (s *Server) env() []string {
	dirs := []string{filepath.Dir(s.command)}
	for _, t := range s.spec.Tools {
		if p := s.tools[t]; p != "" {
			dirs = append(dirs, filepath.Dir(p))
		}
	}
	dirs = append(dirs, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	seen := map[string]bool{}
	var uniq []string
	for _, d := range dirs {
		if !seen[d] {
			seen[d] = true
			uniq = append(uniq, d)
		}
	}
	env := baseEnv(uniq)
	if s.spec.Env != nil {
		env = append(env, s.spec.Env(s.cacheDir, s.tools)...)
	}
	return env
}

// runOnce starts the server, initializes it and serves until it ends.
func (s *Server) runOnce() error {
	if err := os.MkdirAll(s.cacheDir, 0o700); err != nil {
		return err
	}
	s.set(StateStarting, "", "")
	tail := &tailWriter{}
	logw := s.log.open() // trimmed to its end when over the limit
	defer logw.Close()
	p, err := spawn(s.trust, s.repo.Path(), s.command, s.spec.Args, s.env(), io.MultiWriter(logw, tail))
	if err != nil {
		return err
	}
	withTail := func(err error) error {
		if last := tail.last(); last != "" {
			return fmt.Errorf("%w: %s", err, last)
		}
		return err
	}
	running, ended := context.WithCancel(context.Background())
	defer ended()
	conn := NewConn(p.stdout, p.stdin, p.stdin, handler{s})
	s.mu.Lock()
	s.conn, s.proc = conn, p
	s.caps, s.seen, s.loading, s.running = nil, nil, "", running
	s.looks, s.more, s.renewal = nil, false, renewal{texts: map[string]string{}}
	clear(s.badConfigs)
	for id := range s.watchers {
		delete(s.watchers, id)
	}
	for k := range s.docs {
		delete(s.docs, k)
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.conn = nil
		s.proc = nil
		s.renewal.over()
		s.mu.Unlock()
		p.kill(0)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), InitTimeout)
	defer cancel()
	go func() {
		select {
		case <-s.stopCh:
			cancel()
		case <-conn.Done():
		case <-ctx.Done():
		}
	}()
	var init struct {
		Capabilities map[string]json.RawMessage `json:"capabilities"`
		ServerInfo   struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	params := map[string]any{
		"processId":             os.Getpid(),
		"clientInfo":            map[string]string{"name": "code-reader"},
		"rootUri":               fileURI(s.repo.Path()),
		"rootPath":              s.repo.Path(),
		"workspaceFolders":      []any{s.folder()},
		"initializationOptions": s.spec.Config(s.cacheDir),
		"capabilities":          clientCapabilities,
	}
	if err := conn.Call(ctx, "initialize", params, &init); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ErrTimeout
		}
		if errors.Is(err, context.Canceled) {
			return nil
		}
		select {
		case <-p.exited:
		case <-time.After(200 * time.Millisecond):
		}
		return withTail(err)
	}
	s.mu.Lock()
	s.caps = init.Capabilities
	s.mu.Unlock()
	conn.Notify("initialized", map[string]any{})
	s.mu.Lock()
	switch s.spec.Readiness {
	case ReadyQuiescent:
		if s.status.State == StateStarting {
			s.setLocked(StateIndexing, s.status.Message, s.status.Fix)
		}
	case ReadyFirstAnswer:
		s.setLocked(StateIndexing, "", "")
		go func() { // no RequestTimeout: a big project takes longer
			s.firstLook(func() { s.lookGo(running) })
			err := conn.Call(running, "workspace/symbol", map[string]any{"query": "code-reader"}, nil)
			if running.Err() == nil && !errors.Is(err, ErrClosed) {
				s.loaded()
			}
		}()
	case ReadyOnDemand:
		if !s.surveys() {
			s.setLocked(StateReady, "", "")
			break
		}
		s.setLocked(StateIndexing, "", "")
		go func() {
			ctx, cancel := context.WithTimeout(running, surveyTime)
			defer cancel()
			if s.firstLook(func() { s.look(ctx) }); running.Err() == nil {
				s.loaded()
			}
		}()
	default:
		s.setLocked(StateUnknown, "", "")
	}
	s.mu.Unlock()

	select {
	case <-s.stopCh:
		ended()
		sctx, scancel := context.WithTimeout(context.Background(), ShutdownGrace)
		conn.Call(sctx, "shutdown", nil, nil)
		scancel()
		conn.Notify("exit", nil)
		select {
		case <-p.exited:
		case <-time.After(ShutdownGrace):
		}
		return nil
	case <-conn.Done():
		return withTail(errors.New("연결이 끊김"))
	case <-p.exited:
		return withTail(errors.New("프로세스가 끝남"))
	}
}

// loaded makes a server ready that was asked, or looked after, until it held the
// project. What is wrong with the project is kept.
func (s *Server) loaded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.State != StateIndexing {
		return
	}
	msg, fix := s.status.Message, s.status.Fix
	if s.spec.Projects != nil {
		msg = s.configNote("")
	}
	s.setLocked(StateReady, msg, fix)
}

// holds reports whether the server makes every question wait until the project
// is loaded, and it is not yet.
func (s *Server) holds() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spec.Readiness == ReadyFirstAnswer && (s.status.State == StateStarting || s.status.State == StateIndexing)
}

// tailWriter keeps the last bytes a server wrote to stderr, to say why it died.
type tailWriter struct {
	mu  sync.Mutex
	buf []byte
}

func (w *tailWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, b...)
	if len(w.buf) > 4096 {
		w.buf = w.buf[len(w.buf)-4096:]
	}
	return len(b), nil
}

func (w *tailWriter) last() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(w.buf)), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if len(l) > 300 {
		l = l[:300] + "…"
	}
	return l
}

// The names of LSP 3.17. tsc gives only tokens whose name the client knows, so
// none for an empty list; the other servers give what they have.
var (
	tokenTypes = []string{"namespace", "type", "class", "enum", "interface", "struct", "typeParameter", "parameter",
		"variable", "property", "enumMember", "event", "function", "method", "macro", "keyword", "modifier", "comment",
		"string", "number", "regexp", "operator", "decorator"}
	tokenModifiers = []string{"declaration", "definition", "readonly", "static", "deprecated", "abstract", "async",
		"modification", "documentation", "defaultLibrary"}
)

var clientCapabilities = map[string]any{
	"general": map[string]any{"positionEncodings": []string{"utf-16"}},
	"window":  map[string]any{"workDoneProgress": true},
	"workspace": map[string]any{
		"configuration":          true,
		"workspaceFolders":       true,
		"didChangeWatchedFiles":  map[string]any{"dynamicRegistration": true, "relativePatternSupport": true},
		"symbol":                 map[string]any{"dynamicRegistration": false},
		"didChangeConfiguration": map[string]any{"dynamicRegistration": false},
		"diagnostics":            map[string]any{"refreshSupport": true},
	},
	"textDocument": map[string]any{
		"synchronization": map[string]any{"dynamicRegistration": false, "didSave": false},
		"definition":      map[string]any{"linkSupport": true},
		"implementation":  map[string]any{"linkSupport": true},
		"references":      map[string]any{},
		"callHierarchy":   map[string]any{"dynamicRegistration": false},
		"typeHierarchy":   map[string]any{"dynamicRegistration": false},
		"documentSymbol":  map[string]any{"hierarchicalDocumentSymbolSupport": true},
		"inlayHint":       map[string]any{"dynamicRegistration": false},
		"diagnostic":      map[string]any{"dynamicRegistration": false},
		"semanticTokens": map[string]any{
			"dynamicRegistration":     false,
			"requests":                map[string]any{"full": true, "range": false},
			"tokenTypes":              tokenTypes,
			"tokenModifiers":          tokenModifiers,
			"formats":                 []string{"relative"},
			"multilineTokenSupport":   false,
			"overlappingTokenSupport": false,
		},
		"hover":             map[string]any{"dynamicRegistration": false, "contentFormat": []string{"markdown", "plaintext"}},
		"documentHighlight": map[string]any{"dynamicRegistration": false},
	},
	"experimental": map[string]any{"serverStatusNotification": true},
}

// call sends a request to the running server, retrying when the server says
// the content was modified under it (rust-analyzer does while loading).
func (s *Server) call(ctx context.Context, method string, params, result any) error {
	for attempt := 0; ; attempt++ {
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		if conn == nil {
			return ErrClosed
		}
		cctx, cancel := context.WithTimeout(ctx, RequestTimeout)
		err := conn.Call(cctx, method, params, result)
		cancel()
		var re *ResponseError
		if errors.As(err, &re) && (re.Code == codeContentModified || re.Code == codeRequestCanceled) && attempt < 5 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return ErrTimeout
		}
		return err
	}
}

func (s *Server) connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn != nil && s.caps != nil
}

// hasCap reports whether the server announced a capability.
func (s *Server) hasCap(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.caps[name]
	return ok && string(v) != "false" && string(v) != "null"
}

// uri names a file for the server: relative in the folder, absolute outside.
func (s *Server) uri(name string) string {
	if filepath.IsAbs(name) {
		return fileURI(name)
	}
	return fileURI(filepath.Join(s.repo.Path(), name))
}

// Open makes sure rel is open in the server with its current content on disk,
// read through repo.Read.
func (s *Server) Open(rel string) error { return s.open(rel, false) }

// open is Open; with keep the file stays open whatever else is opened.
func (s *Server) open(rel string, keep bool) error {
	return s.give(rel, keep, func() (repo.File, error) { return s.repo.Read(rel) })
}

// give makes sure that a file is open in the server with the content that read
// gives. name is as uri takes it: a library's file is read by the manager
// (prepareAny).
func (s *Server) give(name string, keep bool, read func() (repo.File, error)) error {
	s.telling.Lock()
	defer s.telling.Unlock()
	f, err := read()
	if err != nil || f.Kind != repo.KindText {
		return err
	}
	s.mu.Lock()
	conn := s.conn
	if conn == nil {
		s.mu.Unlock()
		return ErrClosed
	}
	d := s.docs[name]
	uri := s.uri(name)
	var notify func() error
	switch {
	case d == nil:
		d = &doc{version: 1, hash: f.Hash}
		s.docs[name] = d
		notify = func() error {
			return conn.Notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
				"uri": uri, "languageId": s.spec.Lang.languageID(name), "version": 1, "text": f.Content}})
		}
	case d.hash != f.Hash:
		d.version++
		d.hash = f.Hash
		v := d.version
		notify = func() error {
			return conn.Notify("textDocument/didChange", map[string]any{
				"textDocument":   map[string]any{"uri": uri, "version": v},
				"contentChanges": []any{map[string]any{"text": f.Content}}})
		}
	}
	d.used = time.Now()
	d.kept = d.kept || keep
	var closeOld []string
	if free := s.freeDocsLocked(name); len(free) >= maxOpenDocs {
		closeOld = free[:len(free)-maxOpenDocs+1]
		for _, o := range closeOld {
			delete(s.docs, o)
		}
	}
	s.mu.Unlock()
	if notify != nil {
		if err := notify(); err != nil {
			return err
		}
	}
	for _, o := range closeOld {
		conn.Notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": s.uri(o)}})
	}
	return nil
}

// freeDocsLocked are the open files besides rel that may be closed, the one not
// used for the longest time first.
func (s *Server) freeDocsLocked(rel string) []string {
	var out []string
	for k, d := range s.docs {
		if k != rel && !d.kept {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return s.docs[out[i]].used.Before(s.docs[out[j]].used) })
	return out
}

// FilesChanged tells the server about changes on disk: open files get their
// new content, and every change that matches a pattern the server registered
// goes out as workspace/didChangeWatchedFiles. What it returns is as of lookAgain.
func (s *Server) FilesChanged(changes []watch.Change) <-chan struct{} {
	s.telling.Lock()
	s.mu.Lock()
	conn := s.conn
	var pats []glob
	for _, gs := range s.watchers {
		pats = append(pats, gs...)
	}
	var reopen, gone []string
	// A deleted file is closed, else the server goes on with its text. Not for
	// rust-analyzer, which then loads the whole folder again, nor for ty: the
	// module pictures leave out what is at missing files (modMissing).
	closes := s.spec.Lang != Rust && s.spec.Lang != Python
	for _, c := range changes {
		if s.docs[c.Path] != nil && c.Kind == watch.Deleted && closes {
			delete(s.docs, c.Path)
			gone = append(gone, c.Path)
		} else if s.docs[c.Path] != nil {
			reopen = append(reopen, c.Path)
		}
	}
	s.mu.Unlock()
	if conn != nil {
		for _, rel := range gone {
			conn.Notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": s.uri(rel)}})
		}
	}
	s.telling.Unlock()
	if conn == nil {
		return nil
	}
	for _, rel := range reopen {
		s.Open(rel)
	}
	var events []any
	for _, c := range changes {
		abs := filepath.Join(s.repo.Path(), c.Path)
		for _, g := range pats {
			if g.match(abs) {
				events = append(events, map[string]any{"uri": fileURI(abs), "type": int(c.Kind)})
				break
			}
		}
	}
	if len(events) > 0 {
		conn.Notify("workspace/didChangeWatchedFiles", map[string]any{"changes": events})
	}
	if s.spec.Readiness == ReadyQuiescent {
		s.renewAfter(changes)
	}
	if s.surveys() {
		return s.lookAgain(changes)
	}
	return nil
}

// Package lsp runs language servers for an opened folder and asks them where
// things are defined and used.
//
// One process per (folder, language), started late (when the first file of
// that language is viewed) and only for a folder the user trusts: spawn, in
// spawn.go, is the only place that starts one and it checks the trust store
// itself. The same spawn runs cargo check (check.go), which finds the errors in
// Rust. Answers are candidates: every location a server gives goes through
// repo.Locate, the same rules as repo.Read. Inside the folder it becomes a
// relative name; outside it is only named, unless it is a library's source file
// that the app may open (outside.go).
//
// The questions return plain values that know nothing of the screen, so the
// reader tools and later slices can use them as they are.
package lsp

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/trust"
	"github.com/itda-work/code-reader/internal/watch"
)

// Options configure a Manager.
type Options struct {
	Repo     *repo.Repo
	Trust    *trust.Store
	CacheDir string // the app's cache folder for this machine; servers get a folder below it
	Servers  map[string]settings.LanguageServer
	Finder   *Finder // nil: DefaultFinder
	OnStatus func(Status)
	// OnChanged is told, after the server of a language was given disk
	// changes, which files (relative paths) they were, so open answers can
	// be asked again.
	OnChanged func(Changed)
	// OnModules is told how far the module index of a language is (modules.go).
	OnModules func(ModProgress)
	// Problems says when errors are looked for: "auto" (also ""), "manual" or
	// "off" (settings.View). SetProblems changes it later.
	Problems string
	// OnProblems is told when Problems and FolderProblems have something new.
	OnProblems func(ProblemsMoved)
	LogDir     string        // server stderr goes to files here; "" discards it
	Interval   time.Duration // disk-change check interval; 0 is watch.TreeInterval
}

// Manager holds the servers of one opened folder.
type Manager struct {
	o      Options
	finder Finder

	mu      sync.Mutex
	servers map[Lang]*Server
	missing map[Lang]Status
	tree    *watch.Tree
	closed  bool

	counts counts  // remembered use counts (counts.go)
	marks  marks   // remembered semantic marks (overlay.go)
	rel    relMemo // remembered hierarchy items and outlines (hierarchy.go)

	out   *outside.Door // to library files outside the folder (outside.go)
	outMu sync.RWMutex  // held to let go of the servers' answers: see open

	probs  probs  // what looking for errors needs (problems.go, check.go)
	builds builds // when something was built (renew.go)

	late map[<-chan struct{}][]watch.Change // under mu: what the screen is told again when a look is over (tellLooked)

	mods     map[Lang]*modIndex // module indexes (modules.go), under mu
	modAsked atomic.Int64       // requests sent for module questions and indexes
}

// NewManager makes a manager. Nothing is started.
func NewManager(o Options) *Manager {
	f := DefaultFinder(o.Repo.Path())
	if o.Finder != nil {
		f = *o.Finder
		f.Exclude = o.Repo.Path()
	}
	m := &Manager{o: o, finder: f, servers: map[Lang]*Server{}, missing: map[Lang]Status{}, late: map[<-chan struct{}][]watch.Change{}, out: outside.New(o.Repo.Path())}
	m.probs.init(m)
	return m
}

// Trusted reports whether the folder is trusted.
func (m *Manager) Trusted() bool { return m.o.Trust.Trusted(m.o.Repo.Path()) }

// SetTrust records or takes back trust. Taking it back stops the servers and
// closes the files outside the folder that their answers opened.
func (m *Manager) SetTrust(on bool) error {
	if err := m.o.Trust.Set(m.o.Repo.Path(), on); err != nil {
		return err
	}
	if !on {
		m.stopServers()
	}
	m.emit(Status{State: StateUntrusted})
	return nil
}

func (m *Manager) emit(st Status) {
	// What was remembered about a language is forgotten when its server's
	// state changes (and for every language when trust changes).
	if st.Lang != "" {
		m.forget(st.Lang)
		// a module index holds answers of a ready server only
		if st.State != StateReady {
			m.dropMods(st.Lang)
		}
	} else {
		for _, l := range Langs {
			m.forget(l)
		}
		m.dropMods("")
	}
	if m.o.OnStatus != nil {
		m.o.OnStatus(st)
	}
	m.probs.status(st)
}

// Statuses returns the status of each language.
func (m *Manager) Statuses() []Status {
	trusted := m.Trusted()
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Status
	for _, l := range Langs {
		if s := m.servers[l]; s != nil {
			out = append(out, s.Status())
		} else if st, ok := m.missing[l]; ok {
			out = append(out, st)
		} else if !trusted {
			out = append(out, Status{Lang: l, State: StateUntrusted})
		} else {
			out = append(out, Status{Lang: l, State: StateStopped})
		}
	}
	return out
}

// Status returns the status of language l.
func (m *Manager) Status(l Lang) Status {
	for _, s := range m.Statuses() {
		if s.Lang == l {
			return s
		}
	}
	return Status{Lang: l, State: StateStopped}
}

// resolve finds the server program and its tools for l.
func (m *Manager) resolve(l Lang) (Spec, string, map[string]string, Status) {
	specs := specsFor(l, m.o.Servers)
	var miss Status
	for i, sp := range specs {
		cmd, ok := m.finder.Look(sp.Command)
		if why := refused(sp, cmd); why != "" {
			return sp, "", nil, Status{Lang: l, Server: filepath.Base(sp.Command), Command: cmd, State: StateMissing, Message: why, Install: sp.Install}
		}
		if !ok {
			if i == 0 {
				miss = Status{Lang: l, Server: sp.Name, State: StateMissing, Readiness: sp.Readiness,
					Message: "언어 서버(" + sp.Name + ")를 찾지 못했습니다.", Install: sp.Install}
			}
			continue
		}
		if sp.custom {
			sp = sp.knownAs(cmd)
		}
		if sp.Resolve != nil {
			p, err := sp.Resolve(cmd)
			if err == nil {
				if p, ok = m.finder.Look(p); !ok { // the same rule as for what was found
					err = errors.New(sp.Name + "의 실행 파일이 연 폴더 안에 있어 쓰지 않습니다.")
				}
			}
			if err != nil {
				if i == 0 {
					miss = Status{Lang: l, Server: sp.Name, Command: cmd, State: StateMissing, Readiness: sp.Readiness, Message: err.Error(), Install: sp.Install}
				}
				continue
			}
			cmd = p
		}
		tools := map[string]string{}
		for _, t := range sp.Tools {
			p, ok := m.finder.Look(t)
			if !ok {
				// beside the server: a node manager keeps both in a folder that
				// only the user's shell knows, and the settings name the server
				p, ok = m.finder.Look(filepath.Join(filepath.Dir(cmd), t))
			}
			if !ok && sp.custom { // it may not need it
				continue
			}
			if !ok {
				return sp, "", nil, Status{Lang: l, Server: sp.Name, Command: cmd, State: StateMissing, Readiness: sp.Readiness,
					Message: sp.Name + "에 필요한 " + t + " 실행 파일을 찾지 못했습니다.", Install: sp.Install}
			}
			tools[t] = p
		}
		if l == Rust && m.namesCompiler(cmd, tools) {
			return sp, "", nil, Status{Lang: l, Server: sp.Name, Command: cmd, State: StateMissing, Readiness: sp.Readiness,
				Message: ownToolchainWhy, Install: "brew install rust (rustup 밖의 cargo와 rustc는 이 파일을 따르지 않습니다)"}
		}
		return sp, cmd, tools, Status{}
	}
	return Spec{}, "", nil, miss
}

// Ensure returns the running server for l, starting it if the folder is
// trusted. The second result explains why there is none.
func (m *Manager) Ensure(l Lang) (*Server, Status) {
	if l == "" {
		return nil, Status{State: StateMissing, Message: "언어 서버가 없는 파일입니다."}
	}
	if !m.Trusted() {
		return nil, Status{Lang: l, State: StateUntrusted}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, Status{Lang: l, State: StateStopped}
	}
	if s := m.servers[l]; s != nil {
		return s, s.Status()
	}
	sp, cmd, tools, miss := m.resolve(l)
	if cmd == "" {
		m.missing[l] = miss
		go m.emit(miss)
		return nil, miss
	}
	delete(m.missing, l)
	var logf *serverLog
	if m.o.LogDir != "" {
		logf = &serverLog{path: filepath.Join(m.o.LogDir, sp.Name+".log")}
	}
	cache := filepath.Join(m.o.CacheDir, "lsp", sp.Name, cacheKey(m.o.Repo.Path()))
	s := newServer(sp, cmd, tools, m.o.Repo, m.o.Trust, cache, logf, &m.builds, m.emit)
	s.dropped = func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.servers[l] != s
	}
	again := func() { m.probs.refreshed(l) }
	s.onProblems.Store(&again)
	m.servers[l] = s
	m.followLocked() // first: what changes before its first look is not told
	if sp.Sources != nil {
		m.out.Allow(sp.Sources(thisUser(), cmd, tools, cache)...)
	}
	return s, s.Status()
}

// followLocked starts following the files on disk. m.mu is held.
func (m *Manager) followLocked() {
	if m.tree == nil && !m.closed {
		m.tree = watch.NewTree(m.o.Repo, m.o.Interval, m.relevant, m.changed)
		m.tree.Ignored = true // the servers read generated code like any other
		m.tree.Start()
	}
}

func (m *Manager) relevant(rel string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if LangOf(rel) == Svelte && !inNodeModules(rel) {
		// the folder's first .svelte file: uses in it are not among those that
		// the TypeScript server gives
		if s := m.servers[TypeScript]; s != nil && !s.svelte.Swap(true) {
			m.forget(TypeScript)
		}
	}
	for l := range m.servers {
		if l.relevant(rel) {
			return true
		}
	}
	// Servers may start after the first listing; follow every language's
	// files from the start.
	for _, l := range Langs {
		if l.relevant(rel) {
			return true
		}
	}
	return false
}

func (m *Manager) changed(changes []watch.Change) {
	m.probs.changed(changes)
	m.mu.Lock()
	servers := make(map[Lang]*Server, len(m.servers))
	for l, s := range m.servers {
		servers[l] = s
	}
	m.mu.Unlock()
	for l, s := range servers {
		var mine []watch.Change
		for _, c := range changes {
			if l.relevant(c.Path) {
				mine = append(mine, c)
			}
		}
		if len(mine) > 0 {
			if l == Rust && slices.ContainsFunc(mine, movesToolchain) && m.namesCompiler(s.command, s.tools) {
				m.letGo(l, s) // before it is told: it would run cargo again
				continue
			}
			looked := s.FilesChanged(mine)
			// after the server was told, before the screen is: a count asked
			// from now on is asked anew, and the module index asks these
			// files again (an answer waits for them)
			m.mu.Lock()
			x := m.mods[l]
			m.mu.Unlock()
			if x != nil {
				x.invalidate(mine)
			}
			if looked == nil {
				m.told(l, mine)
			} else {
				m.forget(l)
				go m.tellLooked(l, s, mine, looked)
			}
		}
	}
}

// told says to the screen what the server of l was told, when nothing that was
// remembered from before can be answered any more.
func (m *Manager) told(l Lang, changes []watch.Change) {
	m.forget(l)
	m.probs.told(l)
	if m.o.OnChanged != nil {
		paths := make([]string, len(changes))
		for i, c := range changes {
			paths[i] = c.Path
		}
		m.o.OnChanged(Changed{Lang: l, Paths: paths})
	}
}

// lookWait is how long the screen is not told of a change while the server's
// projects are looked at: mostly that is over by then, and it is told once.
const lookWait = 300 * time.Millisecond

// tellLooked tells the screen of the changes, after which s looks at its projects
// until looked is closed, and tells it again when that took longer. The follower
// of the disk goes on: other languages do not wait.
func (m *Manager) tellLooked(l Lang, s *Server, changes []watch.Change, looked <-chan struct{}) {
	tell := func(changes []watch.Change) {
		m.mu.Lock()
		current := m.servers[l] == s
		m.mu.Unlock()
		if current {
			m.told(l, changes)
		}
	}
	select {
	case <-looked:
		tell(changes)
		return
	case <-time.After(lookWait):
	}
	tell(changes)
	m.mu.Lock()
	others := m.late[looked]
	m.late[looked] = append(others, changes...)
	m.mu.Unlock()
	if others != nil { // who came first tells it for all
		return
	}
	<-looked
	m.mu.Lock()
	all := m.late[looked]
	delete(m.late, looked)
	m.mu.Unlock()
	tell(all)
}

// letGo stops the server of l, and tells why there is none now.
func (m *Manager) letGo(l Lang, s *Server) {
	m.mu.Lock()
	if m.servers[l] == s {
		delete(m.servers, l)
	}
	m.mu.Unlock()
	s.Stop()
	m.Ensure(l)
}

// forget drops what is remembered about language l (use counts, semantic
// marks, hierarchy items).
func (m *Manager) forget(l Lang) {
	m.counts.bump(l)
	m.marks.bump(l)
	m.rel.bump(l)
}

// Changed says which files of a language changed on disk and were passed to
// its server.
type Changed struct {
	Lang  Lang     `json:"lang"`
	Paths []string `json:"paths"`
}

// TreeStats reports the disk-change follower's last check.
func (m *Manager) TreeStats() watch.TreeStats {
	m.mu.Lock()
	t := m.tree
	m.mu.Unlock()
	if t == nil {
		return watch.TreeStats{}
	}
	return t.Stats()
}

// CheckDisk runs one disk-change check now (for tests).
func (m *Manager) CheckDisk() { m.checkDisk(context.Background()) }

// checkDisk has what changed on disk until now told of.
func (m *Manager) checkDisk(ctx context.Context) {
	m.mu.Lock()
	t := m.tree
	m.mu.Unlock()
	if t != nil {
		t.Check(ctx)
	}
}

// Viewed is called when the screen shows rel: the server of its language is
// started (if trusted) and the file opened in it.
func (m *Manager) Viewed(rel string) {
	s, _ := m.Ensure(LangOf(rel))
	if s == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), InitTimeout)
		defer cancel()
		m.whenConnected(ctx, s)
		s.Open(rel)
	}()
}

// whenConnected waits until the server has answered initialize.
func (m *Manager) whenConnected(ctx context.Context, s *Server) {
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for ctx.Err() == nil {
		if s.caps != nil && s.conn != nil {
			return
		}
		switch s.status.State {
		case StateFailed, StateStopped, StateUntrusted, StateMissing:
			return
		}
		s.cond.Wait()
	}
}

// Running lists the languages whose server has been started.
func (m *Manager) Running() []Lang {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Lang
	for _, l := range Langs {
		if m.servers[l] != nil {
			out = append(out, l)
		}
	}
	return out
}

// WaitSettled waits until the server for l is ready (or cannot be) and
// returns its status. It starts the server if needed.
func (m *Manager) WaitSettled(ctx context.Context, l Lang) Status {
	s, st := m.Ensure(l)
	if s == nil {
		return st
	}
	return s.WaitSettled(ctx)
}

func (m *Manager) stopServers() {
	m.dropMods("")
	m.probs.drop()
	m.mu.Lock()
	servers := m.servers
	m.servers = map[Lang]*Server{}
	tree := m.tree
	m.tree = nil
	m.mu.Unlock()
	m.forgetOutside()
	if tree != nil {
		tree.Stop()
	}
	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Add(1)
		go func() { defer wg.Done(); s.Stop() }()
	}
	wg.Wait()
}

// Close stops every server. The manager cannot be used afterwards.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.probs.check.close()
	m.stopServers()
	m.out.Close()
}

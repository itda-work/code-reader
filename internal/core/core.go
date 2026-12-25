// Package core is everything the screen can ask of the app, with no knowledge
// of the shell. The Wails binding (main package) and the test harness
// (tools/harness) both wrap it.
package core

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/search"
	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/trust"
	"github.com/itda-work/code-reader/internal/watch"
)

// EventFileChanged is emitted with FileChanged when the open file changes on disk.
const EventFileChanged = "file:changed"

// FileChanged is the payload of EventFileChanged.
type FileChanged struct {
	Path string `json:"path"`
}

// Emitter sends an event to the screen.
type Emitter interface {
	Emit(name string, data any)
}

// ErrNoRepo is returned by calls that need an open repository.
var ErrNoRepo = errors.New("no repository is open")

// listTimeout bounds one file listing.
const listTimeout = 60 * time.Second

// AppInfo is static information for the screen.
type AppInfo struct {
	Name          string `json:"name"`
	InitialRepo   string `json:"initialRepo"`   // from the command line, "" if none
	SettingsError string `json:"settingsError"` // settings file problem, "" if fine
	Reopen        string `json:"reopen"`        // the folder to open by itself, "" for none: show the recent ones
}

// RepoInfo describes the open repository.
type RepoInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// TypographyInfo is the profile plus the font actually found.
type TypographyInfo struct {
	Profile settings.Typography `json:"profile"`
	Font    fonts.Choice        `json:"font"`
}

// Options configure a Core.
type Options struct {
	Name           string            // app name shown on screen
	DataDir        string            // settings folder
	Args           []string          // command-line arguments after the program name
	FontCandidates []fonts.Candidate // nil means the usual places for this user
	WatchInterval  time.Duration
	TreeInterval   time.Duration // how often language-relevant files are checked for changes
	Finder         *lsp.Finder   // nil: look for language servers in the usual places
	ConfirmTrust   ConfirmTrust  // asks the user before a folder is trusted; nil: no folder can be trusted
	PickFolder     PickFolder    // the folder dialog; nil: nothing can be picked
}

// Core holds the open repository and settings.
type Core struct {
	name    string
	store   *settings.Store
	initial string
	setErr  string
	emit    Emitter
	watcher *watch.Watcher
	side    *watch.Watcher // the file in the side pane
	reopen  string         // the folder to open at the start
	trust   *trust.Store
	dataDir string
	opts    Options
	asking  atomic.Bool // the user is being asked whether to trust a folder

	// Requests to open a folder can overlap: asks numbers them, and opened is the
	// last one that was opened. opens is held while a folder takes the place of
	// another.
	asks   atomic.Int64
	opens  sync.Mutex
	opened int64
	open   func(dir string) (*repo.Repo, error) // repo.Open; a test makes it slow
	named  chan struct{}                        // closed once the folder of the command line is in chosen; nil: none was named

	mu      sync.Mutex
	repo    *repo.Repo
	lsp     *lsp.Manager
	who     *author.Reader
	chat    *chat.Chat
	inbox   *changes.Inbox
	reasons *chat.Reasons
	places  *places.Store
	typo    TypographyInfo
	chosen  []string // real paths of the folders the user named in this run
	// opening is the folder written down as being opened, "" once it is drawn
	opening string
	// problems is View.Problems where it could not be saved, "" otherwise
	problems string

	searchID   int
	searchStop context.CancelFunc
}

// New builds a Core. emit may be nil until SetEmitter is called.
//
// The window comes up after it, so it does not wait for the disk of a folder:
// one on a drive that does not answer would keep the app from starting.
func New(o Options) *Core {
	c := &Core{name: o.Name, store: settings.NewStore(o.DataDir), trust: trust.NewStore(o.DataDir), dataDir: o.DataDir, opts: o, open: repo.Open}
	st, err := c.store.Load()
	if err != nil {
		c.setErr = err.Error()
	}
	cands := o.FontCandidates
	if cands == nil {
		home, _ := os.UserHomeDir()
		cands = fonts.Candidates(home)
	}
	c.typo = TypographyInfo{
		Profile: st.Typography,
		Font:    fonts.Locate(st.Typography.FontFamily, st.Typography.FontPath, cands),
	}
	for _, a := range o.Args {
		if a != "" && a[0] != '-' {
			c.initial = a
			c.named = make(chan struct{})
			go func() {
				c.choose(realPath(a))
				close(c.named)
			}()
			break
		}
	}
	changed := func(p string) {
		if c.emit != nil {
			c.emit.Emit(EventFileChanged, FileChanged{Path: p})
		}
	}
	c.watcher = watch.New(o.WatchInterval, changed)
	c.side = watch.New(o.WatchInterval, changed)
	c.reopen = c.lastFolder(st)
	return c
}

// SetEmitter sets where events go. Call before the screen starts.
func (c *Core) SetEmitter(e Emitter) { c.emit = e }

// FontChoice is used by the font middleware.
func (c *Core) FontChoice() fonts.Choice {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.typo.Font
}

// Info returns static information.
func (c *Core) Info() AppInfo {
	in := AppInfo{Name: c.name, InitialRepo: c.initial, SettingsError: c.setErr}
	if c.current() == nil {
		in.Reopen = c.reopen
	}
	return in
}

// Typography returns the profile and the font found.
func (c *Core) Typography() TypographyInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.typo
}

// ErrOvertaken: a folder asked for later is open already, so this one is not
// opened any more.
var ErrOvertaken = errors.New("그 뒤에 고른 다른 폴더를 이미 열었습니다")

// OpenRepo opens dir as the root and remembers it in the recent list. Only a
// folder the user chose is opened (mayOpen); any other gives ErrNotChosen.
//
// A slow disk can make a request end after a later one. The later one stays
// then, and this one gives ErrOvertaken.
func (c *Core) OpenRepo(dir string) (RepoInfo, error) {
	my := c.asks.Add(1)
	// Written down before the disk of the folder is asked, which may never
	// answer; if it cannot be, the folder is opened all the same.
	before := c.openedBefore(dir)
	if before {
		places.Opening(c.dataDir, dir)
	}
	if c.named != nil && dir == c.initial {
		<-c.named
	}
	real := realPath(dir)
	// The recent list has real paths: a link in the place of one leads to another
	// folder, which is not opened for it even if it was chosen, too.
	if !c.mayOpen(real) || before && real != dir && dir != c.initial {
		places.Opened(c.dataDir, dir)
		return RepoInfo{}, ErrNotChosen
	}
	if !before || real != dir {
		places.Opening(c.dataDir, real)
	}
	r, err := c.open(real)
	if err != nil {
		places.Opened(c.dataDir, real)
		return RepoInfo{}, whyShut(err)
	}
	if r.Path() != real { // a link was put there just now
		r.Close()
		places.Opened(c.dataDir, real)
		return RepoInfo{}, ErrNotChosen
	}
	st, _ := c.store.Load()
	c.mu.Lock()
	problems := cmp.Or(c.problems, st.View.Problems)
	c.mu.Unlock()
	m := lsp.NewManager(lsp.Options{
		Repo: r, Trust: c.trust, CacheDir: filepath.Join(c.dataDir, "cache"), Servers: st.LanguageServers,
		Finder: c.opts.Finder, OnStatus: c.emitStatus, OnChanged: c.emitChanged, OnModules: c.emitModules, LogDir: filepath.Join(c.dataDir, "logs"),
		Interval: c.opts.TreeInterval, Problems: problems, OnProblems: c.emitProblems,
	})
	who := author.New(author.Options{Repo: r, Trust: c.trust, OnChange: c.emitGitChanged})
	talk := c.newChat(r, m)
	inbox := c.newInbox(r)
	reasons := c.newReasons(r)

	c.opens.Lock()
	if my < c.opened { // before anything of the open folder is stopped
		c.opens.Unlock()
		letGo(r, m, who, talk, inbox, reasons)
		places.Opened(c.dataDir, real)
		return RepoInfo{}, ErrOvertaken
	}
	c.opened = my
	c.watcher.Stop()
	c.side.Stop()
	c.CancelSearch()
	c.mu.Lock()
	old, oldLSP, oldWho, oldChat, oldInbox, oldReasons := c.repo, c.lsp, c.who, c.chat, c.inbox, c.reasons
	c.repo, c.lsp, c.who, c.chat, c.inbox, c.reasons = r, m, who, talk, inbox, reasons
	c.places, c.opening = places.New(c.dataDir, real), real
	c.mu.Unlock()
	if _, err := c.store.AddRecent(r.Path()); err != nil && c.setErr == "" {
		c.setErr = err.Error()
	}
	c.opens.Unlock()
	if old != nil {
		letGo(old, oldLSP, oldWho, oldChat, oldInbox, oldReasons)
	}
	return RepoInfo{Name: r.Name(), Path: r.Path()}, nil
}

// letGo ends all that belongs to a folder, for good. The parts were made together:
// where there is a repo there are the others.
func letGo(r *repo.Repo, m *lsp.Manager, who *author.Reader, talk *chat.Chat, inbox *changes.Inbox, reasons *chat.Reasons) {
	atOnce(inbox.Close, reasons.Close, talk.Close, who.Close, m.Close)
	r.Close() // the others read from it
}

// atOnce has all of ends begin at the same time and waits for every one. Nothing
// goes on, or out, because another is slow to end: there is no order to get wrong.
// Parts that use each other must take it that the other has ended.
func atOnce(ends ...func()) {
	var all sync.WaitGroup
	for _, end := range ends {
		all.Go(end)
	}
	all.Wait()
}

// CurrentRepo returns the open repository, or nil.
func (c *Core) CurrentRepo() *RepoInfo {
	r := c.current()
	if r == nil {
		return nil
	}
	return &RepoInfo{Name: r.Name(), Path: r.Path()}
}

// recentWait bounds how long RecentRepos waits for the disks of the folders.
const recentWait = 300 * time.Millisecond

// RecentRepos lists recently opened folders that still exist, newest first. One
// whose disk does not answer in time is listed: it may only be asleep.
func (c *Core) RecentRepos() []string {
	st, _ := c.store.Load()
	var mu sync.Mutex
	gone := map[string]bool{}
	var looks sync.WaitGroup
	for _, p := range st.RecentRepos {
		looks.Go(func() {
			fi, err := os.Stat(p)
			mu.Lock()
			defer mu.Unlock()
			gone[p] = err != nil || !fi.IsDir()
		})
	}
	all := make(chan struct{})
	go func() {
		looks.Wait()
		close(all)
	}()
	select {
	case <-all:
	case <-time.After(recentWait):
	}
	mu.Lock()
	defer mu.Unlock()
	return slices.DeleteFunc(append([]string{}, st.RecentRepos...), func(p string) bool { return gone[p] })
}

// ListFiles lists the files of the open repository.
func (c *Core) ListFiles() (repo.Listing, error) {
	r := c.current()
	if r == nil {
		return repo.Listing{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	return r.Files(ctx)
}

// ReadFile reads rel from the open repository. This is the only way the text of
// a file on disk reaches the code surface; the change inbox has ChangeText.
func (c *Core) ReadFile(rel string) (repo.File, error) {
	r := c.current()
	if r == nil {
		return repo.File{}, ErrNoRepo
	}
	return r.Read(rel)
}

// WatchFile makes rel the watched file. hash is what the screen shows.
func (c *Core) WatchFile(rel, hash string) error {
	r := c.current()
	if r == nil {
		return ErrNoRepo
	}
	if _, err := repo.CleanRel(rel); err != nil {
		return err
	}
	c.watcher.Watch(r, rel, hash)
	if w := c.authors(); w != nil {
		w.Viewing(rel) // history being read for another file is not needed any more
	}
	// The file is on screen: its language server starts here (late, and only
	// in a trusted folder) and the file is opened in it.
	if m := c.manager(); m != nil {
		m.Viewed(rel)
	}
	return nil
}

// Close stops watching, ends the conversation, stops the language servers and
// closes the repository.
func (c *Core) Close() {
	c.mu.Lock()
	r, m, who, talk, inbox, reasons := c.repo, c.lsp, c.who, c.chat, c.inbox, c.reasons
	c.mu.Unlock()
	atOnce(c.watcher.Stop, c.side.Stop, c.CancelSearch, func() {
		if r != nil {
			letGo(r, m, who, talk, inbox, reasons)
		}
	})
}

func (c *Core) manager() *lsp.Manager {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lsp
}

func (c *Core) authors() *author.Reader {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.who
}

// EventGitChanged is emitted, without data, when a commit, a checkout or a
// reset moved HEAD in a trusted folder: last authors are to be asked again.
const EventGitChanged = "git:changed"

func (c *Core) emitGitChanged() {
	if c.emit != nil {
		c.emit.Emit(EventGitChanged, struct{}{})
	}
}

// LastAuthors tells who last changed each of the declarations decls of path,
// from the git history of a trusted folder. hash is the content on screen.
func (c *Core) LastAuthors(path, hash string, decls []author.Decl) (author.Answer, error) {
	w := c.authors()
	if w == nil {
		return author.Answer{}, ErrNoRepo
	}
	return w.Ask(context.Background(), path, hash, decls), nil
}

// EventLangStatus is emitted with an lsp.Status when a language server's
// state changes, and with State "untrusted" when trust changes.
const EventLangStatus = "lsp:status"

// EventLangChanged carries an lsp.Changed: disk changes given to a server.
const EventLangChanged = "lsp:changed"

func (c *Core) emitChanged(ch lsp.Changed) {
	if c.emit != nil {
		c.emit.Emit(EventLangChanged, ch)
	}
}

// EventModules carries an lsp.ModProgress: how far a language's module index is.
const EventModules = "lsp:modules"

func (c *Core) emitModules(p lsp.ModProgress) {
	if c.emit != nil {
		c.emit.Emit(EventModules, p)
	}
}

func (c *Core) emitStatus(st lsp.Status) {
	if c.emit != nil {
		c.emit.Emit(EventLangStatus, st)
	}
}

// TrustInfo is the trust state of the open folder.
type TrustInfo struct {
	Path         string   `json:"path"`
	Trusted      bool     `json:"trusted"`
	Policy       string   `json:"policy"`
	Consequences []string `json:"consequences"`
}

// Trust returns whether the open folder is trusted.
func (c *Core) Trust() (TrustInfo, error) {
	r := c.current()
	if r == nil {
		return TrustInfo{}, ErrNoRepo
	}
	return TrustInfo{Path: r.Path(), Trusted: c.trust.Trusted(r.Path()), Policy: trust.Policy, Consequences: trust.Consequences()}, nil
}

// SetTrust trusts the open folder or takes the trust back (which stops its
// language servers and drops what was read of its history).
//
// Trusting asks the user first (Options.ConfirmTrust) and waits for the
// answer; anything but yes leaves the folder as it was and is not an error.
// So a call from a script on the screen can only make the question appear.
// Taking trust back, and a folder already trusted, ask nothing.
func (c *Core) SetTrust(on bool) (TrustInfo, error) {
	c.mu.Lock()
	r, m, who, inbox, reasons := c.repo, c.lsp, c.who, c.inbox, c.reasons
	c.mu.Unlock()
	if m == nil || r == nil {
		return TrustInfo{}, ErrNoRepo
	}
	if on {
		if m.Trusted() {
			return c.Trust()
		}
		yes, err := c.askTrust(r.Path())
		if err != nil {
			return TrustInfo{}, err
		}
		// The answer is for the folder that was shown: if another one was
		// opened meanwhile, or the path now leads elsewhere, it is dropped.
		if !yes || c.manager() != m || !sameFolder(r.Path()) {
			return c.Trust()
		}
	}
	if on {
		if err := m.SetTrust(true); err != nil {
			return TrustInfo{}, err
		}
		return c.Trust()
	}
	// The record goes first: what begins from now on is refused. The conversation
	// needs no trust; what it asks of the servers, and files outside the folder, are
	// refused once the record is gone. Then all doors close at once, as the servers may
	// take seconds to leave. m takes the record back again, and tells when it cannot;
	// it does so right away, or it would undo a yes given while others still end.
	c.trust.Set(r.Path(), false)
	var err error
	atOnce(reasons.Drop, who.Drop, inbox.Drop, func() { err = m.SetTrust(false) })
	if err != nil {
		return TrustInfo{}, err
	}
	return c.Trust()
}

// Languages returns the state of each language's server.
func (c *Core) Languages() []lsp.Status {
	m := c.manager()
	if m == nil {
		return []lsp.Status{}
	}
	return m.Statuses()
}

// queryTimeout bounds one navigation question, including waiting for the
// server to finish starting.
const queryTimeout = 60 * time.Second

// Definition asks where the symbol at path:line:col is defined. line is
// 1-based, col counts UTF-16 code units from 0.
func (c *Core) Definition(path string, line, col int) (lsp.Answer, error) {
	m := c.manager()
	if m == nil {
		return lsp.Answer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Definition(ctx, path, lsp.Position{Line: line, Col: col}), nil
}

// References asks where the symbol at path:line:col is used.
func (c *Core) References(path string, line, col int) (lsp.Answer, error) {
	m := c.manager()
	if m == nil {
		return lsp.Answer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.References(ctx, path, lsp.Position{Line: line, Col: col}), nil
}

// Implementation asks where the symbol at path:line:col is implemented.
func (c *Core) Implementation(path string, line, col int) (lsp.Answer, error) {
	m := c.manager()
	if m == nil {
		return lsp.Answer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Implementation(ctx, path, lsp.Position{Line: line, Col: col}), nil
}

// Outline returns the symbol tree of path.
func (c *Core) Outline(path string) (lsp.SymbolAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.SymbolAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Outline(ctx, path), nil
}

// Symbols searches symbols in every language whose server is running (a
// search does not start servers; viewing a file of the language does).
func (c *Core) Symbols(query string) (lsp.SymbolAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.SymbolAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	langs := m.Running()
	if len(langs) == 0 {
		st := lsp.Status{State: lsp.StateStopped}
		reason := "언어 서버가 아직 떠 있지 않습니다. " + lsp.LangNames() + " 파일을 하나 열면 띄웁니다."
		if !m.Trusted() {
			st.State = lsp.StateUntrusted
			reason = "이 폴더를 신뢰하지 않아 언어 서버를 띄우지 않았습니다."
		}
		return lsp.SymbolAnswer{State: lsp.AnswerUnavailable, Reason: reason, Server: st, Symbols: []lsp.Symbol{}}, nil
	}
	// The combined state is the least certain of the answers that came; it
	// is unavailable only when no server answered.
	rank := map[lsp.AnswerState]int{lsp.AnswerFinal: 0, lsp.AnswerProvisional: 1, lsp.AnswerCounting: 2}
	out := lsp.SymbolAnswer{State: lsp.AnswerUnavailable, Symbols: []lsp.Symbol{}}
	for _, l := range langs {
		a := m.Symbols(ctx, l, query)
		out.Symbols = append(out.Symbols, a.Symbols...)
		if a.State == lsp.AnswerUnavailable {
			if out.State == lsp.AnswerUnavailable {
				out.Reason, out.Server = a.Reason, a.Server
			}
			continue
		}
		if out.State == lsp.AnswerUnavailable || rank[a.State] > rank[out.State] {
			out.State, out.Reason, out.Server = a.State, a.Reason, a.Server
		}
	}
	return out, nil
}

// UseCounts counts the uses of the declarations at the given places of path
// (lines 1-based, columns UTF-16). Each count is the length of the uses list
// at that place; a "provisional" one can be short, and Reason says why.
func (c *Core) UseCounts(path string, at []lsp.Position) (lsp.CountAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.CountAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.UseCounts(ctx, path, at), nil
}

// Calls answers one step of the call picture from the symbol at
// path:line:col: side "in" gives its callers, "out" what it calls. name is
// the symbol's name when the place is a node already drawn, "" for a place
// in the code.
func (c *Core) Calls(path string, line, col int, name, side string) (lsp.RelAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.RelAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Calls(ctx, path, lsp.Position{Line: line, Col: col}, name, lsp.Side(side)), nil
}

// Types answers one step of the type picture: side "in" gives the types
// above (parents, traits implemented), "out" the types below.
func (c *Core) Types(path string, line, col int, name, side string) (lsp.RelAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.RelAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Types(ctx, path, lsp.Position{Line: line, Col: col}, name, lsp.Side(side)), nil
}

// Modules answers one step of the module picture from path, a file or a
// folder ("." the root) of language lang ("" for the file's language): side
// "out" gives what it imports, "in" the files that import it (once the
// language's index has seen every file; before that the state is
// "collecting").
func (c *Core) Modules(lang, path, side string) (lsp.ModAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.ModAnswer{}, ErrNoRepo
	}
	if lang != "" && !slices.Contains(lsp.Langs, lsp.Lang(lang)) { // the screen knows more languages than have a server
		return lsp.ModAnswer{State: lsp.AnswerUnavailable, Reason: lsp.LangNames() + " 말고는 언어 서버를 띄우지 않습니다.", Lang: lsp.Lang(lang), Path: path,
			Files: []string{}, Edges: []lsp.ModEdge{}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Modules(ctx, lsp.Lang(lang), path, lsp.Side(side)), nil
}

// InlayTypes returns the inferred types of variables on lines from..to of path.
func (c *Core) InlayTypes(path string, from, to int) (lsp.HintAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.HintAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.InlayTypes(ctx, path, from, to), nil
}

// Semantic returns the semantic marks of path.
func (c *Core) Semantic(path string) (lsp.MarkAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.MarkAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Semantic(ctx, path), nil
}

// Inlays returns which inlays are drawn (app settings).
func (c *Core) Inlays() settings.Inlays {
	st, _ := c.store.Load()
	return st.Inlays
}

// SetInlays remembers which inlays are drawn.
func (c *Core) SetInlays(in settings.Inlays) (settings.Inlays, error) {
	err := c.store.SetInlays(in)
	if w := c.authors(); w != nil && !in.LastAuthor {
		w.Drop()
	}
	if err != nil {
		return c.Inlays(), err
	}
	return in, nil
}

// View returns which reading aids are on (app settings).
func (c *Core) View() settings.View {
	st, _ := c.store.Load()
	return st.View
}

// SetView remembers which reading aids are on. When they cannot be saved, how
// errors are looked for still holds until the app ends, as the screen says.
func (c *Core) SetView(v settings.View) (settings.View, error) {
	err := c.store.SetView(v)
	if err != nil && !slices.Contains([]string{settings.ProblemsAuto, settings.ProblemsManual, settings.ProblemsOff}, v.Problems) {
		return c.View(), err
	}
	c.mu.Lock()
	c.problems = ""
	if err != nil {
		c.problems = v.Problems
	}
	c.mu.Unlock()
	if m := c.manager(); m != nil {
		m.SetProblems(v.Problems)
	}
	if err != nil {
		return c.View(), err
	}
	return v, nil
}

// Search events: matches as they are found, then the summary. Both carry the
// id Search returned; the screen drops events of a search it replaced.
const (
	EventSearchResults = "search:results"
	EventSearchDone    = "search:done"
)

// SearchResults is the payload of EventSearchResults.
type SearchResults struct {
	ID      int            `json:"id"`
	Matches []search.Match `json:"matches"`
}

// SearchDone is the payload of EventSearchDone.
type SearchDone struct {
	ID      int            `json:"id"`
	Summary search.Summary `json:"summary"`
	Error   string         `json:"error,omitempty"`
}

// searchTimeout bounds one text search.
const searchTimeout = 2 * time.Minute

// Search starts a text search in the open folder and returns its id at once;
// results come as events. A new search stops the one before it. An invalid
// regular expression is an error here, before anything starts.
func (c *Core) Search(o search.Options) (int, error) {
	r := c.current()
	if r == nil {
		return 0, ErrNoRepo
	}
	if _, err := search.Compile(o); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
	c.mu.Lock()
	if c.searchStop != nil {
		c.searchStop()
	}
	c.searchID++
	id := c.searchID
	c.searchStop = cancel
	c.mu.Unlock()
	go func() {
		defer cancel()
		sum, err := search.Run(ctx, r, o, func(ms []search.Match) {
			if c.emit != nil && ctx.Err() == nil {
				c.emit.Emit(EventSearchResults, SearchResults{ID: id, Matches: ms})
			}
		})
		done := SearchDone{ID: id, Summary: sum}
		if err != nil {
			done.Error = err.Error()
		}
		if c.emit != nil {
			c.emit.Emit(EventSearchDone, done)
		}
	}()
	return id, nil
}

// CancelSearch stops the running search, if any.
func (c *Core) CancelSearch() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.searchStop != nil {
		c.searchStop()
		c.searchStop = nil
	}
}

// LangManager exposes the language-server manager of the open folder to
// tests and tools in this module (nil when no folder is open).
func (c *Core) LangManager() *lsp.Manager { return c.manager() }

func (c *Core) current() *repo.Repo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.repo
}

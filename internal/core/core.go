// Package core is everything the screen can ask of the app, with no knowledge
// of the shell. The Wails binding (main package) and the test harness
// (tools/harness) both wrap it.
package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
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
	Name           string   // app name shown on screen
	DataDir        string   // settings folder
	Args           []string // command-line arguments after the program name
	FontCandidates []string // nil means the PyCharm locations for this user
	WatchInterval  time.Duration
}

// Core holds the open repository and settings.
type Core struct {
	name    string
	store   *settings.Store
	initial string
	setErr  string
	emit    Emitter
	watcher *watch.Watcher

	mu   sync.Mutex
	repo *repo.Repo
	typo TypographyInfo
}

// New builds a Core. emit may be nil until SetEmitter is called.
func New(o Options) *Core {
	c := &Core{name: o.Name, store: settings.NewStore(o.DataDir)}
	st, err := c.store.Load()
	if err != nil {
		c.setErr = err.Error()
	}
	cands := o.FontCandidates
	if cands == nil {
		home, _ := os.UserHomeDir()
		cands = fonts.PyCharmCandidates(home)
	}
	c.typo = TypographyInfo{
		Profile: st.Typography,
		Font:    fonts.Locate(st.Typography.FontFamily, st.Typography.FontPath, cands),
	}
	for _, a := range o.Args {
		if a != "" && a[0] != '-' {
			c.initial = a
			break
		}
	}
	c.watcher = watch.New(o.WatchInterval, func(p string) {
		if c.emit != nil {
			c.emit.Emit(EventFileChanged, FileChanged{Path: p})
		}
	})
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
	return AppInfo{Name: c.name, InitialRepo: c.initial, SettingsError: c.setErr}
}

// Typography returns the profile and the font found.
func (c *Core) Typography() TypographyInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.typo
}

// OpenRepo opens dir as the root and remembers it in the recent list.
func (c *Core) OpenRepo(dir string) (RepoInfo, error) {
	if len(dir) > 1 && dir[0] == '~' && dir[1] == '/' {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[2:])
		}
	}
	r, err := repo.Open(dir)
	if err != nil {
		return RepoInfo{}, err
	}
	c.watcher.Stop()
	c.mu.Lock()
	old := c.repo
	c.repo = r
	c.mu.Unlock()
	if old != nil {
		old.Close()
	}
	if _, err := c.store.AddRecent(r.Path()); err != nil && c.setErr == "" {
		c.setErr = err.Error()
	}
	return RepoInfo{Name: r.Name(), Path: r.Path()}, nil
}

// CurrentRepo returns the open repository, or nil.
func (c *Core) CurrentRepo() *RepoInfo {
	r := c.current()
	if r == nil {
		return nil
	}
	return &RepoInfo{Name: r.Name(), Path: r.Path()}
}

// RecentRepos lists recently opened folders that still exist, newest first.
func (c *Core) RecentRepos() []string {
	st, _ := c.store.Load()
	out := []string{}
	for _, p := range st.RecentRepos {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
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

// ReadFile reads rel from the open repository. This is the only way file
// contents reach the screen.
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
	return nil
}

// Close stops watching and closes the repository.
func (c *Core) Close() {
	c.watcher.Stop()
	if r := c.current(); r != nil {
		r.Close()
	}
}

func (c *Core) current() *repo.Repo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.repo
}

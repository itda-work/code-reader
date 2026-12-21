package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/itda-work/code-reader/internal/core"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/repo"
)

// App is the binding type: the methods the screen can call. Each one hands
// over to core; only window and dialog calls use the Wails runtime.
type App struct {
	ctx  context.Context
	core *core.Core
}

// NewApp wraps a core.
func NewApp(c *core.Core) *App { return &App{core: c} }

type emitter struct{ ctx context.Context }

func (e emitter) Emit(name string, data any) { runtime.EventsEmit(e.ctx, name, data) }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.core.SetEmitter(emitter{ctx})
}

func (a *App) shutdown(context.Context) { a.core.Close() }

// Info returns the app name, the folder given on the command line and any settings problem.
func (a *App) Info() core.AppInfo { return a.core.Info() }

// Typography returns the typography profile and the font actually found.
func (a *App) Typography() core.TypographyInfo { return a.core.Typography() }

// OpenRepo opens a folder as the root.
func (a *App) OpenRepo(path string) (core.RepoInfo, error) { return a.core.OpenRepo(path) }

// PickRepo asks for a folder with the system dialog. "" means cancelled.
func (a *App) PickRepo() (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Open folder"})
}

// CurrentRepo returns the open repository, or null.
func (a *App) CurrentRepo() *core.RepoInfo { return a.core.CurrentRepo() }

// RecentRepos lists recently opened folders.
func (a *App) RecentRepos() []string { return a.core.RecentRepos() }

// ListFiles lists the files of the open repository.
func (a *App) ListFiles() (repo.Listing, error) { return a.core.ListFiles() }

// ReadFile reads a file of the open repository by relative path.
func (a *App) ReadFile(path string) (repo.File, error) { return a.core.ReadFile(path) }

// WatchFile makes path the file whose changes on disk are reported.
func (a *App) WatchFile(path, hash string) error { return a.core.WatchFile(path, hash) }

// Trust returns whether the open folder is trusted.
func (a *App) Trust() (core.TrustInfo, error) { return a.core.Trust() }

// SetTrust trusts the open folder or takes the trust back.
func (a *App) SetTrust(on bool) (core.TrustInfo, error) { return a.core.SetTrust(on) }

// Languages returns the language servers' states.
func (a *App) Languages() []lsp.Status { return a.core.Languages() }

// Definition asks where the symbol at path:line:col is defined.
func (a *App) Definition(path string, line, col int) (lsp.Answer, error) {
	return a.core.Definition(path, line, col)
}

// References asks where the symbol at path:line:col is used.
func (a *App) References(path string, line, col int) (lsp.Answer, error) {
	return a.core.References(path, line, col)
}

// Implementation asks where the symbol at path:line:col is implemented.
func (a *App) Implementation(path string, line, col int) (lsp.Answer, error) {
	return a.core.Implementation(path, line, col)
}

// Outline returns the symbol tree of path.
func (a *App) Outline(path string) (lsp.SymbolAnswer, error) { return a.core.Outline(path) }

// Symbols searches symbols in the open folder.
func (a *App) Symbols(query string) (lsp.SymbolAnswer, error) { return a.core.Symbols(query) }

// SetTitle sets the window title.
func (a *App) SetTitle(title string) { runtime.WindowSetTitle(a.ctx, title) }

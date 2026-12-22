package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/core"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/search"
	"github.com/itda-work/code-reader/internal/settings"
)

// App is the binding type: the methods the screen can call. Each one hands
// over to core; only window and dialog calls use the Wails runtime.
type App struct {
	ctx  context.Context
	core *core.Core
}

// confirmTrust asks in a system dialog, outside the web view. It is not
// exported, so it is not bound: the screen cannot call it.
//
// Esc is tied to No. Wails gives a button one key only, and with No as the
// default button (Return) Esc would do nothing and the keyboard focus would
// start on Yes; so there is no default button and Return does nothing.
func (a *App) confirmTrust(q core.TrustQuestion) (string, error) {
	if a.ctx == nil {
		return "", errors.New("the window is not up yet")
	}
	return runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
		Type:         runtime.QuestionDialog,
		Title:        q.Title,
		Message:      q.Message,
		Buttons:      []string{q.Yes, q.No},
		CancelButton: q.No,
	})
}

// pickFolder shows the system's folder dialog. Not exported, so not bound.
func (a *App) pickFolder() (string, error) {
	if a.ctx == nil {
		return "", errors.New("the window is not up yet")
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Open folder"})
}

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

// OpenRepo opens a folder the user chose as the root.
func (a *App) OpenRepo(path string) (core.RepoInfo, error) { return a.core.OpenRepo(path) }

// PickRepo asks for a folder with the system dialog. "" means cancelled.
func (a *App) PickRepo() (string, error) { return a.core.PickRepo() }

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

// SetTrust trusts the open folder, if the user says yes in the system dialog
// (confirmTrust), or takes the trust back at once.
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

// UseCounts counts the uses of the declarations at the given places of path.
func (a *App) UseCounts(path string, at []lsp.Position) (lsp.CountAnswer, error) {
	return a.core.UseCounts(path, at)
}

// Calls answers one step of the call picture (side "in": callers, "out": callees).
func (a *App) Calls(path string, line, col int, name, side string) (lsp.RelAnswer, error) {
	return a.core.Calls(path, line, col, name, side)
}

// Types answers one step of the type picture (side "in": above, "out": below).
func (a *App) Types(path string, line, col int, name, side string) (lsp.RelAnswer, error) {
	return a.core.Types(path, line, col, name, side)
}

// Modules answers one step of the module picture (side "in": importers, "out": imports).
func (a *App) Modules(lang, path, side string) (lsp.ModAnswer, error) {
	return a.core.Modules(lang, path, side)
}

// InlayTypes returns the inferred types of variables on lines from..to of path.
func (a *App) InlayTypes(path string, from, to int) (lsp.HintAnswer, error) {
	return a.core.InlayTypes(path, from, to)
}

// Semantic returns the semantic marks of path.
func (a *App) Semantic(path string) (lsp.MarkAnswer, error) { return a.core.Semantic(path) }

// LastAuthors tells who last changed each of the given declarations of path.
func (a *App) LastAuthors(path, hash string, decls []author.Decl) (author.Answer, error) {
	return a.core.LastAuthors(path, hash, decls)
}

// Inlays returns which inlays are drawn.
func (a *App) Inlays() settings.Inlays { return a.core.Inlays() }

// SetInlays remembers which inlays are drawn.
func (a *App) SetInlays(in settings.Inlays) (settings.Inlays, error) { return a.core.SetInlays(in) }

// View returns which reading aids are on.
func (a *App) View() settings.View { return a.core.View() }

// SetView remembers which reading aids are on.
func (a *App) SetView(v settings.View) (settings.View, error) { return a.core.SetView(v) }

// Search starts a text search; results come as search:results and search:done events.
func (a *App) Search(o search.Options) (int, error) { return a.core.Search(o) }

// CancelSearch stops the running text search.
func (a *App) CancelSearch() { a.core.CancelSearch() }

// SetTitle sets the window title.
func (a *App) SetTitle(title string) { runtime.WindowSetTitle(a.ctx, title) }

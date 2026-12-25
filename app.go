package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/core"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/readmarks"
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

// menu tells the screen that an item of the 보기 menu was chosen. Not exported,
// so not bound.
func (a *App) menu(command string) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, core.EventMenu, command)
	}
}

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

// WatchSide makes path the watched file of the side pane; "" stops that.
func (a *App) WatchSide(path, hash string) error { return a.core.WatchSide(path, hash) }

// ReadOutside reads a library's source file that a language server's answer named.
func (a *App) ReadOutside(path string) (core.OutsideFile, error) { return a.core.ReadOutside(path) }

// ReadImage reads a picture of the open repository.
func (a *App) ReadImage(path string) (repo.Image, error) { return a.core.ReadImage(path) }

// Places gives where the user was reading in the open folder.
func (a *App) Places() (places.Places, error) { return a.core.Places() }

// SetPlaces keeps where the user is reading in root, if that is still the open folder.
func (a *App) SetPlaces(root string, p places.Places) error { return a.core.SetPlaces(root, p) }

// DragWindow lets the window follow the pointer while the left button is held.
func (a *App) DragWindow() { dragWindow() }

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

// Hover asks what the name at path:line:col is.
func (a *App) Hover(path string, line, col int) (lsp.HoverAnswer, error) {
	return a.core.Hover(path, line, col)
}

// Highlights asks where in path the name at line:col is.
func (a *App) Highlights(path string, line, col int) (lsp.HighlightAnswer, error) {
	return a.core.Highlights(path, line, col)
}

// Problems gives what is known of the errors in path.
func (a *App) Problems(path string) (lsp.ProblemAnswer, error) { return a.core.Problems(path) }

// FolderProblems gives what is known of the errors in all files of lang.
func (a *App) FolderProblems(lang string) (lsp.ProblemAnswer, error) {
	return a.core.FolderProblems(lang)
}

// CheckNow looks for errors in the files of lang now.
func (a *App) CheckNow(lang string) error { return a.core.CheckNow(lang) }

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

// Screen returns the size of the code's letters and whether the last folder is
// opened at the start.
func (a *App) Screen() core.ScreenSettings { return a.core.Screen() }

// SetCodeSize remembers the size of the code's letters; 0 is the default.
func (a *App) SetCodeSize(px int) (core.ScreenSettings, error) { return a.core.SetCodeSize(px) }

// SetReopen remembers whether the last folder is opened at the start.
func (a *App) SetReopen(on bool) (core.ScreenSettings, error) { return a.core.SetReopen(on) }

// SettingsInfo tells what only the settings file itself can change.
func (a *App) SettingsInfo() core.SettingsInfo { return a.core.SettingsInfo() }

// CopySettingsPath puts the path of the settings file on the clipboard. It takes
// no text: the screen cannot choose what is copied this way.
func (a *App) CopySettingsPath() error {
	return runtime.ClipboardSetText(a.ctx, a.core.SettingsPath())
}

// Search starts a text search; results come as search:results and search:done events.
func (a *App) Search(o search.Options) (int, error) { return a.core.Search(o) }

// CancelSearch stops the running text search.
func (a *App) CancelSearch() { a.core.CancelSearch() }

// ChatState returns what the conversation about the open folder is at.
func (a *App) ChatState() (chat.State, error) { return a.core.ChatState() }

// ChatAsk sends a question; the answer comes as chat events.
func (a *App) ChatAsk(q chat.Question) (chat.Asked, error) { return a.core.ChatAsk(q) }

// ChatAttach tells what would go along with a question, without sending it.
func (a *App) ChatAttach(q chat.Question) (chat.Attached, error) { return a.core.ChatAttach(q) }

// ChatStop ends the answer being given.
func (a *App) ChatStop() { a.core.ChatStop() }

// ChatNew ends the conversation; the next question starts a new one.
func (a *App) ChatNew() (chat.State, error) { return a.core.ChatNew() }

// ChatResume goes on with the folder's last conversation.
func (a *App) ChatResume() (chat.State, error) { return a.core.ChatResume() }

// CheckPlaces looks up places an answer names.
func (a *App) CheckPlaces(places []chat.Place) ([]chat.Checked, error) {
	return a.core.CheckPlaces(places)
}

// ChatPanel returns how the conversation panel was left.
func (a *App) ChatPanel() settings.ChatPanel { return a.core.ChatPanel() }

// SetChatPanel remembers how the conversation panel is left.
func (a *App) SetChatPanel(p settings.ChatPanel) (settings.ChatPanel, error) {
	return a.core.SetChatPanel(p)
}

// Changes tells what differs between base and the folder ("": the stored base, or HEAD).
func (a *App) Changes(base string) (changes.Set, error) { return a.core.Changes(base) }

// CommitChanges tells what commits, newest first, changed together.
func (a *App) CommitChanges(commits []string) (changes.Set, error) {
	return a.core.CommitChanges(commits)
}

// RecentCommits lists the last commits: 100, or 1,000 with more.
func (a *App) RecentCommits(more bool) ([]changes.CommitRow, error) {
	return a.core.RecentCommits(more)
}

// ChangeText gives both sides of a file of the last Changes or CommitChanges.
func (a *App) ChangeText(set int, path string) (changes.Sides, error) {
	return a.core.ChangeText(set, path)
}

// ChangeReasons gives what was written with the changes hunks of path, a file of
// the last Changes or CommitChanges.
func (a *App) ChangeReasons(set int, path, token, name string, hunks []changes.Hunk) (changes.Reasons, error) {
	return a.core.ChangeReasons(set, path, token, name, hunks)
}

// AskReasons has the user's Claude Code pick why each group of hunks of path was
// made, from what was written with them. It uses the subscription.
func (a *App) AskReasons(set int, path, token string, rows []core.ReasonRow) (core.AskedReasons, error) {
	return a.core.AskReasons(set, path, token, rows)
}

// KnownReasons gives the answers of AskReasons that still hold. It starts nothing.
func (a *App) KnownReasons(set int, path, token string, rows []core.ReasonRow) (core.AskedReasons, error) {
	return a.core.KnownReasons(set, path, token, rows)
}

// StopReasons ends what AskReasons is at.
func (a *App) StopReasons() { a.core.StopReasons() }

// ReadMarks gives what was read of each of these files, for what set compares.
func (a *App) ReadMarks(set int, paths []string) (map[string]readmarks.FileMarks, error) {
	return a.core.ReadMarks(set, paths)
}

// ReadText gives a file as it was when its declaration key was last marked read,
// or null.
func (a *App) ReadText(set int, path, key string) (*string, error) {
	return a.core.ReadText(set, path, key)
}

// KeptTexts tells how much is kept of what was read.
func (a *App) KeptTexts() (changes.Kept, error) { return a.core.KeptTexts() }

// ClearTexts deletes the texts kept for this work tree, or all.
func (a *App) ClearTexts(all bool) error { return a.core.ClearTexts(all) }

// SetRead saves which declarations of path are read ("saved" or "stale"); undo
// takes the last marks of them back.
func (a *App) SetRead(set int, path, token string, units map[string][]string, undo bool) (string, error) {
	return a.core.SetRead(set, path, token, units, undo)
}

// SetBase stores the base.
func (a *App) SetBase(base string) error { return a.core.SetBase(base) }

// WatchChanges begins or ends reporting changes:moved events.
func (a *App) WatchChanges(on bool) error { return a.core.WatchChanges(on) }

// SetTitle sets the window title.
func (a *App) SetTitle(title string) { runtime.WindowSetTitle(a.ctx, title) }

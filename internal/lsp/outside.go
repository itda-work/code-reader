package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/repo"
)

// Files outside the opened folder (#18). An answer can point anywhere: the
// folder's own settings send it there (extra-paths in a pyproject.toml, a
// replace in a go.mod, a path dependency). So a place outside is a name on the
// screen, and no more, unless the door (internal/outside) lets it through: the
// source of a library in a folder that the app found by itself.
//
// Only the answers to these questions go to the door (admit): definition,
// implementation, uses, and the nodes of the call and type pictures. What the
// app asks for its own ends does not (use counts, the module index), nor does
// the symbol search. The links in a hover text do not either: anybody can write
// one in a comment (hover.go).
//
// A file that was let through can be asked about in turn, by its absolute path
// (prepareAny): definition, implementation, uses, hover, highlights, outline.
// All other questions refuse an absolute path, as prepare does.

// thisUser is the person's side of this machine, by the app's own environment.
func thisUser() outside.User {
	home, _ := os.UserHomeDir()
	return outside.User{Home: home, Getenv: os.Getenv}
}

// Where the servers' libraries are (Spec.Sources).

func rustSources(u outside.User, _ string, tools map[string]string, _ string) []outside.Folder {
	return outside.Rust(u, tools["rustc"])
}

func goSources(u outside.User, _ string, tools map[string]string, _ string) []outside.Folder {
	conf, _ := os.UserConfigDir()
	return outside.Go(u, tools["go"], conf)
}

func pythonSources(u outside.User, _ string, _ map[string]string, _ string) []outside.Folder {
	return outside.Python(u)
}

func tySources(u outside.User, _ string, _ map[string]string, cacheDir string) []outside.Folder {
	return append(outside.Python(u), outside.Typeshed(cacheDir)...)
}

func pyrightSources(u outside.User, command string, _ map[string]string, _ string) []outside.Folder {
	return append(outside.Python(u), outside.Pyright(command)...)
}

func typeScriptSources(_ outside.User, command string, _ map[string]string, _ string) []outside.Folder {
	return outside.TypeScript(command)
}

// ReadOutside reads a library's source file outside the folder, one that an
// answer of a language server named (Location.Source) while the folder was
// trusted.
func (m *Manager) ReadOutside(path string) (outside.File, error) {
	if !m.Trusted() {
		return outside.File{}, ErrNotTrusted
	}
	return m.out.Read(path)
}

// maxOutsidePreviews is how many files outside are read for the previews of one
// answer.
const maxOutsidePreviews = 20

// admit fills Source of the places outside that may be opened, for an answer
// that server s gave. With previews their lines are read too: for a few places,
// as definitions are.
func (m *Manager) admit(s *Server, items []Location, previews bool) {
	open := map[string]*outside.Source{}
	lines := map[string][]string{}
	for i := range items {
		l := &items[i]
		if l.abs == "" {
			continue
		}
		src, asked := open[l.abs]
		if !asked {
			src = m.open(s, l.abs)
			open[l.abs] = src
		}
		if l.Source = src; src == nil || !previews {
			continue
		}
		text, read := lines[src.Path]
		if !read && len(lines) < maxOutsidePreviews {
			if f, err := m.out.Read(src.Path); err == nil && f.Kind == repo.KindText {
				text = strings.Split(f.Content, "\n")
			}
			lines[src.Path] = text
		}
		l.read(text)
	}
}

// open asks the door for one file that an answer of s points at.
//
// An answer may come after trust was taken back. It opens nothing then: the
// manager has let go of the server before the door forgets, and the lock keeps
// both from happening between the look and the entry.
func (m *Manager) open(s *Server, abs string) *outside.Source {
	m.outMu.RLock()
	defer m.outMu.RUnlock()
	if s == nil || s.dropped() {
		return nil
	}
	if src, ok := m.out.Admit(abs); ok {
		return &src
	}
	return nil
}

// opened gives the file at a path that nobody vouches for (a link in a text),
// if an answer opened it already.
func (m *Manager) opened(abs string) *outside.Source {
	src, ok := m.out.Named(abs)
	if !ok {
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil
		}
		if src, ok = m.out.Named(real); !ok {
			return nil
		}
	}
	return &src
}

// forgetOutside closes the files that answers opened. The servers that gave them
// were let go of before.
func (m *Manager) forgetOutside() {
	m.outMu.Lock()
	defer m.outMu.Unlock()
	m.out.Forget()
}

// prepareAny is prepare for a question that can also be asked in a library's
// file, by its absolute path, once an answer opened it.
func (m *Manager) prepareAny(ctx context.Context, name string) (*Server, Status, bool) {
	if !filepath.IsAbs(name) {
		return m.prepare(ctx, name)
	}
	if !m.Trusted() {
		return nil, Status{Lang: LangOf(name), State: StateUntrusted}, false
	}
	src, ok := m.out.Named(name)
	if !ok {
		return nil, Status{State: StateMissing, Message: outside.ErrNotNamed.Error() + "."}, false
	}
	// The language is that of the library, not of the name or of who gave the
	// answer: svelteserver points into .d.ts files, and does not take them.
	s, st, ok := m.connect(ctx, Lang(src.Lang))
	if !ok || s.spec.Lang != TypeScript {
		return s, st, ok
	}
	// tsserver (vtsls) knows nothing of a file that is not open. The others read
	// their libraries by themselves; gopls would load one more module for it.
	var unread error
	err := s.give(name, false, func() (repo.File, error) {
		f, err := m.out.Read(name)
		unread = err
		return f.File, err
	})
	if unread != nil {
		return nil, Status{State: StateMissing, Message: unread.Error() + "."}, false
	}
	if err != nil {
		return nil, st, false
	}
	return s, s.Status(), true
}

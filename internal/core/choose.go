package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// PickFolder shows the system's folder dialog and returns the folder the user
// picked, "" when cancelled. The shell shows it outside the web view.
type PickFolder func() (string, error)

// ErrNotChosen: the screen may open only folders the user chose. It says
// nothing about the path, not even whether it exists.
var ErrNotChosen = errors.New("고른 적이 없는 폴더입니다. 「폴더 열기」로 골라 주세요")

// ErrGone: the folder is not there. The screen knows the last folder by these
// words (App.svelte), for it says less of one that nobody asked for just now.
var ErrGone = errors.New("폴더가 없습니다")

var errNoRight = errors.New("읽을 권한이 없습니다")

// whyShut says in the reader's words why a folder cannot be opened; the system's
// own are English and have the path once more.
func whyShut(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return shut{ErrGone, err}
	case errors.Is(err, fs.ErrPermission):
		return shut{errNoRight, err}
	}
	return err
}

type shut struct{ why, err error }

func (s shut) Error() string   { return s.why.Error() }
func (s shut) Unwrap() []error { return []error{s.why, s.err} }

// absolute gives the absolute path the user meant, "~/" included.
func absolute(dir string) (string, error) {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, rest)
		}
	}
	return filepath.Abs(dir)
}

// realPath is where dir leads. A folder that is not there keeps its absolute path.
func realPath(dir string) string {
	abs, err := absolute(dir)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// PickRepo lets the user pick a folder, which may be opened from then on. A
// script on the screen can only make the dialog appear. "" means cancelled.
func (c *Core) PickRepo() (string, error) {
	if c.opts.PickFolder == nil {
		return "", nil
	}
	dir, err := c.opts.PickFolder()
	if err != nil || dir == "" {
		return "", err
	}
	real := realPath(dir)
	c.choose(real)
	return real, nil
}

func (c *Core) choose(real string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chosen = append(c.chosen, real)
}

// mayOpen reports whether the user chose the folder at real, a real path: on
// the command line, in the folder dialog of this run, or earlier, so that it
// is in the recent list. All three were recorded as real paths; a link put in
// the place of one since then leads to a folder nobody chose.
func (c *Core) mayOpen(real string) bool {
	c.mu.Lock()
	ok := slices.Contains(c.chosen, real)
	c.mu.Unlock()
	if ok || real == "" {
		return ok
	}
	return c.openedBefore(real)
}

// openedBefore reports whether dir is in the recent list, letter for letter.
func (c *Core) openedBefore(dir string) bool {
	st, _ := c.store.Load()
	return slices.Contains(st.RecentRepos, dir)
}

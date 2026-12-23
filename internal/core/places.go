package core

import (
	"os"

	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/settings"
)

// lastFolder is the folder the screen opens by itself at the start: the last one
// opened, unless a folder was named on the command line, the user turned it off,
// or the app ended while that folder was being opened the last time.
func (c *Core) lastFolder(st settings.Settings) string {
	if c.initial != "" || !st.Reopens() || len(st.RecentRepos) == 0 {
		return ""
	}
	last := st.RecentRepos[0]
	if places.LeftOpening(c.dataDir) == last {
		return ""
	}
	// OpenRepo takes real paths only; another folder is not opened in its place
	if fi, err := os.Stat(last); err != nil || !fi.IsDir() || realPath(last) != last {
		return ""
	}
	return last
}

// Places gives where the user was reading in the open folder, without the files
// that are not there any more.
func (c *Core) Places() (places.Places, error) {
	c.mu.Lock()
	r, s := c.repo, c.places
	c.mu.Unlock()
	if r == nil {
		return places.Places{}, ErrNoRepo
	}
	return s.Load().Only(func(path string) bool {
		st, err := r.Stat(path) // through the root: a link that leaves it is an error
		return err == nil && st.Mode.IsRegular() && st.Exists
	}), nil
}

// SetPlaces keeps where the user is reading in root. It comes late, so root may
// not be the open folder any more; it is dropped then.
//
// The first one also tells that the folder is open and the screen is at rest
// (places.Opening), so the screen sends one after opening a folder even when
// there is no tab. Nothing else tells that: a window whose page hangs can still
// be closed in good order.
func (c *Core) SetPlaces(root string, p places.Places) error {
	c.mu.Lock()
	r, s := c.repo, c.places
	c.mu.Unlock()
	if r == nil {
		return ErrNoRepo
	}
	if r.Path() != root {
		return nil
	}
	c.settled(root)
	return s.Save(p)
}

// settled takes the mark of a folder being opened back, once.
func (c *Core) settled(root string) {
	c.mu.Lock()
	marked := c.opening == root
	if marked {
		c.opening = ""
	}
	c.mu.Unlock()
	if marked {
		places.Opened(c.dataDir, root)
	}
}

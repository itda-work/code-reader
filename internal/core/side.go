package core

import "github.com/itda-work/code-reader/internal/repo"

// WatchSide makes rel the file in the side pane, watched beside the one of
// WatchFile; "" stops that. The event is the same EventFileChanged. The history
// being read for the main pane goes on: last authors are drawn only there.
func (c *Core) WatchSide(rel, hash string) error {
	if rel == "" {
		c.side.Stop()
		return nil
	}
	r := c.current()
	if r == nil {
		return ErrNoRepo
	}
	if _, err := repo.CleanRel(rel); err != nil {
		return err
	}
	c.side.Watch(r, rel, hash)
	if m := c.manager(); m != nil {
		m.Viewed(rel)
	}
	return nil
}

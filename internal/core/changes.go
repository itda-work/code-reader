package core

import (
	"context"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
)

// EventChangesMoved is emitted, without data, when the work tree or HEAD moved
// while the change inbox is watched (WatchChanges).
const EventChangesMoved = "changes:moved"

func (c *Core) newInbox(r *repo.Repo) *changes.Inbox {
	return changes.New(changes.Options{Repo: r, Trust: c.trust, DataDir: c.dataDir, Interval: c.opts.TreeInterval,
		OnMoved: func() {
			if c.emit != nil {
				c.emit.Emit(EventChangesMoved, struct{}{})
			}
		}})
}

func (c *Core) changeInbox() (*changes.Inbox, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inbox == nil {
		return nil, ErrNoRepo
	}
	return c.inbox, nil
}

// Changes tells what differs between base and the folder. "" is the stored
// base, or HEAD; else one RecentCommits gave, or the stored one.
func (c *Core) Changes(base string) (changes.Set, error) {
	b, err := c.changeInbox()
	if err != nil {
		return changes.Set{}, err
	}
	return b.Changes(context.Background(), base)
}

// RecentCommits lists the commits that may be chosen as the base.
func (c *Core) RecentCommits() ([]changes.CommitRow, error) {
	b, err := c.changeInbox()
	if err != nil {
		return nil, err
	}
	return b.Recent(context.Background())
}

// ChangeText gives both sides of a file of the last Changes. This is the only
// way earlier file contents reach the screen.
func (c *Core) ChangeText(set int, path string) (changes.Sides, error) {
	b, err := c.changeInbox()
	if err != nil {
		return changes.Sides{}, err
	}
	return b.Text(context.Background(), set, path)
}

// ReadMarks gives what was read of each of these files.
func (c *Core) ReadMarks(paths []string) (map[string]readmarks.FileMarks, error) {
	b, err := c.changeInbox()
	if err != nil {
		return nil, err
	}
	return b.ReadMarks(paths), nil
}

// SetRead saves which declarations of path are read: "saved", or "stale" when
// the file is no longer what token names. A script on the screen can call it
// with whatever it likes, so a mark says what the screen said, no more.
func (c *Core) SetRead(set int, path, token string, units map[string][]string) (string, error) {
	b, err := c.changeInbox()
	if err != nil {
		return "", err
	}
	return b.SetRead(set, path, token, units)
}

// SetBase stores the base, by the rule of Changes.
func (c *Core) SetBase(base string) error {
	b, err := c.changeInbox()
	if err != nil {
		return err
	}
	return b.SetBase(context.Background(), base)
}

// WatchChanges begins or ends watching the folder for EventChangesMoved.
func (c *Core) WatchChanges(on bool) error {
	b, err := c.changeInbox()
	if err != nil {
		return err
	}
	b.Watch(on)
	return nil
}

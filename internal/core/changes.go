package core

import (
	"context"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
)

// EventChangesMoved is emitted, without data, when the work tree or HEAD moved
// while the change inbox is watched (WatchChanges).
const EventChangesMoved = "changes:moved"

func (c *Core) newInbox(r *repo.Repo) *changes.Inbox {
	return changes.New(changes.Options{Repo: r, Trust: c.trust, DataDir: c.dataDir, Interval: c.opts.TreeInterval,
		Secret: chat.Secret, // one list for all that leaves the folder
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

// CommitChanges tells what commits, newest first as RecentCommits gave them,
// changed together. The answer takes the place of the last one.
func (c *Core) CommitChanges(commits []string) (changes.Set, error) {
	b, err := c.changeInbox()
	if err != nil {
		return changes.Set{}, err
	}
	return b.CommitChanges(context.Background(), commits)
}

// RecentCommits lists the commits that may be chosen as the base or read by
// themselves: 100, or 1,000 with more.
func (c *Core) RecentCommits(more bool) ([]changes.CommitRow, error) {
	b, err := c.changeInbox()
	if err != nil {
		return nil, err
	}
	return b.Recent(context.Background(), more)
}

// ChangeText gives both sides of a file of the last Changes or CommitChanges.
// This is the only way what git has of a file reaches the screen.
func (c *Core) ChangeText(set int, path string) (changes.Sides, error) {
	b, err := c.changeInbox()
	if err != nil {
		return changes.Sides{}, err
	}
	return b.Text(context.Background(), set, path)
}

// ChangeReasons gives what was written with the changes hunks of path: the
// messages of the commits that wrote their lines and the names of new tests.
// This is the only way the message of a commit reaches the screen.
func (c *Core) ChangeReasons(set int, path, token, name string, hunks []changes.Hunk) (changes.Reasons, error) {
	b, err := c.changeInbox()
	if err != nil {
		return changes.Reasons{}, err
	}
	return b.Reasons(context.Background(), set, path, token, name, hunks)
}

// ReadText gives the text of a file of the last Changes as it was when its
// declaration key was last marked read; nil when it is not kept.
func (c *Core) ReadText(set int, path, key string) (*string, error) {
	b, err := c.changeInbox()
	if err != nil {
		return nil, err
	}
	return b.ReadText(set, path, key)
}

// KeptTexts tells how much is kept of what was read, in any folder and in none.
func (c *Core) KeptTexts() (changes.Kept, error) {
	b, err := c.changeInbox()
	if err != nil {
		return changes.Kept{All: readmarks.KeptAll(c.dataDir)}, nil
	}
	return b.KeptTexts(), nil
}

// ClearTexts deletes the texts kept for this work tree, or all. Marks stay.
func (c *Core) ClearTexts(all bool) error {
	b, err := c.changeInbox()
	if err != nil && all {
		return readmarks.ClearAll(c.dataDir)
	}
	if err != nil {
		return err
	}
	return b.ClearTexts(all)
}

// ReadMarks gives what was read of each of these files, for what set compares.
func (c *Core) ReadMarks(set int, paths []string) (map[string]readmarks.FileMarks, error) {
	b, err := c.changeInbox()
	if err != nil {
		return nil, err
	}
	return b.ReadMarks(set, paths), nil
}

// SetRead saves which declarations of path are read: "saved", or "stale" when
// the file is no longer what token names. A script on the screen can call it
// with whatever it likes, so a mark says what the screen said, no more. undo
// takes the last marks of them back.
func (c *Core) SetRead(set int, path, token string, units map[string][]string, undo bool) (string, error) {
	b, err := c.changeInbox()
	if err != nil {
		return "", err
	}
	return b.SetRead(set, path, token, units, undo)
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

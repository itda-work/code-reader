package core

import (
	"context"
	"errors"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
)

// ReasonRow is a row of the change inbox: the name and the hunks that go with
// ChangeReasons, and which of the hunks are shown as one.
type ReasonRow struct {
	Name   string                `json:"name"`
	Hunks  []changes.Hunk        `json:"hunks"`
	Groups []changes.ReasonGroup `json:"groups"`
}

// AskedReasons is the answer about one file, by row and group as they were sent.
type AskedReasons struct {
	State  changes.State        `json:"state"`  // OK, Old or Failed
	Reason string               `json:"reason"` // why something failed, in the app's words
	Stop   bool                 `json:"stop"`   // it would be the same with the next file, or the user stopped it
	Asked  int                  `json:"asked"`  // how many groups were asked about this time; what is known is not
	Rows   [][]chat.AskedReason `json:"rows"`
}

// ErrNotNoticed refuses to send anything before the user was told what goes out.
var ErrNotNoticed = errors.New("무엇이 나가는지 알리는 안내를 아직 보지 않았습니다")

func (c *Core) newReasons(r *repo.Repo) *chat.Reasons {
	return chat.NewReasons(chat.Options{Repo: r, DataDir: c.dataDir, Finder: c.opts.Finder,
		Settings: func() settings.Chat { st, _ := c.store.Load(); return st.Chat }})
}

// AskReasons has the user's Claude Code pick, from what was written with the
// changes of path, why each group of hunks was made. It uses the subscription.
// The screen sends ranges of lines and names, never a text.
func (c *Core) AskReasons(set int, path, token string, rows []ReasonRow) (AskedReasons, error) {
	if st, err := c.store.Load(); err != nil || !st.ChatPanel.ReasonsNoticed {
		return AskedReasons{}, ErrNotNoticed
	}
	return c.reasonsOf((*chat.Reasons).Ask, set, path, token, rows)
}

// KnownReasons gives the answers of AskReasons that still hold. It starts nothing.
func (c *Core) KnownReasons(set int, path, token string, rows []ReasonRow) (AskedReasons, error) {
	return c.reasonsOf((*chat.Reasons).Known, set, path, token, rows)
}

// StopReasons ends what AskReasons is at. What was answered stays.
func (c *Core) StopReasons() {
	c.mu.Lock()
	a := c.reasons
	c.mu.Unlock()
	if a != nil {
		a.Stop()
	}
}

func (c *Core) reasonsOf(ask func(*chat.Reasons, context.Context, chat.Sheet) chat.Told, set int, path, token string, rows []ReasonRow) (AskedReasons, error) {
	c.mu.Lock()
	inbox, reasons := c.inbox, c.reasons // of the same folder
	c.mu.Unlock()
	if inbox == nil {
		return AskedReasons{}, ErrNoRepo
	}
	mine := make([]changes.Row, len(rows))
	for i, r := range rows {
		mine[i] = changes.Row(r)
	}
	if err := changes.CheckRows(mine); err != nil {
		return AskedReasons{}, err
	}
	names, err := inbox.Names(set, path)
	if err != nil && !errors.Is(err, changes.ErrOld) {
		return AskedReasons{}, err
	}
	if err != nil {
		return AskedReasons{State: changes.Old, Rows: allAs(rows, chat.Unasked)}, nil
	}
	told := ask(reasons, context.Background(), chat.Sheet{Path: path, Names: names, Read: func(ctx context.Context) ([]chat.Piece, error) {
		groups, err := inbox.Asked(ctx, set, path, token, mine)
		return piecesOf(groups, inbox.Of(set)), err
	}})
	switch {
	case errors.Is(told.Err, changes.ErrBadHunks):
		return AskedReasons{}, told.Err
	case errors.Is(told.Err, changes.ErrOld), errors.Is(told.Err, chat.ErrClosed):
		return AskedReasons{State: changes.Old, Asked: told.Asked, Rows: allAs(rows, chat.Unasked)}, nil
	case errors.Is(told.Err, context.Canceled): // stopped before anything was asked
		return AskedReasons{State: changes.OK, Stop: true, Rows: allAs(rows, chat.Unasked)}, nil
	case told.Err != nil:
		return AskedReasons{State: changes.Failed, Reason: inbox.Why(told.Err), Asked: told.Asked, Rows: allAs(rows, chat.Failed)}, nil
	case told.Closed:
		return AskedReasons{State: changes.OK, Asked: told.Asked, Rows: allAs(rows, chat.Closed)}, nil
	}
	out := AskedReasons{State: changes.OK, Stop: told.Stop, Asked: told.Asked, Rows: allAs(rows, chat.Unasked)}
	if told.Problem != nil {
		out.State, out.Reason = changes.Failed, told.Problem.Message
	}
	n := 0
	for i := range out.Rows {
		n += copy(out.Rows[i], told.Reasons[n:])
	}
	return out, nil
}

// allAs is an answer that says the same of every group.
func allAs(rows []ReasonRow, state string) [][]chat.AskedReason {
	out := make([][]chat.AskedReason, len(rows))
	for i, r := range rows {
		out[i] = make([]chat.AskedReason, len(r.Groups))
		for j := range out[i] {
			out[i][j].State = state
		}
	}
	return out
}

var kinds = map[string]string{"title": chat.CommitTitle, "text": chat.CommitText, "comment": chat.NewComment, "test": chat.NewTest}

// piecesOf puts what the inbox found in the words of the one who asks. The two do
// not know each other.
func piecesOf(rows [][]changes.Group, of string) []chat.Piece {
	var out []chat.Piece
	for _, row := range rows {
		for _, g := range row {
			p := chat.Piece{Diff: g.Diff, Of: of}
			for _, w := range g.Written {
				p.Evidence = append(p.Evidence, chat.Evidence{Kind: kinds[w.From], At: w.At, Text: w.Text, Path: w.Path})
			}
			out = append(out, p)
		}
	}
	return out
}

package core

import (
	"context"

	"github.com/itda-work/code-reader/internal/lsp"
)

// EventProblems carries an lsp.ProblemsMoved: ask Problems and FolderProblems again.
const EventProblems = "lsp:problems"

func (c *Core) emitProblems(p lsp.ProblemsMoved) {
	if c.emit != nil {
		c.emit.Emit(EventProblems, p)
	}
}

// Hover asks what the name at path:line:col is.
func (c *Core) Hover(path string, line, col int) (lsp.HoverAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.HoverAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Hover(ctx, path, lsp.Position{Line: line, Col: col}), nil
}

// Highlights asks where in path the name at line:col is.
func (c *Core) Highlights(path string, line, col int) (lsp.HighlightAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.HighlightAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Highlights(ctx, path, lsp.Position{Line: line, Col: col}), nil
}

// Problems gives what is known of the errors in path. Asking also has them
// looked for, when that is due.
func (c *Core) Problems(path string) (lsp.ProblemAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.ProblemAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.Problems(ctx, path), nil
}

// FolderProblems gives what is known of the errors in all files of lang.
func (c *Core) FolderProblems(lang string) (lsp.ProblemAnswer, error) {
	m := c.manager()
	if m == nil {
		return lsp.ProblemAnswer{}, ErrNoRepo
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return m.FolderProblems(ctx, lsp.Lang(lang)), nil
}

// CheckNow looks for errors in the files of lang now, because the user asked.
func (c *Core) CheckNow(lang string) error {
	m := c.manager()
	if m == nil {
		return ErrNoRepo
	}
	return m.CheckNow(lsp.Lang(lang))
}

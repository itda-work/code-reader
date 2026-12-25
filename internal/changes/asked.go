package changes

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
)

// What Reasons finds, put together with the lines themselves, for the one who
// picks a reason from it (internal/chat/reasons.go, by way of internal/core).

// ReasonGroup is hunks of a row that are shown as one.
type ReasonGroup struct {
	Hunks    []int       `json:"hunks"`    // places in the hunks of the row
	Comments []LineRange `json:"comments"` // new comments, on lines of the new side
}

// LineRange is lines from 1, both ends included.
type LineRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Row is a row of the change inbox: what Reasons is asked with, and its groups.
type Row struct {
	Name   string
	Hunks  []Hunk
	Groups []ReasonGroup
}

// Written is one text that was written with a group: From is "title" or "text" of
// a commit, "comment" or "test". At is the commit, the number of the comment's
// first line or the name of the test; Path the file of the latter two.
type Written struct{ From, At, Text, Path string }

// Group is the changed lines of a ReasonGroup, marked as in a diff, and what was
// written with them.
type Group struct {
	Diff    string
	Written []Written
}

// maxRanges bounds the comments of one question.
const maxRanges = 20_000

// ErrNotText refuses a file one side of which is no text to send on.
var ErrNotText = errors.New("링크, 너무 큰 파일, UTF-8 글이 아닌 파일은 보내지 않습니다")

// ErrOld means that the set or the file is not what was asked about.
var ErrOld = errStale

// Names gives the names of path, a file of the set with this id: its own and, if
// it had another before, that. Nothing is read.
func (b *Inbox) Names(id int, path string) ([]string, error) {
	f, _, ok, err := b.file(id, path)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, ErrOld
	case f.OldPath != "":
		return []string{f.Path, f.OldPath}, nil
	}
	return []string{f.Path}, nil
}

// CheckRows refuses rows that cannot be: every row's hunks are held to the rule of
// Reasons, all of them together to its limit, and a group is a run
// of hunks of its row, of which no other has one.
func CheckRows(rows []Row) error {
	hunks, ranges := 0, 0
	for _, r := range rows {
		hunks += len(r.Hunks)
		for _, g := range r.Groups {
			ranges += len(g.Comments)
		}
	}
	if hunks > maxHunks || len(rows) > maxHunks || ranges > maxRanges {
		return ErrBadHunks
	}
	for _, r := range rows {
		if len([]rune(r.Name)) > maxRowName || !wellFormed(r.Hunks) || len(r.Groups) > len(r.Hunks) {
			return ErrBadHunks
		}
		taken := make([]bool, len(r.Hunks))
		for _, g := range r.Groups {
			if len(g.Hunks) == 0 {
				return ErrBadHunks
			}
			for i, h := range g.Hunks {
				if h < 0 || h >= len(r.Hunks) || taken[h] || i > 0 && h != g.Hunks[i-1]+1 {
					return ErrBadHunks
				}
				taken[h] = true
			}
			last := 0
			for _, c := range g.Comments {
				if c.From <= last || c.To < c.From || !slices.ContainsFunc(g.Hunks, func(h int) bool {
					return r.Hunks[h].NewFrom > 0 && r.Hunks[h].NewFrom <= c.From && c.To <= r.Hunks[h].NewTo
				}) {
					return ErrBadHunks
				}
				last = c.To
			}
		}
	}
	return nil
}

// Asked gives the groups of rows of path with what was written with each, in the
// order they were sent. A question of Reasons neither waits for this nor ends it,
// nor the other way round.
func (b *Inbox) Asked(ctx context.Context, id int, path, token string, rows []Row) ([][]Group, error) {
	if err := CheckRows(rows); err != nil {
		return nil, err
	}
	if !b.trusted() {
		return nil, gitlist.ErrNotTrusted
	}
	f, set, ok, err := b.file(id, path)
	if err != nil {
		return nil, err
	}
	known := b.factsOf(id)
	if !ok || known == nil {
		return nil, ErrOld
	}
	ctx, done := b.work(ctx, b.o.Timeout)
	defer done()
	out, err := b.asked(context.WithValue(ctx, slowly{}, true), known, f, set, token, rows)
	if !b.trusted() {
		return nil, gitlist.ErrNotTrusted
	}
	if _, ok := b.current(id); !ok {
		return nil, ErrOld
	}
	return out, err
}

// Of names what the set with this id compares, "" when it is not the last one.
func (b *Inbox) Of(id int) string {
	set, ok := b.current(id)
	if !ok {
		return ""
	}
	return string(set.Scope) + " " + set.Base
}

// Why puts an error of Asked in the app's words.
func (b *Inbox) Why(err error) string {
	if errors.Is(err, ErrNotText) {
		return err.Error()
	}
	return b.failed(err).Reason
}

func (b *Inbox) asked(ctx context.Context, known *facts, f File, set Set, token string, rows []Row) ([][]Group, error) {
	now, err := b.nowOf(ctx, f, set, token)
	if err != nil {
		return nil, err
	}
	old, _, err := b.committed(ctx, oldPath(f), f.old)
	if err != nil {
		return nil, err
	}
	for _, side := range []*repo.File{now, old} {
		if side != nil && (side.Kind != repo.KindText || side.InvalidUTF8) {
			return nil, ErrNotText
		}
	}
	if now == nil && f.Kind != Removed || old == nil && f.old.ID != "" { // a link has no text
		return nil, ErrNotText
	}
	news, olds := screenLines(textIn(now)), screenLines(textIn(old))
	out := make([][]Group, len(rows))
	for i, row := range rows {
		out[i] = []Group{}
		if len(row.Groups) == 0 {
			continue
		}
		for _, h := range row.Hunks {
			if h.OldTo > len(olds) {
				return nil, ErrBadHunks
			}
		}
		r, err := b.reasons(ctx, known, f, set, token, row.Name, row.Hunks, now)
		if err != nil {
			return nil, err
		}
		var who []origin
		if slices.ContainsFunc(row.Groups, func(g ReasonGroup) bool { return len(g.Comments) > 0 }) {
			if who, err = b.origins(ctx, known, f, set, token, news); err != nil {
				return nil, err
			}
		}
		for _, g := range row.Groups {
			out[i] = append(out[i], Group{Diff: diffOf(g, row.Hunks, olds, news), Written: writtenWith(g, r, f.Path, news, who)})
		}
	}
	return out, nil
}

// diffOf writes the lines of a group: what went, what came, and what stayed
// between two of its hunks where the place of that is known.
func diffOf(g ReasonGroup, hunks []Hunk, olds, news []string) string {
	var out []string
	add := func(sign string, lines []string) {
		for _, l := range lines {
			out = append(out, sign+l)
		}
	}
	oldAt, newAt := 0, 0 // the last line that was written of each side; 0: not known
	for _, i := range g.Hunks {
		h := hunks[i]
		between := 0
		switch {
		case newAt > 0 && h.NewFrom > newAt:
			between = h.NewFrom - 1 - newAt
			add(" ", news[newAt:newAt+between])
		case oldAt > 0 && h.OldFrom > oldAt:
			between = h.OldFrom - 1 - oldAt
			add(" ", olds[oldAt:oldAt+between])
		default: // how many lines are between is not known, so from here on neither place is
			oldAt, newAt = 0, 0
		}
		if h.OldFrom > 0 {
			add("-", olds[h.OldFrom-1:h.OldTo])
			oldAt = h.OldTo
		} else if oldAt > 0 {
			oldAt += between
		}
		if h.NewFrom > 0 {
			add("+", news[h.NewFrom-1:h.NewTo])
			newAt = h.NewTo
		} else if newAt > 0 {
			newAt += between
		}
	}
	return strings.Join(out, "\n")
}

// item begins a point of a list.
var item = regexp.MustCompile(`^(?:[-*+•]|\d{1,3}[.)])\s`)

// writtenWith puts together what was written with a group.
func writtenWith(g ReasonGroup, r Reasons, path string, news []string, who []origin) []Written {
	var out []Written
	var commits []int
	for _, h := range g.Hunks {
		for _, c := range r.Hunks[h].Commits {
			if !slices.Contains(commits, c) {
				commits = append(commits, c)
			}
		}
	}
	for _, i := range commits {
		c := r.Commits[i]
		if c.Title != "" {
			out = append(out, Written{From: "title", At: c.Hash, Text: c.Title})
		}
		var part []string
		end := func() {
			if len(part) > 0 {
				out = append(out, Written{From: "text", At: c.Hash, Text: strings.Join(part, " ")})
			}
			part = nil
		}
		for _, l := range c.Body {
			if l == "" || item.MatchString(l) {
				end()
			}
			if l != "" {
				part = append(part, l)
			}
		}
		end()
	}
	for _, c := range g.Comments {
		var part []string
		first := 0
		end := func() {
			if len(part) > 0 {
				out = append(out, Written{From: "comment", At: strconv.Itoa(first), Text: strings.Join(part, " "), Path: path})
			}
			part, first = nil, 0
		}
		for no := c.From; no <= c.To; no++ {
			if o := who[no-1]; o == before || o == unsure { // not known to be of this change
				end()
				continue
			}
			if l := bare(news[no-1]); l != "" {
				if len(part) == 0 {
					first = no
				}
				part = append(part, l)
			}
		}
		end()
	}
	for _, t := range r.Tests {
		out = append(out, Written{From: "test", At: t.Name, Text: t.Name, Path: t.Path})
	}
	return out
}

var (
	opens  = regexp.MustCompile(`^(?:/{2,}!?|/\*+!?|\*+/|\*+(?:\s|$)|#+!?(?:\s|$)|--+(?:\s|$)|;+(?:\s|$)|<!--+|\{-|"""|''')\s*`)
	closes = regexp.MustCompile(`\s*(?:\*+/|--+>|-\}|"""|''')$`)
)

// bare is the text of a line with a comment, without the signs around it. Which
// signs a language has is not looked up: where there is code before the comment,
// the whole line stays.
func bare(line string) string {
	l := strings.TrimSpace(line)
	l = l[len(opens.FindString(l)):]
	return strings.TrimSpace(closes.ReplaceAllString(l, ""))
}

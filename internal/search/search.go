// Package search finds text in the files of an opened folder.
//
// It is Go code in the app's process; no other program is started. The files
// searched are the folder's listing (repo.Files: names confirmed inside the
// folder) and every file's content comes from repo.Read, the one path by
// which contents reach the screen, so a link that leads out of the folder is
// refused there like anywhere else. Binary files and files over the size
// limit are skipped (repo.Read reports them without content).
package search

import (
	"context"
	"errors"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/itda-work/code-reader/internal/repo"
)

// DefaultMax is how many matches a search gives before it stops and says
// there are more.
const DefaultMax = 1000

// Options say what to look for.
type Options struct {
	Query         string `json:"query"`
	CaseSensitive bool   `json:"caseSensitive"`
	Word          bool   `json:"word"`   // whole words only
	Regexp        bool   `json:"regexp"` // Query is a regular expression (RE2 syntax)
	Max           int    `json:"max"`    // 0: DefaultMax
}

// Pos is a 1-based line and a column in UTF-16 code units from 0, as the
// screen and the language servers count.
type Pos struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Match is one place found. It has the shape of a language-server location
// so the screen shows it in the same list.
type Match struct {
	Path  string `json:"path"`
	Start Pos    `json:"start"`
	End   Pos    `json:"end"`
	// Preview is the start line, or on a long line a piece of it around the
	// match with "…" where it was cut. PreviewCol is the line's UTF-16 column
	// where the piece starts (0 when nothing was cut before it).
	Preview    string `json:"preview"`
	PreviewCol int    `json:"previewCol"`
	// LineHash is FNV-1a (32 bits) of the whole start line's UTF-8 bytes
	// without a trailing CR, so the screen can tell whether the line still
	// reads the same on disk, also where the preview left it out.
	LineHash uint32 `json:"lineHash"`
}

// Summary is what a finished search reports.
type Summary struct {
	Files    int     `json:"files"`    // files in the listing
	Searched int     `json:"searched"` // text files read
	Skipped  int     `json:"skipped"`  // binary, too large, missing, refused or unreadable
	Matches  int     `json:"matches"`
	More     bool    `json:"more"` // stopped at the limit: there are more
	FirstMs  float64 `json:"firstMs"`
	TotalMs  float64 `json:"totalMs"`
	Canceled bool    `json:"canceled"`
}

// ErrEmpty is returned for an empty query.
var ErrEmpty = errors.New("search: empty query")

// PreviewMax is the most UTF-16 units a preview shows (ellipses aside);
// PreviewBefore is how many runes of a long line it keeps before the match.
const (
	PreviewMax    = 300
	PreviewBefore = 80
)

// preview cuts the line line[ls:le] around the match starting at byte a:
// up to PreviewBefore runes before it, then up to PreviewMax UTF-16 units in
// all. Only the piece is walked, never the whole line. startCol is a's
// UTF-16 column; the result's column is where the piece starts.
func preview(line string, a, startCol int) (string, int) {
	s, col := a, startCol
	for i := 0; i < PreviewBefore && s > 0; i++ {
		r, n := utf8.DecodeLastRuneInString(line[:s])
		s -= n
		col -= utf16.RuneLen(r)
	}
	for i := 0; i < joinMax && joined(line, s); i++ {
		r, n := utf8.DecodeLastRuneInString(line[:s])
		s -= n
		col -= utf16.RuneLen(r)
	}
	e, units := s, 0
	for e < len(line) {
		r, n := utf8.DecodeRuneInString(line[e:])
		u := utf16.RuneLen(r)
		if u < 0 {
			u = 1 // invalid byte: shown as U+FFFD, one unit
		}
		if units+u > PreviewMax {
			break
		}
		units += u
		e += n
	}
	p := line[s:max(a, WholeCut(line, e))]
	if s > 0 {
		p = "…" + p
	}
	if e < len(line) {
		p += "…"
	}
	return p, col
}

// joinMax is how many runes a cut moves at most to leave a picture whole.
const joinMax = 16

// WholeCut is at, a place between two runes of s, or one a little before it where a
// cut leaves a picture whole.
func WholeCut(s string, at int) int {
	for i, p := 0, at; i < joinMax && p > 0; i++ {
		if !joined(s, p) {
			return p
		}
		_, n := utf8.DecodeLastRuneInString(s[:p])
		p -= n
	}
	return at
}

// joined says whether what is before s[at:] and what follows are drawn as one:
// an emoji of several, or a word that a joiner holds together. Cut there, the
// screen would show half of it, and the joiner as a letter that hides.
func joined(s string, at int) bool {
	if at <= 0 || at >= len(s) {
		return false
	}
	joiner := func(r rune) bool { return r == 0x200c || r == 0x200d }
	r, _ := utf8.DecodeRuneInString(s[at:])
	before, _ := utf8.DecodeLastRuneInString(s[:at])
	return joiner(before) || joiner(r) || r == 0x20e3 || r >= 0xfe00 && r <= 0xfe0f ||
		r >= 0x1f3fb && r <= 0x1f3ff || r >= 0xe0020 && r <= 0xe007f
}

func fnv32a(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// Compile checks the options and returns the matcher.
func Compile(o Options) (*regexp.Regexp, error) {
	if o.Query == "" {
		return nil, ErrEmpty
	}
	pat := o.Query
	if !o.Regexp {
		pat = regexp.QuoteMeta(pat)
	}
	if !o.CaseSensitive {
		pat = "(?i)" + pat
	}
	return regexp.Compile("(?m)" + pat)
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordAt reports whether s[a:b] stands as a whole word: where its edge is a
// word character, the character beyond is not.
func wordAt(s string, a, b int) bool {
	if first, _ := utf8.DecodeRuneInString(s[a:]); isWord(first) && a > 0 {
		if prev, _ := utf8.DecodeLastRuneInString(s[:a]); isWord(prev) {
			return false
		}
	}
	if last, _ := utf8.DecodeLastRuneInString(s[:b]); isWord(last) && b < len(s) {
		if next, _ := utf8.DecodeRuneInString(s[b:]); isWord(next) {
			return false
		}
	}
	return true
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// rawMatches gives the match positions of re in content in order, asking the
// regexp for no more than it needs: n at first, twice as many each time the
// caller wants more. The regexp stops scanning at the n-th match, so a file
// is read only as far as the matches used. Positions are found from the
// start of content each time, so anchors and \b see the real text around.
func rawMatches(re *regexp.Regexp, content string, n int, each func(a, b int) bool) {
	done := 0
	for {
		idx := re.FindAllStringIndex(content, n)
		for _, m := range idx[done:] {
			if !each(m[0], m[1]) {
				return
			}
		}
		if len(idx) < n {
			return // no more in the file
		}
		done = len(idx)
		n *= 2
	}
}

// FindIn returns the matches of re in content (the file rel), at most max
// (0: no limit). The work for one match does not grow with the length of its
// line: lines and columns are counted on from the match before, and each line
// is measured (end, hash) once.
func FindIn(re *regexp.Regexp, word bool, rel, content string, max int) []Match {
	var out []Match
	// the line holding the current match: number, start, end (without CR), hash
	line, ls, le := 1, 0, -1
	var hash uint32
	// a column already counted on this line: byte offset and UTF-16 column
	colOff, col := 0, 0
	moveTo := func(a int) {
		for {
			nl := strings.IndexByte(content[ls:], '\n')
			if nl < 0 || ls+nl >= a {
				break
			}
			ls += nl + 1
			line++
			le = -1
			colOff, col = ls, 0
		}
		if le < 0 {
			if nl := strings.IndexByte(content[ls:], '\n'); nl >= 0 {
				le = ls + nl
			} else {
				le = len(content)
			}
			if le > ls && content[le-1] == '\r' {
				le--
			}
			hash = fnv32a(content[ls:le])
		}
		col += utf16Len(content[colOff:a])
		colOff = a
	}
	n := 64
	if max > 0 {
		n = max + 1
	}
	rawMatches(re, content, n, func(a, b int) bool {
		if a == b {
			return true // empty matches (a*, ^) find nothing to show
		}
		if word && !wordAt(content, a, b) {
			return true
		}
		moveTo(a)
		end := Pos{Line: line, Col: col + utf16Len(content[a:b])}
		if k := strings.Count(content[a:b], "\n"); k > 0 { // a regular expression across lines
			endStart := strings.LastIndexByte(content[:b], '\n') + 1
			end = Pos{Line: line + k, Col: utf16Len(content[endStart:b])}
		}
		lineEnd := le
		if a > lineEnd {
			lineEnd = a // a match on the CR itself
		}
		p, pcol := preview(content[ls:lineEnd], a-ls, col)
		out = append(out, Match{Path: rel, Start: Pos{Line: line, Col: col}, End: end, Preview: p, PreviewCol: pcol, LineHash: hash})
		return max <= 0 || len(out) < max
	})
	return out
}

// Run searches the folder and passes matches to emit in batches, as they are
// found, from one goroutine at a time. It stops at the limit, when ctx ends,
// or when every file was read.
func Run(ctx context.Context, r *repo.Repo, o Options, emit func([]Match)) (Summary, error) {
	t0 := time.Now()
	re, err := Compile(o)
	if err != nil {
		return Summary{}, err
	}
	limit := o.Max
	if limit <= 0 {
		limit = DefaultMax
	}
	listing, err := r.Files(ctx)
	if err != nil {
		return Summary{}, err
	}
	sum := Summary{Files: len(listing.Files)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Files are read side by side but given out in the listing's order: a
	// result waits for the files before it. The window bounds how far the
	// readers may run ahead of the oldest file not yet given out.
	type job struct {
		i   int
		rel string
	}
	type found struct {
		i       int
		matches []Match
		text    bool
	}
	const window = 256
	names := make(chan job)
	results := make(chan found, 64)
	tokens := make(chan struct{}, window)
	var wg sync.WaitGroup
	workers := min(8, max(2, runtime.NumCPU()))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range names {
				if ctx.Err() != nil {
					results <- found{i: j.i}
					continue
				}
				f, err := r.Read(j.rel)
				if err != nil || f.Kind != repo.KindText {
					results <- found{i: j.i}
					continue
				}
				// one over the limit, so a file holding more than the limit
				// still says there are more
				results <- found{i: j.i, matches: FindIn(re, o.Word, j.rel, f.Content, limit+1), text: true}
			}
		}()
	}
	go func() {
		defer close(names)
		for i, rel := range listing.Files {
			select {
			case tokens <- struct{}{}:
			case <-ctx.Done():
				return
			}
			select {
			case names <- job{i, rel}:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	// in order: hold results until the files before them are in
	waiting := map[int]found{}
	next := 0
	ordered := make(chan found, window)
	go func() {
		defer close(ordered)
		for f := range results {
			waiting[f.i] = f
			for {
				g, ok := waiting[next]
				if !ok {
					break
				}
				delete(waiting, next)
				next++
				ordered <- g
				<-tokens
			}
		}
	}()

	var batch []Match
	last := time.Now()
	flush := func() {
		if len(batch) > 0 {
			emit(batch)
			batch = nil
			last = time.Now()
		}
	}
	for f := range ordered {
		if sum.More || ctx.Err() != nil {
			continue // drain
		}
		if f.text {
			sum.Searched++
		} else {
			sum.Skipped++
		}
		for _, m := range f.matches {
			if sum.Matches >= limit {
				sum.More = true
				cancel()
				break
			}
			if sum.Matches == 0 {
				sum.FirstMs = msSince(t0)
			}
			sum.Matches++
			batch = append(batch, m)
		}
		// the first match goes out at once, then in batches
		if len(batch) > 0 && (sum.Matches == len(batch) || len(batch) >= 200 || time.Since(last) > 40*time.Millisecond) {
			flush()
		}
	}
	flush()
	if ctx.Err() != nil && !sum.More {
		sum.Canceled = true
	}
	sum.TotalMs = msSince(t0)
	return sum, nil
}

func msSince(t time.Time) float64 { return float64(time.Since(t).Microseconds()) / 1000 }

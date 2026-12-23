package changes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/repo"
)

// noBase says why the reader has to choose the base.
type noBase struct{ why string }

func (e noBase) Error() string { return e.why }

const converted = "변환되는 파일이라 바뀌었는지 알 수 없습니다"

// recent is how old a file's time must be before its hash is remembered: a
// second write within the clock's step would leave the same stamp.
const recent = 2 * time.Second

// tree is what a commit holds.
type tree struct {
	commit string
	files  map[string]gitlist.Entry
	odd    map[string]gitlist.Entry
}

// remembered is a hash worked out earlier. against is what it was compared
// with, since LF is worked out only when they differ.
type remembered struct {
	sum     repo.Sum
	against string
}

// found is one file of the base or of the listing, as it is on disk.
type found struct {
	path  string
	entry gitlist.Entry // of the base; ID "" when it is not there
	now   gitlist.Entry // what a new file is, for pair
	node  repo.Node
	sum   repo.Sum
	err   error
}

// scan compares the folder with the base. When HEAD moves meanwhile it looks
// once more.
func (b *Inbox) scan(ctx context.Context, asked string) (Set, map[string]File, error) {
	var set Set
	var files map[string]File
	before, err := gitlist.Marks(b.o.Trust, b.folder())
	for try := 0; err == nil; try++ {
		if set, files, err = b.look(ctx, asked); err != nil {
			break
		}
		var after gitlist.Mark
		if after, err = gitlist.Marks(b.o.Trust, b.folder()); err != nil || after == before {
			break
		}
		if try == 1 {
			set.Notes = append(set.Notes, "훑는 동안 커밋이 옮겨 갔습니다. 다시 훑어야 맞습니다")
			break
		}
		before = after
	}
	return set, files, err
}

func (b *Inbox) look(ctx context.Context, asked string) (Set, map[string]File, error) {
	var set Set
	store, prefix, err := b.marks()
	if err != nil {
		return set, nil, err
	}
	stored := store.Load()
	set.MarksProblem = stored.Problem
	if set.Head, err = b.head(ctx); err != nil {
		return set, nil, err
	}
	if set.Base, err = b.choose(asked, stored, set.Head); err != nil {
		return set, nil, err
	}
	base, err := b.treeOf(ctx, set.Base)
	if err != nil {
		if set.Base != set.Head && (errors.Is(err, gitlist.ErrUnreadable) || errors.Is(err, gitlist.ErrNotAllowed)) {
			err = noBase{"저장한 기준 커밋을 읽을 수 없습니다."}
		}
		return set, nil, err
	}
	if set.Head != set.Base {
		log, err := gitlist.Commits(ctx, b.o.Trust, b.folder(), set.Head, false)
		if err != nil {
			return set, nil, err
		}
		set.Ahead = ahead(log, set.Base)
	}
	list, nested, err := gitlist.ListTrusted(ctx, b.o.Trust, b.folder())
	if err != nil {
		return set, nil, err
	}
	sparse, err := gitlist.Sparse(ctx, b.o.Trust, b.folder())
	if err != nil {
		return set, nil, err
	}

	var out []File
	add := func(p string, k Kind, old gitlist.Entry) { out = append(out, File{Path: p, Kind: k, old: old}) }
	names := b.o.Repo.Names()
	known := map[string]bool{} // names on disk that are accounted for
	var there []found          // in the base and on disk
	var gone, added []found
	modules, away := 0, 0
	for _, p := range slices.Sorted(maps.Keys(base.files)) {
		e := base.files[p]
		n, ok, err := names.Find(p)
		if e.Mode == "160000" {
			modules++
			known[p] = !ok || n.IsDir() // a file in its place is a new one
			continue
		}
		switch {
		case err != nil:
			out = append(out, File{Path: p, Kind: Unknown, Reason: b.why(err), old: e})
		case ok && !n.IsDir():
			known[n.Path] = true
			there = append(there, found{path: p, entry: e, node: n})
		case sparse[p]:
			away++
		default:
			gone = append(gone, found{path: p, entry: e})
		}
	}
	for _, p := range list {
		// The listing has the name of the index, which on a disk that ignores
		// case may not be the name the file has now.
		n, ok, err := names.FindAnyCase(p)
		switch {
		case err != nil:
			if base.files[p].ID == "" {
				out = append(out, File{Path: p, Kind: Unknown, Reason: b.why(err)})
			}
		case !ok || known[n.Path]:
		case n.IsDir():
			known[n.Path] = true
			modules++
		case n.Mode() != "":
			known[n.Path] = true
			added = append(added, found{path: n.Path, node: n})
		}
	}
	if len(gone) > 0 {
		// only then can one of the new files be an old one under another name
		for i := range added {
			added[i].entry.ID = gone[0].entry.ID // for its length
		}
	}
	if err := b.hash(ctx, there, added); err != nil {
		return set, nil, err
	}

	var differ []found
	var modes, runs []string // files whose mode changed too; new ones that may be run
	for _, f := range there {
		mode := f.node.Mode()
		link := f.entry.Mode == "120000"
		same := f.err == nil && f.sum.ID == f.entry.ID
		if link && mode == "100755" || !link && mode != "120000" && mode != "" && mode != f.entry.Mode && !same {
			modes = append(modes, f.path)
		}
		switch {
		case mode == "" || link != (mode == "120000"):
			add(f.path, Type, f.entry)
		case f.err != nil:
			out = append(out, File{Path: f.path, Kind: Unknown, Reason: b.why(f.err), old: f.entry})
		case f.sum.ID != f.entry.ID && f.sum.LF != f.entry.ID:
			differ = append(differ, f)
		case mode != f.entry.Mode && same:
			add(f.path, Mode, f.entry)
		case mode != f.entry.Mode:
			add(f.path, Changed, f.entry) // no kind says "line ends and mode"
		case !same:
			add(f.path, LineEndings, f.entry)
		}
	}
	paths := make([]string, 0, len(differ))
	for _, f := range differ {
		if f.entry.Mode != "120000" {
			paths = append(paths, f.path)
		}
	}
	conv, err := gitlist.Converted(ctx, b.o.Trust, b.folder(), paths)
	if err != nil {
		return set, nil, err
	}
	for _, f := range differ {
		if conv[f.path] {
			out = append(out, File{Path: f.path, Kind: Unknown, Reason: converted, old: f.entry})
			continue
		}
		add(f.path, Changed, f.entry)
	}
	for i, f := range added {
		added[i].now = gitlist.Entry{Mode: f.node.Mode(), ID: f.sum.ID}
	}
	for _, f := range pair(gone, added) {
		out = append(out, f)
		if f.Kind == Added {
			if n, ok, _ := names.Find(f.Path); ok && n.Mode() == "100755" {
				runs = append(runs, f.Path)
			}
		}
	}
	for i := range out {
		out[i].Fold = fold(out[i])
	}

	// files that hold a mark made under this base and are as they were
	listed := make(map[string]bool, len(out))
	for _, f := range out {
		listed[f.Path] = true
	}
	for p, units := range stored.Files {
		rel, in := strings.CutPrefix(p, prefix)
		if !in || listed[rel] {
			continue
		}
		if _, err := repo.CleanRel(rel); err != nil {
			continue
		}
		for _, m := range units {
			if m.Base == set.Base {
				out = append(out, File{Path: rel, Kind: Same, old: base.files[rel]})
				break
			}
		}
	}
	files := set.hold(out, len(base.odd))

	if prefix != "" {
		set.Notes = append(set.Notes, "연 폴더 안의 변경만 봅니다")
	}
	set.note(modules+nested, "하위 저장소 %d개는 안을 보지 않았습니다")
	set.note(away, "스파스 체크아웃으로 꺼내지 않은 파일 %d개는 지운 것으로 보지 않았습니다")
	set.noteModes(modes, runs)
	set.note(len(base.odd), "기준에 이 폴더에 둘 수 없는 이름의 파일이 %d개 있어 뺐습니다")
	return set, files, nil
}

// hold puts files into the set by their paths, as many as it takes, and gives
// them by path. odd is how many were left out before.
func (s *Set) hold(files []File, odd int) map[string]File {
	slices.SortFunc(files, func(x, y File) int { return strings.Compare(x.Path, y.Path) })
	s.Skipped = odd
	if n := len(files) - MaxFiles; n > 0 {
		s.Skipped += n
		files = files[:MaxFiles]
	}
	s.Files = files
	by := make(map[string]File, len(files))
	for _, f := range files {
		by[f.Path] = f
	}
	return by
}

func (s *Set) note(n int, format string) {
	if n > 0 {
		s.Notes = append(s.Notes, fmt.Sprintf(format, n))
	}
}

// noteModes names the files whose mode changed with their content, and the new
// ones that may be run: no kind says it.
func (s *Set) noteModes(modes, runs []string) {
	if len(modes) > 0 {
		s.Notes = append(s.Notes, "실행 권한도 바뀐 파일: "+some(modes))
	}
	if len(runs) > 0 {
		s.Notes = append(s.Notes, "실행할 수 있는 새 파일: "+some(runs))
	}
}

// some names the first few of paths and counts the rest.
func some(paths []string) string {
	const few = 3
	slices.Sort(paths)
	var out []string
	for _, p := range paths[:min(few, len(paths))] {
		out = append(out, author.Clean(p, 200))
	}
	s := strings.Join(out, ", ")
	if n := len(paths) - few; n > 0 {
		s += fmt.Sprintf(" 외 %d개", n)
	}
	return s
}

// treeOf is what commit holds; nothing for "".
func (b *Inbox) treeOf(ctx context.Context, commit string) (tree, error) {
	if commit == "" {
		return tree{}, nil
	}
	b.mu.Lock()
	t := b.tree
	b.mu.Unlock()
	if t.commit == commit {
		return t, nil
	}
	files, odd, err := gitlist.Tree(ctx, b.o.Trust, b.folder(), commit)
	if err != nil {
		return tree{}, err
	}
	t = tree{commit: commit, files: files, odd: odd}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ctx.Err() == nil {
		b.tree = t
	}
	return t, nil
}

// hash fills in the sums of the files that have something to be compared with.
func (b *Inbox) hash(ctx context.Context, lists ...[]found) error {
	b.mu.Lock()
	memory := b.memory // only read from here on; replaced below
	b.mu.Unlock()
	next := map[string]remembered{}
	var mu sync.Mutex
	jobs := make(chan *found, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for f := range jobs {
				if ctx.Err() != nil {
					continue
				}
				want := f.entry.ID
				m, ok := memory[f.node.Path]
				if !ok || m.sum.Stamp != f.node.Stamp() || len(m.sum.ID) != len(want) || m.sum.ID != want && m.against != want {
					m = remembered{against: want}
					m.sum, f.err = b.o.Repo.Sum(ctx, f.node, want)
				}
				f.sum = m.sum
				if f.err == nil && time.Since(m.sum.Stamp.ModTime) > recent {
					mu.Lock()
					next[f.node.Path] = m
					mu.Unlock()
				}
			}
		})
	}
	for _, l := range lists {
		for i := range l {
			if l[i].entry.ID != "" && l[i].node.Mode() != "" {
				jobs <- &l[i]
			}
		}
	}
	close(jobs)
	wg.Wait()
	b.mu.Lock()
	defer b.mu.Unlock()
	if ctx.Err() == nil {
		b.memory = next
	}
	return ctx.Err()
}

// pair makes files of what went and what came. The same content under a new
// name is one renamed file; of several, the one that kept its last name.
func pair(gone, added []found) []File {
	left := map[gitlist.Entry][]found{}
	for _, f := range gone {
		left[f.entry] = append(left[f.entry], f)
	}
	var out []File
	taken := map[string]bool{}
	for _, keepName := range []bool{true, false} {
		for _, f := range added {
			k := f.now
			if taken[f.path] || k.ID == "" {
				continue
			}
			i := slices.IndexFunc(left[k], func(g found) bool { return !keepName || path.Base(g.path) == path.Base(f.path) })
			if i < 0 {
				continue
			}
			g := left[k][i]
			left[k] = slices.Delete(left[k], i, i+1)
			taken[f.path] = true
			out = append(out, File{Path: f.path, OldPath: g.path, Kind: Renamed, old: g.entry, new: f.now})
		}
	}
	for _, f := range added {
		if !taken[f.path] {
			out = append(out, File{Path: f.path, Kind: Added, new: f.now})
		}
	}
	for _, fs := range left {
		for _, f := range fs {
			out = append(out, File{Path: f.path, Kind: Removed, old: f.entry})
		}
	}
	return out
}

// locks are the files a package manager writes.
var locks = map[string]bool{
	"Cargo.lock": true, "Gemfile.lock": true, "Pipfile.lock": true, "Podfile.lock": true, "bun.lock": true, "bun.lockb": true,
	"composer.lock": true, "flake.lock": true, "go.sum": true, "gradle.lockfile": true, "mix.lock": true, "npm-shrinkwrap.json": true,
	"package-lock.json": true, "pdm.lock": true, "pixi.lock": true, "pnpm-lock.yaml": true, "poetry.lock": true, "pubspec.lock": true,
	"pylock.toml": true, "uv.lock": true, "yarn.lock": true,
}

// fold tells why a file need not be read line by line, "" when it must.
func fold(f File) string {
	switch f.Kind {
	case LineEndings:
		return "lineEndings"
	case Renamed:
		return "renamed"
	case Added, Removed, Changed:
		if locks[path.Base(f.Path)] {
			return "lock"
		}
	}
	return ""
}

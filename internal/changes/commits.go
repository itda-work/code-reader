package changes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"

	"github.com/itda-work/code-reader/internal/gitlist"
)

// What commits changed: two lists of names from git, held against each other.
// No file of the folder is read, and neither the base nor the marks of the work
// tree are touched.

// row is what Recent told of a commit.
type row struct {
	parents []string
	subject string
	cut     bool // it has no parent here, but the history was cut (a shallow clone)
}

// refusal says why commits cannot be read, in the app's words.
type refusal string

func (r refusal) Error() string { return string(r) }

const cutHere = refusal("얕은 복제라 이 커밋 앞의 이력이 이 기기에 없을 수 있습니다. 무엇이 바뀌었는지 알 수 없습니다")

// CommitChanges tells what commits, newest first, changed together: the first
// parent of the oldest against the newest. All must have come from Recent, and
// none may be outside of what is shown: the list mixes the commits of branches.
func (b *Inbox) CommitChanges(ctx context.Context, commits []string) (Set, error) {
	return b.run(ctx, Commits, func(ctx context.Context) (Set, map[string]File, error) { return b.between(ctx, commits) })
}

func (b *Inbox) between(ctx context.Context, commits []string) (Set, map[string]File, error) {
	var set Set
	store, prefix, err := b.marks()
	if err != nil {
		return set, nil, err
	}
	b.mu.Lock()
	offered := len(commits) > 0 && len(commits) <= len(b.rows)
	for i := 0; offered && i < len(commits); i++ {
		_, offered = b.rows[commits[i]]
	}
	if !offered {
		b.mu.Unlock()
		return set, nil, ErrNotOffered
	}
	first, last := commits[len(commits)-1], commits[0]
	begin := b.rows[first]
	outside, extra, beyond := span(b.rows, commits)
	b.mu.Unlock()
	set.Head = last
	set.chosen, set.merge = slices.Clone(commits), len(commits) == 1 && len(begin.parents) > 1
	set.MarksProblem = store.Load().Problem
	if outside > 0 {
		return set, nil, refusal(fmt.Sprintf("고른 커밋들이 이어져 있지 않습니다. 가장 오래된 것부터 가장 새것까지의 이력에 %d개가 들어 있지 않습니다", outside))
	}
	if len(begin.parents) == 0 {
		// asked again: the history may have been cut since the list was made
		shallow, err := gitlist.Shallow(ctx, b.o.Trust, b.folder())
		if err != nil {
			return set, nil, err
		}
		if begin.cut || shallow {
			return set, nil, cutHere
		}
	} else {
		set.Base = begin.parents[0]
	}
	var old tree // stays apart from b.tree, which is of the base
	if set.Base != "" {
		if old.files, old.odd, err = gitlist.Tree(ctx, b.o.Trust, b.folder(), set.Base); err != nil {
			return set, nil, err
		}
	}
	now, odd, err := gitlist.Tree(ctx, b.o.Trust, b.folder(), last)
	if err != nil {
		return set, nil, err
	}

	var out []File
	var gone, added []found
	var modes, runs []string
	modules := 0
	for _, p := range slices.Sorted(maps.Keys(either(old.files, now))) {
		was, is := old.files[p], now[p]
		if was == is {
			continue
		}
		if was.Mode == gitlink || is.Mode == gitlink {
			modules++
			if was.Mode == gitlink { // a file in its place is a new one
				was = gitlist.Entry{}
			}
			if is.Mode == gitlink {
				is = gitlist.Entry{}
			}
		}
		link, linked := is.Mode == "120000", was.Mode == "120000"
		f := File{Path: p, Kind: Changed, old: was, new: is}
		switch {
		case was == is: // submodules only
			continue
		case was.ID == "":
			added = append(added, found{path: p, now: is})
			continue
		case is.ID == "":
			gone = append(gone, found{path: p, entry: was})
			continue
		case link != linked:
			f.Kind = Type
		case was.ID == is.ID:
			f.Kind = Mode
		}
		if was.Mode != is.Mode && f.Kind != Mode && !link {
			if !linked || is.Mode == "100755" {
				modes = append(modes, p)
			}
		}
		out = append(out, f)
	}
	for _, f := range pair(gone, added) {
		if f.Kind == Added && f.new.Mode == "100755" {
			runs = append(runs, f.Path)
		}
		out = append(out, f)
	}
	for i := range out {
		out[i].Fold = fold(out[i])
		out[i].token = tokenOf(out[i], prefix)
	}
	strange := 0
	for p := range either(old.odd, odd) {
		if old.odd[p] != odd[p] {
			strange++
		}
	}
	files := set.hold(out, strange)
	if len(begin.parents) > 1 {
		if first == last {
			set.Notes = append(set.Notes, "병합 커밋이라 첫 부모와 견주었습니다")
		} else {
			set.Notes = append(set.Notes, "가장 오래된 것이 병합 커밋이라 그 첫 부모와 견주었습니다")
		}
	}
	set.note(extra, "고르지 않은 커밋 %d개의 변경도 들어 있습니다. 사이에 합쳐진 가지의 커밋이 그렇습니다")
	if beyond {
		set.Notes = append(set.Notes, "목록에 없는 커밋의 변경도 들어 있을 수 있습니다")
	}
	if prefix != "" {
		set.Notes = append(set.Notes, "연 폴더 안의 변경만 봅니다")
	}
	set.note(modules, "바뀐 하위 저장소 %d개는 안을 보지 않았습니다")
	set.noteModes(modes, runs)
	set.note(strange, "이 폴더에 둘 수 없는 이름의 바뀐 파일 %d개를 뺐습니다")
	return set, files, nil
}

// gitlink is the mode of a submodule.
const gitlink = "160000"

// either has every name of a and of b.
func either(a, b map[string]gitlist.Entry) map[string]gitlist.Entry {
	all := make(map[string]gitlist.Entry, max(len(a), len(b)))
	maps.Copy(all, a)
	maps.Copy(all, b)
	return all
}

// span holds the chosen commits, newest first, against what is shown for them:
// the commits the newest has and the first parent of the oldest has not, by the
// parents in rows. outside is how many of the chosen are not among those, extra
// how many of those were not chosen. beyond: some may not be in rows at all.
func span(rows map[string]row, commits []string) (outside, extra int, beyond bool) {
	var had map[string]bool
	if p := rows[commits[len(commits)-1]].parents; len(p) > 0 {
		had = history(rows, p[0])
	}
	has := history(rows, commits[0])
	chosen := make(map[string]bool, len(commits))
	for _, c := range commits {
		if !chosen[c] && (!has[c] || had[c]) {
			outside++
		}
		chosen[c] = true
	}
	for c := range has {
		if had[c] {
			continue
		}
		r, listed := rows[c]
		beyond = beyond || !listed || r.cut
		if listed && !chosen[c] {
			extra++
		}
	}
	return outside, extra, beyond
}

// history has c and all before it, up to the first that are not in rows.
func history(rows map[string]row, c string) map[string]bool {
	seen := map[string]bool{c: true}
	for next := []string{c}; len(next) > 0; {
		c, next = next[0], next[1:]
		for _, p := range rows[c].parents {
			if !seen[p] {
				seen[p] = true
				next = append(next, p)
			}
		}
	}
	return seen
}

// tokenOf names a change between commits by both of its sides, so that the same
// change is the same in one commit and in several, and another change that ends
// in the same content is not.
func tokenOf(f File, prefix string) string {
	from := ""
	if f.OldPath != "" {
		from = prefix + f.OldPath
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %s\n%s %s\n%s", f.old.Mode, f.old.ID, f.new.Mode, f.new.ID, from))
	return hex.EncodeToString(sum[:])
}

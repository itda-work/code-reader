package lsp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// What a check read, and whether that is there now. This is the only place that
// says if an answer is old: it holds as long as every file has the text that its
// readers (the compiler, the build scripts, cargo) had. Nobody tells what they
// had. But if nothing happened to a file since its first reader began, it is what
// is there after the check. The time of a file is not asked for that, since who
// puts an old file in its place (mv, cp -p, git stash) may set it.
//
// Path dependencies outside the folder, what git ignores and what is no Rust
// (include_str!, the inputs of build scripts) are among these files, and the
// follower of the folder (watch.Tree) does not look at them. The repository names
// some, and may name any place: of files outside only the stamps are taken, and
// no answer has their names.

// maxFar bounds how many inputs of build scripts are looked at. 20,000 take
// 28 ms. Only a test sets another.
var maxFar = 20000

// farPause: a look may take a hundredth of the time.
const farPause = 100

const farLeft = "검사가 읽은 파일이 많아, 그 가운데 일부는 바뀌어도 알아채지 못합니다. 바꾼 뒤에는 '지금 검사'를 누르세요."

// fileStamp tells a file from the same one before, zero when it is gone.
type fileStamp struct {
	Size, Mod, Changed int64
	Dev                int32
	Ino                uint64
	Dir                bool
}

func stampOf(p string) (st fileStamp) {
	if fi, err := os.Stat(p); err == nil {
		st.Size, st.Mod, st.Dir = fi.Size(), fi.ModTime().UnixNano(), fi.IsDir()
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			st.Changed, st.Dev, st.Ino = sys.Ctimespec.Nano(), sys.Dev, sys.Ino
		}
	}
	return st
}

func modTime(p string) time.Time {
	if fi, err := os.Stat(p); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// touches tells when something last happened to a file: it was written, given
// other times, put there under its name or taken away, also with a folder it is
// in. Only the system sets this time (ctime). It keeps what it saw of folders.
type touches map[string]time.Time

// of is that time for p. For what is not there it is that of the nearest folder.
func (t touches) of(p string) time.Time {
	at, there := t.own(p, true)
	for !there && p != filepath.Dir(p) {
		p = filepath.Dir(p)
		var up time.Time
		up, there = t.own(p, true)
		at = later(at, up)
	}
	return later(at, t.above(filepath.Dir(p)))
}

// above is when dir or a folder it is in was moved, or a link to one of them.
func (t touches) above(dir string) time.Time {
	at, had := t[dir]
	if !had {
		t[dir] = at // links may lead in a circle
		at, _ = t.own(dir, false)
		if up := filepath.Dir(dir); up != dir {
			at = later(at, t.above(up))
		}
		t[dir] = at
	}
	return at
}

// own is what happened to p itself and, when it is a link, to where it leads. Of a
// folder it is, but with all, only that it was moved: what is added to it or taken
// away sets both of its times.
func (t touches) own(p string, all bool) (at time.Time, there bool) {
	fi, err := os.Lstat(p)
	if err != nil {
		return at, false
	}
	link := fi.Mode()&os.ModeSymlink != 0
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && (all || link || st.Ctimespec != st.Mtimespec) {
		at = changeTime(st.Ctimespec)
	}
	if link {
		to, _ := os.Readlink(p)
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(p), to)
		}
		if !all {
			at = later(at, t.above(to))
		} else if _, err := os.Stat(p); !errors.Is(err, syscall.ELOOP) {
			at = later(at, t.of(to))
		}
	}
	return at, true
}

// changeTime is ts. A disk that keeps only seconds says in which one it was: that
// is taken for its end.
func changeTime(ts syscall.Timespec) time.Time {
	sec, ns := ts.Unix()
	if ns == 0 {
		sec++
	}
	return time.Unix(sec, ns)
}

func later(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

// reading is what a check knows of a file, or of a folder that a build script
// named: what is there after it.
type reading struct {
	Stamp fileStamp
	Text  string // the hash of the text, or of the names in the folder; "" when it was not read
	Sure  bool   // that its readers read this
}

func (a reading) same(b reading) bool { return a.Stamp == b.Stamp || a.Text != "" && a.Text == b.Text }

// look reads p, but not again what is as was has it, and nothing outside of the
// opened folder.
func (m *Manager) look(p string, was reading) (is reading, text string) {
	is.Stamp = stampOf(p)
	rel, in := relUnder(m.o.Repo.Path(), p)
	if is.Stamp == was.Stamp {
		is.Text = was.Text
	} else if !in || is.Stamp == (fileStamp{}) {
	} else if st, err := m.o.Repo.Stat(rel); err == nil && st.Dir {
		ents, _ := m.o.Repo.DirStamps(rel)
		sum := sha256.Sum256([]byte(strings.Join(slices.Sorted(maps.Keys(ents)), "\x00")))
		is.Text = hex.EncodeToString(sum[:])
	} else if f, err := m.o.Repo.Read(rel); err == nil {
		is.Text, text = f.Hash, f.Content
	}
	return is, text
}

// reader is what read files when cargo ran: a compile, a build script, cargo.
type reader struct {
	pkg          string // the id of its crate, "" when cargo keeps nothing of it
	made         string // the hash in the names of what a compile makes
	files        []string
	began, ended time.Time // ended is only that of a build script that ran
}

// madeFrom is a file that something in the output folder was made from.
type madeFrom struct {
	reading
	Read []int64 // when its readers began
	Own  bool    // it was written while a build script that reads it ran: by that, perhaps
}

// note writes down what the readers read, now that they are done, and gives it for
// each crate. was is the same from before, after clean; named gets what the sources
// have as text only.
func (c *cargoRunner) note(reads []reader, was map[string]map[string]madeFrom, named map[string]bool) map[string]map[string]madeFrom {
	is := map[string]reading{}
	for _, rd := range reads {
		for _, p := range rd.files {
			if _, had := is[p]; had || under(p, c.target) {
				continue
			}
			if rel, in := relUnder(c.m.o.Repo.Path(), p); in && filepath.Ext(p) == ".rs" {
				now, text := c.m.look(p, reading{})
				is[p] = now
				textOnly(rel, text, named)
			} else {
				is[p], _ = c.m.look(p, c.prev[p])
			}
		}
	}
	// only now: what happens to a file after it was looked at has to be seen
	at, now := touches{}, map[string]map[string]madeFrom{}
	for _, rd := range reads {
		if rd.pkg != "" && now[rd.pkg] == nil {
			now[rd.pkg] = map[string]madeFrom{}
		}
		for _, p := range rd.files {
			f, ok := is[p]
			if !ok {
				continue
			}
			old, had := was[rd.pkg][p]
			touched, began := at.of(p), rd.began.UnixNano()
			own := !touched.Before(rd.began) && !touched.After(rd.ended)
			switch {
			case touched.Before(rd.began):
				f.Sure = true
			case !had:
			case slices.Contains(old.Read, began): // not made again: clean has seen that it need not be
				f.Sure = old.Sure && old.same(f)
			case own: // a script that writes the same each time has read it, or will find it as it was
				f.Sure = old.Own && old.same(f)
			case !rd.ended.IsZero() && f.Stamp == fileStamp{} && stampOf(filepath.Dir(p)) == fileStamp{}:
				// a script may ask for what is not there; what rustc read was there
				f.Sure = old.Sure && old.Stamp == f.Stamp
			}
			if rd.pkg != "" {
				all, had := now[rd.pkg][p]
				now[rd.pkg][p] = madeFrom{reading{f.Stamp, f.Text, f.Sure && (!had || all.Sure)}, append(all.Read, began), own || all.Own}
			}
			if other, had := c.of.read[p]; had {
				f.Sure = f.Sure && other.Sure && other.same(f)
			}
			c.of.read[p] = f
		}
	}
	return now
}

// differs says whether p is not what the check read. Of a source that it did not
// read it says whether that may have come, come back or gone since it began: then
// something happened to its folder too. Any other file is one that cargo looks for.
func (r *checkRun) differs(m *Manager, p string, at touches) bool {
	if was, had := r.read[p]; had {
		is, _ := m.look(p, was)
		return !was.Sure || !was.same(is)
	}
	rel, ok := relUnder(m.o.Repo.Path(), p)
	return ok && Rust.relevant(rel) && !at.of(p).Before(r.began) &&
		(filepath.Ext(p) != ".rs" || !at.of(filepath.Dir(p)).Before(r.began))
}

// workspace lists what cargo reads first for the crate in dir: the Cargo.toml and
// the settings there and above, and the lock file, which lies beside a Cargo.toml
// and may not be there yet. none are those of them that are not there.
func workspace(dir string) (files, none []string) {
	for ; ; dir = filepath.Dir(dir) {
		for _, name := range []string{"Cargo.toml", ".cargo/config.toml", ".cargo/config", "rust-toolchain.toml", "rust-toolchain"} {
			p := filepath.Join(dir, name)
			if stampOf(p) == (fileStamp{}) {
				none = append(none, p)
				continue
			}
			files = append(files, p)
			if name == "Cargo.toml" {
				files = append(files, filepath.Join(dir, "Cargo.lock"))
			}
		}
		if dir == filepath.Dir(dir) {
			return files, none
		}
	}
}

// missed has the check know of files outside of the folder that cargo looked for
// and did not find: nothing else tells when one comes. When their folder changed is
// not asked, since that of the home folder does all the time.
func (c *cargoRunner) missed(files []string) {
	for _, p := range files {
		if _, in := relUnder(c.m.o.Repo.Path(), p); !in {
			if _, had := c.of.read[p]; !had {
				c.of.read[p] = reading{Sure: true}
			}
		}
	}
}

// scriptReads lists, for each package that has a build script, the files and
// folders the script reads. rustc knows nothing of them. The script tells cargo
// (the file output beside its OUT_DIR). When it does not, or it did not come to
// its end, they are all files of the package, as they are for cargo.
func (c *cargoRunner) scriptReads(ctx context.Context, out *cargoOut, pkgs []cargoPackage, began time.Time) (reads []reader) {
	for _, p := range pkgs {
		for _, t := range p.Targets {
			if slices.Contains(t.Kind, "custom-build") {
				out.manifest[p.ID], out.scripts[p.ID] = p.Manifest, out.scripts[p.ID]
			}
		}
	}
	n, root := 0, c.m.o.Repo.Path()
	now := sync.OnceValue(func() crateFiles { // with what came since the check began, and a script may have read
		if is := c.m.crateFiles(ctx); len(is.listed) > 0 {
			return is
		}
		return c.crateFiles
	})
	for _, id := range slices.Sorted(maps.Keys(out.scripts)) {
		runs := out.scripts[id]
		if len(runs) == 0 {
			runs = []string{""}
		}
		pkg := filepath.Dir(out.manifest[id])
		for _, dir := range runs {
			rd := reader{pkg: id, began: began}
			add := func(p string) bool {
				if n++; n > maxFar && !under(p, c.target) {
					c.of.more = true
					return false
				}
				rd.files = append(rd.files, p)
				return true
			}
			if under(dir, c.target) { // a macro can write such a line to cargo's output too
				if t := modTime(filepath.Join(filepath.Dir(dir), "invoked.timestamp")); !t.IsZero() {
					rd.began, rd.ended = t, modTime(filepath.Join(filepath.Dir(dir), "stderr"))
				}
			}
			paths, told := rerunIf(dir, c.target)
			for _, p := range paths {
				if !filepath.IsAbs(p) {
					p = filepath.Join(pkg, p)
				}
				if !everything(p, false, add) {
					break
				}
			}
			rel, in := relUnder(root, pkg)
			switch {
			case told:
			case !in || !c.listed[filepath.Join(rel, "Cargo.toml")]:
				everything(pkg, true, add)
			default: // of a package in the folder these are, for cargo too, what git does not ignore
				dirs := map[string]bool{}
				for _, f := range now().crates[rel] {
					d := filepath.Join(root, filepath.Dir(f))
					if !dirs[d] && !add(d) || !everything(filepath.Join(root, f), true, add) {
						break
					}
					dirs[d] = true // what is added to it, or taken away
				}
			}
			reads = append(reads, rd)
		}
	}
	return reads
}

// rerunIf reads what the build script with this OUT_DIR told cargo of when to
// run it again. told is false when it said nothing of that.
func rerunIf(outDir, target string) (paths []string, told bool) {
	if !under(outDir, target) {
		return nil, false
	}
	f, err := os.Open(filepath.Join(filepath.Dir(outDir), "output"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 16<<20))
	for l := range bytes.Lines(b) {
		said, ok := strings.CutPrefix(strings.TrimSpace(string(l)), "cargo:")
		key, val, _ := strings.Cut(strings.TrimPrefix(said, ":"), "=")
		switch {
		case ok && key == "rerun-if-changed":
			paths, told = append(paths, val), true
		case ok && key == "rerun-if-env-changed":
			told = true
		}
	}
	return paths, told
}

// everything gives p, and when it is a folder all that is in it, to add, until
// that says no. Like cargo it goes through links, but into each folder once.
// .git and what a tool marks as its output (CACHEDIR.TAG, as in target) are left
// out; with one also the packages below.
func everything(p string, one bool, add func(string) bool) bool {
	type id struct {
		dev int32
		ino uint64
	}
	seen := map[id]bool{}
	for todo := []string{p}; len(todo) > 0; todo = todo[1:] {
		p := todo[0]
		fi, err := os.Stat(p)
		if err != nil || !fi.IsDir() {
			if !add(p) {
				return false
			}
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			if seen[id{st.Dev, st.Ino}] {
				continue
			}
			seen[id{st.Dev, st.Ino}] = true
		}
		ents, _ := os.ReadDir(p)
		has := func(name string) bool {
			return slices.ContainsFunc(ents, func(e os.DirEntry) bool { return e.Name() == name })
		}
		if has("CACHEDIR.TAG") || one && len(seen) > 1 && has("Cargo.toml") {
			continue
		}
		if !add(p) {
			return false
		}
		for _, e := range ents {
			switch at := filepath.Join(p, e.Name()); {
			case e.Name() == ".git":
			case e.Type()&(os.ModeDir|os.ModeSymlink) != 0:
				todo = append(todo, at)
			case !add(at):
				return false
			}
		}
	}
	return true
}

// follow looks every few seconds at the files of the last check, also at those that
// nothing else follows, and says once of each that changed that it did. A check
// begins, as always, only when the screen asks.
func (c *checker) follow(ctx context.Context) {
	var of *checkRun
	var last map[string]fileStamp
	for pause := c.t.far; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		c.mu.Lock()
		r, running := c.last, c.run != nil
		c.mu.Unlock()
		pause = c.t.far
		if r == nil || running || c.m.problemsMode() == settings.ProblemsOff {
			continue
		}
		if of != r {
			of, last = r, map[string]fileStamp{}
		}
		t0 := time.Now()
		var moved []string
		for p, was := range r.read {
			if st, had := last[p]; had {
				was.Stamp = st
			}
			if is := stampOf(p); is != was.Stamp {
				last[p], moved = is, append(moved, p)
			}
		}
		pause = max(pause, farPause*time.Since(t0))
		if len(moved) > 0 && ctx.Err() == nil && c.outdate(moved) {
			c.m.problemsMoved(Rust)
		}
	}
}

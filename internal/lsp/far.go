package lsp

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// What a check depends on is more than the follower of the folder (watch.Tree)
// looks at: path dependencies outside the folder, what git ignores, what is no
// Rust (include_str!, the inputs of build scripts). The checker looks at those
// itself. The repository names some of them, and may name any place: only their
// stamps are taken, nothing in them is read and no answer has their names.

// maxFar bounds how many of them are looked at. 20,000 take 28 ms. Only a test
// sets another.
var maxFar = 20000

// farPause: a look may take a hundredth of the time.
const farPause = 100

const farLeft = "검사가 읽은 파일이 많아, 그 가운데 일부는 바뀌어도 알아채지 못합니다. 바꾼 뒤에는 '지금 검사'를 누르세요."

// farFiles collects them while a check runs.
type farFiles struct {
	root   string
	listed map[string]bool // the files of the folder that git does not ignore
	began  time.Time       // of the check
	stamps map[string]fileStamp
	late   map[string]bool // of these, written since
	more   bool            // there are more than maxFar
}

func (f *farFiles) add(p string) {
	if rel, ok := relUnder(f.root, p); ok && f.listed[rel] && Rust.relevant(rel) {
		return // followed
	}
	if _, had := f.stamps[p]; had {
		return
	}
	if len(f.stamps) >= maxFar {
		f.more = true
		return
	}
	f.stamps[p] = stampOf(p)
	if !changeTime(p).Before(f.began) {
		f.late[p] = true
	}
}

// workspace adds what cargo reads first for the crate in dir: the Cargo.toml
// there and above, and the lock file, which lies beside one of them and may not
// be there yet.
func (f *farFiles) workspace(dir string) {
	for ; ; dir = filepath.Dir(dir) {
		if m := filepath.Join(dir, "Cargo.toml"); stampOf(m) != (fileStamp{}) {
			f.add(m)
			f.add(filepath.Join(dir, "Cargo.lock"))
		}
		if dir == filepath.Dir(dir) {
			return
		}
	}
}

// scriptReads lists, for each package that has a build script, the files and
// folders the script reads. rustc knows nothing of them. The script tells cargo
// (the file output beside its OUT_DIR). When it does not, or it did not come to
// its end, they are all files of the package, as they are for cargo.
func (c *cargoRunner) scriptReads(out *cargoOut, pkgs []cargoPackage) map[string][]string {
	for _, p := range pkgs {
		for _, t := range p.Targets {
			if slices.Contains(t.Kind, "custom-build") {
				out.manifest[p.ID], out.scripts[p.ID] = p.Manifest, out.scripts[p.ID]
			}
		}
	}
	read, n := map[string][]string{}, 0
	whole := map[string]string{} // folder of a package -> its id
	for _, id := range slices.Sorted(maps.Keys(out.scripts)) {
		add := func(p string) bool {
			if under(p, c.target) {
				return true
			}
			if n++; n > maxFar {
				c.far.more = true
				return false
			}
			read[id] = append(read[id], p)
			return true
		}
		pkg := filepath.Dir(out.manifest[id])
		told := len(out.scripts[id]) > 0
		for _, dir := range out.scripts[id] {
			paths, ok := rerunIf(dir, c.target)
			told = told && ok
			for _, p := range paths {
				if !filepath.IsAbs(p) {
					p = filepath.Join(pkg, p)
				}
				if !everything(p, false, add) {
					break
				}
			}
		}
		if told {
			continue
		}
		if rel, ok := relUnder(c.far.root, pkg); ok && c.listed[path.Join(rel, "Cargo.toml")] {
			whole[rel] = id
		} else {
			everything(pkg, true, add)
		}
	}
	if len(whole) == 0 {
		return read
	}
	// of a package in the folder these are, for cargo too, what git does not ignore
	owner := map[string]string{} // folder -> that of the package it is a part of
	var ownerOf func(dir string) string
	ownerOf = func(dir string) string {
		o, ok := owner[dir]
		if !ok {
			if o = dir; dir != "." && !c.listed[path.Join(dir, "Cargo.toml")] {
				o = ownerOf(path.Dir(dir))
			}
			owner[dir] = o
		}
		return o
	}
	dirs := map[string]bool{}
	for _, rel := range slices.Sorted(maps.Keys(c.listed)) {
		dir := path.Dir(rel)
		id, ok := whole[ownerOf(dir)]
		if !ok {
			continue
		}
		add := func(p string) bool {
			n++
			read[id] = append(read[id], p)
			return n < maxFar
		}
		if !dirs[dir] { // what is added to it, or taken away
			dirs[dir] = true
			add(filepath.Join(c.far.root, dir))
		}
		if !everything(filepath.Join(c.far.root, rel), true, add) {
			c.far.more = true
			break
		}
	}
	return read
}

// rerunIf reads what the build script with this OUT_DIR told cargo of when to
// run it again. told is false when it said nothing of that.
func rerunIf(outDir, target string) (paths []string, told bool) {
	if !under(outDir, target) { // a macro can write such a line to cargo's output too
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

// follow looks every few seconds at the files of the last check that nothing else
// follows. When one moved, that result is old: the screen is told, once, and
// nothing is looked at until there is another. A check begins, as always, only
// when the screen asks.
func (c *checker) follow(ctx context.Context) {
	for pause := c.t.far; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = c.t.far
		r := c.newest()
		if r == nil {
			continue
		}
		t0 := time.Now()
		var moved []string
		for p, was := range r.far {
			if stampOf(p) != was {
				moved = append(moved, p)
			}
		}
		pause = max(pause, farPause*time.Since(t0))
		if len(moved) > 0 && c.outdate(ctx, r, moved) {
			c.m.problemsMoved(Rust)
		}
	}
}

// newest is the last check, if its result is not known to be old.
func (c *checker) newest() *checkRun {
	if c.m.problemsMode() == settings.ProblemsOff {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run != nil || c.last == nil || c.last.moved || c.last.gen != c.m.probs.state(Rust).gen {
		return nil
	}
	return c.last
}

func (c *checker) outdate(ctx context.Context, r *checkRun, moved []string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil || c.run != nil || c.last != r || r.gen != c.m.probs.state(Rust).gen {
		return false // that is known by now
	}
	for _, p := range moved {
		if rel, ok := relUnder(c.m.o.Repo.Path(), p); ok {
			c.dirty[rel] = true
		}
	}
	c.m.probs.bump(Rust)
	return true
}

package lsp

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/watch"
)

// Errors in Rust come from cargo check, run by the app and not by
// rust-analyzer: when a compiler dies or a run is cut short, rust-analyzer ends
// its check like a clean one, with no errors. cargo itself says how it ended,
// and rustc leaves a list of the files it read (cargo.go).

const checkTool = "cargo check"

// checkTimes say when a check begins by itself and when one is ended.
type checkTimes struct {
	quiet time.Duration // no file changed for this long
	gap   time.Duration // this long after the one before, or four times what that took
	slow  time.Duration // a folder that took longer is checked only when the user asks
	limit time.Duration // of one check
}

// checker runs the checks of one opened folder, one at a time. One is due when
// files changed since the last; it begins only after the screen asked, so
// nothing runs while nobody looks.
type checker struct {
	m *Manager
	t checkTimes

	mu     sync.Mutex
	closed bool
	last   *checkRun          // finished
	run    *checkRun          // being made
	stop   context.CancelFunc // ends run
	done   chan struct{}      // closed when run's processes are gone
	timer  *time.Timer        // the next one
	tick   int                // names the timer that counts
	again  bool               // the user asked while run was running
	slow   bool
	dirty  map[string]bool // files changed since the last run began
	during []watch.Change  // seen on disk while run runs
	farAt  time.Time       // when run.far was last looked at
}

func (c *checker) init(m *Manager) {
	c.m, c.t = m, checkTimes{quiet: 2 * time.Second, gap: 5 * time.Second, slow: time.Minute, limit: 10 * time.Minute}
	c.dirty = map[string]bool{}
}

func (c *checker) finished() *checkRun {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

func (c *checker) ran() bool { return c.finished() != nil }

// tools finds cargo and rustc. The answer is given instead when there is
// nothing to run or nothing to run it on.
func (c *checker) tools() (map[string]string, ProblemAnswer, bool) {
	tools := map[string]string{}
	for _, t := range []string{"cargo", "rustc"} {
		p, ok := c.m.finder.Look(t)
		if !ok {
			a := noProblems(CheckMissing, t+"을(를) 찾지 못해 오류를 찾지 않았습니다. brew install rust 또는 rustup으로 설치합니다.")
			a.Tool = t
			return nil, a, false
		}
		tools[t] = p
	}
	if dirs, _ := c.m.cargoDirs(); len(dirs) == 0 {
		// no Tool: cargo is there
		return nil, noProblems(CheckMissing, "이 폴더와 바로 아래 폴더에 Cargo.toml이 없어 cargo check를 돌릴 수 없습니다."), false
	}
	return tools, ProblemAnswer{}, true
}

// ask gives what the last check found in rel, or in the folder when rel is "",
// and has the next one begin when it is due.
func (c *checker) ask(rel string) ProblemAnswer {
	if _, a, ok := c.tools(); !ok {
		return a
	}
	c.want()
	mode, disk := c.m.problemsMode(), c.m.probs.state(Rust)
	c.mu.Lock()
	last, running, slow := c.last, c.run != nil, c.slow
	c.mu.Unlock()
	var a ProblemAnswer
	switch {
	case last != nil && len(last.jobs) > 0:
		a = last.answer(c.m, rel)
		a.Stale = a.Stale || last.moved || last.gen != disk.gen
		if running {
			a.State = CheckRunning
		}
	case running:
		a = noProblems(CheckRunning, "")
	case mode == settings.ProblemsManual:
		a = noProblems(CheckWaiting, pressToCheck)
	case c.m.indexing():
		a = noProblems(CheckWaiting, "언어 서버가 준비된 뒤에 검사합니다.")
	default:
		a = noProblems(CheckWaiting, "")
	}
	a.Tool, a.Manual = checkTool, slow || mode == settings.ProblemsManual
	return a
}

// indexing says whether rust-analyzer is at the work a check would compete with.
func (m *Manager) indexing() bool {
	st := m.Status(Rust).State
	return st == StateStarting || st == StateIndexing
}

// want has a check begin at the right time, if one is due and may begin by itself.
func (c *checker) want() {
	if c.m.problemsMode() != settings.ProblemsAuto {
		return
	}
	disk := c.m.probs.state(Rust)
	if last := c.finished(); last != nil && last.gen == disk.gen && c.farMoved(last) {
		c.m.probs.bump(Rust)
		disk = c.m.probs.state(Rust)
	}
	indexing := c.m.indexing()
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.closed, c.slow, c.run != nil, c.timer != nil, c.last == nil && indexing:
		return
	case c.last != nil && c.last.gen == disk.gen && !c.last.moved: // also when it failed: nothing is different
		return
	}
	at := disk.last.Add(c.t.quiet)
	if c.last != nil {
		if next := c.last.ended.Add(max(c.t.gap, 4*c.last.took)); next.After(at) {
			at = next
		}
	}
	c.tick++
	n := c.tick
	c.timer = time.AfterFunc(max(0, time.Until(at)), func() { c.due(n) })
}

func (c *checker) due(n int) {
	disk := c.m.probs.state(Rust)
	c.mu.Lock()
	if c.tick != n || c.timer == nil {
		c.mu.Unlock()
		return
	}
	c.timer = nil
	quiet := time.Since(disk.last) >= c.t.quiet
	if quiet {
		c.beginLocked(disk.gen)
	}
	c.mu.Unlock()
	if !quiet {
		c.want()
	}
}

// now begins a check because the user asked, however long it may take. One that
// is running is let to its end, and another follows if files changed since.
func (c *checker) now() error {
	if _, a, ok := c.tools(); !ok {
		return errors.New(strings.TrimSuffix(a.Reason, "."))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("lsp: the folder is closed")
	}
	c.unscheduleLocked()
	if c.run != nil {
		c.again = true
		return nil
	}
	c.beginLocked(c.m.probs.state(Rust).gen)
	return nil
}

func (c *checker) beginLocked(gen uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), c.t.limit)
	r, prev, done := &checkRun{gen: gen, began: time.Now(), dirty: c.dirty}, c.last, make(chan struct{})
	c.run, c.stop, c.done, c.again, c.dirty = r, cancel, done, false, map[string]bool{}
	go func() {
		defer close(done)
		defer cancel()
		c.m.mu.Lock()
		c.m.followLocked() // there may be no server for which the disk is followed
		c.m.mu.Unlock()
		c.m.problemsMoved(Rust)
		// A file that was written but has the text of the check before is not
		// another one: a build script would have it checked for ever.
		dirty := map[string]bool{}
		for rel := range r.dirty {
			if prev == nil || !prev.saw(c.m, rel) {
				dirty[rel] = true
			}
		}
		c.mu.Lock()
		r.dirty = dirty
		c.mu.Unlock()
		r.make(ctx, c.m, prev)
		c.finish(r)
	}()
}

func (c *checker) finish(r *checkRun) {
	c.mu.Lock()
	if c.run != r { // halted: what it found is of no use
		c.mu.Unlock()
		return
	}
	if c.countLocked(r, c.last, r.dirty, c.during) {
		c.m.probs.bump(Rust)
	}
	c.run, c.last, c.during = nil, r, nil
	c.slow = c.slow || r.took > c.t.slow
	if gen := c.m.probs.state(Rust).gen; c.again && (gen != r.gen || r.moved) {
		c.beginLocked(gen)
	}
	c.again = false
	c.mu.Unlock()
	c.m.problemsMoved(Rust)
}

func (c *checker) unschedule() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unscheduleLocked()
}

func (c *checker) unscheduleLocked() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.tick++
}

// halt ends the running check with everything it started and waits for that.
// With forget, what was found is dropped too.
func (c *checker) halt(forget bool) {
	c.mu.Lock()
	c.unscheduleLocked()
	run, stop, done := c.run, c.stop, c.done
	c.run, c.again = nil, false
	if run != nil {
		maps.Copy(c.dirty, run.dirty)
	}
	if c.countLocked(nil, nil, nil, c.during) {
		c.m.probs.bump(Rust)
	}
	c.during = nil
	if forget {
		c.last, c.slow = nil, false
	}
	c.mu.Unlock()
	if run != nil {
		stop()
		<-done
	}
}

func (c *checker) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
}

// changed says whether changes on disk ask for another check. Those that come
// while one runs are looked at when it has ended (finish).
func (c *checker) changed(changes []watch.Change) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run != nil {
		c.during = append(c.during, changes...)
		return false
	}
	return c.countLocked(c.last, c.last, c.dirty, changes)
}

// countLocked notes the changes that run r did not see and says whether there are
// any. A file that has the text of the check prev is not one, unless it is in
// dirty, that is had another text in between.
func (c *checker) countLocked(r, prev *checkRun, dirty map[string]bool, changes []watch.Change) bool {
	moved := false
	touched := touchTimes{root: c.m.o.Repo.Path(), dirs: map[string]time.Time{}}
	for _, ch := range changes {
		if !Rust.relevant(ch.Path) {
			continue
		}
		if !moved && r != nil &&
			(touched.of(ch.Path).Before(r.began) || !dirty[ch.Path] && prev != nil && prev.saw(c.m, ch.Path)) {
			continue
		}
		moved, c.dirty[ch.Path] = true, true
	}
	return moved
}

// touchTimes tells when something last happened to a file: it was written, given
// other times, put there under its name or taken away, also with a folder it is
// in. Of what is gone the folder it was in tells. Only
// the system sets this time (ctime); a program that moves a file or sets its
// modification time cannot hide that it did.
type touchTimes struct {
	root string
	dirs map[string]time.Time
}

func (t *touchTimes) of(rel string) time.Time {
	at := changeTime(filepath.Join(t.root, rel))
	for d := path.Dir(rel); ; d = path.Dir(d) {
		when, ok := t.dirs[d]
		if !ok {
			when = changeTime(filepath.Join(t.root, d))
			t.dirs[d] = when
		}
		if when.After(at) {
			at = when
		}
		if d == "." {
			return at
		}
	}
}

func changeTime(p string) time.Time {
	fi, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return time.Time{}
	}
	if err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return time.Unix(st.Ctimespec.Unix())
		}
	}
	return time.Now()
}

// farMoved looks, at most once a second, at the files a check read that are not
// followed on disk: of path dependencies outside the folder, and those that are
// no Rust (include_str!).
func (c *checker) farMoved(r *checkRun) bool {
	c.mu.Lock()
	wait := time.Since(c.farAt) < time.Second
	if !wait {
		c.farAt = time.Now()
	}
	c.mu.Unlock()
	if wait {
		return false
	}
	for p, was := range r.far {
		if stampOf(p) != was {
			return true
		}
	}
	return false
}

// fileStamp is what tells a file from the same one before, zero when it is gone.
type fileStamp struct{ Size, Mod int64 }

func stampOf(p string) fileStamp {
	fi, err := os.Stat(p)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{fi.Size(), fi.ModTime().UnixNano()}
}

// maxFar bounds farMoved.
const maxFar = 5000

// checkRun is one look at the folder. It does not change once finished.
type checkRun struct {
	gen          uint64 // of the disk when it began
	began, ended time.Time
	took         time.Duration
	jobs         []*cargoJob     // one for each workspace
	left         int             // folders with a Cargo.toml that were passed over
	moved        bool            // a file changed while it ran: what was compiled is not known
	dirty        map[string]bool // files that had another text when it began than in the run before
	far          map[string]fileStamp
}

// cargoJob is cargo check of one workspace, or of those members of a larger one
// that are in the opened folder.
type cargoJob struct {
	dir    string     // relative: of the workspace or the member
	state  CheckState // done or failed
	reason string
	ended  bool // cargo came to its end, whatever it found
	whole  bool // and everything passed

	files   map[string]Coverage  // the .rs files it read: checked or partial
	roots   map[string]bool      // of these, the first files of targets that passed
	text    map[string]bool      // of these, perhaps read as text only (include_str!)
	unknown []string             // folders of crates of which it is not known what files they have
	items   map[string][]Problem // by file, in the order of the text
	hash    map[string]string    // the text of each file then
}

// saw says whether rel has the text now that it had for the run.
func (r *checkRun) saw(m *Manager, rel string) bool {
	h := r.hashOf(rel)
	if h == "" {
		return false
	}
	f, err := m.o.Repo.Read(rel)
	return err == nil && f.Hash == h
}

// cargoDirs are the folders to run cargo check in: the opened one if it has a
// Cargo.toml, otherwise those right below it that do, eight at most; left is how
// many more there are.
func (m *Manager) cargoDirs() (dirs []string, left int) {
	has := func(dir string) bool {
		st, err := m.o.Repo.Stat(path.Join(dir, "Cargo.toml"))
		return err == nil && st.Exists && !st.Dir
	}
	if has(".") {
		return []string{"."}, 0
	}
	ents, _ := m.o.Repo.DirStamps(".")
	for _, name := range slices.Sorted(maps.Keys(ents)) {
		switch {
		case !ents[name].Dir || name[0] == '.' || !has(name):
		case len(dirs) < 8:
			dirs = append(dirs, name)
		default:
			left++
		}
	}
	return dirs, left
}

func (m *Manager) checkCache() string {
	return filepath.Join(m.o.CacheDir, "lsp", "cargo-check", cacheKey(m.o.Repo.Path()))
}

// checkEnv is the environment of cargo check: that of rust-analyzer's cargo,
// but with build output of its own. In a shared folder rust-analyzer is not
// ready for as long as the check holds the lock.
func checkEnv(cacheDir string, tools map[string]string) []string {
	env := baseEnv([]string{filepath.Dir(tools["cargo"]), filepath.Dir(tools["rustc"]), "/usr/bin", "/bin", "/usr/sbin", "/sbin"})
	return append(append(env, rustEnv(cacheDir, tools)...),
		// build.build-dir in the repository's .cargo/config.toml puts most of
		// the output there, whatever CARGO_TARGET_DIR says
		"CARGO_BUILD_BUILD_DIR="+filepath.Join(cacheDir, "target"),
		"CARGO_BUILD_JOBS="+itoa(max(2, runtime.NumCPU()/2)))
}

// make runs cargo check in every workspace, one after the other.
func (r *checkRun) make(ctx context.Context, m *Manager, prev *checkRun) {
	defer func() { r.ended, r.took = time.Now(), time.Since(r.began) }()
	tools, _, ok := m.probs.check.tools()
	if !ok {
		return
	}
	cache := m.checkCache()
	os.MkdirAll(cache, 0o700)
	run := cargoRunner{m: m, tools: tools, target: filepath.Join(cache, "target"), env: checkEnv(cache, tools)}
	var taken []string // folders whose crate a job before has already checked
	far := map[string]bool{}
	todo, left := m.cargoDirs()
	r.left = left
	for _, dir := range todo {
		if slices.Contains(taken, dir) {
			continue
		}
		j, dirs := run.job(ctx, dir, far)
		r.jobs, taken = append(r.jobs, j), append(taken, dirs...)
	}
	for _, j := range r.jobs {
		r.moved = j.settle(m, r, prev) || r.moved
	}
	r.far = map[string]fileStamp{}
	for p := range far {
		if len(r.far) < maxFar {
			r.far[p] = stampOf(p)
		}
	}
}

// settle reads the files the job saw: for their hashes, to find out which were
// written while cargo ran, and which may have been read as text only.
func (j *cargoJob) settle(m *Manager, r *checkRun, prev *checkRun) (moved bool) {
	all := map[string]bool{}
	for rel := range j.files {
		all[rel] = true
	}
	for rel := range j.hash { // with a problem in it; not in files when the crate does not even parse
		all[rel] = true
	}
	named := map[string]bool{}
	touched := touchTimes{root: m.o.Repo.Path(), dirs: map[string]time.Time{}}
	for rel := range all {
		f, err := m.o.Repo.Read(rel)
		if err != nil {
			moved = true
			continue
		}
		was, had := j.hash[rel]
		j.hash[rel] = f.Hash
		written := !touched.of(rel).Before(r.began)
		again := !r.dirty[rel] && prev != nil && prev.hashOf(rel) == f.Hash // as it was
		if had && was != f.Hash || written && !again {
			moved = true
		}
		textOnly(rel, f.Content, named)
	}
	for rel := range j.files {
		j.text[rel] = !j.roots[rel] && (named[rel] || named["*/"+path.Base(rel)])
	}
	return moved
}

func (r *checkRun) hashOf(rel string) string {
	for _, j := range r.jobs {
		if h := j.hash[rel]; h != "" {
			return h
		}
	}
	return ""
}

var (
	readsText = regexp.MustCompile(`include_(?:str|bytes)!`)
	rustName  = regexp.MustCompile(`"([^"\n]*\.rs)"`)
)

// textOnly adds the .rs files that rel has as a text and not as code. rustc's
// list of files does not tell the two apart. A name that is put together is kept
// as "*/<last part>".
func textOnly(rel, content string, named map[string]bool) {
	for _, at := range readsText.FindAllStringIndex(content, -1) {
		arg, _, _ := strings.Cut(content[at[1]:min(len(content), at[1]+300)], ";")
		for _, n := range rustName.FindAllStringSubmatch(arg, -1) {
			if strings.Contains(arg, "concat!") {
				named["*/"+path.Base(n[1])] = true
			} else {
				named[path.Join(path.Dir(rel), n[1])] = true
			}
		}
	}
}

const notInCrate = "cargo가 본 crate 어디에도 들어 있지 않은 파일입니다."

// answer is what the run knows of rel, or of the folder when rel is "".
func (r *checkRun) answer(m *Manager, rel string) ProblemAnswer {
	a := noProblems(CheckDone, "")
	a.CheckedAt, a.TookMs = r.ended.UnixMilli(), r.took.Milliseconds()
	if rel == "" {
		r.folder(&a)
		return a
	}
	if f, err := m.o.Repo.Read(rel); err == nil {
		a.Hash = f.Hash
	}
	j := r.jobOf(rel)
	if j == nil {
		a.FileReason = notInCrate
		return a
	}
	if h := j.hash[rel]; h != "" {
		a.Hash, a.Stale = h, a.Hash != h
	}
	a.File, a.FileReason = j.cover(rel)
	a.State, a.Reason, a.Whole = j.state, j.reason, j.whole
	if j.state == CheckFailed && j.ended && a.File != CoverPartial {
		// the check ended, and what it could not do is not in this file
		a.State, a.Reason = CheckDone, "다른 crate는 끝까지 보지 못했습니다: "+j.reason
	}
	a.add(j.items[rel], maxFileProblems)
	return a
}

func (a *ProblemAnswer) add(items []Problem, max int) {
	for _, p := range items {
		if p.Severity == "error" {
			a.Errors++
		} else {
			a.Warnings++
		}
		if len(a.Items) < max {
			a.Items = append(a.Items, p)
		} else {
			a.Truncated = true
		}
	}
}

func (r *checkRun) folder(a *ProblemAnswer) {
	var why []string
	seen := false
	a.Whole = r.left == 0
	for _, j := range r.jobs {
		a.Whole = a.Whole && j.whole
		seen = seen || j.ended || len(j.files) > 0
		if j.state == CheckFailed {
			a.State = CheckFailed
			if len(r.jobs) > 1 {
				why = append(why, j.dir+": "+j.reason)
			} else {
				why = append(why, j.reason)
			}
		}
		for _, rel := range slices.Sorted(maps.Keys(j.items)) {
			a.add(j.items[rel], maxFolderProblems)
		}
	}
	a.Reason = strings.Join(why, "\n")
	switch {
	case a.Whole:
		a.File = CoverChecked
	case r.left > 0:
		a.File, a.FileReason = CoverPartial, "Cargo.toml이 든 폴더가 많아 앞의 8개만 검사했습니다. "+itoa(r.left)+"개가 남아 있습니다."
	case seen:
		a.File, a.FileReason = CoverPartial, "끝까지 컴파일되지 않은 crate가 있습니다."
	}
}

// jobOf finds the job that saw rel, or in whose folder it is.
func (r *checkRun) jobOf(rel string) *cargoJob {
	var in *cargoJob
	for _, j := range r.jobs {
		if j.files[rel] != "" || j.items[rel] != nil {
			return j
		}
		if inDir(rel, j.dir) && (in == nil || len(j.dir) > len(in.dir)) {
			in = j
		}
	}
	return in
}

func inDir(rel, dir string) bool { return dir == "." || strings.HasPrefix(rel, dir+"/") }

// cover says whether cargo looked at all of rel. "checked" is said only when
// every target that has the file came to its end without an error.
func (j *cargoJob) cover(rel string) (Coverage, string) {
	c := j.files[rel]
	switch {
	case c == CoverChecked && j.text[rel]:
		return CoverPartial, "include_str!로 글만 읽힌 파일일 수 있습니다. 그런 파일은 컴파일되지 않습니다."
	case c == CoverChecked:
		return c, ""
	case c == CoverPartial, j.items[rel] != nil, slices.ContainsFunc(j.unknown, func(d string) bool { return inDir(rel, d) }):
		return CoverPartial, "이 파일이 든 crate가 끝까지 컴파일되지 않아, 여기에 오류가 더 있을 수 있습니다."
	case !j.ended:
		return CoverNone, "검사가 이 파일까지 가지 못했습니다."
	}
	return CoverNone, notInCrate
}

// cargoRunner is what every cargo process of one run has in common.
type cargoRunner struct {
	m      *Manager
	tools  map[string]string
	target string
	env    []string
}

// cargoEnd is how a cargo process ended.
type cargoEnd struct {
	code   int
	stderr string
	err    error // not started, or ended by the app
}

// run runs cargo in dir and gives its output to read. It returns when cargo and
// everything it started are gone.
func (c *cargoRunner) run(ctx context.Context, dir string, args []string, read func(io.Reader)) cargoEnd {
	if ctx.Err() != nil {
		return cargoEnd{code: -1, err: ctx.Err()}
	}
	errs := &headWriter{left: 256 << 10}
	p, err := spawnIn(c.m.o.Trust, c.m.o.Repo.Path(), dir, c.tools["cargo"], args, c.env, errs)
	if err != nil {
		return cargoEnd{code: -1, err: err}
	}
	p.yield()
	p.stdin.Close()
	stop := context.AfterFunc(ctx, func() { p.kill(0) })
	read(p.stdout)
	io.Copy(io.Discard, p.stdout)
	<-p.exited
	stop()
	p.kill(0) // what it left running
	return cargoEnd{p.cmd.ProcessState.ExitCode(), errs.String(), ctx.Err()}
}

// headWriter keeps the first bytes written to it.
type headWriter struct {
	mu   sync.Mutex
	b    strings.Builder
	left int
}

func (w *headWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := min(len(b), w.left)
	w.b.Write(b[:n])
	w.left -= n
	return len(b), nil
}

func (w *headWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// ownToolchain says whether the rustup file for dir names a toolchain by its
// path. rustup's stand-ins would then run that cargo and rustc.
func ownToolchain(dir string) bool {
	for ; ; dir = filepath.Dir(dir) {
		for _, n := range []string{"rust-toolchain.toml", "rust-toolchain"} {
			if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil && namesPath.Match(b) {
				return true
			}
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

var namesPath = regexp.MustCompile(`\bpath["']?\s*=`)

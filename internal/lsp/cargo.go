package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/itda-work/code-reader/internal/repo"
)

// What cargo check says, and what may be concluded from it.

// cargoPackage is a crate of a workspace, as cargo metadata gives it.
type cargoPackage struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Manifest string `json:"manifest_path"`
	Targets  []struct {
		Name  string   `json:"name"`
		Kind  []string `json:"kind"`
		Test  bool     `json:"test"`
		Src   string   `json:"src_path"`
		Needs []string `json:"required-features"`
	} `json:"targets"`
}

type cargoMeta struct {
	Root     string         `json:"workspace_root"`
	Packages []cargoPackage `json:"packages"`
}

// job checks the workspace of the crate in dir, or, when that workspace is
// larger than the opened folder, the members in the folder. dirs are the folders
// of the crates it checked, none when cargo did not say which there are.
func (c *cargoRunner) job(ctx context.Context, dir string) (j *cargoJob, dirs []string) {
	j = &cargoJob{dir: dir, state: CheckFailed, files: map[string]Coverage{}, lent: map[string]bool{}, roots: map[string]bool{}, text: map[string]bool{},
		items: map[string][]Problem{}, hash: map[string]string{}}
	root := c.m.o.Repo.Path()
	at := filepath.Join(root, dir)
	c.far.workspace(at)
	if standIns(c.tools["cargo"], c.tools["rustc"]) && ownToolchain(at) {
		j.reason = ownToolchainWhy
		return j, nil
	}
	var meta cargoMeta
	end := c.run(ctx, at, []string{"metadata", "--no-deps", "--format-version", "1", "--locked", "--offline"}, func(r io.Reader) {
		json.NewDecoder(io.LimitReader(r, 256<<20)).Decode(&meta)
	})
	if end.err != nil || end.code != 0 || meta.Root == "" {
		j.reason = c.why(end, nil, "")
		return j, nil
	}
	c.far.workspace(meta.Root)
	for _, p := range meta.Packages {
		c.far.add(p.Manifest)
	}
	var pkgs []cargoPackage
	args := []string{"check", "--all-targets", "--keep-going", "--message-format=json", "--locked", "--offline"}
	whole := under(meta.Root, root)
	for _, p := range meta.Packages {
		if rel, ok := relUnder(root, filepath.Dir(p.Manifest)); ok {
			pkgs, dirs = append(pkgs, p), append(dirs, rel)
			if !whole {
				args = append(args, "-p", p.ID)
			}
		}
	}
	if whole {
		args = append(args, "--workspace")
		at = meta.Root
		j.dir, _ = relUnder(root, at)
	}
	if len(pkgs) == 0 {
		j.reason = "이 폴더 안에서 검사할 crate를 찾지 못했습니다."
		return j, nil
	}
	made, before, end := c.clean(ctx, at, meta.Packages)
	if end.err != nil || end.code != 0 {
		j.reason = c.why(end, nil, "")
		return j, nil
	}
	began := time.Now()
	out := newCargoOut(c.m, meta.Root)
	end = c.run(ctx, at, args, out.read)
	read := c.scriptReads(out, pkgs)
	if end.err == nil {
		c.remember(at, made, before, out, read, began)
	}
	j.ended = out.finished && end.err == nil
	j.whole = j.ended && out.success && end.code == 0
	for _, p := range out.items {
		j.items[p.Path] = append(j.items[p.Path], p)
	}
	for _, ps := range j.items {
		sortProblems(ps)
	}
	maps.Copy(j.hash, out.hash)
	reason := c.why(end, out, strings.Join(out.homeless, "\n"))
	switch {
	case j.whole, j.ended && out.errors > 0 && reason == "":
		j.state = CheckDone
	case reason == "":
		j.reason = "cargo가 까닭을 말하지 않고 끝났습니다 (코드 " + itoa(end.code) + ")."
	default:
		j.reason = reason
	}
	j.look(c, out, pkgs, end.stderr, began)
	for _, manifest := range out.manifest {
		c.far.add(manifest)
	}
	for file, rel := range out.files {
		if rel == "" { // with an error in it: a crate that failed has no list of its files
			c.far.add(out.abs(file))
		}
	}
	for _, files := range read {
		for _, f := range files {
			c.far.add(f)
		}
	}
	return j, dirs
}

// madeOf is what the output folder has of one crate: the files it was compiled
// from, as they were.
type madeOf struct {
	Ended int64 // of the check that compiled it or found it compiled
	Files map[string]fileStamp
}

// madeFile keeps what the output folder has for the workspace that is checked
// in dir. While a check runs there is none: if the app dies, nothing is known.
func (c *cargoRunner) madeFile(dir string) string {
	return filepath.Join(filepath.Dir(c.target), cacheKey(dir)+".json")
}

// clean has cargo forget the crates it would wrongly take for compiled. cargo
// compiles again when a file is newer than its output. An older one that was
// put in its place (mv, cp -p, an archive) is not, and cargo says of the text
// before that it passed. before has the files as they are now.
func (c *cargoRunner) clean(ctx context.Context, dir string, members []cargoPackage) (made map[string]madeOf, before map[string]fileStamp, end cargoEnd) {
	made, before = map[string]madeOf{}, map[string]fileStamp{}
	old := map[string]bool{}
	if b, err := os.ReadFile(c.madeFile(dir)); err != nil || json.Unmarshal(b, &made) != nil {
		if _, err := os.Stat(c.target); err == nil {
			for _, p := range members {
				old[p.ID] = true
			}
		}
	}
	for id, m := range made {
		for f, was := range m.Files {
			is := stampOf(f)
			before[f] = is
			if is != was && is.Mod <= m.Ended {
				old[id] = true
			}
		}
	}
	args := []string{"clean", "--locked", "--offline"}
	n := len(args)
	for _, p := range members {
		if old[p.ID] {
			args = append(args, "-p", p.ID)
			delete(old, p.ID)
			delete(made, p.ID)
		}
	}
	if len(args) > n {
		if end = c.run(ctx, dir, args, func(io.Reader) {}); end.err != nil || end.code != 0 {
			return
		}
	}
	for id := range old { // from outside the workspace; it may have no part in it any more
		c.run(ctx, dir, append(args[:n:n], "-p", id), func(io.Reader) {})
		delete(made, id)
	}
	os.Remove(c.madeFile(dir))
	return
}

// remember writes down for clean what the output folder has now. read is what
// the build scripts read.
func (c *cargoRunner) remember(dir string, made map[string]madeOf, before map[string]fileStamp, out *cargoOut, read map[string][]string, began time.Time) {
	now := map[string]madeOf{}
	note := func(id, f string) {
		st, ok := before[f]
		if !ok && changeTime(f).Before(began) { // else it is not known what was compiled
			st = stampOf(f)
		}
		if !under(f, c.target) {
			now[id].Files[f] = st
		}
	}
	for key, u := range out.units {
		if !u.normal && !u.test {
			continue // a compile that failed is made again anyway
		}
		id, _, _ := strings.Cut(key, "\x00")
		if now[id].Files == nil {
			now[id] = madeOf{Ended: time.Now().UnixNano(), Files: map[string]fileStamp{}}
		}
		for _, f := range u.files {
			note(id, out.abs(f))
		}
	}
	for id, files := range read {
		for _, f := range files {
			if fi, err := os.Stat(f); err == nil && !fi.IsDir() && now[id].Files != nil {
				note(id, f)
			}
		}
	}
	maps.Copy(made, now)
	if b, err := json.Marshal(made); err == nil {
		os.WriteFile(c.madeFile(dir), b, 0o600)
	}
}

// relUnder is p as a relative name when it is dir or in it.
func relUnder(dir, p string) (string, bool) {
	if !under(p, dir) {
		return "", false
	}
	rel, err := filepath.Rel(dir, p)
	return filepath.ToSlash(rel), err == nil
}

// cargoUnit is what became of one target of a crate. Most are compiled twice:
// as they are and with their tests.
type cargoUnit struct {
	normal, test bool // came to the end
	failed       bool // an error was said in one of them
	files        []string
	blind        bool // rustc's list of files was not found
}

// cargoOut is the output of cargo check --message-format=json.
type cargoOut struct {
	m        *Manager
	root     string // of the workspace: what relative names are relative to
	finished bool   // build-finished was said
	success  bool
	units    map[string]*cargoUnit // key: unitKey
	failed   map[string]bool       // names of packages in which an error was said
	items    []Problem
	errors   int
	homeless []string // errors with no place in the opened folder
	hash     map[string]string
	deps     map[string]bool     // rustc's lists of files of the targets that passed
	manifest map[string]string   // of the packages from folders of this machine: their Cargo.toml
	scripts  map[string][]string // of those with a build script: its OUT_DIRs, none if it did not run

	seen  map[string]bool
	files map[string]string   // path as rustc says it -> name in the folder, "" outside
	lines map[string][]string // of the files with problems
}

func newCargoOut(m *Manager, root string) *cargoOut {
	return &cargoOut{m: m, root: root, units: map[string]*cargoUnit{}, failed: map[string]bool{}, hash: map[string]string{}, deps: map[string]bool{},
		manifest: map[string]string{}, scripts: map[string][]string{}, seen: map[string]bool{}, files: map[string]string{}, lines: map[string][]string{}}
}

func unitKey(pkg string, kind []string, name string) string {
	return pkg + "\x00" + strings.Join(kind, ",") + "\x00" + name
}

func (o *cargoOut) unit(key string) *cargoUnit {
	if o.units[key] == nil {
		o.units[key] = &cargoUnit{}
	}
	return o.units[key]
}

// pathPackage: a crate from a folder of this machine, not from a registry.
func pathPackage(id string) bool { return strings.Contains(id, "path+file://") }

// packageName is the name in a package id: "path+file:///x/two#0.1.0",
// "path+file:///x/dir#two@0.1.0", and before cargo 1.77 "two 0.1.0 (path+...)".
func packageName(id string) string {
	if name, _, ok := strings.Cut(id, " "); ok {
		return name
	}
	where, name, _ := strings.Cut(id, "#")
	if name, _, ok := strings.Cut(name, "@"); ok {
		return name
	}
	return where[strings.LastIndex(where, "/")+1:]
}

type rustcSpan struct {
	File      string `json:"file_name"`
	L0        int    `json:"line_start"`
	L1        int    `json:"line_end"`
	C0        int    `json:"column_start"`
	C1        int    `json:"column_end"`
	Primary   bool   `json:"is_primary"`
	Label     string `json:"label"`
	Expansion *struct {
		Span rustcSpan `json:"span"`
	} `json:"expansion"`
}

type cargoLine struct {
	Reason    string   `json:"reason"`
	Success   bool     `json:"success"`
	Package   string   `json:"package_id"`
	Manifest  string   `json:"manifest_path"`
	OutDir    string   `json:"out_dir"`
	Filenames []string `json:"filenames"`
	Target    struct {
		Name string   `json:"name"`
		Kind []string `json:"kind"`
	} `json:"target"`
	Profile struct {
		Test bool `json:"test"`
	} `json:"profile"`
	Message *struct {
		Message string `json:"message"`
		Level   string `json:"level"`
		Code    *struct {
			Code string `json:"code"`
		} `json:"code"`
		Spans []rustcSpan `json:"spans"`
	} `json:"message"`
}

// maxCargoLine is the longest line of output that is read. After a longer one
// build-finished is not seen, so the check counts as failed.
const maxCargoLine = 64 << 20

func (o *cargoOut) read(r io.Reader) {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 64<<10), maxCargoLine)
	for in.Scan() {
		var l cargoLine
		if b := in.Bytes(); len(b) == 0 || b[0] != '{' || json.Unmarshal(b, &l) != nil {
			continue
		}
		key := unitKey(l.Package, l.Target.Kind, l.Target.Name)
		if l.Manifest != "" && pathPackage(l.Package) {
			o.manifest[l.Package] = l.Manifest
			if slices.Contains(l.Target.Kind, "custom-build") {
				o.scripts[l.Package] = o.scripts[l.Package] // there is one
			}
		}
		switch l.Reason {
		case "build-finished":
			o.finished, o.success = true, l.Success
		case "compiler-artifact":
			if !pathPackage(l.Package) {
				continue
			}
			u := o.unit(key)
			if l.Profile.Test {
				u.test = true
			} else {
				u.normal = true
			}
			files, from := depFiles(l.Filenames)
			u.files = append(u.files, files...)
			u.blind = u.blind || from == ""
			o.deps[from] = true
		case "build-script-executed":
			if pathPackage(l.Package) {
				o.scripts[l.Package] = append(o.scripts[l.Package], l.OutDir)
			}
		case "compiler-message":
			if l.Message != nil {
				o.message(&l, key)
			}
		}
	}
}

// message takes one error or warning of rustc.
func (o *cargoOut) message(l *cargoLine, key string) {
	d := l.Message
	isError := strings.HasPrefix(d.Level, "error")
	if !isError && d.Level != "warning" || strings.HasPrefix(d.Message, "aborting due to") {
		return
	}
	name := packageName(l.Package)
	if isError {
		o.unit(key).failed = true
		o.failed[name] = true
	}
	p := Problem{Severity: "warning"}
	if isError {
		p.Severity = "error"
	}
	if d.Code != nil {
		p.Code = d.Code.Code
	}
	p.Unused = strings.HasPrefix(p.Code, "unused_") || p.Code == "dead_code"
	placed, where := false, ""
	for i := range d.Spans {
		s := &d.Spans[i]
		if !s.Primary {
			continue
		}
		// a place made by a macro: go out to the first one in the folder
		rel := o.locate(s.File)
		at := s
		for rel == "" && at.Expansion != nil {
			at = &at.Expansion.Span
			rel = o.locate(at.File)
		}
		if rel == "" {
			where = " (" + tilde(o.abs(s.File)) + ":" + itoa(s.L0) + ")"
			continue
		}
		placed = true
		p.Path = rel
		p.Start, p.End = o.place(rel, at.L0, at.C0), o.place(rel, at.L1, at.C1)
		p.Message = plainText(d.Message)
		if s.Label != "" {
			p.Message += "\n" + plainText(s.Label)
		}
		// a library is compiled again with its tests, and says it all again
		k := strings.Join([]string{rel, itoa(p.Start.Line), itoa(p.Start.Col), itoa(p.End.Line), itoa(p.End.Col), p.Severity, p.Code, p.Message}, "\x00")
		if !o.seen[k] {
			o.seen[k] = true
			o.items = append(o.items, p)
			if isError {
				o.errors++
			}
		}
	}
	// "error: internal compiler error" is no fault of the code it points at
	if isError && (!placed || d.Level != "error") {
		s := name + ": " + plainText(d.Message) + where
		if !slices.Contains(o.homeless, s) {
			o.homeless = append(o.homeless, s)
		}
	}
}

func (o *cargoOut) abs(file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	return filepath.Join(o.root, file)
}

func (o *cargoOut) locate(file string) string {
	rel, ok := o.files[file]
	if !ok {
		rel, _ = o.m.o.Repo.Locate(o.abs(file))
		o.files[file] = rel
	}
	return rel
}

// line is line n of rel as it is now; settle finds out if it was another text
// that was compiled.
func (o *cargoOut) line(rel string, n int) string {
	ls, ok := o.lines[rel]
	if !ok {
		if f, err := o.m.o.Repo.Read(rel); err == nil && f.Kind == repo.KindText {
			ls = strings.Split(f.Content, "\n")
			o.hash[rel] = f.Hash
		}
		o.lines[rel] = ls
	}
	if n < 1 || n > len(ls) {
		return ""
	}
	return ls[n-1]
}

// place turns a line and a column of rustc into a place in the text of rel.
func (o *cargoOut) place(rel string, line, col int) Position {
	text, mark := o.line(rel, line), 0
	if rest, ok := strings.CutPrefix(text, "\ufeff"); ok && line == 1 { // rustc does not count it
		text, mark = rest, 1
	}
	return Position{line, mark + col16(text, col)}
}

// col16 turns a column of rustc, characters counted from 1, into UTF-16 units
// counted from 0.
func col16(line string, col int) int {
	n, i := 0, 1
	for _, r := range line {
		if i >= col {
			break
		}
		n += utf16.RuneLen(r)
		i++
	}
	return n
}

// depFiles lists the source files of a compiled target, from the .d file rustc
// writes next to what it makes; from is that file, "" if there is none.
func depFiles(made []string) (files []string, from string) {
	for _, f := range made {
		dir, base := filepath.Split(f)
		name := strings.TrimPrefix(strings.TrimSuffix(base, filepath.Ext(base)), "lib")
		// a build script: build/<crate>-<hash>/build_script_build-<hash>.d
		for _, d := range append([]string{filepath.Join(dir, name+".d")}, globDeps(dir, strings.ReplaceAll(base, "-", "_"), time.Time{})...) {
			if files := readDep(d); len(files) > 0 {
				return files, d
			}
		}
	}
	return nil, ""
}

// globDeps finds the .d files of crate in dir that were written after since.
func globDeps(dir, crate string, since time.Time) []string {
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		rest, ok := strings.CutPrefix(e.Name(), crate+"-")
		if !ok || !strings.HasSuffix(rest, ".d") || strings.Contains(rest, "-") {
			continue
		}
		if fi, err := e.Info(); err == nil && !fi.ModTime().Before(since) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func readDep(p string) (out []string) {
	b, _ := os.ReadFile(p)
	for l := range bytes.Lines(b) {
		if f, ok := strings.CutSuffix(strings.TrimRight(string(l), "\n"), ":"); ok && !strings.HasPrefix(f, "#") {
			out = append(out, strings.ReplaceAll(f, `\ `, " "))
		}
	}
	return out
}

// look works out which files cargo looked at to the end. When everything passed
// these are all it read. Otherwise a target counts only when each way it is
// compiled is known to have passed: one that was never begun, because
// something it needs did not compile, is said nowhere.
func (j *cargoJob) look(c *cargoRunner, out *cargoOut, pkgs []cargoPackage, stderr string, began time.Time) {
	if !j.ended && len(out.units) == 0 {
		return // it did not come to compiling
	}
	root := c.m.o.Repo.Path()
	mark := func(files []string, as Coverage, lent bool) {
		for _, f := range files {
			abs := out.abs(f)
			if under(abs, c.target) { // made by a build script
				continue
			}
			c.far.add(abs)
			if rel, ok := relUnder(root, abs); ok && strings.HasSuffix(rel, ".rs") && j.files[rel] != CoverPartial {
				j.lent[rel] = lent && (j.files[rel] == "" || j.lent[rel])
				j.files[rel] = as
			}
		}
	}
	ours := map[string]bool{}
	for _, p := range pkgs {
		dir, _ := relUnder(root, filepath.Dir(p.Manifest))
		blind := !j.ended
		for _, t := range p.Targets {
			key := unitKey(p.ID, t.Kind, t.Name)
			ours[key] = true
			u := out.units[key]
			if u == nil {
				if len(t.Needs) > 0 && j.ended {
					continue // an example or a test that needs a feature: not a part of this check
				}
				u = &cargoUnit{}
			}
			blind = blind || u.blind
			if j.whole || j.ended && u.passed(t.Kind, t.Test) && !lost(stderr, p.Name, t.Kind, t.Name) {
				mark(u.files, CoverChecked, false)
				if rel, ok := relUnder(root, t.Src); ok {
					j.roots[rel] = true
				}
				continue
			}
			files := u.files
			for _, d := range c.depDirs() {
				for _, f := range globDeps(d, strings.ReplaceAll(t.Name, "-", "_"), began) {
					if !out.deps[f] { // a library and a program may have one name
						files = append(files, readDep(f)...)
					}
				}
			}
			mark(files, CoverPartial, false)
			blind = blind || len(files) == 0
		}
		if blind {
			j.unknown = append(j.unknown, dir)
		}
	}
	for key, u := range out.units { // path dependencies outside the folder
		if !ours[key] {
			mark(u.files, CoverPartial, true)
		}
	}
	if len(j.unknown) == 0 {
		return
	}
	// A crate of which some target has unknown files: any of its files may be
	// in it (a mod that main.rs and lib.rs both have).
	for rel := range j.files {
		if slices.ContainsFunc(j.unknown, func(d string) bool { return inDir(rel, d) }) {
			j.files[rel] = CoverPartial
		}
	}
}

// depDirs are the folders with rustc's lists of files, also those of a target
// platform the repository names.
func (c *cargoRunner) depDirs() []string {
	var out []string
	for _, pat := range []string{"debug/deps", "debug/examples", "*/debug/deps", "*/debug/examples"} {
		dirs, _ := filepath.Glob(filepath.Join(c.target, pat))
		out = append(out, dirs...)
	}
	return out
}

// passed: compiled each way --all-targets has it compiled. A library or a program
// with "test = false" is compiled with its tests all the same unless it also has
// "bench = false", which cargo metadata does not tell: without that compile it
// does not count as passed.
func (u *cargoUnit) passed(kind []string, test bool) bool {
	switch {
	case u.failed || u.blind:
		return false
	case slices.Contains(kind, "test"), slices.Contains(kind, "bench"):
		return u.test || u.normal
	case slices.Contains(kind, "custom-build"), slices.Contains(kind, "example"):
		return u.normal && (u.test || !test)
	}
	return u.normal && u.test
}

// lost says whether cargo names the target as one it could not compile. That is
// all there is when the compiler died without a word in one of several compiles
// of the same kind (with other features, for a build script).
func lost(stderr, pkg string, kind []string, name string) bool {
	what := `"` + name + `"`
	switch {
	case slices.Contains(kind, "custom-build"):
		what = "build script"
	case !slices.ContainsFunc(kind, func(k string) bool { return k == "bin" || k == "test" || k == "example" || k == "bench" }):
		what = "lib"
	}
	for l := range strings.Lines(stderr) {
		if rest, ok := strings.CutPrefix(l, "error: could not compile `"+pkg+"` ("); ok {
			if in, _, _ := strings.Cut(rest, ")"); strings.Contains(in, what) {
				return true
			}
		}
	}
	return false
}

// why says in one or a few lines why a check is not whole, "" when the errors
// in the code are all there is to say. told is what is known already.
func (c *cargoRunner) why(end cargoEnd, out *cargoOut, told string) string {
	switch {
	case errors.Is(end.err, context.DeadlineExceeded):
		return "검사가 " + minutes(c.m.probs.check.t.limit) + " 안에 끝나지 않아 멈췄습니다."
	case errors.Is(end.err, ErrNotTrusted):
		return "이 폴더를 신뢰하지 않아 오류를 찾지 않았습니다."
	case errors.Is(end.err, context.Canceled):
		return "검사를 멈췄습니다."
	case end.err != nil:
		return "cargo를 실행하지 못했습니다: " + plainText(end.err.Error())
	}
	var all []string
	if told != "" {
		all = strings.Split(told, "\n")
	}
	for _, block := range errorBlocks(end.stderr) {
		if s := explainCargo(block, out); s != "" && !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	if len(all) == 0 && (out == nil || !out.finished) {
		all = append(all, "cargo가 도중에 멈췄습니다 (코드 "+itoa(end.code)+").")
	}
	if len(all) > 3 {
		all = append(all[:3], "그 밖에 "+itoa(len(all)-3)+"가지")
	}
	return strings.Join(all, "\n")
}

func minutes(d time.Duration) string {
	if d < time.Minute {
		return d.String()
	}
	return itoa(int(d/time.Minute)) + "분"
}

// errorBlocks cuts what cargo wrote for people into its errors, each with the
// lines that belong to it.
func errorBlocks(stderr string) []string {
	var out []string
	in := false
	for l := range strings.Lines(stderr) {
		switch {
		case strings.HasPrefix(l, "error"):
			out, in = append(out, l), true
		case strings.HasPrefix(l, "warning:"):
			in = false
		case in:
			out[len(out)-1] += l
		}
	}
	return out
}

var (
	notCompiled = regexp.MustCompile("^error: could not compile `([^`]+)`")
	scriptOf    = regexp.MustCompile("custom build command for `([^` ]+)")
	bySignal    = regexp.MustCompile(`\(signal: [^)]*\)`)
	noise       = regexp.MustCompile(`^(\d+ *)?\||^thread '|^note: run with|^stack backtrace`) // also the lines of a file cargo shows
	noToolchain = regexp.MustCompile(`toolchain '([^']+)' is not installed`)
)

// explainCargo says what one of cargo's own errors means, "" when rustc has said
// it already. The app never runs the commands it names.
func explainCargo(b string, out *cargoOut) string {
	if m := notCompiled.FindStringSubmatch(b); m != nil {
		if sig := bySignal.FindString(b); sig != "" {
			return m[1] + ": 컴파일러가 도중에 죽었습니다 " + sig + "."
		}
		if out != nil && out.failed[m[1]] {
			return ""
		}
		return m[1] + ": 컴파일하지 못했습니다. " + causes(b)
	}
	if m := scriptOf.FindStringSubmatch(b); m != nil {
		return m[1] + ": 빌드 스크립트가 실패했습니다. " + causes(b)
	}
	if m := noToolchain.FindStringSubmatch(b); m != nil {
		return "저장소가 정한 Rust 도구 모음(" + m[1] + ")이 이 기기에 없습니다. 앱은 내려받지 않습니다. 터미널에서 실행한 뒤 '지금 검사'를 누르세요: rustup toolchain install " + m[1]
	}
	switch {
	case strings.Contains(b, "cannot create the lock file"):
		return "Cargo.lock이 없습니다. 앱은 Cargo.lock을 만들지 않습니다. 터미널에서 cargo generate-lockfile을 실행하세요."
	case strings.Contains(b, "lock file") && strings.Contains(b, "--locked"):
		return "Cargo.lock이 Cargo.toml과 맞지 않습니다. 앱은 Cargo.lock을 고치지 않습니다. 터미널에서 cargo update --workspace를 실행하세요."
	case strings.Contains(b, "--offline") || strings.Contains(b, "offline mode"):
		first, _, _ := strings.Cut(b, "\n")
		return "의존성이 이 기기에 없습니다. 앱은 네트워크로 나가지 않습니다. 터미널에서 cargo fetch를 실행한 뒤 '지금 검사'를 누르세요. " + causes(first)
	}
	return causes(b)
}

// causes is a short form of an error of cargo: its first line, or what a
// program that failed wrote.
func causes(b string) string {
	if _, wrote, ok := strings.Cut(b, "--- stderr"); ok {
		b = wrote
	} else if _, by, ok := strings.Cut(b, "Caused by:"); ok && notCompiled.MatchString(b) {
		b = by
	}
	var keep []string
	for l := range strings.Lines(b) {
		l = strings.TrimSpace(l)
		if l != "" && !noise.MatchString(l) {
			keep = append(keep, l)
		}
	}
	s := tilde(strings.TrimPrefix(strings.Join(keep, " "), "error: "))
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

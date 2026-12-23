package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/itda-work/code-reader/internal/watch"
)

// A TypeScript server knows the projects (a tsconfig.json and its files) of the
// files that are open, and nothing of the others: with one file open it gave 1
// use of 4 in a folder of three projects, and none in the tests that the
// tsconfig leaves out, with no sign that the answer is short. So the app keeps
// one file of each project open, and every file that is in none. What it still
// cannot reach is said with the answer (lacks).

var ( // tests make them small
	maxProjects = 64  // kept open
	maxLoose    = 500 // files in no project kept open
)

// surveyTime is how long the projects may take to open the first time.
const surveyTime = 30 * time.Second

// project is what a server says of the project of a file.
type project struct {
	known  bool     // the server answers this question
	config string   // its tsconfig.json; "": in none, seen only while it is open
	files  []string // absolute paths of all its files, when the server tells
}

// projectAsk asks a server for the project of rel.
type projectAsk func(ctx context.Context, s *Server, rel string) project

// projectInfo asks tsc, which answers for files that are not open too.
func projectInfo(ctx context.Context, s *Server, rel string) project {
	var got struct {
		ConfigFilePath *string `json:"configFilePath"`
	}
	err := s.call(ctx, "custom/projectInfo", map[string]any{"textDocument": map[string]any{"uri": s.uri(rel)}}, &got)
	if err != nil || got.ConfigFilePath == nil {
		return project{}
	}
	return project{known: true, config: *got.ConfigFilePath}
}

// tsserverProjectInfo asks the tsserver in vtsls, which knows only open files
// but lists the files of their projects.
func tsserverProjectInfo(ctx context.Context, s *Server, rel string) project {
	if s.Open(rel) != nil {
		return project{}
	}
	var got struct {
		Body struct {
			ConfigFileName string   `json:"configFileName"`
			FileNames      []string `json:"fileNames"`
		} `json:"body"`
	}
	err := s.call(ctx, "workspace/executeCommand", map[string]any{"command": "typescript.tsserverRequest",
		"arguments": []any{"projectInfo", map[string]any{"file": filepath.Join(s.repo.Path(), rel), "needFileNameList": true}}}, &got)
	if err != nil || got.Body.ConfigFileName == "" {
		return project{}
	}
	p := project{known: true, config: got.Body.ConfigFileName, files: got.Body.FileNames}
	if strings.HasPrefix(p.config, "/dev/null/") { // a project made for a loose file
		p.config, p.files = "", nil
	}
	return p
}

// survey is what is known of the projects of the opened folder. The server's mu
// guards it.
type survey struct {
	configs map[string]bool // projects with a file kept open
	in      map[string]bool // files (absolute) a server listed in one of them
	loose   int
	lack    string // why answers may be short
	folders int    // Svelte: how many folders with a tsconfig.json have files
}

// surveys reports whether the folder's projects are looked at before the server
// counts as ready.
func (s *Server) surveys() bool {
	return s.spec.Projects != nil || s.spec.Lang == Svelte || s.spec.Lang == Go
}

// lookGo finds modules of the folder that use one another without a go.work.
// gopls gives the uses of a module in its own files alone then. A module that
// uses no other one (tools/go.mod) takes nothing away.
func (s *Server) lookGo(ctx context.Context) {
	v := &survey{}
	names := map[string]string{} // module path -> its go.mod
	text := map[string]string{}
	l, _ := s.repo.Files(ctx)
	work := false // here or above, as go looks for it
	for d := s.repo.Path(); !work && d != "/" && d != "."; d = filepath.Dir(d) {
		_, err := os.Stat(filepath.Join(d, "go.work"))
		work = err == nil
	}
	for _, f := range l.Files {
		if path.Base(f) == "go.mod" && !strings.Contains("/"+f, "/vendor/") && !strings.Contains("/"+f, "/testdata/") {
			if r, err := s.repo.Read(f); err == nil {
				text[f] = r.Content
				if m := goModule.FindStringSubmatch(r.Content); m != nil {
					names[m[1]] = f
				}
			}
		}
	}
	for f, body := range text {
		for _, w := range strings.Fields(body) {
			if g := names[strings.Trim(w, `"`)]; g != "" && g != f && !work {
				v.lack = "go.work가 없어 다른 모듈(go.mod)에서 쓰는 곳은 빠집니다"
			}
		}
	}
	s.mu.Lock()
	s.seen = v
	s.mu.Unlock()
}

var goModule = regexp.MustCompile(`(?m)^module\s+"?([^\s"]+)`)

// look finds the projects of the folder and keeps them open: before the server
// is ready, and again when a tsconfig changes. Time over, the answers say so.
func (s *Server) look(ctx context.Context) {
	v := &survey{configs: map[string]bool{}, in: map[string]bool{}}
	l, err := s.repo.Files(ctx)
	if err != nil {
		v.lack = "프로젝트의 파일 목록을 읽지 못했습니다"
	}
	configs := map[string]bool{} // folders
	var files []string
	for _, f := range l.Files {
		if inNodeModules(f) { // listed in a folder without git
			continue
		}
		switch base := path.Base(f); {
		case base == "tsconfig.json" || base == "jsconfig.json":
			configs[path.Dir(f)] = true
		case LangOf(f) == Svelte:
			s.svelte.Store(true)
			files = append(files, f)
		case LangOf(f) == TypeScript:
			files = append(files, f)
		}
	}
	keep, used := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		if s.spec.Projects == nil {
			// svelteserver answers from the project of the asked file alone,
			// whatever is open. Files in no project are not counted: they are
			// tools rather than users of a component.
			if d := nearest(configs, f); d != "" {
				used[d] = true
			}
		} else if LangOf(f) == s.spec.Lang && s.cover(ctx, v, f) {
			keep[f] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if errors.Is(ctx.Err(), context.Canceled) { // the server ended
		return
	}
	v.folders = len(used)
	if ctx.Err() != nil && v.lack == "" {
		v.lack = "프로젝트를 다 열지 못했습니다"
	}
	s.seen = v
	for f, d := range s.docs { // the others may be closed again
		d.kept = keep[f]
	}
}

func inNodeModules(rel string) bool { return strings.Contains("/"+rel, "/node_modules/") }

// nearest gives the closest folder over file that is in dirs, "" for none.
func nearest(dirs map[string]bool, file string) string {
	for d := path.Dir(file); ; d = path.Dir(d) {
		if dirs[d] {
			return d
		}
		if d == "." || d == "/" {
			return ""
		}
	}
}

// cover makes sure the server sees the file: through its project, or the file
// itself. It reports whether the file is kept open for that.
func (s *Server) cover(ctx context.Context, v *survey, f string) bool {
	s.mu.Lock()
	seen := v.in[filepath.Join(s.repo.Path(), f)]
	s.mu.Unlock()
	if seen || ctx.Err() != nil {
		return false
	}
	p := s.spec.Projects(ctx, s, f)
	if ctx.Err() != nil || !v.add(s, f, p) {
		return false
	}
	return s.open(f, true) == nil
}

// add counts the project of f, and reports whether f is to be kept open.
func (v *survey) add(s *Server, f string, p project) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !p.known:
		if v.lack == "" {
			v.lack = "이 언어 서버가 " + path.Base(f) + "이 든 프로젝트를 알리지 않아, 빠진 프로젝트가 있을 수 있습니다"
		}
		return false
	case p.config == "":
		if v.loose >= maxLoose {
			v.lack = "tsconfig에 들지 않은 파일이 많아 " + itoa(maxLoose) + "개까지만 봅니다"
			return false
		}
		v.loose++
	case v.configs[p.config]:
		return false
	default:
		if len(v.configs) >= maxProjects {
			v.lack = "프로젝트(tsconfig)가 많아 " + itoa(maxProjects) + "개까지만 봅니다"
			return false
		}
		v.configs[p.config] = true
	}
	for _, g := range p.files {
		v.in[g] = true
	}
	return true
}

// lookAgain keeps the survey up with the disk, after the server was told of the
// changes. Any change of a TypeScript file can take others out of their project:
// those that only its imports brought in. So all projects are looked at again,
// once for all changes that were seen together.
func (s *Server) lookAgain(changes []watch.Change) {
	s.mu.Lock()
	v, running := s.seen, s.running
	s.mu.Unlock()
	if v == nil { // the first look is not over: the server is not ready
		return
	}
	if s.spec.Lang == Go {
		if slices.ContainsFunc(changes, func(c watch.Change) bool { return path.Ext(c.Path) != ".go" }) {
			s.lookGo(running)
		}
		return
	}
	if s.spec.Projects == nil && !slices.ContainsFunc(changes, func(c watch.Change) bool { return c.Kind != watch.Changed || tsConfigLike(path.Base(c.Path)) }) {
		return // of a Svelte folder only where files are is known
	}
	// The follower of the disk waits for this, and who stops the server waits
	// for the follower: it ends when the manager has let go of the server.
	ctx, cancel := context.WithTimeout(running, 10*time.Second)
	defer cancel()
	go func() {
		for tick := time.NewTicker(50 * time.Millisecond); ; {
			select {
			case <-ctx.Done():
				tick.Stop()
				return
			case <-tick.C:
				if s.dropped != nil && s.dropped() {
					cancel()
				}
			}
		}
	}()
	s.look(ctx)
}

// configProblem reads the errors a TypeScript server found in a tsconfig: "" or
// why uses may be missing because of them. A removed option that does not change
// where an import leads (target, moduleResolution=node10) takes no uses away.
func configProblem(name string, params json.RawMessage) string {
	var p struct {
		Diagnostics []struct {
			Code    json.RawMessage `json:"code"`
			Message string          `json:"message"`
		} `json:"diagnostics"`
	}
	json.Unmarshal(params, &p)
	for _, d := range p.Diagnostics {
		code := string(d.Code)
		switch {
		case code == "5090", (code == "5102" || code == "5108") && (strings.Contains(d.Message, "baseUrl") || strings.Contains(d.Message, "classic")):
			return name + "이 TypeScript 7에서 없어진 옵션(baseUrl 등)에 기대어, 풀리지 않는 import가 있을 수 있습니다"
		case code == "5083", code == "6053":
			return name + "이 이어받는 설정 파일이 없어, 풀리지 않는 import가 있을 수 있습니다"
		case len(code) == 4 && code[0] == '1':
			return name + "을 다 읽지 못해, 빠진 파일이 있을 수 있습니다"
		}
	}
	return ""
}

// configChecked keeps what a server says of a tsconfig.
func (s *Server) configChecked(params json.RawMessage) {
	var p struct {
		URI string `json:"uri"`
	}
	json.Unmarshal(params, &p)
	file, ok := uriPath(p.URI)
	if !ok || path.Ext(file) != ".json" {
		return
	}
	name := path.Base(file)
	if rel, in := s.repo.Locate(file); in {
		name = rel
	}
	why := configProblem(name, params)
	s.mu.Lock()
	defer s.mu.Unlock()
	if why == "" {
		delete(s.badConfigs, file)
	} else {
		s.badConfigs[file] = why
	}
	if s.status.State == StateReady {
		s.setLocked(StateReady, s.configNote(""), "")
	}
}

// configNote is what is wrong with one of the tsconfigs that an answer about the
// file name ("" for the folder) comes through (mu held), always the same one:
// those in the folder and above it, and for a library's file those of the
// library. What is wrong in a library takes nothing away from the folder.
func (s *Server) configNote(name string) string {
	root, first := s.repo.Path(), ""
	if name != "" && !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	for f := range s.badConfigs {
		over := filepath.Dir(f) + "/"
		rel, in := strings.CutPrefix(f, root+"/")
		if own := in && !inNodeModules(rel) || strings.HasPrefix(root+"/", over); !own && !strings.HasPrefix(name, over) {
			continue
		}
		if first == "" || f < first {
			first = f
		}
	}
	return s.badConfigs[first]
}

// noOptions says, for an answer about errors, that a tsconfig with options for
// the check may not have been read.
func (s *Server) noOptions(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if note := s.configNote(name); note != "" {
		return []string{note + ". 검사 옵션도 빠졌을 수 있습니다."}
	}
	return nil
}

type sought int // what a question looks for in the whole folder

const (
	uses sought = iota
	callers
	implementations
	symbols
)

// lacks says why an answer of the server that should hold every place may be
// short, "" when nothing is known to be missing. name is the file it was asked in,
// "" for the folder.
func (s *Server) lacks(what sought, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.spec.Lang; (l == Rust || l == Go) && s.status.Message != "" { // it is ready, but could not load everything
		return "언어 서버가 프로젝트를 다 읽지 못해 빠진 곳이 있을 수 있습니다"
	}
	v, note := s.seen, s.configNote(name)
	if v == nil {
		return ""
	}
	inUses := what == uses || what == callers
	ofOne := s.spec.Lang == Svelte || s.spec.Tsserver && (what == callers || what == implementations)
	switch {
	case v.lack != "" && (s.spec.Lang != Go || what != symbols):
		return v.lack
	case ofOne && what != symbols && v.folders+len(v.configs)+min(v.loose, 1) > 1:
		return "이 파일의 tsconfig 밖에 있는 곳은 빠집니다"
	case note != "":
		return note
	case s.spec.Lang == TypeScript && inUses && s.svelte.Load():
		return ".svelte 안의 사용처는 빠집니다"
	}
	return ""
}

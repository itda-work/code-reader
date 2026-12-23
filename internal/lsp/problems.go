package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/watch"
)

// Errors and warnings. The whole point is not to give false comfort: an empty
// list comes just as well from a tool that died, from a server that is still
// reading, and for a file no tool looked at. So every answer says how far the
// tool came (State) and whether it saw the file (File), and a question that
// could not be asked or answered never gives "done" with "checked".
//
// Rust is looked at by cargo check, which the app runs itself (check.go). The
// other languages' servers are asked (textDocument/diagnostic); what they push
// is not taken, because a file that breaks through a change in another one is
// not pushed again (seen with ty).

// CheckState says how far looking for errors is.
type CheckState string

const (
	CheckOff       CheckState = "off"
	CheckUntrusted CheckState = "untrusted"
	CheckMissing   CheckState = "missing" // no server, or no cargo
	CheckWaiting   CheckState = "waiting" // never finished yet
	CheckRunning   CheckState = "running" // CheckedAt > 0: the numbers are of the run before
	CheckDone      CheckState = "done"    // the tool ran to its end (errors or not)
	CheckFailed    CheckState = "failed"  // it could not: Reason
)

// Coverage says whether no problem in a file means anything.
type Coverage string

const (
	CoverChecked Coverage = "checked" // the tool looked at all of it
	CoverPartial Coverage = "partial" // something kept it from that: FileReason
	CoverNone    Coverage = "none"    // the file was not part of the check
)

// Problem is one error or warning of a tool.
type Problem struct {
	Path          string   `json:"path"`
	Start         Position `json:"start"`
	End           Position `json:"end"`
	Severity      string   `json:"severity"` // "error" or "warning"
	Code          string   `json:"code,omitempty"`
	Message       string   `json:"message"` // plain text, first paragraph, home as ~
	Unused        bool     `json:"unused,omitempty"`
	MissingModule bool     `json:"missingModule,omitempty"` // not found, and maybe only not installed here
}

// ProblemAnswer is what is known of the errors of a file or of the folder. No
// items mean "nothing wrong" only with State "done" and File "checked".
type ProblemAnswer struct {
	State      CheckState `json:"state"`
	Reason     string     `json:"reason,omitempty"`
	Tool       string     `json:"tool"`      // "cargo check", "ty", "gopls", ...
	Whole      bool       `json:"whole"`     // cargo only: exit 0 and build-finished success
	CheckedAt  int64      `json:"checkedAt"` // unix ms, 0: never
	TookMs     int64      `json:"tookMs"`
	Stale      bool       `json:"stale"`  // files changed after the check began
	Manual     bool       `json:"manual"` // not run by itself any more (off by setting, or too slow)
	File       Coverage   `json:"file"`
	FileReason string     `json:"fileReason,omitempty"`
	Hash       string     `json:"hash"` // content of the file the places are for
	Errors     int        `json:"errors"`
	Warnings   int        `json:"warnings"`
	Items      []Problem  `json:"items"`
	Truncated  bool       `json:"truncated"`
}

// ProblemsMoved tells the screen to ask again.
type ProblemsMoved struct {
	Lang Lang `json:"lang"`
}

// Limits of one answer. The numbers in it count everything.
const (
	maxFileProblems   = 1000
	maxFolderProblems = 2000
	maxProblemText    = 2000 // characters of one message
)

var ( // tests make them small
	maxAskedFiles = 2000             // files asked one by one for the folder's errors
	folderWait    = 10 * time.Second // for one answer about the whole folder
)

// errNoCheck: nothing looks for errors in this language.
var errNoCheck = errors.New("이 언어의 오류를 찾는 도구가 없습니다")

const (
	noDiagnostics = "이 언어 서버의 오류는 아직 보이지 않습니다."
	pressToCheck  = "'지금 검사'를 누르면 찾습니다."
)

// probs is what the manager keeps to look for errors.
type probs struct {
	m     *Manager
	check checker // Rust (check.go)

	mu    sync.Mutex
	disk  map[Lang]diskState
	asked map[Lang]uint64       // manual: the disk generation (+1) the user asked at
	kept  map[string]keptAnswer // of language servers: key lang + "\x00" + rel, rel "" for the folder

	folder map[Lang]*sync.Mutex // held while the server is asked about the folder
}

// keptAnswer is a finished answer and what it holds for: the disk generation
// and the server's state (Status.Gen).
type keptAnswer struct {
	ProblemAnswer
	gen    uint64
	server int
}

// diskState says how often files of a language changed on disk, and when last.
type diskState struct {
	gen  uint64
	last time.Time
}

func (p *probs) init(m *Manager) {
	p.m = m
	p.disk, p.asked, p.kept = map[Lang]diskState{}, map[Lang]uint64{}, map[string]keptAnswer{}
	p.folder = map[Lang]*sync.Mutex{}
	for _, l := range Langs {
		p.folder[l] = new(sync.Mutex)
	}
	p.check.init(m)
}

func (p *probs) state(l Lang) diskState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.disk[l]
}

func (p *probs) bump(l Lang) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disk[l] = diskState{p.disk[l].gen + 1, time.Now()}
}

// changed is told of changes on disk before the servers and the screen are.
func (p *probs) changed(changes []watch.Change) {
	for _, l := range Langs {
		moved := false
		if l == Rust {
			moved = p.check.changed(changes)
		} else {
			moved = slices.ContainsFunc(changes, func(c watch.Change) bool { return l.relevant(c.Path) })
		}
		if moved {
			p.bump(l)
			if l == Rust && p.check.ran() { // there may be no server whose lsp:changed says so
				p.m.problemsMoved(l)
			}
		}
	}
}

// told is called when the server of l was told of changes on disk. An answer that
// it gave since the changes were seen may be from before them.
func (p *probs) told(l Lang) {
	if l != Rust {
		p.bump(l)
		p.m.problemsMoved(l)
	}
}

// status is told when a server's state changes: "not ready" may be over.
func (p *probs) status(st Status) {
	switch {
	case st.Lang == "":
		for _, l := range Langs {
			p.m.problemsMoved(l)
		}
	case st.State != StateStarting && st.State != StateIndexing:
		p.m.problemsMoved(st.Lang)
	}
}

// drop ends a running check and forgets every answer: trust was taken back or
// the folder is closed.
func (p *probs) drop() {
	p.check.halt(true)
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.kept)
	clear(p.asked)
}

// refreshed is told when a server wants to be asked again: something it reads
// besides the files that are followed has changed (installed modules).
func (p *probs) refreshed(l Lang) {
	p.mu.Lock()
	delete(p.kept, string(l)+"\x00")
	p.mu.Unlock()
	p.m.problemsMoved(l)
}

func (m *Manager) problemsMoved(l Lang) {
	if m.o.OnProblems != nil {
		m.o.OnProblems(ProblemsMoved{Lang: l})
	}
}

// Problems gives what is known of the errors in rel. For Rust, asking also has
// a check begin when one is due; the other languages' servers are asked now.
func (m *Manager) Problems(ctx context.Context, rel string) ProblemAnswer {
	if _, err := repo.CleanRel(rel); err != nil {
		return noProblems(CheckMissing, "잘못된 경로입니다.")
	}
	l := LangOf(rel)
	if a, no := m.unchecked(l); no {
		return a
	}
	if l == Rust {
		return m.probs.check.ask(rel)
	}
	return m.pull(ctx, l, rel)
}

// FolderProblems gives what is known of the errors in the files of language l.
func (m *Manager) FolderProblems(ctx context.Context, l Lang) ProblemAnswer {
	if !slices.Contains(Langs, l) {
		l = ""
	}
	if a, no := m.unchecked(l); no {
		return a
	}
	if l == Rust {
		return m.probs.check.ask("")
	}
	return m.pull(ctx, l, "")
}

// CheckNow looks for errors in language l again, also where that does not
// happen by itself.
func (m *Manager) CheckNow(l Lang) error {
	if !slices.Contains(Langs, l) {
		return errNoCheck
	}
	if a, no := m.unchecked(l); no {
		if a.State == CheckUntrusted {
			return ErrNotTrusted
		}
		return errors.New(strings.TrimSuffix(a.Reason, "."))
	}
	if l == Rust {
		return m.probs.check.now()
	}
	if _, cmd, _, miss := m.resolve(l); cmd == "" {
		return errors.New(strings.TrimSuffix(miss.Message, "."))
	}
	m.probs.mu.Lock()
	m.probs.asked[l] = m.probs.disk[l].gen + 1
	delete(m.probs.kept, string(l)+"\x00")
	m.probs.mu.Unlock()
	m.problemsMoved(l)
	return nil
}

// SetProblems changes Options.Problems while the folder is open. Off ends a
// running check; what was found before stays for when it is on again.
func (m *Manager) SetProblems(mode string) {
	m.mu.Lock()
	same := m.o.Problems == mode
	m.o.Problems = mode
	m.mu.Unlock()
	if same {
		return
	}
	switch mode {
	case settings.ProblemsOff:
		m.probs.check.halt(false)
	case settings.ProblemsManual:
		m.probs.check.unschedule()
	}
	for _, l := range Langs {
		m.problemsMoved(l)
	}
}

func (m *Manager) problemsMode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.o.Problems == "" {
		return settings.ProblemsAuto
	}
	return m.o.Problems
}

// unchecked is the answer when errors in l are not looked for at all. It is
// never "done", which would read as "no errors".
func (m *Manager) unchecked(l Lang) (ProblemAnswer, bool) {
	switch {
	case l == "":
		return noProblems(CheckMissing, "오류를 찾는 도구가 없는 파일입니다."), true
	case m.problemsMode() == settings.ProblemsOff:
		return noProblems(CheckOff, "오류 검사를 꺼 두었습니다."), true
	case !m.Trusted():
		return noProblems(CheckUntrusted, "이 폴더를 신뢰하지 않아 오류를 찾지 않았습니다."), true
	}
	return ProblemAnswer{}, false
}

func noProblems(st CheckState, why string) ProblemAnswer {
	return ProblemAnswer{State: st, Reason: why, File: CoverNone, Items: []Problem{}}
}

// pull asks the language server of l about rel, or about the folder when rel is
// "". With the setting "manual" it is asked only after the user said so; when
// files changed since then, the last answer is given as an old one.
func (m *Manager) pull(ctx context.Context, l Lang, rel string) ProblemAnswer {
	manual := m.problemsMode() == settings.ProblemsManual
	key := string(l) + "\x00" + rel
	p := &m.probs
	if rel == "" { // one at a time: the next one finds this one's answer
		p.folder[l].Lock()
		defer p.folder[l].Unlock()
	}
	st := m.Status(l)
	p.mu.Lock()
	gen, may := p.disk[l].gen, !manual || p.asked[l] == p.disk[l].gen+1
	last, had := p.kept[key]
	p.mu.Unlock()
	switch {
	case !may && had:
		last.Stale, last.Manual = true, true
		return last.ProblemAnswer
	case !may:
		a := noProblems(CheckWaiting, pressToCheck)
		a.Tool, a.Manual = st.Server, true
		return a
	case had && rel == "" && last.gen == gen && last.server == st.Gen:
		return last.ProblemAnswer
	}
	var a ProblemAnswer
	if rel == "" {
		a = m.pullFolder(ctx, l)
	} else {
		a = m.pullFile(ctx, l, rel)
	}
	a.Manual = manual
	server := m.Status(l).Gen
	p.mu.Lock()
	defer p.mu.Unlock()
	if a.State != CheckDone {
		return a
	}
	a.Stale = p.disk[l].gen != gen // a file changed while the server was looking
	if manual || rel == "" {
		if len(p.kept) > 64 {
			clear(p.kept)
		}
		p.kept[key] = keptAnswer{a, gen, server}
	}
	return a
}

// lspDiagnostic is a server's error or warning.
type lspDiagnostic struct {
	Range    lspRange        `json:"range"`
	Severity int             `json:"severity"` // 1 error, 2 warning, 3 and 4 hints; 0 not said
	Code     json.RawMessage `json:"code"`     // text or a number
	Message  string          `json:"message"`
	Tags     []int           `json:"tags"` // 1: not used
}

// diagReport is the answer to textDocument/diagnostic. Kind is "full", and with
// gopls "". Items is nil when the server did not give any list.
type diagReport struct {
	URI   string          `json:"uri"` // in an answer about the folder
	Kind  string          `json:"kind"`
	Items []lspDiagnostic `json:"items"`
}

// full says whether an empty list means that the server found nothing: not for
// null, for "unchanged" (nothing was given to compare with), or without a list.
func (r *diagReport) full() bool { return r != nil && r.Items != nil && r.Kind != "unchanged" }

// pullable finds the server to ask, or gives the answer to give instead. An
// empty answer of a server that is not ready says nothing, so it is not asked.
func (m *Manager) pullable(s *Server, st Status, ok bool) (ProblemAnswer, bool) {
	if !ok {
		a := noProblems(CheckFailed, unavailable(st))
		a.Tool = st.Server
		switch st.State {
		case StateUntrusted:
			a.State = CheckUntrusted
		case StateMissing:
			a.State = CheckMissing
		case StateStarting, StateIndexing, StateStopped:
			a.State = CheckWaiting
		case StateReady, StateUnknown:
			a.Reason = "파일을 읽지 못했습니다."
		}
		return a, false
	}
	if !s.hasCap("diagnosticProvider") {
		return noProblems(CheckMissing, noDiagnostics), false // no Tool: it is there, but cannot do this
	}
	if stateFor(st) == AnswerCounting {
		a := noProblems(CheckWaiting, "언어 서버("+st.Server+")가 폴더를 읽는 중입니다.")
		a.Tool = st.Server
		return a, false
	}
	return ProblemAnswer{}, true
}

func (m *Manager) pullFile(ctx context.Context, l Lang, rel string) ProblemAnswer {
	s, st, ok := m.prepare(ctx, rel)
	if a, ok := m.pullable(s, st, ok); !ok {
		return a
	}
	t0 := time.Now()
	for try := 0; ; try++ {
		hash := s.openHash(rel)
		if hash == "" {
			a := noProblems(CheckDone, "")
			a.Tool, a.FileReason = st.Server, "읽을 수 없거나, 글이 아니거나, 너무 커서 언어 서버에 열지 않은 파일입니다."
			return a
		}
		rep, err := m.askDiagnostics(ctx, s, rel)
		if st = s.Status(); stateFor(st) == AnswerCounting {
			a, _ := m.pullable(s, st, true)
			return a
		}
		if s.openHash(rel) != hash && err == nil && try < 3 {
			continue // the text changed meanwhile: ask about the new one
		}
		a := noProblems(CheckDone, "")
		a.Tool, a.Hash, a.CheckedAt, a.TookMs = st.Server, hash, time.Now().UnixMilli(), time.Since(t0).Milliseconds()
		if err != nil {
			return answerless(a, err)
		}
		items := m.problemsFrom(l, rel, rep.Items)
		why := s.noOptions(rel)
		switch strings.ToLower(path.Ext(rel)) {
		case ".js", ".jsx", ".mjs", ".cjs":
			why = append(why, "JavaScript 파일입니다. 프로젝트가 checkJs를 켜지 않았으면 타입은 검사하지 않습니다.")
		}
		a.put(st, items, maxFileProblems, why)
		return a
	}
}

// askDiagnostics asks for the errors in one file.
func (m *Manager) askDiagnostics(ctx context.Context, s *Server, rel string) (*diagReport, error) {
	var rep *diagReport
	params := map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), rel))}}
	if err := s.call(ctx, "textDocument/diagnostic", params, &rep); err != nil {
		return nil, err
	}
	if !rep.full() {
		return nil, errEmptyReport
	}
	return rep, nil
}

var errEmptyReport = errors.New("오류 목록이 없는 답을 주었습니다")

// answerless turns a into the answer for a server that gave an error instead of a
// list. That is never "nothing found".
func answerless(a ProblemAnswer, err error) ProblemAnswer {
	a.State, a.File, a.CheckedAt, a.TookMs = CheckFailed, CoverNone, 0, 0
	a.Reason = "언어 서버가 답하지 못했습니다: " + plainText(err.Error())
	var re *ResponseError
	switch {
	case errors.Is(err, ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		a.Reason = "언어 서버가 답하지 않습니다 (" + RequestTimeout.String() + " 넘음)."
	case errors.As(err, &re) && (re.Code == codeServerCancelled || re.Code == codeContentModified || re.Code == codeRequestCanceled):
		a.State, a.Reason = CheckWaiting, "언어 서버가 아직 답하지 못했습니다."
	case errors.As(err, &re) && strings.Contains(re.Message, "no package metadata"):
		// gopls: a build tag leaves the file out, or go.mod cannot be read
		a.State, a.Reason, a.FileReason = CheckDone, "", "빌드 조건이나 모듈 설정 때문에 어느 꾸러미에도 들지 않은 파일입니다."
	}
	return a
}

// codeServerCancelled: the server gave up a question about errors, to be asked again.
const codeServerCancelled = -32802

// put gives the answer its items, at most max, and says in File whether the
// server saw everything; why has reasons already known that it did not. The
// numbers count all items, but not a module that may only not be installed here:
// that is no fault of the code. A file that the server's own settings leave out
// gives an empty list just like one without a fault (ty: src.exclude), and
// nothing tells the two apart; the screen's words allow for that (limits in
// problems.ts).
func (a *ProblemAnswer) put(st Status, items []Problem, max int, why []string) {
	missing := 0
	for _, p := range items {
		switch {
		case p.MissingModule:
			missing++
		case p.Severity == "error":
			a.Errors++
		default:
			a.Warnings++
		}
	}
	if missing > 0 {
		why = append(why, "찾지 못한 모듈이 "+itoa(missing)+"개 있어, 그것을 쓰는 곳은 다 볼 수 없습니다. 설치하지 않았거나 이름이 틀렸을 수 있습니다.")
	}
	if stateFor(st) != AnswerFinal {
		why = append(why, "언어 서버("+st.Server+")는 다 보았는지 알리지 않습니다.")
	}
	a.File, a.FileReason = CoverChecked, strings.Join(why, " ")
	if len(why) > 0 {
		a.File = CoverPartial
	}
	a.Truncated = len(items) > max
	a.Items = append(a.Items, items[:min(len(items), max)]...)
}

// problemsFrom turns what a server says of rel into Problems, in the order of
// the text. Hints are left out.
func (m *Manager) problemsFrom(l Lang, rel string, in []lspDiagnostic) []Problem {
	out := []Problem{}
	for _, d := range in {
		if d.Severity > 2 {
			continue
		}
		p := Problem{Path: rel, Start: toPos(d.Range.Start), End: toPos(d.Range.End), Severity: "error",
			Code: strings.Trim(string(d.Code), `"`), Message: plainText(d.Message), Unused: slices.Contains(d.Tags, 1)}
		if d.Severity == 2 {
			p.Severity = "warning"
		}
		if p.Code == "null" {
			p.Code = ""
		}
		p.MissingModule = m.notInstalled(l, rel, p.Code, d.Message)
		out = append(out, p)
	}
	sortProblems(out)
	return out
}

func sortProblems(ps []Problem) {
	slices.SortStableFunc(ps, func(a, b Problem) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Start.Line, b.Start.Line), cmp.Compare(a.Start.Col, b.Start.Col))
	})
}

// missingCodes are what servers call a module they did not find: ty,
// basedpyright and pyright, gopls, TypeScript (also in Svelte).
var missingCodes = []string{"unresolved-import", "import-not-found", "reportMissingImports", "reportMissingModuleSource", "BrokenImport", "2307", "7016"}

// moduleNamed finds the module in such a message.
var moduleNamed = regexp.MustCompile("could not import (\\S+)|['\"`]([^'\"`]+)['\"`]")

// notInstalled tells a module that may only not be installed on this machine from
// one that rel surely names wrongly: a relative one, or one that is a part of the
// folder, is the code's own.
func (m *Manager) notInstalled(l Lang, rel, code, message string) bool {
	if !slices.Contains(missingCodes, code) {
		return false
	}
	f := moduleNamed.FindStringSubmatch(message)
	if f == nil {
		return true
	}
	name := f[1] + f[2]
	top, _, _ := strings.Cut(name, "/")
	switch l {
	case Python:
		top, _, _ = strings.Cut(name, ".")
		for dir := path.Dir(rel); ; dir = path.Dir(dir) {
			// ty finds what is beside the file, but not in a package
			if !m.hasFile(path.Join(dir, "__init__.py")) && m.pythonModule(dir, top) || m.pythonModule(path.Join(dir, "src"), top) {
				return false
			}
			if dir == "." {
				break
			}
		}
	case Go:
		for dir := path.Dir(rel); ; dir = path.Dir(dir) {
			f, _ := m.o.Repo.Read(path.Join(dir, "go.mod"))
			if own := goModule.FindStringSubmatch(f.Content); own != nil {
				return name != own[1] && !strings.HasPrefix(name, own[1]+"/")
			}
			if dir == "." {
				break
			}
		}
	}
	// "./x", "../x", "/x", "@/x", "~/x", "#x": not names of packages
	return top != "" && top != "." && top != ".." && top != "@" && top != "~" && top[0] != '#'
}

func (m *Manager) hasFile(rel string) bool {
	st, err := m.o.Repo.Stat(rel)
	return err == nil && st.Exists && !st.Dir
}

// pythonModule says whether dir has the module name: a file, or a folder with
// Python in it (docker/ alone is not the library docker).
func (m *Manager) pythonModule(dir, name string) bool {
	if name == "" || m.hasFile(path.Join(dir, name+".py")) {
		return name != ""
	}
	ents, _ := m.o.Repo.DirStamps(path.Join(dir, name))
	for n := range ents {
		if LangOf(n) == Python {
			return true
		}
	}
	return false
}

// plainText is the first paragraph of a tool's message, not too long, with the
// home folder as ~. What follows may list folders of this machine.
func plainText(s string) string {
	s, _, _ = strings.Cut(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n")
	s, _, _ = strings.Cut(s, "\ninfo: ") // ty
	s = tilde(strings.TrimSpace(s))
	if r := []rune(s); len(r) > maxProblemText {
		s = string(r[:maxProblemText]) + "…"
	}
	return s
}

// tilde writes the home folder as ~ wherever it is in s.
func tilde(s string) string {
	if home, _ := os.UserHomeDir(); len(home) > 1 {
		s = strings.ReplaceAll(s, home+"/", "~/")
	}
	return s
}

// openHash is the hash of the text of rel that the server was given, "" if not
// open.
func (s *Server) openHash(rel string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.docs[rel]; d != nil {
		return d.hash
	}
	return ""
}

// eachFile names the servers that give right answers about files that are not
// open. gopls and tsc cannot be asked about the folder as a whole. ty can, but
// looks at the files that git ignores then too, generated ones and copies: with
// 10,000 of them it took 1.7 GB.
var eachFile = []string{"gopls", "tsc", "ty"}

func (m *Manager) pullFolder(ctx context.Context, l Lang) ProblemAnswer {
	s, st := m.Ensure(l)
	if s != nil {
		m.whenConnected(ctx, s)
		st = s.Status()
	}
	if a, ok := m.pullable(s, st, s != nil && s.connected()); !ok {
		return a
	}
	var prov struct {
		Folder bool `json:"workspaceDiagnostics"`
	}
	s.mu.Lock()
	json.Unmarshal(s.caps["diagnosticProvider"], &prov)
	s.mu.Unlock()
	each := slices.Contains(eachFile, st.Server)
	if !prov.Folder && !each {
		return noProblems(CheckMissing, "이 언어 서버에는 폴더 전체의 오류를 물을 수 없습니다. 파일을 열면 그 파일의 오류를 보입니다.")
	}
	t0 := time.Now()
	a := noProblems(CheckDone, "")
	var items []Problem
	var why []string
	list, err := m.o.Repo.Files(ctx)
	files := slices.DeleteFunc(list.Files, func(f string) bool { return LangOf(f) != l })
	switch {
	case err != nil:
	case prov.Folder && (!each || len(files) > maxAskedFiles):
		items, why, err = m.pullWhole(ctx, s, l, files, each)
	default:
		items, why, err = m.pullEach(ctx, s, l, files)
		if list.Source == "git" {
			a.Reason = "git이 무시하는 파일은 보지 않았습니다."
		}
	}
	if st = s.Status(); stateFor(st) == AnswerCounting {
		a, _ := m.pullable(s, st, true)
		return a
	}
	a.Tool, a.CheckedAt, a.TookMs = st.Server, time.Now().UnixMilli(), time.Since(t0).Milliseconds()
	if err != nil {
		return answerless(a, err)
	}
	sortProblems(items)
	a.put(st, items, maxFolderProblems, append(s.noOptions(""), why...))
	return a
}

// pullWhole asks about the folder in one question. Only what is in files is
// listed; the rest is said in why. With each the server can be asked about one
// file after another when it holds its answer.
func (m *Manager) pullWhole(ctx context.Context, s *Server, l Lang, files []string, each bool) (items []Problem, why []string, err error) {
	var res *struct {
		Items []diagReport `json:"items"`
	}
	// ty holds the answer about a folder with nothing wrong in it until something
	// differs from the earlier results that are named: for ever, when none is. One
	// is, of a file that is not there.
	before := []any{map[string]any{"uri": fileURI(filepath.Join(m.o.Repo.Path(), ".code-reader-none.py")), "value": "none"}}
	wctx, cancel := ctx, context.CancelFunc(func() {})
	if each {
		wctx, cancel = context.WithTimeout(ctx, folderWait)
	}
	err = s.call(wctx, "workspace/diagnostic", map[string]any{"previousResultIds": before}, &res)
	cancel()
	switch {
	case each && ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrTimeout)):
		return m.pullEach(ctx, s, l, files)
	case err != nil:
		return nil, nil, err
	case res == nil || res.Items == nil:
		return nil, nil, errEmptyReport
	}
	listed := make(map[string]bool, len(files))
	for _, f := range files {
		listed[f] = true
	}
	ignored := 0
	for _, r := range res.Items {
		p, ok := uriPath(r.URI)
		if !ok {
			continue
		}
		rel, ok := m.o.Repo.Locate(p)
		if !ok {
			continue
		}
		if ps := m.problemsFrom(l, rel, r.Items); listed[rel] {
			items = append(items, ps...)
		} else if len(ps) > 0 {
			ignored++
		}
	}
	if ignored > 0 {
		why = append(why, "git이 무시하는 파일 "+itoa(ignored)+"개에도 오류나 경고가 있지만 목록에는 넣지 않았습니다.")
	}
	return items, why, nil
}

// pullEach asks about files one by one. A file that belongs to nothing the server
// knows is passed over and said in why; any other error ends it.
func (m *Manager) pullEach(ctx context.Context, s *Server, l Lang, files []string) (items []Problem, why []string, err error) {
	if len(files) > maxAskedFiles {
		files = files[:maxAskedFiles]
		why = append(why, "파일이 많아 앞의 "+itoa(maxAskedFiles)+"개만 보았습니다.")
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	todo, over := make(chan string), 0
	for range 8 {
		wg.Go(func() {
			for rel := range todo {
				rep, e := m.askDiagnostics(ctx, s, rel)
				mu.Lock()
				switch {
				case e == nil:
					items = append(items, m.problemsFrom(l, rel, rep.Items)...)
				case answerless(ProblemAnswer{}, e).State == CheckDone:
					over++
				case err == nil:
					err = e
				}
				mu.Unlock()
			}
		})
	}
	for _, f := range files {
		mu.Lock()
		failed := err != nil
		mu.Unlock()
		if failed {
			break
		}
		todo <- f
	}
	close(todo)
	wg.Wait()
	if over > 0 {
		why = append(why, "어느 꾸러미에도 들지 않아 보지 못한 파일이 "+itoa(over)+"개 있습니다.")
	}
	return items, why, err
}

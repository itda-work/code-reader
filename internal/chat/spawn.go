package chat

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// kind is what a Claude Code is started for. It decides on all the options, the
// folder to start in and what the init message must say.
type kind int

const (
	talk       kind = iota // the conversation
	why                    // one question about the reasons of changes (reasons.go): no tools, no servers
	askVersion             // only ask for the version; the opened folder is not used
)

// launch says which program to start for which folder. It carries no options:
// those are added by spawn, all of them, every time.
type launch struct {
	kind     kind
	bin      string   // absolute path of the user's Claude Code
	path     []string // folders for PATH, none of them inside the opened folder
	root     string   // the opened folder
	data     string   // the app's data folder, which stays closed
	model    string   // "" for Claude Code's own default
	language string   // of the answers
	resume   string   // session to go on with, "" for a new one
}

var (
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]{0,99}$`)
	sessionID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
)

var (
	errModel   = errors.New("chat: not a model name")
	errSession = errors.New("chat: not a session id")
	errDesk    = errors.New("chat: the folder to ask from is not empty")
)

// tools are Claude Code's own tools in a session, all of them reading. With the
// two of the app (readerTools, reader.go) they are all there are.
var tools = []string{"Glob", "Grep", "Read"}

// readerConfig names the app's MCP server. "sdk" means that it is asked over the
// same standard input and output the conversation runs on: no other program is
// started for it and no port opened.
const readerConfig = `{"mcpServers":{"` + readerName + `":{"type":"sdk","name":"` + readerName + `"}}}`

// sessionSettings are given with --settings, the one settings source left.
// Without it Claude Code puts the branch and the last commit titles into every
// conversation, unasked, also for folders the user has not trusted.
const sessionSettings = `{"includeGitInstructions":false}`

// options are the arguments of a session. Leaving one out can make Claude Code
// run what the opened folder names (hooks, MCP servers) without asking; see
// docs/reports/0b-headless-readonly.md and 2b-chat-session.md for each.
func options(l launch) ([]string, error) {
	switch l.kind {
	case askVersion:
		return []string{"--version"}, nil
	case why:
		return whyOptions(l.language), nil
	}
	args := []string{
		"-p", "--verbose",
		"--input-format", "stream-json", "--output-format", "stream-json", "--include-partial-messages",
		"--tools", strings.Join(tools, ","),
		"--mcp-config", readerConfig, "--strict-mcp-config",
		"--permission-mode", "dontAsk", "--permission-prompts", "none",
		"--allowedTools", strings.Join(slices.Concat(tools, readerTools), " "),
		"--setting-sources", "",
		"--restricted",
		"--disable-slash-commands",
		"--settings", sessionSettings,
		"--append-system-prompt", systemPrompt(l.language),
	}
	data, err := dataName(l.root, l.data)
	if err != nil {
		return nil, err
	}
	var more []string
	if data != "" {
		more = []string{data}
	}
	args = append(append(args, "--disallowedTools"), denyRules(more...)...)
	if l.model != "" {
		if !modelName.MatchString(l.model) {
			return nil, errModel
		}
		args = append(args, "--model", l.model)
	}
	if l.resume != "" {
		if !sessionID.MatchString(l.resume) {
			return nil, errSession
		}
		args = append(args, "--resume", l.resume)
	}
	return args, nil
}

// whyOptions are the arguments of a session that is asked for reasons, with no
// tool and no server. No model is named: the one that Claude Code takes by itself
// is the one that was tried (docs/briefs/3d-asked-reasons.md).
func whyOptions(language string) []string {
	return []string{
		"-p", "--verbose",
		"--input-format", "stream-json", "--output-format", "stream-json", "--include-partial-messages",
		"--tools", "", "--strict-mcp-config",
		"--permission-mode", "dontAsk", "--permission-prompts", "none",
		"--setting-sources", "",
		"--restricted",
		"--disable-slash-commands",
		"--no-session-persistence",
		"--settings", sessionSettings,
		"--system-prompt", whyPrompt(language),
	}
}

// desk is the folder a session that is asked for reasons starts in: an empty one
// in the app's data. In the opened folder an "@path" in a commit message would
// put that file into what goes out, without any tool. What is found there is not
// deleted, and nothing starts.
func desk(data string) (string, error) {
	abs, err := filepath.Abs(data)
	if err != nil || data == "" {
		return "", errData
	}
	dir := filepath.Join(abs, "empty")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() { // a link leads elsewhere
		return "", errDesk
	}
	in, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if len(in) > 0 {
		return "", errDesk
	}
	return dir, nil
}

// environment is all a session gets. ANTHROPIC_* and CLAUDE* are left out, so
// the login is the one Claude Code itself keeps. The git settings hold for any
// git that Claude Code runs by itself in the opened folder.
//
// Where reasons are asked for, an "@" in the text attaches nothing: neither a file
// nor a sentence of Claude Code's own about an agent, which would stand outside of
// the material. A text without an "@" goes out the same with it and without.
func environment(k kind, path []string) []string {
	env := []string{
		"PATH=" + strings.Join(path, ":"),
		"TERM=dumb",
		"ENABLE_TOOL_SEARCH=false", // the reader's tools are there from the start, not behind a search
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=core.hooksPath", "GIT_CONFIG_VALUE_1=/dev/null",
	}
	if k == why {
		env = append(env, "CLAUDE_CODE_DISABLE_ATTACHMENTS=1")
	}
	for _, k := range []string{"HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		} else if k == "LANG" {
			env = append(env, "LANG=en_US.UTF-8") // an app started from Finder has none
		}
	}
	return env
}

// process is a running Claude Code.
type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	exited chan struct{} // closed by reap
}

// spawn is the only place in the app that starts Claude Code (gitlist starts
// git, lsp/spawn.go the language servers). It puts on every option and the
// whole environment itself; a caller can neither add nor leave out any.
//
// The program gets a process group of its own, so that kill ends it together
// with everything it started.
func spawn(l launch, stderr io.Writer) (*process, error) {
	args, err := options(l)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(l.bin, args...)
	switch l.kind {
	case askVersion:
		cmd.Dir = "/"
	case why:
		if cmd.Dir, err = desk(l.data); err != nil {
			return nil, err
		}
	default:
		cmd.Dir = l.root
	}
	cmd.Env = environment(l.kind, l.path)
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &process{cmd: cmd, stdin: stdin, stdout: stdout, exited: make(chan struct{})}, nil
}

// reap waits for the end. Whoever reads stdout calls it, once, after the last byte.
func (p *process) reap() {
	p.cmd.Wait()
	close(p.exited)
}

// kill ends the whole process group. Closing the input is not enough: Claude
// Code finishes the answer it is giving first.
func (p *process) kill() {
	pid := p.cmd.Process.Pid
	p.stdin.Close()
	syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-p.exited:
	case <-time.After(time.Second):
	}
	syscall.Kill(-pid, syscall.SIGKILL) // also for children that outlived it
	select {
	case <-p.exited:
	case <-time.After(2 * time.Second):
	}
}

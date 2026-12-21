package lsp

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/trust"
)

// ErrNotTrusted is returned when a language server would be started for a
// folder the user has not trusted.
var ErrNotTrusted = errors.New("lsp: folder is not trusted")

// process is a running language server.
type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	exited chan struct{}
}

// spawn is the only place in the app that starts a language server (as
// gitlist is the only place that runs git). It refuses unless the trust store
// holds a record for root, checked right here, immediately before the
// process starts; no caller can pass its own idea of trust.
//
// The server runs in root with exactly env (nothing inherited implicitly), in
// its own process group so that stop can end it together with everything it
// started (cargo, rustc, build scripts, proc-macro servers). If the app dies
// without stopping it, the server's stdin reaches end of file and LSP servers
// exit on that.
func spawn(store *trust.Store, root, command string, args, env []string, stderr io.Writer) (*process, error) {
	if store == nil || !store.Trusted(root) {
		return nil, ErrNotTrusted
	}
	cmd := exec.Command(command, args...)
	cmd.Dir = root
	cmd.Env = env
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
	p := &process{cmd: cmd, stdin: stdin, stdout: stdout, exited: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.exited)
	}()
	return p, nil
}

// kill ends the server's whole process group: first politely, then for sure.
func (p *process) kill(grace time.Duration) {
	pid := p.cmd.Process.Pid
	p.stdin.Close()
	select {
	case <-p.exited:
	case <-time.After(grace):
		syscall.Kill(-pid, syscall.SIGTERM)
		select {
		case <-p.exited:
		case <-time.After(time.Second):
		}
	}
	// Children that outlived the server (a build script, cargo) are in the
	// same group.
	syscall.Kill(-pid, syscall.SIGKILL)
}

// baseEnv is the environment every server starts from: the user's locale and
// home, a PATH made only of the folders where the app found the server and its
// tools, and nothing else from the app's environment.
func baseEnv(pathDirs []string) []string {
	env := []string{"PATH=" + strings.Join(pathDirs, ":")}
	for _, k := range []string{"HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE",
		"CARGO_HOME", "RUSTUP_HOME", "RUSTUP_DIST_SERVER", "RUSTUP_UPDATE_ROOT"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

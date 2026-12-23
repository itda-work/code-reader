package lsp

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/itda-work/code-reader/internal/trust"
)

// ErrNotTrusted is returned when a language server or cargo check would be
// started for a folder the user has not trusted.
var ErrNotTrusted = errors.New("lsp: folder is not trusted")

// drainTime is how long what a program wrote may still be read, and a program it
// left behind may hold on to its output, after it has ended.
const drainTime = 2 * time.Second

// process is a running language server or cargo.
type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	exited chan struct{}
}

// spawn starts a language server in the opened folder root; see spawnIn.
func spawn(store *trust.Store, root, command string, args, env []string, stderr io.Writer) (*process, error) {
	return spawnIn(store, root, root, command, args, env, stderr)
}

// spawnIn is the only place in the app that starts a language server or cargo
// check (as gitlist is the only place that runs git). It refuses unless the
// trust store holds a record for root, checked right here, immediately before
// the process starts; no caller can pass its own idea of trust.
//
// The program runs in dir, which is root or a folder in it, with exactly env
// (nothing inherited implicitly), in its own process group so that stop can end
// it together with everything it started (cargo, rustc, build scripts,
// proc-macro servers). If the app dies without stopping it, a language server's
// stdin reaches end of file and it exits on that. cargo does not read its stdin:
// it ends when it next writes to the closed stdout, at the latest when it is done.
func spawnIn(store *trust.Store, root, dir, command string, args, env []string, stderr io.Writer) (*process, error) {
	if store == nil || !store.Trusted(root) {
		return nil, ErrNotTrusted
	}
	if !under(resolve(dir), resolve(root)) {
		return nil, errors.New("lsp: not in the opened folder: " + filepath.Base(dir))
	}
	cmd := exec.Command(command, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = drainTime
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// Not StdoutPipe: Wait closes that as soon as the program has ended, and
	// the last lines, which say how cargo check went, could be lost.
	stdout, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = w
	err = cmd.Start()
	w.Close()
	if err != nil {
		stdout.Close()
		return nil, err
	}
	p := &process{cmd: cmd, stdin: stdin, stdout: stdout, exited: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.exited)
		time.Sleep(drainTime)
		stdout.Close()
	}()
	return p, nil
}

// yield lets every other program go first: a check nobody waits for must not
// make the machine slow.
func (p *process) yield() { syscall.Setpriority(syscall.PRIO_PGRP, p.cmd.Process.Pid, 10) }

// kill ends the whole process group: first politely, then for sure.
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

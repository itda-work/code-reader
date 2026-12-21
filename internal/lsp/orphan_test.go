package lsp

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
)

func init() {
	// "fake-app <root> <data>": an app that starts both servers, prints their
	// process groups and waits to be killed.
	if len(os.Args) >= 4 && os.Args[1] == "fake-app" {
		r, err := repo.Open(os.Args[2])
		if err != nil {
			fmt.Println("error", err)
			os.Exit(1)
		}
		ts := trust.NewStore(os.Args[3])
		m := NewManager(Options{Repo: r, Trust: ts, CacheDir: filepath.Join(os.Args[3], "cache")})
		m.Viewed("src/lib.rs")
		m.Viewed("pkg/use.py")
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		for _, l := range []Lang{Rust, Python} {
			m.WaitSettled(ctx, l)
			s := m.Servers()[l]
			s.mu.Lock()
			pid := 0
			if s.proc != nil {
				pid = s.proc.cmd.Process.Pid
			}
			s.mu.Unlock()
			fmt.Println("pgid", pid)
		}
		fmt.Println("ready")
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
}

func groupMembers(pgid int) []string {
	out, _ := exec.Command("ps", "-axo", "pgid=,pid=,comm=").Output()
	var m []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == strconv.Itoa(pgid) {
			m = append(m, strings.Join(f[1:], " "))
		}
	}
	return m
}

// Test 1 (connection): when the app dies without stopping its servers
// (SIGKILL), the servers and what they started do not stay behind.
func TestServersDieWithApp(t *testing.T) {
	needServer(t, Rust)
	needServer(t, Python)
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	files := rustFixture(filepath.Join(base, "canary.txt"))
	for k, v := range pythonFixture() {
		files[k] = v
	}
	writeFiles(t, root, files)
	data := filepath.Join(base, "data")
	real, _ := filepath.EvalSymlinks(root)
	trust.NewStore(data).Set(real, true)

	cmd := exec.Command(os.Args[0], "fake-app", root, data)
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	sc := bufio.NewScanner(stdout)
	var groups []int
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "pgid ") {
			n, _ := strconv.Atoi(strings.TrimPrefix(line, "pgid "))
			groups = append(groups, n)
		}
		if line == "ready" {
			break
		}
	}
	if len(groups) != 2 || groups[0] == 0 || groups[1] == 0 {
		t.Fatalf("server groups: %v", groups)
	}
	for _, g := range groups {
		t.Logf("before: group %d: %v", g, groupMembers(g))
		if len(groupMembers(g)) == 0 {
			t.Fatalf("control: group %d has no process before the kill", g)
		}
	}
	cmd.Process.Signal(syscall.SIGKILL)
	cmd.Wait()
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		left := 0
		for _, g := range groups {
			left += len(groupMembers(g))
		}
		if left == 0 {
			t.Logf("all server processes gone %v after the app was killed", 10*time.Second-time.Until(end))
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, g := range groups {
		if m := groupMembers(g); len(m) > 0 {
			t.Errorf("left behind in group %d: %v", g, m)
			syscall.Kill(-g, syscall.SIGKILL)
		}
	}
}

package lsp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// treeHash is everything in a folder, .git included: names, modes and contents.
func treeHash(t testing.TB, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(h, "%s %v %d\n", rel, i.Mode(), i.ModTime().UnixNano())
		if d.Type().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h.Write(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func gitInit(t testing.TB, root string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

type proc struct{ pid, ppid, pgid, comm string }

func procs() []proc {
	out, _ := exec.Command("ps", "-axo", "pid=,ppid=,pgid=,command=").Output()
	var ps []proc
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) >= 4 {
			ps = append(ps, proc{f[0], f[1], f[2], strings.Join(f[3:], " ")})
		}
	}
	return ps
}

// below lists the processes under pid that are not in its group.
func below(pid int) (all, outOfGroup []string) {
	ps := procs()
	in := map[string]bool{strconv.Itoa(pid): true}
	for more := true; more; {
		more = false
		for _, p := range ps {
			if in[p.ppid] && !in[p.pid] {
				in[p.pid], more = true, true
				all = append(all, p.comm)
				if p.pgid != strconv.Itoa(pid) {
					outOfGroup = append(outOfGroup, p.comm)
				}
			}
		}
	}
	return all, outOfGroup
}

func (f *fixture) pid(l Lang) int {
	s := f.m.Servers()[l]
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc == nil {
		return 0
	}
	return s.proc.cmd.Process.Pid
}

// sockets lists the network connections of the processes in a group (TCP and
// UDP; not the sockets between processes of this machine).
func sockets(pgid int) []string {
	out, _ := exec.Command("lsof", "-nP", "-a", "-i", "-g", strconv.Itoa(pgid)).Output()
	ls := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(ls) < 2 {
		return nil
	}
	return ls[1:]
}

// The way sockets are looked for finds one that is there.
func TestSocketsControl(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	pgid, _ := strconv.Atoi(strings.TrimSpace(func() string {
		out, _ := exec.Command("ps", "-o", "pgid=", "-p", strconv.Itoa(os.Getpid())).Output()
		return string(out)
	}()))
	if s := sockets(pgid); !slices.ContainsFunc(s, func(l string) bool { return strings.Contains(l, ln.Addr().String()) }) {
		t.Errorf("the listening socket was not found: %q", s)
	}
}

// comesAndGoes: before trust no process is started, with it the answers come
// with no network connection, afterwards no process is left and the folder with
// its .git is as it was. f is a folder of the same files, trusted.
func comesAndGoes(t *testing.T, l Lang, files map[string]string, rel string, f *fixture) {
	ctx := context.Background()
	no := newFixtureWith(t, files, false, func(o *Options) { o.Finder = &f.m.finder })
	no.m.Viewed(rel)
	if a := no.m.Definition(ctx, rel, Position{Line: 1}); a.State != AnswerUnavailable || a.Server.State != StateUntrusted || no.m.Servers()[l] != nil {
		t.Errorf("before trust: %+v, a server %v", a, no.m.Servers()[l] != nil)
	}
	gitInit(t, f.root)
	before := treeHash(t, f.root)
	f.m.Viewed(rel)
	f.settle(t, l, time.Minute)
	pid := f.pid(l)
	if pid == 0 {
		t.Fatal("no process of the server")
	}
	o := f.m.Outline(ctx, rel)
	for _, s := range o.Symbols {
		f.m.References(ctx, rel, s.Location.Start)
		f.m.Implementation(ctx, rel, s.Location.Start)
		f.m.Definition(ctx, rel, s.Location.Start)
	}
	f.m.Symbols(ctx, l, "a")
	f.m.Semantic(ctx, rel)
	time.Sleep(1500 * time.Millisecond) // what is only started after a while
	all, out := below(pid)
	t.Logf("%d symbols; processes under the server: %q; out of its group: %q", len(o.Symbols), all, out)
	if len(o.Symbols) == 0 || len(out) != 0 {
		t.Errorf("%d symbols; processes that the app could not stop: %q", len(o.Symbols), out)
	}
	if s := sockets(pid); len(s) != 0 {
		t.Errorf("network connections: %q", s)
	}
	f.m.Close()
	waitFor(t, 10*time.Second, "the server's processes to end", func() bool { return len(groupMembers(pid)) == 0 })
	if after := treeHash(t, f.root); after != before {
		t.Errorf("the folder or its .git changed")
	}
}

// servers makes the setting languageServers from pairs of language and command.
func servers(pairs ...string) map[string]settings.LanguageServer {
	m := map[string]settings.LanguageServer{}
	for i := 0; i < len(pairs); i += 2 {
		m[pairs[i]] = settings.LanguageServer{Command: pairs[i+1]}
	}
	return m
}

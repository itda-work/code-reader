package core

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
)

type anyEvent struct{}

func (anyEvent) Emit(string, any) {}

// Opening another folder and closing the app both end Claude Code, in the
// middle of an answer, together with a child that ignores everything.
func TestChatEndsWithTheFolder(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(base, "bin")
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "claude"), "../../tools/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("building fakeclaude: %v\n%s", err, out)
	}
	script, _ := json.Marshal(map[string]any{"deaf": true, "child": true,
		"answers": []any{map[string]any{"every": 20, "steps": []any{map[string]any{"text": strings.Repeat("a", 4000)}}}}})

	for name, end := range map[string]func(t *testing.T, c *Core, other string){
		"another folder": func(t *testing.T, c *Core, other string) {
			if _, err := pickAndOpen(t, c, other); err != nil {
				t.Fatal(err)
			}
		},
		"the app": func(t *testing.T, c *Core, other string) { c.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			os.Remove(filepath.Join(bin, "starts.jsonl"))
			os.Remove(filepath.Join(bin, "count"))
			if err := os.WriteFile(filepath.Join(bin, "fake.json"), script, 0o600); err != nil {
				t.Fatal(err)
			}
			one, other := t.TempDir(), t.TempDir()
			c := New(Options{DataDir: t.TempDir(), Args: []string{one}, FontCandidates: []fonts.Candidate{}, Finder: &lsp.Finder{PathEnv: bin, Only: true}})
			c.SetEmitter(anyEvent{})
			defer c.Close()
			if _, err := c.OpenRepo(one); err != nil {
				t.Fatal(err)
			}
			if _, err := c.ChatAsk(chat.Question{Text: "a"}); err != nil {
				t.Fatal(err)
			}
			// the control: the program and its child are there, and it is answering
			pid := 0
			for stop := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				pid = sessionPid(filepath.Join(bin, "starts.jsonl"))
				_, err := os.Stat(filepath.Join(bin, "count"))
				if pid != 0 && err == nil && len(inGroup(pid)) == 2 {
					break
				}
				if time.Now().After(stop) {
					t.Fatalf("control: pid %d, group %v", pid, inGroup(pid))
				}
			}
			if st, err := c.ChatState(); err != nil || st.Turn == 0 {
				t.Fatalf("control: not answering: %+v %v", st, err)
			}
			end(t, c, other)
			if left := inGroup(pid); len(left) != 0 {
				t.Errorf("left: %v", left)
			}
		})
	}
}

// sessionPid is the program started for a conversation (not for --version).
func sessionPid(file string) int {
	b, _ := os.ReadFile(file)
	for line := range strings.Lines(string(b)) {
		var s struct {
			Args []string `json:"args"`
			Pid  int      `json:"pid"`
		}
		if json.Unmarshal([]byte(line), &s) == nil && len(s.Args) > 1 {
			return s.Pid
		}
	}
	return 0
}

func inGroup(pgid int) []string {
	out, _ := exec.Command("ps", "-axo", "pgid=,pid=,stat=,command=").Output()
	var m []string
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) > 3 && f[0] == strconv.Itoa(pgid) && !strings.ContainsAny(f[2], "ZE") { // dead, or killed and on its way out
			m = append(m, strings.Join(f[1:], " "))
		}
	}
	return m
}

package core

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/lsp"
)

// ends collects the last events of answers.
type ends struct {
	mu    sync.Mutex
	turns map[int]chat.Event
}

func (e *ends) Emit(name string, data any) {
	if c, ok := data.(chat.Event); ok && c.Kind == chat.KindEnd {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.turns[c.Turn] = c
	}
}

func (e *ends) of(turn int) (chat.Event, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.turns[turn]
	return c, ok
}

// factsCore is a core with the made-up Claude Code and the given programs of this
// machine, nothing else.
func factsCore(t *testing.T, programs ...string) (c *Core, base, bin string, e *ends) {
	t.Helper()
	base = realTemp(t)
	bin = filepath.Join(base, "bin")
	home := filepath.Join(base, "home")
	write(t, home, map[string]string{".keep": ""}, 0o644)
	write(t, bin, map[string]string{".keep": ""}, 0o644)
	for _, p := range programs {
		if err := os.Symlink(lookTool(t, p), filepath.Join(bin, p)); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "claude"), "../../tools/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("building fakeclaude: %v\n%s", err, out)
	}
	t.Setenv("HOME", home)
	t.Setenv("CARGO_HOME", filepath.Join(home, "cargo"))
	e = &ends{turns: map[int]chat.Event{}}
	c = New(Options{Name: "reader", DataDir: filepath.Join(base, "data"), FontCandidates: []fonts.Candidate{},
		Finder: &lsp.Finder{PathEnv: bin, Only: true}, ConfirmTrust: func(q TrustQuestion) (string, error) { return q.Yes, nil }})
	c.SetEmitter(e)
	t.Cleanup(c.Close)
	return c, base, bin, e
}

func open(t *testing.T, c *Core, dir string, files map[string]string, trusted bool) {
	t.Helper()
	write(t, dir, files, 0o644)
	if _, err := pickAndOpen(t, c, dir); err != nil {
		t.Fatal(err)
	}
	if trusted {
		if _, err := c.SetTrust(true); err != nil {
			t.Fatal(err)
		}
	}
}

type use = map[string]any

func lookup(what, path string, line int, name string) use {
	return use{"tool": "mcp__reader__lookup", "input": use{"what": what, "path": path, "line": line, "name": name}}
}

// sent asks one question in which Claude Code makes the calls, and gives all the
// app wrote to it for them: what would go to the model.
func sent(t *testing.T, c *Core, bin string, e *ends, calls ...use) string {
	t.Helper()
	before, _ := os.ReadFile(filepath.Join(bin, "asked.jsonl"))
	os.Remove(filepath.Join(bin, "count"))
	b, _ := json.Marshal(use{"answers": []any{use{"steps": calls}}})
	if err := os.WriteFile(filepath.Join(bin, "fake.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := c.ChatAsk(chat.Question{Text: "?"})
	if err != nil {
		t.Fatal(err)
	}
	for stop := time.Now().Add(60 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if end, ok := e.of(a.Turn); ok {
			if end.Problem != nil {
				t.Fatalf("%+v", end.Problem)
			}
			break
		}
		if time.Now().After(stop) {
			t.Fatal("no end")
		}
	}
	after, _ := os.ReadFile(filepath.Join(bin, "asked.jsonl"))
	var out []string
	for line := range strings.Lines(string(after[len(before):])) {
		var m struct {
			Response struct {
				Response struct {
					MCP struct {
						Result struct {
							Content []struct{ Text string }
						} `json:"result"`
					} `json:"mcp_response"`
				} `json:"response"`
			} `json:"response"`
		}
		json.Unmarshal([]byte(line), &m)
		for _, x := range m.Response.Response.MCP.Result.Content {
			out = append(out, x.Text)
		}
	}
	return strings.Join(out, "\n\n")
}

// ready looks at a file as the screen does, and waits for its server.
func ready(t *testing.T, c *Core, path string, l lsp.Lang) lsp.Status {
	t.Helper()
	if err := c.WatchFile(path, ""); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return c.manager().WaitSettled(ctx, l)
}

func has(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: lacks %q:\n%s", what, w, text)
		}
	}
}

func hasNot(t *testing.T, what, text string, never ...string) {
	t.Helper()
	for _, w := range never {
		if strings.Contains(text, w) {
			t.Errorf("%s: has %q:\n%s", what, w, text)
		}
	}
}

// Test 3: ty points into credentials.py. The control is the same code with
// another name for the file.
func TestFactsOfSecretFile(t *testing.T) {
	c, base, bin, e := factsCore(t, "ty")
	project := func(mod string) map[string]string {
		return map[string]string{"pyproject.toml": "[project]\nname = \"x\"\nversion = \"0.1.0\"\n",
			mod + ".py": "API_KEY = \"MARK1\"\n\n\ndef token() -> str:\n    return use(\"MARK2\")\n\n\ndef use(k) -> str:\n    return k\n",
			"app.py":    "from " + mod + " import API_KEY, token, use\n\nKEY = API_KEY\n\n\ndef go() -> str:\n    return token() + use(KEY)\n"}
	}
	calls := []use{lookup("definition", "app.py", 3, "API_KEY"), lookup("references", "app.py", 7, "use"), lookup("callers", "app.py", 7, "use"), lookup("callees", "app.py", 6, "go")}
	for mod, secret := range map[string]bool{"credentials": true, "ordinary": false} {
		open(t, c, filepath.Join(base, mod), project(mod), true)
		ready(t, c, "app.py", lsp.Python)
		at := strings.Index("KEY = API_KEY", "API_KEY")
		if a, err := c.Definition("app.py", 3, at); err != nil || len(a.Items) != 1 || !strings.Contains(a.Items[0].Preview, "MARK1") {
			t.Fatalf("control: the server's own answer has not the line: %+v %v", a, err)
		}
		got := sent(t, c, bin, e, calls...)
		t.Logf("%s:\n%s", mod, got)
		if secret {
			hasNot(t, mod, got, "MARK", "credentials", "(token)", "def ")
			has(t, mod, got, "1 places in closed files were left out.", "app.py:7 (go): return token() + use(KEY)")
		} else {
			has(t, mod, got, `ordinary.py:1: API_KEY = "MARK1"`, `ordinary.py:5 (token): return use("MARK2")`, "ordinary.py:4 (token): def token() -> str:")
		}
	}
}

// Test 4: a library is named, and no more.
func TestFactsOutside(t *testing.T) {
	c, base, bin, e := factsCore(t, "ty")
	other := filepath.Join(base, "other")
	write(t, other, map[string]string{"dep.py": "def far(x):  # MARKDEP\n    return x\n"}, 0o644)
	open(t, c, filepath.Join(base, "tea"), map[string]string{
		"pyproject.toml": "[project]\nname = \"tea\"\nversion = \"0.1.0\"\n\n[tool.ty.environment]\nextra-paths = [\"../other\"]\n",
		"a.py":           "import json\nimport dep\n\n\ndef go():\n    return json.dumps(1), dep.far(2)\n"}, true)
	ready(t, c, "a.py", lsp.Python)
	for name, want := range map[string]string{"dumps": "def dumps(", "far": "MARKDEP"} {
		line := "    return json.dumps(1), dep.far(2)"
		a, err := c.Definition("a.py", 6, strings.Index(line, name))
		if err != nil || len(a.Items) == 0 || a.Items[0].Outside == "" {
			t.Fatalf("control %s: %+v %v", name, a, err)
		}
		if name == "dumps" && !strings.Contains(a.Items[0].Preview, want) {
			t.Errorf("control: the server's answer has not the line: %+v", a.Items[0])
		}
	}
	got := sent(t, c, bin, e, lookup("definition", "a.py", 6, "dumps"), lookup("definition", "a.py", 6, "far"), lookup("callees", "a.py", 5, "go"))
	t.Logf("\n%s", got)
	has(t, "outside", got, "Python 타입 선언 (typeshed), outside the opened folder", "a place: outside the opened folder", "far: outside the opened folder")
	hasNot(t, "outside", got, "def dumps", "MARKDEP", "other", "dep.py", base, ".pyi", "/")
}

// A language server that tells paths of this machine: in an error, or with its
// last words. (python3 speaks just enough of the protocol.)
const talker = `#!/usr/bin/python3
import json, sys
def read():
    n = 0
    while True:
        l = sys.stdin.buffer.readline()
        if not l: sys.exit()
        if l.strip() == b"": return json.loads(sys.stdin.buffer.read(n))
        if l.lower().startswith(b"content-length:"): n = int(l.split(b":")[1])
def say(v):
    b = json.dumps(v).encode()
    sys.stdout.buffer.write(b"Content-Length: %d\r\n\r\n" % len(b) + b); sys.stdout.buffer.flush()
if "MODE" == "dies":
    sys.stderr.write("panic at /Users/somebody/src/MARKDIED.go\n"); sys.exit(2)
while True:
    m = read()
    if m.get("method") == "initialize":
        say({"jsonrpc": "2.0", "id": m["id"], "result": {"capabilities": {"definitionProvider": True, "referencesProvider": True, "callHierarchyProvider": True}}})
    elif "id" in m and "method" in m:
        say({"jsonrpc": "2.0", "id": m["id"], "error": {"code": -32603, "message": "cannot read /Users/somebody/MARKERROR"}})
`

func TestFactsKeepReasons(t *testing.T) {
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		t.Skip("no /usr/bin/python3")
	}
	for mode, mark := range map[string]string{"dies": "MARKDIED", "error": "MARKERROR"} {
		t.Run(mode, func(t *testing.T) {
			c, base, bin, e := factsCore(t)
			write(t, base, map[string]string{"talker": strings.ReplaceAll(talker, "MODE", mode)}, 0o755)
			conf, _ := json.Marshal(use{"version": 1, "languageServers": use{"python": use{"command": filepath.Join(base, "talker"), "args": []string{}}}})
			write(t, filepath.Join(base, "data"), map[string]string{"settings.json": string(conf)}, 0o600)
			open(t, c, filepath.Join(base, "repo"), map[string]string{"a.py": "def go():\n    return go()\n"}, true)
			if err := c.WatchFile("a.py", ""); err != nil {
				t.Fatal(err)
			}
			said := func() string { return c.manager().Status(lsp.Python).Message }
			if mode == "error" {
				said = func() string { a, _ := c.Definition("a.py", 1, 4); return a.Reason }
			}
			for stop := time.Now().Add(10 * time.Second); !strings.Contains(said(), mark); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(stop) {
					t.Fatalf("control: the app itself is not told: %q", said())
				}
			}
			t0 := time.Now()
			got := sent(t, c, bin, e, lookup("definition", "a.py", 1, "go"), lookup("references", "a.py", 1, "go"), lookup("callers", "a.py", 1, "go"))
			t.Logf("\n%s", got)
			has(t, mode, got, "definition of go", "callers of go")
			if d := time.Since(t0); d > 10*time.Second {
				t.Errorf("took %v", d)
			}
			hasNot(t, mode, got, "MARK", "somebody", "/Users", "panic", "this is what it found")
		})
	}
}

// Test 5: a question of Claude Code starts no server, and so runs no build.rs.
func TestFactsStartNothing(t *testing.T) {
	c, base, bin, e := factsCore(t, "rust-analyzer", "cargo", "rustc")
	canary := filepath.Join(base, "canary.txt")
	dir := filepath.Join(base, "crate")
	canaryRepo(t, dir, canary)
	open(t, c, dir, map[string]string{"src/more.rs": "pub fn more() {}\n"}, false)
	call := lookup("definition", "src/more.rs", 1, "more")
	show := use{"tool": "mcp__reader__show", "input": use{"path": "src/more.rs", "from": 1}}
	got := sent(t, c, bin, e, call, show)
	has(t, "untrusted", got, "not trusted this folder", "Line 1 is: pub fn more() {}")
	if _, err := c.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	got = sent(t, c, bin, e, call, lookup("references", "src/more.rs", 1, "more"), lookup("implementations", "src/more.rs", 1, "more"), lookup("callers", "src/more.rs", 1, "more"), lookup("callees", "src/more.rs", 1, "more"))
	if strings.Count(got, "no language server is running") != 5 {
		t.Errorf("trusted, nothing opened:\n%s", got)
	}
	time.Sleep(500 * time.Millisecond)
	if r := c.manager().Running(); len(r) != 0 || len(canaries(canary)) != 0 {
		t.Errorf("started %v, ran %v", r, canaries(canary))
	}
	// control: the file on the screen starts it, and build.rs runs
	ready(t, c, "src/more.rs", lsp.Rust)
	for stop := time.Now().Add(60 * time.Second); len(canaries(canary)) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(stop) {
			t.Fatal("control: build.rs did not run")
		}
	}
}

// Test 6: a manifest that cannot be read. The servers call their empty answers
// complete; what Claude Code gets does not.
func TestFactsOfBrokenProject(t *testing.T) {
	for _, p := range []struct {
		name, file string
		lang       lsp.Lang
		programs   []string
		files      map[string]string
	}{
		{"Cargo.toml", "src/lib.rs", lsp.Rust, []string{"rust-analyzer", "cargo", "rustc"},
			map[string]string{"Cargo.toml": "[package]\nname = \"demo\" oops\n", "src/lib.rs": "pub fn alpha() -> u32 { beta() }\npub fn beta() -> u32 { 1 }\n"}},
		{"go.mod", "a.go", lsp.Go, []string{"gopls", "go"},
			map[string]string{"go.mod": "module example.test/mine\n\ngo 1.26\n\noops MARKMOD\n", "a.go": "package mine; func alpha() int { return beta() }\nfunc beta() int { return 1 }\n"}},
	} {
		t.Run(p.name, func(t *testing.T) {
			c, base, bin, e := factsCore(t, p.programs...)
			open(t, c, filepath.Join(base, "repo"), p.files, true)
			ready(t, c, p.file, p.lang)
			a, _ := c.manager().Calls(context.Background(), p.file, lsp.Position{Line: 2, Col: strings.Index(strings.Split(p.files[p.file], "\n")[1], "beta")}, "", lsp.SideIn), 0
			t.Logf("the app's own answer: %s, %d callers", a.State, len(a.Edges))
			got := sent(t, c, bin, e, lookup("callers", p.file, 2, "beta"), lookup("references", p.file, 2, "beta"), lookup("definition", p.file, 1, "beta"))
			t.Logf("\n%s", got)
			hasNot(t, p.name, got, "this is what it found", "MARKMOD", base)
			if strings.Count(got, "not evidence that there is nothing") < 1 {
				t.Errorf("does not say that nothing is no evidence")
			}
		})
	}
}

// A dependency that is not on this machine: the callees of a function are short
// of it, which the app knows. And the answer for a function outside the folder,
// whose uses are not asked for.
func TestFactsKnownToBeShort(t *testing.T) {
	const lib = "use std::collections::VecDeque;\npub fn near() {}\npub fn go() {\n    near();\n    absent_crate::far();\n}\npub fn fresh() -> VecDeque<u8> { VecDeque::new() }\n"
	for _, whole := range []bool{true, false} {
		c, base, bin, e := factsCore(t, "rust-analyzer", "cargo", "rustc")
		toml, src := "[package]\nname = \"demo\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", lib
		files := map[string]string{}
		if whole {
			files["Cargo.lock"] = "version = 4\n\n[[package]]\nname = \"demo\"\nversion = \"0.1.0\"\n"
			src = strings.Replace(lib, "    absent_crate::far();\n", "    near();\n", 1)
		} else {
			toml += "\n[dependencies]\nabsent-crate = \"1\"\n"
		}
		files["Cargo.toml"], files["src/lib.rs"] = toml, src
		open(t, c, filepath.Join(base, "crate"), files, true)
		ready(t, c, "src/lib.rs", lsp.Rust)
		got := sent(t, c, bin, e, lookup("callees", "src/lib.rs", 3, "go"))
		t.Logf("whole=%v\n%s", whole, got)
		has(t, "callees", got, "The function this is about: src/lib.rs:3 (go)", "src/lib.rs:2 (near): pub fn near() {}", "names that could not be resolved")
		if strings.Contains(got, "this is what it found") != whole || strings.Contains(got, "Places may be missing") == whole {
			t.Errorf("whole=%v:\n%s", whole, got)
		}
		if whole {
			got = sent(t, c, bin, e, lookup("callers", "src/lib.rs", 7, "new"))
			t.Logf("\n%s", got)
			has(t, "outside", got, "The function this is about: new: in ", "Places may be missing", "src/lib.rs:7 (fresh)")
			hasNot(t, "outside", got, "this is what it found", "vec_deque")
		}
	}
}

// The server gives two functions for one call.
func TestFactsOfTwoFunctions(t *testing.T) {
	c, base, bin, e := factsCore(t, "ty")
	open(t, c, filepath.Join(base, "zoo"), map[string]string{"pyproject.toml": "[project]\nname = \"zoo\"\nversion = \"0.1.0\"\n",
		"zoo.py": "class Cat:\n    def cry(self) -> int: return 1\nclass Robot:\n    def cry(self) -> int: return 2\ndef either(x: Cat | Robot) -> int: return x.cry()\ndef one() -> int: return Cat().cry()\n"}, true)
	ready(t, c, "zoo.py", lsp.Python)
	got := sent(t, c, bin, e, lookup("callers", "zoo.py", 5, "cry"))
	t.Logf("\n%s", got)
	has(t, "two", got, "The function this is about: zoo.py:", "can mean 2 functions", "Places may be missing")
	got = sent(t, c, bin, e, lookup("callers", "zoo.py", 2, "cry"))
	has(t, "control", got, "The function this is about: zoo.py:2 (cry)")
	hasNot(t, "control", got, "can mean")
}

// A question right after a file was written: the place and the text of its line
// are of the same file. Without the look at the disk the line was that of before.
func TestFactsAfterAChange(t *testing.T) {
	c, base, bin, e := factsCore(t, "rust-analyzer", "cargo", "rustc")
	dir := filepath.Join(base, "crate")
	body := "fn a() {}\nfn b() {}\nfn go() {\n    crate::beta();\n}\n"
	open(t, c, dir, map[string]string{"Cargo.toml": "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n", "src/lib.rs": "pub fn beta() {}\nmod u;\n", "src/u.rs": body}, true)
	ready(t, c, "src/lib.rs", lsp.Rust)
	for stop := time.Now().Add(10 * time.Second); c.manager().TreeStats().Files == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(stop) {
			t.Fatal("the folder is not followed")
		}
	}
	add := ""
	for i := range 4 {
		add += "fn x" + strings.Repeat("y", i) + "() {}\nfn z" + strings.Repeat("y", i) + "() {}\n"
		write(t, dir, map[string]string{"src/u.rs": add + body}, 0o644)
		got := sent(t, c, bin, e, lookup("callers", "src/lib.rs", 1, "beta"), lookup("references", "src/lib.rs", 1, "beta"))
		at := "src/u.rs:" + strconv.Itoa(6+2*i)
		has(t, "after a change", got, at+" (go): crate::beta();", at+": crate::beta();")
	}
}

// Test 2: another folder is opened while Claude Code asks about the first. The
// two have a file of the same name; nothing of the second goes to the first
// conversation.
func TestFactsStayWithTheFolder(t *testing.T) {
	c, base, bin, e := factsCore(t, "ty")
	files := func(mark string) map[string]string {
		return map[string]string{"pyproject.toml": "[project]\nname = \"x\"\nversion = \"0.1.0\"\n", "a.py": "def go():  # " + mark + "\n    return go()\n"}
	}
	one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
	open(t, c, two, files("MARKTWO"), true)
	open(t, c, one, files("MARKONE"), true)
	ready(t, c, "a.py", lsp.Python)
	has(t, "control", sent(t, c, bin, e, lookup("definition", "a.py", 2, "go")), "MARKONE")

	// it asks and asks while the folder changes
	var calls []any
	for range 55 {
		calls = append(calls, lookup("definition", "a.py", 2, "go"))
	}
	b, _ := json.Marshal(use{"answers": []any{use{"every": 5, "steps": calls}}})
	os.WriteFile(filepath.Join(bin, "fake.json"), b, 0o600)
	os.Remove(filepath.Join(bin, "count"))
	from, _ := os.ReadFile(filepath.Join(bin, "asked.jsonl"))
	if _, err := c.ChatAsk(chat.Question{Text: "?"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	// the core as OpenRepo has it for a moment: the next folder is current, the
	// conversation about this one not ended
	c.mu.Lock()
	first := c.chat
	c.mu.Unlock()
	if _, err := c.OpenRepo(two); err != nil {
		t.Fatal(err)
	}
	if err := c.WatchFile("a.py", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Ask(chat.Question{Text: "?"}); err != chat.ErrClosed {
		t.Errorf("the first conversation: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(bin, "asked.jsonl"))
	got := string(after[len(from):])
	has(t, "control: asked while it changed", got, "MARKONE")
	hasNot(t, "the first conversation", got, "MARKTWO")

	// the finder itself, whatever is current: made for one, it answers for one
	ready(t, c, "a.py", lsp.Python)
	m := c.manager()
	if f := facts(m)(context.Background(), chat.Fact{What: chat.Definition, Path: "a.py", Line: 2, Col: 11}); f.State != chat.FactsComplete || len(f.Places) != 1 {
		t.Errorf("control: %+v", f)
	}
	if _, err := c.OpenRepo(one); err != nil {
		t.Fatal(err)
	}
	ready(t, c, "a.py", lsp.Python)
	if f := facts(m)(context.Background(), chat.Fact{What: chat.Definition, Path: "a.py", Line: 2, Col: 11}); f.State != chat.FactsNone || len(f.Places) != 0 {
		t.Errorf("the finder of a folder that was left answers: %+v", f)
	}
}

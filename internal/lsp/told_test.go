package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// The fake server in mode "told" answers what a test puts beside its log
// (say). It has every ability, and is ready when the test says so.
type toldScript struct {
	Answers map[string]any
	Busy    bool   // loads its project until this is false
	Wait    string // an answer waits until this file is there
}

func toldServer(logPath string) {
	logf, _ := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	defer logf.Close()
	r := bufio.NewReader(os.Stdin)
	send := func(v map[string]any) {
		v["jsonrpc"] = "2.0"
		b, _ := json.Marshal(v)
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	for {
		msg, err := readMessage(r)
		if err != nil {
			return
		}
		var sc toldScript
		b, _ := os.ReadFile(logPath + ".json")
		json.Unmarshal(b, &sc)
		ready := func() {
			send(map[string]any{"method": "experimental/serverStatus", "params": map[string]any{"health": "ok", "quiescent": !sc.Busy}})
		}
		fmt.Fprintln(logf, msg.Method+" "+string(msg.Params))
		switch msg.Method {
		case "initialize":
			can := map[string]any{"inlayHintProvider": map[string]any{}, "semanticTokensProvider": map[string]any{"full": true,
				"legend": map[string]any{"tokenTypes": []string{"function"}, "tokenModifiers": []string{"declaration"}}}}
			for _, k := range []string{"definition", "references", "implementation", "documentSymbol", "workspaceSymbol", "callHierarchy", "typeHierarchy", "hover", "documentHighlight"} {
				can[k+"Provider"] = true
			}
			send(map[string]any{"id": msg.ID, "result": map[string]any{"capabilities": can}})
		case "initialized", "test/ready":
			ready()
		case "exit":
			return
		default:
			if msg.ID == nil || msg.Method == "" {
				continue
			}
			for sc.Wait != "" && msg.Method != "shutdown" {
				if _, err := os.Stat(sc.Wait); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			send(map[string]any{"id": msg.ID, "result": sc.Answers[msg.Method]})
		}
	}
}

// toldFixture is a trusted folder of Rust with the fake server, a home with one
// crate in it, and a folder that is no library.
type toldFixture struct {
	*fixture
	log    string
	crate  string // a crate's source file, which can be opened
	secret string // a file outside, which cannot
}

func toldFake(t *testing.T, files map[string]string) *toldFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	const lib = ".cargo/registry/src/index.example-1949cf8c6b5b557f/teapot-1.2.3/src/lib.rs"
	writeFiles(t, home, map[string]string{lib: "//! A made-up crate.\npub fn pour() {}\n"})
	writeFiles(t, base, map[string]string{"other/lib.rs": "pub const SECRET: &str = \"made up\";\n"})
	for k, v := range map[string]string{"HOME": home, "CARGO_HOME": "", "RUSTUP_HOME": ""} {
		t.Setenv(k, v)
	}
	old := Builtin[Rust]
	Builtin[Rust] = []Spec{{Name: "fake-ra", Lang: Rust, Command: filepath.Base(os.Args[0]), Readiness: ReadyQuiescent, Config: noConfig, Sources: rustSources}}
	t.Cleanup(func() { Builtin[Rust] = old })
	log := filepath.Join(base, "fake.log")
	f := newFixtureWith(t, files, true, func(o *Options) {
		o.Servers = map[string]settings.LanguageServer{"rust": {Command: os.Args[0], Args: []string{"fake-lsp", "told", log}}}
	})
	return &toldFixture{f, log, filepath.Join(home, lib), filepath.Join(base, "other/lib.rs")}
}

func (f *toldFixture) say(t testing.TB, sc toldScript) {
	t.Helper()
	b, err := json.Marshal(sc)
	if err == nil {
		err = os.WriteFile(f.log+".json", b, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func toldAt(path string, line, col, end int) map[string]any {
	return map[string]any{"uri": fileURI(path), "range": map[string]any{
		"start": map[string]any{"line": line, "character": col}, "end": map[string]any{"line": line, "character": end}}}
}

// points has the server point at paths outside as the definition of the first
// name in x.rs.
func (f *toldFixture) points(t testing.TB, paths ...string) Answer {
	t.Helper()
	var at []any
	for _, p := range paths {
		at = append(at, toldAt(p, 1, 7, 11))
	}
	f.say(t, toldScript{Answers: map[string]any{"textDocument/definition": at}})
	f.m.Viewed("x.rs")
	f.settle(t, Rust, 10*time.Second)
	return f.m.Definition(context.Background(), "x.rs", Position{Line: 1, Col: 3})
}

// canRead reports whether the door reads a file.
func (f *fixture) canRead(path string) bool {
	got, err := f.m.ReadOutside(path)
	if err != nil && (got.Content != "" || got.Size != 0) {
		panic("a refusal with something in it")
	}
	return err == nil && got.Content != ""
}

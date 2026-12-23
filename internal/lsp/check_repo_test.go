package lsp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/trust"
)

// The opened folder is a member of a larger workspace: only it is checked, by
// the paths of the workspace, and what goes wrong outside is said.
func TestCheckMemberOfLargerWorkspace(t *testing.T) {
	c := newCheck(t, map[string]string{
		"../Cargo.toml":       "[workspace]\nresolver = \"2\"\nmembers = [\"repo\", \"near\", \"other\"]\n",
		"../near/Cargo.toml":  crate("near", ""),
		"../near/src/lib.rs":  "pub mod deep;\n",
		"../near/src/deep.rs": "pub fn n() -> u32 { 1 }\n",
		"../other/Cargo.toml": crate("other", ""), "../other/src/lib.rs": "this member is broken\n", // and no concern of the folder
		"Cargo.toml": crate("mine", "[dependencies]\nnear = { path = \"../near\" }\n"),
		"src/lib.rs": "pub mod sub;\n",
		"src/sub.rs": "pub fn g() -> u32 { near::deep::n() }\n",
	}, "..")
	good := want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}
	c.check(t)
	good.check(t, "src/sub.rs", c.of("src/sub.rs"))

	writeFiles(t, c.root, map[string]string{"src/sub.rs": "pub fn g() -> u32 { \"x\" }\n"})
	c.check(t)
	a := c.of("src/sub.rs")
	want{state: CheckDone, file: CoverPartial, errors: 1, why: inCrate}.check(t, "src/sub.rs", a)
	if a.Items[0].Path != "src/sub.rs" || a.Items[0].Start != (Position{1, 20}) {
		t.Errorf("%+v", a.Items)
	}
	writeFiles(t, c.root, map[string]string{"src/sub.rs": "pub fn g() -> u32 { near::deep::n() }\n"})
	c.check(t)
	good.check(t, "src/sub.rs", c.of("src/sub.rs"))

	// a file outside breaks it: that is not followed on disk, but looked at when asked
	writeFiles(t, c.root, map[string]string{"../near/src/deep.rs": "pub fn n() -> u32 { \"x\" }\n"})
	waitFor(t, 5*time.Second, "the result to be old", func() bool { return c.of("src/sub.rs").Stale })
	waitFor(t, time.Minute, "the next check", func() bool { a := c.of("src/sub.rs"); return a.State != CheckRunning && !a.Stale })
	a = c.of("src/sub.rs")
	want{state: CheckFailed, file: CoverPartial, reason: "near: mismatched types", why: inCrate}.check(t, "src/sub.rs", a)
	if !strings.Contains(a.Reason, "near/src/deep.rs:1)") {
		t.Errorf("it does not say where: %s", a.Reason)
	}
	if f := c.m.FolderProblems(context.Background(), Rust); f.Errors != 0 || f.State != CheckFailed {
		t.Errorf("%s", brief(f))
	}
}

// The opened folder holds several members of a larger workspace: one check has
// them all, and no other member.
func TestCheckSomeMembers(t *testing.T) {
	c := newCheck(t, map[string]string{
		"../Cargo.toml": "[workspace]\nresolver = \"2\"\nmembers = [\"repo/a\", \"repo/b\", \"other\"]\n",
		"a/Cargo.toml":  crate("a", ""), "a/src/lib.rs": "pub fn f() {}\n",
		"b/Cargo.toml": crate("b", ""), "b/src/lib.rs": "pub fn f() -> u32 { \"x\" }\n",
		"../other/Cargo.toml": crate("other", ""), "../other/src/lib.rs": "broken\n",
	}, "..")
	if r := c.check(t); len(r.jobs) != 1 {
		t.Errorf("%d jobs", len(r.jobs))
	}
	want{state: CheckDone, file: CoverChecked, mayBeAllGood: true}.check(t, "a/src/lib.rs", c.of("a/src/lib.rs"))
	want{state: CheckDone, file: CoverPartial, errors: 1, why: inCrate}.check(t, "b/src/lib.rs", c.of("b/src/lib.rs"))
	want{state: CheckDone, file: CoverPartial, errors: 1, why: "crate가 있습니다"}.check(t, "(folder)", c.m.FolderProblems(context.Background(), Rust))
}

// No Cargo.toml in the folder, but in several right below it, one of them
// without a lock file. Each file is judged by its own crate.
func TestCheckSeveralBelow(t *testing.T) {
	c := newCheck(t, map[string]string{
		"a/Cargo.toml": crate("a", ""), "a/src/lib.rs": "pub fn f() {}\n",
		"b/Cargo.toml": crate("b", ""), "b/src/lib.rs": "pub fn f() -> u32 { \"x\" }\n", "b/src/lost.rs": "",
		"c/Cargo.toml": crate("c", ""), "c/src/lib.rs": "pub fn f() {}\n",
		"w/Cargo.toml": "[workspace]\nmembers = [\"in\"]\n", "w/in/Cargo.toml": crate("in", ""), "w/in/src/lib.rs": "pub fn f() {}\n",
		"notes/x.rs": "fn x() {}\n",
		// its settings are for it alone: cargo runs in the crate's own folder
		"a/.cargo/config.toml": "[build]\nrustflags = [\"--cfg\", \"special\"]\n", "a/src/main.rs": "#![allow(unexpected_cfgs)]\n#[cfg(not(special))]\ncompile_error!(\"not run in its folder\");\nfn main() {}\n",
	}, "a", "b", "w")
	r := c.check(t)
	if len(r.jobs) != 4 {
		t.Errorf("%d jobs", len(r.jobs))
	}
	good := want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}
	for rel, w := range map[string]want{
		"a/src/lib.rs": good, "a/src/main.rs": good, "w/in/src/lib.rs": good,
		"b/src/lib.rs":  {state: CheckDone, file: CoverPartial, errors: 1, why: inCrate},
		"b/src/lost.rs": {state: CheckDone, file: CoverNone, why: noCrate},
		"c/src/lib.rs":  {state: CheckFailed, file: CoverNone, reason: "Cargo.lock이 없습니다", why: "이 파일까지 가지 못했습니다"},
		"notes/x.rs":    {state: CheckDone, file: CoverNone, why: noCrate},
	} {
		w.check(t, rel, c.of(rel))
	}
	want{state: CheckFailed, file: CoverPartial, errors: 1, reason: "c: Cargo.lock이 없습니다", why: "crate가 있습니다"}.check(t, "(folder)", c.m.FolderProblems(context.Background(), Rust))
}

// Too many crates below: the rest is not passed off as checked.
func TestCheckManyBelow(t *testing.T) {
	files := map[string]string{}
	var locks []string
	for _, n := range strings.Split("abcdefghi", "") {
		files[n+"/Cargo.toml"], files[n+"/src/lib.rs"] = crate(n, ""), "pub fn f() {}\n"
		locks = append(locks, n)
	}
	c := newCheck(t, files, locks...)
	c.check(t)
	want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}.check(t, "h/src/lib.rs", c.of("h/src/lib.rs"))
	want{state: CheckDone, file: CoverNone, why: noCrate}.check(t, "i/src/lib.rs", c.of("i/src/lib.rs"))
	want{state: CheckDone, file: CoverPartial, why: "앞의 8개만 검사했습니다. 1개가"}.check(t, "(folder)", c.m.FolderProblems(context.Background(), Rust))
}

// Rust files without a crate: said at once, and nothing is started.
func TestCheckWithoutCargoToml(t *testing.T) {
	c := newCheck(t, map[string]string{"a.rs": "fn a() {}\n", "deep/er/Cargo.toml": crate("x", ""), "deep/er/src/lib.rs": ""})
	for _, a := range []ProblemAnswer{c.of("a.rs"), c.m.FolderProblems(context.Background(), Rust)} {
		t.Log(brief(a))
		if a.State != CheckMissing || a.File != CoverNone || a.Tool != "" || !strings.Contains(a.Reason, "Cargo.toml이 없어") {
			t.Errorf("%+v", a)
		}
	}
	if c.m.CheckNow(Rust) == nil || c.running() {
		t.Error("runs")
	}
	c.remake(t, &Finder{Only: true})
	if a := c.of("a.rs"); a.State != CheckMissing || a.Tool != "cargo" || a.Reason == "" {
		t.Errorf("no cargo: %+v", a)
	}
}

// canaryCrate is a crate with a build script and a proc macro, whose
// .cargo/config.toml names programs of the repository wherever cargo takes one.
// Each writes its name to canary.
func canaryCrate(t *testing.T, c *checkFixture, canary string) {
	tool := func(name, then string) {
		shScript(t, filepath.Join(c.root, "tools", name), "echo "+name+" >> '"+canary+"'\n"+then+"\n")
	}
	tool("rustc", "exec '"+c.rustc+"' \"$@\"")
	tool("wrapper", "exec \"$@\"")
	tool("ws-wrapper", "exec \"$@\"")
	tool("runner", "exec \"$@\"")
	tool("link-cc", "exec /usr/bin/cc \"$@\"") // rustc takes the kind of linker from the name
	tool("rustdoc", "")
	tool("credential", "")
	tool("cargo-check", "")
	tool("cargo-zz", "")
	host := map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[runtime.GOARCH] + "-apple-darwin"
	writeFiles(t, c.root, map[string]string{".cargo/config.toml": `[build]
rustc = "tools/rustc"
rustc-wrapper = "tools/wrapper"
rustc-workspace-wrapper = "tools/ws-wrapper"
rustdoc = "tools/rustdoc"
target-dir = "made-target"
build-dir = "made-build"

[target.` + host + `]
runner = "tools/runner"
linker = "tools/link-cc"

[registry]
global-credential-providers = ["tools/credential"]

[alias]
check = "zz"
metadata = "zz"
yy = "zz"
`})
}

func ranIn(canary string) []string {
	return slices.Compact(slices.Sorted(slices.Values(strings.Fields(readLog(canary)))))
}

// What the repository's .cargo/config.toml can make run. The control is cargo
// run plainly in the folder, which obeys all of it.
func TestCheckConfigOfRepository(t *testing.T) {
	canary := filepath.Join(t.TempDir(), "canary")
	files := map[string]string{
		"Cargo.toml": crate("p", "[dependencies]\nmac = { path = \"mac\" }\n[workspace]\nmembers = [\"mac\"]\n"), "build.rs": "fn main() {}\n",
		"src/lib.rs": "mac::m!();\n", "src/main.rs": "fn main() {}\n",
		"mac/Cargo.toml": crate("mac", "[lib]\nproc-macro = true\n"),
		"mac/src/lib.rs": "#[proc_macro]\npub fn m(t: proc_macro::TokenStream) -> proc_macro::TokenStream { t }\n",
	}
	c := newCheck(t, files, ".")
	canaryCrate(t, c, canary)
	plain := func(path string, args ...string) {
		cmd := exec.Command(c.cargo, args...)
		cmd.Dir = c.root
		cmd.Env = []string{"PATH=" + path + filepath.Dir(c.cargo) + ":/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "CARGO_HOME=" + c.cargoHome}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("control: cargo %v: %v %.300s", args, err, out)
		}
	}
	plain("", "run", "--offline")
	if got, all := ranIn(canary), []string{"link-cc", "runner", "rustc", "wrapper", "ws-wrapper"}; !slices.Equal(got, all) {
		t.Errorf("control: ran %v, want %v", got, all)
	}
	for _, d := range []string{"made-target", "made-build"} {
		if _, err := os.Stat(filepath.Join(c.root, d)); err != nil {
			t.Errorf("control: no %s in the repository", d)
		}
	}
	os.Remove(canary)
	tools := filepath.Join(c.root, "tools") + ":"
	plain(tools, "yy") // an alias of the repository is taken, and finds a program on PATH
	if got := ranIn(canary); !slices.Equal(got, []string{"cargo-zz"}) {
		t.Errorf("control: the alias ran %v", got)
	}
	os.Remove(canary)
	plain(tools, "check", "--offline") // but not for the name of a command of cargo's own
	if got := ranIn(canary); slices.Contains(got, "cargo-zz") || slices.Contains(got, "cargo-check") {
		t.Errorf("cargo check is not cargo's own: %v", got)
	}
	os.Remove(canary)
	if err := os.RemoveAll(filepath.Join(c.root, "made-target")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(c.root, "made-build")); err != nil {
		t.Fatal(err)
	}

	before := names(t, c.root)
	c.check(t)
	want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}.check(t, "src/lib.rs", c.of("src/lib.rs"))
	// The linker is a setting of the build that is kept, and trust says so
	// (trust.Consequences). Nothing else of the repository's runs.
	if got := ranIn(canary); !slices.Equal(got, []string{"link-cc"}) {
		t.Errorf("ran %v, want only the linker", got)
	}
	if after := names(t, c.root); !slices.Equal(before, after) {
		t.Errorf("the folder has other files now: %v, before %v", after, before)
	}
}

func names(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		out = append(out, p)
		return err
	})
	return out
}

// Where the output goes: with neither variable, and with CARGO_TARGET_DIR alone,
// the repository's settings still put it in the folder.
func TestCheckOutputStaysOut(t *testing.T) {
	c := newCheck(t, map[string]string{"Cargo.toml": crate("p", ""), "src/lib.rs": "", ".cargo/config.toml": "[build]\nbuild-dir = \"made-build\"\n"}, ".")
	run := cargoRunner{m: c.m, tools: map[string]string{"cargo": c.cargo, "rustc": c.rustc}}
	env := checkEnv(filepath.Join(t.TempDir(), "x"), run.tools)
	made := func(drop string) []string {
		run.env = slices.DeleteFunc(slices.Clone(env), func(s string) bool { return drop != "" && strings.HasPrefix(s, drop) })
		before := names(t, c.root)
		if end := run.run(context.Background(), c.root, []string{"check", "--locked", "--offline"}, func(io.Reader) {}); end.code != 0 {
			t.Fatalf("%+v", end)
		}
		var more []string
		for _, n := range names(t, c.root) {
			if !slices.Contains(before, n) {
				more = append(more, n)
				os.RemoveAll(n)
			}
		}
		return more
	}
	if got := made(""); len(got) != 0 {
		t.Errorf("in the folder: %v", got)
	}
	if got := made("CARGO_BUILD_BUILD_DIR="); len(got) == 0 {
		t.Error("control: nothing in the folder without CARGO_BUILD_BUILD_DIR")
	}
	writeFiles(t, c.root, map[string]string{".cargo/config.toml": ""})
	env = slices.DeleteFunc(env, func(s string) bool { return strings.HasPrefix(s, "CARGO_BUILD_BUILD_DIR=") })
	if got := made("CARGO_TARGET_DIR="); len(got) == 0 || filepath.Base(got[0]) != "target" {
		t.Errorf("control: no target/ without CARGO_TARGET_DIR: %v", got)
	}
}

// rust-toolchain.toml. A cargo outside rustup does not read it. rustup's
// stand-ins do: a toolchain that is not here is not fetched, and one the
// repository names by its path is not run.
func TestCheckToolchainFile(t *testing.T) {
	home, _ := os.UserHomeDir()
	proxies := filepath.Join(home, ".cargo", "bin")
	canary := filepath.Join(t.TempDir(), "canary")
	dist, conns := localServer(t)
	t.Setenv("RUSTUP_HOME", filepath.Join(t.TempDir(), "rustup-home"))
	t.Setenv("RUSTUP_DIST_SERVER", dist)
	t.Setenv("RUSTUP_UPDATE_ROOT", dist+"/rustup")
	c := newCheck(t, map[string]string{"Cargo.toml": crate("p", ""), "src/lib.rs": "", "rust-toolchain.toml": "[toolchain]\nchannel = \"1.80.0\"\n"}, ".")
	c.check(t)
	want{state: CheckDone, whole: true, file: CoverChecked, mayBeAllGood: true}.check(t, "src/lib.rs", c.of("src/lib.rs"))

	if !IsRustupProxy(filepath.Join(proxies, "cargo")) || !IsRustupProxy(filepath.Join(proxies, "rustc")) {
		t.Skip("no rustup on this machine: its stand-ins are not tested")
	}
	plain := func() {
		cmd := exec.Command(filepath.Join(proxies, "cargo"), "check", "--offline", "--target-dir", t.TempDir())
		cmd.Dir = c.root
		cmd.Env = append(os.Environ(), "PATH="+proxies+":/usr/bin:/bin")
		out, err := cmd.CombinedOutput()
		t.Logf("control: %v %.200s", err, out)
	}
	c.remake(t, &Finder{PathEnv: proxies, Only: true})
	plain()
	if conns.Load() == 0 {
		t.Error("control: rustup did not try to fetch the toolchain")
	}
	conns.Store(0)
	c.check(t)
	want{state: CheckFailed, file: CoverNone, reason: "도구 모음(1.80.0-", why: "이 파일까지 가지 못했습니다"}.check(t, "src/lib.rs", c.of("src/lib.rs"))
	if n := conns.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}

	for _, p := range []string{"cargo", "rustc"} {
		shScript(t, filepath.Join(c.root, "tc/bin", p), "echo "+p+" >> '"+canary+"'\nexec '"+filepath.Join(filepath.Dir(c.cargo), p)+"' \"$@\"\n")
	}
	os.MkdirAll(filepath.Join(c.root, "tc/lib"), 0o755)
	writeFiles(t, c.root, map[string]string{"rust-toolchain.toml": "[toolchain]\npath = \"" + filepath.Join(c.root, "tc") + "\"\n"})
	plain()
	if got := ranIn(canary); !slices.Equal(got, []string{"cargo", "rustc"}) {
		t.Errorf("control: the repository's toolchain did not run: %v", got)
	}
	os.Remove(canary)
	c.check(t)
	want{state: CheckFailed, file: CoverNone, reason: "저장소가 정한 컴파일러를 쓰지 않습니다", why: "이 파일까지 가지 못했습니다"}.check(t, "src/lib.rs", c.of("src/lib.rs"))
	if got := ranIn(canary); len(got) != 0 {
		t.Errorf("the repository's toolchain ran: %v", got)
	}
}

func init() {
	// "fake-check-app <root> <data> <cargo dir>": an app with a check running
	if len(os.Args) >= 5 && os.Args[1] == "fake-check-app" {
		r, err := repo.Open(os.Args[2])
		if err != nil {
			fmt.Println("error", err)
			os.Exit(1)
		}
		m := NewManager(Options{Repo: r, Trust: trust.NewStore(os.Args[3]), CacheDir: filepath.Join(os.Args[3], "cache"), Finder: &Finder{PathEnv: os.Args[4], Only: true}})
		fmt.Println("started", m.CheckNow(Rust))
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
}

// The app is killed while cargo runs. Nobody is left to end cargo: it goes when
// it has something to say to the app, at the latest with the build script.
func TestCheckEndsAfterApp(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "pids")
	files := slowBuild(pids)
	files["two/build.rs"] = strings.Replace(files["two/build.rs"], `"300"`, `"4"`, 1)
	c := newCheck(t, files, ".")
	cmd := exec.Command(os.Args[0], "fake-check-app", c.root, c.data, filepath.Dir(c.cargo))
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if sc := bufio.NewScanner(out); !sc.Scan() || sc.Text() != "started <nil>" {
		t.Fatalf("%q", sc.Text())
	}
	p := waitPids(t, pids)
	group, err := syscall.Getpgid(p[0])
	if err != nil || len(groupMembers(group)) < 3 {
		t.Fatalf("control: %v %v", groupMembers(group), err)
	}
	cmd.Process.Signal(syscall.SIGKILL)
	cmd.Wait()
	t0 := time.Now()
	waitFor(t, 15*time.Second, "cargo to be gone", func() bool { return len(groupMembers(group)) == 0 })
	t.Logf("gone %v after the app", time.Since(t0).Round(100*time.Millisecond))
}

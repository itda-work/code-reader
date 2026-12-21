package lsp

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/settings"
)

// localServer counts connections on 127.0.0.1 and answers 404.
func localServer(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			c.Write([]byte("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			c.Close()
		}
	}()
	return "http://" + ln.Addr().String(), &n
}

// A rust-toolchain.toml in the opened folder makes rustup's proxies install
// the toolchain it names. With rustup present (it is on this machine, in
// ~/.cargo/bin, though not on the shell's PATH), the download server is
// pointed at 127.0.0.1 and RUSTUP_HOME at an empty folder, so nothing leaves
// the machine and the user's toolchains are untouched.
func TestRustToolchainNoDownload(t *testing.T) {
	home, _ := os.UserHomeDir()
	proxyDir := filepath.Join(home, ".cargo", "bin")
	if !isExec(filepath.Join(proxyDir, "rustup")) || !isExec(filepath.Join(proxyDir, "cargo")) {
		t.Skip("no rustup proxies on this machine")
	}
	ra, ok := Finder{PathEnv: "/opt/homebrew/bin:/usr/local/bin"}.Look("rust-analyzer")
	if !ok {
		t.Skip("no rust-analyzer outside rustup")
	}
	dist, conns := localServer(t)
	t.Setenv("RUSTUP_HOME", filepath.Join(t.TempDir(), "rustup-home"))
	t.Setenv("RUSTUP_DIST_SERVER", dist)
	t.Setenv("RUSTUP_UPDATE_ROOT", dist+"/rustup")
	t.Setenv("CARGO_HOME", filepath.Join(t.TempDir(), "cargo-home"))
	files := rustFixture(filepath.Join(t.TempDir(), "canary.txt"))
	files["rust-toolchain.toml"] = "[toolchain]\nchannel = \"1.80.0\"\n"
	f := newFixture(t, files, true)

	// positive control: the proxy, asked plainly in the folder, tries to download
	cmd := exec.Command(filepath.Join(proxyDir, "cargo"), "--version")
	cmd.Dir = f.root
	cmd.Env = append(os.Environ(), "PATH=/usr/bin:/bin")
	out, _ := cmd.CombinedOutput()
	control := conns.Load()
	t.Logf("control: %d connection(s): %.200s", control, out)
	if control == 0 {
		t.Fatal("positive control: rustup did not try to download the toolchain")
	}
	conns.Store(0)

	// The opened folder's rust-toolchain.toml is honored only by rustup's
	// proxies. With a real cargo found (here the package manager's), the
	// proxies are passed over: nothing is downloaded and the toolchain file is
	// not followed. With only proxies, nothing is downloaded either, and the
	// failure is shown.
	for _, tc := range []struct {
		name   string
		finder Finder
	}{
		{"real cargo found", Finder{Home: home, PathEnv: proxyDir}},
		{"only rustup proxies", Finder{PathEnv: proxyDir + ":/usr/bin:/bin", Only: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conns.Store(0)
			f.m.Close()
			finder := tc.finder
			cargo, _ := finder.Look("cargo")
			t.Logf("cargo: %s (rustup proxy: %v)", cargo, IsRustupProxy(cargo))
			f.m = NewManager(Options{Repo: f.repo, Trust: f.trust, CacheDir: filepath.Join(f.data, "cache"), Finder: &finder,
				Servers: map[string]settings.LanguageServer{"rust": {Command: ra}}, Interval: 200 * time.Millisecond})
			defer f.m.Close()
			f.m.Viewed("src/lib.rs")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			f.m.WaitSettled(ctx, Rust)
			time.Sleep(time.Second)
			st := f.m.Status(Rust)
			t.Logf("status: %s | %s | fix: %s", st.State, st.Message, st.Fix)
			if n := conns.Load(); n != 0 {
				t.Errorf("the core's server made rustup connect %d time(s)", n)
			}
			if IsRustupProxy(cargo) && st.Message == "" {
				t.Errorf("the missing toolchain is not reported")
			}
			if !IsRustupProxy(cargo) && st.State != StateReady {
				t.Errorf("with a real cargo the folder should load: %s", st.State)
			}
			if _, err := os.Stat(filepath.Join(os.Getenv("RUSTUP_HOME"), "toolchains", "1.80.0-aarch64-apple-darwin")); err == nil {
				t.Errorf("a toolchain was installed")
			}
		})
	}
}

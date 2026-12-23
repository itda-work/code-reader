package lsp

import (
	"os"
	"path/filepath"

	"github.com/itda-work/code-reader/internal/outside"
)

// goEnv keeps gopls, and the go command it runs, off the network, out of the
// opened folder and away from programs that the user's or the folder's settings
// name. go_effects_test.go shows what happens without it; GOVCS, GOSUMDB, GOAUTH
// and -buildvcs=false have no case of their own there. Not kept away: in a folder with cgo the C compiler and
// pkg-config run on the folder's C code. CGO_ENABLED=0 would stop them and take
// the answers of those files with it; the trust question says it.
func goEnv(cacheDir string, tools map[string]string) []string {
	env := []string{
		"GOTOOLCHAIN=local", // a toolchain line in go.mod downloads no Go
		"GOPROXY=off",       // no modules are downloaded
		"GONOPROXY=none",    // the user's GOPRIVATE does not go around GOPROXY
		"GOVCS=*:off",       // no git, hg or svn for modules
		"GOSUMDB=off",
		"GOAUTH=off", // no command for credentials
		"GOENV=off",  // what the user wrote with go env -w: -toolexec, -mod=mod, GOCACHEPROG
		// No git for the version of the folder. Not -mod=readonly, which go does
		// anyway: said here it breaks folders with a vendor folder.
		"GOFLAGS=-buildvcs=false",
		"GOPACKAGESDRIVER=off", // no gopackagesdriver from PATH
		// Not in any manual: gopls thinks it is its own telemetry process and
		// starts none. That one is not in the server's process group, so kill
		// would not reach it, and it uploads.
		"GO_TELEMETRY_CHILD=2",
		"GOCACHE=" + filepath.Join(cacheDir, "go-build"),
		"GOPLSCACHE=" + filepath.Join(cacheDir, "gopls"),
	}
	// GOENV=off also hides a GOPATH and a GOMODCACHE that the user moved.
	home, _ := os.UserHomeDir()
	conf, _ := os.UserConfigDir()
	_, gopath, modcache := outside.FindGo(outside.User{Home: home, Getenv: os.Getenv}, tools["go"], conf)
	if gopath != "" {
		env = append(env, "GOPATH="+gopath)
	}
	if modcache != "" {
		env = append(env, "GOMODCACHE="+modcache)
	}
	return env
}

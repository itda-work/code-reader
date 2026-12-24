package lsp

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/settings"
)

// Lang is a language with a language server.
type Lang string

const (
	Rust   Lang = "rust"
	Python Lang = "python"
	Go     Lang = "go"
	// TypeScript is JavaScript too: one server and one project hold both.
	TypeScript Lang = "typescript"
	Svelte     Lang = "svelte"
)

// Langs are the languages in the order they are shown.
var Langs = []Lang{Rust, Python, Go, TypeScript, Svelte}

// Label is the language's name on screen (as LANGS in frontend/src/lib/nav.ts).
func (l Lang) Label() string {
	switch l {
	case Rust:
		return "Rust"
	case Python:
		return "Python"
	case Go:
		return "Go"
	case TypeScript:
		return "TypeScript·JavaScript"
	case Svelte:
		return "Svelte"
	}
	return string(l)
}

// LangNames lists the languages that have a server, for a sentence.
func LangNames() string {
	names := make([]string, len(Langs))
	for i, l := range Langs {
		names[i] = l.Label()
	}
	return strings.Join(names, ", ")
}

// LangOf returns the language of a file name, or "".
func LangOf(rel string) Lang {
	switch strings.ToLower(path.Ext(rel)) {
	case ".rs":
		return Rust
	case ".py", ".pyi":
		return Python
	case ".go":
		return Go
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return TypeScript
	case ".svelte":
		return Svelte
	}
	return ""
}

// languageID is the LSP languageId of the file rel. It is the language, but
// TypeScript has four: a .ts file opened as another one is read wrongly and
// some of its uses are lost.
func (l Lang) languageID(rel string) string {
	if l != TypeScript {
		return string(l)
	}
	switch strings.ToLower(path.Ext(rel)) {
	case ".tsx":
		return "typescriptreact"
	case ".jsx":
		return "javascriptreact"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	}
	return "typescript"
}

// relevant reports whether a change to rel matters to servers of language l.
func (l Lang) relevant(rel string) bool {
	base := path.Base(rel)
	switch l {
	case Rust:
		return strings.HasSuffix(base, ".rs") || base == "Cargo.toml" || base == "Cargo.lock" ||
			rel == ".cargo/config.toml" || rel == ".cargo/config" || toolchainFile(base)
	case Python:
		return strings.HasSuffix(base, ".py") || strings.HasSuffix(base, ".pyi") ||
			base == "pyproject.toml" || base == "ty.toml" || base == "pyrightconfig.json"
	case Go:
		return strings.HasSuffix(base, ".go") || base == "go.mod" || base == "go.sum" ||
			base == "go.work" || base == "go.work.sum" || strings.HasSuffix("/"+rel, "/vendor/modules.txt")
	case TypeScript:
		return LangOf(rel) == TypeScript || base == "package.json" || tsConfigLike(base)
	case Svelte: // its files use the .ts ones
		return LangOf(rel) == Svelte || TypeScript.relevant(rel)
	}
	return false
}

// tsConfigLike: tsconfig.json, jsconfig.json and what they may be made of
// (tsconfig.app.json, base.tsconfig.json).
func tsConfigLike(base string) bool {
	return strings.HasSuffix(base, ".json") && (strings.Contains(base, "tsconfig") || strings.Contains(base, "jsconfig"))
}

// Readiness is how a server tells that its answers are complete.
type Readiness string

const (
	// ReadyQuiescent: rust-analyzer's experimental/serverStatus with
	// quiescent=true means loading and indexing are done.
	ReadyQuiescent Readiness = "serverStatus.quiescent"
	// ReadyOnDemand: the server computes each answer when asked, over the
	// whole project, and the request waits for it (measured for ty: asked
	// right after initialize it gave the same 429 of 429 uses it gave later,
	// on 3000 files; see the report). Ready once initialized.
	ReadyOnDemand Readiness = "on-demand"
	// ReadyFirstAnswer: the server holds every question, the outline too,
	// until the project is loaded (gopls: snapshot.awaitLoaded). The app asks
	// one cheap question after initialized and the server is indexing until the
	// answer, whatever it says: also a broken go.mod gives one. A title in the
	// server's progress messages would do too, until a version renames it.
	ReadyFirstAnswer Readiness = "first-answer"
	// ReadyUnknown: no known signal. Answers are shown as not final.
	ReadyUnknown Readiness = "unknown"
)

// Spec is how to run and talk to one language server.
type Spec struct {
	Name      string   // shown on screen; settings are asked for by it (section)
	Lang      Lang     //
	Command   string   // program name (looked up with Finder) or absolute path
	Args      []string //
	Readiness Readiness
	Tools     []string // programs the server runs itself, made findable through PATH
	Install   string   // how to install, shown when missing
	// Config returns the settings sent as initializationOptions and in answer
	// to workspace/configuration. cacheDir is this server's cache folder.
	Config func(cacheDir string) map[string]any
	// Env returns extra environment entries. tools maps tool names to paths.
	Env func(cacheDir string, tools map[string]string) []string
	// Sources gives the folders outside whose files an answer of the server may
	// open (outside.go). What was found by the app tells, not the server and
	// not the folder. cacheDir is the server's own.
	Sources func(u outside.User, command string, tools map[string]string, cacheDir string) []outside.Folder
	// Package is the npm package the program is from, by which it is known
	// under another name (knownAs).
	Package string
	// Resolve turns the program found into the one to run, or says why it
	// cannot serve. It runs nothing. Nil: run what was found.
	Resolve func(cmd string) (string, error)
	// Projects is the question that tells which tsconfig a file is in
	// (anchors.go). The server is ready once its projects are open.
	Projects projectAsk
	// Tsserver: it answers through TypeScript 6's tsserver, which gives the
	// declaration among the uses when asked at a use, and implementations and
	// callers from the project of the asked file alone.
	Tsserver bool

	custom bool // named in the settings and not known here
}

// RustAnalyzerConfig is everything given to rust-analyzer. Names checked
// against `rust-analyzer --print-config-schema` of the 2026-12-13 build.
func RustAnalyzerConfig(cacheDir string) map[string]any {
	offline := []string{"--locked", "--offline"}
	return map[string]any{
		"cargo": map[string]any{
			"targetDir":         filepath.Join(cacheDir, "target"), // build output outside the repository
			"buildScripts":      map[string]any{"enable": true, "rebuildOnSave": false},
			"metadataExtraArgs": offline, // cargo metadata: do not create or change Cargo.lock, do not download
			"extraArgs":         offline, // build scripts and proc macros: the same
			"autoreload":        true,
		},
		"procMacro":    map[string]any{"enable": true, "attributes": map[string]any{"enable": true}},
		"checkOnSave":  false,                               // the app runs cargo check itself (check.go)
		"files":        map[string]any{"watcher": "client"}, // the app tells about changes (watch.Tree)
		"cachePriming": map[string]any{"enable": true},
		"diagnostics":  map[string]any{"enable": false},
		"lens":         map[string]any{"enable": false},
		// Uses leave out import lines (use ...), as ty does: the count on a
		// declaration and its uses list must mean the same in both languages.
		"references":    map[string]any{"excludeImports": true},
		"inlayHints":    rustInlayHints(),
		"workspace":     map[string]any{"symbol": map[string]any{"search": map[string]any{"kind": "all_symbols", "limit": 256}}},
		"notifications": map[string]any{"cargoTomlNotFound": false},

		// What the hover box shows. No links: rust-analyzer makes them up from
		// the crate's name, to pages on docs.rs that may not be there.
		"hover": map[string]any{"links": map[string]any{"enable": false}, "actions": map[string]any{"enable": false},
			"memoryLayout": map[string]any{"enable": false}, "dropGlue": map[string]any{"enable": false}},
		// The same name only: not where a function, a loop or a block ends.
		"highlightRelated": map[string]any{"exitPoints": map[string]any{"enable": false}, "breakPoints": map[string]any{"enable": false},
			"yieldPoints": map[string]any{"enable": false}, "branchExitPoints": map[string]any{"enable": false},
			"closureCaptures": map[string]any{"enable": false}},
	}
}

// rustInlayHints turns on only the inferred types of variables. Every other
// hint is off: parameter names, chained calls, closing braces, closure
// return types and parameters, lifetimes, binding modes, discriminants,
// adjustments, drops, ranges, reborrows, captures, generic parameters and
// implied bounds. The core also keeps only hints of kind Type.
func rustInlayHints() map[string]any {
	off := map[string]any{"enable": false}
	never := map[string]any{"enable": "never"}
	return map[string]any{
		"typeHints": map[string]any{"enable": true, "hideClosureInitialization": true, "hideClosureParameter": true,
			"hideNamedConstructor": false},
		"parameterHints":            map[string]any{"enable": false, "missingArguments": off},
		"chainingHints":             off,
		"closingBraceHints":         off,
		"closureReturnTypeHints":    never,
		"closureCaptureHints":       off,
		"lifetimeElisionHints":      never,
		"bindingModeHints":          off,
		"discriminantHints":         never,
		"expressionAdjustmentHints": never,
		"implicitDrops":             off,
		"implicitSizedBoundHints":   off,
		"impliedDynTraitHints":      off,
		"rangeExclusiveHints":       off,
		"reborrowHints":             never,
		"genericParameterHints":     map[string]any{"const": off, "lifetime": off, "type": off},
		"maxLength":                 40,
		"renderColons":              true,
	}
}

func rustEnv(cacheDir string, tools map[string]string) []string {
	env := []string{
		"CARGO_NET_OFFLINE=true", // no network, whatever the repository's .cargo/config.toml says
		"CARGO_TARGET_DIR=" + filepath.Join(cacheDir, "target"),
		// build.build-dir in the repository's .cargo/config.toml puts most of
		// the output there, whatever CARGO_TARGET_DIR says
		"CARGO_BUILD_BUILD_DIR=" + filepath.Join(cacheDir, "target"),
		"CARGO_INCREMENTAL=0",
		"RUSTUP_AUTO_INSTALL=0", // a rust-toolchain.toml must not download a toolchain
		"CARGO_TERM_COLOR=never",
		// No compiler wrapper: an empty value overrides build.rustc-wrapper in
		// the repository's or the user's .cargo/config.toml. A user's wrapper
		// (sccache and the like) is often not on the narrow PATH given here
		// and would make every build script fail.
		"RUSTC_WRAPPER=",
		"RUSTC_WORKSPACE_WRAPPER=",
	}
	// The compiler is the one the app found, not one the repository names:
	// RUSTC takes precedence over build.rustc in .cargo/config.toml.
	if p := tools["cargo"]; p != "" {
		env = append(env, "CARGO="+p)
	}
	if p := tools["rustc"]; p != "" {
		env = append(env, "RUSTC="+p)
	}
	return env
}

func pythonEnv(cacheDir string, _ map[string]string) []string {
	return []string{"XDG_CACHE_HOME=" + cacheDir}
}

// Builtin are the known servers. For Python the first one found is used.
var Builtin = map[Lang][]Spec{
	Rust: {{
		Name: "rust-analyzer", Lang: Rust, Command: "rust-analyzer", Readiness: ReadyQuiescent,
		Tools:   []string{"cargo", "rustc"},
		Install: "brew install rust-analyzer (cargo와 rustc도 필요: brew install rust 또는 rustup)",
		Config:  RustAnalyzerConfig, Env: rustEnv, Sources: rustSources,
	}},
	Python: {
		{Name: "ty", Lang: Python, Command: "ty", Args: []string{"server"}, Readiness: ReadyOnDemand,
			Install: "uv tool install ty", Config: TyConfig, Env: pythonEnv, Sources: tySources},
		{Name: "basedpyright", Lang: Python, Command: "basedpyright-langserver", Args: []string{"--stdio"}, Readiness: ReadyUnknown,
			Install: "uv tool install basedpyright", Config: noConfig, Env: pythonEnv, Sources: pythonSources},
		{Name: "pyright", Lang: Python, Command: "pyright-langserver", Args: []string{"--stdio"}, Readiness: ReadyUnknown,
			Package: "pyright", Install: "npm install -g pyright", Config: noConfig, Env: pythonEnv, Sources: pyrightSources},
		{Name: "pyrefly", Lang: Python, Command: "pyrefly", Args: []string{"lsp"}, Readiness: ReadyUnknown,
			Install: "uv tool install pyrefly", Config: noConfig, Env: pythonEnv, Sources: pythonSources},
	},
	Go: {{
		Name: "gopls", Lang: Go, Command: "gopls", Readiness: ReadyFirstAnswer, Tools: []string{"go"},
		Install: "go install golang.org/x/tools/gopls@latest (go도 필요: brew install go)",
		Config:  GoplsConfig, Env: goEnv, Sources: goSources,
	}},
	// Not typescript-language-server: see refused.
	TypeScript: {
		{Name: "tsc", Lang: TypeScript, Command: "tsc", Args: []string{"--lsp", "--stdio"}, Readiness: ReadyOnDemand,
			Install: "brew install typescript", Config: TypeScriptConfig, Env: noEnv,
			Package: "typescript", Resolve: nativeTSC, Projects: projectInfo, Sources: typeScriptSources},
		{Name: "vtsls", Lang: TypeScript, Command: "vtsls", Args: []string{"--stdio"}, Readiness: ReadyOnDemand,
			Tools: []string{"node"}, Install: "brew install vtsls", Config: TypeScriptConfig, Env: noEnv,
			Package: "@vtsls/language-server", Projects: tsserverProjectInfo, Tsserver: true, Sources: typeScriptSources},
	},
	Svelte: {{
		Name: "svelteserver", Lang: Svelte, Command: "svelteserver", Args: []string{"--stdio"}, Readiness: ReadyOnDemand,
		Tools: []string{"node"}, Install: "npm install -g svelte-language-server (node도 필요: brew install node)", Config: SvelteConfig, Env: noEnv,
		Package: "svelte-language-server", Tsserver: true, Sources: typeScriptSources,
	}},
}

func noEnv(string, map[string]string) []string { return nil }

// GoplsConfig is everything given to gopls. Names checked against
// `gopls api-json` of v0.23.0.
func GoplsConfig(string) map[string]any {
	return map[string]any{
		"semanticTokens":  true,
		"pullDiagnostics": true, // errors are given when asked for (problems.go)
		"vulncheck":       "Off",
		"codelenses": map[string]any{"generate": false, "regenerate_cgo": false, "test": false, "run_govulncheck": false,
			"tidy": false, "upgrade_dependency": false, "vendor": false, "vulncheck": false},
		"hints":        map[string]any{"assignVariableTypes": true, "rangeVariableTypes": true},
		"symbolScope":  "workspace", // not the standard library's too
		"linksInHover": false,       // no links to pkg.go.dev
	}
}

// TypeScriptConfig is everything given to tsc --lsp (7.0 and 7.1) and to vtsls
// (0.3), which each read their own part. Two of these are not in any manual, so
// a test with the real servers holds them.
func TypeScriptConfig(string) map[string]any {
	types := map[string]any{"variableTypes": map[string]any{"enabled": true}}
	return map[string]any{
		// tsc: no content mappers, which are programs of the repository
		"runExternalCode": false,
		"js/ts": map[string]any{
			// no npm, no network: else types for a folder of plain JavaScript
			// are downloaded
			"tsserver":   map[string]any{"automaticTypeAcquisition": map[string]any{"enabled": false}},
			"inlayHints": types,
		},
		// vtsls: not the repository's node_modules/typescript
		"vtsls": map[string]any{"autoUseWorkspaceTsdk": false},
		"typescript": map[string]any{
			"disableAutomaticTypeAcquisition": true,
			// one tsserver: with the second one for syntax, answers given
			// while the project loads are short and do not say so. No
			// watchOptions: "vscode" ends vtsls 0.3.0 on node 26.
			"tsserver":   map[string]any{"useSyntaxServer": "never"},
			"inlayHints": types,
		},
		"javascript": map[string]any{"inlayHints": types},
	}
}

// SvelteConfig is given to svelteserver.
func SvelteConfig(string) map[string]any {
	off := map[string]any{"enable": false}
	return map[string]any{
		// svelte.config.js and the repository's svelte compiler are not run,
		// and nothing is written into its node_modules
		"isTrusted": false,
		"configuration": map[string]any{
			"svelte": map[string]any{"plugin": map[string]any{"css": off, "html": off}},
			"typescript": map[string]any{
				"disableAutomaticTypeAcquisition": true,
				"inlayHints":                      map[string]any{"variableTypes": map[string]any{"enabled": true}},
			},
		},
	}
}

// npmPackage finds the npm package that holds the program cmd, links followed.
func npmPackage(cmd string) (real, name, version string) {
	real, err := filepath.EvalSymlinks(cmd)
	if err != nil {
		return "", "", ""
	}
	dir := filepath.Dir(real)
	for range 5 {
		if filepath.Base(dir) == "node_modules" {
			break
		}
		var p struct{ Name, Version string }
		if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(b, &p) == nil && p.Name != "" {
			return real, p.Name, p.Version
		}
		dir = filepath.Dir(dir)
	}
	return real, "", ""
}

// nativeTSC finds the native program of TypeScript 7 or later behind cmd, so
// that no node is needed. An older tsc has no language server: with --lsp it
// ends with an error.
func nativeTSC(cmd string) (string, error) {
	const hint = " 7 이상의 tsc를 깔거나, 설정 파일의 languageServers.typescript.command에 그 tsc의 절대 경로를 적으세요."
	real, name, version := npmPackage(cmd)
	native := strings.HasPrefix(name, "@typescript/typescript-")
	if !native && name != "typescript" {
		return "", errors.New("tsc가 어느 판의 TypeScript인지 알 수 없습니다: " + cmd + "." + hint)
	}
	major, _, _ := strings.Cut(version, ".")
	if n, err := strconv.Atoi(major); err != nil || n < 7 {
		return "", errors.New("TypeScript " + version + "에는 언어 서버가 없습니다." + hint)
	}
	if native {
		return real, nil
	}
	arch := map[string]string{"arm64": "arm64", "amd64": "x64"}[runtime.GOARCH]
	pkg := filepath.Dir(filepath.Dir(real)) // <pkg>/bin/tsc
	program := filepath.Join("node_modules/@typescript", "typescript-"+runtime.GOOS+"-"+arch, "lib/tsc")
	for _, d := range []string{pkg, filepath.Dir(filepath.Dir(pkg))} { // in the package, or beside it
		if p := filepath.Join(d, program); isExec(p) {
			return p, nil
		}
	}
	return "", errors.New("TypeScript " + version + "의 실행 파일을 찾지 못했습니다: " + pkg)
}

func noConfig(string) map[string]any { return map[string]any{} }

// TyConfig is everything given to ty: inferred variable types on, argument
// names off. ty does not count import lines as uses, so nothing is needed
// for that. With diagnosticMode at its default ty says of a file that is not
// open that it has no errors, whatever is in it. Without respect-ignore-files it
// leaves out the uses in generated code that git ignores, and does not say so.
// Copies of the code are left out by name: worktrees, and what setuptools builds.
func TyConfig(string) map[string]any {
	copies := []string{"**/.*/worktrees/", "**/.worktrees/", "**/build/lib*/"}
	return map[string]any{"inlayHints": map[string]any{"variableTypes": true, "callArgumentNames": false}, "diagnosticMode": "workspace",
		"configuration": map[string]any{"src": map[string]any{"respect-ignore-files": false, "exclude": copies}}}
}

// specsFor returns the candidate specs for l, given the app's settings. A
// command set in the settings replaces the candidates; if it names a known
// server, that server's arguments, readiness and settings are used.
func specsFor(l Lang, conf map[string]settings.LanguageServer) []Spec {
	c, ok := conf[string(l)]
	if !ok || c.Command == "" {
		return Builtin[l]
	}
	base := filepath.Base(c.Command)
	for _, s := range Builtin[l] {
		if s.Command == base {
			return []Spec{s.as(c)}
		}
	}
	sp := Spec{Name: base, Lang: l, Command: c.Command, Args: c.Args, Readiness: ReadyUnknown, custom: true,
		Install: "설정 파일의 languageServers." + string(l) + ".command에 언어 서버의 절대 경로를 적으세요", Config: noConfig, Env: noEnv}
	if known := Builtin[l]; len(known) > 0 {
		// Whatever it is, it is told to stay in the folder and off the network
		// as the known one is: it may be a script that starts it.
		sp.Config, sp.Env, sp.Tools, sp.Sources = known[0].Config, known[0].Env, known[0].Tools, known[0].Sources
	}
	return []Spec{sp}
}

// as is s run with the command and arguments of the settings.
func (s Spec) as(c settings.LanguageServer) Spec {
	s.Command = c.Command
	if c.Args != nil {
		s.Args = c.Args
	}
	return s
}

// knownAs finds the known server that a program of another name leads to: a
// link to it, or its npm package. Run as a stranger it would not get what keeps
// it in bounds (tsc without --lsp compiles the folder and writes into it).
func (s Spec) knownAs(cmd string) Spec {
	real, pkg, _ := npmPackage(cmd)
	for _, k := range Builtin[s.Lang] {
		if real != "" && filepath.Base(real) == k.Command || pkg != "" && pkg == k.Package {
			return k.as(settings.LanguageServer{Command: s.Command, Args: s.Args})
		}
	}
	return s
}

const tsls = "typescript-language-server"

// refused says why a command of the settings is not run, "" when it may be. cmd
// is the program found for it, "" when there is none.
//
// typescript-language-server runs the tsserver.js of the opened folder's own
// node_modules, also when it is told another path and that one is not there. It
// is known by its name, by its package and, in a script that starts it, by the
// words of the script. npx and its like (runner) run what the opened folder has
// under that name before anything else. A program that starts one of these
// without saying so cannot be told from others.
func refused(sp Spec, cmd string) string {
	if !sp.custom {
		return ""
	}
	name := filepath.Base(sp.Command)
	if why := runner(name, sp.Args); why != "" {
		return name + " 명령은 " + why + " 쓰지 않습니다. 언어 서버의 절대 경로를 적으세요."
	}
	found := strings.Contains(name, tsls)
	for _, a := range sp.Args {
		found = found || strings.Contains(a, tsls)
	}
	if real, pkg, _ := npmPackage(cmd); real != "" {
		found = found || pkg == tsls || strings.Contains(real, "/"+tsls+"/") || strings.Contains(script(real), tsls)
	}
	if !found {
		return ""
	}
	return tsls + "는 저장소의 node_modules에 있는 TypeScript를 실행하므로 쓰지 않습니다. 설정에서 이 항목을 지우고 TypeScript 7의 tsc(brew install typescript)나 vtsls를 까세요."
}

// runner says what of the opened folder a command runs in place of a language
// server, "" for one that does not. The words are not read as each program would
// read its options: which of them take a value changes. bun runs what the folder's bunfig.toml has under preload
// even then, whatever --config says.
func runner(name string, args []string) string {
	switch {
	case slices.Contains([]string{"npx", "npm", "pnpx", "pnpm", "yarn", "bunx", "corepack"}, name):
		return "연 폴더의 node_modules에 있는 프로그램을 먼저 실행하므로"
	case name == "bun":
		return "연 폴더의 bunfig.toml이나 package.json에 적힌 것을 실행할 수 있으므로"
	case name == "deno" && !denoOwn(args):
		return "연 폴더의 deno.json이나 package.json에 적힌 명령을 실행할 수 있으므로"
	case name == "uv" && slices.Contains(args, "run"):
		return "연 폴더의 프로젝트를 빌드하고 그 안에 .venv를 만들 수 있으므로"
	}
	return ""
}

// denoOwn says that deno runs its own server or one file given by an absolute
// path. Only options that never take the word after them for a value come before
// it: the others would hide what is run.
func denoOwn(args []string) bool {
	if len(args) > 0 && args[0] == "lsp" {
		return true
	}
	if len(args) > 0 && args[0] == "run" {
		args = args[1:]
	}
	for _, a := range args {
		if filepath.IsAbs(a) {
			return true
		}
		if a != "-A" && !strings.HasPrefix(a, "--allow-") && !strings.HasPrefix(a, "--no-") {
			return false
		}
	}
	return false
}

// script gives the beginning of a file that is a script, "" for other programs.
func script(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	if !strings.HasPrefix(string(b), "#!") {
		return ""
	}
	return string(b)
}

package lsp

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/itda-work/code-reader/internal/settings"
)

// Lang is a language with a language server.
type Lang string

const (
	Rust   Lang = "rust"
	Python Lang = "python"
)

// Langs are the languages in the order they are shown.
var Langs = []Lang{Rust, Python}

// LangOf returns the language of a file name, or "".
func LangOf(rel string) Lang {
	switch strings.ToLower(path.Ext(rel)) {
	case ".rs":
		return Rust
	case ".py", ".pyi":
		return Python
	}
	return ""
}

// languageID is the LSP languageId of a language.
func (l Lang) languageID() string { return string(l) }

// relevant reports whether a change to rel matters to servers of language l.
func (l Lang) relevant(rel string) bool {
	base := path.Base(rel)
	switch l {
	case Rust:
		return strings.HasSuffix(base, ".rs") || base == "Cargo.toml" || base == "Cargo.lock" ||
			rel == ".cargo/config.toml" || rel == ".cargo/config" || base == "rust-toolchain.toml"
	case Python:
		return strings.HasSuffix(base, ".py") || strings.HasSuffix(base, ".pyi") ||
			base == "pyproject.toml" || base == "ty.toml" || base == "pyrightconfig.json"
	}
	return false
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
	// ReadyUnknown: no known signal. Answers are shown as not final.
	ReadyUnknown Readiness = "unknown"
)

// Spec is how to run and talk to one language server.
type Spec struct {
	Name      string   // shown on screen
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
		"checkOnSave":  false, // no cargo check on save: a reader needs no diagnostics
		"check":        map[string]any{"extraArgs": offline},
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
		Config:  RustAnalyzerConfig, Env: rustEnv,
	}},
	Python: {
		{Name: "ty", Lang: Python, Command: "ty", Args: []string{"server"}, Readiness: ReadyOnDemand,
			Install: "uv tool install ty", Config: TyConfig, Env: pythonEnv},
		{Name: "basedpyright", Lang: Python, Command: "basedpyright-langserver", Args: []string{"--stdio"}, Readiness: ReadyUnknown,
			Install: "uv tool install basedpyright", Config: noConfig, Env: pythonEnv},
		{Name: "pyright", Lang: Python, Command: "pyright-langserver", Args: []string{"--stdio"}, Readiness: ReadyUnknown,
			Install: "npm install -g pyright", Config: noConfig, Env: pythonEnv},
		{Name: "pyrefly", Lang: Python, Command: "pyrefly", Args: []string{"lsp"}, Readiness: ReadyUnknown,
			Install: "uv tool install pyrefly", Config: noConfig, Env: pythonEnv},
	},
}

func noConfig(string) map[string]any { return map[string]any{} }

// TyConfig is everything given to ty: inferred variable types on, argument
// names off. ty does not count import lines as uses, so nothing is needed
// for that.
func TyConfig(string) map[string]any {
	return map[string]any{"inlayHints": map[string]any{"variableTypes": true, "callArgumentNames": false}}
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
			s.Command = c.Command
			if c.Args != nil {
				s.Args = c.Args
			}
			return []Spec{s}
		}
	}
	return []Spec{{Name: base, Lang: l, Command: c.Command, Args: c.Args, Readiness: ReadyUnknown,
		Install: "설정 파일의 languageServers." + string(l) + ".command를 확인하세요", Config: noConfig,
		Env: func(string, map[string]string) []string { return nil }}}
}

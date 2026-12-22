// Package settings keeps the typography profile and the recently opened
// repositories in one JSON file in the app's data folder.
//
// The folder is ~/Library/Application Support/<BundleID> unless the
// environment variable CODE_READER_DATA_DIR names another one. Development
// runs and tests point it into .scratch/.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// BundleID matches CFBundleIdentifier in build/darwin/Info.plist. The data
// folder is named after it so that renaming the app (#11) keeps settings.
const BundleID = "work.itda.code-reader"

// EnvDataDir overrides the data folder.
const EnvDataDir = "CODE_READER_DATA_DIR"

// FileName is the settings file inside the data folder.
const FileName = "settings.json"

// MaxRecent is how many recently opened repositories are remembered.
const MaxRecent = 10

// Typography is the profile the code surface is drawn with. Defaults are the
// values that matched PyCharm in step 0 a (docs/reports/0a-typography.md).
type Typography struct {
	FontFamily     string  `json:"fontFamily"`     // name shown and used in CSS
	FontPath       string  `json:"fontPath"`       // optional font file; tried first
	FontSize       float64 `json:"fontSize"`       // CSS px
	LineHeight     float64 `json:"lineHeight"`     // CSS px, not a multiplier
	Smoothing      string  `json:"smoothing"`      // -webkit-font-smoothing
	Ligatures      bool    `json:"ligatures"`      // font-variant-ligatures
	HangulFallback string  `json:"hangulFallback"` // second family in the stack
}

// DefaultTypography is the step 0 a "closest variant".
func DefaultTypography() Typography {
	return Typography{
		FontFamily:     "Droid Sans Mono Slashed",
		FontSize:       16,
		LineHeight:     23,
		Smoothing:      "auto",
		Ligatures:      false,
		HangulFallback: "Apple SD Gothic Neo",
	}
}

// LanguageServer says which program serves a language. Only the app's
// settings choose it; nothing in an opened repository can. An empty Command
// means "the first one found" of the built-in candidates for the language.
type LanguageServer struct {
	Command string   `json:"command"` // program name or absolute path
	Args    []string `json:"args"`    // nil: the built-in arguments for a known server
}

// Inlays says which hints are drawn at the end of code lines. All are on by
// default; a file that does not name one keeps the default.
type Inlays struct {
	UseCounts     bool `json:"useCounts"`     // number of uses on declaration lines
	InferredTypes bool `json:"inferredTypes"` // types of variables declared without one
	LastAuthor    bool `json:"lastAuthor"`    // last author on declaration lines (git history)
}

// View says which reading aids are on. All are on by default; a file that
// does not name one keeps the default.
type View struct {
	Wrap       bool `json:"wrap"`       // wrap long lines of prose files at the window width
	Minimap    bool `json:"minimap"`    // the minimap right of the code
	DocTypeset bool `json:"docTypeset"` // doc comments drawn as prose
}

// Chat says how the user's Claude Code is run. Only the app's settings file
// says so: neither the screen nor an opened repository can.
type Chat struct {
	Command  string `json:"command,omitempty"` // absolute path; "": the one found in the usual places
	Model    string `json:"model,omitempty"`   // "": Claude Code's own default
	Language string `json:"language"`          // of the answers
}

// ChatPanel is how the conversation panel was left.
type ChatPanel struct {
	Open    bool `json:"open"`
	Width   int  `json:"width"`   // CSS px
	Noticed bool `json:"noticed"` // the user has seen where questions go
}

// The panel's width.
const (
	DefaultChatWidth = 400
	MinChatWidth     = 280
	MaxChatWidth     = 1200
)

// Settings is the whole file.
type Settings struct {
	Chat            Chat                      `json:"chat"`
	ChatPanel       ChatPanel                 `json:"chatPanel"`
	Version         int                       `json:"version"`
	Typography      Typography                `json:"typography"`
	RecentRepos     []string                  `json:"recentRepos"`
	LanguageServers map[string]LanguageServer `json:"languageServers,omitempty"` // by language: "rust", "python"
	Inlays          Inlays                    `json:"inlays"`
	View            View                      `json:"view"`
}

// Default returns settings for a first run.
func Default() Settings {
	return Settings{Version: 1, Typography: DefaultTypography(), RecentRepos: []string{},
		Inlays:    Inlays{UseCounts: true, InferredTypes: true, LastAuthor: true},
		View:      View{Wrap: true, Minimap: true, DocTypeset: true},
		Chat:      Chat{Language: "한국어"},
		ChatPanel: ChatPanel{Width: DefaultChatWidth}}
}

// SetChatPanel saves how the conversation panel is left. A settings file that
// does not parse is left alone (the error is returned).
func (s *Store) SetChatPanel(p ChatPanel) (ChatPanel, error) {
	p.Width = min(max(p.Width, MinChatWidth), MaxChatWidth)
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return p, err
	}
	st.ChatPanel = p
	return p, s.saveLocked(st)
}

// SetView saves which reading aids are on. A settings file that does not
// parse is left alone (the error is returned).
func (s *Store) SetView(v View) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return err
	}
	st.View = v
	return s.saveLocked(st)
}

// SetInlays saves which inlays are drawn. A settings file that does not parse
// is left alone (the error is returned).
func (s *Store) SetInlays(in Inlays) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return err
	}
	st.Inlays = in
	return s.saveLocked(st)
}

// DataDir returns the data folder, without creating it.
func DataDir() (string, error) {
	if d := os.Getenv(EnvDataDir); d != "" {
		return filepath.Abs(d)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, BundleID), nil
}

// Store reads and writes the settings file.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore uses the file in dir.
func NewStore(dir string) *Store { return &Store{path: filepath.Join(dir, FileName)} }

// Path is the settings file path.
func (s *Store) Path() string { return s.path }

// Load reads the file. A missing file gives defaults. A file that does not
// parse also gives defaults, with the error so the caller can say so; it is
// not overwritten until the next Save.
func (s *Store) Load() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *Store) loadLocked() (Settings, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	st := Default()
	if err := json.Unmarshal(data, &st); err != nil {
		return Default(), fmt.Errorf("settings: %s does not parse: %w", FileName, err)
	}
	fillDefaults(&st)
	return st, nil
}

func fillDefaults(st *Settings) {
	d := DefaultTypography()
	t := &st.Typography
	if t.FontFamily == "" {
		t.FontFamily = d.FontFamily
	}
	if t.FontSize <= 0 {
		t.FontSize = d.FontSize
	}
	if t.LineHeight <= 0 {
		t.LineHeight = d.LineHeight
	}
	if t.Smoothing == "" {
		t.Smoothing = d.Smoothing
	}
	if t.HangulFallback == "" {
		t.HangulFallback = d.HangulFallback
	}
	if st.Chat.Language == "" {
		st.Chat.Language = Default().Chat.Language
	}
	st.ChatPanel.Width = min(max(st.ChatPanel.Width, MinChatWidth), MaxChatWidth)
	if st.RecentRepos == nil {
		st.RecentRepos = []string{}
	}
	if st.Version == 0 {
		st.Version = 1
	}
}

// Save writes the file atomically (temporary file in the same folder, then rename).
func (s *Store) Save(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(st)
}

func (s *Store) saveLocked(st Settings) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), FileName+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// AddRecent puts dir first in the recent list and saves. A settings file
// that does not parse is left alone (the error is returned).
func (s *Store) AddRecent(dir string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return st.RecentRepos, err
	}
	list := slices.DeleteFunc(slices.Clone(st.RecentRepos), func(p string) bool { return p == dir })
	list = append([]string{dir}, list...)
	if len(list) > MaxRecent {
		list = list[:MaxRecent]
	}
	st.RecentRepos = list
	return list, s.saveLocked(st)
}

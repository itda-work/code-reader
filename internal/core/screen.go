package core

import (
	"maps"
	"slices"

	"github.com/itda-work/code-reader/internal/lsp"
)

// EventMenu carries the name of an item of the 보기 menu (main.go).
const EventMenu = "menu"

// ScreenSettings are the settings of the screen itself.
type ScreenSettings struct {
	CodeSize int  `json:"codeSize"` // CSS px; 0: typography.fontSize
	Reopen   bool `json:"reopen"`   // open the last folder at the start
}

// Screen returns the settings of the screen itself.
func (c *Core) Screen() ScreenSettings {
	st, _ := c.store.Load()
	return ScreenSettings{CodeSize: st.CodeSize, Reopen: st.Reopens()}
}

// SetCodeSize remembers the size of the code's letters; 0 is the default.
func (c *Core) SetCodeSize(px int) (ScreenSettings, error) {
	err := c.store.SetCodeSize(px)
	return c.Screen(), err
}

// SetReopen remembers whether the last folder is opened at the start.
func (c *Core) SetReopen(on bool) (ScreenSettings, error) {
	err := c.store.SetReopen(on)
	return c.Screen(), err
}

// ServerInfo is what the settings say about the server of a language.
type ServerInfo struct {
	Language string   `json:"language"`
	Command  string   `json:"command"` // "": the one the app finds
	Args     []string `json:"args"`    // null: the app's own
}

// SettingsInfo is what the settings screen shows and cannot change. These say
// which program is run and which file goes out as the font, so only the user
// changes them, in the file itself.
type SettingsInfo struct {
	Path         string       `json:"path"`    // of the settings file
	Problem      string       `json:"problem"` // why the file is not used, "" if fine
	Servers      []ServerInfo `json:"servers"`
	ChatCommand  string       `json:"chatCommand"` // "": the one the app finds
	ChatModel    string       `json:"chatModel"`   // "": Claude Code's own default
	ChatLanguage string       `json:"chatLanguage"`
}

// SettingsInfo reads the settings file again: the user may have just edited it.
func (c *Core) SettingsInfo() SettingsInfo {
	st, err := c.store.Load()
	out := SettingsInfo{Path: c.store.Path(), Servers: []ServerInfo{},
		ChatCommand: st.Chat.Command, ChatModel: st.Chat.Model, ChatLanguage: st.Chat.Language}
	if err != nil {
		out.Problem = err.Error()
	}
	var langs []string
	for _, l := range lsp.Langs {
		langs = append(langs, string(l))
	}
	for _, l := range slices.Sorted(maps.Keys(st.LanguageServers)) { // also one the app does not know
		if !slices.Contains(langs, l) {
			langs = append(langs, l)
		}
	}
	for _, l := range langs {
		s := st.LanguageServers[l]
		out.Servers = append(out.Servers, ServerInfo{Language: l, Command: s.Command, Args: s.Args})
	}
	return out
}

// SettingsPath is the settings file, for the shell to copy.
func (c *Core) SettingsPath() string { return c.store.Path() }

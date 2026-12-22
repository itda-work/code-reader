// Command code-reader is a read-only code reader for macOS.
//
// This file and app.go are the only Go code that knows about Wails. Everything
// else lives in internal/ and is shell-agnostic, so the shell can be swapped
// (for example to Wails v3) by rewriting these two files.
package main

import (
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"

	"github.com/itda-work/code-reader/internal/core"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/settings"
	"github.com/itda-work/code-reader/internal/webpolicy"
)

//go:embed all:frontend/dist
var assets embed.FS

// wails.json is the one place the app's name is written (#11: the name is
// provisional). The window and the screen take it from here; Info.plist takes
// it from the same file at build time.
//
//go:embed wails.json
var wailsJSON []byte

// background matches the code surface (--bg in the theme), so the window frame
// and the area behind the web view are the same dark colour.
var background = &options.RGBA{R: 0x29, G: 0x2a, B: 0x35, A: 255}

func appName() string {
	var cfg struct {
		Info struct {
			ProductName string `json:"productName"`
		} `json:"info"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(wailsJSON, &cfg); err == nil {
		if cfg.Info.ProductName != "" {
			return cfg.Info.ProductName
		}
		if cfg.Name != "" {
			return cfg.Name
		}
	}
	return "code-reader"
}

func main() {
	name := appName()
	dataDir, err := settings.DataDir()
	if err != nil {
		log.Fatal(err)
	}
	app := &App{}
	c := core.New(core.Options{Name: name, DataDir: dataDir, Args: os.Args[1:], ConfirmTrust: app.confirmTrust, PickFolder: app.pickFolder})
	app.core = c

	// The standard menus. The Edit menu is what makes ⌘C (copy) work in the
	// web view; the screen sees every other shortcut first.
	appMenu := menu.NewMenu()
	appMenu.Append(menu.AppMenu())
	appMenu.Append(menu.EditMenu())
	appMenu.Append(menu.WindowMenu())

	err = wails.Run(&options.App{
		Title:            name,
		Width:            1280,
		Height:           860,
		MinWidth:         480,
		MinHeight:        320,
		BackgroundColour: background,
		Menu:             appMenu,
		AssetServer: &assetserver.Options{
			Assets: assets,
			Middleware: func(next http.Handler) http.Handler {
				return webpolicy.Middleware(fonts.Middleware(c.FontChoice)(next))
			},
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind:       []interface{}{app},
		Mac: &mac.Options{
			// The system draws no title, and the web view fills the whole
			// window (full-size content). macOS still draws the close,
			// minimise and zoom buttons at the top left, over the page; the
			// screen leaves that place empty and draws its own title band
			// (frontend/src/components/TitleBar.svelte), which drags the
			// window. The window title is still set: Mission Control and the
			// Window menu use it.
			TitleBar:   mac.TitleBarHidden(),
			Appearance: mac.NSAppearanceNameDarkAqua,
			About:      &mac.AboutInfo{Title: name, Message: "Read-only code reader"},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

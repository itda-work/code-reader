package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/assetserver"
	wailsoptions "github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"github.com/itda-work/code-reader/internal/core"
	"github.com/itda-work/code-reader/internal/webpolicy"
)

// user is the person in front of the confirmation window, played by a flag.
type user struct {
	answer string // yes, no, close, error or none
	mu     sync.Mutex
	asked  int
	last   core.TrustQuestion
}

// confirm is what core.Options gets; nil for "none", a shell without a window.
func (u *user) confirm() (core.ConfirmTrust, error) {
	switch u.answer {
	case "none":
		return nil, nil
	case "yes", "no", "close", "error":
	default:
		return nil, fmt.Errorf("-confirm %q: want yes, no, close, error or none", u.answer)
	}
	return func(q core.TrustQuestion) (string, error) {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.asked++
		u.last = q
		switch u.answer {
		case "yes":
			return q.Yes, nil
		case "no":
			return q.No, nil
		case "error":
			return "", errors.New("no window")
		}
		return "", nil
	}, nil
}

func (u *user) stats() any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return map[string]any{"asked": u.asked, "title": u.last.Title, "message": u.last.Message}
}

// policy is the middleware of the app, or for the tests' positive controls
// none ("off") or another policy.
func policy(csp string) func(http.Handler) http.Handler {
	switch csp {
	case "on":
		return webpolicy.Middleware
	case "off":
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(webpolicy.Header, csp)
			next.ServeHTTP(w, r)
		})
	}
}

// bound are the methods Wails puts at window.go.main.App (app.go).
var bound = []string{
	"Info", "Typography", "OpenRepo", "PickRepo", "CurrentRepo", "RecentRepos", "ListFiles", "ReadFile", "WatchFile",
	"Trust", "SetTrust", "Languages", "Definition", "References", "Implementation", "Outline", "Symbols", "UseCounts",
	"Calls", "Types", "Modules", "InlayTypes", "Semantic", "LastAuthors", "Inlays", "SetInlays", "View", "SetView",
	"Search", "CancelSearch", "SetTitle", "DragWindow",
	"ChatState", "ChatAsk", "ChatAttach", "ChatStop", "ChatNew", "ChatResume", "CheckPlaces", "ChatPanel", "SetChatPanel",
	"Changes", "CommitChanges", "RecentCommits", "ChangeText", "ChangeReasons", "AskReasons", "KnownReasons", "StopReasons", "ReadMarks", "ReadText", "SetRead", "SetBase", "WatchChanges",
	"KeptTexts", "ClearTexts",
	"Hover", "Highlights", "Problems", "FolderProblems", "CheckNow", "ReadOutside", "ReadImage", "WatchSide",
	"Screen", "SetCodeSize", "SetReopen", "SettingsInfo", "CopySettingsPath", "Places", "SetPlaces",
}

// wailsScripts are Wails' own scripts, read from its source folder.
type wailsScripts struct{ ipc, runtime []byte }

func (s wailsScripts) DesktopIPC() []byte       { return s.ipc }
func (s wailsScripts) WebsocketIPC() []byte     { return nil }
func (s wailsScripts) RuntimeDesktopJS() []byte { return s.runtime }

// wailsServer serves dist the way the built app does: Wails' asset server
// puts its two scripts into index.html, with the app's middleware inside it.
// dir is the Wails module's folder; other answers the harness's own routes,
// and the page too when dist is "" (it comes from vite).
func wailsServer(dir, dist string, other http.Handler, mw func(http.Handler) http.Handler) (http.Handler, error) {
	js := filepath.Join(dir, "internal/frontend/runtime")
	ipc, err := os.ReadFile(filepath.Join(js, "ipc.js"))
	if err != nil {
		return nil, err
	}
	rt, err := os.ReadFile(filepath.Join(js, "runtime_prod_desktop.js"))
	if err != nil {
		return nil, err
	}
	methods := map[string]any{}
	for _, m := range bound {
		methods[m] = map[string]string{"name": "main.App." + m}
	}
	bindings, _ := json.Marshal(map[string]any{"main": map[string]any{"App": methods}})
	o := wailsoptions.Options{Handler: other, Middleware: mw}
	if dist != "" {
		o.Assets = os.DirFS(dist)
	}
	s, err := assetserver.NewAssetServer(string(bindings), o, false, nil, wailsScripts{ipc, rt})
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Wails' asset server refuses sockets; `wails dev` passes them to vite
		if dist == "" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			other.ServeHTTP(w, r)
			return
		}
		s.ServeHTTP(w, r)
	}), nil
}

// bridge answers the messages Wails' scripts send ("C" + a method call).
// Messages without an answer (window dragging, logs) are only logged.
func bridge(call func(string, []json.RawMessage) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		msg := string(body)
		if verboseLog {
			log.Printf("bridge %.200s", msg)
		}
		if !strings.HasPrefix(msg, "C") {
			return
		}
		var c struct {
			Name       string            `json:"name"`
			Args       []json.RawMessage `json:"args"`
			CallbackID string            `json:"callbackID"`
		}
		if err := json.Unmarshal(body[1:], &c); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		out := map[string]any{"callbackid": c.CallbackID, "result": nil, "error": nil}
		var v any
		var err error
		if name, ok := strings.CutPrefix(c.Name, "main.App."); ok {
			v, err = call(name, c.Args)
		} else if c.Name == ":wails:WindowIsFullscreen" {
			v = false
		} else {
			err = fmt.Errorf("not answered here: %s", c.Name)
		}
		if err != nil {
			out["error"] = err.Error()
		} else {
			out["result"] = v
		}
		json.NewEncoder(w).Encode(out)
	}
}

// proxy passes page requests (and the live reload's socket) on to a vite
// server, like `wails dev`.
func proxy(target string) (http.Handler, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	return httputil.NewSingleHostReverseProxy(u), nil
}

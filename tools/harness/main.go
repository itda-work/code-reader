// Command harness serves the built screen (frontend/dist) and the real Go core
// over plain HTTP, for tests that drive the screen in an off-screen web view
// without starting the Wails app (which would take focus).
//
// The screen picks this transport when the page URL has ?harness=1. The core
// calls are the same ones the Wails binding exposes; the folder dialog and the
// window title are not available here.
//
//	harness -dist frontend/dist -data .scratch/data-x [-addr 127.0.0.1:0] [repo]
//
// Every answer carries the app's content security policy (-csp off takes it
// away, for positive controls). Nobody says yes to trusting a folder unless
// -confirm yes is given; ConfirmStats tells how often the question came.
// -wails <Wails' source folder> serves the page through Wails' own asset
// server, with its scripts and window.go, for webdrive -scheme wails.
// -vite <url> takes the page from a vite server instead of -dist.
//
// Two calls are only here: Menu emits what an item of the app's own menu does,
// and GET /api/clipboard gives what CopySettingsPath copied.
//
// It prints "listening http://..." on stdout once ready.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/itda-work/code-reader/internal/author"
	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/core"
	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/search"
	"github.com/itda-work/code-reader/internal/settings"
)

type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

var verboseLog bool

func (h *hub) Emit(name string, data any) {
	b, _ := json.Marshal(map[string]any{"name": name, "data": data})
	if verboseLog {
		log.Printf("event %s", b)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- b:
		default:
		}
	}
}

func (h *hub) serve(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", 500)
		return
	}
	ch := make(chan []byte, 512)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, ": ok\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
	}
}

// shown is a text the app gives to the system: the window title, the clipboard.
type shown struct {
	mu   sync.Mutex
	text string
}

func (s *shown) set(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text = text
}

func (s *shown) serve(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	json.NewEncoder(w).Encode(s.text)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	dist := flag.String("dist", "frontend/dist", "built screen")
	data := flag.String("data", "", "settings folder (required; keep it under .scratch/)")
	name := flag.String("name", "code-reader", "app name")
	verbose := flag.Bool("v", false, "log calls and events to stderr")
	noFont := flag.Bool("no-font-file", os.Getenv("HARNESS_NO_FONT") != "", "do not look for the reference font (to see the fallback state); also with HARNESS_NO_FONT=1")
	pick := flag.String("pick", "", "the folder the user picks in the folder dialog; empty: cancelled")
	modPar := flag.Int("modpar", 0, "files asked at once while making the module index (0: the default)")
	who := &user{}
	flag.StringVar(&who.answer, "confirm", "no", "the answer when asked whether to trust a folder: yes, no, close, error, or none for a shell that cannot ask")
	csp := flag.String("csp", "on", "content security policy: on (the app's), off, or the text of another one")
	wailsDir := flag.String("wails", "", "serve the page through Wails' asset server; the Wails module's folder")
	vite := flag.String("vite", "", "take the page from this vite server instead of -dist")
	flag.Parse()
	confirm, err := who.confirm()
	if err != nil {
		log.Fatal(err)
	}
	if *modPar > 0 {
		lsp.ModParallel = *modPar
	}
	verboseLog = *verbose
	if *data == "" {
		log.Fatal("-data is required")
	}
	var cands []fonts.Candidate // nil: the usual places
	if *noFont {
		cands = []fonts.Candidate{}
	}
	c := core.New(core.Options{Name: *name, DataDir: *data, Args: flag.Args(), FontCandidates: cands, ConfirmTrust: confirm,
		PickFolder: func() (string, error) { return *pick, nil }})
	h := &hub{subs: map[chan []byte]struct{}{}}
	c.SetEmitter(h)

	var title, clipboard shown
	call := func(method string, args []json.RawMessage) (any, error) {
		str := func(i int) string {
			var s string
			if i < len(args) {
				json.Unmarshal(args[i], &s)
			}
			return s
		}
		num := func(i int) (n int) {
			if i < len(args) {
				json.Unmarshal(args[i], &n)
			}
			return n
		}
		yes := func(i int) (on bool) {
			if i < len(args) {
				json.Unmarshal(args[i], &on)
			}
			return on
		}
		switch method {
		case "Info":
			return c.Info(), nil
		case "Typography":
			return c.Typography(), nil
		case "OpenRepo":
			return c.OpenRepo(str(0))
		case "PickRepo":
			return c.PickRepo()
		case "CurrentRepo":
			return c.CurrentRepo(), nil
		case "RecentRepos":
			return c.RecentRepos(), nil
		case "ListFiles":
			return c.ListFiles()
		case "ReadFile":
			return c.ReadFile(str(0))
		case "WatchFile":
			return nil, c.WatchFile(str(0), str(1))
		case "Trust":
			return c.Trust()
		case "SetTrust":
			var on bool
			if len(args) > 0 {
				json.Unmarshal(args[0], &on)
			}
			return c.SetTrust(on)
		case "ConfirmStats":
			// for the tests: how often the user was asked, and what was shown
			return who.stats(), nil
		case "Languages":
			return c.Languages(), nil
		case "Definition", "References", "Implementation":
			var line, col int
			if len(args) > 2 {
				json.Unmarshal(args[1], &line)
				json.Unmarshal(args[2], &col)
			}
			switch method {
			case "Definition":
				return c.Definition(str(0), line, col)
			case "References":
				return c.References(str(0), line, col)
			}
			return c.Implementation(str(0), line, col)
		case "Hover":
			return c.Hover(str(0), num(1), num(2))
		case "Highlights":
			return c.Highlights(str(0), num(1), num(2))
		case "Problems":
			return c.Problems(str(0))
		case "FolderProblems":
			return c.FolderProblems(str(0))
		case "CheckNow":
			return nil, c.CheckNow(str(0))
		case "ReadOutside":
			return c.ReadOutside(str(0))
		case "ReadImage":
			return c.ReadImage(str(0))
		case "WatchSide":
			return nil, c.WatchSide(str(0), str(1))
		case "Screen":
			return c.Screen(), nil
		case "SetCodeSize":
			return c.SetCodeSize(num(0))
		case "SetReopen":
			return c.SetReopen(yes(0))
		case "SettingsInfo":
			return c.SettingsInfo(), nil
		case "CopySettingsPath":
			clipboard.set(c.SettingsPath())
			return nil, nil
		case "Places":
			return c.Places()
		case "SetPlaces":
			var p places.Places
			if len(args) > 1 {
				json.Unmarshal(args[1], &p)
			}
			return nil, c.SetPlaces(str(0), p)
		case "Menu":
			h.Emit(core.EventMenu, str(0))
			return nil, nil
		case "Calls", "Types":
			var line, col int
			if len(args) > 2 {
				json.Unmarshal(args[1], &line)
				json.Unmarshal(args[2], &col)
			}
			if method == "Calls" {
				return c.Calls(str(0), line, col, str(3), str(4))
			}
			return c.Types(str(0), line, col, str(3), str(4))
		case "Modules":
			return c.Modules(str(0), str(1), str(2))
		case "ModStats":
			// for the size test: module requests and the index's state
			if m := c.LangManager(); m != nil {
				return m.ModStats(), nil
			}
			return lsp.ModStats{}, nil
		case "RelStats":
			// for the size test: requests the pictures sent to servers
			if m := c.LangManager(); m != nil {
				return map[string]int64{"asked": m.RelStats()}, nil
			}
			return map[string]int64{}, nil
		case "Outline":
			return c.Outline(str(0))
		case "Symbols":
			return c.Symbols(str(0))
		case "UseCounts":
			var at []lsp.Position
			if len(args) > 1 {
				json.Unmarshal(args[1], &at)
			}
			return c.UseCounts(str(0), at)
		case "InlayTypes":
			var from, to int
			if len(args) > 2 {
				json.Unmarshal(args[1], &from)
				json.Unmarshal(args[2], &to)
			}
			return c.InlayTypes(str(0), from, to)
		case "Semantic":
			return c.Semantic(str(0))
		case "LastAuthors":
			var decls []author.Decl
			if len(args) > 2 {
				json.Unmarshal(args[2], &decls)
			}
			return c.LastAuthors(str(0), str(1), decls)
		case "HistoryStats":
			// for the tests: git processes started to read history
			return map[string]int64{"starts": gitlist.HistoryStarts()}, nil
		case "Inlays":
			return c.Inlays(), nil
		case "SetInlays":
			var in settings.Inlays
			if len(args) > 0 {
				json.Unmarshal(args[0], &in)
			}
			return c.SetInlays(in)
		case "View":
			return c.View(), nil
		case "SetView":
			var v settings.View
			if len(args) > 0 {
				json.Unmarshal(args[0], &v)
			}
			return c.SetView(v)
		case "Search":
			var o search.Options
			if len(args) > 0 {
				json.Unmarshal(args[0], &o)
			}
			return c.Search(o)
		case "CancelSearch":
			c.CancelSearch()
			return nil, nil
		case "CountStats":
			// for the size test: uses questions sent to servers, counts from memory
			if m := c.LangManager(); m != nil {
				asked, mem := m.CountStats()
				return map[string]int64{"asked": asked, "fromMemory": mem}, nil
			}
			return map[string]int64{}, nil
		case "ChatState":
			return c.ChatState()
		case "ChatAsk", "ChatAttach":
			var q chat.Question
			if len(args) > 0 {
				json.Unmarshal(args[0], &q)
			}
			if method == "ChatAsk" {
				return c.ChatAsk(q)
			}
			return c.ChatAttach(q)
		case "ChatStop":
			c.ChatStop()
			return nil, nil
		case "ChatNew":
			return c.ChatNew()
		case "ChatResume":
			return c.ChatResume()
		case "CheckPlaces":
			var places []chat.Place
			if len(args) > 0 {
				json.Unmarshal(args[0], &places)
			}
			return c.CheckPlaces(places)
		case "ChatPanel":
			return c.ChatPanel(), nil
		case "SetChatPanel":
			var p settings.ChatPanel
			if len(args) > 0 {
				json.Unmarshal(args[0], &p)
			}
			return c.SetChatPanel(p)
		case "Changes":
			return c.Changes(str(0))
		case "RecentCommits":
			return c.RecentCommits(yes(0))
		case "CommitChanges":
			var commits []string
			if len(args) > 0 {
				json.Unmarshal(args[0], &commits)
			}
			return c.CommitChanges(commits)
		case "ChangeText":
			return c.ChangeText(num(0), str(1))
		case "ChangeReasons":
			var hunks []changes.Hunk
			if len(args) > 4 {
				if err := json.Unmarshal(args[4], &hunks); err != nil {
					return nil, err
				}
			}
			return c.ChangeReasons(num(0), str(1), str(2), str(3), hunks)
		case "AskReasons", "KnownReasons":
			var rows []core.ReasonRow
			if len(args) > 3 {
				if err := json.Unmarshal(args[3], &rows); err != nil {
					return nil, err
				}
			}
			if method == "KnownReasons" {
				return c.KnownReasons(num(0), str(1), str(2), rows)
			}
			return c.AskReasons(num(0), str(1), str(2), rows)
		case "StopReasons":
			c.StopReasons()
			return nil, nil
		case "ReadMarks":
			var paths []string
			if len(args) > 1 {
				json.Unmarshal(args[1], &paths)
			}
			return c.ReadMarks(num(0), paths)
		case "ReadText":
			return c.ReadText(num(0), str(1), str(2))
		case "KeptTexts":
			return c.KeptTexts()
		case "ClearTexts":
			return nil, c.ClearTexts(yes(0))
		case "SetRead":
			var set int
			var units map[string][]string
			if len(args) > 3 {
				json.Unmarshal(args[0], &set)
				json.Unmarshal(args[3], &units)
			}
			return c.SetRead(set, str(1), str(2), units, yes(4))
		case "SetBase":
			return nil, c.SetBase(str(0))
		case "WatchChanges":
			var on bool
			if len(args) > 0 {
				json.Unmarshal(args[0], &on)
			}
			return nil, c.WatchChanges(on)
		case "SetTitle":
			title.set(str(0))
			return nil, nil
		case "DragWindow": // no window here; the call shows in the log (-v)
			return nil, nil
		}
		return nil, fmt.Errorf("unknown method %q", method)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/events", h.serve)
	mux.HandleFunc("GET /api/title", title.serve)
	mux.HandleFunc("GET /api/clipboard", clipboard.serve)
	mux.HandleFunc("POST /api/{method}", func(w http.ResponseWriter, r *http.Request) {
		var args []json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&args); err != nil && err.Error() != "EOF" {
			http.Error(w, err.Error(), 400)
			return
		}
		t0 := time.Now()
		v, err := call(r.PathValue("method"), args)
		// how long the core took, for the size test's breakdown
		w.Header().Set("Server-Timing", fmt.Sprintf("core;dur=%.1f", float64(time.Since(t0).Microseconds())/1000))
		if *verbose && r.PathValue("method") != "ListFiles" {
			log.Printf("call %s %s err=%v", r.PathValue("method"), args, err)
		}
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"value": v})
	})
	mux.HandleFunc("POST /__bridge", bridge(call))
	page := http.FileServer(http.Dir(*dist))
	if *vite != "" {
		if page, err = proxy(*vite); err != nil {
			log.Fatal(err)
		}
	}
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".html") || r.URL.Path == "/" {
			w.Header().Set("Cache-Control", "no-store")
		}
		page.ServeHTTP(w, r)
	}))
	// the same two layers, in the same order, as main.go
	mw := func(next http.Handler) http.Handler { return policy(*csp)(fonts.Middleware(c.FontChoice)(next)) }
	handler := mw(mux)
	if *wailsDir != "" {
		if *vite != "" {
			*dist = ""
		}
		if handler, err = wailsServer(*wailsDir, *dist, mux, mw); err != nil {
			log.Fatal(err)
		}
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("listening http://%s/\n", ln.Addr())
	os.Stdout.Sync()
	log.Fatal(http.Serve(ln, handler))
}

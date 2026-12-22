package fonts

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLocateOrder(t *testing.T) {
	dir := t.TempDir()
	// all there at first; each is taken away once it was seen to win
	places := []Candidate{
		{filepath.Join(dir, "mine.ttf"), "settings"},
		{filepath.Join(dir, "PyCharm.app", FontFile), "pycharm"},
		{filepath.Join(dir, "home", FontFile), "user"},
		{filepath.Join(dir, "machine", FontFile), "machine"},
	}
	for _, p := range places {
		os.MkdirAll(filepath.Dir(p.Path), 0o755)
		os.WriteFile(p.Path, []byte("font"), 0o644)
	}
	for _, p := range places {
		c := Locate("Droid Sans Mono Slashed", places[0].Path, places[1:])
		if c.Source != p.Source || c.path != p.Path || c.File != filepath.Base(p.Path) || c.Fallback || c.URL != Route {
			t.Errorf("want %s: %+v", p.Source, c)
		}
		os.Remove(p.Path)
	}
	c := Locate("Droid Sans Mono Slashed", "", places[1:])
	if c.Source != "system" || !c.Fallback || c.Family != SystemFamily || c.URL != "" {
		t.Errorf("system last: %+v", c)
	}
}

func TestCandidates(t *testing.T) {
	home := t.TempDir()
	tb := filepath.Join(home, "Library/Application Support/JetBrains/Toolbox/apps/pycharm/ch-0/2026.3/PyCharm.app",
		"Contents/jbr/Contents/Home/lib/fonts", FontFile)
	os.MkdirAll(filepath.Dir(tb), 0o755)
	os.WriteFile(tb, []byte("x"), 0o644)
	cands := Candidates(home)
	if !strings.HasPrefix(cands[0].Path, "/Applications/PyCharm.app/") {
		t.Errorf("first candidate %q", cands[0])
	}
	want := []Candidate{{tb, "pycharm"}, {home + "/Library/Fonts/" + FontFile, "user"}, {"/Library/Fonts/" + FontFile, "machine"}}
	if got := cands[len(cands)-3:]; !slices.Equal(got, want) {
		t.Errorf("last three %v, want %v", got, want)
	}
}

func TestMiddleware(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, FontFile)
	os.WriteFile(p, []byte("FONTDATA"), 0o644)
	choice := Locate("X", "", []Candidate{{p, "user"}})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next") })
	h := Middleware(func() Choice { return choice })(next)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", Route, nil))
	if rec.Body.String() != "FONTDATA" || rec.Header().Get("Content-Type") != "font/ttf" {
		t.Errorf("font: %q %q", rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/index.html", nil))
	if rec.Body.String() != "next" {
		t.Errorf("pass-through: %q", rec.Body.String())
	}
	choice = Locate("X", "", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", Route, nil))
	if rec.Code != 404 {
		t.Errorf("system font should 404, got %d", rec.Code)
	}
}

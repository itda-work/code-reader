package fonts

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocateOrder(t *testing.T) {
	dir := t.TempDir()
	set := filepath.Join(dir, "mine.ttf")
	py := filepath.Join(dir, "PyCharm.app", PyCharmFontFile)
	for _, p := range []string{set, py} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("font:"+filepath.Base(p)), 0o644)
	}
	missing := filepath.Join(dir, "none.ttf")

	if c := Locate("Droid Sans Mono Slashed", set, []string{py}); c.Source != "settings" || c.Fallback || c.File != "mine.ttf" {
		t.Errorf("settings first: %+v", c)
	}
	if c := Locate("Droid Sans Mono Slashed", missing, []string{missing, py}); c.Source != "pycharm" || c.Fallback || c.URL != Route {
		t.Errorf("pycharm next: %+v", c)
	}
	c := Locate("Droid Sans Mono Slashed", "", []string{missing})
	if c.Source != "system" || !c.Fallback || c.Family != SystemFamily || c.URL != "" {
		t.Errorf("system last: %+v", c)
	}
}

func TestPyCharmCandidates(t *testing.T) {
	home := t.TempDir()
	tb := filepath.Join(home, "Library/Application Support/JetBrains/Toolbox/apps/pycharm/ch-0/2026.3/PyCharm.app",
		"Contents/jbr/Contents/Home/lib/fonts", PyCharmFontFile)
	os.MkdirAll(filepath.Dir(tb), 0o755)
	os.WriteFile(tb, []byte("x"), 0o644)
	cands := PyCharmCandidates(home)
	if !strings.HasPrefix(cands[0], "/Applications/PyCharm.app/") {
		t.Errorf("first candidate %q", cands[0])
	}
	if cands[len(cands)-1] != tb {
		t.Errorf("toolbox install not found: %v", cands)
	}
}

func TestMiddleware(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, PyCharmFontFile)
	os.WriteFile(p, []byte("FONTDATA"), 0o644)
	choice := Locate("X", "", []string{p})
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

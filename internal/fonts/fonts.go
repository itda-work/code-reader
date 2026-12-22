// Package fonts finds the code font file and serves it to the web view.
//
// Search order: the path in settings, the font folder inside a PyCharm app
// bundle (a few common install places), the user's and then the machine's font
// folder, and last the system monospace font. The font file is never copied
// into the repository or the app.
package fonts

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Route is where the chosen font file is served. The web view asks for it
// from the same origin as the page.
const Route = "/__font/code"

// FontFile is the file name of the reference font: the one in PyCharm's
// runtime, and the one looked for in the font folders.
const FontFile = "DroidSansMonoSlashed.ttf"

// Candidate is a place to look for the font; Source goes into Choice.
type Candidate struct{ Path, Source string }

// Candidates lists every place looked at after the settings, in order. home is
// the user's home folder.
func Candidates(home string) []Candidate {
	var out []Candidate
	for _, p := range pyCharmFonts(home) {
		out = append(out, Candidate{p, "pycharm"})
	}
	return append(out,
		Candidate{filepath.Join(home, "Library/Fonts", FontFile), "user"},
		Candidate{filepath.Join("/Library/Fonts", FontFile), "machine"})
}

// SystemFamily is the CSS family used when no font file is found.
const SystemFamily = "Menlo"

// Choice is the outcome of the search, shown on screen.
type Choice struct {
	Family   string `json:"family"`   // family the screen should use
	URL      string `json:"url"`      // where to load it from, "" for a system font
	Source   string `json:"source"`   // "settings", "pycharm", "user" or "machine" (font folders), or "system"
	Fallback bool   `json:"fallback"` // the reference font was not found
	Wanted   string `json:"wanted"`   // the family the profile asked for
	File     string `json:"file"`     // base name of the served file, "" for system
	path     string
}

// pyCharmFonts lists where a PyCharm bundle's font folder usually is.
func pyCharmFonts(home string) []string {
	const inBundle = "Contents/jbr/Contents/Home/lib/fonts/" + FontFile
	names := []string{"PyCharm.app", "PyCharm CE.app", "PyCharm Professional Edition.app", "PyCharm Community Edition.app"}
	var out []string
	for _, base := range []string{"/Applications", filepath.Join(home, "Applications")} {
		for _, n := range names {
			out = append(out, filepath.Join(base, n, inBundle))
		}
	}
	// Older JetBrains Toolbox versions keep apps as apps/<product>/<channel>/<build>/X.app.
	tb := filepath.Join(home, "Library/Application Support/JetBrains/Toolbox/apps")
	var m []string
	for _, pat := range []string{"*/*.app", "*/*/*/*.app"} {
		found, _ := filepath.Glob(filepath.Join(tb, pat, inBundle))
		m = append(m, found...)
	}
	sort.Strings(m)
	for _, p := range m {
		if strings.Contains(strings.ToLower(p), "pycharm") {
			out = append(out, p)
		}
	}
	return out
}

// Locate picks the font. wanted is the family the profile names; settingsPath
// is the optional file from settings; candidates are tried after it.
func Locate(wanted, settingsPath string, candidates []Candidate) Choice {
	if settingsPath != "" && isFile(settingsPath) {
		return Choice{Family: wanted, Wanted: wanted, URL: Route, Source: "settings",
			File: filepath.Base(settingsPath), path: settingsPath}
	}
	for _, c := range candidates {
		if isFile(c.Path) {
			return Choice{Family: wanted, Wanted: wanted, URL: Route, Source: c.Source,
				File: filepath.Base(c.Path), path: c.Path}
		}
	}
	return Choice{Family: SystemFamily, Wanted: wanted, Source: "system", Fallback: true}
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// Middleware serves the chosen font at Route and passes every other request on.
// get is called per request so a changed choice takes effect without restart.
func Middleware(get func() Choice) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != Route {
				next.ServeHTTP(w, r)
				return
			}
			c := get()
			if c.path == "" {
				http.NotFound(w, r)
				return
			}
			f, err := os.Open(c.path)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			fi, err := f.Stat()
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", contentType(c.path))
			w.Header().Set("Cache-Control", "no-store")
			http.ServeContent(w, r, "", fi.ModTime(), f)
		})
	}
}

func contentType(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".otf":
		return "font/otf"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	default:
		return "font/ttf"
	}
}

package webpolicy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// directives splits a policy into name -> sources.
func directives(p string) map[string][]string {
	m := map[string][]string{}
	for _, d := range strings.Split(p, ";") {
		if f := strings.Fields(d); len(f) > 0 {
			m[f[0]] = f[1:]
		}
	}
	return m
}

// loose lists what no build may allow: scripts other than the app's files, and
// any source outside this machine.
func loose(p string) (bad []string) {
	d := directives(p)
	if got := strings.Join(d["default-src"], " "); got != "'none'" {
		bad = append(bad, "default-src "+got)
	}
	if got := strings.Join(d["script-src"], " "); got != "'self'" {
		bad = append(bad, "script-src "+got)
	}
	for _, name := range []string{"base-uri", "form-action", "frame-src", "object-src"} {
		if got := strings.Join(d[name], " "); got != "'none'" {
			bad = append(bad, name+" "+got)
		}
	}
	for name, srcs := range d {
		for _, s := range srcs {
			switch {
			case s == "'none'", s == "'self'", s == "'unsafe-inline'" && name == "style-src-elem":
			case s == "blob:" && name == "worker-src":
			case strings.HasPrefix(s, "ws://wails.localhost:"), strings.HasPrefix(s, "ws://localhost:"), strings.HasPrefix(s, "ws://127.0.0.1:"):
			default:
				bad = append(bad, name+" "+s)
			}
		}
	}
	return bad
}

func TestPolicy(t *testing.T) {
	// control: the check sees each loosening in made-up policies
	for _, p := range []string{
		"script-src 'self'",
		strings.Replace(Policy, "script-src 'self'", "script-src 'self' 'unsafe-inline'", 1),
		strings.Replace(Policy, "script-src 'self'", "script-src 'self' 'unsafe-eval'", 1),
		strings.Replace(Policy, "font-src 'self'", "font-src *", 1),
		strings.Replace(Policy, "style-src 'self'", "style-src 'self' 'unsafe-inline'", 1),
		strings.Replace(Policy, "connect-src 'self'", "connect-src 'self' https:", 1),
		strings.Replace(Policy, "base-uri 'none'; ", "", 1),
	} {
		if len(loose(p)) == 0 {
			t.Errorf("control: nothing found in %q", p)
		}
	}
	if bad := loose(Policy); len(bad) != 0 {
		t.Errorf("the policy allows %v", bad)
	}
	t.Log(Policy)
}

func TestMiddleware(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
		}
	}))
	for _, p := range []string{"/", "/missing"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if got := rec.Header().Get(Header); got != Policy {
			t.Errorf("%s (%d): %q", p, rec.Code, got)
		}
	}
}

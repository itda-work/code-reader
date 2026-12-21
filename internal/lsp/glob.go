package lsp

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

// glob is one file-watcher pattern a server registered, matched against
// absolute paths.
type glob struct {
	re *regexp.Regexp
}

func (g glob) match(abs string) bool { return g.re.MatchString(abs) }

// parseGlobPattern reads an LSP GlobPattern: a string, or a RelativePattern
// {baseUri, pattern}. A relative string pattern is taken relative to root.
func parseGlobPattern(raw json.RawMessage, root string) (glob, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return compileGlob(s, root)
	}
	var rp struct {
		BaseURI json.RawMessage `json:"baseUri"`
		Pattern string          `json:"pattern"`
	}
	if json.Unmarshal(raw, &rp) != nil {
		return glob{}, false
	}
	var base string
	if json.Unmarshal(rp.BaseURI, &base) != nil {
		var wf struct {
			URI string `json:"uri"`
		}
		if json.Unmarshal(rp.BaseURI, &wf) != nil {
			return glob{}, false
		}
		base = wf.URI
	}
	p, ok := uriPath(base)
	if !ok {
		return glob{}, false
	}
	return compileGlob(rp.Pattern, p)
}

func compileGlob(pat, base string) (glob, bool) {
	if pat == "" {
		return glob{}, false
	}
	if !strings.HasPrefix(pat, "/") {
		pat = strings.TrimSuffix(filepath.ToSlash(base), "/") + "/" + pat
	}
	var b strings.Builder
	b.WriteString("^")
	inBrace := 0
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch c {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				i++
				if i+1 < len(pat) && pat[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '{':
			inBrace++
			b.WriteString("(?:")
		case '}':
			if inBrace > 0 {
				inBrace--
				b.WriteString(")")
			} else {
				b.WriteString(`\}`)
			}
		case ',':
			if inBrace > 0 {
				b.WriteString("|")
			} else {
				b.WriteString(",")
			}
		case '[':
			j := strings.IndexByte(pat[i:], ']')
			if j < 0 {
				b.WriteString(`\[`)
				continue
			}
			cls := pat[i+1 : i+j]
			if strings.HasPrefix(cls, "!") {
				cls = "^" + cls[1:]
			}
			b.WriteString("[" + cls + "]")
			i += j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return glob{}, false
	}
	return glob{re: re}, true
}

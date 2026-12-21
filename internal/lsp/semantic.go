package lsp

import "strings"

// The semantic highlighting table: which tokens of a language server's
// semantic tokens the screen marks, and how. This is the only place that
// decides it. The screen draws each look as a class (frontend/src/lib/cm/
// overlays.ts, .cm-sem-<look>); every other token keeps its syntax colour.
//
// The reference screen leaves most identifiers in the body colour, so only
// what syntax cannot tell and what matters when reading is marked:
//
//	look      what                                             server tokens
//	mutable   a name through which a value can change: a      variable, parameter or self (keyword or
//	          `mut` binding or a `&mut` one (Rust), at its    parameter) with the modifier "mutable",
//	          declaration and every use, macro calls too:      whether or not it is a "reference"
//	          underlined
//	self      Python's self and cls, in the colour of          selfParameter, clsParameter (ty)
//	          Rust's self
//
// A token may take both looks; Look then names both, in table order
// ("mutable self").
// rust-analyzer also puts "mutable" on compound assignment operators (+=);
// those are not names and are left alone. The reference screen (PyCharm)
// underlines `f` of `f: &mut Formatter` at its declaration and every use.
type semRule struct {
	types []string // token types (any of)
	has   string   // modifier that must be set ("" for none)
	not   string   // modifier that must not be set ("" for none)
	look  string
}

var semTable = []semRule{
	{types: []string{"variable", "parameter", "selfKeyword", "selfParameter"}, has: "mutable", look: "mutable"},
	{types: []string{"selfParameter", "clsParameter"}, look: "self"},
}

// semLegend is what a server announced, compiled against semTable: for each
// token type index, the rules that may apply.
type semLegend struct {
	rules [][]compiledRule // by token type index
}

type compiledRule struct {
	has, not uint32 // modifier bits
	look     string
}

func compileLegend(types, mods []string) semLegend {
	bit := func(name string) (uint32, bool) {
		if name == "" {
			return 0, true
		}
		for i, m := range mods {
			if m == name && i < 32 {
				return 1 << i, true
			}
		}
		return 0, false
	}
	lg := semLegend{rules: make([][]compiledRule, len(types))}
	for ti, t := range types {
		for _, r := range semTable {
			match := false
			for _, rt := range r.types {
				if rt == t {
					match = true
				}
			}
			if !match {
				continue
			}
			has, ok := bit(r.has)
			if !ok {
				continue // the server has no such modifier: the rule cannot apply
			}
			not, _ := bit(r.not) // unknown: never set
			lg.rules[ti] = append(lg.rules[ti], compiledRule{has: has, not: not, look: r.look})
		}
	}
	return lg
}

// Mark is one marked token: 1-based line, UTF-16 column and length.
type Mark struct {
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Len  int    `json:"len"`
	Look string `json:"look"`
}

// decodeTokens turns the relative token data of LSP semantic tokens (five
// numbers per token: line delta, start delta, length, type, modifiers) into
// the marks the table asks for.
func decodeTokens(data []uint32, lg semLegend) []Mark {
	out := []Mark{}
	line, col := 0, 0
	for i := 0; i+4 < len(data); i += 5 {
		dl, dc, n, t, mods := int(data[i]), int(data[i+1]), int(data[i+2]), int(data[i+3]), data[i+4]
		if dl > 0 {
			line += dl
			col = dc
		} else {
			col += dc
		}
		if t < 0 || t >= len(lg.rules) {
			continue
		}
		// every look that applies, in table order ("self mutable")
		look := ""
		for _, r := range lg.rules[t] {
			if mods&r.has == r.has && mods&r.not == 0 && !strings.Contains(" "+look+" ", " "+r.look+" ") {
				look = strings.TrimSpace(look + " " + r.look)
			}
		}
		if look != "" {
			out = append(out, Mark{Line: line + 1, Col: col, Len: n, Look: look})
		}
	}
	return out
}

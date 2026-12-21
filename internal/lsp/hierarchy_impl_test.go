package lsp

import (
	"strings"
	"testing"
)

// implTraitAt reads an impl head back from its self type, over lines.
func TestImplTraitAt(t *testing.T) {
	for _, c := range []struct {
		text string
		typ  string // the self type's name; the place given is its first letter
		want string // the trait's name found there, "" for none
	}{
		{"impl Shape for Square {", "Square {", "Shape"},
		{"impl<T: Clone> Convert<u32> for Wrap<T> {", "Wrap<T> {", "Convert"},
		{"impl<T: Clone + Default + Send + Sync + 'static> Convert<u32>\n    for Wrap<T>\n{", "Wrap<T>\n{", "Convert"},
		{"impl<T>\n    Convert<String> for Wrap<T>\nwhere\n    T: Clone,\n{", "Wrap<T>\nwhere", "Convert"},
		{"impl<F: Fn(u32) -> u32> a::b::Apply<F>\n    for crate::x::Wrap<F>\n{", "Wrap<F>\n{", "Apply"},
		{"impl !Send for Raw {}", "Raw {}", "Send"},
		{"impl Square {", "Square {", ""},
		{"impl<T> Wrap<T> {", "Wrap<T> {", ""},
		{"// impl Fake for X\nimpl Wrap2 {", "Wrap2 {", ""},
		{"fn implement() {}\nimpl Shape for 한글타입 {", "한글타입 {", "Shape"},
	} {
		lines := strings.Split(c.text, "\n")
		i := strings.LastIndex(c.text, c.typ)
		line := strings.Count(c.text[:i], "\n") + 1
		col := utf16Count(c.text[strings.LastIndex(c.text[:i], "\n")+1 : i])
		p, ok := implTraitAt(lines, Position{Line: line, Col: col})
		got := ""
		if ok {
			got = wordAt(lines[p.Line-1], p.Col)
		}
		if got != c.want {
			t.Errorf("%q: trait %q at %+v, want %q", c.text, got, p, c.want)
		}
	}
}

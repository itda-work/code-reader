import { describe, expect, it } from "vitest";
import { EditorState } from "@codemirror/state";
import { ensureSyntaxTree } from "@codemirror/language";
import { rust } from "@codemirror/lang-rust";
import { python } from "@codemirror/lang-python";
import { docRanges, isRustDoc } from "./docComments";
import { guideLevels, indentColumns } from "./indentGuides";

function docs(src: string, lang: any): string[] {
  const s = EditorState.create({ doc: src, extensions: [lang] });
  ensureSyntaxTree(s, s.doc.length, 5000);
  return docRanges(s).map((r) => s.sliceDoc(r.from, r.to));
}

describe("doc comments", () => {
  it("classifies Rust comment prefixes", () => {
    expect(["///", "//!", "/**", "/*!"].map(isRustDoc)).toEqual([true, true, true, true]);
    expect(["//", "////", "/*", "/***", "/**/"].map(isRustDoc)).toEqual([false, false, false, false, false]);
  });
  it("finds Rust doc comments and not plain ones", () => {
    const src = "//! inner\n/// outer\n// plain\n//// four\n/** block */\n/* plain */\nfn f() {}\n";
    expect(docs(src, rust())).toEqual(["//! inner", "/// outer", "/** block */"]);
  });
  it("finds Python docstrings only in docstring position", () => {
    const src = [
      '"""module"""', "import os", "class A:", '    """class"""', "    def f(self):", "        # note",
      '        """function"""', '        x = "not doc"', '        """not first"""', "def g(): pass", '"""late"""', "",
    ].join("\n");
    expect(docs(src, python())).toEqual(['"""module"""', '"""class"""', '"""function"""']);
  });
});

describe("indent guides", () => {
  it("measures indentation", () => {
    expect(indentColumns("    x", 4)).toBe(4);
    expect(indentColumns("\tx", 4)).toBe(4);
    expect(indentColumns("  \tx", 4)).toBe(4);
    expect(indentColumns("   ", 4)).toBe(-1);
  });
  it("gives blank lines the smaller neighbour level", () => {
    expect(guideLevels(["fn f() {", "    a", "", "        b", "", "}"], 4, 4)).toEqual([0, 1, 1, 2, 0, 0]);
  });
});

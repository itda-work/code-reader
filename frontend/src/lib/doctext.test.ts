import { describe, expect, it } from "vitest";
import { EditorSelection, EditorState } from "@codemirror/state";
import { ensureSyntaxTree } from "@codemirror/language";
import { rust } from "@codemirror/lang-rust";
import { python } from "@codemirror/lang-python";
import {
  codePath, docstringBody, fenceIsRust, groupRustLines, keepReadingLine, linkKind, pyInline, pyParagraphs, sourceAt, stripRustBlock,
  stripRustLines, trimDocstring, visibleRustLines,
} from "./doctext";
import { docField, findBlocks, toggleRaw } from "./cm/docTypeset";

const src = (lines: string[], first = 1) => lines.map((text, i) => ({ number: first + i, from: 0, text }));

describe("Python docstrings", () => {
  it("takes prefixes and quotes off", () => {
    expect(docstringBody('"""a\n  b"""')).toBe("a\n  b");
    expect(docstringBody("r'''x'''")).toBe("x");
    expect(docstringBody('"one"')).toBe("one");
  });
  it("trims as PEP 257 says", () => {
    expect(trimDocstring("Summary.\n\n    Body line\n      more\n    ")).toBe("Summary.\n\nBody line\n  more");
    expect(trimDocstring("\n    First.\n    Second.\n")).toBe("First.\nSecond.");
    expect(trimDocstring("\tTab.\n\tx")).toBe("Tab.\nx");
  });
  it("joins the lines of a paragraph", () => {
    expect(pyParagraphs("One\ntwo.\n\nThree.")).toEqual([
      { lines: ["One two."], keep: false },
      { lines: ["Three."], keep: false },
    ]);
  });
  it("keeps line breaks in sections, lists, indented lines and underlined heads", () => {
    const p = pyParagraphs("Args:\n    x: a.\n    y: b.\n\n- one\n- two\n\nParameters\n----------\nx : int\n\nplain\n  indented");
    expect(p.map((x) => x.keep)).toEqual([true, true, true, true]);
    expect(p[0].lines).toEqual(["Args:", "    x: a.", "    y: b."]);
  });
  it("shows ``x`` and `x` as code", () => {
    expect(pyInline("use ``a`` or `b`.")).toEqual([
      { code: false, text: "use " }, { code: true, text: "a" }, { code: false, text: " or " }, { code: true, text: "b" }, { code: false, text: "." },
    ]);
  });
});

describe("Rust doc blocks", () => {
  it("groups runs of one marker on consecutive lines", () => {
    expect(groupRustLines([
      { line: 1, marker: "//!" }, { line: 2, marker: "//!" }, { line: 4, marker: "///" }, { line: 5, marker: "///" }, { line: 6, marker: "//!" }, { line: 8, marker: "///" },
    ])).toEqual([
      { first: 1, last: 2, marker: "//!" }, { first: 4, last: 5, marker: "///" }, { first: 6, last: 6, marker: "//!" }, { first: 8, last: 8, marker: "///" },
    ]);
  });
  it("takes /// off with the common indentation, keeping relative indentation", () => {
    const r = stripRustLines(src(["    /// Sum.", "    ///", "    /// ```", "    /// let x = 1;", "    ///     nested", "    /// ```"], 10));
    expect(r.text).toBe("Sum.\n\n```\nlet x = 1;\n    nested\n```");
    expect(r.map[0]).toEqual({ line: 10, col: 8 });
    expect(r.map[4]).toEqual({ line: 14, col: 8 });
  });
  it("takes block markers and the * margin off", () => {
    expect(stripRustBlock(src(["/** Make one.", " *", " * - a", " */"])).text).toBe("Make one.\n\n- a");
    expect(stripRustBlock(src(["/*!", "Crate docs.", "*/"])).text).toBe("Crate docs.");
  });
  it("hides # lines of doc-tests", () => {
    expect(visibleRustLines("# use a::B;\nlet b = B;\n#\n## not hidden\n    # hidden too")).toEqual(["let b = B;", "# not hidden"]);
  });
  it("reads fence info as rustdoc does", () => {
    expect(["", "rust", "ignore", "no_run", "should_panic,edition2021"].map(fenceIsRust)).toEqual([true, true, true, true, true]);
    expect(["text", "toml", "sh", "python"].map(fenceIsRust)).toEqual([false, false, false, false]);
  });
  it("maps text offsets back to source places", () => {
    const r = stripRustLines(src(["/// a [`Foo`]", "/// see [Bar]"], 3));
    expect(sourceAt(r, r.text.indexOf("Foo"))).toEqual({ line: 3, col: 4 + 4 });
    expect(sourceAt(r, r.text.indexOf("Bar"))).toEqual({ line: 4, col: 4 + 5 });
  });
});

describe("links", () => {
  it("tells code, external, pictures' addresses and the rest apart", () => {
    expect(["Foo", "`Foo`", "crate::a::B", "Self::new", "fn@make", "Vec::push()", "vec!", "super::x"].map(linkKind)).toEqual(Array(8).fill("code"));
    expect(["http://127.0.0.1/a", "https://example.invalid", "mailto:a@example.invalid", "javascript:alert(1)", "data:text/html,x", "//cdn.example.invalid/x.png", "file:///etc/passwd"].map(linkKind))
      .toEqual(Array(7).fill("external"));
    expect(linkKind("#section")).toBe("anchor");
    expect(["../README.md", "a b", "x.html"].map(linkKind)).toEqual(["other", "other", "other"]);
    expect(codePath("struct@`Foo`")).toBe("Foo");
  });
});

function state(doc: string, lang: any, sel?: number) {
  let s = EditorState.create({ doc, extensions: [lang, docField] });
  ensureSyntaxTree(s, s.doc.length, 5000);
  s = s.update({}).state; // the tree grew: the field reads it
  if (sel !== undefined) s = s.update({ selection: EditorSelection.cursor(sel) }).state;
  return s;
}

describe("finding blocks", () => {
  it("finds whole-line Rust doc comments and Python docstrings only", () => {
    const r = state("//! Crate.\n//! More.\n\n/// Doc.\nfn a() {} /// not alone\n// plain\n/** Block. */\nfn b() {}\n", rust());
    expect(findBlocks(r).map((b) => [b.firstLine, b.lastLine, b.text])).toEqual([[1, 2, "Crate.\nMore."], [4, 4, "Doc."], [7, 7, "Block."]]);
    const p = state('"""Module."""\n\ndef f():\n    """Doc\n\n    more.\n    """\n    x = "not a docstring"\n\ndef g(): """same line"""\n', python());
    expect(findBlocks(p).map((b) => [b.firstLine, b.lastLine, b.indent, b.text])).toEqual([[1, 1, 0, "Module."], [4, 7, 4, "Doc\n\nmore."]]);
  });
  it("a comment of more letters that cannot be seen than are drawn stays as it is written", () => {
    const of = (body: string) => [findBlocks(state(`/// a${body}\nfn a() {}\n`, rust())), findBlocks(state(`/** a${body} */\nfn a() {}\n`, rust())), findBlocks(state(`"""a${body}"""\n`, python()))].map((b) => b.length);
    expect(of("b\u200b".repeat(501))).toEqual([0, 0, 0]);
    expect(of("b\u200b".repeat(500))).toEqual([1, 1, 1]);
    // the joiners are part of how some words are written
    expect(of("\u06cc\u200c\u06a9".repeat(600))).toEqual([1, 1, 1]);
  });
  it("shows a block raw when the selection is in it or it was opened by hand", () => {
    const doc = "/// One.\nfn a() {}\n/// Two.\nfn b() {}\n";
    let s = state(doc, rust());
    // a new state's selection at offset 0 does not open the first block
    expect(s.field(docField).deco.size).toBe(2);
    s = s.update({ selection: EditorSelection.cursor(doc.indexOf("Two")) }).state;
    expect(s.field(docField).deco.size).toBe(1);
    s = s.update({ selection: EditorSelection.cursor(doc.indexOf("fn a")) }).state;
    expect(s.field(docField).deco.size).toBe(2);
    s = s.update({ effects: toggleRaw.of(0) }).state;
    expect(s.field(docField).deco.size).toBe(1);
    s = s.update({ effects: toggleRaw.of(0) }).state;
    expect(s.field(docField).deco.size).toBe(2);
  });
  it("keeps the reading line: a line inside a block reads as the block's first line", () => {
    const blocks = [{ firstLine: 5, lastLine: 9 }];
    expect(keepReadingLine({ line: 7 }, blocks)).toBe(5);
    expect(keepReadingLine({ line: 12 }, blocks)).toBe(12);
  });
});

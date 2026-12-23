import { describe, expect, it } from "vitest";
import { EditorState } from "@codemirror/state";
import { ensureSyntaxTree } from "@codemirror/language";
import { rust } from "@codemirror/lang-rust";
import { python } from "@codemirror/lang-python";
import { go } from "@codemirror/lang-go";
import { scopesAt } from "./sticky";
import { lineEnds } from "./overlays";

function state(doc: string, lang: any) {
  const s = EditorState.create({ doc, extensions: [lang] });
  ensureSyntaxTree(s, s.doc.length, 5000);
  return s;
}

describe("scopesAt", () => {
  it("Rust: mod, impl and fn above the line", () => {
    const s = state(`mod shapes {
    pub struct Square;
    impl Shape for Square {
        fn area(&self) -> u32 {
            let a = 1;
            a
        }
    }
}
fn main() {}
`, rust());
    expect(scopesAt(s, 5)).toEqual([1, 3, 4]);
    expect(scopesAt(s, 4)).toEqual([1, 3]); // the fn's own line is not sticky
    expect(scopesAt(s, 2)).toEqual([1]);
    expect(scopesAt(s, 10)).toEqual([]);
  });

  it("Python: class and method, decorators left out", () => {
    const s = state(`class A:
    @property
    def m(self):
        x = 1
        return x


def f():
    pass
`, python());
    expect(scopesAt(s, 4)).toEqual([1, 3]);
    expect(scopesAt(s, 9)).toEqual([8]);
  });

  it("Go: types, alone and in a group, functions and methods", () => {
    const s = state(`package pot

type Clay struct {
\tHeat int
}

type (
\tLid interface {
\t\tShut() bool
\t}
)

func (c *Clay) Fire(n int) {
\tc.Heat += n
}
`, go());
    expect(scopesAt(s, 4)).toEqual([3]);
    expect(scopesAt(s, 9)).toEqual([8]);
    expect(scopesAt(s, 14)).toEqual([13]);
    expect(scopesAt(s, 3)).toEqual([]);
  });

  it("at most five rows, the innermost", () => {
    let doc = "";
    for (let i = 0; i < 7; i++) doc += "    ".repeat(i) + `mod m${i} {\n`;
    doc += "    ".repeat(7) + "fn x() {}\n";
    for (let i = 6; i >= 0; i--) doc += "    ".repeat(i) + "}\n";
    const s = state(doc, rust());
    expect(scopesAt(s, 8)).toEqual([3, 4, 5, 6, 7]);
  });

  it("nothing without a grammar", () => {
    expect(scopesAt(EditorState.create({ doc: "a\n  b\n" }), 2)).toEqual([]);
  });
});

describe("lineEnds with several types on a line", () => {
  const text: Record<number, string> = {
    1: "    let (a, b) = pair();",
    2: "    if let Some(x) = maybe() {",
    3: "    for (i, v) in items.iter().enumerate() {",
    4: "    let (한글, 🦀crab) = two();",
  };
  const lt = (n: number) => text[n];
  it("names each type when there is more than one", () => {
    const m = lineEnds(new Map(), [
      { line: 1, col: 10, label: "i32" }, { line: 1, col: 13, label: "String" },
      { line: 2, col: 18, label: "u8" },
      { line: 3, col: 10, label: "usize" }, { line: 3, col: 13, label: "&Item" },
      { line: 4, col: 11, label: "u8" }, { line: 4, col: 19, label: "char" },
    ], lt);
    expect(m.get(1)!.types).toEqual(["a: i32, b: String"]);
    expect(m.get(2)!.types).toEqual(["u8"]); // one: the type alone
    expect(m.get(3)!.types).toEqual(["i: usize, v: &Item"]);
    // Korean is a name; an emoji is not part of one (UTF-16 columns past it)
    expect(m.get(4)!.types).toEqual(["한글: u8, crab: char"]);
  });
});

describe("lineEnds", () => {
  it("one entry per line: types in order, then the count", () => {
    const m = lineEnds(new Map([["3:7", 4], ["9:4", 2]]), [{ line: 3, col: 20, label: "u8" }, { line: 3, col: 9, label: "Vec<u8>" }, { line: 5, col: 1, label: "i32" }]);
    expect(m.get(3)).toEqual({ types: ["Vec<u8>", "u8"], uses: { count: 4, col: 7 } });
    expect(m.get(5)).toEqual({ types: ["i32"] });
    expect(m.get(9)).toEqual({ types: [], uses: { count: 2, col: 4 } });
  });
});

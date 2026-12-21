import { describe, expect, it } from "vitest";
import type { Answer, Location, SymbolItem } from "./bridge/types";
import { answerNote, currentSymbol, flatOrder, flattenOutline, groupByFile, isAt, langOf, wordAtText } from "./nav";

const loc = (path: string | undefined, line: number, col = 0, outside?: string): Location => ({
  path, outside, start: { line, col }, end: { line, col: col + 3 },
});

describe("groupByFile", () => {
  it("groups by file, inside first, order kept", () => {
    const g = groupByFile([loc("b.rs", 3), loc(undefined, 1, 0, "~/x.rs"), loc("a.rs", 9), loc("b.rs", 7)]);
    expect(g.map((x) => [x.path, x.outside, x.items.length])).toEqual([
      ["b.rs", false, 2], ["a.rs", false, 1], ["~/x.rs", true, 1],
    ]);
    expect(flatOrder(g).map((l) => l.start.line)).toEqual([3, 7, 9, 1]);
  });
});

describe("outline", () => {
  const sym = (name: string, s: number, e: number, children: SymbolItem[] = []): SymbolItem => ({
    name, kind: "function", location: { path: "a.rs", start: { line: s, col: 0 }, end: { line: e, col: 1 } }, children,
  });
  const tree = [sym("A", 1, 10, [sym("m1", 2, 4), sym("m2", 6, 9)]), sym("f", 12, 12)];
  const flat = flattenOutline(tree);
  it("flattens with depth", () => {
    expect(flat.map((f) => `${f.depth}${f.sym.name}`)).toEqual(["0A", "1m1", "1m2", "0f"]);
  });
  it("finds the deepest symbol holding the line", () => {
    expect(currentSymbol(flat, 7)).toBe(2);
    expect(currentSymbol(flat, 5)).toBe(0);
    expect(currentSymbol(flat, 12)).toBe(3);
    expect(currentSymbol(flat, 11)).toBe(-1);
  });
});

describe("misc", () => {
  it("langOf", () => {
    expect([langOf("a/b.rs"), langOf("x.PY"), langOf("t.pyi"), langOf("r.md")]).toEqual(["rust", "python", "python", ""]);
  });
  it("isAt", () => {
    const l = loc("a.rs", 4, 7);
    expect(isAt(l, "a.rs", 4, 8)).toBe(true);
    expect(isAt(l, "a.rs", 4, 11)).toBe(false);
    expect(isAt(l, "b.rs", 4, 8)).toBe(false);
  });
  it("answerNote", () => {
    const a = (state: Answer["state"], n = 0): Answer => ({ state, server: { lang: "rust", server: "x", state: "ready", restarts: 0, gen: 0 }, items: Array(n).fill(loc("a", 1)), outside: 0 });
    expect(answerNote(a("counting"), "사용처")).toMatch(/세는 중/);
    expect(answerNote(a("final", 3), "사용처")).toBe("사용처 3곳");
    expect(answerNote(a("provisional", 2), "사용처")).toMatch(/확정 아님/);
  });
});

describe("wordAtText", () => {
  const text = "fn a() {}\nlet s = \"한글🦀\"; helper_2() + 1\r\nlast";
  it("finds the word after Korean and emoji (UTF-16 columns)", () => {
    const col = "let s = \"한글🦀\"; ".length; // 🦀 counts 2
    expect(wordAtText(text, 2, col)).toBe("helper_2");
    expect(wordAtText(text, 2, col + 3)).toBe("helper_2");
  });
  it("first and last lines, outside", () => {
    expect(wordAtText(text, 1, 3)).toBe("a");
    expect(wordAtText(text, 3, 4)).toBe("last");
    expect(wordAtText(text, 9, 0)).toBe("");
  });
});
